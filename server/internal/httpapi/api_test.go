package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/config"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/ratelimit"
)

type testEnv struct {
	cfg    config.Config
	pool   *pgxpool.Pool
	idSvc  *identity.Service
	server *httptest.Server
}

func newTestEnv(t *testing.T, oauth *auth.GoogleOAuth, verifier auth.GoogleVerifier) *testEnv {
	t.Helper()
	return newTestEnvWithLimiter(t, oauth, verifier, ratelimit.NewMemory(20, 5*time.Minute))
}

func newTestEnvWithLimiter(t *testing.T, oauth *auth.GoogleOAuth, verifier auth.GoogleVerifier, limiter ratelimit.Limiter) *testEnv {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration tests")
	}
	ctx := context.Background()
	pool, err := database.Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		TRUNCATE TABLE tenants, users, audit_logs, outbox_events, oauth_states CASCADE`); err != nil {
		t.Fatalf("truncate test database: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE platform_payment_providers SET enabled=FALSE, config='{}'::jsonb;
		UPDATE platform_signup_defaults SET default_plan_code='enterprise', trial_days=14;
		DELETE FROM notification_send_windows;
		UPDATE notification_global_settings
		SET value='{"rate_limit_per_minute":60,"max_attempts":5,"backoff_seconds":60,"max_backoff_seconds":1800}'::jsonb
		WHERE key='delivery';`); err != nil {
		t.Fatalf("reset platform defaults: %v", err)
	}

	cfg := config.Config{
		Environment:           "test",
		DatabaseURL:           dbURL,
		FrontendURL:           "http://localhost:5173",
		SessionTTL:            time.Hour,
		AllowSignup:           true,
		CookieSecure:          false,
		UploadDir:             t.TempDir(),
		ExposeDevTokens:       true,
		CRMEmailWebhookSecret: "test-crm-webhook-secret",
	}
	if oauth != nil {
		cfg.GoogleClientID = "test-client"
		cfg.GoogleClientSecret = "test-secret"
		cfg.GoogleRedirectURL = "http://localhost:8080/api/v1/auth/google/callback"
	}
	idSvc := identity.NewService(pool, cfg.SessionTTL)
	handler := New(cfg, limiter, pool, idSvc, oauth, verifier)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	return &testEnv{cfg: cfg, pool: pool, idSvc: idSvc, server: server}
}

func (e *testEnv) do(t *testing.T, method, path, token string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp, data
}

func (e *testEnv) doWithHeaders(t *testing.T, method, path, token string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp, data
}

type authBody struct {
	Data struct {
		SessionToken string `json:"session_token"`
		User         struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
		ActiveTenant *struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Onboarded   bool   `json:"onboarded"`
		} `json:"active_tenant"`
		Permissions []string `json:"permissions"`
	} `json:"data"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func (e *testEnv) register(t *testing.T, email, password, display, business string) authBody {
	t.Helper()
	resp, body := e.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": email, "password": password, "display_name": display, "business_name": business,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register status = %d, body = %s", resp.StatusCode, body)
	}
	var out authBody
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	if out.Data.SessionToken == "" {
		t.Fatal("register did not return a session token")
	}
	return out
}

func TestRegisterLoginOnboardingAndCustomers(t *testing.T) {
	env := newTestEnv(t, nil, nil)

	registered := env.register(t, "owner@avmknits.test", "SuperSecret123", "Owner", "AVM Knits")
	if registered.Data.ActiveTenant == nil {
		t.Fatal("expected an active tenant after registration")
	}
	if registered.Data.ActiveTenant.DisplayName != "AVM Knits" {
		t.Fatalf("tenant display name = %q, want AVM Knits", registered.Data.ActiveTenant.DisplayName)
	}
	if !contains(registered.Data.Permissions, "customers.create") || !contains(registered.Data.Permissions, "onboarding.manage") {
		t.Fatalf("owner permissions missing: %v", registered.Data.Permissions)
	}
	token := registered.Data.SessionToken

	// Wrong password is rejected; correct password logs in.
	resp, _ := env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "owner@avmknits.test", "password": "wrong-password",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", resp.StatusCode)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "owner@avmknits.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", resp.StatusCode, body)
	}
	var loginBody authBody
	if err := json.Unmarshal(body, &loginBody); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	oldToken := loginBody.Data.SessionToken

	// Refresh rotates the session and revokes the previous token.
	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/refresh", oldToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refresh status = %d, body = %s", resp.StatusCode, body)
	}
	var refreshBody authBody
	if err := json.Unmarshal(body, &refreshBody); err != nil {
		t.Fatalf("decode refresh: %v", err)
	}
	if refreshBody.Data.SessionToken == "" || refreshBody.Data.SessionToken == oldToken {
		t.Fatal("refresh did not issue a new session token")
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/auth/me", oldToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old token after refresh status = %d, want 401", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/auth/me", refreshBody.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new token after refresh status = %d, want 200", resp.StatusCode)
	}

	// /auth/me works with the bearer token.
	resp, body = env.do(t, http.MethodGet, "/api/v1/auth/me", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me status = %d, body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "AVM Knits") {
		t.Fatalf("me did not include tenant: %s", body)
	}

	// Onboarding starts incomplete and cannot complete before a profile exists.
	resp, body = env.do(t, http.MethodGet, "/api/v1/onboarding/status", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "in_progress") {
		t.Fatalf("onboarding status = %d, body = %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/onboarding/business-profile", token, map[string]any{
		"business_name": "AVM Knits",
		"legal_name":    "AVM Knits Pvt Ltd",
		"business_type": "manufacturing",
		"phone":         "+919000000000",
		"email":         "hello@avmknits.test",
		"gstin":         "33ABCDE1234F1Z5",
		"address":       map[string]string{"line1": "12 Mill Road", "city": "Coimbatore", "postal_code": "641001"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update profile status = %d, body = %s", resp.StatusCode, body)
	}
	// Activation requires a location as well as the business profile.
	resp, body = env.do(t, http.MethodPost, "/api/v1/onboarding/complete", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "locations") {
		t.Fatalf("complete without location status = %d, body = %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/locations", token, map[string]any{
		"name": "Main Workshop", "is_default": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create location status = %d, body = %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/locations", token, map[string]any{
		"name": "Duplicate Workshop", "code": "LOC-001",
	})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "DUPLICATE_CODE") {
		t.Fatalf("duplicate location status = %d, body = %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/locations", token, map[string]any{
		"name": strings.Repeat("A", 161),
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-long location status = %d, body = %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/onboarding/complete", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete onboarding status = %d, body = %s", resp.StatusCode, body)
	}

	var outboxCount int
	if err := env.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM outbox_events WHERE event_key = 'tenant.onboarding.completed'`).Scan(&outboxCount); err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if outboxCount != 1 {
		t.Fatalf("onboarding outbox events = %d, want 1", outboxCount)
	}
	var tenantStatus string
	if err := env.pool.QueryRow(context.Background(),
		`SELECT status FROM tenants WHERE id = $1`, registered.Data.ActiveTenant.ID).Scan(&tenantStatus); err != nil {
		t.Fatalf("tenant status: %v", err)
	}
	if tenantStatus != "trial" {
		t.Fatalf("tenant status after activation = %q, want trial", tenantStatus)
	}

	// Customer creation, duplicate warning and pagination.
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Sree Textiles", "phone": "+919876543210", "gstin": "33AAACS1234A1Z5",
		"credit_limit": "250000.00", "payment_terms_days": 30,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create customer status = %d, body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"code":"CUS-00001"`) {
		t.Fatalf("unexpected customer code: %s", body)
	}
	if strings.Contains(string(body), `"warnings":[{"code"`) {
		t.Fatalf("new customer should not warn against itself: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Code Conflict", "code": "CUS-00001",
	})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "DUPLICATE_CODE") {
		t.Fatalf("duplicate customer code status = %d, body = %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": strings.Repeat("A", 201),
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("over-long customer name status = %d, body = %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Sree Textiles",
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"matched_on":"name"`) {
		t.Fatalf("expected duplicate warning, status=%d body=%s", resp.StatusCode, body)
	}

	for i := 0; i < 2; i++ {
		resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
			"name": "Buyer " + string(rune('A'+i)),
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create extra customer status = %d, body = %s", resp.StatusCode, body)
		}
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/customers?limit=2", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", resp.StatusCode, body)
	}
	var list struct {
		Data []struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
		} `json:"data"`
		Meta struct {
			NextCursor *string `json:"next_cursor"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list.Data) != 2 || list.Meta.NextCursor == nil {
		t.Fatalf("expected 2 rows with next cursor, got %d rows cursor=%v", len(list.Data), list.Meta.NextCursor)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers?limit=2&cursor="+url.QueryEscape(*list.Meta.NextCursor), token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cursor page status = %d, body = %s", resp.StatusCode, body)
	}
	var page2 struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &page2); err != nil {
		t.Fatalf("decode page2: %v", err)
	}
	if len(page2.Data) != 2 {
		t.Fatalf("second page rows = %d, want 2", len(page2.Data))
	}

	// Optimistic concurrency on PATCH.
	customerID := list.Data[0].ID
	resp, body = env.do(t, http.MethodPatch, "/api/v1/customers/"+customerID, token, map[string]any{
		"name": "Renamed Buyer", "version": 1,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch status = %d, body = %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/customers/"+customerID, token, map[string]any{
		"name": "Stale Rename", "version": 1,
	})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "VERSION_CONFLICT") {
		t.Fatalf("stale patch status = %d, body = %s", resp.StatusCode, body)
	}

	// Logout revokes the session.
	resp, _ = env.do(t, http.MethodPost, "/api/v1/auth/logout", token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status = %d", resp.StatusCode)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/auth/me", token, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me after logout status = %d, want 401", resp.StatusCode)
	}
}

func TestRegistrationValidationErrors(t *testing.T) {
	env := newTestEnv(t, nil, nil)

	cases := []struct {
		name      string
		payload   map[string]string
		wantField string
	}{
		{"malformed email", map[string]string{
			"email": "not-an-email", "password": "SuperSecret123", "display_name": "X", "business_name": "Y",
		}, "email"},
		{"short password", map[string]string{
			"email": "short@sewio.test", "password": "short", "display_name": "X", "business_name": "Y",
		}, "password"},
		{"missing display name", map[string]string{
			"email": "name@sewio.test", "password": "SuperSecret123", "business_name": "Y",
		}, "display_name"},
		{"missing business name", map[string]string{
			"email": "biz@sewio.test", "password": "SuperSecret123", "display_name": "X",
		}, "business_name"},
		{"over-long display name", map[string]string{
			"email": "longname@sewio.test", "password": "SuperSecret123",
			"display_name": strings.Repeat("A", 161), "business_name": "Y",
		}, "display_name"},
		{"over-long business name", map[string]string{
			"email": "longbiz@sewio.test", "password": "SuperSecret123",
			"display_name": "X", "business_name": strings.Repeat("A", 201),
		}, "business_name"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := env.do(t, http.MethodPost, "/api/v1/auth/register", "", tc.payload)
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body = %s", resp.StatusCode, body)
			}
			var out struct {
				Error struct {
					Code    string       `json:"code"`
					Details []fieldError `json:"details"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &out); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if out.Error.Code != "VALIDATION_ERROR" || len(out.Error.Details) == 0 || out.Error.Details[0].Field != tc.wantField {
				t.Fatalf("unexpected validation response: %s", body)
			}
		})
	}
}

func TestTenantIsolationAndRBAC(t *testing.T) {
	env := newTestEnv(t, nil, nil)

	tenantA := env.register(t, "a@tenant-a.test", "SuperSecret123", "A Owner", "Tenant A")
	tenantB := env.register(t, "b@tenant-b.test", "SuperSecret123", "B Owner", "Tenant B")

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", tenantA.Data.SessionToken, map[string]any{
		"name": "Tenant A Buyer",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create customer for A: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &created)

	resp, _ = env.do(t, http.MethodGet, "/api/v1/customers/"+created.Data.ID, tenantB.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant read status = %d, want 404", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers", tenantB.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"data":[]`) {
		t.Fatalf("tenant B list leaked data: %d %s", resp.StatusCode, body)
	}

	// A worker-role member cannot list customers even though they can sign in.
	passwordHash, err := auth.HashPassword("SuperSecret123")
	if err != nil {
		t.Fatalf("hash worker password: %v", err)
	}
	ctx := context.Background()
	var workerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO users (email, display_name, password_hash, email_verified_at)
		VALUES ('worker@tenant-a.test', 'Worker', $1, now()) RETURNING id`, passwordHash).Scan(&workerID); err != nil {
		t.Fatalf("insert worker: %v", err)
	}
	var membershipID, workerRoleID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO tenant_memberships (tenant_id, user_id, status)
		VALUES ($1,$2,'active') RETURNING id`, tenantA.Data.ActiveTenant.ID, workerID).Scan(&membershipID); err != nil {
		t.Fatalf("insert worker membership: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT id FROM roles WHERE tenant_id = $1 AND code = 'worker'`,
		tenantA.Data.ActiveTenant.ID).Scan(&workerRoleID); err != nil {
		t.Fatalf("worker role lookup: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO membership_roles (membership_id, role_id) VALUES ($1,$2)`, membershipID, workerRoleID); err != nil {
		t.Fatalf("assign worker role: %v", err)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "worker@tenant-a.test", "password": "SuperSecret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("worker login status = %d body=%s", resp.StatusCode, body)
	}
	var workerLogin authBody
	_ = json.Unmarshal(body, &workerLogin)
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers", workerLogin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("worker customer list status = %d, want 403 (body %s)", resp.StatusCode, body)
	}
}

type fakeGoogleVerifier struct {
	claims auth.GoogleClaims
	err    error
}

func (f fakeGoogleVerifier) Verify(context.Context, string) (auth.GoogleClaims, error) {
	return f.claims, f.err
}

func TestGoogleSSOAuthorizationCodeFlow(t *testing.T) {
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse token form: %v", err)
		}
		if r.Form.Get("code") != "test-code" {
			t.Errorf("code = %q", r.Form.Get("code"))
		}
		if r.Form.Get("code_verifier") == "" {
			t.Error("token exchange did not include PKCE verifier")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": "fake-id-token"})
	}))
	defer tokenSrv.Close()

	oauth := auth.NewGoogleOAuth(
		"test-client", "test-secret", "http://localhost:8080/api/v1/auth/google/callback",
		"https://accounts.google.com/o/oauth2/v2/auth", tokenSrv.URL,
	)
	verifier := fakeGoogleVerifier{claims: auth.GoogleClaims{
		Subject: "google-sub-42", Email: "googleuser@example.test", EmailVerified: true, Name: "Google User",
	}}
	env := newTestEnv(t, oauth, verifier)

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Jar:           mustJar(t),
	}

	resp, err := client.Get(env.server.URL + "/api/v1/auth/google/start?business_name=Google+Workspace")
	if err != nil {
		t.Fatalf("google start: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("google start status = %d", resp.StatusCode)
	}
	location := resp.Header.Get("Location")
	parsed, err := url.Parse(location)
	if err != nil {
		t.Fatalf("parse google location: %v", err)
	}
	if !strings.HasPrefix(location, "https://accounts.google.com/o/oauth2/v2/auth") {
		t.Fatalf("unexpected google auth URL: %s", location)
	}
	q := parsed.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		t.Fatalf("missing PKCE/state params: %s", location)
	}
	if q.Get("scope") != "openid email profile" {
		t.Fatalf("scope = %q", q.Get("scope"))
	}

	// Complete the callback with a fake token endpoint and verifier.
	resp, err = client.Get(env.server.URL + "/api/v1/auth/google/callback?code=test-code&state=" + url.QueryEscape(q.Get("state")))
	if err != nil {
		t.Fatalf("google callback: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("google callback status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "http://localhost:5173/auth/callback?status=ok" {
		t.Fatalf("callback redirect = %q", got)
	}

	var sessionCookieValue string
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie {
			sessionCookieValue = c.Value
		}
	}
	if sessionCookieValue == "" {
		t.Fatal("google callback did not set the session cookie")
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/auth/me", sessionCookieValue, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("google me status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "googleuser@example.test") {
		t.Fatalf("google user missing from me: %s", body)
	}

	var tenantCount, oauthCount int
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM tenants WHERE display_name = 'Google Workspace'`).Scan(&tenantCount); err != nil {
		t.Fatalf("count google tenant: %v", err)
	}
	if tenantCount != 1 {
		t.Fatalf("google tenant count = %d, want 1", tenantCount)
	}
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM oauth_accounts WHERE provider = 'google' AND provider_subject = 'google-sub-42'`).Scan(&oauthCount); err != nil {
		t.Fatalf("count oauth account: %v", err)
	}
	if oauthCount != 1 {
		t.Fatalf("oauth account count = %d, want 1", oauthCount)
	}

	// The state is single-use.
	resp, err = client.Get(env.server.URL + "/api/v1/auth/google/callback?code=test-code&state=" + url.QueryEscape(q.Get("state")))
	if err != nil {
		t.Fatalf("replay callback: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || !strings.Contains(resp.Header.Get("Location"), "error=sso_failed") {
		t.Fatalf("replayed state was accepted: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Invalid callback without a state is rejected.
	resp, err = client.Get(env.server.URL + "/api/v1/auth/google/callback?code=test-code&state=bogus")
	if err != nil {
		t.Fatalf("bad state callback: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || !strings.Contains(resp.Header.Get("Location"), "error=sso_failed") {
		t.Fatalf("bad state accepted: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func mustJar(t *testing.T) http.CookieJar {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	return jar
}

func contains(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

func TestMetricsAndTrace(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	resp, _ := env.do(t, http.MethodGet, "/health/live", "", nil)
	if trace := resp.Header.Get("X-Trace-ID"); len(trace) != 32 {
		t.Fatalf("X-Trace-ID = %q, want 32 hex chars", trace)
	}
	resp, body := env.do(t, http.MethodGet, "/metrics", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "sewio_http_requests_total") {
		t.Fatalf("metrics: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "/health/live") {
		t.Fatalf("metrics missing health path: %s", body)
	}
}

func TestCSRFCookieProtection(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginBody, _ := json.Marshal(map[string]string{"email": "csrf@sewio.test", "password": "SuperSecret123"})
	// Register first (creates cookies).
	registerBody, _ := json.Marshal(map[string]string{
		"email": "csrf@sewio.test", "password": "SuperSecret123", "display_name": "CSRF", "business_name": "CSRF Works",
	})
	resp, err := client.Post(env.server.URL+"/api/v1/auth/register", "application/json", bytes.NewReader(registerBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %v %v", err, resp)
	}
	resp.Body.Close()
	base, _ := url.Parse(env.server.URL)
	var csrf string
	for _, cookie := range jar.Cookies(base) {
		if cookie.Name == csrfCookie {
			csrf = cookie.Value
		}
	}
	if csrf == "" {
		t.Fatal("csrf cookie not set")
	}

	// Cookie-authenticated mutation without the header is rejected.
	req, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/customers", bytes.NewReader([]byte(`{"name":"No CSRF"}`)))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("post without csrf: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("post without csrf status = %d, want 403", resp.StatusCode)
	}

	// With the matching header the request succeeds.
	req, _ = http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/customers", bytes.NewReader([]byte(`{"name":"With CSRF"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("post with csrf: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("post with csrf status = %d, want 201", resp.StatusCode)
	}

	// Bearer-authenticated API clients do not require the CSRF cookie.
	var auth struct {
		Data struct {
			SessionToken string `json:"session_token"`
		} `json:"data"`
	}
	loginReq, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/auth/login", bytes.NewReader(loginBody))
	loginReq.Header.Set("Content-Type", "application/json")
	loginResp, _ := http.DefaultClient.Do(loginReq)
	_ = json.NewDecoder(loginResp.Body).Decode(&auth)
	loginResp.Body.Close()
	req, _ = http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/customers", bytes.NewReader([]byte(`{"name":"Bearer Client"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+auth.Data.SessionToken)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bearer post status = %d, want 201", resp.StatusCode)
	}
}

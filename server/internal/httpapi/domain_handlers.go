package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

var domainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

// lookupTXT is a package variable so tests can stub DNS answers.
var lookupTXT = net.LookupTXT

func newVerificationToken() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return uuid.NewString()
	}
	return "sewio-" + base64.RawURLEncoding.EncodeToString(buf)
}

type tenantDomain struct {
	ID                string  `json:"id"`
	Domain            string  `json:"domain"`
	Purpose           string  `json:"purpose"`
	VerificationToken string  `json:"verification_token"`
	Status            string  `json:"status"`
	SSLStatus         string  `json:"ssl_status"`
	LastCheckedAt     *string `json:"last_checked_at,omitempty"`
	VerifiedAt        *string `json:"verified_at,omitempty"`
	RecordName        string  `json:"record_name"`
	ExpectedValue     string  `json:"expected_value"`
}

func (a *API) handleListTenantDomains(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, domain::text, purpose, verification_token, status, ssl_status,
		       last_checked_at::text, verified_at::text
		FROM tenant_domains WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []tenantDomain{}
	for rows.Next() {
		var item tenantDomain
		if err := rows.Scan(&item.ID, &item.Domain, &item.Purpose, &item.VerificationToken,
			&item.Status, &item.SSLStatus, &item.LastCheckedAt, &item.VerifiedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		item.RecordName = "_sewio." + item.Domain
		item.ExpectedValue = item.VerificationToken
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateTenantDomain(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Domain  string `json:"domain"`
		Purpose string `json:"purpose"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	domain = strings.TrimPrefix(domain, "https://")
	domain = strings.TrimPrefix(domain, "http://")
	domain = strings.TrimSuffix(domain, "/")
	if !domainPattern.MatchString(domain) {
		a.fail(w, r, invalid("domain", "INVALID", "Enter a valid domain such as shop.example.com."))
		return
	}
	purpose := strings.TrimSpace(req.Purpose)
	if purpose == "" {
		purpose = "storefront"
	}
	if purpose != "admin" && purpose != "storefront" && purpose != "portal" {
		a.fail(w, r, invalid("purpose", "INVALID", "Purpose must be admin, storefront or portal."))
		return
	}
	token := newVerificationToken()
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO tenant_domains (tenant_id, domain, purpose, verification_token)
		VALUES ($1,$2,$3,$4) RETURNING id`, p.ActiveTenant.ID, domain, purpose, token).Scan(&id); err != nil {
		if identity.IsUniqueViolation(err) {
			a.fail(w, r, invalid("domain", "ALREADY_EXISTS", "This domain is already registered."))
			return
		}
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
		Action: "tenant.domain_added", EntityType: "tenant_domain", EntityID: &id,
		After: map[string]any{"domain": domain, "purpose": purpose}, CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]any{"id": id, "domain": domain,
		"record_name": "_sewio." + domain, "expected_value": token,
		"instructions": "Add a DNS TXT record at the record name with the expected value, then verify."}, nil)
}

func (a *API) handleVerifyTenantDomain(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var domain, token string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT domain::text, verification_token FROM tenant_domains WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&domain, &token); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	values, err := lookupTXT("_sewio." + domain)
	verified := false
	if err == nil {
		for _, value := range values {
			if strings.Contains(value, token) {
				verified = true
				break
			}
		}
	}
	status := "failed"
	if verified {
		status = "verified"
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE tenant_domains SET status=$3::varchar, last_checked_at=now(),
		  verified_at=CASE WHEN $3::text='verified' THEN now() ELSE verified_at END,
		  ssl_status=CASE WHEN $3::text='verified' THEN 'active' ELSE ssl_status END, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, status); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
		Action: "tenant.domain_verified", EntityType: "tenant_domain", EntityID: &id,
		After: map[string]any{"domain": domain, "status": status}, CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]any{"status": status, "domain": domain,
		"record_name": "_sewio." + domain, "expected_value": token}, nil)
}

func (a *API) handleDeleteTenantDomain(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM tenant_domains WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleResolveDomain(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if !domainPattern.MatchString(domain) {
		writeError(w, r, http.StatusBadRequest, "INVALID_DOMAIN", "Enter a valid domain.")
		return
	}
	var tenantID, slug, name, purpose string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT t.id, t.slug::text, t.display_name, d.purpose
		FROM tenant_domains d JOIN tenants t ON t.id=d.tenant_id
		WHERE d.domain=$1 AND d.status='verified' AND t.status NOT IN ('closed','suspended')`, domain).
		Scan(&tenantID, &slug, &name, &purpose); err != nil {
		writeError(w, r, http.StatusNotFound, "DOMAIN_NOT_FOUND", "No verified tenant uses this domain.")
		return
	}
	writeData(w, http.StatusOK, map[string]string{"tenant_id": tenantID, "slug": slug,
		"display_name": name, "purpose": purpose}, nil)
}

func (a *API) handleGetSenderIdentity(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	var fromName, fromEmail string
	var replyTo, token *string
	var status string
	var lastChecked, verified *string
	err := a.pool.QueryRow(r.Context(), `
		SELECT from_name, from_email::text, reply_to::text, verification_token, status,
		       last_checked_at::text, verified_at::text
		FROM tenant_sender_identities WHERE tenant_id=$1`, p.ActiveTenant.ID).
		Scan(&fromName, &fromEmail, &replyTo, &token, &status, &lastChecked, &verified)
	if err != nil {
		writeData(w, http.StatusOK, map[string]any{"configured": false, "status": "not_configured"}, nil)
		return
	}
	domain := fromEmail[strings.Index(fromEmail, "@")+1:]
	writeData(w, http.StatusOK, map[string]any{
		"configured": true, "from_name": fromName, "from_email": fromEmail,
		"reply_to": replyTo, "status": status, "verification_token": token,
		"last_checked_at": lastChecked, "verified_at": verified,
		"record_name": "_sewio-sender." + domain, "expected_value": token,
		"spf_record": "v=spf1 include:sewio.com ~all",
	}, nil)
}

func (a *API) handleSaveSenderIdentity(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		FromName  string `json:"from_name"`
		FromEmail string `json:"from_email"`
		ReplyTo   string `json:"reply_to"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	fromName := strings.TrimSpace(req.FromName)
	fromEmail := strings.ToLower(strings.TrimSpace(req.FromEmail))
	if fromName == "" || len(fromName) > 160 || !strings.Contains(fromEmail, "@") {
		a.fail(w, r, invalid("from_email", "INVALID", "Sender name and email are required."))
		return
	}
	domain := fromEmail[strings.Index(fromEmail, "@")+1:]
	if !domainPattern.MatchString(domain) {
		a.fail(w, r, invalid("from_email", "INVALID", "Sender email must use a valid domain."))
		return
	}
	replyTo := strings.ToLower(strings.TrimSpace(req.ReplyTo))
	if replyTo != "" && !strings.Contains(replyTo, "@") {
		a.fail(w, r, invalid("reply_to", "INVALID", "Reply-to must be an email address."))
		return
	}
	var existingEmail, existingToken string
	_ = a.pool.QueryRow(r.Context(), `SELECT from_email::text, verification_token FROM tenant_sender_identities WHERE tenant_id=$1`,
		p.ActiveTenant.ID).Scan(&existingEmail, &existingToken)
	token := existingToken
	status := "pending"
	if token == "" || !strings.EqualFold(existingEmail, fromEmail) {
		token = newVerificationToken()
	} else {
		var currentStatus string
		_ = a.pool.QueryRow(r.Context(), `SELECT status FROM tenant_sender_identities WHERE tenant_id=$1`,
			p.ActiveTenant.ID).Scan(&currentStatus)
		if currentStatus == "verified" {
			status = "verified"
		}
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO tenant_sender_identities (tenant_id, from_name, from_email, reply_to, verification_token, status)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,$6)
		ON CONFLICT (tenant_id) DO UPDATE SET from_name=EXCLUDED.from_name,
		  from_email=EXCLUDED.from_email, reply_to=EXCLUDED.reply_to,
		  verification_token=EXCLUDED.verification_token, status=EXCLUDED.status,
		  verified_at=CASE WHEN EXCLUDED.status='verified' THEN now() ELSE NULL END, updated_at=now()`,
		p.ActiveTenant.ID, fromName, fromEmail, replyTo, token, status); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
		Action: "tenant.sender_identity_saved", EntityType: "tenant_sender_identity",
		After:         map[string]any{"from_email": fromEmail, "status": status},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]any{"status": status, "verification_token": token,
		"record_name": "_sewio-sender." + domain, "expected_value": token}, nil)
}

func (a *API) handleVerifySenderIdentity(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var fromEmail, token string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT from_email::text, verification_token FROM tenant_sender_identities WHERE tenant_id=$1`,
		p.ActiveTenant.ID).Scan(&fromEmail, &token); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	domain := fromEmail[strings.Index(fromEmail, "@")+1:]
	values, err := lookupTXT("_sewio-sender." + domain)
	verified := false
	if err == nil {
		for _, value := range values {
			if strings.Contains(value, token) {
				verified = true
				break
			}
		}
	}
	status := "failed"
	if verified {
		status = "verified"
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE tenant_sender_identities SET status=$2::varchar, last_checked_at=now(),
		  verified_at=CASE WHEN $2::text='verified' THEN now() ELSE verified_at END, updated_at=now()
		WHERE tenant_id=$1`, p.ActiveTenant.ID, status); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": status, "from_email": fromEmail,
		"record_name": "_sewio-sender." + domain, "expected_value": token}, nil)
}

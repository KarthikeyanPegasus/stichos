package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestTrustCentreDPADSARAndAuditCoverage(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "trust@sewio.test", "SuperSecret123", "Trust Owner", "Trust Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID

	resp, body := env.do(t, http.MethodGet, "/api/v1/compliance/status", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"not_certified"`) ||
		!strings.Contains(string(body), `"dsar"`) {
		t.Fatalf("compliance status: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/compliance/subprocessors", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Razorpay") ||
		!strings.Contains(string(body), "Managed PostgreSQL") {
		t.Fatalf("subprocessors: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dpa/accept", token, map[string]any{
		"version": currentDPAVersion, "signatory_name": "Trust Owner",
		"signatory_email": "legal@trust.test", "accepted": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("accept DPA: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/compliance/status", token, nil)
	if !strings.Contains(string(body), `"accepted":true`) {
		t.Fatalf("DPA not reflected in status: %s", body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dpa/accept", token, map[string]any{
		"version": "2000-01-01", "signatory_name": "Trust Owner",
		"signatory_email": "legal@trust.test", "accepted": true,
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("stale DPA version: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Data Subject", "customer_type": "person", "email": "subject@example.com",
		"phone": "+919876543210",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dsar", token, map[string]any{
		"subject_type": "customer", "subject_id": customerOut.Data.ID,
		"request_type": "export", "reason": "Customer emailed a data-access request",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create export DSAR: %d %s", resp.StatusCode, body)
	}
	var dsarOut struct {
		Data dsarRecord `json:"data"`
	}
	_ = json.Unmarshal(body, &dsarOut)
	exportID := dsarOut.Data.ID
	if dsarOut.Data.Status != "pending" || !strings.HasPrefix(dsarOut.Data.RequestNumber, "DSAR-") {
		t.Fatalf("unexpected DSAR: %+v", dsarOut.Data)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dsar/"+exportID+"/execute", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"completed"`) ||
		!strings.Contains(string(body), "subject@example.com") {
		t.Fatalf("execute export: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dsar", token, map[string]any{
		"subject_type": "customer", "subject_id": customerOut.Data.ID,
		"request_type": "anonymise", "reason": "Customer requested erasure under DPDP",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create erase DSAR: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &dsarOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dsar/"+dsarOut.Data.ID+"/execute", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "retention_note") {
		t.Fatalf("execute erase: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customers/"+customerOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Erased customer") ||
		strings.Contains(string(body), "subject@example.com") {
		t.Fatalf("customer not anonymised: %d %s", resp.StatusCode, body)
	}

	// Staff cannot erase themselves through the workflow.
	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dsar", token, map[string]any{
		"subject_type": "staff_user", "subject_id": reg.Data.User.ID,
		"request_type": "anonymise", "reason": "Self erase attempt",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create self DSAR: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &dsarOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/dsar/"+dsarOut.Data.ID+"/execute", token, map[string]any{})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "DSAR_SELF") {
		t.Fatalf("self erase: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/compliance/dsar", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "privacy") && !strings.Contains(string(body), "DSAR-") {
		t.Fatalf("list DSAR: %d %s", resp.StatusCode, body)
	}
	var dsarCount, auditCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM data_subject_requests WHERE tenant_id=$1`, tenantID).Scan(&dsarCount); err != nil {
		t.Fatalf("dsar count: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action LIKE 'privacy.dsar.%'`,
		tenantID).Scan(&auditCount); err != nil {
		t.Fatalf("audit count: %v", err)
	}
	if dsarCount != 3 || auditCount < 2 {
		t.Fatalf("dsar=%d audit=%d", dsarCount, auditCount)
	}

	// Staff data exports are audited for G-113.
	resp, body = env.do(t, http.MethodPost, "/api/v1/exports", token, map[string]any{
		"dataset": "customers", "format": "csv",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("export: %d %s", resp.StatusCode, body)
	}
	var exportAudit int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='data.exported'`,
		tenantID).Scan(&exportAudit); err != nil {
		t.Fatalf("export audit: %v", err)
	}
	if exportAudit != 1 {
		t.Fatalf("export audit rows = %d, want 1", exportAudit)
	}

	// Platform admins can see which tenants accepted the DPA.
	admin := env.register(t, "trust-admin@sewio.test", "SuperSecret123", "Trust Admin", "Trust Admin Works")
	if _, err := env.pool.Exec(t.Context(), `INSERT INTO platform_admins (user_id) VALUES ($1)`, admin.Data.User.ID); err != nil {
		t.Fatalf("grant platform admin: %v", err)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/dpa-acceptances", admin.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Trust Works") ||
		!strings.Contains(string(body), "legal@trust.test") {
		t.Fatalf("platform DPA acceptances: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/platform/dpa-acceptances", token, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin DPA acceptances = %d, want 403", resp.StatusCode)
	}
}

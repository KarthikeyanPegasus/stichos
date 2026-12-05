package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestSampleRequestApprovalAndRevisionFlow(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "samples@sewio.test", "SuperSecret123", "Sample Owner", "Sample Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name, status) VALUES ($1,'CUS-SMP','Sample Buyer','active')
		RETURNING id`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/samples", token, map[string]any{
		"customer_id": customerID, "style_name": "Autumn kurta", "description": "Block print, 3 colours",
		"requested_date": "2026-12-01", "due_date": "2026-12-10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sample: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Data sample `json:"data"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	sampleID := created.Data.ID
	if created.Data.Status != "requested" || created.Data.CurrentRevision != 1 ||
		!strings.HasPrefix(created.Data.SampleNumber, "SMP-") || created.Data.CustomerName == nil {
		t.Fatalf("created sample = %+v", created.Data)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/samples/"+sampleID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"revision_number":1`) ||
		!strings.Contains(string(body), `"status":"draft"`) {
		t.Fatalf("sample detail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/samples/"+sampleID+"/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"submitted"`) {
		t.Fatalf("submit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/samples/"+sampleID+"/decision", token, map[string]any{
		"decision": "reject", "notes": "Neckline needs rework",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"rejected"`) {
		t.Fatalf("reject: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/samples/"+sampleID+"/revisions", token, map[string]any{
		"notes": "Revised neckline and trim",
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"revision_number":2`) {
		t.Fatalf("revision: %d %s", resp.StatusCode, body)
	}
	var status string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM samples WHERE tenant_id=$1 AND id=$2`,
		tenantID, sampleID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "in_development" {
		t.Fatalf("sample status after revision = %s", status)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/samples/"+sampleID+"/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resubmit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/samples/"+sampleID+"/decision", token, map[string]any{
		"decision": "approve", "notes": "Approved for production",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
		t.Fatalf("approve: %d %s", resp.StatusCode, body)
	}
	var sampleStatus, revisionStatus string
	var rejection *string
	if err := env.pool.QueryRow(ctx, `SELECT status, rejection_reason FROM samples WHERE tenant_id=$1 AND id=$2`,
		tenantID, sampleID).Scan(&sampleStatus, &rejection); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM sample_revisions WHERE tenant_id=$1 AND sample_id=$2 AND revision_number=2`,
		tenantID, sampleID).Scan(&revisionStatus); err != nil {
		t.Fatal(err)
	}
	if sampleStatus != "approved" || revisionStatus != "approved" || rejection != nil {
		t.Fatalf("final sample=%s revision=%s rejection=%v", sampleStatus, revisionStatus, rejection)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/samples?status=approved&q=Autumn", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "SMP-") {
		t.Fatalf("list samples: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/samples/"+sampleID+"/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("submit approved sample: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action LIKE 'sample.%'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 6 {
		t.Fatalf("sample audit rows = %d", audits)
	}
}

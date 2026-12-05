package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDunningRemindersAreQueuedAndIdempotent(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "dunning@sewio.test", "SuperSecret123", "Dunning Owner", "Dunning Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Overdue Buyer", "customer_type": "business", "email": "overdue@example.com",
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
	due := time.Now().AddDate(0, 0, -10).Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": due, "due_date": due,
		"lines": []map[string]any{{"description": "Fabric", "quantity": "1",
			"unit_rate": "1000", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, _ = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/dunning/rules", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "On due date") ||
		!strings.Contains(string(body), "Overdue 15 days") {
		t.Fatalf("rules: %d %s", resp.StatusCode, body)
	}
	// Dry run reports work without writing.
	resp, body = env.do(t, http.MethodPost, "/api/v1/dunning/run", token, map[string]any{"dry_run": true})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"considered":3`) {
		t.Fatalf("dry run: %d %s", resp.StatusCode, body)
	}
	var logs int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM dunning_log WHERE tenant_id=$1`, tenantID).Scan(&logs); err != nil {
		t.Fatal(err)
	}
	if logs != 0 {
		t.Fatalf("dry run wrote %d logs", logs)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/dunning/run", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"queued":3`) {
		t.Fatalf("run: %d %s", resp.StatusCode, body)
	}
	var emails, notifications, audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM buyer_email_outbox WHERE tenant_id=$1 AND template_key='tenant.invoice_reminder'`, tenantID).Scan(&emails); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE tenant_id=$1 AND event_key='billing.invoice_reminder'`, tenantID).Scan(&notifications); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM dunning_log WHERE tenant_id=$1`, tenantID).Scan(&logs); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='billing.dunning_run'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if emails != 3 || notifications != 3 || logs != 3 || audits != 1 {
		t.Fatalf("emails=%d notifications=%d logs=%d audits=%d", emails, notifications, logs, audits)
	}
	var payload string
	if err := env.pool.QueryRow(ctx, `
		SELECT payload::text FROM buyer_email_outbox
		WHERE tenant_id=$1 ORDER BY created_at LIMIT 1`, tenantID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, `INV-00001`) || !strings.Contains(payload, `"days_overdue": 10`) ||
		strings.Contains(payload, "{{invoice_number}}") {
		t.Fatalf("payload: %s", payload)
	}

	// Re-running does not duplicate reminders for the same rule.
	resp, body = env.do(t, http.MethodPost, "/api/v1/dunning/run", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"queued":0`) {
		t.Fatalf("second run: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/dunning/log?invoice_id="+invoiceOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Overdue 7 days") {
		t.Fatalf("log: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/dunning/rules", token, map[string]any{
		"rules": []map[string]any{{"name": "Too late", "days_offset": 999, "enabled": true}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad rule: %d %s", resp.StatusCode, body)
	}
}

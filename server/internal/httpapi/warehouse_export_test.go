package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestWarehouseNDJSONAndScheduledExportEmail(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "warehouse@sewio.test", "SuperSecret123", "Warehouse Owner", "Warehouse Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "BI Buyer", "email": "bi@buyer.test",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/warehouse-export/customers?limit=10", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "ndjson") {
		t.Fatalf("warehouse export: %d %s", resp.StatusCode, body)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 1 {
		t.Fatalf("ndjson lines = %d: %s", len(lines), body)
	}
	var row map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &row); err != nil || row["name"] != "BI Buyer" {
		t.Fatalf("ndjson row: %v %s", err, lines[0])
	}
	resp, _ = env.do(t, http.MethodGet, "/api/v1/warehouse-export/nope", token, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown dataset = %d", resp.StatusCode)
	}

	// A schedule with an email recipient queues the export email.
	resp, body = env.do(t, http.MethodPost, "/api/v1/scheduled-exports", token, map[string]any{
		"dataset": "customers", "format": "csv", "frequency": "daily", "email": "finance@example.com",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("schedule: %d %s", resp.StatusCode, body)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE scheduled_exports SET next_run_at=now()-interval '1 minute' WHERE tenant_id=$1`, tenantID); err != nil {
		t.Fatalf("due schedule: %v", err)
	}
	if err := scheduler.NewWorker(env.pool, scheduler.WithBaseURL("http://admin.test")).ProcessOnce(context.Background()); err != nil {
		t.Fatalf("scheduler: %v", err)
	}
	var emailCount int
	var template, downloadURL string
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*), COALESCE(max(template_key),''), COALESCE(max(payload->>'download_url'),'')
		FROM buyer_email_outbox WHERE tenant_id=$1`, tenantID).Scan(&emailCount, &template, &downloadURL); err != nil {
		t.Fatalf("export email: %v", err)
	}
	if emailCount != 1 || template != "tenant.scheduled_export" || !strings.HasPrefix(downloadURL, "http://admin.test/api/v1/exports/") {
		t.Fatalf("email count=%d template=%s url=%s", emailCount, template, downloadURL)
	}
}

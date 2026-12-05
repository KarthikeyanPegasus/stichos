package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestLegalHoldsPauseAndResumeRetention(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "legal@sewio.test", "SuperSecret123", "Legal Owner", "Legal Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	if _, err := env.pool.Exec(ctx, `
		INSERT INTO audit_logs (tenant_id, action, entity_type, created_at)
		VALUES ($1,'retention.test.row','test', now() - interval '3 years')`, tenantID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/compliance/legal-holds", token, map[string]any{
		"name": "Litigation hold", "scope": "audit", "matter_ref": "CASE-42",
		"reason": "Preserve audit evidence for pending litigation",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("hold: %d %s", resp.StatusCode, body)
	}
	var hold struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &hold)
	resp, body = env.do(t, http.MethodGet, "/api/v1/compliance/legal-holds", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"scope":"audit"`) ||
		!strings.Contains(string(body), `"status":"active"`) {
		t.Fatalf("list holds: %d %s", resp.StatusCode, body)
	}
	worker := scheduler.NewRetentionWorker(env.pool)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("retention with hold: %v", err)
	}
	var retained int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='retention.test.row'`, tenantID).Scan(&retained); err != nil {
		t.Fatal(err)
	}
	if retained != 1 {
		t.Fatalf("held audit row was deleted")
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/compliance/legal-holds/"+hold.Data.ID+"/release", token,
		map[string]any{"notes": "Matter closed"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("release: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/compliance/legal-holds", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"released"`) ||
		!strings.Contains(string(body), "Matter closed") {
		t.Fatalf("released list: %d %s", resp.StatusCode, body)
	}
	// The held row is now old enough for retention, but the audit row from the
	// release action remains because it is recent.
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("retention after release: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='retention.test.row'`, tenantID).Scan(&retained); err != nil {
		t.Fatal(err)
	}
	if retained != 0 {
		t.Fatalf("expired audit row was not deleted after release")
	}
	var holds int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM legal_holds WHERE tenant_id=$1 AND status='released'`, tenantID).Scan(&holds); err != nil {
		t.Fatal(err)
	}
	if holds != 1 {
		t.Fatalf("released holds = %d", holds)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action IN ('compliance.legal_hold_placed','compliance.legal_hold_released')`,
		tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 2 {
		t.Fatalf("hold audits = %d", audits)
	}
	var releasedAt *time.Time
	if err := env.pool.QueryRow(ctx, `SELECT released_at FROM legal_holds WHERE tenant_id=$1 AND id=$2`, tenantID, hold.Data.ID).Scan(&releasedAt); err != nil {
		t.Fatal(err)
	}
	if releasedAt == nil {
		t.Fatal("released_at not set")
	}
}

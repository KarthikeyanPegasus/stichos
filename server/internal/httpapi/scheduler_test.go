package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestScheduledExportDelivery(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "schedule@sewio.test", "SuperSecret123", "Schedule Owner", "Schedule Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/scheduled-exports", token, map[string]any{
		"dataset": "customers", "format": "xlsx", "frequency": "daily",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("schedule: %d %s", resp.StatusCode, body)
	}
	if _, err := env.pool.Exec(context.Background(), `UPDATE scheduled_exports SET next_run_at=now()-interval '1 minute'`); err != nil {
		t.Fatalf("due schedule: %v", err)
	}
	if err := scheduler.NewWorker(env.pool).ProcessOnce(context.Background()); err != nil {
		t.Fatalf("scheduler: %v", err)
	}
	var exportCount, notificationCount int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM export_jobs WHERE tenant_id=$1 AND format='xlsx'`,
		reg.Data.ActiveTenant.ID).Scan(&exportCount); err != nil {
		t.Fatalf("export count: %v", err)
	}
	if exportCount != 1 {
		t.Fatalf("export count = %d, want 1", exportCount)
	}
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM notifications WHERE tenant_id=$1 AND event_key='report.export.ready'`,
		reg.Data.ActiveTenant.ID).Scan(&notificationCount); err != nil {
		t.Fatalf("notification count: %v", err)
	}
	if notificationCount != 1 {
		t.Fatalf("notification count = %d, want 1", notificationCount)
	}
	var nextRun *string
	_ = env.pool.QueryRow(context.Background(), `SELECT next_run_at::text FROM scheduled_exports WHERE tenant_id=$1`,
		reg.Data.ActiveTenant.ID).Scan(&nextRun)
	if nextRun == nil {
		t.Fatal("next run was not scheduled")
	}
}

package httpapi

import (
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestRetentionWorkerRemovesOldOperationalRecords(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "retention@sewio.test", "SuperSecret123", "Retention Owner", "Retention Works")
	tenantID := registered.Data.ActiveTenant.ID
	userID := registered.Data.User.ID

	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, read_at, created_at)
		VALUES ($1,$2,'order.created','Old read notification','Old', now() - interval '100 days', now() - interval '100 days'),
		       ($1,$2,'order.created','Recent unread notification','New', NULL, now())`,
		tenantID, userID); err != nil {
		t.Fatalf("seed notifications: %v", err)
	}
	if err := scheduler.NewRetentionWorker(env.pool).ProcessOnce(t.Context()); err != nil {
		t.Fatalf("retention run: %v", err)
	}
	var oldCount, newCount int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FILTER (WHERE title = 'Old read notification'),
		       count(*) FILTER (WHERE title = 'Recent unread notification')
		FROM notifications WHERE tenant_id = $1`, tenantID).Scan(&oldCount, &newCount); err != nil {
		t.Fatalf("count notifications: %v", err)
	}
	if oldCount != 0 {
		t.Fatalf("old notification was retained")
	}
	if newCount != 1 {
		t.Fatalf("recent notification was removed")
	}
}

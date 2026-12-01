package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/notifications"
	"github.com/sewio/sewio/internal/notify"
)

type fakeSender struct {
	messages []notify.Message
	fail     bool
}

func (f *fakeSender) Channel() string { return "email" }
func (f *fakeSender) Send(_ context.Context, message notify.Message) (string, error) {
	if f.fail {
		return "", context.DeadlineExceeded
	}
	f.messages = append(f.messages, message)
	return "fake-1", nil
}

func TestExternalNotificationDeliveryRetriesAndIdempotency(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "delivery@sewio.test", "SuperSecret123", "Delivery Owner", "Delivery Works")
	ctx := context.Background()

	// Notification worker enqueues email when the rule requests it and the user opted in.
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO notification_rules (tenant_id, event_key, enabled, channels)
		VALUES ($1,'order.created',true,'["in_app","email"]'::jsonb)`, reg.Data.ActiveTenant.ID); err != nil {
		t.Fatalf("rule: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO notification_preferences (tenant_id, user_id, event_group, in_app, email)
		VALUES ($1,$2,'order',true,true)`, reg.Data.ActiveTenant.ID, reg.Data.User.ID); err != nil {
		t.Fatalf("preference: %v", err)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", reg.Data.SessionToken, map[string]any{"name": "Delivery Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", reg.Data.SessionToken, map[string]any{
		"customer_id":            customerOut.Data.ID,
		"received_date":          time.Now().Format("2006-01-02"),
		"promised_delivery_date": time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
		"lines":                  []map[string]string{{"description": "Delivery test", "quantity": "1", "unit_rate": "100"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("order: %d %s", resp.StatusCode, body)
	}
	if err := notifications.NewWorker(env.pool, "email").ProcessOnce(ctx); err != nil {
		t.Fatalf("notification worker: %v", err)
	}
	var deliveryID string
	var destination string
	if err := env.pool.QueryRow(ctx, `
		SELECT id, destination_ref FROM notification_deliveries
		WHERE tenant_id=$1 AND channel='email'`, reg.Data.ActiveTenant.ID).Scan(&deliveryID, &destination); err != nil {
		t.Fatalf("delivery enqueue: %v", err)
	}
	if destination != "delivery@sewio.test" {
		t.Fatalf("destination = %q", destination)
	}

	sender := &fakeSender{}
	worker := notify.NewDeliveryWorker(env.pool, map[string]notify.Sender{"email": sender})
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("delivery worker: %v", err)
	}
	if len(sender.messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(sender.messages))
	}
	var status string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM notification_deliveries WHERE id=$1`, deliveryID).Scan(&status); err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != "sent" {
		t.Fatalf("status = %q, want sent", status)
	}
	// Running again must not duplicate the already-sent delivery.
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("second delivery run: %v", err)
	}
	if len(sender.messages) != 1 {
		t.Fatalf("delivery was duplicated: %d messages", len(sender.messages))
	}

	// A failing provider schedules a retry rather than duplicating or dropping.
	if _, err := env.pool.Exec(ctx, `
		UPDATE notification_deliveries SET status='queued', next_attempt_at=now()-interval '1 minute',
		       attempts=0, error_code=NULL WHERE id=$1`, deliveryID); err != nil {
		t.Fatalf("reset delivery: %v", err)
	}
	failing := &fakeSender{fail: true}
	failWorker := notify.NewDeliveryWorker(env.pool, map[string]notify.Sender{"email": failing})
	if err := failWorker.ProcessOnce(ctx); err != nil {
		t.Fatalf("failing worker: %v", err)
	}
	var attempts int
	var retryStatus string
	if err := env.pool.QueryRow(ctx, `
		SELECT attempts, status FROM notification_deliveries WHERE id=$1`, deliveryID).Scan(&attempts, &retryStatus); err != nil {
		t.Fatalf("retry status: %v", err)
	}
	if attempts != 1 || retryStatus != "queued" {
		t.Fatalf("retry state attempts=%d status=%s", attempts, retryStatus)
	}
}

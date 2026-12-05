package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestSubscriptionLifecycleWorker(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "lifecycle@sewio.test", "SuperSecret123", "Lifecycle Owner", "Lifecycle Works")
	ctx := context.Background()
	tenantID := reg.Data.ActiveTenant.ID

	if _, err := env.pool.Exec(ctx, `
		UPDATE subscriptions SET status='trial', trial_end=now()-interval '1 hour' WHERE tenant_id=$1`, tenantID); err != nil {
		t.Fatalf("expire trial: %v", err)
	}
	worker := scheduler.NewLifecycleWorker(env.pool)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("lifecycle worker: %v", err)
	}
	var status string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&status); err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != "expired" {
		t.Fatalf("trial status = %q, want expired", status)
	}
	var eventCount int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM subscription_events WHERE tenant_id=$1 AND event_type='trial_expired'`, tenantID).Scan(&eventCount); err != nil {
		t.Fatalf("trial event: %v", err)
	}
	if eventCount != 1 {
		t.Fatalf("trial_expired events = %d", eventCount)
	}

	if _, err := env.pool.Exec(ctx, `
		UPDATE subscriptions SET status='active', period_end=now()-interval '30 days' WHERE tenant_id=$1`, tenantID); err != nil {
		t.Fatalf("past due: %v", err)
	}
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("lifecycle worker second run: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT status FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&status); err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != "suspended" {
		t.Fatalf("subscription status = %q, want suspended", status)
	}
	var tenantStatus string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM tenants WHERE id=$1`, tenantID).Scan(&tenantStatus); err != nil {
		t.Fatalf("tenant status: %v", err)
	}
	if tenantStatus != "suspended" {
		t.Fatalf("tenant status = %q, want suspended", tenantStatus)
	}
	resp, _ := env.do(t, http.MethodGet, "/api/v1/customers", reg.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusConflict && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("suspended tenant access = %d", resp.StatusCode)
	}
}

func TestSubscriptionRenewalDunningAndCancellation(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "renewal@sewio.test", "SuperSecret123", "Renewal Owner", "Renewal Works")
	ctx := t.Context()
	tenantID := reg.Data.ActiveTenant.ID
	token := reg.Data.SessionToken

	if _, err := env.pool.Exec(ctx, `
		UPDATE subscriptions SET status='active', period_end=now()-interval '1 day', cancel_at_period_end=false
		WHERE tenant_id=$1`, tenantID); err != nil {
		t.Fatalf("prepare renewal: %v", err)
	}
	worker := scheduler.NewLifecycleWorker(env.pool)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("renewal run: %v", err)
	}
	var status string
	if err := env.pool.QueryRow(ctx, `SELECT status FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&status); err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != "past_due" {
		t.Fatalf("renewal status = %s, want past_due", status)
	}
	var invoices, notifications int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM subscription_invoices WHERE tenant_id=$1 AND status='issued'`, tenantID).Scan(&invoices); err != nil {
		t.Fatalf("invoice: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE tenant_id=$1 AND event_key='subscription.payment_due'`, tenantID).Scan(&notifications); err != nil {
		t.Fatalf("notifications: %v", err)
	}
	if invoices != 1 || notifications == 0 {
		t.Fatalf("renewal invoices=%d notifications=%d", invoices, notifications)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/settings/subscription/cancel", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel: %d %s", resp.StatusCode, body)
	}
	var cancelAtEnd bool
	_ = env.pool.QueryRow(ctx, `SELECT cancel_at_period_end FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&cancelAtEnd)
	if !cancelAtEnd {
		t.Fatal("cancellation not scheduled")
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/subscription/resume", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resume: %d %s", resp.StatusCode, body)
	}
	_ = env.pool.QueryRow(ctx, `SELECT cancel_at_period_end FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&cancelAtEnd)
	if cancelAtEnd {
		t.Fatal("cancellation not reversed")
	}

	// A future period end with cancellation scheduled becomes cancelled.
	if _, err := env.pool.Exec(ctx, `
		UPDATE subscriptions SET status='active', period_end=now()-interval '1 hour', cancel_at_period_end=true
		WHERE tenant_id=$1`, tenantID); err != nil {
		t.Fatalf("prepare cancel: %v", err)
	}
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("cancel run: %v", err)
	}
	_ = env.pool.QueryRow(ctx, `SELECT status FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&status)
	if status != "cancelled" {
		t.Fatalf("cancel status = %s, want cancelled", status)
	}
}

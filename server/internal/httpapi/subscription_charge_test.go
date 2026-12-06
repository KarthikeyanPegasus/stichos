package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sewio/sewio/internal/billing"
	"github.com/sewio/sewio/internal/scheduler"
)

func TestSubscriptionAutomaticChargeAndRetry(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "charges@sewio.test", "SuperSecret123", "Charge Owner", "Charge Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	if _, err := env.pool.Exec(ctx, `
		UPDATE subscriptions SET status='active', period_end=now()-interval '1 day',
		       cancel_at_period_end=false, dunning_attempts=0, last_dunning_at=NULL
		WHERE tenant_id=$1`, tenantID); err != nil {
		t.Fatalf("prepare renewal: %v", err)
	}
	charger := billing.New(env.pool, nil, env.cfg.FrontendURL)
	worker := scheduler.NewLifecycleWorker(env.pool, scheduler.WithCharger(charger))
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("lifecycle with charging: %v", err)
	}

	var invoiceID, invoiceStatus string
	var retryCount int
	var nextRetry *time.Time
	if err := env.pool.QueryRow(ctx, `
		SELECT id, status, retry_count, next_retry_at FROM subscription_invoices
		WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`, tenantID).
		Scan(&invoiceID, &invoiceStatus, &retryCount, &nextRetry); err != nil {
		t.Fatalf("renewal invoice: %v", err)
	}
	if invoiceStatus != "issued" || retryCount != 1 || nextRetry == nil {
		t.Fatalf("invoice status=%s retry=%d next=%v", invoiceStatus, retryCount, nextRetry)
	}
	if !nextRetry.After(time.Now().Add(20 * time.Hour)) {
		t.Fatalf("next retry not scheduled with backoff: %v", nextRetry)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/subscription/charge-attempts", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"failed"`) ||
		!strings.Contains(string(body), "No platform payment provider is configured") {
		t.Fatalf("charge attempts: %d %s", resp.StatusCode, body)
	}
	var attemptsOut struct {
		Data []subscriptionChargeAttempt `json:"data"`
	}
	_ = json.Unmarshal(body, &attemptsOut)
	if len(attemptsOut.Data) != 1 || attemptsOut.Data[0].AttemptNumber != 1 {
		t.Fatalf("unexpected attempts: %+v", attemptsOut.Data)
	}

	// Manual retry records another attempt even when no provider is connected.
	resp, body = env.do(t, http.MethodPost,
		"/api/v1/settings/subscription/invoices/"+invoiceID+"/retry", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"failed"`) ||
		!strings.Contains(string(body), `"attempt_number":2`) {
		t.Fatalf("manual retry: %d %s", resp.StatusCode, body)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT retry_count FROM subscription_invoices WHERE tenant_id=$1 AND id=$2`,
		tenantID, invoiceID).Scan(&retryCount); err != nil {
		t.Fatalf("retry count: %v", err)
	}
	if retryCount != 2 {
		t.Fatalf("retry count = %d, want 2", retryCount)
	}

	// Settling the invoice re-activates the workspace and clears the queue.
	if err := charger.MarkInvoicePaid(ctx, tenantID, invoiceID); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	var status string
	var dunning int
	if err := env.pool.QueryRow(ctx, `
		SELECT status, dunning_attempts FROM subscriptions WHERE tenant_id=$1`, tenantID).
		Scan(&status, &dunning); err != nil {
		t.Fatalf("subscription after payment: %v", err)
	}
	if status != "active" || dunning != 0 {
		t.Fatalf("subscription status=%s dunning=%d", status, dunning)
	}
	resp, body = env.do(t, http.MethodPost,
		"/api/v1/settings/subscription/invoices/"+invoiceID+"/retry", token, map[string]any{})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "INVOICE_NOT_PAYABLE") {
		t.Fatalf("retry paid invoice: %d %s", resp.StatusCode, body)
	}

	var auditCount, paidAttempts int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE tenant_id=$1 AND action='subscription.charge.paid'`, tenantID).Scan(&auditCount); err != nil {
		t.Fatalf("audit count: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM subscription_charge_attempts
		WHERE tenant_id=$1 AND invoice_id=$2 AND status='paid'`, tenantID, invoiceID).Scan(&paidAttempts); err != nil {
		t.Fatalf("paid attempts: %v", err)
	}
	if auditCount != 1 || paidAttempts != 2 {
		t.Fatalf("audit=%d paid attempts=%d", auditCount, paidAttempts)
	}
}

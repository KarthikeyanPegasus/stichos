package scheduler

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/billing"
)

// LifecycleWorker applies time-based subscription transitions: expired trials
// and suspension after the seven-day grace period.
type LifecycleWorker struct {
	pool          *pgxpool.Pool
	interval      time.Duration
	charger       *billing.Charger
	supplierState string
}

type Option func(*LifecycleWorker)

// WithCharger enables automatic renewal charging and retry. Without it the
// worker still creates invoices and dunning reminders but records no attempts.
func WithCharger(charger *billing.Charger) Option {
	return func(w *LifecycleWorker) { w.charger = charger }
}

// WithSupplierState sets the platform GST state code used to split renewal tax.
func WithSupplierState(state string) Option {
	return func(w *LifecycleWorker) { w.supplierState = state }
}

func NewLifecycleWorker(pool *pgxpool.Pool, opts ...Option) *LifecycleWorker {
	worker := &LifecycleWorker{pool: pool, interval: 5 * time.Minute, supplierState: "33"}
	for _, opt := range opts {
		opt(worker)
	}
	return worker
}

func (w *LifecycleWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "subscription_lifecycle")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("subscription_lifecycle", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "subscription lifecycle worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

func (w *LifecycleWorker) ProcessOnce(ctx context.Context) error {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	rows, err := tx.Query(ctx, `
		UPDATE subscriptions SET status='expired', updated_at=now()
		WHERE status='trial' AND trial_end IS NOT NULL AND trial_end < now()
		RETURNING id, tenant_id`)
	if err != nil {
		return err
	}
	type changed struct{ subID, tenantID string }
	var expiredTrials []changed
	for rows.Next() {
		var c changed
		if err := rows.Scan(&c.subID, &c.tenantID); err != nil {
			rows.Close()
			return err
		}
		expiredTrials = append(expiredTrials, c)
	}
	rows.Close()
	for _, c := range expiredTrials {
		if err := recordLifecycle(ctx, tx, c.tenantID, c.subID, "trial_expired"); err != nil {
			return err
		}
	}

	// Cancel-at-period-end subscriptions.
	rows, err = tx.Query(ctx, `
		UPDATE subscriptions SET status='cancelled', updated_at=now()
		WHERE status='active' AND cancel_at_period_end AND period_end IS NOT NULL AND period_end < now()
		RETURNING id, tenant_id`)
	if err != nil {
		return err
	}
	var cancelledSubs []changed
	for rows.Next() {
		var c changed
		if err := rows.Scan(&c.subID, &c.tenantID); err != nil {
			rows.Close()
			return err
		}
		cancelledSubs = append(cancelledSubs, c)
	}
	rows.Close()
	for _, c := range cancelledSubs {
		if err := recordLifecycle(ctx, tx, c.tenantID, c.subID, "subscription_cancelled"); err != nil {
			return err
		}
	}

	// Active subscriptions past their period become past due, with a renewal invoice.
	rows, err = tx.Query(ctx, `
		UPDATE subscriptions SET status='past_due', dunning_attempts=1,
		       last_dunning_at=now(), updated_at=now()
		WHERE status='active' AND period_end IS NOT NULL AND period_end < now()
		  AND NOT cancel_at_period_end
		RETURNING id, tenant_id`)
	if err != nil {
		return err
	}
	var dueSubs []changed
	for rows.Next() {
		var d changed
		if err := rows.Scan(&d.subID, &d.tenantID); err != nil {
			rows.Close()
			return err
		}
		dueSubs = append(dueSubs, d)
	}
	rows.Close()
	for _, d := range dueSubs {
		if err := createRenewalInvoice(ctx, tx, d.tenantID, d.subID, w.supplierState); err != nil {
			return err
		}
		if err := recordLifecycle(ctx, tx, d.tenantID, d.subID, "renewal_due"); err != nil {
			return err
		}
		if err := notifyTenantSubscribers(ctx, tx, d.tenantID, "Subscription payment due",
			"Your Sewio subscription has passed its renewal date. Pay the renewal invoice to avoid suspension."); err != nil {
			return err
		}
	}

	// Dunning retries every three days, up to three reminders.
	rows, err = tx.Query(ctx, `
		UPDATE subscriptions SET dunning_attempts=dunning_attempts+1, last_dunning_at=now(), updated_at=now()
		WHERE status='past_due' AND dunning_attempts < 3
		  AND (last_dunning_at IS NULL OR last_dunning_at < now() - interval '3 days')
		RETURNING id, tenant_id`)
	if err != nil {
		return err
	}
	var dunning []changed
	for rows.Next() {
		var d changed
		if err := rows.Scan(&d.subID, &d.tenantID); err != nil {
			rows.Close()
			return err
		}
		dunning = append(dunning, d)
	}
	rows.Close()
	for _, d := range dunning {
		if err := recordLifecycle(ctx, tx, d.tenantID, d.subID, "payment_reminder"); err != nil {
			return err
		}
		if err := notifyTenantSubscribers(ctx, tx, d.tenantID, "Subscription payment reminder",
			"Your Sewio subscription is still past due. Please pay the renewal invoice to keep the workspace active."); err != nil {
			return err
		}
	}

	rows, err = tx.Query(ctx, `
		UPDATE subscriptions SET status='suspended', updated_at=now()
		WHERE status IN ('active','past_due') AND period_end IS NOT NULL
		  AND period_end < now() - interval '7 days'
		RETURNING id, tenant_id`)
	if err != nil {
		return err
	}
	var suspendedSubs []changed
	for rows.Next() {
		var s changed
		if err := rows.Scan(&s.subID, &s.tenantID); err != nil {
			rows.Close()
			return err
		}
		suspendedSubs = append(suspendedSubs, s)
	}
	rows.Close()
	for _, s := range suspendedSubs {
		if err := recordLifecycle(ctx, tx, s.tenantID, s.subID, "subscription_suspended"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tenants SET status='suspended' WHERE id=$1`, s.tenantID); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return w.chargeDue(ctx)
}

// chargeDue attempts every issued subscription invoice whose retry window has
// arrived. Errors are logged by the worker loop; one tenant failure must not
// stop other tenants from being charged.
func (w *LifecycleWorker) chargeDue(ctx context.Context) error {
	if w.charger == nil {
		return nil
	}
	rows, err := w.pool.Query(ctx, `
		SELECT tenant_id, id FROM subscription_invoices
		WHERE status='issued' AND next_retry_at IS NOT NULL AND next_retry_at <= now()
		  AND retry_count < 4
		ORDER BY next_retry_at LIMIT 50`)
	if err != nil {
		return err
	}
	type due struct{ tenantID, invoiceID string }
	var invoices []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.tenantID, &d.invoiceID); err != nil {
			rows.Close()
			return err
		}
		invoices = append(invoices, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, invoice := range invoices {
		if _, err := w.charger.Attempt(ctx, invoice.tenantID, invoice.invoiceID); err != nil && ctx.Err() == nil {
			slog.Error("subscription charge attempt", "invoice", invoice.invoiceID, "error", err)
		}
	}
	return nil
}

func recordLifecycle(ctx context.Context, tx pgx.Tx, tenantID, subscriptionID, event string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
		VALUES ($1,$2,$3,'{}'::jsonb)`, tenantID, subscriptionID, event); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,$2,'subscription',$3,$4)`, tenantID, event, subscriptionID,
		map[string]any{"event": event}); err != nil {
		return err
	}
	return nil
}

func createRenewalInvoice(ctx context.Context, tx pgx.Tx, tenantID, subscriptionID, supplierState string) error {
	var priceRaw, taxRateRaw, currency, planName, interval string
	var tenantState, gstin string
	if err := tx.QueryRow(ctx, `
		SELECT p.price::text, p.tax_rate::text, p.currency, p.name, p.billing_interval
		FROM subscriptions s JOIN plans p ON p.id = s.plan_id
		WHERE s.tenant_id = $1 AND s.id = $2`, tenantID, subscriptionID).
		Scan(&priceRaw, &taxRateRaw, &currency, &planName, &interval); err != nil {
		return err
	}
	_ = tx.QueryRow(ctx, `
		SELECT COALESCE(address_json->>'state_code', address_json->>'state',''), COALESCE(gstin,'')
		FROM tenant_business_profiles WHERE tenant_id=$1`, tenantID).Scan(&tenantState, &gstin)
	placeOfSupply := strings.ToUpper(strings.TrimSpace(tenantState))
	if len(placeOfSupply) >= 2 {
		placeOfSupply = placeOfSupply[:2]
	} else if len(gstin) >= 2 {
		placeOfSupply = strings.ToUpper(gstin[:2])
	}
	supplyType := "intra"
	supplierState = strings.ToUpper(strings.TrimSpace(supplierState))
	if supplierState != "" && placeOfSupply != "" && placeOfSupply != supplierState {
		supplyType = "inter"
	}
	price := decimal.RequireFromString(priceRaw)
	rate := decimal.RequireFromString(taxRateRaw)
	tax := price.Mul(rate).Div(decimal.NewFromInt(100)).Round(2)
	total := price.Add(tax)
	cgst, sgst, igst := decimal.Zero, decimal.Zero, decimal.Zero
	if supplyType == "inter" {
		igst = tax
	} else {
		cgst = tax.Div(decimal.NewFromInt(2))
		sgst = tax.Sub(cgst)
	}
	periodEnd := "now() + interval '30 days'"
	if interval == "yearly" {
		periodEnd = "now() + interval '1 year'"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO subscription_invoices
			(tenant_id, subscription_id, invoice_number, period_start, period_end,
			 description, subtotal, tax_total, total, currency, status,
			 tax_rate, cgst_total, sgst_total, igst_total, place_of_supply, supply_type)
		VALUES ($1,$2,'SAS-'||lpad(nextval('subscription_invoice_seq')::text,6,'0'),
		        now(), `+periodEnd+`, $3, $4, $5, $6, $7, 'issued',
		        $8, $9, $10, $11, NULLIF($12,''), $13)`,
		tenantID, subscriptionID, "Sewio "+planName+" subscription renewal",
		price.StringFixed(4), tax.StringFixed(4), total.StringFixed(4), currency,
		rate.StringFixed(2), cgst.StringFixed(4), sgst.StringFixed(4), igst.StringFixed(4),
		placeOfSupply, supplyType); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE subscription_invoices SET next_retry_at=now()
		WHERE tenant_id=$1 AND subscription_id=$2 AND status='issued'
		  AND next_retry_at IS NULL`, tenantID, subscriptionID)
	return err
}

func notifyTenantSubscribers(ctx context.Context, tx pgx.Tx, tenantID, title, body string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, priority)
		SELECT $1, tm.user_id, 'subscription.payment_due', $2, $3, 'high'
		FROM tenant_memberships tm
		WHERE tm.tenant_id = $1 AND tm.status = 'active'`, tenantID, title, body)
	return err
}

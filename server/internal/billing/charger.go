// Package billing performs automated SaaS subscription charging. It creates a
// fresh hosted provider checkout for each renewal attempt because Sewio does not
// store card mandates; the provider webhook settles the invoice.
package billing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/integrations"
	"github.com/sewio/sewio/internal/secrets"
)

type Charger struct {
	pool        *pgxpool.Pool
	sealer      *secrets.Sealer
	frontendURL string
}

func New(pool *pgxpool.Pool, sealer *secrets.Sealer, frontendURL string) *Charger {
	return &Charger{pool: pool, sealer: sealer, frontendURL: frontendURL}
}

type Outcome struct {
	InvoiceID     string `json:"invoice_id"`
	AttemptNumber int    `json:"attempt_number"`
	Status        string `json:"status"`
	Provider      string `json:"provider,omitempty"`
	CheckoutURL   string `json:"checkout_url,omitempty"`
	FailureReason string `json:"failure_reason,omitempty"`
}

func (c *Charger) decodeConfig(raw []byte) (map[string]any, error) {
	var sealed string
	if err := json.Unmarshal(raw, &sealed); err == nil && strings.HasPrefix(sealed, "enc:v1:") {
		plain, err := c.sealer.Open([]byte(sealed))
		if err != nil {
			return nil, err
		}
		raw = plain
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	if config == nil {
		config = map[string]any{}
	}
	return config, nil
}

// Attempt charges one issued subscription invoice. A missing provider is
// recorded as a failed attempt with a clear reason rather than silently
// skipped. Provider errors are also recorded and scheduled for retry.
func (c *Charger) Attempt(ctx context.Context, tenantID, invoiceID string) (Outcome, error) {
	var (
		subscriptionID, description, currency, status string
		amount                                        string
		retryCount                                    int
	)
	err := c.pool.QueryRow(ctx, `
		SELECT subscription_id, description, total::text, currency, status, retry_count
		FROM subscription_invoices WHERE tenant_id=$1 AND id=$2`, tenantID, invoiceID).
		Scan(&subscriptionID, &description, &amount, &currency, &status, &retryCount)
	if err != nil {
		return Outcome{}, err
	}
	outcome := Outcome{InvoiceID: invoiceID, AttemptNumber: retryCount + 1}
	if status == "paid" || status == "void" {
		outcome.Status = "noop"
		return outcome, nil
	}
	total, _ := decimal.NewFromString(amount)

	var provider string
	var rawConfig []byte
	err = c.pool.QueryRow(ctx, `
		SELECT provider, config FROM platform_payment_providers
		WHERE enabled ORDER BY provider LIMIT 1`).Scan(&provider, &rawConfig)
	if errors.Is(err, pgx.ErrNoRows) {
		err = c.pool.QueryRow(ctx, `
			SELECT provider, config FROM tenant_integrations
			WHERE tenant_id=$1 AND category='payment' AND enabled
			ORDER BY provider LIMIT 1`, tenantID).Scan(&provider, &rawConfig)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		reason := "No platform payment provider is configured. Configure Razorpay from the platform console to enable automatic charging."
		if err := c.recordFailure(ctx, tenantID, subscriptionID, invoiceID, retryCount+1, "", total, currency, reason, map[string]any{}); err != nil {
			return outcome, err
		}
		outcome.Status = "failed"
		outcome.FailureReason = reason
		return outcome, nil
	}
	if err != nil {
		return outcome, err
	}
	config, err := c.decodeConfig(rawConfig)
	if err != nil {
		reason := "Payment credentials could not be read: " + err.Error()
		if recordErr := c.recordFailure(ctx, tenantID, subscriptionID, invoiceID, retryCount+1, provider, total, currency, reason, map[string]any{}); recordErr != nil {
			return outcome, recordErr
		}
		outcome.Status = "failed"
		outcome.Provider = provider
		outcome.FailureReason = reason
		return outcome, nil
	}
	result, err := integrations.CreateCheckout(ctx, provider, config, integrations.CheckoutRequest{
		InvoiceID:   invoiceID,
		Description: description,
		Amount:      total,
		Currency:    currency,
		SuccessURL:  c.frontendURL + "/?billing=success",
		CancelURL:   c.frontendURL + "/?billing=cancelled",
	})
	if err != nil {
		reason := provider + " rejected the charge: " + err.Error()
		if recordErr := c.recordFailure(ctx, tenantID, subscriptionID, invoiceID, retryCount+1, provider, total, currency, reason, map[string]any{}); recordErr != nil {
			return outcome, recordErr
		}
		outcome.Status = "failed"
		outcome.Provider = provider
		outcome.FailureReason = reason
		return outcome, nil
	}

	var paymentAttemptID string
	if err := c.pool.QueryRow(ctx, `
		INSERT INTO payment_attempts
			(tenant_id, subscription_invoice_id, provider, provider_order_id, amount, currency,
			 status, checkout_url, raw)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		tenantID, invoiceID, provider, result.ProviderOrderID, total.StringFixed(4), currency,
		result.Status, result.CheckoutURL, result.Raw).Scan(&paymentAttemptID); err != nil {
		return outcome, err
	}
	raw, _ := json.Marshal(result.Raw)
	if _, err := c.pool.Exec(ctx, `
		INSERT INTO subscription_charge_attempts
			(tenant_id, subscription_id, invoice_id, attempt_number, provider, status,
			 provider_order_id, checkout_url, amount, currency, payment_attempt_id, raw)
		VALUES ($1,$2,$3,$4,$5,'requires_action',$6,$7,$8,$9,$10,$11)`,
		tenantID, subscriptionID, invoiceID, retryCount+1, provider, result.ProviderOrderID,
		result.CheckoutURL, total.StringFixed(4), currency, paymentAttemptID, raw); err != nil {
		return outcome, err
	}
	if err := c.advanceRetry(ctx, invoiceID, retryCount+1); err != nil {
		return outcome, err
	}
	outcome.Status = "requires_action"
	outcome.Provider = provider
	outcome.CheckoutURL = result.CheckoutURL
	return outcome, nil
}

func (c *Charger) recordFailure(ctx context.Context, tenantID, subscriptionID, invoiceID string, attempt int,
	provider string, amount decimal.Decimal, currency, reason string, raw map[string]any) error {
	if _, err := c.pool.Exec(ctx, `
		INSERT INTO subscription_charge_attempts
			(tenant_id, subscription_id, invoice_id, attempt_number, provider, status, failure_reason,
			 amount, currency, raw)
		VALUES ($1,$2,$3,$4,NULLIF($5,''), 'failed',$6,$7,$8,$9)`,
		tenantID, subscriptionID, invoiceID, attempt, provider, reason,
		amount.StringFixed(4), currency, raw); err != nil {
		return err
	}
	return c.advanceRetry(ctx, invoiceID, attempt)
}

// advanceRetry records the attempt and schedules the next try using a 1/3/7 day
// backoff. After four attempts the invoice stays issued for manual settlement
// and the subscription lifecycle continues to dunning and suspension.
func (c *Charger) advanceRetry(ctx context.Context, invoiceID string, attempt int) error {
	var next *time.Time
	if attempt < 4 {
		delay := 24 * time.Hour
		if attempt == 2 {
			delay = 72 * time.Hour
		}
		if attempt == 3 {
			delay = 7 * 24 * time.Hour
		}
		t := time.Now().Add(delay)
		next = &t
	}
	_, err := c.pool.Exec(ctx, `
		UPDATE subscription_invoices
		SET retry_count=$2, last_attempt_at=now(), next_retry_at=$3
		WHERE id=$1`, invoiceID, attempt, next)
	return err
}

// MarkInvoicePaid settles an invoice from a provider webhook. It re-activates the
// subscription for the invoiced period and clears dunning state.
func (c *Charger) MarkInvoicePaid(ctx context.Context, tenantID, invoiceID string) error {
	return database.WithTx(ctx, c.pool, func(tx pgx.Tx) error {
		var subscriptionID, status string
		var periodStart, periodEnd *time.Time
		err := tx.QueryRow(ctx, `
			SELECT subscription_id, status, period_start, period_end
			FROM subscription_invoices WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, invoiceID).Scan(&subscriptionID, &status, &periodStart, &periodEnd)
		if err != nil {
			return err
		}
		if status == "paid" {
			return nil
		}
		if status == "void" {
			return errors.New("cannot pay a void invoice")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE subscription_invoices SET status='paid', paid_at=now(), next_retry_at=NULL
			WHERE tenant_id=$1 AND id=$2`, tenantID, invoiceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE subscriptions
			SET status='active', dunning_attempts=0, last_dunning_at=NULL,
			    period_start=COALESCE($3, period_start),
			    period_end=COALESCE($4, period_end),
			    updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, subscriptionID, periodStart, periodEnd); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE subscription_charge_attempts SET status='paid'
			WHERE tenant_id=$1 AND invoice_id=$2`, tenantID, invoiceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO subscription_events (tenant_id, subscription_id, event_type, payload)
			VALUES ($1,$2,'renewal_paid',$3)`, tenantID, subscriptionID,
			map[string]any{"invoice_id": invoiceID}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'tenant.subscription_changed','tenant',$1,$2)`,
			tenantID, map[string]any{"invoice_id": invoiceID, "subscription_id": subscriptionID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenantID, Action: "subscription.charge.paid",
			EntityType: "subscription_invoice", EntityID: &invoiceID,
			After: map[string]any{"subscription_id": subscriptionID},
		})
	})
}

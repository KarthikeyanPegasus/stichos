package httpapi

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/numbering"
)

// settleInvoicePayment posts a customer receipt and allocates it to an invoice
// after a provider webhook confirms payment. It is idempotent per attempt.
func (a *API) settleInvoicePayment(ctx context.Context, tenantID, attemptID, invoiceID, provider, providerReference string) error {
	return database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		var receiptID *string
		var amountRaw string
		if err := tx.QueryRow(ctx, `
			SELECT receipt_id::text, amount::text FROM payment_attempts
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, attemptID).
			Scan(&receiptID, &amountRaw); err != nil {
			return err
		}
		if receiptID != nil {
			return nil
		}
		var customerID, status string
		var grandTotal, creditTotal, debitTotal, amountPaid decimal.Decimal
		if err := tx.QueryRow(ctx, `
			SELECT customer_id, status, grand_total, credit_total, debit_total, amount_paid
			FROM sales_invoices WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, invoiceID).
			Scan(&customerID, &status, &grandTotal, &creditTotal, &debitTotal, &amountPaid); err != nil {
			return err
		}
		if status != "issued" && status != "partially_paid" {
			return nil
		}
		total := grandTotal.Add(debitTotal).Sub(creditTotal)
		outstanding := total.Sub(amountPaid)
		amount := decimal.RequireFromString(amountRaw)
		if amount.GreaterThan(outstanding) {
			amount = outstanding
		}
		if amount.LessThanOrEqual(decimal.Zero) {
			return nil
		}
		number, err := numbering.Next(ctx, tx, tenantID, "receipt", "RCP-", 5)
		if err != nil {
			return err
		}
		var newReceiptID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO customer_receipts
				(tenant_id, receipt_number, customer_id, receipt_date, amount, method, reference, notes, status)
			VALUES ($1,$2,$3,CURRENT_DATE,$4,'other',$5,$6,'posted') RETURNING id`,
			tenantID, number, customerID, amount.StringFixed(4), nullIfEmpty(providerReference),
			fmt.Sprintf("Automatic receipt from %s webhook", provider)).Scan(&newReceiptID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO receipt_allocations (tenant_id, receipt_id, invoice_id, amount)
			VALUES ($1,$2,$3,$4)`, tenantID, newReceiptID, invoiceID, amount.StringFixed(4)); err != nil {
			return err
		}
		newPaid := amountPaid.Add(amount)
		invoiceStatus := "partially_paid"
		if newPaid.GreaterThanOrEqual(total) {
			invoiceStatus = "paid"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sales_invoices SET amount_paid=$3, status=$4, version=version+1, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, invoiceID, newPaid.StringFixed(4), invoiceStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE payment_attempts SET receipt_id=$3 WHERE tenant_id=$1 AND id=$2`,
			tenantID, attemptID, newReceiptID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'receipt.posted','customer_receipt',$2,$3)`,
			tenantID, newReceiptID, map[string]any{"receipt_id": newReceiptID, "invoice_id": invoiceID,
				"amount": amount.StringFixed(2), "provider": provider, "automatic": true}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenantID, Action: "receipt.auto_allocated", EntityType: "customer_receipt",
			EntityID: &newReceiptID, After: map[string]any{"invoice_id": invoiceID,
				"amount": amount.StringFixed(2), "provider": provider},
		})
	})
}

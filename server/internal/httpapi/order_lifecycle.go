package httpapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
)

// cancelOrderTx transitions an order to cancelled and reconciles dependent
// operational records. It refuses to cancel an order with issued/paid invoices
// or dispatched/delivered shipments; draft invoices and planned deliveries are
// voided/cancelled, open work orders are cancelled, and active stock
// reservations sourced from the order or its work orders are released.
func cancelOrderTx(ctx context.Context, tx pgx.Tx, tenantID, userID, orderID, reason, correlationID string) (map[string]any, string, error) {
	summary := map[string]any{}
	var current string
	if err := tx.QueryRow(ctx, `
		SELECT status FROM sales_orders WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		tenantID, orderID).Scan(&current); err != nil {
		return nil, "", err
	}
	if current == "delivered" || current == "closed" || current == "cancelled" {
		return nil, current, invalid("status", "INVALID_TRANSITION", "This order cannot be cancelled in its current state.")
	}

	var activeInvoices, shippedDeliveries int
	if err := tx.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM sales_invoices
		   WHERE tenant_id=$1 AND order_id=$2 AND status IN ('issued','partially_paid','paid')),
		  (SELECT count(*) FROM deliveries
		   WHERE tenant_id=$1 AND order_id=$2 AND status IN ('dispatched','delivered'))`,
		tenantID, orderID).Scan(&activeInvoices, &shippedDeliveries); err != nil {
		return nil, current, err
	}
	if activeInvoices > 0 {
		return nil, current, invalid("order_id", "ACTIVE_INVOICE", "This order has an issued or paid invoice. Void draft invoices or issue a credit note before cancelling it.")
	}
	if shippedDeliveries > 0 {
		return nil, current, invalid("order_id", "DELIVERY_IN_PROGRESS", "This order already has a dispatched or delivered shipment and cannot be cancelled.")
	}

	var voidedInvoices []string
	rows, err := tx.Query(ctx, `
		UPDATE sales_invoices SET status='void', version=version+1
		WHERE tenant_id=$1 AND order_id=$2 AND status='draft'
		RETURNING id`, tenantID, orderID)
	if err != nil {
		return nil, current, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, current, err
		}
		voidedInvoices = append(voidedInvoices, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, current, err
	}
	rows.Close()
	for _, id := range voidedInvoices {
		id := id
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &userID,
			Action: "invoice.voided", EntityType: "sales_invoice", EntityID: &id,
			After:  map[string]any{"status": "void", "reason": "order_cancelled"},
			Reason: reason, CorrelationID: correlationID,
		}); err != nil {
			return nil, current, err
		}
	}

	var cancelledDeliveries int64
	tag, err := tx.Exec(ctx, `
		UPDATE deliveries SET status='cancelled', updated_at=now()
		WHERE tenant_id=$1 AND order_id=$2 AND status='planned'`, tenantID, orderID)
	if err != nil {
		return nil, current, err
	}
	cancelledDeliveries = tag.RowsAffected()

	type cancelledWO struct {
		id, status string
	}
	woRows, err := tx.Query(ctx, `
		SELECT id, status FROM work_orders
		WHERE tenant_id=$1 AND sales_order_id=$2
		  AND status NOT IN ('completed','closed','cancelled')
		FOR UPDATE`, tenantID, orderID)
	if err != nil {
		return nil, current, err
	}
	var workOrders []cancelledWO
	for woRows.Next() {
		var wo cancelledWO
		if err := woRows.Scan(&wo.id, &wo.status); err != nil {
			woRows.Close()
			return nil, current, err
		}
		workOrders = append(workOrders, wo)
	}
	if err := woRows.Err(); err != nil {
		woRows.Close()
		return nil, current, err
	}
	woRows.Close()
	for _, wo := range workOrders {
		if _, err := tx.Exec(ctx, `
			UPDATE work_orders SET status='cancelled', version=version+1, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, wo.id); err != nil {
			return nil, current, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE work_order_stages SET status='cancelled'
			WHERE tenant_id=$1 AND work_order_id=$2 AND status NOT IN ('completed','closed','cancelled')`,
			tenantID, wo.id); err != nil {
			return nil, current, err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &userID,
			Action: "work_order.cancelled", EntityType: "work_order", EntityID: &wo.id,
			Before: map[string]any{"status": wo.status}, After: map[string]any{"status": "cancelled", "reason": "order_cancelled"},
			Reason: reason, CorrelationID: correlationID,
		}); err != nil {
			return nil, current, err
		}
	}

	if err := releaseOrderReservationsTx(ctx, tx, tenantID, orderID); err != nil {
		return nil, current, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sales_orders SET status='cancelled', version=version+1, updated_by=$3, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, orderID, userID); err != nil {
		return nil, current, err
	}
	summary["voided_invoices"] = voidedInvoices
	summary["cancelled_deliveries"] = cancelledDeliveries
	workOrderIDs := make([]string, 0, len(workOrders))
	for _, wo := range workOrders {
		workOrderIDs = append(workOrderIDs, wo.id)
	}
	summary["cancelled_work_orders"] = workOrderIDs
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1, 'order.cancelled', 'sales_order', $2, $3)`,
		tenantID, orderID, map[string]any{"order_id": orderID, "reason": reason, "reconciliation": summary}); err != nil {
		return nil, current, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		TenantID: &tenantID, ActorUserID: &userID,
		Action: "order.cancelled", EntityType: "sales_order", EntityID: &orderID,
		Before: map[string]any{"status": current},
		After:  map[string]any{"status": "cancelled", "reconciliation": summary},
		Reason: reason, CorrelationID: correlationID,
	}); err != nil {
		return nil, current, err
	}
	return summary, current, nil
}

// releaseOrderReservationsTx releases all active reservations linked directly
// to the order or to any of its work orders, keeping balance reserved totals in
// sync. Reservations are locked in a stable order to avoid deadlocks.
func releaseOrderReservationsTx(ctx context.Context, tx pgx.Tx, tenantID, orderID string) error {
	type reservation struct {
		id, materialID, locationID, lotID string
		qty                               decimal.Decimal
	}
	rows, err := tx.Query(ctx, `
		SELECT id, material_id::text, location_id::text, lot_id::text, quantity
		FROM stock_reservations
		WHERE tenant_id=$1 AND status='active'
		  AND ((source_type='sales_order' AND source_id=$2)
		    OR (source_type='work_order' AND source_id IN (
		         SELECT id FROM work_orders WHERE tenant_id=$1 AND sales_order_id=$2)))
		ORDER BY material_id, location_id, lot_id, id
		FOR UPDATE`, tenantID, orderID)
	if err != nil {
		return err
	}
	var reservations []reservation
	for rows.Next() {
		var r reservation
		if err := rows.Scan(&r.id, &r.materialID, &r.locationID, &r.lotID, &r.qty); err != nil {
			rows.Close()
			return err
		}
		reservations = append(reservations, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, r := range reservations {
		onHand, reserved, err := lockBalance(ctx, tx, tenantID, r.materialID, r.locationID, r.lotID)
		if err != nil {
			return err
		}
		newReserved := reserved.Sub(r.qty)
		if newReserved.IsNegative() {
			return fmt.Errorf("reservation %s exceeds reserved balance for material %s", r.id, r.materialID)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE stock_reservations SET status='released', released_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, r.id); err != nil {
			return err
		}
		if err := setBalance(ctx, tx, tenantID, r.materialID, r.locationID, r.lotID, onHand, newReserved); err != nil {
			return err
		}
	}
	return nil
}

func validateCancellationReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) < 3 {
		return "", invalid("reason", "REQUIRED", "Enter a cancellation reason of at least 3 characters.")
	}
	if len([]rune(reason)) > 500 {
		return "", invalid("reason", "TOO_LONG", "Cancellation reason must be 500 characters or fewer.")
	}
	return reason, nil
}

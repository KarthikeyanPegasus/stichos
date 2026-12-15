package httpapi

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/numbering"
)

type materialNeed struct {
	materialID   string
	code         string
	name         string
	quantity     decimal.Decimal
	standardCost decimal.Decimal
}

// consumeProductionMaterials backflushes the released BOM for the work order's
// product against the good quantity recorded in a production entry. Materials
// are consumed FEFO across available warehouse balances; if any requirement
// cannot be met the caller's transaction is rolled back and a shortage error is
// returned, blocking the production entry.
func consumeProductionMaterials(ctx context.Context, tx pgx.Tx, tenantID, userID, entryID, workOrderID string, productID *string, goodQty decimal.Decimal, date time.Time, correlationID string) error {
	if productID == nil || *productID == "" || !goodQty.IsPositive() {
		return nil
	}
	var bomID string
	var yieldQty decimal.Decimal
	err := tx.QueryRow(ctx, `
		SELECT id, yield_quantity FROM bom_headers
		WHERE tenant_id=$1 AND product_id=$2 AND status='released'
		  AND (effective_from IS NULL OR effective_from <= $3)
		  AND (effective_to IS NULL OR effective_to >= $3)
		ORDER BY revision DESC LIMIT 1`, tenantID, *productID, date).Scan(&bomID, &yieldQty)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.material_id::text, m.code, m.name, l.quantity_per_yield::text,
		       l.waste_percent::text, m.standard_cost::text
		FROM bom_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		WHERE l.tenant_id=$1 AND l.bom_id=$2
		ORDER BY l.material_id, l.sort_order`, tenantID, bomID)
	if err != nil {
		return err
	}
	var needs []materialNeed
	indexByMaterial := map[string]int{}
	for rows.Next() {
		var materialID, code, name, perYield, waste, standardCost string
		if err := rows.Scan(&materialID, &code, &name, &perYield, &waste, &standardCost); err != nil {
			rows.Close()
			return err
		}
		per := decimal.RequireFromString(perYield)
		wasteRate := decimal.RequireFromString(waste)
		required := goodQty.Div(yieldQty).Mul(per).Mul(decimal.NewFromInt(1).Add(wasteRate.Div(decimal.NewFromInt(100)))).Round(6)
		if idx, ok := indexByMaterial[materialID]; ok {
			needs[idx].quantity = needs[idx].quantity.Add(required)
		} else {
			indexByMaterial[materialID] = len(needs)
			needs = append(needs, materialNeed{
				materialID: materialID, code: code, name: name, quantity: required,
				standardCost: decimal.RequireFromString(standardCost),
			})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(needs) == 0 {
		return nil
	}

	var txnID, txnNumber string
	txnNumber, err = numbering.Next(ctx, tx, tenantID, "inventory_txn", "TXN-", 6)
	if err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO inventory_transactions
			(tenant_id, transaction_number, transaction_type, transaction_date, source_document_type,
			 source_document_id, reason_code, notes, posted_at, posted_by)
		VALUES ($1,$2,'production_consumption',$3,'production_entry',$4,'bom_backflush',$5,now(),$6)
		RETURNING id`,
		tenantID, txnNumber, date, entryID, "Automatic BOM consumption for work order "+workOrderID, userID).Scan(&txnID); err != nil {
		return err
	}

	for _, need := range needs {
		remaining := need.quantity
		balances, err := tx.Query(ctx, `
			SELECT b.location_id::text, b.lot_id::text, b.on_hand_quantity, b.reserved_quantity
			FROM inventory_balances b
			LEFT JOIN material_lots l ON l.tenant_id=b.tenant_id AND l.id=b.lot_id
			WHERE b.tenant_id=$1 AND b.material_id=$2 AND (b.on_hand_quantity - b.reserved_quantity) > 0
			ORDER BY (l.expiry_date IS NULL), l.expiry_date, b.lot_id, b.location_id
			FOR UPDATE OF b`, tenantID, need.materialID)
		if err != nil {
			return err
		}
		type balanceRow struct {
			locationID, lotID string
			onHand, reserved  decimal.Decimal
		}
		var availableRows []balanceRow
		totalAvailable := decimal.Zero
		for balances.Next() {
			var row balanceRow
			if err := balances.Scan(&row.locationID, &row.lotID, &row.onHand, &row.reserved); err != nil {
				balances.Close()
				return err
			}
			totalAvailable = totalAvailable.Add(row.onHand.Sub(row.reserved))
			availableRows = append(availableRows, row)
		}
		if err := balances.Err(); err != nil {
			balances.Close()
			return err
		}
		balances.Close()
		if totalAvailable.LessThan(remaining) {
			return invalid("materials", "INSUFFICIENT_MATERIALS", fmt.Sprintf(
				"Insufficient stock for %s (%s): need %s, available %s. Add stock or cancel the production entry.",
				need.name, need.code, moneyString(remaining), moneyString(totalAvailable)))
		}
		for _, row := range availableRows {
			if !remaining.IsPositive() {
				break
			}
			available := row.onHand.Sub(row.reserved)
			take := remaining
			if available.LessThan(take) {
				take = available
			}
			if !take.IsPositive() {
				continue
			}
			if err := setBalance(ctx, tx, tenantID, need.materialID, row.locationID, row.lotID,
				row.onHand.Sub(take), row.reserved); err != nil {
				return err
			}
			value := need.standardCost.Mul(take)
			if _, err := tx.Exec(ctx, `
				INSERT INTO inventory_transaction_lines
					(tenant_id, transaction_id, material_id, lot_id, from_location_id, quantity, unit_id,
					 base_quantity, unit_cost, value, line_type, notes)
				VALUES ($1,$2,$3,$4,$5,$6,NULL,$6,$7,$8,'production_consumption',$9)`,
				tenantID, txnID, need.materialID, row.lotID, row.locationID, take.StringFixed(6),
				need.standardCost.StringFixed(4), value.StringFixed(4), "WO "+workOrderID); err != nil {
				return err
			}
			remaining = remaining.Sub(take)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
		VALUES ($1,'inventory.production_consumed','inventory_transaction',$2,$3)`,
		tenantID, txnID, map[string]any{
			"transaction_id": txnID, "transaction_number": txnNumber,
			"production_entry_id": entryID, "work_order_id": workOrderID,
		}); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{
		TenantID: &tenantID, ActorUserID: &userID,
		Action: "inventory.production_consumed", EntityType: "inventory_transaction", EntityID: &txnID,
		After: map[string]any{"production_entry_id": entryID, "work_order_id": workOrderID,
			"good_quantity": goodQty.String()},
		CorrelationID: correlationID,
	})
}

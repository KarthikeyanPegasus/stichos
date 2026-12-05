package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

const zeroLot = "00000000-0000-0000-0000-000000000000"

type stockBalance struct {
	MaterialID   string `json:"material_id"`
	MaterialCode string `json:"material_code"`
	MaterialName string `json:"material_name"`
	Unit         string `json:"unit"`
	LocationID   string `json:"location_id"`
	Warehouse    string `json:"warehouse"`
	LotID        string `json:"lot_id"`
	OnHand       string `json:"on_hand"`
	Reserved     string `json:"reserved"`
	Available    string `json:"available"`
	ReorderLevel string `json:"reorder_level"`
}

func (a *API) handleInventoryBalances(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	materialID := strings.TrimSpace(r.URL.Query().Get("material_id"))
	locationID := strings.TrimSpace(r.URL.Query().Get("location_id"))
	lowStock := r.URL.Query().Get("low_stock") == "true"
	rows, err := a.pool.Query(r.Context(), `
		SELECT b.material_id, m.code, m.name, COALESCE(u.code,''), b.location_id,
		       COALESCE(w.name,''), b.lot_id::text, b.on_hand_quantity::text,
		       b.reserved_quantity::text, (b.on_hand_quantity - b.reserved_quantity)::text,
		       m.reorder_level::text
		FROM inventory_balances b
		JOIN materials m ON m.tenant_id = b.tenant_id AND m.id = b.material_id
		LEFT JOIN units_of_measure u ON u.tenant_id = m.tenant_id AND u.id = m.base_unit_id
		LEFT JOIN warehouses w ON w.tenant_id = b.tenant_id AND w.id = b.location_id
		WHERE b.tenant_id = $1
		  AND (NULLIF($2,'')::uuid IS NULL OR b.material_id = NULLIF($2,'')::uuid)
		  AND (NULLIF($3,'')::uuid IS NULL OR b.location_id = NULLIF($3,'')::uuid)
		  AND (NOT $4 OR (b.on_hand_quantity - b.reserved_quantity) < m.reorder_level)
		ORDER BY m.name, b.location_id`, p.ActiveTenant.ID, materialID, locationID, lowStock)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []stockBalance{}
	for rows.Next() {
		var b stockBalance
		if err := rows.Scan(&b.MaterialID, &b.MaterialCode, &b.MaterialName, &b.Unit, &b.LocationID,
			&b.Warehouse, &b.LotID, &b.OnHand, &b.Reserved, &b.Available, &b.ReorderLevel); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, b)
	}
	writeData(w, http.StatusOK, out, nil)
}

type ledgerLine struct {
	TransactionID     string  `json:"transaction_id"`
	TransactionNumber string  `json:"transaction_number"`
	TransactionType   string  `json:"transaction_type"`
	TransactionDate   string  `json:"transaction_date"`
	MaterialID        string  `json:"material_id"`
	MaterialCode      string  `json:"material_code"`
	MaterialName      string  `json:"material_name"`
	Quantity          string  `json:"quantity"`
	Unit              string  `json:"unit"`
	FromLocation      string  `json:"from_location"`
	ToLocation        string  `json:"to_location"`
	UnitCost          string  `json:"unit_cost"`
	Value             string  `json:"value"`
	LineType          string  `json:"line_type"`
	Notes             *string `json:"notes,omitempty"`
}

func (a *API) handleInventoryLedger(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	materialID := strings.TrimSpace(r.URL.Query().Get("material_id"))
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT t.id, t.transaction_number, t.transaction_type, t.transaction_date::text,
		       l.material_id, m.code, m.name, l.quantity::text, COALESCE(u.code,''),
		       COALESCE(fw.name,''), COALESCE(tw.name,''), l.unit_cost::text, l.value::text, l.line_type, l.notes
		FROM inventory_transaction_lines l
		JOIN inventory_transactions t ON t.id = l.transaction_id AND t.tenant_id = l.tenant_id
		JOIN materials m ON m.tenant_id = l.tenant_id AND m.id = l.material_id
		LEFT JOIN units_of_measure u ON u.tenant_id = m.tenant_id AND u.id = m.base_unit_id
		LEFT JOIN warehouses fw ON fw.tenant_id = l.tenant_id AND fw.id = l.from_location_id
		LEFT JOIN warehouses tw ON tw.tenant_id = l.tenant_id AND tw.id = l.to_location_id
		WHERE l.tenant_id = $1
		  AND (NULLIF($2,'')::uuid IS NULL OR l.material_id = NULLIF($2,'')::uuid)
		  AND (NULLIF($3,'')::date IS NULL OR t.transaction_date >= NULLIF($3,'')::date)
		  AND (NULLIF($4,'')::date IS NULL OR t.transaction_date <= NULLIF($4,'')::date)
		ORDER BY t.transaction_date DESC, t.created_at DESC
		LIMIT 300`, p.ActiveTenant.ID, materialID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []ledgerLine{}
	for rows.Next() {
		var l ledgerLine
		if err := rows.Scan(&l.TransactionID, &l.TransactionNumber, &l.TransactionType, &l.TransactionDate,
			&l.MaterialID, &l.MaterialCode, &l.MaterialName, &l.Quantity, &l.Unit,
			&l.FromLocation, &l.ToLocation, &l.UnitCost, &l.Value, &l.LineType, &l.Notes); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, l)
	}
	writeData(w, http.StatusOK, out, nil)
}

type movementRequest struct {
	MaterialID      string `json:"material_id"`
	LocationID      string `json:"location_id"`
	FromLocationID  string `json:"from_location_id"`
	ToLocationID    string `json:"to_location_id"`
	Quantity        string `json:"quantity"`
	UnitID          string `json:"unit_id"`
	UnitCost        string `json:"unit_cost"`
	LotNumber       string `json:"lot_number"`
	TransactionDate string `json:"transaction_date"`
	ReasonCode      string `json:"reason_code"`
	Notes           string `json:"notes"`
}

func validateWarehouse(ctx context.Context, tx pgx.Tx, tenantID, warehouseID string) error {
	if _, err := uuid.Parse(warehouseID); err != nil {
		return invalid("location_id", "INVALID", "Select a valid warehouse.")
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM warehouses WHERE tenant_id=$1 AND id=$2)`,
		tenantID, warehouseID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return invalid("location_id", "NOT_FOUND", "Warehouse was not found.")
	}
	return nil
}

func toBaseQuantity(ctx context.Context, tx pgx.Tx, tenantID, materialID, unitID string, qty decimal.Decimal) (decimal.Decimal, error) {
	var baseUnit *string
	if err := tx.QueryRow(ctx, `SELECT base_unit_id FROM materials WHERE tenant_id=$1 AND id=$2`,
		tenantID, materialID).Scan(&baseUnit); err != nil {
		if err == pgx.ErrNoRows {
			return decimal.Zero, invalid("material_id", "NOT_FOUND", "Material was not found.")
		}
		return decimal.Zero, err
	}
	if unitID == "" || baseUnit == nil || unitID == *baseUnit {
		return qty, nil
	}
	var factor decimal.Decimal
	if err := tx.QueryRow(ctx, `
		SELECT factor FROM unit_conversions
		WHERE tenant_id=$1 AND from_unit_id=$2 AND to_unit_id=$3`,
		tenantID, unitID, *baseUnit).Scan(&factor); err != nil {
		if err == pgx.ErrNoRows {
			return decimal.Zero, invalid("unit_id", "CONVERSION_REQUIRED", "A conversion from this unit to the material base unit is required.")
		}
		return decimal.Zero, err
	}
	return qty.Mul(factor), nil
}

func resolveLot(ctx context.Context, tx pgx.Tx, tenantID, materialID, lotNumber string) (string, error) {
	var tracking string
	if err := tx.QueryRow(ctx, `SELECT tracking_mode FROM materials WHERE tenant_id=$1 AND id=$2`,
		tenantID, materialID).Scan(&tracking); err != nil {
		return "", err
	}
	if tracking == "none" {
		return zeroLot, nil
	}
	lotNumber = strings.TrimSpace(lotNumber)
	if lotNumber == "" {
		return "", invalid("lot_number", "REQUIRED", "This material requires a lot number.")
	}
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO material_lots (tenant_id, material_id, lot_number)
		VALUES ($1,$2,$3)
		ON CONFLICT (tenant_id, material_id, lot_number) DO UPDATE SET lot_number = EXCLUDED.lot_number
		RETURNING id`, tenantID, materialID, lotNumber).Scan(&id)
	return id, err
}

func lockBalance(ctx context.Context, tx pgx.Tx, tenantID, materialID, locationID, lotID string) (onHand, reserved decimal.Decimal, err error) {
	if _, err := tx.Exec(ctx, `
		INSERT INTO inventory_balances (tenant_id, material_id, location_id, lot_id)
		VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
		tenantID, materialID, locationID, lotID); err != nil {
		return decimal.Zero, decimal.Zero, err
	}
	err = tx.QueryRow(ctx, `
		SELECT on_hand_quantity, reserved_quantity FROM inventory_balances
		WHERE tenant_id=$1 AND material_id=$2 AND location_id=$3 AND lot_id=$4 FOR UPDATE`,
		tenantID, materialID, locationID, lotID).Scan(&onHand, &reserved)
	return onHand, reserved, err
}

func setBalance(ctx context.Context, tx pgx.Tx, tenantID, materialID, locationID, lotID string, onHand, reserved decimal.Decimal) error {
	_, err := tx.Exec(ctx, `
		UPDATE inventory_balances
		SET on_hand_quantity=$5, reserved_quantity=$6, updated_at=now(), version=version+1
		WHERE tenant_id=$1 AND material_id=$2 AND location_id=$3 AND lot_id=$4`,
		tenantID, materialID, locationID, lotID, onHand.StringFixed(6), reserved.StringFixed(6))
	return err
}

func (a *API) handleInventoryReceipt(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.handleMovement(w, r, p, "receipt")
}

func (a *API) handleInventoryIssue(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.handleMovement(w, r, p, "issue")
}

func (a *API) handleInventoryTransfer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.handleMovement(w, r, p, "transfer")
}

func (a *API) handleInventoryAdjustment(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.handleMovement(w, r, p, "adjustment")
}

func (a *API) handleMovement(w http.ResponseWriter, r *http.Request, p identity.Principal, kind string) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.post") {
		return
	}
	var req movementRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.MaterialID); err != nil {
		a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
		return
	}
	date := time.Now()
	if req.TransactionDate != "" {
		var err error
		date, err = parseDate(req.TransactionDate, "transaction_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}

	var qty decimal.Decimal
	var err error
	if kind == "adjustment" {
		q, err := decimal.NewFromString(strings.TrimSpace(req.Quantity))
		if err != nil || q.IsZero() {
			a.fail(w, r, invalid("quantity", "INVALID", "Enter a non-zero adjustment quantity (negative to reduce)."))
			return
		}
		qty = q
	} else {
		qty, err = parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if (kind == "receipt" || kind == "issue") && req.LocationID == "" {
		a.fail(w, r, invalid("location_id", "REQUIRED", "Select a warehouse."))
		return
	}
	if kind == "transfer" && (req.FromLocationID == "" || req.ToLocationID == "") {
		a.fail(w, r, invalid("location_id", "REQUIRED", "Select source and destination warehouses."))
		return
	}
	if kind == "transfer" && req.FromLocationID == req.ToLocationID {
		a.fail(w, r, invalid("to_location_id", "INVALID", "Source and destination must differ."))
		return
	}
	if kind == "adjustment" && req.ReasonCode == "" {
		a.fail(w, r, invalid("reason_code", "REQUIRED", "A reason is required for inventory adjustments."))
		return
	}

	tenantID := p.ActiveTenant.ID
	var txnID, txnNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		baseQty, err := toBaseQuantity(r.Context(), tx, tenantID, req.MaterialID, req.UnitID, qty)
		if err != nil {
			return err
		}
		lotID, err := resolveLot(r.Context(), tx, tenantID, req.MaterialID, req.LotNumber)
		if err != nil {
			return err
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "inventory_txn", "TXN-", 6)
		if err != nil {
			return err
		}
		txnNumber = number
		var sourceType any
		unitCost := decimal.Zero
		if req.UnitCost != "" {
			unitCost, err = parseDecimal(req.UnitCost, "unit_cost", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
			if err != nil {
				return err
			}
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO inventory_transactions
				(tenant_id, transaction_number, transaction_type, transaction_date, source_document_type,
				 reason_code, notes, posted_at, posted_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,now(),$8) RETURNING id`,
			tenantID, number, kind, date, sourceType, nullIfEmpty(req.ReasonCode),
			nullIfEmpty(req.Notes), p.User.ID).Scan(&txnID); err != nil {
			return err
		}

		switch kind {
		case "receipt":
			if err := validateWarehouse(r.Context(), tx, tenantID, req.LocationID); err != nil {
				return err
			}
			onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID)
			if err != nil {
				return err
			}
			if err := setBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID, onHand.Add(baseQty), reserved); err != nil {
				return err
			}
			value := unitCost.Mul(baseQty)
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO inventory_transaction_lines
					(tenant_id, transaction_id, material_id, lot_id, to_location_id, quantity, unit_id,
					 base_quantity, unit_cost, value, line_type, notes)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'receipt',$11)`,
				tenantID, txnID, req.MaterialID, lotID, req.LocationID, qty.String(),
				nullIfEmpty(req.UnitID), baseQty.String(), unitCost.StringFixed(4), value.StringFixed(4),
				nullIfEmpty(req.Notes)); err != nil {
				return err
			}
		case "issue":
			if err := validateWarehouse(r.Context(), tx, tenantID, req.LocationID); err != nil {
				return err
			}
			onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID)
			if err != nil {
				return err
			}
			if onHand.Sub(baseQty).LessThan(reserved) {
				return invalid("quantity", "INSUFFICIENT_STOCK", "Issue quantity exceeds available stock.")
			}
			if err := setBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID, onHand.Sub(baseQty), reserved); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO inventory_transaction_lines
					(tenant_id, transaction_id, material_id, lot_id, from_location_id, quantity, unit_id,
					 base_quantity, line_type, notes)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'issue',$9)`,
				tenantID, txnID, req.MaterialID, lotID, req.LocationID, qty.String(),
				nullIfEmpty(req.UnitID), baseQty.String(), nullIfEmpty(req.Notes)); err != nil {
				return err
			}
		case "transfer":
			if err := validateWarehouse(r.Context(), tx, tenantID, req.FromLocationID); err != nil {
				return err
			}
			if err := validateWarehouse(r.Context(), tx, tenantID, req.ToLocationID); err != nil {
				return err
			}
			fromOnHand, fromReserved, err := lockBalance(r.Context(), tx, tenantID, req.MaterialID, req.FromLocationID, lotID)
			if err != nil {
				return err
			}
			if fromOnHand.Sub(baseQty).LessThan(fromReserved) {
				return invalid("quantity", "INSUFFICIENT_STOCK", "Transfer quantity exceeds available stock.")
			}
			if err := setBalance(r.Context(), tx, tenantID, req.MaterialID, req.FromLocationID, lotID, fromOnHand.Sub(baseQty), fromReserved); err != nil {
				return err
			}
			toOnHand, toReserved, err := lockBalance(r.Context(), tx, tenantID, req.MaterialID, req.ToLocationID, lotID)
			if err != nil {
				return err
			}
			if err := setBalance(r.Context(), tx, tenantID, req.MaterialID, req.ToLocationID, lotID, toOnHand.Add(baseQty), toReserved); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO inventory_transaction_lines
					(tenant_id, transaction_id, material_id, lot_id, from_location_id, to_location_id,
					 quantity, unit_id, base_quantity, line_type, notes)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'transfer',$10)`,
				tenantID, txnID, req.MaterialID, lotID, req.FromLocationID, req.ToLocationID,
				qty.String(), nullIfEmpty(req.UnitID), baseQty.String(), nullIfEmpty(req.Notes)); err != nil {
				return err
			}
		case "adjustment":
			if err := validateWarehouse(r.Context(), tx, tenantID, req.LocationID); err != nil {
				return err
			}
			onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID)
			if err != nil {
				return err
			}
			newOnHand := onHand.Add(baseQty)
			if newOnHand.LessThan(reserved) || newOnHand.IsNegative() {
				return invalid("quantity", "INVALID", "Adjustment would make stock negative or below reserved quantity.")
			}
			if err := setBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID, newOnHand, reserved); err != nil {
				return err
			}
			lineType := "adjustment_increase"
			if baseQty.IsNegative() {
				lineType = "adjustment_decrease"
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO inventory_transaction_lines
					(tenant_id, transaction_id, material_id, lot_id, to_location_id, quantity, unit_id,
					 base_quantity, line_type, notes)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
				tenantID, txnID, req.MaterialID, lotID, req.LocationID, baseQty.Abs().String(),
				nullIfEmpty(req.UnitID), baseQty.Abs().String(), lineType, nullIfEmpty(req.Notes)); err != nil {
				return err
			}
		}

		event := map[string]string{
			"receipt": "inventory.received", "issue": "inventory.issued",
			"transfer": "inventory.transferred", "adjustment": "inventory.adjusted",
		}[kind]
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,$2,'inventory_transaction',$3,$4)`,
			tenantID, event, txnID, map[string]any{"transaction_id": txnID, "transaction_number": txnNumber, "type": kind}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "inventory." + kind, EntityType: "inventory_transaction", EntityID: &txnID,
			After:         map[string]any{"material_id": req.MaterialID, "quantity": qty.String()},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": txnID, "transaction_number": txnNumber}, nil)
}

type reservationRequest struct {
	MaterialID string `json:"material_id"`
	LocationID string `json:"location_id"`
	LotID      string `json:"lot_id"`
	SourceType string `json:"source_type"`
	SourceID   string `json:"source_id"`
	Quantity   string `json:"quantity"`
}

func (a *API) handleCreateReservation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.post") {
		return
	}
	var req reservationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	qty, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if req.SourceType == "" {
		req.SourceType = "manual"
	}
	lotID := req.LotID
	if lotID == "" {
		lotID = zeroLot
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := validateWarehouse(r.Context(), tx, tenantID, req.LocationID); err != nil {
			return err
		}
		onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID)
		if err != nil {
			return err
		}
		if onHand.Sub(reserved).LessThan(qty) {
			return invalid("quantity", "INSUFFICIENT_STOCK", "Reservation exceeds available stock.")
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO stock_reservations
				(tenant_id, material_id, lot_id, location_id, source_type, source_id, quantity, created_by)
			VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8)
			RETURNING id`,
			tenantID, req.MaterialID, lotID, req.LocationID, req.SourceType, req.SourceID, qty.String(), p.User.ID).Scan(&id); err != nil {
			return err
		}
		return setBalance(r.Context(), tx, tenantID, req.MaterialID, req.LocationID, lotID, onHand, reserved.Add(qty))
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

func (a *API) handleReleaseReservation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.post") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var materialID, locationID, lotID string
		var qty decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT material_id, location_id, lot_id, quantity FROM stock_reservations
			WHERE tenant_id=$1 AND id=$2 AND status='active' FOR UPDATE`, tenantID, id).
			Scan(&materialID, &locationID, &lotID, &qty); err != nil {
			if err == pgx.ErrNoRows {
				return errNotFound
			}
			return err
		}
		onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, materialID, locationID, lotID)
		if err != nil {
			return err
		}
		if reserved.LessThan(qty) {
			return invalid("reservation", "INVALID_STATE", "Reserved quantity is inconsistent with the balance.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE stock_reservations SET status='released', released_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
			return err
		}
		return setBalance(r.Context(), tx, tenantID, materialID, locationID, lotID, onHand, reserved.Sub(qty))
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleLowStock(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT m.id, m.code, m.name, COALESCE(sum(b.on_hand_quantity - b.reserved_quantity),0)::text,
		       m.reorder_level::text, m.reorder_quantity::text
		FROM materials m
		LEFT JOIN inventory_balances b ON b.tenant_id=m.tenant_id AND b.material_id=m.id
		WHERE m.tenant_id=$1 AND m.status='active'
		GROUP BY m.id, m.code, m.name, m.reorder_level, m.reorder_quantity
		HAVING COALESCE(sum(b.on_hand_quantity - b.reserved_quantity),0) < m.reorder_level
		ORDER BY m.name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, available, reorder, reorderQty string
		if err := rows.Scan(&id, &code, &name, &available, &reorder, &reorderQty); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"material_id": id, "code": code, "name": name,
			"available": available, "reorder_level": reorder, "suggested_quantity": reorderQty})
	}
	writeData(w, http.StatusOK, out, nil)
}

// ---------------------------------------------------------------------------
// Stock counts
// ---------------------------------------------------------------------------

type stockCountLineInput struct {
	MaterialID      string `json:"material_id"`
	CountedQuantity string `json:"counted_quantity"`
}

type stockCountRequest struct {
	LocationID string                `json:"location_id"`
	Notes      string                `json:"notes"`
	Lines      []stockCountLineInput `json:"lines"`
}

func (a *API) handleCreateStockCount(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.post") {
		return
	}
	var req stockCountRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 500 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A stock count needs between 1 and 500 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var countID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := validateWarehouse(r.Context(), tx, tenantID, req.LocationID); err != nil {
			return err
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "stock_count", "CNT-", 5)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO stock_counts (tenant_id, count_number, location_id, notes, created_by)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tenantID, number, req.LocationID, nullIfEmpty(req.Notes), p.User.ID).Scan(&countID); err != nil {
			return err
		}
		for _, line := range req.Lines {
			if _, err := uuid.Parse(line.MaterialID); err != nil {
				return invalid("lines", "INVALID", "Each line needs a valid material.")
			}
			counted, err := parseDecimal(line.CountedQuantity, "counted_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				return err
			}
			var expected decimal.Decimal
			if err := tx.QueryRow(r.Context(), `
				SELECT COALESCE(on_hand_quantity,0) FROM inventory_balances
				WHERE tenant_id=$1 AND material_id=$2 AND location_id=$3 AND lot_id=$4`,
				tenantID, line.MaterialID, req.LocationID, zeroLot).Scan(&expected); err != nil && err != pgx.ErrNoRows {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO stock_count_lines
					(tenant_id, count_id, material_id, location_id, expected_quantity, counted_quantity)
				VALUES ($1,$2,$3,$4,$5,$6)`,
				tenantID, countID, line.MaterialID, req.LocationID, expected.StringFixed(6), counted.StringFixed(6)); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "stock_count.created", EntityType: "stock_count", EntityID: &countID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": countID}, nil)
}

func (a *API) handleStockCountAction(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.approve") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	action := r.PathValue("action")
	tenantID := p.ActiveTenant.ID
	var current, locationID string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status, location_id FROM stock_counts WHERE tenant_id=$1 AND id=$2`,
		tenantID, id).Scan(&current, &locationID); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	next := ""
	switch action {
	case "submit":
		if current != "draft" {
			a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only draft counts can be submitted."))
			return
		}
		next = "submitted"
	case "approve":
		if current != "submitted" {
			a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only submitted counts can be approved."))
			return
		}
		next = "approved"
	case "post":
		if current != "approved" {
			a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only approved counts can be posted."))
			return
		}
		next = "posted"
	default:
		a.fail(w, r, errNotFound)
		return
	}

	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if next == "submitted" {
			var variance, thresholdRaw string
			if err := tx.QueryRow(r.Context(), `
				SELECT COALESCE(SUM(ABS(l.counted_quantity - l.expected_quantity) * m.standard_cost),0)::text
				FROM stock_count_lines l
				JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
				WHERE l.tenant_id=$1 AND l.count_id=$2`, tenantID, id).Scan(&variance); err != nil {
				return err
			}
			threshold := a.varianceThreshold(r.Context(), tenantID)
			varianceValue := decimal.RequireFromString(variance)
			if _, err := tx.Exec(r.Context(), `
				UPDATE stock_counts SET variance_value=$3 WHERE tenant_id=$1 AND id=$2`,
				tenantID, id, varianceValue.StringFixed(4)); err != nil {
				return err
			}
			if varianceValue.GreaterThan(threshold) {
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO stock_count_approvals (tenant_id, count_id, status, variance_value, threshold, requested_by)
					VALUES ($1,$2,'pending',$3,$4,$5)
					ON CONFLICT (count_id) DO NOTHING`,
					tenantID, id, varianceValue.StringFixed(4), threshold.StringFixed(4), p.User.ID); err != nil {
					return err
				}
			}
			_ = thresholdRaw
		}
		if next == "approved" {
			var approvalStatus string
			err := tx.QueryRow(r.Context(), `
				SELECT status FROM stock_count_approvals WHERE tenant_id=$1 AND count_id=$2`,
				tenantID, id).Scan(&approvalStatus)
			if err == nil && approvalStatus != "approved" {
				return invalid("approval", "VARIANCE_APPROVAL_REQUIRED", "Approve or reject the count variance first.")
			}
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
		}
		if next == "posted" {
			rows, err := tx.Query(r.Context(), `
				SELECT material_id, counted_quantity, expected_quantity FROM stock_count_lines
				WHERE tenant_id=$1 AND count_id=$2`, tenantID, id)
			if err != nil {
				return err
			}
			type countLine struct {
				materialID string
				counted    decimal.Decimal
				expected   decimal.Decimal
			}
			var countLines []countLine
			for rows.Next() {
				var l countLine
				if err := rows.Scan(&l.materialID, &l.counted, &l.expected); err != nil {
					rows.Close()
					return err
				}
				countLines = append(countLines, l)
			}
			rows.Close()
			for _, l := range countLines {
				variance := l.counted.Sub(l.expected)
				if variance.IsZero() {
					continue
				}
				onHand, reserved, err := lockBalance(r.Context(), tx, tenantID, l.materialID, locationID, zeroLot)
				if err != nil {
					return err
				}
				if onHand.Add(variance).IsNegative() {
					return invalid("count", "INVALID", "Count variance would make stock negative.")
				}
				if err := setBalance(r.Context(), tx, tenantID, l.materialID, locationID, zeroLot, onHand.Add(variance), reserved); err != nil {
					return err
				}
			}
		}
		set := "status=$3"
		if next == "approved" {
			set += ", approved_by=$4"
		}
		args := []any{tenantID, id, next}
		if next == "approved" {
			args = append(args, p.User.ID)
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE stock_counts SET `+set+`, updated_at=now() WHERE tenant_id=$1 AND id=$2`, args...); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "stock_count." + next, EntityType: "stock_count", EntityID: &id,
			Before: map[string]any{"status": current}, After: map[string]any{"status": next},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"status": next}, nil)
}

func (a *API) handleListStockCounts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, count_number, location_id, status, notes, created_at
		FROM stock_counts WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 100`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, number, location, status string
		var notes *string
		var created time.Time
		if err := rows.Scan(&id, &number, &location, &status, &notes, &created); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "count_number": number, "location_id": location,
			"status": status, "notes": notes, "created_at": created})
	}
	writeData(w, http.StatusOK, out, nil)
}

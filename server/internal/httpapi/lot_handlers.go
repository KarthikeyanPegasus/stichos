package httpapi

import (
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

func (a *API) handleListLots(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	materialID := strings.TrimSpace(r.URL.Query().Get("material_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.material_id, m.code, m.name, l.lot_number, l.received_date::text,
		       COALESCE(l.expiry_date::text,''), l.quality_status,
		       COALESCE(SUM(b.on_hand_quantity - b.reserved_quantity),0)::text
		FROM material_lots l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		LEFT JOIN inventory_balances b ON b.tenant_id=l.tenant_id AND b.material_id=l.material_id AND b.lot_id=l.id
		WHERE l.tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR l.material_id=NULLIF($2,'')::uuid)
		GROUP BY l.id, l.material_id, m.code, m.name, l.lot_number, l.received_date, l.expiry_date, l.quality_status
		ORDER BY l.expiry_date NULLS LAST, l.received_date NULLS LAST, l.lot_number`, p.ActiveTenant.ID, materialID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	today := time.Now().Format("2006-01-02")
	out := []map[string]any{}
	for rows.Next() {
		var id, material, code, name, lotNumber, received, expiry, quality, available string
		if err := rows.Scan(&id, &material, &code, &name, &lotNumber, &received, &expiry, &quality, &available); err != nil {
			a.fail(w, r, err)
			return
		}
		daysLeft := 0
		status := "no expiry"
		if expiry != "" {
			expiryTime, err := time.Parse("2006-01-02", expiry)
			if err == nil {
				daysLeft = int(time.Until(expiryTime).Hours() / 24)
				status = "ok"
				if expiry < today {
					status = "expired"
				} else if daysLeft <= 30 {
					status = "expiring"
				}
			}
		}
		out = append(out, map[string]any{"id": id, "material_id": material, "material_code": code,
			"material_name": name, "lot_number": lotNumber, "received_date": received,
			"expiry_date": expiry, "quality_status": quality, "available": available,
			"days_left": daysLeft, "expiry_status": status})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateLot(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	var req struct {
		MaterialID   string `json:"material_id"`
		LotNumber    string `json:"lot_number"`
		ReceivedDate string `json:"received_date"`
		ExpiryDate   string `json:"expiry_date"`
		Quality      string `json:"quality_status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.MaterialID); err != nil {
		a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
		return
	}
	req.LotNumber = strings.TrimSpace(req.LotNumber)
	if req.LotNumber == "" || len(req.LotNumber) > 80 {
		a.fail(w, r, invalid("lot_number", "REQUIRED", "Lot number is required."))
		return
	}
	var received, expiry any
	if strings.TrimSpace(req.ReceivedDate) != "" {
		parsed, err := parseDate(req.ReceivedDate, "received_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		received = parsed.Format("2006-01-02")
	}
	if strings.TrimSpace(req.ExpiryDate) != "" {
		parsed, err := parseDate(req.ExpiryDate, "expiry_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		expiry = parsed.Format("2006-01-02")
	}
	quality := strings.ToLower(strings.TrimSpace(req.Quality))
	if quality == "" {
		quality = "good"
	}
	if quality != "good" && quality != "hold" && quality != "rejected" {
		a.fail(w, r, invalid("quality_status", "INVALID", "Quality status must be good, hold or rejected."))
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO material_lots (tenant_id, material_id, lot_number, received_date, expiry_date, quality_status)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, material_id, lot_number) DO UPDATE
		SET received_date=COALESCE(EXCLUDED.received_date, material_lots.received_date),
		    expiry_date=COALESCE(EXCLUDED.expiry_date, material_lots.expiry_date),
		    quality_status=EXCLUDED.quality_status
		RETURNING id`, p.ActiveTenant.ID, req.MaterialID, req.LotNumber, received, expiry, quality).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateLot(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		ExpiryDate *string `json:"expiry_date"`
		Quality    *string `json:"quality_status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var expiry any
	if req.ExpiryDate != nil {
		if strings.TrimSpace(*req.ExpiryDate) != "" {
			parsed, err := parseDate(*req.ExpiryDate, "expiry_date")
			if err != nil {
				a.fail(w, r, err)
				return
			}
			expiry = parsed.Format("2006-01-02")
		} else {
			expiry = nil
		}
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE material_lots SET expiry_date=COALESCE($3,expiry_date),
		    quality_status=COALESCE($4,quality_status)
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, expiry, req.Quality)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleExpiryAlerts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	days := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if parsed, err := parseIntParam(raw, "days", 1, 365); err == nil {
			days = parsed
		}
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.material_id, m.code, m.name, l.lot_number, l.expiry_date::text, l.quality_status,
		       COALESCE(SUM(b.on_hand_quantity - b.reserved_quantity),0)::text,
		       (l.expiry_date - CURRENT_DATE)
		FROM material_lots l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		JOIN inventory_balances b ON b.tenant_id=l.tenant_id AND b.material_id=l.material_id AND b.lot_id=l.id
		WHERE l.tenant_id=$1 AND l.expiry_date IS NOT NULL
		  AND l.expiry_date <= CURRENT_DATE + $2::int
		  AND (b.on_hand_quantity - b.reserved_quantity) > 0
		GROUP BY l.id, l.material_id, m.code, m.name, l.lot_number, l.expiry_date, l.quality_status
		HAVING COALESCE(SUM(b.on_hand_quantity - b.reserved_quantity),0) > 0
		ORDER BY l.expiry_date, m.name`, p.ActiveTenant.ID, days)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, material, code, name, lot, expiry, quality, available string
		var daysLeft int
		if err := rows.Scan(&id, &material, &code, &name, &lot, &expiry, &quality, &available, &daysLeft); err != nil {
			a.fail(w, r, err)
			return
		}
		status := "expiring"
		if daysLeft < 0 {
			status = "expired"
		}
		out = append(out, map[string]any{"id": id, "material_id": material, "material_code": code,
			"material_name": name, "lot_number": lot, "expiry_date": expiry,
			"quality_status": quality, "available": available, "days_left": daysLeft, "status": status})
	}
	writeData(w, http.StatusOK, out, nil)
}

func parseIntParam(raw, name string, min, max int) (int, error) {
	value := 0
	for _, char := range raw {
		if char < '0' || char > '9' {
			return 0, invalid(name, "INVALID", "Value must be a number.")
		}
		value = value*10 + int(char-'0')
	}
	if value < min || value > max {
		return 0, invalid(name, "OUT_OF_RANGE", "Value is out of range.")
	}
	return value, nil
}

func (a *API) handleFEFOSuggestions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	materialID := strings.TrimSpace(r.URL.Query().Get("material_id"))
	locationID := strings.TrimSpace(r.URL.Query().Get("location_id"))
	quantityRaw := strings.TrimSpace(r.URL.Query().Get("quantity"))
	if _, err := uuid.Parse(materialID); err != nil {
		a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
		return
	}
	if _, err := uuid.Parse(locationID); err != nil {
		a.fail(w, r, invalid("location_id", "INVALID", "Select a valid warehouse."))
		return
	}
	required := decimal.Zero
	if quantityRaw != "" {
		parsed, err := parseDecimal(quantityRaw, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		required = parsed
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.lot_number, COALESCE(l.expiry_date::text,''), l.quality_status,
		       (b.on_hand_quantity - b.reserved_quantity)::text
		FROM inventory_balances b
		JOIN material_lots l ON l.tenant_id=b.tenant_id AND l.material_id=b.material_id AND l.id=b.lot_id
		WHERE b.tenant_id=$1 AND b.material_id=$2 AND b.location_id=$3
		  AND (b.on_hand_quantity - b.reserved_quantity) > 0 AND l.quality_status='good'
		ORDER BY l.expiry_date NULLS LAST, l.received_date NULLS LAST, l.lot_number`, p.ActiveTenant.ID, materialID, locationID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	remaining := required
	out := []map[string]any{}
	for rows.Next() {
		var id, lot, expiry, quality, available string
		if err := rows.Scan(&id, &lot, &expiry, &quality, &available); err != nil {
			a.fail(w, r, err)
			return
		}
		avail := decimal.RequireFromString(available)
		suggested := avail
		if !remaining.IsZero() {
			if remaining.LessThan(avail) {
				suggested = remaining
			}
			remaining = remaining.Sub(suggested)
		}
		out = append(out, map[string]any{"lot_id": id, "lot_number": lot, "expiry_date": expiry,
			"quality_status": quality, "available": available, "suggested_quantity": suggested.StringFixed(6)})
	}
	writeData(w, http.StatusOK, map[string]any{"material_id": materialID, "location_id": locationID,
		"requested_quantity": required.StringFixed(6), "fulfilled_quantity": required.Sub(remaining).StringFixed(6),
		"fully_fulfilled": remaining.IsZero(), "lots": out}, nil)
}

func (a *API) handleFEFOIssue(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	var req struct {
		MaterialID string `json:"material_id"`
		LocationID string `json:"location_id"`
		Quantity   string `json:"quantity"`
		Notes      string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.MaterialID); err != nil {
		a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
		return
	}
	if _, err := uuid.Parse(req.LocationID); err != nil {
		a.fail(w, r, invalid("location_id", "INVALID", "Select a valid warehouse."))
		return
	}
	quantity, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var txnID, txnNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT b.id, b.lot_id::text, (b.on_hand_quantity - b.reserved_quantity)::text
			FROM inventory_balances b
			JOIN material_lots l ON l.tenant_id=b.tenant_id AND l.material_id=b.material_id AND l.id=b.lot_id
			WHERE b.tenant_id=$1 AND b.material_id=$2 AND b.location_id=$3
			  AND (b.on_hand_quantity - b.reserved_quantity) > 0 AND l.quality_status='good'
			ORDER BY l.expiry_date NULLS LAST, l.received_date NULLS LAST, l.lot_number
			FOR UPDATE`, tenantID, req.MaterialID, req.LocationID)
		if err != nil {
			return err
		}
		type lotBalance struct {
			balanceID, lotID, available string
		}
		lots := []lotBalance{}
		total := decimal.Zero
		for rows.Next() {
			var lot lotBalance
			if err := rows.Scan(&lot.balanceID, &lot.lotID, &lot.available); err != nil {
				rows.Close()
				return err
			}
			lots = append(lots, lot)
			total = total.Add(decimal.RequireFromString(lot.available))
		}
		rows.Close()
		if total.LessThan(quantity) {
			return invalid("quantity", "INSUFFICIENT_STOCK", "FEFO stock is insufficient at this warehouse.")
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "inventory_txn", "TXN-", 6)
		if err != nil {
			return err
		}
		txnNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO inventory_transactions (tenant_id, transaction_number, transaction_type,
			  transaction_date, source_document_type, notes, posted_at, posted_by)
			VALUES ($1,$2,'issue',CURRENT_DATE,'fefo_issue',$3,now(),$4) RETURNING id`,
			tenantID, number, nullIfEmpty(req.Notes), p.User.ID).Scan(&txnID); err != nil {
			return err
		}
		remaining := quantity
		for _, lot := range lots {
			if remaining.IsZero() {
				break
			}
			available := decimal.RequireFromString(lot.available)
			take := available
			if remaining.LessThan(take) {
				take = remaining
			}
			if _, err := tx.Exec(r.Context(), `
				UPDATE inventory_balances SET on_hand_quantity=on_hand_quantity-$2,
				    updated_at=now(), version=version+1
				WHERE tenant_id=$1 AND id=$3`, tenantID, take.StringFixed(6), lot.balanceID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO inventory_transaction_lines (tenant_id, transaction_id, material_id, lot_id,
				  from_location_id, quantity, base_quantity, line_type, notes)
				VALUES ($1,$2,$3,$4,$5,$6,$6,'issue',$7)`,
				tenantID, txnID, req.MaterialID, lot.lotID, req.LocationID, take.String(),
				nullIfEmpty(req.Notes)); err != nil {
				return err
			}
			remaining = remaining.Sub(take)
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "inventory.fefo_issued", EntityType: "inventory_transaction", EntityID: &txnID,
			After: map[string]any{"material_id": req.MaterialID, "quantity": quantity.StringFixed(2),
				"lots": len(lots)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"transaction_id": txnID,
		"transaction_number": txnNumber, "quantity": quantity.StringFixed(2)}, nil)
}

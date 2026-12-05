package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListBins(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	warehouseID := r.PathValue("id")
	if _, err := uuid.Parse(warehouseID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT b.id, b.code, b.name, b.capacity_quantity::text,
		       COALESCE(b.default_material_id::text,''), COALESCE(m.name,''),
		       COALESCE((SELECT sum(bb.quantity) FROM bin_balances bb
		           WHERE bb.tenant_id=b.tenant_id AND bb.bin_id=b.id),0)::text
		FROM storage_locations b
		LEFT JOIN materials m ON m.tenant_id=b.tenant_id AND m.id=b.default_material_id
		WHERE b.tenant_id=$1 AND b.warehouse_id=$2 ORDER BY b.code`, p.ActiveTenant.ID, warehouseID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, capacity, materialID, materialName, used string
		if err := rows.Scan(&id, &code, &name, &capacity, &materialID, &materialName, &used); err != nil {
			a.fail(w, r, err)
			return
		}
		capacityValue := decimal.RequireFromString(capacity)
		usedValue := decimal.RequireFromString(used)
		out = append(out, map[string]any{"id": id, "code": code, "name": name,
			"capacity_quantity": capacity, "used_quantity": used,
			"available_capacity":  decimal.Max(capacityValue.Sub(usedValue), decimal.Zero).StringFixed(2),
			"default_material_id": materialID, "default_material_name": materialName})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateBin(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	warehouseID := r.PathValue("id")
	if _, err := uuid.Parse(warehouseID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Code            string `json:"code"`
		Name            string `json:"name"`
		Capacity        string `json:"capacity_quantity"`
		DefaultMaterial string `json:"default_material_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || len(req.Code) > 40 || req.Name == "" || len(req.Name) > 120 {
		a.fail(w, r, invalid("code", "INVALID", "Bin code and name are required."))
		return
	}
	capacity := decimal.Zero
	if strings.TrimSpace(req.Capacity) != "" {
		parsed, err := parseDecimal(req.Capacity, "capacity_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		capacity = parsed
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO storage_locations (tenant_id, warehouse_id, code, name, capacity_quantity, default_material_id)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid) RETURNING id`,
		p.ActiveTenant.ID, warehouseID, req.Code, req.Name, capacity.StringFixed(4),
		req.DefaultMaterial).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateBin(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	id := r.PathValue("binID")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name            *string `json:"name"`
		Capacity        *string `json:"capacity_quantity"`
		DefaultMaterial *string `json:"default_material_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var capacity any
	if req.Capacity != nil {
		parsed, err := parseDecimal(*req.Capacity, "capacity_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		capacity = parsed.StringFixed(4)
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE storage_locations SET name=COALESCE($3,name),
		    capacity_quantity=COALESCE($4::numeric,capacity_quantity),
		    default_material_id=COALESCE(NULLIF($5,'')::uuid,default_material_id)
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Name, capacity, req.DefaultMaterial)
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

func (a *API) handleDeleteBin(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	id := r.PathValue("binID")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var used string
	_ = a.pool.QueryRow(r.Context(), `SELECT COALESCE(sum(quantity),0)::text FROM bin_balances
		WHERE tenant_id=$1 AND bin_id=$2`, p.ActiveTenant.ID, id).Scan(&used)
	if decimal.RequireFromString(used).GreaterThan(decimal.Zero) {
		a.fail(w, r, invalid("bin", "HAS_STOCK", "Move stock out of the bin before deleting it."))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM storage_locations WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleBinStock(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	warehouseID := r.PathValue("id")
	if _, err := uuid.Parse(warehouseID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT bb.bin_id, b.code, b.name, bb.material_id, m.code, m.name,
		       COALESCE(bb.lot_id::text,''), COALESCE(l.lot_number,''), bb.quantity::text
		FROM bin_balances bb
		JOIN storage_locations b ON b.tenant_id=bb.tenant_id AND b.id=bb.bin_id
		JOIN materials m ON m.tenant_id=bb.tenant_id AND m.id=bb.material_id
		LEFT JOIN material_lots l ON l.tenant_id=bb.tenant_id AND l.id=bb.lot_id
		WHERE bb.tenant_id=$1 AND b.warehouse_id=$2 AND bb.quantity > 0
		ORDER BY b.code, m.name`, p.ActiveTenant.ID, warehouseID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var binID, binCode, binName, materialID, materialCode, materialName, lotID, lotNumber, qty string
		if err := rows.Scan(&binID, &binCode, &binName, &materialID, &materialCode, &materialName,
			&lotID, &lotNumber, &qty); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"bin_id": binID, "bin_code": binCode, "bin_name": binName,
			"material_id": materialID, "material_code": materialCode, "material_name": materialName,
			"lot_id": lotID, "lot_number": lotNumber, "quantity": qty})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handlePutAwaySuggestions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	warehouseID := r.PathValue("id")
	if _, err := uuid.Parse(warehouseID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	materialID := strings.TrimSpace(r.URL.Query().Get("material_id"))
	quantityRaw := strings.TrimSpace(r.URL.Query().Get("quantity"))
	if _, err := uuid.Parse(materialID); err != nil {
		a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
		return
	}
	quantity := decimal.Zero
	if quantityRaw != "" {
		parsed, err := parseDecimal(quantityRaw, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		quantity = parsed
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT b.id, b.code, b.name, b.capacity_quantity::text,
		       COALESCE((SELECT sum(bb.quantity) FROM bin_balances bb
		           WHERE bb.tenant_id=b.tenant_id AND bb.bin_id=b.id),0)::text,
		       CASE WHEN b.default_material_id=$3 THEN 0 ELSE 1 END AS priority
		FROM storage_locations b
		WHERE b.tenant_id=$1 AND b.warehouse_id=$2
		ORDER BY priority, b.code`, p.ActiveTenant.ID, warehouseID, materialID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	remaining := quantity
	for rows.Next() {
		var id, code, name, capacity, used string
		var priority int
		if err := rows.Scan(&id, &code, &name, &capacity, &used, &priority); err != nil {
			a.fail(w, r, err)
			return
		}
		capacityValue := decimal.RequireFromString(capacity)
		usedValue := decimal.RequireFromString(used)
		available := decimal.Zero
		if capacityValue.GreaterThan(decimal.Zero) {
			available = decimal.Max(capacityValue.Sub(usedValue), decimal.Zero)
		} else {
			available = decimal.NewFromInt(1_000_000_000)
		}
		if available.LessThanOrEqual(decimal.Zero) {
			continue
		}
		suggested := available
		if quantity.GreaterThan(decimal.Zero) {
			if remaining.LessThan(available) {
				suggested = remaining
			}
			remaining = remaining.Sub(suggested)
		}
		out = append(out, map[string]any{"bin_id": id, "code": code, "name": name,
			"capacity_quantity": capacity, "used_quantity": used,
			"available_capacity": available.StringFixed(2), "suggested_quantity": suggested.StringFixed(2),
			"preferred": priority == 0})
		if quantity.GreaterThan(decimal.Zero) && remaining.IsZero() {
			break
		}
	}
	writeData(w, http.StatusOK, map[string]any{"material_id": materialID,
		"requested_quantity": quantity.StringFixed(2),
		"fully_allocated":    remaining.IsZero(), "bins": out}, nil)
}

func (a *API) handlePutAway(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.edit") {
		return
	}
	warehouseID := r.PathValue("id")
	if _, err := uuid.Parse(warehouseID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		MaterialID string `json:"material_id"`
		BinID      string `json:"bin_id"`
		LotID      string `json:"lot_id"`
		Quantity   string `json:"quantity"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.MaterialID); err != nil {
		a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
		return
	}
	if _, err := uuid.Parse(req.BinID); err != nil {
		a.fail(w, r, invalid("bin_id", "INVALID", "Select a valid bin."))
		return
	}
	quantity, err := parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	zeroLot := "00000000-0000-0000-0000-000000000000"
	lotID := zeroLot
	if strings.TrimSpace(req.LotID) != "" {
		if _, err := uuid.Parse(req.LotID); err != nil {
			a.fail(w, r, invalid("lot_id", "INVALID", "Select a valid lot."))
			return
		}
		lotID = req.LotID
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var binWarehouse, capacityRaw string
		if err := tx.QueryRow(r.Context(), `
			SELECT warehouse_id::text, capacity_quantity::text FROM storage_locations
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, req.BinID).Scan(&binWarehouse, &capacityRaw); err != nil {
			return err
		}
		if binWarehouse != warehouseID {
			return invalid("bin_id", "MISMATCH", "The bin belongs to another warehouse.")
		}
		var warehouseStock decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(on_hand_quantity - reserved_quantity),0)
			FROM inventory_balances WHERE tenant_id=$1 AND material_id=$2 AND location_id=$3`,
			tenantID, req.MaterialID, warehouseID).Scan(&warehouseStock); err != nil {
			return err
		}
		var binStock decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(quantity),0) FROM bin_balances WHERE tenant_id=$1 AND bin_id=$2`,
			tenantID, req.BinID).Scan(&binStock); err != nil {
			return err
		}
		var allBinStock decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(bb.quantity),0) FROM bin_balances bb
			JOIN storage_locations b ON b.tenant_id=bb.tenant_id AND b.id=bb.bin_id
			WHERE bb.tenant_id=$1 AND b.warehouse_id=$2 AND bb.material_id=$3`,
			tenantID, warehouseID, req.MaterialID).Scan(&allBinStock); err != nil {
			return err
		}
		if allBinStock.Add(quantity).GreaterThan(warehouseStock) {
			return invalid("quantity", "INSUFFICIENT_STOCK", "Put-away exceeds the warehouse stock for this material.")
		}
		capacity := decimal.RequireFromString(capacityRaw)
		if capacity.GreaterThan(decimal.Zero) && binStock.Add(quantity).GreaterThan(capacity) {
			return invalid("quantity", "CAPACITY_EXCEEDED", "Put-away exceeds the bin capacity.")
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO bin_balances (tenant_id, bin_id, material_id, lot_id, quantity)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (tenant_id, bin_id, material_id, lot_id) DO UPDATE
			SET quantity=bin_balances.quantity+EXCLUDED.quantity, updated_at=now()`,
			tenantID, req.BinID, req.MaterialID, lotID, quantity.StringFixed(6)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "inventory.put_away", EntityType: "storage_location", EntityID: &req.BinID,
			After:         map[string]any{"material_id": req.MaterialID, "quantity": quantity.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"status": "put_away"}, nil)
}

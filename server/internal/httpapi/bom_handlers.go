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
)

type bomLine struct {
	ID               string  `json:"id"`
	MaterialID       string  `json:"material_id"`
	MaterialCode     string  `json:"material_code"`
	MaterialName     string  `json:"material_name"`
	QuantityPerYield string  `json:"quantity_per_yield"`
	Unit             string  `json:"unit"`
	WastePercent     string  `json:"waste_percent"`
	Notes            *string `json:"notes,omitempty"`
}

type bom struct {
	ID            string    `json:"id"`
	ProductID     string    `json:"product_id"`
	ProductName   string    `json:"product_name"`
	Revision      int       `json:"revision"`
	Status        string    `json:"status"`
	YieldQuantity string    `json:"yield_quantity"`
	Notes         *string   `json:"notes,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	Lines         []bomLine `json:"lines,omitempty"`
}

const bomSelect = `
	SELECT b.id, b.product_id, p.name, b.revision, b.status, b.yield_quantity::text, b.notes, b.created_at
	FROM bom_headers b
	JOIN products p ON p.tenant_id=b.tenant_id AND p.id=b.product_id`

func scanBOM(row rowScanner) (bom, error) {
	var b bom
	err := row.Scan(&b.ID, &b.ProductID, &b.ProductName, &b.Revision, &b.Status, &b.YieldQuantity, &b.Notes, &b.CreatedAt)
	return b, err
}

func (a *API) loadBOMLines(ctx context.Context, tenantID, bomID string) ([]bomLine, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT l.id, l.material_id, m.code, m.name, l.quantity_per_yield::text,
		       COALESCE(u.code,''), l.waste_percent::text, l.notes
		FROM bom_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		LEFT JOIN units_of_measure u ON u.tenant_id=m.tenant_id AND u.id=l.unit_id
		WHERE l.tenant_id=$1 AND l.bom_id=$2 ORDER BY l.sort_order`, tenantID, bomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bomLine
	for rows.Next() {
		var l bomLine
		if err := rows.Scan(&l.ID, &l.MaterialID, &l.MaterialCode, &l.MaterialName,
			&l.QuantityPerYield, &l.Unit, &l.WastePercent, &l.Notes); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (a *API) loadBOM(ctx context.Context, tenantID, id string) (bom, error) {
	b, err := scanBOM(a.pool.QueryRow(ctx, bomSelect+` WHERE b.tenant_id=$1 AND b.id=$2`, tenantID, id))
	if err != nil {
		return bom{}, err
	}
	b.Lines, err = a.loadBOMLines(ctx, tenantID, id)
	return b, err
}

func (a *API) handleListProductBOMs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.view") {
		return
	}
	productID := r.PathValue("id")
	if _, err := uuid.Parse(productID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), bomSelect+`
		WHERE b.tenant_id=$1 AND b.product_id=$2 ORDER BY b.revision DESC`, p.ActiveTenant.ID, productID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []bom{}
	for rows.Next() {
		b, err := scanBOM(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, b)
	}
	writeData(w, http.StatusOK, out, nil)
}

type bomCreateRequest struct {
	YieldQuantity string `json:"yield_quantity"`
	Notes         string `json:"notes"`
	Lines         []struct {
		MaterialID       string `json:"material_id"`
		QuantityPerYield string `json:"quantity_per_yield"`
		UnitID           string `json:"unit_id"`
		WastePercent     string `json:"waste_percent"`
		Notes            string `json:"notes"`
	} `json:"lines"`
}

func (a *API) handleCreateBOM(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.create") {
		return
	}
	productID := r.PathValue("id")
	if _, err := uuid.Parse(productID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req bomCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	yield := decimal.NewFromInt(1)
	if strings.TrimSpace(req.YieldQuantity) != "" {
		var err error
		yield, err = parseDecimal(req.YieldQuantity, "yield_quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if len(req.Lines) == 0 || len(req.Lines) > 100 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "A BOM needs between 1 and 100 lines."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM products WHERE tenant_id=$1 AND id=$2)`,
		tenantID, productID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}

	type prepared struct {
		in struct {
			MaterialID       string `json:"material_id"`
			QuantityPerYield string `json:"quantity_per_yield"`
			UnitID           string `json:"unit_id"`
			WastePercent     string `json:"waste_percent"`
			Notes            string `json:"notes"`
		}
		qty   decimal.Decimal
		waste decimal.Decimal
	}
	var lines []prepared
	for _, in := range req.Lines {
		if _, err := uuid.Parse(in.MaterialID); err != nil {
			a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
			return
		}
		qty, err := parseDecimal(in.QuantityPerYield, "quantity_per_yield", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		waste := decimal.Zero
		if strings.TrimSpace(in.WastePercent) != "" {
			waste, err = parseDecimal(in.WastePercent, "waste_percent", decimal.Zero, decimal.NewFromInt(100), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		lines = append(lines, prepared{in: in, qty: qty, waste: waste})
	}

	var bomID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var revision int
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(max(revision),0)+1 FROM bom_headers WHERE tenant_id=$1 AND product_id=$2`,
			tenantID, productID).Scan(&revision); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO bom_headers (tenant_id, product_id, revision, yield_quantity, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			tenantID, productID, revision, yield.String(), nullIfEmpty(req.Notes), p.User.ID).Scan(&bomID); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO bom_lines
					(tenant_id, bom_id, material_id, quantity_per_yield, unit_id, waste_percent, notes, sort_order)
				VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8)`,
				tenantID, bomID, l.in.MaterialID, l.qty.String(), l.in.UnitID, l.waste.String(),
				nullIfEmpty(l.in.Notes), i); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "bom.created", EntityType: "bom", EntityID: &bomID,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	b, err := a.loadBOM(r.Context(), tenantID, bomID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, b, nil)
}

func (a *API) handleGetBOM(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b, err := a.loadBOM(r.Context(), p.ActiveTenant.ID, id)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, b, nil)
}

func (a *API) handleReleaseBOM(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE bom_headers SET status='released', updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status='draft'`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, invalid("status", "INVALID_TRANSITION", "Only draft BOMs can be released."))
		return
	}
	b, err := a.loadBOM(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, b, nil)
}

type requirementRow struct {
	MaterialID   string `json:"material_id"`
	MaterialCode string `json:"material_code"`
	MaterialName string `json:"material_name"`
	Unit         string `json:"unit"`
	Gross        string `json:"gross_requirement"`
	Available    string `json:"available"`
	Shortage     string `json:"shortage"`
	Suggested    string `json:"suggested_purchase"`
}

func (a *API) handleBOMRequirements(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	qtyRaw := r.URL.Query().Get("quantity")
	if qtyRaw == "" {
		qtyRaw = "1"
	}
	quantity, err := parseDecimal(qtyRaw, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var yield decimal.Decimal
	if err := a.pool.QueryRow(r.Context(), `
		SELECT yield_quantity FROM bom_headers WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&yield); err != nil {
		if err == pgx.ErrNoRows {
			a.fail(w, r, errNotFound)
			return
		}
		a.fail(w, r, err)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.material_id, m.code, m.name, COALESCE(u.code,''), l.quantity_per_yield::text, l.waste_percent::text,
		       COALESCE((SELECT sum(b.on_hand_quantity - b.reserved_quantity) FROM inventory_balances b
		           WHERE b.tenant_id=l.tenant_id AND b.material_id=l.material_id),0)::text
		FROM bom_lines l
		JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		LEFT JOIN units_of_measure u ON u.tenant_id=m.tenant_id AND u.id=m.base_unit_id
		WHERE l.tenant_id=$1 AND l.bom_id=$2 ORDER BY l.sort_order`, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []requirementRow{}
	for rows.Next() {
		var materialID, code, name, unit, perYield, waste, available string
		if err := rows.Scan(&materialID, &code, &name, &unit, &perYield, &waste, &available); err != nil {
			a.fail(w, r, err)
			return
		}
		per := decimal.RequireFromString(perYield)
		wasteRate := decimal.RequireFromString(waste)
		avail := decimal.RequireFromString(available)
		gross := quantity.Div(yield).Mul(per).Mul(decimal.NewFromInt(1).Add(wasteRate.Div(decimal.NewFromInt(100))))
		shortage := gross.Sub(avail)
		suggested := decimal.Zero
		if shortage.IsPositive() {
			suggested = shortage
		} else {
			shortage = decimal.Zero
		}
		out = append(out, requirementRow{MaterialID: materialID, MaterialCode: code, MaterialName: name, Unit: unit,
			Gross: moneyString(gross), Available: moneyString(avail), Shortage: moneyString(shortage),
			Suggested: moneyString(suggested)})
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"bom_id": id, "quantity": quantity.String(), "materials": out}, nil)
}

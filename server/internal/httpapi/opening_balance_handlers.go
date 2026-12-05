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

type openingBalanceLine struct {
	ID         string  `json:"id"`
	Category   string  `json:"category"`
	MaterialID *string `json:"material_id,omitempty"`
	Material   *string `json:"material_name,omitempty"`
	CustomerID *string `json:"customer_id,omitempty"`
	Customer   *string `json:"customer_name,omitempty"`
	SupplierID *string `json:"supplier_id,omitempty"`
	Supplier   *string `json:"supplier_name,omitempty"`
	Quantity   string  `json:"quantity"`
	UnitCost   string  `json:"unit_cost"`
	Amount     string  `json:"amount"`
	Reference  *string `json:"reference,omitempty"`
	Notes      *string `json:"notes,omitempty"`
}

type openingBalance struct {
	ID         string               `json:"id"`
	AsOfDate   string               `json:"as_of_date"`
	Status     string               `json:"status"`
	Notes      *string              `json:"notes,omitempty"`
	CreatedAt  time.Time            `json:"created_at"`
	PostedAt   *time.Time           `json:"posted_at,omitempty"`
	Lines      []openingBalanceLine `json:"lines"`
	StockTotal string               `json:"stock_total"`
	Receivable string               `json:"receivable_total"`
	Payable    string               `json:"payable_total"`
}

func (a *API) loadOpeningBalance(r *http.Request, tenantID, id string) (openingBalance, error) {
	var balance openingBalance
	err := a.pool.QueryRow(r.Context(), `
		SELECT id, as_of_date::text, status, notes, created_at, posted_at
		FROM opening_balances WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&balance.ID, &balance.AsOfDate, &balance.Status, &balance.Notes, &balance.CreatedAt, &balance.PostedAt)
	if err != nil {
		return balance, err
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.category, l.material_id::text, m.name, l.customer_id::text, c.name,
		       l.supplier_id::text, s.name, l.quantity::text, l.unit_cost::text, l.amount::text,
		       l.reference, l.notes
		FROM opening_balance_lines l
		LEFT JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		LEFT JOIN customers c ON c.tenant_id=l.tenant_id AND c.id=l.customer_id
		LEFT JOIN suppliers s ON s.tenant_id=l.tenant_id AND s.id=l.supplier_id
		WHERE l.tenant_id=$1 AND l.balance_id=$2 ORDER BY l.created_at`, tenantID, id)
	if err != nil {
		return balance, err
	}
	defer rows.Close()
	balance.Lines = []openingBalanceLine{}
	stock, receivable, payable := decimal.Zero, decimal.Zero, decimal.Zero
	for rows.Next() {
		var line openingBalanceLine
		if err := rows.Scan(&line.ID, &line.Category, &line.MaterialID, &line.Material,
			&line.CustomerID, &line.Customer, &line.SupplierID, &line.Supplier,
			&line.Quantity, &line.UnitCost, &line.Amount, &line.Reference, &line.Notes); err != nil {
			return balance, err
		}
		amount := decimal.RequireFromString(line.Amount)
		switch line.Category {
		case "stock":
			stock = stock.Add(amount)
		case "receivable":
			receivable = receivable.Add(amount)
		case "payable":
			payable = payable.Add(amount)
		}
		balance.Lines = append(balance.Lines, line)
	}
	balance.StockTotal = stock.StringFixed(2)
	balance.Receivable = receivable.StringFixed(2)
	balance.Payable = payable.StringFixed(2)
	return balance, rows.Err()
}

func (a *API) handleGetOpeningBalance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	var id string
	err := a.pool.QueryRow(r.Context(), `
		SELECT id FROM opening_balances WHERE tenant_id=$1
		ORDER BY (status='draft') DESC, created_at DESC LIMIT 1`, p.ActiveTenant.ID).Scan(&id)
	if err == pgx.ErrNoRows {
		writeData(w, http.StatusOK, nil, nil)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	balance, err := a.loadOpeningBalance(r, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, balance, nil)
}

func (a *API) handleListOpeningBalances(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id FROM opening_balances WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 50`,
		p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			a.fail(w, r, err)
			return
		}
		ids = append(ids, id)
	}
	out := []openingBalance{}
	for _, id := range ids {
		balance, err := a.loadOpeningBalance(r, p.ActiveTenant.ID, id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, balance)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateOpeningBalance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		AsOfDate string `json:"as_of_date"`
		Notes    string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	asOf, err := parseDate(req.AsOfDate, "as_of_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `
			SELECT id FROM opening_balances WHERE tenant_id=$1 AND status='draft' FOR UPDATE`, tenantID).Scan(&id)
		if err == nil {
			_, err = tx.Exec(r.Context(), `
				UPDATE opening_balances SET as_of_date=$2, notes=NULLIF($3,''), updated_at=now()
				WHERE tenant_id=$1 AND id=$4`, tenantID, asOf, req.Notes, id)
			return err
		}
		if err != pgx.ErrNoRows {
			return err
		}
		return tx.QueryRow(r.Context(), `
			INSERT INTO opening_balances (tenant_id, as_of_date, notes, created_by)
			VALUES ($1,$2,NULLIF($3,''),$4) RETURNING id`,
			tenantID, asOf, req.Notes, p.User.ID).Scan(&id)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	balance, err := a.loadOpeningBalance(r, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, balance, nil)
}

func (a *API) handleAddOpeningBalanceLine(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	balanceID := r.PathValue("id")
	if _, err := uuid.Parse(balanceID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Category   string `json:"category"`
		MaterialID string `json:"material_id"`
		CustomerID string `json:"customer_id"`
		SupplierID string `json:"supplier_id"`
		Quantity   string `json:"quantity"`
		UnitCost   string `json:"unit_cost"`
		Amount     string `json:"amount"`
		Reference  string `json:"reference"`
		Notes      string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var status string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT status FROM opening_balances WHERE tenant_id=$1 AND id=$2`,
		tenantID, balanceID).Scan(&status); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "draft" {
		writeError(w, r, http.StatusConflict, "BALANCE_POSTED", "Only draft opening balances can be edited.")
		return
	}
	qty := decimal.Zero
	cost := decimal.Zero
	amount := decimal.Zero
	var err error
	switch req.Category {
	case "stock":
		if _, err := uuid.Parse(req.MaterialID); err != nil {
			a.fail(w, r, invalid("material_id", "INVALID", "Select a material for a stock line."))
			return
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM materials WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.MaterialID).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("material_id", "NOT_FOUND", "Material was not found."))
			return
		}
		qty, err = parseDecimal(req.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if strings.TrimSpace(req.UnitCost) != "" {
			cost, err = parseDecimal(req.UnitCost, "unit_cost", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		amount = qty.Mul(cost)
	case "receivable":
		if _, err := uuid.Parse(req.CustomerID); err != nil {
			a.fail(w, r, invalid("customer_id", "INVALID", "Select a customer for a receivable."))
			return
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM customers WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.CustomerID).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("customer_id", "NOT_FOUND", "Customer was not found."))
			return
		}
		amount, err = parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	case "payable":
		if _, err := uuid.Parse(req.SupplierID); err != nil {
			a.fail(w, r, invalid("supplier_id", "INVALID", "Select a supplier for a payable."))
			return
		}
		var exists bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM suppliers WHERE tenant_id=$1 AND id=$2)`,
			tenantID, req.SupplierID).Scan(&exists); err != nil || !exists {
			a.fail(w, r, invalid("supplier_id", "NOT_FOUND", "Supplier was not found."))
			return
		}
		amount, err = parseDecimal(req.Amount, "amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	default:
		a.fail(w, r, invalid("category", "INVALID", "Category must be stock, receivable or payable."))
		return
	}
	if amount.LessThanOrEqual(decimal.Zero) {
		a.fail(w, r, invalid("amount", "INVALID", "Opening balance lines need a positive amount."))
		return
	}
	lineID := ""
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO opening_balance_lines
				(tenant_id, balance_id, category, material_id, customer_id, supplier_id,
				 quantity, unit_cost, amount, reference, notes)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,
			        $7,$8,$9,NULLIF($10,''),NULLIF($11,'')) RETURNING id`,
			tenantID, balanceID, req.Category, req.MaterialID, req.CustomerID, req.SupplierID,
			qty.String(), cost.String(), amount.String(), req.Reference, req.Notes).Scan(&lineID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "opening_balance.line_added", EntityType: "opening_balance_line", EntityID: &lineID,
			After:         map[string]any{"balance_id": balanceID, "category": req.Category, "amount": amount.StringFixed(2)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	balance, err := a.loadOpeningBalance(r, tenantID, balanceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, balance, nil)
}

func (a *API) handleDeleteOpeningBalanceLine(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	balanceID, lineID := r.PathValue("id"), r.PathValue("lineID")
	if _, err := uuid.Parse(lineID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM opening_balance_lines l USING opening_balances b
		WHERE l.tenant_id=$1 AND l.id=$2 AND b.tenant_id=l.tenant_id AND b.id=l.balance_id AND b.status='draft'`,
		p.ActiveTenant.ID, lineID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	balance, err := a.loadOpeningBalance(r, p.ActiveTenant.ID, balanceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, balance, nil)
}

func (a *API) handlePostOpeningBalance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	balanceID := r.PathValue("id")
	if _, err := uuid.Parse(balanceID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		var asOf time.Time
		if err := tx.QueryRow(r.Context(), `
			SELECT status, as_of_date FROM opening_balances
			WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, balanceID).Scan(&status, &asOf); err != nil {
			return err
		}
		if status != "draft" {
			return invalid("status", "INVALID_TRANSITION", "This opening balance is already posted.")
		}
		rows, err := tx.Query(r.Context(), `
			SELECT id, material_id::text, quantity::text, unit_cost::text, amount::text
			FROM opening_balance_lines
			WHERE tenant_id=$1 AND balance_id=$2 AND category='stock'`, tenantID, balanceID)
		if err != nil {
			return err
		}
		type stockLine struct{ id, materialID, quantity, unitCost, amount string }
		lines := []stockLine{}
		for rows.Next() {
			var line stockLine
			if err := rows.Scan(&line.id, &line.materialID, &line.quantity, &line.unitCost, &line.amount); err != nil {
				rows.Close()
				return err
			}
			lines = append(lines, line)
		}
		rows.Close()
		var totalLines int
		if err := tx.QueryRow(r.Context(), `
			SELECT count(*) FROM opening_balance_lines WHERE tenant_id=$1 AND balance_id=$2`,
			tenantID, balanceID).Scan(&totalLines); err != nil {
			return err
		}
		if totalLines == 0 {
			return invalid("lines", "REQUIRED", "Add at least one opening balance line before posting.")
		}
		if len(lines) > 0 {
			var locationID string
			if err := tx.QueryRow(r.Context(), `
				SELECT id FROM tenant_locations WHERE tenant_id=$1 AND status='active'
				ORDER BY is_default DESC, created_at LIMIT 1`, tenantID).Scan(&locationID); err != nil {
				return invalid("location", "REQUIRED", "Add an active location before posting stock opening balances.")
			}
			number, err := numbering.Next(r.Context(), tx, tenantID, "inventory_transaction", "OPEN-", 5)
			if err != nil {
				return err
			}
			var transactionID string
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO inventory_transactions
					(tenant_id, transaction_number, transaction_type, status, transaction_date,
					 source_document_type, source_document_id, notes, posted_at, posted_by)
				VALUES ($1,$2,'opening','posted',$3,'opening_balance',$4,'Opening stock',$5,$6)
				RETURNING id`, tenantID, number, asOf, balanceID, time.Now(), p.User.ID).Scan(&transactionID); err != nil {
				return err
			}
			for _, line := range lines {
				qty := decimal.RequireFromString(line.quantity)
				cost := decimal.RequireFromString(line.unitCost)
				value := decimal.RequireFromString(line.amount)
				var unitID *string
				_ = tx.QueryRow(r.Context(), `SELECT base_unit_id::text FROM materials WHERE tenant_id=$1 AND id=$2`,
					tenantID, line.materialID).Scan(&unitID)
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO inventory_transaction_lines
						(tenant_id, transaction_id, material_id, to_location_id, quantity, unit_id,
						 base_quantity, unit_cost, value, line_type, notes)
					VALUES ($1,$2,$3,$4,$5,$6,$5,$7,$8,'opening','Opening balance')`,
					tenantID, transactionID, line.materialID, locationID, line.quantity,
					unitID, line.unitCost, line.amount); err != nil {
					return err
				}
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO inventory_balances
						(tenant_id, material_id, location_id, on_hand_quantity)
					VALUES ($1,$2,$3,$4)
					ON CONFLICT (tenant_id, material_id, location_id, lot_id)
					DO UPDATE SET on_hand_quantity=inventory_balances.on_hand_quantity + EXCLUDED.on_hand_quantity,
					              updated_at=now()`,
					tenantID, line.materialID, locationID, qty.String()); err != nil {
					return err
				}
				_ = cost
				_ = value
			}
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE opening_balances SET status='posted', posted_by=$3, posted_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, balanceID, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "opening_balance.posted", EntityType: "opening_balance", EntityID: &balanceID,
			After:         map[string]any{"stock_lines": len(lines), "total_lines": totalLines},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	balance, err := a.loadOpeningBalance(r, tenantID, balanceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, balance, nil)
}

package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/numbering"
)

type portalCart struct {
	ID           string           `json:"id"`
	TenantID     string           `json:"tenant_id"`
	SupplierName string           `json:"supplier_name"`
	Name         string           `json:"name"`
	Currency     string           `json:"currency"`
	Status       string           `json:"status"`
	Notes        *string          `json:"notes,omitempty"`
	LineCount    int              `json:"line_count"`
	Subtotal     string           `json:"subtotal"`
	UpdatedAt    string           `json:"updated_at"`
	Lines        []portalCartLine `json:"lines,omitempty"`
}

type portalCartLine struct {
	ID          string  `json:"id"`
	ProductID   *string `json:"product_id,omitempty"`
	Description string  `json:"description"`
	Quantity    string  `json:"quantity"`
	Unit        string  `json:"unit"`
	UnitPrice   string  `json:"unit_price"`
	TaxRate     string  `json:"tax_rate"`
	SortOrder   int     `json:"sort_order"`
}

type cartLineInput struct {
	ProductID   string `json:"product_id"`
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit"`
	UnitPrice   string `json:"unit_price"`
	TaxRate     string `json:"tax_rate"`
}

func (a *API) handlePortalCarts(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT c.id, c.tenant_id, COALESCE(NULLIF(bp.business_name,''), t.display_name), c.name,
		       c.currency, c.status, c.notes, c.updated_at::text,
		       (SELECT count(*) FROM customer_cart_lines l WHERE l.cart_id=c.id),
		       COALESCE((SELECT sum(l.quantity*l.unit_price) FROM customer_cart_lines l WHERE l.cart_id=c.id),0)::text
		FROM customer_carts c
		JOIN customer_accounts ca ON ca.id=c.account_id
		JOIN tenants t ON t.id=c.tenant_id
		LEFT JOIN tenant_business_profiles bp ON bp.tenant_id=t.id
		WHERE ca.id = ANY($1::uuid[]) AND c.status <> 'abandoned'
		ORDER BY c.updated_at DESC`, toUUIDArray(ids))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []portalCart{}
	for rows.Next() {
		var item portalCart
		if err := rows.Scan(&item.ID, &item.TenantID, &item.SupplierName, &item.Name, &item.Currency,
			&item.Status, &item.Notes, &item.UpdatedAt, &item.LineCount, &item.Subtotal); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreatePortalCart(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	var req struct {
		AccountID string          `json:"account_id"`
		Name      string          `json:"name"`
		Notes     string          `json:"notes"`
		Lines     []cartLineInput `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID, customerID, currency, err := a.portalCartAccount(r, ids, req.AccountID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Saved cart"
	}
	if len(name) > 120 {
		a.fail(w, r, invalid("name", "TOO_LONG", "Cart name must be 120 characters or fewer."))
		return
	}
	var cartID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_carts (tenant_id, customer_id, account_id, name, currency, notes)
			VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')) RETURNING id`,
			tenantID, customerID, req.AccountID, name, currency, strings.TrimSpace(req.Notes)).Scan(&cartID); err != nil {
			return err
		}
		if err := insertCartLines(r, tx, tenantID, cartID, req.Lines); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: "buyer.cart_created", EntityType: "customer_cart", EntityID: &cartID,
			After: map[string]any{"name": name, "lines": len(req.Lines)}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondPortalCart(w, r, tenantID, cartID, ids)
}

func (a *API) handlePortalCart(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	cartID := r.PathValue("cartID")
	tenantID, err := a.portalCartTenant(r, ids, cartID)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	a.respondPortalCart(w, r, tenantID, cartID, ids)
}

func (a *API) handleUpdatePortalCart(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	cartID := r.PathValue("cartID")
	tenantID, err := a.portalCartTenant(r, ids, cartID)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name  string          `json:"name"`
		Notes string          `json:"notes"`
		Lines []cartLineInput `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if strings.TrimSpace(req.Name) != "" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE customer_carts SET name=$3, notes=NULLIF($4,''), updated_at=now()
				WHERE tenant_id=$1 AND id=$2`, tenantID, cartID,
				strings.TrimSpace(req.Name), strings.TrimSpace(req.Notes)); err != nil {
				return err
			}
		}
		if req.Lines != nil {
			if _, err := tx.Exec(r.Context(), `DELETE FROM customer_cart_lines WHERE tenant_id=$1 AND cart_id=$2`,
				tenantID, cartID); err != nil {
				return err
			}
			if err := insertCartLines(r, tx, tenantID, cartID, req.Lines); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondPortalCart(w, r, tenantID, cartID, ids)
}

func (a *API) handleDeletePortalCart(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	cartID := r.PathValue("cartID")
	tenantID, err := a.portalCartTenant(r, ids, cartID)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `DELETE FROM customer_carts WHERE tenant_id=$1 AND id=$2`,
		tenantID, cartID); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleSaveOrderAsCart(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	orderID := r.PathValue("orderID")
	tenantID, customerID, accountID, _, orderNumber, ok := a.portalOrderContext(r, ids, orderID)
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	var currency string
	if err := a.pool.QueryRow(r.Context(), `SELECT currency FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, orderID).Scan(&currency); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var cartID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_carts (tenant_id, customer_id, account_id, name, currency, notes)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			tenantID, customerID, accountID, "Reorder "+orderNumber, currency,
			"Saved from order "+orderNumber).Scan(&cartID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO customer_cart_lines
				(tenant_id, cart_id, description, quantity, unit, unit_price, tax_rate, sort_order)
			SELECT tenant_id, $2, description, quantity, unit, unit_rate, tax_rate, sort_order
			FROM sales_order_lines WHERE tenant_id=$1 AND order_id=$3`,
			tenantID, cartID, orderID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: "buyer.cart_saved_from_order", EntityType: "customer_cart",
			EntityID: &cartID, After: map[string]any{"order_id": orderID}, CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.respondPortalCart(w, r, tenantID, cartID, ids)
}

func (a *API) handleConvertCartToOrder(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	cartID := r.PathValue("cartID")
	var tenantID, customerID, cartName, currency, status string
	err := a.pool.QueryRow(r.Context(), `
		SELECT c.tenant_id, c.customer_id, c.name, c.currency, c.status
		FROM customer_carts c
		JOIN customer_accounts ca ON ca.id=c.account_id
		WHERE c.id=$1 AND ca.id = ANY($2::uuid[])`, cartID, toUUIDArray(ids)).
		Scan(&tenantID, &customerID, &cartName, &currency, &status)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if status != "active" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Only an active cart can be converted to an order."))
		return
	}
	lines, err := a.loadPortalCartLines(r, tenantID, cartID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(lines) == 0 {
		a.fail(w, r, invalid("lines", "EMPTY", "Add at least one line before creating an order."))
		return
	}
	var orderID, orderNumber string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		number, err := numbering.Next(r.Context(), tx, tenantID, "sales_order", "SO-", 5)
		if err != nil {
			return err
		}
		orderNumber = number
		subtotal, taxTotal := decimal.Zero, decimal.Zero
		for _, line := range lines {
			qty := decimal.RequireFromString(line.Quantity)
			price := decimal.RequireFromString(line.UnitPrice)
			taxRate := decimal.RequireFromString(line.TaxRate)
			lineSubtotal := qty.Mul(price)
			tax := lineSubtotal.Mul(taxRate).Div(decimal.NewFromInt(100))
			subtotal = subtotal.Add(lineSubtotal)
			taxTotal = taxTotal.Add(tax)
		}
		grandTotal := subtotal.Add(taxTotal)
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date,
				 status, priority, currency, subtotal, tax_total, grand_total, notes)
			VALUES ($1,$2,$3,CURRENT_DATE,CURRENT_DATE+7,'draft','normal',$4,$5,$6,$7,$8)
			RETURNING id`, tenantID, number, customerID, currency,
			subtotal.StringFixed(4), taxTotal.StringFixed(4), grandTotal.StringFixed(4),
			"Draft order from saved cart "+cartName).Scan(&orderID); err != nil {
			return err
		}
		for i, line := range lines {
			qty := decimal.RequireFromString(line.Quantity)
			price := decimal.RequireFromString(line.UnitPrice)
			taxRate := decimal.RequireFromString(line.TaxRate)
			lineSubtotal := qty.Mul(price)
			tax := lineSubtotal.Mul(taxRate).Div(decimal.NewFromInt(100))
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO sales_order_lines
					(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
					 line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				tenantID, orderID, line.Description, line.Quantity, line.Unit, line.UnitPrice,
				line.TaxRate, lineSubtotal.StringFixed(4), tax.StringFixed(4),
				lineSubtotal.Add(tax).StringFixed(4), i); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE customer_carts SET status='ordered', updated_at=now() WHERE id=$1`, cartID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, priority)
			SELECT $1, tm.user_id, 'order.draft_cart', $2, $3, 'normal'
			FROM tenant_memberships tm WHERE tm.tenant_id=$1 AND tm.status='active'`,
			tenantID, "Buyer draft order "+orderNumber, "Draft order created from saved cart "+cartName+"."); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'order.draft_from_cart','sales_order',$2,$3)`,
			tenantID, orderID, map[string]any{"order_id": orderID, "cart_id": cartID}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: "buyer.cart_converted", EntityType: "sales_order",
			EntityID: &orderID, After: map[string]any{"cart_id": cartID, "order_number": orderNumber},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": orderID, "order_number": orderNumber, "status": "draft"}, nil)
}

func (a *API) portalCartAccount(r *http.Request, ids []string, accountID string) (string, string, string, error) {
	if _, err := uuid.Parse(accountID); err != nil {
		return "", "", "", invalid("account_id", "INVALID", "Select a supplier account.")
	}
	var tenantID, customerID, currency string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT ca.tenant_id, ca.customer_id, t.default_currency
		FROM customer_accounts ca JOIN tenants t ON t.id=ca.tenant_id
		WHERE ca.id=$1 AND ca.id = ANY($2::uuid[]) AND ca.status='active'`,
		accountID, toUUIDArray(ids)).Scan(&tenantID, &customerID, &currency); err != nil {
		return "", "", "", invalid("account_id", "NOT_FOUND", "Supplier account was not found.")
	}
	return tenantID, customerID, currency, nil
}

func (a *API) portalCartTenant(r *http.Request, ids []string, cartID string) (string, error) {
	var tenantID string
	err := a.pool.QueryRow(r.Context(), `
		SELECT c.tenant_id FROM customer_carts c
		JOIN customer_accounts ca ON ca.id=c.account_id
		WHERE c.id=$1 AND ca.id = ANY($2::uuid[])`, cartID, toUUIDArray(ids)).Scan(&tenantID)
	return tenantID, err
}

func insertCartLines(r *http.Request, tx pgx.Tx, tenantID, cartID string, lines []cartLineInput) error {
	for i, in := range lines {
		description := strings.TrimSpace(in.Description)
		quantity := strings.TrimSpace(in.Quantity)
		unit := strings.TrimSpace(in.Unit)
		if unit == "" {
			unit = "pcs"
		}
		if description == "" || quantity == "" {
			return invalid("lines", "INVALID", "Each cart line needs a description and quantity.")
		}
		qty, err := parseDecimal(quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			return err
		}
		price := decimal.Zero
		if strings.TrimSpace(in.UnitPrice) != "" {
			price, err = parseDecimal(in.UnitPrice, "unit_price", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
			if err != nil {
				return err
			}
		}
		taxRate := decimal.Zero
		if strings.TrimSpace(in.TaxRate) != "" {
			taxRate, err = parseDecimal(in.TaxRate, "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
			if err != nil {
				return err
			}
		}
		var productID any
		if strings.TrimSpace(in.ProductID) != "" {
			if _, err := uuid.Parse(in.ProductID); err != nil {
				return invalid("product_id", "INVALID", "Product is invalid.")
			}
			productID = in.ProductID
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO customer_cart_lines
				(tenant_id, cart_id, product_id, description, quantity, unit, unit_price, tax_rate, sort_order)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			tenantID, cartID, productID, description, qty.String(), unit,
			price.StringFixed(4), taxRate.StringFixed(4), i); err != nil {
			return err
		}
	}
	return nil
}

func (a *API) loadPortalCartLines(r *http.Request, tenantID, cartID string) ([]portalCartLine, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, product_id::text, description, quantity::text, unit, unit_price::text, tax_rate::text, sort_order
		FROM customer_cart_lines WHERE tenant_id=$1 AND cart_id=$2 ORDER BY sort_order`, tenantID, cartID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []portalCartLine{}
	for rows.Next() {
		var line portalCartLine
		if err := rows.Scan(&line.ID, &line.ProductID, &line.Description, &line.Quantity, &line.Unit,
			&line.UnitPrice, &line.TaxRate, &line.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	return out, rows.Err()
}

func (a *API) respondPortalCart(w http.ResponseWriter, r *http.Request, tenantID, cartID string, ids []string) {
	var item portalCart
	var accountID string
	err := a.pool.QueryRow(r.Context(), `
		SELECT c.id, c.tenant_id, COALESCE(NULLIF(bp.business_name,''), t.display_name), c.name,
		       c.currency, c.status, c.notes, c.updated_at::text, c.account_id
		FROM customer_carts c
		JOIN customer_accounts ca ON ca.id=c.account_id
		JOIN tenants t ON t.id=c.tenant_id
		LEFT JOIN tenant_business_profiles bp ON bp.tenant_id=t.id
		WHERE c.id=$1 AND ca.id = ANY($2::uuid[])`, cartID, toUUIDArray(ids)).
		Scan(&item.ID, &item.TenantID, &item.SupplierName, &item.Name, &item.Currency, &item.Status,
			&item.Notes, &item.UpdatedAt, &accountID)
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	item.Lines, err = a.loadPortalCartLines(r, tenantID, cartID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	item.LineCount = len(item.Lines)
	subtotal := decimal.Zero
	for _, line := range item.Lines {
		subtotal = subtotal.Add(decimal.RequireFromString(line.Quantity).Mul(decimal.RequireFromString(line.UnitPrice)))
	}
	item.Subtotal = subtotal.StringFixed(4)
	writeData(w, http.StatusOK, item, nil)
}

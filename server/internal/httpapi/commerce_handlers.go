package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/integrations"
	"github.com/sewio/sewio/internal/numbering"
)

var commerceProviders = map[string]bool{"shopify": true, "woocommerce": true}

func (a *API) handleImportCommerceOrders(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.create") {
		return
	}
	provider := strings.ToLower(r.PathValue("provider"))
	if !commerceProviders[provider] {
		a.fail(w, r, invalid("provider", "INVALID", "Commerce provider must be shopify or woocommerce."))
		return
	}
	var req struct {
		From  string `json:"from"`
		Limit int    `json:"limit"`
	}
	_ = decodeJSON(w, r, &req)
	since := time.Now().AddDate(0, 0, -30)
	if strings.TrimSpace(req.From) != "" {
		parsed, err := parseDate(req.From, "from")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		since = parsed
	}
	tenantID := p.ActiveTenant.ID
	config, enabled, err := a.integrationConfig(r.Context(), tenantID, "commerce", provider)
	if err != nil || !enabled {
		a.fail(w, r, invalid("integration", "NOT_CONFIGURED", "Enable this commerce integration first."))
		return
	}
	var orders []integrations.CommerceOrder
	if provider == "shopify" {
		orders, err = integrations.FetchShopifyOrders(r.Context(), config, since, req.Limit)
	} else {
		orders, err = integrations.FetchWooCommerceOrders(r.Context(), config, since, req.Limit)
	}
	if err != nil {
		a.markIntegrationCheck(r.Context(), tenantID, "commerce", provider, "import error: "+err.Error())
		a.fail(w, r, err)
		return
	}

	var runID string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO commerce_import_runs (tenant_id, provider, created_by)
		VALUES ($1,$2,$3) RETURNING id`, tenantID, provider, p.User.ID).Scan(&runID); err != nil {
		a.fail(w, r, err)
		return
	}
	imported, skipped, failed := 0, 0, 0
	errorsList := []string{}
	for _, order := range orders {
		var linked bool
		if err := a.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM commerce_order_links
			WHERE tenant_id=$1 AND provider=$2 AND external_order_id=$3)`,
			tenantID, provider, order.ExternalID).Scan(&linked); err != nil {
			failed++
			continue
		}
		if linked {
			skipped++
			continue
		}
		if err := a.importCommerceOrder(r.Context(), tenantID, provider, order); err != nil {
			failed++
			if len(errorsList) < 10 {
				errorsList = append(errorsList, order.Number+": "+err.Error())
			}
			continue
		}
		imported++
	}
	var message any
	if failed > 0 {
		message = strings.Join(errorsList, "; ")
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE commerce_import_runs SET imported=$3, skipped=$4, failed=$5,
		    error_message=$6, finished_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenantID, runID, imported, skipped, failed, message)
	a.markIntegrationCheck(r.Context(), tenantID, "commerce", provider,
		"import: "+itoaCount(imported)+" new, "+itoaCount(skipped)+" skipped, "+itoaCount(failed)+" failed")
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "commerce.orders_imported", EntityType: "commerce_run", EntityID: &runID,
		After: map[string]any{"provider": provider, "imported": imported, "skipped": skipped,
			"failed": failed, "since": since.Format("2006-01-02")},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]any{"run_id": runID, "provider": provider,
		"imported": imported, "skipped": skipped, "failed": failed, "errors": errorsList}, nil)
}

func itoaCount(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func (a *API) importCommerceOrder(ctx context.Context, tenantID, provider string, order integrations.CommerceOrder) error {
	currency := strings.ToUpper(strings.TrimSpace(order.Currency))
	if len(currency) != 3 {
		currency = "INR"
	}
	total, err := parseDecimal(defaultZeroString(order.Total), "total", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		return err
	}
	subtotal, err := parseDecimal(defaultZeroString(order.Subtotal), "subtotal", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		return err
	}
	tax, err := parseDecimal(defaultZeroString(order.Tax), "tax", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
	if err != nil {
		return err
	}
	if total.IsZero() {
		for _, line := range order.Lines {
			price, err := parseDecimal(defaultZeroString(line.Price), "price", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				return err
			}
			subtotal = subtotal.Add(price.Mul(decimal.NewFromInt(int64(line.Quantity))))
		}
		total = subtotal.Add(tax)
	}
	received := order.CreatedAt
	if received.IsZero() {
		received = time.Now()
	}
	customerName := strings.TrimSpace(order.CustomerName)
	if customerName == "" {
		customerName = "Commerce buyer"
	}
	var orderID, orderNumber string
	return database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		var customerID string
		findCustomer := `SELECT id::text FROM customers WHERE tenant_id=$1 AND (`
		args := []any{tenantID}
		clauses := []string{}
		if strings.TrimSpace(order.Email) != "" {
			args = append(args, strings.ToLower(strings.TrimSpace(order.Email)))
			clauses = append(clauses, "lower(email::text)=$"+itoaCount(len(args)))
		}
		if digits := onlyDigits(order.Phone); digits != "" {
			args = append(args, digits)
			clauses = append(clauses, "regexp_replace(COALESCE(phone,''),'[^0-9]','','g')=$"+itoaCount(len(args)))
		}
		if len(clauses) > 0 {
			findCustomer += strings.Join(clauses, " OR ") + ") LIMIT 1"
			_ = tx.QueryRow(ctx, findCustomer, args...).Scan(&customerID)
		}
		if customerID == "" {
			code, err := numbering.Next(ctx, tx, tenantID, "customer", "CUS-", 4)
			if err != nil {
				return err
			}
			var email any
			if strings.TrimSpace(order.Email) != "" {
				email = strings.ToLower(strings.TrimSpace(order.Email))
			}
			var phone any
			if strings.TrimSpace(order.Phone) != "" {
				phone = strings.TrimSpace(order.Phone)
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO customers (tenant_id, code, name, customer_type, email, phone, default_currency)
				VALUES ($1,$2,$3,'person',$4,$5,$6) RETURNING id`,
				tenantID, code, truncateText(customerName, 200), email, phone, currency).Scan(&customerID); err != nil {
				return err
			}
			if strings.TrimSpace(order.Address.Line1) != "" {
				_, _ = tx.Exec(ctx, `
					INSERT INTO customer_addresses (tenant_id, customer_id, address_type, label, line1,
					    city, state_code, postal_code, country_code, is_default)
					VALUES ($1,$2,'shipping','Imported',$3,$4,$5,$6,$7,true)`,
					tenantID, customerID, truncateText(order.Address.Line1, 255),
					truncateText(order.Address.City, 120), truncateText(order.Address.State, 40),
					truncateText(order.Address.Postcode, 20), countryCode(order.Address.Country))
			}
		}
		prefix := "SHOP-"
		if provider == "woocommerce" {
			prefix = "WOO-"
		}
		baseNumber := sanitizeOrderNumber(order.Number)
		if baseNumber == "" {
			baseNumber = truncateText(order.ExternalID, 24)
		}
		orderNumber = truncateText(prefix+baseNumber, 40)
		var exists bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sales_orders WHERE tenant_id=$1 AND order_number=$2)`,
			tenantID, orderNumber).Scan(&exists)
		if exists {
			suffix := "-" + truncateText(order.ExternalID, 12)
			orderNumber = truncateText(orderNumber, 40-len(suffix)) + suffix
		}
		note := "Imported from " + provider + " order " + order.Number
		if err := tx.QueryRow(ctx, `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status,
				 priority, currency, subtotal, tax_total, grand_total, notes, created_by)
			VALUES ($1,$2,$3,$4::date,($4::date + 7),'confirmed','normal',$5,$6,$7,$8,$9,$10)
			RETURNING id`, tenantID, orderNumber, customerID, received.Format("2006-01-02"), currency,
			subtotal.StringFixed(4), tax.StringFixed(4), total.StringFixed(4), note, nil).Scan(&orderID); err != nil {
			return err
		}
		for index, line := range order.Lines {
			price, err := parseDecimal(defaultZeroString(line.Price), "price", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				return err
			}
			quantity := line.Quantity
			if quantity < 1 {
				quantity = 1
			}
			lineSubtotal := price.Mul(decimal.NewFromInt(int64(quantity)))
			name := strings.TrimSpace(line.Name)
			if name == "" {
				name = line.SKU
			}
			if name == "" {
				name = "Imported item"
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO sales_order_lines
					(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
					 line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,'pcs',$5,0,$6,0,$6,$7)`,
				tenantID, orderID, truncateText(name, 500), quantity, price.StringFixed(4),
				lineSubtotal.StringFixed(4), index); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO commerce_order_links (tenant_id, provider, external_order_id, order_id, external_number)
			VALUES ($1,$2,$3,$4,$5)`, tenantID, provider, order.ExternalID, orderID, order.Number); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'order.imported','sales_order',$2,$3)`, tenantID, orderID,
			map[string]any{"provider": provider, "external_order_id": order.ExternalID,
				"order_number": orderNumber}); err != nil {
			return err
		}
		return nil
	})
}

func defaultZeroString(value string) string {
	if strings.TrimSpace(value) == "" {
		return "0"
	}
	return value
}

func onlyDigits(value string) string {
	var out strings.Builder
	for _, char := range value {
		if char >= '0' && char <= '9' {
			out.WriteRune(char)
		}
	}
	return out.String()
}

func sanitizeOrderNumber(value string) string {
	value = strings.TrimSpace(strings.TrimPrefix(value, "#"))
	value = strings.ReplaceAll(value, "#", "")
	value = strings.ReplaceAll(value, " ", "-")
	value = strings.ReplaceAll(value, "/", "-")
	return value
}

func countryCode(country string) string {
	value := strings.ToUpper(strings.TrimSpace(country))
	if len(value) == 2 {
		return value
	}
	switch value {
	case "INDIA":
		return "IN"
	case "UNITED STATES", "USA":
		return "US"
	case "UNITED KINGDOM", "UK":
		return "GB"
	}
	return "IN"
}

func (a *API) handleListCommerceRuns(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	provider := strings.ToLower(r.PathValue("provider"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, imported, skipped, failed, COALESCE(error_message,''), created_at, finished_at
		FROM commerce_import_runs WHERE tenant_id=$1 AND provider=$2 ORDER BY created_at DESC LIMIT 25`,
		p.ActiveTenant.ID, provider)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, message string
		var imported, skipped, failed int
		var createdAt time.Time
		var finishedAt *time.Time
		if err := rows.Scan(&id, &imported, &skipped, &failed, &message, &createdAt, &finishedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "imported": imported, "skipped": skipped,
			"failed": failed, "error_message": message, "created_at": createdAt, "finished_at": finishedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

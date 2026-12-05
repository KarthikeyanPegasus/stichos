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

func (a *API) handleListRFQs(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT q.id, q.rfq_number, q.title, q.due_date::text, q.status,
		       (SELECT count(*) FROM rfq_lines l WHERE l.tenant_id=q.tenant_id AND l.rfq_id=q.id),
		       (SELECT count(*) FROM rfq_quotes qt WHERE qt.tenant_id=q.tenant_id AND qt.rfq_id=q.id),
		       COALESCE(q.awarded_quote_id::text,''), COALESCE(q.purchase_order_id::text,''), q.created_at
		FROM rfqs q WHERE q.tenant_id=$1 ORDER BY q.created_at DESC LIMIT 100`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, number, title, due, status, awarded, poID string
		var lines, quotes int
		var createdAt time.Time
		if err := rows.Scan(&id, &number, &title, &due, &status, &lines, &quotes, &awarded, &poID, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "rfq_number": number, "title": title,
			"due_date": due, "status": status, "lines": lines, "quotes": quotes,
			"awarded_quote_id": awarded, "purchase_order_id": poID, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateRFQ(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.create") {
		return
	}
	var req struct {
		Title         string `json:"title"`
		RequisitionID string `json:"requisition_id"`
		DueDate       string `json:"due_date"`
		Notes         string `json:"notes"`
		Lines         []struct {
			MaterialID  string `json:"material_id"`
			Description string `json:"description"`
			Quantity    string `json:"quantity"`
			Unit        string `json:"unit"`
			TargetPrice string `json:"target_price"`
		} `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 200 {
		a.fail(w, r, invalid("title", "REQUIRED", "RFQ title is required."))
		return
	}
	due, err := parseDate(req.DueDate, "due_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 100 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "An RFQ needs between 1 and 100 lines."))
		return
	}
	type line struct {
		materialID, description, unit, qty, target string
	}
	lines := []line{}
	for _, in := range req.Lines {
		if _, err := uuid.Parse(in.MaterialID); err != nil {
			a.fail(w, r, invalid("material_id", "INVALID", "Select a valid material."))
			return
		}
		qty, err := parseDecimal(in.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		target := decimal.Zero
		if strings.TrimSpace(in.TargetPrice) != "" {
			parsed, err := parseDecimal(in.TargetPrice, "target_price", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			target = parsed
		}
		unit := strings.TrimSpace(in.Unit)
		if unit == "" {
			unit = "pcs"
		}
		description := strings.TrimSpace(in.Description)
		if description == "" {
			description = "RFQ material"
		}
		lines = append(lines, line{materialID: in.MaterialID, description: description, unit: unit,
			qty: qty.String(), target: target.StringFixed(4)})
	}
	tenantID := p.ActiveTenant.ID
	var id, number string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "rfq", "RFQ-", 5)
		if err != nil {
			return err
		}
		number = generated
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO rfqs (tenant_id, rfq_number, title, requisition_id, due_date, notes, created_by)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7) RETURNING id`,
			tenantID, number, req.Title, req.RequisitionID, due.Format("2006-01-02"),
			nullIfEmpty(req.Notes), p.User.ID).Scan(&id); err != nil {
			return err
		}
		for _, line := range lines {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO rfq_lines (tenant_id, rfq_id, material_id, description, quantity, unit, target_price)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`, tenantID, id, line.materialID, line.description,
				line.qty, line.unit, line.target); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "procurement.rfq_created", EntityType: "rfq", EntityID: &id,
			After:         map[string]any{"number": number, "lines": len(lines)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id, "rfq_number": number}, nil)
}

func (a *API) handleGetRFQ(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var number, title, due, status, awarded, poID string
	var notes string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT rfq_number, title, due_date::text, status, COALESCE(notes,''),
		       COALESCE(awarded_quote_id::text,''), COALESCE(purchase_order_id::text,'')
		FROM rfqs WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id).
		Scan(&number, &title, &due, &status, &notes, &awarded, &poID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	lineRows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.material_id, m.code, m.name, l.description, l.quantity::text, l.unit,
		       l.target_price::text
		FROM rfq_lines l JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		WHERE l.tenant_id=$1 AND l.rfq_id=$2 ORDER BY m.name`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	lines := []map[string]any{}
	for lineRows.Next() {
		var lineID, materialID, code, name, description, qty, unit, target string
		if err := lineRows.Scan(&lineID, &materialID, &code, &name, &description, &qty, &unit, &target); err != nil {
			lineRows.Close()
			a.fail(w, r, err)
			return
		}
		lines = append(lines, map[string]any{"id": lineID, "material_id": materialID,
			"material_code": code, "material_name": name, "description": description,
			"quantity": qty, "unit": unit, "target_price": target})
	}
	lineRows.Close()
	quoteRows, err := a.pool.Query(r.Context(), `
		SELECT q.id, q.supplier_id, s.name, q.quote_date::text, COALESCE(q.valid_until::text,''),
		       q.currency, q.lead_time_days, q.payment_terms, q.status,
		       COALESCE(sum(ql.unit_rate * l.quantity * (1 + ql.tax_rate/100)),0)::text
		FROM rfq_quotes q
		JOIN suppliers s ON s.tenant_id=q.tenant_id AND s.id=q.supplier_id
		LEFT JOIN rfq_quote_lines ql ON ql.tenant_id=q.tenant_id AND ql.quote_id=q.id
		LEFT JOIN rfq_lines l ON l.tenant_id=ql.tenant_id AND l.id=ql.rfq_line_id
		WHERE q.tenant_id=$1 AND q.rfq_id=$2
		GROUP BY q.id, q.supplier_id, s.name, q.quote_date, q.valid_until, q.currency,
		         q.lead_time_days, q.payment_terms, q.status
		ORDER BY 10`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	quotes := []map[string]any{}
	for quoteRows.Next() {
		var quoteID, supplierID, supplierName, quoteDate, validUntil, currency, terms, quoteStatus, total string
		var lead int
		if err := quoteRows.Scan(&quoteID, &supplierID, &supplierName, &quoteDate, &validUntil,
			&currency, &lead, &terms, &quoteStatus, &total); err != nil {
			quoteRows.Close()
			a.fail(w, r, err)
			return
		}
		quotes = append(quotes, map[string]any{"id": quoteID, "supplier_id": supplierID,
			"supplier_name": supplierName, "quote_date": quoteDate, "valid_until": validUntil,
			"currency": currency, "lead_time_days": lead, "payment_terms": terms,
			"status": quoteStatus, "total": decimal.RequireFromString(total).StringFixed(2)})
	}
	quoteRows.Close()
	writeData(w, http.StatusOK, map[string]any{"id": id, "rfq_number": number, "title": title,
		"due_date": due, "status": status, "notes": notes, "awarded_quote_id": awarded,
		"purchase_order_id": poID, "lines": lines, "quotes": quotes}, nil)
}

func (a *API) handleCreateRFQQuote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.edit") {
		return
	}
	rfqID := r.PathValue("id")
	if _, err := uuid.Parse(rfqID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		SupplierID   string `json:"supplier_id"`
		QuoteDate    string `json:"quote_date"`
		ValidUntil   string `json:"valid_until"`
		Currency     string `json:"currency"`
		LeadTimeDays int    `json:"lead_time_days"`
		PaymentTerms string `json:"payment_terms"`
		Notes        string `json:"notes"`
		Lines        []struct {
			RFQLineID    string `json:"rfq_line_id"`
			UnitRate     string `json:"unit_rate"`
			TaxRate      string `json:"tax_rate"`
			LeadTimeDays int    `json:"lead_time_days"`
		} `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.SupplierID); err != nil {
		a.fail(w, r, invalid("supplier_id", "INVALID", "Select a valid supplier."))
		return
	}
	quoteDate := time.Now().Format("2006-01-02")
	if strings.TrimSpace(req.QuoteDate) != "" {
		parsed, err := parseDate(req.QuoteDate, "quote_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		quoteDate = parsed.Format("2006-01-02")
	}
	var validUntil any
	if strings.TrimSpace(req.ValidUntil) != "" {
		parsed, err := parseDate(req.ValidUntil, "valid_until")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		validUntil = parsed.Format("2006-01-02")
	}
	if req.Currency == "" {
		req.Currency = "INR"
	}
	if len(req.Currency) != 3 {
		a.fail(w, r, invalid("currency", "INVALID", "Currency must be three letters."))
		return
	}
	if len(req.Lines) == 0 {
		a.fail(w, r, invalid("lines", "REQUIRED", "Provide at least one quote line."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var quoteID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(r.Context(), `SELECT status FROM rfqs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, rfqID).Scan(&status); err != nil {
			return err
		}
		if status == "awarded" || status == "cancelled" || status == "closed" {
			return invalid("rfq", "INVALID_STATE", "This RFQ is closed for new quotes.")
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO rfq_quotes (tenant_id, rfq_id, supplier_id, quote_date, valid_until, currency,
			  lead_time_days, payment_terms, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10) RETURNING id`,
			tenantID, rfqID, req.SupplierID, quoteDate, validUntil, strings.ToUpper(req.Currency),
			req.LeadTimeDays, req.PaymentTerms, nullIfEmpty(req.Notes), p.User.ID).Scan(&quoteID); err != nil {
			return err
		}
		for _, line := range req.Lines {
			if _, err := uuid.Parse(line.RFQLineID); err != nil {
				return invalid("rfq_line_id", "INVALID", "Each quote line needs a valid RFQ line.")
			}
			var exists bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM rfq_lines WHERE tenant_id=$1 AND rfq_id=$2 AND id=$3)`,
				tenantID, rfqID, line.RFQLineID).Scan(&exists); err != nil || !exists {
				return invalid("rfq_line_id", "NOT_FOUND", "An RFQ line was not found.")
			}
			rate, err := parseDecimal(line.UnitRate, "unit_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				return err
			}
			tax, err := parseDecimal(defaultZeroString(line.TaxRate), "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO rfq_quote_lines (tenant_id, quote_id, rfq_line_id, unit_rate, tax_rate, lead_time_days)
				VALUES ($1,$2,$3,$4,$5,$6)`, tenantID, quoteID, line.RFQLineID,
				rate.StringFixed(4), tax.String(), line.LeadTimeDays); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "procurement.rfq_quote_added", EntityType: "rfq", EntityID: &rfqID,
			After:         map[string]any{"quote_id": quoteID, "supplier_id": req.SupplierID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": quoteID}, nil)
}

func (a *API) handleAwardRFQ(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.approve") {
		return
	}
	rfqID := r.PathValue("id")
	if _, err := uuid.Parse(rfqID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		QuoteID string `json:"quote_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.QuoteID); err != nil {
		a.fail(w, r, invalid("quote_id", "INVALID", "Select a valid quote."))
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status, supplierID string
		if err := tx.QueryRow(r.Context(), `
			SELECT q.status, q.supplier_id::text FROM rfq_quotes q
			WHERE q.tenant_id=$1 AND q.rfq_id=$2 AND q.id=$3 FOR UPDATE`,
			tenantID, rfqID, req.QuoteID).Scan(&status, &supplierID); err != nil {
			return err
		}
		if status != "received" {
			return invalid("quote_id", "INVALID_STATE", "Only received quotes can be awarded.")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE rfq_quotes SET status='rejected' WHERE tenant_id=$1 AND rfq_id=$2 AND id<>$3 AND status='received'`,
			tenantID, rfqID, req.QuoteID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE rfq_quotes SET status='awarded' WHERE tenant_id=$1 AND id=$2`,
			tenantID, req.QuoteID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE rfqs SET status='awarded', awarded_quote_id=$3, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, rfqID, req.QuoteID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "procurement.rfq_awarded", EntityType: "rfq", EntityID: &rfqID,
			After:         map[string]any{"quote_id": req.QuoteID, "supplier_id": supplierID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "awarded"}, nil)
}

func (a *API) handleRFQComparison(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "procurement.view") {
		return
	}
	rfqID := r.PathValue("id")
	if _, err := uuid.Parse(rfqID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT l.id, l.description, l.quantity::text, l.unit, l.target_price::text,
		       q.id, s.id, s.name, ql.unit_rate::text, ql.tax_rate::text, ql.lead_time_days
		FROM rfq_lines l
		LEFT JOIN rfq_quote_lines ql ON ql.tenant_id=l.tenant_id AND ql.rfq_line_id=l.id
		LEFT JOIN rfq_quotes q ON q.tenant_id=ql.tenant_id AND q.id=ql.quote_id
		LEFT JOIN suppliers s ON s.tenant_id=q.tenant_id AND s.id=q.supplier_id
		WHERE l.tenant_id=$1 AND l.rfq_id=$2
		ORDER BY l.id, ql.unit_rate`, p.ActiveTenant.ID, rfqID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	type lineRow struct {
		ID          string
		Description string
		Quantity    string
		Unit        string
		Target      string
		Rates       []map[string]any
	}
	order := []string{}
	lines := map[string]*lineRow{}
	for rows.Next() {
		var lineID, description, qty, unit, target string
		var quoteID, supplierID, supplierName, rate, tax *string
		var lead *int
		if err := rows.Scan(&lineID, &description, &qty, &unit, &target, &quoteID, &supplierID,
			&supplierName, &rate, &tax, &lead); err != nil {
			a.fail(w, r, err)
			return
		}
		line := lines[lineID]
		if line == nil {
			line = &lineRow{ID: lineID, Description: description, Quantity: qty, Unit: unit, Target: target}
			lines[lineID] = line
			order = append(order, lineID)
		}
		if quoteID != nil && supplierID != nil && rate != nil {
			leadValue := 0
			if lead != nil {
				leadValue = *lead
			}
			name := ""
			if supplierName != nil {
				name = *supplierName
			}
			taxValue := ""
			if tax != nil {
				taxValue = *tax
			}
			line.Rates = append(line.Rates, map[string]any{"quote_id": *quoteID,
				"supplier_id": *supplierID, "supplier_name": name, "unit_rate": *rate,
				"tax_rate": taxValue, "lead_time_days": leadValue})
		}
	}
	out := []map[string]any{}
	for _, id := range order {
		line := lines[id]
		best := ""
		for _, rate := range line.Rates {
			value := rate["unit_rate"].(string)
			if best == "" || decimal.RequireFromString(value).LessThan(decimal.RequireFromString(best)) {
				best = value
			}
		}
		out = append(out, map[string]any{"rfq_line_id": line.ID, "description": line.Description,
			"quantity": line.Quantity, "unit": line.Unit, "target_price": line.Target,
			"best_unit_rate": best, "rates": line.Rates})
	}
	writeData(w, http.StatusOK, map[string]any{"rfq_id": rfqID, "lines": out}, nil)
}

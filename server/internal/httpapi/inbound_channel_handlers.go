package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

var inboundEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

func (a *API) handleListInboundChannels(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, channel, token_prefix, enabled, last_received_at, created_at
		FROM inbound_channels WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, channel, prefix string
		var enabled bool
		var lastReceived *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &name, &channel, &prefix, &enabled, &lastReceived, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "channel": channel,
			"token_prefix": prefix, "enabled": enabled, "last_received_at": lastReceived,
			"created_at": createdAt, "endpoint": "/api/v1/inbound/orders/" + prefix + "…"})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateInboundChannel(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Name              string `json:"name"`
		Channel           string `json:"channel"`
		DefaultCustomerID string `json:"default_customer_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) < 2 || len(req.Name) > 120 {
		a.fail(w, r, invalid("name", "OUT_OF_RANGE", "Channel name must be 2–120 characters."))
		return
	}
	if req.Channel == "" {
		req.Channel = "webhook"
	}
	if req.Channel != "webhook" && req.Channel != "whatsapp" && req.Channel != "email" {
		a.fail(w, r, invalid("channel", "INVALID", "Channel must be webhook, whatsapp or email."))
		return
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO inbound_channels
			(tenant_id, name, channel, token_hash, token_prefix, default_customer_id, created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7) RETURNING id`,
		p.ActiveTenant.ID, req.Name, req.Channel, hash, token[:10],
		req.DefaultCustomerID, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"id": id, "token": token, "channel": req.Channel,
		"endpoint": "/api/v1/inbound/orders/" + token,
		"note":     "Store this token now. It is not shown again.",
	}, nil)
}

func (a *API) handleUpdateInboundChannel(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name    *string `json:"name"`
		Enabled *bool   `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE inbound_channels SET name=COALESCE($3,name), enabled=COALESCE($4,enabled)
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Name, req.Enabled)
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

func (a *API) handleDeleteInboundChannel(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM inbound_channels WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id)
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

type inboundLine struct {
	Description string `json:"description"`
	Quantity    string `json:"quantity"`
	Unit        string `json:"unit"`
	UnitRate    string `json:"unit_rate"`
	TaxRate     string `json:"tax_rate"`
}

func (a *API) handleInboundOrder(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	if token == "" {
		a.fail(w, r, errNotFound)
		return
	}
	var channelID, tenantID, channelType, defaultCustomer string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT id, tenant_id, channel, COALESCE(default_customer_id::text,'')
		FROM inbound_channels WHERE token_hash=$1 AND enabled`, auth.HashToken(token)).
		Scan(&channelID, &tenantID, &channelType, &defaultCustomer); err != nil {
		writeError(w, r, http.StatusNotFound, "INBOUND_CHANNEL_NOT_FOUND", "This inbound token is invalid or disabled.")
		return
	}
	var req struct {
		From        string        `json:"from"`
		Subject     string        `json:"subject"`
		Body        string        `json:"body"`
		CustomerID  string        `json:"customer_id"`
		OrderNumber string        `json:"order_number"`
		Lines       []inboundLine `json:"lines"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.From = strings.TrimSpace(req.From)
	req.Subject = strings.TrimSpace(req.Subject)
	req.Body = strings.TrimSpace(req.Body)
	if req.From == "" && req.Body == "" && len(req.Lines) == 0 {
		a.fail(w, r, invalid("body", "REQUIRED", "Provide a sender, message or order lines."))
		return
	}

	var orderID, orderNumber string
	var updated bool
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if req.OrderNumber != "" {
			err := tx.QueryRow(r.Context(), `
				SELECT id, order_number FROM sales_orders WHERE tenant_id=$1 AND upper(order_number)=upper($2)`,
				tenantID, req.OrderNumber).Scan(&orderID, &orderNumber)
			if err == nil {
				note := "Inbound " + channelType + " message"
				if req.Subject != "" {
					note += ": " + req.Subject
				}
				if req.Body != "" {
					note += "\n" + req.Body
				}
				if _, err := tx.Exec(r.Context(), `
					UPDATE sales_orders SET notes=TRIM(BOTH E'\n' FROM COALESCE(notes,'') || E'\n' || $3),
					       version=version+1, updated_at=now()
					WHERE tenant_id=$1 AND id=$2`, tenantID, orderID, note); err != nil {
					return err
				}
				updated = true
				return nil
			}
			if err != pgx.ErrNoRows {
				return err
			}
		}
		customerID := strings.TrimSpace(req.CustomerID)
		if customerID == "" {
			customerID = defaultCustomer
		}
		if customerID != "" {
			var exists bool
			if err := tx.QueryRow(r.Context(), `
				SELECT EXISTS(SELECT 1 FROM customers WHERE tenant_id=$1 AND id=$2)`,
				tenantID, customerID).Scan(&exists); err != nil || !exists {
				customerID = ""
			}
		}
		email := inboundEmailPattern.FindString(req.From)
		if customerID == "" && email != "" {
			_ = tx.QueryRow(r.Context(), `
				SELECT id::text FROM customers WHERE tenant_id=$1 AND lower(email::text)=lower($2)
				LIMIT 1`, tenantID, email).Scan(&customerID)
		}
		if customerID == "" && req.From != "" {
			phone := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(req.From, "whatsapp:"), "+"))
			if phone != "" {
				_ = tx.QueryRow(r.Context(), `
					SELECT id::text FROM customers WHERE tenant_id=$1 AND regexp_replace(COALESCE(phone,''),'[^0-9]','','g') LIKE '%' || $2
					LIMIT 1`, tenantID, phone).Scan(&customerID)
			}
		}
		if customerID == "" {
			code, err := numbering.Next(r.Context(), tx, tenantID, "customer", "CUS-", 4)
			if err != nil {
				return err
			}
			name := req.From
			if name == "" {
				name = "Inbound buyer"
			}
			if email != "" {
				name = strings.Split(email, "@")[0]
			}
			var emailPtr any
			if email != "" {
				emailPtr = email
			}
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO customers (tenant_id, code, name, customer_type, email, phone)
				VALUES ($1,$2,$3,'person',$4,$5) RETURNING id`,
				tenantID, code, truncateText(name, 200), emailPtr, nullIfEmpty(req.From)).Scan(&customerID); err != nil {
				return err
			}
		}
		lines := req.Lines
		if len(lines) == 0 {
			description := req.Subject
			if description == "" {
				description = truncateText(req.Body, 200)
			}
			if description == "" {
				description = "Inbound order request"
			}
			lines = []inboundLine{{Description: description, Quantity: "1", Unit: "pcs", UnitRate: "0", TaxRate: "0"}}
		}
		if len(lines) > 50 {
			return invalid("lines", "OUT_OF_RANGE", "Inbound orders can have at most 50 lines.")
		}
		subtotal, taxTotal := decimal.Zero, decimal.Zero
		type computedLine struct {
			line                                    inboundLine
			qty, rate, taxRate, taxable, tax, total decimal.Decimal
		}
		computed := []computedLine{}
		for _, line := range lines {
			description := strings.TrimSpace(line.Description)
			if description == "" {
				description = "Inbound order line"
			}
			qty, err := parseDecimal(defaultZero(line.Quantity), "quantity", decimal.Zero, decimal.NewFromInt(1_000_000_000), false)
			if err != nil {
				return err
			}
			rate, err := parseDecimal(defaultZero(line.UnitRate), "unit_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000), true)
			if err != nil {
				return err
			}
			taxRate, err := parseDecimal(defaultZero(line.TaxRate), "tax_rate", decimal.Zero, decimal.NewFromInt(100), true)
			if err != nil {
				return err
			}
			taxable := qty.Mul(rate)
			tax := taxable.Mul(taxRate).Div(decimal.NewFromInt(100))
			subtotal = subtotal.Add(taxable)
			taxTotal = taxTotal.Add(tax)
			computed = append(computed, computedLine{line: inboundLine{Description: description, Unit: line.Unit,
				UnitRate: rate.String(), TaxRate: taxRate.String()}, qty: qty, rate: rate, taxRate: taxRate,
				taxable: taxable, tax: tax, total: taxable.Add(tax)})
		}
		grand := subtotal.Add(taxTotal).Round(2)
		number, err := numbering.Next(r.Context(), tx, tenantID, "sales_order", "SO-", 5)
		if err != nil {
			return err
		}
		orderNumber = number
		note := "Created from inbound " + channelType + " message"
		if req.Subject != "" {
			note += ": " + req.Subject
		}
		if req.Body != "" {
			note += "\n" + truncateText(req.Body, 2000)
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status,
				 priority, currency, subtotal, tax_total, grand_total, notes)
			VALUES ($1,$2,$3,CURRENT_DATE,CURRENT_DATE + 7,'confirmed','normal',
			        (SELECT default_currency FROM customers WHERE tenant_id=$1 AND id=$3),$4,$5,$6,$7)
			RETURNING id`, tenantID, number, customerID, subtotal.StringFixed(4),
			taxTotal.StringFixed(4), grand.StringFixed(4), note).Scan(&orderID); err != nil {
			return err
		}
		for i, line := range computed {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO sales_order_lines
					(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
					 line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				tenantID, orderID, line.line.Description, line.qty.String(), defaultZero(line.line.Unit),
				line.rate.String(), line.taxRate.String(), line.taxable.StringFixed(4),
				line.tax.StringFixed(4), line.total.StringFixed(4), i); err != nil {
				return err
			}
		}
		commChannel := "note"
		if channelType == "email" || channelType == "whatsapp" {
			commChannel = channelType
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO customer_communications
				(tenant_id, customer_id, channel, direction, subject, body)
			VALUES ($1,$2,$3,'inbound',$4,$5)`,
			tenantID, customerID, commChannel, truncateText(req.Subject, 240),
			truncateText(req.Body, 10000)); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'order.received.inbound','sales_order',$2,$3)`,
			tenantID, orderID, map[string]any{"order_id": orderID, "order_number": orderNumber,
				"channel": channelType, "source": "inbound"}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_ = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE inbound_channels SET last_received_at=now() WHERE id=$1`, channelID); err != nil {
			return err
		}
		action := "order.received.inbound"
		if updated {
			action = "order.updated.inbound"
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, priority)
			SELECT $1, tm.user_id, $2, $3, $4, 'high'
			FROM tenant_memberships tm WHERE tm.tenant_id=$1 AND tm.status='active'`,
			tenantID, action, "Inbound "+channelType+" "+orderNumber,
			truncateText(req.Subject+" "+req.Body, 180)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: action, EntityType: "sales_order", EntityID: &orderID,
			After: map[string]any{"channel": channelType, "updated": updated},
		})
	})
	writeData(w, http.StatusCreated, map[string]any{
		"order_id": orderID, "order_number": orderNumber, "updated": updated,
		"channel": channelType,
	}, nil)
}

var _ = json.Marshal
var _ = fmt.Sprintf

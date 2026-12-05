package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleOrderConfirmationPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	order, err := a.loadOrder(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	address := ""
	if order.DeliveryAddress != nil {
		address = *order.DeliveryAddress
	}
	if address == "" {
		var parts []string
		var line1, line2, city, state, postal *string
		_ = a.pool.QueryRow(r.Context(), `
			SELECT line1, line2, city, state_code, postal_code FROM customer_addresses
			WHERE tenant_id=$1 AND customer_id=$2 AND address_type='billing'
			ORDER BY is_default DESC, created_at LIMIT 1`,
			p.ActiveTenant.ID, order.CustomerID).Scan(&line1, &line2, &city, &state, &postal)
		for _, value := range []*string{line1, line2, city, state, postal} {
			if value != nil && strings.TrimSpace(*value) != "" {
				parts = append(parts, *value)
			}
		}
		address = strings.Join(parts, ", ")
	}

	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "ORDER CONFIRMATION", order.OrderNumber)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Customer: "+order.CustomerName, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Order date: "+order.ReceivedDate, "", 1, "R", false, 0, "")
	pdf.CellFormat(90, 5, "Promised delivery: "+order.PromisedDeliveryDate, "", 0, "L", false, 0, "")
	if order.CustomerPONumber != nil && *order.CustomerPONumber != "" {
		pdf.CellFormat(90, 5, "Customer PO: "+*order.CustomerPONumber, "", 1, "R", false, 0, "")
	} else {
		pdf.Ln(5)
	}
	if address != "" {
		pdf.MultiCell(0, 4, "Delivery address: "+address, "", "L", false)
	}
	if order.ShippingTerms != nil && *order.ShippingTerms != "" {
		pdf.CellFormat(0, 5, "Shipping terms: "+*order.ShippingTerms, "", 1, "L", false, 0, "")
	}
	pdf.Ln(4)

	widths := []float64{8, 84, 26, 24, 24, 24}
	pdfTableHeader(pdf, []string{"#", "Particulars", "Qty", "Unit", "Rate", "Amount"}, widths)
	for i, line := range order.Lines {
		desc := line.Description
		if len(desc) > 60 {
			desc = desc[:60] + "…"
		}
		values := []string{fmt.Sprintf("%d", i+1), desc,
			strings.TrimRight(strings.TrimRight(line.Quantity, "0"), "."), line.Unit,
			pdfMoney(line.UnitRate), pdfMoney(line.LineTotal)}
		for j, value := range values {
			align := "L"
			if j >= 2 {
				align = "R"
			}
			pdf.CellFormat(widths[j], 6, value, "B", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.Ln(3)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(130, 6, "Subtotal", "", 0, "R", false, 0, "")
	pdf.CellFormat(30, 6, pdfMoney(order.Subtotal), "", 1, "R", false, 0, "")
	pdf.CellFormat(130, 6, "Tax", "", 0, "R", false, 0, "")
	pdf.CellFormat(30, 6, pdfMoney(order.TaxTotal), "", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(130, 7, "Order total", "", 0, "R", false, 0, "")
	pdf.CellFormat(30, 7, pdfMoney(order.GrandTotal), "", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(100, 110, 120)
	pdf.Ln(4)
	if order.Notes != nil && *order.Notes != "" {
		pdf.MultiCell(0, 4, "Notes: "+*order.Notes, "", "L", false)
	}
	pdf.MultiCell(0, 4, "This is an order confirmation, not a tax invoice. Please quote the order number in all correspondence.", "", "L", false)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-confirmation.pdf"`, order.OrderNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

// handleSendOrderConfirmation queues a buyer email and records the
// communication on the customer timeline.
func (a *API) handleSendOrderConfirmation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	order, err := a.loadOrder(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var email, supplier string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(NULLIF(c.email::text,''),
		       (SELECT ct.email::text FROM customer_contacts ct
		        WHERE ct.tenant_id=c.tenant_id AND ct.customer_id=c.id AND ct.email IS NOT NULL
		        ORDER BY ct.is_primary DESC, ct.created_at LIMIT 1), '')
		FROM customers c WHERE c.tenant_id=$1 AND c.id=$2`, tenantID, order.CustomerID).Scan(&email)
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(legal_name, business_name) FROM tenant_business_profiles WHERE tenant_id=$1`,
		tenantID).Scan(&supplier)
	if email == "" {
		a.fail(w, r, invalid("email", "REQUIRED", "Add an email to the customer or a contact before sending the confirmation."))
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"order_number": order.OrderNumber, "supplier": supplier, "customer_name": order.CustomerName,
		"grand_total": order.GrandTotal, "promised_delivery_date": order.PromisedDeliveryDate,
	})
	var outboxID, commID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO buyer_email_outbox (tenant_id, customer_id, to_email, template_key, payload)
			VALUES ($1,$2,$3,'buyer.order_confirmation',$4) RETURNING id`,
			tenantID, order.CustomerID, email, payload).Scan(&outboxID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_orders SET confirmation_sent_at=now() WHERE tenant_id=$1 AND id=$2`,
			tenantID, id); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_communications
				(tenant_id, customer_id, channel, direction, subject, body, created_by)
			VALUES ($1,$2,'email','outbound',$3,$4,$5) RETURNING id`,
			tenantID, order.CustomerID, "Order confirmation "+order.OrderNumber,
			"Queued to "+email, p.User.ID).Scan(&commID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "order.confirmation_sent", EntityType: "sales_order", EntityID: &id,
			After:         map[string]any{"to": email, "outbox_id": outboxID, "communication_id": commID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusAccepted, map[string]any{
		"status": "queued", "to": email, "outbox_id": outboxID, "communication_id": commID,
		"note": "Email is delivered when SMTP is configured for this deployment.",
	}, nil)
}

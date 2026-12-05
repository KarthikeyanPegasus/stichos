package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

type subscriptionInvoiceDetail struct {
	ID            string     `json:"id"`
	InvoiceNumber string     `json:"invoice_number"`
	InvoiceDate   string     `json:"invoice_date"`
	Description   string     `json:"description"`
	PeriodStart   *time.Time `json:"period_start,omitempty"`
	PeriodEnd     *time.Time `json:"period_end,omitempty"`
	Subtotal      string     `json:"subtotal"`
	TaxTotal      string     `json:"tax_total"`
	Total         string     `json:"total"`
	Currency      string     `json:"currency"`
	Status        string     `json:"status"`
	TaxRate       string     `json:"tax_rate"`
	CGSTTotal     string     `json:"cgst_total"`
	SGSTTotal     string     `json:"sgst_total"`
	IGSTTotal     string     `json:"igst_total"`
	PlaceOfSupply *string    `json:"place_of_supply,omitempty"`
	SupplyType    string     `json:"supply_type"`
	PaidAt        *time.Time `json:"paid_at,omitempty"`
	RetryCount    int        `json:"retry_count"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	NextRetryAt   *time.Time `json:"next_retry_at,omitempty"`
	EmailedTo     *string    `json:"emailed_to,omitempty"`
	EmailedAt     *time.Time `json:"emailed_at,omitempty"`
	EmailStatus   *string    `json:"email_status,omitempty"`
}

func (a *API) loadSubscriptionInvoice(r *http.Request, tenantID, id string) (subscriptionInvoiceDetail, error) {
	var inv subscriptionInvoiceDetail
	err := a.pool.QueryRow(r.Context(), `
		SELECT id, invoice_number, invoice_date::text, description, period_start, period_end,
		       subtotal::text, tax_total::text, total::text, currency, status,
		       COALESCE(tax_rate,0)::text, COALESCE(cgst_total,0)::text, COALESCE(sgst_total,0)::text,
		       COALESCE(igst_total,0)::text, place_of_supply, COALESCE(supply_type,'intra'),
		       paid_at, retry_count, last_attempt_at, next_retry_at,
		       emailed_to::text, emailed_at, email_status
		FROM subscription_invoices WHERE tenant_id=$1 AND id=$2`, tenantID, id).
		Scan(&inv.ID, &inv.InvoiceNumber, &inv.InvoiceDate, &inv.Description, &inv.PeriodStart, &inv.PeriodEnd,
			&inv.Subtotal, &inv.TaxTotal, &inv.Total, &inv.Currency, &inv.Status,
			&inv.TaxRate, &inv.CGSTTotal, &inv.SGSTTotal, &inv.IGSTTotal,
			&inv.PlaceOfSupply, &inv.SupplyType, &inv.PaidAt, &inv.RetryCount, &inv.LastAttemptAt,
			&inv.NextRetryAt, &inv.EmailedTo, &inv.EmailedAt, &inv.EmailStatus)
	return inv, err
}

func (a *API) handleGetSubscriptionInvoice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	inv, err := a.loadSubscriptionInvoice(r, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, inv, nil)
}

func (a *API) handleSubscriptionInvoicePDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	inv, err := a.loadSubscriptionInvoice(r, tenantID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var businessName, addressJSON, gstin string
	var bankJSON []byte
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(legal_name,business_name), COALESCE(gstin,''), address_json, bank_details_json
		FROM tenant_business_profiles WHERE tenant_id=$1`, tenantID).
		Scan(&businessName, &gstin, &addressJSON, &bankJSON)
	var address map[string]string
	_ = json.Unmarshal([]byte(addressJSON), &address)
	parts := []string{}
	for _, key := range []string{"line1", "line2", "city", "state", "postal_code", "country"} {
		if value := strings.TrimSpace(address[key]); value != "" {
			parts = append(parts, value)
		}
	}
	seller := pdfBusiness{Name: "Sewio", Address: "Platform subscription billing", GSTIN: a.cfg.PlatformGSTStateCode}
	buyer := pdfBusiness{Name: businessName, Address: strings.Join(parts, ", "), GSTIN: gstin}

	pdf := newDocumentPDF()
	pdfHeader(pdf, seller, "SUBSCRIPTION INVOICE", inv.InvoiceNumber)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(95, 5, "Bill to: "+buyer.Name, "", 0, "L", false, 0, "")
	pdf.CellFormat(85, 5, "Invoice date: "+inv.InvoiceDate, "", 1, "R", false, 0, "")
	if buyer.Address != "" {
		pdf.CellFormat(95, 5, buyer.Address, "", 0, "L", false, 0, "")
	}
	if buyer.GSTIN != "" {
		pdf.CellFormat(85, 5, "GSTIN: "+buyer.GSTIN, "", 1, "R", false, 0, "")
	} else {
		pdf.Ln(-1)
	}
	if inv.PeriodStart != nil && inv.PeriodEnd != nil {
		pdf.CellFormat(180, 5, "Billing period: "+inv.PeriodStart.Format("2006-01-02")+" to "+inv.PeriodEnd.Format("2006-01-02"), "", 1, "L", false, 0, "")
	}
	if inv.PlaceOfSupply != nil {
		pdf.CellFormat(180, 5, "Place of supply: "+*inv.PlaceOfSupply+" · "+strings.ToUpper(inv.SupplyType), "", 1, "L", false, 0, "")
	}
	pdf.Ln(4)
	widths := []float64{100, 20, 60}
	pdfTableHeader(pdf, []string{"Description", "Tax %", "Amount"}, widths)
	pdf.CellFormat(widths[0], 7, inv.Description, "B", 0, "L", false, 0, "")
	pdf.CellFormat(widths[1], 7, inv.TaxRate+"%", "B", 0, "R", false, 0, "")
	pdf.CellFormat(widths[2], 7, pdfMoney(inv.Subtotal), "B", 1, "R", false, 0, "")
	pdf.Ln(3)
	totals := [][2]string{
		{"Subtotal", pdfMoney(inv.Subtotal)},
		{"CGST", pdfMoney(inv.CGSTTotal)},
		{"SGST", pdfMoney(inv.SGSTTotal)},
		{"IGST", pdfMoney(inv.IGSTTotal)},
		{"Total", pdfMoney(inv.Total)},
		{"Status", strings.ToUpper(inv.Status)},
	}
	pdf.SetX(115)
	for _, row := range totals {
		style := ""
		if row[0] == "Total" {
			style = "B"
		}
		pdf.SetFont("Helvetica", style, 9)
		pdf.CellFormat(35, 6, row[0], "", 0, "L", false, 0, "")
		pdf.CellFormat(45, 6, row[1], "", 1, "R", false, 0, "")
	}
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "", 8)
	pdf.MultiCell(0, 4, "This invoice covers the Sewio subscription for this workspace. "+
		"Automatic charging is attempted through the configured payment provider.", "", "L", false)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, inv.InvoiceNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

func (a *API) handleEmailSubscriptionInvoice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	_ = decodeOptionalJSON(w, r, &req)
	tenantID := p.ActiveTenant.ID
	inv, err := a.loadSubscriptionInvoice(r, tenantID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		_ = a.pool.QueryRow(r.Context(), `
			SELECT COALESCE(tbp.email::text, u.email::text)
			FROM tenants t
			LEFT JOIN tenant_business_profiles tbp ON tbp.tenant_id=t.id
			LEFT JOIN tenant_memberships tm ON tm.tenant_id=t.id AND tm.status='active'
			LEFT JOIN membership_roles mr ON mr.membership_id=tm.id
			LEFT JOIN roles r ON r.id=mr.role_id AND r.code='owner'
			LEFT JOIN users u ON u.id=tm.user_id
			WHERE t.id=$1 AND (r.id IS NOT NULL OR u.id IS NOT NULL)
			ORDER BY (r.id IS NOT NULL) DESC, tm.created_at LIMIT 1`, tenantID).Scan(&email)
	}
	if email == "" || !strings.Contains(email, "@") {
		a.fail(w, r, invalid("email", "REQUIRED", "Add a billing email or pass a recipient email."))
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"invoice_number": inv.InvoiceNumber, "amount": inv.Total, "currency": inv.Currency,
		"description": inv.Description, "status": inv.Status,
	})
	var outboxID string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO buyer_email_outbox (tenant_id, to_email, template_key, payload)
		VALUES ($1,$2,'tenant.subscription_invoice',$3) RETURNING id`,
		tenantID, email, payload).Scan(&outboxID); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		UPDATE subscription_invoices SET emailed_to=$3, emailed_at=now(), email_status='queued'
		WHERE tenant_id=$1 AND id=$2`, tenantID, id, email); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "subscription.invoice_emailed", EntityType: "subscription_invoice", EntityID: &id,
		After:         map[string]any{"to": email, "outbox_id": outboxID},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusAccepted, map[string]any{
		"status": "queued", "to": email, "outbox_id": outboxID,
		"note": "Email is delivered when SMTP is configured for this deployment.",
	}, nil)
}

package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type pdfBusiness struct {
	Name     string
	Address  string
	GSTIN    string
	Phone    string
	Email    string
	Bank     string
	Footer   string
	Logo     []byte
	LogoType string
}

func (a *API) pdfBusiness(r *http.Request, tenantID string) pdfBusiness {
	var b pdfBusiness
	var addressJSON, bankJSON []byte
	var logoKey *string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT business_name, COALESCE(phone,''), COALESCE(email::text,''), COALESCE(gstin,''),
		       address_json, bank_details_json, COALESCE(invoice_footer,''), logo_object_key
		FROM tenant_business_profiles WHERE tenant_id=$1`, tenantID).
		Scan(&b.Name, &b.Phone, &b.Email, &b.GSTIN, &addressJSON, &bankJSON, &b.Footer, &logoKey)
	if logoKey != nil && *logoKey != "" {
		switch ext := strings.ToLower(filepath.Ext(*logoKey)); ext {
		case ".png", ".jpg", ".jpeg":
			if data, err := os.ReadFile(filepath.Join(a.cfg.UploadDir, *logoKey)); err == nil {
				b.Logo = data
				if ext == ".png" {
					b.LogoType = "PNG"
				} else {
					b.LogoType = "JPG"
				}
			}
		}
	}
	var address map[string]string
	var bank map[string]string
	_ = json.Unmarshal(addressJSON, &address)
	_ = json.Unmarshal(bankJSON, &bank)
	parts := []string{}
	for _, key := range []string{"line1", "line2", "city", "state", "postal_code", "country"} {
		if v := strings.TrimSpace(address[key]); v != "" {
			parts = append(parts, v)
		}
	}
	b.Address = strings.Join(parts, ", ")
	if bank["bank_name"] != "" {
		b.Bank = fmt.Sprintf("%s · %s · A/C %s · IFSC %s",
			bank["bank_name"], bank["account_name"], bank["account_number"], bank["ifsc"])
	}
	if b.Name == "" {
		b.Name = "Sewio"
	}
	return b
}

func pdfMoney(value string) string {
	d, err := decimal.NewFromString(value)
	if err != nil {
		return "Rs. " + value
	}
	return "Rs. " + d.Round(2).StringFixed(2)
}

func newDocumentPDF() *fpdf.Fpdf {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(true, 18)
	pdf.AddPage()
	return pdf
}

func pdfHeader(pdf *fpdf.Fpdf, b pdfBusiness, title, number string) {
	leftX, leftWidth := 15.0, 110.0
	if len(b.Logo) > 0 {
		options := fpdf.ImageOptions{ImageType: b.LogoType}
		if img := pdf.RegisterImageOptionsReader("business-logo", options, bytes.NewReader(b.Logo)); img != nil {
			pdf.ImageOptions("business-logo", 15, 14, 18, 18, false, options, 0, "")
			leftX, leftWidth = 37, 88
		}
	}
	pdf.SetXY(leftX, 15)
	pdf.SetTextColor(24, 54, 79)
	pdf.SetFont("Helvetica", "B", 17)
	pdf.CellFormat(leftWidth, 8, b.Name, "", 0, "L", false, 0, "")
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(60, 8, title, "", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(90, 100, 110)
	pdf.SetX(leftX)
	if b.Address != "" {
		pdf.CellFormat(leftWidth, 4, b.Address, "", 0, "L", false, 0, "")
	}
	pdf.CellFormat(60, 4, number, "", 1, "R", false, 0, "")
	pdf.SetX(leftX)
	if b.GSTIN != "" {
		pdf.CellFormat(leftWidth, 4, "GSTIN: "+b.GSTIN, "", 0, "L", false, 0, "")
	}
	pdf.CellFormat(60, 4, "", "", 1, "R", false, 0, "")
	pdf.SetX(leftX)
	if b.Phone != "" {
		pdf.CellFormat(leftWidth, 4, b.Phone, "", 1, "L", false, 0, "")
	} else {
		pdf.Ln(4)
	}
	pdf.SetDrawColor(24, 54, 79)
	pdf.SetLineWidth(0.6)
	pdf.Line(15, pdf.GetY()+2, 195, pdf.GetY()+2)
	pdf.Ln(6)
}

func pdfSectionTitle(pdf *fpdf.Fpdf, label string) {
	pdf.SetFont("Helvetica", "B", 8)
	pdf.SetTextColor(49, 92, 125)
	pdf.CellFormat(0, 5, strings.ToUpper(label), "", 1, "L", false, 0, "")
	pdf.SetTextColor(20, 20, 20)
}

func pdfTableHeader(pdf *fpdf.Fpdf, headers []string, widths []float64) {
	pdf.SetFillColor(231, 238, 244)
	pdf.SetFont("Helvetica", "B", 8)
	for i, header := range headers {
		pdf.CellFormat(widths[i], 7, header, "B", 0, "L", true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetFont("Helvetica", "", 8)
}

func (a *API) handleInvoicePDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	inv, err := a.loadInvoice(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	var templateTitle, templateFooter, templateTerms string
	showGSTIN, showBank := true, true
	var templateID *string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT title, COALESCE(footer,''), COALESCE(terms,''), show_gstin, show_bank, id::text
		FROM invoice_templates WHERE tenant_id=$1
		  AND (id = NULLIF($2,'')::uuid OR ($2='' AND is_default))
		LIMIT 1`, p.ActiveTenant.ID, func() string {
		if inv.TemplateID != nil {
			return *inv.TemplateID
		}
		return ""
	}()).Scan(&templateTitle, &templateFooter, &templateTerms, &showGSTIN, &showBank, &templateID); err == nil {
		_ = templateID
	}
	if templateTitle == "" {
		templateTitle = "TAX INVOICE"
	}
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, templateTitle, inv.InvoiceNumber)

	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Bill to: "+inv.CustomerName, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Invoice date: "+inv.InvoiceDate, "", 1, "R", false, 0, "")
	if inv.CustomerGSTIN != nil && showGSTIN {
		pdf.CellFormat(90, 5, "GSTIN: "+*inv.CustomerGSTIN, "", 0, "L", false, 0, "")
	}
	pdf.CellFormat(90, 5, "Due date: "+inv.DueDate, "", 1, "R", false, 0, "")
	if inv.OrderID != nil {
		pdf.CellFormat(90, 5, "Order reference: "+*inv.OrderID, "", 1, "L", false, 0, "")
	}
	pdf.Ln(4)

	widths := []float64{8, 72, 16, 22, 22, 14, 26}
	pdfTableHeader(pdf, []string{"#", "Particulars", "HSN", "Qty", "Rate", "Tax %", "Amount"}, widths)
	for i, line := range inv.Lines {
		desc := line.Description
		if len(desc) > 58 {
			desc = desc[:58] + "…"
		}
		values := []string{
			fmt.Sprintf("%d", i+1), desc, stringValue(line.HSNCode),
			strings.TrimRight(strings.TrimRight(line.Quantity, "0"), ".") + " " + line.Unit,
			pdfMoney(line.UnitRate), line.TaxRate + "%", pdfMoney(line.LineTotal),
		}
		for j, value := range values {
			align := "L"
			if j >= 3 {
				align = "R"
			}
			pdf.CellFormat(widths[j], 6, value, "B", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}

	pdf.Ln(3)
	startY := pdf.GetY()
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetXY(15, startY)
	pdf.MultiCell(105, 5, "Amount in words: "+inv.AmountInWords, "", "L", false)
	pdf.SetXY(125, startY)
	totals := [][2]string{
		{"Subtotal", pdfMoney(inv.Subtotal)},
		{"Tax", pdfMoney(inv.TaxTotal)},
		{"Round-off", pdfMoney(inv.RoundOff)},
		{"Total", pdfMoney(inv.GrandTotal)},
		{"Paid", pdfMoney(inv.AmountPaid)},
		{"Outstanding", pdfMoney(inv.Outstanding)},
	}
	pdf.SetX(125)
	for _, row := range totals {
		style := ""
		if row[0] == "Total" {
			style = "B"
		}
		pdf.SetFont("Helvetica", style, 9)
		pdf.CellFormat(35, 6, row[0], "", 0, "L", false, 0, "")
		pdf.CellFormat(35, 6, row[1], "", 1, "R", false, 0, "")
	}
	pdf.SetY(pdf.GetY() + 6)
	if b.Bank != "" && showBank {
		pdf.SetFont("Helvetica", "", 8)
		pdf.MultiCell(0, 4, "Bank: "+b.Bank, "", "L", false)
	}
	if templateTerms != "" {
		pdf.SetFont("Helvetica", "", 8)
		pdf.MultiCell(0, 4, templateTerms, "", "L", false)
	}
	pdf.Ln(3)
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(100, 110, 120)
	footer := templateFooter
	if footer == "" {
		footer = b.Footer
	}
	if footer == "" {
		footer = a.tenantPreferenceString(r, p.ActiveTenant.ID, "billing.invoice_footer")
	}
	if footer == "" {
		footer = "Thank you for your business."
	}
	pdf.MultiCell(0, 4, footer, "T", "C", false)

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, inv.InvoiceNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

func (a *API) handleQuotationPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quotations.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	q, err := a.loadQuotation(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "QUOTATION", q.QuoteNumber)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Quoted to: "+q.CustomerName, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Quote date: "+q.QuoteDate, "", 1, "R", false, 0, "")
	pdf.CellFormat(90, 5, "Validity: "+q.ValidUntil, "", 1, "R", false, 0, "")
	pdf.Ln(4)
	widths := []float64{8, 90, 24, 26, 32}
	pdfTableHeader(pdf, []string{"#", "Particulars", "Qty", "Rate", "Amount"}, widths)
	for i, line := range q.Lines {
		desc := line.Description
		if len(desc) > 70 {
			desc = desc[:70] + "…"
		}
		values := []string{fmt.Sprintf("%d", i+1), desc,
			strings.TrimRight(strings.TrimRight(line.Quantity, "0"), ".") + " " + line.Unit,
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
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(148, 7, "Quotation total", "", 0, "R", false, 0, "")
	pdf.CellFormat(32, 7, pdfMoney(q.GrandTotal), "", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(100, 110, 120)
	pdf.Ln(4)
	pdf.MultiCell(0, 4, "This quotation is valid until "+q.ValidUntil+". Prices are exclusive of taxes unless stated.", "", "L", false)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, q.QuoteNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

func (a *API) handleDeliveryChallanPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	d, err := a.loadDelivery(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "DELIVERY CHALLAN", d.DeliveryNumber)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Deliver to: "+d.CustomerName, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Delivery date: "+d.DeliveryDate, "", 1, "R", false, 0, "")
	pdf.CellFormat(90, 5, "Order: "+d.OrderNumber, "", 0, "L", false, 0, "")
	if d.Carrier != nil {
		pdf.CellFormat(90, 5, "Carrier: "+*d.Carrier, "", 1, "R", false, 0, "")
	} else {
		pdf.Ln(5)
	}
	if d.TrackingNumber != nil {
		pdf.CellFormat(0, 5, "Tracking: "+*d.TrackingNumber, "", 1, "L", false, 0, "")
	}
	if d.TransporterName != nil {
		pdf.CellFormat(0, 5, "Transporter: "+*d.TransporterName+transportGSTIN(d.TransporterGSTIN), "", 1, "L", false, 0, "")
	}
	if d.VehicleNumber != nil {
		pdf.CellFormat(0, 5, "Vehicle: "+*d.VehicleNumber+" · "+humanTransportMode(d.TransportMode), "", 1, "L", false, 0, "")
	}
	if d.EWayBillNumber != nil {
		pdf.CellFormat(0, 5, "E-way bill: "+*d.EWayBillNumber+" ("+d.EWayStatus+")", "", 1, "L", false, 0, "")
	}
	pdf.Ln(4)
	widths := []float64{8, 120, 26, 26}
	pdfTableHeader(pdf, []string{"#", "Item", "Quantity", "Unit"}, widths)
	for i, line := range d.Lines {
		pdf.CellFormat(widths[0], 6, fmt.Sprintf("%d", i+1), "B", 0, "L", false, 0, "")
		pdf.CellFormat(widths[1], 6, deliveryLineDisplay(line), "B", 0, "L", false, 0, "")
		pdf.CellFormat(widths[2], 6, line.Quantity, "B", 0, "R", false, 0, "")
		pdf.CellFormat(widths[3], 6, "", "B", 1, "R", false, 0, "")
	}
	pdf.Ln(18)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 6, "Received by: ______________________", "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 6, "Authorised signatory: ________________", "", 1, "R", false, 0, "")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, d.DeliveryNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

func stringValue(v *string) string {
	if v == nil {
		return "—"
	}
	return *v
}

func transportGSTIN(gstin *string) string {
	if gstin == nil || *gstin == "" {
		return ""
	}
	return " · GSTIN " + *gstin
}

func humanTransportMode(mode string) string {
	if mode == "" {
		return "road"
	}
	return strings.ToUpper(mode[:1]) + mode[1:]
}

package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// handlePortalInvoicePDF lets a signed-in buyer download an invoice that
// belongs to one of their orders.
func (a *API) handlePortalInvoicePDF(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	invoiceID := strings.TrimSpace(r.PathValue("invoiceID"))
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := uuid.Parse(invoiceID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var tenantID string
	err := a.pool.QueryRow(r.Context(), `
		SELECT i.tenant_id FROM sales_invoices i
		JOIN sales_orders o ON o.tenant_id=i.tenant_id AND o.id=i.order_id
		JOIN customer_accounts ca ON ca.tenant_id=o.tenant_id AND ca.customer_id=o.customer_id
		JOIN tenants t ON t.id=i.tenant_id
		WHERE i.id=$1 AND i.order_id=$2 AND ca.id=ANY($3::uuid[])
		  AND i.status <> 'void' AND t.status NOT IN ('closed','suspended')`,
		invoiceID, orderID, toUUIDArray(ids)).Scan(&tenantID)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	inv, err := a.loadInvoice(r.Context(), tenantID, invoiceID)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	b := a.pdfBusiness(r, tenantID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "TAX INVOICE", inv.InvoiceNumber)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Bill to: "+inv.CustomerName, "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 5, "Invoice date: "+inv.InvoiceDate, "", 1, "R", false, 0, "")
	if inv.CustomerGSTIN != nil {
		pdf.CellFormat(90, 5, "GSTIN: "+*inv.CustomerGSTIN, "", 0, "L", false, 0, "")
	}
	pdf.CellFormat(90, 5, "Due date: "+inv.DueDate, "", 1, "R", false, 0, "")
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
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "", 8)
	pdf.MultiCell(0, 4, "This invoice was issued by "+b.Name+" through Sewio.", "", "L", false)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, inv.InvoiceNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

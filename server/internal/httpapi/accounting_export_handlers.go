package httpapi

import (
	"context"
	"encoding/csv"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/identity"
)

type ledgerRow struct {
	Date      string
	Type      string
	Number    string
	Party     string
	Account   string
	Debit     decimal.Decimal
	Credit    decimal.Decimal
	Narration string
}

func (a *API) handleAccountingExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	rowsOut := a.buildLedgerRows(r.Context(), tenantID, rg.From, rg.To)
	sort.SliceStable(rowsOut, func(i, j int) bool {
		if rowsOut[i].Date == rowsOut[j].Date {
			return rowsOut[i].Number < rowsOut[j].Number
		}
		return rowsOut[i].Date < rowsOut[j].Date
	})

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "tally" || format == "xml" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="tally-vouchers-`+rg.From+`-`+rg.To+`.xml"`)
		var out strings.Builder
		out.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
		out.WriteString(`<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER><BODY><IMPORTDATA><REQUESTDESC><REPORTNAME>Vouchers</REPORTNAME></REQUESTDESC><REQUESTDATA>` + "\n")
		for _, row := range rowsOut {
			voucherType := "Journal"
			switch row.Type {
			case "Sales":
				voucherType = "Sales"
			case "Receipt":
				voucherType = "Receipt"
			case "Purchase":
				voucherType = "Purchase"
			case "Payment":
				voucherType = "Payment"
			}
			amount := row.Debit
			if amount.IsZero() {
				amount = row.Credit
			}
			out.WriteString(`<TALLYMESSAGE xmlns:UDF="TallyUDF"><VOUCHER VCHTYPE="` + html.EscapeString(voucherType) + `" ACTION="Create">`)
			out.WriteString(`<DATE>` + strings.ReplaceAll(row.Date, "-", "") + `</DATE>`)
			out.WriteString(`<VOUCHERNUMBER>` + html.EscapeString(row.Number) + `</VOUCHERNUMBER>`)
			out.WriteString(`<PARTYLEDGERNAME>` + html.EscapeString(row.Party) + `</PARTYLEDGERNAME>`)
			out.WriteString(`<AMOUNT>` + amount.StringFixed(2) + `</AMOUNT>`)
			out.WriteString(`<NARRATION>` + html.EscapeString(row.Account+": "+row.Narration) + `</NARRATION>`)
			out.WriteString(`</VOUCHER></TALLYMESSAGE>` + "\n")
		}
		out.WriteString(`</REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>` + "\n")
		_, _ = w.Write([]byte(out.String()))
	} else {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="accounting-`+rg.From+`-`+rg.To+`.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"date", "voucher_type", "voucher_number", "party", "account", "debit", "credit", "narration"})
		for _, row := range rowsOut {
			_ = cw.Write([]string{row.Date, row.Type, row.Number, row.Party, row.Account,
				row.Debit.StringFixed(2), row.Credit.StringFixed(2), row.Narration})
		}
		cw.Flush()
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "reports.exported", EntityType: "report",
		After: map[string]any{"report": "accounting", "format": format, "from": rg.From, "to": rg.To,
			"rows": len(rowsOut), "generated_at": time.Now().UTC()},
		CorrelationID: correlationID(r.Context()),
	})
	_ = fmt.Sprint
}

func (a *API) buildLedgerRows(ctx context.Context, tenantID, from, to string) []ledgerRow {
	rowsOut := []ledgerRow{}
	appendRows := func(query string) {
		rows, err := a.pool.Query(ctx, query, tenantID, from, to)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var row ledgerRow
			var debit, credit string
			if err := rows.Scan(&row.Date, &row.Type, &row.Number, &row.Party, &row.Account,
				&debit, &credit, &row.Narration); err != nil {
				continue
			}
			row.Debit = decimal.RequireFromString(debit)
			row.Credit = decimal.RequireFromString(credit)
			if row.Debit.IsZero() && row.Credit.IsZero() {
				continue
			}
			rowsOut = append(rowsOut, row)
		}
	}
	appendRows(`SELECT invoice_date::text, 'Sales', invoice_number, customer_name,
		'Accounts Receivable', grand_total::text, '0', 'Invoice ' || invoice_number
		FROM sales_invoices WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3
		  AND status NOT IN ('draft','void')`)
	appendRows(`SELECT invoice_date::text, 'Sales', invoice_number, customer_name,
		'Sales', '0', subtotal::text, 'Invoice ' || invoice_number || ' taxable value'
		FROM sales_invoices WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3
		  AND status NOT IN ('draft','void')`)
	appendRows(`SELECT invoice_date::text, 'Sales', invoice_number, customer_name,
		'GST Output', '0', tax_total::text, 'Invoice ' || invoice_number || ' GST'
		FROM sales_invoices WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3
		  AND status NOT IN ('draft','void') AND tax_total > 0`)
	appendRows(`SELECT rc.receipt_date::text, 'Receipt', rc.receipt_number, c.name,
		'Bank', rc.amount::text, '0', 'Receipt ' || rc.receipt_number
		FROM customer_receipts rc JOIN customers c ON c.tenant_id=rc.tenant_id AND c.id=rc.customer_id
		WHERE rc.tenant_id=$1 AND rc.receipt_date BETWEEN $2 AND $3 AND rc.status='posted'`)
	appendRows(`SELECT rc.receipt_date::text, 'Receipt', rc.receipt_number, c.name,
		'Accounts Receivable', '0', rc.amount::text, 'Receipt ' || rc.receipt_number
		FROM customer_receipts rc JOIN customers c ON c.tenant_id=rc.tenant_id AND c.id=rc.customer_id
		WHERE rc.tenant_id=$1 AND rc.receipt_date BETWEEN $2 AND $3 AND rc.status='posted'`)
	appendRows(`SELECT b.bill_date::text, 'Purchase', b.bill_number, s.name,
		'Purchases', b.subtotal::text, '0', 'Supplier bill ' || b.bill_number
		FROM supplier_bills b JOIN suppliers s ON s.tenant_id=b.tenant_id AND s.id=b.supplier_id
		WHERE b.tenant_id=$1 AND b.bill_date BETWEEN $2 AND $3
		  AND b.status IN ('approved','partially_paid','paid')`)
	appendRows(`SELECT b.bill_date::text, 'Purchase', b.bill_number, s.name,
		'GST Input', b.tax_total::text, '0', 'Supplier bill ' || b.bill_number || ' GST'
		FROM supplier_bills b JOIN suppliers s ON s.tenant_id=b.tenant_id AND s.id=b.supplier_id
		WHERE b.tenant_id=$1 AND b.bill_date BETWEEN $2 AND $3
		  AND b.status IN ('approved','partially_paid','paid') AND b.tax_total > 0`)
	appendRows(`SELECT b.bill_date::text, 'Purchase', b.bill_number, s.name,
		'Accounts Payable', '0', b.grand_total::text, 'Supplier bill ' || b.bill_number
		FROM supplier_bills b JOIN suppliers s ON s.tenant_id=b.tenant_id AND s.id=b.supplier_id
		WHERE b.tenant_id=$1 AND b.bill_date BETWEEN $2 AND $3
		  AND b.status IN ('approved','partially_paid','paid')`)
	appendRows(`SELECT expense_date::text, 'Payment', expense_number, COALESCE(vendor,''),
		'Expense - ' || category, amount + tax_amount, '0', LEFT(description, 200)
		FROM expenses WHERE tenant_id=$1 AND expense_date BETWEEN $2 AND $3
		  AND status IN ('approved','posted')`)
	appendRows(`SELECT expense_date::text, 'Payment', expense_number, COALESCE(vendor,''),
		'Bank', '0', amount + tax_amount, LEFT(description, 200)
		FROM expenses WHERE tenant_id=$1 AND expense_date BETWEEN $2 AND $3
		  AND status IN ('approved','posted')`)
	sort.SliceStable(rowsOut, func(i, j int) bool {
		if rowsOut[i].Date == rowsOut[j].Date {
			return rowsOut[i].Number < rowsOut[j].Number
		}
		return rowsOut[i].Date < rowsOut[j].Date
	})
	return rowsOut
}

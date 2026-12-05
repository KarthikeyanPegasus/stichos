package httpapi

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

// gstr1Line is one rate-wise line on a GSTR-1 B2B or B2C(S) row.
type gstr1Line struct {
	GSTIN         string `json:"gstin,omitempty"`
	ReceiverName  string `json:"receiver_name,omitempty"`
	InvoiceNumber string `json:"invoice_number"`
	InvoiceDate   string `json:"invoice_date"`
	InvoiceValue  string `json:"invoice_value"`
	PlaceOfSupply string `json:"place_of_supply"`
	SupplyType    string `json:"supply_type"`
	ReverseCharge string `json:"reverse_charge"`
	Rate          string `json:"rate"`
	TaxableValue  string `json:"taxable_value"`
	CGST          string `json:"cgst"`
	SGST          string `json:"sgst"`
	IGST          string `json:"igst"`
	Cess          string `json:"cess"`
	HSN           string `json:"hsn,omitempty"`
	Quantity      string `json:"quantity,omitempty"`
	Unit          string `json:"unit,omitempty"`
}

type gstr1HSNRow struct {
	HSN          string `json:"hsn"`
	Description  string `json:"description,omitempty"`
	UQC          string `json:"uqc"`
	Quantity     string `json:"quantity"`
	TaxableValue string `json:"taxable_value"`
	CGST         string `json:"cgst"`
	SGST         string `json:"sgst"`
	IGST         string `json:"igst"`
	Cess         string `json:"cess"`
}

type gstr1Report struct {
	GSTIN      string        `json:"gstin"`
	LegalName  string        `json:"legal_name,omitempty"`
	PeriodFrom string        `json:"period_from"`
	PeriodTo   string        `json:"period_to"`
	Generated  time.Time     `json:"generated_at"`
	B2B        []gstr1Line   `json:"b2b"`
	B2CS       []gstr1Line   `json:"b2cs"`
	HSN        []gstr1HSNRow `json:"hsn"`
	Totals     gstr1Totals   `json:"totals"`
	Notes      []string      `json:"notes"`
}

type gstr1Totals struct {
	Invoices     int    `json:"invoices"`
	TaxableValue string `json:"taxable_value"`
	CGST         string `json:"cgst"`
	SGST         string `json:"sgst"`
	IGST         string `json:"igst"`
	Cess         string `json:"cess"`
	InvoiceValue string `json:"invoice_value"`
}

func (a *API) supplierGSTProfile(r *http.Request, tenantID string) (gstin, legalName, stateCode string) {
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(gstin,''), COALESCE(legal_name, business_name)
		FROM tenant_business_profiles WHERE tenant_id=$1`, tenantID).Scan(&gstin, &legalName)
	stateCode = strings.ToUpper(strings.TrimSpace(a.tenantPreferenceString(r, tenantID, "gst.state_code")))
	if len(stateCode) > 2 {
		stateCode = stateCode[:2]
	}
	return gstin, legalName, stateCode
}

func (a *API) buildGSTR1(r *http.Request, tenantID, from, to string) (gstr1Report, error) {
	gstin, legalName, _ := a.supplierGSTProfile(r, tenantID)
	report := gstr1Report{
		GSTIN: gstin, LegalName: legalName, PeriodFrom: from, PeriodTo: to,
		Generated: time.Now().UTC(), B2B: []gstr1Line{}, B2CS: []gstr1Line{},
		HSN: []gstr1HSNRow{}, Notes: []string{},
	}
	if gstin == "" {
		report.Notes = append(report.Notes, "Supplier GSTIN is not set in the business profile; file the export against the GSTIN shown on your registration certificate.")
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT i.invoice_number, i.invoice_date::text, i.grand_total::text,
		       COALESCE(i.customer_gstin,''), i.customer_name,
		       COALESCE(i.place_of_supply,''), i.supply_type,
		       l.tax_rate::text, l.taxable_amount::text,
		       l.tax_amount::text, COALESCE(l.hsn_code,''), l.quantity::text, l.unit,
		       i.cgst_total::text, i.sgst_total::text, i.igst_total::text, i.cess_total::text
		FROM sales_invoices i
		JOIN sales_invoice_lines l ON l.tenant_id=i.tenant_id AND l.invoice_id=i.id
		WHERE i.tenant_id=$1 AND i.invoice_date BETWEEN $2 AND $3
		  AND i.status NOT IN ('draft','void')
		ORDER BY i.invoice_date, i.invoice_number, l.sort_order`, tenantID, from, to)
	if err != nil {
		return report, err
	}
	defer rows.Close()

	type b2cKey struct {
		Rate, POS string
	}
	b2c := map[b2cKey]*gstr1Line{}
	hsn := map[string]*gstr1HSNRow{}
	invoiceSeen := map[string]bool{}
	var totalTaxable, totalCGST, totalSGST, totalIGST, totalCess, totalValue decimal.Decimal
	for rows.Next() {
		var (
			line                              gstr1Line
			taxAmount, cgst, sgst, igst, cess string
		)
		if err := rows.Scan(&line.InvoiceNumber, &line.InvoiceDate, &line.InvoiceValue,
			&line.GSTIN, &line.ReceiverName, &line.PlaceOfSupply, &line.SupplyType,
			&line.Rate, &line.TaxableValue, &taxAmount, &line.HSN, &line.Quantity, &line.Unit,
			&cgst, &sgst, &igst, &cess); err != nil {
			return report, err
		}
		invoiceSeen[line.InvoiceNumber] = true
		line.ReverseCharge = "N"
		// Invoice-level split is authoritative; fall back to the line tax when
		// older rows predate the split columns.
		if cgst == "0.0000" && sgst == "0.0000" && igst == "0.0000" && taxAmount != "0.0000" {
			if line.SupplyType == "inter" {
				igst = taxAmount
			} else {
				d, _ := decimal.NewFromString(taxAmount)
				half := d.Div(decimal.NewFromInt(2))
				cgst, sgst = half.StringFixed(4), d.Sub(half).StringFixed(4)
			}
		}
		line.CGST, line.SGST, line.IGST, line.Cess = cgst, sgst, igst, cess

		addDec := func(dst *decimal.Decimal, raw string) {
			v, _ := decimal.NewFromString(raw)
			*dst = dst.Add(v)
		}
		addDec(&totalTaxable, line.TaxableValue)
		addDec(&totalCGST, cgst)
		addDec(&totalSGST, sgst)
		addDec(&totalIGST, igst)
		addDec(&totalCess, cess)
		addDec(&totalValue, line.InvoiceValue)

		if line.GSTIN != "" {
			report.B2B = append(report.B2B, line)
		} else {
			key := b2cKey{Rate: line.Rate, POS: line.PlaceOfSupply}
			agg, ok := b2c[key]
			if !ok {
				copyLine := line
				copyLine.InvoiceNumber, copyLine.InvoiceDate, copyLine.InvoiceValue = "", "", "0"
				copyLine.GSTIN, copyLine.ReceiverName = "", ""
				b2c[key] = &copyLine
				agg = &copyLine
			}
			agg.TaxableValue = mustAdd(agg.TaxableValue, line.TaxableValue)
			agg.CGST = mustAdd(agg.CGST, cgst)
			agg.SGST = mustAdd(agg.SGST, sgst)
			agg.IGST = mustAdd(agg.IGST, igst)
			agg.Cess = mustAdd(agg.Cess, cess)
		}

		hsnKey := line.HSN + "|" + line.Rate + "|" + line.Unit
		h, ok := hsn[hsnKey]
		if !ok {
			h = &gstr1HSNRow{HSN: line.HSN, UQC: line.Unit, Quantity: "0",
				TaxableValue: "0", CGST: "0", SGST: "0", IGST: "0", Cess: "0"}
			hsn[hsnKey] = h
		}
		h.Quantity = mustAdd(h.Quantity, line.Quantity)
		h.TaxableValue = mustAdd(h.TaxableValue, line.TaxableValue)
		h.CGST = mustAdd(h.CGST, cgst)
		h.SGST = mustAdd(h.SGST, sgst)
		h.IGST = mustAdd(h.IGST, igst)
		h.Cess = mustAdd(h.Cess, cess)
	}
	if err := rows.Err(); err != nil {
		return report, err
	}
	for _, line := range b2c {
		report.B2CS = append(report.B2CS, *line)
	}
	for _, row := range hsn {
		report.HSN = append(report.HSN, *row)
	}
	report.Totals = gstr1Totals{
		Invoices: len(invoiceSeen), TaxableValue: totalTaxable.StringFixed(2),
		CGST: totalCGST.StringFixed(2), SGST: totalSGST.StringFixed(2),
		IGST: totalIGST.StringFixed(2), Cess: totalCess.StringFixed(2),
		InvoiceValue: totalValue.StringFixed(2),
	}
	return report, nil
}

func mustAdd(current, delta string) string {
	a, _ := decimal.NewFromString(current)
	b, _ := decimal.NewFromString(delta)
	return a.Add(b).StringFixed(4)
}

// handleGSTR1Export returns a GSTR-1 working file as JSON or CSV.
func (a *API) handleGSTR1Export(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	report, err := a.buildGSTR1(r, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="gstr1-`+rg.From+`-`+rg.To+`.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"section", "gstin", "receiver_name", "invoice_number", "invoice_date",
			"invoice_value", "place_of_supply", "supply_type", "rate", "taxable_value",
			"cgst", "sgst", "igst", "cess", "hsn", "quantity", "unit"})
		for _, section := range []struct {
			name string
			rows []gstr1Line
		}{{"b2b", report.B2B}, {"b2cs", report.B2CS}} {
			for _, line := range section.rows {
				_ = cw.Write([]string{section.name, line.GSTIN, line.ReceiverName, line.InvoiceNumber,
					line.InvoiceDate, line.InvoiceValue, line.PlaceOfSupply, line.SupplyType,
					line.Rate, line.TaxableValue, line.CGST, line.SGST, line.IGST, line.Cess,
					line.HSN, line.Quantity, line.Unit})
			}
		}
		cw.Flush()
		_ = audit.Record(r.Context(), a.pool, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "reports.exported", EntityType: "report",
			After:         map[string]any{"report": "gstr1", "format": "csv", "from": rg.From, "to": rg.To},
			CorrelationID: correlationID(r.Context()),
		})
		return
	}
	writeData(w, http.StatusOK, report, nil)
}

func (a *API) handleListTaxPeriods(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, period_start::text, period_end::text, status, totals, closed_at
		FROM tax_periods WHERE tenant_id=$1 ORDER BY period_start DESC LIMIT 36`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, start, end, status string
		var totals []byte
		var closedAt *time.Time
		if err := rows.Scan(&id, &start, &end, &status, &totals, &closedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		var parsed any
		_ = json.Unmarshal(totals, &parsed)
		out = append(out, map[string]any{"id": id, "period_start": start, "period_end": end,
			"status": status, "totals": parsed, "closed_at": closedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

// handleCloseTaxPeriod snapshots GSTR-1 totals and locks the period.
func (a *API) handleCloseTaxPeriod(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		PeriodStart string `json:"period_start"`
		PeriodEnd   string `json:"period_end"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	start, err := parseDate(req.PeriodStart, "period_start")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	end, err := parseDate(req.PeriodEnd, "period_end")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if end.Before(start) {
		a.fail(w, r, invalid("period_end", "DATE_ORDER", "Period end must not precede period start."))
		return
	}
	tenantID := p.ActiveTenant.ID
	report, err := a.buildGSTR1(r, tenantID, start.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	raw, _ := json.Marshal(report.Totals)
	var id string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO tax_periods (tenant_id, period_start, period_end, status, totals, closed_by, closed_at)
			VALUES ($1,$2,$3,'closed',$4,$5,now())
			ON CONFLICT (tenant_id, period_start, period_end)
			DO UPDATE SET status='closed', totals=EXCLUDED.totals,
			              closed_by=EXCLUDED.closed_by, closed_at=now()
			RETURNING id`, tenantID, start, end, raw, p.User.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "tax_period.closed", EntityType: "tax_period", EntityID: &id,
			After: map[string]any{"period_start": start.Format("2006-01-02"),
				"period_end": end.Format("2006-01-02"), "totals": report.Totals},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"id": id, "period_start": start.Format("2006-01-02"), "period_end": end.Format("2006-01-02"),
		"status": "closed", "totals": report.Totals,
	}, nil)
}

type gstComplianceStatus struct {
	SupplierGSTIN    string `json:"supplier_gstin"`
	SupplierState    string `json:"supplier_state"`
	EInvoiceReady    bool   `json:"e_invoice_ready"`
	EWayBillReady    bool   `json:"e_way_bill_ready"`
	EInvoiceProvider string `json:"e_invoice_provider,omitempty"`
	EWayBillProvider string `json:"e_way_bill_provider,omitempty"`
	Note             string `json:"note,omitempty"`
}

func (a *API) gstStatus(r *http.Request, tenantID string) gstComplianceStatus {
	gstin, _, state := a.supplierGSTProfile(r, tenantID)
	eiProvider := strings.TrimSpace(a.tenantPreferenceString(r, tenantID, "gst.einvoice_provider"))
	ewbProvider := strings.TrimSpace(a.tenantPreferenceString(r, tenantID, "gst.eway_provider"))
	eiClient := a.tenantPreferenceString(r, tenantID, "gst.einvoice_client_id")
	eiSecret := a.tenantPreferenceString(r, tenantID, "gst.einvoice_client_secret")
	ewbKey := a.tenantPreferenceString(r, tenantID, "gst.eway_api_key")
	status := gstComplianceStatus{
		SupplierGSTIN: gstin, SupplierState: state,
		EInvoiceProvider: eiProvider, EWayBillProvider: ewbProvider,
		EInvoiceReady: eiProvider != "" && eiProvider != "none" && eiClient != "" && eiSecret != "",
		EWayBillReady: ewbProvider != "" && ewbProvider != "none" && ewbKey != "",
	}
	if !status.EInvoiceReady || !status.EWayBillReady {
		status.Note = "E-invoice and e-way bill submission require a configured GSP provider plus credentials in Settings → Integrations. GSTR-1 export and period closing work without them."
	}
	return status
}

func (a *API) handleGSTComplianceStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	writeData(w, http.StatusOK, a.gstStatus(r, p.ActiveTenant.ID), nil)
}

func (a *API) gstDocumentPayload(r *http.Request, tenantID string, inv invoice) (map[string]any, error) {
	gstin, legalName, state := a.supplierGSTProfile(r, tenantID)
	items := []map[string]any{}
	for _, l := range inv.Lines {
		qty, _ := decimal.NewFromString(l.Quantity)
		rate, _ := decimal.NewFromString(l.UnitRate)
		taxRate, _ := decimal.NewFromString(l.TaxRate)
		items = append(items, map[string]any{
			"description": l.Description, "hsn_code": l.HSNCode, "quantity": l.Quantity,
			"unit": l.Unit, "unit_rate": l.UnitRate, "tax_rate": l.TaxRate,
			"taxable_value": l.TaxableAmount, "tax_amount": l.TaxAmount, "line_total": l.LineTotal,
			"_quantity": qty.String(), "_rate": rate.String(), "_tax_rate": taxRate.String(),
		})
	}
	return map[string]any{
		"seller": map[string]any{"gstin": gstin, "legal_name": legalName, "state_code": state},
		"buyer":  map[string]any{"name": inv.CustomerName, "gstin": inv.CustomerGSTIN},
		"document": map[string]any{
			"number": inv.InvoiceNumber, "date": inv.InvoiceDate, "type": "INV",
			"place_of_supply": inv.PlaceOfSupply, "supply_type": inv.SupplyType,
			"subtotal": inv.Subtotal, "tax_total": inv.TaxTotal, "round_off": inv.RoundOff,
			"grand_total": inv.GrandTotal,
			"cgst":        inv.CGSTTotal, "sgst": inv.SGSTTotal, "igst": inv.IGSTTotal, "cess": inv.CessTotal,
		},
		"items": items,
	}, nil
}

func (a *API) handleGSTDocumentPreview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	docType := r.PathValue("docType")
	if docType != "e-invoice" && docType != "e-way-bill" {
		a.fail(w, r, errNotFound)
		return
	}
	inv, err := a.loadInvoice(r.Context(), p.ActiveTenant.ID, r.PathValue("id"))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	payload, err := a.gstDocumentPayload(r, p.ActiveTenant.ID, inv)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := a.gstStatus(r, p.ActiveTenant.ID)
	configured := status.EInvoiceReady
	if docType == "e-way-bill" {
		configured = status.EWayBillReady
	}
	writeData(w, http.StatusOK, map[string]any{
		"document_type": docType, "configured": configured, "payload": payload,
		"note": status.Note,
	}, nil)
}

// handleSubmitGSTDocument queues an e-invoice or e-way bill request. It fails
// with a clear error unless a provider integration is configured.
func (a *API) handleSubmitGSTDocument(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.post") {
		return
	}
	docType := r.PathValue("docType")
	if docType != "e-invoice" && docType != "e-way-bill" {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	inv, err := a.loadInvoice(r.Context(), tenantID, r.PathValue("id"))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if inv.Status == "draft" || inv.Status == "void" {
		a.fail(w, r, invalid("status", "INVALID_STATE", "Only issued invoices can be reported to GST."))
		return
	}
	status := a.gstStatus(r, tenantID)
	ready, provider, kind := status.EInvoiceReady, status.EInvoiceProvider, "e_invoice"
	if docType == "e-way-bill" {
		ready, provider, kind = status.EWayBillReady, status.EWayBillProvider, "e_way_bill"
	}
	if !ready {
		writeError(w, r, http.StatusUnprocessableEntity, "GST_PROVIDER_NOT_CONFIGURED",
			"Configure a GSP provider and credentials in Settings → Integrations before submitting "+docType+".")
		return
	}
	payload, err := a.gstDocumentPayload(r, tenantID, inv)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var extra struct {
		TransportMode string `json:"transport_mode"`
		VehicleNumber string `json:"vehicle_number"`
		DistanceKM    int    `json:"distance_km"`
	}
	if r.ContentLength > 0 {
		if err := decodeOptionalJSON(w, r, &extra); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	payload["transport"] = map[string]any{"mode": extra.TransportMode,
		"vehicle_number": extra.VehicleNumber, "distance_km": extra.DistanceKM}
	raw, _ := json.Marshal(payload)
	reference := uuid.NewString()
	var submissionID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO gst_document_submissions
				(tenant_id, invoice_id, document_type, status, provider, reference, payload,
				 transport_mode, vehicle_number, distance_km, next_attempt_at, created_by)
			VALUES ($1,$2,$3,'queued',$4,$5,$6,NULLIF($7,''),NULLIF($8,''),NULLIF($9,0),now(),$10)
			RETURNING id`,
			tenantID, inv.ID, kind, provider, reference, raw,
			extra.TransportMode, extra.VehicleNumber, extra.DistanceKM, p.User.ID).Scan(&submissionID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'gst.document.requested','gst_document_submission',$2,$3)`,
			tenantID, submissionID, map[string]any{
				"submission_id": submissionID, "invoice_id": inv.ID, "document_type": kind,
			}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "gst.document.submitted", EntityType: "gst_document_submission",
			EntityID: &submissionID, After: map[string]any{"document_type": kind, "provider": provider},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusAccepted, map[string]any{
		"id": submissionID, "status": "queued", "document_type": kind, "provider": provider,
		"reference": reference,
	}, nil)
}

func (a *API) handleListGSTSubmissions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, document_type, status, provider, COALESCE(reference,''), COALESCE(irn,''),
		       COALESCE(ewb_number,''), COALESCE(error_message,''),
		       COALESCE(ack_no,''), COALESCE(signed_qr,''), ewb_valid_until,
		       COALESCE(transport_mode,''), COALESCE(vehicle_number,''), COALESCE(distance_km,0),
		       attempts, next_attempt_at, created_at, updated_at
		FROM gst_document_submissions
		WHERE tenant_id=$1 AND invoice_id=$2 ORDER BY created_at DESC`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var sid, docType, status, provider, reference, irn, ewb, errMsg, ackNo, signedQR string
		var transportMode, vehicleNumber string
		var distanceKM, attempts int
		var ewbValidUntil, nextAttemptAt *time.Time
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&sid, &docType, &status, &provider, &reference, &irn, &ewb, &errMsg,
			&ackNo, &signedQR, &ewbValidUntil, &transportMode, &vehicleNumber, &distanceKM,
			&attempts, &nextAttemptAt, &createdAt, &updatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": sid, "document_type": docType, "status": status,
			"provider": provider, "reference": reference, "irn": irn, "ewb_number": ewb,
			"error_message": errMsg, "ack_no": ackNo, "signed_qr": signedQR,
			"ewb_valid_until": ewbValidUntil, "transport_mode": transportMode,
			"vehicle_number": vehicleNumber, "distance_km": distanceKM, "attempts": attempts,
			"next_attempt_at": nextAttemptAt, "created_at": createdAt, "updated_at": updatedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

type gstr3bSection struct {
	TaxableValue string `json:"taxable_value"`
	CGST         string `json:"cgst"`
	SGST         string `json:"sgst"`
	IGST         string `json:"igst"`
	Cess         string `json:"cess"`
}

type gstr3bReport struct {
	GSTIN      string        `json:"gstin"`
	LegalName  string        `json:"legal_name,omitempty"`
	PeriodFrom string        `json:"period_from"`
	PeriodTo   string        `json:"period_to"`
	Generated  time.Time     `json:"generated_at"`
	Outward    gstr3bSection `json:"outward_taxable_supplies"`
	Exempt     gstr3bSection `json:"exempt_nil_rated"`
	ITC        gstr3bSection `json:"input_tax_credit"`
	NetPayable gstr3bSection `json:"net_tax_payable"`
	Notes      []string      `json:"notes"`
}

func (a *API) buildGSTR3B(r *http.Request, tenantID, from, to string) (gstr3bReport, error) {
	gstin, legalName, supplierState := a.supplierGSTProfile(r, tenantID)
	report := gstr3bReport{
		GSTIN: gstin, LegalName: legalName, PeriodFrom: from, PeriodTo: to,
		Generated: time.Now().UTC(), Notes: []string{},
	}
	var outward, exempt gstr3bSection
	err := a.pool.QueryRow(r.Context(), `
		SELECT COALESCE(sum(subtotal),0)::text,
		       COALESCE(sum(cgst_total),0)::text, COALESCE(sum(sgst_total),0)::text,
		       COALESCE(sum(igst_total),0)::text, COALESCE(sum(cess_total),0)::text,
		       COALESCE(sum(subtotal) FILTER (WHERE tax_total = 0),0)::text
		FROM sales_invoices
		WHERE tenant_id=$1 AND invoice_date BETWEEN $2 AND $3 AND status NOT IN ('draft','void')`,
		tenantID, from, to).Scan(&outward.TaxableValue, &outward.CGST, &outward.SGST,
		&outward.IGST, &outward.Cess, &exempt.TaxableValue)
	if err != nil {
		return report, err
	}
	report.Outward = outward
	report.Exempt = exempt

	var itc gstr3bSection
	itcTaxable := decimal.Zero
	cgst, sgst, igst := decimal.Zero, decimal.Zero, decimal.Zero
	rows, err := a.pool.Query(r.Context(), `
		SELECT COALESCE(s.gstin,''), b.subtotal::text, b.tax_total::text
		FROM supplier_bills b
		JOIN suppliers s ON s.tenant_id=b.tenant_id AND s.id=b.supplier_id
		WHERE b.tenant_id=$1 AND b.bill_date BETWEEN $2 AND $3
		  AND b.status IN ('approved','partially_paid','paid')`, tenantID, from, to)
	if err != nil {
		return report, err
	}
	defer rows.Close()
	for rows.Next() {
		var supplierGSTIN, subtotalRaw, taxRaw string
		if err := rows.Scan(&supplierGSTIN, &subtotalRaw, &taxRaw); err != nil {
			return report, err
		}
		subtotal, _ := decimal.NewFromString(subtotalRaw)
		tax, _ := decimal.NewFromString(taxRaw)
		itcTaxable = itcTaxable.Add(subtotal)
		state := ""
		if len(supplierGSTIN) >= 2 {
			state = supplierGSTIN[:2]
		}
		if supplierState != "" && state != "" && state != supplierState {
			igst = igst.Add(tax)
		} else {
			half := tax.Div(decimal.NewFromInt(2))
			cgst = cgst.Add(half)
			sgst = sgst.Add(tax.Sub(half))
		}
	}
	if err := rows.Err(); err != nil {
		return report, err
	}
	itc.TaxableValue = itcTaxable.StringFixed(2)
	itc.CGST = cgst.StringFixed(2)
	itc.SGST = sgst.StringFixed(2)
	itc.IGST = igst.StringFixed(2)
	itc.Cess = "0.00"
	report.ITC = itc

	outCGST, _ := decimal.NewFromString(outward.CGST)
	outSGST, _ := decimal.NewFromString(outward.SGST)
	outIGST, _ := decimal.NewFromString(outward.IGST)
	net := func(output, credit decimal.Decimal) string {
		value := output.Sub(credit)
		if value.IsNegative() {
			value = decimal.Zero
		}
		return value.StringFixed(2)
	}
	report.NetPayable = gstr3bSection{
		TaxableValue: "0.00",
		CGST:         net(outCGST, cgst), SGST: net(outSGST, sgst),
		IGST: net(outIGST, igst), Cess: "0.00",
	}
	report.Notes = append(report.Notes,
		"ITC is derived from approved supplier bills and split using the supplier GSTIN state prefix.",
		"Credit notes and reverse-charge purchases are not yet netted in this working file; reconcile before filing.")
	if gstin == "" {
		report.Notes = append(report.Notes, "Supplier GSTIN is not set in the business profile.")
	}
	return report, nil
}

func (a *API) handleGSTR3BExport(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	report, err := a.buildGSTR3B(r, p.ActiveTenant.ID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="gstr3b-`+rg.From+`-`+rg.To+`.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"section", "taxable_value", "cgst", "sgst", "igst", "cess"})
		for _, section := range []struct {
			name string
			row  gstr3bSection
		}{
			{"3.1_outward_taxable_supplies", report.Outward},
			{"3.1_exempt_nil_rated", report.Exempt},
			{"4_input_tax_credit", report.ITC},
			{"net_tax_payable", report.NetPayable},
		} {
			_ = cw.Write([]string{section.name, section.row.TaxableValue, section.row.CGST,
				section.row.SGST, section.row.IGST, section.row.Cess})
		}
		cw.Flush()
		_ = audit.Record(r.Context(), a.pool, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "reports.exported", EntityType: "report",
			After:         map[string]any{"report": "gstr3b", "format": "csv", "from": rg.From, "to": rg.To},
			CorrelationID: correlationID(r.Context()),
		})
		return
	}
	writeData(w, http.StatusOK, report, nil)
}

package httpapi

import (
	"fmt"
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

type deliveryEvent struct {
	ID         string    `json:"id"`
	Status     string    `json:"status"`
	Location   *string   `json:"location,omitempty"`
	Note       *string   `json:"note,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

func (a *API) loadDeliveryEvents(r *http.Request, tenantID, deliveryID string) ([]deliveryEvent, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, status, location, note, occurred_at FROM delivery_events
		WHERE tenant_id=$1 AND delivery_id=$2 ORDER BY occurred_at`, tenantID, deliveryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []deliveryEvent{}
	for rows.Next() {
		var event deliveryEvent
		if err := rows.Scan(&event.ID, &event.Status, &event.Location, &event.Note, &event.OccurredAt); err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}

func (a *API) handleListDeliveryTracking(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	delivery, err := a.loadDelivery(r.Context(), p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	events, err := a.loadDeliveryEvents(r, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"delivery": delivery, "events": events}, nil)
}

func (a *API) handleAddDeliveryEvent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status     string `json:"status"`
		Location   string `json:"location"`
		Note       string `json:"note"`
		OccurredAt string `json:"occurred_at"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	switch req.Status {
	case "in_transit", "out_for_delivery", "delivered", "exception", "note":
	default:
		a.fail(w, r, invalid("status", "INVALID", "Tracking status must be in_transit, out_for_delivery, delivered, exception or note."))
		return
	}
	occurred := time.Now()
	if strings.TrimSpace(req.OccurredAt) != "" {
		parsed, err := parseDate(req.OccurredAt, "occurred_at")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		occurred = parsed
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM deliveries WHERE tenant_id=$1 AND id=$2)`,
		tenantID, id).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	var eventID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO delivery_events (tenant_id, delivery_id, status, location, note, occurred_at, created_by)
			VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,$7) RETURNING id`,
			tenantID, id, req.Status, req.Location, req.Note, occurred, p.User.ID).Scan(&eventID); err != nil {
			return err
		}
		if req.Status == "in_transit" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE deliveries SET status=CASE WHEN status='planned' THEN 'dispatched' ELSE status END,
				       dispatched_at=COALESCE(dispatched_at, now())
				WHERE tenant_id=$1 AND id=$2`, tenantID, id); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "delivery.tracking_updated", EntityType: "delivery", EntityID: &id,
			After:         map[string]any{"event_id": eventID, "status": req.Status},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	events, err := a.loadDeliveryEvents(r, tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, events, nil)
}

func (a *API) handleRecordPOD(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "dispatch.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		ReceivedByName string `json:"received_by_name"`
		ReceivedAt     string `json:"received_at"`
		Notes          string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.ReceivedByName = strings.TrimSpace(req.ReceivedByName)
	if req.ReceivedByName == "" || len(req.ReceivedByName) > 160 {
		a.fail(w, r, invalid("received_by_name", "REQUIRED", "Name of the person who received the goods is required."))
		return
	}
	receivedAt := time.Now()
	if strings.TrimSpace(req.ReceivedAt) != "" {
		parsed, err := parseDate(req.ReceivedAt, "received_at")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		receivedAt = parsed
	}
	tenantID := p.ActiveTenant.ID
	var orderID, customerID, orderNumber string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(r.Context(), `
			SELECT d.status, d.order_id, o.customer_id, o.order_number
			FROM deliveries d JOIN sales_orders o ON o.tenant_id=d.tenant_id AND o.id=d.order_id
			WHERE d.tenant_id=$1 AND d.id=$2 FOR UPDATE`, tenantID, id).
			Scan(&status, &orderID, &customerID, &orderNumber); err != nil {
			return err
		}
		if status == "cancelled" {
			return invalid("status", "INVALID_TRANSITION", "A cancelled delivery cannot receive proof of delivery.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE deliveries
			SET status='delivered', delivered_at=COALESCE(delivered_at, now()),
			    dispatched_at=COALESCE(dispatched_at, now()),
			    pod_received_at=$3, pod_received_by_name=$4, pod_notes=NULLIF($5,'')
			WHERE tenant_id=$1 AND id=$2`, tenantID, id, receivedAt, req.ReceivedByName, req.Notes); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO delivery_events (tenant_id, delivery_id, status, note, occurred_at, created_by)
			VALUES ($1,$2,'delivered',$3,$4,$5)`, tenantID, id,
			"Proof of delivery received from "+req.ReceivedByName, receivedAt, p.User.ID); err != nil {
			return err
		}
		var ordered, delivered decimal.Decimal
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(quantity),0) FROM sales_order_lines
			WHERE tenant_id=$1 AND order_id=$2`, tenantID, orderID).Scan(&ordered); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(sum(dl.quantity),0)
			FROM delivery_lines dl JOIN deliveries d ON d.tenant_id=dl.tenant_id AND d.id=dl.delivery_id
			WHERE dl.tenant_id=$1 AND d.order_id=$2 AND d.status='delivered'`,
			tenantID, orderID).Scan(&delivered); err != nil {
			return err
		}
		orderStatus := "partially_delivered"
		if delivered.GreaterThanOrEqual(ordered) {
			orderStatus = "delivered"
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE sales_orders SET status=$3, version=version+1 WHERE tenant_id=$1 AND id=$2`,
			tenantID, orderID, orderStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO buyer_notifications (tenant_id, customer_id, order_id, event_key, title, body)
			VALUES ($1,$2,$3,'order.delivered',$4,$5)`,
			tenantID, customerID, orderID, "Order "+orderNumber+" delivered",
			"Delivery "+id[:8]+" was received by "+req.ReceivedByName+"."); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'delivery.confirmed','delivery',$2,$3)`,
			tenantID, id, map[string]any{"delivery_id": id, "order_id": orderID,
				"order_status": orderStatus, "pod_received_by": req.ReceivedByName}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "delivery.pod_recorded", EntityType: "delivery", EntityID: &id,
			After:         map[string]any{"received_by": req.ReceivedByName, "order_status": orderStatus},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	delivery, err := a.loadDelivery(r.Context(), tenantID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, delivery, nil)
}

func (a *API) handlePackingListPDF(w http.ResponseWriter, r *http.Request, p identity.Principal) {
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
	var packageCount int
	var grossWeight *string
	_ = a.pool.QueryRow(r.Context(), `
		SELECT package_count, gross_weight::text FROM deliveries WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&packageCount, &grossWeight)

	b := a.pdfBusiness(r, p.ActiveTenant.ID)
	pdf := newDocumentPDF()
	pdfHeader(pdf, b, "PACKING LIST", d.DeliveryNumber)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 5, "Customer: "+d.CustomerName, "", 0, "L", false, 0, "")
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
	if packageCount > 0 || (grossWeight != nil && *grossWeight != "") {
		pdf.CellFormat(0, 5, fmt.Sprintf("Packages: %d   Gross weight: %s kg", packageCount,
			strings.TrimRight(strings.TrimRight(stringValue(grossWeight), "0"), ".")), "", 1, "L", false, 0, "")
	}
	pdf.Ln(4)
	widths := []float64{8, 122, 30, 30}
	pdfTableHeader(pdf, []string{"#", "Item", "Quantity", "Unit"}, widths)
	for i, line := range d.Lines {
		values := []string{fmt.Sprintf("%d", i+1), deliveryLineDisplay(line), line.Quantity, ""}
		for j, value := range values {
			align := "L"
			if j == 2 {
				align = "R"
			}
			pdf.CellFormat(widths[j], 6, value, "B", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.Ln(16)
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(90, 6, "Packed by: ______________________", "", 0, "L", false, 0, "")
	pdf.CellFormat(90, 6, "Received by: ______________________", "", 1, "R", false, 0, "")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-packing-list.pdf"`, d.DeliveryNumber))
	if err := pdf.Output(w); err != nil {
		a.fail(w, r, err)
	}
}

func (a *API) handlePortalShipments(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID, _, _, _, _, ok := a.portalOrderContext(r, ids, orderID)
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, delivery_number, delivery_date::text, status, carrier, tracking_number,
		       transporter_name, transporter_gstin, vehicle_number, transport_mode,
		       transport_distance_km, eway_bill_number, eway_bill_date::text, eway_status,
		       dispatched_at, delivered_at, pod_received_by_name
		FROM deliveries WHERE tenant_id=$1 AND order_id=$2 AND status <> 'cancelled'
		ORDER BY delivery_date`, tenantID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	type shipment struct {
		ID                  string           `json:"id"`
		DeliveryNumber      string           `json:"delivery_number"`
		DeliveryDate        string           `json:"delivery_date"`
		Status              string           `json:"status"`
		Carrier             *string          `json:"carrier,omitempty"`
		TrackingNumber      *string          `json:"tracking_number,omitempty"`
		TransporterName     *string          `json:"transporter_name,omitempty"`
		TransporterGSTIN    *string          `json:"transporter_gstin,omitempty"`
		VehicleNumber       *string          `json:"vehicle_number,omitempty"`
		TransportMode       string           `json:"transport_mode"`
		TransportDistance   *int             `json:"transport_distance_km,omitempty"`
		EWayBillNumber      *string          `json:"eway_bill_number,omitempty"`
		EWayBillDate        *string          `json:"eway_bill_date,omitempty"`
		EWayStatus          string           `json:"eway_status"`
		DispatchedAt        *time.Time       `json:"dispatched_at,omitempty"`
		DeliveredAt         *time.Time       `json:"delivered_at,omitempty"`
		PodReceivedBy       *string          `json:"pod_received_by_name,omitempty"`
		Events              []deliveryEvent  `json:"events"`
		ComplianceDocuments []map[string]any `json:"compliance_documents,omitempty"`
	}
	out := []shipment{}
	for rows.Next() {
		var item shipment
		item.Events = []deliveryEvent{}
		if err := rows.Scan(&item.ID, &item.DeliveryNumber, &item.DeliveryDate, &item.Status,
			&item.Carrier, &item.TrackingNumber, &item.TransporterName, &item.TransporterGSTIN,
			&item.VehicleNumber, &item.TransportMode, &item.TransportDistance, &item.EWayBillNumber,
			&item.EWayBillDate, &item.EWayStatus, &item.DispatchedAt, &item.DeliveredAt,
			&item.PodReceivedBy); err != nil {
			a.fail(w, r, err)
			return
		}
		item.Events, _ = a.loadDeliveryEvents(r, tenantID, item.ID)
		docs, _ := a.loadDeliveryComplianceDocs(r, tenantID, item.ID, true)
		for _, doc := range docs {
			entry := map[string]any{"id": doc.ID, "doc_type": doc.DocType,
				"document_number": doc.DocumentNumber, "title": doc.Title, "issuer": doc.Issuer,
				"issued_date": doc.IssuedDate, "expiry_date": doc.ExpiryDate,
				"result": doc.Result, "status": doc.Status}
			if doc.AttachmentID != nil {
				entry["download_url"] = "/api/v1/public/portal/orders/" + orderID + "/shipments/" + item.ID + "/documents/" + doc.ID + "/download"
			}
			item.ComplianceDocuments = append(item.ComplianceDocuments, entry)
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

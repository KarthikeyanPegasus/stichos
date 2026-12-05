package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type buyerOrderChangeRequest struct {
	ID          string     `json:"id"`
	OrderID     string     `json:"order_id"`
	RequestType string     `json:"request_type"`
	Details     string     `json:"details"`
	Status      string     `json:"status"`
	Response    *string    `json:"response,omitempty"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

func (a *API) loadChangeRequests(r *http.Request, tenantID, orderID string) ([]buyerOrderChangeRequest, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, order_id, request_type, details, status, response, decided_at, created_at
		FROM order_change_requests WHERE tenant_id=$1 AND order_id=$2
		ORDER BY created_at DESC`, tenantID, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []buyerOrderChangeRequest{}
	for rows.Next() {
		var item buyerOrderChangeRequest
		if err := rows.Scan(&item.ID, &item.OrderID, &item.RequestType, &item.Details,
			&item.Status, &item.Response, &item.DecidedAt, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func validChangeType(v string) bool {
	switch v {
	case "cancel", "change_quantity", "change_date", "change_address", "other":
		return true
	}
	return false
}

func (a *API) handlePortalOrderChangeRequests(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID, customerID, accountID, _, orderNumber, ok := a.portalOrderContext(r, ids, orderID)
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	if r.Method == http.MethodGet {
		requests, err := a.loadChangeRequests(r, tenantID, orderID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeData(w, http.StatusOK, requests, nil)
		return
	}
	var req struct {
		RequestType string `json:"request_type"`
		Details     string `json:"details"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if !validChangeType(req.RequestType) {
		a.fail(w, r, invalid("request_type", "INVALID", "Choose a valid change request type."))
		return
	}
	req.Details = strings.TrimSpace(req.Details)
	if len(req.Details) < 5 || len(req.Details) > 2000 {
		a.fail(w, r, invalid("details", "OUT_OF_RANGE", "Describe the request in 5–2000 characters."))
		return
	}
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO order_change_requests
				(tenant_id, order_id, customer_id, account_id, request_type, details)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			tenantID, orderID, customerID, accountID, req.RequestType, req.Details).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, priority)
			SELECT $1, tm.user_id, 'order.change_requested', $2, $3, 'high'
			FROM tenant_memberships tm WHERE tm.tenant_id=$1 AND tm.status='active'`,
			tenantID, "Order change requested: "+orderNumber, truncateText(req.Details, 180)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: "buyer.order_change_requested",
			EntityType: "order_change_request", EntityID: &id,
			After:         map[string]any{"order_id": orderID, "request_type": req.RequestType},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id, "status": "pending"}, nil)
}

func (a *API) handleListOrderChangeRequests(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	orderID := r.PathValue("id")
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	requests, err := a.loadChangeRequests(r, p.ActiveTenant.ID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, requests, nil)
}

func (a *API) handleDecideOrderChangeRequest(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	orderID, requestID := r.PathValue("id"), r.PathValue("requestID")
	if _, err := uuid.Parse(requestID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status   string `json:"status"`
		Response string `json:"response"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status != "approved" && req.Status != "rejected" {
		a.fail(w, r, invalid("status", "INVALID", "Decision must be approved or rejected."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var requestType, customerID, orderNumber string
	var status string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			SELECT cr.request_type, cr.customer_id, cr.status, o.order_number
			FROM order_change_requests cr
			JOIN sales_orders o ON o.tenant_id=cr.tenant_id AND o.id=cr.order_id
			WHERE cr.tenant_id=$1 AND cr.order_id=$2 AND cr.id=$3 FOR UPDATE`,
			tenantID, orderID, requestID).Scan(&requestType, &customerID, &status, &orderNumber); err != nil {
			return err
		}
		if status != "pending" {
			return invalid("status", "INVALID_TRANSITION", "This request has already been decided.")
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE order_change_requests
			SET status=$4, response=NULLIF($5,''), decided_by=$6, decided_at=now(), updated_at=now()
			WHERE tenant_id=$1 AND order_id=$2 AND id=$3`,
			tenantID, orderID, requestID, req.Status, req.Response, p.User.ID); err != nil {
			return err
		}
		if req.Status == "approved" && requestType == "cancel" {
			if _, err := tx.Exec(r.Context(), `
				UPDATE sales_orders SET status='cancelled', version=version+1
				WHERE tenant_id=$1 AND id=$2`, tenantID, orderID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
				VALUES ($1,'order.cancelled','sales_order',$2,$3)`,
				tenantID, orderID, map[string]any{"order_id": orderID, "source": "buyer_change_request"}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO buyer_notifications (tenant_id, customer_id, order_id, event_key, title, body)
			VALUES ($1,$2,$3,'order.change_decided',$4,$5)`,
			tenantID, customerID, orderID, "Change request "+req.Status+" for "+orderNumber,
			truncateText(req.Response, 180)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "order.change_request_decided", EntityType: "order_change_request",
			EntityID: &requestID, After: map[string]any{"status": req.Status, "request_type": requestType},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	requests, err := a.loadChangeRequests(r, tenantID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, requests, nil)
}

// handlePortalReorder copies an existing order into a new confirmed order so a
// buyer can repeat a previous purchase in one step.
func (a *API) handlePortalReorder(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID, customerID, _, _, orderNumber, ok := a.portalOrderContext(r, ids, orderID)
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	var newOrderID, newOrderNumber string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var priority, currency string
		if err := tx.QueryRow(r.Context(), `
			SELECT priority, currency FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
			tenantID, orderID).Scan(&priority, &currency); err != nil {
			return err
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "sales_order", "SO-", 5)
		if err != nil {
			return err
		}
		newOrderNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date,
				 status, priority, currency, subtotal, tax_total, grand_total, notes)
			SELECT $1,$2,$3, CURRENT_DATE, CURRENT_DATE + 7, 'confirmed', $4, $5,
			       subtotal, tax_total, grand_total, 'Buyer reorder of ' || $6
			FROM sales_orders WHERE tenant_id=$1 AND id=$7
			RETURNING id`, tenantID, number, customerID, priority, currency, orderNumber, orderID).Scan(&newOrderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO sales_order_lines
				(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
				 line_subtotal, tax_amount, line_total, sort_order)
			SELECT tenant_id, $2, description, quantity, unit, unit_rate, tax_rate,
			       line_subtotal, tax_amount, line_total, sort_order
			FROM sales_order_lines WHERE tenant_id=$1 AND order_id=$3`,
			tenantID, newOrderID, orderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, priority)
			SELECT $1, tm.user_id, 'order.reordered', $2, $3, 'normal'
			FROM tenant_memberships tm WHERE tm.tenant_id=$1 AND tm.status='active'`,
			tenantID, "Buyer reordered "+orderNumber, "New order "+newOrderNumber+" was created from a portal reorder."); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1,'order.reordered','sales_order',$2,$3)`,
			tenantID, newOrderID, map[string]any{"order_id": newOrderID, "source_order_id": orderID}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: "buyer.order_reordered", EntityType: "sales_order",
			EntityID: &newOrderID, After: map[string]any{"source_order_id": orderID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{
		"id": newOrderID, "order_number": newOrderNumber, "source_order_number": orderNumber,
	}, nil)
}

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
	"github.com/sewio/sewio/internal/metering"
)

type orderMessage struct {
	ID         string    `json:"id"`
	AuthorRole string    `json:"author_role"`
	AuthorName string    `json:"author_name"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

func (a *API) loadOrderMessages(r *http.Request, tenantID, orderID string) ([]orderMessage, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, author_role, author_name, body, created_at
		FROM order_messages WHERE tenant_id=$1 AND order_id=$2
		ORDER BY created_at`, tenantID, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []orderMessage{}
	for rows.Next() {
		var item orderMessage
		if err := rows.Scan(&item.ID, &item.AuthorRole, &item.AuthorName, &item.Body, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (a *API) portalOrderContext(r *http.Request, ids []string, orderID string) (tenantID, customerID, accountID, accountName, orderNumber string, ok bool) {
	err := a.pool.QueryRow(r.Context(), `
		SELECT o.tenant_id, o.customer_id, ca.id, ca.display_name, o.order_number
		FROM sales_orders o
		JOIN customer_accounts ca ON ca.tenant_id=o.tenant_id AND ca.customer_id=o.customer_id
		JOIN tenants t ON t.id=o.tenant_id
		WHERE o.id=$1 AND ca.id = ANY($2::uuid[]) AND t.status NOT IN ('closed','suspended')`,
		orderID, toUUIDArray(ids)).Scan(&tenantID, &customerID, &accountID, &accountName, &orderNumber)
	return tenantID, customerID, accountID, accountName, orderNumber, err == nil
}

func (a *API) handlePortalOrderMessages(w http.ResponseWriter, r *http.Request) {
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
	if r.Method == http.MethodPost {
		var req struct {
			Body string `json:"body"`
		}
		if err := decodeJSON(w, r, &req); err != nil {
			a.fail(w, r, err)
			return
		}
		a.postBuyerOrderMessage(w, r, ids, orderID, req.Body)
		return
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE order_messages SET buyer_read_at=now()
		WHERE tenant_id=$1 AND order_id=$2 AND author_role='supplier' AND buyer_read_at IS NULL`,
		tenantID, orderID)
	messages, err := a.loadOrderMessages(r, tenantID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, messages, nil)
}

func (a *API) postBuyerOrderMessage(w http.ResponseWriter, r *http.Request, ids []string, orderID, body string) {
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 4000 {
		a.fail(w, r, invalid("body", "OUT_OF_RANGE", "Message must be between 1 and 4000 characters."))
		return
	}
	tenantID, customerID, accountID, accountName, orderNumber, ok := a.portalOrderContext(r, ids, orderID)
	if !ok {
		a.fail(w, r, errNotFound)
		return
	}
	var messageID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO order_messages
				(tenant_id, order_id, customer_id, account_id, author_role, author_name, body)
			VALUES ($1,$2,$3,$4,'buyer',$5,$6) RETURNING id`,
			tenantID, orderID, customerID, accountID, accountName, body).Scan(&messageID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO notifications (tenant_id, recipient_user_id, event_key, title, body, priority)
			SELECT $1, tm.user_id, 'order.message_received', $2, $3, 'normal'
			FROM tenant_memberships tm WHERE tm.tenant_id=$1 AND tm.status='active'`,
			tenantID, "New buyer message on "+orderNumber, truncateText(body, 180)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, Action: "buyer.order_message_posted",
			EntityType: "order_message", EntityID: &messageID,
			After:         map[string]any{"order_id": orderID, "customer_id": customerID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	messages, err := a.loadOrderMessages(r, tenantID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, messages, nil)
}

func truncateText(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}

func (a *API) handleListOrderMessages(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.view") {
		return
	}
	orderID := r.PathValue("id")
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM sales_orders WHERE tenant_id=$1 AND id=$2)`,
		p.ActiveTenant.ID, orderID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE order_messages SET supplier_read_at=now()
		WHERE tenant_id=$1 AND order_id=$2 AND author_role='buyer' AND supplier_read_at IS NULL`,
		p.ActiveTenant.ID, orderID)
	messages, err := a.loadOrderMessages(r, p.ActiveTenant.ID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, messages, nil)
}

func (a *API) handlePostOrderMessage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "orders.edit") {
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, metering.MessagesMonthly, 1); err != nil {
		a.fail(w, r, err)
		return
	}
	orderID := r.PathValue("id")
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if req.Body == "" || len(req.Body) > 4000 {
		a.fail(w, r, invalid("body", "OUT_OF_RANGE", "Message must be between 1 and 4000 characters."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var customerID, orderNumber string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT customer_id, order_number FROM sales_orders WHERE tenant_id=$1 AND id=$2`,
		tenantID, orderID).Scan(&customerID, &orderNumber); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var messageID string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO order_messages
				(tenant_id, order_id, customer_id, author_user_id, author_role, author_name, body, supplier_read_at)
			VALUES ($1,$2,$3,$4,'supplier',$5,$6,now()) RETURNING id`,
			tenantID, orderID, customerID, p.User.ID, p.User.DisplayName, req.Body).Scan(&messageID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO buyer_notifications (tenant_id, customer_id, order_id, event_key, title, body)
			VALUES ($1,$2,$3,'order.message_received',$4,$5)`,
			tenantID, customerID, orderID, "Supplier replied on "+orderNumber,
			truncateText(req.Body, 180)); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "order.message_posted", EntityType: "order_message", EntityID: &messageID,
			After:         map[string]any{"order_id": orderID, "customer_id": customerID},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	messages, err := a.loadOrderMessages(r, tenantID, orderID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, messages, nil)
}

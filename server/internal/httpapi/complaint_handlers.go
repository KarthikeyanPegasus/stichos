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

func (a *API) handleListComplaints(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT c.id, c.complaint_number, c.customer_id, cu.name, COALESCE(c.sales_order_id::text,''), COALESCE(o.order_number,''),
		       COALESCE(c.customer_return_id::text,''), COALESCE(r.return_number,''), c.complaint_date::text,
		       c.category, c.severity, c.description, COALESCE(c.root_cause,''),
		       COALESCE(c.corrective_action,''), c.status, COALESCE(u.display_name,''), c.resolved_at, c.created_at
		FROM customer_complaints c
		JOIN customers cu ON cu.tenant_id=c.tenant_id AND cu.id=c.customer_id
		LEFT JOIN sales_orders o ON o.tenant_id=c.tenant_id AND o.id=c.sales_order_id
		LEFT JOIN customer_returns r ON r.tenant_id=c.tenant_id AND r.id=c.customer_return_id
		LEFT JOIN users u ON u.id=c.owner_user_id
		WHERE c.tenant_id=$1 AND (NULLIF($2,'')='' OR c.status=$2)
		ORDER BY c.complaint_date DESC, c.created_at DESC LIMIT 200`, p.ActiveTenant.ID, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, number, customerID, customerName, orderID, orderNumber, returnID, returnNumber string
		var date, category, severity, description, rootCause, action, state, owner string
		var resolvedAt *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &number, &customerID, &customerName, &orderID, &orderNumber,
			&returnID, &returnNumber, &date, &category, &severity, &description,
			&rootCause, &action, &state, &owner, &resolvedAt, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "complaint_number": number,
			"customer_id": customerID, "customer_name": customerName, "sales_order_id": orderID,
			"order_number": orderNumber, "customer_return_id": returnID, "return_number": returnNumber,
			"complaint_date": date, "category": category, "severity": severity,
			"description": description, "root_cause": rootCause, "corrective_action": action,
			"status": state, "owner_name": owner, "resolved_at": resolvedAt, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateComplaint(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.edit") {
		return
	}
	var req struct {
		CustomerID    string `json:"customer_id"`
		SalesOrderID  string `json:"sales_order_id"`
		ReturnID      string `json:"customer_return_id"`
		ComplaintDate string `json:"complaint_date"`
		Category      string `json:"category"`
		Severity      string `json:"severity"`
		Description   string `json:"description"`
		OwnerUserID   string `json:"owner_user_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.CustomerID); err != nil {
		a.fail(w, r, invalid("customer_id", "INVALID", "Select a valid customer."))
		return
	}
	date, err := parseDate(req.ComplaintDate, "complaint_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	req.Description = strings.TrimSpace(req.Description)
	if len(req.Description) < 5 {
		a.fail(w, r, invalid("description", "REQUIRED", "Describe the complaint."))
		return
	}
	switch req.Category {
	case "quality", "delivery", "quantity", "packaging", "service", "other":
	default:
		a.fail(w, r, invalid("category", "INVALID", "Category is not supported."))
		return
	}
	switch req.Severity {
	case "low", "medium", "high", "critical":
	default:
		a.fail(w, r, invalid("severity", "INVALID", "Severity is not supported."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var id, number string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		generated, err := numbering.Next(r.Context(), tx, tenantID, "customer_complaint", "CMP-", 5)
		if err != nil {
			return err
		}
		number = generated
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_complaints (tenant_id, complaint_number, customer_id, sales_order_id,
			  customer_return_id, complaint_date, category, severity, description, owner_user_id, created_by)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11)
			RETURNING id`, tenantID, number, req.CustomerID, req.SalesOrderID, req.ReturnID,
			date.Format("2006-01-02"), req.Category, req.Severity, req.Description,
			req.OwnerUserID, p.User.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "quality.complaint_created", EntityType: "customer_complaint", EntityID: &id,
			After:         map[string]any{"number": number, "category": req.Category, "severity": req.Severity},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id, "complaint_number": number}, nil)
}

func (a *API) handleUpdateComplaint(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Status           *string `json:"status"`
		RootCause        *string `json:"root_cause"`
		CorrectiveAction *string `json:"corrective_action"`
		Severity         *string `json:"severity"`
		OwnerUserID      *string `json:"owner_user_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status != nil {
		switch *req.Status {
		case "open", "investigating", "resolved", "rejected":
		default:
			a.fail(w, r, invalid("status", "INVALID", "Status is not supported."))
			return
		}
	}
	if req.Severity != nil {
		switch *req.Severity {
		case "low", "medium", "high", "critical":
		default:
			a.fail(w, r, invalid("severity", "INVALID", "Severity is not supported."))
			return
		}
	}
	tenantID := p.ActiveTenant.ID
	var resolvedAt any
	if req.Status != nil && (*req.Status == "resolved" || *req.Status == "rejected") {
		resolvedAt = time.Now()
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE customer_complaints SET status=COALESCE($3,status), root_cause=COALESCE($4,root_cause),
		    corrective_action=COALESCE($5,corrective_action), severity=COALESCE($6,severity),
		    owner_user_id=COALESCE(NULLIF($7,'')::uuid,owner_user_id),
		    resolved_at=CASE WHEN $3 IN ('resolved','rejected') THEN now() ELSE resolved_at END,
		    updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, id, req.Status, req.RootCause, req.CorrectiveAction,
		req.Severity, req.OwnerUserID)
	_ = resolvedAt
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "quality.complaint_updated", EntityType: "customer_complaint", EntityID: &id,
		After:         map[string]any{"status": req.Status, "severity": req.Severity},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleCustomerQualityAnalytics(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "quality.view") {
		return
	}
	rg, err := parseReportRange(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	type row struct {
		label string
		count int
	}
	categoryRows, err := a.pool.Query(r.Context(), `
		SELECT category, count(*) FROM customer_complaints
		WHERE tenant_id=$1 AND complaint_date BETWEEN $2 AND $3 GROUP BY category ORDER BY count(*) DESC`,
		tenantID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	categories := []map[string]any{}
	for categoryRows.Next() {
		var label string
		var count int
		if err := categoryRows.Scan(&label, &count); err != nil {
			categoryRows.Close()
			a.fail(w, r, err)
			return
		}
		categories = append(categories, map[string]any{"category": label, "count": count})
	}
	categoryRows.Close()
	severityRows, err := a.pool.Query(r.Context(), `
		SELECT severity, count(*) FROM customer_complaints
		WHERE tenant_id=$1 AND complaint_date BETWEEN $2 AND $3 GROUP BY severity`,
		tenantID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	severities := []map[string]any{}
	for severityRows.Next() {
		var label string
		var count int
		if err := severityRows.Scan(&label, &count); err != nil {
			severityRows.Close()
			a.fail(w, r, err)
			return
		}
		severities = append(severities, map[string]any{"severity": label, "count": count})
	}
	severityRows.Close()
	customerRows, err := a.pool.Query(r.Context(), `
		SELECT cu.id, cu.name, count(c.id) FROM customer_complaints c
		JOIN customers cu ON cu.tenant_id=c.tenant_id AND cu.id=c.customer_id
		WHERE c.tenant_id=$1 AND c.complaint_date BETWEEN $2 AND $3
		GROUP BY cu.id, cu.name ORDER BY count(c.id) DESC LIMIT 10`, tenantID, rg.From, rg.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	customers := []map[string]any{}
	for customerRows.Next() {
		var id, name string
		var count int
		if err := customerRows.Scan(&id, &name, &count); err != nil {
			customerRows.Close()
			a.fail(w, r, err)
			return
		}
		customers = append(customers, map[string]any{"customer_id": id, "customer_name": name, "count": count})
	}
	customerRows.Close()

	var complaints, openComplaints, returns int
	var returnedQty, restock, rework, scrap string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(*), count(*) FILTER (WHERE status IN ('open','investigating'))
		FROM customer_complaints WHERE tenant_id=$1 AND complaint_date BETWEEN $2 AND $3`,
		tenantID, rg.From, rg.To).Scan(&complaints, &openComplaints); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.pool.QueryRow(r.Context(), `
		SELECT count(DISTINCT r.id), COALESCE(sum(l.quantity),0)::text,
		       COALESCE(sum(l.quantity) FILTER (WHERE l.disposition='restock'),0)::text,
		       COALESCE(sum(l.quantity) FILTER (WHERE l.disposition='rework'),0)::text,
		       COALESCE(sum(l.quantity) FILTER (WHERE l.disposition='scrap'),0)::text
		FROM customer_returns r
		LEFT JOIN customer_return_lines l ON l.tenant_id=r.tenant_id AND l.return_id=r.id
		WHERE r.tenant_id=$1 AND r.return_date BETWEEN $2 AND $3`,
		tenantID, rg.From, rg.To).Scan(&returns, &returnedQty, &restock, &rework, &scrap); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"from": rg.From, "to": rg.To,
		"complaints": complaints, "open_complaints": openComplaints,
		"returns": returns, "returned_quantity": returnedQty,
		"dispositions": map[string]any{"restock": restock, "rework": rework, "scrap": scrap},
		"by_category":  categories, "by_severity": severities, "top_customers": customers}, nil)
}

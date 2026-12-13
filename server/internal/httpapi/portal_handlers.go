package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
)

const portalSessionCookie = "sewio_portal_session"

type portalSupplier struct {
	AccountID    string `json:"account_id"`
	TenantSlug   string `json:"tenant_slug"`
	BusinessName string `json:"business_name"`
	DisplayName  string `json:"display_name"`
	CustomerCode string `json:"customer_code"`
	Currency     string `json:"currency"`
	OrderCount   int    `json:"order_count"`
	OpenOrders   int    `json:"open_orders"`
	TotalValue   string `json:"total_value"`
}

type portalOrder struct {
	SupplierSlug         string    `json:"supplier_slug"`
	SupplierName         string    `json:"supplier_name"`
	ID                   string    `json:"id"`
	OrderNumber          string    `json:"order_number"`
	ReceivedDate         string    `json:"received_date"`
	PromisedDeliveryDate string    `json:"promised_delivery_date"`
	Status               string    `json:"status"`
	Currency             string    `json:"currency"`
	GrandTotal           string    `json:"grand_total"`
	LineCount            int       `json:"line_count"`
	CreatedAt            time.Time `json:"created_at"`
}

func (a *API) portalSession(r *http.Request) (string, []string, bool) {
	token := ""
	if cookie, err := r.Cookie(portalSessionCookie); err == nil {
		token = cookie.Value
	}
	if token == "" {
		if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		}
	}
	if token == "" {
		return "", nil, false
	}
	var email string
	var rawIDs []byte
	err := a.pool.QueryRow(r.Context(), `
		SELECT email::text, account_ids FROM portal_sessions
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now()`,
		auth.HashToken(token)).Scan(&email, &rawIDs)
	if err != nil {
		return "", nil, false
	}
	var ids []string
	if len(rawIDs) > 0 {
		_ = json.Unmarshal(rawIDs, &ids)
	}
	if len(ids) == 0 {
		return "", nil, false
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE portal_sessions SET last_seen_at = now() WHERE token_hash = $1`,
		auth.HashToken(token))
	return email, ids, true
}

func (a *API) requirePortalSession(w http.ResponseWriter, r *http.Request) (string, []string, bool) {
	email, ids, ok := a.portalSession(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "PORTAL_UNAUTHENTICATED", "Sign in to the order portal.")
		return "", nil, false
	}
	return email, ids, true
}

func (a *API) handlePortalLogin(w http.ResponseWriter, r *http.Request) {
	var req customerLoginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if req.Email == "" || req.Password == "" {
		a.fail(w, r, invalid("email", "REQUIRED", "Enter your email and password."))
		return
	}
	if !a.allowLoginAttempt(r.Context(), req.Email) {
		writeError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "Too many sign-in attempts. Try again shortly.")
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT ca.id, ca.password_hash
		FROM customer_accounts ca
		JOIN tenants t ON t.id = ca.tenant_id
		WHERE lower(ca.email) = lower($1) AND ca.status = 'active'
		  AND t.status NOT IN ('closed','suspended')`, req.Email)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	matched := []string{}
	for rows.Next() {
		var id, passwordHash string
		if err := rows.Scan(&id, &passwordHash); err != nil {
			a.fail(w, r, err)
			return
		}
		if auth.CheckPassword(passwordHash, req.Password) {
			matched = append(matched, id)
		}
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(matched) == 0 {
		_ = audit.Record(r.Context(), a.pool, audit.Entry{
			Action: "auth.login_failed", EntityType: "auth",
			IPHash:   hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)),
			Metadata: map[string]any{"email_hash": hashIP(strings.ToLower(req.Email)), "source": "buyer_portal"},
		})
		writeError(w, r, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Email or password is incorrect.")
		return
	}
	idsJSON, err := json.Marshal(matched)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	expires := time.Now().Add(30 * 24 * time.Hour)
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO portal_sessions (email, account_ids, token_hash, expires_at)
		VALUES ($1::citext,$2::jsonb,$3,$4)`,
		req.Email, string(idsJSON), hash, expires); err != nil {
		a.fail(w, r, err)
		return
	}
	for _, accountID := range matched {
		var tenantID string
		if err := a.pool.QueryRow(r.Context(), `
			SELECT tenant_id FROM customer_accounts WHERE id=$1`, accountID).Scan(&tenantID); err == nil {
			account := accountID
			_ = audit.Record(r.Context(), a.pool, audit.Entry{
				TenantID: &tenantID,
				Action:   "buyer.session.started", EntityType: "customer_account", EntityID: &account,
				IPHash: hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs)),
			})
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     portalSessionCookie,
		Value:    token,
		Path:     "/api/v1/public/portal",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	writeData(w, http.StatusOK, map[string]any{"email": req.Email, "suppliers": len(matched)}, nil)
}

func (a *API) handlePortalLogout(w http.ResponseWriter, r *http.Request) {
	token := ""
	if cookie, err := r.Cookie(portalSessionCookie); err == nil {
		token = cookie.Value
	}
	if token == "" {
		if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		}
	}
	if token != "" {
		_, _ = a.pool.Exec(r.Context(), `
			UPDATE portal_sessions SET revoked_at = now() WHERE token_hash = $1`, auth.HashToken(token))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     portalSessionCookie,
		Value:    "",
		Path:     "/api/v1/public/portal",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	writeData(w, http.StatusOK, map[string]any{"status": "signed_out"}, nil)
}

func (a *API) handlePortalSummary(w http.ResponseWriter, r *http.Request) {
	email, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	suppliers := []portalSupplier{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT ca.id, t.slug, COALESCE(NULLIF(bp.business_name,''), t.display_name),
		       ca.display_name, c.code, t.default_currency,
		       (SELECT count(*) FROM sales_orders o
		         WHERE o.tenant_id = ca.tenant_id AND o.customer_id = ca.customer_id
		           AND o.status <> 'cancelled'),
		       (SELECT count(*) FROM sales_orders o
		         WHERE o.tenant_id = ca.tenant_id AND o.customer_id = ca.customer_id
		           AND o.status NOT IN ('delivered','cancelled','closed')),
		       (SELECT COALESCE(sum(o.grand_total),0)::text FROM sales_orders o
		         WHERE o.tenant_id = ca.tenant_id AND o.customer_id = ca.customer_id
		           AND o.status <> 'cancelled')
		FROM customer_accounts ca
		JOIN tenants t ON t.id = ca.tenant_id
		JOIN customers c ON c.tenant_id = ca.tenant_id AND c.id = ca.customer_id
		LEFT JOIN tenant_business_profiles bp ON bp.tenant_id = t.id
		WHERE ca.id = ANY($1::uuid[]) AND ca.status = 'active'
		  AND t.status NOT IN ('closed','suspended')
		ORDER BY 3`, toUUIDArray(ids))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var supplier portalSupplier
		var total string
		if err := rows.Scan(&supplier.AccountID, &supplier.TenantSlug, &supplier.BusinessName,
			&supplier.DisplayName, &supplier.CustomerCode, &supplier.Currency, &supplier.OrderCount,
			&supplier.OpenOrders, &total); err != nil {
			a.fail(w, r, err)
			return
		}
		supplier.TotalValue = moneyString(decimal.RequireFromString(total))
		suppliers = append(suppliers, supplier)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"email":     email,
		"suppliers": suppliers,
	}, nil)
}

func (a *API) handlePortalOrder(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var tenantID, tenantSlug, supplierName string
	err := a.pool.QueryRow(r.Context(), `
		SELECT o.tenant_id, t.slug, COALESCE(NULLIF(bp.business_name,''), t.display_name)
		FROM sales_orders o
		JOIN customer_accounts ca ON ca.tenant_id = o.tenant_id AND ca.customer_id = o.customer_id
		JOIN tenants t ON t.id = o.tenant_id
		LEFT JOIN tenant_business_profiles bp ON bp.tenant_id = t.id
		WHERE o.id = $1 AND ca.id = ANY($2::uuid[]) AND t.status NOT IN ('closed','suspended')`,
		orderID, toUUIDArray(ids)).Scan(&tenantID, &tenantSlug, &supplierName)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	order, err := a.loadOrder(r.Context(), tenantID, orderID)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	type portalInvoice struct {
		ID            string `json:"id"`
		InvoiceNumber string `json:"invoice_number"`
		InvoiceDate   string `json:"invoice_date"`
		DueDate       string `json:"due_date"`
		Status        string `json:"status"`
		GrandTotal    string `json:"grand_total"`
		AmountPaid    string `json:"amount_paid"`
		Outstanding   string `json:"outstanding"`
	}
	invoices := []portalInvoice{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, invoice_number, invoice_date::text, due_date::text, status,
		       grand_total::text, amount_paid::text,
		       (grand_total + debit_total - credit_total - amount_paid)::text
		FROM sales_invoices
		WHERE tenant_id = $1 AND order_id = $2 AND status <> 'void'
		ORDER BY invoice_date DESC`, tenantID, orderID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var invoice portalInvoice
			if err := rows.Scan(&invoice.ID, &invoice.InvoiceNumber, &invoice.InvoiceDate, &invoice.DueDate,
				&invoice.Status, &invoice.GrandTotal, &invoice.AmountPaid, &invoice.Outstanding); err != nil {
				a.fail(w, r, err)
				return
			}
			invoice.GrandTotal = moneyString(decimal.RequireFromString(invoice.GrandTotal))
			invoice.AmountPaid = moneyString(decimal.RequireFromString(invoice.AmountPaid))
			invoice.Outstanding = moneyString(decimal.RequireFromString(invoice.Outstanding))
			invoices = append(invoices, invoice)
		}
	}
	writeData(w, http.StatusOK, map[string]any{
		"id":                     order.ID,
		"order_number":           order.OrderNumber,
		"supplier_slug":          tenantSlug,
		"supplier_name":          supplierName,
		"received_date":          order.ReceivedDate,
		"promised_delivery_date": order.PromisedDeliveryDate,
		"status":                 order.Status,
		"currency":               order.Currency,
		"subtotal":               order.Subtotal,
		"tax_total":              order.TaxTotal,
		"grand_total":            order.GrandTotal,
		"created_at":             order.CreatedAt,
		"lines":                  order.Lines,
		"invoices":               invoices,
		"gsm":                    order.GSM,
		"mill_name":              order.MillName,
		"yarn_thickness_counts":  order.YarnThicknessCounts,
	}, nil)
}

func (a *API) handlePortalOrders(w http.ResponseWriter, r *http.Request) {
	_, ids, ok := a.requirePortalSession(w, r)
	if !ok {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT t.slug, COALESCE(NULLIF(bp.business_name,''), t.display_name),
		       o.id, o.order_number, o.received_date::text, o.promised_delivery_date::text,
		       o.status, o.currency, o.grand_total::text,
		       (SELECT count(*) FROM sales_order_lines l
		         WHERE l.tenant_id = o.tenant_id AND l.order_id = o.id), o.created_at
		FROM sales_orders o
		JOIN customer_accounts ca ON ca.tenant_id = o.tenant_id AND ca.customer_id = o.customer_id
		JOIN tenants t ON t.id = o.tenant_id
		LEFT JOIN tenant_business_profiles bp ON bp.tenant_id = t.id
		WHERE ca.id = ANY($1::uuid[]) AND t.status NOT IN ('closed','suspended')
		ORDER BY o.created_at DESC LIMIT 100`, toUUIDArray(ids))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	orders := []portalOrder{}
	for rows.Next() {
		var order portalOrder
		var total string
		if err := rows.Scan(&order.SupplierSlug, &order.SupplierName, &order.ID, &order.OrderNumber,
			&order.ReceivedDate, &order.PromisedDeliveryDate, &order.Status, &order.Currency,
			&total, &order.LineCount, &order.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		order.GrandTotal = moneyString(decimal.RequireFromString(total))
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, orders, nil)
}

func toUUIDArray(ids []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if parsed, err := uuid.Parse(id); err == nil {
			out = append(out, parsed)
		}
	}
	return out
}

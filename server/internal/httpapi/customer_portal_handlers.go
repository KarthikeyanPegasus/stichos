package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

const customerSessionCookie = "sewio_customer_session"

// customerCookiePath scopes a buyer session to one tenant's storefront APIs, so
// a buyer can stay signed in to more than one supplier on order.<domain>.
func customerCookiePath(slug string) string {
	return "/api/v1/public/storefront/" + slug
}

type customerAccountView struct {
	ID           string     `json:"id"`
	Email        string     `json:"email"`
	DisplayName  string     `json:"display_name"`
	CustomerID   string     `json:"customer_id"`
	CustomerCode string     `json:"customer_code"`
	CustomerName string     `json:"customer_name"`
	Phone        string     `json:"phone"`
	OrderCount   int        `json:"order_count"`
	OpenOrders   int        `json:"open_orders"`
	TotalValue   string     `json:"total_value"`
	LastOrderAt  *time.Time `json:"last_order_at,omitempty"`
}

type customerOrderSummary struct {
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

// storefrontTenant resolves a published storefront to its tenant.
func (a *API) storefrontTenant(ctx context.Context, slug string) (string, error) {
	var tenantID string
	err := a.pool.QueryRow(ctx, `
		SELECT t.id FROM tenants t
		JOIN tenant_storefronts s ON s.tenant_id = t.id AND s.enabled
		WHERE t.slug = $1 AND t.status NOT IN ('closed','suspended')`, slug).Scan(&tenantID)
	return tenantID, err
}

// customerSessionAccount returns the account and customer for a valid portal session.
func (a *API) customerSessionAccount(r *http.Request, tenantID string) (string, string, bool) {
	token := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(token, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(token, "Bearer "))
	} else {
		token = ""
	}
	if token == "" {
		if cookie, err := r.Cookie(customerSessionCookie); err == nil {
			token = cookie.Value
		}
	}
	if token == "" {
		return "", "", false
	}
	var accountID, customerID string
	err := a.pool.QueryRow(r.Context(), `
		SELECT ca.id, ca.customer_id
		FROM customer_sessions cs
		JOIN customer_accounts ca ON ca.id = cs.account_id AND ca.tenant_id = cs.tenant_id
		WHERE cs.tenant_id = $1 AND cs.token_hash = $2
		  AND cs.revoked_at IS NULL AND cs.expires_at > now() AND ca.status = 'active'`,
		tenantID, auth.HashToken(token)).Scan(&accountID, &customerID)
	if err != nil {
		return "", "", false
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE customer_sessions SET last_seen_at = now()
		WHERE tenant_id = $1 AND token_hash = $2`, tenantID, auth.HashToken(token))
	return accountID, customerID, true
}

func (a *API) loadCustomerAccount(ctx context.Context, tenantID, accountID string) (customerAccountView, error) {
	var view customerAccountView
	var totalValue string
	err := a.pool.QueryRow(ctx, `
		SELECT ca.id, ca.email::text, ca.display_name, ca.customer_id, c.code, c.name,
		       COALESCE(c.phone,''),
		       (SELECT count(*) FROM sales_orders o
		         WHERE o.tenant_id = ca.tenant_id AND o.customer_id = ca.customer_id
		           AND o.status <> 'cancelled'),
		       (SELECT count(*) FROM sales_orders o
		         WHERE o.tenant_id = ca.tenant_id AND o.customer_id = ca.customer_id
		           AND o.status NOT IN ('delivered','cancelled','closed')),
		       (SELECT COALESCE(sum(o.grand_total),0)::text FROM sales_orders o
		         WHERE o.tenant_id = ca.tenant_id AND o.customer_id = ca.customer_id
		           AND o.status <> 'cancelled'),
		       (SELECT max(o.created_at) FROM sales_orders o
		         WHERE o.tenant_id = ca.tenant_id AND o.customer_id = ca.customer_id)
		FROM customer_accounts ca
		JOIN customers c ON c.tenant_id = ca.tenant_id AND c.id = ca.customer_id
		WHERE ca.tenant_id = $1 AND ca.id = $2 AND ca.status = 'active'`,
		tenantID, accountID).Scan(&view.ID, &view.Email, &view.DisplayName, &view.CustomerID,
		&view.CustomerCode, &view.CustomerName, &view.Phone, &view.OrderCount, &view.OpenOrders,
		&totalValue, &view.LastOrderAt)
	if err != nil {
		return customerAccountView{}, err
	}
	view.TotalValue = moneyString(decimal.RequireFromString(totalValue))
	return view, nil
}

func (a *API) issueCustomerSession(ctx context.Context, w http.ResponseWriter, r *http.Request, tenantID, accountID, slug string) error {
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return err
	}
	expires := time.Now().Add(30 * 24 * time.Hour)
	if _, err := a.pool.Exec(ctx, `
		INSERT INTO customer_sessions (tenant_id, account_id, token_hash, expires_at)
		VALUES ($1,$2,$3,$4)`, tenantID, accountID, hash, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     customerSessionCookie,
		Value:    token,
		Path:     customerCookiePath(slug),
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (a *API) clearCustomerSession(w http.ResponseWriter, r *http.Request, tenantID, slug string) {
	token := ""
	if cookie, err := r.Cookie(customerSessionCookie); err == nil {
		token = cookie.Value
	}
	if token == "" {
		if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		}
	}
	if token != "" {
		_, _ = a.pool.Exec(r.Context(), `
			UPDATE customer_sessions SET revoked_at = now()
			WHERE tenant_id = $1 AND token_hash = $2`, tenantID, auth.HashToken(token))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     customerSessionCookie,
		Value:    "",
		Path:     customerCookiePath(slug),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *API) requireCustomerSession(w http.ResponseWriter, r *http.Request, tenantID string) (string, string, bool) {
	accountID, customerID, ok := a.customerSessionAccount(r, tenantID)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "CUSTOMER_UNAUTHENTICATED", "Sign in to view your account.")
		return "", "", false
	}
	return accountID, customerID, true
}

type customerRegisterRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Phone    string `json:"phone"`
	Company  string `json:"company"`
}

func (a *API) handleStorefrontRegister(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req customerRegisterRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.TrimSpace(req.Email)
	req.Phone = strings.TrimSpace(req.Phone)
	req.Company = strings.TrimSpace(req.Company)
	if req.Name == "" || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Add your name to create an account."))
		return
	}
	if req.Email == "" || !emailPattern.MatchString(req.Email) || len(req.Email) > 200 {
		a.fail(w, r, invalid("email", "INVALID", "Enter a valid email address."))
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		a.fail(w, r, invalid("password", "WEAK", "Use at least 8 characters for your password."))
		return
	}
	if len(req.Phone) > 32 || len(req.Company) > 200 {
		a.fail(w, r, invalid("phone", "TOO_LONG", "Some of the details are too long."))
		return
	}
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT EXISTS (SELECT 1 FROM customer_accounts WHERE tenant_id = $1 AND lower(email) = lower($2))`,
		tenantID, req.Email).Scan(&exists); err != nil {
		a.fail(w, r, err)
		return
	}
	if exists {
		writeError(w, r, http.StatusConflict, "ACCOUNT_EXISTS", "An account already exists for this email. Sign in instead.")
		return
	}
	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var tenantCurrency string
	if err := a.pool.QueryRow(r.Context(), `SELECT default_currency FROM tenants WHERE id = $1`, tenantID).Scan(&tenantCurrency); err != nil {
		a.fail(w, r, err)
		return
	}
	var accountID string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var customerID, customerCode string
		err := tx.QueryRow(r.Context(), `
			SELECT id, code FROM customers
			WHERE tenant_id = $1 AND lower(email) = lower($2) AND status = 'active'
			ORDER BY created_at LIMIT 1`, tenantID, req.Email).Scan(&customerID, &customerCode)
		if errors.Is(err, pgx.ErrNoRows) {
			customerCode, err = numbering.Next(r.Context(), tx, tenantID, "customer", "CUS-", 5)
			if err != nil {
				return err
			}
			customerType := "person"
			displayName := req.Name
			if req.Company != "" {
				customerType = "business"
				displayName = req.Company
			}
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO customers (tenant_id, code, name, customer_type, phone, email, default_currency, notes)
				VALUES ($1,$2,$3,$4,NULLIF($5,''),$6::citext,$7,$8)
				RETURNING id`,
				tenantID, customerCode, displayName, customerType, req.Phone, req.Email,
				tenantCurrency, "Created from the storefront customer account").Scan(&customerID); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), `
			INSERT INTO customer_accounts (tenant_id, customer_id, email, password_hash, display_name)
			VALUES ($1,$2,$3::citext,$4,$5) RETURNING id`,
			tenantID, customerID, req.Email, passwordHash, req.Name).Scan(&accountID)
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "ACCOUNT_EXISTS", "An account already exists for this email. Sign in instead.")
			return
		}
		a.fail(w, r, err)
		return
	}
	if err := a.issueCustomerSession(r.Context(), w, r, tenantID, accountID, slug); err != nil {
		a.fail(w, r, err)
		return
	}
	view, err := a.loadCustomerAccount(r.Context(), tenantID, accountID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, view, nil)
}

type customerLoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a *API) handleStorefrontLogin(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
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
	var accountID, passwordHash, status string
	err = a.pool.QueryRow(r.Context(), `
		SELECT id, password_hash, status FROM customer_accounts
		WHERE tenant_id = $1 AND lower(email) = lower($2)`, tenantID, req.Email).Scan(&accountID, &passwordHash, &status)
	if err != nil || status != "active" || !auth.CheckPassword(passwordHash, req.Password) {
		writeError(w, r, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Email or password is incorrect.")
		return
	}
	_, _ = a.pool.Exec(r.Context(), `UPDATE customer_accounts SET last_login_at = now() WHERE id = $1`, accountID)
	if err := a.issueCustomerSession(r.Context(), w, r, tenantID, accountID, slug); err != nil {
		a.fail(w, r, err)
		return
	}
	view, err := a.loadCustomerAccount(r.Context(), tenantID, accountID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, view, nil)
}

func (a *API) handleStorefrontLogout(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	a.clearCustomerSession(w, r, tenantID, slug)
	writeData(w, http.StatusOK, map[string]any{"status": "signed_out"}, nil)
}

func (a *API) handleStorefrontAccount(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, _, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	view, err := a.loadCustomerAccount(r.Context(), tenantID, accountID)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, view, nil)
}

type customerProfileRequest struct {
	DisplayName string `json:"display_name"`
	Phone       string `json:"phone"`
}

func (a *API) handleStorefrontAccountUpdate(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, customerID, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	var req customerProfileRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Phone = strings.TrimSpace(req.Phone)
	if req.DisplayName == "" || len(req.DisplayName) > 160 {
		a.fail(w, r, invalid("display_name", "REQUIRED", "Add your name."))
		return
	}
	if len(req.Phone) > 32 {
		a.fail(w, r, invalid("phone", "TOO_LONG", "Phone number is too long."))
		return
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE customer_accounts SET display_name = $1 WHERE tenant_id = $2 AND id = $3`,
			req.DisplayName, tenantID, accountID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			UPDATE customers SET phone = NULLIF($1,'') WHERE tenant_id = $2 AND id = $3`,
			req.Phone, tenantID, customerID)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	view, err := a.loadCustomerAccount(r.Context(), tenantID, accountID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, view, nil)
}

// handleStorefrontAccountDelete disables the buyer account and removes the
// credentials while retaining order history for the supplier's legal records.
func (a *API) handleStorefrontAccountDelete(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	accountID, _, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE customer_accounts
			SET status = 'disabled', password_hash = '',
			    display_name = 'Deleted account',
			    email = ('deleted+' || id::text || '@invalid.local')::citext
			WHERE tenant_id = $1 AND id = $2`, tenantID, accountID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `
			UPDATE customer_sessions SET revoked_at = now()
			WHERE tenant_id = $1 AND account_id = $2 AND revoked_at IS NULL`, tenantID, accountID)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.clearCustomerSession(w, r, tenantID, slug)
	writeData(w, http.StatusOK, map[string]string{"status": "deleted"}, nil)
}

func (a *API) handleStorefrontAccountOrders(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	_, customerID, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT o.id, o.order_number, o.received_date::text, o.promised_delivery_date::text,
		       o.status, o.currency, o.grand_total::text,
		       (SELECT count(*) FROM sales_order_lines l
		         WHERE l.tenant_id = o.tenant_id AND l.order_id = o.id), o.created_at
		FROM sales_orders o
		WHERE o.tenant_id = $1 AND o.customer_id = $2
		ORDER BY o.created_at DESC LIMIT 100`, tenantID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	orders := []customerOrderSummary{}
	for rows.Next() {
		var order customerOrderSummary
		var total string
		if err := rows.Scan(&order.ID, &order.OrderNumber, &order.ReceivedDate, &order.PromisedDeliveryDate,
			&order.Status, &order.Currency, &total, &order.LineCount, &order.CreatedAt); err != nil {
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

func (a *API) handleStorefrontAccountOrder(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	tenantID, err := a.storefrontTenant(r.Context(), slug)
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	_, customerID, ok := a.requireCustomerSession(w, r, tenantID)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	if _, err := uuid.Parse(orderID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	order, err := a.loadOrder(r.Context(), tenantID, orderID)
	if err != nil || order.CustomerID != customerID {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"id":                     order.ID,
		"order_number":           order.OrderNumber,
		"received_date":          order.ReceivedDate,
		"promised_delivery_date": order.PromisedDeliveryDate,
		"status":                 order.Status,
		"currency":               order.Currency,
		"subtotal":               order.Subtotal,
		"tax_total":              order.TaxTotal,
		"grand_total":            order.GrandTotal,
		"created_at":             order.CreatedAt,
		"lines":                  order.Lines,
		"gsm":                    order.GSM,
		"mill_name":              order.MillName,
		"yarn_thickness_counts":  order.YarnThicknessCounts,
	}, nil)
}

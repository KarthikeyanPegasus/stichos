package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/metering"
	"github.com/sewio/sewio/internal/numbering"
)

type customer struct {
	ID               string    `json:"id"`
	Code             string    `json:"code"`
	Name             string    `json:"name"`
	CustomerType     string    `json:"customer_type"`
	Phone            *string   `json:"phone,omitempty"`
	Email            *string   `json:"email,omitempty"`
	GSTIN            *string   `json:"gstin,omitempty"`
	GSTApplicable    bool      `json:"gst_applicable"`
	Status           string    `json:"status"`
	CreditLimit      *string   `json:"credit_limit,omitempty"`
	PaymentTermsDays int       `json:"payment_terms_days"`
	DefaultCurrency  string    `json:"default_currency"`
	Notes            *string   `json:"notes,omitempty"`
	Version          int       `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

const customerColumns = `
	id, code, name, customer_type, phone, email, gstin, gst_applicable, status,
	credit_limit::text, payment_terms_days, default_currency, notes,
	version, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCustomer(row rowScanner) (customer, error) {
	var c customer
	err := row.Scan(&c.ID, &c.Code, &c.Name, &c.CustomerType, &c.Phone, &c.Email, &c.GSTIN,
		&c.GSTApplicable, &c.Status, &c.CreditLimit, &c.PaymentTermsDays, &c.DefaultCurrency, &c.Notes,
		&c.Version, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func (a *API) handleListCustomers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !requirePermission(w, r, p, "customers.view") {
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	customerType := strings.TrimSpace(r.URL.Query().Get("type"))
	limit := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			a.fail(w, r, invalid("limit", "OUT_OF_RANGE", "Limit must be between 1 and 100."))
			return
		}
		limit = n
	}

	var (
		cursorTime *time.Time
		cursorID   *string
	)
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		ct, cid, err := decodeCustomerCursor(raw)
		if err != nil {
			a.fail(w, r, invalid("cursor", "INVALID", "Cursor is invalid."))
			return
		}
		cursorTime, cursorID = &ct, &cid
	}

	rows, err := a.pool.Query(r.Context(), `
		SELECT `+customerColumns+`
		FROM customers
		WHERE tenant_id = $1
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR customer_type = $3)
		  AND ($4 = '' OR name ILIKE $4 ESCAPE '\' OR code ILIKE $4 ESCAPE '\'
		                OR COALESCE(phone,'') ILIKE $4 ESCAPE '\' OR COALESCE(gstin,'') ILIKE $4 ESCAPE '\')
		  AND ($5::timestamptz IS NULL OR (created_at, id) < ($5::timestamptz, $6::uuid))
		ORDER BY created_at DESC, id DESC
		LIMIT $7`,
		p.ActiveTenant.ID, status, customerType, likePattern(q), cursorTime, cursorID, limit+1)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()

	customers := []customer{}
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		customers = append(customers, c)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	meta := map[string]any{"limit": limit, "next_cursor": nil}
	if len(customers) > limit {
		last := customers[limit-1]
		customers = customers[:limit]
		meta["next_cursor"] = encodeCustomerCursor(last.CreatedAt, last.ID)
	}
	writeData(w, http.StatusOK, customers, meta)
}

type customerCreateRequest struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	CustomerType     string `json:"customer_type"`
	Phone            string `json:"phone"`
	Email            string `json:"email"`
	GSTIN            string `json:"gstin"`
	GSTApplicable    *bool  `json:"gst_applicable"`
	Status           string `json:"status"`
	CreditLimit      string `json:"credit_limit"`
	PaymentTermsDays int    `json:"payment_terms_days"`
	DefaultCurrency  string `json:"default_currency"`
	Notes            string `json:"notes"`
}

func (a *API) handleCreateCustomer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !requirePermission(w, r, p, "customers.create") {
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, metering.Records, 1); err != nil {
		a.fail(w, r, err)
		return
	}
	var req customerCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := normalizeCustomerInput(&req.Name, &req.CustomerType, &req.Status, &req.Email, &req.GSTIN, &req.CreditLimit, &req.PaymentTermsDays); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(strings.TrimSpace(req.Phone)) > 32 {
		a.fail(w, r, invalid("phone", "TOO_LONG", "Phone must be 32 characters or fewer."))
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	if len(req.Code) > 40 {
		a.fail(w, r, invalid("code", "TOO_LONG", "Customer code must be 40 characters or fewer."))
		return
	}
	gstApplicable := true
	if req.GSTApplicable != nil {
		gstApplicable = *req.GSTApplicable
	}
	if req.DefaultCurrency == "" {
		req.DefaultCurrency = p.ActiveTenant.Currency
	}
	if len(req.DefaultCurrency) != 3 {
		a.fail(w, r, invalid("default_currency", "INVALID", "Currency must be a 3-letter ISO code."))
		return
	}
	tenantID := p.ActiveTenant.ID

	var created customer
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := req.Code
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, tenantID, "customer", "CUS-", 5)
			if err != nil {
				return err
			}
			code = generated
		}
		err := tx.QueryRow(r.Context(), `
			INSERT INTO customers
				(tenant_id, code, name, customer_type, phone, email, gstin, gst_applicable, status,
				 credit_limit, payment_terms_days, default_currency, notes, created_by, updated_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$14)
			RETURNING `+customerColumns,
			tenantID, code, req.Name, req.CustomerType, nullIfEmpty(req.Phone), nullIfEmpty(req.Email),
			nullIfEmpty(req.GSTIN), gstApplicable, req.Status, nullIfEmpty(req.CreditLimit), req.PaymentTermsDays,
			req.DefaultCurrency, nullIfEmpty(req.Notes), p.User.ID,
		).Scan(&created.ID, &created.Code, &created.Name, &created.CustomerType, &created.Phone,
			&created.Email, &created.GSTIN, &created.GSTApplicable, &created.Status, &created.CreditLimit,
			&created.PaymentTermsDays, &created.DefaultCurrency, &created.Notes,
			&created.Version, &created.CreatedAt, &created.UpdatedAt)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'customer.created', 'customer', $2, $3)`,
			tenantID, created.ID, map[string]any{"customer_id": created.ID, "code": created.Code}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID:      &tenantID,
			ActorUserID:   &p.User.ID,
			Action:        "customer.created",
			EntityType:    "customer",
			EntityID:      &created.ID,
			After:         created,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A customer with this code already exists.",
				fieldError{Field: "code", Code: "DUPLICATE", Message: "A customer with this code already exists."})
			return
		}
		a.fail(w, r, err)
		return
	}

	warnings, _ := a.customerDuplicateWarnings(r, tenantID, created.ID, created.Name, created.Phone, created.GSTIN)
	writeData(w, http.StatusCreated, created, map[string]any{"warnings": warnings})
}

func (a *API) handleGetCustomer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !requirePermission(w, r, p, "customers.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	c, err := scanCustomer(a.pool.QueryRow(r.Context(), `
		SELECT `+customerColumns+` FROM customers WHERE tenant_id = $1 AND id = $2`,
		p.ActiveTenant.ID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, c, nil)
}

type customerUpdateRequest struct {
	Name             *string `json:"name"`
	CustomerType     *string `json:"customer_type"`
	Phone            *string `json:"phone"`
	Email            *string `json:"email"`
	GSTIN            *string `json:"gstin"`
	GSTApplicable    *bool   `json:"gst_applicable"`
	Status           *string `json:"status"`
	CreditLimit      *string `json:"credit_limit"`
	PaymentTermsDays *int    `json:"payment_terms_days"`
	Notes            *string `json:"notes"`
	Version          *int    `json:"version"`
}

func (a *API) handleUpdateCustomer(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	if !requirePermission(w, r, p, "customers.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req customerUpdateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}

	tenantID := p.ActiveTenant.ID
	var updated customer
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		before, err := scanCustomer(tx.QueryRow(r.Context(), `
			SELECT `+customerColumns+` FROM customers
			WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenantID, id))
		if err == pgx.ErrNoRows {
			return errNotFound
		}
		if err != nil {
			return err
		}

		version := before.Version
		if req.Version != nil {
			version = *req.Version
		} else if raw := r.Header.Get("If-Match"); raw != "" {
			raw = strings.Trim(raw, `"`)
			n, err := strconv.Atoi(raw)
			if err != nil {
				return invalid("version", "INVALID", "If-Match must contain the record version.")
			}
			version = n
		}
		if version != before.Version {
			return errVersionConflict
		}

		name := before.Name
		if req.Name != nil {
			name = *req.Name
		}
		customerType := before.CustomerType
		if req.CustomerType != nil {
			customerType = *req.CustomerType
		}
		status := before.Status
		if req.Status != nil {
			status = *req.Status
		}
		email := deref(req.Email, before.Email)
		gstin := deref(req.GSTIN, before.GSTIN)
		creditLimit := deref(req.CreditLimit, before.CreditLimit)
		terms := before.PaymentTermsDays
		if req.PaymentTermsDays != nil {
			terms = *req.PaymentTermsDays
		}
		phone := deref(req.Phone, before.Phone)
		notes := deref(req.Notes, before.Notes)
		gstApplicable := before.GSTApplicable
		if req.GSTApplicable != nil {
			gstApplicable = *req.GSTApplicable
		}

		if err := normalizeCustomerInput(&name, &customerType, &status, &email, &gstin, &creditLimit, &terms); err != nil {
			return err
		}
		if len(phone) > 32 {
			return invalid("phone", "TOO_LONG", "Phone must be 32 characters or fewer.")
		}

		err = tx.QueryRow(r.Context(), `
			UPDATE customers SET
				name = $3, customer_type = $4, phone = $5, email = $6, gstin = $7,
				gst_applicable = $8, status = $9, credit_limit = $10, payment_terms_days = $11,
				notes = $12, updated_by = $13, version = version + 1
			WHERE tenant_id = $1 AND id = $2 AND version = $14
			RETURNING `+customerColumns,
			tenantID, id, name, customerType, nullIfEmpty(phone), nullIfEmpty(email),
			nullIfEmpty(gstin), gstApplicable, status, nullIfEmpty(creditLimit), terms, nullIfEmpty(notes),
			p.User.ID, before.Version,
		).Scan(&updated.ID, &updated.Code, &updated.Name, &updated.CustomerType, &updated.Phone,
			&updated.Email, &updated.GSTIN, &updated.GSTApplicable, &updated.Status, &updated.CreditLimit,
			&updated.PaymentTermsDays, &updated.DefaultCurrency, &updated.Notes,
			&updated.Version, &updated.CreatedAt, &updated.UpdatedAt)
		if err == pgx.ErrNoRows {
			return errVersionConflict
		}
		if err != nil {
			return err
		}

		if _, err := tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'customer.updated', 'customer', $2, $3)`,
			tenantID, id, map[string]any{"customer_id": id}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID:      &tenantID,
			ActorUserID:   &p.User.ID,
			Action:        "customer.updated",
			EntityType:    "customer",
			EntityID:      &updated.ID,
			Before:        before,
			After:         updated,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, updated, map[string]any{"version": updated.Version})
}

func (a *API) customerDuplicateWarnings(r *http.Request, tenantID, excludeID, name string, phone, gstin *string) ([]map[string]any, error) {
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name,
		       CASE WHEN lower(name) = lower($2) THEN 'name'
		            WHEN $3::text IS NOT NULL AND phone = $3 THEN 'phone'
		            WHEN $4::text IS NOT NULL AND gstin = $4 THEN 'gstin'
		       END AS matched_on
		FROM customers
		WHERE tenant_id = $1 AND id <> $5::uuid AND (
			lower(name) = lower($2)
			OR ($3::text IS NOT NULL AND phone = $3)
			OR ($4::text IS NOT NULL AND gstin = $4))
		LIMIT 5`, tenantID, name, phone, gstin, excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id, code, n, matched string
		if err := rows.Scan(&id, &code, &n, &matched); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": n, "matched_on": matched})
	}
	return out, rows.Err()
}

func normalizeCustomerInput(name, customerType, status, email, gstin, creditLimit *string, terms *int) error {
	*name = strings.TrimSpace(*name)
	if *name == "" {
		return invalid("name", "REQUIRED", "Customer name is required.")
	}
	if len(*name) > 200 {
		return invalid("name", "TOO_LONG", "Customer name must be 200 characters or fewer.")
	}
	if len(*email) > 254 {
		return invalid("email", "TOO_LONG", "Email must be 254 characters or fewer.")
	}
	if len(*creditLimit) > 20 {
		return invalid("credit_limit", "TOO_LONG", "Credit limit is too large.")
	}
	if *customerType == "" {
		*customerType = "business"
	}
	if *customerType != "business" && *customerType != "person" {
		return invalid("customer_type", "INVALID", "Customer type must be business or person.")
	}
	if *status == "" {
		*status = "active"
	}
	if *status != "active" && *status != "inactive" {
		return invalid("status", "INVALID", "Status must be active or inactive.")
	}
	*email = strings.ToLower(strings.TrimSpace(*email))
	if *email != "" && !strings.Contains(*email, "@") {
		return invalid("email", "INVALID_FORMAT", "Enter a valid email address.")
	}
	*gstin = strings.ToUpper(strings.TrimSpace(*gstin))
	if *gstin != "" && !gstinPattern.MatchString(*gstin) {
		return invalid("gstin", "INVALID_FORMAT", "GSTIN must be a valid 15-character identifier.")
	}
	if *creditLimit != "" {
		v, err := strconv.ParseFloat(*creditLimit, 64)
		if err != nil || v < 0 {
			return invalid("credit_limit", "INVALID", "Credit limit must be a non-negative number.")
		}
	}
	if *terms < 0 || *terms > 3650 {
		return invalid("payment_terms_days", "OUT_OF_RANGE", "Payment terms must be between 0 and 3650 days.")
	}
	return nil
}

func deref(next *string, current *string) string {
	if next != nil {
		return *next
	}
	if current != nil {
		return *current
	}
	return ""
}

type customerCursor struct {
	CreatedAt time.Time `json:"t"`
	ID        string    `json:"id"`
}

func encodeCustomerCursor(t time.Time, id string) string {
	b, _ := json.Marshal(customerCursor{CreatedAt: t, ID: id})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCustomerCursor(raw string) (time.Time, string, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, "", err
	}
	var c customerCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return time.Time{}, "", err
	}
	if c.ID == "" || c.CreatedAt.IsZero() {
		return time.Time{}, "", errNotFound
	}
	return c.CreatedAt, c.ID, nil
}

func likePattern(q string) string {
	if q == "" {
		return ""
	}
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(q) + "%"
}

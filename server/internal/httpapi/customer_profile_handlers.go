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

type customerAddress struct {
	ID          string    `json:"id"`
	AddressType string    `json:"address_type"`
	Label       *string   `json:"label,omitempty"`
	Line1       string    `json:"line1"`
	Line2       *string   `json:"line2,omitempty"`
	City        *string   `json:"city,omitempty"`
	StateCode   *string   `json:"state_code,omitempty"`
	PostalCode  *string   `json:"postal_code,omitempty"`
	CountryCode string    `json:"country_code"`
	IsDefault   bool      `json:"is_default"`
	CreatedAt   time.Time `json:"created_at"`
}

type customerContact struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Designation *string   `json:"designation,omitempty"`
	Phone       *string   `json:"phone,omitempty"`
	Email       *string   `json:"email,omitempty"`
	IsPrimary   bool      `json:"is_primary"`
	Notes       *string   `json:"notes,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type customerCommunication struct {
	ID            string     `json:"id"`
	Channel       string     `json:"channel"`
	Direction     string     `json:"direction"`
	Subject       string     `json:"subject"`
	Body          string     `json:"body"`
	OccurredAt    time.Time  `json:"occurred_at"`
	FollowUpAt    *time.Time `json:"follow_up_at,omitempty"`
	FollowUpDone  bool       `json:"follow_up_done"`
	CreatedByName *string    `json:"created_by_name,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func (a *API) customerBelongsToTenant(r *http.Request, tenantID, customerID string) bool {
	var exists bool
	_ = a.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM customers WHERE tenant_id=$1 AND id=$2)`,
		tenantID, customerID).Scan(&exists)
	return exists
}

func (a *API) handleListCustomerAddresses(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.view") {
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil || !a.customerBelongsToTenant(r, p.ActiveTenant.ID, customerID) {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, address_type, label, line1, line2, city, state_code, postal_code, country_code,
		       is_default, created_at
		FROM customer_addresses WHERE tenant_id=$1 AND customer_id=$2
		ORDER BY is_default DESC, created_at`, p.ActiveTenant.ID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []customerAddress{}
	for rows.Next() {
		var item customerAddress
		if err := rows.Scan(&item.ID, &item.AddressType, &item.Label, &item.Line1, &item.Line2,
			&item.City, &item.StateCode, &item.PostalCode, &item.CountryCode, &item.IsDefault,
			&item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

type customerAddressRequest struct {
	AddressType string `json:"address_type"`
	Label       string `json:"label"`
	Line1       string `json:"line1"`
	Line2       string `json:"line2"`
	City        string `json:"city"`
	StateCode   string `json:"state_code"`
	PostalCode  string `json:"postal_code"`
	CountryCode string `json:"country_code"`
	IsDefault   bool   `json:"is_default"`
}

func validateAddressRequest(req *customerAddressRequest) error {
	req.Line1 = strings.TrimSpace(req.Line1)
	if req.Line1 == "" || len(req.Line1) > 255 {
		return invalid("line1", "REQUIRED", "Address line 1 is required (255 characters max).")
	}
	if req.AddressType == "" {
		req.AddressType = "billing"
	}
	switch req.AddressType {
	case "billing", "shipping", "other":
	default:
		return invalid("address_type", "INVALID", "Address type must be billing, shipping or other.")
	}
	if req.CountryCode == "" {
		req.CountryCode = "IN"
	}
	if len(req.CountryCode) != 2 {
		return invalid("country_code", "INVALID", "Country code must be two letters.")
	}
	return nil
}

func (a *API) handleCreateCustomerAddress(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, metering.MessagesMonthly, 1); err != nil {
		a.fail(w, r, err)
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil || !a.customerBelongsToTenant(r, p.ActiveTenant.ID, customerID) {
		a.fail(w, r, errNotFound)
		return
	}
	var req customerAddressRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateAddressRequest(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if req.IsDefault {
			if _, err := tx.Exec(r.Context(), `
				UPDATE customer_addresses SET is_default=false
				WHERE tenant_id=$1 AND customer_id=$2 AND address_type=$3`,
				tenantID, customerID, req.AddressType); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_addresses
				(tenant_id, customer_id, address_type, label, line1, line2, city, state_code,
				 postal_code, country_code, is_default)
			VALUES ($1,$2,$3,NULLIF($4,''),$5,NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),
			        NULLIF($9,''),$10,$11) RETURNING id`,
			tenantID, customerID, req.AddressType, req.Label, req.Line1, req.Line2, req.City,
			req.StateCode, req.PostalCode, req.CountryCode, req.IsDefault).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "customer.address_created", EntityType: "customer_address", EntityID: &id,
			After:         map[string]any{"customer_id": customerID, "address_type": req.AddressType},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteCustomerAddress(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	customerID, addressID := r.PathValue("id"), r.PathValue("addressID")
	if _, err := uuid.Parse(addressID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM customer_addresses WHERE tenant_id=$1 AND customer_id=$2 AND id=$3`,
		p.ActiveTenant.ID, customerID, addressID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleListCustomerContacts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.view") {
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil || !a.customerBelongsToTenant(r, p.ActiveTenant.ID, customerID) {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, designation, phone, email::text, is_primary, notes, created_at
		FROM customer_contacts WHERE tenant_id=$1 AND customer_id=$2
		ORDER BY is_primary DESC, created_at`, p.ActiveTenant.ID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []customerContact{}
	for rows.Next() {
		var item customerContact
		if err := rows.Scan(&item.ID, &item.Name, &item.Designation, &item.Phone, &item.Email,
			&item.IsPrimary, &item.Notes, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

type customerContactRequest struct {
	Name        string `json:"name"`
	Designation string `json:"designation"`
	Phone       string `json:"phone"`
	Email       string `json:"email"`
	IsPrimary   bool   `json:"is_primary"`
	Notes       string `json:"notes"`
}

func (a *API) handleCreateCustomerContact(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil || !a.customerBelongsToTenant(r, p.ActiveTenant.ID, customerID) {
		a.fail(w, r, errNotFound)
		return
	}
	var req customerContactRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.TrimSpace(req.Email)
	if req.Name == "" || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "OUT_OF_RANGE", "Contact name is required (160 characters max)."))
		return
	}
	if req.Email != "" && !strings.Contains(req.Email, "@") {
		a.fail(w, r, invalid("email", "INVALID_FORMAT", "Enter a valid email address."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if req.IsPrimary {
			if _, err := tx.Exec(r.Context(), `
				UPDATE customer_contacts SET is_primary=false
				WHERE tenant_id=$1 AND customer_id=$2`, tenantID, customerID); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_contacts
				(tenant_id, customer_id, name, designation, phone, email, is_primary, notes)
			VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,'')::citext,$7,NULLIF($8,''))
			RETURNING id`, tenantID, customerID, req.Name, req.Designation, req.Phone,
			req.Email, req.IsPrimary, req.Notes).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "customer.contact_created", EntityType: "customer_contact", EntityID: &id,
			After:         map[string]any{"customer_id": customerID, "name": req.Name},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteCustomerContact(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	customerID, contactID := r.PathValue("id"), r.PathValue("contactID")
	if _, err := uuid.Parse(contactID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM customer_contacts WHERE tenant_id=$1 AND customer_id=$2 AND id=$3`,
		p.ActiveTenant.ID, customerID, contactID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleListCustomerCommunications(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.view") {
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil || !a.customerBelongsToTenant(r, p.ActiveTenant.ID, customerID) {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT c.id, c.channel, c.direction, c.subject, c.body, c.occurred_at, c.follow_up_at,
		       c.follow_up_done, u.display_name, c.created_at
		FROM customer_communications c
		LEFT JOIN users u ON u.id = c.created_by
		WHERE c.tenant_id=$1 AND c.customer_id=$2
		ORDER BY c.occurred_at DESC, c.created_at DESC LIMIT 200`, p.ActiveTenant.ID, customerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []customerCommunication{}
	for rows.Next() {
		var item customerCommunication
		if err := rows.Scan(&item.ID, &item.Channel, &item.Direction, &item.Subject, &item.Body,
			&item.OccurredAt, &item.FollowUpAt, &item.FollowUpDone, &item.CreatedByName,
			&item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateCustomerCommunication(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	customerID := r.PathValue("id")
	if _, err := uuid.Parse(customerID); err != nil || !a.customerBelongsToTenant(r, p.ActiveTenant.ID, customerID) {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Channel    string `json:"channel"`
		Direction  string `json:"direction"`
		Subject    string `json:"subject"`
		Body       string `json:"body"`
		OccurredAt string `json:"occurred_at"`
		FollowUpAt string `json:"follow_up_at"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	switch req.Channel {
	case "email", "whatsapp", "call", "meeting", "note":
	default:
		a.fail(w, r, invalid("channel", "INVALID", "Channel must be email, whatsapp, call, meeting or note."))
		return
	}
	if req.Direction == "" {
		req.Direction = "outbound"
	}
	if req.Direction != "outbound" && req.Direction != "inbound" {
		a.fail(w, r, invalid("direction", "INVALID", "Direction must be outbound or inbound."))
		return
	}
	occurred := time.Now()
	if strings.TrimSpace(req.OccurredAt) != "" {
		date, err := parseDate(req.OccurredAt, "occurred_at")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		occurred = date
	}
	var followUp *time.Time
	if strings.TrimSpace(req.FollowUpAt) != "" {
		date, err := parseDate(req.FollowUpAt, "follow_up_at")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		followUp = &date
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_communications
				(tenant_id, customer_id, channel, direction, subject, body, occurred_at, follow_up_at, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			tenantID, customerID, req.Channel, req.Direction, strings.TrimSpace(req.Subject),
			strings.TrimSpace(req.Body), occurred, followUp, p.User.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "customer.communication_logged", EntityType: "customer_communication", EntityID: &id,
			After:         map[string]any{"customer_id": customerID, "channel": req.Channel},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateCustomerCommunication(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "customers.edit") {
		return
	}
	customerID, commID := r.PathValue("id"), r.PathValue("communicationID")
	if _, err := uuid.Parse(commID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		FollowUpDone *bool  `json:"follow_up_done"`
		FollowUpAt   string `json:"follow_up_at"`
		Body         string `json:"body"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	var occurred time.Time
	if err := a.pool.QueryRow(r.Context(), `
		SELECT occurred_at FROM customer_communications WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, commID).Scan(&occurred); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE customer_communications
		SET follow_up_done=COALESCE($4, follow_up_done),
		    follow_up_at=CASE WHEN $5='' THEN follow_up_at ELSE $5::date END,
		    body=CASE WHEN $6='' THEN body ELSE $6 END,
		    updated_at=now()
		WHERE tenant_id=$1 AND customer_id=$2 AND id=$3`,
		p.ActiveTenant.ID, customerID, commID, req.FollowUpDone, req.FollowUpAt, strings.TrimSpace(req.Body))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

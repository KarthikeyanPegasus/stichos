package httpapi

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

type invoiceTemplate struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Title       string    `json:"title"`
	ShowLogo    bool      `json:"show_logo"`
	ShowGSTIN   bool      `json:"show_gstin"`
	ShowBank    bool      `json:"show_bank"`
	Terms       *string   `json:"terms,omitempty"`
	Footer      *string   `json:"footer,omitempty"`
	AccentColor string    `json:"accent_color"`
	IsDefault   bool      `json:"is_default"`
	CreatedAt   time.Time `json:"created_at"`
}

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func (a *API) handleListInvoiceTemplates(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "billing.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, title, show_logo, show_gstin, show_bank, terms, footer, accent_color,
		       is_default, created_at
		FROM invoice_templates WHERE tenant_id=$1 ORDER BY is_default DESC, name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []invoiceTemplate{}
	for rows.Next() {
		var item invoiceTemplate
		if err := rows.Scan(&item.ID, &item.Name, &item.Title, &item.ShowLogo, &item.ShowGSTIN,
			&item.ShowBank, &item.Terms, &item.Footer, &item.AccentColor, &item.IsDefault,
			&item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateInvoiceTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		ShowLogo    *bool  `json:"show_logo"`
		ShowGSTIN   *bool  `json:"show_gstin"`
		ShowBank    *bool  `json:"show_bank"`
		Terms       string `json:"terms"`
		Footer      string `json:"footer"`
		AccentColor string `json:"accent_color"`
		IsDefault   bool   `json:"is_default"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		req.Title = "TAX INVOICE"
	}
	if len(req.Name) < 2 || len(req.Name) > 120 {
		a.fail(w, r, invalid("name", "OUT_OF_RANGE", "Template name must be 2–120 characters."))
		return
	}
	if req.AccentColor == "" {
		req.AccentColor = "#18364F"
	}
	if !hexColor.MatchString(req.AccentColor) {
		a.fail(w, r, invalid("accent_color", "INVALID", "Accent colour must be a #RRGGBB hex value."))
		return
	}
	showLogo, showGSTIN, showBank := true, true, true
	if req.ShowLogo != nil {
		showLogo = *req.ShowLogo
	}
	if req.ShowGSTIN != nil {
		showGSTIN = *req.ShowGSTIN
	}
	if req.ShowBank != nil {
		showBank = *req.ShowBank
	}
	tenantID := p.ActiveTenant.ID
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(r.Context(), `
			SELECT count(*) FROM invoice_templates WHERE tenant_id=$1`, tenantID).Scan(&count); err != nil {
			return err
		}
		isDefault := req.IsDefault || count == 0
		if isDefault {
			if _, err := tx.Exec(r.Context(), `
				UPDATE invoice_templates SET is_default=false WHERE tenant_id=$1`, tenantID); err != nil {
				return err
			}
		}
		return tx.QueryRow(r.Context(), `
			INSERT INTO invoice_templates
				(tenant_id, name, title, show_logo, show_gstin, show_bank, terms, footer, accent_color, is_default, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),NULLIF($8,''),$9,$10,$11) RETURNING id`,
			tenantID, req.Name, req.Title, showLogo, showGSTIN, showBank, req.Terms, req.Footer,
			req.AccentColor, isDefault, p.User.ID).Scan(&id)
	})
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			a.fail(w, r, invalid("name", "EXISTS", "A template with this name already exists."))
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleSetDefaultInvoiceTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tenantID := p.ActiveTenant.ID
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE invoice_templates SET is_default=false WHERE tenant_id=$1`, tenantID); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `
			UPDATE invoice_templates SET is_default=true, updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "default"}, nil)
}

func (a *API) handleDeleteInvoiceTemplate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var isDefault bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT is_default FROM invoice_templates WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id).Scan(&isDefault); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	if isDefault {
		writeError(w, r, http.StatusConflict, "DEFAULT_TEMPLATE", "Set another template as default before deleting this one.")
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		DELETE FROM invoice_templates WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

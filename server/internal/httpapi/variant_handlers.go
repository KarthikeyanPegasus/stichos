package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

type productVariant struct {
	ID          string         `json:"id"`
	ProductID   string         `json:"product_id"`
	VariantCode string         `json:"variant_code"`
	Size        *string        `json:"size,omitempty"`
	Color       *string        `json:"color,omitempty"`
	Attributes  map[string]any `json:"attributes"`
	Barcode     *string        `json:"barcode,omitempty"`
	Status      string         `json:"status"`
}

func (a *API) loadVariantCombination(r *http.Request, tenantID, productID, size, color string) (string, error) {
	var id string
	err := a.pool.QueryRow(r.Context(), `
		SELECT id FROM product_variants
		WHERE tenant_id=$1 AND product_id=$2 AND COALESCE(size,'')=$3 AND COALESCE(color,'')=$4`,
		tenantID, productID, size, color).Scan(&id)
	return id, err
}

func (a *API) handleListProductVariants(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.view") {
		return
	}
	productID := r.PathValue("id")
	if _, err := uuid.Parse(productID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, product_id, variant_code, size, color, attributes, barcode, status
		FROM product_variants WHERE tenant_id=$1 AND product_id=$2 ORDER BY variant_code`,
		p.ActiveTenant.ID, productID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []productVariant{}
	for rows.Next() {
		var v productVariant
		var attrs []byte
		if err := rows.Scan(&v.ID, &v.ProductID, &v.VariantCode, &v.Size, &v.Color, &attrs, &v.Barcode, &v.Status); err != nil {
			a.fail(w, r, err)
			return
		}
		_ = json.Unmarshal(attrs, &v.Attributes)
		if v.Attributes == nil {
			v.Attributes = map[string]any{}
		}
		out = append(out, v)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateProductVariant(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.create") {
		return
	}
	productID := r.PathValue("id")
	if _, err := uuid.Parse(productID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		VariantCode string         `json:"variant_code"`
		Size        string         `json:"size"`
		Color       string         `json:"color"`
		Attributes  map[string]any `json:"attributes"`
		Barcode     string         `json:"barcode"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.VariantCode = strings.ToUpper(strings.TrimSpace(req.VariantCode))
	if req.VariantCode == "" {
		a.fail(w, r, invalid("variant_code", "REQUIRED", "Variant code is required."))
		return
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM products WHERE tenant_id=$1 AND id=$2)`,
		tenantID, productID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, invalid("product_id", "NOT_FOUND", "Product was not found."))
		return
	}
	if id, err := a.loadVariantCombination(r, tenantID, productID, strings.TrimSpace(req.Size), strings.TrimSpace(req.Color)); err == nil && id != "" {
		a.fail(w, r, invalid("variant", "DUPLICATE_COMBINATION", "This size/colour combination already exists."))
		return
	}
	attrs, _ := json.Marshal(req.Attributes)
	if req.Attributes == nil {
		attrs = []byte("{}")
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO product_variants
			(tenant_id, product_id, variant_code, size, color, attributes, barcode)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,NULLIF($7,'')) RETURNING id`,
		tenantID, productID, req.VariantCode, strings.TrimSpace(req.Size), strings.TrimSpace(req.Color),
		attrs, strings.TrimSpace(req.Barcode)).Scan(&id); err != nil {
		if strings.Contains(err.Error(), "23505") {
			a.fail(w, r, invalid("variant", "DUPLICATE_VARIANT", "Variant code or combination already exists."))
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleUpdateProductVariant(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Size       string         `json:"size"`
		Color      string         `json:"color"`
		Attributes map[string]any `json:"attributes"`
		Barcode    string         `json:"barcode"`
		Status     string         `json:"status"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "inactive" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be active or inactive."))
		return
	}
	attrs, _ := json.Marshal(req.Attributes)
	if req.Attributes == nil {
		attrs = []byte("{}")
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE product_variants SET size=NULLIF($3,''), color=NULLIF($4,''),
		       attributes=$5, barcode=NULLIF($6,''), status=$7
		WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id, strings.TrimSpace(req.Size), strings.TrimSpace(req.Color),
		attrs, strings.TrimSpace(req.Barcode), req.Status)
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			a.fail(w, r, invalid("variant", "DUPLICATE_COMBINATION", "This size/colour combination already exists."))
			return
		}
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleDeleteProductVariant(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.delete") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM product_variants WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id)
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

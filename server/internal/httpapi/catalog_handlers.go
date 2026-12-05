package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/metering"
	"github.com/sewio/sewio/internal/numbering"
)

// ---------------------------------------------------------------------------
// Units and categories
// ---------------------------------------------------------------------------

type uom struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Dimension string `json:"dimension"`
	IsBase    bool   `json:"is_base"`
	Precision int    `json:"precision"`
}

func (a *API) handleListUnits(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, dimension, is_base, precision
		FROM units_of_measure WHERE tenant_id = $1 ORDER BY code`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []uom{}
	for rows.Next() {
		var u uom
		if err := rows.Scan(&u.ID, &u.Code, &u.Name, &u.Dimension, &u.IsBase, &u.Precision); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, u)
	}
	writeData(w, http.StatusOK, out, nil)
}

type uomRequest struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Dimension string `json:"dimension"`
	Precision int    `json:"precision"`
}

func (a *API) handleCreateUnit(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req uomRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || len(req.Code) > 20 || req.Name == "" || len(req.Name) > 80 {
		a.fail(w, r, invalid("unit", "REQUIRED", "Unit code (20 chars) and name (80 chars) are required."))
		return
	}
	if req.Dimension == "" {
		req.Dimension = "count"
	}
	if req.Precision == 0 {
		req.Precision = 3
	}
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO units_of_measure (tenant_id, code, name, dimension, precision)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			p.ActiveTenant.ID, req.Code, req.Name, req.Dimension, req.Precision).Scan(&id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "unit.created", EntityType: "unit", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A unit with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

type category struct {
	ID       string  `json:"id"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id,omitempty"`
	Status   string  `json:"status"`
}

func (a *API) listCategories(w http.ResponseWriter, r *http.Request, p identity.Principal, table string) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, parent_id, status FROM `+table+`
		WHERE tenant_id = $1 ORDER BY name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []category{}
	for rows.Next() {
		var c category
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.ParentID, &c.Status); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, c)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) createCategory(w http.ResponseWriter, r *http.Request, p identity.Principal, table string) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.create") {
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, metering.Records, 1); err != nil {
		a.fail(w, r, err)
		return
	}
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" || len(req.Code) > 40 || len(req.Name) > 120 {
		a.fail(w, r, invalid("category", "REQUIRED", "Category code and name are required."))
		return
	}
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO `+table+` (tenant_id, code, name) VALUES ($1,$2,$3) RETURNING id`,
		p.ActiveTenant.ID, req.Code, req.Name).Scan(&id)
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A category with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

// ---------------------------------------------------------------------------
// Products and variants
// ---------------------------------------------------------------------------

type product struct {
	ID                string    `json:"id"`
	SKU               string    `json:"sku"`
	Name              string    `json:"name"`
	CategoryID        *string   `json:"category_id,omitempty"`
	ProductType       string    `json:"product_type"`
	Description       *string   `json:"description,omitempty"`
	BaseUnitID        *string   `json:"base_unit_id,omitempty"`
	Status            string    `json:"status"`
	DefaultSaleRate   *string   `json:"default_sale_rate,omitempty"`
	DefaultTaxRate    string    `json:"default_tax_rate"`
	ImageAttachmentID *string   `json:"image_attachment_id,omitempty"`
	StockStatus       string    `json:"stock_status"`
	LeadTimeDays      *int      `json:"lead_time_days,omitempty"`
	Version           int       `json:"version"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

const productColumns = `
	id, sku, name, category_id, product_type, description, base_unit_id, status,
	default_sale_rate::text, default_tax_rate::text, image_attachment_id, stock_status, lead_time_days,
	version, created_at, updated_at`

type productRecord struct {
	ID                string
	SKU               string
	Name              string
	CategoryID        *string
	ProductType       string
	Description       *string
	BaseUnitID        *string
	Status            string
	DefaultSaleRate   *string
	DefaultTaxRate    string
	ImageAttachmentID *string
	StockStatus       string
	LeadTimeDays      *int
	Version           int
	CreatedAt         time.Time
	UpdatedAt         time.Time
	Attributes        []byte
}

func (p productRecord) view() product {
	return product{p.ID, p.SKU, p.Name, p.CategoryID, p.ProductType, p.Description, p.BaseUnitID,
		p.Status, p.DefaultSaleRate, p.DefaultTaxRate, p.ImageAttachmentID, p.StockStatus,
		p.LeadTimeDays, p.Version, p.CreatedAt, p.UpdatedAt}
}

func scanProduct(row rowScanner) (productRecord, error) {
	var p productRecord
	err := row.Scan(&p.ID, &p.SKU, &p.Name, &p.CategoryID, &p.ProductType, &p.Description,
		&p.BaseUnitID, &p.Status, &p.DefaultSaleRate, &p.DefaultTaxRate, &p.ImageAttachmentID,
		&p.StockStatus, &p.LeadTimeDays, &p.Version, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (a *API) handleListProducts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.view") {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT `+productColumns+` FROM products
		WHERE tenant_id = $1 AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR name ILIKE $3 ESCAPE '\' OR sku ILIKE $3 ESCAPE '\')
		ORDER BY name LIMIT 200`, p.ActiveTenant.ID, status, likePattern(q))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []product{}
	for rows.Next() {
		rec, err := scanProduct(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, rec.view())
	}
	writeData(w, http.StatusOK, out, nil)
}

type productRequest struct {
	SKU               string `json:"sku"`
	Name              string `json:"name"`
	CategoryID        string `json:"category_id"`
	ProductType       string `json:"product_type"`
	Description       string `json:"description"`
	BaseUnitID        string `json:"base_unit_id"`
	Status            string `json:"status"`
	DefaultSaleRate   string `json:"default_sale_rate"`
	DefaultTaxRate    string `json:"default_tax_rate"`
	ImageAttachmentID string `json:"image_attachment_id"`
	StockStatus       string `json:"stock_status"`
	LeadTimeDays      string `json:"lead_time_days"`
}

func validateProduct(req *productRequest) error {
	req.SKU = strings.ToUpper(strings.TrimSpace(req.SKU))
	req.Name = strings.TrimSpace(req.Name)
	req.ImageAttachmentID = strings.TrimSpace(req.ImageAttachmentID)
	if req.SKU == "" || len(req.SKU) > 60 || req.Name == "" || len(req.Name) > 200 {
		return invalid("product", "REQUIRED", "SKU (60 chars) and name (200 chars) are required.")
	}
	if req.ProductType == "" {
		req.ProductType = "goods"
	}
	if req.ProductType != "goods" && req.ProductType != "service" {
		return invalid("product_type", "INVALID", "Product type must be goods or service.")
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "inactive" {
		return invalid("status", "INVALID", "Status must be active or inactive.")
	}
	if req.DefaultSaleRate != "" {
		d, err := parseDecimal(req.DefaultSaleRate, "default_sale_rate", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
		if err != nil {
			return err
		}
		req.DefaultSaleRate = d.StringFixed(4)
	}
	if req.DefaultTaxRate == "" {
		req.DefaultTaxRate = "0"
	}
	if _, err := parseDecimal(req.DefaultTaxRate, "default_tax_rate", decimal.Zero, decimal.NewFromInt(100), true); err != nil {
		return err
	}
	if req.StockStatus == "" {
		req.StockStatus = "made_to_order"
	}
	switch req.StockStatus {
	case "in_stock", "made_to_order", "out_of_stock":
	default:
		return invalid("stock_status", "INVALID", "Choose in stock, made to order or out of stock.")
	}
	req.LeadTimeDays = strings.TrimSpace(req.LeadTimeDays)
	if req.LeadTimeDays != "" {
		days, err := strconv.Atoi(req.LeadTimeDays)
		if err != nil || days < 0 || days > 365 {
			return invalid("lead_time_days", "OUT_OF_RANGE", "Lead time must be between 0 and 365 days.")
		}
	}
	return nil
}

func (a *API) handleCreateProduct(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.create") {
		return
	}
	var req productRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateProduct(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.validateImageAttachment(r.Context(), p.ActiveTenant.ID, req.ImageAttachmentID); err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO products
			(tenant_id, sku, name, category_id, product_type, description, base_unit_id, status,
			 default_sale_rate, default_tax_rate, image_attachment_id, stock_status, lead_time_days, created_by)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,NULLIF($7,'')::uuid,$8,$9,$10,NULLIF($11,'')::uuid,$12,NULLIF($13,'')::int,$14)
		RETURNING id`,
		p.ActiveTenant.ID, req.SKU, req.Name, req.CategoryID, req.ProductType, nullIfEmpty(req.Description),
		req.BaseUnitID, req.Status, nullIfEmpty(req.DefaultSaleRate), req.DefaultTaxRate,
		req.ImageAttachmentID, req.StockStatus, req.LeadTimeDays, p.User.ID).Scan(&id)
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_SKU", "A product with this SKU already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	rec, err := scanProduct(a.pool.QueryRow(r.Context(), `
		SELECT `+productColumns+` FROM products WHERE tenant_id = $1 AND id = $2`, p.ActiveTenant.ID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, rec.view(), nil)
}

func (a *API) handleGetProduct(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rec, err := scanProduct(a.pool.QueryRow(r.Context(), `
		SELECT `+productColumns+` FROM products WHERE tenant_id = $1 AND id = $2`, p.ActiveTenant.ID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rec.view(), nil)
}

func (a *API) handleUpdateProduct(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "products.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req productRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateProduct(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.validateImageAttachment(r.Context(), p.ActiveTenant.ID, req.ImageAttachmentID); err != nil {
		a.fail(w, r, err)
		return
	}
	var rec productRecord
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		rec, err = scanProduct(tx.QueryRow(r.Context(), `
			UPDATE products SET sku=$3,name=$4,category_id=NULLIF($5,'')::uuid,product_type=$6,
			 description=$7,base_unit_id=NULLIF($8,'')::uuid,status=$9,default_sale_rate=$10,
			 default_tax_rate=$11,image_attachment_id=NULLIF($12,'')::uuid,
			 stock_status=$13,lead_time_days=NULLIF($14,'')::int,version=version+1
			WHERE tenant_id=$1 AND id=$2
			RETURNING `+productColumns,
			p.ActiveTenant.ID, id, req.SKU, req.Name, req.CategoryID, req.ProductType,
			nullIfEmpty(req.Description), req.BaseUnitID, req.Status, nullIfEmpty(req.DefaultSaleRate),
			req.DefaultTaxRate, req.ImageAttachmentID, req.StockStatus, req.LeadTimeDays))
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "product.updated", EntityType: "product", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_SKU", "A product with this SKU already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rec.view(), nil)
}

// ---------------------------------------------------------------------------
// Materials
// ---------------------------------------------------------------------------

type material struct {
	ID              string  `json:"id"`
	Code            string  `json:"code"`
	Name            string  `json:"name"`
	CategoryID      *string `json:"category_id,omitempty"`
	BaseUnitID      *string `json:"base_unit_id,omitempty"`
	TrackingMode    string  `json:"tracking_mode"`
	ReorderLevel    string  `json:"reorder_level"`
	ReorderQuantity string  `json:"reorder_quantity"`
	StandardCost    string  `json:"standard_cost"`
	Status          string  `json:"status"`
	Version         int     `json:"version"`
}

const materialColumns = `
	id, code, name, category_id, base_unit_id, tracking_mode,
	reorder_level::text, reorder_quantity::text, standard_cost::text, status, version`

func scanMaterial(row rowScanner) (material, error) {
	var m material
	err := row.Scan(&m.ID, &m.Code, &m.Name, &m.CategoryID, &m.BaseUnitID, &m.TrackingMode,
		&m.ReorderLevel, &m.ReorderQuantity, &m.StandardCost, &m.Status, &m.Version)
	return m, err
}

func (a *API) handleListMaterials(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.view") {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT `+materialColumns+` FROM materials
		WHERE tenant_id = $1 AND ($2 = '' OR name ILIKE $2 ESCAPE '\' OR code ILIKE $2 ESCAPE '\')
		ORDER BY name LIMIT 200`, p.ActiveTenant.ID, likePattern(q))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []material{}
	for rows.Next() {
		m, err := scanMaterial(rows)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, m)
	}
	writeData(w, http.StatusOK, out, nil)
}

type materialRequest struct {
	Code            string `json:"code"`
	Name            string `json:"name"`
	CategoryID      string `json:"category_id"`
	BaseUnitID      string `json:"base_unit_id"`
	TrackingMode    string `json:"tracking_mode"`
	ReorderLevel    string `json:"reorder_level"`
	ReorderQuantity string `json:"reorder_quantity"`
	StandardCost    string `json:"standard_cost"`
	Status          string `json:"status"`
}

func validateMaterial(req *materialRequest) error {
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || len(req.Code) > 60 || req.Name == "" || len(req.Name) > 200 {
		return invalid("material", "REQUIRED", "Material code (60 chars) and name (200 chars) are required.")
	}
	if req.TrackingMode == "" {
		req.TrackingMode = "none"
	}
	if req.TrackingMode != "none" && req.TrackingMode != "lot" {
		return invalid("tracking_mode", "INVALID", "Tracking mode must be none or lot.")
	}
	if req.Status == "" {
		req.Status = "active"
	}
	for _, f := range []struct {
		name string
		val  *string
		zero bool
	}{
		{"reorder_level", &req.ReorderLevel, true},
		{"reorder_quantity", &req.ReorderQuantity, true},
		{"standard_cost", &req.StandardCost, true},
	} {
		if *f.val == "" {
			*f.val = "0"
		}
		if _, err := parseDecimal(*f.val, f.name, decimal.Zero, decimal.NewFromInt(1_000_000_000_000), f.zero); err != nil {
			return err
		}
	}
	return nil
}

func (a *API) handleCreateMaterial(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.create") {
		return
	}
	if err := a.checkUsageEntitlement(r.Context(), p.ActiveTenant.ID, metering.Records, 1); err != nil {
		a.fail(w, r, err)
		return
	}
	var req materialRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateMaterial(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO materials
			(tenant_id, code, name, category_id, base_unit_id, tracking_mode,
			 reorder_level, reorder_quantity, standard_cost, status, created_by)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$11)
		RETURNING id`,
		p.ActiveTenant.ID, req.Code, req.Name, req.CategoryID, req.BaseUnitID, req.TrackingMode,
		req.ReorderLevel, req.ReorderQuantity, req.StandardCost, req.Status, p.User.ID).Scan(&id)
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A material with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	m, err := scanMaterial(a.pool.QueryRow(r.Context(), `
		SELECT `+materialColumns+` FROM materials WHERE tenant_id = $1 AND id = $2`, p.ActiveTenant.ID, id))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, m, nil)
}

func (a *API) handleGetMaterial(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.view") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	m, err := scanMaterial(a.pool.QueryRow(r.Context(), `
		SELECT `+materialColumns+` FROM materials WHERE tenant_id = $1 AND id = $2`, p.ActiveTenant.ID, id))
	if err == pgx.ErrNoRows {
		a.fail(w, r, errNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, m, nil)
}

func (a *API) handleUpdateMaterial(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "materials.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req materialRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateMaterial(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	var m material
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		m, err = scanMaterial(tx.QueryRow(r.Context(), `
			UPDATE materials SET code=$3,name=$4,category_id=NULLIF($5,'')::uuid,
			 base_unit_id=NULLIF($6,'')::uuid,tracking_mode=$7,reorder_level=$8,
			 reorder_quantity=$9,standard_cost=$10,status=$11,version=version+1
			WHERE tenant_id=$1 AND id=$2
			RETURNING `+materialColumns,
			p.ActiveTenant.ID, id, req.Code, req.Name, req.CategoryID, req.BaseUnitID,
			req.TrackingMode, req.ReorderLevel, req.ReorderQuantity, req.StandardCost, req.Status))
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &p.ActiveTenant.ID, ActorUserID: &p.User.ID,
			Action: "material.updated", EntityType: "material", EntityID: &id, After: req,
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A material with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, m, nil)
}

// ---------------------------------------------------------------------------
// Warehouses
// ---------------------------------------------------------------------------

type warehouse struct {
	ID         string  `json:"id"`
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	LocationID *string `json:"location_id,omitempty"`
	Status     string  `json:"status"`
}

func (a *API) handleListWarehouses(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, code, name, location_id, status FROM warehouses
		WHERE tenant_id = $1 ORDER BY name`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []warehouse{}
	for rows.Next() {
		var wh warehouse
		if err := rows.Scan(&wh.ID, &wh.Code, &wh.Name, &wh.LocationID, &wh.Status); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, wh)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateWarehouse(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "inventory.create") {
		return
	}
	var req struct {
		Code       string `json:"code"`
		Name       string `json:"name"`
		LocationID string `json:"location_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "REQUIRED", "Warehouse name is required."))
		return
	}
	var id string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		code := req.Code
		if code == "" {
			generated, err := numbering.Next(r.Context(), tx, p.ActiveTenant.ID, "warehouse", "WH-", 3)
			if err != nil {
				return err
			}
			code = generated
		}
		return tx.QueryRow(r.Context(), `
			INSERT INTO warehouses (tenant_id, code, name, location_id)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid) RETURNING id`,
			p.ActiveTenant.ID, code, req.Name, req.LocationID).Scan(&id)
	})
	if err != nil {
		if identity.IsUniqueViolation(err) {
			writeError(w, r, http.StatusConflict, "DUPLICATE_CODE", "A warehouse with this code already exists.")
			return
		}
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id}, nil)
}

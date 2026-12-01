package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

var (
	colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

type storefrontSection struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type storefrontSettings struct {
	Enabled          bool                `json:"enabled"`
	OrderingEnabled  bool                `json:"ordering_enabled"`
	Headline         string              `json:"headline"`
	Subheadline      string              `json:"subheadline"`
	About            string              `json:"about"`
	ContactEmail     string              `json:"contact_email"`
	ContactPhone     string              `json:"contact_phone"`
	FooterNote       string              `json:"footer_note"`
	AccentColor      string              `json:"accent_color"`
	BackgroundColor  string              `json:"background_color"`
	SurfaceColor     string              `json:"surface_color"`
	TextColor        string              `json:"text_color"`
	FontFamily       string              `json:"font_family"`
	CornerRadius     int                 `json:"corner_radius"`
	MinOrderValue    string              `json:"min_order_value"`
	LeadTimeDays     int                 `json:"lead_time_days"`
	Sections         []storefrontSection `json:"sections"`
	LogoAttachmentID string              `json:"logo_attachment_id"`
	HeroAttachmentID string              `json:"hero_attachment_id"`
	Gallery          []string            `json:"gallery"`
}

func defaultStorefrontSettings() storefrontSettings {
	return storefrontSettings{
		Enabled:         false,
		OrderingEnabled: true,
		Headline:        "Order from our mill",
		Subheadline:     "Browse the catalogue and send your order directly to our team.",
		AccentColor:     "#0071e3",
		BackgroundColor: "#f5f5f7",
		SurfaceColor:    "#ffffff",
		TextColor:       "#1d1d1f",
		FontFamily:      "system",
		CornerRadius:    14,
		MinOrderValue:   "0",
		LeadTimeDays:    7,
		Sections:        []storefrontSection{},
		Gallery:         []string{},
	}
}

// validateStorefrontImage ensures an attachment belongs to the tenant and is an image.
func (a *API) validateStorefrontImage(ctx context.Context, tenantID, attachmentID string) error {
	if attachmentID == "" {
		return nil
	}
	if _, err := uuid.Parse(attachmentID); err != nil {
		return invalid("media", "INVALID", "Choose a valid image upload.")
	}
	var mimeType string
	err := a.pool.QueryRow(ctx, `
		SELECT mime_type FROM attachments WHERE tenant_id = $1 AND id = $2`,
		tenantID, attachmentID).Scan(&mimeType)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("media", "NOT_FOUND", "That image could not be found.")
	}
	if err != nil {
		return err
	}
	if !safeInlineImage(mimeType) {
		return invalid("media", "INVALID", "Use a PNG, JPEG, GIF, WebP or AVIF image on the storefront.")
	}
	return nil
}

func (a *API) handleGetStorefrontSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	settings := defaultStorefrontSettings()
	var sections, gallery []byte
	var minOrder string
	businessName := p.ActiveTenant.DisplayName
	_ = a.pool.QueryRow(r.Context(), `
		SELECT business_name FROM tenant_business_profiles WHERE tenant_id = $1`,
		p.ActiveTenant.ID).Scan(&businessName)
	err := a.pool.QueryRow(r.Context(), `
		SELECT enabled, ordering_enabled, headline, COALESCE(subheadline,''), COALESCE(about,''),
		       COALESCE(contact_email::text,''), COALESCE(contact_phone,''), COALESCE(footer_note,''),
		       accent_color, background_color, surface_color, text_color, font_family,
		       corner_radius, min_order_value::text, lead_time_days, sections,
		       COALESCE(logo_attachment_id::text,''), COALESCE(hero_attachment_id::text,''), gallery
		FROM tenant_storefronts WHERE tenant_id = $1`, p.ActiveTenant.ID).Scan(
		&settings.Enabled, &settings.OrderingEnabled, &settings.Headline, &settings.Subheadline,
		&settings.About, &settings.ContactEmail, &settings.ContactPhone, &settings.FooterNote,
		&settings.AccentColor, &settings.BackgroundColor, &settings.SurfaceColor, &settings.TextColor,
		&settings.FontFamily, &settings.CornerRadius, &minOrder, &settings.LeadTimeDays, &sections,
		&settings.LogoAttachmentID, &settings.HeroAttachmentID, &gallery)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		a.fail(w, r, err)
		return
	}
	if err == nil {
		settings.MinOrderValue = minOrder
		if len(sections) > 0 {
			_ = json.Unmarshal(sections, &settings.Sections)
		}
		if len(gallery) > 0 {
			_ = json.Unmarshal(gallery, &settings.Gallery)
		}
	}
	if settings.Sections == nil {
		settings.Sections = []storefrontSection{}
	}
	if settings.Gallery == nil {
		settings.Gallery = []string{}
	}
	writeData(w, http.StatusOK, map[string]any{
		"slug":            p.ActiveTenant.Slug,
		"storefront_path": "/" + p.ActiveTenant.Slug,
		"business_name":   businessName,
		"settings":        settings,
		"published_at":    nil,
	}, nil)
}

func (a *API) handleUpdateStorefrontSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req storefrontSettings
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := validateStorefrontSettings(&req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.LogoAttachmentID = strings.TrimSpace(req.LogoAttachmentID)
	req.HeroAttachmentID = strings.TrimSpace(req.HeroAttachmentID)
	seenGallery := map[string]bool{}
	gallery := make([]string, 0, len(req.Gallery))
	for _, id := range req.Gallery {
		id = strings.TrimSpace(id)
		if id == "" || seenGallery[id] {
			continue
		}
		seenGallery[id] = true
		gallery = append(gallery, id)
	}
	if len(gallery) > 8 {
		a.fail(w, r, invalid("gallery", "OUT_OF_RANGE", "Add at most 8 gallery images."))
		return
	}
	req.Gallery = gallery
	for _, id := range append([]string{req.LogoAttachmentID, req.HeroAttachmentID}, gallery...) {
		if err := a.validateStorefrontImage(r.Context(), p.ActiveTenant.ID, id); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	minOrder, err := decimal.NewFromString(strings.TrimSpace(req.MinOrderValue))
	if err != nil || minOrder.IsNegative() {
		a.fail(w, r, invalid("min_order_value", "INVALID", "Minimum order value must be zero or a positive amount."))
		return
	}
	sections := req.Sections
	if sections == nil {
		sections = []storefrontSection{}
	}
	sectionsJSON, err := json.Marshal(sections)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	galleryJSON, err := json.Marshal(req.Gallery)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_, err = a.pool.Exec(r.Context(), `
		INSERT INTO tenant_storefronts
			(tenant_id, enabled, ordering_enabled, headline, subheadline, about, contact_email, contact_phone,
			 footer_note, accent_color, background_color, surface_color, text_color, font_family,
			 corner_radius, min_order_value, lead_time_days, sections,
			 logo_attachment_id, hero_attachment_id, gallery)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::citext,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18::jsonb,
		        NULLIF($19,'')::uuid,NULLIF($20,'')::uuid,$21::jsonb)
		ON CONFLICT (tenant_id) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			ordering_enabled = EXCLUDED.ordering_enabled,
			headline = EXCLUDED.headline,
			subheadline = EXCLUDED.subheadline,
			about = EXCLUDED.about,
			contact_email = EXCLUDED.contact_email,
			contact_phone = EXCLUDED.contact_phone,
			footer_note = EXCLUDED.footer_note,
			accent_color = EXCLUDED.accent_color,
			background_color = EXCLUDED.background_color,
			surface_color = EXCLUDED.surface_color,
			text_color = EXCLUDED.text_color,
			font_family = EXCLUDED.font_family,
			corner_radius = EXCLUDED.corner_radius,
			min_order_value = EXCLUDED.min_order_value,
			lead_time_days = EXCLUDED.lead_time_days,
			sections = EXCLUDED.sections,
			logo_attachment_id = EXCLUDED.logo_attachment_id,
			hero_attachment_id = EXCLUDED.hero_attachment_id,
			gallery = EXCLUDED.gallery,
			updated_at = now()`,
		p.ActiveTenant.ID, req.Enabled, req.OrderingEnabled, req.Headline, req.Subheadline, req.About,
		req.ContactEmail, req.ContactPhone, req.FooterNote, req.AccentColor, req.BackgroundColor,
		req.SurfaceColor, req.TextColor, req.FontFamily, req.CornerRadius, minOrder.StringFixed(4),
		req.LeadTimeDays, string(sectionsJSON), req.LogoAttachmentID, req.HeroAttachmentID, string(galleryJSON))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	req.MinOrderValue = minOrder.StringFixed(2)
	businessName := p.ActiveTenant.DisplayName
	_ = a.pool.QueryRow(r.Context(), `
		SELECT business_name FROM tenant_business_profiles WHERE tenant_id = $1`,
		p.ActiveTenant.ID).Scan(&businessName)
	writeData(w, http.StatusOK, map[string]any{
		"slug":            p.ActiveTenant.Slug,
		"storefront_path": "/" + p.ActiveTenant.Slug,
		"business_name":   businessName,
		"settings":        req,
	}, nil)
}

func validateStorefrontSettings(req *storefrontSettings) error {
	req.Headline = strings.TrimSpace(req.Headline)
	req.Subheadline = strings.TrimSpace(req.Subheadline)
	req.About = strings.TrimSpace(req.About)
	req.ContactEmail = strings.TrimSpace(req.ContactEmail)
	req.ContactPhone = strings.TrimSpace(req.ContactPhone)
	req.FooterNote = strings.TrimSpace(req.FooterNote)
	if req.Headline == "" || len(req.Headline) > 160 {
		return invalid("headline", "REQUIRED", "Add a headline of 160 characters or fewer.")
	}
	if len(req.Subheadline) > 300 {
		return invalid("subheadline", "TOO_LONG", "Subheadline must be 300 characters or fewer.")
	}
	if len(req.About) > 2000 || len(req.FooterNote) > 300 {
		return invalid("about", "TOO_LONG", "About and footer copy must be shorter.")
	}
	if req.ContactEmail != "" && (!emailPattern.MatchString(req.ContactEmail) || len(req.ContactEmail) > 200) {
		return invalid("contact_email", "INVALID", "Enter a valid contact email.")
	}
	if len(req.ContactPhone) > 32 {
		return invalid("contact_phone", "TOO_LONG", "Phone number is too long.")
	}
	for _, field := range []struct {
		name  string
		value string
	}{
		{"accent_color", req.AccentColor},
		{"background_color", req.BackgroundColor},
		{"surface_color", req.SurfaceColor},
		{"text_color", req.TextColor},
	} {
		if !colorPattern.MatchString(field.value) {
			return invalid(field.name, "INVALID", "Colours must use six-digit hex, for example #0071e3.")
		}
	}
	switch req.FontFamily {
	case "system", "serif", "rounded", "mono":
	default:
		return invalid("font_family", "INVALID", "Choose the system, serif, rounded or mono font.")
	}
	if req.CornerRadius < 0 || req.CornerRadius > 32 {
		return invalid("corner_radius", "OUT_OF_RANGE", "Corner radius must be between 0 and 32.")
	}
	if req.LeadTimeDays < 0 || req.LeadTimeDays > 365 {
		return invalid("lead_time_days", "OUT_OF_RANGE", "Lead time must be between 0 and 365 days.")
	}
	if len(req.Sections) > 8 {
		return invalid("sections", "OUT_OF_RANGE", "Add at most 8 content sections.")
	}
	for i := range req.Sections {
		req.Sections[i].Title = strings.TrimSpace(req.Sections[i].Title)
		req.Sections[i].Body = strings.TrimSpace(req.Sections[i].Body)
		if req.Sections[i].ID == "" {
			req.Sections[i].ID = uuid.NewString()
		}
		if req.Sections[i].Title == "" || len(req.Sections[i].Title) > 120 {
			return invalid("sections", "INVALID", "Each section needs a title of 120 characters or fewer.")
		}
		if len(req.Sections[i].Body) > 2000 {
			return invalid("sections", "TOO_LONG", "Section text must be 2000 characters or fewer.")
		}
	}
	return nil
}

type publicStorefrontProduct struct {
	ID          string `json:"id"`
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Price       string `json:"price"`
	TaxRate     string `json:"tax_rate"`
}

func (a *API) handlePublicStorefront(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	if slug == "" || len(slug) > 80 {
		a.fail(w, r, errNotFound)
		return
	}
	var (
		tenantID         string
		tenantName       string
		currency         string
		logoKey          string
		sectionsRaw      []byte
		galleryRaw       []byte
		logoAttachmentID string
		heroAttachmentID string
		settings         = defaultStorefrontSettings()
	)
	err := a.pool.QueryRow(r.Context(), `
		SELECT t.id, COALESCE(NULLIF(bp.business_name,''), t.display_name), t.default_currency,
		       COALESCE(bp.logo_object_key,''), s.enabled, s.ordering_enabled, s.headline,
		       COALESCE(s.subheadline,''), COALESCE(s.about,''), COALESCE(s.contact_email::text,''),
		       COALESCE(s.contact_phone,''), COALESCE(s.footer_note,''), s.accent_color,
		       s.background_color, s.surface_color, s.text_color, s.font_family,
		       s.corner_radius, s.min_order_value::text, s.lead_time_days, s.sections,
		       COALESCE(s.logo_attachment_id::text,''), COALESCE(s.hero_attachment_id::text,''), s.gallery
		FROM tenants t
		JOIN tenant_storefronts s ON s.tenant_id = t.id
		LEFT JOIN tenant_business_profiles bp ON bp.tenant_id = t.id
		WHERE t.slug = $1 AND t.status <> 'closed'`, slug).Scan(
		&tenantID, &tenantName, &currency, &logoKey, &settings.Enabled, &settings.OrderingEnabled,
		&settings.Headline, &settings.Subheadline, &settings.About, &settings.ContactEmail,
		&settings.ContactPhone, &settings.FooterNote, &settings.AccentColor, &settings.BackgroundColor,
		&settings.SurfaceColor, &settings.TextColor, &settings.FontFamily, &settings.CornerRadius,
		&settings.MinOrderValue, &settings.LeadTimeDays, &sectionsRaw,
		&logoAttachmentID, &heroAttachmentID, &galleryRaw)
	if err != nil || !settings.Enabled {
		a.fail(w, r, errNotFound)
		return
	}
	if len(sectionsRaw) > 0 {
		_ = json.Unmarshal(sectionsRaw, &settings.Sections)
	}
	if settings.Sections == nil {
		settings.Sections = []storefrontSection{}
	}
	settings.LogoAttachmentID = logoAttachmentID
	settings.HeroAttachmentID = heroAttachmentID
	if len(galleryRaw) > 0 {
		_ = json.Unmarshal(galleryRaw, &settings.Gallery)
	}
	if settings.Gallery == nil {
		settings.Gallery = []string{}
	}

	products := []publicStorefrontProduct{}
	rows, err := a.pool.Query(r.Context(), `
		SELECT p.id::text, p.sku, p.name, COALESCE(p.description,''), COALESCE(u.code,'pcs'),
		       p.default_sale_rate::text, p.default_tax_rate::text
		FROM products p
		LEFT JOIN units_of_measure u ON u.tenant_id = p.tenant_id AND u.id = p.base_unit_id
		WHERE p.tenant_id = $1 AND p.status = 'active' AND p.default_sale_rate IS NOT NULL
		ORDER BY p.name LIMIT 200`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var product publicStorefrontProduct
		if err := rows.Scan(&product.ID, &product.SKU, &product.Name, &product.Description,
			&product.Unit, &product.Price, &product.TaxRate); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		product.Price = moneyString(decimal.RequireFromString(product.Price))
		products = append(products, product)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	mediaURL := func(id string) string {
		if id == "" {
			return ""
		}
		return "/api/v1/public/storefront/" + slug + "/media/" + id
	}
	logoURL := mediaURL(logoAttachmentID)
	if logoURL == "" && logoKey != "" {
		logoURL = "/api/v1/public/storefront/" + slug + "/logo"
	}
	heroURL := mediaURL(heroAttachmentID)
	gallery := make([]map[string]string, 0, len(settings.Gallery))
	for _, id := range settings.Gallery {
		if id == "" {
			continue
		}
		gallery = append(gallery, map[string]string{"id": id, "url": mediaURL(id)})
	}
	writeData(w, http.StatusOK, map[string]any{
		"slug":          slug,
		"business_name": tenantName,
		"currency":      currency,
		"logo_url":      logoURL,
		"hero_url":      heroURL,
		"gallery":       gallery,
		"settings":      settings,
		"products":      products,
	}, nil)
}

func (a *API) handlePublicStorefrontLogo(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	var objectKey, filename, mimeType string
	err := a.pool.QueryRow(r.Context(), `
		SELECT a.object_key, a.original_filename, a.mime_type
		FROM tenants t
		JOIN tenant_storefronts s ON s.tenant_id = t.id AND s.enabled
		JOIN tenant_business_profiles bp ON bp.tenant_id = t.id
		JOIN attachments a ON a.tenant_id = t.id AND a.object_key = bp.logo_object_key
		WHERE t.slug = $1 AND t.status <> 'closed'`, slug).Scan(&objectKey, &filename, &mimeType)
	if err != nil || !safeInlineImage(mimeType) {
		a.fail(w, r, errNotFound)
		return
	}
	file, err := os.Open(filepath.Join(a.cfg.UploadDir, objectKey))
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeContent(w, r, filename, time.Time{}, file)
}

// handlePublicStorefrontMedia serves an image that the storefront actually references.
func (a *API) handlePublicStorefrontMedia(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	attachmentID := strings.TrimSpace(r.PathValue("id"))
	if _, err := uuid.Parse(attachmentID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var objectKey, filename, mimeType string
	err := a.pool.QueryRow(r.Context(), `
		SELECT a.object_key, a.original_filename, a.mime_type
		FROM tenant_storefronts s
		JOIN tenants t ON t.id = s.tenant_id
		JOIN attachments a ON a.tenant_id = s.tenant_id
		WHERE t.slug = $1 AND t.status <> 'closed' AND s.enabled
		  AND a.id = $2::uuid
		  AND (s.logo_attachment_id = a.id OR s.hero_attachment_id = a.id OR s.gallery ? a.id::text)`,
		slug, attachmentID).Scan(&objectKey, &filename, &mimeType)
	if err != nil || !safeInlineImage(mimeType) {
		a.fail(w, r, errNotFound)
		return
	}
	file, err := os.Open(filepath.Join(a.cfg.UploadDir, objectKey))
	if err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeContent(w, r, filename, time.Time{}, file)
}

type storefrontOrderLine struct {
	ProductID string `json:"product_id"`
	Quantity  string `json:"quantity"`
}

type storefrontOrderRequest struct {
	Customer struct {
		Name    string `json:"name"`
		Email   string `json:"email"`
		Phone   string `json:"phone"`
		Company string `json:"company"`
	} `json:"customer"`
	Lines         []storefrontOrderLine `json:"lines"`
	Notes         string                `json:"notes"`
	RequestedDate string                `json:"requested_date"`
}

func (a *API) handlePublicStorefrontOrder(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(strings.TrimSpace(r.PathValue("slug")))
	if slug == "" || len(slug) > 80 {
		a.fail(w, r, errNotFound)
		return
	}
	var req storefrontOrderRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Customer.Name = strings.TrimSpace(req.Customer.Name)
	req.Customer.Email = strings.TrimSpace(req.Customer.Email)
	req.Customer.Phone = strings.TrimSpace(req.Customer.Phone)
	req.Customer.Company = strings.TrimSpace(req.Customer.Company)
	req.Notes = strings.TrimSpace(req.Notes)
	if req.Customer.Name == "" || len(req.Customer.Name) > 200 {
		a.fail(w, r, invalid("customer.name", "REQUIRED", "Add your name so the team can reach you."))
		return
	}
	if req.Customer.Email == "" && req.Customer.Phone == "" {
		a.fail(w, r, invalid("customer", "REQUIRED", "Add an email address or phone number."))
		return
	}
	if req.Customer.Email != "" && (!emailPattern.MatchString(req.Customer.Email) || len(req.Customer.Email) > 200) {
		a.fail(w, r, invalid("customer.email", "INVALID", "Enter a valid email address."))
		return
	}
	if len(req.Customer.Phone) > 32 || len(req.Customer.Company) > 200 || len(req.Notes) > 2000 {
		a.fail(w, r, invalid("customer", "TOO_LONG", "Some of the contact details are too long."))
		return
	}
	if len(req.Lines) == 0 || len(req.Lines) > 30 {
		a.fail(w, r, invalid("lines", "OUT_OF_RANGE", "Add between 1 and 30 products to your order."))
		return
	}

	var (
		tenantID       string
		currency       string
		leadTime       int
		minOrderRaw    string
		orderingActive bool
	)
	err := a.pool.QueryRow(r.Context(), `
		SELECT t.id, t.default_currency, s.lead_time_days, s.min_order_value::text, s.ordering_enabled
		FROM tenants t
		JOIN tenant_storefronts s ON s.tenant_id = t.id
		WHERE t.slug = $1 AND s.enabled AND t.status NOT IN ('closed','suspended')`, slug).Scan(
		&tenantID, &currency, &leadTime, &minOrderRaw, &orderingActive)
	if err != nil || !orderingActive {
		a.fail(w, r, errNotFound)
		return
	}
	minOrder := decimal.RequireFromString(minOrderRaw)

	received := time.Now()
	promised := received.AddDate(0, 0, leadTime)
	if raw := strings.TrimSpace(req.RequestedDate); raw != "" {
		requested, parseErr := parseDate(raw, "requested_date")
		if parseErr != nil {
			a.fail(w, r, parseErr)
			return
		}
		if raw < time.Now().Format("2006-01-02") {
			a.fail(w, r, invalid("requested_date", "DATE_ORDER", "Requested delivery date cannot be in the past."))
			return
		}
		if requested.After(promised) {
			promised = requested
		}
	}

	_, sessionCustomerID, signedIn := a.customerSessionAccount(r, tenantID)

	var orderID, orderNumber, customerID, customerCode string
	grandTotal := decimal.Zero
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		ids := make([]uuid.UUID, 0, len(req.Lines))
		seen := map[string]bool{}
		for _, line := range req.Lines {
			id, parseErr := uuid.Parse(line.ProductID)
			if parseErr != nil {
				return invalid("lines", "INVALID", "One of the products is no longer available.")
			}
			if seen[id.String()] {
				continue
			}
			seen[id.String()] = true
			ids = append(ids, id)
		}
		type catalogueItem struct {
			Name    string
			Unit    string
			Rate    decimal.Decimal
			TaxRate decimal.Decimal
		}
		catalogue := map[string]catalogueItem{}
		rows, queryErr := tx.Query(r.Context(), `
			SELECT p.id::text, p.name, COALESCE(u.code,'pcs'), p.default_sale_rate::text, p.default_tax_rate::text
			FROM products p
			LEFT JOIN units_of_measure u ON u.tenant_id = p.tenant_id AND u.id = p.base_unit_id
			WHERE p.tenant_id = $1 AND p.status = 'active' AND p.default_sale_rate IS NOT NULL
			  AND p.id = ANY($2::uuid[])`, tenantID, ids)
		if queryErr != nil {
			return queryErr
		}
		for rows.Next() {
			var id, name, unit, rate, taxRate string
			if scanErr := rows.Scan(&id, &name, &unit, &rate, &taxRate); scanErr != nil {
				rows.Close()
				return scanErr
			}
			catalogue[id] = catalogueItem{Name: name, Unit: unit,
				Rate: decimal.RequireFromString(rate), TaxRate: decimal.RequireFromString(taxRate)}
		}
		rows.Close()
		if rowsErr := rows.Err(); rowsErr != nil {
			return rowsErr
		}

		type resolvedLine struct {
			name    string
			unit    string
			qty     decimal.Decimal
			rate    decimal.Decimal
			taxRate decimal.Decimal
			subtax  decimal.Decimal
			tax     decimal.Decimal
			total   decimal.Decimal
		}
		resolved := make([]resolvedLine, 0, len(req.Lines))
		subtotal := decimal.Zero
		taxTotal := decimal.Zero
		for _, line := range req.Lines {
			item, ok := catalogue[line.ProductID]
			if !ok {
				return invalid("lines", "INVALID", "One of the products is no longer available.")
			}
			qty, parseErr := parseDecimal(line.Quantity, "quantity", decimal.Zero, decimal.NewFromInt(1_000_000), false)
			if parseErr != nil {
				return parseErr
			}
			lineSubtotal := qty.Mul(item.Rate)
			tax := lineSubtotal.Mul(item.TaxRate).Div(decimal.NewFromInt(100))
			subtotal = subtotal.Add(lineSubtotal)
			taxTotal = taxTotal.Add(tax)
			resolved = append(resolved, resolvedLine{name: item.Name, unit: item.Unit, qty: qty,
				rate: item.Rate, taxRate: item.TaxRate, subtax: lineSubtotal, tax: tax,
				total: lineSubtotal.Add(tax)})
		}
		grandTotal = subtotal.Add(taxTotal)
		if minOrder.IsPositive() && grandTotal.LessThan(minOrder) {
			return invalid("lines", "MIN_ORDER", "The minimum order value is "+moneyString(minOrder)+".")
		}

		if signedIn {
			customerID = sessionCustomerID
			if err := tx.QueryRow(r.Context(), `
				SELECT code FROM customers WHERE tenant_id = $1 AND id = $2`,
				tenantID, customerID).Scan(&customerCode); err != nil {
				return err
			}
		} else {
			findQuery := `SELECT id, code FROM customers WHERE tenant_id = $1 AND status = 'active'`
			if req.Customer.Email != "" {
				err := tx.QueryRow(r.Context(), findQuery+` AND lower(email) = lower($2) LIMIT 1`,
					tenantID, req.Customer.Email).Scan(&customerID, &customerCode)
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if customerID == "" && req.Customer.Phone != "" {
				err := tx.QueryRow(r.Context(), findQuery+` AND phone = $2 LIMIT 1`,
					tenantID, req.Customer.Phone).Scan(&customerID, &customerCode)
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if customerID == "" {
				code, err := numbering.Next(r.Context(), tx, tenantID, "customer", "CUS-", 5)
				if err != nil {
					return err
				}
				customerCode = code
				customerType := "person"
				if req.Customer.Company != "" {
					customerType = "business"
				}
				displayName := req.Customer.Name
				if req.Customer.Company != "" {
					displayName = req.Customer.Company
				}
				if err := tx.QueryRow(r.Context(), `
					INSERT INTO customers (tenant_id, code, name, customer_type, phone, email, default_currency, notes)
					VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,'')::citext,$7,$8)
					RETURNING id`,
					tenantID, code, displayName, customerType, req.Customer.Phone, req.Customer.Email,
					currency, "Created from the online storefront by "+req.Customer.Name).Scan(&customerID); err != nil {
					return err
				}
			}
		}

		notes := "Placed through the online storefront."
		notes += "\nContact: " + req.Customer.Name
		if req.Customer.Company != "" {
			notes += " (" + req.Customer.Company + ")"
		}
		if req.Customer.Email != "" {
			notes += "\nEmail: " + req.Customer.Email
		}
		if req.Customer.Phone != "" {
			notes += "\nPhone: " + req.Customer.Phone
		}
		if req.Notes != "" {
			notes += "\nCustomer note: " + req.Notes
		}

		number, err := numbering.Next(r.Context(), tx, tenantID, "order", "ORD-", 5)
		if err != nil {
			return err
		}
		orderNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date,
				 status, priority, currency, subtotal, tax_total, grand_total, notes,
				 specification, specification_snapshot)
			VALUES ($1,$2,$3,$4,$5,'draft','normal',$6,$7,$8,$9,$10,'{}'::jsonb,'{}'::jsonb)
			RETURNING id`,
			tenantID, number, customerID, received.Format("2006-01-02"), promised.Format("2006-01-02"),
			currency, subtotal.StringFixed(4), taxTotal.StringFixed(4), grandTotal.StringFixed(4),
			notes).Scan(&orderID); err != nil {
			return err
		}
		for i, line := range resolved {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO sales_order_lines
					(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
					 line_subtotal, tax_amount, line_total, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				tenantID, orderID, line.name, line.qty.String(), line.unit, line.rate.String(),
				line.taxRate.String(), line.subtax.StringFixed(4), line.tax.StringFixed(4),
				line.total.StringFixed(4), i); err != nil {
				return err
			}
		}
		_, err = tx.Exec(r.Context(), `
			INSERT INTO outbox_events (tenant_id, event_key, aggregate_type, aggregate_id, payload)
			VALUES ($1, 'order.created', 'sales_order', $2, $3)`,
			tenantID, orderID, map[string]any{
				"order_id": orderID, "order_number": orderNumber, "customer_id": customerID,
				"source": "storefront", "promised_delivery_date": promised.Format("2006-01-02"),
			})
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"id":                     orderID,
		"order_number":           orderNumber,
		"customer_code":          customerCode,
		"status":                 "draft",
		"currency":               currency,
		"grand_total":            moneyString(grandTotal),
		"promised_delivery_date": promised.Format("2006-01-02"),
	}, nil)
}

// cookieDomain returns the Domain attribute for session cookies, letting a
// session created on auth.<domain> be used by admin.<domain>. Set
// COOKIE_DOMAIN=.example.com in production. It is left empty in development
// because browsers reject a Domain of .localhost for *.localhost hosts.
func (a *API) cookieDomain(r *http.Request) string {
	return strings.TrimSpace(a.cfg.CookieDomain)
}

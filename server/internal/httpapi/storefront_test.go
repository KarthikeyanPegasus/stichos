package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorefrontSettingsAndPublicOrder(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "storefront@sewio.test", "SuperSecret123", "Store Owner", "Storefront Works")
	token := registered.Data.SessionToken
	tenantID := registered.Data.ActiveTenant.ID

	var slug string
	if err := env.pool.QueryRow(t.Context(), `SELECT slug FROM tenants WHERE id = $1`, tenantID).Scan(&slug); err != nil {
		t.Fatalf("load slug: %v", err)
	}

	// Settings start from defaults and are not publicly available until enabled.
	resp, body := env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug, "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled storefront status = %d, body = %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{
		"sku": "JERSEY-1", "name": "Cotton Jersey", "default_sale_rate": "250", "default_tax_rate": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d %s", resp.StatusCode, body)
	}
	var productOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &productOut)

	png := []byte("\x89PNG\r\n\x1a\nstorefront-test")
	objectKey := "storefront/logo.png"
	if err := os.MkdirAll(filepath.Join(env.cfg.UploadDir, "storefront"), 0o700); err != nil {
		t.Fatalf("create upload dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(env.cfg.UploadDir, objectKey), png, 0o600); err != nil {
		t.Fatalf("write image: %v", err)
	}
	var attachmentID string
	if err := env.pool.QueryRow(t.Context(), `
		INSERT INTO attachments (tenant_id, object_key, original_filename, mime_type, size_bytes, checksum, entity_type, scan_status)
		VALUES ($1,$2,'logo.png','image/png',$3,$4,'storefront','clean')
		RETURNING id`, tenantID, objectKey, len(png), strings.Repeat("a", 64)).Scan(&attachmentID); err != nil {
		t.Fatalf("insert attachment: %v", err)
	}

	settings := map[string]any{
		"enabled": true, "ordering_enabled": true,
		"headline": "Order jersey fabric", "subheadline": "Direct from the mill",
		"about":         "Knitted and finished in Tiruppur.",
		"contact_email": "orders@storefront.test", "contact_phone": "+91 90000 00000",
		"footer_note":  "Prices exclude delivery.",
		"accent_color": "#0a7d5a", "background_color": "#f4f7f5",
		"surface_color": "#ffffff", "text_color": "#12221d",
		"font_family": "rounded", "corner_radius": 18,
		"min_order_value": "100", "lead_time_days": 10,
		"sections":           []map[string]string{{"title": "Delivery", "body": "Dispatch within two weeks."}},
		"logo_attachment_id": attachmentID,
		"gallery":            []string{attachmentID},
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/storefront", token, settings)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save storefront: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public storefront: %d %s", resp.StatusCode, body)
	}
	var publicOut struct {
		Data struct {
			BusinessName string `json:"business_name"`
			LogoURL      string `json:"logo_url"`
			HeroURL      string `json:"hero_url"`
			Gallery      []struct {
				ID  string `json:"id"`
				URL string `json:"url"`
			} `json:"gallery"`
			Settings struct {
				Headline         string `json:"headline"`
				AccentColor      string `json:"accent_color"`
				FontFamily       string `json:"font_family"`
				LogoAttachmentID string `json:"logo_attachment_id"`
			} `json:"settings"`
			Products []struct {
				ID    string `json:"id"`
				Price string `json:"price"`
			} `json:"products"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &publicOut); err != nil {
		t.Fatalf("decode storefront: %v", err)
	}
	if publicOut.Data.Settings.Headline != "Order jersey fabric" || publicOut.Data.Settings.AccentColor != "#0a7d5a" {
		t.Fatalf("unexpected storefront settings: %+v", publicOut.Data.Settings)
	}
	if len(publicOut.Data.Products) != 1 || publicOut.Data.Products[0].Price != "250.00" {
		t.Fatalf("unexpected storefront products: %+v", publicOut.Data.Products)
	}
	if !strings.Contains(publicOut.Data.LogoURL, "/media/"+attachmentID) || len(publicOut.Data.Gallery) != 1 {
		t.Fatalf("unexpected storefront media: logo=%q gallery=%+v", publicOut.Data.LogoURL, publicOut.Data.Gallery)
	}
	resp, mediaBody := env.do(t, http.MethodGet, publicOut.Data.LogoURL, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/png") || string(mediaBody) != string(png) {
		t.Fatalf("storefront media: %d %s", resp.StatusCode, mediaBody)
	}

	productID := productOut.Data.ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/orders", "", map[string]any{
		"customer": map[string]string{
			"name": "Meena Buyer", "email": "meena@example.test", "phone": "9876543210", "company": "Meena Apparel",
		},
		"lines":              []map[string]string{{"product_id": productID, "quantity": "20"}},
		"notes":              "Please use the darker shade.",
		"customer_po_number": "MEENA-PO-101",
		"delivery_address":   "Unit 4, SIDCO, Tiruppur",
		"shipping_terms":     "Ex-works",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("public order: %d %s", resp.StatusCode, body)
	}
	var orderOut struct {
		Data struct {
			OrderNumber string `json:"order_number"`
			Status      string `json:"status"`
			GrandTotal  string `json:"grand_total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &orderOut); err != nil {
		t.Fatalf("decode order: %v", err)
	}
	if orderOut.Data.OrderNumber == "" || orderOut.Data.Status != "draft" || orderOut.Data.GrandTotal != "5250.00" {
		t.Fatalf("unexpected public order: %+v", orderOut.Data)
	}

	// The same customer PO cannot be submitted twice.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/orders", "", map[string]any{
		"customer":           map[string]string{"name": "Meena Buyer", "email": "meena@example.test"},
		"lines":              []map[string]string{{"product_id": productID, "quantity": "20"}},
		"customer_po_number": "MEENA-PO-101",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate public PO = %d, want 422: %s", resp.StatusCode, body)
	}

	var customers int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM customers WHERE tenant_id = $1 AND name = 'Meena Apparel'`, tenantID).Scan(&customers); err != nil {
		t.Fatalf("count customers: %v", err)
	}
	if customers != 1 {
		t.Fatalf("storefront customers = %d, want 1", customers)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/orders?status=draft", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), orderOut.Data.OrderNumber) {
		t.Fatalf("draft order list: %d %s", resp.StatusCode, body)
	}

	// Below the minimum order value is rejected.
	resp, body = env.do(t, http.MethodPost, "/api/v1/public/storefront/"+slug+"/orders", "", map[string]any{
		"customer": map[string]string{"name": "Tiny Order", "email": "tiny@example.test"},
		"lines":    []map[string]string{{"product_id": productID, "quantity": "0.1"}},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("minimum order status = %d, body = %s", resp.StatusCode, body)
	}

	// Invalid colours are rejected by the settings validator.
	settings["accent_color"] = "blue"
	resp, _ = env.do(t, http.MethodPut, "/api/v1/settings/storefront", token, settings)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid colour status = %d, want 422", resp.StatusCode)
	}
}

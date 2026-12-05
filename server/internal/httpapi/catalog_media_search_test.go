package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProductMediaStorefrontAndGlobalSearch(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "media@sewio.test", "SuperSecret123", "Media Owner", "Media Works")
	token := registered.Data.SessionToken
	tenantID := registered.Data.ActiveTenant.ID
	var slug string
	if err := env.pool.QueryRow(t.Context(), `SELECT slug FROM tenants WHERE id=$1`, tenantID).Scan(&slug); err != nil {
		t.Fatalf("slug: %v", err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/product-categories", token, map[string]any{
		"code": "JERSEY", "name": "Jersey",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("category: %d %s", resp.StatusCode, body)
	}
	var category struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &category)

	png := []byte("\x89PNG\r\n\x1a\nproduct-media")
	objectKey := "products/jersey.png"
	if err := os.MkdirAll(filepath.Join(env.cfg.UploadDir, "products"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(env.cfg.UploadDir, objectKey), png, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	var attachmentID string
	if err := env.pool.QueryRow(t.Context(), `
		INSERT INTO attachments (tenant_id, object_key, original_filename, mime_type, size_bytes, checksum, entity_type, scan_status)
		VALUES ($1,$2,'jersey.png','image/png',$3,$4,'product','clean') RETURNING id`,
		tenantID, objectKey, len(png), strings.Repeat("c", 64)).Scan(&attachmentID); err != nil {
		t.Fatalf("attachment: %v", err)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{
		"sku": "JERSEY-MEDIA", "name": "Media Jersey 180 GSM", "category_id": category.Data.ID,
		"default_sale_rate": "250", "default_tax_rate": "5", "image_attachment_id": attachmentID,
		"stock_status": "in_stock", "lead_time_days": "12",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("product: %d %s", resp.StatusCode, body)
	}
	var productOut struct {
		Data struct {
			ID                string  `json:"id"`
			ImageAttachmentID *string `json:"image_attachment_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &productOut)
	if productOut.Data.ImageAttachmentID == nil || *productOut.Data.ImageAttachmentID != attachmentID {
		t.Fatalf("product image not saved: %+v", productOut.Data)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/storefront", token, map[string]any{
		"enabled": true, "ordering_enabled": true, "headline": "Order media jersey",
		"accent_color": "#0071e3", "background_color": "#f5f5f7", "surface_color": "#ffffff",
		"text_color": "#1d1d1f", "font_family": "system", "corner_radius": 14,
		"min_order_value": "0", "lead_time_days": 7,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("storefront: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/public/storefront/"+slug, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public storefront: %d %s", resp.StatusCode, body)
	}
	var publicOut struct {
		Data struct {
			Products []struct {
				Name         string `json:"name"`
				Category     string `json:"category"`
				ImageURL     string `json:"image_url"`
				StockStatus  string `json:"stock_status"`
				LeadTimeDays int    `json:"lead_time_days"`
			} `json:"products"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &publicOut); err != nil {
		t.Fatalf("decode storefront: %v", err)
	}
	if len(publicOut.Data.Products) != 1 {
		t.Fatalf("products = %d", len(publicOut.Data.Products))
	}
	product := publicOut.Data.Products[0]
	if product.Category != "Jersey" || product.ImageURL == "" {
		t.Fatalf("storefront product missing media/category: %+v", product)
	}
	if product.StockStatus != "in_stock" || product.LeadTimeDays != 12 {
		t.Fatalf("storefront availability missing: %+v", product)
	}
	resp, media := env.do(t, http.MethodGet, product.ImageURL, "", nil)
	if resp.StatusCode != http.StatusOK || string(media) != string(png) {
		t.Fatalf("product media: %d %s", resp.StatusCode, media)
	}

	// Search across allowed records.
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Searchable Buyer", "email": "searchable@buyer.test",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/search?q=Media", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"product"`) {
		t.Fatalf("search product: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/search?q=Searchable", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"customer"`) {
		t.Fatalf("search customer: %d %s", resp.StatusCode, body)
	}
}

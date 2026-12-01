package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sewio/sewio/internal/identity"
)

type apiKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scopes     []string   `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func hashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (a *API) handleListAPIKeys(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, key_prefix, scopes, last_used_at, expires_at, revoked_at, created_at
		FROM tenant_api_keys WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []apiKey{}
	for rows.Next() {
		var key apiKey
		if err := rows.Scan(&key.ID, &key.Name, &key.Prefix, &key.Scopes, &key.LastUsedAt,
			&key.ExpiresAt, &key.RevokedAt, &key.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, key)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateAPIKey(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Name      string   `json:"name"`
		Scopes    []string `json:"scopes"`
		ExpiresAt string   `json:"expires_at"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		a.fail(w, r, invalid("name", "REQUIRED", "Key name is required."))
		return
	}
	allowedScopes := map[string]bool{"customers.read": true, "orders.read": true, "dashboard.read": true, "catalog.read": true}
	scopes := []string{}
	for _, scope := range req.Scopes {
		if allowedScopes[scope] {
			scopes = append(scopes, scope)
		}
	}
	if len(scopes) == 0 {
		scopes = []string{"customers.read", "orders.read", "dashboard.read", "catalog.read"}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		a.fail(w, r, err)
		return
	}
	secret := "sewio_" + base64.RawURLEncoding.EncodeToString(buf)
	prefix := secret[:12]
	var expires *time.Time
	if strings.TrimSpace(req.ExpiresAt) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(req.ExpiresAt))
		if err != nil {
			a.fail(w, r, invalid("expires_at", "INVALID", "Use YYYY-MM-DD for expiry."))
			return
		}
		end := parsed.Add(24 * time.Hour)
		expires = &end
	}
	var id string
	err := a.pool.QueryRow(r.Context(), `
		INSERT INTO tenant_api_keys (tenant_id, name, key_prefix, key_hash, scopes, expires_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		p.ActiveTenant.ID, req.Name, prefix, hashAPIKey(secret), scopes, expires, p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"id": id, "name": req.Name, "key": secret, "prefix": prefix, "scopes": scopes,
		"expires_at": expires, "mcp_url": "/api/v1/mcp",
	}, nil)
}

func (a *API) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE tenant_api_keys SET revoked_at=now() WHERE tenant_id=$1 AND id=$2 AND revoked_at IS NULL`,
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

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (a *API) authenticateAPIKey(r *http.Request) (tenantID string, scopes []string, ok bool) {
	header := r.Header.Get("Authorization")
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if token == "" || !strings.HasPrefix(token, "sewio_") {
		return "", nil, false
	}
	err := a.pool.QueryRow(r.Context(), `
		SELECT tenant_id, scopes FROM tenant_api_keys
		WHERE key_hash=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())`,
		hashAPIKey(token)).Scan(&tenantID, &scopes)
	if err != nil {
		return "", nil, false
	}
	_, _ = a.pool.Exec(r.Context(), `UPDATE tenant_api_keys SET last_used_at=now() WHERE key_hash=$1`, hashAPIKey(token))
	return tenantID, scopes, true
}

func hasScope(scopes []string, scope string) bool {
	for _, value := range scopes {
		if value == scope {
			return true
		}
	}
	return false
}

func mcpText(id json.RawMessage, value any) map[string]any {
	raw, _ := json.Marshal(value)
	return map[string]any{
		"jsonrpc": "2.0", "id": id,
		"result": map[string]any{"content": []map[string]string{{"type": "text", "text": string(raw)}}},
	}
}

func mcpError(id json.RawMessage, code int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id,
		"error": map[string]any{"code": code, "message": message}}
}

func (a *API) handleMCP(w http.ResponseWriter, r *http.Request) {
	tenantID, scopes, ok := a.authenticateAPIKey(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "Provide a valid Sewio API key.")
		return
	}
	var req mcpRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, mcpError(nil, -32700, "Parse error"))
		return
	}
	session := r.Header.Get("Mcp-Session-Id")
	if session == "" {
		session = strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	w.Header().Set("Mcp-Session-Id", session)
	switch req.Method {
	case "initialize":
		writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID,
			"result": map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "Sewio", "version": "1.0.0"},
			}})
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
	case "ping":
		writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
	case "tools/list":
		writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID,
			"result": map[string]any{"tools": mcpTools()}})
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeJSON(w, http.StatusOK, mcpError(req.ID, -32602, "Invalid tool arguments"))
			return
		}
		result, err := a.callMCPTool(r, tenantID, scopes, params.Name, params.Arguments)
		if err != nil {
			writeJSON(w, http.StatusOK, mcpError(req.ID, -32000, err.Error()))
			return
		}
		writeJSON(w, http.StatusOK, mcpText(req.ID, result))
	default:
		writeJSON(w, http.StatusOK, mcpError(req.ID, -32601, "Method not found"))
	}
}

func mcpTools() []map[string]any {
	return []map[string]any{
		{"name": "list_customers", "description": "List active customers for the tenant.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50}}}},
		{"name": "list_orders", "description": "List recent sales orders with status and totals.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50}}}},
		{"name": "get_dashboard_summary", "description": "Return open orders, receivables and this month's sales summary.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
		{"name": "list_products", "description": "List active products with SKU, category and sale rate.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50}}}},
	}
}

func (a *API) callMCPTool(r *http.Request, tenantID string, scopes []string, name string, args map[string]any) (any, error) {
	limit := 20
	if raw, ok := args["limit"].(float64); ok {
		limit = int(raw)
	}
	if limit < 1 || limit > 50 {
		limit = 20
	}
	switch name {
	case "list_customers":
		if !hasScope(scopes, "customers.read") {
			return nil, fmt.Errorf("API key lacks customers.read scope")
		}
		rows, err := a.pool.Query(r.Context(), `
			SELECT code, name, COALESCE(phone,''), COALESCE(gstin,''), status
			FROM customers WHERE tenant_id=$1 ORDER BY name LIMIT $2`, tenantID, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var code, name, phone, gstin, status string
			if rows.Scan(&code, &name, &phone, &gstin, &status) == nil {
				out = append(out, map[string]any{"code": code, "name": name, "phone": phone, "gstin": gstin, "status": status})
			}
		}
		return out, nil
	case "list_orders":
		if !hasScope(scopes, "orders.read") {
			return nil, fmt.Errorf("API key lacks orders.read scope")
		}
		rows, err := a.pool.Query(r.Context(), `
			SELECT o.order_number, c.name, o.status, o.promised_delivery_date::text, o.grand_total::text
			FROM sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
			WHERE o.tenant_id=$1 ORDER BY o.received_date DESC LIMIT $2`, tenantID, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var number, customer, status, promised, total string
			if rows.Scan(&number, &customer, &status, &promised, &total) == nil {
				out = append(out, map[string]any{"order_number": number, "customer": customer, "status": status, "promised_delivery_date": promised, "grand_total": total})
			}
		}
		return out, nil
	case "get_dashboard_summary":
		if !hasScope(scopes, "dashboard.read") {
			return nil, fmt.Errorf("API key lacks dashboard.read scope")
		}
		result := map[string]any{}
		var openOrders int
		var outstanding, invoiced string
		_ = a.pool.QueryRow(r.Context(), `
			SELECT
				(SELECT count(*) FROM sales_orders WHERE tenant_id=$1 AND status NOT IN ('delivered','cancelled','closed')),
				(SELECT COALESCE(sum(grand_total + debit_total - credit_total - amount_paid),0)::text FROM sales_invoices WHERE tenant_id=$1 AND status IN ('issued','partially_paid')),
				(SELECT COALESCE(sum(grand_total),0)::text FROM sales_invoices WHERE tenant_id=$1 AND status <> 'draft' AND status <> 'void' AND invoice_date >= date_trunc('month', CURRENT_DATE))`,
			tenantID).Scan(&openOrders, &outstanding, &invoiced)
		result["open_orders"] = openOrders
		result["outstanding"] = outstanding
		result["invoiced_this_month"] = invoiced
		return result, nil
	case "list_products":
		if !hasScope(scopes, "catalog.read") {
			return nil, fmt.Errorf("API key lacks catalog.read scope")
		}
		rows, err := a.pool.Query(r.Context(), `
			SELECT sku, name, product_type, COALESCE(default_sale_rate::text,''), status
			FROM products WHERE tenant_id=$1 ORDER BY name LIMIT $2`, tenantID, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var sku, productName, productType, rate, status string
			if rows.Scan(&sku, &productName, &productType, &rate, &status) == nil {
				out = append(out, map[string]any{"sku": sku, "name": productName, "product_type": productType, "sale_rate": rate, "status": status})
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}

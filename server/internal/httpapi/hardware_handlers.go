package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/identity"
)

var hardwareKinds = map[string]bool{"barcode_scanner": true, "weighbridge": true, "machine": true, "generic": true}

func (a *API) handleListHardwareDevices(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT d.id, d.name, d.kind, d.token_prefix, COALESCE(d.machine_id::text,''), COALESCE(m.name,''),
		       d.auto_issue, d.enabled, d.last_seen_at, d.created_at
		FROM hardware_devices d
		LEFT JOIN machines m ON m.tenant_id=d.tenant_id AND m.id=d.machine_id
		WHERE d.tenant_id=$1 ORDER BY d.created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, kind, prefix, machineID, machineName string
		var autoIssue, enabled bool
		var lastSeen *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &name, &kind, &prefix, &machineID, &machineName,
			&autoIssue, &enabled, &lastSeen, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "kind": kind,
			"token_prefix": prefix, "machine_id": machineID, "machine_name": machineName,
			"auto_issue": autoIssue, "enabled": enabled, "last_seen_at": lastSeen,
			"created_at": createdAt, "endpoint": "/api/v1/hardware/ingest/" + prefix + "…"})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateHardwareDevice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	var req struct {
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		MachineID string `json:"machine_id"`
		AutoIssue bool   `json:"auto_issue"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) < 2 || len(req.Name) > 160 {
		a.fail(w, r, invalid("name", "OUT_OF_RANGE", "Device name must be 2–160 characters."))
		return
	}
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	if !hardwareKinds[req.Kind] {
		a.fail(w, r, invalid("kind", "INVALID", "Kind must be barcode_scanner, weighbridge, machine or generic."))
		return
	}
	if req.Kind == "machine" && strings.TrimSpace(req.MachineID) == "" {
		a.fail(w, r, invalid("machine_id", "REQUIRED", "Machine devices must be linked to a machine."))
		return
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO hardware_devices (tenant_id, name, kind, token_hash, token_prefix, machine_id, auto_issue, created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8) RETURNING id`,
		p.ActiveTenant.ID, req.Name, req.Kind, hash, token[:10], req.MachineID,
		req.AutoIssue, p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"id": id, "token": token, "endpoint": "/api/v1/hardware/ingest/" + token,
		"note": "Store this device token now. It is not shown again.",
	}, nil)
}

func (a *API) handleUpdateHardwareDevice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name      *string `json:"name"`
		Enabled   *bool   `json:"enabled"`
		AutoIssue *bool   `json:"auto_issue"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE hardware_devices SET name=COALESCE($3,name), enabled=COALESCE($4,enabled),
		    auto_issue=COALESCE($5,auto_issue)
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Name, req.Enabled, req.AutoIssue)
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

func (a *API) handleDeleteHardwareDevice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		DELETE FROM hardware_devices WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id)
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

func (a *API) handleRotateHardwareToken(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE hardware_devices SET token_hash=$3, token_prefix=$4
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, hash, token[:10])
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"token": token, "endpoint": "/api/v1/hardware/ingest/" + token}, nil)
}

func (a *API) handleListHardwareReadings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.view") {
		return
	}
	deviceID := strings.TrimSpace(r.URL.Query().Get("device_id"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.id, r.device_id, d.name, r.kind, COALESCE(r.value::text,''), COALESCE(r.unit,''),
		       COALESCE(r.barcode,''), COALESCE(r.material_id::text,''), COALESCE(r.product_id::text,''),
		       COALESCE(r.status,''), r.recorded_at
		FROM hardware_readings r JOIN hardware_devices d ON d.tenant_id=r.tenant_id AND d.id=r.device_id
		WHERE r.tenant_id=$1 AND (NULLIF($2,'')::uuid IS NULL OR r.device_id=NULLIF($2,'')::uuid)
		ORDER BY r.recorded_at DESC LIMIT 100`, p.ActiveTenant.ID, deviceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, device, name, kind, value, unit, barcode, materialID, productID, status string
		var recordedAt time.Time
		if err := rows.Scan(&id, &device, &name, &kind, &value, &unit, &barcode,
			&materialID, &productID, &status, &recordedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "device_id": device, "device_name": name,
			"kind": kind, "value": value, "unit": unit, "barcode": barcode,
			"material_id": materialID, "product_id": productID, "status": status,
			"recorded_at": recordedAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleHardwareIngest(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	if token == "" {
		writeError(w, r, http.StatusNotFound, "HARDWARE_TOKEN_NOT_FOUND", "Unknown hardware device token.")
		return
	}
	var deviceID, tenantID, kind, machineID string
	var autoIssue bool
	if err := a.pool.QueryRow(r.Context(), `
		SELECT id, tenant_id, kind, COALESCE(machine_id::text,''), auto_issue
		FROM hardware_devices WHERE token_hash=$1 AND enabled`, auth.HashToken(token)).
		Scan(&deviceID, &tenantID, &kind, &machineID, &autoIssue); err != nil {
		writeError(w, r, http.StatusNotFound, "HARDWARE_TOKEN_NOT_FOUND", "This device token is invalid or disabled.")
		return
	}
	var req struct {
		Value   string          `json:"value"`
		Unit    string          `json:"unit"`
		Barcode string          `json:"barcode"`
		Status  string          `json:"status"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Barcode = strings.TrimSpace(req.Barcode)
	req.Unit = strings.TrimSpace(req.Unit)
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	var value *decimal.Decimal
	if strings.TrimSpace(req.Value) != "" {
		parsed, err := decimal.NewFromString(strings.TrimSpace(req.Value))
		if err != nil || parsed.LessThan(decimal.Zero) {
			a.fail(w, r, invalid("value", "INVALID", "Value must be a non-negative number."))
			return
		}
		value = &parsed
	}
	if kind == "weighbridge" && value == nil {
		a.fail(w, r, invalid("value", "REQUIRED", "A weighbridge reading needs a weight value."))
		return
	}
	if kind == "barcode_scanner" && req.Barcode == "" {
		a.fail(w, r, invalid("barcode", "REQUIRED", "A barcode scanner reading needs a barcode."))
		return
	}
	var materialID, productID, materialCode, productSKU string
	if req.Barcode != "" {
		_ = a.pool.QueryRow(r.Context(), `
			SELECT id::text, code FROM materials
			WHERE tenant_id=$1 AND (upper(code)=upper($2) OR upper(COALESCE(barcode,''))=upper($2)) LIMIT 1`,
			tenantID, req.Barcode).Scan(&materialID, &materialCode)
		_ = a.pool.QueryRow(r.Context(), `
			SELECT id::text, sku FROM products
			WHERE tenant_id=$1 AND (upper(sku)=upper($2) OR upper(COALESCE(barcode,''))=upper($2)) LIMIT 1`,
			tenantID, req.Barcode).Scan(&productID, &productSKU)
		if kind == "barcode_scanner" && materialID == "" && productID == "" {
			writeError(w, r, http.StatusUnprocessableEntity, "BARCODE_NOT_FOUND", "No material or product matches this barcode.")
			return
		}
	}
	if kind == "machine" {
		if machineID == "" {
			a.fail(w, r, invalid("machine_id", "NOT_LINKED", "This device is not linked to a machine."))
			return
		}
		newStatus := map[string]string{
			"running": "in_use", "in_use": "in_use", "idle": "available",
			"breakdown": "breakdown", "maintenance": "maintenance", "inactive": "inactive",
		}[req.Status]
		if newStatus != "" {
			if _, err := a.pool.Exec(r.Context(), `
				UPDATE machines SET status=$3, version=version+1 WHERE tenant_id=$1 AND id=$2`,
				tenantID, machineID, newStatus); err != nil {
				a.fail(w, r, err)
				return
			}
		}
	}
	payload := req.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	var readingID string
	var valueArg any
	if value != nil {
		valueArg = value.String()
	}
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO hardware_readings
			(tenant_id, device_id, kind, value, unit, barcode, material_id, product_id, machine_id,
			 status, payload)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''),NULLIF($7,'')::uuid,NULLIF($8,'')::uuid,
		        NULLIF($9,'')::uuid,NULLIF($10,''),$11) RETURNING id`,
		tenantID, deviceID, kind, valueArg, req.Unit, req.Barcode, materialID, productID,
		machineID, req.Status, payload).Scan(&readingID); err != nil {
		a.fail(w, r, err)
		return
	}
	_, _ = a.pool.Exec(r.Context(), `
		UPDATE hardware_devices SET last_seen_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, deviceID)
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, Action: "hardware.reading_received", EntityType: "hardware_reading",
		EntityID: &readingID, After: map[string]any{"device_id": deviceID, "kind": kind,
			"value": req.Value, "barcode": req.Barcode, "auto_issue": autoIssue},
	})
	response := map[string]any{"reading_id": readingID, "kind": kind, "accepted": true}
	if materialID != "" {
		response["material_id"] = materialID
		response["material_code"] = materialCode
	}
	if productID != "" {
		response["product_id"] = productID
		response["product_sku"] = productSKU
	}
	writeData(w, http.StatusCreated, response, nil)
}

var _ = context.Background

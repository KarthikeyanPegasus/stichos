package httpapi

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/auth"
	"github.com/sewio/sewio/internal/identity"
)

type attendancePunch struct {
	ExternalUserID string `json:"external_user_id"`
	PunchTime      string `json:"punch_time"`
	Direction      string `json:"direction"`
}

func (a *API) handleListAttendanceDevices(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, name, identifier, token_prefix, COALESCE(location_id::text,''), enabled, last_seen_at, created_at
		FROM attendance_devices WHERE tenant_id=$1 ORDER BY created_at DESC`, p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, identifier, prefix, locationID string
		var enabled bool
		var lastSeen *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &name, &identifier, &prefix, &locationID, &enabled, &lastSeen, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "identifier": identifier,
			"token_prefix": prefix, "location_id": locationID, "enabled": enabled,
			"last_seen_at": lastSeen, "created_at": createdAt,
			"endpoint": "/api/v1/webhooks/attendance/" + prefix + "…"})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateAttendanceDevice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	var req struct {
		Name       string `json:"name"`
		Identifier string `json:"identifier"`
		LocationID string `json:"location_id"`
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
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO attendance_devices (tenant_id, name, identifier, token_hash, token_prefix, location_id, created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7) RETURNING id`,
		p.ActiveTenant.ID, req.Name, strings.TrimSpace(req.Identifier), hash, token[:10],
		req.LocationID, p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{"id": id, "token": token,
		"endpoint": "/api/v1/webhooks/attendance/" + token,
		"note":     "Store this device token now. It is not shown again."}, nil)
}

func (a *API) handleUpdateAttendanceDevice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Name    *string `json:"name"`
		Enabled *bool   `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE attendance_devices SET name=COALESCE($3,name), enabled=COALESCE($4,enabled)
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id, req.Name, req.Enabled)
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

func (a *API) handleDeleteAttendanceDevice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM attendance_devices WHERE tenant_id=$1 AND id=$2`,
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

func (a *API) handleRotateAttendanceDeviceToken(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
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
		UPDATE attendance_devices SET token_hash=$3, token_prefix=$4 WHERE tenant_id=$1 AND id=$2`,
		p.ActiveTenant.ID, id, hash, token[:10])
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"token": token,
		"endpoint": "/api/v1/webhooks/attendance/" + token}, nil)
}

func (a *API) handleBiometricWebhook(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	var deviceID, tenantID string
	if token == "" {
		writeError(w, r, http.StatusNotFound, "ATTENDANCE_DEVICE_NOT_FOUND", "Unknown attendance device token.")
		return
	}
	if err := a.pool.QueryRow(r.Context(), `
		SELECT id, tenant_id FROM attendance_devices WHERE token_hash=$1 AND enabled`, auth.HashToken(token)).
		Scan(&deviceID, &tenantID); err != nil {
		writeError(w, r, http.StatusNotFound, "ATTENDANCE_DEVICE_NOT_FOUND", "This device token is invalid or disabled.")
		return
	}
	var req struct {
		Punches []attendancePunch `json:"punches"`
		attendancePunch
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	punches := req.Punches
	if len(punches) == 0 && req.ExternalUserID != "" {
		punches = []attendancePunch{req.attendancePunch}
	}
	if len(punches) == 0 || len(punches) > 500 {
		a.fail(w, r, invalid("punches", "OUT_OF_RANGE", "Send between 1 and 500 punches."))
		return
	}
	imported, skipped, failed := a.processAttendancePunches(r.Context(), tenantID, deviceID, punches)
	_, _ = a.pool.Exec(r.Context(), `UPDATE attendance_devices SET last_seen_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenantID, deviceID)
	writeData(w, http.StatusAccepted, map[string]any{"imported": imported, "skipped": skipped, "failed": failed}, nil)
}

func (a *API) handleImportAttendance(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	var req struct {
		Rows []attendancePunch `json:"rows"`
		CSV  string            `json:"csv"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	punches := req.Rows
	if strings.TrimSpace(req.CSV) != "" {
		reader := csv.NewReader(strings.NewReader(strings.TrimSpace(req.CSV)))
		records, err := reader.ReadAll()
		if err != nil {
			a.fail(w, r, invalid("csv", "INVALID", "CSV could not be parsed."))
			return
		}
		for index, record := range records {
			if index == 0 {
				continue
			}
			if len(record) < 2 {
				continue
			}
			direction := "unknown"
			if len(record) > 2 && strings.TrimSpace(record[2]) != "" {
				direction = strings.ToLower(strings.TrimSpace(record[2]))
			}
			punches = append(punches, attendancePunch{ExternalUserID: strings.TrimSpace(record[0]),
				PunchTime: strings.TrimSpace(record[1]), Direction: direction})
		}
	}
	if len(punches) == 0 || len(punches) > 1000 {
		a.fail(w, r, invalid("rows", "OUT_OF_RANGE", "Send between 1 and 1000 punches."))
		return
	}
	imported, skipped, failed := a.processAttendancePunches(r.Context(), p.ActiveTenant.ID, "", punches)
	writeData(w, http.StatusOK, map[string]any{"imported": imported, "skipped": skipped, "failed": failed}, nil)
}

func (a *API) processAttendancePunches(ctx context.Context, tenantID, deviceID string, punches []attendancePunch) (imported, skipped, failed int) {
	for _, punch := range punches {
		punch.ExternalUserID = strings.TrimSpace(punch.ExternalUserID)
		direction := strings.ToLower(strings.TrimSpace(punch.Direction))
		if direction != "in" && direction != "out" {
			direction = "unknown"
		}
		when := time.Now()
		if strings.TrimSpace(punch.PunchTime) != "" {
			parsed, err := time.Parse(time.RFC3339, punch.PunchTime)
			if err != nil {
				parsed, err = time.Parse("2006-01-02 15:04:05", punch.PunchTime)
			}
			if err != nil {
				failed++
				continue
			}
			when = parsed
		}
		var workerID string
		if err := a.pool.QueryRow(ctx, `
			SELECT id::text FROM workers WHERE tenant_id=$1 AND status='active'
			  AND (biometric_id=$2 OR worker_code=$2) LIMIT 1`, tenantID, punch.ExternalUserID).Scan(&workerID); err != nil {
			if err == pgx.ErrNoRows {
				failed++
				continue
			}
			failed++
			continue
		}
		raw, _ := json.Marshal(punch)
		var punchID string
		var err error
		if deviceID == "" {
			err = a.pool.QueryRow(ctx, `
				INSERT INTO biometric_punches (tenant_id, device_id, worker_id, external_user_id,
				  punch_time, direction, raw_payload)
				SELECT $1,NULL,$2,$3::varchar,$4::timestamptz,$5::varchar,$6
				WHERE NOT EXISTS (
				  SELECT 1 FROM biometric_punches WHERE tenant_id=$1 AND device_id IS NULL
				    AND external_user_id=$3::varchar AND punch_time=$4::timestamptz AND direction=$5::varchar
				) RETURNING id`,
				tenantID, workerID, punch.ExternalUserID, when, direction, raw).Scan(&punchID)
		} else {
			err = a.pool.QueryRow(ctx, `
				INSERT INTO biometric_punches (tenant_id, device_id, worker_id, external_user_id,
				  punch_time, direction, raw_payload)
				VALUES ($1,$2,$3,$4,$5,$6,$7)
				ON CONFLICT (tenant_id, device_id, external_user_id, punch_time, direction) DO NOTHING
				RETURNING id`, tenantID, deviceID, workerID, punch.ExternalUserID, when, direction, raw).Scan(&punchID)
		}
		if err == pgx.ErrNoRows {
			skipped++
			continue
		}
		if err != nil {
			failed++
			continue
		}
		imported++
		if err := a.rebuildAttendanceDay(ctx, tenantID, workerID, when); err != nil {
			failed++
		}
	}
	return imported, skipped, failed
}

func (a *API) rebuildAttendanceDay(ctx context.Context, tenantID, workerID string, when time.Time) error {
	date := when.Format("2006-01-02")
	var first, last time.Time
	if err := a.pool.QueryRow(ctx, `
		SELECT min(punch_time), max(punch_time) FROM biometric_punches
		WHERE tenant_id=$1 AND worker_id=$2 AND punch_time >= $3::date
		  AND punch_time < $3::date + interval '1 day'`, tenantID, workerID, date).Scan(&first, &last); err != nil {
		return err
	}
	hours := last.Sub(first).Hours()
	if hours > 24 {
		hours = 24
	}
	overtime := 0.0
	if hours > 8 {
		overtime = hours - 8
	}
	status := "present"
	if hours > 0 && hours < 5 {
		status = "half_day"
	}
	_, err := a.pool.Exec(ctx, `
		INSERT INTO worker_attendance (tenant_id, worker_id, attendance_date, status, hours, overtime_hours, notes)
		VALUES ($1,$2,$3::date,$4,$5,$6,'Imported from attendance device')
		ON CONFLICT (tenant_id, worker_id, attendance_date) DO UPDATE
		SET status=EXCLUDED.status, hours=EXCLUDED.hours, overtime_hours=EXCLUDED.overtime_hours,
		    notes=EXCLUDED.notes`, tenantID, workerID, date, status,
		decimal.NewFromFloat(hours).StringFixed(2), decimal.NewFromFloat(overtime).StringFixed(2))
	if err != nil {
		return err
	}
	_ = audit.Record(ctx, a.pool, audit.Entry{
		TenantID: &tenantID, Action: "attendance.device_imported", EntityType: "worker",
		EntityID: &workerID, After: map[string]any{"date": date, "hours": hours},
	})
	return nil
}

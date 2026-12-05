package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInspectionPhotosAndCAPA(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "capa@sewio.test", "SuperSecret123", "CAPA Owner", "CAPA Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	today := time.Now().Format("2006-01-02")
	resp, body := env.do(t, http.MethodPost, "/api/v1/qc/inspections", token, map[string]any{
		"inspection_date": today, "inspected_quantity": "10", "passed_quantity": "8",
		"failed_quantity": "2", "result": "fail",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("inspection: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/qc/inspections", token, nil)
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &list)
	if len(list.Data) == 0 {
		t.Fatal("no inspection")
	}
	inspectionID := list.Data[0].ID

	resp, body = env.uploadFile(t, "/api/v1/attachments", token,
		map[string]string{"entity_type": "qc_inspection", "entity_id": inspectionID}, "defect.jpg", []byte("jpeg-data"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("attachment: %d %s", resp.StatusCode, body)
	}
	var attachment struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &attachment)
	resp, body = env.do(t, http.MethodPost, "/api/v1/qc/inspections/"+inspectionID+"/photos", token, map[string]any{
		"attachment_id": attachment.Data.ID, "caption": "Shade banding on roll 3",
		"annotation": map[string]any{"x": 120, "y": 80, "note": "banding"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("photo: %d %s", resp.StatusCode, body)
	}
	var photo struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &photo)
	resp, body = env.do(t, http.MethodGet, "/api/v1/qc/inspections/"+inspectionID+"/photos", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "defect.jpg") ||
		!strings.Contains(string(body), `"note":"banding"`) {
		t.Fatalf("photo list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/quality/capa", token, map[string]any{
		"title": "Fix shade banding", "source_type": "inspection", "inspection_id": inspectionID,
		"problem": "Shade banding found on roll 3", "root_cause": "Dye circulation",
		"corrective_action": "Re-dye affected lots", "preventive_action": "Add circulation check",
		"due_date": today,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("capa: %d %s", resp.StatusCode, body)
	}
	var capa struct {
		Data struct {
			ID     string `json:"id"`
			Number string `json:"capa_number"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &capa)
	resp, body = env.do(t, http.MethodPatch, "/api/v1/quality/capa/"+capa.Data.ID, token, map[string]any{
		"status": "closed", "effectiveness_notes": "No recurrence in next 3 lots",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("capa update: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/quality/capa?status=closed", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "No recurrence") ||
		!strings.Contains(string(body), `"closed_at":"`) {
		t.Fatalf("capa list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodDelete, "/api/v1/qc/inspection-photos/"+photo.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete photo: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action IN ('quality.inspection_photo_added','quality.capa_created','quality.capa_updated')`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 3 {
		t.Fatalf("audits = %d", audits)
	}
}

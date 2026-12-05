package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAQLSamplingPlansAndInspectionMeasurements(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "aql@sewio.test", "SuperSecret123", "AQL Owner", "AQL Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodGet, "/api/v1/quality/aql-plans", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"sample_size":20`) ||
		!strings.Contains(string(body), `"reject_number":2`) {
		t.Fatalf("plans: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/quality/aql-plan?lot_size=100", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"sample_size":20`) ||
		!strings.Contains(string(body), `"accept_number":1`) || !strings.Contains(string(body), `"reject_number":2`) {
		t.Fatalf("resolve: %d %s", resp.StatusCode, body)
	}
	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/qc/inspections", token, map[string]any{
		"inspection_date": today, "inspected_quantity": "20", "passed_quantity": "18",
		"failed_quantity": "2", "result": "fail", "lot_size": "100",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("inspection: %d %s", resp.StatusCode, body)
	}
	var inspectionOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	// Inspection create returns only id; find it by list.
	resp, body = env.do(t, http.MethodGet, "/api/v1/qc/inspections", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"sample_size":20`) {
		t.Fatalf("inspection list: %d %s", resp.StatusCode, body)
	}
	var listOut struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &listOut)
	if len(listOut.Data) == 0 {
		t.Fatalf("no inspection: %s", body)
	}
	inspectionOut.Data.ID = listOut.Data[0].ID

	resp, body = env.do(t, http.MethodPost, "/api/v1/qc/inspections/"+inspectionOut.Data.ID+"/measurements", token, map[string]any{
		"characteristic": "Length", "unit": "cm", "lower_limit": "99.5", "upper_limit": "100.5",
		"values": []string{"100.1", "99.8", "101.2", "100.0"},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"passed":3`) ||
		!strings.Contains(string(body), `"failed":1`) {
		t.Fatalf("measurements: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/qc/inspections/"+inspectionOut.Data.ID+"/measurements", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"sample_number":4`) ||
		!strings.Contains(string(body), `"passed":false`) {
		t.Fatalf("measurement list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/qc/inspections/"+inspectionOut.Data.ID+"/measurements", token, map[string]any{
		"characteristic": "Length", "lower_limit": "101", "upper_limit": "100", "values": []string{"100"},
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad limits: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='quality.measurements_recorded'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audits = %d", audits)
	}
}

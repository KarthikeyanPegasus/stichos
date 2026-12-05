package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestGuidedImportMappingPreviewConfirmAndRollback(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "guided-import@sewio.test", "SuperSecret123", "Import Owner", "Import Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID

	csvData := "Full Name,EMail,Phone Number\nGuided Supplier,guided@supplier.test,+919000000010\n"
	resp, body := env.uploadFile(t, "/api/v1/imports/preview", token,
		map[string]string{"type": "suppliers"}, "suppliers.csv", []byte(csvData))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview: %d %s", resp.StatusCode, body)
	}
	var preview struct {
		Data struct {
			Headers          []string            `json:"headers"`
			SuggestedMapping map[string]string   `json:"suggested_mapping"`
			SampleRows       []map[string]string `json:"sample_rows"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Data.SuggestedMapping["name"] != "Full Name" || preview.Data.SuggestedMapping["email"] != "EMail" {
		t.Fatalf("suggested mapping = %+v", preview.Data.SuggestedMapping)
	}
	if len(preview.Data.Headers) != 3 || len(preview.Data.SampleRows) != 1 {
		t.Fatalf("preview headers/samples = %+v", preview.Data)
	}

	mapping := `{"name":"Full Name","email":"EMail","phone":"Phone Number"}`
	resp, body = env.uploadFile(t, "/api/v1/imports/suppliers", token,
		map[string]string{"mapping": mapping}, "suppliers.csv", []byte(csvData))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("mapped upload: %d %s", resp.StatusCode, body)
	}
	var uploaded struct {
		Data struct {
			Job  importJob `json:"job"`
			Rows []struct {
				Status string `json:"status"`
			} `json:"rows"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &uploaded); err != nil {
		t.Fatal(err)
	}
	if uploaded.Data.Job.ValidRows != 1 || uploaded.Data.Job.ErrorRows != 0 {
		t.Fatalf("mapped counts: %+v", uploaded.Data.Job)
	}
	if uploaded.Data.Job.ColumnMapping == nil {
		t.Fatal("column mapping was not stored on the import job")
	}
	jobID := uploaded.Data.Job.ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobID+"/confirm", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"imported_rows":1`) {
		t.Fatalf("confirm: %d %s", resp.StatusCode, body)
	}
	var supplierID string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT id FROM suppliers WHERE tenant_id=$1 AND name='Guided Supplier'`, tenantID).Scan(&supplierID); err != nil {
		t.Fatalf("supplier not created: %v", err)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobID+"/rollback", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"rollback_status":"rolled_back"`) {
		t.Fatalf("rollback: %d %s", resp.StatusCode, body)
	}
	var remaining int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM suppliers WHERE tenant_id=$1 AND id=$2`, tenantID, supplierID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("supplier still present after rollback")
	}
	var status, rollbackStatus string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT status, rollback_status FROM import_jobs WHERE tenant_id=$1 AND id=$2`,
		tenantID, jobID).Scan(&status, &rollbackStatus); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || rollbackStatus != "rolled_back" {
		t.Fatalf("job after rollback status=%s rollback=%s", status, rollbackStatus)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/imports/"+jobID+"/rollback", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "ALREADY_ROLLED_BACK") {
		t.Fatalf("second rollback: %d %s", resp.StatusCode, body)
	}
}

package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestQualityAndReturns(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "qc@sewio.test", "SuperSecret123", "QC Owner", "QC Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/qc/templates", token, map[string]any{
		"name": "Final inspection", "stage_name": "Finishing", "items": []map[string]any{
			{"label": "Stitching quality", "item_type": "pass_fail", "required": true},
			{"label": "Measurements", "item_type": "numeric", "required": true},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("template: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/qc/templates", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Measurements") {
		t.Fatalf("templates: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/qc/inspections", token, map[string]any{
		"inspection_date": time.Now().Format("2006-01-02"), "inspected_quantity": "100",
		"passed_quantity": "95", "failed_quantity": "5", "result": "fail", "inspector": "Inspector One",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("inspection: %d %s", resp.StatusCode, body)
	}
	var inspectionOut struct {
		Data inspection `json:"data"`
	}
	_ = json.Unmarshal(body, &inspectionOut)
	if inspectionOut.Data.Result != "fail" || inspectionOut.Data.InspectionNumber != "QCI-00001" {
		t.Fatalf("unexpected inspection: %+v", inspectionOut.Data)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/defects", token, map[string]any{
		"inspection_id": inspectionOut.Data.ID, "code": "STITCH", "description": "Open seam",
		"severity": "major", "quantity": "5", "disposition": "rework",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("defect: %d %s", resp.StatusCode, body)
	}
	var defectOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &defectOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/rework-orders", token, map[string]any{
		"defect_id": defectOut.Data.ID, "quantity": "5", "due_date": time.Now().AddDate(0, 0, 2).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("rework: %d %s", resp.StatusCode, body)
	}
	var reworkOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &reworkOut)
	for _, action := range []string{"start", "submit", "accept", "close"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/rework-orders/"+reworkOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("rework %s: %d %s", action, resp.StatusCode, body)
		}
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Return Buyer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-returns", token, map[string]any{
		"customer_id": customerOut.Data.ID, "return_date": time.Now().Format("2006-01-02"),
		"reason": "Wrong size", "lines": []map[string]string{
			{"description": "T-shirt size M", "quantity": "3", "disposition": "restock"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("return: %d %s", resp.StatusCode, body)
	}
	var returnOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &returnOut)
	for _, action := range []string{"receive", "inspect", "approve", "post"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/customer-returns/"+returnOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("return %s: %d %s", action, resp.StatusCode, body)
		}
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customer-returns", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"posted"`) {
		t.Fatalf("return list: %d %s", resp.StatusCode, body)
	}

	// Cross-tenant isolation.
	other := env.register(t, "other-qc@sewio.test", "SuperSecret123", "Other", "Other Works")
	resp, body = env.do(t, http.MethodGet, "/api/v1/qc/inspections", other.Data.SessionToken, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"data":[]`) {
		t.Fatalf("other tenant inspections leaked: %d %s", resp.StatusCode, body)
	}
}

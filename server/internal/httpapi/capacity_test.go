package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCapacityPlanningAndOutsourcedOperations(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "capacity@sewio.test", "SuperSecret123", "Capacity Owner", "Capacity Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/work-centers", token, map[string]any{
		"name": "Cutting Line", "capacity_per_day": "50",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work center: %d %s", resp.StatusCode, body)
	}
	var wc struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &wc)

	resp, body = env.do(t, http.MethodPost, "/api/v1/production/routes", token, map[string]any{
		"name":   "Capacity route",
		"stages": []map[string]any{{"name": "Cutting", "work_center_id": wc.Data.ID}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("route: %d %s", resp.StatusCode, body)
	}
	var route struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &route)
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Capacity order", "target_quantity": "100", "route_id": route.Data.ID,
		"planned_start": time.Now().Format("2006-01-02"),
		"planned_end":   time.Now().AddDate(0, 0, 2).Format("2006-01-02"),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("WO: %d %s", resp.StatusCode, body)
	}
	var wo struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &wo)

	resp, body = env.do(t, http.MethodGet, "/api/v1/production/capacity?from="+time.Now().Format("2006-01-02")+"&to="+time.Now().AddDate(0, 0, 7).Format("2006-01-02"), token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"planned_load":"100.00"`) ||
		!strings.Contains(string(body), `"utilization_percent":"25.00"`) {
		t.Fatalf("capacity: %d %s", resp.StatusCode, body)
	}

	// Outsourced operation: 50 sent, two returns close it.
	resp, body = env.do(t, http.MethodPost, "/api/v1/suppliers", token, map[string]any{"name": "Outsource Vendor"})
	var supplier struct {
		Data supplier `json:"data"`
	}
	_ = json.Unmarshal(body, &supplier)
	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+wo.Data.ID+"/outsourced-operations", token, map[string]any{
		"supplier_id": supplier.Data.ID, "operation": "Embroidery", "sent_quantity": "50",
		"sent_date": time.Now().Format("2006-01-02"), "charges": "500",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("outsourced: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	resp, body = env.do(t, http.MethodPost, "/api/v1/outsourced-operations/"+out.Data.ID+"/returns", token, map[string]any{
		"accepted_quantity": "40", "rejected_quantity": "5",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("return 1: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/outsourced-operations/"+out.Data.ID+"/returns", token, map[string]any{
		"accepted_quantity": "5",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("return 2: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/work-orders/"+wo.Data.ID+"/outsourced-operations", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"returned"`) ||
		!strings.Contains(string(body), `"returned_quantity":"50.000000"`) {
		t.Fatalf("outsourced list: %d %s", resp.StatusCode, body)
	}
}

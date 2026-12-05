package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSalesTargetsCommissionAndTerritory(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "targets@sewio.test", "SuperSecret123", "Target Rep", "Target Works")
	token := reg.Data.SessionToken
	userID := reg.Data.User.ID

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Target Buyer", "customer_type": "business",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)

	today := time.Now().Format("2006-01-02")
	monthStart := time.Now().Format("2006-01") + "-01"
	monthEnd := time.Now().AddDate(0, 1, -1).Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
		"customer_id": customerOut.Data.ID, "received_date": today,
		"promised_delivery_date": time.Now().AddDate(0, 0, 5).Format("2006-01-02"),
		"sales_rep_user_id":      userID, "territory": "Tiruppur",
		"lines": []map[string]string{{"description": "Cotton fabric", "quantity": "100",
			"unit": "m", "unit_rate": "10.00", "tax_rate": "5"}},
	})
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "Target Rep") ||
		!strings.Contains(string(body), "Tiruppur") {
		t.Fatalf("order with rep: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/sales-targets", token, map[string]any{
		"user_id": userID, "territory": "Tiruppur", "period_start": monthStart,
		"period_end": monthEnd, "target_amount": "1000", "commission_percent": "10",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("target: %d %s", resp.StatusCode, body)
	}
	var targetOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &targetOut)

	resp, body = env.do(t, http.MethodGet, "/api/v1/sales-targets?from="+monthStart+"&to="+monthEnd, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list targets: %d %s", resp.StatusCode, body)
	}
	var listOut struct {
		Data []salesTarget `json:"data"`
	}
	_ = json.Unmarshal(body, &listOut)
	if len(listOut.Data) != 1 {
		t.Fatalf("targets = %d, want 1", len(listOut.Data))
	}
	target := listOut.Data[0]
	if target.Achieved != "1050.0000" || target.Commission != "105.00" ||
		target.ProgressPercent != "105.0" || target.OrderCount != 1 {
		t.Fatalf("unexpected target metrics: %+v", target)
	}

	// Recreating the same period upserts rather than duplicating.
	resp, body = env.do(t, http.MethodPost, "/api/v1/sales-targets", token, map[string]any{
		"user_id": userID, "territory": "Coimbatore", "period_start": monthStart,
		"period_end": monthEnd, "target_amount": "2000", "commission_percent": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("update target: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/sales-targets", token, nil)
	if strings.Count(string(body), `"user_id":"`+userID) != 1 || !strings.Contains(string(body), "Coimbatore") {
		t.Fatalf("target not upserted: %s", body)
	}

	resp, _ = env.do(t, http.MethodDelete, "/api/v1/sales-targets/"+targetOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete target = %d, want 204", resp.StatusCode)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/sales-targets", token, nil)
	if strings.Contains(string(body), "Coimbatore") {
		t.Fatalf("archived target still listed: %s", body)
	}
}

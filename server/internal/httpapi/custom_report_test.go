package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCustomReportBuilderPreviewRunAndSave(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "builder@sewio.test", "SuperSecret123", "Builder Owner", "Builder Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Builder Buyer"})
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
	for i, amount := range []int{100, 200} {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status, grand_total)
			VALUES ($1,$2,$3,$4,$4,'confirmed',$5)`,
			tenantID, "SO-BUILD-"+string(rune('1'+i)), customerOut.Data.ID, today, amount); err != nil {
			t.Fatalf("order: %v", err)
		}
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/custom-reports", token, map[string]any{
		"name": "Revenue by customer", "source": "orders",
		"columns":   []string{"order_number", "customer", "amount"},
		"aggregate": "sum", "metric": "amount", "group_by": "customer", "is_shared": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create report: %d %s", resp.StatusCode, body)
	}
	var reportOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &reportOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/custom-reports/"+reportOut.Data.ID+"/run?from="+today+"&to="+today, token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"group_key":"Builder Buyer"`) ||
		!strings.Contains(string(body), `"value":300.0000`) || !strings.Contains(string(body), `"rows":2`) {
		t.Fatalf("run report: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/custom-reports/preview?from="+today+"&to="+today, token, map[string]any{
		"source": "orders", "columns": []string{"order_number", "amount"}, "aggregate": "rows",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "SO-BUILD-1") ||
		!strings.Contains(string(body), "SO-BUILD-2") {
		t.Fatalf("preview: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/custom-reports/preview", token, map[string]any{
		"source": "orders", "columns": []string{"order_number"}, "aggregate": "sum",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "metric") {
		t.Fatalf("bad metric: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/custom-reports", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Revenue by customer") {
		t.Fatalf("list reports: %d %s", resp.StatusCode, body)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/custom-reports/"+reportOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete report = %d", resp.StatusCode)
	}
}

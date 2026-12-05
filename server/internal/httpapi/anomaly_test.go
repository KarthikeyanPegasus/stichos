package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestAnomalyReportAgainstBaselinePeriod(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "anomaly@sewio.test", "SuperSecret123", "Anomaly Owner", "Anomaly Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Anomaly Buyer"})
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
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	for number, amount := range map[string]int{"SO-ANOM-1": 1000, "SO-ANOM-2": 5000} {
		date := yesterday
		if number == "SO-ANOM-2" {
			date = today
		}
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status, grand_total)
			VALUES ($1,$2,$3,$4,$4,'confirmed',$5)`, tenantID, number, customerOut.Data.ID, date, amount); err != nil {
			t.Fatalf("order %s: %v", number, err)
		}
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/anomalies?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("anomalies: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			BaselineFrom string          `json:"baseline_from"`
			Alerts       int             `json:"alerts"`
			Metrics      []anomalyMetric `json:"metrics"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	if out.Data.BaselineFrom != yesterday {
		t.Fatalf("baseline_from = %s, want %s", out.Data.BaselineFrom, yesterday)
	}
	byKey := map[string]anomalyMetric{}
	for _, metric := range out.Data.Metrics {
		byKey[metric.Key] = metric
	}
	revenue := byKey["order_revenue"]
	if revenue.Current != "5000.00" || revenue.Baseline != "1000.00" ||
		revenue.ChangePercent != 400 || revenue.Severity != "alert" || revenue.Direction != "up" {
		t.Fatalf("revenue anomaly: %+v", revenue)
	}
	orders := byKey["order_count"]
	if orders.ChangePercent != 0 || orders.Severity != "normal" {
		t.Fatalf("order count anomaly: %+v", orders)
	}
	if out.Data.Alerts < 1 {
		t.Fatalf("alerts = %d", out.Data.Alerts)
	}
}

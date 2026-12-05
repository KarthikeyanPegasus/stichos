package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/metering"
)

func TestMeteredUsageEntitlementsAndCounters(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "usage@sewio.test", "SuperSecret123", "Usage Owner", "Usage Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var planID, subscriptionID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO plans (code, name, price, trial_days) VALUES ('metered_test','Metered test',0,14)
		ON CONFLICT (code) DO UPDATE SET updated_at=now()
		RETURNING id`).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `DELETE FROM plan_entitlements WHERE plan_id=$1`, planID); err != nil {
		t.Fatal(err)
	}
	for feature, limit := range map[string]int64{"records": 1, "orders_monthly": 1, "messages_monthly": 0, "storage_gb": 0} {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO plan_entitlements (plan_id, feature_key, limit_value, enabled, enforcement)
			VALUES ($1,$2,$3,TRUE,'block')`, planID, feature, limit); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.pool.QueryRow(ctx, `SELECT id FROM subscriptions WHERE tenant_id=$1`, tenantID).Scan(&subscriptionID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE subscriptions SET plan_id=$2 WHERE id=$1`, subscriptionID, planID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Metered Buyer", "customer_type": "business",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first customer: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "Blocked Buyer", "customer_type": "business",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LIMIT_EXCEEDED") {
		t.Fatalf("records limit: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/usage", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("usage: %d %s", resp.StatusCode, body)
	}
	var usageOut struct {
		Data struct {
			StorageGB string        `json:"storage_gb"`
			Metrics   []usageMetric `json:"metrics"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &usageOut); err != nil {
		t.Fatal(err)
	}
	records := findUsageMetric(usageOut.Data.Metrics, "records")
	if records == nil || records.Used != 1 || records.Limit == nil || *records.Limit != 1 || records.Percent != 100 {
		t.Fatalf("records metric = %+v", records)
	}
	if findUsageMetric(usageOut.Data.Metrics, "orders_monthly") == nil ||
		findUsageMetric(usageOut.Data.Metrics, "messages_monthly") == nil ||
		findUsageMetric(usageOut.Data.Metrics, "storage_gb") == nil ||
		findUsageMetric(usageOut.Data.Metrics, "users") == nil {
		t.Fatalf("missing metered metrics: %s", body)
	}

	resp, body = env.uploadFile(t, "/api/v1/attachments", token,
		map[string]string{"entity_type": "customer"}, "usage.pdf", []byte("%PDF-1.4 metered"))
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LIMIT_EXCEEDED") {
		t.Fatalf("storage limit: %d %s", resp.StatusCode, body)
	}

	var customerID string
	if err := env.pool.QueryRow(ctx, `SELECT id FROM customers WHERE tenant_id=$1 LIMIT 1`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	makeOrder := func(description string) (*http.Response, []byte) {
		return env.do(t, http.MethodPost, "/api/v1/orders", token, map[string]any{
			"customer_id": customerID, "received_date": "2026-12-03", "promised_delivery_date": "2026-12-10",
			"lines": []map[string]any{{"description": description, "quantity": "1", "unit_rate": "100", "tax_rate": "0"}},
		})
	}
	resp, body = makeOrder("Metered order")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first order: %d %s", resp.StatusCode, body)
	}
	resp, body = makeOrder("Blocked order")
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "LIMIT_EXCEEDED") {
		t.Fatalf("orders limit: %d %s", resp.StatusCode, body)
	}

	usage, err := metering.Refresh(ctx, env.pool, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Records != 2 || usage.OrdersMonthly != 1 || usage.MessagesMonthly != 0 || usage.StorageBytes != 0 {
		t.Fatalf("computed usage = %+v", usage)
	}
	var counters, events int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM usage_counters WHERE tenant_id=$1 AND metric IN ('records','orders_monthly','messages_monthly','storage_bytes')`,
		tenantID).Scan(&counters); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM usage_events WHERE tenant_id=$1 AND source='snapshot'`, tenantID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if counters != 4 || events != 4 {
		t.Fatalf("usage counters=%d events=%d", counters, events)
	}
}

func findUsageMetric(metrics []usageMetric, key string) *usageMetric {
	for i := range metrics {
		if metrics[i].Key == key {
			return &metrics[i]
		}
	}
	return nil
}

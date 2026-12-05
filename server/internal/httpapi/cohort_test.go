package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestBuyerCohortRetention(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "cohort@sewio.test", "SuperSecret123", "Cohort Owner", "Cohort Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	createCustomer := func(name string) string {
		resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": name})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("customer: %d %s", resp.StatusCode, body)
		}
		var out struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		return out.Data.ID
	}
	customerA := createCustomer("Repeat Buyer")
	customerB := createCustomer("One-time Buyer")

	now := time.Now()
	lastMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
	thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	insertOrder := func(number, customerID string, received time.Time) {
		if _, err := env.pool.Exec(ctx, `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date, status)
			VALUES ($1,$2,$3,$4,$4,'confirmed')`, tenantID, number, customerID,
			received.Format("2006-01-02")); err != nil {
			t.Fatalf("order %s: %v", number, err)
		}
	}
	insertOrder("SO-COH-1", customerA, lastMonth)
	insertOrder("SO-COH-2", customerA, thisMonth)
	insertOrder("SO-COH-3", customerB, lastMonth)

	resp, body := env.do(t, http.MethodGet, "/api/v1/reports/buyer-cohorts", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cohorts: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			Cohorts []struct {
				Month     string `json:"month"`
				Size      int    `json:"size"`
				Retention []struct {
					Offset int     `json:"offset"`
					Buyers int     `json:"buyers"`
					Rate   float64 `json:"rate"`
				} `json:"retention"`
			} `json:"cohorts"`
			TotalBuyers  int     `json:"total_buyers"`
			RepeatBuyers int     `json:"repeat_buyers"`
			RepeatRate   float64 `json:"repeat_rate"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &out)
	if len(out.Data.Cohorts) != 1 {
		t.Fatalf("cohorts = %d: %s", len(out.Data.Cohorts), body)
	}
	cohort := out.Data.Cohorts[0]
	if cohort.Month != lastMonth.Format("2006-01") || cohort.Size != 2 {
		t.Fatalf("cohort: %+v", cohort)
	}
	found := false
	for _, retention := range cohort.Retention {
		if retention.Offset == 1 && retention.Buyers == 1 && retention.Rate == 100 {
			// Rate is relative to the cohort size of 2, so 50%.
			t.Fatalf("unexpected retention rate: %+v", retention)
		}
		if retention.Offset == 1 && retention.Buyers == 1 && retention.Rate == 50 {
			found = true
		}
	}
	if !found || out.Data.TotalBuyers != 2 || out.Data.RepeatBuyers != 1 || out.Data.RepeatRate != 50 {
		t.Fatalf("retention/totals: %+v / %+v", cohort.Retention, out.Data)
	}
	_ = fmt.Sprint
}

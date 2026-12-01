package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestWIPCostValuation(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "wipvalue@sewio.test", "SuperSecret123", "WIP Value", "WIP Value Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/units", token, nil)
	var unitsOut struct {
		Data []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &unitsOut)
	pcsID := ""
	for _, unit := range unitsOut.Data {
		if unit.Code == "PCS" {
			pcsID = unit.ID
		}
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/products", token, map[string]any{
		"sku": "WIP-VAL", "name": "Valued Product", "product_type": "goods",
		"base_unit_id": pcsID, "default_sale_rate": "250", "default_tax_rate": "0",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("product: %d %s", resp.StatusCode, body)
	}
	var productOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &productOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders", token, map[string]any{
		"description": "Valuation order", "target_quantity": "10", "product_id": productOut.Data.ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("work order: %d %s", resp.StatusCode, body)
	}
	var woOut struct {
		Data workOrder `json:"data"`
	}
	_ = json.Unmarshal(body, &woOut)
	for _, action := range []string{"release", "start"} {
		resp, body = env.do(t, http.MethodPost, "/api/v1/work-orders/"+woOut.Data.ID+"/"+action, token, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", action, resp.StatusCode, body)
		}
	}
	if len(woOut.Data.Stages) == 0 {
		t.Fatalf("work order has no stages: %+v", woOut.Data)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/production-entries", token, map[string]any{
		"work_order_id": woOut.Data.ID, "work_order_stage_id": woOut.Data.Stages[0].ID,
		"production_date": time.Now().Format("2006-01-02"),
		"input_quantity":  "10", "good_quantity": "4",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("production entry: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/production/wip-ageing", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wip: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Data []wipRow `json:"data"`
		Meta struct {
			TotalWIPValue string `json:"total_wip_value"`
		} `json:"meta"`
	}
	_ = json.Unmarshal(body, &out)
	if len(out.Data) != 1 {
		t.Fatalf("wip rows: %+v", out.Data)
	}
	if !decimal.RequireFromString(out.Meta.TotalWIPValue).Equal(decimal.RequireFromString("1500")) {
		t.Fatalf("total WIP value = %s, want 1500", out.Meta.TotalWIPValue)
	}
	if !decimal.RequireFromString(out.Data[0].WIPValue).Equal(decimal.RequireFromString("1500")) {
		t.Fatalf("row WIP value = %s", out.Data[0].WIPValue)
	}
}

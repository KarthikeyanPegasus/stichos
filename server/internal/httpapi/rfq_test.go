package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRFQQuotesComparisonAndAward(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "rfq@sewio.test", "SuperSecret123", "RFQ Owner", "RFQ Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var supplierA, supplierB, materialA, materialB string
	if err := env.pool.QueryRow(ctx, `INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-QA','Quote A') RETURNING id`, tenantID).Scan(&supplierA); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO suppliers (tenant_id, code, name) VALUES ($1,'SUP-QB','Quote B') RETURNING id`, tenantID).Scan(&supplierB); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-QA','Quote material A',10) RETURNING id`, tenantID).Scan(&materialA); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `INSERT INTO materials (tenant_id, code, name, standard_cost) VALUES ($1,'MAT-QB','Quote material B',20) RETURNING id`, tenantID).Scan(&materialB); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	resp, body := env.do(t, http.MethodPost, "/api/v1/rfqs", token, map[string]any{
		"title": "Quarterly yarn RFQ", "due_date": today,
		"lines": []map[string]any{
			{"material_id": materialA, "description": "Yarn A", "quantity": "100", "unit": "kg", "target_price": "9"},
			{"material_id": materialB, "description": "Yarn B", "quantity": "50", "unit": "kg", "target_price": "19"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("rfq: %d %s", resp.StatusCode, body)
	}
	var rfqOut struct {
		Data struct {
			ID     string `json:"id"`
			Number string `json:"rfq_number"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &rfqOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/rfqs/"+rfqOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"material_name":"Quote material A"`) {
		t.Fatalf("rfq detail: %d %s", resp.StatusCode, body)
	}
	var detail struct {
		Data struct {
			Lines []struct {
				ID string `json:"id"`
			} `json:"lines"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &detail)
	lineA, lineB := detail.Data.Lines[0].ID, detail.Data.Lines[1].ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/rfqs/"+rfqOut.Data.ID+"/quotes", token, map[string]any{
		"supplier_id": supplierA, "lead_time_days": 5, "currency": "INR",
		"lines": []map[string]any{{"rfq_line_id": lineA, "unit_rate": "10", "tax_rate": "0"},
			{"rfq_line_id": lineB, "unit_rate": "20", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("quote A: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/rfqs/"+rfqOut.Data.ID+"/quotes", token, map[string]any{
		"supplier_id": supplierB, "lead_time_days": 3, "currency": "INR",
		"lines": []map[string]any{{"rfq_line_id": lineA, "unit_rate": "9", "tax_rate": "0"},
			{"rfq_line_id": lineB, "unit_rate": "18", "tax_rate": "0"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("quote B: %d %s", resp.StatusCode, body)
	}
	var quoteB struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &quoteB)
	resp, body = env.do(t, http.MethodGet, "/api/v1/rfqs/"+rfqOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total":"1800.00"`) ||
		!strings.Contains(string(body), `"lead_time_days":3`) {
		t.Fatalf("quotes: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/rfqs/"+rfqOut.Data.ID+"/comparison", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"best_unit_rate":"9.0000"`) ||
		!strings.Contains(string(body), `"supplier_name":"Quote B"`) {
		t.Fatalf("comparison: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/rfqs/"+rfqOut.Data.ID+"/award", token,
		map[string]any{"quote_id": quoteB.Data.ID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("award: %d %s", resp.StatusCode, body)
	}
	var rfqStatus string
	var rejected int
	if err := env.pool.QueryRow(ctx, `SELECT status FROM rfqs WHERE tenant_id=$1 AND id=$2`, tenantID, rfqOut.Data.ID).Scan(&rfqStatus); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM rfq_quotes WHERE tenant_id=$1 AND rfq_id=$2 AND status='rejected'`, tenantID, rfqOut.Data.ID).Scan(&rejected); err != nil {
		t.Fatal(err)
	}
	if rfqStatus != "awarded" || rejected != 1 {
		t.Fatalf("status=%s rejected=%d", rfqStatus, rejected)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='procurement.rfq_awarded'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audits = %d", audits)
	}
}

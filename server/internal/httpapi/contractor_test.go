package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestContractorOutputApprovalAndSettlementFlow(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "contractors@sewio.test", "SuperSecret123", "Contractor Owner", "Contractor Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPost, "/api/v1/contractors", token, map[string]any{
		"name": "Stitch Team A", "phone": "+919000000020", "specialty": "Stitching",
		"rate_type": "per_piece", "rate": "2",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("contractor: %d %s", resp.StatusCode, body)
	}
	var contractorOut struct {
		Data contractor `json:"data"`
	}
	if err := json.Unmarshal(body, &contractorOut); err != nil {
		t.Fatal(err)
	}
	contractorID := contractorOut.Data.ID
	if !strings.HasPrefix(contractorOut.Data.Code, "CNT-") || contractorOut.Data.RateType != "per_piece" {
		t.Fatalf("created contractor = %+v", contractorOut.Data)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/contractor-outputs", token, map[string]any{
		"contractor_id": contractorID, "operation": "Side seam stitching",
		"output_date": "2026-12-01", "quantity": "100", "rejected_quantity": "5",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("output: %d %s", resp.StatusCode, body)
	}
	var outputOut struct {
		Data contractorOutput `json:"data"`
	}
	if err := json.Unmarshal(body, &outputOut); err != nil {
		t.Fatal(err)
	}
	outputID := outputOut.Data.ID
	if outputOut.Data.Amount != "190.0000" || outputOut.Data.Status != "pending" {
		t.Fatalf("output = %+v", outputOut.Data)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/contractor-outputs/"+outputID+"/approve", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
		t.Fatalf("approve output: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/contractor-settlements", token, map[string]any{
		"contractor_id": contractorID, "period_start": "2026-12-01", "period_end": "2026-12-03",
		"deductions": "10", "notes": "Advance recovery",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settlement: %d %s", resp.StatusCode, body)
	}
	var settlementOut struct {
		Data struct {
			Settlement contractorSettlement `json:"settlement"`
			Outputs    []contractorOutput   `json:"outputs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &settlementOut); err != nil {
		t.Fatal(err)
	}
	settlement := settlementOut.Data.Settlement
	if settlement.OutputAmount != "190.0000" || settlement.Deductions != "10.0000" ||
		settlement.NetAmount != "180.0000" || settlement.Status != "draft" ||
		!strings.HasPrefix(settlement.SettlementNumber, "CS-") || len(settlementOut.Data.Outputs) != 1 {
		t.Fatalf("settlement = %+v outputs=%d", settlement, len(settlementOut.Data.Outputs))
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/contractor-settlements/"+settlement.ID+"/action", token,
		map[string]any{"action": "approve"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"approved"`) {
		t.Fatalf("approve settlement: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/contractor-settlements/"+settlement.ID+"/action", token,
		map[string]any{"action": "pay"})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"paid"`) ||
		!strings.Contains(string(body), `"paid_at"`) {
		t.Fatalf("pay settlement: %d %s", resp.StatusCode, body)
	}
	var outputStatus, settlementID string
	if err := env.pool.QueryRow(ctx, `
		SELECT status, settlement_id FROM contractor_outputs WHERE tenant_id=$1 AND id=$2`,
		tenantID, outputID).Scan(&outputStatus, &settlementID); err != nil {
		t.Fatal(err)
	}
	if outputStatus != "settled" || settlementID != settlement.ID {
		t.Fatalf("output status=%s settlement=%s", outputStatus, settlementID)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/contractor-settlements", token, map[string]any{
		"contractor_id": contractorID, "period_start": "2026-12-01", "period_end": "2026-12-03",
		"deductions": "0",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "NO_OUTPUT") {
		t.Fatalf("second settlement: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/contractor-settlements?contractor_id="+contractorID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), settlement.SettlementNumber) {
		t.Fatalf("list settlements: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action LIKE 'contractor.%'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 6 {
		t.Fatalf("contractor audit rows = %d", audits)
	}
}

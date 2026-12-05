package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGSTSubmissionCallbackRetryAndCancel(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "gstsub@sewio.test", "SuperSecret123", "GST Sub Owner", "GST Sub Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/preferences", token, map[string]any{
		"gst.state_code": "33", "gst.einvoice_provider": "cleartax",
		"gst.einvoice_client_id": "client", "gst.einvoice_client_secret": "secret",
		"gst.eway_provider": "cleartax", "gst.eway_api_key": "ewb-key",
		"gst.callback_secret": "callback-secret",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preferences: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{
		"name": "GST Doc Buyer", "customer_type": "business", "gstin": "33AAACS1234A1Z5",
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
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id": customerOut.Data.ID, "invoice_date": today, "due_date": today,
		"lines": []map[string]any{{"description": "Fabric", "hsn_code": "5208", "quantity": "10",
			"unit": "m", "unit_rate": "100", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/gst/e-invoice/submit", token, map[string]any{})
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"reference"`) {
		t.Fatalf("submit e-invoice: %d %s", resp.StatusCode, body)
	}
	var submitOut struct {
		Data struct {
			ID        string `json:"id"`
			Reference string `json:"reference"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &submitOut)
	if submitOut.Data.Reference == "" {
		t.Fatal("reference missing")
	}

	callback := map[string]any{
		"reference": submitOut.Data.Reference, "status": "generated",
		"irn": "IRN-abc123", "ack_no": "ACK-77", "ack_date": "2026-12-02T10:00:00Z",
		"signed_qr": "signed-qr-data",
	}
	raw, _ := json.Marshal(callback)
	mac := hmac.New(sha256.New, []byte("callback-secret"))
	mac.Write(raw)
	signature := hex.EncodeToString(mac.Sum(nil))

	// Invalid signature is rejected.
	bad := map[string]any{"reference": submitOut.Data.Reference, "status": "generated", "irn": "bad"}
	resp, _ = env.doWithHeaders(t, http.MethodPost, "/api/v1/webhooks/gst/cleartax", "", bad,
		map[string]string{"X-GST-Signature": "deadbeef"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad signature = %d, want 401", resp.StatusCode)
	}

	resp, body = env.doWithHeaders(t, http.MethodPost, "/api/v1/webhooks/gst/cleartax", "", callback,
		map[string]string{"X-GST-Signature": signature})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("callback: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/gst/submissions/"+submitOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"generated"`) ||
		!strings.Contains(string(body), "IRN-abc123") || !strings.Contains(string(body), "ACK-77") {
		t.Fatalf("submission detail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/gst/submissions/"+submitOut.Data.ID+"/retry", token, map[string]any{})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "ALREADY_GENERATED") {
		t.Fatalf("retry generated: %d %s", resp.StatusCode, body)
	}

	// A failed callback can be retried and then cancelled.
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceOut.Data.ID+"/gst/e-way-bill/submit", token,
		map[string]any{"transport_mode": "road", "vehicle_number": "TN33AB1234", "distance_km": 120})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit e-way bill: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &submitOut)
	failed := map[string]any{"reference": submitOut.Data.Reference, "status": "failed", "error": "vehicle number invalid"}
	rawFailed, _ := json.Marshal(failed)
	mac = hmac.New(sha256.New, []byte("callback-secret"))
	mac.Write(rawFailed)
	resp, body = env.doWithHeaders(t, http.MethodPost, "/api/v1/webhooks/gst/cleartax", "", failed,
		map[string]string{"X-GST-Signature": hex.EncodeToString(mac.Sum(nil))})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("failed callback: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/gst/submissions/"+submitOut.Data.ID+"/retry", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"queued"`) {
		t.Fatalf("retry failed submission: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/gst/submissions/"+submitOut.Data.ID+"/cancel", token, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"cancelled"`) {
		t.Fatalf("cancel submission: %d %s", resp.StatusCode, body)
	}
	var auditCount int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action LIKE 'gst.document.%'`,
		tenantID).Scan(&auditCount); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if auditCount < 4 {
		t.Fatalf("audit rows = %d", auditCount)
	}
}

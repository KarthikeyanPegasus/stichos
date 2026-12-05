package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDeliveryComplianceDocuments(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "cert@sewio.test", "SuperSecret123", "Cert Owner", "Cert Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID, orderID, deliveryID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name) VALUES ($1,'CUS-CERT','Cert Buyer') RETURNING id`,
		tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO sales_orders (tenant_id, order_number, customer_id, received_date, promised_delivery_date,
		  status, subtotal, grand_total) VALUES ($1,'SO-CERT-1',$2,$3,$3,'ready_to_dispatch',100,100) RETURNING id`,
		tenantID, customerID, date(0)).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO deliveries (tenant_id, delivery_number, order_id, delivery_date, status)
		VALUES ($1,'DEL-CERT-1',$2,$3,'planned') RETURNING id`, tenantID, orderID, date(0)).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.uploadFile(t, "/api/v1/attachments", token,
		map[string]string{"entity_type": "delivery", "entity_id": deliveryID}, "test-cert.pdf", []byte("%PDF-1.4 test certificate"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("attachment: %d %s", resp.StatusCode, body)
	}
	var attachmentOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &attachmentOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryID+"/compliance-docs", token, map[string]any{
		"doc_type": "test_certificate", "document_number": "TC-2026-001",
		"title": "Shade fastness certificate", "issuer": "SGS Labs",
		"issued_date": date(-2), "expiry_date": date(30), "result": "pass",
		"attachment_id": attachmentOut.Data.ID, "visible_to_buyer": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create doc: %d %s", resp.StatusCode, body)
	}
	var docOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &docOut)
	resp, body = env.do(t, http.MethodGet, "/api/v1/deliveries/"+deliveryID+"/compliance-docs", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"valid"`) ||
		!strings.Contains(string(body), "test-cert.pdf") || !strings.Contains(string(body), "TC-2026-001") {
		t.Fatalf("list docs: %d %s", resp.StatusCode, body)
	}
	// Expired and failed documents are surfaced clearly.
	resp, body = env.do(t, http.MethodPost, "/api/v1/deliveries/"+deliveryID+"/compliance-docs", token, map[string]any{
		"doc_type": "certificate_of_analysis", "title": "Expired analysis",
		"expiry_date": date(-1), "result": "pass", "visible_to_buyer": false,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expired doc: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/deliveries/"+deliveryID+"/compliance-docs", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"expired"`) {
		t.Fatalf("expired status: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='delivery.compliance_doc_added'`, tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 2 {
		t.Fatalf("audits = %d", audits)
	}
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/deliveries/"+deliveryID+"/compliance-docs/"+docOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete doc = %d", resp.StatusCode)
	}
	var remaining int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM dispatch_compliance_docs WHERE tenant_id=$1 AND delivery_id=$2`,
		tenantID, deliveryID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("remaining docs = %d", remaining)
	}
}

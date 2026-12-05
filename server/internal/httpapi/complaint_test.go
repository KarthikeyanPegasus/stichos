package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCustomerComplaintsAndQualityAnalytics(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "complaints@sewio.test", "SuperSecret123", "Quality Owner", "Quality Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var customerID, orderID, returnID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO customers (tenant_id, code, name) VALUES ($1,'CUS-CMP','Complaint Buyer') RETURNING id`,
		tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	today := time.Now()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO sales_orders (tenant_id, order_number, customer_id, received_date, promised_delivery_date,
		  status, subtotal, grand_total) VALUES ($1,'SO-CMP-1',$2,$3,$3,'delivered',100,100) RETURNING id`,
		tenantID, customerID, date(-10)).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customer_returns (tenant_id, return_number, customer_id, sales_order_id, return_date, reason, status)
		VALUES ($1,'RET-CMP-1',$2,$3,$4,'Shade mismatch','posted') RETURNING id`,
		tenantID, customerID, orderID, date(-5)).Scan(&returnID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO customer_return_lines (tenant_id, return_id, description, quantity, disposition)
		VALUES ($1,$2,'Fabric roll',10,'rework'), ($1,$2,'Fabric roll 2',5,'scrap')`,
		tenantID, returnID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodPost, "/api/v1/customer-complaints", token, map[string]any{
		"customer_id": customerID, "sales_order_id": orderID, "customer_return_id": returnID,
		"complaint_date": date(-4), "category": "quality", "severity": "high",
		"description": "Shade does not match the approved swatch",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("complaint: %d %s", resp.StatusCode, body)
	}
	var complaintOut struct {
		Data struct {
			ID     string `json:"id"`
			Number string `json:"complaint_number"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &complaintOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-complaints", token, map[string]any{
		"customer_id": customerID, "complaint_date": date(-2), "category": "delivery",
		"severity": "low", "description": "Delivery arrived a day late",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second complaint: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/customer-complaints?status=open", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Complaint Buyer") ||
		!strings.Contains(string(body), "RET-CMP-1") || !strings.Contains(string(body), `"severity":"high"`) {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/customer-complaints/"+complaintOut.Data.ID, token, map[string]any{
		"status": "resolved", "root_cause": "Dye lot variation",
		"corrective_action": "Added incoming shade check",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update: %d %s", resp.StatusCode, body)
	}
	var status string
	var resolvedAt *time.Time
	if err := env.pool.QueryRow(ctx, `SELECT status, resolved_at FROM customer_complaints WHERE tenant_id=$1 AND id=$2`,
		tenantID, complaintOut.Data.ID).Scan(&status, &resolvedAt); err != nil {
		t.Fatal(err)
	}
	if status != "resolved" || resolvedAt == nil {
		t.Fatalf("status=%s resolved=%v", status, resolvedAt)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/customer-quality?from="+date(-30)+"&to="+date(0), token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("analytics: %d %s", resp.StatusCode, body)
	}
	var analytics struct {
		Data struct {
			Complaints  int    `json:"complaints"`
			Open        int    `json:"open_complaints"`
			Returns     int    `json:"returns"`
			ReturnedQty string `json:"returned_quantity"`
			ByCategory  []struct {
				Category string `json:"category"`
				Count    int    `json:"count"`
			} `json:"by_category"`
			BySeverity []struct {
				Severity string `json:"severity"`
				Count    int    `json:"count"`
			} `json:"by_severity"`
			TopCustomers []struct {
				Name  string `json:"customer_name"`
				Count int    `json:"count"`
			} `json:"top_customers"`
			Dispositions struct {
				Restock string `json:"restock"`
				Rework  string `json:"rework"`
				Scrap   string `json:"scrap"`
			} `json:"dispositions"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &analytics)
	if analytics.Data.Complaints != 2 || analytics.Data.Open != 1 || analytics.Data.Returns != 1 ||
		analytics.Data.ReturnedQty != "15.000000" || analytics.Data.Dispositions.Rework != "10.000000" ||
		analytics.Data.Dispositions.Scrap != "5.000000" || len(analytics.Data.ByCategory) != 2 ||
		len(analytics.Data.BySeverity) != 2 || len(analytics.Data.TopCustomers) != 1 ||
		analytics.Data.TopCustomers[0].Count != 2 {
		t.Fatalf("analytics: %+v", analytics.Data)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/customer-complaints", token, map[string]any{
		"customer_id": customerID, "complaint_date": date(0), "category": "nope",
		"severity": "high", "description": "Invalid category",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad complaint: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action IN ('quality.complaint_created','quality.complaint_updated')`,
		tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 3 {
		t.Fatalf("audits = %d", audits)
	}
}

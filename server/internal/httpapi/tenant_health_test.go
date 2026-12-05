package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/scheduler"
)

func TestTenantHealthScoringFunnelAndInactivityAlert(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "health@sewio.test", "SuperSecret123", "Health Admin", "Health Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()
	if _, err := env.pool.Exec(ctx, `INSERT INTO platform_admins (user_id) VALUES ($1)`, reg.Data.User.ID); err != nil {
		t.Fatal(err)
	}

	var customerID string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO customers (tenant_id, code, name, status) VALUES ($1,'CUS-HLT','Health Buyer','active')
		RETURNING id`, tenantID).Scan(&customerID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO sales_orders (tenant_id, order_number, customer_id, received_date, promised_delivery_date,
		  status, priority, currency, subtotal, tax_total, grand_total)
		VALUES ($1,'ORD-HLT-1',$2,CURRENT_DATE,CURRENT_DATE+7,'confirmed','normal','INR',1000,0,1000)`,
		tenantID, customerID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO sales_invoices (tenant_id, invoice_number, customer_id, invoice_date, due_date, status,
		  currency, customer_name, subtotal, tax_total, grand_total)
		VALUES ($1,'INV-HLT-1',$2,CURRENT_DATE,CURRENT_DATE+7,'issued','INR','Health Buyer',1000,0,1000)`,
		tenantID, customerID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO onboarding_progress (tenant_id, status, completed_at)
		VALUES ($1,'completed',now())
		ON CONFLICT (tenant_id) DO UPDATE SET status='completed', completed_at=now()`, tenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE subscriptions SET status='active', trial_end=NULL WHERE tenant_id=$1`, tenantID); err != nil {
		t.Fatal(err)
	}

	resp, body := env.do(t, http.MethodGet, "/api/v1/platform/tenant-health", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health: %d %s", resp.StatusCode, body)
	}
	var health struct {
		Data struct {
			Summary tenantHealthSummary `json:"summary"`
			Tenants []tenantHealthRow   `json:"tenants"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &health); err != nil {
		t.Fatal(err)
	}
	if health.Data.Summary.Total < 1 || len(health.Data.Tenants) < 1 {
		t.Fatalf("health response = %s", body)
	}
	var row tenantHealthRow
	for _, item := range health.Data.Tenants {
		if item.TenantID == tenantID {
			row = item
		}
	}
	if row.Score < 70 || row.Band != "healthy" || row.Customers != 1 || row.Orders != 1 ||
		row.Invoices != 1 || row.OnboardingStatus != "completed" || row.Components["adoption"] != 20 {
		t.Fatalf("health row = %+v", row)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/tenant-health/"+tenantID, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"band":"healthy"`) {
		t.Fatalf("health detail: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/tenant-funnel", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"stage":"signed_up"`) ||
		!strings.Contains(string(body), `"stage":"converted_subscription"`) ||
		!strings.Contains(string(body), `"count":1`) {
		t.Fatalf("funnel: %d %s", resp.StatusCode, body)
	}

	var idleTenant string
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO tenants (slug, legal_name, display_name, status, created_at, updated_at)
		VALUES ('idle-health','Idle Health Ltd','Idle Health','active',now()-interval '60 days',now()-interval '60 days')
		RETURNING id`).Scan(&idleTenant); err != nil {
		t.Fatal(err)
	}
	worker := scheduler.NewTenantHealthWorker(env.pool)
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("health worker: %v", err)
	}
	var alerts int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM alert_events WHERE rule_key='tenant_inactivity' AND tenant_id=$1`,
		idleTenant).Scan(&alerts); err != nil {
		t.Fatal(err)
	}
	if alerts != 1 {
		t.Fatalf("inactivity alerts = %d", alerts)
	}
	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("health worker rerun: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM alert_events WHERE rule_key='tenant_inactivity' AND tenant_id=$1`,
		idleTenant).Scan(&alerts); err != nil {
		t.Fatal(err)
	}
	if alerts != 1 {
		t.Fatalf("inactivity alerts duplicated = %d", alerts)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/platform/alerts?status=open", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"tenant_id":"`+idleTenant+`"`) {
		t.Fatalf("alerts with tenant: %d %s", resp.StatusCode, body)
	}
}

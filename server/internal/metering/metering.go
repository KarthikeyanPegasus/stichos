package metering

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Metrics are the metered dimensions exposed to plans.
const (
	Records         = "records"
	OrdersMonthly   = "orders_monthly"
	MessagesMonthly = "messages_monthly"
	StorageBytes    = "storage_bytes"
)

type Usage struct {
	Records         int64 `json:"records"`
	OrdersMonthly   int64 `json:"orders_monthly"`
	MessagesMonthly int64 `json:"messages_monthly"`
	StorageBytes    int64 `json:"storage_bytes"`
}

// Compute returns live usage for a tenant. It deliberately runs against source
// tables so metering cannot drift from actual data.
func Compute(ctx context.Context, pool *pgxpool.Pool, tenantID string) (Usage, error) {
	var usage Usage
	err := pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM customers WHERE tenant_id=$1)
		+ (SELECT count(*) FROM suppliers WHERE tenant_id=$1)
		+ (SELECT count(*) FROM products WHERE tenant_id=$1)
		+ (SELECT count(*) FROM materials WHERE tenant_id=$1)
		+ (SELECT count(*) FROM sales_orders WHERE tenant_id=$1)
		+ (SELECT count(*) FROM sales_invoices WHERE tenant_id=$1),
		  (SELECT count(*) FROM sales_orders WHERE tenant_id=$1
		     AND received_date >= date_trunc('month', CURRENT_DATE)::date),
		  (SELECT count(*) FROM order_messages WHERE tenant_id=$1
		     AND created_at >= date_trunc('month', now()))
		+ (SELECT count(*) FROM customer_communications WHERE tenant_id=$1
		     AND created_at >= date_trunc('month', now())),
		  (SELECT COALESCE(sum(size_bytes),0) FROM attachments WHERE tenant_id=$1)`,
		tenantID).Scan(&usage.Records, &usage.OrdersMonthly, &usage.MessagesMonthly, &usage.StorageBytes)
	return usage, err
}

// Refresh writes the current month counters for one tenant.
func Refresh(ctx context.Context, pool *pgxpool.Pool, tenantID string) (Usage, error) {
	usage, err := Compute(ctx, pool, tenantID)
	if err != nil {
		return usage, err
	}
	period := time.Now().Format("2006-01") + "-01"
	values := []struct {
		metric   string
		quantity int64
	}{
		{Records, usage.Records},
		{OrdersMonthly, usage.OrdersMonthly},
		{MessagesMonthly, usage.MessagesMonthly},
		{StorageBytes, usage.StorageBytes},
	}
	for _, value := range values {
		if _, err := pool.Exec(ctx, `
			INSERT INTO usage_counters (tenant_id, metric, period_start, quantity, updated_at)
			VALUES ($1,$2,$3,$4,now())
			ON CONFLICT (tenant_id, metric, period_start)
			DO UPDATE SET quantity=EXCLUDED.quantity, updated_at=now()`,
			tenantID, value.metric, period, value.quantity); err != nil {
			return usage, err
		}
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO usage_events (tenant_id, metric, quantity, source)
		SELECT $1, metric, quantity, 'snapshot'
		FROM (VALUES ($2::text,$3::numeric),($4::text,$5::numeric),($6::text,$7::numeric),($8::text,$9::numeric))
		  AS v(metric, quantity)`, tenantID, Records, usage.Records, OrdersMonthly, usage.OrdersMonthly,
		MessagesMonthly, usage.MessagesMonthly, StorageBytes, usage.StorageBytes)
	return usage, err
}

// RefreshAll updates counters for every tenant.
func RefreshAll(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `SELECT id FROM tenants`)
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := Refresh(ctx, pool, id); err != nil {
			return err
		}
	}
	return nil
}

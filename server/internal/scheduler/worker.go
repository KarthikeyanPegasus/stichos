package scheduler

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
	"github.com/xuri/excelize/v2"
)

// Worker delivers scheduled CSV/XLSX exports and notifies the owner who
// created the schedule. In-app notification is the default delivery channel;
// external channels remain provider integrations.
type Worker struct {
	pool     *pgxpool.Pool
	interval time.Duration
	baseURL  string
}

type WorkerOption func(*Worker)

func WithBaseURL(baseURL string) WorkerOption {
	return func(w *Worker) { w.baseURL = strings.TrimRight(baseURL, "/") }
}

func NewWorker(pool *pgxpool.Pool, opts ...WorkerOption) *Worker {
	worker := &Worker{pool: pool, interval: 30 * time.Second}
	for _, opt := range opts {
		opt(worker)
	}
	return worker
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "scheduled_export")
			werr := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("scheduled_export", werr)
			if werr != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "scheduled export worker", "correlation_id", corrID, "error", werr)
			}
		}
	}
}

func (w *Worker) ProcessOnce(ctx context.Context) error {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	rows, err := tx.Query(ctx, `
		SELECT id, tenant_id, dataset, format, frequency, created_by, email::text
		FROM scheduled_exports
		WHERE active AND next_run_at <= now()
		ORDER BY next_run_at
		LIMIT 20
		FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return err
	}
	type schedule struct {
		id, tenantID, dataset, format, frequency string
		createdBy                                *string
		email                                    *string
	}
	var due []schedule
	for rows.Next() {
		var s schedule
		if err := rows.Scan(&s.id, &s.tenantID, &s.dataset, &s.format, &s.frequency, &s.createdBy, &s.email); err != nil {
			rows.Close()
			return err
		}
		due = append(due, s)
	}
	rows.Close()

	for _, s := range due {
		content, bytesContent, mimeType, filename, count, err := buildExport(ctx, tx, s.tenantID, s.dataset, s.format)
		if err != nil {
			return err
		}
		var exportID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO export_jobs (tenant_id, dataset, file_name, format, mime_type, status,
			                         row_count, content, content_bytea, created_by)
			VALUES ($1,$2,$3,$4,$5,'completed',$6,NULLIF($7,''),$8,$9) RETURNING id`,
			s.tenantID, s.dataset, filename, s.format, mimeType, count, content, bytesContent, s.createdBy).
			Scan(&exportID); err != nil {
			return err
		}
		if s.createdBy != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO notifications
					(tenant_id, recipient_user_id, event_key, entity_type, entity_id, title, body, priority)
				VALUES ($1,$2,'report.export.ready','export_job',$3,$4,$5,'normal')`,
				s.tenantID, *s.createdBy, exportID, "Scheduled export ready",
				fmt.Sprintf("%s export is ready: %s", s.dataset, filename)); err != nil {
				return err
			}
		}
		if s.email != nil && *s.email != "" {
			payload := map[string]any{
				"filename": filename, "dataset": s.dataset,
				"download_url": w.baseURL + "/api/v1/exports/" + exportID + "/download",
			}
			raw, _ := json.Marshal(payload)
			if _, err := tx.Exec(ctx, `
				INSERT INTO buyer_email_outbox (tenant_id, to_email, template_key, payload)
				VALUES ($1,$2::citext,'tenant.scheduled_export',$3)`,
				s.tenantID, *s.email, raw); err != nil {
				return err
			}
		}
		next := time.Now().Add(7 * 24 * time.Hour)
		switch s.frequency {
		case "daily":
			next = time.Now().Add(24 * time.Hour)
		case "monthly":
			next = time.Now().Add(30 * 24 * time.Hour)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE scheduled_exports SET last_run_at=now(), next_run_at=$2 WHERE id=$1`,
			s.id, next); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func buildExport(ctx context.Context, tx pgx.Tx, tenantID, dataset, format string) (string, []byte, string, string, int, error) {
	headers := map[string][]string{
		"customers":    {"code", "name", "phone", "email", "gstin", "status", "credit_limit", "payment_terms_days"},
		"orders":       {"order_number", "customer_name", "received_date", "promised_delivery_date", "status", "grand_total"},
		"invoices":     {"invoice_number", "customer_name", "invoice_date", "due_date", "status", "grand_total", "amount_paid"},
		"stock_ledger": {"transaction_number", "transaction_date", "transaction_type", "material_code", "material_name", "quantity", "value"},
	}[dataset]
	var query string
	switch dataset {
	case "customers":
		query = `SELECT code,name,COALESCE(phone,''),COALESCE(email::text,''),COALESCE(gstin,''),status,
		 COALESCE(credit_limit::text,''),payment_terms_days::text FROM customers WHERE tenant_id=$1 ORDER BY name`
	case "orders":
		query = `SELECT o.order_number,c.name,o.received_date::text,o.promised_delivery_date::text,o.status,
		 o.grand_total::text FROM sales_orders o JOIN customers c ON c.tenant_id=o.tenant_id AND c.id=o.customer_id
		 WHERE o.tenant_id=$1 ORDER BY o.created_at DESC`
	case "invoices":
		query = `SELECT invoice_number,customer_name,invoice_date::text,due_date::text,status,
		 grand_total::text,amount_paid::text FROM sales_invoices WHERE tenant_id=$1 ORDER BY created_at DESC`
	case "stock_ledger":
		query = `SELECT t.transaction_number,t.transaction_date::text,t.transaction_type,m.code,m.name,
		 l.quantity::text,l.value::text FROM inventory_transaction_lines l
		 JOIN inventory_transactions t ON t.tenant_id=l.tenant_id AND t.id=l.transaction_id
		 JOIN materials m ON m.tenant_id=l.tenant_id AND m.id=l.material_id
		 WHERE l.tenant_id=$1 ORDER BY t.created_at DESC`
	default:
		return "", nil, "", "", 0, fmt.Errorf("unsupported dataset %q", dataset)
	}
	rows, err := tx.Query(ctx, query, tenantID)
	if err != nil {
		return "", nil, "", "", 0, err
	}
	defer rows.Close()
	out := [][]string{headers}
	for rows.Next() {
		values := make([]string, len(headers))
		dest := make([]any, len(headers))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return "", nil, "", "", 0, err
		}
		out = append(out, values)
	}
	if err := rows.Err(); err != nil {
		return "", nil, "", "", 0, err
	}
	filename := fmt.Sprintf("%s-%s.%s", dataset, time.Now().Format("20060102"), format)
	if format == "xlsx" {
		book := excelize.NewFile()
		sheet := book.GetSheetName(0)
		for i, row := range out {
			cell, _ := excelize.CoordinatesToCellName(1, i+1)
			values := make([]any, len(row))
			for j := range row {
				values[j] = row[j]
			}
			_ = book.SetSheetRow(sheet, cell, &values)
		}
		buf, err := book.WriteToBuffer()
		_ = book.Close()
		if err != nil {
			return "", nil, "", "", 0, err
		}
		return "", buf.Bytes(), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", filename, len(out) - 1, nil
	}
	buf := &bytes.Buffer{}
	writer := csv.NewWriter(buf)
	for _, row := range out {
		if err := writer.Write(row); err != nil {
			return "", nil, "", "", 0, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", nil, "", "", 0, err
	}
	return buf.String(), nil, "text/csv", filename, len(out) - 1, nil
}

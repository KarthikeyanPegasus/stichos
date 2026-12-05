package dunning

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Rule is one reminder stage relative to the invoice due date.
type Rule struct {
	ID              string
	Name            string
	DaysOffset      int
	Enabled         bool
	TemplateSubject string
	TemplateBody    string
}

// Result summarises a dunning run.
type Result struct {
	Rules      int `json:"rules"`
	Queued     int `json:"queued"`
	Skipped    int `json:"skipped"`
	Considered int `json:"considered"`
}

type candidate struct {
	InvoiceID     string
	InvoiceNumber string
	CustomerID    string
	CustomerName  string
	Email         string
	DueDate       string
	Amount        string
	CreatedBy     string
}

var defaultRules = []struct {
	Name       string
	DaysOffset int
}{
	{Name: "Before due", DaysOffset: -3},
	{Name: "On due date", DaysOffset: 0},
	{Name: "Overdue 7 days", DaysOffset: 7},
	{Name: "Overdue 15 days", DaysOffset: 15},
}

// EnsureDefaultRules creates the standard reminder stages when a tenant has none.
func EnsureDefaultRules(ctx context.Context, tx *pgxpool.Pool, tenantID string) error {
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM dunning_rules WHERE tenant_id=$1`, tenantID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	for _, rule := range defaultRules {
		if _, err := tx.Exec(ctx, `
			INSERT INTO dunning_rules (tenant_id, name, days_offset, template_subject, template_body)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (tenant_id, name) DO NOTHING`,
			tenantID, rule.Name, rule.DaysOffset,
			"Payment reminder for invoice {{invoice_number}}",
			"Hello {{customer_name}},\n\nInvoice {{invoice_number}} for {{amount}} was due on {{due_date}} and is now {{days_overdue}} day(s) overdue. Please arrange payment.\n\nThank you."); err != nil {
			return err
		}
	}
	return nil
}

// Rules lists tenant dunning rules, creating defaults when necessary.
func Rules(ctx context.Context, pool *pgxpool.Pool, tenantID string) ([]Rule, error) {
	if err := EnsureDefaultRules(ctx, pool, tenantID); err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, `
		SELECT id, name, days_offset, enabled, template_subject, template_body
		FROM dunning_rules WHERE tenant_id=$1 ORDER BY days_offset`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var rule Rule
		if err := rows.Scan(&rule.ID, &rule.Name, &rule.DaysOffset, &rule.Enabled,
			&rule.TemplateSubject, &rule.TemplateBody); err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

// ProcessTenant queues reminders for one tenant. Dry runs count without writing.
func ProcessTenant(ctx context.Context, pool *pgxpool.Pool, tenantID string, dryRun bool) (Result, error) {
	result := Result{}
	if err := EnsureDefaultRules(ctx, pool, tenantID); err != nil {
		return result, err
	}
	rules, err := Rules(ctx, pool, tenantID)
	if err != nil {
		return result, err
	}
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		result.Rules++
		tx, err := pool.Begin(ctx)
		if err != nil {
			return result, err
		}
		rows, err := tx.Query(ctx, `
			SELECT i.id, i.invoice_number, i.customer_id::text, i.customer_name,
			       COALESCE(c.email::text,''), i.due_date::text,
			       (i.grand_total + i.debit_total - i.credit_total - i.amount_paid)::text,
			       COALESCE(i.created_by::text,'')
			FROM sales_invoices i
			LEFT JOIN customers c ON c.tenant_id=i.tenant_id AND c.id=i.customer_id
			WHERE i.tenant_id=$1 AND i.status IN ('issued','partially_paid')
			  AND (i.grand_total + i.debit_total - i.credit_total - i.amount_paid) > 0
			  AND CURRENT_DATE >= i.due_date + $2::int
			  AND NOT EXISTS (SELECT 1 FROM dunning_log l
			      WHERE l.tenant_id=i.tenant_id AND l.invoice_id=i.id AND l.rule_id=$3)
			ORDER BY i.due_date LIMIT 200`, tenantID, rule.DaysOffset, rule.ID)
		if err != nil {
			_ = tx.Rollback(ctx)
			return result, err
		}
		items := []candidate{}
		for rows.Next() {
			var item candidate
			if err := rows.Scan(&item.InvoiceID, &item.InvoiceNumber, &item.CustomerID, &item.CustomerName,
				&item.Email, &item.DueDate, &item.Amount, &item.CreatedBy); err != nil {
				rows.Close()
				_ = tx.Rollback(ctx)
				return result, err
			}
			items = append(items, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			_ = tx.Rollback(ctx)
			return result, err
		}
		for _, item := range items {
			result.Considered++
			if dryRun {
				result.Queued++
				continue
			}
			channel := "in_app"
			if item.Email != "" {
				channel = "email"
			}
			days := overdueDays(item.DueDate)
			replacements := map[string]string{
				"{{invoice_number}}": item.InvoiceNumber,
				"{{customer_name}}":  item.CustomerName,
				"{{amount}}":         item.Amount,
				"{{due_date}}":       item.DueDate,
				"{{days_overdue}}":   fmt.Sprint(days),
			}
			render := func(text string) string {
				for key, value := range replacements {
					text = strings.ReplaceAll(text, key, value)
				}
				return text
			}
			payload, _ := json.Marshal(map[string]any{
				"invoice_number": item.InvoiceNumber,
				"customer_name":  item.CustomerName,
				"amount":         item.Amount,
				"due_date":       item.DueDate,
				"days_overdue":   days,
				"subject":        render(rule.TemplateSubject),
				"message":        render(rule.TemplateBody),
			})
			if _, err := tx.Exec(ctx, `
				INSERT INTO dunning_log (tenant_id, invoice_id, rule_id, rule_name, channel, status, recipient)
				VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''))
				ON CONFLICT (tenant_id, invoice_id, rule_id) DO NOTHING`,
				tenantID, item.InvoiceID, rule.ID, rule.Name, channel,
				map[bool]string{true: "queued", false: "sent"}[channel == "email"], item.Email); err != nil {
				_ = tx.Rollback(ctx)
				return result, err
			}
			if channel == "email" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO buyer_email_outbox (tenant_id, customer_id, to_email, template_key, payload)
					VALUES ($1,$2,$3,'tenant.invoice_reminder',$4)`,
					tenantID, item.CustomerID, item.Email, payload); err != nil {
					_ = tx.Rollback(ctx)
					return result, err
				}
			}
			if item.CreatedBy != "" {
				title := "Payment reminder queued · " + item.InvoiceNumber
				body := fmt.Sprintf("%s · %s due %s", item.CustomerName, item.Amount, item.DueDate)
				if _, err := tx.Exec(ctx, `
					INSERT INTO notifications (tenant_id, recipient_user_id, event_key, entity_type, entity_id, title, body, priority)
					VALUES ($1,$2,'billing.invoice_reminder','sales_invoice',$3,$4,$5,'normal')`,
					tenantID, item.CreatedBy, item.InvoiceID, title, body); err != nil {
					_ = tx.Rollback(ctx)
					return result, err
				}
			}
			result.Queued++
		}
		if err := tx.Commit(ctx); err != nil {
			return result, err
		}
	}
	return result, nil
}

func overdueDays(dueDate string) int {
	// Dates are calendar dates, not instants. Parse in local time and compare
	// local midnights so the count is not skewed by the UTC offset before 05:30.
	parsed, err := time.ParseInLocation("2006-01-02", dueDate, time.Local)
	if err != nil {
		return 0
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	days := int(today.Sub(parsed).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

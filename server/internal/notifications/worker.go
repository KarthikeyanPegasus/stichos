package notifications

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Worker drains tenant outbox events into in-app notifications for owners and
// managers. It only writes in-app rows; external channels remain provider
// integrations.
type Worker struct {
	pool     *pgxpool.Pool
	interval time.Duration
	channels map[string]bool
}

func NewWorker(pool *pgxpool.Pool, channels ...string) *Worker {
	enabled := map[string]bool{}
	for _, channel := range channels {
		enabled[channel] = true
	}
	return &Worker{pool: pool, interval: 5 * time.Second, channels: enabled}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.process(ctx); err != nil && ctx.Err() == nil {
				slog.Error("notification worker", "error", err)
			}
		}
	}
}

// ProcessOnce runs one drain cycle. It is exported for tests and operational
// tooling; Run calls it on an interval.
func (w *Worker) ProcessOnce(ctx context.Context) error {
	return w.process(ctx)
}

type outboxEvent struct {
	ID            string
	TenantID      string
	EventKey      string
	AggregateType string
	AggregateID   string
	Payload       []byte
}

func (w *Worker) process(ctx context.Context) error {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	rows, err := tx.Query(ctx, `
		SELECT id, tenant_id, event_key, aggregate_type, aggregate_id, payload
		FROM outbox_events
		WHERE status = 'pending' AND next_attempt_at <= now()
		ORDER BY occurred_at ASC
		LIMIT 100
		FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return err
	}
	var events []outboxEvent
	for rows.Next() {
		var e outboxEvent
		if err := rows.Scan(&e.ID, &e.TenantID, &e.EventKey, &e.AggregateType, &e.AggregateID, &e.Payload); err != nil {
			rows.Close()
			return err
		}
		events = append(events, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, event := range events {
		var enabled bool
		var channelsRaw []byte
		ruleFound := true
		err := tx.QueryRow(ctx, `
			SELECT enabled, channels FROM notification_rules WHERE tenant_id=$1 AND event_key=$2`,
			event.TenantID, event.EventKey).Scan(&enabled, &channelsRaw)
		if err == pgx.ErrNoRows {
			ruleFound = false
		} else if err != nil {
			return err
		}
		if ruleFound && !enabled {
			if err := markPublished(ctx, tx, event.ID); err != nil {
				return err
			}
			continue
		}
		ruleChannels := []string{"in_app"}
		if ruleFound {
			_ = json.Unmarshal(channelsRaw, &ruleChannels)
		}

		title, body, priority, group := describe(event)
		recipients, err := tx.Query(ctx, `
			SELECT DISTINCT u.id
			FROM tenant_memberships tm
			JOIN users u ON u.id = tm.user_id
			JOIN membership_roles mr ON mr.membership_id = tm.id
			JOIN roles r ON r.id = mr.role_id
			WHERE tm.tenant_id = $1 AND tm.status = 'active' AND u.status = 'active'
			  AND r.code IN ('owner','manager')`, event.TenantID)
		if err != nil {
			return err
		}
		var userIDs []string
		for recipients.Next() {
			var id string
			if err := recipients.Scan(&id); err != nil {
				recipients.Close()
				return err
			}
			userIDs = append(userIDs, id)
		}
		recipients.Close()

		for _, userID := range userIDs {
			var inApp *bool
			if err := tx.QueryRow(ctx, `
				SELECT in_app FROM notification_preferences
				WHERE tenant_id=$1 AND user_id=$2 AND event_group=$3`,
				event.TenantID, userID, group).Scan(&inApp); err != nil && err != pgx.ErrNoRows {
				return err
			}
			if inApp != nil && !*inApp {
				continue
			}
			var notificationID string
			err := tx.QueryRow(ctx, `
				INSERT INTO notifications
					(tenant_id, recipient_user_id, event_key, entity_type, entity_id, title, body, priority)
				SELECT $1::uuid,$2::uuid,$3::varchar,$4::varchar,NULLIF($5,'')::uuid,$6::text,$7::text,$8::varchar
				WHERE NOT EXISTS (
					SELECT 1 FROM notifications
					WHERE tenant_id=$1::uuid AND recipient_user_id=$2::uuid AND event_key=$3::varchar
					  AND entity_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid
				)
				RETURNING id`,
				event.TenantID, userID, event.EventKey, event.AggregateType, event.AggregateID,
				title, body, priority).Scan(&notificationID)
			if err == pgx.ErrNoRows {
				continue
			}
			if err != nil {
				return err
			}
			for _, channel := range ruleChannels {
				if channel == "in_app" || !w.channels[channel] {
					continue
				}
				var email, phone *string
				if err := tx.QueryRow(ctx, `SELECT email::text, phone FROM users WHERE id=$1`, userID).
					Scan(&email, &phone); err != nil {
					return err
				}
				destination := ""
				if channel == "email" && email != nil {
					destination = *email
					var emailPref *bool
					if err := tx.QueryRow(ctx, `
						SELECT email FROM notification_preferences
						WHERE tenant_id=$1 AND user_id=$2 AND event_group=$3`,
						event.TenantID, userID, group).Scan(&emailPref); err != nil && err != pgx.ErrNoRows {
						return err
					}
					if emailPref != nil && !*emailPref {
						continue
					}
				} else if (channel == "sms" || channel == "whatsapp") && phone != nil {
					destination = *phone
				}
				if destination == "" {
					continue
				}
				idempotency := notificationID + ":" + channel
				if _, err := tx.Exec(ctx, `
					INSERT INTO notification_deliveries
						(tenant_id, notification_id, recipient_user_id, channel, destination_ref, idempotency_key)
					VALUES ($1,$2,$3,$4,$5,$6)
					ON CONFLICT (idempotency_key) DO NOTHING`,
					event.TenantID, notificationID, userID, channel, destination, idempotency); err != nil {
					return err
				}
			}
		}
		if err := markPublished(ctx, tx, event.ID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func markPublished(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `
		UPDATE outbox_events SET status='published', published_at=now(), attempts=attempts+1
		WHERE id=$1`, id)
	return err
}

func describe(event outboxEvent) (title, body, priority, group string) {
	var payload map[string]any
	_ = json.Unmarshal(event.Payload, &payload)

	title = "Sewio update"
	body = "Event " + event.EventKey + " was recorded."
	priority = "normal"
	group = strings.Split(event.EventKey, ".")[0]

	switch event.EventKey {
	case "order.created":
		title = "New order received"
		body = "A new sales order has been created."
		if v, ok := payload["order_number"].(string); ok {
			body = "Order " + v + " has been created."
		}
	case "order.cancelled":
		title = "Order cancelled"
		body = "An order was cancelled."
		priority = "high"
	case "order.delivery_date_changed":
		title = "Delivery date changed"
		body = "An order delivery date was rescheduled."
	case "invoice.issued":
		title = "Invoice issued"
		body = "An invoice has been issued to a customer."
	case "payment.received":
		title = "Payment received"
		body = "A customer receipt was posted."
		if v, ok := payload["amount"].(string); ok {
			body = "Payment of " + v + " was received."
		}
	case "goods_receipt.posted":
		title = "Goods received"
		body = "A goods receipt was posted to inventory."
	case "inventory.low_stock", "inventory.shortage_detected":
		title = "Stock alert"
		body = "Inventory has fallen below a configured threshold."
		priority = "high"
	case "production.work_order.released":
		title = "Work order released"
		body = "A work order is ready for production."
	case "production.entry_posted":
		title = "Production recorded"
		body = "Daily production output was posted."
	case "production.work_order.completed":
		title = "Work order completed"
		body = "A work order has been completed."
	case "qc.failed":
		title = "QC inspection failed"
		body = "An inspection recorded failed quantities."
		priority = "urgent"
	case "qc.passed":
		title = "QC inspection passed"
		body = "An inspection passed."
	case "machine.breakdown":
		title = "Machine breakdown"
		body = "A machine was reported as broken down."
		priority = "urgent"
	case "delivery.confirmed":
		title = "Delivery confirmed"
		body = "A delivery was confirmed."
	case "dispatch.created":
		title = "Delivery planned"
		body = "A new delivery was planned."
	case "expense.submitted":
		title = "Expense submitted"
		body = "An expense is awaiting approval."
	case "expense.approved":
		title = "Expense approved"
		body = "An expense was approved."
	case "expense.posted":
		title = "Expense posted"
		body = "An expense was posted."
	case "customer.return.posted":
		title = "Customer return posted"
		body = "A customer return was inspected and posted."
	case "tenant.onboarding.completed":
		title = "Workspace setup complete"
		body = "Your workspace onboarding is complete."
	}
	return title, body, priority, group
}

package notifications

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/observability"
)

// Worker drains tenant outbox events through the centralized notification
// engine. It resolves global policies and organization configuration, writes
// in-app notifications and queues external deliveries. Provider calls happen
// later in background workers so business transactions never wait on email.
type Worker struct {
	pool     *pgxpool.Pool
	interval time.Duration
	channels map[string]bool
	appURL   string
}

func NewWorker(pool *pgxpool.Pool, channels ...string) *Worker {
	enabled := map[string]bool{}
	for _, channel := range channels {
		enabled[channel] = true
	}
	return &Worker{pool: pool, interval: 5 * time.Second, channels: enabled, appURL: "http://localhost:5173"}
}

func (w *Worker) WithAppURL(appURL string) *Worker {
	w.appURL = strings.TrimRight(appURL, "/")
	return w
}

func (w *Worker) WithInterval(interval time.Duration) *Worker {
	if interval > 0 {
		w.interval = interval
	}
	return w
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, corrID := observability.WorkerContext(ctx, "notification_engine")
			err := w.process(cycleCtx)
			observability.RecordWorkerRun("notification_engine", err)
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "notification worker", "correlation_id", corrID, "error", err)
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

type recipient struct {
	ID          string
	Email       string
	Phone       string
	DisplayName string
}

func (w *Worker) resolveRecipients(ctx context.Context, tx pgx.Tx, tenantID string, res Resolution) ([]recipient, error) {
	if res.RecipientsSet && len(res.Roles) == 0 && len(res.Users) == 0 {
		return nil, nil
	}
	roles := res.Roles
	users := res.Users
	if len(roles) == 0 && len(users) == 0 {
		roles = res.Event.DefaultRoles
		if len(roles) == 0 {
			roles = []string{"owner", "manager"}
		}
	}
	if roles == nil {
		roles = []string{}
	}
	if users == nil {
		users = []string{}
	}
	rows, err := tx.Query(ctx, `
		SELECT u.id::text, u.email::text, COALESCE(u.phone,''), u.display_name
		FROM tenant_memberships tm
		JOIN users u ON u.id = tm.user_id
		WHERE tm.tenant_id=$1::uuid AND tm.status='active' AND u.status='active'
		  AND (
		    EXISTS (
		      SELECT 1 FROM membership_roles mr JOIN roles r ON r.id = mr.role_id
		      WHERE mr.membership_id = tm.id AND r.tenant_id = tm.tenant_id
		        AND r.code = ANY($2::text[])
		    )
		    OR u.id = ANY($3::uuid[])
		  )
		ORDER BY u.id`, tenantID, roles, users)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recipient
	for rows.Next() {
		var r recipient
		if err := rows.Scan(&r.ID, &r.Email, &r.Phone, &r.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type userPreferences struct {
	inApp bool
	email bool
}

func loadUserPreferences(ctx context.Context, tx pgx.Tx, tenantID, userID, group string) (userPreferences, error) {
	prefs := userPreferences{inApp: true, email: false}
	err := tx.QueryRow(ctx, `
		SELECT in_app, email FROM notification_preferences
		WHERE tenant_id=$1 AND user_id=$2 AND event_group=$3`, tenantID, userID, group).
		Scan(&prefs.inApp, &prefs.email)
	if err == pgx.ErrNoRows {
		return prefs, nil
	}
	return prefs, err
}

func (w *Worker) process(ctx context.Context) error {
	ctx, corrID := observability.WorkerContext(ctx, "notification_engine")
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
	if len(events) == 0 {
		return tx.Commit(ctx)
	}
	slog.InfoContext(ctx, "notification outbox batch", "worker", "notification_engine",
		"correlation_id", corrID, "events", len(events))
	branding := LoadGlobalBranding(ctx, tx)

	for _, event := range events {
		res, err := Resolve(ctx, tx, event.TenantID, event.EventKey)
		if err != nil {
			return err
		}
		if !res.Enabled {
			if err := markPublished(ctx, tx, event.ID); err != nil {
				return err
			}
			continue
		}
		// Serialize concurrent workers handling duplicate outbox rows for the
		// same tenant/event/entity so the in-app dedupe check is race-safe.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
			event.TenantID+"|"+event.EventKey+"|"+event.AggregateID); err != nil {
			return err
		}
		title, legacyBody, _, _ := describe(event)
		if res.Event.Registered {
			title = res.Event.Name
		}
		body := legacyBody
		priority := legacyBodyPriority(event, res)
		group := res.Event.Category
		if group == "" {
			group = strings.Split(event.EventKey, ".")[0]
		}
		eventCtx := BuildEventContext(ctx, tx, event.TenantID, event.EventKey, event.AggregateType,
			event.AggregateID, event.Payload, res.Event, title, body, w.appURL)
		eventCtx.Data["notification_title"] = title
		eventCtx.Data["notification_body"] = body

		tpl, tplErr := LoadTemplateForEvent(ctx, tx, event.TenantID, event.EventKey, res.Event, res)
		if tplErr != nil {
			slog.Warn("notification template unavailable; using plain fallback", "event", event.EventKey, "error", tplErr)
		}
		recipients, err := w.resolveRecipients(ctx, tx, event.TenantID, res)
		if err != nil {
			return err
		}
		link := ""
		if value, ok := eventCtx.Data["action_url"].(string); ok {
			link = value
		}

		for _, user := range recipients {
			prefs := userPreferences{inApp: true, email: false}
			if !res.Mandatory {
				prefs, err = loadUserPreferences(ctx, tx, event.TenantID, user.ID, group)
				if err != nil {
					return err
				}
			}
			inApp := contains(res.Channels, "in_app") && (res.Mandatory || prefs.inApp)
			// Keep a notification row even for email-only deliveries because
			// notification_deliveries references it. Hidden rows are excluded
			// from the user's inbox query.
			var entityType *string
			if event.AggregateType != "" {
				entityType = &event.AggregateType
			}
			var notificationID string
			err := tx.QueryRow(ctx, `
				INSERT INTO notifications
					(tenant_id, recipient_user_id, event_key, entity_type, entity_id, title, body, priority,
					 category, link, delivered_in_app)
				SELECT $1::uuid,$2::uuid,$3::varchar,$4::varchar,NULLIF($5,'')::uuid,$6::text,$7::text,$8::varchar,
				       $9::varchar,$10::text,$11::boolean
				WHERE NOT EXISTS (
					SELECT 1 FROM notifications
					WHERE tenant_id=$1::uuid AND recipient_user_id=$2::uuid AND event_key=$3::varchar
					  AND entity_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid
				)
				RETURNING id`,
				event.TenantID, user.ID, event.EventKey, entityType, event.AggregateID, title, body,
				priority, group, link, inApp).Scan(&notificationID)
			if err == pgx.ErrNoRows {
				continue
			}
			if err != nil {
				return err
			}
			for _, channel := range res.Channels {
				if channel == "in_app" || channel == "push" {
					continue
				}
				destination := ""
				switch channel {
				case "email":
					if !res.Mandatory && !prefs.email {
						continue
					}
					destination = strings.TrimSpace(user.Email)
				case "sms", "whatsapp":
					destination = strings.TrimSpace(user.Phone)
				}
				if destination == "" {
					continue
				}
				subject, htmlBody, textBody := title, "", body
				if channel == "email" && tplErr == nil {
					data := CloneData(eventCtx.Data)
					data["recipient_name"] = user.DisplayName
					data["recipient_email"] = user.Email
					orgBranding := branding
					if orgName, ok := data["organization_name"].(string); ok {
						orgBranding.OrganizationName = orgName
					}
					if logo, ok := data["organization_logo"].(string); ok {
						orgBranding.OrganizationLogo = logo
					}
					renderedSubject, renderedHTML, renderedText, renderErr := RenderNotification(tpl, data, orgBranding, time.Now().UTC())
					if renderErr != nil {
						slog.Warn("render staff notification template", "event", event.EventKey, "template", tpl.Key, "error", renderErr)
					} else {
						subject, htmlBody, textBody = renderedSubject, renderedHTML, renderedText
					}
				}
				idempotency := notificationID + ":" + channel
				if _, err := tx.Exec(ctx, `
					INSERT INTO notification_deliveries
						(tenant_id, notification_id, recipient_user_id, channel, destination_ref, idempotency_key,
						 template_key, rendered_subject, rendered_html, rendered_text)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
					ON CONFLICT (idempotency_key) DO NOTHING`,
					event.TenantID, notificationID, user.ID, channel, destination, idempotency,
					nullableString(tpl.Key), nullableString(subject), nullableString(htmlBody), nullableString(textBody)); err != nil {
					return err
				}
			}
		}

		// Customer-facing email is configured independently and is never sent
		// to internal employee addresses.
		if res.CustomerEnabled && res.Event.CustomerSupported && tplErr == nil && validEmail(eventCtx.CustomerEmail) {
			suppressed := false
			var count int
			if err := tx.QueryRow(ctx, `
				SELECT count(*) FROM notification_suppressions
				WHERE lower(email::text)=lower($1) AND (tenant_id IS NULL OR tenant_id=$2)`,
				eventCtx.CustomerEmail, event.TenantID).Scan(&count); err == nil {
				suppressed = count > 0
			}
			if !suppressed {
				data := CloneData(eventCtx.Data)
				data["recipient_name"] = eventCtx.CustomerName
				data["recipient_email"] = eventCtx.CustomerEmail
				// Customer emails never receive an internal workspace deep link.
				data["action_url"] = w.appURL
				orgBranding := branding
				if orgName, ok := data["organization_name"].(string); ok {
					orgBranding.OrganizationName = orgName
				}
				if logo, ok := data["organization_logo"].(string); ok {
					orgBranding.OrganizationLogo = logo
				}
				subject, htmlBody, textBody, renderErr := RenderNotification(tpl, data, orgBranding, time.Now().UTC())
				if renderErr != nil {
					slog.Warn("render customer notification template", "event", event.EventKey, "template", tpl.Key, "error", renderErr)
				} else {
					payloadJSON, _ := json.Marshal(sanitizePayloadForQueue(data))
					if _, err := tx.Exec(ctx, `
						INSERT INTO notification_queue
							(tenant_id, event_key, channel, recipient_type, recipient_ref, recipient_name, destination,
							 subject, html_body, text_body, payload, template_key, idempotency_key)
						VALUES ($1,$2,'email','customer',NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9::jsonb,$10,$11)
						ON CONFLICT (idempotency_key) DO NOTHING`,
						event.TenantID, event.EventKey, eventCtx.CustomerID, eventCtx.CustomerName, eventCtx.CustomerEmail,
						subject, htmlBody, textBody, payloadJSON, tpl.Key, event.ID+":customer:email"); err != nil {
						return err
					}
				}
			}
		}
		if err := markPublished(ctx, tx, event.ID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func sanitizePayloadForQueue(data map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range data {
		if strings.HasPrefix(key, "_") {
			continue
		}
		out[key] = value
	}
	return out
}

func nullableString(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func legacyBodyPriority(event outboxEvent, res Resolution) string {
	if res.Event.Registered && res.Event.Priority != "" {
		return res.Event.Priority
	}
	_, _, priority, _ := describe(event)
	return priority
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
	case "order.created", "order.received.inbound", "order.reordered":
		title = "New order received"
		body = "A new sales order has been created."
		if v, ok := payload["order_number"].(string); ok {
			body = "Order " + v + " has been created."
		}
	case "order.revised":
		title = "Order revised"
		body = "An order was revised."
	case "order.cancelled":
		title = "Order cancelled"
		body = "An order was cancelled."
		priority = "high"
	case "order.delivery_date_changed":
		title = "Delivery date changed"
		body = "An order delivery date was rescheduled."
	case "invoice.created":
		title = "Invoice created"
		body = "A draft invoice has been created."
	case "invoice.issued":
		title = "Invoice issued"
		body = "An invoice has been issued to a customer."
	case "payment.received":
		title = "Payment received"
		body = "A customer receipt was posted."
		if v, ok := payload["amount"].(string); ok {
			body = "Payment of " + v + " was received."
		}
	case "payment.advance_applied":
		title = "Advance applied"
		body = "A customer advance was applied to an invoice."
	case "payment.refund.requested":
		title = "Refund requested"
		body = "A customer refund was requested."
	case "goods_receipt.posted":
		title = "Goods received"
		body = "A goods receipt was posted to inventory."
	case "inventory.low_stock", "inventory.shortage_detected", "inventory.expiry_alert", "inventory.variance_threshold":
		title = "Stock alert"
		body = "Inventory requires attention."
		priority = "high"
	case "inventory.production_consumed":
		title = "Material consumed"
		body = "Material was consumed by production."
	case "production.work_order.released":
		title = "Work order released"
		body = "A work order is ready for production."
	case "production.work_order.completed":
		title = "Work order completed"
		body = "A work order has been completed."
	case "production.entry_posted":
		title = "Production recorded"
		body = "Daily production output was posted."
	case "production.stage_handoff":
		title = "Stage handoff recorded"
		body = "A work order moved to the next production stage."
	case "production.at_risk":
		title = "Production at risk"
		body = "One or more work orders are delayed."
		priority = "high"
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
	case "delivery.courier_booked":
		title = "Courier booked"
		body = "A courier was booked for a delivery."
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
	case "customer.created":
		title = "Customer created"
		body = "A customer account was added."
	case "customer.updated":
		title = "Customer updated"
		body = "Customer details were updated."
	case "customer.return.posted":
		title = "Customer return posted"
		body = "A customer return was inspected and posted."
	case "tenant.onboarding.completed":
		title = "Workspace setup complete"
		body = "Your workspace onboarding is complete."
	case "tenant.subscription_changed":
		title = "Subscription changed"
		body = "The workspace subscription changed."
	case "user.invited":
		title = "User invited"
		body = "A user was invited to the workspace."
	case "support.ticket.created":
		title = "Support ticket created"
		body = "A support ticket was opened."
	case "support.ticket.replied":
		title = "Support ticket replied"
		body = "A support ticket received a reply."
	}
	return title, body, priority, group
}

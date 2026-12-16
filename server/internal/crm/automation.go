package crm

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/notify"
	"github.com/sewio/sewio/internal/observability"
	"github.com/sewio/sewio/internal/sendlimit"
)

func (w *Worker) automationRules(ctx context.Context) map[string]any {
	rules := map[string]any{}
	var raw []byte
	if err := w.pool.QueryRow(ctx, `SELECT value FROM crm_settings WHERE key='automation_rules'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &rules)
	}
	return rules
}

func ruleBool(rules map[string]any, key string, fallback bool) bool {
	if v, ok := rules[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return fallback
}

func ruleInt(rules map[string]any, key string, fallback int) int {
	if v, ok := rules[key]; ok {
		if f, ok := v.(float64); ok {
			return int(f)
		}
	}
	return fallback
}

// ProcessEngagementAutomationOnce implements the configurable "delivered but
// no measurable engagement after N days" rule. Absence of an open is not proof
// the email was unread because open tracking is approximate.
func (w *Worker) ProcessEngagementAutomationOnce(ctx context.Context) error {
	rules := w.automationRules(ctx)
	if !ruleBool(rules, "no_engagement_followup_enabled", true) {
		return nil
	}
	days := ruleInt(rules, "no_engagement_followup_days", 3)
	if days < 0 {
		days = 3
	}
	now := w.now()
	rows, err := w.pool.Query(ctx, `
		SELECT e.id::text, e.lead_id::text, COALESCE(e.campaign_id::text,''), e.subject, e.delivered_at,
		       COALESCE(l.assigned_to::text,''), l.status_code
		FROM crm_email_logs e
		JOIN crm_leads l ON l.id=e.lead_id
		WHERE e.delivery_status='delivered' AND e.delivered_at IS NOT NULL
		  AND l.merged_into_id IS NULL AND l.converted_at IS NULL
		  AND COALESCE(l.email_opt_out, FALSE)=FALSE AND COALESCE(l.email_bounced, FALSE)=FALSE
		  AND l.replied_at IS NULL
		  AND NOT (l.status_code IN ('converted','not_interested','lost'))
		  AND e.delivered_at <= ($1::timestamptz - make_interval(days => $2))
		  AND NOT EXISTS (
		      SELECT 1 FROM crm_email_events ev
		      WHERE ev.email_log_id=e.id AND ev.event_type IN ('opened','clicked')
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM crm_automation_log al
		      WHERE al.rule_key='no_engagement_after_delivery' AND al.lead_id=l.id AND al.ref_id=e.id::text
		  )
		ORDER BY e.delivered_at LIMIT 100`, now, days)
	if err != nil {
		return err
	}
	type dueRow struct {
		emailLogID, leadID, campaignID, subject, assignee, status string
		deliveredAt                                               time.Time
	}
	var due []dueRow
	for rows.Next() {
		var r dueRow
		if err := rows.Scan(&r.emailLogID, &r.leadID, &r.campaignID, &r.subject, &r.deliveredAt, &r.assignee, &r.status); err != nil {
			rows.Close()
			return err
		}
		due = append(due, r)
	}
	rows.Close()
	for _, r := range due {
		if err := w.createNoEngagementFollowUp(ctx, r.emailLogID, r.leadID, r.assignee, r.subject, days, now); err != nil {
			slog.Warn("crm no-engagement automation failed", "lead", r.leadID, "email_log", r.emailLogID, "error", err)
		}
	}
	return nil
}

func (w *Worker) createNoEngagementFollowUp(ctx context.Context, emailLogID, leadID, assignee, subject string, days int, now time.Time) error {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var automationID string
	err = tx.QueryRow(ctx, `
		INSERT INTO crm_automation_log (lead_id, rule_key, ref_id, details)
		VALUES ($1,'no_engagement_after_delivery',$2,$3)
		ON CONFLICT (rule_key, lead_id, ref_id) DO NOTHING RETURNING id::text`,
		leadID, emailLogID, map[string]any{"email_log_id": emailLogID, "days": days}).Scan(&automationID)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if assignee == "" {
		_ = tx.QueryRow(ctx, `
			SELECT u.id::text FROM platform_admins pa JOIN users u ON u.id=pa.user_id
			WHERE u.status='active' ORDER BY pa.created_at LIMIT 1`).Scan(&assignee)
	}
	var assigneeParam any
	if assignee != "" {
		assigneeParam = assignee
	}
	title := "Follow up: no measurable engagement after email"
	notes := "Email \"" + subject + "\" was delivered " + itoa(days) + " day(s) ago with no measurable open or click. Open tracking is approximate, so treat this as a prompt, not proof the email was unread."
	due := now.Add(24 * time.Hour)
	var taskID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO crm_follow_up_tasks (lead_id, type, title, notes, assigned_to, due_at)
		VALUES ($1,'email',$2,$3,$4,$5) RETURNING id::text`,
		leadID, title, notes, assigneeParam, due).Scan(&taskID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE crm_leads SET next_follow_up_at = (
			SELECT min(due_at) FROM crm_follow_up_tasks WHERE lead_id=$1 AND status='open'
		) WHERE id=$1`, leadID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata)
		VALUES ($1,'task','Automated follow-up suggested: no measurable engagement',$2,$3)`,
		leadID, notes, map[string]any{"follow_up_id": taskID, "email_log_id": emailLogID, "rule": "no_engagement_after_delivery"}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// ProcessInternalNotificationsOnce delivers queued internal notifications
// (for example "demo link clicked" alerts for the assigned sales rep) by
// email with retry, exponential backoff and dead-letter handling.
func (w *Worker) ProcessInternalNotificationsOnce(ctx context.Context) error {
	ctx, corrID := observability.WorkerContext(ctx, "crm_internal_notification")
	policy := sendlimit.LoadPolicy(ctx, w.pool)
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	rows, err := tx.Query(ctx, `
		SELECT n.id::text, u.email::text, n.title, COALESCE(n.body,''),
		       n.attempts, COALESCE(n.max_attempts,5)
		FROM crm_internal_notifications n JOIN users u ON u.id=n.user_id
		WHERE n.status IN ('queued','processing') AND n.next_attempt_at <= now()
		ORDER BY n.created_at LIMIT 50
		FOR UPDATE OF n SKIP LOCKED`)
	if err != nil {
		return err
	}
	type notification struct {
		id, email, title, body string
		attempts, maxAttempts  int
	}
	var due []notification
	for rows.Next() {
		var n notification
		if err := rows.Scan(&n.id, &n.email, &n.title, &n.body, &n.attempts, &n.maxAttempts); err != nil {
			rows.Close()
			return err
		}
		due = append(due, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range due {
		if due[i].maxAttempts <= 0 || due[i].maxAttempts > policy.MaxAttempts {
			due[i].maxAttempts = policy.MaxAttempts
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_internal_notifications
			SET status='processing', attempts=attempts+1, locked_at=now(),
			    next_attempt_at=now() + interval '5 minutes', updated_at=now()
			WHERE id=$1`, due[i].id); err != nil {
			return err
		}
		due[i].attempts++
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if len(due) == 0 {
		return nil
	}
	slog.InfoContext(ctx, "crm internal notification batch", "worker", "crm_internal_notification",
		"correlation_id", corrID, "due", len(due), "rate_limit_per_minute", policy.RateLimitPerMinute)

	for _, n := range due {
		if w.sender == nil {
			w.retryInternalNotification(ctx, n, policy, "provider_not_configured", "email provider is not configured")
			continue
		}
		allowed, limitErr := sendlimit.Acquire(ctx, w.pool, policy.RateLimitPerMinute)
		if limitErr != nil {
			slog.ErrorContext(ctx, "crm internal notification send limit check failed", "notification_id", n.id,
				"correlation_id", corrID, "error", limitErr)
			if _, err := w.pool.Exec(ctx, `
				UPDATE crm_internal_notifications
				SET status='queued', attempts=GREATEST(attempts-1,0), locked_at=NULL,
				    next_attempt_at=date_trunc('minute', now()) + interval '1 minute', updated_at=now()
				WHERE id=$1`, n.id); err != nil {
				slog.ErrorContext(ctx, "reschedule crm internal notification", "notification_id", n.id, "error", err)
			}
			continue
		}
		if !allowed {
			observability.IncCounter("sewio_send_limit_rejections_total", map[string]string{"worker": "crm_internal_notification"}, 1)
			if _, err := w.pool.Exec(ctx, `
				UPDATE crm_internal_notifications
				SET status='queued', attempts=GREATEST(attempts-1,0), locked_at=NULL,
				    next_attempt_at=date_trunc('minute', now()) + interval '1 minute', updated_at=now()
				WHERE id=$1`, n.id); err != nil {
				slog.ErrorContext(ctx, "reschedule rate-limited crm internal notification", "notification_id", n.id, "error", err)
			}
			continue
		}
		providerID, sendErr := w.sender.Send(ctx, notify.Message{
			To: n.email, Subject: n.title, Body: n.body, Reference: "crm-internal-" + n.id,
		})
		if sendErr != nil {
			code := "delivery_retry"
			if notify.IsPermanent(sendErr) {
				code = "permanent_failure"
			}
			w.retryInternalNotification(ctx, n, policy, code, Truncate(sendErr.Error(), 500))
			continue
		}
		if _, err := w.pool.Exec(ctx, `
			UPDATE crm_internal_notifications
			SET status='sent', sent_at=now(), error=NULL, locked_at=NULL,
			    provider=$2, provider_message_id=$3, updated_at=now()
			WHERE id=$1`, n.id, w.sender.Channel(), providerID); err != nil {
			slog.ErrorContext(ctx, "record crm internal notification success", "notification_id", n.id,
				"correlation_id", corrID, "error", err)
			continue
		}
		observability.IncCounter("sewio_crm_internal_notifications_total",
			map[string]string{"status": "sent"}, 1)
		slog.InfoContext(ctx, "crm internal notification sent", "worker", "crm_internal_notification",
			"notification_id", n.id, "correlation_id", corrID, "attempts", n.attempts)
	}
	return nil
}

func (w *Worker) retryInternalNotification(ctx context.Context, n struct {
	id, email, title, body string
	attempts, maxAttempts  int
}, policy sendlimit.Policy, code, detail string) {
	permanent := code == "permanent_failure"
	if permanent || n.attempts >= n.maxAttempts {
		if _, err := w.pool.Exec(ctx, `
			UPDATE crm_internal_notifications
			SET status='dead_letter', error=$2, locked_at=NULL, dead_letter_at=now(), updated_at=now()
			WHERE id=$1`, n.id, detail); err != nil {
			slog.ErrorContext(ctx, "dead-letter crm internal notification", "notification_id", n.id, "error", err)
			return
		}
		observability.IncCounter("sewio_crm_internal_notifications_total",
			map[string]string{"status": "dead_letter", "error_code": code}, 1)
		slog.WarnContext(ctx, "crm internal notification dead-lettered", "worker", "crm_internal_notification",
			"notification_id", n.id, "correlation_id", observability.CorrelationID(ctx),
			"attempts", n.attempts, "error_code", code)
		return
	}
	backoff := sendlimit.Backoff(policy, n.attempts)
	if _, err := w.pool.Exec(ctx, `
		UPDATE crm_internal_notifications
		SET status='queued', error=$2, locked_at=NULL,
		    next_attempt_at=now() + make_interval(secs => $3), updated_at=now()
		WHERE id=$1`, n.id, detail, int(backoff.Seconds())); err != nil {
		slog.ErrorContext(ctx, "schedule crm internal notification retry", "notification_id", n.id, "error", err)
		return
	}
	observability.IncCounter("sewio_crm_internal_notifications_total",
		map[string]string{"status": "retry", "error_code": code}, 1)
	slog.WarnContext(ctx, "crm internal notification retry scheduled", "worker", "crm_internal_notification",
		"notification_id", n.id, "correlation_id", observability.CorrelationID(ctx),
		"attempts", n.attempts, "error_code", code, "backoff_seconds", int(backoff.Seconds()))
}

package crm

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/notify"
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
// (for example "demo link clicked" alerts for the assigned sales rep) by email.
func (w *Worker) ProcessInternalNotificationsOnce(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		SELECT n.id::text, u.email::text, n.title, COALESCE(n.body,'')
		FROM crm_internal_notifications n JOIN users u ON u.id=n.user_id
		WHERE n.status='queued' ORDER BY n.created_at LIMIT 50`)
	if err != nil {
		return err
	}
	type notification struct {
		id, email, title, body string
	}
	var due []notification
	for rows.Next() {
		var n notification
		if err := rows.Scan(&n.id, &n.email, &n.title, &n.body); err != nil {
			rows.Close()
			return err
		}
		due = append(due, n)
	}
	rows.Close()
	for _, n := range due {
		if w.sender == nil {
			_, _ = w.pool.Exec(ctx, `UPDATE crm_internal_notifications SET status='failed', error='provider_not_configured' WHERE id=$1`, n.id)
			continue
		}
		_, sendErr := w.sender.Send(ctx, notify.Message{To: n.email, Subject: n.title, Body: n.body, Reference: "crm-internal-" + n.id})
		if sendErr != nil {
			_, _ = w.pool.Exec(ctx, `UPDATE crm_internal_notifications SET status='failed', error=$2 WHERE id=$1`, n.id, Truncate(sendErr.Error(), 500))
			continue
		}
		_, _ = w.pool.Exec(ctx, `UPDATE crm_internal_notifications SET status='sent', sent_at=now(), error=NULL WHERE id=$1`, n.id)
	}
	return nil
}

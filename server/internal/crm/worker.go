package crm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sewio/sewio/internal/notify"
	"github.com/sewio/sewio/internal/observability"
	"github.com/sewio/sewio/internal/sendlimit"
)

// SequenceStep is one email in an automated follow-up sequence.
type SequenceStep struct {
	StepNo      int    `json:"step_no"`
	DayOffset   int    `json:"day_offset"`
	TemplateKey string `json:"template_key"`
}

// Worker runs CRM campaign email delivery and internal follow-up reminders.
// It is independent of any open admin dashboard.
type Worker struct {
	pool         *pgxpool.Pool
	sender       notify.Sender
	baseURL      string
	interval     time.Duration
	maxAttempts  int
	website      string
	now          func() time.Time
	processLimit int
}

type WorkerOption func(*Worker)

func WithSender(sender notify.Sender) WorkerOption {
	return func(w *Worker) { w.sender = sender }
}

func WithBaseURL(baseURL string) WorkerOption {
	return func(w *Worker) { w.baseURL = strings.TrimRight(baseURL, "/") }
}

func WithInterval(d time.Duration) WorkerOption {
	return func(w *Worker) { w.interval = d }
}

func WithNow(fn func() time.Time) WorkerOption {
	return func(w *Worker) { w.now = fn }
}

func NewWorker(pool *pgxpool.Pool, opts ...WorkerOption) *Worker {
	w := &Worker{
		pool:         pool,
		interval:     30 * time.Second,
		maxAttempts:  3,
		now:          time.Now,
		processLimit: 200,
		website:      "https://sewio.com",
	}
	for _, opt := range opts {
		opt(w)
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
			cycleCtx, corrID := observability.WorkerContext(ctx, "crm")
			err := w.ProcessOnce(cycleCtx)
			observability.RecordWorkerRun("crm", err)
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(cycleCtx, "crm worker", "correlation_id", corrID, "error", err)
			}
		}
	}
}

// ProcessOnce delivers due campaign emails, sends follow-up reminders, runs
// engagement automation and flushes queued internal notifications.
func (w *Worker) ProcessOnce(ctx context.Context) error {
	ctx, _ = observability.WorkerContext(ctx, "crm")
	if err := w.ProcessCampaignsOnce(ctx); err != nil {
		return err
	}
	if err := w.ProcessEngagementAutomationOnce(ctx); err != nil {
		return err
	}
	if err := w.ProcessRemindersOnce(ctx); err != nil {
		return err
	}
	if err := w.ProcessCouponExpiryOnce(ctx); err != nil {
		return err
	}
	return w.ProcessInternalNotificationsOnce(ctx)
}

type campaignRow struct {
	id, name, timezone string
	dailyLimit         int
	quietStart         int
	quietEnd           int
	steps              []SequenceStep
	couponCampaignID   *string
	openTracking       bool
	clickTracking      bool
}

// ProcessCampaignsOnce sends due sequence steps for all active campaigns.
func (w *Worker) ProcessCampaignsOnce(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `
		SELECT id, name, timezone, daily_limit, quiet_hours_start, quiet_hours_end, steps,
		       coupon_campaign_id::text, open_tracking_enabled, click_tracking_enabled
		FROM crm_campaigns WHERE status='active' ORDER BY created_at`)
	if err != nil {
		return err
	}
	var campaigns []campaignRow
	for rows.Next() {
		var c campaignRow
		var stepsRaw []byte
		if err := rows.Scan(&c.id, &c.name, &c.timezone, &c.dailyLimit, &c.quietStart, &c.quietEnd, &stepsRaw,
			&c.couponCampaignID, &c.openTracking, &c.clickTracking); err != nil {
			rows.Close()
			return err
		}
		_ = json.Unmarshal(stepsRaw, &c.steps)
		campaigns = append(campaigns, c)
	}
	rows.Close()
	for _, c := range campaigns {
		if err := w.processCampaign(ctx, c); err != nil {
			slog.Error("crm campaign processing", "campaign", c.id, "error", err)
		}
	}
	return nil
}

func findStep(steps []SequenceStep, stepNo int) (SequenceStep, bool) {
	for _, s := range steps {
		if s.StepNo == stepNo {
			return s, true
		}
	}
	return SequenceStep{}, false
}

func sortSteps(steps []SequenceStep) []SequenceStep {
	out := append([]SequenceStep(nil), steps...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].StepNo < out[j-1].StepNo; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func (w *Worker) processCampaign(ctx context.Context, c campaignRow) error {
	loc, err := ValidTimezone(c.timezone)
	if err != nil {
		loc, _ = ValidTimezone(DefaultTimezone)
	}
	now := w.now()
	if WithinQuietHours(now, loc, c.quietStart, c.quietEnd) {
		return nil
	}
	startOfDay := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
	var sentToday int
	if err := w.pool.QueryRow(ctx, `
		SELECT count(*) FROM crm_email_logs
		WHERE campaign_id=$1 AND status IN ('sent','sending') AND created_at >= $2`,
		c.id, startOfDay.UTC()).Scan(&sentToday); err != nil {
		return err
	}
	remaining := c.dailyLimit - sentToday
	if remaining <= 0 {
		return nil
	}

	rows, err := w.pool.Query(ctx, `
		SELECT r.id, r.lead_id, r.current_step, r.enrolled_at
		FROM crm_campaign_recipients r
		WHERE r.campaign_id=$1 AND r.status='active' AND r.next_send_at <= $2
		ORDER BY r.next_send_at LIMIT $3`, c.id, now, remaining)
	if err != nil {
		return err
	}
	type recipientRow struct {
		id, leadID  string
		currentStep int
		enrolledAt  time.Time
	}
	var due []recipientRow
	for rows.Next() {
		var r recipientRow
		if err := rows.Scan(&r.id, &r.leadID, &r.currentStep, &r.enrolledAt); err != nil {
			rows.Close()
			return err
		}
		due = append(due, r)
	}
	rows.Close()
	steps := sortSteps(c.steps)
	for _, r := range due {
		if err := w.processRecipient(ctx, c, r.id, r.leadID, r.currentStep, r.enrolledAt, steps, loc, now); err != nil {
			slog.Error("crm recipient processing", "recipient", r.id, "error", err)
		}
	}
	// Mark campaign complete when no active/pending recipients remain.
	_, _ = w.pool.Exec(ctx, `
		UPDATE crm_campaigns SET status='completed'
		WHERE id=$1 AND status='active'
		  AND NOT EXISTS (SELECT 1 FROM crm_campaign_recipients
		                  WHERE campaign_id=$1 AND status IN ('active','pending','paused'))`, c.id)
	return nil
}

type leadSnapshot struct {
	id, statusCode, companyName, contactName, email string
	optOut, bounced, sequencePaused, replied        bool
	assignedName, category, source                  *string
	discovery, verified, milestones                 []byte
}

func (w *Worker) loadLeadSnapshot(ctx context.Context, leadID string) (*leadSnapshot, error) {
	var l leadSnapshot
	var email *string
	var replied *time.Time
	err := w.pool.QueryRow(ctx, `
		SELECT l.id, l.status_code, c.name, COALESCE(l.contact_name,''), l.email::text,
		       l.email_opt_out, l.email_bounced, l.sequence_paused, l.replied_at,
		       u.display_name, c.business_category, l.source, l.discovery, l.discovery_verified, l.milestones
		FROM crm_leads l
		JOIN crm_companies c ON c.id=l.company_id
		LEFT JOIN users u ON u.id=l.assigned_to
		WHERE l.id=$1`, leadID).
		Scan(&l.id, &l.statusCode, &l.companyName, &l.contactName, &email,
			&l.optOut, &l.bounced, &l.sequencePaused, &replied,
			&l.assignedName, &l.category, &l.source, &l.discovery, &l.verified, &l.milestones)
	if err != nil {
		return nil, err
	}
	if email != nil {
		l.email = *email
	}
	l.replied = replied != nil
	return &l, nil
}

func (w *Worker) processRecipient(ctx context.Context, c campaignRow, recipientID, leadID string, currentStep int, enrolledAt time.Time, steps []SequenceStep, loc *time.Location, now time.Time) error {
	lead, err := w.loadLeadSnapshot(ctx, leadID)
	if err != nil {
		return err
	}
	stopOrPause := func(status, reason string) error {
		_, err := w.pool.Exec(ctx, `
			UPDATE crm_campaign_recipients SET status=$2, stop_reason=$3, updated_at=now()
			WHERE id=$1`, recipientID, status, reason)
		return err
	}
	nextStepNo := currentStep + 1
	step, ok := findStep(steps, nextStepNo)
	if !ok {
		_, err := w.pool.Exec(ctx, `UPDATE crm_campaign_recipients SET status='completed', updated_at=now() WHERE id=$1`, recipientID)
		return err
	}
	// Stop conditions.
	if StageStopStatuses(lead.statusCode) {
		return stopOrPause("stopped", "lead_"+lead.statusCode)
	}
	if lead.replied {
		return stopOrPause("stopped", "replied")
	}
	if lead.optOut {
		return stopOrPause("suppressed", "unsubscribed")
	}
	if lead.bounced {
		return stopOrPause("suppressed", "bounced")
	}
	if lead.sequencePaused {
		return stopOrPause("paused", "sequence_paused")
	}
	if lead.email == "" {
		return stopOrPause("stopped", "missing_email")
	}
	suppressed, err := w.isSuppressed(ctx, lead.email)
	if err != nil {
		return err
	}
	if suppressed {
		return stopOrPause("suppressed", "suppression_list")
	}
	// Pause while an upcoming meeting is scheduled.
	var meetingScheduled bool
	if err := w.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM crm_meetings
			WHERE lead_id=$1 AND status='scheduled'
			  AND ((meeting_date + start_time) AT TIME ZONE $3) > $2
		)`, leadID, now, loc.String()).Scan(&meetingScheduled); err != nil {
		return err
	}
	if meetingScheduled {
		return stopOrPause("paused", "meeting_scheduled")
	}

	// Load template.
	var templateID, subject, body string
	var templateActive bool
	err = w.pool.QueryRow(ctx, `
		SELECT id, subject, body, active FROM crm_email_templates WHERE key=$1`, step.TemplateKey).
		Scan(&templateID, &subject, &body, &templateActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return stopOrPause("stopped", "template_missing")
		}
		return err
	}
	if !templateActive {
		return stopOrPause("stopped", "template_inactive")
	}

	idempotencyKey := fmt.Sprintf("%s:%s:%d", c.id, leadID, step.StepNo)
	// Claim the send idempotently. Existing sent/sending rows are never resent.
	var logID string
	var attempt int
	var existingStatus string
	var coupon *CampaignCoupon
	var unsubscribeHeader string
	err = w.pool.QueryRow(ctx, `SELECT id, status, attempt_count FROM crm_email_logs WHERE idempotency_key=$1`, idempotencyKey).
		Scan(&logID, &existingStatus, &attempt)
	if err == nil {
		if existingStatus == "sent" || existingStatus == "sending" {
			return w.advanceRecipient(ctx, recipientID, leadID, step, steps, enrolledAt, loc, now)
		}
		if existingStatus == "bounced" || existingStatus == "unsubscribed" || existingStatus == "suppressed" || existingStatus == "skipped" {
			return w.advanceRecipient(ctx, recipientID, leadID, step, steps, enrolledAt, loc, now)
		}
		if existingStatus != "failed" && existingStatus != "queued" {
			return w.advanceRecipient(ctx, recipientID, leadID, step, steps, enrolledAt, loc, now)
		}
		if attempt >= w.maxAttempts {
			return stopOrPause("stopped", "send_failed")
		}
		_, err = w.pool.Exec(ctx, `
			UPDATE crm_email_logs SET status='sending', delivery_status='sending', attempt_count=attempt_count+1, updated_at=now() WHERE id=$1`, logID)
		if err != nil {
			return err
		}
		attempt++
		if c.couponCampaignID != nil && *c.couponCampaignID != "" {
			coupon = w.loadCouponForLead(ctx, leadID, *c.couponCampaignID)
		}
	} else if errors.Is(err, pgx.ErrNoRows) {
		// Coupon templates must never send without a valid assigned coupon.
		usesCouponVars := strings.Contains(subject, "{{coupon_") || strings.Contains(body, "{{coupon_")
		if usesCouponVars && (c.couponCampaignID == nil || *c.couponCampaignID == "") {
			return stopOrPause("stopped", "coupon_unavailable")
		}
		if c.couponCampaignID != nil && *c.couponCampaignID != "" {
			coupon, err = w.ensureCampaignCoupon(ctx, leadID, *c.couponCampaignID, c.id, now)
			if err != nil {
				slog.Warn("crm coupon assignment failed; email not sent", "lead", leadID, "campaign", c.id, "error", err)
				return stopOrPause("stopped", "coupon_unavailable")
			}
		}
		vars, err := w.templateVars(ctx, leadID, lead, now)
		if err != nil {
			return err
		}
		if coupon != nil {
			expiry := ""
			if coupon.ExpiresAt != nil {
				expiry = coupon.ExpiresAt.Format("02 Jan 2006")
			}
			redemptionURL := w.baseURL + "/?signup=1&coupon=" + url.QueryEscape(coupon.CouponCode)
			vars["coupon_code"] = coupon.CouponCode
			vars["coupon_discount"] = FormatCouponDiscount(coupon.DiscountType, coupon.DiscountValue)
			vars["coupon_expiry"] = expiry
			vars["coupon_campaign"] = coupon.CouponCampaign
			vars["coupon_redemption_url"] = redemptionURL
		}
		token, err := w.ensureUnsubscribeToken(ctx, leadID, lead.email)
		if err != nil {
			return err
		}
		subject = RenderTemplate(subject, vars)
		body = RenderTemplate(body, vars)
		unsubscribeURL := w.baseURL + "/api/v1/public/crm/unsubscribe/" + token
		unsubscribeHeader = unsubscribeURL
		body = UnsubscribeFooter(body, unsubscribeURL)
		openTracking := c.openTracking && w.boolSetting(ctx, "open_tracking_enabled", true)
		ttlDays := w.settingsInt(ctx, "tracking_link_ttl_days", 180)
		if ttlDays <= 0 {
			ttlDays = 180
		}
		expiresAt := now.AddDate(0, 0, ttlDays)
		trackingToken := RandomToken(24)

		tx, txErr := w.pool.Begin(ctx)
		if txErr != nil {
			return txErr
		}
		insertErr := tx.QueryRow(ctx, `
			INSERT INTO crm_email_logs
				(campaign_id, recipient_id, lead_id, template_id, template_key, to_email, subject, body,
				 status, delivery_status, idempotency_key, attempt_count, scheduled_for, created_at,
				 tracking_token, open_tracking_enabled)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'sending','sending',$9,1,$10,$10,$11,$12)
			ON CONFLICT (idempotency_key) DO NOTHING RETURNING id::text`,
			c.id, recipientID, leadID, templateID, step.TemplateKey, lead.email, subject, body,
			idempotencyKey, now, trackingToken, openTracking).Scan(&logID)
		if insertErr != nil {
			_ = tx.Rollback(ctx)
			if errors.Is(insertErr, pgx.ErrNoRows) {
				// Another worker claimed it concurrently.
				return nil
			}
			return insertErr
		}
		trackedBody, htmlBody, trackErr := w.buildTrackedContentTx(ctx, tx, c, logID, leadID, body,
			unsubscribeURL, trackingToken, openTracking, c.clickTracking, expiresAt)
		if trackErr != nil {
			_ = tx.Rollback(ctx)
			return trackErr
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_email_logs SET body=$2, html_body=$3 WHERE id=$1`, logID, trackedBody, htmlBody); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		attempt = 1
	} else {
		return err
	}

	if w.sender == nil {
		_, _ = w.pool.Exec(ctx, `
			UPDATE crm_email_logs SET status='failed', delivery_status='failed', last_error='provider_not_configured', updated_at=now() WHERE id=$1`, logID)
		_, _ = w.pool.Exec(ctx, `
			UPDATE crm_campaign_recipients SET next_send_at=$2, updated_at=now() WHERE id=$1`,
			recipientID, now.Add(15*time.Minute))
		return nil
	}
	// Fetch rendered content (for a retry the existing row already has it).
	var toEmail, renderedSubject, renderedBody, renderedHTML string
	if err := w.pool.QueryRow(ctx, `SELECT to_email::text, subject, body, COALESCE(html_body,'') FROM crm_email_logs WHERE id=$1`, logID).
		Scan(&toEmail, &renderedSubject, &renderedBody, &renderedHTML); err != nil {
		return err
	}
	policy := sendlimit.LoadPolicy(ctx, w.pool)
	allowed, limitErr := sendlimit.Acquire(ctx, w.pool, policy.RateLimitPerMinute)
	if limitErr != nil || !allowed {
		if limitErr != nil {
			slog.ErrorContext(ctx, "crm campaign send limit check failed", "email_log_id", logID,
				"correlation_id", observability.CorrelationID(ctx), "error", limitErr)
		} else {
			observability.IncCounter("sewio_send_limit_rejections_total", map[string]string{"worker": "crm_campaign"}, 1)
		}
		_, _ = w.pool.Exec(ctx, `
			UPDATE crm_email_logs SET status='queued', delivery_status='queued',
			       attempt_count=GREATEST(attempt_count-1,0), updated_at=now()
			WHERE id=$1 AND status='sending'`, logID)
		_, _ = w.pool.Exec(ctx, `
			UPDATE crm_campaign_recipients SET next_send_at=$2, updated_at=now() WHERE id=$1`,
			recipientID, now.Add(time.Minute))
		return nil
	}
	providerID, sendErr := w.sender.Send(ctx, notify.Message{
		To: toEmail, Subject: renderedSubject, Body: renderedBody, HTMLBody: renderedHTML,
		Reference: idempotencyKey, From: "", UnsubscribeURL: unsubscribeHeader,
	})
	if sendErr != nil {
		_, _ = w.pool.Exec(ctx, `
			UPDATE crm_email_logs SET status='failed', delivery_status='failed', last_error=$2, updated_at=now() WHERE id=$1`,
			logID, Truncate(sendErr.Error(), 500))
		_, _ = w.pool.Exec(ctx, `
			UPDATE crm_campaign_recipients SET next_send_at=$2, updated_at=now() WHERE id=$1`,
			recipientID, now.Add(time.Duration(attempt)*15*time.Minute))
		return nil
	}
	_, _ = w.pool.Exec(ctx, `
		UPDATE crm_email_logs SET status='sent', delivery_status='accepted', provider=$2, provider_message_id=$3, sent_at=now(),
		       last_error=NULL, updated_at=now() WHERE id=$1`, logID, w.sender.Channel(), providerID)
	slog.InfoContext(ctx, "crm campaign email accepted", "worker", "crm", "email_log_id", logID,
		"lead_id", leadID, "campaign_id", c.id, "correlation_id", observability.CorrelationID(ctx))
	if coupon == nil && c.couponCampaignID != nil && *c.couponCampaignID != "" {
		coupon = w.loadCouponForLead(ctx, leadID, *c.couponCampaignID)
	}
	if coupon != nil {
		if err := w.markCouponEmailed(ctx, coupon, leadID, logID, renderedSubject, now); err != nil {
			slog.Warn("crm coupon emailed update failed", "lead", leadID, "error", err)
		}
	}
	// Record activity and first-contacted milestone/status.
	_, _ = w.pool.Exec(ctx, `
		INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
		VALUES ($1,'email',$2,$3,$4,NULL)`,
		leadID, renderedSubject, renderedBody, map[string]any{"campaign_id": c.id, "step_no": step.StepNo, "template_key": step.TemplateKey, "email_log_id": logID})
	_, _ = w.pool.Exec(ctx, `
		UPDATE crm_leads SET last_contacted_at=now(),
		       milestones = milestones || jsonb_build_object('first_contacted',
		           COALESCE(milestones->>'first_contacted', to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')))
		WHERE id=$1`, leadID)
	var prevStatus string
	if err := w.pool.QueryRow(ctx, `SELECT status_code FROM crm_leads WHERE id=$1`, leadID).Scan(&prevStatus); err == nil &&
		(prevStatus == "new" || prevStatus == "research_pending" || prevStatus == "contact_identified") {
		if _, err := w.pool.Exec(ctx, `UPDATE crm_leads SET status_code='first_email_sent' WHERE id=$1`, leadID); err == nil {
			_, _ = w.pool.Exec(ctx, `
				INSERT INTO crm_lead_status_history (lead_id, from_status_code, to_status_code, reason)
				VALUES ($1,$2,'first_email_sent','Automated sequence email sent')`, leadID, prevStatus)
		}
	}
	return w.advanceRecipient(ctx, recipientID, leadID, step, steps, enrolledAt, loc, now)
}

func (w *Worker) boolSetting(ctx context.Context, key string, fallback bool) bool {
	var raw []byte
	if err := w.pool.QueryRow(ctx, `SELECT value FROM crm_settings WHERE key=$1`, key).Scan(&raw); err != nil {
		return fallback
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	return fallback
}

// loadCouponForLead returns an existing coupon assignment for a lead/coupon
// campaign without creating anything (used on retries).
func (w *Worker) loadCouponForLead(ctx context.Context, leadID, couponCampaignID string) *CampaignCoupon {
	var c CampaignCoupon
	var expires *time.Time
	var emailedAt *time.Time
	err := w.pool.QueryRow(ctx, `
		SELECT c.id::text, c.code, cc.name, cc.discount_type, cc.discount_value::float8,
		       a.id::text, c.expires_at, a.emailed_at
		FROM crm_coupons c
		JOIN crm_coupon_campaigns cc ON cc.id=c.coupon_campaign_id
		JOIN crm_coupon_assignments a ON a.coupon_id=c.id AND a.lead_id=$2
		WHERE c.coupon_campaign_id=$1 AND c.lead_id=$2
		ORDER BY c.created_at DESC LIMIT 1`, couponCampaignID, leadID).
		Scan(&c.CouponID, &c.CouponCode, &c.CouponCampaign, &c.DiscountType, &c.DiscountValue,
			&c.AssignmentID, &expires, &emailedAt)
	if err != nil {
		return nil
	}
	c.ExpiresAt = expires
	c.EmailedBefore = emailedAt != nil
	return &c
}

// buildTrackedContentTx rewrites validated destination URLs to opaque click
// tracking links and builds the HTML body with an optional open pixel.
func (w *Worker) buildTrackedContentTx(ctx context.Context, tx pgx.Tx, c campaignRow, logID, leadID, body, unsubscribeURL, trackingToken string, openTracking, clickTracking bool, expiresAt time.Time) (string, string, error) {
	trackedBody := body
	if clickTracking {
		replacements := map[string]string{}
		var replaceErr error
		trackedBody = trackedURLPattern.ReplaceAllStringFunc(body, func(raw string) string {
			if replaceErr != nil {
				return raw
			}
			trimmed := strings.TrimRight(raw, ".,;:!?)")
			suffix := raw[len(trimmed):]
			if trimmed == unsubscribeURL || strings.HasPrefix(trimmed, w.baseURL+"/api/v1/public/crm/unsubscribe/") {
				return raw
			}
			if existing, ok := replacements[trimmed]; ok {
				return existing + suffix
			}
			destination, err := ValidateDestinationURL(trimmed)
			if err != nil {
				replaceErr = err
				return raw
			}
			linkToken := RandomToken(24)
			couponCode := ExtractCouponFromURL(destination)
			var storedToken string
			err = tx.QueryRow(ctx, `
				INSERT INTO crm_email_tracking_links
					(email_log_id, lead_id, campaign_id, original_url, token, coupon_code, expires_at)
				VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7)
				ON CONFLICT (email_log_id, original_url) DO UPDATE SET original_url=EXCLUDED.original_url
				RETURNING token`,
				logID, leadID, c.id, destination, linkToken, couponCode, expiresAt).Scan(&storedToken)
			if err != nil {
				replaceErr = err
				return raw
			}
			tracked := w.baseURL + "/api/v1/public/crm/track/click/" + storedToken
			replacements[trimmed] = tracked
			return tracked + suffix
		})
		if replaceErr != nil {
			return "", "", replaceErr
		}
	}
	htmlBody := BuildHTMLBody(trackedBody)
	if openTracking {
		pixel := w.baseURL + "/api/v1/public/crm/track/open/" + trackingToken + ".gif"
		htmlBody += "\n" + `<img src="` + pixel + `" width="1" height="1" alt="" style="display:none;border:0" />`
	}
	return trackedBody, htmlBody, nil
}

func (w *Worker) advanceRecipient(ctx context.Context, recipientID, leadID string, step SequenceStep, steps []SequenceStep, enrolledAt time.Time, loc *time.Location, now time.Time) error {
	next, ok := findStep(steps, step.StepNo+1)
	if !ok {
		_, err := w.pool.Exec(ctx, `
			UPDATE crm_campaign_recipients SET status='completed', current_step=$2, updated_at=now()
			WHERE id=$1`, recipientID, step.StepNo)
		return err
	}
	nextAt := enrolledAt.Add(time.Duration(next.DayOffset) * 24 * time.Hour)
	if nextAt.Before(now) {
		nextAt = now
	}
	nextAt = NextAllowedSendTime(nextAt, loc, 0, 0)
	_, err := w.pool.Exec(ctx, `
		UPDATE crm_campaign_recipients SET current_step=$2, next_send_at=$3, updated_at=now()
		WHERE id=$1`, recipientID, step.StepNo, nextAt)
	return err
}

func (w *Worker) isSuppressed(ctx context.Context, email string) (bool, error) {
	var suppressed bool
	err := w.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM crm_unsubscribes WHERE email=$1::citext AND COALESCE(reason,'') <> '')
		    OR EXISTS(SELECT 1 FROM crm_suppressions WHERE email=$1::citext)`, email).Scan(&suppressed)
	return suppressed, err
}

func (w *Worker) ensureUnsubscribeToken(ctx context.Context, leadID, email string) (string, error) {
	var token string
	err := w.pool.QueryRow(ctx, `
		INSERT INTO crm_unsubscribes (email, lead_id, token)
		VALUES ($1::citext, $2, $3)
		ON CONFLICT (email) DO UPDATE SET lead_id=COALESCE(crm_unsubscribes.lead_id, EXCLUDED.lead_id)
		RETURNING token`, email, leadID, RandomToken(24)).Scan(&token)
	return token, err
}

func (w *Worker) settingsInt(ctx context.Context, key string, fallback int) int {
	var raw []byte
	if err := w.pool.QueryRow(ctx, `SELECT value FROM crm_settings WHERE key=$1`, key).Scan(&raw); err != nil {
		return fallback
	}
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	return fallback
}

func (w *Worker) settingsString(ctx context.Context, key, fallback string) string {
	var raw []byte
	if err := w.pool.QueryRow(ctx, `SELECT value FROM crm_settings WHERE key=$1`, key).Scan(&raw); err != nil {
		return fallback
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s
	}
	return fallback
}

func (w *Worker) templateVars(ctx context.Context, leadID string, lead *leadSnapshot, now time.Time) (map[string]string, error) {
	vars := map[string]string{
		"company_name":      lead.companyName,
		"contact_name":      lead.contactName,
		"sewio_website":     w.settingsString(ctx, "sewio_website", w.website),
		"offer_name":        "",
		"offered_price":     "",
		"demo_date":         "",
		"trial_expiry_date": "",
		"sales_contact":     "Sewio Sales Team",
	}
	if lead.assignedName != nil && strings.TrimSpace(*lead.assignedName) != "" {
		vars["sales_contact"] = *lead.assignedName
	}
	// Latest offer values.
	var offerName, offeredPrice string
	var validUntil *time.Time
	if err := w.pool.QueryRow(ctx, `
		SELECT offer_name, offered_price::text, valid_until FROM crm_offers
		WHERE lead_id=$1 ORDER BY created_at DESC LIMIT 1`, leadID).
		Scan(&offerName, &offeredPrice, &validUntil); err == nil {
		vars["offer_name"] = offerName
		vars["offered_price"] = offeredPrice
	}
	// Next scheduled meeting.
	var meetingDate time.Time
	if err := w.pool.QueryRow(ctx, `
		SELECT meeting_date FROM crm_meetings
		WHERE lead_id=$1 AND status='scheduled' AND meeting_date >= CURRENT_DATE
		ORDER BY meeting_date, start_time LIMIT 1`, leadID).Scan(&meetingDate); err == nil {
		vars["demo_date"] = meetingDate.Format("2006-01-02")
	}
	// Trial expiry stored in discovery when confirmed.
	var discovery map[string]any
	_ = json.Unmarshal(lead.discovery, &discovery)
	if v := StringValue(discovery["trial_expiry_date"]); v != "" {
		vars["trial_expiry_date"] = v
	} else if offerName != "" && validUntil != nil {
		vars["trial_expiry_date"] = validUntil.Format("2006-01-02")
	}
	return vars, nil
}

// ProcessRemindersOnce sends upcoming/overdue internal reminders to platform
// administrators, deduplicated per follow-up task and reminder kind.
func (w *Worker) ProcessRemindersOnce(ctx context.Context) error {
	hours := w.settingsInt(ctx, "reminder_hours_before", 24)
	now := w.now()
	rows, err := w.pool.Query(ctx, `
		SELECT f.id, f.lead_id, f.title, f.due_at, COALESCE(c.name,''), COALESCE(l.contact_name,''),
		       CASE WHEN f.due_at < $1 THEN 'overdue' ELSE 'upcoming' END AS kind
		FROM crm_follow_up_tasks f
		JOIN crm_leads l ON l.id=f.lead_id
		JOIN crm_companies c ON c.id=l.company_id
		WHERE f.status='open'
		  AND ((f.reminder_at IS NOT NULL AND f.reminder_at <= $1)
		       OR (f.reminder_at IS NULL AND f.due_at <= $1 + make_interval(hours => $2)))
		ORDER BY f.due_at LIMIT 200`, now, hours)
	if err != nil {
		return err
	}
	type reminder struct {
		id, leadID, title, kind, companyName, contactName string
		dueAt                                             time.Time
	}
	var due []reminder
	for rows.Next() {
		var r reminder
		if err := rows.Scan(&r.id, &r.leadID, &r.title, &r.dueAt, &r.companyName, &r.contactName, &r.kind); err != nil {
			rows.Close()
			return err
		}
		due = append(due, r)
	}
	rows.Close()
	if len(due) == 0 {
		return nil
	}
	// Platform admin recipients.
	adminRows, err := w.pool.Query(ctx, `
		SELECT u.id, u.email::text FROM platform_admins pa JOIN users u ON u.id=pa.user_id
		WHERE u.status='active'`)
	if err != nil {
		return err
	}
	type admin struct{ id, email string }
	var admins []admin
	for adminRows.Next() {
		var a admin
		if err := adminRows.Scan(&a.id, &a.email); err != nil {
			adminRows.Close()
			return err
		}
		admins = append(admins, a)
	}
	adminRows.Close()
	if len(admins) == 0 {
		return nil
	}
	for _, r := range due {
		for _, a := range admins {
			if w.sender != nil {
				policy := sendlimit.LoadPolicy(ctx, w.pool)
				allowed, limitErr := sendlimit.Acquire(ctx, w.pool, policy.RateLimitPerMinute)
				if limitErr != nil {
					slog.ErrorContext(ctx, "crm reminder send limit check failed", "follow_up_id", r.id,
						"correlation_id", observability.CorrelationID(ctx), "error", limitErr)
					return nil
				}
				if !allowed {
					observability.IncCounter("sewio_send_limit_rejections_total", map[string]string{"worker": "crm_reminder"}, 1)
					return nil
				}
			}
			var deliveryID string
			err := w.pool.QueryRow(ctx, `
				INSERT INTO crm_reminder_deliveries (follow_up_id, kind, recipient_email, recipient_user_id)
				VALUES ($1,$2,$3::citext,$4)
				ON CONFLICT (follow_up_id, kind, recipient_email) DO NOTHING RETURNING id`,
				r.id, r.kind, a.email, a.id).Scan(&deliveryID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					continue // already sent
				}
				return err
			}
			kicker := "Upcoming follow-up"
			if r.kind == "overdue" {
				kicker = "Overdue follow-up"
			}
			subject := fmt.Sprintf("%s: %s - %s", kicker, r.companyName, r.title)
			body := fmt.Sprintf("%s is due at %s.\n\nLead: %s\nContact: %s\nTask: %s\n\nOpen the Sales & CRM console to review and complete it.",
				kicker, r.dueAt.In(time.FixedZone("IST", 5*3600+1800)).Format("02 Jan 2006 15:04"),
				r.companyName, r.contactName, r.title)
			idempotencyKey := fmt.Sprintf("reminder:%s:%s:%s", r.id, r.kind, a.id)
			// Email log gives a unified delivery log; dedupe with the reminder insert.
			var logID string
			_ = w.pool.QueryRow(ctx, `
				INSERT INTO crm_email_logs (lead_id, to_email, subject, body, status, delivery_status, idempotency_key, attempt_count, scheduled_for)
				VALUES ($1,$2::citext,$3,$4,'queued','queued',$5,1,now())
				ON CONFLICT (idempotency_key) DO NOTHING RETURNING id`,
				r.leadID, a.email, subject, body, idempotencyKey).Scan(&logID)
			if w.sender == nil {
				_, _ = w.pool.Exec(ctx, `UPDATE crm_reminder_deliveries SET status='failed', error='provider_not_configured' WHERE id=$1`, deliveryID)
				if logID != "" {
					_, _ = w.pool.Exec(ctx, `UPDATE crm_email_logs SET status='failed', delivery_status='failed', last_error='provider_not_configured' WHERE id=$1`, logID)
				}
				continue
			}
			providerID, sendErr := w.sender.Send(ctx, notify.Message{To: a.email, Subject: subject, Body: body, Reference: idempotencyKey})
			if sendErr != nil {
				_, _ = w.pool.Exec(ctx, `UPDATE crm_reminder_deliveries SET status='failed', error=$2 WHERE id=$1`, deliveryID, Truncate(sendErr.Error(), 500))
				if logID != "" {
					_, _ = w.pool.Exec(ctx, `UPDATE crm_email_logs SET status='failed', delivery_status='failed', last_error=$2 WHERE id=$1`, logID, Truncate(sendErr.Error(), 500))
				}
				continue
			}
			_, _ = w.pool.Exec(ctx, `UPDATE crm_reminder_deliveries SET status='sent', sent_at=now() WHERE id=$1`, deliveryID)
			if logID != "" {
				_, _ = w.pool.Exec(ctx, `UPDATE crm_email_logs SET status='sent', delivery_status='accepted', provider=$2, provider_message_id=$3, sent_at=now(), last_error=NULL WHERE id=$1`,
					logID, w.sender.Channel(), providerID)
			}
		}
	}
	return nil
}

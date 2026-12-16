package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/crm"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/observability"
)

// recalculateEngagementScore computes the separate engagement score from
// tracked actions using configurable engagement weights. It never changes the
// company-fit score.
func recalculateEngagementScore(ctx context.Context, q crmQuerier, leadID string) (int, error) {
	var delivered, opened, pricing, demo, signupVisited, trial, couponRedeemed, payment bool
	err := q.QueryRow(ctx, `
		SELECT
			EXISTS(SELECT 1 FROM crm_email_events e WHERE e.lead_id=l.id AND e.event_type='delivered')
			  OR EXISTS(SELECT 1 FROM crm_email_logs el WHERE el.lead_id=l.id AND el.delivered_at IS NOT NULL),
			EXISTS(SELECT 1 FROM crm_email_events e WHERE e.lead_id=l.id AND e.event_type='opened' AND NOT e.is_suspected_automated),
			EXISTS(SELECT 1 FROM crm_email_clicks c WHERE c.lead_id=l.id
			       AND (lower(c.destination_url) LIKE '%pricing%' OR lower(c.destination_url) LIKE '%plans%' OR lower(c.destination_url) LIKE '%/price%'))
			  OR EXISTS(SELECT 1 FROM crm_email_events e WHERE e.lead_id=l.id AND e.event_type='clicked'
			            AND (lower(COALESCE(e.url,'')) LIKE '%pricing%' OR lower(COALESCE(e.url,'')) LIKE '%plans%' OR lower(COALESCE(e.url,'')) LIKE '%/price%')),
			EXISTS(SELECT 1 FROM crm_email_clicks c WHERE c.lead_id=l.id AND lower(c.destination_url) LIKE '%demo%')
			  OR EXISTS(SELECT 1 FROM crm_email_events e WHERE e.lead_id=l.id AND e.event_type='clicked' AND lower(COALESCE(e.url,'')) LIKE '%demo%'),
			EXISTS(SELECT 1 FROM crm_email_events e WHERE e.lead_id=l.id AND e.event_type='signup_page_visited')
			  OR EXISTS(SELECT 1 FROM crm_email_clicks c WHERE c.lead_id=l.id
			            AND (lower(c.destination_url) LIKE '%signup%' OR lower(c.destination_url) LIKE '%register%' OR lower(c.destination_url) LIKE '%coupon%')),
			(l.milestones ? 'trial_started')
			  OR EXISTS(SELECT 1 FROM subscriptions s WHERE s.tenant_id=l.conversion_tenant_id AND s.status IN ('trial','active')),
			EXISTS(SELECT 1 FROM crm_coupon_redemptions r
			       WHERE (r.lead_id=l.id OR (l.conversion_tenant_id IS NOT NULL AND r.tenant_id=l.conversion_tenant_id))
			         AND r.redemption_status IN ('redeemed','payment_completed'))
			  OR EXISTS(SELECT 1 FROM crm_coupon_assignments a WHERE a.lead_id=l.id AND a.status='redeemed'),
			COALESCE((l.milestones ? 'first_payment_received'), FALSE) OR COALESCE(l.payment_status,'')='paid'
			  OR EXISTS(SELECT 1 FROM crm_coupon_redemptions r
			            WHERE (r.lead_id=l.id OR (l.conversion_tenant_id IS NOT NULL AND r.tenant_id=l.conversion_tenant_id))
			              AND r.payment_status='paid')
		FROM crm_leads l WHERE l.id=$1`, leadID).
		Scan(&delivered, &opened, &pricing, &demo, &signupVisited, &trial, &couponRedeemed, &payment)
	if err != nil {
		return 0, err
	}
	weights := map[string]int{}
	enabled := map[string]bool{}
	rows, err := q.Query(ctx, `SELECT factor_key, weight, enabled FROM crm_scoring_weights WHERE score_type='engagement'`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var key string
		var weight int
		var en bool
		if err := rows.Scan(&key, &weight, &en); err != nil {
			rows.Close()
			return 0, err
		}
		weights[key] = weight
		enabled[key] = en
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	factors := map[string]bool{
		"engagement_email_delivered":   delivered,
		"engagement_email_opened":      opened,
		"engagement_pricing_clicked":   pricing,
		"engagement_demo_clicked":      demo,
		"engagement_signup_visited":    signupVisited,
		"engagement_trial_started":     trial,
		"engagement_coupon_redeemed":   couponRedeemed,
		"engagement_payment_completed": payment,
	}
	score := crm.Score(weights, enabled, factors)
	if _, err := q.Exec(ctx, `
		UPDATE crm_leads SET engagement_score=$2, engagement_score_updated_at=now() WHERE id=$1`, leadID, score); err != nil {
		return 0, err
	}
	return score, nil
}

func crmLogEmailActivityOnce(ctx context.Context, q crmQuerier, leadID, emailLogID, activityType, subject, body string, extra map[string]any) error {
	if leadID == "" {
		return nil
	}
	meta := map[string]any{"email_log_id": emailLogID}
	for k, v := range extra {
		meta[k] = v
	}
	raw, _ := json.Marshal(meta)
	_, err := q.Exec(ctx, `
		INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata)
		SELECT $1::uuid,$2::varchar,$3::varchar,NULLIF($4,'')::text,$5::jsonb
		WHERE NOT EXISTS (
			SELECT 1 FROM crm_lead_activities
			WHERE lead_id=$1::uuid AND activity_type=$2::varchar AND metadata->>'email_log_id'=$6
		)`, leadID, activityType, subject, body, string(raw), emailLogID)
	return err
}

func crmLogActivity(ctx context.Context, q crmQuerier, leadID, activityType, subject, body string, extra map[string]any, createdBy *string) error {
	if leadID == "" {
		return nil
	}
	meta := extra
	if meta == nil {
		meta = map[string]any{}
	}
	raw, _ := json.Marshal(meta)
	_, err := q.Exec(ctx, `
		INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata, created_by)
		VALUES ($1::uuid,$2::varchar,$3::varchar,NULLIF($4,'')::text,$5::jsonb,$6::uuid)`,
		leadID, activityType, subject, body, string(raw), createdBy)
	return err
}

// handleCRMTrackOpen records an email open from the unique tracking pixel and
// always returns a transparent 1x1 GIF. Open events are approximate signals.
func (a *API) handleCRMTrackOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/gif")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	token := strings.TrimSuffix(r.PathValue("token"), ".gif")
	if token == "" {
		_, _ = w.Write(crm.TransparentGIF)
		return
	}
	now := time.Now()
	userAgent := crm.Truncate(r.UserAgent(), 500)
	ipHash := hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs))
	automated := crm.IsAutomatedUserAgent(userAgent)

	var logID, leadID, campaignID string
	var createdAt time.Time
	var openEnabled bool
	err := a.pool.QueryRow(r.Context(), `
		SELECT id::text, COALESCE(lead_id::text,''), COALESCE(campaign_id::text,''), created_at, open_tracking_enabled
		FROM crm_email_logs WHERE tracking_token=$1`, token).
		Scan(&logID, &leadID, &campaignID, &createdAt, &openEnabled)
	if err == nil && openEnabled {
		settings, _ := loadCRMSettings(r.Context(), a.pool)
		ttlDays := settingInt(settings, "tracking_link_ttl_days", 180)
		if ttlDays <= 0 || now.Before(createdAt.AddDate(0, 0, ttlDays)) {
			_ = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
				var eventID string
				if err := tx.QueryRow(r.Context(), `
					INSERT INTO crm_email_events
						(email_log_id, lead_id, campaign_id, event_type, event_source, user_agent, ip_hash, is_suspected_automated, occurred_at)
					VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,'opened','pixel',$4,$5,$6,$7)
					RETURNING id::text`,
					logID, leadID, campaignID, userAgent, ipHash, automated, now).Scan(&eventID); err != nil {
					return err
				}
				if _, err := tx.Exec(r.Context(), `
					UPDATE crm_email_logs
					SET first_opened_at=COALESCE(first_opened_at, $2), last_opened_at=$2, updated_at=now()
					WHERE id=$1`, logID, now); err != nil {
					return err
				}
				if leadID != "" {
					body := "Tracking pixel requested. Opens are approximate; privacy proxies and scanners can affect attribution."
					if automated {
						body = "Tracking pixel requested with a user agent associated with a privacy proxy or automated scanner; attribution is uncertain."
					}
					if err := crmLogEmailActivityOnce(r.Context(), tx, leadID, logID, "email_opened", "Email opened (estimated)", body,
						map[string]any{"event_id": eventID, "suspected_automated": automated, "campaign_id": campaignID}); err != nil {
						return err
					}
					if _, err := recalculateEngagementScore(r.Context(), tx, leadID); err != nil {
						return err
					}
				}
				return nil
			})
		}
	}
	_, _ = w.Write(crm.TransparentGIF)
}

func automationRuleBool(rules map[string]any, key string, fallback bool) bool {
	if v, ok := rules[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return fallback
}

// applyClickAutomationTx reacts to meaningful link clicks using configurable
// automation rules. It is called from the click redirect and provider click
// events; dedupe rows prevent duplicate tasks/notifications.
func applyClickAutomationTx(ctx context.Context, tx pgx.Tx, leadID, destination, refID string, now time.Time) error {
	if leadID == "" {
		return nil
	}
	settings, _ := loadCRMSettings(ctx, tx)
	rules, _ := settings["automation_rules"].(map[string]any)
	linkType := crm.ClassifyLink(destination)
	if linkType != "pricing" && linkType != "demo" {
		return nil
	}
	if linkType == "pricing" && !automationRuleBool(rules, "pricing_click_creates_task", true) {
		return nil
	}
	if linkType == "demo" && !automationRuleBool(rules, "demo_click_notifies_rep", true) {
		return nil
	}
	var companyName, assignee string
	if err := tx.QueryRow(ctx, `
		SELECT c.name, COALESCE(l.assigned_to::text,'')
		FROM crm_leads l JOIN crm_companies c ON c.id=l.company_id WHERE l.id=$1`, leadID).
		Scan(&companyName, &assignee); err != nil {
		return nil
	}
	ruleKey := "pricing_click_followup"
	if linkType == "demo" {
		ruleKey = "demo_click_notify"
	}
	var automationID string
	err := tx.QueryRow(ctx, `
		INSERT INTO crm_automation_log (lead_id, rule_key, ref_id, details)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (rule_key, lead_id, ref_id) DO NOTHING RETURNING id::text`,
		leadID, ruleKey, refID, map[string]any{"url": destination, "link_type": linkType}).Scan(&automationID)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if linkType == "pricing" {
		if assignee == "" {
			_ = tx.QueryRow(ctx, `
				SELECT u.id::text FROM platform_admins pa JOIN users u ON u.id=pa.user_id
				WHERE u.status='active' ORDER BY pa.created_at LIMIT 1`).Scan(&assignee)
		}
		var assigneeParam any
		if assignee != "" {
			assigneeParam = assignee
		}
		due := now.Add(24 * time.Hour)
		var taskID string
		title := "Follow up: pricing link clicked"
		notes := "The prospect clicked a pricing/plans link: " + destination
		if err := tx.QueryRow(ctx, `
			INSERT INTO crm_follow_up_tasks (lead_id, type, title, notes, assigned_to, due_at)
			VALUES ($1,'commercial_discussion',$2,$3,$4,$5) RETURNING id::text`,
			leadID, title, notes, assigneeParam, due).Scan(&taskID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_leads SET next_follow_up_at=(
				SELECT min(due_at) FROM crm_follow_up_tasks WHERE lead_id=$1 AND status='open'
			) WHERE id=$1`, leadID); err != nil {
			return err
		}
		if err := crmLogActivity(ctx, tx, leadID, "task", "Automated follow-up created: pricing link clicked", notes,
			map[string]any{"follow_up_id": taskID, "rule": ruleKey, "url": destination}, nil); err != nil {
			return err
		}
		return nil
	}
	// Demo link clicked: notify the assigned sales representative.
	if assignee != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO crm_internal_notifications (user_id, lead_id, kind, title, body)
			VALUES ($1,$2,'demo_click',$3,$4)`,
			assignee, leadID, "Demo link clicked: "+companyName,
			"The prospect clicked a product demo link: "+destination+". Follow up while interest is fresh."); err != nil {
			return err
		}
	}
	return crmLogActivity(ctx, tx, leadID, "task", "Demo link clicked",
		"Prospect clicked demo link: "+destination, map[string]any{"rule": ruleKey, "url": destination}, nil)
}

// handleCRMTrackClick records an opaque link click and redirects to the
// server-validated destination. No lead ID, email or personal data appears in
// the tracking URL.
func (a *API) handleCRMTrackClick(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	now := time.Now()
	userAgent := crm.Truncate(r.UserAgent(), 500)
	ipHash := hashIP(clientIP(r, a.cfg.TrustedProxyCIDRs))
	automated := crm.IsAutomatedUserAgent(userAgent)

	var linkID, originalURL, couponCode *string
	var expiresAt time.Time
	var emailLogID, leadID, campaignID string
	err := a.pool.QueryRow(r.Context(), `
		SELECT l.id::text, l.original_url, l.expires_at, l.coupon_code, l.email_log_id::text,
		       COALESCE(l.lead_id::text,''), COALESCE(l.campaign_id::text,'')
		FROM crm_email_tracking_links l WHERE l.token=$1`, token).
		Scan(&linkID, &originalURL, &expiresAt, &couponCode, &emailLogID, &leadID, &campaignID)
	if err != nil || originalURL == nil {
		http.Error(w, "Invalid tracking link.", http.StatusNotFound)
		return
	}
	if !expiresAt.After(now) {
		http.Error(w, "This link has expired.", http.StatusGone)
		return
	}
	destination, err := crm.ValidateDestinationURL(*originalURL)
	if err != nil {
		http.Error(w, "Invalid destination.", http.StatusBadRequest)
		return
	}
	settings, _ := loadCRMSettings(r.Context(), a.pool)
	windowDays := settingInt(settings, "attribution_window_days", 30)
	if windowDays <= 0 {
		windowDays = 30
	}
	var attributionToken string
	var finalURL string
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var clickID string
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_email_clicks
				(tracking_link_id, email_log_id, lead_id, campaign_id, destination_url, user_agent, ip_hash, is_suspected_automated, clicked_at)
			VALUES ($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9)
			RETURNING id::text`,
			*linkID, emailLogID, leadID, campaignID, destination, userAgent, ipHash, automated, now).Scan(&clickID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_email_events
				(email_log_id, lead_id, campaign_id, event_type, event_source, url, user_agent, ip_hash, is_suspected_automated, metadata, occurred_at)
			VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,'clicked','redirect',$4,$5,$6,$7,$8,$9)`,
			emailLogID, leadID, campaignID, destination, userAgent, ipHash, automated,
			map[string]any{"click_id": clickID, "tracking_link_id": *linkID, "link_type": crm.ClassifyLink(destination)}, now); err != nil {
			return err
		}
		linkType := crm.ClassifyLink(destination)
		if linkType == "signup" || linkType == "coupon" {
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO crm_email_events
					(email_log_id, lead_id, campaign_id, event_type, event_source, url, user_agent, ip_hash, is_suspected_automated, metadata, occurred_at)
				VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,'signup_page_visited','redirect',$4,$5,$6,$7,$8,$9)`,
				emailLogID, leadID, campaignID, destination, userAgent, ipHash, automated,
				map[string]any{"click_id": clickID, "tracking_link_id": *linkID}, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE crm_email_tracking_links
			SET click_count=click_count+1, first_clicked_at=COALESCE(first_clicked_at,$2), last_clicked_at=$2
			WHERE id=$1`, *linkID, now); err != nil {
			return err
		}
		attributionToken = crm.RandomToken(32)
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO crm_attribution_tokens
				(token, email_log_id, click_id, lead_id, campaign_id, coupon_code, destination_url, expires_at)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,''),$7,$8)`,
			attributionToken, emailLogID, clickID, leadID, campaignID, pointerString(couponCode), destination, now.AddDate(0, 0, windowDays)); err != nil {
			return err
		}
		// Coupon link viewed/clicked tracking.
		if couponCode != nil && *couponCode != "" {
			type viewedAssignment struct{ id, couponID, campaignID string }
			var viewed []viewedAssignment
			rows, err := tx.Query(r.Context(), `
				UPDATE crm_coupon_assignments a SET
					clicked_at=COALESCE(a.clicked_at,$2),
					status=CASE WHEN a.status IN ('assigned','emailed') THEN 'viewed' ELSE a.status END,
					updated_at=now()
				FROM crm_coupons c
				WHERE a.coupon_id=c.id AND upper(c.code)=upper($1)
				  AND (a.email_log_id=$3 OR (a.lead_id IS NOT NULL AND a.lead_id::text=$4))
				RETURNING a.id::text, a.coupon_id::text, a.coupon_campaign_id::text`,
				*couponCode, now, emailLogID, leadID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var item viewedAssignment
				if err := rows.Scan(&item.id, &item.couponID, &item.campaignID); err != nil {
					rows.Close()
					return err
				}
				viewed = append(viewed, item)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, item := range viewed {
				if _, err := tx.Exec(r.Context(), `
					UPDATE crm_coupons SET status='viewed', updated_at=now()
					WHERE id=$1 AND status IN ('active','assigned','emailed')`, item.couponID); err != nil {
					return err
				}
				if leadID != "" {
					if err := crmLogActivity(r.Context(), tx, leadID, "coupon_viewed", "Coupon link clicked", *couponCode,
						map[string]any{"coupon_id": item.couponID, "coupon_campaign_id": item.campaignID, "coupon_code": *couponCode, "email_log_id": emailLogID}, nil); err != nil {
						return err
					}
				}
			}
		}
		if leadID != "" {
			subject := "Email link clicked: " + crm.ClassifyLink(destination)
			if err := crmLogActivity(r.Context(), tx, leadID, "email_clicked", subject, destination,
				map[string]any{"email_log_id": emailLogID, "click_id": clickID, "campaign_id": campaignID, "url": destination, "link_type": crm.ClassifyLink(destination), "suspected_automated": automated}, nil); err != nil {
				return err
			}
			if err := applyClickAutomationTx(r.Context(), tx, leadID, destination, clickID, now); err != nil {
				return err
			}
			if _, err := recalculateEngagementScore(r.Context(), tx, leadID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	finalURL, err = crm.AppendQueryParam(destination, "satt", attributionToken)
	if err != nil {
		finalURL = destination
	}
	http.SetCookie(w, &http.Cookie{
		Name: "sewio_satt", Value: attributionToken, Path: "/", Domain: a.cookieDomain(r), HttpOnly: true,
		Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: windowDays * 86400,
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	http.Redirect(w, r, finalURL, http.StatusFound)
}

func pointerString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(raw, "\"") {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	*f = flexString(raw)
	return nil
}

type crmWebhookEvent struct {
	Type           flexString `json:"type"`
	Event          flexString `json:"event"`
	MessageID      flexString `json:"message_id"`
	MessageIDAlt   flexString `json:"MessageID"`
	MessageUUID    flexString `json:"MessageUUID"`
	MessageUUIDAlt flexString `json:"message_uuid"`
	CustomID       flexString `json:"CustomID"`
	CustomIDAlt    flexString `json:"custom_id"`
	Token          flexString `json:"tracking_token"`
	EventID        flexString `json:"event_id"`
	ID             flexString `json:"id"`
	Email          flexString `json:"email"`
	URL            flexString `json:"url"`
	Timestamp      flexString `json:"timestamp"`
	Time           flexString `json:"time"`
	Reason         flexString `json:"reason"`
	BounceType     flexString `json:"bounce_type"`
	Response       flexString `json:"response"`
	UserAgent      flexString `json:"user_agent"`
	HardBounce     *bool      `json:"hard_bounce"`
	Error          flexString `json:"error"`
}

func parseWebhookSignature(header string) (string, string) {
	var timestamp, signature string
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "t=") {
			timestamp = strings.TrimPrefix(part, "t=")
		} else if strings.HasPrefix(part, "v1=") {
			signature = strings.TrimPrefix(part, "v1=")
		}
	}
	return timestamp, signature
}

// normalizeCRMWebhookProvider maps the unauthenticated "provider" query value
// to a small, fixed allowlist before it is used as a metric label or log
// field. Arbitrary or oversized values collapse to "unknown" so attackers
// cannot create unbounded metric series.
func normalizeCRMWebhookProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "mailjet":
		return "mailjet"
	case "email":
		return "email"
	case "gateway":
		return "gateway"
	default:
		return "unknown"
	}
}

// handleCRMEmailWebhook ingests delivery, bounce, complaint, open and click
// events from the configured email provider. Requests are HMAC-authenticated,
// timestamp-checked and replay-protected.
func (a *API) handleCRMEmailWebhook(w http.ResponseWriter, r *http.Request) {
	provider := strings.TrimSpace(r.URL.Query().Get("provider"))
	if provider == "" {
		provider = "email"
	}
	if len(provider) > 40 {
		provider = provider[:40]
	}
	providerLabel := normalizeCRMWebhookProvider(provider)
	if a.cfg.CRMEmailWebhookSecret == "" {
		observability.IncCounter("sewio_crm_webhook_auth_failures_total", map[string]string{"provider": providerLabel, "reason": "not_configured"}, 1)
		writeError(w, r, http.StatusServiceUnavailable, "WEBHOOK_NOT_CONFIGURED", "CRM email webhook secret is not configured.")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_BODY", "Could not read webhook body.")
		return
	}
	sigHeader := r.Header.Get("X-Sewio-Signature")
	now := time.Now()
	if sigHeader != "" {
		timestampRaw, signature := parseWebhookSignature(sigHeader)
		ts, parseErr := strconv.ParseInt(timestampRaw, 10, 64)
		if parseErr != nil || signature == "" {
			observability.IncCounter("sewio_crm_webhook_auth_failures_total", map[string]string{"provider": providerLabel, "reason": "malformed_signature"}, 1)
			writeError(w, r, http.StatusUnauthorized, "INVALID_SIGNATURE", "Webhook signature is missing or malformed.")
			return
		}
		if diff := now.Unix() - ts; diff > 300 || diff < -300 {
			observability.IncCounter("sewio_crm_webhook_auth_failures_total", map[string]string{"provider": providerLabel, "reason": "stale_signature"}, 1)
			writeError(w, r, http.StatusUnauthorized, "STALE_SIGNATURE", "Webhook timestamp is outside the allowed window.")
			return
		}
		mac := hmac.New(sha256.New, []byte(a.cfg.CRMEmailWebhookSecret))
		_, _ = mac.Write([]byte(timestampRaw + "." + string(body)))
		expected := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(strings.ToLower(signature)), []byte(expected)) {
			observability.IncCounter("sewio_crm_webhook_auth_failures_total", map[string]string{"provider": providerLabel, "reason": "invalid_signature"}, 1)
			writeError(w, r, http.StatusUnauthorized, "INVALID_SIGNATURE", "Webhook signature verification failed.")
			return
		}
	} else {
		// Direct Mailjet webhooks use HTTP Basic authentication configured in the
		// callback URL (Mailjet does not HMAC-sign callback requests).
		user, pass, ok := r.BasicAuth()
		expectedUser := strings.TrimSpace(a.cfg.CRMEmailWebhookUser)
		if expectedUser == "" {
			expectedUser = "mailjet"
		}
		if !ok || !hmac.Equal([]byte(user), []byte(expectedUser)) ||
			!hmac.Equal([]byte(pass), []byte(a.cfg.CRMEmailWebhookSecret)) {
			observability.IncCounter("sewio_crm_webhook_auth_failures_total", map[string]string{"provider": providerLabel, "reason": "invalid_basic_auth"}, 1)
			writeError(w, r, http.StatusUnauthorized, "INVALID_SIGNATURE", "Webhook authentication failed.")
			return
		}
	}
	var events []crmWebhookEvent
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err == nil {
		if rawEvents, ok := top["events"]; ok {
			var list []json.RawMessage
			if err := json.Unmarshal(rawEvents, &list); err != nil {
				writeError(w, r, http.StatusBadRequest, "INVALID_BODY", "Webhook events must be an array.")
				return
			}
			for _, raw := range list {
				var ev crmWebhookEvent
				if err := json.Unmarshal(raw, &ev); err == nil {
					events = append(events, ev)
				}
			}
		} else {
			var ev crmWebhookEvent
			if err := json.Unmarshal(body, &ev); err == nil {
				events = append(events, ev)
			}
		}
	} else {
		writeError(w, r, http.StatusBadRequest, "INVALID_BODY", "Webhook body must be valid JSON.")
		return
	}
	if len(events) == 0 {
		writeError(w, r, http.StatusBadRequest, "NO_EVENTS", "Webhook contained no events.")
		return
	}
	eventKey := strings.TrimSpace(r.Header.Get("X-Webhook-Id"))
	if eventKey == "" {
		sum := sha256.Sum256(append([]byte(provider+"|"), body...))
		eventKey = hex.EncodeToString(sum[:])
	}
	eventKey = provider + ":" + eventKey
	result := map[string]any{"received": true, "processed": 0, "duplicates": 0, "unmatched": 0, "ignored": 0}
	err = database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var receiptID string
		receiptEventID := ""
		if len(events) == 1 {
			receiptEventID = webhookProviderEventID(events[0])
		}
		err := tx.QueryRow(r.Context(), `
			INSERT INTO crm_webhook_receipts (provider, event_key, event_type, provider_event_id, payload)
			VALUES ($1,$2,$3,NULLIF($4,''),$5::jsonb)
			ON CONFLICT (event_key) DO NOTHING RETURNING id::text`,
			provider, eventKey, webhookEventType(events[0]), receiptEventID, string(body)).Scan(&receiptID)
		if err == pgx.ErrNoRows {
			result["duplicate"] = true
			return nil
		}
		if err != nil {
			return err
		}
		touched := map[string]bool{}
		for _, ev := range events {
			status, leadID, processErr := processCRMWebhookEventTx(r.Context(), tx, ev)
			if processErr != nil {
				return processErr
			}
			switch status {
			case "processed":
				result["processed"] = asInt(result["processed"]) + 1
				if leadID != "" {
					touched[leadID] = true
				}
			case "unmatched":
				result["unmatched"] = asInt(result["unmatched"]) + 1
			case "duplicate":
				result["duplicates"] = asInt(result["duplicates"]) + 1
			case "ignored":
				result["ignored"] = asInt(result["ignored"]) + 1
			}
		}
		for leadID := range touched {
			if _, err := recalculateEngagementScore(r.Context(), tx, leadID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		observability.IncCounter("sewio_crm_webhook_processing_failures_total", map[string]string{"provider": providerLabel}, 1)
		slog.ErrorContext(r.Context(), "crm webhook processing failed", "provider", providerLabel,
			"correlation_id", correlationID(r.Context()), "error", err)
		a.fail(w, r, err)
		return
	}
	for key, label := range map[string]string{"processed": "processed", "unmatched": "unmatched", "ignored": "ignored"} {
		if n := asInt(result[key]); n > 0 {
			observability.IncCounter("sewio_crm_webhook_events_total",
				map[string]string{"provider": providerLabel, "result": label}, float64(n))
		}
	}
	if n := asInt(result["duplicates"]); n > 0 {
		observability.IncCounter("sewio_crm_webhook_events_total",
			map[string]string{"provider": providerLabel, "result": "duplicate"}, float64(n))
	}
	observability.IncCounter("sewio_crm_webhook_requests_total", map[string]string{"provider": providerLabel, "result": "ok"}, 1)
	writeData(w, http.StatusOK, result, nil)
}

func webhookEventType(ev crmWebhookEvent) string {
	t := strings.ToLower(strings.TrimSpace(string(ev.Event)))
	if t == "" {
		t = strings.ToLower(strings.TrimSpace(string(ev.Type)))
	}
	return t
}

func webhookProviderEventID(ev crmWebhookEvent) string {
	if id := strings.TrimSpace(string(ev.EventID)); id != "" {
		return id
	}
	return strings.TrimSpace(string(ev.ID))
}

func processCRMWebhookEventTx(ctx context.Context, tx pgx.Tx, ev crmWebhookEvent) (string, string, error) {
	rawType := webhookEventType(ev)
	eventType := ""
	switch rawType {
	case "delivered", "delivery":
		eventType = "delivered"
	case "deferred", "deferral", "blocked":
		eventType = "deferred"
	case "bounce", "bounced", "hardbounce", "hard_bounce", "softbounce", "soft_bounce":
		eventType = "bounced"
	case "spam", "complaint", "complained":
		eventType = "complained"
	case "open", "opened":
		eventType = "opened"
	case "click", "clicked":
		eventType = "clicked"
	case "unsub", "unsubscribe", "unsubscribed":
		eventType = "unsubscribed"
	case "sent":
		// Provider acceptance was already recorded by the send API; Mailjet's
		// "sent" callback is not a delivery confirmation and must never set delivered.
		return "ignored", "", nil
	default:
		return "ignored", "", nil
	}
	messageID := strings.TrimSpace(string(ev.MessageIDAlt))
	if messageID == "" {
		messageID = strings.TrimSpace(string(ev.MessageID))
	}
	messageUUID := strings.TrimSpace(string(ev.MessageUUIDAlt))
	if messageUUID == "" {
		messageUUID = strings.TrimSpace(string(ev.MessageUUID))
	}
	customID := strings.TrimSpace(string(ev.CustomIDAlt))
	if customID == "" {
		customID = strings.TrimSpace(string(ev.CustomID))
	}
	token := strings.TrimSpace(string(ev.Token))
	eventID := webhookProviderEventID(ev)
	if messageID == "" && messageUUID == "" && customID == "" && token == "" && eventID == "" {
		// Malformed event with no usable message or provider identifier.
		return "ignored", "", nil
	}
	var logID, leadID, campaignID, logSubject string
	err := tx.QueryRow(ctx, `
		SELECT id::text, COALESCE(lead_id::text,''), COALESCE(campaign_id::text,''), subject
		FROM crm_email_logs
		WHERE ($1 <> '' AND provider_message_id=$1)
		   OR ($2 <> '' AND provider_message_id=$2)
		   OR ($3 <> '' AND idempotency_key=$3)
		   OR ($4 <> '' AND tracking_token=$4)
		   OR ($5 <> '' AND id::text=$5)
		ORDER BY created_at DESC LIMIT 1 FOR UPDATE`,
		messageID, messageUUID, customID, token, eventID).Scan(&logID, &leadID, &campaignID, &logSubject)
	if err == pgx.ErrNoRows {
		return "unmatched", "", nil
	}
	if err != nil {
		return "", "", err
	}
	occurredAt := time.Now()
	if raw := strings.TrimSpace(string(ev.Timestamp)); raw != "" {
		if t, parseErr := time.Parse(time.RFC3339, raw); parseErr == nil {
			occurredAt = t
		} else if n, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil {
			occurredAt = time.Unix(n, 0)
		}
	} else if raw := strings.TrimSpace(string(ev.Time)); raw != "" {
		if n, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil {
			occurredAt = time.Unix(n, 0)
		}
	}
	userAgent := crm.Truncate(string(ev.UserAgent), 500)
	automated := crm.IsAutomatedUserAgent(userAgent)
	urlVal := strings.TrimSpace(string(ev.URL))
	reason := strings.TrimSpace(string(ev.Reason))
	if reason == "" {
		reason = strings.TrimSpace(string(ev.Error))
	}
	response := strings.TrimSpace(string(ev.Response))
	if response == "" {
		response = reason
	}
	// Insert the provider event first. A repeated event carrying the same
	// provider_event_id (possibly in a differently-batched/retried request)
	// is ignored before it can mutate delivery state or business counters.
	insertEvent := func(eventType string, automated bool, metadata map[string]any) (bool, error) {
		meta := metadata
		if meta == nil {
			meta = map[string]any{}
		}
		if reason != "" {
			meta["reason"] = reason
		}
		if response != "" {
			meta["response"] = response
		}
		var rowID string
		err := tx.QueryRow(ctx, `
			INSERT INTO crm_email_events
				(email_log_id, lead_id, campaign_id, event_type, event_source, url, user_agent, ip_hash,
				 is_suspected_automated, provider_event_id, metadata, occurred_at)
			VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,'provider_webhook',NULLIF($5,''),$6,NULL,$7,NULLIF($8,''),$9::jsonb,$10)
			ON CONFLICT DO NOTHING RETURNING id::text`,
			logID, leadID, campaignID, eventType, urlVal, userAgent, automated, eventID, stringMustJSON(meta), occurredAt).Scan(&rowID)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}
	insertedOrDuplicate := func(eventType string, automated bool, metadata map[string]any) (bool, string, error) {
		inserted, err := insertEvent(eventType, automated, metadata)
		if err != nil {
			return false, "", err
		}
		if !inserted {
			return false, "duplicate", nil
		}
		return true, "", nil
	}

	switch eventType {
	case "delivered":
		ok, status, err := insertedOrDuplicate("delivered", automated, nil)
		if err != nil || !ok {
			return status, "", err
		}
		// Provider-confirmed delivery. Never downgrade a bounced/complained
		// state if callbacks arrive out of order.
		if _, err := tx.Exec(ctx, `
			UPDATE crm_email_logs SET
				delivery_status=CASE WHEN delivery_status IN ('bounced','complained') THEN delivery_status ELSE 'delivered' END,
				delivered_at=CASE WHEN delivery_status IN ('bounced','complained') THEN delivered_at ELSE COALESCE(delivered_at,$2) END,
				provider_response=COALESCE(NULLIF($3,''),provider_response),
				updated_at=now()
			WHERE id=$1`, logID, occurredAt, response); err != nil {
			return "", "", err
		}
		if err := crmLogEmailActivityOnce(ctx, tx, leadID, logID, "email_delivered", "Email delivered",
			"Provider confirmed delivery.", map[string]any{"campaign_id": campaignID, "subject": logSubject}); err != nil {
			return "", "", err
		}
	case "deferred":
		ok, status, err := insertedOrDuplicate("deferred", automated, nil)
		if err != nil || !ok {
			return status, "", err
		}
		// A delayed/deferred callback cannot move delivered, bounced,
		// complained or failed messages back to a transient state.
		if _, err := tx.Exec(ctx, `
			UPDATE crm_email_logs SET
				delivery_status=CASE WHEN delivery_status IN ('delivered','bounced','complained','failed') THEN delivery_status ELSE 'deferred' END,
				provider_response=COALESCE(NULLIF($2,''),provider_response),
				updated_at=now()
			WHERE id=$1`, logID, response); err != nil {
			return "", "", err
		}
		if err := crmLogEmailActivityOnce(ctx, tx, leadID, logID, "email_deferred", "Email delivery deferred",
			"Temporary delivery failure reported by provider: "+reason, map[string]any{"campaign_id": campaignID}); err != nil {
			return "", "", err
		}
	case "bounced":
		bounceType := strings.ToLower(strings.TrimSpace(string(ev.BounceType)))
		if bounceType != "temporary" && bounceType != "permanent" {
			if ev.HardBounce != nil {
				if *ev.HardBounce {
					bounceType = "permanent"
				} else {
					bounceType = "temporary"
				}
			} else {
				lowerReason := strings.ToLower(reason + " " + response)
				if strings.Contains(lowerReason, "4.") || strings.Contains(lowerReason, "temporary") || strings.Contains(lowerReason, "deferred") || strings.Contains(lowerReason, "soft") {
					bounceType = "temporary"
				} else {
					bounceType = "permanent"
				}
			}
		}
		ok, status, err := insertedOrDuplicate("bounced", automated, map[string]any{"bounce_type": bounceType})
		if err != nil || !ok {
			return status, "", err
		}
		// Record bounce details but never replace delivered/complained with
		// bounced, and never change an unsubscribed/suppressed log back to bounced.
		if _, err := tx.Exec(ctx, `
			UPDATE crm_email_logs SET
				delivery_status=CASE WHEN delivery_status IN ('delivered','complained') THEN delivery_status ELSE 'bounced' END,
				status=CASE WHEN status IN ('unsubscribed','suppressed') THEN status
				            WHEN delivery_status IN ('delivered','complained') THEN status
				            ELSE 'bounced' END,
				bounce_type=$2,
				bounce_reason=COALESCE(NULLIF($3,''),bounce_reason),
				provider_response=COALESCE(NULLIF($4,''),provider_response),
				bounced_at=COALESCE(bounced_at,$5), updated_at=now()
			WHERE id=$1`, logID, bounceType, reason, response, occurredAt); err != nil {
			return "", "", err
		}
		if leadID != "" {
			var email string
			_ = tx.QueryRow(ctx, `SELECT COALESCE(email::text,'') FROM crm_leads WHERE id=$1`, leadID).Scan(&email)
			if email != "" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO crm_suppressions (email, reason, notes, lead_id)
					SELECT $1::citext,'bounce',$2,$3
					WHERE NOT EXISTS (SELECT 1 FROM crm_suppressions WHERE lead_id=$3 AND reason='bounce')`,
					email, nullableString(reason), leadID); err != nil {
					return "", "", err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE crm_leads SET email_bounced=TRUE, updated_at=now() WHERE id=$1`, leadID); err != nil {
				return "", "", err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE crm_campaign_recipients SET status='suppressed', stop_reason='bounced', updated_at=now()
				WHERE lead_id=$1 AND status IN ('active','pending','paused')`, leadID); err != nil {
				return "", "", err
			}
			if err := crmLogEmailActivityOnce(ctx, tx, leadID, logID, "email_bounced", "Email bounced",
				"Bounce type: "+bounceType+". "+reason, map[string]any{"bounce_type": bounceType, "campaign_id": campaignID}); err != nil {
				return "", "", err
			}
		}
	case "complained":
		ok, status, err := insertedOrDuplicate("complained", automated, nil)
		if err != nil || !ok {
			return status, "", err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_email_logs SET
				delivery_status='complained', status='unsubscribed', complained_at=COALESCE(complained_at,$2),
				provider_response=COALESCE(NULLIF($3,''),provider_response), updated_at=now()
			WHERE id=$1`, logID, occurredAt, response); err != nil {
			return "", "", err
		}
		if leadID != "" {
			var email string
			_ = tx.QueryRow(ctx, `SELECT COALESCE(email::text,'') FROM crm_leads WHERE id=$1`, leadID).Scan(&email)
			if email != "" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO crm_suppressions (email, reason, notes, lead_id)
					SELECT $1::citext,'complaint',$2,$3
					WHERE NOT EXISTS (SELECT 1 FROM crm_suppressions WHERE lead_id=$3 AND reason='complaint')`,
					email, nullableString(reason), leadID); err != nil {
					return "", "", err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE crm_leads SET email_opt_out=TRUE, updated_at=now() WHERE id=$1`, leadID); err != nil {
				return "", "", err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE crm_campaign_recipients SET status='suppressed', stop_reason='complained', updated_at=now()
				WHERE lead_id=$1 AND status IN ('active','pending','paused')`, leadID); err != nil {
				return "", "", err
			}
			if err := crmLogEmailActivityOnce(ctx, tx, leadID, logID, "email_complained", "Email marked as spam/complaint",
				reason, map[string]any{"campaign_id": campaignID}); err != nil {
				return "", "", err
			}
		}
	case "unsubscribed":
		ok, status, err := insertedOrDuplicate("unsubscribed", automated, nil)
		if err != nil || !ok {
			return status, "", err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_email_logs SET status='unsubscribed', updated_at=now()
			WHERE id=$1`, logID); err != nil {
			return "", "", err
		}
		if leadID != "" {
			var email string
			_ = tx.QueryRow(ctx, `SELECT COALESCE(email::text,'') FROM crm_leads WHERE id=$1`, leadID).Scan(&email)
			if email != "" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO crm_suppressions (email, reason, notes, lead_id)
					SELECT $1::citext,'unsubscribe',$2,$3
					WHERE NOT EXISTS (SELECT 1 FROM crm_suppressions WHERE lead_id=$3 AND reason='unsubscribe')`,
					email, nullableString(reason), leadID); err != nil {
					return "", "", err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE crm_leads SET email_opt_out=TRUE, updated_at=now() WHERE id=$1`, leadID); err != nil {
				return "", "", err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE crm_campaign_recipients SET status='suppressed', stop_reason='unsubscribed', updated_at=now()
				WHERE lead_id=$1 AND status IN ('active','pending','paused')`, leadID); err != nil {
				return "", "", err
			}
			body := "Provider reported unsubscribe."
			if reason != "" {
				body = "Provider reported unsubscribe: " + reason
			}
			if err := crmLogEmailActivityOnce(ctx, tx, leadID, logID, "email_unsubscribed", "Email unsubscribed",
				body, map[string]any{"campaign_id": campaignID}); err != nil {
				return "", "", err
			}
		}
	case "opened":
		ok, status, err := insertedOrDuplicate("opened", automated, nil)
		if err != nil || !ok {
			return status, "", err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE crm_email_logs SET
				first_opened_at=COALESCE(first_opened_at,$2), last_opened_at=GREATEST(COALESCE(last_opened_at,$2),$2),
				updated_at=now()
			WHERE id=$1`, logID, occurredAt); err != nil {
			return "", "", err
		}
		body := "Provider reported an open. Open tracking is approximate."
		if automated {
			body = "Provider reported an open, but the request appears to come from a privacy proxy or automated system; attribution is uncertain."
		}
		if err := crmLogEmailActivityOnce(ctx, tx, leadID, logID, "email_opened", "Email opened (estimated)", body,
			map[string]any{"campaign_id": campaignID, "suspected_automated": automated}); err != nil {
			return "", "", err
		}
	case "clicked":
		ok, status, err := insertedOrDuplicate("clicked", automated, nil)
		if err != nil || !ok {
			return status, "", err
		}
		if err := crmLogEmailActivityOnce(ctx, tx, leadID, logID, "email_clicked", "Email link clicked", urlVal,
			map[string]any{"campaign_id": campaignID, "url": urlVal, "link_type": crm.ClassifyLink(urlVal)}); err != nil {
			return "", "", err
		}
		if leadID != "" && urlVal != "" {
			refID := eventID
			if refID == "" {
				refID = logID + ":" + occurredAt.UTC().Format(time.RFC3339Nano)
			}
			if err := applyClickAutomationTx(ctx, tx, leadID, urlVal, "webhook:"+refID, occurredAt); err != nil {
				return "", "", err
			}
		}
	}
	return "processed", leadID, nil
}

func stringMustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

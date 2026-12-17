package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/notifications"
)

const notificationTemplateCustomizationFeature = "notifications.template_customization"

// notificationTemplateEditingAllowed enforces the plan entitlement that lets
// Super Admin decide which plans can request organization notification template
// changes. Missing rows default to enabled for existing plans.
func (a *API) notificationTemplateEditingAllowed(ctx context.Context, tenantID string) (bool, string, error) {
	var planCode string
	var enabled bool
	err := a.pool.QueryRow(ctx, `
		SELECT p.code, COALESCE(pe.enabled, TRUE)
		FROM subscriptions s
		JOIN plans p ON p.id = s.plan_id
		LEFT JOIN plan_entitlements pe ON pe.plan_id = p.id AND pe.feature_key = $2
		WHERE s.tenant_id = $1
		ORDER BY s.created_at DESC
		LIMIT 1`, tenantID, notificationTemplateCustomizationFeature).Scan(&planCode, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return enabled, planCode, nil
}

// submitNotificationTemplateChange stores or replaces the organization's
// pending template change. The live organization_notification_templates table
// is only updated by a Super Admin approval.
func (a *API) submitNotificationTemplateChange(ctx context.Context, tenantID, userID, eventKey, action, subject, htmlBody, textBody string) (string, error) {
	var changeID string
	err := a.pool.QueryRow(ctx, `
		INSERT INTO organization_notification_template_changes
			(tenant_id, event_key, action, subject, html_body, text_body, status, requested_by, requested_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,'pending',$7,now(),now())
		ON CONFLICT (tenant_id, event_key) WHERE status='pending'
		DO UPDATE SET action=EXCLUDED.action, subject=EXCLUDED.subject, html_body=EXCLUDED.html_body,
			text_body=EXCLUDED.text_body, requested_by=EXCLUDED.requested_by, requested_at=now(),
			reviewed_by=NULL, reviewed_at=NULL, review_note=NULL, applied_at=NULL, updated_at=now()
		RETURNING id::text`,
		tenantID, eventKey, action, subject, htmlBody, textBody, userID).Scan(&changeID)
	return changeID, err
}

func (a *API) handlePlatformNotificationTemplateChanges(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status != "" && status != "pending" && status != "approved" && status != "rejected" && status != "withdrawn" {
		a.fail(w, r, invalid("status", "INVALID", "Status must be pending, approved, rejected or withdrawn."))
		return
	}
	rows, err := queryMaps(r.Context(), a.pool, `
		SELECT c.id::text AS id, c.tenant_id::text AS tenant_id, t.display_name AS tenant_name,
		       c.event_key, COALESCE(e.name, c.event_key) AS event_name,
		       c.action, c.subject, c.html_body, c.text_body, c.status,
		       c.requested_by::text AS requested_by,
		       COALESCE(ru.display_name, '') AS requested_by_name,
		       COALESCE(ru.email::text, '') AS requested_by_email,
		       c.requested_at,
		       c.reviewed_by::text AS reviewed_by,
		       COALESCE(rvu.display_name, '') AS reviewed_by_name,
		       c.reviewed_at, COALESCE(c.review_note, '') AS review_note, c.applied_at
		FROM organization_notification_template_changes c
		JOIN tenants t ON t.id=c.tenant_id
		LEFT JOIN notification_events e ON e.key=c.event_key
		LEFT JOIN users ru ON ru.id=c.requested_by
		LEFT JOIN users rvu ON rvu.id=c.reviewed_by
		WHERE ($1='' OR c.status=$1)
		ORDER BY CASE c.status WHEN 'pending' THEN 0 ELSE 1 END, c.requested_at DESC
		LIMIT 300`, status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, rows, nil)
}

func (a *API) handlePlatformApproveNotificationTemplateChange(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.reviewPlatformNotificationTemplateChange(w, r, p, true)
}

func (a *API) handlePlatformRejectNotificationTemplateChange(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.reviewPlatformNotificationTemplateChange(w, r, p, false)
}

func (a *API) reviewPlatformNotificationTemplateChange(w http.ResponseWriter, r *http.Request, p identity.Principal, approve bool) {
	if !requirePlatformAdmin(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var in struct {
		ReviewNote string `json:"review_note"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	reviewNote := strings.TrimSpace(in.ReviewNote)
	ctx := r.Context()
	var tenantID, eventKey, action, subject, htmlBody, textBody, currentStatus string
	err := database.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT tenant_id::text, event_key, action, subject, html_body, text_body, status
			FROM organization_notification_template_changes
			WHERE id=$1 FOR UPDATE`, id).
			Scan(&tenantID, &eventKey, &action, &subject, &htmlBody, &textBody, &currentStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if currentStatus != "pending" {
			return invalid("status", "NOT_PENDING", "This template change has already been reviewed.")
		}
		if approve {
			if action == "update" {
				def, err := notifications.LoadEvent(ctx, tx, eventKey)
				if err != nil {
					return err
				}
				if !def.Registered {
					return invalid("event_key", "NOT_FOUND", "Notification event was not found.")
				}
				if !def.OrgCustomizable {
					return invalid("event_key", "LOCKED", "Template customization is locked by Super Admin for this event.")
				}
				res, err := notifications.Resolve(ctx, tx, tenantID, eventKey)
				if err != nil {
					return err
				}
				tpl, err := notifications.LoadTemplateForEvent(ctx, tx, tenantID, eventKey, def, res)
				if err != nil {
					return err
				}
				if tpl.IsProtected || !tpl.Customizable {
					return invalid("template", "LOCKED", "This template is protected and cannot be customized by organizations.")
				}
				if err := notifications.ValidateTemplate(subject, htmlBody, textBody); err != nil {
					return invalid("template", "INVALID", err.Error())
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO organization_notification_templates
						(tenant_id, event_key, subject, html_body, text_body, updated_by, updated_at)
					VALUES ($1,$2,$3,$4,$5,$6,now())
					ON CONFLICT (tenant_id, event_key) DO UPDATE SET subject=EXCLUDED.subject,
						html_body=EXCLUDED.html_body, text_body=EXCLUDED.text_body,
						updated_by=EXCLUDED.updated_by, updated_at=now()`,
					tenantID, eventKey, subject, htmlBody, textBody, p.User.ID); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec(ctx, `
					DELETE FROM organization_notification_templates
					WHERE tenant_id=$1 AND event_key=$2`, tenantID, eventKey); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `
				UPDATE organization_notification_template_changes
				SET status='approved', reviewed_by=$2, reviewed_at=now(), review_note=$3,
				    applied_at=now(), updated_at=now()
				WHERE id=$1`, id, p.User.ID, nullIfEmpty(reviewNote))
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE organization_notification_template_changes
			SET status='rejected', reviewed_by=$2, reviewed_at=now(), review_note=$3,
			    updated_at=now()
			WHERE id=$1`, id, p.User.ID, nullIfEmpty(reviewNote))
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := "rejected"
	auditAction := "notification.organization_template_change_rejected"
	if approve {
		status = "approved"
		auditAction = "notification.organization_template_change_approved"
	}
	tenantForAudit := tenantID
	a.recordNotificationAuditWithTenant(ctx, p, &tenantForAudit, auditAction, "organization_notification_template_change", id,
		map[string]any{"status": "pending", "event_key": eventKey, "action": action},
		map[string]any{"status": status, "event_key": eventKey, "action": action, "tenant_id": tenantID,
			"review_note": reviewNote, "subject": subject})
	writeData(w, http.StatusOK, map[string]any{
		"id": id, "status": status, "event_key": eventKey, "action": action,
		"tenant_id": tenantID, "reviewed_by": p.User.ID, "review_note": reviewNote,
	}, nil)
}

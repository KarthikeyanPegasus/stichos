package crm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CampaignCoupon describes the coupon resolved for a campaign recipient.
type CampaignCoupon struct {
	CouponID       string
	CouponCode     string
	CouponCampaign string
	DiscountType   string
	DiscountValue  float64
	AssignmentID   string
	ExpiresAt      *time.Time
	AssignedNow    bool
	EmailedBefore  bool
	LeadEmail      string
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ensureCampaignCoupon resolves (and if needed generates) the coupon and
// assignment for a lead receiving an email from a campaign linked to a coupon
// campaign. It locks the coupon campaign row so unique generation and limits
// are serialized.
func (w *Worker) ensureCampaignCoupon(ctx context.Context, leadID, couponCampaignID, emailCampaignID string, now time.Time) (*CampaignCoupon, error) {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var name, mode, status, discountType, prefix string
	var discountValue float64
	var startsAt, expiresAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT name, mode, status, COALESCE(code_prefix,''), discount_type, discount_value::float8, starts_at, expires_at
		FROM crm_coupon_campaigns WHERE id=$1 FOR UPDATE`, couponCampaignID).
		Scan(&name, &mode, &status, &prefix, &discountType, &discountValue, &startsAt, &expiresAt)
	if err != nil {
		return nil, err
	}
	if status != "active" {
		return nil, fmt.Errorf("coupon campaign is %s", status)
	}
	if startsAt != nil && now.Before(*startsAt) {
		return nil, fmt.Errorf("coupon campaign has not started")
	}
	if expiresAt != nil && now.After(*expiresAt) {
		return nil, fmt.Errorf("coupon campaign has expired")
	}
	var leadEmail *string
	if err := tx.QueryRow(ctx, `SELECT email::text FROM crm_leads WHERE id=$1`, leadID).Scan(&leadEmail); err != nil {
		return nil, err
	}
	leadEmailStr := ""
	if leadEmail != nil {
		leadEmailStr = *leadEmail
	}

	var couponID, code string
	var couponExpires *time.Time
	var couponStatus string
	if mode == "shared" {
		err = tx.QueryRow(ctx, `
			SELECT id::text, code, expires_at, status FROM crm_coupons
			WHERE coupon_campaign_id=$1 AND mode='shared'
			ORDER BY created_at LIMIT 1 FOR UPDATE`, couponCampaignID).
			Scan(&couponID, &code, &couponExpires, &couponStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			createdID, createdCode, createErr := generateCouponTx(ctx, tx, couponCampaignID, "shared", "", prefix, expiresAt, leadEmail)
			if createErr != nil {
				return nil, createErr
			}
			couponID, code, couponExpires, couponStatus = createdID, createdCode, expiresAt, "active"
		} else if err != nil {
			return nil, err
		}
	} else {
		err = tx.QueryRow(ctx, `
			SELECT id::text, code, expires_at, status FROM crm_coupons
			WHERE coupon_campaign_id=$1 AND mode='unique' AND lead_id=$2 FOR UPDATE`, couponCampaignID, leadID).
			Scan(&couponID, &code, &couponExpires, &couponStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			createdID, createdCode, createErr := generateCouponTx(ctx, tx, couponCampaignID, "unique", leadID, prefix, expiresAt, leadEmail)
			if createErr != nil {
				return nil, createErr
			}
			couponID, code, couponExpires, couponStatus = createdID, createdCode, expiresAt, "assigned"
			if leadEmail != nil {
				_, _ = tx.Exec(ctx, `UPDATE crm_coupons SET assigned_to_email=$2::citext, email_campaign_id=$3, status='assigned' WHERE id=$1`,
					couponID, *leadEmail, nullUUID(emailCampaignID))
			}
		} else if err != nil {
			return nil, err
		}
	}
	if couponStatus == "revoked" || couponStatus == "expired" {
		return nil, fmt.Errorf("coupon is %s", couponStatus)
	}
	var assignmentID string
	var emailedAt *time.Time
	assignedNow := false
	err = tx.QueryRow(ctx, `
		SELECT id::text, emailed_at FROM crm_coupon_assignments
		WHERE coupon_id=$1 AND lead_id=$2 FOR UPDATE`, couponID, leadID).Scan(&assignmentID, &emailedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.QueryRow(ctx, `
			INSERT INTO crm_coupon_assignments
				(coupon_id, coupon_campaign_id, lead_id, email_campaign_id, status)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,'assigned') RETURNING id::text`,
			couponID, couponCampaignID, leadID, emailCampaignID).Scan(&assignmentID); err != nil {
			return nil, err
		}
		assignedNow = true
		if _, err := tx.Exec(ctx, `
			UPDATE crm_coupons SET status='assigned', updated_at=now()
			WHERE id=$1 AND status='active'`, couponID); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else if emailCampaignID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE crm_coupon_assignments SET email_campaign_id=COALESCE(email_campaign_id, $2::uuid), updated_at=now()
			WHERE id=$1`, assignmentID, emailCampaignID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if assignedNow {
		_, _ = w.pool.Exec(ctx, `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata)
			VALUES ($1,'coupon_assigned','Coupon assigned',$2,$3)`,
			leadID, code, map[string]any{"coupon_id": couponID, "coupon_campaign_id": couponCampaignID, "code": code, "assignment_id": assignmentID})
	}
	return &CampaignCoupon{
		CouponID: couponID, CouponCode: code, CouponCampaign: name, DiscountType: discountType,
		DiscountValue: discountValue, AssignmentID: assignmentID, ExpiresAt: couponExpires,
		AssignedNow: assignedNow, EmailedBefore: emailedAt != nil, LeadEmail: leadEmailStr,
	}, nil
}

func nullUUID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// generateCouponTx generates an unpredictable code and inserts the coupon row,
// retrying on the unlikely code collision.
func generateCouponTx(ctx context.Context, tx pgx.Tx, couponCampaignID, mode, leadID, prefix string, expiresAt *time.Time, assignedEmail *string) (string, string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		code := GenerateCouponCode(prefix, 5)
		var leadParam any
		if leadID != "" {
			leadParam = leadID
		}
		var status = "active"
		if mode == "unique" {
			status = "assigned"
		}
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO crm_coupons
				(coupon_campaign_id, code, mode, lead_id, assigned_to_email, expires_at, status)
			VALUES ($1,$2,$3,$4,$5::citext,$6,$7) RETURNING id::text`,
			couponCampaignID, code, mode, leadParam, assignedEmail, expiresAt, status).Scan(&id)
		if err == nil {
			return id, code, nil
		}
		if isUniqueViolation(err) {
			// If another row already appeared for this lead (concurrent create),
			// return that row instead of retrying forever.
			if mode == "unique" && leadID != "" {
				var existingID, existingCode string
				if lookupErr := tx.QueryRow(ctx, `
					SELECT id::text, code FROM crm_coupons
					WHERE coupon_campaign_id=$1 AND mode='unique' AND lead_id=$2`, couponCampaignID, leadID).
					Scan(&existingID, &existingCode); lookupErr == nil {
					return existingID, existingCode, nil
				}
			}
			continue
		}
		return "", "", err
	}
	return "", "", fmt.Errorf("could not generate a unique coupon code")
}

// markCouponEmailed records that a recipient's coupon was included in a sent
// email and adds the timeline event once.
func (w *Worker) markCouponEmailed(ctx context.Context, coupon *CampaignCoupon, leadID, emailLogID, subject string, now time.Time) error {
	if coupon == nil || coupon.AssignmentID == "" {
		return nil
	}
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var emailedAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT emailed_at FROM crm_coupon_assignments WHERE id=$1 FOR UPDATE`, coupon.AssignmentID).Scan(&emailedAt); err != nil {
		return err
	}
	firstEmail := emailedAt == nil
	if _, err := tx.Exec(ctx, `
		UPDATE crm_coupon_assignments SET
			email_log_id=COALESCE(email_log_id, NULLIF($2,'')::uuid),
			emailed_at=COALESCE(emailed_at, $3),
			status=CASE WHEN status='assigned' THEN 'emailed' ELSE status END,
			updated_at=now()
		WHERE id=$1`, coupon.AssignmentID, emailLogID, now); err != nil {
		return err
	}
	if firstEmail {
		if _, err := tx.Exec(ctx, `
			UPDATE crm_coupons SET status='emailed', updated_at=now()
			WHERE id=$1 AND status IN ('active','assigned')`, coupon.CouponID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO crm_lead_activities (lead_id, activity_type, subject, body, metadata)
			VALUES ($1,'coupon_emailed','Coupon emailed',$2,$3)`,
			leadID, coupon.CouponCode, map[string]any{"coupon_id": coupon.CouponID, "coupon_code": coupon.CouponCode, "email_log_id": emailLogID, "subject": subject}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

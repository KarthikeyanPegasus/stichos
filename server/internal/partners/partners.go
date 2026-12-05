package partners

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// Attribute links a newly registered tenant to a partner referral code.
func Attribute(ctx context.Context, pool *pgxpool.Pool, tenantID, code string) error {
	if code == "" {
		return nil
	}
	var partnerID string
	if err := pool.QueryRow(ctx, `
		SELECT id FROM partners WHERE upper(code)=upper($1) AND status='active'`, code).Scan(&partnerID); err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, `
		UPDATE tenants SET referred_by_partner_id=$2 WHERE id=$1`, tenantID, partnerID); err != nil {
		return err
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO partner_referrals (partner_id, tenant_id, referral_code)
		VALUES ($1,$2,upper($3))
		ON CONFLICT (tenant_id) DO UPDATE SET partner_id=EXCLUDED.partner_id,
		  referral_code=EXCLUDED.referral_code, attributed_at=now()`, partnerID, tenantID, code)
	return err
}

// AccrueCommissions creates commission rows for paid subscription invoices of
// referred tenants that do not yet have a commission.
func AccrueCommissions(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	rows, err := pool.Query(ctx, `
		SELECT si.id, si.tenant_id, t.referred_by_partner_id, p.commission_type,
		       p.commission_value::text, si.subtotal::text, si.currency
		FROM subscription_invoices si
		JOIN tenants t ON t.id=si.tenant_id
		JOIN partners p ON p.id=t.referred_by_partner_id AND p.status='active'
		LEFT JOIN partner_commissions pc ON pc.subscription_invoice_id=si.id
		WHERE si.status='paid' AND pc.id IS NULL`)
	if err != nil {
		return 0, err
	}
	type candidate struct {
		invoiceID, tenantID, partnerID, commissionType, value, base, currency string
	}
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.invoiceID, &item.tenantID, &item.partnerID, &item.commissionType,
			&item.value, &item.base, &item.currency); err != nil {
			rows.Close()
			return 0, err
		}
		candidates = append(candidates, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	created := 0
	for _, item := range candidates {
		base := decimal.RequireFromString(item.base)
		value := decimal.RequireFromString(item.value)
		amount := value
		if item.commissionType == "percent" {
			amount = base.Mul(value).Div(decimal.NewFromInt(100))
		}
		amount = amount.Round(4)
		if amount.IsNegative() {
			amount = decimal.Zero
		}
		tag, err := pool.Exec(ctx, `
			INSERT INTO partner_commissions
				(partner_id, tenant_id, subscription_invoice_id, base_amount, commission_amount, currency, earned_at)
			SELECT $1,$2,$3,$4,$5,$6,COALESCE(si.paid_at::date, CURRENT_DATE)
			FROM subscription_invoices si WHERE si.id=$3
			ON CONFLICT (subscription_invoice_id) DO NOTHING`,
			item.partnerID, item.tenantID, item.invoiceID, base.StringFixed(4),
			amount.StringFixed(4), item.currency)
		if err != nil {
			return created, err
		}
		created += int(tag.RowsAffected())
	}
	return created, nil
}

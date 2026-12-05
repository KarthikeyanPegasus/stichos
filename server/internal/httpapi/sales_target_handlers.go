package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/sewio/sewio/internal/identity"
)

type salesTarget struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	RepName           string    `json:"rep_name"`
	Territory         *string   `json:"territory,omitempty"`
	PeriodStart       string    `json:"period_start"`
	PeriodEnd         string    `json:"period_end"`
	TargetAmount      string    `json:"target_amount"`
	CommissionPercent string    `json:"commission_percent"`
	Achieved          string    `json:"achieved"`
	Commission        string    `json:"commission"`
	ProgressPercent   string    `json:"progress_percent"`
	OrderCount        int       `json:"order_count"`
	CreatedAt         time.Time `json:"created_at"`
}

func (a *API) handleListSalesTargets(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT st.id, st.user_id::text, st.rep_name, st.territory,
		       st.period_start::text, st.period_end::text,
		       st.target_amount::text, st.commission_percent::text,
		       COALESCE(agg.achieved,0)::text, COALESCE(agg.orders,0), st.created_at
		FROM sales_targets st
		LEFT JOIN LATERAL (
			SELECT sum(o.grand_total) AS achieved, count(*) AS orders
			FROM sales_orders o
			WHERE o.tenant_id=st.tenant_id AND o.sales_rep_user_id=st.user_id
			  AND o.received_date BETWEEN st.period_start AND st.period_end
			  AND o.status NOT IN ('cancelled','closed')
		) agg ON true
		WHERE st.tenant_id=$1 AND st.status='active'
		  AND (NULLIF($2,'')::date IS NULL OR st.period_end >= NULLIF($2,'')::date)
		  AND (NULLIF($3,'')::date IS NULL OR st.period_start <= NULLIF($3,'')::date)
		ORDER BY st.period_start DESC, st.rep_name`, p.ActiveTenant.ID, from, to)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []salesTarget{}
	for rows.Next() {
		var item salesTarget
		if err := rows.Scan(&item.ID, &item.UserID, &item.RepName, &item.Territory,
			&item.PeriodStart, &item.PeriodEnd, &item.TargetAmount, &item.CommissionPercent,
			&item.Achieved, &item.OrderCount, &item.CreatedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		achieved := decimal.RequireFromString(item.Achieved)
		percent := decimal.RequireFromString(item.CommissionPercent)
		target := decimal.RequireFromString(item.TargetAmount)
		item.Commission = achieved.Mul(percent).Div(decimal.NewFromInt(100)).Round(2).StringFixed(2)
		progress := decimal.Zero
		if target.GreaterThan(decimal.Zero) {
			progress = achieved.Mul(decimal.NewFromInt(100)).Div(target).Round(1)
		}
		item.ProgressPercent = progress.StringFixed(1)
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateSalesTarget(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	var req struct {
		UserID            string `json:"user_id"`
		Territory         string `json:"territory"`
		PeriodStart       string `json:"period_start"`
		PeriodEnd         string `json:"period_end"`
		TargetAmount      string `json:"target_amount"`
		CommissionPercent string `json:"commission_percent"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	if _, err := uuid.Parse(req.UserID); err != nil {
		a.fail(w, r, invalid("user_id", "INVALID", "Select a sales representative."))
		return
	}
	start, err := parseDate(req.PeriodStart, "period_start")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	end, err := parseDate(req.PeriodEnd, "period_end")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if end.Before(start) {
		a.fail(w, r, invalid("period_end", "DATE_ORDER", "Period end must not precede period start."))
		return
	}
	target, err := parseDecimal(req.TargetAmount, "target_amount", decimal.Zero, decimal.NewFromInt(1_000_000_000_000), true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	commission := decimal.Zero
	if strings.TrimSpace(req.CommissionPercent) != "" {
		commission, err = parseDecimal(req.CommissionPercent, "commission_percent", decimal.Zero, decimal.NewFromInt(100), true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	tenantID := p.ActiveTenant.ID
	var repName string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT u.display_name FROM tenant_memberships tm JOIN users u ON u.id=tm.user_id
		WHERE tm.tenant_id=$1 AND tm.user_id=$2 AND tm.status='active'`,
		tenantID, req.UserID).Scan(&repName); err != nil {
		a.fail(w, r, invalid("user_id", "NOT_FOUND", "The sales representative is not an active workspace member."))
		return
	}
	var id string
	err = a.pool.QueryRow(r.Context(), `
		INSERT INTO sales_targets
			(tenant_id, user_id, rep_name, territory, period_start, period_end,
			 target_amount, commission_percent, created_by)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,$9)
		ON CONFLICT (tenant_id, user_id, period_start, period_end)
		DO UPDATE SET territory=EXCLUDED.territory, target_amount=EXCLUDED.target_amount,
		              commission_percent=EXCLUDED.commission_percent, rep_name=EXCLUDED.rep_name,
		              status='active', updated_at=now()
		RETURNING id`,
		tenantID, req.UserID, repName, req.Territory, start, end,
		target.StringFixed(4), commission.StringFixed(4), p.User.ID).Scan(&id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleDeleteSalesTarget(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.export") {
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	tag, err := a.pool.Exec(r.Context(), `
		UPDATE sales_targets SET status='archived', updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.ActiveTenant.ID, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		a.fail(w, r, errNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

package httpapi

import (
	"net/http"
	"sort"
	"time"

	"github.com/sewio/sewio/internal/identity"
)

type cohortRetention struct {
	Offset int     `json:"offset"`
	Buyers int     `json:"buyers"`
	Rate   float64 `json:"rate"`
}

type buyerCohort struct {
	Month     string            `json:"month"`
	Size      int               `json:"size"`
	Retention []cohortRetention `json:"retention"`
}

func monthOffset(from, to time.Time) int {
	return (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
}

func (a *API) handleBuyerCohorts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	rows, err := a.pool.Query(r.Context(), `
		WITH first_orders AS (
			SELECT customer_id, date_trunc('month', min(received_date))::date AS cohort
			FROM sales_orders
			WHERE tenant_id=$1 AND status NOT IN ('cancelled','closed')
			GROUP BY customer_id
		), activity AS (
			SELECT f.cohort, o.customer_id, date_trunc('month', o.received_date)::date AS activity_month
			FROM sales_orders o
			JOIN first_orders f ON f.customer_id=o.customer_id
			WHERE o.tenant_id=$1 AND o.status NOT IN ('cancelled','closed')
			  AND o.received_date >= f.cohort
			GROUP BY f.cohort, o.customer_id, date_trunc('month', o.received_date)::date
		)
		SELECT cohort::text, activity_month::text, count(*)
		FROM activity
		WHERE cohort >= date_trunc('month', now()) - interval '11 months'
		GROUP BY cohort, activity_month
		ORDER BY cohort, activity_month`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()

	cohorts := map[string]*buyerCohort{}
	for rows.Next() {
		var cohortMonth, activityMonth string
		var buyers int
		if err := rows.Scan(&cohortMonth, &activityMonth, &buyers); err != nil {
			a.fail(w, r, err)
			return
		}
		cohortDate, _ := time.Parse("2006-01-02", cohortMonth)
		activityDate, _ := time.Parse("2006-01-02", activityMonth)
		if cohortDate.IsZero() || activityDate.IsZero() {
			continue
		}
		entry, ok := cohorts[cohortMonth]
		if !ok {
			entry = &buyerCohort{Month: cohortMonth[:7], Retention: []cohortRetention{}}
			cohorts[cohortMonth] = entry
		}
		offset := monthOffset(cohortDate, activityDate)
		if offset == 0 {
			entry.Size += buyers
		}
		entry.Retention = append(entry.Retention, cohortRetention{Offset: offset, Buyers: buyers})
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]buyerCohort, 0, len(cohorts))
	totalBuyers := 0
	for _, entry := range cohorts {
		totalBuyers += entry.Size
		for i := range entry.Retention {
			if entry.Size > 0 {
				entry.Retention[i].Rate = float64(entry.Retention[i].Buyers) * 100 / float64(entry.Size)
			}
		}
		sort.Slice(entry.Retention, func(i, j int) bool { return entry.Retention[i].Offset < entry.Retention[j].Offset })
		out = append(out, *entry)
	}
	var repeatBuyers int
	_ = a.pool.QueryRow(r.Context(), `
		WITH first_orders AS (
			SELECT customer_id, date_trunc('month', min(received_date))::date AS cohort
			FROM sales_orders
			WHERE tenant_id=$1 AND status NOT IN ('cancelled','closed')
			GROUP BY customer_id
		)
		SELECT count(DISTINCT o.customer_id) FROM sales_orders o
		JOIN first_orders f ON f.customer_id=o.customer_id
		WHERE o.tenant_id=$1 AND o.status NOT IN ('cancelled','closed')
		  AND date_trunc('month', o.received_date)::date > f.cohort`, tenantID).Scan(&repeatBuyers)
	sort.Slice(out, func(i, j int) bool { return out[i].Month < out[j].Month })
	repeatRate := 0.0
	if totalBuyers > 0 {
		repeatRate = float64(repeatBuyers) * 100 / float64(totalBuyers)
	}
	writeData(w, http.StatusOK, map[string]any{
		"cohorts": out, "total_buyers": totalBuyers, "repeat_buyers": repeatBuyers,
		"repeat_rate": repeatRate,
	}, nil)
}

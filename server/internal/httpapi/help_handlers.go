package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
	"github.com/sewio/sewio/internal/numbering"
)

type helpTopic struct {
	Key       string          `json:"key"`
	Module    string          `json:"module"`
	RoleScope string          `json:"role_scope"`
	Title     string          `json:"title"`
	Summary   string          `json:"summary"`
	Body      string          `json:"body"`
	Steps     json.RawMessage `json:"steps"`
	Completed bool            `json:"completed"`
}

func (a *API) allowedHelpRoles(p identity.Principal) []string {
	roles := []string{"all"}
	if p.Membership != nil {
		for _, role := range p.Membership.Roles {
			code := strings.ToLower(strings.TrimSpace(role))
			if code == "owner" || code == "manager" || code == "accountant" || code == "storekeeper" ||
				code == "production" || code == "sales" || code == "worker" || code == "quality" || code == "dispatch" {
				roles = append(roles, code)
			}
		}
	}
	if p.PlatformAdmin {
		roles = append(roles, "owner", "manager", "accountant", "storekeeper", "production", "sales")
	}
	return roles
}

func (a *API) handleListHelpTopics(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	module := strings.TrimSpace(r.URL.Query().Get("module"))
	rows, err := a.pool.Query(r.Context(), `
		SELECT t.key, t.module, t.role_scope, t.title, t.summary, t.body, t.steps,
		       hp.completed_at IS NOT NULL
		FROM help_topics t
		LEFT JOIN help_progress hp ON hp.tenant_id=$1 AND hp.user_id=$2 AND hp.topic_key=t.key
		WHERE t.role_scope = ANY($3::text[]) AND ($4='' OR t.module=$4)
		ORDER BY t.sort_order`, p.ActiveTenant.ID, p.User.ID, a.allowedHelpRoles(p), module)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []helpTopic{}
	for rows.Next() {
		var item helpTopic
		if err := rows.Scan(&item.Key, &item.Module, &item.RoleScope, &item.Title, &item.Summary,
			&item.Body, &item.Steps, &item.Completed); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCompleteHelpTopic(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		a.fail(w, r, errNotFound)
		return
	}
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM help_topics WHERE key=$1)`, key).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	if _, err := a.pool.Exec(r.Context(), `
		INSERT INTO help_progress (tenant_id, user_id, topic_key)
		VALUES ($1,$2,$3) ON CONFLICT (tenant_id, user_id, topic_key) DO NOTHING`,
		p.ActiveTenant.ID, p.User.ID, key); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "completed", "topic": key}, nil)
}

func (a *API) handleOnboardingGuide(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	role := "owner"
	if p.Membership != nil && len(p.Membership.Roles) > 0 {
		role = strings.ToLower(p.Membership.Roles[0])
	}
	var title, description string
	var steps json.RawMessage
	err := a.pool.QueryRow(r.Context(), `
		SELECT title, description, steps FROM role_guides WHERE role_code=$1`, role).
		Scan(&title, &description, &steps)
	if err == pgx.ErrNoRows {
		_ = a.pool.QueryRow(r.Context(), `
			SELECT title, description, steps FROM role_guides WHERE role_code='owner'`).
			Scan(&title, &description, &steps)
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	var completed, total int
	_ = a.pool.QueryRow(r.Context(), `
		SELECT count(*) FILTER (WHERE hp.completed_at IS NOT NULL), count(*)
		FROM help_topics t
		LEFT JOIN help_progress hp ON hp.tenant_id=$1 AND hp.user_id=$2 AND hp.topic_key=t.key
		WHERE t.role_scope = ANY($3::text[])`,
		p.ActiveTenant.ID, p.User.ID, a.allowedHelpRoles(p)).Scan(&completed, &total)
	var sampleSeeded bool
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE((value)::text::boolean, false) FROM tenant_settings
		WHERE tenant_id=$1 AND key='onboarding.sample_seeded'`, p.ActiveTenant.ID).Scan(&sampleSeeded)
	writeData(w, http.StatusOK, map[string]any{
		"role": role, "title": title, "description": description, "steps": steps,
		"completed_topics": completed, "total_topics": total, "sample_seeded": sampleSeeded,
	}, nil)
}

// handleSeedSampleData creates a demo customer and order once per workspace.
func (a *API) handleSeedSampleData(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "settings.manage") {
		return
	}
	tenantID := p.ActiveTenant.ID
	var seeded bool
	_ = a.pool.QueryRow(r.Context(), `
		SELECT COALESCE((value)::text::boolean, false) FROM tenant_settings
		WHERE tenant_id=$1 AND key='onboarding.sample_seeded'`, tenantID).Scan(&seeded)
	if seeded {
		writeData(w, http.StatusOK, map[string]any{"status": "already_seeded"}, nil)
		return
	}
	var customerID, orderID, orderNumber string
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		customerCode, err := numbering.Next(r.Context(), tx, tenantID, "customer", "CUS-", 4)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customers (tenant_id, code, name, customer_type, email, phone, created_by, updated_by)
			VALUES ($1,$2,'Sample Buyer','business','sample@example.com','+910000000000',$3,$3)
			RETURNING id`, tenantID, customerCode, p.User.ID).Scan(&customerID); err != nil {
			return err
		}
		number, err := numbering.Next(r.Context(), tx, tenantID, "sales_order", "SO-", 5)
		if err != nil {
			return err
		}
		orderNumber = number
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO sales_orders
				(tenant_id, order_number, customer_id, received_date, promised_delivery_date,
				 status, priority, currency, subtotal, tax_total, grand_total, notes, created_by, updated_by)
			VALUES ($1,$2,$3,CURRENT_DATE,CURRENT_DATE + 7,'confirmed','normal','INR',
			        1000,180,1180,'Sample order created by the onboarding guide',$4,$4)
			RETURNING id`, tenantID, number, customerID, p.User.ID).Scan(&orderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO sales_order_lines
				(tenant_id, order_id, description, quantity, unit, unit_rate, tax_rate,
				 line_subtotal, tax_amount, line_total, sort_order)
			VALUES ($1,$2,'Sample cotton fabric',10,'m',100,18,1000,180,1180,0)`,
			tenantID, orderID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO tenant_settings (tenant_id, key, value, updated_by, updated_at)
			VALUES ($1,'onboarding.sample_seeded','true'::jsonb,$2,now())
			ON CONFLICT (tenant_id, key) DO UPDATE SET value='true'::jsonb, updated_at=now()`,
			tenantID, p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "onboarding.sample_data_created", EntityType: "tenant", EntityID: &tenantID,
			After:         map[string]any{"customer_id": customerID, "order_id": orderID, "order_number": orderNumber},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]any{
		"status": "created", "customer_id": customerID, "order_id": orderID, "order_number": orderNumber,
	}, nil)
}

var _ = time.Now

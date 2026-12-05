package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sewio/sewio/internal/audit"
	"github.com/sewio/sewio/internal/database"
	"github.com/sewio/sewio/internal/identity"
)

func (a *API) handleListSkills(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	rows, err := a.pool.Query(r.Context(), `SELECT id, code, name FROM skills WHERE tenant_id=$1 ORDER BY name`,
		p.ActiveTenant.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name string
		if err := rows.Scan(&id, &code, &name); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": name})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateSkill(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" || len(req.Code) > 40 || len(req.Name) > 120 {
		a.fail(w, r, invalid("code", "REQUIRED", "Skill code and name are required."))
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO skills (tenant_id, code, name) VALUES ($1,$2,$3)
		ON CONFLICT (tenant_id, code) DO UPDATE SET name=EXCLUDED.name RETURNING id`,
		p.ActiveTenant.ID, req.Code, req.Name).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleGetWorkerSkills(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	workerID := r.PathValue("id")
	if _, err := uuid.Parse(workerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT s.id, s.code, s.name, ws.proficiency, COALESCE(ws.certified_on::text,''),
		       COALESCE(ws.years_experience::text,'')
		FROM worker_skills ws
		JOIN skills s ON s.tenant_id=$1 AND s.id=ws.skill_id
		WHERE ws.worker_id=$2 AND ws.tenant_id=$1 ORDER BY s.name`, p.ActiveTenant.ID, workerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, code, name, proficiency, certified, years string
		if err := rows.Scan(&id, &code, &name, &proficiency, &certified, &years); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"skill_id": id, "code": code, "name": name,
			"proficiency": proficiency, "certified_on": certified, "years_experience": years})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleSetWorkerSkills(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	workerID := r.PathValue("id")
	if _, err := uuid.Parse(workerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Skills []struct {
			SkillID         string `json:"skill_id"`
			Proficiency     string `json:"proficiency"`
			CertifiedOn     string `json:"certified_on"`
			YearsExperience string `json:"years_experience"`
		} `json:"skills"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM workers WHERE tenant_id=$1 AND id=$2)`,
		tenantID, workerID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	err := database.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM worker_skills WHERE tenant_id=$1 AND worker_id=$2`,
			tenantID, workerID); err != nil {
			return err
		}
		for _, skill := range req.Skills {
			if _, err := uuid.Parse(skill.SkillID); err != nil {
				return invalid("skill_id", "INVALID", "Each skill needs a valid id.")
			}
			proficiency := strings.ToLower(strings.TrimSpace(skill.Proficiency))
			if proficiency == "" {
				proficiency = "intermediate"
			}
			if proficiency != "beginner" && proficiency != "intermediate" && proficiency != "advanced" && proficiency != "expert" {
				return invalid("proficiency", "INVALID", "Proficiency is not supported.")
			}
			var certified any
			if strings.TrimSpace(skill.CertifiedOn) != "" {
				parsed, err := parseDate(skill.CertifiedOn, "certified_on")
				if err != nil {
					return err
				}
				certified = parsed.Format("2006-01-02")
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO worker_skills (tenant_id, worker_id, skill_id, proficiency, certified_on, years_experience)
				VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::numeric)
				ON CONFLICT (worker_id, skill_id) DO UPDATE SET proficiency=EXCLUDED.proficiency,
				  certified_on=EXCLUDED.certified_on, years_experience=EXCLUDED.years_experience, updated_at=now()`,
				tenantID, workerID, skill.SkillID, proficiency, certified, skill.YearsExperience); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			TenantID: &tenantID, ActorUserID: &p.User.ID,
			Action: "workforce.skills_updated", EntityType: "worker", EntityID: &workerID,
			After:         map[string]any{"skills": len(req.Skills)},
			CorrelationID: correlationID(r.Context()),
		})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]string{"status": "updated"}, nil)
}

func (a *API) handleListTraining(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.view") {
		return
	}
	workerID := r.PathValue("id")
	if _, err := uuid.Parse(workerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT id, title, COALESCE(provider,''), training_date::text, COALESCE(expiry_date::text,''),
		       status, certificate_attachment_id, COALESCE(notes,''), created_at
		FROM training_records WHERE tenant_id=$1 AND worker_id=$2
		ORDER BY training_date DESC`, p.ActiveTenant.ID, workerID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	today := time.Now().Format("2006-01-02")
	out := []map[string]any{}
	for rows.Next() {
		var id, title, provider, date, expiry, status, notes string
		var attachmentID *string
		var createdAt time.Time
		if err := rows.Scan(&id, &title, &provider, &date, &expiry, &status, &attachmentID, &notes, &createdAt); err != nil {
			a.fail(w, r, err)
			return
		}
		state := status
		if expiry != "" && expiry < today {
			state = "expired"
		}
		out = append(out, map[string]any{"id": id, "title": title, "provider": provider,
			"training_date": date, "expiry_date": expiry, "status": state,
			"certificate_attachment_id": attachmentID, "notes": notes, "created_at": createdAt})
	}
	writeData(w, http.StatusOK, out, nil)
}

func (a *API) handleCreateTraining(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "workforce.edit") {
		return
	}
	workerID := r.PathValue("id")
	if _, err := uuid.Parse(workerID); err != nil {
		a.fail(w, r, errNotFound)
		return
	}
	var req struct {
		Title         string `json:"title"`
		Provider      string `json:"provider"`
		TrainingDate  string `json:"training_date"`
		ExpiryDate    string `json:"expiry_date"`
		Status        string `json:"status"`
		CertificateID string `json:"certificate_attachment_id"`
		Notes         string `json:"notes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		a.fail(w, r, err)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 200 {
		a.fail(w, r, invalid("title", "REQUIRED", "Training title is required."))
		return
	}
	date, err := parseDate(req.TrainingDate, "training_date")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var expiry any
	if strings.TrimSpace(req.ExpiryDate) != "" {
		parsed, err := parseDate(req.ExpiryDate, "expiry_date")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		expiry = parsed.Format("2006-01-02")
	}
	if req.Status == "" {
		req.Status = "completed"
	}
	switch req.Status {
	case "scheduled", "completed", "expired", "cancelled":
	default:
		a.fail(w, r, invalid("status", "INVALID", "Training status is not supported."))
		return
	}
	if req.CertificateID != "" {
		if _, err := uuid.Parse(req.CertificateID); err != nil {
			a.fail(w, r, invalid("certificate_attachment_id", "INVALID", "Select a valid attachment."))
			return
		}
	}
	tenantID := p.ActiveTenant.ID
	var exists bool
	if err := a.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM workers WHERE tenant_id=$1 AND id=$2)`,
		tenantID, workerID).Scan(&exists); err != nil || !exists {
		a.fail(w, r, errNotFound)
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `
		INSERT INTO training_records (tenant_id, worker_id, title, provider, training_date, expiry_date,
		  status, certificate_attachment_id, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,$9,$10) RETURNING id`,
		tenantID, workerID, req.Title, strings.TrimSpace(req.Provider), date.Format("2006-01-02"),
		expiry, req.Status, req.CertificateID, nullIfEmpty(req.Notes), p.User.ID).Scan(&id); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = audit.Record(r.Context(), a.pool, audit.Entry{
		TenantID: &tenantID, ActorUserID: &p.User.ID,
		Action: "workforce.training_recorded", EntityType: "worker", EntityID: &workerID,
		After:         map[string]any{"training_id": id, "title": req.Title},
		CorrelationID: correlationID(r.Context()),
	})
	writeData(w, http.StatusCreated, map[string]string{"id": id}, nil)
}

func (a *API) handleSkillMatrix(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) || !requirePermission(w, r, p, "reports.view") {
		return
	}
	tenantID := p.ActiveTenant.ID
	workerRows, err := a.pool.Query(r.Context(), `
		SELECT id, worker_code, name, employment_type, status FROM workers
		WHERE tenant_id=$1 AND status='active' ORDER BY name`, tenantID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type worker struct{ id, code, name, employment, status string }
	workers := []worker{}
	for workerRows.Next() {
		var wk worker
		if err := workerRows.Scan(&wk.id, &wk.code, &wk.name, &wk.employment, &wk.status); err != nil {
			workerRows.Close()
			a.fail(w, r, err)
			return
		}
		workers = append(workers, wk)
	}
	workerRows.Close()
	out := []map[string]any{}
	coverage := map[string]int{}
	for _, wk := range workers {
		skillRows, err := a.pool.Query(r.Context(), `
			SELECT s.code, s.name, ws.proficiency, COALESCE(ws.certified_on::text,'')
			FROM worker_skills ws JOIN skills s ON s.tenant_id=ws.tenant_id AND s.id=ws.skill_id
			WHERE ws.tenant_id=$1 AND ws.worker_id=$2 ORDER BY s.name`, tenantID, wk.id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		skills := []map[string]any{}
		for skillRows.Next() {
			var code, name, proficiency, certified string
			if err := skillRows.Scan(&code, &name, &proficiency, &certified); err != nil {
				skillRows.Close()
				a.fail(w, r, err)
				return
			}
			coverage[name]++
			skills = append(skills, map[string]any{"code": code, "name": name,
				"proficiency": proficiency, "certified_on": certified})
		}
		skillRows.Close()
		var trainings, expiring int
		_ = a.pool.QueryRow(r.Context(), `
			SELECT count(*), count(*) FILTER (WHERE expiry_date BETWEEN CURRENT_DATE AND CURRENT_DATE + 30)
			FROM training_records WHERE tenant_id=$1 AND worker_id=$2`, tenantID, wk.id).Scan(&trainings, &expiring)
		out = append(out, map[string]any{"worker_id": wk.id, "code": wk.code, "name": wk.name,
			"employment_type": wk.employment, "status": wk.status, "skills": skills,
			"training_records": trainings, "training_expiring_30d": expiring})
	}
	coverageOut := []map[string]any{}
	for name, count := range coverage {
		coverageOut = append(coverageOut, map[string]any{"skill": name, "workers": count})
	}
	writeData(w, http.StatusOK, map[string]any{"workers": out, "skill_coverage": coverageOut}, nil)
}

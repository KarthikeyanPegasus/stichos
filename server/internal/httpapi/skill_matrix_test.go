package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSkillMatrixAndTrainingRecords(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "skills@sewio.test", "SuperSecret123", "Skills Owner", "Skills Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	var workerID string
	if err := env.pool.QueryRow(ctx, `INSERT INTO workers (tenant_id, worker_code, name, wage_type) VALUES ($1,'W-SKILL','Skilled Worker','monthly') RETURNING id`,
		tenantID).Scan(&workerID); err != nil {
		t.Fatal(err)
	}
	resp, body := env.do(t, http.MethodPost, "/api/v1/skills", token, map[string]any{
		"code": "STITCH", "name": "Stitching",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("skill: %d %s", resp.StatusCode, body)
	}
	var skill struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &skill)
	resp, body = env.do(t, http.MethodPut, "/api/v1/workers/"+workerID+"/skills", token, map[string]any{
		"skills": []map[string]string{{"skill_id": skill.Data.ID, "proficiency": "advanced", "years_experience": "3.5"}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set skills: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/workers/"+workerID+"/skills", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"proficiency":"advanced"`) ||
		!strings.Contains(string(body), `"years_experience":"3.50"`) {
		t.Fatalf("worker skills: %d %s", resp.StatusCode, body)
	}
	date := func(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") }
	resp, body = env.do(t, http.MethodPost, "/api/v1/workers/"+workerID+"/training", token, map[string]any{
		"title": "Industrial safety", "provider": "Safety Institute", "training_date": date(-10),
		"expiry_date": date(20), "status": "completed",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("training: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/workers/"+workerID+"/training", token, map[string]any{
		"title": "Old machine training", "training_date": date(-400), "expiry_date": date(-5),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("old training: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/workers/"+workerID+"/training", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"expired"`) {
		t.Fatalf("training list: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/reports/skill-matrix", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"STITCH"`) ||
		!strings.Contains(string(body), `"training_expiring_30d":1`) ||
		!strings.Contains(string(body), `"workers":1`) {
		t.Fatalf("matrix: %d %s", resp.StatusCode, body)
	}
	var audits int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action IN ('workforce.skills_updated','workforce.training_recorded')`,
		tenantID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 3 {
		t.Fatalf("audits = %d", audits)
	}
}

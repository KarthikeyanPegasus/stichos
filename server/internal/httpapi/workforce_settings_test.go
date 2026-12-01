package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestWorkforceSettingsAndIntegrations(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "settings-workforce@sewio.test", "SuperSecret123", "Settings Owner", "Settings Works")
	token := registered.Data.SessionToken

	resp, body := env.do(t, http.MethodGet, "/api/v1/settings/working-hours", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("working hours: %d %s", resp.StatusCode, body)
	}
	var hoursOut struct {
		Data []workingDay `json:"data"`
	}
	_ = json.Unmarshal(body, &hoursOut)
	if len(hoursOut.Data) != 7 {
		t.Fatalf("working days = %d, want 7", len(hoursOut.Data))
	}
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/working-hours", token, map[string]any{
		"days": []map[string]any{
			{"day_of_week": 1, "is_working_day": true, "start_time": "09:30", "end_time": "18:30"},
			{"day_of_week": 2, "is_working_day": true, "start_time": "09:30", "end_time": "18:30"},
			{"day_of_week": 3, "is_working_day": true, "start_time": "09:30", "end_time": "18:30"},
			{"day_of_week": 4, "is_working_day": true, "start_time": "09:30", "end_time": "18:30"},
			{"day_of_week": 5, "is_working_day": true, "start_time": "09:30", "end_time": "18:30"},
			{"day_of_week": 6, "is_working_day": false, "start_time": "09:30", "end_time": "18:30"},
			{"day_of_week": 7, "is_working_day": false, "start_time": "09:30", "end_time": "18:30"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save working hours: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/holidays", token, map[string]any{
		"name": "Founders Day", "date": time.Now().Format("2006-01-02"), "is_paid": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create holiday: %d %s", resp.StatusCode, body)
	}
	var holidayOut struct {
		Data holiday `json:"data"`
	}
	_ = json.Unmarshal(body, &holidayOut)
	resp, _ = env.do(t, http.MethodDelete, "/api/v1/settings/holidays/"+holidayOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete holiday status = %d", resp.StatusCode)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/leave-types", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Casual Leave") || !strings.Contains(string(body), "Paid Leave") {
		t.Fatalf("leave types: %d %s", resp.StatusCode, body)
	}
	var leaveTypes struct {
		Data []leaveType `json:"data"`
	}
	_ = json.Unmarshal(body, &leaveTypes)
	if len(leaveTypes.Data) < 2 {
		t.Fatalf("default leave types missing")
	}

	resp, body = env.do(t, http.MethodPost, "/api/v1/workers", token, map[string]any{"name": "Leave Worker"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create worker: %d %s", resp.StatusCode, body)
	}
	var workerOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &workerOut)

	today := time.Now().Format("2006-01-02")
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/worker-leaves", token, map[string]any{
		"worker_id": workerOut.Data.ID, "leave_type_id": leaveTypes.Data[0].ID,
		"start_date": today, "end_date": time.Now().AddDate(0, 0, 1).Format("2006-01-02"),
		"reason": "Family event",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create leave: %d %s", resp.StatusCode, body)
	}
	var leaveOut struct {
		Data workerLeave `json:"data"`
	}
	_ = json.Unmarshal(body, &leaveOut)
	if !decimal.RequireFromString(leaveOut.Data.Days).Equal(decimal.RequireFromString("2")) {
		t.Fatalf("leave days = %s, want 2", leaveOut.Data.Days)
	}
	resp, body = env.do(t, http.MethodPatch, "/api/v1/settings/worker-leaves/"+leaveOut.Data.ID, token, map[string]any{"status": "approved"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve leave: %d %s", resp.StatusCode, body)
	}

	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/integrations/payment/razorpay", token, map[string]any{
		"enabled": true, "config": map[string]any{"key_id": "rzp_test", "key_secret": "secret"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save integration: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/settings/integrations", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "razorpay") {
		t.Fatalf("list integrations: %d %s", resp.StatusCode, body)
	}
}

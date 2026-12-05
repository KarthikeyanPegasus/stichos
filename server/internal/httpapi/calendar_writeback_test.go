package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCalendarTwoWayWritebackGoogleAndOutlook(t *testing.T) {
	today := time.Now().Format("2006-01-02")
	var mu sync.Mutex
	patches := 0
	googleCreated := 0
	outlookCreated := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/calendar/v3/calendars/primary/events"):
			_, _ = w.Write([]byte(fmt.Sprintf(`{"items":[{"id":"evt-remote-1","summary":"Factory visit","description":"Remote event","updated":"2026-11-30T10:00:00Z","start":{"date":%q}}]}`, today)))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/calendar/v3/calendars/primary/events"):
			googleCreated++
			_, _ = w.Write([]byte(fmt.Sprintf(`{"id":"evt-created-%d"}`, googleCreated)))
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/calendar/v3/calendars/primary/events/"):
			patches++
			_, _ = w.Write([]byte(`{"id":"evt-created-1"}`))
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/calendar/v3/calendars/primary/events/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/v1.0/me/calendarView"):
			_, _ = w.Write([]byte(fmt.Sprintf(`{"value":[{"id":"outlook-remote-1","subject":"Buyer call","body":{"content":"<p>Remote outlook</p>"},"lastModifiedDateTime":"2026-11-30T10:00:00Z","start":{"dateTime":%q}}]}`, today+"T09:00:00.0000000")))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1.0/me/events"):
			outlookCreated++
			_, _ = w.Write([]byte(fmt.Sprintf(`{"id":"outlook-created-%d"}`, outlookCreated)))
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/v1.0/me/events/"):
			patches++
			_, _ = w.Write([]byte(`{"id":"outlook-created-1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "writeback@sewio.test", "SuperSecret123", "Writeback Owner", "Writeback Works")
	token := reg.Data.SessionToken
	tenantID := reg.Data.ActiveTenant.ID
	ctx := t.Context()

	resp, body := env.do(t, http.MethodPut, "/api/v1/settings/integrations/calendar/google_calendar", token, map[string]any{
		"enabled": true, "config": map[string]string{"access_token": "test-token", "base_url": server.URL},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save google: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/calendar/local-events", token, map[string]any{
		"title": "Production planning", "description": "Local note", "date": today,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create local event: %d %s", resp.StatusCode, body)
	}
	var localOut struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &localOut)

	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/integrations/calendar/google_calendar/sync-two-way?from=2026-11-01&to=2026-12-31", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("google two-way: %d %s", resp.StatusCode, body)
	}
	var syncOut struct {
		Data struct {
			Pulled int `json:"pulled"`
			Pushed int `json:"pushed"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &syncOut)
	if syncOut.Data.Pulled != 1 || syncOut.Data.Pushed != 1 || googleCreated != 1 {
		t.Fatalf("google sync: %+v created=%d", syncOut.Data, googleCreated)
	}
	var pulledTitle, localExternal string
	if err := env.pool.QueryRow(ctx, `
		SELECT title FROM calendar_local_events WHERE tenant_id=$1 AND source='google_calendar' AND external_id='evt-remote-1'`,
		tenantID).Scan(&pulledTitle); err != nil {
		t.Fatalf("pulled event: %v", err)
	}
	if err := env.pool.QueryRow(ctx, `
		SELECT external_id FROM calendar_local_events WHERE tenant_id=$1 AND id=$2`,
		tenantID, localOut.Data.ID).Scan(&localExternal); err != nil {
		t.Fatalf("local event external id: %v", err)
	}
	if pulledTitle != "Factory visit" || localExternal != "evt-created-1" {
		t.Fatalf("pulled=%q external=%q", pulledTitle, localExternal)
	}

	// Local edit pushes a patch back instead of creating a duplicate.
	resp, body = env.do(t, http.MethodPatch, "/api/v1/calendar/local-events/"+localOut.Data.ID, token,
		map[string]any{"title": "Production planning (updated)"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update local: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/integrations/calendar/google_calendar/sync-two-way?from=2026-11-01&to=2026-12-31", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("google second sync: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &syncOut)
	if syncOut.Data.Pushed != 1 || patches != 1 || googleCreated != 1 {
		t.Fatalf("google update sync: %+v patches=%d created=%d", syncOut.Data, patches, googleCreated)
	}

	// Outlook pulls and pushes through the same local store.
	resp, body = env.do(t, http.MethodPut, "/api/v1/settings/integrations/calendar/outlook_calendar", token, map[string]any{
		"enabled": true, "config": map[string]string{"access_token": "outlook-token", "base_url": server.URL},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save outlook: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/calendar/local-events", token, map[string]any{
		"title": "Outlook planning", "description": "Pushed to outlook", "date": today,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create outlook local event: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/settings/integrations/calendar/outlook_calendar/sync-two-way?from=2026-11-01&to=2026-12-31", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("outlook two-way: %d %s", resp.StatusCode, body)
	}
	_ = json.Unmarshal(body, &syncOut)
	if syncOut.Data.Pulled != 1 || syncOut.Data.Pushed != 1 || outlookCreated != 1 {
		t.Fatalf("outlook sync: %+v created=%d", syncOut.Data, outlookCreated)
	}
	var outlookDescription string
	if err := env.pool.QueryRow(ctx, `
		SELECT description FROM calendar_local_events
		WHERE tenant_id=$1 AND source='outlook_calendar' AND external_id='outlook-remote-1'`,
		tenantID).Scan(&outlookDescription); err != nil {
		t.Fatalf("outlook pulled event: %v", err)
	}
	if outlookDescription != "Remote outlook" {
		t.Fatalf("outlook description = %q", outlookDescription)
	}

	// Local events appear in the main calendar feed.
	resp, body = env.do(t, http.MethodGet, "/api/v1/calendar/events?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Production planning (updated)") ||
		!strings.Contains(string(body), `"type":"calendar"`) {
		t.Fatalf("calendar feed: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/calendar/local-events?from="+today+"&to="+today, token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"source":"google_calendar"`) ||
		!strings.Contains(string(body), `"source":"outlook_calendar"`) {
		t.Fatalf("local events list: %d %s", resp.StatusCode, body)
	}

	// Deleting a synced local event also removes it from the provider.
	resp, body = env.do(t, http.MethodDelete, "/api/v1/calendar/local-events/"+localOut.Data.ID, token, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete synced event: %d %s", resp.StatusCode, body)
	}
	var remaining int
	if err := env.pool.QueryRow(ctx, `
		SELECT count(*) FROM calendar_local_events WHERE tenant_id=$1 AND id=$2`,
		tenantID, localOut.Data.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("event still present after delete")
	}
}

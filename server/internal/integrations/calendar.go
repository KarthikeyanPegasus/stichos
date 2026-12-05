package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type CalendarItem struct {
	ID          string
	Summary     string
	Description string
	Date        string
}

// GoogleAccessToken exchanges a stored refresh token for an access token.
func GoogleAccessToken(ctx context.Context, config map[string]any) (string, error) {
	if token := configString(config, "access_token"); token != "" {
		return token, nil
	}
	form := url.Values{
		"client_id":     {configString(config, "client_id")},
		"client_secret": {configString(config, "client_secret")},
		"refresh_token": {configString(config, "refresh_token")},
		"grant_type":    {"refresh_token"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		calendarBaseURL(config, "https://oauth2.googleapis.com")+"/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("google token returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.AccessToken == "" {
		return "", fmt.Errorf("google did not return an access token")
	}
	return parsed.AccessToken, nil
}

func googleCalendarID(config map[string]any) string {
	id := configString(config, "calendar_id")
	if id == "" {
		return "primary"
	}
	return url.PathEscape(id)
}

// TestGoogleCalendar fetches calendar metadata and validates credentials.
func TestGoogleCalendar(ctx context.Context, config map[string]any) error {
	token, err := GoogleAccessToken(ctx, config)
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://www.googleapis.com/calendar/v3/calendars/"+googleCalendarID(config), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	return expectSuccess(req)
}

// SyncGoogleCalendar creates all-day events for upcoming order and delivery dates.
func SyncGoogleCalendar(ctx context.Context, config map[string]any, items []CalendarItem) (int, error) {
	token, err := GoogleAccessToken(ctx, config)
	if err != nil {
		return 0, err
	}
	created := 0
	for _, item := range items {
		payload := map[string]any{
			"summary":     item.Summary,
			"description": item.Description,
			"start":       map[string]string{"date": item.Date},
			"end":         map[string]string{"date": item.Date},
		}
		body, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
			"https://www.googleapis.com/calendar/v3/calendars/"+googleCalendarID(config)+"/events", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			return created, err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return created, fmt.Errorf("google event create returned %d", resp.StatusCode)
		}
		created++
	}
	return created, nil
}

// BuildICS renders a subscribeable iCalendar feed.
func BuildICS(name string, items []CalendarItem) string {
	var out strings.Builder
	out.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Sewio//Calendar//EN\r\n")
	out.WriteString("X-WR-CALNAME:" + icsEscape(name) + "\r\n")
	stamp := time.Now().UTC().Format("20060102T150405Z")
	for _, item := range items {
		date := strings.ReplaceAll(item.Date, "-", "")
		out.WriteString("BEGIN:VEVENT\r\n")
		out.WriteString("UID:" + item.ID + "@sewio\r\n")
		out.WriteString("DTSTAMP:" + stamp + "\r\n")
		out.WriteString("DTSTART;VALUE=DATE:" + date + "\r\n")
		out.WriteString("DTEND;VALUE=DATE:" + date + "\r\n")
		out.WriteString("SUMMARY:" + icsEscape(item.Summary) + "\r\n")
		out.WriteString("DESCRIPTION:" + icsEscape(item.Description) + "\r\n")
		out.WriteString("END:VEVENT\r\n")
	}
	out.WriteString("END:VCALENDAR\r\n")
	return out.String()
}

func icsEscape(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, ";", "\\;")
	value = strings.ReplaceAll(value, ",", "\\,")
	value = strings.ReplaceAll(value, "\n", "\\n")
	return value
}

// RemoteCalendarEvent is a calendar event pulled from an external provider.
type RemoteCalendarEvent struct {
	ExternalID  string
	Summary     string
	Description string
	Date        string
	UpdatedAt   time.Time
}

func calendarBaseURL(config map[string]any, fallback string) string {
	if base := strings.TrimRight(configString(config, "base_url"), "/"); base != "" {
		return base
	}
	return fallback
}

// PullGoogleCalendar lists events between two dates.
func PullGoogleCalendar(ctx context.Context, config map[string]any, from, to string) ([]RemoteCalendarEvent, error) {
	token, err := GoogleAccessToken(ctx, config)
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"timeMin":      {from + "T00:00:00Z"},
		"timeMax":      {to + "T23:59:59Z"},
		"singleEvents": {"true"},
		"orderBy":      {"startTime"},
		"maxResults":   {"250"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		calendarBaseURL(config, "https://www.googleapis.com")+"/calendar/v3/calendars/"+
			googleCalendarID(config)+"/events?"+query.Encode(), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("google calendar list returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Items []struct {
			ID          string `json:"id"`
			Summary     string `json:"summary"`
			Description string `json:"description"`
			Updated     string `json:"updated"`
			Start       struct {
				Date     string `json:"date"`
				DateTime string `json:"dateTime"`
			} `json:"start"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]RemoteCalendarEvent, 0, len(parsed.Items))
	for _, item := range parsed.Items {
		date := item.Start.Date
		if date == "" && len(item.Start.DateTime) >= 10 {
			date = item.Start.DateTime[:10]
		}
		updated, _ := time.Parse(time.RFC3339, item.Updated)
		out = append(out, RemoteCalendarEvent{ExternalID: item.ID, Summary: item.Summary,
			Description: item.Description, Date: date, UpdatedAt: updated})
	}
	return out, nil
}

// UpsertGoogleCalendarEvent creates or patches an all-day event and returns its ID.
func UpsertGoogleCalendarEvent(ctx context.Context, config map[string]any, externalID string, item CalendarItem) (string, error) {
	token, err := GoogleAccessToken(ctx, config)
	if err != nil {
		return "", err
	}
	payload := map[string]any{
		"summary":     item.Summary,
		"description": item.Description,
		"start":       map[string]string{"date": item.Date},
		"end":         map[string]string{"date": item.Date},
	}
	body, _ := json.Marshal(payload)
	method := http.MethodPost
	endpoint := calendarBaseURL(config, "https://www.googleapis.com") + "/calendar/v3/calendars/" + googleCalendarID(config) + "/events"
	if externalID != "" {
		method = http.MethodPatch
		endpoint += "/" + url.PathEscape(externalID)
	}
	req, _ := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("google event %s returned %d: %s", method, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	if parsed.ID == "" {
		parsed.ID = externalID
	}
	return parsed.ID, nil
}

// OutlookAccessToken returns a Graph token from config or exchanges a refresh token.
func OutlookAccessToken(ctx context.Context, config map[string]any) (string, error) {
	if token := configString(config, "access_token"); token != "" {
		return token, nil
	}
	form := url.Values{
		"client_id":     {configString(config, "client_id")},
		"client_secret": {configString(config, "client_secret")},
		"refresh_token": {configString(config, "refresh_token")},
		"grant_type":    {"refresh_token"},
		"scope":         {"offline_access Calendars.ReadWrite"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		calendarBaseURL(config, "https://login.microsoftonline.com")+"/common/oauth2/v2.0/token",
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("microsoft token returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.AccessToken == "" {
		return "", fmt.Errorf("microsoft did not return an access token")
	}
	return parsed.AccessToken, nil
}

// PullOutlookCalendar lists calendarView events between two dates.
func PullOutlookCalendar(ctx context.Context, config map[string]any, from, to string) ([]RemoteCalendarEvent, error) {
	token, err := OutlookAccessToken(ctx, config)
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"startDateTime": {from + "T00:00:00Z"},
		"endDateTime":   {to + "T23:59:59Z"},
		"$top":          {"250"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		calendarBaseURL(config, "https://graph.microsoft.com")+"/v1.0/me/calendarView?"+query.Encode(), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("outlook calendar list returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Value []struct {
			ID      string `json:"id"`
			Subject string `json:"subject"`
			Body    struct {
				Content string `json:"content"`
			} `json:"body"`
			LastModified string `json:"lastModifiedDateTime"`
			Start        struct {
				DateTime string `json:"dateTime"`
			} `json:"start"`
		} `json:"value"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]RemoteCalendarEvent, 0, len(parsed.Value))
	for _, item := range parsed.Value {
		date := ""
		if len(item.Start.DateTime) >= 10 {
			date = item.Start.DateTime[:10]
		}
		updated, _ := time.Parse(time.RFC3339, item.LastModified)
		out = append(out, RemoteCalendarEvent{ExternalID: item.ID, Summary: item.Subject,
			Description: stripHTML(item.Body.Content), Date: date, UpdatedAt: updated})
	}
	return out, nil
}

// UpsertOutlookCalendarEvent creates or patches an all-day event and returns its ID.
func UpsertOutlookCalendarEvent(ctx context.Context, config map[string]any, externalID string, item CalendarItem) (string, error) {
	token, err := OutlookAccessToken(ctx, config)
	if err != nil {
		return "", err
	}
	end := item.Date
	if parsed, err := time.Parse("2006-01-02", item.Date); err == nil {
		end = parsed.AddDate(0, 0, 1).Format("2006-01-02")
	}
	payload := map[string]any{
		"subject":  item.Summary,
		"body":     map[string]string{"contentType": "text", "content": item.Description},
		"isAllDay": true,
		"start":    map[string]string{"dateTime": item.Date + "T00:00:00", "timeZone": "UTC"},
		"end":      map[string]string{"dateTime": end + "T00:00:00", "timeZone": "UTC"},
	}
	body, _ := json.Marshal(payload)
	method := http.MethodPost
	endpoint := calendarBaseURL(config, "https://graph.microsoft.com") + "/v1.0/me/events"
	if externalID != "" {
		method = http.MethodPatch
		endpoint += "/" + url.PathEscape(externalID)
	}
	req, _ := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("outlook event %s returned %d: %s", method, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	if parsed.ID == "" {
		parsed.ID = externalID
	}
	return parsed.ID, nil
}

func stripHTML(value string) string {
	var out strings.Builder
	inTag := false
	for _, r := range value {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			out.WriteRune(r)
		}
	}
	return strings.TrimSpace(out.String())
}

// DeleteGoogleCalendarEvent removes an external event. Missing events are ignored.
func DeleteGoogleCalendarEvent(ctx context.Context, config map[string]any, externalID string) error {
	token, err := GoogleAccessToken(ctx, config)
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodDelete,
		calendarBaseURL(config, "https://www.googleapis.com")+"/calendar/v3/calendars/"+
			googleCalendarID(config)+"/events/"+url.PathEscape(externalID), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone ||
		(resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	return fmt.Errorf("google event delete returned %d", resp.StatusCode)
}

// DeleteOutlookCalendarEvent removes an external event. Missing events are ignored.
func DeleteOutlookCalendarEvent(ctx context.Context, config map[string]any, externalID string) error {
	token, err := OutlookAccessToken(ctx, config)
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodDelete,
		calendarBaseURL(config, "https://graph.microsoft.com")+"/v1.0/me/events/"+url.PathEscape(externalID), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone ||
		(resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	return fmt.Errorf("outlook event delete returned %d", resp.StatusCode)
}

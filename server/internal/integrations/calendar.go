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
	form := url.Values{
		"client_id":     {configString(config, "client_id")},
		"client_secret": {configString(config, "client_secret")},
		"refresh_token": {configString(config, "refresh_token")},
		"grant_type":    {"refresh_token"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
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

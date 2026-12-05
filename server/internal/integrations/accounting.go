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

// JournalLine is a single debit or credit posting.
type JournalLine struct {
	Account string
	Amount  string
	Debit   bool
	Note    string
}

// JournalEntry is one balanced accounting voucher.
type JournalEntry struct {
	Date      string
	Reference string
	Narration string
	Party     string
	Lines     []JournalLine
}

func accountingBaseURL(config map[string]any, key, fallback string) string {
	if base := strings.TrimRight(configString(config, key), "/"); base != "" {
		return base
	}
	return fallback
}

// ZohoAccessToken exchanges a refresh token for a Zoho Books access token.
func ZohoAccessToken(ctx context.Context, config map[string]any) (string, error) {
	if token := configString(config, "access_token"); token != "" {
		return token, nil
	}
	region := configString(config, "region")
	if region == "" {
		region = "com"
	}
	form := url.Values{
		"refresh_token": {configString(config, "refresh_token")},
		"client_id":     {configString(config, "client_id")},
		"client_secret": {configString(config, "client_secret")},
		"grant_type":    {"refresh_token"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://accounts.zoho."+region+"/oauth/v2/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("zoho token returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if parsed.AccessToken == "" {
		return "", fmt.Errorf("zoho token error: %s", parsed.Error)
	}
	return parsed.AccessToken, nil
}

// TestZohoBooks verifies credentials by fetching the organisation list.
func TestZohoBooks(ctx context.Context, config map[string]any) error {
	token, err := ZohoAccessToken(ctx, config)
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		accountingBaseURL(config, "base_url", "https://www.zohoapis.com")+"/books/v3/organizations", nil)
	req.Header.Set("Authorization", "Zoho-oauthtoken "+token)
	return expectSuccess(req)
}

// PushZohoJournal creates one journal entry in Zoho Books.
func PushZohoJournal(ctx context.Context, config map[string]any, entry JournalEntry) error {
	token, err := ZohoAccessToken(ctx, config)
	if err != nil {
		return err
	}
	lines := make([]map[string]any, 0, len(entry.Lines))
	for _, line := range entry.Lines {
		lines = append(lines, map[string]any{
			"account_id":      line.Account,
			"description":     line.Note,
			"debit_or_credit": map[bool]string{true: "debit", false: "credit"}[line.Debit],
			"amount":          line.Amount,
		})
	}
	payload := map[string]any{
		"journal_date":     entry.Date,
		"reference_number": entry.Reference,
		"notes":            entry.Narration,
		"line_items":       lines,
	}
	body, _ := json.Marshal(payload)
	endpoint := accountingBaseURL(config, "base_url", "https://www.zohoapis.com") +
		"/books/v3/journals?organization_id=" + url.QueryEscape(configString(config, "organization_id"))
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	req.Header.Set("Authorization", "Zoho-oauthtoken "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("zoho journal returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	if parsed.Code != 0 && parsed.Code != 201 && parsed.Code != 200 {
		return fmt.Errorf("zoho journal error %d: %s", parsed.Code, parsed.Message)
	}
	return nil
}

// QuickBooksAccessToken exchanges a refresh token for an Intuit access token.
func QuickBooksAccessToken(ctx context.Context, config map[string]any) (string, error) {
	if token := configString(config, "access_token"); token != "" {
		return token, nil
	}
	form := url.Values{
		"refresh_token": {configString(config, "refresh_token")},
		"grant_type":    {"refresh_token"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		accountingBaseURL(config, "token_base_url", "https://oauth.platform.intuit.com")+"/oauth2/v1/tokens/bearer",
		strings.NewReader(form.Encode()))
	req.SetBasicAuth(configString(config, "client_id"), configString(config, "client_secret"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("quickbooks token returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.AccessToken == "" {
		return "", fmt.Errorf("quickbooks did not return an access token")
	}
	return parsed.AccessToken, nil
}

func quickBooksCompanyURL(config map[string]any) string {
	return accountingBaseURL(config, "base_url", "https://quickbooks.api.intuit.com") +
		"/v3/company/" + url.PathEscape(configString(config, "realm_id"))
}

// TestQuickBooks fetches company info to verify credentials and realm access.
func TestQuickBooks(ctx context.Context, config map[string]any) error {
	token, err := QuickBooksAccessToken(ctx, config)
	if err != nil {
		return err
	}
	realm := configString(config, "realm_id")
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		quickBooksCompanyURL(config)+"/companyinfo/"+url.PathEscape(realm), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	return expectSuccess(req)
}

// PushQuickBooksJournal creates one journal entry in QuickBooks Online.
func PushQuickBooksJournal(ctx context.Context, config map[string]any, entry JournalEntry) error {
	token, err := QuickBooksAccessToken(ctx, config)
	if err != nil {
		return err
	}
	lines := make([]map[string]any, 0, len(entry.Lines))
	for _, line := range entry.Lines {
		posting := "Credit"
		if line.Debit {
			posting = "Debit"
		}
		lines = append(lines, map[string]any{
			"DetailType":  "JournalEntryLineDetail",
			"Amount":      line.Amount,
			"Description": line.Note,
			"JournalEntryLineDetail": map[string]any{
				"PostingType": posting,
				"AccountRef":  map[string]string{"value": line.Account},
			},
		})
	}
	payload := map[string]any{
		"DocNumber":   entry.Reference,
		"TxnDate":     entry.Date,
		"PrivateNote": entry.Narration,
		"Line":        lines,
	}
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		quickBooksCompanyURL(config)+"/journalentry?minorversion=65", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("quickbooks journal returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

var _ = time.Now

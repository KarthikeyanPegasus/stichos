package integrations

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type CheckoutRequest struct {
	InvoiceID   string
	Description string
	Amount      decimal.Decimal
	Currency    string
	SuccessURL  string
	CancelURL   string
}

type CheckoutResult struct {
	ProviderOrderID string
	CheckoutURL     string
	Status          string
	Raw             map[string]any
}

var httpClient = &http.Client{Timeout: 20 * time.Second}

var (
	ErrRazorpayUnauthorized = errors.New("razorpay authentication failed")
	ErrRazorpayAmount       = errors.New("razorpay order amount must be at least 100 paise")
)

func configString(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return strings.TrimSpace(value)
}

// Test verifies provider credentials without creating a charge.
func Test(ctx context.Context, provider string, config map[string]any) error {
	switch provider {
	case "razorpay":
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.razorpay.com/v1/payments?count=1", nil)
		req.SetBasicAuth(configString(config, "key_id"), configString(config, "key_secret"))
		return expectSuccess(req)
	case "stripe":
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.stripe.com/v1/balance", nil)
		req.Header.Set("Authorization", "Bearer "+configString(config, "secret_key"))
		return expectSuccess(req)
	case "paypal":
		_, err := paypalToken(ctx, config)
		return err
	default:
		return fmt.Errorf("unsupported payment provider %q", provider)
	}
}

func expectSuccess(req *http.Request) error {
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("provider returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// CreateCheckout creates a hosted checkout for an invoice.
func CreateCheckout(ctx context.Context, provider string, config map[string]any, req CheckoutRequest) (CheckoutResult, error) {
	switch provider {
	case "razorpay":
		return razorpayCheckout(ctx, config, req)
	case "stripe":
		return stripeCheckout(ctx, config, req)
	case "paypal":
		return paypalCheckout(ctx, config, req)
	default:
		return CheckoutResult{}, fmt.Errorf("unsupported payment provider %q", provider)
	}
}

type RazorpayOrder struct {
	ID       string
	Amount   int64
	Currency string
	Status   string
	Raw      map[string]any
}

// CreateRazorpayOrder creates a Standard Checkout order. The amount is rounded
// to paise and must be at least 100 paise.
func CreateRazorpayOrder(ctx context.Context, config map[string]any, amount decimal.Decimal, currency, receipt string, notes map[string]string) (RazorpayOrder, error) {
	amountPaise := amount.Mul(decimal.NewFromInt(100)).Round(0).IntPart()
	if amountPaise < 100 {
		return RazorpayOrder{}, ErrRazorpayAmount
	}
	payload := map[string]any{
		"amount":   amountPaise,
		"currency": strings.ToUpper(currency),
		"receipt":  receipt,
		"notes":    notes,
	}
	body, _ := json.Marshal(payload)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.razorpay.com/v1/orders", bytes.NewReader(body))
	httpReq.SetBasicAuth(configString(config, "key_id"), configString(config, "key_secret"))
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return RazorpayOrder{}, err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return RazorpayOrder{}, ErrRazorpayUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RazorpayOrder{}, fmt.Errorf("razorpay order returned %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	var parsed struct {
		ID       string `json:"id"`
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return RazorpayOrder{}, err
	}
	return RazorpayOrder{ID: parsed.ID, Amount: parsed.Amount, Currency: parsed.Currency, Status: parsed.Status, Raw: decodeMap(rawBody)}, nil
}

// VerifyRazorpaySignature checks the Standard Checkout response signature.
func VerifyRazorpaySignature(secret, orderID, paymentID, signature string) bool {
	if secret == "" || orderID == "" || paymentID == "" || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(orderID + "|" + paymentID))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(signature))
}

type RazorpaySubscription struct {
	ID       string
	Status   string
	ShortURL string
	Raw      map[string]any
}

// CreateRazorpayPlan creates (or re-creates) a recurring plan in Razorpay. The
// interval is mapped to a Razorpay period and a fixed interval count.
func CreateRazorpayPlan(ctx context.Context, config map[string]any, name, description string, amount decimal.Decimal, currency, interval string) (string, error) {
	amountPaise := amount.Mul(decimal.NewFromInt(100)).Round(0).IntPart()
	if amountPaise < 100 {
		return "", ErrRazorpayAmount
	}
	period, count := razorpayPlanPeriod(interval)
	payload := map[string]any{
		"period":   period,
		"interval": count,
		"item": map[string]any{
			"name":        name,
			"description": description,
			"amount":      amountPaise,
			"currency":    strings.ToUpper(currency),
		},
	}
	body, _ := json.Marshal(payload)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.razorpay.com/v1/plans", bytes.NewReader(body))
	httpReq.SetBasicAuth(configString(config, "key_id"), configString(config, "key_secret"))
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", ErrRazorpayUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("razorpay plan returned %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	var parsed struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return "", err
	}
	if parsed.ID == "" {
		return "", fmt.Errorf("razorpay plan did not return an id")
	}
	return parsed.ID, nil
}

// CreateRazorpaySubscription creates a recurring subscription (autopay mandate)
// that charges after `startAt` (unix seconds, 0 = immediately).
func CreateRazorpaySubscription(ctx context.Context, config map[string]any, planID string, totalCount int, startAt int64, notes map[string]string) (RazorpaySubscription, error) {
	if strings.TrimSpace(planID) == "" {
		return RazorpaySubscription{}, ErrRazorpayAmount
	}
	if totalCount < 1 {
		totalCount = 12
	}
	payload := map[string]any{
		"plan_id":         planID,
		"total_count":     totalCount,
		"quantity":        1,
		"customer_notify": 1,
		"notes":           notes,
	}
	if startAt > 0 {
		payload["start_at"] = startAt
	}
	body, _ := json.Marshal(payload)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.razorpay.com/v1/subscriptions", bytes.NewReader(body))
	httpReq.SetBasicAuth(configString(config, "key_id"), configString(config, "key_secret"))
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return RazorpaySubscription{}, err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return RazorpaySubscription{}, ErrRazorpayUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RazorpaySubscription{}, fmt.Errorf("razorpay subscription returned %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	var parsed struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		ShortURL string `json:"short_url"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return RazorpaySubscription{}, err
	}
	return RazorpaySubscription{ID: parsed.ID, Status: parsed.Status, ShortURL: parsed.ShortURL, Raw: decodeMap(rawBody)}, nil
}

// CancelRazorpaySubscription cancels at the end of the current cycle.
func CancelRazorpaySubscription(ctx context.Context, config map[string]any, subscriptionID string) error {
	if strings.TrimSpace(subscriptionID) == "" {
		return nil
	}
	body := []byte(`{"cancel_at_cycle_end":1}`)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.razorpay.com/v1/subscriptions/"+url.PathEscape(subscriptionID)+"/cancel", bytes.NewReader(body))
	httpReq.SetBasicAuth(configString(config, "key_id"), configString(config, "key_secret"))
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return fmt.Errorf("razorpay cancel returned %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	return nil
}

// VerifyRazorpaySubscriptionSignature checks the subscription checkout response
// signature (payment_id|subscription_id).
func VerifyRazorpaySubscriptionSignature(secret, subscriptionID, paymentID, signature string) bool {
	if secret == "" || subscriptionID == "" || paymentID == "" || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(paymentID + "|" + subscriptionID))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(signature))
}

func razorpayPlanPeriod(interval string) (string, int) {
	switch strings.ToLower(strings.TrimSpace(interval)) {
	case "yearly", "annual", "annually":
		return "yearly", 1
	case "quarterly":
		return "monthly", 3
	case "weekly":
		return "weekly", 1
	case "daily":
		return "daily", 1
	default:
		return "monthly", 1
	}
}

func razorpayCheckout(ctx context.Context, config map[string]any, req CheckoutRequest) (CheckoutResult, error) {
	payload := map[string]any{
		"amount":          req.Amount.Mul(decimal.NewFromInt(100)).Round(0).IntPart(),
		"currency":        strings.ToUpper(req.Currency),
		"description":     req.Description,
		"reference_id":    req.InvoiceID,
		"callback_method": "get",
	}
	if req.SuccessURL != "" {
		payload["callback_url"] = req.SuccessURL
	}
	body, _ := json.Marshal(payload)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.razorpay.com/v1/payment_links", bytes.NewReader(body))
	httpReq.SetBasicAuth(configString(config, "key_id"), configString(config, "key_secret"))
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return CheckoutResult{}, err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckoutResult{}, fmt.Errorf("razorpay returned %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	var parsed struct {
		ID       string `json:"id"`
		ShortURL string `json:"short_url"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return CheckoutResult{}, err
	}
	return CheckoutResult{ProviderOrderID: parsed.ID, CheckoutURL: parsed.ShortURL, Status: parsed.Status, Raw: decodeMap(rawBody)}, nil
}

func stripeCheckout(ctx context.Context, config map[string]any, req CheckoutRequest) (CheckoutResult, error) {
	currency := strings.ToLower(req.Currency)
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("success_url", req.SuccessURL)
	form.Set("cancel_url", req.CancelURL)
	form.Set("client_reference_id", req.InvoiceID)
	form.Set("metadata[invoice_id]", req.InvoiceID)
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", currency)
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(req.Amount.Mul(decimal.NewFromInt(100)).Round(0).IntPart(), 10))
	form.Set("line_items[0][price_data][product_data][name]", req.Description)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v1/checkout/sessions", strings.NewReader(form.Encode()))
	httpReq.Header.Set("Authorization", "Bearer "+configString(config, "secret_key"))
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return CheckoutResult{}, err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckoutResult{}, fmt.Errorf("stripe returned %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	var parsed struct {
		ID     string `json:"id"`
		URL    string `json:"url"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return CheckoutResult{}, err
	}
	return CheckoutResult{ProviderOrderID: parsed.ID, CheckoutURL: parsed.URL, Status: parsed.Status, Raw: decodeMap(rawBody)}, nil
}

func paypalBase(config map[string]any) string {
	if strings.EqualFold(configString(config, "mode"), "live") {
		return "https://api-m.paypal.com"
	}
	return "https://api-m.sandbox.paypal.com"
}

func paypalToken(ctx context.Context, config map[string]any) (string, error) {
	form := url.Values{"grant_type": {"client_credentials"}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, paypalBase(config)+"/v1/oauth2/token", strings.NewReader(form.Encode()))
	req.SetBasicAuth(configString(config, "client_id"), configString(config, "client_secret"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("paypal token returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if parsed.AccessToken == "" {
		return "", fmt.Errorf("paypal did not return an access token")
	}
	return parsed.AccessToken, nil
}

func paypalCheckout(ctx context.Context, config map[string]any, req CheckoutRequest) (CheckoutResult, error) {
	token, err := paypalToken(ctx, config)
	if err != nil {
		return CheckoutResult{}, err
	}
	payload := map[string]any{
		"intent": "CAPTURE",
		"purchase_units": []map[string]any{{
			"reference_id": req.InvoiceID,
			"description":  req.Description,
			"amount": map[string]string{
				"currency_code": strings.ToUpper(req.Currency),
				"value":         req.Amount.Round(2).StringFixed(2),
			},
		}},
		"application_context": map[string]string{
			"return_url": req.SuccessURL,
			"cancel_url": req.CancelURL,
		},
	}
	body, _ := json.Marshal(payload)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, paypalBase(config)+"/v2/checkout/orders", bytes.NewReader(body))
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return CheckoutResult{}, err
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckoutResult{}, fmt.Errorf("paypal returned %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	var parsed struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Links  []struct {
			Href string `json:"href"`
			Rel  string `json:"rel"`
		} `json:"links"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return CheckoutResult{}, err
	}
	checkoutURL := ""
	for _, link := range parsed.Links {
		if link.Rel == "approve" {
			checkoutURL = link.Href
			break
		}
	}
	return CheckoutResult{ProviderOrderID: parsed.ID, CheckoutURL: checkoutURL, Status: parsed.Status, Raw: decodeMap(rawBody)}, nil
}

// VerifyWebhook validates the provider signature and extracts the order/payment state.
func VerifyWebhook(provider string, config map[string]any, headers http.Header, body []byte) (eventType, orderID, status string, err error) {
	switch provider {
	case "razorpay":
		secret := configString(config, "webhook_secret")
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		want := hex.EncodeToString(mac.Sum(nil))
		if secret == "" || !hmac.Equal([]byte(want), []byte(headers.Get("X-Razorpay-Signature"))) {
			return "", "", "", fmt.Errorf("invalid razorpay signature")
		}
		var event struct {
			Event   string `json:"event"`
			Payload struct {
				PaymentLink struct {
					Entity struct {
						ID     string `json:"id"`
						Status string `json:"status"`
					} `json:"entity"`
				} `json:"payment_link"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(body, &event); err != nil {
			return "", "", "", err
		}
		return event.Event, event.Payload.PaymentLink.Entity.ID, event.Payload.PaymentLink.Entity.Status, nil
	case "stripe":
		secret := configString(config, "webhook_secret")
		header := headers.Get("Stripe-Signature")
		var timestamp string
		var signatures []string
		for _, part := range strings.Split(header, ",") {
			key, value, _ := strings.Cut(part, "=")
			if key == "t" {
				timestamp = value
			}
			if key == "v1" {
				signatures = append(signatures, value)
			}
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(timestamp + "." + string(body)))
		want := hex.EncodeToString(mac.Sum(nil))
		valid := false
		for _, sig := range signatures {
			if hmac.Equal([]byte(want), []byte(sig)) {
				valid = true
			}
		}
		if secret == "" || !valid {
			return "", "", "", fmt.Errorf("invalid stripe signature")
		}
		var event struct {
			Type string `json:"type"`
			Data struct {
				Object struct {
					ID            string `json:"id"`
					PaymentStatus string `json:"payment_status"`
				} `json:"object"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &event); err != nil {
			return "", "", "", err
		}
		return event.Type, event.Data.Object.ID, event.Data.Object.PaymentStatus, nil
	case "paypal":
		// PayPal uses a verification API; the caller should use VerifyPayPalWebhook.
		return "", "", "", fmt.Errorf("paypal verification requires the API")
	default:
		return "", "", "", fmt.Errorf("unsupported provider %q", provider)
	}
}

// VerifyPayPalWebhook calls PayPal's verification endpoint.
func VerifyPayPalWebhook(ctx context.Context, config map[string]any, headers http.Header, body []byte) (eventType, orderID, status string, err error) {
	token, err := paypalToken(ctx, config)
	if err != nil {
		return "", "", "", err
	}
	payload := map[string]any{
		"auth_algo":         headers.Get("Paypal-Auth-Algo"),
		"cert_url":          headers.Get("Paypal-Cert-Url"),
		"transmission_id":   headers.Get("Paypal-Transmission-Id"),
		"transmission_sig":  headers.Get("Paypal-Transmission-Sig"),
		"transmission_time": headers.Get("Paypal-Transmission-Time"),
		"webhook_id":        configString(config, "webhook_id"),
		"webhook_event":     json.RawMessage(body),
	}
	raw, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, paypalBase(config)+"/v1/notifications/verify-webhook-signature", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("paypal verification returned %d", resp.StatusCode)
	}
	var parsed struct {
		VerificationStatus string `json:"verification_status"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil || parsed.VerificationStatus != "SUCCESS" {
		return "", "", "", fmt.Errorf("paypal webhook verification failed")
	}
	var event struct {
		EventType string `json:"event_type"`
		Resource  struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"resource"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		return "", "", "", err
	}
	return event.EventType, event.Resource.ID, event.Resource.Status, nil
}

func decodeMap(body []byte) map[string]any {
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return out
}

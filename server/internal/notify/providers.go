package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/smtp"
	"strings"
	"time"
)

// Message is one outbound notification payload.
type Message struct {
	To        string
	Subject   string
	Body      string
	Reference string
	From      string
}

// Sender is a notification channel provider adapter.
type Sender interface {
	Channel() string
	Send(ctx context.Context, message Message) (providerMessageID string, err error)
}

type EmailSMTP struct {
	Host string
	Port string
	User string
	Pass string
	From string
}

func (e *EmailSMTP) Channel() string { return "email" }

func (e *EmailSMTP) Send(ctx context.Context, message Message) (string, error) {
	if e.Host == "" || e.From == "" {
		return "", fmt.Errorf("smtp is not configured")
	}
	port := e.Port
	if port == "" {
		port = "587"
	}
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(message.Subject)
	headerFrom := e.From
	if strings.TrimSpace(message.From) != "" {
		headerFrom = message.From
	}
	headers := []string{
		"From: " + headerFrom,
		"To: " + message.To,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Date: " + time.Now().Format(time.RFC1123Z),
		"Message-ID: <" + message.Reference + "@sewio.local>",
	}
	body := strings.Join(headers, "\r\n") + "\r\n\r\n" + message.Body
	var auth smtp.Auth
	if e.User != "" {
		auth = smtp.PlainAuth("", e.User, e.Pass, e.Host)
	}
	done := make(chan error, 1)
	go func() {
		done <- smtp.SendMail(e.Host+":"+port, auth, e.From, []string{message.To}, []byte(body))
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case err := <-done:
		if err != nil {
			return "", err
		}
		return message.Reference, nil
	}
}

// Webhook is a generic HTTP adapter used for SMS and WhatsApp providers. The
// JSON contract is {to, subject, message, reference}; configure a vendor proxy
// when a provider requires a different payload.
type Webhook struct {
	Name    string
	URL     string
	Token   string
	HTTP    *http.Client
	channel string
}

func NewWebhook(channel, url, token string) *Webhook {
	return &Webhook{Name: channel, URL: url, Token: token, channel: channel,
		HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (w *Webhook) Channel() string { return w.channel }

func (w *Webhook) Send(ctx context.Context, message Message) (string, error) {
	if w.URL == "" {
		return "", fmt.Errorf("%s provider is not configured", w.channel)
	}
	payload, _ := json.Marshal(map[string]string{
		"to": message.To, "subject": message.Subject, "message": message.Body, "reference": message.Reference,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if w.Token != "" {
		req.Header.Set("Authorization", "Bearer "+w.Token)
	}
	resp, err := w.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s provider returned status %d", w.channel, resp.StatusCode)
	}
	if id := resp.Header.Get("X-Message-ID"); id != "" {
		return id, nil
	}
	return message.Reference, nil
}

// WhatsAppCloud sends text messages through the WhatsApp Business Cloud API.
type WhatsAppCloud struct {
	PhoneNumberID string
	AccessToken   string
	APIVersion    string
	HTTP          *http.Client
}

func NewWhatsAppCloud(phoneNumberID, accessToken, apiVersion string) *WhatsAppCloud {
	if apiVersion == "" {
		apiVersion = "v19.0"
	}
	return &WhatsAppCloud{PhoneNumberID: phoneNumberID, AccessToken: accessToken,
		APIVersion: apiVersion, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (w *WhatsAppCloud) Channel() string { return "whatsapp" }

func (w *WhatsAppCloud) Send(ctx context.Context, message Message) (string, error) {
	if w.PhoneNumberID == "" || w.AccessToken == "" {
		return "", fmt.Errorf("whatsapp is not configured")
	}
	payload, _ := json.Marshal(map[string]any{
		"messaging_product": "whatsapp",
		"to":                message.To,
		"type":              "text",
		"text":              map[string]string{"body": message.Subject + "\n\n" + message.Body},
	})
	endpoint := fmt.Sprintf("https://graph.facebook.com/%s/%s/messages", w.APIVersion, w.PhoneNumberID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+w.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("whatsapp provider returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &parsed) == nil && len(parsed.Messages) > 0 {
		return parsed.Messages[0].ID, nil
	}
	return message.Reference, nil
}

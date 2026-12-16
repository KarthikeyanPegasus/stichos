package notify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

// Message is one outbound notification payload.
type Message struct {
	To             string
	Subject        string
	Body           string
	HTMLBody       string
	Reference      string
	From           string
	ReplyTo        string
	UnsubscribeURL string
}

// Sender is a notification channel provider adapter.
type Sender interface {
	Channel() string
	Send(ctx context.Context, message Message) (providerMessageID string, err error)
}

type EmailSMTP struct {
	Host     string
	Port     string
	User     string
	Pass     string
	From     string
	FromName string
}

func (e *EmailSMTP) Channel() string { return "email" }

func sanitizeHeader(value string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(value)
}

func (e *EmailSMTP) Send(ctx context.Context, message Message) (string, error) {
	if e.Host == "" || e.From == "" {
		return "", fmt.Errorf("smtp is not configured")
	}
	port := e.Port
	if port == "" {
		port = "587"
	}
	subject := sanitizeHeader(message.Subject)
	headerFrom := e.From
	if name := strings.TrimSpace(e.FromName); name != "" {
		headerFrom = mime.QEncoding.Encode("utf-8", sanitizeHeader(name)) + " <" + e.From + ">"
	}
	if strings.TrimSpace(message.From) != "" {
		headerFrom = sanitizeHeader(message.From)
	}
	headers := []string{
		"From: " + headerFrom,
		"To: " + sanitizeHeader(message.To),
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Date: " + time.Now().Format(time.RFC1123Z),
		"Message-ID: <" + sanitizeHeader(message.Reference) + "@sewio.local>",
	}
	if message.ReplyTo != "" {
		headers = append(headers, "Reply-To: "+sanitizeHeader(message.ReplyTo))
	}
	if message.UnsubscribeURL != "" {
		headers = append(headers, "List-Unsubscribe: <"+sanitizeHeader(message.UnsubscribeURL)+">")
	}
	var body string
	if strings.TrimSpace(message.HTMLBody) == "" {
		headers = append(headers, "Content-Type: text/plain; charset=UTF-8")
		body = strings.Join(headers, "\r\n") + "\r\n\r\n" + message.Body
	} else {
		boundary := fmt.Sprintf("sewio-%d", time.Now().UnixNano())
		headers = append(headers, "Content-Type: multipart/alternative; boundary=\""+boundary+"\"")
		encode := func(value string) string {
			encoded := base64.StdEncoding.EncodeToString([]byte(value))
			var lines []string
			for len(encoded) > 76 {
				lines = append(lines, encoded[:76])
				encoded = encoded[76:]
			}
			lines = append(lines, encoded)
			return strings.Join(lines, "\r\n")
		}
		text := message.Body
		if strings.TrimSpace(text) == "" {
			text = message.Subject
		}
		body = strings.Join(headers, "\r\n") + "\r\n\r\n" +
			"--" + boundary + "\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + encode(text) + "\r\n" +
			"--" + boundary + "\r\nContent-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + encode(message.HTMLBody) + "\r\n" +
			"--" + boundary + "--\r\n"
	}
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

// IsPermanent reports whether a provider error is unlikely to succeed on
// retry (for example an SMTP 5xx rejection or an invalid destination).
func IsPermanent(err error) bool {
	if err == nil {
		return false
	}
	var protoErr *textproto.Error
	if ok := asTextprotoError(err, &protoErr); ok {
		return protoErr.Code >= 500 && protoErr.Code != 530
	}
	var perm *PermanentError
	return asPermanent(err, &perm)
}

// PermanentError marks a delivery failure that must not be retried.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

func asPermanent(err error, target **PermanentError) bool {
	for err != nil {
		if value, ok := err.(*PermanentError); ok {
			*target = value
			return true
		}
		type unwrapper interface{ Unwrap() error }
		next, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = next.Unwrap()
	}
	return false
}

func asTextprotoError(err error, target **textproto.Error) bool {
	for err != nil {
		if value, ok := err.(*textproto.Error); ok {
			*target = value
			return true
		}
		type unwrapper interface{ Unwrap() error }
		next, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = next.Unwrap()
	}
	return false
}

// EmailMailjet sends transactional email through the Mailjet Email API v3.1.
type EmailMailjet struct {
	APIKey    string
	APISecret string
	FromEmail string
	FromName  string
	Sandbox   bool
	Endpoint  string
	HTTP      *http.Client
}

func NewMailjet(apiKey, apiSecret, fromEmail, fromName string, sandbox bool) *EmailMailjet {
	return &EmailMailjet{
		APIKey:    apiKey,
		APISecret: apiSecret,
		FromEmail: fromEmail,
		FromName:  fromName,
		Sandbox:   sandbox,
		Endpoint:  "https://api.mailjet.com/v3.1/send",
		HTTP:      &http.Client{Timeout: 15 * time.Second},
	}
}

func (e *EmailMailjet) Channel() string { return "email" }

func (e *EmailMailjet) Send(ctx context.Context, message Message) (string, error) {
	if e.APIKey == "" || e.APISecret == "" || e.FromEmail == "" {
		return "", fmt.Errorf("mailjet is not configured")
	}
	from := map[string]string{"Email": e.FromEmail}
	if e.FromName != "" {
		from["Name"] = e.FromName
	}
	entry := map[string]any{
		"From":     from,
		"To":       []map[string]string{{"Email": message.To}},
		"Subject":  message.Subject,
		"TextPart": message.Body,
	}
	if message.HTMLBody != "" {
		entry["HTMLPart"] = message.HTMLBody
	}
	if message.ReplyTo != "" {
		entry["ReplyTo"] = map[string]string{"Email": message.ReplyTo}
	}
	if message.Reference != "" {
		entry["CustomID"] = message.Reference
	}
	payload := map[string]any{"Messages": []any{entry}}
	if e.Sandbox {
		payload["SandboxMode"] = true
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	endpoint := e.Endpoint
	if endpoint == "" {
		endpoint = "https://api.mailjet.com/v3.1/send"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(e.APIKey, e.APISecret)
	client := e.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("mailjet returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed struct {
		Messages []struct {
			Status string `json:"Status"`
			To     []struct {
				MessageUUID string `json:"MessageUUID"`
				MessageID   int64  `json:"MessageID"`
			} `json:"To"`
		} `json:"Messages"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("decode mailjet response: %w", err)
	}
	if len(parsed.Messages) == 0 {
		return "", fmt.Errorf("mailjet response contained no messages")
	}
	first := parsed.Messages[0]
	if first.Status != "" && !strings.EqualFold(first.Status, "success") {
		return "", fmt.Errorf("mailjet message status %q", first.Status)
	}
	if len(first.To) > 0 {
		if first.To[0].MessageUUID != "" {
			return first.To[0].MessageUUID, nil
		}
		if first.To[0].MessageID != 0 {
			return fmt.Sprintf("%d", first.To[0].MessageID), nil
		}
	}
	return message.Reference, nil
}

// Webhook is a generic HTTP adapter used for SMS and WhatsApp providers.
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
		"to": message.To, "subject": message.Subject, "message": message.Body,
		"html": message.HTMLBody, "reference": message.Reference,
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
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 429 {
			return "", &PermanentError{Err: fmt.Errorf("%s provider returned status %d", w.channel, resp.StatusCode)}
		}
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
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 429 {
			return "", &PermanentError{Err: fmt.Errorf("whatsapp provider returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))}
		}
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

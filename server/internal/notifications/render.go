package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Branding is the protected global email chrome. Organizations may override
// their display name and logo but cannot alter footer/legal content.
type Branding struct {
	BrandName        string `json:"brand_name"`
	AccentColor      string `json:"accent_color"`
	LogoURL          string `json:"logo_url"`
	FooterText       string `json:"footer_text"`
	SupportEmail     string `json:"support_email"`
	OrganizationName string `json:"organization_name,omitempty"`
	OrganizationLogo string `json:"organization_logo,omitempty"`
}

type Template struct {
	Key            string
	Name           string
	Category       string
	Subject        string
	HTMLBody       string
	TextBody       string
	IsActive       bool
	IsProtected    bool
	Customizable   bool
	CurrentVersion int
}

type OrderItem struct {
	Description string
	Quantity    string
	Unit        string
	UnitRate    string
	LineTotal   string
}

var variablePattern = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

var (
	scriptBlockPattern  = regexp.MustCompile(`(?is)<(script|style|iframe|object|embed|form)\b[^>]*>.*?</(script|style|iframe|object|embed|form)>`)
	dangerousTagPattern = regexp.MustCompile(`(?is)</?(script|style|iframe|object|embed|form|input|button|textarea|select|link|meta)\b[^>]*>`)
	eventAttrPattern    = regexp.MustCompile(`(?is)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	javascriptPattern   = regexp.MustCompile(`(?is)javascript\s*:`)
)

// sanitizeTemplateHTML removes executable markup from editable template
// fragments. Variable values are escaped separately during rendering.
func sanitizeTemplateHTML(content string) string {
	content = scriptBlockPattern.ReplaceAllString(content, "")
	content = dangerousTagPattern.ReplaceAllString(content, "")
	content = eventAttrPattern.ReplaceAllString(content, "")
	content = javascriptPattern.ReplaceAllString(content, "#")
	return content
}

// AllowedVariables is the complete variable contract for notification
// templates. Unknown variables are rejected on save and on render.
var AllowedVariables = map[string]bool{
	"organization_name": true, "organization_logo": true, "brand_name": true,
	"customer_name": true, "customer_email": true, "customer_phone": true,
	"order_id": true, "order_number": true, "order_date": true, "order_status": true,
	"order_items": true, "order_items_text": true, "order_total": true,
	"delivery_date": true, "due_date": true, "days_overdue": true,
	"invoice_number": true, "invoice_status": true, "invoice_date": true,
	"payment_status": true, "payment_amount": true, "payment_date": true,
	"payment_method": true, "payment_reference": true,
	"work_order_number": true, "work_order_status": true, "quantity": true,
	"material_name": true, "machine_name": true, "amount": true, "priority": true,
	"event_name": true, "event_description": true, "notification_title": true,
	"notification_body": true, "recipient_name": true, "recipient_email": true,
	"action_url": true, "action_button": true, "application_url": true,
	"timestamp": true, "status_badge": true, "support_email": true,
}

var actionURLVariable = regexp.MustCompile(`\{\{\s*action_url\s*\}\}`)

func TemplateVariables(content string) []string {
	seen := map[string]bool{}
	var out []string
	for _, match := range variablePattern.FindAllStringSubmatch(content, -1) {
		if !seen[match[1]] {
			seen[match[1]] = true
			out = append(out, match[1])
		}
	}
	sort.Strings(out)
	return out
}

func ValidateTemplate(subject, htmlBody, textBody string) error {
	if strings.TrimSpace(subject) == "" {
		return fmt.Errorf("template subject is required")
	}
	if strings.TrimSpace(htmlBody) == "" {
		return fmt.Errorf("template HTML body is required")
	}
	for _, content := range []string{subject, htmlBody, textBody} {
		for _, name := range TemplateVariables(content) {
			if !AllowedVariables[name] {
				return fmt.Errorf("unknown template variable {{%s}}", name)
			}
		}
	}
	return nil
}

func defaultBranding() Branding {
	return Branding{
		BrandName:    "Sewio",
		AccentColor:  "#0f766e",
		FooterText:   "This is an automated operational notification from Sewio.",
		SupportEmail: "",
	}
}

func LoadGlobalBranding(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) Branding {
	branding := defaultBranding()
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT value FROM notification_global_settings WHERE key='branding'`).Scan(&raw); err == nil {
		var parsed Branding
		if json.Unmarshal(raw, &parsed) == nil {
			if parsed.BrandName != "" {
				branding.BrandName = parsed.BrandName
			}
			if parsed.AccentColor != "" && validHexColor(parsed.AccentColor) {
				branding.AccentColor = parsed.AccentColor
			}
			if parsed.LogoURL != "" {
				branding.LogoURL = parsed.LogoURL
			}
			if parsed.FooterText != "" {
				branding.FooterText = parsed.FooterText
			}
			branding.SupportEmail = parsed.SupportEmail
		}
	}
	return branding
}

func validHexColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(value[1:], 16, 32)
	return err == nil
}

func safeURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "#") {
		return value
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "mailto":
		return parsed.String()
	default:
		return ""
	}
}

// RenderOrderItemsTable renders structured order lines. All values are escaped.
func RenderOrderItemsTable(items []OrderItem) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="border:1px solid #e2e8f0;border-radius:8px;border-collapse:separate;margin:0 0 16px;">`)
	b.WriteString(`<tr><td style="padding:12px 16px;background:#f8fafc;border-bottom:1px solid #e2e8f0;font-size:13px;color:#0f172a;font-weight:700;" colspan="4">Order items</td></tr>`)
	b.WriteString(`<tr>`)
	for _, heading := range []string{"Product", "Qty", "Rate", "Total"} {
		b.WriteString(`<td style="padding:8px 12px;color:#64748b;font-size:12px;text-transform:uppercase;letter-spacing:0.04em;border-bottom:1px solid #e2e8f0;">` + heading + `</td>`)
	}
	b.WriteString(`</tr>`)
	for _, item := range items {
		qty := strings.TrimSpace(item.Quantity + " " + item.Unit)
		b.WriteString(`<tr>`)
		for _, value := range []string{item.Description, qty, item.UnitRate, item.LineTotal} {
			b.WriteString(`<td style="padding:10px 12px;color:#334155;font-size:13px;border-bottom:1px solid #f1f5f9;vertical-align:top;">` + html.EscapeString(value) + `</td>`)
		}
		b.WriteString(`</tr>`)
	}
	b.WriteString(`</table>`)
	return b.String()
}

func RenderOrderItemsText(items []OrderItem) string {
	if len(items) == 0 {
		return ""
	}
	var lines []string
	for _, item := range items {
		lines = append(lines, fmt.Sprintf("- %s | %s %s | rate %s | total %s",
			item.Description, item.Quantity, item.Unit, item.UnitRate, item.LineTotal))
	}
	return strings.Join(lines, "\n")
}

func actionButtonHTML(accent, url string) string {
	if url == "" {
		return ""
	}
	if !validHexColor(accent) {
		accent = "#0f766e"
	}
	return `<table role="presentation" cellpadding="0" cellspacing="0" style="margin:18px 0 4px;"><tr><td style="border-radius:8px;background:` + accent + `;">` +
		`<a href="` + html.EscapeString(url) + `" target="_blank" rel="noopener" style="display:inline-block;padding:11px 20px;color:#ffffff;text-decoration:none;font-size:14px;font-weight:600;">View in ` + html.EscapeString("Sewio") + `</a></td></tr></table>`
}

func renderVariableContent(content string, data map[string]any, branding Branding, escapeHTML bool, actionURLCtx string) (string, error) {
	var firstErr error
	out := variablePattern.ReplaceAllStringFunc(content, func(token string) string {
		if firstErr != nil {
			return ""
		}
		name := variablePattern.FindStringSubmatch(token)[1]
		if !AllowedVariables[name] {
			firstErr = fmt.Errorf("unknown template variable {{%s}}", name)
			return ""
		}
		switch name {
		case "organization_name":
			value := branding.OrganizationName
			if value == "" {
				value = branding.BrandName
			}
			if escapeHTML {
				return html.EscapeString(value)
			}
			return value
		case "organization_logo":
			value := safeURL(branding.OrganizationLogo)
			if value == "" {
				value = safeURL(branding.LogoURL)
			}
			if escapeHTML {
				return html.EscapeString(value)
			}
			return value
		case "brand_name":
			if escapeHTML {
				return html.EscapeString(branding.BrandName)
			}
			return branding.BrandName
		case "support_email":
			value := branding.SupportEmail
			if escapeHTML {
				return html.EscapeString(value)
			}
			return value
		case "order_items":
			items, _ := data["order_items"].([]OrderItem)
			if escapeHTML {
				return RenderOrderItemsTable(items)
			}
			return RenderOrderItemsText(items)
		case "order_items_text":
			items, _ := data["order_items"].([]OrderItem)
			return RenderOrderItemsText(items)
		case "action_button":
			if !escapeHTML {
				return ""
			}
			return actionButtonHTML(branding.AccentColor, actionURLCtx)
		case "action_url":
			value := safeURL(fmt.Sprint(data["action_url"]))
			if actionURLCtx == "" {
				// Use the caller-provided URL for matching and for button.
			}
			if escapeHTML {
				return html.EscapeString(value)
			}
			return value
		}
		value := ""
		if raw, ok := data[name]; ok && raw != nil {
			value = fmt.Sprint(raw)
		}
		if escapeHTML {
			if strings.HasSuffix(name, "_url") {
				value = safeURL(value)
			}
			return html.EscapeString(value)
		}
		return value
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

// RenderNotification renders subject, protected responsive HTML and text.
func RenderNotification(tpl Template, data map[string]any, branding Branding, now time.Time) (subject, htmlBody, textBody string, err error) {
	if err := ValidateTemplate(tpl.Subject, tpl.HTMLBody, tpl.TextBody); err != nil {
		return "", "", "", err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if _, ok := data["timestamp"]; !ok {
		data["timestamp"] = now.Format("02 Jan 2006 15:04 MST")
	}
	actionURL := safeURL(fmt.Sprint(data["action_url"]))
	if actionURL == "" {
		actionURL = safeURL(fmt.Sprint(data["application_url"]))
	}
	subject, err = renderVariableContent(tpl.Subject, data, branding, false, actionURL)
	if err != nil {
		return "", "", "", err
	}
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(subject))
	content, err := renderVariableContent(sanitizeTemplateHTML(tpl.HTMLBody), data, branding, true, actionURL)
	if err != nil {
		return "", "", "", err
	}
	textBody, err = renderVariableContent(tpl.TextBody, data, branding, false, actionURL)
	if err != nil {
		return "", "", "", err
	}
	if strings.TrimSpace(textBody) == "" {
		textBody = subject + "\n\n" + branding.FooterText
	}
	accent := branding.AccentColor
	if !validHexColor(accent) {
		accent = "#0f766e"
	}
	orgName := branding.OrganizationName
	if orgName == "" {
		orgName = branding.BrandName
	}
	title := fmt.Sprint(data["notification_title"])
	if title == "" {
		title = subject
	}
	logo := safeURL(branding.OrganizationLogo)
	if logo == "" {
		logo = safeURL(branding.LogoURL)
	}
	var header strings.Builder
	header.WriteString(`<table role="presentation" cellpadding="0" cellspacing="0" width="100%"><tr>`)
	if logo != "" {
		header.WriteString(`<td style="width:44px;vertical-align:middle;padding-right:10px;"><img src="` + html.EscapeString(logo) + `" alt="" width="40" height="40" style="display:block;border-radius:8px;object-fit:contain;" /></td>`)
	}
	header.WriteString(`<td style="vertical-align:middle;"><div style="font-size:13px;letter-spacing:0.06em;text-transform:uppercase;color:#64748b;font-weight:600;">` + html.EscapeString(orgName) + `</div>`)
	header.WriteString(`<div style="font-size:20px;line-height:1.3;color:#0f172a;font-weight:700;margin-top:2px;">` + html.EscapeString(title) + `</div></td></tr></table>`)
	support := ""
	if branding.SupportEmail != "" {
		support = `<div style="margin-top:6px;">Questions? Contact <a href="mailto:` + html.EscapeString(branding.SupportEmail) + `" style="color:` + accent + `;text-decoration:underline;">` + html.EscapeString(branding.SupportEmail) + `</a>.</div>`
	}
	htmlBody = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<meta name="x-apple-disable-message-reformatting" />
<title>` + html.EscapeString(subject) + `</title>
<style>
  @media (max-width: 620px) {
    .email-shell { width: 100% !important; }
    .email-body { padding: 18px !important; }
  }
</style>
</head>
<body style="margin:0;padding:0;background-color:#f1f5f9;-webkit-text-size-adjust:100%;">
<table role="presentation" cellpadding="0" cellspacing="0" width="100%" style="background-color:#f1f5f9;">
<tr><td align="center" style="padding:24px 12px;">
<table role="presentation" class="email-shell" cellpadding="0" cellspacing="0" width="600" style="width:600px;max-width:600px;background-color:#ffffff;border-radius:12px;overflow:hidden;border:1px solid #e2e8f0;font-family:Arial,Helvetica,sans-serif;">
<tr><td style="height:4px;background-color:` + accent + `;font-size:0;line-height:0;">&nbsp;</td></tr>
<tr><td style="padding:20px 24px;border-bottom:1px solid #e2e8f0;background-color:#ffffff;">` + header.String() + `</td></tr>
<tr><td class="email-body" style="padding:24px;">` + content + `</td></tr>
<tr><td style="padding:18px 24px;border-top:1px solid #e2e8f0;background-color:#f8fafc;color:#64748b;font-size:12px;line-height:1.6;font-family:Arial,Helvetica,sans-serif;">` + html.EscapeString(branding.FooterText) + support + `<div style="margin-top:6px;">Generated ` + html.EscapeString(now.Format("02 Jan 2006 15:04 MST")) + `</div></td></tr>
</table>
</td></tr>
</table>
</body>
</html>`
	return subject, htmlBody, textBody, nil
}

// SampleTemplateData returns representative data for previews and tests.
func SampleTemplateData() map[string]any {
	return map[string]any{
		"notification_title": "Order confirmation",
		"notification_body":  "A new sales order has been created. Review the details below.",
		"event_name":         "Order created",
		"event_description":  "A new sales order has been created.",
		"organization_name":  "Sample Workspace",
		"customer_name":      "ABC Garments",
		"customer_email":     "buyer@example.com",
		"customer_phone":     "+91 90000 00000",
		"order_id":           "ORD-1024",
		"order_number":       "ORD-1024",
		"order_date":         "16 Dec 2026",
		"order_status":       "Pending",
		"delivery_date":      "25 Dec 2026",
		"due_date":           "25 Dec 2026",
		"invoice_number":     "INV-1024",
		"invoice_status":     "Issued",
		"payment_status":     "Received",
		"payment_amount":     "INR 45,000.00",
		"payment_date":       "16 Dec 2026",
		"order_total":        "INR 45,000.00",
		"work_order_number":  "WO-1024",
		"quantity":           "250 pcs",
		"material_name":      "Cotton fabric",
		"machine_name":       "Stitching line 1",
		"priority":           "high",
		"action_url":         "https://app.sewio.example/orders/00000000-0000-0000-0000-000000000000",
		"application_url":    "https://app.sewio.example",
		"order_items": []OrderItem{
			{Description: "Cotton T-Shirts", Quantity: "250", Unit: "pcs", UnitRate: "INR 180.00", LineTotal: "INR 45,000.00"},
		},
	}
}

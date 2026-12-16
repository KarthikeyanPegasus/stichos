package notifications

import (
	"strings"
	"testing"
	"time"
)

func TestRenderNotificationOrderItemsAndEscaping(t *testing.T) {
	tpl := Template{
		Key: "order_update", Name: "Order update",
		Subject:  "{{notification_title}} - Order {{order_number}}",
		HTMLBody: `<p>{{notification_body}}</p><p>{{customer_name}}</p>{{order_items}}{{action_button}}`,
		TextBody: "{{notification_title}}\n{{customer_name}}\n{{order_items_text}}",
	}
	data := SampleTemplateData()
	data["notification_title"] = "Order created"
	data["customer_name"] = `<script>alert("x")</script>`
	data["notification_body"] = "Order <b>ORD-1024</b> created"
	data["order_items"] = []OrderItem{
		{Description: `<img src=x onerror=alert(1)>`, Quantity: "250", Unit: "pcs", UnitRate: "INR 180.00", LineTotal: "INR 45,000.00"},
		{Description: "Cotton T-Shirts", Quantity: "10", Unit: "pcs", UnitRate: "INR 100.00", LineTotal: "INR 1,000.00"},
	}
	branding := Branding{BrandName: "Sewio", AccentColor: "#0f766e", FooterText: "Automated message", OrganizationName: "Workspace A"}
	subject, htmlBody, textBody, err := RenderNotification(tpl, data, branding, time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if subject != "Order created - Order ORD-1024" {
		t.Fatalf("subject = %q", subject)
	}
	if strings.Contains(htmlBody, "<script>") || strings.Contains(htmlBody, "<img src=x") {
		t.Fatalf("unescaped HTML reached rendered email: %s", htmlBody)
	}
	if !strings.Contains(htmlBody, "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;") {
		t.Fatalf("customer value was not HTML escaped: %s", htmlBody)
	}
	if !strings.Contains(htmlBody, "Order items") || !strings.Contains(htmlBody, "Cotton T-Shirts") || !strings.Contains(htmlBody, "INR 45,000.00") {
		t.Fatalf("structured order items missing: %s", htmlBody)
	}
	if !strings.Contains(htmlBody, "Workspace A") || !strings.Contains(htmlBody, "Automated message") {
		t.Fatalf("organization branding and protected footer missing")
	}
	if !strings.Contains(htmlBody, "View in Sewio") && !strings.Contains(htmlBody, "https://app.sewio.example/orders/") {
		t.Fatalf("call to action missing: %s", htmlBody)
	}
	if !strings.Contains(textBody, "- ") || !strings.Contains(textBody, "Cotton T-Shirts") {
		t.Fatalf("text body missing order items: %s", textBody)
	}
}

func TestTemplateValidationRejectsUnknownVariablesAndSanitizesHTML(t *testing.T) {
	if err := ValidateTemplate("Subject {{unknown_variable}}", "<p>x</p>", ""); err == nil {
		t.Fatal("unknown variable was accepted")
	}
	if err := ValidateTemplate("", "<p>x</p>", ""); err == nil {
		t.Fatal("empty subject was accepted")
	}
	tpl := Template{
		Key: "custom", Name: "Custom", Subject: "{{notification_title}}",
		HTMLBody: `<script>alert(1)</script><p onclick="steal()">Hello {{customer_name}}</p><a href="javascript:alert(2)">Open</a><iframe src="https://evil"></iframe>`,
		TextBody: "Hello {{customer_name}}",
	}
	data := SampleTemplateData()
	data["customer_name"] = `<svg onload=alert(3)>`
	_, htmlBody, _, err := RenderNotification(tpl, data, Branding{BrandName: "Sewio", FooterText: "Legal footer"}, time.Now())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, bad := range []string{"<script>alert(1)", "onclick=", "javascript:alert", "<iframe"} {
		if strings.Contains(strings.ToLower(htmlBody), strings.ToLower(bad)) {
			t.Fatalf("dangerous content %q survived sanitization: %s", bad, htmlBody)
		}
	}
	if !strings.Contains(htmlBody, "&lt;svg onload=alert(3)&gt;") {
		t.Fatalf("untrusted variable was not escaped: %s", htmlBody)
	}
	if !strings.Contains(htmlBody, "Legal footer") {
		t.Fatalf("protected footer missing")
	}
}

func TestRenderNotificationRejectsInvalidURLAndEscapesSubject(t *testing.T) {
	tpl := Template{Key: "x", Name: "x", Subject: "Order {{order_number}}", HTMLBody: "{{action_url}}", TextBody: "{{order_number}}"}
	data := map[string]any{"order_number": "ORD-1\r\nBcc: attacker@example.com", "action_url": "javascript:alert(1)"}
	subject, htmlBody, _, err := RenderNotification(tpl, data, Branding{BrandName: "Sewio", FooterText: "Footer"}, time.Now())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.ContainsAny(subject, "\r\n") {
		t.Fatalf("subject contains header injection: %q", subject)
	}
	if strings.Contains(strings.ToLower(htmlBody), "javascript:") {
		t.Fatalf("unsafe action URL survived: %s", htmlBody)
	}
}

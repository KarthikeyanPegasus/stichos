package crm

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestValidateDestinationURL(t *testing.T) {
	valid := []string{"https://sewio.test/signup?plan=growth", "http://localhost:5173/pricing"}
	for _, raw := range valid {
		if got, err := ValidateDestinationURL(raw); err != nil || got == "" {
			t.Errorf("ValidateDestinationURL(%q) failed: %v", raw, err)
		}
	}
	invalid := []string{
		"", "javascript:alert(1)", "data:text/html,hi", "ftp://example.test/file",
		"https://user:pass@example.test/path", "//example.test/path", "not a url",
	}
	for _, raw := range invalid {
		if _, err := ValidateDestinationURL(raw); err == nil {
			t.Errorf("ValidateDestinationURL(%q) should fail", raw)
		}
	}
}

func TestAutomatedUserAgentDetection(t *testing.T) {
	if !IsAutomatedUserAgent("") {
		t.Fatal("empty UA should be treated as suspected automated")
	}
	if !IsAutomatedUserAgent("Mozilla/5.0 (compatible; GoogleImageProxy)") {
		t.Fatal("GoogleImageProxy should be flagged")
	}
	if !IsAutomatedUserAgent("Mozilla/5.0 (compatible; ExampleBot/1.0; +http://bot.test)") {
		t.Fatal("bot UA should be flagged")
	}
	if IsAutomatedUserAgent("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120 Safari/537.36") {
		t.Fatal("normal browser UA should not be flagged")
	}
}

func TestBuildHTMLBodyEscapesAndLinks(t *testing.T) {
	html := BuildHTMLBody("Hello <script>alert(1)</script>\nVisit https://sewio.test/pricing?x=1&y=2 now.")
	if strings.Contains(html, "<script>") {
		t.Fatalf("script tag was not escaped: %s", html)
	}
	if !strings.Contains(html, `href="https://sewio.test/pricing?x=1&amp;y=2"`) {
		t.Fatalf("link was not linkified/escaped: %s", html)
	}
	if !strings.Contains(html, "<br>") {
		t.Fatalf("newline not converted: %s", html)
	}
}

func TestCouponDiscountCalculations(t *testing.T) {
	price := decimal.RequireFromString("1499")
	v, reason := CalculateCouponDiscount("percentage", decimal.RequireFromString("20"), nil, nil, price)
	if reason != "" || !v.Discount.Equal(decimal.RequireFromString("299.8")) || !v.FinalPrice.Equal(decimal.RequireFromString("1199.2")) {
		t.Fatalf("percentage pricing wrong: %+v reason=%s", v, reason)
	}
	maxDiscount := decimal.RequireFromString("100")
	v, reason = CalculateCouponDiscount("percentage", decimal.RequireFromString("20"), nil, &maxDiscount, price)
	if reason != "" || !v.Discount.Equal(decimal.RequireFromString("100")) || !v.FinalPrice.Equal(decimal.RequireFromString("1399")) {
		t.Fatalf("max discount cap wrong: %+v reason=%s", v, reason)
	}
	minPurchase := decimal.RequireFromString("2000")
	if _, reason = CalculateCouponDiscount("fixed", decimal.RequireFromString("200"), &minPurchase, nil, price); reason != "MIN_PURCHASE_NOT_MET" {
		t.Fatalf("min purchase reason = %q", reason)
	}
	v, reason = CalculateCouponDiscount("fixed", decimal.RequireFromString("500"), nil, nil, price)
	if reason != "" || !v.Discount.Equal(decimal.RequireFromString("500")) || !v.FinalPrice.Equal(decimal.RequireFromString("999")) {
		t.Fatalf("fixed pricing wrong: %+v reason=%s", v, reason)
	}
	v, reason = CalculateCouponDiscount("fixed_intro_price", decimal.RequireFromString("999"), nil, nil, price)
	if reason != "" || !v.FinalPrice.Equal(decimal.RequireFromString("999")) || !v.Discount.Equal(decimal.RequireFromString("500")) {
		t.Fatalf("intro price wrong: %+v reason=%s", v, reason)
	}
	if _, reason = CalculateCouponDiscount("fixed_intro_price", decimal.RequireFromString("2000"), nil, nil, price); reason != "INTRO_PRICE_ABOVE_PLAN" {
		t.Fatalf("intro above plan reason = %q", reason)
	}
	v, reason = CalculateCouponDiscount("free_trial_extension", decimal.RequireFromString("30"), nil, nil, price)
	if reason != "" || v.TrialExtensionDays != 30 || !v.Discount.IsZero() || !v.FinalPrice.Equal(price) {
		t.Fatalf("trial extension wrong: %+v reason=%s", v, reason)
	}
	if _, reason = CalculateCouponDiscount("free_trial_extension", decimal.RequireFromString("1.5"), nil, nil, price); reason != "INVALID_TRIAL_EXTENSION" {
		t.Fatalf("fractional trial extension reason = %q", reason)
	}
	if _, reason = CalculateCouponDiscount("percentage", decimal.RequireFromString("101"), nil, nil, price); reason != "INVALID_DISCOUNT" {
		t.Fatalf("over 100%% reason = %q", reason)
	}
}

func TestCouponCodeGenerationAndURLHelpers(t *testing.T) {
	code1 := GenerateCouponCode("sewio", 5)
	code2 := GenerateCouponCode("SEWIO", 5)
	if !strings.HasPrefix(code1, "SEWIO-") || len(code1) != len("SEWIO-")+5 {
		t.Fatalf("unexpected code format: %q", code1)
	}
	if code1 == code2 {
		t.Fatalf("codes should be random: %q == %q", code1, code2)
	}
	withParam, err := AppendQueryParam("https://sewio.test/signup?plan=growth#form", "satt", "opaque")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(withParam, "plan=growth") || !strings.Contains(withParam, "satt=opaque") || !strings.HasSuffix(withParam, "#form") {
		t.Fatalf("query param append wrong: %s", withParam)
	}
	if got := ExtractCouponFromURL("https://sewio.test/signup?coupon=sewio20"); got != "SEWIO20" {
		t.Fatalf("coupon extracted = %q", got)
	}
	if got := ClassifyLink("https://sewio.test/pricing"); got != "pricing" {
		t.Fatalf("classify pricing = %q", got)
	}
	if got := ClassifyLink("https://sewio.test/signup?coupon=X"); got != "signup" {
		t.Fatalf("classify signup = %q", got)
	}
}

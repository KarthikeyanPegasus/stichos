package crm

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizePhoneAndEmail(t *testing.T) {
	cases := map[string]string{
		"+91 98765 43210": "9876543210",
		"098765-43210":    "9876543210",
		"9876543210":      "9876543210",
		"":                "",
	}
	for input, want := range cases {
		if got := NormalizePhone(input); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", input, got, want)
		}
	}
	if !ValidEmail("  Sales@Example.COM ") {
		t.Fatal("expected Sales@Example.COM to be valid")
	}
	if ValidEmail("not-an-email") || ValidEmail("a@b") || ValidEmail("") {
		t.Fatal("invalid emails accepted")
	}
	if NormalizeEmail(" Sales@Example.COM ") != "sales@example.com" {
		t.Fatal("email not normalized")
	}
}

func TestCompanyAndFeatureNormalization(t *testing.T) {
	if NormalizeCompanyKey(" ABC  Garments ", "Tiruppur") != NormalizeCompanyKey("abc garments", "TIRUPPUR") {
		t.Fatal("company keys should be case/punctuation insensitive")
	}
	if NormalizeCompanyKey("ABC Garments", "Tiruppur") == NormalizeCompanyKey("ABC Garments", "Erode") {
		t.Fatal("companies in different cities should not share a key")
	}
	if NormalizeFeatureName("Production  Planning!") != NormalizeFeatureName("production planning") {
		t.Fatal("feature names should group together")
	}
}

func TestScoringOnlyAwardsVerifiedFactors(t *testing.T) {
	weights := map[string]int{
		"garment_manufacturer_exporter": 20,
		"uses_excel_or_manual":          15,
		"identified_decision_maker":     10,
		"defined_budget":                8,
		"requested_demo":                10,
	}
	enabled := map[string]bool{}
	for k := range weights {
		enabled[k] = true
	}
	// Uses Excel is recorded in discovery but NOT verified: no points for it.
	discovery := map[string]any{
		"uses_excel":       true,
		"decision_maker":   "Ravi",
		"estimated_budget": "2 lakh",
		"requested_demo":   true,
	}
	verified := map[string]any{}
	factors := ComputeFactors("Garment Manufacturer", discovery, verified)
	if !factors["garment_manufacturer_exporter"] {
		t.Fatal("garment category should count")
	}
	if factors["uses_excel_or_manual"] || factors["identified_decision_maker"] ||
		factors["defined_budget"] || factors["requested_demo"] {
		t.Fatal("unverified discovery factors must not earn points")
	}
	if got := Score(weights, enabled, factors); got != 20 {
		t.Fatalf("score = %d, want 20", got)
	}

	verified = map[string]any{
		"uses_excel": true, "decision_maker": true, "estimated_budget": true, "requested_demo": true,
	}
	factors = ComputeFactors("Garment Manufacturer", discovery, verified)
	if got := Score(weights, enabled, factors); got != 63 {
		t.Fatalf("verified score = %d, want 63", got)
	}
	// Disabled weights are ignored.
	enabled["requested_demo"] = false
	if got := Score(weights, enabled, factors); got != 53 {
		t.Fatalf("disabled factor score = %d, want 53", got)
	}
	// Score clamps to 100.
	big := map[string]int{"a": 80, "b": 80}
	if got := Score(big, map[string]bool{"a": true, "b": true}, map[string]bool{"a": true, "b": true}); got != 100 {
		t.Fatalf("clamped score = %d, want 100", got)
	}
}

func TestRenderTemplate(t *testing.T) {
	out := RenderTemplate("Hi {{ contact_name }} at {{company_name}} - {{unknown}}", map[string]string{
		"contact_name": "Ravi", "company_name": "ABC Garments",
	})
	if out != "Hi Ravi at ABC Garments - " {
		t.Fatalf("rendered = %q", out)
	}
}

func TestQuietHours(t *testing.T) {
	loc, err := ValidTimezone("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	// Overlapping midnight window 20:00-08:00.
	at := func(hour, min int) time.Time {
		return time.Date(2026, 1, 10, hour, min, 0, 0, loc)
	}
	if !WithinQuietHours(at(22, 0), loc, 20, 8) {
		t.Fatal("22:00 should be quiet")
	}
	if !WithinQuietHours(at(2, 0), loc, 20, 8) {
		t.Fatal("02:00 should be quiet")
	}
	if WithinQuietHours(at(10, 0), loc, 20, 8) {
		t.Fatal("10:00 should not be quiet")
	}
	next := NextAllowedSendTime(at(22, 0), loc, 20, 8)
	if next.Hour() != 8 || next.Day() != 11 {
		t.Fatalf("next allowed = %v, want 08:00 next day", next)
	}
	// Same-day quiet window 13:00-15:00.
	if !WithinQuietHours(at(14, 0), loc, 13, 15) {
		t.Fatal("14:00 should be quiet")
	}
	next = NextAllowedSendTime(at(14, 30), loc, 13, 15)
	if next.Hour() != 15 || next.Day() != 10 {
		t.Fatalf("next allowed = %v, want 15:00 same day", next)
	}
}

func TestUnsubscribeFooterAndStopStatuses(t *testing.T) {
	body := UnsubscribeFooter("Hello", "https://example.test/unsub/tok")
	if !strings.Contains(body, "unsubscribe") || !strings.Contains(body, "https://example.test/unsub/tok") {
		t.Fatalf("footer missing unsubscribe link: %q", body)
	}
	if !StageStopStatuses("converted") || !StageStopStatuses("not_interested") || !StageStopStatuses("lost") {
		t.Fatal("expected stop statuses")
	}
	if StageStopStatuses("contacted") {
		t.Fatal("contacted should not stop sequences")
	}
}

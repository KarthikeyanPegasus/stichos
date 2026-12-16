// Package crm contains platform-scoped Sales & CRM domain logic and background
// workers. Handlers live in internal/httpapi and call into these pure helpers
// and the worker.
package crm

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"
)

const DefaultTimezone = "Asia/Kolkata"

// LeadStatus values seeded by default; stages are configurable so handlers
// validate against the crm_pipeline_stages table, not this list.
var DefaultStopStatuses = map[string]bool{
	"converted":      true,
	"not_interested": true,
	"lost":           true,
}

var emailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

// NormalizeEmail trims and lowercases an email address.
func NormalizeEmail(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// ValidEmail reports whether value is a syntactically valid email address.
func ValidEmail(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || !emailPattern.MatchString(value) {
		return false
	}
	addr, err := mail.ParseAddress(value)
	return err == nil && addr.Address == value
}

// NormalizePhone returns digits only, stripping an Indian country code prefix
// when present, so the same number written in different formats dedupes.
func NormalizePhone(value string) string {
	var digits strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	raw := digits.String()
	if len(raw) == 12 && strings.HasPrefix(raw, "91") {
		return raw[2:]
	}
	if len(raw) == 11 && strings.HasPrefix(raw, "0") {
		return raw[1:]
	}
	if len(raw) > 10 {
		return raw[len(raw)-10:]
	}
	return raw
}

// ValidPhone reports whether a phone contains a plausible number of digits.
func ValidPhone(value string) bool {
	raw := NormalizePhone(value)
	return raw == "" || (len(raw) >= 7 && len(raw) <= 15)
}

// NormalizeCompanyKey builds the dedupe key for a company. Two companies with
// the same normalized name and city are treated as the same company.
func NormalizeCompanyKey(name, city string) string {
	return NormalizeName(name) + "|" + NormalizeName(city)
}

// NormalizeName lowercases and collapses whitespace/punctuation for matching.
func NormalizeName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastSpace := false
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastSpace = false
		default:
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// NormalizeFeatureName builds the grouping key for feature requests.
func NormalizeFeatureName(value string) string {
	return NormalizeName(value)
}

// Truncate limits a string to max runes; used for provider-safe fields.
func Truncate(value string, max int) string {
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max]
}

// Truthy interprets JSON-ish values from discovery JSONB.
func Truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s == "true" || s == "yes" || s == "y" || s == "1"
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	}
	return false
}

// StringValue returns the string form of a JSON-ish value.
func StringValue(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%v", t)
	case int:
		return fmt.Sprintf("%d", t)
	case int64:
		return fmt.Sprintf("%d", t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	return ""
}

// Verified reports whether a factor key has been explicitly confirmed in the
// discovery_verified map. Unverified assumptions never earn score points.
func Verified(verified map[string]any, key string) bool {
	if verified == nil {
		return false
	}
	return Truthy(verified[key])
}

// ComputeFactors evaluates every configurable scoring factor using only
// confirmed (verified) discovery information or concrete company data.
func ComputeFactors(businessCategory string, discovery, verified map[string]any) map[string]bool {
	factors := map[string]bool{}
	category := strings.ToLower(strings.TrimSpace(businessCategory))
	factors["garment_manufacturer_exporter"] = strings.Contains(category, "garment") ||
		strings.Contains(category, "textile") || strings.Contains(category, "apparel") ||
		strings.Contains(category, "export")

	// Process-software factors require explicit verification; appearing in an
	// imported prospect database is never treated as confirmation.
	factors["uses_excel_or_manual"] = Verified(verified, "uses_excel") && (Truthy(discovery["uses_excel"]) ||
		Truthy(discovery["uses_paper"]) || Truthy(discovery["uses_manual"])) ||
		Verified(verified, "uses_paper") && Truthy(discovery["uses_paper"]) ||
		Verified(verified, "uses_manual") && Truthy(discovery["uses_manual"])

	factors["multiple_production_processes"] = Verified(verified, "multiple_production_processes") &&
		(Truthy(discovery["multiple_production_processes"]) || numberAtLeast(discovery["production_units"], 2))
	factors["inventory_management_problem"] = Verified(verified, "inventory_problem") &&
		Truthy(discovery["inventory_problem"])
	factors["identified_decision_maker"] = Verified(verified, "decision_maker") &&
		StringValue(discovery["decision_maker"]) != ""
	factors["expressed_interest"] = Verified(verified, "interested_in_switching") &&
		Truthy(discovery["interested_in_switching"])
	factors["requested_demo"] = Verified(verified, "requested_demo") && Truthy(discovery["requested_demo"])
	factors["defined_budget"] = Verified(verified, "estimated_budget") && StringValue(discovery["estimated_budget"]) != ""
	factors["requested_commercial_offer"] = Verified(verified, "requested_offer") && Truthy(discovery["requested_offer"])
	return factors
}

func numberAtLeast(v any, min float64) bool {
	switch t := v.(type) {
	case float64:
		return t >= min
	case int:
		return float64(t) >= min
	case int64:
		return float64(t) >= min
	case string:
		var f float64
		_, err := fmt.Sscanf(strings.TrimSpace(t), "%f", &f)
		return err == nil && f >= min
	}
	return false
}

// Score computes a 0..100 lead score from enabled weights and confirmed factors.
func Score(weights map[string]int, enabled map[string]bool, factors map[string]bool) int {
	total := 0
	for key, weight := range weights {
		if enabled != nil && !enabled[key] {
			continue
		}
		if factors[key] {
			total += weight
		}
	}
	if total < 0 {
		return 0
	}
	if total > 100 {
		return 100
	}
	return total
}

var variablePattern = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// RenderTemplate substitutes {{variable}} placeholders. Unknown variables
// become empty strings so raw placeholders are never sent to prospects.
func RenderTemplate(template string, vars map[string]string) string {
	return variablePattern.ReplaceAllStringFunc(template, func(match string) string {
		parts := variablePattern.FindStringSubmatch(match)
		if len(parts) < 2 {
			return ""
		}
		return vars[parts[1]]
	})
}

// TemplateVariablesFromListing returns the documented variables with values.
func TemplateVariablesFromListing() []string {
	return []string{
		"company_name", "contact_name", "sewio_website", "offer_name",
		"offered_price", "demo_date", "trial_expiry_date", "sales_contact",
		"coupon_code", "coupon_discount", "coupon_expiry", "coupon_campaign", "coupon_redemption_url",
	}
}

// WithinQuietHours reports whether t in loc falls inside quiet hours
// [start, end) where start/end are hours 0..23. Supports overnight windows.
func WithinQuietHours(t time.Time, loc *time.Location, start, end int) bool {
	if loc == nil {
		loc = time.UTC
	}
	hour := t.In(loc).Hour()
	if start == end {
		return false
	}
	if start < end {
		return hour >= start && hour < end
	}
	return hour >= start || hour < end
}

// NextAllowedSendTime returns the earliest time at or after t that is outside
// quiet hours in loc.
func NextAllowedSendTime(t time.Time, loc *time.Location, start, end int) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	local := t.In(loc)
	if !WithinQuietHours(local, loc, start, end) {
		return local
	}
	if start > end {
		// Quiet window crosses midnight. Before midnight the next allowed hour
		// is `end` tomorrow; after midnight it is `end` today.
		dayOffset := 0
		if local.Hour() >= start {
			dayOffset = 1
		}
		next := local.AddDate(0, 0, dayOffset)
		return time.Date(next.Year(), next.Month(), next.Day(), end, 0, 0, 0, loc)
	}
	// Quiet window is within the day; since we are inside it, the next allowed
	// hour is `end` later today.
	return time.Date(local.Year(), local.Month(), local.Day(), end, 0, 0, 0, loc)
}

// RandomToken returns a URL-safe random token.
func RandomToken(n int) string {
	if n <= 0 {
		n = 24
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// UnsubscribeFooter appends a clear opt-out instruction to marketing emails.
func UnsubscribeFooter(body, unsubscribeURL string) string {
	return strings.TrimRight(body, "\r\n") + "\n\n---\nYou are receiving this because your business was identified as a potential Sewio customer. " +
		"To stop receiving these emails, unsubscribe here: " + unsubscribeURL + "\n"
}

// NormalizePriority validates and defaults priority values.
func NormalizePriority(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "low", "medium", "high", "urgent":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "medium"
	}
}

// CleanStringPtr trims a string and returns nil for blank values so unknown
// data stays NULL rather than fabricated.
func CleanStringPtr(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

// ValidTimezone loads an IANA timezone, falling back to Asia/Kolkata.
func ValidTimezone(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = DefaultTimezone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q", name)
	}
	return loc, nil
}

// StageStopStatuses reports whether a status should stop automated sequences.
func StageStopStatuses(code string) bool {
	return DefaultStopStatuses[strings.ToLower(strings.TrimSpace(code))]
}

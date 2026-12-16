package crm

import (
	"crypto/rand"
	"encoding/base64"
	"html"
	"math/big"
	"net/url"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"
)

// TransparentGIF is a 1x1 transparent GIF returned by the open tracking pixel.
var TransparentGIF, _ = base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7")

var trackedURLPattern = regexp.MustCompile(`https?://[^\s<>"']+`)

const couponAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// IsAutomatedUserAgent flags known privacy proxies and automated scanners. This
// is a heuristic and is stored as "suspected", never as a certainty.
func IsAutomatedUserAgent(ua string) bool {
	lower := strings.ToLower(strings.TrimSpace(ua))
	if lower == "" {
		return true
	}
	known := []string{
		"bot", "crawler", "spider", "scanner", "preview", "curl/", "wget/", "python-requests",
		"go-http-client", "headlesschrome", "phantomjs", "googleimageproxy", "yahoomailproxy",
		"proofpoint", "mimecast", "barracuda", "outlook.com", "bingpreview", "facebookexternalhit",
		"slackbot", "whatsapp", "apple-mail", "apple mail privacy protection",
	}
	for _, token := range known {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

// ValidateDestinationURL restricts tracked redirects and coupon/tracking links
// to absolute http(s) URLs with a host. Tracking links are stored server-side
// so redirects never accept an arbitrary URL from request input.
func ValidateDestinationURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return "", errInvalidURL
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", errInvalidURL
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errInvalidURL
	}
	if parsed.Host == "" || parsed.User != nil {
		return "", errInvalidURL
	}
	return parsed.String(), nil
}

type urlValidationError struct{}

func (urlValidationError) Error() string { return "destination URL is not allowed" }

var errInvalidURL error = urlValidationError{}

// ClassifyLink returns the engagement signal associated with a destination.
func ClassifyLink(destination string) string {
	lower := strings.ToLower(destination)
	switch {
	case strings.Contains(lower, "pricing") || strings.Contains(lower, "plans") || strings.Contains(lower, "/price"):
		return "pricing"
	case strings.Contains(lower, "demo"):
		return "demo"
	case strings.Contains(lower, "signup") || strings.Contains(lower, "sign-up") || strings.Contains(lower, "register"):
		return "signup"
	case strings.Contains(lower, "coupon"):
		return "coupon"
	default:
		return "other"
	}
}

// ExtractCouponFromURL returns the coupon query parameter, if any.
func ExtractCouponFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	for _, key := range []string{"coupon", "coupon_code"} {
		if v := strings.TrimSpace(parsed.Query().Get(key)); v != "" {
			return NormalizeCouponCode(v)
		}
	}
	return ""
}

// AppendQueryParam appends a query parameter to a URL without losing existing
// parameters or fragments.
func AppendQueryParam(raw, key, value string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	q := parsed.Query()
	q.Set(key, value)
	parsed.RawQuery = q.Encode()
	return parsed.String(), nil
}

// BuildHTMLBody converts plain-text CRM email content into a simple HTML body
// with clickable links. Input URLs are already tracked/validated by the worker
// or are the opaque unsubscribe link. It never executes or rewrites HTML from
// the recipient/lead data because everything is escaped first.
func BuildHTMLBody(text string) string {
	parts := trackedURLPattern.FindAllStringIndex(text, -1)
	if len(parts) == 0 {
		return strings.ReplaceAll(html.EscapeString(text), "\n", "<br>\n")
	}
	var b strings.Builder
	last := 0
	for _, span := range parts {
		b.WriteString(strings.ReplaceAll(html.EscapeString(text[last:span[0]]), "\n", "<br>\n"))
		rawURL := text[span[0]:span[1]]
		// Trim trailing punctuation that was not part of the URL.
		trimmed := strings.TrimRight(rawURL, ".,;:!?)")
		escaped := html.EscapeString(trimmed)
		b.WriteString(`<a href="` + escaped + `" rel="noopener noreferrer">` + escaped + `</a>`)
		b.WriteString(strings.ReplaceAll(html.EscapeString(rawURL[len(trimmed):]), "\n", "<br>\n"))
		last = span[1]
	}
	b.WriteString(strings.ReplaceAll(html.EscapeString(text[last:]), "\n", "<br>\n"))
	return b.String()
}

// NormalizeCouponCode trims and uppercases a coupon code.
func NormalizeCouponCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// NormalizeCouponPrefix sanitizes a coupon prefix to letters/numbers/hyphens.
func NormalizeCouponPrefix(prefix string) string {
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	var b strings.Builder
	for _, r := range prefix {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-")
}

// GenerateCouponCode creates an unpredictable code using crypto/rand.
func GenerateCouponCode(prefix string, length int) string {
	if length <= 0 {
		length = 5
	}
	prefix = NormalizeCouponPrefix(prefix)
	var suffix strings.Builder
	max := big.NewInt(int64(len(couponAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			// crypto/rand failure is practically unrecoverable; fall back to
			// RandomToken hex (still crypto/rand based, but if it also fails
			// this will at least panic nowhere and produce a token).
			suffix.WriteString(strings.ToUpper(RandomToken(length)))
			break
		}
		suffix.WriteByte(couponAlphabet[n.Int64()])
	}
	if prefix == "" {
		return suffix.String()
	}
	return prefix + "-" + suffix.String()
}

// CouponPricing is the server-calculated price outcome of a coupon.
type CouponPricing struct {
	OriginalPrice      decimal.Decimal
	Discount           decimal.Decimal
	FinalPrice         decimal.Decimal
	TrialExtensionDays int
}

// CalculateCouponDiscount validates and applies coupon pricing using decimal
// arithmetic. The frontend never supplies discount amounts or final prices.
func CalculateCouponDiscount(discountType string, value decimal.Decimal, minPurchase, maxDiscount *decimal.Decimal, price decimal.Decimal) (CouponPricing, string) {
	if price.IsNegative() {
		return CouponPricing{}, "INVALID_PRICE"
	}
	if minPurchase != nil && price.LessThan(*minPurchase) {
		return CouponPricing{}, "MIN_PURCHASE_NOT_MET"
	}
	out := CouponPricing{OriginalPrice: price}
	switch discountType {
	case "percentage":
		if value.IsNegative() || value.GreaterThan(decimal.NewFromInt(100)) {
			return CouponPricing{}, "INVALID_DISCOUNT"
		}
		discount := price.Mul(value).Div(decimal.NewFromInt(100))
		if maxDiscount != nil && discount.GreaterThan(*maxDiscount) {
			discount = *maxDiscount
		}
		if discount.GreaterThan(price) {
			discount = price
		}
		out.Discount = discount.Round(2)
	case "fixed":
		if value.IsNegative() {
			return CouponPricing{}, "INVALID_DISCOUNT"
		}
		discount := value
		if maxDiscount != nil && discount.GreaterThan(*maxDiscount) {
			discount = *maxDiscount
		}
		if discount.GreaterThan(price) {
			discount = price
		}
		out.Discount = discount.Round(2)
	case "fixed_intro_price":
		if value.IsNegative() {
			return CouponPricing{}, "INVALID_DISCOUNT"
		}
		if value.GreaterThan(price) {
			return CouponPricing{}, "INTRO_PRICE_ABOVE_PLAN"
		}
		out.Discount = price.Sub(value).Round(2)
	case "free_trial_extension":
		days := int(value.IntPart())
		if days <= 0 || days > 3650 || !value.Equal(decimal.NewFromInt(int64(days))) {
			return CouponPricing{}, "INVALID_TRIAL_EXTENSION"
		}
		out.TrialExtensionDays = days
		out.Discount = decimal.Zero
	default:
		return CouponPricing{}, "INVALID_DISCOUNT_TYPE"
	}
	final := price.Sub(out.Discount).Round(2)
	if final.IsNegative() {
		final = decimal.Zero
	}
	out.FinalPrice = final
	return out, ""
}

// FormatCouponDiscount renders a human-readable discount label for email
// template variables.
func FormatCouponDiscount(discountType string, value float64) string {
	switch discountType {
	case "percentage":
		return trimFloat(value) + "% off"
	case "fixed":
		return "INR " + trimFloat(value) + " off"
	case "free_trial_extension":
		return trimFloat(value) + " days free trial extension"
	case "fixed_intro_price":
		return "Introductory price INR " + trimFloat(value)
	default:
		return ""
	}
}

func trimFloat(v float64) string {
	s := decimal.NewFromFloat(v).StringFixed(2)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" {
		return "0"
	}
	return s
}

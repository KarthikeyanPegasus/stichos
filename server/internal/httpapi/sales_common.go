package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type pageCursor struct {
	CreatedAt time.Time `json:"t"`
	ID        string    `json:"id"`
}

func encodePageCursor(t time.Time, id string) string {
	b, _ := json.Marshal(pageCursor{CreatedAt: t, ID: id})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodePageCursor(raw string) (time.Time, string, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, "", err
	}
	var c pageCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return time.Time{}, "", err
	}
	if c.ID == "" || c.CreatedAt.IsZero() {
		return time.Time{}, "", fmt.Errorf("invalid cursor")
	}
	return c.CreatedAt, c.ID, nil
}

func parseDate(raw, field string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, invalid(field, "REQUIRED", "A date is required.")
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, invalid(field, "INVALID_DATE", "Use the YYYY-MM-DD date format.")
	}
	return d, nil
}

func parseDecimal(raw, field string, min, max decimal.Decimal, allowZero bool) (decimal.Decimal, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return decimal.Zero, invalid(field, "REQUIRED", "A numeric value is required.")
	}
	d, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero, invalid(field, "INVALID_NUMBER", "Enter a valid number.")
	}
	if !allowZero && d.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero, invalid(field, "OUT_OF_RANGE", "Value must be greater than zero.")
	}
	if d.LessThan(min) || d.GreaterThan(max) {
		return decimal.Zero, invalid(field, "OUT_OF_RANGE", "Value is outside the allowed range.")
	}
	return d, nil
}

// optionalDecimal parses a decimal that may be omitted; an empty value yields nil.
func optionalDecimal(raw, field string, min, max decimal.Decimal) (*string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	d, err := parseDecimal(raw, field, min, max, true)
	if err != nil {
		return nil, err
	}
	value := d.String()
	return &value, nil
}
func moneyString(d decimal.Decimal) string {
	return d.Round(2).StringFixed(2)
}

func quantity(d decimal.Decimal) string {
	return d.String()
}

func parseLimit(raw string, fallback int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 100 {
		return 0, invalid("limit", "OUT_OF_RANGE", "Limit must be between 1 and 100.")
	}
	return n, nil
}

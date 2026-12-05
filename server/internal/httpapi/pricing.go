package httpapi

import (
	"net/http"
	"strings"

	"github.com/shopspring/decimal"
)

type pricingLine struct {
	Gross    decimal.Decimal
	Discount decimal.Decimal
	Taxable  decimal.Decimal
	Tax      decimal.Decimal
}

type pricingScheme struct {
	Code         string
	DiscountType string
	Value        decimal.Decimal
	MinSubtotal  decimal.Decimal
}

type pricingTotals struct {
	Subtotal       decimal.Decimal
	GrossSubtotal  decimal.Decimal
	LineDiscount   decimal.Decimal
	OrderDiscount  decimal.Decimal
	SchemeDiscount decimal.Decimal
	DiscountTotal  decimal.Decimal
	TaxTotal       decimal.Decimal
	Freight        decimal.Decimal
	RoundOff       decimal.Decimal
	GrandTotal     decimal.Decimal
}

var validRoundingModes = map[string]bool{"none": true, "nearest": true, "up": true, "down": true}

func computePricing(lines []pricingLine, orderDiscountPercent decimal.Decimal, scheme *pricingScheme,
	freight decimal.Decimal, roundingMode string) (pricingTotals, error) {
	var result pricingTotals
	result.Freight = freight
	if !validRoundingModes[roundingMode] {
		return result, invalid("rounding_mode", "INVALID", "Rounding mode must be none, nearest, up or down.")
	}
	for _, line := range lines {
		result.GrossSubtotal = result.GrossSubtotal.Add(line.Gross)
		result.LineDiscount = result.LineDiscount.Add(line.Discount)
		result.Subtotal = result.Subtotal.Add(line.Taxable)
		result.TaxTotal = result.TaxTotal.Add(line.Tax)
	}
	result.OrderDiscount = result.Subtotal.Mul(orderDiscountPercent).Div(decimal.NewFromInt(100))
	if scheme != nil {
		if result.Subtotal.LessThan(scheme.MinSubtotal) {
			return result, invalid("scheme_code", "MIN_SUBTOTAL",
				"Scheme "+scheme.Code+" requires a subtotal of at least "+scheme.MinSubtotal.StringFixed(2)+".")
		}
		if scheme.DiscountType == "percent" {
			result.SchemeDiscount = result.Subtotal.Mul(scheme.Value).Div(decimal.NewFromInt(100))
		} else {
			result.SchemeDiscount = scheme.Value
		}
	}
	if result.OrderDiscount.Add(result.SchemeDiscount).GreaterThan(result.Subtotal) {
		return result, invalid("discount", "TOO_LARGE", "Order and scheme discounts cannot exceed the line subtotal.")
	}
	result.DiscountTotal = result.LineDiscount.Add(result.OrderDiscount).Add(result.SchemeDiscount)
	netSubtotal := result.Subtotal.Sub(result.OrderDiscount).Sub(result.SchemeDiscount)
	// Spread order-level and scheme discounts across lines so tax follows the
	// discounted taxable value instead of the pre-discount subtotal.
	if result.Subtotal.IsPositive() {
		result.TaxTotal = result.TaxTotal.Mul(netSubtotal).Div(result.Subtotal).Round(4)
	}
	raw := netSubtotal.Add(result.TaxTotal).Add(freight)
	switch roundingMode {
	case "nearest":
		result.GrandTotal = raw.Round(0)
	case "up":
		result.GrandTotal = raw.RoundCeil(0)
	case "down":
		result.GrandTotal = raw.RoundFloor(0)
	default:
		result.GrandTotal = raw.Round(4)
	}
	result.RoundOff = result.GrandTotal.Sub(raw).Round(4)
	return result, nil
}

func (a *API) resolveDiscountScheme(r *http.Request, tenantID, code string) (*pricingScheme, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil, nil
	}
	var scheme pricingScheme
	var discountType string
	var value, minSubtotal string
	if err := a.pool.QueryRow(r.Context(), `
		SELECT code, discount_type, discount_value::text, min_subtotal::text
		FROM discount_schemes WHERE tenant_id=$1 AND upper(code)=$2 AND active`,
		tenantID, code).Scan(&scheme.Code, &discountType, &value, &minSubtotal); err != nil {
		return nil, invalid("scheme_code", "NOT_FOUND", "Discount scheme "+code+" was not found or is inactive.")
	}
	scheme.DiscountType = discountType
	scheme.Value = decimal.RequireFromString(value)
	scheme.MinSubtotal = decimal.RequireFromString(minSubtotal)
	return &scheme, nil
}

func schemeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

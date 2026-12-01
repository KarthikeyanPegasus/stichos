package money

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestAmountInWords(t *testing.T) {
	cases := []struct {
		amount string
		want   string
	}{
		{"0", "Zero Rupees Only"},
		{"1", "Rupees One Only"},
		{"15", "Rupees Fifteen Only"},
		{"1234.50", "Rupees One Thousand Two Hundred Thirty-Four and Fifty Paise Only"},
		{"1156.10", "Rupees One Thousand One Hundred Fifty-Six and Ten Paise Only"},
		{"250000", "Rupees Two Lakh Fifty Thousand Only"},
		{"10000000", "Rupees One Crore Only"},
		{"12345678.99", "Rupees One Crore Twenty-Three Lakh Forty-Five Thousand Six Hundred Seventy-Eight and Ninety-Nine Paise Only"},
	}
	for _, tc := range cases {
		got := AmountInWords(decimal.RequireFromString(tc.amount))
		if got != tc.want {
			t.Errorf("AmountInWords(%s) = %q, want %q", tc.amount, got, tc.want)
		}
	}
}

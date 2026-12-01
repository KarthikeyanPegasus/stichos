package money

import (
	"strings"

	"github.com/shopspring/decimal"
)

var ones = []string{
	"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine",
	"Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen",
	"Seventeen", "Eighteen", "Nineteen",
}

var tens = []string{
	"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety",
}

// AmountInWords renders a monetary amount using the Indian numbering system
// (crore, lakh, thousand) and paise, e.g. "Rupees One Thousand Two Hundred
// Thirty-Four and Fifty Paise Only".
func AmountInWords(amount decimal.Decimal) string {
	rounded := amount.Round(2)
	negative := rounded.IsNegative()
	if negative {
		rounded = rounded.Abs()
	}

	rupees := rounded.IntPart()
	paise := rounded.Sub(decimal.NewFromInt(rupees)).Mul(decimal.NewFromInt(100)).Round(0).IntPart()

	var parts []string
	if rupees == 0 {
		parts = append(parts, "Zero Rupees")
	} else {
		parts = append(parts, "Rupees "+indianWords(rupees))
	}
	if paise > 0 {
		parts = append(parts, wordsUnder100(paise)+" Paise")
	}
	text := strings.Join(parts, " and ") + " Only"
	if negative {
		return "Minus " + text
	}
	return text
}

func indianWords(n int64) string {
	if n == 0 {
		return "Zero"
	}
	var parts []string
	crore := n / 10000000
	lakh := (n / 100000) % 100
	thousand := (n / 1000) % 100
	rest := n % 1000

	if crore > 0 {
		parts = append(parts, indianWords(crore)+" Crore")
	}
	if lakh > 0 {
		parts = append(parts, wordsUnder100(lakh)+" Lakh")
	}
	if thousand > 0 {
		parts = append(parts, wordsUnder100(thousand)+" Thousand")
	}
	if rest > 0 {
		parts = append(parts, wordsUnder1000(rest))
	}
	return strings.Join(parts, " ")
}

func wordsUnder1000(n int64) string {
	var parts []string
	if n >= 100 {
		parts = append(parts, ones[n/100]+" Hundred")
		n %= 100
	}
	if n > 0 {
		parts = append(parts, wordsUnder100(n))
	}
	return strings.Join(parts, " ")
}

func wordsUnder100(n int64) string {
	if n < 20 {
		return ones[n]
	}
	if n%10 == 0 {
		return tens[n/10]
	}
	return tens[n/10] + "-" + ones[n%10]
}

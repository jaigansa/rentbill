// Package amount converts numeric INR amounts into words, following the
// Indian numbering system (lakh, crore). Used on bills, share messages and
// thermal receipts.
package amount

import (
	"math"
	"strconv"
	"strings"
)

var (
	ones  = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine"}
	teens = []string{"Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
	tens  = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}
)

// convertTwoDigit converts a number below 100 into words.
func convertTwoDigit(n int) string {
	if n == 0 {
		return ""
	}
	if n < 10 {
		return ones[n]
	}
	if n < 20 {
		return teens[n-10]
	}
	t := n / 10
	u := n % 10
	if u == 0 {
		return tens[t]
	}
	return tens[t] + " " + ones[u]
}

// convertThreeDigit converts a number below 1000 into words.
func convertThreeDigit(n int) string {
	if n == 0 {
		return ""
	}
	var parts []string
	h := n / 100
	r := n % 100
	if h > 0 {
		parts = append(parts, ones[h]+" Hundred")
	}
	if r > 0 {
		parts = append(parts, convertTwoDigit(r))
	}
	return strings.Join(parts, " ")
}

// convertGroup converts a group (<1000) and appends its unit (Crore/Lakh/Thousand).
func convertGroup(n int, unit string) string {
	if n == 0 {
		return ""
	}
	w := convertThreeDigit(n)
	if w == "" {
		return ""
	}
	if unit == "" {
		return w
	}
	return w + " " + unit
}

// AmountInWords converts an INR amount into words, e.g.
// 5000 -> "Five Thousand Rupees Only"
// 125000.50 -> "One Lakh Twenty Five Thousand Rupees and Fifty Paise Only"
// Amounts are rounded to 2 decimals; negatives are treated as their absolute value.
func AmountInWords(v float64) string {
	v = math.Round(v*100) / 100
	if v < 0 {
		v = -v
	}

	s := strconv.FormatFloat(v, 'f', 2, 64)
	parts := strings.SplitN(s, ".", 2)
	intPart, _ := strconv.Atoi(parts[0])
	decPart := parts[1]
	paise, _ := strconv.Atoi(decPart)

	// Indian grouping: crore, lakh, thousand, hundreds.
	crore := intPart / 10000000
	intPart %= 10000000
	lakh := intPart / 100000
	intPart %= 100000
	thousand := intPart / 1000
	intPart %= 1000
	hundred := intPart

	var words []string
	if w := convertGroup(crore, "Crore"); w != "" {
		words = append(words, w)
	}
	if w := convertGroup(lakh, "Lakh"); w != "" {
		words = append(words, w)
	}
	if w := convertGroup(thousand, "Thousand"); w != "" {
		words = append(words, w)
	}
	if w := convertThreeDigit(hundred); w != "" {
		words = append(words, w)
	}

	rupeeWord := "Rupees"
	if intPart == 1 && crore == 0 && lakh == 0 && thousand == 0 && hundred == 1 {
		rupeeWord = "Rupee"
	}
	if len(words) == 0 {
		words = append(words, "Zero")
	}

	result := strings.Join(words, " ") + " " + rupeeWord
	if paise > 0 {
		paiseWord := convertTwoDigit(paise)
		paiseUnit := "Paise"
		if paise == 1 {
			paiseUnit = "Paisa"
		}
		result += " and " + paiseWord + " " + paiseUnit
	}
	result += " Only"

	return result
}

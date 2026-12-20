package amount_test

import (
	"testing"

	"rentbill/internal/amount"
)

func TestAmountInWords(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "Zero Rupees Only"},
		{1, "One Rupee Only"},
		{5, "Five Rupees Only"},
		{100, "One Hundred Rupees Only"},
		{500, "Five Hundred Rupees Only"},
		{5000, "Five Thousand Rupees Only"},
		{125000, "One Lakh Twenty Five Thousand Rupees Only"},
		{125000.50, "One Lakh Twenty Five Thousand Rupees and Fifty Paise Only"},
		{10000000, "One Crore Rupees Only"},
		{99999999.99, "Nine Crore Ninety Nine Lakh Ninety Nine Thousand Nine Hundred Ninety Nine Rupees and Ninety Nine Paise Only"},
		{2500.75, "Two Thousand Five Hundred Rupees and Seventy Five Paise Only"},
		{11, "Eleven Rupees Only"},
		{21, "Twenty One Rupees Only"},
		{101, "One Hundred One Rupees Only"},
		{1100, "One Thousand One Hundred Rupees Only"},
		{-250, "Two Hundred Fifty Rupees Only"},
		{0.5, "Zero Rupees and Fifty Paise Only"},
		{0.01, "Zero Rupees and One Paisa Only"},
	}
	for _, tc := range cases {
		got := amount.AmountInWords(tc.in)
		if got != tc.want {
			t.Errorf("AmountInWords(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

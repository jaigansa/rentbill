package printer_test

import (
	"bytes"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"rentbill/internal/printer"
)

func TestFormatINRPlain(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "Rs.0.00"},
		{500, "Rs.500.00"},
		{8000, "Rs.8,000.00"},
		{125000.5, "Rs.1,25,000.50"},
		{-250, "-Rs.250.00"},
		{-0.001, "Rs.0.00"},
	}
	for _, tc := range cases {
		got := printer.FormatINRPlain(tc.in)
		if got != tc.want {
			t.Errorf("FormatINRPlain(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildReceiptContainsDetailsAndESCPOS(t *testing.T) {
	data := printer.ReceiptData{
		LandlordName:      "Sharma Homes",
		LandlordPhone:     "9876500000",
		PropertyName:      "Green Apartments",
		TenantName:        "Ramesh Kumar",
		TenantPhone:       "9876543210",
		BillNumber:        "RB-202612-0001",
		BillingMonth:      "2026-12",
		DueDate:           "2026-12-05",
		Rent:              8000,
		MaintenanceCharge: 500,
		EBPrevReading:     1000,
		EBCurrReading:     1100,
		EBUnits:           100,
		EBRate:            8,
		EBAmount:          800,
		WaterMode:         "unit",
		WaterPrevReading:  50,
		WaterCurrReading:  65,
		WaterUnits:        15,
		WaterRate:         10,
		WaterAmount:       150,
		ExtraCharge:       250,
		ExtraChargeNote:   "Late fee",
		PreviousBalance:   2000,
		DiscountAmount:    500,
		TotalAmount:       11200,
		PaidAmount:        0,
		Status:            "DRAFT",
		Payments: []printer.ReceiptPayment{
			{
				Amount:        11200,
				PaymentDate:   "2026-12-05",
				PaymentMethod: "UPI",
				ReferenceNo:   "UPI998877",
			},
		},
	}

	raw := printer.BuildReceipt(data, 58)
	if !bytes.HasPrefix(raw, []byte{printer.ESC, printer.Init}) {
		t.Fatal("expected ESC @ init prefix")
	}

	text := string(raw)
	for _, want := range []string{
		"RENTBILL RECEIPT",
		"Sharma Homes",
		"Green Apartments",
		"Ramesh Kumar",
		"RB-202612-0001",
		"Rent For: Dec 2026",
		"Due Date: 05 Dec 2026",
		"Status:   Pending",
		"Rs.8,000.00",
		"Maintenance",
		"Rs.500.00",
		"Electricity (EB)",
		"Meter: 1000 -> 1100",
		"Units: 100u x Rs.8.00/u",
		"Rs.800.00",
		"Water (Unit)",
		"Meter: 50 -> 65",
		"Units: 15u x Rs.10.00/u",
		"Rs.150.00",
		"Late fee",
		"Rs.250.00",
		"Rs.2,000.00",
		"-Rs.500.00",
		"Rs.11,200.00",
		"Amount in words: Eleven Thousand",
		"Two Hundred Rupees Only",
		"05 Dec 2026 UPI",
		"UPI998877",
		"Thank You!",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("receipt missing %q", want)
		}
	}
	// Test carried & settled receipt: Balance must be Rs.0.00 and Paid reflects full settlement.
	nextID := int64(2)
	settledText := string(printer.BuildReceipt(printer.ReceiptData{
		PropertyName:        "Green Apartments",
		TenantName:          "Ramesh Kumar",
		BillNumber:          "RB-202611-0001",
		BillingMonth:        "2026-11",
		DueDate:             "2026-11-05",
		Rent:                5000,
		TotalAmount:         5000,
		PaidAmount:          0,
		Status:              "PAID",
		CarriedToBillID:     &nextID,
		CarriedToBillNumber: "RB-202612-0001",
	}, 58))
	if !strings.Contains(settledText, "Settled via RB-202612-0001") {
		t.Errorf("expected settled carry note, got:\n%s", settledText)
	}
	if !strings.Contains(settledText, "Balance") || !strings.Contains(settledText, "Rs.0.00") {
		t.Errorf("expected Balance Rs.0.00 on carried-settled receipt, got:\n%s", settledText)
	}

	vacateText := string(printer.BuildReceipt(printer.ReceiptData{
		PropertyName:    "Sunrise Villa",
		TenantName:      "Priya",
		BillNumber:      "VS-202611-0001",
		BillingMonth:    "2026-11",
		BillType:        "VACATE",
		VacateDate:      "2026-11-15",
		DueDate:         "2026-11-15",
		Rent:            5000,
		ExtraCharge:     1500,
		ExtraChargeNote: "Painting",
		DepositAdjusted: 6500,
		DepositRefund:   13500,
		TotalAmount:     0,
		PaidAmount:      0,
		Status:          "PAID",
	}, 58))
	for _, want := range []string{"VACATE SETTLEMENT", "15 Nov 2026", "Deposit Adjusted", "-Rs.6,500.00", "Deposit Refund", "Rs.13,500.00"} {
		if !strings.Contains(vacateText, want) {
			t.Errorf("vacate receipt missing %q:\n%s", want, vacateText)
		}
	}
}

func TestTCPPrinterSend(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	received := make(chan []byte, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		b, _ := io.ReadAll(conn)
		received <- b
	}()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	payload := printer.BuildTestReceipt(80)
	if err := printer.SendToPrinter(host, port, 80, payload); err != nil {
		t.Fatalf("SendToPrinter: %v", err)
	}

	select {
	case got := <-received:
		if !bytes.Equal(got, payload) {
			t.Fatalf("printer received %d bytes, sent %d bytes", len(got), len(payload))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for mock printer payload")
	}
}

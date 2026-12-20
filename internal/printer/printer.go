// Package printer provides TCP network POS printer support (ESC/POS) for RentBill.
// Uses pure Go net package — CGO_ENABLED=0 safe, no printer driver needed.
package printer

import (
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"time"

	"rentbill/internal/amount"
)

// TCPPrinter is a client for ESC/POS thermal printers over TCP.
type TCPPrinter struct {
	Host       string
	Port       string
	PaperWidth int // 58 or 80 mm
	Timeout    time.Duration
}

// ReceiptPayment holds one payment entry to display on the thermal receipt.
type ReceiptPayment struct {
	Amount        float64
	PaymentDate   string
	PaymentMethod string
	ReferenceNo   string
}

// ReceiptData holds all fields required to render a rent receipt.
type ReceiptData struct {
	LandlordName        string
	LandlordPhone       string
	PropertyName        string
	TenantName          string
	TenantPhone         string
	BillNumber          string
	BillingMonth        string
	BillType            string
	VacateDate          string
	IssueDate           string
	DueDate             string
	Rent                float64
	MaintenanceCharge   float64
	EBPrevReading       float64
	EBCurrReading       float64
	EBUnits             float64
	EBRate              float64
	EBAmount            float64
	WaterMode           string
	WaterPrevReading    float64
	WaterCurrReading    float64
	WaterUnits          float64
	WaterRate           float64
	WaterAmount         float64
	ExtraCharge         float64
	ExtraChargeNote     string
	PreviousBalance     float64
	DiscountAmount      float64
	DepositAdjusted     float64
	DepositRefund       float64
	TotalAmount         float64
	PaidAmount          float64
	Status              string
	CarriedToBillID     *int64
	CarriedToBillNumber string
	Payments            []ReceiptPayment
}

// Connect opens a TCP connection to the printer.
func (p *TCPPrinter) Connect() (net.Conn, error) {
	port := strings.TrimSpace(p.Port)
	if port == "" {
		port = "9100"
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	addr := net.JoinHostPort(p.Host, port)
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, fmt.Errorf("connect to printer %s: %w", addr, err)
	}
	return conn, nil
}

// Send writes ESC/POS byte stream to the printer and closes the connection.
func (p *TCPPrinter) Send(data []byte) error {
	conn, err := p.Connect()
	if err != nil {
		return err
	}
	defer conn.Close()

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	_ = conn.SetWriteDeadline(time.Now().Add(timeout))
	_, err = conn.Write(data)
	return err
}

// ESC/POS command constants.
const (
	ESC      = 0x1B
	GS       = 0x1D
	Init     = 0x40 // ESC @ - initialize
	Align    = 0x61 // ESC a n - 0=left, 1=center, 2=right
	Bold     = 0x45 // ESC E n - 1=on, 0=off
	FeedN    = 0x64 // ESC d n - print and feed n lines
	Cut      = 0x56 // GS V m - cut paper
	LineFeed = 0x0A
)

// BuildReceipt builds ESC/POS bytes for a rent receipt.
func BuildReceipt(data ReceiptData, paperWidth int) []byte {
	charsPerLine := 32
	if paperWidth == 80 {
		charsPerLine = 48
	}

	var b []byte

	// Initialize printer.
	b = append(b, ESC, Init)

	// Header (centered, bold).
	b = append(b, ESC, Align, 1)
	b = append(b, ESC, Bold, 1)
	if strings.EqualFold(data.BillType, "VACATE") {
		b = appendLine(b, "VACATE SETTLEMENT")
	} else {
		b = appendLine(b, "RENTBILL RECEIPT")
	}
	b = append(b, ESC, Bold, 0)
	if data.LandlordName != "" {
		b = appendLine(b, truncateStr(data.LandlordName, charsPerLine))
	}
	if data.LandlordPhone != "" {
		b = appendLine(b, truncateStr("Tel: "+data.LandlordPhone, charsPerLine))
	}
	b = appendLine(b, strings.Repeat("=", charsPerLine))

	// Switch to left alignment for details.
	b = append(b, ESC, Align, 0)
	b = appendLine(b, truncateStr("Property: "+data.PropertyName, charsPerLine))
	b = appendLine(b, truncateStr("Tenant:   "+data.TenantName, charsPerLine))
	if data.TenantPhone != "" {
		b = appendLine(b, truncateStr("Phone:    "+data.TenantPhone, charsPerLine))
	}
	b = append(b, LineFeed)

	b = appendLine(b, truncateStr("Bill #:   "+data.BillNumber, charsPerLine))
	b = appendLine(b, truncateStr("Rent For: "+formatShortMonth(data.BillingMonth), charsPerLine))
	if strings.EqualFold(data.BillType, "VACATE") && data.VacateDate != "" {
		b = appendLine(b, truncateStr("Vacate:   "+formatShortDate(data.VacateDate), charsPerLine))
	}
	b = appendLine(b, truncateStr("Due Date: "+formatShortDate(data.DueDate), charsPerLine))
	b = appendLine(b, truncateStr("Status:   "+formatReceiptStatus(data.Status), charsPerLine))
	b = appendLine(b, strings.Repeat("-", charsPerLine))

	// Financial breakdown.
	b = appendLine(b, fmtRightLeft("Rent", FormatINRPlain(data.Rent), charsPerLine))
	if data.MaintenanceCharge > 0 {
		b = appendLine(b, fmtRightLeft("Maintenance", FormatINRPlain(data.MaintenanceCharge), charsPerLine))
	}
	if data.EBAmount > 0 || data.EBUnits > 0 || data.EBCurrReading > 0 {
		b = appendLine(b, fmtRightLeft("Electricity (EB)", FormatINRPlain(data.EBAmount), charsPerLine))
		b = appendUtilityBreakdown(b, data.EBPrevReading, data.EBCurrReading, data.EBUnits, data.EBRate, charsPerLine)
	}
	if data.WaterAmount > 0 || data.WaterUnits > 0 || data.WaterCurrReading > 0 {
		if strings.EqualFold(data.WaterMode, "unit") {
			b = appendLine(b, fmtRightLeft("Water (Unit)", FormatINRPlain(data.WaterAmount), charsPerLine))
			b = appendUtilityBreakdown(b, data.WaterPrevReading, data.WaterCurrReading, data.WaterUnits, data.WaterRate, charsPerLine)
		} else {
			b = appendLine(b, fmtRightLeft("Water (Fixed)", FormatINRPlain(data.WaterAmount), charsPerLine))
		}
	}
	if data.ExtraCharge > 0 {
		label := strings.TrimSpace(data.ExtraChargeNote)
		if label == "" {
			label = "Late Fee / Extra"
		}
		b = appendLine(b, fmtRightLeft(label, FormatINRPlain(data.ExtraCharge), charsPerLine))
	}
	if data.PreviousBalance != 0 {
		b = appendLine(b, fmtRightLeft("Arrears", FormatINRPlain(data.PreviousBalance), charsPerLine))
	}
	if data.DiscountAmount > 0 {
		b = appendLine(b, fmtRightLeft("Discount", "-"+FormatINRPlain(data.DiscountAmount), charsPerLine))
	}
	if data.DepositAdjusted > 0 {
		b = appendLine(b, fmtRightLeft("Deposit Adjusted", "-"+FormatINRPlain(data.DepositAdjusted), charsPerLine))
	}
	b = appendLine(b, strings.Repeat("-", charsPerLine))

	b = append(b, ESC, Bold, 1)
	b = appendLine(b, fmtRightLeft("Total Due", FormatINRPlain(data.TotalAmount), charsPerLine))
	b = append(b, ESC, Bold, 0)
	b = appendWrappedLine(b, "Amount in words: "+amount.AmountInWords(data.TotalAmount), charsPerLine)
	if data.DepositRefund > 0 {
		b = append(b, ESC, Bold, 1)
		b = appendLine(b, fmtRightLeft("Deposit Refund", FormatINRPlain(data.DepositRefund), charsPerLine))
		b = append(b, ESC, Bold, 0)
	}

	displayPaid := math.Round(data.PaidAmount*100) / 100
	var balance float64
	if data.CarriedToBillID != nil {
		if strings.EqualFold(data.Status, "PAID") && displayPaid < data.TotalAmount {
			displayPaid = math.Round(data.TotalAmount*100) / 100
		}
		balance = 0
	} else {
		balance = math.Round((data.TotalAmount-displayPaid)*100) / 100
		if balance < 0 {
			balance = 0
		}
	}

	b = appendLine(b, fmtRightLeft("Paid", FormatINRPlain(displayPaid), charsPerLine))
	if data.CarriedToBillID != nil {
		target := strings.TrimSpace(data.CarriedToBillNumber)
		if target == "" {
			target = "next bill"
		}
		if strings.EqualFold(data.Status, "PAID") {
			if data.PaidAmount < data.TotalAmount {
				b = appendLine(b, truncateStr("  Settled via "+target, charsPerLine))
			}
		} else {
			carriedAmt := math.Round((data.TotalAmount-data.PaidAmount)*100) / 100
			if carriedAmt > 0 {
				b = appendLine(b, fmtRightLeft("Carried", FormatINRPlain(carriedAmt), charsPerLine))
				b = appendLine(b, truncateStr("  To: "+target, charsPerLine))
			}
		}
	}
	b = append(b, ESC, Bold, 1)
	b = appendLine(b, fmtRightLeft("Balance", FormatINRPlain(balance), charsPerLine))
	b = append(b, ESC, Bold, 0)
	b = appendLine(b, strings.Repeat("-", charsPerLine))

	// Payments list.
	if len(data.Payments) > 0 {
		b = appendLine(b, "PAYMENTS:")
		for _, p := range data.Payments {
			left := fmt.Sprintf("%s %s", formatShortDate(p.PaymentDate), p.PaymentMethod)
			b = appendLine(b, fmtRightLeft(left, FormatINRPlain(p.Amount), charsPerLine))
			if p.ReferenceNo != "" {
				b = appendLine(b, truncateStr("  Ref: "+p.ReferenceNo, charsPerLine))
			}
		}
		b = appendLine(b, strings.Repeat("-", charsPerLine))
	}

	// Footer (centered).
	b = append(b, ESC, Align, 1)
	b = appendLine(b, "Thank You!")
	b = appendLine(b, strings.Repeat("=", charsPerLine))

	// Feed 3 lines and partial cut.
	b = append(b, ESC, FeedN, 3)
	b = append(b, GS, Cut, 66, 0)

	return b
}

// BuildTestReceipt returns a minimal test page to verify printer connectivity.
func BuildTestReceipt(paperWidth int) []byte {
	return BuildReceipt(ReceiptData{
		LandlordName: "RentBill POS Test",
		PropertyName: "Test Property",
		TenantName:   "Printer Check",
		BillNumber:   "TEST-0001",
		BillingMonth: time.Now().Format("2006-01"),
		DueDate:      time.Now().Format("2006-01-02"),
		Rent:         1000,
		TotalAmount:  1000,
		PaidAmount:   1000,
		Status:       "PAID",
		Payments: []ReceiptPayment{
			{
				Amount:        1000,
				PaymentDate:   time.Now().Format("2006-01-02"),
				PaymentMethod: "UPI",
				ReferenceNo:   "TEST-OK",
			},
		},
	}, paperWidth)
}

// SendToPrinter sends ESC/POS bytes to a TCP printer at host:port.
func SendToPrinter(host, port string, paperWidth int, data []byte) error {
	p := TCPPrinter{
		Host:       strings.TrimSpace(host),
		Port:       strings.TrimSpace(port),
		PaperWidth: paperWidth,
		Timeout:    5 * time.Second,
	}
	return p.Send(data)
}

func formatReceiptStatus(status string) string {
	s := strings.TrimSpace(status)
	if strings.EqualFold(s, "DRAFT") {
		return "Pending"
	}
	return s
}

func formatCompactNum(v float64) string {
	s := strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

func appendUtilityBreakdown(b []byte, prev, curr, units, rate float64, charsPerLine int) []byte {
	if curr > 0 || prev > 0 {
		b = appendLine(b, truncateStr(fmt.Sprintf("  Meter: %s -> %s", formatCompactNum(prev), formatCompactNum(curr)), charsPerLine))
	}
	if units > 0 {
		b = appendLine(b, truncateStr(fmt.Sprintf("  Units: %su x %s/u", formatCompactNum(units), FormatINRPlain(rate)), charsPerLine))
	}
	return b
}

func appendLine(b []byte, s string) []byte {
	b = append(b, []byte(s)...)
	return append(b, LineFeed)
}

// appendWrappedLine appends text broken into lines of at most width characters,
// breaking on word boundaries so words are not split mid-word.
func appendWrappedLine(b []byte, text string, width int) []byte {
	words := strings.Fields(text)
	if len(words) == 0 {
		return appendLine(b, "")
	}
	var line string
	for _, w := range words {
		if line == "" {
			line = w
		} else if len(line)+1+len(w) <= width {
			line += " " + w
		} else {
			b = appendLine(b, line)
			line = w
		}
	}
	if line != "" {
		b = appendLine(b, line)
	}
	return b
}

func truncateStr(s string, width int) string {
	if len(s) <= width {
		return s
	}
	return s[:width]
}

func datePart(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func formatShortMonth(s string) string {
	s = strings.TrimSpace(s)
	if t, err := time.Parse("2006-01", s); err == nil {
		return t.Format("Jan 2006")
	}
	return s
}

func formatShortDate(s string) string {
	d := datePart(strings.TrimSpace(s))
	if t, err := time.Parse("2006-01-02", d); err == nil {
		return t.Format("02 Jan 2006")
	}
	return d
}

func fmtRightLeft(left, right string, width int) string {
	if len(left)+len(right)+1 > width {
		maxLeft := width - len(right) - 1
		if maxLeft < 1 {
			return truncateStr(left+" "+right, width)
		}
		left = left[:maxLeft]
	}
	padding := width - len(left) - len(right)
	if padding < 1 {
		padding = 1
	}
	return left + strings.Repeat(" ", padding) + right
}

// FormatINRPlain formats a float as "Rs. X,XX,XXX.XX" ASCII for thermal printers.
func FormatINRPlain(v float64) string {
	v = math.Round(v*100) / 100
	if v == 0 {
		v = 0
	}
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatFloat(v, 'f', 2, 64)
	parts := strings.SplitN(s, ".", 2)
	intPart := parts[0]
	decPart := parts[1]

	// Indian numbering grouping: last 3 digits, then pairs of 2.
	if len(intPart) > 3 {
		last3 := intPart[len(intPart)-3:]
		rest := intPart[:len(intPart)-3]
		var groups []string
		for len(rest) > 2 {
			groups = append([]string{rest[len(rest)-2:]}, groups...)
			rest = rest[:len(rest)-2]
		}
		if rest != "" {
			groups = append([]string{rest}, groups...)
		}
		intPart = strings.Join(groups, ",") + "," + last3
	}

	prefix := "Rs."
	if neg {
		prefix = "-Rs."
	}
	return prefix + intPart + "." + decPart
}

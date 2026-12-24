package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"

	"rentbill/internal/database"
	"rentbill/internal/database/queries"
	"rentbill/internal/printer"
)

func (s *Server) handleBills(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		billingMonth := r.URL.Query().Get("month")
		search := r.URL.Query().Get("q")
		statuses := queries.ParseCSVStrings(r.URL.Query().Get("statuses"))
		limit, offset := parsePagination(r)
		bills, err := queries.GetBillsFiltered(s.GetDB(), billingMonth, search, statuses, limit, offset)
		if err != nil {
			sendInternalError(w, "get bills", err)
			return
		}
		total, err := queries.CountBillsFiltered(s.GetDB(), billingMonth, search, statuses)
		if err != nil {
			sendInternalError(w, "count bills", err)
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
		w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
		sendJSON(w, http.StatusOK, bills)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			TenantID        int64  `json:"tenant_id"`
			PropertyID      int64  `json:"property_id"`
			BillingMonth    string `json:"billing_month"`
			IssueDate       string `json:"issue_date"`
			DueDate         string `json:"due_date"`
			Rent            int64  `json:"rent"`
			PreviousBalance int64  `json:"previous_balance"`
			DiscountAmount  int64  `json:"discount_amount"`
			Notes           string `json:"notes"`
			database.UtilityCharges
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		bill, err := queries.CreateBillWithUtilities(s.GetDB(), req.TenantID, req.PropertyID, req.BillingMonth, req.IssueDate, req.DueDate, req.Rent, req.PreviousBalance, req.DiscountAmount, req.Notes, req.UtilityCharges)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, bill)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleBillDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		bill, err := queries.GetBillByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, bill)
	case http.MethodPut:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Rent              *int64    `json:"rent"`
			MaintenanceCharge *int64    `json:"maintenance_charge"`
			EBPrevReading     flexFloat `json:"eb_prev_reading"`
			EBCurrReading     flexFloat `json:"eb_curr_reading"`
			EBUnits           flexFloat `json:"eb_units"`
			EBRate            *int64    `json:"eb_rate"`
			EBAmount          *int64    `json:"eb_amount"`
			WaterMode         string    `json:"water_mode"`
			WaterPrevReading  flexFloat `json:"water_prev_reading"`
			WaterCurrReading  flexFloat `json:"water_curr_reading"`
			WaterUnits        flexFloat `json:"water_units"`
			WaterRate         *int64    `json:"water_rate"`
			WaterAmount       *int64    `json:"water_amount"`
			ExtraCharge       *int64    `json:"extra_charge"`
			ExtraChargeNote   *string   `json:"extra_charge_note"`
			PreviousBalance   *int64    `json:"previous_balance"`
			DiscountAmount    *int64    `json:"discount_amount"`
			IssueDate         string    `json:"issue_date"`
			DueDate           string    `json:"due_date"`
			Notes             string    `json:"notes"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		existing, err := queries.GetBillByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		rent := existing.Rent
		if req.Rent != nil {
			rent = *req.Rent
		}
		prev := existing.PreviousBalance
		if req.PreviousBalance != nil {
			prev = *req.PreviousBalance
		}
		disc := existing.DiscountAmount
		if req.DiscountAmount != nil {
			disc = *req.DiscountAmount
		}
		dueDate := existing.DueDate
		if strings.TrimSpace(req.DueDate) != "" {
			dueDate = req.DueDate
		}
		util := database.UtilityCharges{
			MaintenanceCharge: existing.MaintenanceCharge,
			EBPrevReading:     existing.EBPrevReading,
			EBCurrReading:     existing.EBCurrReading,
			EBUnits:           existing.EBUnits,
			EBRate:            existing.EBRate,
			EBAmount:          existing.EBAmount,
			WaterMode:         existing.WaterMode,
			WaterPrevReading:  existing.WaterPrevReading,
			WaterCurrReading:  existing.WaterCurrReading,
			WaterUnits:        existing.WaterUnits,
			WaterRate:         existing.WaterRate,
			WaterAmount:       existing.WaterAmount,
			ExtraCharge:       existing.ExtraCharge,
			ExtraChargeNote:   existing.ExtraChargeNote,
		}
		if req.MaintenanceCharge != nil {
			util.MaintenanceCharge = *req.MaintenanceCharge
		}
		if req.EBPrevReading.set {
			util.EBPrevReading = req.EBPrevReading.val
		}
		if req.EBCurrReading.set {
			util.EBCurrReading = req.EBCurrReading.val
		}
		if req.EBUnits.set {
			util.EBUnits = req.EBUnits.val
		}
		if req.EBRate != nil {
			util.EBRate = *req.EBRate
		}
		if req.EBAmount != nil {
			util.EBAmount = *req.EBAmount
		}
		if strings.TrimSpace(req.WaterMode) != "" {
			util.WaterMode = req.WaterMode
		}
		if req.WaterPrevReading.set {
			util.WaterPrevReading = req.WaterPrevReading.val
		}
		if req.WaterCurrReading.set {
			util.WaterCurrReading = req.WaterCurrReading.val
		}
		if req.WaterUnits.set {
			util.WaterUnits = req.WaterUnits.val
		}
		if req.WaterRate != nil {
			util.WaterRate = *req.WaterRate
		}
		if req.WaterAmount != nil {
			util.WaterAmount = *req.WaterAmount
		}
		if req.ExtraCharge != nil {
			util.ExtraCharge = *req.ExtraCharge
		}
		if req.ExtraChargeNote != nil {
			util.ExtraChargeNote = *req.ExtraChargeNote
		}
		bill, err := queries.UpdateBillWithIssueDate(s.GetDB(), id, rent, prev, disc, req.IssueDate, dueDate, req.Notes, util)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, bill)
	case http.MethodDelete:
		if err := queries.DeleteBill(s.GetDB(), id); err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleBillSend(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	bill, err := queries.MarkBillSent(s.GetDB(), id)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, bill)
}

func (s *Server) handleBatchPreview(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		sendError(w, http.StatusBadRequest, "month required (YYYY-MM)")
		return
	}
	items, err := queries.GetBatchBillPreview(s.GetDB(), month)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, items)
}

func (s *Server) handleBatchCreateBills(w http.ResponseWriter, r *http.Request) {
	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		Month     string                    `json:"month"`
		IssueDate string                    `json:"issue_date"`
		Entries   []database.BatchBillEntry `json:"entries"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Month == "" {
		sendError(w, http.StatusBadRequest, "month required")
		return
	}

	created, skipped, err := queries.BatchCreateMonthlyBillsWithIssueDate(s.GetDB(), req.Month, req.IssueDate, req.Entries)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"created": created,
		"skipped": skipped,
	})
}

func (s *Server) handleBillPayments(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		payments, err := queries.GetPaymentsByBillID(s.GetDB(), id)
		if err != nil {
			sendInternalError(w, "get bill payments", err)
			return
		}
		sendJSON(w, http.StatusOK, payments)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Amount          int64  `json:"amount"`
			PaymentDate     string `json:"payment_date"`
			PaymentMethod   string `json:"payment_method"`
			ReferenceNo     string `json:"reference_no"`
			Notes           string `json:"notes"`
			ExtraCharge     int64  `json:"extra_charge"`
			ExtraChargeNote string `json:"extra_charge_note"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		payment, err := queries.RecordPaymentWithExtra(s.GetDB(), id, req.Amount, req.PaymentDate, req.PaymentMethod, req.ReferenceNo, req.Notes, req.ExtraCharge, req.ExtraChargeNote)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, payment)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleBillPrint(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	enabled, _ := queries.GetSetting(s.GetDB(), "printer_enabled")
	if enabled != "true" {
		sendError(w, http.StatusBadRequest, "printer not enabled (enable in Settings)")
		return
	}
	host, _ := queries.GetSetting(s.GetDB(), "printer_host")
	port, _ := queries.GetSetting(s.GetDB(), "printer_port")
	paperWidth, _ := queries.GetSetting(s.GetDB(), "printer_paper_width")
	landlordName, _ := queries.GetSetting(s.GetDB(), "landlord_name")
	landlordPhone, _ := queries.GetSetting(s.GetDB(), "landlord_phone")

	validHost, err := validatePrinterHost(host, true)
	if err != nil {
		sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	validPort, err := validatePrinterPort(port)
	if err != nil {
		sendError(w, http.StatusBadRequest, err.Error())
		return
	}

	bill, err := queries.GetBillByID(s.GetDB(), id)
	if err != nil {
		sendDBError(w, err)
		return
	}
	tenant, err := queries.GetTenantByID(s.GetDB(), bill.TenantID)
	if err != nil {
		sendDBError(w, err)
		return
	}
	property, err := queries.GetPropertyByID(s.GetDB(), bill.PropertyID)
	if err != nil {
		sendDBError(w, err)
		return
	}
	payments, err := queries.GetPaymentsByBillID(s.GetDB(), id)
	if err != nil {
		sendInternalError(w, "get bill payments for print", err)
		return
	}

	printerWidth := 58
	if pw, err := strconv.Atoi(paperWidth); err == nil && pw == 80 {
		printerWidth = 80
	}

	var paymentSum int64
	var receiptPayments []printer.ReceiptPayment
	for _, p := range payments {
		paymentSum += p.Amount
		receiptPayments = append(receiptPayments, printer.ReceiptPayment{
			Amount:        queries.FloatFromPaise(p.Amount),
			PaymentDate:   p.PaymentDate,
			PaymentMethod: p.PaymentMethod,
			ReferenceNo:   p.ReferenceNo,
		})
	}
	paidAmount := bill.PaidAmount
	if paidAmount == 0 && paymentSum > 0 {
		paidAmount = paymentSum
	}

	receiptBytes := printer.BuildReceipt(printer.ReceiptData{
		LandlordName:        landlordName,
		LandlordPhone:       landlordPhone,
		PropertyName:        property.Name,
		TenantName:          tenant.Name,
		TenantPhone:         tenant.Phone,
		BillNumber:          bill.BillNumber,
		BillingMonth:        bill.BillingMonth,
		BillType:            bill.BillType,
		VacateDate:          bill.VacateDate,
		IssueDate:           bill.IssueDate,
		DueDate:             bill.DueDate,
		Rent:                queries.FloatFromPaise(bill.Rent),
		MaintenanceCharge:   queries.FloatFromPaise(bill.MaintenanceCharge),
		EBPrevReading:       bill.EBPrevReading,
		EBCurrReading:       bill.EBCurrReading,
		EBUnits:             bill.EBUnits,
		EBRate:              queries.FloatFromPaise(bill.EBRate),
		EBAmount:            queries.FloatFromPaise(bill.EBAmount),
		WaterMode:           bill.WaterMode,
		WaterPrevReading:    bill.WaterPrevReading,
		WaterCurrReading:    bill.WaterCurrReading,
		WaterUnits:          bill.WaterUnits,
		WaterRate:           queries.FloatFromPaise(bill.WaterRate),
		WaterAmount:         queries.FloatFromPaise(bill.WaterAmount),
		ExtraCharge:         queries.FloatFromPaise(bill.ExtraCharge),
		ExtraChargeNote:     bill.ExtraChargeNote,
		PreviousBalance:     queries.FloatFromPaise(bill.PreviousBalance),
		DiscountAmount:      queries.FloatFromPaise(bill.DiscountAmount),
		DepositAdjusted:     queries.FloatFromPaise(bill.DepositAdjusted),
		DepositRefund:       queries.FloatFromPaise(bill.DepositRefund),
		TotalAmount:         queries.FloatFromPaise(bill.TotalAmount),
		PaidAmount:          queries.FloatFromPaise(paidAmount),
		Status:              bill.Status,
		CarriedToBillID:     bill.CarriedToBillID,
		CarriedToBillNumber: bill.CarriedToBillNumber,
		Payments:            receiptPayments,
	}, printerWidth)

	if err := printer.SendToPrinter(validHost, validPort, printerWidth, receiptBytes); err != nil {
		log.Printf("print failed (%s:%s): %v", validHost, validPort, err)
		sendError(w, http.StatusBadGateway, "failed to send receipt to printer")
		return
	}

	sendJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (s *Server) handleTestPrinter(w http.ResponseWriter, r *http.Request) {
	host, _ := queries.GetSetting(s.GetDB(), "printer_host")
	port, _ := queries.GetSetting(s.GetDB(), "printer_port")
	paperWidth, _ := queries.GetSetting(s.GetDB(), "printer_paper_width")

	validHost, err := validatePrinterHost(host, true)
	if err != nil {
		sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	validPort, err := validatePrinterPort(port)
	if err != nil {
		sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	pw := 58
	if v, err := strconv.Atoi(paperWidth); err == nil && v == 80 {
		pw = 80
	}

	data := printer.BuildTestReceipt(pw)
	if err := printer.SendToPrinter(validHost, validPort, pw, data); err != nil {
		log.Printf("printer test failed (%s:%s): %v", validHost, validPort, err)
		sendError(w, http.StatusBadGateway, "failed to connect to printer")
		return
	}
	sendJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func isForbiddenPrinterIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
}

func validatePrinterHost(raw string, resolve bool) (string, error) {
	h := strings.TrimSpace(raw)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if h == "" {
		return "", fmt.Errorf("printer host not configured")
	}
	if strings.EqualFold(h, "localhost") || strings.HasSuffix(strings.ToLower(h), ".localhost") {
		return "", fmt.Errorf("invalid printer host: loopback hosts are not allowed")
	}
	if ip := net.ParseIP(h); ip != nil {
		if isForbiddenPrinterIP(ip) {
			return "", fmt.Errorf("invalid printer host: loopback or link-local IP is not allowed")
		}
		return h, nil
	}
	if resolve {
		ips, err := net.LookupIP(h)
		if err != nil || len(ips) == 0 {
			return "", fmt.Errorf("unable to resolve printer host")
		}
		for _, ip := range ips {
			if isForbiddenPrinterIP(ip) {
				return "", fmt.Errorf("invalid printer host: resolves to disallowed address")
			}
		}
	}
	return h, nil
}

func validatePrinterPort(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "9100", nil
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("invalid printer port")
	}
	return strconv.Itoa(n), nil
}

package queries

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"rentbill/internal/database"
)

// ErrDuplicateVacateBill is returned when a vacate settlement bill already exists for a tenant in a billing month.
var ErrDuplicateVacateBill = errors.New("vacate settlement bill already exists for this tenant and billing month")

// ValidateVacateDate ensures dateStr is a valid YYYY-MM-DD date.
func ValidateVacateDate(dateStr string) (time.Time, error) {
	s := strings.TrimSpace(dateStr)
	if len(s) != 10 {
		return time.Time{}, fmt.Errorf("vacate_date must be in YYYY-MM-DD format")
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid vacate_date: %w", err)
	}
	return t, nil
}

// ComputeProratedRent calculates pro-rated rent (in paise) for the vacate date's month.
// It uses the day of the month stayed out of the total days in that month.
func ComputeProratedRent(fullMonthlyRent int64, vacateTime time.Time) (prorated int64, daysStayed int, daysInMonth int) {
	y, m, d := vacateTime.Date()
	daysInMonth = time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	daysStayed = d
	if fullMonthlyRent <= 0 || daysInMonth <= 0 {
		return 0, daysStayed, daysInMonth
	}
	prorated = int64(math.Round(float64(fullMonthlyRent) * float64(daysStayed) / float64(daysInMonth)))
	return prorated, daysStayed, daysInMonth
}

// GetVacateBillPreview returns pre-calculated values for a tenant's vacate settlement bill without writing.
func GetVacateBillPreview(db *database.DB, tenantID int64, vacateDate string) (*database.VacateBillPreview, error) {
	if tenantID <= 0 {
		return nil, fmt.Errorf("tenant_id is required")
	}
	if strings.TrimSpace(vacateDate) == "" {
		vacateDate = time.Now().Format("2006-01-02")
	}
	vacTime, err := ValidateVacateDate(vacateDate)
	if err != nil {
		return nil, err
	}
	vacDateStr := vacTime.Format("2006-01-02")
	billingMonth := vacTime.Format("2006-01")

	t, err := GetTenantByID(db, tenantID)
	if err != nil {
		return nil, fmt.Errorf("tenant not found: %w", err)
	}

	var propertyName string
	var propDefaultRentFloat float64
	if t.PropertyID > 0 {
		if err := db.QueryRow(`SELECT name, default_rent FROM properties WHERE id = ?`, t.PropertyID).Scan(&propertyName, &propDefaultRentFloat); err != nil {
			propertyName = ""
		}
	}

	fullRent := t.Rent
	if fullRent <= 0 {
		fullRent = PaiseFromFloat(propDefaultRentFloat)
	}
	proratedRent, daysStayed, daysInMonth := ComputeProratedRent(fullRent, vacTime)

	cfg := loadUtilitySettings(db)
	ebRate := t.EBRate
	if ebRate <= 0 {
		ebRate = cfg.ebRate
	}
	waterMode := t.WaterMode
	if waterMode == "" {
		waterMode = cfg.waterMode
	}
	waterRate := t.WaterRate
	if waterRate <= 0 {
		waterRate = cfg.waterRate
	}
	waterFixed := t.WaterFixed
	if waterFixed <= 0 {
		waterFixed = cfg.waterFixed
	}
	waterAmount := int64(0)
	if waterMode == "fixed" {
		waterAmount = waterFixed
	}

	ebPrev, waterPrev := resolveTenantLastReadings(db, t.ID, t.EBLastReading, t.WaterLastReading)

	var billCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM bills WHERE tenant_id = ? AND deleted_at IS NULL`, t.ID).Scan(&billCount); err != nil {
		return nil, fmt.Errorf("count bills: %w", err)
	}
	var previousBalance int64
	if billCount == 0 {
		previousBalance = t.OpeningArrear
	} else {
		arrears, err := GetUnpaidArrearsByTenant(db, t.ID)
		if err != nil {
			return nil, fmt.Errorf("get arrears: %w", err)
		}
		previousBalance = arrears
	}

	var creditNoteAmount int64
	creditNotes, err := GetUnappliedCreditNotesForBill(db, t.ID, 0)
	if err != nil {
		return nil, fmt.Errorf("get credit notes: %w", err)
	}
	for _, cn := range creditNotes {
		creditNoteAmount += cn.Amount
	}

	hasMonthly, err := HasBillForMonth(db, t.ID, billingMonth)
	if err != nil {
		return nil, fmt.Errorf("check monthly bill: %w", err)
	}
	hasVacate, err := HasVacateBillForMonth(db, t.ID, billingMonth)
	if err != nil {
		return nil, fmt.Errorf("check vacate bill: %w", err)
	}

	grossDue := proratedRent + t.MaintenanceCharge + waterAmount + previousBalance
	afterCredit := grossDue - creditNoteAmount
	if afterCredit < 0 {
		afterCredit = 0
	}

	var depositAdjusted, depositRefund int64
	if t.SecurityDeposit > 0 {
		if t.SecurityDeposit >= afterCredit {
			depositAdjusted = afterCredit
			depositRefund = t.SecurityDeposit - afterCredit
		} else {
			depositAdjusted = t.SecurityDeposit
			depositRefund = 0
		}
	}
	netPayable := afterCredit - depositAdjusted

	return &database.VacateBillPreview{
		TenantID:          t.ID,
		TenantName:        t.Name,
		PropertyID:        t.PropertyID,
		PropertyName:      propertyName,
		MoveInDate:        t.MoveInDate,
		VacateDate:        vacDateStr,
		BillingMonth:      billingMonth,
		DaysInMonth:       daysInMonth,
		DaysStayed:        daysStayed,
		FullMonthlyRent:   fullRent,
		ProratedRent:      proratedRent,
		MaintenanceCharge: t.MaintenanceCharge,
		EBPrevReading:     ebPrev,
		EBRate:            ebRate,
		WaterMode:         waterMode,
		WaterPrevReading:  waterPrev,
		WaterRate:         waterRate,
		WaterFixed:        waterFixed,
		WaterAmount:       waterAmount,
		PreviousBalance:   previousBalance,
		CreditNoteAmount:  creditNoteAmount,
		SecurityDeposit:   t.SecurityDeposit,
		GrossDue:          grossDue,
		DepositAdjusted:   depositAdjusted,
		DepositRefund:     depositRefund,
		NetPayable:        netPayable,
		HasMonthlyBill:    hasMonthly,
		HasVacateBill:     hasVacate,
		IsActive:          t.IsActive,
	}, nil
}

// CreateVacateBill generates a final vacate settlement bill for a tenant, offsets security deposit
// (when requested), carries any unpaid prior bills, updates meter readings, records move_out_date,
// and optionally deactivates the tenant — all atomically in one transaction.
func CreateVacateBill(db *database.DB, tenantID int64, req database.VacateBillRequest) (*database.Bill, *database.Tenant, error) {
	if tenantID <= 0 {
		return nil, nil, fmt.Errorf("tenant_id is required")
	}
	if req.Rent < 0 || req.DiscountAmount < 0 {
		return nil, nil, fmt.Errorf("rent and discount cannot be negative")
	}
	if strings.TrimSpace(req.VacateDate) == "" {
		req.VacateDate = time.Now().Format("2006-01-02")
	}
	vacTime, err := ValidateVacateDate(req.VacateDate)
	if err != nil {
		return nil, nil, err
	}
	vacDateStr := vacTime.Format("2006-01-02")

	billingMonth := strings.TrimSpace(req.BillingMonth)
	if billingMonth == "" {
		billingMonth = vacTime.Format("2006-01")
	}
	if err := ValidateBillingMonth(billingMonth); err != nil {
		return nil, nil, err
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	alreadyVacate, err := HasVacateBillForMonth(tx, tenantID, billingMonth)
	if err != nil {
		return nil, nil, fmt.Errorf("check existing vacate bill: %w", err)
	}
	if alreadyVacate {
		return nil, nil, ErrDuplicateVacateBill
	}

	var pID sql.NullInt64
	var tEBRateFloat, tWaterRateFloat, tDepositFloat, tOpeningFloat float64
	var tWaterMode sql.NullString
	var tEBLast, tWaterLast float64
	err = tx.QueryRow(`
		SELECT property_id, COALESCE(eb_rate, 0), COALESCE(eb_last_reading, 0),
			water_mode, COALESCE(water_rate, 0), COALESCE(water_last_reading, 0),
			COALESCE(security_deposit, 0), COALESCE(opening_arrear, 0)
		FROM tenants WHERE id = ?`, tenantID).
		Scan(&pID, &tEBRateFloat, &tEBLast, &tWaterMode, &tWaterRateFloat, &tWaterLast, &tDepositFloat, &tOpeningFloat)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil, fmt.Errorf("tenant not found: %w", sql.ErrNoRows)
		}
		return nil, nil, fmt.Errorf("load tenant: %w", err)
	}
	if !pID.Valid || pID.Int64 <= 0 {
		return nil, nil, fmt.Errorf("property_id is required")
	}
	propertyID := pID.Int64
	tEBRate := PaiseFromFloat(tEBRateFloat)
	tWaterRate := PaiseFromFloat(tWaterRateFloat)
	tenantDeposit := PaiseFromFloat(tDepositFloat)
	openingArrear := PaiseFromFloat(tOpeningFloat)

	cfg := loadUtilitySettings(tx)
	defEBRate := cfg.ebRate
	if tEBRate > 0 {
		defEBRate = tEBRate
	}
	defWaterMode := cfg.waterMode
	if tWaterMode.Valid && tWaterMode.String != "" {
		defWaterMode = tWaterMode.String
	}
	defWaterRate := cfg.waterRate
	if tWaterRate > 0 {
		defWaterRate = tWaterRate
	}

	lastEB, lastWater := resolveTenantLastReadings(tx, tenantID, tEBLast, tWaterLast)
	util := req.UtilityCharges
	if util.EBPrevReading == 0 && (util.EBCurrReading > 0 || lastEB > 0) {
		util.EBPrevReading = lastEB
	}
	if util.WaterMode == "" {
		util.WaterMode = defWaterMode
	}
	if util.WaterMode == "unit" && util.WaterPrevReading == 0 && (util.WaterCurrReading > 0 || lastWater > 0) {
		util.WaterPrevReading = lastWater
	}

	normUtil, err := NormalizeUtilityCharges(util, defEBRate, defWaterMode, defWaterRate)
	if err != nil {
		return nil, nil, err
	}

	var billCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM bills WHERE tenant_id = ? AND deleted_at IS NULL`, tenantID).Scan(&billCount); err != nil {
		return nil, nil, fmt.Errorf("count prior bills: %w", err)
	}

	var previousBalance int64
	var priorBillIDs []int64
	if billCount == 0 {
		previousBalance = openingArrear
	} else {
		rows, err := tx.Query(`
			SELECT id, (total_amount - paid_amount)
			FROM bills
			WHERE tenant_id = ? AND deleted_at IS NULL AND carried_to_bill_id IS NULL AND total_amount > paid_amount`,
			tenantID)
		if err != nil {
			return nil, nil, fmt.Errorf("get unpaid bills: %w", err)
		}
		for rows.Next() {
			var pid int64
			var unpaid float64
			if err := rows.Scan(&pid, &unpaid); err != nil {
				rows.Close()
				return nil, nil, fmt.Errorf("scan unpaid bill: %w", err)
			}
			previousBalance += PaiseFromFloat(unpaid)
			priorBillIDs = append(priorBillIDs, pid)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}

	issueDate := time.Now().Format("2006-01-02")
	dueDate := strings.TrimSpace(req.DueDate)
	if dueDate == "" {
		dueDate = vacDateStr
	}

	grossTotal := req.Rent + normUtil.MaintenanceCharge + normUtil.EBAmount + normUtil.WaterAmount + normUtil.ExtraCharge + previousBalance - req.DiscountAmount
	if grossTotal < 0 {
		grossTotal = 0
	}

	billNumber := generateVacateBillNumberInTx(tx, billingMonth)
	now := database.Now()
	waterMode := normUtil.WaterMode
	if waterMode == "" {
		waterMode = "fixed"
	}

	res, err := tx.Exec(`
		INSERT INTO bills (
			bill_number, tenant_id, property_id, billing_month, bill_type, vacate_date, issue_date, due_date,
			rent, maintenance_charge,
			eb_prev_reading, eb_curr_reading, eb_units, eb_rate, eb_amount,
			water_mode, water_prev_reading, water_curr_reading, water_units, water_rate, water_amount,
			extra_charge, extra_charge_note,
			previous_balance, discount_amount, deposit_adjusted, deposit_refund, total_amount, paid_amount,
			status, notes, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, 'VACATE', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, 0, 'DRAFT', ?, ?, ?)`,
		billNumber, tenantID, propertyID, billingMonth, vacDateStr, issueDate, dueDate,
		FloatFromPaise(req.Rent), FloatFromPaise(normUtil.MaintenanceCharge),
		normUtil.EBPrevReading, normUtil.EBCurrReading, normUtil.EBUnits, FloatFromPaise(normUtil.EBRate), FloatFromPaise(normUtil.EBAmount),
		waterMode, normUtil.WaterPrevReading, normUtil.WaterCurrReading, normUtil.WaterUnits, FloatFromPaise(normUtil.WaterRate), FloatFromPaise(normUtil.WaterAmount),
		FloatFromPaise(normUtil.ExtraCharge), strings.TrimSpace(normUtil.ExtraChargeNote),
		FloatFromPaise(previousBalance), FloatFromPaise(req.DiscountAmount), FloatFromPaise(grossTotal),
		strings.TrimSpace(req.Notes), now, now,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("insert vacate bill: %w", err)
	}
	billID, err := res.LastInsertId()
	if err != nil {
		return nil, nil, fmt.Errorf("get last insert id: %w", err)
	}

	// Apply eligible unapplied credit notes first.
	creditApplied, err := ApplyCreditNotesToBill(tx, tenantID, billID)
	if err != nil {
		return nil, nil, fmt.Errorf("apply credit notes: %w", err)
	}
	afterCredit := grossTotal - creditApplied
	if afterCredit < 0 {
		afterCredit = 0
	}

	// Offset security deposit against remaining dues.
	var depositAdjusted, depositRefund int64
	if req.ApplyDeposit && tenantDeposit > 0 {
		if tenantDeposit >= afterCredit {
			depositAdjusted = afterCredit
			depositRefund = tenantDeposit - afterCredit
		} else {
			depositAdjusted = tenantDeposit
			depositRefund = 0
		}
	}

	finalTotal := afterCredit - depositAdjusted
	if _, err := tx.Exec(`
		UPDATE bills
		SET deposit_adjusted = ?, deposit_refund = ?, total_amount = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		FloatFromPaise(depositAdjusted), FloatFromPaise(depositRefund), FloatFromPaise(finalTotal), now, billID,
	); err != nil {
		return nil, nil, fmt.Errorf("update vacate bill settlement: %w", err)
	}
	if err := recalcBillStatusInTx(tx, billID); err != nil {
		return nil, nil, fmt.Errorf("recalc vacate bill status: %w", err)
	}

	for _, pid := range priorBillIDs {
		if _, err := tx.Exec(`UPDATE bills SET carried_to_bill_id = ?, updated_at = ? WHERE id = ?`, billID, now, pid); err != nil {
			return nil, nil, fmt.Errorf("mark bill %d carried: %w", pid, err)
		}
	}

	if err := updateTenantReadingsInTx(tx, tenantID, normUtil); err != nil {
		return nil, nil, err
	}

	if req.DeactivateTenant {
		if _, err := tx.Exec(`UPDATE tenants SET move_out_date = ?, is_active = 0 WHERE id = ?`, vacDateStr, tenantID); err != nil {
			return nil, nil, fmt.Errorf("deactivate tenant: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE tenants SET move_out_date = ? WHERE id = ?`, vacDateStr, tenantID); err != nil {
			return nil, nil, fmt.Errorf("update tenant move_out_date: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit tx: %w", err)
	}

	bill, err := GetBillByID(db, billID)
	if err != nil {
		return nil, nil, err
	}
	tenant, err := GetTenantByID(db, tenantID)
	if err != nil {
		return nil, nil, err
	}
	return bill, tenant, nil
}

func generateVacateBillNumberInTx(dbtx dbTx, billingMonth string) string {
	ym := time.Now().UTC().Format("200601")
	if len(billingMonth) == 7 && billingMonth[4] == '-' {
		ym = billingMonth[:4] + billingMonth[5:7]
	}
	prefix := "VS-" + ym + "-"
	var lastNum int
	err := dbtx.QueryRow(`
		SELECT COALESCE(MAX(CAST(SUBSTR(bill_number, 11) AS INTEGER)), 0)
		FROM bills WHERE bill_number LIKE ?`, prefix+"%").Scan(&lastNum)
	if err != nil {
		log.Printf("warn: generate vacate bill number: %v", err)
		return prefix + "0001"
	}
	return fmt.Sprintf("%s%04d", prefix, lastNum+1)
}

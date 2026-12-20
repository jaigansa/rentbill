package queries

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"rentbill/internal/database"
)

// ErrDuplicateBill is returned when a bill already exists for a tenant in a billing month.
var ErrDuplicateBill = errors.New("bill already exists for this tenant and billing month")

// ErrBillHasPayments is returned when attempting to delete a bill that has active payments.
var ErrBillHasPayments = errors.New("cannot delete bill with recorded payments; delete payments first")

const billSelectCols = `
	b.id, b.bill_number, b.tenant_id, COALESCE(t.name, ''), b.property_id, COALESCE(p.name, ''),
	b.billing_month, COALESCE(b.bill_type, 'MONTHLY'), COALESCE(b.vacate_date, ''), b.issue_date, b.due_date, b.rent, COALESCE(b.maintenance_charge, 0),
	b.eb_prev_reading, b.eb_curr_reading, b.eb_units, b.eb_rate, b.eb_amount,
	b.water_mode, b.water_prev_reading, b.water_curr_reading, b.water_units, b.water_rate, b.water_amount,
	COALESCE(b.extra_charge, 0), COALESCE(b.extra_charge_note, ''),
	b.previous_balance, b.discount_amount, COALESCE(b.deposit_adjusted, 0), COALESCE(b.deposit_refund, 0), b.total_amount, b.paid_amount, b.status, b.notes,
	b.carried_to_bill_id, COALESCE(cb.bill_number, ''),
	COALESCE(CASE WHEN cb.id IS NOT NULL AND (cb.total_amount <= 0 OR cb.paid_amount >= cb.total_amount) THEN 1 ELSE 0 END, 0),
	b.created_at, b.updated_at, b.deleted_at`

// dbTx is an interface satisfied by both *sql.DB and *sql.Tx.
type dbTx interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
	Query(query string, args ...interface{}) (*sql.Rows, error)
	QueryRow(query string, args ...interface{}) *sql.Row
}

func roundINR(v float64) float64 {
	return math.Round(v*100) / 100
}

// paiseFromFloat converts a rupee float to integer paise.
func PaiseFromFloat(v float64) int64 {
	return int64(math.Round(v * 100))
}

// floatFromPaise converts integer paise to a rupee float for storage in SQLite REAL columns.
func FloatFromPaise(p int64) float64 {
	return float64(p) / 100
}

// ValidateBillingMonth ensures billingMonth is in YYYY-MM format.
func ValidateBillingMonth(month string) error {
	if len(month) != 7 || month[4] != '-' {
		return fmt.Errorf("billing_month must be in YYYY-MM format")
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		return fmt.Errorf("invalid billing_month: %w", err)
	}
	return nil
}

type utilitySettings struct {
	ebRate     int64 // paise per unit
	waterMode  string
	waterFixed int64 // paise
	waterRate  int64 // paise per unit
}

func loadUtilitySettings(dbtx dbTx) utilitySettings {
	cfg := utilitySettings{waterMode: "fixed"}
	getIntSetting := func(key string) int64 {
		var val string
		if err := dbtx.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&val); err == nil && val != "" {
			if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && f >= 0 {
				return PaiseFromFloat(f)
			}
		}
		return 0
	}
	cfg.ebRate = getIntSetting("default_eb_rate")
	cfg.waterFixed = getIntSetting("default_water_fixed")
	cfg.waterRate = getIntSetting("default_water_rate")
	var wm string
	if err := dbtx.QueryRow(`SELECT value FROM app_settings WHERE key = 'default_water_mode'`).Scan(&wm); err == nil {
		wm = strings.ToLower(strings.TrimSpace(wm))
		if wm == "unit" || wm == "fixed" {
			cfg.waterMode = wm
		}
	}
	return cfg
}

// NormalizeUtilityCharges validates and computes EB & Water units and amounts.
// All monetary fields are stored as integer paise.
func NormalizeUtilityCharges(u database.UtilityCharges, defaultEBRate int64, defaultWaterMode string, defaultWaterRate int64) (database.UtilityCharges, error) {
	if u.MaintenanceCharge < 0 {
		return u, fmt.Errorf("maintenance charge cannot be negative")
	}
	if u.ExtraCharge < 0 {
		return u, fmt.Errorf("extra charge cannot be negative")
	}
	u.ExtraChargeNote = strings.TrimSpace(u.ExtraChargeNote)
	if u.EBPrevReading < 0 || u.EBCurrReading < 0 || u.EBUnits < 0 || u.EBRate < 0 || u.EBAmount < 0 {
		return u, fmt.Errorf("EB readings, units, rate, and amount cannot be negative")
	}
	if u.WaterPrevReading < 0 || u.WaterCurrReading < 0 || u.WaterUnits < 0 || u.WaterRate < 0 || u.WaterAmount < 0 {
		return u, fmt.Errorf("water readings, units, rate, and amount cannot be negative")
	}

	if u.EBRate == 0 {
		u.EBRate = defaultEBRate
	}
	if u.EBCurrReading > 0 || u.EBPrevReading > 0 {
		if u.EBCurrReading > 0 && u.EBCurrReading < u.EBPrevReading {
			return u, fmt.Errorf("EB current reading (%.2f) cannot be less than previous reading (%.2f)", u.EBCurrReading, u.EBPrevReading)
		}
		if u.EBCurrReading >= u.EBPrevReading && u.EBCurrReading > 0 {
			u.EBUnits = math.Round((u.EBCurrReading-u.EBPrevReading)*100) / 100
		}
	}
	if u.EBUnits > 0 && u.EBRate > 0 {
		u.EBAmount = int64(math.Round(u.EBUnits * float64(u.EBRate)))
	} else {
		u.EBUnits = math.Round(u.EBUnits*100) / 100
	}
	u.EBPrevReading = math.Round(u.EBPrevReading*100) / 100
	u.EBCurrReading = math.Round(u.EBCurrReading*100) / 100

	wm := strings.ToLower(strings.TrimSpace(u.WaterMode))
	if wm == "" {
		wm = strings.ToLower(strings.TrimSpace(defaultWaterMode))
	}
	if wm == "" {
		wm = "fixed"
	}
	if wm != "fixed" && wm != "unit" {
		return u, fmt.Errorf("water_mode must be 'fixed' or 'unit'")
	}
	u.WaterMode = wm

	if wm == "unit" {
		if u.WaterRate == 0 {
			u.WaterRate = defaultWaterRate
		}
		if u.WaterCurrReading > 0 || u.WaterPrevReading > 0 {
			if u.WaterCurrReading > 0 && u.WaterCurrReading < u.WaterPrevReading {
				return u, fmt.Errorf("water current reading (%.2f) cannot be less than previous reading (%.2f)", u.WaterCurrReading, u.WaterPrevReading)
			}
			if u.WaterCurrReading >= u.WaterPrevReading && u.WaterCurrReading > 0 {
				u.WaterUnits = math.Round((u.WaterCurrReading-u.WaterPrevReading)*100) / 100
			}
		}
		if u.WaterUnits > 0 && u.WaterRate > 0 {
			u.WaterAmount = int64(math.Round(u.WaterUnits * float64(u.WaterRate)))
		} else {
			u.WaterUnits = math.Round(u.WaterUnits*100) / 100
		}
		u.WaterPrevReading = math.Round(u.WaterPrevReading*100) / 100
		u.WaterCurrReading = math.Round(u.WaterCurrReading*100) / 100
	} else {
		u.WaterPrevReading = 0
		u.WaterCurrReading = 0
		u.WaterUnits = 0
		u.WaterRate = 0
	}

	return u, nil
}

// CreateBill inserts a new rent bill without extra utility charges.
func CreateBill(db *database.DB, tenantID, propertyID int64, billingMonth, issueDate, dueDate string, rent, previousBalance, discountAmount int64, notes string) (*database.Bill, error) {
	return CreateBillWithUtilities(db, tenantID, propertyID, billingMonth, issueDate, dueDate, rent, previousBalance, discountAmount, notes, database.UtilityCharges{})
}

// CreateBillWithUtilities inserts a new bill with EB and water charges.
// total_amount = rent + eb_amount + water_amount + previous_balance - discount_amount (all in paise).
func CreateBillWithUtilities(db *database.DB, tenantID, propertyID int64, billingMonth, issueDate, dueDate string, rent, previousBalance, discountAmount int64, notes string, util database.UtilityCharges) (*database.Bill, error) {
	if tenantID <= 0 {
		return nil, fmt.Errorf("tenant_id is required")
	}
	if err := ValidateBillingMonth(billingMonth); err != nil {
		return nil, err
	}
	if rent < 0 || discountAmount < 0 {
		return nil, fmt.Errorf("rent and discount cannot be negative")
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	already, err := HasBillForMonth(tx, tenantID, billingMonth)
	if err != nil {
		return nil, fmt.Errorf("check existing bill: %w", err)
	}
	if already {
		return nil, ErrDuplicateBill
	}

	var pID sql.NullInt64
	var tEBRate, tWaterRate int64
	var tWaterMode sql.NullString
	if err := tx.QueryRow(`SELECT property_id, eb_rate, water_mode, water_rate FROM tenants WHERE id = ?`, tenantID).
		Scan(&pID, &tEBRate, &tWaterMode, &tWaterRate); err != nil {
		return nil, fmt.Errorf("tenant not found: %w", err)
	}
	if propertyID <= 0 {
		if !pID.Valid || pID.Int64 <= 0 {
			return nil, fmt.Errorf("property_id is required")
		}
		propertyID = pID.Int64
	}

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

	normUtil, err := NormalizeUtilityCharges(util, defEBRate, defWaterMode, defWaterRate)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(issueDate) == "" {
		issueDate = time.Now().Format("2006-01-02")
	}
	if strings.TrimSpace(dueDate) == "" {
		dueDate = computeDueDate(tx, issueDate)
	}

	var priorBillIDs []int64
	if previousBalance > 0 {
		rows, err := tx.Query(`
			SELECT id FROM bills
			WHERE tenant_id = ? AND deleted_at IS NULL AND carried_to_bill_id IS NULL
				AND total_amount > paid_amount AND billing_month < ?`,
			tenantID, billingMonth)
		if err != nil {
			return nil, fmt.Errorf("find prior unpaid bills: %w", err)
		}
		for rows.Next() {
			var pid int64
			if err := rows.Scan(&pid); err != nil {
				rows.Close()
				return nil, err
			}
			priorBillIDs = append(priorBillIDs, pid)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	bill, err := CreateBillInTx(tx, tenantID, propertyID, billingMonth, issueDate, dueDate, rent, previousBalance, discountAmount, notes, normUtil)
	if err != nil {
		return nil, err
	}

	now := database.Now()
	for _, pid := range priorBillIDs {
		if _, err := tx.Exec(`UPDATE bills SET carried_to_bill_id = ?, updated_at = ? WHERE id = ?`, bill.ID, now, pid); err != nil {
			return nil, fmt.Errorf("mark prior bill %d carried: %w", pid, err)
		}
	}

	if err := updateTenantReadingsInTx(tx, tenantID, normUtil); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	return GetBillByID(db, bill.ID)
}

func updateTenantReadingsInTx(dbtx dbTx, tenantID int64, u database.UtilityCharges) error {
	if u.EBCurrReading > 0 {
		if _, err := dbtx.Exec(`UPDATE tenants SET eb_last_reading = ? WHERE id = ?`, u.EBCurrReading, tenantID); err != nil {
			return err
		}
	}
	if u.WaterMode == "unit" && u.WaterCurrReading > 0 {
		if _, err := dbtx.Exec(`UPDATE tenants SET water_last_reading = ? WHERE id = ?`, u.WaterCurrReading, tenantID); err != nil {
			return err
		}
	}
	return nil
}

// GetAllBills returns all non-deleted bills, optionally filtered by month,
// with optional limit/offset pagination.
func GetAllBills(db *database.DB, billingMonth string, limit, offset int) ([]*database.Bill, error) {
	args := []interface{}{billingMonth, billingMonth}
	query := `SELECT ` + billSelectCols + `
		FROM bills b
		LEFT JOIN tenants t ON b.tenant_id = t.id
		LEFT JOIN properties p ON b.property_id = p.id
		LEFT JOIN bills cb ON b.carried_to_bill_id = cb.id AND cb.deleted_at IS NULL
		WHERE b.deleted_at IS NULL
			AND (? = '' OR b.billing_month = ?)
		ORDER BY b.billing_month DESC, b.created_at DESC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	if offset > 0 {
		query += ` OFFSET ?`
		args = append(args, offset)
	}

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bills := make([]*database.Bill, 0)
	for rows.Next() {
		b, err := scanBill(rows)
		if err != nil {
			return nil, err
		}
		bills = append(bills, b)
	}
	return bills, rows.Err()
}

// CountAllBills returns the total count of non-deleted bills, optionally filtered by month.
func CountAllBills(db *database.DB, billingMonth string) (int, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM bills b
		WHERE b.deleted_at IS NULL AND (? = '' OR b.billing_month = ?)`,
		billingMonth, billingMonth).Scan(&count)
	return count, err
}

// GetBillByID returns a single bill by ID.
func GetBillByID(db *database.DB, id int64) (*database.Bill, error) {
	row := db.QueryRow(`SELECT `+billSelectCols+`
		FROM bills b
		LEFT JOIN tenants t ON b.tenant_id = t.id
		LEFT JOIN properties p ON b.property_id = p.id
		LEFT JOIN bills cb ON b.carried_to_bill_id = cb.id AND cb.deleted_at IS NULL
		WHERE b.id = ? AND b.deleted_at IS NULL`, id)
	return scanBillRow(row)
}

// GetBillsByTenant returns all bills for a tenant.
func GetBillsByTenant(dbtx dbTx, tenantID int64) ([]*database.Bill, error) {
	rows, err := dbtx.Query(`SELECT `+billSelectCols+`
		FROM bills b
		LEFT JOIN tenants t ON b.tenant_id = t.id
		LEFT JOIN properties p ON b.property_id = p.id
		LEFT JOIN bills cb ON b.carried_to_bill_id = cb.id AND cb.deleted_at IS NULL
		WHERE b.tenant_id = ? AND b.deleted_at IS NULL
		ORDER BY b.billing_month DESC, b.created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bills := make([]*database.Bill, 0)
	for rows.Next() {
		b, err := scanBill(rows)
		if err != nil {
			return nil, err
		}
		bills = append(bills, b)
	}
	return bills, rows.Err()
}

// GetUnpaidArrearsByTenant sums (total_amount - paid_amount) for non-deleted, non-carried unpaid bills.
func GetUnpaidArrearsByTenant(dbtx dbTx, tenantID int64) (int64, error) {
	var total float64
	err := dbtx.QueryRow(`
		SELECT COALESCE(SUM(total_amount - paid_amount), 0)
		FROM bills
		WHERE tenant_id = ? AND deleted_at IS NULL AND carried_to_bill_id IS NULL AND total_amount > paid_amount`,
		tenantID).Scan(&total)
	return PaiseFromFloat(total), err
}

// HasBillForMonth checks if a monthly bill already exists for a tenant in a given month.
func HasBillForMonth(dbtx dbTx, tenantID int64, billingMonth string) (bool, error) {
	var count int
	err := dbtx.QueryRow(`
		SELECT COUNT(*) FROM bills
		WHERE tenant_id = ? AND billing_month = ? AND COALESCE(bill_type, 'MONTHLY') = 'MONTHLY' AND deleted_at IS NULL`,
		tenantID, billingMonth).Scan(&count)
	return count > 0, err
}

// HasVacateBillForMonth checks if a vacate settlement bill already exists for a tenant in a given month.
func HasVacateBillForMonth(dbtx dbTx, tenantID int64, billingMonth string) (bool, error) {
	var count int
	err := dbtx.QueryRow(`
		SELECT COUNT(*) FROM bills
		WHERE tenant_id = ? AND billing_month = ? AND bill_type = 'VACATE' AND deleted_at IS NULL`,
		tenantID, billingMonth).Scan(&count)
	return count > 0, err
}

// UpdateBill updates bill fields (including EB & water) and recalculates total_amount, status, and carry chain.
func UpdateBill(db *database.DB, id int64, rent, previousBalance, discountAmount int64, dueDate, notes string, util database.UtilityCharges) (*database.Bill, error) {
	if rent < 0 || discountAmount < 0 {
		return nil, fmt.Errorf("rent and discount cannot be negative")
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var tenantID int64
	var depositAdjFloat float64
	if err := tx.QueryRow(`SELECT tenant_id, COALESCE(deposit_adjusted, 0) FROM bills WHERE id = ? AND deleted_at IS NULL`, id).Scan(&tenantID, &depositAdjFloat); err != nil {
		return nil, err
	}
	depositAdjusted := PaiseFromFloat(depositAdjFloat)

	normUtil, err := NormalizeUtilityCharges(util, util.EBRate, util.WaterMode, util.WaterRate)
	if err != nil {
		return nil, err
	}

	totalAmount := rent + normUtil.MaintenanceCharge + normUtil.EBAmount + normUtil.WaterAmount + normUtil.ExtraCharge + previousBalance - discountAmount - depositAdjusted
	if totalAmount < 0 {
		totalAmount = 0
	}

	now := database.Now()
	_, err = tx.Exec(`
		UPDATE bills
		SET rent = ?, maintenance_charge = ?,
			eb_prev_reading = ?, eb_curr_reading = ?, eb_units = ?, eb_rate = ?, eb_amount = ?,
			water_mode = ?, water_prev_reading = ?, water_curr_reading = ?, water_units = ?, water_rate = ?, water_amount = ?,
			extra_charge = ?, extra_charge_note = ?,
			previous_balance = ?, discount_amount = ?, total_amount = ?,
			due_date = ?, notes = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		FloatFromPaise(rent), FloatFromPaise(normUtil.MaintenanceCharge),
		normUtil.EBPrevReading, normUtil.EBCurrReading, normUtil.EBUnits, FloatFromPaise(normUtil.EBRate), FloatFromPaise(normUtil.EBAmount),
		normUtil.WaterMode, normUtil.WaterPrevReading, normUtil.WaterCurrReading, normUtil.WaterUnits, FloatFromPaise(normUtil.WaterRate), FloatFromPaise(normUtil.WaterAmount),
		FloatFromPaise(normUtil.ExtraCharge), normUtil.ExtraChargeNote,
		FloatFromPaise(previousBalance), FloatFromPaise(discountAmount), FloatFromPaise(totalAmount),
		strings.TrimSpace(dueDate), strings.TrimSpace(notes), now, id,
	)
	if err != nil {
		return nil, fmt.Errorf("update bill: %w", err)
	}

	if err := updateTenantReadingsInTx(tx, tenantID, normUtil); err != nil {
		return nil, err
	}
	if err := recalcBillStatusInTx(tx, id); err != nil {
		return nil, fmt.Errorf("recalc status: %w", err)
	}
	if err := recalcCarryChainInTx(tx, id); err != nil {
		return nil, fmt.Errorf("recalc carry chain: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	return GetBillByID(db, id)
}

// MarkBillSent marks a DRAFT bill as SENT (when shared with tenant).
func MarkBillSent(db *database.DB, id int64) (*database.Bill, error) {
	res, err := db.Exec(`
		UPDATE bills SET status = 'SENT', updated_at = ?
		WHERE id = ? AND deleted_at IS NULL AND status = 'DRAFT'`,
		database.Now(), id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		if _, err := GetBillByID(db, id); err != nil {
			return nil, err
		}
	}
	return GetBillByID(db, id)
}

// DeleteBill soft-deletes a bill (sets deleted_at) and unlinks any prior carried bills.
func DeleteBill(db *database.DB, id int64) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var tenantID int64
	var billType, vacateDate string
	if err := tx.QueryRow(`SELECT tenant_id, COALESCE(bill_type, 'MONTHLY'), COALESCE(vacate_date, '') FROM bills WHERE id = ? AND deleted_at IS NULL`, id).Scan(&tenantID, &billType, &vacateDate); err != nil {
		if err == sql.ErrNoRows {
			return sql.ErrNoRows
		}
		return err
	}

	var payCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM payments WHERE bill_id = ? AND deleted_at IS NULL`, id).Scan(&payCount); err != nil {
		return err
	}
	if payCount > 0 {
		return ErrBillHasPayments
	}

	now := database.Now()
	if _, err := tx.Exec(`UPDATE bills SET deleted_at = ?, updated_at = ? WHERE id = ?`, now, now, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE bills SET carried_to_bill_id = NULL, updated_at = ? WHERE carried_to_bill_id = ?`, now, id); err != nil {
		return err
	}
	if billType == "VACATE" && vacateDate != "" {
		if _, err := tx.Exec(`UPDATE tenants SET move_out_date = '' WHERE id = ? AND move_out_date = ?`, tenantID, vacateDate); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func recalcBillStatusInTx(dbtx dbTx, billID int64) error {
	var totalAmountFloat, paidAmountFloat float64
	var dueDate, currentStatus string
	err := dbtx.QueryRow(
		`SELECT total_amount, paid_amount, due_date, status FROM bills WHERE id = ? AND deleted_at IS NULL`,
		billID,
	).Scan(&totalAmountFloat, &paidAmountFloat, &dueDate, &currentStatus)
	if err != nil {
		return err
	}

	totalAmount := PaiseFromFloat(totalAmountFloat)
	paidAmount := PaiseFromFloat(paidAmountFloat)

	status := determineStatus(totalAmount, paidAmount, dueDate, currentStatus)

	_, err = dbtx.Exec(
		`UPDATE bills SET status = ?, updated_at = ? WHERE id = ?`,
		status, database.Now(), billID,
	)
	return err
}

func recalcCarryChainInTx(dbtx dbTx, billID int64) error {
	visited := map[int64]bool{billID: true}
	currID := billID

	for {
		var carriedTo sql.NullInt64
		err := dbtx.QueryRow(`SELECT carried_to_bill_id FROM bills WHERE id = ? AND deleted_at IS NULL`, currID).Scan(&carriedTo)
		if err != nil || !carriedTo.Valid || carriedTo.Int64 <= 0 {
			return nil
		}
		nextID := carriedTo.Int64
		if visited[nextID] {
			return nil
		}
		visited[nextID] = true

		var newPrevFloat float64
		err = dbtx.QueryRow(`
			SELECT COALESCE(SUM(total_amount - paid_amount), 0)
			FROM bills
			WHERE carried_to_bill_id = ? AND deleted_at IS NULL`, nextID).Scan(&newPrevFloat)
		if err != nil {
			return err
		}
		newPrev := PaiseFromFloat(newPrevFloat)

		var rentFloat, maintFloat, ebAmtFloat, waterAmtFloat, extraAmtFloat, discFloat, depAdjFloat float64
		err = dbtx.QueryRow(`
			SELECT rent, COALESCE(maintenance_charge, 0), eb_amount, water_amount, COALESCE(extra_charge, 0), discount_amount, COALESCE(deposit_adjusted, 0)
			FROM bills WHERE id = ? AND deleted_at IS NULL`, nextID).
			Scan(&rentFloat, &maintFloat, &ebAmtFloat, &waterAmtFloat, &extraAmtFloat, &discFloat, &depAdjFloat)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil
			}
			return err
		}
		rent := PaiseFromFloat(rentFloat)
		maint := PaiseFromFloat(maintFloat)
		ebAmt := PaiseFromFloat(ebAmtFloat)
		waterAmt := PaiseFromFloat(waterAmtFloat)
		extraAmt := PaiseFromFloat(extraAmtFloat)
		disc := PaiseFromFloat(discFloat)
		depAdj := PaiseFromFloat(depAdjFloat)

		newTotal := rent + maint + ebAmt + waterAmt + extraAmt + newPrev - disc - depAdj
		if newTotal < 0 {
			newTotal = 0
		}
		if _, err := dbtx.Exec(`
			UPDATE bills SET previous_balance = ?, total_amount = ?, updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			FloatFromPaise(newPrev), FloatFromPaise(newTotal), database.Now(), nextID); err != nil {
			return err
		}
		if err := recalcBillStatusInTx(dbtx, nextID); err != nil {
			return err
		}
		currID = nextID
	}
}

func determineStatus(totalAmount, paidAmount int64, dueDate, currentStatus string) string {
	if totalAmount <= 0 || paidAmount >= totalAmount {
		return "PAID"
	}
	if paidAmount > 0 {
		return "PARTIAL"
	}
	if isOverdue(dueDate) {
		return "OVERDUE"
	}
	if currentStatus == "SENT" {
		return "SENT"
	}
	return "DRAFT"
}

func isOverdue(dueDate string) bool {
	if dueDate == "" {
		return false
	}
	due := dueDate
	if len(due) > 10 {
		if t, err := time.Parse(time.RFC3339, dueDate); err == nil {
			due = t.Format("2006-01-02")
		} else {
			due = due[:10]
		}
	}
	if _, err := time.Parse("2006-01-02", due); err != nil {
		return false
	}
	today := time.Now().Format("2006-01-02")
	return due < today
}

// RecordPayment records a payment against a bill, updates paid_amount, and recalculates status.
func RecordPayment(db *database.DB, billID int64, amount int64, paymentDate, paymentMethod, referenceNo, notes string) (*database.Payment, error) {
	return RecordPaymentWithExtra(db, billID, amount, paymentDate, paymentMethod, referenceNo, notes, 0, "")
}

// RecordPaymentWithExtra records a payment and optionally adds a late fee / extra charge to the bill in one transaction.
func RecordPaymentWithExtra(db *database.DB, billID int64, amount int64, paymentDate, paymentMethod, referenceNo, notes string, extraCharge int64, extraChargeNote string) (*database.Payment, error) {
	if billID <= 0 {
		return nil, fmt.Errorf("bill_id is required")
	}
	if amount <= 0 {
		return nil, fmt.Errorf("payment amount must be positive")
	}
	if extraCharge < 0 {
		return nil, fmt.Errorf("extra charge cannot be negative")
	}
	if strings.TrimSpace(paymentDate) == "" {
		paymentDate = time.Now().Format("2006-01-02")
	}
	if strings.TrimSpace(paymentMethod) == "" {
		paymentMethod = "Cash"
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var existingExtraNote string
	err = tx.QueryRow(`SELECT COALESCE(extra_charge_note, '') FROM bills WHERE id = ? AND deleted_at IS NULL`, billID).Scan(&existingExtraNote)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("bill not found: %w", sql.ErrNoRows)
		}
		return nil, err
	}

	now := database.Now()
	extraNote := strings.TrimSpace(extraChargeNote)

	if extraCharge > 0 {
		mergedNote := strings.TrimSpace(existingExtraNote)
		if extraNote != "" {
			if mergedNote == "" {
				mergedNote = extraNote
			} else if !strings.EqualFold(mergedNote, extraNote) {
				mergedNote = mergedNote + "; " + extraNote
			}
		}
		if _, err := tx.Exec(`
			UPDATE bills
			SET extra_charge = ROUND(COALESCE(extra_charge, 0) + ?, 2),
				extra_charge_note = ?,
				total_amount = ROUND(total_amount + ?, 2),
				updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			FloatFromPaise(extraCharge), mergedNote, FloatFromPaise(extraCharge), now, billID,
		); err != nil {
			return nil, fmt.Errorf("update bill extra charge: %w", err)
		}
	}

	result, err := tx.Exec(`
		INSERT INTO payments (bill_id, amount, payment_date, payment_method, reference_no, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		billID, FloatFromPaise(amount), strings.TrimSpace(paymentDate), strings.TrimSpace(paymentMethod),
		strings.TrimSpace(referenceNo), strings.TrimSpace(notes), now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert payment: %w", err)
	}

	paymentID, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get payment id: %w", err)
	}

	_, err = tx.Exec(`
		UPDATE bills SET paid_amount = ROUND(paid_amount + ?, 2), updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`, FloatFromPaise(amount), now, billID)
	if err != nil {
		return nil, fmt.Errorf("update bill paid_amount: %w", err)
	}

	if err := recalcBillStatusInTx(tx, billID); err != nil {
		return nil, fmt.Errorf("recalc status: %w", err)
	}
	if err := recalcCarryChainInTx(tx, billID); err != nil {
		return nil, fmt.Errorf("recalc carry chain: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	return GetPaymentByID(db, paymentID)
}

// GetPaymentByID returns a single payment by ID.
func GetPaymentByID(db *database.DB, id int64) (*database.Payment, error) {
	row := db.QueryRow(`
		SELECT id, bill_id, amount, payment_date, payment_method, reference_no, notes, created_at, deleted_at
		FROM payments WHERE id = ? AND deleted_at IS NULL`, id)
	return scanPaymentRow(row)
}

// GetPaymentsByBillID returns all payments for a bill.
func GetPaymentsByBillID(db *database.DB, billID int64) ([]*database.Payment, error) {
	rows, err := db.Query(`
		SELECT id, bill_id, amount, payment_date, payment_method, reference_no, notes, created_at, deleted_at
		FROM payments WHERE bill_id = ? AND deleted_at IS NULL
		ORDER BY payment_date DESC, created_at DESC`, billID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	payments := make([]*database.Payment, 0)
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		payments = append(payments, p)
	}
	return payments, rows.Err()
}

// GetAllPayments returns all non-deleted payments, with optional limit/offset pagination.
func GetAllPayments(db *database.DB, limit, offset int) ([]*database.Payment, error) {
	args := []interface{}{}
	query := `
		SELECT id, bill_id, amount, payment_date, payment_method, reference_no, notes, created_at, deleted_at
		FROM payments WHERE deleted_at IS NULL
		ORDER BY payment_date DESC, created_at DESC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	if offset > 0 {
		query += ` OFFSET ?`
		args = append(args, offset)
	}

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	payments := make([]*database.Payment, 0)
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		payments = append(payments, p)
	}
	return payments, rows.Err()
}

// CountAllPayments returns the total count of non-deleted payments.
func CountAllPayments(db *database.DB) (int, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM payments WHERE deleted_at IS NULL`).Scan(&count)
	return count, err
}

// UpdatePayment updates a payment and recalculates the bill status.
func UpdatePayment(db *database.DB, id int64, amount int64, paymentDate, paymentMethod, referenceNo, notes string) (*database.Payment, error) {
	if amount <= 0 {
		return nil, fmt.Errorf("payment amount must be positive")
	}
	if strings.TrimSpace(paymentMethod) == "" {
		paymentMethod = "Cash"
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var oldAmount float64
	var billIDInt int64
	err = tx.QueryRow(`SELECT amount, bill_id FROM payments WHERE id = ? AND deleted_at IS NULL`, id).Scan(&oldAmount, &billIDInt)
	if err != nil {
		return nil, err
	}

	oldAmtPaise := PaiseFromFloat(oldAmount)

	_, err = tx.Exec(`
		UPDATE payments SET amount = ?, payment_date = ?, payment_method = ?, reference_no = ?, notes = ?
		WHERE id = ? AND deleted_at IS NULL`,
		FloatFromPaise(amount), strings.TrimSpace(paymentDate), strings.TrimSpace(paymentMethod),
		strings.TrimSpace(referenceNo), strings.TrimSpace(notes), id)
	if err != nil {
		return nil, fmt.Errorf("update payment: %w", err)
	}

	diff := amount - oldAmtPaise
	_, err = tx.Exec(`
		UPDATE bills SET paid_amount = ROUND(paid_amount + ?, 2), updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`, FloatFromPaise(diff), database.Now(), billIDInt)
	if err != nil {
		return nil, fmt.Errorf("adjust bill paid_amount: %w", err)
	}

	if err := recalcBillStatusInTx(tx, billIDInt); err != nil {
		return nil, fmt.Errorf("recalc status: %w", err)
	}
	if err := recalcCarryChainInTx(tx, billIDInt); err != nil {
		return nil, fmt.Errorf("recalc carry chain: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	return GetPaymentByID(db, id)
}

// DeletePayment soft-deletes a payment and recalculates the bill status.
func DeletePayment(db *database.DB, id int64) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var billID int64
	var amount float64
	err = tx.QueryRow(`SELECT bill_id, amount FROM payments WHERE id = ? AND deleted_at IS NULL`, id).Scan(&billID, &amount)
	if err != nil {
		return err
	}

	amtPaise := PaiseFromFloat(amount)

	now := database.Now()
	_, err = tx.Exec(`UPDATE payments SET deleted_at = ? WHERE id = ?`, now, id)
	if err != nil {
		return fmt.Errorf("soft delete payment: %w", err)
	}

	_, err = tx.Exec(`UPDATE bills SET paid_amount = MAX(0, ROUND(paid_amount - ?, 2)), updated_at = ? WHERE id = ?`, FloatFromPaise(amtPaise), now, billID)
	if err != nil {
		return fmt.Errorf("adjust bill paid_amount: %w", err)
	}

	if err := recalcBillStatusInTx(tx, billID); err != nil {
		return fmt.Errorf("recalc status: %w", err)
	}
	if err := recalcCarryChainInTx(tx, billID); err != nil {
		return fmt.Errorf("recalc carry chain: %w", err)
	}

	return tx.Commit()
}

func resolveTenantLastReadings(dbtx dbTx, tenantID int64, fallbackEB, fallbackWater float64) (float64, float64) {
	ebPrev := fallbackEB
	waterPrev := fallbackWater
	var lastEB, lastWater float64
	err := dbtx.QueryRow(`
		SELECT eb_curr_reading, water_curr_reading
		FROM bills
		WHERE tenant_id = ? AND deleted_at IS NULL
		ORDER BY billing_month DESC, id DESC LIMIT 1`, tenantID).Scan(&lastEB, &lastWater)
	if err == nil {
		if lastEB > 0 {
			ebPrev = lastEB
		}
		if lastWater > 0 {
			waterPrev = lastWater
		}
	}
	return ebPrev, waterPrev
}

// BatchCreateMonthlyBills creates bills for multiple tenants for a given month.
// Idempotent: skips tenants already billed that month.
// Computes EB unit charges, Water (unit or fixed), and carries unpaid arrears.
func BatchCreateMonthlyBills(db *database.DB, month string, entries []database.BatchBillEntry) (created []*database.Bill, skipped []int64, err error) {
	if err := ValidateBillingMonth(month); err != nil {
		return nil, nil, err
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	cfg := loadUtilitySettings(tx)
	issueDate := time.Now().Format("2006-01-02")
	dueDate := computeDueDate(tx, issueDate)
	created = make([]*database.Bill, 0)
	skipped = make([]int64, 0)

	for _, entry := range entries {
		already, err := HasBillForMonth(tx, entry.TenantID, month)
		if err != nil {
			return nil, nil, fmt.Errorf("check existing bill: %w", err)
		}
		if already {
			skipped = append(skipped, entry.TenantID)
			continue
		}

		var tenantRentFloat, propDefaultRentFloat, tMaintenanceFloat, openingArrearFloat float64
		var tEBRateFloat, tWaterFixedFloat, tWaterRateFloat float64
		var tEBLast, tWaterLast float64
		var tWaterMode, moveOutDate sql.NullString
		var propIDNull sql.NullInt64
		err = tx.QueryRow(`
			SELECT COALESCE(t.rent, 0), t.property_id, COALESCE(p.default_rent, 0), COALESCE(t.maintenance_charge, 0), COALESCE(t.opening_arrear, 0),
				COALESCE(t.eb_rate, 0), COALESCE(t.eb_last_reading, 0), t.water_mode,
				COALESCE(t.water_fixed, 0), COALESCE(t.water_rate, 0), COALESCE(t.water_last_reading, 0),
				COALESCE(t.move_out_date, '')
			FROM tenants t
			LEFT JOIN properties p ON t.property_id = p.id
			WHERE t.id = ? AND t.is_active = 1`, entry.TenantID).
			Scan(&tenantRentFloat, &propIDNull, &propDefaultRentFloat, &tMaintenanceFloat, &openingArrearFloat,
				&tEBRateFloat, &tEBLast, &tWaterMode, &tWaterFixedFloat, &tWaterRateFloat, &tWaterLast, &moveOutDate)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil, fmt.Errorf("tenant %d not found or inactive", entry.TenantID)
			}
			return nil, nil, fmt.Errorf("load tenant %d: %w", entry.TenantID, err)
		}
		if mo := strings.TrimSpace(moveOutDate.String); len(mo) >= 7 && mo[:7] < month {
			skipped = append(skipped, entry.TenantID)
			continue
		}
		var tenantRent, propDefaultRent, tMaintenance, openingArrear int64
		var tEBRate, tWaterFixed, tWaterRate int64
		tenantRent = PaiseFromFloat(tenantRentFloat)
		propDefaultRent = PaiseFromFloat(propDefaultRentFloat)
		tMaintenance = PaiseFromFloat(tMaintenanceFloat)
		openingArrear = PaiseFromFloat(openingArrearFloat)
		tEBRate = PaiseFromFloat(tEBRateFloat)
		tWaterFixed = PaiseFromFloat(tWaterFixedFloat)
		tWaterRate = PaiseFromFloat(tWaterRateFloat)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil, fmt.Errorf("tenant %d not found or inactive", entry.TenantID)
			}
			return nil, nil, fmt.Errorf("load tenant %d: %w", entry.TenantID, err)
		}
		if !propIDNull.Valid || propIDNull.Int64 <= 0 {
			return nil, nil, fmt.Errorf("tenant %d has no property assigned", entry.TenantID)
		}
		propertyID := propIDNull.Int64

		billRent := entry.Rent
		if billRent <= 0 {
			if tenantRent > 0 {
				billRent = tenantRent
			} else {
				billRent = propDefaultRent
			}
		}
		if billRent < 0 || entry.DiscountAmount < 0 {
			return nil, nil, fmt.Errorf("negative rent or discount for tenant %d", entry.TenantID)
		}

		// Resolve utility defaults + entry overrides.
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
		defWaterFixed := cfg.waterFixed
		if tWaterFixed > 0 {
			defWaterFixed = tWaterFixed
		}

		lastEB, lastWater := resolveTenantLastReadings(tx, entry.TenantID, tEBLast, tWaterLast)

		util := entry.UtilityCharges
		if util.MaintenanceCharge == 0 && tMaintenance > 0 {
			util.MaintenanceCharge = tMaintenance
		}
		if util.EBPrevReading == 0 && (util.EBCurrReading > 0 || lastEB > 0) {
			util.EBPrevReading = lastEB
		}
		if util.WaterMode == "" {
			util.WaterMode = defWaterMode
			if util.WaterMode == "fixed" && util.WaterAmount == 0 {
				util.WaterAmount = defWaterFixed
			}
		}
		if util.WaterMode == "unit" && util.WaterPrevReading == 0 && (util.WaterCurrReading > 0 || lastWater > 0) {
			util.WaterPrevReading = lastWater
		}

		normUtil, err := NormalizeUtilityCharges(util, defEBRate, defWaterMode, defWaterRate)
		if err != nil {
			return nil, nil, fmt.Errorf("tenant %d utility: %w", entry.TenantID, err)
		}

		var billCount int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM bills WHERE tenant_id = ? AND deleted_at IS NULL`, entry.TenantID).Scan(&billCount); err != nil {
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
				entry.TenantID)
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

		bill, err := CreateBillInTx(tx, entry.TenantID, propertyID, month, issueDate, dueDate, billRent, previousBalance, entry.DiscountAmount, entry.Notes, normUtil)
		if err != nil {
			return nil, nil, fmt.Errorf("create bill for tenant %d: %w", entry.TenantID, err)
		}

		if err := updateTenantReadingsInTx(tx, entry.TenantID, normUtil); err != nil {
			return nil, nil, err
		}

		now := database.Now()
		for _, pid := range priorBillIDs {
			if _, err := tx.Exec(`UPDATE bills SET carried_to_bill_id = ?, updated_at = ? WHERE id = ?`, bill.ID, now, pid); err != nil {
				return nil, nil, fmt.Errorf("mark bill %d carried: %w", pid, err)
			}
		}

		created = append(created, bill)
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit tx: %w", err)
	}

	return created, skipped, nil
}

// CreateBillInTx creates a bill within an existing transaction.
func CreateBillInTx(dbtx dbTx, tenantID, propertyID int64, billingMonth, issueDate, dueDate string, rent, previousBalance, discountAmount int64, notes string, u database.UtilityCharges) (*database.Bill, error) {
	extraCharge := u.ExtraCharge
	extraChargeNote := strings.TrimSpace(u.ExtraChargeNote)
	totalAmount := rent + u.MaintenanceCharge + u.EBAmount + u.WaterAmount + extraCharge + previousBalance - discountAmount
	if totalAmount < 0 {
		totalAmount = 0
	}

	waterMode := u.WaterMode
	if waterMode == "" {
		waterMode = "fixed"
	}

	billNumber := generateBillNumberInTx(dbtx, billingMonth)
	status := determineStatus(totalAmount, 0, dueDate, "DRAFT")
	now := database.Now()

	result, err := dbtx.Exec(`
		INSERT INTO bills (
			bill_number, tenant_id, property_id, billing_month, issue_date, due_date,
			rent, maintenance_charge,
			eb_prev_reading, eb_curr_reading, eb_units, eb_rate, eb_amount,
			water_mode, water_prev_reading, water_curr_reading, water_units, water_rate, water_amount,
			extra_charge, extra_charge_note,
			previous_balance, discount_amount, total_amount, paid_amount, status, notes, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		billNumber, tenantID, propertyID, billingMonth, issueDate, dueDate,
		FloatFromPaise(rent), FloatFromPaise(u.MaintenanceCharge),
		u.EBPrevReading, u.EBCurrReading, u.EBUnits, FloatFromPaise(u.EBRate), FloatFromPaise(u.EBAmount),
		waterMode, u.WaterPrevReading, u.WaterCurrReading, u.WaterUnits, FloatFromPaise(u.WaterRate), FloatFromPaise(u.WaterAmount),
		FloatFromPaise(extraCharge), extraChargeNote,
		FloatFromPaise(previousBalance), FloatFromPaise(discountAmount), FloatFromPaise(totalAmount), 0, status, strings.TrimSpace(notes), now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert bill: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}

	// Apply eligible unapplied credit notes for the tenant to this bill,
	// reducing total_amount and marking the notes as APPLIED linked to the bill.
	creditApplied, err := ApplyCreditNotesToBill(dbtx, tenantID, id)
	if err != nil {
		return nil, fmt.Errorf("apply credit notes: %w", err)
	}
	finalTotal := totalAmount - creditApplied
	if finalTotal < 0 {
		finalTotal = 0
	}
	if creditApplied > 0 {
		if _, err := dbtx.Exec(`
			UPDATE bills SET total_amount = ?, updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`, FloatFromPaise(finalTotal), now, id); err != nil {
			return nil, fmt.Errorf("update bill total after credit notes: %w", err)
		}
		if err := recalcBillStatusInTx(dbtx, id); err != nil {
			return nil, fmt.Errorf("recalc status after credit notes: %w", err)
		}
		totalAmount = finalTotal
	}

	return &database.Bill{
		ID:                id,
		BillNumber:        billNumber,
		TenantID:          tenantID,
		PropertyID:        propertyID,
		BillingMonth:      billingMonth,
		IssueDate:         issueDate,
		DueDate:           dueDate,
		Rent:              rent,
		MaintenanceCharge: u.MaintenanceCharge,
		EBPrevReading:     u.EBPrevReading,
		EBCurrReading:     u.EBCurrReading,
		EBUnits:           u.EBUnits,
		EBRate:            u.EBRate,
		EBAmount:          u.EBAmount,
		WaterMode:         waterMode,
		WaterPrevReading:  u.WaterPrevReading,
		WaterCurrReading:  u.WaterCurrReading,
		WaterUnits:        u.WaterUnits,
		WaterRate:         u.WaterRate,
		WaterAmount:       u.WaterAmount,
		ExtraCharge:       extraCharge,
		ExtraChargeNote:   extraChargeNote,
		PreviousBalance:   previousBalance,
		DiscountAmount:    discountAmount,
		TotalAmount:       totalAmount,
		PaidAmount:        0,
		Status:            determineStatus(totalAmount, 0, dueDate, "DRAFT"),
		Notes:             strings.TrimSpace(notes),
		CreatedAt:         now,
		UpdatedAt:         now,
	}, nil
}

// GetBatchBillPreview returns per-tenant preview data for a given month without writing.
func GetBatchBillPreview(db *database.DB, month string) ([]*database.BatchBillPreviewItem, error) {
	if err := ValidateBillingMonth(month); err != nil {
		return nil, err
	}

	cfg := loadUtilitySettings(db)
	tenants, err := GetAllTenants(db)
	if err != nil {
		return nil, fmt.Errorf("get tenants: %w", err)
	}

	items := make([]*database.BatchBillPreviewItem, 0, len(tenants))
	for _, t := range tenants {
		if !t.IsActive {
			continue
		}
		if mo := strings.TrimSpace(t.MoveOutDate); len(mo) >= 7 && mo[:7] < month {
			continue
		}

		var propertyName string
		var propDefaultRentFloat float64
		if t.PropertyID > 0 {
			if err := db.QueryRow(`SELECT name, default_rent FROM properties WHERE id = ?`, t.PropertyID).Scan(&propertyName, &propDefaultRentFloat); err != nil {
				propertyName = ""
			}
		}

		rent := t.Rent
		if rent <= 0 {
			rent = PaiseFromFloat(propDefaultRentFloat)
		}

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
			return nil, fmt.Errorf("count bills for tenant %d: %w", t.ID, err)
		}

		var previousBalance int64
		if billCount == 0 {
			previousBalance = t.OpeningArrear
		} else {
			arrears, err := GetUnpaidArrearsByTenant(db, t.ID)
			if err != nil {
				return nil, fmt.Errorf("get arrears for tenant %d: %w", t.ID, err)
			}
			previousBalance = arrears
		}

		alreadyBilled, err := HasBillForMonth(db, t.ID, month)
		if err != nil {
			return nil, fmt.Errorf("check bill month: %w", err)
		}

		// Subtract eligible unapplied credit notes from the preview total.
		var creditNoteAmount int64
		creditNotes, err := GetUnappliedCreditNotesForBill(db, t.ID, 0)
		if err != nil {
			return nil, fmt.Errorf("get credit notes for tenant %d: %w", t.ID, err)
		}
		for _, cn := range creditNotes {
			creditNoteAmount += cn.Amount
		}

		totalDue := rent + t.MaintenanceCharge + waterAmount + previousBalance - creditNoteAmount
		if totalDue < 0 {
			totalDue = 0
		}

		items = append(items, &database.BatchBillPreviewItem{
			TenantID:          t.ID,
			TenantName:        t.Name,
			PropertyName:      propertyName,
			Rent:              rent,
			MaintenanceCharge: t.MaintenanceCharge,
			EBPrevReading:     ebPrev,
			EBRate:            ebRate,
			WaterMode:         waterMode,
			WaterPrevReading:  waterPrev,
			WaterRate:         waterRate,
			WaterFixed:        waterFixed,
			WaterAmount:       waterAmount,
			CreditNoteAmount:  creditNoteAmount,
			PreviousBalance:   previousBalance,
			TotalDue:          totalDue,
			AlreadyBilled:     alreadyBilled,
		})
	}

	return items, nil
}

func computeDueDate(dbtx dbTx, dateOrMonth string) string {
	now := time.Now()
	y := now.Year()
	mInt := int(now.Month())

	s := strings.TrimSpace(dateOrMonth)
	if len(s) >= 7 && s[4] == '-' {
		parsedY, errY := strconv.Atoi(s[:4])
		parsedM, errM := strconv.Atoi(s[5:7])
		if errY == nil && errM == nil && parsedM >= 1 && parsedM <= 12 {
			y = parsedY
			mInt = parsedM
		}
	}

	dueDay := getDueDateDay(dbtx)
	lastDay := time.Date(y, time.Month(mInt)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if dueDay > lastDay {
		dueDay = lastDay
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, mInt, dueDay)
}

func getDueDateDay(dbtx dbTx) int {
	var val string
	err := dbtx.QueryRow(`SELECT value FROM app_settings WHERE key = 'due_date_day'`).Scan(&val)
	if err != nil || val == "" {
		return 5
	}
	d, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil || d < 1 || d > 31 {
		return 5
	}
	return d
}

func generateBillNumberInTx(dbtx dbTx, billingMonth string) string {
	ym := time.Now().UTC().Format("200601")
	if len(billingMonth) == 7 && billingMonth[4] == '-' {
		ym = billingMonth[:4] + billingMonth[5:7]
	}
	prefix := "RB-" + ym + "-"
	var lastNum int
	err := dbtx.QueryRow(`
		SELECT COALESCE(MAX(CAST(SUBSTR(bill_number, 11) AS INTEGER)), 0)
		FROM bills WHERE bill_number LIKE ?`, prefix+"%").Scan(&lastNum)
	if err != nil {
		log.Printf("warn: generate bill number: %v", err)
		return prefix + "0001"
	}
	return fmt.Sprintf("%s%04d", prefix, lastNum+1)
}

type billScanner interface {
	Scan(dest ...interface{}) error
}

func scanBillFrom(sc billScanner) (*database.Bill, error) {
	var b database.Bill
	var billType, vacateDate, waterMode, notes, extraChargeNote, updatedAt, deletedAt sql.NullString
	var carriedTo sql.NullInt64
	var carriedSettled int
	var rent, maintenanceCharge, ebPrevReading, ebCurrReading, ebUnits, ebRate, ebAmount float64
	var waterPrevReading, waterCurrReading, waterUnits, waterRate, waterAmount float64
	var extraCharge, previousBalance, discountAmount, depositAdjusted, depositRefund, totalAmount, paidAmount float64
	err := sc.Scan(
		&b.ID, &b.BillNumber, &b.TenantID, &b.TenantName, &b.PropertyID, &b.PropertyName,
		&b.BillingMonth, &billType, &vacateDate, &b.IssueDate, &b.DueDate, &rent, &maintenanceCharge,
		&ebPrevReading, &ebCurrReading, &ebUnits, &ebRate, &ebAmount,
		&waterMode, &waterPrevReading, &waterCurrReading, &waterUnits, &waterRate, &waterAmount,
		&extraCharge, &extraChargeNote,
		&previousBalance, &discountAmount, &depositAdjusted, &depositRefund, &totalAmount, &paidAmount, &b.Status, &notes,
		&carriedTo, &b.CarriedToBillNumber, &carriedSettled,
		&b.CreatedAt, &updatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	b.BillType = billType.String
	if b.BillType == "" {
		b.BillType = "MONTHLY"
	}
	b.VacateDate = vacateDate.String
	b.Rent = PaiseFromFloat(rent)
	b.MaintenanceCharge = PaiseFromFloat(maintenanceCharge)
	b.EBPrevReading = math.Round(ebPrevReading*100) / 100
	b.EBCurrReading = math.Round(ebCurrReading*100) / 100
	b.EBUnits = math.Round(ebUnits*100) / 100
	b.EBRate = PaiseFromFloat(ebRate)
	b.EBAmount = PaiseFromFloat(ebAmount)
	b.WaterMode = waterMode.String
	if b.WaterMode == "" {
		b.WaterMode = "fixed"
	}
	b.WaterPrevReading = math.Round(waterPrevReading*100) / 100
	b.WaterCurrReading = math.Round(waterCurrReading*100) / 100
	b.WaterUnits = math.Round(waterUnits*100) / 100
	b.WaterRate = PaiseFromFloat(waterRate)
	b.WaterAmount = PaiseFromFloat(waterAmount)
	b.ExtraCharge = PaiseFromFloat(extraCharge)
	b.ExtraChargeNote = extraChargeNote.String
	b.Notes = notes.String
	b.PreviousBalance = PaiseFromFloat(previousBalance)
	b.DiscountAmount = PaiseFromFloat(discountAmount)
	b.DepositAdjusted = PaiseFromFloat(depositAdjusted)
	b.DepositRefund = PaiseFromFloat(depositRefund)
	b.TotalAmount = PaiseFromFloat(totalAmount)
	b.PaidAmount = PaiseFromFloat(paidAmount)
	b.UpdatedAt = updatedAt.String
	if carriedTo.Valid {
		v := carriedTo.Int64
		b.CarriedToBillID = &v
	}
	if deletedAt.Valid {
		b.DeletedAt = &deletedAt.String
	}
	if b.CarriedToBillID != nil {
		if carriedSettled == 1 || b.PaidAmount >= b.TotalAmount {
			b.Status = "PAID"
		} else {
			b.Status = "CARRIED"
		}
	} else {
		b.Status = determineStatus(b.TotalAmount, b.PaidAmount, b.DueDate, b.Status)
	}
	return &b, nil
}

func scanBill(rows *sql.Rows) (*database.Bill, error) {
	return scanBillFrom(rows)
}

func scanBillRow(row *sql.Row) (*database.Bill, error) {
	return scanBillFrom(row)
}

func scanPayment(rows *sql.Rows) (*database.Payment, error) {
	var p database.Payment
	var amount float64
	var refNo, notes, deletedAt sql.NullString
	err := rows.Scan(
		&p.ID, &p.BillID, &amount, &p.PaymentDate, &p.PaymentMethod,
		&refNo, &notes, &p.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	p.Amount = PaiseFromFloat(amount)
	p.ReferenceNo = refNo.String
	p.Notes = notes.String
	if deletedAt.Valid {
		p.DeletedAt = &deletedAt.String
	}
	return &p, nil
}

func scanPaymentRow(row *sql.Row) (*database.Payment, error) {
	var p database.Payment
	var amount float64
	var refNo, notes, deletedAt sql.NullString
	err := row.Scan(
		&p.ID, &p.BillID, &amount, &p.PaymentDate, &p.PaymentMethod,
		&refNo, &notes, &p.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	p.Amount = PaiseFromFloat(amount)
	p.ReferenceNo = refNo.String
	p.Notes = notes.String
	if deletedAt.Valid {
		p.DeletedAt = &deletedAt.String
	}
	return &p, nil
}

package queries

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"rentbill/internal/database"
)

const tenantSelectCols = `
	t.id, t.name, t.phone, t.email, t.property_id, COALESCE(p.name, ''),
	t.rent, COALESCE(t.maintenance_charge, 0), t.move_in_date, COALESCE(t.move_out_date, ''), t.security_deposit, t.opening_arrear,
	t.eb_rate, t.eb_last_reading, t.water_mode, t.water_fixed, t.water_rate, t.water_last_reading,
	t.payment_upi, COALESCE(t.payment_account_holder, ''), t.payment_bank_name, t.payment_account_no, t.payment_ifsc,
	t.is_active, t.created_at`

// CreateTenant inserts a new tenant.
func CreateTenant(db *database.DB, name, phone, email string, propertyID int64, rent int64, moveInDate string, securityDeposit, openingArrear int64, isActive bool) (*database.Tenant, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("tenant name is required")
	}
	if rent < 0 || securityDeposit < 0 || openingArrear < 0 {
		return nil, fmt.Errorf("monetary amounts cannot be negative")
	}

	var propIDVal interface{}
	if propertyID > 0 {
		propIDVal = propertyID
	}

	now := database.Now()
	result, err := db.Exec(`
		INSERT INTO tenants (name, phone, email, property_id, rent, move_in_date,
			security_deposit, opening_arrear, is_active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name, strings.TrimSpace(phone), strings.TrimSpace(email), propIDVal, FloatFromPaise(rent),
		strings.TrimSpace(moveInDate), FloatFromPaise(securityDeposit), FloatFromPaise(openingArrear), boolToInt(isActive), now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert tenant: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}

	return GetTenantByID(db, id)
}

// UpdateTenantUtilities updates a tenant's EB and water billing defaults.
func UpdateTenantUtilities(db *database.DB, id int64, ebRate int64, ebLast float64, waterMode string, waterFixed int64, waterRate int64, waterLast float64) (*database.Tenant, error) {
	if ebRate < 0 || ebLast < 0 || waterFixed < 0 || waterRate < 0 || waterLast < 0 {
		return nil, fmt.Errorf("utility rates and readings cannot be negative")
	}
	wm := strings.ToLower(strings.TrimSpace(waterMode))
	if wm == "" {
		wm = "fixed"
	}
	if wm != "fixed" && wm != "unit" {
		return nil, fmt.Errorf("water_mode must be 'fixed' or 'unit'")
	}

	res, err := db.Exec(`
		UPDATE tenants
		SET eb_rate = ?, eb_last_reading = ?, water_mode = ?, water_fixed = ?, water_rate = ?, water_last_reading = ?
		WHERE id = ?`,
		FloatFromPaise(ebRate), ebLast, wm, FloatFromPaise(waterFixed), FloatFromPaise(waterRate), waterLast, id,
	)
	if err != nil {
		return nil, fmt.Errorf("update tenant utilities: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return GetTenantByID(db, id)
}

// UpdateTenantPaymentInfo updates optional owner UPI & bank account details for a tenant.
func UpdateTenantPaymentInfo(db *database.DB, id int64, upi, accountHolder, bankName, accountNo, ifsc string) (*database.Tenant, error) {
	res, err := db.Exec(`
		UPDATE tenants
		SET payment_upi = ?, payment_account_holder = ?, payment_bank_name = ?, payment_account_no = ?, payment_ifsc = ?
		WHERE id = ?`,
		strings.TrimSpace(upi), strings.TrimSpace(accountHolder), strings.TrimSpace(bankName), strings.TrimSpace(accountNo), strings.ToUpper(strings.TrimSpace(ifsc)), id,
	)
	if err != nil {
		return nil, fmt.Errorf("update tenant payment info: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return GetTenantByID(db, id)
}

// UpdateTenantMaintenance updates the recurring monthly maintenance charge for a tenant.
func UpdateTenantMaintenance(db *database.DB, id int64, maintenanceCharge int64) (*database.Tenant, error) {
	if maintenanceCharge < 0 {
		return nil, fmt.Errorf("maintenance charge cannot be negative")
	}
	res, err := db.Exec(`UPDATE tenants SET maintenance_charge = ? WHERE id = ?`, FloatFromPaise(maintenanceCharge), id)
	if err != nil {
		return nil, fmt.Errorf("update tenant maintenance charge: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return GetTenantByID(db, id)
}

// GetAllTenants returns all active tenants.
func GetAllTenants(db *database.DB) ([]*database.Tenant, error) {
	return GetTenantsList(db, false, 0, 0)
}

// GetTenantsList returns tenants, optionally including inactive ones, with optional limit/offset pagination.
func GetTenantsList(db *database.DB, includeInactive bool, limit, offset int) ([]*database.Tenant, error) {
	return GetTenantsFiltered(db, includeInactive, "", nil, limit, offset)
}

func buildTenantsFilterWhere(includeInactive bool, search string, propertyIDs []int64) (string, []interface{}) {
	var conds []string
	var args []interface{}
	if !includeInactive {
		conds = append(conds, `t.is_active = 1`)
	}
	if len(propertyIDs) > 0 {
		conds = append(conds, `t.property_id IN (`+sqlInPlaceholders(len(propertyIDs))+`)`)
		for _, pid := range propertyIDs {
			args = append(args, pid)
		}
	}
	if q := strings.TrimSpace(search); q != "" {
		like := `%` + strings.ToLower(q) + `%`
		conds = append(conds, `(LOWER(t.name) LIKE ? OR LOWER(COALESCE(t.phone, '')) LIKE ?)`)
		args = append(args, like, like)
	}
	if len(conds) == 0 {
		return ``, args
	}
	return ` WHERE ` + strings.Join(conds, ` AND `), args
}

// GetTenantsFiltered returns tenants filtered by active flag, search query, and property IDs with pagination.
func GetTenantsFiltered(db *database.DB, includeInactive bool, search string, propertyIDs []int64, limit, offset int) ([]*database.Tenant, error) {
	where, args := buildTenantsFilterWhere(includeInactive, search, propertyIDs)
	query := `SELECT ` + tenantSelectCols + `
		FROM tenants t
		LEFT JOIN properties p ON t.property_id = p.id` + where + `
		ORDER BY t.is_active DESC, t.name ASC`
	appendPaginationClause(&query, &args, limit, offset)

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tenants := make([]*database.Tenant, 0)
	for rows.Next() {
		t, err := scanTenant(rows)
		if err != nil {
			return nil, err
		}
		tenants = append(tenants, t)
	}
	return tenants, rows.Err()
}

// CountTenants returns the total count of tenants, optionally including inactive ones.
func CountTenants(db *database.DB, includeInactive bool) (int, error) {
	return CountTenantsFiltered(db, includeInactive, "", nil)
}

// CountTenantsFiltered returns the count of tenants matching active flag, search query, and property IDs.
func CountTenantsFiltered(db *database.DB, includeInactive bool, search string, propertyIDs []int64) (int, error) {
	where, args := buildTenantsFilterWhere(includeInactive, search, propertyIDs)
	query := `SELECT COUNT(*) FROM tenants t` + where
	var count int
	err := db.QueryRow(query, args...).Scan(&count)
	return count, err
}

// GetTenantByID returns a single tenant by ID.
func GetTenantByID(db *database.DB, id int64) (*database.Tenant, error) {
	row := db.QueryRow(`SELECT `+tenantSelectCols+`
		FROM tenants t
		LEFT JOIN properties p ON t.property_id = p.id
		WHERE t.id = ?`, id)
	return scanTenantRow(row)
}

// UpdateTenant updates tenant fields.
func UpdateTenant(db *database.DB, id int64, name, phone, email string, propertyID int64, rent int64, moveInDate string, securityDeposit, openingArrear int64, isActive bool) (*database.Tenant, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("tenant name is required")
	}
	if rent < 0 || securityDeposit < 0 || openingArrear < 0 {
		return nil, fmt.Errorf("monetary amounts cannot be negative")
	}

	var propIDVal interface{}
	if propertyID > 0 {
		propIDVal = propertyID
	}

	res, err := db.Exec(`
		UPDATE tenants
		SET name = ?, phone = ?, email = ?, property_id = ?, rent = ?,
			move_in_date = ?, security_deposit = ?, opening_arrear = ?, is_active = ?
		WHERE id = ?`,
		name, strings.TrimSpace(phone), strings.TrimSpace(email), propIDVal, FloatFromPaise(rent),
		strings.TrimSpace(moveInDate), FloatFromPaise(securityDeposit), FloatFromPaise(openingArrear), boolToInt(isActive), id,
	)
	if err != nil {
		return nil, fmt.Errorf("update tenant: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return GetTenantByID(db, id)
}

// DeleteTenant soft-deletes a tenant (sets is_active = 0).
func DeleteTenant(db *database.DB, id int64) error {
	res, err := db.Exec(`UPDATE tenants SET is_active = 0 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GetTenantBills returns all bills for a tenant.
func GetTenantBills(db *database.DB, tenantID int64) ([]*database.Bill, error) {
	return GetBillsByTenant(db, tenantID)
}

// GetTenantLedger returns a chronological ledger of bills and payments for a tenant
// without double-counting carried arrears or payments.
func GetTenantLedger(db *database.DB, tenantID int64) (*database.TenantLedger, error) {
	tenant, err := GetTenantByID(db, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get tenant: %w", err)
	}

	rows, err := db.Query(`SELECT `+billSelectCols+`
		FROM bills b
		LEFT JOIN tenants t ON b.tenant_id = t.id
		LEFT JOIN properties p ON b.property_id = p.id
		LEFT JOIN bills cb ON b.carried_to_bill_id = cb.id AND cb.deleted_at IS NULL
		WHERE b.tenant_id = ? AND b.deleted_at IS NULL
		ORDER BY b.billing_month ASC, b.id ASC`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get bills: %w", err)
	}
	defer rows.Close()

	var bills []*database.Bill
	for rows.Next() {
		b, err := scanBill(rows)
		if err != nil {
			return nil, err
		}
		bills = append(bills, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	carriedTargets := make(map[int64]bool)
	for _, b := range bills {
		if b.CarriedToBillID != nil {
			carriedTargets[*b.CarriedToBillID] = true
		}
	}

	type rawEntry struct {
		sortOrder int
		entry     database.LedgerEntry
		delta     int64
	}
	var rawEntries []rawEntry

	if len(bills) == 0 && tenant.OpeningArrear > 0 {
		rawEntries = append(rawEntries, rawEntry{
			sortOrder: 0,
			entry: database.LedgerEntry{
				ID:          0,
				Type:        "opening",
				Date:        dateOnly(tenant.CreatedAt),
				Amount:      tenant.OpeningArrear,
				Description: "Opening arrear",
			},
			delta: tenant.OpeningArrear,
		})
	}

	for i, bill := range bills {
		issueDay := dateOnly(bill.IssueDate)
		if i == 0 && bill.PreviousBalance != 0 {
			rawEntries = append(rawEntries, rawEntry{
				sortOrder: 0,
				entry: database.LedgerEntry{
					ID:          bill.ID,
					Type:        "opening",
					BillNumber:  bill.BillNumber,
					Month:       bill.BillingMonth,
					Date:        issueDay,
					Amount:      bill.PreviousBalance,
					Description: "Opening / prior arrears",
				},
				delta: bill.PreviousBalance,
			})
		}

		charge := bill.Rent + bill.MaintenanceCharge + bill.EBAmount + bill.WaterAmount + bill.ExtraCharge - bill.DiscountAmount
		if i > 0 && !carriedTargets[bill.ID] && bill.PreviousBalance != 0 {
			charge += bill.PreviousBalance
		}

		desc := fmt.Sprintf("Rent %s", bill.BillingMonth)
		if bill.BillType == "VACATE" {
			desc = fmt.Sprintf("Vacate Settlement %s", bill.BillingMonth)
			if bill.VacateDate != "" {
				desc += fmt.Sprintf(" (%s)", dateOnly(bill.VacateDate))
			}
		}
		if bill.MaintenanceCharge > 0 {
			desc += " + Maint"
		}
		if bill.EBAmount > 0 && bill.WaterAmount > 0 {
			desc += " + EB + Water"
		} else if bill.EBAmount > 0 {
			desc += " + EB"
		} else if bill.WaterAmount > 0 {
			desc += " + Water"
		}
		if bill.ExtraCharge > 0 {
			if bill.ExtraChargeNote != "" {
				desc += " + " + bill.ExtraChargeNote
			} else {
				desc += " + Extra/Late Fee"
			}
		}

		rawEntries = append(rawEntries, rawEntry{
			sortOrder: 1,
			entry: database.LedgerEntry{
				ID:          bill.ID,
				Type:        "bill",
				BillNumber:  bill.BillNumber,
				Month:       bill.BillingMonth,
				Date:        issueDay,
				Amount:      charge,
				Paid:        bill.PaidAmount,
				Description: desc,
			},
			delta: charge,
		})

		if bill.DepositAdjusted > 0 {
			rawEntries = append(rawEntries, rawEntry{
				sortOrder: 2,
				entry: database.LedgerEntry{
					ID:          bill.ID,
					Type:        "deposit",
					BillNumber:  bill.BillNumber,
					Month:       bill.BillingMonth,
					Date:        issueDay,
					Paid:        bill.DepositAdjusted,
					Description: "Security deposit adjusted",
				},
				delta: -bill.DepositAdjusted,
			})
		}

		payments, err := GetPaymentsByBillID(db, bill.ID)
		if err != nil {
			return nil, fmt.Errorf("get payments for bill %d: %w", bill.ID, err)
		}
		for _, p := range payments {
			pDesc := fmt.Sprintf("Payment via %s", p.PaymentMethod)
			if p.ReferenceNo != "" {
				pDesc += fmt.Sprintf(" (%s)", p.ReferenceNo)
			}
			rawEntries = append(rawEntries, rawEntry{
				sortOrder: 2,
				entry: database.LedgerEntry{
					ID:          p.ID,
					Type:        "payment",
					BillNumber:  bill.BillNumber,
					Month:       bill.BillingMonth,
					Date:        dateOnly(p.PaymentDate),
					Paid:        p.Amount,
					Description: pDesc,
				},
				delta: -p.Amount,
			})
		}
	}

	sort.SliceStable(rawEntries, func(i, j int) bool {
		if rawEntries[i].entry.Date != rawEntries[j].entry.Date {
			return rawEntries[i].entry.Date < rawEntries[j].entry.Date
		}
		if rawEntries[i].sortOrder != rawEntries[j].sortOrder {
			return rawEntries[i].sortOrder < rawEntries[j].sortOrder
		}
		return rawEntries[i].entry.ID < rawEntries[j].entry.ID
	})

	entries := make([]database.LedgerEntry, 0, len(rawEntries))
	var runningBalance int64
	for _, item := range rawEntries {
		runningBalance += item.delta
		item.entry.Balance = runningBalance
		entries = append(entries, item.entry)
	}

	return &database.TenantLedger{
		TenantID:    tenant.ID,
		TenantName:  tenant.Name,
		Entries:     entries,
		Outstanding: runningBalance,
	}, nil
}

func dateOnly(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func scanTenant(rows *sql.Rows) (*database.Tenant, error) {
	var t database.Tenant
	var phone, email, moveInDate, moveOutDate, waterMode sql.NullString
	var payUPI, payHolder, payBank, payAcc, payIFSC sql.NullString
	var propID sql.NullInt64
	var rent, maint, secDep, openArrear, ebRate, ebLast, waterFixed, waterRate, waterLast sql.NullFloat64
	var isActive int
	err := rows.Scan(
		&t.ID, &t.Name, &phone, &email, &propID, &t.PropertyName,
		&rent, &maint, &moveInDate, &moveOutDate, &secDep, &openArrear,
		&ebRate, &ebLast, &waterMode, &waterFixed, &waterRate, &waterLast,
		&payUPI, &payHolder, &payBank, &payAcc, &payIFSC,
		&isActive, &t.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	t.Phone = phone.String
	t.Email = email.String
	t.PropertyID = propID.Int64
	t.Rent = PaiseFromFloat(rent.Float64)
	t.MaintenanceCharge = PaiseFromFloat(maint.Float64)
	t.MoveInDate = moveInDate.String
	t.MoveOutDate = moveOutDate.String
	t.SecurityDeposit = PaiseFromFloat(secDep.Float64)
	t.OpeningArrear = PaiseFromFloat(openArrear.Float64)
	t.EBRate = PaiseFromFloat(ebRate.Float64)
	t.EBLastReading = ebLast.Float64
	t.WaterMode = waterMode.String
	if t.WaterMode == "" {
		t.WaterMode = "fixed"
	}
	t.WaterFixed = PaiseFromFloat(waterFixed.Float64)
	t.WaterRate = PaiseFromFloat(waterRate.Float64)
	t.WaterLastReading = waterLast.Float64
	t.PaymentUPI = payUPI.String
	t.PaymentAccountHolder = payHolder.String
	t.PaymentBankName = payBank.String
	t.PaymentAccountNo = payAcc.String
	t.PaymentIFSC = payIFSC.String
	t.IsActive = isActive == 1
	return &t, nil
}

func scanTenantRow(row *sql.Row) (*database.Tenant, error) {
	var t database.Tenant
	var phone, email, moveInDate, moveOutDate, waterMode sql.NullString
	var payUPI, payHolder, payBank, payAcc, payIFSC sql.NullString
	var propID sql.NullInt64
	var rent, maint, secDep, openArrear, ebRate, ebLast, waterFixed, waterRate, waterLast sql.NullFloat64
	var isActive int
	err := row.Scan(
		&t.ID, &t.Name, &phone, &email, &propID, &t.PropertyName,
		&rent, &maint, &moveInDate, &moveOutDate, &secDep, &openArrear,
		&ebRate, &ebLast, &waterMode, &waterFixed, &waterRate, &waterLast,
		&payUPI, &payHolder, &payBank, &payAcc, &payIFSC,
		&isActive, &t.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	t.Phone = phone.String
	t.Email = email.String
	t.PropertyID = propID.Int64
	t.Rent = PaiseFromFloat(rent.Float64)
	t.MaintenanceCharge = PaiseFromFloat(maint.Float64)
	t.MoveInDate = moveInDate.String
	t.MoveOutDate = moveOutDate.String
	t.SecurityDeposit = PaiseFromFloat(secDep.Float64)
	t.OpeningArrear = PaiseFromFloat(openArrear.Float64)
	t.EBRate = PaiseFromFloat(ebRate.Float64)
	t.EBLastReading = ebLast.Float64
	t.WaterMode = waterMode.String
	if t.WaterMode == "" {
		t.WaterMode = "fixed"
	}
	t.WaterFixed = PaiseFromFloat(waterFixed.Float64)
	t.WaterRate = PaiseFromFloat(waterRate.Float64)
	t.WaterLastReading = waterLast.Float64
	t.PaymentUPI = payUPI.String
	t.PaymentAccountHolder = payHolder.String
	t.PaymentBankName = payBank.String
	t.PaymentAccountNo = payAcc.String
	t.PaymentIFSC = payIFSC.String
	t.IsActive = isActive == 1
	return &t, nil
}

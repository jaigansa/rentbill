package queries

import (
	"encoding/json"
	"fmt"
	"strings"

	"rentbill/internal/database"
)

// BackupData is the full export structure.
type BackupData struct {
	Version     string                 `json:"version"`
	ExportedAt  string                 `json:"exported_at"`
	Properties  []*database.Property   `json:"properties"`
	Tenants     []*database.Tenant     `json:"tenants"`
	Bills       []*database.Bill       `json:"bills"`
	Payments    []*database.Payment    `json:"payments"`
	Expenses    []*database.Expense    `json:"expenses"`
	CreditNotes []*database.CreditNote `json:"credit_notes"`
	Settings    []SettingEntry         `json:"settings"`
}

// SettingEntry is a key/value pair for settings backup.
type SettingEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ExportBackup gathers all data into a JSON-serializable structure.
func ExportBackup(db *database.DB) ([]byte, error) {
	props, err := GetAllProperties(db, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("export properties: %w", err)
	}

	// Include inactive tenants so historical bill FKs remain valid on restore.
	tenants, err := GetTenantsList(db, true, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("export tenants: %w", err)
	}

	bills, err := GetAllBills(db, "", 0, 0)
	if err != nil {
		return nil, fmt.Errorf("export bills: %w", err)
	}

	payments, err := GetAllPayments(db, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("export payments: %w", err)
	}

	expenses, err := GetExpenses(db, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("export expenses: %w", err)
	}

	creditNotes, err := GetCreditNotes(db, 0, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("export credit notes: %w", err)
	}

	settings, err := exportSettings(db)
	if err != nil {
		return nil, fmt.Errorf("export settings: %w", err)
	}

	backup := BackupData{
		Version:     "1.0",
		ExportedAt:  database.Now(),
		Properties:  props,
		Tenants:     tenants,
		Bills:       bills,
		Payments:    payments,
		Expenses:    expenses,
		CreditNotes: creditNotes,
		Settings:    settings,
	}

	return json.MarshalIndent(backup, "", "  ")
}

func exportSettings(db *database.DB) ([]SettingEntry, error) {
	rows, err := db.Query(`SELECT key, value FROM app_settings WHERE LOWER(key) NOT LIKE 'app_pin%' ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	settings := make([]SettingEntry, 0)
	for rows.Next() {
		var s SettingEntry
		if err := rows.Scan(&s.Key, &s.Value); err != nil {
			return nil, err
		}
		settings = append(settings, s)
	}
	return settings, rows.Err()
}

// RestoreBackup validates and restores from backup data in a single transaction.
func RestoreBackup(db *database.DB, data []byte) error {
	var backup BackupData
	if err := json.Unmarshal(data, &backup); err != nil {
		return fmt.Errorf("parse backup: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	// Clear all tables in reverse FK dependency order, preserving PIN credentials.
	clearOrder := []string{
		`DELETE FROM credit_notes`,
		`DELETE FROM payments`,
		`DELETE FROM bills`,
		`DELETE FROM tenants`,
		`DELETE FROM expenses`,
		`DELETE FROM properties`,
		`DELETE FROM app_settings WHERE LOWER(key) NOT LIKE 'app_pin%'`,
	}
	for _, stmt := range clearOrder {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("clear table (%s): %w", stmt, err)
		}
	}

	for _, p := range backup.Properties {
		if _, err := tx.Exec(`
			INSERT INTO properties (id, name, address, default_rent, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			p.ID, p.Name, p.Address, FloatFromPaise(p.DefaultRent), p.CreatedAt,
		); err != nil {
			return fmt.Errorf("restore property %d: %w", p.ID, err)
		}
	}

	for _, t := range backup.Tenants {
		var propID interface{}
		if t.PropertyID > 0 {
			propID = t.PropertyID
		}
		wm := t.WaterMode
		if wm == "" {
			wm = "fixed"
		}
		if _, err := tx.Exec(`
			INSERT INTO tenants (id, name, phone, email, property_id, rent, maintenance_charge, move_in_date, move_out_date,
				security_deposit, opening_arrear, eb_rate, eb_last_reading,
				water_mode, water_fixed, water_rate, water_last_reading,
				payment_upi, payment_account_holder, payment_bank_name, payment_account_no, payment_ifsc, is_active, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.ID, t.Name, t.Phone, t.Email, propID, FloatFromPaise(t.Rent), FloatFromPaise(t.MaintenanceCharge), t.MoveInDate, t.MoveOutDate,
			FloatFromPaise(t.SecurityDeposit), FloatFromPaise(t.OpeningArrear), FloatFromPaise(t.EBRate), t.EBLastReading,
			wm, FloatFromPaise(t.WaterFixed), FloatFromPaise(t.WaterRate), t.WaterLastReading,
			t.PaymentUPI, t.PaymentAccountHolder, t.PaymentBankName, t.PaymentAccountNo, t.PaymentIFSC, boolToInt(t.IsActive), t.CreatedAt,
		); err != nil {
			return fmt.Errorf("restore tenant %d: %w", t.ID, err)
		}
	}

	for _, b := range backup.Bills {
		var deletedAt, carriedTo interface{}
		if b.DeletedAt != nil {
			deletedAt = *b.DeletedAt
		}
		if b.CarriedToBillID != nil {
			carriedTo = *b.CarriedToBillID
		}
		wm := b.WaterMode
		if wm == "" {
			wm = "fixed"
		}
		if wm != "fixed" && wm != "unit" {
			return fmt.Errorf("restore bill %d: invalid water_mode %q", b.ID, wm)
		}
		bt := b.BillType
		if bt == "" {
			bt = "MONTHLY"
		}
		if bt != "MONTHLY" && bt != "VACATE" {
			return fmt.Errorf("restore bill %d: invalid bill_type %q", b.ID, bt)
		}
		switch b.Status {
		case "DRAFT", "SENT", "PARTIAL", "PAID", "OVERDUE":
		default:
			return fmt.Errorf("restore bill %d: invalid status %q", b.ID, b.Status)
		}
		if _, err := tx.Exec(`
			INSERT INTO bills (id, bill_number, tenant_id, property_id, billing_month, bill_type, vacate_date, issue_date, due_date,
				rent, maintenance_charge, eb_prev_reading, eb_curr_reading, eb_units, eb_rate, eb_amount,
				water_mode, water_prev_reading, water_curr_reading, water_units, water_rate, water_amount,
				extra_charge, extra_charge_note,
				previous_balance, discount_amount, deposit_adjusted, deposit_refund, total_amount, paid_amount, status, notes,
				carried_to_bill_id, created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.ID, b.BillNumber, b.TenantID, b.PropertyID, b.BillingMonth, bt, b.VacateDate, b.IssueDate, b.DueDate,
			FloatFromPaise(b.Rent), FloatFromPaise(b.MaintenanceCharge), b.EBPrevReading, b.EBCurrReading, b.EBUnits, FloatFromPaise(b.EBRate), FloatFromPaise(b.EBAmount),
			wm, b.WaterPrevReading, b.WaterCurrReading, b.WaterUnits, FloatFromPaise(b.WaterRate), FloatFromPaise(b.WaterAmount),
			FloatFromPaise(b.ExtraCharge), b.ExtraChargeNote,
			FloatFromPaise(b.PreviousBalance), FloatFromPaise(b.DiscountAmount), FloatFromPaise(b.DepositAdjusted), FloatFromPaise(b.DepositRefund),
			FloatFromPaise(b.TotalAmount), FloatFromPaise(b.PaidAmount), b.Status, b.Notes,
			carriedTo, b.CreatedAt, b.UpdatedAt, deletedAt,
		); err != nil {
			return fmt.Errorf("restore bill %d: %w", b.ID, err)
		}
	}

	for _, p := range backup.Payments {
		var deletedAt interface{}
		if p.DeletedAt != nil {
			deletedAt = *p.DeletedAt
		}
		if _, err := tx.Exec(`
			INSERT INTO payments (id, bill_id, amount, payment_date, payment_method, reference_no, notes, created_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.BillID, FloatFromPaise(p.Amount), p.PaymentDate, p.PaymentMethod, p.ReferenceNo, p.Notes, p.CreatedAt, deletedAt,
		); err != nil {
			return fmt.Errorf("restore payment %d: %w", p.ID, err)
		}
	}

	for _, e := range backup.Expenses {
		var deletedAt, propID interface{}
		if e.DeletedAt != nil {
			deletedAt = *e.DeletedAt
		}
		if e.PropertyID != nil && *e.PropertyID > 0 {
			propID = *e.PropertyID
		}
		if _, err := tx.Exec(`
			INSERT INTO expenses (id, property_id, title, category, amount, expense_date, paid_to, payment_method, notes, created_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, propID, e.Title, e.Category, FloatFromPaise(e.Amount), e.ExpenseDate, e.PaidTo, e.PaymentMethod, e.Notes, e.CreatedAt, deletedAt,
		); err != nil {
			return fmt.Errorf("restore expense %d: %w", e.ID, err)
		}
	}

	for _, cn := range backup.CreditNotes {
		var deletedAt, billID interface{}
		if cn.DeletedAt != nil {
			deletedAt = *cn.DeletedAt
		}
		if cn.BillID != nil && *cn.BillID > 0 {
			billID = *cn.BillID
		}
		cnStatus := cn.Status
		if cnStatus == "" {
			cnStatus = "ACTIVE"
		}
		switch cnStatus {
		case "ACTIVE", "APPLIED", "VOID":
		default:
			return fmt.Errorf("restore credit note %d: invalid status %q", cn.ID, cnStatus)
		}
		if _, err := tx.Exec(`
			INSERT INTO credit_notes (id, credit_number, tenant_id, property_id, bill_id, amount, reason, issue_date, status, created_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			cn.ID, cn.CreditNumber, cn.TenantID, cn.PropertyID, billID, FloatFromPaise(cn.Amount), cn.Reason, cn.IssueDate, cnStatus, cn.CreatedAt, deletedAt,
		); err != nil {
			return fmt.Errorf("restore credit note %d: %w", cn.ID, err)
		}
	}

	for _, s := range backup.Settings {
		k := strings.TrimSpace(s.Key)
		if k == "" || strings.HasPrefix(strings.ToLower(k), "app_pin") {
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO app_settings(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, s.Value,
		); err != nil {
			return fmt.Errorf("restore setting %s: %w", s.Key, err)
		}
	}

	return tx.Commit()
}

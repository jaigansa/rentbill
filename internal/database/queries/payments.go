package queries

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"rentbill/internal/database"
)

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

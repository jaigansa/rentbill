package queries

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"rentbill/internal/database"
)

// CreateCreditNote inserts a new credit note for a tenant.
func CreateCreditNote(db *database.DB, tenantID, propertyID int64, billID *int64, amount int64, reason, issueDate string) (*database.CreditNote, error) {
	if tenantID <= 0 {
		return nil, fmt.Errorf("tenant_id is required")
	}
	if amount <= 0 {
		return nil, fmt.Errorf("credit note amount must be positive")
	}
	if strings.TrimSpace(issueDate) == "" {
		issueDate = time.Now().Format("2006-01-02")
	}

	// Resolve property_id from tenant if omitted.
	if propertyID <= 0 {
		var pID sql.NullInt64
		if err := db.QueryRow(`SELECT property_id FROM tenants WHERE id = ?`, tenantID).Scan(&pID); err != nil {
			return nil, fmt.Errorf("tenant not found: %w", err)
		}
		if !pID.Valid || pID.Int64 <= 0 {
			return nil, fmt.Errorf("property_id is required")
		}
		propertyID = pID.Int64
	}

	creditNumber := generateCreditNoteNumber(db, issueDate)
	now := database.Now()

	var billIDVal interface{}
	if billID != nil && *billID > 0 {
		billIDVal = *billID
	}

	result, err := db.Exec(`
		INSERT INTO credit_notes (credit_number, tenant_id, property_id, bill_id, amount, reason, issue_date, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'ACTIVE', ?)`,
		creditNumber, tenantID, propertyID, billIDVal, FloatFromPaise(amount), strings.TrimSpace(reason), issueDate, now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert credit note: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}

	return GetCreditNoteByID(db, id)
}

// GetCreditNotes returns all non-deleted credit notes, optionally filtered by tenant,
// with optional limit/offset pagination.
func GetCreditNotes(db *database.DB, tenantID int64, limit, offset int) ([]*database.CreditNote, error) {
	args := []interface{}{}
	query := `
		SELECT cn.id, cn.credit_number, cn.tenant_id, COALESCE(t.name, ''),
			cn.property_id, COALESCE(p.name, ''), cn.bill_id, cn.amount, cn.reason,
			cn.issue_date, cn.status, cn.created_at, cn.deleted_at
		FROM credit_notes cn
		LEFT JOIN tenants t ON cn.tenant_id = t.id
		LEFT JOIN properties p ON cn.property_id = p.id
		WHERE cn.deleted_at IS NULL`
	if tenantID > 0 {
		query += ` AND cn.tenant_id = ?`
		args = append(args, tenantID)
	}
	query += ` ORDER BY cn.issue_date DESC, cn.created_at DESC`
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

	notes := make([]*database.CreditNote, 0)
	for rows.Next() {
		cn, err := scanCreditNote(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, cn)
	}
	return notes, rows.Err()
}

// CountCreditNotes returns the total count of non-deleted credit notes, optionally filtered by tenant.
func CountCreditNotes(db *database.DB, tenantID int64) (int, error) {
	args := []interface{}{}
	query := `SELECT COUNT(*) FROM credit_notes cn WHERE cn.deleted_at IS NULL`
	if tenantID > 0 {
		query += ` AND cn.tenant_id = ?`
		args = append(args, tenantID)
	}
	var count int
	err := db.QueryRow(query, args...).Scan(&count)
	return count, err
}

// GetCreditNoteByID returns a single credit note by ID.
func GetCreditNoteByID(db *database.DB, id int64) (*database.CreditNote, error) {
	row := db.QueryRow(`
		SELECT cn.id, cn.credit_number, cn.tenant_id, COALESCE(t.name, ''),
			cn.property_id, COALESCE(p.name, ''), cn.bill_id, cn.amount, cn.reason,
			cn.issue_date, cn.status, cn.created_at, cn.deleted_at
		FROM credit_notes cn
		LEFT JOIN tenants t ON cn.tenant_id = t.id
		LEFT JOIN properties p ON cn.property_id = p.id
		WHERE cn.id = ? AND cn.deleted_at IS NULL`, id)
	return scanCreditNoteRow(row)
}

// UpdateCreditNote updates credit note fields.
func UpdateCreditNote(db *database.DB, id int64, amount int64, reason, issueDate, status string) (*database.CreditNote, error) {
	if amount <= 0 {
		return nil, fmt.Errorf("credit note amount must be positive")
	}
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "ACTIVE", "APPLIED", "VOID":
	case "":
		status = "ACTIVE"
	default:
		return nil, fmt.Errorf("invalid credit note status: %s", status)
	}

	res, err := db.Exec(`
		UPDATE credit_notes
		SET amount = ?, reason = ?, issue_date = ?, status = ?
		WHERE id = ? AND deleted_at IS NULL`,
		FloatFromPaise(amount), strings.TrimSpace(reason), strings.TrimSpace(issueDate), status, id,
	)
	if err != nil {
		return nil, fmt.Errorf("update credit note: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return GetCreditNoteByID(db, id)
}

// DeleteCreditNote soft-deletes a credit note.
func DeleteCreditNote(db *database.DB, id int64) error {
	now := database.Now()
	res, err := db.Exec(`UPDATE credit_notes SET deleted_at = ?, status = 'VOID' WHERE id = ? AND deleted_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GetUnappliedCreditNotesForBill returns ACTIVE, non-deleted credit notes for a tenant
// that are eligible to apply to a given bill: notes not linked to a specific bill
// (bill_id IS NULL), or linked to that bill.
func GetUnappliedCreditNotesForBill(dbtx dbTx, tenantID, billID int64) ([]*database.CreditNote, error) {
	rows, err := dbtx.Query(`
		SELECT cn.id, cn.credit_number, cn.tenant_id, COALESCE(t.name, ''),
			cn.property_id, COALESCE(p.name, ''), cn.bill_id, cn.amount, cn.reason,
			cn.issue_date, cn.status, cn.created_at, cn.deleted_at
		FROM credit_notes cn
		LEFT JOIN tenants t ON cn.tenant_id = t.id
		LEFT JOIN properties p ON cn.property_id = p.id
		WHERE cn.deleted_at IS NULL AND cn.status = 'ACTIVE' AND cn.tenant_id = ?
			AND (cn.bill_id IS NULL OR cn.bill_id = ?)
		ORDER BY cn.issue_date ASC, cn.created_at ASC`, tenantID, billID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	notes := make([]*database.CreditNote, 0)
	for rows.Next() {
		cn, err := scanCreditNote(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, cn)
	}
	return notes, rows.Err()
}

// ApplyCreditNotesToBill applies all eligible unapplied ACTIVE credit notes for the
// tenant to the bill: reduces the bill's total_amount by the credit sum and marks
// the credit notes as APPLIED linked to the bill. Returns the total credit applied (in paise).
func ApplyCreditNotesToBill(dbtx dbTx, tenantID, billID int64) (int64, error) {
	notes, err := GetUnappliedCreditNotesForBill(dbtx, tenantID, billID)
	if err != nil {
		return 0, err
	}

	var total int64
	now := database.Now()
	for _, cn := range notes {
		total += cn.Amount
		if _, err := dbtx.Exec(`
			UPDATE credit_notes SET status = 'APPLIED', bill_id = ?
			WHERE id = ? AND deleted_at IS NULL AND status = 'ACTIVE'`,
			billID, cn.ID); err != nil {
			return 0, err
		}
	}

	if total > 0 {
		if _, err := dbtx.Exec(`
			UPDATE bills SET total_amount = ROUND(total_amount - ?, 2), updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`, FloatFromPaise(total), now, billID); err != nil {
			return 0, err
		}
	}

	return total, nil
}

func scanCreditNote(rows *sql.Rows) (*database.CreditNote, error) {
	var cn database.CreditNote
	var billID sql.NullInt64
	var reason, deletedAt sql.NullString
	var amount float64
	err := rows.Scan(
		&cn.ID, &cn.CreditNumber, &cn.TenantID, &cn.TenantName,
		&cn.PropertyID, &cn.PropertyName, &billID,
		&amount, &reason, &cn.IssueDate, &cn.Status, &cn.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	cn.Amount = PaiseFromFloat(amount)
	if billID.Valid {
		cn.BillID = &billID.Int64
	}
	cn.Reason = reason.String
	if deletedAt.Valid {
		cn.DeletedAt = &deletedAt.String
	}
	return &cn, nil
}

func scanCreditNoteRow(row *sql.Row) (*database.CreditNote, error) {
	var cn database.CreditNote
	var billID sql.NullInt64
	var reason, deletedAt sql.NullString
	var amount float64
	err := row.Scan(
		&cn.ID, &cn.CreditNumber, &cn.TenantID, &cn.TenantName,
		&cn.PropertyID, &cn.PropertyName, &billID,
		&amount, &reason, &cn.IssueDate, &cn.Status, &cn.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	cn.Amount = PaiseFromFloat(amount)
	if billID.Valid {
		cn.BillID = &billID.Int64
	}
	cn.Reason = reason.String
	if deletedAt.Valid {
		cn.DeletedAt = &deletedAt.String
	}
	return &cn, nil
}

// generateCreditNoteNumber generates a unique credit note number: CN-YYYYMM-####.
func generateCreditNoteNumber(db *database.DB, issueDate string) string {
	ym := time.Now().UTC().Format("200601")
	if len(issueDate) >= 7 {
		cand := strings.ReplaceAll(issueDate[:7], "-", "")
		if len(cand) == 6 {
			ym = cand
		}
	}
	prefix := "CN-" + ym + "-"
	var lastNum int
	// Prefix length is 10 ("CN-YYYYMM-"), so 1-indexed sequence starts at 11.
	err := db.QueryRow(`
		SELECT COALESCE(MAX(CAST(SUBSTR(credit_number, 11) AS INTEGER)), 0)
		FROM credit_notes WHERE credit_number LIKE ?`, prefix+"%").Scan(&lastNum)
	if err != nil {
		return prefix + "0001"
	}
	return fmt.Sprintf("%s%04d", prefix, lastNum+1)
}

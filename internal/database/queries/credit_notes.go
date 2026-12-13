package queries

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"rentbill/internal/database"
)

// CreateCreditNote inserts a new credit note for a tenant.
func CreateCreditNote(db *database.DB, tenantID, propertyID int64, billID *int64, amount float64, reason, issueDate string) (*database.CreditNote, error) {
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
		creditNumber, tenantID, propertyID, billIDVal, amount, strings.TrimSpace(reason), issueDate, now,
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

// GetCreditNotes returns all non-deleted credit notes, optionally filtered by tenant.
func GetCreditNotes(db *database.DB, tenantID int64) ([]*database.CreditNote, error) {
	query := `
		SELECT cn.id, cn.credit_number, cn.tenant_id, COALESCE(t.name, ''),
			cn.property_id, COALESCE(p.name, ''), cn.bill_id, cn.amount, cn.reason,
			cn.issue_date, cn.status, cn.created_at, cn.deleted_at
		FROM credit_notes cn
		LEFT JOIN tenants t ON cn.tenant_id = t.id
		LEFT JOIN properties p ON cn.property_id = p.id
		WHERE cn.deleted_at IS NULL`
	args := []interface{}{}
	if tenantID > 0 {
		query += ` AND cn.tenant_id = ?`
		args = append(args, tenantID)
	}
	query += ` ORDER BY cn.issue_date DESC, cn.created_at DESC`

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
func UpdateCreditNote(db *database.DB, id int64, amount float64, reason, issueDate, status string) (*database.CreditNote, error) {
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
		amount, strings.TrimSpace(reason), strings.TrimSpace(issueDate), status, id,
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

func scanCreditNote(rows *sql.Rows) (*database.CreditNote, error) {
	var cn database.CreditNote
	var billID sql.NullInt64
	var reason, deletedAt sql.NullString
	err := rows.Scan(
		&cn.ID, &cn.CreditNumber, &cn.TenantID, &cn.TenantName,
		&cn.PropertyID, &cn.PropertyName, &billID,
		&cn.Amount, &reason, &cn.IssueDate, &cn.Status, &cn.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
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
	err := row.Scan(
		&cn.ID, &cn.CreditNumber, &cn.TenantID, &cn.TenantName,
		&cn.PropertyID, &cn.PropertyName, &billID,
		&cn.Amount, &reason, &cn.IssueDate, &cn.Status, &cn.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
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

package queries

import (
	"database/sql"
	"fmt"
	"strings"

	"rentbill/internal/database"
)

// CreateExpense inserts a new expense.
func CreateExpense(db *database.DB, propertyID *int64, title, category string, amount int64, expenseDate, paidTo, paymentMethod, notes string) (*database.Expense, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("expense title is required")
	}
	if amount <= 0 {
		return nil, fmt.Errorf("expense amount must be positive")
	}
	if strings.TrimSpace(category) == "" {
		category = "Other"
	}
	if strings.TrimSpace(paymentMethod) == "" {
		paymentMethod = "Cash"
	}
	if strings.TrimSpace(expenseDate) == "" {
		return nil, fmt.Errorf("expense date is required")
	}

	var propIDVal interface{}
	if propertyID != nil && *propertyID > 0 {
		propIDVal = *propertyID
	}

	now := database.Now()
	result, err := db.Exec(`
		INSERT INTO expenses (property_id, title, category, amount, expense_date, paid_to, payment_method, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		propIDVal, title, strings.TrimSpace(category), FloatFromPaise(amount), strings.TrimSpace(expenseDate),
		strings.TrimSpace(paidTo), strings.TrimSpace(paymentMethod), strings.TrimSpace(notes), now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert expense: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}

	return GetExpenseByID(db, id)
}

// GetExpenses returns all non-deleted expenses, with optional limit/offset pagination.
func GetExpenses(db *database.DB, limit, offset int) ([]*database.Expense, error) {
	return GetExpensesFiltered(db, nil, nil, limit, offset)
}

func buildExpensesFilterWhere(propertyIDs []int64, categories []string) (string, []interface{}) {
	conds := []string{`e.deleted_at IS NULL`}
	var args []interface{}
	if len(propertyIDs) > 0 {
		conds = append(conds, `e.property_id IN (`+sqlInPlaceholders(len(propertyIDs))+`)`)
		for _, pid := range propertyIDs {
			args = append(args, pid)
		}
	}
	if len(categories) > 0 {
		conds = append(conds, `e.category IN (`+sqlInPlaceholders(len(categories))+`)`)
		for _, cat := range categories {
			args = append(args, cat)
		}
	}
	return ` WHERE ` + strings.Join(conds, ` AND `), args
}

// GetExpensesFiltered returns non-deleted expenses filtered by property IDs and categories with pagination.
func GetExpensesFiltered(db *database.DB, propertyIDs []int64, categories []string, limit, offset int) ([]*database.Expense, error) {
	where, args := buildExpensesFilterWhere(propertyIDs, categories)
	query := `
		SELECT e.id, e.property_id, COALESCE(p.name, ''), e.title, e.category, e.amount,
			e.expense_date, e.paid_to, e.payment_method, e.notes, e.created_at, e.deleted_at
		FROM expenses e
		LEFT JOIN properties p ON e.property_id = p.id` + where + `
		ORDER BY e.expense_date DESC, e.created_at DESC`
	appendPaginationClause(&query, &args, limit, offset)
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	expenses := make([]*database.Expense, 0)
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, err
		}
		expenses = append(expenses, e)
	}
	return expenses, rows.Err()
}

// CountExpenses returns the total count of non-deleted expenses.
func CountExpenses(db *database.DB) (int, error) {
	return CountExpensesFiltered(db, nil, nil)
}

// CountExpensesFiltered returns the count of non-deleted expenses matching property IDs and categories.
func CountExpensesFiltered(db *database.DB, propertyIDs []int64, categories []string) (int, error) {
	where, args := buildExpensesFilterWhere(propertyIDs, categories)
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM expenses e`+where, args...).Scan(&count)
	return count, err
}

// GetExpensesByProperty returns non-deleted expenses for a specific property.
func GetExpensesByProperty(db *database.DB, propertyID int64) ([]*database.Expense, error) {
	rows, err := db.Query(`
		SELECT e.id, e.property_id, COALESCE(p.name, ''), e.title, e.category, e.amount,
			e.expense_date, e.paid_to, e.payment_method, e.notes, e.created_at, e.deleted_at
		FROM expenses e
		LEFT JOIN properties p ON e.property_id = p.id
		WHERE e.property_id = ? AND e.deleted_at IS NULL
		ORDER BY e.expense_date DESC, e.created_at DESC`, propertyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	expenses := make([]*database.Expense, 0)
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, err
		}
		expenses = append(expenses, e)
	}
	return expenses, rows.Err()
}

// GetExpenseByID returns a single expense by ID.
func GetExpenseByID(db *database.DB, id int64) (*database.Expense, error) {
	row := db.QueryRow(`
		SELECT e.id, e.property_id, COALESCE(p.name, ''), e.title, e.category, e.amount,
			e.expense_date, e.paid_to, e.payment_method, e.notes, e.created_at, e.deleted_at
		FROM expenses e
		LEFT JOIN properties p ON e.property_id = p.id
		WHERE e.id = ? AND e.deleted_at IS NULL`, id)
	return scanExpenseRow(row)
}

// UpdateExpense updates expense fields.
func UpdateExpense(db *database.DB, id int64, propertyID *int64, title, category string, amount int64, expenseDate, paidTo, paymentMethod, notes string) (*database.Expense, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("expense title is required")
	}
	if amount <= 0 {
		return nil, fmt.Errorf("expense amount must be positive")
	}
	if strings.TrimSpace(category) == "" {
		category = "Other"
	}
	if strings.TrimSpace(paymentMethod) == "" {
		paymentMethod = "Cash"
	}

	var propIDVal interface{}
	if propertyID != nil && *propertyID > 0 {
		propIDVal = *propertyID
	}

	res, err := db.Exec(`
		UPDATE expenses SET property_id = ?, title = ?, category = ?, amount = ?, expense_date = ?,
			paid_to = ?, payment_method = ?, notes = ?
		WHERE id = ? AND deleted_at IS NULL`,
		propIDVal, title, strings.TrimSpace(category), FloatFromPaise(amount), strings.TrimSpace(expenseDate),
		strings.TrimSpace(paidTo), strings.TrimSpace(paymentMethod), strings.TrimSpace(notes), id,
	)
	if err != nil {
		return nil, fmt.Errorf("update expense: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return GetExpenseByID(db, id)
}

// DeleteExpense soft-deletes an expense.
func DeleteExpense(db *database.DB, id int64) error {
	now := database.Now()
	res, err := db.Exec(`UPDATE expenses SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func scanExpense(rows *sql.Rows) (*database.Expense, error) {
	var e database.Expense
	var propertyID sql.NullInt64
	var amount float64
	var paidTo, paymentMethod, notes, deletedAt sql.NullString
	err := rows.Scan(
		&e.ID, &propertyID, &e.PropertyName, &e.Title, &e.Category, &amount, &e.ExpenseDate,
		&paidTo, &paymentMethod, &notes, &e.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	e.Amount = PaiseFromFloat(amount)
	if propertyID.Valid {
		v := propertyID.Int64
		e.PropertyID = &v
	}
	e.PaidTo = paidTo.String
	e.PaymentMethod = paymentMethod.String
	e.Notes = notes.String
	if deletedAt.Valid {
		e.DeletedAt = &deletedAt.String
	}
	return &e, nil
}

func scanExpenseRow(row *sql.Row) (*database.Expense, error) {
	var e database.Expense
	var propertyID sql.NullInt64
	var amount float64
	var paidTo, paymentMethod, notes, deletedAt sql.NullString
	err := row.Scan(
		&e.ID, &propertyID, &e.PropertyName, &e.Title, &e.Category, &amount, &e.ExpenseDate,
		&paidTo, &paymentMethod, &notes, &e.CreatedAt, &deletedAt,
	)
	if err != nil {
		return nil, err
	}
	e.Amount = PaiseFromFloat(amount)
	if propertyID.Valid {
		v := propertyID.Int64
		e.PropertyID = &v
	}
	e.PaidTo = paidTo.String
	e.PaymentMethod = paymentMethod.String
	e.Notes = notes.String
	if deletedAt.Valid {
		e.DeletedAt = &deletedAt.String
	}
	return &e, nil
}

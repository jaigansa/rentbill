package queries

import (
	"fmt"
	"time"

	"rentbill/internal/database"
)

// GetDashboardSummary returns financial summary for the dashboard.
func GetDashboardSummary(db *database.DB) (*database.DashboardSummary, error) {
	var summary database.DashboardSummary
	now := time.Now()
	currentMonth := now.Format("2006-01")
	today := now.Format("2006-01-02")
	prevBillingMonth := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, now.Location()).Format("2006-01")

	// Total collected (all time).
	var totalCollected float64
	err := db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM payments WHERE deleted_at IS NULL`).Scan(&totalCollected)
	if err != nil {
		return nil, fmt.Errorf("total collected: %w", err)
	}
	summary.TotalCollected = PaiseFromFloat(totalCollected)

	// Collected this month.
	var collectedThisMonth float64
	err = db.QueryRow(`
		SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE deleted_at IS NULL AND substr(payment_date, 1, 7) = ?`, currentMonth).Scan(&collectedThisMonth)
	if err != nil {
		return nil, fmt.Errorf("collected this month: %w", err)
	}
	summary.CollectedThisMonth = PaiseFromFloat(collectedThisMonth)

	// Total outstanding (sum of total_amount - paid_amount for non-carried unpaid bills).
	var totalOutstanding float64
	err = db.QueryRow(`
		SELECT COALESCE(SUM(total_amount - paid_amount), 0)
		FROM bills
		WHERE deleted_at IS NULL AND carried_to_bill_id IS NULL AND total_amount > paid_amount`).Scan(&totalOutstanding)
	if err != nil {
		return nil, fmt.Errorf("total outstanding: %w", err)
	}
	summary.TotalOutstanding = PaiseFromFloat(totalOutstanding)

	// Total expenses (all time).
	var totalExpenses float64
	err = db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE deleted_at IS NULL`).Scan(&totalExpenses)
	if err != nil {
		return nil, fmt.Errorf("total expenses: %w", err)
	}
	summary.TotalExpenses = PaiseFromFloat(totalExpenses)

	// Expenses this month.
	var expensesThisMonth float64
	err = db.QueryRow(`
		SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE deleted_at IS NULL AND substr(expense_date, 1, 7) = ?`, currentMonth).Scan(&expensesThisMonth)
	if err != nil {
		return nil, fmt.Errorf("expenses this month: %w", err)
	}
	summary.ExpensesThisMonth = PaiseFromFloat(expensesThisMonth)

	summary.NetIncome = summary.TotalCollected - summary.TotalExpenses

	// Overdue bills count (non-carried, zero-paid past due date).
	err = db.QueryRow(`
		SELECT COUNT(*) FROM bills
		WHERE deleted_at IS NULL AND carried_to_bill_id IS NULL
			AND total_amount > paid_amount AND paid_amount = 0 AND due_date < ?`, today).Scan(&summary.OverdueBillsCount)
	if err != nil {
		return nil, fmt.Errorf("overdue count: %w", err)
	}

	// Deposits held (sum of security_deposit for active, non-vacated tenants).
	var depositsHeld float64
	err = db.QueryRow(`SELECT COALESCE(SUM(security_deposit), 0) FROM tenants WHERE is_active = 1 AND COALESCE(move_out_date, '') = ''`).Scan(&depositsHeld)
	if err != nil {
		return nil, fmt.Errorf("deposits held: %w", err)
	}
	summary.DepositsHeld = PaiseFromFloat(depositsHeld)

	// Unbilled tenants: active tenants eligible for the completed billing month (matches Bills default).
	err = db.QueryRow(`
		SELECT COUNT(*) FROM tenants t
		WHERE t.is_active = 1
			AND (COALESCE(t.move_in_date, '') = '' OR substr(t.move_in_date, 1, 7) <= ?)
			AND (COALESCE(t.move_out_date, '') = '' OR substr(t.move_out_date, 1, 7) >= ?)
			AND NOT EXISTS (
				SELECT 1 FROM bills b
				WHERE b.tenant_id = t.id AND b.billing_month = ? AND COALESCE(b.bill_type, 'MONTHLY') = 'MONTHLY' AND b.deleted_at IS NULL
			)`, prevBillingMonth, prevBillingMonth, prevBillingMonth).Scan(&summary.UnbilledTenants)
	if err != nil {
		return nil, fmt.Errorf("unbilled tenants: %w", err)
	}

	return &summary, nil
}

// GetReportSummary returns the dashboard summary plus monthly and category breakdowns.
func GetReportSummary(db *database.DB) (*database.ReportSummary, error) {
	dash, err := GetDashboardSummary(db)
	if err != nil {
		return nil, err
	}

	rep := &database.ReportSummary{
		DashboardSummary:   *dash,
		MonthlyBreakdown:   make([]database.MonthlyBreakdownItem, 0),
		ExpenseByCategory:  make([]database.CategoryTotal, 0),
		CollectionByMethod: make([]database.MethodTotal, 0),
	}

	// Monthly breakdown across recent months (union of bill, payment, and expense months).
	rows, err := db.Query(`
		WITH months AS (
			SELECT billing_month AS m FROM bills WHERE deleted_at IS NULL
			UNION
			SELECT substr(payment_date, 1, 7) AS m FROM payments WHERE deleted_at IS NULL
			UNION
			SELECT substr(expense_date, 1, 7) AS m FROM expenses WHERE deleted_at IS NULL
		)
		SELECT m,
			COALESCE((SELECT SUM(rent + COALESCE(maintenance_charge, 0) + eb_amount + water_amount + COALESCE(extra_charge, 0) - discount_amount) FROM bills WHERE deleted_at IS NULL AND billing_month = months.m), 0),
			COALESCE((SELECT SUM(amount) FROM payments WHERE deleted_at IS NULL AND substr(payment_date, 1, 7) = months.m), 0),
			COALESCE((SELECT SUM(amount) FROM expenses WHERE deleted_at IS NULL AND substr(expense_date, 1, 7) = months.m), 0)
		FROM months
		WHERE m != ''
		ORDER BY m DESC
		LIMIT 12`)
	if err != nil {
		return nil, fmt.Errorf("monthly breakdown: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var item database.MonthlyBreakdownItem
		var billed, collected, expenses float64
		if err := rows.Scan(&item.Month, &billed, &collected, &expenses); err != nil {
			return nil, err
		}
		item.Billed = PaiseFromFloat(billed)
		item.Collected = PaiseFromFloat(collected)
		item.Expenses = PaiseFromFloat(expenses)
		item.Net = item.Collected - item.Expenses
		rep.MonthlyBreakdown = append(rep.MonthlyBreakdown, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Expenses by category.
	catRows, err := db.Query(`
		SELECT category, COALESCE(SUM(amount), 0)
		FROM expenses WHERE deleted_at IS NULL
		GROUP BY category
		ORDER BY SUM(amount) DESC`)
	if err != nil {
		return nil, fmt.Errorf("expense by category: %w", err)
	}
	defer catRows.Close()
	for catRows.Next() {
		var c database.CategoryTotal
		var total float64
		if err := catRows.Scan(&c.Category, &total); err != nil {
			return nil, err
		}
		c.Total = PaiseFromFloat(total)
		rep.ExpenseByCategory = append(rep.ExpenseByCategory, c)
	}
	if err := catRows.Err(); err != nil {
		return nil, err
	}

	// Collections by payment method.
	methRows, err := db.Query(`
		SELECT payment_method, COALESCE(SUM(amount), 0)
		FROM payments WHERE deleted_at IS NULL
		GROUP BY payment_method
		ORDER BY SUM(amount) DESC`)
	if err != nil {
		return nil, fmt.Errorf("collection by method: %w", err)
	}
	defer methRows.Close()
	for methRows.Next() {
		var m database.MethodTotal
		var total float64
		if err := methRows.Scan(&m.Method, &total); err != nil {
			return nil, err
		}
		m.Total = PaiseFromFloat(total)
		rep.CollectionByMethod = append(rep.CollectionByMethod, m)
	}
	if err := methRows.Err(); err != nil {
		return nil, err
	}

	return rep, nil
}

// GetReportAging returns tenant-wise outstanding amounts bucketed by days overdue,
// with optional limit/offset pagination.
func GetReportAging(db *database.DB, limit, offset int) ([]*database.AgingEntry, error) {
	args := []interface{}{}
	query := `
		SELECT t.id, t.name, COALESCE(p.name, ''), b.due_date, (b.total_amount - b.paid_amount)
		FROM bills b
		JOIN tenants t ON b.tenant_id = t.id
		LEFT JOIN properties p ON t.property_id = p.id
		WHERE b.deleted_at IS NULL
			AND b.carried_to_bill_id IS NULL
			AND b.total_amount > b.paid_amount`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	if offset > 0 {
		query += ` OFFSET ?`
		args = append(args, offset)
	}
	query += ` ORDER BY t.name ASC, b.due_date ASC`

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("aging query: %w", err)
	}
	defer rows.Close()

	todayTime, _ := time.Parse("2006-01-02", time.Now().Format("2006-01-02"))
	byTenant := make(map[int64]*database.AgingEntry)
	order := make([]int64, 0)

	for rows.Next() {
		var tid int64
		var tName, pName, dueDate string
		var unpaid float64
		if err := rows.Scan(&tid, &tName, &pName, &dueDate, &unpaid); err != nil {
			return nil, err
		}
		entry, ok := byTenant[tid]
		if !ok {
			entry = &database.AgingEntry{
				TenantID:     tid,
				TenantName:   tName,
				PropertyName: pName,
			}
			byTenant[tid] = entry
			order = append(order, tid)
		}

		daysOverdue := 0
		if dueTime, err := time.Parse("2006-01-02", dateOnly(dueDate)); err == nil {
			daysOverdue = int(todayTime.Sub(dueTime).Hours() / 24)
		}

		unpaidPaise := PaiseFromFloat(unpaid)
		switch {
		case daysOverdue <= 0:
			entry.Current += unpaidPaise
		case daysOverdue <= 30:
			entry.Overdue30 += unpaidPaise
		case daysOverdue <= 60:
			entry.Overdue60 += unpaidPaise
		default:
			entry.Overdue90 += unpaidPaise
		}
		entry.TotalOutstanding += unpaidPaise
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	entries := make([]*database.AgingEntry, 0, len(order))
	for _, tid := range order {
		entries = append(entries, byTenant[tid])
	}
	return entries, nil
}

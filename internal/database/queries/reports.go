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
	err := db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM payments WHERE deleted_at IS NULL`).Scan(&summary.TotalCollected)
	if err != nil {
		return nil, fmt.Errorf("total collected: %w", err)
	}
	summary.TotalCollected = roundINR(summary.TotalCollected)

	// Collected this month.
	err = db.QueryRow(`
		SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE deleted_at IS NULL AND substr(payment_date, 1, 7) = ?`, currentMonth).Scan(&summary.CollectedThisMonth)
	if err != nil {
		return nil, fmt.Errorf("collected this month: %w", err)
	}
	summary.CollectedThisMonth = roundINR(summary.CollectedThisMonth)

	// Total outstanding (sum of total_amount - paid_amount for non-carried unpaid bills).
	err = db.QueryRow(`
		SELECT COALESCE(SUM(total_amount - paid_amount), 0)
		FROM bills
		WHERE deleted_at IS NULL AND carried_to_bill_id IS NULL AND total_amount > paid_amount`).Scan(&summary.TotalOutstanding)
	if err != nil {
		return nil, fmt.Errorf("total outstanding: %w", err)
	}
	summary.TotalOutstanding = roundINR(summary.TotalOutstanding)

	// Total expenses (all time).
	err = db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE deleted_at IS NULL`).Scan(&summary.TotalExpenses)
	if err != nil {
		return nil, fmt.Errorf("total expenses: %w", err)
	}
	summary.TotalExpenses = roundINR(summary.TotalExpenses)

	// Expenses this month.
	err = db.QueryRow(`
		SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE deleted_at IS NULL AND substr(expense_date, 1, 7) = ?`, currentMonth).Scan(&summary.ExpensesThisMonth)
	if err != nil {
		return nil, fmt.Errorf("expenses this month: %w", err)
	}
	summary.ExpensesThisMonth = roundINR(summary.ExpensesThisMonth)

	summary.NetIncome = roundINR(summary.TotalCollected - summary.TotalExpenses)

	// Overdue bills count (non-carried, zero-paid past due date).
	err = db.QueryRow(`
		SELECT COUNT(*) FROM bills
		WHERE deleted_at IS NULL AND carried_to_bill_id IS NULL
			AND total_amount > paid_amount AND paid_amount = 0 AND due_date < ?`, today).Scan(&summary.OverdueBillsCount)
	if err != nil {
		return nil, fmt.Errorf("overdue count: %w", err)
	}

	// Deposits held (sum of security_deposit for active tenants).
	err = db.QueryRow(`SELECT COALESCE(SUM(security_deposit), 0) FROM tenants WHERE is_active = 1`).Scan(&summary.DepositsHeld)
	if err != nil {
		return nil, fmt.Errorf("deposits held: %w", err)
	}
	summary.DepositsHeld = roundINR(summary.DepositsHeld)

	// Unbilled tenants: active tenants eligible for the completed billing month (matches Bills default).
	err = db.QueryRow(`
		SELECT COUNT(*) FROM tenants t
		WHERE t.is_active = 1
			AND (COALESCE(t.move_in_date, '') = '' OR substr(t.move_in_date, 1, 7) <= ?)
			AND NOT EXISTS (
				SELECT 1 FROM bills b
				WHERE b.tenant_id = t.id AND b.billing_month = ? AND b.deleted_at IS NULL
			)`, prevBillingMonth, prevBillingMonth).Scan(&summary.UnbilledTenants)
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
		if err := rows.Scan(&item.Month, &item.Billed, &item.Collected, &item.Expenses); err != nil {
			return nil, err
		}
		item.Billed = roundINR(item.Billed)
		item.Collected = roundINR(item.Collected)
		item.Expenses = roundINR(item.Expenses)
		item.Net = roundINR(item.Collected - item.Expenses)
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
		if err := catRows.Scan(&c.Category, &c.Total); err != nil {
			return nil, err
		}
		c.Total = roundINR(c.Total)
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
		if err := methRows.Scan(&m.Method, &m.Total); err != nil {
			return nil, err
		}
		m.Total = roundINR(m.Total)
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
			AND b.total_amount > b.paid_amount
		ORDER BY t.name ASC, b.due_date ASC`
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

		switch {
		case daysOverdue <= 0:
			entry.Current = roundINR(entry.Current + unpaid)
		case daysOverdue <= 30:
			entry.Overdue30 = roundINR(entry.Overdue30 + unpaid)
		case daysOverdue <= 60:
			entry.Overdue60 = roundINR(entry.Overdue60 + unpaid)
		default:
			entry.Overdue90 = roundINR(entry.Overdue90 + unpaid)
		}
		entry.TotalOutstanding = roundINR(entry.TotalOutstanding + unpaid)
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

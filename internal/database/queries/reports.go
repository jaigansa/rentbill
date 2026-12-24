package queries

import (
	"fmt"
	"strings"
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

// GetReportSummary returns the dashboard summary plus monthly and category breakdowns (all-time).
func GetReportSummary(db *database.DB) (*database.ReportSummary, error) {
	return GetReportSummaryFiltered(db, "", "")
}

// GetReportSummaryFiltered returns financial summary, monthly breakdown, and category/method totals
// optionally bounded to an inclusive YYYY-MM-DD date range [fromDate, toDate].
func GetReportSummaryFiltered(db *database.DB, fromDate, toDate string) (*database.ReportSummary, error) {
	fromDate = strings.TrimSpace(fromDate)
	toDate = strings.TrimSpace(toDate)
	if fromDate != "" {
		if _, err := time.Parse("2006-01-02", fromDate); err != nil {
			return nil, fmt.Errorf("invalid from date (YYYY-MM-DD required)")
		}
	}
	if toDate != "" {
		if _, err := time.Parse("2006-01-02", toDate); err != nil {
			return nil, fmt.Errorf("invalid to date (YYYY-MM-DD required)")
		}
	}
	if fromDate != "" && toDate != "" && fromDate > toDate {
		return nil, fmt.Errorf("invalid date range: from date cannot be after to date")
	}

	dash, err := GetDashboardSummary(db)
	if err != nil {
		return nil, err
	}

	payCond, payArgs := buildDateRangeClause("substr(payment_date, 1, 10)", fromDate, toDate)
	expCond, expArgs := buildDateRangeClause("substr(expense_date, 1, 10)", fromDate, toDate)

	if fromDate != "" || toDate != "" {
		var collected, expenses float64
		if err := db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM payments WHERE deleted_at IS NULL`+payCond, payArgs...).Scan(&collected); err != nil {
			return nil, fmt.Errorf("filtered collected: %w", err)
		}
		if err := db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE deleted_at IS NULL`+expCond, expArgs...).Scan(&expenses); err != nil {
			return nil, fmt.Errorf("filtered expenses: %w", err)
		}
		dash.TotalCollected = PaiseFromFloat(collected)
		dash.TotalExpenses = PaiseFromFloat(expenses)
		dash.NetIncome = dash.TotalCollected - dash.TotalExpenses
	}

	rep := &database.ReportSummary{
		DashboardSummary:   *dash,
		MonthlyBreakdown:   make([]database.MonthlyBreakdownItem, 0),
		ExpenseByCategory:  make([]database.CategoryTotal, 0),
		CollectionByMethod: make([]database.MethodTotal, 0),
	}

	fromMonth, toMonth := "", ""
	if fromDate != "" {
		fromMonth = fromDate[:7]
	}
	if toDate != "" {
		toMonth = toDate[:7]
	}
	billMonthCond, billMonthArgs := buildDateRangeClause("billing_month", fromMonth, toMonth)
	monthFilterCond, monthFilterArgs := buildDateRangeClause("m", fromMonth, toMonth)
	limitClause := "LIMIT 60"
	if fromDate != "" || toDate != "" {
		limitClause = ""
	}

	// Monthly breakdown across months (union of bill, payment, and expense months).
	monthlySQL := `
		WITH months AS (
			SELECT billing_month AS m FROM bills WHERE deleted_at IS NULL` + billMonthCond + `
			UNION
			SELECT substr(payment_date, 1, 7) AS m FROM payments WHERE deleted_at IS NULL` + payCond + `
			UNION
			SELECT substr(expense_date, 1, 7) AS m FROM expenses WHERE deleted_at IS NULL` + expCond + `
		)
		SELECT m,
			COALESCE((SELECT SUM(rent + COALESCE(maintenance_charge, 0) + eb_amount + water_amount + COALESCE(extra_charge, 0) - discount_amount) FROM bills WHERE deleted_at IS NULL AND billing_month = months.m), 0),
			COALESCE((SELECT SUM(amount) FROM payments WHERE deleted_at IS NULL AND substr(payment_date, 1, 7) = months.m` + payCond + `), 0),
			COALESCE((SELECT SUM(amount) FROM expenses WHERE deleted_at IS NULL AND substr(expense_date, 1, 7) = months.m` + expCond + `), 0)
		FROM months
		WHERE m != ''` + monthFilterCond + `
		ORDER BY m DESC ` + limitClause

	var monthlyArgs []interface{}
	monthlyArgs = append(monthlyArgs, billMonthArgs...)
	monthlyArgs = append(monthlyArgs, payArgs...)
	monthlyArgs = append(monthlyArgs, expArgs...)
	monthlyArgs = append(monthlyArgs, payArgs...)
	monthlyArgs = append(monthlyArgs, expArgs...)
	monthlyArgs = append(monthlyArgs, monthFilterArgs...)

	rows, err := db.Query(monthlySQL, monthlyArgs...)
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
		FROM expenses WHERE deleted_at IS NULL`+expCond+`
		GROUP BY category
		ORDER BY SUM(amount) DESC`, expArgs...)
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
		FROM payments WHERE deleted_at IS NULL`+payCond+`
		GROUP BY payment_method
		ORDER BY SUM(amount) DESC`, payArgs...)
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
	entries, _, err := GetReportAgingWithTotal(db, limit, offset)
	return entries, err
}

// GetReportAgingWithTotal returns paginated tenant-wise aging entries plus total matching tenant count.
func GetReportAgingWithTotal(db *database.DB, limit, offset int) ([]*database.AgingEntry, int, error) {
	query := `
		SELECT t.id, t.name, COALESCE(p.name, ''), b.due_date, (b.total_amount - b.paid_amount)
		FROM bills b
		JOIN tenants t ON b.tenant_id = t.id
		LEFT JOIN properties p ON t.property_id = p.id
		WHERE b.deleted_at IS NULL
			AND b.carried_to_bill_id IS NULL
			AND b.total_amount > b.paid_amount
		ORDER BY t.name ASC, b.due_date ASC`

	rows, err := db.Query(query)
	if err != nil {
		return nil, 0, fmt.Errorf("aging query: %w", err)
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
			return nil, 0, err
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
		return nil, 0, err
	}

	totalCount := len(order)
	start := 0
	if offset > 0 {
		start = offset
		if start > totalCount {
			start = totalCount
		}
	}
	end := totalCount
	if limit > 0 && start+limit < end {
		end = start + limit
	}

	entries := make([]*database.AgingEntry, 0, end-start)
	for _, tid := range order[start:end] {
		entries = append(entries, byTenant[tid])
	}
	return entries, totalCount, nil
}

func buildDateRangeClause(expr, fromVal, toVal string) (string, []interface{}) {
	var clauses string
	var args []interface{}
	if fromVal != "" {
		clauses += " AND " + expr + " >= ?"
		args = append(args, fromVal)
	}
	if toVal != "" {
		clauses += " AND " + expr + " <= ?"
		args = append(args, toVal)
	}
	return clauses, args
}

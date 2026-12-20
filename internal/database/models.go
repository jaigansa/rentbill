package database

// Property represents a rental property.
type Property struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	DefaultRent int64  `json:"default_rent"` // paise
	CreatedAt   string `json:"created_at"`
}

// Tenant represents a renter linked to a property.
type Tenant struct {
	ID                   int64   `json:"id"`
	Name                 string  `json:"name"`
	Phone                string  `json:"phone"`
	Email                string  `json:"email"`
	PropertyID           int64   `json:"property_id"`
	PropertyName         string  `json:"property_name,omitempty"`
	Rent                 int64   `json:"rent"`               // paise
	MaintenanceCharge    int64   `json:"maintenance_charge"` // paise
	MoveInDate           string  `json:"move_in_date"`
	MoveOutDate          string  `json:"move_out_date"`
	SecurityDeposit      int64   `json:"security_deposit"` // paise
	OpeningArrear        int64   `json:"opening_arrear"`   // paise
	EBRate               int64   `json:"eb_rate"`          // paise per unit
	EBLastReading        float64 `json:"eb_last_reading"`
	WaterMode            string  `json:"water_mode"`  // "fixed" or "unit"
	WaterFixed           int64   `json:"water_fixed"` // paise
	WaterRate            int64   `json:"water_rate"`  // paise per unit
	WaterLastReading     float64 `json:"water_last_reading"`
	PaymentUPI           string  `json:"payment_upi"`
	PaymentAccountHolder string  `json:"payment_account_holder"`
	PaymentBankName      string  `json:"payment_bank_name"`
	PaymentAccountNo     string  `json:"payment_account_no"`
	PaymentIFSC          string  `json:"payment_ifsc"`
	IsActive             bool    `json:"is_active"`
	CreatedAt            string  `json:"created_at"`
}

// Bill represents a monthly rent bill for a tenant.
type Bill struct {
	ID                  int64   `json:"id"`
	BillNumber          string  `json:"bill_number"`
	TenantID            int64   `json:"tenant_id"`
	TenantName          string  `json:"tenant_name,omitempty"`
	PropertyID          int64   `json:"property_id"`
	PropertyName        string  `json:"property_name,omitempty"`
	BillingMonth        string  `json:"billing_month"`
	BillType            string  `json:"bill_type"`   // "MONTHLY" or "VACATE"
	VacateDate          string  `json:"vacate_date"` // YYYY-MM-DD for VACATE bills
	IssueDate           string  `json:"issue_date"`
	DueDate             string  `json:"due_date"`
	Rent                int64   `json:"rent"`               // paise
	MaintenanceCharge   int64   `json:"maintenance_charge"` // paise
	EBPrevReading       float64 `json:"eb_prev_reading"`
	EBCurrReading       float64 `json:"eb_curr_reading"`
	EBUnits             float64 `json:"eb_units"`
	EBRate              int64   `json:"eb_rate"`    // paise per unit
	EBAmount            int64   `json:"eb_amount"`  // paise
	WaterMode           string  `json:"water_mode"` // "fixed" or "unit"
	WaterPrevReading    float64 `json:"water_prev_reading"`
	WaterCurrReading    float64 `json:"water_curr_reading"`
	WaterUnits          float64 `json:"water_units"`
	WaterRate           int64   `json:"water_rate"`   // paise per unit
	WaterAmount         int64   `json:"water_amount"` // paise
	ExtraCharge         int64   `json:"extra_charge"` // paise
	ExtraChargeNote     string  `json:"extra_charge_note"`
	PreviousBalance     int64   `json:"previous_balance"` // paise
	DiscountAmount      int64   `json:"discount_amount"`  // paise
	DepositAdjusted     int64   `json:"deposit_adjusted"` // paise (security deposit applied to dues)
	DepositRefund       int64   `json:"deposit_refund"`   // paise (remaining deposit refundable)
	TotalAmount         int64   `json:"total_amount"`     // paise
	PaidAmount          int64   `json:"paid_amount"`      // paise
	Status              string  `json:"status"`           // DRAFT, SENT, PARTIAL, PAID, OVERDUE, CARRIED
	Notes               string  `json:"notes"`
	CarriedToBillID     *int64  `json:"carried_to_bill_id,omitempty"`
	CarriedToBillNumber string  `json:"carried_to_bill_number,omitempty"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           string  `json:"updated_at"`
	DeletedAt           *string `json:"deleted_at"`
}

// Payment represents a collection entry against a bill.
type Payment struct {
	ID            int64   `json:"id"`
	BillID        int64   `json:"bill_id"`
	Amount        int64   `json:"amount"` // paise
	PaymentDate   string  `json:"payment_date"`
	PaymentMethod string  `json:"payment_method"` // UPI, Bank, Cash, Cheque
	ReferenceNo   string  `json:"reference_no"`
	Notes         string  `json:"notes"`
	CreatedAt     string  `json:"created_at"`
	DeletedAt     *string `json:"deleted_at"`
}

// Expense represents a property expense.
type Expense struct {
	ID            int64   `json:"id"`
	PropertyID    *int64  `json:"property_id"`
	PropertyName  string  `json:"property_name,omitempty"`
	Title         string  `json:"title"`
	Category      string  `json:"category"`
	Amount        int64   `json:"amount"` // paise
	ExpenseDate   string  `json:"expense_date"`
	PaidTo        string  `json:"paid_to"`
	PaymentMethod string  `json:"payment_method"`
	Notes         string  `json:"notes"`
	CreatedAt     string  `json:"created_at"`
	DeletedAt     *string `json:"deleted_at"`
}

// LedgerEntry is a single row in a tenant's ledger (bill or payment).
type LedgerEntry struct {
	ID          int64  `json:"id"`
	Type        string `json:"type"` // "bill", "payment", or "opening"
	BillNumber  string `json:"bill_number"`
	Month       string `json:"month"`
	Date        string `json:"date"`
	Amount      int64  `json:"amount"`  // paise
	Paid        int64  `json:"paid"`    // paise
	Balance     int64  `json:"balance"` // paise
	Description string `json:"description"`
}

// TenantLedger is the full ledger for a tenant.
type TenantLedger struct {
	TenantID    int64         `json:"tenant_id"`
	TenantName  string        `json:"tenant_name"`
	Entries     []LedgerEntry `json:"entries"`
	Outstanding int64         `json:"outstanding"` // paise
}

// UtilityCharges holds EB (electricity), Water, and Maintenance billing fields for creating/updating bills.
type UtilityCharges struct {
	MaintenanceCharge int64   `json:"maintenance_charge"` // paise
	EBPrevReading     float64 `json:"eb_prev_reading"`
	EBCurrReading     float64 `json:"eb_curr_reading"`
	EBUnits           float64 `json:"eb_units"`
	EBRate            int64   `json:"eb_rate"`    // paise per unit
	EBAmount          int64   `json:"eb_amount"`  // paise
	WaterMode         string  `json:"water_mode"` // "fixed" or "unit"
	WaterPrevReading  float64 `json:"water_prev_reading"`
	WaterCurrReading  float64 `json:"water_curr_reading"`
	WaterUnits        float64 `json:"water_units"`
	WaterRate         int64   `json:"water_rate"`   // paise per unit
	WaterAmount       int64   `json:"water_amount"` // paise
	ExtraCharge       int64   `json:"extra_charge"` // paise
	ExtraChargeNote   string  `json:"extra_charge_note"`
}

// BatchBillEntry is a single tenant's data for monthly batch billing.
type BatchBillEntry struct {
	TenantID       int64  `json:"tenant_id"`
	Rent           int64  `json:"rent"`            // paise
	DiscountAmount int64  `json:"discount_amount"` // paise
	Notes          string `json:"notes"`
	UtilityCharges
}

// BatchBillPreviewItem is the preview result for one tenant before billing.
type BatchBillPreviewItem struct {
	TenantID          int64   `json:"tenant_id"`
	TenantName        string  `json:"tenant_name"`
	PropertyName      string  `json:"property_name"`
	Rent              int64   `json:"rent"`               // paise
	MaintenanceCharge int64   `json:"maintenance_charge"` // paise
	EBPrevReading     float64 `json:"eb_prev_reading"`
	EBRate            int64   `json:"eb_rate"` // paise per unit
	WaterMode         string  `json:"water_mode"`
	WaterPrevReading  float64 `json:"water_prev_reading"`
	WaterRate         int64   `json:"water_rate"`         // paise per unit
	WaterFixed        int64   `json:"water_fixed"`        // paise
	WaterAmount       int64   `json:"water_amount"`       // paise
	CreditNoteAmount  int64   `json:"credit_note_amount"` // paise
	PreviousBalance   int64   `json:"previous_balance"`   // paise
	TotalDue          int64   `json:"total_due"`          // paise
	AlreadyBilled     bool    `json:"already_billed"`
}

// DashboardSummary is the high-level financial summary for the dashboard.
type DashboardSummary struct {
	TotalCollected     int64 `json:"total_collected"`      // paise
	CollectedThisMonth int64 `json:"collected_this_month"` // paise
	TotalOutstanding   int64 `json:"total_outstanding"`    // paise
	TotalExpenses      int64 `json:"total_expenses"`       // paise
	ExpensesThisMonth  int64 `json:"expenses_this_month"`  // paise
	NetIncome          int64 `json:"net_income"`           // paise
	OverdueBillsCount  int   `json:"overdue_bills_count"`
	UnbilledTenants    int   `json:"unbilled_tenants"`
	DepositsHeld       int64 `json:"deposits_held"` // paise
}

// ReportSummary extends DashboardSummary with monthly and category breakdowns.
type ReportSummary struct {
	DashboardSummary
	MonthlyBreakdown   []MonthlyBreakdownItem `json:"monthly_breakdown"`
	ExpenseByCategory  []CategoryTotal        `json:"expense_by_category"`
	CollectionByMethod []MethodTotal          `json:"collection_by_method"`
}

// MonthlyBreakdownItem holds collected vs expenses vs billed for one YYYY-MM month.
type MonthlyBreakdownItem struct {
	Month     string `json:"month"`
	Billed    int64  `json:"billed"`    // paise
	Collected int64  `json:"collected"` // paise
	Expenses  int64  `json:"expenses"`  // paise
	Net       int64  `json:"net"`       // paise
}

// CategoryTotal aggregates expenses by category.
type CategoryTotal struct {
	Category string `json:"category"`
	Total    int64  `json:"total"` // paise
}

// MethodTotal aggregates collections by payment method.
type MethodTotal struct {
	Method string `json:"method"`
	Total  int64  `json:"total"` // paise
}

// AgingEntry is a tenant-wise outstanding entry for the aging report.
type AgingEntry struct {
	TenantID         int64  `json:"tenant_id"`
	TenantName       string `json:"tenant_name"`
	PropertyName     string `json:"property_name"`
	Current          int64  `json:"current"`           // paise, not yet past due
	Overdue30        int64  `json:"overdue_30"`        // paise, 1-30 days overdue
	Overdue60        int64  `json:"overdue_60"`        // paise, 31-60 days overdue
	Overdue90        int64  `json:"overdue_90"`        // paise, 61+ days overdue
	TotalOutstanding int64  `json:"total_outstanding"` // paise
}

// VacateBillPreview holds pre-calculated fields for a tenant's vacate / move-out settlement bill.
type VacateBillPreview struct {
	TenantID          int64   `json:"tenant_id"`
	TenantName        string  `json:"tenant_name"`
	PropertyID        int64   `json:"property_id"`
	PropertyName      string  `json:"property_name"`
	MoveInDate        string  `json:"move_in_date"`
	VacateDate        string  `json:"vacate_date"`
	BillingMonth      string  `json:"billing_month"`
	DaysInMonth       int     `json:"days_in_month"`
	DaysStayed        int     `json:"days_stayed"`
	FullMonthlyRent   int64   `json:"full_monthly_rent"`  // paise
	ProratedRent      int64   `json:"prorated_rent"`      // paise
	MaintenanceCharge int64   `json:"maintenance_charge"` // paise
	EBPrevReading     float64 `json:"eb_prev_reading"`
	EBRate            int64   `json:"eb_rate"` // paise per unit
	WaterMode         string  `json:"water_mode"`
	WaterPrevReading  float64 `json:"water_prev_reading"`
	WaterRate         int64   `json:"water_rate"`         // paise per unit
	WaterFixed        int64   `json:"water_fixed"`        // paise
	WaterAmount       int64   `json:"water_amount"`       // paise
	PreviousBalance   int64   `json:"previous_balance"`   // paise
	CreditNoteAmount  int64   `json:"credit_note_amount"` // paise
	SecurityDeposit   int64   `json:"security_deposit"`   // paise
	GrossDue          int64   `json:"gross_due"`          // paise (before credit/deposit)
	DepositAdjusted   int64   `json:"deposit_adjusted"`   // paise
	DepositRefund     int64   `json:"deposit_refund"`     // paise
	NetPayable        int64   `json:"net_payable"`        // paise
	HasMonthlyBill    bool    `json:"has_monthly_bill"`
	HasVacateBill     bool    `json:"has_vacate_bill"`
	IsActive          bool    `json:"is_active"`
}

// VacateBillRequest holds input parameters to generate a tenant vacate settlement bill.
type VacateBillRequest struct {
	VacateDate       string `json:"vacate_date"`   // YYYY-MM-DD
	BillingMonth     string `json:"billing_month"` // YYYY-MM (defaults to vacate_date month)
	DueDate          string `json:"due_date"`
	Rent             int64  `json:"rent"` // paise (prorated or custom)
	DiscountAmount   int64  `json:"discount_amount"`
	ApplyDeposit     bool   `json:"apply_deposit"`     // offset tenant security deposit against dues
	DeactivateTenant bool   `json:"deactivate_tenant"` // mark tenant is_active = 0
	Notes            string `json:"notes"`
	UtilityCharges
}

// CreditNote represents a credit note issued to a tenant (e.g., for deposit refund or adjustment).
type CreditNote struct {
	ID           int64   `json:"id"`
	CreditNumber string  `json:"credit_number"`
	TenantID     int64   `json:"tenant_id"`
	TenantName   string  `json:"tenant_name,omitempty"`
	PropertyID   int64   `json:"property_id"`
	PropertyName string  `json:"property_name,omitempty"`
	BillID       *int64  `json:"bill_id"`
	Amount       int64   `json:"amount"` // paise
	Reason       string  `json:"reason"`
	IssueDate    string  `json:"issue_date"`
	Status       string  `json:"status"` // ACTIVE, APPLIED, VOID
	CreatedAt    string  `json:"created_at"`
	DeletedAt    *string `json:"deleted_at"`
}

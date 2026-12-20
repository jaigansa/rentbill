package database

// Property represents a rental property.
type Property struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Address     string  `json:"address"`
	DefaultRent float64 `json:"default_rent"`
	CreatedAt   string  `json:"created_at"`
}

// Tenant represents a renter linked to a property.
type Tenant struct {
	ID                int64   `json:"id"`
	Name              string  `json:"name"`
	Phone             string  `json:"phone"`
	Email             string  `json:"email"`
	PropertyID        int64   `json:"property_id"`
	PropertyName      string  `json:"property_name,omitempty"`
	Rent              float64 `json:"rent"`
	MaintenanceCharge float64 `json:"maintenance_charge"`
	MoveInDate        string  `json:"move_in_date"`
	SecurityDeposit   float64 `json:"security_deposit"`
	OpeningArrear     float64 `json:"opening_arrear"`
	EBRate            float64 `json:"eb_rate"`
	EBLastReading     float64 `json:"eb_last_reading"`
	WaterMode         string  `json:"water_mode"` // "fixed" or "unit"
	WaterFixed        float64 `json:"water_fixed"`
	WaterRate         float64 `json:"water_rate"`
	WaterLastReading  float64 `json:"water_last_reading"`
	PaymentUPI        string  `json:"payment_upi"`
	PaymentBankName   string  `json:"payment_bank_name"`
	PaymentAccountNo  string  `json:"payment_account_no"`
	PaymentIFSC       string  `json:"payment_ifsc"`
	IsActive          bool    `json:"is_active"`
	CreatedAt         string  `json:"created_at"`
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
	IssueDate           string  `json:"issue_date"`
	DueDate             string  `json:"due_date"`
	Rent                float64 `json:"rent"`
	MaintenanceCharge   float64 `json:"maintenance_charge"`
	EBPrevReading       float64 `json:"eb_prev_reading"`
	EBCurrReading       float64 `json:"eb_curr_reading"`
	EBUnits             float64 `json:"eb_units"`
	EBRate              float64 `json:"eb_rate"`
	EBAmount            float64 `json:"eb_amount"`
	WaterMode           string  `json:"water_mode"` // "fixed" or "unit"
	WaterPrevReading    float64 `json:"water_prev_reading"`
	WaterCurrReading    float64 `json:"water_curr_reading"`
	WaterUnits          float64 `json:"water_units"`
	WaterRate           float64 `json:"water_rate"`
	WaterAmount         float64 `json:"water_amount"`
	ExtraCharge         float64 `json:"extra_charge"`
	ExtraChargeNote     string  `json:"extra_charge_note"`
	PreviousBalance     float64 `json:"previous_balance"`
	DiscountAmount      float64 `json:"discount_amount"`
	TotalAmount         float64 `json:"total_amount"`
	PaidAmount          float64 `json:"paid_amount"`
	Status              string  `json:"status"` // DRAFT, SENT, PARTIAL, PAID, OVERDUE, CARRIED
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
	Amount        float64 `json:"amount"`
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
	Amount        float64 `json:"amount"`
	ExpenseDate   string  `json:"expense_date"`
	PaidTo        string  `json:"paid_to"`
	PaymentMethod string  `json:"payment_method"`
	Notes         string  `json:"notes"`
	CreatedAt     string  `json:"created_at"`
	DeletedAt     *string `json:"deleted_at"`
}

// LedgerEntry is a single row in a tenant's ledger (bill or payment).
type LedgerEntry struct {
	ID          int64   `json:"id"`
	Type        string  `json:"type"` // "bill", "payment", or "opening"
	BillNumber  string  `json:"bill_number"`
	Month       string  `json:"month"`
	Date        string  `json:"date"`
	Amount      float64 `json:"amount"`
	Paid        float64 `json:"paid"`
	Balance     float64 `json:"balance"`
	Description string  `json:"description"`
}

// TenantLedger is the full ledger for a tenant.
type TenantLedger struct {
	TenantID    int64         `json:"tenant_id"`
	TenantName  string        `json:"tenant_name"`
	Entries     []LedgerEntry `json:"entries"`
	Outstanding float64       `json:"outstanding"`
}

// UtilityCharges holds EB (electricity), Water, and Maintenance billing fields for creating/updating bills.
type UtilityCharges struct {
	MaintenanceCharge float64 `json:"maintenance_charge"`
	EBPrevReading     float64 `json:"eb_prev_reading"`
	EBCurrReading     float64 `json:"eb_curr_reading"`
	EBUnits           float64 `json:"eb_units"`
	EBRate            float64 `json:"eb_rate"`
	EBAmount          float64 `json:"eb_amount"`
	WaterMode         string  `json:"water_mode"` // "fixed" or "unit"
	WaterPrevReading  float64 `json:"water_prev_reading"`
	WaterCurrReading  float64 `json:"water_curr_reading"`
	WaterUnits        float64 `json:"water_units"`
	WaterRate         float64 `json:"water_rate"`
	WaterAmount       float64 `json:"water_amount"`
	ExtraCharge       float64 `json:"extra_charge"`
	ExtraChargeNote   string  `json:"extra_charge_note"`
}

// BatchBillEntry is a single tenant's data for monthly batch billing.
type BatchBillEntry struct {
	TenantID       int64   `json:"tenant_id"`
	Rent           float64 `json:"rent"`
	DiscountAmount float64 `json:"discount_amount"`
	Notes          string  `json:"notes"`
	UtilityCharges
}

// BatchBillPreviewItem is the preview result for one tenant before billing.
type BatchBillPreviewItem struct {
	TenantID          int64   `json:"tenant_id"`
	TenantName        string  `json:"tenant_name"`
	PropertyName      string  `json:"property_name"`
	Rent              float64 `json:"rent"`
	MaintenanceCharge float64 `json:"maintenance_charge"`
	EBPrevReading     float64 `json:"eb_prev_reading"`
	EBRate            float64 `json:"eb_rate"`
	WaterMode         string  `json:"water_mode"`
	WaterPrevReading  float64 `json:"water_prev_reading"`
	WaterRate         float64 `json:"water_rate"`
	WaterFixed        float64 `json:"water_fixed"`
	WaterAmount       float64 `json:"water_amount"`
	CreditNoteAmount  float64 `json:"credit_note_amount"`
	PreviousBalance   float64 `json:"previous_balance"`
	TotalDue          float64 `json:"total_due"`
	AlreadyBilled     bool    `json:"already_billed"`
}

// DashboardSummary is the high-level financial summary for the dashboard.
type DashboardSummary struct {
	TotalCollected     float64 `json:"total_collected"`
	CollectedThisMonth float64 `json:"collected_this_month"`
	TotalOutstanding   float64 `json:"total_outstanding"`
	TotalExpenses      float64 `json:"total_expenses"`
	ExpensesThisMonth  float64 `json:"expenses_this_month"`
	NetIncome          float64 `json:"net_income"`
	OverdueBillsCount  int     `json:"overdue_bills_count"`
	UnbilledTenants    int     `json:"unbilled_tenants"`
	DepositsHeld       float64 `json:"deposits_held"`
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
	Month     string  `json:"month"`
	Billed    float64 `json:"billed"`
	Collected float64 `json:"collected"`
	Expenses  float64 `json:"expenses"`
	Net       float64 `json:"net"`
}

// CategoryTotal aggregates expenses by category.
type CategoryTotal struct {
	Category string  `json:"category"`
	Total    float64 `json:"total"`
}

// MethodTotal aggregates collections by payment method.
type MethodTotal struct {
	Method string  `json:"method"`
	Total  float64 `json:"total"`
}

// AgingEntry is a tenant-wise outstanding entry for the aging report.
type AgingEntry struct {
	TenantID         int64   `json:"tenant_id"`
	TenantName       string  `json:"tenant_name"`
	PropertyName     string  `json:"property_name"`
	Current          float64 `json:"current"`    // not yet past due
	Overdue30        float64 `json:"overdue_30"` // 1-30 days overdue
	Overdue60        float64 `json:"overdue_60"` // 31-60 days overdue
	Overdue90        float64 `json:"overdue_90"` // 61+ days overdue
	TotalOutstanding float64 `json:"total_outstanding"`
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
	Amount       float64 `json:"amount"`
	Reason       string  `json:"reason"`
	IssueDate    string  `json:"issue_date"`
	Status       string  `json:"status"` // ACTIVE, APPLIED, VOID
	CreatedAt    string  `json:"created_at"`
	DeletedAt    *string `json:"deleted_at"`
}

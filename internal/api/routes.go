package api

import (
	"net/http"
)

// RegisterRoutes registers all API routes on the mux.
// All data routes are wrapped with SecurityMiddleware + AuthMiddleware.
func RegisterRoutes(s *Server, mux *http.ServeMux) {
	// Public (no auth)
	mux.HandleFunc("GET /api/health", handleHealth)

	// PIN / session (token-protected if -token is set, behind SecurityMiddleware)
	mux.HandleFunc("GET /api/auth/status", TokenMiddleware(s.handleAuthStatus, s))
	mux.HandleFunc("POST /api/auth/verify", TokenMiddleware(s.handleAuthVerify, s))
	mux.HandleFunc("POST /api/auth/set-pin", TokenMiddleware(s.handleAuthSetPIN, s))
	mux.HandleFunc("POST /api/auth/disable-pin", TokenMiddleware(s.handleAuthDisablePIN, s))
	mux.HandleFunc("POST /api/auth/logout", TokenMiddleware(s.handleAuthLogout, s))

	// Protected routes (AuthMiddleware checks app token + PIN session when enabled)
	mux.HandleFunc("GET /api/info", AuthMiddleware(s.handleInfo, s))
	mux.HandleFunc("GET /api/dashboard", AuthMiddleware(s.handleDashboard, s))
	mux.HandleFunc("GET /api/properties", AuthMiddleware(s.handleProperties, s))
	mux.HandleFunc("POST /api/properties", AuthMiddleware(s.handleProperties, s))
	mux.HandleFunc("GET /api/properties/{id}", AuthMiddleware(s.handlePropertyDetail, s))
	mux.HandleFunc("PUT /api/properties/{id}", AuthMiddleware(s.handlePropertyDetail, s))
	mux.HandleFunc("DELETE /api/properties/{id}", AuthMiddleware(s.handlePropertyDetail, s))
	mux.HandleFunc("GET /api/properties/{id}/tenants", AuthMiddleware(s.handlePropertyTenants, s))
	mux.HandleFunc("GET /api/properties/{id}/expenses", AuthMiddleware(s.handlePropertyExpenses, s))

	mux.HandleFunc("GET /api/tenants", AuthMiddleware(s.handleTenants, s))
	mux.HandleFunc("POST /api/tenants", AuthMiddleware(s.handleTenants, s))
	mux.HandleFunc("GET /api/tenants/{id}", AuthMiddleware(s.handleTenantDetail, s))
	mux.HandleFunc("PUT /api/tenants/{id}", AuthMiddleware(s.handleTenantDetail, s))
	mux.HandleFunc("DELETE /api/tenants/{id}", AuthMiddleware(s.handleTenantDetail, s))
	mux.HandleFunc("GET /api/tenants/{id}/bills", AuthMiddleware(s.handleTenantBills, s))
	mux.HandleFunc("GET /api/tenants/{id}/ledger", AuthMiddleware(s.handleTenantLedger, s))
	mux.HandleFunc("GET /api/tenants/{id}/vacate/preview", AuthMiddleware(s.handleTenantVacatePreview, s))
	mux.HandleFunc("POST /api/tenants/{id}/vacate", AuthMiddleware(s.handleTenantVacate, s))

	mux.HandleFunc("GET /api/bills", AuthMiddleware(s.handleBills, s))
	mux.HandleFunc("POST /api/bills", AuthMiddleware(s.handleBills, s))
	mux.HandleFunc("GET /api/bills/batch/preview", AuthMiddleware(s.handleBatchPreview, s))
	mux.HandleFunc("POST /api/bills/batch", AuthMiddleware(s.handleBatchCreateBills, s))
	mux.HandleFunc("GET /api/bills/{id}", AuthMiddleware(s.handleBillDetail, s))
	mux.HandleFunc("PUT /api/bills/{id}", AuthMiddleware(s.handleBillDetail, s))
	mux.HandleFunc("DELETE /api/bills/{id}", AuthMiddleware(s.handleBillDetail, s))
	mux.HandleFunc("POST /api/bills/{id}/send", AuthMiddleware(s.handleBillSend, s))
	mux.HandleFunc("GET /api/bills/{id}/payments", AuthMiddleware(s.handleBillPayments, s))
	mux.HandleFunc("POST /api/bills/{id}/payments", AuthMiddleware(s.handleBillPayments, s))
	mux.HandleFunc("POST /api/bills/{id}/print", AuthMiddleware(s.handleBillPrint, s))

	mux.HandleFunc("GET /api/payments", AuthMiddleware(s.handlePayments, s))
	mux.HandleFunc("POST /api/payments", AuthMiddleware(s.handlePayments, s))
	mux.HandleFunc("GET /api/payments/{id}", AuthMiddleware(s.handlePaymentDetail, s))
	mux.HandleFunc("PUT /api/payments/{id}", AuthMiddleware(s.handlePaymentDetail, s))
	mux.HandleFunc("DELETE /api/payments/{id}", AuthMiddleware(s.handlePaymentDetail, s))

	mux.HandleFunc("GET /api/expenses", AuthMiddleware(s.handleExpenses, s))
	mux.HandleFunc("POST /api/expenses", AuthMiddleware(s.handleExpenses, s))
	mux.HandleFunc("GET /api/expenses/{id}", AuthMiddleware(s.handleExpenseDetail, s))
	mux.HandleFunc("PUT /api/expenses/{id}", AuthMiddleware(s.handleExpenseDetail, s))
	mux.HandleFunc("DELETE /api/expenses/{id}", AuthMiddleware(s.handleExpenseDetail, s))

	mux.HandleFunc("GET /api/credit-notes", AuthMiddleware(s.handleCreditNotes, s))
	mux.HandleFunc("POST /api/credit-notes", AuthMiddleware(s.handleCreditNotes, s))
	mux.HandleFunc("GET /api/credit-notes/{id}", AuthMiddleware(s.handleCreditNoteDetail, s))
	mux.HandleFunc("PUT /api/credit-notes/{id}", AuthMiddleware(s.handleCreditNoteDetail, s))
	mux.HandleFunc("DELETE /api/credit-notes/{id}", AuthMiddleware(s.handleCreditNoteDetail, s))

	mux.HandleFunc("GET /api/reports/summary", AuthMiddleware(s.handleReportSummary, s))
	mux.HandleFunc("GET /api/reports/aging", AuthMiddleware(s.handleReportAging, s))

	mux.HandleFunc("GET /api/settings", AuthMiddleware(s.handleSettings, s))
	mux.HandleFunc("POST /api/settings", AuthMiddleware(s.handleSettings, s))
	mux.HandleFunc("POST /api/settings/db-path", AuthMiddleware(s.handleSettingsDBPath, s))
	mux.HandleFunc("POST /api/settings/test-printer", AuthMiddleware(s.handleTestPrinter, s))

	mux.HandleFunc("GET /api/backup/export", AuthMiddleware(s.handleBackupExport, s))
	mux.HandleFunc("POST /api/backup/restore", AuthMiddleware(s.handleBackupRestore, s))

	// Static file server (embedded PWA) - catch-all for all other GET paths.
	mux.HandleFunc("GET /{path...}", s.handleStatic)
}

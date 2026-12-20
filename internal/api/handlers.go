package api

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"rentbill/internal/database"
	"rentbill/internal/database/queries"
	"rentbill/internal/printer"
)

const (
	maxBodyBytes       = 1 << 20  // 1 MB
	maxBackupBodyBytes = 16 << 20 // 16 MB
)

func readLimitedBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return io.ReadAll(r.Body)
}

func sendDBError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		sendError(w, http.StatusNotFound, "not found")
	case errors.Is(err, queries.ErrDuplicateBill), errors.Is(err, queries.ErrDuplicateVacateBill):
		sendError(w, http.StatusConflict, err.Error())
	case errors.Is(err, queries.ErrBillHasPayments):
		sendError(w, http.StatusBadRequest, err.Error())
	default:
		msg := err.Error()
		if strings.Contains(msg, "required") ||
			strings.Contains(msg, "cannot be negative") ||
			strings.Contains(msg, "cannot be less than") ||
			strings.Contains(msg, "water_mode") ||
			strings.Contains(msg, "must be positive") ||
			strings.Contains(msg, "invalid") ||
			strings.Contains(msg, "YYYY-MM") ||
			strings.Contains(msg, "not found") ||
			strings.Contains(msg, "no property") ||
			strings.Contains(msg, "cannot delete") {
			sendError(w, http.StatusBadRequest, msg)
			return
		}
		sendError(w, http.StatusInternalServerError, msg)
	}
}

// parsePagination reads limit and offset query params, defaulting to 0 (no limit).
func parsePagination(r *http.Request) (limit, offset int) {
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			offset = n
		}
	}
	return
}

// flexFloat unmarshals either a JSON number or a numeric string.
type flexFloat struct {
	val float64
	set bool
}

func (f *flexFloat) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return nil
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		if strings.TrimSpace(unq) == "" {
			return nil
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(unq), 64)
		if err != nil {
			return err
		}
		f.val = v
		f.set = true
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	f.val = v
	f.set = true
	return nil
}

// ---- Health & Info ----

func handleHealth(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, http.StatusOK, map[string]string{"status": "ok", "app": "rentbill"})
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	dbPath, locked := s.GetDBInfo()
	var sizeBytes int64
	if dbPath != "" {
		if info, err := os.Stat(dbPath); err == nil {
			sizeBytes = info.Size()
		}
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"is_lan_shared":   s.IsLANShared,
		"port":            s.StaticPort,
		"lan_urls":        s.LANURLs,
		"db_path":         dbPath,
		"default_db_path": database.DefaultDBPath(),
		"db_size_bytes":   sizeBytes,
		"db_path_locked":  locked,
	})
}

// ---- Auth ----

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	enabled, err := queries.IsPINEnabled(s.GetDB())
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	authenticated := !enabled
	if enabled {
		if ok, err := queries.ValidateSession(s.GetDB(), extractSessionToken(r)); err == nil && ok {
			authenticated = true
		}
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"pin_enabled":   enabled,
		"authenticated": authenticated,
	})
}

func (s *Server) handleAuthVerify(w http.ResponseWriter, r *http.Request) {
	if allowed, retryAfter := s.checkPINRateLimit(); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
		sendError(w, http.StatusTooManyRequests, fmt.Sprintf("too many failed attempts; try again in %ds", int(retryAfter.Seconds())+1))
		return
	}

	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		PIN string `json:"pin"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}

	ok, err := queries.VerifyPIN(s.GetDB(), req.PIN)
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		s.recordPINFailure()
		sendError(w, http.StatusUnauthorized, "invalid pin")
		return
	}

	s.resetPINFailures()
	token := generateSessionToken()
	if err := queries.CreateSession(s.GetDB(), token); err != nil {
		sendError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "rentbill_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		MaxAge:   30 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
	})

	sendJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"token":  token,
	})
}

func (s *Server) requireAuthOrCurrentPIN(r *http.Request, currentPIN string) (bool, int, string) {
	enabled, err := queries.IsPINEnabled(s.GetDB())
	if err != nil {
		return false, http.StatusInternalServerError, err.Error()
	}
	if !enabled {
		return true, http.StatusOK, ""
	}
	if ok, err := queries.ValidateSession(s.GetDB(), extractSessionToken(r)); err == nil && ok {
		return true, http.StatusOK, ""
	}
	if currentPIN != "" {
		if allowed, retryAfter := s.checkPINRateLimit(); !allowed {
			return false, http.StatusTooManyRequests, fmt.Sprintf("too many failed attempts; try again in %ds", int(retryAfter.Seconds())+1)
		}
		if ok, err := queries.VerifyPIN(s.GetDB(), currentPIN); err == nil && ok {
			s.resetPINFailures()
			return true, http.StatusOK, ""
		}
		s.recordPINFailure()
	}
	return false, http.StatusUnauthorized, "authentication required"
}

func (s *Server) handleAuthSetPIN(w http.ResponseWriter, r *http.Request) {
	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		PIN        string `json:"pin"`
		CurrentPIN string `json:"current_pin"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}

	if ok, code, msg := s.requireAuthOrCurrentPIN(r, req.CurrentPIN); !ok {
		sendError(w, code, msg)
		return
	}

	if err := queries.SetPIN(s.GetDB(), req.PIN); err != nil {
		sendError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Automatically issue an authenticated session so the current user isn't locked out immediately.
	token := generateSessionToken()
	if err := queries.CreateSession(s.GetDB(), token); err == nil {
		http.SetCookie(w, &http.Cookie{
			Name:     "rentbill_session",
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			MaxAge:   30 * 24 * 3600,
			SameSite: http.SameSiteLaxMode,
		})
	}

	sendJSON(w, http.StatusOK, map[string]string{
		"status": "pin_set",
		"token":  token,
	})
}

func (s *Server) handleAuthDisablePIN(w http.ResponseWriter, r *http.Request) {
	body, _ := readLimitedBody(w, r, maxBodyBytes)
	var req struct {
		CurrentPIN string `json:"current_pin"`
		PIN        string `json:"pin"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &req)
	}
	cur := req.CurrentPIN
	if cur == "" {
		cur = req.PIN
	}
	if ok, code, msg := s.requireAuthOrCurrentPIN(r, cur); !ok {
		sendError(w, code, msg)
		return
	}

	if err := queries.DisablePIN(s.GetDB()); err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "rentbill_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	sendJSON(w, http.StatusOK, map[string]string{"status": "pin_disabled"})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if tok := extractSessionToken(r); tok != "" {
		_ = queries.RevokeSession(s.GetDB(), tok)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "rentbill_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	sendJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

// ---- Dashboard ----

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	summary, err := queries.GetDashboardSummary(s.GetDB())
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sendJSON(w, http.StatusOK, summary)
}

// ---- Properties ----

func (s *Server) handleProperties(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit, offset := parsePagination(r)
		props, err := queries.GetAllProperties(s.GetDB(), limit, offset)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		total, err := queries.CountProperties(s.GetDB())
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
		w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
		sendJSON(w, http.StatusOK, props)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Name        string `json:"name"`
			Address     string `json:"address"`
			DefaultRent int64  `json:"default_rent"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		prop, err := queries.CreateProperty(s.GetDB(), req.Name, req.Address, req.DefaultRent)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, prop)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handlePropertyDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		prop, err := queries.GetPropertyByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, prop)
	case http.MethodPut:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Name        string `json:"name"`
			Address     string `json:"address"`
			DefaultRent int64  `json:"default_rent"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		prop, err := queries.UpdateProperty(s.GetDB(), id, req.Name, req.Address, req.DefaultRent)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, prop)
	case http.MethodDelete:
		if err := queries.DeleteProperty(s.GetDB(), id); err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handlePropertyTenants(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	tenants, err := queries.GetPropertyTenants(s.GetDB(), id)
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sendJSON(w, http.StatusOK, tenants)
}

func (s *Server) handlePropertyExpenses(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	expenses, err := queries.GetExpensesByProperty(s.GetDB(), id)
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sendJSON(w, http.StatusOK, expenses)
}

// ---- Tenants ----

func (s *Server) handleTenants(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		includeInactive := r.URL.Query().Get("all") == "true"
		limit, offset := parsePagination(r)
		tenants, err := queries.GetTenantsList(s.GetDB(), includeInactive, limit, offset)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		total, err := queries.CountTenants(s.GetDB(), includeInactive)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
		w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
		sendJSON(w, http.StatusOK, tenants)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Name                 string  `json:"name"`
			Phone                string  `json:"phone"`
			Email                string  `json:"email"`
			PropertyID           int64   `json:"property_id"`
			Rent                 int64   `json:"rent"`
			MaintenanceCharge    int64   `json:"maintenance_charge"`
			MoveInDate           string  `json:"move_in_date"`
			SecurityDeposit      int64   `json:"security_deposit"`
			OpeningArrear        int64   `json:"opening_arrear"`
			EBRate               int64   `json:"eb_rate"`
			EBLastReading        float64 `json:"eb_last_reading"`
			WaterMode            string  `json:"water_mode"`
			WaterFixed           int64   `json:"water_fixed"`
			WaterRate            int64   `json:"water_rate"`
			WaterLastReading     float64 `json:"water_last_reading"`
			PaymentUPI           string  `json:"payment_upi"`
			PaymentAccountHolder string  `json:"payment_account_holder"`
			PaymentBankName      string  `json:"payment_bank_name"`
			PaymentAccountNo     string  `json:"payment_account_no"`
			PaymentIFSC          string  `json:"payment_ifsc"`
			IsActive             *bool   `json:"is_active"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		active := true
		if req.IsActive != nil {
			active = *req.IsActive
		}
		tenant, err := queries.CreateTenant(s.GetDB(), req.Name, req.Phone, req.Email, req.PropertyID, req.Rent, req.MoveInDate, req.SecurityDeposit, req.OpeningArrear, active)
		if err != nil {
			sendDBError(w, err)
			return
		}
		if req.EBRate != 0 || req.EBLastReading != 0 || req.WaterMode != "" || req.WaterFixed != 0 || req.WaterRate != 0 || req.WaterLastReading != 0 {
			tenant, err = queries.UpdateTenantUtilities(s.GetDB(), tenant.ID, req.EBRate, req.EBLastReading, req.WaterMode, req.WaterFixed, req.WaterRate, req.WaterLastReading)
			if err != nil {
				sendDBError(w, err)
				return
			}
		}
		if req.PaymentUPI != "" || req.PaymentAccountHolder != "" || req.PaymentBankName != "" || req.PaymentAccountNo != "" || req.PaymentIFSC != "" {
			tenant, err = queries.UpdateTenantPaymentInfo(s.GetDB(), tenant.ID, req.PaymentUPI, req.PaymentAccountHolder, req.PaymentBankName, req.PaymentAccountNo, req.PaymentIFSC)
			if err != nil {
				sendDBError(w, err)
				return
			}
		}
		if req.MaintenanceCharge != 0 {
			tenant, err = queries.UpdateTenantMaintenance(s.GetDB(), tenant.ID, req.MaintenanceCharge)
			if err != nil {
				sendDBError(w, err)
				return
			}
		}
		sendJSON(w, http.StatusCreated, tenant)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleTenantDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		t, err := queries.GetTenantByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, t)
	case http.MethodPut:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Name                 string  `json:"name"`
			Phone                string  `json:"phone"`
			Email                string  `json:"email"`
			PropertyID           int64   `json:"property_id"`
			Rent                 int64   `json:"rent"`
			MaintenanceCharge    int64   `json:"maintenance_charge"`
			MoveInDate           string  `json:"move_in_date"`
			SecurityDeposit      int64   `json:"security_deposit"`
			OpeningArrear        int64   `json:"opening_arrear"`
			EBRate               int64   `json:"eb_rate"`
			EBLastReading        float64 `json:"eb_last_reading"`
			WaterMode            string  `json:"water_mode"`
			WaterFixed           int64   `json:"water_fixed"`
			WaterRate            int64   `json:"water_rate"`
			WaterLastReading     float64 `json:"water_last_reading"`
			PaymentUPI           string  `json:"payment_upi"`
			PaymentAccountHolder string  `json:"payment_account_holder"`
			PaymentBankName      string  `json:"payment_bank_name"`
			PaymentAccountNo     string  `json:"payment_account_no"`
			PaymentIFSC          string  `json:"payment_ifsc"`
			IsActive             *bool   `json:"is_active"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		active := true
		if req.IsActive != nil {
			active = *req.IsActive
		}
		t, err := queries.UpdateTenant(s.GetDB(), id, req.Name, req.Phone, req.Email, req.PropertyID, req.Rent, req.MoveInDate, req.SecurityDeposit, req.OpeningArrear, active)
		if err != nil {
			sendDBError(w, err)
			return
		}
		t, err = queries.UpdateTenantUtilities(s.GetDB(), t.ID, req.EBRate, req.EBLastReading, req.WaterMode, req.WaterFixed, req.WaterRate, req.WaterLastReading)
		if err != nil {
			sendDBError(w, err)
			return
		}
		t, err = queries.UpdateTenantPaymentInfo(s.GetDB(), t.ID, req.PaymentUPI, req.PaymentAccountHolder, req.PaymentBankName, req.PaymentAccountNo, req.PaymentIFSC)
		if err != nil {
			sendDBError(w, err)
			return
		}
		t, err = queries.UpdateTenantMaintenance(s.GetDB(), t.ID, req.MaintenanceCharge)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, t)
	case http.MethodDelete:
		if err := queries.DeleteTenant(s.GetDB(), id); err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleTenantBills(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	bills, err := queries.GetTenantBills(s.GetDB(), id)
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sendJSON(w, http.StatusOK, bills)
}

func (s *Server) handleTenantLedger(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	ledger, err := queries.GetTenantLedger(s.GetDB(), id)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, ledger)
}

func (s *Server) handleTenantVacatePreview(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	vacateDate := r.URL.Query().Get("vacate_date")
	preview, err := queries.GetVacateBillPreview(s.GetDB(), id, vacateDate)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, preview)
}

func (s *Server) handleTenantVacate(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		VacateDate       string `json:"vacate_date"`
		BillingMonth     string `json:"billing_month"`
		DueDate          string `json:"due_date"`
		Rent             int64  `json:"rent"`
		DiscountAmount   int64  `json:"discount_amount"`
		ApplyDeposit     *bool  `json:"apply_deposit"`
		DeactivateTenant *bool  `json:"deactivate_tenant"`
		Notes            string `json:"notes"`
		database.UtilityCharges
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}
	applyDeposit := true
	if req.ApplyDeposit != nil {
		applyDeposit = *req.ApplyDeposit
	}
	deactivateTenant := true
	if req.DeactivateTenant != nil {
		deactivateTenant = *req.DeactivateTenant
	}
	bill, tenant, err := queries.CreateVacateBill(s.GetDB(), id, database.VacateBillRequest{
		VacateDate:       req.VacateDate,
		BillingMonth:     req.BillingMonth,
		DueDate:          req.DueDate,
		Rent:             req.Rent,
		DiscountAmount:   req.DiscountAmount,
		ApplyDeposit:     applyDeposit,
		DeactivateTenant: deactivateTenant,
		Notes:            req.Notes,
		UtilityCharges:   req.UtilityCharges,
	})
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusCreated, map[string]interface{}{
		"bill":   bill,
		"tenant": tenant,
	})
}

// ---- Bills ----

func (s *Server) handleBills(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		billingMonth := r.URL.Query().Get("month")
		limit, offset := parsePagination(r)
		bills, err := queries.GetAllBills(s.GetDB(), billingMonth, limit, offset)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		total, err := queries.CountAllBills(s.GetDB(), billingMonth)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
		w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
		sendJSON(w, http.StatusOK, bills)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			TenantID        int64  `json:"tenant_id"`
			PropertyID      int64  `json:"property_id"`
			BillingMonth    string `json:"billing_month"`
			IssueDate       string `json:"issue_date"`
			DueDate         string `json:"due_date"`
			Rent            int64  `json:"rent"`
			PreviousBalance int64  `json:"previous_balance"`
			DiscountAmount  int64  `json:"discount_amount"`
			Notes           string `json:"notes"`
			database.UtilityCharges
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		bill, err := queries.CreateBillWithUtilities(s.GetDB(), req.TenantID, req.PropertyID, req.BillingMonth, req.IssueDate, req.DueDate, req.Rent, req.PreviousBalance, req.DiscountAmount, req.Notes, req.UtilityCharges)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, bill)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleBillDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		bill, err := queries.GetBillByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, bill)
	case http.MethodPut:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Rent              *int64    `json:"rent"`
			MaintenanceCharge *int64    `json:"maintenance_charge"`
			EBPrevReading     flexFloat `json:"eb_prev_reading"`
			EBCurrReading     flexFloat `json:"eb_curr_reading"`
			EBUnits           flexFloat `json:"eb_units"`
			EBRate            *int64    `json:"eb_rate"`
			EBAmount          *int64    `json:"eb_amount"`
			WaterMode         string    `json:"water_mode"`
			WaterPrevReading  flexFloat `json:"water_prev_reading"`
			WaterCurrReading  flexFloat `json:"water_curr_reading"`
			WaterUnits        flexFloat `json:"water_units"`
			WaterRate         *int64    `json:"water_rate"`
			WaterAmount       *int64    `json:"water_amount"`
			ExtraCharge       *int64    `json:"extra_charge"`
			ExtraChargeNote   *string   `json:"extra_charge_note"`
			PreviousBalance   *int64    `json:"previous_balance"`
			DiscountAmount    *int64    `json:"discount_amount"`
			DueDate           string    `json:"due_date"`
			Notes             string    `json:"notes"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		existing, err := queries.GetBillByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		rent := existing.Rent
		if req.Rent != nil {
			rent = *req.Rent
		}
		prev := existing.PreviousBalance
		if req.PreviousBalance != nil {
			prev = *req.PreviousBalance
		}
		disc := existing.DiscountAmount
		if req.DiscountAmount != nil {
			disc = *req.DiscountAmount
		}
		dueDate := existing.DueDate
		if strings.TrimSpace(req.DueDate) != "" {
			dueDate = req.DueDate
		}
		util := database.UtilityCharges{
			MaintenanceCharge: existing.MaintenanceCharge,
			EBPrevReading:     existing.EBPrevReading,
			EBCurrReading:     existing.EBCurrReading,
			EBUnits:           existing.EBUnits,
			EBRate:            existing.EBRate,
			EBAmount:          existing.EBAmount,
			WaterMode:         existing.WaterMode,
			WaterPrevReading:  existing.WaterPrevReading,
			WaterCurrReading:  existing.WaterCurrReading,
			WaterUnits:        existing.WaterUnits,
			WaterRate:         existing.WaterRate,
			WaterAmount:       existing.WaterAmount,
			ExtraCharge:       existing.ExtraCharge,
			ExtraChargeNote:   existing.ExtraChargeNote,
		}
		if req.MaintenanceCharge != nil {
			util.MaintenanceCharge = *req.MaintenanceCharge
		}
		if req.EBPrevReading.set {
			util.EBPrevReading = req.EBPrevReading.val
		}
		if req.EBCurrReading.set {
			util.EBCurrReading = req.EBCurrReading.val
		}
		if req.EBUnits.set {
			util.EBUnits = req.EBUnits.val
		}
		if req.EBRate != nil {
			util.EBRate = *req.EBRate
		}
		if req.EBAmount != nil {
			util.EBAmount = *req.EBAmount
		}
		if strings.TrimSpace(req.WaterMode) != "" {
			util.WaterMode = req.WaterMode
		}
		if req.WaterPrevReading.set {
			util.WaterPrevReading = req.WaterPrevReading.val
		}
		if req.WaterCurrReading.set {
			util.WaterCurrReading = req.WaterCurrReading.val
		}
		if req.WaterUnits.set {
			util.WaterUnits = req.WaterUnits.val
		}
		if req.WaterRate != nil {
			util.WaterRate = *req.WaterRate
		}
		if req.WaterAmount != nil {
			util.WaterAmount = *req.WaterAmount
		}
		if req.ExtraCharge != nil {
			util.ExtraCharge = *req.ExtraCharge
		}
		if req.ExtraChargeNote != nil {
			util.ExtraChargeNote = *req.ExtraChargeNote
		}
		bill, err := queries.UpdateBill(s.GetDB(), id, rent, prev, disc, dueDate, req.Notes, util)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, bill)
	case http.MethodDelete:
		if err := queries.DeleteBill(s.GetDB(), id); err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleBillSend(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}
	bill, err := queries.MarkBillSent(s.GetDB(), id)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, bill)
}

func (s *Server) handleBatchPreview(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		sendError(w, http.StatusBadRequest, "month required (YYYY-MM)")
		return
	}
	items, err := queries.GetBatchBillPreview(s.GetDB(), month)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, items)
}

func (s *Server) handleBatchCreateBills(w http.ResponseWriter, r *http.Request) {
	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		Month   string                    `json:"month"`
		Entries []database.BatchBillEntry `json:"entries"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Month == "" {
		sendError(w, http.StatusBadRequest, "month required")
		return
	}

	created, skipped, err := queries.BatchCreateMonthlyBills(s.GetDB(), req.Month, req.Entries)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"created": created,
		"skipped": skipped,
	})
}

func (s *Server) handleBillPayments(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		payments, err := queries.GetPaymentsByBillID(s.GetDB(), id)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, payments)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Amount          int64  `json:"amount"`
			PaymentDate     string `json:"payment_date"`
			PaymentMethod   string `json:"payment_method"`
			ReferenceNo     string `json:"reference_no"`
			Notes           string `json:"notes"`
			ExtraCharge     int64  `json:"extra_charge"`
			ExtraChargeNote string `json:"extra_charge_note"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		payment, err := queries.RecordPaymentWithExtra(s.GetDB(), id, req.Amount, req.PaymentDate, req.PaymentMethod, req.ReferenceNo, req.Notes, req.ExtraCharge, req.ExtraChargeNote)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, payment)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleBillPrint(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	enabled, _ := queries.GetSetting(s.GetDB(), "printer_enabled")
	if enabled != "true" {
		sendError(w, http.StatusBadRequest, "printer not enabled (enable in Settings)")
		return
	}
	host, _ := queries.GetSetting(s.GetDB(), "printer_host")
	port, _ := queries.GetSetting(s.GetDB(), "printer_port")
	paperWidth, _ := queries.GetSetting(s.GetDB(), "printer_paper_width")
	landlordName, _ := queries.GetSetting(s.GetDB(), "landlord_name")
	landlordPhone, _ := queries.GetSetting(s.GetDB(), "landlord_phone")

	if strings.TrimSpace(host) == "" {
		sendError(w, http.StatusBadRequest, "printer host not configured")
		return
	}
	if strings.TrimSpace(port) == "" {
		port = "9100"
	}

	bill, err := queries.GetBillByID(s.GetDB(), id)
	if err != nil {
		sendDBError(w, err)
		return
	}
	tenant, err := queries.GetTenantByID(s.GetDB(), bill.TenantID)
	if err != nil {
		sendDBError(w, err)
		return
	}
	property, err := queries.GetPropertyByID(s.GetDB(), bill.PropertyID)
	if err != nil {
		sendDBError(w, err)
		return
	}
	payments, err := queries.GetPaymentsByBillID(s.GetDB(), id)
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	printerWidth := 58
	if pw, err := strconv.Atoi(paperWidth); err == nil && pw == 80 {
		printerWidth = 80
	}

	var paymentSum int64
	var receiptPayments []printer.ReceiptPayment
	for _, p := range payments {
		paymentSum += p.Amount
		receiptPayments = append(receiptPayments, printer.ReceiptPayment{
			Amount:        queries.FloatFromPaise(p.Amount),
			PaymentDate:   p.PaymentDate,
			PaymentMethod: p.PaymentMethod,
			ReferenceNo:   p.ReferenceNo,
		})
	}
	paidAmount := bill.PaidAmount
	if paidAmount == 0 && paymentSum > 0 {
		paidAmount = paymentSum
	}

	receiptBytes := printer.BuildReceipt(printer.ReceiptData{
		LandlordName:        landlordName,
		LandlordPhone:       landlordPhone,
		PropertyName:        property.Name,
		TenantName:          tenant.Name,
		TenantPhone:         tenant.Phone,
		BillNumber:          bill.BillNumber,
		BillingMonth:        bill.BillingMonth,
		BillType:            bill.BillType,
		VacateDate:          bill.VacateDate,
		IssueDate:           bill.IssueDate,
		DueDate:             bill.DueDate,
		Rent:                queries.FloatFromPaise(bill.Rent),
		MaintenanceCharge:   queries.FloatFromPaise(bill.MaintenanceCharge),
		EBPrevReading:       bill.EBPrevReading,
		EBCurrReading:       bill.EBCurrReading,
		EBUnits:             bill.EBUnits,
		EBRate:              queries.FloatFromPaise(bill.EBRate),
		EBAmount:            queries.FloatFromPaise(bill.EBAmount),
		WaterMode:           bill.WaterMode,
		WaterPrevReading:    bill.WaterPrevReading,
		WaterCurrReading:    bill.WaterCurrReading,
		WaterUnits:          bill.WaterUnits,
		WaterRate:           queries.FloatFromPaise(bill.WaterRate),
		WaterAmount:         queries.FloatFromPaise(bill.WaterAmount),
		ExtraCharge:         queries.FloatFromPaise(bill.ExtraCharge),
		ExtraChargeNote:     bill.ExtraChargeNote,
		PreviousBalance:     queries.FloatFromPaise(bill.PreviousBalance),
		DiscountAmount:      queries.FloatFromPaise(bill.DiscountAmount),
		DepositAdjusted:     queries.FloatFromPaise(bill.DepositAdjusted),
		DepositRefund:       queries.FloatFromPaise(bill.DepositRefund),
		TotalAmount:         queries.FloatFromPaise(bill.TotalAmount),
		PaidAmount:          queries.FloatFromPaise(paidAmount),
		Status:              bill.Status,
		CarriedToBillID:     bill.CarriedToBillID,
		CarriedToBillNumber: bill.CarriedToBillNumber,
		Payments:            receiptPayments,
	}, printerWidth)

	if err := printer.SendToPrinter(host, port, printerWidth, receiptBytes); err != nil {
		sendError(w, http.StatusBadGateway, fmt.Sprintf("print failed: %v", err))
		return
	}

	sendJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (s *Server) handleTestPrinter(w http.ResponseWriter, r *http.Request) {
	host, _ := queries.GetSetting(s.GetDB(), "printer_host")
	port, _ := queries.GetSetting(s.GetDB(), "printer_port")
	paperWidth, _ := queries.GetSetting(s.GetDB(), "printer_paper_width")

	if strings.TrimSpace(host) == "" {
		sendError(w, http.StatusBadRequest, "printer host not configured")
		return
	}
	if strings.TrimSpace(port) == "" {
		port = "9100"
	}
	pw := 58
	if v, err := strconv.Atoi(paperWidth); err == nil && v == 80 {
		pw = 80
	}

	data := printer.BuildTestReceipt(pw)
	if err := printer.SendToPrinter(host, port, pw, data); err != nil {
		sendError(w, http.StatusBadGateway, fmt.Sprintf("printer test failed: %v", err))
		return
	}
	sendJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

// ---- Payments ----

func (s *Server) handlePayments(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit, offset := parsePagination(r)
		payments, err := queries.GetAllPayments(s.GetDB(), limit, offset)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		total, err := queries.CountAllPayments(s.GetDB())
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
		w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
		sendJSON(w, http.StatusOK, payments)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			BillID          int64  `json:"bill_id"`
			Amount          int64  `json:"amount"`
			PaymentDate     string `json:"payment_date"`
			PaymentMethod   string `json:"payment_method"`
			ReferenceNo     string `json:"reference_no"`
			Notes           string `json:"notes"`
			ExtraCharge     int64  `json:"extra_charge"`
			ExtraChargeNote string `json:"extra_charge_note"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		payment, err := queries.RecordPaymentWithExtra(s.GetDB(), req.BillID, req.Amount, req.PaymentDate, req.PaymentMethod, req.ReferenceNo, req.Notes, req.ExtraCharge, req.ExtraChargeNote)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, payment)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handlePaymentDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		p, err := queries.GetPaymentByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, p)
	case http.MethodPut:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Amount        int64  `json:"amount"`
			PaymentDate   string `json:"payment_date"`
			PaymentMethod string `json:"payment_method"`
			ReferenceNo   string `json:"reference_no"`
			Notes         string `json:"notes"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		p, err := queries.UpdatePayment(s.GetDB(), id, req.Amount, req.PaymentDate, req.PaymentMethod, req.ReferenceNo, req.Notes)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, p)
	case http.MethodDelete:
		if err := queries.DeletePayment(s.GetDB(), id); err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ---- Expenses ----

func (s *Server) handleExpenses(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit, offset := parsePagination(r)
		expenses, err := queries.GetExpenses(s.GetDB(), limit, offset)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		total, err := queries.CountExpenses(s.GetDB())
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
		w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
		sendJSON(w, http.StatusOK, expenses)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			PropertyID    *int64 `json:"property_id"`
			Title         string `json:"title"`
			Category      string `json:"category"`
			Amount        int64  `json:"amount"`
			ExpenseDate   string `json:"expense_date"`
			PaidTo        string `json:"paid_to"`
			PaymentMethod string `json:"payment_method"`
			Notes         string `json:"notes"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		expense, err := queries.CreateExpense(s.GetDB(), req.PropertyID, req.Title, req.Category, req.Amount, req.ExpenseDate, req.PaidTo, req.PaymentMethod, req.Notes)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, expense)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleExpenseDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		e, err := queries.GetExpenseByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, e)
	case http.MethodPut:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			PropertyID    *int64 `json:"property_id"`
			Title         string `json:"title"`
			Category      string `json:"category"`
			Amount        int64  `json:"amount"`
			ExpenseDate   string `json:"expense_date"`
			PaidTo        string `json:"paid_to"`
			PaymentMethod string `json:"payment_method"`
			Notes         string `json:"notes"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		e, err := queries.UpdateExpense(s.GetDB(), id, req.PropertyID, req.Title, req.Category, req.Amount, req.ExpenseDate, req.PaidTo, req.PaymentMethod, req.Notes)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, e)
	case http.MethodDelete:
		if err := queries.DeleteExpense(s.GetDB(), id); err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ---- Credit Notes ----

func (s *Server) handleCreditNotes(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		var tenantID int64
		if tid := r.URL.Query().Get("tenant_id"); tid != "" {
			tenantID, _ = strconv.ParseInt(tid, 10, 64)
		}
		limit, offset := parsePagination(r)
		notes, err := queries.GetCreditNotes(s.GetDB(), tenantID, limit, offset)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		total, err := queries.CountCreditNotes(s.GetDB(), tenantID)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
		w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
		sendJSON(w, http.StatusOK, notes)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			TenantID   int64  `json:"tenant_id"`
			PropertyID int64  `json:"property_id"`
			BillID     *int64 `json:"bill_id"`
			Amount     int64  `json:"amount"`
			Reason     string `json:"reason"`
			IssueDate  string `json:"issue_date"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		note, err := queries.CreateCreditNote(s.GetDB(), req.TenantID, req.PropertyID, req.BillID, req.Amount, req.Reason, req.IssueDate)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusCreated, note)
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleCreditNoteDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(r)
	if !ok {
		sendError(w, http.StatusBadRequest, "invalid id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		cn, err := queries.GetCreditNoteByID(s.GetDB(), id)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, cn)
	case http.MethodPut:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Amount    int64  `json:"amount"`
			Reason    string `json:"reason"`
			IssueDate string `json:"issue_date"`
			Status    string `json:"status"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		cn, err := queries.UpdateCreditNote(s.GetDB(), id, req.Amount, req.Reason, req.IssueDate, req.Status)
		if err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, cn)
	case http.MethodDelete:
		if err := queries.DeleteCreditNote(s.GetDB(), id); err != nil {
			sendDBError(w, err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ---- Reports ----

func (s *Server) handleReportSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := queries.GetReportSummary(s.GetDB())
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sendJSON(w, http.StatusOK, summary)
}

func (s *Server) handleReportAging(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	aging, err := queries.GetReportAging(s.GetDB(), limit, offset)
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	total := 0
	for _, a := range aging {
		total += int(a.TotalOutstanding)
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
	w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
	sendJSON(w, http.StatusOK, aging)
}

// ---- Settings ----

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.GetDB().Query(`SELECT key, value FROM app_settings WHERE key NOT IN ('app_pin', 'app_pin_hash')`)
		if err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		defer rows.Close()
		settings := make(map[string]string)
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				sendError(w, http.StatusInternalServerError, err.Error())
				return
			}
			settings[k] = v
		}
		sendJSON(w, http.StatusOK, settings)
	case http.MethodPost:
		body, err := readLimitedBody(w, r, maxBodyBytes)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid body")
			return
		}
		var req struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			sendError(w, http.StatusBadRequest, "invalid json")
			return
		}
		key := strings.TrimSpace(req.Key)
		if key == "" || key == "app_pin" {
			sendError(w, http.StatusBadRequest, "invalid setting key")
			return
		}
		if err := queries.SetSetting(s.GetDB(), key, req.Value); err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleSettingsDBPath(w http.ResponseWriter, r *http.Request) {
	curPath, locked := s.GetDBInfo()
	if locked {
		sendError(w, http.StatusBadRequest, "database path is locked by CLI flag or environment variable")
		return
	}

	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		Path        string `json:"path"`
		CopyCurrent bool   `json:"copy_current"`
		Reset       bool   `json:"reset"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}

	var targetPath string
	if req.Reset {
		targetPath = database.DefaultDBPath()
	} else {
		raw := strings.TrimSpace(req.Path)
		if raw == "" {
			sendError(w, http.StatusBadRequest, "database path is required")
			return
		}
		if raw == "~" || strings.HasPrefix(raw, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				sendError(w, http.StatusBadRequest, "cannot resolve home directory")
				return
			}
			if raw == "~" {
				raw = home
			} else {
				raw = filepath.Join(home, strings.TrimPrefix(raw, "~/"))
			}
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid database path")
			return
		}
		targetPath = abs
	}

	if info, err := os.Stat(targetPath); err == nil && info.IsDir() {
		sendError(w, http.StatusBadRequest, "path is a directory; provide a file path ending in .db")
		return
	}

	curAbs := curPath
	if curAbs != "" && curAbs != ":memory:" {
		if abs, err := filepath.Abs(curAbs); err == nil {
			curAbs = abs
		}
	}

	if curAbs == targetPath {
		if req.Reset || targetPath == database.DefaultDBPath() {
			_ = database.ClearSavedDBPath()
		} else {
			_ = database.SaveDBPath(targetPath)
		}
		sendJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"db_path": targetPath,
		})
		return
	}

	if req.CopyCurrent {
		if _, err := os.Stat(targetPath); err == nil {
			sendError(w, http.StatusBadRequest, "destination file already exists; uncheck 'Copy current data' to open it or pick a new file name")
			return
		}
		if err := database.CopyDatabaseTo(s.GetDB(), targetPath); err != nil {
			sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			sendError(w, http.StatusBadRequest, "cannot create database directory: "+err.Error())
			return
		}
	}

	newDB, err := database.InitDB(targetPath)
	if err != nil {
		sendError(w, http.StatusBadRequest, "failed to open database: "+err.Error())
		return
	}

	if req.Reset || targetPath == database.DefaultDBPath() {
		err = database.ClearSavedDBPath()
	} else {
		err = database.SaveDBPath(targetPath)
	}
	if err != nil {
		_ = newDB.Close()
		sendError(w, http.StatusInternalServerError, "failed to save database path preference: "+err.Error())
		return
	}

	s.SwapDB(newDB, targetPath)
	sendJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"db_path": targetPath,
	})
}

// ---- Backup ----

func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	data, err := queries.ExportBackup(s.GetDB())
	if err != nil {
		sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="rentbill_backup.json"`)
	_, _ = w.Write(data)
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	body, err := readLimitedBody(w, r, maxBackupBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body or backup too large")
		return
	}
	if err := queries.RestoreBackup(s.GetDB(), body); err != nil {
		sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	sendJSON(w, http.StatusOK, map[string]string{"status": "restored"})
}

// ---- Static ----

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if s.LocalAppToken != "" {
		if qTok := r.URL.Query().Get("token"); qTok != "" &&
			subtle.ConstantTimeCompare([]byte(qTok), []byte(s.LocalAppToken)) == 1 {
			http.SetCookie(w, &http.Cookie{
				Name:     "rb_app_token",
				Value:    s.LocalAppToken,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			})
		}
	}

	fsys := s.StaticFS
	if fsys == nil {
		fsys = os.DirFS("public")
	}

	cleanPath := strings.TrimPrefix(path.Clean("/"+r.PathValue("path")), "/")
	if cleanPath == "" || cleanPath == "." {
		cleanPath = "index.html"
	}

	if info, err := fs.Stat(fsys, cleanPath); err == nil && !info.IsDir() {
		w.Header().Set("Cache-Control", "no-cache")
		http.FileServer(http.FS(fsys)).ServeHTTP(w, r)
		return
	}

	// If an explicit static asset path (e.g. .js, .css, .svg, .png) is missing, return 404.
	if ext := path.Ext(cleanPath); ext != "" && ext != ".html" {
		http.NotFound(w, r)
		return
	}

	// SPA fallback to index.html.
	indexBytes, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(indexBytes)
}

// ---- Helpers ----

func generateSessionToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return fmt.Sprintf("sess_%x", b)
}

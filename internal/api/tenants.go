package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"rentbill/internal/database"
	"rentbill/internal/database/queries"
)

func (s *Server) handleTenants(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		includeInactive := r.URL.Query().Get("all") == "true"
		search := r.URL.Query().Get("q")
		propertyIDs := queries.ParseCSVInt64(r.URL.Query().Get("property_ids"))
		limit, offset := parsePagination(r)
		tenants, err := queries.GetTenantsFiltered(s.GetDB(), includeInactive, search, propertyIDs, limit, offset)
		if err != nil {
			sendInternalError(w, "get tenants", err)
			return
		}
		total, err := queries.CountTenantsFiltered(s.GetDB(), includeInactive, search, propertyIDs)
		if err != nil {
			sendInternalError(w, "count tenants", err)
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
		sendInternalError(w, "get tenant bills", err)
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

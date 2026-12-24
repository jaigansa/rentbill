package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"rentbill/internal/database/queries"
)

func (s *Server) handlePayments(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit, offset := parsePagination(r)
		payments, err := queries.GetAllPayments(s.GetDB(), limit, offset)
		if err != nil {
			sendInternalError(w, "get payments", err)
			return
		}
		total, err := queries.CountAllPayments(s.GetDB())
		if err != nil {
			sendInternalError(w, "count payments", err)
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

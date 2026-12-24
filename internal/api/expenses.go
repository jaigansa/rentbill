package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"rentbill/internal/database/queries"
)

func (s *Server) handleExpenses(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		propertyIDs := queries.ParseCSVInt64(r.URL.Query().Get("property_ids"))
		categories := queries.ParseCSVStrings(r.URL.Query().Get("categories"))
		limit, offset := parsePagination(r)
		expenses, err := queries.GetExpensesFiltered(s.GetDB(), propertyIDs, categories, limit, offset)
		if err != nil {
			sendInternalError(w, "get expenses", err)
			return
		}
		total, err := queries.CountExpensesFiltered(s.GetDB(), propertyIDs, categories)
		if err != nil {
			sendInternalError(w, "count expenses", err)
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

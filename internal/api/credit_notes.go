package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"rentbill/internal/database/queries"
)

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
			sendInternalError(w, "get credit notes", err)
			return
		}
		total, err := queries.CountCreditNotes(s.GetDB(), tenantID)
		if err != nil {
			sendInternalError(w, "count credit notes", err)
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

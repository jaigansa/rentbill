package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"rentbill/internal/database/queries"
)

func (s *Server) handleProperties(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit, offset := parsePagination(r)
		props, err := queries.GetAllProperties(s.GetDB(), limit, offset)
		if err != nil {
			sendInternalError(w, "get properties", err)
			return
		}
		total, err := queries.CountProperties(s.GetDB())
		if err != nil {
			sendInternalError(w, "count properties", err)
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
		sendInternalError(w, "get property tenants", err)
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
		sendInternalError(w, "get property expenses", err)
		return
	}
	sendJSON(w, http.StatusOK, expenses)
}

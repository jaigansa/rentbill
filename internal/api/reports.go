package api

import (
	"net/http"
	"strconv"

	"rentbill/internal/database/queries"
)

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	summary, err := queries.GetDashboardSummary(s.GetDB())
	if err != nil {
		sendInternalError(w, "dashboard summary", err)
		return
	}
	sendJSON(w, http.StatusOK, summary)
}

func (s *Server) handleReportSummary(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	summary, err := queries.GetReportSummaryFiltered(s.GetDB(), from, to)
	if err != nil {
		sendDBError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, summary)
}

func (s *Server) handleReportAging(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	aging, total, err := queries.GetReportAgingWithTotal(s.GetDB(), limit, offset)
	if err != nil {
		sendInternalError(w, "report aging", err)
		return
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	w.Header().Set("X-Pagination-Limit", strconv.Itoa(limit))
	w.Header().Set("X-Pagination-Offset", strconv.Itoa(offset))
	sendJSON(w, http.StatusOK, aging)
}

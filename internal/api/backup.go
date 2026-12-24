package api

import (
	"net/http"

	"rentbill/internal/database/queries"
)

func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	data, err := queries.ExportBackup(s.GetDB())
	if err != nil {
		sendInternalError(w, "export backup", err)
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

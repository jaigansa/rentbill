package api

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"rentbill/internal/database"
	"rentbill/internal/database/queries"
)

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.GetDB().Query(`SELECT key, value FROM app_settings WHERE LOWER(key) NOT LIKE 'app_pin%'`)
		if err != nil {
			sendInternalError(w, "get settings", err)
			return
		}
		defer rows.Close()
		settings := make(map[string]string)
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				sendInternalError(w, "scan settings", err)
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
		if key == "" || strings.HasPrefix(strings.ToLower(key), "app_pin") {
			sendError(w, http.StatusBadRequest, "invalid setting key")
			return
		}
		if key == "printer_host" && strings.TrimSpace(req.Value) != "" {
			if _, err := validatePrinterHost(req.Value, false); err != nil {
				sendError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if key == "printer_port" && strings.TrimSpace(req.Value) != "" {
			if _, err := validatePrinterPort(req.Value); err != nil {
				sendError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if err := queries.SetSetting(s.GetDB(), key, req.Value); err != nil {
			sendInternalError(w, "set setting", err)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	default:
		sendError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleSettingsDBPath(w http.ResponseWriter, r *http.Request) {
	if s.AllowRemote || s.IsLANShared {
		sendError(w, http.StatusForbidden, "database path changes are disabled in LAN sharing mode")
		return
	}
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
		isDirHint := strings.HasSuffix(raw, "/") || strings.HasSuffix(raw, string(filepath.Separator))
		abs, err := filepath.Abs(raw)
		if err != nil {
			sendError(w, http.StatusBadRequest, "invalid database path")
			return
		}
		if isDirHint {
			abs = filepath.Join(abs, "rentbill.db")
		} else if info, err := os.Stat(abs); err == nil && info.IsDir() {
			abs = filepath.Join(abs, "rentbill.db")
		}
		targetPath = abs
	}

	if info, err := os.Stat(targetPath); err == nil && info.IsDir() {
		sendError(w, http.StatusBadRequest, "path is a directory; provide a file path ending in .db")
		return
	}
	ext := strings.ToLower(filepath.Ext(targetPath))
	if ext != ".db" && ext != ".sqlite" && ext != ".sqlite3" {
		sendError(w, http.StatusBadRequest, "database path must end in .db, .sqlite, or .sqlite3")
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
			sendInternalError(w, "copy database", err)
			return
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
			log.Printf("create database directory (%s): %v", filepath.Dir(targetPath), err)
			sendError(w, http.StatusBadRequest, "cannot create database directory")
			return
		}
	}

	newDB, err := database.InitDB(targetPath)
	if err != nil {
		log.Printf("open database (%s): %v", targetPath, err)
		sendError(w, http.StatusBadRequest, "failed to open database")
		return
	}

	if req.Reset || targetPath == database.DefaultDBPath() {
		err = database.ClearSavedDBPath()
	} else {
		err = database.SaveDBPath(targetPath)
	}
	if err != nil {
		_ = newDB.Close()
		sendInternalError(w, "save database path preference", err)
		return
	}

	if prevDB := s.GetDB(); prevDB != nil {
		_, _ = prevDB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	}
	s.SwapDB(newDB, targetPath)
	sendJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"db_path": targetPath,
	})
}

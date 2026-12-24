package api

import (
	"crypto/subtle"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"rentbill/internal/database"
)

func handleHealth(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, http.StatusOK, map[string]string{"status": "ok", "app": "rentbill"})
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	dbPath, locked := s.GetDBInfo()
	defaultPath := database.DefaultDBPath()
	var sizeBytes int64
	if dbPath != "" && dbPath != ":memory:" {
		if info, err := os.Stat(dbPath); err == nil {
			sizeBytes = info.Size()
		}
		if walInfo, err := os.Stat(dbPath + "-wal"); err == nil {
			sizeBytes += walInfo.Size()
		}
	}
	curAbs := dbPath
	if curAbs != "" && curAbs != ":memory:" {
		if abs, err := filepath.Abs(curAbs); err == nil {
			curAbs = abs
		}
	}
	defAbs := defaultPath
	if abs, err := filepath.Abs(defAbs); err == nil {
		defAbs = abs
	}
	var defaultExists bool
	if info, err := os.Stat(defAbs); err == nil && !info.IsDir() {
		defaultExists = true
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"is_lan_shared":     s.IsLANShared,
		"port":              s.StaticPort,
		"lan_urls":          s.LANURLs,
		"db_path":           dbPath,
		"default_db_path":   defaultPath,
		"db_size_bytes":     sizeBytes,
		"db_path_locked":    locked,
		"is_custom_db_path": curAbs != "" && curAbs != ":memory:" && curAbs != defAbs,
		"default_db_exists": defaultExists,
	})
}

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

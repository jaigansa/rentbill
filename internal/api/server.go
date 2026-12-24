package api

import (
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"rentbill/internal/database"
)

type pinAttemptState struct {
	fails       int
	lockedUntil time.Time
	lastSeen    time.Time
}

// Server holds all dependencies for API handlers.
type Server struct {
	DB            *database.DB
	DBPath        string
	DBPathLocked  bool
	StaticFS      fs.FS
	LocalAppToken string
	AllowRemote   bool
	StaticPort    string
	LANURLs       []string
	IsLANShared   bool

	dbMu        sync.RWMutex
	pinMu       sync.Mutex
	pinAttempts map[string]*pinAttemptState
}

// NewServer creates a new Server instance.
func NewServer(db *database.DB) *Server {
	return &Server{
		DB:          db,
		pinAttempts: make(map[string]*pinAttemptState),
	}
}

// SetDBInfo stores the active database file path and whether it is locked by CLI/env.
func (s *Server) SetDBInfo(path string, locked bool) {
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	s.DBPath = path
	s.DBPathLocked = locked
}

// GetDB returns the active database handle safely.
func (s *Server) GetDB() *database.DB {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.DB
}

// GetDBInfo returns the active database path and lock flag safely.
func (s *Server) GetDBInfo() (string, bool) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.DBPath, s.DBPathLocked
}

// SwapDB replaces the active database handle and path, closing the previous handle.
func (s *Server) SwapDB(newDB *database.DB, newPath string) {
	s.dbMu.Lock()
	oldDB := s.DB
	s.DB = newDB
	s.DBPath = newPath
	s.dbMu.Unlock()
	if oldDB != nil && oldDB != newDB {
		_ = oldDB.Close()
	}
}

// SetStaticFS sets the embedded filesystem used to serve the PWA.
func (s *Server) SetStaticFS(fsys fs.FS) {
	s.StaticFS = fsys
}

// SetLocalAppToken sets the application token for API authentication.
func (s *Server) SetLocalAppToken(token string) {
	s.LocalAppToken = token
}

// SetAllowRemote enables or disables LAN/remote access.
func (s *Server) SetAllowRemote(allow bool) {
	s.AllowRemote = allow
}

// SetNetworkInfo stores host, port, and detected LAN URLs.
func (s *Server) SetNetworkInfo(host, port string, lanURLs []string) {
	s.StaticPort = port
	s.IsLANShared = host == "0.0.0.0"
	s.LANURLs = lanURLs
}

func extractClientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func (s *Server) getPINState(ip string) *pinAttemptState {
	if s.pinAttempts == nil {
		s.pinAttempts = make(map[string]*pinAttemptState)
	}
	now := time.Now()
	if len(s.pinAttempts) > 256 {
		for k, st := range s.pinAttempts {
			if now.Sub(st.lastSeen) > time.Hour && now.After(st.lockedUntil) {
				delete(s.pinAttempts, k)
			}
		}
	}
	st, ok := s.pinAttempts[ip]
	if !ok {
		st = &pinAttemptState{}
		s.pinAttempts[ip] = st
	}
	st.lastSeen = now
	return st
}

func (s *Server) checkPINRateLimit(ip string) (bool, time.Duration) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	st := s.getPINState(ip)
	if time.Now().Before(st.lockedUntil) {
		return false, time.Until(st.lockedUntil)
	}
	return true, 0
}

func (s *Server) recordPINFailure(ip string) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	st := s.getPINState(ip)
	st.fails++
	if st.fails >= 5 {
		st.lockedUntil = time.Now().Add(60 * time.Second)
		st.fails = 0
	}
}

func (s *Server) resetPINFailures(ip string) {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	delete(s.pinAttempts, ip)
}

// sendJSON writes a JSON response.
func sendJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

// sendError writes a JSON error response.
func sendError(w http.ResponseWriter, status int, msg string) {
	sendJSON(w, status, map[string]string{"error": msg})
}

// readID extracts the numeric ID from the URL path.
func readID(r *http.Request) (int64, bool) {
	idStr := r.PathValue("id")
	if idStr == "" {
		parts := splitPath(r.URL.Path)
		if len(parts) >= 2 {
			idStr = parts[len(parts)-1]
		}
	}
	if idStr == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func splitPath(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

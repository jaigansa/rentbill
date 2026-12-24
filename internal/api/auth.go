package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"

	"rentbill/internal/database/queries"
)

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	enabled, err := queries.IsPINEnabled(s.GetDB())
	if err != nil {
		sendInternalError(w, "auth status", err)
		return
	}
	authenticated := !enabled
	if enabled {
		if ok, err := queries.ValidateSession(s.GetDB(), extractSessionToken(r)); err == nil && ok {
			authenticated = true
		}
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"pin_enabled":   enabled,
		"authenticated": authenticated,
	})
}

func (s *Server) handleAuthVerify(w http.ResponseWriter, r *http.Request) {
	clientIP := extractClientIP(r)
	if allowed, retryAfter := s.checkPINRateLimit(clientIP); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
		sendError(w, http.StatusTooManyRequests, fmt.Sprintf("too many failed attempts; try again in %ds", int(retryAfter.Seconds())+1))
		return
	}

	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		PIN string `json:"pin"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}

	ok, err := queries.VerifyPIN(s.GetDB(), req.PIN)
	if err != nil {
		sendInternalError(w, "verify pin", err)
		return
	}
	if !ok {
		s.recordPINFailure(clientIP)
		sendError(w, http.StatusUnauthorized, "invalid pin")
		return
	}

	s.resetPINFailures(clientIP)
	token := generateSessionToken()
	if err := queries.CreateSession(s.GetDB(), token); err != nil {
		sendError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "rentbill_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		MaxAge:   30 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
	})

	sendJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"token":  token,
	})
}

func (s *Server) requireAuthOrCurrentPIN(r *http.Request, currentPIN string) (bool, int, string) {
	enabled, err := queries.IsPINEnabled(s.GetDB())
	if err != nil {
		log.Printf("check pin enabled: %v", err)
		return false, http.StatusInternalServerError, "internal server error"
	}
	if !enabled {
		return true, http.StatusOK, ""
	}
	if ok, err := queries.ValidateSession(s.GetDB(), extractSessionToken(r)); err == nil && ok {
		return true, http.StatusOK, ""
	}
	if currentPIN != "" {
		clientIP := extractClientIP(r)
		if allowed, retryAfter := s.checkPINRateLimit(clientIP); !allowed {
			return false, http.StatusTooManyRequests, fmt.Sprintf("too many failed attempts; try again in %ds", int(retryAfter.Seconds())+1)
		}
		if ok, err := queries.VerifyPIN(s.GetDB(), currentPIN); err == nil && ok {
			s.resetPINFailures(clientIP)
			return true, http.StatusOK, ""
		}
		s.recordPINFailure(clientIP)
	}
	return false, http.StatusUnauthorized, "authentication required"
}

func (s *Server) handleAuthSetPIN(w http.ResponseWriter, r *http.Request) {
	body, err := readLimitedBody(w, r, maxBodyBytes)
	if err != nil {
		sendError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var req struct {
		PIN        string `json:"pin"`
		CurrentPIN string `json:"current_pin"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, http.StatusBadRequest, "invalid json")
		return
	}

	if ok, code, msg := s.requireAuthOrCurrentPIN(r, req.CurrentPIN); !ok {
		sendError(w, code, msg)
		return
	}

	db := s.GetDB()
	if err := queries.SetPIN(db, req.PIN); err != nil {
		sendError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Revoke all prior sessions so lost/old devices cannot stay logged in after a PIN change.
	_ = queries.RevokeAllSessions(db)

	// Automatically issue an authenticated session so the current user isn't locked out immediately.
	token := generateSessionToken()
	if err := queries.CreateSession(db, token); err == nil {
		http.SetCookie(w, &http.Cookie{
			Name:     "rentbill_session",
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			MaxAge:   30 * 24 * 3600,
			SameSite: http.SameSiteLaxMode,
		})
	}

	sendJSON(w, http.StatusOK, map[string]string{
		"status": "pin_set",
		"token":  token,
	})
}

func (s *Server) handleAuthDisablePIN(w http.ResponseWriter, r *http.Request) {
	body, _ := readLimitedBody(w, r, maxBodyBytes)
	var req struct {
		CurrentPIN string `json:"current_pin"`
		PIN        string `json:"pin"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &req)
	}
	cur := req.CurrentPIN
	if cur == "" {
		cur = req.PIN
	}
	if ok, code, msg := s.requireAuthOrCurrentPIN(r, cur); !ok {
		sendError(w, code, msg)
		return
	}

	if err := queries.DisablePIN(s.GetDB()); err != nil {
		sendInternalError(w, "disable pin", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "rentbill_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	sendJSON(w, http.StatusOK, map[string]string{"status": "pin_disabled"})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if tok := extractSessionToken(r); tok != "" {
		_ = queries.RevokeSession(s.GetDB(), tok)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "rentbill_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	sendJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func generateSessionToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return fmt.Sprintf("sess_%x", b)
}

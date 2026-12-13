package api

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"

	"rentbill/internal/database/queries"
)

// SecurityMiddleware wraps a handler with transport security headers,
// anti-DNS-rebinding, and anti-CSRF checks.
func SecurityMiddleware(next http.Handler, allowedHost string, allowRemote bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Security headers on every response.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none';")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")

		// 2. Anti-DNS-rebinding.
		if !isAllowedHost(r.Host, allowRemote) {
			sendError(w, http.StatusBadRequest, "invalid host")
			return
		}

		// 3. Anti-CSRF: Origin/Referer must match allowed host for state-changing methods.
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete || r.Method == http.MethodPatch {
			if !isOriginAllowed(r, allowRemote) {
				sendError(w, http.StatusForbidden, "origin not allowed")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

// isAllowedHost checks DNS rebinding rules.
// localhost/127.0.0.1/::1 always allowed; RFC1918/link-local IPs only if allowRemote; public hosts rejected.
func isAllowedHost(hostport string, allowRemote bool) bool {
	host := stripPort(hostport)
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	if host == "" {
		return false
	}

	if strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1" {
		return true
	}

	if !allowRemote {
		return false
	}

	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// stripPort removes the port from host:port (handles IPv4 and bracketed IPv6).
func stripPort(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

// isOriginAllowed validates Origin/Referer headers against the request host and DNS-rebinding policy.
func isOriginAllowed(r *http.Request, allowRemote bool) bool {
	origin := r.Header.Get("Origin")
	if origin != "" {
		return originMatches(origin, r.Host, allowRemote)
	}
	referer := r.Header.Get("Referer")
	if referer != "" {
		return originMatches(referer, r.Host, allowRemote)
	}
	// No Origin/Referer (e.g. non-browser CLI/test clients).
	return true
}

func originMatches(originURL, reqHost string, allowRemote bool) bool {
	u, err := url.Parse(originURL)
	if err != nil || u.Host == "" {
		return false
	}
	if !isAllowedHost(u.Host, allowRemote) {
		return false
	}
	return strings.EqualFold(u.Host, reqHost)
}

// checkAppToken validates X-RentBill-Token, ?token=, or rb_app_token cookie when LocalAppToken is set.
func checkAppToken(r *http.Request, s *Server) bool {
	if s.LocalAppToken == "" {
		return true
	}
	token := r.Header.Get("X-RentBill-Token")
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	if token == "" {
		if cookie, err := r.Cookie("rb_app_token"); err == nil {
			token = cookie.Value
		}
	}
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.LocalAppToken)) == 1
}

// extractSessionToken reads the session token from cookie or Authorization: Bearer header.
func extractSessionToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		if tok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")); tok != "" {
			return tok
		}
	}
	if cookie, err := r.Cookie("rentbill_session"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	return ""
}

// TokenMiddleware enforces LocalAppToken when configured (used on /api/auth/* routes).
func TokenMiddleware(next http.HandlerFunc, s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !checkAppToken(r, s) {
			sendError(w, http.StatusForbidden, "invalid app token")
			return
		}
		next.ServeHTTP(w, r)
	}
}

// AuthMiddleware wraps a handler with app token auth and PIN/session auth.
func AuthMiddleware(next http.HandlerFunc, s *Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !checkAppToken(r, s) {
			sendError(w, http.StatusForbidden, "invalid app token")
			return
		}

		db := s.GetDB()
		pinEnabled, err := queries.IsPINEnabled(db)
		if err != nil {
			sendError(w, http.StatusInternalServerError, "auth check failed")
			return
		}
		if pinEnabled {
			sessToken := extractSessionToken(r)
			ok, err := queries.ValidateSession(db, sessToken)
			if err != nil {
				sendError(w, http.StatusInternalServerError, "session validation failed")
				return
			}
			if !ok {
				sendError(w, http.StatusUnauthorized, "authentication required")
				return
			}
		}

		next.ServeHTTP(w, r)
	}
}

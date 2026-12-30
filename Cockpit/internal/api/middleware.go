package api

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

const strictCSP = "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

// statusRecorder wraps http.ResponseWriter while implementing Unwrap() so
// http.NewResponseController (required for SSE SetWriteDeadline & Flush) works.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap exposes the underlying ResponseWriter to http.ResponseController.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (s *Server) wrapMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		setSecurityHeaders(rec.Header())

		if !s.isAllowedHost(r.Host) {
			writeAPIError(rec, http.StatusForbidden, domain.ErrCodeForbidden, "forbidden Host header")
			return
		}

		if isMutatingMethod(r.Method) {
			if err := s.checkCrossOrigin(r); err != nil {
				writeAPIError(rec, http.StatusForbidden, domain.ErrCodeForbidden, err.Error())
				return
			}
		}

		if requiresToken(r) {
			got := r.Header.Get(TokenHeaderName)
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
				writeAPIError(rec, http.StatusForbidden, domain.ErrCodeForbidden, "missing or invalid X-Cockpit-Token")
				return
			}
		}

		next.ServeHTTP(rec, r)
	})
}

func setSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", strictCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
}

func (s *Server) isAllowedHost(hostHeader string) bool {
	if hostHeader == "" || strings.TrimSpace(hostHeader) != hostHeader {
		return false
	}
	host, port, hasPort, ok := parseStrictLoopbackHostHeader(hostHeader)
	if !ok {
		return false
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	if s.cfg.ExpectedPort != "" && s.cfg.ExpectedPort != "0" {
		if !hasPort {
			return s.cfg.ExpectedPort == "80"
		}
		return port == s.cfg.ExpectedPort
	}
	return true
}

func parseStrictLoopbackHostHeader(hostHeader string) (host, port string, hasPort, ok bool) {
	if h, p, err := net.SplitHostPort(hostHeader); err == nil {
		if strings.HasPrefix(hostHeader, "[") && h != "::1" {
			return "", "", false, false
		}
		if p == "" || !isValidTCPPort(p) {
			return "", "", false, false
		}
		return strings.ToLower(h), p, true, true
	}
	switch strings.ToLower(hostHeader) {
	case "127.0.0.1", "localhost":
		return strings.ToLower(hostHeader), "", false, true
	case "[::1]":
		return "::1", "", false, true
	default:
		return "", "", false, false
	}
}

func isValidTCPPort(p string) bool {
	if p == "" || len(p) > 5 {
		return false
	}
	n := 0
	for i := range len(p) {
		if p[i] < '0' || p[i] > '9' {
			return false
		}
		n = n*10 + int(p[i]-'0')
	}
	return n >= 1 && n <= 65535
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func (s *Server) checkCrossOrigin(r *http.Request) error {
	if err := s.cop.Check(r); err != nil {
		return err
	}
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		if sfs != "same-origin" && sfs != "none" {
			return errForbiddenOrigin("cross-site Sec-Fetch-Site rejected")
		}
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) ||
			u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
			strings.ContainsAny(origin, "?#") {
			return errForbiddenOrigin("Origin header does not match loopback Host")
		}
	}
	return nil
}

type errForbiddenOrigin string

func (e errForbiddenOrigin) Error() string { return string(e) }

func requiresToken(r *http.Request) bool {
	p := r.URL.Path
	if !strings.HasPrefix(p, "/api/v1/") {
		return false
	}
	if r.Method == http.MethodGet && p == "/api/v1/health" {
		return false
	}
	// Ticket-authenticated download route uses single-use 30s ?ticket=... instead of header token.
	if r.Method == http.MethodGet && strings.HasPrefix(p, "/api/v1/artifacts/") && r.URL.Query().Get("ticket") != "" {
		return false
	}
	return true
}

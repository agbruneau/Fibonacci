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
	if strings.TrimSpace(hostHeader) == "" {
		return false
	}
	var host, port string
	if h, p, err := net.SplitHostPort(hostHeader); err == nil {
		host = h
		port = p
	} else {
		host = strings.TrimPrefix(strings.TrimSuffix(hostHeader, "]"), "[")
	}
	low := strings.ToLower(host)
	if low != "127.0.0.1" && low != "localhost" && low != "::1" {
		return false
	}
	if s.cfg.ExpectedPort != "" && s.cfg.ExpectedPort != "0" && port != "" && port != s.cfg.ExpectedPort {
		return false
	}
	return true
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
		if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) {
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

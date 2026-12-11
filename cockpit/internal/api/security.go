package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

const (
	cockpitTokenHeader = "X-Cockpit-Token"
	tokenPlaceholder   = "__COCKPIT_TOKEN__"
	cspHeaderValue     = "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
	docsBasePath       = "/architecture-docs"
	docsBaseURL        = "/architecture-docs/"
	docsCSPHeaderValue = "default-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'none'; frame-src 'self'; frame-ancestors 'self'; object-src 'none'; base-uri 'self'"
)

func generateToken256() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate 256-bit token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func writeDevTokenFile(dataDir, token string) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("api: create data dir for .dev-token: %w", err)
	}
	target := filepath.Join(dataDir, ".dev-token")
	tmp, err := os.CreateTemp(dataDir, ".dev-token-*.tmp")
	if err != nil {
		return fmt.Errorf("api: create temp .dev-token: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.WriteString(token + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	committed = true
	return nil
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Mandatory local security headers (SEC-NET-02). Never emit Access-Control-Allow-Origin.
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", cspHeaderValue)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Vary", "Sec-Fetch-Dest, Sec-Fetch-Mode, Sec-Fetch-Site")

		// 1. Anti-DNS-rebinding Host validation: strictly 127.0.0.1[:port] or localhost[:port].
		if !s.isAllowedHost(r.Host) {
			writeError(w, http.StatusForbidden, config.ErrForbidden,
				fmt.Sprintf("en-tête Host refusé (%q) : accès strictement réservé à 127.0.0.1 / localhost", r.Host))
			return
		}

		// 2. Origin & Sec-Fetch-Site validation on state-changing HTTP methods (POST/PUT/DELETE).
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete {
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
				if !s.isAllowedOrigin(origin, r.Host) {
					writeError(w, http.StatusForbidden, config.ErrForbidden,
						fmt.Sprintf("en-tête Origin refusé (%q)", origin))
					return
				}
			}
			if sfs := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); sfs != "" {
				if !s.isAllowedSecFetchSite(sfs, r.Header.Get("Origin")) {
					writeError(w, http.StatusForbidden, config.ErrForbidden,
						fmt.Sprintf("en-tête Sec-Fetch-Site refusé (%q)", sfs))
					return
				}
			}
		}

		// 3. Authentication on all /api/v1/* endpoints.
		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			// Master token MUST NEVER be passed in URL query string (SEC-NET-02, Q07).
			if r.URL.Query().Has("token") {
				writeError(w, http.StatusForbidden, config.ErrForbidden,
					"le jeton maître ne doit jamais être transmis en paramètre d'URL")
				return
			}

			headerTok := strings.TrimSpace(r.Header.Get(cockpitTokenHeader))
			if headerTok != "" {
				if !constantTimeEqual(headerTok, s.token) {
					writeError(w, http.StatusForbidden, config.ErrForbidden,
						"jeton X-Cockpit-Token invalide")
					return
				}
				next.ServeHTTP(wrapAPI405Writer(w), r)
				return
			}

			// Download routes marked [ticket] accept a single-use 30s opaque ticket bound to the route.
			if r.Method == http.MethodGet && isTicketProtectedRoute(r.URL.Path) {
				ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
				if ticket != "" && s.consumeDownloadTicket(ticket, r) {
					next.ServeHTTP(wrapAPI405Writer(w), r)
					return
				}
			}

			writeError(w, http.StatusForbidden, config.ErrForbidden,
				"en-tête X-Cockpit-Token requis")
			return
		}

		// 4. Scoped framing & CSP headers for static read-only docs (/architecture-docs/* ONLY).
		if isArchitectureDocsPath(r.URL.Path) || isArchitectureDocsPath(r.URL.RawPath) {
			if hasUnsafeDocsURLPath(r.URL) {
				writeError(w, http.StatusBadRequest, config.ErrUsage, "chemin de documentation invalide")
				return
			}
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				w.Header().Set("X-Frame-Options", "SAMEORIGIN")
				w.Header().Set("Content-Security-Policy", docsCSPHeaderValue)
				w.Header().Set("Cache-Control", "no-cache")
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isArchitectureDocsPath(p string) bool {
	return p == docsBasePath || strings.HasPrefix(p, docsBaseURL)
}

func hasUnsafeDocsURLPath(u *url.URL) bool {
	if u == nil {
		return true
	}
	if strings.Contains(u.Path, "..") || strings.ContainsAny(u.Path, "\\:\x00") ||
		strings.Contains(u.Path, "//") || strings.Contains(u.Path, "/.") {
		return true
	}
	if u.RawPath != "" {
		low := strings.ToLower(u.RawPath)
		if strings.Contains(low, "..") || strings.ContainsAny(low, "\\:\x00") ||
			strings.Contains(low, "//") || strings.Contains(low, "/.") ||
			strings.Contains(low, "%2e") || strings.Contains(low, "%2f") ||
			strings.Contains(low, "%5c") || strings.Contains(low, "%00") {
			return true
		}
	}
	return false
}

func (s *Server) isAllowedHost(hostHeader string) bool {
	if hostHeader == "" {
		return false
	}
	host := hostHeader
	port := ""
	if h, p, err := net.SplitHostPort(hostHeader); err == nil {
		host = h
		port = p
	} else if strings.Contains(hostHeader, ":") {
		// Malformed or IPv6 host rejected (IPv4 loopback / localhost only).
		return false
	}

	lowHost := strings.ToLower(host)
	if lowHost != "127.0.0.1" && lowHost != "localhost" {
		return false
	}

	if bp := s.boundPort.Load(); bp > 0 {
		if bp == 80 {
			if port != "" && port != "80" {
				return false
			}
		} else if port != strconv.Itoa(int(bp)) {
			return false
		}
	}
	return true
}

func (s *Server) isAllowedOrigin(origin, reqHost string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return false
	}
	if s.deps.Options.Dev && s.deps.Options.DevOrigin != "" && strings.EqualFold(origin, s.deps.Options.DevOrigin) {
		return true
	}
	if !s.isAllowedHost(u.Host) {
		return false
	}
	// If request host has an explicit port, Origin port must match it.
	if _, reqPort, err := net.SplitHostPort(reqHost); err == nil && reqPort != "" {
		_, origPort, origErr := net.SplitHostPort(u.Host)
		if origErr != nil || origPort != reqPort {
			return false
		}
	}
	return true
}

func (s *Server) isAllowedSecFetchSite(sfs, origin string) bool {
	switch strings.ToLower(sfs) {
	case "same-origin", "none":
		return true
	case "same-site":
		if s.deps.Options.Dev && s.deps.Options.DevOrigin != "" && strings.EqualFold(strings.TrimSpace(origin), s.deps.Options.DevOrigin) {
			return true
		}
		return false
	default:
		return false
	}
}

func (s *Server) consumeDownloadTicket(ticket string, r *http.Request) bool {
	// Match full route with remaining query parameters (without ticket=...) first, then bare path.
	canonical := canonicalRouteWithoutTicket(r.URL)
	if s.tickets.Consume(ticket, canonical) {
		return true
	}
	if canonical != r.URL.Path && s.tickets.Consume(ticket, r.URL.Path) {
		return true
	}
	return false
}

func canonicalRouteWithoutTicket(u *url.URL) string {
	q := u.Query()
	q.Del("ticket")
	encoded := q.Encode()
	if encoded == "" {
		return u.Path
	}
	return u.Path + "?" + encoded
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

type api405Writer struct {
	http.ResponseWriter
	wroteHdr   bool
	suppressed bool
}

func (w *api405Writer) WriteHeader(code int) {
	if w.wroteHdr {
		return
	}
	w.wroteHdr = true
	if code == http.StatusMethodNotAllowed && !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		w.suppressed = true
		w.Header().Del("Content-Length")
		writeError(w.ResponseWriter, http.StatusMethodNotAllowed, config.ErrUsage, "méthode HTTP non autorisée pour cette route API")
		return
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *api405Writer) Write(p []byte) (int, error) {
	if w.suppressed {
		return len(p), nil
	}
	if !w.wroteHdr {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *api405Writer) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type api405FlushWriter struct {
	*api405Writer
	flusher http.Flusher
}

func (w *api405FlushWriter) Flush() {
	if !w.suppressed {
		w.flusher.Flush()
	}
}

func wrapAPI405Writer(w http.ResponseWriter) http.ResponseWriter {
	base := &api405Writer{ResponseWriter: w}
	if f, ok := w.(http.Flusher); ok {
		return &api405FlushWriter{api405Writer: base, flusher: f}
	}
	return base
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code config.ErrorCode, message string) {
	writeJSON(w, status, config.NewErrorEnvelope(code, message))
}

func writeErrorEnvelope(w http.ResponseWriter, status int, env config.ErrorEnvelope) {
	writeJSON(w, status, env)
}

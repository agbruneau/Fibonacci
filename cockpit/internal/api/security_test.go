package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
)

func newTestServer(t *testing.T, mutate func(*api.Deps)) *api.Server {
	t.Helper()
	dataDir := t.TempDir()
	files, err := fibcapi.NewFileStore(dataDir, "")
	if err != nil {
		t.Fatalf("NewFileStore failed: %v", err)
	}
	t.Cleanup(func() { _ = files.Close() })

	cfg := config.DefaultConfig()
	deps := api.Deps{
		Config:     &cfg,
		ConfigPath: filepath.Join(dataDir, "config.json"),
		Options: config.ServerOptions{
			Port:           8765,
			DataDir:        dataDir,
			MaxUploadBytes: 1 << 20,
		},
		Files: files,
	}
	if mutate != nil {
		mutate(&deps)
	}
	srv, err := api.NewServer(deps)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func TestSecurityMiddlewareRejectsBadHostOriginAndMissingToken(t *testing.T) {
	srv := newTestServer(t, nil)
	h := srv.Handler()
	tok := srv.Token()

	// 1. GET / injects <meta name="cockpit-token">, sets Cache-Control: no-store and security headers, zero ACAO.
	reqIndex := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/", nil)
	reqIndex.Host = "127.0.0.1:8765"
	recIndex := httptest.NewRecorder()
	h.ServeHTTP(recIndex, reqIndex)

	if recIndex.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", recIndex.Code)
	}
	indexBody := recIndex.Body.String()
	if !strings.Contains(indexBody, `<meta name="cockpit-token" content="`+tok+`"`) {
		t.Fatalf("GET / did not inject master token into meta tag")
	}
	if got := recIndex.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("GET / Cache-Control = %q, want no-store", got)
	}
	if got := recIndex.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := recIndex.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := recIndex.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin must be empty, got %q", got)
	}
	if !strings.Contains(recIndex.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("missing strict CSP header: %q", recIndex.Header().Get("Content-Security-Policy"))
	}

	// 2. Evil Host -> 403 ERR_FORBIDDEN.
	reqHost := httptest.NewRequest(http.MethodGet, "http://evil.local/api/v1/env", nil)
	reqHost.Host = "evil.local"
	reqHost.Header.Set("X-Cockpit-Token", tok)
	recHost := httptest.NewRecorder()
	h.ServeHTTP(recHost, reqHost)
	if recHost.Code != http.StatusForbidden {
		t.Fatalf("evil Host status = %d, want 403", recHost.Code)
	}

	// 3. Evil Origin on POST -> 403 ERR_FORBIDDEN.
	reqOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/v1/env/refresh", nil)
	reqOrigin.Host = "127.0.0.1:8765"
	reqOrigin.Header.Set("Origin", "http://evil.local")
	reqOrigin.Header.Set("X-Cockpit-Token", tok)
	recOrigin := httptest.NewRecorder()
	h.ServeHTTP(recOrigin, reqOrigin)
	if recOrigin.Code != http.StatusForbidden {
		t.Fatalf("evil Origin status = %d, want 403", recOrigin.Code)
	}

	// 4. Cross-site Sec-Fetch-Site on POST -> 403 ERR_FORBIDDEN.
	reqSFS := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/v1/env/refresh", nil)
	reqSFS.Host = "127.0.0.1:8765"
	reqSFS.Header.Set("Sec-Fetch-Site", "cross-site")
	reqSFS.Header.Set("X-Cockpit-Token", tok)
	recSFS := httptest.NewRecorder()
	h.ServeHTTP(recSFS, reqSFS)
	if recSFS.Code != http.StatusForbidden {
		t.Fatalf("cross-site Sec-Fetch-Site status = %d, want 403", recSFS.Code)
	}

	// 5. Missing X-Cockpit-Token on REST and SSE -> 403 ERR_FORBIDDEN.
	for _, path := range []string{"/api/v1/env", "/api/v1/telemetry/stream", "/api/v1/jobs/j1/events"} {
		reqNoTok := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765"+path, nil)
		reqNoTok.Host = "127.0.0.1:8765"
		recNoTok := httptest.NewRecorder()
		h.ServeHTTP(recNoTok, reqNoTok)
		if recNoTok.Code != http.StatusForbidden {
			t.Errorf("missing token on %s: status = %d, want 403", path, recNoTok.Code)
		}
	}

	// 6. Master token in URL query string (?token=...) MUST be rejected -> 403 ERR_FORBIDDEN.
	reqQueryTok := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/env?token="+tok, nil)
	reqQueryTok.Host = "127.0.0.1:8765"
	reqQueryTok.Header.Set("X-Cockpit-Token", tok)
	recQueryTok := httptest.NewRecorder()
	h.ServeHTTP(recQueryTok, reqQueryTok)
	if recQueryTok.Code != http.StatusForbidden {
		t.Fatalf("?token= query param must be rejected with 403, got %d", recQueryTok.Code)
	}

	// 7. --dev mode writes .cockpit-data/.dev-token and allows --dev-origin.
	devDir := t.TempDir()
	devSrv := newTestServer(t, func(d *api.Deps) {
		d.Options.DataDir = devDir
		d.Options.Dev = true
		d.Options.DevOrigin = "http://127.0.0.1:5173"
	})
	devTokenRaw, err := os.ReadFile(filepath.Join(devDir, ".dev-token"))
	if err != nil {
		t.Fatalf("expected .dev-token file in --dev mode: %v", err)
	}
	if strings.TrimSpace(string(devTokenRaw)) != devSrv.Token() {
		t.Fatalf(".dev-token mismatch")
	}

	reqDevOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/v1/env/refresh", nil)
	reqDevOrigin.Host = "127.0.0.1:8765"
	reqDevOrigin.Header.Set("Origin", "http://127.0.0.1:5173")
	reqDevOrigin.Header.Set("Sec-Fetch-Site", "same-site")
	reqDevOrigin.Header.Set("X-Cockpit-Token", devSrv.Token())
	recDevOrigin := httptest.NewRecorder()
	devSrv.Handler().ServeHTTP(recDevOrigin, reqDevOrigin)
	if recDevOrigin.Code != http.StatusOK {
		t.Fatalf("--dev origin request status = %d, want 200", recDevOrigin.Code)
	}
}

func TestDownloadTicketSingleUseAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	dataDir := t.TempDir()
	files, err := fibcapi.NewFileStore(dataDir, "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer func() { _ = files.Close() }()
	if err := os.WriteFile(filepath.Join(files.ExportsDir(), "f1.fibc"), []byte("FIBC_DATA"), 0o600); err != nil {
		t.Fatalf("write export: %v", err)
	}
	if err := os.WriteFile(filepath.Join(files.ExportsDir(), "f2.fibc"), []byte("OTHER"), 0o600); err != nil {
		t.Fatalf("write export 2: %v", err)
	}

	cfg := config.DefaultConfig()
	srv2, err := api.NewServer(api.Deps{
		Config:      &cfg,
		Options:     config.ServerOptions{Port: 8765, DataDir: dataDir, MaxUploadBytes: 1 << 20},
		Files:       files,
		TicketTTL:   30 * time.Second,
		TicketClock: clock,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	h := srv2.Handler()
	tok := srv2.Token()

	issueTicket := func(route string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"route": route})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/v1/downloads/ticket", bytes.NewReader(body))
		req.Host = "127.0.0.1:8765"
		req.Header.Set("X-Cockpit-Token", tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("issue ticket for %s failed: status=%d body=%s", route, rec.Code, rec.Body.String())
		}
		var out struct {
			Ticket       string `json:"ticket"`
			ExpiresInSec int    `json:"expires_in_sec"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode ticket: %v", err)
		}
		if out.ExpiresInSec != 30 || out.Ticket == "" {
			t.Fatalf("unexpected ticket response: %+v", out)
		}
		return out.Ticket
	}

	// 1. First consumption on exact route -> 200 OK without X-Cockpit-Token header.
	t1 := issueTicket("/api/v1/fibc/exports/f1.fibc")
	req1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/fibc/exports/f1.fibc?ticket="+t1, nil)
	req1.Host = "127.0.0.1:8765"
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK || rec1.Body.String() != "FIBC_DATA" {
		t.Fatalf("first ticket consumption: status=%d body=%q", rec1.Code, rec1.Body.String())
	}

	// 2. Second consumption of same ticket -> 403 (single-use!).
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/fibc/exports/f1.fibc?ticket="+t1, nil)
	req2.Host = "127.0.0.1:8765"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("second ticket consumption status = %d, want 403", rec2.Code)
	}

	// 3. Ticket used against a different route -> 403.
	tWrongRoute := issueTicket("/api/v1/fibc/exports/f1.fibc")
	reqWrong := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/fibc/exports/f2.fibc?ticket="+tWrongRoute, nil)
	reqWrong.Host = "127.0.0.1:8765"
	recWrong := httptest.NewRecorder()
	h.ServeHTTP(recWrong, reqWrong)
	if recWrong.Code != http.StatusForbidden {
		t.Fatalf("ticket on wrong route status = %d, want 403", recWrong.Code)
	}

	// 4. Ticket expired after 31s (> 30s TTL) -> 403.
	tExpired := issueTicket("/api/v1/fibc/exports/f1.fibc")
	now = now.Add(31 * time.Second)
	reqExp := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/fibc/exports/f1.fibc?ticket="+tExpired, nil)
	reqExp.Host = "127.0.0.1:8765"
	recExp := httptest.NewRecorder()
	h.ServeHTTP(recExp, reqExp)
	if recExp.Code != http.StatusForbidden {
		t.Fatalf("expired ticket status = %d, want 403", recExp.Code)
	}
}

func TestHandleSPAReturns404WithoutTokenLeakOnMissingAssets(t *testing.T) {
	dataDir := t.TempDir()
	files, err := fibcapi.NewFileStore(dataDir, "")
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer func() { _ = files.Close() }()
	if err := os.WriteFile(filepath.Join(files.ExportsDir(), "sample.fibc"), []byte("0123456789ABCDEF"), 0o600); err != nil {
		t.Fatalf("write export: %v", err)
	}
	if err := os.WriteFile(filepath.Join(files.ProfilesDir(), "cpu.pprof"), []byte("PPROF_PAYLOAD_DATA"), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}

	memFS := fstest.MapFS{
		"index.html":          {Data: []byte(`<!doctype html><meta name="cockpit-token" content="__COCKPIT_TOKEN__"><body>SPA</body>`)},
		"assets/app-abc12.js": {Data: []byte(`console.log("cockpit");`)},
	}

	srv := newTestServer(t, func(d *api.Deps) {
		d.WebFS = memFS
		d.Files = files
		d.Options.Port = 8765
	})
	h := srv.Handler()
	tok := srv.Token()

	// 1. Missing static assets (/assets/missing.js and /favicon.ico) MUST return 404 JSON without leaking token or index.html.
	for _, p := range []string{"/assets/missing.js", "/favicon.ico"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodGet, p, "", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status=%d, want 404 (body=%s)", p, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if strings.Contains(body, "__COCKPIT_TOKEN__") || strings.Contains(body, tok) || strings.Contains(body, "<!doctype") {
			t.Fatalf("GET %s leaked SPA HTML or token: %s", p, body)
		}
		if !strings.Contains(body, string(config.ErrNotFound)) {
			t.Fatalf("GET %s expected ERR_NOT_FOUND JSON, got %s", p, body)
		}
	}

	// 2. Existing /assets/* returns immutable Cache-Control + strong ETag + 304 Not Modified on If-None-Match.
	recAsset := httptest.NewRecorder()
	h.ServeHTTP(recAsset, apiReq(http.MethodGet, "/assets/app-abc12.js", "", nil))
	if recAsset.Code != http.StatusOK {
		t.Fatalf("GET /assets/app-abc12.js status=%d, want 200", recAsset.Code)
	}
	if cc := recAsset.Header().Get("Cache-Control"); cc != "private, max-age=31536000, immutable" {
		t.Fatalf("asset Cache-Control = %q, want private, max-age=31536000, immutable", cc)
	}
	etag := recAsset.Header().Get("ETag")
	if len(etag) != 34 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Fatalf("expected quoted 16-byte SHA-256 hex ETag, got %q", etag)
	}

	req304 := apiReq(http.MethodGet, "/assets/app-abc12.js", "", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 {
		t.Fatalf("conditional GET asset status=%d len=%d, want 304 empty body", rec304.Code, rec304.Body.Len())
	}

	// 3. /api/v1/* returns Cache-Control: no-store + hardened CSP + 5 companion headers.
	recEnv := httptest.NewRecorder()
	h.ServeHTTP(recEnv, apiReq(http.MethodGet, "/api/v1/env", tok, nil))
	if recEnv.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/env status=%d", recEnv.Code)
	}
	if cc := recEnv.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("/api/v1/env Cache-Control = %q, want no-store", cc)
	}
	wantHeaders := map[string]string{
		"Content-Security-Policy":      "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",
		"Referrer-Policy":              "no-referrer",
		"Permissions-Policy":           "camera=(), geolocation=(), microphone=()",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Vary":                         "Sec-Fetch-Dest, Sec-Fetch-Mode, Sec-Fetch-Site",
	}
	for k, want := range wantHeaders {
		if got := recEnv.Header().Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}

	// 4. 405 Method Not Allowed on /api/v1/* returns canonical JSON ErrorEnvelope (ERR_USAGE).
	rec405 := httptest.NewRecorder()
	h.ServeHTTP(rec405, apiReq(http.MethodPost, "/api/v1/env", tok, nil))
	if rec405.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/env status=%d, want 405", rec405.Code)
	}
	var env405 config.ErrorEnvelope
	if err := json.Unmarshal(rec405.Body.Bytes(), &env405); err != nil {
		t.Fatalf("405 on /api/v1/env must return JSON ErrorEnvelope, got %q (%v)", rec405.Body.String(), err)
	}
	if env405.Error.Code != config.ErrUsage {
		t.Fatalf("405 ErrorEnvelope code = %q, want %q", env405.Error.Code, config.ErrUsage)
	}

	// 5. Missing port on Host when boundPort != 80 MUST be rejected with 403 ERR_FORBIDDEN.
	reqNoPort := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/env", nil)
	reqNoPort.Host = "127.0.0.1"
	reqNoPort.Header.Set("X-Cockpit-Token", tok)
	recNoPort := httptest.NewRecorder()
	h.ServeHTTP(recNoPort, reqNoPort)
	if recNoPort.Code != http.StatusForbidden {
		t.Fatalf("Host without explicit port when boundPort=8765 status=%d, want 403", recNoPort.Code)
	}

	// 6. Export and profile downloads use http.ServeContent (Content-Length + Range 206).
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/api/v1/fibc/exports/sample.fibc", "0123"},
		{"/api/v1/fibcpu/profiles/cpu.pprof", "PPRO"},
	} {
		reqRange := apiReq(http.MethodGet, tc.path, tok, nil)
		reqRange.Header.Set("Range", "bytes=0-3")
		recRange := httptest.NewRecorder()
		h.ServeHTTP(recRange, reqRange)
		if recRange.Code != http.StatusPartialContent || recRange.Body.String() != tc.want {
			t.Fatalf("Range GET %s status=%d body=%q, want 206 %q", tc.path, recRange.Code, recRange.Body.String(), tc.want)
		}
		if recRange.Header().Get("Content-Length") != "4" {
			t.Fatalf("Range GET %s Content-Length=%q, want 4", tc.path, recRange.Header().Get("Content-Length"))
		}
	}
}

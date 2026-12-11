package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/docsapi"
)

const (
	wantDefaultCSP = "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
	wantDocsCSP    = "default-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'none'; frame-src 'self'; frame-ancestors 'self'; object-src 'none'; base-uri 'self'"
)

func seedAtlasRepo(t *testing.T) (repoRoot string, atlasDir string) {
	t.Helper()
	repoRoot = t.TempDir()
	atlasDir = filepath.Join(repoRoot, "architecture", "atlas")
	for _, sub := range []string{"artifacts", "assets"} {
		if err := os.MkdirAll(filepath.Join(atlasDir, sub), 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}

	// Place a sensitive README outside atlas/ to prove traversal can never read it.
	if err := os.WriteFile(filepath.Join(repoRoot, "architecture", "README.md"), []byte("OUTSIDE_SECRET_README"), 0o600); err != nil {
		t.Fatalf("write outside README: %v", err)
	}

	manifest := `{
  "schemaVersion": 1,
  "title": "Atlas d'architecture — Fibonacci",
  "revision": "ba8c7a0b1c71d39eae53f7899c804af9fe623cb7",
  "generatedAt": "2026-12-10",
  "portalEntry": "index.html",
  "summary": {
    "diagramsCount": 5,
    "diagnosticsCount": 5,
    "verifiedCitations": 188,
    "analyzedFiles": 120,
    "errors": 0,
    "cycles": 0
  },
  "diagrams": [
    {
      "id": "architecture",
      "type": "architecture",
      "title": "Architecture globale",
      "description": "Vue d'ensemble du monorepo",
      "file": "artifacts/fibonacci-architecture.html",
      "citations": 21,
      "highlights": ["0 CU"]
    }
  ],
  "diagnostics": [
    {
      "id": "cockpit-go",
      "scope": "cockpit",
      "language": "go",
      "title": "Cockpit Go",
      "description": "Analyse statique Go",
      "file": "artifacts/analysis-cockpit-go.html",
      "analyzedFiles": 40,
      "modules": 16,
      "edges": 32,
      "findings": {"total": 1, "error": 0, "warning": 0, "info": 1},
      "topLead": "internal/api"
    }
  ],
  "sadDocuments": [
    {"id": "readme", "title": "README", "path": "../README.md", "kind": "markdown"}
  ]
}`

	files := map[string]string{
		"index.html":                            "<!doctype html><html><body>Atlas Portal</body></html>",
		"styles.css":                            "body { background: #111; }",
		"app.js":                                "window.__ATLAS_LOADED__ = true;",
		"manifest.json":                         manifest,
		"manifest-data.js":                      "window.FIBONACCI_ATLAS_MANIFEST = {};",
		"artifacts/fibonacci-architecture.html": "<!doctype html><html><body>Arch Diagram</body></html>",
		"artifacts/analysis-cockpit-go.html":    "<!doctype html><html><body>Cockpit Analysis</body></html>",
		"assets/logo.svg":                       `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		"assets/pixel.png":                      "\x89PNG\r\n\x1a\n",
		"favicon.ico":                           "\x00\x00\x01\x00",
		"README.md":                             "# Disallowed markdown",
	}
	for rel, content := range files {
		dst := filepath.Join(atlasDir, filepath.FromSlash(rel))
		if err := os.WriteFile(dst, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return repoRoot, atlasDir
}

func TestArchitectureDocsAPIAuthAndFallback(t *testing.T) {
	// 1. Store unavailable (Docs == nil) -> 200 with available: false, manifest: null.
	srvNil := newTestServer(t, nil)
	hNil := srvNil.Handler()
	tokNil := srvNil.Token()

	// Without token -> 403 ERR_FORBIDDEN.
	recNoTok := httptest.NewRecorder()
	hNil.ServeHTTP(recNoTok, apiReq(http.MethodGet, "/api/v1/docs/architecture", "", nil))
	if recNoTok.Code != http.StatusForbidden {
		t.Fatalf("missing token status = %d, want 403", recNoTok.Code)
	}
	if got := recNoTok.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("403 X-Frame-Options = %q, want DENY", got)
	}

	// Token in URL query -> 403 ERR_FORBIDDEN.
	recQueryTok := httptest.NewRecorder()
	hNil.ServeHTTP(recQueryTok, apiReq(http.MethodGet, "/api/v1/docs/architecture?token="+tokNil, tokNil, nil))
	if recQueryTok.Code != http.StatusForbidden {
		t.Fatalf("?token= status = %d, want 403", recQueryTok.Code)
	}

	// Valid token when Docs == nil -> 200 available: false, manifest: null.
	recAvailFalse := httptest.NewRecorder()
	hNil.ServeHTTP(recAvailFalse, apiReq(http.MethodGet, "/api/v1/docs/architecture", tokNil, nil))
	if recAvailFalse.Code != http.StatusOK {
		t.Fatalf("nil docs status = %d, want 200 (body=%s)", recAvailFalse.Code, recAvailFalse.Body.String())
	}
	if got := recAvailFalse.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("/api/v1/docs/architecture X-Frame-Options = %q, want DENY", got)
	}
	if got := recAvailFalse.Header().Get("Content-Security-Policy"); got != wantDefaultCSP {
		t.Fatalf("/api/v1/docs/architecture CSP = %q, want %q", got, wantDefaultCSP)
	}
	var payload struct {
		Available bool            `json:"available"`
		BaseURL   string          `json:"base_url"`
		PortalURL string          `json:"portal_url"`
		Manifest  json.RawMessage `json:"manifest"`
	}
	if err := json.Unmarshal(recAvailFalse.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode unavailable payload: %v", err)
	}
	if payload.Available || payload.BaseURL != "/architecture-docs/" || payload.PortalURL != "/architecture-docs/index.html" || string(payload.Manifest) != "null" {
		t.Fatalf("unexpected unavailable payload: %+v (manifest=%s)", payload, string(payload.Manifest))
	}

	// Static file routes when Docs == nil: valid path -> 404, disallowed ext -> 403, bad path -> 400.
	recStatic404 := httptest.NewRecorder()
	hNil.ServeHTTP(recStatic404, apiReq(http.MethodGet, "/architecture-docs/index.html", "", nil))
	if recStatic404.Code != http.StatusNotFound {
		t.Fatalf("nil docs static index status = %d, want 404", recStatic404.Code)
	}
	recStaticExt := httptest.NewRecorder()
	hNil.ServeHTTP(recStaticExt, apiReq(http.MethodGet, "/architecture-docs/README.md", "", nil))
	if recStaticExt.Code != http.StatusForbidden {
		t.Fatalf("nil docs disallowed ext status = %d, want 403", recStaticExt.Code)
	}

	// 2. Existing atlas dir WITHOUT manifest.json -> 200 available: false, manifest: null.
	noManifestRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(noManifestRepo, "architecture", "atlas"), 0o700); err != nil {
		t.Fatalf("mkdir atlas: %v", err)
	}
	noManifestStore, err := docsapi.NewStore(noManifestRepo)
	if err != nil {
		t.Fatalf("NewStore(no manifest): %v", err)
	}
	t.Cleanup(func() { _ = noManifestStore.Close() })
	srvNoMan := newTestServer(t, func(d *api.Deps) { d.Docs = noManifestStore })
	recNoMan := httptest.NewRecorder()
	srvNoMan.Handler().ServeHTTP(recNoMan, apiReq(http.MethodGet, "/api/v1/docs/architecture", srvNoMan.Token(), nil))
	if recNoMan.Code != http.StatusOK || !strings.Contains(recNoMan.Body.String(), `"available":false`) || !strings.Contains(recNoMan.Body.String(), `"manifest":null`) {
		t.Fatalf("missing manifest.json got status=%d body=%s", recNoMan.Code, recNoMan.Body.String())
	}

	// 3. Corrupt manifest.json -> 500 ERR_RUNTIME_IO.
	if err := os.WriteFile(filepath.Join(noManifestRepo, "architecture", "atlas", "manifest.json"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatalf("write corrupt manifest: %v", err)
	}
	recCorrupt := httptest.NewRecorder()
	srvNoMan.Handler().ServeHTTP(recCorrupt, apiReq(http.MethodGet, "/api/v1/docs/architecture", srvNoMan.Token(), nil))
	if recCorrupt.Code != http.StatusInternalServerError || !strings.Contains(recCorrupt.Body.String(), string(config.ErrRuntimeIO)) {
		t.Fatalf("corrupt manifest got status=%d body=%s, want 500 ERR_RUNTIME_IO", recCorrupt.Code, recCorrupt.Body.String())
	}
}

func TestArchitectureDocsStaticServingHeadersAndSecurityIsolation(t *testing.T) {
	repoRoot, atlasDir := seedAtlasRepo(t)
	ds, err := docsapi.NewStore(repoRoot)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = ds.Close() })

	srv := newTestServer(t, func(d *api.Deps) {
		d.Docs = ds
	})
	h := srv.Handler()
	tok := srv.Token()

	// 1. GET /api/v1/docs/architecture -> 200 with full manifest and strict DENY + default CSP.
	recMeta := httptest.NewRecorder()
	h.ServeHTTP(recMeta, apiReq(http.MethodGet, "/api/v1/docs/architecture", tok, nil))
	if recMeta.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/docs/architecture status=%d body=%s", recMeta.Code, recMeta.Body.String())
	}
	if got := recMeta.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("/api/v1/docs/architecture X-Frame-Options = %q, want DENY", got)
	}
	if got := recMeta.Header().Get("Content-Security-Policy"); got != wantDefaultCSP {
		t.Fatalf("/api/v1/docs/architecture CSP = %q, want %q", got, wantDefaultCSP)
	}
	var meta struct {
		Available bool             `json:"available"`
		BaseURL   string           `json:"base_url"`
		PortalURL string           `json:"portal_url"`
		Manifest  docsapi.Manifest `json:"manifest"`
	}
	if err := json.Unmarshal(recMeta.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if !meta.Available || meta.BaseURL != "/architecture-docs/" || meta.PortalURL != "/architecture-docs/index.html" {
		t.Fatalf("unexpected meta envelope: %+v", meta)
	}
	if meta.Manifest.SchemaVersion != 1 || len(meta.Manifest.Diagrams) != 1 || len(meta.Manifest.Diagnostics) != 1 || len(meta.Manifest.SadDocuments) != 1 {
		t.Fatalf("unexpected manifest content: %+v", meta.Manifest)
	}

	// 2. GET / and GET /architecture-docs-other MUST keep X-Frame-Options: DENY and exact cspHeaderValue.
	for _, spaPath := range []string{"/", "/architecture-docs-other"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodGet, spaPath, "", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", spaPath, rec.Code)
		}
		if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("GET %s X-Frame-Options = %q, want DENY", spaPath, got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != wantDefaultCSP {
			t.Errorf("GET %s CSP = %q, want %q", spaPath, got, wantDefaultCSP)
		}
	}

	// 3. GET /architecture-docs -> 302 redirect to /architecture-docs/index.html (preserving query).
	recRedir := httptest.NewRecorder()
	h.ServeHTTP(recRedir, apiReq(http.MethodGet, "/architecture-docs?embed=1&doc=architecture", "", nil))
	if recRedir.Code != http.StatusFound {
		t.Fatalf("GET /architecture-docs status=%d, want 302", recRedir.Code)
	}
	if loc := recRedir.Header().Get("Location"); loc != "/architecture-docs/index.html?embed=1&doc=architecture" {
		t.Fatalf("Location = %q, want /architecture-docs/index.html?embed=1&doc=architecture", loc)
	}

	// 4. GET /architecture-docs/ serves index.html directly with SAMEORIGIN and scoped CSP.
	recSlash := httptest.NewRecorder()
	h.ServeHTTP(recSlash, apiReq(http.MethodGet, "/architecture-docs/", "", nil))
	if recSlash.Code != http.StatusOK || !strings.Contains(recSlash.Body.String(), "Atlas Portal") {
		t.Fatalf("GET /architecture-docs/ status=%d body=%q", recSlash.Code, recSlash.Body.String())
	}
	assertDocsSecurityHeaders(t, "/architecture-docs/", recSlash.Header())

	// 5. All allowed extensions serve with deterministic Content-Type and scoped headers.
	assetChecks := []struct {
		urlPath  string
		wantCT   string
		wantBody string
	}{
		{"/architecture-docs/index.html", "text/html; charset=utf-8", "Atlas Portal"},
		{"/architecture-docs/styles.css", "text/css; charset=utf-8", "background: #111"},
		{"/architecture-docs/app.js", "text/javascript; charset=utf-8", "__ATLAS_LOADED__"},
		{"/architecture-docs/manifest.json", "application/json; charset=utf-8", `"schemaVersion": 1`},
		{"/architecture-docs/artifacts/fibonacci-architecture.html", "text/html; charset=utf-8", "Arch Diagram"},
		{"/architecture-docs/assets/logo.svg", "image/svg+xml", "<svg"},
		{"/architecture-docs/assets/pixel.png", "image/png", "\x89PNG"},
		{"/architecture-docs/favicon.ico", "image/x-icon", "\x00\x00\x01\x00"},
	}
	for _, tc := range assetChecks {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodGet, tc.urlPath, "", nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s status=%d, want 200 (body=%s)", tc.urlPath, rec.Code, rec.Body.String())
			continue
		}
		if gotCT := rec.Header().Get("Content-Type"); gotCT != tc.wantCT {
			t.Errorf("GET %s Content-Type=%q, want %q", tc.urlPath, gotCT, tc.wantCT)
		}
		if !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Errorf("GET %s missing expected content %q", tc.urlPath, tc.wantBody)
		}
		assertDocsSecurityHeaders(t, tc.urlPath, rec.Header())
	}

	// HEAD request returns 200 with empty body.
	recHead := httptest.NewRecorder()
	h.ServeHTTP(recHead, apiReq(http.MethodHead, "/architecture-docs/index.html", "", nil))
	if recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Fatalf("HEAD /architecture-docs/index.html status=%d len=%d", recHead.Code, recHead.Body.Len())
	}

	// Missing allowed file -> 404.
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, apiReq(http.MethodGet, "/architecture-docs/missing.html", "", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("missing doc status=%d, want 404", rec404.Code)
	}

	// Disallowed extension -> 403.
	recExt := httptest.NewRecorder()
	h.ServeHTTP(recExt, apiReq(http.MethodGet, "/architecture-docs/README.md", "", nil))
	if recExt.Code != http.StatusForbidden {
		t.Fatalf("disallowed ext status=%d, want 403", recExt.Code)
	}

	// Directory trailing slash -> 400.
	recDirSlash := httptest.NewRecorder()
	h.ServeHTTP(recDirSlash, apiReq(http.MethodGet, "/architecture-docs/artifacts/", "", nil))
	if recDirSlash.Code != http.StatusBadRequest {
		t.Fatalf("trailing dir slash status=%d, want 400", recDirSlash.Code)
	}

	// Non-GET method keeps DENY and is rejected (405).
	recPost := httptest.NewRecorder()
	h.ServeHTTP(recPost, apiReq(http.MethodPost, "/architecture-docs/index.html", "", nil))
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /architecture-docs/index.html status=%d, want 405", recPost.Code)
	}
	if got := recPost.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("POST /architecture-docs/index.html X-Frame-Options=%q, want DENY", got)
	}

	// Bad Host on /architecture-docs/* MUST still get 403 ERR_FORBIDDEN with DENY.
	for _, p := range []string{"/architecture-docs", "/architecture-docs/", "/architecture-docs/index.html", "/api/v1/docs/architecture"} {
		reqEvil := httptest.NewRequest(http.MethodGet, "http://evil.example"+p, nil)
		reqEvil.Host = "evil.example"
		reqEvil.Header.Set("X-Cockpit-Token", tok)
		recEvil := httptest.NewRecorder()
		h.ServeHTTP(recEvil, reqEvil)
		if recEvil.Code != http.StatusForbidden {
			t.Errorf("evil Host on %s status=%d, want 403", p, recEvil.Code)
		}
		if got := recEvil.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("evil Host on %s X-Frame-Options=%q, want DENY", p, got)
		}
	}

	// Path traversal & encoded path smuggling vectors MUST be rejected with 400 (never 200/301 and never leaking README).
	traversalPaths := []string{
		"/architecture-docs/../README.md",
		"/architecture-docs/%2e%2e/README.md",
		"/architecture-docs/artifacts/..%2f..%2fREADME.md",
		"/architecture-docs/..%5cREADME.md",
		"/architecture-docs/artifacts%5cfibonacci-architecture.html",
		"/architecture-docs/artifacts%2ffibonacci-architecture.html",
		"/architecture-docs/index%2ehtml",
		"/architecture-docs/artifacts//fibonacci-architecture.html",
		"/architecture-docs/./index.html",
		"/architecture-docs/.hidden.html",
		"/architecture-docs/..",
	}
	for _, tp := range traversalPaths {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, apiReq(http.MethodGet, tp, "", nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("traversal %s status=%d, want 400 (body=%s)", tp, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "OUTSIDE_SECRET_README") {
			t.Fatalf("traversal %s leaked outside file!", tp)
		}
		if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("traversal %s X-Frame-Options=%q, want DENY", tp, got)
		}
	}

	// Symlink inside atlas -> 403 ERR_FORBIDDEN.
	t.Run("SymlinkRejection", func(t *testing.T) {
		outside := filepath.Join(repoRoot, "architecture", "outside.html")
		if err := os.WriteFile(outside, []byte("<html>OUTSIDE</html>"), 0o600); err != nil {
			t.Fatalf("write outside html: %v", err)
		}
		linkPath := filepath.Join(atlasDir, "escape.html")
		if err := os.Symlink(outside, linkPath); err != nil {
			t.Skipf("os.Symlink unavailable: %v", err)
		}
		recLink := httptest.NewRecorder()
		h.ServeHTTP(recLink, apiReq(http.MethodGet, "/architecture-docs/escape.html", "", nil))
		if recLink.Code != http.StatusForbidden {
			t.Fatalf("symlink doc status=%d, want 403 (body=%s)", recLink.Code, recLink.Body.String())
		}
		if strings.Contains(recLink.Body.String(), "OUTSIDE") {
			t.Fatalf("symlink doc leaked outside target!")
		}
	})
}

func TestArchitectureDocsOverRealHTTPWire(t *testing.T) {
	repoRoot, _ := seedAtlasRepo(t)
	ds, err := docsapi.NewStore(repoRoot)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = ds.Close() })

	srv := newTestServer(t, func(d *api.Deps) {
		d.Docs = ds
		d.Options.Port = 0
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}
	srv.SetBoundPort(port)

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Encoded traversal over real HTTP wire must return 400 (not 301 redirect and not 200).
	respTrav, err := client.Get(ts.URL + "/architecture-docs/%2e%2e/README.md")
	if err != nil {
		t.Fatalf("wire traversal request failed: %v", err)
	}
	travBody, _ := io.ReadAll(respTrav.Body)
	_ = respTrav.Body.Close()
	if respTrav.StatusCode != http.StatusBadRequest {
		t.Fatalf("wire %%2e%%2e traversal status=%d, want 400 (body=%s)", respTrav.StatusCode, string(travBody))
	}
	if strings.Contains(string(travBody), "OUTSIDE_SECRET_README") {
		t.Fatalf("wire traversal leaked README")
	}

	// Real wire GET /architecture-docs/artifacts/fibonacci-architecture.html -> 200 with SAMEORIGIN + scoped CSP.
	respArt, err := client.Get(ts.URL + "/architecture-docs/artifacts/fibonacci-architecture.html")
	if err != nil {
		t.Fatalf("wire artifact request failed: %v", err)
	}
	artBody, _ := io.ReadAll(respArt.Body)
	_ = respArt.Body.Close()
	if respArt.StatusCode != http.StatusOK || !strings.Contains(string(artBody), "Arch Diagram") {
		t.Fatalf("wire artifact status=%d body=%q", respArt.StatusCode, string(artBody))
	}
	assertDocsSecurityHeaders(t, "/architecture-docs/artifacts/fibonacci-architecture.html", respArt.Header)
}

func assertDocsSecurityHeaders(t *testing.T, route string, h http.Header) {
	t.Helper()
	if got := h.Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Errorf("%s X-Frame-Options = %q, want SAMEORIGIN", route, got)
	}
	if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("%s X-Content-Type-Options = %q, want nosniff", route, got)
	}
	if got := h.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("%s Cache-Control = %q, want no-cache", route, got)
	}
	if got := h.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("%s Access-Control-Allow-Origin must be empty, got %q", route, got)
	}
	if got := h.Get("Content-Security-Policy"); got != wantDocsCSP {
		t.Errorf("%s CSP = %q, want %q", route, got, wantDocsCSP)
	}
}

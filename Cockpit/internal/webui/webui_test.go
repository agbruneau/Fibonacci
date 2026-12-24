package webui_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/agbruneau/Fib/Cockpit/internal/webui"
)

func TestDevFallbackHandler(t *testing.T) {
	t.Parallel()

	h := webui.Handler("tok-123-abc")

	// GET / injects meta token with Cache-Control: no-store.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if !strings.Contains(rec.Body.String(), `<meta name="cockpit-token" content="tok-123-abc">`) {
		t.Errorf("GET / body missing injected token meta: %s", rec.Body.String())
	}

	// HEAD / returns 200 with empty body.
	recHead := httptest.NewRecorder()
	h.ServeHTTP(recHead, httptest.NewRequest(http.MethodHead, "/", http.NoBody))
	if recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Errorf("HEAD / status=%d bodyLen=%d", recHead.Code, recHead.Body.Len())
	}

	// GET /theme-init.js works in dev and prod; GET /favicon.ico returns 204 when absent.
	recJS := httptest.NewRecorder()
	h.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/theme-init.js", http.NoBody))
	if recJS.Code != http.StatusOK {
		t.Errorf("GET /theme-init.js status = %d, want 200", recJS.Code)
	}
	recFav := httptest.NewRecorder()
	h.ServeHTTP(recFav, httptest.NewRequest(http.MethodGet, "/favicon.ico", http.NoBody))
	if recFav.Code != http.StatusNoContent || recFav.Header().Get("Cache-Control") != "public, max-age=86400" {
		t.Errorf("GET /favicon.ico dev = (%d, %q), want (204, public, max-age=86400)", recFav.Code, recFav.Header().Get("Cache-Control"))
	}

	// Unknown route & /api/ route return 404; POST returns 405.
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/missing.js", http.NoBody))
	if rec404.Code != http.StatusNotFound {
		t.Errorf("GET /missing.js = %d, want 404", rec404.Code)
	}
	recAPI := httptest.NewRecorder()
	h.ServeHTTP(recAPI, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", http.NoBody))
	if recAPI.Code != http.StatusNotFound {
		t.Errorf("GET /api/v1/unknown = %d, want 404", recAPI.Code)
	}
	rec405 := httptest.NewRecorder()
	h.ServeHTTP(rec405, httptest.NewRequest(http.MethodPost, "/", http.NoBody))
	if rec405.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d, want 405", rec405.Code)
	}
}

func TestEmbeddedFSHandler(t *testing.T) {
	t.Parallel()

	memFS := fstest.MapFS{
		"index.html":        {Data: []byte("<html><head><title>App</title></head><body>ok</body></html>")},
		"theme-init.js":     {Data: []byte("console.log('theme');")},
		"assets/app-123.js": {Data: []byte("export {};")},
		"assets/app.css":    {Data: []byte("body{}")},
		"assets/sub/x.txt":  {Data: []byte("nested")},
	}
	h := webui.NewHandlerFromFS(memFS, `tok"quote`)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", http.NoBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /index.html = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `content="tok&#34;quote"`) {
		t.Errorf("token not HTML-escaped in %s", rec.Body.String())
	}

	// Immutable cache on /assets/*
	recAsset := httptest.NewRecorder()
	h.ServeHTTP(recAsset, httptest.NewRequest(http.MethodGet, "/assets/app-123.js", http.NoBody))
	if recAsset.Code != http.StatusOK || !strings.Contains(recAsset.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset response code=%d cc=%q", recAsset.Code, recAsset.Header().Get("Cache-Control"))
	}

	// HEAD on asset
	recAssetHead := httptest.NewRecorder()
	h.ServeHTTP(recAssetHead, httptest.NewRequest(http.MethodHead, "/theme-init.js", http.NoBody))
	if recAssetHead.Code != http.StatusOK || recAssetHead.Body.Len() != 0 {
		t.Errorf("HEAD /theme-init.js code=%d body=%d", recAssetHead.Code, recAssetHead.Body.Len())
	}

	// Directory returns 404; missing /favicon.ico returns 204.
	recDir := httptest.NewRecorder()
	h.ServeHTTP(recDir, httptest.NewRequest(http.MethodGet, "/assets", http.NoBody))
	if recDir.Code != http.StatusNotFound {
		t.Errorf("GET /assets dir = %d, want 404", recDir.Code)
	}
	recFav := httptest.NewRecorder()
	h.ServeHTTP(recFav, httptest.NewRequest(http.MethodGet, "/favicon.ico", http.NoBody))
	if recFav.Code != http.StatusNoContent || recFav.Header().Get("Cache-Control") != "public, max-age=86400" {
		t.Errorf("GET /favicon.ico embedded = (%d, %q), want (204, public, max-age=86400)", recFav.Code, recFav.Header().Get("Cache-Control"))
	}

	// Missing index.html in FS returns 500; doc without </head> still injects meta.
	noIdx := webui.NewHandlerFromFS(fstest.MapFS{}, "tok")
	rec500 := httptest.NewRecorder()
	noIdx.ServeHTTP(rec500, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	if rec500.Code != http.StatusInternalServerError {
		t.Errorf("missing index.html = %d, want 500", rec500.Code)
	}

	noHead := webui.NewHandlerFromFS(fstest.MapFS{"index.html": {Data: []byte("<div>hi</div>")}}, "tok")
	recNoHead := httptest.NewRecorder()
	noHead.ServeHTTP(recNoHead, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	if recNoHead.Code != http.StatusOK || !strings.Contains(recNoHead.Body.String(), "cockpit-token") {
		t.Errorf("no-head index response code=%d body=%s", recNoHead.Code, recNoHead.Body.String())
	}

	// Embedded() callable without panic.
	_ = webui.Embedded()
}

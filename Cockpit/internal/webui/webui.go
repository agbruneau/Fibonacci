// Package webui serves the embedded FibCockpit SPA (built with -tags embed_web)
// or a lightweight fallback status page in dev builds, injecting the per-process
// CSRF/auth token meta tag on GET /. It has zero internal imports.
package webui

import (
	"bytes"
	"html"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

const devIndexHTML = `<!doctype html>
<html lang="fr-CA">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="dark">
  <title>FibCockpit (dev build)</title>
  <script src="/theme-init.js"></script>
</head>
<body>
  <main>
    <h1>FibCockpit</h1>
    <p>Backend Go actif (mode dev sans -tags embed_web). Construisez le frontend avec <code>pnpm --dir web build</code> puis compilez avec <code>-tags embed_web</code>.</p>
  </main>
</body>
</html>
`

const devThemeInitJS = `(function(){try{var t=localStorage.getItem("fibcockpit-theme");if(t==="high-contrast"){document.documentElement.dataset.theme="high-contrast";}}catch(_){}})();
`

// Handler returns an http.Handler serving the embedded SPA or dev fallback page,
// injecting <meta name="cockpit-token" content="..."> strictly on GET / with
// Cache-Control: no-store.
func Handler(token string) http.Handler {
	sub, _ := assetsFS()
	return NewHandlerFromFS(sub, token)
}

// NewHandlerFromFS constructs a web UI handler backed by assets (nil for dev fallback).
func NewHandlerFromFS(assets fs.FS, token string) http.Handler {
	metaTag := `<meta name="cockpit-token" content="` + html.EscapeString(token) + `">`
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		cleanPath := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(cleanPath, "/api/") || cleanPath == "/api" {
			http.NotFound(w, r)
			return
		}
		if cleanPath == "/" || cleanPath == "/index.html" {
			serveIndex(w, r, assets, metaTag)
			return
		}
		rel := strings.TrimPrefix(cleanPath, "/")
		if assets == nil {
			serveDevAsset(w, r, rel)
			return
		}
		serveEmbeddedAsset(w, r, assets, rel)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, assets fs.FS, metaTag string) {
	var raw []byte
	if assets != nil {
		data, err := fs.ReadFile(assets, "index.html")
		if err != nil {
			http.Error(w, "embedded index.html missing", http.StatusInternalServerError)
			return
		}
		raw = data
	} else {
		raw = []byte(devIndexHTML)
	}
	injected := injectTokenMeta(raw, metaTag)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(injected)
}

func injectTokenMeta(doc []byte, metaTag string) []byte {
	closingHead := []byte("</head>")
	if idx := bytes.Index(bytes.ToLower(doc), closingHead); idx >= 0 {
		out := make([]byte, 0, len(doc)+len(metaTag)+2)
		out = append(out, doc[:idx]...)
		out = append(out, "  "...)
		out = append(out, metaTag...)
		out = append(out, '\n')
		out = append(out, doc[idx:]...)
		return out
	}
	out := make([]byte, 0, len(doc)+len(metaTag)+1)
	out = append(out, metaTag...)
	out = append(out, '\n')
	out = append(out, doc...)
	return out
}

func serveDevAsset(w http.ResponseWriter, r *http.Request, rel string) {
	if rel == "favicon.ico" {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if rel == "theme-init.js" {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, devThemeInitJS)
		}
		return
	}
	http.NotFound(w, r)
}

func serveEmbeddedAsset(w http.ResponseWriter, r *http.Request, assets fs.FS, rel string) {
	if !fs.ValidPath(rel) {
		http.NotFound(w, r)
		return
	}
	f, err := assets.Open(rel)
	if err != nil {
		if rel == "favicon.ico" {
			w.Header().Set("Cache-Control", "public, max-age=86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "asset read error", http.StatusInternalServerError)
		return
	}

	if ct := mime.TypeByExtension(path.Ext(rel)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if strings.HasPrefix(rel, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}

package docsapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleManifestJSON() string {
	return `{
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
      "highlights": ["0 CU par défaut", "127.0.0.1"]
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
      "findings": {
        "total": 3,
        "error": 0,
        "warning": 1,
        "info": 2
      },
      "topLead": "internal/api"
    }
  ],
  "sadDocuments": [
    {
      "id": "readme",
      "title": "Vue d'ensemble SAD",
      "path": "../README.md",
      "kind": "markdown"
    }
  ],
  "extraFieldPreserved": "ok"
}`
}

func TestStoreMissingDirectoryGracefulFallback(t *testing.T) {
	t.Parallel()

	// Empty repoRoot -> unavailable, no error.
	emptyStore, err := NewStore("")
	if err != nil {
		t.Fatalf("NewStore empty failed: %v", err)
	}
	if emptyStore.Available() {
		t.Fatalf("expected Available()==false for empty repoRoot")
	}
	if emptyStore.AtlasDir() != "" {
		t.Fatalf("expected empty AtlasDir, got %q", emptyStore.AtlasDir())
	}
	if _, _, err := emptyStore.OpenFile("index.html"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("OpenFile on empty store = %v, want ErrUnavailable", err)
	}
	if _, err := emptyStore.Manifest(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Manifest on empty store = %v, want ErrUnavailable", err)
	}
	if err := emptyStore.Close(); err != nil {
		t.Fatalf("Close on empty store failed: %v", err)
	}

	// Nil receiver safety.
	var nilStore *Store
	if nilStore.Available() || nilStore.AtlasDir() != "" {
		t.Fatalf("nil Store must be unavailable with empty dir")
	}
	if err := nilStore.Close(); err != nil {
		t.Fatalf("nil Store Close failed: %v", err)
	}
	if _, _, err := nilStore.OpenFile("index.html"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("OpenFile on nil Store = %v, want ErrUnavailable", err)
	}

	// Non-existent architecture/atlas under real temp repoRoot -> unavailable, no error.
	repoRoot := t.TempDir()
	st, err := NewStore(repoRoot)
	if err != nil {
		t.Fatalf("NewStore missing atlas dir failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if st.Available() {
		t.Fatalf("expected Available()==false when architecture/atlas is missing")
	}
	if !strings.HasSuffix(filepath.ToSlash(st.AtlasDir()), "/architecture/atlas") {
		t.Fatalf("unexpected AtlasDir %q", st.AtlasDir())
	}
	if _, _, err := st.OpenFile("index.html"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("OpenFile on missing dir = %v, want ErrUnavailable", err)
	}
	// Empty dir argument to NewStoreFromDir.
	emptyDirStore, err := NewStoreFromDir("   ")
	if err != nil || emptyDirStore.Available() {
		t.Fatalf("NewStoreFromDir(blank) = (%v, %v), want unavailable/nil", emptyDirStore, err)
	}
}

func TestStoreRejectsNonDirAtlasTarget(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	archDir := filepath.Join(repoRoot, "architecture")
	if err := os.MkdirAll(archDir, 0o700); err != nil {
		t.Fatalf("mkdir architecture: %v", err)
	}
	fileAsAtlas := filepath.Join(archDir, "atlas")
	if err := os.WriteFile(fileAsAtlas, []byte("not-a-dir"), 0o600); err != nil {
		t.Fatalf("write atlas file: %v", err)
	}
	if _, err := NewStore(repoRoot); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("NewStore(file as atlas) = %v, want ErrInvalidPath", err)
	}
}

func TestValidateRelPathAndExtensionAllowlist(t *testing.T) {
	t.Parallel()

	good := map[string]string{
		"index.html":                              "text/html; charset=utf-8",
		"styles.css":                              "text/css; charset=utf-8",
		"app.js":                                  "text/javascript; charset=utf-8",
		"manifest.json":                           "application/json; charset=utf-8",
		"artifacts/fibonacci-architecture.html":   "text/html; charset=utf-8",
		"assets/logo.svg":                         "image/svg+xml",
		"assets/banner.png":                       "image/png",
		"favicon.ico":                             "image/x-icon",
		"_assets/Chart_1.JS":                      "text/javascript; charset=utf-8",
	}
	for p, wantCT := range good {
		ct, err := ValidateRelPath(p)
		if err != nil || ct != wantCT {
			t.Errorf("ValidateRelPath(%q) = (%q, %v), want (%q, nil)", p, ct, err, wantCT)
		}
	}

	badPaths := []string{
		"",
		"/",
		"/index.html",
		"index.html/",
		".",
		"..",
		"../README.md",
		"artifacts/../../README.md",
		"a..b.html",
		`artifacts\index.html`,
		"index.html\x00.png",
		"C:index.html",
		"artifacts//index.html",
		"artifacts/./index.html",
		".hidden.html",
		"artifacts/.env.json",
		"space name.html",
		strings.Repeat("a", 513) + ".html",
		strings.Repeat("a/", 17) + "index.html",
	}
	for _, p := range badPaths {
		if _, err := ValidateRelPath(p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("ValidateRelPath(%q) = %v, want ErrInvalidPath", p, err)
		}
	}

	disallowedExt := []string{
		"README.md",
		"SAD-architecture-detaillee.pdf",
		"artifacts",
		"script.ps1",
		"binary.exe",
		"source.go",
		"notes.txt",
	}
	for _, p := range disallowedExt {
		if _, err := ValidateRelPath(p); !errors.Is(err, ErrDisallowedExtension) {
			t.Errorf("ValidateRelPath(%q) = %v, want ErrDisallowedExtension", p, err)
		}
	}
}

func TestStoreOpenFileManifestAndClose(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	atlasDir := filepath.Join(repoRoot, "architecture", "atlas")
	artifactsDir := filepath.Join(atlasDir, "artifacts")
	if err := os.MkdirAll(artifactsDir, 0o700); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	// Directory masquerading with .html suffix to verify non-regular rejection.
	if err := os.MkdirAll(filepath.Join(atlasDir, "dir.html"), 0o700); err != nil {
		t.Fatalf("mkdir dir.html: %v", err)
	}

	files := map[string]string{
		"index.html":                            "<!doctype html><title>Atlas</title>",
		"styles.css":                            "body { color: #fff; }",
		"app.js":                                "console.log('atlas');",
		"manifest.json":                         sampleManifestJSON(),
		"artifacts/fibonacci-architecture.html": "<html><body>Arch</body></html>",
		"README.md":                             "# Not served",
	}
	for rel, body := range files {
		full := filepath.Join(atlasDir, filepath.FromSlash(rel))
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	st, err := NewStore(repoRoot)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if !st.Available() {
		t.Fatalf("expected Available()==true")
	}

	// Open root and nested allowed files.
	f, ct, err := st.OpenFile("artifacts/fibonacci-architecture.html")
	if err != nil {
		t.Fatalf("OpenFile nested html: %v", err)
	}
	got, _ := io.ReadAll(f)
	_ = f.Close()
	if ct != "text/html; charset=utf-8" || string(got) != "<html><body>Arch</body></html>" {
		t.Fatalf("OpenFile nested got ct=%q body=%q", ct, string(got))
	}

	// Disallowed extension inside root rejected.
	if _, _, err := st.OpenFile("README.md"); !errors.Is(err, ErrDisallowedExtension) {
		t.Fatalf("OpenFile(README.md) = %v, want ErrDisallowedExtension", err)
	}

	// Directory named dir.html rejected as non-regular file.
	if _, _, err := st.OpenFile("dir.html"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("OpenFile(dir.html) = %v, want ErrInvalidPath", err)
	}

	// Regular file used as intermediate path segment rejected.
	if _, _, err := st.OpenFile("index.html/child.html"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("OpenFile(index.html/child.html) = %v, want ErrInvalidPath", err)
	}

	// Missing file and missing intermediate dir -> os.ErrNotExist.
	if _, _, err := st.OpenFile("missing.html"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("OpenFile(missing.html) = %v, want os.ErrNotExist", err)
	}
	if _, _, err := st.OpenFile("nope/missing.html"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("OpenFile(nope/missing.html) = %v, want os.ErrNotExist", err)
	}

	// Manifest reads, validates, and preserves extra raw fields.
	m, err := st.Manifest()
	if err != nil {
		t.Fatalf("Manifest: %v", err)
	}
	if m.SchemaVersion != 1 || m.PortalEntry != "index.html" || len(m.Diagrams) != 1 || len(m.Diagnostics) != 1 || len(m.SadDocuments) != 1 {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(m.Raw, &rawMap); err != nil {
		t.Fatalf("unmarshal m.Raw: %v", err)
	}
	if rawMap["extraFieldPreserved"] != "ok" {
		t.Fatalf("expected extraFieldPreserved in m.Raw, got %v", rawMap["extraFieldPreserved"])
	}

	// Close makes store unavailable and is idempotent.
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if st.Available() {
		t.Fatalf("expected Available()==false after Close")
	}
	if _, _, err := st.OpenFile("index.html"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("OpenFile after Close = %v, want ErrUnavailable", err)
	}
}

func TestManifestValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body []byte
	}{
		{"invalid_json", []byte(`{bad`)},
		{"schema_zero", []byte(`{"schemaVersion":0,"title":"T","portalEntry":"index.html"}`)},
		{"empty_title", []byte(`{"schemaVersion":1,"title":"","portalEntry":"index.html"}`)},
		{"empty_portal", []byte(`{"schemaVersion":1,"title":"T","portalEntry":""}`)},
		{"non_html_portal", []byte(`{"schemaVersion":1,"title":"T","portalEntry":"app.js"}`)},
		{"traversal_portal", []byte(`{"schemaVersion":1,"title":"T","portalEntry":"../index.html"}`)},
		{"diagram_missing_id", []byte(`{"schemaVersion":1,"title":"T","portalEntry":"index.html","diagrams":[{"id":"","file":"artifacts/a.html"}]}`)},
		{"diagram_bad_file", []byte(`{"schemaVersion":1,"title":"T","portalEntry":"index.html","diagrams":[{"id":"a","file":"../a.html"}]}`)},
		{"diag_missing_id", []byte(`{"schemaVersion":1,"title":"T","portalEntry":"index.html","diagnostics":[{"id":"","file":"artifacts/a.html"}]}`)},
		{"diag_bad_file", []byte(`{"schemaVersion":1,"title":"T","portalEntry":"index.html","diagnostics":[{"id":"d","file":"artifacts/a.md"}]}`)},
		{"oversized", bytes.Repeat([]byte(" "), MaxManifestBytes+10)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repoRoot := t.TempDir()
			atlasDir := filepath.Join(repoRoot, "architecture", "atlas")
			if err := os.MkdirAll(atlasDir, 0o700); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(filepath.Join(atlasDir, "manifest.json"), tc.body, 0o600); err != nil {
				t.Fatalf("write manifest: %v", err)
			}
			st, err := NewStore(repoRoot)
			if err != nil {
				t.Fatalf("NewStore: %v", err)
			}
			defer func() { _ = st.Close() }()
			if _, err := st.Manifest(); !errors.Is(err, ErrInvalidManifest) {
				t.Fatalf("Manifest(%s) = %v, want ErrInvalidManifest", tc.name, err)
			}
		})
	}

	// Missing manifest.json returns os.ErrNotExist.
	repoRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoRoot, "architecture", "atlas"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	st, err := NewStore(repoRoot)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = st.Close() }()
	if _, err := st.Manifest(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Manifest(missing) = %v, want os.ErrNotExist", err)
	}
}

func TestStoreRejectsSymlinks(t *testing.T) {
	t.Parallel()

	tmpBase := t.TempDir()
	outsideFile := filepath.Join(tmpBase, "secret.html")
	if err := os.WriteFile(outsideFile, []byte("<html>secret</html>"), 0o600); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	outsideDir := filepath.Join(tmpBase, "outside_dir")
	if err := os.MkdirAll(outsideDir, 0o700); err != nil {
		t.Fatalf("mkdir outside_dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "escaped.html"), []byte("<html>escaped</html>"), 0o600); err != nil {
		t.Fatalf("write escaped: %v", err)
	}

	repoRoot := filepath.Join(tmpBase, "repo")
	atlasDir := filepath.Join(repoRoot, "architecture", "atlas")
	artifactsDir := filepath.Join(atlasDir, "artifacts")
	if err := os.MkdirAll(artifactsDir, 0o700); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	realFile := filepath.Join(artifactsDir, "real.html")
	if err := os.WriteFile(realFile, []byte("<html>ok</html>"), 0o600); err != nil {
		t.Fatalf("write real: %v", err)
	}

	// File symlink escaping root.
	escapeLink := filepath.Join(atlasDir, "escape.html")
	if err := os.Symlink(outsideFile, escapeLink); err != nil {
		t.Skipf("os.Symlink unavailable in this environment: %v", err)
	}
	// File symlink staying inside root (still rejected by Lstat).
	internalLink := filepath.Join(atlasDir, "internal.html")
	if err := os.Symlink(realFile, internalLink); err != nil {
		t.Fatalf("create internal symlink: %v", err)
	}
	// Directory symlink inside root.
	dirLink := filepath.Join(atlasDir, "symdir")
	if err := os.Symlink(outsideDir, dirLink); err != nil {
		t.Fatalf("create dir symlink: %v", err)
	}

	st, err := NewStore(repoRoot)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = st.Close() }()

	if _, _, err := st.OpenFile("escape.html"); !errors.Is(err, ErrSymlinkRejected) {
		t.Errorf("OpenFile(escape symlink) = %v, want ErrSymlinkRejected", err)
	}
	if _, _, err := st.OpenFile("internal.html"); !errors.Is(err, ErrSymlinkRejected) {
		t.Errorf("OpenFile(internal symlink) = %v, want ErrSymlinkRejected", err)
	}
	if _, _, err := st.OpenFile("symdir/escaped.html"); !errors.Is(err, ErrSymlinkRejected) {
		t.Errorf("OpenFile(dir symlink) = %v, want ErrSymlinkRejected", err)
	}

	// Root itself being a symlink must be rejected by NewStore.
	symRepo := filepath.Join(tmpBase, "symrepo")
	if err := os.MkdirAll(filepath.Join(symRepo, "architecture"), 0o700); err != nil {
		t.Fatalf("mkdir symrepo: %v", err)
	}
	if err := os.Symlink(atlasDir, filepath.Join(symRepo, "architecture", "atlas")); err != nil {
		t.Fatalf("create root symlink: %v", err)
	}
	if _, err := NewStore(symRepo); !errors.Is(err, ErrSymlinkRejected) {
		t.Errorf("NewStore(symlink atlas root) = %v, want ErrSymlinkRejected", err)
	}
}

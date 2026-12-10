package docsapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const (
	// DefaultPortalEntry is the canonical entry document of architecture/atlas/.
	DefaultPortalEntry = "index.html"
	// ManifestFilename is the canonical JSON manifest file inside architecture/atlas/.
	ManifestFilename = "manifest.json"
	// MaxManifestBytes caps manifest.json reading to prevent excessive memory use.
	MaxManifestBytes = 4 << 20 // 4 MiB

	maxRelPathLen  = 512
	maxPathDepth   = 16
)

var (
	// ErrInvalidPath indicates a malformed or traversal documentation path.
	ErrInvalidPath = errors.New("docsapi: invalid documentation path")
	// ErrDisallowedExtension indicates a file extension outside the static docs allowlist.
	ErrDisallowedExtension = errors.New("docsapi: disallowed file extension")
	// ErrSymlinkRejected indicates a symlink encountered in the root or path (SEC-FS-01).
	ErrSymlinkRejected = errors.New("docsapi: symlink rejected")
	// ErrInvalidManifest indicates an unreadable or schema-invalid manifest.json.
	ErrInvalidManifest = errors.New("docsapi: invalid manifest.json")
	// ErrUnavailable indicates the architecture/atlas directory is not available.
	ErrUnavailable = errors.New("docsapi: documentation store unavailable")
)

var (
	segmentRegexp = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

	allowedExtensions = map[string]string{
		".html": "text/html; charset=utf-8",
		".css":  "text/css; charset=utf-8",
		".js":   "text/javascript; charset=utf-8",
		".json": "application/json; charset=utf-8",
		".svg":  "image/svg+xml",
		".png":  "image/png",
		".ico":  "image/x-icon",
	}
)

// ManifestSummary mirrors the top-level summary object of architecture/atlas/manifest.json.
type ManifestSummary struct {
	DiagramsCount     int `json:"diagramsCount"`
	DiagnosticsCount  int `json:"diagnosticsCount"`
	VerifiedCitations int `json:"verifiedCitations"`
	AnalyzedFiles     int `json:"analyzedFiles"`
	Errors            int `json:"errors"`
	Cycles            int `json:"cycles"`
}

// DiagramItem describes an Archify showcase diagram entry in manifest.json.
type DiagramItem struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	File        string   `json:"file"`
	Citations   int      `json:"citations"`
	Highlights  []string `json:"highlights,omitempty"`
}

// DiagnosticFindings summarizes static analysis finding counts by severity.
type DiagnosticFindings struct {
	Total   int `json:"total"`
	Error   int `json:"error"`
	Warning int `json:"warning"`
	Info    int `json:"info"`
}

// DiagnosticItem describes a Code Analysis HTML report entry in manifest.json.
type DiagnosticItem struct {
	ID            string             `json:"id"`
	Scope         string             `json:"scope"`
	Language      string             `json:"language"`
	Title         string             `json:"title"`
	Description   string             `json:"description"`
	File          string             `json:"file"`
	AnalyzedFiles int                `json:"analyzedFiles"`
	Modules       int                `json:"modules"`
	Edges         int                `json:"edges"`
	Findings      DiagnosticFindings `json:"findings"`
	TopLead       string             `json:"topLead,omitempty"`
}

// SadDocument references a companion architecture document outside atlas/.
type SadDocument struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
	Kind  string `json:"kind"`
}

// Manifest represents the validated architecture/atlas/manifest.json payload.
// Raw retains the full validated compact JSON object so additional fields remain intact.
type Manifest struct {
	SchemaVersion int              `json:"schemaVersion"`
	Title         string           `json:"title"`
	Revision      string           `json:"revision"`
	GeneratedAt   string           `json:"generatedAt"`
	PortalEntry   string           `json:"portalEntry"`
	Summary       ManifestSummary  `json:"summary"`
	Diagrams      []DiagramItem    `json:"diagrams"`
	Diagnostics   []DiagnosticItem `json:"diagnostics"`
	SadDocuments  []SadDocument    `json:"sadDocuments,omitempty"`

	Raw json.RawMessage `json:"-"`
}

// Store provides read-only, os.Root-confined access to <repoRoot>/architecture/atlas/
// with strict path validation, file extension allowlisting, and Lstat symlink rejection (SEC-FS-01).
type Store struct {
	mu       sync.RWMutex
	atlasDir string
	root     *os.Root
}

// NewStore opens a read-only Store confined to filepath.Join(repoRoot, "architecture", "atlas").
// If repoRoot is empty or the atlas directory does not exist, NewStore returns a non-nil Store
// with Available() == false and a nil error so server startup never fails when docs are absent.
func NewStore(repoRoot string) (*Store, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return &Store{}, nil
	}
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("docsapi: resolve repoRoot %q: %w", repoRoot, err)
	}
	return NewStoreFromDir(filepath.Join(absRepo, "architecture", "atlas"))
}

// NewStoreFromDir opens a read-only Store confined directly to atlasDir.
// A missing directory is handled gracefully (Available() == false, nil error).
func NewStoreFromDir(atlasDir string) (*Store, error) {
	if strings.TrimSpace(atlasDir) == "" {
		return &Store{}, nil
	}
	absDir, err := filepath.Abs(atlasDir)
	if err != nil {
		return nil, fmt.Errorf("docsapi: resolve atlasDir %q: %w", atlasDir, err)
	}

	linfo, err := os.Lstat(absDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Store{atlasDir: absDir}, nil
		}
		return nil, fmt.Errorf("docsapi: lstat %q: %w", absDir, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s", ErrSymlinkRejected, absDir)
	}
	if !linfo.IsDir() {
		return nil, fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, absDir)
	}

	root, err := os.OpenRoot(absDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Store{atlasDir: absDir}, nil
		}
		return nil, fmt.Errorf("docsapi: open os.Root %q: %w", absDir, err)
	}
	return &Store{
		atlasDir: absDir,
		root:     root,
	}, nil
}

// Close releases the underlying os.Root handle. Safe to call multiple times or on a nil Store.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil
	}
	err := s.root.Close()
	s.root = nil
	return err
}

// AtlasDir returns the resolved path of the confined architecture/atlas directory.
func (s *Store) AtlasDir() string {
	if s == nil {
		return ""
	}
	return s.atlasDir
}

// Available reports whether the confined architecture/atlas directory is open and readable.
func (s *Store) Available() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.root != nil
}

// ValidateRelPath validates a relative POSIX documentation path and returns its deterministic
// Content-Type if the path and its file extension are permitted.
func ValidateRelPath(relPath string) (string, error) {
	if relPath == "" || len(relPath) > maxRelPathLen {
		return "", fmt.Errorf("%w: empty or oversized path", ErrInvalidPath)
	}
	if strings.ContainsAny(relPath, "\\:\x00") {
		return "", fmt.Errorf("%w: forbidden character in %q", ErrInvalidPath, relPath)
	}
	if strings.HasPrefix(relPath, "/") || strings.HasSuffix(relPath, "/") {
		return "", fmt.Errorf("%w: leading or trailing slash in %q", ErrInvalidPath, relPath)
	}
	if strings.Contains(relPath, "..") {
		return "", fmt.Errorf("%w: parent traversal in %q", ErrInvalidPath, relPath)
	}

	segments := strings.Split(relPath, "/")
	if len(segments) > maxPathDepth {
		return "", fmt.Errorf("%w: path depth exceeds limit in %q", ErrInvalidPath, relPath)
	}
	for _, seg := range segments {
		if !segmentRegexp.MatchString(seg) {
			return "", fmt.Errorf("%w: invalid segment %q in %q", ErrInvalidPath, seg, relPath)
		}
	}

	if path.Clean(relPath) != relPath {
		return "", fmt.Errorf("%w: non-canonical path %q", ErrInvalidPath, relPath)
	}

	ext := strings.ToLower(path.Ext(relPath))
	ct, ok := allowedExtensions[ext]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrDisallowedExtension, ext)
	}
	return ct, nil
}

// OpenFile validates relPath, enforces Lstat anti-symlink checks across every path segment
// inside the confined os.Root, opens the regular file read-only, verifies TOCTOU identity
// with os.SameFile, and returns the open handle alongside its deterministic Content-Type.
func (s *Store) OpenFile(relPath string) (*os.File, string, error) {
	ct, err := ValidateRelPath(relPath)
	if err != nil {
		return nil, "", err
	}
	if s == nil {
		return nil, "", ErrUnavailable
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.root == nil {
		return nil, "", ErrUnavailable
	}

	// Reject symlinks on every intermediate directory segment before opening the leaf.
	segments := strings.Split(relPath, "/")
	for i := 0; i < len(segments)-1; i++ {
		prefix := strings.Join(segments[:i+1], "/")
		dinfo, lerr := s.root.Lstat(prefix)
		if lerr != nil {
			return nil, "", lerr
		}
		if dinfo.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("%w: %s", ErrSymlinkRejected, prefix)
		}
		if !dinfo.IsDir() {
			return nil, "", fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, prefix)
		}
	}

	linfo, err := s.root.Lstat(relPath)
	if err != nil {
		return nil, "", err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, "", fmt.Errorf("%w: %s", ErrSymlinkRejected, relPath)
	}
	if !linfo.Mode().IsRegular() {
		return nil, "", fmt.Errorf("%w: %s is not a regular file", ErrInvalidPath, relPath)
	}

	f, err := s.root.Open(relPath)
	if err != nil {
		return nil, "", err
	}
	finfo, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, "", err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		_ = f.Close()
		return nil, "", fmt.Errorf("%w: %s changed during open", ErrSymlinkRejected, relPath)
	}
	return f, ct, nil
}

// Manifest reads and validates architecture/atlas/manifest.json inside the confined root.
// It preserves the full validated compact JSON object in Manifest.Raw.
func (s *Store) Manifest() (*Manifest, error) {
	f, _, err := s.OpenFile(ManifestFilename)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, MaxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("docsapi: read %s: %w", ManifestFilename, err)
	}
	if len(raw) > MaxManifestBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalidManifest, ManifestFilename, MaxManifestBytes)
	}

	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	if err := validateManifest(&m); err != nil {
		return nil, err
	}

	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	m.Raw = compact.Bytes()
	return &m, nil
}

func validateManifest(m *Manifest) error {
	if m.SchemaVersion < 1 {
		return fmt.Errorf("%w: schemaVersion must be >= 1", ErrInvalidManifest)
	}
	if strings.TrimSpace(m.Title) == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidManifest)
	}
	if strings.TrimSpace(m.PortalEntry) == "" {
		return fmt.Errorf("%w: portalEntry is required", ErrInvalidManifest)
	}
	ct, err := ValidateRelPath(m.PortalEntry)
	if err != nil || ct != "text/html; charset=utf-8" {
		return fmt.Errorf("%w: invalid portalEntry %q", ErrInvalidManifest, m.PortalEntry)
	}
	for i, d := range m.Diagrams {
		if strings.TrimSpace(d.ID) == "" {
			return fmt.Errorf("%w: diagrams[%d].id is required", ErrInvalidManifest, i)
		}
		if _, err := ValidateRelPath(d.File); err != nil {
			return fmt.Errorf("%w: diagrams[%d].file %q: %v", ErrInvalidManifest, i, d.File, err)
		}
	}
	for i, d := range m.Diagnostics {
		if strings.TrimSpace(d.ID) == "" {
			return fmt.Errorf("%w: diagnostics[%d].id is required", ErrInvalidManifest, i)
		}
		if _, err := ValidateRelPath(d.File); err != nil {
			return fmt.Errorf("%w: diagnostics[%d].file %q: %v", ErrInvalidManifest, i, d.File, err)
		}
	}
	return nil
}

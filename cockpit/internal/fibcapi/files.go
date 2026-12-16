package fibcapi

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

// Whitelisted file scopes managed by FileStore (PRD SEC-FS-01, FR-CONF-04).
const (
	ScopeExports            = "exports"
	ScopeProfiles           = "profiles"
	ScopeReports            = "reports"
	ScopeTmp                = "tmp"
	ScopeFibGPUContracts    = "fibgpu-contracts"
	ScopeFibPolyContracts   = "fibpoly-contracts"
	ScopeFibCPUGPUContracts = "fibcpugpu-contracts"
)

var (
	fileIDRegexp = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	extRegexp    = regexp.MustCompile(`^(\.[A-Za-z0-9._-]{1,32})?$`)
)

// InspectableFile describes a whitelisted .fibc / .fibc.zst file returned by
// GET /api/v1/fibc/files (PRD FR-CONF-04).
type InspectableFile struct {
	Scope      string `json:"scope"`
	FileID     string `json:"file_id"`
	SizeBytes  string `json:"size_bytes"` // uint64 decimal ASCII
	Compressed bool   `json:"compressed"`
	ReadOnly   bool   `json:"read_only"`
	ModTime    string `json:"mod_time,omitempty"` // RFC3339 UTC
}

// FileStore confines all file access under distinct Go 1.26 os.Root handles
// for writable cockpit data subdirectories and read-only contract directories,
// enforcing strict fileId validation and Lstat symlink rejection (SEC-FS-01).
type FileStore struct {
	dataDir string

	exportsDir  string
	profilesDir string
	reportsDir  string
	logsDir     string
	tmpDir      string

	fibgpuContractsDir    string
	fibpolyContractsDir   string
	fibcpugpuContractsDir string

	exports  *os.Root
	profiles *os.Root
	reports  *os.Root
	logs     *os.Root
	tmp      *os.Root

	fibgpuContracts    *os.Root
	fibpolyContracts   *os.Root
	fibcpugpuContracts *os.Root
}

// NewFileStore creates writable subdirectories under dataDir (exports, profiles,
// reports, logs, tmp), opens distinct os.Root handles for each, and opens
// read-only os.Root handles for FibGPU/contracts, FibPolyglotte/contracts,
// and FibCPUGPU/contracts under repoRoot when present.
func NewFileStore(dataDir, repoRoot string) (*FileStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("%w: empty data directory", ErrInvalidScope)
	}
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("fibcapi: resolve dataDir %q: %w", dataDir, err)
	}

	s := &FileStore{
		dataDir:     absData,
		exportsDir:  filepath.Join(absData, "exports"),
		profilesDir: filepath.Join(absData, "profiles"),
		reportsDir:  filepath.Join(absData, "reports"),
		logsDir:     filepath.Join(absData, "logs"),
		tmpDir:      filepath.Join(absData, "tmp"),
	}

	ok := false
	defer func() {
		if !ok {
			_ = s.Close()
		}
	}()

	writable := []struct {
		dir  string
		dest **os.Root
	}{
		{s.exportsDir, &s.exports},
		{s.profilesDir, &s.profiles},
		{s.reportsDir, &s.reports},
		{s.logsDir, &s.logs},
		{s.tmpDir, &s.tmp},
	}
	for _, w := range writable {
		if err := os.MkdirAll(w.dir, 0o700); err != nil {
			return nil, fmt.Errorf("fibcapi: create directory %q: %w", w.dir, err)
		}
		root, err := os.OpenRoot(w.dir)
		if err != nil {
			return nil, fmt.Errorf("fibcapi: open os.Root %q: %w", w.dir, err)
		}
		*w.dest = root
	}

	if strings.TrimSpace(repoRoot) != "" {
		absRepo, err := filepath.Abs(repoRoot)
		if err != nil {
			return nil, fmt.Errorf("fibcapi: resolve repoRoot %q: %w", repoRoot, err)
		}
		s.fibgpuContractsDir = filepath.Join(absRepo, "FibGPU", "contracts")
		s.fibpolyContractsDir = filepath.Join(absRepo, "FibPolyglotte", "contracts")
		s.fibcpugpuContractsDir = filepath.Join(absRepo, "FibCPUGPU", "contracts")

		readOnly := []struct {
			dir  string
			dest **os.Root
		}{
			{s.fibgpuContractsDir, &s.fibgpuContracts},
			{s.fibpolyContractsDir, &s.fibpolyContracts},
			{s.fibcpugpuContractsDir, &s.fibcpugpuContracts},
		}
		for _, ro := range readOnly {
			root, err := os.OpenRoot(ro.dir)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return nil, fmt.Errorf("fibcapi: open read-only os.Root %q: %w", ro.dir, err)
			}
			*ro.dest = root
		}
	}

	ok = true
	return s, nil
}

// Close releases all open os.Root handles.
func (s *FileStore) Close() error {
	if s == nil {
		return nil
	}
	roots := []*os.Root{
		s.exports,
		s.profiles,
		s.reports,
		s.logs,
		s.tmp,
		s.fibgpuContracts,
		s.fibpolyContracts,
		s.fibcpugpuContracts,
	}
	var errs []error
	for _, r := range roots {
		if r != nil {
			errs = append(errs, r.Close())
		}
	}
	return errors.Join(errs...)
}

// ExportsDir returns the absolute path of the confined exports directory.
func (s *FileStore) ExportsDir() string { return s.exportsDir }

// ProfilesDir returns the absolute path of the confined profiles directory.
func (s *FileStore) ProfilesDir() string { return s.profilesDir }

// ReportsDir returns the absolute path of the confined reports directory.
func (s *FileStore) ReportsDir() string { return s.reportsDir }

// LogsDir returns the absolute path of the confined logs directory.
func (s *FileStore) LogsDir() string { return s.logsDir }

// TmpDir returns the absolute path of the confined temporary staging directory.
func (s *FileStore) TmpDir() string { return s.tmpDir }

// ValidateFileID enforces the strict SEC-FS-01 file identifier grammar
// ^[A-Za-z0-9._-]{1,128}$ while rejecting "." and "..".
func ValidateFileID(fileID string) error {
	if fileID == "." || fileID == ".." || !fileIDRegexp.MatchString(fileID) {
		return fmt.Errorf("%w: %q", ErrInvalidFileID, fileID)
	}
	return nil
}

func isFIBCFilename(name string) bool {
	return strings.HasSuffix(name, ".fibc") || strings.HasSuffix(name, ".fibc.zst")
}

func openRegularInRoot(root *os.Root, fileID string) (*os.File, error) {
	if err := ValidateFileID(fileID); err != nil {
		return nil, err
	}
	if root == nil {
		return nil, os.ErrNotExist
	}

	linfo, err := root.Lstat(fileID)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s", ErrSymlinkRejected, fileID)
	}
	if !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrInvalidFileID, fileID)
	}

	f, err := root.Open(fileID)
	if err != nil {
		return nil, err
	}
	finfo, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %s changed during open", ErrSymlinkRejected, fileID)
	}
	return f, nil
}

// OpenExport opens a regular non-symlink file inside .cockpit-data/exports/.
func (s *FileStore) OpenExport(fileID string) (*os.File, error) {
	return openRegularInRoot(s.exports, fileID)
}

// OpenProfile opens a regular non-symlink file inside .cockpit-data/profiles/.
func (s *FileStore) OpenProfile(fileID string) (*os.File, error) {
	return openRegularInRoot(s.profiles, fileID)
}

// OpenReport opens a regular non-symlink file inside .cockpit-data/reports/.
func (s *FileStore) OpenReport(fileID string) (*os.File, error) {
	return openRegularInRoot(s.reports, fileID)
}

// WriteReport atomically writes data to fileID inside .cockpit-data/reports/,
// validating fileID and rejecting any existing symlink target.
func (s *FileStore) WriteReport(fileID string, data []byte) error {
	if err := ValidateFileID(fileID); err != nil {
		return err
	}
	if s.reports == nil {
		return os.ErrNotExist
	}

	if linfo, err := s.reports.Lstat(fileID); err == nil {
		if linfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlinkRejected, fileID)
		}
		if !linfo.Mode().IsRegular() {
			return fmt.Errorf("%w: %s is not a regular file", ErrInvalidFileID, fileID)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	tmpName, err := randomHexName(".report-", ".tmp")
	if err != nil {
		return err
	}
	f, err := s.reports.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("fibcapi: create temp report %q: %w", tmpName, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = f.Close()
			_ = s.reports.Remove(tmpName)
		}
	}()

	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("fibcapi: write report %q: %w", fileID, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("fibcapi: sync report %q: %w", fileID, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("fibcapi: close report %q: %w", fileID, err)
	}
	if err := s.reports.Rename(tmpName, fileID); err != nil {
		return fmt.Errorf("fibcapi: commit report %q: %w", fileID, err)
	}
	committed = true
	return nil
}

func (s *FileStore) inspectableScope(scope string) (root *os.Root, dir string, contractsOnly bool, err error) {
	switch scope {
	case ScopeExports:
		return s.exports, s.exportsDir, false, nil
	case ScopeFibGPUContracts:
		return s.fibgpuContracts, s.fibgpuContractsDir, true, nil
	case ScopeFibPolyContracts:
		return s.fibpolyContracts, s.fibpolyContractsDir, true, nil
	case ScopeFibCPUGPUContracts:
		return s.fibcpugpuContracts, s.fibcpugpuContractsDir, true, nil
	default:
		return nil, "", false, fmt.Errorf("%w: %q", ErrInvalidScope, scope)
	}
}

// OpenInspectable opens a whitelisted regular non-symlink file from exports,
// fibgpu-contracts, fibpoly-contracts, or fibcpugpu-contracts. Contract scopes
// restrict access to .fibc and .fibc.zst files only.
func (s *FileStore) OpenInspectable(scope, fileID string) (*os.File, error) {
	root, _, contractsOnly, err := s.inspectableScope(scope)
	if err != nil {
		return nil, err
	}
	if err := ValidateFileID(fileID); err != nil {
		return nil, err
	}
	if contractsOnly && !isFIBCFilename(fileID) {
		return nil, fmt.Errorf("%w: contract file %q must end with .fibc or .fibc.zst", ErrInvalidFileID, fileID)
	}
	return openRegularInRoot(root, fileID)
}

// ResolveInspectablePath validates scope, fileID, and Lstat anti-symlink rules
// via os.Root and returns the confined absolute path (for external tools such
// as fibgpu verify).
func (s *FileStore) ResolveInspectablePath(scope, fileID string) (string, error) {
	root, dir, contractsOnly, err := s.inspectableScope(scope)
	if err != nil {
		return "", err
	}
	if err := ValidateFileID(fileID); err != nil {
		return "", err
	}
	if contractsOnly && !isFIBCFilename(fileID) {
		return "", fmt.Errorf("%w: contract file %q must end with .fibc or .fibc.zst", ErrInvalidFileID, fileID)
	}
	if root == nil {
		return "", os.ErrNotExist
	}
	linfo, err := root.Lstat(fileID)
	if err != nil {
		return "", err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: %s", ErrSymlinkRejected, fileID)
	}
	if !linfo.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s is not a regular file", ErrInvalidFileID, fileID)
	}
	return filepath.Join(dir, fileID), nil
}

// ListInspectable returns all whitelisted regular non-symlink .fibc / .fibc.zst
// files across exports/, FibGPU/contracts/, FibPolyglotte/contracts/, and FibCPUGPU/contracts/.
func (s *FileStore) ListInspectable() ([]InspectableFile, error) {
	sources := []struct {
		scope    string
		root     *os.Root
		readOnly bool
	}{
		{ScopeExports, s.exports, false},
		{ScopeFibGPUContracts, s.fibgpuContracts, true},
		{ScopeFibPolyContracts, s.fibpolyContracts, true},
		{ScopeFibCPUGPUContracts, s.fibcpugpuContracts, true},
	}

	out := make([]InspectableFile, 0, 16)
	for _, src := range sources {
		if src.root == nil {
			continue
		}
		dirFile, err := src.root.Open(".")
		if err != nil {
			return nil, fmt.Errorf("fibcapi: open scope %q: %w", src.scope, err)
		}
		entries, readErr := dirFile.ReadDir(-1)
		_ = dirFile.Close()
		if readErr != nil {
			return nil, fmt.Errorf("fibcapi: list scope %q: %w", src.scope, readErr)
		}

		for _, entry := range entries {
			name := entry.Name()
			if !isFIBCFilename(name) || ValidateFileID(name) != nil {
				continue
			}
			linfo, err := src.root.Lstat(name)
			if err != nil {
				continue
			}
			if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
				continue
			}
			out = append(out, InspectableFile{
				Scope:      src.scope,
				FileID:     name,
				SizeBytes:  config.FormatUint64Decimal(uint64(linfo.Size())),
				Compressed: strings.HasSuffix(name, ".zst"),
				ReadOnly:   src.readOnly,
				ModTime:    linfo.ModTime().UTC().Format(time.RFC3339),
			})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope < out[j].Scope
		}
		return out[i].FileID < out[j].FileID
	})
	return out, nil
}

// CreateTemp creates a new exclusive temporary file inside .cockpit-data/tmp/
// via os.Root and returns both the open file handle and its confined absolute path.
func (s *FileStore) CreateTemp(ext string) (*os.File, string, error) {
	if s.tmp == nil {
		return nil, "", os.ErrNotExist
	}
	if !extRegexp.MatchString(ext) || strings.Contains(ext, "..") {
		return nil, "", fmt.Errorf("%w: invalid temp extension %q", ErrInvalidFileID, ext)
	}
	name, err := randomHexName("tmp-", ext)
	if err != nil {
		return nil, "", err
	}
	f, err := s.tmp.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("fibcapi: create temp file %q: %w", name, err)
	}
	return f, filepath.Join(s.tmpDir, name), nil
}

// PurgeTmp deletes all entries inside .cockpit-data/tmp/ through os.Root without
// removing the tmp directory itself or following symlinks outside tmp/.
func (s *FileStore) PurgeTmp() error {
	if s.tmp == nil {
		return nil
	}
	dirFile, err := s.tmp.Open(".")
	if err != nil {
		return fmt.Errorf("fibcapi: open tmp root: %w", err)
	}
	entries, readErr := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if readErr != nil {
		return fmt.Errorf("fibcapi: list tmp root: %w", readErr)
	}

	var errs []error
	for _, entry := range entries {
		name := entry.Name()
		if name == "." || name == ".." {
			continue
		}
		if err := s.tmp.RemoveAll(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func randomHexName(prefix, suffix string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("fibcapi: generate random filename: %w", err)
	}
	return prefix + hex.EncodeToString(raw[:]) + suffix, nil
}

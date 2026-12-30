// Package artifacts manages confined local artifact directories using os.Root
// on Windows/Linux, enforces native ext4 /var/tmp/fibcockpit paths for WSL2
// spill/checkpoints, and issues 30-second single-use download tickets.
package artifacts

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

const (
	// MaxCertPreviewBytes caps .cert.json reads when building artifact previews.
	MaxCertPreviewBytes = 64 * 1024
	// MaxCheckpointManifestBytes caps fibtitan-ckpt-v1 checkpoint.json reads.
	MaxCheckpointManifestBytes = 8192
	// DefaultTicketTTL is the validity window of a single-use download ticket.
	DefaultTicketTTL = 30 * time.Second
	// MaxActiveTickets bounds concurrently live download tickets in memory.
	MaxActiveTickets = 1024
	// WSLSpillBaseDir is the native ext4 root used for WSL2 spill (never /mnt/c).
	WSLSpillBaseDir = "/var/tmp/fibcockpit/spill"
	// WSLCheckpointBaseDir is the native ext4 root used for WSL2 checkpoints.
	WSLCheckpointBaseDir = "/var/tmp/fibcockpit/checkpoints"
)

type checkpointManifestV1 struct {
	CheckpointVersion string `json:"checkpoint_version"`
	TargetN           uint64 `json:"target_n"`
	StepM             uint64 `json:"step_m"`
	BitIndex          uint64 `json:"bit_index"`
	StateRepr         string `json:"state_repr"`
	StateASHA256      string `json:"state_a_sha256"`
	StateBSHA256      string `json:"state_b_sha256"`
	ParentCassiniOK   bool   `json:"parent_cassini_ok"`
	StateAModM1       uint64 `json:"state_a_mod_m1"`
	StateAModM2       uint64 `json:"state_a_mod_m2"`
	StateBModM1       uint64 `json:"state_b_mod_m1"`
	StateBModM2       uint64 `json:"state_b_mod_m2"`
	ManifestSHA256    string `json:"manifest_sha256"`
	Ed25519Pubkey     string `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig        string `json:"ed25519_sig,omitempty"`
}

// Sentinel errors returned by Manager.
var (
	ErrInvalidScope  = errors.New("artifacts: invalid scope")
	ErrInvalidID     = errors.New("artifacts: invalid artifact id")
	ErrNotFound      = errors.New("artifacts: artifact not found")
	ErrInvalidTicket = errors.New("artifacts: invalid or expired download ticket")
	ErrTicketLimit   = errors.New("artifacts: too many active download tickets")
	ErrReadOnlyScope = errors.New("artifacts: scope is read-only")
)

type ticketEntry struct {
	scope     string
	id        string
	expiresAt time.Time
}

// Manager provides confined os.Root access to certs, exports, spill,
// checkpoints, leases, and read-only GPU/contracts artifacts.
type Manager struct {
	dataDir         string
	contractsDir    string
	certsRoot       *os.Root
	exportsRoot     *os.Root
	spillRoot       *os.Root
	checkpointsRoot *os.Root
	leasesRoot      *os.Root
	contractsRoot   *os.Root

	mu         sync.Mutex
	tickets    map[string]ticketEntry
	maxTickets int
	nowFn      func() time.Time
	ttl        time.Duration
}

// Open initializes all confined artifact directories under dataDir (creating them
// if absent) and optionally opens <repoRoot>/GPU/contracts in read-only mode.
// Callers must invoke Close() during shutdown or t.Cleanup before removing dataDir.
func Open(dataDir, repoRoot string) (*Manager, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("artifacts: empty dataDir")
	}
	absData := filepath.Clean(dataDir)
	if abs, err := filepath.Abs(dataDir); err == nil {
		absData = abs
	}

	m := &Manager{
		dataDir:    absData,
		tickets:    make(map[string]ticketEntry),
		maxTickets: MaxActiveTickets,
		nowFn:      time.Now,
		ttl:        DefaultTicketTTL,
	}

	if err := m.openWritableRoots(); err != nil {
		_ = m.Close()
		return nil, err
	}

	if strings.TrimSpace(repoRoot) != "" {
		contractsPath := filepath.Join(repoRoot, "GPU", "contracts")
		if info, statErr := os.Stat(contractsPath); statErr == nil && info.IsDir() {
			root, openErr := os.OpenRoot(contractsPath)
			if openErr != nil {
				_ = m.Close()
				return nil, fmt.Errorf("artifacts: open contracts root: %w", openErr)
			}
			m.contractsDir = contractsPath
			m.contractsRoot = root
		}
	}
	return m, nil
}

func (m *Manager) openWritableRoots() error {
	targets := []struct {
		sub  string
		dest **os.Root
	}{
		{"certs", &m.certsRoot},
		{"exports", &m.exportsRoot},
		{"spill", &m.spillRoot},
		{"checkpoints", &m.checkpointsRoot},
		{"leases", &m.leasesRoot},
	}
	for _, t := range targets {
		dir := filepath.Join(m.dataDir, t.sub)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("artifacts: mkdir %s: %w", t.sub, err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			return fmt.Errorf("artifacts: open root %s: %w", t.sub, err)
		}
		*t.dest = root
	}
	return nil
}

// Close releases all open os.Root handles. It is safe to call multiple times.
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	var errs []error
	roots := []**os.Root{
		&m.certsRoot,
		&m.exportsRoot,
		&m.spillRoot,
		&m.checkpointsRoot,
		&m.leasesRoot,
		&m.contractsRoot,
	}
	for _, rp := range roots {
		if *rp != nil {
			if err := (*rp).Close(); err != nil {
				errs = append(errs, err)
			}
			*rp = nil
		}
	}
	return errors.Join(errs...)
}

// SetClock overrides the time source and TTL for deterministic ticket tests.
func (m *Manager) SetClock(nowFn func() time.Time, ttl time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if nowFn != nil {
		m.nowFn = nowFn
	}
	if ttl > 0 {
		m.ttl = ttl
	}
}

// SetMaxTickets overrides the active ticket cap (useful in unit tests).
func (m *Manager) SetMaxTickets(limit int) {
	if limit <= 0 {
		return
	}
	m.mu.Lock()
	m.maxTickets = limit
	m.mu.Unlock()
}

// DataDir returns the absolute Cockpit data directory.
func (m *Manager) DataDir() string {
	return m.dataDir
}

// CertPath returns the confined filesystem path for writing/reading a cert ID.
func (m *Manager) CertPath(id string) (string, error) {
	if err := domain.ValidateArtifactID(id); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	return filepath.Join(m.dataDir, "certs", id), nil
}

// ExportPath returns the confined filesystem path for writing/reading an export ID.
func (m *Manager) ExportPath(id string) (string, error) {
	if err := domain.ValidateArtifactID(id); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	return filepath.Join(m.dataDir, "exports", id), nil
}

// LeasePath validates id and returns a confined path under <dataDir>/leases/.
func (m *Manager) LeasePath(id string) (string, error) {
	if err := domain.ValidateArtifactID(id); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if m.leasesRoot == nil {
		return "", errors.New("artifacts: leases root is closed")
	}
	info, err := m.leasesRoot.Lstat(id)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			return "", fmt.Errorf("%w: leases/%s must be a regular file", ErrInvalidID, id)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", wrapRootLookupErr("leases", id, err)
	}
	return filepath.Join(m.dataDir, "leases", id), nil
}

// ListLeasePaths enumerates valid lease files under <dataDir>/leases/, skipping
// temporary files (e.g., .leases-*.tmp) and non-regular entries.
func (m *Manager) ListLeasePaths() ([]string, error) {
	if m.leasesRoot == nil {
		return []string{}, nil
	}
	entries, err := fs.ReadDir(m.leasesRoot.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("artifacts: list leases: %w", err)
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if domain.ValidateArtifactID(name) != nil {
			continue
		}
		info, lErr := m.leasesRoot.Lstat(name)
		if lErr != nil || info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			continue
		}
		paths = append(paths, filepath.Join(m.dataDir, "leases", name))
	}
	sort.Strings(paths)
	return paths, nil
}

// SplitCertFilename returns the canonical unit cert filename for a fibtitan list item.
func SplitCertFilename(jobID string, n uint64) (string, error) {
	id := fmt.Sprintf("%s_n%d.cert.json", jobID, n)
	if err := domain.ValidateArtifactID(id); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	return id, nil
}

// WriteCert atomically writes a certificate file inside the confined certs root.
func (m *Manager) WriteCert(id string, data []byte) error {
	return writeAtomicInRoot(m.certsRoot, id, data)
}

// WriteExport atomically writes an export file inside the confined exports root.
func (m *Manager) WriteExport(id string, data []byte) error {
	return writeAtomicInRoot(m.exportsRoot, id, data)
}

func writeAtomicInRoot(root *os.Root, id string, data []byte) error {
	if root == nil {
		return errors.New("artifacts: root is closed")
	}
	if err := domain.ValidateArtifactID(id); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	tmpID := fmt.Sprintf(".tmp_%s_%s", id, randomHex(4))
	if err := root.WriteFile(tmpID, data, 0o600); err != nil {
		return fmt.Errorf("artifacts: write %s: %w", id, err)
	}
	if err := root.Rename(tmpID, id); err != nil {
		_ = root.Remove(tmpID)
		return fmt.Errorf("artifacts: rename %s: %w", id, err)
	}
	return nil
}

func statRegularInRoot(root *os.Root, scope, id string) (os.FileInfo, error) {
	if err := domain.ValidateArtifactID(id); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	info, statErr := root.Lstat(id)
	if statErr != nil {
		return nil, wrapRootLookupErr(scope, id, statErr)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s/%s symlink rejected", ErrInvalidID, scope, id)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: %s/%s is a directory", ErrNotFound, scope, id)
	}
	return info, nil
}

// ResolvePath verifies that scope/id exists as a regular non-symlink file inside
// its confined os.Root and returns its absolute local path for engine CLI calls.
func (m *Manager) ResolvePath(scope, id string) (string, error) {
	root, baseDir, err := m.scopeRootAndDir(scope)
	if err != nil {
		return "", err
	}
	if _, err := statRegularInRoot(root, scope, id); err != nil {
		return "", err
	}
	return filepath.Join(baseDir, id), nil
}

// OpenArtifact opens an existing regular non-symlink artifact inside its confined os.Root.
func (m *Manager) OpenArtifact(scope, id string) (*os.File, os.FileInfo, error) {
	root, _, err := m.scopeRootAndDir(scope)
	if err != nil {
		return nil, nil, err
	}
	info, err := statRegularInRoot(root, scope, id)
	if err != nil {
		return nil, nil, err
	}
	f, openErr := root.Open(id)
	if openErr != nil {
		return nil, nil, wrapRootLookupErr(scope, id, openErr)
	}
	if fInfo, statErr := f.Stat(); statErr == nil {
		info = fInfo
	}
	return f, info, nil
}

func wrapRootLookupErr(scope, id string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s/%s", ErrNotFound, scope, id)
	}
	return fmt.Errorf("artifacts: access %s/%s: %w", scope, id, err)
}

// ReadArtifact reads up to maxBytes of a confined artifact.
func (m *Manager) ReadArtifact(scope, id string, maxBytes int64) ([]byte, error) {
	f, _, err := m.OpenArtifact(scope, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("artifacts: read %s/%s: %w", scope, id, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("artifacts: %s/%s exceeds max size %d bytes", scope, id, maxBytes)
	}
	return data, nil
}

// CreateSpillDir creates a confined per-job Windows/native spill directory under spillRoot.
func (m *Manager) CreateSpillDir(jobID string) (string, error) {
	if err := domain.ValidateArtifactID(jobID); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if m.spillRoot == nil {
		return "", errors.New("artifacts: spill root is closed")
	}
	if err := m.spillRoot.MkdirAll(jobID, 0o700); err != nil {
		return "", fmt.Errorf("artifacts: create spill dir %s: %w", jobID, err)
	}
	return filepath.Join(m.dataDir, "spill", jobID), nil
}

// PurgeSpillDir removes a per-job spill directory strictly via spillRoot.RemoveAll (D-08).
func (m *Manager) PurgeSpillDir(jobID string) error {
	if err := domain.ValidateArtifactID(jobID); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if m.spillRoot == nil {
		return errors.New("artifacts: spill root is closed")
	}
	return m.spillRoot.RemoveAll(jobID)
}

// CreateCheckpointDir creates a confined per-job Windows/native checkpoint directory.
func (m *Manager) CreateCheckpointDir(jobID string) (string, error) {
	if err := domain.ValidateArtifactID(jobID); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if m.checkpointsRoot == nil {
		return "", errors.New("artifacts: checkpoints root is closed")
	}
	if err := m.checkpointsRoot.MkdirAll(jobID, 0o700); err != nil {
		return "", fmt.Errorf("artifacts: create checkpoint dir %s: %w", jobID, err)
	}
	return filepath.Join(m.dataDir, "checkpoints", jobID), nil
}

// CheckpointPath returns the confined local filesystem path for an existing checkpoint ID.
func (m *Manager) CheckpointPath(id string) (string, error) {
	if err := domain.ValidateArtifactID(id); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if m.checkpointsRoot == nil {
		return "", errors.New("artifacts: checkpoints root is closed")
	}
	info, err := m.checkpointsRoot.Lstat(id)
	if err != nil {
		return "", wrapRootLookupErr("checkpoints", id, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("%w: checkpoints/%s", ErrNotFound, id)
	}
	return filepath.Join(m.dataDir, "checkpoints", id), nil
}

// PurgeCheckpointDir removes a per-job checkpoint directory strictly via checkpointsRoot.RemoveAll.
func (m *Manager) PurgeCheckpointDir(jobID string) error {
	if err := domain.ValidateArtifactID(jobID); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if m.checkpointsRoot == nil {
		return errors.New("artifacts: checkpoints root is closed")
	}
	return m.checkpointsRoot.RemoveAll(jobID)
}

// DeleteCheckpoint verifies that id exists as a non-symlink directory inside checkpointsRoot
// and purges it completely (D-08, SEC-P2-01).
func (m *Manager) DeleteCheckpoint(id string) error {
	if err := domain.ValidateArtifactID(id); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	if m.checkpointsRoot == nil {
		return errors.New("artifacts: checkpoints root is closed")
	}
	info, err := m.checkpointsRoot.Lstat(id)
	if err != nil {
		return wrapRootLookupErr("checkpoints", id, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: checkpoints/%s", ErrNotFound, id)
	}
	return m.checkpointsRoot.RemoveAll(id)
}

// ListCheckpoints enumerates valid fibtitan-ckpt-v1 checkpoint directories inside
// the confined checkpointsRoot (os.Root), ignoring corrupted entries or symlinks.
func (m *Manager) ListCheckpoints() ([]domain.CheckpointItemDTO, error) {
	if m.checkpointsRoot == nil {
		return []domain.CheckpointItemDTO{}, nil
	}
	entries, err := fs.ReadDir(m.checkpointsRoot.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("artifacts: list checkpoints: %w", err)
	}
	location := localCheckpointLocation()
	items := make([]domain.CheckpointItemDTO, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if domain.ValidateArtifactID(name) != nil {
			continue
		}
		info, lErr := m.checkpointsRoot.Lstat(name)
		if lErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		item, ok := m.inspectCheckpointDir(name, location)
		if !ok {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt != items[j].CreatedAt {
			return items[i].CreatedAt > items[j].CreatedAt
		}
		return items[i].ID < items[j].ID
	})
	return items, nil
}

func (m *Manager) inspectCheckpointDir(id, location string) (domain.CheckpointItemDTO, bool) {
	manifestPath := id + "/checkpoint.json"
	f, err := m.checkpointsRoot.Open(manifestPath)
	if err != nil {
		return domain.CheckpointItemDTO{}, false
	}
	defer func() { _ = f.Close() }()

	stat, statErr := f.Stat()
	if statErr != nil || stat.IsDir() {
		return domain.CheckpointItemDTO{}, false
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, MaxCheckpointManifestBytes+1))
	if readErr != nil || len(raw) == 0 || len(raw) > MaxCheckpointManifestBytes {
		return domain.CheckpointItemDTO{}, false
	}

	var manifest checkpointManifestV1
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if decErr := dec.Decode(&manifest); decErr != nil {
		return domain.CheckpointItemDTO{}, false
	}
	if manifest.CheckpointVersion != "fibtitan-ckpt-v1" {
		return domain.CheckpointItemDTO{}, false
	}

	totalSize := sumCheckpointDirBytes(m.checkpointsRoot, id)
	return domain.CheckpointItemDTO{
		ID:            id,
		N:             manifest.TargetN,
		M:             manifest.StepM,
		Bitlen:        domain.EstimateBitlenExact(manifest.TargetN),
		SizeBytes:     totalSize,
		CreatedAt:     stat.ModTime().UTC().Format(time.RFC3339),
		Location:      location,
		SignedEd25519: manifest.Ed25519Pubkey != "" && manifest.Ed25519Sig != "",
	}, true
}

func sumCheckpointDirBytes(root *os.Root, id string) uint64 {
	entries, err := fs.ReadDir(root.FS(), id)
	if err != nil {
		return 0
	}
	var total uint64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, iErr := e.Info()
		if iErr != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if sz := info.Size(); sz > 0 {
			total += uint64(sz)
		}
	}
	return total
}

func localCheckpointLocation() string {
	locByOS := map[string]string{
		"windows": domain.CheckpointLocationWindows,
	}
	if loc, ok := locByOS[runtime.GOOS]; ok {
		return loc
	}
	return domain.CheckpointLocationWSL2
}

// WSLSpillDir returns the strictly confined native ext4 WSL2 spill directory
// (/var/tmp/fibcockpit/spill/<job_id>) — never /mnt/c.
func WSLSpillDir(jobID string) (string, error) {
	if err := domain.ValidateArtifactID(jobID); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	return WSLSpillBaseDir + "/" + jobID, nil
}

// WSLCheckpointDir returns the strictly confined native ext4 WSL2 checkpoint directory
// (/var/tmp/fibcockpit/checkpoints/<job_id>) — never /mnt/c.
func WSLCheckpointDir(jobID string) (string, error) {
	if err := domain.ValidateArtifactID(jobID); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	return WSLCheckpointBaseDir + "/" + jobID, nil
}

// List enumerates confined artifacts in certs/, exports/, and GPU/contracts/.
func (m *Manager) List() (domain.ArtifactListDTO, error) {
	var out domain.ArtifactListDTO
	targets := []struct {
		root          *os.Root
		scope         string
		contractsOnly bool
		dest          *[]domain.ArtifactItemDTO
	}{
		{m.certsRoot, domain.ScopeCerts, false, &out.Certs},
		{m.exportsRoot, domain.ScopeExports, false, &out.Exports},
		{m.contractsRoot, domain.ScopeContracts, true, &out.Contracts},
	}
	for _, t := range targets {
		items, err := listRootArtifacts(t.root, t.scope, t.contractsOnly)
		if err != nil {
			return domain.ArtifactListDTO{}, err
		}
		*t.dest = items
	}
	return out, nil
}

func listRootArtifacts(root *os.Root, scope string, contractsOnly bool) ([]domain.ArtifactItemDTO, error) {
	if root == nil {
		return []domain.ArtifactItemDTO{}, nil
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("artifacts: list %s: %w", scope, err)
	}
	items := make([]domain.ArtifactItemDTO, 0, len(entries))
	for _, entry := range entries {
		if item, ok := buildArtifactItem(root, scope, entry.Name(), contractsOnly); ok {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ModTime != items[j].ModTime {
			return items[i].ModTime > items[j].ModTime
		}
		return items[i].ID < items[j].ID
	})
	return items, nil
}

func buildArtifactItem(root *os.Root, scope, name string, contractsOnly bool) (domain.ArtifactItemDTO, bool) {
	if domain.ValidateArtifactID(name) != nil {
		return domain.ArtifactItemDTO{}, false
	}
	info, lErr := root.Lstat(name)
	if lErr != nil || info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
		return domain.ArtifactItemDTO{}, false
	}
	kind := classifyArtifactKind(name)
	if contractsOnly && kind == "other" {
		return domain.ArtifactItemDTO{}, false
	}
	sizeBytes := uint64(0)
	if sz := info.Size(); sz > 0 {
		sizeBytes = uint64(sz)
	}
	item := domain.ArtifactItemDTO{
		Scope:     scope,
		ID:        name,
		SizeBytes: sizeBytes,
		ModTime:   info.ModTime().UTC().Format(time.RFC3339),
		Kind:      kind,
	}
	if kind == "cert" && sizeBytes <= MaxCertPreviewBytes {
		if raw, rErr := root.ReadFile(name); rErr == nil {
			if parsed, pErr := domain.ParseNativeTitanCertificate(raw); pErr == nil {
				item.Preview = parsed.ToDTO()
			}
		}
	}
	return item, true
}

func classifyArtifactKind(name string) string {
	low := strings.ToLower(name)
	switch {
	case strings.HasSuffix(low, ".cert.json"):
		return "cert"
	case strings.HasSuffix(low, ".fibc"):
		return "fibc"
	case strings.HasSuffix(low, ".lucc"):
		return "lucc"
	default:
		return "other"
	}
}

func (m *Manager) scopeRootAndDir(scope string) (*os.Root, string, error) {
	switch scope {
	case domain.ScopeCerts:
		if m.certsRoot == nil {
			return nil, "", ErrNotFound
		}
		return m.certsRoot, filepath.Join(m.dataDir, "certs"), nil
	case domain.ScopeExports:
		if m.exportsRoot == nil {
			return nil, "", ErrNotFound
		}
		return m.exportsRoot, filepath.Join(m.dataDir, "exports"), nil
	case domain.ScopeContracts:
		if m.contractsRoot == nil {
			return nil, "", ErrNotFound
		}
		return m.contractsRoot, m.contractsDir, nil
	default:
		return nil, "", fmt.Errorf("%w: %q", ErrInvalidScope, scope)
	}
}

// IssueTicket validates that scope/id exists and issues a 30s single-use download ticket.
func (m *Manager) IssueTicket(scope, id string) (domain.DownloadTicketDTO, error) {
	if _, err := m.ResolvePath(scope, id); err != nil {
		return domain.DownloadTicketDTO{}, err
	}
	tok := randomHex(32)
	m.mu.Lock()
	now := m.nowFn()
	m.pruneExpiredLocked(now)
	if len(m.tickets) >= m.maxTickets {
		m.mu.Unlock()
		return domain.DownloadTicketDTO{}, ErrTicketLimit
	}
	exp := now.Add(m.ttl)
	m.tickets[tok] = ticketEntry{
		scope:     scope,
		id:        id,
		expiresAt: exp,
	}
	m.mu.Unlock()

	return domain.DownloadTicketDTO{
		Ticket:      tok,
		ExpiresAt:   exp.UTC().Format(time.RFC3339),
		DownloadURL: fmt.Sprintf("/api/v1/artifacts/%s/%s?ticket=%s", scope, id, tok),
	}, nil
}

// ConsumeTicket validates and atomically consumes a single-use download ticket.
func (m *Manager) ConsumeTicket(scope, id, token string) error {
	if strings.TrimSpace(token) == "" {
		return ErrInvalidTicket
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.nowFn()
	m.pruneExpiredLocked(now)

	entry, ok := m.tickets[token]
	if !ok {
		return ErrInvalidTicket
	}
	delete(m.tickets, token)
	if now.After(entry.expiresAt) || entry.scope != scope || entry.id != id {
		return ErrInvalidTicket
	}
	return nil
}

func (m *Manager) pruneExpiredLocked(now time.Time) {
	for tok, entry := range m.tickets {
		if now.After(entry.expiresAt) {
			delete(m.tickets, tok)
		}
	}
}

func randomHex(numBytes int) string {
	buf := make([]byte, numBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

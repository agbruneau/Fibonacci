package colabcli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// LeaseRecord persists a Colab or SSH session created by FibColab so server-side
// `[?] <endpoint>` orphans and SSH work directories can be tracked across runs (C6, EF-P5-06).
type LeaseRecord struct {
	SessionName   string    `json:"session_name"`
	Endpoint      string    `json:"endpoint"`
	GPUTier       string    `json:"gpu_tier,omitempty"`
	ConfigPath    string    `json:"config_path,omitempty"`
	Provider      string    `json:"provider,omitempty"`
	SSHHost       string    `json:"ssh_host,omitempty"`
	RemoteWorkDir string    `json:"remote_work_dir,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`
}

// LeaseStore manages atomic persistence of active FibColab session leases.
type LeaseStore struct {
	mu   sync.Mutex
	path string
}

// DefaultLeaseFilePath returns ~/.config/fibcolab/leases.json.
func DefaultLeaseFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "fibcolab", "leases.json"), nil
}

// NewLeaseStore opens a LeaseStore backed by path (or DefaultLeaseFilePath when empty).
func NewLeaseStore(path string) (*LeaseStore, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		var err error
		p, err = DefaultLeaseFilePath()
		if err != nil {
			return nil, err
		}
	}
	return &LeaseStore{path: p}, nil
}

// Path returns the filesystem path of the lease registry file.
func (s *LeaseStore) Path() string {
	return s.path
}

// Load reads all persisted lease records (returns empty slice if file does not exist).
func (s *LeaseStore) Load() ([]LeaseRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadUnlocked()
}

func (s *LeaseStore) loadUnlocked() ([]LeaseRecord, error) {
	absPath, err := filepath.Abs(s.path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(filepath.Base(absPath))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if strings.TrimSpace(string(data)) == "" {
		return nil, nil
	}
	var records []LeaseRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, err
	}
	return records, nil
}

// Upsert inserts or updates a lease record keyed by SessionName or Endpoint.
func (s *LeaseStore) Upsert(rec LeaseRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	records, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	replaced := false
	for i := range records {
		if (rec.Endpoint != "" && records[i].Endpoint == rec.Endpoint) ||
			(rec.SessionName != "" && records[i].SessionName == rec.SessionName) {
			records[i] = rec
			replaced = true
			break
		}
	}
	if !replaced {
		records = append(records, rec)
	}
	return s.saveUnlocked(records)
}

// Remove deletes any lease record matching id (by session name or server endpoint).
func (s *LeaseStore) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	records, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	kept := make([]LeaseRecord, 0, len(records))
	for i := range records {
		r := &records[i]
		if r.SessionName == id || (r.Endpoint != "" && r.Endpoint == id) {
			continue
		}
		kept = append(kept, *r)
	}
	return s.saveUnlocked(kept)
}

// FindOrphans identifies active Colab server sessions created by FibColab
// (either locally named fc-* or server endpoints tracked in leases.json as [?] <endpoint>).
func (s *LeaseStore) FindOrphans(active []SessionInfo, excludeSession, excludeEndpoint string) ([]SessionInfo, error) {
	records, err := s.Load()
	if err != nil {
		return nil, err
	}
	knownEndpoints := make(map[string]LeaseRecord, len(records))
	knownNames := make(map[string]LeaseRecord, len(records))
	for i := range records {
		r := &records[i]
		if r.Endpoint != "" {
			knownEndpoints[r.Endpoint] = *r
		}
		if r.SessionName != "" {
			knownNames[r.SessionName] = *r
		}
	}

	var orphans []SessionInfo
	for _, sess := range active {
		if (excludeSession != "" && sess.Name == excludeSession) ||
			(excludeEndpoint != "" && sess.Endpoint == excludeEndpoint) {
			continue
		}
		isTrackedEndpoint := sess.Endpoint != "" && knownEndpoints[sess.Endpoint].Endpoint != ""
		isTrackedName := sess.Name != "" && knownNames[sess.Name].SessionName != ""
		isFCPrefix := strings.HasPrefix(sess.Name, "fc-")
		if isTrackedEndpoint || isTrackedName || isFCPrefix {
			orphans = append(orphans, sess)
		}
	}
	return orphans, nil
}

func (s *LeaseStore) saveUnlocked(records []LeaseRecord) error {
	absPath, err := filepath.Abs(s.path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absPath)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return mkErr
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".leases-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, absPath); err != nil {
		return err
	}
	ok = true
	return nil
}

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
	RunID         string    `json:"run_id,omitempty"`
	RemoteTmpDir  string    `json:"remote_tmp_dir,omitempty"`
	RemoteShmDir  string    `json:"remote_shm_dir,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`
}

// LeaseStore manages atomic cross-process persistence of active FibColab session leases.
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

func (s *LeaseStore) lockPath() string {
	return s.path + ".lock"
}

// Load reads all persisted lease records (returns empty slice if file does not exist).
func (s *LeaseStore) Load() ([]LeaseRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := lockLeaseFile(s.lockPath())
	if err != nil {
		return nil, err
	}
	defer unlock()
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

func leaseRecordSameKey(existing, rec *LeaseRecord) bool {
	if existing.Provider == "ssh" || rec.Provider == "ssh" {
		return existing.Provider == "ssh" && rec.Provider == "ssh" &&
			rec.SessionName != "" && existing.SessionName == rec.SessionName
	}
	return (rec.Endpoint != "" && existing.Endpoint == rec.Endpoint) ||
		(rec.SessionName != "" && existing.SessionName == rec.SessionName)
}

// Upsert inserts or updates a lease record keyed by (Provider, SessionName) for
// SSH leases and by SessionName or Endpoint for Colab leases.
func (s *LeaseStore) Upsert(rec LeaseRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := lockLeaseFile(s.lockPath())
	if err != nil {
		return err
	}
	defer unlock()

	records, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	kept := make([]LeaseRecord, 0, len(records)+1)
	inserted := false
	for i := range records {
		if leaseRecordSameKey(&records[i], &rec) {
			if !inserted {
				kept = append(kept, rec)
				inserted = true
			}
			continue
		}
		kept = append(kept, records[i])
	}
	if !inserted {
		kept = append(kept, rec)
	}
	return s.saveUnlocked(kept)
}

// Remove deletes any lease record matching id. Empty ids are ignored.
// SSH leases are matched only by SessionName or RunID so stopping one run on a
// shared SSH host never erases concurrent runs on the same endpoint.
func (s *LeaseStore) Remove(id string) error {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := lockLeaseFile(s.lockPath())
	if err != nil {
		return err
	}
	defer unlock()

	records, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	kept := make([]LeaseRecord, 0, len(records))
	for i := range records {
		r := &records[i]
		if r.Provider == "ssh" {
			if r.SessionName == trimmed || (r.RunID != "" && r.RunID == trimmed) {
				continue
			}
		} else if r.SessionName == trimmed || (r.Endpoint != "" && r.Endpoint == trimmed) {
			continue
		}
		kept = append(kept, *r)
	}
	return s.saveUnlocked(kept)
}

// FindSSHMatches returns persisted SSH lease records matching sessionOrEndpoint
// by SessionName, RunID, or (when no session match exists) Endpoint.
func (s *LeaseStore) FindSSHMatches(sessionOrEndpoint string) ([]LeaseRecord, error) {
	trimmed := strings.TrimSpace(sessionOrEndpoint)
	if trimmed == "" {
		return nil, nil
	}
	records, err := s.Load()
	if err != nil {
		return nil, err
	}
	var exact, byEndpoint []LeaseRecord
	for i := range records {
		r := &records[i]
		if r.Provider != "ssh" {
			continue
		}
		if r.SessionName == trimmed || (r.RunID != "" && r.RunID == trimmed) {
			exact = append(exact, *r)
		} else if r.Endpoint != "" && r.Endpoint == trimmed {
			byEndpoint = append(byEndpoint, *r)
		}
	}
	if len(exact) > 0 {
		return exact, nil
	}
	return byEndpoint, nil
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
		if r.SessionName != "" && r.SessionName != "?" {
			knownNames[r.SessionName] = *r
		}
	}

	var orphans []SessionInfo
	for _, sess := range active {
		if isOrphanSession(sess, knownEndpoints, knownNames, excludeSession, excludeEndpoint) {
			orphans = append(orphans, sess)
		}
	}
	return orphans, nil
}

func isOrphanSession(
	sess SessionInfo,
	knownEndpoints, knownNames map[string]LeaseRecord,
	excludeSession, excludeEndpoint string,
) bool {
	if (excludeSession != "" && sess.Name == excludeSession) ||
		(excludeEndpoint != "" && sess.Endpoint == excludeEndpoint) {
		return false
	}
	isTrackedEndpoint := sess.Endpoint != "" && knownEndpoints[sess.Endpoint].Endpoint != ""
	isTrackedName := sess.Name != "" && sess.Name != "?" && knownNames[sess.Name].SessionName != ""
	return isTrackedEndpoint || isTrackedName || strings.HasPrefix(sess.Name, "fc-")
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
	return writeFileAtomic0600(dir, absPath, data)
}

// Package store persists completed mathematical compute jobs into an atomic
// JSONL journal (<dataDir>/history/jobs.jsonl) with rotation, filtering, and
// RFC 4180 CSV export.
package store

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

const (
	// DefaultMaxEntries triggers rotation when the history exceeds 5,000 jobs.
	DefaultMaxEntries = 5000
	// DefaultMaxBytes triggers rotation when jobs.jsonl exceeds 20 MiB.
	DefaultMaxBytes = 20 << 20

	journalFilename = "jobs.jsonl"
	rotatedFilename = "jobs.jsonl.1"
	maxLineBytes    = 4 << 20
)

// HistoryStore provides thread-safe persistence and querying of compute jobs.
type HistoryStore struct {
	mu         sync.RWMutex
	root       *os.Root
	jobs       []domain.JobDTO
	fileBytes  int64
	maxEntries int
	maxBytes   int64
}

// Open initializes or loads <dataDir>/history/jobs.jsonl using os.OpenRoot.
func Open(dataDir string) (*HistoryStore, error) {
	return OpenWithLimits(dataDir, DefaultMaxEntries, DefaultMaxBytes)
}

// OpenWithLimits initializes a HistoryStore with custom rotation thresholds.
func OpenWithLimits(dataDir string, maxEntries int, maxBytes int64) (*HistoryStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("store: empty dataDir")
	}
	if maxEntries <= 0 {
		maxEntries = DefaultMaxEntries
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	histDir := filepath.Join(dataDir, "history")
	if err := os.MkdirAll(histDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: mkdir history: %w", err)
	}
	root, err := os.OpenRoot(histDir)
	if err != nil {
		return nil, fmt.Errorf("store: open history root: %w", err)
	}
	s := &HistoryStore{
		root:       root,
		jobs:       []domain.JobDTO{},
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
	}
	if err := s.loadExisting(); err != nil {
		_ = root.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the underlying os.Root handle.
func (s *HistoryStore) Close() error {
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

func (s *HistoryStore) loadExisting() error {
	f, err := s.root.Open(journalFilename)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("store: open %s: %w", journalFilename, err)
	}
	defer func() { _ = f.Close() }()

	if info, statErr := f.Stat(); statErr == nil {
		s.fileBytes = info.Size()
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var job domain.JobDTO
		if uErr := json.Unmarshal(line, &job); uErr != nil {
			// Skip corrupt/truncated tail records gracefully without blocking boot.
			continue
		}
		if job.JobKind != domain.JobKindCompute {
			continue
		}
		s.jobs = append(s.jobs, job)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("store: scan %s: %w", journalFilename, err)
	}
	return nil
}

// Record appends a completed, failed, or canceled compute job to history/jobs.jsonl.
// Build jobs (job_kind == "build") are ignored per EF-CKP-10.
func (s *HistoryStore) Record(job domain.JobDTO) error {
	if job.JobKind != domain.JobKindCompute {
		return nil
	}
	encoded, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("store: marshal job %s: %w", job.JobID, err)
	}
	encoded = append(encoded, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return errors.New("store: closed")
	}

	if len(s.jobs) >= s.maxEntries || s.fileBytes+int64(len(encoded)) > s.maxBytes {
		if rErr := s.rotateLocked(); rErr != nil {
			return rErr
		}
	}

	f, err := s.root.OpenFile(journalFilename, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("store: open %s for append: %w", journalFilename, err)
	}
	if _, wErr := f.Write(encoded); wErr != nil {
		_ = f.Close()
		return fmt.Errorf("store: write job %s: %w", job.JobID, wErr)
	}
	if sErr := f.Sync(); sErr != nil {
		_ = f.Close()
		return fmt.Errorf("store: sync %s: %w", journalFilename, sErr)
	}
	if cErr := f.Close(); cErr != nil {
		return fmt.Errorf("store: close %s: %w", journalFilename, cErr)
	}
	s.fileBytes += int64(len(encoded))
	s.jobs = append(s.jobs, cloneJob(job))
	return nil
}

func (s *HistoryStore) rotateLocked() error {
	if _, err := s.root.Stat(journalFilename); err == nil {
		_ = s.root.Remove(rotatedFilename)
		if rErr := s.root.Rename(journalFilename, rotatedFilename); rErr != nil {
			return fmt.Errorf("store: rotate %s: %w", journalFilename, rErr)
		}
	}
	// Keep the most recent half in memory and rewrite fresh active journal atomically.
	keep := len(s.jobs) / 2
	if keep > s.maxEntries-1 {
		keep = s.maxEntries - 1
	}
	if keep > 0 {
		s.jobs = append([]domain.JobDTO(nil), s.jobs[len(s.jobs)-keep:]...)
	} else {
		s.jobs = []domain.JobDTO{}
	}

	var buf bytes.Buffer
	for i := range s.jobs {
		line, err := json.Marshal(s.jobs[i])
		if err != nil {
			return fmt.Errorf("store: marshal during rotation: %w", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	tmpName := ".jobs.jsonl.tmp"
	if err := s.root.WriteFile(tmpName, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("store: write rotated temp: %w", err)
	}
	if rErr := s.root.Rename(tmpName, journalFilename); rErr != nil {
		_ = s.root.Remove(tmpName)
		return fmt.Errorf("store: commit rotated journal: %w", rErr)
	}
	s.fileBytes = int64(buf.Len())
	return nil
}

// Query filters persisted compute jobs and returns them newest-first.
func (s *HistoryStore) Query(q domain.HistoryQuery) domain.HistoryDTO {
	s.mu.RLock()
	defer s.mu.RUnlock()

	engFilter := strings.ToLower(strings.TrimSpace(q.Engine))
	statusFilter := strings.ToLower(strings.TrimSpace(q.Status))

	matched := make([]domain.JobDTO, 0, len(s.jobs))
	for i := len(s.jobs) - 1; i >= 0; i-- {
		job := s.jobs[i]
		if !matchesFilter(&job, engFilter, statusFilter, q.MinN, q.MaxN) {
			continue
		}
		matched = append(matched, cloneJob(job))
	}
	total := len(matched)
	if q.Limit > 0 && len(matched) > q.Limit {
		matched = matched[:q.Limit]
	}
	return domain.HistoryDTO{
		Jobs:  matched,
		Total: total,
	}
}

func matchesFilter(job *domain.JobDTO, engFilter, statusFilter string, minN, maxN *uint64) bool {
	if statusFilter != "" && !strings.EqualFold(job.Status, statusFilter) {
		return false
	}
	if minN != nil && job.N < *minN {
		return false
	}
	if maxN != nil && job.N > *maxN {
		return false
	}
	if engFilter != "" {
		found := false
		for i := range job.Targets {
			if strings.EqualFold(job.Targets[i].Engine, engFilter) ||
				strings.EqualFold(domain.EngineForTargetID(job.Targets[i].TargetID), engFilter) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// FormatCSV serializes jobs as RFC 4180 CSV with all uint64 fields encoded as
// decimal strings, full Fibonacci + Lucas pair fields preserved, and spreadsheet
// formula prefixes neutralized (CWE-1236).
func FormatCSV(jobs []domain.JobDTO) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"job_id", "status", "sequence", "n", "list", "range", "targets",
		"sci", "fibc_sha256", "lucas_sci", "lucc_sha256", "lucas_identity_ok",
		"proof_status", "elapsed_ms", "created_at", "finished_at", "error",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for i := range jobs {
		row := formatJobCSVRow(&jobs[i])
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func formatJobCSVRow(j *domain.JobDTO) []string {
	seq := j.Sequence
	if seq == "" {
		seq = domain.SequenceFib
	}
	targetIDs := make([]string, 0, len(j.Targets))
	var scis, fibHashes, lucasScis, lucasHashes, lucasIDs, proofs []string
	for k := range j.Targets {
		t := &j.Targets[k]
		targetIDs = append(targetIDs, t.TargetID)
		if t.Sci != "" {
			scis = append(scis, t.Sci)
		}
		if t.FIBCSHA256 != "" {
			fibHashes = append(fibHashes, t.FIBCSHA256)
		}
		if t.LucasSci != "" {
			lucasScis = append(lucasScis, t.LucasSci)
		}
		if t.LUCCSHA256 != "" {
			lucasHashes = append(lucasHashes, t.LUCCSHA256)
		}
		if t.LucasIdentityOK != nil {
			lucasIDs = append(lucasIDs, strconv.FormatBool(*t.LucasIdentityOK))
		}
		if t.ProofStatus != "" {
			proofs = append(proofs, t.ProofStatus)
		}
	}
	row := []string{
		j.JobID,
		j.Status,
		seq,
		strconv.FormatUint(j.N, 10),
		j.List,
		j.Range,
		strings.Join(targetIDs, ";"),
		strings.Join(scis, ";"),
		strings.Join(fibHashes, ";"),
		strings.Join(lucasScis, ";"),
		strings.Join(lucasHashes, ";"),
		strings.Join(lucasIDs, ";"),
		strings.Join(proofs, ";"),
		strconv.FormatUint(j.ElapsedMS, 10),
		j.CreatedAt,
		j.FinishedAt,
		j.Error,
	}
	for i := range row {
		row[i] = sanitizeCSVCell(row[i])
	}
	return row
}

// sanitizeCSVCell neutralizes spreadsheet formula injection (CWE-1236) by
// prefixing cells that begin with formula trigger characters with a single quote.
func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		trimmed := strings.TrimLeft(s, " \t\r\n")
		if trimmed != "" {
			switch trimmed[0] {
			case '=', '+', '-', '@':
				return "'" + s
			}
		}
		return s
	}
}

func cloneJob(job domain.JobDTO) domain.JobDTO {
	out := job
	if len(job.Targets) > 0 {
		out.Targets = make([]domain.TargetResultDTO, len(job.Targets))
		for i := range job.Targets {
			t := job.Targets[i]
			t.Logs = slices.Clone(t.Logs)
			t.CertArtifactIDs = slices.Clone(t.CertArtifactIDs)
			out.Targets[i] = t
		}
	} else {
		out.Targets = []domain.TargetResultDTO{}
	}
	return out
}

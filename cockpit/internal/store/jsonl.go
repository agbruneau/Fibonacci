package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

const (
	runsFilename      = "runs.jsonl"
	campaignsFilename = "campaigns.jsonl"
	maxOpenLogFiles   = 8
)

// Compile-time check that *JSONLStore implements Store.
var _ Store = (*JSONLStore)(nil)

// JSONLOptions configures rotation thresholds and warning logging for JSONLStore.
type JSONLOptions struct {
	RotationMaxBytes   int64
	RotationMaxEntries int
	Logger             *slog.Logger
}

// DefaultJSONLOptions returns the PRD §4.7 / Q09 default options (50 MiB / 25,000 entries).
func DefaultJSONLOptions() JSONLOptions {
	return JSONLOptions{
		RotationMaxBytes:   DefaultRotationMaxBytes,
		RotationMaxEntries: DefaultRotationMaxEntries,
		Logger:             slog.Default(),
	}
}

type logBudget struct {
	lines int
	bytes int64
}

// JSONLStore is an append-only, crash-tolerant local persistence backend backed by
// runs.jsonl, campaigns.jsonl and logs/{job_id}.jsonl under a confined dataDir.
type JSONLStore struct {
	mu      sync.RWMutex
	dataDir string
	opts    JSONLOptions
	closed  bool

	runsFile      *os.File
	campaignsFile *os.File
	logsRoot      *os.Root
	openLogs      map[string]*os.File
	openLogOrder  []string

	runsFileBytes     int64
	runsEntryCount    int
	rotated           bool
	hasRotatedArchive bool

	jobs      map[string]config.JobRecord
	campaigns map[string]config.BenchmarkCampaignResult
	logStats  map[string]map[runner.TargetID]logBudget

	warnings         []string
	truncatedSkipped int
}

// OpenJSONL opens (or initializes) a JSONLStore in dataDir using DefaultJSONLOptions().
func OpenJSONL(dataDir string) (*JSONLStore, error) {
	return OpenJSONLWithOptions(dataDir, DefaultJSONLOptions())
}

// OpenJSONLWithOptions opens (or initializes) a JSONLStore in dataDir with custom options.
func OpenJSONLWithOptions(dataDir string, opts JSONLOptions) (*JSONLStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("store: dataDir must not be empty")
	}
	if opts.RotationMaxBytes <= 0 {
		opts.RotationMaxBytes = DefaultRotationMaxBytes
	}
	if opts.RotationMaxEntries <= 0 {
		opts.RotationMaxEntries = DefaultRotationMaxEntries
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}

	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("store: resolve dataDir %q: %w", dataDir, err)
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: create dataDir %q: %w", absDir, err)
	}
	if err := os.MkdirAll(filepath.Join(absDir, "logs"), 0o700); err != nil {
		return nil, fmt.Errorf("store: create logs dir: %w", err)
	}

	s := &JSONLStore{
		dataDir:   absDir,
		opts:      opts,
		jobs:      make(map[string]config.JobRecord),
		campaigns: make(map[string]config.BenchmarkCampaignResult),
		logStats:  make(map[string]map[runner.TargetID]logBudget),
		openLogs:  make(map[string]*os.File, maxOpenLogFiles),
	}

	if err := s.loadRunsLocked(); err != nil {
		return nil, err
	}
	if err := s.loadCampaignsLocked(); err != nil {
		return nil, err
	}

	runsPath := filepath.Join(absDir, runsFilename)
	rf, err := os.OpenFile(runsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: open %s for append: %w", runsFilename, err)
	}
	s.runsFile = rf

	campaignsPath := filepath.Join(absDir, campaignsFilename)
	cf, err := os.OpenFile(campaignsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		_ = rf.Close()
		return nil, fmt.Errorf("store: open %s for append: %w", campaignsFilename, err)
	}
	s.campaignsFile = cf

	logsRoot, err := os.OpenRoot(filepath.Join(absDir, "logs"))
	if err != nil {
		_ = cf.Close()
		_ = rf.Close()
		return nil, fmt.Errorf("store: open logs root: %w", err)
	}
	s.logsRoot = logsRoot

	return s, nil
}

// Warnings returns a copy of any startup or rotation warnings emitted by this store.
func (s *JSONLStore) Warnings() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.warnings)
}

// TruncatedLinesSkipped returns the number of crash-truncated trailing JSONL lines skipped on open.
func (s *JSONLStore) TruncatedLinesSkipped() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.truncatedSkipped
}

func (s *JSONLStore) loadRunsLocked() error {
	handleRecord := func(line []byte) error {
		var rec config.JobRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return err
		}
		if rec.ID == "" {
			return errors.New("missing job id")
		}
		stripDecimalPreview(&rec)
		s.jobs[rec.ID] = rec
		return nil
	}

	// Replay rotated archives (runs-*.jsonl.bak) oldest-first via os.Root before active runs.jsonl.
	dataRoot, err := os.OpenRoot(s.dataDir)
	if err != nil {
		return fmt.Errorf("store: open dataDir root: %w", err)
	}
	defer dataRoot.Close()

	dirF, err := dataRoot.Open(".")
	if err != nil {
		return fmt.Errorf("store: list dataDir root: %w", err)
	}
	dirEntries, readDirErr := dirF.ReadDir(-1)
	_ = dirF.Close()
	if readDirErr != nil {
		return fmt.Errorf("store: read dataDir entries: %w", readDirErr)
	}

	var bakNames []string
	for _, ent := range dirEntries {
		name := ent.Name()
		if !strings.HasPrefix(name, "runs-") || !strings.HasSuffix(name, ".jsonl.bak") {
			continue
		}
		info, lerr := dataRoot.Lstat(name)
		if lerr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		bakNames = append(bakNames, name)
	}
	slices.SortFunc(bakNames, compareRunsBakNames)

	for _, bakName := range bakNames {
		s.hasRotatedArchive = true
		if err := s.readJSONLFromRoot(dataRoot, bakName, handleRecord); err != nil {
			return err
		}
	}

	path := filepath.Join(s.dataDir, runsFilename)
	entries, fileBytes, err := s.readJSONLFile(path, runsFilename, handleRecord)
	if err != nil {
		return err
	}
	s.runsEntryCount = entries
	s.runsFileBytes = fileBytes
	return nil
}

func compareRunsBakNames(a, b string) int {
	aBase, aSeq := splitRunsBakStem(a)
	bBase, bSeq := splitRunsBakStem(b)
	if c := strings.Compare(aBase, bBase); c != 0 {
		return c
	}
	if aSeq < bSeq {
		return -1
	}
	if aSeq > bSeq {
		return 1
	}
	return strings.Compare(a, b)
}

func splitRunsBakStem(name string) (base string, seq int) {
	stem := strings.TrimSuffix(strings.TrimPrefix(name, "runs-"), ".jsonl.bak")
	if idx := strings.LastIndexByte(stem, '-'); idx > 0 {
		if n, err := strconv.Atoi(stem[idx+1:]); err == nil && n > 0 {
			return stem[:idx], n
		}
	}
	return stem, 0
}

func (s *JSONLStore) readJSONLFromRoot(root *os.Root, name string, handle func(line []byte) error) error {
	f, err := root.Open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("store: open %s: %w", name, err)
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, 64<<10)
	lineNum := 0
	for {
		rawLine, readErr := reader.ReadBytes('\n')
		if len(rawLine) > 0 {
			lineNum++
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				if handleErr := handle(trimmed); handleErr != nil {
					hasMore, remErr := readerHasNonWhitespace(reader)
					if remErr != nil {
						return fmt.Errorf("store: inspect trailing bytes of %s: %w", name, remErr)
					}
					if !hasMore {
						msg := fmt.Sprintf("%s: skipped crash-truncated last line %d: %v", name, lineNum, handleErr)
						s.warnings = append(s.warnings, msg)
						s.truncatedSkipped++
						s.opts.Logger.Warn(msg)
						break
					}
					return fmt.Errorf("store: %s line %d: %w", name, lineNum, handleErr)
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return fmt.Errorf("store: read %s: %w", name, readErr)
		}
	}
	return nil
}

func (s *JSONLStore) loadCampaignsLocked() error {
	path := filepath.Join(s.dataDir, campaignsFilename)
	_, _, err := s.readJSONLFile(path, campaignsFilename, func(line []byte) error {
		var camp config.BenchmarkCampaignResult
		if err := json.Unmarshal(line, &camp); err != nil {
			return err
		}
		if camp.JobID == "" {
			return errors.New("missing campaign job_id")
		}
		s.campaigns[camp.JobID] = camp
		return nil
	})
	return err
}

// readJSONLFile streams a JSONL file line-by-line (no 64 KiB token limit).
// Per RF-BE-05 / Q09, a malformed final non-empty line is tolerated, logged as a warning,
// and cleanly truncated back to the last valid line boundary so future appends stay valid.
// Corruption in the middle of the file returns an error.
func (s *JSONLStore) readJSONLFile(path, label string, handle func(line []byte) error) (validLines int, validBytes int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, 0, nil
		}
		return 0, 0, fmt.Errorf("store: open %s: %w", label, err)
	}

	reader := bufio.NewReaderSize(f, 64<<10)
	var offset int64
	var lastValidOffset int64
	lineNum := 0
	needsTruncate := false
	needsTrailingNewline := false

	for {
		rawLine, readErr := reader.ReadBytes('\n')
		if len(rawLine) > 0 {
			lineNum++
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) == 0 {
				offset += int64(len(rawLine))
				lastValidOffset = offset
			} else if handleErr := handle(trimmed); handleErr != nil {
				// Determine whether any non-whitespace data remains after this line.
				hasMore, remErr := readerHasNonWhitespace(reader)
				if remErr != nil {
					_ = f.Close()
					return 0, 0, fmt.Errorf("store: inspect trailing bytes of %s: %w", label, remErr)
				}
				if !hasMore {
					msg := fmt.Sprintf("%s: skipped crash-truncated last line %d: %v", label, lineNum, handleErr)
					s.warnings = append(s.warnings, msg)
					s.truncatedSkipped++
					s.opts.Logger.Warn(msg)
					needsTruncate = true
					break
				}
				_ = f.Close()
				return 0, 0, fmt.Errorf("store: %s line %d: %w", label, lineNum, handleErr)
			} else {
				validLines++
				offset += int64(len(rawLine))
				lastValidOffset = offset
				if rawLine[len(rawLine)-1] != '\n' {
					needsTrailingNewline = true
				}
			}
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			_ = f.Close()
			return 0, 0, fmt.Errorf("store: read %s: %w", label, readErr)
		}
	}

	if err := f.Close(); err != nil {
		return 0, 0, fmt.Errorf("store: close %s: %w", label, err)
	}

	if needsTruncate {
		if err := os.Truncate(path, lastValidOffset); err != nil {
			return 0, 0, fmt.Errorf("store: truncate corrupt tail of %s: %w", label, err)
		}
	} else if needsTrailingNewline {
		af, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return 0, 0, fmt.Errorf("store: repair trailing newline of %s: %w", label, err)
		}
		_, wErr := af.Write([]byte{'\n'})
		cErr := af.Close()
		if wErr != nil {
			return 0, 0, fmt.Errorf("store: append trailing newline to %s: %w", label, wErr)
		}
		if cErr != nil {
			return 0, 0, fmt.Errorf("store: close repaired %s: %w", label, cErr)
		}
		lastValidOffset++
	}

	return validLines, lastValidOffset, nil
}

func readerHasNonWhitespace(r *bufio.Reader) (bool, error) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 && len(bytes.TrimSpace(buf[:n])) > 0 {
			return true, nil
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, err
		}
	}
}

// SaveJob persists a JobRecord atomically to runs.jsonl, omitting decimal_preview (RF-BE-05, Q15)
// and rotating runs.jsonl when size or entry thresholds are exceeded (Q09).
func (s *JSONLStore) SaveJob(job config.JobRecord) error {
	if !IsValidFileID(job.ID) {
		return fmt.Errorf("%w: %q", ErrInvalidJobID, job.ID)
	}

	clean := cloneJobRecord(job)
	stripDecimalPreview(&clean)
	if clean.CreatedAt == "" {
		clean.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}

	payload, err := json.Marshal(clean)
	if err != nil {
		return fmt.Errorf("store: marshal job %q: %w", clean.ID, err)
	}
	payload = append(payload, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrStoreClosed
	}

	if err := s.appendJobLineLocked(clean, payload); err != nil {
		return err
	}
	return nil
}

func (s *JSONLStore) appendJobLineLocked(clean config.JobRecord, payload []byte) error {
	n, err := s.runsFile.Write(payload)
	if err != nil {
		return fmt.Errorf("store: write %s: %w", runsFilename, err)
	}
	if err := s.runsFile.Sync(); err != nil {
		return fmt.Errorf("store: sync %s: %w", runsFilename, err)
	}

	s.jobs[clean.ID] = clean
	s.runsFileBytes += int64(n)
	s.runsEntryCount++

	if s.runsFileBytes > s.opts.RotationMaxBytes || s.runsEntryCount > s.opts.RotationMaxEntries {
		if err := s.rotateRunsLocked(); err != nil {
			return err
		}
	}
	return nil
}

func (s *JSONLStore) rotateRunsLocked() error {
	runsPath := filepath.Join(s.dataDir, runsFilename)
	if s.runsFile != nil {
		if err := s.runsFile.Close(); err != nil {
			return fmt.Errorf("store: close %s before rotation: %w", runsFilename, err)
		}
		s.runsFile = nil
	}

	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	bakPath := filepath.Join(s.dataDir, fmt.Sprintf("runs-%s.jsonl.bak", stamp))
	for suffix := 1; ; suffix++ {
		if _, err := os.Stat(bakPath); errors.Is(err, os.ErrNotExist) {
			break
		}
		bakPath = filepath.Join(s.dataDir, fmt.Sprintf("runs-%s-%d.jsonl.bak", stamp, suffix))
	}

	if err := os.Rename(runsPath, bakPath); err != nil {
		// Reopen runs.jsonl before returning so the store stays usable.
		if rf, openErr := os.OpenFile(runsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); openErr == nil {
			s.runsFile = rf
		}
		return fmt.Errorf("store: rotate %s to %s: %w", runsFilename, filepath.Base(bakPath), err)
	}

	rf, err := os.OpenFile(runsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("store: reopen fresh %s after rotation: %w", runsFilename, err)
	}

	msg := fmt.Sprintf("runs.jsonl rotated to %s (size=%d bytes, entries=%d)", filepath.Base(bakPath), s.runsFileBytes, s.runsEntryCount)
	s.warnings = append(s.warnings, msg)
	s.opts.Logger.Warn(msg)

	s.runsFile = rf
	s.runsFileBytes = 0
	s.runsEntryCount = 0
	s.rotated = true
	s.hasRotatedArchive = true
	return nil
}

// GetJob returns a defensive copy of the latest JobRecord with the given id.
func (s *JSONLStore) GetJob(id string) (config.JobRecord, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return config.JobRecord{}, false, ErrStoreClosed
	}
	rec, ok := s.jobs[id]
	if !ok {
		return config.JobRecord{}, false, nil
	}
	return cloneJobRecord(rec), true, nil
}

// ListRecent returns up to limit most recent jobs ordered newest-first by UUIDv7 ID.
func (s *JSONLStore) ListRecent(limit int) ([]config.JobRecord, error) {
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	if limit > MaxHistoryLimit {
		limit = MaxHistoryLimit
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return nil, ErrStoreClosed
	}

	ids := s.sortedJobIDsDescLocked()
	if len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]config.JobRecord, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneJobRecord(s.jobs[id]))
	}
	return out, nil
}

// QueryHistory filters and paginates jobs using UUIDv7 cursor pagination (FR-HIST-01, Q20).
func (s *JSONLStore) QueryHistory(filter HistoryFilter) (HistoryPage, error) {
	parsed, err := parseHistoryFilter(filter)
	if err != nil {
		return HistoryPage{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return HistoryPage{}, ErrStoreClosed
	}

	ids := s.sortedJobIDsDescLocked()
	matched := make([]config.JobRecord, 0, len(ids))
	for _, id := range ids {
		job := s.jobs[id]
		if matchesHistoryFilter(job, parsed) {
			matched = append(matched, job)
		}
	}

	total := len(matched)
	start := 0
	if parsed.cursor != "" {
		// matched is strictly descending by UUIDv7 ID; advance to first item with ID < cursor.
		for start < len(matched) && !(matched[start].ID < parsed.cursor) {
			start++
		}
	}

	remaining := matched[start:]
	nextCursor := ""
	if len(remaining) > parsed.limit {
		remaining = remaining[:parsed.limit]
		nextCursor = remaining[len(remaining)-1].ID
	}

	items := make([]config.JobRecord, 0, len(remaining))
	for _, job := range remaining {
		items = append(items, cloneJobRecord(job))
	}

	return HistoryPage{
		Items:      items,
		Total:      total,
		NextCursor: nextCursor,
	}, nil
}

type parsedHistoryFilter struct {
	kind      string
	target    string
	status    string
	hasMinN   bool
	minN      uint64
	hasMaxN   bool
	maxN      uint64
	hasFrom   bool
	from      time.Time
	hasTo     bool
	to        time.Time
	cursor    string
	colabOnly bool
	limit     int
}

func parseHistoryFilter(f HistoryFilter) (parsedHistoryFilter, error) {
	out := parsedHistoryFilter{
		kind:      strings.TrimSpace(f.Kind),
		target:    strings.TrimSpace(f.Target),
		status:    strings.TrimSpace(f.Status),
		cursor:    strings.TrimSpace(f.Cursor),
		colabOnly: f.ColabOnly,
		limit:     f.Limit,
	}

	if out.limit == 0 {
		out.limit = DefaultHistoryLimit
	}
	if out.limit < 0 || out.limit > MaxHistoryLimit {
		return parsedHistoryFilter{}, fmt.Errorf("%w: limit must be in [1, %d], got %d", ErrInvalidFilter, MaxHistoryLimit, f.Limit)
	}

	if s := strings.TrimSpace(f.MinN); s != "" {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return parsedHistoryFilter{}, fmt.Errorf("%w: invalid min_n %q", ErrInvalidFilter, s)
		}
		out.hasMinN = true
		out.minN = v
	}
	if s := strings.TrimSpace(f.MaxN); s != "" {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return parsedHistoryFilter{}, fmt.Errorf("%w: invalid max_n %q", ErrInvalidFilter, s)
		}
		out.hasMaxN = true
		out.maxN = v
	}
	if out.hasMinN && out.hasMaxN && out.minN > out.maxN {
		return parsedHistoryFilter{}, fmt.Errorf("%w: min_n (%d) > max_n (%d)", ErrInvalidFilter, out.minN, out.maxN)
	}

	if s := strings.TrimSpace(f.From); s != "" {
		t, err := parseFilterTime(s, false)
		if err != nil {
			return parsedHistoryFilter{}, fmt.Errorf("%w: invalid from %q", ErrInvalidFilter, s)
		}
		out.hasFrom = true
		out.from = t
	}
	if s := strings.TrimSpace(f.To); s != "" {
		t, err := parseFilterTime(s, true)
		if err != nil {
			return parsedHistoryFilter{}, fmt.Errorf("%w: invalid to %q", ErrInvalidFilter, s)
		}
		out.hasTo = true
		out.to = t
	}
	if out.hasFrom && out.hasTo && out.from.After(out.to) {
		return parsedHistoryFilter{}, fmt.Errorf("%w: from (%s) is after to (%s)", ErrInvalidFilter, f.From, f.To)
	}

	return out, nil
}

func parseFilterTime(raw string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC(), nil
	}
	if d, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			return d.UTC().Add(24*time.Hour - time.Nanosecond), nil
		}
		return d.UTC(), nil
	}
	return time.Time{}, errors.New("expected RFC3339 or YYYY-MM-DD")
}

func matchesHistoryFilter(job config.JobRecord, f parsedHistoryFilter) bool {
	if f.kind != "" && job.Kind != f.kind {
		return false
	}
	if f.status != "" && job.State != f.status {
		return false
	}
	if f.colabOnly && !isColabJob(job) {
		return false
	}
	if f.target != "" && !jobHasTarget(job, f.target) {
		return false
	}
	if f.hasMinN || f.hasMaxN {
		n, ok := extractJobN(job)
		if !ok {
			return false
		}
		if f.hasMinN && n < f.minN {
			return false
		}
		if f.hasMaxN && n > f.maxN {
			return false
		}
	}
	if f.hasFrom || f.hasTo {
		createdAt, ok := parseJobTimestamp(job.CreatedAt)
		if !ok {
			return false
		}
		if f.hasFrom && createdAt.Before(f.from) {
			return false
		}
		if f.hasTo && createdAt.After(f.to) {
			return false
		}
	}
	return true
}

// AppendJobLog appends a single bounded log entry to logs/{job_id}.jsonl (<= 4096 lines and <= 2 MiB per target).
func (s *JSONLStore) AppendJobLog(jobID string, entry LogEntry) error {
	if !IsValidFileID(jobID) {
		return fmt.Errorf("%w: %q", ErrInvalidJobID, jobID)
	}
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}

	payload, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("store: marshal log entry: %w", err)
	}
	payload = append(payload, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrStoreClosed
	}

	fileName := jobID + ".jsonl"
	targetMap, ok := s.logStats[jobID]
	if !ok {
		targetMap = s.scanLogBudgetLocked(s.logsRoot, fileName)
		s.logStats[jobID] = targetMap
	}

	budget := targetMap[entry.TargetID]
	if budget.lines >= MaxJobLogLinesPerTarget || budget.bytes+int64(len(payload)) > MaxJobLogBytesPerTarget {
		return nil
	}

	f, err := s.getOrOpenLogFileLocked(jobID, fileName)
	if err != nil {
		return err
	}
	n, writeErr := f.Write(payload)
	if writeErr != nil {
		return fmt.Errorf("store: write log file %q: %w", fileName, writeErr)
	}

	budget.lines++
	budget.bytes += int64(n)
	targetMap[entry.TargetID] = budget
	return nil
}

func (s *JSONLStore) getOrOpenLogFileLocked(jobID, fileName string) (*os.File, error) {
	if f, ok := s.openLogs[jobID]; ok {
		return f, nil
	}

	if info, err := s.logsRoot.Lstat(fileName); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			return nil, fmt.Errorf("%w: refusing non-regular log file %q", ErrInvalidJobID, fileName)
		}
	}

	if len(s.openLogOrder) >= maxOpenLogFiles {
		evictID := s.openLogOrder[0]
		s.openLogOrder = s.openLogOrder[1:]
		if old, ok := s.openLogs[evictID]; ok {
			_ = old.Close()
			delete(s.openLogs, evictID)
		}
	}

	f, err := s.logsRoot.OpenFile(fileName, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: open log file %q: %w", fileName, err)
	}
	s.openLogs[jobID] = f
	s.openLogOrder = append(s.openLogOrder, jobID)
	return f, nil
}

func (s *JSONLStore) closeAllOpenLogsLocked() []error {
	var errs []error
	for id, f := range s.openLogs {
		if err := f.Close(); err != nil {
			errs = append(errs, err)
		}
		delete(s.openLogs, id)
	}
	s.openLogOrder = s.openLogOrder[:0]
	return errs
}

func (s *JSONLStore) scanLogBudgetLocked(root *os.Root, fileName string) map[runner.TargetID]logBudget {
	stats := make(map[runner.TargetID]logBudget)
	f, err := root.Open(fileName)
	if err != nil {
		return stats
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, 32<<10)
	for {
		rawLine, readErr := reader.ReadBytes('\n')
		if len(rawLine) > 0 {
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				var entry LogEntry
				if json.Unmarshal(trimmed, &entry) == nil {
					b := stats[entry.TargetID]
					b.lines++
					b.bytes += int64(len(rawLine))
					stats[entry.TargetID] = b
				}
			}
		}
		if readErr != nil {
			break
		}
	}
	return stats
}

// ReadJobLogs reads persisted log entries from logs/{job_id}.jsonl, tolerating a crash-truncated final line.
func (s *JSONLStore) ReadJobLogs(jobID string) ([]LogEntry, error) {
	if !IsValidFileID(jobID) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidJobID, jobID)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return nil, ErrStoreClosed
	}

	fileName := jobID + ".jsonl"
	if info, err := s.logsRoot.Lstat(fileName); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []LogEntry{}, nil
		}
		return nil, fmt.Errorf("store: stat log file %q: %w", fileName, err)
	} else if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
		return nil, fmt.Errorf("%w: refusing non-regular log file %q", ErrInvalidJobID, fileName)
	}

	f, err := s.logsRoot.Open(fileName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []LogEntry{}, nil
		}
		return nil, fmt.Errorf("store: open log file %q: %w", fileName, err)
	}
	defer f.Close()

	out := []LogEntry{}
	reader := bufio.NewReaderSize(f, 32<<10)
	lineNum := 0
	for {
		rawLine, readErr := reader.ReadBytes('\n')
		if len(rawLine) > 0 {
			lineNum++
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				var entry LogEntry
				if unmarshalErr := json.Unmarshal(trimmed, &entry); unmarshalErr != nil {
					hasMore, remErr := readerHasNonWhitespace(reader)
					if remErr != nil {
						return nil, fmt.Errorf("store: inspect log %q: %w", fileName, remErr)
					}
					if !hasMore {
						break
					}
					return nil, fmt.Errorf("store: log %q line %d: %w", fileName, lineNum, unmarshalErr)
				}
				out = append(out, entry)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, fmt.Errorf("store: read log %q: %w", fileName, readErr)
		}
	}
	return out, nil
}

// SaveCampaign appends a BenchmarkCampaignResult atomically to campaigns.jsonl.
func (s *JSONLStore) SaveCampaign(campaign config.BenchmarkCampaignResult) error {
	if !IsValidFileID(campaign.JobID) {
		return fmt.Errorf("%w: %q", ErrInvalidJobID, campaign.JobID)
	}

	clean := cloneCampaign(campaign)
	payload, err := json.Marshal(clean)
	if err != nil {
		return fmt.Errorf("store: marshal campaign %q: %w", clean.JobID, err)
	}
	payload = append(payload, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrStoreClosed
	}

	if _, err := s.campaignsFile.Write(payload); err != nil {
		return fmt.Errorf("store: write %s: %w", campaignsFilename, err)
	}
	if err := s.campaignsFile.Sync(); err != nil {
		return fmt.Errorf("store: sync %s: %w", campaignsFilename, err)
	}

	s.campaigns[clean.JobID] = clean
	return nil
}

// ListCampaigns returns up to limit recent benchmark campaigns ordered newest-first by JobID.
func (s *JSONLStore) ListCampaigns(limit int) ([]config.BenchmarkCampaignResult, error) {
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	if limit > MaxHistoryLimit {
		limit = MaxHistoryLimit
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return nil, ErrStoreClosed
	}

	ids := make([]string, 0, len(s.campaigns))
	for id := range s.campaigns {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		return strings.Compare(b, a)
	})
	if len(ids) > limit {
		ids = ids[:limit]
	}

	out := make([]config.BenchmarkCampaignResult, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneCampaign(s.campaigns[id]))
	}
	return out, nil
}

type canonicalScale struct {
	label string
	nStr  string
	n     uint64
}

var canonicalScales = []canonicalScale{
	{label: "1M", nStr: "1000000", n: 1_000_000},
	{label: "10M", nStr: "10000000", n: 10_000_000},
	{label: "100M", nStr: "100000000", n: 100_000_000},
	{label: "1B", nStr: "1000000000", n: 1_000_000_000},
	{label: "10B", nStr: "10000000000", n: 10_000_000_000},
	{label: "50B", nStr: "50000000000", n: 50_000_000_000},
	{label: "100B", nStr: "100000000000", n: 100_000_000_000},
}

func scaleForN(n uint64) (canonicalScale, bool) {
	for _, sc := range canonicalScales {
		if sc.n == n {
			return sc, true
		}
	}
	return canonicalScale{}, false
}

// Records aggregates the fastest valid local run per canonical scale (1M, 10M, 100M, 1B, 10B, 50B, 100B; FR-ENV-07).
func (s *JSONLStore) Records() ([]RecordEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return nil, ErrStoreClosed
	}

	type candidate struct {
		entry        RecordEntry
		hasComputeMS bool
	}

	best := make(map[string]candidate, len(canonicalScales))

	consider := func(scale canonicalScale, target runner.TargetID, computeMS *float64, wallMS float64, jobID, recordedAt string) {
		if config.IsColabTarget(target) || target == "" {
			return
		}
		hasCompute := computeMS != nil && *computeMS >= 0
		cmpVal := wallMS
		if hasCompute {
			cmpVal = *computeMS
		}
		if cmpVal < 0 {
			return
		}

		cur, exists := best[scale.label]
		better := !exists
		if exists {
			switch {
			case hasCompute && !cur.hasComputeMS:
				better = true
			case !hasCompute && cur.hasComputeMS:
				better = false
			case hasCompute && cur.hasComputeMS:
				better = cmpVal < cur.entry.ComputeMS || (cmpVal == cur.entry.ComputeMS && wallMS < cur.entry.WallMS)
			default:
				better = wallMS < cur.entry.WallMS
			}
		}
		if better {
			recCompute := 0.0
			if hasCompute {
				recCompute = *computeMS
			}
			best[scale.label] = candidate{
				hasComputeMS: hasCompute,
				entry: RecordEntry{
					Scale:      scale.label,
					N:          scale.nStr,
					BestTarget: target,
					ComputeMS:  recCompute,
					WallMS:     wallMS,
					JobID:      jobID,
					RecordedAt: recordedAt,
				},
			}
		}
	}

	for _, job := range s.jobs {
		if job.State == config.JobStateVerifyFailed {
			continue
		}
		if job.Parity != nil && job.Parity.Evaluated && !job.Parity.Unanimous {
			continue
		}
		if isListModeJob(job) {
			continue
		}
		n, ok := extractJobN(job)
		if !ok {
			continue
		}
		sc, ok := scaleForN(n)
		if !ok {
			continue
		}
		recordedAt := job.FinishedAt
		if recordedAt == "" {
			recordedAt = job.CreatedAt
		}
		for _, res := range job.Results {
			if res.Status != config.JobStateSucceeded || res.ComputeMSIncludesIO {
				continue
			}
			consider(sc, res.TargetID, res.ComputeMS, res.WallMS, job.ID, recordedAt)
		}
	}

	for _, camp := range s.campaigns {
		recordedAt := ""
		if job, ok := s.jobs[camp.JobID]; ok {
			recordedAt = job.FinishedAt
			if recordedAt == "" {
				recordedAt = job.CreatedAt
			}
		}
		for _, scaleRes := range camp.Scales {
			n, err := strconv.ParseUint(scaleRes.N, 10, 64)
			if err != nil {
				continue
			}
			sc, ok := scaleForN(n)
			if !ok {
				continue
			}
			for _, entry := range scaleRes.Entries {
				if entry.ComputeMSIncludesIO {
					continue
				}
				var computePtr *float64
				if entry.ComputeMS != nil {
					v := entry.ComputeMS.Min
					computePtr = &v
				}
				consider(sc, entry.TargetID, computePtr, entry.WallMS.Min, camp.JobID, recordedAt)
			}
		}
	}

	out := make([]RecordEntry, 0, len(best))
	for _, sc := range canonicalScales {
		if c, ok := best[sc.label]; ok {
			out = append(out, c.entry)
		}
	}
	return out, nil
}

// CumulatedCUDelta sums TotalCUDelta across jobs recorded at or after since (or all jobs when since is zero).
func (s *JSONLStore) CumulatedCUDelta(since time.Time) (float64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return 0, ErrStoreClosed
	}

	var sum float64
	for _, job := range s.jobs {
		if job.TotalCUDelta == 0 {
			continue
		}
		if !since.IsZero() {
			ts, ok := parseJobTimestamp(job.FinishedAt)
			if !ok {
				ts, ok = parseJobTimestamp(job.CreatedAt)
			}
			if !ok || ts.Before(since) {
				continue
			}
		}
		sum += job.TotalCUDelta
	}
	return sum, nil
}

// ReconcileInterrupted marks all non-terminal jobs as failed with ERR_SERVER_RESTARTED (RF-BE-05, Q25).
func (s *JSONLStore) ReconcileInterrupted() (reconciled int, hadColab bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, false, ErrStoreClosed
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	ids := s.sortedJobIDsAscLocked()

	for _, id := range ids {
		job := s.jobs[id]
		if config.IsTerminalJobState(job.State) {
			continue
		}

		if isColabJob(job) {
			hadColab = true
		}

		updated := cloneJobRecord(job)
		updated.State = config.JobStateFailed
		if updated.FinishedAt == "" {
			updated.FinishedAt = now
		}

		markedAny := false
		for i := range updated.Results {
			if !config.IsTerminalJobState(updated.Results[i].Status) && updated.Results[i].Status != "skipped" {
				updated.Results[i].Status = config.JobStateFailed
				updated.Results[i].ErrorCode = config.ErrServerRestarted
				if updated.Results[i].ErrorMessage == "" {
					updated.Results[i].ErrorMessage = "server restarted before job completion"
				}
				markedAny = true
			}
		}

		if !markedAny {
			reqTargets := extractRequestTargets(updated.Request)
			if len(reqTargets) > 0 && len(updated.Results) == 0 {
				for _, tid := range reqTargets {
					updated.Results = append(updated.Results, config.TargetExecutionResult{
						TargetID:     tid,
						Status:       config.JobStateFailed,
						ErrorCode:    config.ErrServerRestarted,
						ErrorMessage: "server restarted before job completion",
					})
				}
			} else {
				updated.Results = append(updated.Results, config.TargetExecutionResult{
					Status:       config.JobStateFailed,
					ErrorCode:    config.ErrServerRestarted,
					ErrorMessage: "server restarted before job completion",
				})
			}
		}

		stripDecimalPreview(&updated)
		payload, marshalErr := json.Marshal(updated)
		if marshalErr != nil {
			return reconciled, hadColab, fmt.Errorf("store: marshal reconciled job %q: %w", updated.ID, marshalErr)
		}
		payload = append(payload, '\n')

		if writeErr := s.appendJobLineLocked(updated, payload); writeErr != nil {
			return reconciled, hadColab, writeErr
		}
		reconciled++
	}

	return reconciled, hadColab, nil
}

// StorageUsage computes disk usage across .cockpit-data/ categories and reports rotation warning status.
func (s *JSONLStore) StorageUsage(quotaBytes int64) (StorageUsage, error) {
	if quotaBytes <= 0 {
		quotaBytes = config.DefaultDiskQuotaBytes
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return StorageUsage{}, ErrStoreClosed
	}

	categories := make(map[string]string, 6)
	buckets := make([]StorageBucket, 0, 6)
	var total uint64

	// Root JSONL files: runs.jsonl, rotated runs-*.jsonl.bak, campaigns.jsonl.
	var runsTotal uint64
	runsFiles := 0
	if entries, err := os.ReadDir(s.dataDir); err == nil {
		for _, ent := range entries {
			name := ent.Name()
			if name == runsFilename || name == campaignsFilename ||
				(strings.HasPrefix(name, "runs-") && strings.HasSuffix(name, ".jsonl.bak")) {
				info, lerr := os.Lstat(filepath.Join(s.dataDir, name))
				if lerr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
				if info.Size() > 0 {
					runsTotal += uint64(info.Size())
				}
				runsFiles++
			}
		}
	}
	categories["runs.jsonl"] = config.FormatUint64Decimal(runsTotal)
	buckets = append(buckets, StorageBucket{
		Name:      "runs.jsonl",
		Bytes:     config.FormatUint64Decimal(runsTotal),
		FileCount: runsFiles,
	})
	total += runsTotal

	for _, dirName := range []string{"logs", "reports", "exports", "profiles", "tmp"} {
		dirBytes, fileCount := measureConfinedDir(filepath.Join(s.dataDir, dirName))
		formatted := config.FormatUint64Decimal(dirBytes)
		categories[dirName] = formatted
		buckets = append(buckets, StorageBucket{
			Name:      dirName,
			Bytes:     formatted,
			FileCount: fileCount,
		})
		total += dirBytes
	}

	rotationWarning := s.rotated ||
		s.hasRotatedArchive ||
		s.runsFileBytes > s.opts.RotationMaxBytes ||
		s.runsEntryCount > s.opts.RotationMaxEntries

	return StorageUsage{
		TotalBytes:      config.FormatUint64Decimal(total),
		QuotaBytes:      config.FormatUint64Decimal(uint64(quotaBytes)),
		RotationWarning: rotationWarning,
		Categories:      categories,
		Buckets:         buckets,
	}, nil
}

func measureConfinedDir(dirPath string) (uint64, int) {
	root, err := os.OpenRoot(dirPath)
	if err != nil {
		return 0, 0
	}
	defer root.Close()

	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return 0, 0
	}

	var total uint64
	count := 0
	for _, ent := range entries {
		name := ent.Name()
		if !IsValidFileID(name) {
			continue
		}
		info, lerr := root.Lstat(name)
		if lerr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if info.Size() > 0 {
			total += uint64(info.Size())
		}
		count++
	}
	return total, count
}

// Purge deletes confined files within an allowed scope ("exports", "profiles", "logs", "reports")
// using os.Root with strict file ID validation and symlink rejection (SEC-FS-01, FR-HIST-04).
func (s *JSONLStore) Purge(req PurgeRequest) (deletedFiles int, freedBytes int64, err error) {
	switch req.Scope {
	case "exports", "profiles", "logs", "reports":
	default:
		return 0, 0, fmt.Errorf("%w: unsupported scope %q", ErrInvalidPurgeScope, req.Scope)
	}
	if req.OlderThanDays < 0 {
		return 0, 0, fmt.Errorf("%w: older_than_days must be >= 0, got %d", ErrInvalidPurgeScope, req.OlderThanDays)
	}
	for _, id := range req.FileIDs {
		if !IsValidFileID(id) {
			return 0, 0, fmt.Errorf("%w: invalid file_id %q", ErrInvalidPurgeScope, id)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, 0, ErrStoreClosed
	}

	if req.Scope == "logs" {
		// Release cached log file descriptors before removing files (required on Windows NTFS).
		_ = s.closeAllOpenLogsLocked()
	}

	deleted, freed, removedNames, err := purgeDirConfined(filepath.Join(s.dataDir, req.Scope), req.OlderThanDays, req.FileIDs)
	if err != nil {
		return deleted, freed, err
	}

	if req.Scope == "logs" {
		for _, name := range removedNames {
			jobID := strings.TrimSuffix(name, ".jsonl")
			delete(s.logStats, jobID)
		}
	}
	return deleted, freed, nil
}

// PurgeTmp deletes all regular files in .cockpit-data/tmp/ safely via os.Root (used on startup, Q25).
func (s *JSONLStore) PurgeTmp() (deletedFiles int, freedBytes int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, 0, ErrStoreClosed
	}

	deleted, freed, _, err := purgeDirConfined(filepath.Join(s.dataDir, "tmp"), 0, nil)
	return deleted, freed, err
}

func purgeDirConfined(dirPath string, olderThanDays int, fileIDs []string) (deleted int, freed int64, removedNames []string, err error) {
	root, err := os.OpenRoot(dirPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, 0, nil, nil
		}
		return 0, 0, nil, fmt.Errorf("store: open purge directory: %w", err)
	}
	defer root.Close()

	var cutoff time.Time
	if olderThanDays > 0 {
		cutoff = time.Now().AddDate(0, 0, -olderThanDays)
	}

	candidates := fileIDs
	explicit := len(fileIDs) > 0
	if !explicit {
		entries, readErr := os.ReadDir(dirPath)
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				return 0, 0, nil, nil
			}
			return 0, 0, nil, fmt.Errorf("store: list purge directory: %w", readErr)
		}
		candidates = make([]string, 0, len(entries))
		for _, ent := range entries {
			if IsValidFileID(ent.Name()) {
				candidates = append(candidates, ent.Name())
			}
		}
	}

	for _, name := range candidates {
		info, lerr := root.Lstat(name)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) {
				continue
			}
			return deleted, freed, removedNames, fmt.Errorf("store: lstat %q: %w", name, lerr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if explicit {
				return deleted, freed, removedNames, fmt.Errorf("%w: refusing symlink %q", ErrInvalidPurgeScope, name)
			}
			continue
		}
		if info.IsDir() {
			if explicit {
				return deleted, freed, removedNames, fmt.Errorf("%w: refusing directory %q", ErrInvalidPurgeScope, name)
			}
			continue
		}
		if !cutoff.IsZero() && !info.ModTime().Before(cutoff) {
			continue
		}
		if rmErr := root.Remove(name); rmErr != nil {
			if errors.Is(rmErr, os.ErrNotExist) {
				continue
			}
			return deleted, freed, removedNames, fmt.Errorf("store: remove %q: %w", name, rmErr)
		}
		deleted++
		freed += info.Size()
		removedNames = append(removedNames, name)
	}
	return deleted, freed, removedNames, nil
}

// Close flushes and closes underlying file handles. Subsequent calls are no-ops.
func (s *JSONLStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	var errs []error
	errs = append(errs, s.closeAllOpenLogsLocked()...)
	if s.logsRoot != nil {
		if err := s.logsRoot.Close(); err != nil {
			errs = append(errs, err)
		}
		s.logsRoot = nil
	}
	if s.runsFile != nil {
		if err := s.runsFile.Close(); err != nil {
			errs = append(errs, err)
		}
		s.runsFile = nil
	}
	if s.campaignsFile != nil {
		if err := s.campaignsFile.Close(); err != nil {
			errs = append(errs, err)
		}
		s.campaignsFile = nil
	}
	return errors.Join(errs...)
}

func (s *JSONLStore) sortedJobIDsDescLocked() []string {
	ids := make([]string, 0, len(s.jobs))
	for id := range s.jobs {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		return strings.Compare(b, a)
	})
	return ids
}

func (s *JSONLStore) sortedJobIDsAscLocked() []string {
	ids := make([]string, 0, len(s.jobs))
	for id := range s.jobs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func stripDecimalPreview(job *config.JobRecord) {
	for i := range job.Results {
		job.Results[i].DecimalPreview = ""
	}
}

func cloneJobRecord(job config.JobRecord) config.JobRecord {
	cp := job
	if job.Results != nil {
		cp.Results = make([]config.TargetExecutionResult, len(job.Results))
		for i, r := range job.Results {
			rc := r
			if r.ComputeMS != nil {
				v := *r.ComputeMS
				rc.ComputeMS = &v
			}
			if r.VerifyMS != nil {
				v := *r.VerifyMS
				rc.VerifyMS = &v
			}
			if r.MaxROE != nil {
				v := *r.MaxROE
				rc.MaxROE = &v
			}
			if r.FirstFramePreview != nil {
				fp := *r.FirstFramePreview
				rc.FirstFramePreview = &fp
			}
			if r.LastFramePreview != nil {
				lp := *r.LastFramePreview
				rc.LastFramePreview = &lp
			}
			if r.Proof != nil {
				pr := *r.Proof
				if r.Proof.CassiniOK != nil {
					v := *r.Proof.CassiniOK
					pr.CassiniOK = &v
				}
				if r.Proof.DoublingOK != nil {
					v := *r.Proof.DoublingOK
					pr.DoublingOK = &v
				}
				if r.Proof.FibCPUCrossCheck != nil {
					v := *r.Proof.FibCPUCrossCheck
					pr.FibCPUCrossCheck = &v
				}
				rc.Proof = &pr
			}
			if r.ProfileFiles != nil {
				pf := *r.ProfileFiles
				rc.ProfileFiles = &pf
			}
			rc.IndicatorsO1 = config.CloneIndicatorsO1(r.IndicatorsO1)
			if r.SuggestedActions != nil {
				rc.SuggestedActions = slices.Clone(r.SuggestedActions)
			}
			cp.Results[i] = rc
		}
	}
	cp.EnvProvenance = config.CloneEnvProvenance(job.EnvProvenance)
	if job.ExtraResult != nil {
		cp.ExtraResult = slices.Clone(job.ExtraResult)
	}
	if job.Parity != nil {
		p := *job.Parity
		if job.Parity.DivergentGroups != nil {
			p.DivergentGroups = make([]config.DivergentGroup, len(job.Parity.DivergentGroups))
			for i, g := range job.Parity.DivergentGroups {
				p.DivergentGroups[i] = config.DivergentGroup{
					Value:   g.Value,
					Targets: slices.Clone(g.Targets),
				}
			}
		}
		cp.Parity = &p
	}
	return cp
}

func cloneCampaign(c config.BenchmarkCampaignResult) config.BenchmarkCampaignResult {
	cp := c
	cp.EnvProvenance = config.CloneEnvProvenance(c.EnvProvenance)
	if c.Scales != nil {
		cp.Scales = make([]config.BenchmarkScaleResult, len(c.Scales))
		for i, sc := range c.Scales {
			scCopy := sc
			if sc.Parity != nil {
				p := *sc.Parity
				if sc.Parity.DivergentGroups != nil {
					p.DivergentGroups = make([]config.DivergentGroup, len(sc.Parity.DivergentGroups))
					for k, g := range sc.Parity.DivergentGroups {
						p.DivergentGroups[k] = config.DivergentGroup{
							Value:   g.Value,
							Targets: slices.Clone(g.Targets),
						}
					}
				}
				scCopy.Parity = &p
			}
			if sc.Entries != nil {
				scCopy.Entries = make([]config.BenchmarkEntryResult, len(sc.Entries))
				for j, e := range sc.Entries {
					ec := e
					if e.ComputeMS != nil {
						v := *e.ComputeMS
						ec.ComputeMS = &v
					}
					if e.PeakVRAMMiB != nil {
						v := *e.PeakVRAMMiB
						ec.PeakVRAMMiB = &v
					}
					scCopy.Entries[j] = ec
				}
			}
			cp.Scales[i] = scCopy
		}
	}
	return cp
}

func parseJobTimestamp(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func isColabJob(job config.JobRecord) bool {
	if job.TotalCUDelta > 0 {
		return true
	}
	for _, r := range job.Results {
		if config.IsColabTarget(r.TargetID) || r.CUDelta > 0 {
			return true
		}
	}
	for _, tid := range extractRequestTargets(job.Request) {
		if config.IsColabTarget(tid) {
			return true
		}
	}
	switch req := job.Request.(type) {
	case config.RunRequest:
		if (req.FibGPU != nil && req.FibGPU.Colab != nil) || (req.FibCPUGPU != nil && req.FibCPUGPU.Colab != nil) {
			return true
		}
	case *config.RunRequest:
		if req != nil && ((req.FibGPU != nil && req.FibGPU.Colab != nil) || (req.FibCPUGPU != nil && req.FibCPUGPU.Colab != nil)) {
			return true
		}
	case map[string]any:
		if fg, ok := req["fibgpu"].(map[string]any); ok {
			if colab, exists := fg["colab"]; exists && colab != nil {
				return true
			}
		}
		if fcg, ok := req["fibcpugpu"].(map[string]any); ok {
			if colab, exists := fcg["colab"]; exists && colab != nil {
				return true
			}
		}
	}
	return false
}

func jobHasTarget(job config.JobRecord, target string) bool {
	for _, r := range job.Results {
		if string(r.TargetID) == target {
			return true
		}
	}
	for _, tid := range extractRequestTargets(job.Request) {
		if string(tid) == target {
			return true
		}
	}
	return false
}

func extractRequestTargets(req any) []runner.TargetID {
	switch r := req.(type) {
	case config.RunRequest:
		return slices.Clone(r.Targets)
	case *config.RunRequest:
		if r == nil {
			return nil
		}
		return slices.Clone(r.Targets)
	case map[string]any:
		raw, ok := r["targets"]
		if !ok || raw == nil {
			return nil
		}
		switch list := raw.(type) {
		case []any:
			out := make([]runner.TargetID, 0, len(list))
			for _, item := range list {
				if s, ok := item.(string); ok && s != "" {
					out = append(out, runner.TargetID(s))
				}
			}
			return out
		case []string:
			out := make([]runner.TargetID, 0, len(list))
			for _, s := range list {
				if s != "" {
					out = append(out, runner.TargetID(s))
				}
			}
			return out
		case []runner.TargetID:
			return slices.Clone(list)
		}
	}
	return nil
}

func isListModeJob(job config.JobRecord) bool {
	switch r := job.Request.(type) {
	case config.RunRequest:
		return r.Mode == "list"
	case *config.RunRequest:
		return r != nil && r.Mode == "list"
	case map[string]any:
		if mode, ok := r["mode"].(string); ok {
			return mode == "list"
		}
	}
	return false
}

func extractJobN(job config.JobRecord) (uint64, bool) {
	switch r := job.Request.(type) {
	case config.RunRequest:
		if r.N != "" {
			if v, err := strconv.ParseUint(r.N, 10, 64); err == nil {
				return v, true
			}
		}
	case *config.RunRequest:
		if r != nil && r.N != "" {
			if v, err := strconv.ParseUint(r.N, 10, 64); err == nil {
				return v, true
			}
		}
	case map[string]any:
		if raw, ok := r["n"]; ok && raw != nil {
			switch v := raw.(type) {
			case string:
				if parsed, err := strconv.ParseUint(v, 10, 64); err == nil {
					return parsed, true
				}
			case json.Number:
				if parsed, err := strconv.ParseUint(v.String(), 10, 64); err == nil {
					return parsed, true
				}
			}
		}
	}
	for _, res := range job.Results {
		if res.FirstFramePreview != nil && res.FirstFramePreview.N != "" {
			if v, err := strconv.ParseUint(res.FirstFramePreview.N, 10, 64); err == nil {
				return v, true
			}
		}
	}
	return 0, false
}

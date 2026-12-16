package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
	_ "modernc.org/sqlite"
)

const (
	sqliteDBFilename   = "cockpit.db"
	sqliteLogBatchSize = 64
)

type pendingSQLiteLog struct {
	jobID    string
	targetID string
	stream   string
	line     string
	level    string
	ts       string
	byteLen  int64
}

// Compile-time check that *SQLiteStore implements Store.
var _ Store = (*SQLiteStore)(nil)

// SQLiteStore is a pure-Go (CGO-free, modernc.org/sqlite) WAL-mode persistence backend
// implementing 100% of store.Store (DashboardPRD.md §4.7, ADR-C05, Q09).
type SQLiteStore struct {
	mu          sync.RWMutex
	dataDir     string
	dbPath      string
	db          *sql.DB
	closed      bool
	logBudgets  map[string]logBudget
	pendingLogs []pendingSQLiteLog
}

// OpenSQLite opens (or initializes) a WAL-mode SQLiteStore.
// pathOrDir may be either a data directory (opening <dir>/cockpit.db) or an explicit
// .db/.sqlite/.sqlite3 file path (using its parent directory as dataDir).
func OpenSQLite(pathOrDir string) (*SQLiteStore, error) {
	trimmed := strings.TrimSpace(pathOrDir)
	if trimmed == "" {
		return nil, errors.New("store: sqlite path must not be empty")
	}

	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("store: resolve sqlite path %q: %w", trimmed, err)
	}

	var dataDir, dbPath string
	ext := strings.ToLower(filepath.Ext(absPath))
	if ext == ".db" || ext == ".sqlite" || ext == ".sqlite3" {
		dbPath = absPath
		dataDir = filepath.Dir(absPath)
	} else {
		dataDir = absPath
		dbPath = filepath.Join(absPath, sqliteDBFilename)
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: create sqlite dataDir %q: %w", dataDir, err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite %q: %w", dbPath, err)
	}
	// Single connection eliminates SQLITE_BUSY contention under concurrent writers and ensures clean WAL shutdown on Windows.
	db.SetMaxOpenConns(1)

	if err := initSQLiteSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &SQLiteStore{
		dataDir:    dataDir,
		dbPath:     dbPath,
		db:         db,
		logBudgets: make(map[string]logBudget),
	}, nil
}

func initSQLiteSchema(db *sql.DB) error {
	pragmas := []string{
		`PRAGMA journal_mode = WAL;`,
		`PRAGMA synchronous = NORMAL;`,
		`PRAGMA busy_timeout = 5000;`,
		`PRAGMA foreign_keys = ON;`,
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			return fmt.Errorf("store: sqlite pragma %q: %w", p, err)
		}
	}

	const ddl = `
CREATE TABLE IF NOT EXISTS meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS jobs (
	id             TEXT PRIMARY KEY,
	kind           TEXT NOT NULL,
	state          TEXT NOT NULL,
	created_at     TEXT NOT NULL,
	finished_at    TEXT NOT NULL DEFAULT '',
	has_n          INTEGER NOT NULL DEFAULT 0,
	n_padded       TEXT NOT NULL DEFAULT '',
	is_colab       INTEGER NOT NULL DEFAULT 0,
	total_cu_delta REAL NOT NULL DEFAULT 0,
	payload_json   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jobs_kind_id ON jobs(kind, id DESC);
CREATE INDEX IF NOT EXISTS idx_jobs_state_id ON jobs(state, id DESC);
CREATE INDEX IF NOT EXISTS idx_jobs_colab_id ON jobs(is_colab, id DESC);
CREATE INDEX IF NOT EXISTS idx_jobs_n_id ON jobs(has_n, n_padded, id DESC);

CREATE TABLE IF NOT EXISTS campaigns (
	job_id       TEXT PRIMARY KEY,
	payload_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS job_logs (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	job_id    TEXT NOT NULL,
	target_id TEXT NOT NULL,
	stream    TEXT NOT NULL,
	line      TEXT NOT NULL,
	level     TEXT NOT NULL,
	timestamp TEXT NOT NULL,
	byte_len  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_job_logs_job_seq ON job_logs(job_id, seq ASC);
CREATE INDEX IF NOT EXISTS idx_job_logs_job_target ON job_logs(job_id, target_id);

INSERT OR IGNORE INTO meta (key, value) VALUES ('schema_version', '1');
`
	if _, err := db.Exec(ddl); err != nil {
		return fmt.Errorf("store: init sqlite schema: %w", err)
	}
	return nil
}

// DBPath returns the absolute filesystem path of the SQLite database file.
func (s *SQLiteStore) DBPath() string {
	return s.dbPath
}

// DataDir returns the absolute filesystem path of the cockpit data directory.
func (s *SQLiteStore) DataDir() string {
	return s.dataDir
}

func formatUint64Padded20(v uint64) string {
	return fmt.Sprintf("%020d", v)
}

func prepareJobForSQLite(job config.JobRecord) (clean config.JobRecord, hasN int, nPadded string, isColab int, payload []byte, err error) {
	clean = cloneJobRecord(job)
	stripDecimalPreview(&clean)
	if clean.CreatedAt == "" {
		clean.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}

	if n, ok := extractJobN(clean); ok {
		hasN = 1
		nPadded = formatUint64Padded20(n)
	}
	if isColabJob(clean) {
		isColab = 1
	}

	payload, err = json.Marshal(clean)
	if err != nil {
		return config.JobRecord{}, 0, "", 0, nil, fmt.Errorf("store: marshal job %q: %w", clean.ID, err)
	}
	return clean, hasN, nPadded, isColab, payload, nil
}

// SaveJob upserts a JobRecord into SQLite, omitting decimal_preview (RF-BE-05, Q15).
func (s *SQLiteStore) SaveJob(job config.JobRecord) error {
	if !IsValidFileID(job.ID) {
		return fmt.Errorf("%w: %q", ErrInvalidJobID, job.ID)
	}

	clean, hasN, nPadded, isColab, payload, err := prepareJobForSQLite(job)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrStoreClosed
	}
	if config.IsTerminalJobState(clean.State) {
		if flushErr := s.flushPendingLogsLocked(); flushErr != nil {
			return flushErr
		}
	}

	_, err = s.db.Exec(
		`INSERT INTO jobs (id, kind, state, created_at, finished_at, has_n, n_padded, is_colab, total_cu_delta, payload_json)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
			kind = excluded.kind,
			state = excluded.state,
			created_at = excluded.created_at,
			finished_at = excluded.finished_at,
			has_n = excluded.has_n,
			n_padded = excluded.n_padded,
			is_colab = excluded.is_colab,
			total_cu_delta = excluded.total_cu_delta,
			payload_json = excluded.payload_json`,
		clean.ID, clean.Kind, clean.State, clean.CreatedAt, clean.FinishedAt,
		hasN, nPadded, isColab, clean.TotalCUDelta, string(payload),
	)
	if err != nil {
		return fmt.Errorf("store: sqlite save job %q: %w", clean.ID, err)
	}
	return nil
}

// GetJob retrieves a JobRecord by UUIDv7 ID.
func (s *SQLiteStore) GetJob(id string) (config.JobRecord, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return config.JobRecord{}, false, ErrStoreClosed
	}

	var raw string
	err := s.db.QueryRow(`SELECT payload_json FROM jobs WHERE id = ?`, id).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return config.JobRecord{}, false, nil
		}
		return config.JobRecord{}, false, fmt.Errorf("store: sqlite get job %q: %w", id, err)
	}

	var rec config.JobRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return config.JobRecord{}, false, fmt.Errorf("store: sqlite decode job %q: %w", id, err)
	}
	return rec, true, nil
}

// ListRecent returns up to limit most recent jobs ordered newest-first by UUIDv7 ID.
func (s *SQLiteStore) ListRecent(limit int) ([]config.JobRecord, error) {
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

	rows, err := s.db.Query(`SELECT payload_json FROM jobs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: sqlite list recent: %w", err)
	}
	defer rows.Close()

	out := make([]config.JobRecord, 0, limit)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("store: sqlite scan recent job: %w", err)
		}
		var rec config.JobRecord
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, fmt.Errorf("store: sqlite decode recent job: %w", err)
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: sqlite list recent rows: %w", err)
	}
	return out, nil
}

// QueryHistory filters and paginates jobs using UUIDv7 cursor pagination and exact uint64 N bounds.
func (s *SQLiteStore) QueryHistory(filter HistoryFilter) (HistoryPage, error) {
	parsed, err := parseHistoryFilter(filter)
	if err != nil {
		return HistoryPage{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return HistoryPage{}, ErrStoreClosed
	}

	var conds []string
	var args []any

	if parsed.kind != "" {
		conds = append(conds, "kind = ?")
		args = append(args, parsed.kind)
	}
	if parsed.status != "" {
		conds = append(conds, "state = ?")
		args = append(args, parsed.status)
	}
	if parsed.colabOnly {
		conds = append(conds, "is_colab = 1")
	}
	if parsed.hasMinN || parsed.hasMaxN {
		conds = append(conds, "has_n = 1")
		if parsed.hasMinN {
			conds = append(conds, "n_padded >= ?")
			args = append(args, formatUint64Padded20(parsed.minN))
		}
		if parsed.hasMaxN {
			conds = append(conds, "n_padded <= ?")
			args = append(args, formatUint64Padded20(parsed.maxN))
		}
	}

	query := "SELECT payload_json FROM jobs"
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY id DESC"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return HistoryPage{}, fmt.Errorf("store: sqlite query history: %w", err)
	}
	defer rows.Close()

	matched := make([]config.JobRecord, 0, parsed.limit)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return HistoryPage{}, fmt.Errorf("store: sqlite scan history: %w", err)
		}
		var rec config.JobRecord
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return HistoryPage{}, fmt.Errorf("store: sqlite decode history: %w", err)
		}
		if matchesHistoryFilter(rec, parsed) {
			matched = append(matched, rec)
		}
	}
	if err := rows.Err(); err != nil {
		return HistoryPage{}, fmt.Errorf("store: sqlite history rows: %w", err)
	}

	total := len(matched)
	start := 0
	if parsed.cursor != "" {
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

	items := make([]config.JobRecord, len(remaining))
	copy(items, remaining)

	return HistoryPage{
		Items:      items,
		Total:      total,
		NextCursor: nextCursor,
	}, nil
}

func sqliteLogBudgetKey(jobID string, targetID runner.TargetID) string {
	return jobID + "\x00" + string(targetID)
}

func (s *SQLiteStore) flushPendingLogsLocked() error {
	if len(s.pendingLogs) == 0 || s.db == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: sqlite begin log batch: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	stmt, err := tx.Prepare(
		`INSERT INTO job_logs (job_id, target_id, stream, line, level, timestamp, byte_len)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("store: sqlite prepare log batch: %w", err)
	}
	for _, row := range s.pendingLogs {
		if _, err := stmt.Exec(row.jobID, row.targetID, row.stream, row.line, row.level, row.ts, row.byteLen); err != nil {
			_ = stmt.Close()
			return fmt.Errorf("store: sqlite append log: %w", err)
		}
	}
	if err := stmt.Close(); err != nil {
		return fmt.Errorf("store: sqlite close log batch stmt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: sqlite commit log batch: %w", err)
	}
	committed = true
	clear(s.pendingLogs)
	s.pendingLogs = s.pendingLogs[:0]
	return nil
}

// AppendJobLog appends a bounded log entry to job_logs (<= 4096 lines and <= 2 MiB per target),
// tracking per-(job,target) budgets in memory and batching SQLite commits.
func (s *SQLiteStore) AppendJobLog(jobID string, entry LogEntry) error {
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
	byteLen := int64(len(payload) + 1)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrStoreClosed
	}

	key := sqliteLogBudgetKey(jobID, entry.TargetID)
	budget, ok := s.logBudgets[key]
	if !ok {
		if err := s.db.QueryRow(
			`SELECT COUNT(*), COALESCE(SUM(byte_len), 0) FROM job_logs WHERE job_id = ? AND target_id = ?`,
			jobID, string(entry.TargetID),
		).Scan(&budget.lines, &budget.bytes); err != nil {
			return fmt.Errorf("store: sqlite check log budget: %w", err)
		}
		s.logBudgets[key] = budget
	}
	if budget.lines >= MaxJobLogLinesPerTarget || budget.bytes+byteLen > MaxJobLogBytesPerTarget {
		return nil
	}

	budget.lines++
	budget.bytes += byteLen
	s.logBudgets[key] = budget
	s.pendingLogs = append(s.pendingLogs, pendingSQLiteLog{
		jobID:    jobID,
		targetID: string(entry.TargetID),
		stream:   entry.Stream,
		line:     entry.Line,
		level:    entry.Level,
		ts:       entry.Timestamp,
		byteLen:  byteLen,
	})
	if len(s.pendingLogs) >= sqliteLogBatchSize {
		return s.flushPendingLogsLocked()
	}
	return nil
}

// ReadJobLogs returns all persisted log entries for jobID in chronological insertion order.
func (s *SQLiteStore) ReadJobLogs(jobID string) ([]LogEntry, error) {
	if !IsValidFileID(jobID) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidJobID, jobID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, ErrStoreClosed
	}
	if err := s.flushPendingLogsLocked(); err != nil {
		return nil, err
	}

	rows, err := s.db.Query(
		`SELECT target_id, stream, line, level, timestamp FROM job_logs WHERE job_id = ? ORDER BY seq ASC`,
		jobID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: sqlite read logs %q: %w", jobID, err)
	}
	defer rows.Close()

	out := []LogEntry{}
	for rows.Next() {
		var targetID string
		var entry LogEntry
		if err := rows.Scan(&targetID, &entry.Stream, &entry.Line, &entry.Level, &entry.Timestamp); err != nil {
			return nil, fmt.Errorf("store: sqlite scan log: %w", err)
		}
		entry.TargetID = runner.TargetID(targetID)
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: sqlite log rows: %w", err)
	}
	return out, nil
}

// SaveCampaign upserts a BenchmarkCampaignResult into SQLite.
func (s *SQLiteStore) SaveCampaign(campaign config.BenchmarkCampaignResult) error {
	if !IsValidFileID(campaign.JobID) {
		return fmt.Errorf("%w: %q", ErrInvalidJobID, campaign.JobID)
	}

	clean := cloneCampaign(campaign)
	payload, err := json.Marshal(clean)
	if err != nil {
		return fmt.Errorf("store: marshal campaign %q: %w", clean.JobID, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrStoreClosed
	}

	_, err = s.db.Exec(
		`INSERT INTO campaigns (job_id, payload_json) VALUES (?, ?)
		 ON CONFLICT(job_id) DO UPDATE SET payload_json = excluded.payload_json`,
		clean.JobID, string(payload),
	)
	if err != nil {
		return fmt.Errorf("store: sqlite save campaign %q: %w", clean.JobID, err)
	}
	return nil
}

// ListCampaigns returns up to limit recent benchmark campaigns ordered newest-first by JobID.
func (s *SQLiteStore) ListCampaigns(limit int) ([]config.BenchmarkCampaignResult, error) {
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

	rows, err := s.db.Query(`SELECT payload_json FROM campaigns ORDER BY job_id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: sqlite list campaigns: %w", err)
	}
	defer rows.Close()

	out := []config.BenchmarkCampaignResult{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("store: sqlite scan campaign: %w", err)
		}
		var camp config.BenchmarkCampaignResult
		if err := json.Unmarshal([]byte(raw), &camp); err != nil {
			return nil, fmt.Errorf("store: sqlite decode campaign: %w", err)
		}
		out = append(out, camp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: sqlite campaign rows: %w", err)
	}
	return out, nil
}

// Records aggregates the fastest valid local run per canonical scale (1M..100B, FR-ENV-07).
func (s *SQLiteStore) Records() ([]RecordEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return nil, ErrStoreClosed
	}

	jobsByID := make(map[string]config.JobRecord)
	jRows, err := s.db.Query(`SELECT payload_json FROM jobs WHERE state != ?`, config.JobStateVerifyFailed)
	if err != nil {
		return nil, fmt.Errorf("store: sqlite query jobs for records: %w", err)
	}
	for jRows.Next() {
		var raw string
		if err := jRows.Scan(&raw); err != nil {
			_ = jRows.Close()
			return nil, fmt.Errorf("store: sqlite scan job for records: %w", err)
		}
		var job config.JobRecord
		if err := json.Unmarshal([]byte(raw), &job); err != nil {
			_ = jRows.Close()
			return nil, fmt.Errorf("store: sqlite decode job for records: %w", err)
		}
		jobsByID[job.ID] = job
	}
	if err := jRows.Err(); err != nil {
		_ = jRows.Close()
		return nil, err
	}
	_ = jRows.Close()

	var campaigns []config.BenchmarkCampaignResult
	cRows, err := s.db.Query(`SELECT payload_json FROM campaigns`)
	if err != nil {
		return nil, fmt.Errorf("store: sqlite query campaigns for records: %w", err)
	}
	for cRows.Next() {
		var raw string
		if err := cRows.Scan(&raw); err != nil {
			_ = cRows.Close()
			return nil, fmt.Errorf("store: sqlite scan campaign for records: %w", err)
		}
		var camp config.BenchmarkCampaignResult
		if err := json.Unmarshal([]byte(raw), &camp); err != nil {
			_ = cRows.Close()
			return nil, fmt.Errorf("store: sqlite decode campaign for records: %w", err)
		}
		campaigns = append(campaigns, camp)
	}
	if err := cRows.Err(); err != nil {
		_ = cRows.Close()
		return nil, err
	}
	_ = cRows.Close()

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

	for _, job := range jobsByID {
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

	for _, camp := range campaigns {
		recordedAt := ""
		if job, ok := jobsByID[camp.JobID]; ok {
			recordedAt = job.FinishedAt
			if recordedAt == "" {
				recordedAt = job.CreatedAt
			}
		}
		for _, scaleRes := range camp.Scales {
			n, parseErr := strconv.ParseUint(scaleRes.N, 10, 64)
			if parseErr != nil {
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
func (s *SQLiteStore) CumulatedCUDelta(since time.Time) (float64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return 0, ErrStoreClosed
	}

	rows, err := s.db.Query(`SELECT finished_at, created_at, total_cu_delta FROM jobs WHERE total_cu_delta != 0`)
	if err != nil {
		return 0, fmt.Errorf("store: sqlite cumulated cu delta: %w", err)
	}
	defer rows.Close()

	var sum float64
	for rows.Next() {
		var finishedAt, createdAt string
		var delta float64
		if err := rows.Scan(&finishedAt, &createdAt, &delta); err != nil {
			return 0, fmt.Errorf("store: sqlite scan cu delta: %w", err)
		}
		if !since.IsZero() {
			ts, ok := parseJobTimestamp(finishedAt)
			if !ok {
				ts, ok = parseJobTimestamp(createdAt)
			}
			if !ok || ts.Before(since) {
				continue
			}
		}
		sum += delta
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return sum, nil
}

// ReconcileInterrupted transitions all non-terminal jobs to failed + ERR_SERVER_RESTARTED inside a transaction (Q25).
func (s *SQLiteStore) ReconcileInterrupted() (reconciled int, hadColab bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, false, ErrStoreClosed
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, false, fmt.Errorf("store: sqlite begin reconcile: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	rows, err := tx.Query(
		`SELECT payload_json FROM jobs WHERE state NOT IN (?, ?, ?, ?, ?) ORDER BY id ASC`,
		config.JobStateSucceeded,
		config.JobStateFailed,
		config.JobStateVerifyFailed,
		config.JobStateTimedOut,
		config.JobStateCanceled,
	)
	if err != nil {
		return 0, false, fmt.Errorf("store: sqlite query interrupted jobs: %w", err)
	}

	var pending []config.JobRecord
	for rows.Next() {
		var raw string
		if scanErr := rows.Scan(&raw); scanErr != nil {
			_ = rows.Close()
			return 0, false, fmt.Errorf("store: sqlite scan interrupted job: %w", scanErr)
		}
		var job config.JobRecord
		if uErr := json.Unmarshal([]byte(raw), &job); uErr != nil {
			_ = rows.Close()
			return 0, false, fmt.Errorf("store: sqlite decode interrupted job: %w", uErr)
		}
		pending = append(pending, job)
	}
	if rowErr := rows.Err(); rowErr != nil {
		_ = rows.Close()
		return 0, false, rowErr
	}
	_ = rows.Close()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, job := range pending {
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

		clean, hasN, nPadded, isColab, payload, prepErr := prepareJobForSQLite(updated)
		if prepErr != nil {
			return reconciled, hadColab, prepErr
		}
		if _, execErr := tx.Exec(
			`UPDATE jobs SET state = ?, finished_at = ?, has_n = ?, n_padded = ?, is_colab = ?, total_cu_delta = ?, payload_json = ? WHERE id = ?`,
			clean.State, clean.FinishedAt, hasN, nPadded, isColab, clean.TotalCUDelta, string(payload), clean.ID,
		); execErr != nil {
			return reconciled, hadColab, fmt.Errorf("store: sqlite update reconciled job %q: %w", clean.ID, execErr)
		}
		reconciled++
	}

	if err := tx.Commit(); err != nil {
		return 0, hadColab, fmt.Errorf("store: sqlite commit reconcile: %w", err)
	}
	committed = true
	return reconciled, hadColab, nil
}

// StorageUsage computes disk usage across the SQLite database files and confined subdirectories.
func (s *SQLiteStore) StorageUsage(quotaBytes int64) (StorageUsage, error) {
	if quotaBytes <= 0 {
		quotaBytes = config.DefaultDiskQuotaBytes
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return StorageUsage{}, ErrStoreClosed
	}
	_ = s.flushPendingLogsLocked()

	categories := make(map[string]string, 6)
	buckets := make([]StorageBucket, 0, 6)
	var total uint64

	// Measure SQLite DB + WAL/SHM files (+ any legacy runs.jsonl/bak files) under dataDir.
	var dbTotal uint64
	dbFiles := 0
	dbBase := filepath.Base(s.dbPath)
	if entries, err := os.ReadDir(s.dataDir); err == nil {
		for _, ent := range entries {
			name := ent.Name()
			if name == dbBase || name == dbBase+"-wal" || name == dbBase+"-shm" ||
				name == runsFilename || name == campaignsFilename ||
				(strings.HasPrefix(name, "runs-") && strings.HasSuffix(name, ".jsonl.bak")) {
				info, lerr := os.Lstat(filepath.Join(s.dataDir, name))
				if lerr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
				if info.Size() > 0 {
					dbTotal += uint64(info.Size())
				}
				dbFiles++
			}
		}
	}
	categories["runs.jsonl"] = config.FormatUint64Decimal(dbTotal)
	buckets = append(buckets, StorageBucket{
		Name:      "runs.jsonl",
		Bytes:     config.FormatUint64Decimal(dbTotal),
		FileCount: dbFiles,
	})
	total += dbTotal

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

	return StorageUsage{
		TotalBytes:      config.FormatUint64Decimal(total),
		QuotaBytes:      config.FormatUint64Decimal(uint64(quotaBytes)),
		RotationWarning: false,
		Categories:      categories,
		Buckets:         buckets,
	}, nil
}

// Purge deletes confined files within an allowed scope ("exports", "profiles", "logs", "reports")
// via os.Root, and removes matching rows from job_logs when scope == "logs".
func (s *SQLiteStore) Purge(req PurgeRequest) (deletedFiles int, freedBytes int64, err error) {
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

	deleted, freed, _, err := purgeDirConfined(filepath.Join(s.dataDir, req.Scope), req.OlderThanDays, req.FileIDs)
	if err != nil {
		return deleted, freed, err
	}

	if req.Scope == "logs" {
		if err := s.purgeSQLiteLogsLocked(req.OlderThanDays, req.FileIDs); err != nil {
			return deleted, freed, err
		}
	}
	return deleted, freed, nil
}

func (s *SQLiteStore) purgeSQLiteLogsLocked(olderThanDays int, fileIDs []string) error {
	if err := s.flushPendingLogsLocked(); err != nil {
		return err
	}
	if len(fileIDs) > 0 {
		for _, id := range fileIDs {
			jobID := strings.TrimSuffix(id, ".jsonl")
			if _, err := s.db.Exec(`DELETE FROM job_logs WHERE job_id = ?`, jobID); err != nil {
				return fmt.Errorf("store: sqlite purge job_logs %q: %w", jobID, err)
			}
			_, _ = s.db.Exec(`DELETE FROM meta WHERE key = ?`, "migrated_log:"+jobID)
			prefix := jobID + "\x00"
			for k := range s.logBudgets {
				if strings.HasPrefix(k, prefix) {
					delete(s.logBudgets, k)
				}
			}
		}
		return nil
	}
	if olderThanDays > 0 {
		cutoff := time.Now().UTC().AddDate(0, 0, -olderThanDays).Format(time.RFC3339Nano)
		if _, err := s.db.Exec(`DELETE FROM job_logs WHERE timestamp < ?`, cutoff); err != nil {
			return fmt.Errorf("store: sqlite purge aged job_logs: %w", err)
		}
		clear(s.logBudgets)
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM job_logs`); err != nil {
		return fmt.Errorf("store: sqlite purge all job_logs: %w", err)
	}
	_, _ = s.db.Exec(`DELETE FROM meta WHERE key LIKE 'migrated_log:%'`)
	clear(s.logBudgets)
	return nil
}

// PurgeTmp deletes all regular files in <dataDir>/tmp/ safely via os.Root (Q25).
func (s *SQLiteStore) PurgeTmp() (deletedFiles int, freedBytes int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, 0, ErrStoreClosed
	}
	deleted, freed, _, err := purgeDirConfined(filepath.Join(s.dataDir, "tmp"), 0, nil)
	return deleted, freed, err
}

// Close checkpoints WAL and closes the SQLite connection. Subsequent calls are no-ops.
func (s *SQLiteStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	flushErr := s.flushPendingLogsLocked()
	s.closed = true

	if s.db != nil {
		_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		err := s.db.Close()
		s.db = nil
		return errors.Join(flushErr, err)
	}
	return flushErr
}

package store

import (
	"errors"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// Persistence limits and rotation defaults (DashboardPRD.md §4.7, §5.6, §7.1, Q09, NFR-MEM-02).
const (
	// DefaultRotationMaxBytes is the default runs.jsonl size threshold (50 MiB) for rotation/warning.
	DefaultRotationMaxBytes int64 = 50 << 20

	// DefaultRotationMaxEntries is the default runs.jsonl entry count threshold (25,000) for rotation/warning.
	DefaultRotationMaxEntries = 25_000

	// DefaultHistoryLimit is the default page size for QueryHistory (FR-HIST-01).
	DefaultHistoryLimit = 50

	// MaxHistoryLimit is the maximum page size accepted by QueryHistory (FR-HIST-01, §7.1).
	MaxHistoryLimit = 200

	// MaxJobLogLinesPerTarget is the maximum number of persisted log lines per target per job (NFR-MEM-02).
	MaxJobLogLinesPerTarget = 4096

	// MaxJobLogBytesPerTarget is the maximum number of persisted log bytes per target per job (2 MiB, NFR-MEM-02).
	MaxJobLogBytesPerTarget int64 = 2 << 20
)

// Sentinel errors returned by Store implementations.
var (
	ErrInvalidFilter     = errors.New("invalid history filter")
	ErrInvalidPurgeScope = errors.New("invalid purge request")
	ErrInvalidJobID      = errors.New("invalid job id")
	ErrStoreClosed       = errors.New("store is closed")
)

// LogEntry represents a single bounded target log line persisted in logs/{job_id}.jsonl.
type LogEntry struct {
	TargetID  runner.TargetID `json:"target_id"`
	Stream    string          `json:"stream"`
	Line      string          `json:"line"`
	Level     string          `json:"level"`
	Timestamp string          `json:"timestamp"`
}

// HistoryFilter specifies filtering and UUIDv7 cursor pagination criteria for QueryHistory (FR-HIST-01).
type HistoryFilter struct {
	Kind      string `json:"kind,omitempty"`
	Target    string `json:"target,omitempty"`
	Status    string `json:"status,omitempty"`
	MinN      string `json:"min_n,omitempty"` // uint64 decimal ASCII
	MaxN      string `json:"max_n,omitempty"` // uint64 decimal ASCII
	From      string `json:"from,omitempty"`  // RFC3339 or YYYY-MM-DD UTC
	To        string `json:"to,omitempty"`    // RFC3339 or YYYY-MM-DD UTC
	Cursor    string `json:"cursor,omitempty"`
	ColabOnly bool   `json:"colab_only,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// HistoryPage holds a single page of job history ordered newest-first by UUIDv7 ID.
type HistoryPage struct {
	Items      []config.JobRecord `json:"items"`
	Total      int                `json:"total"`
	NextCursor string             `json:"next_cursor,omitempty"`
}

// RecordEntry holds the best local execution record for a canonical Fibonacci scale (1M..10B, FR-ENV-07).
type RecordEntry struct {
	Scale      string          `json:"scale"`
	N          string          `json:"n"` // uint64 decimal ASCII
	BestTarget runner.TargetID `json:"target_id"`
	ComputeMS  float64         `json:"compute_ms"`
	WallMS     float64         `json:"wall_ms"`
	JobID      string          `json:"job_id"`
	RecordedAt string          `json:"recorded_at"`
}

// StorageBucket reports byte usage and file count for a single storage category under .cockpit-data/.
type StorageBucket struct {
	Name      string `json:"name"`
	Bytes     string `json:"bytes"` // uint64 decimal ASCII
	FileCount int    `json:"file_count"`
}

// StorageUsage summarizes disk usage under .cockpit-data/ and rotation alert state (FR-HIST-04, Q09).
type StorageUsage struct {
	TotalBytes      string            `json:"total_bytes"` // uint64 decimal ASCII
	QuotaBytes      string            `json:"quota_bytes"` // uint64 decimal ASCII
	RotationWarning bool              `json:"rotation_warning"`
	Categories      map[string]string `json:"categories"` // category -> uint64 decimal ASCII bytes
	Buckets         []StorageBucket   `json:"buckets"`
}

// PurgeRequest requests controlled deletion of confined artifacts under .cockpit-data/ (FR-HIST-04, SEC-FS-01).
type PurgeRequest struct {
	Scope         string   `json:"scope"` // "exports" | "profiles" | "logs" | "reports"
	OlderThanDays int      `json:"older_than_days,omitempty"`
	FileIDs       []string `json:"file_ids,omitempty"`
}

// Store defines the persistence contract implemented by JSONLStore (MVP/V1) and SQLiteStore (V2, ADR-C05).
type Store interface {
	SaveJob(job config.JobRecord) error
	GetJob(id string) (config.JobRecord, bool, error)
	ListRecent(limit int) ([]config.JobRecord, error)
	QueryHistory(filter HistoryFilter) (HistoryPage, error)
	AppendJobLog(jobID string, entry LogEntry) error
	ReadJobLogs(jobID string) ([]LogEntry, error)
	SaveCampaign(campaign config.BenchmarkCampaignResult) error
	ListCampaigns(limit int) ([]config.BenchmarkCampaignResult, error)
	Records() ([]RecordEntry, error)
	CumulatedCUDelta(since time.Time) (float64, error)
	ReconcileInterrupted() (reconciled int, hadColab bool, err error)
	StorageUsage(quotaBytes int64) (StorageUsage, error)
	Purge(req PurgeRequest) (deletedFiles int, freedBytes int64, err error)
	Close() error
}

// IsValidFileID checks whether name conforms to SEC-FS-01 (^[A-Za-z0-9._-]{1,128}$, rejecting "." and "..").
func IsValidFileID(name string) bool {
	if len(name) == 0 || len(name) > 128 || name == "." || name == ".." {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

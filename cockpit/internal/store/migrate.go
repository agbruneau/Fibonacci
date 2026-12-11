package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

// MigrateStats reports the counts of records imported or skipped during MigrateJSONLToSQLite.
type MigrateStats struct {
	JobsImported       int      `json:"jobs_imported"`
	JobsSkipped        int      `json:"jobs_skipped"`
	CampaignsImported  int      `json:"campaigns_imported"`
	CampaignsSkipped   int      `json:"campaigns_skipped"`
	LogEntriesImported int      `json:"log_entries_imported"`
	TruncatedSkipped   int      `json:"truncated_skipped"`
	Warnings           []string `json:"warnings,omitempty"`
}

// MigrateJSONLToSQLite performs a strictly idempotent migration from JSONL artifacts in dataDir
// (rotated runs-*.jsonl.bak, runs.jsonl, campaigns.jsonl, and logs/*.jsonl) into dst without
// mutating source files. Tolerates a crash-truncated trailing line and omits decimal_preview.
func MigrateJSONLToSQLite(dataDir string, dst *SQLiteStore) (MigrateStats, error) {
	if strings.TrimSpace(dataDir) == "" {
		return MigrateStats{}, errors.New("store: migration dataDir must not be empty")
	}
	if dst == nil {
		return MigrateStats{}, errors.New("store: destination SQLiteStore must not be nil")
	}

	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return MigrateStats{}, fmt.Errorf("store: resolve migration dataDir %q: %w", dataDir, err)
	}

	var stats MigrateStats

	// 1) Read rotated runs-*.jsonl.bak (oldest-first) followed by runs.jsonl, collapsing updates by UUIDv7 ID.
	jobsByID := make(map[string]config.JobRecord)
	var jobFiles []string
	if baks, globErr := filepath.Glob(filepath.Join(absDir, "runs-*.jsonl.bak")); globErr == nil {
		slices.Sort(baks)
		jobFiles = append(jobFiles, baks...)
	}
	jobFiles = append(jobFiles, filepath.Join(absDir, runsFilename))

	for _, path := range jobFiles {
		label := filepath.Base(path)
		skipped, warnings, readErr := scanJSONLReadOnly(path, label, func(line []byte) error {
			var rec config.JobRecord
			if err := json.Unmarshal(line, &rec); err != nil {
				return err
			}
			if !IsValidFileID(rec.ID) {
				return fmt.Errorf("invalid job id %q", rec.ID)
			}
			stripDecimalPreview(&rec)
			jobsByID[rec.ID] = rec
			return nil
		})
		if readErr != nil {
			return stats, readErr
		}
		stats.TruncatedSkipped += skipped
		stats.Warnings = append(stats.Warnings, warnings...)
	}

	// 2) Read campaigns.jsonl, collapsing updates by JobID.
	campaignsByID := make(map[string]config.BenchmarkCampaignResult)
	campPath := filepath.Join(absDir, campaignsFilename)
	campSkipped, campWarnings, campErr := scanJSONLReadOnly(campPath, campaignsFilename, func(line []byte) error {
		var camp config.BenchmarkCampaignResult
		if err := json.Unmarshal(line, &camp); err != nil {
			return err
		}
		if !IsValidFileID(camp.JobID) {
			return fmt.Errorf("invalid campaign job_id %q", camp.JobID)
		}
		campaignsByID[camp.JobID] = camp
		return nil
	})
	if campErr != nil {
		return stats, campErr
	}
	stats.TruncatedSkipped += campSkipped
	stats.Warnings = append(stats.Warnings, campWarnings...)

	// 3) Read logs/*.jsonl safely via os.Root (ignoring symlinks/non-regular files).
	logsByJobID := make(map[string][]LogEntry)
	logsDir := filepath.Join(absDir, "logs")
	if root, rootErr := os.OpenRoot(logsDir); rootErr == nil {
		defer root.Close()
		if entries, dirErr := os.ReadDir(logsDir); dirErr == nil {
			for _, ent := range entries {
				name := ent.Name()
				if !strings.HasSuffix(name, ".jsonl") || !IsValidFileID(name) {
					continue
				}
				jobID := strings.TrimSuffix(name, ".jsonl")
				if !IsValidFileID(jobID) {
					continue
				}
				info, lerr := root.Lstat(name)
				if lerr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
				f, openErr := root.Open(name)
				if openErr != nil {
					continue
				}
				var parsed []LogEntry
				lSkipped, lWarnings, lErr := scanJSONLReader(f, "logs/"+name, func(line []byte) error {
					var entry LogEntry
					if err := json.Unmarshal(line, &entry); err != nil {
						return err
					}
					parsed = append(parsed, entry)
					return nil
				})
				_ = f.Close()
				if lErr != nil {
					return stats, lErr
				}
				stats.TruncatedSkipped += lSkipped
				stats.Warnings = append(stats.Warnings, lWarnings...)
				if len(parsed) > 0 {
					logsByJobID[jobID] = parsed
				}
			}
		}
	}

	// 4) Commit all imports atomically inside a single SQLite transaction using INSERT OR IGNORE.
	dst.mu.Lock()
	defer dst.mu.Unlock()

	if dst.closed {
		return stats, ErrStoreClosed
	}
	if err := dst.flushPendingLogsLocked(); err != nil {
		return stats, err
	}

	tx, err := dst.db.Begin()
	if err != nil {
		return stats, fmt.Errorf("store: begin migration tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	jobIDs := make([]string, 0, len(jobsByID))
	for id := range jobsByID {
		jobIDs = append(jobIDs, id)
	}
	slices.Sort(jobIDs)

	for _, id := range jobIDs {
		clean, hasN, nPadded, isColab, payload, prepErr := prepareJobForSQLite(jobsByID[id])
		if prepErr != nil {
			return stats, prepErr
		}
		res, execErr := tx.Exec(
			`INSERT OR IGNORE INTO jobs (id, kind, state, created_at, finished_at, has_n, n_padded, is_colab, total_cu_delta, payload_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			clean.ID, clean.Kind, clean.State, clean.CreatedAt, clean.FinishedAt,
			hasN, nPadded, isColab, clean.TotalCUDelta, string(payload),
		)
		if execErr != nil {
			return stats, fmt.Errorf("store: migrate job %q: %w", clean.ID, execErr)
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			stats.JobsImported++
		} else {
			stats.JobsSkipped++
		}
	}

	campIDs := make([]string, 0, len(campaignsByID))
	for id := range campaignsByID {
		campIDs = append(campIDs, id)
	}
	slices.Sort(campIDs)

	for _, id := range campIDs {
		clean := cloneCampaign(campaignsByID[id])
		payload, mErr := json.Marshal(clean)
		if mErr != nil {
			return stats, fmt.Errorf("store: marshal migrated campaign %q: %w", clean.JobID, mErr)
		}
		res, execErr := tx.Exec(
			`INSERT OR IGNORE INTO campaigns (job_id, payload_json) VALUES (?, ?)`,
			clean.JobID, string(payload),
		)
		if execErr != nil {
			return stats, fmt.Errorf("store: migrate campaign %q: %w", clean.JobID, execErr)
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			stats.CampaignsImported++
		} else {
			stats.CampaignsSkipped++
		}
	}

	logJobIDs := make([]string, 0, len(logsByJobID))
	for id := range logsByJobID {
		logJobIDs = append(logJobIDs, id)
	}
	slices.Sort(logJobIDs)

	for _, jobID := range logJobIDs {
		markerKey := "migrated_log:" + jobID
		markerRes, execErr := tx.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES (?, '1')`, markerKey)
		if execErr != nil {
			return stats, fmt.Errorf("store: mark migrated log %q: %w", jobID, execErr)
		}
		if affected, _ := markerRes.RowsAffected(); affected == 0 {
			continue // already migrated in a prior run
		}

		// Also skip if live logs were already appended directly to SQLite for this job.
		var existingCount int
		if qErr := tx.QueryRow(`SELECT COUNT(*) FROM job_logs WHERE job_id = ?`, jobID).Scan(&existingCount); qErr != nil {
			return stats, fmt.Errorf("store: check existing logs for %q: %w", jobID, qErr)
		}
		if existingCount > 0 {
			continue
		}

		budgets := make(map[string]logBudget)
		for _, entry := range logsByJobID[jobID] {
			raw, mErr := json.Marshal(entry)
			if mErr != nil {
				continue
			}
			byteLen := int64(len(raw) + 1)
			tKey := string(entry.TargetID)
			b := budgets[tKey]
			if b.lines >= MaxJobLogLinesPerTarget || b.bytes+byteLen > MaxJobLogBytesPerTarget {
				continue
			}
			if _, insErr := tx.Exec(
				`INSERT INTO job_logs (job_id, target_id, stream, line, level, timestamp, byte_len)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				jobID, tKey, entry.Stream, entry.Line, entry.Level, entry.Timestamp, byteLen,
			); insErr != nil {
				return stats, fmt.Errorf("store: migrate log entry for %q: %w", jobID, insErr)
			}
			b.lines++
			b.bytes += byteLen
			budgets[tKey] = b
			stats.LogEntriesImported++
		}
	}

	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("store: commit migration tx: %w", err)
	}
	committed = true
	clear(dst.logBudgets)
	return stats, nil
}

func scanJSONLReadOnly(path, label string, handle func(line []byte) error) (truncated int, warnings []string, err error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil, nil
		}
		return 0, nil, fmt.Errorf("store: open %s for migration: %w", label, err)
	}
	defer f.Close()
	return scanJSONLReader(f, label, handle)
}

func scanJSONLReader(r io.Reader, label string, handle func(line []byte) error) (truncated int, warnings []string, err error) {
	br := bufio.NewReaderSize(r, 64<<10)
	lineNum := 0
	for {
		rawLine, readErr := br.ReadBytes('\n')
		if len(rawLine) > 0 {
			lineNum++
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				if hErr := handle(trimmed); hErr != nil {
					hasMore, remErr := readerHasNonWhitespace(br)
					if remErr != nil {
						return truncated, warnings, fmt.Errorf("store: inspect trailing bytes of %s: %w", label, remErr)
					}
					if !hasMore {
						truncated++
						warnings = append(warnings, fmt.Sprintf("%s: skipped crash-truncated last line %d: %v", label, lineNum, hErr))
						break
					}
					return truncated, warnings, fmt.Errorf("store: %s line %d: %w", label, lineNum, hErr)
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return truncated, warnings, fmt.Errorf("store: read %s: %w", label, readErr)
		}
	}
	return truncated, warnings, nil
}

package store_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestSQLiteStoreConformsToStoreContract(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenSQLite(dir)
	if err != nil {
		t.Fatalf("OpenSQLite(%q): %v", dir, err)
	}

	// Verify Store interface satisfaction at compile time.
	var _ store.Store = st

	baseTime := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	// 1) SaveJob omits decimal_preview and persists uint64 > 2^53-1 and > 2^63-1 accurately.
	hugeN1 := "10000000000000000"    // 10^16 > 2^53-1
	hugeN2 := "18446744073709551615" // math.MaxUint64 > math.MaxInt64
	j1 := config.JobRecord{
		ID:         store.NewUUIDv7(),
		Kind:       config.JobKindRun,
		State:      config.JobStateSucceeded,
		CreatedAt:  baseTime.Format(time.RFC3339Nano),
		FinishedAt: baseTime.Add(2 * time.Second).Format(time.RFC3339Nano),
		Request:    config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"fibcpu:fast", "fibgpu:cpu-flint"}, Format: "bin"},
		Results: []config.TargetExecutionResult{
			{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(14.4), WallMS: 20.0, DecimalPreview: "must-not-persist"},
			{TargetID: "fibgpu:cpu-flint", Status: config.JobStateSucceeded, ComputeMS: floatPtr(1.41), WallMS: 129.5},
		},
		Parity: &config.ParityResult{Evaluated: true, Mode: "sha256", Unanimous: true},
	}
	j2 := config.JobRecord{
		ID:           store.NewUUIDv7(),
		Kind:         config.JobKindBench,
		State:        config.JobStateSucceeded,
		CreatedAt:    baseTime.Add(5 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt:   baseTime.Add(6 * time.Minute).Format(time.RFC3339Nano),
		Request:      config.RunRequest{Mode: "single", N: hugeN1, Targets: []runner.TargetID{config.TargetColabCudaNTT}, Format: "bin"},
		Results:      []config.TargetExecutionResult{{TargetID: config.TargetColabCudaNTT, Status: config.JobStateSucceeded, ComputeMS: floatPtr(500), WallMS: 700, CUDelta: 1.25}},
		TotalCUDelta: 1.25,
	}
	j3 := config.JobRecord{
		ID:           store.NewUUIDv7(),
		Kind:         config.JobKindRun,
		State:        config.JobStateSucceeded,
		CreatedAt:    baseTime.Add(10 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt:   baseTime.Add(11 * time.Minute).Format(time.RFC3339Nano),
		Request:      config.RunRequest{Mode: "single", N: hugeN2, Targets: []runner.TargetID{"poly:rust"}, Format: "bin"},
		Results:      []config.TargetExecutionResult{{TargetID: "poly:rust", Status: config.JobStateSucceeded, ComputeMS: floatPtr(5.0), WallMS: 9.0}},
		TotalCUDelta: 0,
	}
	jInterrupted := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateRunning,
		CreatedAt: baseTime.Add(12 * time.Minute).Format(time.RFC3339Nano),
		Request:   config.RunRequest{Mode: "single", N: "10000000000", Targets: []runner.TargetID{config.TargetColabCudaCuFFT}, Format: "bin"},
		Results:   []config.TargetExecutionResult{{TargetID: config.TargetColabCudaCuFFT, Status: config.JobStateRunning}},
	}

	for _, j := range []config.JobRecord{j1, j2, j3, jInterrupted} {
		if err := st.SaveJob(j); err != nil {
			t.Fatalf("SaveJob(%s): %v", j.ID, err)
		}
	}

	got1, ok, err := st.GetJob(j1.ID)
	if err != nil || !ok {
		t.Fatalf("GetJob(j1): ok=%v err=%v", ok, err)
	}
	if got1.Results[0].DecimalPreview != "" {
		t.Fatalf("SQLiteStore must omit DecimalPreview, got %q", got1.Results[0].DecimalPreview)
	}

	// Verify uint64 > 2^53-1 and > 2^63-1 filtering.
	pHuge, err := st.QueryHistory(store.HistoryFilter{MinN: "10000000000000000", MaxN: "18446744073709551615"})
	if err != nil {
		t.Fatalf("QueryHistory huge uint64: %v", err)
	}
	if pHuge.Total != 2 || len(pHuge.Items) != 2 {
		t.Fatalf("huge uint64 page = (len=%d total=%d), want 2", len(pHuge.Items), pHuge.Total)
	}
	pMaxOnly, err := st.QueryHistory(store.HistoryFilter{MinN: "18446744073709551614"})
	if err != nil {
		t.Fatalf("QueryHistory math.MaxUint64: %v", err)
	}
	if pMaxOnly.Total != 1 || pMaxOnly.Items[0].ID != j3.ID {
		t.Fatalf("math.MaxUint64 filter = %+v, want [%s]", pMaxOnly.Items, j3.ID)
	}

	// Verify ColabOnly, Kind, Target, Status, From/To, and Limit > 200 rejection.
	if _, err := st.QueryHistory(store.HistoryFilter{Limit: 201}); !errors.Is(err, store.ErrInvalidFilter) {
		t.Fatalf("Limit 201 err = %v, want ErrInvalidFilter", err)
	}
	pColab, err := st.QueryHistory(store.HistoryFilter{ColabOnly: true})
	if err != nil || pColab.Total != 2 {
		t.Fatalf("ColabOnly = (total=%d err=%v), want 2", pColab.Total, err)
	}
	pCombined, err := st.QueryHistory(store.HistoryFilter{
		Kind:   config.JobKindBench,
		Target: string(config.TargetColabCudaNTT),
		Status: config.JobStateSucceeded,
		From:   baseTime.Add(4 * time.Minute).Format(time.RFC3339),
		To:     baseTime.Add(7 * time.Minute).Format(time.RFC3339),
	})
	if err != nil || pCombined.Total != 1 || pCombined.Items[0].ID != j2.ID {
		t.Fatalf("combined filter = (%d, %v), want 1 (%s)", pCombined.Total, err, j2.ID)
	}

	// Verify Records() picks fastest local (fibgpu:cpu-flint 1.41 ms at 1M).
	recs, err := st.Records()
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(recs) != 1 || recs[0].Scale != "1M" || recs[0].BestTarget != "fibgpu:cpu-flint" || recs[0].ComputeMS != 1.41 {
		t.Fatalf("Records = %+v, want [1M fibgpu:cpu-flint 1.41]", recs)
	}

	// Verify CumulatedCUDelta.
	cuAll, err := st.CumulatedCUDelta(time.Time{})
	if err != nil || cuAll < 1.24 || cuAll > 1.26 {
		t.Fatalf("CumulatedCUDelta(all) = (%v, %v), want 1.25", cuAll, err)
	}
	cuAfter, err := st.CumulatedCUDelta(baseTime.Add(8 * time.Minute))
	if err != nil || cuAfter != 0 {
		t.Fatalf("CumulatedCUDelta(after) = (%v, %v), want 0", cuAfter, err)
	}

	// Verify ReconcileInterrupted.
	reconciled, hadColab, err := st.ReconcileInterrupted()
	if err != nil || reconciled != 1 || !hadColab {
		t.Fatalf("ReconcileInterrupted = (%d, %v, %v), want (1, true, nil)", reconciled, hadColab, err)
	}
	gotInt, ok, err := st.GetJob(jInterrupted.ID)
	if err != nil || !ok || gotInt.State != config.JobStateFailed || gotInt.Results[0].ErrorCode != config.ErrServerRestarted {
		t.Fatalf("reconciled job = %+v", gotInt)
	}
	// Idempotent 2nd call.
	reconciled2, hadColab2, err := st.ReconcileInterrupted()
	if err != nil || reconciled2 != 0 || hadColab2 {
		t.Fatalf("2nd ReconcileInterrupted = (%d, %v, %v), want (0, false, nil)", reconciled2, hadColab2, err)
	}

	// Verify Logs + Campaigns + StorageUsage + Purge + Cursor pagination.
	if err := st.AppendJobLog(j1.ID, store.LogEntry{TargetID: "fibcpu:fast", Stream: "stderr", Line: "hello sqlite", Level: "info", Timestamp: baseTime.Format(time.RFC3339Nano)}); err != nil {
		t.Fatalf("AppendJobLog: %v", err)
	}
	logs, err := st.ReadJobLogs(j1.ID)
	if err != nil || len(logs) != 1 || logs[0].Line != "hello sqlite" {
		t.Fatalf("ReadJobLogs = (%+v, %v)", logs, err)
	}

	camp := config.BenchmarkCampaignResult{
		JobID:     store.NewUUIDv7(),
		GitCommit: "cafebabe",
		Warmup:    1,
		Runs:      3,
		Scales:    []config.BenchmarkScaleResult{{N: "10000000", Entries: []config.BenchmarkEntryResult{{TargetID: "fibcpu:fast", ComputeMS: &config.DurationStats{Min: 12.0, Median: 13.0, P95: 14.0, Max: 15.0}, WallMS: config.DurationStats{Min: 20, Median: 21, P95: 22, Max: 23}}}}},
	}
	if err := st.SaveCampaign(camp); err != nil {
		t.Fatalf("SaveCampaign: %v", err)
	}
	camps, err := st.ListCampaigns(10)
	if err != nil || len(camps) != 1 || camps[0].JobID != camp.JobID {
		t.Fatalf("ListCampaigns = (%+v, %v)", camps, err)
	}

	// Cursor pagination across 25 jobs (limit 10 -> 10 + 10 + 5 = 25).
	for i := range 21 {
		if err := st.SaveJob(config.JobRecord{
			ID:        store.NewUUIDv7(),
			Kind:      config.JobKindSuite,
			State:     config.JobStateSucceeded,
			CreatedAt: baseTime.Add(time.Duration(20+i) * time.Minute).Format(time.RFC3339Nano),
		}); err != nil {
			t.Fatalf("SaveJob page item #%d: %v", i, err)
		}
	}
	seen := make(map[string]struct{}, 25)
	cursor := ""
	pages := 0
	for {
		pg, err := st.QueryHistory(store.HistoryFilter{Limit: 10, Cursor: cursor})
		if err != nil {
			t.Fatalf("QueryHistory page %d: %v", pages, err)
		}
		if pg.Total != 25 {
			t.Fatalf("page %d total = %d, want 25", pages, pg.Total)
		}
		for _, item := range pg.Items {
			if _, dup := seen[item.ID]; dup {
				t.Fatalf("duplicate ID %s across SQLite cursor pages", item.ID)
			}
			seen[item.ID] = struct{}{}
		}
		pages++
		if pg.NextCursor == "" {
			break
		}
		cursor = pg.NextCursor
	}
	if len(seen) != 25 || pages != 3 {
		t.Fatalf("cursor walk saw %d unique items across %d pages, want 25 across 3", len(seen), pages)
	}

	// StorageUsage & confined Purge("exports").
	exportsDir := filepath.Join(dir, "exports")
	if err := os.MkdirAll(exportsDir, 0o700); err != nil {
		t.Fatalf("mkdir exports: %v", err)
	}
	if err := os.WriteFile(filepath.Join(exportsDir, "exp1.fibc"), bytes.Repeat([]byte("Z"), 512), 0o600); err != nil {
		t.Fatalf("write export: %v", err)
	}
	usage, err := st.StorageUsage(config.DefaultDiskQuotaBytes)
	if err != nil {
		t.Fatalf("StorageUsage: %v", err)
	}
	if usage.Categories["exports"] != "512" || usage.RotationWarning {
		t.Fatalf("StorageUsage = %+v", usage)
	}
	if _, _, err := st.Purge(store.PurgeRequest{Scope: "exports", FileIDs: []string{"../cockpit.db"}}); !errors.Is(err, store.ErrInvalidPurgeScope) {
		t.Fatalf("Purge traversal err = %v, want ErrInvalidPurgeScope", err)
	}
	del, freed, err := st.Purge(store.PurgeRequest{Scope: "exports"})
	if err != nil || del != 1 || freed != 512 {
		t.Fatalf("Purge exports = (%d, %d, %v), want (1, 512, nil)", del, freed, err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, _, err := st.GetJob(j1.ID); !errors.Is(err, store.ErrStoreClosed) {
		t.Fatalf("GetJob after Close err = %v, want ErrStoreClosed", err)
	}
}

func TestMigrateJSONLToSQLiteIsIdempotent(t *testing.T) {
	t.Parallel()

	srcDir := t.TempDir()
	dstDir := t.TempDir()

	// Seed JSONLStore with 3 jobs, 1 campaign, and 2 job logs, then append a crash-truncated tail line.
	jsonlSt, err := store.OpenJSONL(srcDir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}

	var jobIDs []string
	for i := range 3 {
		id := store.NewUUIDv7()
		jobIDs = append(jobIDs, id)
		j := config.JobRecord{
			ID:        id,
			Kind:      config.JobKindRun,
			State:     config.JobStateSucceeded,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
			Request:   config.RunRequest{Mode: "single", N: fmt.Sprintf("%d", 1000*(i+1)), Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
			Results:   []config.TargetExecutionResult{{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(float64(i + 1)), WallMS: 5.0, DecimalPreview: "drop-me"}},
		}
		if err := jsonlSt.SaveJob(j); err != nil {
			t.Fatalf("SaveJob #%d: %v", i, err)
		}
	}
	if err := jsonlSt.AppendJobLog(jobIDs[0], store.LogEntry{TargetID: "fibcpu:fast", Stream: "stderr", Line: "line-1", Level: "info", Timestamp: "2026-12-09T10:00:00Z"}); err != nil {
		t.Fatalf("AppendJobLog 1: %v", err)
	}
	if err := jsonlSt.AppendJobLog(jobIDs[0], store.LogEntry{TargetID: "fibcpu:fast", Stream: "stderr", Line: "line-2", Level: "info", Timestamp: "2026-12-09T10:00:01Z"}); err != nil {
		t.Fatalf("AppendJobLog 2: %v", err)
	}
	camp := config.BenchmarkCampaignResult{
		JobID:     store.NewUUIDv7(),
		GitCommit: "1234abcd",
		Warmup:    1,
		Runs:      5,
	}
	if err := jsonlSt.SaveCampaign(camp); err != nil {
		t.Fatalf("SaveCampaign: %v", err)
	}
	if err := jsonlSt.Close(); err != nil {
		t.Fatalf("Close JSONLStore: %v", err)
	}

	// Append a crash-truncated trailing line to runs.jsonl to verify tolerance during migration.
	runsPath := filepath.Join(srcDir, "runs.jsonl")
	f, err := os.OpenFile(runsPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open runs.jsonl: %v", err)
	}
	_, _ = f.WriteString(`{"id":"01950000-0000-7000-8000-000000000099","state":"run`)
	_ = f.Close()

	// Open SQLite destination via explicit .db path to test both OpenSQLite forms.
	sqlSt, err := store.OpenSQLite(filepath.Join(dstDir, "cockpit.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer sqlSt.Close()

	// 1st migration: imports 3 jobs, 1 campaign, 2 log entries, skips 1 truncated line.
	stats1, err := store.MigrateJSONLToSQLite(srcDir, sqlSt)
	if err != nil {
		t.Fatalf("1st MigrateJSONLToSQLite: %v", err)
	}
	if stats1.JobsImported != 3 || stats1.JobsSkipped != 0 || stats1.CampaignsImported != 1 || stats1.LogEntriesImported != 2 || stats1.TruncatedSkipped != 1 {
		t.Fatalf("1st migration stats = %+v, want JobsImported=3 CampaignsImported=1 Logs=2 Truncated=1", stats1)
	}

	// Verify imported data and absence of decimal_preview.
	gotJob, ok, err := sqlSt.GetJob(jobIDs[0])
	if err != nil || !ok || gotJob.Results[0].DecimalPreview != "" {
		t.Fatalf("migrated job0 = (%+v, %v, %v)", gotJob, ok, err)
	}
	rawJSON, _ := json.Marshal(gotJob)
	if strings.Contains(string(rawJSON), "decimal_preview") {
		t.Fatalf("migrated job leaked decimal_preview: %s", rawJSON)
	}
	gotLogs, err := sqlSt.ReadJobLogs(jobIDs[0])
	if err != nil || len(gotLogs) != 2 {
		t.Fatalf("migrated logs = (%d, %v), want 2", len(gotLogs), err)
	}

	// 2nd migration: strictly idempotent (0 new jobs, 0 new campaigns, 0 duplicate log entries).
	stats2, err := store.MigrateJSONLToSQLite(srcDir, sqlSt)
	if err != nil {
		t.Fatalf("2nd MigrateJSONLToSQLite: %v", err)
	}
	if stats2.JobsImported != 0 || stats2.JobsSkipped != 3 || stats2.CampaignsImported != 0 || stats2.CampaignsSkipped != 1 || stats2.LogEntriesImported != 0 {
		t.Fatalf("2nd migration stats = %+v, want 0 imports and 0 duplicates", stats2)
	}
	gotLogs2, err := sqlSt.ReadJobLogs(jobIDs[0])
	if err != nil || len(gotLogs2) != 2 {
		t.Fatalf("logs after 2nd migration = %d, want 2 (no duplicates)", len(gotLogs2))
	}
}

func TestSQLiteStoreConcurrentAccess(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenSQLite(dir)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	var wg sync.WaitGroup
	const workers = 6
	const ops = 20

	for w := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for i := range ops {
				id := store.NewUUIDv7()
				j := config.JobRecord{
					ID:        id,
					Kind:      config.JobKindRun,
					State:     config.JobStateSucceeded,
					CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
					Request:   config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
					Results:   []config.TargetExecutionResult{{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(float64(idx+i+1) * 0.5), WallMS: 5.0}},
				}
				if err := st.SaveJob(j); err != nil {
					t.Errorf("SaveJob: %v", err)
					return
				}
				if err := st.AppendJobLog(id, store.LogEntry{TargetID: "fibcpu:fast", Stream: "stderr", Line: "ok", Level: "info", Timestamp: j.CreatedAt}); err != nil {
					t.Errorf("AppendJobLog: %v", err)
					return
				}
				if _, ok, err := st.GetJob(id); err != nil || !ok {
					t.Errorf("GetJob: ok=%v err=%v", ok, err)
					return
				}
				if _, err := st.QueryHistory(store.HistoryFilter{Limit: 10}); err != nil {
					t.Errorf("QueryHistory: %v", err)
					return
				}
				if _, err := st.Records(); err != nil {
					t.Errorf("Records: %v", err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	page, err := st.QueryHistory(store.HistoryFilter{Limit: 200})
	if err != nil {
		t.Fatalf("final QueryHistory: %v", err)
	}
	if page.Total != workers*ops {
		t.Fatalf("final Total = %d, want %d", page.Total, workers*ops)
	}
}

func TestSQLiteStoreLogBudgetCacheAndExtraResultRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenSQLite(dir)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	// 1. ExtraKind + ExtraResult round-trip persistence.
	jobID := store.NewUUIDv7()
	extraPayload := json.RawMessage(`{"exit_code":3,"status":"failed","report":{"total_gaps":1}}`)
	rec := config.JobRecord{
		ID:          jobID,
		Kind:        config.JobKindDifferentiel,
		State:       config.JobStateFailed,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339Nano),
		ExtraKind:   config.ExtraKindDifferentiel,
		ExtraResult: extraPayload,
	}
	if err := st.SaveJob(rec); err != nil {
		t.Fatalf("SaveJob with ExtraResult: %v", err)
	}
	loaded, ok, err := st.GetJob(jobID)
	if err != nil || !ok {
		t.Fatalf("GetJob: ok=%v err=%v", ok, err)
	}
	if loaded.ExtraKind != config.ExtraKindDifferentiel || string(loaded.ExtraResult) != string(extraPayload) {
		t.Fatalf("ExtraKind/ExtraResult mismatch: got (%q, %s), want (%q, %s)",
			loaded.ExtraKind, string(loaded.ExtraResult), config.ExtraKindDifferentiel, string(extraPayload))
	}

	// 2. AppendJobLog respects MaxJobLogLinesPerTarget via in-memory budget cache.
	totalToWrite := store.MaxJobLogLinesPerTarget + 120
	for i := range totalToWrite {
		if err := st.AppendJobLog(jobID, store.LogEntry{
			TargetID:  runner.FibCPUFast,
			Stream:    "stderr",
			Line:      fmt.Sprintf("log-line-%d", i),
			Level:     "info",
			Timestamp: "2026-12-11T12:00:00Z",
		}); err != nil {
			t.Fatalf("AppendJobLog #%d: %v", i, err)
		}
	}
	logs, err := st.ReadJobLogs(jobID)
	if err != nil {
		t.Fatalf("ReadJobLogs: %v", err)
	}
	if len(logs) != store.MaxJobLogLinesPerTarget {
		t.Fatalf("ReadJobLogs len = %d, want %d (MaxJobLogLinesPerTarget)", len(logs), store.MaxJobLogLinesPerTarget)
	}

	// Purge logs must also clear the in-memory budget cache so new logs can be written cleanly.
	if _, _, err := st.Purge(store.PurgeRequest{Scope: "logs", FileIDs: []string{jobID + ".jsonl"}}); err != nil {
		t.Fatalf("Purge logs: %v", err)
	}
	if err := st.AppendJobLog(jobID, store.LogEntry{
		TargetID:  runner.FibCPUFast,
		Stream:    "stderr",
		Line:      "after-purge",
		Level:     "info",
		Timestamp: "2026-12-11T12:01:00Z",
	}); err != nil {
		t.Fatalf("AppendJobLog after purge: %v", err)
	}
	logsAfter, err := st.ReadJobLogs(jobID)
	if err != nil {
		t.Fatalf("ReadJobLogs after purge: %v", err)
	}
	if len(logsAfter) != 1 || logsAfter[0].Line != "after-purge" {
		t.Fatalf("ReadJobLogs after purge = %+v, want [after-purge]", logsAfter)
	}
}

func TestSQLiteStoreRecords50B100BAndFibCPUGPUColabFilter(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenSQLite(dir)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}

	baseTime := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	job50B := config.JobRecord{
		ID:         store.NewUUIDv7(),
		Kind:       config.JobKindRun,
		State:      config.JobStateSucceeded,
		CreatedAt:  baseTime.Format(time.RFC3339Nano),
		FinishedAt: baseTime.Add(5 * time.Second).Format(time.RFC3339Nano),
		Request:    config.RunRequest{Mode: "single", N: "50000000000", Targets: []runner.TargetID{runner.FibCPUFast, runner.FibCPUGPUCUDA}, Format: "bin"},
		Results: []config.TargetExecutionResult{
			{TargetID: runner.FibCPUFast, Status: config.JobStateSucceeded, ComputeMS: floatPtr(41000.0), WallMS: 42000.0},
			{TargetID: runner.FibCPUGPUCUDA, Status: config.JobStateSucceeded, ComputeMS: floatPtr(11200.0), WallMS: 11800.0},
		},
		Parity: &config.ParityResult{Evaluated: true, Mode: "sha256", Unanimous: true},
	}

	job100BLocal := config.JobRecord{
		ID:         store.NewUUIDv7(),
		Kind:       config.JobKindRun,
		State:      config.JobStateSucceeded,
		CreatedAt:  baseTime.Add(1 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt: baseTime.Add(2 * time.Minute).Format(time.RFC3339Nano),
		Request: config.RunRequest{
			Mode:      "single",
			N:         "100000000000",
			Targets:   []runner.TargetID{runner.FibCPUGPUCUDA},
			Format:    "bin",
			FibCPUGPU: &config.FibCPUGPUOptions{Spill: "on"},
		},
		Results: []config.TargetExecutionResult{
			{TargetID: runner.FibCPUGPUCUDA, Status: config.JobStateSucceeded, ComputeMS: floatPtr(24000.0), WallMS: 24900.0},
		},
	}

	// Faster Colab 100B job must not beat local 100B record, and must be indexed with is_colab=1.
	job100BColab := config.JobRecord{
		ID:         store.NewUUIDv7(),
		Kind:       config.JobKindRun,
		State:      config.JobStateSucceeded,
		CreatedAt:  baseTime.Add(3 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt: baseTime.Add(4 * time.Minute).Format(time.RFC3339Nano),
		Request: config.RunRequest{
			Mode:      "single",
			N:         "100000000000",
			Targets:   []runner.TargetID{config.TargetColabFibCPUGPUCUDA},
			Format:    "bin",
			FibCPUGPU: &config.FibCPUGPUOptions{Colab: &config.ColabRunOptions{Accelerator: "A100", ConfirmedCUOptIn: true}},
		},
		Results: []config.TargetExecutionResult{
			{TargetID: config.TargetColabFibCPUGPUCUDA, Status: config.JobStateSucceeded, ComputeMS: floatPtr(8500.0), WallMS: 10000.0},
		},
	}

	// Exercises SQLite is_colab column populated purely from RunRequest.FibCPUGPU.Colab (0 CU, no Colab target).
	jobTypedFibCPUGPUColab := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateQueued,
		CreatedAt: baseTime.Add(5 * time.Minute).Format(time.RFC3339Nano),
		Request: config.RunRequest{
			Mode:      "single",
			N:         "1000000",
			Format:    "none",
			FibCPUGPU: &config.FibCPUGPUOptions{Colab: &config.ColabRunOptions{Accelerator: "T4", ConfirmedCUOptIn: true}},
		},
	}

	// Exercises SQLite is_colab column populated purely from map[string]any["fibcpugpu"]["colab"].
	jobMapFibCPUGPUColab := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindBench,
		State:     config.JobStateQueued,
		CreatedAt: baseTime.Add(6 * time.Minute).Format(time.RFC3339Nano),
		Request: map[string]any{
			"scales": []string{"100000000000"},
			"fibcpugpu": map[string]any{
				"colab": map[string]any{"accelerator": "A100", "confirmed_cu_optin": true},
			},
		},
	}

	for _, j := range []config.JobRecord{
		job50B,
		job100BLocal,
		job100BColab,
		jobTypedFibCPUGPUColab,
		jobMapFibCPUGPUColab,
	} {
		if err := st.SaveJob(j); err != nil {
			t.Fatalf("SaveJob(%s): %v", j.ID, err)
		}
	}

	assertSQLite := func(label string, s store.Store) {
		t.Helper()
		recs, err := s.Records()
		if err != nil {
			t.Fatalf("%s Records: %v", label, err)
		}
		if len(recs) != 2 {
			t.Fatalf("%s Records len = %d, want 2 (50B, 100B): %+v", label, len(recs), recs)
		}
		if recs[0].Scale != "50B" || recs[0].N != "50000000000" || recs[0].BestTarget != runner.FibCPUGPUCUDA || recs[0].ComputeMS != 11200.0 {
			t.Fatalf("%s record[0] = %+v, want 50B fibcpugpu:cuda 11200.0", label, recs[0])
		}
		if recs[1].Scale != "100B" || recs[1].N != "100000000000" || recs[1].BestTarget != runner.FibCPUGPUCUDA || recs[1].ComputeMS != 24000.0 {
			t.Fatalf("%s record[1] = %+v, want 100B fibcpugpu:cuda 24000.0", label, recs[1])
		}

		colabPage, err := s.QueryHistory(store.HistoryFilter{ColabOnly: true, Limit: 20})
		if err != nil {
			t.Fatalf("%s QueryHistory(ColabOnly): %v", label, err)
		}
		if colabPage.Total != 3 {
			t.Fatalf("%s ColabOnly total = %d, want 3: %+v", label, colabPage.Total, colabPage.Items)
		}
		gotIDs := make(map[string]bool, len(colabPage.Items))
		for _, item := range colabPage.Items {
			gotIDs[item.ID] = true
		}
		for _, wantID := range []string{job100BColab.ID, jobTypedFibCPUGPUColab.ID, jobMapFibCPUGPUColab.ID} {
			if !gotIDs[wantID] {
				t.Fatalf("%s ColabOnly missing expected job %s (got %v)", label, wantID, gotIDs)
			}
		}
		if gotIDs[job50B.ID] || gotIDs[job100BLocal.ID] {
			t.Fatalf("%s ColabOnly unexpectedly matched local FibCPUGPU job", label)
		}
	}

	assertSQLite("open", st)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2, err := store.OpenSQLite(dir)
	if err != nil {
		t.Fatalf("reopen SQLite: %v", err)
	}
	defer st2.Close()
	assertSQLite("reopened", st2)
}

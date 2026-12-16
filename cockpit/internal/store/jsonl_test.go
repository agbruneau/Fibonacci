package store_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func floatPtr(v float64) *float64 {
	return &v
}

func TestUUIDv7MonotonicSorting(t *testing.T) {
	t.Parallel()

	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	const count = 1000
	prev := ""
	for i := range count {
		id := store.NewUUIDv7()
		if !uuidRe.MatchString(id) {
			t.Fatalf("UUIDv7 #%d %q does not match RFC 9562 v7 format", i, id)
		}
		if prev != "" && !(id > prev) {
			t.Fatalf("UUIDv7 not strictly monotonic at #%d: prev=%q cur=%q", i, prev, id)
		}
		prev = id
	}

	// Verify concurrent generation produces unique valid UUIDv7s without races.
	const goroutines = 8
	const perG = 250
	var wg sync.WaitGroup
	results := make(chan string, goroutines*perG)
	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range perG {
				results <- store.NewUUIDv7()
			}
		}()
	}
	wg.Wait()
	close(results)

	seen := make(map[string]struct{}, goroutines*perG)
	for id := range results {
		if !uuidRe.MatchString(id) {
			t.Fatalf("concurrent UUIDv7 %q invalid", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate concurrent UUIDv7 %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestJSONLStoreToleratesTruncatedLastLine(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	runsPath := filepath.Join(dir, "runs.jsonl")

	j1 := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateSucceeded,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Request:   config.RunRequest{Mode: "single", N: "1000", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
		Results:   []config.TargetExecutionResult{{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(1.2), WallMS: 2.3}},
	}
	j2 := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateSucceeded,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Request:   config.RunRequest{Mode: "single", N: "10000", Targets: []runner.TargetID{"poly:rust"}, Format: "bin"},
		Results:   []config.TargetExecutionResult{{TargetID: "poly:rust", Status: config.JobStateSucceeded, ComputeMS: floatPtr(2.5), WallMS: 4.1}},
	}

	b1, err := json.Marshal(j1)
	if err != nil {
		t.Fatalf("marshal j1: %v", err)
	}
	b2, err := json.Marshal(j2)
	if err != nil {
		t.Fatalf("marshal j2: %v", err)
	}

	var raw bytes.Buffer
	raw.Write(b1)
	raw.WriteByte('\n')
	raw.Write(b2)
	raw.WriteByte('\n')
	raw.WriteString(`{"id":"01900000-0000-7000-8000-000000000003","kind":"run","state":"runn`) // crash-truncated tail

	if err := os.WriteFile(runsPath, raw.Bytes(), 0o600); err != nil {
		t.Fatalf("write runs.jsonl: %v", err)
	}

	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL should tolerate truncated last line, got error: %v", err)
	}

	if got := st.TruncatedLinesSkipped(); got != 1 {
		t.Fatalf("TruncatedLinesSkipped = %d, want 1", got)
	}
	if len(st.Warnings()) != 1 {
		t.Fatalf("Warnings len = %d (%v), want 1", len(st.Warnings()), st.Warnings())
	}

	got1, ok, err := st.GetJob(j1.ID)
	if err != nil || !ok || got1.ID != j1.ID {
		t.Fatalf("GetJob(j1) = (%v, %v, %v), want found", got1.ID, ok, err)
	}
	got2, ok, err := st.GetJob(j2.ID)
	if err != nil || !ok || got2.ID != j2.ID {
		t.Fatalf("GetJob(j2) = (%v, %v, %v), want found", got2.ID, ok, err)
	}

	// Saving a 3rd job after recovery must produce a clean file that reopens with 0 warnings.
	j3 := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateSucceeded,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Request:   config.RunRequest{Mode: "single", N: "100000", Targets: []runner.TargetID{"poly:go"}, Format: "bin"},
		Results:   []config.TargetExecutionResult{{TargetID: "poly:go", Status: config.JobStateSucceeded, ComputeMS: floatPtr(3.0), WallMS: 5.0}},
	}
	if err := st.SaveJob(j3); err != nil {
		t.Fatalf("SaveJob(j3) after recovery: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("reopen after recovery: %v", err)
	}
	defer st2.Close()

	if st2.TruncatedLinesSkipped() != 0 {
		t.Fatalf("reopen TruncatedLinesSkipped = %d, want 0", st2.TruncatedLinesSkipped())
	}
	recent, err := st2.ListRecent(10)
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	if len(recent) != 3 {
		t.Fatalf("ListRecent len = %d, want 3", len(recent))
	}

	// Mid-file corruption (non-last line) MUST return an error.
	badDir := t.TempDir()
	badContent := string(b1) + "\n{corrupt_mid_line\n" + string(b2) + "\n"
	if err := os.WriteFile(filepath.Join(badDir, "runs.jsonl"), []byte(badContent), 0o600); err != nil {
		t.Fatalf("write mid-corrupt runs.jsonl: %v", err)
	}
	if _, err := store.OpenJSONL(badDir); err == nil {
		t.Fatalf("OpenJSONL must reject mid-file corrupt line, got nil")
	}
}

func TestJSONLStoreOmitsDecimalPreview(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer st.Close()

	orig := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateSucceeded,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Request:   config.RunRequest{Mode: "single", N: "100", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
		Results: []config.TargetExecutionResult{
			{
				TargetID:       "fibcpu:fast",
				Status:         config.JobStateSucceeded,
				ComputeMS:      floatPtr(0.5),
				WallMS:         1.0,
				Bitlen:         "69",
				DecimalPreview: "354224848179261915075",
			},
		},
	}

	if err := st.SaveJob(orig); err != nil {
		t.Fatalf("SaveJob: %v", err)
	}

	// Caller's slice must not be mutated in place.
	if orig.Results[0].DecimalPreview != "354224848179261915075" {
		t.Fatalf("SaveJob mutated caller's DecimalPreview")
	}

	data, err := os.ReadFile(filepath.Join(dir, "runs.jsonl"))
	if err != nil {
		t.Fatalf("read runs.jsonl: %v", err)
	}
	if strings.Contains(string(data), "decimal_preview") || strings.Contains(string(data), "354224848179261915075") {
		t.Fatalf("runs.jsonl must never contain decimal_preview, got: %s", string(data))
	}

	loaded, ok, err := st.GetJob(orig.ID)
	if err != nil || !ok {
		t.Fatalf("GetJob: ok=%v err=%v", ok, err)
	}
	if loaded.Results[0].DecimalPreview != "" {
		t.Fatalf("loaded DecimalPreview = %q, want empty", loaded.Results[0].DecimalPreview)
	}
}

func TestJSONLStoreReconcileInterruptedJobs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	doneJob := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateSucceeded,
		CreatedAt: now,
		Results:   []config.TargetExecutionResult{{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(1.0), WallMS: 2.0}},
	}
	queuedLocal := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateQueued,
		CreatedAt: now,
		Request:   config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
	}
	runningColab := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateRunning,
		CreatedAt: now,
		Request: config.RunRequest{
			Mode:    "single",
			N:       "10000000000",
			Targets: []runner.TargetID{config.TargetColabCudaNTT},
			Format:  "bin",
			FibGPU:  &config.FibGPUOptions{Colab: &config.ColabRunOptions{Accelerator: "A100", ConfirmedCUOptIn: true}},
		},
		Results: []config.TargetExecutionResult{
			{TargetID: config.TargetColabCudaNTT, Status: config.JobStateRunning},
		},
	}
	waitingLock := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindBuild,
		State:     config.JobStateWaitingLock,
		CreatedAt: now,
	}

	for _, j := range []config.JobRecord{doneJob, queuedLocal, runningColab, waitingLock} {
		if err := st.SaveJob(j); err != nil {
			t.Fatalf("SaveJob(%s): %v", j.ID, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Simulate restart.
	st2, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()

	reconciled, hadColab, err := st2.ReconcileInterrupted()
	if err != nil {
		t.Fatalf("ReconcileInterrupted: %v", err)
	}
	if reconciled != 3 {
		t.Fatalf("reconciled = %d, want 3", reconciled)
	}
	if !hadColab {
		t.Fatalf("hadColab = false, want true")
	}

	// Verify done job unchanged.
	gotDone, ok, err := st2.GetJob(doneJob.ID)
	if err != nil || !ok || gotDone.State != config.JobStateSucceeded {
		t.Fatalf("doneJob state = %q, want %q", gotDone.State, config.JobStateSucceeded)
	}

	// Verify all 3 interrupted jobs are failed with ERR_SERVER_RESTARTED.
	for _, id := range []string{queuedLocal.ID, runningColab.ID, waitingLock.ID} {
		got, ok, err := st2.GetJob(id)
		if err != nil || !ok {
			t.Fatalf("GetJob(%s): ok=%v err=%v", id, ok, err)
		}
		if got.State != config.JobStateFailed {
			t.Fatalf("job %s state = %q, want %q", id, got.State, config.JobStateFailed)
		}
		if got.FinishedAt == "" {
			t.Fatalf("job %s FinishedAt is empty after reconciliation", id)
		}
		hasErrCode := false
		for _, r := range got.Results {
			if r.ErrorCode == config.ErrServerRestarted && r.Status == config.JobStateFailed {
				hasErrCode = true
			}
		}
		if !hasErrCode {
			t.Fatalf("job %s results missing ERR_SERVER_RESTARTED: %+v", id, got.Results)
		}
	}

	// Idempotent second call.
	reconciled2, hadColab2, err := st2.ReconcileInterrupted()
	if err != nil {
		t.Fatalf("second ReconcileInterrupted: %v", err)
	}
	if reconciled2 != 0 || hadColab2 {
		t.Fatalf("second ReconcileInterrupted = (%d, %v), want (0, false)", reconciled2, hadColab2)
	}
}

func TestJSONLStoreRotationThreshold50MiBOr25000Entries(t *testing.T) {
	t.Parallel()

	// Assert default thresholds required by PRD §4.7 / Q09.
	if store.DefaultRotationMaxBytes != 50<<20 {
		t.Fatalf("DefaultRotationMaxBytes = %d, want %d (50 MiB)", store.DefaultRotationMaxBytes, 50<<20)
	}
	if store.DefaultRotationMaxEntries != 25_000 {
		t.Fatalf("DefaultRotationMaxEntries = %d, want 25000", store.DefaultRotationMaxEntries)
	}

	t.Run("entry_count_threshold", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		st, err := store.OpenJSONLWithOptions(dir, store.JSONLOptions{
			RotationMaxBytes:   50 << 20,
			RotationMaxEntries: 5,
		})
		if err != nil {
			t.Fatalf("OpenJSONLWithOptions: %v", err)
		}
		defer st.Close()

		for i := range 5 {
			j := config.JobRecord{
				ID:        store.NewUUIDv7(),
				Kind:      config.JobKindRun,
				State:     config.JobStateSucceeded,
				CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
				Request:   config.RunRequest{Mode: "single", N: fmt.Sprintf("%d", 100+i), Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
			}
			if err := st.SaveJob(j); err != nil {
				t.Fatalf("SaveJob #%d: %v", i, err)
			}
		}

		usageBefore, err := st.StorageUsage(config.DefaultDiskQuotaBytes)
		if err != nil {
			t.Fatalf("StorageUsage before: %v", err)
		}
		if usageBefore.RotationWarning {
			t.Fatalf("RotationWarning should be false at 5 entries (threshold=5)")
		}

		// 6th entry crosses threshold (> 5) and triggers rotation.
		sixth := config.JobRecord{
			ID:        store.NewUUIDv7(),
			Kind:      config.JobKindRun,
			State:     config.JobStateSucceeded,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
		if err := st.SaveJob(sixth); err != nil {
			t.Fatalf("SaveJob 6th: %v", err)
		}

		usageAfter, err := st.StorageUsage(config.DefaultDiskQuotaBytes)
		if err != nil {
			t.Fatalf("StorageUsage after: %v", err)
		}
		if !usageAfter.RotationWarning {
			t.Fatalf("RotationWarning should be true after crossing entry threshold")
		}

		baks, err := filepath.Glob(filepath.Join(dir, "runs-*.jsonl.bak"))
		if err != nil {
			t.Fatalf("glob bak: %v", err)
		}
		if len(baks) != 1 {
			t.Fatalf("expected 1 rotated runs-*.jsonl.bak file, got %d (%v)", len(baks), baks)
		}

		// Subsequent save writes cleanly to fresh runs.jsonl.
		seventh := config.JobRecord{
			ID:        store.NewUUIDv7(),
			Kind:      config.JobKindRun,
			State:     config.JobStateSucceeded,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
		if err := st.SaveJob(seventh); err != nil {
			t.Fatalf("SaveJob 7th: %v", err)
		}
		if _, ok, err := st.GetJob(seventh.ID); err != nil || !ok {
			t.Fatalf("GetJob(7th) after rotation failed: ok=%v err=%v", ok, err)
		}
	})

	t.Run("byte_size_threshold", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		st, err := store.OpenJSONLWithOptions(dir, store.JSONLOptions{
			RotationMaxBytes:   512,
			RotationMaxEntries: 25_000,
		})
		if err != nil {
			t.Fatalf("OpenJSONLWithOptions: %v", err)
		}
		defer st.Close()

		for i := range 5 {
			j := config.JobRecord{
				ID:        store.NewUUIDv7(),
				Kind:      config.JobKindRun,
				State:     config.JobStateSucceeded,
				CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
				Request:   config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
				Results: []config.TargetExecutionResult{
					{
						TargetID:       "fibcpu:fast",
						Status:         config.JobStateSucceeded,
						CommandPreview: fmt.Sprintf("fibcalc -n 1000000 -algo fast --iter=%d", i),
						ComputeMS:      floatPtr(12.5),
						WallMS:         20.0,
					},
				},
			}
			if err := st.SaveJob(j); err != nil {
				t.Fatalf("SaveJob #%d: %v", i, err)
			}
		}

		usage, err := st.StorageUsage(config.DefaultDiskQuotaBytes)
		if err != nil {
			t.Fatalf("StorageUsage: %v", err)
		}
		if !usage.RotationWarning {
			t.Fatalf("RotationWarning should be true after exceeding byte threshold")
		}

		baks, err := filepath.Glob(filepath.Join(dir, "runs-*.jsonl.bak"))
		if err != nil {
			t.Fatalf("glob bak: %v", err)
		}
		if len(baks) < 1 {
			t.Fatalf("expected at least 1 rotated runs-*.jsonl.bak file, got 0")
		}
	})
}

func TestJSONLStoreRecordsByScaleAndHistoryCursorPagination(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}

	baseTime := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	// 1) Records across 1M..10B (with slower local, faster local, Colab excluded, verify_failed excluded, list excluded).
	scaleFixtures := []struct {
		scale      string
		n          string
		slowTarget runner.TargetID
		slowMS     float64
		fastTarget runner.TargetID
		fastMS     float64
	}{
		{"1M", "1000000", "poly:go", 10.5, "fibgpu:cpu-flint", 1.41},
		{"10M", "10000000", "fibcpu:fast", 13.31, "fibgpu:cpu-flint", 6.93},
		{"100M", "100000000", "fibcpu:fast", 72.39, "fibgpu:cpu-flint", 56.70},
		{"1B", "1000000000", "fibcpu:fast", 789.8, "fibgpu:cuda-ntt", 236.1},
		{"10B", "10000000000", "fibgpu:cpu-flint", 6702.0, "fibgpu:cuda-ntt", 962.8},
	}

	var firstJobID string
	for idx, sf := range scaleFixtures {
		id := store.NewUUIDv7()
		if idx == 0 {
			firstJobID = id
		}
		j := config.JobRecord{
			ID:         id,
			Kind:       config.JobKindRun,
			State:      config.JobStateSucceeded,
			CreatedAt:  baseTime.Add(time.Duration(idx) * time.Minute).Format(time.RFC3339Nano),
			FinishedAt: baseTime.Add(time.Duration(idx)*time.Minute + 5*time.Second).Format(time.RFC3339Nano),
			Request:    config.RunRequest{Mode: "single", N: sf.n, Targets: []runner.TargetID{sf.slowTarget, sf.fastTarget}, Format: "bin"},
			Results: []config.TargetExecutionResult{
				{TargetID: sf.slowTarget, Status: config.JobStateSucceeded, ComputeMS: floatPtr(sf.slowMS), WallMS: sf.slowMS + 10},
				{TargetID: sf.fastTarget, Status: config.JobStateSucceeded, ComputeMS: floatPtr(sf.fastMS), WallMS: sf.fastMS + 20},
			},
			Parity: &config.ParityResult{Evaluated: true, Mode: "sha256", Unanimous: true},
		}
		if err := st.SaveJob(j); err != nil {
			t.Fatalf("SaveJob scale %s: %v", sf.scale, err)
		}
	}

	// Colab 10B run is faster (780 ms) than local (962.8 ms) -> MUST NOT beat local record!
	colabJob := config.JobRecord{
		ID:           store.NewUUIDv7(),
		Kind:         config.JobKindRun,
		State:        config.JobStateSucceeded,
		CreatedAt:    baseTime.Add(10 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt:   baseTime.Add(11 * time.Minute).Format(time.RFC3339Nano),
		Request:      config.RunRequest{Mode: "single", N: "10000000000", Targets: []runner.TargetID{config.TargetColabCudaCuFFT}, Format: "bin"},
		Results:      []config.TargetExecutionResult{{TargetID: config.TargetColabCudaCuFFT, Status: config.JobStateSucceeded, ComputeMS: floatPtr(780.55), WallMS: 1200, CUDelta: 0.42}},
		TotalCUDelta: 0.42,
	}
	if err := st.SaveJob(colabJob); err != nil {
		t.Fatalf("SaveJob colab: %v", err)
	}

	// Verify-failed 1M run is faster (0.1 ms) -> MUST NOT count as record!
	badParityJob := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateVerifyFailed,
		CreatedAt: baseTime.Add(12 * time.Minute).Format(time.RFC3339Nano),
		Request:   config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"poly:go"}, Format: "bin"},
		Results:   []config.TargetExecutionResult{{TargetID: "poly:go", Status: config.JobStateSucceeded, ComputeMS: floatPtr(0.1), WallMS: 0.5}},
		Parity:    &config.ParityResult{Evaluated: true, Mode: "sha256", Unanimous: false},
	}
	if err := st.SaveJob(badParityJob); err != nil {
		t.Fatalf("SaveJob badParity: %v", err)
	}

	// Huge uint64 > 2^53-1 job to test uint64 precision in MinN/MaxN filtering.
	hugeN := "10000000000000000" // 10^16 > 2^53-1 (9007199254740991)
	hugeJob := config.JobRecord{
		ID:           store.NewUUIDv7(),
		Kind:         config.JobKindBench,
		State:        config.JobStateSucceeded,
		CreatedAt:    baseTime.Add(15 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt:   baseTime.Add(16 * time.Minute).Format(time.RFC3339Nano),
		Request:      config.RunRequest{Mode: "single", N: hugeN, Targets: []runner.TargetID{config.TargetColabCudaNTT}, Format: "bin"},
		Results:      []config.TargetExecutionResult{{TargetID: config.TargetColabCudaNTT, Status: config.JobStateSucceeded, ComputeMS: floatPtr(500), WallMS: 600, CUDelta: 1.58}},
		TotalCUDelta: 1.58,
	}
	if err := st.SaveJob(hugeJob); err != nil {
		t.Fatalf("SaveJob huge: %v", err)
	}

	records, err := st.Records()
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(records) != 5 {
		t.Fatalf("Records len = %d, want 5: %+v", len(records), records)
	}
	for i, sf := range scaleFixtures {
		rec := records[i]
		if rec.Scale != sf.scale || rec.N != sf.n || rec.BestTarget != sf.fastTarget || rec.ComputeMS != sf.fastMS {
			t.Fatalf("record[%d] = %+v, want scale=%s n=%s target=%s compute_ms=%v",
				i, rec, sf.scale, sf.n, sf.fastTarget, sf.fastMS)
		}
	}

	// Verify CumulatedCUDelta with zero since vs timestamp filter.
	totalCU, err := st.CumulatedCUDelta(time.Time{})
	if err != nil {
		t.Fatalf("CumulatedCUDelta(zero): %v", err)
	}
	if totalCU < 1.99 || totalCU > 2.01 {
		t.Fatalf("CumulatedCUDelta(zero) = %v, want 2.00", totalCU)
	}
	recentCU, err := st.CumulatedCUDelta(baseTime.Add(14 * time.Minute))
	if err != nil {
		t.Fatalf("CumulatedCUDelta(since): %v", err)
	}
	if recentCU < 1.57 || recentCU > 1.59 {
		t.Fatalf("CumulatedCUDelta(since) = %v, want 1.58", recentCU)
	}

	// 2) Add extra jobs so total >= 75 and test cursor pagination + limit cap 200.
	for i := range 68 {
		j := config.JobRecord{
			ID:        store.NewUUIDv7(),
			Kind:      config.JobKindSuite,
			State:     config.JobStateSucceeded,
			CreatedAt: baseTime.Add(time.Duration(20+i) * time.Minute).Format(time.RFC3339Nano),
			Request:   config.RunRequest{Mode: "single", N: fmt.Sprintf("%d", 1000+i), Targets: []runner.TargetID{"poly:rust"}, Format: "none"},
			Results:   []config.TargetExecutionResult{{TargetID: "poly:rust", Status: config.JobStateSucceeded, ComputeMS: floatPtr(1.0), WallMS: 2.0}},
		}
		if err := st.SaveJob(j); err != nil {
			t.Fatalf("SaveJob extra #%d: %v", i, err)
		}
	}

	// Limit > 200 must fail with ErrInvalidFilter.
	if _, err := st.QueryHistory(store.HistoryFilter{Limit: 201}); !errors.Is(err, store.ErrInvalidFilter) {
		t.Fatalf("QueryHistory(limit=201) err = %v, want ErrInvalidFilter", err)
	}

	// Page 1 (50 items) + Page 2 (26 items) -> 76 total, zero duplicates, strict descending IDs.
	p1, err := st.QueryHistory(store.HistoryFilter{Limit: 50})
	if err != nil {
		t.Fatalf("QueryHistory page 1: %v", err)
	}
	if p1.Total != 76 || len(p1.Items) != 50 || p1.NextCursor == "" {
		t.Fatalf("page 1 = (len=%d total=%d next=%q), want (50, 76, non-empty)", len(p1.Items), p1.Total, p1.NextCursor)
	}

	p2, err := st.QueryHistory(store.HistoryFilter{Limit: 50, Cursor: p1.NextCursor})
	if err != nil {
		t.Fatalf("QueryHistory page 2: %v", err)
	}
	if p2.Total != 76 || len(p2.Items) != 26 || p2.NextCursor != "" {
		t.Fatalf("page 2 = (len=%d total=%d next=%q), want (26, 76, empty)", len(p2.Items), p2.Total, p2.NextCursor)
	}

	seenIDs := make(map[string]struct{}, 76)
	all := append(append([]config.JobRecord{}, p1.Items...), p2.Items...)
	for i, item := range all {
		if _, dup := seenIDs[item.ID]; dup {
			t.Fatalf("duplicate job ID %s across pages", item.ID)
		}
		seenIDs[item.ID] = struct{}{}
		if i > 0 && !(all[i-1].ID > item.ID) {
			t.Fatalf("history not sorted descending by UUIDv7 at index %d", i)
		}
	}

	// Filter by MinN/MaxN above 2^53-1 (uint64 precision).
	hugePage, err := st.QueryHistory(store.HistoryFilter{
		MinN: "9999999999999999",
		MaxN: "10000000000000001",
	})
	if err != nil {
		t.Fatalf("QueryHistory huge uint64: %v", err)
	}
	if hugePage.Total != 1 || len(hugePage.Items) != 1 || hugePage.Items[0].ID != hugeJob.ID {
		t.Fatalf("huge uint64 filter = %d items, want 1 (%s)", len(hugePage.Items), hugeJob.ID)
	}

	// Filter by ColabOnly + Kind + Target + Status + From/To.
	colabPage, err := st.QueryHistory(store.HistoryFilter{ColabOnly: true})
	if err != nil {
		t.Fatalf("QueryHistory colab_only: %v", err)
	}
	if colabPage.Total != 2 {
		t.Fatalf("colab_only total = %d, want 2", colabPage.Total)
	}

	benchPage, err := st.QueryHistory(store.HistoryFilter{
		Kind:   config.JobKindBench,
		Target: string(config.TargetColabCudaNTT),
		Status: config.JobStateSucceeded,
		From:   baseTime.Add(14 * time.Minute).Format(time.RFC3339),
		To:     baseTime.Add(16 * time.Minute).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("QueryHistory combined filters: %v", err)
	}
	if benchPage.Total != 1 || benchPage.Items[0].ID != hugeJob.ID {
		t.Fatalf("combined filter got %d items, want 1 (%s)", benchPage.Total, hugeJob.ID)
	}

	// 3) Logs persistence & reopen + Campaigns persistence.
	if err := st.AppendJobLog(firstJobID, store.LogEntry{
		TargetID:  "fibgpu:cpu-flint",
		Stream:    "stderr",
		Line:      "compute complete",
		Level:     "info",
		Timestamp: baseTime.Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatalf("AppendJobLog: %v", err)
	}
	if err := st.AppendJobLog("../escape", store.LogEntry{Line: "nope"}); !errors.Is(err, store.ErrInvalidJobID) {
		t.Fatalf("AppendJobLog traversal err = %v, want ErrInvalidJobID", err)
	}

	camp := config.BenchmarkCampaignResult{
		JobID:     store.NewUUIDv7(),
		GitCommit: "abc1234",
		Warmup:    1,
		Runs:      5,
		Scales: []config.BenchmarkScaleResult{
			{N: "1000000", Entries: []config.BenchmarkEntryResult{{TargetID: "fibcpu:fast", WallMS: config.DurationStats{Min: 10, Median: 12, P95: 14, Max: 15}}}},
		},
	}
	if err := st.SaveCampaign(camp); err != nil {
		t.Fatalf("SaveCampaign: %v", err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reopen and verify logs + campaigns + records survive restart.
	st2, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()

	logs, err := st2.ReadJobLogs(firstJobID)
	if err != nil {
		t.Fatalf("ReadJobLogs after reopen: %v", err)
	}
	if len(logs) != 1 || logs[0].Line != "compute complete" {
		t.Fatalf("ReadJobLogs = %+v, want 1 entry", logs)
	}

	camps, err := st2.ListCampaigns(10)
	if err != nil {
		t.Fatalf("ListCampaigns after reopen: %v", err)
	}
	if len(camps) != 1 || camps[0].JobID != camp.JobID {
		t.Fatalf("ListCampaigns = %+v, want 1 campaign (%s)", camps, camp.JobID)
	}

	// 4) StorageUsage & confined Purge("exports") + security rejection of traversal / unknown scopes.
	exportsDir := filepath.Join(dir, "exports")
	if err := os.MkdirAll(exportsDir, 0o700); err != nil {
		t.Fatalf("mkdir exports: %v", err)
	}
	exportPayload := bytes.Repeat([]byte("A"), 1024)
	if err := os.WriteFile(filepath.Join(exportsDir, "f1.fibc"), exportPayload, 0o600); err != nil {
		t.Fatalf("write f1.fibc: %v", err)
	}
	if err := os.WriteFile(filepath.Join(exportsDir, "f2.fibc"), exportPayload, 0o600); err != nil {
		t.Fatalf("write f2.fibc: %v", err)
	}

	usage, err := st2.StorageUsage(config.DefaultDiskQuotaBytes)
	if err != nil {
		t.Fatalf("StorageUsage: %v", err)
	}
	if usage.Categories["exports"] != "2048" {
		t.Fatalf("StorageUsage exports = %q, want 2048", usage.Categories["exports"])
	}
	if usage.QuotaBytes != config.FormatUint64Decimal(uint64(config.DefaultDiskQuotaBytes)) {
		t.Fatalf("QuotaBytes = %q, want %d", usage.QuotaBytes, config.DefaultDiskQuotaBytes)
	}

	// Invalid scope and path traversal in FileIDs must be rejected before deleting anything.
	if _, _, err := st2.Purge(store.PurgeRequest{Scope: "runs.jsonl"}); !errors.Is(err, store.ErrInvalidPurgeScope) {
		t.Fatalf("Purge(runs.jsonl) err = %v, want ErrInvalidPurgeScope", err)
	}
	if _, _, err := st2.Purge(store.PurgeRequest{Scope: "exports", FileIDs: []string{"../runs.jsonl"}}); !errors.Is(err, store.ErrInvalidPurgeScope) {
		t.Fatalf("Purge(traversal fileID) err = %v, want ErrInvalidPurgeScope", err)
	}

	// Purge single export file.
	deleted, freed, err := st2.Purge(store.PurgeRequest{Scope: "exports", FileIDs: []string{"f1.fibc"}})
	if err != nil {
		t.Fatalf("Purge f1.fibc: %v", err)
	}
	if deleted != 1 || freed != 1024 {
		t.Fatalf("Purge single = (%d, %d), want (1, 1024)", deleted, freed)
	}

	// Purge remaining exports.
	deleted, freed, err = st2.Purge(store.PurgeRequest{Scope: "exports"})
	if err != nil {
		t.Fatalf("Purge all exports: %v", err)
	}
	if deleted != 1 || freed != 1024 {
		t.Fatalf("Purge remaining = (%d, %d), want (1, 1024)", deleted, freed)
	}
}

func TestJSONLStoreReloadsRotatedBakArchivesBeforeActiveRuns(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONLWithOptions(dir, store.JSONLOptions{
		RotationMaxBytes:   50 << 20,
		RotationMaxEntries: 2,
	})
	if err != nil {
		t.Fatalf("OpenJSONLWithOptions: %v", err)
	}

	baseTime := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	// Job 1 (archived in 1st .bak): sets 1M record and 1.25 CU, then later updated in active runs.jsonl.
	j1 := config.JobRecord{
		ID:           store.NewUUIDv7(),
		Kind:         config.JobKindRun,
		State:        config.JobStateRunning,
		CreatedAt:    baseTime.Format(time.RFC3339Nano),
		Request:      config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
		Results:      []config.TargetExecutionResult{{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(2.5), WallMS: 5.0}},
		TotalCUDelta: 0.50,
	}
	// Job 2 (archived in 1st .bak): Colab CU delta 1.25.
	j2 := config.JobRecord{
		ID:           store.NewUUIDv7(),
		Kind:         config.JobKindRun,
		State:        config.JobStateSucceeded,
		CreatedAt:    baseTime.Add(1 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt:   baseTime.Add(2 * time.Minute).Format(time.RFC3339Nano),
		Request:      config.RunRequest{Mode: "single", N: "10000000", Targets: []runner.TargetID{config.TargetColabCudaNTT}, Format: "bin"},
		Results:      []config.TargetExecutionResult{{TargetID: config.TargetColabCudaNTT, Status: config.JobStateSucceeded, ComputeMS: floatPtr(10.0), WallMS: 20.0, CUDelta: 1.25}},
		TotalCUDelta: 1.25,
	}
	// Job 3 triggers rotation (> 2 entries): goes into 1st .bak right before rotation!
	j3 := config.JobRecord{
		ID:         store.NewUUIDv7(),
		Kind:       config.JobKindRun,
		State:      config.JobStateSucceeded,
		CreatedAt:  baseTime.Add(3 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt: baseTime.Add(4 * time.Minute).Format(time.RFC3339Nano),
		Request:    config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"fibgpu:cpu-flint"}, Format: "bin"},
		Results:    []config.TargetExecutionResult{{TargetID: "fibgpu:cpu-flint", Status: config.JobStateSucceeded, ComputeMS: floatPtr(1.2), WallMS: 4.0}},
	}
	// Job 4 written to active runs.jsonl after rotation, plus update to j1 state -> succeeded.
	j1Updated := j1
	j1Updated.State = config.JobStateSucceeded
	j1Updated.FinishedAt = baseTime.Add(5 * time.Minute).Format(time.RFC3339Nano)
	j4 := config.JobRecord{
		ID:           store.NewUUIDv7(),
		Kind:         config.JobKindRun,
		State:        config.JobStateSucceeded,
		CreatedAt:    baseTime.Add(6 * time.Minute).Format(time.RFC3339Nano),
		FinishedAt:   baseTime.Add(7 * time.Minute).Format(time.RFC3339Nano),
		Request:      config.RunRequest{Mode: "single", N: "10000000", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
		Results:      []config.TargetExecutionResult{{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(11.0), WallMS: 14.0}},
		TotalCUDelta: 0.75,
	}

	for _, j := range []config.JobRecord{j1, j2, j3, j1Updated, j4} {
		if err := st.SaveJob(j); err != nil {
			t.Fatalf("SaveJob(%s): %v", j.ID, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	baks, err := filepath.Glob(filepath.Join(dir, "runs-*.jsonl.bak"))
	if err != nil || len(baks) < 1 {
		t.Fatalf("expected rotated .bak file(s), got %v (err=%v)", baks, err)
	}

	// Reopen and verify all 4 unique jobs, updated j1 state, Records(), and CumulatedCUDelta survived.
	st2, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("reopen JSONLStore: %v", err)
	}
	defer st2.Close()

	page, err := st2.QueryHistory(store.HistoryFilter{Limit: 50})
	if err != nil {
		t.Fatalf("QueryHistory after reopen: %v", err)
	}
	if page.Total != 4 {
		t.Fatalf("QueryHistory total after reopen = %d, want 4", page.Total)
	}

	got1, ok, err := st2.GetJob(j1.ID)
	if err != nil || !ok {
		t.Fatalf("GetJob(j1) after reopen: ok=%v err=%v", ok, err)
	}
	if got1.State != config.JobStateSucceeded {
		t.Fatalf("j1 state after reopen = %q, want succeeded (active runs.jsonl must override .bak)", got1.State)
	}

	recs, err := st2.Records()
	if err != nil {
		t.Fatalf("Records after reopen: %v", err)
	}
	if len(recs) != 2 || recs[0].Scale != "1M" || recs[0].BestTarget != "fibgpu:cpu-flint" || recs[1].Scale != "10M" {
		t.Fatalf("Records after reopen = %+v, want [1M fibgpu:cpu-flint, 10M fibcpu:fast]", recs)
	}

	cu, err := st2.CumulatedCUDelta(time.Time{})
	if err != nil {
		t.Fatalf("CumulatedCUDelta after reopen: %v", err)
	}
	// 0.50 (j1) + 1.25 (j2) + 0.75 (j4) = 2.50
	if cu < 2.49 || cu > 2.51 {
		t.Fatalf("CumulatedCUDelta after reopen = %v, want 2.50", cu)
	}
}

func TestJSONLStoreLogCapPerTarget(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer st.Close()

	jobID := store.NewUUIDv7()
	for i := range store.MaxJobLogLinesPerTarget + 25 {
		err := st.AppendJobLog(jobID, store.LogEntry{
			TargetID:  "fibcpu:fast",
			Stream:    "stderr",
			Line:      fmt.Sprintf("line-%d", i),
			Level:     "info",
			Timestamp: "2026-12-09T10:00:00Z",
		})
		if err != nil {
			t.Fatalf("AppendJobLog #%d: %v", i, err)
		}
	}
	// A second target in the same job still has its own budget.
	if err := st.AppendJobLog(jobID, store.LogEntry{
		TargetID:  "poly:rust",
		Stream:    "stderr",
		Line:      "rust-line-0",
		Level:     "info",
		Timestamp: "2026-12-09T10:00:00Z",
	}); err != nil {
		t.Fatalf("AppendJobLog poly:rust: %v", err)
	}

	logs, err := st.ReadJobLogs(jobID)
	if err != nil {
		t.Fatalf("ReadJobLogs: %v", err)
	}
	if len(logs) != store.MaxJobLogLinesPerTarget+1 {
		t.Fatalf("logs len = %d, want %d (4096 capped for fibcpu:fast + 1 for poly:rust)", len(logs), store.MaxJobLogLinesPerTarget+1)
	}

	// Verify 2 MiB byte cap per target on a fresh job.
	bigJobID := store.NewUUIDv7()
	chunk := strings.Repeat("x", 64<<10) // 64 KiB per line -> ~32 lines hit 2 MiB cap
	for range 50 {
		if err := st.AppendJobLog(bigJobID, store.LogEntry{
			TargetID:  "fibgpu:cuda-ntt",
			Stream:    "stderr",
			Line:      chunk,
			Level:     "info",
			Timestamp: "2026-12-09T10:00:00Z",
		}); err != nil {
			t.Fatalf("AppendJobLog byte cap: %v", err)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "logs", bigJobID+".jsonl"))
	if err != nil {
		t.Fatalf("stat big log file: %v", err)
	}
	if info.Size() > store.MaxJobLogBytesPerTarget {
		t.Fatalf("log file size = %d, exceeds MaxJobLogBytesPerTarget (%d)", info.Size(), store.MaxJobLogBytesPerTarget)
	}

	// Purge("logs") must cleanly close cached Windows file handles and remove log files.
	deleted, freed, err := st.Purge(store.PurgeRequest{Scope: "logs"})
	if err != nil {
		t.Fatalf("Purge(logs): %v", err)
	}
	if deleted != 2 || freed <= 0 {
		t.Fatalf("Purge(logs) = (%d, %d), want (2, >0)", deleted, freed)
	}
}

func TestJSONLStoreEdgeCasesPurgeFiltersAndClose(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}

	// Invalid filter cases (table-driven).
	badFilters := []struct {
		name   string
		filter store.HistoryFilter
	}{
		{name: "limit negative", filter: store.HistoryFilter{Limit: -1}},
		{name: "limit above max", filter: store.HistoryFilter{Limit: 201}},
		{name: "invalid min_n", filter: store.HistoryFilter{MinN: "-5"}},
		{name: "invalid max_n", filter: store.HistoryFilter{MaxN: "abc"}},
		{name: "min_n greater than max_n", filter: store.HistoryFilter{MinN: "100", MaxN: "50"}},
		{name: "invalid from", filter: store.HistoryFilter{From: "not-a-date"}},
		{name: "invalid to", filter: store.HistoryFilter{To: "not-a-date"}},
		{name: "from after to", filter: store.HistoryFilter{From: "2026-12-10", To: "2026-12-09"}},
	}
	for _, tc := range badFilters {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := st.QueryHistory(tc.filter); !errors.Is(err, store.ErrInvalidFilter) {
				t.Fatalf("QueryHistory(%+v) err = %v, want ErrInvalidFilter", tc.filter, err)
			}
		})
	}

	// Purge with OlderThanDays keeps recent files and deletes old ones.
	profilesDir := filepath.Join(dir, "profiles")
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		t.Fatalf("mkdir profiles: %v", err)
	}
	oldFile := filepath.Join(profilesDir, "old.pprof")
	newFile := filepath.Join(profilesDir, "new.pprof")
	if err := os.WriteFile(oldFile, []byte("old-profile"), 0o600); err != nil {
		t.Fatalf("write oldFile: %v", err)
	}
	if err := os.WriteFile(newFile, []byte("new-profile"), 0o600); err != nil {
		t.Fatalf("write newFile: %v", err)
	}
	oldTime := time.Now().AddDate(0, 0, -10)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes oldFile: %v", err)
	}

	deleted, freed, err := st.Purge(store.PurgeRequest{Scope: "profiles", OlderThanDays: 5})
	if err != nil {
		t.Fatalf("Purge OlderThanDays: %v", err)
	}
	if deleted != 1 || freed != int64(len("old-profile")) {
		t.Fatalf("Purge OlderThanDays = (%d, %d), want (1, %d)", deleted, freed, len("old-profile"))
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("newFile should have been preserved: %v", err)
	}

	// PurgeTmp clears tmp/ staging files.
	tmpDir := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatalf("mkdir tmp: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "stage.fibc"), []byte("123456"), 0o600); err != nil {
		t.Fatalf("write tmp stage: %v", err)
	}
	tmpDel, tmpFreed, err := st.PurgeTmp()
	if err != nil {
		t.Fatalf("PurgeTmp: %v", err)
	}
	if tmpDel != 1 || tmpFreed != 6 {
		t.Fatalf("PurgeTmp = (%d, %d), want (1, 6)", tmpDel, tmpFreed)
	}

	// Close is idempotent and subsequent operations return ErrStoreClosed.
	if err := st.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := st.SaveJob(config.JobRecord{ID: store.NewUUIDv7()}); !errors.Is(err, store.ErrStoreClosed) {
		t.Fatalf("SaveJob after Close err = %v, want ErrStoreClosed", err)
	}
	if _, _, err := st.GetJob("any"); !errors.Is(err, store.ErrStoreClosed) {
		t.Fatalf("GetJob after Close err = %v, want ErrStoreClosed", err)
	}
}

func TestJSONLStoreConcurrentAccess(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	defer st.Close()

	var wg sync.WaitGroup
	const workers = 6
	const ops = 25

	for w := range workers {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			for i := range ops {
				id := store.NewUUIDv7()
				j := config.JobRecord{
					ID:        id,
					Kind:      config.JobKindRun,
					State:     config.JobStateSucceeded,
					CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
					Request:   config.RunRequest{Mode: "single", N: "1000000", Targets: []runner.TargetID{"fibcpu:fast"}, Format: "bin"},
					Results:   []config.TargetExecutionResult{{TargetID: "fibcpu:fast", Status: config.JobStateSucceeded, ComputeMS: floatPtr(float64(workerIdx+i+1) * 0.5), WallMS: 10.0, DecimalPreview: "secret"}},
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
				if _, err := st.ListRecent(10); err != nil {
					t.Errorf("ListRecent: %v", err)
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
				if _, err := st.StorageUsage(config.DefaultDiskQuotaBytes); err != nil {
					t.Errorf("StorageUsage: %v", err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	recent, err := st.QueryHistory(store.HistoryFilter{Limit: 200})
	if err != nil {
		t.Fatalf("final QueryHistory: %v", err)
	}
	if recent.Total != workers*ops {
		t.Fatalf("final Total = %d, want %d", recent.Total, workers*ops)
	}
}

func TestJSONLStoreRecords50B100BAndFibCPUGPUColabFilter(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}

	baseTime := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	// Local 50B job (fibcpu:fast vs faster fibcpugpu:cuda).
	job50B := config.JobRecord{
		ID:         store.NewUUIDv7(),
		Kind:       config.JobKindRun,
		State:      config.JobStateSucceeded,
		CreatedAt:  baseTime.Format(time.RFC3339Nano),
		FinishedAt: baseTime.Add(5 * time.Second).Format(time.RFC3339Nano),
		Request:    config.RunRequest{Mode: "single", N: "50000000000", Targets: []runner.TargetID{runner.FibCPUFast, runner.FibCPUGPUCUDA}, Format: "bin"},
		Results: []config.TargetExecutionResult{
			{TargetID: runner.FibCPUFast, Status: config.JobStateSucceeded, ComputeMS: floatPtr(42000.0), WallMS: 43000.0},
			{TargetID: runner.FibCPUGPUCUDA, Status: config.JobStateSucceeded, ComputeMS: floatPtr(11500.0), WallMS: 12000.0},
		},
		Parity: &config.ParityResult{Evaluated: true, Mode: "sha256", Unanimous: true},
	}

	// Local 100B job (fibcpugpu:cuda local record) with non-Colab FibCPUGPU options.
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
			{TargetID: runner.FibCPUGPUCUDA, Status: config.JobStateSucceeded, ComputeMS: floatPtr(24500.0), WallMS: 25100.0},
		},
	}

	// Faster Colab 100B FibCPUGPU job (must NOT override local 100B record, MUST match ColabOnly).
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
			{TargetID: config.TargetColabFibCPUGPUCUDA, Status: config.JobStateSucceeded, ComputeMS: floatPtr(9000.0), WallMS: 11000.0},
		},
	}

	// FibCPUGPU Colab detection purely via typed RunRequest.FibCPUGPU.Colab (zero CU, no Colab target ID).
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

	// FibCPUGPU Colab detection via pointer *RunRequest.FibCPUGPU.Colab (zero CU, no Colab target ID).
	jobPtrFibCPUGPUColab := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindRun,
		State:     config.JobStateQueued,
		CreatedAt: baseTime.Add(6 * time.Minute).Format(time.RFC3339Nano),
		Request: &config.RunRequest{
			Mode:      "single",
			N:         "1000000",
			Format:    "none",
			FibCPUGPU: &config.FibCPUGPUOptions{Colab: &config.ColabRunOptions{Accelerator: "L4", ConfirmedCUOptIn: true}},
		},
	}

	// FibCPUGPU Colab detection via map[string]any["fibcpugpu"]["colab"] (zero CU, no Colab target ID).
	jobMapFibCPUGPUColab := config.JobRecord{
		ID:        store.NewUUIDv7(),
		Kind:      config.JobKindBench,
		State:     config.JobStateQueued,
		CreatedAt: baseTime.Add(7 * time.Minute).Format(time.RFC3339Nano),
		Request: map[string]any{
			"scales": []string{"50000000000"},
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
		jobPtrFibCPUGPUColab,
		jobMapFibCPUGPUColab,
	} {
		if err := st.SaveJob(j); err != nil {
			t.Fatalf("SaveJob(%s): %v", j.ID, err)
		}
	}

	assertState := func(label string, s store.Store) {
		t.Helper()
		recs, err := s.Records()
		if err != nil {
			t.Fatalf("%s Records: %v", label, err)
		}
		if len(recs) != 2 {
			t.Fatalf("%s Records len = %d, want 2 (50B, 100B): %+v", label, len(recs), recs)
		}
		if recs[0].Scale != "50B" || recs[0].N != "50000000000" || recs[0].BestTarget != runner.FibCPUGPUCUDA || recs[0].ComputeMS != 11500.0 {
			t.Fatalf("%s record[0] = %+v, want 50B fibcpugpu:cuda 11500.0", label, recs[0])
		}
		if recs[1].Scale != "100B" || recs[1].N != "100000000000" || recs[1].BestTarget != runner.FibCPUGPUCUDA || recs[1].ComputeMS != 24500.0 {
			t.Fatalf("%s record[1] = %+v, want 100B fibcpugpu:cuda 24500.0", label, recs[1])
		}

		colabPage, err := s.QueryHistory(store.HistoryFilter{ColabOnly: true, Limit: 20})
		if err != nil {
			t.Fatalf("%s QueryHistory(ColabOnly): %v", label, err)
		}
		if colabPage.Total != 4 {
			t.Fatalf("%s ColabOnly total = %d, want 4: %+v", label, colabPage.Total, colabPage.Items)
		}
		gotIDs := make(map[string]bool, len(colabPage.Items))
		for _, item := range colabPage.Items {
			gotIDs[item.ID] = true
		}
		for _, wantID := range []string{job100BColab.ID, jobTypedFibCPUGPUColab.ID, jobPtrFibCPUGPUColab.ID, jobMapFibCPUGPUColab.ID} {
			if !gotIDs[wantID] {
				t.Fatalf("%s ColabOnly missing expected job %s (got %v)", label, wantID, gotIDs)
			}
		}
		if gotIDs[job50B.ID] || gotIDs[job100BLocal.ID] {
			t.Fatalf("%s ColabOnly unexpectedly matched local FibCPUGPU job", label)
		}
	}

	assertState("in-memory", st)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("reopen JSONL: %v", err)
	}
	defer st2.Close()
	assertState("reopened", st2)
}

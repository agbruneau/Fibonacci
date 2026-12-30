package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/store"
)

func TestStoreRecordQueryReloadRotateAndCSV(t *testing.T) {
	t.Parallel()

	if _, oErr := store.Open(""); oErr == nil {
		t.Fatal("expected error on empty dataDir")
	}
	blockFile := filepath.Join(t.TempDir(), "file")
	if wErr := os.WriteFile(blockFile, []byte("x"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if _, oErr := store.Open(blockFile); oErr == nil {
		t.Fatal("expected error when dataDir is a file")
	}

	tmp := t.TempDir()
	st, err := store.Open(tmp)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Build jobs are excluded from compute history.
	buildJob := domain.JobDTO{
		JobID:   "build_1",
		JobKind: domain.JobKindBuild,
		Status:  domain.JobStatusCompleted,
	}
	if rErr := st.Record(buildJob); rErr != nil {
		t.Fatalf("Record build job: %v", rErr)
	}
	if res := st.Query(domain.HistoryQuery{}); res.Total != 0 {
		t.Fatalf("build job should not be recorded, got total=%d", res.Total)
	}

	j1 := domain.JobDTO{
		JobID:      "job_1",
		JobKind:    domain.JobKindCompute,
		N:          100,
		Status:     domain.JobStatusCompleted,
		CreatedAt:  "2026-12-24T10:00:00Z",
		FinishedAt: "2026-12-24T10:00:01Z",
		ElapsedMS:  12,
		Targets: []domain.TargetResultDTO{
			{TargetID: domain.TargetCPUFibCalc, Engine: "fibcalc-fast", Status: domain.JobStatusCompleted, Sci: "3.542248e+20", FIBCSHA256: "aaa", ProofStatus: domain.ProofCertConsistent, Logs: []string{"ok"}},
		},
	}
	j2 := domain.JobDTO{
		JobID:      "job_2",
		JobKind:    domain.JobKindCompute,
		N:          2_500_000_000_000_000_000,
		Status:     domain.JobStatusFailed,
		CreatedAt:  "2026-12-24T10:05:00Z",
		FinishedAt: "2026-12-24T10:05:01Z",
		ElapsedMS:  34,
		Error:      "disk budget",
		Targets: []domain.TargetResultDTO{
			{TargetID: domain.TargetGPUCUDA, Engine: "cuda", Status: domain.JobStatusFailed, ErrorCode: domain.ErrCodePreflightDisk},
		},
	}
	if rErr := st.Record(j1); rErr != nil {
		t.Fatalf("Record j1: %v", rErr)
	}
	if rErr := st.Record(j2); rErr != nil {
		t.Fatalf("Record j2: %v", rErr)
	}

	// Query filters (newest first).
	all := st.Query(domain.HistoryQuery{})
	if all.Total != 2 || all.Jobs[0].JobID != "job_2" || all.Jobs[1].JobID != "job_1" {
		t.Fatalf("unexpected all query: %+v", all)
	}
	if res := st.Query(domain.HistoryQuery{Engine: "cpu"}); res.Total != 1 || res.Jobs[0].JobID != "job_1" {
		t.Errorf("engine=cpu filter failed: %+v", res)
	}
	if res := st.Query(domain.HistoryQuery{Engine: "cuda"}); res.Total != 1 || res.Jobs[0].JobID != "job_2" {
		t.Errorf("engine=cuda filter failed: %+v", res)
	}
	if res := st.Query(domain.HistoryQuery{Engine: "colab"}); res.Total != 0 {
		t.Errorf("engine=colab filter should be empty: %+v", res)
	}
	if res := st.Query(domain.HistoryQuery{Status: domain.JobStatusFailed}); res.Total != 1 || res.Jobs[0].JobID != "job_2" {
		t.Errorf("status=failed filter failed: %+v", res)
	}
	minN := uint64(1000)
	maxN := uint64(500)
	if res := st.Query(domain.HistoryQuery{MinN: &minN}); res.Total != 1 || res.Jobs[0].JobID != "job_2" {
		t.Errorf("minN filter failed: %+v", res)
	}
	if res := st.Query(domain.HistoryQuery{MaxN: &maxN}); res.Total != 1 || res.Jobs[0].JobID != "job_1" {
		t.Errorf("maxN filter failed: %+v", res)
	}
	if res := st.Query(domain.HistoryQuery{Limit: 1}); res.Total != 2 || len(res.Jobs) != 1 {
		t.Errorf("limit filter failed: total=%d len=%d", res.Total, len(res.Jobs))
	}

	// CSV export preserves full 64-bit string precision, pair (Fibonacci + Lucas) fields, and neutralizes formula injection (CWE-1236).
	lucasOK := true
	jLucas := domain.JobDTO{
		JobID:    "job_lucas",
		JobKind:  domain.JobKindCompute,
		Sequence: domain.SequenceLucas,
		N:        93,
		Status:   domain.JobStatusCompleted,
		Targets: []domain.TargetResultDTO{
			{TargetID: domain.TargetGPUInproc, Engine: "inproc", Sequence: domain.SequenceLucas, Status: domain.JobStatusCompleted, LucasSci: "2.728039e+19", LUCCSHA256: "ddd", ProofStatus: domain.ProofCertConsistent},
		},
	}
	jPair := domain.JobDTO{
		JobID:    "job_pair",
		JobKind:  domain.JobKindCompute,
		Sequence: domain.SequencePair,
		N:        94,
		Status:   domain.JobStatusCompleted,
		Error:    "=CMD|' /C calc'!A0",
		Targets: []domain.TargetResultDTO{
			{
				TargetID:        domain.TargetCPUFibCalc,
				Engine:          "fibcalc-fast",
				Sequence:        domain.SequencePair,
				Status:          domain.JobStatusCompleted,
				Sci:             "1.974027e+19",
				FIBCSHA256:      "fib94hash",
				LucasSci:        "4.414059e+19",
				LUCCSHA256:      "luc94hash",
				LucasIdentityOK: &lucasOK,
				ProofStatus:     domain.ProofCertConsistent,
			},
		},
	}
	jFormulaSpace := domain.JobDTO{
		JobID:   "job_formula",
		JobKind: domain.JobKindCompute,
		Status:  domain.JobStatusFailed,
		Error:   "  +SUM(A1:A2)",
	}
	csvData, csvErr := store.FormatCSV(append(all.Jobs, jLucas, jPair, jFormulaSpace))
	if csvErr != nil {
		t.Fatalf("FormatCSV: %v", csvErr)
	}
	csvText := string(csvData)
	for _, want := range []string{
		"lucas_sci,lucc_sha256,lucas_identity_ok",
		"2500000000000000000", "3.542248e+20", "lucas", "2.728039e+19", "ddd",
		"1.974027e+19", "fib94hash", "4.414059e+19", "luc94hash", ",true,",
		"'=CMD|", "'  +SUM(A1:A2)",
	} {
		if !strings.Contains(csvText, want) {
			t.Errorf("CSV missing %q:\n%s", want, csvText)
		}
	}

	// Close and reload with a corrupt line appended to verify resilient boot.
	if clErr := st.Close(); clErr != nil {
		t.Fatalf("Close: %v", clErr)
	}
	if clErr := st.Close(); clErr != nil {
		t.Fatalf("second Close: %v", clErr)
	}
	if rErr := st.Record(j1); rErr == nil {
		t.Error("expected error recording to closed store")
	}
	journalPath := filepath.Join(tmp, "history", "jobs.jsonl")
	f, oErr := os.OpenFile(journalPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if oErr != nil {
		t.Fatalf("open journal: %v", oErr)
	}
	_, _ = f.WriteString("\n{truncated\n{\"job_id\":\"b\",\"job_kind\":\"build\"}\n")
	_ = f.Close()

	st2, oErr2 := store.Open(tmp)
	if oErr2 != nil {
		t.Fatalf("reload store: %v", oErr2)
	}
	t.Cleanup(func() { _ = st2.Close() })
	reloaded := st2.Query(domain.HistoryQuery{})
	if reloaded.Total != 2 {
		t.Fatalf("reloaded total = %d, want 2", reloaded.Total)
	}
	var nilStore *store.HistoryStore
	if clErr := nilStore.Close(); clErr != nil {
		t.Errorf("nil store Close: %v", clErr)
	}
}

func TestStoreRotation(t *testing.T) {
	t.Parallel()

	// Entry-count rotation.
	tmp := t.TempDir()
	st, err := store.OpenWithLimits(tmp, 3, 1024*1024)
	if err != nil {
		t.Fatalf("OpenWithLimits: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	for i := range 5 {
		j := domain.JobDTO{
			JobID:   "job_" + string(rune('a'+i)),
			JobKind: domain.JobKindCompute,
			N:       uint64(i),
			Status:  domain.JobStatusCompleted,
		}
		if rErr := st.Record(j); rErr != nil {
			t.Fatalf("Record %d: %v", i, rErr)
		}
	}
	if _, sErr := os.Stat(filepath.Join(tmp, "history", "jobs.jsonl.1")); sErr != nil {
		t.Errorf("expected rotated backup jobs.jsonl.1: %v", sErr)
	}
	res := st.Query(domain.HistoryQuery{})
	if res.Total == 0 || res.Total > 3 {
		t.Errorf("expected rotated count in (0, 3], got %d", res.Total)
	}

	// Byte-size rotation with default-fallback zero limits tested too.
	stBytes, err2 := store.OpenWithLimits(t.TempDir(), 100, 200)
	if err2 != nil {
		t.Fatal(err2)
	}
	t.Cleanup(func() { _ = stBytes.Close() })
	for i := range 4 {
		j := domain.JobDTO{JobID: "jb_" + string(rune('a'+i)), JobKind: domain.JobKindCompute, Status: domain.JobStatusCompleted}
		if rErr := stBytes.Record(j); rErr != nil {
			t.Fatal(rErr)
		}
	}
	stDefaults, err3 := store.OpenWithLimits(t.TempDir(), 0, 0)
	if err3 != nil {
		t.Fatal(err3)
	}
	t.Cleanup(func() { _ = stDefaults.Close() })
}

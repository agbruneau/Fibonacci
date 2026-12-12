package store_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func sampleEnvProvenance() *config.EnvProvenance {
	return &config.EnvProvenance{
		HostOS:       "windows",
		HostArch:     "amd64",
		CPUModel:     "AMD Ryzen 9 9950X",
		CPUCores:     32,
		RAMGiB:       64.0,
		GPUName:      "NVIDIA GeForce RTX 5080 Laptop GPU",
		GPUVRAMMiB:   16303,
		GitCommit:    "0123456789abcdef",
		GitDirty:     true,
		StaleTargets: []string{"fibcpu:fast"},
		Toolchains: map[string]string{
			"go":    "go1.26.0",
			"rustc": "rustc 1.85.0",
		},
	}
}

func TestExportBenchmarkCampaignJSONMarkdownCSVWithProvenance(t *testing.T) {
	t.Parallel()

	prov := sampleEnvProvenance()
	jobID := store.NewUUIDv7()
	camp := config.BenchmarkCampaignResult{
		JobID:         jobID,
		CreatedAt:     "2026-12-12T10:00:00Z",
		GitCommit:     prov.GitCommit,
		GitDirty:      prov.GitDirty,
		EnvProvenance: prov,
		Warmup:        1,
		Runs:          5,
		Scales: []config.BenchmarkScaleResult{
			{
				N: "1000000",
				Parity: &config.ParityResult{
					Evaluated: true,
					Mode:      "sha256",
					Unanimous: true,
					Value:     "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
				},
				Entries: []config.BenchmarkEntryResult{
					{
						TargetID: runner.FibCPUFast,
						ComputeMS: &config.DurationStats{
							Min: 1.8, Median: 2.1, P95: 2.5, Max: 2.6,
						},
						WallMS:  config.DurationStats{Min: 5.0, Median: 5.5, P95: 6.0, Max: 6.2},
						CUDelta: 0,
					},
					{
						TargetID: runner.PolyRust,
						ComputeMS: &config.DurationStats{
							Min: 1.5, Median: 1.7, P95: 1.9, Max: 2.0,
						},
						WallMS:  config.DurationStats{Min: 4.0, Median: 4.2, P95: 4.5, Max: 4.7},
						CUDelta: 0,
					},
				},
			},
		},
	}

	// Simulate legacy benchmark job record with empty Results & nil ExtraResult, resolved via campaigns map.
	legacyJob := config.JobRecord{
		ID:            jobID,
		Kind:          config.JobKindBench,
		State:         config.JobStateSucceeded,
		CreatedAt:     "2026-12-12T10:00:00Z",
		FinishedAt:    "2026-12-12T10:00:10Z",
		GitCommit:     prov.GitCommit,
		GitDirty:      prov.GitDirty,
		EnvProvenance: prov,
		Results:       nil,
		Parity: &config.ParityResult{
			Evaluated: true,
			Mode:      "sha256",
			Unanimous: true,
			Value:     "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
		},
	}
	campMap := map[string]config.BenchmarkCampaignResult{jobID: camp}

	// 1. JSON export must embed campaign + env_provenance.
	var jsonBuf bytes.Buffer
	if err := store.ExportHistoryWithCampaigns(&jsonBuf, []config.JobRecord{legacyJob}, campMap, "json"); err != nil {
		t.Fatalf("ExportHistoryWithCampaigns(json): %v", err)
	}
	var decoded []config.JobRecord
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal json export: %v", err)
	}
	if len(decoded) != 1 || decoded[0].EnvProvenance == nil || decoded[0].EnvProvenance.CPUModel != prov.CPUModel {
		t.Fatalf("JSON export missing EnvProvenance: %+v", decoded)
	}
	if decoded[0].ExtraKind != config.ExtraKindBenchmarkCampaign || len(decoded[0].ExtraResult) == 0 {
		t.Fatalf("JSON export missing embedded campaign payload: %+v", decoded[0])
	}
	var decodedCamp config.BenchmarkCampaignResult
	if err := json.Unmarshal(decoded[0].ExtraResult, &decodedCamp); err != nil {
		t.Fatalf("unmarshal campaign extra_result: %v", err)
	}
	if len(decodedCamp.Scales) != 1 || len(decodedCamp.Scales[0].Entries) != 2 {
		t.Fatalf("unexpected exported campaign scales: %+v", decodedCamp)
	}

	// 2. Markdown export must contain full campaign table (no dummy '-' target) + EnvProvenance.
	var mdBuf bytes.Buffer
	if err := store.ExportHistoryWithCampaigns(&mdBuf, []config.JobRecord{legacyJob}, campMap, "md"); err != nil {
		t.Fatalf("ExportHistoryWithCampaigns(md): %v", err)
	}
	md := mdBuf.String()
	if strings.Contains(md, "| bench:"+jobID+" | - |") {
		t.Fatalf("Markdown export must not emit empty '-' target benchmark row:\n%s", md)
	}
	for _, want := range []string{
		"## Benchmark Campaigns",
		"1000000",
		"fibcpu:fast",
		"poly:rust",
		"2.100",
		"2.500",
		"5.500",
		"ok",
		"## Environment Provenance",
		"AMD Ryzen 9 9950X",
		"NVIDIA GeForce RTX 5080 Laptop GPU",
		"0123456789abcdef",
		"go=go1.26.0",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown export missing %q:\n%s", want, md)
		}
	}

	// 3. CSV export must contain 1 row per (scale, entry) with median/p95/wall/cu/parity + provenance.
	var csvBuf bytes.Buffer
	if err := store.ExportHistoryWithCampaigns(&csvBuf, []config.JobRecord{legacyJob}, campMap, "csv"); err != nil {
		t.Fatalf("ExportHistoryWithCampaigns(csv): %v", err)
	}
	rows, err := csv.NewReader(&csvBuf).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("CSV rows = %d, want 3 (header + 2 entries)", len(rows))
	}
	col := make(map[string]int, len(rows[0]))
	for i, h := range rows[0] {
		col[h] = i
	}
	if rows[1][col["n"]] != "1000000" || rows[1][col["target_id"]] != "fibcpu:fast" {
		t.Fatalf("row1 scale/target = (%q, %q)", rows[1][col["n"]], rows[1][col["target_id"]])
	}
	if rows[1][col["compute_ms"]] != "2.100" || rows[1][col["compute_ms_p95"]] != "2.500" || rows[1][col["wall_ms"]] != "5.500" {
		t.Fatalf("row1 stats = compute=%q p95=%q wall=%q", rows[1][col["compute_ms"]], rows[1][col["compute_ms_p95"]], rows[1][col["wall_ms"]])
	}
	if rows[1][col["parity_unanimous"]] != "true" {
		t.Fatalf("row1 parity_unanimous = %q, want true", rows[1][col["parity_unanimous"]])
	}
	if rows[1][col["cpu_model"]] != prov.CPUModel || rows[1][col["gpu_name"]] != prov.GPUName || rows[1][col["git_commit"]] != prov.GitCommit {
		t.Fatalf("row1 provenance mismatch: cpu=%q gpu=%q git=%q", rows[1][col["cpu_model"]], rows[1][col["gpu_name"]], rows[1][col["git_commit"]])
	}
}

func TestEnvProvenanceAndIndicatorsO1PersistenceJSONLSQLiteAndBackwardCompat(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// Write a legacy runs.jsonl line WITHOUT env_provenance or indicators_o1 to verify 100% backward compatibility.
	legacyID := store.NewUUIDv7()
	legacyLine := `{"id":"` + legacyID + `","kind":"run","state":"succeeded","created_at":"2026-12-01T00:00:00Z","request":{"mode":"single","n":"10","targets":["fibcpu:fast"],"format":"bin"},"results":[{"target_id":"fibcpu:fast","status":"succeeded","exit_code":0,"command_preview":"fibcalc","compute_ms":0.5,"verify_ms":0.1,"wall_ms":1.0,"bitlen":"6","cu_delta":0}],"total_cu_delta":0}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "runs.jsonl"), []byte(legacyLine), 0o600); err != nil {
		t.Fatalf("write legacy runs.jsonl: %v", err)
	}

	js, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("OpenJSONL: %v", err)
	}
	gotLegacy, ok, err := js.GetJob(legacyID)
	if err != nil || !ok {
		t.Fatalf("legacy GetJob = (%v, %v)", ok, err)
	}
	if gotLegacy.EnvProvenance != nil || gotLegacy.Results[0].IndicatorsO1 != nil {
		t.Fatalf("legacy record should decode nil optional fields, got %+v", gotLegacy)
	}

	prov := sampleEnvProvenance()
	ind := config.ComputeIndicatorsO1(1_000_000, 694_241, 2.5)
	cms := 2.5
	newID := store.NewUUIDv7()
	job := config.JobRecord{
		ID:            newID,
		Kind:          config.JobKindRun,
		State:         config.JobStateSucceeded,
		CreatedAt:     "2026-12-12T12:00:00Z",
		GitCommit:     prov.GitCommit,
		GitDirty:      prov.GitDirty,
		EnvProvenance: prov,
		Request: config.RunRequest{
			Mode:    "single",
			N:       "1000000",
			Targets: []runner.TargetID{runner.FibCPUFast},
			Format:  "bin",
		},
		Results: []config.TargetExecutionResult{
			{
				TargetID:     runner.FibCPUFast,
				Status:       config.JobStateSucceeded,
				ComputeMS:    &cms,
				WallMS:       5.0,
				Bitlen:       "694241",
				IndicatorsO1: &ind,
			},
		},
	}
	if err := js.SaveJob(job); err != nil {
		t.Fatalf("JSONL SaveJob: %v", err)
	}

	campID := store.NewUUIDv7()
	camp := config.BenchmarkCampaignResult{
		JobID:         campID,
		CreatedAt:     "2026-12-12T12:05:00Z",
		GitCommit:     prov.GitCommit,
		GitDirty:      prov.GitDirty,
		EnvProvenance: prov,
		Warmup:        1,
		Runs:          3,
		Scales: []config.BenchmarkScaleResult{
			{
				N: "100000",
				Parity: &config.ParityResult{
					Evaluated: true,
					Mode:      "sha256",
					Unanimous: true,
					Value:     "1111",
				},
				Entries: []config.BenchmarkEntryResult{
					{TargetID: runner.PolyRust, WallMS: config.DurationStats{Min: 1, Median: 2, P95: 3, Max: 3}},
				},
			},
		},
	}
	if err := js.SaveCampaign(camp); err != nil {
		t.Fatalf("JSONL SaveCampaign: %v", err)
	}
	if err := js.Close(); err != nil {
		t.Fatalf("JSONL Close: %v", err)
	}

	// Re-open JSONL and verify round-trip.
	js2, err := store.OpenJSONL(dir)
	if err != nil {
		t.Fatalf("reopen JSONL: %v", err)
	}
	gotJob, ok, err := js2.GetJob(newID)
	if err != nil || !ok || gotJob.EnvProvenance == nil || gotJob.EnvProvenance.CPUModel != prov.CPUModel {
		t.Fatalf("JSONL reload EnvProvenance failed: ok=%v err=%v job=%+v", ok, err, gotJob)
	}
	if len(gotJob.Results) != 1 || gotJob.Results[0].IndicatorsO1 == nil || gotJob.Results[0].IndicatorsO1.EstimatedDigits != 208_988 {
		t.Fatalf("JSONL reload IndicatorsO1 failed: %+v", gotJob.Results)
	}
	camps, err := js2.ListCampaigns(10)
	if err != nil || len(camps) != 1 || camps[0].EnvProvenance == nil || camps[0].Scales[0].Parity == nil || !camps[0].Scales[0].Parity.Unanimous {
		t.Fatalf("JSONL reload campaign failed: err=%v camps=%+v", err, camps)
	}
	_ = js2.Close()

	// Migrate JSONL -> SQLite and verify round-trip in SQLiteStore.
	sq, err := store.OpenSQLite(dir)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = sq.Close() }()

	stats, err := store.MigrateJSONLToSQLite(dir, sq)
	if err != nil {
		t.Fatalf("MigrateJSONLToSQLite: %v", err)
	}
	if stats.JobsImported != 2 || stats.CampaignsImported != 1 {
		t.Fatalf("unexpected migration stats: %+v", stats)
	}

	sqJob, ok, err := sq.GetJob(newID)
	if err != nil || !ok || sqJob.EnvProvenance == nil || sqJob.EnvProvenance.GPUVRAMMiB != 16303 {
		t.Fatalf("SQLite GetJob EnvProvenance failed: ok=%v err=%v job=%+v", ok, err, sqJob)
	}
	if sqJob.Results[0].IndicatorsO1 == nil || sqJob.Results[0].IndicatorsO1.DoublingSteps != 20 {
		t.Fatalf("SQLite GetJob IndicatorsO1 failed: %+v", sqJob.Results[0].IndicatorsO1)
	}
	sqCamps, err := sq.ListCampaigns(10)
	if err != nil || len(sqCamps) != 1 || sqCamps[0].EnvProvenance == nil || sqCamps[0].EnvProvenance.Toolchains["rustc"] != "rustc 1.85.0" {
		t.Fatalf("SQLite ListCampaigns failed: err=%v camps=%+v", err, sqCamps)
	}
}

package store_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func sampleExportJobs() []config.JobRecord {
	return []config.JobRecord{
		{
			ID:         "01950000-0000-7000-8000-000000000001",
			Kind:       config.JobKindRun,
			State:      config.JobStateSucceeded,
			CreatedAt:  "2026-12-09T10:00:00Z",
			FinishedAt: "2026-12-09T10:00:02Z",
			Request: config.RunRequest{
				Mode:    "single",
				N:       "10000000000000000", // 10^16 > 2^53-1 to test uint64 string fidelity
				Targets: []runner.TargetID{"fibcpu:fast", "poly:rust"},
				Format:  "bin",
			},
			Results: []config.TargetExecutionResult{
				{
					TargetID:       "fibcpu:fast",
					Status:         config.JobStateSucceeded,
					CommandPreview: `FibCPU/fibcalc.exe -n 10000000000000000 -algo fast -format bin -o "C:\out,1\fib.fibc"`,
					ComputeMS:      floatPtr(123.456),
					VerifyMS:       floatPtr(12.345),
					WallMS:         150.789,
					Bitlen:         "6942419136",
					NumLimbs:       "108475299",
					SHA256:         "725499faec5b1234567890abcdef1234567890abcdef1234567890abcdef1234",
					Sci:            "1.413521e+2089876402",
					DecimalPreview: "must-never-appear-in-export",
					CUDelta:        0,
				},
				{
					TargetID:       "poly:rust",
					Status:         config.JobStateFailed,
					ErrorCode:      config.ErrTimeout,
					ErrorMessage:   "deadline exceeded",
					CommandPreview: "FibPolyglotte/rust/target/release/fib.exe 10000000000000000 --format bin",
					ComputeMS:      nil,
					VerifyMS:       nil,
					WallMS:         300000.0,
					CUDelta:        0,
				},
			},
			Parity: &config.ParityResult{
				Evaluated: true,
				Mode:      "sha256",
				Unanimous: true,
				Value:     "725499faec5b1234567890abcdef1234567890abcdef1234567890abcdef1234",
			},
		},
		{
			ID:           "01950000-0000-7000-8000-000000000002",
			Kind:         config.JobKindBuild,
			State:        config.JobStateCanceled,
			CreatedAt:    "2026-12-09T11:00:00Z",
			FinishedAt:   "2026-12-09T11:00:05Z",
			Results:      nil,
			TotalCUDelta: 0.25,
		},
	}
}

func TestExportHistoryJSON(t *testing.T) {
	t.Parallel()

	jobs := sampleExportJobs()
	var buf bytes.Buffer
	if err := store.ExportHistory(&buf, jobs, "json"); err != nil {
		t.Fatalf("ExportHistory(json): %v", err)
	}

	raw := buf.String()
	if strings.Contains(raw, "decimal_preview") || strings.Contains(raw, "must-never-appear-in-export") {
		t.Fatalf("JSON export must omit decimal_preview, got:\n%s", raw)
	}
	if !strings.Contains(raw, `"10000000000000000"`) {
		t.Fatalf("JSON export must keep uint64 N as string, got:\n%s", raw)
	}

	var decoded []config.JobRecord
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal exported JSON: %v", err)
	}
	if len(decoded) != 2 {
		t.Fatalf("decoded len = %d, want 2", len(decoded))
	}
	if decoded[0].ID != jobs[0].ID || decoded[0].Results[0].Bitlen != "6942419136" {
		t.Fatalf("unexpected decoded[0]: %+v", decoded[0])
	}
	// Original caller slice must not have been mutated.
	if jobs[0].Results[0].DecimalPreview != "must-never-appear-in-export" {
		t.Fatalf("ExportHistory mutated caller's DecimalPreview")
	}
}

func TestExportHistoryCSV(t *testing.T) {
	t.Parallel()

	jobs := sampleExportJobs()
	// Include a newline in command_preview to verify RFC 4180 escaping.
	jobs[0].Results[0].CommandPreview = "fibcalc -n 10000000000000000 -o \"a,b\"\n--extra"

	var buf bytes.Buffer
	if err := store.ExportHistory(&buf, jobs, "csv"); err != nil {
		t.Fatalf("ExportHistory(csv): %v", err)
	}

	records, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatalf("parse exported CSV (RFC 4180): %v", err)
	}
	// Header + 2 target rows from job 0 + 1 summary row from job 1 = 4 rows.
	if len(records) != 4 {
		t.Fatalf("CSV row count = %d, want 4", len(records))
	}

	header := records[0]
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[h] = i
	}
	requiredCols := []string{
		"job_id", "kind", "job_state", "created_at", "finished_at", "n",
		"target_id", "target_status", "error_code", "compute_ms", "verify_ms",
		"wall_ms", "bitlen", "num_limbs", "sha256", "sci", "cu_delta",
		"parity_unanimous", "command_preview",
	}
	for _, col := range requiredCols {
		if _, ok := colIdx[col]; !ok {
			t.Fatalf("CSV header missing required column %q (got %v)", col, header)
		}
	}

	row1 := records[1]
	if row1[colIdx["n"]] != "10000000000000000" {
		t.Fatalf("row1 n = %q, want 10000000000000000", row1[colIdx["n"]])
	}
	if row1[colIdx["bitlen"]] != "6942419136" || row1[colIdx["num_limbs"]] != "108475299" {
		t.Fatalf("row1 bitlen/num_limbs = (%q, %q)", row1[colIdx["bitlen"]], row1[colIdx["num_limbs"]])
	}
	if row1[colIdx["compute_ms"]] != "123.456" {
		t.Fatalf("row1 compute_ms = %q, want 123.456", row1[colIdx["compute_ms"]])
	}
	if row1[colIdx["parity_unanimous"]] != "true" {
		t.Fatalf("row1 parity_unanimous = %q, want true", row1[colIdx["parity_unanimous"]])
	}
	if row1[colIdx["command_preview"]] != jobs[0].Results[0].CommandPreview {
		t.Fatalf("row1 command_preview roundtrip mismatch: got %q, want %q", row1[colIdx["command_preview"]], jobs[0].Results[0].CommandPreview)
	}

	// Row 2 has nil ComputeMS and ERR_TIMEOUT.
	row2 := records[2]
	if row2[colIdx["compute_ms"]] != "" || row2[colIdx["error_code"]] != string(config.ErrTimeout) {
		t.Fatalf("row2 compute_ms=%q error_code=%q, want empty and ERR_TIMEOUT", row2[colIdx["compute_ms"]], row2[colIdx["error_code"]])
	}

	// Row 3 is the 0-result job.
	row3 := records[3]
	if row3[colIdx["job_id"]] != jobs[1].ID || row3[colIdx["job_state"]] != config.JobStateCanceled {
		t.Fatalf("row3 job summary mismatch: %v", row3)
	}
}

func TestExportHistoryMarkdown(t *testing.T) {
	t.Parallel()

	jobs := sampleExportJobs()
	var buf bytes.Buffer
	if err := store.ExportHistory(&buf, jobs, "md"); err != nil {
		t.Fatalf("ExportHistory(md): %v", err)
	}

	md := buf.String()
	// Exact ReportRecorder header contract.
	wantHeader := "| Test | Target | N | Bitlen | SHA256 | Sci | Duration (ms) | Status |"
	if !strings.Contains(md, wantHeader) {
		t.Fatalf("Markdown export missing ReportRecorder header %q:\n%s", wantHeader, md)
	}
	// SHA256 prefix truncated to 16 chars inside backticks by ReportRecorder.
	if !strings.Contains(md, "`725499faec5b1234`") {
		t.Fatalf("Markdown export missing 16-char SHA256 prefix:\n%s", md)
	}
	if !strings.Contains(md, "10000000000000000") || !strings.Contains(md, "6942419136") {
		t.Fatalf("Markdown export missing uint64 N/Bitlen:\n%s", md)
	}
	if !strings.Contains(md, "fibcpu:fast") || !strings.Contains(md, "ERR_TIMEOUT") {
		t.Fatalf("Markdown export missing target/error status:\n%s", md)
	}
	// Equivalent CLI command section included.
	if !strings.Contains(md, "FibCPU/fibcalc.exe") {
		t.Fatalf("Markdown export missing equivalent CLI command preview:\n%s", md)
	}
}

func TestExportHistoryEmptyAndInvalidFormats(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"json", "csv", "md"} {
		t.Run("empty_"+format, func(t *testing.T) {
			var buf bytes.Buffer
			if err := store.ExportHistory(&buf, nil, format); err != nil {
				t.Fatalf("ExportHistory(nil, %q): %v", format, err)
			}
			switch format {
			case "json":
				if strings.TrimSpace(buf.String()) != "[]" {
					t.Fatalf("empty json = %q, want []", buf.String())
				}
			case "csv":
				rows, err := csv.NewReader(&buf).ReadAll()
				if err != nil || len(rows) != 1 {
					t.Fatalf("empty csv rows=%d err=%v, want 1 header row", len(rows), err)
				}
			case "md":
				if !strings.Contains(buf.String(), "| Test | Target | N | Bitlen | SHA256 | Sci | Duration (ms) | Status |") {
					t.Fatalf("empty md missing header: %s", buf.String())
				}
			}
		})
	}

	for _, bad := range []string{"", "xml", "txt", "markdown", "pdf"} {
		t.Run("invalid_"+bad, func(t *testing.T) {
			var buf bytes.Buffer
			if err := store.ExportHistory(&buf, nil, bad); !errors.Is(err, store.ErrInvalidExportFormat) {
				t.Fatalf("ExportHistory(%q) err = %v, want ErrInvalidExportFormat", bad, err)
			}
		})
	}

	if err := store.ExportHistory(nil, nil, "json"); err == nil {
		t.Fatalf("ExportHistory(nil writer) should fail")
	}
}

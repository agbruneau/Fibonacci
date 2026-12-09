package fibgpu

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestFibGPULocalBenchParsesJSONAndAuditReport(t *testing.T) {
	t.Parallel()

	disc, fs, _ := setupTestFibGPURepo(t, "linux")

	var capturedSpec proc.CommandSpec
	fakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		capturedSpec = spec
		if stdoutHandler != nil {
			benchJSON := `{"schema_version":2,"engine":"cuda-ntt","target":"local","accelerator":"local","warmup":1,"runs":5,"cu_before":null,"cu_after":null,"cu_delta":0,"results":[{"n":1000000,"verified":true,"compute_ms":{"min":1.1,"median":1.3,"p95":1.5,"max":1.6},"wall_ms":{"min":10.0,"median":11.0,"p95":12.0,"max":13.0}},{"n":10000000,"verified":true,"compute_ms":{"min":5.0,"median":5.5,"p95":6.0,"max":6.2},"wall_ms":{"min":20.0,"median":22.0,"p95":25.0,"max":26.0}}]}`
			_ = stdoutHandler(strings.NewReader(benchJSON))
		}
		return proc.ExecResult{ExitCode: 0, Duration: 40 * time.Millisecond}, nil
	}

	adp := NewAdapterWithDeps(disc, fs, "linux", fakeRun, nil)
	campaign, auditText, err := adp.RunLocalBenchForEngine(
		t.Context(),
		"bench-job-1",
		"cuda-ntt",
		[]string{"1000000", "10000000"},
		1,
		5,
		config.FibGPUOptions{NoFibCPU: true},
		nil,
	)
	if err != nil {
		t.Fatalf("RunLocalBenchForEngine: %v", err)
	}

	if capturedSpec.IsWSL {
		t.Error("expected native Linux execution (IsWSL=false)")
	}
	if campaign.JobID != "bench-job-1" || campaign.Warmup != 1 || campaign.Runs != 5 || len(campaign.Scales) != 2 {
		t.Fatalf("unexpected campaign summary: %+v", campaign)
	}
	if campaign.Scales[0].N != "1000000" || campaign.Scales[0].Entries[0].TargetID != runner.FibGPUCudaNTT {
		t.Errorf("unexpected scale[0]: %+v", campaign.Scales[0])
	}
	if campaign.Scales[0].Entries[0].ComputeMS == nil || campaign.Scales[0].Entries[0].ComputeMS.Median != 1.3 {
		t.Errorf("unexpected scale[0] compute_ms: %+v", campaign.Scales[0].Entries[0].ComputeMS)
	}
	if campaign.Scales[0].Entries[0].CUDelta != 0 || campaign.Scales[1].Entries[0].CUDelta != 0 {
		t.Error("expected cu_delta == 0 for local bench")
	}

	// Verify LF-only ASCII audit text and persisted report files inside .cockpit-data/reports/.
	if strings.Contains(auditText, "\r") || !strings.Contains(auditText, "n=1000000 verified=true") {
		t.Errorf("unexpected auditText: %q", auditText)
	}

	rfTxt, err := fs.OpenReport("bench-job-1.txt")
	if err != nil {
		t.Fatalf("OpenReport(txt): %v", err)
	}
	gotTxt, _ := io.ReadAll(rfTxt)
	_ = rfTxt.Close()
	if string(gotTxt) != auditText {
		t.Errorf("persisted txt report mismatch")
	}

	rfJSON, err := fs.OpenReport("bench-job-1.json")
	if err != nil {
		t.Fatalf("OpenReport(json): %v", err)
	}
	gotJSON, _ := io.ReadAll(rfJSON)
	_ = rfJSON.Close()
	if !strings.Contains(string(gotJSON), `"bench-job-1"`) {
		t.Errorf("persisted json report missing job id: %s", string(gotJSON))
	}
}

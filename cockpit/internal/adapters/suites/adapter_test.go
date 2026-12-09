package suites_test

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/suites"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type recordedEvent struct {
	jobID     string
	eventType string
	payload   any
}

type mockSink struct {
	mu     sync.Mutex
	events []recordedEvent
}

func (m *mockSink) Publish(jobID, eventType string, payload any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, recordedEvent{jobID: jobID, eventType: eventType, payload: payload})
}

func (m *mockSink) suiteEvents() []suites.SuiteTestEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []suites.SuiteTestEvent
	for _, ev := range m.events {
		if ev.eventType == "suite.test" {
			if se, ok := ev.payload.(suites.SuiteTestEvent); ok {
				out = append(out, se)
			}
		}
	}
	return out
}

func TestSuitesAdapterDecodesGoTestJSONAndReports(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	reportsDir := t.TempDir()

	goTestJSON := strings.Join([]string{
		`{"Time":"2026-12-09T10:00:00Z","Action":"run","Package":"github.com/agbruneau/Fibonacci/tests/conformance","Test":"TestSmallValues"}`,
		`{"Time":"2026-12-09T10:00:00.1Z","Action":"output","Package":"github.com/agbruneau/Fibonacci/tests/conformance","Test":"TestSmallValues","Output":"=== RUN   TestSmallValues\n"}`,
		`{"Time":"2026-12-09T10:00:00.2Z","Action":"pass","Package":"github.com/agbruneau/Fibonacci/tests/conformance","Test":"TestSmallValues","Elapsed":0.2}`,
		`{"Time":"2026-12-09T10:00:00.3Z","Action":"run","Package":"github.com/agbruneau/Fibonacci/tests/highvalue","Test":"Test10BCudaCuFFT"}`,
		`{"Time":"2026-12-09T10:00:00.35Z","Action":"output","Package":"github.com/agbruneau/Fibonacci/tests/highvalue","Test":"Test10BCudaCuFFT","Output":"    highvalue_test.go:42: skipping cuda-cufft at 10B (VRAM)\n"}`,
		`{"Time":"2026-12-09T10:00:00.4Z","Action":"skip","Package":"github.com/agbruneau/Fibonacci/tests/highvalue","Test":"Test10BCudaCuFFT","Elapsed":0.1}`,
		`{"Time":"2026-12-09T10:00:00.5Z","Action":"pass","Package":"github.com/agbruneau/Fibonacci/tests/conformance","Elapsed":0.5}`,
	}, "\n") + "\n"

	var captured proc.CommandSpec
	adapter := suites.NewAdapterWithRunner(repoRoot, reportsDir, "go", func(ctx context.Context, spec proc.CommandSpec, stdoutHandler, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
		captured = spec
		if stdoutHandler != nil {
			if err := stdoutHandler(strings.NewReader(goTestJSON)); err != nil {
				return proc.ExecResult{ExitCode: 1}, err
			}
		}
		if stderrHandler != nil {
			_ = stderrHandler(strings.NewReader(""))
		}
		return proc.ExecResult{ExitCode: 0, Duration: 500 * time.Millisecond}, nil
	})

	sink := &mockSink{}
	req := suites.SuiteRequest{
		Tier:      "high",
		Short:     true,
		Packages:  []string{"conformance", "highvalue"},
		RunFilter: "^Test(Small|10B)",
	}

	job, err := adapter.RunSuite(context.Background(), "job-suite-1", req, sink)
	if err != nil {
		t.Fatalf("RunSuite err = %v", err)
	}

	// Verify exact command invocation & env vars (Q16, AC-11).
	if captured.Bin != "go" {
		t.Fatalf("Bin = %q, want go", captured.Bin)
	}
	wantDir := filepath.Join(repoRoot, "tests")
	if captured.Dir != wantDir {
		t.Fatalf("Dir = %q, want %q", captured.Dir, wantDir)
	}
	wantArgs := []string{"test", "-v", "-json", "-count=1", "-short", "-run=^Test(Small|10B)", "./conformance", "./highvalue"}
	if strings.Join(captured.Args, " ") != strings.Join(wantArgs, " ") {
		t.Fatalf("Args = %v, want %v", captured.Args, wantArgs)
	}

	envMap := make(map[string]string, len(captured.Env))
	for _, kv := range captured.Env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	if envMap["FIB_TEST_TIER"] != "high" {
		t.Fatalf("FIB_TEST_TIER = %q, want high", envMap["FIB_TEST_TIER"])
	}
	if envMap["FIB_AUTO_BUILD"] != "0" {
		t.Fatalf("FIB_AUTO_BUILD = %q, want 0", envMap["FIB_AUTO_BUILD"])
	}
	wantReport := filepath.Join(reportsDir, "job-suite-1.json")
	if envMap["FIB_REPORT_PATH"] != wantReport {
		t.Fatalf("FIB_REPORT_PATH = %q, want %q", envMap["FIB_REPORT_PATH"], wantReport)
	}

	// Verify heavy locks policy: standard=false, high/extreme=true.
	if suites.RequiresHeavyLocks(runner.TierStandard) {
		t.Fatalf("standard tier must not require heavy locks")
	}
	if !suites.RequiresHeavyLocks(runner.TierHigh) || !suites.RequiresHeavyLocks(runner.TierExtreme) {
		t.Fatalf("high and extreme tiers must require heavyRamMu+gpuLocalMu")
	}

	// Verify streamed suite.test events (run/pass/skip).
	evs := sink.suiteEvents()
	if len(evs) != 4 {
		t.Fatalf("suite.test events len = %d, want 4: %+v", len(evs), evs)
	}
	if evs[0].Action != "run" || evs[1].Action != "pass" || evs[2].Action != "run" || evs[3].Action != "skip" {
		t.Fatalf("unexpected suite.test action sequence: %+v", evs)
	}
	if !strings.Contains(evs[3].Output, "skipping cuda-cufft") {
		t.Fatalf("skip event missing skip justification output: %+v", evs[3])
	}

	// Verify JobRecord summary.
	if job.Kind != config.JobKindSuite || job.State != config.JobStateSucceeded || job.TotalCUDelta != 0 {
		t.Fatalf("JobRecord = %+v", job)
	}
}

func TestSuitesAdapterValidationAndFailureMapping(t *testing.T) {
	t.Parallel()

	adapter := suites.NewAdapter(t.TempDir(), t.TempDir())

	// Strict tier validation (RF-BE-07: no silent fallback to standard).
	if _, _, err := adapter.ValidateRequest(suites.SuiteRequest{Tier: "smoke"}); !errors.Is(err, suites.ErrInvalidSuiteRequest) {
		t.Fatalf("invalid tier err = %v, want ErrInvalidSuiteRequest", err)
	}
	// Package whitelist rejection.
	if _, _, err := adapter.ValidateRequest(suites.SuiteRequest{Tier: "standard", Packages: []string{"../FibCPU"}}); !errors.Is(err, suites.ErrInvalidSuiteRequest) {
		t.Fatalf("invalid package err = %v, want ErrInvalidSuiteRequest", err)
	}
	// Invalid -run regex rejection.
	if _, _, err := adapter.ValidateRequest(suites.SuiteRequest{Tier: "standard", RunFilter: "[unclosed"}); !errors.Is(err, suites.ErrInvalidSuiteRequest) {
		t.Fatalf("invalid run_filter err = %v, want ErrInvalidSuiteRequest", err)
	}
	// Empty packages defaults to all 4 whitelisted packages.
	tier, pkgs, err := adapter.ValidateRequest(suites.SuiteRequest{Tier: "standard"})
	if err != nil || tier != runner.TierStandard || len(pkgs) != 4 {
		t.Fatalf("default packages = (%v, %v, %v), want standard + 4 pkgs", tier, pkgs, err)
	}

	// Test failing suite maps to JobStateFailed + ERR_SUITE_FAILED.
	failJSON := `{"Action":"run","Package":"tests/conformance","Test":"TestBroken"}` + "\n" +
		`{"Action":"fail","Package":"tests/conformance","Test":"TestBroken","Elapsed":0.05}` + "\n"
	failAdapter := suites.NewAdapterWithRunner(t.TempDir(), t.TempDir(), "go", func(ctx context.Context, spec proc.CommandSpec, stdoutHandler, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
		if stdoutHandler != nil {
			_ = stdoutHandler(strings.NewReader(failJSON))
		}
		return proc.ExecResult{ExitCode: 1, Duration: 50 * time.Millisecond}, errors.New("exit status 1")
	})

	sink := &mockSink{}
	job, err := failAdapter.RunSuite(context.Background(), "job-fail-1", suites.SuiteRequest{Tier: "standard"}, sink)
	if err != nil {
		t.Fatalf("RunSuite should return recorded failed job rather than transport error, got: %v", err)
	}
	if job.State != config.JobStateFailed || len(job.Results) != 1 || job.Results[0].ErrorCode != config.ErrSuiteFailed {
		t.Fatalf("failed suite JobRecord = %+v", job)
	}
}

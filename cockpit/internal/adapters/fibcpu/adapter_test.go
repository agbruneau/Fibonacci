package fibcpu

import (
	"bytes"
	"context"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type recordingSink struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	jobID     string
	eventType string
	payload   any
}

func (s *recordingSink) Publish(jobID, eventType string, payload any) {
	s.mu.Lock()
	s.events = append(s.events, recordedEvent{jobID: jobID, eventType: eventType, payload: payload})
	s.mu.Unlock()
}

func setupTestFibCPUDiscovery(t *testing.T) (*discovery.Service, *fibcapi.FileStore) {
	t.Helper()
	repoDir := t.TempDir()
	fibCPUDir := filepath.Join(repoDir, "FibCPU")
	if err := os.MkdirAll(fibCPUDir, 0o700); err != nil {
		t.Fatalf("mkdir FibCPU: %v", err)
	}
	binPath := filepath.Join(fibCPUDir, "fibcalc.exe")
	if err := os.WriteFile(binPath, []byte("stub"), 0o700); err != nil {
		t.Fatalf("write stub fibcalc: %v", err)
	}

	disc := discovery.NewServiceWithDeps(repoDir, "windows", "amd64",
		func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
			return "", "", 0, nil
		},
		func(file string) (string, error) { return "", os.ErrNotExist },
	)
	disc.Refresh(t.Context())

	fs, err := fibcapi.NewFileStore(filepath.Join(t.TempDir(), ".cockpit-data"), repoDir)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	t.Cleanup(func() { _ = fs.Close() })
	return disc, fs
}

func TestFibCPUAdapterSlogComputeMSAndArgs(t *testing.T) {
	t.Parallel()

	disc, fs := setupTestFibCPUDiscovery(t)

	// Encode F(10) = 55 as a valid FIBC v1 frame.
	var frameBuf bytes.Buffer
	if err := fibc.EncodeFrame(&frameBuf, 10, big.NewInt(55)); err != nil {
		t.Fatalf("EncodeFrame(10): %v", err)
	}

	var capturedSpec proc.CommandSpec
	fakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		capturedSpec = spec
		slogLine := `{"level":"DEBUG","msg":"calculation completed","algo":"fast","n":10,"duration_seconds":0.0125,"status":"ok"}` + "\n"
		if stderrHandler != nil {
			_ = stderrHandler(strings.NewReader(slogLine))
		}
		if stdoutHandler != nil {
			if err := stdoutHandler(bytes.NewReader(frameBuf.Bytes())); err != nil {
				return proc.ExecResult{ExitCode: 0, Duration: 20 * time.Millisecond}, err
			}
		}
		return proc.ExecResult{ExitCode: 0, Duration: 20 * time.Millisecond}, nil
	}

	adp := NewAdapterWithRunner(disc, fs, fakeRun)
	sink := &recordingSink{}

	thr := 4096
	gomax := 8
	res := adp.Execute(t.Context(), "job-abc", config.RunRequest{
		Mode:      "single",
		N:         "10",
		Targets:   []runner.TargetID{runner.FibCPUFast},
		Format:    "bin",
		Precision: 7,
		ExportBin: true,
		FibCPU: &config.FibCPUOptions{
			Threshold:  &thr,
			GCControl:  "aggressive",
			GOMAXPROCS: &gomax,
			CPUProfile: true,
			MemProfile: true,
		},
	}, runner.FibCPUFast, sink)

	if res.Status != "succeeded" {
		t.Fatalf("status=%q err=%s (%s)", res.Status, res.ErrorCode, res.ErrorMessage)
	}
	if res.ComputeMS == nil || math.Abs(*res.ComputeMS-12.5) > 1e-6 {
		t.Fatalf("ComputeMS=%v, want 12.5", res.ComputeMS)
	}
	if res.Bitlen != "6" || res.Sci != "5.500000e+01" || res.DecimalPreview != "55" {
		t.Errorf("unexpected result metrics: bitlen=%q sci=%q dec=%q", res.Bitlen, res.Sci, res.DecimalPreview)
	}
	if res.Proof == nil || !res.Proof.Verified || !res.Proof.BinetOK || res.Proof.ChallengePrimesCount != 8 {
		t.Errorf("unexpected proof: %+v", res.Proof)
	}
	if res.IndicatorsO1 == nil || res.IndicatorsO1.EstimatedDigits != 2 || res.IndicatorsO1.DoublingSteps != 4 || res.IndicatorsO1.NMod3Even {
		t.Errorf("unexpected IndicatorsO1 on FibCPU Execute(10): %+v", res.IndicatorsO1)
	}
	if res.ExportFileID == "" {
		t.Error("expected ExportFileID to be set")
	}
	if res.ProfileFiles == nil || res.ProfileFiles.CPU == "" || res.ProfileFiles.Mem == "" {
		t.Errorf("expected CPU and Mem profile files, got %+v", res.ProfileFiles)
	}

	// Verify exact CLI arguments (explicit -n, -algo, -format bin, -machine, --log-level debug, no -d/-c on raw stdout).
	args := capturedSpec.Args
	for _, reqPair := range [][2]string{
		{"-n", "10"},
		{"-algo", "fast"},
		{"-format", "bin"},
		{"--log-level", "debug"},
		{"-threshold", "4096"},
		{"-gc-control", "aggressive"},
	} {
		idx := slices.Index(args, reqPair[0])
		if idx < 0 || idx+1 >= len(args) || args[idx+1] != reqPair[1] {
			t.Errorf("missing flag pair %v in args %v", reqPair, args)
		}
	}
	if !slices.Contains(args, "-machine") {
		t.Errorf("missing -machine in args %v", args)
	}
	if slices.Contains(args, "-d") || slices.Contains(args, "-c") {
		t.Errorf("must not pass -d or -c on raw stdout: %v", args)
	}
	// Verify GOMAXPROCS override in Env.
	if !slices.Contains(capturedSpec.Env, "GOMAXPROCS=8") {
		t.Errorf("expected GOMAXPROCS=8 in env")
	}

	// Verify progress_supported: false event was emitted (K03) and bytes_streamed is a decimal ASCII string (Q24).
	sawProgressFalse := false
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.eventType == "target.progress" {
			if m, ok := ev.payload.(map[string]any); ok {
				if ps, ok := m["progress_supported"].(bool); ok && !ps {
					sawProgressFalse = true
				}
				if bs, ok := m["bytes_streamed"].(string); !ok || bs == "" {
					t.Errorf("target.progress.bytes_streamed expected decimal ASCII string, got %T (%v)", m["bytes_streamed"], m["bytes_streamed"])
				}
			}
		}
	}
	sink.mu.Unlock()
	if !sawProgressFalse {
		t.Error("expected target.progress event with progress_supported=false")
	}

	// Verify ComputeIndicatorsO1.
	ind := ComputeIndicatorsO1(1_000_000, 694_241, 2.5)
	if ind.DoublingSteps != 20 {
		t.Errorf("DoublingSteps(1M)=%d, want 20", ind.DoublingSteps)
	}
	if ind.IsEven {
		t.Error("F(1M) should be odd (1_000_000 % 3 != 0)")
	}
	if !ComputeIndicatorsO1(9, 6, 1.0).IsEven {
		t.Error("F(9)=34 must be even (9 % 3 == 0)")
	}
	if ind.EstimatedDigits != 208_988 {
		t.Errorf("EstimatedDigits(1M)=%d, want 208988", ind.EstimatedDigits)
	}
	if ind.BitsPerSec <= 0 || ind.DigitsPerSec <= 0 || ind.StepsPerSec <= 0 {
		t.Errorf("expected positive throughput indicators: %+v", ind)
	}
	if ind.GoldenRatioDeviation > 0.01 {
		t.Errorf("unexpected GoldenRatioDeviation=%v", ind.GoldenRatioDeviation)
	}
}

func TestFibCPUAdapterRejectsNegativeStrassenK05(t *testing.T) {
	t.Parallel()

	disc, fs := setupTestFibCPUDiscovery(t)
	adp := NewAdapterWithRunner(disc, fs, nil)
	neg := -1
	res := adp.Execute(t.Context(), "job-k05", config.RunRequest{
		Mode:   "single",
		N:      "10",
		Format: "bin",
		FibCPU: &config.FibCPUOptions{StrassenThreshold: &neg},
	}, runner.FibCPUMatrix, nil)
	if res.Status != "failed" || res.ErrorCode != config.ErrConfig {
		t.Fatalf("negative strassen got status=%q code=%q, want failed/ERR_CONFIG", res.Status, res.ErrorCode)
	}
}

func TestFibCPUCalibratePassesProfileMaxAge(t *testing.T) {
	t.Parallel()

	disc, fs := setupTestFibCPUDiscovery(t)
	var capturedArgs []string
	fakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		capturedArgs = append([]string(nil), spec.Args...)
		return proc.ExecResult{ExitCode: 0, Duration: 5 * time.Millisecond}, nil
	}

	adp := NewAdapterWithRunner(disc, fs, fakeRun)
	res, err := adp.Calibrate(t.Context(), "job-cal-age", CalibrateOptions{
		Mode:          "calibrate",
		Isolated:      true,
		ProfileMaxAge: "24h",
	}, nil)
	if err != nil || res.Status != "succeeded" {
		t.Fatalf("Calibrate failed: res=%+v err=%v", res, err)
	}
	idx := slices.Index(capturedArgs, "-profile-max-age")
	if idx < 0 || idx+1 >= len(capturedArgs) || capturedArgs[idx+1] != "24h" {
		t.Fatalf("Calibrate missing -profile-max-age 24h in args %v", capturedArgs)
	}
}

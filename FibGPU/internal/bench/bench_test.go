package bench_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
)

func TestComputeStats(t *testing.T) {
	t.Parallel()

	if got := bench.ComputeStats(nil); got != (bench.Stats{}) {
		t.Fatalf("empty stats = %+v, want zero", got)
	}

	// R = 1 => min == median == p95 == max == sorted[0].
	s1 := bench.ComputeStats([]float64{42.5})
	if s1.Min != 42.5 || s1.Median != 42.5 || s1.P95 != 42.5 || s1.Max != 42.5 {
		t.Fatalf("R=1 stats = %+v", s1)
	}

	// Odd R = 5 => median = sorted[2], p95 = ceil(0.95*5)-1 = 4 => max.
	in5 := []float64{50, 10, 40, 20, 30}
	orig5 := slices.Clone(in5)
	s5 := bench.ComputeStats(in5)
	if !slices.Equal(in5, orig5) {
		t.Fatalf("ComputeStats mutated input slice: got %v, want %v", in5, orig5)
	}
	if s5.Min != 10 || s5.Median != 30 || s5.P95 != 50 || s5.Max != 50 {
		t.Fatalf("R=5 stats = %+v", s5)
	}

	// Even R = 4 => median = (20+30)/2 = 25, p95 = ceil(0.95*4)-1 = 3 => 40.
	s4 := bench.ComputeStats([]float64{40, 10, 30, 20})
	if s4.Min != 10 || s4.Median != 25 || s4.P95 != 40 || s4.Max != 40 {
		t.Fatalf("R=4 stats = %+v", s4)
	}

	// R = 20 => p95 = ceil(19.0)-1 = 18 (19th sorted element = 19).
	in20 := make([]float64, 20)
	for i := 0; i < 20; i++ {
		in20[i] = float64(20 - i)
	}
	s20 := bench.ComputeStats(in20)
	if s20.Min != 1 || s20.Median != 10.5 || s20.P95 != 19 || s20.Max != 20 {
		t.Fatalf("R=20 stats = %+v", s20)
	}
}

func TestLocalBenchSerialWarmupRunsAndOutReports(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("local-worker"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	outText := filepath.Join(tmpDir, "bench-local.txt")
	outJSON := filepath.Join(tmpDir, "bench-local.json")

	var activeWorkers atomic.Int32
	var maxConcurrent atomic.Int32
	var callOrder []uint64
	var orderMu sync.Mutex

	computeTimes := map[uint64][]float64{
		100:  {9.0, 2.0, 4.0, 1.0, 3.0}, // warmup=9.0 (discarded), runs=[2,4,1,3] => min=1 median=2.5 p95=4 max=4
		1000: {8.0, 15.0, 5.0, 25.0, 10.0},
	}
	idxPerN := map[uint64]int{}

	var clockTick atomic.Int64
	deps := bench.Deps{
		Now: func() time.Time {
			tick := clockTick.Add(1)
			return time.Unix(1700000000, 0).Add(time.Duration(tick) * 5 * time.Millisecond)
		},
		CrossCheckFn: func(_ context.Context, n uint64) (string, error) {
			v := fibBigTest(n)
			return fibcSHA256Test(n, uint64(v.BitLen()), v), nil
		},
		StartLocalWorker: func(ctx context.Context, _ string, args []string) (bench.WorkerProcess, error) {
			cur := activeWorkers.Add(1)
			for {
				prev := maxConcurrent.Load()
				if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
					break
				}
			}
			n := parseNArg(t, args)
			orderMu.Lock()
			callOrder = append(callOrder, n)
			seq := idxPerN[n]
			idxPerN[n] = seq + 1
			orderMu.Unlock()
			cMS := computeTimes[n][seq]
			return startFakeWorkerProcess(ctx, n, cMS, false, func() {
				activeWorkers.Add(-1)
			}), nil
		},
	}

	cfg := bench.Config{
		Target:         "local",
		Engine:         "cpu-flint",
		Accelerator:    "local",
		Warmup:         1,
		Runs:           4,
		Timeout:        5 * time.Second,
		OutPath:        outText,
		Quiet:          true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{100, 1000},
	}

	res, err := bench.Run(t.Context(), cfg, deps)
	if err != nil {
		t.Fatalf("bench.Run local failed: %v", err)
	}
	if maxConcurrent.Load() != 1 {
		t.Fatalf("max concurrent workers = %d, want 1 (strictly serial)", maxConcurrent.Load())
	}
	wantOrder := []uint64{100, 100, 100, 100, 100, 1000, 1000, 1000, 1000, 1000}
	if !slices.Equal(callOrder, wantOrder) {
		t.Fatalf("callOrder = %v, want %v", callOrder, wantOrder)
	}
	if res.CUBefore != nil || res.CUAfter != nil || res.CUDelta != 0 || res.Accelerator != "local" {
		t.Fatalf("unexpected local CU/accelerator fields: %+v", res)
	}
	if len(res.Results) != 2 {
		t.Fatalf("len(Results) = %d, want 2", len(res.Results))
	}
	r100 := res.Results[0]
	if r100.N != 100 || !r100.Verified || r100.ComputeMS.Min != 1 || r100.ComputeMS.Median != 2.5 || r100.ComputeMS.P95 != 4 || r100.ComputeMS.Max != 4 {
		t.Fatalf("unexpected N=100 stats: %+v", r100)
	}
	r1000 := res.Results[1]
	if r1000.N != 1000 || !r1000.Verified || r1000.ComputeMS.Min != 5 || r1000.ComputeMS.Median != 12.5 || r1000.ComputeMS.P95 != 25 || r1000.ComputeMS.Max != 25 {
		t.Fatalf("unexpected N=1000 stats: %+v", r1000)
	}

	rawAudit, err := os.ReadFile(outText)
	if err != nil {
		t.Fatalf("read audit text %s: %v", outText, err)
	}
	auditStr := string(rawAudit)
	if strings.Contains(auditStr, "\r") || !strings.Contains(auditStr, "# cu_before: null\n") || !strings.Contains(auditStr, "compute_ms_median") {
		t.Fatalf("unexpected audit text format:\n%s", auditStr)
	}

	// Verify --out with JSON flag writes valid schema_version=1 JSON.
	cfg.OutPath = outJSON
	cfg.JSON = true
	cfg.Threads = 4
	idxPerN = map[uint64]int{}
	if _, rErr := bench.Run(t.Context(), cfg, deps); rErr != nil {
		t.Fatalf("bench.Run local JSON out failed: %v", rErr)
	}
	rawJSON, err := os.ReadFile(outJSON)
	if err != nil {
		t.Fatalf("read JSON out %s: %v", outJSON, err)
	}
	var decoded bench.Result
	if jErr := json.Unmarshal(rawJSON, &decoded); jErr != nil {
		t.Fatalf("invalid --out JSON: %v", jErr)
	}
	if decoded.SchemaVersion != 2 || decoded.CUDelta != 0 || len(decoded.Results) != 2 {
		t.Fatalf("unexpected --out JSON payload: %+v", decoded)
	}
}

func TestColabBenchSingleWarmSessionAndCUDelta(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("colab-flint-elf"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	var mu sync.Mutex
	var newCount, stopCount, deployCount, usageCount, sshWorkerRuns int
	var createdSession string
	var streamCommands [][]string

	runner := &fakeColabRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			mu.Lock()
			defer mu.Unlock()
			sub := subcommandOf(spec.Args)
			switch sub {
			case "usage":
				usageCount++
				if usageCount == 1 {
					return colab.RunResult{Stdout: "Current balance: 150.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				}
				return colab.RunResult{Stdout: "Current balance: 149.88 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
			case "new":
				newCount++
				for i := 0; i < len(spec.Args)-1; i++ {
					if spec.Args[i] == "-s" {
						createdSession = spec.Args[i+1]
					}
				}
				return colab.RunResult{Stdout: "[colab] Session READY.\n"}, nil
			case "stop":
				stopCount++
				return colab.RunResult{Stdout: "[colab] Session stopped.\n"}, nil
			case "ssh":
				// Probe sha256sum before deploy -> absent.
				return colab.RunResult{Stdout: ""}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			mu.Lock()
			streamCommands = append(streamCommands, slices.Clone(spec.Args))
			mu.Unlock()
			cmdStr := spec.Args[len(spec.Args)-1]
			if strings.Contains(cmdStr, "mv -f /tmp/fibgpu/fib_flint.tmp /tmp/fibgpu/fib_flint") {
				mu.Lock()
				deployCount++
				mu.Unlock()
				inR, inW := io.Pipe()
				outR, outW := io.Pipe()
				errR, errW := io.Pipe()
				var wg sync.WaitGroup
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, _ = io.Copy(io.Discard, inR)
					_ = outW.Close()
					_ = errW.Close()
				}()
				return &colab.Stream{
					Stdin:  inW,
					Stdout: outR,
					Stderr: errR,
					Wait: func() (int, error) {
						wg.Wait()
						return 0, nil
					},
				}, nil
			}

			mu.Lock()
			sshWorkerRuns++
			mu.Unlock()
			n := parseNArg(t, spec.Args)
			outR, outW := io.Pipe()
			inR, inW := io.Pipe()
			errR, errW := io.Pipe()
			doneCh := make(chan struct{})
			var code int
			go func() {
				defer close(doneCh)
				defer func() { _ = outW.Close(); _ = errW.Close() }()
				code = simulateWorkerProtocol(ctx, n, 1.25, false, outW, inR)
			}()
			return &colab.Stream{
				Stdout: outR,
				Stdin:  inW,
				Stderr: errR,
				Wait: func() (int, error) {
					<-doneCh
					return code, nil
				},
			}, nil
		},
	}

	var errBuf bytes.Buffer
	client := colab.NewClient(runner, "/tmp/bench-cfg.json")
	deps := bench.Deps{
		Client:    client,
		Preflight: func(context.Context) error { return nil },
		CrossCheckFn: func(_ context.Context, n uint64) (string, error) {
			v := fibBigTest(n)
			return fibcSHA256Test(n, uint64(v.BitLen()), v), nil
		},
	}
	cfg := bench.Config{
		Target:         "colab",
		Engine:         "cpu-flint",
		Accelerator:    "cpu",
		HighMem:        true,
		Warmup:         1,
		Runs:           2,
		Timeout:        10 * time.Second,
		ColabConfig:    "/tmp/bench-cfg.json",
		LocalWorkerBin: binPath,
		ErrOut:         &errBuf,
		Ns:             []uint64{100, 1000},
	}

	res, err := bench.Run(t.Context(), cfg, deps)
	if err != nil {
		t.Fatalf("Colab bench.Run failed: %v", err)
	}
	if newCount != 1 || deployCount != 1 || stopCount != 1 {
		t.Fatalf("expected single warm session lifecycle (new=1, deploy=1, stop=1), got new=%d deploy=%d stop=%d", newCount, deployCount, stopCount)
	}
	if sshWorkerRuns != 6 {
		t.Fatalf("expected 6 serial worker runs across N=[100, 1000] (warmup=1 + runs=2 each), got %d", sshWorkerRuns)
	}
	if createdSession == "" {
		t.Fatal("expected generated session name")
	}
	if res.CUBefore == nil || *res.CUBefore != 150.0 || res.CUAfter == nil || *res.CUAfter != 149.88 {
		t.Fatalf("unexpected CU snapshots: before=%v after=%v", res.CUBefore, res.CUAfter)
	}
	if math.Abs(res.CUDelta-0.12) > 1e-9 || res.CUDelta < 0 {
		t.Fatalf("cu_delta = %v, want 0.12", res.CUDelta)
	}
	if len(streamCommands) != 7 {
		t.Fatalf("expected 7 stream calls (1 deploy + 6 worker runs), got %d", len(streamCommands))
	}
	for _, cmd := range streamCommands {
		if cmd[0] != "--auth=adc" || cmd[1] != "--config" || cmd[2] != "/tmp/bench-cfg.json" || cmd[3] != "ssh" {
			t.Fatalf("expected --auth=adc --config ... ssh prefix, got %v", cmd)
		}
	}
}

func TestColabBenchSessionGuardCleanupOnErrorAndCancel(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("colab-flint-elf"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	t.Run("guard_closes_on_verification_error", func(t *testing.T) {
		t.Parallel()
		var stopCalled atomic.Int32
		runner := &fakeColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch subcommandOf(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new":
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopCalled.Add(1)
					return colab.RunResult{Stdout: "[colab] stopped\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				outR, outW := io.Pipe()
				inR, inW := io.Pipe()
				errR, errW := io.Pipe()
				doneCh := make(chan struct{})
				go func() {
					defer close(doneCh)
					defer func() { _ = outW.Close(); _ = errW.Close() }()
					_ = simulateWorkerProtocol(ctx, 100, 1.0, true, outW, inR)
				}()
				return &colab.Stream{
					Stdout: outR,
					Stdin:  inW,
					Stderr: errR,
					Wait: func() (int, error) {
						<-doneCh
						return 0, nil
					},
				}, nil
			},
		}

		deps := bench.Deps{
			Client:    colab.NewClient(runner, ""),
			Preflight: func(context.Context) error { return nil },
			DeployBinary: func(context.Context, *colab.Client, colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{RemotePath: "/tmp/fibgpu/fib_flint", Uploaded: true}, nil
			},
			CrossCheckFn: func(context.Context, uint64) (string, error) {
				v := fibBigTest(100)
				return fibcSHA256Test(100, uint64(v.BitLen()), v), nil
			},
		}
		_, err := bench.Run(t.Context(), bench.Config{
			Target:         "colab",
			Engine:         "cpu-flint",
			Accelerator:    "cpu",
			Warmup:         0,
			Runs:           1,
			LocalWorkerBin: binPath,
			Ns:             []uint64{100},
		}, deps)
		if !errors.Is(err, bench.ErrVerify) {
			t.Fatalf("expected ErrVerify on corrupted proof, got %v", err)
		}
		if stopCalled.Load() != 1 {
			t.Fatalf("expected SessionGuard stop on error, stopCalled=%d", stopCalled.Load())
		}
	})

	t.Run("guard_closes_under_without_cancel_on_ctx_cancel", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		var stopCalled atomic.Int32
		var stopCtxAlive atomic.Bool

		runner := &fakeColabRunner{
			runFn: func(callCtx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch subcommandOf(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new":
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopCalled.Add(1)
					stopCtxAlive.Store(callCtx.Err() == nil)
					return colab.RunResult{Stdout: "[colab] stopped\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
		}

		deps := bench.Deps{
			Client:    colab.NewClient(runner, ""),
			Preflight: func(context.Context) error { return nil },
			DeployBinary: func(context.Context, *colab.Client, colab.DeployOptions) (colab.DeployResult, error) {
				cancel()
				return colab.DeployResult{}, context.Canceled
			},
		}
		_, err := bench.Run(ctx, bench.Config{
			Target:         "colab",
			Engine:         "cpu-flint",
			Accelerator:    "cpu",
			Warmup:         0,
			Runs:           1,
			LocalWorkerBin: binPath,
			Ns:             []uint64{100},
		}, deps)
		if !errors.Is(err, bench.ErrTimeoutOrCanceled) {
			t.Fatalf("expected ErrTimeoutOrCanceled, got %v", err)
		}
		if stopCalled.Load() != 1 || !stopCtxAlive.Load() {
			t.Fatalf("expected SessionGuard stop under WithoutCancel, stopCalled=%d alive=%v", stopCalled.Load(), stopCtxAlive.Load())
		}
	})

	t.Run("preflight_failure_spends_zero_cu", func(t *testing.T) {
		t.Parallel()
		var newCalled atomic.Int32
		runner := &fakeColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if subcommandOf(spec.Args) == "new" {
					newCalled.Add(1)
				}
				return colab.RunResult{}, nil
			},
		}
		_, err := bench.Run(t.Context(), bench.Config{
			Target:         "colab",
			Engine:         "cpu-flint",
			Accelerator:    "cpu",
			Warmup:         0,
			Runs:           1,
			LocalWorkerBin: binPath,
			Ns:             []uint64{100},
		}, bench.Deps{
			Client: colab.NewClient(runner, ""),
			Preflight: func(context.Context) error {
				return colab.ErrAuth
			},
		})
		if !errors.Is(err, bench.ErrInfra) {
			t.Fatalf("expected ErrInfra on preflight fail, got %v", err)
		}
		if newCalled.Load() != 0 {
			t.Fatalf("colab new must not run after preflight failure, called %d times", newCalled.Load())
		}
	})
}

func TestBenchConfigAndOutValidationErrors(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("x"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := bench.Run(canceled, bench.Config{}, bench.Deps{}); !errors.Is(err, bench.ErrTimeoutOrCanceled) {
		t.Errorf("canceled Run err = %v, want ErrTimeoutOrCanceled", err)
	}

	cases := []struct {
		name string
		cfg  bench.Config
		want error
	}{
		{"bad target", bench.Config{Target: "tpu", Engine: "cpu-flint", Warmup: 0, Runs: 1, Ns: []uint64{10}}, bench.ErrUsage},
		{"bad engine", bench.Config{Target: "local", Engine: "bogus", Warmup: 0, Runs: 1, Ns: []uint64{10}}, bench.ErrInfra},
		{"empty Ns", bench.Config{Target: "local", Engine: "cpu-flint", Warmup: 0, Runs: 1}, bench.ErrUsage},
		{"negative warmup", bench.Config{Target: "local", Engine: "cpu-flint", Warmup: -1, Runs: 1, Ns: []uint64{10}}, bench.ErrUsage},
		{"zero runs", bench.Config{Target: "local", Engine: "cpu-flint", Warmup: 0, Runs: 0, Ns: []uint64{10}}, bench.ErrUsage},
		{"out is dir", bench.Config{Target: "local", Engine: "cpu-flint", Warmup: 0, Runs: 1, OutPath: tmpDir, LocalWorkerBin: binPath, Ns: []uint64{10}}, bench.ErrInfra},
		{"out missing parent", bench.Config{Target: "local", Engine: "cpu-flint", Warmup: 0, Runs: 1, OutPath: filepath.Join(tmpDir, "no-dir", "out.txt"), LocalWorkerBin: binPath, Ns: []uint64{10}}, bench.ErrInfra},
		{"missing starter", bench.Config{Target: "local", Engine: "cpu-flint", Warmup: 0, Runs: 1, LocalWorkerBin: binPath, Ns: []uint64{10}}, bench.ErrInfra},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := bench.Run(t.Context(), tc.cfg, bench.Deps{}); !errors.Is(err, tc.want) {
				t.Errorf("%s got err=%v, want %v", tc.name, err, tc.want)
			}
		})
	}

	if err := bench.WriteAuditReport("", bench.Result{}, false); !errors.Is(err, bench.ErrUsage) {
		t.Errorf("WriteAuditReport empty path got %v, want ErrUsage", err)
	}

	// FormatAuditText with non-nil CU snapshots and negative CUDelta clamped to 0.
	cuB := 100.5
	cuA := 100.25
	txt := bench.FormatAuditText(bench.Result{
		Engine:      "cpu-flint",
		Target:      "colab",
		Accelerator: "cpu",
		Warmup:      1,
		Runs:        2,
		CUBefore:    &cuB,
		CUAfter:     &cuA,
		CUDelta:     -0.5,
		Results: []bench.Entry{
			{N: 100, Verified: true, ComputeMS: bench.Stats{Min: 1, Median: 2, P95: 3, Max: 3}},
		},
	})
	if !strings.Contains(txt, "# cu_before: 100.5\n") || !strings.Contains(txt, "# cu_after: 100.25\n") || !strings.Contains(txt, "# cu_delta: 0\n") {
		t.Errorf("unexpected FormatAuditText output:\n%s", txt)
	}

	// WriteAuditReport atomic JSON and text write paths.
	reportDir := t.TempDir()
	jsonPath := filepath.Join(reportDir, "audit.json")
	txtPath := filepath.Join(reportDir, "audit.txt")
	sampleRes := bench.Result{
		Engine:      "cpu-flint",
		Target:      "local",
		Accelerator: "local",
		Warmup:      1,
		Runs:        2,
		CUDelta:     -0.1,
	}
	if err := bench.WriteAuditReport(jsonPath, sampleRes, true); err != nil {
		t.Fatalf("WriteAuditReport JSON: %v", err)
	}
	if raw, err := os.ReadFile(jsonPath); err != nil || !strings.Contains(string(raw), `"schema_version":2`) {
		t.Errorf("audit.json content mismatch: err=%v raw=%q", err, string(raw))
	}
	if err := bench.WriteAuditReport(txtPath, sampleRes, false); err != nil {
		t.Fatalf("WriteAuditReport text: %v", err)
	}
	if raw, err := os.ReadFile(txtPath); err != nil || !strings.Contains(string(raw), "# FibGPU benchmark audit report\n") {
		t.Errorf("audit.txt content mismatch: err=%v raw=%q", err, string(raw))
	}
}

func TestBenchFailurePathsAndDefaultPreflight(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("bin"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	// Default runPreflightDoctor (nil Preflight) failing on missing colab CLI -> ErrInfra, 0 new calls.
	var newCalled atomic.Int32
	runner := &fakeColabRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if len(spec.Args) > 0 && spec.Args[0] == "version" {
				return colab.RunResult{ExitCode: 127, Stderr: "colab: not found"}, errors.New("exit 127")
			}
			if subcommandOf(spec.Args) == "new" {
				newCalled.Add(1)
			}
			return colab.RunResult{}, nil
		},
	}
	_, err := bench.Run(t.Context(), bench.Config{
		Target:         "colab",
		Engine:         "cpu-flint",
		Accelerator:    "cpu",
		Warmup:         0,
		Runs:           1,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		Client: colab.NewClient(runner, ""),
	})
	if !errors.Is(err, bench.ErrInfra) || newCalled.Load() != 0 {
		t.Fatalf("default preflight fail got err=%v newCalled=%d", err, newCalled.Load())
	}

	// Worker exit 4 with stderr detail -> ErrInfra containing stderr message.
	_, err = bench.Run(t.Context(), bench.Config{
		Target:         "local",
		Engine:         "cpu-flint",
		Warmup:         1,
		Runs:           1,
		NoFibCPU:       true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		StartLocalWorker: func(_ context.Context, _ string, _ []string) (bench.WorkerProcess, error) {
			outR, outW := io.Pipe()
			_ = outW.Close()
			_, inW := io.Pipe()
			ch := make(chan struct{})
			close(ch)
			return &errWorkerProc{
				stdout:   outR,
				stdin:    inW,
				stderr:   "fib_flint: RAM guard exceeded\n",
				exitCode: 4,
				waitDone: ch,
			}, nil
		},
	})
	if !errors.Is(err, bench.ErrInfra) || !strings.Contains(err.Error(), "RAM guard exceeded") {
		t.Fatalf("worker exit 4 got err=%v", err)
	}

	// Local worker start error -> ErrInfra.
	_, err = bench.Run(t.Context(), bench.Config{
		Target:         "local",
		Engine:         "cpu-flint",
		Warmup:         0,
		Runs:           1,
		NoFibCPU:       true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		StartLocalWorker: func(context.Context, string, []string) (bench.WorkerProcess, error) {
			return nil, errors.New("spawn failed")
		},
	})
	if !errors.Is(err, bench.ErrInfra) {
		t.Fatalf("start error got %v, want ErrInfra", err)
	}

	// Local worker exit 0 with premature EOF and empty stderr -> ErrVerify (protocol violation / EOF).
	_, err = bench.Run(t.Context(), bench.Config{
		Target:         "local",
		Engine:         "cpu-flint",
		Warmup:         0,
		Runs:           1,
		NoFibCPU:       true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		StartLocalWorker: func(_ context.Context, _ string, _ []string) (bench.WorkerProcess, error) {
			outR, outW := io.Pipe()
			_ = outW.Close()
			_, inW := io.Pipe()
			ch := make(chan struct{})
			close(ch)
			return &errWorkerProc{stdout: outR, stdin: inW, exitCode: 0, waitDone: ch}, nil
		},
	})
	if !errors.Is(err, bench.ErrVerify) {
		t.Fatalf("premature EOF got %v, want ErrVerify", err)
	}

	// Colab usage-before failure and incomplete stream handle -> ErrInfra.
	_, err = bench.Run(t.Context(), bench.Config{
		Target:         "colab",
		Engine:         "cpu-flint",
		Accelerator:    "cpu",
		Warmup:         0,
		Runs:           1,
		NoFibCPU:       true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		Preflight: func(context.Context) error { return nil },
		Client: colab.NewClient(&fakeColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if subcommandOf(spec.Args) == "usage" {
					return colab.RunResult{ExitCode: 1, Stderr: "HTTP 401 unauthorized"}, errors.New("exit 1")
				}
				return colab.RunResult{}, nil
			},
		}, ""),
	})
	if !errors.Is(err, bench.ErrInfra) {
		t.Fatalf("usage before fail got %v, want ErrInfra", err)
	}

	var stopOnIncomplete atomic.Int32
	_, err = bench.Run(t.Context(), bench.Config{
		Target:         "colab",
		Engine:         "cpu-flint",
		Accelerator:    "cpu",
		Warmup:         0,
		Runs:           1,
		NoFibCPU:       true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		Preflight: func(context.Context) error { return nil },
		DeployBinary: func(context.Context, *colab.Client, colab.DeployOptions) (colab.DeployResult, error) {
			return colab.DeployResult{RemotePath: "/tmp/fibgpu/fib_flint", Uploaded: true}, nil
		},
		Client: colab.NewClient(&fakeColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch subcommandOf(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new":
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopOnIncomplete.Add(1)
					return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(context.Context, colab.CommandSpec) (*colab.Stream, error) {
				return &colab.Stream{}, nil
			},
		}, ""),
	})
	if !errors.Is(err, bench.ErrInfra) || stopOnIncomplete.Load() != 1 {
		t.Fatalf("incomplete SSH stream got err=%v stop=%d", err, stopOnIncomplete.Load())
	}

	// WriteAuditReport fails cleanly on missing directory.
	if wErr := bench.WriteAuditReport(filepath.Join(tmpDir, "missing-dir", "report.txt"), bench.Result{}, false); wErr == nil {
		t.Error("expected WriteAuditReport error for missing parent dir")
	}
}

type errWorkerProc struct {
	stdout   io.Reader
	stdin    io.WriteCloser
	stderr   string
	exitCode int
	waitDone chan struct{}
}

func (w *errWorkerProc) Stdout() io.Reader     { return w.stdout }
func (w *errWorkerProc) Stdin() io.WriteCloser { return w.stdin }
func (w *errWorkerProc) StderrText() string    { return w.stderr }
func (w *errWorkerProc) Wait() (int, error) {
	<-w.waitDone
	if w.exitCode == 0 {
		return 0, nil
	}
	return w.exitCode, errors.New("exit 4")
}
func (w *errWorkerProc) Kill() error { return nil }

type fakeColabRunner struct {
	runFn    func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error)
	streamFn func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error)
}

func (f *fakeColabRunner) Run(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	if f.runFn != nil {
		return f.runFn(ctx, spec)
	}
	return colab.RunResult{}, nil
}

func (f *fakeColabRunner) StartStream(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
	if f.streamFn != nil {
		return f.streamFn(ctx, spec)
	}
	return nil, errors.New("stream not configured")
}

func subcommandOf(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--auth=adc" {
			continue
		}
		if a == "--config" {
			i++
			continue
		}
		return a
	}
	return ""
}

func parseNArg(t *testing.T, args []string) uint64 {
	t.Helper()
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--n" {
			v, err := strconv.ParseUint(args[i+1], 10, 64)
			if err == nil {
				return v
			}
		}
	}
	t.Fatalf("missing --n in args %v", args)
	return 0
}

type fakeWorkerProc struct {
	stdout   io.Reader
	stdin    io.WriteCloser
	stderr   string
	waitDone chan struct{}
	exitCode int
}

func (w *fakeWorkerProc) Stdout() io.Reader     { return w.stdout }
func (w *fakeWorkerProc) Stdin() io.WriteCloser { return w.stdin }
func (w *fakeWorkerProc) StderrText() string    { return w.stderr }
func (w *fakeWorkerProc) Wait() (int, error)    { <-w.waitDone; return w.exitCode, nil }
func (w *fakeWorkerProc) Kill() error           { return nil }

func startFakeWorkerProcess(ctx context.Context, n uint64, computeMS float64, corrupt bool, onDone func()) bench.WorkerProcess {
	outR, outW := io.Pipe()
	inR, inW := io.Pipe()
	proc := &fakeWorkerProc{
		stdout:   outR,
		stdin:    inW,
		waitDone: make(chan struct{}),
	}
	go func() {
		defer close(proc.waitDone)
		defer func() {
			_ = outW.Close()
			if onDone != nil {
				onDone()
			}
		}()
		proc.exitCode = simulateWorkerProtocol(ctx, n, computeMS, corrupt, outW, inR)
	}()
	return proc
}

func simulateWorkerProtocol(ctx context.Context, n uint64, computeMS float64, corrupt bool, outW io.Writer, inR io.Reader) int {
	_ = ctx
	val := fibBigTest(n)
	bitlen := uint64(val.BitLen())
	var numLimbs uint64
	if bitlen > 0 {
		numLimbs = (bitlen-1)/64 + 1
	}
	sha := fibcSHA256Test(n, bitlen, val)
	sci, _ := fibc.FormatSciFromBigInt(val, fibc.DefaultSciPrecision)

	commit := fmt.Sprintf(
		`{"type":"COMMIT","protocol_version":2,"engine":"cpu-flint","n":%d,"bitlen":%d,"num_limbs":%d,"sha256":%q,"sci":%q,"compute_ms":%.2f,"max_roe":null}`+"\n",
		n, bitlen, numLimbs, sha, sci, computeMS,
	)
	if _, err := io.WriteString(outW, commit); err != nil {
		return 4
	}

	rawChal, err := io.ReadAll(inR)
	if err != nil {
		return 4
	}
	var chal struct {
		Primes []string `json:"primes"`
	}
	if uErr := json.Unmarshal(rawChal, &chal); uErr != nil || len(chal.Primes) != 8 {
		return 2
	}

	fnMods := make([]string, 8)
	fnm1Mods := make([]string, 8)
	for i, ps := range chal.Primes {
		p, _ := strconv.ParseUint(ps, 10, 64)
		pBig := new(big.Int).SetUint64(p)
		fn := new(big.Int).Mod(val, pBig).Uint64()
		fnm1 := uint64(1)
		if n > 0 {
			prev := fibBigTest(n - 1)
			fnm1 = new(big.Int).Mod(prev, pBig).Uint64()
		}
		if corrupt && i == 0 {
			fn ^= 1
		}
		fnMods[i] = strconv.FormatUint(fn, 10)
		fnm1Mods[i] = strconv.FormatUint(fnm1, 10)
	}

	proofPayload := map[string]any{
		"type":             "PROOF",
		"protocol_version": 2,
		"fn_mod_p":         fnMods,
		"fnm1_mod_p":       fnm1Mods,
		"cassini_ok":       true,
		"doubling_ok":      true,
		"verify_ms":        0.1,
	}
	proofBytes, _ := json.Marshal(proofPayload)
	proofBytes = append(proofBytes, '\n')
	if _, err := outW.Write(proofBytes); err != nil {
		return 4
	}
	return 0
}

func fibBigTest(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := uint64(1); i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return b
}

func fibcSHA256Test(n, bitlen uint64, val *big.Int) string {
	var numLimbs uint64
	if bitlen > 0 {
		numLimbs = (bitlen-1)/64 + 1
	}
	var hdr [24]byte
	copy(hdr[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)

	h := sha256.New()
	_, _ = h.Write(hdr[:])

	wordMask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(1))
	cur := new(big.Int).Set(val)
	var limbBuf [8]byte
	for i := uint64(0); i < numLimbs; i++ {
		limb := new(big.Int).And(cur, wordMask).Uint64()
		binary.LittleEndian.PutUint64(limbBuf[:], limb)
		_, _ = h.Write(limbBuf[:])
		cur.Rsh(cur, 64)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func simulateWorkerProtocolWithEngine(ctx context.Context, engine string, n uint64, computeMS float64, outW io.Writer, inR io.Reader) int {
	_ = ctx
	val := fibBigTest(n)
	bitlen := uint64(val.BitLen())
	var numLimbs uint64
	if bitlen > 0 {
		numLimbs = (bitlen-1)/64 + 1
	}
	sha := fibcSHA256Test(n, bitlen, val)
	sci, _ := fibc.FormatSciFromBigInt(val, fibc.DefaultSciPrecision)
	maxROEJSON := "null"
	if engine == "cuda-cufft" {
		maxROEJSON = "0.0625"
	}

	commit := fmt.Sprintf(
		`{"type":"COMMIT","protocol_version":2,"engine":%q,"n":%d,"bitlen":%d,"num_limbs":%d,"sha256":%q,"sci":%q,"compute_ms":%.2f,"max_roe":%s}`+"\n",
		engine, n, bitlen, numLimbs, sha, sci, computeMS, maxROEJSON,
	)
	if _, err := io.WriteString(outW, commit); err != nil {
		return 4
	}

	rawChal, err := io.ReadAll(inR)
	if err != nil {
		return 4
	}
	var chal struct {
		Primes []string `json:"primes"`
	}
	if uErr := json.Unmarshal(rawChal, &chal); uErr != nil || len(chal.Primes) != 8 {
		return 2
	}

	fnMods := make([]string, 8)
	fnm1Mods := make([]string, 8)
	for i, ps := range chal.Primes {
		p, _ := strconv.ParseUint(ps, 10, 64)
		pBig := new(big.Int).SetUint64(p)
		fn := new(big.Int).Mod(val, pBig).Uint64()
		fnm1 := uint64(1)
		if n > 0 {
			prev := fibBigTest(n - 1)
			fnm1 = new(big.Int).Mod(prev, pBig).Uint64()
		}
		fnMods[i] = strconv.FormatUint(fn, 10)
		fnm1Mods[i] = strconv.FormatUint(fnm1, 10)
	}

	proofPayload := map[string]any{
		"type":             "PROOF",
		"protocol_version": 2,
		"fn_mod_p":         fnMods,
		"fnm1_mod_p":       fnm1Mods,
		"cassini_ok":       true,
		"doubling_ok":      true,
		"verify_ms":        0.1,
	}
	proofBytes, _ := json.Marshal(proofPayload)
	proofBytes = append(proofBytes, '\n')
	if _, err := outW.Write(proofBytes); err != nil {
		return 4
	}
	return 0
}

func TestColabBenchCuFFTAndRemoteBuild(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	cudaSrcDir := filepath.Join(tmpDir, "engines", "cuda")
	if err := os.MkdirAll(filepath.Join(cudaSrcDir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir cudaSrcDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cudaSrcDir, "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatalf("write Makefile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cudaSrcDir, "src", "main.cu"), []byte("int main(){return 0;}\n"), 0o644); err != nil {
		t.Fatalf("write main.cu: %v", err)
	}

	var mu sync.Mutex
	var newCount, stopCount, usageCount, buildCount, runCount int
	var workerSpecs [][]string

	runner := &fakeColabRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			mu.Lock()
			defer mu.Unlock()
			switch subcommandOf(spec.Args) {
			case "usage":
				usageCount++
				if usageCount == 1 {
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 7.52/hr\nActive assignments: 0\n"}, nil
				}
				return colab.RunResult{Stdout: "Current balance: 99.85 compute units\nUsage rate: 7.52/hr\nActive assignments: 0\n"}, nil
			case "new":
				newCount++
				return colab.RunResult{Stdout: "[colab] READY\n"}, nil
			case "stop":
				stopCount++
				return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			cmdStr := spec.Args[len(spec.Args)-1]
			if strings.Contains(cmdStr, "make -C /tmp/fibgpu/src/engines/cuda remote-build") {
				mu.Lock()
				buildCount++
				mu.Unlock()
				inR, inW := io.Pipe()
				outR, outW := io.Pipe()
				errR, errW := io.Pipe()
				var wg sync.WaitGroup
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, _ = io.Copy(io.Discard, inR)
					_ = outW.Close()
					_ = errW.Close()
				}()
				return &colab.Stream{
					Stdin:  inW,
					Stdout: outR,
					Stderr: errR,
					Wait: func() (int, error) {
						wg.Wait()
						return 0, nil
					},
				}, nil
			}

			mu.Lock()
			runCount++
			workerSpecs = append(workerSpecs, slices.Clone(spec.Args))
			mu.Unlock()
			n := parseNArg(t, spec.Args)
			outR, outW := io.Pipe()
			inR, inW := io.Pipe()
			errR, errW := io.Pipe()
			doneCh := make(chan struct{})
			var code int
			go func() {
				defer close(doneCh)
				defer func() { _ = outW.Close(); _ = errW.Close() }()
				code = simulateWorkerProtocolWithEngine(ctx, "cuda-cufft", n, 0.5, outW, inR)
			}()
			return &colab.Stream{
				Stdout: outR,
				Stdin:  inW,
				Stderr: errR,
				Wait: func() (int, error) {
					<-doneCh
					return code, nil
				},
			}, nil
		},
	}

	res, err := bench.Run(t.Context(), bench.Config{
		Target:        "colab",
		Engine:        "cuda-cufft",
		Accelerator:   "L4",
		AllowSlowFP64: true,
		RemoteBuild:   true,
		Warmup:        1,
		Runs:          2,
		Timeout:       5 * time.Second,
		NoFibCPU:      true,
		Quiet:         true,
		CUDASourceDir: cudaSrcDir,
		Ns:            []uint64{10},
	}, bench.Deps{
		Client:    colab.NewClient(runner, ""),
		Preflight: func(context.Context) error { return nil },
	})
	if err != nil {
		t.Fatalf("bench.Run cuda-cufft remote-build failed: %v", err)
	}
	if newCount != 1 || stopCount != 1 || buildCount != 1 || runCount != 3 || res.CUDelta <= 0 {
		t.Fatalf("unexpected counts new=%d stop=%d build=%d run=%d cu_delta=%v", newCount, stopCount, buildCount, runCount, res.CUDelta)
	}
	if len(workerSpecs) == 0 || !strings.Contains(strings.Join(workerSpecs[0], " "), "/tmp/fibgpu/fib_cuda --mode cufft --n 10 --allow-slow-fp64") {
		t.Fatalf("unexpected cuda-cufft worker command: %v", workerSpecs)
	}

	// Slow FP64 without --allow-slow-fp64 -> ErrUsage, 0 new calls.
	for _, acc := range []string{"T4", "L4", "G4"} {
		if _, gErr := bench.Run(t.Context(), bench.Config{
			Target:        "colab",
			Engine:        "cuda-cufft",
			Accelerator:   acc,
			Warmup:        0,
			Runs:          1,
			CUDASourceDir: cudaSrcDir,
			RemoteBuild:   true,
			Ns:            []uint64{10},
		}, bench.Deps{}); !errors.Is(gErr, bench.ErrUsage) {
			t.Errorf("slow FP64 %s err = %v, want ErrUsage", acc, gErr)
		}
	}

	// Invalid RemoteBuild targets -> ErrUsage.
	if _, gErr := bench.Run(t.Context(), bench.Config{
		Target:      "local",
		Engine:      "cuda-cufft",
		RemoteBuild: true,
		Warmup:      0,
		Runs:        1,
		Ns:          []uint64{10},
	}, bench.Deps{}); !errors.Is(gErr, bench.ErrUsage) {
		t.Errorf("local RemoteBuild err = %v, want ErrUsage", gErr)
	}

	// Missing CUDASourceDir when RemoteBuild is true -> ErrInfra.
	if _, gErr := bench.Run(t.Context(), bench.Config{
		Target:      "colab",
		Engine:      "cuda-cufft",
		Accelerator: "A100",
		RemoteBuild: true,
		Warmup:      0,
		Runs:        1,
		Ns:          []uint64{10},
	}, bench.Deps{}); !errors.Is(gErr, bench.ErrInfra) {
		t.Errorf("missing CUDASourceDir err = %v, want ErrInfra", gErr)
	}
}

func TestBenchCUDANTT(t *testing.T) {
	t.Parallel()

	var capturedArgs [][]string
	res, err := bench.Run(t.Context(), bench.Config{
		Target:         "local",
		Engine:         "cuda-ntt",
		Warmup:         0,
		Runs:           2,
		NoFibCPU:       true,
		Quiet:          true,
		LocalWorkerBin: "/mock/fib_cuda",
		Ns:             []uint64{10},
	}, bench.Deps{
		StartLocalWorker: func(ctx context.Context, _ string, args []string) (bench.WorkerProcess, error) {
			capturedArgs = append(capturedArgs, slices.Clone(args))
			outR, outW := io.Pipe()
			inR, inW := io.Pipe()
			proc := &fakeWorkerProc{
				stdout:   outR,
				stdin:    inW,
				waitDone: make(chan struct{}),
			}
			go func() {
				defer close(proc.waitDone)
				defer func() { _ = outW.Close() }()
				proc.exitCode = simulateWorkerProtocolWithEngine(ctx, "cuda-ntt", 10, 0.25, outW, inR)
			}()
			return proc, nil
		},
	})
	if err != nil {
		t.Fatalf("bench.Run cuda-ntt failed: %v", err)
	}
	if res.Engine != "cuda-ntt" || len(res.Results) != 1 || !res.Results[0].Verified {
		t.Fatalf("unexpected cuda-ntt bench result: %+v", res)
	}
	if len(capturedArgs) != 2 || !slices.Equal(capturedArgs[0], []string{"--mode", "ntt", "--n", "10"}) {
		t.Fatalf("unexpected cuda-ntt worker args: %v", capturedArgs)
	}
}

func TestColabBenchExitClassificationAndGlobalTimeout(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("colab-flint"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	// Regression GO-ANOM-02: Colab worker exiting 3 or 4 without COMMIT, or failing verification
	// with SSH Wait() returning sshCtx.Err() == context.Canceled, must NEVER map to ErrTimeoutOrCanceled.
	for _, tc := range []struct {
		name         string
		emitTampered bool
		exitCode     int
		wantErr      error
	}{
		{name: "colab_worker_exit_3_self_check", exitCode: 3, wantErr: bench.ErrVerify},
		{name: "colab_worker_exit_4_vram_guard", exitCode: 4, wantErr: bench.ErrInfra},
		{name: "colab_tampered_proof_kill_wait_canceled", emitTampered: true, exitCode: 0, wantErr: bench.ErrVerify},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runner := &fakeColabRunner{
				runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
					switch subcommandOf(spec.Args) {
					case "usage":
						return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
					case "new":
						return colab.RunResult{Stdout: "[colab] READY\n"}, nil
					case "stop":
						return colab.RunResult{Stdout: "[colab] stopped\n"}, nil
					default:
						return colab.RunResult{}, nil
					}
				},
				streamFn: func(sshCtx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
					outR, outW := io.Pipe()
					inR, inW := io.Pipe()
					errR, errW := io.Pipe()
					doneCh := make(chan struct{})
					go func() {
						defer close(doneCh)
						defer func() { _ = outW.Close(); _ = errW.Close() }()
						if tc.emitTampered {
							_ = simulateWorkerProtocol(sshCtx, 100, 1.0, true, outW, inR)
							return
						}
						_, _ = io.WriteString(errW, "remote worker failed\n")
					}()
					return &colab.Stream{
						Stdout: outR,
						Stdin:  inW,
						Stderr: errR,
						Wait: func() (int, error) {
							<-doneCh
							// Mirror real ExecRunner.StartStream Wait(), which returns sshCtx.Err() if canceled.
							if sshCtx.Err() != nil {
								return tc.exitCode, sshCtx.Err()
							}
							if tc.exitCode != 0 {
								return tc.exitCode, fmt.Errorf("exit status %d", tc.exitCode)
							}
							return 0, nil
						},
					}, nil
				},
			}

			_, err := bench.Run(t.Context(), bench.Config{
				Target:         "colab",
				Engine:         "cpu-flint",
				Accelerator:    "cpu",
				Warmup:         0,
				Runs:           1,
				NoFibCPU:       true,
				LocalWorkerBin: binPath,
				Ns:             []uint64{100},
			}, bench.Deps{
				Client:    colab.NewClient(runner, ""),
				Preflight: func(context.Context) error { return nil },
				DeployBinary: func(context.Context, *colab.Client, colab.DeployOptions) (colab.DeployResult, error) {
					return colab.DeployResult{RemotePath: "/tmp/fibgpu/fib_flint", Uploaded: true}, nil
				},
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("%s got err=%v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}

	// Regression GO-ANOM-07: --timeout applies ONCE globally across all runs rather than resetting per run.
	var firstDeadline time.Time
	var secondDeadline time.Time
	var callIdx atomic.Int32
	_, err := bench.Run(t.Context(), bench.Config{
		Target:         "local",
		Engine:         "cpu-flint",
		Warmup:         0,
		Runs:           2,
		Timeout:        5 * time.Second,
		NoFibCPU:       true,
		Quiet:          true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		StartLocalWorker: func(runCtx context.Context, _ string, _ []string) (bench.WorkerProcess, error) {
			dl, ok := runCtx.Deadline()
			if !ok {
				t.Error("expected deadline on runCtx")
			}
			if callIdx.Add(1) == 1 {
				firstDeadline = dl
				time.Sleep(15 * time.Millisecond)
			} else {
				secondDeadline = dl
			}
			return startFakeWorkerProcess(runCtx, 10, 0.5, false, nil), nil
		},
	})
	if err != nil {
		t.Fatalf("global timeout bench.Run failed: %v", err)
	}
	if !firstDeadline.Equal(secondDeadline) {
		t.Fatalf("expected identical global campaign deadline across runs, got first=%v second=%v", firstDeadline, secondDeadline)
	}

	// Regression GO-ANOM-06: incomplete SSH stream closes all non-nil pipes and oversized stderr (>64 KiB) is capped cleanly.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	_, incErr := bench.Run(t.Context(), bench.Config{
		Target:         "colab",
		Engine:         "cpu-flint",
		Accelerator:    "cpu",
		Warmup:         0,
		Runs:           1,
		NoFibCPU:       true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		Preflight: func(context.Context) error { return nil },
		DeployBinary: func(context.Context, *colab.Client, colab.DeployOptions) (colab.DeployResult, error) {
			return colab.DeployResult{RemotePath: "/tmp/fibgpu/fib_flint", Uploaded: true}, nil
		},
		Client: colab.NewClient(&fakeColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch subcommandOf(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new", "stop":
					return colab.RunResult{Stdout: "[colab] ok\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(context.Context, colab.CommandSpec) (*colab.Stream, error) {
				// Non-nil pipes with nil Wait triggers closeColabStreamPipes cleanup.
				return &colab.Stream{Stdin: inW, Stdout: outR, Stderr: errR}, nil
			},
		}, ""),
	})
	_ = inR.Close()
	_ = outW.Close()
	_ = errW.Close()
	if !errors.Is(incErr, bench.ErrInfra) {
		t.Fatalf("incomplete stream with non-nil pipes got %v, want ErrInfra", incErr)
	}

	// Oversized Colab stderr (> 64 KiB) must drain without blocking and stay capped.
	_, bigErr := bench.Run(t.Context(), bench.Config{
		Target:         "colab",
		Engine:         "cpu-flint",
		Accelerator:    "cpu",
		Warmup:         0,
		Runs:           1,
		NoFibCPU:       true,
		LocalWorkerBin: binPath,
		Ns:             []uint64{10},
	}, bench.Deps{
		Preflight: func(context.Context) error { return nil },
		DeployBinary: func(context.Context, *colab.Client, colab.DeployOptions) (colab.DeployResult, error) {
			return colab.DeployResult{RemotePath: "/tmp/fibgpu/fib_flint", Uploaded: true}, nil
		},
		Client: colab.NewClient(&fakeColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch subcommandOf(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new", "stop":
					return colab.RunResult{Stdout: "[colab] ok\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(context.Context, colab.CommandSpec) (*colab.Stream, error) {
				oR, oW := io.Pipe()
				_, iW := io.Pipe()
				eR, eW := io.Pipe()
				done := make(chan struct{})
				go func() {
					defer close(done)
					_, _ = io.WriteString(eW, "first-line\n"+strings.Repeat("Z", 128*1024))
					_ = eW.Close()
					_ = oW.Close()
				}()
				return &colab.Stream{
					Stdout: oR,
					Stdin:  iW,
					Stderr: eR,
					Wait: func() (int, error) {
						<-done
						return 4, errors.New("exit 4")
					},
				}, nil
			},
		}, ""),
	})
	if !errors.Is(bigErr, bench.ErrInfra) || !strings.Contains(bigErr.Error(), "first-line") {
		t.Fatalf("oversized stderr got %v, want ErrInfra with first-line", bigErr)
	}
}

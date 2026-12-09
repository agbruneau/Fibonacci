package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/protocol"
)

func startSimulatedBenchWorker(n uint64, corrupt bool) func(ctx context.Context, bin string, args []string) (bench.WorkerProcess, error) {
	inner := startSimulatedFlintWorker(n, corrupt, false, false, false)
	return func(ctx context.Context, bin string, args []string) (bench.WorkerProcess, error) {
		return inner(ctx, bin, args)
	}
}

func TestBenchLocalHumanJSONAndOut(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	outText := filepath.Join(tmpDir, "audit.txt")

	deps := benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		resolveFibCPU:    func(string) (string, error) { return "/mock/fibcalc", nil },
		crossCheckFn: func(_ context.Context, n uint64) (string, error) {
			return testFIBCSHA(n), nil
		},
		startLocalWorker: func(ctx context.Context, bin string, args []string) (bench.WorkerProcess, error) {
			var n uint64
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "--n" {
					n, _ = ParseUint64Strict(args[i+1])
				}
			}
			return startSimulatedBenchWorker(n, false)(ctx, bin, args)
		},
	}

	cfg := BenchConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineAuto,
			EffectiveEngine: EngineCPUFlint,
			Timeout:         5 * time.Second,
			JSON:            true,
			Quiet:           true,
		},
		Warmup: 1,
		Runs:   3,
		Out:    outText,
		Ns:     []uint64{10, 20},
	}

	var out, errBuf bytes.Buffer
	code := benchWithDeps(t.Context(), cfg, IO{Out: &out, Err: &errBuf}, deps)
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("bench local JSON code=%d err=%q", code, errBuf.String())
	}

	var decoded BenchResult
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid bench JSON %q: %v", out.String(), err)
	}
	if decoded.SchemaVersion != 2 || decoded.Engine != EngineCPUFlint || decoded.Target != TargetLocal ||
		decoded.Accelerator != TargetLocal || decoded.Warmup != 1 || decoded.Runs != 3 ||
		decoded.CUBefore != nil || decoded.CUAfter != nil || decoded.CUDelta != 0 || len(decoded.Results) != 2 {
		t.Fatalf("unexpected bench JSON payload: %+v", decoded)
	}
	if decoded.Results[0].N != 10 || decoded.Results[1].N != 20 || !decoded.Results[0].Verified || !decoded.Results[1].Verified {
		t.Fatalf("unexpected bench entries: %+v", decoded.Results)
	}

	outBytes, err := os.ReadFile(outText)
	if err != nil {
		t.Fatalf("read --out file: %v", err)
	}
	if !strings.Contains(string(outBytes), `"schema_version":2`) {
		t.Errorf("expected JSON in --out file when --json set, got %q", string(outBytes))
	}

	// Human mode with progress on stderr and audit table on --out.
	out.Reset()
	errBuf.Reset()
	humanOut := filepath.Join(tmpDir, "audit-human.txt")
	cfg.JSON = false
	cfg.Quiet = false
	cfg.Out = humanOut
	code = benchWithDeps(t.Context(), cfg, IO{Out: &out, Err: &errBuf}, deps)
	if code != ExitOK {
		t.Fatalf("bench local human code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "[fibgpu] benchmarking F(10)") {
		t.Errorf("expected progress output on stderr when not -q, got %q", errBuf.String())
	}
	if !strings.Contains(out.String(), "accelerator=local\n") || !strings.Contains(out.String(), "cu_before=null\n") || !strings.Contains(out.String(), "n=20 verified=true ") {
		t.Errorf("unexpected human stdout:\n%s", out.String())
	}
	humanAudit, err := os.ReadFile(humanOut)
	if err != nil || !strings.Contains(string(humanAudit), "# FibGPU benchmark audit report\n") {
		t.Fatalf("unexpected human audit file (%v):\n%s", err, string(humanAudit))
	}
}

func TestBenchColabAndErrorMappings(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("elf"), 0o755); err != nil {
		t.Fatalf("write fake worker: %v", err)
	}

	var mu sync.Mutex
	var usageCalls int
	var stopCalls atomic.Int32
	var fibCPUChecked bool

	runner := &colabBenchTestRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			mu.Lock()
			defer mu.Unlock()
			sub := colabTestSubcmd(spec.Args)
			switch sub {
			case "usage":
				usageCalls++
				if usageCalls == 1 {
					return colab.RunResult{Stdout: "Current balance: 120.50 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				}
				return colab.RunResult{Stdout: "Current balance: 120.42 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
			case "new":
				return colab.RunResult{Stdout: "[colab] READY\n"}, nil
			case "stop":
				stopCalls.Add(1)
				return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			if spec.Args[0] != "--auth=adc" || spec.Args[1] != "--config" || spec.Args[2] != "/tmp/bench-colab.json" {
				t.Errorf("expected --auth=adc --config prefix, got %v", spec.Args)
			}
			var n uint64
			for i := 0; i < len(spec.Args)-1; i++ {
				if spec.Args[i] == "--n" {
					n, _ = ParseUint64Strict(spec.Args[i+1])
				}
			}
			p, err := startSimulatedFlintWorker(n, false, false, false, false)(ctx, "", nil)
			if err != nil {
				return nil, err
			}
			return &colab.Stream{
				Stdout: io.NopCloser(p.Stdout()),
				Stdin:  p.Stdin(),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait:   p.Wait,
			}, nil
		},
	}

	deps := benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
		newClient: func(cfgPath string) *colab.Client {
			return colab.NewClient(runner, cfgPath)
		},
		preflight: func(context.Context) error { return nil },
		deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
			return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
		},
		crossCheckFn: func(_ context.Context, n uint64) (string, error) {
			fibCPUChecked = true
			return testFIBCSHA(n), nil
		},
	}

	var out, errBuf bytes.Buffer
	code := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{
			Target:          TargetColab,
			Engine:          EngineCPUFlint,
			EffectiveEngine: EngineCPUFlint,
			Accelerator:     AccelCPU,
			HighMem:         true,
			ColabConfig:     "/tmp/bench-colab.json",
			Timeout:         5 * time.Second,
			JSON:            true,
			Quiet:           true,
		},
		Warmup: 1,
		Runs:   2,
		Ns:     []uint64{10},
	}, IO{Out: &out, Err: &errBuf}, deps)
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("bench colab code=%d err=%q", code, errBuf.String())
	}
	if !fibCPUChecked || stopCalls.Load() != 1 {
		t.Fatalf("expected local FibCPU cross-check and SessionGuard stop, fibCPU=%v stop=%d", fibCPUChecked, stopCalls.Load())
	}
	var decoded BenchResult
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid colab bench JSON: %v", err)
	}
	if decoded.Accelerator != AccelCPU || decoded.CUBefore == nil || decoded.CUAfter == nil || decoded.CUDelta <= 0 {
		t.Fatalf("unexpected colab bench CU/acc fields: %+v", decoded)
	}

	// Error mappings: canceled -> 5, GPU J0 -> 4, missing worker -> 4, verify mismatch -> 3, invalid usage -> 2.
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if c := benchWithDeps(canceled, BenchConfig{}, IO{}, defaultBenchDeps()); c != ExitTimeoutOrCanceled {
		t.Errorf("canceled code=%d, want 5", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{Target: TargetColab, Accelerator: AccelA100, EffectiveEngine: EngineCUDACuFFT, RemoteBuild: true, NoFibCPU: true},
		Warmup:       0,
		Runs:         1,
		Ns:           []uint64{10},
	}, IO{}, benchDeps{
		resolveCUDASourceDir: func() (string, error) { return "", errors.New("engines/cuda missing") },
	}); c != ExitInfra {
		t.Errorf("cuda-cufft bench missing source dir code=%d, want 4", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{Target: TargetColab, Accelerator: AccelT4, EffectiveEngine: EngineCUDACuFFT},
	}, IO{}, defaultBenchDeps()); c != ExitUsage {
		t.Errorf("cuda-cufft bench slow-FP64 T4 code=%d, want 2", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCUDACuFFT, RemoteBuild: true},
	}, IO{}, defaultBenchDeps()); c != ExitUsage {
		t.Errorf("local remote-build bench code=%d, want 2", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCUDANTT}}, IO{}, benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "", errors.New("missing fib_cuda") },
	}); c != ExitInfra {
		t.Errorf("cuda-ntt missing worker code=%d, want 4", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: "bogus"}}, IO{}, defaultBenchDeps()); c != ExitInfra {
		t.Errorf("unsupported engine code=%d, want 4", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint}}, IO{}, benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "", errors.New("missing worker") },
	}); c != ExitInfra {
		t.Errorf("missing worker code=%d, want 4", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true},
		Warmup:       0,
		Runs:         1,
		Ns:           []uint64{10},
	}, IO{}, benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
		startLocalWorker: startSimulatedBenchWorker(10, true),
	}); c != ExitVerifyFailed {
		t.Errorf("corrupt proof code=%d, want 3", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true},
		Warmup:       -1,
		Runs:         1,
		Ns:           []uint64{10},
	}, IO{}, benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
	}); c != ExitUsage {
		t.Errorf("invalid warmup code=%d, want 2", c)
	}
	if c := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true},
		Warmup:       0,
		Runs:         1,
		Ns:           []uint64{10},
	}, IO{Out: brokenWriter{}}, benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
		startLocalWorker: startSimulatedBenchWorker(10, false),
	}); c != ExitInfra {
		t.Errorf("broken stdout code=%d, want 4", c)
	}
	if c := mapBenchError(t.Context(), protocol.ErrProtocolViolation); c != ExitVerifyFailed {
		t.Errorf("mapBenchError ErrProtocolViolation = %d, want 3", c)
	}
	if c := mapBenchError(t.Context(), colab.ErrTimeout); c != ExitTimeoutOrCanceled {
		t.Errorf("mapBenchError ErrTimeout = %d, want 5", c)
	}
}

func TestBenchHelpersAndMissingFibCPU(t *testing.T) {
	t.Parallel()

	d := defaultBenchDeps()
	if d.newClient == nil || d.startLocalWorker == nil || d.resolveFibCPU == nil {
		t.Fatalf("defaultBenchDeps missing hooks: %+v", d)
	}
	if client := d.newClient("/tmp/c.json"); client == nil || client.ColabConfig != "/tmp/c.json" {
		t.Fatalf("defaultBenchDeps.newClient unexpected: %+v", client)
	}

	var errBuf bytes.Buffer
	code := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, Quiet: true},
		Warmup:       0,
		Runs:         1,
		Ns:           []uint64{10},
	}, IO{Err: &errBuf}, benchDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		resolveFibCPU:    func(string) (string, error) { return "", oracle.ErrFibCPUNotFound },
	})
	if code != ExitInfra || !strings.Contains(errBuf.String(), "fibcalc") {
		t.Fatalf("missing FibCPU got code=%d err=%q", code, errBuf.String())
	}

	helperBin, helperArgs := testOSWorkerHelperCmd(t, "exit0")
	proc, err := startLocalBenchWorker(t.Context(), helperBin, helperArgs)
	if err != nil {
		t.Fatalf("startLocalBenchWorker helper failed: %v", err)
	}
	_, _ = io.ReadAll(proc.Stdout())
	_ = proc.Stdin().Close()
	if exitCode, wErr := proc.Wait(); exitCode != 0 || wErr != nil {
		t.Fatalf("startLocalBenchWorker Wait = (%d, %v)", exitCode, wErr)
	}
}

func TestBenchColabCuFFTRemoteBuild(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	cudaSrcDir := filepath.Join(tmpDir, "engines", "cuda")
	if err := os.MkdirAll(cudaSrcDir, 0o755); err != nil {
		t.Fatalf("mkdir cudaSrcDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cudaSrcDir, "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatalf("write Makefile: %v", err)
	}

	var remoteBuildCalled bool
	var out, errBuf bytes.Buffer
	code := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{
			Target:          TargetColab,
			Engine:          EngineAuto,
			EffectiveEngine: EngineCUDACuFFT,
			Accelerator:     AccelA100,
			HighMem:         true,
			RemoteBuild:     true,
			NoFibCPU:        true,
			JSON:            true,
			Quiet:           true,
		},
		Warmup: 0,
		Runs:   1,
		Ns:     []uint64{10},
	}, IO{Out: &out, Err: &errBuf}, benchDeps{
		resolveWorkerBin: func(string, string) (string, error) {
			return "", errors.New("must not require prebuilt fib_cuda")
		},
		resolveCUDASourceDir: func() (string, error) { return cudaSrcDir, nil },
		newClient: func(cfgPath string) *colab.Client {
			return colab.NewClient(&colabBenchTestRunner{
				runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
					switch colabTestSubcmd(spec.Args) {
					case "usage":
						return colab.RunResult{Stdout: "Current balance: 60.00 compute units\nUsage rate: 7.52/hr\nActive assignments: 0\n"}, nil
					case "new":
						return colab.RunResult{Stdout: "[colab] READY\n"}, nil
					case "stop":
						return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
					default:
						return colab.RunResult{}, nil
					}
				},
				streamFn: func(ctx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
					p, err := startSimulatedCuFFTWorker(10, 0.05)(ctx, "", nil)
					if err != nil {
						return nil, err
					}
					return &colab.Stream{
						Stdout: io.NopCloser(p.Stdout()),
						Stdin:  p.Stdin(),
						Stderr: io.NopCloser(strings.NewReader("")),
						Wait:   p.Wait,
					}, nil
				},
			}, cfgPath)
		},
		preflight: func(context.Context) error { return nil },
		deployRemoteBuild: func(_ context.Context, _ *colab.Client, opts colab.RemoteBuildOptions) (colab.DeployResult, error) {
			remoteBuildCalled = opts.SourceDir == cudaSrcDir && opts.RemotePath == "/tmp/fibgpu/fib_cuda"
			return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
		},
	})
	if code != ExitOK || !remoteBuildCalled {
		t.Fatalf("bench remote-build got code=%d called=%t err=%q", code, remoteBuildCalled, errBuf.String())
	}
}

func TestBenchColabDefaultResolverNoExe(t *testing.T) {
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)
	buildDir := filepath.Join(tmpDir, "build")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "fib_flint"), []byte("elf"), 0o755); err != nil {
		t.Fatalf("write stub fib_flint: %v", err)
	}

	var deployedLocal, deployedRemote string
	runner := &colabBenchTestRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch colabTestSubcmd(spec.Args) {
			case "usage":
				return colab.RunResult{Stdout: "Current balance: 50.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
			case "new":
				return colab.RunResult{Stdout: "[colab] READY\n"}, nil
			case "stop":
				return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			p, err := startSimulatedFlintWorker(10, false, false, false, false)(ctx, "", nil)
			if err != nil {
				return nil, err
			}
			return &colab.Stream{
				Stdout: io.NopCloser(p.Stdout()),
				Stdin:  p.Stdin(),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait:   p.Wait,
			}, nil
		},
	}

	var out, errBuf bytes.Buffer
	code := benchWithDeps(t.Context(), BenchConfig{
		TargetConfig: TargetConfig{
			Target:          TargetColab,
			Engine:          EngineCPUFlint,
			EffectiveEngine: EngineCPUFlint,
			Accelerator:     AccelCPU,
			NoFibCPU:        true,
			Quiet:           true,
		},
		Warmup: 0,
		Runs:   1,
		Ns:     []uint64{10},
	}, IO{Out: &out, Err: &errBuf}, benchDeps{
		newClient: func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
		preflight: func(context.Context) error { return nil },
		deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
			deployedLocal = opts.LocalPath
			deployedRemote = opts.RemotePath
			return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
		},
	})
	if code != ExitOK || deployedLocal != filepath.Join("build", "fib_flint") || deployedRemote != "/tmp/fibgpu/fib_flint" {
		t.Fatalf("bench colab default resolver got code=%d local=%q remote=%q err=%q", code, deployedLocal, deployedRemote, errBuf.String())
	}
}

func TestBenchMemoizedCrossCheckPerN(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	failOnce := true
	memo := newMemoizedCrossCheck(func(_ context.Context, n uint64) (string, error) {
		calls.Add(1)
		if n == 20 && failOnce {
			failOnce = false
			return "", errors.New("transient error")
		}
		return testFIBCSHA(n), nil
	})

	want10 := testFIBCSHA(10)
	for i := 0; i < 4; i++ {
		got, err := memo(t.Context(), 10)
		if err != nil || got != want10 {
			t.Fatalf("memo(10) call %d = (%q, %v)", i, got, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("expected exactly 1 underlying call for repeated n=10, got %d", calls.Load())
	}

	// Transient errors must NOT be cached.
	if _, err := memo(t.Context(), 20); err == nil {
		t.Fatal("expected first n=20 call to fail")
	}
	got20, err := memo(t.Context(), 20)
	if err != nil || got20 != testFIBCSHA(20) {
		t.Fatalf("retry n=20 = (%q, %v)", got20, err)
	}
	if _, err := memo(t.Context(), 20); err != nil {
		t.Fatalf("cached n=20 = %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 total underlying calls (1 for 10, 2 for 20), got %d", calls.Load())
	}

	// buildBenchDeps attaches memoized cross-check automatically when !NoFibCPU && crossCheckFn == nil && Ns <= MaxFibCPUParityN.
	bDeps := buildBenchDeps(BenchConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint},
		Ns:           []uint64{10, 20},
	}, benchDeps{}, "/mock/fibcalc")
	if bDeps.CrossCheckFn == nil {
		t.Fatal("expected buildBenchDeps to wire memoized CrossCheckFn when fibcpuBin is set")
	}
}

type colabBenchTestRunner struct {
	runFn    func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error)
	streamFn func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error)
}

func (r *colabBenchTestRunner) Run(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	if r.runFn != nil {
		return r.runFn(ctx, spec)
	}
	return colab.RunResult{}, nil
}

func (r *colabBenchTestRunner) StartStream(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
	if r.streamFn != nil {
		return r.streamFn(ctx, spec)
	}
	return nil, errors.New("stream not configured")
}

func colabTestSubcmd(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "--auth=adc" {
			continue
		}
		if args[i] == "--config" {
			i++
			continue
		}
		return args[i]
	}
	return ""
}

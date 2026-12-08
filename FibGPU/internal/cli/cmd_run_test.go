package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/protocol"
)

type fakeWorker struct {
	mu           sync.Mutex
	stdoutReader io.Reader
	stdinWriter  io.WriteCloser
	stderrText   string
	exitCode     int
	waitErr      error
	killed       bool
	waitDone     chan struct{}
}

func (f *fakeWorker) Stdout() io.Reader     { return f.stdoutReader }
func (f *fakeWorker) Stdin() io.WriteCloser { return f.stdinWriter }
func (f *fakeWorker) StderrText() string    { return f.stderrText }
func (f *fakeWorker) Wait() (int, error)    { <-f.waitDone; return f.exitCode, f.waitErr }
func (f *fakeWorker) Kill() error           { f.mu.Lock(); f.killed = true; f.mu.Unlock(); return nil }
func (f *fakeWorker) wasKilled() bool       { f.mu.Lock(); defer f.mu.Unlock(); return f.killed }

func startSimulatedFlintWorker(
	n uint64,
	corruptResidue bool,
	cassiniFalse bool,
	doublingFalse bool,
	writeExports bool,
) func(ctx context.Context, bin string, args []string) (workerProcess, error) {
	return func(ctx context.Context, _ string, args []string) (workerProcess, error) {
		val := fibBigForVerifyTest(int(n))
		sha, bitlen, numLimbs, err := fibc.SHA256FromBigInt(n, val)
		if err != nil {
			return nil, err
		}
		top18, err := oracle.Top18Digits(n)
		if err != nil {
			return nil, err
		}
		mod18 := oracle.FormatMod10e18(n)

		var exportBin, exportDec string
		for i := 0; i < len(args)-1; i++ {
			switch args[i] {
			case "--export-bin":
				exportBin = args[i+1]
			case "--export-dec":
				exportDec = args[i+1]
			}
		}

		outR, outW := io.Pipe()
		inR, inW := io.Pipe()
		fw := &fakeWorker{
			stdoutReader: outR,
			stdinWriter:  inW,
			waitDone:     make(chan struct{}),
		}

		go func() {
			defer close(fw.waitDone)
			defer func() { _ = outW.Close() }()

			commit := fmt.Sprintf(
				`{"type":"COMMIT","protocol_version":1,"engine":"cpu-flint","n":%d,"bitlen":%d,"num_limbs":%d,"sha256":%q,"top18_digits":%q,"mod10e18":%q,"compute_ms":0.25,"max_roe":null}`+"\n",
				n, bitlen, numLimbs, sha, top18, mod18,
			)
			if _, wErr := io.WriteString(outW, commit); wErr != nil {
				return
			}

			rawChal, rErr := io.ReadAll(inR)
			if rErr != nil {
				return
			}
			var chal struct {
				Primes []string `json:"primes"`
			}
			if jErr := json.Unmarshal(rawChal, &chal); jErr != nil || len(chal.Primes) != 8 {
				fw.exitCode = 2
				return
			}

			fnMods := make([]string, 8)
			fnm1Mods := make([]string, 8)
			for i, ps := range chal.Primes {
				var p uint64
				_, _ = fmt.Sscanf(ps, "%d", &p)
				rFn, rFnm1 := oracle.FastDoublingModPairUint64(n, p)
				if corruptResidue && i == 0 {
					rFn ^= 1
				}
				fnMods[i] = fmt.Sprintf("%d", rFn)
				fnm1Mods[i] = fmt.Sprintf("%d", rFnm1)
			}

			proofPayload := map[string]any{
				"type":             "PROOF",
				"protocol_version": 1,
				"fn_mod_p":         fnMods,
				"fnm1_mod_p":       fnm1Mods,
				"cassini_ok":       !cassiniFalse,
				"doubling_ok":      !doublingFalse,
				"verify_ms":        0.15,
			}
			proofBytes, _ := json.Marshal(proofPayload)
			proofBytes = append(proofBytes, '\n')
			if _, wErr := outW.Write(proofBytes); wErr != nil {
				return
			}

			if writeExports && !corruptResidue && !cassiniFalse && !doublingFalse && !fw.wasKilled() && ctx.Err() == nil {
				if exportBin != "" {
					var buf bytes.Buffer
					if eErr := fibc.WriteBigInt(&buf, n, val); eErr == nil {
						_ = os.WriteFile(exportBin, buf.Bytes(), 0o600)
					}
				}
				if exportDec != "" {
					_ = os.WriteFile(exportDec, []byte(val.String()+"\n"), 0o600)
				}
			}
		}()

		return fw, nil
	}
}

func TestRunLocalCPUFlintHappyPathAndAtomicExports(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	outBin := filepath.Join(tmpDir, "fib10.fibc")
	outDec := filepath.Join(tmpDir, "fib10.dec")

	deps := runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		resolveFibCPU:    func(string) (string, error) { return "/mock/fibcalc", nil },
		crossCheckFn: func(context.Context, uint64) (string, error) {
			return "000000000000000055", nil
		},
		startWorker: startSimulatedFlintWorker(10, false, false, false, true),
	}

	cfg := RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineAuto,
			EffectiveEngine: EngineCPUFlint,
			Timeout:         5 * time.Second,
			JSON:            true,
			Quiet:           true,
		},
		N:         10,
		ExportBin: outBin,
		ExportDec: outDec,
	}

	var out, errBuf bytes.Buffer
	code := runWithDeps(t.Context(), cfg, IO{Out: &out, Err: &errBuf}, deps)
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("run happy path code=%d err=%q", code, errBuf.String())
	}

	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid run JSON %q: %v", out.String(), err)
	}
	if decoded["schema_version"] != float64(1) || decoded["verified"] != true ||
		decoded["accelerator"] != "local" || decoded["max_roe"] != nil ||
		decoded["fibcpu_cross_check"] != true || decoded["cu_delta"] != float64(0) ||
		decoded["mod10e18"] != "000000000000000055" {
		t.Errorf("unexpected run JSON payload: %v", decoded)
	}

	decBytes, err := os.ReadFile(outDec)
	if err != nil || string(decBytes) != "55\n" {
		t.Errorf("export-dec got %q err=%v, want \"55\\n\"", string(decBytes), err)
	}
	binFile, err := os.Open(outBin)
	if err != nil {
		t.Fatalf("open export-bin: %v", err)
	}
	defer func() { _ = binFile.Close() }()
	gotN, gotVal, rErr := fibc.ReadBigInt(binFile)
	if rErr != nil || gotN != 10 || gotVal.Int64() != 55 {
		t.Errorf("export-bin read got (n=%d, val=%v, err=%v)", gotN, gotVal, rErr)
	}

	// Confirm no leftover temp files remain in tmpDir.
	entries, _ := os.ReadDir(tmpDir)
	if len(entries) != 2 {
		t.Errorf("expected exactly 2 files after atomic rename, got %d", len(entries))
	}

	// Verify human output, progress line, and --zstd arg construction.
	out.Reset()
	errBuf.Reset()
	humanCfg := RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCPUFlint,
			EffectiveEngine: EngineCPUFlint,
			NoFibCPU:        true,
			Quiet:           false,
		},
		N:         10,
		ExportBin: filepath.Join(tmpDir, "fib10.fibc.zst"),
		Zstd:      true,
	}
	code = runWithDeps(t.Context(), humanCfg, IO{Out: &out, Err: &errBuf}, deps)
	if code != ExitOK || !strings.Contains(errBuf.String(), "[fibgpu] computing F(10)") ||
		!strings.Contains(out.String(), "verified=true\n") {
		t.Errorf("human run got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestRunPostProofAtomicityRejectsExportsOnVerificationFailure(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		corruptRes    bool
		cassiniFalse  bool
		doublingFalse bool
	}{
		{name: "corrupt residue", corruptRes: true},
		{name: "cassini false", cassiniFalse: true},
		{name: "doubling false", doublingFalse: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tmpDir := t.TempDir()
			outBin := filepath.Join(tmpDir, "fail.fibc")
			outDec := filepath.Join(tmpDir, "fail.dec")

			var spawned *fakeWorker
			innerStart := startSimulatedFlintWorker(10, tc.corruptRes, tc.cassiniFalse, tc.doublingFalse, true)
			deps := runDeps{
				resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
				crossCheckFn: func(context.Context, uint64) (string, error) {
					return "000000000000000055", nil
				},
				startWorker: func(ctx context.Context, bin string, args []string) (workerProcess, error) {
					p, err := innerStart(ctx, bin, args)
					if err != nil {
						return nil, err
					}
					spawned = p.(*fakeWorker)
					return p, nil
				},
			}

			cfg := RunConfig{
				TargetConfig: TargetConfig{
					Target:          TargetLocal,
					Engine:          EngineCPUFlint,
					EffectiveEngine: EngineCPUFlint,
					Timeout:         5 * time.Second,
					Quiet:           true,
				},
				N:         10,
				ExportBin: outBin,
				ExportDec: outDec,
			}

			var out, errBuf bytes.Buffer
			code := runWithDeps(t.Context(), cfg, IO{Out: &out, Err: &errBuf}, deps)
			if code != ExitVerifyFailed || out.Len() != 0 {
				t.Errorf("%s got code=%d out=%q, want code=3 empty stdout", tc.name, code, out.String())
			}
			if spawned == nil || !spawned.wasKilled() {
				t.Errorf("%s expected worker to be killed immediately after PROOF failure", tc.name)
			}
			if _, err := os.Stat(outBin); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: export-bin %s must not exist", tc.name, outBin)
			}
			if _, err := os.Stat(outDec); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: export-dec %s must not exist", tc.name, outDec)
			}
			entries, _ := os.ReadDir(tmpDir)
			if len(entries) != 0 {
				t.Errorf("%s: expected temp files cleaned up, remaining=%d", tc.name, len(entries))
			}
		})
	}
}

func TestRunErrorMappingsAndPreconditions(t *testing.T) {
	t.Parallel()

	// Missing worker binary -> ExitInfra (4).
	depsNoWorker := runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "", errors.New("fib_flint missing") },
	}
	var out, errBuf bytes.Buffer
	code := runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true, Quiet: true},
		N:            10,
	}, IO{Out: &out, Err: &errBuf}, depsNoWorker)
	if code != ExitInfra || out.Len() != 0 || !strings.Contains(errBuf.String(), "fib_flint missing") {
		t.Errorf("missing worker got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Missing FibCPU without --no-fibcpu -> ExitInfra (4).
	depsNoFibCPU := runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		resolveFibCPU:    func(string) (string, error) { return "", oracle.ErrFibCPUNotFound },
	}
	errBuf.Reset()
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, Quiet: true},
		N:            10,
	}, IO{Out: &out, Err: &errBuf}, depsNoFibCPU)
	if code != ExitInfra {
		t.Errorf("missing FibCPU got code=%d, want 4", code)
	}

	// Worker exiting 4 (e.g. RAM guard) -> ExitInfra (4) with diagnostic.
	depsRAM := runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker: func(context.Context, string, []string) (workerProcess, error) {
			r, w := io.Pipe()
			_ = w.Close()
			_, inW := io.Pipe()
			ch := make(chan struct{})
			close(ch)
			return &fakeWorker{
				stdoutReader: r,
				stdinWriter:  inW,
				stderrText:   "fib_flint: RAM pre-allocation guard exceeded",
				exitCode:     4,
				waitErr:      errors.New("exit status 4"),
				waitDone:     ch,
			}, nil
		},
	}
	errBuf.Reset()
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true, Quiet: true},
		N:            10,
	}, IO{Out: &out, Err: &errBuf}, depsRAM)
	if code != ExitInfra || !strings.Contains(errBuf.String(), "RAM pre-allocation guard") {
		t.Errorf("worker exit 4 got code=%d err=%q", code, errBuf.String())
	}

	// Export path is a directory or missing parent dir -> ExitInfra (4).
	errBuf.Reset()
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true, Quiet: true},
		N:            10,
		ExportBin:    t.TempDir(),
	}, IO{Out: &out, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
	})
	if code != ExitInfra {
		t.Errorf("export dir got code=%d, want 4", code)
	}

	errBuf.Reset()
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true, Quiet: true},
		N:            10,
		ExportDec:    filepath.Join(t.TempDir(), "no-such-dir", "out.dec"),
	}, IO{Out: &out, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
	})
	if code != ExitInfra {
		t.Errorf("missing export parent dir got code=%d, want 4", code)
	}

	// Start worker failure -> ExitInfra (4).
	errBuf.Reset()
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true, Quiet: true},
		N:            10,
	}, IO{Out: &out, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker: func(context.Context, string, []string) (workerProcess, error) {
			return nil, errors.New("exec failed")
		},
	})
	if code != ExitInfra {
		t.Errorf("startWorker error got code=%d, want 4", code)
	}

	// Broken stdout writer -> ExitInfra (4).
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, NoFibCPU: true, Quiet: true},
		N:            10,
	}, IO{Out: brokenWriter{}, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker:      startSimulatedFlintWorker(10, false, false, false, false),
	})
	if code != ExitInfra {
		t.Errorf("broken stdout got code=%d, want 4", code)
	}

	// Unsupported engine or missing cuda-ntt local binary -> ExitInfra (4).
	if c := runWithDeps(t.Context(), RunConfig{TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: "bogus"}}, IO{Out: &out, Err: &errBuf}, defaultRunDeps()); c != ExitInfra {
		t.Errorf("unsupported engine got code=%d, want 4", c)
	}
	if c := runWithDeps(t.Context(), RunConfig{TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCUDANTT}}, IO{Out: &out, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "", errors.New("missing fib_cuda") },
	}); c != ExitInfra {
		t.Errorf("missing cuda-ntt binary got code=%d, want 4", c)
	}

	// Canceled context -> ExitTimeoutOrCanceled (5).
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if c := runWithDeps(canceledCtx, RunConfig{TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint}}, IO{Out: &out, Err: &errBuf}, defaultRunDeps()); c != ExitTimeoutOrCanceled {
		t.Errorf("canceled ctx got code=%d, want 5", c)
	}
}

func TestRunColabCPUFlintAndExportGuards(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("elf-flint"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	// Missing parent directory for Colab export must fail fast before any colab new call (0 CU).
	for _, tc := range []struct {
		name string
		cfg  RunConfig
	}{
		{
			name: "export-bin-missing-parent",
			cfg: RunConfig{
				TargetConfig: TargetConfig{Target: TargetColab, Accelerator: AccelCPU, EffectiveEngine: EngineCPUFlint, NoFibCPU: true},
				N:            10,
				ExportBin:    filepath.Join(tmpDir, "missing-dir", "out.fibc"),
			},
		},
		{
			name: "export-dec-is-dir",
			cfg: RunConfig{
				TargetConfig: TargetConfig{Target: TargetColab, Accelerator: AccelCPU, EffectiveEngine: EngineCPUFlint, NoFibCPU: true},
				N:            10,
				ExportDec:    tmpDir,
			},
		},
	} {
		t.Run("colab_export_preflight_dest_"+tc.name, func(t *testing.T) {
			t.Parallel()
			var out, errBuf bytes.Buffer
			var runnerTouched atomic.Bool
			deps := runDeps{
				resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
				newColabClient: func(cfgPath string) *colab.Client {
					return colab.NewClient(&colabBenchTestRunner{
						runFn: func(context.Context, colab.CommandSpec) (colab.RunResult, error) {
							runnerTouched.Store(true)
							return colab.RunResult{}, nil
						},
					}, cfgPath)
				},
			}
			code := runWithDeps(t.Context(), tc.cfg, IO{Out: &out, Err: &errBuf}, deps)
			if code != ExitInfra || out.Len() != 0 {
				t.Fatalf("got code=%d out=%q err=%q", code, out.String(), errBuf.String())
			}
			if runnerTouched.Load() {
				t.Fatalf("Colab runner must not be called when export dest is invalid")
			}
		})
	}

	t.Run("colab_streamed_export_bin_zstd_and_keep_cleanup", func(t *testing.T) {
		t.Parallel()
		rawBytes := []byte{'F', 'I', 'B', 'C', 1, 0, 0, 0, 0x00, 0x0A, 0x0D, 0x1A, 0xFF, 0xFE}
		var mu sync.Mutex
		var workerArgs []string
		var catArgs []string
		var rmCmds []string

		runner := &colabBenchTestRunner{
			runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 1.07/hr\nActive assignments: 0\n"}, nil
				case "sessions":
					return colab.RunResult{Stdout: "[fibgpu-keep-j3] m-s-keepj3 | Hardware: T4 | Shape: Standard | Variant: GPU\n"}, nil
				case "ssh":
					if len(spec.Args) > 0 && strings.Contains(spec.Args[len(spec.Args)-1], "rm -f ") {
						if ctx.Err() != nil {
							t.Errorf("rm -f ctx was canceled: %v", ctx.Err())
						}
						mu.Lock()
						rmCmds = append(rmCmds, spec.Args[len(spec.Args)-1])
						mu.Unlock()
					}
					return colab.RunResult{}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				joined := strings.Join(spec.Args, " ")
				if strings.Contains(joined, " -- cat ") {
					mu.Lock()
					catArgs = slices.Clone(spec.Args)
					mu.Unlock()
					if !spec.NullStdin {
						t.Errorf("expected NullStdin=true on export cat stream")
					}
					return &colab.Stream{
						Stdout: io.NopCloser(bytes.NewReader(rawBytes)),
						Stderr: io.NopCloser(strings.NewReader("")),
						Wait:   func() (int, error) { return 0, nil },
					}, nil
				}
				mu.Lock()
				workerArgs = slices.Clone(spec.Args)
				mu.Unlock()
				p, err := startSimulatedNTTWorker(10)(ctx, "", nil)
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

		destDir := t.TempDir()
		dest := filepath.Join(destDir, "f10.fibc.zst")
		var out, errBuf bytes.Buffer
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCUDANTT,
				EffectiveEngine: EngineCUDANTT,
				Accelerator:     AccelT4,
				Session:         "fibgpu-keep-j3",
				Keep:            true,
				NoFibCPU:        true,
				JSON:            true,
			},
			N:         10,
			ExportBin: dest,
			Zstd:      true,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
			deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: false}, nil
			},
		})
		if code != ExitOK {
			t.Fatalf("colab export code=%d err=%q", code, errBuf.String())
		}
		joinedWorker := strings.Join(workerArgs, " ")
		if !strings.Contains(joinedWorker, "--export-bin /tmp/fibgpu/export-") || !strings.Contains(joinedWorker, ".fibc.zst --zstd") {
			t.Fatalf("unexpected remote worker export args: %v", workerArgs)
		}
		if len(catArgs) == 0 || !strings.Contains(strings.Join(catArgs, " "), " -- cat /tmp/fibgpu/export-") {
			t.Fatalf("expected non-PTY cat stream, got %v", catArgs)
		}
		got, err := os.ReadFile(dest)
		if err != nil || !bytes.Equal(got, rawBytes) {
			t.Fatalf("exported file mismatch: err=%v got=%x", err, got)
		}
		if len(rmCmds) != 1 || !strings.Contains(rmCmds[0], ".fibc.zst") {
			t.Fatalf("expected remote rm -f cleanup under --keep, got %v", rmCmds)
		}
	})

	t.Run("colab_export_proof_failure_skips_stream_and_cleans_remote_tmp", func(t *testing.T) {
		t.Parallel()
		var catCalled atomic.Bool
		var rmCount atomic.Int32
		var stopCount atomic.Int32

		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new":
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopCount.Add(1)
					return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
				case "ssh":
					if len(spec.Args) > 0 && strings.Contains(spec.Args[len(spec.Args)-1], "rm -f ") {
						rmCount.Add(1)
					}
					return colab.RunResult{}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				if strings.Contains(strings.Join(spec.Args, " "), " -- cat ") {
					catCalled.Store(true)
					return nil, errors.New("cat must not run on PROOF failure")
				}
				p, err := startSimulatedFlintWorker(10, true, false, false, false)(ctx, "", nil)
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

		dest := filepath.Join(t.TempDir(), "never.fibc")
		var out, errBuf bytes.Buffer
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCPUFlint,
				EffectiveEngine: EngineCPUFlint,
				Accelerator:     AccelCPU,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N:         10,
			ExportBin: dest,
			ExportDec: filepath.Join(t.TempDir(), "never.dec"),
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
			deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
			},
		})
		if code != ExitVerifyFailed {
			t.Fatalf("PROOF failure got code=%d, want 3 (err=%q)", code, errBuf.String())
		}
		if catCalled.Load() {
			t.Fatal("export cat stream must NOT run when PROOF fails")
		}
		if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("local export file must not exist after PROOF failure (stat=%v)", err)
		}
		if rmCount.Load() != 2 || stopCount.Load() != 1 {
			t.Fatalf("expected rmCount=2 stopCount=1, got rm=%d stop=%d", rmCount.Load(), stopCount.Load())
		}
	})

	t.Run("colab_export_midstream_ssh_error_leaves_no_local_file_and_cleans_remote", func(t *testing.T) {
		t.Parallel()
		var rmCount atomic.Int32
		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new":
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					return colab.RunResult{}, nil
				case "ssh":
					if len(spec.Args) > 0 && strings.Contains(spec.Args[len(spec.Args)-1], "rm -f ") {
						rmCount.Add(1)
					}
					return colab.RunResult{}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				if strings.Contains(strings.Join(spec.Args, " "), " -- cat ") {
					return &colab.Stream{
						Stdout: io.NopCloser(bytes.NewReader([]byte("partial"))),
						Stderr: io.NopCloser(strings.NewReader("Connection closed by remote host")),
						Wait:   func() (int, error) { return 255, errors.New("exit 255") },
					}, nil
				}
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

		destDir := t.TempDir()
		dest := filepath.Join(destDir, "aborted.dec")
		var out, errBuf bytes.Buffer
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCPUFlint,
				EffectiveEngine: EngineCPUFlint,
				Accelerator:     AccelCPU,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N:         10,
			ExportDec: dest,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
			deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
			},
		})
		if code != ExitInfra || out.Len() != 0 {
			t.Fatalf("midstream ssh error got code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
		if entries, err := os.ReadDir(destDir); err != nil || len(entries) != 0 {
			t.Fatalf("expected clean empty destDir after SSH failure, got %+v (err=%v)", entries, err)
		}
		if rmCount.Load() != 1 {
			t.Fatalf("expected rmCount=1 on SSH error, got %d", rmCount.Load())
		}
	})

	t.Run("happy_path_single_session_and_local_fibcpu", func(t *testing.T) {
		t.Parallel()
		var mu sync.Mutex
		var usageCalls, newCalls, stopCalls int
		var streamArgs []string
		var fibCPUChecked bool

		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				mu.Lock()
				defer mu.Unlock()
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					usageCalls++
					if usageCalls == 1 {
						return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
					}
					return colab.RunResult{Stdout: "Current balance: 99.97 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new":
					newCalls++
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopCalls++
					return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				mu.Lock()
				streamArgs = append([]string(nil), spec.Args...)
				mu.Unlock()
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

		deps := runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
			deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
			},
			crossCheckFn: func(_ context.Context, n uint64) (string, error) {
				fibCPUChecked = true
				return oracle.FormatMod10e18(n), nil
			},
		}

		var out, errBuf bytes.Buffer
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCPUFlint,
				EffectiveEngine: EngineCPUFlint,
				Accelerator:     AccelCPU,
				HighMem:         true,
				Threads:         4,
				ColabConfig:     "/tmp/run-cfg.json",
				Timeout:         5 * time.Second,
				JSON:            true,
				Quiet:           false,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, deps)
		if code != ExitOK {
			t.Fatalf("colab run code=%d err=%q", code, errBuf.String())
		}
		if newCalls != 1 || stopCalls != 1 || !fibCPUChecked {
			t.Fatalf("expected new=1 stop=1 fibCPU=true, got new=%d stop=%d fibCPU=%v", newCalls, stopCalls, fibCPUChecked)
		}
		if len(streamArgs) < 9 || streamArgs[0] != "--auth=adc" || streamArgs[1] != "--config" || streamArgs[2] != "/tmp/run-cfg.json" || streamArgs[3] != "ssh" {
			t.Fatalf("unexpected SSHStream args: %v", streamArgs)
		}
		if !strings.Contains(strings.Join(streamArgs, " "), "/tmp/fibgpu/fib_flint --n 10 --threads 4") {
			t.Fatalf("expected remote fib_flint command with --n 10 --threads 4, got %v", streamArgs)
		}

		var decoded RunResult
		if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid colab run JSON %q: %v", out.String(), err)
		}
		if !decoded.Verified || decoded.Target != TargetColab || decoded.Accelerator != AccelCPU ||
			decoded.FibCPUCrossCheck == nil || !*decoded.FibCPUCrossCheck || decoded.CUDelta <= 0 {
			t.Fatalf("unexpected colab RunResult: %+v", decoded)
		}
	})

	t.Run("guard_closes_on_verify_failure_and_preflight_blocks_new", func(t *testing.T) {
		t.Parallel()
		var stopCalls, newCalls atomic.Int32
		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.14/hr\nActive assignments: 0\n"}, nil
				case "new":
					newCalls.Add(1)
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopCalls.Add(1)
					return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(ctx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
				p, err := startSimulatedFlintWorker(10, true, false, false, false)(ctx, "", nil)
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
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCPUFlint,
				EffectiveEngine: EngineCPUFlint,
				Accelerator:     AccelCPU,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
			deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
			},
		})
		if code != ExitVerifyFailed || out.Len() != 0 || stopCalls.Load() != 1 {
			t.Fatalf("verify fail got code=%d out=%q stop=%d", code, out.String(), stopCalls.Load())
		}

		// Preflight failure must block colab new (0 CU).
		newCalls.Store(0)
		errBuf.Reset()
		code = runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCPUFlint,
				EffectiveEngine: EngineCPUFlint,
				Accelerator:     AccelCPU,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return colab.ErrAuth },
		})
		if code != ExitInfra || newCalls.Load() != 0 {
			t.Fatalf("preflight fail got code=%d newCalls=%d", code, newCalls.Load())
		}

		// Real defaultColabRunPreflight failing on colab version error -> ExitInfra, 0 new calls.
		errBuf.Reset()
		code = runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCPUFlint,
				EffectiveEngine: EngineCPUFlint,
				Accelerator:     AccelCPU,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient: func(cfgPath string) *colab.Client {
				return colab.NewClient(&colabBenchTestRunner{
					runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
						if len(spec.Args) > 0 && spec.Args[0] == "version" {
							return colab.RunResult{ExitCode: 127, Stderr: "colab missing"}, errors.New("exit 127")
						}
						return colab.RunResult{}, nil
					},
				}, cfgPath)
			},
		})
		if code != ExitInfra || !strings.Contains(errBuf.String(), "colab doctor preflight failed") {
			t.Fatalf("defaultColabRunPreflight fail got code=%d err=%q", code, errBuf.String())
		}

		// Deploy failure closes SessionGuard and returns ExitInfra.
		stopCalls.Store(0)
		errBuf.Reset()
		code = runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCPUFlint,
				EffectiveEngine: EngineCPUFlint,
				Accelerator:     AccelCPU,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return binPath, nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
			deployBinary: func(context.Context, *colab.Client, colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{}, colab.ErrSSH
			},
		})
		if code != ExitInfra || stopCalls.Load() != 1 {
			t.Fatalf("deploy fail got code=%d stopCalls=%d", code, stopCalls.Load())
		}
	})
}

func TestOSWorkerHelperProcess(_ *testing.T) {
	idx := slices.Index(os.Args, "--")
	if idx < 0 || idx+2 >= len(os.Args) || os.Args[idx+1] != "fibgpu-osworker-helper" {
		return
	}
	switch os.Args[idx+2] {
	case "exit4-stderr":
		_, _ = fmt.Fprintln(os.Stderr, "errline")
		os.Exit(4)
	case "exit0":
		os.Exit(0)
	}
}

func testOSWorkerHelperCmd(t *testing.T, mode string) (bin string, args []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe, []string{"-test.run=^TestOSWorkerHelperProcess$", "--", "fibgpu-osworker-helper", mode}
}

func TestRunHelpersAndOSWorkerProcess(t *testing.T) {
	t.Parallel()

	if _, err := resolveLocalWorkerBin(TargetLocal, "bogus"); err == nil {
		t.Error("expected unsupported engine error from resolveLocalWorkerBin")
	}

	if err := finalizeExportRenames(filepath.Join(t.TempDir(), "missing.tmp"), filepath.Join(t.TempDir(), "dst.fibc"), "", ""); err == nil {
		t.Error("expected error renaming missing tmpBin")
	}
	if err := finalizeExportRenames("", "", filepath.Join(t.TempDir(), "missing.tmp"), filepath.Join(t.TempDir(), "dst.dec")); err == nil {
		t.Error("expected error renaming missing tmpDec")
	}

	if got := formatWorkerFailure(protocol.ErrVerifyMismatch, nil, "detail line\nsecond"); !strings.Contains(got.Error(), "detail line") {
		t.Errorf("unexpected formatWorkerFailure: %v", got)
	}
	if got := formatWorkerFailure(nil, nil, "  \nworker stderr\n"); got.Error() != "worker stderr" {
		t.Errorf("unexpected formatWorkerFailure stderr-only: %v", got)
	}
	if got := formatWorkerFailure(nil, errors.New("exit 1"), ""); got.Error() != "exit 1" {
		t.Errorf("unexpected formatWorkerFailure waitErr: %v", got)
	}
	if got := formatWorkerFailure(nil, nil, ""); got == nil {
		t.Error("expected fallback error from formatWorkerFailure")
	}

	// Exercise startOSWorker and osWorkerProcess on a nonexistent binary and a real child process.
	if _, err := startOSWorker(t.Context(), filepath.Join(t.TempDir(), "nonexistent"), nil); err == nil {
		t.Error("expected startOSWorker failure for nonexistent binary")
	}
	helperBin, helperArgs := testOSWorkerHelperCmd(t, "exit4-stderr")
	proc, err := startOSWorker(t.Context(), helperBin, helperArgs)
	if err != nil {
		t.Fatalf("startOSWorker helper failed: %v", err)
	}
	_, _ = io.ReadAll(proc.Stdout())
	_ = proc.Stdin().Close()
	exitCode, waitErr := proc.Wait()
	if exitCode != 4 || waitErr == nil || !strings.Contains(proc.StderrText(), "errline") {
		t.Errorf("osWorkerProcess got code=%d err=%v stderr=%q", exitCode, waitErr, proc.StderrText())
	}
	_ = proc.Kill()
}

func startSimulatedCuFFTWorker(n uint64, maxROE float64) func(ctx context.Context, bin string, args []string) (workerProcess, error) {
	return func(ctx context.Context, _ string, args []string) (workerProcess, error) {
		val := fibBigForVerifyTest(int(n))
		sha, bitlen, numLimbs, err := fibc.SHA256FromBigInt(n, val)
		if err != nil {
			return nil, err
		}
		top18, err := oracle.Top18Digits(n)
		if err != nil {
			return nil, err
		}
		mod18 := oracle.FormatMod10e18(n)

		var exportBin string
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--export-bin" {
				exportBin = args[i+1]
			}
		}

		outR, outW := io.Pipe()
		inR, inW := io.Pipe()
		fw := &fakeWorker{
			stdoutReader: outR,
			stdinWriter:  inW,
			waitDone:     make(chan struct{}),
		}

		go func() {
			defer close(fw.waitDone)
			defer func() { _ = outW.Close() }()

			commit := fmt.Sprintf(
				`{"type":"COMMIT","protocol_version":1,"engine":"cuda-cufft","n":%d,"bitlen":%d,"num_limbs":%d,"sha256":%q,"top18_digits":%q,"mod10e18":%q,"compute_ms":0.42,"max_roe":%.6f}`+"\n",
				n, bitlen, numLimbs, sha, top18, mod18, maxROE,
			)
			if _, wErr := io.WriteString(outW, commit); wErr != nil {
				return
			}

			rawChal, rErr := io.ReadAll(inR)
			if rErr != nil {
				return
			}
			var chal struct {
				Primes []string `json:"primes"`
			}
			if jErr := json.Unmarshal(rawChal, &chal); jErr != nil || len(chal.Primes) != 8 {
				fw.exitCode = 2
				return
			}

			fnMods := make([]string, 8)
			fnm1Mods := make([]string, 8)
			for i, ps := range chal.Primes {
				var p uint64
				_, _ = fmt.Sscanf(ps, "%d", &p)
				rFn, rFnm1 := oracle.FastDoublingModPairUint64(n, p)
				fnMods[i] = fmt.Sprintf("%d", rFn)
				fnm1Mods[i] = fmt.Sprintf("%d", rFnm1)
			}

			proofPayload := map[string]any{
				"type":             "PROOF",
				"protocol_version": 1,
				"fn_mod_p":         fnMods,
				"fnm1_mod_p":       fnm1Mods,
				"cassini_ok":       true,
				"doubling_ok":      true,
				"verify_ms":        0.12,
			}
			proofBytes, _ := json.Marshal(proofPayload)
			proofBytes = append(proofBytes, '\n')
			if _, wErr := outW.Write(proofBytes); wErr != nil {
				return
			}

			if exportBin != "" && !fw.wasKilled() && ctx.Err() == nil {
				var buf bytes.Buffer
				if eErr := fibc.WriteBigInt(&buf, n, val); eErr == nil {
					_ = os.WriteFile(exportBin, buf.Bytes(), 0o600)
				}
			}
		}()

		return fw, nil
	}
}

func TestRunCUDACuFFTLocalAndColab(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	cudaBin := filepath.Join(tmpDir, "fib_cuda")
	if err := os.WriteFile(cudaBin, []byte("elf-cuda"), 0o755); err != nil {
		t.Fatalf("write fake cuda binary: %v", err)
	}
	outBin := filepath.Join(tmpDir, "cufft10.fibc")

	var localArgs []string
	depsLocal := runDeps{
		resolveWorkerBin: func(target, engine string) (string, error) {
			if target != TargetLocal || engine != EngineCUDACuFFT {
				return "", fmt.Errorf("unexpected target=%q engine=%q", target, engine)
			}
			return cudaBin, nil
		},
		resolveFibCPU: func(string) (string, error) { return "/mock/fibcalc", nil },
		crossCheckFn:  func(context.Context, uint64) (string, error) { return "000000000000000055", nil },
		startWorker: func(ctx context.Context, bin string, args []string) (workerProcess, error) {
			localArgs = append([]string(nil), args...)
			return startSimulatedCuFFTWorker(10, 0.125)(ctx, bin, args)
		},
	}

	var out, errBuf bytes.Buffer
	code := runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCUDACuFFT,
			EffectiveEngine: EngineCUDACuFFT,
			AllowSlowFP64:   true,
			JSON:            true,
			Quiet:           true,
		},
		N:         10,
		ExportBin: outBin,
		Zstd:      true,
	}, IO{Out: &out, Err: &errBuf}, depsLocal)
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("local cuda-cufft code=%d err=%q", code, errBuf.String())
	}
	joinedLocal := strings.Join(localArgs, " ")
	if !strings.Contains(joinedLocal, "--mode cufft --n 10 --allow-slow-fp64") || !strings.Contains(joinedLocal, "--zstd") {
		t.Fatalf("unexpected local fib_cuda args: %v", localArgs)
	}

	var decoded RunResult
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid cuda-cufft JSON: %v", err)
	}
	if decoded.Engine != EngineCUDACuFFT || decoded.MaxROE == nil || *decoded.MaxROE != 0.125 || !decoded.Verified {
		t.Fatalf("unexpected cuda-cufft RunResult: %+v", decoded)
	}

	// Reject max_roe >= 0.40 in ExitVerifyFailed (3).
	out.Reset()
	errBuf.Reset()
	badROE := depsLocal
	badROE.startWorker = startSimulatedCuFFTWorker(10, 0.40)
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCUDACuFFT,
			EffectiveEngine: EngineCUDACuFFT,
			NoFibCPU:        true,
			Quiet:           true,
		},
		N: 10,
	}, IO{Out: &out, Err: &errBuf}, badROE)
	if code != ExitVerifyFailed || out.Len() != 0 {
		t.Fatalf("max_roe=0.40 got code=%d out=%q, want code=3 empty stdout", code, out.String())
	}

	// Colab cuda-cufft deploys fib_cuda to /tmp/fibgpu/fib_cuda and invokes --mode cufft --n 10.
	var deployedLocal, deployedRemote string
	var streamArgs []string
	runner := &colabBenchTestRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch colabTestSubcmd(spec.Args) {
			case "usage":
				return colab.RunResult{Stdout: "Current balance: 50.00 compute units\nUsage rate: 7.52/hr\nActive assignments: 0\n"}, nil
			case "new":
				return colab.RunResult{Stdout: "[colab] READY\n"}, nil
			case "stop":
				return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			streamArgs = append([]string(nil), spec.Args...)
			p, err := startSimulatedCuFFTWorker(10, 0.08)(ctx, "", nil)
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

	out.Reset()
	errBuf.Reset()
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetColab,
			Engine:          EngineAuto,
			EffectiveEngine: EngineCUDACuFFT,
			Accelerator:     AccelA100,
			HighMem:         true,
			NoFibCPU:        true,
			JSON:            true,
			Quiet:           true,
		},
		N: 10,
	}, IO{Out: &out, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return cudaBin, nil },
		newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
		colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
		deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
			deployedLocal = opts.LocalPath
			deployedRemote = opts.RemotePath
			return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
		},
	})
	if code != ExitOK || deployedLocal != cudaBin || deployedRemote != "/tmp/fibgpu/fib_cuda" {
		t.Fatalf("colab cuda-cufft code=%d deployedLocal=%q deployedRemote=%q err=%q",
			code, deployedLocal, deployedRemote, errBuf.String())
	}
	if !strings.Contains(strings.Join(streamArgs, " "), "/tmp/fibgpu/fib_cuda --mode cufft --n 10") {
		t.Fatalf("unexpected colab cuda-cufft stream command: %v", streamArgs)
	}
}

func TestRunColabRemoteBuildAndPreflightGuards(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	cudaSrcDir := filepath.Join(tmpDir, "engines", "cuda")
	for _, sub := range []string{"include", "src"} {
		if err := os.MkdirAll(filepath.Join(cudaSrcDir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	if err := os.WriteFile(filepath.Join(cudaSrcDir, "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatalf("write Makefile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cudaSrcDir, "src", "main.cu"), []byte("int main(){return 0;}\n"), 0o644); err != nil {
		t.Fatalf("write main.cu: %v", err)
	}

	t.Run("remote_build_happy_path_without_local_binary", func(t *testing.T) {
		t.Parallel()

		var mu sync.Mutex
		var usageCalls, newCalls, stopCalls int
		var tarStream bytes.Buffer
		var buildCmd string
		var runArgs []string

		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				mu.Lock()
				defer mu.Unlock()
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					usageCalls++
					if usageCalls == 1 {
						return colab.RunResult{Stdout: "Current balance: 80.00 compute units\nUsage rate: 7.52/hr\nActive assignments: 0\n"}, nil
					}
					return colab.RunResult{Stdout: "Current balance: 79.92 compute units\nUsage rate: 7.52/hr\nActive assignments: 0\n"}, nil
				case "new":
					newCalls++
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopCalls++
					return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				if len(spec.Args) < 4 || spec.Args[0] != "--auth=adc" {
					t.Errorf("expected --auth=adc first, got %v", spec.Args)
				}
				remoteCmd := spec.Args[len(spec.Args)-1]
				if strings.Contains(remoteCmd, "make -C /tmp/fibgpu/src/engines/cuda remote-build") {
					mu.Lock()
					buildCmd = remoteCmd
					mu.Unlock()
					inR, inW := io.Pipe()
					outR, outW := io.Pipe()
					errR, errW := io.Pipe()
					var wg sync.WaitGroup
					wg.Add(1)
					go func() {
						defer wg.Done()
						_, _ = io.Copy(&tarStream, inR)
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
				runArgs = slices.Clone(spec.Args)
				mu.Unlock()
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
		}

		var out, errBuf bytes.Buffer
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineAuto,
				EffectiveEngine: EngineCUDACuFFT,
				Accelerator:     AccelA100,
				HighMem:         true,
				RemoteBuild:     true,
				ColabConfig:     "/tmp/rb.json",
				NoFibCPU:        true,
				JSON:            true,
				Quiet:           false,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveWorkerBin: func(string, string) (string, error) {
				return "", errors.New("must not require prebuilt local fib_cuda during --remote-build")
			},
			resolveCUDASourceDir: func() (string, error) { return cudaSrcDir, nil },
			newColabClient:       func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:       func(context.Context, *colab.Client, string) error { return nil },
		})
		if code != ExitOK {
			t.Fatalf("remote-build happy path code=%d err=%q", code, errBuf.String())
		}
		if newCalls != 1 || stopCalls != 1 {
			t.Fatalf("expected new=1 stop=1, got new=%d stop=%d", newCalls, stopCalls)
		}
		if !strings.Contains(buildCmd, "tar -xf - -C /tmp/fibgpu/src") {
			t.Fatalf("unexpected remote build cmd: %q", buildCmd)
		}
		if !strings.Contains(strings.Join(runArgs, " "), "/tmp/fibgpu/fib_cuda --mode cufft --n 10") {
			t.Fatalf("unexpected remote worker run args: %v", runArgs)
		}

		tr := tar.NewReader(bytes.NewReader(tarStream.Bytes()))
		var foundMakefile bool
		for {
			hdr, tErr := tr.Next()
			if errors.Is(tErr, io.EOF) {
				break
			}
			if tErr != nil {
				t.Fatalf("parse streamed tar: %v", tErr)
			}
			if hdr.Name == "engines/cuda/Makefile" {
				foundMakefile = true
			}
		}
		if !foundMakefile {
			t.Fatalf("streamed tar archive did not contain engines/cuda/Makefile")
		}

		var decoded RunResult
		if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid remote-build JSON %q: %v", out.String(), err)
		}
		if !decoded.Verified || decoded.Engine != EngineCUDACuFFT || decoded.CUDelta <= 0 {
			t.Fatalf("unexpected remote-build RunResult: %+v", decoded)
		}
	})

	t.Run("nvcc_failure_closes_guard_and_exits_4", func(t *testing.T) {
		t.Parallel()

		var stopCalls atomic.Int32
		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 80.00 compute units\nUsage rate: 7.52/hr\nActive assignments: 0\n"}, nil
				case "new":
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					stopCalls.Add(1)
					return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
				inR, inW := io.Pipe()
				outR, outW := io.Pipe()
				errR, errW := io.Pipe()
				var wg sync.WaitGroup
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, _ = io.Copy(io.Discard, inR)
					_, _ = io.WriteString(errW, "nvcc fatal : unsupported architecture\n")
					_ = outW.Close()
					_ = errW.Close()
				}()
				return &colab.Stream{
					Stdin:  inW,
					Stdout: outR,
					Stderr: errR,
					Wait: func() (int, error) {
						wg.Wait()
						return 2, errors.New("exit status 2")
					},
				}, nil
			},
		}

		var out, errBuf bytes.Buffer
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCUDACuFFT,
				EffectiveEngine: EngineCUDACuFFT,
				Accelerator:     AccelA100,
				RemoteBuild:     true,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveCUDASourceDir: func() (string, error) { return cudaSrcDir, nil },
			newColabClient:       func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:       func(context.Context, *colab.Client, string) error { return nil },
		})
		if code != ExitInfra || out.Len() != 0 || stopCalls.Load() != 1 || !strings.Contains(errBuf.String(), "nvcc fatal") {
			t.Fatalf("nvcc fail got code=%d out=%q stop=%d err=%q", code, out.String(), stopCalls.Load(), errBuf.String())
		}
	})

	t.Run("missing_cuda_source_dir_blocks_new", func(t *testing.T) {
		t.Parallel()
		var newCalls atomic.Int32
		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if colabTestSubcmd(spec.Args) == "new" {
					newCalls.Add(1)
				}
				return colab.RunResult{}, nil
			},
		}
		var out, errBuf bytes.Buffer
		code := runWithDeps(t.Context(), RunConfig{
			TargetConfig: TargetConfig{
				Target:          TargetColab,
				Engine:          EngineCUDACuFFT,
				EffectiveEngine: EngineCUDACuFFT,
				Accelerator:     AccelA100,
				RemoteBuild:     true,
				NoFibCPU:        true,
				Quiet:           true,
			},
			N: 10,
		}, IO{Out: &out, Err: &errBuf}, runDeps{
			resolveCUDASourceDir: func() (string, error) { return "", errors.New("engines/cuda missing") },
			newColabClient:       func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
		})
		if code != ExitInfra || out.Len() != 0 || newCalls.Load() != 0 {
			t.Fatalf("missing source dir got code=%d out=%q new=%d", code, out.String(), newCalls.Load())
		}
	})

	t.Run("slow_fp64_preflight_non_regression_zero_colab_new", func(t *testing.T) {
		t.Parallel()

		for _, acc := range []string{AccelT4, AccelL4, AccelG4} {
			for _, rb := range []bool{false, true} {
				// Explicit --engine cuda-cufft on T4|L4|G4 without --allow-slow-fp64 must reject at exit 2 (0 CU).
				args := []string{"run", "--target", "colab", "--accelerator", acc, "--engine", EngineCUDACuFFT}
				if rb {
					args = append(args, "--remote-build")
				}
				args = append(args, "10")

				var out, errBuf bytes.Buffer
				cliCode := Run(t.Context(), args, IO{Out: &out, Err: &errBuf})
				if cliCode != ExitUsage || out.Len() != 0 || !strings.HasPrefix(errBuf.String(), "fibgpu: ") {
					t.Errorf("Run(%v) got code=%d out=%q err=%q, want code=2 empty stdout", args, cliCode, out.String(), errBuf.String())
				}

				// Defense-in-depth inside runWithDeps: EffectiveEngine == EngineCUDACuFFT on slow-FP64 GPU -> 0 preflight / 0 new calls.
				for _, eng := range []string{EngineAuto, EngineCUDACuFFT} {
					var newCalls, preflightCalls atomic.Int32
					runner := &colabBenchTestRunner{
						runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
							if colabTestSubcmd(spec.Args) == "new" {
								newCalls.Add(1)
							}
							return colab.RunResult{}, nil
						},
					}
					out.Reset()
					errBuf.Reset()
					directCode := runWithDeps(t.Context(), RunConfig{
						TargetConfig: TargetConfig{
							Target:          TargetColab,
							Engine:          eng,
							EffectiveEngine: EngineCUDACuFFT,
							Accelerator:     acc,
							RemoteBuild:     rb,
							NoFibCPU:        true,
							Quiet:           true,
						},
						N: 10,
					}, IO{Out: &out, Err: &errBuf}, runDeps{
						resolveWorkerBin:     func(string, string) (string, error) { return "/mock/fib_cuda", nil },
						resolveCUDASourceDir: func() (string, error) { return cudaSrcDir, nil },
						newColabClient:       func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
						colabPreflight: func(context.Context, *colab.Client, string) error {
							preflightCalls.Add(1)
							return nil
						},
					})
					if directCode != ExitUsage || out.Len() != 0 || newCalls.Load() != 0 || preflightCalls.Load() != 0 {
						t.Errorf("direct slow-FP64 (%s,%s,rb=%t) got code=%d new=%d preflight=%d",
							acc, eng, rb, directCode, newCalls.Load(), preflightCalls.Load())
					}
				}
			}
		}

		// Defense-in-depth: --remote-build on local or cpu-flint in runWithDeps -> ExitUsage (2).
		for _, tc := range []RunConfig{
			{TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCUDACuFFT, RemoteBuild: true}},
			{TargetConfig: TargetConfig{Target: TargetColab, Accelerator: AccelA100, EffectiveEngine: EngineCPUFlint, RemoteBuild: true}},
		} {
			var out, errBuf bytes.Buffer
			if c := runWithDeps(t.Context(), tc, IO{Out: &out, Err: &errBuf}, defaultRunDeps()); c != ExitUsage || out.Len() != 0 {
				t.Errorf("invalid remote-build %+v got code=%d out=%q, want 2 empty stdout", tc, c, out.String())
			}
		}
	})

	nttArgs := buildRemoteWorkerArgs(RunConfig{
		TargetConfig: TargetConfig{EffectiveEngine: EngineCUDANTT},
		N:            42,
	}, "", "")
	if !slices.Equal(nttArgs, []string{"--mode", "ntt", "--n", "42"}) {
		t.Errorf("buildRemoteWorkerArgs(cuda-ntt) = %v", nttArgs)
	}
	cufftExp := buildRemoteWorkerArgs(RunConfig{
		TargetConfig: TargetConfig{EffectiveEngine: EngineCUDACuFFT, AllowSlowFP64: true},
		N:            42,
		Zstd:         true,
	}, "/tmp/fibgpu/a.fibc.zst", "")
	if !slices.Equal(cufftExp, []string{"--mode", "cufft", "--n", "42", "--allow-slow-fp64", "--export-bin", "/tmp/fibgpu/a.fibc.zst", "--zstd"}) {
		t.Errorf("buildRemoteWorkerArgs(cuda-cufft export) = %v", cufftExp)
	}
	flintExp := buildRemoteWorkerArgs(RunConfig{
		TargetConfig: TargetConfig{EffectiveEngine: EngineCPUFlint, Threads: 4},
		N:            42,
		Zstd:         true,
	}, "/tmp/fibgpu/b.fibc.zst", "/tmp/fibgpu/b.dec")
	if !slices.Equal(flintExp, []string{"--n", "42", "--threads", "4", "--export-bin", "/tmp/fibgpu/b.fibc.zst", "--zstd", "--export-dec", "/tmp/fibgpu/b.dec"}) {
		t.Errorf("buildRemoteWorkerArgs(cpu-flint export) = %v", flintExp)
	}
}

func startSimulatedNTTWorker(n uint64) func(ctx context.Context, bin string, args []string) (workerProcess, error) {
	return func(ctx context.Context, _ string, args []string) (workerProcess, error) {
		val := fibBigForVerifyTest(int(n))
		sha, bitlen, numLimbs, err := fibc.SHA256FromBigInt(n, val)
		if err != nil {
			return nil, err
		}
		top18, err := oracle.Top18Digits(n)
		if err != nil {
			return nil, err
		}
		mod18 := oracle.FormatMod10e18(n)

		var exportBin string
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--export-bin" {
				exportBin = args[i+1]
			}
		}

		outR, outW := io.Pipe()
		inR, inW := io.Pipe()
		fw := &fakeWorker{
			stdoutReader: outR,
			stdinWriter:  inW,
			waitDone:     make(chan struct{}),
		}

		go func() {
			defer close(fw.waitDone)
			defer func() { _ = outW.Close() }()

			commit := fmt.Sprintf(
				`{"type":"COMMIT","protocol_version":1,"engine":"cuda-ntt","n":%d,"bitlen":%d,"num_limbs":%d,"sha256":%q,"top18_digits":%q,"mod10e18":%q,"compute_ms":0.25,"max_roe":null}`+"\n",
				n, bitlen, numLimbs, sha, top18, mod18,
			)
			if _, wErr := io.WriteString(outW, commit); wErr != nil {
				return
			}

			rawChal, rErr := io.ReadAll(inR)
			if rErr != nil {
				return
			}
			var chal struct {
				Primes []string `json:"primes"`
			}
			if jErr := json.Unmarshal(rawChal, &chal); jErr != nil || len(chal.Primes) != 8 {
				fw.exitCode = 2
				return
			}

			fnMods := make([]string, 8)
			fnm1Mods := make([]string, 8)
			for i, ps := range chal.Primes {
				var p uint64
				_, _ = fmt.Sscanf(ps, "%d", &p)
				rFn, rFnm1 := oracle.FastDoublingModPairUint64(n, p)
				fnMods[i] = fmt.Sprintf("%d", rFn)
				fnm1Mods[i] = fmt.Sprintf("%d", rFnm1)
			}

			proofPayload := map[string]any{
				"type":             "PROOF",
				"protocol_version": 1,
				"fn_mod_p":         fnMods,
				"fnm1_mod_p":       fnm1Mods,
				"cassini_ok":       true,
				"doubling_ok":      true,
				"verify_ms":        0.08,
			}
			proofBytes, _ := json.Marshal(proofPayload)
			proofBytes = append(proofBytes, '\n')
			if _, wErr := outW.Write(proofBytes); wErr != nil {
				return
			}

			if exportBin != "" && !fw.wasKilled() && ctx.Err() == nil {
				var buf bytes.Buffer
				if eErr := fibc.WriteBigInt(&buf, n, val); eErr == nil {
					_ = os.WriteFile(exportBin, buf.Bytes(), 0o600)
				}
			}
		}()

		return fw, nil
	}
}

func TestRunCUDANTTLocalAndColab(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	cudaBin := filepath.Join(tmpDir, "fib_cuda")
	if err := os.WriteFile(cudaBin, []byte("elf-cuda"), 0o755); err != nil {
		t.Fatalf("write fake cuda binary: %v", err)
	}
	outBin := filepath.Join(tmpDir, "ntt10.fibc")

	var capturedArgs []string
	var out, errBuf bytes.Buffer
	code := runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCUDANTT,
			EffectiveEngine: EngineCUDANTT,
			NoFibCPU:        true,
			JSON:            true,
			Quiet:           true,
		},
		N:         10,
		ExportBin: outBin,
		Zstd:      true,
	}, IO{Out: &out, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(target, engine string) (string, error) {
			if target != TargetLocal || engine != EngineCUDANTT {
				return "", fmt.Errorf("unexpected target=%q engine=%q", target, engine)
			}
			return cudaBin, nil
		},
		startWorker: func(ctx context.Context, bin string, args []string) (workerProcess, error) {
			capturedArgs = append([]string(nil), args...)
			return startSimulatedNTTWorker(10)(ctx, bin, args)
		},
	})
	if code != ExitOK {
		t.Fatalf("local cuda-ntt code=%d err=%q", code, errBuf.String())
	}
	joined := strings.Join(capturedArgs, " ")
	if !strings.Contains(joined, "--mode ntt --n 10 --export-bin ") || !strings.Contains(joined, " --zstd") {
		t.Fatalf("unexpected local cuda-ntt args: %v", capturedArgs)
	}
	var res RunResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("invalid local cuda-ntt JSON %q: %v", out.String(), err)
	}
	if !res.Verified || res.Engine != EngineCUDANTT || res.MaxROE != nil {
		t.Fatalf("unexpected local cuda-ntt result: %+v", res)
	}
	if _, err := os.Stat(outBin); err != nil {
		t.Fatalf("expected exported fibc at %q: %v", outBin, err)
	}

	// Colab T4 auto -> cuda-ntt (succeeds without --allow-slow-fp64, runs --mode ntt --n 10).
	var streamArgs []string
	runner := &colabBenchTestRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch colabTestSubcmd(spec.Args) {
			case "usage":
				return colab.RunResult{Stdout: "Current balance: 50.00 compute units\nUsage rate: 1.50/hr\nActive assignments: 0\n"}, nil
			case "new":
				return colab.RunResult{Stdout: "[colab] READY\n"}, nil
			case "stop":
				return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			streamArgs = slices.Clone(spec.Args)
			p, err := startSimulatedNTTWorker(10)(ctx, "", nil)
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

	out.Reset()
	errBuf.Reset()
	code = runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetColab,
			Engine:          EngineAuto,
			EffectiveEngine: EngineCUDANTT,
			Accelerator:     AccelT4,
			NoFibCPU:        true,
			JSON:            true,
			Quiet:           true,
		},
		N: 10,
	}, IO{Out: &out, Err: &errBuf}, runDeps{
		resolveWorkerBin: func(string, string) (string, error) { return cudaBin, nil },
		newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
		colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
		deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
			return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
		},
	})
	if code != ExitOK || !strings.Contains(strings.Join(streamArgs, " "), "/tmp/fibgpu/fib_cuda --mode ntt --n 10") {
		t.Fatalf("colab T4 cuda-ntt code=%d streamArgs=%v err=%q", code, streamArgs, errBuf.String())
	}
}

func TestResolveLocalCUDASourceDir(t *testing.T) {
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)
	if _, err := resolveLocalCUDASourceDir(); err == nil {
		t.Fatal("expected error when engines/cuda is absent")
	}

	cudaDir := filepath.Join(tmpDir, "engines", "cuda")
	if err := os.MkdirAll(cudaDir, 0o755); err != nil {
		t.Fatalf("mkdir cudaDir: %v", err)
	}
	if _, err := resolveLocalCUDASourceDir(); err == nil {
		t.Fatal("expected error when engines/cuda/Makefile is absent")
	}
	if err := os.WriteFile(filepath.Join(cudaDir, "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatalf("write Makefile: %v", err)
	}
	got, err := resolveLocalCUDASourceDir()
	if err != nil {
		t.Fatalf("resolveLocalCUDASourceDir failed: %v", err)
	}
	if got != filepath.Join("engines", "cuda") {
		t.Fatalf("resolveLocalCUDASourceDir = %q, want engines/cuda", got)
	}
}

func TestResolveLocalWorkerBinCUDANTT(t *testing.T) {
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	if _, err := resolveLocalWorkerBin(TargetLocal, EngineCUDANTT); err == nil {
		t.Fatal("expected error when build/fib_cuda is absent")
	}
	buildDir := filepath.Join(tmpDir, "build")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	for _, name := range []string{"fib_cuda", "fib_cuda.exe", "fib_flint", "fib_flint.exe"} {
		if err := os.WriteFile(filepath.Join(buildDir, name), []byte("stub"), 0o755); err != nil {
			t.Fatalf("write stub %s: %v", name, err)
		}
	}

	localCudaName := "fib_cuda"
	localFlintName := "fib_flint"
	if runtime.GOOS == "windows" {
		localCudaName += ".exe"
		localFlintName += ".exe"
	}
	for _, eng := range []string{EngineCUDANTT, EngineCUDACuFFT} {
		got, err := resolveLocalWorkerBin(TargetLocal, eng)
		if err != nil {
			t.Fatalf("resolveLocalWorkerBin(local, %q) failed: %v", eng, err)
		}
		if got != filepath.Join("build", localCudaName) {
			t.Fatalf("resolveLocalWorkerBin(local, %q) = %q, want %q", eng, got, filepath.Join("build", localCudaName))
		}
	}
	if got, err := resolveLocalWorkerBin(TargetLocal, EngineCPUFlint); err != nil || got != filepath.Join("build", localFlintName) {
		t.Fatalf("resolveLocalWorkerBin(local, cpu-flint) = (%q, %v), want %q", got, err, filepath.Join("build", localFlintName))
	}

	// Colab always runs Linux ELF workers and must never resolve a .exe binary, even on Windows.
	cases := []struct {
		goos   string
		target string
		engine string
		want   string
	}{
		{goos: "windows", target: TargetColab, engine: EngineCPUFlint, want: filepath.Join("build", "fib_flint")},
		{goos: "windows", target: TargetColab, engine: EngineCUDANTT, want: filepath.Join("build", "fib_cuda")},
		{goos: "windows", target: TargetColab, engine: EngineCUDACuFFT, want: filepath.Join("build", "fib_cuda")},
		{goos: "windows", target: TargetLocal, engine: EngineCPUFlint, want: filepath.Join("build", "fib_flint.exe")},
		{goos: "windows", target: TargetLocal, engine: EngineCUDANTT, want: filepath.Join("build", "fib_cuda.exe")},
		{goos: "linux", target: TargetColab, engine: EngineCPUFlint, want: filepath.Join("build", "fib_flint")},
		{goos: "linux", target: TargetColab, engine: EngineCUDANTT, want: filepath.Join("build", "fib_cuda")},
		{goos: "linux", target: TargetLocal, engine: EngineCPUFlint, want: filepath.Join("build", "fib_flint")},
		{goos: "linux", target: TargetLocal, engine: EngineCUDANTT, want: filepath.Join("build", "fib_cuda")},
	}
	for _, tc := range cases {
		got, err := resolveWorkerBinForHost(tc.goos, tc.target, tc.engine)
		if err != nil {
			t.Fatalf("resolveWorkerBinForHost(%q, %q, %q) failed: %v", tc.goos, tc.target, tc.engine, err)
		}
		if got != tc.want {
			t.Fatalf("resolveWorkerBinForHost(%q, %q, %q) = %q, want %q", tc.goos, tc.target, tc.engine, got, tc.want)
		}
		if tc.target == TargetColab && strings.HasSuffix(got, ".exe") {
			t.Fatalf("colab target resolved .exe path: %q", got)
		}
	}

	// Verify real resolveLocalWorkerBin(TargetColab, ...) succeeds when only ELF binaries exist.
	for _, exeName := range []string{"fib_cuda.exe", "fib_flint.exe"} {
		if err := os.Remove(filepath.Join(buildDir, exeName)); err != nil {
			t.Fatalf("remove %s: %v", exeName, err)
		}
	}
	for _, tc := range []struct {
		engine string
		want   string
	}{
		{engine: EngineCPUFlint, want: filepath.Join("build", "fib_flint")},
		{engine: EngineCUDANTT, want: filepath.Join("build", "fib_cuda")},
		{engine: EngineCUDACuFFT, want: filepath.Join("build", "fib_cuda")},
	} {
		got, err := resolveLocalWorkerBin(TargetColab, tc.engine)
		if err != nil || got != tc.want {
			t.Fatalf("resolveLocalWorkerBin(colab, %q) = (%q, %v), want %q", tc.engine, got, err, tc.want)
		}
	}

	// Verify runWithDeps default resolver deploys Linux ELF remote path (no .exe) on --target colab.
	var deployedLocal, deployedRemote string
	runner := &colabBenchTestRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch colabTestSubcmd(spec.Args) {
			case "usage":
				return colab.RunResult{Stdout: "Current balance: 50.00 compute units\nUsage rate: 1.50/hr\nActive assignments: 0\n"}, nil
			case "new":
				return colab.RunResult{Stdout: "[colab] READY\n"}, nil
			case "stop":
				return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			p, err := startSimulatedNTTWorker(10)(ctx, "", nil)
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
	code := runWithDeps(t.Context(), RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetColab,
			Engine:          EngineCUDANTT,
			EffectiveEngine: EngineCUDANTT,
			Accelerator:     AccelT4,
			NoFibCPU:        true,
			Quiet:           true,
		},
		N: 10,
	}, IO{Out: &out, Err: &errBuf}, runDeps{
		newColabClient: func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
		colabPreflight: func(context.Context, *colab.Client, string) error { return nil },
		deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
			deployedLocal = opts.LocalPath
			deployedRemote = opts.RemotePath
			return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
		},
	})
	if code != ExitOK || deployedLocal != filepath.Join("build", "fib_cuda") || deployedRemote != "/tmp/fibgpu/fib_cuda" {
		t.Fatalf("colab default resolver got code=%d local=%q remote=%q err=%q", code, deployedLocal, deployedRemote, errBuf.String())
	}
}

func TestRunColabStreamWorkerPreservesExitCodes3And4(t *testing.T) {
	t.Parallel()

	newColabDeps := func(streamFn func(context.Context, colab.CommandSpec) (*colab.Stream, error)) runDeps {
		runner := &colabBenchTestRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch colabTestSubcmd(spec.Args) {
				case "usage":
					return colab.RunResult{Stdout: "Current balance: 50.00 compute units\nUsage rate: 1.50/hr\nActive assignments: 0\n"}, nil
				case "new":
					return colab.RunResult{Stdout: "[colab] READY\n"}, nil
				case "stop":
					return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
			streamFn: streamFn,
		}
		return runDeps{
			resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_cuda", nil },
			newColabClient:   func(cfgPath string) *colab.Client { return colab.NewClient(runner, cfgPath) },
			colabPreflight:   func(context.Context, *colab.Client, string) error { return nil },
			deployBinary: func(_ context.Context, _ *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error) {
				return colab.DeployResult{RemotePath: opts.RemotePath, Uploaded: true}, nil
			},
		}
	}

	baseCfg := RunConfig{
		TargetConfig: TargetConfig{
			Target:          TargetColab,
			Engine:          EngineCUDANTT,
			EffectiveEngine: EngineCUDANTT,
			Accelerator:     AccelA100,
			NoFibCPU:        true,
			JSON:            true,
			Quiet:           true,
		},
		N: 10,
	}

	// 1 & 2: Worker exits early (before COMMIT) with exit code 4 (VRAM) or 3 (self-check).
	// If runProtocolOnWorker calls Kill() on ErrUnexpectedWorkerEOF, sshCtx is canceled and
	// Wait() returns context.Canceled (exit 5) instead of the worker's real exit code.
	for _, tc := range []struct {
		name       string
		workerExit int
		stderrLine string
		wantExit   int
	}{
		{
			name:       "early exit 4 insufficient VRAM",
			workerExit: 4,
			stderrLine: "fib_cuda: insufficient VRAM for cuda-ntt (requested_bytes=38900879871)\n",
			wantExit:   ExitInfra,
		},
		{
			name:       "early exit 3 self-check failure",
			workerExit: 3,
			stderrLine: "fib_cuda: self-check failed\n",
			wantExit:   ExitVerifyFailed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out, errBuf bytes.Buffer
			deps := newColabDeps(func(sshCtx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
				_, inW := io.Pipe()
				return &colab.Stream{
					Stdout: io.NopCloser(strings.NewReader("")),
					Stdin:  inW,
					Stderr: io.NopCloser(strings.NewReader(tc.stderrLine)),
					Wait: func() (int, error) {
						if sshCtx.Err() != nil {
							return -1, sshCtx.Err()
						}
						return tc.workerExit, fmt.Errorf("exit status %d", tc.workerExit)
					},
				}, nil
			})
			code := runWithDeps(t.Context(), baseCfg, IO{Out: &out, Err: &errBuf}, deps)
			if code != tc.wantExit {
				t.Fatalf("%s: got exit code %d, want %d (err=%q)", tc.name, code, tc.wantExit, errBuf.String())
			}
			if !strings.Contains(errBuf.String(), strings.TrimSpace(tc.stderrLine)) {
				t.Errorf("%s: stderr %q missing %q", tc.name, errBuf.String(), strings.TrimSpace(tc.stderrLine))
			}
		})
	}

	// 3: Verification failure after PROOF kills SSH stream immediately (to prevent exports),
	// so Wait() sees sshCtx canceled while parent ctx is still active -> must map to ExitVerifyFailed (3), not 5.
	t.Run("post-proof verify mismatch kills ssh but keeps exit 3", func(t *testing.T) {
		t.Parallel()
		var sshCanceled atomic.Bool
		var out, errBuf bytes.Buffer
		deps := newColabDeps(func(sshCtx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			p, err := startSimulatedFlintWorker(10, true, false, false, false)(sshCtx, "", nil)
			if err != nil {
				return nil, err
			}
			return &colab.Stream{
				Stdout: io.NopCloser(p.Stdout()),
				Stdin:  p.Stdin(),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait: func() (int, error) {
					if sshCtx.Err() != nil {
						sshCanceled.Store(true)
						return -1, sshCtx.Err()
					}
					return p.Wait()
				},
			}, nil
		})
		cfg := baseCfg
		cfg.Engine = EngineCPUFlint
		cfg.EffectiveEngine = EngineCPUFlint
		cfg.Accelerator = AccelCPU
		code := runWithDeps(t.Context(), cfg, IO{Out: &out, Err: &errBuf}, deps)
		if code != ExitVerifyFailed {
			t.Fatalf("got exit code %d, want %d (err=%q)", code, ExitVerifyFailed, errBuf.String())
		}
		if !sshCanceled.Load() {
			t.Fatal("expected orchestrator to cancel sshCtx on verification mismatch")
		}
	})

	// 4: Parent context deadline exceeded still returns ExitTimeoutOrCanceled (5).
	t.Run("parent timeout still returns exit 5", func(t *testing.T) {
		t.Parallel()
		parentCtx, cancel := context.WithCancel(t.Context())
		var out, errBuf bytes.Buffer
		deps := newColabDeps(func(sshCtx context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			_, inW := io.Pipe()
			cancel()
			return &colab.Stream{
				Stdout: io.NopCloser(strings.NewReader("")),
				Stdin:  inW,
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait: func() (int, error) {
					return -1, sshCtx.Err()
				},
			}, nil
		})
		code := runWithDeps(parentCtx, baseCfg, IO{Out: &out, Err: &errBuf}, deps)
		if code != ExitTimeoutOrCanceled {
			t.Fatalf("got exit code %d, want %d (err=%q)", code, ExitTimeoutOrCanceled, errBuf.String())
		}
	})
}

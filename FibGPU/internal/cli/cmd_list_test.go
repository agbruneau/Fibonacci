package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

func startSimulatedListWorker(
	t *testing.T,
	mode string,
	format string,
	precision int,
) func(ctx context.Context, bin string, args []string) (workerProcess, error) {
	t.Helper()
	return func(_ context.Context, _ string, args []string) (workerProcess, error) {
		var exportBin string
		var rangeArg string
		for i := 0; i < len(args)-1; i++ {
			switch args[i] {
			case "--export-bin":
				exportBin = args[i+1]
			case "--list-range":
				rangeArg = args[i+1]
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

			var ns []uint64
			if mode == ListModeRange {
				parts := strings.Split(rangeArg, "..")
				s, _ := ParseUint64Strict(parts[0])
				e, _ := ParseUint64Strict(parts[1])
				for k := s; k <= e; k++ {
					ns = append(ns, k)
				}
			} else {
				rawIn, _ := io.ReadAll(inR)
				for line := range strings.SplitSeq(strings.TrimSpace(string(rawIn)), "\n") {
					if line == "" {
						continue
					}
					v, _ := ParseUint64Strict(strings.TrimSpace(line))
					ns = append(ns, v)
				}
			}

			var totalBits uint64
			var lastBitlen uint64
			var lastSci string
			var binBuf bytes.Buffer
			for _, n := range ns {
				val := fibBigForVerifyTest(int(n))
				lastBitlen = uint64(val.BitLen())
				totalBits += lastBitlen
				lastSci, _ = oracle.ExpectedSci(n, precision)
				switch format {
				case ListFormatBin:
					var frame bytes.Buffer
					_ = fibc.WriteBigInt(&frame, n, val)
					if exportBin != "" {
						_, _ = binBuf.Write(frame.Bytes())
					} else {
						_, _ = outW.Write(frame.Bytes())
					}
				case ListFormatSci:
					line := lastSci + "\n"
					_, _ = io.WriteString(outW, line)
				}
			}

			if exportBin != "" {
				_ = os.WriteFile(exportBin, binBuf.Bytes(), 0o600)
			}
			if format == ListFormatNone || exportBin != "" {
				msg := map[string]any{
					"type":             "LIST_RESULT",
					"protocol_version": 2,
					"engine":           EngineCPUFlint,
					"count":            len(ns),
					"total_bits":       totalBits,
					"last_n":           ns[len(ns)-1],
					"last_bitlen":      lastBitlen,
					"last_sci":         lastSci,
					"compute_ms":       0.25,
				}
				b, _ := json.Marshal(msg)
				b = append(b, '\n')
				_, _ = outW.Write(b)
			}
		}()

		return fw, nil
	}
}

func TestListRangeAndValuesModes(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	exportPath := filepath.Join(tmpDir, "range.fibc")

	// 1. Range + --export-bin + --json
	var out, errBuf bytes.Buffer
	var capturedArgs []string
	code := listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCPUFlint,
			EffectiveEngine: EngineCPUFlint,
			Threads:         2,
			Timeout:         5 * time.Second,
			JSON:            true,
			Quiet:           false,
		},
		Mode:      ListModeRange,
		Start:     0,
		End:       10,
		Format:    ListFormatBin,
		Precision: 7,
		ExportBin: exportPath,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker: func(ctx context.Context, bin string, args []string) (workerProcess, error) {
			capturedArgs = slices.Clone(args)
			return startSimulatedListWorker(t, ListModeRange, ListFormatBin, 7)(ctx, bin, args)
		},
	})
	if code != ExitOK {
		t.Fatalf("list range export-bin code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(strings.Join(capturedArgs, " "), "--list-range 0..10 --format bin") {
		t.Fatalf("unexpected worker args: %v", capturedArgs)
	}
	var res ListResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("invalid ListResult JSON %q: %v", out.String(), err)
	}
	if res.SchemaVersion != 2 || res.Count != 11 || res.LastN != 10 || res.LastSci != "5.500000e+01" || res.ExportBin != exportPath {
		t.Fatalf("unexpected ListResult: %+v", res)
	}
	f, err := os.Open(exportPath)
	if err != nil {
		t.Fatalf("open exported stream: %v", err)
	}
	defer func() { _ = f.Close() }()
	sums, sErr := fibc.AnalyzeStream(t.Context(), f, nil)
	if sErr != nil || len(sums) != 11 || sums[10].N != 10 {
		t.Fatalf("AnalyzeStream exported file: len=%d err=%v", len(sums), sErr)
	}

	// 2. Arbitrary values + --sci raw stdout streaming
	out.Reset()
	errBuf.Reset()
	code = listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCPUFlint,
			EffectiveEngine: EngineCPUFlint,
			Quiet:           true,
		},
		Mode:      ListModeValues,
		Values:    []uint64{0, 1, 10},
		Format:    ListFormatSci,
		Precision: 7,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker:      startSimulatedListWorker(t, ListModeValues, ListFormatSci, 7),
	})
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("list values sci code=%d err=%q", code, errBuf.String())
	}
	if out.String() != "0\n1.000000e+00\n5.500000e+01\n" {
		t.Fatalf("unexpected raw sci output: %q", out.String())
	}

	// 3. Range + --format none human summary
	out.Reset()
	errBuf.Reset()
	code = listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCPUFlint,
			EffectiveEngine: EngineCPUFlint,
			Quiet:           true,
		},
		Mode:      ListModeRange,
		Start:     5,
		End:       10,
		Format:    ListFormatNone,
		Precision: 7,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker:      startSimulatedListWorker(t, ListModeRange, ListFormatNone, 7),
	})
	if code != ExitOK || !strings.Contains(out.String(), "count=6\n") || !strings.Contains(out.String(), "first_n=5\n") {
		t.Fatalf("list none human code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 4. Values + --format bin raw stdout streaming + progress line on stderr (Quiet: false)
	out.Reset()
	errBuf.Reset()
	code = listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{
			Target:          TargetLocal,
			Engine:          EngineCPUFlint,
			EffectiveEngine: EngineCPUFlint,
			Quiet:           false,
		},
		Mode:      ListModeValues,
		Values:    []uint64{0, 10},
		Format:    ListFormatBin,
		Precision: 7,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker:      startSimulatedListWorker(t, ListModeValues, ListFormatBin, 7),
	})
	if code != ExitOK || !strings.Contains(errBuf.String(), "computing 2 Fibonacci terms") {
		t.Fatalf("list values bin code=%d err=%q", code, errBuf.String())
	}
	if sums2, sErr := fibc.AnalyzeStream(t.Context(), bytes.NewReader(out.Bytes()), nil); sErr != nil || len(sums2) != 2 || sums2[1].N != 10 {
		t.Fatalf("AnalyzeStream raw stdout bin: len=%d err=%v", len(sums2), sErr)
	}
}

func TestListErrorsAndArgBuilder(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	// Colab rejected on list.
	if c := listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{Target: TargetColab, EffectiveEngine: EngineCPUFlint},
	}, IO{Out: &out, Err: &errBuf}, defaultListDeps()); c != ExitUsage {
		t.Errorf("list colab got code=%d, want 2", c)
	}

	// Missing worker binary.
	if c := listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, Quiet: true},
		Mode:         ListModeRange,
		Format:       ListFormatNone,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "", errors.New("missing") },
	}); c != ExitInfra {
		t.Errorf("missing worker got code=%d, want 4", c)
	}

	// Start worker failure.
	if c := listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, Quiet: true},
		Mode:         ListModeRange,
		Format:       ListFormatNone,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker:      func(context.Context, string, []string) (workerProcess, error) { return nil, errors.New("boom") },
	}); c != ExitInfra {
		t.Errorf("startWorker fail got code=%d, want 4", c)
	}

	// Worker exit 4.
	if c := listWithDeps(t.Context(), ListConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, Quiet: true},
		Mode:         ListModeRange,
		Format:       ListFormatNone,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker: func(context.Context, string, []string) (workerProcess, error) {
			r, w := io.Pipe()
			_ = w.Close()
			_, inW := io.Pipe()
			done := make(chan struct{})
			close(done)
			return &fakeWorker{
				stdoutReader: r,
				stdinWriter:  inW,
				stderrText:   "fib_flint: out of memory",
				exitCode:     4,
				waitErr:      errors.New("exit 4"),
				waitDone:     done,
			}, nil
		},
	}); c != ExitInfra {
		t.Errorf("worker exit 4 got code=%d, want 4", c)
	}

	// Arg builder for CUDA engines.
	nttArgs := buildListWorkerArgs(ListConfig{
		TargetConfig: TargetConfig{EffectiveEngine: EngineCUDANTT},
		Mode:         ListModeValues,
		Format:       ListFormatSci,
		Precision:    12,
	}, "")
	if !slices.Equal(nttArgs, []string{"--mode", "ntt", "--list-stdin", "--format", "sci", "--precision", "12"}) {
		t.Errorf("ntt list args = %v", nttArgs)
	}
	cufftArgs := buildListWorkerArgs(ListConfig{
		TargetConfig: TargetConfig{EffectiveEngine: EngineCUDACuFFT},
		Mode:         ListModeRange,
		Start:        1,
		End:          5,
		Format:       ListFormatBin,
		Precision:    7,
	}, "/tmp/a.fibc")
	if !slices.Equal(cufftArgs, []string{"--mode", "cufft", "--list-range", "1..5", "--format", "bin", "--export-bin", "/tmp/a.fibc"}) {
		t.Errorf("cufft list args = %v", cufftArgs)
	}

	// Worker exit code mapping: 2 -> ExitUsage, 3 -> ExitVerify, timeout -> ExitTimeout.
	for _, tc := range []struct {
		name     string
		exitCode int
		want     int
	}{
		{"exit2", 2, ExitUsage},
		{"exit3", 3, ExitVerifyFailed},
	} {
		out.Reset()
		errBuf.Reset()
		c := listWithDeps(t.Context(), ListConfig{
			TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, Quiet: true},
			Mode:         ListModeValues,
			Values:       []uint64{10},
			Format:       ListFormatNone,
		}, IO{Out: &out, Err: &errBuf}, listDeps{
			resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
			startWorker: func(context.Context, string, []string) (workerProcess, error) {
				r, w := io.Pipe()
				_ = w.Close()
				inR, inW := io.Pipe()
				go func() { _, _ = io.Copy(io.Discard, inR) }()
				done := make(chan struct{})
				close(done)
				return &fakeWorker{
					stdoutReader: r,
					stdinWriter:  inW,
					stderrText:   "worker failed",
					exitCode:     tc.exitCode,
					waitErr:      errors.New("worker err"),
					waitDone:     done,
				}, nil
			},
		})
		if c != tc.want {
			t.Errorf("%s got code=%d, want %d", tc.name, c, tc.want)
		}
	}

	// Canceled context -> ExitTimeout.
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if c := listWithDeps(canceledCtx, ListConfig{
		TargetConfig: TargetConfig{Target: TargetLocal, EffectiveEngine: EngineCPUFlint, Quiet: true},
		Mode:         ListModeRange,
		Format:       ListFormatNone,
	}, IO{Out: &out, Err: &errBuf}, listDeps{
		resolveWorkerBin: func(string, string) (string, error) { return "/mock/fib_flint", nil },
		startWorker: func(context.Context, string, []string) (workerProcess, error) {
			r, w := io.Pipe()
			_ = w.Close()
			_, inW := io.Pipe()
			done := make(chan struct{})
			close(done)
			return &fakeWorker{
				stdoutReader: r,
				stdinWriter:  inW,
				exitCode:     1,
				waitErr:      context.Canceled,
				waitDone:     done,
			}, nil
		},
	}); c != ExitTimeoutOrCanceled {
		t.Errorf("canceled list got code=%d, want %d", c, ExitTimeoutOrCanceled)
	}
}

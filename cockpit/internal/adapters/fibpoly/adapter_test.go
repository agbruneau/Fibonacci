package fibpoly

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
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

func (s *recordingSink) countType(eventType string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, ev := range s.events {
		if ev.eventType == eventType {
			n++
		}
	}
	return n
}

func makeValidFIBCFrame(t *testing.T, n uint64) []byte {
	t.Helper()
	val := fibBig(n)
	bitlen := uint64(val.BitLen())
	var numLimbs uint64
	if bitlen > 0 {
		numLimbs = (bitlen-1)/64 + 1
	}
	buf := make([]byte, fibc.HeaderSize+numLimbs*8)
	copy(buf[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(buf[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(buf[8:16], n)
	binary.LittleEndian.PutUint64(buf[16:24], bitlen)

	if numLimbs > 0 {
		be := val.Bytes()
		// Write little-endian uint64 limbs from big-endian byte slice.
		for i := uint64(0); i < numLimbs; i++ {
			var limb uint64
			for b := uint64(0); b < 8; b++ {
				byteIdx := i*8 + b
				if byteIdx >= uint64(len(be)) {
					break
				}
				limb |= uint64(be[uint64(len(be))-1-byteIdx]) << (b * 8)
			}
			binary.LittleEndian.PutUint64(buf[fibc.HeaderSize+i*8:], limb)
		}
	}
	return buf
}

func fibBig(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a, b := big.NewInt(0), big.NewInt(1)
	t1, t2, twoB := new(big.Int), new(big.Int), new(big.Int)
	for bit := 63; bit >= 0; bit-- {
		// c = a * (2*b - a)
		twoB.Lsh(b, 1).Sub(twoB, a)
		t1.Mul(a, twoB)
		// d = a*a + b*b
		t2.Mul(a, a)
		twoB.Mul(b, b)
		t2.Add(t2, twoB)
		if (n>>uint(bit))&1 == 1 {
			a.Set(t2)
			b.Add(t1, t2)
		} else {
			a.Set(t1)
			b.Set(t2)
		}
	}
	return a
}

func TestNormalizePolyExitMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		exitCode int
		stderr   string
		subcmd   string
		wantCode config.ErrorCode
	}{
		{name: "ok fib", exitCode: 0, subcmd: "fib", wantCode: ""},
		{name: "exit 1 fib runtime io", exitCode: 1, stderr: "fib: erreur ecriture", subcmd: "fib", wantCode: config.ErrRuntimeIO},
		{name: "exit 1 differentiel gaps", exitCode: 1, stderr: "", subcmd: "differentiel", wantCode: config.ErrSuiteFailed},
		{name: "exit 1 echelle fail", exitCode: 1, stderr: "", subcmd: "echelle", wantCode: config.ErrSuiteFailed},
		{name: "exit 1 bench bad rev", exitCode: 1, stderr: "bench: révision introuvable", subcmd: "bench", wantCode: config.ErrSuiteFailed},
		{name: "exit 2 fib usage", exitCode: 2, stderr: "fib: option inconnue", subcmd: "fib", wantCode: config.ErrUsage},
		{name: "exit 2 differentiel usage", exitCode: 2, stderr: "differentiel: option inconnue", subcmd: "differentiel", wantCode: config.ErrUsage},
		{name: "exit 3 fib algo all mismatch", exitCode: 3, stderr: "fib: discordance entre les algorithmes", subcmd: "fib", wantCode: config.ErrMismatch},
		{name: "exit 3 fib default subcmd mismatch", exitCode: 3, stderr: "fib: discordance", subcmd: "", wantCode: config.ErrMismatch},
		{name: "exit 3 differentiel witness/build error", exitCode: 3, stderr: "differentiel: le témoin rougit", subcmd: "differentiel", wantCode: config.ErrSuiteFailed},
		{name: "exit 130 canceled", exitCode: 130, stderr: "", subcmd: "fib", wantCode: config.ErrCanceled},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := NormalizePolyExit(tc.exitCode, tc.stderr, tc.subcmd)
			if got.Code != tc.wantCode {
				t.Fatalf("NormalizePolyExit(%d, %q, %q).Code = %q, want %q", tc.exitCode, tc.stderr, tc.subcmd, got.Code, tc.wantCode)
			}
		})
	}

	// Verify secret redaction in normalized stderr message.
	got := NormalizePolyExit(1, "fib: error Bearer supersecret123", "fib")
	if strings.Contains(got.Message, "supersecret123") || !strings.Contains(got.Message, proc.RedactedPlaceholder) {
		t.Fatalf("expected secret redaction in message, got %q", got.Message)
	}
}

func TestFibPolyAdapterStreamingAndTimeParsing(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()
	polyDir := filepath.Join(repoRoot, "FibPolyglotte")
	fs, err := fibcapi.NewFileStore(filepath.Join(t.TempDir(), "cockpit-data"), repoRoot)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	defer func() { _ = fs.Close() }()

	frame10 := makeValidFIBCFrame(t, 10)
	var listFrames bytes.Buffer
	for n := uint64(0); n <= 3; n++ {
		listFrames.Write(makeValidFIBCFrame(t, n))
	}

	t.Run("python single bin with --algo all 3-line --time and bounded decimal preview", func(t *testing.T) {
		var gotSpec proc.CommandSpec
		sink := &recordingSink{}

		adapter := NewAdapter(nil, fs)
		adapter.repoRoot = repoRoot
		adapter.runStreamed = func(
			ctx context.Context,
			spec proc.CommandSpec,
			stdoutHandler func(io.Reader) error,
			stderrHandler func(io.Reader) error,
		) (proc.ExecResult, error) {
			gotSpec = spec
			if stdoutHandler != nil {
				if err := stdoutHandler(bytes.NewReader(frame10)); err != nil {
					return proc.ExecResult{ExitCode: 1}, err
				}
			}
			stderrText := "fast 0.120 ms\niterative 0.450 ms\nmatrix 0.230 ms\n"
			if stderrHandler != nil {
				if err := stderrHandler(strings.NewReader(stderrText)); err != nil {
					return proc.ExecResult{ExitCode: 1}, err
				}
			}
			return proc.ExecResult{
				ExitCode:   0,
				StderrTail: stderrText,
				Duration:   5 * time.Millisecond,
			}, nil
		}

		res := adapter.Execute(context.Background(), "job-py-1", config.RunRequest{
			Mode:      "single",
			N:         "10",
			Format:    "bin",
			Precision: 7,
			ExportBin: true,
			FibPoly:   &config.FibPolyOptions{Algo: "all"},
		}, runner.PolyPy, sink)

		if res.Status != config.JobStateSucceeded {
			t.Fatalf("expected succeeded, got %+v", res)
		}
		if gotSpec.Dir != polyDir {
			t.Fatalf("cwd = %q, want %q", gotSpec.Dir, polyDir)
		}
		if gotSpec.Bin != "python" {
			t.Fatalf("bin = %q, want python", gotSpec.Bin)
		}
		wantArgs := []string{"-I", "-S", "python/fib.py", "--algo", "all", "--format", "bin", "--precision", "7", "--time", "10"}
		if !slices.Equal(gotSpec.Args, wantArgs) {
			t.Fatalf("args = %v, want %v", gotSpec.Args, wantArgs)
		}
		if res.ComputeMS == nil {
			t.Fatalf("expected ComputeMS parsed from 3-line --time")
		}
		if diff := *res.ComputeMS - 0.800; diff < -1e-9 || diff > 1e-9 {
			t.Fatalf("ComputeMS = %v, want 0.800", *res.ComputeMS)
		}
		if res.ComputeMSIncludesIO {
			t.Fatalf("single mode must set ComputeMSIncludesIO=false")
		}
		if res.Bitlen != "6" || res.NumLimbs != "1" || res.Sci != "5.500000e+01" {
			t.Fatalf("unexpected FIBC fields: bitlen=%q limbs=%q sci=%q", res.Bitlen, res.NumLimbs, res.Sci)
		}
		if res.DecimalPreview != "55" {
			t.Fatalf("DecimalPreview = %q, want 55", res.DecimalPreview)
		}
		if res.Proof == nil || !res.Proof.Verified || !res.Proof.BinetOK || res.Proof.ChallengePrimesCount != 8 {
			t.Fatalf("unexpected proof: %+v", res.Proof)
		}
		if res.CUDelta != 0 {
			t.Fatalf("expected 0 CU, got %v", res.CUDelta)
		}
		if res.ExportFileID == "" {
			t.Fatalf("expected ExportFileID when ExportBin=true")
		}
		f, openErr := fs.OpenExport(res.ExportFileID)
		if openErr != nil {
			t.Fatalf("OpenExport(%q): %v", res.ExportFileID, openErr)
		}
		exportedBytes, _ := io.ReadAll(f)
		_ = f.Close()
		if !bytes.Equal(exportedBytes, frame10) {
			t.Fatalf("exported FIBC bytes mismatch")
		}
		if sink.countType("target.started") != 1 || sink.countType("target.completed") != 0 || sink.countType("target.progress") < 1 {
			t.Fatalf("expected 1 target.started, 0 target.completed (emitted by scheduler.SubmitRun), >=1 target.progress, got %+v", sink.events)
		}
		sink.mu.Lock()
		for _, ev := range sink.events {
			if ev.eventType == "target.progress" {
				m, _ := ev.payload.(map[string]any)
				if bs, ok := m["bytes_streamed"].(string); !ok || bs == "" {
					t.Errorf("fibpoly target.progress.bytes_streamed expected decimal ASCII string, got %T (%v)", m["bytes_streamed"], m["bytes_streamed"])
				}
			}
		}
		sink.mu.Unlock()
	})

	t.Run("list bin sets compute_ms_includes_io=true and validates multi-frame stream", func(t *testing.T) {
		var gotSpec proc.CommandSpec
		adapter := NewAdapter(nil, fs)
		adapter.repoRoot = repoRoot
		adapter.goos = "windows"
		adapter.runStreamed = func(
			ctx context.Context,
			spec proc.CommandSpec,
			stdoutHandler func(io.Reader) error,
			stderrHandler func(io.Reader) error,
		) (proc.ExecResult, error) {
			gotSpec = spec
			_ = stdoutHandler(bytes.NewReader(listFrames.Bytes()))
			_ = stderrHandler(strings.NewReader("iterative 2.345 ms\n"))
			return proc.ExecResult{ExitCode: 0, StderrTail: "iterative 2.345 ms\n", Duration: 4 * time.Millisecond}, nil
		}

		res := adapter.Execute(context.Background(), "job-go-list", config.RunRequest{
			Mode:       "list",
			ListSpec:   "0..3",
			Format:     "bin",
			ExportZstd: true,
		}, runner.PolyGo, nil)

		if res.Status != config.JobStateSucceeded {
			t.Fatalf("expected succeeded, got %+v", res)
		}
		if !res.ComputeMSIncludesIO {
			t.Fatalf("expected ComputeMSIncludesIO=true for --list bin (K11)")
		}
		if res.ComputeMS == nil || *res.ComputeMS != 2.345 {
			t.Fatalf("ComputeMS = %v, want 2.345", res.ComputeMS)
		}
		if res.FramesCount != 4 {
			t.Fatalf("FramesCount = %d, want 4", res.FramesCount)
		}
		if res.FirstFramePreview == nil || res.FirstFramePreview.N != "0" || res.LastFramePreview == nil || res.LastFramePreview.N != "3" {
			t.Fatalf("unexpected frame previews: first=%+v last=%+v", res.FirstFramePreview, res.LastFramePreview)
		}
		if res.DecimalPreview != "" {
			t.Fatalf("DecimalPreview must remain empty in list mode, got %q", res.DecimalPreview)
		}
		if !strings.HasSuffix(res.ExportFileID, ".fibc.zst") {
			t.Fatalf("expected .fibc.zst export, got %q", res.ExportFileID)
		}
		if gotSpec.Dir != polyDir || !strings.HasSuffix(gotSpec.Bin, filepath.Join(".build", "fib.exe")) {
			t.Fatalf("unexpected poly:go spec: %+v", gotSpec)
		}
	})

	t.Run("list exp sets compute_ms_includes_io=true and translates sci to exp", func(t *testing.T) {
		var gotSpec proc.CommandSpec
		adapter := NewAdapter(nil, nil)
		adapter.repoRoot = repoRoot
		adapter.runStreamed = func(
			ctx context.Context,
			spec proc.CommandSpec,
			stdoutHandler func(io.Reader) error,
			stderrHandler func(io.Reader) error,
		) (proc.ExecResult, error) {
			gotSpec = spec
			_ = stdoutHandler(strings.NewReader("0\n1.000000e+00\n1.000000e+00\n"))
			_ = stderrHandler(strings.NewReader("iterative 0.500 ms\n"))
			return proc.ExecResult{ExitCode: 0, StderrTail: "iterative 0.500 ms\n", Duration: 2 * time.Millisecond}, nil
		}

		res := adapter.Execute(context.Background(), "job-ts-exp", config.RunRequest{
			Mode:     "list",
			ListSpec: "2",
			Format:   "sci",
		}, runner.PolyTS, nil)

		if res.Status != config.JobStateSucceeded {
			t.Fatalf("expected succeeded, got %+v", res)
		}
		if !res.ComputeMSIncludesIO {
			t.Fatalf("expected ComputeMSIncludesIO=true for --list exp (K11)")
		}
		if gotSpec.Bin != "node" || len(gotSpec.Args) < 1 || gotSpec.Args[0] != ".build/ts/cli.js" {
			t.Fatalf("unexpected poly:ts command: %+v", gotSpec)
		}
		if !slices.Contains(gotSpec.Args, "exp") {
			t.Fatalf("expected format sci translated to exp, got %v", gotSpec.Args)
		}
		if res.FramesCount != 3 || res.SHA256 == "" {
			t.Fatalf("unexpected exp list result: %+v", res)
		}
	})

	t.Run("list none sets compute_ms_includes_io=false (K11)", func(t *testing.T) {
		adapter := NewAdapter(nil, nil)
		adapter.repoRoot = repoRoot
		adapter.goos = "linux"
		adapter.runStreamed = func(
			ctx context.Context,
			spec proc.CommandSpec,
			stdoutHandler func(io.Reader) error,
			stderrHandler func(io.Reader) error,
		) (proc.ExecResult, error) {
			_ = stdoutHandler(bytes.NewReader(nil))
			_ = stderrHandler(strings.NewReader("fast 0.900 ms\n"))
			return proc.ExecResult{ExitCode: 0, StderrTail: "fast 0.900 ms\n", Duration: 2 * time.Millisecond}, nil
		}

		res := adapter.Execute(context.Background(), "job-rust-none", config.RunRequest{
			Mode:     "list",
			ListSpec: "0,1,10",
			Format:   "none",
		}, runner.PolyRust, nil)

		if res.Status != config.JobStateSucceeded {
			t.Fatalf("expected succeeded, got %+v", res)
		}
		if res.ComputeMSIncludesIO {
			t.Fatalf("expected ComputeMSIncludesIO=false for --list --format none (K11)")
		}
		if res.ComputeMS == nil || *res.ComputeMS != 0.900 {
			t.Fatalf("ComputeMS = %v, want 0.900", res.ComputeMS)
		}
	})

	t.Run("list and algo are mutually exclusive (ERR_USAGE)", func(t *testing.T) {
		adapter := NewAdapter(nil, nil)
		adapter.repoRoot = repoRoot
		res := adapter.Execute(context.Background(), "job-bad", config.RunRequest{
			Mode:     "list",
			ListSpec: "0..10",
			Format:   "bin",
			FibPoly:  &config.FibPolyOptions{Algo: "fast"},
		}, runner.PolyGo, nil)
		if res.ErrorCode != config.ErrUsage {
			t.Fatalf("expected ERR_USAGE for --list + --algo, got %+v", res)
		}
	})

	t.Run("single frame above 65536-bit cap omits DecimalPreview in O(1) RAM", func(t *testing.T) {
		// F(100000) has bitlen 69424 > 65536 (MaxDecimalBitlen): DecimalPreview must stay empty.
		frameLarge := makeValidFIBCFrame(t, 100000)
		adapter := NewAdapter(nil, nil)
		adapter.repoRoot = repoRoot
		adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
			_ = outH(bytes.NewReader(frameLarge))
			_ = stderrHandlerSafe(errH, "fast 1.500 ms\n")
			return proc.ExecResult{ExitCode: 0, StderrTail: "fast 1.500 ms\n", Duration: 3 * time.Millisecond}, nil
		}

		res := adapter.Execute(context.Background(), "job-large", config.RunRequest{
			Mode:   "single",
			N:      "100000",
			Format: "bin",
		}, runner.PolyGo, nil)
		if res.Status != config.JobStateSucceeded {
			t.Fatalf("expected succeeded for F(100000), got %+v", res)
		}
		if res.DecimalPreview != "" {
			t.Fatalf("DecimalPreview must be empty when bitlen > 65536, got len=%d", len(res.DecimalPreview))
		}
		if res.Bitlen != "69424" || res.Proof == nil || !res.Proof.Verified {
			t.Fatalf("unexpected F(100000) verification result: bitlen=%q proof=%+v", res.Bitlen, res.Proof)
		}
	})
}

func TestFibPolyAdapterErrorsCancellationAndDiscovery(t *testing.T) {
	t.Parallel()

	t.Run("exit 3 maps to ERR_MISMATCH verify_failed", func(t *testing.T) {
		adapter := NewAdapter(nil, nil)
		adapter.repoRoot = t.TempDir()
		adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
			return proc.ExecResult{ExitCode: 3, StderrTail: "fib: discordance entre les algorithmes"}, errors.New("exit status 3")
		}
		res := adapter.Execute(context.Background(), "j3", config.RunRequest{
			Mode: "single", N: "10", Format: "bin", FibPoly: &config.FibPolyOptions{Algo: "all"},
		}, runner.PolyGo, nil)
		if res.Status != config.JobStateVerifyFailed || res.ErrorCode != config.ErrMismatch {
			t.Fatalf("got status=%q code=%q, want verify_failed/ERR_MISMATCH", res.Status, res.ErrorCode)
		}
	})

	t.Run("corrupted FIBC stdout fails verification", func(t *testing.T) {
		adapter := NewAdapter(nil, nil)
		adapter.repoRoot = t.TempDir()
		adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
			_ = outH(strings.NewReader("BAD_MAGIC_BYTES_NOT_FIBC_DATA"))
			return proc.ExecResult{ExitCode: 0}, nil
		}
		res := adapter.Execute(context.Background(), "jcorrupt", config.RunRequest{
			Mode: "single", N: "10", Format: "bin",
		}, runner.PolyGo, nil)
		if res.Status != config.JobStateVerifyFailed || res.ErrorCode != config.ErrVerifyFailed {
			t.Fatalf("got status=%q code=%q, want verify_failed/ERR_VERIFY_FAILED", res.Status, res.ErrorCode)
		}
	})

	t.Run("canceled and timed out propagate normalized status", func(t *testing.T) {
		adapter := NewAdapter(nil, nil)
		adapter.repoRoot = t.TempDir()
		adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
			return proc.ExecResult{ExitCode: -1, Canceled: true}, context.Canceled
		}
		res := adapter.Execute(context.Background(), "jcancel", config.RunRequest{
			Mode: "single", N: "10", Format: "bin",
		}, runner.PolyRust, nil)
		if res.Status != config.JobStateCanceled || res.ErrorCode != config.ErrCanceled {
			t.Fatalf("got %+v, want canceled/ERR_CANCELED", res)
		}

		adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
			return proc.ExecResult{ExitCode: -1, TimedOut: true}, context.DeadlineExceeded
		}
		resTO := adapter.Execute(context.Background(), "jto", config.RunRequest{
			Mode: "single", N: "10", Format: "bin",
		}, runner.PolyRust, nil)
		if resTO.Status != config.JobStateTimedOut || resTO.ErrorCode != config.ErrTimeout {
			t.Fatalf("got %+v, want timed_out/ERR_TIMEOUT", resTO)
		}
	})

	t.Run("discovery missing target returns ERR_BINARY_MISSING and stale sets BinaryStale", func(t *testing.T) {
		repoRoot := t.TempDir()
		polyDir := filepath.Join(repoRoot, "FibPolyglotte")
		if err := os.MkdirAll(filepath.Join(polyDir, "go"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(polyDir, ".build"), 0o755); err != nil {
			t.Fatal(err)
		}
		binPath := filepath.Join(polyDir, ".build", "fib")
		if err := os.WriteFile(binPath, []byte("fake"), 0o755); err != nil {
			t.Fatal(err)
		}
		// Make source newer than binary to trigger StateStale.
		oldTime := time.Now().Add(-2 * time.Hour)
		_ = os.Chtimes(binPath, oldTime, oldTime)
		if err := os.WriteFile(filepath.Join(polyDir, "go", "fib.go"), []byte("package fib"), 0o644); err != nil {
			t.Fatal(err)
		}

		disc := discovery.NewServiceWithDeps(
			repoRoot, "linux", "amd64",
			func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
				return "v26.14.0\n", "", 0, nil
			},
			func(file string) (string, error) { return "/usr/bin/" + file, nil },
		)
		disc.Refresh(context.Background())

		adapter := NewAdapter(disc, nil)
		adapter.goos = "linux"

		// poly:rust was not created -> ERR_BINARY_MISSING
		resMissing := adapter.Execute(context.Background(), "jmiss", config.RunRequest{
			Mode: "single", N: "10", Format: "none",
		}, runner.PolyRust, nil)
		if resMissing.ErrorCode != config.ErrBinaryMissing {
			t.Fatalf("expected ERR_BINARY_MISSING for missing poly:rust, got %+v", resMissing)
		}

		// poly:go exists but stale -> runs and marks BinaryStale=true
		adapter.runStreamed = func(ctx context.Context, spec proc.CommandSpec, outH, errH func(io.Reader) error) (proc.ExecResult, error) {
			_ = outH(bytes.NewReader(nil))
			_ = stderrHandlerSafe(errH, "fast 0.100 ms\n")
			return proc.ExecResult{ExitCode: 0, StderrTail: "fast 0.100 ms\n"}, nil
		}
		resStale := adapter.Execute(context.Background(), "jstale", config.RunRequest{
			Mode: "single", N: "10", Format: "none",
		}, runner.PolyGo, nil)
		if resStale.Status != config.JobStateSucceeded || !resStale.BinaryStale {
			t.Fatalf("expected succeeded with BinaryStale=true, got %+v", resStale)
		}
	})
}

func stderrHandlerSafe(h func(io.Reader) error, content string) error {
	if h == nil {
		return nil
	}
	return h(strings.NewReader(content))
}

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

func fibBigForVerifyTest(n int) *big.Int {
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := 0; i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

func writeTestFIBC(t *testing.T, dir, name string, n uint64, val *big.Int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	var buf bytes.Buffer
	if err := fibc.WriteBigInt(&buf, n, val); err != nil {
		t.Fatalf("WriteBigInt: %v", err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile %s: %v", p, err)
	}
	return p
}

func TestVerifyWithDepsPathsAndGolden(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	f10 := writeTestFIBC(t, tmpDir, "fib_10.fibc", 10, fibBigForVerifyTest(10))
	f94 := writeTestFIBC(t, tmpDir, "fib_94.fibc", 94, fibBigForVerifyTest(94))

	// Valid --no-fibcpu human + JSON output.
	var out, errBuf bytes.Buffer
	code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps())
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("verify f10 no-fibcpu code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "verified=true\n") || !strings.Contains(out.String(), "fibcpu_cross_check=null\n") || !strings.Contains(out.String(), "parity_ok=null\n") {
		t.Errorf("unexpected human verify output:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: f94, NoFibCPU: true, JSON: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps())
	if code != ExitOK || !strings.Contains(errBuf.String(), "[fibgpu] verifying ") {
		t.Fatalf("verify f94 JSON code=%d err=%q", code, errBuf.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid verify JSON: %v", err)
	}
	if decoded["schema_version"] != float64(1) || decoded["verified"] != true || decoded["challenge_primes_count"] != float64(8) {
		t.Errorf("unexpected decoded verify JSON: %v", decoded)
	}

	// Valid --parity with mocked FibCPU.
	depsOK := defaultVerifyDeps()
	depsOK.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsOK.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "000000000000000055", nil }
	depsOK.computeFull = func(context.Context, string, uint64) (*big.Int, error) { return fibBigForVerifyTest(10), nil }

	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, JSON: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsOK)
	if code != ExitOK {
		t.Fatalf("verify --parity mock code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"fibcpu_cross_check":true`) || !strings.Contains(out.String(), `"parity_ok":true`) {
		t.Errorf("expected cross check & parity true in JSON: %s", out.String())
	}
}

func TestVerifyErrorMappings(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	f10 := writeTestFIBC(t, tmpDir, "fib_10.fibc", 10, fibBigForVerifyTest(10))

	// Bit-flipped copy -> ExitVerifyFailed (3).
	raw, err := os.ReadFile(f10)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	raw[len(raw)-1] ^= 0x01
	corrupt := filepath.Join(tmpDir, "corrupt.fibc")
	if wErr := os.WriteFile(corrupt, raw, 0o600); wErr != nil {
		t.Fatalf("WriteFile corrupt: %v", wErr)
	}
	var out, errBuf bytes.Buffer
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: corrupt, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitVerifyFailed || out.Len() != 0 {
		t.Errorf("corrupt file got code=%d out=%q, want 3 empty stdout", code, out.String())
	}

	// Missing file and directory -> ExitUsage (2).
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: filepath.Join(tmpDir, "absent.fibc"), NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitUsage {
		t.Errorf("absent file got code=%d, want 2", code)
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: tmpDir, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitUsage {
		t.Errorf("directory path got code=%d, want 2", code)
	}

	// Unreadable file -> ExitUsage (2) on non-root POSIX.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		unreadable := filepath.Join(tmpDir, "unreadable.fibc")
		if wErr := os.WriteFile(unreadable, []byte("x"), 0o000); wErr == nil {
			t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })
			if code := verifyWithDeps(t.Context(), VerifyConfig{File: unreadable, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitUsage {
				t.Errorf("unreadable file got code=%d, want 2", code)
			}
		}
	}

	// --parity with N > 10^8 -> ExitUsage (2).
	depsBigN := defaultVerifyDeps()
	depsBigN.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		return fibc.Summary{N: 100_000_001}, false, nil
	}
	out.Reset()
	errBuf.Reset()
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsBigN); code != ExitUsage || out.Len() != 0 {
		t.Errorf("--parity N>10^8 got code=%d out=%q, want 2 empty stdout", code, out.String())
	}

	// Read I/O error -> ExitInfra (4).
	depsIO := defaultVerifyDeps()
	depsIO.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		return fibc.Summary{}, false, fibc.ErrReadIO
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsIO); code != ExitInfra {
		t.Errorf("ErrReadIO got code=%d, want 4", code)
	}

	// Missing zstd tool -> ExitInfra (4).
	depsNoZstd := defaultVerifyDeps()
	depsNoZstd.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		return fibc.Summary{}, true, fibc.ErrZstdUnavailable
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsNoZstd); code != ExitInfra {
		t.Errorf("ErrZstdUnavailable got code=%d, want 4", code)
	}

	// Missing FibCPU without --no-fibcpu -> ExitInfra (4) mentioning --fibcpu-bin and --no-fibcpu.
	depsNoFibCPU := defaultVerifyDeps()
	depsNoFibCPU.resolveFibCPU = func(string) (string, error) {
		return "", oracle.ErrFibCPUNotFound
	}
	errBuf.Reset()
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsNoFibCPU); code != ExitInfra {
		t.Errorf("missing FibCPU got code=%d, want 4", code)
	}

	// FibCPU mod10e18 mismatch -> ExitVerifyFailed (3).
	depsModMismatch := defaultVerifyDeps()
	depsModMismatch.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsModMismatch.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "999999999999999999", nil }
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsModMismatch); code != ExitVerifyFailed {
		t.Errorf("FibCPU mod mismatch got code=%d, want 3", code)
	}

	// FibCPU SHA-256 parity mismatch -> ExitVerifyFailed (3).
	depsSHAMismatch := defaultVerifyDeps()
	depsSHAMismatch.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsSHAMismatch.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "000000000000000055", nil }
	depsSHAMismatch.computeFull = func(context.Context, string, uint64) (*big.Int, error) { return big.NewInt(56), nil }
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsSHAMismatch); code != ExitVerifyFailed {
		t.Errorf("FibCPU SHA mismatch got code=%d, want 3", code)
	}

	// Broken stdout writer -> ExitInfra (4).
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibCPU: true, Quiet: true}, IO{Out: brokenWriter{}, Err: &errBuf}, defaultVerifyDeps()); code != ExitInfra {
		t.Errorf("broken stdout got code=%d, want 4", code)
	}

	// Oracle bitlen mismatch & residue mismatch -> ExitVerifyFailed (3).
	depsBadSum := defaultVerifyDeps()
	depsBadSum.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		return fibc.Summary{N: 10, Bitlen: 7}, false, nil
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsBadSum); code != ExitVerifyFailed {
		t.Errorf("oracle bitlen mismatch got code=%d, want 3", code)
	}
	depsBadRes := defaultVerifyDeps()
	depsBadRes.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		return fibc.Summary{
			N:        10,
			Bitlen:   6,
			NumLimbs: 1,
			TopLimbs: []uint64{55},
			Mod10e18: "000000000000000055",
			Residues: make([]uint64, 8),
		}, false, nil
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsBadRes); code != ExitVerifyFailed {
		t.Errorf("oracle residue mismatch got code=%d, want 3", code)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func TestVerifyParityHeaderPreflight(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	// Exact 24-byte FIBC v1 header for n = 10^11 (bitlen = 69424191362), without 8.68 GiB body.
	rawHdr, err := fibc.EncodeHeader(100_000_000_000, 69_424_191_362)
	if err != nil {
		t.Fatalf("EncodeHeader: %v", err)
	}
	hdr100G := filepath.Join(tmpDir, "hdr_100g.fibc")
	if wErr := os.WriteFile(hdr100G, rawHdr[:], 0o600); wErr != nil {
		t.Fatalf("WriteFile hdr100G: %v", wErr)
	}

	// --parity MUST fail fast from the 24-byte header in ExitUsage (2) without calling analyzeFn.
	analyzeCalled := false
	depsNoStream := defaultVerifyDeps()
	depsNoStream.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		analyzeCalled = true
		return fibc.Summary{}, false, nil
	}
	var out, errBuf bytes.Buffer
	code := verifyWithDeps(t.Context(), VerifyConfig{File: hdr100G, Parity: true}, IO{Out: &out, Err: &errBuf}, depsNoStream)
	if code != ExitUsage || out.Len() != 0 || analyzeCalled {
		t.Errorf("--parity on n=10^11 header got code=%d out=%q analyzeCalled=%v stderr=%q, want code=2 empty stdout analyzeCalled=false",
			code, out.String(), analyzeCalled, errBuf.String())
	}
	if !strings.HasPrefix(errBuf.String(), "fibgpu: --parity is only supported for n <= 100000000") {
		t.Errorf("unexpected stderr for --parity header preflight: %q", errBuf.String())
	}

	// Without --parity, the same truncated header-only file MUST still fail with ExitVerifyFailed (3).
	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: hdr100G, NoFibCPU: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps())
	if code != ExitVerifyFailed || out.Len() != 0 {
		t.Errorf("non-parity on truncated n=10^11 header got code=%d out=%q stderr=%q, want code=3 empty stdout",
			code, out.String(), errBuf.String())
	}

	// Invalid header (rule 3 violation: n > 0 with bitlen == 0) with --parity MUST still fail with ExitVerifyFailed (3).
	badHdr := rawHdr
	for i := 16; i < 24; i++ {
		badHdr[i] = 0
	}
	badHdrPath := filepath.Join(tmpDir, "bad_hdr_100g.fibc")
	if wErr := os.WriteFile(badHdrPath, badHdr[:], 0o600); wErr != nil {
		t.Fatalf("WriteFile badHdrPath: %v", wErr)
	}
	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: badHdrPath, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps())
	if code != ExitVerifyFailed || out.Len() != 0 {
		t.Errorf("--parity on invalid header got code=%d out=%q stderr=%q, want code=3 empty stdout",
			code, out.String(), errBuf.String())
	}

	// Short/empty files with --parity MUST still fail with ExitVerifyFailed (3).
	shortPath := filepath.Join(tmpDir, "short.fibc")
	if wErr := os.WriteFile(shortPath, []byte("FIBC"), 0o600); wErr != nil {
		t.Fatalf("WriteFile shortPath: %v", wErr)
	}
	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: shortPath, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps())
	if code != ExitVerifyFailed || out.Len() != 0 {
		t.Errorf("--parity on short file got code=%d out=%q stderr=%q, want code=3 empty stdout",
			code, out.String(), errBuf.String())
	}

	// Non-EOF I/O error during header preflight maps to ExitInfra (4).
	if _, ioCode, ioErr := preflightParityHeader(t.Context(), true, brokenReader{}); ioErr == nil || ioCode != ExitInfra {
		t.Errorf("preflightParityHeader brokenReader got code=%d err=%v, want ExitInfra", ioCode, ioErr)
	}

	// --parity on a zstd-wrapped stream with N > 10^8 MUST fail fast at the 24-byte header with ExitUsage (2) (GO-ANOM-09).
	fakeZstdBig := append([]byte{0x28, 0xB5, 0x2F, 0xFD, 0x00, 0x01}, rawHdr[:]...)
	zstPath := filepath.Join(tmpDir, "hdr_100g.fibc.zst")
	if wErr := os.WriteFile(zstPath, fakeZstdBig, 0o600); wErr != nil {
		t.Fatalf("WriteFile zstPath: %v", wErr)
	}
	fakeZstdBin := filepath.Join(tmpDir, "fake-zstd")
	if wErr := os.WriteFile(fakeZstdBin, []byte("stub"), 0o755); wErr != nil {
		t.Fatalf("WriteFile fakeZstdBin: %v", wErr)
	}
	depsZstdBig := defaultVerifyDeps()
	depsZstdBig.zstd = &fibc.ExternalZstdDecompressor{
		ZstdBin: fakeZstdBin,
		RunCmd: func(ctx context.Context, spec fibc.CmdSpec) (int, error) {
			if _, wErr := spec.Out.Write(rawHdr[:]); wErr != nil {
				return 1, wErr
			}
			<-ctx.Done()
			return 1, ctx.Err()
		},
	}
	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: zstPath, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsZstdBig)
	if code != ExitUsage || out.Len() != 0 {
		t.Fatalf("--parity on zstd n=10^11 got code=%d out=%q err=%q, want ExitUsage empty stdout", code, out.String(), errBuf.String())
	}

	// Verify speculative overlap of FibCPU crossCheck18 + computeFull with AnalyzeAuto (GO-PERF-08)
	// and nil context normalization (GO-ANOM-11).
	f10 := writeTestFIBC(t, tmpDir, "fib_10_overlap.fibc", 10, fibBigForVerifyTest(10))
	crossStarted := make(chan struct{})
	fullStarted := make(chan struct{})
	depsOverlap := defaultVerifyDeps()
	depsOverlap.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsOverlap.crossCheck18 = func(context.Context, string, uint64) (string, error) {
		close(crossStarted)
		return "000000000000000055", nil
	}
	depsOverlap.computeFull = func(context.Context, string, uint64) (*big.Int, error) {
		close(fullStarted)
		return fibBigForVerifyTest(10), nil
	}
	depsOverlap.analyze = func(ctx context.Context, r io.Reader, primes []uint64, dec fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		// Wait for both FibCPU calls to have started concurrently during analyze!
		<-crossStarted
		<-fullStarted
		return fibc.AnalyzeAuto(ctx, r, primes, dec)
	}
	var nilCtx context.Context
	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(nilCtx, VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsOverlap)
	if code != ExitOK {
		t.Fatalf("overlapped verify --parity got code=%d err=%q", code, errBuf.String())
	}

	// Verify crossCheck18 and computeFull error paths (non-canceled -> ExitInfra, canceled -> ExitTimeoutOrCanceled)
	// and non-speculative fallback when summary N differs from peeked header N.
	depsCrossErr := defaultVerifyDeps()
	depsCrossErr.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsCrossErr.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "", errors.New("fibcalc failed") }
	if code = verifyWithDeps(t.Context(), VerifyConfig{File: f10, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsCrossErr); code != ExitInfra {
		t.Errorf("crossCheck18 error got code=%d, want ExitInfra", code)
	}

	depsFullErr := defaultVerifyDeps()
	depsFullErr.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsFullErr.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "000000000000000055", nil }
	depsFullErr.computeFull = func(context.Context, string, uint64) (*big.Int, error) { return nil, errors.New("oom") }
	if code = verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsFullErr); code != ExitInfra {
		t.Errorf("computeFull error got code=%d, want ExitInfra", code)
	}

	// Canceled during computeFull -> ExitTimeoutOrCanceled (5).
	cCtx, cCancel := context.WithCancel(t.Context())
	depsFullCancel := defaultVerifyDeps()
	depsFullCancel.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsFullCancel.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "000000000000000055", nil }
	depsFullCancel.computeFull = func(context.Context, string, uint64) (*big.Int, error) {
		cCancel()
		return nil, context.Canceled
	}
	if code = verifyWithDeps(cCtx, VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsFullCancel); code != ExitTimeoutOrCanceled {
		t.Errorf("computeFull cancel got code=%d, want ExitTimeoutOrCanceled", code)
	}

	// Non-speculative fallback when file is zstd-wrapped (no raw FIBC header peek).
	f10Bytes, rErr := os.ReadFile(f10)
	if rErr != nil {
		t.Fatalf("read f10: %v", rErr)
	}
	zstF10Path := filepath.Join(tmpDir, "f10.fibc.zst")
	if wErr := os.WriteFile(zstF10Path, append([]byte{0x28, 0xB5, 0x2F, 0xFD, 0x00, 0x01}, f10Bytes...), 0o600); wErr != nil {
		t.Fatalf("write zstF10Path: %v", wErr)
	}
	depsZstdParity := defaultVerifyDeps()
	depsZstdParity.zstd = &fibc.ExternalZstdDecompressor{
		ZstdBin: fakeZstdBin,
		RunCmd: func(_ context.Context, spec fibc.CmdSpec) (int, error) {
			_, _ = io.Copy(io.Discard, spec.In)
			_, wErr := spec.Out.Write(f10Bytes)
			return 0, wErr
		},
	}
	depsZstdParity.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsZstdParity.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "000000000000000055", nil }
	depsZstdParity.computeFull = func(context.Context, string, uint64) (*big.Int, error) { return fibBigForVerifyTest(10), nil }
	if code = verifyWithDeps(t.Context(), VerifyConfig{File: zstF10Path, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsZstdParity); code != ExitOK {
		t.Fatalf("zstd verify --parity fallback got code=%d err=%q", code, errBuf.String())
	}

	// Early sibling cancellation in verify --parity (#24 review fix 1):
	// (a) crossCheck18 error cancels blocked computeFull immediately.
	fullCanceledOnErr := make(chan struct{})
	depsEarlyErr := defaultVerifyDeps()
	depsEarlyErr.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsEarlyErr.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "", errors.New("cross boom") }
	depsEarlyErr.computeFull = func(ctx context.Context, _ string, _ uint64) (*big.Int, error) {
		<-ctx.Done()
		close(fullCanceledOnErr)
		return nil, ctx.Err()
	}
	if code = verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsEarlyErr); code != ExitInfra {
		t.Fatalf("early crossCheck18 error got code=%d, want ExitInfra", code)
	}
	<-fullCanceledOnErr

	// (b) crossCheck18 mod10e18 mismatch cancels blocked computeFull immediately.
	fullCanceledOnMismatch := make(chan struct{})
	depsEarlyMismatch := defaultVerifyDeps()
	depsEarlyMismatch.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsEarlyMismatch.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "999999999999999999", nil }
	depsEarlyMismatch.computeFull = func(ctx context.Context, _ string, _ uint64) (*big.Int, error) {
		<-ctx.Done()
		close(fullCanceledOnMismatch)
		return nil, ctx.Err()
	}
	if code = verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsEarlyMismatch); code != ExitVerifyFailed {
		t.Fatalf("early crossCheck18 mismatch got code=%d, want ExitVerifyFailed", code)
	}
	<-fullCanceledOnMismatch

	// (c) computeFull error cancels blocked crossCheck18 immediately and surfaces computeFull's root error.
	crossCanceledOnFullErr := make(chan struct{})
	depsEarlyFullErr := defaultVerifyDeps()
	depsEarlyFullErr.resolveFibCPU = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsEarlyFullErr.crossCheck18 = func(ctx context.Context, _ string, _ uint64) (string, error) {
		<-ctx.Done()
		close(crossCanceledOnFullErr)
		return "", ctx.Err()
	}
	depsEarlyFullErr.computeFull = func(context.Context, string, uint64) (*big.Int, error) {
		return nil, errors.New("full oom root cause")
	}
	errBuf.Reset()
	if code = verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsEarlyFullErr); code != ExitInfra || !strings.Contains(errBuf.String(), "full oom root cause") {
		t.Fatalf("early computeFull error got code=%d err=%q, want ExitInfra with root cause", code, errBuf.String())
	}
	<-crossCanceledOnFullErr
}

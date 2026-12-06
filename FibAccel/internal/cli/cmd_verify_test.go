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

	"github.com/agbruneau/Fibonacci/FibAccel/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibAccel/internal/oracle"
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

	// Valid --no-fibgo human + JSON output.
	var out, errBuf bytes.Buffer
	code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps())
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("verify f10 no-fibgo code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "verified=true\n") || !strings.Contains(out.String(), "fibgo_cross_check=null\n") || !strings.Contains(out.String(), "parity_ok=null\n") {
		t.Errorf("unexpected human verify output:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: f94, NoFibGo: true, JSON: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps())
	if code != ExitOK || !strings.Contains(errBuf.String(), "[fibaccel] verifying ") {
		t.Fatalf("verify f94 JSON code=%d err=%q", code, errBuf.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid verify JSON: %v", err)
	}
	if decoded["schema_version"] != float64(1) || decoded["verified"] != true || decoded["challenge_primes_count"] != float64(8) {
		t.Errorf("unexpected decoded verify JSON: %v", decoded)
	}

	// Valid --parity with mocked FibGo.
	depsOK := defaultVerifyDeps()
	depsOK.resolveFibGo = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsOK.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "000000000000000055", nil }
	depsOK.computeFull = func(context.Context, string, uint64) (*big.Int, error) { return fibBigForVerifyTest(10), nil }

	out.Reset()
	errBuf.Reset()
	code = verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, JSON: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsOK)
	if code != ExitOK {
		t.Fatalf("verify --parity mock code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"fibgo_cross_check":true`) || !strings.Contains(out.String(), `"parity_ok":true`) {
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
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: corrupt, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitVerifyFailed || out.Len() != 0 {
		t.Errorf("corrupt file got code=%d out=%q, want 3 empty stdout", code, out.String())
	}

	// Missing file and directory -> ExitUsage (2).
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: filepath.Join(tmpDir, "absent.fibc"), NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitUsage {
		t.Errorf("absent file got code=%d, want 2", code)
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: tmpDir, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitUsage {
		t.Errorf("directory path got code=%d, want 2", code)
	}

	// Unreadable file -> ExitUsage (2) on non-root POSIX.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		unreadable := filepath.Join(tmpDir, "unreadable.fibc")
		if wErr := os.WriteFile(unreadable, []byte("x"), 0o000); wErr == nil {
			t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })
			if code := verifyWithDeps(t.Context(), VerifyConfig{File: unreadable, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, defaultVerifyDeps()); code != ExitUsage {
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
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsIO); code != ExitInfra {
		t.Errorf("ErrReadIO got code=%d, want 4", code)
	}

	// Missing zstd tool -> ExitInfra (4).
	depsNoZstd := defaultVerifyDeps()
	depsNoZstd.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		return fibc.Summary{}, true, fibc.ErrZstdUnavailable
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsNoZstd); code != ExitInfra {
		t.Errorf("ErrZstdUnavailable got code=%d, want 4", code)
	}

	// Missing FibGo without --no-fibgo -> ExitInfra (4) mentioning --fibgo-bin and --no-fibgo.
	depsNoFibGo := defaultVerifyDeps()
	depsNoFibGo.resolveFibGo = func(string) (string, error) {
		return "", oracle.ErrFibGoNotFound
	}
	errBuf.Reset()
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsNoFibGo); code != ExitInfra {
		t.Errorf("missing FibGo got code=%d, want 4", code)
	}

	// FibGo mod10e18 mismatch -> ExitVerifyFailed (3).
	depsModMismatch := defaultVerifyDeps()
	depsModMismatch.resolveFibGo = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsModMismatch.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "999999999999999999", nil }
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsModMismatch); code != ExitVerifyFailed {
		t.Errorf("FibGo mod mismatch got code=%d, want 3", code)
	}

	// FibGo SHA-256 parity mismatch -> ExitVerifyFailed (3).
	depsSHAMismatch := defaultVerifyDeps()
	depsSHAMismatch.resolveFibGo = func(string) (string, error) { return "/mock/fibcalc", nil }
	depsSHAMismatch.crossCheck18 = func(context.Context, string, uint64) (string, error) { return "000000000000000055", nil }
	depsSHAMismatch.computeFull = func(context.Context, string, uint64) (*big.Int, error) { return big.NewInt(56), nil }
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, Parity: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsSHAMismatch); code != ExitVerifyFailed {
		t.Errorf("FibGo SHA mismatch got code=%d, want 3", code)
	}

	// Broken stdout writer -> ExitInfra (4).
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibGo: true, Quiet: true}, IO{Out: brokenWriter{}, Err: &errBuf}, defaultVerifyDeps()); code != ExitInfra {
		t.Errorf("broken stdout got code=%d, want 4", code)
	}

	// Oracle bitlen mismatch & residue mismatch -> ExitVerifyFailed (3).
	depsBadSum := defaultVerifyDeps()
	depsBadSum.analyze = func(context.Context, io.Reader, []uint64, fibc.ZstdDecompressor) (fibc.Summary, bool, error) {
		return fibc.Summary{N: 10, Bitlen: 7}, false, nil
	}
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsBadSum); code != ExitVerifyFailed {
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
	if code := verifyWithDeps(t.Context(), VerifyConfig{File: f10, NoFibGo: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, depsBadRes); code != ExitVerifyFailed {
		t.Errorf("oracle residue mismatch got code=%d, want 3", code)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

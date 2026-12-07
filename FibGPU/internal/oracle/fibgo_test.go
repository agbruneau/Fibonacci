package oracle_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

type fakeFibGoRunner struct {
	wantArgs []string
	stdout   string
	stderr   string
	err      error
}

func (f *fakeFibGoRunner) Run(_ context.Context, _ string, args ...string) (stdout, stderr string, err error) {
	if f.wantArgs != nil && !slices.Equal(args, f.wantArgs) {
		return "", "", errors.New("unexpected flags: " + strings.Join(args, " "))
	}
	return f.stdout, f.stderr, f.err
}

func TestResolveFibGoBinAndAdapter(t *testing.T) {
	t.Parallel()

	// Test binaries do not live in build/, so auto-resolution must return ErrFibGoNotFound
	// with guidance naming --fibgo-bin and --no-fibgo.
	_, err := oracle.ResolveFibGoBin("")
	if !errors.Is(err, oracle.ErrFibGoNotFound) {
		t.Fatalf("ResolveFibGoBin(\"\") = %v, want ErrFibGoNotFound", err)
	}
	if !strings.Contains(err.Error(), "--fibgo-bin") || !strings.Contains(err.Error(), "--no-fibgo") {
		t.Errorf("error missing --fibgo-bin/--no-fibgo guidance: %v", err)
	}

	if _, mErr := oracle.ResolveFibGoBin(filepath.Join(t.TempDir(), "missing")); !errors.Is(mErr, oracle.ErrFibGoNotFound) {
		t.Errorf("missing explicit bin got %v, want ErrFibGoNotFound", mErr)
	}

	fakeBin := filepath.Join(t.TempDir(), "fibcalc")
	if wErr := os.WriteFile(fakeBin, []byte("bin"), 0o600); wErr != nil {
		t.Fatalf("write fakeBin: %v", wErr)
	}
	resolved, rErr := oracle.ResolveFibGoBin(fakeBin)
	if rErr != nil || resolved != fakeBin {
		t.Fatalf("ResolveFibGoBin(valid) = (%q, %v)", resolved, rErr)
	}

	adapter := oracle.FibGoAdapter{
		Runner: &fakeFibGoRunner{
			wantArgs: []string{"-n", "10", "-last-digits", "18", "-q", "-machine"},
			stdout:   "000000000000000055\n",
		},
	}
	digits, dErr := adapter.CrossCheckLastDigits18(t.Context(), fakeBin, 10)
	if dErr != nil || digits != "000000000000000055" {
		t.Fatalf("CrossCheckLastDigits18 = (%q, %v)", digits, dErr)
	}

	badOutAdapter := oracle.FibGoAdapter{
		Runner: &fakeFibGoRunner{stdout: "55\n"},
	}
	if _, bErr := badOutAdapter.CrossCheckLastDigits18(t.Context(), fakeBin, 10); !errors.Is(bErr, oracle.ErrFibGoFailed) {
		t.Errorf("malformed last-digits got %v, want ErrFibGoFailed", bErr)
	}

	fullAdapter := oracle.FibGoAdapter{
		Runner: &fakeFibGoRunner{
			wantArgs: []string{"-n", "10", "-algo", "fast", "-q", "-machine"},
			stdout:   "55\n",
		},
	}
	fullVal, fErr := fullAdapter.ComputeFullBigInt(t.Context(), fakeBin, 10)
	if fErr != nil || fullVal.Int64() != 55 {
		t.Fatalf("ComputeFullBigInt = (%v, %v)", fullVal, fErr)
	}
}

func TestFibGoLiveReadOnlyVerification(t *testing.T) {
	t.Parallel()

	fibGoDir, err := filepath.Abs(filepath.Join("..", "..", "..", "FibGo"))
	if err != nil {
		t.Fatalf("abs FibGo path: %v", err)
	}
	if _, sErr := os.Stat(filepath.Join(fibGoDir, "go.mod")); sErr != nil {
		t.Skip("FibGo sibling directory not available")
	}

	binName := "fibcalc"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	tmpBin := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.CommandContext(t.Context(), "go", "build", "-C", fibGoDir, "-o", tmpBin, "./cmd/fibcalc")
	if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
		t.Fatalf("build read-only fibcalc into temp dir failed: %v\n%s", bErr, string(out))
	}

	adapter := oracle.FibGoAdapter{}
	for _, tc := range []struct {
		n    uint64
		want string
	}{
		{0, "000000000000000000"},
		{10, "000000000000000055"},
		{100_000_000_000, "037656499560546875"},
	} {
		got, cErr := adapter.CrossCheckLastDigits18(t.Context(), tmpBin, tc.n)
		if cErr != nil || got != tc.want {
			t.Errorf("live fibcalc n=%d = (%q, %v), want %q", tc.n, got, cErr, tc.want)
		}
	}

	v, fErr := adapter.ComputeFullBigInt(t.Context(), tmpBin, 94)
	if fErr != nil || v.String() != "19740274219868223167" {
		t.Errorf("live fibcalc full n=94 = (%v, %v)", v, fErr)
	}
}

func TestFibGoLayoutAndErrors(t *testing.T) {
	t.Parallel()

	mono := t.TempDir()
	buildDir := filepath.Join(mono, "FibGPU", "build")
	fibGoDir := filepath.Join(mono, "FibGo")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("mkdir buildDir: %v", err)
	}
	if err := os.MkdirAll(fibGoDir, 0o755); err != nil {
		t.Fatalf("mkdir fibGoDir: %v", err)
	}
	exePath := filepath.Join(buildDir, "fibgpu")
	if err := os.WriteFile(exePath, []byte("exe"), 0o600); err != nil {
		t.Fatalf("write exe: %v", err)
	}
	binName := "fibcalc"
	if filepath.Separator == '\\' {
		binName += ".exe"
	}
	wantCalc := filepath.Join(fibGoDir, binName)
	if err := os.WriteFile(wantCalc, []byte("calc"), 0o600); err != nil {
		t.Fatalf("write fibcalc: %v", err)
	}

	got, err := oracle.ResolveFibGoBinFromExe(exePath)
	if err != nil || got != wantCalc {
		t.Fatalf("ResolveFibGoBinFromExe(%q) = (%q, %v), want %q", exePath, got, err, wantCalc)
	}
	if _, eErr := oracle.ResolveFibGoBinFromExe(""); !errors.Is(eErr, oracle.ErrFibGoNotFound) {
		t.Errorf("ResolveFibGoBinFromExe(\"\") got %v", eErr)
	}

	a := oracle.FibGoAdapter{Runner: &fakeFibGoRunner{err: errors.New("exit 1")}}
	if _, cErr := a.CrossCheckLastDigits18(t.Context(), "", 10); !errors.Is(cErr, oracle.ErrFibGoNotFound) {
		t.Errorf("empty bin CrossCheck got %v", cErr)
	}
	if _, cErr := a.CrossCheckLastDigits18(t.Context(), wantCalc, 10); !errors.Is(cErr, oracle.ErrFibGoFailed) {
		t.Errorf("failing runner CrossCheck got %v", cErr)
	}
	if _, fErr := a.ComputeFullBigInt(t.Context(), "", 10); !errors.Is(fErr, oracle.ErrFibGoNotFound) {
		t.Errorf("empty bin ComputeFull got %v", fErr)
	}
	if _, fErr := a.ComputeFullBigInt(t.Context(), wantCalc, 10); !errors.Is(fErr, oracle.ErrFibGoFailed) {
		t.Errorf("failing runner ComputeFull got %v", fErr)
	}

	badDec := oracle.FibGoAdapter{Runner: &fakeFibGoRunner{stdout: "not_digits\n"}}
	if _, fErr := badDec.ComputeFullBigInt(t.Context(), wantCalc, 10); !errors.Is(fErr, oracle.ErrFibGoFailed) {
		t.Errorf("malformed decimal ComputeFull got %v", fErr)
	}
}

func TestComputeFullBigIntLargeDecimal(t *testing.T) {
	t.Parallel()

	largeDec := "1" + strings.Repeat("234567890", 1200)
	adapter := oracle.FibGoAdapter{
		Runner: &fakeFibGoRunner{stdout: largeDec + "\n"},
	}
	got, err := adapter.ComputeFullBigInt(t.Context(), "fake", 10)
	if err != nil {
		t.Fatalf("ComputeFullBigInt(large) failed: %v", err)
	}
	if got.String() != largeDec {
		t.Fatalf("round-trip mismatch: got len %d, want len %d", len(got.String()), len(largeDec))
	}
}

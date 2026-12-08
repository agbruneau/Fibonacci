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

type fakeFibCPURunner struct {
	wantArgs []string
	stdout   string
	stderr   string
	err      error
}

func (f *fakeFibCPURunner) Run(_ context.Context, _ string, args ...string) (stdout, stderr string, err error) {
	if f.wantArgs != nil && !slices.Equal(args, f.wantArgs) {
		return "", "", errors.New("unexpected flags: " + strings.Join(args, " "))
	}
	return f.stdout, f.stderr, f.err
}

func TestResolveFibCPUBinAndAdapter(t *testing.T) {
	t.Parallel()

	// Test binaries do not live in build/, so auto-resolution must return ErrFibCPUNotFound
	// with guidance naming --fibcpu-bin and --no-fibcpu.
	_, err := oracle.ResolveFibCPUBin("")
	if !errors.Is(err, oracle.ErrFibCPUNotFound) {
		t.Fatalf("ResolveFibCPUBin(\"\") = %v, want ErrFibCPUNotFound", err)
	}
	if !strings.Contains(err.Error(), "--fibcpu-bin") || !strings.Contains(err.Error(), "--no-fibcpu") {
		t.Errorf("error missing --fibcpu-bin/--no-fibcpu guidance: %v", err)
	}

	if _, mErr := oracle.ResolveFibCPUBin(filepath.Join(t.TempDir(), "missing")); !errors.Is(mErr, oracle.ErrFibCPUNotFound) {
		t.Errorf("missing explicit bin got %v, want ErrFibCPUNotFound", mErr)
	}

	fakeBin := filepath.Join(t.TempDir(), "fibcalc")
	if wErr := os.WriteFile(fakeBin, []byte("bin"), 0o600); wErr != nil {
		t.Fatalf("write fakeBin: %v", wErr)
	}
	resolved, rErr := oracle.ResolveFibCPUBin(fakeBin)
	if rErr != nil || resolved != fakeBin {
		t.Fatalf("ResolveFibCPUBin(valid) = (%q, %v)", resolved, rErr)
	}

	adapter := oracle.FibCPUAdapter{
		Runner: &fakeFibCPURunner{
			wantArgs: []string{"-n", "10", "-last-digits", "18", "-q", "-machine"},
			stdout:   "000000000000000055\n",
		},
	}
	digits, dErr := adapter.CrossCheckLastDigits18(t.Context(), fakeBin, 10)
	if dErr != nil || digits != "000000000000000055" {
		t.Fatalf("CrossCheckLastDigits18 = (%q, %v)", digits, dErr)
	}

	badOutAdapter := oracle.FibCPUAdapter{
		Runner: &fakeFibCPURunner{stdout: "55\n"},
	}
	if _, bErr := badOutAdapter.CrossCheckLastDigits18(t.Context(), fakeBin, 10); !errors.Is(bErr, oracle.ErrFibCPUFailed) {
		t.Errorf("malformed last-digits got %v, want ErrFibCPUFailed", bErr)
	}

	fullAdapter := oracle.FibCPUAdapter{
		Runner: &fakeFibCPURunner{
			wantArgs: []string{"-n", "10", "-algo", "fast", "-q", "-machine"},
			stdout:   "55\n",
		},
	}
	fullVal, fErr := fullAdapter.ComputeFullBigInt(t.Context(), fakeBin, 10)
	if fErr != nil || fullVal.Int64() != 55 {
		t.Fatalf("ComputeFullBigInt = (%v, %v)", fullVal, fErr)
	}
}

func TestFibCPULiveReadOnlyVerification(t *testing.T) {
	t.Parallel()

	fibCPUDir, err := filepath.Abs(filepath.Join("..", "..", "..", "FibCPU"))
	if err != nil {
		t.Fatalf("abs FibCPU path: %v", err)
	}
	if _, sErr := os.Stat(filepath.Join(fibCPUDir, "go.mod")); sErr != nil {
		t.Skip("FibCPU sibling directory not available")
	}

	binName := "fibcalc"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	tmpBin := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.CommandContext(t.Context(), "go", "build", "-C", fibCPUDir, "-o", tmpBin, "./cmd/fibcalc")
	if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
		t.Fatalf("build read-only fibcalc into temp dir failed: %v\n%s", bErr, string(out))
	}

	adapter := oracle.FibCPUAdapter{}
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

func TestFibCPULayoutAndErrors(t *testing.T) {
	t.Parallel()

	mono := t.TempDir()
	buildDir := filepath.Join(mono, "FibGPU", "build")
	fibCPUDir := filepath.Join(mono, "FibCPU")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("mkdir buildDir: %v", err)
	}
	if err := os.MkdirAll(fibCPUDir, 0o755); err != nil {
		t.Fatalf("mkdir fibCPUDir: %v", err)
	}
	exePath := filepath.Join(buildDir, "fibgpu")
	if err := os.WriteFile(exePath, []byte("exe"), 0o600); err != nil {
		t.Fatalf("write exe: %v", err)
	}
	binName := "fibcalc"
	if filepath.Separator == '\\' {
		binName += ".exe"
	}
	wantCalc := filepath.Join(fibCPUDir, binName)
	if err := os.WriteFile(wantCalc, []byte("calc"), 0o600); err != nil {
		t.Fatalf("write fibcalc: %v", err)
	}

	got, err := oracle.ResolveFibCPUBinFromExe(exePath)
	if err != nil || got != wantCalc {
		t.Fatalf("ResolveFibCPUBinFromExe(%q) = (%q, %v), want %q", exePath, got, err, wantCalc)
	}
	if _, eErr := oracle.ResolveFibCPUBinFromExe(""); !errors.Is(eErr, oracle.ErrFibCPUNotFound) {
		t.Errorf("ResolveFibCPUBinFromExe(\"\") got %v", eErr)
	}

	a := oracle.FibCPUAdapter{Runner: &fakeFibCPURunner{err: errors.New("exit 1")}}
	if _, cErr := a.CrossCheckLastDigits18(t.Context(), "", 10); !errors.Is(cErr, oracle.ErrFibCPUNotFound) {
		t.Errorf("empty bin CrossCheck got %v", cErr)
	}
	if _, cErr := a.CrossCheckLastDigits18(t.Context(), wantCalc, 10); !errors.Is(cErr, oracle.ErrFibCPUFailed) {
		t.Errorf("failing runner CrossCheck got %v", cErr)
	}
	if _, fErr := a.ComputeFullBigInt(t.Context(), "", 10); !errors.Is(fErr, oracle.ErrFibCPUNotFound) {
		t.Errorf("empty bin ComputeFull got %v", fErr)
	}
	if _, fErr := a.ComputeFullBigInt(t.Context(), wantCalc, 10); !errors.Is(fErr, oracle.ErrFibCPUFailed) {
		t.Errorf("failing runner ComputeFull got %v", fErr)
	}

	badDec := oracle.FibCPUAdapter{Runner: &fakeFibCPURunner{stdout: "not_digits\n"}}
	if _, fErr := badDec.ComputeFullBigInt(t.Context(), wantCalc, 10); !errors.Is(fErr, oracle.ErrFibCPUFailed) {
		t.Errorf("malformed decimal ComputeFull got %v", fErr)
	}
}

func TestComputeFullBigIntLargeDecimal(t *testing.T) {
	t.Parallel()

	largeDec := "1" + strings.Repeat("234567890", 1200)
	adapter := oracle.FibCPUAdapter{
		Runner: &fakeFibCPURunner{stdout: largeDec + "\n"},
	}
	got, err := adapter.ComputeFullBigInt(t.Context(), "fake", 10)
	if err != nil {
		t.Fatalf("ComputeFullBigInt(large) failed: %v", err)
	}
	if got.String() != largeDec {
		t.Fatalf("round-trip mismatch: got len %d, want len %d", len(got.String()), len(largeDec))
	}
}

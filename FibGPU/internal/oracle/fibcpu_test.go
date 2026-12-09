package oracle_test

import (
	"bytes"
	"context"
	"encoding/binary"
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
	stdout   []byte
	stderr   string
	err      error
}

func (f *fakeFibCPURunner) Run(_ context.Context, _ string, args ...string) (stdout []byte, stderr string, err error) {
	if f.wantArgs != nil && !slices.Equal(args, f.wantArgs) {
		return nil, "", errors.New("unexpected flags: " + strings.Join(args, " "))
	}
	return f.stdout, f.stderr, f.err
}

func makeRawFIBC(n, bitlen uint64, limbs ...uint64) []byte {
	var buf bytes.Buffer
	var hdr [24]byte
	copy(hdr[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	buf.Write(hdr[:])
	for _, l := range limbs {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], l)
		buf.Write(b[:])
	}
	return buf.Bytes()
}

func TestResolveFibCPUBinAndAdapter(t *testing.T) {
	t.Parallel()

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

	// Valid FIBC v1 frame for F(10) = 55.
	adapter10 := oracle.FibCPUAdapter{
		Runner: &fakeFibCPURunner{
			wantArgs: []string{"-n", "10", "-algo", "fast", "-format", "bin", "-q"},
			stdout:   makeRawFIBC(10, 6, 55),
		},
	}
	sha10, err10 := adapter10.ComputeFIBCSHA256(t.Context(), fakeBin, 10)
	if err10 != nil || sha10 != "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b" {
		t.Fatalf("ComputeFIBCSHA256(10) = (%q, %v)", sha10, err10)
	}

	// Valid FIBC v1 frame for F(0) = 0.
	adapter0 := oracle.FibCPUAdapter{
		Runner: &fakeFibCPURunner{
			wantArgs: []string{"-n", "0", "-algo", "fast", "-format", "bin", "-q"},
			stdout:   makeRawFIBC(0, 0),
		},
	}
	sha0, err0 := adapter0.ComputeFIBCSHA256(t.Context(), fakeBin, 0)
	if err0 != nil || sha0 != "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a" {
		t.Fatalf("ComputeFIBCSHA256(0) = (%q, %v)", sha0, err0)
	}
}

func TestFibCPULayoutAndValidationErrors(t *testing.T) {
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
	if _, cErr := a.ComputeFIBCSHA256(t.Context(), "", 10); !errors.Is(cErr, oracle.ErrFibCPUNotFound) {
		t.Errorf("empty bin ComputeFIBCSHA256 got %v", cErr)
	}
	if _, cErr := a.ComputeFIBCSHA256(t.Context(), wantCalc, 10); !errors.Is(cErr, oracle.ErrFibCPUFailed) {
		t.Errorf("failing runner ComputeFIBCSHA256 got %v", cErr)
	}

	// Malformed binary outputs must all map to ErrFibCPUFailed.
	badStreams := [][]byte{
		[]byte("short"),
		append([]byte("NOPE"), make([]byte, 20)...),
		func() []byte {
			b := makeRawFIBC(10, 6, 55)
			b[4] = 2 // bad version
			return b
		}(),
		makeRawFIBC(11, 6, 55),             // wrong N
		makeRawFIBC(10, 0),                 // bitlen==0 for n!=0
		makeRawFIBC(10, 6),                 // truncated payload
		makeRawFIBC(10, 6, 0),              // leading zero limb
		makeRawFIBC(10, 6, 64),             // bitlen mismatch
		append(makeRawFIBC(10, 6, 55), 99), // trailing byte
	}
	for i, bad := range badStreams {
		badAdapter := oracle.FibCPUAdapter{Runner: &fakeFibCPURunner{stdout: bad}}
		if _, bErr := badAdapter.ComputeFIBCSHA256(t.Context(), wantCalc, 10); !errors.Is(bErr, oracle.ErrFibCPUFailed) {
			t.Errorf("badStreams[%d] got %v, want ErrFibCPUFailed", i, bErr)
		}
	}

	// Nil context and canceled context handling.
	var nilCtx context.Context
	okAdapter := oracle.FibCPUAdapter{Runner: &fakeFibCPURunner{stdout: makeRawFIBC(10, 6, 55)}}
	if sha, nErr := okAdapter.ComputeFIBCSHA256(nilCtx, wantCalc, 10); nErr != nil || len(sha) != 64 {
		t.Fatalf("ComputeFIBCSHA256(nilCtx) = (%q, %v)", sha, nErr)
	}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, cErr := okAdapter.ComputeFIBCSHA256(canceledCtx, wantCalc, 10); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("ComputeFIBCSHA256(canceled) = %v, want context.Canceled", cErr)
	}
}

func TestStreamFibCalcFIBCEndToEnd(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "fake_fibcalc.go")
	const src = `package main
import (
	"encoding/binary"
	"os"
)
func main() {
	for i := 1; i < len(os.Args)-1; i++ {
		if os.Args[i] == "-n" && os.Args[i+1] == "999" {
			_, _ = os.Stderr.WriteString("simulated fibcalc failure\n")
			os.Exit(1)
		}
	}
	var hdr [32]byte
	copy(hdr[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint64(hdr[8:16], 10)
	binary.LittleEndian.PutUint64(hdr[16:24], 6)
	binary.LittleEndian.PutUint64(hdr[24:32], 55)
	_, _ = os.Stdout.Write(hdr[:])
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("write fake_fibcalc.go: %v", err)
	}
	binPath := filepath.Join(tmpDir, "fake_fibcalc")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, srcPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake_fibcalc: %v\n%s", err, string(out))
	}

	var defaultAdapter oracle.FibCPUAdapter
	sha, err := defaultAdapter.ComputeFIBCSHA256(t.Context(), binPath, 10)
	if err != nil || sha != "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b" {
		t.Fatalf("streamFibCalcFIBC(10) = (%q, %v)", sha, err)
	}
	if _, err := defaultAdapter.ComputeFIBCSHA256(t.Context(), binPath, 999); !errors.Is(err, oracle.ErrFibCPUFailed) {
		t.Errorf("streamFibCalcFIBC(999) got %v, want ErrFibCPUFailed", err)
	}
}

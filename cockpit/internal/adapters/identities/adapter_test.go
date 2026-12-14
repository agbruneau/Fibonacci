package identities

import (
	"bytes"
	"context"
	"io"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func fibBig(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a := big.NewInt(0)
	b := big.NewInt(1)
	c := new(big.Int)
	d := new(big.Int)
	t := new(big.Int)
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		t.Lsh(b, 1)
		t.Sub(t, a)
		c.Mul(a, t)
		a.Mul(a, a)
		b.Mul(b, b)
		d.Add(a, b)
		if (n>>uint(i))&1 != 0 {
			a.Set(d)
			b.Add(c, d)
		} else {
			a.Set(c)
			b.Set(d)
		}
	}
	return a
}

// fastDoublingMod2Pow64 computes F(n) mod 2^64 in O(log n) using wrapping uint64 arithmetic.
func fastDoublingMod2Pow64(n uint64) uint64 {
	a, b := uint64(0), uint64(1)
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		c := a * (2*b - a)
		d := a*a + b*b
		if (n>>uint(i))&1 != 0 {
			a, b = d, c+d
		} else {
			a, b = c, d
		}
	}
	return a
}

func TestIdentitiesExactBigIntAndModularO1(t *testing.T) {
	t.Parallel()

	// 1. Exact *big.Int mode (bitlen <= 65536) across all 5 identities.
	exactFetcher := func(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error) {
		if !exactMode {
			t.Errorf("expected exactMode=true for small n=%d", n)
		}
		var buf bytes.Buffer
		if err := fibc.EncodeFrame(&buf, n, fibBig(n)); err != nil {
			return TermData{}, err
		}
		return decodeTermFromReader(bytes.NewReader(buf.Bytes()), target, true)
	}

	adpExact := NewAdapterWithFetcher(nil, nil, exactFetcher)
	targets := []runner.TargetID{runner.FibCPUFast, runner.PolyGo, runner.FibGPUFlint}

	for _, tc := range []struct {
		id   string
		n    string
		mult uint64
	}{
		{IdentityRecurrence, "100", 0},
		{IdentityCassini, "100", 0},
		{IdentityCassini, "101", 0},
		{IdentityDoublingEven, "250", 0},
		{IdentityDoublingOdd, "250", 0},
		{IdentityDivisibility, "37", 5},
	} {
		t.Run("exact_"+tc.id+"_"+tc.n, func(t *testing.T) {
			res, err := adpExact.Check(t.Context(), "job-exact", IdentityRequest{
				Identity:   tc.id,
				N:          tc.n,
				Multiplier: tc.mult,
				Targets:    targets,
			}, nil)
			if err != nil {
				t.Fatalf("Check(%s): %v", tc.id, err)
			}
			if res.Mode != ModeExactBigInt || !res.OK {
				t.Fatalf("Check(%s) got mode=%q ok=%v detail=%q", tc.id, res.Mode, res.OK, res.Detail)
			}
		})
	}

	// 2. Modular O(1) RAM mode (bitlen > 65536, e.g. n = 200_000 -> ~138 848 bits) across all 5 identities.
	modularFetcher := func(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error) {
		if exactMode {
			t.Errorf("expected exactMode=false for large n=%d", n)
		}
		minB, _ := fibc.ExpectedBitlenBounds(n)
		residues := make([]uint64, len(fibc.DefaultPrimes))
		for i, p := range fibc.DefaultPrimes {
			residues[i] = fibc.FastDoublingModUint64(n, p)
		}
		return TermData{
			N:        n,
			TargetID: target,
			Summary: fibc.FrameSummary{
				N:        n,
				Bitlen:   minB,
				Low64:    fastDoublingMod2Pow64(n),
				Residues: residues,
			},
		}, nil
	}

	adpMod := NewAdapterWithFetcher(nil, nil, modularFetcher)
	for _, tc := range []struct {
		id   string
		n    string
		mult uint64
	}{
		{IdentityRecurrence, "200000", 0},
		{IdentityCassini, "200000", 0},
		{IdentityCassini, "200001", 0},
		{IdentityDoublingEven, "200000", 0},
		{IdentityDoublingOdd, "200000", 0},
		{IdentityDivisibility, "200000", 3},
	} {
		t.Run("modular_"+tc.id+"_"+tc.n, func(t *testing.T) {
			res, err := adpMod.Check(t.Context(), "job-mod", IdentityRequest{
				Identity:   tc.id,
				N:          tc.n,
				Multiplier: tc.mult,
				Targets:    targets,
			}, nil)
			if err != nil {
				t.Fatalf("Check(%s): %v", tc.id, err)
			}
			if res.Mode != ModeModularO1 || !res.OK {
				t.Fatalf("Check(%s) got mode=%q ok=%v detail=%q", tc.id, res.Mode, res.OK, res.Detail)
			}
		})
	}

	// 3. Corrupted modular residue must report OK=false.
	corruptFetcher := func(ctx context.Context, target runner.TargetID, n uint64, exactMode bool) (TermData, error) {
		td, err := modularFetcher(ctx, target, n, exactMode)
		if err == nil && n == 200001 {
			td.Summary.Residues[0] ^= 1
		}
		return td, err
	}
	resBad, err := NewAdapterWithFetcher(nil, nil, corruptFetcher).Check(t.Context(), "job-bad", IdentityRequest{
		Identity: IdentityRecurrence,
		N:        "200000",
		Targets:  targets,
	}, nil)
	if err != nil || resBad.OK {
		t.Fatalf("corrupted modular recurrence expected OK=false, got ok=%v err=%v", resBad.OK, err)
	}

	// 4. FibGPU cap enforcement (100M default, 1B opt-in) and confined --export-bin temp staging + defer cleanup (Q17).
	if _, err := adpMod.Check(t.Context(), "job-cap", IdentityRequest{
		Identity: IdentityRecurrence,
		N:        "100000001", // maxTerm = 100 000 002 > 100M default
		Targets:  []runner.TargetID{runner.FibGPUFlint},
	}, nil); err == nil {
		t.Fatal("expected FibGPU N > 100M without AllowLargeFibGPU to fail")
	}
	if _, err := adpMod.Check(t.Context(), "job-cap-1b", IdentityRequest{
		Identity:         IdentityRecurrence,
		N:                "200000000", // 200M <= 1B opt-in -> allowed
		Targets:          []runner.TargetID{runner.FibGPUFlint},
		AllowLargeFibGPU: true,
	}, nil); err != nil {
		t.Fatalf("expected FibGPU 200M with AllowLargeFibGPU=true to succeed, got %v", err)
	}
	if _, err := adpMod.Check(t.Context(), "job-over-1b", IdentityRequest{
		Identity:         IdentityRecurrence,
		N:                "1000000001", // > 1B even with opt-in
		Targets:          []runner.TargetID{runner.FibGPUFlint},
		AllowLargeFibGPU: true,
	}, nil); err == nil {
		t.Fatal("expected FibGPU N > 1B to fail even with AllowLargeFibGPU=true")
	}

	// 5. Verify default subprocess FibGPU path stages --export-bin inside .cockpit-data/tmp/ and deletes it in defer.
	repoDir := t.TempDir()
	buildDir := filepath.Join(repoDir, "FibGPU", "build")
	if err := os.MkdirAll(buildDir, 0o700); err != nil {
		t.Fatalf("mkdir FibGPU/build: %v", err)
	}
	for _, name := range []string{"fibgpu", "fib_flint"} {
		if err := os.WriteFile(filepath.Join(buildDir, name), []byte("stub"), 0o700); err != nil {
			t.Fatalf("write stub %s: %v", name, err)
		}
	}
	disc := discovery.NewServiceWithDeps(repoDir, "linux", "amd64",
		func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) { return "", "", 0, nil },
		func(string) (string, error) { return "", os.ErrNotExist },
	)
	disc.Refresh(t.Context())
	fs, err := fibcapi.NewFileStore(filepath.Join(t.TempDir(), ".cockpit-data"), repoDir)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	t.Cleanup(func() { _ = fs.Close() })

	var stagedPaths []string
	fakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		idx := slices.Index(spec.Args, "--export-bin")
		if idx < 0 || idx+1 >= len(spec.Args) {
			t.Fatalf("expected --export-bin in FibGPU args: %v", spec.Args)
		}
		exportPath := spec.Args[idx+1]
		if !strings.HasPrefix(exportPath, fs.TmpDir()) {
			t.Fatalf("export path %q not confined inside tmpDir %q", exportPath, fs.TmpDir())
		}
		stagedPaths = append(stagedPaths, exportPath)
		termN, _ := strconv.ParseUint(spec.Args[len(spec.Args)-1], 10, 64)
		var buf bytes.Buffer
		if err := fibc.EncodeFrame(&buf, termN, fibBig(termN)); err != nil {
			return proc.ExecResult{ExitCode: 1}, err
		}
		if err := os.WriteFile(exportPath, buf.Bytes(), 0o600); err != nil {
			return proc.ExecResult{ExitCode: 1}, err
		}
		return proc.ExecResult{ExitCode: 0, Duration: time.Millisecond}, nil
	}

	subAdp := NewAdapterWithRunner(disc, fs, fakeRun)
	subRes, err := subAdp.Check(t.Context(), "job-gpu-tmp", IdentityRequest{
		Identity: IdentityRecurrence,
		N:        "10",
		Targets:  []runner.TargetID{runner.FibGPUFlint},
	}, nil)
	if err != nil || !subRes.OK {
		t.Fatalf("FibGPU subprocess identity check failed: res=%+v err=%v", subRes, err)
	}
	if len(stagedPaths) != 3 {
		t.Fatalf("expected 3 staged temp files, got %d", len(stagedPaths))
	}
	for _, p := range stagedPaths {
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Errorf("expected staged temp file %q to be deleted in defer, statErr=%v", p, statErr)
		}
	}
	for _, term := range subRes.Terms {
		if !term.UsedTempExport {
			t.Errorf("expected UsedTempExport=true for %+v", term)
		}
	}

	// 6. Verify FibCPUGPU subprocess identity path stages --format bin -o inside tmp/ and deletes it in defer.
	fgBuild := filepath.Join(repoDir, "FibCPUGPU", "build")
	if err := os.MkdirAll(fgBuild, 0o700); err != nil {
		t.Fatalf("mkdir FibCPUGPU/build: %v", err)
	}
	for _, name := range []string{"fibcpugpu", "fibcpugpu.exe", "fibcpugpu-cpu", "fibcpugpu-cpu.exe", "fibcpugpu-cuda"} {
		if err := os.WriteFile(filepath.Join(fgBuild, name), []byte("stub"), 0o700); err != nil {
			t.Fatalf("write stub %s: %v", name, err)
		}
	}
	fgDisc := discovery.NewServiceWithDeps(repoDir, "windows", "amd64",
		func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
			if spec.Bin == "wsl" {
				return "MemAvailable:   32768000 kB\n", "", 0, nil
			}
			if spec.Bin == "nvidia-smi" {
				return "RTX 5080, 570.0, 16384, 15000\n", "", 0, nil
			}
			return "", "", 0, nil
		},
		func(file string) (string, error) { return "/usr/bin/" + file, nil },
	)
	fgDisc.Refresh(t.Context())

	var fgStaged []string
	fgFakeRun := func(
		ctx context.Context,
		spec proc.CommandSpec,
		stdoutHandler func(io.Reader) error,
		stderrHandler func(io.Reader) error,
	) (proc.ExecResult, error) {
		idx := slices.Index(spec.Args, "-o")
		if idx < 0 || idx+1 >= len(spec.Args) {
			t.Fatalf("expected -o in FibCPUGPU args: %v", spec.Args)
		}
		exportPath := spec.Args[idx+1]
		fgStaged = append(fgStaged, exportPath)
		termN, _ := strconv.ParseUint(spec.Args[len(spec.Args)-1], 10, 64)
		var buf bytes.Buffer
		if err := fibc.EncodeFrame(&buf, termN, fibBig(termN)); err != nil {
			return proc.ExecResult{ExitCode: 1}, err
		}
		if err := os.WriteFile(exportPath, buf.Bytes(), 0o600); err != nil {
			return proc.ExecResult{ExitCode: 1}, err
		}
		return proc.ExecResult{ExitCode: 0, Duration: time.Millisecond}, nil
	}
	fgAdp := NewAdapterWithRunner(fgDisc, fs, fgFakeRun)
	fgRes, err := fgAdp.Check(t.Context(), "job-fg-id", IdentityRequest{
		Identity: IdentityRecurrence,
		N:        "10",
		Targets:  []runner.TargetID{runner.FibCPUGPUCUDA},
	}, nil)
	if err != nil || !fgRes.OK || len(fgStaged) != 3 {
		t.Fatalf("FibCPUGPU identity check failed: res=%+v staged=%d err=%v", fgRes, len(fgStaged), err)
	}
	for _, p := range fgStaged {
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Errorf("expected FibCPUGPU staged temp file %q deleted, statErr=%v", p, statErr)
		}
	}
}

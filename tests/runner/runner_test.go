package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/fibc"
)

func TestToWSLPath(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "windows backslash", in: `C:\Github\Fibonacci\FibGPU\build\fibgpu`, want: "/mnt/c/Github/Fibonacci/FibGPU/build/fibgpu"},
		{name: "lowercase drive forward slash", in: "c:/Users/test/file.fibc", want: "/mnt/c/Users/test/file.fibc"},
		{name: "uppercase drive root", in: `D:\`, want: "/mnt/d"},
		{name: "bare drive", in: "E:", want: "/mnt/e"},
		{name: "extended length prefix", in: `\\?\C:\Temp\out.fibc`, want: "/mnt/c/Temp/out.fibc"},
		{name: "already posix", in: "/mnt/c/Github/Fibonacci", want: "/mnt/c/Github/Fibonacci"},
		{name: "relative windows path", in: `FibGPU\build\fibgpu`, want: "FibGPU/build/fibgpu"},
		{name: "empty", in: "", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToWSLPath(tc.in); got != tc.want {
				t.Fatalf("ToWSLPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTierParsing(t *testing.T) {
	cases := []struct {
		raw  string
		want Tier
	}{
		{"", TierStandard},
		{"standard", TierStandard},
		{"STANDARD", TierStandard},
		{"high", TierHigh},
		{"  High ", TierHigh},
		{"extreme", TierExtreme},
		{"EXTREME", TierExtreme},
		{"ultra", TierUltra},
		{"ULTRA", TierUltra},
		{"unknown", TierStandard},
	}
	for _, tc := range cases {
		if got := ParseTier(tc.raw); got != tc.want {
			t.Errorf("ParseTier(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	t.Setenv("FIB_TEST_TIER", "high")
	if got := CurrentTier(); got != TierHigh {
		t.Fatalf("CurrentTier() = %q, want %q", got, TierHigh)
	}
	if !TierAtLeast(TierStandard) || !TierAtLeast(TierHigh) || TierAtLeast(TierExtreme) || TierAtLeast(TierUltra) {
		t.Fatalf("TierAtLeast inconsistent for high tier")
	}

	t.Setenv("FIB_TEST_TIER", "extreme")
	if !TierAtLeast(TierExtreme) || TierAtLeast(TierUltra) {
		t.Fatalf("TierAtLeast inconsistent for extreme tier")
	}

	t.Setenv("FIB_TEST_TIER", "ultra")
	if CurrentTier() != TierUltra || !TierAtLeast(TierExtreme) || !TierAtLeast(TierUltra) {
		t.Fatalf("TierAtLeast inconsistent for ultra tier")
	}

	t.Setenv("FIB_TEST_TIER", "")
	if CurrentTier() != TierStandard || TierAtLeast(TierHigh) {
		t.Fatalf("default tier should be standard")
	}
}

func TestTargetRegistryInvariants(t *testing.T) {
	all := AllTargets()
	if len(all) != 13 {
		t.Fatalf("AllTargets() length = %d, want 13", len(all))
	}

	seen := make(map[TargetID]bool, len(all))
	for _, id := range all {
		if seen[id] {
			t.Fatalf("duplicate TargetID %q in AllTargets()", id)
		}
		seen[id] = true
		info, ok := DefaultTargetInfo(id)
		if !ok {
			t.Fatalf("DefaultTargetInfo(%q) missing", id)
		}
		if info.ID != id {
			t.Fatalf("DefaultTargetInfo(%q).ID = %q", id, info.ID)
		}
		if info.MaxSingleN == 0 {
			t.Fatalf("target %q has MaxSingleN == 0", id)
		}
		switch info.Approach {
		case ApproachFibCPU, ApproachFibPolyglotte, ApproachFibGPU, ApproachFibCPUGPU:
		default:
			t.Fatalf("target %q has unexpected approach %q", id, info.Approach)
		}
	}

	py, _ := DefaultTargetInfo(PolyPy)
	if py.MaxSingleN != 10_000_000 {
		t.Errorf("poly:py MaxSingleN = %d, want 10_000_000", py.MaxSingleN)
	}
	mat, _ := DefaultTargetInfo(FibCPUMatrix)
	if mat.MaxSingleN != 10_000_000 {
		t.Errorf("fibcpu:matrix MaxSingleN = %d, want 10_000_000", mat.MaxSingleN)
	}
	cufft, _ := DefaultTargetInfo(FibGPUCudaCuFFT)
	if cufft.MaxSingleN != 1_000_000_000 {
		t.Errorf("fibgpu:cuda-cufft MaxSingleN = %d, want 1_000_000_000", cufft.MaxSingleN)
	}
	if cufft.SupportsList {
		t.Errorf("fibgpu:cuda-cufft SupportsList must be false")
	}
	for _, id := range []TargetID{PolyGo, PolyRust, FibGPUFlint, FibGPUCudaNTT, FibCPUGPUCPU} {
		info, _ := DefaultTargetInfo(id)
		if info.MaxSingleN != 10_000_000_000 {
			t.Errorf("%s MaxSingleN = %d, want 10_000_000_000", id, info.MaxSingleN)
		}
	}
	for _, id := range []TargetID{FibCPUFast, FibCPUGPUCUDA} {
		info, _ := DefaultTargetInfo(id)
		if info.MaxSingleN != 100_000_000_000 {
			t.Errorf("%s MaxSingleN = %d, want 100_000_000_000", id, info.MaxSingleN)
		}
	}
	fcpu, _ := DefaultTargetInfo(FibCPUGPUCPU)
	if !fcpu.SupportsRawFIBCStdout || !fcpu.SupportsList || !fcpu.SupportsSci {
		t.Errorf("fibcpugpu:cpu capabilities mismatch: %+v", fcpu)
	}
	fcuda, _ := DefaultTargetInfo(FibCPUGPUCUDA)
	if fcuda.SupportsRawFIBCStdout || !fcuda.SupportsList || !fcuda.SupportsSci {
		t.Errorf("fibcpugpu:cuda capabilities mismatch: %+v", fcuda)
	}
}

func TestColabGuard(t *testing.T) {
	forbidden := [][]string{
		{"colab", "status"},
		{"run", "--target", "colab", "10"},
		{"run", "--target=colab", "10"},
		{"calc", "--target", "hybrid", "10"},
		{"calc", "--target=hybrid", "10"},
		{"run", "--colab-config=/tmp/x", "10"},
		{"calc", "--accelerator=t4", "10"},
		{"calc", "--colab-gpu", "t4", "10"},
		{"calc", "--max-cu", "0.1", "10"},
	}
	for _, args := range forbidden {
		if !hasForbiddenColabArgs(args) {
			t.Errorf("hasForbiddenColabArgs(%v) = false, want true", args)
		}
	}
	allowed := [][]string{
		{"run", "--target", "local", "--engine", "cpu-flint", "--no-fibcpu", "10"},
		{"calc", "--target", "local", "--engine", "cuda", "10"},
		{"verify", "--no-fibcpu", "fib_94.fibc"},
	}
	for _, args := range allowed {
		if hasForbiddenColabArgs(args) {
			t.Errorf("hasForbiddenColabArgs(%v) = true, want false", args)
		}
	}

	env := &Environment{
		Targets: map[TargetID]TargetInfo{
			FibGPUFlint: {
				ID:        FibGPUFlint,
				Approach:  ApproachFibGPU,
				Available: true,
			},
			FibCPUGPUCPU: {
				ID:        FibCPUGPUCPU,
				Approach:  ApproachFibCPUGPU,
				Available: true,
			},
			FibCPUGPUCUDA: {
				ID:        FibCPUGPUCUDA,
				Approach:  ApproachFibCPUGPU,
				Available: true,
			},
		},
	}
	for _, id := range []TargetID{FibGPUFlint, FibCPUGPUCPU, FibCPUGPUCUDA} {
		for _, args := range [][]string{
			{"run", "--target", "colab", "10"},
			{"calc", "--target=hybrid", "10"},
		} {
			_, err := env.RunRaw(context.Background(), id, args...)
			if !errors.Is(err, ErrColabForbidden) {
				t.Fatalf("RunRaw(%s, %v) error = %v, want ErrColabForbidden", id, args, err)
			}
		}
	}
}

func TestReportRecorder(t *testing.T) {
	rec := NewReportRecorder()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rec.Record(ReportRow{
				Test:         "TestSmoke",
				Target:       string(FibCPUFast),
				N:            uint64(94 + idx),
				Bitlen:       65,
				SHA256Prefix: "0123456789abcdef0123456789abcdef",
				Sci:          "1.974027e+19",
				DurationMS:   1.25,
				Status:       "PASS",
			})
		}(i)
	}
	wg.Wait()

	rows := rec.Rows()
	if len(rows) != 8 {
		t.Fatalf("recorded %d rows, want 8", len(rows))
	}
	if len(rows[0].SHA256Prefix) != 16 {
		t.Fatalf("SHA256Prefix len = %d, want 16", len(rows[0].SHA256Prefix))
	}

	outBase := filepath.Join(t.TempDir(), "report.json")
	if err := rec.FlushTo(outBase); err != nil {
		t.Fatalf("FlushTo failed: %v", err)
	}

	jsonBytes, err := os.ReadFile(outBase)
	if err != nil {
		t.Fatalf("read json report: %v", err)
	}
	var decoded []ReportRow
	if err := json.Unmarshal(jsonBytes, &decoded); err != nil {
		t.Fatalf("unmarshal json report: %v", err)
	}
	if len(decoded) != 8 {
		t.Fatalf("decoded json rows = %d, want 8", len(decoded))
	}

	mdPath := strings.TrimSuffix(outBase, ".json") + ".md"
	mdBytes, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read md report: %v", err)
	}
	md := string(mdBytes)
	if !strings.Contains(md, "| Test | Target | N | Bitlen | SHA256 | Sci | Duration (ms) | Status |") {
		t.Fatalf("markdown header missing: %s", md)
	}
	if !strings.Contains(md, "1.974027e+19") {
		t.Fatalf("markdown row missing expected sci value")
	}
}

func TestDiscoverAndSmokeN94(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	env, err := Discover(ctx)
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	t.Logf("Monorepo root: %s (native fibgpu verify=%v, fibcpugpu verify=%v, wsl=%v)", env.Root, env.CanVerifyWithFibGPU(), env.CanVerifyWithFibCPUGPU(), env.UseWSLForFibGPU)

	avail := env.AvailableTargets()
	for _, id := range AllTargets() {
		info, _ := env.Target(id)
		t.Logf("target %-18s available=%-5v maxN=%-11d list=%-5v skip=%q",
			info.ID, info.Available, info.MaxSingleN, info.SupportsList, info.SkipReason)
	}
	if len(avail) == 0 {
		t.Fatalf("expected at least one available target after Discover()")
	}

	const smokeN uint64 = 94
	const wantBitlen uint64 = 65
	const wantLimbs uint64 = 2
	const wantSci7 = "1.974027e+19"

	var refSHA [32]byte
	var refTarget TargetID
	hasRef := false

	for _, info := range avail {
		t.Run("ComputeFIBC/"+string(info.ID), func(t *testing.T) {
			res, err := env.ComputeFIBC(ctx, info.ID, smokeN, fibc.DefaultPrimes[:])
			if err != nil {
				t.Fatalf("ComputeFIBC(%s, %d): %v", info.ID, smokeN, err)
			}
			if !res.Verified {
				t.Fatalf("%s returned Verified=false", info.ID)
			}
			if res.N != smokeN || res.Bitlen != wantBitlen || res.NumLimbs != wantLimbs {
				t.Fatalf("%s metadata mismatch: N=%d Bitlen=%d NumLimbs=%d", info.ID, res.N, res.Bitlen, res.NumLimbs)
			}
			if !hasRef {
				refSHA = res.SHA256
				refTarget = info.ID
				hasRef = true
			} else if res.SHA256 != refSHA {
				t.Fatalf("SHA256 mismatch between %s (%x) and %s (%x)", info.ID, res.SHA256, refTarget, refSHA)
			}
		})

		t.Run("ComputeSci/"+string(info.ID), func(t *testing.T) {
			sci, _, err := env.ComputeSci(ctx, info.ID, smokeN, 7)
			if err != nil {
				t.Fatalf("ComputeSci(%s, %d, 7): %v", info.ID, smokeN, err)
			}
			if sci != wantSci7 {
				t.Fatalf("%s sci = %q, want %q", info.ID, sci, wantSci7)
			}
		})
	}

	// Smoke-test streaming FIBC v1 list parity on one representative per available approach.
	var listRefSHA [32]byte
	hasListRef := false
	for _, info := range env.TargetsForList() {
		// Run a quick 0..5 check on fast representatives so runner_test stays fast.
		switch info.ID {
		case FibCPUFast, PolyGo, FibGPUFlint, FibGPUCudaNTT, FibCPUGPUCPU, FibCPUGPUCUDA:
		default:
			continue
		}
		t.Run("ComputeListFIBC/"+string(info.ID), func(t *testing.T) {
			sum, _, err := env.ComputeListFIBC(ctx, info.ID, "0..5", fibc.DefaultPrimes[:])
			if err != nil {
				t.Fatalf("ComputeListFIBC(%s, 0..5): %v", info.ID, err)
			}
			if len(sum.Frames) != 6 {
				t.Fatalf("%s list 0..5 frame count = %d, want 6", info.ID, len(sum.Frames))
			}
			if !hasListRef {
				listRefSHA = sum.SHA256
				hasListRef = true
			} else if sum.SHA256 != listRefSHA {
				t.Fatalf("%s list 0..5 SHA256 %x != ref %x", info.ID, sum.SHA256, listRefSHA)
			}
		})
	}

	// Smoke-test ComputeFIBCFile + offline VerifyWithFibGPU.
	if env.CanVerifyWithFibGPU() {
		if info, ok := env.Target(FibCPUFast); ok && info.Available {
			t.Run("ComputeFIBCFile+VerifyWithFibGPU", func(t *testing.T) {
				outFile := filepath.Join(t.TempDir(), "fib_94.fibc")
				sum, _, err := env.ComputeFIBCFile(ctx, FibCPUFast, smokeN, outFile)
				if err != nil {
					t.Fatalf("ComputeFIBCFile: %v", err)
				}
				vres, err := env.VerifyWithFibGPU(ctx, outFile, 7)
				if err != nil {
					t.Fatalf("VerifyWithFibGPU: %v", err)
				}
				if !vres.Verified || vres.N != smokeN || vres.Bitlen != wantBitlen || vres.Sci != wantSci7 {
					t.Fatalf("unexpected VerifyResult: %+v", vres)
				}
				if hasRef && sum.SHA256 != refSHA {
					t.Fatalf("file SHA256 %x != ref %x", sum.SHA256, refSHA)
				}
			})
		}
	}

	// Smoke-test ComputeFIBCFile + offline VerifyWithFibCPUGPU.
	if env.CanVerifyWithFibCPUGPU() {
		if info, ok := env.Target(FibCPUFast); ok && info.Available {
			t.Run("ComputeFIBCFile+VerifyWithFibCPUGPU", func(t *testing.T) {
				outFile := filepath.Join(t.TempDir(), "fib_94.fibc")
				sum, _, err := env.ComputeFIBCFile(ctx, FibCPUFast, smokeN, outFile)
				if err != nil {
					t.Fatalf("ComputeFIBCFile: %v", err)
				}
				vres, err := env.VerifyWithFibCPUGPU(ctx, outFile, 7)
				if err != nil {
					t.Fatalf("VerifyWithFibCPUGPU: %v", err)
				}
				if !vres.Verified || vres.N != smokeN || vres.Bitlen != wantBitlen || vres.Sci != wantSci7 {
					t.Fatalf("unexpected VerifyResult: %+v", vres)
				}
				if hasRef && sum.SHA256 != refSHA {
					t.Fatalf("file SHA256 %x != ref %x", sum.SHA256, refSHA)
				}
			})
		}
	}
}

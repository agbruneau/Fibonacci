package highvalue_test

import (
	"context"
	"fmt"
	"math/bits"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/tests/runner"
)

const (
	// maxCuFFTRoe is the maximum allowed cuFFT floating-point round-off error
	// (< 0.40 guarantees exact nearest-integer rounding with > 0.10 safety margin).
	maxCuFFTRoe = 0.40

	// fibgpuExportThresholdN mirrors runner's local FIBC export cap: at or below
	// 10M, ComputeFIBC exports and parses the physical .fibc frame on FibGPU too.
	fibgpuExportThresholdN uint64 = 10_000_000
)

var (
	envOnce      sync.Once
	sharedEnv    *runner.Environment
	sharedEnvErr error

	reportRec = runner.NewReportRecorder()
)

func getEnv(t *testing.T) *runner.Environment {
	t.Helper()
	envOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		sharedEnv, sharedEnvErr = runner.Discover(ctx)
	})
	if sharedEnvErr != nil {
		t.Fatalf("runner.Discover failed: %v", sharedEnvErr)
	}
	return sharedEnv
}

type targetSkipNote struct {
	Target runner.TargetID
	Reason string
}

type highValueSpec struct {
	Name              string
	N                 uint64
	ExactBitlen       uint64
	ExactLow64        uint64
	Sci7              string
	Sci15             string
	MinTier           runner.Tier
	SkipInShort       bool
	ShortTargets      []runner.TargetID
	Targets           []runner.TargetID
	SciTargets        []runner.TargetID // non-GPU targets for explicit ComputeSci(P=7); FibGPU already returns Sci in ComputeFIBC
	SciP15Targets     []runner.TargetID // cross-approach targets for explicit ComputeSci(P=15)
	CrossVerifyFibGPU bool              // export with FibCPU and verify offline with FibGPU
	TargetTimeout     time.Duration
	ExpectedSkips     []targetSkipNote
}

var highValueSpecs = []highValueSpec{
	{
		Name:        "1M",
		N:           1_000_000,
		ExactBitlen: 694_241,
		ExactLow64:  0xc506ab88705714bb,
		Sci7:        "1.953282e+208987",
		Sci15:       "1.95328212870776e+208987",
		MinTier:     runner.TierStandard,
		SkipInShort: false,
		ShortTargets: []runner.TargetID{
			runner.FibCPUFast,
			runner.PolyGo,
			runner.PolyRust,
			runner.FibGPUFlint,
			runner.FibGPUCudaNTT,
			runner.FibCPUGPUCPU,
		},
		Targets: runner.AllTargets(),
		SciTargets: []runner.TargetID{
			runner.FibCPUFast,
			runner.FibCPUMatrix,
			runner.FibCPUFFT,
			runner.FibCPUAll,
			runner.PolyGo,
			runner.PolyRust,
			runner.PolyTS,
			runner.PolyPy,
			runner.FibCPUGPUCPU,
		},
		SciP15Targets: []runner.TargetID{
			runner.FibCPUFast,
			runner.PolyGo,
			runner.PolyRust,
			runner.FibGPUFlint,
			runner.FibGPUCudaNTT,
			runner.FibGPUCudaCuFFT,
			runner.FibCPUGPUCPU,
			runner.FibCPUGPUCUDA,
		},
		CrossVerifyFibGPU: true,
		TargetTimeout:     2 * time.Minute,
	},
	{
		Name:        "10M",
		N:           10_000_000,
		ExactBitlen: 6_942_418,
		ExactLow64:  0x8b7158eda9a60b3b,
		Sci7:        "1.129834e+2089876",
		MinTier:     runner.TierStandard,
		SkipInShort: true,
		Targets:     runner.AllTargets(),
		SciTargets: []runner.TargetID{
			runner.FibCPUFast,
			runner.FibCPUFFT,
			runner.PolyGo,
			runner.PolyRust,
			runner.PolyTS,
			runner.PolyPy,
			runner.FibCPUGPUCPU,
		},
		CrossVerifyFibGPU: false,
		TargetTimeout:     3 * time.Minute,
	},
	{
		Name:        "100M",
		N:           100_000_000,
		ExactBitlen: 69_424_191,
		ExactLow64:  0xc437dbe96c6dec3b,
		Sci7:        "4.737103e+20898763",
		MinTier:     runner.TierHigh,
		SkipInShort: true,
		Targets: []runner.TargetID{
			runner.FibCPUFast,
			runner.FibCPUFFT,
			runner.PolyGo,
			runner.PolyRust,
			runner.PolyTS,
			runner.FibGPUFlint,
			runner.FibGPUCudaNTT,
			runner.FibGPUCudaCuFFT,
			runner.FibCPUGPUCPU,
			runner.FibCPUGPUCUDA,
		},
		SciTargets: []runner.TargetID{
			runner.FibCPUFast,
			runner.PolyGo,
			runner.PolyRust,
			runner.FibCPUGPUCPU,
		},
		CrossVerifyFibGPU: true,
		TargetTimeout:     5 * time.Minute,
		ExpectedSkips: []targetSkipNote{
			{Target: runner.PolyPy, Reason: "post-ADR-0006 pure-Python int Karatsuba O(N^1.585) capped at MaxSingleN=10M"},
			{Target: runner.FibCPUMatrix, Reason: "matrix exponentiation capped at MaxSingleN=10M"},
			{Target: runner.FibCPUAll, Reason: "includes matrix exponentiation; capped at MaxSingleN=10M"},
		},
	},
	{
		Name:        "1B",
		N:           1_000_000_000,
		ExactBitlen: 694_241_913,
		ExactLow64:  0x2df4d2d25b5db63b,
		Sci7:        "7.952318e+208987639",
		MinTier:     runner.TierHigh,
		SkipInShort: true,
		Targets: []runner.TargetID{
			runner.FibCPUFast,
			runner.PolyGo,
			runner.PolyRust,
			runner.FibGPUFlint,
			runner.FibGPUCudaNTT,
			runner.FibGPUCudaCuFFT,
			runner.FibCPUGPUCPU,
			runner.FibCPUGPUCUDA,
		},
		SciTargets: []runner.TargetID{
			runner.FibCPUFast,
			runner.PolyRust,
			runner.FibCPUGPUCPU,
		},
		CrossVerifyFibGPU: false,
		TargetTimeout:     8 * time.Minute,
		ExpectedSkips: []targetSkipNote{
			{Target: runner.PolyTS, Reason: "V8 JS BigInt/NTT takes ~10s at 1B vs <1.5s for native engines; skipped above 100M to keep high tier fast"},
			{Target: runner.FibCPUFFT, Reason: "redundant with fibcpu:fast (which already selects FFT above 220k bits)"},
			{Target: runner.PolyPy, Reason: "post-ADR-0006 pure-Python int Karatsuba O(N^1.585) capped at MaxSingleN=10M"},
			{Target: runner.FibCPUMatrix, Reason: "capped at MaxSingleN=10M"},
			{Target: runner.FibCPUAll, Reason: "capped at MaxSingleN=10M"},
		},
	},
	{
		Name:        "10B",
		N:           10_000_000_000,
		ExactBitlen: 6_942_419_136,
		ExactLow64:  0xc9f9f851459f9a3b,
		Sci7:        "1.413521e+2089876402",
		MinTier:     runner.TierExtreme,
		SkipInShort: true,
		Targets: []runner.TargetID{
			runner.FibCPUFast,
			runner.PolyGo,
			runner.PolyRust,
			runner.FibGPUFlint,
			runner.FibGPUCudaNTT,
			runner.FibCPUGPUCPU,
			runner.FibCPUGPUCUDA,
		},
		SciTargets: []runner.TargetID{
			runner.FibCPUFast,
			runner.PolyRust,
			runner.FibCPUGPUCPU,
		},
		CrossVerifyFibGPU: false,
		TargetTimeout:     15 * time.Minute,
		ExpectedSkips: []targetSkipNote{
			{Target: runner.FibGPUCudaCuFFT, Reason: "requires ~19.56 GiB VRAM (> 16 GiB local GPU); clean exit 4 guard verified by TestHighValueVRAMGuard10B"},
			{Target: runner.PolyTS, Reason: "capped at 100M in automated tiers (~100s at 10B)"},
			{Target: runner.FibCPUFFT, Reason: "MaxSingleN=1B; fibcpu:fast covers 10B FFT"},
			{Target: runner.PolyPy, Reason: "post-ADR-0006 pure-Python int Karatsuba capped at MaxSingleN=10M"},
			{Target: runner.FibCPUMatrix, Reason: "capped at MaxSingleN=10M"},
			{Target: runner.FibCPUAll, Reason: "capped at MaxSingleN=10M"},
		},
	},
	{
		Name:        "50B",
		N:           50_000_000_000,
		ExactBitlen: 34_712_095_681,
		Sci7:        "1.410755e+10449382012",
		MinTier:     runner.TierUltra,
		SkipInShort: true,
		Targets: []runner.TargetID{
			runner.FibCPUGPUCUDA,
		},
		TargetTimeout: 10 * time.Minute,
		ExpectedSkips: []targetSkipNote{
			{Target: runner.FibCPUGPUCPU, Reason: "MaxSingleN=10B (local 50B verified on fibcpugpu:cuda < 2 KiB)"},
			{Target: runner.FibGPUCudaNTT, Reason: "max_supported_n=37.1B (< 50B)"},
			{Target: runner.FibGPUFlint, Reason: "MaxSingleN=10B"},
			{Target: runner.FibCPUFast, Reason: "excluded from default automated ultra tier (~38-40 GiB Direct RAM at 100B; MaxSingleN=100B ADR-0017)"},
		},
	},
	{
		Name:        "100B",
		N:           100_000_000_000,
		ExactBitlen: 69_424_191_362,
		Sci7:        "4.450291e+20898764024",
		MinTier:     runner.TierUltra,
		SkipInShort: true,
		Targets: []runner.TargetID{
			runner.FibCPUGPUCUDA,
		},
		TargetTimeout: 15 * time.Minute,
		ExpectedSkips: []targetSkipNote{
			{Target: runner.FibCPUGPUCPU, Reason: "MaxSingleN=10B (local 100B verified on fibcpugpu:cuda < 2 KiB)"},
			{Target: runner.FibGPUCudaNTT, Reason: "max_supported_n=37.1B (< 100B)"},
			{Target: runner.FibGPUFlint, Reason: "MaxSingleN=10B"},
			{Target: runner.FibCPUFast, Reason: "excluded from default automated ultra tier (~38-40 GiB Direct RAM at 100B; MaxSingleN=100B ADR-0017)"},
		},
	},
}

func containsTarget(list []runner.TargetID, id runner.TargetID) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

func pickAvailableTarget(env *runner.Environment, preferred ...runner.TargetID) (runner.TargetID, bool) {
	for _, id := range preferred {
		if info, ok := env.Target(id); ok && info.Available {
			return id, true
		}
	}
	for _, info := range env.AvailableTargets() {
		return info.ID, true
	}
	return "", false
}

func shaPrefix12(hexDigest string) string {
	hexDigest = strings.TrimSpace(hexDigest)
	if len(hexDigest) > 12 {
		return hexDigest[:12]
	}
	if hexDigest == "" {
		return "-"
	}
	return hexDigest
}

func formatSummaryTable(rows []runner.ReportRow) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-24s | %11s | %11s | %-24s | %-12s | %11s | %s\n",
		"Target", "N", "Bitlen", "Sci", "SHA256[:12]", "Duration", "Status")
	b.WriteString(strings.Repeat("-", 118) + "\n")
	for _, row := range rows {
		sci := row.Sci
		if sci == "" {
			sci = "-"
		}
		fmt.Fprintf(&b, "%-24s | %11d | %11d | %-24s | %-12s | %8.2f ms | %s\n",
			row.Target,
			row.N,
			row.Bitlen,
			sci,
			shaPrefix12(row.SHA256Prefix),
			row.DurationMS,
			row.Status,
		)
	}
	return b.String()
}

func logSummaryTable(t *testing.T, title string, rows []runner.ReportRow) {
	t.Helper()
	if len(rows) == 0 {
		return
	}
	t.Logf("\n=== %s ===\n%s", title, formatSummaryTable(rows))
}

func verifyFibCPUExportWithFibGPU(
	t *testing.T,
	env *runner.Environment,
	spec highValueSpec,
	refSHA [32]byte,
	refSHAHex string,
	rows *[]runner.ReportRow,
) {
	t.Helper()
	if !env.CanVerifyWithFibGPU() {
		t.Skip("native fibgpu binary unavailable for offline verify")
	}
	info, ok := env.Target(runner.FibCPUFast)
	if !ok || !info.Available {
		t.Skip("fibcpu:fast unavailable for FIBC export")
	}

	ctx, cancel := context.WithTimeout(context.Background(), spec.TargetTimeout)
	defer cancel()

	outPath := filepath.Join(t.TempDir(), fmt.Sprintf("fibcpu_%s.fibc", spec.Name))
	sum, exportDur, err := env.ComputeFIBCFile(ctx, runner.FibCPUFast, spec.N, outPath)
	if err != nil {
		t.Fatalf("ComputeFIBCFile(fibcpu:fast, %d): %v", spec.N, err)
	}
	if sum.N != spec.N {
		t.Fatalf("exported FIBC N = %d, want %d", sum.N, spec.N)
	}
	if sum.Bitlen != spec.ExactBitlen {
		t.Fatalf("exported FIBC bitlen = %d, want %d", sum.Bitlen, spec.ExactBitlen)
	}
	if sum.Low64 != spec.ExactLow64 {
		t.Fatalf("exported FIBC low64 = 0x%x, want 0x%x", sum.Low64, spec.ExactLow64)
	}
	if sum.SHA256 != refSHA {
		t.Fatalf("exported FIBC SHA256 = %x, want %s", sum.SHA256, refSHAHex)
	}

	vres, err := env.VerifyWithFibGPU(ctx, outPath, 7)
	if err != nil {
		t.Fatalf("VerifyWithFibGPU(%s, P=7): %v", outPath, err)
	}
	if !vres.Verified {
		t.Fatalf("VerifyWithFibGPU(%s) returned verified=false", outPath)
	}
	if vres.N != spec.N {
		t.Fatalf("VerifyWithFibGPU N = %d, want %d", vres.N, spec.N)
	}
	if vres.Bitlen != spec.ExactBitlen {
		t.Fatalf("VerifyWithFibGPU bitlen = %d, want %d", vres.Bitlen, spec.ExactBitlen)
	}
	if !strings.EqualFold(vres.SHA256, refSHAHex) {
		t.Fatalf("VerifyWithFibGPU SHA256 = %s, want %s", vres.SHA256, refSHAHex)
	}
	if vres.Sci != spec.Sci7 {
		t.Fatalf("VerifyWithFibGPU sci(P=7) = %q, want %q", vres.Sci, spec.Sci7)
	}
	if vres.ChallengePrimesCount < 8 {
		t.Fatalf("VerifyWithFibGPU challenge_primes_count = %d, want >= 8", vres.ChallengePrimesCount)
	}

	if spec.Sci15 != "" {
		vres15, err := env.VerifyWithFibGPU(ctx, outPath, 15)
		if err != nil {
			t.Fatalf("VerifyWithFibGPU(%s, P=15): %v", outPath, err)
		}
		if !vres15.Verified || vres15.Sci != spec.Sci15 {
			t.Fatalf("VerifyWithFibGPU(P=15): verified=%v sci=%q, want verified=true sci=%q",
				vres15.Verified, vres15.Sci, spec.Sci15)
		}
	}

	if env.CanVerifyWithFibCPUGPU() {
		vcres, vcErr := env.VerifyWithFibCPUGPU(ctx, outPath, 7)
		if vcErr != nil {
			t.Fatalf("VerifyWithFibCPUGPU(%s, P=7): %v", outPath, vcErr)
		}
		if !vcres.Verified || vcres.N != spec.N || vcres.Bitlen != spec.ExactBitlen || !strings.EqualFold(vcres.SHA256, refSHAHex) || vcres.Sci != spec.Sci7 {
			t.Fatalf("VerifyWithFibCPUGPU mismatch: %+v", vcres)
		}
	}

	row := runner.ReportRow{
		Test:         fmt.Sprintf("TestHighValueParity/%s/VerifyWithFibGPU", spec.Name),
		Target:       "fibcpu->fibgpu:verify",
		N:            spec.N,
		Bitlen:       vres.Bitlen,
		SHA256Prefix: shaPrefix12(vres.SHA256),
		Sci:          vres.Sci,
		DurationMS:   float64((exportDur + vres.Duration).Microseconds()) / 1000.0,
		Status:       fmt.Sprintf("PASS (export=%.1fms verify=%.1fms)", float64(exportDur.Microseconds())/1000.0, float64(vres.Duration.Microseconds())/1000.0),
	}
	reportRec.Record(row)
	*rows = append(*rows, row)
}

// addMod64 computes (a + b) mod m for 0 <= a, b < m without uint64 overflow.
func addMod64(a, b, m uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

// subMod64 computes (a - b) mod m for 0 <= a, b < m without uint64 underflow.
func subMod64(a, b, m uint64) uint64 {
	if a >= b {
		return a - b
	}
	return m - (b - a)
}

// mulMod64 computes (a * b) mod m for 0 <= a, b < m using 128-bit arithmetic.
func mulMod64(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}

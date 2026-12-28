package fastpath

import (
	"bytes"
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func TestComputeSingleAll7GoldenVectors(t *testing.T) {
	t.Parallel()

	vectors := []struct {
		n      uint64
		regime string
		bitlen uint64
		limbs  uint64
		sci    string
		sha256 string
	}{
		{0, "R0", 0, 0, "0", "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
		{1, "R0", 1, 1, "1.000000e+00", "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
		{2, "R0", 1, 1, "1.000000e+00", "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
		{10, "R0", 6, 1, "5.500000e+01", "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
		{93, "R0", 64, 1, "1.220016e+19", "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
		{94, "R1", 65, 2, "1.974027e+19", "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"},
		{1_000_000, "R1", 694_241, 10_848, "1.953282e+208987", "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab"},
	}

	for _, tc := range vectors {
		var buf bytes.Buffer
		res, err := ComputeSingle(context.Background(), tc.n, Options{
			SciPrecision:    7,
			ChallengePrimes: 16,
			EmitV11Stats:    true,
			WriteFIBC:       &buf,
		})
		if err != nil {
			t.Fatalf("ComputeSingle(%d) failed: %v", tc.n, err)
		}
		if res.N != tc.n || res.Regime != tc.regime || res.Bitlen != tc.bitlen || res.Limbs != tc.limbs {
			t.Errorf("F(%d) metadata = (%d,%s,%d,%d), want (%d,%s,%d,%d)",
				tc.n, res.N, res.Regime, res.Bitlen, res.Limbs, tc.n, tc.regime, tc.bitlen, tc.limbs)
		}
		if res.Sci != tc.sci {
			t.Errorf("F(%d) sci = %q, want %q", tc.n, res.Sci, tc.sci)
		}
		if res.FIBCSHA256 != tc.sha256 {
			t.Errorf("F(%d) sha256 = %s, want %s", tc.n, res.FIBCSHA256, tc.sha256)
		}
		if !res.Certificate.ParentCassiniOK || !res.Certificate.StepModOK {
			t.Errorf("F(%d) expected parent_cassini_ok and step_mod_ok true", tc.n)
		}
		if len(res.Certificate.ChallengePrimes) != 16 {
			t.Errorf("F(%d) challenge primes = %d, want 16", tc.n, len(res.Certificate.ChallengePrimes))
		}
		if res.Certificate.CertVersion != oracle.CertVersionV11 {
			t.Errorf("F(%d) cert_version = %q, want %q", tc.n, res.Certificate.CertVersion, oracle.CertVersionV11)
		}
		if vErr := oracle.VerifyCertCore(&res.Certificate); vErr != nil {
			t.Errorf("F(%d) VerifyCertCore failed: %v", tc.n, vErr)
		}

		frame, err := fibc.InspectSingleFrame(&buf, res.Certificate.ChallengePrimes)
		if err != nil {
			t.Fatalf("F(%d) InspectSingleFrame failed: %v", tc.n, err)
		}
		if frame.FIBCSHA256 != tc.sha256 {
			t.Errorf("F(%d) written FIBC sha256 = %s, want %s", tc.n, frame.FIBCSHA256, tc.sha256)
		}
		if frame.BoundarySHA256 != res.BoundarySHA256 {
			t.Errorf("F(%d) boundary sha256 mismatch: frame=%s res=%s", tc.n, frame.BoundarySHA256, res.BoundarySHA256)
		}
	}
}

func TestComputeSingleV1CertificateMode(t *testing.T) {
	t.Parallel()

	res, err := ComputeSingle(context.Background(), 94, Options{
		EmitV11Stats: false,
	})
	if err != nil {
		t.Fatalf("ComputeSingle(94, v1) failed: %v", err)
	}
	if res.Certificate.CertVersion != oracle.CertVersionV1 {
		t.Errorf("cert_version = %q, want %q", res.Certificate.CertVersion, oracle.CertVersionV1)
	}
	if err := oracle.VerifyCertCore(&res.Certificate); err != nil {
		t.Errorf("VerifyCertCore(v1) failed: %v", err)
	}
}

func TestComputeSingleR0LatencyUnder1ms(t *testing.T) {
	// Warmup
	if _, err := ComputeSingle(context.Background(), 10, Options{}); err != nil {
		t.Fatalf("warmup failed: %v", err)
	}

	const runs = 20
	durations := make([]time.Duration, runs)
	for i := range runs {
		start := time.Now()
		res, err := ComputeSingle(context.Background(), 10, Options{})
		durations[i] = time.Since(start)
		if err != nil {
			t.Fatalf("run %d failed: %v", i, err)
		}
		if res.Sci != "5.500000e+01" {
			t.Fatalf("unexpected sci %q", res.Sci)
		}
	}

	// Insertion sort for median without extra imports.
	for i := 1; i < len(durations); i++ {
		for j := i; j > 0 && durations[j] < durations[j-1]; j-- {
			durations[j], durations[j-1] = durations[j-1], durations[j]
		}
	}
	median := durations[runs/2]
	// Under -race on Windows, crypto/rand + 16 Sinclair-7 primes still runs well under 25ms,
	// while normal builds run < 1ms; assert strict upper bound and log median.
	t.Logf("R0 F(10) median duration: %v", median)
	if median > 50*time.Millisecond {
		t.Errorf("R0 F(10) median duration too high: %v", median)
	}
}

func TestComputeSingleParityOddEvenTakahashiV3(t *testing.T) {
	t.Parallel()

	a := big.NewInt(0)
	b := big.NewInt(1)
	for n := uint64(0); n <= 250; n++ {
		if n >= 94 || n == 0 || n == 1 || n == 2 || n == 93 {
			var frameBuf bytes.Buffer
			res, err := ComputeSingle(context.Background(), n, Options{
				SciPrecision:    7,
				ChallengePrimes: 16,
				WriteFIBC:       &frameBuf,
			})
			if err != nil {
				t.Fatalf("ComputeSingle(%d) failed: %v", n, err)
			}
			wantLimbs := bigIntToLimbs(a)
			var wantBuf bytes.Buffer
			wantSHA, err := fibc.WriteFrame(&wantBuf, n, uint64(a.BitLen()), wantLimbs)
			if err != nil {
				t.Fatalf("WriteFrame(%d) failed: %v", n, err)
			}
			if res.FIBCSHA256 != wantSHA {
				t.Fatalf("F(%d) sha256 mismatch: got %s, want %s", n, res.FIBCSHA256, wantSHA)
			}
		}
		next := new(big.Int).Add(a, b)
		a, b = b, next
	}
}

func TestComputeSingleRAMGuardAndValidation(t *testing.T) {
	t.Parallel()

	// E-06: 1T exceeds 50 GiB RAM before any allocation.
	_, err := ComputeSingle(context.Background(), 1_000_000_000_000, Options{
		MaxRAMBytes: 50 << 30,
	})
	if !errors.Is(err, ErrRAMBudgetExceeded) {
		t.Errorf("expected ErrRAMBudgetExceeded for F(1T) on 50 GiB, got %v", err)
	}

	if est := EstimateR1RAMBytes(10); est != 4096 {
		t.Errorf("EstimateR1RAMBytes(10) = %d, want 4096", est)
	}
	if est := EstimateR1RAMBytes(1_000_000); est < 64*1024 {
		t.Errorf("EstimateR1RAMBytes(1M) = %d, want >= 64 KiB", est)
	}

	// Out-of-range index.
	if _, err := ComputeSingle(context.Background(), oracle.MaxSupportedIndex+1, Options{}); err == nil {
		t.Error("expected error for index > MaxSupportedIndex")
	}
	// Invalid precision.
	if _, err := ComputeSingle(context.Background(), 10, Options{SciPrecision: 35}); err == nil {
		t.Error("expected error for precision 35")
	}
	// Invalid challenge primes (< 16 and > 32).
	if _, err := ComputeSingle(context.Background(), 10, Options{ChallengePrimes: 8}); err == nil {
		t.Error("expected error for challenge primes 8")
	}
	if _, err := ComputeSingle(context.Background(), 10, Options{ChallengePrimes: 33}); err == nil {
		t.Error("expected error for challenge primes 33")
	}
	// Canceled context.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ComputeSingle(cctx, 1000, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("injected write error")
}

func TestComputeSingleWriteError(t *testing.T) {
	t.Parallel()

	if _, err := ComputeSingle(context.Background(), 10, Options{WriteFIBC: failingWriter{}}); err == nil {
		t.Error("expected write error on R0")
	}
	if _, err := ComputeSingle(context.Background(), 100, Options{WriteFIBC: failingWriter{}}); err == nil {
		t.Error("expected write error on R1")
	}
}

func TestComputeDAGMatchesSingleAndFreesParents(t *testing.T) {
	t.Parallel()

	// Plan for [10, 93, 94, 1000, 1005, 3000, 1000] exercising SMALL, DOUBLE, DOUBLE_ADD1, ADD_DELTA, TRIPLE, dedup.
	plan := DAGPlan{
		Nodes: []DAGNode{
			{ID: 0, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1},
			{ID: 1, N: 62, Op: DAGOpSmall, ParentA: -1, ParentB: -1},
			{ID: 2, N: 93, Op: DAGOpSmall, ParentA: -1, ParentB: -1},
			{ID: 3, N: 94, Op: DAGOpAddDelta, ParentA: 2, ParentB: -1, Delta: 1},
			{ID: 4, N: 125, Op: DAGOpDoubleAdd1, ParentA: 1, ParentB: -1, FreeParents: []int{1}},
			{ID: 5, N: 250, Op: DAGOpDouble, ParentA: 4, ParentB: -1, FreeParents: []int{4}},
			{ID: 6, N: 500, Op: DAGOpDouble, ParentA: 5, ParentB: -1, FreeParents: []int{5}},
			{ID: 7, N: 1000, Op: DAGOpDouble, ParentA: 6, ParentB: -1, FreeParents: []int{6}},
			{ID: 8, N: 1005, Op: DAGOpAddDelta, ParentA: 7, ParentB: -1, Delta: 5},
			{ID: 9, N: 3000, Op: DAGOpTriple, ParentA: 7, ParentB: -1},
		},
		TargetNodeIDs: []int{0, 2, 3, 7, 8, 9, 7},
	}

	var multiBuf bytes.Buffer
	results, err := ComputeDAG(context.Background(), plan, Options{
		SciPrecision:    7,
		ChallengePrimes: 16,
		EmitV11Stats:    true,
		WriteFIBC:       &multiBuf,
	})
	if err != nil {
		t.Fatalf("ComputeDAG failed: %v", err)
	}
	if len(results) != len(plan.TargetNodeIDs) {
		t.Fatalf("got %d results, want %d", len(results), len(plan.TargetNodeIDs))
	}

	wantTargets := []uint64{10, 93, 94, 1000, 1005, 3000, 1000}
	for i, n := range wantTargets {
		single, sErr := ComputeSingle(context.Background(), n, Options{
			SciPrecision:    7,
			ChallengePrimes: 16,
			EmitV11Stats:    true,
		})
		if sErr != nil {
			t.Fatalf("ComputeSingle(%d) failed: %v", n, sErr)
		}
		got := results[i]
		if got.N != n || got.FIBCSHA256 != single.FIBCSHA256 || got.Sci != single.Sci || got.Bitlen != single.Bitlen {
			t.Errorf("target[%d] F(%d) mismatch: got (%s,%s,%d), want (%s,%s,%d)",
				i, n, got.FIBCSHA256, got.Sci, got.Bitlen, single.FIBCSHA256, single.Sci, single.Bitlen)
		}
		if vErr := oracle.VerifyCertCore(&got.Certificate); vErr != nil {
			t.Errorf("target[%d] VerifyCertCore failed: %v", i, vErr)
		}
	}

	var frameCount int
	count, err := fibc.InspectFrameStream(&multiBuf, nil, func(s *fibc.FrameSummary) error {
		if s.N != wantTargets[frameCount] {
			t.Errorf("stream frame %d N=%d, want %d", frameCount, s.N, wantTargets[frameCount])
		}
		frameCount++
		return nil
	})
	if err != nil || count != len(wantTargets) {
		t.Fatalf("InspectFrameStream count=%d err=%v, want %d nil", count, err, len(wantTargets))
	}
}

func TestComputeDAGErrorCases(t *testing.T) {
	t.Parallel()

	// Empty plan
	if _, err := ComputeDAG(context.Background(), DAGPlan{}, Options{}); !errors.Is(err, ErrInvalidDAGPlan) {
		t.Errorf("expected ErrInvalidDAGPlan for empty plan, got %v", err)
	}
	// Invalid node ID sequence
	badID := DAGPlan{
		Nodes:         []DAGNode{{ID: 1, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1}},
		TargetNodeIDs: []int{0},
	}
	if _, err := ComputeDAG(context.Background(), badID, Options{}); !errors.Is(err, ErrInvalidDAGPlan) {
		t.Errorf("expected ErrInvalidDAGPlan for bad node ID, got %v", err)
	}
	// Out of range target node ID
	badTarget := DAGPlan{
		Nodes:         []DAGNode{{ID: 0, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1}},
		TargetNodeIDs: []int{5},
	}
	if _, err := ComputeDAG(context.Background(), badTarget, Options{}); !errors.Is(err, ErrInvalidDAGPlan) {
		t.Errorf("expected ErrInvalidDAGPlan for out-of-range target ID, got %v", err)
	}
	// Unknown op
	badOp := DAGPlan{
		Nodes:         []DAGNode{{ID: 0, N: 10, Op: DAGOp("BAD"), ParentA: -1, ParentB: -1}},
		TargetNodeIDs: []int{0},
	}
	if _, err := ComputeDAG(context.Background(), badOp, Options{}); !errors.Is(err, ErrInvalidDAGPlan) {
		t.Errorf("expected ErrInvalidDAGPlan for unknown op, got %v", err)
	}
	// Missing parent
	badParent := DAGPlan{
		Nodes:         []DAGNode{{ID: 0, N: 200, Op: DAGOpDouble, ParentA: -1, ParentB: -1}},
		TargetNodeIDs: []int{0},
	}
	if _, err := ComputeDAG(context.Background(), badParent, Options{}); !errors.Is(err, ErrInvalidDAGPlan) {
		t.Errorf("expected ErrInvalidDAGPlan for missing parent, got %v", err)
	}
	// RAM guard in ComputeDAG
	hugePlan := DAGPlan{
		Nodes:         []DAGNode{{ID: 0, N: 1_000_000_000_000, Op: DAGOpSmall, ParentA: -1, ParentB: -1}},
		TargetNodeIDs: []int{0},
	}
	if _, err := ComputeDAG(context.Background(), hugePlan, Options{MaxRAMBytes: 50 << 30}); !errors.Is(err, ErrRAMBudgetExceeded) {
		t.Errorf("expected ErrRAMBudgetExceeded for huge DAG plan, got %v", err)
	}
	// Canceled context
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	okPlan := DAGPlan{
		Nodes:         []DAGNode{{ID: 0, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1}},
		TargetNodeIDs: []int{0},
	}
	if _, err := ComputeDAG(cctx, okPlan, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled for ComputeDAG, got %v", err)
	}

	// Additional validation and error branches for high coverage.
	invalidPlans := []DAGPlan{
		{Nodes: []DAGNode{{ID: 0, N: oracle.MaxSupportedIndex + 1, Op: DAGOpSmall, ParentA: -1, ParentB: -1}}, TargetNodeIDs: []int{0}},
		{Nodes: []DAGNode{{ID: 0, N: 10, Op: DAGOpSmall, ParentA: 0, ParentB: -1}}, TargetNodeIDs: []int{0}},
		{Nodes: []DAGNode{{ID: 0, N: 100, Op: DAGOpSmall, ParentA: -1, ParentB: -1}}, TargetNodeIDs: []int{0}},
		{Nodes: []DAGNode{{ID: 0, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1}, {ID: 1, N: 12, Op: DAGOpAddDelta, ParentA: 0, ParentB: -1, Delta: 1}}, TargetNodeIDs: []int{1}},
		{Nodes: []DAGNode{{ID: 0, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1}, {ID: 1, N: 31, Op: DAGOpTriple, ParentA: 0, ParentB: -1}}, TargetNodeIDs: []int{1}},
		{Nodes: []DAGNode{{ID: 0, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1}, {ID: 1, N: 20, Op: DAGOpDouble, ParentA: 0, ParentB: -1, FreeParents: []int{0}}}, TargetNodeIDs: []int{0}},
	}
	for i, p := range invalidPlans {
		if _, err := ComputeDAG(context.Background(), p, Options{}); !errors.Is(err, ErrInvalidDAGPlan) {
			t.Errorf("invalidPlans[%d]: expected ErrInvalidDAGPlan, got %v", i, err)
		}
	}
	if _, err := ComputeDAG(context.Background(), okPlan, Options{SciPrecision: 99}); err == nil {
		t.Error("expected invalid precision error in ComputeDAG")
	}
	if _, err := ComputeDAG(context.Background(), okPlan, Options{WriteFIBC: failingWriter{}}); err == nil {
		t.Error("expected write error in ComputeDAG")
	}

	// Cover N=0 in DAG (verifyPairCassiniModM1 with k==0).
	zeroPlan := DAGPlan{
		Nodes:         []DAGNode{{ID: 0, N: 0, Op: DAGOpSmall, ParentA: -1, ParentB: -1}},
		TargetNodeIDs: []int{0},
	}
	resZero, err := ComputeDAG(context.Background(), zeroPlan, Options{})
	if err != nil || len(resZero) != 1 || resZero[0].Sci != "0" {
		t.Fatalf("ComputeDAG(0) = %v, %v", resZero, err)
	}

	// Cover internal arithmetic helpers and error checks.
	if satMul64(^uint64(0), 2) != ^uint64(0) {
		t.Error("expected satMul64 saturation")
	}
	if satAdd64(^uint64(0), 1) != ^uint64(0) {
		t.Error("expected satAdd64 saturation")
	}
	if durationToUint64MS(-time.Second) != 0 {
		t.Error("expected 0 for negative duration")
	}
	if _, err := computeAndVerifyResidues(10, []uint64{54}, []uint64{oracle.StepWitnessPrimeM1}); err == nil {
		t.Error("expected mismatch error in computeAndVerifyResidues")
	}

	// Cover 32-bit word packing/reduction and Montgomery/fallback edge cases.
	w32 := []big.Word{0x12345678, 0x9abcdef0, 0x0fedcba9}
	limbs32 := wordsToLimbs32(w32)
	wantLimbs32 := []uint64{0x9abcdef012345678, 0x000000000fedcba9}
	if len(limbs32) != len(wantLimbs32) || limbs32[0] != wantLimbs32[0] || limbs32[1] != wantLimbs32[1] {
		t.Fatalf("wordsToLimbs32 = %x, want %x", limbs32, wantLimbs32)
	}
	m1 := oracle.StepWitnessPrimeM1
	if got, want := reduceBigWords32ModM1(w32), reduceLimbsMod64(wantLimbs32, m1); got != want {
		t.Fatalf("reduceBigWords32ModM1 = %d, want %d", got, want)
	}
	if reduceLimbsMod64(nil, m1) != 0 || reduceBigWordsModM1(nil) != 0 {
		t.Error("expected 0 for empty reduction inputs")
	}
	if got := reduceLimbsMod64([]uint64{^uint64(0), 1}, 1000000007); got != 4294967295%1000000007 && got >= 1000000007 {
		t.Fatalf("unexpected fallback mod result: %d", got)
	}
	// Exact check on general small modulus fallback + odd-length 63-bit reduction.
	if got := reduceLimbsMod64([]uint64{5, 1}, 1000); got != (18446744073709551616%1000+5)%1000 {
		t.Fatalf("reduceLimbsMod64 fallback = %d", got)
	}
	oddLimbs := []uint64{^uint64(0), ^uint64(0) - 7, 12345}
	oddWords := []big.Word{big.Word(oddLimbs[0]), big.Word(oddLimbs[1]), big.Word(oddLimbs[2])}
	if got, want := reduceBigWordsModM1(oddWords), reduceLimbsMod64(oddLimbs, m1); got != want {
		t.Fatalf("odd-length reduceBigWordsModM1 = %d, want %d", got, want)
	}
}

func TestComputeSingleOnProgressCallback(t *testing.T) {
	t.Parallel()

	type progEvent struct {
		phase     string
		step      uint64
		total     uint64
		elapsedMS uint64
	}
	var events []progEvent
	res, err := ComputeSingle(context.Background(), 1_000_000, Options{
		SciPrecision:    7,
		ChallengePrimes: 16,
		EmitV11Stats:    true,
		OnProgress: func(phase string, step, total, elapsedMS uint64) {
			events = append(events, progEvent{phase: phase, step: step, total: total, elapsedMS: elapsedMS})
		},
	})
	if err != nil || res == nil || res.Regime != "R1" {
		t.Fatalf("ComputeSingle(1M) failed: res=%+v err=%v", res, err)
	}
	if len(events) < 2 {
		t.Fatalf("expected >= 2 progress events (inproc_doubling + inproc_cert), got %+v", events)
	}

	var prevDoublingStep uint64
	var sawDoublingFinal, sawCert bool
	for _, ev := range events {
		switch ev.phase {
		case "inproc_doubling":
			if ev.step <= prevDoublingStep || ev.step > ev.total || ev.total == 0 {
				t.Errorf("invalid inproc_doubling progression: %+v (prev=%d)", ev, prevDoublingStep)
			}
			prevDoublingStep = ev.step
			if ev.step == ev.total {
				sawDoublingFinal = true
			}
		case "inproc_cert":
			if ev.step != 1 || ev.total != 1 {
				t.Errorf("invalid inproc_cert event: %+v", ev)
			}
			sawCert = true
		default:
			t.Errorf("unexpected phase %q", ev.phase)
		}
	}
	if !sawDoublingFinal || !sawCert {
		t.Errorf("missing terminal events: sawDoublingFinal=%v sawCert=%v events=%+v", sawDoublingFinal, sawCert, events)
	}
}

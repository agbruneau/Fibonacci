package fib

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func natToBigInt(x arith.Nat) *big.Int {
	x = arith.Trim(x)
	if len(x) == 0 {
		return new(big.Int)
	}
	// Convert 64-bit LE limbs to big-endian bytes (portable across 32/64-bit).
	buf := make([]byte, len(x)*8)
	for i, w := range x {
		off := (len(x) - 1 - i) * 8
		buf[off+0] = byte(w >> 56)
		buf[off+1] = byte(w >> 48)
		buf[off+2] = byte(w >> 40)
		buf[off+3] = byte(w >> 32)
		buf[off+4] = byte(w >> 24)
		buf[off+5] = byte(w >> 16)
		buf[off+6] = byte(w >> 8)
		buf[off+7] = byte(w)
	}
	return new(big.Int).SetBytes(buf)
}

func iterOracleBig(n uint64) (fib, lucas *big.Int) {
	fa, fb := big.NewInt(0), big.NewInt(1)
	la, lb := big.NewInt(2), big.NewInt(1)
	if n == 0 {
		return fa, la
	}
	if n == 1 {
		return fb, lb
	}
	tmp := new(big.Int)
	for i := uint64(2); i <= n; i++ {
		tmp.Add(fa, fb)
		fa.Set(fb)
		fb.Set(tmp)
		tmp.Add(la, lb)
		la.Set(lb)
		lb.Set(tmp)
	}
	return fb, lb
}

func TestRunnerCalculate_EntryOrder(t *testing.T) {
	t.Parallel()

	// NewRunner(nil) works and exposes Engine().
	r := NewRunner(nil)
	if r.Engine() == nil {
		t.Fatal("NewRunner(nil).Engine() == nil")
	}
	defer func() { _ = r.Engine().Close() }()

	// 1. Validate runs first (even if unaddressable and canceled).
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := r.Calculate(canceledCtx, ^uint64(0), Options{StrassenThreshold: -1}, nil)
	var inv InvalidOptionError
	if !errors.As(err, &inv) {
		t.Fatalf("expected InvalidOptionError first, got %T: %v", err, err)
	}

	// 2. CanCalculate runs before ctx.Err() (unaddressable and budget limit).
	_, err = r.Calculate(canceledCtx, 10_000_000_000_000_000, Options{}, nil)
	var memErr MemoryError
	if !errors.As(err, &memErr) || !memErr.Unaddressable {
		t.Fatalf("expected unaddressable MemoryError before ctx.Err(), got %T: %v", err, err)
	}

	_, err = r.Calculate(canceledCtx, 1_000_000, Options{MemoryLimitBytes: 1}, nil)
	if !errors.As(err, &memErr) || memErr.Unaddressable {
		t.Fatalf("expected addressable budget MemoryError before ctx.Err(), got %T: %v", err, err)
	}

	// 3. ctx.Err() checked before small-N fast path (n <= 93).
	_, err = r.Calculate(canceledCtx, 5, Options{}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled before small-N fast path, got %v", err)
	}
}

func TestFastUint64PrefixBoundaries(t *testing.T) {
	t.Parallel()

	r := NewRunner(arith.NewEngine(arith.EngineConfig{Workers: 2}))
	defer func() { _ = r.Engine().Close() }()

	indices := []uint64{0, 1, 2, 3, 4, 5, 10, 45, 46, 47, 91, 92, 93, 94, 95, 184, 185, 186, 187, 1000, 1001}
	for _, n := range indices {
		wantF, wantL := iterOracleBig(n)

		var lastP float64 = -1
		resF, err := r.Calculate(context.Background(), n, Options{Sequence: SequenceFib}, func(p float64) {
			lastP = p
		})
		if err != nil {
			t.Fatalf("fib(%d): %v", n, err)
		}
		if lastP != 1.0 {
			t.Fatalf("fib(%d) final progress = %v, want 1.0", n, lastP)
		}
		if resF.Lucas != nil {
			t.Fatalf("fib(%d) Lucas should be nil, got %v", n, resF.Lucas)
		}
		if n == 0 && len(resF.Fib) != 0 {
			t.Fatalf("fib(0) expected empty Nat, got %v", resF.Fib)
		}
		if natToBigInt(resF.Fib).Cmp(wantF) != 0 {
			t.Fatalf("fib(%d) mismatch", n)
		}

		resL, err := r.Calculate(context.Background(), n, Options{Sequence: SequenceLucas}, nil)
		if err != nil {
			t.Fatalf("lucas(%d): %v", n, err)
		}
		if resL.Fib != nil {
			t.Fatalf("lucas(%d) Fib should be nil", n)
		}
		if natToBigInt(resL.Lucas).Cmp(wantL) != 0 {
			t.Fatalf("lucas(%d) mismatch: got %v want %v", n, natToBigInt(resL.Lucas), wantL)
		}

		resP, err := r.Calculate(context.Background(), n, Options{Sequence: SequencePair}, nil)
		if err != nil {
			t.Fatalf("pair(%d): %v", n, err)
		}
		if natToBigInt(resP.Fib).Cmp(wantF) != 0 || natToBigInt(resP.Lucas).Cmp(wantL) != 0 {
			t.Fatalf("pair(%d) mismatch", n)
		}
		if n == 93 && len(resP.Lucas) != 2 {
			t.Fatalf("L(93) must be 65 bits (2 limbs), got %d limbs", len(resP.Lucas))
		}
	}
}

func TestFastCombineParallelTwoPass(t *testing.T) {
	t.Parallel()

	eng := arith.NewEngine(arith.EngineConfig{Workers: 4})
	defer func() { _ = eng.Close() }()

	const limbCount = parallelCombineThresholdLimbs + 777
	makePattern := func(seed uint64, n int) arith.Nat {
		w := make(arith.Nat, n)
		s := seed ^ 0x9e3779b97f4a7c15
		for i := range w {
			s ^= s << 13
			s ^= s >> 7
			s ^= s << 17
			w[i] = s
		}
		w[n-1] |= 1
		return w
	}
	makeOnes := func(n int) arith.Nat {
		w := make(arith.Nat, n)
		for i := range w {
			w[i] = ^uint64(0)
		}
		return w
	}

	cases := []struct {
		name string
		a    arith.Nat
		c    arith.Nat
	}{
		{"pseudorandom_len_c_eq_len_a_minus_1", makePattern(11, limbCount), makePattern(22, limbCount-1)},
		{"all_ones_len_c_eq_len_a_minus_1", makeOnes(limbCount), makeOnes(limbCount - 1)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Ensure sa >= 4*sc so 4*sa-sc, 3*sa-2*sc, 10*sa-5*sc stay positive.
			aScaled := arith.Lsh(nil, tc.a, 2)
			sa := aScaled
			sc := tc.c

			aBig := natToBigInt(sa)
			cBig := natToBigInt(sc)

			for _, delta := range []int{2, -2} {
				signMinus := delta < 0

				var dstA, dstC arith.Nat
				takahashiCombineOdd(eng, &dstA, &dstC, sa, sc, delta)

				wantA := new(big.Int).Sub(new(big.Int).Lsh(aBig, 2), cBig)
				wantA.Add(wantA, big.NewInt(int64(delta)))
				wantC := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(3), aBig), new(big.Int).Lsh(cBig, 1))
				wantC.Add(wantC, big.NewInt(int64(delta)))

				if natToBigInt(dstA).Cmp(wantA) != 0 || natToBigInt(dstC).Cmp(wantC) != 0 {
					t.Fatalf("takahashiCombineOdd(delta=%d) mismatch", delta)
				}

				var dstAE, dstCE arith.Nat
				takahashiCombineEven(eng, &dstAE, &dstCE, sa, sc, delta)
				wantCE := new(big.Int).Add(aBig, cBig)
				if natToBigInt(dstAE).Cmp(wantC) != 0 || natToBigInt(dstCE).Cmp(wantCE) != 0 {
					t.Fatalf("takahashiCombineEven(delta=%d) mismatch", delta)
				}

				// Test in-place takahashiCombinePairFinal with preallocated 2*len(a)+2 buffers,
				// verifying ZERO reallocation when len(c) == len(a) - 1.
				for _, nOdd := range []bool{false, true} {
					preCap := len(sa) + 2
					bufF := make(arith.Nat, len(sa), preCap)
					copy(bufF, sa)
					bufL := make(arith.Nat, len(sc), preCap)
					copy(bufL, sc)
					ptrF := &bufF[:cap(bufF)][cap(bufF)-1]
					ptrL := &bufL[:cap(bufL)][cap(bufL)-1]

					takahashiCombinePairFinal(eng, &bufF, &bufL, bufF, bufL, nOdd, signMinus)

					if &bufF[:cap(bufF)][cap(bufF)-1] != ptrF || &bufL[:cap(bufL)][cap(bufL)-1] != ptrL {
						t.Fatalf("takahashiCombinePairFinal(nOdd=%v) reallocated preallocated buffers", nOdd)
					}
					if !nOdd {
						wantL := new(big.Int).Add(new(big.Int).Mul(big.NewInt(5), aBig), big.NewInt(int64(delta)))
						if natToBigInt(bufF).Cmp(wantC) != 0 || natToBigInt(bufL).Cmp(wantL) != 0 {
							t.Fatalf("pairFinal even(delta=%d) mismatch", delta)
						}
					} else {
						wantL := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(10), aBig), new(big.Int).Mul(big.NewInt(5), cBig))
						wantL.Add(wantL, big.NewInt(int64(3*delta)))
						if natToBigInt(bufF).Cmp(wantA) != 0 || natToBigInt(bufL).Cmp(wantL) != 0 {
							t.Fatalf("pairFinal odd(delta=%d) mismatch", delta)
						}
					}
				}
			}

			evenOp := buildFinalEvenOperand(eng, sa, sc)
			wantEven := new(big.Int).Add(aBig, new(big.Int).Lsh(cBig, 1))
			if natToBigInt(evenOp).Cmp(wantEven) != 0 {
				t.Fatal("buildFinalEvenOperand mismatch")
			}

			xOdd, yOdd := buildFinalOddOperands(eng, sa, sc)
			wantX := new(big.Int).Sub(new(big.Int).Lsh(aBig, 1), cBig)
			wantY := new(big.Int).Add(new(big.Int).Lsh(aBig, 1), cBig)
			if natToBigInt(xOdd).Cmp(wantX) != 0 || natToBigInt(yOdd).Cmp(wantY) != 0 {
				t.Fatal("buildFinalOddOperands mismatch")
			}

			lOdd := buildLucasFinalOddOperand(eng, sa, sc)
			wantLOdd := new(big.Int).Add(new(big.Int).Mul(big.NewInt(3), aBig), cBig)
			if natToBigInt(lOdd).Cmp(wantLOdd) != 0 {
				t.Fatal("buildLucasFinalOddOperand mismatch")
			}
		})
	}
}

func TestFast_NonAliasingAndConcurrency(t *testing.T) {
	t.Parallel()

	eng := arith.NewEngine(arith.EngineConfig{Workers: 4})
	defer func() { _ = eng.Close() }()
	r := NewRunner(eng)

	// Mutation of returned Fib must not corrupt cached state across calls.
	r1, err := r.Calculate(context.Background(), 50_000, Options{FFTThreshold: 256}, nil)
	if err != nil {
		t.Fatalf("first calc: %v", err)
	}
	snap := r1.Fib.Clone()
	r1.Fib[0] ^= 0xDEADBEEF

	r2, err := r.Calculate(context.Background(), 50_000, Options{FFTThreshold: ThresholdDisabled}, nil)
	if err != nil {
		t.Fatalf("second calc (Tier 1 forced): %v", err)
	}
	if r2.Fib.Cmp(snap) != 0 {
		t.Fatal("r1 mutation affected r2 or Tier 1/Tier 2 mismatch")
	}

	// Concurrent calculations on a single Runner under -race.
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for g := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sizes := []uint64{1000, 10_000, 40_000}
			for i := range 2 {
				n := sizes[(id+i)%len(sizes)]
				res, calcErr := r.Calculate(context.Background(), n, Options{
					Sequence:     SequencePair,
					FFTThreshold: 256,
				}, nil)
				if calcErr != nil {
					errs <- calcErr
					return
				}
				if res.Fib.IsZero() || res.Lucas.IsZero() {
					errs <- errors.New("unexpected zero result")
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}

	// Direct coverage of internal small-prefix and in-place carry/borrow paths.
	if res0 := trySmallFromZero(SequenceFib); len(res0.Fib) != 0 || res0.Lucas != nil {
		t.Fatal("trySmallFromZero(fib) mismatch")
	}
	if res0 := trySmallFromZero(SequenceLucas); len(res0.Lucas) != 1 || res0.Lucas[0] != 2 {
		t.Fatal("trySmallFromZero(lucas) mismatch")
	}
	if res0 := trySmallFromZero(SequencePair); len(res0.Lucas) != 1 || res0.Lucas[0] != 2 {
		t.Fatal("trySmallFromZero(pair) mismatch")
	}
	if _, calcErr := r.calculateFast(context.Background(), 0, Options{Sequence: SequencePair}, nil); calcErr != nil {
		t.Fatalf("calculateFast(0): %v", calcErr)
	}
	if _, calcErr := r.calculateFast(context.Background(), 10, Options{Sequence: SequenceLucas}, nil); calcErr != nil {
		t.Fatalf("calculateFast(10, lucas): %v", calcErr)
	}
	if _, calcErr := r.calculateFast(context.Background(), 10, Options{Sequence: SequencePair}, nil); calcErr != nil {
		t.Fatalf("calculateFast(10, pair): %v", calcErr)
	}
	if smallResultFromPrefix(10, SequenceFib, 55).Fib[0] != 55 {
		t.Fatal("smallResultFromPrefix(fib) mismatch")
	}
	if smallResultFromPrefix(10, SequenceLucas, 55).Lucas[0] != 123 {
		t.Fatal("smallResultFromPrefix(lucas) mismatch")
	}

	carryNat := addUint64InPlace(arith.Nat{^uint64(0), ^uint64(0)}, 2)
	if len(carryNat) != 3 || carryNat[0] != 1 || carryNat[1] != 0 || carryNat[2] != 1 {
		t.Fatalf("addUint64InPlace multi-limb carry: %v", carryNat)
	}
	borrowNat := subUint64InPlace(carryNat, 2)
	if len(borrowNat) != 2 || borrowNat[0] != ^uint64(0) || borrowNat[1] != ^uint64(0) {
		t.Fatalf("subUint64InPlace multi-limb borrow: %v", borrowNat)
	}
	if got := addUint64InPlace(nil, 5); len(got) != 1 || got[0] != 5 {
		t.Fatalf("addUint64InPlace(nil, 5) = %v", got)
	}
	if got := addUint64InPlace(arith.Nat{5}, 0); len(got) != 1 || got[0] != 5 {
		t.Fatalf("addUint64InPlace(5, 0) = %v", got)
	}
	if got := subUint64InPlace(arith.Nat{5}, 0); len(got) != 1 || got[0] != 5 {
		t.Fatalf("subUint64InPlace(5, 0) = %v", got)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected underflow panic on subUint64InPlace(nil, 1)")
			}
		}()
		subUint64InPlace(nil, 1)
	}()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected underflow panic on subUint64InPlace(1, 2)")
			}
		}()
		subUint64InPlace(arith.Nat{1}, 2)
	}()
	if got := setNatUint64PreserveCap(make(arith.Nat, 2, 8), 0); len(got) != 0 || cap(got) != 8 {
		t.Fatalf("setNatUint64PreserveCap(0) = len=%d cap=%d", len(got), cap(got))
	}
	if p := stepProgress(1, 0); p != 1 {
		t.Fatalf("stepProgress(1, 0) = %v", p)
	}
	if p := stepProgress(25, 20); p != 0 {
		t.Fatalf("stepProgress(25, 20) = %v", p)
	}
	if cloneNatParallel(r.Engine(), nil) != nil {
		t.Fatal("cloneNatParallel(nil) != nil")
	}
	largeSrc := make(arith.Nat, parallelCombineThresholdLimbs+17)
	largeSrc[0] = 123
	largeSrc[len(largeSrc)-1] = 456
	clonedLarge := cloneNatParallel(r.Engine(), largeSrc)
	if clonedLarge.Cmp(largeSrc) != 0 {
		t.Fatal("cloneNatParallel(large) mismatch")
	}
}

func TestFast_ParallelFermatWindowAndDebugLog(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping >1M-bit parallel Fermat test in -short mode")
	}

	eng := arith.NewEngine(arith.EngineConfig{Workers: 4})
	defer func() { _ = eng.Close() }()
	r := NewRunner(eng)

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	// n = 6_000_000 has interior step F(1.5M) ~ 1.04M bits -> exercises executeFastStepFermatPar.
	for _, n := range []uint64{6_000_000, 6_000_001} {
		for _, seq := range []Sequence{SequenceFib, SequenceLucas, SequencePair} {
			res, err := r.Calculate(context.Background(), n, Options{
				Algo:              AlgorithmFast,
				Sequence:          seq,
				ParallelThreshold: DefaultParallelThreshold,
				FFTThreshold:      DefaultFFTThreshold,
				Logger:            logger,
			}, nil)
			if err != nil {
				t.Fatalf("fast(%d, %s): %v", n, seq, err)
			}
			if seq != SequenceLucas && res.Fib.IsZero() {
				t.Fatalf("fast(%d, %s) zero Fib", n, seq)
			}
			if seq != SequenceFib && res.Lucas.IsZero() {
				t.Fatalf("fast(%d, %s) zero Lucas", n, seq)
			}
		}
	}
	if !strings.Contains(logBuf.String(), "calculation completed") {
		t.Fatalf("expected debug log output, got %q", logBuf.String())
	}
}

package bigfft

import (
	"math/big"
	"os"
	"slices"
	"testing"
)

func makeKernelTestSlice(seed uint64, n int, p uint64) []uint64 {
	out := make([]uint64, n)
	s := seed ^ 0x9e3779b97f4a7c15
	// Inject critical boundary values first: 0, 1, p-2, p-1, 2^32, 2^40, 2^63.
	boundaries := [...]uint64{
		0, 1, 2, p - 1, p - 2, p - 3,
		(1 << 32) - 1, 1 << 32, (1 << 40) - 1, 1 << 40,
		(1 << 63) - 1, 1 << 63,
	}
	for i := range n {
		if i < len(boundaries) {
			out[i] = nttReduceWord(boundaries[i], p)
			continue
		}
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		out[i] = nttReduceWord(s, p)
	}
	return out
}

// TestNTTKernelParityBaselineVsASM cross-validates every dispatched NTT and
// Garner kernel in forced ASM mode against the portable math/bits reference
// kernels across all 3 primes, boundary residues, odd/even lengths, and full
// SqrNTTTo / MulNTTFinalTo (Direct and Compact).
// Does not call t.Parallel() because it toggles nttDispatchOverride.
func TestNTTKernelParityBaselineVsASM(t *testing.T) {
	orig := setNTTDispatchMode(nttDispatchAuto)
	t.Cleanup(func() { setNTTDispatchMode(orig) })

	// 1. Pointwise Sqr & Mul (lengths 0, 1, 2, 3, 4, 5, 17, 64, 257).
	for _, primeIdx := range []int{nttPrime1, nttPrime2, nttPrime3} {
		p := nttPrimes[primeIdx].p
		for _, n := range []int{0, 1, 2, 3, 4, 5, 17, 64, 257} {
			src := makeKernelTestSlice(uint64(1000+primeIdx*37+n), n, p)
			other := makeKernelTestSlice(uint64(2000+primeIdx*41+n), n, p)

			gotSqr := slices.Clone(src)
			wantSqr := slices.Clone(src)
			setNTTDispatchMode(nttDispatchASM)
			nttPointwiseSqr(gotSqr, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttPointwiseSqr(wantSqr, primeIdx)
			if !slices.Equal(gotSqr, wantSqr) {
				t.Fatalf("nttPointwiseSqr mismatch (prime=%d n=%d)", primeIdx, n)
			}

			gotMul := slices.Clone(src)
			wantMul := slices.Clone(src)
			setNTTDispatchMode(nttDispatchASM)
			nttPointwiseMul(gotMul, other, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttPointwiseMul(wantMul, other, primeIdx)
			if !slices.Equal(gotMul, wantMul) {
				t.Fatalf("nttPointwiseMul mismatch (prime=%d n=%d)", primeIdx, n)
			}
		}
	}

	// 2. L1 SmallStages (DIF & DIT) and Radix-4 stages (DIF & DIT) across all 3 primes.
	for _, primeIdx := range []int{nttPrime1, nttPrime2, nttPrime3} {
		p := nttPrimes[primeIdx].p
		plan := newNTTPlan(4096, 1, 12, primeIdx) // rows=64, m=64 -> Radix-4 step=16, 4 + SmallStages

		for _, n := range []int{0, 4, 8, 16, 64} {
			in := makeKernelTestSlice(uint64(3000+primeIdx*53+n), n, p)

			gotDIF, wantDIF := slices.Clone(in), slices.Clone(in)
			setNTTDispatchMode(nttDispatchASM)
			nttDIFSmallStages(gotDIF, plan.rowFwdTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDIFSmallStages(wantDIF, plan.rowFwdTw.w4, primeIdx)
			if !slices.Equal(gotDIF, wantDIF) {
				t.Fatalf("nttDIFSmallStages mismatch (prime=%d n=%d)", primeIdx, n)
			}

			gotDIT, wantDIT := slices.Clone(in), slices.Clone(in)
			setNTTDispatchMode(nttDispatchASM)
			nttDITSmallStages(gotDIT, plan.rowInvTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDITSmallStages(wantDIT, plan.rowInvTw.w4, primeIdx)
			if !slices.Equal(gotDIT, wantDIT) {
				t.Fatalf("nttDITSmallStages mismatch (prime=%d n=%d)", primeIdx, n)
			}
		}

		for _, st := range plan.rowFwdTw.r4Stages {
			in := makeKernelTestSlice(uint64(4000+primeIdx*59+st.step), plan.m, p)
			got, want := slices.Clone(in), slices.Clone(in)
			setNTTDispatchMode(nttDispatchASM)
			nttDIFRadix4Stage(got, st.step, st.tw1, st.tw2, st.tw3, plan.rowFwdTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDIFRadix4Stage(want, st.step, st.tw1, st.tw2, st.tw3, plan.rowFwdTw.w4, primeIdx)
			if !slices.Equal(got, want) {
				t.Fatalf("nttDIFRadix4Stage mismatch (prime=%d step=%d)", primeIdx, st.step)
			}
		}

		for _, st := range plan.rowInvTw.r4Stages {
			in := makeKernelTestSlice(uint64(5000+primeIdx*61+st.step), plan.m, p)
			got, want := slices.Clone(in), slices.Clone(in)
			setNTTDispatchMode(nttDispatchASM)
			nttDITRadix4Stage(got, st.step, st.tw1, st.tw2, st.tw3, plan.rowInvTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDITRadix4Stage(want, st.step, st.tw1, st.tw2, st.tw3, plan.rowInvTw.w4, primeIdx)
			if !slices.Equal(got, want) {
				t.Fatalf("nttDITRadix4Stage mismatch (prime=%d step=%d)", primeIdx, st.step)
			}
		}
	}

	// 3. Garner Stage 1 (x2) and Stage 2 (192-bit CRT + carry propagation),
	// including maximal residues (p1-1, p2-1, p3-1) and saturated incoming carries.
	for _, n := range []int{0, 1, 2, 7, 64, 513} {
		r1 := makeKernelTestSlice(uint64(6000+n), n, nttP1)
		r2 := makeKernelTestSlice(uint64(7000+n), n, nttP2)
		r3 := makeKernelTestSlice(uint64(8000+n), n, nttP3)
		if n >= 3 {
			// Force maximal residues to exercise worst-case 192-bit carry chains.
			r1[0], r2[0], r3[0] = nttP1-1, nttP2-1, nttP3-1
			r1[1], r2[1], r3[1] = nttP1-1, nttP2-1, nttP3-1
			r1[2], r2[2], r3[2] = 0, nttP2-1, nttP3-1
		}

		gotX2 := make([]uint64, n)
		wantX2 := make([]uint64, n)
		setNTTDispatchMode(nttDispatchASM)
		garnerStage1X2(gotX2, r1, r2)
		setNTTDispatchMode(nttDispatchBaseline)
		garnerStage1X2(wantX2, r1, r2)
		if !slices.Equal(gotX2, wantX2) {
			t.Fatalf("garnerStage1X2 mismatch (n=%d)", n)
		}

		for _, initCarry := range [][2]uint64{
			{0, 0},
			{^uint64(0), 0},
			{^uint64(0), ^uint64(0) >> 2},
			{1, 1},
		} {
			gotR1 := slices.Clone(r1)
			wantR1 := slices.Clone(r1)
			setNTTDispatchMode(nttDispatchASM)
			gLo, gHi := garnerCarryPass1ChunkWithCarry(gotR1, gotX2, r3, initCarry[0], initCarry[1])
			setNTTDispatchMode(nttDispatchBaseline)
			wLo, wHi := garnerCarryPass1ChunkWithCarry(wantR1, wantX2, r3, initCarry[0], initCarry[1])
			if gLo != wLo || gHi != wHi || !slices.Equal(gotR1, wantR1) {
				t.Fatalf("garnerCarryPass1ChunkWithCarry mismatch (n=%d init=%x): got=(%x,%x) want=(%x,%x)",
					n, initCarry, gLo, gHi, wLo, wHi)
			}
		}
	}

	// 4. End-to-end SqrNTTTo and MulNTTFinalTo (Direct + Compact) in BOTH forced
	// baseline and forced ASM modes across all radices r0 in {1, 3, 5}.
	for _, mode := range []int32{nttDispatchBaseline, nttDispatchASM} {
		setNTTDispatchMode(mode)
		for _, sz := range []int{400, 1200, 2300} {
			xw := makePatternWords(uint64(9000+sz), u64WordsToBigWords(sz))
			yw := makePatternWords(uint64(9500+sz), u64WordsToBigWords(sz))
			xBig, yBig := wordsToBigInt(xw), wordsToBigInt(yw)
			wantSqr := new(big.Int).Mul(xBig, xBig)
			wantMul := new(big.Int).Mul(xBig, yBig)

			gotSqr, err := SqrNTTTo(nil, xw)
			if err != nil || wordsToBigInt(gotSqr).Cmp(wantSqr) != 0 {
				t.Fatalf("mode=%d SqrNTTTo(sz=%d) mismatch: err=%v", mode, sz, err)
			}
			for _, compact := range []bool{false, true} {
				gotMul, mulErr := MulNTTFinalTo(nil, xw, yw, nil, nil, compact)
				if mulErr != nil || wordsToBigInt(gotMul).Cmp(wantMul) != 0 {
					t.Fatalf("mode=%d MulNTTFinalTo(sz=%d compact=%v) mismatch: err=%v", mode, sz, compact, mulErr)
				}
			}
		}
	}
}

func applyBenchNTTMode(b *testing.B) {
	b.Helper()
	mode := nttDispatchAuto
	switch os.Getenv("FIBCALC_BENCH_NTT_MODE") {
	case "baseline":
		mode = nttDispatchBaseline
	case "asm":
		mode = nttDispatchASM
	}
	orig := setNTTDispatchMode(mode)
	b.Cleanup(func() { setNTTDispatchMode(orig) })
}

// BenchmarkNTTKernel isolates each dispatched NTT and Garner kernel family for
// ABBA benchstat evaluation (set FIBCALC_BENCH_NTT_MODE=baseline or asm).
func BenchmarkNTTKernel(b *testing.B) {
	applyBenchNTTMode(b)

	const vecLen = 4096 // fits in L1D (32 KiB) so execution measures ALU throughput

	primeNames := [3]string{"P1", "P2", "P3"}
	for primeIdx, pName := range primeNames {
		p := nttPrimes[primeIdx].p
		plan := newNTTPlan(1<<18, 1, 18, primeIdx) // m=512 (step=128, 32, 8)
		r4 := plan.rowFwdTw.r4Stages[0]            // step=128 over m=512
		r4Inv := plan.rowInvTw.r4Stages[0]

		b.Run("DIFRadix4/"+pName, func(b *testing.B) {
			a := makeKernelTestSlice(11, plan.m, p)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				nttDIFRadix4Stage(a, r4.step, r4.tw1, r4.tw2, r4.tw3, plan.rowFwdTw.w4, primeIdx)
			}
		})

		b.Run("DITRadix4/"+pName, func(b *testing.B) {
			a := makeKernelTestSlice(12, plan.m, p)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				nttDITRadix4Stage(a, r4Inv.step, r4Inv.tw1, r4Inv.tw2, r4Inv.tw3, plan.rowInvTw.w4, primeIdx)
			}
		})

		b.Run("DIFSmallStages/"+pName, func(b *testing.B) {
			a := makeKernelTestSlice(13, vecLen, p)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				nttDIFSmallStages(a, plan.rowFwdTw.w4, primeIdx)
			}
		})

		b.Run("DITSmallStages/"+pName, func(b *testing.B) {
			a := makeKernelTestSlice(14, vecLen, p)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				nttDITSmallStages(a, plan.rowInvTw.w4, primeIdx)
			}
		})

		b.Run("PointwiseSqr/"+pName, func(b *testing.B) {
			a := makeKernelTestSlice(15, vecLen, p)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				nttPointwiseSqr(a, primeIdx)
			}
		})

		b.Run("PointwiseMul/"+pName, func(b *testing.B) {
			dst := makeKernelTestSlice(16, vecLen, p)
			src := makeKernelTestSlice(17, vecLen, p)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				nttPointwiseMul(dst, src, primeIdx)
			}
		})
	}

	b.Run("GarnerStage1X2", func(b *testing.B) {
		r1 := makeKernelTestSlice(21, vecLen, nttP1)
		r2 := makeKernelTestSlice(22, vecLen, nttP2)
		x2 := make([]uint64, vecLen)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			garnerStage1X2(x2, r1, r2)
		}
	})

	b.Run("GarnerCarryPass1Chunk", func(b *testing.B) {
		r1 := makeKernelTestSlice(23, vecLen, nttP1)
		r2 := makeKernelTestSlice(24, vecLen, nttP2)
		r3 := makeKernelTestSlice(25, vecLen, nttP3)
		x2 := make([]uint64, vecLen)
		garnerStage1X2(x2, r1, r2)
		work := make([]uint64, vecLen)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			copy(work, r1)
			_, _ = garnerCarryPass1Chunk(work, x2, r3)
		}
	})
}

package bigfft

import (
	"slices"
	"testing"

	"pgregory.net/rapid"
)

func drawNTTResidueSlice(rt *rapid.T, name string, length int, p uint64) []uint64 {
	boundaries := []uint64{
		0, 1, 2, nttReduceWord(p-1, p), nttReduceWord(p-2, p), nttReduceWord(p-3, p),
		nttReduceWord((1<<32)-1, p), nttReduceWord(1<<32, p), nttReduceWord((1<<40)-1, p), nttReduceWord(1<<40, p),
		nttReduceWord((1<<63)-1, p), nttReduceWord(1<<63, p),
	}
	elemGen := rapid.OneOf(
		rapid.SampledFrom(boundaries),
		rapid.Uint64Range(0, p-1),
	)
	return rapid.SliceOfN(elemGen, length, length).Draw(rt, name)
}

func TestNTTKernelsASMVsBaselineRapid(t *testing.T) {
	orig := setNTTDispatchMode(nttDispatchAuto)
	t.Cleanup(func() { setNTTDispatchMode(orig) })

	primes := []int{nttPrime1, nttPrime2, nttPrime3}
	plans := make([]*nttPlan, 3)
	for _, pIdx := range primes {
		plans[pIdx] = newNTTPlan(4096, 1, 12, pIdx) // rows=64, m=64, Radix-4 steps 16 & 4 + SmallStages
	}

	t.Run("PointwiseMulAndSqr", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			primeIdx := rapid.SampledFrom(primes).Draw(rt, "primeIdx")
			p := nttPrimes[primeIdx].p
			n := rapid.IntRange(0, 300).Draw(rt, "n")
			src := drawNTTResidueSlice(rt, "src", n, p)
			other := drawNTTResidueSlice(rt, "other", n, p)

			gotSqr, wantSqr := slices.Clone(src), slices.Clone(src)
			setNTTDispatchMode(nttDispatchASM)
			nttPointwiseSqr(gotSqr, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttPointwiseSqr(wantSqr, primeIdx)
			if !slices.Equal(gotSqr, wantSqr) {
				rt.Fatalf("nttPointwiseSqr mismatch (prime=%d n=%d)", primeIdx, n)
			}

			gotMul, wantMul := slices.Clone(src), slices.Clone(src)
			setNTTDispatchMode(nttDispatchASM)
			nttPointwiseMul(gotMul, other, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttPointwiseMul(wantMul, other, primeIdx)
			if !slices.Equal(gotMul, wantMul) {
				rt.Fatalf("nttPointwiseMul mismatch (prime=%d n=%d)", primeIdx, n)
			}
		})
	})

	t.Run("SmallStages", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			primeIdx := rapid.SampledFrom(primes).Draw(rt, "primeIdx")
			p := nttPrimes[primeIdx].p
			plan := plans[primeIdx]
			k4 := rapid.IntRange(0, 32).Draw(rt, "k4")
			n := k4 * 4
			in := drawNTTResidueSlice(rt, "in", n, p)

			gotDIF, wantDIF := slices.Clone(in), slices.Clone(in)
			setNTTDispatchMode(nttDispatchASM)
			nttDIFSmallStages(gotDIF, plan.rowFwdTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDIFSmallStages(wantDIF, plan.rowFwdTw.w4, primeIdx)
			if !slices.Equal(gotDIF, wantDIF) {
				rt.Fatalf("nttDIFSmallStages mismatch (prime=%d n=%d)", primeIdx, n)
			}

			gotDIT, wantDIT := slices.Clone(in), slices.Clone(in)
			setNTTDispatchMode(nttDispatchASM)
			nttDITSmallStages(gotDIT, plan.rowInvTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDITSmallStages(wantDIT, plan.rowInvTw.w4, primeIdx)
			if !slices.Equal(gotDIT, wantDIT) {
				rt.Fatalf("nttDITSmallStages mismatch (prime=%d n=%d)", primeIdx, n)
			}
		})
	})

	t.Run("Radix4", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			primeIdx := rapid.SampledFrom(primes).Draw(rt, "primeIdx")
			p := nttPrimes[primeIdx].p
			plan := plans[primeIdx]

			fwdIdx := rapid.IntRange(0, len(plan.rowFwdTw.r4Stages)-1).Draw(rt, "fwdStage")
			fwdSt := plan.rowFwdTw.r4Stages[fwdIdx]
			inFwd := drawNTTResidueSlice(rt, "inFwd", plan.m, p)
			gotFwd, wantFwd := slices.Clone(inFwd), slices.Clone(inFwd)
			setNTTDispatchMode(nttDispatchASM)
			nttDIFRadix4Stage(gotFwd, fwdSt.step, fwdSt.tw1, fwdSt.tw2, fwdSt.tw3, plan.rowFwdTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDIFRadix4Stage(wantFwd, fwdSt.step, fwdSt.tw1, fwdSt.tw2, fwdSt.tw3, plan.rowFwdTw.w4, primeIdx)
			if !slices.Equal(gotFwd, wantFwd) {
				rt.Fatalf("nttDIFRadix4Stage mismatch (prime=%d step=%d)", primeIdx, fwdSt.step)
			}

			invIdx := rapid.IntRange(0, len(plan.rowInvTw.r4Stages)-1).Draw(rt, "invStage")
			invSt := plan.rowInvTw.r4Stages[invIdx]
			inInv := drawNTTResidueSlice(rt, "inInv", plan.m, p)
			gotInv, wantInv := slices.Clone(inInv), slices.Clone(inInv)
			setNTTDispatchMode(nttDispatchASM)
			nttDITRadix4Stage(gotInv, invSt.step, invSt.tw1, invSt.tw2, invSt.tw3, plan.rowInvTw.w4, primeIdx)
			setNTTDispatchMode(nttDispatchBaseline)
			nttDITRadix4Stage(wantInv, invSt.step, invSt.tw1, invSt.tw2, invSt.tw3, plan.rowInvTw.w4, primeIdx)
			if !slices.Equal(gotInv, wantInv) {
				rt.Fatalf("nttDITRadix4Stage mismatch (prime=%d step=%d)", primeIdx, invSt.step)
			}
		})
	})

	t.Run("GarnerStage1AndCarryPass", func(t *testing.T) {
		carryGen := rapid.OneOf(
			rapid.SampledFrom([][2]uint64{
				{0, 0},
				{^uint64(0), 0},
				{^uint64(0), ^uint64(0) >> 2},
				{^uint64(0), ^uint64(0) >> 1},
				{1, 1},
			}),
			rapid.Custom(func(rt *rapid.T) [2]uint64 {
				return [2]uint64{
					rapid.Uint64().Draw(rt, "cLo"),
					rapid.Uint64Range(0, ^uint64(0)>>2).Draw(rt, "cHi"),
				}
			}),
		)

		rapid.Check(t, func(rt *rapid.T) {
			n := rapid.IntRange(0, 260).Draw(rt, "n")
			r1 := drawNTTResidueSlice(rt, "r1", n, nttP1)
			r2 := drawNTTResidueSlice(rt, "r2", n, nttP2)
			r3 := drawNTTResidueSlice(rt, "r3", n, nttP3)
			if n > 0 && rapid.Bool().Draw(rt, "saturateFirst") {
				r1[0], r2[0], r3[0] = nttP1-1, nttP2-1, nttP3-1
			}

			gotX2 := make([]uint64, n)
			wantX2 := make([]uint64, n)
			setNTTDispatchMode(nttDispatchASM)
			garnerStage1X2(gotX2, r1, r2)
			setNTTDispatchMode(nttDispatchBaseline)
			garnerStage1X2(wantX2, r1, r2)
			if !slices.Equal(gotX2, wantX2) {
				rt.Fatalf("garnerStage1X2 mismatch (n=%d)", n)
			}

			initCarry := carryGen.Draw(rt, "initCarry")
			gotR1 := slices.Clone(r1)
			wantR1 := slices.Clone(r1)
			setNTTDispatchMode(nttDispatchASM)
			gLo, gHi := garnerCarryPass1ChunkWithCarry(gotR1, gotX2, r3, initCarry[0], initCarry[1])
			setNTTDispatchMode(nttDispatchBaseline)
			wLo, wHi := garnerCarryPass1ChunkWithCarry(wantR1, wantX2, r3, initCarry[0], initCarry[1])
			if gLo != wLo || gHi != wHi || !slices.Equal(gotR1, wantR1) {
				rt.Fatalf("garnerCarryPass1ChunkWithCarry mismatch (n=%d init=%x): got=(%x,%x) want=(%x,%x)",
					n, initCarry, gLo, gHi, wLo, wHi)
			}
		})
	})
}

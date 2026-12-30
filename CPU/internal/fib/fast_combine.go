package fib

import (
	"math"
	"math/bits"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

const (
	parallelCombineThresholdLimbs = 65_536
	combineChunkLimbs             = 65_536
)

func resizeNatPreserveCap(dst arith.Nat, n int) arith.Nat {
	if cap(dst) >= n {
		return dst[:n]
	}
	return make(arith.Nat, n)
}

func setNatUint64PreserveCap(dst arith.Nat, v uint64) arith.Nat {
	if v == 0 {
		return dst[:0]
	}
	if cap(dst) >= 1 {
		dst = dst[:1]
		dst[0] = v
		return dst
	}
	return arith.Nat{v}
}

func addUint64InPlace(z arith.Nat, v uint64) arith.Nat {
	if v == 0 {
		return arith.Trim(z)
	}
	if len(z) == 0 {
		return append(z[:0], v)
	}
	sum, carry := bits.Add64(z[0], v, 0)
	z[0] = sum
	for i := 1; i < len(z) && carry != 0; i++ {
		z[i], carry = bits.Add64(z[i], carry, 0)
	}
	if carry != 0 {
		z = append(z, carry)
	}
	return arith.Trim(z)
}

func subUint64InPlace(z arith.Nat, v uint64) arith.Nat {
	if v == 0 {
		return arith.Trim(z)
	}
	if len(z) == 0 {
		panic("fib: subtraction underflow")
	}
	diff, borrow := bits.Sub64(z[0], v, 0)
	z[0] = diff
	for i := 1; i < len(z) && borrow != 0; i++ {
		z[i], borrow = bits.Sub64(z[i], borrow, 0)
	}
	if borrow != 0 {
		panic("fib: subtraction underflow")
	}
	return arith.Trim(z)
}

func addSignedCarry64(lo uint64, hi, carry int) (outLo uint64, outHi int) {
	if carry >= 0 {
		sum, c := bits.Add64(lo, uint64(carry&math.MaxInt), 0)
		return sum, hi + int(c&1)
	}
	diff, b := bits.Sub64(lo, uint64((-carry)&math.MaxInt), 0)
	return diff, hi - int(b&1)
}

func propagateSignedCarry(out arith.Nat, lo, hi, carry int) int {
	if carry > 0 {
		c := uint64(carry & math.MaxInt)
		for i := lo; i < hi && c != 0; i++ {
			out[i], c = bits.Add64(out[i], c, 0)
		}
		return int(c & 0xff)
	}
	if carry < 0 {
		b := uint64((-carry) & math.MaxInt)
		for i := lo; i < hi && b != 0; i++ {
			out[i], b = bits.Sub64(out[i], b, 0)
		}
		return -int(b & 0xff)
	}
	return 0
}

func runCombineChunks(eng *arith.Engine, numChunks int, fn func(c int)) {
	if numChunks <= 1 || eng == nil || eng.Workers() <= 1 {
		for c := range numChunks {
			fn(c)
		}
		return
	}
	eng.ParallelFor(numChunks, 1, func(lo, hi int) {
		for c := lo; c < hi; c++ {
			fn(c)
		}
	})
}

func takahashiCombineOddRange(outA, outC, sa, sc arith.Nat, lo, hi, carryA, carryC int) (outCarryA, outCarryC int) {
	for i := lo; i < hi; i++ {
		var a, b uint64
		if i < len(sa) {
			a = sa[i]
		}
		if i < len(sc) {
			b = sc[i]
		}
		loA, hiA := addSignedCarry64(a<<2, int((a>>62)&3), carryA)
		loA, bwA := bits.Sub64(loA, b, 0)
		outA[i] = loA
		carryA = hiA - int(bwA&1)

		lo3, c3 := bits.Add64(a<<1, a, 0)
		hi3 := int((a>>63)&1) + int(c3&1)
		loC, hiC := addSignedCarry64(lo3, hi3, carryC)
		loC, bwC := bits.Sub64(loC, b<<1, 0)
		outC[i] = loC
		carryC = hiC - int((b>>63)&1) - int(bwC&1)
	}
	return carryA, carryC
}

func takahashiCombineOdd(eng *arith.Engine, dstA, dstC *arith.Nat, sa, sc arith.Nat, delta int) {
	n := max(len(sa), len(sc))
	outA := resizeNatPreserveCap(*dstA, n+1)
	outC := resizeNatPreserveCap(*dstC, n+1)
	if n < parallelCombineThresholdLimbs || eng == nil || eng.Workers() <= 1 {
		cA, cC := takahashiCombineOddRange(outA, outC, sa, sc, 0, n, delta, delta)
		outA[n] = uint64(max(0, cA) & math.MaxInt)
		outC[n] = uint64(max(0, cC) & math.MaxInt)
		*dstA = arith.Trim(outA)
		*dstC = arith.Trim(outC)
		return
	}

	numChunks := (n + combineChunkLimbs - 1) / combineChunkLimbs
	chunkCA := make([]int, numChunks)
	chunkCC := make([]int, numChunks)
	runCombineChunks(eng, numChunks, func(c int) {
		lo := c * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		initCarry := 0
		if c == 0 {
			initCarry = delta
		}
		chunkCA[c], chunkCC[c] = takahashiCombineOddRange(outA, outC, sa, sc, lo, hi, initCarry, initCarry)
	})

	cA, cC := chunkCA[0], chunkCC[0]
	for c := 1; c < numChunks; c++ {
		lo := c * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		cA = chunkCA[c] + propagateSignedCarry(outA, lo, hi, cA)
		cC = chunkCC[c] + propagateSignedCarry(outC, lo, hi, cC)
	}
	outA[n] = uint64(max(0, cA) & math.MaxInt)
	outC[n] = uint64(max(0, cC) & math.MaxInt)
	*dstA = arith.Trim(outA)
	*dstC = arith.Trim(outC)
}

func takahashiCombineEvenRange(outA, outC, sa, sc arith.Nat, lo, hi, carryA int, carryC uint64) (outCarryA int, outCarryC uint64) {
	for i := lo; i < hi; i++ {
		var a, b uint64
		if i < len(sa) {
			a = sa[i]
		}
		if i < len(sc) {
			b = sc[i]
		}
		lo3, c3 := bits.Add64(a<<1, a, 0)
		hi3 := int((a>>63)&1) + int(c3&1)
		loA, hiA := addSignedCarry64(lo3, hi3, carryA)
		loA, bwA := bits.Sub64(loA, b<<1, 0)
		outA[i] = loA
		carryA = hiA - int((b>>63)&1) - int(bwA&1)

		outC[i], carryC = bits.Add64(a, b, carryC)
	}
	return carryA, carryC
}

func takahashiCombineEven(eng *arith.Engine, dstA, dstC *arith.Nat, sa, sc arith.Nat, delta int) {
	n := max(len(sa), len(sc))
	outA := resizeNatPreserveCap(*dstA, n+1)
	outC := resizeNatPreserveCap(*dstC, n+1)
	if n < parallelCombineThresholdLimbs || eng == nil || eng.Workers() <= 1 {
		cA, cC := takahashiCombineEvenRange(outA, outC, sa, sc, 0, n, delta, 0)
		outA[n] = uint64(max(0, cA) & math.MaxInt)
		outC[n] = cC
		*dstA = arith.Trim(outA)
		*dstC = arith.Trim(outC)
		return
	}

	numChunks := (n + combineChunkLimbs - 1) / combineChunkLimbs
	chunkCA := make([]int, numChunks)
	chunkCC := make([]uint64, numChunks)
	runCombineChunks(eng, numChunks, func(c int) {
		lo := c * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		initCarry := 0
		if c == 0 {
			initCarry = delta
		}
		chunkCA[c], chunkCC[c] = takahashiCombineEvenRange(outA, outC, sa, sc, lo, hi, initCarry, 0)
	})

	cA := chunkCA[0]
	cC := int(chunkCC[0] & 0xff)
	for c := 1; c < numChunks; c++ {
		lo := c * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		cA = chunkCA[c] + propagateSignedCarry(outA, lo, hi, cA)
		cC = int(chunkCC[c]&0xff) + propagateSignedCarry(outC, lo, hi, cC)
	}
	outA[n] = uint64(max(0, cA) & math.MaxInt)
	outC[n] = uint64(max(0, cC) & math.MaxInt)
	*dstA = arith.Trim(outA)
	*dstC = arith.Trim(outC)
}

func takahashiCombinePairFinalEvenRange(outF, outL, sa, sc arith.Nat, lo, hi, carryF, carryL int) (outCarryF, outCarryL int) {
	lenSa := len(sa)
	lenSc := len(sc)
	for i := lo; i < hi; i++ {
		var a, b uint64
		if i < lenSa {
			a = sa[i]
		}
		if i < lenSc {
			b = sc[i]
		}
		// F(2k) = 3*sa - 2*sc + delta
		lo3, c3 := bits.Add64(a<<1, a, 0)
		hi3 := int((a>>63)&1) + int(c3&1)
		loF, hiF := addSignedCarry64(lo3, hi3, carryF)
		loF, bwF := bits.Sub64(loF, b<<1, 0)
		outF[i] = loF
		carryF = hiF - int((b>>63)&1) - int(bwF&1)

		// L(2k) = 5*sa + delta
		hi5, lo5 := bits.Mul64(5, a)
		loL, hiL := addSignedCarry64(lo5, int(hi5&0xff), carryL)
		outL[i] = loL
		carryL = hiL
	}
	return carryF, carryL
}

func takahashiCombinePairFinalOddRange(outF, outL, sa, sc arith.Nat, lo, hi, carryF, carryL int) (outCarryF, outCarryL int) {
	lenSa := len(sa)
	lenSc := len(sc)
	for i := lo; i < hi; i++ {
		var a, b uint64
		if i < lenSa {
			a = sa[i]
		}
		if i < lenSc {
			b = sc[i]
		}
		// F(2k+1) = 4*sa - sc + delta
		loF, hiF := addSignedCarry64(a<<2, int((a>>62)&3), carryF)
		loF, bwF := bits.Sub64(loF, b, 0)
		outF[i] = loF
		carryF = hiF - int(bwF&1)

		// L(2k+1) = 10*sa - 5*sc + 3*delta
		hi10, lo10 := bits.Mul64(10, a)
		loL, hiL := addSignedCarry64(lo10, int(hi10&0xff), carryL)
		hi5, lo5 := bits.Mul64(5, b)
		loL, bwL := bits.Sub64(loL, lo5, 0)
		outL[i] = loL
		carryL = hiL - int(hi5&0xff) - int(bwL&1)
	}
	return carryF, carryL
}

// takahashiCombinePairFinal computes both F(n) and L(n) in a single linear pass
// from (sa, sc) = (F(k)^2, F(k-1)^2). Safe to alias dstFib == &sa and
// dstLucas == &sc when their backing capacities are >= max(len(sa),len(sc))+1.
func takahashiCombinePairFinal(eng *arith.Engine, dstFib, dstLucas *arith.Nat, sa, sc arith.Nat, nOdd, signMinus bool) {
	n := max(len(sa), len(sc))
	outF := resizeNatPreserveCap(*dstFib, n+1)
	outL := resizeNatPreserveCap(*dstLucas, n+1)
	delta := 2
	if signMinus {
		delta = -2
	}
	initCarryL := delta
	if nOdd {
		initCarryL = 3 * delta
	}

	runRange := takahashiCombinePairFinalEvenRange
	if nOdd {
		runRange = takahashiCombinePairFinalOddRange
	}

	if n < parallelCombineThresholdLimbs || eng == nil || eng.Workers() <= 1 {
		cF, cL := runRange(outF, outL, sa, sc, 0, n, delta, initCarryL)
		outF[n] = uint64(max(0, cF) & math.MaxInt)
		outL[n] = uint64(max(0, cL) & math.MaxInt)
		*dstFib = arith.Trim(outF)
		*dstLucas = arith.Trim(outL)
		return
	}

	numChunks := (n + combineChunkLimbs - 1) / combineChunkLimbs
	chunkCF := make([]int, numChunks)
	chunkCL := make([]int, numChunks)
	runCombineChunks(eng, numChunks, func(c int) {
		lo := c * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		cF0, cL0 := 0, 0
		if c == 0 {
			cF0, cL0 = delta, initCarryL
		}
		chunkCF[c], chunkCL[c] = runRange(outF, outL, sa, sc, lo, hi, cF0, cL0)
	})

	cF, cL := chunkCF[0], chunkCL[0]
	for c := 1; c < numChunks; c++ {
		lo := c * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		cF = chunkCF[c] + propagateSignedCarry(outF, lo, hi, cF)
		cL = chunkCL[c] + propagateSignedCarry(outL, lo, hi, cL)
	}
	outF[n] = uint64(max(0, cF) & math.MaxInt)
	outL[n] = uint64(max(0, cL) & math.MaxInt)
	*dstFib = arith.Trim(outF)
	*dstLucas = arith.Trim(outL)
}

func buildFinalEvenRange(out, a, c arith.Nat, lo, hi int) uint64 {
	var carry uint64
	for i := lo; i < hi; i++ {
		var av, cv uint64
		if i < len(a) {
			av = a[i]
		}
		if i < len(c) {
			cv = c[i]
		}
		s1, c1 := bits.Add64(av, cv<<1, 0)
		s2, c2 := bits.Add64(s1, carry, 0)
		out[i] = s2
		carry = (cv >> 63) + c1 + c2
	}
	return carry
}

func fillFinalEvenOperand(eng *arith.Engine, out, a, c arith.Nat, n int) arith.Nat {
	if n == 0 {
		return out[:0]
	}
	if n < parallelCombineThresholdLimbs || eng == nil || eng.Workers() <= 1 {
		out[n] = buildFinalEvenRange(out, a, c, 0, n)
		return arith.Trim(out)
	}
	numChunks := (n + combineChunkLimbs - 1) / combineChunkLimbs
	carries := make([]uint64, numChunks)
	runCombineChunks(eng, numChunks, func(chunk int) {
		lo := chunk * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		carries[chunk] = buildFinalEvenRange(out, a, c, lo, hi)
	})
	carry := int(carries[0] & 0xff)
	for chunk := 1; chunk < numChunks; chunk++ {
		lo := chunk * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		carry = int(carries[chunk]&0xff) + propagateSignedCarry(out, lo, hi, carry)
	}
	out[n] = uint64(max(0, carry) & math.MaxInt)
	return arith.Trim(out)
}

func buildFinalEvenOperand(eng *arith.Engine, a, c arith.Nat) arith.Nat {
	n := max(len(a), len(c))
	if n == 0 {
		return nil
	}
	out := make(arith.Nat, n+1)
	return fillFinalEvenOperand(eng, out, a, c, n)
}

func buildFinalEvenOperandInto(eng *arith.Engine, dst *arith.Nat, a, c arith.Nat) {
	n := max(len(a), len(c))
	out := resizeNatPreserveCap(*dst, n+1)
	*dst = fillFinalEvenOperand(eng, out, a, c, n)
}

func buildFinalOddRange(xOut, yOut, a, c arith.Nat, lo, hi int) (outCarryX int, outCarryY uint64) {
	carryX := 0
	var carryY uint64
	for i := lo; i < hi; i++ {
		var av, cv uint64
		if i < len(a) {
			av = a[i]
		}
		if i < len(c) {
			cv = c[i]
		}
		a2Lo := av << 1
		a2Hi := int((av >> 63) & 1)

		loX, hiX := addSignedCarry64(a2Lo, a2Hi, carryX)
		loX, bwX := bits.Sub64(loX, cv, 0)
		xOut[i] = loX
		carryX = hiX - int(bwX&1)

		s1, c1 := bits.Add64(a2Lo, cv, 0)
		s2, c2 := bits.Add64(s1, carryY, 0)
		yOut[i] = s2
		carryY = uint64(a2Hi&1) + c1 + c2
	}
	return carryX, carryY
}

func fillFinalOddOperands(eng *arith.Engine, xOut, yOut, a, c arith.Nat, n int) (xRes, yRes arith.Nat) {
	if n == 0 {
		return xOut[:0], yOut[:0]
	}
	if n < parallelCombineThresholdLimbs || eng == nil || eng.Workers() <= 1 {
		cX, cY := buildFinalOddRange(xOut, yOut, a, c, 0, n)
		xOut[n] = uint64(max(0, cX) & math.MaxInt)
		yOut[n] = cY
		return arith.Trim(xOut), arith.Trim(yOut)
	}
	numChunks := (n + combineChunkLimbs - 1) / combineChunkLimbs
	chunkCX := make([]int, numChunks)
	chunkCY := make([]uint64, numChunks)
	runCombineChunks(eng, numChunks, func(chunk int) {
		lo := chunk * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		chunkCX[chunk], chunkCY[chunk] = buildFinalOddRange(xOut, yOut, a, c, lo, hi)
	})
	cX := chunkCX[0]
	cY := int(chunkCY[0] & 0xff)
	for chunk := 1; chunk < numChunks; chunk++ {
		lo := chunk * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		cX = chunkCX[chunk] + propagateSignedCarry(xOut, lo, hi, cX)
		cY = int(chunkCY[chunk]&0xff) + propagateSignedCarry(yOut, lo, hi, cY)
	}
	xOut[n] = uint64(max(0, cX) & math.MaxInt)
	yOut[n] = uint64(max(0, cY) & math.MaxInt)
	return arith.Trim(xOut), arith.Trim(yOut)
}

func buildFinalOddOperands(eng *arith.Engine, a, c arith.Nat) (xRes, yRes arith.Nat) {
	n := max(len(a), len(c))
	if n == 0 {
		return nil, nil
	}
	xOut := make(arith.Nat, n+1)
	yOut := make(arith.Nat, n+1)
	return fillFinalOddOperands(eng, xOut, yOut, a, c, n)
}

func buildFinalOddOperandsInto(eng *arith.Engine, dstX, dstY *arith.Nat, a, c arith.Nat) {
	n := max(len(a), len(c))
	xOut := resizeNatPreserveCap(*dstX, n+1)
	yOut := resizeNatPreserveCap(*dstY, n+1)
	*dstX, *dstY = fillFinalOddOperands(eng, xOut, yOut, a, c, n)
}

func buildLucasOddRange(out, a, c arith.Nat, lo, hi int) uint64 {
	var carry uint64
	for i := lo; i < hi; i++ {
		var av, cv uint64
		if i < len(a) {
			av = a[i]
		}
		if i < len(c) {
			cv = c[i]
		}
		lo3, c3 := bits.Add64(av<<1, av, 0)
		hi3 := (av >> 63) + c3
		s1, c1 := bits.Add64(lo3, cv, 0)
		s2, c2 := bits.Add64(s1, carry, 0)
		out[i] = s2
		carry = hi3 + c1 + c2
	}
	return carry
}

func fillLucasOddOperand(eng *arith.Engine, out, a, c arith.Nat, n int) arith.Nat {
	if n == 0 {
		return out[:0]
	}
	if n < parallelCombineThresholdLimbs || eng == nil || eng.Workers() <= 1 {
		out[n] = buildLucasOddRange(out, a, c, 0, n)
		return arith.Trim(out)
	}
	numChunks := (n + combineChunkLimbs - 1) / combineChunkLimbs
	carries := make([]uint64, numChunks)
	runCombineChunks(eng, numChunks, func(chunk int) {
		lo := chunk * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		carries[chunk] = buildLucasOddRange(out, a, c, lo, hi)
	})
	carry := int(carries[0] & 0xff)
	for chunk := 1; chunk < numChunks; chunk++ {
		lo := chunk * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		carry = int(carries[chunk]&0xff) + propagateSignedCarry(out, lo, hi, carry)
	}
	out[n] = uint64(max(0, carry) & math.MaxInt)
	return arith.Trim(out)
}

func buildLucasFinalOddOperand(eng *arith.Engine, a, c arith.Nat) arith.Nat {
	n := max(len(a), len(c))
	if n == 0 {
		return nil
	}
	out := make(arith.Nat, n+1)
	return fillLucasOddOperand(eng, out, a, c, n)
}

func buildLucasFinalOddOperandInto(eng *arith.Engine, dst *arith.Nat, a, c arith.Nat) {
	n := max(len(a), len(c))
	out := resizeNatPreserveCap(*dst, n+1)
	*dst = fillLucasOddOperand(eng, out, a, c, n)
}

func cloneNatParallel(eng *arith.Engine, src arith.Nat) arith.Nat {
	n := len(src)
	if n == 0 {
		return nil
	}
	dst := make(arith.Nat, n)
	if n < parallelCombineThresholdLimbs || eng == nil || eng.Workers() <= 1 {
		copy(dst, src)
		return dst
	}
	numChunks := (n + combineChunkLimbs - 1) / combineChunkLimbs
	runCombineChunks(eng, numChunks, func(chunk int) {
		lo := chunk * combineChunkLimbs
		hi := min(lo+combineChunkLimbs, n)
		copy(dst[lo:hi], src[lo:hi])
	})
	return dst
}

package arith

import "math/bits"

type nttKernelTable struct {
	pureGo       bool
	bmi2ADX      bool
	pointwiseSqr [3]func(a []uint64)
	pointwiseMul [3]func(dst, src []uint64)
	difSmall4    [3]func(a []uint64, w4 uint64)
	ditSmall4    [3]func(a []uint64, w4Inv uint64)
	difRadix4    [3]func(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)
	ditRadix4    [3]func(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)
	garnerStage1 func(x2Out, r1, r2 []uint64)
	garnerCarry1 func(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64)
}

func pureGoNTTKernels() nttKernelTable {
	return nttKernelTable{
		pureGo: true,
		pointwiseSqr: [3]func(a []uint64){
			nttPointwiseSqrP1Ref,
			nttPointwiseSqrP2Ref,
			nttPointwiseSqrP3Ref,
		},
		pointwiseMul: [3]func(dst, src []uint64){
			nttPointwiseMulP1Ref,
			nttPointwiseMulP2Ref,
			nttPointwiseMulP3Ref,
		},
		difSmall4: [3]func(a []uint64, w4 uint64){
			nttDIFSmallStagesP1Ref,
			nttDIFSmallStagesP2Ref,
			nttDIFSmallStagesP3Ref,
		},
		ditSmall4: [3]func(a []uint64, w4Inv uint64){
			nttDITSmallStagesP1Ref,
			nttDITSmallStagesP2Ref,
			nttDITSmallStagesP3Ref,
		},
		difRadix4: [3]func(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64){
			nttDIFRadix4StageP1Ref,
			nttDIFRadix4StageP2Ref,
			nttDIFRadix4StageP3Ref,
		},
		ditRadix4: [3]func(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64){
			nttDITRadix4StageP1Ref,
			nttDITRadix4StageP2Ref,
			nttDITRadix4StageP3Ref,
		},
		garnerStage1: garnerStage1X2Ref,
		garnerCarry1: garnerCarryPass1ChunkWithCarryRef,
	}
}

func (e *Engine) nttPointwiseSqr(primeIdx int, a []uint64) {
	e.nttOps.pointwiseSqr[primeIdx](a)
}

func (e *Engine) nttPointwiseMul(primeIdx int, dst, src []uint64) {
	n := min(len(dst), len(src))
	if n == 0 {
		return
	}
	e.nttOps.pointwiseMul[primeIdx](dst[:n], src[:n])
}

func (e *Engine) nttDIFSmall4(primeIdx int, a []uint64, w4 uint64) {
	n := len(a) &^ 3
	if n == 0 {
		return
	}
	e.nttOps.difSmall4[primeIdx](a[:n], w4)
}

func (e *Engine) nttDITSmall4(primeIdx int, a []uint64, w4Inv uint64) {
	n := len(a) &^ 3
	if n == 0 {
		return
	}
	e.nttOps.ditSmall4[primeIdx](a[:n], w4Inv)
}

func (e *Engine) nttDIFRadix4(primeIdx int, a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64) {
	if step <= 0 || len(a) < 4*step || len(a)%(4*step) != 0 {
		panic("arith.nttDIFRadix4: invalid span")
	}
	if len(tw1) < step || len(tw2) < step || len(tw3) < step {
		panic("arith.nttDIFRadix4: twiddle slice too short")
	}
	e.nttOps.difRadix4[primeIdx](a, step, tw1, tw2, tw3, w4)
}

func (e *Engine) nttDITRadix4(primeIdx int, a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64) {
	if step <= 0 || len(a) < 4*step || len(a)%(4*step) != 0 {
		panic("arith.nttDITRadix4: invalid span")
	}
	if len(tw1) < step || len(tw2) < step || len(tw3) < step {
		panic("arith.nttDITRadix4: twiddle slice too short")
	}
	e.nttOps.ditRadix4[primeIdx](a, step, tw1, tw2, tw3, w4Inv)
}

func (e *Engine) garnerStage1(x2Out, r1, r2 []uint64) {
	n := min(len(x2Out), min(len(r1), len(r2)))
	if n == 0 {
		return
	}
	e.nttOps.garnerStage1(x2Out[:n], r1[:n], r2[:n])
}

func (e *Engine) garnerCarry1(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64) {
	n := min(len(r1InOut), min(len(x2), len(r3)))
	if n == 0 {
		return carryLo, carryHi
	}
	return e.nttOps.garnerCarry1(r1InOut[:n], x2[:n], r3[:n], carryLo, carryHi)
}

func nttPointwiseSqrP1Ref(a []uint64) {
	for i, v := range a {
		a[i] = nttMulModP1(v, v)
	}
}

func nttPointwiseSqrP2Ref(a []uint64) {
	for i, v := range a {
		a[i] = nttMulModP2(v, v)
	}
}

func nttPointwiseSqrP3Ref(a []uint64) {
	for i, v := range a {
		a[i] = nttMulMontP3(v, v)
	}
}

func nttPointwiseMulP1Ref(dst, src []uint64) {
	_ = src[len(dst)-1]
	for i, v := range dst {
		dst[i] = nttMulModP1(v, src[i])
	}
}

func nttPointwiseMulP2Ref(dst, src []uint64) {
	_ = src[len(dst)-1]
	for i, v := range dst {
		dst[i] = nttMulModP2(v, src[i])
	}
}

func nttPointwiseMulP3Ref(dst, src []uint64) {
	_ = src[len(dst)-1]
	for i, v := range dst {
		dst[i] = nttMulMontP3(v, src[i])
	}
}

func nttDIFSmallStagesP1Ref(a []uint64, w4 uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		s0 := nttAddMod(b[0], b[2], nttP1)
		d0 := nttSubMod(b[0], b[2], nttP1)
		s1 := nttAddMod(b[1], b[3], nttP1)
		d1 := nttMulModP1(nttSubMod(b[1], b[3], nttP1), w4)
		b[0] = nttAddMod(s0, s1, nttP1)
		b[1] = nttSubMod(s0, s1, nttP1)
		b[2] = nttAddMod(d0, d1, nttP1)
		b[3] = nttSubMod(d0, d1, nttP1)
	}
}

func nttDIFSmallStagesP2Ref(a []uint64, w4 uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		s0 := nttAddMod(b[0], b[2], nttP2)
		d0 := nttSubMod(b[0], b[2], nttP2)
		s1 := nttAddMod(b[1], b[3], nttP2)
		d1 := nttMulModP2(nttSubMod(b[1], b[3], nttP2), w4)
		b[0] = nttAddMod(s0, s1, nttP2)
		b[1] = nttSubMod(s0, s1, nttP2)
		b[2] = nttAddMod(d0, d1, nttP2)
		b[3] = nttSubMod(d0, d1, nttP2)
	}
}

func nttDIFSmallStagesP3Ref(a []uint64, w4 uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		s0 := nttAddMod(b[0], b[2], nttP3)
		d0 := nttSubMod(b[0], b[2], nttP3)
		s1 := nttAddMod(b[1], b[3], nttP3)
		d1 := nttMulMontP3(nttSubMod(b[1], b[3], nttP3), w4)
		b[0] = nttAddMod(s0, s1, nttP3)
		b[1] = nttSubMod(s0, s1, nttP3)
		b[2] = nttAddMod(d0, d1, nttP3)
		b[3] = nttSubMod(d0, d1, nttP3)
	}
}

func nttDITSmallStagesP1Ref(a []uint64, w4Inv uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		s0 := nttAddMod(b[0], b[1], nttP1)
		s1 := nttSubMod(b[0], b[1], nttP1)
		d0 := nttAddMod(b[2], b[3], nttP1)
		d1 := nttMulModP1(nttSubMod(b[2], b[3], nttP1), w4Inv)
		b[0] = nttAddMod(s0, d0, nttP1)
		b[1] = nttAddMod(s1, d1, nttP1)
		b[2] = nttSubMod(s0, d0, nttP1)
		b[3] = nttSubMod(s1, d1, nttP1)
	}
}

func nttDITSmallStagesP2Ref(a []uint64, w4Inv uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		s0 := nttAddMod(b[0], b[1], nttP2)
		s1 := nttSubMod(b[0], b[1], nttP2)
		d0 := nttAddMod(b[2], b[3], nttP2)
		d1 := nttMulModP2(nttSubMod(b[2], b[3], nttP2), w4Inv)
		b[0] = nttAddMod(s0, d0, nttP2)
		b[1] = nttAddMod(s1, d1, nttP2)
		b[2] = nttSubMod(s0, d0, nttP2)
		b[3] = nttSubMod(s1, d1, nttP2)
	}
}

func nttDITSmallStagesP3Ref(a []uint64, w4Inv uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		s0 := nttAddMod(b[0], b[1], nttP3)
		s1 := nttSubMod(b[0], b[1], nttP3)
		d0 := nttAddMod(b[2], b[3], nttP3)
		d1 := nttMulMontP3(nttSubMod(b[2], b[3], nttP3), w4Inv)
		b[0] = nttAddMod(s0, d0, nttP3)
		b[1] = nttAddMod(s1, d1, nttP3)
		b[2] = nttSubMod(s0, d0, nttP3)
		b[3] = nttSubMod(s1, d1, nttP3)
	}
}

func nttDIFRadix4StageP1Ref(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0, b1 := a[base:base+step], a[base+step:base+2*step]
		b2, b3 := a[base+2*step:base+3*step], a[base+3*step:base+span]
		for j := range step {
			x0, x1, x2, x3 := b0[j], b1[j], b2[j], b3[j]
			s0 := nttAddMod(x0, x2, nttP1)
			d0 := nttSubMod(x0, x2, nttP1)
			s1 := nttAddMod(x1, x3, nttP1)
			d1 := nttMulModP1(nttSubMod(x1, x3, nttP1), w4)
			b0[j] = nttAddMod(s0, s1, nttP1)
			b1[j] = nttMulModP1(nttSubMod(s0, s1, nttP1), tw2[j])
			b2[j] = nttMulModP1(nttAddMod(d0, d1, nttP1), tw1[j])
			b3[j] = nttMulModP1(nttSubMod(d0, d1, nttP1), tw3[j])
		}
	}
}

func nttDIFRadix4StageP2Ref(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0, b1 := a[base:base+step], a[base+step:base+2*step]
		b2, b3 := a[base+2*step:base+3*step], a[base+3*step:base+span]
		for j := range step {
			x0, x1, x2, x3 := b0[j], b1[j], b2[j], b3[j]
			s0 := nttAddMod(x0, x2, nttP2)
			d0 := nttSubMod(x0, x2, nttP2)
			s1 := nttAddMod(x1, x3, nttP2)
			d1 := nttMulModP2(nttSubMod(x1, x3, nttP2), w4)
			b0[j] = nttAddMod(s0, s1, nttP2)
			b1[j] = nttMulModP2(nttSubMod(s0, s1, nttP2), tw2[j])
			b2[j] = nttMulModP2(nttAddMod(d0, d1, nttP2), tw1[j])
			b3[j] = nttMulModP2(nttSubMod(d0, d1, nttP2), tw3[j])
		}
	}
}

func nttDIFRadix4StageP3Ref(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0, b1 := a[base:base+step], a[base+step:base+2*step]
		b2, b3 := a[base+2*step:base+3*step], a[base+3*step:base+span]
		for j := range step {
			x0, x1, x2, x3 := b0[j], b1[j], b2[j], b3[j]
			s0 := nttAddMod(x0, x2, nttP3)
			d0 := nttSubMod(x0, x2, nttP3)
			s1 := nttAddMod(x1, x3, nttP3)
			d1 := nttMulMontP3(nttSubMod(x1, x3, nttP3), w4)
			b0[j] = nttAddMod(s0, s1, nttP3)
			b1[j] = nttMulMontP3(nttSubMod(s0, s1, nttP3), tw2[j])
			b2[j] = nttMulMontP3(nttAddMod(d0, d1, nttP3), tw1[j])
			b3[j] = nttMulMontP3(nttSubMod(d0, d1, nttP3), tw3[j])
		}
	}
}

func nttDITRadix4StageP1Ref(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0, b1 := a[base:base+step], a[base+step:base+2*step]
		b2, b3 := a[base+2*step:base+3*step], a[base+3*step:base+span]
		for j := range step {
			a0 := b0[j]
			a1 := nttMulModP1(b1[j], tw2[j])
			a2 := nttMulModP1(b2[j], tw1[j])
			a3 := nttMulModP1(b3[j], tw3[j])
			s0 := nttAddMod(a0, a1, nttP1)
			s1 := nttSubMod(a0, a1, nttP1)
			d0 := nttAddMod(a2, a3, nttP1)
			d1 := nttMulModP1(nttSubMod(a2, a3, nttP1), w4Inv)
			b0[j] = nttAddMod(s0, d0, nttP1)
			b1[j] = nttAddMod(s1, d1, nttP1)
			b2[j] = nttSubMod(s0, d0, nttP1)
			b3[j] = nttSubMod(s1, d1, nttP1)
		}
	}
}

func nttDITRadix4StageP2Ref(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0, b1 := a[base:base+step], a[base+step:base+2*step]
		b2, b3 := a[base+2*step:base+3*step], a[base+3*step:base+span]
		for j := range step {
			a0 := b0[j]
			a1 := nttMulModP2(b1[j], tw2[j])
			a2 := nttMulModP2(b2[j], tw1[j])
			a3 := nttMulModP2(b3[j], tw3[j])
			s0 := nttAddMod(a0, a1, nttP2)
			s1 := nttSubMod(a0, a1, nttP2)
			d0 := nttAddMod(a2, a3, nttP2)
			d1 := nttMulModP2(nttSubMod(a2, a3, nttP2), w4Inv)
			b0[j] = nttAddMod(s0, d0, nttP2)
			b1[j] = nttAddMod(s1, d1, nttP2)
			b2[j] = nttSubMod(s0, d0, nttP2)
			b3[j] = nttSubMod(s1, d1, nttP2)
		}
	}
}

func nttDITRadix4StageP3Ref(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0, b1 := a[base:base+step], a[base+step:base+2*step]
		b2, b3 := a[base+2*step:base+3*step], a[base+3*step:base+span]
		for j := range step {
			a0 := b0[j]
			a1 := nttMulMontP3(b1[j], tw2[j])
			a2 := nttMulMontP3(b2[j], tw1[j])
			a3 := nttMulMontP3(b3[j], tw3[j])
			s0 := nttAddMod(a0, a1, nttP3)
			s1 := nttSubMod(a0, a1, nttP3)
			d0 := nttAddMod(a2, a3, nttP3)
			d1 := nttMulMontP3(nttSubMod(a2, a3, nttP3), w4Inv)
			b0[j] = nttAddMod(s0, d0, nttP3)
			b1[j] = nttAddMod(s1, d1, nttP3)
			b2[j] = nttSubMod(s0, d0, nttP3)
			b3[j] = nttSubMod(s1, d1, nttP3)
		}
	}
}

func garnerStage1X2Ref(x2Out, r1, r2 []uint64) {
	n := len(x2Out)
	if n == 0 {
		return
	}
	_ = r1[n-1]
	_ = r2[n-1]
	for i := range n {
		r1m2 := nttReduceWord(r1[i], nttP2)
		diff := nttSubMod(r2[i], r1m2, nttP2)
		x2Out[i] = nttMulModP2(diff, nttP1InvP2)
	}
}

func garnerCarryPass1ChunkWithCarryRef(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64) {
	n := len(r1InOut)
	if n == 0 {
		return carryLo, carryHi
	}
	_ = x2[n-1]
	_ = r3[n-1]
	cLo, cHi := carryLo, carryHi
	for i := range n {
		x1 := r1InOut[i]
		x2i := x2[i]

		x1m3 := nttReduceWord(x1, nttP3)
		v12m3 := nttAddMod(x1m3, nttMulMontP3(x2i, nttP1ModP3Mont), nttP3)
		x3 := nttMulMontP3(nttSubMod(r3[i], v12m3, nttP3), nttP12InvP3Mont)

		s0, c := bits.Add64(x1, cLo, 0)
		s1, s2 := bits.Add64(cHi, 0, c)

		tHi, tLo := bits.Mul64(x2i, nttP1)
		s0, c = bits.Add64(s0, tLo, 0)
		s1, c = bits.Add64(s1, tHi, c)
		s2 += c

		uHi, uLo := bits.Mul64(x3, nttP12Lo)
		s0, c = bits.Add64(s0, uLo, 0)
		s1, c = bits.Add64(s1, uHi, c)
		s2 += c

		vHi, vLo := bits.Mul64(x3, nttP12Hi)
		s1, c = bits.Add64(s1, vLo, 0)
		s2 += vHi + c

		r1InOut[i] = s0
		cLo = s1
		cHi = s2
	}
	return cLo, cHi
}

func nttDIFRadix2StageRef(a []uint64, half int, tw []uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttDIFRadix2StageP1(a, half, tw)
	case nttPrime2:
		nttDIFRadix2StageP2(a, half, tw)
	default:
		nttDIFRadix2StageP3(a, half, tw)
	}
}

func nttDIFRadix2StageP1(a []uint64, half int, tw []uint64) {
	_ = tw[half-1]
	for base := 0; base < len(a); base += 2 * half {
		lo, hi := a[base:base+half], a[base+half:base+2*half]
		for j := range half {
			u, v := lo[j], hi[j]
			lo[j] = nttAddMod(u, v, nttP1)
			hi[j] = nttMulModP1(nttSubMod(u, v, nttP1), tw[j])
		}
	}
}

func nttDIFRadix2StageP2(a []uint64, half int, tw []uint64) {
	_ = tw[half-1]
	for base := 0; base < len(a); base += 2 * half {
		lo, hi := a[base:base+half], a[base+half:base+2*half]
		for j := range half {
			u, v := lo[j], hi[j]
			lo[j] = nttAddMod(u, v, nttP2)
			hi[j] = nttMulModP2(nttSubMod(u, v, nttP2), tw[j])
		}
	}
}

func nttDIFRadix2StageP3(a []uint64, half int, tw []uint64) {
	_ = tw[half-1]
	for base := 0; base < len(a); base += 2 * half {
		lo, hi := a[base:base+half], a[base+half:base+2*half]
		for j := range half {
			u, v := lo[j], hi[j]
			lo[j] = nttAddMod(u, v, nttP3)
			hi[j] = nttMulMontP3(nttSubMod(u, v, nttP3), tw[j])
		}
	}
}

func nttDITRadix2StageRef(a []uint64, half int, tw []uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttDITRadix2StageP1(a, half, tw)
	case nttPrime2:
		nttDITRadix2StageP2(a, half, tw)
	default:
		nttDITRadix2StageP3(a, half, tw)
	}
}

func nttDITRadix2StageP1(a []uint64, half int, tw []uint64) {
	_ = tw[half-1]
	for base := 0; base < len(a); base += 2 * half {
		lo, hi := a[base:base+half], a[base+half:base+2*half]
		for j := range half {
			u := lo[j]
			v := nttMulModP1(hi[j], tw[j])
			lo[j] = nttAddMod(u, v, nttP1)
			hi[j] = nttSubMod(u, v, nttP1)
		}
	}
}

func nttDITRadix2StageP2(a []uint64, half int, tw []uint64) {
	_ = tw[half-1]
	for base := 0; base < len(a); base += 2 * half {
		lo, hi := a[base:base+half], a[base+half:base+2*half]
		for j := range half {
			u := lo[j]
			v := nttMulModP2(hi[j], tw[j])
			lo[j] = nttAddMod(u, v, nttP2)
			hi[j] = nttSubMod(u, v, nttP2)
		}
	}
}

func nttDITRadix2StageP3(a []uint64, half int, tw []uint64) {
	_ = tw[half-1]
	for base := 0; base < len(a); base += 2 * half {
		lo, hi := a[base:base+half], a[base+half:base+2*half]
		for j := range half {
			u := lo[j]
			v := nttMulMontP3(hi[j], tw[j])
			lo[j] = nttAddMod(u, v, nttP3)
			hi[j] = nttSubMod(u, v, nttP3)
		}
	}
}

type nttRadix5Consts struct {
	k0        uint64
	k1        uint64
	s2        uint64
	s1MinusS2 uint64
	s1PlusS2  uint64
}

func makeRadix5Consts(w5Std uint64, primeIdx int) nttRadix5Consts {
	p := nttPrimes[primeIdx].p
	w5_2 := nttMulModStd(w5Std, w5Std, primeIdx)
	w5_3 := nttMulModStd(w5_2, w5Std, primeIdx)
	w5_4 := nttMulModStd(w5_3, w5Std, primeIdx)

	inv2 := nttInvMod(2, primeIdx)
	c1 := nttMulModStd(nttAddMod(w5Std, w5_4, p), inv2, primeIdx)
	c2 := nttMulModStd(nttAddMod(w5_2, w5_3, p), inv2, primeIdx)
	s1 := nttMulModStd(nttSubMod(w5Std, w5_4, p), inv2, primeIdx)
	s2 := nttMulModStd(nttSubMod(w5_2, w5_3, p), inv2, primeIdx)

	inv4 := nttMulModStd(inv2, inv2, primeIdx)
	k0 := nttSubMod(0, inv4, p)
	k1 := nttMulModStd(nttSubMod(c1, c2, p), inv2, primeIdx)

	return nttRadix5Consts{
		k0:        nttToDomain(k0, primeIdx),
		k1:        nttToDomain(k1, primeIdx),
		s2:        nttToDomain(s2, primeIdx),
		s1MinusS2: nttToDomain(nttSubMod(s1, s2, p), primeIdx),
		s1PlusS2:  nttToDomain(nttAddMod(s1, s2, p), primeIdx),
	}
}

func nttRadix3DIFHeadRef(row []uint64, m int, w3 uint64, tw1, tw2 []uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttRadix3DIFHeadP1(row, m, w3, tw1, tw2)
	case nttPrime2:
		nttRadix3DIFHeadP2(row, m, w3, tw1, tw2)
	default:
		nttRadix3DIFHeadP3(row, m, w3, tw1, tw2)
	}
}

func nttRadix3DIFHeadP1(row []uint64, m int, w3 uint64, tw1, tw2 []uint64) {
	r0, r1, r2 := row[0:m], row[m:2*m], row[2*m:3*m]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := range m {
		x0, x1, x2 := r0[j], r1[j], r2[j]
		t := nttMulModP1(nttSubMod(x1, x2, nttP1), w3)
		r0[j] = nttAddMod(x0, nttAddMod(x1, x2, nttP1), nttP1)
		r1[j] = nttMulModP1(nttAddMod(nttSubMod(x0, x2, nttP1), t, nttP1), tw1[j])
		r2[j] = nttMulModP1(nttSubMod(nttSubMod(x0, x1, nttP1), t, nttP1), tw2[j])
	}
}

func nttRadix3DIFHeadP2(row []uint64, m int, w3 uint64, tw1, tw2 []uint64) {
	r0, r1, r2 := row[0:m], row[m:2*m], row[2*m:3*m]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := range m {
		x0, x1, x2 := r0[j], r1[j], r2[j]
		t := nttMulModP2(nttSubMod(x1, x2, nttP2), w3)
		r0[j] = nttAddMod(x0, nttAddMod(x1, x2, nttP2), nttP2)
		r1[j] = nttMulModP2(nttAddMod(nttSubMod(x0, x2, nttP2), t, nttP2), tw1[j])
		r2[j] = nttMulModP2(nttSubMod(nttSubMod(x0, x1, nttP2), t, nttP2), tw2[j])
	}
}

func nttRadix3DIFHeadP3(row []uint64, m int, w3 uint64, tw1, tw2 []uint64) {
	r0, r1, r2 := row[0:m], row[m:2*m], row[2*m:3*m]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := range m {
		x0, x1, x2 := r0[j], r1[j], r2[j]
		t := nttMulMontP3(nttSubMod(x1, x2, nttP3), w3)
		r0[j] = nttAddMod(x0, nttAddMod(x1, x2, nttP3), nttP3)
		r1[j] = nttMulMontP3(nttAddMod(nttSubMod(x0, x2, nttP3), t, nttP3), tw1[j])
		r2[j] = nttMulMontP3(nttSubMod(nttSubMod(x0, x1, nttP3), t, nttP3), tw2[j])
	}
}

func nttRadix3DITTailRef(row []uint64, m int, w3Inv uint64, tw1, tw2 []uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttRadix3DITTailP1(row, m, w3Inv, tw1, tw2)
	case nttPrime2:
		nttRadix3DITTailP2(row, m, w3Inv, tw1, tw2)
	default:
		nttRadix3DITTailP3(row, m, w3Inv, tw1, tw2)
	}
}

func nttRadix3DITTailP1(row []uint64, m int, w3Inv uint64, tw1, tw2 []uint64) {
	r0, r1, r2 := row[0:m], row[m:2*m], row[2*m:3*m]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := range m {
		v0 := r0[j]
		v1 := nttMulModP1(r1[j], tw1[j])
		v2 := nttMulModP1(r2[j], tw2[j])
		t := nttMulModP1(nttSubMod(v1, v2, nttP1), w3Inv)
		r0[j] = nttAddMod(v0, nttAddMod(v1, v2, nttP1), nttP1)
		r1[j] = nttAddMod(nttSubMod(v0, v2, nttP1), t, nttP1)
		r2[j] = nttSubMod(nttSubMod(v0, v1, nttP1), t, nttP1)
	}
}

func nttRadix3DITTailP2(row []uint64, m int, w3Inv uint64, tw1, tw2 []uint64) {
	r0, r1, r2 := row[0:m], row[m:2*m], row[2*m:3*m]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := range m {
		v0 := r0[j]
		v1 := nttMulModP2(r1[j], tw1[j])
		v2 := nttMulModP2(r2[j], tw2[j])
		t := nttMulModP2(nttSubMod(v1, v2, nttP2), w3Inv)
		r0[j] = nttAddMod(v0, nttAddMod(v1, v2, nttP2), nttP2)
		r1[j] = nttAddMod(nttSubMod(v0, v2, nttP2), t, nttP2)
		r2[j] = nttSubMod(nttSubMod(v0, v1, nttP2), t, nttP2)
	}
}

func nttRadix3DITTailP3(row []uint64, m int, w3Inv uint64, tw1, tw2 []uint64) {
	r0, r1, r2 := row[0:m], row[m:2*m], row[2*m:3*m]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := range m {
		v0 := r0[j]
		v1 := nttMulMontP3(r1[j], tw1[j])
		v2 := nttMulMontP3(r2[j], tw2[j])
		t := nttMulMontP3(nttSubMod(v1, v2, nttP3), w3Inv)
		r0[j] = nttAddMod(v0, nttAddMod(v1, v2, nttP3), nttP3)
		r1[j] = nttAddMod(nttSubMod(v0, v2, nttP3), t, nttP3)
		r2[j] = nttSubMod(nttSubMod(v0, v1, nttP3), t, nttP3)
	}
}

func nttRadix5DIFHeadRef(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttRadix5DIFHeadP1(row, m, c, tw)
	case nttPrime2:
		nttRadix5DIFHeadP2(row, m, c, tw)
	default:
		nttRadix5DIFHeadP3(row, m, c, tw)
	}
}

func nttRadix5DIFHeadP1(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = tw4[m-1]
	for j := range m {
		x0, x1, x2, x3, x4 := r0[j], r1[j], r2[j], r3[j], r4[j]
		t1, t2 := nttAddMod(x1, x4, nttP1), nttAddMod(x2, x3, nttP1)
		t3, t4 := nttSubMod(x1, x4, nttP1), nttSubMod(x2, x3, nttP1)
		t5 := nttAddMod(t1, t2, nttP1)
		base := nttAddMod(x0, nttMulModP1(t5, c.k0), nttP1)
		m2 := nttMulModP1(nttSubMod(t1, t2, nttP1), c.k1)
		u1, u2 := nttAddMod(base, m2, nttP1), nttSubMod(base, m2, nttP1)
		m3 := nttMulModP1(nttAddMod(t3, t4, nttP1), c.s2)
		i1 := nttAddMod(m3, nttMulModP1(t3, c.s1MinusS2), nttP1)
		i2 := nttSubMod(m3, nttMulModP1(t4, c.s1PlusS2), nttP1)
		r0[j] = nttAddMod(x0, t5, nttP1)
		r1[j] = nttMulModP1(nttAddMod(u1, i1, nttP1), tw1[j])
		r2[j] = nttMulModP1(nttAddMod(u2, i2, nttP1), tw2[j])
		r3[j] = nttMulModP1(nttSubMod(u2, i2, nttP1), tw3[j])
		r4[j] = nttMulModP1(nttSubMod(u1, i1, nttP1), tw4[j])
	}
}

func nttRadix5DIFHeadP2(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = tw4[m-1]
	for j := range m {
		x0, x1, x2, x3, x4 := r0[j], r1[j], r2[j], r3[j], r4[j]
		t1, t2 := nttAddMod(x1, x4, nttP2), nttAddMod(x2, x3, nttP2)
		t3, t4 := nttSubMod(x1, x4, nttP2), nttSubMod(x2, x3, nttP2)
		t5 := nttAddMod(t1, t2, nttP2)
		base := nttAddMod(x0, nttMulModP2(t5, c.k0), nttP2)
		m2 := nttMulModP2(nttSubMod(t1, t2, nttP2), c.k1)
		u1, u2 := nttAddMod(base, m2, nttP2), nttSubMod(base, m2, nttP2)
		m3 := nttMulModP2(nttAddMod(t3, t4, nttP2), c.s2)
		i1 := nttAddMod(m3, nttMulModP2(t3, c.s1MinusS2), nttP2)
		i2 := nttSubMod(m3, nttMulModP2(t4, c.s1PlusS2), nttP2)
		r0[j] = nttAddMod(x0, t5, nttP2)
		r1[j] = nttMulModP2(nttAddMod(u1, i1, nttP2), tw1[j])
		r2[j] = nttMulModP2(nttAddMod(u2, i2, nttP2), tw2[j])
		r3[j] = nttMulModP2(nttSubMod(u2, i2, nttP2), tw3[j])
		r4[j] = nttMulModP2(nttSubMod(u1, i1, nttP2), tw4[j])
	}
}

func nttRadix5DIFHeadP3(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = tw4[m-1]
	for j := range m {
		x0, x1, x2, x3, x4 := r0[j], r1[j], r2[j], r3[j], r4[j]
		t1, t2 := nttAddMod(x1, x4, nttP3), nttAddMod(x2, x3, nttP3)
		t3, t4 := nttSubMod(x1, x4, nttP3), nttSubMod(x2, x3, nttP3)
		t5 := nttAddMod(t1, t2, nttP3)
		base := nttAddMod(x0, nttMulMontP3(t5, c.k0), nttP3)
		m2 := nttMulMontP3(nttSubMod(t1, t2, nttP3), c.k1)
		u1, u2 := nttAddMod(base, m2, nttP3), nttSubMod(base, m2, nttP3)
		m3 := nttMulMontP3(nttAddMod(t3, t4, nttP3), c.s2)
		i1 := nttAddMod(m3, nttMulMontP3(t3, c.s1MinusS2), nttP3)
		i2 := nttSubMod(m3, nttMulMontP3(t4, c.s1PlusS2), nttP3)
		r0[j] = nttAddMod(x0, t5, nttP3)
		r1[j] = nttMulMontP3(nttAddMod(u1, i1, nttP3), tw1[j])
		r2[j] = nttMulMontP3(nttAddMod(u2, i2, nttP3), tw2[j])
		r3[j] = nttMulMontP3(nttSubMod(u2, i2, nttP3), tw3[j])
		r4[j] = nttMulMontP3(nttSubMod(u1, i1, nttP3), tw4[j])
	}
}

func nttRadix5DITTailRef(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttRadix5DITTailP1(row, m, c, tw)
	case nttPrime2:
		nttRadix5DITTailP2(row, m, c, tw)
	default:
		nttRadix5DITTailP3(row, m, c, tw)
	}
}

func nttRadix5DITTailP1(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = tw4[m-1]
	for j := range m {
		x0 := r0[j]
		x1, x2 := nttMulModP1(r1[j], tw1[j]), nttMulModP1(r2[j], tw2[j])
		x3, x4 := nttMulModP1(r3[j], tw3[j]), nttMulModP1(r4[j], tw4[j])
		t1, t2 := nttAddMod(x1, x4, nttP1), nttAddMod(x2, x3, nttP1)
		t3, t4 := nttSubMod(x1, x4, nttP1), nttSubMod(x2, x3, nttP1)
		t5 := nttAddMod(t1, t2, nttP1)
		base := nttAddMod(x0, nttMulModP1(t5, c.k0), nttP1)
		m2 := nttMulModP1(nttSubMod(t1, t2, nttP1), c.k1)
		u1, u2 := nttAddMod(base, m2, nttP1), nttSubMod(base, m2, nttP1)
		m3 := nttMulModP1(nttAddMod(t3, t4, nttP1), c.s2)
		i1 := nttAddMod(m3, nttMulModP1(t3, c.s1MinusS2), nttP1)
		i2 := nttSubMod(m3, nttMulModP1(t4, c.s1PlusS2), nttP1)
		r0[j] = nttAddMod(x0, t5, nttP1)
		r1[j] = nttSubMod(u1, i1, nttP1)
		r2[j] = nttSubMod(u2, i2, nttP1)
		r3[j] = nttAddMod(u2, i2, nttP1)
		r4[j] = nttAddMod(u1, i1, nttP1)
	}
}

func nttRadix5DITTailP2(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = tw4[m-1]
	for j := range m {
		x0 := r0[j]
		x1, x2 := nttMulModP2(r1[j], tw1[j]), nttMulModP2(r2[j], tw2[j])
		x3, x4 := nttMulModP2(r3[j], tw3[j]), nttMulModP2(r4[j], tw4[j])
		t1, t2 := nttAddMod(x1, x4, nttP2), nttAddMod(x2, x3, nttP2)
		t3, t4 := nttSubMod(x1, x4, nttP2), nttSubMod(x2, x3, nttP2)
		t5 := nttAddMod(t1, t2, nttP2)
		base := nttAddMod(x0, nttMulModP2(t5, c.k0), nttP2)
		m2 := nttMulModP2(nttSubMod(t1, t2, nttP2), c.k1)
		u1, u2 := nttAddMod(base, m2, nttP2), nttSubMod(base, m2, nttP2)
		m3 := nttMulModP2(nttAddMod(t3, t4, nttP2), c.s2)
		i1 := nttAddMod(m3, nttMulModP2(t3, c.s1MinusS2), nttP2)
		i2 := nttSubMod(m3, nttMulModP2(t4, c.s1PlusS2), nttP2)
		r0[j] = nttAddMod(x0, t5, nttP2)
		r1[j] = nttSubMod(u1, i1, nttP2)
		r2[j] = nttSubMod(u2, i2, nttP2)
		r3[j] = nttAddMod(u2, i2, nttP2)
		r4[j] = nttAddMod(u1, i1, nttP2)
	}
}

func nttRadix5DITTailP3(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = tw4[m-1]
	for j := range m {
		x0 := r0[j]
		x1, x2 := nttMulMontP3(r1[j], tw1[j]), nttMulMontP3(r2[j], tw2[j])
		x3, x4 := nttMulMontP3(r3[j], tw3[j]), nttMulMontP3(r4[j], tw4[j])
		t1, t2 := nttAddMod(x1, x4, nttP3), nttAddMod(x2, x3, nttP3)
		t3, t4 := nttSubMod(x1, x4, nttP3), nttSubMod(x2, x3, nttP3)
		t5 := nttAddMod(t1, t2, nttP3)
		base := nttAddMod(x0, nttMulMontP3(t5, c.k0), nttP3)
		m2 := nttMulMontP3(nttSubMod(t1, t2, nttP3), c.k1)
		u1, u2 := nttAddMod(base, m2, nttP3), nttSubMod(base, m2, nttP3)
		m3 := nttMulMontP3(nttAddMod(t3, t4, nttP3), c.s2)
		i1 := nttAddMod(m3, nttMulMontP3(t3, c.s1MinusS2), nttP3)
		i2 := nttSubMod(m3, nttMulMontP3(t4, c.s1PlusS2), nttP3)
		r0[j] = nttAddMod(x0, t5, nttP3)
		r1[j] = nttSubMod(u1, i1, nttP3)
		r2[j] = nttSubMod(u2, i2, nttP3)
		r3[j] = nttAddMod(u2, i2, nttP3)
		r4[j] = nttAddMod(u1, i1, nttP3)
	}
}

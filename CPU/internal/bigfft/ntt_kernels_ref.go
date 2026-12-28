// Package bigfft: branchless math/bits reference kernels for the 3-prime 64-bit
// 5-smooth 4-step NTT engine (Radix-4 DIF/DIT, L1 small stages, Radix-3/5
// heads/tails, pointwise sqr/mul, and 192-bit Garner CRT + carry propagation).

package bigfft

import (
	"math/bits"
	"sync/atomic"
)

// NTT kernel dispatch override for tests and benchmarks (atomic for -race safety).
const (
	nttDispatchAuto int32 = iota
	nttDispatchBaseline
	nttDispatchASM
)

var nttDispatchOverride atomic.Int32

func setNTTDispatchMode(mode int32) int32 {
	return nttDispatchOverride.Swap(mode)
}

// nttRadix5Consts stores Winograd 5-point DFT constants in the working domain
// of a prime (standard for p1/p2, Montgomery for p3).
type nttRadix5Consts struct {
	k0        uint64 // -1/4 mod p
	k1        uint64 // (w5 + w5^4 - w5^2 - w5^3) / 4 mod p
	s2        uint64 // (w5^2 - w5^3) / 2 mod p
	s1MinusS2 uint64 // (s1 - s2) mod p
	s1PlusS2  uint64 // (s1 + s2) mod p
}

func makeRadix5Consts(w5Std uint64, primeIdx int) nttRadix5Consts {
	p := nttPrimes[primeIdx].p
	w5_2 := nttMulModStd(w5Std, w5Std, primeIdx)
	w5_3 := nttMulModStd(w5_2, w5Std, primeIdx)
	w5_4 := nttMulModStd(w5_3, w5Std, primeIdx)

	inv2 := nttInvMod(2, primeIdx)
	inv4 := nttMulModStd(inv2, inv2, primeIdx)

	c1 := nttMulModStd(nttAddMod(w5Std, w5_4, p), inv2, primeIdx)
	c2 := nttMulModStd(nttAddMod(w5_2, w5_3, p), inv2, primeIdx)
	s1 := nttMulModStd(nttSubMod(w5Std, w5_4, p), inv2, primeIdx)
	s2 := nttMulModStd(nttSubMod(w5_2, w5_3, p), inv2, primeIdx)

	k0 := nttSubMod(0, inv4, p)
	k1 := nttMulModStd(nttSubMod(c1, c2, p), inv2, primeIdx)
	s1MinusS2 := nttSubMod(s1, s2, p)
	s1PlusS2 := nttAddMod(s1, s2, p)

	return nttRadix5Consts{
		k0:        nttToDomain(k0, primeIdx),
		k1:        nttToDomain(k1, primeIdx),
		s2:        nttToDomain(s2, primeIdx),
		s1MinusS2: nttToDomain(s1MinusS2, primeIdx),
		s1PlusS2:  nttToDomain(s1PlusS2, primeIdx),
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Radix-2 DIF/DIT stages (top stage when log2(len) is odd)
// ─────────────────────────────────────────────────────────────────────────────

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
	n := len(a)
	_ = tw[half-1]
	for base := 0; base < n; base += 2 * half {
		lo := a[base : base+half]
		hi := a[base+half : base+2*half]
		_ = lo[half-1]
		_ = hi[half-1]
		for j := 0; j < half; j++ {
			u, v := lo[j], hi[j]
			lo[j] = nttAddMod(u, v, nttP1)
			hi[j] = mulModP1Goldilocks(nttSubMod(u, v, nttP1), tw[j])
		}
	}
}

func nttDIFRadix2StageP2(a []uint64, half int, tw []uint64) {
	n := len(a)
	_ = tw[half-1]
	for base := 0; base < n; base += 2 * half {
		lo := a[base : base+half]
		hi := a[base+half : base+2*half]
		_ = lo[half-1]
		_ = hi[half-1]
		for j := 0; j < half; j++ {
			u, v := lo[j], hi[j]
			lo[j] = nttAddMod(u, v, nttP2)
			hi[j] = mulModP2Solinas(nttSubMod(u, v, nttP2), tw[j])
		}
	}
}

func nttDIFRadix2StageP3(a []uint64, half int, tw []uint64) {
	n := len(a)
	_ = tw[half-1]
	for base := 0; base < n; base += 2 * half {
		lo := a[base : base+half]
		hi := a[base+half : base+2*half]
		_ = lo[half-1]
		_ = hi[half-1]
		for j := 0; j < half; j++ {
			u, v := lo[j], hi[j]
			lo[j] = nttAddMod(u, v, nttP3)
			hi[j] = mulMontP3(nttSubMod(u, v, nttP3), tw[j])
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
	n := len(a)
	_ = tw[half-1]
	for base := 0; base < n; base += 2 * half {
		lo := a[base : base+half]
		hi := a[base+half : base+2*half]
		_ = lo[half-1]
		_ = hi[half-1]
		for j := 0; j < half; j++ {
			u := lo[j]
			v := mulModP1Goldilocks(hi[j], tw[j])
			lo[j] = nttAddMod(u, v, nttP1)
			hi[j] = nttSubMod(u, v, nttP1)
		}
	}
}

func nttDITRadix2StageP2(a []uint64, half int, tw []uint64) {
	n := len(a)
	_ = tw[half-1]
	for base := 0; base < n; base += 2 * half {
		lo := a[base : base+half]
		hi := a[base+half : base+2*half]
		_ = lo[half-1]
		_ = hi[half-1]
		for j := 0; j < half; j++ {
			u := lo[j]
			v := mulModP2Solinas(hi[j], tw[j])
			lo[j] = nttAddMod(u, v, nttP2)
			hi[j] = nttSubMod(u, v, nttP2)
		}
	}
}

func nttDITRadix2StageP3(a []uint64, half int, tw []uint64) {
	n := len(a)
	_ = tw[half-1]
	for base := 0; base < n; base += 2 * half {
		lo := a[base : base+half]
		hi := a[base+half : base+2*half]
		_ = lo[half-1]
		_ = hi[half-1]
		for j := 0; j < half; j++ {
			u := lo[j]
			v := mulMontP3(hi[j], tw[j])
			lo[j] = nttAddMod(u, v, nttP3)
			hi[j] = nttSubMod(u, v, nttP3)
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Radix-4 DIF/DIT stages
// ─────────────────────────────────────────────────────────────────────────────

func nttDIFRadix4StageRef(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttDIFRadix4StageP1(a, step, tw1, tw2, tw3, w4)
	case nttPrime2:
		nttDIFRadix4StageP2(a, step, tw1, tw2, tw3, w4)
	default:
		nttDIFRadix4StageP3(a, step, tw1, tw2, tw3, w4)
	}
}

func nttDIFRadix4StageP1(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0 := a[base : base+step]
		b1 := a[base+step : base+2*step]
		b2 := a[base+2*step : base+3*step]
		b3 := a[base+3*step : base+span]
		_ = b0[step-1]
		_ = b1[step-1]
		_ = b2[step-1]
		_ = b3[step-1]
		for j := 0; j < step; j++ {
			x0, x1, x2, x3 := b0[j], b1[j], b2[j], b3[j]
			s0 := nttAddMod(x0, x2, nttP1)
			d0 := nttSubMod(x0, x2, nttP1)
			s1 := nttAddMod(x1, x3, nttP1)
			d1 := mulModP1Goldilocks(nttSubMod(x1, x3, nttP1), w4)
			b0[j] = nttAddMod(s0, s1, nttP1)
			b1[j] = mulModP1Goldilocks(nttSubMod(s0, s1, nttP1), tw2[j])
			b2[j] = mulModP1Goldilocks(nttAddMod(d0, d1, nttP1), tw1[j])
			b3[j] = mulModP1Goldilocks(nttSubMod(d0, d1, nttP1), tw3[j])
		}
	}
}

func nttDIFRadix4StageP2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0 := a[base : base+step]
		b1 := a[base+step : base+2*step]
		b2 := a[base+2*step : base+3*step]
		b3 := a[base+3*step : base+span]
		_ = b0[step-1]
		_ = b1[step-1]
		_ = b2[step-1]
		_ = b3[step-1]
		for j := 0; j < step; j++ {
			x0, x1, x2, x3 := b0[j], b1[j], b2[j], b3[j]
			s0 := nttAddMod(x0, x2, nttP2)
			d0 := nttSubMod(x0, x2, nttP2)
			s1 := nttAddMod(x1, x3, nttP2)
			d1 := mulModP2Solinas(nttSubMod(x1, x3, nttP2), w4)
			b0[j] = nttAddMod(s0, s1, nttP2)
			b1[j] = mulModP2Solinas(nttSubMod(s0, s1, nttP2), tw2[j])
			b2[j] = mulModP2Solinas(nttAddMod(d0, d1, nttP2), tw1[j])
			b3[j] = mulModP2Solinas(nttSubMod(d0, d1, nttP2), tw3[j])
		}
	}
}

func nttDIFRadix4StageP3(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0 := a[base : base+step]
		b1 := a[base+step : base+2*step]
		b2 := a[base+2*step : base+3*step]
		b3 := a[base+3*step : base+span]
		_ = b0[step-1]
		_ = b1[step-1]
		_ = b2[step-1]
		_ = b3[step-1]
		for j := 0; j < step; j++ {
			x0, x1, x2, x3 := b0[j], b1[j], b2[j], b3[j]
			s0 := nttAddMod(x0, x2, nttP3)
			d0 := nttSubMod(x0, x2, nttP3)
			s1 := nttAddMod(x1, x3, nttP3)
			d1 := mulMontP3(nttSubMod(x1, x3, nttP3), w4)
			b0[j] = nttAddMod(s0, s1, nttP3)
			b1[j] = mulMontP3(nttSubMod(s0, s1, nttP3), tw2[j])
			b2[j] = mulMontP3(nttAddMod(d0, d1, nttP3), tw1[j])
			b3[j] = mulMontP3(nttSubMod(d0, d1, nttP3), tw3[j])
		}
	}
}

func nttDITRadix4StageRef(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttDITRadix4StageP1(a, step, tw1, tw2, tw3, w4Inv)
	case nttPrime2:
		nttDITRadix4StageP2(a, step, tw1, tw2, tw3, w4Inv)
	default:
		nttDITRadix4StageP3(a, step, tw1, tw2, tw3, w4Inv)
	}
}

func nttDITRadix4StageP1(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0 := a[base : base+step]
		b1 := a[base+step : base+2*step]
		b2 := a[base+2*step : base+3*step]
		b3 := a[base+3*step : base+span]
		_ = b0[step-1]
		_ = b1[step-1]
		_ = b2[step-1]
		_ = b3[step-1]
		for j := 0; j < step; j++ {
			a0 := b0[j]
			a1 := mulModP1Goldilocks(b1[j], tw2[j])
			a2 := mulModP1Goldilocks(b2[j], tw1[j])
			a3 := mulModP1Goldilocks(b3[j], tw3[j])
			s0 := nttAddMod(a0, a1, nttP1)
			s1 := nttSubMod(a0, a1, nttP1)
			d0 := nttAddMod(a2, a3, nttP1)
			d1 := mulModP1Goldilocks(nttSubMod(a2, a3, nttP1), w4Inv)
			b0[j] = nttAddMod(s0, d0, nttP1)
			b1[j] = nttAddMod(s1, d1, nttP1)
			b2[j] = nttSubMod(s0, d0, nttP1)
			b3[j] = nttSubMod(s1, d1, nttP1)
		}
	}
}

func nttDITRadix4StageP2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0 := a[base : base+step]
		b1 := a[base+step : base+2*step]
		b2 := a[base+2*step : base+3*step]
		b3 := a[base+3*step : base+span]
		_ = b0[step-1]
		_ = b1[step-1]
		_ = b2[step-1]
		_ = b3[step-1]
		for j := 0; j < step; j++ {
			a0 := b0[j]
			a1 := mulModP2Solinas(b1[j], tw2[j])
			a2 := mulModP2Solinas(b2[j], tw1[j])
			a3 := mulModP2Solinas(b3[j], tw3[j])
			s0 := nttAddMod(a0, a1, nttP2)
			s1 := nttSubMod(a0, a1, nttP2)
			d0 := nttAddMod(a2, a3, nttP2)
			d1 := mulModP2Solinas(nttSubMod(a2, a3, nttP2), w4Inv)
			b0[j] = nttAddMod(s0, d0, nttP2)
			b1[j] = nttAddMod(s1, d1, nttP2)
			b2[j] = nttSubMod(s0, d0, nttP2)
			b3[j] = nttSubMod(s1, d1, nttP2)
		}
	}
}

func nttDITRadix4StageP3(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64) {
	n := len(a)
	span := 4 * step
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	for base := 0; base < n; base += span {
		b0 := a[base : base+step]
		b1 := a[base+step : base+2*step]
		b2 := a[base+2*step : base+3*step]
		b3 := a[base+3*step : base+span]
		_ = b0[step-1]
		_ = b1[step-1]
		_ = b2[step-1]
		_ = b3[step-1]
		for j := 0; j < step; j++ {
			a0 := b0[j]
			a1 := mulMontP3(b1[j], tw2[j])
			a2 := mulMontP3(b2[j], tw1[j])
			a3 := mulMontP3(b3[j], tw3[j])
			s0 := nttAddMod(a0, a1, nttP3)
			s1 := nttSubMod(a0, a1, nttP3)
			d0 := nttAddMod(a2, a3, nttP3)
			d1 := mulMontP3(nttSubMod(a2, a3, nttP3), w4Inv)
			b0[j] = nttAddMod(s0, d0, nttP3)
			b1[j] = nttAddMod(s1, d1, nttP3)
			b2[j] = nttSubMod(s0, d0, nttP3)
			b3[j] = nttSubMod(s1, d1, nttP3)
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// L1-fused bottom two stages (length-4 DIF and DIT blocks)
// ─────────────────────────────────────────────────────────────────────────────

func nttDIFSmallStagesRef(a []uint64, w4 uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttDIFSmallStagesP1(a, w4)
	case nttPrime2:
		nttDIFSmallStagesP2(a, w4)
	default:
		nttDIFSmallStagesP3(a, w4)
	}
}

func nttDIFSmallStagesP1(a []uint64, w4 uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		x0, x1, x2, x3 := b[0], b[1], b[2], b[3]
		s0 := nttAddMod(x0, x2, nttP1)
		d0 := nttSubMod(x0, x2, nttP1)
		s1 := nttAddMod(x1, x3, nttP1)
		d1 := mulModP1Goldilocks(nttSubMod(x1, x3, nttP1), w4)
		b[0] = nttAddMod(s0, s1, nttP1)
		b[1] = nttSubMod(s0, s1, nttP1)
		b[2] = nttAddMod(d0, d1, nttP1)
		b[3] = nttSubMod(d0, d1, nttP1)
	}
}

func nttDIFSmallStagesP2(a []uint64, w4 uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		x0, x1, x2, x3 := b[0], b[1], b[2], b[3]
		s0 := nttAddMod(x0, x2, nttP2)
		d0 := nttSubMod(x0, x2, nttP2)
		s1 := nttAddMod(x1, x3, nttP2)
		d1 := mulModP2Solinas(nttSubMod(x1, x3, nttP2), w4)
		b[0] = nttAddMod(s0, s1, nttP2)
		b[1] = nttSubMod(s0, s1, nttP2)
		b[2] = nttAddMod(d0, d1, nttP2)
		b[3] = nttSubMod(d0, d1, nttP2)
	}
}

func nttDIFSmallStagesP3(a []uint64, w4 uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		x0, x1, x2, x3 := b[0], b[1], b[2], b[3]
		s0 := nttAddMod(x0, x2, nttP3)
		d0 := nttSubMod(x0, x2, nttP3)
		s1 := nttAddMod(x1, x3, nttP3)
		d1 := mulMontP3(nttSubMod(x1, x3, nttP3), w4)
		b[0] = nttAddMod(s0, s1, nttP3)
		b[1] = nttSubMod(s0, s1, nttP3)
		b[2] = nttAddMod(d0, d1, nttP3)
		b[3] = nttSubMod(d0, d1, nttP3)
	}
}

func nttDITSmallStagesRef(a []uint64, w4Inv uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		nttDITSmallStagesP1(a, w4Inv)
	case nttPrime2:
		nttDITSmallStagesP2(a, w4Inv)
	default:
		nttDITSmallStagesP3(a, w4Inv)
	}
}

func nttDITSmallStagesP1(a []uint64, w4Inv uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		y0, y1, y2, y3 := b[0], b[1], b[2], b[3]
		s0 := nttAddMod(y0, y1, nttP1)
		s1 := nttSubMod(y0, y1, nttP1)
		d0 := nttAddMod(y2, y3, nttP1)
		d1 := mulModP1Goldilocks(nttSubMod(y2, y3, nttP1), w4Inv)
		b[0] = nttAddMod(s0, d0, nttP1)
		b[1] = nttAddMod(s1, d1, nttP1)
		b[2] = nttSubMod(s0, d0, nttP1)
		b[3] = nttSubMod(s1, d1, nttP1)
	}
}

func nttDITSmallStagesP2(a []uint64, w4Inv uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		y0, y1, y2, y3 := b[0], b[1], b[2], b[3]
		s0 := nttAddMod(y0, y1, nttP2)
		s1 := nttSubMod(y0, y1, nttP2)
		d0 := nttAddMod(y2, y3, nttP2)
		d1 := mulModP2Solinas(nttSubMod(y2, y3, nttP2), w4Inv)
		b[0] = nttAddMod(s0, d0, nttP2)
		b[1] = nttAddMod(s1, d1, nttP2)
		b[2] = nttSubMod(s0, d0, nttP2)
		b[3] = nttSubMod(s1, d1, nttP2)
	}
}

func nttDITSmallStagesP3(a []uint64, w4Inv uint64) {
	for i := 0; i+3 < len(a); i += 4 {
		b := a[i : i+4 : i+4]
		y0, y1, y2, y3 := b[0], b[1], b[2], b[3]
		s0 := nttAddMod(y0, y1, nttP3)
		s1 := nttSubMod(y0, y1, nttP3)
		d0 := nttAddMod(y2, y3, nttP3)
		d1 := mulMontP3(nttSubMod(y2, y3, nttP3), w4Inv)
		b[0] = nttAddMod(s0, d0, nttP3)
		b[1] = nttAddMod(s1, d1, nttP3)
		b[2] = nttSubMod(s0, d0, nttP3)
		b[3] = nttSubMod(s1, d1, nttP3)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Radix-3 DIF head and DIT tail (1-mul 3-point DFT + 2 twiddles)
// ─────────────────────────────────────────────────────────────────────────────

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
	r0 := row[0:m]
	r1 := row[m : 2*m]
	r2 := row[2*m : 3*m]
	_ = r0[m-1]
	_ = r1[m-1]
	_ = r2[m-1]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := 0; j < m; j++ {
		x0, x1, x2 := r0[j], r1[j], r2[j]
		t := mulModP1Goldilocks(nttSubMod(x1, x2, nttP1), w3)
		r0[j] = nttAddMod(x0, nttAddMod(x1, x2, nttP1), nttP1)
		r1[j] = mulModP1Goldilocks(nttAddMod(nttSubMod(x0, x2, nttP1), t, nttP1), tw1[j])
		r2[j] = mulModP1Goldilocks(nttSubMod(nttSubMod(x0, x1, nttP1), t, nttP1), tw2[j])
	}
}

func nttRadix3DIFHeadP2(row []uint64, m int, w3 uint64, tw1, tw2 []uint64) {
	r0 := row[0:m]
	r1 := row[m : 2*m]
	r2 := row[2*m : 3*m]
	_ = r0[m-1]
	_ = r1[m-1]
	_ = r2[m-1]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := 0; j < m; j++ {
		x0, x1, x2 := r0[j], r1[j], r2[j]
		t := mulModP2Solinas(nttSubMod(x1, x2, nttP2), w3)
		r0[j] = nttAddMod(x0, nttAddMod(x1, x2, nttP2), nttP2)
		r1[j] = mulModP2Solinas(nttAddMod(nttSubMod(x0, x2, nttP2), t, nttP2), tw1[j])
		r2[j] = mulModP2Solinas(nttSubMod(nttSubMod(x0, x1, nttP2), t, nttP2), tw2[j])
	}
}

func nttRadix3DIFHeadP3(row []uint64, m int, w3 uint64, tw1, tw2 []uint64) {
	r0 := row[0:m]
	r1 := row[m : 2*m]
	r2 := row[2*m : 3*m]
	_ = r0[m-1]
	_ = r1[m-1]
	_ = r2[m-1]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := 0; j < m; j++ {
		x0, x1, x2 := r0[j], r1[j], r2[j]
		t := mulMontP3(nttSubMod(x1, x2, nttP3), w3)
		r0[j] = nttAddMod(x0, nttAddMod(x1, x2, nttP3), nttP3)
		r1[j] = mulMontP3(nttAddMod(nttSubMod(x0, x2, nttP3), t, nttP3), tw1[j])
		r2[j] = mulMontP3(nttSubMod(nttSubMod(x0, x1, nttP3), t, nttP3), tw2[j])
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
	r0 := row[0:m]
	r1 := row[m : 2*m]
	r2 := row[2*m : 3*m]
	_ = r0[m-1]
	_ = r1[m-1]
	_ = r2[m-1]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := 0; j < m; j++ {
		v0 := r0[j]
		v1 := mulModP1Goldilocks(r1[j], tw1[j])
		v2 := mulModP1Goldilocks(r2[j], tw2[j])
		t := mulModP1Goldilocks(nttSubMod(v1, v2, nttP1), w3Inv)
		r0[j] = nttAddMod(v0, nttAddMod(v1, v2, nttP1), nttP1)
		r1[j] = nttAddMod(nttSubMod(v0, v2, nttP1), t, nttP1)
		r2[j] = nttSubMod(nttSubMod(v0, v1, nttP1), t, nttP1)
	}
}

func nttRadix3DITTailP2(row []uint64, m int, w3Inv uint64, tw1, tw2 []uint64) {
	r0 := row[0:m]
	r1 := row[m : 2*m]
	r2 := row[2*m : 3*m]
	_ = r0[m-1]
	_ = r1[m-1]
	_ = r2[m-1]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := 0; j < m; j++ {
		v0 := r0[j]
		v1 := mulModP2Solinas(r1[j], tw1[j])
		v2 := mulModP2Solinas(r2[j], tw2[j])
		t := mulModP2Solinas(nttSubMod(v1, v2, nttP2), w3Inv)
		r0[j] = nttAddMod(v0, nttAddMod(v1, v2, nttP2), nttP2)
		r1[j] = nttAddMod(nttSubMod(v0, v2, nttP2), t, nttP2)
		r2[j] = nttSubMod(nttSubMod(v0, v1, nttP2), t, nttP2)
	}
}

func nttRadix3DITTailP3(row []uint64, m int, w3Inv uint64, tw1, tw2 []uint64) {
	r0 := row[0:m]
	r1 := row[m : 2*m]
	r2 := row[2*m : 3*m]
	_ = r0[m-1]
	_ = r1[m-1]
	_ = r2[m-1]
	_ = tw1[m-1]
	_ = tw2[m-1]
	for j := 0; j < m; j++ {
		v0 := r0[j]
		v1 := mulMontP3(r1[j], tw1[j])
		v2 := mulMontP3(r2[j], tw2[j])
		t := mulMontP3(nttSubMod(v1, v2, nttP3), w3Inv)
		r0[j] = nttAddMod(v0, nttAddMod(v1, v2, nttP3), nttP3)
		r1[j] = nttAddMod(nttSubMod(v0, v2, nttP3), t, nttP3)
		r2[j] = nttSubMod(nttSubMod(v0, v1, nttP3), t, nttP3)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Radix-5 DIF head and DIT tail (Winograd 5-mul 5-point DFT + 4 twiddles)
// ─────────────────────────────────────────────────────────────────────────────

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
	_ = r4[m-1]
	_ = tw4[m-1]
	for j := 0; j < m; j++ {
		x0, x1, x2, x3, x4 := r0[j], r1[j], r2[j], r3[j], r4[j]
		t1 := nttAddMod(x1, x4, nttP1)
		t2 := nttAddMod(x2, x3, nttP1)
		t3 := nttSubMod(x1, x4, nttP1)
		t4 := nttSubMod(x2, x3, nttP1)
		t5 := nttAddMod(t1, t2, nttP1)
		base := nttAddMod(x0, mulModP1Goldilocks(t5, c.k0), nttP1)
		m2 := mulModP1Goldilocks(nttSubMod(t1, t2, nttP1), c.k1)
		u1 := nttAddMod(base, m2, nttP1)
		u2 := nttSubMod(base, m2, nttP1)
		m3 := mulModP1Goldilocks(nttAddMod(t3, t4, nttP1), c.s2)
		i1 := nttAddMod(m3, mulModP1Goldilocks(t3, c.s1MinusS2), nttP1)
		i2 := nttSubMod(m3, mulModP1Goldilocks(t4, c.s1PlusS2), nttP1)
		r0[j] = nttAddMod(x0, t5, nttP1)
		r1[j] = mulModP1Goldilocks(nttAddMod(u1, i1, nttP1), tw1[j])
		r2[j] = mulModP1Goldilocks(nttAddMod(u2, i2, nttP1), tw2[j])
		r3[j] = mulModP1Goldilocks(nttSubMod(u2, i2, nttP1), tw3[j])
		r4[j] = mulModP1Goldilocks(nttSubMod(u1, i1, nttP1), tw4[j])
	}
}

func nttRadix5DIFHeadP2(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = r4[m-1]
	_ = tw4[m-1]
	for j := 0; j < m; j++ {
		x0, x1, x2, x3, x4 := r0[j], r1[j], r2[j], r3[j], r4[j]
		t1 := nttAddMod(x1, x4, nttP2)
		t2 := nttAddMod(x2, x3, nttP2)
		t3 := nttSubMod(x1, x4, nttP2)
		t4 := nttSubMod(x2, x3, nttP2)
		t5 := nttAddMod(t1, t2, nttP2)
		base := nttAddMod(x0, mulModP2Solinas(t5, c.k0), nttP2)
		m2 := mulModP2Solinas(nttSubMod(t1, t2, nttP2), c.k1)
		u1 := nttAddMod(base, m2, nttP2)
		u2 := nttSubMod(base, m2, nttP2)
		m3 := mulModP2Solinas(nttAddMod(t3, t4, nttP2), c.s2)
		i1 := nttAddMod(m3, mulModP2Solinas(t3, c.s1MinusS2), nttP2)
		i2 := nttSubMod(m3, mulModP2Solinas(t4, c.s1PlusS2), nttP2)
		r0[j] = nttAddMod(x0, t5, nttP2)
		r1[j] = mulModP2Solinas(nttAddMod(u1, i1, nttP2), tw1[j])
		r2[j] = mulModP2Solinas(nttAddMod(u2, i2, nttP2), tw2[j])
		r3[j] = mulModP2Solinas(nttSubMod(u2, i2, nttP2), tw3[j])
		r4[j] = mulModP2Solinas(nttSubMod(u1, i1, nttP2), tw4[j])
	}
}

func nttRadix5DIFHeadP3(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64) {
	r0, r1, r2, r3, r4 := row[0:m], row[m:2*m], row[2*m:3*m], row[3*m:4*m], row[4*m:5*m]
	tw1, tw2, tw3, tw4 := tw[0], tw[1], tw[2], tw[3]
	_ = r4[m-1]
	_ = tw4[m-1]
	for j := 0; j < m; j++ {
		x0, x1, x2, x3, x4 := r0[j], r1[j], r2[j], r3[j], r4[j]
		t1 := nttAddMod(x1, x4, nttP3)
		t2 := nttAddMod(x2, x3, nttP3)
		t3 := nttSubMod(x1, x4, nttP3)
		t4 := nttSubMod(x2, x3, nttP3)
		t5 := nttAddMod(t1, t2, nttP3)
		base := nttAddMod(x0, mulMontP3(t5, c.k0), nttP3)
		m2 := mulMontP3(nttSubMod(t1, t2, nttP3), c.k1)
		u1 := nttAddMod(base, m2, nttP3)
		u2 := nttSubMod(base, m2, nttP3)
		m3 := mulMontP3(nttAddMod(t3, t4, nttP3), c.s2)
		i1 := nttAddMod(m3, mulMontP3(t3, c.s1MinusS2), nttP3)
		i2 := nttSubMod(m3, mulMontP3(t4, c.s1PlusS2), nttP3)
		r0[j] = nttAddMod(x0, t5, nttP3)
		r1[j] = mulMontP3(nttAddMod(u1, i1, nttP3), tw1[j])
		r2[j] = mulMontP3(nttAddMod(u2, i2, nttP3), tw2[j])
		r3[j] = mulMontP3(nttSubMod(u2, i2, nttP3), tw3[j])
		r4[j] = mulMontP3(nttSubMod(u1, i1, nttP3), tw4[j])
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
	_ = r4[m-1]
	_ = tw4[m-1]
	for j := 0; j < m; j++ {
		x0 := r0[j]
		x1 := mulModP1Goldilocks(r1[j], tw1[j])
		x2 := mulModP1Goldilocks(r2[j], tw2[j])
		x3 := mulModP1Goldilocks(r3[j], tw3[j])
		x4 := mulModP1Goldilocks(r4[j], tw4[j])
		t1 := nttAddMod(x1, x4, nttP1)
		t2 := nttAddMod(x2, x3, nttP1)
		t3 := nttSubMod(x1, x4, nttP1)
		t4 := nttSubMod(x2, x3, nttP1)
		t5 := nttAddMod(t1, t2, nttP1)
		base := nttAddMod(x0, mulModP1Goldilocks(t5, c.k0), nttP1)
		m2 := mulModP1Goldilocks(nttSubMod(t1, t2, nttP1), c.k1)
		u1 := nttAddMod(base, m2, nttP1)
		u2 := nttSubMod(base, m2, nttP1)
		m3 := mulModP1Goldilocks(nttAddMod(t3, t4, nttP1), c.s2)
		i1 := nttAddMod(m3, mulModP1Goldilocks(t3, c.s1MinusS2), nttP1)
		i2 := nttSubMod(m3, mulModP1Goldilocks(t4, c.s1PlusS2), nttP1)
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
	_ = r4[m-1]
	_ = tw4[m-1]
	for j := 0; j < m; j++ {
		x0 := r0[j]
		x1 := mulModP2Solinas(r1[j], tw1[j])
		x2 := mulModP2Solinas(r2[j], tw2[j])
		x3 := mulModP2Solinas(r3[j], tw3[j])
		x4 := mulModP2Solinas(r4[j], tw4[j])
		t1 := nttAddMod(x1, x4, nttP2)
		t2 := nttAddMod(x2, x3, nttP2)
		t3 := nttSubMod(x1, x4, nttP2)
		t4 := nttSubMod(x2, x3, nttP2)
		t5 := nttAddMod(t1, t2, nttP2)
		base := nttAddMod(x0, mulModP2Solinas(t5, c.k0), nttP2)
		m2 := mulModP2Solinas(nttSubMod(t1, t2, nttP2), c.k1)
		u1 := nttAddMod(base, m2, nttP2)
		u2 := nttSubMod(base, m2, nttP2)
		m3 := mulModP2Solinas(nttAddMod(t3, t4, nttP2), c.s2)
		i1 := nttAddMod(m3, mulModP2Solinas(t3, c.s1MinusS2), nttP2)
		i2 := nttSubMod(m3, mulModP2Solinas(t4, c.s1PlusS2), nttP2)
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
	_ = r4[m-1]
	_ = tw4[m-1]
	for j := 0; j < m; j++ {
		x0 := r0[j]
		x1 := mulMontP3(r1[j], tw1[j])
		x2 := mulMontP3(r2[j], tw2[j])
		x3 := mulMontP3(r3[j], tw3[j])
		x4 := mulMontP3(r4[j], tw4[j])
		t1 := nttAddMod(x1, x4, nttP3)
		t2 := nttAddMod(x2, x3, nttP3)
		t3 := nttSubMod(x1, x4, nttP3)
		t4 := nttSubMod(x2, x3, nttP3)
		t5 := nttAddMod(t1, t2, nttP3)
		base := nttAddMod(x0, mulMontP3(t5, c.k0), nttP3)
		m2 := mulMontP3(nttSubMod(t1, t2, nttP3), c.k1)
		u1 := nttAddMod(base, m2, nttP3)
		u2 := nttSubMod(base, m2, nttP3)
		m3 := mulMontP3(nttAddMod(t3, t4, nttP3), c.s2)
		i1 := nttAddMod(m3, mulMontP3(t3, c.s1MinusS2), nttP3)
		i2 := nttSubMod(m3, mulMontP3(t4, c.s1PlusS2), nttP3)
		r0[j] = nttAddMod(x0, t5, nttP3)
		r1[j] = nttSubMod(u1, i1, nttP3)
		r2[j] = nttSubMod(u2, i2, nttP3)
		r3[j] = nttAddMod(u2, i2, nttP3)
		r4[j] = nttAddMod(u1, i1, nttP3)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Pointwise squaring and multiplication
// ─────────────────────────────────────────────────────────────────────────────

func nttPointwiseSqrRef(a []uint64, primeIdx int) {
	switch primeIdx {
	case nttPrime1:
		for i, v := range a {
			a[i] = mulModP1Goldilocks(v, v)
		}
	case nttPrime2:
		for i, v := range a {
			a[i] = mulModP2Solinas(v, v)
		}
	default:
		for i, v := range a {
			a[i] = mulMontP3(v, v)
		}
	}
}

func nttPointwiseMulRef(dst, src []uint64, primeIdx int) {
	if len(dst) == 0 {
		return
	}
	_ = src[len(dst)-1]
	switch primeIdx {
	case nttPrime1:
		for i, v := range dst {
			dst[i] = mulModP1Goldilocks(v, src[i])
		}
	case nttPrime2:
		for i, v := range dst {
			dst[i] = mulModP2Solinas(v, src[i])
		}
	default:
		for i, v := range dst {
			dst[i] = mulMontP3(v, src[i])
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Garner 192-bit CRT stage 1 and fused carry-propagation stage 2
// ─────────────────────────────────────────────────────────────────────────────

// garnerStage1X2Ref computes x2[i] = ((r2[i] - r1[i] mod p2) * p1^(-1)) mod p2.
func garnerStage1X2Ref(x2Out, r1, r2 []uint64) {
	n := len(x2Out)
	if n == 0 {
		return
	}
	_ = r1[n-1]
	_ = r2[n-1]
	for i := 0; i < n; i++ {
		r1m2 := nttReduceWord(r1[i], nttP2)
		diff := nttSubMod(r2[i], r1m2, nttP2)
		x2Out[i] = mulModP2Solinas(diff, p1InvP2)
	}
}

// garnerCarryPass1ChunkWithCarryRef reconstructs the 192-bit CRT value at each
// index from (r1, x2, r3), adds the running 128-bit carry (carryLo, carryHi),
// writes the low 64 bits in place into r1InOut, and returns the carry-out.
func garnerCarryPass1ChunkWithCarryRef(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64) {
	n := len(r1InOut)
	if n == 0 {
		return carryLo, carryHi
	}
	_ = x2[n-1]
	_ = r3[n-1]
	cLo, cHi := carryLo, carryHi
	for i := 0; i < n; i++ {
		x1 := r1InOut[i]
		x2i := x2[i]

		x1m3 := nttReduceWord(x1, nttP3)
		v12m3 := nttAddMod(x1m3, mulMontP3(x2i, p1ModP3Mont), nttP3)
		x3 := mulMontP3(nttSubMod(r3[i], v12m3, nttP3), p12InvP3Mont)

		s0, c := bits.Add64(x1, cLo, 0)
		s1, s2 := bits.Add64(cHi, 0, c)

		tHi, tLo := bits.Mul64(x2i, nttP1)
		s0, c = bits.Add64(s0, tLo, 0)
		s1, c = bits.Add64(s1, tHi, c)
		s2 += c

		uHi, uLo := bits.Mul64(x3, p12Lo)
		s0, c = bits.Add64(s0, uLo, 0)
		s1, c = bits.Add64(s1, uHi, c)
		s2 += c

		vHi, vLo := bits.Mul64(x3, p12Hi)
		s1, c = bits.Add64(s1, vLo, 0)
		s2 += vHi + c

		r1InOut[i] = s0
		cLo = s1
		cHi = s2
	}
	return cLo, cHi
}

// garnerCarryPass1Chunk runs garnerCarryPass1ChunkWithCarry with zero
// initial carry (Pass 1 of parallel 2-pass Garner carry propagation).
func garnerCarryPass1Chunk(r1InOut, x2, r3 []uint64) (carryLo, carryHi uint64) {
	return garnerCarryPass1ChunkWithCarry(r1InOut, x2, r3, 0, 0)
}

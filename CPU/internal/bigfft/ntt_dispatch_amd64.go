//go:build amd64 && !purego

// Package bigfft: runtime CPU feature dispatch (BMI2 + ADX via golang.org/x/sys/cpu)
// for the 3-prime 64-bit 5-smooth NTT kernels on amd64. Uses zero unsafe imports
// and zero go:linkname bindings; falls back to the branchless math/bits reference
// kernels on CPUs without BMI2+ADX or when overridden in tests/benchmarks.

package bigfft

import "golang.org/x/sys/cpu"

var nttHasBMI2ADX = cpu.X86.HasBMI2 && cpu.X86.HasADX

func nttUseAMD64BMI2ADX() bool {
	return nttHasBMI2ADX && nttDispatchOverride.Load() != nttDispatchBaseline
}

//go:noescape
func nttDIFRadix4StageP1BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)

//go:noescape
func nttDIFRadix4StageP2BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)

//go:noescape
func nttDIFRadix4StageP3BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)

//go:noescape
func nttDITRadix4StageP1BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)

//go:noescape
func nttDITRadix4StageP2BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)

//go:noescape
func nttDITRadix4StageP3BMI2(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)

//go:noescape
func nttDIFSmallStagesP1BMI2(a []uint64, w4 uint64)

//go:noescape
func nttDIFSmallStagesP2BMI2(a []uint64, w4 uint64)

//go:noescape
func nttDIFSmallStagesP3BMI2(a []uint64, w4 uint64)

//go:noescape
func nttDITSmallStagesP1BMI2(a []uint64, w4Inv uint64)

//go:noescape
func nttDITSmallStagesP2BMI2(a []uint64, w4Inv uint64)

//go:noescape
func nttDITSmallStagesP3BMI2(a []uint64, w4Inv uint64)

//go:noescape
func nttPointwiseSqrP1BMI2(a []uint64)

//go:noescape
func nttPointwiseSqrP2BMI2(a []uint64)

//go:noescape
func nttPointwiseSqrP3BMI2(a []uint64)

//go:noescape
func nttPointwiseMulP1BMI2(dst, src []uint64)

//go:noescape
func nttPointwiseMulP2BMI2(dst, src []uint64)

//go:noescape
func nttPointwiseMulP3BMI2(dst, src []uint64)

//go:noescape
func garnerStage1X2BMI2(x2Out, r1, r2 []uint64)

//go:noescape
func garnerCarryPass1ChunkWithCarryBMI2(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64)

func nttDIFRadix2Stage(a []uint64, half int, tw []uint64, primeIdx int) {
	nttDIFRadix2StageRef(a, half, tw, primeIdx)
}

func nttDITRadix2Stage(a []uint64, half int, tw []uint64, primeIdx int) {
	nttDITRadix2StageRef(a, half, tw, primeIdx)
}

func nttDIFRadix4Stage(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64, primeIdx int) {
	if !nttUseAMD64BMI2ADX() || step <= 0 || len(a) < 4*step {
		nttDIFRadix4StageRef(a, step, tw1, tw2, tw3, w4, primeIdx)
		return
	}
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	switch primeIdx {
	case nttPrime1:
		nttDIFRadix4StageP1BMI2(a, step, tw1, tw2, tw3, w4)
	case nttPrime2:
		nttDIFRadix4StageP2BMI2(a, step, tw1, tw2, tw3, w4)
	default:
		nttDIFRadix4StageP3BMI2(a, step, tw1, tw2, tw3, w4)
	}
}

func nttDITRadix4Stage(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64, primeIdx int) {
	if !nttUseAMD64BMI2ADX() || step <= 0 || len(a) < 4*step {
		nttDITRadix4StageRef(a, step, tw1, tw2, tw3, w4Inv, primeIdx)
		return
	}
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	switch primeIdx {
	case nttPrime1:
		nttDITRadix4StageP1BMI2(a, step, tw1, tw2, tw3, w4Inv)
	case nttPrime2:
		nttDITRadix4StageP2BMI2(a, step, tw1, tw2, tw3, w4Inv)
	default:
		nttDITRadix4StageP3BMI2(a, step, tw1, tw2, tw3, w4Inv)
	}
}

func nttDIFSmallStages(a []uint64, w4 uint64, primeIdx int) {
	if !nttUseAMD64BMI2ADX() {
		nttDIFSmallStagesRef(a, w4, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttDIFSmallStagesP1BMI2(a, w4)
	case nttPrime2:
		nttDIFSmallStagesP2BMI2(a, w4)
	default:
		nttDIFSmallStagesP3BMI2(a, w4)
	}
}

func nttDITSmallStages(a []uint64, w4Inv uint64, primeIdx int) {
	if !nttUseAMD64BMI2ADX() {
		nttDITSmallStagesRef(a, w4Inv, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttDITSmallStagesP1BMI2(a, w4Inv)
	case nttPrime2:
		nttDITSmallStagesP2BMI2(a, w4Inv)
	default:
		nttDITSmallStagesP3BMI2(a, w4Inv)
	}
}

func nttRadix3DIFHead(row []uint64, m int, w3 uint64, tw1, tw2 []uint64, primeIdx int) {
	nttRadix3DIFHeadRef(row, m, w3, tw1, tw2, primeIdx)
}

func nttRadix3DITTail(row []uint64, m int, w3Inv uint64, tw1, tw2 []uint64, primeIdx int) {
	nttRadix3DITTailRef(row, m, w3Inv, tw1, tw2, primeIdx)
}

func nttRadix5DIFHead(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64, primeIdx int) {
	nttRadix5DIFHeadRef(row, m, c, tw, primeIdx)
}

func nttRadix5DITTail(row []uint64, m int, c nttRadix5Consts, tw [4][]uint64, primeIdx int) {
	nttRadix5DITTailRef(row, m, c, tw, primeIdx)
}

func nttPointwiseSqr(a []uint64, primeIdx int) {
	if !nttUseAMD64BMI2ADX() {
		nttPointwiseSqrRef(a, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttPointwiseSqrP1BMI2(a)
	case nttPrime2:
		nttPointwiseSqrP2BMI2(a)
	default:
		nttPointwiseSqrP3BMI2(a)
	}
}

func nttPointwiseMul(dst, src []uint64, primeIdx int) {
	if len(dst) == 0 {
		return
	}
	_ = src[len(dst)-1]
	if !nttUseAMD64BMI2ADX() {
		nttPointwiseMulRef(dst, src, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttPointwiseMulP1BMI2(dst, src)
	case nttPrime2:
		nttPointwiseMulP2BMI2(dst, src)
	default:
		nttPointwiseMulP3BMI2(dst, src)
	}
}

func garnerStage1X2(x2Out, r1, r2 []uint64) {
	n := len(x2Out)
	if n == 0 {
		return
	}
	_ = r1[n-1]
	_ = r2[n-1]
	if !nttUseAMD64BMI2ADX() {
		garnerStage1X2Ref(x2Out, r1, r2)
		return
	}
	garnerStage1X2BMI2(x2Out, r1, r2)
}

func garnerCarryPass1ChunkWithCarry(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64) {
	n := len(r1InOut)
	if n == 0 {
		return carryLo, carryHi
	}
	_ = x2[n-1]
	_ = r3[n-1]
	if !nttUseAMD64BMI2ADX() {
		return garnerCarryPass1ChunkWithCarryRef(r1InOut, x2, r3, carryLo, carryHi)
	}
	return garnerCarryPass1ChunkWithCarryBMI2(r1InOut, x2, r3, carryLo, carryHi)
}

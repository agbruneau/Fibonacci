//go:build arm64 && !purego

// Package bigfft: native ARMv8 integer dispatch for the 3-prime 64-bit 5-smooth
// NTT and 192-bit Garner CRT kernels on arm64 (ADR-0018). Uses baseline ARMv8
// instructions (UMULH, MUL, ADDS, ADCS, SUBS, SBCS, CSEL) with zero unsafe
// imports and zero go:linkname bindings; supports baseline override in tests.

package bigfft

func nttUseARM64ASM() bool {
	return nttDispatchOverride.Load() != nttDispatchBaseline
}

//go:noescape
func nttDIFRadix4StageP1ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)

//go:noescape
func nttDIFRadix4StageP2ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)

//go:noescape
func nttDIFRadix4StageP3ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64)

//go:noescape
func nttDITRadix4StageP1ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)

//go:noescape
func nttDITRadix4StageP2ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)

//go:noescape
func nttDITRadix4StageP3ARM64(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64)

//go:noescape
func nttDIFSmallStagesP1ARM64(a []uint64, w4 uint64)

//go:noescape
func nttDIFSmallStagesP2ARM64(a []uint64, w4 uint64)

//go:noescape
func nttDIFSmallStagesP3ARM64(a []uint64, w4 uint64)

//go:noescape
func nttDITSmallStagesP1ARM64(a []uint64, w4Inv uint64)

//go:noescape
func nttDITSmallStagesP2ARM64(a []uint64, w4Inv uint64)

//go:noescape
func nttDITSmallStagesP3ARM64(a []uint64, w4Inv uint64)

//go:noescape
func nttPointwiseSqrP1ARM64(a []uint64)

//go:noescape
func nttPointwiseSqrP2ARM64(a []uint64)

//go:noescape
func nttPointwiseSqrP3ARM64(a []uint64)

//go:noescape
func nttPointwiseMulP1ARM64(dst, src []uint64)

//go:noescape
func nttPointwiseMulP2ARM64(dst, src []uint64)

//go:noescape
func nttPointwiseMulP3ARM64(dst, src []uint64)

//go:noescape
func garnerStage1X2ARM64(x2Out, r1, r2 []uint64)

//go:noescape
func garnerCarryPass1ChunkWithCarryARM64(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64)

func nttDIFRadix2Stage(a []uint64, half int, tw []uint64, primeIdx int) {
	nttDIFRadix2StageRef(a, half, tw, primeIdx)
}

func nttDITRadix2Stage(a []uint64, half int, tw []uint64, primeIdx int) {
	nttDITRadix2StageRef(a, half, tw, primeIdx)
}

func nttDIFRadix4Stage(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64, primeIdx int) {
	if !nttUseARM64ASM() || step <= 0 || len(a) < 4*step {
		nttDIFRadix4StageRef(a, step, tw1, tw2, tw3, w4, primeIdx)
		return
	}
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	switch primeIdx {
	case nttPrime1:
		nttDIFRadix4StageP1ARM64(a, step, tw1, tw2, tw3, w4)
	case nttPrime2:
		nttDIFRadix4StageP2ARM64(a, step, tw1, tw2, tw3, w4)
	default:
		nttDIFRadix4StageP3ARM64(a, step, tw1, tw2, tw3, w4)
	}
}

func nttDITRadix4Stage(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64, primeIdx int) {
	if !nttUseARM64ASM() || step <= 0 || len(a) < 4*step {
		nttDITRadix4StageRef(a, step, tw1, tw2, tw3, w4Inv, primeIdx)
		return
	}
	_ = tw1[step-1]
	_ = tw2[step-1]
	_ = tw3[step-1]
	switch primeIdx {
	case nttPrime1:
		nttDITRadix4StageP1ARM64(a, step, tw1, tw2, tw3, w4Inv)
	case nttPrime2:
		nttDITRadix4StageP2ARM64(a, step, tw1, tw2, tw3, w4Inv)
	default:
		nttDITRadix4StageP3ARM64(a, step, tw1, tw2, tw3, w4Inv)
	}
}

func nttDIFSmallStages(a []uint64, w4 uint64, primeIdx int) {
	if !nttUseARM64ASM() {
		nttDIFSmallStagesRef(a, w4, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttDIFSmallStagesP1ARM64(a, w4)
	case nttPrime2:
		nttDIFSmallStagesP2ARM64(a, w4)
	default:
		nttDIFSmallStagesP3ARM64(a, w4)
	}
}

func nttDITSmallStages(a []uint64, w4Inv uint64, primeIdx int) {
	if !nttUseARM64ASM() {
		nttDITSmallStagesRef(a, w4Inv, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttDITSmallStagesP1ARM64(a, w4Inv)
	case nttPrime2:
		nttDITSmallStagesP2ARM64(a, w4Inv)
	default:
		nttDITSmallStagesP3ARM64(a, w4Inv)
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
	if !nttUseARM64ASM() {
		nttPointwiseSqrRef(a, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttPointwiseSqrP1ARM64(a)
	case nttPrime2:
		nttPointwiseSqrP2ARM64(a)
	default:
		nttPointwiseSqrP3ARM64(a)
	}
}

func nttPointwiseMul(dst, src []uint64, primeIdx int) {
	if len(dst) == 0 {
		return
	}
	_ = src[len(dst)-1]
	if !nttUseARM64ASM() {
		nttPointwiseMulRef(dst, src, primeIdx)
		return
	}
	switch primeIdx {
	case nttPrime1:
		nttPointwiseMulP1ARM64(dst, src)
	case nttPrime2:
		nttPointwiseMulP2ARM64(dst, src)
	default:
		nttPointwiseMulP3ARM64(dst, src)
	}
}

func garnerStage1X2(x2Out, r1, r2 []uint64) {
	n := len(x2Out)
	if n == 0 {
		return
	}
	_ = r1[n-1]
	_ = r2[n-1]
	if !nttUseARM64ASM() {
		garnerStage1X2Ref(x2Out, r1, r2)
		return
	}
	garnerStage1X2ARM64(x2Out, r1, r2)
}

func garnerCarryPass1ChunkWithCarry(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64) {
	n := len(r1InOut)
	if n == 0 {
		return carryLo, carryHi
	}
	_ = x2[n-1]
	_ = r3[n-1]
	if !nttUseARM64ASM() {
		return garnerCarryPass1ChunkWithCarryRef(r1InOut, x2, r3, carryLo, carryHi)
	}
	return garnerCarryPass1ChunkWithCarryARM64(r1InOut, x2, r3, carryLo, carryHi)
}

// Package bigfft: portable Go math/bits dispatch for the NTT kernels.
// On amd64/arm64 Go lowers bits.Mul64/Add64/Sub64 directly to native
// MULQ/ADCQ/SBBQ instructions without branches.

package bigfft

func nttDIFRadix2Stage(a []uint64, half int, tw []uint64, primeIdx int) {
	nttDIFRadix2StageRef(a, half, tw, primeIdx)
}

func nttDITRadix2Stage(a []uint64, half int, tw []uint64, primeIdx int) {
	nttDITRadix2StageRef(a, half, tw, primeIdx)
}

func nttDIFRadix4Stage(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64, primeIdx int) {
	nttDIFRadix4StageRef(a, step, tw1, tw2, tw3, w4, primeIdx)
}

func nttDITRadix4Stage(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64, primeIdx int) {
	nttDITRadix4StageRef(a, step, tw1, tw2, tw3, w4Inv, primeIdx)
}

func nttDIFSmallStages(a []uint64, w4 uint64, primeIdx int) {
	nttDIFSmallStagesRef(a, w4, primeIdx)
}

func nttDITSmallStages(a []uint64, w4Inv uint64, primeIdx int) {
	nttDITSmallStagesRef(a, w4Inv, primeIdx)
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
	nttPointwiseSqrRef(a, primeIdx)
}

func nttPointwiseMul(dst, src []uint64, primeIdx int) {
	nttPointwiseMulRef(dst, src, primeIdx)
}

func garnerStage1X2(x2Out, r1, r2 []uint64) {
	garnerStage1X2Ref(x2Out, r1, r2)
}

func garnerCarryPass1Chunk(r1InOut, x2, r3 []uint64) (carryLo, carryHi uint64) {
	return garnerCarryPass1ChunkRef(r1InOut, x2, r3)
}

func garnerCarryPass1ChunkWithCarry(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64) {
	return garnerCarryPass1ChunkWithCarryRef(r1InOut, x2, r3, carryLo, carryHi)
}

//go:build arm64 && !purego

package arith

//go:noescape
func addVV(z, x, y []uint64) (c uint64)

//go:noescape
func subVV(z, x, y []uint64) (c uint64)

//go:noescape
func addVW(z, x []uint64, y uint64) (c uint64)

//go:noescape
func subVW(z, x []uint64, y uint64) (c uint64)

//go:noescape
func shlVU(z, x []uint64, s int) (c uint64)

//go:noescape
func shrVU(z, x []uint64, s int) (c uint64)

//go:noescape
func addMulVVW(z, x []uint64, y uint64) (c uint64)

//go:noescape
func mulAddVWW(z, x []uint64, y, r uint64) (c uint64)

//go:noescape
func addSubVV(sum, diff, x, y []uint64) (c, b uint64)

//go:noescape
func negVV(z, y []uint64, borrow uint64) (b uint64)

func resolveArithKernels(forcePureGo bool) arithKernelTable {
	if forcePureGo {
		return pureGoArithKernels()
	}
	return arithKernelTable{
		addVV:     addVV,
		subVV:     subVV,
		addVW:     addVW,
		subVW:     subVW,
		shlVU:     shlVU,
		shrVU:     shrVU,
		addMulVVW: addMulVVW,
		mulAddVWW: mulAddVWW,
		addSubVV:  addSubVV,
		negVV:     negVV,
	}
}

func basicMulNative(z, x, y []uint64, _ bool) {
	nx, ny := len(x), len(y)
	z[nx] = mulAddVWW(z[:nx], x, y[0], 0)
	for i := 1; i < ny; i++ {
		z[i+nx] = addMulVVW(z[i:i+nx], x, y[i])
	}
}

func basicMulAddNative(z, x, y []uint64, _ bool) {
	nx, ny := len(x), len(y)
	for i := range ny {
		if c := addMulVVW(z[i:i+nx], x, y[i]); c != 0 && i+nx < len(z) {
			addVW(z[i+nx:], z[i+nx:], c)
		}
	}
}

func basicSqrCrossNative(t, x []uint64, _ bool) {
	n := len(x)
	t[n] = mulAddVWW(t[1:n], x[1:n], x[0], 0)
	for i := 1; i < n-1; i++ {
		t[i+n] = addMulVVW(t[2*i+1:i+n], x[i+1:n], x[i])
	}
}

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
func garnerStage1X2ARM64(x2Out, r1, r2 []uint64)

//go:noescape
func garnerCarryPass1ChunkWithCarryARM64(r1InOut, x2, r3 []uint64, carryLo, carryHi uint64) (outCarryLo, outCarryHi uint64)

func resolveNTTKernels(forcePureGo bool) nttKernelTable {
	if forcePureGo {
		return pureGoNTTKernels()
	}
	return nttKernelTable{
		pointwiseSqr: [3]func(a []uint64){
			nttPointwiseSqrP1ARM64,
			nttPointwiseSqrP2ARM64,
			nttPointwiseSqrP3ARM64,
		},
		pointwiseMul: [3]func(dst, src []uint64){
			nttPointwiseMulP1ARM64,
			nttPointwiseMulP2ARM64,
			nttPointwiseMulP3ARM64,
		},
		difSmall4: [3]func(a []uint64, w4 uint64){
			nttDIFSmallStagesP1ARM64,
			nttDIFSmallStagesP2ARM64,
			nttDIFSmallStagesP3ARM64,
		},
		ditSmall4: [3]func(a []uint64, w4Inv uint64){
			nttDITSmallStagesP1ARM64,
			nttDITSmallStagesP2ARM64,
			nttDITSmallStagesP3ARM64,
		},
		difRadix4: [3]func(a []uint64, step int, tw1, tw2, tw3 []uint64, w4 uint64){
			nttDIFRadix4StageP1ARM64,
			nttDIFRadix4StageP2ARM64,
			nttDIFRadix4StageP3ARM64,
		},
		ditRadix4: [3]func(a []uint64, step int, tw1, tw2, tw3 []uint64, w4Inv uint64){
			nttDITRadix4StageP1ARM64,
			nttDITRadix4StageP2ARM64,
			nttDITRadix4StageP3ARM64,
		},
		garnerStage1: garnerStage1X2ARM64,
		garnerCarry1: garnerCarryPass1ChunkWithCarryARM64,
	}
}

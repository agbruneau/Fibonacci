//go:build (!amd64 && !arm64) || purego

package arith

func addVV(z, x, y []uint64) uint64        { return addVVRef(z, x, y) }
func subVV(z, x, y []uint64) uint64        { return subVVRef(z, x, y) }
func addVW(z, x []uint64, y uint64) uint64 { return addVWRef(z, x, y) }
func subVW(z, x []uint64, y uint64) uint64 { return subVWRef(z, x, y) }
func shlVU(z, x []uint64, s int) uint64    { return shlVURef(z, x, s) }
func shrVU(z, x []uint64, s int) uint64    { return shrVURef(z, x, s) }
func basicMulNative(z, x, y []uint64, _ bool) {
	nx, ny := len(x), len(y)
	z[nx] = mulAddVWWRef(z[:nx], x, y[0], 0)
	for i := 1; i < ny; i++ {
		z[i+nx] = addMulVVWRef(z[i:i+nx], x, y[i])
	}
}

func basicMulAddNative(z, x, y []uint64, _ bool) {
	nx, ny := len(x), len(y)
	for i := range ny {
		if c := addMulVVWRef(z[i:i+nx], x, y[i]); c != 0 && i+nx < len(z) {
			addVWRef(z[i+nx:], z[i+nx:], c)
		}
	}
}

func basicSqrCrossNative(t, x []uint64, _ bool) {
	n := len(x)
	t[n] = mulAddVWWRef(t[1:n], x[1:n], x[0], 0)
	for i := 1; i < n-1; i++ {
		t[i+n] = addMulVVWRef(t[2*i+1:i+n], x[i+1:n], x[i])
	}
}

func resolveArithKernels(forcePureGo bool) arithKernelTable {
	_ = forcePureGo
	return pureGoArithKernels()
}

func resolveNTTKernels(forcePureGo bool) nttKernelTable {
	_ = forcePureGo
	return pureGoNTTKernels()
}

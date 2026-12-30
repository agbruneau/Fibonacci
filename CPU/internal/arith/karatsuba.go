package arith

import "math/bits"

const (
	basicSqrThreshold     = 12
	karatsubaThreshold    = 40
	karatsubaSqrThreshold = 80
)

func karatsubaLen(n, threshold int) int {
	shift := 0
	for n > threshold {
		n >>= 1
		shift++
	}
	return n << shift
}

func basicMul(z, x, y []uint64, ops *arithKernelTable) {
	if ops.pureGo {
		basicMulPureGo(z, x, y)
		return
	}
	basicMulNative(z, x, y, ops.bmi2ADX)
}

func basicMulPureGo(z, x, y []uint64) {
	nx, ny := len(x), len(y)
	z[nx] = mulAddVWWRef(z[:nx], x, y[0], 0)
	for i := 1; i < ny; i++ {
		z[i+nx] = addMulVVWRef(z[i:i+nx], x, y[i])
	}
}

func basicMulAdd(z, x, y []uint64, ops *arithKernelTable) {
	if ops.pureGo {
		nx, ny := len(x), len(y)
		for i := range ny {
			if c := addMulVVWRef(z[i:i+nx], x, y[i]); c != 0 && i+nx < len(z) {
				addVWRef(z[i+nx:], z[i+nx:], c)
			}
		}
		return
	}
	basicMulAddNative(z, x, y, ops.bmi2ADX)
}

func basicSqr(z, x, t []uint64, ops *arithKernelTable) {
	if ops.pureGo {
		basicSqrPureGo(z, x, t)
		return
	}
	n := len(x)
	basicSqrCrossNative(t, x, ops.bmi2ADX)
	t[2*n-1] = shlVU(t[1:2*n-1], t[1:2*n-1], 1)
	t[0] = 0
	for i := range n {
		xi := x[i]
		hi, lo := bits.Mul64(xi, xi)
		z[2*i] = lo
		z[2*i+1] = hi
	}
	addVV(z[:2*n], z[:2*n], t[:2*n])
}

func basicSqrPureGo(z, x, t []uint64) {
	n := len(x)
	t[n] = mulAddVWWRef(t[1:n], x[1:n], x[0], 0)
	for i := 1; i < n-1; i++ {
		t[i+n] = addMulVVWRef(t[2*i+1:i+n], x[i+1:n], x[i])
	}
	t[2*n-1] = shlVURef(t[1:2*n-1], t[1:2*n-1], 1)
	t[0] = 0
	for i := range n {
		xi := x[i]
		hi, lo := bits.Mul64(xi, xi)
		z[2*i] = lo
		z[2*i+1] = hi
	}
	addVVRef(z[:2*n], z[:2*n], t[:2*n])
}

func karatsubaAdd(z, a []uint64, ops *arithKernelTable) {
	la := len(a)
	c := ops.addVV(z[:la], z[:la], a)
	if c != 0 && la < len(z) {
		ops.addVW(z[la:], z[la:], c)
	}
}

func karatsubaMul(z, x, y, scratch []uint64, ops *arithKernelTable) {
	k := len(x)
	if k <= karatsubaThreshold || k&1 != 0 {
		basicMul(z[:2*k], x, y, ops)
		return
	}

	n2 := k >> 1
	dx, negX := SubAbs(z[0:n2:n2], x[:n2], x[n2:k])
	dy, negY := SubAbs(z[n2:k:k], y[:n2], y[n2:k])
	pMid := scratch[:k]
	hasMid := len(dx) > 0 && len(dy) > 0
	if hasMid {
		if len(dx) < n2 {
			clear(z[len(dx):n2])
		}
		if len(dy) < n2 {
			clear(z[n2+len(dy) : k])
		}
		karatsubaMul(pMid, z[0:n2], z[n2:k], scratch[k:], ops)
	}

	z0 := z[:k]
	z2 := z[k : 2*k]
	karatsubaMul(z0, x[:n2], y[:n2], scratch[k:], ops)
	karatsubaMul(z2, x[n2:k], y[n2:k], scratch[k:], ops)

	z1 := scratch[k : 2*k+1]
	z1[k] = ops.addVV(z1[:k], z0, z2)
	if hasMid {
		if negX != negY {
			z1[k] += ops.addVV(z1[:k], z1[:k], pMid)
		} else {
			z1[k] -= ops.subVV(z1[:k], z1[:k], pMid)
		}
	}
	karatsubaAdd(z[n2:2*k], z1, ops)
}

func karatsubaTile(z, x, y, scratch []uint64, ops *arithKernelTable) {
	nx, ny := len(x), len(y)
	k := karatsubaLen(ny, karatsubaThreshold)
	tmp := scratch[:2*k]
	sub := scratch[2*k:]

	karatsubaMul(z[:2*k], x[:k], y[:k], sub, ops)
	clear(z[2*k : nx+ny])

	i := k
	for ; i+k <= nx; i += k {
		karatsubaMul(tmp, x[i:i+k], y[:k], sub, ops)
		karatsubaAdd(z[i:nx+ny], tmp, ops)
	}
	if i < nx {
		mulAddTier1(z[i:nx+ny], y[:k], x[i:], scratch, ops)
	}
	if k < ny {
		mulAddTier1(z[k:nx+ny], x, y[k:], scratch, ops)
	}
}

func mulAddTier1(z, x, y, scratch []uint64, ops *arithKernelTable) {
	if len(x) < len(y) {
		x, y = y, x
	}
	nx, ny := len(x), len(y)
	if ny == 0 {
		return
	}
	if ny < karatsubaThreshold {
		basicMulAdd(z, x, y, ops)
		return
	}
	k := karatsubaLen(ny, karatsubaThreshold)
	tmp := scratch[:2*k]
	sub := scratch[2*k:]
	i := 0
	for ; i+k <= nx; i += k {
		karatsubaMul(tmp, x[i:i+k], y[:k], sub, ops)
		karatsubaAdd(z[i:], tmp, ops)
	}
	if i < nx {
		mulAddTier1(z[i:], y[:k], x[i:], scratch, ops)
	}
	if k < ny {
		mulAddTier1(z[k:], x, y[k:], scratch, ops)
	}
}

func karatsubaSqr(z, x, scratch []uint64, ops *arithKernelTable) {
	k := len(x)
	if k < basicSqrThreshold {
		basicMul(z[:2*k], x, x, ops)
		return
	}
	if k <= karatsubaSqrThreshold || k&1 != 0 {
		basicSqr(z[:2*k], x, scratch[:2*k], ops)
		return
	}

	n2 := k >> 1
	dx, _ := SubAbs(z[0:n2:n2], x[:n2], x[n2:k])
	pMid := scratch[:k]
	hasMid := len(dx) > 0
	if hasMid {
		if len(dx) < n2 {
			clear(z[len(dx):n2])
		}
		karatsubaSqr(pMid, z[0:n2], scratch[k:], ops)
	}

	z0 := z[:k]
	z2 := z[k : 2*k]
	karatsubaSqr(z0, x[:n2], scratch[k:], ops)
	karatsubaSqr(z2, x[n2:k], scratch[k:], ops)

	z1 := scratch[k : 2*k+1]
	z1[k] = ops.addVV(z1[:k], z0, z2)
	if hasMid {
		z1[k] -= ops.subVV(z1[:k], z1[:k], pMid)
	}
	karatsubaAdd(z[n2:2*k], z1, ops)
}

func sqrTier1Into(z, x, scratch []uint64, ops *arithKernelTable) {
	n := len(x)
	if n < basicSqrThreshold {
		basicMul(z[:2*n], x, x, ops)
		return
	}
	if n <= karatsubaSqrThreshold {
		basicSqr(z[:2*n], x, scratch[:2*n], ops)
		return
	}
	k := karatsubaLen(n, karatsubaSqrThreshold)
	karatsubaSqr(z[:2*k], x[:k], scratch, ops)
	r := n - k
	if r == 0 {
		return
	}
	sqrTier1Into(z[2*k:2*n], x[k:n], scratch, ops)
	tmp := scratch[:n]
	if r < karatsubaThreshold {
		basicMul(tmp, x[:k], x[k:n], ops)
	} else {
		karatsubaTile(tmp, x[:k], x[k:n], scratch[n:], ops)
	}
	cShift := ops.shlVU(tmp, tmp, 1)
	cAdd := ops.addVV(z[k:k+n], z[k:k+n], tmp)
	if cTotal := cShift + cAdd; cTotal != 0 {
		ops.addVW(z[k+n:2*n], z[k+n:2*n], cTotal)
	}
}

func (e *Engine) mulTier1(dst, x, y Nat) Nat {
	if len(x) < len(y) {
		x, y = y, x
	}
	nx, ny := len(x), len(y)
	z := ensureCap(dst, nx+ny)
	if ny < karatsubaThreshold {
		if !e.arithOps.pureGo {
			basicMulNative(z, x, y, e.arithOps.bmi2ADX)
		} else {
			basicMulPureGo(z, x, y)
		}
		return Trim(z)
	}
	sp, scratch := e.pools.acquireWordSliceUnsafePtr(4*ny + 256)
	karatsubaTile(z, x, y, scratch, &e.arithOps)
	e.pools.releaseWordSlicePtr(sp)
	return Trim(z)
}

func (e *Engine) sqrTier1(dst, x Nat) Nat {
	n := len(x)
	z := ensureCap(dst, 2*n)
	if n < basicSqrThreshold {
		basicMul(z, x, x, &e.arithOps)
		return Trim(z)
	}
	if n <= karatsubaSqrThreshold {
		var stackBuf [2 * karatsubaSqrThreshold]uint64
		basicSqr(z, x, stackBuf[:2*n], &e.arithOps)
		return Trim(z)
	}
	sp, scratch := e.pools.acquireWordSliceUnsafePtr(4*n + 256)
	sqrTier1Into(z, x, scratch, &e.arithOps)
	e.pools.releaseWordSlicePtr(sp)
	return Trim(z)
}

package arith

import (
	"math/big"
	"math/rand"
	"testing"
)

func TestArithKernelsParity(t *testing.T) {
	t.Parallel()

	native := resolveArithKernels(false)
	pure := resolveArithKernels(true)

	sizes := []int{0, 1, 2, 3, 4, 7, 8, 9, 15, 16, 17, 31, 32, 64, 129, 513}
	rng := rand.New(rand.NewSource(98765))

	for _, n := range sizes {
		x := make([]uint64, n)
		y := make([]uint64, n)
		acc := make([]uint64, n)
		for i := range n {
			x[i] = rng.Uint64()
			y[i] = rng.Uint64()
			acc[i] = rng.Uint64()
		}
		w := rng.Uint64()
		r := rng.Uint64()

		// addVV & subVV
		zNat := make([]uint64, n)
		zPure := make([]uint64, n)
		if cN, cP := native.addVV(zNat, x, y), pure.addVV(zPure, x, y); cN != cP || !slicesEqual(zNat, zPure) {
			t.Fatalf("n=%d addVV parity mismatch: cN=%d cP=%d", n, cN, cP)
		}
		if bN, bP := native.subVV(zNat, x, y), pure.subVV(zPure, x, y); bN != bP || !slicesEqual(zNat, zPure) {
			t.Fatalf("n=%d subVV parity mismatch: bN=%d bP=%d", n, bN, bP)
		}

		// Full carry/borrow propagation on all-ones and all-zeros
		allMax := make([]uint64, n)
		allZero := make([]uint64, n)
		for i := range allMax {
			allMax[i] = ^uint64(0)
		}
		if cN, cP := native.addVW(zNat, allMax, 1), pure.addVW(zPure, allMax, 1); cN != cP || !slicesEqual(zNat, zPure) {
			t.Fatalf("n=%d addVW full-carry mismatch: cN=%d cP=%d", n, cN, cP)
		}
		if bN, bP := native.subVW(zNat, allZero, 1), pure.subVW(zPure, allZero, 1); bN != bP || !slicesEqual(zNat, zPure) {
			t.Fatalf("n=%d subVW full-borrow mismatch: bN=%d bP=%d", n, bN, bP)
		}

		// addVW & subVW early exit and in-place
		if cN, cP := native.addVW(zNat, x, w), pure.addVW(zPure, x, w); cN != cP || !slicesEqual(zNat, zPure) {
			t.Fatalf("n=%d addVW mismatch", n)
		}
		if bN, bP := native.subVW(zNat, x, w), pure.subVW(zPure, x, w); bN != bP || !slicesEqual(zNat, zPure) {
			t.Fatalf("n=%d subVW mismatch", n)
		}

		// shlVU & shrVU (out-of-place and in-place)
		for _, s := range []int{0, 1, 31, 63, 64, 65, -1} {
			cN := native.shlVU(zNat, x, s)
			cP := pure.shlVU(zPure, x, s)
			if cN != cP || !slicesEqual(zNat, zPure) {
				t.Fatalf("n=%d s=%d shlVU mismatch: cN=%#x cP=%#x", n, s, cN, cP)
			}
			ipN := append([]uint64(nil), x...)
			ipP := append([]uint64(nil), x...)
			if native.shlVU(ipN, ipN, s) != pure.shlVU(ipP, ipP, s) || !slicesEqual(ipN, ipP) {
				t.Fatalf("n=%d s=%d shlVU in-place mismatch", n, s)
			}

			rN := native.shrVU(zNat, x, s)
			rP := pure.shrVU(zPure, x, s)
			if rN != rP || !slicesEqual(zNat, zPure) {
				t.Fatalf("n=%d s=%d shrVU mismatch: rN=%#x rP=%#x", n, s, rN, rP)
			}
			ipN = append([]uint64(nil), x...)
			ipP = append([]uint64(nil), x...)
			if native.shrVU(ipN, ipN, s) != pure.shrVU(ipP, ipP, s) || !slicesEqual(ipN, ipP) {
				t.Fatalf("n=%d s=%d shrVU in-place mismatch", n, s)
			}
		}

		// addMulVVW (including simultaneous CF+OF carry chains on 8+ limbs)
		zMulN := append([]uint64(nil), acc...)
		zMulP := append([]uint64(nil), acc...)
		if cN, cP := native.addMulVVW(zMulN, x, w), pure.addMulVVW(zMulP, x, w); cN != cP || !slicesEqual(zMulN, zMulP) {
			t.Fatalf("n=%d addMulVVW mismatch: cN=%#x cP=%#x", n, cN, cP)
		}
		// Adversarial all-ones for BMI2 dual CF+OF chain
		zAdvN := make([]uint64, n)
		zAdvP := make([]uint64, n)
		for i := range n {
			zAdvN[i] = ^uint64(0)
			zAdvP[i] = ^uint64(0)
		}
		if cN, cP := native.addMulVVW(zAdvN, allMax, ^uint64(0)), pure.addMulVVW(zAdvP, allMax, ^uint64(0)); cN != cP || !slicesEqual(zAdvN, zAdvP) {
			t.Fatalf("n=%d addMulVVW all-ones mismatch: cN=%#x cP=%#x", n, cN, cP)
		}
		// Verify against math/big oracle
		gotMul := append(append([]uint64(nil), zMulN...), native.addMulVVW(append([]uint64(nil), acc...), x, w))
		_ = gotMul
		if n > 0 {
			zOracle := append([]uint64(nil), acc...)
			cOracle := native.addMulVVW(zOracle, x, w)
			want := new(big.Int).Mul(natToBig(x), new(big.Int).SetUint64(w))
			want.Add(want, natToBig(acc))
			got := natToBig(append(zOracle, cOracle))
			if got.Cmp(want) != 0 {
				t.Fatalf("n=%d addMulVVW big.Int oracle mismatch", n)
			}
		}

		// mulAddVWW overwriting pre-filled 0xDEADBEEF without reading z
		zDeadN := make([]uint64, n)
		zDeadP := make([]uint64, n)
		for i := range n {
			zDeadN[i] = 0xDEADBEEFDEADBEEF
			zDeadP[i] = 0xDEADBEEFDEADBEEF
		}
		if cN, cP := native.mulAddVWW(zDeadN, x, w, r), pure.mulAddVWW(zDeadP, x, w, r); cN != cP || !slicesEqual(zDeadN, zDeadP) {
			t.Fatalf("n=%d mulAddVWW mismatch: cN=%#x cP=%#x", n, cN, cP)
		}
		if n > 0 {
			want := new(big.Int).Mul(natToBig(x), new(big.Int).SetUint64(w))
			want.Add(want, new(big.Int).SetUint64(r))
			got := natToBig(append(append([]uint64(nil), zDeadN...), pure.mulAddVWW(append([]uint64(nil), zDeadP...), x, w, r)))
			_ = got
			cCheck := native.mulAddVWW(zDeadN, x, w, r)
			if natToBig(append(append([]uint64(nil), zDeadN...), cCheck)).Cmp(want) != 0 {
				t.Fatalf("n=%d mulAddVWW big.Int oracle mismatch", n)
			}
		}

		// addSubVV: disjoint, sum==x, diff==x, diff==y
		sumN, diffN := make([]uint64, n), make([]uint64, n)
		sumP, diffP := make([]uint64, n), make([]uint64, n)
		cN, bN := native.addSubVV(sumN, diffN, x, y)
		cP, bP := pure.addSubVV(sumP, diffP, x, y)
		if cN != cP || bN != bP || !slicesEqual(sumN, sumP) || !slicesEqual(diffN, diffP) {
			t.Fatalf("n=%d addSubVV disjoint mismatch", n)
		}
		// sum == x
		sAliasN, dAliasN := append([]uint64(nil), x...), make([]uint64, n)
		sAliasP, dAliasP := append([]uint64(nil), x...), make([]uint64, n)
		cN, bN = native.addSubVV(sAliasN, dAliasN, sAliasN, y)
		cP, bP = pure.addSubVV(sAliasP, dAliasP, sAliasP, y)
		if cN != cP || bN != bP || !slicesEqual(sAliasN, sAliasP) || !slicesEqual(dAliasN, dAliasP) {
			t.Fatalf("n=%d addSubVV sum==x mismatch", n)
		}
		// diff == x
		sAliasN, dAliasN = make([]uint64, n), append([]uint64(nil), x...)
		sAliasP, dAliasP = make([]uint64, n), append([]uint64(nil), x...)
		cN, bN = native.addSubVV(sAliasN, dAliasN, dAliasN, y)
		cP, bP = pure.addSubVV(sAliasP, dAliasP, dAliasP, y)
		if cN != cP || bN != bP || !slicesEqual(sAliasN, sAliasP) || !slicesEqual(dAliasN, dAliasP) {
			t.Fatalf("n=%d addSubVV diff==x mismatch", n)
		}
		// diff == y
		sAliasN, dAliasN = make([]uint64, n), append([]uint64(nil), y...)
		sAliasP, dAliasP = make([]uint64, n), append([]uint64(nil), y...)
		cN, bN = native.addSubVV(sAliasN, dAliasN, x, dAliasN)
		cP, bP = pure.addSubVV(sAliasP, dAliasP, x, dAliasP)
		if cN != cP || bN != bP || !slicesEqual(sAliasN, sAliasP) || !slicesEqual(dAliasN, dAliasP) {
			t.Fatalf("n=%d addSubVV diff==y mismatch", n)
		}

		// negVV
		for _, borrow := range []uint64{0, 1} {
			for _, src := range [][]uint64{y, allZero} {
				negN := make([]uint64, n)
				negP := make([]uint64, n)
				for i := range n {
					negN[i] = 0xCAFEBABE
					negP[i] = 0xCAFEBABE
				}
				if bn, bp := native.negVV(negN, src, borrow), pure.negVV(negP, src, borrow); bn != bp || !slicesEqual(negN, negP) {
					t.Fatalf("n=%d borrow=%d negVV mismatch", n, borrow)
				}
			}
		}
	}
}

func slicesEqual(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

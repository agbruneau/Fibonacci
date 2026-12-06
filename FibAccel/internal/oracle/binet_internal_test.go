package oracle

import (
	"math"
	"math/big"
	"testing"
)

func TestIvLnReducedBoundaryAndStraddlingOne(t *testing.T) {
	t.Parallel()

	const prec uint = 320

	// 1. Exact [1, 1] -> [0, 0].
	one := ivExactUint64(1, prec)
	resOne := ivLnReduced(one, prec)
	if resOne.lo.Sign() != 0 || resOne.hi.Sign() != 0 {
		t.Fatalf("ivLnReduced([1,1]) = [%v, %v], want [0, 0]", resOne.lo, resOne.hi)
	}

	// 2. Right-boundary m.hi == 1.0 (e.g. [0.95, 1.0]).
	lo95 := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetFloat64(0.95)
	resLeft := ivLnReduced(bfInterval{lo: lo95, hi: one.lo}, prec)
	wantLn95 := math.Log(0.95)
	gotLo, _ := resLeft.lo.Float64()
	gotHi, _ := resLeft.hi.Float64()
	if gotLo > wantLn95 || gotHi < 0 {
		t.Fatalf("ivLnReduced([0.95, 1]) = [%v, %v], expected enclosure of [%v, 0]", gotLo, gotHi, wantLn95)
	}

	// 3. Straddling 1.0 strictly: [0.9999, 1.0001] must converge without infinite recursion.
	loStrad := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetFloat64(0.9999)
	hiStrad := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetFloat64(1.0001)
	resStrad := ivLnReduced(bfInterval{lo: loStrad, hi: hiStrad}, prec)
	sLo, _ := resStrad.lo.Float64()
	sHi, _ := resStrad.hi.Float64()
	if sLo > math.Log(0.9999) || sHi < math.Log(1.0001) || sLo >= 0 || sHi <= 0 {
		t.Fatalf("ivLnReduced([0.9999, 1.0001]) = [%v, %v], invalid enclosure", sLo, sHi)
	}
}

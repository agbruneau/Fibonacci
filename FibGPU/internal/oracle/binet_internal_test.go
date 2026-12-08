package oracle

import (
	"bytes"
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

func TestFloorUint64WithBoundEdgeCases(t *testing.T) {
	t.Parallel()

	c := getLadderConstants(0)
	prec := c.workPrec

	// Negative value -> false.
	neg := new(big.Float).SetPrec(prec).SetFloat64(-1.0)
	if _, ok := floorUint64WithBound(neg, c.two64); ok {
		t.Error("negative value should return ok=false")
	}
	// +Inf -> false.
	posInf := new(big.Float).SetPrec(prec).SetInf(false)
	if _, ok := floorUint64WithBound(posInf, c.two64); ok {
		t.Error("+Inf should return ok=false")
	}
	// Exact 2^64 -> false.
	if _, ok := floorUint64WithBound(c.two64, c.two64); ok {
		t.Error("2^64 should return ok=false")
	}
	// MaxUint64 + 0.5 -> MaxUint64, true (GO-ANOM-12 precision regression).
	maxPlusHalf := new(big.Float).SetPrec(prec).SetUint64(math.MaxUint64)
	maxPlusHalf.Add(maxPlusHalf, new(big.Float).SetPrec(prec).SetFloat64(0.5))
	got, ok := floorUint64WithBound(maxPlusHalf, c.two64)
	if !ok || got != math.MaxUint64 {
		t.Fatalf("floorUint64WithBound(MaxUint64+0.5) = (%d, %v), want (MaxUint64, true)", got, ok)
	}

	// Verify limitedBuffer caps stderr cleanly while accepting all bytes (GO-ANOM-06).
	lb := limitedBuffer{cap: 16}
	n1, err1 := lb.Write([]byte("0123456789"))
	n2, err2 := lb.Write(bytes.Repeat([]byte("A"), 32))
	n3, err3 := lb.Write([]byte("extra"))
	if err1 != nil || err2 != nil || err3 != nil || n1 != 10 || n2 != 32 || n3 != 5 {
		t.Fatalf("limitedBuffer writes = (%d,%v) (%d,%v) (%d,%v)", n1, err1, n2, err2, n3, err3)
	}
	if lb.buf.Len() != 16 || lb.buf.String() != "0123456789AAAAAA" {
		t.Fatalf("limitedBuffer content = %q (len=%d)", lb.buf.String(), lb.buf.Len())
	}
}

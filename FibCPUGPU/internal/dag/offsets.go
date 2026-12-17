package dag

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"sort"
)

const (
	// FIBCHeaderSize is the fixed 24-byte header size of a canonical FIBC v1 frame.
	FIBCHeaderSize uint64 = 24

	// MaxPipeReorderBytes bounds the in-memory pipe reorder buffer (256 MiB)
	// when --format bin --preserve-order writes to stdout without -o.
	MaxPipeReorderBytes uint64 = 256 << 20

	smallExactThreshold uint64 = 256
	maxSafeBinetN       uint64 = 1<<62 - 1
)

// ItemOffset describes the exact canonical FIBC frame geometry and byte offset
// of one requested target index.
type ItemOffset struct {
	RequestIndex int    `json:"request_index"`
	N            uint64 `json:"n"`
	Bitlen       uint64 `json:"bitlen"`
	Limbs        uint64 `json:"limbs"`
	FrameBytes   uint64 `json:"frame_bytes"`
	Offset       uint64 `json:"offset"`
}

// OffsetPlan holds exact Binet-predicted FIBC frame sizes and offsets for a
// requested sequence of Fibonacci indices.
type OffsetPlan struct {
	Items      []ItemOffset `json:"items"`
	TotalBytes uint64       `json:"total_bytes"`
	TotalBits  uint64       `json:"total_bits"`
}

// PredictedBitlen returns the exact bit-length of F(n) using small exact DP
// for n <= 256 and certified Binet interval arithmetic for larger n.
func PredictedBitlen(n uint64) (uint64, error) {
	if n == 0 {
		return 0, nil
	}
	if n == 1 || n == 2 {
		return 1, nil
	}
	if n > maxSafeBinetN {
		return 0, fmt.Errorf("index n=%d exceeds Binet bitlen safe range", n)
	}
	if n <= smallExactThreshold {
		return exactSmallBitlen(n), nil
	}
	for _, prec := range []uint{256, 512, 1024} {
		if bl, ok := binetBitlenWithPrec(n, prec); ok {
			return bl, nil
		}
	}
	return 0, fmt.Errorf("failed to certify Binet bitlen interval for n=%d", n)
}

func exactSmallBitlen(n uint64) uint64 {
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := uint64(0); i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	bl := a.BitLen()
	if bl <= 0 {
		return 0
	}
	return uint64(bl)
}

// FIBCFrameSize returns the exact bitlen, 64-bit limb count, and FIBC v1 frame
// byte size (24 + 8*limbs) for F(n).
func FIBCFrameSize(n uint64) (bitlen, limbs, frameBytes uint64, err error) {
	bitlen, err = PredictedBitlen(n)
	if err != nil {
		return 0, 0, 0, err
	}
	if bitlen == 0 {
		return 0, 0, FIBCHeaderSize, nil
	}
	limbs = (bitlen-1)/64 + 1
	if limbs > (math.MaxUint64-FIBCHeaderSize)/8 {
		return 0, 0, 0, fmt.Errorf("FIBC frame size overflows uint64 for n=%d", n)
	}
	return bitlen, limbs, FIBCHeaderSize + 8*limbs, nil
}

// ComputeBinetOffsets computes exact sequential FIBC byte offsets for requested
// indices in request order (preserving duplicates at distinct offsets).
func ComputeBinetOffsets(requested []uint64) (OffsetPlan, error) {
	items := make([]ItemOffset, len(requested))
	cache := make(map[uint64]ItemOffset, len(requested))
	var totalBytes uint64
	var totalBits uint64

	for idx, n := range requested {
		base, cached := cache[n]
		if !cached {
			bl, limbs, frameBytes, err := FIBCFrameSize(n)
			if err != nil {
				return OffsetPlan{}, err
			}
			base = ItemOffset{
				N:          n,
				Bitlen:     bl,
				Limbs:      limbs,
				FrameBytes: frameBytes,
			}
			cache[n] = base
		}
		if totalBytes > math.MaxUint64-base.FrameBytes {
			return OffsetPlan{}, fmt.Errorf("total FIBC size overflows uint64 at item %d (n=%d)", idx, n)
		}
		var carry uint64
		totalBits, carry = bits.Add64(totalBits, base.Bitlen, 0)
		if carry != 0 {
			return OffsetPlan{}, fmt.Errorf("total bit count overflows uint64 at item %d (n=%d)", idx, n)
		}
		item := base
		item.RequestIndex = idx
		item.Offset = totalBytes
		items[idx] = item
		totalBytes += base.FrameBytes
	}
	return OffsetPlan{
		Items:      items,
		TotalBytes: totalBytes,
		TotalBits:  totalBits,
	}, nil
}

// IsMonotoneNonDecreasing reports whether requested contains indices in
// non-decreasing order.
func IsMonotoneNonDecreasing(requested []uint64) bool {
	for i := 1; i < len(requested); i++ {
		if requested[i] < requested[i-1] {
			return false
		}
	}
	return true
}

// ReorderBufferBytes simulates ascending DAG target completion and computes the
// peak frame bytes held in memory when emitting FIBC frames in request order.
func ReorderBufferBytes(requested []uint64) (uint64, error) {
	if len(requested) <= 1 || IsMonotoneNonDecreasing(requested) {
		return 0, nil
	}

	unique := make([]uint64, 0, len(requested))
	lastPos := make(map[uint64]int, len(requested))
	frameSizes := make(map[uint64]uint64, len(requested))
	for i, n := range requested {
		if _, exists := lastPos[n]; !exists {
			_, _, fb, err := FIBCFrameSize(n)
			if err != nil {
				return 0, err
			}
			unique = append(unique, n)
			frameSizes[n] = fb
		}
		lastPos[n] = i
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })

	ready := make(map[uint64]bool, len(unique))
	buffered := make(map[uint64]bool, len(unique))
	var bufferedBytes uint64
	var peakBytes uint64
	nextEmit := 0

	for _, n := range unique {
		ready[n] = true
		for nextEmit < len(requested) && ready[requested[nextEmit]] {
			nextEmit++
		}
		for bn := range buffered {
			if lastPos[bn] < nextEmit {
				bufferedBytes -= frameSizes[bn]
				delete(buffered, bn)
			}
		}
		if lastPos[n] >= nextEmit {
			if bufferedBytes > math.MaxUint64-frameSizes[n] {
				return 0, fmt.Errorf("reorder buffer overflows uint64 at n=%d", n)
			}
			buffered[n] = true
			bufferedBytes += frameSizes[n]
		}
		if bufferedBytes > peakBytes {
			peakBytes = bufferedBytes
		}
	}
	return peakBytes, nil
}

type bfInterval struct {
	lo *big.Float
	hi *big.Float
}

func binetBitlenWithPrec(n uint64, prec uint) (uint64, bool) {
	ln2 := ivLn2(prec)
	sqrt5 := ivSqrtUint64(5, prec)
	one := ivExactUint64(1, prec)
	phi := ivQuoPos(ivAdd(one, sqrt5, prec), ivExactUint64(2, prec), prec)

	lnPhi := ivLnWithLn2(phi, prec, ln2)
	lnSqrt5 := ivLnWithLn2(sqrt5, prec, ln2)

	lnFn := ivSub(ivMulScalarUint64(lnPhi, n, prec), lnSqrt5, prec)
	log2Fn := ivQuoPos(lnFn, ln2, prec)

	loFloor, okLo := floorUint64WithBound(log2Fn.lo, prec)
	hiFloor, okHi := floorUint64WithBound(log2Fn.hi, prec)
	if !okLo || !okHi || loFloor != hiFloor {
		return 0, false
	}
	// Certify non-exactness across the integer boundary so bitlen = floor + 1 is unique.
	floorIv := ivExactUint64(loFloor, prec)
	if log2Fn.lo.Cmp(floorIv.hi) <= 0 {
		return 0, false
	}
	return loFloor + 1, true
}

func floorUint64WithBound(x *big.Float, prec uint) (uint64, bool) {
	if x == nil || x.Sign() < 0 || x.IsInf() {
		return 0, false
	}
	limit := new(big.Float).SetPrec(prec).SetUint64(math.MaxUint64)
	if x.Cmp(limit) >= 0 {
		return 0, false
	}
	v, _ := x.Uint64()
	return v, true
}

func ivExactUint64(v uint64, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetUint64(v)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetUint64(v)
	return bfInterval{lo: lo, hi: hi}
}

func ivAdd(a, b bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Add(a.lo, b.lo)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Add(a.hi, b.hi)
	return bfInterval{lo: lo, hi: hi}
}

func ivSub(a, b bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Sub(a.lo, b.hi)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Sub(a.hi, b.lo)
	return bfInterval{lo: lo, hi: hi}
}

func ivMulScalarUint64(a bfInterval, s uint64, prec uint) bfInterval {
	sv := ivExactUint64(s, prec)
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Mul(a.lo, sv.lo)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Mul(a.hi, sv.hi)
	return bfInterval{lo: lo, hi: hi}
}

func ivQuoPos(a, b bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Quo(a.lo, b.hi)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Quo(a.hi, b.lo)
	return bfInterval{lo: lo, hi: hi}
}

func ivSqrtUint64(v uint64, prec uint) bfInterval {
	x := new(big.Float).SetPrec(prec).SetUint64(v)
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Sqrt(x)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Sqrt(x)
	if lo.Cmp(hi) == 0 {
		// Force a strict 1-ULP enclosure on inexact square roots.
		one := new(big.Float).SetPrec(prec).SetInt64(1)
		eps := new(big.Float).SetPrec(prec).SetMantExp(one, 1-int(prec))
		lo.Mul(lo, new(big.Float).SetPrec(prec).Sub(one, eps))
		hi.Mul(hi, new(big.Float).SetPrec(prec).Add(one, eps))
	}
	return bfInterval{lo: lo, hi: hi}
}

func ivLn2(prec uint) bfInterval {
	// ln(2) = 2 * atanh(1/3).
	return ivTwoAtanhInvUint64(3, prec)
}

func ivLnWithLn2(x bfInterval, prec uint, ln2 bfInterval) bfInterval {
	low := ivLnPointWithLn2(x.lo, prec, ln2)
	high := ivLnPointWithLn2(x.hi, prec, ln2)
	return bfInterval{lo: low.lo, hi: high.hi}
}

func ivLnPointWithLn2(x *big.Float, prec uint, ln2 bfInterval) bfInterval {
	m := new(big.Float).SetPrec(prec)
	e := x.MantExp(m)
	// Keep reduced mantissa in [sqrt(2)/2, sqrt(2)].
	if m.Cmp(new(big.Float).SetPrec(prec).SetFloat64(0.75)) < 0 {
		m.SetMantExp(m, 1)
		e--
	}
	one := ivExactUint64(1, prec)
	mv := bfInterval{
		lo: new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Set(m),
		hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Set(m),
	}
	u := ivQuoPos(ivSub(mv, one, prec), ivAdd(mv, one, prec), prec)
	lnM := ivTwoAtanh(u, prec)
	if e == 0 {
		return lnM
	}
	if e > 0 {
		return ivAdd(lnM, ivMulScalarUint64(ln2, uint64(e), prec), prec)
	}
	return ivSub(lnM, ivMulScalarUint64(ln2, uint64(-e), prec), prec)
}

func ivTwoAtanhInvUint64(inv uint64, prec uint) bfInterval {
	u := ivQuoPos(ivExactUint64(1, prec), ivExactUint64(inv, prec), prec)
	return ivTwoAtanh(u, prec)
}

func ivTwoAtanh(u bfInterval, prec uint) bfInterval {
	// Sum 2 * sum_{k>=0} u^(2k+1)/(2k+1) with |u| < 1/2 using tail bound 2*term_hi.
	neg := u.hi.Sign() < 0
	absU := u
	if neg {
		absU = bfInterval{
			lo: new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Neg(u.hi),
			hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Neg(u.lo),
		}
	}
	u2 := bfInterval{
		lo: new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Mul(absU.lo, absU.lo),
		hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Mul(absU.hi, absU.hi),
	}
	sumLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf)
	sumHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf)
	powLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Set(absU.lo)
	powHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Set(absU.hi)
	termLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf)
	termHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf)
	denom := new(big.Float).SetPrec(prec)
	thresh := new(big.Float).SetPrec(prec).SetInt64(1)
	thresh.SetMantExp(thresh, -int(prec))

	for k := uint64(0); ; k++ {
		denom.SetUint64(2*k + 1)
		termLo.Quo(powLo, denom)
		termHi.Quo(powHi, denom)
		sumLo.Add(sumLo, termLo)
		sumHi.Add(sumHi, termHi)
		if termHi.Cmp(thresh) < 0 || k >= 4096 {
			break
		}
		powLo.Mul(powLo, u2.lo)
		powHi.Mul(powHi, u2.hi)
	}
	sumLo.SetMantExp(sumLo, 1)
	sumHi.SetMantExp(sumHi, 1)
	termHi.SetMantExp(termHi, 2)
	sumHi.Add(sumHi, termHi)
	if neg {
		return bfInterval{
			lo: new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Neg(sumHi),
			hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Neg(sumLo),
		}
	}
	return bfInterval{lo: sumLo, hi: sumHi}
}

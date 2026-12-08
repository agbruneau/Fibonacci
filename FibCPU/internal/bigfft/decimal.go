// Fast decimal conversion and O(1) 128-bit scientific-notation estimation for
// multi-million-digit integers (PERF-04, REQ-PERF-08 / ANOM-06).
//
// FormatDecimalFast accelerates base-10 rendering above decimalFastThresholdWords
// by combining FFT squaring for 10^(19*2^j), FFT-accelerated Newton-Barrett
// reciprocal division at the top levels of the recursion tree, and non-blocking
// semaphore-bounded parallel divide-and-conquer into a single pre-sized output
// buffer.
//
// FormatScientific128 computes the exact digit count and half-to-even %.6e
// scientific notation in O(1) time from only the top 128 bits of x using
// directed-rounding 256-bit interval arithmetic, returning ok = false whenever
// the proven error enclosure straddles a power-of-10 decade or a half-way
// rounding boundary.

package bigfft

import (
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"sync"
)

const (
	// decimalChunkDigits is the number of decimal digits in 10^19, the largest
	// power of 10 fitting in uint64. Every internal split in FormatDecimalFast
	// divides by 10^(19 * 2^level).
	decimalChunkDigits = 19

	// decimalFastThresholdWords is the minimum magnitude length (in big.Word)
	// above which FormatDecimalFast switches from math/big.Int.Text(10) to
	// FFT-accelerated parallel divide-and-conquer. Below 50,000 words (~1M
	// decimal digits), math/big's single-pass conversion already runs in tens
	// of milliseconds with lower setup cost (PERF-04, ANOM-06).
	decimalFastThresholdWords = 50_000

	// decimalLeafWords is the leaf word-length below which recursive subtasks
	// finish formatting directly via math/big.Int.Append(10). Sizing leaves at
	// ~8K words (~155K digits) lets math/big handle the sub-FFT base cases in
	// parallel across cores without paying per-node QuoRem allocations.
	decimalLeafWords = 8192

	// decimalParallelMinLevel is the minimum power-of-10 tree level at which
	// renderDecimalRec attempts to spawn a sibling worker via getSemaphore().
	// Level 9 corresponds to 19 * 2^9 = 9,728 digits per half, ensuring worker
	// chunks are coarse enough to amortize goroutine dispatch.
	decimalParallelMinLevel = 9

	// decimalNewtonBasePrec is the initial bit precision computed directly via
	// big.Int.Quo before doubling with Newton-Raphson iterations.
	decimalNewtonBasePrec = 512

	// sciIntervalPrec is the big.Float precision (bits) used by
	// FormatScientific128 for directed-rounding interval enclosures. 256 bits
	// fits in 4 uint64 words while keeping interval width dominated solely by
	// the 128-bit input truncation (~2^-127).
	sciIntervalPrec = 256

	// sciPow10TableBits is the number of precomputed 10^(2^j) normalized
	// interval entries (j = 0..60, covering exponents up to 2^61 - 1 ≈ 2.3e18
	// without int64 binary-exponent overflow: pow10Pow2[60].exp ≈ 3.83e18 < MaxInt64/2,
	// and accumulated rounding error <= 2^(60-255) = 2^-195 << 2^-127) (ANOM-15).
	sciPow10TableBits = 61

	// decimalLeafMaxPoolBytes caps the retained capacity of pooled leaf byte
	// buffers used by renderDecimalLeaf so huge fallback leaves never bloat
	// the pool (PERF-16).
	decimalLeafMaxPoolBytes = 1 << 20

	// log10Of2Upper strictly upper-bounds log10(2) = 0.3010299956639812 so
	// int(float64(bitLen)*log10Of2Upper) + 16 always exceeds the true decimal
	// digit count plus sign byte without double-sizing the output buffer.
	log10Of2Upper = 0.30103
)

// sciFloat represents a positive real value mant * 2^exp where mant is a
// 256-bit big.Float normalized in [0.5, 1) and exp is an int64 binary
// exponent decoupled from big.Float's 32-bit exponent limit (ANOM-15).
type sciFloat struct {
	mant big.Float
	exp  int64
}

// mulSciFloat sets dst = a * b using dst.mant's configured precision and
// directed rounding mode, keeping dst.mant normalized in [0.5, 1) with zero
// allocations (MantExp(&dst.mant) is an exact power-of-two shift) (ANOM-15).
func mulSciFloat(dst, a, b *sciFloat) {
	dst.mant.Mul(&a.mant, &b.mant)
	de := dst.mant.MantExp(&dst.mant)
	dst.exp = a.exp + b.exp + int64(de)
}

var (
	bigOne   = big.NewInt(1)
	bigPow19 = new(big.Int).SetUint64(10_000_000_000_000_000_000)

	// Read-only directed-rounding decoupled-exponent enclosures
	// pow10Pow2Lo[j] <= 10^(2^j) <= pow10Pow2Hi[j] initialized once at package
	// startup so FormatScientific128 works for arbitrary bitLen > big.MaxExp
	// (including F(10B) at 6.94e9 bits) without squaring per call (PERF-04, ANOM-15).
	pow10Pow2Lo [sciPow10TableBits]sciFloat
	pow10Pow2Hi [sciPow10TableBits]sciFloat

	// decimalLeafBufPool pools scratch byte slices for renderDecimalLeaf so
	// divide-and-conquer leaves do not allocate a fresh ~155 KiB buffer per
	// leaf (PERF-16).
	decimalLeafBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, 0, 1<<18)
			return &b
		},
	}
)

func init() {
	// 10 = 0.625 * 2^4 is exact in binary floating point.
	pow10Pow2Lo[0].mant.SetPrec(sciIntervalPrec).SetMode(big.ToNegativeInf).SetFloat64(0.625)
	pow10Pow2Lo[0].exp = 4
	pow10Pow2Hi[0].mant.SetPrec(sciIntervalPrec).SetMode(big.ToPositiveInf).SetFloat64(0.625)
	pow10Pow2Hi[0].exp = 4
	for j := 1; j < sciPow10TableBits; j++ {
		pow10Pow2Lo[j].mant.SetPrec(sciIntervalPrec).SetMode(big.ToNegativeInf)
		mulSciFloat(&pow10Pow2Lo[j], &pow10Pow2Lo[j-1], &pow10Pow2Lo[j-1])
		pow10Pow2Hi[j].mant.SetPrec(sciIntervalPrec).SetMode(big.ToPositiveInf)
		mulSciFloat(&pow10Pow2Hi[j], &pow10Pow2Hi[j-1], &pow10Pow2Hi[j-1])
	}
}

// FormatDecimalFast returns the base-10 decimal representation of x, matching
// x.String() character for character while accelerating multi-million-digit
// integers through FFT squaring, Newton-Barrett reciprocal division, and
// parallel divide-and-conquer formatting (PERF-04, ANOM-06).
func FormatDecimalFast(x *big.Int) string {
	if x == nil {
		return "<nil>"
	}
	if x.Sign() == 0 {
		return "0"
	}
	if len(x.Bits()) <= decimalFastThresholdWords {
		return x.Text(10)
	}
	return formatDecimalDC(x)
}

// formatDecimalDC performs the divide-and-conquer decimal conversion
// unconditionally (for any non-nil x). Separated from FormatDecimalFast so unit
// tests can exercise the full recursive, Newton-Barrett, and parallel paths
// across small and medium inputs without allocating gigabyte fixtures.
func formatDecimalDC(x *big.Int) string {
	if x == nil {
		return "<nil>"
	}
	sign := x.Sign()
	if sign == 0 {
		return "0"
	}

	// Build a read-only positive view sharing x.Bits() so we never mutate or
	// duplicate the caller's magnitude slice.
	var abs big.Int
	abs.SetBits(x.Bits())

	if abs.Cmp(bigPow19) < 0 {
		if sign < 0 {
			return "-" + abs.Text(10)
		}
		return abs.Text(10)
	}

	bitLen := abs.BitLen()
	powers := buildDecimalPowers(bitLen)
	topLevel := len(powers) - 1
	// Guard decimalChunkDigits << (topLevel+1) against signed int overflow on
	// 32-bit targets (ANOM-15).
	if topLevel >= bits.UintSize-6 {
		return x.Text(10)
	}
	invs := buildDecimalReciprocals(powers)

	// Single pre-sized output buffer; every recursive branch writes to a
	// strictly disjoint byte subrange [start, end), making parallel writes
	// race-free and eliminating intermediate string concatenations (PERF-04).
	bufLen := int(float64(bitLen)*log10Of2Upper) + 16
	buf := make([]byte, bufLen)
	rootWidth := decimalChunkDigits << (topLevel + 1)

	start := renderDecimalRec(buf, bufLen, rootWidth, &abs, topLevel, powers, invs, false)
	if sign < 0 {
		start--
		buf[start] = '-'
	}
	return string(buf[start:])
}

// buildDecimalPowers computes powers[j] = 10^(19 * 2^j) using uncached FFT
// squaring until powers[last]^2 is guaranteed strictly greater than any
// bitLen-bit integer (2*BitLen(P) - 2 >= bitLen => P^2 >= 2^bitLen > u).
// Bypassing TransformCache prevents single-use powers from thrashing the
// global cache (PERF-16).
func buildDecimalPowers(bitLen int) []*big.Int {
	powers := make([]*big.Int, 1, 24)
	powers[0] = bigPow19
	for 2*powers[len(powers)-1].BitLen()-2 < bitLen {
		prev := powers[len(powers)-1]
		next := sqrFastUncached(new(big.Int), prev)
		powers = append(powers, next)
	}
	return powers
}

// buildDecimalReciprocals precomputes scaled Newton reciprocals
// invs[j] ≈ floor(2^(2*m_j) / powers[j]) for levels that both exceed the FFT
// multiplication threshold and will actually split nodes above decimalLeafWords
// (PERF-04, ANOM-06).
func buildDecimalReciprocals(powers []*big.Int) []*big.Int {
	invs := make([]*big.Int, len(powers))
	minDivisorWords := max(getFFTThreshold(), decimalLeafWords/2)
	for j, d := range powers {
		if len(d.Bits()) > minDivisorWords {
			invs[j] = computeReciprocal(d)
		}
	}
	return invs
}

// mulFast multiplies a*b into dst via uncached FFT multiplication, avoiding
// global TransformCache pollution on ephemeral decimal conversion operands
// while falling back to big.Int.Mul on error so formatting stays total (PERF-16).
func mulFast(dst, a, b *big.Int) *big.Int {
	res, err := mulToUncached(dst, a, b)
	if err != nil {
		return dst.Mul(a, b)
	}
	return res
}

// sqrFastUncached squares a into dst via uncached FFT squaring, falling back
// to big.Int.Mul on error (PERF-16).
func sqrFastUncached(dst, a *big.Int) *big.Int {
	res, err := sqrToUncached(dst, a)
	if err != nil {
		return dst.Mul(a, a)
	}
	return res
}

// computeReciprocal returns an integer approximation within +/-4 of
// floor(2^(2*m) / d) where m = d.BitLen() > 0, using incremental Newton-Raphson
// precision doubling backed by bigfft.MulTo:
//
//	x_{new} = x*2^(n-c) + floor((x * (Delta >> (c-4))) / 2^(c+4))
//
// where Delta = 2^(c+n) - x*d_trunc has at most ~n bits so Delta>>(c-4) has
// only ~n/2 bits, cutting the second multiplication per step to half width
// (4x less work and memory than multiplying x by 2^(c+n+1)-p) (PERF-04, ANOM-06).
func computeReciprocal(d *big.Int) *big.Int {
	m := d.BitLen()
	if m <= decimalNewtonBasePrec {
		num := new(big.Int).Lsh(bigOne, uint(2*m)) // #nosec G115 -- m is a positive bit length
		return num.Quo(num, d)
	}

	// Seed from the top decimalNewtonBasePrec bits of d via big.Int.Quo.
	curPrec := decimalNewtonBasePrec
	dTrunc := new(big.Int).Rsh(d, uint(m-curPrec)) // #nosec G115 -- m > curPrec by branch above
	x := new(big.Int).Lsh(bigOne, uint(2*curPrec))
	x.Quo(x, dTrunc)

	p := new(big.Int)
	delta := new(big.Int)
	corr := new(big.Int)

	// Each step doubles precision with an 8-bit guard margin (nextPrec <= 2*curPrec - 8),
	// proving a strict contraction of relative error below 2*2^(-nextPrec) so
	// |x - 2^(2m)/d| < 4 upon exit.
	for curPrec < m {
		nextPrec := min(2*curPrec-8, m)
		shift := nextPrec - curPrec
		dTrunc.Rsh(d, uint(m-nextPrec)) // #nosec G115 -- m >= nextPrec

		p = mulFast(p, x, dTrunc)
		delta.Lsh(bigOne, uint(curPrec+nextPrec)) // #nosec G115 -- positive bit counts
		delta.Sub(delta, p)

		// Truncate low (curPrec-4) bits of delta (introduces < 1/8 ULP error)
		// so the correction multiply is ~(nextPrec/2) x (nextPrec/2) bits.
		deltaNeg := delta.Sign() < 0
		if deltaNeg {
			delta.Neg(delta)
		}
		delta.Rsh(delta, uint(curPrec-4)) // #nosec G115 -- curPrec >= 512
		corr = mulFast(corr, x, delta)
		corr.Rsh(corr, uint(curPrec+4)) // #nosec G115 -- curPrec >= 512

		x.Lsh(x, uint(shift)) // #nosec G115 -- shift >= 0
		if deltaNeg {
			x.Sub(x, corr)
		} else {
			x.Add(x, corr)
		}
		curPrec = nextPrec
	}
	return x
}

// quoRemFast computes exact (q, r) = (u/d, u%d). When inv ≈ floor(2^(2*m)/d) is
// provided and u < 2^(2*m) (guaranteed for every balanced split in
// renderDecimalRec), Barrett reduction computes q via two bigfft.MulTo calls
// and a handful of exact O(n) remainder adjustments (PERF-04, ANOM-06).
func quoRemFast(u, d, inv *big.Int) (q, r *big.Int) {
	if inv == nil {
		q = new(big.Int)
		r = new(big.Int)
		q.QuoRem(u, d, r)
		return q, r
	}
	m := d.BitLen()
	if u.BitLen() > 2*m {
		q = new(big.Int)
		r = new(big.Int)
		q.QuoRem(u, d, r)
		return q, r
	}

	// qEst = floor((floor(u / 2^(m-1)) * inv) / 2^(m+1)).
	uHi := new(big.Int).Rsh(u, uint(m-1)) // #nosec G115 -- m >= 1
	q = mulFast(new(big.Int), uHi, inv)
	q.Rsh(q, uint(m+1)) // #nosec G115 -- m >= 1

	prod := mulFast(uHi, q, d)
	r = new(big.Int).Sub(u, prod)
	for r.Sign() < 0 {
		r.Add(r, d)
		q.Sub(q, bigOne)
	}
	for r.Cmp(d) >= 0 {
		r.Sub(r, d)
		q.Add(q, bigOne)
	}
	return q, r
}

// fillZeroBytes writes ASCII '0' across b.
func fillZeroBytes(b []byte) {
	for i := range b {
		b[i] = '0'
	}
}

// renderDecimalLeaf writes u into buf ending at end using math/big.Int.Append.
// When padZero is true, [end-width : end-len(digits)] is left-padded with '0'.
func renderDecimalLeaf(buf []byte, end, width int, u *big.Int, padZero bool) int {
	if u.Sign() == 0 {
		if padZero {
			fillZeroBytes(buf[end-width : end])
			return end - width
		}
		buf[end-1] = '0'
		return end - 1
	}
	bp := decimalLeafBufPool.Get().(*[]byte)
	digits := u.Append((*bp)[:0], 10)
	copy(buf[end-len(digits):end], digits)
	if cap(digits) <= decimalLeafMaxPoolBytes {
		*bp = digits[:0]
		decimalLeafBufPool.Put(bp)
	}
	if padZero {
		fillZeroBytes(buf[end-width : end-len(digits)])
		return end - width
	}
	return end - len(digits)
}

// renderDecimalRec recursively splits u by powers[level] = 10^(19*2^level) and
// writes its decimal digits into buf ending at index end. Returns the start
// index of the written digits in buf.
func renderDecimalRec(buf []byte, end, width int, u *big.Int, level int, powers, invs []*big.Int, padZero bool) int {
	if level < 0 || u.Sign() == 0 || len(u.Bits()) <= decimalLeafWords {
		return renderDecimalLeaf(buf, end, width, u, padZero)
	}

	d := powers[level]
	halfWidth := decimalChunkDigits << level

	// Short-circuit when u < d: quotient is zero so skip division completely.
	if u.Cmp(d) < 0 {
		if padZero {
			fillZeroBytes(buf[end-width : end-halfWidth])
			renderDecimalRec(buf, end, halfWidth, u, level-1, powers, invs, true)
			return end - width
		}
		return renderDecimalRec(buf, end, halfWidth, u, level-1, powers, invs, false)
	}

	q, r := quoRemFast(u, d, invs[level])

	// Parallelize large subtrees via non-blocking acquire on getSemaphore() so
	// nested calls can never deadlock against concurrent FFT workers (PERF-04).
	if level >= decimalParallelMinLevel && maxFFTWorkers() > 1 {
		sem := getSemaphore()
		select {
		case sem <- struct{}{}:
			return renderDecimalParallel(buf, end, halfWidth, q, r, level-1, powers, invs, padZero, sem)
		default:
			// Semaphore busy: continue sequentially without blocking.
		}
	}

	renderDecimalRec(buf, end, halfWidth, r, level-1, powers, invs, true)
	return renderDecimalRec(buf, end-halfWidth, halfWidth, q, level-1, powers, invs, padZero)
}

// renderDecimalParallel runs the left subtree (q) on a semaphore-bounded worker
// goroutine while executing the right subtree (r) on the calling goroutine,
// ensuring wg.Wait() always completes before re-panicking (FFT-02, ADR-0002).
func renderDecimalParallel(buf []byte, end, halfWidth int, q, r *big.Int, nextLevel int, powers, invs []*big.Int, padZero bool, sem chan struct{}) int {
	var wg sync.WaitGroup
	wg.Add(1)
	var leftStart int
	var asyncPanic any
	go func() {
		defer wg.Done()
		defer func() { <-sem }()
		defer func() { asyncPanic = recover() }()
		leftStart = renderDecimalRec(buf, end-halfWidth, halfWidth, q, nextLevel, powers, invs, padZero)
	}()

	var syncPanic any
	func() {
		defer func() { syncPanic = recover() }()
		renderDecimalRec(buf, end, halfWidth, r, nextLevel, powers, invs, true)
	}()

	wg.Wait()
	if syncPanic != nil {
		panic(syncPanic)
	}
	if asyncPanic != nil {
		panic(asyncPanic)
	}
	return leftStart
}

// ─────────────────────────────────────────────────────────────────────────────
// O(1) 128-bit Scientific Notation & Digit Count
// ─────────────────────────────────────────────────────────────────────────────

// sciScratch holds pre-sized 256-bit big.Float temporaries reused across
// FormatScientific128 calls via sciScratchPool (pointer-typed to satisfy
// staticcheck SA6002 with zero boxing allocations) (PERF-04, ANOM-06, ANOM-15).
type sciScratch struct {
	xLo, xHi       sciFloat
	fHi, fLo       big.Float
	pLo, pHi       sciFloat
	mLo, mHi       big.Float
	halfLo, halfHi big.Float
}

var (
	sciConst1e6 big.Float
	sciConst1e7 big.Float
	sciConst05  big.Float

	sciScratchPool = sync.Pool{
		New: func() any {
			s := &sciScratch{}
			s.xLo.mant.SetPrec(sciIntervalPrec)
			s.xHi.mant.SetPrec(sciIntervalPrec)
			s.fHi.SetPrec(sciIntervalPrec)
			s.fLo.SetPrec(sciIntervalPrec)
			s.pLo.mant.SetPrec(sciIntervalPrec).SetMode(big.ToNegativeInf)
			s.pHi.mant.SetPrec(sciIntervalPrec).SetMode(big.ToPositiveInf)
			s.mLo.SetPrec(sciIntervalPrec).SetMode(big.ToNegativeInf)
			s.mHi.SetPrec(sciIntervalPrec).SetMode(big.ToPositiveInf)
			s.halfLo.SetPrec(sciIntervalPrec).SetMode(big.ToNegativeInf)
			s.halfHi.SetPrec(sciIntervalPrec).SetMode(big.ToPositiveInf)
			return s
		},
	}
)

func init() {
	sciConst1e6.SetPrec(sciIntervalPrec).SetUint64(1_000_000)
	sciConst1e7.SetPrec(sciIntervalPrec).SetUint64(10_000_000)
	sciConst05.SetPrec(sciIntervalPrec).SetFloat64(0.5)
}

// FormatScientific128 computes the exact base-10 digit count and 7-significant-digit
// half-to-even scientific notation ("d.dddddde+XX") of a non-negative integer x
// in O(1) time from its top 128 bits (PERF-04, ANOM-06, ANOM-15).
//
// For x with BitLen <= 128, exact formatting is always produced (ok = true).
// For larger x (including bitLen > big.MaxExp such as F(10^10) at 6.94e9 bits),
// decoupled int64-exponent 256-bit directed-rounding interval arithmetic proves
// whether both the decimal decade (10^e <= x < 10^(e+1)) and the nearest 7-digit
// mantissa are uniquely determined by the top 128 bits. If the proven interval
// straddles a decade boundary (e.g. 10^k ± 1) or a half-way rounding boundary
// (e.g. ...500000...), FormatScientific128 returns (0, "", false) so the caller
// can fall back to an exact base-10 conversion without ever returning an
// approximate or wrong digit.
func FormatScientific128(x *big.Int) (numDigits int, sci string, ok bool) {
	if x == nil || x.Sign() < 0 {
		return 0, "", false
	}
	if x.Sign() == 0 {
		return 1, "0.000000e+00", true
	}

	bitLen := x.BitLen()
	if bitLen <= 128 {
		digits := x.Text(10)
		return len(digits), formatScientificFromDigits(digits), true
	}

	hi, lo := extractTop128(x.Bits())
	nDigits, sci, ok := formatScientific128Top(hi, lo, int64(bitLen))
	if !ok || nDigits > int64(math.MaxInt) {
		return 0, "", false
	}
	return int(nDigits), sci, true
}

// formatScientific128Top evaluates FormatScientific128 purely from the top 128
// bits (hi, lo) and int64 bitLen (> 128, with bit 63 of hi set). Separating
// this core allows unit tests to verify arbitrary multi-billion-bit inputs
// (such as F(10^10) at bitLen=6_942_419_136) in O(1) time and memory (ANOM-15).
func formatScientific128Top(hi, lo uint64, bitLen int64) (numDigits int64, sci string, ok bool) {
	if bitLen <= 128 || hi < uint64(1)<<63 {
		return 0, "", false
	}

	sc := sciScratchPool.Get().(*sciScratch)
	defer sciScratchPool.Put(sc)

	// Construct the mathematically exact normalized enclosure xLo <= x < xHi
	// with decoupled int64 binary exponents (zero rounding error: 129-bit
	// mantissas fit in 256-bit big.Float).
	buildTop128Interval(sc, hi, lo, bitLen)

	// Initial estimate of e = floor(log10(x)) accurate to within +/- 1 for all
	// physically addressable integers (bitLen <= 2^51).
	// Bit 63 of hi is always 1, so f = float64(hi)/2^63 lies in [1, 2).
	f := float64(hi) / float64(uint64(1)<<63)
	expEst := int64(math.Floor((float64(bitLen-1) + math.Log2(f)) * (math.Ln2 / math.Ln10)))

	expAligned, aligned := alignScientificDecade(sc, expEst)
	if !aligned {
		return 0, "", false
	}

	// Verify the enclosure does not touch or straddle any half-integer k + 0.5:
	// qLo == qHi && accLo != Exact proves qLo - 0.5 < x/10^(e-6) < qLo + 0.5
	// strictly, so qLo is the unique nearest integer with no possible tie.
	sc.halfLo.Add(&sc.mLo, &sciConst05)
	sc.halfHi.Add(&sc.mHi, &sciConst05)

	qLo, accLo := sc.halfLo.Int64()
	qHi, _ := sc.halfHi.Int64()
	if qLo != qHi || accLo == big.Exact {
		return 0, "", false
	}

	numDigits = expAligned + 1
	sciExp := expAligned
	mant := qLo
	if mant == 10_000_000 {
		mant = 1_000_000
		sciExp++
	}
	return numDigits, formatSciFromInt64(mant, sciExp), true
}

// alignScientificDecade refines expEst by at most +/-1 until the 256-bit
// enclosure [sc.mLo, sc.mHi) of x/10^(exp-6) is proven to lie inside
// [10^6, 10^7], returning ok = false if the enclosure straddles a decade
// boundary (PERF-04, ANOM-06, ANOM-15).
func alignScientificDecade(sc *sciScratch, expEst int64) (alignedExp int64, ok bool) {
	// 10^6 has binary exponent 20 (2^19 < 10^6 < 2^20);
	// 10^7 has binary exponent 24 (2^23 < 10^7 < 2^24).
	const (
		minDecadeBinExp = 20
		maxDecadeBinExp = 24
	)
	for attempt := 0; attempt < 3; attempt++ {
		scaleExp := expEst - 6
		if scaleExp < 0 || scaleExp >= int64(1)<<sciPow10TableBits {
			return 0, false
		}
		pow10IntervalInto(&sc.pLo, &sc.pHi, scaleExp)

		sc.mLo.Quo(&sc.xLo.mant, &sc.pHi.mant)
		mLoExp := sc.xLo.exp - sc.pHi.exp + int64(sc.mLo.MantExp(&sc.mLo))
		sc.mHi.Quo(&sc.xHi.mant, &sc.pLo.mant)
		mHiExp := sc.xHi.exp - sc.pLo.exp + int64(sc.mHi.MantExp(&sc.mHi))

		// Adjust expEst via decoupled exponents before calling SetMantExp.
		if mHiExp < minDecadeBinExp {
			expEst--
			continue
		}
		if mLoExp > maxDecadeBinExp {
			expEst++
			continue
		}
		if mLoExp < -1024 || mLoExp > 1024 || mHiExp < -1024 || mHiExp > 1024 {
			return 0, false
		}
		sc.mLo.SetMantExp(&sc.mLo, int(mLoExp))
		sc.mHi.SetMantExp(&sc.mHi, int(mHiExp))

		// Adjust expEst if the enclosure proves x lies strictly outside [10^e, 10^(e+1)).
		if sc.mHi.Cmp(&sciConst1e6) <= 0 {
			expEst--
			continue
		}
		if sc.mLo.Cmp(&sciConst1e7) >= 0 {
			expEst++
			continue
		}
		// Since x < xHi strictly, mHi == 10^7 still proves x < 10^(expEst+1).
		if sc.mLo.Cmp(&sciConst1e6) < 0 || sc.mHi.Cmp(&sciConst1e7) > 0 {
			return 0, false
		}
		return expEst, true
	}
	return 0, false
}

// extractTop128 extracts floor(x / 2^(bitLen-128)) as (hi, lo) directly from
// x.Bits() in O(1) without touching low words. Caller requires x.BitLen() > 128.
func extractTop128(words []big.Word) (hi, lo uint64) {
	n := len(words)
	topBits := bits.Len(uint(words[n-1]))
	if _W == 64 {
		w0 := uint64(words[n-1])
		w1 := uint64(words[n-2])
		if topBits == 64 {
			return w0, w1
		}
		w2 := uint64(words[n-3])
		lsh := uint(64 - topBits) // #nosec G115 -- topBits in [1, 63]
		rsh := uint(topBits)      // #nosec G115 -- topBits in [1, 63]
		return (w0 << lsh) | (w1 >> rsh), (w1 << lsh) | (w2 >> rsh)
	}

	// 32-bit word layout (GOARCH=386/arm): bitLen > 128 guarantees n >= 5.
	w0 := (uint64(words[n-1]) << 32) | uint64(words[n-2])
	w1 := (uint64(words[n-3]) << 32) | uint64(words[n-4])
	if topBits == 32 {
		return w0, w1
	}
	w2 := uint64(words[n-5]) << 32
	topBits64 := topBits + 32
	lsh := uint(64 - topBits64) // #nosec G115 -- topBits64 in [33, 63]
	rsh := uint(topBits64)      // #nosec G115 -- topBits64 in [33, 63]
	return (w0 << lsh) | (w1 >> rsh), (w1 << lsh) | (w2 >> rsh)
}

// buildTop128Interval constructs exact normalized 256-bit sciFloats
// xLo = (hi*2^64+lo)*2^(bitLen-128) and xHi = (hi*2^64+lo+1)*2^(bitLen-128)
// enclosing xLo <= x < xHi (ANOM-15).
func buildTop128Interval(sc *sciScratch, hi, lo uint64, bitLen int64) {
	setSciFloatFromUint128(&sc.xLo, &sc.fHi, &sc.fLo, hi, lo, bitLen)
	loNext, carry := bits.Add64(lo, 1, 0)
	hiNext, overflow := bits.Add64(hi, 0, carry)
	if overflow != 0 {
		// All 128 top bits are 1, so (top + 1) * 2^(bitLen-128) == 2^bitLen = 0.5 * 2^(bitLen+1).
		sc.xHi.mant.SetFloat64(0.5)
		sc.xHi.exp = bitLen + 1
		return
	}
	setSciFloatFromUint128(&sc.xHi, &sc.fHi, &sc.fLo, hiNext, loNext, bitLen)
}

// setSciFloatFromUint128 sets dst to the exact normalized 256-bit sciFloat
// equal to (hi*2^64 + lo) * 2^(bitLen-128). Caller guarantees bit 63 of hi is 1
// and prec == sciIntervalPrec (ANOM-15).
func setSciFloatFromUint128(dst *sciFloat, fHi, fLo *big.Float, hi, lo uint64, bitLen int64) {
	fHi.SetUint64(hi)
	fHi.SetMantExp(fHi, 64)
	fLo.SetUint64(lo)
	dst.mant.Add(fHi, fLo)
	de := dst.mant.MantExp(&dst.mant)
	dst.exp = bitLen - 128 + int64(de)
}

// pow10IntervalInto computes a rigorous directed-rounding decoupled-exponent
// enclosure lo <= 10^exp <= hi from the precomputed pow10Pow2Lo/Hi table (ANOM-15).
func pow10IntervalInto(lo, hi *sciFloat, exp int64) {
	// 1 = 0.5 * 2^1 is exact in binary floating point.
	lo.mant.SetFloat64(0.5)
	lo.exp = 1
	hi.mant.SetFloat64(0.5)
	hi.exp = 1
	for j, e := 0, uint64(exp); e > 0; j, e = j+1, e>>1 { // #nosec G115 -- exp >= 0 enforced by caller
		if e&1 != 0 {
			mulSciFloat(lo, lo, &pow10Pow2Lo[j])
			mulSciFloat(hi, hi, &pow10Pow2Hi[j])
		}
	}
}

// formatScientificFromDigits formats an exact decimal digit string (no sign, no
// leading zeros) into d.dddddde+XX using half-to-even rounding, matching
// cli.scientificNotation and fmt %.6e without heap-copying the input string.
func formatScientificFromDigits(digits string) string {
	const sig = 7
	exp := len(digits) - 1
	var mant [sig]byte
	if len(digits) < sig {
		copy(mant[:], digits)
		for i := len(digits); i < sig; i++ {
			mant[i] = '0'
		}
	} else {
		copy(mant[:], digits[:sig])
		if shouldRoundUpHalfEven(mant[sig-1], digits[sig:]) {
			carried := true
			for i := sig - 1; i >= 0; i-- {
				if mant[i] < '9' {
					mant[i]++
					carried = false
					break
				}
				mant[i] = '0'
			}
			if carried {
				mant[0] = '1'
				exp++
			}
		}
	}
	return formatSciMantissa(mant, int64(exp))
}

// shouldRoundUpHalfEven reports whether rounding at the boundary after lastDigit
// rounds up under IEEE half-to-even given the possibly-empty tail rest.
func shouldRoundUpHalfEven(lastDigit byte, rest string) bool {
	if rest == "" || rest[0] < '5' {
		return false
	}
	if rest[0] > '5' {
		return true
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] != '0' {
			return true
		}
	}
	return (lastDigit-'0')%2 == 1
}

// formatSciFromInt64 formats a 7-digit integer mant in [1_000_000, 9_999_999]
// and non-negative exponent exp as d.dddddde+XX.
func formatSciFromInt64(mant, exp int64) string {
	var d [7]byte
	v := mant
	for i := 6; i >= 0; i-- {
		d[i] = byte('0' + v%10)
		v /= 10
	}
	return formatSciMantissa(d, exp)
}

// formatSciMantissa formats mant[0..6] and exp >= 0 as "%c.%se+%02d" on stack.
func formatSciMantissa(mant [7]byte, exp int64) string {
	var buf [32]byte
	buf[0] = mant[0]
	buf[1] = '.'
	copy(buf[2:8], mant[1:7])
	buf[8] = 'e'
	buf[9] = '+'
	pos := 10
	if exp < 10 {
		buf[pos] = '0'
		pos++
	}
	out := strconv.AppendInt(buf[:pos], exp, 10)
	return string(out)
}

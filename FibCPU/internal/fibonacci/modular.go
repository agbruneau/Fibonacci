package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// defaultBarrettBitThreshold activates Barrett modular reduction backed by
// bigfft.MulTo once the modulus exceeds ~50,000 decimal digits (166,096 bits),
// reducing per-step modular reduction from O(K^2) schoolbook division to
// O(M(K)) (PERF-11, ANOM-14).
const defaultBarrettBitThreshold = 166_096

// mulMod64 returns (a * b) % mod for 0 <= a, b < mod without overflow.
// Because a <= mod-1 and b <= mod-1, a*b < mod*2^64 holds for every uint64
// mod >= 1, guaranteeing hi < mod so bits.Div64 never panics (PERF-11).
func mulMod64(a, b, mod uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, mod)
	return rem
}

// bigOne is an immutable constant for checking m == 1 without allocations.
var bigOne = big.NewInt(1)

// addMod64 returns (a + b) % mod for 0 <= a, b < mod <= math.MaxUint64 without
// overflow, covering full 64-bit moduli including 10^19 (--last-digits 19)
// (PERF-08).
func addMod64(a, b, mod uint64) uint64 {
	s, carry := bits.Add64(a, b, 0)
	if carry != 0 || s >= mod {
		s -= mod
	}
	return s
}

// subMod64 returns (a - b) % mod in [0, mod) for 0 <= a, b < mod <= math.MaxUint64
// without overflow (PERF-08).
func subMod64(a, b, mod uint64) uint64 {
	if a >= b {
		return a - b
	}
	return mod - (b - a)
}

// fastDoublingModUint64 computes F(n) mod mod in pure uint64 registers with
// zero heap allocations for ANY uint64 modulus 1 <= mod <= math.MaxUint64
// (covering every 10^K with 1 <= K <= 19). Uses Takahashi's 2-squaring
// recurrence (2 mulMod64 per interior bit, 1 mulMod64 on the final bit for
// both parities) (PERF-08, PERF-11, ANOM-14).
func fastDoublingModUint64(ctx context.Context, n, mod uint64) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("modular fast doubling canceled before start: %w", err)
	}
	if mod == 1 || n == 0 {
		return 0, nil
	}
	if n == 1 {
		return 1, nil
	}

	twoMod := uint64(2)
	if mod == 2 {
		twoMod = 0
	}

	// After consuming the always-set MSB of n >= 2: k = 1,
	// (a, c) = (F(1), F(0)) = (1, 0), (-1)^k = -1 (signMinus = true).
	var a, c uint64 = 1, 0
	signMinus := true
	numBits := bits.Len64(n)

	for i := numBits - 2; i >= 1; i-- {
		sa := mulMod64(a, a, mod)
		sc := mulMod64(c, c, mod)
		f2km1 := addMod64(sa, sc, mod)
		twoSa := addMod64(sa, sa, mod)
		fourSa := addMod64(twoSa, twoSa, mod)
		f2kp1 := subMod64(fourSa, sc, mod)
		if signMinus {
			f2kp1 = subMod64(f2kp1, twoMod, mod)
		} else {
			f2kp1 = addMod64(f2kp1, twoMod, mod)
		}
		f2k := subMod64(f2kp1, f2km1, mod)

		if (n>>i)&1 == 1 {
			a, c = f2kp1, f2k
			signMinus = true
		} else {
			a, c = f2k, f2km1
			signMinus = false
		}
	}

	// Final bit (i == 0): only F(n) is required (1 multiplication for both parities).
	if n&1 == 0 {
		twoC := addMod64(c, c, mod)
		return mulMod64(a, addMod64(a, twoC, mod), mod), nil
	}
	twoA := addMod64(a, a, mod)
	prod := mulMod64(subMod64(twoA, c, mod), addMod64(twoA, c, mod), mod)
	if signMinus {
		return subMod64(prod, twoMod, mod), nil
	}
	return addMod64(prod, twoMod, mod), nil
}

// barrettReducer computes x mod m for any 0 <= x < 2*m^2 in O(M(k)) using
// Barrett reduction backed by bigfft.MulTo, avoiding O(k^2) multi-word
// Euclidean division for moduli above ~50,000 digits (PERF-11, ANOM-14).
//
// With k = m.BitLen() (2^(k-1) <= m < 2^k) and mu = floor(2^(2k) / m):
//   - q1 = floor(x / 2^(k-1))
//   - qhat = floor((q1 * mu) / 2^(k+1))
//
// Proof of bounds for 0 <= x < 2*m^2:
//   - qhat <= x/m, so r = x - qhat*m >= 0 always.
//   - qhat > x/m - x/2^(2k) - 2^(k-1)/m - 1 > x/m - 4, so 0 <= r < 4*m,
//     meaning at most 3 subtractions of m reduce r into [0, m).
type barrettReducer struct {
	m        *big.Int
	mu       *big.Int
	k        uint
	q1, q2   *big.Int
	qhat, qm *big.Int
}

func newBarrettReducer(m *big.Int) *barrettReducer {
	k := uint(m.BitLen())
	num := new(big.Int).Lsh(big.NewInt(1), 2*k)
	mu := new(big.Int).Quo(num, m)
	return &barrettReducer{
		m:    m,
		mu:   mu,
		k:    k,
		q1:   new(big.Int),
		q2:   new(big.Int),
		qhat: new(big.Int),
		qm:   new(big.Int),
	}
}

// mulBarrett multiplies x and y into dst (disjoint from x and y), delegating
// to bigfft.MulTo once both operands cross bigfft's internal word threshold.
func mulBarrett(dst, x, y *big.Int) (*big.Int, error) {
	minWords := bigfft.FFTThresholdWords()
	if len(x.Bits()) > minWords && len(y.Bits()) > minWords {
		warmFFTPoolsForOperandBits(avgOperandBits(x.BitLen(), y.BitLen()), 0)
		return bigfft.MulTo(dst, x, y)
	}
	return dst.Mul(x, y), nil
}

// sqrBarrett squares x into dst (disjoint from x), delegating to bigfft.SqrTo
// once x crosses bigfft's internal word threshold.
func sqrBarrett(dst, x *big.Int) (*big.Int, error) {
	if len(x.Bits()) > bigfft.FFTThresholdWords() {
		warmFFTPoolsForOperandBits(x.BitLen(), 0)
		return bigfft.SqrTo(dst, x)
	}
	return dst.Mul(x, x), nil
}

// reduce computes x mod b.m into dst (dst may alias x) for any 0 <= x < 2*m^2.
func (b *barrettReducer) reduce(dst, x *big.Int) (*big.Int, error) {
	if x.Cmp(b.m) < 0 {
		if dst != x {
			dst.Set(x)
		}
		return dst, nil
	}
	b.q1.Rsh(x, b.k-1)
	var err error
	b.q2, err = mulBarrett(b.q2, b.q1, b.mu)
	if err != nil {
		return nil, err
	}
	b.qhat.Rsh(b.q2, b.k+1)
	b.qm, err = mulBarrett(b.qm, b.qhat, b.m)
	if err != nil {
		return nil, err
	}
	dst.Sub(x, b.qm)
	for dst.Cmp(b.m) >= 0 {
		dst.Sub(dst, b.m)
	}
	return dst, nil
}

// reduceModSmallRange normalizes a bounded linear combination v in [-2*m, 5*m)
// into [0, m) using conditional Add/Sub without Euclidean division (PERF-08,
// PERF-11, ANOM-14).
func reduceModSmallRange(v, m *big.Int) {
	for v.Sign() < 0 {
		v.Add(v, m)
	}
	for v.Cmp(m) >= 0 {
		v.Sub(v, m)
	}
}

// takahashiCombineModBig combines sa = a² mod m and sc = c² mod m into the
// next (a, c) pair for Takahashi's modular 2-squaring recurrence using O(log m)
// linear operations (no Euclidean division) (PERF-08).
func takahashiCombineModBig(a, c, sa, sc, t3, m *big.Int, bitSet, signMinus bool) (nextA, nextC, nextT1, nextT2, nextT3 *big.Int) {
	// t3 = F(2k-1) = (sa + sc) mod m
	t3.Add(sa, sc)
	if t3.Cmp(m) >= 0 {
		t3.Sub(t3, m)
	}
	// sa = F(2k+1) = (4*sa - sc + 2*(-1)^k) mod m
	sa.Lsh(sa, 2)
	sa.Sub(sa, sc)
	if signMinus {
		sa.Sub(sa, bigTwo)
	} else {
		sa.Add(sa, bigTwo)
	}
	reduceModSmallRange(sa, m)
	// sc = F(2k) = (F(2k+1) - F(2k-1)) mod m
	sc.Sub(sa, t3)
	if sc.Sign() < 0 {
		sc.Add(sc, m)
	}
	if bitSet {
		return sa, sc, a, c, t3
	}
	return sc, t3, sa, a, c
}

// FastDoublingMod computes F(n) mod m using the fast doubling algorithm.
// Memory usage is O(log(m)) regardless of n, making it suitable for
// computing the last K digits of F(n) for arbitrarily large n.
//
// Execution tiers (PERF-08, PERF-11, ANOM-14):
//   - m <= math.MaxUint64 (covers all 10^K for K <= 19): pure uint64 registers
//     with Takahashi 2-squaring and zero intermediate heap allocations.
//   - 2^64 <= m <= 2^166096: big.Int Takahashi 2-squaring with O(log m)
//     conditional Add/Sub normalization, pointer swaps, and 1-mul final bit.
//   - m > 2^166096 (~50,000 decimal digits): Takahashi 2-squaring with Barrett
//     modular reduction backed by bigfft.MulTo/SqrTo.
func FastDoublingMod(ctx context.Context, n uint64, m *big.Int) (*big.Int, error) {
	return fastDoublingMod(ctx, n, m, defaultBarrettBitThreshold)
}

func fastDoublingMod(ctx context.Context, n uint64, m *big.Int, barrettBitThreshold int) (*big.Int, error) {
	if m == nil || m.Sign() <= 0 {
		return nil, fmt.Errorf("modulus must be positive")
	}

	if n == 0 {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("modular fast doubling canceled before start: %w", err)
		}
		return new(big.Int), nil
	}

	// Fast 0-alloc uint64 path for all positive uint64 moduli (m.BitLen() <= 64,
	// including every 10^K with 1 <= K <= 19) unless a test explicitly forces
	// Barrett below 64 bits (PERF-08).
	if m.BitLen() <= 64 && (barrettBitThreshold <= 0 || m.BitLen() <= barrettBitThreshold) {
		res, err := fastDoublingModUint64(ctx, n, m.Uint64())
		if err != nil {
			return nil, err
		}
		return new(big.Int).SetUint64(res), nil
	}

	if barrettBitThreshold > 0 && m.BitLen() > barrettBitThreshold {
		return fastDoublingModBarrett(ctx, n, m)
	}
	return fastDoublingModBigInt(ctx, n, m)
}

// fastDoublingModBigInt executes modular Takahashi 2-squaring with O(log m)
// conditional Add/Sub linear normalization, pointer swaps, and 1-multiply
// final-bit specialization for both parities (PERF-08, PERF-11, ANOM-14).
func fastDoublingModBigInt(ctx context.Context, n uint64, m *big.Int) (*big.Int, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("modular fast doubling canceled before start: %w", err)
	}
	if m.Cmp(bigOne) == 0 {
		return new(big.Int), nil
	}
	if n == 1 {
		return big.NewInt(1), nil
	}

	a := big.NewInt(1)
	c := new(big.Int)
	t1 := new(big.Int)
	t2 := new(big.Int)
	t3 := new(big.Int)
	signMinus := true

	numBits := bits.Len64(n)
	for i := numBits - 2; i >= 1; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("modular fast doubling canceled at bit %d/%d: %w", numBits-1-i, numBits, err)
		}

		// 2 squarings only: sa = a² mod m, sc = c² mod m.
		t1.Mul(a, a)
		t1.Mod(t1, m)
		t2.Mul(c, c)
		t2.Mod(t2, m)

		bitSet := (n>>i)&1 == 1
		a, c, t1, t2, t3 = takahashiCombineModBig(a, c, t1, t2, t3, m, bitSet, signMinus)
		signMinus = bitSet
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("modular fast doubling canceled before final bit: %w", err)
	}
	// Final bit (i == 0): 1 multiplication for both parities.
	if n&1 == 0 {
		t1.Lsh(c, 1)
		t1.Add(t1, a)
		reduceModSmallRange(t1, m)
		t1.Mul(a, t1)
		t1.Mod(t1, m)
		return t1, nil
	}
	t1.Lsh(a, 1)
	t2.Sub(t1, c)
	reduceModSmallRange(t2, m)
	t1.Add(t1, c)
	reduceModSmallRange(t1, m)
	t3.Mul(t2, t1)
	t3.Mod(t3, m)
	if signMinus {
		t3.Sub(t3, bigTwo)
	} else {
		t3.Add(t3, bigTwo)
	}
	reduceModSmallRange(t3, m)
	return t3, nil
}

// fastDoublingModBarrett executes modular Takahashi 2-squaring using Barrett
// reduction and bigfft.MulTo/SqrTo for huge moduli (PERF-08, PERF-11, ANOM-14).
func fastDoublingModBarrett(ctx context.Context, n uint64, m *big.Int) (*big.Int, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("modular fast doubling canceled before Barrett precompute: %w", err)
	}
	if m.Cmp(bigOne) == 0 {
		return new(big.Int), nil
	}
	if n == 1 {
		return big.NewInt(1), nil
	}

	br := newBarrettReducer(m)
	a := big.NewInt(1)
	c := new(big.Int)
	t1 := new(big.Int)
	t2 := new(big.Int)
	t3 := new(big.Int)
	prod := new(big.Int)
	signMinus := true

	numBits := bits.Len64(n)
	for i := numBits - 2; i >= 1; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("modular fast doubling canceled at bit %d/%d: %w", numBits-1-i, numBits, err)
		}

		var err error
		prod, err = sqrBarrett(prod, a)
		if err != nil {
			return nil, err
		}
		t1, err = br.reduce(t1, prod)
		if err != nil {
			return nil, err
		}

		prod, err = sqrBarrett(prod, c)
		if err != nil {
			return nil, err
		}
		t2, err = br.reduce(t2, prod)
		if err != nil {
			return nil, err
		}

		bitSet := (n>>i)&1 == 1
		a, c, t1, t2, t3 = takahashiCombineModBig(a, c, t1, t2, t3, m, bitSet, signMinus)
		signMinus = bitSet
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("modular fast doubling canceled before final bit: %w", err)
	}
	return fastDoublingModBarrettFinal(br, a, c, t1, t2, t3, prod, n&1 == 1, signMinus)
}

func fastDoublingModBarrettFinal(br *barrettReducer, a, c, t1, t2, t3, prod *big.Int, nOdd, signMinus bool) (*big.Int, error) {
	if !nOdd {
		t1.Lsh(c, 1)
		t1.Add(t1, a)
		reduceModSmallRange(t1, br.m)
		var err error
		prod, err = mulBarrett(prod, a, t1)
		if err != nil {
			return nil, err
		}
		return br.reduce(t1, prod)
	}
	t1.Lsh(a, 1)
	t2.Sub(t1, c)
	reduceModSmallRange(t2, br.m)
	t1.Add(t1, c)
	reduceModSmallRange(t1, br.m)
	var err error
	prod, err = mulBarrett(prod, t2, t1)
	if err != nil {
		return nil, err
	}
	t3, err = br.reduce(t3, prod)
	if err != nil {
		return nil, err
	}
	if signMinus {
		t3.Sub(t3, bigTwo)
	} else {
		t3.Add(t3, bigTwo)
	}
	reduceModSmallRange(t3, br.m)
	return t3, nil
}

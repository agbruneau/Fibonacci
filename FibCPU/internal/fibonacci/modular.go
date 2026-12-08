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

// addMod64 returns (a + b) % mod for 0 <= a, b < mod < 2^63 without overflow.
func addMod64(a, b, mod uint64) uint64 {
	s := a + b
	if s >= mod {
		s -= mod
	}
	return s
}

// twoSubMod64 returns (2*fk1 - fk) % mod in [0, mod) for 0 <= fk, fk1 < mod < 2^63.
func twoSubMod64(fk1, fk, mod uint64) uint64 {
	twoFk1 := fk1 << 1
	if twoFk1 >= mod {
		twoFk1 -= mod
	}
	if twoFk1 >= fk {
		return twoFk1 - fk
	}
	return twoFk1 + mod - fk
}

// fastDoublingModUint64 computes F(n) mod mod in pure uint64 registers with
// zero heap allocations for any modulus satisfying 1 <= mod < 2^63 (covering
// all 10^K with 1 <= K <= 18 as well as all positive int64 moduli). Keeping
// mod < 2^63 ensures 2*fk1, sq0+sq1, and c+d stay strictly below 2^64 without
// carry handling (PERF-11, ANOM-14).
func fastDoublingModUint64(ctx context.Context, n, mod uint64) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("modular fast doubling canceled before start: %w", err)
	}
	if mod == 1 || n == 0 {
		return 0, nil
	}

	var fk, fk1 uint64 = 0, 1
	numBits := bits.Len64(n)

	for i := numBits - 1; i >= 1; i-- {
		// F(2k) = F(k) * (2*F(k+1) - F(k)) mod mod
		c := mulMod64(fk, twoSubMod64(fk1, fk, mod), mod)
		// F(2k+1) = F(k+1)^2 + F(k)^2 mod mod
		d := addMod64(mulMod64(fk, fk, mod), mulMod64(fk1, fk1, mod), mod)

		if (n>>i)&1 == 1 {
			fk, fk1 = d, addMod64(c, d, mod)
		} else {
			fk, fk1 = c, d
		}
	}

	// Final bit (i == 0): only F(n) is required.
	if n&1 == 0 {
		return mulMod64(fk, twoSubMod64(fk1, fk, mod), mod), nil
	}
	return addMod64(mulMod64(fk, fk, mod), mulMod64(fk1, fk1, mod), mod), nil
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

// reduceModLinear normalizes a linear combination v in (-m, 2m) into [0, m)
// using at most one conditional Add or Sub instead of Euclidean division
// (PERF-11, ANOM-14).
func reduceModLinear(v, m *big.Int) {
	if v.Sign() < 0 {
		v.Add(v, m)
	} else if v.Cmp(m) >= 0 {
		v.Sub(v, m)
	}
}

// FastDoublingMod computes F(n) mod m using the fast doubling algorithm.
// Memory usage is O(log(m)) regardless of n, making it suitable for
// computing the last K digits of F(n) for arbitrarily large n.
//
// Execution tiers (PERF-11, ANOM-14):
//   - m < 2^63 (covers all 10^K for K <= 18): pure uint64 registers with zero
//     intermediate heap allocations.
//   - 2^63 <= m <= 2^166096: big.Int doubling with O(log m) conditional
//     Add/Sub for linear combinations, pointer swaps (no Set copies), and
//     final-bit specialization.
//   - m > 2^166096 (~50,000 decimal digits): Barrett modular reduction backed
//     by bigfft.MulTo/SqrTo for O(M(K) log n) scaling instead of O(K^2).
//
// Uses the identities:
//
//	F(2k)   = F(k) * (2*F(k+1) - F(k))  mod m
//	F(2k+1) = F(k+1)² + F(k)²            mod m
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

	// Fast 0-alloc uint64 path for all positive moduli strictly below 2^63
	// (including every 10^K with 1 <= K <= 18) unless a test explicitly forces
	// Barrett below 63 bits.
	if m.BitLen() <= 63 && (barrettBitThreshold <= 0 || m.BitLen() <= barrettBitThreshold) {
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

// fastDoublingModBigInt executes modular fast doubling with O(log m)
// conditional Add/Sub linear normalization, pointer swaps, and final-bit
// specialization (PERF-11, ANOM-14). Caller guarantees n > 0 and m > 1.
func fastDoublingModBigInt(ctx context.Context, n uint64, m *big.Int) (*big.Int, error) {
	fk := new(big.Int)
	fk1 := big.NewInt(1)
	t1 := new(big.Int)
	t2 := new(big.Int)
	t3 := new(big.Int)

	numBits := bits.Len64(n)
	for i := numBits - 1; i >= 1; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("modular fast doubling canceled at bit %d/%d: %w", numBits-1-i, numBits, err)
		}

		// F(2k) = F(k) * (2*F(k+1) - F(k)) mod m
		t1.Lsh(fk1, 1)
		t1.Sub(t1, fk)
		reduceModLinear(t1, m)
		t1.Mul(t1, fk)
		t1.Mod(t1, m)

		// F(2k+1) = F(k+1)² + F(k)² mod m
		t2.Mul(fk1, fk1)
		t3.Mul(fk, fk)
		t2.Add(t2, t3)
		t2.Mod(t2, m)

		// Rotate pointers instead of copying via Set().
		fk, fk1, t1, t2 = t1, t2, fk, fk1

		if (n>>i)&1 == 1 {
			t1.Add(fk, fk1)
			if t1.Cmp(m) >= 0 {
				t1.Sub(t1, m)
			}
			fk, fk1, t1 = fk1, t1, fk
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("modular fast doubling canceled before final bit: %w", err)
	}
	if n&1 == 0 {
		t1.Lsh(fk1, 1)
		t1.Sub(t1, fk)
		reduceModLinear(t1, m)
		t1.Mul(t1, fk)
		t1.Mod(t1, m)
		return t1, nil
	}
	t2.Mul(fk1, fk1)
	t3.Mul(fk, fk)
	t2.Add(t2, t3)
	t2.Mod(t2, m)
	return t2, nil
}

// fastDoublingModBarrett executes modular fast doubling using Barrett
// reduction and bigfft.MulTo/SqrTo for huge moduli (PERF-11, ANOM-14).
// Caller guarantees n > 0 and m > 1.
func fastDoublingModBarrett(ctx context.Context, n uint64, m *big.Int) (*big.Int, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("modular fast doubling canceled before Barrett precompute: %w", err)
	}

	br := newBarrettReducer(m)
	fk := new(big.Int)
	fk1 := big.NewInt(1)
	t1 := new(big.Int)
	t2 := new(big.Int)
	t3 := new(big.Int)
	prod := new(big.Int)

	numBits := bits.Len64(n)
	for i := numBits - 1; i >= 1; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("modular fast doubling canceled at bit %d/%d: %w", numBits-1-i, numBits, err)
		}

		// F(2k) = F(k) * (2*F(k+1) - F(k)) mod m
		t1.Lsh(fk1, 1)
		t1.Sub(t1, fk)
		reduceModLinear(t1, m)
		var err error
		prod, err = mulBarrett(prod, t1, fk)
		if err != nil {
			return nil, err
		}
		t1, err = br.reduce(t1, prod)
		if err != nil {
			return nil, err
		}

		// F(2k+1) = F(k+1)² + F(k)² mod m
		t2, err = sqrBarrett(t2, fk1)
		if err != nil {
			return nil, err
		}
		t3, err = sqrBarrett(t3, fk)
		if err != nil {
			return nil, err
		}
		t2.Add(t2, t3)
		t2, err = br.reduce(t2, t2)
		if err != nil {
			return nil, err
		}

		fk, fk1, t1, t2 = t1, t2, fk, fk1

		if (n>>i)&1 == 1 {
			t1.Add(fk, fk1)
			if t1.Cmp(m) >= 0 {
				t1.Sub(t1, m)
			}
			fk, fk1, t1 = fk1, t1, fk
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("modular fast doubling canceled before final bit: %w", err)
	}
	return fastDoublingModBarrettFinal(br, fk, fk1, t1, t2, t3, prod, n&1 == 1)
}

func fastDoublingModBarrettFinal(br *barrettReducer, fk, fk1, t1, t2, t3, prod *big.Int, nOdd bool) (*big.Int, error) {
	if !nOdd {
		t1.Lsh(fk1, 1)
		t1.Sub(t1, fk)
		reduceModLinear(t1, br.m)
		var err error
		prod, err = mulBarrett(prod, t1, fk)
		if err != nil {
			return nil, err
		}
		return br.reduce(t1, prod)
	}
	var err error
	t2, err = sqrBarrett(t2, fk1)
	if err != nil {
		return nil, err
	}
	t3, err = sqrBarrett(t3, fk)
	if err != nil {
		return nil, err
	}
	t2.Add(t2, t3)
	return br.reduce(t2, t2)
}

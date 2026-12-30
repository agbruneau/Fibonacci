package cert

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"slices"
)

const (
	// MaxSupportedIndex is the maximum Fibonacci/Lucas index supported by the oracle (2.5 * 10^18).
	MaxSupportedIndex uint64 = 2_500_000_000_000_000_000

	// MinChallengePrimes is the strict lower bound on interactive 63-bit challenge primes.
	MinChallengePrimes = 16
	// MaxChallengePrimes is the strict upper bound on interactive 63-bit challenge primes.
	MaxChallengePrimes = 32
	// DefaultChallengePrimes is the default count of interactive 63-bit challenge primes.
	DefaultChallengePrimes = 16

	// MinChallengePrime is the inclusive lower bound (2^62) of challenge primes.
	MinChallengePrime uint64 = 1 << 62
	// MaxChallengePrimeExclusive is the exclusive upper bound (2^63) of challenge primes.
	MaxChallengePrimeExclusive uint64 = 1 << 63

	// StepWitnessPrimeM1 is the primary step-witness prime (2^63 - 25).
	StepWitnessPrimeM1 uint64 = (1 << 63) - 25
	// StepWitnessPrimeM2 is the secondary step-witness prime (2^62 - 57).
	StepWitnessPrimeM2 uint64 = (1 << 62) - 57

	log2PhiHi          uint64 = 0xb1b9d68a8e53425d
	log2PhiLo          uint64 = 0xe48fc7426f0c4428
	fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a
)

var (
	sinclair7Bases = [7]uint64{2, 325, 9375, 28178, 450775, 9780504, 1795265022}

	// ForbiddenPrimes lists the 42 fixed NTT and witness primes excluded from interactive challenges.
	ForbiddenPrimes = [42]uint64{
		18446744069414584321,
		18446744056529682433,
		2305843009213693951,
		6597069766657,
		39582418599937,
		46179488366593,
		50577534877697,
		79164837199873,
		96757023244289,
		171523813933057,
		215504279044097,
		217703302299649,
		255086697644033,
		263882790666241,
		310062279032833,
		321057395310593,
		340848604610561,
		409018325532673,
		420013441810433,
		435406604599297,
		448600744132609,
		474989023199233,
		505775348776961,
		560750930165761,
		600333348765697,
		659706976665601,
		699289395265537,
		815837627809793,
		837827860365313,
		864216139431937,
		868614185943041,
		910395627798529,
		1013749720809473,
		1022545813831681,
		1086317488242689,
		1108307720798209,
		18446742974197923841,
		18446743038622433281,
		1000000007,
		StepWitnessPrimeM1,
		StepWitnessPrimeM2,
		18446744073709551557,
	}
)

// ExactBitlen computes the exact bit length of F(n) for all n in [0, MaxSupportedIndex]
// using 128-bit fixed-point arithmetic (zero float64).
func ExactBitlen(n uint64) uint64 {
	switch n {
	case 0:
		return 0
	case 1, 2:
		return 1
	case 3:
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, q0 := bits.Mul64(n, log2PhiLo)
	w1, c1 := bits.Add64(p1, q1, 0)
	w2 := p2 + c1
	_, b0 := bits.Sub64(q0, fracHalfLog2FiveLo, 0)
	_, b1 := bits.Sub64(w1, fracHalfLog2FiveHi, b0)
	return w2 - b1
}

// ExactBitlenLucas computes the exact bit length of L(n) for all n in
// [0, MaxSupportedIndex] using 128-bit fixed-point arithmetic (zero float64).
// L(0) = 2 (bitlen 2); for all n >= 1 in range, bitlen(L(n)) = floor(n*log2(phi)) + 1.
func ExactBitlenLucas(n uint64) uint64 {
	if n == 0 {
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, _ := bits.Mul64(n, log2PhiLo)
	_, c1 := bits.Add64(p1, q1, 0)
	return p2 + c1 + 1
}

// IsPrime64 deterministically tests primality for any 64-bit unsigned integer
// using a small-prime pre-sieve and the 7-base Sinclair Miller-Rabin set
// backed by full 64-bit Montgomery multiplication.
func IsPrime64(n uint64) bool {
	if n < 2 {
		return false
	}
	if smallPrime, decided := checkSmallPrimes(n); decided {
		return smallPrime
	}
	if n < 59*59 {
		return true
	}

	s := bits.TrailingZeros64(n - 1)
	d := (n - 1) >> (uint(s) & 0x3f)
	m := newMont64Base(n)
	negOneMont := n - m.r1
	base2Mont := addMod64(m.r1, m.r1, n)
	if !passesMillerRabinBaseMont(m, base2Mont, d, s, negOneMont) {
		return false
	}
	_, m.r2 = bits.Div64(m.r1, 0, n)
	for _, a := range sinclair7Bases[1:] {
		base := a
		if base >= n {
			base %= n
			if base == 0 {
				continue
			}
		}
		if !passesMillerRabinBaseMont(m, m.mul(base, m.r2), d, s, negOneMont) {
			return false
		}
	}
	return true
}

func checkSmallPrimes(n uint64) (isPrime, decided bool) {
	if n&1 == 0 {
		return n == 2, true
	}
	if n <= 53 {
		switch n {
		case 3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53:
			return true, true
		default:
			return false, true
		}
	}
	if dividesSmallPrimeLo(n) || dividesSmallPrimeHi(n) {
		return false, true
	}
	return false, false
}

func dividesSmallPrimeLo(n uint64) bool {
	return n%3 == 0 || n%5 == 0 || n%7 == 0 || n%11 == 0 ||
		n%13 == 0 || n%17 == 0 || n%19 == 0 || n%23 == 0
}

func dividesSmallPrimeHi(n uint64) bool {
	return n%29 == 0 || n%31 == 0 || n%37 == 0 || n%41 == 0 ||
		n%43 == 0 || n%47 == 0 || n%53 == 0
}

func passesMillerRabinBaseMont(m mont64, baseMont, d uint64, s int, negOneMont uint64) bool {
	x := m.pow(baseMont, d)
	if x == m.r1 || x == negOneMont {
		return true
	}
	for range s - 1 {
		x = m.mul(x, x)
		if x == negOneMont {
			return true
		}
	}
	return false
}

// IsForbiddenPrime reports whether p belongs to the 42 fixed NTT/witness forbidden primes.
func IsForbiddenPrime(p uint64) bool {
	return slices.Contains(ForbiddenPrimes[:], p)
}

// ValidateChallengePrime reports whether p is a valid 63-bit prime in [2^62, 2^63) outside ForbiddenPrimes.
func ValidateChallengePrime(p uint64) bool {
	if p < MinChallengePrime || p >= MaxChallengePrimeExclusive {
		return false
	}
	if IsForbiddenPrime(p) {
		return false
	}
	return IsPrime64(p)
}

// DrawChallengePrimes samples count distinct 63-bit challenge primes from crypto/rand.Reader.
func DrawChallengePrimes(count int) ([]uint64, error) {
	return DrawChallengePrimesFrom(rand.Reader, count)
}

// DrawChallengePrimesFrom samples count distinct 63-bit challenge primes in
// [2^62, 2^63) outside ForbiddenPrimes from rng.
func DrawChallengePrimesFrom(rng io.Reader, count int) ([]uint64, error) {
	if rng == nil {
		return nil, errors.New("cert: nil random reader")
	}
	if count < MinChallengePrimes || count > MaxChallengePrimes {
		return nil, fmt.Errorf("cert: challenge prime count %d not in [%d,%d]", count, MinChallengePrimes, MaxChallengePrimes)
	}

	primes := make([]uint64, 0, count)
	var buf [512]byte
	for len(primes) < count {
		if _, err := io.ReadFull(rng, buf[:]); err != nil {
			return nil, fmt.Errorf("cert: read random bytes: %w", err)
		}
		for off := 0; off < len(buf) && len(primes) < count; off += 8 {
			v := binary.LittleEndian.Uint64(buf[off : off+8])
			cand := (v & ((uint64(1) << 62) - 1)) | MinChallengePrime | 1
			if ValidateChallengePrime(cand) && !slices.Contains(primes, cand) {
				primes = append(primes, cand)
			}
		}
	}
	return primes, nil
}

// FastDoublingModUint64 computes (F(n) mod mod, F(n+1) mod mod) without overflow
// for any uint64 modulus, using 64-bit Montgomery multiplication for odd moduli.
func FastDoublingModUint64(n, mod uint64) (fn, fn1 uint64) {
	if mod <= 1 {
		return 0, 0
	}
	if mod&1 == 1 {
		return fastDoublingModOddMont(n, mod)
	}
	a, b := uint64(0), uint64(1)
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		twoB := addMod64(b, b, mod)
		twoBMinusA := subMod64(twoB, a, mod)
		c := mulMod64(a, twoBMinusA, mod)
		d := addMod64(mulMod64(a, a, mod), mulMod64(b, b, mod), mod)
		if (n>>(uint(i)&0x3f))&1 != 0 {
			a = d
			b = addMod64(c, d, mod)
		} else {
			a = c
			b = d
		}
	}
	return a, b
}

func fastDoublingModOddMont(n, mod uint64) (fn, fn1 uint64) {
	m := newMont64Base(mod)
	a := uint64(0)
	b := m.r1
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		twoB := addMod64(b, b, mod)
		twoBMinusA := subMod64(twoB, a, mod)
		c := m.mul(a, twoBMinusA)
		d := addMod64(m.mul(a, a), m.mul(b, b), mod)
		if (n>>(uint(i)&0x3f))&1 != 0 {
			a = d
			b = addMod64(c, d, mod)
		} else {
			a = c
			b = d
		}
	}
	return m.mul(a, 1), m.mul(b, 1)
}

// FastDoublingLucasModUint64 computes L(n) mod mod without overflow using
// L(n) = 2*F(n+1) - F(n) (mod mod).
func FastDoublingLucasModUint64(n, mod uint64) uint64 {
	if mod <= 1 {
		return 0
	}
	fn, fn1 := FastDoublingModUint64(n, mod)
	return subMod64(addMod64(fn1, fn1, mod), fn, mod)
}

// FastDoublingMod2Pow64W computes F(n) mod 2^(64*words) as a little-endian
// slice of uint64 limbs.
func FastDoublingMod2Pow64W(n uint64, words int) []uint64 {
	return fastDoublingMod2Pow64W(n, words, false)
}

// FastDoublingLucasMod2Pow64W computes L(n) mod 2^(64*words) as a little-endian
// slice of uint64 limbs using L(n) = 2*F(n+1) - F(n) mod 2^(64*words).
func FastDoublingLucasMod2Pow64W(n uint64, words int) []uint64 {
	return fastDoublingMod2Pow64W(n, words, true)
}

func fastDoublingMod2Pow64W(n uint64, words int, lucas bool) []uint64 {
	if words <= 0 {
		return []uint64{}
	}
	const stackWordCap = 8
	var stackBuf [6 * stackWordCap]uint64
	var work []uint64
	if words <= stackWordCap {
		work = stackBuf[:6*words]
	} else {
		work = make([]uint64, 6*words)
	}
	a := work[0*words : 1*words]
	b := work[1*words : 2*words]
	c := work[2*words : 3*words]
	d := work[3*words : 4*words]
	t1 := work[4*words : 5*words]
	t2 := work[5*words : 6*words]
	b[0] = 1

	for i := bits.Len64(n) - 1; i >= 0; i-- {
		addModW(t1, b, b)
		subModW(t1, t1, a)
		mulModW(c, a, t1)
		mulModW(t1, a, a)
		mulModW(t2, b, b)
		addModW(d, t1, t2)
		if (n>>(uint(i)&0x3f))&1 != 0 {
			addModW(t1, c, d)
			a, d = d, a
			b, t1 = t1, b
		} else {
			a, c = c, a
			b, d = d, b
		}
	}
	out := make([]uint64, words)
	if lucas {
		addModW(t1, b, b)
		subModW(out, t1, a)
		return out
	}
	copy(out, a)
	return out
}

// CheckCassiniModM1 verifies Cassini's identity modulo StepWitnessPrimeM1:
// F(n+1)^2 - F(n+1)*F(n) - F(n)^2 == (-1)^n (mod M1).
func CheckCassiniModM1(n, fnModM1, fn1ModM1 uint64) bool {
	p := StepWitnessPrimeM1
	a := fnModM1 % p
	b := fn1ModM1 % p
	b2 := mulMod64(b, b, p)
	ab := mulMod64(a, b, p)
	a2 := mulMod64(a, a, p)
	lhs := subMod64(subMod64(b2, ab, p), a2, p)
	want := uint64(1)
	if n&1 != 0 {
		want = p - 1
	}
	return lhs == want
}

// CheckPellIdentityMod verifies the Lucas-Fibonacci Pell identity modulo p:
// L(n)^2 - 5*F(n)^2 == 4*(-1)^n (mod p).
func CheckPellIdentityMod(n, fnModP, lnModP, p uint64) bool {
	if p < 2 {
		return false
	}
	f := fnModP % p
	l := lnModP % p
	l2 := mulMod64(l, l, p)
	f2 := mulMod64(f, f, p)
	fiveF2 := mulMod64(5%p, f2, p)
	lhs := subMod64(l2, fiveF2, p)
	four := uint64(4) % p
	want := four
	if n&1 != 0 && four != 0 {
		want = p - four
	}
	return lhs == want
}

func mulMod64(a, b, mod uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, mod)
	return rem
}

func addMod64(a, b, mod uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 || sum >= mod {
		sum -= mod
	}
	return sum
}

func subMod64(a, b, mod uint64) uint64 {
	if a >= b {
		return a - b
	}
	return mod - (b - a)
}

type mont64 struct {
	p    uint64
	nInv uint64
	r1   uint64
	r2   uint64
}

func newMont64Base(p uint64) mont64 {
	inv := p
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	_, r1 := bits.Div64(1, 0, p)
	return mont64{p: p, nInv: -inv, r1: r1}
}

func (m mont64) mul(a, b uint64) uint64 {
	tHi, tLo := bits.Mul64(a, b)
	q := tLo * m.nInv
	mpHi, mpLo := bits.Mul64(q, m.p)
	_, c := bits.Add64(tLo, mpLo, 0)
	u, carry := bits.Add64(tHi, mpHi, c)
	if carry != 0 || u >= m.p {
		u -= m.p
	}
	return u
}

func (m mont64) pow(baseMont, exp uint64) uint64 {
	res := m.r1
	cur := baseMont
	for exp > 0 {
		if exp&1 != 0 {
			res = m.mul(res, cur)
		}
		cur = m.mul(cur, cur)
		exp >>= 1
	}
	return res
}

func addModW(dst, x, y []uint64) {
	var carry uint64
	for i := range dst {
		dst[i], carry = bits.Add64(x[i], y[i], carry)
	}
}

func subModW(dst, x, y []uint64) {
	var borrow uint64
	for i := range dst {
		dst[i], borrow = bits.Sub64(x[i], y[i], borrow)
	}
}

func mulModW(dst, x, y []uint64) {
	clear(dst)
	w := len(dst)
	if w == 0 {
		return
	}
	_ = x[w-1]
	_ = y[w-1]
	_ = dst[w-1]
	for i := range w {
		xi := x[i]
		if xi == 0 {
			continue
		}
		var carry uint64
		for j := 0; i+j < w; j++ {
			hi, lo := bits.Mul64(xi, y[j])
			s1, c1 := bits.Add64(dst[i+j], lo, 0)
			s2, c2 := bits.Add64(s1, carry, 0)
			dst[i+j] = s2
			carry = hi + c1 + c2
		}
	}
}

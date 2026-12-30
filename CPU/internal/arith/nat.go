package arith

import (
	"math"
	"math/bits"
)

const (
	// ThresholdDisabled disables a configurable threshold when passed in EngineConfig
	// or MulOpts.
	ThresholdDisabled = -1

	// DefaultFFTThresholdBits is the default operand bit-length above which Tier 2
	// Fermat FFT is selected.
	DefaultFFTThresholdBits = 220_000

	// DefaultFermatRecLimbs is the default Fermat residue limb count above which
	// negacyclic recursive FFT is used.
	DefaultFermatRecLimbs = 704

	// DefaultNTTThresholdLimbs is the default combined operand limb count above
	// which Tier 3 3-prime NTT is selected (192M limbs = 1536 MiB).
	DefaultNTTThresholdLimbs = 192 << 20

	// DefaultNTTPlanCacheBytes is the default byte cap for the Engine-scoped NTT
	// plan LRU cache (64 MiB).
	DefaultNTTPlanCacheBytes = 64 << 20

	limbBits      = 64
	maxAllocLimbs = math.MaxInt / 8
)

// Nat represents an arbitrary-precision unsigned integer as little-endian
// 64-bit limbs. Canonical zero has len(x) == 0.
type Nat []uint64

// Trim returns x shortened to exclude leading zero limbs while preserving cap(x).
func Trim(x Nat) Nat {
	n := len(x)
	for n > 0 && x[n-1] == 0 {
		n--
	}
	return x[:n]
}

// IsZero reports whether x represents zero.
func (x Nat) IsZero() bool {
	return len(Trim(x)) == 0
}

// BitLen returns the minimum number of bits required to represent x.
func (x Nat) BitLen() int {
	tx := Trim(x)
	if len(tx) == 0 {
		return 0
	}
	top := len(tx) - 1
	return top*limbBits + bits.Len64(tx[top])
}

// Cmp compares x and y, returning -1 if x < y, 0 if x == y, and +1 if x > y.
func (x Nat) Cmp(y Nat) int {
	tx := Trim(x)
	ty := Trim(y)
	if len(tx) != len(ty) {
		if len(tx) < len(ty) {
			return -1
		}
		return 1
	}
	for i := len(tx) - 1; i >= 0; i-- {
		if tx[i] != ty[i] {
			if tx[i] < ty[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Clone returns an independent canonical copy of x, or nil if x is zero.
func (x Nat) Clone() Nat {
	tx := Trim(x)
	if len(tx) == 0 {
		return nil
	}
	out := make(Nat, len(tx))
	copy(out, tx)
	return out
}

func aliases(a, b Nat) bool {
	return cap(a) > 0 && cap(b) > 0 && &a[:cap(a)][cap(a)-1] == &b[:cap(b)][cap(b)-1]
}

func ensureCap(dst Nat, n int) Nat {
	if n <= 0 {
		return dst[:0]
	}
	if cap(dst) >= n {
		return dst[:n]
	}
	return make(Nat, n)
}

// Add computes dst = x + y, reusing dst if it has sufficient capacity.
func Add(dst, x, y Nat) Nat {
	x = Trim(x)
	y = Trim(y)
	if len(x) < len(y) {
		x, y = y, x
	}
	if len(x) == 0 {
		return dst[:0]
	}
	if len(y) == 0 {
		z := ensureCap(dst, len(x))
		copy(z, x)
		return Trim(z)
	}
	z := ensureCap(dst, len(x)+1)
	c := addVV(z[:len(y)], x[:len(y)], y)
	if len(x) > len(y) {
		c = addVW(z[len(y):len(x)], x[len(y):], c)
	}
	z[len(x)] = c
	return Trim(z)
}

// Sub computes dst = x - y and panics if x < y.
func Sub(dst, x, y Nat) Nat {
	x = Trim(x)
	y = Trim(y)
	if len(x) < len(y) {
		panic("arith: subtraction underflow")
	}
	if len(x) == 0 {
		return dst[:0]
	}
	if len(y) == 0 {
		z := ensureCap(dst, len(x))
		copy(z, x)
		return Trim(z)
	}
	z := ensureCap(dst, len(x))
	b := subVV(z[:len(y)], x[:len(y)], y)
	if len(x) > len(y) {
		b = subVW(z[len(y):], x[len(y):], b)
	}
	if b != 0 {
		panic("arith: subtraction underflow")
	}
	return Trim(z)
}

// SubAbs computes dst = |x - y| and reports whether x < y.
func SubAbs(dst, x, y Nat) (Nat, bool) {
	x = Trim(x)
	y = Trim(y)
	cmp := x.Cmp(y)
	if cmp == 0 {
		return dst[:0], false
	}
	if cmp < 0 {
		return Sub(dst, y, x), true
	}
	return Sub(dst, x, y), false
}

// AddUint64 computes dst = x + y.
func AddUint64(dst, x Nat, y uint64) Nat {
	x = Trim(x)
	if y == 0 {
		if len(x) == 0 {
			return dst[:0]
		}
		z := ensureCap(dst, len(x))
		copy(z, x)
		return z
	}
	if len(x) == 0 {
		z := ensureCap(dst, 1)
		z[0] = y
		return z
	}
	z := ensureCap(dst, len(x)+1)
	z[len(x)] = addVW(z[:len(x)], x, y)
	return Trim(z)
}

// SubUint64 computes dst = x - y and panics if x < y.
func SubUint64(dst, x Nat, y uint64) Nat {
	x = Trim(x)
	if y == 0 {
		if len(x) == 0 {
			return dst[:0]
		}
		z := ensureCap(dst, len(x))
		copy(z, x)
		return z
	}
	if len(x) == 0 {
		panic("arith: subtraction underflow")
	}
	z := ensureCap(dst, len(x))
	if b := subVW(z, x, y); b != 0 {
		panic("arith: subtraction underflow")
	}
	return Trim(z)
}

// Lsh computes dst = x << s. Shifts with s <= 0 copy x without shifting.
func Lsh(dst, x Nat, s int) Nat {
	x = Trim(x)
	if len(x) == 0 {
		return dst[:0]
	}
	if s <= 0 {
		z := ensureCap(dst, len(x))
		copy(z, x)
		return z
	}
	kw := s / limbBits
	kb := s % limbBits
	n := len(x) + kw
	if kb == 0 {
		z := ensureCap(dst, n)
		copy(z[kw:], x)
		clear(z[:kw])
		return Trim(z)
	}
	z := ensureCap(dst, n+1)
	z[n] = shlVU(z[kw:n], x, kb)
	clear(z[:kw])
	return Trim(z)
}

// Rsh computes dst = x >> s. Shifts with s <= 0 copy x without shifting.
func Rsh(dst, x Nat, s int) Nat {
	x = Trim(x)
	if len(x) == 0 {
		return dst[:0]
	}
	if s <= 0 {
		z := ensureCap(dst, len(x))
		copy(z, x)
		return z
	}
	kw := s / limbBits
	if kw >= len(x) {
		return dst[:0]
	}
	kb := s % limbBits
	n := len(x) - kw
	z := ensureCap(dst, n)
	if kb == 0 {
		copy(z, x[kw:])
		return Trim(z)
	}
	shrVU(z, x[kw:], kb)
	return Trim(z)
}

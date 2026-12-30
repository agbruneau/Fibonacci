package fib

import "github.com/agbruneau/Fib/CPU/internal/arith"

type signedNat struct {
	neg bool
	abs arith.Nat
}

func (s *signedNat) normalizeZero() {
	s.abs = arith.Trim(s.abs)
	if len(s.abs) == 0 {
		s.neg = false
	}
}

func (s *signedNat) isZero() bool {
	return len(arith.Trim(s.abs)) == 0
}

func (s *signedNat) bitLen() int {
	return s.abs.BitLen()
}

func (s *signedNat) limbLen() int {
	return len(arith.Trim(s.abs))
}

func (s *signedNat) setZero() {
	s.neg = false
	s.abs = s.abs[:0]
}

func (s *signedNat) setUint64(v uint64) {
	s.neg = false
	if v == 0 {
		s.abs = s.abs[:0]
		return
	}
	s.abs = setNatUint64PreserveCap(s.abs, v)
}

func (s *signedNat) copyFrom(src *signedNat) {
	if src == nil || src == s {
		if src == nil {
			s.setZero()
		}
		return
	}
	trimmed := arith.Trim(src.abs)
	if len(trimmed) == 0 {
		s.setZero()
		return
	}
	s.neg = src.neg
	s.abs = resizeNatPreserveCap(s.abs, len(trimmed))
	copy(s.abs, trimmed)
}

func (s *signedNat) negate() {
	if !s.isZero() {
		s.neg = !s.neg
	} else {
		s.neg = false
	}
}

func (s *signedNat) cmp(other *signedNat) int {
	sZero := s.isZero()
	oZero := other.isZero()
	if sZero && oZero {
		return 0
	}
	if sZero {
		if other.neg {
			return 1
		}
		return -1
	}
	if oZero {
		if s.neg {
			return -1
		}
		return 1
	}
	if s.neg != other.neg {
		if s.neg {
			return -1
		}
		return 1
	}
	c := s.abs.Cmp(other.abs)
	if s.neg {
		return -c
	}
	return c
}

func (s *signedNat) addSigned(xAbs, yAbs arith.Nat, xNeg, yNeg bool) {
	if xNeg == yNeg {
		s.neg = xNeg
		s.abs = arith.Add(s.abs, xAbs, yAbs)
		s.normalizeZero()
		return
	}
	mag, lt := arith.SubAbs(s.abs, xAbs, yAbs)
	s.abs = mag
	switch {
	case len(s.abs) == 0:
		s.neg = false
	case lt:
		s.neg = yNeg
	default:
		s.neg = xNeg
	}
}

func (s *signedNat) add(x, y *signedNat) {
	if x.isZero() {
		s.copyFrom(y)
		return
	}
	if y.isZero() {
		s.copyFrom(x)
		return
	}
	s.addSigned(x.abs, y.abs, x.neg, y.neg)
}

func (s *signedNat) sub(x, y *signedNat) {
	if y.isZero() {
		s.copyFrom(x)
		return
	}
	if x.isZero() {
		s.copyFrom(y)
		s.negate()
		return
	}
	s.addSigned(x.abs, y.abs, x.neg, !y.neg)
}

func (s *signedNat) lsh(x *signedNat, shift int) {
	if x.isZero() {
		s.setZero()
		return
	}
	s.neg = x.neg
	s.abs = arith.Lsh(s.abs, x.abs, shift)
	s.normalizeZero()
}

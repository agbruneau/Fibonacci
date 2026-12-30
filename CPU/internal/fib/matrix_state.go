package fib

import "github.com/agbruneau/Fib/CPU/internal/arith"

const maxPooledMatrixLimbs = 781_250

type matrix struct {
	a, b, c, d signedNat
}

func newMatrix() *matrix {
	return &matrix{}
}

func (m *matrix) setIdentity() {
	m.a.setUint64(1)
	m.b.setZero()
	m.c.setZero()
	m.d.setUint64(1)
}

func (m *matrix) setBaseQ() {
	m.a.setUint64(1)
	m.b.setUint64(1)
	m.c.setUint64(1)
	m.d.setZero()
}

func (m *matrix) setZero() {
	m.a.setZero()
	m.b.setZero()
	m.c.setZero()
	m.d.setZero()
}

type matrixMulTask struct {
	dst          *signedNat
	a, b         *signedNat
	fftThreshold int
	err          error
}

type matrixSqrTask struct {
	dst          *signedNat
	x            *signedNat
	fftThreshold int
	err          error
}

type matrixFFTProduct struct {
	dst  *signedNat
	x, y *signedNat
	px   *arith.PolValues
	py   *arith.PolValues
	neg  bool
	use  bool
	err  error
}

type matrixState struct {
	res, p, tempMatrix         *matrix
	p1, p2, p3, p4, p5, p6, p7 signedNat
	s1, s2, s3, s4, s5, s6, s7 signedNat
	s8                         signedNat
	t1, t2, t3, t4, t5         signedNat
	mulTasks                   [8]matrixMulTask
	sqrTasks                   [3]matrixSqrTask
	fftProds                   [8]matrixFFTProduct
	fftBump                    *arith.Bump
	knownFibDet                int8
	compactNTT                 bool
	fftWarmed                  bool
}

func newMatrixState() *matrixState {
	s := &matrixState{
		res:        newMatrix(),
		p:          newMatrix(),
		tempMatrix: newMatrix(),
	}
	s.reset()
	return s
}

func (s *matrixState) reset() {
	s.knownFibDet = 0
	s.compactNTT = false
	s.fftWarmed = false
	s.res.setIdentity()
	s.p.setBaseQ()
	s.tempMatrix.setZero()
	for _, z := range [...]*signedNat{
		&s.p1, &s.p2, &s.p3, &s.p4, &s.p5, &s.p6, &s.p7,
		&s.s1, &s.s2, &s.s3, &s.s4, &s.s5, &s.s6, &s.s7, &s.s8,
		&s.t1, &s.t2, &s.t3, &s.t4, &s.t5,
	} {
		z.setZero()
	}
}

func releaseMatrixStateTo(s *matrixState, put func(any)) {
	if s == nil {
		return
	}
	s.knownFibDet = 0
	s.compactNTT = false
	s.fftWarmed = false
	if s.fftBump != nil {
		s.fftBump.Reset()
		if s.fftBump.Cap() > maxCachedArenaLimbs {
			s.fftBump.Release()
			s.fftBump = nil
		}
	}
	if matrixStateOversized(s) {
		s.fftBump.Release()
		s.fftBump = nil
		return
	}
	clear(s.mulTasks[:])
	clear(s.sqrTasks[:])
	clear(s.fftProds[:])
	if put != nil {
		put(s)
	}
}

func matrixNatOversized(z *signedNat) bool {
	if z == nil {
		return false
	}
	return z.abs.BitLen() > MaxPooledBitLen || cap(z.abs) > maxPooledMatrixLimbs
}

func matrixStateOversized(s *matrixState) bool {
	for _, m := range [...]*matrix{s.res, s.p, s.tempMatrix} {
		if matrixNatOversized(&m.a) || matrixNatOversized(&m.b) ||
			matrixNatOversized(&m.c) || matrixNatOversized(&m.d) {
			return true
		}
	}
	for _, z := range [...]*signedNat{
		&s.p1, &s.p2, &s.p3, &s.p4, &s.p5, &s.p6, &s.p7,
		&s.s1, &s.s2, &s.s3, &s.s4, &s.s5, &s.s6, &s.s7, &s.s8,
		&s.t1, &s.t2, &s.t3, &s.t4, &s.t5,
	} {
		if matrixNatOversized(z) {
			return true
		}
	}
	return false
}

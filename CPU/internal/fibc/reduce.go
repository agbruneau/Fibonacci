package fibc

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"runtime"
	"sync"
)

const parallelReduceMinLimbs = 65536

type primeModState struct {
	p             uint64
	p2            uint64
	nInv          uint64
	r1            uint64
	r2            uint64
	r3            uint64
	chunkStepFull uint64
	fastMont63    bool
}

// ReduceModPrimes computes val mod p for each modulus in primes directly over
// little-endian 64-bit limbs. For odd primes in [2^62, 2^63) it uses 2-way
// interleaved 64-bit Montgomery Horner (zero DIVQ); other moduli >= 2 fall
// back to bits.Div64.
func ReduceModPrimes(limbs, primes []uint64) ([]uint64, error) {
	states, err := preparePrimeModStates(primes)
	if err != nil {
		return nil, err
	}
	if len(states) == 0 {
		return []uint64{}, nil
	}
	limbs = trimLimbs(limbs)
	residues := make([]uint64, len(states))
	if len(limbs) == 0 {
		return residues, nil
	}

	if len(limbs) >= parallelReduceMinLimbs && len(states) > 1 {
		workers := min(len(states), runtime.GOMAXPROCS(0))
		if workers > 1 {
			reduceLimbsModPrimesParallel(limbs, states, residues, workers)
			return residues, nil
		}
	}
	for i := range states {
		residues[i] = reduceLimbsSinglePrime(limbs, &states[i])
	}
	return residues, nil
}

func reduceLimbsModPrimesParallel(limbs []uint64, states []primeModState, residues []uint64, workers int) {
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := range workers {
		go func(workerID int) {
			defer wg.Done()
			for idx := workerID; idx < len(states); idx += workers {
				residues[idx] = reduceLimbsSinglePrime(limbs, &states[idx])
			}
		}(w)
	}
	wg.Wait()
}

func reduceLimbsSinglePrime(limbs []uint64, st *primeModState) uint64 {
	if st.fastMont63 {
		return reduceLimbsMont63(limbs, st)
	}
	var acc uint64
	for i := len(limbs) - 1; i >= 0; i-- {
		_, acc = bits.Div64(acc, limbs[i], st.p)
	}
	return acc
}

func reduceLimbsMont63(limbs []uint64, st *primeModState) uint64 {
	p := st.p
	p2 := st.p2
	nInv := st.nInv
	r2 := st.r2
	r3 := st.r3

	var acc0, acc1 uint64
	i := len(limbs)
	for i >= 2 {
		w0 := reduceWordMod63(limbs[i-1], p, p2)
		w1 := reduceWordMod63(limbs[i-2], p, p2)
		acc0 = montMul63(acc0, r3, p, nInv) + w0
		if acc0 >= p {
			acc0 -= p
		}
		acc1 = montMul63(acc1, r3, p, nInv) + w1
		if acc1 >= p {
			acc1 -= p
		}
		i -= 2
	}
	acc := montMul63(acc0, r2, p, nInv) + acc1
	if acc >= p {
		acc -= p
	}
	if i == 1 {
		acc = montMul63(acc, r2, p, nInv) + reduceWordMod63(limbs[0], p, p2)
		if acc >= p {
			acc -= p
		}
	}
	return acc
}

func preparePrimeModStates(primes []uint64) ([]primeModState, error) {
	if len(primes) == 0 {
		return nil, nil
	}
	states := make([]primeModState, len(primes))
	for i, p := range primes {
		if p < 2 {
			return nil, fmt.Errorf("%w: modulus %d must be >= 2", ErrInvalidFormat, p)
		}
		_, r1 := bits.Div64(1, 0, p)
		st := primeModState{p: p, r1: r1}
		if p >= (1<<62) && p < (1<<63) && p&1 == 1 {
			nInv := montNegInv64(p)
			_, r2 := bits.Div64(r1, 0, p)
			r3 := montMul63(r2, r2, p, nInv)
			st.p2 = p << 1
			st.nInv = nInv
			st.r2 = r2
			st.r3 = r3
			st.chunkStepFull = montPow63(r2, StreamChunkLimbs, p, nInv, r1)
			st.fastMont63 = true
		}
		states[i] = st
	}
	return states, nil
}

func accumulateChunkModPrimes(buf []byte, take uint64, states []primeModState, basePow, residues []uint64) {
	for j := range states {
		st := &states[j]
		if st.fastMont63 {
			chunkRem := reduceChunkHornerMSB63(buf, st)
			term := montMul63(chunkRem, basePow[j], st.p, st.nInv)
			res := residues[j] + term
			if res >= st.p {
				res -= st.p
			}
			residues[j] = res
			step := st.chunkStepFull
			if take != StreamChunkLimbs {
				step = montPow63(st.r2, take, st.p, st.nInv, st.r1)
			}
			basePow[j] = montMul63(basePow[j], step, st.p, st.nInv)
			continue
		}
		chunkRem := reduceChunkHornerMSBGeneral(buf, st.p)
		term := mulMod64(chunkRem, basePow[j], st.p)
		residues[j] = addMod64(residues[j], term, st.p)
		step := powMod64(st.r1, take, st.p)
		basePow[j] = mulMod64(basePow[j], step, st.p)
	}
}

func reduceChunkHornerMSB63(buf []byte, st *primeModState) uint64 {
	p := st.p
	p2 := st.p2
	nInv := st.nInv
	r2 := st.r2
	r3 := st.r3

	var acc0, acc1 uint64
	off := len(buf)
	for off >= 16 {
		w0 := reduceWordMod63(binary.LittleEndian.Uint64(buf[off-8:off]), p, p2)
		w1 := reduceWordMod63(binary.LittleEndian.Uint64(buf[off-16:off-8]), p, p2)
		acc0 = montMul63(acc0, r3, p, nInv) + w0
		if acc0 >= p {
			acc0 -= p
		}
		acc1 = montMul63(acc1, r3, p, nInv) + w1
		if acc1 >= p {
			acc1 -= p
		}
		off -= 16
	}
	acc := montMul63(acc0, r2, p, nInv) + acc1
	if acc >= p {
		acc -= p
	}
	if off == 8 {
		w := reduceWordMod63(binary.LittleEndian.Uint64(buf[0:8]), p, p2)
		acc = montMul63(acc, r2, p, nInv) + w
		if acc >= p {
			acc -= p
		}
	}
	return acc
}

func reduceChunkHornerMSBGeneral(buf []byte, p uint64) uint64 {
	var acc uint64
	for off := len(buf); off >= 8; off -= 8 {
		w := binary.LittleEndian.Uint64(buf[off-8 : off])
		_, acc = bits.Div64(acc, w, p)
	}
	return acc
}

func reduceWordMod63(w, p, p2 uint64) uint64 {
	if w >= p2 {
		w -= p2
	}
	if w >= p {
		w -= p
	}
	return w
}

func montNegInv64(p uint64) uint64 {
	inv := p
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	return -inv
}

// montMul63 computes (a * b * 2^-64) mod p for odd p < 2^63 and a, b < p with zero DIVQ.
func montMul63(a, b, p, nInv uint64) uint64 {
	tHi, tLo := bits.Mul64(a, b)
	m := tLo * nInv
	mpHi, mpLo := bits.Mul64(m, p)
	_, c := bits.Add64(tLo, mpLo, 0)
	u := tHi + mpHi + c
	if u >= p {
		u -= p
	}
	return u
}

func montPow63(baseMont, exp, p, nInv, oneMont uint64) uint64 {
	res := oneMont
	cur := baseMont
	for exp > 0 {
		if exp&1 != 0 {
			res = montMul63(res, cur, p, nInv)
		}
		cur = montMul63(cur, cur, p, nInv)
		exp >>= 1
	}
	return res
}

func powMod64(base, exp, mod uint64) uint64 {
	res := uint64(1)
	cur := base % mod
	for exp > 0 {
		if exp&1 != 0 {
			res = mulMod64(res, cur, mod)
		}
		cur = mulMod64(cur, cur, mod)
		exp >>= 1
	}
	return res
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

// Package fib calcule les termes de la suite de Fibonacci en binaire pur (math/big, NTT 2 premiers base 2^32,
// listes en streaming O(N) RAM, format canonique « FIBC » v1 et format exponentiel exact O(1)).
package fib

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
)

// Fib rend F(n) par l'algorithme algo (iterative, matrix ou fast); elle refuse un indice négatif et tout autre nom.
func Fib(n int, algo string) (*big.Int, error) {
	if n < 0 {
		return nil, fmt.Errorf("indice negatif : %d", n)
	}
	switch algo {
	case "iterative":
		return iterative(n), nil
	case "matrix":
		return matrix(n), nil
	case "fast":
		return fast(n), nil
	}
	return nil, fmt.Errorf("algorithme inconnu : %+q", algo)
}

// FibPair rend la paire consécutive (F(n), F(n+1)) en O(log n) par doublement rapide; elle refuse un indice négatif.
func FibPair(n int) (*big.Int, *big.Int, error) {
	if n < 0 {
		return nil, nil, fmt.Errorf("indice negatif : %d", n)
	}
	if n == 0 {
		return new(big.Int), big.NewInt(1), nil
	}
	if n == 1 {
		return big.NewInt(1), big.NewInt(1), nil
	}
	if n >= nttFrom {
		a, b := fastPairNTT(n)
		return a, b, nil
	}
	a, b := fastPair(n)
	return a, b, nil
}

// nttFrom : indice mesuré à partir duquel fast et matrix basculent vers le moteur NTT binaire base 2^32 en O(N log N)
// (mesuré : math/big Karatsuba mène jusqu'à ~1,5 M, NTT base 2^32 à 2 premiers l'emporte au-delà).
const nttFrom = 1_500_000

// fibBinaryLimbCap borne le nombre de limbes uint64 de F(n+1) (avec marge de retenue) sans débordement entier.
func fibBinaryLimbCap(n int) int {
	u := uint64(n) + 2
	bitsBound := (u/10)*7 + (u%10)*7/10
	limbs := bitsBound/64 + 3
	if limbs > uint64(math.MaxInt) {
		return math.MaxInt
	}
	return int(limbs)
}

// fibListLimbsCap borne le nombre total de limbes uint64 de F(0)..F(n) sur 128 bits sans débordement intermédiaire.
func fibListLimbsCap(n int) int {
	if n <= 0 {
		return 0
	}
	a, b := uint64(n), uint64(n)+1
	if a&1 == 0 {
		a >>= 1
	} else {
		b >>= 1
	}
	hi, lo := bits.Mul64(a, b)
	pHi, pLo := bits.Mul64(lo, 7)
	hi2, lo2 := bits.Mul64(hi, 7)
	top, c := bits.Add64(lo2, pHi, 0)
	hi2 += c
	if hi2 != 0 || top >= 640 {
		return math.MaxInt
	}
	q, _ := bits.Div64(top, pLo, 640)
	total, c1 := bits.Add64(q, uint64(n), 0)
	total, c2 := bits.Add64(total, 2, 0)
	if c1 != 0 || c2 != 0 || total > uint64(math.MaxInt) {
		return math.MaxInt
	}
	return int(total)
}

// addBinaryLimbs ajoute b à a sur place en base 2^64 (bits.Add64) et range la retenue finale (0 ou 1) dans a[len(b)].
func addBinaryLimbs(a, b []uint64) (carry uint64) {
	_ = a[len(b)] // BCE : prouve au compilateur que a[i] est dans les bornes sur toute la boucle
	for i, y := range b {
		a[i], carry = bits.Add64(a[i], y, carry)
	}
	a[len(b)] += carry
	return carry
}

// copyBigToLimbs copie les mots d'un *big.Int non négatif dans dst (little-endian uint64) et rend le nombre de limbes écrits.
func copyBigToLimbs(dst []uint64, x *big.Int) int {
	if x == nil || x.Sign() == 0 {
		return 0
	}
	raw := x.Bits()
	if bits.UintSize == 64 {
		for i, w := range raw {
			dst[i] = uint64(w)
		}
		return len(raw)
	}
	n := (len(raw) + 1) / 2
	for i := range n {
		lo := uint64(raw[2*i])
		var hi uint64
		if 2*i+1 < len(raw) {
			hi = uint64(raw[2*i+1])
		}
		dst[i] = lo | (hi << 32)
	}
	return n
}

// StreamFibRange émet F(start) … F(end) en streaming binaire O(N) RAM par additions en place sur 2 tampons roulants []uint64
// (0 allocation par terme). La tranche limbs passée à onTerm est réutilisée au pas suivant et ne doit pas être conservée.
func StreamFibRange(start, end int, onTerm func(n uint64, limbs []uint64, bitLen uint64) error) error {
	if start < 0 {
		return fmt.Errorf("indice negatif : %d", start)
	}
	if end < start {
		return fmt.Errorf("plage invalide : %d..%d", start, end)
	}
	size := fibBinaryLimbCap(end)
	a := make([]uint64, size)
	b := make([]uint64, size)
	var la, lb int
	if start == 0 {
		la = 0
		b[0] = 1
		lb = 1
	} else {
		fa, fb, err := FibPair(start)
		if err != nil {
			return err
		}
		la = copyBigToLimbs(a, fa)
		lb = copyBigToLimbs(b, fb)
	}
	for k := start; ; k++ {
		var bitLen uint64
		if la > 0 {
			bitLen = uint64(la-1)*64 + uint64(bits.Len64(a[la-1]))
		}
		if err := onTerm(uint64(k), a[:la], bitLen); err != nil {
			return err
		}
		if k == end {
			break
		}
		// a, b = b, a + b : a reçoit la somme sur place en base 2^64, puis les rôles s'échangent.
		carry := addBinaryLimbs(a, b[:lb])
		a, b, la, lb = b, a, lb, lb+int(carry)
	}
	return nil
}

// FibList rend F(0) … F(n) en limbes uint64 normalisés (poids faible d'abord; nil pour F(0)), stockés dans une seule
// tranche contiguë (0 allocation par terme). Elle refuse un indice négatif.
func FibList(n int) ([][]uint64, error) {
	if n < 0 {
		return nil, fmt.Errorf("indice negatif : %d", n)
	}
	slab := make([]uint64, 0, fibListLimbsCap(n))
	list := make([][]uint64, n+1)
	err := StreamFibRange(0, n, func(k uint64, limbs []uint64, _ uint64) error {
		if len(limbs) == 0 {
			return nil
		}
		start := len(slab)
		slab = append(slab, limbs...)
		list[k] = slab[start:len(slab):len(slab)]
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// iterativeWordsCap borne le nombre de mots binaires de F(n) sans débordement intermédiaire sur n*7.
func iterativeWordsCap(n int) int {
	u := uint64(n)
	bitsBound := (u/10)*7 + (u%10)*7/10
	words := bitsBound/bits.UintSize + 3
	if words > uint64(math.MaxInt) {
		return math.MaxInt
	}
	return int(words)
}

// iterative applique la définition indice par indice, avec deux termes consécutifs en mémoire.
// L'addition se fait sur place dans des tampons réservés d'emblée : aucune allocation par pas.
func iterative(n int) *big.Int {
	if n < 2 {
		return big.NewInt(int64(n))
	}
	words := iterativeWordsCap(n)
	a := new(big.Int).SetBits(make([]big.Word, 0, words))
	b := new(big.Int).SetBits(make([]big.Word, 0, words)).SetInt64(1)
	for range n {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

// matrix : [[1,1],[1,0]]^n = [[F(n+1), F(n)], [F(n), F(n-1)]], par carrés successifs, des bits de poids fort à ceux
// de poids faible. Chaque puissance est symétrique : trois coefficients (a, b, c) = (F(k+1), F(k), F(k-1)) suffisent.
func matrix(n int) *big.Int {
	if n < 2 {
		return big.NewInt(int64(n))
	}
	if n >= nttFrom {
		return matrixNTT(n)
	}
	var a, b, c, aa, bb, cc big.Int
	if n > 128 {
		capW := iterativeWordsCap(n>>1) + 4
		a.SetBits(make([]big.Word, 0, capW))
		b.SetBits(make([]big.Word, 0, capW))
		c.SetBits(make([]big.Word, 0, capW))
		aa.SetBits(make([]big.Word, 0, capW))
		bb.SetBits(make([]big.Word, 0, capW))
		cc.SetBits(make([]big.Word, 0, capW))
	}
	a.SetInt64(1) // Q¹, le bit de poids fort de n
	b.SetInt64(1)
	pa, pb, pc := &a, &b, &c
	for i := bits.Len(uint(n)) - 2; i >= 1; i-- {
		aa.Mul(pa, pa)
		bb.Mul(pb, pb)
		cc.Mul(pc, pc)
		pa.Add(&aa, &bb)
		pc.Add(&cc, &bb)
		pb.Sub(pa, pc)
		if n>>i&1 == 1 {
			pc.Add(pa, pb)
			pa, pb, pc = pc, pa, pb
		}
	}
	if n&1 == 0 {
		pa.Add(pa, pc)
		return new(big.Int).Mul(pa, pb) // b(a+c)
	}
	pb.Add(pa, pc)
	res := new(big.Int).Mul(pa, pb)
	one := big.NewInt(1)
	if n>>1&1 == 0 {
		return res.Sub(res, one)
	}
	return res.Add(res, one)
}

// fast est le doublement rapide, lu de gauche à droite sur les bits de n : à chaque bit, (F(k), F(k-1)) devient
// (F(2k), F(2k-1)) pour un bit à 0, ou (F(2k+1), F(2k)) pour un bit à 1. Deux carrés par bit, sauf au dernier :
// il ne calcule que F(n), en un produit.
func fast(n int) *big.Int {
	if n < 2 {
		return big.NewInt(int64(n))
	}
	if n >= nttFrom {
		return fastNTT(n)
	}
	var a, c, sa, sc, odd big.Int
	if n > 128 {
		capW := iterativeWordsCap(n>>1) + 4
		a.SetBits(make([]big.Word, 0, capW))
		c.SetBits(make([]big.Word, 0, capW))
		sa.SetBits(make([]big.Word, 0, capW))
		sc.SetBits(make([]big.Word, 0, capW))
		odd.SetBits(make([]big.Word, 0, capW))
	}
	a.SetInt64(1)
	pa, pc, psa, psc, podd := &a, &c, &sa, &sc, &odd
	two := big.NewInt(2)
	for i := bits.Len(uint(n)) - 2; i >= 1; i-- {
		psa.Mul(pa, pa)
		psc.Mul(pc, pc)
		podd.Add(psa, psc) // F(2k-1)
		psa.Lsh(psa, 2)    // 4F(k)², sur place
		psa.Sub(psa, psc)
		if n>>(i+1)&1 == 0 { // k est pair
			psa.Add(psa, two)
		} else {
			psa.Sub(psa, two)
		}
		psc.Sub(psa, podd) // F(2k), sur place
		if n>>i&1 == 1 {
			pa, pc, psa, psc = psa, psc, pa, pc
		} else {
			pa, pc, psc, podd = psc, podd, pa, pc
		}
	}
	if n&1 == 0 {
		pc.Lsh(pc, 1)
		pc.Add(pa, pc)
		return new(big.Int).Mul(pa, pc)
	}
	psa.Lsh(pa, 1)   // 2F(k)
	pc.Sub(psa, pc)  // 2F(k) - F(k-1)
	psa.Lsh(psa, 1)  // 4F(k)
	psa.Sub(psa, pc) // 2F(k) + F(k-1)
	res := new(big.Int).Mul(pc, psa)
	if n>>1&1 == 0 {
		return res.Add(res, two)
	}
	return res.Sub(res, two)
}

// fastPair calcule (F(n), F(n+1)) en O(log n) pour n >= 2 sous nttFrom.
func fastPair(n int) (*big.Int, *big.Int) {
	var a, c, sa, sc, odd big.Int
	if n > 128 {
		capW := iterativeWordsCap(n) + 4
		a.SetBits(make([]big.Word, 0, capW))
		c.SetBits(make([]big.Word, 0, capW))
		sa.SetBits(make([]big.Word, 0, capW))
		sc.SetBits(make([]big.Word, 0, capW))
		odd.SetBits(make([]big.Word, 0, capW))
	}
	a.SetInt64(1)
	pa, pc, psa, psc, podd := &a, &c, &sa, &sc, &odd
	two := big.NewInt(2)
	for i := bits.Len(uint(n)) - 2; i >= 0; i-- {
		psa.Mul(pa, pa)
		psc.Mul(pc, pc)
		podd.Add(psa, psc) // F(2k-1)
		psa.Lsh(psa, 2)
		psa.Sub(psa, psc)
		if n>>(i+1)&1 == 0 {
			psa.Add(psa, two)
		} else {
			psa.Sub(psa, two)
		}
		psc.Sub(psa, podd) // F(2k)
		if n>>i&1 == 1 {
			pa, pc, psa, psc = psa, psc, pa, pc
		} else {
			pa, pc, psc, podd = psc, podd, pa, pc
		}
	}
	// À la sortie : pa = F(n), pc = F(n-1), donc F(n+1) = pa + pc.
	fn := new(big.Int).Set(pa)
	fn1 := new(big.Int).Add(pa, pc)
	return fn, fn1
}

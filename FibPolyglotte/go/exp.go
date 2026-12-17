// Formatage exponentiel exact en O(1) (arrondi half-to-even, zéro float64, zéro conversion base 10 de x, zéro init()).
package fib

import (
	"fmt"
	"math/big"
	"math/bits"
	"strconv"
	"sync"
)

const (
	// ExpMinPrecision, ExpMaxPrecision et ExpDefaultPrecision bornent le nombre de chiffres significatifs P.
	ExpMinPrecision     = 1
	ExpMaxPrecision     = 34
	ExpDefaultPrecision = 7

	// log10TwoQ64 = floor(log10(2) * 2^64) = 0x4d104d427de7fbcc (strictement inférieur à log10(2)*2^64).
	log10TwoQ64 = uint64(0x4d104d427de7fbcc)

	// mantissaDiv18 scinde une mantisse finale < 10^34 en deux mots uint64 pour émettre ses P <= 34 chiffres ASCII.
	mantissaDiv18 = uint64(1_000_000_000_000_000_000)
)

type u128 struct {
	hi, lo uint64
}

// pow10U128 contient 10^0 .. 10^38 exactement sur 128 bits (tableau statique, zéro init()).
var pow10U128 = [39]u128{
	{hi: 0x0000000000000000, lo: 0x0000000000000001}, // 10^0
	{hi: 0x0000000000000000, lo: 0x000000000000000a}, // 10^1
	{hi: 0x0000000000000000, lo: 0x0000000000000064}, // 10^2
	{hi: 0x0000000000000000, lo: 0x00000000000003e8}, // 10^3
	{hi: 0x0000000000000000, lo: 0x0000000000002710}, // 10^4
	{hi: 0x0000000000000000, lo: 0x00000000000186a0}, // 10^5
	{hi: 0x0000000000000000, lo: 0x00000000000f4240}, // 10^6
	{hi: 0x0000000000000000, lo: 0x0000000000989680}, // 10^7
	{hi: 0x0000000000000000, lo: 0x0000000005f5e100}, // 10^8
	{hi: 0x0000000000000000, lo: 0x000000003b9aca00}, // 10^9
	{hi: 0x0000000000000000, lo: 0x00000002540be400}, // 10^10
	{hi: 0x0000000000000000, lo: 0x000000174876e800}, // 10^11
	{hi: 0x0000000000000000, lo: 0x000000e8d4a51000}, // 10^12
	{hi: 0x0000000000000000, lo: 0x000009184e72a000}, // 10^13
	{hi: 0x0000000000000000, lo: 0x00005af3107a4000}, // 10^14
	{hi: 0x0000000000000000, lo: 0x00038d7ea4c68000}, // 10^15
	{hi: 0x0000000000000000, lo: 0x002386f26fc10000}, // 10^16
	{hi: 0x0000000000000000, lo: 0x016345785d8a0000}, // 10^17
	{hi: 0x0000000000000000, lo: 0x0de0b6b3a7640000}, // 10^18
	{hi: 0x0000000000000000, lo: 0x8ac7230489e80000}, // 10^19
	{hi: 0x0000000000000005, lo: 0x6bc75e2d63100000}, // 10^20
	{hi: 0x0000000000000036, lo: 0x35c9adc5dea00000}, // 10^21
	{hi: 0x000000000000021e, lo: 0x19e0c9bab2400000}, // 10^22
	{hi: 0x000000000000152d, lo: 0x02c7e14af6800000}, // 10^23
	{hi: 0x000000000000d3c2, lo: 0x1bcecceda1000000}, // 10^24
	{hi: 0x0000000000084595, lo: 0x161401484a000000}, // 10^25
	{hi: 0x000000000052b7d2, lo: 0xdcc80cd2e4000000}, // 10^26
	{hi: 0x00000000033b2e3c, lo: 0x9fd0803ce8000000}, // 10^27
	{hi: 0x00000000204fce5e, lo: 0x3e25026110000000}, // 10^28
	{hi: 0x00000001431e0fae, lo: 0x6d7217caa0000000}, // 10^29
	{hi: 0x0000000c9f2c9cd0, lo: 0x4674edea40000000}, // 10^30
	{hi: 0x0000007e37be2022, lo: 0xc0914b2680000000}, // 10^31
	{hi: 0x000004ee2d6d415b, lo: 0x85acef8100000000}, // 10^32
	{hi: 0x0000314dc6448d93, lo: 0x38c15b0a00000000}, // 10^33
	{hi: 0x0001ed09bead87c0, lo: 0x378d8e6400000000}, // 10^34
	{hi: 0x0013426172c74d82, lo: 0x2b878fe800000000}, // 10^35
	{hi: 0x00c097ce7bc90715, lo: 0xb34b9f1000000000}, // 10^36
	{hi: 0x0785ee10d5da46d9, lo: 0x00f436a000000000}, // 10^37
	{hi: 0x4b3b4ca85a86c47a, lo: 0x098a224000000000}, // 10^38
}

func u128Cmp(a, b u128) int {
	if a.hi != b.hi {
		if a.hi < b.hi {
			return -1
		}
		return 1
	}
	if a.lo < b.lo {
		return -1
	}
	if a.lo > b.lo {
		return 1
	}
	return 0
}

func u128Add1(a u128) u128 {
	lo, c := bits.Add64(a.lo, 1, 0)
	return u128{hi: a.hi + c, lo: lo}
}

func u128Sub(a, b u128) u128 {
	lo, borrow := bits.Sub64(a.lo, b.lo, 0)
	hi, _ := bits.Sub64(a.hi, b.hi, borrow)
	return u128{hi: hi, lo: lo}
}

func u128Lsh(a u128, s uint) u128 {
	if s == 0 {
		return a
	}
	if s >= 64 {
		return u128{hi: a.lo << (s - 64), lo: 0}
	}
	return u128{hi: (a.hi << s) | (a.lo >> (64 - s)), lo: a.lo << s}
}

func u128Rsh(a u128, s uint) u128 {
	if s == 0 {
		return a
	}
	if s >= 64 {
		return u128{hi: 0, lo: a.hi >> (s - 64)}
	}
	return u128{hi: a.hi >> s, lo: (a.lo >> s) | (a.hi << (64 - s))}
}

// u128Mul calcule a * b mod 2^128 (exact dès que a*b < 2^128).
func u128Mul(a, b u128) u128 {
	hi, lo := bits.Mul64(a.lo, b.lo)
	hi += a.hi*b.lo + a.lo*b.hi
	return u128{hi: hi, lo: lo}
}

func u128DivU64(a u128, d uint64) (u128, uint64) {
	qHi, rem := bits.Div64(0, a.hi, d)
	qLo, r := bits.Div64(rem, a.lo, d)
	return u128{hi: qHi, lo: qLo}, r
}

// u128DivMod calcule la division euclidienne exacte a = q*b + r sur 128 bits (précondition : b > 0).
func u128DivMod(a, b u128) (u128, u128) {
	if b.hi == 0 {
		q, r := u128DivU64(a, b.lo)
		return q, u128{lo: r}
	}
	if u128Cmp(a, b) < 0 {
		return u128{}, a
	}
	s := uint(bits.LeadingZeros64(b.hi))
	if s == 0 {
		return u128{lo: 1}, u128Sub(a, b)
	}
	b1 := (b.hi << s) | (b.lo >> (64 - s))
	a2 := a.hi >> (64 - s)
	a1 := (a.hi << s) | (a.lo >> (64 - s))
	qHat, _ := bits.Div64(a2, a1, b1)

	pHi, pLo := bits.Mul64(qHat, b.lo)
	pHi2, pLo2 := bits.Mul64(qHat, b.hi)
	hi, c := bits.Add64(pHi, pLo2, 0)
	ov := pHi2 + c

	for ov != 0 || u128Cmp(u128{hi: hi, lo: pLo}, a) > 0 {
		qHat--
		var br uint64
		pLo, br = bits.Sub64(pLo, b.lo, 0)
		hi, br = bits.Sub64(hi, b.hi, br)
		ov -= br
	}
	return u128{lo: qHat}, u128Sub(a, u128{hi: hi, lo: pLo})
}

func rhe128(s u128, f uint) u128 {
	q := u128Rsh(s, f)
	mask := (uint64(1) << f) - 1
	half := uint64(1) << (f - 1)
	rem := s.lo & mask
	if rem > half || (rem == half && (q.lo&1) == 1) {
		q = u128Add1(q)
	}
	return q
}

// fp191 encadre un réel positif : lo * 2^exp <= v <= hi * 2^exp, avec 2^190 <= lo < 2^191 et lo <= hi < 2^192.
type fp191 struct {
	lo, hi [3]uint64
	exp    int64
}

var (
	pow5TableOnce sync.Once
	pow5Table     [32]fp191 // 5^(2^j) pour j = 0..31, calculé une seule fois à 256 bits puis encadré sur 191 bits
)

func bigTo3Words(x *big.Int) [3]uint64 {
	var out [3]uint64
	raw := x.Bits()
	if bits.UintSize == 64 {
		for i := 0; i < len(raw) && i < 3; i++ {
			out[i] = uint64(raw[i])
		}
		return out
	}
	for i := range 3 {
		var lo, hi uint64
		if 2*i < len(raw) {
			lo = uint64(raw[2*i])
		}
		if 2*i+1 < len(raw) {
			hi = uint64(raw[2*i+1])
		}
		out[i] = lo | (hi << 32)
	}
	return out
}

func hasLowBits(x *big.Int, n uint) bool {
	if n == 0 || x.Sign() == 0 {
		return false
	}
	raw := x.Bits()
	wordBits := uint(bits.UintSize)
	fullWords := int(n / wordBits)
	remBits := n % wordBits
	limit := min(fullWords, len(raw))
	for i := range limit {
		if raw[i] != 0 {
			return true
		}
	}
	if remBits > 0 && fullWords < len(raw) {
		mask := (big.Word(1) << remBits) - 1
		if raw[fullWords]&mask != 0 {
			return true
		}
	}
	return false
}

func ensurePow5Table() {
	pow5TableOnce.Do(func() {
		one := big.NewInt(1)
		const prec = 256
		lo := big.NewInt(5)
		hi := big.NewInt(5)
		var exp int64
		for j := range 32 {
			pow5Table[j] = bigToFP191WithOne(lo, hi, exp, one)
			if j == 31 {
				break
			}
			// Carré dirigé à 256 bits : erreur finale sur 5^(2^31) < 2^32 * 2^-256 = 2^-224 (33 bits de garde sous 191 bits).
			lo.Mul(lo, lo)
			hi.Mul(hi, hi)
			exp *= 2
			if shift := lo.BitLen() - prec; shift > 0 {
				s := uint(shift)
				lo.Rsh(lo, s)
				bump := hasLowBits(hi, s)
				hi.Rsh(hi, s)
				if bump {
					hi.Add(hi, one)
				}
				exp += int64(shift)
			}
		}
	})
}

func bigToFP191WithOne(loBig, hiBig *big.Int, exp int64, one *big.Int) fp191 {
	b := loBig.BitLen()
	shift := b - 191
	var loShifted, hiShifted *big.Int
	if shift > 0 {
		s := uint(shift)
		loShifted = new(big.Int).Rsh(loBig, s)
		hiShifted = new(big.Int).Rsh(hiBig, s)
		if hasLowBits(hiBig, s) {
			hiShifted.Add(hiShifted, one)
		}
		exp += int64(shift)
	} else if shift < 0 {
		l := uint(-shift)
		loShifted = new(big.Int).Lsh(loBig, l)
		hiShifted = new(big.Int).Lsh(hiBig, l)
		exp -= int64(l)
	} else {
		loShifted = new(big.Int).Set(loBig)
		hiShifted = new(big.Int).Set(hiBig)
	}
	return fp191{
		lo:  bigTo3Words(loShifted),
		hi:  bigTo3Words(hiShifted),
		exp: exp,
	}
}

// mul3x3 calcule le produit exact 384 bits de deux entiers 192 bits sur la pile.
func mul3x3(a, b [3]uint64) [6]uint64 {
	var p [6]uint64
	for i := range 3 {
		ai := a[i]
		var carry uint64
		for j := range 3 {
			hi, lo := bits.Mul64(ai, b[j])
			var c1, c2 uint64
			lo, c1 = bits.Add64(lo, p[i+j], 0)
			lo, c2 = bits.Add64(lo, carry, 0)
			p[i+j] = lo
			carry = hi + c1 + c2
		}
		p[i+3] = carry
	}
	return p
}

// mulFP191 multiplie deux encadrements fp191 sur la pile avec arrondi dirigé exact (0 allocation).
func mulFP191(a, b fp191) fp191 {
	pLo := mul3x3(a.lo, b.lo)
	// 2^190 <= a.lo, b.lo < 2^191 => 2^380 <= pLo < 2^382, donc bits.Len64(pLo[5]) vaut 61 ou 62 et shift vaut 190 ou 191.
	shift := 320 + bits.Len64(pLo[5]) - 191
	r := uint(shift - 128) // 62 ou 63 : 64 - r vaut 2 ou 1
	invR := 64 - r

	var res fp191
	res.lo[0] = (pLo[2] >> r) | (pLo[3] << invR)
	res.lo[1] = (pLo[3] >> r) | (pLo[4] << invR)
	res.lo[2] = (pLo[4] >> r) | (pLo[5] << invR)

	pHi := mul3x3(a.hi, b.hi)
	res.hi[0] = (pHi[2] >> r) | (pHi[3] << invR)
	res.hi[1] = (pHi[3] >> r) | (pHi[4] << invR)
	res.hi[2] = (pHi[4] >> r) | (pHi[5] << invR)
	if pHi[0] != 0 || pHi[1] != 0 || (pHi[2]&((uint64(1)<<r)-1)) != 0 {
		var c uint64
		res.hi[0], c = bits.Add64(res.hi[0], 1, 0)
		res.hi[1], c = bits.Add64(res.hi[1], 0, c)
		res.hi[2] += c
	}
	res.exp = a.exp + b.exp + int64(shift)
	return res
}

// pow5FP191 calcule un encadrement fp191 de 5^k (1 <= k < 2^32) sur la pile en O(popcount(k)) sans allocation.
func pow5FP191(k uint32) fp191 {
	ensurePow5Table()
	j := bits.TrailingZeros32(k)
	acc := pow5Table[j]
	rem := k >> (j + 1)
	j++
	for rem != 0 {
		if rem&1 != 0 {
			acc = mulFP191(acc, pow5Table[j])
		}
		rem >>= 1
		j++
	}
	return acc
}

// shiftU128To5 décale x (< 2^128) à gauche de shift bits (0 <= shift <= 192) dans [5]uint64 (320 bits).
func shiftU128To5(x u128, shift uint) [5]uint64 {
	var out [5]uint64
	w := shift / 64
	r := shift % 64
	if r == 0 {
		out[w] = x.lo
		if w+1 < 5 {
			out[w+1] = x.hi
		}
		return out
	}
	invR := 64 - r
	out[w] = x.lo << r
	if w+1 < 5 {
		out[w+1] = (x.lo >> invR) | (x.hi << r)
	}
	if w+2 < 5 {
		out[w+2] = x.hi >> invR
	}
	return out
}

// div5by3 calcule floor(num / den) sur 128 bits et indique si le reste est non nul (Knuth D, 2 pas sur la pile).
// Préconditions : den[2] >= 1<<62 (191 ou 192 bits) et num / den < 2^128.
func div5by3(num [5]uint64, den [3]uint64) (u128, bool) {
	lz := uint(bits.LeadingZeros64(den[2]))
	var d [3]uint64
	var u [5]uint64
	if lz == 0 {
		d = den
		u = num
	} else {
		inv := 64 - lz
		d[0] = den[0] << lz
		d[1] = (den[1] << lz) | (den[0] >> inv)
		d[2] = (den[2] << lz) | (den[1] >> inv)
		u[0] = num[0] << lz
		u[1] = (num[1] << lz) | (num[0] >> inv)
		u[2] = (num[2] << lz) | (num[1] >> inv)
		u[3] = (num[3] << lz) | (num[2] >> inv)
		u[4] = (num[4] << lz) | (num[3] >> inv)
	}

	var q u128
	for j := 1; j >= 0; j-- {
		uHi, uLo := u[j+3], u[j+2]
		var qhat, rhat uint64
		if uHi >= d[2] {
			qhat = ^uint64(0)
			var c uint64
			rhat, c = bits.Add64(uLo, d[2], 0)
			if c == 0 {
				for {
					pHi, pLo := bits.Mul64(qhat, d[1])
					if pHi < rhat || (pHi == rhat && pLo <= u[j+1]) {
						break
					}
					qhat--
					rhat, c = bits.Add64(rhat, d[2], 0)
					if c != 0 {
						break
					}
				}
			}
		} else {
			qhat, rhat = bits.Div64(uHi, uLo, d[2])
			for {
				pHi, pLo := bits.Mul64(qhat, d[1])
				if pHi < rhat || (pHi == rhat && pLo <= u[j+1]) {
					break
				}
				qhat--
				var c uint64
				rhat, c = bits.Add64(rhat, d[2], 0)
				if c != 0 {
					break
				}
			}
		}

		var carry, borrow uint64
		for k := range 3 {
			pHi, pLo := bits.Mul64(qhat, d[k])
			var c1 uint64
			pLo, c1 = bits.Add64(pLo, carry, 0)
			carry = pHi + c1
			u[j+k], borrow = bits.Sub64(u[j+k], pLo, borrow)
		}
		u[j+3], borrow = bits.Sub64(u[j+3], carry, borrow)
		if borrow != 0 {
			qhat--
			var c uint64
			for k := range 3 {
				u[j+k], c = bits.Add64(u[j+k], d[k], c)
			}
			u[j+3] += c
		}

		if j == 1 {
			q.hi = qhat
		} else {
			q.lo = qhat
		}
	}
	return q, (u[0] | u[1] | u[2]) != 0
}

// extractTop127Words extrait les 127 bits de tête de words (bitLen > 128) en O(1), résultat dans [2^126, 2^127).
func extractTop127Words(words []uint64, bitLen uint64) u128 {
	words = words[:int((bitLen-1)/64+1)]
	shift := bitLen - 127
	wIdx := int(shift / 64)
	r := uint(shift % 64)
	var w0, w1, w2 uint64
	if wIdx < len(words) {
		w0 = words[wIdx]
	}
	if wIdx+1 < len(words) {
		w1 = words[wIdx+1]
	}
	if wIdx+2 < len(words) {
		w2 = words[wIdx+2]
	}
	if r == 0 {
		return u128{hi: w1, lo: w0}
	}
	invR := 64 - r
	return u128{
		hi: (w1 >> r) | (w2 << invR),
		lo: (w0 >> r) | (w1 << invR),
	}
}

// extractTop127Big extrait les 127 bits de tête de x.Bits() (bitLen > 128) en O(1) sans copier le grand entier.
func extractTop127Big(raw []big.Word, bitLen uint64) u128 {
	shift := bitLen - 127
	wIdx := int(shift / 64)
	r := uint(shift % 64)
	word64 := func(idx int) uint64 {
		if bits.UintSize == 64 {
			if idx < len(raw) {
				return uint64(raw[idx])
			}
			return 0
		}
		var lo, hi uint64
		if 2*idx < len(raw) {
			lo = uint64(raw[2*idx])
		}
		if 2*idx+1 < len(raw) {
			hi = uint64(raw[2*idx+1])
		}
		return lo | (hi << 32)
	}
	w0, w1, w2 := word64(wIdx), word64(wIdx+1), word64(wIdx+2)
	if r == 0 {
		return u128{hi: w1, lo: w0}
	}
	invR := 64 - r
	return u128{
		hi: (w1 >> r) | (w2 << invR),
		lo: (w0 >> r) | (w1 << invR),
	}
}

// tryFastIntervalExp tente le chemin rapide 100 % sur la pile (W=127, M=191, F=16, P<=24, k<2^32, 0 allocation).
func tryFastIntervalExp(xLo u128, bitLen, e0, k uint64, precision int) (mantissa u128, exp uint64, ok bool) {
	const fracBits = 16
	p5 := pow5FP191(uint32(k))
	shiftX := int64(bitLen - 127)
	netShift := shiftX + fracBits - int64(k) - p5.exp
	if netShift < 0 || netShift > 192 {
		return u128{}, 0, false
	}
	xHi := u128Add1(xLo)
	numLo := shiftU128To5(xLo, uint(netShift))
	numHi := shiftU128To5(xHi, uint(netShift))

	sLo, _ := div5by3(numLo, p5.hi)
	sHi, remHi := div5by3(numHi, p5.lo)
	if remHi {
		sHi = u128Add1(sHi)
	}

	decade := u128Lsh(pow10U128[precision], fracBits)
	if u128Cmp(sLo, decade) >= 0 {
		// Décade supérieure certaine : e = e0 + 1; division dirigée par 10 sans double arrondi.
		sLoNext, _ := u128DivU64(sLo, 10)
		sHiNext, r := u128DivU64(sHi, 10)
		if r != 0 {
			sHiNext = u128Add1(sHiNext)
		}
		qLo := rhe128(sLoNext, fracBits)
		qHi := rhe128(sHiNext, fracBits)
		if qLo != qHi {
			return u128{}, 0, false
		}
		e := e0 + 1
		if u128Cmp(qLo, pow10U128[precision]) >= 0 {
			qLo = pow10U128[precision-1]
			e++
		}
		return qLo, e, true
	}
	if u128Cmp(sHi, decade) < 0 {
		// Décade e0 certaine.
		qLo := rhe128(sLo, fracBits)
		qHi := rhe128(sHi, fracBits)
		if qLo != qHi {
			return u128{}, 0, false
		}
		e := e0
		if u128Cmp(qLo, pow10U128[precision]) >= 0 {
			qLo = pow10U128[precision-1]
			e++
		}
		return qLo, e, true
	}
	// Intervalle à cheval sur 10^P : bascule vers la précision étendue.
	return u128{}, 0, false
}

// extractTopWBig extrait les W bits de tête d'un entier (via words ou *big.Int) en O(W) sans matérialiser tout x.
func extractTopW(words []uint64, xBig *big.Int, bitLen, w uint64) *big.Int {
	shift := bitLen - w
	if xBig != nil {
		raw := xBig.Bits()
		wBits := uint64(bits.UintSize)
		startWord := int(shift / wBits)
		rem := uint(shift % wBits)
		slice := raw[startWord:]
		cp := make([]big.Word, len(slice))
		copy(cp, slice)
		top := new(big.Int).SetBits(cp)
		if rem > 0 {
			top.Rsh(top, rem)
		}
		return top
	}
	words = words[:int((bitLen-1)/64+1)]
	startWord := int(shift / 64)
	rem := uint(shift % 64)
	slice := words[startWord:]
	var bw []big.Word
	if bits.UintSize == 64 {
		bw = make([]big.Word, len(slice))
		for i, v := range slice {
			bw[i] = big.Word(v)
		}
	} else {
		bw = make([]big.Word, 0, len(slice)*2)
		for _, v := range slice {
			bw = append(bw, big.Word(v&0xFFFFFFFF), big.Word(v>>32))
		}
	}
	top := new(big.Int).SetBits(bw)
	if rem > 0 {
		top.Rsh(top, rem)
	}
	return top
}

func wordsToBigInt(words []uint64, bitLen uint64) *big.Int {
	if bitLen == 0 {
		return new(big.Int)
	}
	n := int((bitLen-1)/64 + 1)
	return FIBCFrame{BitLen: bitLen, Limbs: words[:n]}.BigInt()
}

// pow5IntervalBig encadre 5^k en virgule flottante binaire dirigée de M bits : lo * 2^exp <= 5^k <= hi * 2^exp.
func pow5IntervalBig(k uint64, m uint) (lo, hi *big.Int, exp int64) {
	one := big.NewInt(1)
	bLo := big.NewInt(5)
	bHi := big.NewInt(5)
	var bExp int64
	lo = big.NewInt(1)
	hi = big.NewInt(1)
	exp = 0

	trunc := func(aLo, aHi *big.Int, aExp *int64) {
		if shift := aLo.BitLen() - int(m); shift > 0 {
			s := uint(shift)
			aLo.Rsh(aLo, s)
			bump := hasLowBits(aHi, s)
			aHi.Rsh(aHi, s)
			if bump {
				aHi.Add(aHi, one)
			}
			*aExp += int64(shift)
		}
	}

	for rem := k; rem > 0; rem >>= 1 {
		if rem&1 != 0 {
			lo.Mul(lo, bLo)
			hi.Mul(hi, bHi)
			exp += bExp
			trunc(lo, hi, &exp)
		}
		if rem > 1 {
			bLo.Mul(bLo, bLo)
			bHi.Mul(bHi, bHi)
			bExp *= 2
			trunc(bLo, bHi, &bExp)
		}
	}
	return lo, hi, exp
}

func rheBig(s *big.Int, f uint) *big.Int {
	q := new(big.Int).Rsh(s, f)
	if f == 0 {
		return q
	}
	// Bit de poids f-1 : moitié exacte; bits inférieurs : strictement supérieur à la moitié.
	halfBit := s.Bit(int(f - 1))
	if halfBit == 0 {
		return q
	}
	if hasLowBits(s, f-1) || q.Bit(0) == 1 {
		q.Add(q, big.NewInt(1))
	}
	return q
}

func u128ToBig(v u128) *big.Int {
	if v.hi == 0 {
		return new(big.Int).SetUint64(v.lo)
	}
	x := new(big.Int).SetUint64(v.hi)
	x.Lsh(x, 64)
	return x.Or(x, new(big.Int).SetUint64(v.lo))
}

func bigToU128(x *big.Int) u128 {
	raw := x.Bits()
	if len(raw) == 0 {
		return u128{}
	}
	if bits.UintSize == 64 {
		lo := uint64(raw[0])
		var hi uint64
		if len(raw) > 1 {
			hi = uint64(raw[1])
		}
		return u128{hi: hi, lo: lo}
	}
	w := bigTo3Words(x)
	return u128{hi: w[1], lo: w[0]}
}

// exactDivExp calcule le format exponentiel par division entière exacte QuoRem(x, 10^k) (uniquement si W >= bitLen).
func exactDivExp(words []uint64, xBig *big.Int, bitLen, e0, k uint64, precision int) (u128, uint64) {
	if xBig == nil {
		xBig = wordsToBigInt(words, bitLen)
	}
	ten := big.NewInt(10)
	div := new(big.Int).Exp(ten, new(big.Int).SetUint64(k), nil)
	q, r := new(big.Int).QuoRem(xBig, div, new(big.Int))
	p10 := u128ToBig(pow10U128[precision])
	e := e0
	if q.Cmp(p10) >= 0 {
		// Décade supérieure : diviser directement par 10^(k+1) sans double arrondi.
		div.Mul(div, ten)
		q, r = new(big.Int).QuoRem(xBig, div, new(big.Int))
		e++
	}
	r2 := new(big.Int).Lsh(r, 1)
	cmp := r2.Cmp(div)
	if cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
		q.Add(q, big.NewInt(1))
	}
	if q.Cmp(p10) >= 0 {
		return pow10U128[precision-1], e + 1
	}
	return bigToU128(q), e
}

// resolveGeneralIntervalExp résout les cas P > 24, k >= 2^32 ou ambiguïtés de la fenêtre initiale en doublant (W, F).
func resolveGeneralIntervalExp(words []uint64, xBig *big.Int, bitLen, e0, k uint64, precision int) (u128, uint64) {
	w := uint64(192)
	if precision <= 24 {
		w = 256
	}
	f := uint(32)
	one := big.NewInt(1)
	ten := big.NewInt(10)
	p10 := u128ToBig(pow10U128[precision])

	for {
		if w >= bitLen {
			return exactDivExp(words, xBig, bitLen, e0, k, precision)
		}
		xLo := extractTopW(words, xBig, bitLen, w)
		xHi := new(big.Int).Add(xLo, one)
		shiftX := int64(bitLen - w)

		pLo, pHi, pExp := pow5IntervalBig(k, uint(w+64))
		netShift := shiftX + int64(f) - int64(k) - pExp

		var numLo, numHi, denLo, denHi *big.Int
		if netShift >= 0 {
			s := uint(netShift)
			numLo = new(big.Int).Lsh(xLo, s)
			numHi = new(big.Int).Lsh(xHi, s)
			denHi = pHi
			denLo = pLo
		} else {
			s := uint(-netShift)
			numLo = xLo
			numHi = xHi
			denHi = new(big.Int).Lsh(pHi, s)
			denLo = new(big.Int).Lsh(pLo, s)
		}

		sLo := new(big.Int).Quo(numLo, denHi)
		sHi, remHi := new(big.Int).QuoRem(numHi, denLo, new(big.Int))
		if remHi.Sign() != 0 {
			sHi.Add(sHi, one)
		}

		decade := new(big.Int).Lsh(p10, f)
		if sLo.Cmp(decade) >= 0 {
			sLoNext := new(big.Int).Quo(sLo, ten)
			sHiNext, r := new(big.Int).QuoRem(sHi, ten, new(big.Int))
			if r.Sign() != 0 {
				sHiNext.Add(sHiNext, one)
			}
			qLo := rheBig(sLoNext, f)
			qHi := rheBig(sHiNext, f)
			if qLo.Cmp(qHi) == 0 {
				e := e0 + 1
				if qLo.Cmp(p10) >= 0 {
					return pow10U128[precision-1], e + 1
				}
				return bigToU128(qLo), e
			}
		} else if sHi.Cmp(decade) < 0 {
			qLo := rheBig(sLo, f)
			qHi := rheBig(sHi, f)
			if qLo.Cmp(qHi) == 0 {
				e := e0
				if qLo.Cmp(p10) >= 0 {
					return pow10U128[precision-1], e + 1
				}
				return bigToU128(qLo), e
			}
		}

		w *= 2
		f *= 2
	}
}

// resolveU128Exp calcule exactement (mantisse, exposant) pour tout 0 < x < 2^128.
func resolveU128Exp(x u128, bitLen uint64, precision int) (u128, uint64) {
	// Estimation plancher exacte de l'exposant décimal sur 128 bits.
	e := int(((bitLen - 1) * 1233) >> 12)
	for e < 38 && u128Cmp(x, pow10U128[e+1]) >= 0 {
		e++
	}
	for e > 0 && u128Cmp(x, pow10U128[e]) < 0 {
		e--
	}

	if e < precision-1 {
		return u128Mul(x, pow10U128[precision-1-e]), uint64(e)
	}
	if e == precision-1 {
		return x, uint64(e)
	}
	shift := e - (precision - 1)
	d := pow10U128[shift]
	q, r := u128DivMod(x, d)
	// d <= 10^38 < 2^127 donc 2*r < 2^128 sans débordement.
	r2 := u128Lsh(r, 1)
	cmp := u128Cmp(r2, d)
	if cmp > 0 || (cmp == 0 && (q.lo&1) == 1) {
		q = u128Add1(q)
	}
	if u128Cmp(q, pow10U128[precision]) >= 0 {
		q = pow10U128[precision-1]
		e++
	}
	return q, uint64(e)
}

// appendMantissaExp formate la mantisse exacte q (10^(P-1) <= q < 10^P) et l'exposant e (>= 0) dans dst sans allocation.
func appendMantissaExp(dst []byte, q u128, e uint64, precision int) []byte {
	var digits [ExpMaxPrecision]byte
	qHi, qLo := u128DivU64(q, mantissaDiv18)
	hi := qHi.lo // q < 10^34 => qHi < 10^16 tient dans uint64
	lo := qLo
	for i := precision - 1; i >= 0; i-- {
		if precision-1-i < 18 {
			digits[i] = byte('0' + lo%10)
			lo /= 10
		} else {
			digits[i] = byte('0' + hi%10)
			hi /= 10
		}
	}
	dst = append(dst, digits[0])
	if precision > 1 {
		dst = append(dst, '.')
		dst = append(dst, digits[1:precision]...)
	}
	dst = append(dst, 'e', '+')
	if e < 10 {
		dst = append(dst, '0', byte('0'+e))
	} else {
		dst = strconv.AppendUint(dst, e, 10)
	}
	return dst
}

// AppendExpWords ajoute à dst la représentation exponentielle O(1) de l'entier non signé (words, bitLen) sans allocation.
// Retourne une erreur idiomatique si precision est hors [ExpMinPrecision, ExpMaxPrecision].
func AppendExpWords(dst []byte, words []uint64, bitLen uint64, precision int) ([]byte, error) {
	if precision < ExpMinPrecision || precision > ExpMaxPrecision {
		return dst, fmt.Errorf("fib: precision hors borne (%d..%d) : %d", ExpMinPrecision, ExpMaxPrecision, precision)
	}
	if bitLen == 0 {
		return append(dst, '0'), nil
	}
	if bitLen <= 128 {
		var x u128
		if len(words) > 0 {
			x.lo = words[0]
		}
		if len(words) > 1 {
			x.hi = words[1]
		}
		q, e := resolveU128Exp(x, bitLen, precision)
		return appendMantissaExp(dst, q, e, precision), nil
	}

	e0, _ := bits.Mul64(bitLen-1, log10TwoQ64)
	k := e0 - uint64(precision-1)
	if precision <= 24 && k < (uint64(1)<<32) {
		xLo := extractTop127Words(words, bitLen)
		if q, e, ok := tryFastIntervalExp(xLo, bitLen, e0, k, precision); ok {
			return appendMantissaExp(dst, q, e, precision), nil
		}
	}
	q, e := resolveGeneralIntervalExp(words, nil, bitLen, e0, k, precision)
	return appendMantissaExp(dst, q, e, precision), nil
}

// FormatExpWords rend la représentation exponentielle O(1) exacte (half-to-even) de l'entier représenté par (words, bitLen).
func FormatExpWords(words []uint64, bitLen uint64, precision int) (string, error) {
	var stack [64]byte
	b, err := AppendExpWords(stack[:0], words, bitLen, precision)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// AppendExpBig ajoute à dst la représentation exponentielle O(1) exacte (half-to-even) de x sans conversion base 10 de x.
// Retourne une erreur idiomatique si precision est hors borne ou si x < 0.
func AppendExpBig(dst []byte, x *big.Int, precision int) ([]byte, error) {
	if precision < ExpMinPrecision || precision > ExpMaxPrecision {
		return dst, fmt.Errorf("fib: precision hors borne (%d..%d) : %d", ExpMinPrecision, ExpMaxPrecision, precision)
	}
	if x == nil || x.Sign() == 0 {
		return append(dst, '0'), nil
	}
	if x.Sign() < 0 {
		return dst, fmt.Errorf("fib: FormatExpBig attend un entier non negatif")
	}
	bitLen := uint64(x.BitLen())
	raw := x.Bits()
	if bitLen <= 128 {
		var u u128
		if bits.UintSize == 64 {
			u.lo = uint64(raw[0])
			if len(raw) > 1 {
				u.hi = uint64(raw[1])
			}
		} else {
			w := bigTo3Words(x)
			u.lo, u.hi = w[0], w[1]
		}
		q, e := resolveU128Exp(u, bitLen, precision)
		return appendMantissaExp(dst, q, e, precision), nil
	}

	e0, _ := bits.Mul64(bitLen-1, log10TwoQ64)
	k := e0 - uint64(precision-1)
	if precision <= 24 && k < (uint64(1)<<32) {
		xLo := extractTop127Big(raw, bitLen)
		if q, e, ok := tryFastIntervalExp(xLo, bitLen, e0, k, precision); ok {
			return appendMantissaExp(dst, q, e, precision), nil
		}
	}
	q, e := resolveGeneralIntervalExp(nil, x, bitLen, e0, k, precision)
	return appendMantissaExp(dst, q, e, precision), nil
}

// FormatExpBig rend la représentation exponentielle O(1) exacte (half-to-even) de x sans conversion base 10 de x.
func FormatExpBig(x *big.Int, precision int) (string, error) {
	var stack [64]byte
	b, err := AppendExpBig(stack[:0], x, precision)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Package fib calcule les termes de la suite de Fibonacci en précision arbitraire (math/big) et en base 10^18 (NTT).
package fib

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"sync"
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

// base : un limbe décimal tient 18 chiffres. 10^18 laisse la place d'une retenue dans un uint64; 10^19 déborderait.
const (
	base       = 1_000_000_000_000_000_000
	baseDigits = 18
)

// digitsPerMille : chiffres par millier d'indices, car F(k) compte moins de 0,209·k + 1 chiffres (log10 φ = 0,20899…).
const digitsPerMille = 209

// nttFrom : indice mesuré à partir duquel fast et matrix basculent vers le moteur NTT base 2^32 en O(N log N)
// (mesuré : math/big Karatsuba mène jusqu'à ~1,5 M, NTT base 2^32 l'emporte au-delà).
const nttFrom = 1_500_000

// fibListTextCap borne le nombre de caractères de FibList(n) sur 128 bits sans débordement intermédiaire (seam 1 sans borne).
func fibListTextCap(n int) int {
	a, b := uint64(n), uint64(n)+1
	if a&1 == 0 {
		a >>= 1
	} else {
		b >>= 1
	}
	hi, lo := bits.Mul64(a, b)
	pHi, pLo := bits.Mul64(lo, digitsPerMille)
	hi2, lo2 := bits.Mul64(hi, digitsPerMille)
	top, c := bits.Add64(lo2, pHi, 0)
	hi2 += c
	if hi2 != 0 || top >= 1000 {
		return math.MaxInt
	}
	q, _ := bits.Div64(top, pLo, 1000)
	// Addition saturante : chaque retenue sortante (poids 2^64) force la saturation à math.MaxInt.
	extra, c1 := bits.Add64(uint64(n), uint64(n), 0)
	extra, c2 := bits.Add64(extra, 2, 0)
	total, c3 := bits.Add64(q, extra, 0)
	if c1 != 0 || c2 != 0 || c3 != 0 || total > uint64(math.MaxInt) {
		return math.MaxInt
	}
	return int(total)
}

// fibDecimalLimbCap borne le nombre de limbes base 10^18 de F(n+1) sans débordement intermédiaire.
func fibDecimalLimbCap(n int) int {
	u := uint64(n) + 2
	digits := (u/1000)*digitsPerMille + (u%1000)*digitsPerMille/1000
	limbs := digits/baseDigits + 3
	if limbs > uint64(math.MaxInt) {
		return math.MaxInt
	}
	return int(limbs)
}

// FibList rend F(0) … F(n) en chaînes décimales, toujours par l'algorithme iterative; elle refuse un indice négatif.
// Les termes sont additionnés directement en base 10^18 : aucune conversion binaire → décimal.
func FibList(n int) ([]string, error) {
	if n < 0 {
		return nil, fmt.Errorf("indice negatif : %d", n)
	}
	quadsOnce.Do(fillQuads)
	// Une réserve pour tout le texte, et des limbes pour F(n + 1), calculées sans débordement entier.
	var text strings.Builder
	text.Grow(fibListTextCap(n))
	size := fibDecimalLimbCap(n)
	a, b := make([]uint64, size), make([]uint64, size) // F(k) et F(k + 1), limbes de poids faible d'abord
	b[0] = 1
	la, lb := 1, 1 // limbes utilisés; les suivants de a restent à 0
	ends := make([]int, n+1)
	digits := make([]byte, 0, size*baseDigits) // le texte d'un terme, réservé pour le plus long
	for k := 0; ; k++ {
		digits = appendDecimal(digits[:0], a[:la])
		text.Write(digits)
		ends[k] = text.Len()
		if k == n {
			break
		}
		// a, b = b, a + b : a reçoit la somme sur place, puis les rôles s'échangent.
		carry := addLimbs(a, b[:lb]) // a[lb] est à 0 : a n'a jamais plus de limbes que b
		a, b, la, lb = b, a, lb, lb+int(carry)
	}
	// String() ne copie pas : les n + 1 termes sont des sous-chaînes du même tampon, sans allocation chacun.
	all, list := text.String(), make([]string, n+1)
	for k, start := 0, 0; k <= n; k++ {
		list[k], start = all[start:ends[k]], ends[k]
	}
	return list, nil
}

// addLimbs ajoute b à a sur place, limbe par limbe, et range la retenue finale (0 ou 1) dans a[len(b)], qu'elle rend aussi.
// À part pour que PERF-GO-5 en vise la retenue à 10^18, et assez courte pour rester inlinée (go build -gcflags=-m).
func addLimbs(a, b []uint64) (carry uint64) {
	_ = a[len(b)] // BCE : prouve au compilateur que a[i] est dans les bornes sur toute la boucle
	for i, y := range b {
		s := a[i] + y + carry
		carry = 0
		if s >= base {
			s -= base
			carry = 1
		}
		a[i] = s
	}
	a[len(b)] += carry
	return carry
}

// quads donne les quatre chiffres ASCII de 0000 à 9999, un par entrée : une recherche par quatre chiffres au lieu de
// quatre divisions. fillQuads le remplit au premier FibList ou DecimalTerm, pour que les autres commandes ne paient rien au démarrage.
var (
	quads     [10_000]uint32
	quadsOnce sync.Once
)

func fillQuads() {
	for i := range quads {
		quads[i] = uint32('0'+i/1000)<<24 | uint32('0'+i/100%10)<<16 | uint32('0'+i/10%10)<<8 | uint32('0'+i%10)
	}
}

// appendDecimal ajoute à dst le terme que représentent les limbes limbs (poids faible d'abord) : le limbe de tête tel
// quel, les autres sur 18 chiffres.
func appendDecimal(dst []byte, limbs []uint64) []byte {
	if len(limbs) == 0 {
		return append(dst, '0')
	}
	top := len(limbs) - 1
	dst = strconv.AppendUint(dst, limbs[top], 10)
	start := len(dst)
	// Les autres limbes s'écrivent sur place, dans une réserve prise d'un coup : pas d'append par limbe.
	dst = slices.Grow(dst, top*baseDigits)[:start+top*baseDigits]
	for i := top - 1; i >= 0; i-- {
		formatLimb18((*[baseDigits]byte)(dst[start:]), limbs[i])
		start += baseDigits
	}
	return dst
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
	// F(n) compte moins de 0,7·n bits (0,694·n); un mot de plus pour la retenue de Add.
	words := iterativeWordsCap(n)
	a := new(big.Int).SetBits(make([]big.Word, 0, words))
	b := new(big.Int).SetBits(make([]big.Word, 0, words)).SetInt64(1)
	for range n {
		a.Add(a, b) // a = F(k) + F(k + 1) = F(k + 2), puis les rôles s'échangent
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
	// Tampons big.Int réutilisés à chaque bit (préalloués dès n > 128) pour éliminer les réallocations sous le seuil NTT.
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
		// [[a,b],[b,c]]² = [[a²+b², b(a+c)], [b(a+c), b²+c²]] : trois carrés; b′ = a′ − c′ = a² − c² = b(a+c), car a − c = b.
		aa.Mul(pa, pa)
		bb.Mul(pb, pb)
		cc.Mul(pc, pc)
		pa.Add(&aa, &bb)
		pc.Add(&cc, &bb)
		pb.Sub(pa, pc)
		if n>>i&1 == 1 {
			// fois Q : [[a,b],[b,c]]·[[1,1],[1,0]] = [[a+b, a], [a, b]]; écrit dans pc, mort ici, puis permutation des pointeurs.
			pc.Add(pa, pb)
			pa, pb, pc = pc, pa, pb
		}
	}
	// Dernier bit : seul F(n), le coefficient b, est utile; ni c ni le reste de la matrice ne sont calculés.
	if n&1 == 0 {
		pa.Add(pa, pc)
		return new(big.Int).Mul(pa, pb) // b(a+c)
	}
	// Identité de Cassini : b² = ac - (-1)^k, donc F(2k+1) = a² + b² = a(a+c) - (-1)^k en un seul produit au lieu de deux carrés.
	pb.Add(pa, pc)
	res := new(big.Int).Mul(pa, pb)
	one := big.NewInt(1)
	if n>>1&1 == 0 { // k = n >> 1 est pair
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
	// Tampons big.Int sur la pile, réutilisés à chaque bit (préalloués dès n > 128) pour éliminer les réallocations.
	var a, c, sa, sc, odd big.Int
	if n > 128 {
		capW := iterativeWordsCap(n>>1) + 4
		a.SetBits(make([]big.Word, 0, capW))
		c.SetBits(make([]big.Word, 0, capW))
		sa.SetBits(make([]big.Word, 0, capW))
		sc.SetBits(make([]big.Word, 0, capW))
		odd.SetBits(make([]big.Word, 0, capW))
	}
	a.SetInt64(1) // F(1), F(0) : k = 1, le bit de poids fort de n
	pa, pc, psa, psc, podd := &a, &c, &sa, &sc, &odd
	two := big.NewInt(2)
	for i := bits.Len(uint(n)) - 2; i >= 1; i-- {
		// Formules de GMP : F(2k-1) = F(k)² + F(k-1)², F(2k+1) = 4F(k)² - F(k-1)² + 2(-1)^k, F(2k) = F(2k+1) - F(2k-1).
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
	// Dernier bit : seul F(n) est utile. F(2k) = F(k)(F(k) + 2F(k-1)); F(2k+1) = (2F(k) - F(k-1))(2F(k) + F(k-1)) + 2(-1)^k,
	// soit un produit au lieu de deux carrés : environ 30 % de moins pour cette étape à n = 999 999 (garde : PERF-GO-13).
	if n&1 == 0 {
		pc.Lsh(pc, 1)
		pc.Add(pa, pc)
		// Retourner un nouveau big.Int laisse les cinq tampons de boucle sur la pile.
		return new(big.Int).Mul(pa, pc)
	}
	// Sur place dans psa et pc, morts ici; nouveau big.Int au retour pour garder les tampons de boucle sur la pile.
	psa.Lsh(pa, 1)   // 2F(k)
	pc.Sub(psa, pc)  // 2F(k) - F(k-1) : jamais négatif, car F(k) >= F(k-1)
	psa.Lsh(psa, 1)  // 4F(k)
	psa.Sub(psa, pc) // 4F(k) - (2F(k) - F(k-1)) = 2F(k) + F(k-1)
	res := new(big.Int).Mul(pc, psa)
	if n>>1&1 == 0 { // k = n >> 1 est pair
		return res.Add(res, two)
	}
	return res.Sub(res, two)
}

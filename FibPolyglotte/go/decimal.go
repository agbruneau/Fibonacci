// Représentation décimale en base 10^18 (DecimalTerm) et streaming direct vers io.Writer sans matérialiser de string géante.
package fib

import (
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strconv"
)

// DecimalTerm représente un entier naturel de Fibonacci en limbes base 10^18 (poids faible d'abord, sans zéros de tête).
// Sa valeur zéro représente 0.
type DecimalTerm struct {
	limbs []uint64
}

// FibDecimal calcule F(n) directement en base 10^18 par algo (iterative, matrix ou fast), sans conversion binaire → décimal.
func FibDecimal(n int, algo string) (DecimalTerm, error) {
	if n < 0 {
		return DecimalTerm{}, fmt.Errorf("indice negatif : %d", n)
	}
	switch algo {
	case "iterative":
		return DecimalTerm{limbs: iterativeDecimal(n)}, nil
	case "matrix":
		return DecimalTerm{limbs: matrixLimbs(n, base)}, nil
	case "fast":
		return DecimalTerm{limbs: fastLimbs(n, base)}, nil
	}
	return DecimalTerm{}, fmt.Errorf("algorithme inconnu : %+q", algo)
}

// Equal dit si d et other représentent exactement le même entier.
func (d DecimalTerm) Equal(other DecimalTerm) bool {
	return slices.Equal(d.limbs, other.limbs)
}

// Digits rend le nombre exact de chiffres décimaux du terme.
func (d DecimalTerm) Digits() int {
	if len(d.limbs) == 0 {
		return 1
	}
	top := d.limbs[len(d.limbs)-1]
	n := 1
	for top >= 10 {
		top /= 10
		n++
	}
	return n + (len(d.limbs)-1)*baseDigits
}

// WriteTo écrit les chiffres ASCII du terme sur w par blocs de 64 Kio via quads (zéro string géante, jusqu'à 2,09 Go à 10B).
func (d DecimalTerm) WriteTo(w io.Writer) (int64, error) {
	if len(d.limbs) == 0 {
		n, err := w.Write(zeroDigit[:])
		return int64(n), err
	}
	quadsOnce.Do(fillQuads)
	// Tampon fixe de 64 Kio : amortit les appels à Write même si w n'est pas déjà tamponné.
	buf := make([]byte, 64<<10)
	top := len(d.limbs) - 1
	pos := len(strconv.AppendUint(buf[:0], d.limbs[top], 10))
	var written int64
	for i := top - 1; i >= 0; i-- {
		if pos+baseDigits > len(buf) {
			n, err := w.Write(buf[:pos])
			written += int64(n)
			if err != nil {
				return written, err
			}
			pos = 0
		}
		formatLimb18((*[baseDigits]byte)(buf[pos:]), d.limbs[i])
		pos += baseDigits
	}
	if pos > 0 {
		n, err := w.Write(buf[:pos])
		written += int64(n)
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// String rend la représentation décimale du terme (pour tests et petits indices; en CLI, préférer WriteTo).
func (d DecimalTerm) String() string {
	if len(d.limbs) == 0 {
		return "0"
	}
	quadsOnce.Do(fillQuads)
	dst := make([]byte, 0, d.Digits())
	return string(appendDecimal(dst, d.limbs))
}

// zeroDigit est un tableau statique constant d'un octet pour éviter une allocation sur DecimalTerm{}.WriteTo.
var zeroDigit = [1]byte{'0'}

// formatLimb18 écrit les 18 chiffres décimaux de x (< 10^18) dans dst par quatre lectures de quads déroulées.
func formatLimb18(dst *[baseDigits]byte, x uint64) {
	q := x / 10_000
	binary.BigEndian.PutUint32(dst[14:], quads[x-q*10_000])
	x = q
	q = x / 10_000
	binary.BigEndian.PutUint32(dst[10:], quads[x-q*10_000])
	x = q
	q = x / 10_000
	binary.BigEndian.PutUint32(dst[6:], quads[x-q*10_000])
	x = q
	q = x / 10_000
	binary.BigEndian.PutUint32(dst[2:], quads[x-q*10_000])
	pair := quads[q] // q < 100 : les deux octets bas de « 00xy » sont les deux chiffres de tête
	dst[0], dst[1] = byte(pair>>8), byte(pair)
}

// iterativeDecimal calcule F(n) en base 10^18 par additions sur place sans allouer par pas.
func iterativeDecimal(n int) []uint64 {
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []uint64{1}
	}
	size := fibDecimalLimbCap(n)
	a, b := make([]uint64, size), make([]uint64, size)
	b[0] = 1
	la, lb := 1, 1
	for range n {
		carry := addLimbs(a, b[:lb])
		a, b, la, lb = b, a, lb, lb+int(carry)
	}
	return trimLimbs(a[:la])
}

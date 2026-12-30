package cert

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"sync"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

const (
	binetPrec = 832

	ln2Hex          = "0x.b17217f7d1cf79abc9e3b39803f2f6af40f343267298b62d8a0d175b8baafa2be7b876206debac98559552fb4afa1b10ed2eae35c138214427573b291169b8253e96ca16224ae8c51acbda11317c387eb9ea9bc3b136603b256fa0ec7657f74b72ce87b19d6548cbp+0"
	log2PhiHex      = "0x.b1b9d68a8e53425de48fc7426f0c442820d63c23e0c56cb09b14c6aff5c5ce4eca8130f6a8cdaf54d6a4f85ab021bbe6502f5184485975552a6bd6e0c435558617ef18dedaf5e87e546b89a12de145a903f6ab24ef11ebd1abe84f6217aaa2ce42df204945d79728p+0"
	halfLog2FiveHex = "0x.949a784bcd1b8afe492bf6ff4dafdb4cd96c55fe37b3ad4e91b6ac8082e7859d06650fde9dd51f3a3e24beab63ad0bd61435ee480565ca54cff162cd4f603381f64f96c17d9b5d4dfee6c26b8f8c9bd0385e5f901cc2d1ac8e8f75775109530b8658c6dfea3eed71p+1"
)

type binetConstants struct {
	ln2          *big.Float
	log2Phi      *big.Float
	halfLog2Five *big.Float
}

var getBinetConstants = sync.OnceValue(func() binetConstants {
	return binetConstants{
		ln2:          mustParseBigFloatHex(ln2Hex),
		log2Phi:      mustParseBigFloatHex(log2PhiHex),
		halfLog2Five: mustParseBigFloatHex(halfLog2FiveHex),
	}
})

func mustParseBigFloatHex(s string) *big.Float {
	f, _, err := big.ParseFloat(s, 0, binetPrec, big.ToNearestEven)
	if err != nil {
		panic(fmt.Sprintf("cert: invalid hex constant: %v", err))
	}
	return f
}

// VerifyTopLimbsBinet validates Fibonacci topLimbs against exact values (n <= 93)
// or 832-bit high-precision Binet bounds for n in [94, MaxSupportedIndex].
func VerifyTopLimbsBinet(n, bitlen uint64, topLimbs []uint64) error {
	if n > MaxSupportedIndex {
		return fmt.Errorf("cert: index %d exceeds max %d", n, MaxSupportedIndex)
	}
	wantBitlen := ExactBitlen(n)
	if bitlen != wantBitlen {
		return fmt.Errorf("cert: bitlen %d != exact %d", bitlen, wantBitlen)
	}
	if n == 0 {
		if len(topLimbs) != 0 {
			return errors.New("cert: non-empty top limbs for F(0)")
		}
		return nil
	}
	if n <= 93 {
		want := FastDoublingMod2Pow64W(n, 1)[0]
		if len(topLimbs) != 1 || topLimbs[0] != want {
			return fmt.Errorf("cert: exact top limb mismatch for F(%d)", n)
		}
		return nil
	}
	return verifyBinetRange(n, bitlen, topLimbs, false)
}

// VerifyLucasTopLimbsBinet validates Lucas topLimbs against exact 1-limb values
// (n <= 92, where L(92) < 2^64) or 832-bit Binet bounds for n in [93, MaxSupportedIndex].
func VerifyLucasTopLimbsBinet(n, bitlen uint64, topLimbs []uint64) error {
	if n > MaxSupportedIndex {
		return fmt.Errorf("cert: index %d exceeds max %d", n, MaxSupportedIndex)
	}
	wantBitlen := ExactBitlenLucas(n)
	if bitlen != wantBitlen {
		return fmt.Errorf("cert: lucas bitlen %d != exact %d", bitlen, wantBitlen)
	}
	if n <= 92 {
		want := FastDoublingLucasMod2Pow64W(n, 1)[0]
		if len(topLimbs) != 1 || topLimbs[0] != want {
			return fmt.Errorf("cert: exact top limb mismatch for L(%d)", n)
		}
		return nil
	}
	return verifyBinetRange(n, bitlen, topLimbs, true)
}

func verifyBinetRange(n, bitlen uint64, topLimbs []uint64, lucas bool) error {
	totalLimbs := fibc.LimbsCount(bitlen)
	if len(topLimbs) == 0 || len(topLimbs) > fibc.BoundaryLimbWindow || uint64(len(topLimbs)) > totalLimbs {
		return fmt.Errorf("cert: invalid top limbs count %d for total limbs %d", len(topLimbs), totalLimbs)
	}
	expectedTopBits := bitlen - 64*(totalLimbs-1)
	if uint64(bits.Len64(topLimbs[len(topLimbs)-1])&0x7f) != expectedTopBits {
		return errors.New("cert: top limb bit length mismatch")
	}

	consts := getBinetConstants()
	nFloat := new(big.Float).SetPrec(binetPrec).SetUint64(n)
	log2Val := new(big.Float).SetPrec(binetPrec).Mul(nFloat, consts.log2Phi)
	if !lucas {
		log2Val.Sub(log2Val, consts.halfLog2Five)
	}

	intPart := new(big.Float).SetPrec(binetPrec).SetUint64(bitlen - 1)
	frac := new(big.Float).SetPrec(binetPrec).Sub(log2Val, intPart)
	scaled := exp2BigFloat(frac, consts.ln2)

	skipped := totalLimbs - uint64(len(topLimbs))
	shiftExp := int(((bitlen - 1) - 64*skipped) & 0x3ff)
	scaled.SetMantExp(scaled, shiftExp)

	gotInt := limbsToBigInt(topLimbs)
	if skipped == 0 {
		half := new(big.Float).SetPrec(binetPrec).SetMantExp(new(big.Float).SetPrec(binetPrec).SetUint64(1), -1)
		rounded, _ := new(big.Float).SetPrec(binetPrec).Add(scaled, half).Int(nil)
		if gotInt.Cmp(rounded) != 0 {
			return fmt.Errorf("cert: top limbs do not match exact Binet value for n=%d", n)
		}
		return nil
	}

	eps := new(big.Float).SetPrec(binetPrec).SetMantExp(new(big.Float).SetPrec(binetPrec).SetUint64(1), -120)
	loInt, _ := new(big.Float).SetPrec(binetPrec).Sub(scaled, eps).Int(nil)
	hiInt, _ := new(big.Float).SetPrec(binetPrec).Add(scaled, eps).Int(nil)
	if gotInt.Cmp(loInt) < 0 || gotInt.Cmp(hiInt) > 0 {
		return fmt.Errorf("cert: top limbs outside Binet enclosure for n=%d", n)
	}
	return nil
}

func exp2BigFloat(frac, ln2 *big.Float) *big.Float {
	const reduceShift = 10
	x := new(big.Float).SetPrec(binetPrec).Mul(frac, ln2)
	y := new(big.Float).SetPrec(binetPrec).SetMantExp(x, -reduceShift)

	sum := new(big.Float).SetPrec(binetPrec).SetUint64(1)
	term := new(big.Float).SetPrec(binetPrec).SetUint64(1)
	denom := new(big.Float).SetPrec(binetPrec)
	for k := uint64(1); k <= 80; k++ {
		term.Mul(term, y)
		denom.SetUint64(k)
		term.Quo(term, denom)
		sum.Add(sum, term)
		if term.MantExp(nil) < -binetPrec-16 {
			break
		}
	}
	for range reduceShift {
		sum.Mul(sum, sum)
	}
	return sum
}

func limbsToBigInt(limbs []uint64) *big.Int {
	be := make([]byte, len(limbs)*8)
	for i, w := range limbs {
		off := (len(limbs) - 1 - i) * 8
		binary.BigEndian.PutUint64(be[off:off+8], w)
	}
	return new(big.Int).SetBytes(be)
}

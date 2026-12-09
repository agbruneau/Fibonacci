// Package fibcapi provides O(1)-RAM FIBC v1 / zstd streaming inspection,
// exact O(1) scientific notation formatting from top limbs, bounded decimal
// decoding, and os.Root-confined file access for the Fibonacci Cockpit.
package fibcapi

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"os"
	"strconv"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

const (
	// DefaultSciPrecision is the default number of significant digits in O(1) scientific notation.
	DefaultSciPrecision = 7
	// MinSciPrecision is the minimum allowed precision for FormatSciFromWindow.
	MinSciPrecision = 1
	// MaxSciPrecision is the maximum allowed precision for FormatSciFromWindow.
	MaxSciPrecision = 34

	// log10TwoFrac64 is floor(log10(2) * 2^64) = 0x4d104d427de7fbcc.
	log10TwoFrac64 uint64 = 0x4d104d427de7fbcc
)

// Exported sentinel errors for fibcapi callers (API handlers and adapters).
var (
	ErrInvalidPrecision   = errors.New("fibcapi: precision must be in [1, 34]")
	ErrInvalidFormat      = errors.New("fibcapi: invalid FIBC format")
	ErrVerifyFailed       = errors.New("fibcapi: FIBC verification failed")
	ErrUploadTooLarge     = errors.New("fibcapi: stream exceeds maximum allowed size")
	ErrTooManyFrames      = errors.New("fibcapi: stream exceeds maximum frame limit")
	ErrDecimalCapExceeded = errors.New("fibcapi: bitlen exceeds bounded decimal cap (65536)")
	ErrInvalidFileID      = errors.New("fibcapi: invalid file identifier")
	ErrSymlinkRejected    = errors.New("fibcapi: symbolic links are not allowed")
	ErrInvalidScope       = errors.New("fibcapi: invalid file scope")
	ErrTimeout            = errors.New("fibcapi: operation timed out")
)

// ErrorCodeOf maps a fibcapi error to its normalized cockpit config.ErrorCode.
func ErrorCodeOf(err error) config.ErrorCode {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ErrUploadTooLarge):
		return config.ErrUploadTooLarge
	case errors.Is(err, ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return config.ErrTimeout
	case errors.Is(err, context.Canceled):
		return config.ErrCanceled
	case errors.Is(err, ErrSymlinkRejected):
		return config.ErrForbidden
	case errors.Is(err, ErrVerifyFailed), errors.Is(err, ErrTooManyFrames):
		return config.ErrVerifyFailed
	case errors.Is(err, ErrInvalidPrecision), errors.Is(err, ErrDecimalCapExceeded),
		errors.Is(err, ErrInvalidFileID), errors.Is(err, ErrInvalidScope),
		errors.Is(err, ErrInvalidFilter):
		return config.ErrUsage
	case errors.Is(err, ErrInvalidFormat):
		return config.ErrVerifyFailed
	case errors.Is(err, os.ErrNotExist):
		return config.ErrNotFound
	default:
		return config.ErrRuntimeIO
	}
}

// ValidateSciPrecision verifies that precision is in [1, 34].
func ValidateSciPrecision(precision int) error {
	if precision < MinSciPrecision || precision > MaxSciPrecision {
		return fmt.Errorf("%w (got %d)", ErrInvalidPrecision, precision)
	}
	return nil
}

// FormatSciFromWindow computes the canonical O(1) scientific notation directly
// from bitlen and the top limbs window [limbs[L-k], ..., limbs[L-1]] (LSW->MSW),
// using half-to-even rounding, carry rollover (9.999... -> 1.000...e+(exp+1)),
// zero float64 arithmetic, and zero full base-10 conversion.
//
// Contract (100% parity with FibCPU, FibPolyglotte, and FibGPU):
//   - bitlen == 0 -> "0"
//   - bitlen > 0, precision == 1 -> "<d>e+<exp>" (exp >= 2 digits)
//   - bitlen > 0, precision > 1  -> "<d>.<P-1 digits>e+<exp>" (exp >= 2 digits)
func FormatSciFromWindow(bitlen uint64, topLimbs []uint64, precision int) (string, error) {
	if err := ValidateSciPrecision(precision); err != nil {
		return "", err
	}
	if bitlen == 0 {
		if len(topLimbs) > 0 {
			return "", fmt.Errorf("%w: non-empty top limbs window for zero bitlen", ErrInvalidFormat)
		}
		return "0", nil
	}
	if len(topLimbs) == 0 {
		return "", fmt.Errorf("%w: empty top limbs window for non-zero bitlen %d", ErrInvalidFormat, bitlen)
	}

	totalLimbs := (bitlen-1)/64 + 1
	winLen := uint64(len(topLimbs))
	if winLen > totalLimbs {
		return "", fmt.Errorf("%w: top limbs window length %d exceeds total limbs %d", ErrInvalidFormat, winLen, totalLimbs)
	}
	topLimb := topLimbs[len(topLimbs)-1]
	if topLimb == 0 {
		return "", fmt.Errorf("%w: leading zero top limb for bitlen %d", ErrInvalidFormat, bitlen)
	}
	actualBitlen := 64*(totalLimbs-1) + uint64(bits.Len64(topLimb))
	if actualBitlen != bitlen {
		return "", fmt.Errorf("%w: top limb bitlen %d does not match declared bitlen %d", ErrInvalidFormat, actualBitlen, bitlen)
	}

	skippedLimbs := totalLimbs - winLen
	if skippedLimbs == 0 && bitlen <= 128 {
		var hi uint64
		if len(topLimbs) >= 2 {
			hi = topLimbs[1]
		}
		return formatSciU128(u128{hi: hi, lo: topLimbs[0]}, precision), nil
	}

	if s, ok := trySciWindow(topLimbs, skippedLimbs, bitlen, 128, 4, precision); ok {
		return s, nil
	}
	if s, ok := trySciWindow(topLimbs, skippedLimbs, bitlen, 256, 6, precision); ok {
		return s, nil
	}
	if s, ok := trySciWindow(topLimbs, skippedLimbs, bitlen, 512, 10, precision); ok {
		return s, nil
	}

	// If all limbs fit inside the <= 512-bit window, an unresolved interval can
	// only occur on an exact half-integer tie; break the tie exactly on <= 8 limbs.
	if skippedLimbs == 0 && bitlen <= 512 {
		return formatSciExactSmallWindow(topLimbs, precision), nil
	}
	return "", fmt.Errorf("%w: sci interval ambiguous for bitlen=%d precision=%d", ErrInvalidFormat, bitlen, precision)
}

// u128 represents an unsigned 128-bit integer without heap allocations.
type u128 struct {
	hi uint64
	lo uint64
}

func (a u128) cmp(b u128) int {
	if a.hi != b.hi {
		if a.hi < b.hi {
			return -1
		}
		return 1
	}
	if a.lo != b.lo {
		if a.lo < b.lo {
			return -1
		}
		return 1
	}
	return 0
}

func (a u128) add(b u128) u128 {
	lo, carry := bits.Add64(a.lo, b.lo, 0)
	hi, _ := bits.Add64(a.hi, b.hi, carry)
	return u128{hi: hi, lo: lo}
}

func (a u128) sub(b u128) u128 {
	lo, borrow := bits.Sub64(a.lo, b.lo, 0)
	hi, _ := bits.Sub64(a.hi, b.hi, borrow)
	return u128{hi: hi, lo: lo}
}

func (a u128) mul(b u128) u128 {
	hi, lo := bits.Mul64(a.lo, b.lo)
	hi += a.hi*b.lo + a.lo*b.hi
	return u128{hi: hi, lo: lo}
}

func (a u128) lsh1() u128 {
	return u128{hi: (a.hi << 1) | (a.lo >> 63), lo: a.lo << 1}
}

func (a u128) rsh1() u128 {
	return u128{hi: a.hi >> 1, lo: (a.lo >> 1) | (a.hi << 63)}
}

func (a u128) bitLen() int {
	if a.hi != 0 {
		return 64 + bits.Len64(a.hi)
	}
	return bits.Len64(a.lo)
}

func (a u128) divMod10() (quot u128, rem uint64) {
	qHi, rHi := bits.Div64(0, a.hi, 10)
	qLo, rLo := bits.Div64(rHi, a.lo, 10)
	return u128{hi: qHi, lo: qLo}, rLo
}

func (a u128) divMod(d u128) (q, r u128) {
	if a.cmp(d) < 0 {
		return u128{}, a
	}
	if d.hi == 0 {
		qHi, rHi := bits.Div64(0, a.hi, d.lo)
		qLo, rLo := bits.Div64(rHi, a.lo, d.lo)
		return u128{hi: qHi, lo: qLo}, u128{lo: rLo}
	}
	nBits := a.bitLen()
	for bit := nBits - 1; bit >= 0; bit-- {
		r = r.lsh1()
		if bit >= 64 {
			r.lo |= (a.hi >> uint(bit-64)) & 1
		} else {
			r.lo |= (a.lo >> uint(bit)) & 1
		}
		if r.cmp(d) >= 0 {
			r = r.sub(d)
			if bit >= 64 {
				q.hi |= uint64(1) << uint(bit-64)
			} else {
				q.lo |= uint64(1) << uint(bit)
			}
		}
	}
	return q, r
}

var pow10U128 = initPow10U128()

func initPow10U128() [39]u128 {
	var t [39]u128
	t[0] = u128{lo: 1}
	ten := u128{lo: 10}
	for i := 1; i < len(t); i++ {
		t[i] = t[i-1].mul(ten)
	}
	return t
}

func formatSciU128(x u128, precision int) string {
	if x.hi == 0 && x.lo == 0 {
		return "0"
	}
	bl := uint64(x.bitLen())
	e, _ := bits.Mul64(bl-1, log10TwoFrac64)
	for e+1 < uint64(len(pow10U128)) && x.cmp(pow10U128[e+1]) >= 0 {
		e++
	}
	for e > 0 && x.cmp(pow10U128[e]) < 0 {
		e--
	}

	pMinus1 := uint64(precision - 1)
	var mant u128
	switch {
	case e < pMinus1:
		mant = x.mul(pow10U128[pMinus1-e])
	case e == pMinus1:
		mant = x
	default:
		d := pow10U128[e-pMinus1]
		q, r := x.divMod(d)
		twoR := r.lsh1()
		cmp := twoR.cmp(d)
		if cmp > 0 || (cmp == 0 && (q.lo&1) == 1) {
			q = q.add(u128{lo: 1})
		}
		if q.cmp(pow10U128[precision]) == 0 {
			q = pow10U128[precision-1]
			e++
		}
		mant = q
	}
	return formatSciMantissa(mant, e, precision)
}

func formatSciMantissa(mant u128, exp uint64, precision int) string {
	var digits [MaxSciPrecision]byte
	cur := mant
	for i := precision - 1; i >= 0; i-- {
		var rem uint64
		cur, rem = cur.divMod10()
		digits[i] = byte('0' + rem)
	}

	var buf [MaxSciPrecision + 32]byte
	pos := 0
	buf[pos] = digits[0]
	pos++
	if precision > 1 {
		buf[pos] = '.'
		pos++
		copy(buf[pos:], digits[1:precision])
		pos += precision - 1
	}
	buf[pos] = 'e'
	buf[pos+1] = '+'
	pos += 2

	if exp < 10 {
		buf[pos] = '0'
		buf[pos+1] = byte('0' + exp)
		pos += 2
		return string(buf[:pos])
	}
	expBytes := strconv.AppendUint(buf[:pos], exp, 10)
	return string(expBytes)
}

func formatSciExactSmallWindow(topLimbs []uint64, precision int) string {
	x := bigIntFromUint64Slice(topLimbs)
	bl := uint64(x.BitLen())
	e, _ := bits.Mul64(bl-1, log10TwoFrac64)
	pE := pow10BigInt(e)
	ten := big.NewInt(10)
	pEp1 := new(big.Int).Mul(pE, ten)
	for x.Cmp(pEp1) >= 0 {
		e++
		pE = pEp1
		pEp1 = new(big.Int).Mul(pE, ten)
	}
	for e > 0 && x.Cmp(pE) < 0 {
		e--
		pE = pow10BigInt(e)
	}

	pMinus1 := uint64(precision - 1)
	if e <= pMinus1 {
		scaled := new(big.Int).Mul(x, pow10BigInt(pMinus1-e))
		return formatSciMantissa(bigIntToU128(scaled), e, precision)
	}

	d := pow10BigInt(e - pMinus1)
	q, r := new(big.Int).QuoRem(x, d, new(big.Int))
	twoR := new(big.Int).Lsh(r, 1)
	cmp := twoR.Cmp(d)
	if cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
		q.Add(q, big.NewInt(1))
	}
	mant := bigIntToU128(q)
	if mant.cmp(pow10U128[precision]) == 0 {
		mant = pow10U128[precision-1]
		e++
	}
	return formatSciMantissa(mant, e, precision)
}

func bigIntFromUint64Slice(limbs []uint64) *big.Int {
	val := new(big.Int)
	word := new(big.Int)
	for i := len(limbs) - 1; i >= 0; i-- {
		val.Lsh(val, 64)
		word.SetUint64(limbs[i])
		val.Add(val, word)
	}
	return val
}

func bigIntToU128(v *big.Int) u128 {
	var buf [16]byte
	v.FillBytes(buf[:])
	return u128{
		hi: binary.BigEndian.Uint64(buf[0:8]),
		lo: binary.BigEndian.Uint64(buf[8:16]),
	}
}

func pow10BigInt(exp uint64) *big.Int {
	res := big.NewInt(1)
	base := big.NewInt(10)
	e := exp
	for e > 0 {
		if e&1 == 1 {
			res.Mul(res, base)
		}
		e >>= 1
		if e > 0 {
			base.Mul(base, base)
		}
	}
	return res
}

type pow10Entry struct {
	mant  [10]uint64
	exp2  int64
	exact bool
}

// pow10Table2J holds 10^(2^j) for j in [0, 39] at 640-bit normalized floor precision.
var pow10Table2J = [40]pow10Entry{
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0xa000000000000000}, 4, true},
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0xc800000000000000}, 7, true},
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x9c40000000000000}, 14, true},
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0xbebc200000000000}, 27, true},
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x8e1bc9bf04000000}, 54, true},
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0xf020000000000000, 0x9dc5ada82b70b59d}, 107, true},
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x50f8080000000000, 0x3cbf6b71c76b25fb, 0xc2781f49ffcfa6d5}, 213, true},
	{[10]uint64{0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x0000000000000000, 0x424ba54f80400000, 0x0bc3c54e3f40f7e6, 0x0234f3fd7b08dd39, 0xc66f336c36b10137, 0x93ba47c980e98cdf}, 426, true},
	{[10]uint64{0xcf80200000000000, 0x33ee57da70eb7305, 0xca18c242a5f0fb1b, 0xbb01f9e94dce0d7b, 0xccd604d64e2ddab2, 0x5a6b43a2a6c495b8, 0xae780c7fea81c788, 0x851e4cbf3de2f98a, 0xddbb901b98feeab7, 0xaa7eebfb9df9de8d}, 851, true},
	{[10]uint64{0x9994e2bd75fd1f6d, 0x261fe034af3fe38a, 0x07cafb1af42d48c9, 0x549d5d6f25948477, 0x74a24bbae09b3399, 0x0b9a1d7d634df2d8, 0x422d38ea3584cde4, 0x9c6583981d134cba, 0xcc655c54bc5058f8, 0xe319a0aea60e91c6}, 1701, false},
	{[10]uint64{0x5480643ee80d7eaa, 0x52a22f1246e7f13b, 0xd78016e010459004, 0x8187a351927d3cc8, 0x4a9cf154d24daa37, 0x253069a5c329f9af, 0xd6f4b6d27bd1c61c, 0x526b988275249b0f, 0x650d3d28f18b50ce, 0xc976758681750c17}, 3402, false},
	{[10]uint64{0x53b7d77cd8c6be71, 0x836230af908b40a7, 0x22771e50f30278c9, 0x928e61d08e2d6942, 0x1b93cf2ee5ca6f7e, 0x8b21c11eb962b1b6, 0x77154ce2bcba1964, 0x6a3197bbebe3034f, 0xa74d28ce329ace52, 0x9e8b3b5dc53d5de4}, 6804, false},
	{[10]uint64{0x50376d8dc86bf968, 0x427aba16a9ee9d72, 0x8092c808df0f983a, 0x2db0d164ea315c84, 0xea38aac7e917a569, 0xfff0d1d2e18469b1, 0xdd5cf7c945f22a3f, 0x65761fb2444e2267, 0xc94c153f804a4a92, 0xc46052028a20979a}, 13607, false},
	{[10]uint64{0x479adb9c174df73f, 0x441cd8b0460d2abf, 0x35fbdab262df61c0, 0xd54759925092b445, 0x0c3f77471b93102a, 0x98ab274a132284c8, 0x412e0901a7bb6c7d, 0x072b211aceb5055e, 0x0c7c2892305f4e12, 0x96a3a1d17faf211a}, 27214, false},
	{[10]uint64{0x9c5cbbb6d014e5bc, 0xdf384b6dad804ce9, 0xbf9b9037ac0f1c00, 0x9984733ae85f4836, 0x2b5b0598d235b819, 0xa23cb61d4e761864, 0x7c4f561e933c14d4, 0xeea4a43b2888144a, 0x6226e1134dc6c888, 0xb1485471f16603b5}, 54427, false},
	{[10]uint64{0x963c29b9655554e3, 0xa48e089a8b707cbc, 0x4b807ea36d1934f3, 0x3dd8ece4f5b52fd5, 0x962356cdefe0ea0f, 0x26ff6a4c606cf3f9, 0x00ba376f07afc6c5, 0xa3a3210f13afdf93, 0xb3c1068fdbaa558b, 0xf58a326a5783a749}, 108853, false},
	{[10]uint64{0xb0062e3592d64529, 0x6756a3ee7e4e2d09, 0xb97d115cc45c39a9, 0x0b783161dd0b904d, 0x3113f680b5b060fb, 0x50d4a3d75514e6a8, 0x0c03d8b3134c5b9e, 0x4ba19289c718ebe1, 0x71cf55536ae2e412, 0xeb81cf19f0160e7f}, 217706, false},
	{[10]uint64{0xf334f95124a39f9f, 0xe369ffacc898cdbb, 0x9410500921eeea49, 0x32d368da6306f6a1, 0x4f411a904733b27c, 0xbd165810b2181f41, 0x741442da159de9aa, 0x1cd54215cfa3bc72, 0x084da5a21ee8580d, 0xd8a7940bfe7769bd}, 435412, false},
	{[10]uint64{0x5598677b58137885, 0x5fb0ea88970c18dc, 0xc8822f58eefba841, 0x9143c3d1af4579ca, 0xa5943f6f1d015a17, 0x2ec9e02d62d75239, 0xd391e3b3292701d8, 0xf662839762ea5dc8, 0xe01ab22ec1c080a6, 0xb75b3786baad6104}, 870824, false},
	{[10]uint64{0xc71d6a88c7b858e2, 0xcf1a37e0a1f03a55, 0xe34e191a63b1e4bb, 0x3e81dd8c2758db81, 0x68bc4862ab1856ed, 0x11aa6e24412496d1, 0x75dd3ccda6e2ff6c, 0x7c8bc2d930803234, 0x672f8d86f5c3f7ea, 0x835389e324b7c316}, 1741648, false},
	{[10]uint64{0xa666d1a03de9f3c0, 0x9df15f751bc80ea0, 0x0074c8e46b9db55b, 0xe40df3c2526cae95, 0x6767b837c3c3e5d9, 0x0e41438b846cf140, 0x7e8105a1f75b0e54, 0xf3b04ad448277f26, 0x802f75412922cc45, 0x86bd34c256458f50}, 3483295, false},
	{[10]uint64{0xdc079f00ed6f386b, 0x7f38acc7078dc70c, 0x59f471f1ad14d2e6, 0xe19d87267c4b7a13, 0x88fcb770db846df6, 0x47f429b123707f60, 0xb3b65c47342a13ac, 0x6b770ccd9d7b65fc, 0x078f5c33212ebf2b, 0x8dd53e24c84776a2}, 6966589, false},
	{[10]uint64{0x409d6f0c3198123d, 0xc387033a3c293cc5, 0x588079f28d0af0cb, 0xfa386d0af11d0c68, 0xf4ff9d2c44c50ee1, 0x9b001e726b550358, 0x1fc7f1037c41ec5a, 0x5e7e637731b66934, 0xe8682d57028ebfdd, 0x9d293029f9d3abca}, 13933177, false},
	{[10]uint64{0x87b8e6579b639eac, 0xea49e7fde88e5325, 0x1a89ca24d4786d41, 0x0c571ef435334429, 0x684028b47ee0c458, 0x52a08399ffad5af9, 0x9d7096c7f5931eeb, 0x31b4e55be541c7d7, 0x842994ac3a7f0e40, 0xc0f71767e5ded62a}, 27866353, false},
	{[10]uint64{0x621e00b449f49d44, 0xffe7d944047e47e1, 0xb30c4444502715fa, 0x8a40a3d6044483fc, 0xc045f4d8fa7ff98c, 0x364b6bd006db10e5, 0xa1d21c01ca6076f8, 0xd308a9f0af9b56fc, 0xde7dce55439ec3c6, 0x9173919a056faab9}, 55732706, false},
	{[10]uint64{0x01807898445f265e, 0x9de9c078f1d4ff54, 0xba7ef850a72b6da7, 0x804f9e0c5a42624e, 0x1da16fe506a7306c, 0xd2ecae6514bb34f6, 0xc422ed863a96818b, 0x0099d93c6a2fe470, 0xf5cbd79dd8115a6a, 0xa5483e393ab27119}, 111465411, false},
	{[10]uint64{0x857f7551cd9c6bba, 0xb647780de1259d42, 0x279cc021258cb477, 0x8badea86647ba39f, 0xd1561913fe3da96d, 0x5839ce368db52090, 0xd5f4fe90080dd45d, 0xbefbb783ddfb4c63, 0x6a4e9db45ff0f81a, 0xd56c6931a9f59ec9}, 222930821, false},
	{[10]uint64{0xcdd2b02550554ed9, 0xe778184da04488c5, 0x0adfcd7af0ea60e6, 0x561f60b04588f306, 0x768f949e024fb446, 0x629cf4999c039dd5, 0xa6043f2e7ba187d1, 0x665437e408132aa3, 0x21f6be61a5acca51, 0xb1ed94f591f3e887}, 445861642, false},
	{[10]uint64{0x445bc4a83dd2412f, 0xd64a76c9e1c5aa86, 0xeb737589d14fc36c, 0xddd67f3b8b6a9e60, 0x44a1bfeb8bbb0175, 0xcbd754569def6812, 0x4014370b697ce650, 0x577dc17bc51d745e, 0x38333bb05d10664c, 0xf754c8f17260c2f4}, 891723283, false},
	{[10]uint64{0x7f3cdc0a7ec76939, 0x307cb60debde2e42, 0x10e7b8ae6f1df364, 0x75ac979fb35e7454, 0x7e0f09378e275e77, 0xa909d876599eccaa, 0xee5e8ee9e9083227, 0xf745eb5a01133b5d, 0xf29eb8a3aabb8161, 0xeef4b7d666e3ee22}, 1783446566, false},
	{[10]uint64{0x2a027a8d4499af15, 0x88ef1a23dc57c310, 0x4e3ac7f911bcdd16, 0x2b928810220c2dad, 0x8f050dca66b87e49, 0xb11195d542fcd1c1, 0x3b036dc9b508146a, 0xa4b3c640be17a887, 0xfaa023e0df9e8a3c, 0xdf0befc19c082bf0}, 3566893132, false},
	{[10]uint64{0x842a29db3b2acb1f, 0xfd1bd3cc10a75193, 0xa9c1487d8f25d0a7, 0x56e82c1fe3ebe9d3, 0xd69a36e4ce2c1ca5, 0x095c6a4f21ac4773, 0x123eede42db37f11, 0xb79633350314c2f0, 0x80d0b3663b6b13d5, 0xc255cc41c904b905}, 7133786264, false},
	{[10]uint64{0xe80b033d47653ba7, 0x9deec78bf4f0267b, 0x3090da2ec6883fbc, 0x0dfcec761fd1a105, 0x1d7dd8d61578d1a5, 0xc6cb4a5d7680bcc1, 0x286826df3befabd3, 0xfaea606082d7059e, 0x6e02ff370e047c4f, 0x93862654fb538ed6}, 14267572528, false},
	{[10]uint64{0x4dbcbb563ffb45af, 0xd52a0a3c566e5fdd, 0x5cd6190e28acee47, 0x7369cb023324bd86, 0xe675fac7806d1d26, 0x53cb087ae5b71fc1, 0x37cba19f3dcd3f8f, 0xd0aec95040b6f2e2, 0xfd99edf7cfdee79e, 0xaa06aca37eacd0ac}, 28535145055, false},
	{[10]uint64{0x83d739325cc78c3e, 0x1d16500bbb6a37eb, 0x1529a3487842cf52, 0xe2ecab0862d71d05, 0xae1f9744c98edb4a, 0xb4a19b9161eb0265, 0x9f64f70c03a2a10a, 0x402a36e7c3aba9c8, 0xa02a2cd2db5b621f, 0xe1d9baeb60a71fc4}, 57070290109, false},
	{[10]uint64{0xe229a4f14dfaef5e, 0xbf7f9f790ee8eb27, 0x08ada01b858f26a6, 0xdb4706cace863685, 0x2400239d481f8ba0, 0xb20e2691dc715fcb, 0x6754354658c39fe5, 0x4763b87d69f99eac, 0xee5d7af3e83903bb, 0xc74073c02b6a8208}, 114140580218, false},
	{[10]uint64{0xb19da2284ed52ba8, 0x2766990254703a30, 0xf907ee7adef1785c, 0x4b81f81ecc20687a, 0xeb2f7a4126aacbd4, 0xd291017b2e2cbb22, 0x3628446407c1dffd, 0x0c29660e6747a7af, 0xbf008b7127322fed, 0x9b15442ed7eb82ad}, 228281160436, false},
	{[10]uint64{0xf5d15784adee98e0, 0x325badaaad1f9ae9, 0xcd18d9e5797e5042, 0x77cbab3e23265d37, 0xd67fdd8a11046019, 0xf7a43ecb03986bfb, 0x825eb7dfca54ac19, 0xfb1d7af79634ca39, 0x83f16207b1a3ddc3, 0xbbe584a9f69f1052}, 456562320871, false},
	{[10]uint64{0x387023e77d844e58, 0xe24c4d2d6fde6870, 0xd1989aa233e02346, 0x55ca8e1f347114df, 0xbf60f739ed5e7540, 0xc5fc3b3ba931fbe8, 0x7a16d7f4a44d954c, 0x1e6384eda8b4bf4a, 0x54d16e479e32cbd6, 0x89e91d96eb1f5197}, 913124641742, false},
	{[10]uint64{0x9ba14c014719983a, 0xa7ce2b1fb042c1f2, 0xeeea2f874ffb6697, 0x8677c3b9a8785032, 0x2a931758c40accc6, 0x1e593719101bf9f5, 0x19c0c41f39fdef90, 0x0578a023fd7ef250, 0xeec5eee5e0f3e972, 0x9496abe4cf961d27}, 1826249283483, false},
}

// invPow10Table2J holds 10^(-2^j) for j in [0, 39] at 640-bit normalized floor precision.
var invPow10Table2J = [40]pow10Entry{
	{[10]uint64{0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc}, -3, false},
	{[10]uint64{0x0a3d70a3d70a3d70, 0x70a3d70a3d70a3d7, 0xd70a3d70a3d70a3d, 0x3d70a3d70a3d70a3, 0xa3d70a3d70a3d70a, 0x0a3d70a3d70a3d70, 0x70a3d70a3d70a3d7, 0xd70a3d70a3d70a3d, 0x3d70a3d70a3d70a3, 0xa3d70a3d70a3d70a}, -6, false},
	{[10]uint64{0x36113404ea4a8c15, 0x71758e219652bd3c, 0x31f8a0902de00d1b, 0xaacd9e83e425aee6, 0x0f27bb2fec56d5cf, 0x923a29c779a6b50b, 0x67381d7dbf487fcb, 0xc154c985f06f6944, 0xd3c36113404ea4a8, 0xd1b71758e219652b}, -13, false},
	{[10]uint64{0xf289cac489dd3900, 0xb5d437d025f2addc, 0x94406951a83e4d17, 0x55091bdd8125039a, 0x8dd947039f9cbde6, 0x5705755fd37a3b04, 0x7068f3b46d2f8350, 0x3d4d3d758161697c, 0xfdc20d2b36ba7c3d, 0xabcc77118461cefc}, -26, false},
	{[10]uint64{0x04093289cd450e52, 0x56f524448ae28440, 0x9c549671fcf03cb3, 0xb82b4f8baffdb8f6, 0x858294ca267ae62d, 0xd6e012cf7fa7cf42, 0x23ccd3484db670aa, 0xbf716c1add27f085, 0x4c2ebe687989a9b3, 0xe69594bec44de15b}, -53, false},
	{[10]uint64{0xab3728ce177e120f, 0xf7c25fc97727ac4e, 0xd94d6dd8a0d48efc, 0xd185e627c28efd14, 0x3c7ede8038a3b843, 0x56760892162196af, 0x59e338e387ad8e28, 0x0b5b1aa028ccd99e, 0x67de18eda5814af2, 0xcfb11ead453994ba}, -106, false},
	{[10]uint64{0x0e64ecddac3e5db4, 0x952506ec10215c1f, 0x20a045fea510b02a, 0xeeb11beaf4823361, 0xe4926e2d6669a035, 0x6f203147025d1129, 0x0e128b5d938cfb3f, 0x2a1fee40d90aab31, 0x3f2398d747b36224, 0xa87fea27a539e9a5}, -212, false},
	{[10]uint64{0xb55b1c645bbecab3, 0x0390e18dd2e30f0b, 0x484db2c791d9d77a, 0x30eacfefed54ddeb, 0xee49e1c12e611caa, 0xf2f3a45f9009f3c9, 0x4ed775fc49f27952, 0xe26ca6063461fffa, 0xac7cb3f6d05ddbde, 0xddd0467c64bce4a0}, -425, false},
	{[10]uint64{0x231bb409bd2f7b29, 0x4e21885de07dff83, 0x46e7e44227c7792a, 0x996c8440ac86a8a5, 0x55f3dff45e1bdf17, 0x7a730e52e6e74360, 0x9b03537708b1648f, 0xa23e2ed27766e8cc, 0xfa911155fefb5308, 0xc0314325637a1939}, -850, false},
	{[10]uint64{0x0e42132539a47d37, 0x0c1ec3eb3e8e0a80, 0xe83184600e906d64, 0x47d7c1375d35bafb, 0xe0e47572dfadea99, 0xfefde89b01e51068, 0xd4c94a9da0693e0c, 0xe7317d62209b6a93, 0x7132d332e3f204d4, 0x9049ee32db23d21c}, -1700, false},
	{[10]uint64{0x790c0220e8f0ea8a, 0xf904a16e256d8390, 0x64822d873d4584f7, 0x791d963cf9e43fbc, 0x62702807d10d8cfa, 0x5191a70f9e339aa9, 0xc0eaff3755a2ddcd, 0xf53e94d1b2357c32, 0x87a601586bd3f698, 0xa2a682a5da57c0bd}, -3401, false},
	{[10]uint64{0x3b2d324c69a75d44, 0xf05788d4fd98d935, 0x9c8c0d9077ecce4d, 0x2cba0316ecf72da5, 0x0583c8fe05b57dc3, 0xddddc0dfbb0d6f2c, 0x71aad59046c74249, 0x8263ca5cbc774bd9, 0x492512d4f2ead2cb, 0xceae534f34362de4}, -6803, false},
	{[10]uint64{0xbc5f7fd87ac90add, 0x9a57c17fb08da860, 0xf22c3f4705668d3e, 0xb1e18621d364461a, 0x9834265791e1cf28, 0x04e663ac16d51215, 0x5e2d7403972f6f2b, 0x20305d0244e091ba, 0x2de38123a1c3cffc, 0xa6dd04c8d2ce9fde}, -13606, false},
	{[10]uint64{0xeddff5c3600498db, 0xee8cf7290ce77a0c, 0xfd7b1c7700eddd40, 0xdc43411943b307d5, 0x4628bee7c8b0d71a, 0x354824302cb9572c, 0x6e7ad89a55416d56, 0xeef183849aee88f7, 0x5d1d4fd85b05f4c2, 0xd986c20b686da869}, -27213, false},
	{[10]uint64{0x02e314479a9d1b52, 0x0703e028bb4d7845, 0xbb9e5f8ec9886ef0, 0xffe9c27e143dc2a9, 0x1876005af6efa18b, 0x1a29f86c2138b9fd, 0xed3491e867b318b7, 0x538a30f4bfe56662, 0x456e9e094283bb25, 0xb8d5bbe70e108517}, -54426, false},
	{[10]uint64{0x3a1ebe90abcd9538, 0x832cf07567d339d4, 0x6ad0b829e2c1238e, 0xb64206fe2d649b78, 0x197a57c855637174, 0x74a104cf5e82cd5b, 0xd31f7cb6ffc3e1d3, 0xd2b17e716f5893a0, 0x718e8c4ea73abf7c, 0x8573f08e5ca085e5}, -108852, false},
	{[10]uint64{0x67c01003531aa40a, 0xc2063b0ebd412f05, 0x4b96bed6302e70b4, 0x5d8179ee450f3086, 0x1509a10228680295, 0xcaac64f8d86be15a, 0x0947fbefe1b7e2e9, 0x99f6b65165d787bf, 0x2591506b30320e73, 0x8b2358ebdc628061}, -217705, false},
	{[10]uint64{0x663d0c8fbb3343af, 0x93d7eb61a9bdf612, 0x19fba1dfefcc545c, 0x3219388138d6228f, 0x2090f8357dc75bc3, 0x6c03ed24bfa41e54, 0xfec838f9b5d01eac, 0xfb30d3b4168e9301, 0x586003998e195e6d, 0x973ecee321687655}, -435411, false},
	{[10]uint64{0x68cf27fc33dff257, 0xf54bbb4f65fe5ced, 0x6c81d64a73ddb6d3, 0x6c131d936cdca200, 0x3d261d335adec36e, 0xbdc54d6b86351fd6, 0xee9191606531f7d5, 0x4b17aa38482448ca, 0xc34ec2f101cf3b1e, 0xb2b64ef19d3f7af4}, -870823, false},
	{[10]uint64{0x3c84d0cf7c85e4a5, 0xf7a0053213a0fe96, 0x33863168eabec522, 0x78b4d5bcb998065f, 0x49060d93847ca8b3, 0x1bcd350a0533757b, 0xa6559d3232f33a4d, 0xc6f9d80bb630b0f5, 0xa9519efc0abb2f92, 0xf9840f38ad1ffa36}, -1741647, false},
	{[10]uint64{0xe402e85ad8bca996, 0xb00bd9b2571b5616, 0x108ee75133467f7e, 0x890d9ff6b5e4a9ae, 0xbdbc5d0932326ed8, 0x2cabe219b421307d, 0xecac054fb6919961, 0xa8630850b3e120a3, 0x50237f6053c66c1f, 0xf33229bbf4226e8e}, -3483294, false},
	{[10]uint64{0x7fd0f0e55d91c7cc, 0xd9d3095330f00e5f, 0xebcbfbf06736315d, 0x0aef8cad038138f9, 0x94c965ac8eaae3c7, 0x2069391c2fe8b64d, 0xf9716db3aa167f96, 0x3fc4acdcfcdff49b, 0xf64372a3e9a3ec8f, 0xe708450f25b27986}, -6966588, false},
	{[10]uint64{0x8d146fe938295d74, 0x2914f37a66b30f0f, 0x4f5bbfe970ab06ac, 0xa3b527dcef21ef55, 0xcba67b06db7ef117, 0x6ae3227f422decc1, 0x8fef4a4e92797fc0, 0x581ed04f436faed8, 0xced72f3a6e270b32, 0xd07fece5b99b9db0}, -13933176, false},
	{[10]uint64{0x1bc85226fc602726, 0x34ff8aae8356271e, 0xde59e2473c6bafb8, 0x2883cc92bd99caa6, 0x65a9adc4b5997bc7, 0x031d84abe93601e0, 0xfdd93864ed0ff5cd, 0x9c87cd6a054df827, 0x47434a707b36c936, 0xa9d020e234c36502}, -27866352, false},
	{[10]uint64{0xd2d5431607aaea0d, 0x0fcff2f5545df32b, 0x0f454f47d6872623, 0xa3d8719a90c8a1c0, 0x3fadf2ec1033edb3, 0xdf524c73fba6c61f, 0xb56952aa2eabca3d, 0x6af9b938d7657503, 0x65d30b482a519e33, 0xe148e9403af21be6}, -55732705, false},
	{[10]uint64{0x702d8fe779842f4b, 0x712f25a8dcf7eb74, 0x00e40cbe77a6be66, 0x14ea5d3c3dbdc811, 0x7648075c735dae1a, 0xc4da26d7bad66e8f, 0xc33c22e59a8e6eef, 0xc57687f85d2f8ba3, 0xee0032b56fd0d410, 0xc6413ec6f044b8a4}, -111465410, false},
	{[10]uint64{0xcd9fd8a25da88352, 0x001ad7a0b468f2f6, 0x649886e7d08769da, 0xde9a1f300ed6f194, 0x4f520c84dffd7b99, 0xb2d4fdbe908e8223, 0xc678f5942a77f1bb, 0xf82ce6290efe214e, 0xb927999a85047278, 0x9988fdbcac15477e}, -222930820, false},
	{[10]uint64{0x4bfe38b647399d42, 0xce7283d01eba21dc, 0xc77951d7c264bd06, 0xac85e875571eec71, 0x68a675b3992e358f, 0x858c4560b65cbccb, 0xb33ba591b74fb61f, 0xf0531f32363d806e, 0x64684b3a6d019783, 0xb82a1134334d7a81}, -445861641, false},
	{[10]uint64{0xf577e6082ce8b3d2, 0x0da0c57da9f3add7, 0xad630cd80a4e4b46, 0xf259704da4f2a0dc, 0xd31ae12af1e85499, 0x9ea89e16c3d386c3, 0x5e34625e3e6b214f, 0x284cc701083cc9bc, 0x5ed1c885cab1ea5a, 0x847c7fa4b0082efb}, -891723282, false},
	{[10]uint64{0xbf4fdd91a421bd69, 0x52b47e5daee27d6e, 0x8b1e089876b66749, 0x20eac8cee2bc7227, 0x829f942dc107a869, 0x79115b52ecfcbf14, 0x3ef259a0f94c0325, 0x61fe85a5efaf4abc, 0xbee21a0cee2e5c96, 0x8921405b796f91f5}, -1783446565, false},
	{[10]uint64{0xf6036fd0b4cc96fb, 0x4bdeb19623c6c565, 0xcd64b26dd8da01fd, 0xfd4f42f813aeb705, 0xeb543cce64a77a01, 0x0c275267917cc954, 0x855903ab3fc0affa, 0x67c7f67619951275, 0xff2105db099b2c56, 0x92e936671f792cc7}, -3566893131, false},
	{[10]uint64{0xab525d2a433f322e, 0x0c6a7c72e89d6a85, 0x51d205f4fd67b80e, 0x6c3841d7f5525f5c, 0x3524df672bc8485e, 0xb1f33faf5b08e4d5, 0xb7a2c4e58fc650a9, 0x1075fb3a682ba22b, 0x32aa1f1f0ecc43da, 0xa89dad03665a58f2}, -7133786263, false},
	{[10]uint64{0xeca78ef2e0b2a7e6, 0xe1375443ca985086, 0x2195910cdcf6de31, 0xb925105fd90d90f6, 0x3b58c37dc05d945d, 0xbc2308718fdaefe5, 0xf7062a90048ccb3c, 0x8c833f34098b48d8, 0x4da5f4db6e47196e, 0xde1ea86442df6fe1}, -14267572527, false},
	{[10]uint64{0x21a2b3fc0f19a96b, 0x5df8ea6ba42d4165, 0x96974dffb00a4de1, 0xbcc944c49c6cb3e0, 0xbfb35405c670202b, 0x070f3af0370cd13d, 0x137872c2ae283528, 0x654c446177b87ad8, 0x8e591e34b92c75f2, 0xc0b92fb9ca3ef172}, -28535145054, false},
	{[10]uint64{0x3b29c5b51ec483e1, 0xd7e7eb868acf2a66, 0xde8a001146f1d226, 0x72b80cb7ba543634, 0x925601f7396f71a2, 0x0b744646045366b6, 0x46a04c68837c2915, 0xbd034c243e61b536, 0xd87fd675d3b5d17c, 0x91164d8cb2ca783d}, -57070290108, false},
	{[10]uint64{0x9eb48f8ea7add6e0, 0xde3e1a29a6883982, 0xf38344829a3d4a7f, 0x3e9fbbfe89e1dd12, 0x49869208a755d21b, 0xf2c1c347acbec895, 0xc8b3084cfee7ccaa, 0x8fbbf3272dc06e21, 0x2111dc48081e8d5a, 0xa4748b959c6c0fc9}, -114140580217, false},
	{[10]uint64{0x898ad2a1db50d154, 0x60bd5e26e7c40217, 0x2984cd47aebab54a, 0xa4a9478109ce988f, 0xd2f443e33d5e03d2, 0x3491ff4d9e8e8938, 0x5294ab7c2dc3a973, 0xe834030f0496bafa, 0x9e4f0aa0855401ca, 0xd34b0fccf8380ae9}, -228281160435, false},
	{[10]uint64{0x2aa5cfa832e1b08b, 0x003d7eec0d272b34, 0xfb06f10dfa2cabde, 0xaffb37917883060d, 0xbb7833759f0d69b9, 0xcfaca78805591d9f, 0x6bc39569e65ed391, 0x40eb1279996e3051, 0x9b1e741fd073d65d, 0xae64d20e243f7c06}, -456562320870, false},
	{[10]uint64{0x11d63cb4224816e2, 0x61055aa9c35d337c, 0x1530a74d87c58be7, 0x72351b688f1ff2cd, 0x2db7e35e30c8f253, 0xfe991a729fa36c47, 0xafbdaed44709288c, 0xa75414e456cb3514, 0x0729cefa12110eec, 0xed9a6a80015ba4e4}, -913124641741, false},
	{[10]uint64{0x24e893a982cb380c, 0x3d28649f72f0fa10, 0xaf72f8155c3b9514, 0xbbb15131f7622bf6, 0xb687848a4e92beb0, 0x32e31c57996e2762, 0x209089c6a5008244, 0xc1bf460b004c347c, 0xd7cf99963fe7c2d1, 0xdc87465550d392b1}, -1826249283482, false},
}

// sciFloat represents a normalized positive binary float (mant / 2^(64*w)) * 2^exp2,
// with 1 <= w <= 10 and MSB mant[w-1] bit 63 == 1.
type sciFloat struct {
	mant [10]uint64
	exp2 int64
	w    int
}

func sciFloatOne(w int) sciFloat {
	var r sciFloat
	r.w = w
	r.mant[w-1] = 1 << 63
	r.exp2 = 1
	return r
}

func sciFloatFromTable(tbl *[40]pow10Entry, j, w int, roundUp bool) sciFloat {
	e := &tbl[j]
	var r sciFloat
	r.w = w
	r.exp2 = e.exp2
	offset := 10 - w
	for i := range w {
		r.mant[i] = e.mant[offset+i]
	}
	if roundUp {
		truncated := !e.exact
		for i := 0; i < offset && !truncated; i++ {
			if e.mant[i] != 0 {
				truncated = true
			}
		}
		if truncated {
			r.incULP()
		}
	}
	return r
}

func (f *sciFloat) incULP() {
	var carry uint64 = 1
	for i := 0; i < f.w && carry != 0; i++ {
		f.mant[i], carry = bits.Add64(f.mant[i], carry, 0)
	}
	if carry != 0 {
		for i := 0; i+1 < f.w; i++ {
			f.mant[i] = (f.mant[i] >> 1) | (f.mant[i+1] << 63)
		}
		f.mant[f.w-1] = (f.mant[f.w-1] >> 1) | (1 << 63)
		f.exp2++
	}
}

func sciFloatCmp(a, b sciFloat) int {
	if a.exp2 != b.exp2 {
		if a.exp2 < b.exp2 {
			return -1
		}
		return 1
	}
	for i := a.w - 1; i >= 0; i-- {
		if a.mant[i] != b.mant[i] {
			if a.mant[i] < b.mant[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func sciFloatMul(a, b sciFloat, roundUp bool) sciFloat {
	w := a.w
	var prod [20]uint64
	for i := range w {
		var carry uint64
		for j := range w {
			hi, lo := bits.Mul64(a.mant[i], b.mant[j])
			lo, c1 := bits.Add64(lo, prod[i+j], 0)
			lo, c2 := bits.Add64(lo, carry, 0)
			prod[i+j] = lo
			carry = hi + c1 + c2
		}
		prod[i+w] += carry
	}
	return finalizeSciFloatMul(&prod, w, a.exp2+b.exp2, roundUp)
}

func finalizeSciFloatMul(prod *[20]uint64, w int, sumExp int64, roundUp bool) sciFloat {
	topBit := (prod[2*w-1] >> 63) != 0
	var res sciFloat
	res.w = w
	discarded := false
	if topBit {
		res.exp2 = sumExp
		for i := range w {
			if prod[i] != 0 {
				discarded = true
			}
			res.mant[i] = prod[w+i]
		}
	} else {
		res.exp2 = sumExp - 1
		for i := 0; i < w-1; i++ {
			if prod[i] != 0 {
				discarded = true
			}
		}
		if (prod[w-1] & ((uint64(1) << 63) - 1)) != 0 {
			discarded = true
		}
		for i := range w {
			res.mant[i] = (prod[w+i] << 1) | (prod[w+i-1] >> 63)
		}
	}
	if roundUp && discarded {
		res.incULP()
	}
	return res
}

func sciFloatMulSmall(f sciFloat, m uint64, roundUp bool) sciFloat {
	var mFloat sciFloat
	mFloat.w = f.w
	bl := bits.Len64(m)
	mFloat.mant[f.w-1] = m << uint(64-bl)
	mFloat.exp2 = int64(bl)
	return sciFloatMul(f, mFloat, roundUp)
}

func (f sciFloat) floorU128WithFrac() (floorVal u128, hasFrac, ok bool) {
	if f.exp2 <= 0 {
		return u128{}, true, true
	}
	if f.exp2 > 128 {
		return u128{}, false, false
	}
	top0 := f.mant[f.w-1]
	top1 := f.mant[f.w-2]
	if f.exp2 <= 64 {
		sh := uint(64 - f.exp2)
		floorVal = u128{lo: top0 >> sh}
		if sh > 0 && (top0&((uint64(1)<<sh)-1)) != 0 {
			hasFrac = true
		}
		for i := 0; i < f.w-1 && !hasFrac; i++ {
			if f.mant[i] != 0 {
				hasFrac = true
			}
		}
		return floorVal, hasFrac, true
	}
	sh := uint(128 - f.exp2)
	if sh == 0 {
		floorVal = u128{hi: top0, lo: top1}
	} else {
		floorVal = u128{hi: top0 >> sh, lo: (top0 << (64 - sh)) | (top1 >> sh)}
		if (top1 & ((uint64(1) << sh) - 1)) != 0 {
			hasFrac = true
		}
	}
	for i := 0; i < f.w-2 && !hasFrac; i++ {
		if f.mant[i] != 0 {
			hasFrac = true
		}
	}
	return floorVal, hasFrac, true
}

func pow10Interval(tbl *[40]pow10Entry, exp10 uint64, w int) (lo, hi sciFloat) {
	lo = sciFloatOne(w)
	hi = sciFloatOne(w)
	for j := 0; j < 40 && exp10 > 0; j++ {
		if (exp10>>uint(j))&1 == 1 {
			lo = sciFloatMul(lo, sciFloatFromTable(tbl, j, w, false), false)
			hi = sciFloatMul(hi, sciFloatFromTable(tbl, j, w, true), true)
		}
	}
	return lo, hi
}

func extractShiftedWindow(topLimbs []uint64, skippedLimbs, skipLimbs uint64, remBits uint, nw int) (top [8]uint64, hiW int) {
	totalLimbs := skippedLimbs + uint64(len(topLimbs))
	for j := 0; j < nw && j < len(top); j++ {
		idx := skipLimbs + uint64(j)
		if idx >= totalLimbs {
			continue
		}
		rel := idx - skippedLimbs
		if remBits == 0 {
			top[j] = topLimbs[rel]
			continue
		}
		loPart := topLimbs[rel] >> remBits
		var hiPart uint64
		if idx+1 < totalLimbs {
			hiPart = topLimbs[rel+1] << (64 - remBits)
		}
		top[j] = loPart | hiPart
	}
	hiW = min(nw, len(top))
	for hiW > 0 && top[hiW-1] == 0 {
		hiW--
	}
	return top, hiW
}

func buildWindowBounds(topLimbs []uint64, skippedLimbs, bitlen uint64, windowBits uint, w int) (xLo, xHi sciFloat, ok bool) {
	nw := int(windowBits / 64)
	var shift uint64
	if bitlen > uint64(windowBits) {
		shift = bitlen - uint64(windowBits)
	}
	skipLimbs := shift / 64
	remBits := uint(shift % 64)
	if skipLimbs < skippedLimbs {
		return sciFloat{}, sciFloat{}, false
	}

	top, hiW := extractShiftedWindow(topLimbs, skippedLimbs, skipLimbs, remBits, nw)
	if hiW == 0 {
		return sciFloat{}, sciFloat{}, false
	}

	topBL := uint(bits.Len64(top[hiW-1]))
	normSh := 64 - topBL
	xLo.w = w
	var prev uint64
	for j := 0; j < hiW && j < len(top); j++ {
		cur := top[j]
		hiPart := cur << normSh
		var loPart uint64
		if j > 0 && normSh > 0 {
			loPart = prev >> (64 - normSh)
		}
		xLo.mant[w-hiW+j] = hiPart | loPart
		prev = cur
	}
	xLo.exp2 = int64(shift) + int64(uint64(hiW-1)*64+uint64(topBL))

	xHi = addWindowUpperBound(xLo, hiW, w, normSh, shift)
	return xLo, xHi, true
}

func addWindowUpperBound(xLo sciFloat, hiW, w int, normSh uint, shift uint64) sciFloat {
	xHi := xLo
	if shift == 0 {
		return xHi
	}
	addCarry := uint64(1) << normSh
	for idx := w - hiW; idx < w && addCarry != 0; idx++ {
		xHi.mant[idx], addCarry = bits.Add64(xHi.mant[idx], addCarry, 0)
	}
	if addCarry != 0 {
		for idx := 0; idx+1 < w; idx++ {
			xHi.mant[idx] = (xHi.mant[idx] >> 1) | (xHi.mant[idx+1] << 63)
		}
		xHi.mant[w-1] = (xHi.mant[w-1] >> 1) | (1 << 63)
		xHi.exp2++
	}
	return xHi
}

func trySciWindow(topLimbs []uint64, skippedLimbs, bitlen uint64, windowBits uint, w, precision int) (string, bool) {
	xLo, xHi, ok := buildWindowBounds(topLimbs, skippedLimbs, bitlen, windowBits, w)
	if !ok {
		return "", false
	}

	e, _ := bits.Mul64(bitlen-1, log10TwoFrac64)
	for range 4 {
		if e+1 >= (uint64(1) << 40) {
			return "", false
		}
		pELo, pEHi := pow10Interval(&pow10Table2J, e, w)
		pEp1Lo, pEp1Hi := pow10Interval(&pow10Table2J, e+1, w)
		if sciFloatCmp(xHi, pELo) <= 0 {
			if e == 0 {
				return "", false
			}
			e--
			continue
		}
		if sciFloatCmp(xLo, pEp1Hi) >= 0 {
			e++
			continue
		}
		// Non-straddling inside [10^e, 10^(e+1)).
		if sciFloatCmp(xLo, pEHi) >= 0 && sciFloatCmp(xHi, pEp1Lo) <= 0 {
			return resolveNormalSciInterval(xLo, xHi, e, w, precision)
		}
		// Boundary straddle around 10^(e+1): check unambiguous rollover to 1.000...e+(e+1).
		if sciFloatCmp(xLo, pEHi) >= 0 && sciFloatCmp(xHi, pEp1Lo) > 0 {
			return resolveRolloverSciInterval(xLo, xHi, e+1, w, precision)
		}
		return "", false
	}
	return "", false
}

func resolveNormalSciInterval(xLo, xHi sciFloat, e uint64, w, precision int) (string, bool) {
	pMinus1 := uint64(precision - 1)
	if e < pMinus1 {
		return "", false
	}
	scaleExp := e - pMinus1
	invLo, invHi := pow10Interval(&invPow10Table2J, scaleExp, w)
	mLo := sciFloatMul(xLo, invLo, false)
	mHi := sciFloatMul(xHi, invHi, true)

	twoMLo := mLo
	twoMLo.exp2++
	twoMHi := mHi
	twoMHi.exp2++

	fLo, fracLo, okLo := twoMLo.floorU128WithFrac()
	fHi, _, okHi := twoMHi.floorU128WithFrac()
	if !okLo || !okHi {
		return "", false
	}

	cand := fLo.add(u128{lo: 1}).rsh1()
	twoCand := cand.lsh1()
	twoCandMinus1 := twoCand.sub(u128{lo: 1})

	// Require strict containment: 2*cand - 1 < 2*mLo <= 2*mHi < 2*cand + 1.
	gtLower := fLo.cmp(twoCandMinus1) > 0 || (fLo.cmp(twoCandMinus1) == 0 && fracLo)
	ltUpper := fHi.cmp(twoCand) <= 0
	if !gtLower || !ltUpper {
		return "", false
	}

	if cand.cmp(pow10U128[precision]) == 0 {
		cand = pow10U128[precision-1]
		e++
	}
	if cand.cmp(pow10U128[precision-1]) < 0 || cand.cmp(pow10U128[precision]) >= 0 {
		return "", false
	}
	return formatSciMantissa(cand, e, precision), true
}

func resolveRolloverSciInterval(xLo, xHi sciFloat, eNext uint64, w, precision int) (string, bool) {
	pMinus1 := uint64(precision - 1)
	if eNext < pMinus1 {
		return "", false
	}
	scaleExp := eNext - pMinus1
	invLo, invHi := pow10Interval(&invPow10Table2J, scaleExp, w)
	mLo := sciFloatMul(xLo, invLo, false)
	mHi := sciFloatMul(xHi, invHi, true)

	// Require 20*mLo > 20*10^(P-1) - 1 AND 2*mHi < 2*10^(P-1) + 1.
	twentyMLo := sciFloatMulSmall(mLo, 5, false)
	twentyMLo.exp2 += 2
	twoMHi := mHi
	twoMHi.exp2++

	fLo20, fracLo20, okLo := twentyMLo.floorU128WithFrac()
	fHi2, _, okHi := twoMHi.floorU128WithFrac()
	if !okLo || !okHi {
		return "", false
	}

	base := pow10U128[precision-1]
	lowerBound := base.mul(u128{lo: 20}).sub(u128{lo: 1})
	upperBound := base.lsh1()

	gtLower := fLo20.cmp(lowerBound) > 0 || (fLo20.cmp(lowerBound) == 0 && fracLo20)
	ltUpper := fHi2.cmp(upperBound) <= 0
	if !gtLower || !ltUpper {
		return "", false
	}
	return formatSciMantissa(base, eNext, precision), true
}

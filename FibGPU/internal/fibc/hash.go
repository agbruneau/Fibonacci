package fibc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"math/big"
	"math/bits"
)

const mod10e18 uint64 = 1_000_000_000_000_000_000

// Summary holds all cryptographic and modular values computed in one streaming pass over FIBC v1.
type Summary struct {
	N        uint64
	Bitlen   uint64
	NumLimbs uint64
	SHA256   string
	Mod10e18 string
	TopLimbs []uint64
	Residues []uint64
}

// Analyze streams an uncompressed FIBC v1 stream once, validating all 3 uniqueness
// rules while computing SHA-256, F(n) mod 10^18, top limbs (up to 8), and F(n) mod p_i.
func Analyze(r io.Reader, primes []uint64) (Summary, error) {
	hdr, rawHdr, err := ReadHeader(r)
	if err != nil {
		return Summary{}, err
	}

	hasher := sha256.New()
	_, _ = hasher.Write(rawHdr[:])

	red := newStreamReducers(primes)
	topWindow, topLimb, err := streamLimbsForAnalyze(r, hasher, hdr.Limbs, &red)
	if err != nil {
		return Summary{}, err
	}
	if uErr := validateTopLimb(hdr.Limbs, hdr.Bitlen, topLimb); uErr != nil {
		return Summary{}, uErr
	}
	if eofErr := assertEOF(r); eofErr != nil {
		return Summary{}, eofErr
	}

	return Summary{
		N:        hdr.N,
		Bitlen:   hdr.Bitlen,
		NumLimbs: hdr.Limbs,
		SHA256:   hex.EncodeToString(hasher.Sum(nil)),
		Mod10e18: fmt.Sprintf("%018d", red.mod18Acc),
		TopLimbs: topWindow,
		Residues: red.primeAccs,
	}, nil
}

// SHA256FromBigInt hashes (n, val) in canonical FIBC v1 form without buffering the full stream.
func SHA256FromBigInt(n uint64, val *big.Int) (sha256Hex string, bitlen, numLimbs uint64, err error) {
	if val == nil || val.Sign() < 0 {
		return "", 0, 0, fmt.Errorf("%w: negative or nil value", ErrInvalidFormat)
	}
	bitlen = uint64(val.BitLen())
	rawHdr, hdrErr := EncodeHeader(n, bitlen)
	if hdrErr != nil {
		return "", 0, 0, hdrErr
	}
	hasher := sha256.New()
	_, _ = hasher.Write(rawHdr[:])
	if sErr := streamBigIntLimbs(hasher, val.Bits()); sErr != nil {
		return "", 0, 0, sErr
	}
	return hex.EncodeToString(hasher.Sum(nil)), bitlen, LimbsCount(bitlen), nil
}

type streamReducers struct {
	mod18Acc  uint64
	mod18Pow  uint64
	mod18R64  uint64
	primes    []uint64
	primeAccs []uint64
	primePows []uint64
	primeR64s []uint64
}

func newStreamReducers(primes []uint64) streamReducers {
	r64Mod18 := mod64Pow2_64(mod10e18)
	pAccs := make([]uint64, len(primes))
	pPows := make([]uint64, len(primes))
	pR64s := make([]uint64, len(primes))
	for idx, p := range primes {
		pPows[idx] = 1 % p
		pR64s[idx] = mod64Pow2_64(p)
	}
	return streamReducers{
		mod18Pow:  1,
		mod18R64:  r64Mod18,
		primes:    primes,
		primeAccs: pAccs,
		primePows: pPows,
		primeR64s: pR64s,
	}
}

func (sr *streamReducers) feedLimb(limb uint64) {
	sr.mod18Acc = addMulMod64(sr.mod18Acc, limb, sr.mod18Pow, mod10e18)
	sr.mod18Pow = mulMod64(sr.mod18Pow, sr.mod18R64, mod10e18)
	for i, p := range sr.primes {
		sr.primeAccs[i] = addMulMod64(sr.primeAccs[i], limb, sr.primePows[i], p)
		sr.primePows[i] = mulMod64(sr.primePows[i], sr.primeR64s[i], p)
	}
}

func streamLimbsForAnalyze(r io.Reader, hasher hash.Hash, count uint64, red *streamReducers) (topWindow []uint64, topLimb uint64, err error) {
	if count == 0 {
		return nil, 0, nil
	}
	const (
		chunkLimbs    = 4096
		topWindowSize = 8
	)
	buf := make([]byte, chunkLimbs*8)
	var ring [topWindowSize]uint64
	var seen uint64
	remaining := count

	for remaining > 0 {
		batch := min(remaining, chunkLimbs)
		byteLen := int(batch * 8)
		if rErr := readExact(r, buf[:byteLen]); rErr != nil {
			return nil, 0, rErr
		}
		_, _ = hasher.Write(buf[:byteLen])
		for i := uint64(0); i < batch; i++ {
			limb := binary.LittleEndian.Uint64(buf[i*8 : (i+1)*8])
			red.feedLimb(limb)
			ring[seen%topWindowSize] = limb
			topLimb = limb
			seen++
		}
		remaining -= batch
	}

	keep := int(min(seen, topWindowSize))
	topWindow = make([]uint64, keep)
	start := seen - uint64(keep)
	for i := 0; i < keep; i++ {
		topWindow[i] = ring[(start+uint64(i))%topWindowSize]
	}
	return topWindow, topLimb, nil
}

func mod64Pow2_64(m uint64) uint64 {
	if m <= 1 {
		return 0
	}
	_, rem := bits.Div64(1, 0, m)
	return rem
}

func mulMod64(a, b, m uint64) uint64 {
	if m <= 1 {
		return 0
	}
	hi, lo := bits.Mul64(a%m, b%m)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}

func addMulMod64(acc, limb, pow, m uint64) uint64 {
	if m <= 1 {
		return 0
	}
	term := mulMod64(limb, pow, m)
	sum, carry := bits.Add64(acc, term, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

package fibc

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"math/big"
	"math/bits"
	"runtime"
	"sync"
)

const (
	analyzeChunkLog2         = 15
	analyzeChunkLimbs uint64 = 1 << analyzeChunkLog2
	parallelMinLimbs  uint64 = 8192
)

// Summary holds all cryptographic and modular values computed in one streaming pass over FIBC v1.
type Summary struct {
	N        uint64
	Bitlen   uint64
	NumLimbs uint64
	SHA256   string
	TopLimbs []uint64
	Residues []uint64
}

// Analyze streams an uncompressed FIBC v1 stream once, validating all 3 uniqueness
// rules while computing SHA-256, top limbs (up to 8), and F(n) mod p_i.
func Analyze(r io.Reader, primes []uint64) (Summary, error) {
	return AnalyzeWithHeaderCheck(context.Background(), r, primes, nil)
}

// AnalyzeWithHeaderCheck streams an uncompressed single-frame FIBC v1 stream once,
// invoking onHeader immediately after validating the 24-byte header, checking ctx
// between 256 KiB chunks, and rejecting any trailing bytes.
func AnalyzeWithHeaderCheck(ctx context.Context, r io.Reader, primes []uint64, onHeader func(Header) error) (Summary, error) {
	sum, err := analyzeSingleFrame(ctx, r, primes, onHeader, false)
	if err != nil {
		return Summary{}, err
	}
	if eofErr := assertEOF(r); eofErr != nil {
		return Summary{}, eofErr
	}
	return sum, nil
}

// AnalyzeFrame reads and validates one FIBC v1 frame from a potentially multi-frame stream.
// It returns io.EOF cleanly when no further frame starts at the current boundary.
func AnalyzeFrame(ctx context.Context, r io.Reader, primes []uint64, onHeader func(Header) error) (Summary, error) {
	return analyzeSingleFrame(ctx, r, primes, onHeader, true)
}

// ForEachFrame streams a concatenated multi-frame FIBC v1 stream and invokes fn for each frame.
// An empty stream (zero frames) returns ErrInvalidFormat.
func ForEachFrame(ctx context.Context, r io.Reader, primes []uint64, fn func(Summary) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	count := 0
	for {
		sum, err := AnalyzeFrame(ctx, r, primes, nil)
		if err != nil {
			if err == io.EOF {
				if count == 0 {
					return fmt.Errorf("%w: empty FIBC stream", ErrInvalidFormat)
				}
				return nil
			}
			return err
		}
		count++
		if fn != nil {
			if cbErr := fn(sum); cbErr != nil {
				return cbErr
			}
		}
	}
}

// AnalyzeStream decodes and validates all frames in a multi-frame FIBC v1 stream.
func AnalyzeStream(ctx context.Context, r io.Reader, primes []uint64) ([]Summary, error) {
	var out []Summary
	err := ForEachFrame(ctx, r, primes, func(s Summary) error {
		out = append(out, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func analyzeSingleFrame(
	ctx context.Context,
	r io.Reader,
	primes []uint64,
	onHeader func(Header) error,
	allowCleanEOF bool,
) (Summary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Summary{}, err
	}

	var (
		hdr    Header
		rawHdr [HeaderSize]byte
		err    error
	)
	if allowCleanEOF {
		hdr, rawHdr, err = ReadHeaderOrEOF(r)
	} else {
		hdr, rawHdr, err = ReadHeader(r)
	}
	if err != nil {
		return Summary{}, err
	}
	if onHeader != nil {
		if cbErr := onHeader(hdr); cbErr != nil {
			return Summary{}, cbErr
		}
	}

	hasher := sha256.New()
	_, _ = hasher.Write(rawHdr[:])

	reducers := newModReducers(primes)
	topWindow, topLimb, err := streamLimbsForAnalyze(ctx, r, hasher, hdr.Limbs, reducers)
	if err != nil {
		return Summary{}, err
	}
	if uErr := validateTopLimb(hdr.Limbs, hdr.Bitlen, topLimb); uErr != nil {
		return Summary{}, uErr
	}

	residues := make([]uint64, len(primes))
	for i := range primes {
		residues[i] = reducers[i].acc
	}

	return Summary{
		N:        hdr.N,
		Bitlen:   hdr.Bitlen,
		NumLimbs: hdr.Limbs,
		SHA256:   hex.EncodeToString(hasher.Sum(nil)),
		TopLimbs: topWindow,
		Residues: residues,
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

type modReducer struct {
	m      uint64
	d      uint64 // m << shift (normalized so MSB is 1)
	v      uint64 // Moller-Granlund reciprocal floor((2^128-1)/d) - 2^64
	shift  uint
	rChunk uint64 // (2^64)^analyzeChunkLimbs mod m
	acc    uint64
	pow    uint64
}

func newModReducers(primes []uint64) []modReducer {
	if len(primes) == 0 {
		return nil
	}
	reducers := make([]modReducer, len(primes))
	for i, p := range primes {
		reducers[i] = newModReducer(p)
	}
	return reducers
}

func newModReducer(m uint64) modReducer {
	if m <= 1 {
		return modReducer{m: m}
	}
	shift := uint(bits.LeadingZeros64(m))
	d := m << shift
	v, _ := bits.Div64(^d, ^uint64(0), d)
	_, r64 := bits.Div64(1, 0, m)
	// analyzeChunkLimbs = 1 << analyzeChunkLog2 => analyzeChunkLog2 squarings yield (2^64)^analyzeChunkLimbs mod m.
	rChunk := r64
	for i := 0; i < analyzeChunkLog2; i++ {
		rChunk = mulMod64(rChunk, rChunk, m)
	}
	return modReducer{
		m:      m,
		d:      d,
		v:      v,
		shift:  shift,
		rChunk: rChunk,
		pow:    1,
	}
}

// rem128Preinv returns (u1*2^64 + u0) mod d using Moller-Granlund Algorithm 4,
// requiring u1 < d and d >= 2^63.
func rem128Preinv(u1, u0, d, v uint64) uint64 {
	q1, q0 := bits.Mul64(v, u1)
	q0, carry := bits.Add64(q0, u0, 0)
	q1, _ = bits.Add64(q1, u1, carry)
	q1++
	r := u0 - q1*d
	if r > q0 {
		r += d
	}
	if r >= d {
		r -= d
	}
	return r
}

func (r *modReducer) feedChunk(limbs []uint64, updatePow bool) {
	if r.m <= 1 || len(limbs) == 0 {
		return
	}
	d := r.d
	v := r.v
	shift := r.shift
	var h uint64
	if shift == 0 {
		for i := len(limbs) - 1; i >= 0; i-- {
			h = rem128Preinv(h, limbs[i], d, v)
		}
	} else {
		invShift := 64 - shift
		for i := len(limbs) - 1; i >= 0; i-- {
			limb := limbs[i]
			u1 := (h << shift) | (limb >> invShift)
			u0 := limb << shift
			h = rem128Preinv(u1, u0, d, v) >> shift
		}
	}
	r.acc = addMulMod64(r.acc, h, r.pow, r.m)
	if updatePow {
		r.pow = mulMod64(r.pow, r.rChunk, r.m)
	}
}

func streamLimbsForAnalyze(ctx context.Context, r io.Reader, hasher hash.Hash, count uint64, reducers []modReducer) (topWindow []uint64, topLimb uint64, err error) {
	if count == 0 {
		return nil, 0, nil
	}
	const topWindowSize = 8
	chunkCap := min(count, analyzeChunkLimbs)
	buf := make([]byte, chunkCap*8)
	limbs := make([]uint64, chunkCap)
	var ring [topWindowSize]uint64
	var seen uint64
	remaining := count
	parallel := count >= parallelMinLimbs && runtime.GOMAXPROCS(0) > 1

	for remaining > 0 {
		if cErr := ctx.Err(); cErr != nil {
			return nil, 0, cErr
		}
		batch := min(remaining, analyzeChunkLimbs)
		byteLen := int(batch * 8)
		if rErr := readExact(r, buf[:byteLen]); rErr != nil {
			return nil, 0, rErr
		}
		for i := uint64(0); i < batch; i++ {
			limbs[i] = binary.LittleEndian.Uint64(buf[i*8 : (i+1)*8])
		}
		updateTopWindow(&ring, &seen, limbs[:batch])
		topLimb = limbs[batch-1]
		remaining -= batch
		processChunk(buf[:byteLen], limbs[:batch], remaining > 0, parallel, hasher, reducers)
	}

	return extractTopWindow(&ring, seen), topLimb, nil
}

func updateTopWindow(ring *[8]uint64, seen *uint64, batch []uint64) {
	const topWindowSize = 8
	start := 0
	if len(batch) > topWindowSize {
		start = len(batch) - topWindowSize
		*seen += uint64(start)
	}
	for i := start; i < len(batch); i++ {
		ring[*seen%topWindowSize] = batch[i]
		*seen++
	}
}

func extractTopWindow(ring *[8]uint64, seen uint64) []uint64 {
	const topWindowSize = 8
	keep := int(min(seen, topWindowSize))
	out := make([]uint64, keep)
	start := seen - uint64(keep)
	for i := 0; i < keep; i++ {
		out[i] = ring[(start+uint64(i))%topWindowSize]
	}
	return out
}

func processChunk(raw []byte, limbs []uint64, updatePow, parallel bool, hasher hash.Hash, reducers []modReducer) {
	if !parallel || len(reducers) == 0 {
		_, _ = hasher.Write(raw)
		for i := range reducers {
			reducers[i].feedChunk(limbs, updatePow)
		}
		return
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = hasher.Write(raw)
	}()

	workers := min(max(runtime.GOMAXPROCS(0)-1, 1), len(reducers))
	chunk := (len(reducers) + workers - 1) / workers
	for w := 1; w < workers; w++ {
		lo := w * chunk
		if lo >= len(reducers) {
			break
		}
		hi := min(lo+chunk, len(reducers))
		wg.Add(1)
		go func(start, end int) {
			defer wg.Done()
			for i := start; i < end; i++ {
				reducers[i].feedChunk(limbs, updatePow)
			}
		}(lo, hi)
	}
	firstEnd := min(chunk, len(reducers))
	for i := 0; i < firstEnd; i++ {
		reducers[i].feedChunk(limbs, updatePow)
	}
	wg.Wait()
}

func mulMod64(a, b, m uint64) uint64 {
	if m <= 1 {
		return 0
	}
	hi, lo := bits.Mul64(a%m, b%m)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}

func addMulMod64(acc, val, pow, m uint64) uint64 {
	if m <= 1 {
		return 0
	}
	term := mulMod64(val, pow, m)
	sum, carry := bits.Add64(acc, term, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

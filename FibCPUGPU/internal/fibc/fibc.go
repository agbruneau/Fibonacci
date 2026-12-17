package fibc

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"math/bits"
)

const (
	// Magic is the 4-byte ASCII identifier at the start of every FIBC v1 frame.
	Magic = "FIBC"
	// Version is the canonical FIBC binary format version.
	Version uint32 = 1
	// HeaderSize is the fixed 24-byte FIBC header size.
	HeaderSize = 24
	// MaxBitlen is the normative upper bound on FIBC v1 bitlen (2^61 bits, ARC-03).
	MaxBitlen uint64 = 1 << 61

	fibcChunkLimbsLog2        = 15
	fibcChunkLimbs     uint64 = 1 << fibcChunkLimbsLog2
	topWindowKeep      int    = 8
	streamWriteBufLen  int    = 32 * 1024
)

var (
	// ErrInvalidFormat indicates malformed, truncated, trailing, or non-canonical FIBC/FIBS/FIBM/zstd data.
	ErrInvalidFormat = errors.New("invalid binary format")
	// ErrZstdUnavailable indicates zstd cannot be executed locally or via WSL2.
	ErrZstdUnavailable = errors.New("zstd tool unavailable")
	// ErrReadIO indicates a non-EOF underlying stream read failure.
	ErrReadIO = errors.New("stream read I/O error")

	errCleanStreamEOF = errors.New("clean stream EOF")
)

// Header represents a validated 24-byte FIBC v1 frame header.
type Header struct {
	Version uint32
	N       uint64
	Bitlen  uint64
	Limbs   uint64
}

// Summary contains all metadata, cryptographic SHA-256 digest, top limbs, and modular residues
// collected in a single streaming pass over a canonical FIBC v1 frame.
type Summary struct {
	N        uint64
	Bitlen   uint64
	NumLimbs uint64
	SHA256   string
	TopLimbs []uint64
	Residues []uint64
}

type fibcFrameState struct {
	hasher   hash.Hash
	reducers []modReducer
	buf      []byte
	limbs    []uint64
}

func (s *fibcFrameState) prepare(primes []uint64) {
	if s.hasher == nil {
		s.hasher = sha256.New()
	} else {
		s.hasher.Reset()
	}
	if len(primes) > 0 {
		if s.reducers == nil {
			s.reducers = newModReducers(primes)
		} else {
			for i := range s.reducers {
				s.reducers[i].reset()
			}
		}
	}
}

func (s *fibcFrameState) ensureBuffers(chunkCap uint64, needLimbs bool) (buf []byte, limbs []uint64) {
	byteCap := int(chunkCap * 8)
	if cap(s.buf) < byteCap {
		s.buf = make([]byte, byteCap)
	} else {
		s.buf = s.buf[:byteCap]
	}
	if !needLimbs {
		return s.buf, nil
	}
	limbCap := int(chunkCap)
	if cap(s.limbs) < limbCap {
		s.limbs = make([]uint64, limbCap)
	} else {
		s.limbs = s.limbs[:limbCap]
	}
	return s.buf, s.limbs
}

func wrapReadErr(err error) error {
	if err == nil ||
		errors.Is(err, ErrInvalidFormat) ||
		errors.Is(err, ErrZstdUnavailable) ||
		errors.Is(err, ErrReadIO) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrReadIO, err)
}

// LimbsCount returns the exact 64-bit limb count for bitlen without uint64 overflow.
func LimbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
}

// ExpectedByteLen returns 24 + 8*L for the canonical FIBC v1 frame size.
// Inputs exceeding MaxBitlen (2^61) are rejected explicitly with ErrInvalidFormat.
func ExpectedByteLen(bitlen uint64) (uint64, error) {
	if bitlen > MaxBitlen {
		return 0, fmt.Errorf("%w: bitlen %d exceeds MaxBitlen (%d)", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	return HeaderSize + 8*LimbsCount(bitlen), nil
}

// ValidateHeader parses and validates a 24-byte FIBC v1 header.
func ValidateHeader(raw [HeaderSize]byte) (Header, error) {
	if string(raw[0:4]) != Magic {
		return Header{}, fmt.Errorf("%w: bad FIBC magic %x", ErrInvalidFormat, raw[0:4])
	}
	ver := binary.LittleEndian.Uint32(raw[4:8])
	if ver != Version {
		return Header{}, fmt.Errorf("%w: unsupported FIBC version %d", ErrInvalidFormat, ver)
	}
	nVal := binary.LittleEndian.Uint64(raw[8:16])
	bitlen := binary.LittleEndian.Uint64(raw[16:24])
	if (bitlen == 0) != (nVal == 0) {
		return Header{}, fmt.Errorf("%w: bitlen==0 iff n==0 violated (n=%d bitlen=%d)", ErrInvalidFormat, nVal, bitlen)
	}
	if bitlen > MaxBitlen {
		return Header{}, fmt.Errorf("%w: bitlen %d exceeds MaxBitlen (%d)", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	return Header{
		Version: ver,
		N:       nVal,
		Bitlen:  bitlen,
		Limbs:   LimbsCount(bitlen),
	}, nil
}

// EncodeHeader serializes a canonical 24-byte FIBC v1 header.
func EncodeHeader(n, bitlen uint64) ([HeaderSize]byte, error) {
	var hdr [HeaderSize]byte
	if (bitlen == 0) != (n == 0) {
		return hdr, fmt.Errorf("%w: bitlen==0 iff n==0 violated (n=%d bitlen=%d)", ErrInvalidFormat, n, bitlen)
	}
	if bitlen > MaxBitlen {
		return hdr, fmt.Errorf("%w: bitlen %d exceeds MaxBitlen (%d)", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	copy(hdr[0:4], Magic)
	binary.LittleEndian.PutUint32(hdr[4:8], Version)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	return hdr, nil
}

// WriteFIBCFrame writes (n, val) as a canonical FIBC v1 frame to w.
func WriteFIBCFrame(w io.Writer, n uint64, val *big.Int) error {
	if w == nil {
		return fmt.Errorf("%w: nil output writer", ErrInvalidFormat)
	}
	if val == nil || val.Sign() < 0 {
		return fmt.Errorf("%w: negative or nil value", ErrInvalidFormat)
	}
	bitlen := uint64(val.BitLen())
	rawHdr, err := EncodeHeader(n, bitlen)
	if err != nil {
		return err
	}
	if _, wErr := w.Write(rawHdr[:]); wErr != nil {
		return wErr
	}
	return streamBigIntLimbs(w, val.Bits())
}

func streamBigIntLimbs(w io.Writer, words []big.Word) error {
	return streamBigWords(w, words, bits.UintSize)
}

func streamBigWords(w io.Writer, words []big.Word, wordBits int) error {
	if len(words) == 0 {
		return nil
	}
	wordsPerLimb := 64 / wordBits
	numLimbs := (len(words) + wordsPerLimb - 1) / wordsPerLimb
	buf := make([]byte, min(numLimbs, streamWriteBufLen/8)*8)
	pos := 0
	for i := 0; i < len(words); i += wordsPerLimb {
		limb := uint64(words[i])
		if wordsPerLimb == 2 {
			limb &= 0xffffffff
			if i+1 < len(words) {
				limb |= (uint64(words[i+1]) & 0xffffffff) << 32
			}
		}
		binary.LittleEndian.PutUint64(buf[pos:pos+8], limb)
		pos += 8
		if pos == len(buf) {
			if _, err := w.Write(buf[:pos]); err != nil {
				return err
			}
			pos = 0
		}
	}
	if pos > 0 {
		_, err := w.Write(buf[:pos])
		return err
	}
	return nil
}

// ValidateFIBCFrame streams and validates one complete FIBC v1 frame and rejects trailing bytes.
func ValidateFIBCFrame(ctx context.Context, r io.Reader, primes []uint64, onHeader func(Header) error) (Summary, error) {
	var state fibcFrameState
	sum, err := analyzeSingleFIBCFrame(ctx, r, primes, onHeader, false, &state)
	if err != nil {
		return Summary{}, err
	}
	if eofErr := assertEOF(r); eofErr != nil {
		return Summary{}, eofErr
	}
	return sum, nil
}

// ValidateFIBCStream validates a concatenated non-empty stream of FIBC v1 frames.
func ValidateFIBCStream(ctx context.Context, r io.Reader, primes []uint64) ([]Summary, error) {
	return ValidateFIBCStreamWithHeaderCheck(ctx, r, primes, nil)
}

// ValidateFIBCStreamWithHeaderCheck validates 1..N concatenated FIBC v1 frames, invoking onHeader
// immediately after parsing each 24-byte header.
func ValidateFIBCStreamWithHeaderCheck(ctx context.Context, r io.Reader, primes []uint64, onHeader func(Header) error) ([]Summary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
	}
	var out []Summary
	var state fibcFrameState
	for {
		sum, err := analyzeSingleFIBCFrame(ctx, r, primes, onHeader, true, &state)
		if err != nil {
			if errors.Is(err, errCleanStreamEOF) {
				if len(out) == 0 {
					return nil, fmt.Errorf("%w: empty FIBC stream", ErrInvalidFormat)
				}
				return out, nil
			}
			return nil, err
		}
		out = append(out, sum)
	}
}

func analyzeSingleFIBCFrame(
	ctx context.Context,
	r io.Reader,
	primes []uint64,
	onHeader func(Header) error,
	allowCleanEOF bool,
	state *fibcFrameState,
) (Summary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return Summary{}, fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
	}
	if err := ctx.Err(); err != nil {
		return Summary{}, err
	}
	hdr, rawHdr, err := readFIBCHeader(r, allowCleanEOF)
	if err != nil {
		return Summary{}, err
	}
	if onHeader != nil {
		if cbErr := onHeader(hdr); cbErr != nil {
			return Summary{}, cbErr
		}
	}

	state.prepare(primes)
	_, _ = state.hasher.Write(rawHdr[:])
	topWindow, topLimb, err := streamFIBCLimbs(ctx, r, state, hdr.Limbs)
	if err != nil {
		return Summary{}, err
	}
	if uErr := validateTopLimb(hdr.Limbs, hdr.Bitlen, topLimb); uErr != nil {
		return Summary{}, uErr
	}
	residues := make([]uint64, len(primes))
	for i := range primes {
		residues[i] = state.reducers[i].acc
	}
	var digest [sha256.Size]byte
	return Summary{
		N:        hdr.N,
		Bitlen:   hdr.Bitlen,
		NumLimbs: hdr.Limbs,
		SHA256:   hex.EncodeToString(state.hasher.Sum(digest[:0])),
		TopLimbs: topWindow,
		Residues: residues,
	}, nil
}

func readFIBCHeader(r io.Reader, allowCleanEOF bool) (Header, [HeaderSize]byte, error) {
	var raw [HeaderSize]byte
	if allowCleanEOF {
		nRead, err := io.ReadFull(r, raw[:])
		if err != nil {
			if nRead == 0 && errors.Is(err, io.EOF) {
				return Header{}, raw, errCleanStreamEOF
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return Header{}, raw, fmt.Errorf("%w: truncated FIBC header (%v)", ErrInvalidFormat, err)
			}
			return Header{}, raw, wrapReadErr(err)
		}
	} else if err := readExact(r, raw[:]); err != nil {
		return Header{}, raw, err
	}
	hdr, vErr := ValidateHeader(raw)
	if vErr != nil {
		return Header{}, raw, vErr
	}
	return hdr, raw, nil
}

func seekExact(rs io.ReadSeeker, offset int64) error {
	got, err := rs.Seek(offset, io.SeekStart)
	if err != nil {
		return wrapReadErr(err)
	}
	if got != offset {
		return fmt.Errorf("%w: seek returned offset %d, want %d", ErrReadIO, got, offset)
	}
	return nil
}

// ReadTopWindow rewinds rs to offset 0, reads the 24-byte FIBC v1 header, validates that rs
// contains exactly one canonical frame (rejecting truncated or multi-frame streams), and reads
// the top <= 8 limbs in O(1) Seek I/O, leaving the seeker positioned at EOF.
func ReadTopWindow(rs io.ReadSeeker) (Header, []uint64, error) {
	if rs == nil {
		return Header{}, nil, fmt.Errorf("%w: nil seeker", ErrInvalidFormat)
	}
	if err := seekExact(rs, 0); err != nil {
		return Header{}, nil, err
	}
	hdr, _, err := readFIBCHeader(rs, false)
	if err != nil {
		return Header{}, nil, err
	}
	totalSize, err := rs.Seek(0, io.SeekEnd)
	if err != nil {
		return Header{}, nil, wrapReadErr(err)
	}
	wantSize := HeaderSize + 8*hdr.Limbs
	if totalSize < 0 || uint64(totalSize) != wantSize {
		return Header{}, nil, fmt.Errorf("%w: file size %d != expected %d", ErrInvalidFormat, totalSize, wantSize)
	}
	if hdr.Limbs == 0 {
		return hdr, nil, nil
	}

	keep := min(hdr.Limbs, uint64(topWindowKeep))
	offset := int64(HeaderSize) + int64(hdr.Limbs-keep)*8
	if sErr := seekExact(rs, offset); sErr != nil {
		return Header{}, nil, sErr
	}
	var raw [topWindowKeep * 8]byte
	if rErr := readExact(rs, raw[:keep*8]); rErr != nil {
		return Header{}, nil, rErr
	}
	topLimbs := make([]uint64, keep)
	for i := uint64(0); i < keep; i++ {
		topLimbs[i] = binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8])
	}
	if vErr := validateTopLimb(hdr.Limbs, hdr.Bitlen, topLimbs[keep-1]); vErr != nil {
		return Header{}, nil, vErr
	}
	return hdr, topLimbs, nil
}

func validateTopLimb(limbs, bitlen, topLimb uint64) error {
	if limbs == 0 {
		if bitlen != 0 {
			return fmt.Errorf("%w: bitlen mismatch (header=%d, limbs=0)", ErrInvalidFormat, bitlen)
		}
		return nil
	}
	if bitlen == 0 || LimbsCount(bitlen) != limbs {
		return fmt.Errorf("%w: limb count mismatch (header_bitlen=%d, limbs=%d)", ErrInvalidFormat, bitlen, limbs)
	}
	if topLimb == 0 {
		return fmt.Errorf("%w: leading zero limb prohibited", ErrInvalidFormat)
	}
	wantTopBits := bitlen - 64*(limbs-1)
	gotTopBits := uint64(bits.Len64(topLimb))
	if gotTopBits != wantTopBits {
		return fmt.Errorf("%w: bitlen mismatch (header=%d, top_bits=%d, want_top_bits=%d)", ErrInvalidFormat, bitlen, gotTopBits, wantTopBits)
	}
	return nil
}

func readExact(r io.Reader, dst []byte) error {
	_, err := io.ReadFull(r, dst)
	if err == nil {
		return nil
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: truncated stream (%v)", ErrInvalidFormat, err)
	}
	return wrapReadErr(err)
}

func assertEOF(r io.Reader) error {
	var extra [1]byte
	n, err := r.Read(extra[:])
	if n > 0 {
		return fmt.Errorf("%w: unexpected trailing bytes", ErrInvalidFormat)
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		n2, err2 := r.Read(extra[:])
		if n2 > 0 {
			return fmt.Errorf("%w: unexpected trailing bytes", ErrInvalidFormat)
		}
		if errors.Is(err2, io.EOF) {
			return nil
		}
		if err2 == nil {
			return fmt.Errorf("%w: trailing read returned no EOF", ErrInvalidFormat)
		}
		err = err2
	}
	return wrapReadErr(err)
}

type modReducer struct {
	m         uint64
	d         uint64
	v         uint64
	shift     uint
	rChunk    uint64
	hasRChunk bool
	acc       uint64
	pow       uint64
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
	return modReducer{m: m, d: d, v: v, shift: shift, pow: 1}
}

func (r *modReducer) reset() {
	r.acc = 0
	if r.m > 1 {
		r.pow = 1
	} else {
		r.pow = 0
	}
}

func (r *modReducer) ensureRChunk() uint64 {
	if !r.hasRChunk {
		_, rc := bits.Div64(1, 0, r.m)
		for range fibcChunkLimbsLog2 {
			rc = mulMod64(rc, rc, r.m)
		}
		r.rChunk = rc
		r.hasRChunk = true
	}
	return r.rChunk
}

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
	var h uint64
	if r.shift == 0 {
		for i := len(limbs) - 1; i >= 0; i-- {
			h = rem128Preinv(h, limbs[i], r.d, r.v)
		}
	} else {
		invShift := 64 - r.shift
		for i := len(limbs) - 1; i >= 0; i-- {
			limb := limbs[i]
			h = rem128Preinv((h<<r.shift)|(limb>>invShift), limb<<r.shift, r.d, r.v) >> r.shift
		}
	}
	if r.pow == 1 && r.acc == 0 {
		r.acc = h
	} else {
		r.acc = addMulMod64(r.acc, h, r.pow, r.m)
	}
	if updatePow {
		r.pow = mulMod64(r.pow, r.ensureRChunk(), r.m)
	}
}

func streamFIBCLimbs(ctx context.Context, r io.Reader, state *fibcFrameState, count uint64) (topWindow []uint64, topLimb uint64, err error) {
	if count == 0 {
		return nil, 0, nil
	}
	chunkCap := min(count, fibcChunkLimbs)
	hasReducers := len(state.reducers) > 0
	buf, limbs := state.ensureBuffers(chunkCap, hasReducers)
	var ring [topWindowKeep]uint64
	var seen uint64
	remaining := count

	for remaining > 0 {
		if cErr := ctx.Err(); cErr != nil {
			return nil, 0, cErr
		}
		batch := min(remaining, fibcChunkLimbs)
		byteLen := int(batch * 8)
		if rErr := readExact(r, buf[:byteLen]); rErr != nil {
			return nil, 0, rErr
		}
		_, _ = state.hasher.Write(buf[:byteLen])
		remaining -= batch
		if hasReducers {
			for i := uint64(0); i < batch; i++ {
				limbs[i] = binary.LittleEndian.Uint64(buf[i*8 : (i+1)*8])
			}
			updateTopWindow(&ring, &seen, limbs[:batch])
			topLimb = limbs[batch-1]
			for i := range state.reducers {
				state.reducers[i].feedChunk(limbs[:batch], remaining > 0)
			}
		} else {
			topLimb = updateTopWindowFromBytes(&ring, &seen, buf[:byteLen], batch)
		}
	}
	return extractTopWindow(&ring, seen), topLimb, nil
}

func updateTopWindowFromBytes(ring *[topWindowKeep]uint64, seen *uint64, raw []byte, batch uint64) uint64 {
	var tail [topWindowKeep]uint64
	keep := int(min(batch, uint64(topWindowKeep)))
	startLimb := batch - uint64(keep)
	*seen += startLimb
	for i := 0; i < keep; i++ {
		off := (startLimb + uint64(i)) * 8
		tail[i] = binary.LittleEndian.Uint64(raw[off : off+8])
	}
	updateTopWindow(ring, seen, tail[:keep])
	return tail[keep-1]
}

func updateTopWindow(ring *[topWindowKeep]uint64, seen *uint64, batch []uint64) {
	start := 0
	if len(batch) > topWindowKeep {
		start = len(batch) - topWindowKeep
		*seen += uint64(start)
	}
	for i := start; i < len(batch); i++ {
		ring[*seen%uint64(topWindowKeep)] = batch[i]
		*seen++
	}
}

func extractTopWindow(ring *[topWindowKeep]uint64, seen uint64) []uint64 {
	keep := int(min(seen, uint64(topWindowKeep)))
	out := make([]uint64, keep)
	start := seen - uint64(keep)
	for i := 0; i < keep; i++ {
		out[i] = ring[(start+uint64(i))%uint64(topWindowKeep)]
	}
	return out
}

// mulMod64 returns (a * b) % m. Callers must ensure m >= 2 and a, b < m.
func mulMod64(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}

// addMulMod64 returns (acc + val*pow) % m. Callers must ensure m >= 2 and acc, val, pow < m.
func addMulMod64(acc, val, pow, m uint64) uint64 {
	term := mulMod64(val, pow, m)
	sum, carry := bits.Add64(acc, term, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

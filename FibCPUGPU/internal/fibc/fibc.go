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
	"math"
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

	fibcChunkLimbs    uint64 = 1 << 15
	maxPreallocLimbs  uint64 = 65536
	topWindowKeep     int    = 8
	streamWriteBufLen int    = 32 * 1024
)

var (
	// ErrInvalidFormat indicates malformed, truncated, trailing, or non-canonical FIBC/FIBS/FIBM/zstd data.
	ErrInvalidFormat = errors.New("invalid binary format")
	// ErrZstdUnavailable indicates zstd cannot be executed locally or via WSL2.
	ErrZstdUnavailable = errors.New("zstd tool unavailable")
	// ErrReadIO indicates a non-EOF underlying stream read failure.
	ErrReadIO = errors.New("stream read I/O error")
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

// LimbsCount returns the exact 64-bit limb count for bitlen without uint64 overflow.
func LimbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
}

// ExpectedByteLen returns 24 + 8*L with uint64 overflow protection.
func ExpectedByteLen(bitlen uint64) (uint64, error) {
	limbs := LimbsCount(bitlen)
	if limbs > (math.MaxUint64-HeaderSize)/8 {
		return 0, fmt.Errorf("%w: bitlen %d limb byte count overflows uint64", ErrInvalidFormat, bitlen)
	}
	return HeaderSize + 8*limbs, nil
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
	if _, err := ExpectedByteLen(bitlen); err != nil {
		return Header{}, err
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
	if _, err := ExpectedByteLen(bitlen); err != nil {
		return hdr, err
	}
	copy(hdr[0:4], Magic)
	binary.LittleEndian.PutUint32(hdr[4:8], Version)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	return hdr, nil
}

// WriteFIBCFrame writes (n, val) as a canonical FIBC v1 frame to w.
func WriteFIBCFrame(w io.Writer, n uint64, val *big.Int) error {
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
	if len(words) == 0 {
		return nil
	}
	var buf [streamWriteBufLen]byte
	pos := 0
	for _, wd := range words {
		binary.LittleEndian.PutUint64(buf[pos:pos+8], uint64(wd))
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
	sum, err := analyzeSingleFIBCFrame(ctx, r, primes, onHeader, false)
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
	var out []Summary
	for {
		sum, err := analyzeSingleFIBCFrame(ctx, r, primes, onHeader, true)
		if err != nil {
			if errors.Is(err, io.EOF) {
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
) (Summary, error) {
	if ctx == nil {
		ctx = context.Background()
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

	hasher := sha256.New()
	_, _ = hasher.Write(rawHdr[:])
	reducers := newModReducers(primes)
	topWindow, topLimb, err := streamFIBCLimbs(ctx, r, hasher, hdr.Limbs, reducers)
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

func readFIBCHeader(r io.Reader, allowCleanEOF bool) (Header, [HeaderSize]byte, error) {
	var raw [HeaderSize]byte
	if allowCleanEOF {
		nRead, err := io.ReadFull(r, raw[:])
		if err != nil {
			if nRead == 0 && errors.Is(err, io.EOF) {
				return Header{}, raw, io.EOF
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return Header{}, raw, fmt.Errorf("%w: truncated FIBC header (%w)", ErrInvalidFormat, err)
			}
			return Header{}, raw, fmt.Errorf("%w: %w", ErrReadIO, err)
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

// ReadTopWindow reads the 24-byte FIBC header and top <= 8 limbs in O(1) Seek I/O.
func ReadTopWindow(rs io.ReadSeeker) (Header, []uint64, error) {
	if rs == nil {
		return Header{}, nil, fmt.Errorf("%w: nil seeker", ErrInvalidFormat)
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return Header{}, nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	hdr, _, err := readFIBCHeader(rs, false)
	if err != nil {
		return Header{}, nil, err
	}
	totalSize, err := rs.Seek(0, io.SeekEnd)
	if err != nil {
		return Header{}, nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	wantSize, err := ExpectedByteLen(hdr.Bitlen)
	if err != nil {
		return Header{}, nil, err
	}
	if totalSize < 0 || uint64(totalSize) != wantSize {
		return Header{}, nil, fmt.Errorf("%w: file size %d != expected %d", ErrInvalidFormat, totalSize, wantSize)
	}
	if hdr.Limbs == 0 {
		return hdr, nil, nil
	}

	keep := min(hdr.Limbs, uint64(topWindowKeep))
	offset := int64(HeaderSize) + int64(hdr.Limbs-keep)*8
	if _, err := rs.Seek(offset, io.SeekStart); err != nil {
		return Header{}, nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	var raw [topWindowKeep * 8]byte
	if err := readExact(rs, raw[:keep*8]); err != nil {
		return Header{}, nil, err
	}
	topLimbs := make([]uint64, keep)
	for i := uint64(0); i < keep; i++ {
		topLimbs[i] = binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8])
	}
	if err := validateTopLimb(hdr.Limbs, hdr.Bitlen, topLimbs[keep-1]); err != nil {
		return Header{}, nil, err
	}
	return hdr, topLimbs, nil
}

func validateTopLimb(limbs, bitlen, topLimb uint64) error {
	if limbs == 0 {
		return nil
	}
	if topLimb == 0 {
		return fmt.Errorf("%w: leading zero limb prohibited", ErrInvalidFormat)
	}
	actualBits := 64*(limbs-1) + uint64(bits.Len64(topLimb))
	if actualBits != bitlen {
		return fmt.Errorf("%w: bitlen mismatch (header=%d, actual=%d)", ErrInvalidFormat, bitlen, actualBits)
	}
	return nil
}

func readExact(r io.Reader, dst []byte) error {
	_, err := io.ReadFull(r, dst)
	if err == nil {
		return nil
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: truncated stream (%w)", ErrInvalidFormat, err)
	}
	return fmt.Errorf("%w: %w", ErrReadIO, err)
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
	return fmt.Errorf("%w: %w", ErrReadIO, err)
}

type modReducer struct {
	m      uint64
	d      uint64
	v      uint64
	shift  uint
	rChunk uint64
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
	_, rChunk := bits.Div64(1, 0, m)
	for i := 0; i < 15; i++ {
		rChunk = mulMod64(rChunk, rChunk, m)
	}
	return modReducer{m: m, d: d, v: v, shift: shift, rChunk: rChunk, pow: 1}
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
	r.acc = addMulMod64(r.acc, h, r.pow, r.m)
	if updatePow {
		r.pow = mulMod64(r.pow, r.rChunk, r.m)
	}
}

func streamFIBCLimbs(ctx context.Context, r io.Reader, hasher hash.Hash, count uint64, reducers []modReducer) (topWindow []uint64, topLimb uint64, err error) {
	if count == 0 {
		return nil, 0, nil
	}
	chunkCap := min(count, fibcChunkLimbs)
	buf := make([]byte, chunkCap*8)
	limbs := make([]uint64, chunkCap)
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
		for i := uint64(0); i < batch; i++ {
			limbs[i] = binary.LittleEndian.Uint64(buf[i*8 : (i+1)*8])
		}
		updateTopWindow(&ring, &seen, limbs[:batch])
		topLimb = limbs[batch-1]
		remaining -= batch
		_, _ = hasher.Write(buf[:byteLen])
		for i := range reducers {
			reducers[i].feedChunk(limbs[:batch], remaining > 0)
		}
	}
	return extractTopWindow(&ring, seen), topLimb, nil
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

func mulMod64(a, b, m uint64) uint64 {
	if m <= 1 {
		return 0
	}
	hi, lo := bits.Mul64(a%m, b%m)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}

func addMulMod64(acc, val, pow, m uint64) uint64 {
	term := mulMod64(val, pow, m)
	sum, carry := bits.Add64(acc, term, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

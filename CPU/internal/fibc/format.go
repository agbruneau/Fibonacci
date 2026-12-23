package fibc

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/bits"
)

const (
	// Magic is the 4-byte ASCII identifier at the start of every FIBC v1 frame.
	Magic = "FIBC"
	// Version is the canonical FIBC binary format version.
	Version uint32 = 1
	// HeaderSize is the fixed 24-byte header size.
	HeaderSize = 24
	// MaxBitlen is the contractual ARC-03 upper bound on frame bit length (2^61),
	// guaranteeing 24 + 8*L fits comfortably in uint64 without overflow.
	MaxBitlen uint64 = 1 << 61

	defaultStreamBufSize = 256 * 1024
	streamBatchWords     = 4096
	streamBatchBytes     = streamBatchWords * 8
)

var (
	// ErrInvalidFormat indicates a malformed, truncated, trailing, or invariant-violating FIBC v1 stream.
	ErrInvalidFormat = errors.New("invalid FIBC v1 format")
	// ErrReadIO indicates a non-EOF underlying stream read failure.
	ErrReadIO = errors.New("stream read I/O error")
)

// Header holds the decoded 24-byte FIBC v1 header.
type Header struct {
	Version uint32
	N       uint64
	Bitlen  uint64
	Limbs   uint64
}

// LimbsCount returns the exact 64-bit limb count L for bitlen without uint64
// overflow: 0 when bitlen == 0, else (bitlen-1)/64 + 1.
func LimbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
}

// ExpectedByteLen returns 24 + 8*L after enforcing bitlen <= MaxBitlen (2^61).
func ExpectedByteLen(bitlen uint64) (uint64, error) {
	if bitlen > MaxBitlen {
		return 0, fmt.Errorf("%w: bitlen %d exceeds MaxBitlen (%d)", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	limbs := LimbsCount(bitlen)
	return HeaderSize + 8*limbs, nil
}

// ValidateHeader checks magic, version, the bitlen==0 iff n==0 invariant, and
// byte-size overflow bounds.
func ValidateHeader(raw [HeaderSize]byte) (Header, error) {
	if string(raw[0:4]) != Magic {
		return Header{}, fmt.Errorf("%w: bad magic %x", ErrInvalidFormat, raw[0:4])
	}
	ver := binary.LittleEndian.Uint32(raw[4:8])
	if ver != Version {
		return Header{}, fmt.Errorf("%w: unsupported version %d", ErrInvalidFormat, ver)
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

// EncodeHeader serializes a 24-byte FIBC v1 header into a fixed array.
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

// ReadHeader reads and validates the 24-byte header from r.
func ReadHeader(r io.Reader) (Header, [HeaderSize]byte, error) {
	var raw [HeaderSize]byte
	if r == nil {
		return Header{}, raw, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	if err := readExact(r, raw[:]); err != nil {
		return Header{}, raw, err
	}
	hdr, err := ValidateHeader(raw)
	if err != nil {
		return Header{}, raw, err
	}
	return hdr, raw, nil
}

// WordsBitLen returns the exact bit length of a normalized little-endian
// big.Word slice (0 when len(words) == 0).
func WordsBitLen(words []big.Word) uint64 {
	// Trim any unnormalized trailing zero words defensively.
	n := len(words)
	for n > 0 && words[n-1] == 0 {
		n--
	}
	if n <= 0 {
		return 0
	}
	topBits := uint64(bits.Len(uint(words[n-1])) & 0x7f)
	return uint64(n-1)*uint64(bits.UintSize) + topBits
}

// WriteBigInt encodes (n, val) as a canonical FIBC v1 frame to w.
func WriteBigInt(w io.Writer, n uint64, val *big.Int) error {
	if w == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	if val == nil || val.Sign() < 0 {
		return fmt.Errorf("%w: negative or nil value", ErrInvalidFormat)
	}
	return WriteWords(w, n, val.Bits())
}

// WriteWords encodes (n, words) as a canonical FIBC v1 frame to w without
// allocating a big.Int wrapper.
func WriteWords(w io.Writer, n uint64, words []big.Word) error {
	if w == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	bitlen := WordsBitLen(words)
	rawHdr, err := EncodeHeader(n, bitlen)
	if err != nil {
		return err
	}
	if _, wErr := w.Write(rawHdr[:]); wErr != nil {
		return wErr
	}
	return streamBigIntLimbs(w, words)
}

// StreamWriter writes one or more concatenated FIBC v1 frames with buffered I/O
// and zero per-frame heap allocations. Callers must call Flush after writing.
type StreamWriter struct {
	bw  *bufio.Writer
	buf [streamBatchBytes]byte
}

// NewStreamWriter creates a buffered FIBC v1 stream writer targeting w.
func NewStreamWriter(w io.Writer) *StreamWriter {
	if w == nil {
		return &StreamWriter{}
	}
	return &StreamWriter{
		bw: bufio.NewWriterSize(w, defaultStreamBufSize),
	}
}

// WriteBigInt writes a single FIBC v1 frame for (n, val) into the buffer.
func (sw *StreamWriter) WriteBigInt(n uint64, val *big.Int) error {
	if sw == nil || sw.bw == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	if val == nil || val.Sign() < 0 {
		return fmt.Errorf("%w: negative or nil value", ErrInvalidFormat)
	}
	return sw.WriteWords(n, val.Bits())
}

// WriteWords writes a single FIBC v1 frame for (n, words) into the buffer with
// zero heap allocations per term.
func (sw *StreamWriter) WriteWords(n uint64, words []big.Word) error {
	if sw == nil || sw.bw == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	bitlen := WordsBitLen(words)
	rawHdr, err := EncodeHeader(n, bitlen)
	if err != nil {
		return err
	}
	if _, err := sw.bw.Write(rawHdr[:]); err != nil {
		return err
	}
	return sw.writeWordsBuffered(words)
}

// Flush flushes all buffered FIBC v1 bytes to the underlying writer.
func (sw *StreamWriter) Flush() error {
	if sw == nil || sw.bw == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	return sw.bw.Flush()
}

// ReadBigInt decodes and validates a single canonical FIBC v1 frame into (n, val),
// rejecting any unexpected trailing bytes.
func ReadBigInt(r io.Reader) (uint64, *big.Int, error) {
	if r == nil {
		return 0, nil, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	n, val, err := readFrame(r, false)
	if err != nil {
		return 0, nil, err
	}
	if tErr := assertEOF(r); tErr != nil {
		return 0, nil, tErr
	}
	return n, val, nil
}

// ReadFrame decodes the next canonical FIBC v1 frame from a concatenated stream.
// Returns io.EOF cleanly when no more frames remain at a frame boundary.
func ReadFrame(r io.Reader) (uint64, *big.Int, error) {
	if r == nil {
		return 0, nil, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	return readFrame(r, true)
}

func readFrame(r io.Reader, allowCleanEOF bool) (uint64, *big.Int, error) {
	var raw [HeaderSize]byte
	nRead, err := io.ReadFull(r, raw[:])
	if err != nil {
		if allowCleanEOF && nRead == 0 && errors.Is(err, io.EOF) {
			return 0, nil, io.EOF
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, nil, fmt.Errorf("%w: truncated stream (%w)", ErrInvalidFormat, err)
		}
		return 0, nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}

	hdr, err := ValidateHeader(raw)
	if err != nil {
		return 0, nil, err
	}
	if hdr.Limbs == 0 {
		return hdr.N, new(big.Int), nil
	}

	words, err := readWordsStreamed(r, hdr.Limbs, hdr.Bitlen)
	if err != nil {
		return 0, nil, err
	}
	return hdr.N, finalizeBigIntWords(words), nil
}

func readWordsStreamed(r io.Reader, count, bitlen uint64) ([]big.Word, error) {
	const chunkLimbs = 4096
	out := makeWordsBuffer(count)
	buf := make([]byte, chunkLimbs*8)
	remaining := count
	var topLimb uint64

	for remaining > 0 {
		batch := chunkLimbs
		byteLen := chunkLimbs * 8
		if remaining < chunkLimbs {
			batch = int(remaining)
			byteLen = batch * 8
		}
		if err := readExact(r, buf[:byteLen]); err != nil {
			return nil, err
		}
		out, topLimb = appendLimbsAsWords(out, buf[:byteLen], batch)
		remaining -= uint64(batch)
	}

	if err := validateTopLimb(count, bitlen, topLimb); err != nil {
		return nil, err
	}
	return out, nil
}

func validateTopLimb(limbs, bitlen, topLimb uint64) error {
	if limbs == 0 {
		return nil
	}
	if topLimb == 0 {
		return fmt.Errorf("%w: leading zero limb prohibited", ErrInvalidFormat)
	}
	topBits := uint64(bits.Len64(topLimb) & 0x7f)
	actualBits := 64*(limbs-1) + topBits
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
	if err == nil {
		n2, err2 := r.Read(extra[:])
		if n2 > 0 {
			return fmt.Errorf("%w: unexpected trailing bytes", ErrInvalidFormat)
		}
		err = err2
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return fmt.Errorf("%w: trailing read returned no EOF", ErrInvalidFormat)
	}
	return fmt.Errorf("%w: %w", ErrReadIO, err)
}

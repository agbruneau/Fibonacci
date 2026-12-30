package fibc

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"slices"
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
	stackWriteLimbs      = 4096
	stackWriteBufBytes   = stackWriteLimbs * 8 // 32768 B
	largeWriteLimbs      = 32768
	largeWriteBufBytes   = largeWriteLimbs * 8 // 256 KiB
	maxPreallocLimbs     = 65536
)

var (
	// ErrInvalidFormat indicates a malformed, truncated, trailing, or invariant-violating FIBC v1 or LUCC v1 stream.
	ErrInvalidFormat = errors.New("invalid FIBC v1 format")
	// ErrTrailingBytes indicates unexpected bytes following a single FIBC v1 or LUCC v1 frame.
	ErrTrailingBytes = fmt.Errorf("%w: trailing bytes after frame", ErrInvalidFormat)
	// ErrReadIO indicates a non-EOF underlying stream read failure.
	ErrReadIO = errors.New("stream read I/O error")
)

// Header holds the decoded 24-byte FIBC v1 or LUCC v1 header.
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

// LimbsBitLen returns the exact bit length of a little-endian uint64 limb slice.
// Trailing zero limbs are trimmed defensively.
func LimbsBitLen(limbs []uint64) uint64 {
	limbs = trimLimbs(limbs)
	if len(limbs) == 0 {
		return 0
	}
	m := len(limbs) - 1
	topBits := bits.Len64(limbs[m])
	return uint64(m&math.MaxInt)*64 + uint64(topBits&0x7f)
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

// ReadHeader reads and validates the 24-byte FIBC v1 header from r.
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

// WriteLimbs encodes (n, limbs) as a canonical FIBC v1 frame to w.
// Trailing zero limbs are trimmed defensively.
func WriteLimbs(w io.Writer, n uint64, limbs []uint64) error {
	if w == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	limbs = trimLimbs(limbs)
	bitlen := LimbsBitLen(limbs)
	rawHdr, err := EncodeHeader(n, bitlen)
	if err != nil {
		return err
	}
	if _, wErr := w.Write(rawHdr[:]); wErr != nil {
		return wErr
	}
	return writeLimbsPayload(w, limbs)
}

// StreamWriter writes one or more concatenated FIBC v1 and/or LUCC v1 frames
// with 256 KiB buffered I/O and zero per-frame heap allocations. Callers must
// call Flush after writing.
type StreamWriter struct {
	bw  *bufio.Writer
	buf [stackWriteBufBytes]byte
}

// NewStreamWriter creates a buffered FIBC/LUCC v1 stream writer targeting w.
func NewStreamWriter(w io.Writer) *StreamWriter {
	if w == nil {
		return &StreamWriter{}
	}
	return &StreamWriter{
		bw: bufio.NewWriterSize(w, defaultStreamBufSize),
	}
}

// WriteLimbs writes a single FIBC v1 frame for (n, limbs) into the buffered
// stream with zero heap allocations per term.
func (sw *StreamWriter) WriteLimbs(n uint64, limbs []uint64) error {
	if sw == nil || sw.bw == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	limbs = trimLimbs(limbs)
	bitlen := LimbsBitLen(limbs)
	rawHdr, err := EncodeHeader(n, bitlen)
	if err != nil {
		return err
	}
	copy(sw.buf[:HeaderSize], rawHdr[:])
	if _, err := sw.bw.Write(sw.buf[:HeaderSize]); err != nil {
		return err
	}
	return sw.writeLimbsBuffered(limbs)
}

// Flush flushes all buffered bytes to the underlying writer.
func (sw *StreamWriter) Flush() error {
	if sw == nil || sw.bw == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	return sw.bw.Flush()
}

// ReadLimbs decodes and validates a single canonical FIBC v1 frame into (n, limbs),
// rejecting any unexpected trailing bytes with ErrTrailingBytes.
func ReadLimbs(r io.Reader) (n uint64, limbs []uint64, err error) {
	if r == nil {
		return 0, nil, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	n, limbs, err = readFrame(r, false)
	if err != nil {
		return 0, nil, err
	}
	if tErr := assertEOF(r); tErr != nil {
		return 0, nil, tErr
	}
	return n, limbs, nil
}

// ReadFrame decodes the next canonical FIBC v1 frame from a concatenated stream.
// Returns io.EOF cleanly when no more frames remain at a frame boundary.
func ReadFrame(r io.Reader) (n uint64, limbs []uint64, err error) {
	if r == nil {
		return 0, nil, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	return readFrame(r, true)
}

func readFrame(r io.Reader, allowCleanEOF bool) (n uint64, limbs []uint64, err error) {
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
		return hdr.N, nil, nil
	}

	limbs, err = readLimbsStreamed(r, hdr.Limbs, hdr.Bitlen)
	if err != nil {
		return 0, nil, err
	}
	return hdr.N, limbs, nil
}

func readLimbsStreamed(r io.Reader, count, bitlen uint64) ([]uint64, error) {
	const chunkLimbs = stackWriteLimbs
	out := makeLimbsBuffer(count)
	var buf [stackWriteBufBytes]byte
	remaining := count
	var topLimb uint64

	for remaining > 0 {
		batch := chunkLimbs
		if remaining < uint64(chunkLimbs) {
			batch = int(remaining)
		}
		byteLen := batch * 8
		if err := readExact(r, buf[:byteLen]); err != nil {
			return nil, err
		}
		out, topLimb = appendLimbsLE(out, buf[:byteLen], batch)
		remaining -= uint64(batch)
	}

	if err := validateTopLimb(count, bitlen, topLimb); err != nil {
		return nil, err
	}
	return out, nil
}

func makeLimbsBuffer(count uint64) []uint64 {
	if count == 0 {
		return nil
	}
	return make([]uint64, 0, min(count, maxPreallocLimbs))
}

func appendLimbsLE(limbs []uint64, raw []byte, batch int) (out []uint64, topLimb uint64) {
	if batch <= 0 {
		return limbs, 0
	}
	oldLen := len(limbs)
	out = slices.Grow(limbs, batch)[:oldLen+batch]
	dst := out[oldLen:]
	_ = raw[batch*8-1]
	_ = dst[batch-1]
	i := 0
	pos := 0
	for ; i+3 < batch; i += 4 {
		dst[i] = binary.LittleEndian.Uint64(raw[pos : pos+8])
		dst[i+1] = binary.LittleEndian.Uint64(raw[pos+8 : pos+16])
		dst[i+2] = binary.LittleEndian.Uint64(raw[pos+16 : pos+24])
		dst[i+3] = binary.LittleEndian.Uint64(raw[pos+24 : pos+32])
		pos += 32
	}
	for ; i < batch; i++ {
		dst[i] = binary.LittleEndian.Uint64(raw[pos : pos+8])
		pos += 8
	}
	return out, dst[batch-1]
}

func encodeLimbsLE64(dst []byte, limbs []uint64) int {
	n := len(limbs)
	if n == 0 {
		return 0
	}
	_ = dst[n*8-1]
	i := 0
	pos := 0
	for ; i+3 < n; i += 4 {
		binary.LittleEndian.PutUint64(dst[pos:pos+8], limbs[i])
		binary.LittleEndian.PutUint64(dst[pos+8:pos+16], limbs[i+1])
		binary.LittleEndian.PutUint64(dst[pos+16:pos+24], limbs[i+2])
		binary.LittleEndian.PutUint64(dst[pos+24:pos+32], limbs[i+3])
		pos += 32
	}
	for ; i < n; i++ {
		binary.LittleEndian.PutUint64(dst[pos:pos+8], limbs[i])
		pos += 8
	}
	return pos
}

func writeLimbsPayload(w io.Writer, limbs []uint64) error {
	if len(limbs) == 0 {
		return nil
	}
	if len(limbs) <= stackWriteLimbs {
		var buf [stackWriteBufBytes]byte
		written := encodeLimbsLE64(buf[:], limbs)
		_, err := w.Write(buf[:written])
		return err
	}
	buf := make([]byte, largeWriteBufBytes)
	for offset := 0; offset < len(limbs); offset += largeWriteLimbs {
		end := min(offset+largeWriteLimbs, len(limbs))
		written := encodeLimbsLE64(buf, limbs[offset:end])
		if _, err := w.Write(buf[:written]); err != nil {
			return err
		}
	}
	return nil
}

func (sw *StreamWriter) writeLimbsBuffered(limbs []uint64) error {
	for offset := 0; offset < len(limbs); offset += stackWriteLimbs {
		end := min(offset+stackWriteLimbs, len(limbs))
		written := encodeLimbsLE64(sw.buf[:], limbs[offset:end])
		if _, err := sw.bw.Write(sw.buf[:written]); err != nil {
			return err
		}
	}
	return nil
}

func trimLimbs(limbs []uint64) []uint64 {
	n := len(limbs)
	for n > 0 && limbs[n-1] == 0 {
		n--
	}
	return limbs[:n]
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

type boundedEOFReader struct {
	r     io.Reader
	empty int
}

func (b *boundedEOFReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if n == 0 && err == nil {
		b.empty++
		if b.empty > 1 {
			return 0, fmt.Errorf("%w: trailing read returned no EOF", ErrInvalidFormat)
		}
	}
	return n, err
}

func assertEOF(r io.Reader) error {
	var extra [1]byte
	br := boundedEOFReader{r: r}
	_, err := io.ReadFull(&br, extra[:1])
	if err == nil {
		return ErrTrailingBytes
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	if errors.Is(err, ErrInvalidFormat) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrReadIO, err)
}

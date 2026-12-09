package fibc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"math/bits"
)

const (
	// Magic is the 4-byte ASCII identifier at the start of every FIBC v1 stream.
	Magic = "FIBC"
	// Version is the canonical FIBC binary format version.
	Version uint32 = 1
	// HeaderSize is the fixed 24-byte header size.
	HeaderSize = 24
)

var (
	// ErrInvalidFormat indicates a malformed, truncated, trailing, or uniqueness-violating FIBC/zstd stream.
	ErrInvalidFormat = errors.New("invalid FIBC v1 format")
	// ErrZstdUnavailable indicates neither zstd nor fib_flint is available to decode a zstd-wrapped stream.
	ErrZstdUnavailable = errors.New("zstd decompression tool unavailable")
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

// LimbsCount returns the exact limb count L for bitlen without uint64 overflow
// (PRD 4.1: 0 if bitlen == 0, else (bitlen - 1)/64 + 1).
func LimbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
}

// ExpectedByteLen returns 24 + 8*L with explicit uint64 overflow protection.
func ExpectedByteLen(bitlen uint64) (uint64, error) {
	limbs := LimbsCount(bitlen)
	if limbs > (math.MaxUint64-HeaderSize)/8 {
		return 0, fmt.Errorf("%w: bitlen %d limb byte count overflows uint64", ErrInvalidFormat, bitlen)
	}
	return HeaderSize + 8*limbs, nil
}

// ValidateHeader checks magic, version, rule 3 (bitlen == 0 iff n == 0), and byte-size overflow bounds.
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
	if err := readExact(r, raw[:]); err != nil {
		return Header{}, raw, err
	}
	hdr, err := ValidateHeader(raw)
	if err != nil {
		return Header{}, raw, err
	}
	return hdr, raw, nil
}

// ReadHeaderOrEOF reads a 24-byte header from r, returning io.EOF cleanly if zero bytes
// remain before the next frame boundary, or ErrInvalidFormat on partial/invalid header.
func ReadHeaderOrEOF(r io.Reader) (Header, [HeaderSize]byte, error) {
	var raw [HeaderSize]byte
	nRead, err := io.ReadFull(r, raw[:])
	if err != nil {
		if nRead == 0 && errors.Is(err, io.EOF) {
			return Header{}, raw, io.EOF
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Header{}, raw, fmt.Errorf("%w: truncated stream (%w)", ErrInvalidFormat, err)
		}
		return Header{}, raw, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	hdr, vErr := ValidateHeader(raw)
	if vErr != nil {
		return Header{}, raw, vErr
	}
	return hdr, raw, nil
}

// ReadFrameBigInt reads one FIBC v1 frame from a multi-frame stream without asserting EOF after it.
// Returns io.EOF cleanly at a frame boundary when the stream is exhausted.
func ReadFrameBigInt(r io.Reader) (uint64, *big.Int, error) {
	hdr, _, err := ReadHeaderOrEOF(r)
	if err != nil {
		return 0, nil, err
	}
	if hdr.Limbs == 0 {
		return hdr.N, new(big.Int), nil
	}
	words, wErr := readWordsStreamed(r, hdr.Limbs, hdr.Bitlen)
	if wErr != nil {
		return 0, nil, wErr
	}
	return hdr.N, finalizeBigIntWords(words), nil
}

// ReadTopWindow reads the 24-byte header and up to the 8 most significant limbs of an
// uncompressed single-frame FIBC v1 file in O(1) I/O using Seek.
func ReadTopWindow(rs io.ReadSeeker) (Header, []uint64, error) {
	if rs == nil {
		return Header{}, nil, fmt.Errorf("%w: nil seeker", ErrInvalidFormat)
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return Header{}, nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	hdr, _, err := ReadHeader(rs)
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

	const maxWindowLimbs uint64 = 8
	keep := min(hdr.Limbs, maxWindowLimbs)
	offset := int64(HeaderSize) + int64(hdr.Limbs-keep)*8
	if _, err := rs.Seek(offset, io.SeekStart); err != nil {
		return Header{}, nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	var raw [maxWindowLimbs * 8]byte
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

// WriteBigInt encodes (n, val) as a canonical FIBC v1 stream to w.
func WriteBigInt(w io.Writer, n uint64, val *big.Int) error {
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

// ReadBigInt decodes and validates a canonical FIBC v1 stream into (n, val).
func ReadBigInt(r io.Reader) (uint64, *big.Int, error) {
	hdr, _, err := ReadHeader(r)
	if err != nil {
		return 0, nil, err
	}
	if hdr.Limbs == 0 {
		if tErr := assertEOF(r); tErr != nil {
			return 0, nil, tErr
		}
		return hdr.N, new(big.Int), nil
	}

	words, err := readWordsStreamed(r, hdr.Limbs, hdr.Bitlen)
	if err != nil {
		return 0, nil, err
	}
	if tErr := assertEOF(r); tErr != nil {
		return 0, nil, tErr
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
		batch := min(remaining, chunkLimbs)
		byteLen := int(batch * 8)
		if err := readExact(r, buf[:byteLen]); err != nil {
			return nil, err
		}
		out, topLimb = appendLimbsAsWords(out, buf[:byteLen], batch)
		remaining -= batch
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
	if err == nil {
		// Retry once in case a Reader returned (0, nil).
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

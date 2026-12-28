package fibc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/bits"
)

const (
	// LucasMagic is the 4-byte ASCII magic prefix of every canonical LUCC v1 frame.
	LucasMagic = "LUCC"
	// LucasVersion is the canonical LUCC format version.
	LucasVersion uint32 = 1
	// LucasBoundaryDomain is the domain separation tag for LucasBoundarySHA256,
	// strictly disjoint from BoundaryDomain ("FIBTITAN-BOUNDARY-V1").
	LucasBoundaryDomain = "FIBTITAN-LUCAS-BOUNDARY-V1"
)

// LucasFrameSummary holds the verified metadata, digests, boundary limbs, and
// modular residues of a canonical LUCC v1 frame.
type LucasFrameSummary struct {
	N                   uint64
	Bitlen              uint64
	Limbs               uint64
	LUCCSHA256          string
	LucasBoundarySHA256 string
	LowLimbs            []uint64
	TopLimbs            []uint64
	Residues            []uint64
}

// MixedFrame holds a single decoded FIBC v1 or LUCC v1 frame from a sequential stream.
type MixedFrame struct {
	IsLucas bool
	Fib     *FrameSummary
	Lucas   *LucasFrameSummary
}

// EncodeLucasHeader encodes and validates a 24-byte canonical LUCC v1 header.
// Bitlen must lie strictly in [1, MaxBitlen] because L(n) >= 1 for all n >= 0.
func EncodeLucasHeader(n, bitlen uint64) ([HeaderSize]byte, error) {
	var hdr [HeaderSize]byte
	if bitlen == 0 || bitlen > MaxBitlen {
		return hdr, fmt.Errorf("%w: invalid LUCC bitlen %d (must be in [1, %d])", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	copy(hdr[0:4], LucasMagic)
	binary.LittleEndian.PutUint32(hdr[4:8], LucasVersion)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	return hdr, nil
}

// DecodeLucasHeader decodes and validates a canonical LUCC v1 header from buf.
func DecodeLucasHeader(buf []byte) (Header, error) {
	if len(buf) < HeaderSize {
		return Header{}, fmt.Errorf("%w: LUCC header length %d < %d", ErrInvalidFormat, len(buf), HeaderSize)
	}
	if string(buf[0:4]) != LucasMagic {
		return Header{}, fmt.Errorf("%w: invalid LUCC magic %q", ErrInvalidFormat, string(buf[0:4]))
	}
	ver := binary.LittleEndian.Uint32(buf[4:8])
	if ver != LucasVersion {
		return Header{}, fmt.Errorf("%w: unsupported LUCC version %d", ErrInvalidFormat, ver)
	}
	n := binary.LittleEndian.Uint64(buf[8:16])
	bitlen := binary.LittleEndian.Uint64(buf[16:24])
	if bitlen == 0 || bitlen > MaxBitlen {
		return Header{}, fmt.Errorf("%w: invalid LUCC bitlen %d (must be in [1, %d])", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	return Header{
		Version: ver,
		N:       n,
		Bitlen:  bitlen,
		Limbs:   LimbsCount(bitlen),
	}, nil
}

// WriteLucasFrame writes a canonical LUCC v1 frame (24 + 8*L bytes LE) to w and
// returns its lowercase SHA-256 hex digest.
func WriteLucasFrame(w io.Writer, n, bitlen uint64, limbs []uint64) (string, error) {
	if w == nil {
		return "", fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	hdr, err := EncodeLucasHeader(n, bitlen)
	if err != nil {
		return "", err
	}
	expectedLimbs := LimbsCount(bitlen)
	if uint64(len(limbs)) != expectedLimbs {
		return "", fmt.Errorf("%w: LUCC limb count %d != expected %d", ErrInvalidFormat, len(limbs), expectedLimbs)
	}
	expectedTopBits := int(bitlen - 64*(expectedLimbs-1))
	if len(limbs) == 0 || bits.Len64(limbs[len(limbs)-1]) != expectedTopBits {
		return "", fmt.Errorf("%w: LUCC top limb bit length mismatch", ErrInvalidFormat)
	}

	if w == io.Discard && len(limbs) <= 64 {
		var frameBuf [HeaderSize + 64*8]byte
		copy(frameBuf[:HeaderSize], hdr[:])
		for i, limb := range limbs {
			off := HeaderSize + i*8
			binary.LittleEndian.PutUint64(frameBuf[off:off+8], limb)
		}
		sum := sha256.Sum256(frameBuf[:HeaderSize+len(limbs)*8])
		return hex.EncodeToString(sum[:]), nil
	}

	h := sha256.New()
	_, _ = h.Write(hdr[:])
	if _, err := w.Write(hdr[:]); err != nil {
		return "", err
	}

	chunkLimbs := min(len(limbs), writeChunkLimbs)
	buf := make([]byte, chunkLimbs*8)
	for offset := 0; offset < len(limbs); offset += chunkLimbs {
		end := min(offset+chunkLimbs, len(limbs))
		nBytes := (end - offset) * 8
		for i, limb := range limbs[offset:end] {
			binary.LittleEndian.PutUint64(buf[i*8:(i+1)*8], limb)
		}
		_, _ = h.Write(buf[:nBytes])
		if _, err := w.Write(buf[:nBytes]); err != nil {
			return "", err
		}
	}
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0])), nil
}

// LucasBoundarySHA256 computes the canonical FIBTITAN-LUCAS-BOUNDARY-V1 SHA-256
// digest over metadata and boundary limbs, domain-separated from FIBC v1.
func LucasBoundarySHA256(n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(LucasBoundaryDomain))
	var raw [8]byte
	writeHashU64(h, &raw, n)
	writeHashU64(h, &raw, bitlen)
	writeHashU64(h, &raw, limbs)
	writeHashU64(h, &raw, uint64(len(lowLimbs)))
	for _, w := range lowLimbs {
		writeHashU64(h, &raw, w)
	}
	writeHashU64(h, &raw, uint64(len(topLimbs)))
	for _, w := range topLimbs {
		writeHashU64(h, &raw, w)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func lucasSummaryFromBody(s *FrameSummary) *LucasFrameSummary {
	return &LucasFrameSummary{
		N:                   s.N,
		Bitlen:              s.Bitlen,
		Limbs:               s.Limbs,
		LUCCSHA256:          s.FIBCSHA256,
		LucasBoundarySHA256: LucasBoundarySHA256(s.N, s.Bitlen, s.Limbs, s.LowLimbs, s.TopLimbs),
		LowLimbs:            s.LowLimbs,
		TopLimbs:            s.TopLimbs,
		Residues:            s.Residues,
	}
}

// InspectSingleLucasFrame validates exactly one LUCC v1 frame from r in O(1) RAM
// and rejects any trailing bytes.
func InspectSingleLucasFrame(r io.Reader, primes []uint64) (*LucasFrameSummary, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrReadIO)
	}
	modStates, err := preparePrimeModStates(primes)
	if err != nil {
		return nil, err
	}

	var hdrRaw [HeaderSize]byte
	if rErr := readFullFrameBytes(r, hdrRaw[:]); rErr != nil {
		return nil, rErr
	}
	hdr, err := DecodeLucasHeader(hdrRaw[:])
	if err != nil {
		return nil, err
	}

	body, _, err := inspectFrameBody(r, hdrRaw[:], hdr, modStates, nil)
	if err != nil {
		return nil, err
	}

	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); err == nil {
		return nil, ErrTrailingBytes
	} else if !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	return lucasSummaryFromBody(body), nil
}

// InspectLucasFrameStream validates a concatenated stream of one or more LUCC v1
// frames in O(1) RAM.
func InspectLucasFrameStream(r io.Reader, primes []uint64, onFrame func(*LucasFrameSummary) error) (int, error) {
	if r == nil {
		return 0, fmt.Errorf("%w: nil reader", ErrReadIO)
	}
	modStates, err := preparePrimeModStates(primes)
	if err != nil {
		return 0, err
	}

	var (
		hdrRaw   [HeaderSize]byte
		chunkBuf []byte
		count    int
	)
	for {
		_, err := io.ReadFull(r, hdrRaw[:])
		if errors.Is(err, io.EOF) {
			if count == 0 {
				return 0, fmt.Errorf("%w: empty LUCC frame stream", ErrInvalidFormat)
			}
			return count, nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return count, fmt.Errorf("%w: truncated LUCC frame header", ErrInvalidFormat)
		}
		if err != nil {
			return count, fmt.Errorf("%w: %w", ErrReadIO, err)
		}

		hdr, err := DecodeLucasHeader(hdrRaw[:])
		if err != nil {
			return count, err
		}
		var body *FrameSummary
		body, chunkBuf, err = inspectFrameBody(r, hdrRaw[:], hdr, modStates, chunkBuf)
		if err != nil {
			return count, err
		}
		count++
		if onFrame != nil {
			if err := onFrame(lucasSummaryFromBody(body)); err != nil {
				return count, err
			}
		}
	}
}

// InspectMixedFrameStream validates a sequential stream of FIBC v1 and/or LUCC v1
// frames (including pair mode FIBC followed by LUCC) in O(1) RAM.
func InspectMixedFrameStream(r io.Reader, primes []uint64, onFrame func(*MixedFrame) error) (int, error) {
	if r == nil {
		return 0, fmt.Errorf("%w: nil reader", ErrReadIO)
	}
	modStates, err := preparePrimeModStates(primes)
	if err != nil {
		return 0, err
	}

	var (
		hdrRaw   [HeaderSize]byte
		chunkBuf []byte
		count    int
	)
	for {
		eof, readErr := readNextStreamHeader(r, hdrRaw[:], count)
		if readErr != nil {
			return count, readErr
		}
		if eof {
			return count, nil
		}
		var frame *MixedFrame
		frame, chunkBuf, err = inspectOneMixedFrame(r, hdrRaw[:], modStates, chunkBuf)
		if err != nil {
			return count, err
		}
		count++
		if onFrame != nil {
			if cbErr := onFrame(frame); cbErr != nil {
				return count, cbErr
			}
		}
	}
}

func readNextStreamHeader(r io.Reader, hdrRaw []byte, count int) (bool, error) {
	_, err := io.ReadFull(r, hdrRaw)
	if errors.Is(err, io.EOF) {
		if count == 0 {
			return false, fmt.Errorf("%w: empty frame stream", ErrInvalidFormat)
		}
		return true, nil
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return false, fmt.Errorf("%w: truncated frame header", ErrInvalidFormat)
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	return false, nil
}

func inspectOneMixedFrame(r io.Reader, hdrRaw []byte, modStates []primeModState, chunkBuf []byte) (*MixedFrame, []byte, error) {
	switch string(hdrRaw[0:4]) {
	case Magic:
		hdr, hErr := DecodeHeader(hdrRaw)
		if hErr != nil {
			return nil, chunkBuf, hErr
		}
		body, nextBuf, bErr := inspectFrameBody(r, hdrRaw, hdr, modStates, chunkBuf)
		if bErr != nil {
			return nil, nextBuf, bErr
		}
		return &MixedFrame{IsLucas: false, Fib: body}, nextBuf, nil
	case LucasMagic:
		hdr, hErr := DecodeLucasHeader(hdrRaw)
		if hErr != nil {
			return nil, chunkBuf, hErr
		}
		body, nextBuf, bErr := inspectFrameBody(r, hdrRaw, hdr, modStates, chunkBuf)
		if bErr != nil {
			return nil, nextBuf, bErr
		}
		return &MixedFrame{IsLucas: true, Lucas: lucasSummaryFromBody(body)}, nextBuf, nil
	default:
		return nil, chunkBuf, fmt.Errorf("%w: unknown frame magic %q", ErrInvalidFormat, string(hdrRaw[0:4]))
	}
}

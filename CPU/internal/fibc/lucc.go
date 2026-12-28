package fibc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
)

const (
	// LucasMagic is the 4-byte ASCII identifier at the start of every LUCC v1 frame.
	LucasMagic = "LUCC"
	// LucasVersion is the canonical LUCC binary format version.
	LucasVersion uint32 = 1
	// LucasBoundaryDomain is the domain separation tag for LucasBoundarySHA256,
	// strictly disjoint from BoundaryDomain.
	LucasBoundaryDomain = "FIBTITAN-LUCAS-BOUNDARY-V1"

	// FrameKindFIBC identifies a canonical FIBC v1 frame in a mixed stream.
	FrameKindFIBC = "fibc"
	// FrameKindLUCC identifies a canonical LUCC v1 frame in a mixed stream.
	FrameKindLUCC = "lucc"
)

// LucasFrameSummary holds the verified metadata, digests, boundary limbs, and
// modular residues of a streamed LUCC v1 frame.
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

// MixedFrame holds a single validated frame from a stream containing FIBC v1
// and/or LUCC v1 frames (for example a pair stream: FIBC v1 followed by LUCC v1).
type MixedFrame struct {
	Kind             string
	FIBC             *FrameSummary
	LUCC             *LucasFrameSummary
	MerkleRootSHA256 string
}

// ValidateLucasHeader checks magic ("LUCC"), version (1), strict bitlen bounds
// (1 <= bitlen <= MaxBitlen, never 0 since L(N) >= 1 for all N >= 0), and
// byte-size overflow bounds.
func ValidateLucasHeader(raw [HeaderSize]byte) (Header, error) {
	if string(raw[0:4]) != LucasMagic {
		return Header{}, fmt.Errorf("%w: bad LUCC magic %x", ErrInvalidFormat, raw[0:4])
	}
	ver := binary.LittleEndian.Uint32(raw[4:8])
	if ver != LucasVersion {
		return Header{}, fmt.Errorf("%w: unsupported LUCC version %d", ErrInvalidFormat, ver)
	}
	nVal := binary.LittleEndian.Uint64(raw[8:16])
	bitlen := binary.LittleEndian.Uint64(raw[16:24])

	if bitlen == 0 {
		return Header{}, fmt.Errorf("%w: LUCC bitlen must be >= 1 (n=%d)", ErrInvalidFormat, nVal)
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

// DecodeLucasHeader validates and decodes a 24-byte LUCC v1 header.
func DecodeLucasHeader(raw [HeaderSize]byte) (Header, error) {
	return ValidateLucasHeader(raw)
}

// EncodeLucasHeader serializes a 24-byte LUCC v1 header into a fixed array.
func EncodeLucasHeader(n, bitlen uint64) ([HeaderSize]byte, error) {
	var hdr [HeaderSize]byte
	if bitlen == 0 {
		return hdr, fmt.Errorf("%w: LUCC bitlen must be >= 1 (n=%d)", ErrInvalidFormat, n)
	}
	if _, err := ExpectedByteLen(bitlen); err != nil {
		return hdr, err
	}
	copy(hdr[0:4], LucasMagic)
	binary.LittleEndian.PutUint32(hdr[4:8], LucasVersion)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	return hdr, nil
}

// ReadLucasHeader reads and validates a 24-byte LUCC v1 header from r.
func ReadLucasHeader(r io.Reader) (Header, [HeaderSize]byte, error) {
	var raw [HeaderSize]byte
	if r == nil {
		return Header{}, raw, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	if err := readExact(r, raw[:]); err != nil {
		return Header{}, raw, err
	}
	hdr, err := ValidateLucasHeader(raw)
	if err != nil {
		return Header{}, raw, err
	}
	return hdr, raw, nil
}

// WriteLucasBigInt encodes (n, val) as a canonical LUCC v1 frame to w.
func WriteLucasBigInt(w io.Writer, n uint64, val *big.Int) error {
	if w == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	if val == nil || val.Sign() <= 0 {
		return fmt.Errorf("%w: non-positive or nil Lucas value", ErrInvalidFormat)
	}
	return WriteLucasWords(w, n, val.Bits())
}

// WriteLucasFrame encodes (n, val) as a canonical LUCC v1 frame to w.
func WriteLucasFrame(w io.Writer, n uint64, val *big.Int) error {
	return WriteLucasBigInt(w, n, val)
}

// WriteLucasWords encodes (n, words) as a canonical LUCC v1 frame to w without
// allocating a big.Int wrapper.
func WriteLucasWords(w io.Writer, n uint64, words []big.Word) error {
	if w == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	words = trimTrailingZeroWords(words)
	bitlen := WordsBitLen(words)
	rawHdr, err := EncodeLucasHeader(n, bitlen)
	if err != nil {
		return err
	}
	if _, wErr := w.Write(rawHdr[:]); wErr != nil {
		return wErr
	}
	return streamBigIntLimbs(w, words)
}

// WriteLucasBigInt writes a single LUCC v1 frame for (n, val) into the buffered stream.
func (sw *StreamWriter) WriteLucasBigInt(n uint64, val *big.Int) error {
	if sw == nil || sw.bw == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	if val == nil || val.Sign() <= 0 {
		return fmt.Errorf("%w: non-positive or nil Lucas value", ErrInvalidFormat)
	}
	return sw.WriteLucasWords(n, val.Bits())
}

// WriteLucasWords writes a single LUCC v1 frame for (n, words) into the buffered
// stream with zero heap allocations per term.
func (sw *StreamWriter) WriteLucasWords(n uint64, words []big.Word) error {
	if sw == nil || sw.bw == nil {
		return fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	words = trimTrailingZeroWords(words)
	bitlen := WordsBitLen(words)
	rawHdr, err := EncodeLucasHeader(n, bitlen)
	if err != nil {
		return err
	}
	if _, err := sw.bw.Write(rawHdr[:]); err != nil {
		return err
	}
	return sw.writeWordsBuffered(words)
}

// ReadLucasBigInt decodes and validates a single canonical LUCC v1 frame into
// (n, val), rejecting any unexpected trailing bytes.
func ReadLucasBigInt(r io.Reader) (uint64, *big.Int, error) {
	if r == nil {
		return 0, nil, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	n, val, err := readLucasFrame(r, false)
	if err != nil {
		return 0, nil, err
	}
	if tErr := assertEOF(r); tErr != nil {
		return 0, nil, tErr
	}
	return n, val, nil
}

// ReadLucasFrame decodes the next canonical LUCC v1 frame from a concatenated
// stream. Returns io.EOF cleanly when no more frames remain at a frame boundary.
func ReadLucasFrame(r io.Reader) (uint64, *big.Int, error) {
	if r == nil {
		return 0, nil, fmt.Errorf("%w: nil reader", ErrInvalidFormat)
	}
	return readLucasFrame(r, true)
}

func readLucasFrame(r io.Reader, allowCleanEOF bool) (uint64, *big.Int, error) {
	var raw [HeaderSize]byte
	nRead, err := io.ReadFull(r, raw[:])
	if err != nil {
		if allowCleanEOF && nRead == 0 && errors.Is(err, io.EOF) {
			return 0, nil, io.EOF
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, nil, fmt.Errorf("%w: truncated LUCC stream (%w)", ErrInvalidFormat, err)
		}
		return 0, nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}

	hdr, err := ValidateLucasHeader(raw)
	if err != nil {
		return 0, nil, err
	}

	words, err := readWordsStreamed(r, hdr.Limbs, hdr.Bitlen)
	if err != nil {
		return 0, nil, err
	}
	return hdr.N, finalizeBigIntWords(words), nil
}

// LucasBoundarySHA256 computes the canonical FIBTITAN-LUCAS-BOUNDARY-V1 SHA-256
// digest over metadata and boundary 64-bit limbs (little-endian), strictly
// domain-separated from BoundarySHA256.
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
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0]))
}

// StreamLucasFrameAndHash encodes (n, words) as a canonical LUCC v1 frame in a
// single pass, computing its SHA-256 digest, optional RFC 6962 Merkle root
// (when merkleChunkBytes > 0), and optionally writing the frame to w.
func StreamLucasFrameAndHash(w io.Writer, n uint64, words []big.Word, merkleChunkBytes uint64) (luccSHA, merkleRoot string, err error) {
	words = trimTrailingZeroWords(words)
	var mb *MerkleBuilder
	if merkleChunkBytes > 0 {
		mb, err = NewMerkleBuilder(merkleChunkBytes)
		if err != nil {
			return "", "", err
		}
	}

	h := sha256.New()
	writers := make([]io.Writer, 0, 3)
	writers = append(writers, h)
	if mb != nil {
		writers = append(writers, mb)
	}
	if w != nil {
		writers = append(writers, w)
	}
	dst := io.MultiWriter(writers...)
	if wErr := WriteLucasWords(dst, n, words); wErr != nil {
		return "", "", wErr
	}

	var sum [sha256.Size]byte
	luccSHA = hex.EncodeToString(h.Sum(sum[:0]))
	if mb != nil {
		root, _, sumErr := mb.Sum()
		if sumErr != nil {
			return "", "", sumErr
		}
		merkleRoot = hex.EncodeToString(root[:])
	}
	return luccSHA, merkleRoot, nil
}

// StreamPairFramesAndHash streams a canonical FIBC v1 frame for F(n) followed
// immediately by a canonical LUCC v1 frame for L(n) in O(1) RAM, computing
// independent SHA-256 digests and optional RFC 6962 Merkle roots for each frame.
func StreamPairFramesAndHash(
	w io.Writer,
	n uint64,
	fibWords, lucasWords []big.Word,
	merkleChunkBytes uint64,
) (fibcSHA, fibMerkle, luccSHA, lucasMerkle string, err error) {
	fibcSHA, fibMerkle, err = StreamFrameAndHash(w, n, fibWords, merkleChunkBytes)
	if err != nil {
		return "", "", "", "", err
	}
	luccSHA, lucasMerkle, err = StreamLucasFrameAndHash(w, n, lucasWords, merkleChunkBytes)
	if err != nil {
		return "", "", "", "", err
	}
	return fibcSHA, fibMerkle, luccSHA, lucasMerkle, nil
}

// InspectSingleLucasFrame validates exactly one LUCC v1 frame from r in O(1)
// RAM and rejects any trailing bytes.
func InspectSingleLucasFrame(r io.Reader, primes []uint64) (*LucasFrameSummary, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrReadIO)
	}
	modStates, err := preparePrimeModStates(primes)
	if err != nil {
		return nil, err
	}

	var hdrRaw [HeaderSize]byte
	if rErr := readExact(r, hdrRaw[:]); rErr != nil {
		return nil, rErr
	}
	hdr, err := ValidateLucasHeader(hdrRaw)
	if err != nil {
		return nil, err
	}

	summary, _, _, err := inspectLucasFrameBody(r, hdrRaw[:], hdr, modStates, nil, 0)
	if err != nil {
		return nil, err
	}

	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); err == nil {
		return nil, ErrTrailingBytes
	} else if !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	return summary, nil
}

// InspectLucasFrameStream validates a concatenated stream of one or more LUCC
// v1 frames in O(1) RAM, invoking onFrame for each validated frame.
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

		hdr, err := ValidateLucasHeader(hdrRaw)
		if err != nil {
			return count, err
		}
		var summary *LucasFrameSummary
		summary, _, chunkBuf, err = inspectLucasFrameBody(r, hdrRaw[:], hdr, modStates, chunkBuf, 0)
		if err != nil {
			return count, err
		}
		count++
		if onFrame != nil {
			if cbErr := onFrame(summary); cbErr != nil {
				return count, cbErr
			}
		}
	}
}

// InspectMixedFrameStream validates a concatenated stream of one or more FIBC v1
// and/or LUCC v1 frames in O(1) RAM without computing per-frame Merkle roots.
func InspectMixedFrameStream(r io.Reader, primes []uint64, onFrame func(*MixedFrame) error) (int, error) {
	return InspectMixedFrameStreamWithMerkle(r, primes, 0, onFrame)
}

// InspectMixedFrameStreamWithMerkle validates a concatenated stream of FIBC v1
// and/or LUCC v1 frames in O(1) RAM, optionally computing an independent RFC 6962
// Merkle root per frame when merkleChunkBytes > 0.
func InspectMixedFrameStreamWithMerkle(
	r io.Reader,
	primes []uint64,
	merkleChunkBytes uint64,
	onFrame func(*MixedFrame) error,
) (int, error) {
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
				return 0, fmt.Errorf("%w: empty frame stream", ErrInvalidFormat)
			}
			return count, nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return count, fmt.Errorf("%w: truncated frame header", ErrInvalidFormat)
		}
		if err != nil {
			return count, fmt.Errorf("%w: %w", ErrReadIO, err)
		}

		var frame *MixedFrame
		frame, chunkBuf, err = inspectOneMixedFrame(r, hdrRaw, modStates, chunkBuf, merkleChunkBytes)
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

func inspectOneMixedFrame(
	r io.Reader,
	hdrRaw [HeaderSize]byte,
	modStates []primeModState,
	chunkBuf []byte,
	merkleChunkBytes uint64,
) (*MixedFrame, []byte, error) {
	switch string(hdrRaw[0:4]) {
	case Magic:
		hdr, err := ValidateHeader(hdrRaw)
		if err != nil {
			return nil, chunkBuf, err
		}
		raw, nextBuf, err := inspectRawFrameBody(r, hdrRaw[:], hdr, modStates, chunkBuf, merkleChunkBytes)
		if err != nil {
			return nil, nextBuf, err
		}
		return &MixedFrame{
			Kind: FrameKindFIBC,
			FIBC: &FrameSummary{
				N:              hdr.N,
				Bitlen:         hdr.Bitlen,
				Limbs:          hdr.Limbs,
				FIBCSHA256:     raw.sha256Hex,
				BoundarySHA256: BoundarySHA256(hdr.N, hdr.Bitlen, hdr.Limbs, raw.lowLimbs, raw.topLimbs),
				LowLimbs:       raw.lowLimbs,
				TopLimbs:       raw.topLimbs,
				Residues:       raw.residues,
			},
			MerkleRootSHA256: raw.merkleRootSHA256,
		}, nextBuf, nil
	case LucasMagic:
		hdr, err := ValidateLucasHeader(hdrRaw)
		if err != nil {
			return nil, chunkBuf, err
		}
		summary, merkleRoot, nextBuf, err := inspectLucasFrameBody(r, hdrRaw[:], hdr, modStates, chunkBuf, merkleChunkBytes)
		if err != nil {
			return nil, nextBuf, err
		}
		return &MixedFrame{
			Kind:             FrameKindLUCC,
			LUCC:             summary,
			MerkleRootSHA256: merkleRoot,
		}, nextBuf, nil
	default:
		return nil, chunkBuf, fmt.Errorf("%w: unknown frame magic %x", ErrInvalidFormat, hdrRaw[0:4])
	}
}

func inspectLucasFrameBody(
	r io.Reader,
	hdrRaw []byte,
	hdr Header,
	modStates []primeModState,
	chunkBuf []byte,
	merkleChunkBytes uint64,
) (summary *LucasFrameSummary, merkleRoot string, nextBuf []byte, err error) {
	raw, nextBuf, err := inspectRawFrameBody(r, hdrRaw, hdr, modStates, chunkBuf, merkleChunkBytes)
	if err != nil {
		return nil, "", nextBuf, err
	}
	summary = &LucasFrameSummary{
		N:                   hdr.N,
		Bitlen:              hdr.Bitlen,
		Limbs:               hdr.Limbs,
		LUCCSHA256:          raw.sha256Hex,
		LucasBoundarySHA256: LucasBoundarySHA256(hdr.N, hdr.Bitlen, hdr.Limbs, raw.lowLimbs, raw.topLimbs),
		LowLimbs:            raw.lowLimbs,
		TopLimbs:            raw.topLimbs,
		Residues:            raw.residues,
	}
	return summary, raw.merkleRootSHA256, nextBuf, nil
}

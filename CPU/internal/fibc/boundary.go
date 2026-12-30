package fibc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
)

const (
	// BoundaryLimbWindow is the maximum number of low and high 64-bit limbs
	// captured per FIBC/LUCC v1 frame for BoundarySHA256 and TitanCert.
	BoundaryLimbWindow = 8
	// BoundaryDomain is the domain separation tag for BoundarySHA256,
	// wire-compatible with GPU/internal/fibc.
	BoundaryDomain = "FIBTITAN-BOUNDARY-V1"
	// StreamChunkLimbs is the maximum number of uint64 limbs read per streaming
	// chunk (128 KiB) during O(1)-RAM frame inspection.
	StreamChunkLimbs = 16384

	initialStreamChunkLimbs = 512
)

// FrameSummary holds the verified metadata, digests, boundary limbs, and
// modular residues of a streamed FIBC v1 frame.
type FrameSummary struct {
	N              uint64
	Bitlen         uint64
	Limbs          uint64
	FIBCSHA256     string
	BoundarySHA256 string
	LowLimbs       []uint64
	TopLimbs       []uint64
	Residues       []uint64
}

// BoundarySHA256 computes the canonical FIBTITAN-BOUNDARY-V1 SHA-256 digest
// over metadata and boundary 64-bit limbs (little-endian).
func BoundarySHA256(n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string {
	return computeBoundaryDigest(BoundaryDomain, n, bitlen, limbs, lowLimbs, topLimbs)
}

func computeBoundaryDigest(domain string, n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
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

// ExtractBoundaryLimbs extracts up to BoundaryLimbWindow (8) lowest and highest
// 64-bit limbs directly from a uint64 limb slice in O(1) time and RAM.
// Trailing zero limbs are trimmed defensively. Returns non-nil empty slices
// when limbs represents zero.
func ExtractBoundaryLimbs(limbs []uint64) (lowLimbs, topLimbs []uint64) {
	limbs = trimLimbs(limbs)
	totalLimbs := len(limbs)
	if totalLimbs == 0 {
		return []uint64{}, []uint64{}
	}
	win := min(totalLimbs, BoundaryLimbWindow)
	lowLimbs = make([]uint64, win)
	topLimbs = make([]uint64, win)
	copy(lowLimbs, limbs[:win])
	copy(topLimbs, limbs[totalLimbs-win:])
	return lowLimbs, topLimbs
}

// StreamFrameAndHash encodes (n, limbs) as a canonical FIBC v1 frame in a
// single pass, computing its SHA-256 digest, optional RFC 6962 Merkle root
// (when merkleChunkBytes > 0), and optionally writing the frame to w (if w != nil).
func StreamFrameAndHash(w io.Writer, n uint64, limbs []uint64, merkleChunkBytes uint64) (fibcSHA, merkleRoot string, err error) {
	limbs = trimLimbs(limbs)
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
	if wErr := WriteLimbs(dst, n, limbs); wErr != nil {
		return "", "", wErr
	}

	var sum [sha256.Size]byte
	fibcSHA = hex.EncodeToString(h.Sum(sum[:0]))
	if mb != nil {
		root, _, sumErr := mb.Sum()
		if sumErr != nil {
			return "", "", sumErr
		}
		merkleRoot = hex.EncodeToString(root[:])
	}
	return fibcSHA, merkleRoot, nil
}

// InspectSingleFrame validates exactly one FIBC v1 frame from r in O(1) RAM
// and rejects any trailing bytes.
func InspectSingleFrame(r io.Reader, primes []uint64) (*FrameSummary, error) {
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
	hdr, err := ValidateHeader(hdrRaw)
	if err != nil {
		return nil, err
	}

	summary, _, err := inspectFrameBody(r, hdrRaw[:], hdr, modStates, nil)
	if err != nil {
		return nil, err
	}

	if tErr := assertEOF(r); tErr != nil {
		return nil, tErr
	}
	return summary, nil
}

// InspectStream validates a concatenated stream of one or more FIBC v1 frames
// in O(1) RAM, invoking onFrame for each validated frame.
func InspectStream(r io.Reader, primes []uint64, onFrame func(*FrameSummary) error) (int, error) {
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

		hdr, err := ValidateHeader(hdrRaw)
		if err != nil {
			return count, err
		}
		var summary *FrameSummary
		summary, chunkBuf, err = inspectFrameBody(r, hdrRaw[:], hdr, modStates, chunkBuf)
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

func inspectFrameBody(
	r io.Reader,
	hdrRaw []byte,
	hdr Header,
	modStates []primeModState,
	chunkBuf []byte,
) (*FrameSummary, []byte, error) {
	raw, nextChunkBuf, err := inspectRawFrameBody(r, hdrRaw, hdr, modStates, chunkBuf, 0)
	if err != nil {
		return nil, nextChunkBuf, err
	}
	summary := &FrameSummary{
		N:              hdr.N,
		Bitlen:         hdr.Bitlen,
		Limbs:          hdr.Limbs,
		FIBCSHA256:     raw.sha256Hex,
		BoundarySHA256: BoundarySHA256(hdr.N, hdr.Bitlen, hdr.Limbs, raw.lowLimbs, raw.topLimbs),
		LowLimbs:       raw.lowLimbs,
		TopLimbs:       raw.topLimbs,
		Residues:       raw.residues,
	}
	return summary, nextChunkBuf, nil
}

type rawFrameInspect struct {
	sha256Hex        string
	merkleRootSHA256 string
	lowLimbs         []uint64
	topLimbs         []uint64
	residues         []uint64
}

func inspectRawFrameBody(
	r io.Reader,
	hdrRaw []byte,
	hdr Header,
	modStates []primeModState,
	chunkBuf []byte,
	merkleChunkBytes uint64,
) (rawFrameInspect, []byte, error) {
	var mb *MerkleBuilder
	if merkleChunkBytes > 0 {
		var err error
		mb, err = NewMerkleBuilder(merkleChunkBytes)
		if err != nil {
			return rawFrameInspect{}, chunkBuf, err
		}
	}

	h := sha256.New()
	writeInspectDigests(h, mb, hdrRaw)

	lowLimbs := make([]uint64, 0, min(hdr.Limbs, BoundaryLimbWindow))
	var topRing [BoundaryLimbWindow]uint64

	residues := make([]uint64, len(modStates))
	basePow := initPrimeBasePow(modStates)

	var (
		limbIdx  uint64
		lastLimb uint64
	)
	maxChunk := uint64(initialStreamChunkLimbs)
	for remaining := hdr.Limbs; remaining > 0; {
		take := min(remaining, maxChunk)
		takeInt := boundedChunkInt(take)
		needBytes := takeInt * 8
		if len(chunkBuf) < needBytes {
			chunkBuf = make([]byte, needBytes)
		}
		buf := chunkBuf[:needBytes]
		if err := readExact(r, buf); err != nil {
			return rawFrameInspect{}, chunkBuf, err
		}
		writeInspectDigests(h, mb, buf)

		if limbIdx < BoundaryLimbWindow {
			needLow := boundedChunkInt(min(take, BoundaryLimbWindow-limbIdx))
			for i := range needLow {
				lowLimbs = append(lowLimbs, binary.LittleEndian.Uint64(buf[i*8:(i+1)*8]))
			}
		}
		captureTopWindow(buf, limbIdx, take, &topRing)
		lastLimb = binary.LittleEndian.Uint64(buf[needBytes-8 : needBytes])
		limbIdx += take

		if len(modStates) > 0 {
			accumulateChunkModPrimes(buf, take, modStates, basePow, residues)
		}

		remaining -= take
		maxChunk = StreamChunkLimbs
	}

	if err := validateTopLimb(hdr.Limbs, hdr.Bitlen, lastLimb); err != nil {
		return rawFrameInspect{}, chunkBuf, err
	}

	var merkleRoot string
	if mb != nil {
		root, _, sumErr := mb.Sum()
		if sumErr != nil {
			return rawFrameInspect{}, chunkBuf, sumErr
		}
		merkleRoot = hex.EncodeToString(root[:])
	}

	var sum [sha256.Size]byte
	return rawFrameInspect{
		sha256Hex:        hex.EncodeToString(h.Sum(sum[:0])),
		merkleRootSHA256: merkleRoot,
		lowLimbs:         lowLimbs,
		topLimbs:         extractTopLimbs(lowLimbs, &topRing, hdr.Limbs),
		residues:         residues,
	}, chunkBuf, nil
}

func writeInspectDigests(h hash.Hash, mb *MerkleBuilder, data []byte) {
	_, _ = h.Write(data)
	if mb != nil {
		_, _ = mb.Write(data)
	}
}

func initPrimeBasePow(modStates []primeModState) []uint64 {
	basePow := make([]uint64, len(modStates))
	for j := range modStates {
		if modStates[j].fastMont63 {
			basePow[j] = modStates[j].r1
		} else {
			basePow[j] = 1
		}
	}
	return basePow
}

func boundedChunkInt(v uint64) int {
	if v > StreamChunkLimbs {
		return StreamChunkLimbs
	}
	return int(v)
}

func captureTopWindow(buf []byte, limbIdx, take uint64, topRing *[BoundaryLimbWindow]uint64) {
	skip := uint64(0)
	if take > BoundaryLimbWindow {
		skip = take - BoundaryLimbWindow
	}
	for i := skip; i < take; i++ {
		off := boundedChunkInt(i) * 8
		topRing[(limbIdx+i)%BoundaryLimbWindow] = binary.LittleEndian.Uint64(buf[off : off+8])
	}
}

func extractTopLimbs(lowLimbs []uint64, topRing *[BoundaryLimbWindow]uint64, totalLimbs uint64) []uint64 {
	if totalLimbs == 0 {
		return []uint64{}
	}
	if totalLimbs <= BoundaryLimbWindow {
		top := make([]uint64, len(lowLimbs))
		copy(top, lowLimbs)
		return top
	}
	top := make([]uint64, BoundaryLimbWindow)
	start := totalLimbs % BoundaryLimbWindow
	for i := range uint64(BoundaryLimbWindow) {
		top[i] = topRing[(start+i)%BoundaryLimbWindow]
	}
	return top
}

func writeHashU64(h hash.Hash, scratch *[8]byte, v uint64) {
	binary.LittleEndian.PutUint64(scratch[:], v)
	_, _ = h.Write(scratch[:])
}

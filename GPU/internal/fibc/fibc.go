package fibc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/bits"
)

const (
	// Magic is the 4-byte ASCII magic prefix of every canonical FIBC v1 frame.
	Magic = "FIBC"
	// Version is the canonical FIBC format version.
	Version uint32 = 1
	// HeaderSize is the fixed byte size of a FIBC v1 header.
	HeaderSize = 24
	// MaxBitlen is the maximum supported bit length (2^61).
	MaxBitlen uint64 = 1 << 61
	// BoundaryLimbWindow is the maximum number of low and high limbs captured per frame.
	BoundaryLimbWindow = 8
	// BoundaryDomain is the domain separation tag for BoundarySHA256.
	BoundaryDomain = "FIBTITAN-BOUNDARY-V1"
	// StreamChunkLimbs is the maximum number of uint64 limbs read per streaming chunk (128 KiB).
	StreamChunkLimbs = 16384

	initialStreamChunkLimbs = 512
	writeChunkLimbs         = 4096
)

var (
	// ErrInvalidFormat indicates a malformed FIBC v1 header, payload, or parameter.
	ErrInvalidFormat = errors.New("fibc: invalid format")
	// ErrTrailingBytes indicates unexpected bytes following a single FIBC v1 frame.
	ErrTrailingBytes = errors.New("fibc: trailing bytes after frame")
	// ErrReadIO indicates an underlying I/O failure while reading a FIBC v1 stream.
	ErrReadIO = errors.New("fibc: read I/O error")
)

// Header holds the decoded fields of a 24-byte FIBC v1 header.
type Header struct {
	Version uint32
	N       uint64
	Bitlen  uint64
	Limbs   uint64
}

// FrameSummary holds the verified metadata, digests, boundary limbs, and modular residues of a FIBC v1 frame.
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

// LimbsCount returns the exact number of 64-bit limbs required to store an integer of length bitlen.
func LimbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return ((bitlen - 1) / 64) + 1
}

// FrameByteSize returns the exact byte length (24 + 8*L) of a FIBC v1 frame for bitlen.
func FrameByteSize(bitlen uint64) (uint64, error) {
	if bitlen > MaxBitlen {
		return 0, fmt.Errorf("%w: bitlen %d exceeds max %d", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	return HeaderSize + 8*LimbsCount(bitlen), nil
}

// EncodeHeader encodes and validates a 24-byte canonical FIBC v1 header.
func EncodeHeader(n, bitlen uint64) ([HeaderSize]byte, error) {
	var hdr [HeaderSize]byte
	if bitlen > MaxBitlen {
		return hdr, fmt.Errorf("%w: bitlen %d exceeds max %d", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	if (n == 0) != (bitlen == 0) {
		return hdr, fmt.Errorf("%w: inconsistent n=%d and bitlen=%d", ErrInvalidFormat, n, bitlen)
	}
	copy(hdr[0:4], Magic)
	binary.LittleEndian.PutUint32(hdr[4:8], Version)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	return hdr, nil
}

// DecodeHeader decodes and validates a canonical FIBC v1 header from the first 24 bytes of buf.
func DecodeHeader(buf []byte) (Header, error) {
	if len(buf) < HeaderSize {
		return Header{}, fmt.Errorf("%w: header length %d < %d", ErrInvalidFormat, len(buf), HeaderSize)
	}
	if string(buf[0:4]) != Magic {
		return Header{}, fmt.Errorf("%w: invalid magic %q", ErrInvalidFormat, string(buf[0:4]))
	}
	ver := binary.LittleEndian.Uint32(buf[4:8])
	if ver != Version {
		return Header{}, fmt.Errorf("%w: unsupported version %d", ErrInvalidFormat, ver)
	}
	n := binary.LittleEndian.Uint64(buf[8:16])
	bitlen := binary.LittleEndian.Uint64(buf[16:24])
	if (n == 0) != (bitlen == 0) {
		return Header{}, fmt.Errorf("%w: inconsistent n=%d and bitlen=%d", ErrInvalidFormat, n, bitlen)
	}
	if bitlen > MaxBitlen {
		return Header{}, fmt.Errorf("%w: bitlen %d exceeds max %d", ErrInvalidFormat, bitlen, MaxBitlen)
	}
	return Header{
		Version: ver,
		N:       n,
		Bitlen:  bitlen,
		Limbs:   LimbsCount(bitlen),
	}, nil
}

// WriteFrame writes a canonical FIBC v1 frame (24 + 8*L bytes LE) to w and returns its lowercase SHA-256 hex digest.
func WriteFrame(w io.Writer, n, bitlen uint64, limbs []uint64) (string, error) {
	if w == nil {
		return "", fmt.Errorf("%w: nil writer", ErrInvalidFormat)
	}
	hdr, err := EncodeHeader(n, bitlen)
	if err != nil {
		return "", err
	}
	expectedLimbs := LimbsCount(bitlen)
	if uint64(len(limbs)) != expectedLimbs {
		return "", fmt.Errorf("%w: limb count %d != expected %d", ErrInvalidFormat, len(limbs), expectedLimbs)
	}
	if expectedLimbs > 0 {
		expectedTopBits := int(bitlen - 64*(expectedLimbs-1))
		if bits.Len64(limbs[expectedLimbs-1]) != expectedTopBits {
			return "", fmt.Errorf("%w: top limb bit length mismatch", ErrInvalidFormat)
		}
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

	if len(limbs) > 0 {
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
	}
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0])), nil
}

// BoundarySHA256 computes the canonical FIBTITAN-BOUNDARY-V1 SHA-256 digest over metadata and boundary limbs.
func BoundarySHA256(n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(BoundaryDomain))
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

// InspectSingleFrame validates exactly one FIBC v1 frame from r in O(1) RAM and rejects any trailing bytes.
func InspectSingleFrame(r io.Reader, primes []uint64) (*FrameSummary, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrReadIO)
	}
	modStates, err := preparePrimeModStates(primes)
	if err != nil {
		return nil, err
	}

	var hdrRaw [HeaderSize]byte
	err = readFullFrameBytes(r, hdrRaw[:])
	if err != nil {
		return nil, err
	}
	hdr, err := DecodeHeader(hdrRaw[:])
	if err != nil {
		return nil, err
	}

	summary, _, err := inspectFrameBody(r, hdrRaw[:], hdr, modStates, nil)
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

// InspectFrameStream validates a concatenated stream of one or more FIBC v1 frames in O(1) RAM.
func InspectFrameStream(r io.Reader, primes []uint64, onFrame func(*FrameSummary) error) (int, error) {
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

		hdr, err := DecodeHeader(hdrRaw[:])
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
			if err := onFrame(summary); err != nil {
				return count, err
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
	h := sha256.New()
	_, _ = h.Write(hdrRaw)

	lowCap := min(hdr.Limbs, BoundaryLimbWindow)
	lowLimbs := make([]uint64, 0, lowCap)
	var topRing [BoundaryLimbWindow]uint64

	residues := make([]uint64, len(modStates))
	basePow := make([]uint64, len(modStates))
	for j := range modStates {
		if modStates[j].fastMont63 {
			basePow[j] = modStates[j].r1
		} else {
			basePow[j] = 1
		}
	}

	var (
		limbIdx  uint64
		lastLimb uint64
	)
	maxChunk := uint64(initialStreamChunkLimbs)
	for remaining := hdr.Limbs; remaining > 0; {
		take := min(remaining, maxChunk)
		needBytes := int(take * 8)
		if len(chunkBuf) < needBytes {
			chunkBuf = make([]byte, needBytes)
		}
		buf := chunkBuf[:needBytes]
		if err := readFullFrameBytes(r, buf); err != nil {
			return nil, chunkBuf, err
		}
		_, _ = h.Write(buf)

		if limbIdx < BoundaryLimbWindow {
			needLow := int(min(take, BoundaryLimbWindow-limbIdx))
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

	if hdr.Limbs > 0 {
		expectedTopBits := int(hdr.Bitlen - 64*(hdr.Limbs-1))
		if bits.Len64(lastLimb) != expectedTopBits {
			return nil, chunkBuf, fmt.Errorf("%w: top limb bit length mismatch", ErrInvalidFormat)
		}
	}

	topLimbs := extractTopLimbs(lowLimbs, &topRing, hdr.Limbs)
	var sum [sha256.Size]byte
	summary := &FrameSummary{
		N:              hdr.N,
		Bitlen:         hdr.Bitlen,
		Limbs:          hdr.Limbs,
		FIBCSHA256:     hex.EncodeToString(h.Sum(sum[:0])),
		BoundarySHA256: BoundarySHA256(hdr.N, hdr.Bitlen, hdr.Limbs, lowLimbs, topLimbs),
		LowLimbs:       lowLimbs,
		TopLimbs:       topLimbs,
		Residues:       residues,
	}
	return summary, chunkBuf, nil
}

func captureTopWindow(buf []byte, limbIdx, take uint64, topRing *[BoundaryLimbWindow]uint64) {
	skip := uint64(0)
	if take > BoundaryLimbWindow {
		skip = take - BoundaryLimbWindow
	}
	for i := skip; i < take; i++ {
		off := int(i * 8)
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

type primeModState struct {
	p             uint64
	p2            uint64
	nInv          uint64
	r1            uint64
	r2            uint64
	r3            uint64
	chunkStepFull uint64
	fastMont63    bool
}

func preparePrimeModStates(primes []uint64) ([]primeModState, error) {
	if len(primes) == 0 {
		return nil, nil
	}
	states := make([]primeModState, len(primes))
	for i, p := range primes {
		if p < 2 {
			return nil, fmt.Errorf("%w: modulus %d must be >= 2", ErrInvalidFormat, p)
		}
		_, r1 := bits.Div64(1, 0, p)
		st := primeModState{p: p, r1: r1}
		if p >= (1<<62) && p < (1<<63) && p&1 == 1 {
			nInv := montNegInv64(p)
			_, r2 := bits.Div64(r1, 0, p)
			r3 := montMul63(r2, r2, p, nInv)
			st.p2 = p << 1
			st.nInv = nInv
			st.r2 = r2
			st.r3 = r3
			st.chunkStepFull = montPow63(r2, StreamChunkLimbs, p, nInv, r1)
			st.fastMont63 = true
		}
		states[i] = st
	}
	return states, nil
}

func accumulateChunkModPrimes(buf []byte, take uint64, states []primeModState, basePow, residues []uint64) {
	for j := range states {
		st := &states[j]
		if st.fastMont63 {
			chunkRem := reduceChunkHornerMSB63(buf, st)
			term := montMul63(chunkRem, basePow[j], st.p, st.nInv)
			res := residues[j] + term
			if res >= st.p {
				res -= st.p
			}
			residues[j] = res
			step := st.chunkStepFull
			if take != StreamChunkLimbs {
				step = montPow63(st.r2, take, st.p, st.nInv, st.r1)
			}
			basePow[j] = montMul63(basePow[j], step, st.p, st.nInv)
			continue
		}
		chunkRem := reduceChunkHornerMSBGeneral(buf, st.p)
		term := mulMod64(chunkRem, basePow[j], st.p)
		residues[j] = addMod64(residues[j], term, st.p)
		step := powMod64(st.r1, take, st.p)
		basePow[j] = mulMod64(basePow[j], step, st.p)
	}
}

// reduceChunkHornerMSB63 evaluates a little-endian limb buffer mod p using 2-way interleaved
// 64-bit Montgomery Horner MSB->LSB with zero DIVQ instructions for odd p in [2^62, 2^63).
func reduceChunkHornerMSB63(buf []byte, st *primeModState) uint64 {
	p := st.p
	p2 := st.p2
	nInv := st.nInv
	r2 := st.r2
	r3 := st.r3

	var acc0, acc1 uint64
	off := len(buf)
	for off >= 16 {
		w0 := binary.LittleEndian.Uint64(buf[off-8 : off])
		w1 := binary.LittleEndian.Uint64(buf[off-16 : off-8])
		if w0 >= p2 {
			w0 -= p2
		}
		if w0 >= p {
			w0 -= p
		}
		if w1 >= p2 {
			w1 -= p2
		}
		if w1 >= p {
			w1 -= p
		}
		acc0 = montMul63(acc0, r3, p, nInv) + w0
		if acc0 >= p {
			acc0 -= p
		}
		acc1 = montMul63(acc1, r3, p, nInv) + w1
		if acc1 >= p {
			acc1 -= p
		}
		off -= 16
	}
	acc := montMul63(acc0, r2, p, nInv) + acc1
	if acc >= p {
		acc -= p
	}
	if off == 8 {
		w := binary.LittleEndian.Uint64(buf[0:8])
		if w >= p2 {
			w -= p2
		}
		if w >= p {
			w -= p
		}
		acc = montMul63(acc, r2, p, nInv) + w
		if acc >= p {
			acc -= p
		}
	}
	return acc
}

func reduceChunkHornerMSBGeneral(buf []byte, p uint64) uint64 {
	var acc uint64
	for off := len(buf); off >= 8; off -= 8 {
		w := binary.LittleEndian.Uint64(buf[off-8 : off])
		_, acc = bits.Div64(acc, w, p)
	}
	return acc
}

func montNegInv64(p uint64) uint64 {
	inv := p
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	return -inv
}

// montMul63 computes (a * b * 2^-64) mod p for odd p < 2^63 and a, b < p with zero DIVQ.
func montMul63(a, b, p, nInv uint64) uint64 {
	tHi, tLo := bits.Mul64(a, b)
	m := tLo * nInv
	mpHi, mpLo := bits.Mul64(m, p)
	_, c := bits.Add64(tLo, mpLo, 0)
	u := tHi + mpHi + c
	if u >= p {
		u -= p
	}
	return u
}

func montPow63(baseMont, exp, p, nInv, oneMont uint64) uint64 {
	res := oneMont
	cur := baseMont
	for exp > 0 {
		if exp&1 != 0 {
			res = montMul63(res, cur, p, nInv)
		}
		cur = montMul63(cur, cur, p, nInv)
		exp >>= 1
	}
	return res
}

func powMod64(base, exp, mod uint64) uint64 {
	res := uint64(1)
	cur := base % mod
	for exp > 0 {
		if exp&1 != 0 {
			res = mulMod64(res, cur, mod)
		}
		cur = mulMod64(cur, cur, mod)
		exp >>= 1
	}
	return res
}

func mulMod64(a, b, mod uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, mod)
	return rem
}

func addMod64(a, b, mod uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 || sum >= mod {
		sum -= mod
	}
	return sum
}

func readFullFrameBytes(r io.Reader, dst []byte) error {
	_, err := io.ReadFull(r, dst)
	if err == nil {
		return nil
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: unexpected EOF", ErrInvalidFormat)
	}
	return fmt.Errorf("%w: %w", ErrReadIO, err)
}

func writeHashU64(h hash.Hash, scratch *[8]byte, v uint64) {
	binary.LittleEndian.PutUint64(scratch[:], v)
	_, _ = h.Write(scratch[:])
}

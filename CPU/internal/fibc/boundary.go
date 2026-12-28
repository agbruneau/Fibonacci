package fibc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"math/bits"
	"runtime"
	"sync"
)

const (
	// BoundaryLimbWindow is the maximum number of low and high 64-bit limbs
	// captured per FIBC v1 frame for BoundarySHA256 and TitanCert.
	BoundaryLimbWindow = 8
	// BoundaryDomain is the domain separation tag for BoundarySHA256,
	// wire-compatible with GPU/internal/fibc.
	BoundaryDomain = "FIBTITAN-BOUNDARY-V1"
	// StreamChunkLimbs is the maximum number of uint64 limbs read per streaming
	// chunk (128 KiB) during O(1)-RAM frame inspection.
	StreamChunkLimbs = 16384

	initialStreamChunkLimbs = 512
	parallelReduceMinWords  = 65536
)

// ErrTrailingBytes indicates unexpected bytes following a single FIBC v1 frame.
var ErrTrailingBytes = errors.New("fibc: trailing bytes after frame")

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
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0]))
}

// ExtractBoundaryLimbsFromWords extracts up to BoundaryLimbWindow (8) lowest
// and highest 64-bit limbs directly from a big.Word slice in O(1) time and RAM.
// Trailing zero words are ignored defensively. Returns non-nil empty slices
// when words represents zero.
func ExtractBoundaryLimbsFromWords(words []big.Word) (lowLimbs, topLimbs []uint64) {
	words = trimTrailingZeroWords(words)
	totalLimbs := wordsLimbCount(words)
	if totalLimbs == 0 {
		return []uint64{}, []uint64{}
	}
	win := min(totalLimbs, BoundaryLimbWindow)
	lowLimbs = make([]uint64, win)
	topLimbs = make([]uint64, win)
	for i := range win {
		lowLimbs[i] = wordLimbAt(words, i)
		topLimbs[i] = wordLimbAt(words, totalLimbs-win+i)
	}
	return lowLimbs, topLimbs
}

// StreamFrameAndHash encodes (n, words) as a canonical FIBC v1 frame in a
// single pass, computing its SHA-256 digest, optional RFC 6962 Merkle root
// (when merkleChunkBytes > 0), and optionally writing the frame to w (if w != nil).
func StreamFrameAndHash(w io.Writer, n uint64, words []big.Word, merkleChunkBytes uint64) (fibcSHA, merkleRoot string, err error) {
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
	if wErr := WriteWords(dst, n, words); wErr != nil {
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

// ReduceWordsModPrimes computes val mod p for each modulus in primes directly
// over words without allocating a full limb copy. For odd 63-bit primes in
// [2^62, 2^63) it uses 2-way interleaved 64-bit Montgomery Horner (zero DIVQ).
func ReduceWordsModPrimes(words []big.Word, primes []uint64) ([]uint64, error) {
	states, err := preparePrimeModStates(primes)
	if err != nil {
		return nil, err
	}
	if len(states) == 0 {
		return []uint64{}, nil
	}
	words = trimTrailingZeroWords(words)
	residues := make([]uint64, len(states))
	if len(words) == 0 {
		return residues, nil
	}

	if len(words) >= parallelReduceMinWords && len(states) > 1 {
		workers := min(len(states), runtime.GOMAXPROCS(0))
		if workers > 1 {
			reduceWordsModPrimesParallel(words, states, residues, workers)
			return residues, nil
		}
	}
	for i := range states {
		residues[i] = reduceWordsSinglePrime(words, &states[i])
	}
	return residues, nil
}

func reduceWordsModPrimesParallel(words []big.Word, states []primeModState, residues []uint64, workers int) {
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := range workers {
		go func(workerID int) {
			defer wg.Done()
			for idx := workerID; idx < len(states); idx += workers {
				residues[idx] = reduceWordsSinglePrime(words, &states[idx])
			}
		}(w)
	}
	wg.Wait()
}

func reduceWords64Mont63(words []big.Word, st *primeModState) uint64 {
	p := st.p
	p2 := st.p2
	nInv := st.nInv
	r2 := st.r2
	r3 := st.r3

	var acc0, acc1 uint64
	i := len(words)
	for i >= 2 {
		w0 := reduceWordMod63(uint64(words[i-1]), p, p2)
		w1 := reduceWordMod63(uint64(words[i-2]), p, p2)
		acc0 = montMul63(acc0, r3, p, nInv) + w0
		if acc0 >= p {
			acc0 -= p
		}
		acc1 = montMul63(acc1, r3, p, nInv) + w1
		if acc1 >= p {
			acc1 -= p
		}
		i -= 2
	}
	acc := montMul63(acc0, r2, p, nInv) + acc1
	if acc >= p {
		acc -= p
	}
	if i == 1 {
		acc = montMul63(acc, r2, p, nInv) + reduceWordMod63(uint64(words[0]), p, p2)
		if acc >= p {
			acc -= p
		}
	}
	return acc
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

	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); err == nil {
		return nil, ErrTrailingBytes
	} else if !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: %w", ErrReadIO, err)
	}
	return summary, nil
}

// InspectFrameStream validates a concatenated stream of one or more FIBC v1
// frames in O(1) RAM, invoking onFrame for each validated frame.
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

func reduceChunkHornerMSB63(buf []byte, st *primeModState) uint64 {
	p := st.p
	p2 := st.p2
	nInv := st.nInv
	r2 := st.r2
	r3 := st.r3

	var acc0, acc1 uint64
	off := len(buf)
	for off >= 16 {
		w0 := reduceWordMod63(binary.LittleEndian.Uint64(buf[off-8:off]), p, p2)
		w1 := reduceWordMod63(binary.LittleEndian.Uint64(buf[off-16:off-8]), p, p2)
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
		w := reduceWordMod63(binary.LittleEndian.Uint64(buf[0:8]), p, p2)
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

func reduceWordMod63(w, p, p2 uint64) uint64 {
	if w >= p2 {
		w -= p2
	}
	if w >= p {
		w -= p
	}
	return w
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

func trimTrailingZeroWords(words []big.Word) []big.Word {
	n := len(words)
	for n > 0 && words[n-1] == 0 {
		n--
	}
	return words[:n]
}

func writeHashU64(h hash.Hash, scratch *[8]byte, v uint64) {
	binary.LittleEndian.PutUint64(scratch[:], v)
	_, _ = h.Write(scratch[:])
}

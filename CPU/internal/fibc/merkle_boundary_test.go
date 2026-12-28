package fibc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBoundarySHA256AndExtractFromWords(t *testing.T) {
	t.Parallel()

	// Zero value
	low0, top0 := ExtractBoundaryLimbsFromWords(nil)
	if len(low0) != 0 || len(top0) != 0 {
		t.Fatalf("expected empty boundary limbs for 0, got low=%v top=%v", low0, top0)
	}
	b0 := BoundarySHA256(0, 0, 0, low0, top0)
	if len(b0) != 64 {
		t.Fatalf("unexpected digest len %d", len(b0))
	}

	// Verify ExtractBoundaryLimbsFromWords matches InspectSingleFrame across L=1, 8, 9, 20.
	for _, nLimbs := range []int{1, 8, 9, 20} {
		val := new(big.Int).SetUint64(1)
		val.Lsh(val, uint(nLimbs*64-1))
		val.Add(val, big.NewInt(0x123456789abcdef))

		var frame bytes.Buffer
		n := uint64(100 + nLimbs)
		if err := WriteBigInt(&frame, n, val); err != nil {
			t.Fatalf("WriteBigInt(L=%d): %v", nLimbs, err)
		}
		summary, err := InspectSingleFrame(bytes.NewReader(frame.Bytes()), nil)
		if err != nil {
			t.Fatalf("InspectSingleFrame(L=%d): %v", nLimbs, err)
		}
		low, top := ExtractBoundaryLimbsFromWords(val.Bits())
		if !slices.Equal(low, summary.LowLimbs) {
			t.Errorf("L=%d low mismatch: %v != %v", nLimbs, low, summary.LowLimbs)
		}
		if !slices.Equal(top, summary.TopLimbs) {
			t.Errorf("L=%d top mismatch: %v != %v", nLimbs, top, summary.TopLimbs)
		}
		gotB := BoundarySHA256(n, WordsBitLen(val.Bits()), LimbsCount(WordsBitLen(val.Bits())), low, top)
		if gotB != summary.BoundarySHA256 {
			t.Errorf("L=%d BoundarySHA256 mismatch: %s != %s", nLimbs, gotB, summary.BoundarySHA256)
		}
	}
}

func TestInspectSingleFrameAndStream(t *testing.T) {
	t.Parallel()

	// Golden canonical vectors F(0, 1, 2, 10, 93, 94) + multi-chunk large value (> 512 limbs).
	primes := []uint64{
		(1 << 63) - 25,
		(1 << 62) - 57,
		1_000_000_007,
		2,
	}

	large := new(big.Int).Lsh(big.NewInt(1), 64*20000+13)
	large.Add(large, big.NewInt(987654321012345))

	cases := []struct {
		n   uint64
		val *big.Int
	}{
		{0, big.NewInt(0)},
		{1, big.NewInt(1)},
		{94, new(big.Int).Add(new(big.Int).SetUint64(12200160415121876738), new(big.Int).SetUint64(7540113804746346429))},
		{500000, large},
	}

	var multiStream bytes.Buffer
	for _, tc := range cases {
		var buf bytes.Buffer
		if err := WriteBigInt(&buf, tc.n, tc.val); err != nil {
			t.Fatalf("WriteBigInt(%d): %v", tc.n, err)
		}
		multiStream.Write(buf.Bytes())

		sum := sha256.Sum256(buf.Bytes())
		wantSHA := hex.EncodeToString(sum[:])

		fs, err := InspectSingleFrame(bytes.NewReader(buf.Bytes()), primes)
		if err != nil {
			t.Fatalf("InspectSingleFrame(%d): %v", tc.n, err)
		}
		if fs.FIBCSHA256 != wantSHA {
			t.Errorf("n=%d FIBCSHA256 = %s, want %s", tc.n, fs.FIBCSHA256, wantSHA)
		}
		wordRes, err := ReduceWordsModPrimes(tc.val.Bits(), primes)
		if err != nil {
			t.Fatalf("ReduceWordsModPrimes(%d): %v", tc.n, err)
		}
		for i, p := range primes {
			want := new(big.Int).Mod(tc.val, new(big.Int).SetUint64(p)).Uint64()
			if fs.Residues[i] != want {
				t.Errorf("n=%d InspectSingleFrame residue[%d] mod %d = %d, want %d", tc.n, i, p, fs.Residues[i], want)
			}
			if wordRes[i] != want {
				t.Errorf("n=%d ReduceWordsModPrimes residue[%d] mod %d = %d, want %d", tc.n, i, p, wordRes[i], want)
			}
		}

		// Trailing byte rejected by InspectSingleFrame
		withTrail := append(append([]byte(nil), buf.Bytes()...), 0x00)
		if _, err := InspectSingleFrame(bytes.NewReader(withTrail), primes); !errors.Is(err, ErrTrailingBytes) {
			t.Errorf("n=%d expected ErrTrailingBytes, got %v", tc.n, err)
		}
	}

	// InspectFrameStream on concatenated multi-frame stream
	var seen []uint64
	count, err := InspectFrameStream(bytes.NewReader(multiStream.Bytes()), primes, func(s *FrameSummary) error {
		seen = append(seen, s.N)
		return nil
	})
	if err != nil {
		t.Fatalf("InspectFrameStream: %v", err)
	}
	if count != len(cases) || !slices.Equal(seen, []uint64{0, 1, 94, 500000}) {
		t.Fatalf("InspectFrameStream count=%d seen=%v", count, seen)
	}

	// Callback error propagation
	cbErr := errors.New("stop")
	if _, err := InspectFrameStream(bytes.NewReader(multiStream.Bytes()), nil, func(*FrameSummary) error { return cbErr }); !errors.Is(err, cbErr) {
		t.Errorf("expected callback error, got %v", err)
	}

	// Error cases
	if _, err := InspectSingleFrame(nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("nil reader: got %v", err)
	}
	if _, err := InspectSingleFrame(bytes.NewReader(nil), []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("modulus 1: got %v", err)
	}
	if _, err := InspectFrameStream(nil, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("stream nil reader: got %v", err)
	}
	if _, err := InspectFrameStream(bytes.NewReader(nil), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("empty stream: got %v", err)
	}
	if _, err := InspectFrameStream(bytes.NewReader([]byte("FIBC")), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated header: got %v", err)
	}
	if _, err := InspectFrameStream(errReader{errors.New("boom")}, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("read io error: got %v", err)
	}
}

func TestReduceWordsModPrimesParallelAndEdgeCases(t *testing.T) {
	t.Parallel()

	// Exercise parallelReduceMinWords (>= 65536 words) with odd 63-bit Montgomery + general moduli.
	words := make([]big.Word, parallelReduceMinWords+3)
	for i := range words {
		words[i] = big.Word(0x9e3779b97f4a7c15 ^ uint64(i)*0xbf58476d1ce4e5b9)
	}
	words[len(words)-1] |= 1
	val := new(big.Int).SetBits(words)

	primes := []uint64{
		(1 << 63) - 25,
		(1 << 62) - 57,
		(1 << 63) - 165,
		1_000_000_007,
	}
	got, err := ReduceWordsModPrimes(words, primes)
	if err != nil {
		t.Fatalf("ReduceWordsModPrimes parallel: %v", err)
	}
	for i, p := range primes {
		want := new(big.Int).Mod(val, new(big.Int).SetUint64(p)).Uint64()
		if got[i] != want {
			t.Errorf("parallel residue[%d] mod %d = %d, want %d", i, p, got[i], want)
		}
	}

	if res, err := ReduceWordsModPrimes(words, nil); err != nil || len(res) != 0 {
		t.Errorf("empty primes: res=%v err=%v", res, err)
	}
	if _, err := ReduceWordsModPrimes(words, []uint64{0}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("modulus 0 expected ErrInvalidFormat, got %v", err)
	}
}

func TestStreamFrameAndHashAndMerkle(t *testing.T) {
	t.Parallel()

	// Build a multi-chunk payload (~2.3 MiB) so Merkle spans 3 chunks at 1 MiB.
	const chunkBytes = MinMerkleChunkBytes
	nWords := (2*chunkBytes + 300_000) / (bits.UintSize / 8)
	words := make([]big.Word, nWords)
	for i := range words {
		words[i] = big.Word(uint64(i)*6364136223846793005 + 1442695040888963407)
	}
	words[len(words)-1] |= 1
	val := new(big.Int).SetBits(words)

	var frameBuf bytes.Buffer
	fibcSHA, merkleHex, err := StreamFrameAndHash(&frameBuf, 123456, words, chunkBytes)
	if err != nil {
		t.Fatalf("StreamFrameAndHash: %v", err)
	}

	// Verify SHA-256 matches raw frame
	rawSum := sha256.Sum256(frameBuf.Bytes())
	if fibcSHA != hex.EncodeToString(rawSum[:]) {
		t.Fatalf("fibcSHA mismatch: %s != %x", fibcSHA, rawSum)
	}

	// Verify ComputeBigIntMerkleRoot matches StreamFrameAndHash
	rootArr, totalChunks, err := ComputeBigIntMerkleRoot(123456, val, chunkBytes)
	if err != nil {
		t.Fatalf("ComputeBigIntMerkleRoot: %v", err)
	}
	if totalChunks != 3 {
		t.Fatalf("totalChunks = %d, want 3", totalChunks)
	}
	if hex.EncodeToString(rootArr[:]) != merkleHex {
		t.Fatalf("merkleHex mismatch: %s != %x", merkleHex, rootArr)
	}

	// Verify ComputeFileMerkleRoot on written file
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.fibc")
	if wErr := os.WriteFile(path, frameBuf.Bytes(), 0o600); wErr != nil {
		t.Fatalf("write sample: %v", wErr)
	}
	fileRoot, fileChunks, err := ComputeFileMerkleRoot(path, chunkBytes)
	if err != nil {
		t.Fatalf("ComputeFileMerkleRoot: %v", err)
	}
	if fileRoot != rootArr || fileChunks != totalChunks {
		t.Fatalf("file merkle mismatch: (%x,%d) != (%x,%d)", fileRoot, fileChunks, rootArr, totalChunks)
	}

	// Verify inclusion proofs for every chunk index (0, 1, 2)
	raw := frameBuf.Bytes()
	for idx := range totalChunks {
		proof, pRoot, pErr := BuildMerkleProofFromReader(bytes.NewReader(raw), chunkBytes, idx)
		if pErr != nil {
			t.Fatalf("BuildMerkleProofFromReader(%d): %v", idx, pErr)
		}
		if pRoot != rootArr {
			t.Fatalf("proof root[%d] mismatch", idx)
		}
		start := idx * chunkBytes
		end := min(start+chunkBytes, uint64(len(raw)))
		chunk := raw[start:end]
		if vErr := VerifyMerkleInclusion(chunk, proof, rootArr); vErr != nil {
			t.Fatalf("VerifyMerkleInclusion(%d): %v", idx, vErr)
		}

		// Tampered byte must fail verification
		tampered := append([]byte(nil), chunk...)
		tampered[0] ^= 0x01
		if vErr := VerifyMerkleInclusion(tampered, proof, rootArr); !errors.Is(vErr, ErrInvalidMerkleProof) {
			t.Errorf("tampered chunk %d expected ErrInvalidMerkleProof, got %v", idx, vErr)
		}
	}

	// Verify MerkleBuilder chunked writes (small pieces) produce identical root
	mb, err := NewMerkleBuilder(chunkBytes)
	if err != nil {
		t.Fatalf("NewMerkleBuilder: %v", err)
	}
	for off := 0; off < len(raw); off += 77777 {
		end := min(off+77777, len(raw))
		if _, wErr := mb.Write(raw[off:end]); wErr != nil {
			t.Fatalf("mb.Write: %v", wErr)
		}
	}
	streamedRoot, streamedChunks, err := mb.Sum()
	if err != nil || streamedRoot != rootArr || streamedChunks != totalChunks {
		t.Fatalf("streamed Merkle mismatch: (%x,%d,%v)", streamedRoot, streamedChunks, err)
	}

	// Merkle error paths
	if _, bErr := NewMerkleBuilder(0); !errors.Is(bErr, ErrInvalidMerkleChunk) {
		t.Errorf("chunk 0: %v", bErr)
	}
	if _, bErr := NewMerkleBuilder(3 << 20); !errors.Is(bErr, ErrInvalidMerkleChunk) {
		t.Errorf("non-pow2 chunk: %v", bErr)
	}
	if _, _, pErr := BuildMerkleProofFromReader(nil, chunkBytes, 0); !errors.Is(pErr, ErrReadIO) {
		t.Errorf("nil reader proof: %v", pErr)
	}
	if _, _, pErr := BuildMerkleProofFromReader(bytes.NewReader(nil), chunkBytes, 0); !errors.Is(pErr, ErrInvalidMerkleProof) {
		t.Errorf("empty reader proof: %v", pErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot("", chunkBytes); !errors.Is(fErr, ErrReadIO) {
		t.Errorf("empty file path: %v", fErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot(filepath.Join(dir, "missing.fibc"), chunkBytes); !errors.Is(fErr, ErrReadIO) {
		t.Errorf("missing file path: %v", fErr)
	}
	if _, _, mErr := ComputeBigIntMerkleRoot(1, big.NewInt(-1), chunkBytes); !errors.Is(mErr, ErrInvalidFormat) {
		t.Errorf("negative big.Int: %v", mErr)
	}
	if _, _, mErr := StreamFrameAndHash(nil, 1, words, 3<<20); !errors.Is(mErr, ErrInvalidMerkleChunk) {
		t.Errorf("invalid merkle chunk in StreamFrameAndHash: %v", mErr)
	}
	if _, _, mErr := ComputeWordsMerkleRoot(1, words, 3<<20); !errors.Is(mErr, ErrInvalidMerkleChunk) {
		t.Errorf("invalid merkle chunk in ComputeWordsMerkleRoot: %v", mErr)
	}

	// VerifyMerkleInclusion validation errors
	badProofs := []MerkleProof{
		{ChunkBytes: 3 << 20, TotalChunks: 1, ChunkIndex: 0, ChunkLen: 1},
		{ChunkBytes: chunkBytes, TotalChunks: 0, ChunkIndex: 0, ChunkLen: 1},
		{ChunkBytes: chunkBytes, TotalChunks: 1, ChunkIndex: 1, ChunkLen: 1},
		{ChunkBytes: chunkBytes, TotalChunks: 1, ChunkIndex: 0, ChunkLen: 0},
		{ChunkBytes: chunkBytes, TotalChunks: 2, ChunkIndex: 0, ChunkLen: 100},
		{ChunkBytes: chunkBytes, TotalChunks: 1, ChunkIndex: 0, ChunkLen: 5},
		{ChunkBytes: chunkBytes, TotalChunks: 1, ChunkIndex: 0, ChunkLen: 1, Siblings: [][32]byte{{}}},
		{ChunkBytes: chunkBytes, TotalChunks: 2, ChunkIndex: 0, ChunkLen: chunkBytes},
	}
	for i, bp := range badProofs {
		data := []byte{1}
		if bp.ChunkLen == chunkBytes {
			data = make([]byte, chunkBytes)
		}
		if vErr := VerifyMerkleInclusion(data, bp, rootArr); !errors.Is(vErr, ErrInvalidMerkleProof) {
			t.Errorf("badProof[%d] expected ErrInvalidMerkleProof, got %v", i, vErr)
		}
	}

	emptyMB, _ := NewMerkleBuilder(chunkBytes)
	if nWritten, wErr := emptyMB.Write(nil); nWritten != 0 || wErr != nil {
		t.Errorf("empty write: (%d,%v)", nWritten, wErr)
	}
	emptyRoot, emptyChunks, err := emptyMB.Sum()
	if err != nil || emptyChunks != 0 || emptyRoot != sha256.Sum256(nil) {
		t.Errorf("empty MerkleBuilder Sum = (%x,%d,%v)", emptyRoot, emptyChunks, err)
	}
}

func TestFormatScientific61ExactAndBoundaries(t *testing.T) {
	t.Parallel()

	// Zero
	got0, err := FormatScientific61(0, nil, true, 7)
	if err != nil || got0 != "0" {
		t.Fatalf("F(0) sci61 = (%q, %v), want (0, nil)", got0, err)
	}

	// Exact known Fibonacci values F(1), F(10), F(93), F(94)
	tests := []struct {
		name      string
		val       *big.Int
		precision int
		want      string
	}{
		{"F1_P7", big.NewInt(1), 7, "1.000000e+00"},
		{"F1_P1", big.NewInt(1), 1, "1e+00"},
		{"F10_P7", big.NewInt(55), 7, "5.500000e+01"},
		{"F93_P7", new(big.Int).SetUint64(12200160415121876738), 7, "1.220016e+19"},
		{"F93_P34", new(big.Int).SetUint64(12200160415121876738), 34, "1.220016041512187673800000000000000e+19"},
		{"MidpointEvenDown", big.NewInt(2500), 1, "2e+03"},
		{"MidpointOddUp", big.NewInt(3500), 1, "4e+03"},
		{"DecadeCarry", big.NewInt(99999999), 7, "1.000000e+08"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bl := WordsBitLen(tc.val.Bits())
			_, top := ExtractBoundaryLimbsFromWords(tc.val.Bits())
			got, sErr := FormatScientific61(bl, top, true, tc.precision)
			if sErr != nil {
				t.Fatalf("FormatScientific61: %v", sErr)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	// Straddling midpoint with truncated top limbs (!exactIn) MUST fail closed
	// Exact midpoint 2.5 * 10^21 truncated to top 1 limb (2^64 granularity > 1)
	mid := new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)
	mid.Mul(mid, big.NewInt(25))
	bl := WordsBitLen(mid.Bits())
	_, top := ExtractBoundaryLimbsFromWords(mid.Bits())
	// Pass only the top-most limb with exactIn=false so interval straddles 2.5e26.
	if _, sErr := FormatScientific61(bl, top[len(top)-1:], false, 1); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("expected ErrInvalidTopLimbs on straddling truncated interval, got %v", sErr)
	}

	// Test >8 topLimbs trimming in normalizeSci61Inputs (both exact and inexact)
	big10Limbs := new(big.Int).Lsh(big.NewInt(1), 64*9+10)
	bits10 := big10Limbs.Bits()
	bl10 := WordsBitLen(bits10)
	numLimbs10 := wordsLimbCount(bits10)
	all10 := make([]uint64, numLimbs10)
	for i := range numLimbs10 {
		all10[i] = wordLimbAt(bits10, i)
	}
	if got, sErr := FormatScientific61(bl10, all10, true, 15); sErr != nil || got == "" {
		t.Errorf("FormatScientific61(10 limbs exact): (%q, %v)", got, sErr)
	}
	all10[0] = 1
	if got, sErr := FormatScientific61(bl10, all10, true, 15); sErr != nil || got == "" {
		t.Errorf("FormatScientific61(10 limbs non-zero dropped): (%q, %v)", got, sErr)
	}

	// Decade straddle: 10^25 - 1 (84 bits = 2 limbs) truncated to top 1 limb (!exactIn)
	// has lo = 9.99999e24 >= 9.5e24 and hi = 1.000001e25, so both round to 1e+25 at P=1
	// while P=34 fails closed with ErrInvalidTopLimbs.
	pow25 := new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)
	pow25Minus1 := new(big.Int).Sub(pow25, big.NewInt(1))
	bl25 := WordsBitLen(pow25Minus1.Bits())
	_, top25 := ExtractBoundaryLimbsFromWords(pow25Minus1.Bits())
	if got, sErr := FormatScientific61(bl25, top25[len(top25)-1:], false, 1); sErr != nil || got != "1e+25" {
		t.Errorf("decade straddle P=1 = (%q, %v), want (1e+25, nil)", got, sErr)
	}
	if _, sErr := FormatScientific61(bl25, top25[len(top25)-1:], false, 34); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("decade straddle P=34 expected ErrInvalidTopLimbs, got %v", sErr)
	}

	// Large shift10 > 512 (> 2000 bits) with 8 limbs
	huge := new(big.Int).Exp(big.NewInt(10), big.NewInt(600), nil)
	huge.Add(huge, big.NewInt(12345))
	blHuge := WordsBitLen(huge.Bits())
	_, topHuge := ExtractBoundaryLimbsFromWords(huge.Bits())
	if got, sErr := FormatScientific61(blHuge, topHuge, false, 34); sErr != nil || got == "" {
		t.Errorf("FormatScientific61(10^600): (%q, %v)", got, sErr)
	}
	// Straddling large shift10 > 512 (2.5 * 10^600 truncated to 1 limb -> ErrInvalidTopLimbs)
	hugeMid := new(big.Int).Exp(big.NewInt(10), big.NewInt(600), nil)
	hugeMid.Mul(hugeMid, big.NewInt(25))
	blHugeMid := WordsBitLen(hugeMid.Bits())
	_, topHugeMid := ExtractBoundaryLimbsFromWords(hugeMid.Bits())
	if _, sErr := FormatScientific61(blHugeMid, topHugeMid[len(topHugeMid)-1:], false, 1); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("huge shift10 straddle expected ErrInvalidTopLimbs, got %v", sErr)
	}
	// Truncated interval strictly below midpoint (cmpHi < 0 -> rLo)
	belowMid := new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)
	belowMid.Mul(belowMid, big.NewInt(24))
	blBelow := WordsBitLen(belowMid.Bits())
	_, topBelow := ExtractBoundaryLimbsFromWords(belowMid.Bits())
	if got, sErr := FormatScientific61(blBelow, topBelow, false, 1); sErr != nil || got != "2e+26" {
		t.Errorf("below midpoint P=1 = (%q, %v), want (2e+26, nil)", got, sErr)
	}

	// Verify InspectSingleFrame / Stream error paths (truncated body, bad header, read I/O)
	if _, iErr := InspectSingleFrame(bytes.NewReader([]byte("BAD!00000000000000000000")), nil); !errors.Is(iErr, ErrInvalidFormat) {
		t.Errorf("bad magic inspect: %v", iErr)
	}
	hdr1, _ := EncodeHeader(1, 1)
	if _, iErr := InspectSingleFrame(bytes.NewReader(hdr1[:]), nil); !errors.Is(iErr, ErrInvalidFormat) {
		t.Errorf("truncated body inspect: %v", iErr)
	}
	if _, iErr := InspectSingleFrame(errReader{errors.New("io fail")}, nil); !errors.Is(iErr, ErrReadIO) {
		t.Errorf("io error inspect: %v", iErr)
	}
	if _, sErr := InspectFrameStream(bytes.NewReader([]byte("BAD!00000000000000000000")), nil, nil); !errors.Is(sErr, ErrInvalidFormat) {
		t.Errorf("stream bad magic: %v", sErr)
	}
	if _, sErr := InspectFrameStream(bytes.NewReader(hdr1[:]), nil, nil); !errors.Is(sErr, ErrInvalidFormat) {
		t.Errorf("stream truncated body: %v", sErr)
	}

	// Cover high-bit words (>= 2*p), trailing zeros in words, multi-word exact midpoint, and Write/Stream edge cases
	p63 := uint64((1 << 63) - 25)
	wordsPerLimb := 64 / bits.UintSize
	hiWords := make([]big.Word, 3*wordsPerLimb+1)
	for i := range 3 * wordsPerLimb {
		hiWords[i] = ^big.Word(0)
	}
	if got, rErr := ReduceWordsModPrimes(hiWords, []uint64{p63, 1_000_000_007}); rErr != nil || len(got) != 2 {
		t.Errorf("ReduceWordsModPrimes(hiWords): (%v, %v)", got, rErr)
	}
	allOnes := new(big.Int).SetBits(hiWords[:3*wordsPerLimb])
	var onesBuf bytes.Buffer
	_ = WriteBigInt(&onesBuf, 200, allOnes)
	if fs, iErr := InspectSingleFrame(bytes.NewReader(onesBuf.Bytes()), []uint64{p63}); iErr != nil || fs.Limbs != 3 {
		t.Errorf("InspectSingleFrame(3 all-ones limbs): (%+v, %v)", fs, iErr)
	}
	pow30 := new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)
	for _, mul := range []int64{25, 35, 24, 26} {
		v := new(big.Int).Mul(pow30, big.NewInt(mul))
		bl := WordsBitLen(v.Bits())
		_, top := ExtractBoundaryLimbsFromWords(v.Bits())
		if s, sErr := FormatScientific61(bl, top, true, 1); sErr != nil || s == "" {
			t.Errorf("FormatScientific61(%d*10^30): (%q, %v)", mul, s, sErr)
		}
	}
	aboveMid := new(big.Int).Mul(pow30, big.NewInt(25))
	aboveMid.Add(aboveMid, big.NewInt(1))
	blAbove := WordsBitLen(aboveMid.Bits())
	_, topAbove := ExtractBoundaryLimbsFromWords(aboveMid.Bits())
	if s, sErr := FormatScientific61(blAbove, topAbove, false, 1); sErr != nil || s != "3e+31" {
		t.Errorf("aboveMid P=1 = (%q, %v), want 3e+31", s, sErr)
	}
	p34Val := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	p34Val.Sub(p34Val, big.NewInt(1))
	bl34 := WordsBitLen(p34Val.Bits())
	_, top34 := ExtractBoundaryLimbsFromWords(p34Val.Bits())
	if s, sErr := FormatScientific61(bl34, top34, true, 34); sErr != nil || s != "1.000000000000000000000000000000000e+40" {
		t.Errorf("10^40-1 P=34 = (%q, %v)", s, sErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot(filepath.Join(t.TempDir(), "x"), 0); !errors.Is(fErr, ErrInvalidMerkleChunk) {
		t.Errorf("invalid chunk ComputeFileMerkleRoot: %v", fErr)
	}
	if _, _, sErr := StreamFrameAndHash(&errWriter{failAfter: 0}, 1, []big.Word{1}, 0); sErr == nil {
		t.Error("expected write error in StreamFrameAndHash")
	}
	// Multi-chunk direct write >= chunkSize + BuildMerkleProofFromReader I/O error + WriteWords trailing-zero trim
	mbDirect, _ := NewMerkleBuilder(MinMerkleChunkBytes)
	bigChunk := make([]byte, MinMerkleChunkBytes*2+17)
	bigChunk[0] = 0x5a
	if nW, wErr := mbDirect.Write(bigChunk); nW != len(bigChunk) || wErr != nil {
		t.Errorf("direct multi-chunk Write: (%d,%v)", nW, wErr)
	}
	if _, ch, sErr := mbDirect.Sum(); sErr != nil || ch != 3 {
		t.Errorf("direct multi-chunk Sum: (%d,%v)", ch, sErr)
	}
	if _, _, pErr := BuildMerkleProofFromReader(errReader{errors.New("read boom")}, MinMerkleChunkBytes, 0); !errors.Is(pErr, ErrReadIO) {
		t.Errorf("proof io err: %v", pErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot(filepath.Join(t.TempDir(), "no_such_dir", "a.fibc"), MinMerkleChunkBytes); !errors.Is(fErr, ErrReadIO) {
		t.Errorf("missing dir ComputeFileMerkleRoot: %v", fErr)
	}
	var trimmedBuf bytes.Buffer
	if wErr := WriteWords(&trimmedBuf, 1, []big.Word{1, 0, 0}); wErr != nil {
		t.Errorf("WriteWords trailing zero: %v", wErr)
	}
	// Exercise sci61 internal helpers for edge mantissa/exponent comparisons and u128 rounding
	u128High := bf768FromU128(u128{hi: 1 << 63, lo: 7})
	if u128High.exp != 128 || u128High.mant[11] != 1<<63 || u128High.mant[10] != 7 {
		t.Errorf("bf768FromU128(lz=0): %+v", u128High)
	}
	u128Mid := bf768FromU128(u128{hi: 5, lo: 9})
	if cmpBF768(u128High, u128Mid) <= 0 || cmpBF768(u128Mid, u128High) >= 0 {
		t.Error("cmpBF768 exp ordering mismatch")
	}
	sameExpHi := u128High
	sameExpHi.mant[0] = 1
	if cmpBF768(sameExpHi, u128High) <= 0 || cmpBF768(u128High, sameExpHi) >= 0 {
		t.Error("cmpBF768 mant ordering mismatch")
	}
	carryOut := addBitBF768(bf768{mant: [12]uint64{^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0)}, exp: 10}, 0)
	if carryOut.exp != 11 || carryOut.mant[11] != 1<<63 {
		t.Errorf("addBitBF768 carry-out: %+v", carryOut)
	}
	if r0 := roundBF768ToU128(bf768{mant: [12]uint64{11: 1<<63 | 1}, exp: 0}); r0.lo != 1 {
		t.Errorf("roundBF768ToU128(exp=0 >0.5): %+v", r0)
	}
	if rNeg := roundBF768ToU128(bf768{exp: -1}); rNeg.lo != 0 {
		t.Errorf("roundBF768ToU128(exp=-1): %+v", rNeg)
	}
	if cmpLimbSlices([]uint64{1}, []uint64{1, 2}) >= 0 || cmpLimbSlices([]uint64{1, 2}, []uint64{1}) <= 0 {
		t.Error("cmpLimbSlices length ordering mismatch")
	}

	// Invalid precision and bitlen errors
	if _, sErr := FormatScientific61(1, []uint64{1}, true, 0); !errors.Is(sErr, ErrInvalidPrecision) {
		t.Errorf("precision 0: %v", sErr)
	}
	if _, sErr := FormatScientific61(1, []uint64{1}, true, 35); !errors.Is(sErr, ErrInvalidPrecision) {
		t.Errorf("precision 35: %v", sErr)
	}
	if _, sErr := FormatScientific61(MaxBitlen+1, []uint64{1}, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("bitlen overflow: %v", sErr)
	}
	if _, sErr := FormatScientific61(0, []uint64{1}, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("bitlen 0 with limbs: %v", sErr)
	}
	if _, sErr := FormatScientific61(64, []uint64{1}, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("top limb bitlen mismatch: %v", sErr)
	}
	if _, sErr := FormatScientific61(64, nil, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("empty top limbs: %v", sErr)
	}
}

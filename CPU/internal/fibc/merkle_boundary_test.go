package fibc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBoundaryExtractAndDigests(t *testing.T) {
	t.Parallel()

	// Zero value must return non-nil empty slices.
	low0, top0 := ExtractBoundaryLimbs(nil)
	if low0 == nil || top0 == nil || len(low0) != 0 || len(top0) != 0 {
		t.Fatalf("expected non-nil empty boundary limbs for 0, got low=%#v top=%#v", low0, top0)
	}
	lowZ, topZ := ExtractBoundaryLimbs([]uint64{0, 0})
	if lowZ == nil || topZ == nil || len(lowZ) != 0 || len(topZ) != 0 {
		t.Fatalf("expected non-nil empty boundary limbs for all-zeros, got low=%#v top=%#v", lowZ, topZ)
	}
	b0 := BoundarySHA256(0, 0, 0, low0, top0)
	if len(b0) != 64 {
		t.Fatalf("unexpected digest len %d", len(b0))
	}

	// Verify ExtractBoundaryLimbs matches InspectSingleFrame across L=1, 8, 9, 15, 16, 20.
	for _, nLimbs := range []int{1, 8, 9, 15, 16, 20} {
		val := new(big.Int).SetUint64(1)
		val.Lsh(val, uint(nLimbs*64-1))
		val.Add(val, big.NewInt(0x123456789abcdef))
		limbs := bigIntToLimbs(val)

		var frame bytes.Buffer
		n := uint64(100 + nLimbs)
		if err := WriteLimbs(&frame, n, limbs); err != nil {
			t.Fatalf("WriteLimbs(L=%d): %v", nLimbs, err)
		}
		summary, err := InspectSingleFrame(bytes.NewReader(frame.Bytes()), nil)
		if err != nil {
			t.Fatalf("InspectSingleFrame(L=%d): %v", nLimbs, err)
		}
		low, top := ExtractBoundaryLimbs(limbs)
		if !slices.Equal(low, summary.LowLimbs) {
			t.Errorf("L=%d low mismatch: %v != %v", nLimbs, low, summary.LowLimbs)
		}
		if !slices.Equal(top, summary.TopLimbs) {
			t.Errorf("L=%d top mismatch: %v != %v", nLimbs, top, summary.TopLimbs)
		}
		gotB := BoundarySHA256(n, LimbsBitLen(limbs), LimbsCount(LimbsBitLen(limbs)), low, top)
		if gotB != summary.BoundarySHA256 {
			t.Errorf("L=%d BoundarySHA256 mismatch: %s != %s", nLimbs, gotB, summary.BoundarySHA256)
		}
		if gotB == LucasBoundarySHA256(n, LimbsBitLen(limbs), LimbsCount(LimbsBitLen(limbs)), low, top) {
			t.Errorf("L=%d BoundarySHA256 collided with LucasBoundarySHA256", nLimbs)
		}
	}
}

func TestReduceModPrimesAndInspectStream(t *testing.T) {
	t.Parallel()

	primes := []uint64{
		(1 << 63) - 25,  // odd in [2^62, 2^63) -> Montgomery 2-way
		(1 << 62) - 57,  // odd < 2^62 -> bits.Div64 fallback
		(1 << 62) + 2,   // even in [2^62, 2^63) -> bits.Div64 fallback
		1_000_000_007,   // small prime -> bits.Div64
		2,               // 2 -> bits.Div64
		^uint64(0) - 58, // 2^64 - 59 (>= 2^63) -> bits.Div64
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
		limbs := bigIntToLimbs(tc.val)
		var buf bytes.Buffer
		if err := WriteLimbs(&buf, tc.n, limbs); err != nil {
			t.Fatalf("WriteLimbs(%d): %v", tc.n, err)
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
		limbRes, err := ReduceModPrimes(limbs, primes)
		if err != nil {
			t.Fatalf("ReduceModPrimes(%d): %v", tc.n, err)
		}
		for i, p := range primes {
			want := new(big.Int).Mod(tc.val, new(big.Int).SetUint64(p)).Uint64()
			if fs.Residues[i] != want {
				t.Errorf("n=%d InspectSingleFrame residue[%d] mod %d = %d, want %d", tc.n, i, p, fs.Residues[i], want)
			}
			if limbRes[i] != want {
				t.Errorf("n=%d ReduceModPrimes residue[%d] mod %d = %d, want %d", tc.n, i, p, limbRes[i], want)
			}
		}

		withTrail := append(append([]byte(nil), buf.Bytes()...), 0x00)
		if _, err := InspectSingleFrame(bytes.NewReader(withTrail), primes); !errors.Is(err, ErrTrailingBytes) || !errors.Is(err, ErrInvalidFormat) {
			t.Errorf("n=%d expected ErrTrailingBytes, got %v", tc.n, err)
		}
	}

	var seen []uint64
	count, err := InspectStream(bytes.NewReader(multiStream.Bytes()), primes, func(s *FrameSummary) error {
		seen = append(seen, s.N)
		return nil
	})
	if err != nil {
		t.Fatalf("InspectStream: %v", err)
	}
	if count != len(cases) || !slices.Equal(seen, []uint64{0, 1, 94, 500000}) {
		t.Fatalf("InspectStream count=%d seen=%v", count, seen)
	}

	cbErr := errors.New("stop")
	if _, err := InspectStream(bytes.NewReader(multiStream.Bytes()), nil, func(*FrameSummary) error { return cbErr }); !errors.Is(err, cbErr) {
		t.Errorf("expected callback error, got %v", err)
	}

	if _, err := InspectSingleFrame(nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("nil reader: got %v", err)
	}
	if _, err := InspectSingleFrame(bytes.NewReader(nil), []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("modulus 1: got %v", err)
	}
	if _, err := InspectStream(nil, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("stream nil reader: got %v", err)
	}
	if _, err := InspectStream(bytes.NewReader(nil), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("empty stream: got %v", err)
	}
	if _, err := InspectStream(bytes.NewReader([]byte("FIBC")), nil, nil); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("truncated header: got %v", err)
	}
	if _, err := InspectStream(errReader{errors.New("boom")}, nil, nil); !errors.Is(err, ErrReadIO) {
		t.Errorf("read io error: got %v", err)
	}
}

func TestReduceModPrimesParallelAndEdgeCases(t *testing.T) {
	t.Parallel()

	// Exercise parallelReduceMinLimbs (>= 65536 limbs) with odd 63-bit Montgomery + general moduli.
	limbs := make([]uint64, parallelReduceMinLimbs+3)
	for i := range limbs {
		limbs[i] = 0x9e3779b97f4a7c15 ^ uint64(i)*0xbf58476d1ce4e5b9
	}
	limbs[len(limbs)-1] |= 1
	val := limbsToBigTest(limbs)

	primes := []uint64{
		(1 << 63) - 25,
		(1 << 62) - 57,
		(1 << 63) - 165,
		1_000_000_007,
		^uint64(0) - 58,
	}
	got, err := ReduceModPrimes(limbs, primes)
	if err != nil {
		t.Fatalf("ReduceModPrimes parallel: %v", err)
	}
	for i, p := range primes {
		want := new(big.Int).Mod(val, new(big.Int).SetUint64(p)).Uint64()
		if got[i] != want {
			t.Errorf("parallel residue[%d] mod %d = %d, want %d", i, p, got[i], want)
		}
	}

	if res, err := ReduceModPrimes(limbs, nil); err != nil || res == nil || len(res) != 0 {
		t.Errorf("empty primes: res=%#v err=%v", res, err)
	}
	if _, err := ReduceModPrimes(limbs, []uint64{0}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("modulus 0 expected ErrInvalidFormat, got %v", err)
	}
	if _, err := ReduceModPrimes(limbs, []uint64{1}); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("modulus 1 expected ErrInvalidFormat, got %v", err)
	}
	if res, err := ReduceModPrimes(nil, primes); err != nil || len(res) != len(primes) {
		t.Errorf("zero limbs: res=%v err=%v", res, err)
	}
}

func TestStreamFrameAndHashAndMerkle(t *testing.T) {
	t.Parallel()

	const chunkBytes = MinMerkleChunkBytes
	nLimbs := int((2*chunkBytes + 300_000) / 8)
	limbs := make([]uint64, nLimbs)
	for i := range limbs {
		limbs[i] = uint64(i)*6364136223846793005 + 1442695040888963407
	}
	limbs[len(limbs)-1] |= 1

	var frameBuf bytes.Buffer
	fibcSHA, merkleHex, err := StreamFrameAndHash(&frameBuf, 123456, limbs, chunkBytes)
	if err != nil {
		t.Fatalf("StreamFrameAndHash: %v", err)
	}

	rawSum := sha256.Sum256(frameBuf.Bytes())
	if fibcSHA != hex.EncodeToString(rawSum[:]) {
		t.Fatalf("fibcSHA mismatch: %s != %x", fibcSHA, rawSum)
	}

	rootArr, totalChunks, err := ComputeLimbsMerkleRoot(123456, limbs, chunkBytes)
	if err != nil {
		t.Fatalf("ComputeLimbsMerkleRoot: %v", err)
	}
	if totalChunks != 3 {
		t.Fatalf("totalChunks = %d, want 3", totalChunks)
	}
	if hex.EncodeToString(rootArr[:]) != merkleHex {
		t.Fatalf("merkleHex mismatch: %s != %x", merkleHex, rootArr)
	}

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

	raw := frameBuf.Bytes()
	for idx := range totalChunks {
		proof, pRoot, pErr := BuildMerkleProof(bytes.NewReader(raw), chunkBytes, idx)
		if pErr != nil {
			t.Fatalf("BuildMerkleProof(%d): %v", idx, pErr)
		}
		if pRoot != rootArr {
			t.Fatalf("proof root[%d] mismatch", idx)
		}
		start := idx * chunkBytes
		end := min(start+chunkBytes, uint64(len(raw)))
		chunk := raw[start:end]
		if vErr := VerifyMerkleProof(chunk, proof, rootArr); vErr != nil {
			t.Fatalf("VerifyMerkleProof(%d): %v", idx, vErr)
		}

		tampered := append([]byte(nil), chunk...)
		tampered[0] ^= 0x01
		if vErr := VerifyMerkleProof(tampered, proof, rootArr); !errors.Is(vErr, ErrInvalidMerkleProof) {
			t.Errorf("tampered chunk %d expected ErrInvalidMerkleProof, got %v", idx, vErr)
		}
	}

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
	root1, chunks1, err := mb.Sum()
	if err != nil || root1 != rootArr || chunks1 != totalChunks {
		t.Fatalf("streamed Merkle mismatch: (%x,%d,%v)", root1, chunks1, err)
	}
	// Sum() must be non-mutant: calling Sum() again and writing more works cleanly.
	root2, chunks2, err := mb.Sum()
	if err != nil || root2 != root1 || chunks2 != chunks1 {
		t.Fatalf("second Sum() mismatch: (%x,%d,%v)", root2, chunks2, err)
	}
	if _, wErr := mb.Write([]byte{0x99}); wErr != nil {
		t.Fatalf("mb.Write after Sum: %v", wErr)
	}
	rootAfter, _, err := mb.Sum()
	if err != nil || rootAfter == root1 {
		t.Fatalf("expected different root after writing post-Sum, err=%v", err)
	}

	if _, bErr := NewMerkleBuilder(0); !errors.Is(bErr, ErrInvalidMerkleChunk) {
		t.Errorf("chunk 0: %v", bErr)
	}
	if _, bErr := NewMerkleBuilder(3 << 20); !errors.Is(bErr, ErrInvalidMerkleChunk) {
		t.Errorf("non-pow2 chunk: %v", bErr)
	}
	if _, _, pErr := BuildMerkleProof(nil, chunkBytes, 0); !errors.Is(pErr, ErrReadIO) {
		t.Errorf("nil reader proof: %v", pErr)
	}
	if _, _, pErr := BuildMerkleProof(bytes.NewReader(nil), chunkBytes, 0); !errors.Is(pErr, ErrInvalidMerkleProof) {
		t.Errorf("empty reader proof: %v", pErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot("", chunkBytes); !errors.Is(fErr, ErrReadIO) {
		t.Errorf("empty file path: %v", fErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot(filepath.Join(dir, "missing.fibc"), chunkBytes); !errors.Is(fErr, ErrReadIO) {
		t.Errorf("missing file path: %v", fErr)
	}
	if _, _, mErr := StreamFrameAndHash(nil, 1, limbs, 3<<20); !errors.Is(mErr, ErrInvalidMerkleChunk) {
		t.Errorf("invalid merkle chunk in StreamFrameAndHash: %v", mErr)
	}
	if _, _, mErr := ComputeLimbsMerkleRoot(1, limbs, 3<<20); !errors.Is(mErr, ErrInvalidMerkleChunk) {
		t.Errorf("invalid merkle chunk in ComputeLimbsMerkleRoot: %v", mErr)
	}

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
		if vErr := VerifyMerkleProof(data, bp, rootArr); !errors.Is(vErr, ErrInvalidMerkleProof) {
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

	// InspectSingleFrame & InspectStream error paths + all-ones 3 limbs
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
	if _, sErr := InspectStream(bytes.NewReader([]byte("BAD!00000000000000000000")), nil, nil); !errors.Is(sErr, ErrInvalidFormat) {
		t.Errorf("stream bad magic: %v", sErr)
	}
	if _, sErr := InspectStream(bytes.NewReader(hdr1[:]), nil, nil); !errors.Is(sErr, ErrInvalidFormat) {
		t.Errorf("stream truncated body: %v", sErr)
	}

	p63 := uint64((1 << 63) - 25)
	hiLimbs := []uint64{^uint64(0), ^uint64(0), ^uint64(0), 0}
	if got, rErr := ReduceModPrimes(hiLimbs, []uint64{p63, 1_000_000_007}); rErr != nil || len(got) != 2 {
		t.Errorf("ReduceModPrimes(hiLimbs): (%v, %v)", got, rErr)
	}
	var onesBuf bytes.Buffer
	_ = WriteLimbs(&onesBuf, 200, hiLimbs[:3])
	if fs, iErr := InspectSingleFrame(bytes.NewReader(onesBuf.Bytes()), []uint64{p63}); iErr != nil || fs.Limbs != 3 {
		t.Errorf("InspectSingleFrame(3 all-ones limbs): (%+v, %v)", fs, iErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot(filepath.Join(t.TempDir(), "x"), 0); !errors.Is(fErr, ErrInvalidMerkleChunk) {
		t.Errorf("invalid chunk ComputeFileMerkleRoot: %v", fErr)
	}
	if _, _, sErr := StreamFrameAndHash(&errWriter{failAfter: 0}, 1, []uint64{1}, 0); sErr == nil {
		t.Error("expected write error in StreamFrameAndHash")
	}
	mbDirect, _ := NewMerkleBuilder(MinMerkleChunkBytes)
	bigChunk := make([]byte, MinMerkleChunkBytes*2+17)
	bigChunk[0] = 0x5a
	if nW, wErr := mbDirect.Write(bigChunk); nW != len(bigChunk) || wErr != nil {
		t.Errorf("direct multi-chunk Write: (%d,%v)", nW, wErr)
	}
	if _, ch, sErr := mbDirect.Sum(); sErr != nil || ch != 3 {
		t.Errorf("direct multi-chunk Sum: (%d,%v)", ch, sErr)
	}
	if _, _, pErr := BuildMerkleProof(errReader{errors.New("read boom")}, MinMerkleChunkBytes, 0); !errors.Is(pErr, ErrReadIO) {
		t.Errorf("proof io err: %v", pErr)
	}
	if _, _, fErr := ComputeFileMerkleRoot(filepath.Join(t.TempDir(), "no_such_dir", "a.fibc"), MinMerkleChunkBytes); !errors.Is(fErr, ErrReadIO) {
		t.Errorf("missing dir ComputeFileMerkleRoot: %v", fErr)
	}
}

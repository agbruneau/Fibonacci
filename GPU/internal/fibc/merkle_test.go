package fibc

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateMerkleChunkBytes(t *testing.T) {
	valid := []uint64{
		1 << 20,
		2 << 20,
		4 << 20,
		8 << 20,
		16 << 20,
		32 << 20,
		64 << 20,
	}
	for _, sz := range valid {
		if err := ValidateMerkleChunkBytes(sz); err != nil {
			t.Fatalf("ValidateMerkleChunkBytes(%d) unexpected error: %v", sz, err)
		}
	}

	invalid := []uint64{0, 1, 512 << 10, (1 << 20) - 1, (1 << 20) + 1, 3 << 20, 48 << 20, 128 << 20}
	for _, sz := range invalid {
		if err := ValidateMerkleChunkBytes(sz); !errors.Is(err, ErrInvalidMerkleChunk) {
			t.Fatalf("ValidateMerkleChunkBytes(%d) = %v, want ErrInvalidMerkleChunk", sz, err)
		}
		if _, err := NewMerkleBuilder(sz); !errors.Is(err, ErrInvalidMerkleChunk) {
			t.Fatalf("NewMerkleBuilder(%d) = %v, want ErrInvalidMerkleChunk", sz, err)
		}
	}
}

func TestMerkleCVE20122459RightPromotion(t *testing.T) {
	// 1. Empty stream: matches RFC 6962 MTH({}) == SHA-256("").
	emptyBuilder, err := NewMerkleBuilder(DefaultMerkleChunkBytes)
	if err != nil {
		t.Fatalf("NewMerkleBuilder: %v", err)
	}
	emptyRoot, emptyChunks, err := emptyBuilder.Sum()
	if err != nil {
		t.Fatalf("empty Sum error: %v", err)
	}
	if emptyChunks != 0 {
		t.Fatalf("empty totalChunks = %d, want 0", emptyChunks)
	}
	if wantEmpty := sha256.Sum256(nil); emptyRoot != wantEmpty {
		t.Fatalf("empty root = %x, want %x", emptyRoot, wantEmpty)
	}

	// 2. Compare streaming MerkleBuilder against recursive RFC 6962 right-promotion
	//    across totalChunks in {1, 2, 3, 4, 5, 7, 8, 9, 16}.
	const smallChunk = uint64(64)
	for _, numChunks := range []int{1, 2, 3, 4, 5, 7, 8, 9, 16} {
		// Include partial final chunk on odd counts to verify exact len encoding.
		totalLen := numChunks*int(smallChunk) - (numChunks%2)*17
		data := makeDeterministicBytes(totalLen)

		b := newMerkleBuilderUnchecked(smallChunk)
		// Feed in uneven write sizes (13 bytes at a time, then larger chunks).
		for off := 0; off < len(data); {
			step := 13 + (off % 71)
			if off+step > len(data) {
				step = len(data) - off
			}
			n, wErr := b.Write(data[off : off+step])
			if wErr != nil || n != step {
				t.Fatalf("Write(%d): n=%d err=%v", step, n, wErr)
			}
			off += step
		}
		gotRoot, gotChunks, sumErr := b.Sum()
		if sumErr != nil {
			t.Fatalf("numChunks=%d Sum error: %v", numChunks, sumErr)
		}
		if gotChunks != uint64(numChunks) {
			t.Fatalf("numChunks=%d: gotChunks=%d", numChunks, gotChunks)
		}
		// Verify idempotency of Sum().
		gotRoot2, gotChunks2, sumErr2 := b.Sum()
		if sumErr2 != nil || gotRoot2 != gotRoot || gotChunks2 != gotChunks {
			t.Fatalf("numChunks=%d: non-idempotent Sum()", numChunks)
		}

		wantRoot := recursiveMerkleRef(data, smallChunk)
		if gotRoot != wantRoot {
			t.Fatalf("numChunks=%d: streaming root %x != recursive ref %x", numChunks, gotRoot, wantRoot)
		}
	}

	// 3. CVE-2012-2459 immunity: root([c0, c1, c2]) != root([c0, c1, c2, c2]).
	c0 := makeDeterministicBytes(int(smallChunk))
	c1 := makeDeterministicBytes(int(smallChunk))
	c1[0] ^= 0x11
	c2 := makeDeterministicBytes(int(smallChunk))
	c2[0] ^= 0x22

	three := append(append(append([]byte(nil), c0...), c1...), c2...)
	fourDup := append(append([]byte(nil), three...), c2...)
	b3 := newMerkleBuilderUnchecked(smallChunk)
	_, _ = b3.Write(three)
	r3, n3, _ := b3.Sum()

	b4 := newMerkleBuilderUnchecked(smallChunk)
	_, _ = b4.Write(fourDup)
	r4, n4, _ := b4.Sum()
	if n3 != 3 || n4 != 4 || r3 == r4 {
		t.Fatalf("CVE-2012-2459 failure: n3=%d n4=%d r3==r4=%v", n3, n4, r3 == r4)
	}

	// 4. Real public 1 MiB chunk size across 3.5 MiB (4 chunks) with direct full-chunk writes.
	bigData := makeDeterministicBytes(3*int(MinMerkleChunkBytes) + 512*1024)
	pubB, err := NewMerkleBuilder(MinMerkleChunkBytes)
	if err != nil {
		t.Fatalf("NewMerkleBuilder(1MiB): %v", err)
	}
	if _, wErr := pubB.Write(bigData); wErr != nil {
		t.Fatalf("pubB.Write: %v", wErr)
	}
	pubRoot, pubChunks, err := pubB.Sum()
	if err != nil {
		t.Fatalf("pubB.Sum: %v", err)
	}
	if pubChunks != 4 {
		t.Fatalf("pubChunks = %d, want 4", pubChunks)
	}
	if wantBig := recursiveMerkleRef(bigData, MinMerkleChunkBytes); pubRoot != wantBig {
		t.Fatalf("1MiB root %x != ref %x", pubRoot, wantBig)
	}

	// 5. Cross-check single-chunk Merkle root on F(0..94) canonical FIBC v1 frames.
	golden := []struct {
		n      uint64
		bitlen uint64
		limbs  []uint64
	}{
		{0, 0, nil},
		{1, 1, []uint64{1}},
		{2, 1, []uint64{1}},
		{10, 6, []uint64{55}},
		{93, 64, []uint64{12200160415121876738}},
		{94, 65, []uint64{1293530146158671551, 1}},
	}
	for _, g := range golden {
		var frame bytes.Buffer
		if _, wErr := WriteFrame(&frame, g.n, g.bitlen, g.limbs); wErr != nil {
			t.Fatalf("WriteFrame F(%d): %v", g.n, wErr)
		}
		mb, mErr := NewMerkleBuilder(DefaultMerkleChunkBytes)
		if mErr != nil {
			t.Fatalf("NewMerkleBuilder: %v", mErr)
		}
		_, _ = mb.Write(frame.Bytes())
		got, chunks, sErr := mb.Sum()
		if sErr != nil || chunks != 1 {
			t.Fatalf("F(%d) Sum: chunks=%d err=%v", g.n, chunks, sErr)
		}
		want := hashMerkleLeaf(0, frame.Bytes())
		if got != want {
			t.Fatalf("F(%d) Merkle root %x != leaf hash %x", g.n, got, want)
		}
	}
}

func TestMerkleInclusionProofAllChunks(t *testing.T) {
	// Test public API with MinMerkleChunkBytes (1 MiB) on 1, 3, and 5 chunks (including partial last chunk).
	for _, numChunks := range []int{1, 3, 5} {
		totalLen := (numChunks-1)*int(MinMerkleChunkBytes) + 777
		if numChunks == 3 {
			totalLen = 3 * int(MinMerkleChunkBytes) // exact multiple
		}
		data := makeDeterministicBytes(totalLen)

		// Compute expected root via streaming builder and via file helper.
		mb, err := NewMerkleBuilder(MinMerkleChunkBytes)
		if err != nil {
			t.Fatalf("NewMerkleBuilder: %v", err)
		}
		_, _ = mb.Write(data)
		wantRoot, wantChunks, err := mb.Sum()
		if err != nil || wantChunks != uint64(numChunks) {
			t.Fatalf("numChunks=%d: Sum got (%d, %v)", numChunks, wantChunks, err)
		}

		// Verify ComputeFileMerkleRoot matches streaming root.
		tmpFile := filepath.Join(t.TempDir(), "frame.fibc")
		if wErr := os.WriteFile(tmpFile, data, 0o600); wErr != nil {
			t.Fatalf("WriteFile: %v", wErr)
		}
		fileRoot, fileChunks, err := ComputeFileMerkleRoot(tmpFile, MinMerkleChunkBytes)
		if err != nil || fileChunks != wantChunks || fileRoot != wantRoot {
			t.Fatalf("ComputeFileMerkleRoot: got (%x, %d, %v), want (%x, %d, nil)", fileRoot, fileChunks, err, wantRoot, wantChunks)
		}

		// Generate and verify inclusion proof for EVERY chunk index.
		for idx := range uint64(numChunks) {
			proof, root, pErr := BuildMerkleProofFromReader(bytes.NewReader(data), MinMerkleChunkBytes, idx)
			if pErr != nil {
				t.Fatalf("numChunks=%d idx=%d BuildMerkleProofFromReader error: %v", numChunks, idx, pErr)
			}
			if root != wantRoot {
				t.Fatalf("numChunks=%d idx=%d root mismatch", numChunks, idx)
			}
			start := int(idx * MinMerkleChunkBytes)
			end := min(start+int(MinMerkleChunkBytes), len(data))
			chunk := data[start:end]

			if vErr := VerifyMerkleInclusion(chunk, proof, wantRoot); vErr != nil {
				t.Fatalf("numChunks=%d idx=%d VerifyMerkleInclusion error: %v", numChunks, idx, vErr)
			}
			if proof.LeafHash != hashMerkleLeaf(idx, chunk) {
				t.Fatalf("numChunks=%d idx=%d LeafHash mismatch", numChunks, idx)
			}
			if proof.Siblings == nil || proof.SiblingSides == nil || len(proof.Siblings) != len(proof.SiblingSides) {
				t.Fatalf("numChunks=%d idx=%d non-nil/length mismatch: sibs=%d sides=%d", numChunks, idx, len(proof.Siblings), len(proof.SiblingSides))
			}
			// Verify bottom-up reconstruction using LeafHash + Siblings + SiblingSides.
			acc := proof.LeafHash
			for sIdx, sib := range proof.Siblings {
				switch proof.SiblingSides[sIdx] {
				case "right":
					acc = hashMerkleNode(acc, sib)
				case "left":
					acc = hashMerkleNode(sib, acc)
				default:
					t.Fatalf("numChunks=%d idx=%d invalid sibling side %q", numChunks, idx, proof.SiblingSides[sIdx])
				}
			}
			if acc != wantRoot {
				t.Fatalf("numChunks=%d idx=%d bottom-up side reconstruction mismatch", numChunks, idx)
			}

			// 1-bit corruption in chunk data must fail.
			badChunk := append([]byte(nil), chunk...)
			badChunk[len(badChunk)/2] ^= 0x01
			if vErr := VerifyMerkleInclusion(badChunk, proof, wantRoot); !errors.Is(vErr, ErrInvalidMerkleProof) {
				t.Fatalf("corrupted chunk accepted: %v", vErr)
			}

			// 1-bit corruption in sibling must fail.
			if len(proof.Siblings) > 0 {
				badSib := proof
				badSib.Siblings = append([][32]byte(nil), proof.Siblings...)
				badSib.Siblings[0][0] ^= 0x80
				if vErr := VerifyMerkleInclusion(chunk, badSib, wantRoot); !errors.Is(vErr, ErrInvalidMerkleProof) {
					t.Fatalf("corrupted sibling accepted: %v", vErr)
				}
				// Truncated siblings must fail.
				truncProof := proof
				truncProof.Siblings = proof.Siblings[:len(proof.Siblings)-1]
				if vErr := VerifyMerkleInclusion(chunk, truncProof, wantRoot); !errors.Is(vErr, ErrInvalidMerkleProof) {
					t.Fatalf("truncated siblings accepted: %v", vErr)
				}
			}

			// Extra sibling must fail.
			extraProof := proof
			extraProof.Siblings = append(append([][32]byte(nil), proof.Siblings...), [32]byte{0x42})
			if vErr := VerifyMerkleInclusion(chunk, extraProof, wantRoot); !errors.Is(vErr, ErrInvalidMerkleProof) {
				t.Fatalf("extra sibling accepted: %v", vErr)
			}

			// Altered expected root must fail.
			badRoot := wantRoot
			badRoot[31] ^= 0x01
			if vErr := VerifyMerkleInclusion(chunk, proof, badRoot); !errors.Is(vErr, ErrInvalidMerkleProof) {
				t.Fatalf("wrong expectedRoot accepted: %v", vErr)
			}
		}
	}

	// Test 7-chunk tree via internal unchecked builder to cover non-power-of-2 right-subtree recursion.
	data7 := makeDeterministicBytes(7*64 - 11)
	wantRoot7 := recursiveMerkleRef(data7, 64)
	for idx := range uint64(7) {
		proof, root, err := buildMerkleProofUnchecked(bytes.NewReader(data7), 64, idx)
		if err != nil || root != wantRoot7 {
			t.Fatalf("7-chunk idx=%d build err=%v", idx, err)
		}
		start := int(idx * 64)
		end := min(start+64, len(data7))
		if err := verifyMerkleInclusionUnchecked(data7[start:end], proof, wantRoot7); err != nil {
			t.Fatalf("7-chunk idx=%d verify err=%v", idx, err)
		}
	}

	// Rejections on BuildMerkleProofFromReader, ComputeFileMerkleRoot, VerifyMerkleInclusion.
	if _, _, err := BuildMerkleProofFromReader(nil, MinMerkleChunkBytes, 0); !errors.Is(err, ErrReadIO) {
		t.Fatalf("nil reader: got %v, want ErrReadIO", err)
	}
	if _, _, err := BuildMerkleProofFromReader(bytes.NewReader(nil), 3<<20, 0); !errors.Is(err, ErrInvalidMerkleChunk) {
		t.Fatalf("bad chunk size: got %v, want ErrInvalidMerkleChunk", err)
	}
	if _, _, err := BuildMerkleProofFromReader(bytes.NewReader(nil), MinMerkleChunkBytes, 0); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("empty reader: got %v, want ErrInvalidMerkleProof", err)
	}
	if _, _, err := BuildMerkleProofFromReader(bytes.NewReader([]byte("abc")), MinMerkleChunkBytes, 1); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("idx out of range: got %v, want ErrInvalidMerkleProof", err)
	}
	ioErr := errors.New("synthetic read err")
	if _, _, err := BuildMerkleProofFromReader(failingReader{err: ioErr}, MinMerkleChunkBytes, 0); !errors.Is(err, ErrReadIO) {
		t.Fatalf("failing reader: got %v, want ErrReadIO", err)
	}
	if _, _, err := ComputeFileMerkleRoot("", MinMerkleChunkBytes); err == nil {
		t.Fatalf("empty file path succeeded")
	}
	if _, _, err := ComputeFileMerkleRoot(filepath.Join(t.TempDir(), "missing.fibc"), MinMerkleChunkBytes); err == nil {
		t.Fatalf("missing file succeeded")
	}
	if _, _, err := ComputeFileMerkleRoot(filepath.Join(t.TempDir(), "missing.fibc"), 3<<20); !errors.Is(err, ErrInvalidMerkleChunk) {
		t.Fatalf("bad chunk size on file: got %v", err)
	}

	// VerifyMerkleInclusion metadata rejections.
	badProofs := []MerkleProof{
		{ChunkBytes: 3 << 20, TotalChunks: 1, ChunkIndex: 0, ChunkLen: 1},
		{ChunkBytes: MinMerkleChunkBytes, TotalChunks: 0, ChunkIndex: 0, ChunkLen: 1},
		{ChunkBytes: MinMerkleChunkBytes, TotalChunks: 1, ChunkIndex: 1, ChunkLen: 1},
		{ChunkBytes: MinMerkleChunkBytes, TotalChunks: 1, ChunkIndex: 0, ChunkLen: 0},
		{ChunkBytes: MinMerkleChunkBytes, TotalChunks: 1, ChunkIndex: 0, ChunkLen: MinMerkleChunkBytes + 1},
		{ChunkBytes: MinMerkleChunkBytes, TotalChunks: 2, ChunkIndex: 0, ChunkLen: 5},
		{ChunkBytes: MinMerkleChunkBytes, TotalChunks: 1, ChunkIndex: 0, ChunkLen: 5}, // chunkData len mismatch
	}
	for i, bp := range badProofs {
		if err := VerifyMerkleInclusion([]byte("a"), bp, [32]byte{}); err == nil {
			t.Fatalf("badProofs[%d] succeeded, want error", i)
		}
	}
}

func FuzzMerkleBuilderAndProof(f *testing.F) {
	f.Add([]byte("hello fibtitan merkle"), uint8(1), uint8(7))
	f.Add(makeDeterministicBytes(200), uint8(5), uint8(19))
	f.Add(makeDeterministicBytes(513), uint8(32), uint8(64))

	f.Fuzz(func(t *testing.T, data []byte, split1, split2 uint8) {
		const chunkSize = uint64(32)
		b := newMerkleBuilderUnchecked(chunkSize)

		// Feed data in arbitrary chunks controlled by fuzzed split sizes.
		s1 := int(split1) + 1
		s2 := int(split2) + 1
		for off, stepIdx := 0, 0; off < len(data); stepIdx++ {
			step := s1
			if stepIdx%2 == 1 {
				step = s2
			}
			end := min(off+step, len(data))
			n, err := b.Write(data[off:end])
			if err != nil || n != end-off {
				t.Fatalf("Write failed: n=%d err=%v", n, err)
			}
			off = end
		}
		gotRoot, gotChunks, err := b.Sum()
		if err != nil {
			t.Fatalf("Sum error: %v", err)
		}

		// Compare against single-shot Write (invariance to buffer splitting).
		bOne := newMerkleBuilderUnchecked(chunkSize)
		_, _ = bOne.Write(data)
		oneRoot, oneChunks, err := bOne.Sum()
		if err != nil {
			t.Fatalf("one-shot Sum error: %v", err)
		}
		if gotRoot != oneRoot || gotChunks != oneChunks {
			t.Fatalf("split-invariance violated: (%x,%d) != (%x,%d)", gotRoot, gotChunks, oneRoot, oneChunks)
		}

		if gotChunks == 0 {
			return
		}
		// Pick a deterministic chunk index to verify inclusion proof.
		target := uint64(split1) % gotChunks
		proof, proofRoot, err := buildMerkleProofUnchecked(bytes.NewReader(data), chunkSize, target)
		if err != nil {
			t.Fatalf("buildMerkleProofUnchecked error: %v", err)
		}
		if proofRoot != gotRoot {
			t.Fatalf("proof root %x != builder root %x", proofRoot, gotRoot)
		}
		start := int(target * chunkSize)
		end := min(start+int(chunkSize), len(data))
		if err := verifyMerkleInclusionUnchecked(data[start:end], proof, gotRoot); err != nil {
			t.Fatalf("verifyMerkleInclusionUnchecked failed: %v", err)
		}
	})
}

type failingReader struct {
	err error
}

func (r failingReader) Read(_ []byte) (int, error) {
	return 0, r.err
}

func makeDeterministicBytes(n int) []byte {
	out := make([]byte, n)
	var state uint64 = 0x517cc1b727220a95
	for i := 0; i < n; i += 8 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		var tmp [8]byte
		binary.LittleEndian.PutUint64(tmp[:], state)
		copy(out[i:], tmp[:])
	}
	return out
}

func recursiveMerkleRef(data []byte, chunkBytes uint64) [32]byte {
	if len(data) == 0 {
		return sha256.Sum256(nil)
	}
	var leaves [][32]byte
	for idx, off := uint64(0), 0; off < len(data); idx++ {
		end := min(off+int(chunkBytes), len(data))
		leaves = append(leaves, hashMerkleLeaf(idx, data[off:end]))
		off = end
	}
	return mthRef(leaves)
}

func mthRef(leaves [][32]byte) [32]byte {
	if len(leaves) == 1 {
		return leaves[0]
	}
	k := int(largestPow2LessThan(uint64(len(leaves))))
	left := mthRef(leaves[:k])
	right := mthRef(leaves[k:])
	return hashMerkleNode(left, right)
}

func TestMerkleBuilderStreamingProofTracking(t *testing.T) {
	t.Parallel()

	data := makeDeterministicBytes(2*int(MinMerkleChunkBytes) + 513)
	mb, err := NewMerkleBuilder(MinMerkleChunkBytes)
	if err != nil {
		t.Fatalf("NewMerkleBuilder: %v", err)
	}
	// Disabled by default.
	if _, _, bErr := mb.BuildProof(0); !errors.Is(bErr, ErrInvalidMerkleProof) {
		t.Fatalf("expected error when proof tracking disabled, got %v", bErr)
	}

	mb.EnableProofTracking(16)
	for off := 0; off < len(data); off += 65536 {
		end := min(off+65536, len(data))
		if _, wErr := mb.Write(data[off:end]); wErr != nil {
			t.Fatalf("Write: %v", wErr)
		}
	}
	wantRoot, totalChunks, sErr := mb.Sum()
	if sErr != nil || totalChunks != 3 {
		t.Fatalf("Sum = (%d, %v), want 3", totalChunks, sErr)
	}
	for idx := range totalChunks {
		proof, root, pErr := mb.BuildProof(idx)
		if pErr != nil || root != wantRoot {
			t.Fatalf("BuildProof(%d) = (%x, %v)", idx, root, pErr)
		}
		start := int(idx * MinMerkleChunkBytes)
		end := min(start+int(MinMerkleChunkBytes), len(data))
		if vErr := VerifyMerkleInclusion(data[start:end], proof, wantRoot); vErr != nil {
			t.Fatalf("VerifyMerkleInclusion(%d) failed: %v", idx, vErr)
		}
	}
	if _, _, oobErr := mb.BuildProof(totalChunks); !errors.Is(oobErr, ErrInvalidMerkleProof) {
		t.Errorf("expected out-of-range proof error, got %v", oobErr)
	}

	// Cap overflow keeps Sum intact while cleanly disabling BuildProof.
	mbCap, _ := NewMerkleBuilder(MinMerkleChunkBytes)
	mbCap.EnableProofTracking(2)
	_, _ = mbCap.Write(data)
	capRoot, _, _ := mbCap.Sum()
	if capRoot != wantRoot {
		t.Error("root changed after proof leaf cap overflow")
	}
	if _, _, capErr := mbCap.BuildProof(0); !errors.Is(capErr, ErrInvalidMerkleProof) {
		t.Errorf("expected proof error after cap overflow, got %v", capErr)
	}
	mbCap.EnableProofTracking(0)
	if _, _, disErr := mbCap.BuildProof(0); !errors.Is(disErr, ErrInvalidMerkleProof) {
		t.Errorf("expected proof error after disabling tracking, got %v", disErr)
	}
}

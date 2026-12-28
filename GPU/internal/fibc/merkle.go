package fibc

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"os"
	"path/filepath"
)

const (
	// MinMerkleChunkBytes is the minimum allowed RFC 6962 chunk size (1 MiB).
	MinMerkleChunkBytes uint64 = 1 << 20
	// DefaultMerkleChunkBytes is the recommended default RFC 6962 chunk size (16 MiB).
	DefaultMerkleChunkBytes uint64 = 16 << 20
	// MaxMerkleChunkBytes is the maximum allowed RFC 6962 chunk size (64 MiB).
	MaxMerkleChunkBytes uint64 = 64 << 20
	// MerkleLeafDomain is the domain separation prefix for Merkle leaf hashes.
	MerkleLeafDomain = "FIBTITAN-MERKLE-LEAF-V1"
	// MerkleNodeDomain is the domain separation prefix for Merkle internal node hashes.
	MerkleNodeDomain = "FIBTITAN-MERKLE-NODE-V1"
)

var (
	// ErrInvalidMerkleChunk indicates a chunk size that is not a power of two in [1 MiB, 64 MiB].
	ErrInvalidMerkleChunk = errors.New("fibc: invalid merkle chunk size")
	// ErrInvalidMerkleProof indicates an invalid or failing RFC 6962 inclusion proof.
	ErrInvalidMerkleProof = errors.New("fibc: invalid merkle inclusion proof")
)

// MerkleBuilder computes an RFC 6962 chunked Merkle root in O(1) stack memory
// with right promotion (CVE-2012-2459 immune).
type MerkleBuilder struct {
	chunkBytes     uint64
	count          uint64
	stack          [64][32]byte
	buf            []byte
	maxProofLeaves int
	proofOverflow  bool
	leaves         [][32]byte
	leafLens       []uint64
}

// MerkleProof holds an O(log C) RFC 6962 inclusion proof for a single FIBC chunk.
// Siblings and SiblingSides are ordered bottom-up from the leaf to the root,
// where each side is "left" or "right" indicating the sibling's position.
type MerkleProof struct {
	ChunkIndex   uint64
	ChunkLen     uint64
	TotalChunks  uint64
	ChunkBytes   uint64
	LeafHash     [32]byte
	Siblings     [][32]byte
	SiblingSides []string
}

// ValidateMerkleChunkBytes checks that chunkBytes is a power of two within [1 MiB, 64 MiB].
func ValidateMerkleChunkBytes(chunkBytes uint64) error {
	if chunkBytes < MinMerkleChunkBytes || chunkBytes > MaxMerkleChunkBytes || bits.OnesCount64(chunkBytes) != 1 {
		return fmt.Errorf("%w: %d must be a power of two in [%d,%d]", ErrInvalidMerkleChunk, chunkBytes, MinMerkleChunkBytes, MaxMerkleChunkBytes)
	}
	return nil
}

// NewMerkleBuilder creates a streaming RFC 6962 Merkle tree builder for the given chunk size.
func NewMerkleBuilder(chunkBytes uint64) (*MerkleBuilder, error) {
	if err := ValidateMerkleChunkBytes(chunkBytes); err != nil {
		return nil, err
	}
	return newMerkleBuilderUnchecked(chunkBytes), nil
}

func newMerkleBuilderUnchecked(chunkBytes uint64) *MerkleBuilder {
	return &MerkleBuilder{chunkBytes: chunkBytes}
}

// EnableProofTracking opts into recording up to maxLeaves 32-byte chunk leaf hashes
// so BuildProof can produce an RFC 6962 inclusion proof after streaming without
// buffering chunk payloads. If more than maxLeaves chunks are streamed, leaf tracking
// stops cleanly while root computation continues in O(1) stack memory.
func (b *MerkleBuilder) EnableProofTracking(maxLeaves int) {
	if maxLeaves <= 0 {
		b.maxProofLeaves = 0
		b.leaves = nil
		b.leafLens = nil
		b.proofOverflow = false
		return
	}
	b.maxProofLeaves = maxLeaves
}

// BuildProof returns an O(log C) RFC 6962 inclusion proof and root hash for
// targetChunkIdx without mutating builder state. Requires EnableProofTracking.
func (b *MerkleBuilder) BuildProof(targetChunkIdx uint64) (MerkleProof, [32]byte, error) {
	if b.maxProofLeaves <= 0 || b.proofOverflow {
		return MerkleProof{}, [32]byte{}, fmt.Errorf("%w: proof tracking disabled or leaf cap exceeded", ErrInvalidMerkleProof)
	}
	leaves := make([][32]byte, len(b.leaves), len(b.leaves)+1)
	copy(leaves, b.leaves)
	lens := make([]uint64, len(b.leafLens), len(b.leafLens)+1)
	copy(lens, b.leafLens)
	if len(b.buf) > 0 {
		if len(leaves) >= b.maxProofLeaves {
			return MerkleProof{}, [32]byte{}, fmt.Errorf("%w: proof leaf cap exceeded", ErrInvalidMerkleProof)
		}
		leaves = append(leaves, hashMerkleLeaf(uint64(len(leaves)), b.buf))
		lens = append(lens, uint64(len(b.buf)))
	}
	totalChunks := uint64(len(leaves))
	if totalChunks == 0 || targetChunkIdx >= totalChunks {
		return MerkleProof{}, [32]byte{}, fmt.Errorf("%w: chunk index %d out of range for %d chunks", ErrInvalidMerkleProof, targetChunkIdx, totalChunks)
	}
	root, siblings, sides := buildProofAndRoot(leaves, targetChunkIdx)
	return MerkleProof{
		ChunkIndex:   targetChunkIdx,
		ChunkLen:     lens[targetChunkIdx],
		TotalChunks:  totalChunks,
		ChunkBytes:   b.chunkBytes,
		LeafHash:     leaves[targetChunkIdx],
		Siblings:     siblings,
		SiblingSides: sides,
	}, root, nil
}

// Write feeds bytes into the streaming Merkle builder, hashing complete chunks on the fly.
func (b *MerkleBuilder) Write(p []byte) (int, error) {
	total := len(p)
	if total == 0 {
		return 0, nil
	}
	csz := int(b.chunkBytes)

	if len(b.buf) > 0 {
		need := csz - len(b.buf)
		take := min(len(p), need)
		b.buf = append(b.buf, p[:take]...)
		p = p[take:]
		if len(b.buf) == csz {
			b.pushLeaf(hashMerkleLeaf(b.count, b.buf), b.chunkBytes)
			b.buf = b.buf[:0]
		}
	}

	for len(p) >= csz {
		b.pushLeaf(hashMerkleLeaf(b.count, p[:csz]), b.chunkBytes)
		p = p[csz:]
	}

	if len(p) > 0 {
		b.buf = append(b.buf, p...)
	}
	return total, nil
}

// Sum returns the RFC 6962 Merkle root and total chunk count without mutating the builder state.
func (b *MerkleBuilder) Sum() (root [32]byte, totalChunks uint64, err error) {
	stackCopy := b.stack
	count := b.count
	if len(b.buf) > 0 {
		pushLeafInto(&stackCopy, &count, hashMerkleLeaf(count, b.buf))
	}
	if count == 0 {
		return sha256.Sum256(nil), 0, nil
	}

	var (
		acc    [32]byte
		hasAcc bool
	)
	for level := range 64 {
		if ((count >> uint(level)) & 1) == 0 {
			continue
		}
		if !hasAcc {
			acc = stackCopy[level]
			hasAcc = true
		} else {
			acc = hashMerkleNode(stackCopy[level], acc)
		}
	}
	return acc, count, nil
}

func (b *MerkleBuilder) pushLeaf(leaf [32]byte, chunkLen uint64) {
	if b.maxProofLeaves > 0 && !b.proofOverflow {
		if len(b.leaves) < b.maxProofLeaves {
			b.leaves = append(b.leaves, leaf)
			b.leafLens = append(b.leafLens, chunkLen)
		} else {
			b.proofOverflow = true
			b.leaves = nil
			b.leafLens = nil
		}
	}
	pushLeafInto(&b.stack, &b.count, leaf)
}

func pushLeafInto(stack *[64][32]byte, count *uint64, leaf [32]byte) {
	cur := leaf
	idx := *count
	level := 0
	for (idx & 1) == 1 {
		cur = hashMerkleNode(stack[level], cur)
		idx >>= 1
		level++
	}
	stack[level] = cur
	*count++
}

// BuildMerkleProofFromReader streams r in chunks of chunkBytes and produces an O(log C)
// RFC 6962 inclusion proof and root hash for targetChunkIdx.
func BuildMerkleProofFromReader(r io.Reader, chunkBytes, targetChunkIdx uint64) (MerkleProof, [32]byte, error) {
	if err := ValidateMerkleChunkBytes(chunkBytes); err != nil {
		return MerkleProof{}, [32]byte{}, err
	}
	return buildMerkleProofUnchecked(r, chunkBytes, targetChunkIdx)
}

func buildMerkleProofUnchecked(r io.Reader, chunkBytes, targetChunkIdx uint64) (MerkleProof, [32]byte, error) {
	if r == nil {
		return MerkleProof{}, [32]byte{}, fmt.Errorf("%w: nil reader", ErrReadIO)
	}

	buf := make([]byte, int(chunkBytes))
	var (
		leaves         [][32]byte
		targetChunkLen uint64
	)
	for idx := uint64(0); ; idx++ {
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			leaves = append(leaves, hashMerkleLeaf(idx, buf[:n]))
			if idx == targetChunkIdx {
				targetChunkLen = uint64(n)
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return MerkleProof{}, [32]byte{}, fmt.Errorf("%w: %w", ErrReadIO, err)
		}
	}

	totalChunks := uint64(len(leaves))
	if totalChunks == 0 || targetChunkIdx >= totalChunks {
		return MerkleProof{}, [32]byte{}, fmt.Errorf("%w: chunk index %d out of range for %d chunks", ErrInvalidMerkleProof, targetChunkIdx, totalChunks)
	}

	root, siblings, sides := buildProofAndRoot(leaves, targetChunkIdx)
	proof := MerkleProof{
		ChunkIndex:   targetChunkIdx,
		ChunkLen:     targetChunkLen,
		TotalChunks:  totalChunks,
		ChunkBytes:   chunkBytes,
		LeafHash:     leaves[targetChunkIdx],
		Siblings:     siblings,
		SiblingSides: sides,
	}
	return proof, root, nil
}

// VerifyMerkleInclusion verifies chunkData against proof and expectedRoot under RFC 6962.
func VerifyMerkleInclusion(chunkData []byte, proof MerkleProof, expectedRoot [32]byte) error {
	if err := ValidateMerkleChunkBytes(proof.ChunkBytes); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidMerkleProof, err)
	}
	return verifyMerkleInclusionUnchecked(chunkData, proof, expectedRoot)
}

func verifyMerkleInclusionUnchecked(chunkData []byte, proof MerkleProof, expectedRoot [32]byte) error {
	if proof.TotalChunks == 0 || proof.ChunkIndex >= proof.TotalChunks {
		return fmt.Errorf("%w: chunk index %d out of range for %d chunks", ErrInvalidMerkleProof, proof.ChunkIndex, proof.TotalChunks)
	}
	if proof.ChunkLen == 0 || proof.ChunkLen > proof.ChunkBytes {
		return fmt.Errorf("%w: invalid chunk length %d", ErrInvalidMerkleProof, proof.ChunkLen)
	}
	if proof.ChunkIndex+1 < proof.TotalChunks && proof.ChunkLen != proof.ChunkBytes {
		return fmt.Errorf("%w: non-final chunk length %d != %d", ErrInvalidMerkleProof, proof.ChunkLen, proof.ChunkBytes)
	}
	if uint64(len(chunkData)) != proof.ChunkLen {
		return fmt.Errorf("%w: chunk data length %d != %d", ErrInvalidMerkleProof, len(chunkData), proof.ChunkLen)
	}

	leaf := hashMerkleLeaf(proof.ChunkIndex, chunkData)
	gotRoot, err := verifyMerklePath(leaf, proof.ChunkIndex, proof.TotalChunks, proof.Siblings)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(gotRoot[:], expectedRoot[:]) != 1 {
		return fmt.Errorf("%w: reconstructed root mismatch", ErrInvalidMerkleProof)
	}
	return nil
}

// ComputeFileMerkleRoot streams the file at path in O(1) RAM and returns its RFC 6962 root and chunk count.
func ComputeFileMerkleRoot(path string, chunkBytes uint64) (root [32]byte, totalChunks uint64, err error) {
	if valErr := ValidateMerkleChunkBytes(chunkBytes); valErr != nil {
		return [32]byte{}, 0, valErr
	}
	if path == "" {
		return [32]byte{}, 0, fmt.Errorf("%w: empty file path", ErrReadIO)
	}
	clean := filepath.Clean(path)
	rootDir, openDirErr := os.OpenRoot(filepath.Dir(clean))
	if openDirErr != nil {
		return [32]byte{}, 0, fmt.Errorf("%w: %w", ErrReadIO, openDirErr)
	}
	defer func() { _ = rootDir.Close() }()

	f, openErr := rootDir.Open(filepath.Base(clean))
	if openErr != nil {
		return [32]byte{}, 0, fmt.Errorf("%w: %w", ErrReadIO, openErr)
	}
	defer func() { _ = f.Close() }()

	builder, buildErr := NewMerkleBuilder(chunkBytes)
	if buildErr != nil {
		return [32]byte{}, 0, buildErr
	}
	streamBuf := make([]byte, StreamChunkLimbs*8)
	if _, copyErr := io.CopyBuffer(builder, f, streamBuf); copyErr != nil {
		return [32]byte{}, 0, fmt.Errorf("%w: %w", ErrReadIO, copyErr)
	}
	return builder.Sum()
}

func buildProofAndRoot(leaves [][32]byte, targetIdx uint64) (root [32]byte, siblings [][32]byte, sides []string) {
	n := uint64(len(leaves))
	if n == 1 {
		return leaves[0], [][32]byte{}, []string{}
	}
	k := largestPow2LessThan(n)
	if targetIdx < k {
		leftRoot, leftSibs, leftSides := buildProofAndRoot(leaves[:k], targetIdx)
		rightRoot := computeSubtreeRoot(leaves[k:])
		leftSibs = append(leftSibs, rightRoot)
		leftSides = append(leftSides, "right")
		return hashMerkleNode(leftRoot, rightRoot), leftSibs, leftSides
	}
	leftRoot := computeSubtreeRoot(leaves[:k])
	rightRoot, rightSibs, rightSides := buildProofAndRoot(leaves[k:], targetIdx-k)
	rightSibs = append(rightSibs, leftRoot)
	rightSides = append(rightSides, "left")
	return hashMerkleNode(leftRoot, rightRoot), rightSibs, rightSides
}

func computeSubtreeRoot(leaves [][32]byte) [32]byte {
	n := uint64(len(leaves))
	if n == 1 {
		return leaves[0]
	}
	k := largestPow2LessThan(n)
	return hashMerkleNode(computeSubtreeRoot(leaves[:k]), computeSubtreeRoot(leaves[k:]))
}

func verifyMerklePath(leaf [32]byte, m, n uint64, siblings [][32]byte) ([32]byte, error) {
	if n == 1 {
		if m != 0 || len(siblings) != 0 {
			return [32]byte{}, fmt.Errorf("%w: unexpected sibling count", ErrInvalidMerkleProof)
		}
		return leaf, nil
	}
	if len(siblings) == 0 {
		return [32]byte{}, fmt.Errorf("%w: truncated sibling path", ErrInvalidMerkleProof)
	}
	k := largestPow2LessThan(n)
	topSib := siblings[len(siblings)-1]
	rest := siblings[:len(siblings)-1]
	if m < k {
		left, err := verifyMerklePath(leaf, m, k, rest)
		if err != nil {
			return [32]byte{}, err
		}
		return hashMerkleNode(left, topSib), nil
	}
	right, err := verifyMerklePath(leaf, m-k, n-k, rest)
	if err != nil {
		return [32]byte{}, err
	}
	return hashMerkleNode(topSib, right), nil
}

func largestPow2LessThan(n uint64) uint64 {
	return uint64(1) << uint(bits.Len64(n-1)-1)
}

func hashMerkleLeaf(idx uint64, chunk []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte(MerkleLeafDomain))
	var raw [8]byte
	writeHashU64(h, &raw, idx)
	writeHashU64(h, &raw, uint64(len(chunk)))
	if len(chunk) > 0 {
		_, _ = h.Write(chunk)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func hashMerkleNode(left, right [32]byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte(MerkleNodeDomain))
	_, _ = h.Write(left[:])
	_, _ = h.Write(right[:])
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

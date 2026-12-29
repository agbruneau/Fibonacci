package fibc

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

func newTestMerkleBuilder(chunkBytes uint64) *MerkleBuilder {
	return &MerkleBuilder{
		chunkBytes: chunkBytes,
		chunkSize:  int(chunkBytes),
	}
}

func splitIntoMerkleLeaves(data []byte, chunkSize int) [][32]byte {
	if len(data) == 0 {
		return nil
	}
	nChunks := (len(data) + chunkSize - 1) / chunkSize
	leaves := make([][32]byte, 0, nChunks)
	for off, idx := 0, uint64(0); off < len(data); off, idx = off+chunkSize, idx+1 {
		end := min(off+chunkSize, len(data))
		leaves = append(leaves, hashMerkleLeaf(idx, data[off:end]))
	}
	return leaves
}

func rfc6962OracleRoot(data []byte, chunkSize int) (root [32]byte, totalChunks uint64) {
	leaves := splitIntoMerkleLeaves(data, chunkSize)
	if len(leaves) == 0 {
		return sha256.Sum256(nil), 0
	}
	return computeSubtreeRoot(leaves), uint64(len(leaves))
}

func TestMerkleBuilderRapid(t *testing.T) {
	t.Parallel()

	chunkSizes := []uint64{1, 2, 4, 8, 16, 32, 64}

	rapid.Check(t, func(rt *rapid.T) {
		chunkBytes := rapid.SampledFrom(chunkSizes).Draw(rt, "chunkSize")
		chunkSize := int(chunkBytes)
		b := newTestMerkleBuilder(chunkBytes)
		var model []byte

		checkBuilderInvariants := func() {
			wantFull := uint64(len(model) / chunkSize)
			wantRem := len(model) % chunkSize
			if b.count != wantFull {
				rt.Fatalf("builder.count = %d, want %d (len(model)=%d, chunkSize=%d)", b.count, wantFull, len(model), chunkSize)
			}
			if len(b.buf) != wantRem {
				rt.Fatalf("len(builder.buf) = %d, want %d", len(b.buf), wantRem)
			}
			if len(b.buf) >= b.chunkSize {
				rt.Fatalf("len(builder.buf) = %d >= chunkSize %d", len(b.buf), b.chunkSize)
			}
		}

		verifySumPurityAndOracle := func() ([32]byte, uint64) {
			stackBefore := b.stack
			countBefore := b.count
			bufBefore := slices.Clone(b.buf)

			root1, total1, err1 := b.Sum()
			if err1 != nil {
				rt.Fatalf("Sum() unexpected error: %v", err1)
			}
			if b.stack != stackBefore || b.count != countBefore || !bytes.Equal(b.buf, bufBefore) {
				rt.Fatalf("Sum() mutated MerkleBuilder state (count %d->%d, bufLen %d->%d)", countBefore, b.count, len(bufBefore), len(b.buf))
			}

			root2, total2, err2 := b.Sum()
			if err2 != nil || root1 != root2 || total1 != total2 {
				rt.Fatalf("Sum() not idempotent: (%x,%d,%v) vs (%x,%d,%v)", root1, total1, err1, root2, total2, err2)
			}

			oracleRoot, oracleTotal := rfc6962OracleRoot(model, chunkSize)
			if root1 != oracleRoot || total1 != oracleTotal {
				rt.Fatalf("Sum() != RFC 6962 oracle: got (%x,%d), want (%x,%d)", root1, total1, oracleRoot, oracleTotal)
			}

			oneShot := newTestMerkleBuilder(chunkBytes)
			if len(model) > 0 {
				if n, wErr := oneShot.Write(model); wErr != nil || n != len(model) {
					rt.Fatalf("oneShot.Write failed: n=%d err=%v", n, wErr)
				}
			}
			oneRoot, oneTotal, oneErr := oneShot.Sum()
			if oneErr != nil || oneRoot != root1 || oneTotal != total1 {
				rt.Fatalf("streaming vs one-shot Sum mismatch: (%x,%d) vs (%x,%d, err=%v)", root1, total1, oneRoot, oneTotal, oneErr)
			}

			// CVE-2012-2459 immunity: duplicating the trailing chunk changes the root.
			if total1 >= 2 && (total1&(total1-1)) != 0 {
				leaves := splitIntoMerkleLeaves(model, chunkSize)
				lastStart := int(total1-1) * chunkSize
				lastChunk := model[lastStart:]
				dupLeaf := hashMerkleLeaf(total1, lastChunk)
				dupLeaves := make([][32]byte, len(leaves)+1)
				copy(dupLeaves, leaves)
				dupLeaves[len(leaves)] = dupLeaf
				if computeSubtreeRoot(dupLeaves) == root1 {
					rt.Fatalf("CVE-2012-2459 collision: duplicated trailing leaf yielded identical root for totalChunks=%d", total1)
				}
			}

			return root1, total1
		}

		rt.Repeat(map[string]func(*rapid.T){
			"": func(_ *rapid.T) {
				checkBuilderInvariants()
			},
			"Write": func(rt *rapid.T) {
				nBytes := rapid.IntRange(0, 3*chunkSize).Draw(rt, "nBytes")
				chunk := rapid.SliceOfN(rapid.Byte(), nBytes, nBytes).Draw(rt, "payload")
				written, err := b.Write(chunk)
				if err != nil {
					rt.Fatalf("Write failed: %v", err)
				}
				if written != len(chunk) {
					rt.Fatalf("Write returned %d, want %d", written, len(chunk))
				}
				model = append(model, chunk...)
				_, _ = verifySumPurityAndOracle()
			},
			"Sum": func(_ *rapid.T) {
				_, _ = verifySumPurityAndOracle()
			},
			"VerifyProof": func(rt *rapid.T) {
				root, total := verifySumPurityAndOracle()
				if total == 0 {
					return
				}
				idx := rapid.Uint64Range(0, total-1).Draw(rt, "chunkIdx")
				leaves := splitIntoMerkleLeaves(model, chunkSize)
				proofRoot, siblings := buildProofAndRoot(leaves, idx)
				if proofRoot != root {
					rt.Fatalf("buildProofAndRoot mismatch: got %x, want %x", proofRoot, root)
				}
				start := int(idx) * chunkSize
				end := min(start+chunkSize, len(model))
				chunkData := model[start:end]
				proof := MerkleProof{
					ChunkIndex:  idx,
					ChunkLen:    uint64(len(chunkData)),
					TotalChunks: total,
					ChunkBytes:  chunkBytes,
					Siblings:    siblings,
				}
				if err := verifyMerkleInclusionUnchecked(chunkData, proof, root); err != nil {
					rt.Fatalf("valid proof rejected for idx=%d total=%d: %v", idx, total, err)
				}
			},
			"VerifyTamperedProof": func(rt *rapid.T) {
				root, total := verifySumPurityAndOracle()
				if total == 0 {
					return
				}
				idx := rapid.Uint64Range(0, total-1).Draw(rt, "tamperIdx")
				leaves := splitIntoMerkleLeaves(model, chunkSize)
				_, siblings := buildProofAndRoot(leaves, idx)
				start := int(idx) * chunkSize
				end := min(start+chunkSize, len(model))
				chunkData := model[start:end]
				proof := MerkleProof{
					ChunkIndex:  idx,
					ChunkLen:    uint64(len(chunkData)),
					TotalChunks: total,
					ChunkBytes:  chunkBytes,
					Siblings:    siblings,
				}

				// 1. Tampered chunk byte must fail closed.
				tamperedChunk := slices.Clone(chunkData)
				tamperedChunk[0] ^= 0x01
				if err := verifyMerkleInclusionUnchecked(tamperedChunk, proof, root); !errors.Is(err, ErrInvalidMerkleProof) {
					rt.Fatalf("tampered chunk accepted (idx=%d): err=%v", idx, err)
				}

				// 2. Truncated sibling path must fail closed (when tree has > 1 chunk).
				if len(siblings) > 0 {
					truncProof := proof
					truncProof.Siblings = slices.Clone(siblings[:len(siblings)-1])
					if err := verifyMerkleInclusionUnchecked(chunkData, truncProof, root); !errors.Is(err, ErrInvalidMerkleProof) {
						rt.Fatalf("truncated sibling path accepted (idx=%d): err=%v", idx, err)
					}

					// 3. Tampered sibling hash must fail closed.
					badSibProof := proof
					badSibProof.Siblings = slices.Clone(siblings)
					badSibProof.Siblings[0][0] ^= 0x80
					if err := verifyMerkleInclusionUnchecked(chunkData, badSibProof, root); !errors.Is(err, ErrInvalidMerkleProof) {
						rt.Fatalf("tampered sibling hash accepted (idx=%d): err=%v", idx, err)
					}
				}

				// 4. Forged non-final short chunk proof (matching its own forged root)
				// must fail closed on non-final length invariant (non-final length mutation #2).
				if chunkSize >= 2 && total >= 2 {
					shortLen := rapid.IntRange(1, chunkSize-1).Draw(rt, "shortLen")
					shortChunk := make([]byte, shortLen)
					copy(shortChunk, chunkData)
					otherChunk := []byte{0x42}
					forgedLeaves := [][32]byte{
						hashMerkleLeaf(0, shortChunk),
						hashMerkleLeaf(1, otherChunk),
					}
					forgedRoot, forgedSibs := buildProofAndRoot(forgedLeaves, 0)
					forgedProof := MerkleProof{
						ChunkIndex:  0,
						ChunkLen:    uint64(shortLen),
						TotalChunks: 2,
						ChunkBytes:  chunkBytes,
						Siblings:    forgedSibs,
					}
					if err := verifyMerkleInclusionUnchecked(shortChunk, forgedProof, forgedRoot); !errors.Is(err, ErrInvalidMerkleProof) {
						rt.Fatalf("non-final short chunk proof accepted (chunkSize=%d shortLen=%d): err=%v", chunkSize, shortLen, err)
					}
				}
			},
		})
	})
}

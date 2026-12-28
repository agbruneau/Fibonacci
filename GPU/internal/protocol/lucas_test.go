package protocol

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/agbruneau/Fib/GPU/internal/fastpath"
	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func TestRunSessionStreamsLucasAndPair(t *testing.T) {
	t.Parallel()

	for _, seq := range []string{"lucas", "pair"} {
		t.Run(seq, func(t *testing.T) {
			t.Parallel()
			const targetN uint64 = 1001
			var binBuf bytes.Buffer
			fpRes, err := fastpath.ComputeSingle(context.Background(), targetN, fastpath.Options{
				Sequence:  seq,
				WriteFIBC: &binBuf,
			})
			if err != nil {
				t.Fatalf("fastpath ref failed: %v", err)
			}

			// Compute per-frame Merkle roots matching worker behavior.
			chunk := uint64(1 << 20)
			var fibMerkle, lucasMerkle string
			if seq == "lucas" {
				mb, _ := fibc.NewMerkleBuilder(chunk)
				_, _ = mb.Write(binBuf.Bytes())
				root, _, _ := mb.Sum()
				lucasMerkle = hex.EncodeToString(root[:])
			} else {
				fibSize, _ := fibc.FrameByteSize(fpRes.Bitlen)
				mbF, _ := fibc.NewMerkleBuilder(chunk)
				_, _ = mbF.Write(binBuf.Bytes()[:fibSize])
				rf, _, _ := mbF.Sum()
				fibMerkle = hex.EncodeToString(rf[:])

				mbL, _ := fibc.NewMerkleBuilder(chunk)
				_, _ = mbL.Write(binBuf.Bytes()[fibSize:])
				rl, _, _ := mbL.Sum()
				lucasMerkle = hex.EncodeToString(rl[:])
			}

			hostToWorkerR, hostToWorkerW := io.Pipe()
			workerToHostR, workerToHostW := io.Pipe()

			doneCh := make(chan error, 1)
			go func() {
				defer func() { _ = workerToHostW.Close() }()
				dec := json.NewDecoder(hostToWorkerR)
				var initMsg InitMessage
				if dErr := dec.Decode(&initMsg); dErr != nil {
					doneCh <- dErr
					return
				}
				commit := CommitItemMessage{
					Type:                  "COMMIT_ITEM",
					ProtocolVersion:       ProtocolVersion,
					ItemIndex:             0,
					N:                     targetN,
					Engine:                "cpu",
					Regime:                "R2",
					Sequence:              seq,
					ParentCassiniOK:       true,
					StepModOK:             true,
					MerkleChunkBytes:      chunk,
					LucasBitlen:           fpRes.LucasBitlen,
					LucasLimbs:            fpRes.LucasLimbs,
					LUCCSHA256:            fpRes.LUCCSHA256,
					LucasBoundarySHA256:   fpRes.LucasBoundarySHA256,
					LucasLowLimbs:         fpRes.Certificate.LucasLowLimbs,
					LucasTopLimbs:         fpRes.Certificate.LucasTopLimbs,
					LucasSci:              fpRes.LucasSci,
					LucasMerkleRootSHA256: lucasMerkle,
					LucasIdentityOK:       true,
				}
				if seq == "pair" {
					commit.Bitlen = fpRes.Bitlen
					commit.Limbs = fpRes.Limbs
					commit.FIBCSHA256 = fpRes.FIBCSHA256
					commit.BoundarySHA256 = fpRes.BoundarySHA256
					commit.LowLimbs = fpRes.Certificate.LowLimbs
					commit.TopLimbs = fpRes.Certificate.TopLimbs
					commit.Sci = fpRes.Sci
					commit.MerkleRootSHA256 = fibMerkle
				}
				_ = writeJSONLine(workerToHostW, commit)

				var chal ChallengeItemMessage
				if dErr := dec.Decode(&chal); dErr != nil {
					doneCh <- dErr
					return
				}
				proof := ProofItemMessage{
					Type:            "PROOF_ITEM",
					ProtocolVersion: ProtocolVersion,
					ItemIndex:       0,
					LucasResidues:   make([]uint64, len(chal.Primes)),
				}
				if seq == "pair" {
					proof.Residues = make([]uint64, len(chal.Primes))
				}
				for i, p := range chal.Primes {
					if seq == "pair" {
						fn, _ := oracle.FastDoublingModUint64(targetN, p)
						proof.Residues[i] = fn
					}
					proof.LucasResidues[i] = oracle.FastDoublingLucasModUint64(targetN, p)
				}
				_ = writeJSONLine(workerToHostW, proof)
				_ = writeJSONLine(workerToHostW, DoneMessage{
					Type:            "DONE",
					ProtocolVersion: ProtocolVersion,
					ItemsCompleted:  1,
					PeakDiskBytes:   4096,
					RAMPeakBytes:    8192,
				})
				doneCh <- nil
			}()

			sess, err := RunSessionStreams(context.Background(), hostToWorkerW, workerToHostR, SessionConfig{
				Init: InitMessage{
					Mode:             "calc",
					Sequence:         seq,
					Targets:          []uint64{targetN},
					Format:           "sci",
					MerkleChunkBytes: chunk,
				},
				EmitV11Stats: true,
			})
			_ = hostToWorkerW.Close()
			if wErr := <-doneCh; wErr != nil {
				t.Fatalf("mock worker failed: %v", wErr)
			}
			if err != nil {
				t.Fatalf("RunSessionStreams(%s) failed: %v", seq, err)
			}
			if len(sess.Items) != 1 || sess.Items[0].Certificate.CertVersion != oracle.CertVersionV12 {
				t.Fatalf("unexpected session result: %+v", sess)
			}

			// Verify committed binary file verification (O(1) RAM + Merkle) + negative cases.
			tmpFile := filepath.Join(t.TempDir(), "committed.bin")
			if err := os.WriteFile(tmpFile, binBuf.Bytes(), 0o600); err != nil {
				t.Fatalf("write committed bin: %v", err)
			}
			if err := verifyCommittedFIBCFile(tmpFile, sess.Items); err != nil {
				t.Fatalf("verifyCommittedFIBCFile(%s) failed: %v", seq, err)
			}
			// Trailing byte rejected.
			if err := os.WriteFile(tmpFile, append(binBuf.Bytes(), 0x00), 0o600); err != nil {
				t.Fatalf("write trailing bin: %v", err)
			}
			if err := verifyCommittedFIBCFile(tmpFile, sess.Items); !errors.Is(err, ErrCommittedFileMismatch) {
				t.Errorf("expected ErrCommittedFileMismatch on trailing byte, got %v", err)
			}
		})
	}
}

func TestProtocolLucasRejectsViolations(t *testing.T) {
	t.Parallel()

	// Invalid sequence in InitMessage.
	if _, err := normalizeSessionConfig(SessionConfig{
		Init: InitMessage{Targets: []uint64{10}, Sequence: "bad"},
	}); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("expected ErrProtocolViolation on bad sequence, got %v", err)
	}

	// Lucas commit with lucas_identity_ok == false or Fib fields leaked.
	initLucas := InitMessage{Sequence: "lucas", SciPrecision: 7}
	badCommit := CommitItemMessage{
		ItemIndex: 0, N: 10, Engine: "cpu", Regime: "R2", Sequence: "lucas",
		ParentCassiniOK: true, StepModOK: true, LucasIdentityOK: false,
	}
	if err := validateCommitMessage(&badCommit, 0, 10, initLucas); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("expected rejection when lucas_identity_ok=false, got %v", err)
	}
	badCommit.LucasIdentityOK = true
	badCommit.FIBCSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if err := validateCommitMessage(&badCommit, 0, 10, initLucas); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("expected rejection when lucas commit carries fibc_sha256, got %v", err)
	}

	// Lucas proof with forged residue or leaked fib residues.
	primes, _ := oracle.DrawChallengePrimes(16)
	badProof := ProofItemMessage{ItemIndex: 0, Residues: make([]uint64, 16), LucasResidues: make([]uint64, 16)}
	if err := validateProofMessageForSeq(&badProof, 0, 10, primes, "lucas"); !errors.Is(err, ErrProtocolViolation) {
		t.Errorf("expected rejection when lucas proof carries residues, got %v", err)
	}
	badProof.Residues = nil
	if err := validateProofMessageForSeq(&badProof, 0, 10, primes, "lucas"); !errors.Is(err, ErrChallengeMismatch) {
		t.Errorf("expected ErrChallengeMismatch on zero lucas residues, got %v", err)
	}
}

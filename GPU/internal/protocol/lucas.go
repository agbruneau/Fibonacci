package protocol

import (
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func normalizeProtoSequence(seq string) string {
	if seq == "" {
		return "fib"
	}
	return seq
}

func validateLucasOrPairCommit(c *CommitItemMessage, wantN uint64, wantSeq string, initMsg InitMessage) error {
	if c.Sequence != wantSeq {
		return fmt.Errorf("%w: commit sequence %q != expected %q", ErrProtocolViolation, c.Sequence, wantSeq)
	}
	if !c.LucasIdentityOK {
		return fmt.Errorf("%w: lucas_identity_ok must be true", ErrProtocolViolation)
	}
	if wantSeq == "pair" {
		if err := validateFibCommitFields(c, wantN, initMsg); err != nil {
			return err
		}
	} else if c.FIBCSHA256 != "" || c.BoundarySHA256 != "" || c.Bitlen != 0 || c.Limbs != 0 {
		return fmt.Errorf("%w: lucas-only COMMIT_ITEM must omit Fibonacci fields", ErrProtocolViolation)
	}
	if err := validateLucasCommitHeader(c, wantN); err != nil {
		return err
	}
	return validateLucasCommitBoundariesAndSci(c, wantN, initMsg)
}

func validateLucasCommitHeader(c *CommitItemMessage, wantN uint64) error {
	wantBitlen := oracle.ExactBitlenLucas(wantN)
	if c.LucasBitlen != wantBitlen {
		return fmt.Errorf("%w: commit lucas_bitlen %d != exact %d", ErrProtocolViolation, c.LucasBitlen, wantBitlen)
	}
	wantLimbs := fibc.LimbsCount(wantBitlen)
	if c.LucasLimbs != wantLimbs {
		return fmt.Errorf("%w: commit lucas_limbs %d != expected %d", ErrProtocolViolation, c.LucasLimbs, wantLimbs)
	}
	if !isLowerHex64(c.LUCCSHA256) || !isLowerHex64(c.LucasBoundarySHA256) {
		return fmt.Errorf("%w: invalid Lucas hex digest in COMMIT_ITEM", ErrProtocolViolation)
	}
	return nil
}

func validateLucasCommitBoundariesAndSci(c *CommitItemMessage, wantN uint64, initMsg InitMessage) error {
	wantWin := min(c.LucasLimbs, fibc.BoundaryLimbWindow)
	if uint64(len(c.LucasLowLimbs)) != wantWin || uint64(len(c.LucasTopLimbs)) != wantWin {
		return fmt.Errorf("%w: Lucas boundary limbs window mismatch", ErrProtocolViolation)
	}
	wantBoundary := fibc.LucasBoundarySHA256(c.N, c.LucasBitlen, c.LucasLimbs, c.LucasLowLimbs, c.LucasTopLimbs)
	if c.LucasBoundarySHA256 != wantBoundary {
		return fmt.Errorf("%w: lucas_boundary_sha256 mismatch", ErrProtocolViolation)
	}
	wantLow := oracle.FastDoublingLucasMod2Pow64W(wantN, len(c.LucasLowLimbs))
	if !slices.Equal(c.LucasLowLimbs, wantLow) {
		return fmt.Errorf("%w: lucas_low_limbs mismatch", ErrProtocolViolation)
	}
	if err := oracle.VerifyLucasTopLimbsBinet(wantN, c.LucasBitlen, c.LucasTopLimbs); err != nil {
		return fmt.Errorf("%w: %w", ErrProtocolViolation, err)
	}
	exactIn := c.LucasLimbs <= fibc.BoundaryLimbWindow
	derivedSci, err := fibc.FormatScientific61(c.LucasBitlen, c.LucasTopLimbs, exactIn, initMsg.SciPrecision)
	if err != nil {
		return fmt.Errorf("%w: re-derive lucas sci61: %w", ErrProtocolViolation, err)
	}
	if c.LucasSci != derivedSci {
		return fmt.Errorf("%w: commit lucas_sci %q != derived %q", ErrProtocolViolation, c.LucasSci, derivedSci)
	}
	if initMsg.MerkleChunkBytes > 0 && (c.MerkleChunkBytes != initMsg.MerkleChunkBytes || !isLowerHex64(c.LucasMerkleRootSHA256)) {
		return fmt.Errorf("%w: missing or invalid Lucas merkle commitment", ErrProtocolViolation)
	}
	return nil
}

func validateLucasOrPairProof(p *ProofItemMessage, wantN uint64, primes []uint64, wantSeq string) error {
	if len(p.LucasResidues) != len(primes) {
		return fmt.Errorf("%w: PROOF_ITEM lucas_residues len %d != %d", ErrProtocolViolation, len(p.LucasResidues), len(primes))
	}
	if wantSeq == "pair" && len(p.Residues) != len(primes) {
		return fmt.Errorf("%w: PROOF_ITEM residues len %d != %d", ErrProtocolViolation, len(p.Residues), len(primes))
	}
	if wantSeq == "lucas" && len(p.Residues) != 0 {
		return fmt.Errorf("%w: lucas-only PROOF_ITEM must omit residues", ErrProtocolViolation)
	}
	for i, prime := range primes {
		wantF, _ := oracle.FastDoublingModUint64(wantN, prime)
		wantL := oracle.FastDoublingLucasModUint64(wantN, prime)
		if wantSeq == "pair" && p.Residues[i] != wantF {
			return fmt.Errorf("%w: residue[%d] = %d != %d", ErrChallengeMismatch, i, p.Residues[i], wantF)
		}
		if p.LucasResidues[i] != wantL {
			return fmt.Errorf("%w: lucas_residue[%d] = %d != %d", ErrChallengeMismatch, i, p.LucasResidues[i], wantL)
		}
		if !oracle.CheckPellIdentityMod(wantN, wantF, p.LucasResidues[i], prime) {
			return fmt.Errorf("%w: Pell identity failed at prime[%d]", ErrChallengeMismatch, i)
		}
	}
	return nil
}

func sealLucasOrPairSessionItems(
	pending []pendingItem,
	done DoneMessage,
	elapsedMS uint64,
	cfg SessionConfig,
	wantSeq string,
) ([]CommittedResult, error) {
	items := make([]CommittedResult, 0, len(pending))
	for i := range pending {
		cert := buildV12CertFromPending(&pending[i], done, elapsedMS, cfg, wantSeq)
		if err := oracle.SealCert(&cert); err != nil {
			return nil, fmt.Errorf("%w: seal v1.2 cert: %w", ErrProtocolViolation, err)
		}
		if err := oracle.VerifyCertCore(&cert); err != nil {
			return nil, fmt.Errorf("%w: verify sealed v1.2 cert: %w", ErrProtocolViolation, err)
		}
		items = append(items, committedResultFromCommit(pending[i].commit, wantSeq, cert))
	}
	return items, nil
}

func buildV12CertFromPending(
	it *pendingItem,
	done DoneMessage,
	elapsedMS uint64,
	cfg SessionConfig,
	wantSeq string,
) oracle.TitanCertificate {
	c := it.commit
	lucasOK := c.LucasIdentityOK
	cert := oracle.TitanCertificate{
		CertVersion:           oracle.CertVersionV12,
		ProtocolVersion:       ProtocolVersion,
		Engine:                c.Engine,
		Regime:                c.Regime,
		Sequence:              wantSeq,
		N:                     c.N,
		SciPrecision:          cfg.Init.SciPrecision,
		ParentCassiniOK:       c.ParentCassiniOK,
		StepModOK:             c.StepModOK,
		ChallengePrimes:       it.primes,
		LucasBitlen:           c.LucasBitlen,
		LucasLimbs:            c.LucasLimbs,
		LUCCSHA256:            c.LUCCSHA256,
		LucasBoundarySHA256:   c.LucasBoundarySHA256,
		LucasLowLimbs:         c.LucasLowLimbs,
		LucasTopLimbs:         c.LucasTopLimbs,
		LucasSci:              c.LucasSci,
		LucasResidues:         it.lucasResidues,
		LucasMerkleRootSHA256: c.LucasMerkleRootSHA256,
		LucasIdentityOK:       &lucasOK,
	}
	if wantSeq == "pair" {
		cert.Bitlen = c.Bitlen
		cert.Limbs = c.Limbs
		cert.FIBCSHA256 = c.FIBCSHA256
		cert.BoundarySHA256 = c.BoundarySHA256
		cert.LowLimbs = c.LowLimbs
		cert.TopLimbs = c.TopLimbs
		cert.Sci = c.Sci
		cert.Residues = it.residues
		cert.MerkleRootSHA256 = c.MerkleRootSHA256
	}
	peakDisk := done.PeakDiskBytes
	ramPeak := done.RAMPeakBytes
	el := elapsedMS
	var zeroCU uint64
	cert.PeakDiskBytes = &peakDisk
	cert.RAMPeakBytes = &ramPeak
	cert.ElapsedMS = &el
	cert.LocalCUCost = &zeroCU
	cert.MerkleChunkBytes = c.MerkleChunkBytes
	return cert
}

func committedResultFromCommit(c CommitItemMessage, seq string, cert oracle.TitanCertificate) CommittedResult {
	return CommittedResult{
		ItemIndex:             c.ItemIndex,
		N:                     c.N,
		Engine:                c.Engine,
		Regime:                c.Regime,
		Sequence:              seq,
		Bitlen:                c.Bitlen,
		Limbs:                 c.Limbs,
		FIBCSHA256:            c.FIBCSHA256,
		BoundarySHA256:        c.BoundarySHA256,
		LowLimbs:              c.LowLimbs,
		TopLimbs:              c.TopLimbs,
		Sci:                   c.Sci,
		MerkleChunkBytes:      c.MerkleChunkBytes,
		MerkleRootSHA256:      c.MerkleRootSHA256,
		LucasBitlen:           c.LucasBitlen,
		LucasLimbs:            c.LucasLimbs,
		LUCCSHA256:            c.LUCCSHA256,
		LucasBoundarySHA256:   c.LucasBoundarySHA256,
		LucasLowLimbs:         c.LucasLowLimbs,
		LucasTopLimbs:         c.LucasTopLimbs,
		LucasSci:              c.LucasSci,
		LucasMerkleRootSHA256: c.LucasMerkleRootSHA256,
		LucasIdentityOK:       c.LucasIdentityOK,
		Certificate:           cert,
	}
}

func verifyCommittedLucasOrPairFile(r io.Reader, items []CommittedResult) error {
	for i := range items {
		item := items[i]
		if item.Sequence == "pair" {
			fibSize, err := fibc.FrameByteSize(item.Bitlen)
			if err != nil || fibSize > math.MaxInt64 {
				return fmt.Errorf("%w: invalid FIBC frame size for N=%d", ErrCommittedFileMismatch, item.N)
			}
			if vErr := verifySingleCommittedFrame(io.LimitReader(r, int64(fibSize)), item); vErr != nil {
				return vErr
			}
		}
		lucasSize, err := fibc.FrameByteSize(item.LucasBitlen)
		if err != nil || lucasSize > math.MaxInt64 {
			return fmt.Errorf("%w: invalid LUCC frame size for N=%d", ErrCommittedFileMismatch, item.N)
		}
		if vErr := verifySingleCommittedLucasFrame(io.LimitReader(r, int64(lucasSize)), item); vErr != nil {
			return vErr
		}
	}
	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: unexpected trailing data after committed Lucas/pair stream", ErrCommittedFileMismatch)
	}
	return nil
}

func verifySingleCommittedLucasFrame(r io.Reader, item CommittedResult) error {
	var (
		mb      *fibc.MerkleBuilder
		inspect = r
	)
	if item.MerkleChunkBytes > 0 {
		var mErr error
		mb, mErr = fibc.NewMerkleBuilder(item.MerkleChunkBytes)
		if mErr != nil {
			return fmt.Errorf("%w: %w", ErrCommittedFileMismatch, mErr)
		}
		inspect = io.TeeReader(r, mb)
	}
	summary, sErr := fibc.InspectSingleLucasFrame(inspect, nil)
	if sErr != nil {
		return fmt.Errorf("%w: %w", ErrCommittedFileMismatch, sErr)
	}
	if summary.N != item.N || summary.Bitlen != item.LucasBitlen || summary.Limbs != item.LucasLimbs {
		return fmt.Errorf("%w: LUCC frame metadata mismatch for N=%d", ErrCommittedFileMismatch, item.N)
	}
	if summary.LUCCSHA256 != item.LUCCSHA256 || summary.LucasBoundarySHA256 != item.LucasBoundarySHA256 {
		return fmt.Errorf("%w: LUCC frame digest mismatch for N=%d", ErrCommittedFileMismatch, item.N)
	}
	if mb != nil {
		gotRoot, _, sumErr := mb.Sum()
		if sumErr != nil {
			return fmt.Errorf("%w: %w", ErrCommittedFileMismatch, sumErr)
		}
		gotHex := hex.EncodeToString(gotRoot[:])
		if subtle.ConstantTimeCompare([]byte(gotHex), []byte(item.LucasMerkleRootSHA256)) != 1 {
			return fmt.Errorf("%w: lucas_merkle_root_sha256 mismatch for N=%d", ErrCommittedFileMismatch, item.N)
		}
	}
	return nil
}

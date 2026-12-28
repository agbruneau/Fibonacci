package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func (r *runner) runVerify(cmd *Command, stdout io.Writer) error {
	start := time.Now()
	absPath, err := filepath.Abs(cmd.TargetPath)
	if err != nil {
		return fmt.Errorf("%w: resolve path: %w", errVerifyIntegrity, err)
	}
	root, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return fmt.Errorf("%w: open dir: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(absPath))
	if err != nil {
		return fmt.Errorf("%w: open target: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = f.Close() }()

	var magic [4]byte
	nRead, readErr := io.ReadFull(f, magic[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: read header: %w", errVerifyIntegrity, readErr)
	}
	stream := io.MultiReader(bytes.NewReader(magic[:nRead]), f)

	var rep *VerifyJSONReport
	if nRead == 4 && (string(magic[:]) == fibc.Magic || string(magic[:]) == fibc.LucasMagic) {
		rep, err = verifyBinaryStream(stream, absPath, cmd, start)
	} else {
		rep, err = verifyCertStream(stream, cmd, start)
	}
	if err != nil {
		return err
	}
	return emitVerifyOutput(stdout, cmd, rep)
}

type binaryStreamAcc struct {
	fibCount   int
	lucasCount int
	lastFib    *fibc.FrameSummary
	lastFibSci string
	lastLuc    *fibc.LucasFrameSummary
	lastLucSci string
	lastN      uint64
	prevFib    *fibc.FrameSummary
	lucasIDOK  bool
}

func verifyBinaryStream(r io.Reader, absPath string, cmd *Command, start time.Time) (*VerifyJSONReport, error) {
	primes, err := oracle.DrawChallengePrimes(cmd.ChallengePrimes)
	if err != nil {
		return nil, fmt.Errorf("%w: draw challenge primes: %w", errVerifyIntegrity, err)
	}

	var (
		mb      *fibc.MerkleBuilder
		inspect = r
	)
	if cmd.MerkleChunkBytes > 0 {
		mb, err = fibc.NewMerkleBuilder(cmd.MerkleChunkBytes)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errVerifyIntegrity, err)
		}
		inspect = io.TeeReader(r, mb)
	}

	var acc binaryStreamAcc
	count, err := fibc.InspectMixedFrameStream(inspect, primes, func(mf *fibc.MixedFrame) error {
		return handleMixedFrame(&acc, mf, primes, cmd.Precision)
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errVerifyIntegrity, err)
	}

	merkleRootHex, merkleVerified, merkleProof, err := finalizeFIBCMerkleChecks(absPath, cmd, mb)
	if err != nil {
		return nil, err
	}
	return buildBinaryVerifyReport(&acc, count, len(primes), merkleRootHex, merkleVerified, merkleProof, start), nil
}

func handleMixedFrame(acc *binaryStreamAcc, mf *fibc.MixedFrame, primes []uint64, prec int) error {
	if !mf.IsLucas {
		if err := verifySingleFrameMath(mf.Fib, primes); err != nil {
			return err
		}
		sci, err := fibc.FormatScientific61(mf.Fib.Bitlen, mf.Fib.TopLimbs, mf.Fib.Limbs <= fibc.BoundaryLimbWindow, prec)
		if err != nil {
			return fmt.Errorf("%w: format sci61: %w", errVerifyIntegrity, err)
		}
		acc.fibCount++
		acc.lastFib = mf.Fib
		acc.lastFibSci = sci
		acc.lastN = mf.Fib.N
		acc.prevFib = mf.Fib
		return nil
	}

	if err := verifySingleLucasFrameMath(mf.Lucas, acc.prevFib, primes); err != nil {
		return err
	}
	sci, err := fibc.FormatScientific61(mf.Lucas.Bitlen, mf.Lucas.TopLimbs, mf.Lucas.Limbs <= fibc.BoundaryLimbWindow, prec)
	if err != nil {
		return fmt.Errorf("%w: format lucas sci61: %w", errVerifyIntegrity, err)
	}
	acc.lucasCount++
	acc.lastLuc = mf.Lucas
	acc.lastLucSci = sci
	acc.lastN = mf.Lucas.N
	acc.prevFib = nil
	acc.lucasIDOK = true
	return nil
}

func buildBinaryVerifyReport(
	acc *binaryStreamAcc,
	count, primesCount int,
	merkleRootHex string,
	merkleVerified bool,
	merkleProof *VerifyMerkleProofJSON,
	start time.Time,
) *VerifyJSONReport {
	rep := &VerifyJSONReport{
		Status:               "VERIFIED_END_TO_END",
		Verified:             true,
		Items:                count,
		N:                    acc.lastN,
		ChallengePrimesCount: primesCount,
		MerkleVerified:       merkleVerified,
		MerkleProof:          merkleProof,
		VerifyMS:             durationToUint64MS(time.Since(start)),
	}
	switch {
	case acc.fibCount > 0 && acc.lucasCount == 0:
		rep.TargetKind = "fibc"
		rep.Bitlen = acc.lastFib.Bitlen
		rep.Limbs = acc.lastFib.Limbs
		rep.FIBCSHA256 = acc.lastFib.FIBCSHA256
		rep.Sci = acc.lastFibSci
		rep.MerkleRootSHA256 = merkleRootHex
	case acc.fibCount == 0 && acc.lucasCount > 0:
		rep.TargetKind = "lucc"
		rep.Sequence = "lucas"
		rep.LucasBitlen = acc.lastLuc.Bitlen
		rep.LucasLimbs = acc.lastLuc.Limbs
		rep.LUCCSHA256 = acc.lastLuc.LUCCSHA256
		rep.LucasSci = acc.lastLucSci
		rep.LucasMerkleRootSHA256 = merkleRootHex
		idOK := acc.lucasIDOK
		rep.LucasIdentityOK = &idOK
	default:
		rep.TargetKind = "pair"
		rep.Sequence = "pair"
		rep.Bitlen = acc.lastFib.Bitlen
		rep.Limbs = acc.lastFib.Limbs
		rep.FIBCSHA256 = acc.lastFib.FIBCSHA256
		rep.Sci = acc.lastFibSci
		rep.LucasBitlen = acc.lastLuc.Bitlen
		rep.LucasLimbs = acc.lastLuc.Limbs
		rep.LUCCSHA256 = acc.lastLuc.LUCCSHA256
		rep.LucasSci = acc.lastLucSci
		rep.MerkleRootSHA256 = merkleRootHex
		idOK := acc.lucasIDOK
		rep.LucasIdentityOK = &idOK
	}
	return rep
}

func finalizeFIBCMerkleChecks(
	absPath string,
	cmd *Command,
	mb *fibc.MerkleBuilder,
) (rootHex string, verified bool, proofJSON *VerifyMerkleProofJSON, err error) {
	if mb == nil {
		return "", false, nil, nil
	}
	rootArr, _, sumErr := mb.Sum()
	if sumErr != nil {
		return "", false, nil, fmt.Errorf("%w: %w", errVerifyIntegrity, sumErr)
	}
	rootHex = hex.EncodeToString(rootArr[:])
	expectedRoot := rootArr
	if cmd.ExpectedMerkleRoot != "" {
		if subtle.ConstantTimeCompare([]byte(rootHex), []byte(cmd.ExpectedMerkleRoot)) != 1 {
			return "", false, nil, fmt.Errorf("%w: merkle_root_sha256 mismatch (got %s, want %s)",
				errVerifyIntegrity, rootHex, cmd.ExpectedMerkleRoot)
		}
		rawExp, _ := hex.DecodeString(cmd.ExpectedMerkleRoot)
		copy(expectedRoot[:], rawExp)
		verified = true
	}
	if cmd.VerifyMerkleChunkSet {
		var pErr error
		proofJSON, pErr = verifyFIBCChunkInclusion(absPath, cmd.MerkleChunkBytes, cmd.VerifyMerkleChunk, expectedRoot)
		if pErr != nil {
			return "", false, nil, pErr
		}
		verified = true
	}
	return rootHex, verified, proofJSON, nil
}

func verifyFIBCChunkInclusion(absPath string, chunkBytes, chunkIdx uint64, expectedRoot [32]byte) (*VerifyMerkleProofJSON, error) {
	rootDir, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return nil, fmt.Errorf("%w: open dir for merkle proof: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = rootDir.Close() }()

	pf, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return nil, fmt.Errorf("%w: open file for merkle proof: %w", errVerifyIntegrity, err)
	}
	proof, _, pErr := fibc.BuildMerkleProofFromReader(pf, chunkBytes, chunkIdx)
	_ = pf.Close()
	if pErr != nil {
		return nil, fmt.Errorf("%w: build merkle proof: %w", errVerifyIntegrity, pErr)
	}

	cf, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return nil, fmt.Errorf("%w: reopen file for chunk verification: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = cf.Close() }()

	offset := chunkIdx * chunkBytes
	if offset > math.MaxInt64 || proof.ChunkLen > math.MaxInt {
		return nil, fmt.Errorf("%w: chunk offset or length overflow", errVerifyIntegrity)
	}
	if _, sErr := cf.Seek(int64(offset), io.SeekStart); sErr != nil {
		return nil, fmt.Errorf("%w: seek chunk %d: %w", errVerifyIntegrity, chunkIdx, sErr)
	}
	chunkData := make([]byte, int(proof.ChunkLen))
	if _, rErr := io.ReadFull(cf, chunkData); rErr != nil {
		return nil, fmt.Errorf("%w: read chunk %d: %w", errVerifyIntegrity, chunkIdx, rErr)
	}
	if vErr := fibc.VerifyMerkleInclusion(chunkData, proof, expectedRoot); vErr != nil {
		return nil, fmt.Errorf("%w: %w", errVerifyIntegrity, vErr)
	}

	siblings := make([]VerifyMerkleSiblingJSON, len(proof.Siblings))
	for i := range proof.Siblings {
		side := ""
		if i < len(proof.SiblingSides) {
			side = proof.SiblingSides[i]
		}
		siblings[i] = VerifyMerkleSiblingJSON{
			Hash: hex.EncodeToString(proof.Siblings[i][:]),
			Side: side,
		}
	}
	return &VerifyMerkleProofJSON{
		ChunkIndex:  proof.ChunkIndex,
		TotalChunks: proof.TotalChunks,
		ChunkBytes:  proof.ChunkBytes,
		LeafSHA256:  hex.EncodeToString(proof.LeafHash[:]),
		RootSHA256:  hex.EncodeToString(expectedRoot[:]),
		Siblings:    siblings,
		Verified:    true,
	}, nil
}

func verifySingleFrameMath(s *fibc.FrameSummary, primes []uint64) error {
	if s.N > oracle.MaxSupportedIndex {
		return fmt.Errorf("%w: index %d exceeds max", errVerifyIntegrity, s.N)
	}
	wantBitlen := oracle.ExactBitlen(s.N)
	if s.Bitlen != wantBitlen {
		return fmt.Errorf("%w: bitlen %d != exact %d", errVerifyIntegrity, s.Bitlen, wantBitlen)
	}
	if len(s.LowLimbs) > 0 {
		wantLow := oracle.FastDoublingMod2Pow64W(s.N, len(s.LowLimbs))
		if !slices.Equal(s.LowLimbs, wantLow) {
			return fmt.Errorf("%w: low_limbs mismatch for F(%d)", errVerifyIntegrity, s.N)
		}
	}
	if err := oracle.VerifyTopLimbsBinet(s.N, s.Bitlen, s.TopLimbs); err != nil {
		return fmt.Errorf("%w: %w", errVerifyIntegrity, err)
	}
	for i, p := range primes {
		want, _ := oracle.FastDoublingModUint64(s.N, p)
		if s.Residues[i] != want {
			return fmt.Errorf("%w: modular residue mismatch at prime %d for F(%d)", errVerifyIntegrity, i, s.N)
		}
	}
	return nil
}

func verifySingleLucasFrameMath(s *fibc.LucasFrameSummary, pairedFib *fibc.FrameSummary, primes []uint64) error {
	if s.N > oracle.MaxSupportedIndex {
		return fmt.Errorf("%w: index %d exceeds max", errVerifyIntegrity, s.N)
	}
	wantBitlen := oracle.ExactBitlenLucas(s.N)
	if s.Bitlen != wantBitlen {
		return fmt.Errorf("%w: lucas bitlen %d != exact %d", errVerifyIntegrity, s.Bitlen, wantBitlen)
	}
	if len(s.LowLimbs) > 0 {
		wantLow := oracle.FastDoublingLucasMod2Pow64W(s.N, len(s.LowLimbs))
		if !slices.Equal(s.LowLimbs, wantLow) {
			return fmt.Errorf("%w: lucas low_limbs mismatch for L(%d)", errVerifyIntegrity, s.N)
		}
	}
	if err := oracle.VerifyLucasTopLimbsBinet(s.N, s.Bitlen, s.TopLimbs); err != nil {
		return fmt.Errorf("%w: %w", errVerifyIntegrity, err)
	}
	for i, p := range primes {
		wantL := oracle.FastDoublingLucasModUint64(s.N, p)
		if s.Residues[i] != wantL {
			return fmt.Errorf("%w: Lucas modular residue mismatch at prime %d for L(%d)", errVerifyIntegrity, i, s.N)
		}
		fnMod, _ := oracle.FastDoublingModUint64(s.N, p)
		if pairedFib != nil && pairedFib.N == s.N && i < len(pairedFib.Residues) {
			fnMod = pairedFib.Residues[i]
		}
		if !oracle.CheckPellIdentityMod(s.N, fnMod, s.Residues[i], p) {
			return fmt.Errorf("%w: Pell identity mismatch at prime %d for L(%d)", errVerifyIntegrity, i, s.N)
		}
	}
	return nil
}

func verifyCertStream(r io.Reader, cmd *Command, start time.Time) (*VerifyJSONReport, error) {
	limited := io.LimitReader(r, MaxCertFileBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("%w: read cert: %w", errVerifyIntegrity, err)
	}
	if len(raw) > MaxCertFileBytes {
		return nil, fmt.Errorf("%w: certificate exceeds %d bytes", errVerifyIntegrity, MaxCertFileBytes)
	}

	var expectedPub ed25519.PublicKey
	if cmd.VerifyPubkey != "" {
		var kErr error
		expectedPub, kErr = oracle.LoadEd25519PublicKeyFile(cmd.VerifyPubkey)
		if kErr != nil {
			return nil, fmt.Errorf("%w: load verify pubkey: %w", errVerifyIntegrity, kErr)
		}
	}
	cert, vErr := oracle.VerifyCertJSON(raw, oracle.VerifyCertOptions{
		ExpectedEd25519Pubkey: expectedPub,
		RequireEd25519:        cmd.RequireEd25519,
	})
	if vErr != nil {
		return nil, fmt.Errorf("%w: %w", errVerifyIntegrity, vErr)
	}
	if err := verifyCertSciFields(cert); err != nil {
		return nil, err
	}
	return buildCertVerifyReport(cert, start), nil
}

func verifyCertSciFields(cert *oracle.TitanCertificate) error {
	if cert.Sequence != "lucas" {
		derivedSci, err := fibc.FormatScientific61(cert.Bitlen, cert.TopLimbs, cert.Limbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
		if err != nil || derivedSci != cert.Sci {
			return fmt.Errorf("%w: certificate sci %q disagrees with sci61 %q", errVerifyIntegrity, cert.Sci, derivedSci)
		}
	}
	if cert.CertVersion == oracle.CertVersionV12 {
		derivedLucasSci, err := fibc.FormatScientific61(cert.LucasBitlen, cert.LucasTopLimbs, cert.LucasLimbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
		if err != nil || derivedLucasSci != cert.LucasSci {
			return fmt.Errorf("%w: certificate lucas_sci %q disagrees with sci61 %q", errVerifyIntegrity, cert.LucasSci, derivedLucasSci)
		}
	}
	return nil
}

func buildCertVerifyReport(cert *oracle.TitanCertificate, start time.Time) *VerifyJSONReport {
	cassini := cert.ParentCassiniOK
	stepMod := cert.StepModOK
	ed25519Verified := cert.Ed25519Pubkey != "" && cert.Ed25519Sig != ""
	return &VerifyJSONReport{
		Status:                "CERT_CONSISTENT_NOT_E2E_PROOF",
		TargetKind:            "cert",
		Sequence:              cert.Sequence,
		Verified:              true,
		Items:                 1,
		N:                     cert.N,
		Bitlen:                cert.Bitlen,
		Limbs:                 cert.Limbs,
		FIBCSHA256:            cert.FIBCSHA256,
		Sci:                   cert.Sci,
		LucasBitlen:           cert.LucasBitlen,
		LucasLimbs:            cert.LucasLimbs,
		LUCCSHA256:            cert.LUCCSHA256,
		LucasSci:              cert.LucasSci,
		LucasIdentityOK:       cert.LucasIdentityOK,
		CertVersion:           cert.CertVersion,
		ChallengePrimesCount:  len(cert.ChallengePrimes),
		ParentCassiniOK:       &cassini,
		StepModOK:             &stepMod,
		MerkleRootSHA256:      cert.MerkleRootSHA256,
		LucasMerkleRootSHA256: cert.LucasMerkleRootSHA256,
		MerkleVerified:        false,
		Ed25519Verified:       ed25519Verified,
		VerifyMS:              durationToUint64MS(time.Since(start)),
		Notice:                "TitanCert internal consistency verified; only a .fibc/.lucc frame verified with fresh challenge primes constitutes an end-to-end proof.",
	}
}

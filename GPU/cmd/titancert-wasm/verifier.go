// Command titancert-wasm provides a zero-dependency WebAssembly cryptographic
// verifier for TitanCert v1/v1.1/v1.2 certificates and streaming FIBC v1 /
// LUCC v1 binary frames in O(1) browser memory.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

const (
	statusVerificationFailed = "VERIFICATION_FAILED"
	defaultFrameSciPrecision = 7
	maxTrackedMerkleLeaves   = 4096
	certOnlyHonestNotice     = "TitanCert internal consistency verified; only a streamed .fibc/.lucc frame verified with fresh challenge primes constitutes an end-to-end proof."
)

// CertVerifyResult is the JSON-serializable result returned by VerifyCertJSON.
// All 64-bit integer fields are decimal strings to avoid IEEE-754 precision loss in JS.
type CertVerifyResult struct {
	OK                    bool   `json:"ok"`
	Status                string `json:"status"`
	Error                 string `json:"error,omitempty"`
	CertVersion           string `json:"cert_version,omitempty"`
	Sequence              string `json:"sequence,omitempty"`
	Engine                string `json:"engine,omitempty"`
	Regime                string `json:"regime,omitempty"`
	N                     string `json:"n,omitempty"`
	Bitlen                string `json:"bitlen,omitempty"`
	Limbs                 string `json:"limbs,omitempty"`
	FIBCSHA256            string `json:"fibc_sha256,omitempty"`
	BoundarySHA256        string `json:"boundary_sha256,omitempty"`
	Sci                   string `json:"sci,omitempty"`
	SciPrecision          int    `json:"sci_precision,omitempty"`
	LucasBitlen           string `json:"lucas_bitlen,omitempty"`
	LucasLimbs            string `json:"lucas_limbs,omitempty"`
	LUCCSHA256            string `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string `json:"lucas_boundary_sha256,omitempty"`
	LucasSci              string `json:"lucas_sci,omitempty"`
	LucasIdentityOK       *bool  `json:"lucas_identity_ok,omitempty"`
	ParentCassiniOK       bool   `json:"parent_cassini_ok,omitempty"`
	StepModOK             bool   `json:"step_mod_ok,omitempty"`
	ChallengePrimesCount  int    `json:"challenge_primes_count,omitempty"`
	MerkleChunkBytes      string `json:"merkle_chunk_bytes,omitempty"`
	MerkleRootSHA256      string `json:"merkle_root_sha256,omitempty"`
	LucasMerkleRootSHA256 string `json:"lucas_merkle_root_sha256,omitempty"`
	CertSHA256            string `json:"cert_sha256,omitempty"`
	Ed25519Present        bool   `json:"ed25519_present,omitempty"`
	Ed25519Verified       bool   `json:"ed25519_verified,omitempty"`
	Ed25519Pubkey         string `json:"ed25519_pubkey,omitempty"`
	Notice                string `json:"notice,omitempty"`
}

// CompareCertsResult is the JSON-serializable result returned by CompareCertsJSON.
type CompareCertsResult struct {
	OK                    bool              `json:"ok"`
	Match                 bool              `json:"match"`
	Status                string            `json:"status"`
	Error                 string            `json:"error,omitempty"`
	Sequence              string            `json:"sequence,omitempty"`
	N                     string            `json:"n,omitempty"`
	Bitlen                string            `json:"bitlen,omitempty"`
	Limbs                 string            `json:"limbs,omitempty"`
	LucasBitlen           string            `json:"lucas_bitlen,omitempty"`
	LucasLimbs            string            `json:"lucas_limbs,omitempty"`
	EngineLeft            string            `json:"engine_left,omitempty"`
	EngineRight           string            `json:"engine_right,omitempty"`
	SharedChallengePrimes int               `json:"shared_challenge_primes,omitempty"`
	Diffs                 []oracle.CertDiff `json:"diffs,omitempty"`
}

// MerkleSiblingJSON describes one sibling hash and side ("left"|"right") along
// an RFC 6962 inclusion proof branch.
type MerkleSiblingJSON struct {
	Hash string `json:"hash"`
	Side string `json:"side"`
}

// MerkleProofJSON is the JSON-serializable RFC 6962 inclusion proof for a streamed chunk.
type MerkleProofJSON struct {
	ChunkIndex  string              `json:"chunk_index"`
	ChunkLen    string              `json:"chunk_len"`
	TotalChunks string              `json:"total_chunks"`
	ChunkBytes  string              `json:"chunk_bytes"`
	LeafSHA256  string              `json:"leaf_sha256"`
	RootSHA256  string              `json:"root_sha256"`
	Siblings    []MerkleSiblingJSON `json:"siblings"`
	Verified    bool                `json:"verified"`
}

// FrameVerifyResult is the JSON-serializable result returned by FrameVerifier.Finish.
type FrameVerifyResult struct {
	OK                       bool             `json:"ok"`
	Status                   string           `json:"status"`
	Error                    string           `json:"error,omitempty"`
	TargetKind               string           `json:"target_kind,omitempty"`
	Sequence                 string           `json:"sequence,omitempty"`
	Items                    int              `json:"items,omitempty"`
	N                        string           `json:"n,omitempty"`
	Bitlen                   string           `json:"bitlen,omitempty"`
	Limbs                    string           `json:"limbs,omitempty"`
	FIBCSHA256               string           `json:"fibc_sha256,omitempty"`
	BoundarySHA256           string           `json:"boundary_sha256,omitempty"`
	Sci                      string           `json:"sci,omitempty"`
	LucasBitlen              string           `json:"lucas_bitlen,omitempty"`
	LucasLimbs               string           `json:"lucas_limbs,omitempty"`
	LUCCSHA256               string           `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256      string           `json:"lucas_boundary_sha256,omitempty"`
	LucasSci                 string           `json:"lucas_sci,omitempty"`
	LucasIdentityOK          *bool            `json:"lucas_identity_ok,omitempty"`
	ChallengePrimesCount     int              `json:"challenge_primes_count,omitempty"`
	MerkleChunkBytes         string           `json:"merkle_chunk_bytes,omitempty"`
	MerkleRootSHA256         string           `json:"merkle_root_sha256,omitempty"`
	LucasMerkleRootSHA256    string           `json:"lucas_merkle_root_sha256,omitempty"`
	MerkleVerified           bool             `json:"merkle_verified,omitempty"`
	MerkleProof              *MerkleProofJSON `json:"merkle_proof,omitempty"`
	MerkleProofOmittedReason string           `json:"merkle_proof_omitted_reason,omitempty"`
	BytesProcessed           string           `json:"bytes_processed,omitempty"`
}

// MerkleInclusionResult is the JSON-serializable result returned by VerifyMerkleInclusionJSON.
type MerkleInclusionResult struct {
	OK         bool   `json:"ok"`
	Verified   bool   `json:"verified"`
	Error      string `json:"error,omitempty"`
	RootSHA256 string `json:"root_sha256,omitempty"`
}

// VerifyCertJSON validates a TitanCert v1, v1.1, or v1.2 JSON document against
// strict size bounds (<= 4096B for v1/v1.1/lucas, <= 6144B for pair),
// DisallowUnknownFields, exact Q128 bitlen, Binet 832-bit top limbs, M1/M2,
// Cassini, Pell identity, challenge prime residues, sci61, and optional Ed25519.
func VerifyCertJSON(jsonStr, pubkeyHex string, requireEd25519 bool) CertVerifyResult {
	if jsonStr == "" {
		return certFailResult("empty certificate JSON")
	}
	if len(jsonStr) > oracle.MaxCertPairJSONBytes {
		return certFailResult(fmt.Sprintf("certificate JSON %d bytes exceeds max %d", len(jsonStr), oracle.MaxCertPairJSONBytes))
	}

	expectedPub, err := decodeOptionalEd25519PubkeyHex(pubkeyHex)
	if err != nil {
		return certFailResult(err.Error())
	}

	cert, err := oracle.VerifyCertJSON([]byte(jsonStr), oracle.VerifyCertOptions{
		ExpectedEd25519Pubkey: expectedPub,
		RequireEd25519:        requireEd25519,
	})
	if err != nil {
		return certFailResult(err.Error())
	}
	if err := verifyCertSciConsistency(cert); err != nil {
		return certFailResult(err.Error())
	}
	return buildCertSuccessResult(cert)
}

func certFailResult(msg string) CertVerifyResult {
	return CertVerifyResult{
		OK:     false,
		Status: statusVerificationFailed,
		Error:  msg,
	}
}

func decodeOptionalEd25519PubkeyHex(pubkeyHex string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(pubkeyHex)
	if trimmed == "" {
		return nil, nil
	}
	raw, err := hex.DecodeString(trimmed)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("expected Ed25519 public key must be 64 hexadecimal characters (32 bytes)")
	}
	return ed25519.PublicKey(raw), nil
}

func verifyCertSciConsistency(cert *oracle.TitanCertificate) error {
	if cert.Sequence != oracle.SequenceLucas {
		derivedSci, err := fibc.FormatScientific61(cert.Bitlen, cert.TopLimbs, cert.Limbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
		if err != nil || derivedSci != cert.Sci {
			return fmt.Errorf("certificate sci %q disagrees with sci61 %q", cert.Sci, derivedSci)
		}
	}
	if cert.CertVersion == oracle.CertVersionV12 {
		derivedLucasSci, err := fibc.FormatScientific61(cert.LucasBitlen, cert.LucasTopLimbs, cert.LucasLimbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
		if err != nil || derivedLucasSci != cert.LucasSci {
			return fmt.Errorf("certificate lucas_sci %q disagrees with sci61 %q", cert.LucasSci, derivedLucasSci)
		}
	}
	return nil
}

func buildCertSuccessResult(cert *oracle.TitanCertificate) CertVerifyResult {
	edPresent := cert.Ed25519Pubkey != "" && cert.Ed25519Sig != ""
	res := CertVerifyResult{
		OK:                    true,
		Status:                oracle.StatusCertConsistentNotE2E,
		CertVersion:           cert.CertVersion,
		Sequence:              oracle.EffectiveSequence(cert),
		Engine:                cert.Engine,
		Regime:                cert.Regime,
		N:                     strconv.FormatUint(cert.N, 10),
		SciPrecision:          cert.SciPrecision,
		ParentCassiniOK:       cert.ParentCassiniOK,
		StepModOK:             cert.StepModOK,
		ChallengePrimesCount:  len(cert.ChallengePrimes),
		CertSHA256:            cert.CertSHA256,
		Ed25519Present:        edPresent,
		Ed25519Verified:       edPresent,
		Ed25519Pubkey:         cert.Ed25519Pubkey,
		MerkleRootSHA256:      cert.MerkleRootSHA256,
		LucasMerkleRootSHA256: cert.LucasMerkleRootSHA256,
		Notice:                certOnlyHonestNotice,
	}
	if cert.MerkleChunkBytes > 0 {
		res.MerkleChunkBytes = strconv.FormatUint(cert.MerkleChunkBytes, 10)
	}
	if cert.Sequence != oracle.SequenceLucas {
		res.Bitlen = strconv.FormatUint(cert.Bitlen, 10)
		res.Limbs = strconv.FormatUint(cert.Limbs, 10)
		res.FIBCSHA256 = cert.FIBCSHA256
		res.BoundarySHA256 = cert.BoundarySHA256
		res.Sci = cert.Sci
	}
	if cert.CertVersion == oracle.CertVersionV12 {
		res.LucasBitlen = strconv.FormatUint(cert.LucasBitlen, 10)
		res.LucasLimbs = strconv.FormatUint(cert.LucasLimbs, 10)
		res.LUCCSHA256 = cert.LUCCSHA256
		res.LucasBoundarySHA256 = cert.LucasBoundarySHA256
		res.LucasSci = cert.LucasSci
		res.LucasIdentityOK = cert.LucasIdentityOK
	}
	return res
}

// CompareCertsJSON independently verifies two TitanCert JSON documents and
// performs cross-engine cryptographic comparison via oracle.CompareCerts.
func CompareCertsJSON(aStr, bStr string) CompareCertsResult {
	certA, err := parseAndVerifySingleCertForCompare("left", aStr)
	if err != nil {
		return CompareCertsResult{OK: false, Status: statusVerificationFailed, Error: err.Error()}
	}
	certB, err := parseAndVerifySingleCertForCompare("right", bStr)
	if err != nil {
		return CompareCertsResult{OK: false, Status: statusVerificationFailed, Error: err.Error()}
	}
	rep, err := oracle.CompareCerts(certA, certB)
	if err != nil {
		return CompareCertsResult{OK: false, Status: statusVerificationFailed, Error: err.Error()}
	}
	status := "CERT_COMPARE_MISMATCH"
	if rep.Match {
		status = "CERT_COMPARE_MATCH"
	}
	out := CompareCertsResult{
		OK:                    rep.Match,
		Match:                 rep.Match,
		Status:                status,
		Sequence:              rep.Sequence,
		N:                     strconv.FormatUint(rep.N, 10),
		EngineLeft:            certA.Engine,
		EngineRight:           certB.Engine,
		SharedChallengePrimes: rep.SharedChallengePrimes,
		Diffs:                 rep.Diffs,
	}
	if rep.Sequence != oracle.SequenceLucas {
		out.Bitlen = strconv.FormatUint(rep.Bitlen, 10)
		out.Limbs = strconv.FormatUint(rep.Limbs, 10)
	}
	if rep.LucasBitlen > 0 {
		out.LucasBitlen = strconv.FormatUint(rep.LucasBitlen, 10)
		out.LucasLimbs = strconv.FormatUint(rep.LucasLimbs, 10)
	}
	return out
}

func parseAndVerifySingleCertForCompare(side, raw string) (*oracle.TitanCertificate, error) {
	if raw == "" {
		return nil, fmt.Errorf("%s certificate JSON is empty", side)
	}
	if len(raw) > oracle.MaxCertPairJSONBytes {
		return nil, fmt.Errorf("%s certificate JSON %d bytes exceeds max %d", side, len(raw), oracle.MaxCertPairJSONBytes)
	}
	cert, err := oracle.VerifyCertJSON([]byte(raw), oracle.VerifyCertOptions{})
	if err != nil {
		return nil, fmt.Errorf("%s certificate invalid: %w", side, err)
	}
	if err := verifyCertSciConsistency(cert); err != nil {
		return nil, fmt.Errorf("%s certificate invalid: %w", side, err)
	}
	return cert, nil
}

// VerifyMerkleInclusionJSON verifies a standalone RFC 6962 inclusion proof JSON
// against chunkData and expectedRootHex using fibc.VerifyMerkleInclusion.
func VerifyMerkleInclusionJSON(chunkData []byte, proofJSON, expectedRootHex string) MerkleInclusionResult {
	expectedRoot, err := decodeHex32(expectedRootHex)
	if err != nil {
		return MerkleInclusionResult{OK: false, Error: "invalid expected root: " + err.Error()}
	}
	var pj MerkleProofJSON
	dec := json.NewDecoder(strings.NewReader(proofJSON))
	dec.DisallowUnknownFields()
	if dErr := dec.Decode(&pj); dErr != nil {
		return MerkleInclusionResult{OK: false, Error: "decode merkle proof JSON: " + dErr.Error()}
	}
	proof, err := parseMerkleProofJSON(&pj)
	if err != nil {
		return MerkleInclusionResult{OK: false, Error: err.Error()}
	}
	if err := fibc.VerifyMerkleInclusion(chunkData, proof, expectedRoot); err != nil {
		return MerkleInclusionResult{OK: false, Error: err.Error()}
	}
	return MerkleInclusionResult{
		OK:         true,
		Verified:   true,
		RootSHA256: hex.EncodeToString(expectedRoot[:]),
	}
}

func parseMerkleProofJSON(pj *MerkleProofJSON) (fibc.MerkleProof, error) {
	chunkIdx, err := strconv.ParseUint(pj.ChunkIndex, 10, 64)
	if err != nil {
		return fibc.MerkleProof{}, fmt.Errorf("invalid chunk_index: %w", err)
	}
	chunkLen, err := strconv.ParseUint(pj.ChunkLen, 10, 64)
	if err != nil {
		return fibc.MerkleProof{}, fmt.Errorf("invalid chunk_len: %w", err)
	}
	totalChunks, err := strconv.ParseUint(pj.TotalChunks, 10, 64)
	if err != nil {
		return fibc.MerkleProof{}, fmt.Errorf("invalid total_chunks: %w", err)
	}
	chunkBytes, err := strconv.ParseUint(pj.ChunkBytes, 10, 64)
	if err != nil {
		return fibc.MerkleProof{}, fmt.Errorf("invalid chunk_bytes: %w", err)
	}
	leafHash, err := decodeHex32(pj.LeafSHA256)
	if err != nil {
		return fibc.MerkleProof{}, fmt.Errorf("invalid leaf_sha256: %w", err)
	}
	sibs := make([][32]byte, len(pj.Siblings))
	sides := make([]string, len(pj.Siblings))
	for i, s := range pj.Siblings {
		h, hErr := decodeHex32(s.Hash)
		if hErr != nil {
			return fibc.MerkleProof{}, fmt.Errorf("invalid sibling[%d] hash: %w", i, hErr)
		}
		sibs[i] = h
		sides[i] = s.Side
	}
	return fibc.MerkleProof{
		ChunkIndex:   chunkIdx,
		ChunkLen:     chunkLen,
		TotalChunks:  totalChunks,
		ChunkBytes:   chunkBytes,
		LeafHash:     leafHash,
		Siblings:     sibs,
		SiblingSides: sides,
	}, nil
}

func decodeHex32(raw string) ([32]byte, error) {
	var out [32]byte
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if len(trimmed) != 64 {
		return out, errors.New("must be 64 hexadecimal characters")
	}
	b, err := hex.DecodeString(trimmed)
	if err != nil || len(b) != 32 {
		return out, errors.New("invalid hexadecimal encoding")
	}
	copy(out[:], b)
	return out, nil
}

type frameParsePhase int

const (
	phaseHeader frameParsePhase = iota
	phaseBody
)

type streamPrimeState struct {
	prime       uint64
	p2          uint64
	nInv        uint64
	r1          uint64
	r2          uint64
	acc         uint64
	basePowMont uint64
}

type completedFrame struct {
	isLucas        bool
	n              uint64
	bitlen         uint64
	limbs          uint64
	sha256Hex      string
	boundarySHA256 string
	lowLimbs       []uint64
	topLimbs       []uint64
	residues       []uint64
}

// FrameVerifier verifies streamed FIBC v1, LUCC v1, or mixed pair frames in O(1) RAM
// across arbitrary PushChunk calls (e.g. 16 MiB browser File.slice() blocks).
type FrameVerifier struct {
	expectedKind     string
	merkleChunkBytes uint64
	expectedRootHex  string
	merkleBuilder    *fibc.MerkleBuilder

	primes      []uint64
	primeStates []streamPrimeState

	phase          frameParsePhase
	hdrBuf         [fibc.HeaderSize]byte
	hdrLen         int
	curIsLucas     bool
	curHdr         fibc.Header
	curHash        hash.Hash
	limbsRead      uint64
	limbBuf        [8]byte
	limbBufLen     int
	lowLimbs       []uint64
	topRing        [fibc.BoundaryLimbWindow]uint64
	topRingPos     int
	topRingCount   int
	bytesProcessed int64

	fibCount   int
	lucasCount int
	frames     []completedFrame
	finished   bool
	failedErr  error
}

// NewFrameVerifier creates a streaming verifier for FIBC v1 / LUCC v1 / pair files.
// expectedKind may be "", "auto", "fibc", "lucc", or "pair".
// If merkleChunkBytes > 0 (or expectedRootHex != ""), RFC 6962 Merkle hashing is enabled.
func NewFrameVerifier(expectedKind string, merkleChunkBytes uint64, expectedRootHex string) (*FrameVerifier, error) {
	kind := strings.ToLower(strings.TrimSpace(expectedKind))
	if kind == "" {
		kind = "auto"
	}
	switch kind {
	case "auto", "fibc", "lucc", "pair":
	default:
		return nil, fmt.Errorf("unsupported expected kind %q (allowed: auto, fibc, lucc, pair)", expectedKind)
	}

	normRoot := strings.ToLower(strings.TrimSpace(expectedRootHex))
	if normRoot != "" {
		if _, err := decodeHex32(normRoot); err != nil {
			return nil, fmt.Errorf("invalid expected merkle root: %w", err)
		}
		if merkleChunkBytes == 0 {
			merkleChunkBytes = fibc.DefaultMerkleChunkBytes
		}
	}

	var mb *fibc.MerkleBuilder
	if merkleChunkBytes > 0 {
		var err error
		mb, err = fibc.NewMerkleBuilder(merkleChunkBytes)
		if err != nil {
			return nil, err
		}
		mb.EnableProofTracking(maxTrackedMerkleLeaves)
	}

	primes, err := oracle.DrawChallengePrimes(oracle.MaxChallengePrimes)
	if err != nil {
		return nil, fmt.Errorf("draw challenge primes: %w", err)
	}
	states := make([]streamPrimeState, len(primes))
	for i, p := range primes {
		_, r1 := bits.Div64(1, 0, p)
		r2 := mulMod64(r1, r1, p)
		states[i] = streamPrimeState{
			prime:       p,
			p2:          p << 1,
			nInv:        montNegInv64(p),
			r1:          r1,
			r2:          r2,
			basePowMont: r1,
		}
	}

	return &FrameVerifier{
		expectedKind:     kind,
		merkleChunkBytes: merkleChunkBytes,
		expectedRootHex:  normRoot,
		merkleBuilder:    mb,
		primes:           primes,
		primeStates:      states,
		phase:            phaseHeader,
	}, nil
}

// PushChunk ingests the next sequential chunk of the streamed binary file in O(1) RAM.
func (v *FrameVerifier) PushChunk(chunk []byte) error {
	if v.finished {
		return errors.New("frame verifier already finished")
	}
	if v.failedErr != nil {
		return v.failedErr
	}
	if len(chunk) == 0 {
		return nil
	}
	v.bytesProcessed += int64(len(chunk))
	if v.merkleBuilder != nil {
		if _, err := v.merkleBuilder.Write(chunk); err != nil {
			v.failedErr = err
			return err
		}
	}

	data := chunk
	for len(data) > 0 {
		var err error
		if v.phase == phaseHeader {
			data, err = v.consumeHeaderBytes(data)
		} else {
			data, err = v.consumeBodyBytes(data)
		}
		if err != nil {
			v.failedErr = err
			return err
		}
	}
	return nil
}

func (v *FrameVerifier) consumeHeaderBytes(data []byte) ([]byte, error) {
	need := fibc.HeaderSize - v.hdrLen
	take := min(len(data), need)
	copy(v.hdrBuf[v.hdrLen:], data[:take])
	v.hdrLen += take
	rest := data[take:]
	if v.hdrLen < fibc.HeaderSize {
		return rest, nil
	}
	if err := v.startFrameFromHeader(); err != nil {
		return nil, err
	}
	return rest, nil
}

func (v *FrameVerifier) startFrameFromHeader() error {
	magic := string(v.hdrBuf[0:4])
	var (
		hdr     fibc.Header
		isLucas bool
		err     error
	)
	switch magic {
	case fibc.Magic:
		if v.expectedKind == "lucc" {
			return errors.New("expected LUCC frame, got FIBC magic")
		}
		hdr, err = fibc.DecodeHeader(v.hdrBuf[:])
	case fibc.LucasMagic:
		if v.expectedKind == "fibc" {
			return errors.New("expected FIBC frame, got LUCC magic")
		}
		isLucas = true
		hdr, err = fibc.DecodeLucasHeader(v.hdrBuf[:])
	default:
		return fmt.Errorf("invalid frame magic %q (expected FIBC or LUCC)", magic)
	}
	if err != nil {
		return err
	}

	v.curIsLucas = isLucas
	v.curHdr = hdr
	v.curHash = sha256.New()
	_, _ = v.curHash.Write(v.hdrBuf[:])
	v.limbsRead = 0
	v.limbBufLen = 0
	v.lowLimbs = make([]uint64, 0, min(hdr.Limbs, fibc.BoundaryLimbWindow))
	v.topRingPos = 0
	v.topRingCount = 0
	for i := range v.primeStates {
		v.primeStates[i].acc = 0
		v.primeStates[i].basePowMont = v.primeStates[i].r1
	}

	if hdr.Limbs == 0 {
		return v.finalizeCurrentFrame()
	}
	v.phase = phaseBody
	return nil
}

func (v *FrameVerifier) consumeBodyBytes(data []byte) ([]byte, error) {
	remLimbs := v.curHdr.Limbs - v.limbsRead
	for len(data) > 0 && remLimbs > 0 {
		if v.limbBufLen > 0 || len(data) < 8 {
			need := 8 - v.limbBufLen
			take := min(len(data), need)
			copy(v.limbBuf[v.limbBufLen:], data[:take])
			_, _ = v.curHash.Write(data[:take])
			v.limbBufLen += take
			data = data[take:]
			if v.limbBufLen == 8 {
				v.ingestLimb(binary.LittleEndian.Uint64(v.limbBuf[:]))
				v.limbBufLen = 0
				remLimbs--
			}
			continue
		}

		// Fast path: consume aligned 8-byte limbs directly from chunk slice.
		availLimbs := len(data) / 8
		consumed := 0
		for i := 0; i < availLimbs && remLimbs > 0; i++ {
			off := i * 8
			v.ingestLimb(binary.LittleEndian.Uint64(data[off : off+8]))
			remLimbs--
			consumed += 8
		}
		_, _ = v.curHash.Write(data[:consumed])
		data = data[consumed:]
	}

	if remLimbs == 0 {
		if err := v.finalizeCurrentFrame(); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (v *FrameVerifier) ingestLimb(w uint64) {
	if v.limbsRead < fibc.BoundaryLimbWindow {
		v.lowLimbs = append(v.lowLimbs, w)
	}
	v.topRing[v.topRingPos] = w
	v.topRingPos = (v.topRingPos + 1) % fibc.BoundaryLimbWindow
	if v.topRingCount < fibc.BoundaryLimbWindow {
		v.topRingCount++
	}
	for i := range v.primeStates {
		st := &v.primeStates[i]
		wr := w
		if wr >= st.p2 {
			wr -= st.p2
		}
		if wr >= st.prime {
			wr -= st.prime
		}
		// montMul63(wr, 2^(64k)*R mod p) = wr * 2^(64k) mod p with zero DIVQ.
		term := montMul63(wr, st.basePowMont, st.prime, st.nInv)
		st.acc += term
		if st.acc >= st.prime {
			st.acc -= st.prime
		}
		st.basePowMont = montMul63(st.basePowMont, st.r2, st.prime, st.nInv)
	}
	v.limbsRead++
}

func (v *FrameVerifier) extractTopLimbs() []uint64 {
	if v.topRingCount == 0 {
		return []uint64{}
	}
	out := make([]uint64, v.topRingCount)
	start := (v.topRingPos - v.topRingCount + fibc.BoundaryLimbWindow) % fibc.BoundaryLimbWindow
	for i := range v.topRingCount {
		out[i] = v.topRing[(start+i)%fibc.BoundaryLimbWindow]
	}
	return out
}

func (v *FrameVerifier) finalizeCurrentFrame() error {
	topLimbs := v.extractTopLimbs()
	if v.curHdr.Limbs > 0 {
		expectedTopBits := v.curHdr.Bitlen - 64*(v.curHdr.Limbs-1)
		topBitLen := bits.Len64(topLimbs[len(topLimbs)-1])
		if topBitLen <= 0 || uint64(topBitLen) != expectedTopBits {
			return errors.New("frame top limb bit length mismatch")
		}
	}

	var sum [sha256.Size]byte
	shaHex := hex.EncodeToString(v.curHash.Sum(sum[:0]))
	var boundHex string
	if v.curIsLucas {
		boundHex = fibc.LucasBoundarySHA256(v.curHdr.N, v.curHdr.Bitlen, v.curHdr.Limbs, v.lowLimbs, topLimbs)
		v.lucasCount++
	} else {
		boundHex = fibc.BoundarySHA256(v.curHdr.N, v.curHdr.Bitlen, v.curHdr.Limbs, v.lowLimbs, topLimbs)
		v.fibCount++
	}

	res := make([]uint64, len(v.primeStates))
	for i := range v.primeStates {
		res[i] = v.primeStates[i].acc
	}
	v.frames = append(v.frames, completedFrame{
		isLucas:        v.curIsLucas,
		n:              v.curHdr.N,
		bitlen:         v.curHdr.Bitlen,
		limbs:          v.curHdr.Limbs,
		sha256Hex:      shaHex,
		boundarySHA256: boundHex,
		lowLimbs:       v.lowLimbs,
		topLimbs:       topLimbs,
		residues:       res,
	})

	v.phase = phaseHeader
	v.hdrLen = 0
	return nil
}

// Finish completes streaming verification, checks all mathematical oracles
// (ExactBitlen/ExactBitlenLucas, low limbs mod 2^(64w), Binet 832-bit top limbs,
// challengePrimes fresh 63-bit primes, Pell identity) and finalizes Merkle proof.
func (v *FrameVerifier) Finish(challengePrimes int) FrameVerifyResult {
	v.finished = true
	if v.failedErr != nil {
		return frameFailResult(v.failedErr.Error(), v.bytesProcessed)
	}
	if challengePrimes == 0 {
		challengePrimes = oracle.DefaultChallengePrimes
	}
	if challengePrimes < oracle.MinChallengePrimes || challengePrimes > oracle.MaxChallengePrimes {
		return frameFailResult(fmt.Sprintf("challenge_primes %d outside [%d, %d]", challengePrimes, oracle.MinChallengePrimes, oracle.MaxChallengePrimes), v.bytesProcessed)
	}
	if len(v.frames) == 0 {
		return frameFailResult("empty binary stream", v.bytesProcessed)
	}
	if v.phase != phaseHeader || v.hdrLen != 0 || v.limbBufLen != 0 {
		return frameFailResult("truncated binary frame at EOF", v.bytesProcessed)
	}
	if err := v.validateExpectedKindCounts(); err != nil {
		return frameFailResult(err.Error(), v.bytesProcessed)
	}

	primes := v.primes[:challengePrimes]
	lastFib, lastFibSci, lastLuc, lastLucSci, err := v.verifyAllCompletedFrames(primes)
	if err != nil {
		return frameFailResult(err.Error(), v.bytesProcessed)
	}

	merkleRoot, merkleVerified, merkleProof, merkleProofOmittedReason, err := v.finalizeMerkle()
	if err != nil {
		return frameFailResult(err.Error(), v.bytesProcessed)
	}
	return v.buildSuccessFrameResult(lastFib, lastFibSci, lastLuc, lastLucSci, challengePrimes, merkleRoot, merkleVerified, merkleProof, merkleProofOmittedReason)
}

func frameFailResult(msg string, bytesProcessed int64) FrameVerifyResult {
	return FrameVerifyResult{
		OK:             false,
		Status:         statusVerificationFailed,
		Error:          msg,
		BytesProcessed: strconv.FormatInt(bytesProcessed, 10),
	}
}

func (v *FrameVerifier) validateExpectedKindCounts() error {
	switch v.expectedKind {
	case "fibc":
		if v.fibCount == 0 || v.lucasCount > 0 {
			return errors.New("expected FIBC stream only")
		}
	case "lucc":
		if v.lucasCount == 0 || v.fibCount > 0 {
			return errors.New("expected LUCC stream only")
		}
	case "pair":
		if v.fibCount == 0 || v.lucasCount == 0 {
			return errors.New("pair mode requires both FIBC and LUCC frames")
		}
	}
	return nil
}

func (v *FrameVerifier) verifyAllCompletedFrames(primes []uint64) (
	lastFib *completedFrame, lastFibSci string,
	lastLuc *completedFrame, lastLucSci string,
	err error,
) {
	var prevFib *completedFrame
	for i := range v.frames {
		fr := &v.frames[i]
		if !fr.isLucas {
			if mErr := verifyCompletedFibMath(fr, primes); mErr != nil {
				return nil, "", nil, "", mErr
			}
			sci, sErr := fibc.FormatScientific61(fr.bitlen, fr.topLimbs, fr.limbs <= fibc.BoundaryLimbWindow, defaultFrameSciPrecision)
			if sErr != nil {
				return nil, "", nil, "", fmt.Errorf("format sci61: %w", sErr)
			}
			lastFib = fr
			lastFibSci = sci
			prevFib = fr
			continue
		}

		if mErr := verifyCompletedLucasMath(fr, prevFib, primes); mErr != nil {
			return nil, "", nil, "", mErr
		}
		sci, sErr := fibc.FormatScientific61(fr.bitlen, fr.topLimbs, fr.limbs <= fibc.BoundaryLimbWindow, defaultFrameSciPrecision)
		if sErr != nil {
			return nil, "", nil, "", fmt.Errorf("format lucas sci61: %w", sErr)
		}
		lastLuc = fr
		lastLucSci = sci
		prevFib = nil
	}
	if v.expectedKind == "pair" && (lastFib == nil || lastLuc == nil || lastFib.n != lastLuc.n) {
		return nil, "", nil, "", errors.New("pair stream FIBC and LUCC indices do not match")
	}
	return lastFib, lastFibSci, lastLuc, lastLucSci, nil
}

func verifyCompletedFibMath(fr *completedFrame, primes []uint64) error {
	if fr.n > oracle.MaxSupportedIndex {
		return fmt.Errorf("index %d exceeds max %d", fr.n, oracle.MaxSupportedIndex)
	}
	wantBitlen := oracle.ExactBitlen(fr.n)
	if fr.bitlen != wantBitlen {
		return fmt.Errorf("bitlen %d != exact %d for F(%d)", fr.bitlen, wantBitlen, fr.n)
	}
	if len(fr.lowLimbs) > 0 {
		wantLow := oracle.FastDoublingMod2Pow64W(fr.n, len(fr.lowLimbs))
		if !slices.Equal(fr.lowLimbs, wantLow) {
			return fmt.Errorf("low_limbs mismatch for F(%d)", fr.n)
		}
	}
	if err := oracle.VerifyTopLimbsBinet(fr.n, fr.bitlen, fr.topLimbs); err != nil {
		return err
	}
	for i, p := range primes {
		want, _ := oracle.FastDoublingModUint64(fr.n, p)
		if fr.residues[i] != want {
			return fmt.Errorf("modular residue mismatch at prime %d for F(%d)", i, fr.n)
		}
	}
	return nil
}

func verifyCompletedLucasMath(fr, pairedFib *completedFrame, primes []uint64) error {
	if fr.n > oracle.MaxSupportedIndex {
		return fmt.Errorf("index %d exceeds max %d", fr.n, oracle.MaxSupportedIndex)
	}
	wantBitlen := oracle.ExactBitlenLucas(fr.n)
	if fr.bitlen != wantBitlen {
		return fmt.Errorf("lucas bitlen %d != exact %d for L(%d)", fr.bitlen, wantBitlen, fr.n)
	}
	if len(fr.lowLimbs) > 0 {
		wantLow := oracle.FastDoublingLucasMod2Pow64W(fr.n, len(fr.lowLimbs))
		if !slices.Equal(fr.lowLimbs, wantLow) {
			return fmt.Errorf("lucas low_limbs mismatch for L(%d)", fr.n)
		}
	}
	if err := oracle.VerifyLucasTopLimbsBinet(fr.n, fr.bitlen, fr.topLimbs); err != nil {
		return err
	}
	for i, p := range primes {
		wantL := oracle.FastDoublingLucasModUint64(fr.n, p)
		if fr.residues[i] != wantL {
			return fmt.Errorf("lucas modular residue mismatch at prime %d for L(%d)", i, fr.n)
		}
		fnMod, _ := oracle.FastDoublingModUint64(fr.n, p)
		if pairedFib != nil && pairedFib.n == fr.n && i < len(pairedFib.residues) {
			fnMod = pairedFib.residues[i]
		}
		if !oracle.CheckPellIdentityMod(fr.n, fnMod, fr.residues[i], p) {
			return fmt.Errorf("pell identity mismatch at prime %d for L(%d)", i, fr.n)
		}
	}
	return nil
}

func (v *FrameVerifier) finalizeMerkle() (rootHex string, verified bool, proofJSON *MerkleProofJSON, proofOmittedReason string, err error) {
	if v.merkleBuilder == nil {
		return "", false, nil, "", nil
	}
	rootArr, totalChunks, sumErr := v.merkleBuilder.Sum()
	if sumErr != nil {
		return "", false, nil, "", sumErr
	}
	rootHex = hex.EncodeToString(rootArr[:])
	if v.expectedRootHex != "" {
		if subtle.ConstantTimeCompare([]byte(rootHex), []byte(v.expectedRootHex)) != 1 {
			return "", false, nil, "", fmt.Errorf("merkle_root_sha256 mismatch (got %s, want %s)", rootHex, v.expectedRootHex)
		}
		verified = true
	}
	if proof, proofRoot, pErr := v.merkleBuilder.BuildProof(0); pErr == nil && proofRoot == rootArr {
		siblings := make([]MerkleSiblingJSON, len(proof.Siblings))
		for i := range proof.Siblings {
			side := ""
			if i < len(proof.SiblingSides) {
				side = proof.SiblingSides[i]
			}
			siblings[i] = MerkleSiblingJSON{
				Hash: hex.EncodeToString(proof.Siblings[i][:]),
				Side: side,
			}
		}
		proofJSON = &MerkleProofJSON{
			ChunkIndex:  strconv.FormatUint(proof.ChunkIndex, 10),
			ChunkLen:    strconv.FormatUint(proof.ChunkLen, 10),
			TotalChunks: strconv.FormatUint(proof.TotalChunks, 10),
			ChunkBytes:  strconv.FormatUint(proof.ChunkBytes, 10),
			LeafSHA256:  hex.EncodeToString(proof.LeafHash[:]),
			RootSHA256:  rootHex,
			Siblings:    siblings,
			Verified:    true,
		}
	} else {
		proofOmittedReason = fmt.Sprintf(
			"RFC 6962 inclusion proof omitted (%d chunks exceeded %d tracked-leaf cap); Merkle root still verified in O(1) RAM",
			totalChunks,
			maxTrackedMerkleLeaves,
		)
	}
	return rootHex, verified, proofJSON, proofOmittedReason, nil
}

func (v *FrameVerifier) buildSuccessFrameResult(
	lastFib *completedFrame, lastFibSci string,
	lastLuc *completedFrame, lastLucSci string,
	challengePrimes int,
	merkleRoot string,
	merkleVerified bool,
	merkleProof *MerkleProofJSON,
	merkleProofOmittedReason string,
) FrameVerifyResult {
	res := FrameVerifyResult{
		OK:                       true,
		Status:                   oracle.StatusVerifiedEndToEnd,
		Items:                    len(v.frames),
		ChallengePrimesCount:     challengePrimes,
		MerkleVerified:           merkleVerified,
		MerkleProof:              merkleProof,
		MerkleProofOmittedReason: merkleProofOmittedReason,
		BytesProcessed:           strconv.FormatInt(v.bytesProcessed, 10),
	}
	if v.merkleChunkBytes > 0 {
		res.MerkleChunkBytes = strconv.FormatUint(v.merkleChunkBytes, 10)
	}
	switch {
	case v.fibCount > 0 && v.lucasCount == 0:
		res.TargetKind = "fibc"
		res.Sequence = oracle.SequenceFib
		res.N = strconv.FormatUint(lastFib.n, 10)
		res.Bitlen = strconv.FormatUint(lastFib.bitlen, 10)
		res.Limbs = strconv.FormatUint(lastFib.limbs, 10)
		res.FIBCSHA256 = lastFib.sha256Hex
		res.BoundarySHA256 = lastFib.boundarySHA256
		res.Sci = lastFibSci
		res.MerkleRootSHA256 = merkleRoot
	case v.fibCount == 0 && v.lucasCount > 0:
		idOK := true
		res.TargetKind = "lucc"
		res.Sequence = oracle.SequenceLucas
		res.N = strconv.FormatUint(lastLuc.n, 10)
		res.LucasBitlen = strconv.FormatUint(lastLuc.bitlen, 10)
		res.LucasLimbs = strconv.FormatUint(lastLuc.limbs, 10)
		res.LUCCSHA256 = lastLuc.sha256Hex
		res.LucasBoundarySHA256 = lastLuc.boundarySHA256
		res.LucasSci = lastLucSci
		res.LucasMerkleRootSHA256 = merkleRoot
		res.LucasIdentityOK = &idOK
	default:
		idOK := true
		res.TargetKind = "pair"
		res.Sequence = oracle.SequencePair
		res.N = strconv.FormatUint(lastLuc.n, 10)
		res.Bitlen = strconv.FormatUint(lastFib.bitlen, 10)
		res.Limbs = strconv.FormatUint(lastFib.limbs, 10)
		res.FIBCSHA256 = lastFib.sha256Hex
		res.BoundarySHA256 = lastFib.boundarySHA256
		res.Sci = lastFibSci
		res.LucasBitlen = strconv.FormatUint(lastLuc.bitlen, 10)
		res.LucasLimbs = strconv.FormatUint(lastLuc.limbs, 10)
		res.LUCCSHA256 = lastLuc.sha256Hex
		res.LucasBoundarySHA256 = lastLuc.boundarySHA256
		res.LucasSci = lastLucSci
		res.MerkleRootSHA256 = merkleRoot
		res.LucasIdentityOK = &idOK
	}
	return res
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

func mulMod64(a, b, mod uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, mod)
	return rem
}

func marshalResultJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return `{"ok":false,"status":"VERIFICATION_FAILED","error":"marshal result failed"}`
	}
	return string(raw)
}

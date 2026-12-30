package cert

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"strconv"
	"strings"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

const (
	// VersionV1 is the TitanCert v1 schema version identifier.
	VersionV1 = "titancert-v1"
	// VersionV11 is the TitanCert v1.1 schema version identifier.
	VersionV11 = "titancert-v1.1"
	// VersionV12 is the TitanCert v1.2 schema version identifier (Lucas / pair).
	VersionV12 = "titancert-v1.2"

	// DomainV1 is the SHA-256 domain separation prefix for TitanCert v1.
	DomainV1 = "FIBTITAN-CERT-V1"
	// DomainV11 is the SHA-256 domain separation prefix for TitanCert v1.1.
	DomainV11 = "FIBTITAN-CERT-V1.1"
	// DomainV12 is the SHA-256 domain separation prefix for TitanCert v1.2.
	DomainV12 = "FIBTITAN-CERT-V1.2"

	// ProtocolVersion is the normative FibTitan control protocol version.
	ProtocolVersion = 4
	// MaxJSONBytes is the normative upper bound (4 KiB) for serialized TitanCert JSON (v1, v1.1, v1.2 lucas).
	MaxJSONBytes = 4096
	// MaxPairJSONBytes is the normative upper bound (6 KiB) for serialized TitanCert v1.2 JSON in pair mode.
	MaxPairJSONBytes = 6144
	// MaxFileBytes is the bounded reader limit (64 KiB) for loading certificate files.
	MaxFileBytes = 64 * 1024

	// SequenceFib selects Fibonacci numbers F(N).
	SequenceFib = "fib"
	// SequenceLucas selects Lucas numbers L(N).
	SequenceLucas = "lucas"
	// SequencePair selects both F(N) and L(N).
	SequencePair = "pair"
)

// TitanCertificate holds the TitanCert v1 / v1.1 / v1.2 cryptographic execution
// integrity attestation, wire-identical to CPU/internal/oracle.TitanCertificate.
type TitanCertificate struct {
	CertVersion           string   `json:"cert_version"`
	ProtocolVersion       int      `json:"protocol_version"`
	Engine                string   `json:"engine"`
	Regime                string   `json:"regime"`
	N                     uint64   `json:"n"`
	Bitlen                uint64   `json:"bitlen"`
	Limbs                 uint64   `json:"limbs"`
	FIBCSHA256            string   `json:"fibc_sha256"`
	BoundarySHA256        string   `json:"boundary_sha256"`
	LowLimbs              []uint64 `json:"low_limbs"`
	TopLimbs              []uint64 `json:"top_limbs"`
	Sci                   string   `json:"sci"`
	SciPrecision          int      `json:"sci_precision"`
	ParentCassiniOK       bool     `json:"parent_cassini_ok"`
	StepModOK             bool     `json:"step_mod_ok"`
	ChallengePrimes       []uint64 `json:"challenge_primes"`
	Residues              []uint64 `json:"residues"`
	PeakDiskBytes         *uint64  `json:"peak_disk_bytes,omitempty"`
	RAMPeakBytes          *uint64  `json:"ram_peak_bytes,omitempty"`
	ElapsedMS             *uint64  `json:"elapsed_ms,omitempty"`
	LocalCUCost           *uint64  `json:"local_cu_cost,omitempty"`
	MerkleChunkBytes      uint64   `json:"merkle_chunk_bytes,omitempty"`
	MerkleRootSHA256      string   `json:"merkle_root_sha256,omitempty"`
	CertSHA256            string   `json:"cert_sha256"`
	Ed25519Pubkey         string   `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig            string   `json:"ed25519_sig,omitempty"`
	Sequence              string   `json:"sequence,omitempty"`
	LucasBitlen           uint64   `json:"lucas_bitlen,omitempty"`
	LucasLimbs            uint64   `json:"lucas_limbs,omitempty"`
	LUCCSHA256            string   `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string   `json:"lucas_boundary_sha256,omitempty"`
	LucasLowLimbs         []uint64 `json:"lucas_low_limbs,omitempty"`
	LucasTopLimbs         []uint64 `json:"lucas_top_limbs,omitempty"`
	LucasSci              string   `json:"lucas_sci,omitempty"`
	LucasResidues         []uint64 `json:"lucas_residues,omitempty"`
	LucasMerkleRootSHA256 string   `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool    `json:"lucas_identity_ok,omitempty"`
}

// EffectiveSequence normalizes a certificate's sequence field: empty (v1/v1.1)
// maps to SequenceFib.
func EffectiveSequence(c *TitanCertificate) string {
	if c == nil || c.Sequence == "" {
		return SequenceFib
	}
	return c.Sequence
}

type lucasWire struct {
	CertVersion           string   `json:"cert_version"`
	ProtocolVersion       int      `json:"protocol_version"`
	Engine                string   `json:"engine"`
	Regime                string   `json:"regime"`
	N                     uint64   `json:"n"`
	SciPrecision          int      `json:"sci_precision"`
	ParentCassiniOK       bool     `json:"parent_cassini_ok"`
	StepModOK             bool     `json:"step_mod_ok"`
	ChallengePrimes       []uint64 `json:"challenge_primes"`
	PeakDiskBytes         *uint64  `json:"peak_disk_bytes,omitempty"`
	RAMPeakBytes          *uint64  `json:"ram_peak_bytes,omitempty"`
	ElapsedMS             *uint64  `json:"elapsed_ms,omitempty"`
	LocalCUCost           *uint64  `json:"local_cu_cost,omitempty"`
	MerkleChunkBytes      uint64   `json:"merkle_chunk_bytes,omitempty"`
	CertSHA256            string   `json:"cert_sha256"`
	Ed25519Pubkey         string   `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig            string   `json:"ed25519_sig,omitempty"`
	Sequence              string   `json:"sequence"`
	LucasBitlen           uint64   `json:"lucas_bitlen"`
	LucasLimbs            uint64   `json:"lucas_limbs"`
	LUCCSHA256            string   `json:"lucc_sha256"`
	LucasBoundarySHA256   string   `json:"lucas_boundary_sha256"`
	LucasLowLimbs         []uint64 `json:"lucas_low_limbs"`
	LucasTopLimbs         []uint64 `json:"lucas_top_limbs"`
	LucasSci              string   `json:"lucas_sci"`
	LucasResidues         []uint64 `json:"lucas_residues"`
	LucasMerkleRootSHA256 string   `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool    `json:"lucas_identity_ok"`
}

type fullWire TitanCertificate

// MarshalJSON enforces strict key separation between Fibonacci and Lucas fields:
// v1/v1.1/pair always serialize bitlen and limbs (preserving 0 for F(0)), while
// v1.2 sequence=="lucas" never emits Fibonacci keys.
func (c TitanCertificate) MarshalJSON() ([]byte, error) {
	if c.CertVersion == VersionV12 && c.Sequence == SequenceLucas {
		return json.Marshal(lucasWire{
			CertVersion:           c.CertVersion,
			ProtocolVersion:       c.ProtocolVersion,
			Engine:                c.Engine,
			Regime:                c.Regime,
			N:                     c.N,
			SciPrecision:          c.SciPrecision,
			ParentCassiniOK:       c.ParentCassiniOK,
			StepModOK:             c.StepModOK,
			ChallengePrimes:       c.ChallengePrimes,
			PeakDiskBytes:         c.PeakDiskBytes,
			RAMPeakBytes:          c.RAMPeakBytes,
			ElapsedMS:             c.ElapsedMS,
			LocalCUCost:           c.LocalCUCost,
			MerkleChunkBytes:      c.MerkleChunkBytes,
			CertSHA256:            c.CertSHA256,
			Ed25519Pubkey:         c.Ed25519Pubkey,
			Ed25519Sig:            c.Ed25519Sig,
			Sequence:              c.Sequence,
			LucasBitlen:           c.LucasBitlen,
			LucasLimbs:            c.LucasLimbs,
			LUCCSHA256:            c.LUCCSHA256,
			LucasBoundarySHA256:   c.LucasBoundarySHA256,
			LucasLowLimbs:         c.LucasLowLimbs,
			LucasTopLimbs:         c.LucasTopLimbs,
			LucasSci:              c.LucasSci,
			LucasResidues:         c.LucasResidues,
			LucasMerkleRootSHA256: c.LucasMerkleRootSHA256,
			LucasIdentityOK:       c.LucasIdentityOK,
		})
	}
	return json.Marshal(fullWire(c))
}

// EncodeJSON serializes c into compact JSON while enforcing MaxJSONBytes
// (4096 B for v1, v1.1, and v1.2 lucas) or MaxPairJSONBytes (6144 B for v1.2 pair).
func EncodeJSON(c *TitanCertificate) ([]byte, error) {
	if c == nil {
		return nil, errors.New("cert: nil certificate")
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	maxBytes := MaxJSONBytes
	if c.CertVersion == VersionV12 && c.Sequence == SequencePair {
		maxBytes = MaxPairJSONBytes
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("cert: serialized certificate %d bytes exceeds %d", len(raw), maxBytes)
	}
	return raw, nil
}

// DecodeJSON decodes a TitanCertificate JSON payload strictly
// (disallowing unknown fields, forbidden version/sequence keys, and trailing JSON tokens).
func DecodeJSON(raw []byte) (*TitanCertificate, error) {
	if len(raw) > MaxFileBytes {
		return nil, fmt.Errorf("cert: certificate payload %d bytes exceeds %d", len(raw), MaxFileBytes)
	}
	var c TitanCertificate
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("cert: decode certificate JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("cert: unexpected trailing data after certificate JSON")
	}
	if err := validateRawJSONKeys(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

var (
	fibOnlyJSONKeys = []string{
		"bitlen", "limbs", "fibc_sha256", "boundary_sha256",
		"low_limbs", "top_limbs", "sci", "residues", "merkle_root_sha256",
	}
	v12OnlyJSONKeys = []string{
		"sequence", "lucas_bitlen", "lucas_limbs", "lucc_sha256",
		"lucas_boundary_sha256", "lucas_low_limbs", "lucas_top_limbs",
		"lucas_sci", "lucas_residues", "lucas_merkle_root_sha256", "lucas_identity_ok",
	}
)

func validateRawJSONKeys(raw []byte, c *TitanCertificate) error {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return fmt.Errorf("cert: inspect certificate JSON keys: %w", err)
	}
	if rawMap == nil {
		return errors.New("cert: certificate JSON must be a non-null object")
	}
	lowerKeys := make(map[string]struct{}, len(rawMap))
	for k := range rawMap {
		lower := strings.ToLower(k)
		if k != lower {
			return fmt.Errorf("cert: non-canonical JSON key %q", k)
		}
		lowerKeys[lower] = struct{}{}
	}
	switch c.CertVersion {
	case VersionV1, VersionV11:
		for _, k := range v12OnlyJSONKeys {
			if _, exists := lowerKeys[k]; exists {
				return fmt.Errorf("cert: v1.2 key %q is forbidden on %s", k, c.CertVersion)
			}
		}
	case VersionV12:
		if c.Sequence == SequenceLucas {
			for _, k := range fibOnlyJSONKeys {
				if _, exists := lowerKeys[k]; exists {
					return fmt.Errorf("cert: fibonacci key %q is forbidden when sequence is %q", k, SequenceLucas)
				}
			}
		}
	}
	return nil
}

// ComputeSHA256 computes the canonical SHA-256 transcript digest for
// TitanCert v1, v1.1, or v1.2 (wire-identical to CPU/internal/oracle).
func ComputeSHA256(c *TitanCertificate) (string, error) {
	if c == nil {
		return "", errors.New("cert: nil certificate")
	}
	if c.ProtocolVersion < 0 {
		return "", fmt.Errorf("cert: negative protocol_version %d", c.ProtocolVersion)
	}
	if err := validateVersionFields(c); err != nil {
		return "", err
	}

	domain := DomainV1
	switch c.CertVersion {
	case VersionV11:
		domain = DomainV11
	case VersionV12:
		domain = DomainV12
	}

	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	var scratch [8]byte
	writeTranscriptStr(h, &scratch, c.CertVersion)
	writeTranscriptU64(h, &scratch, uint64(c.ProtocolVersion))
	writeTranscriptStr(h, &scratch, c.Engine)
	writeTranscriptStr(h, &scratch, c.Regime)
	writeTranscriptU64(h, &scratch, c.N)
	writeTranscriptU64(h, &scratch, c.Bitlen)
	writeTranscriptU64(h, &scratch, c.Limbs)
	writeTranscriptStr(h, &scratch, c.FIBCSHA256)
	writeTranscriptStr(h, &scratch, c.BoundarySHA256)
	writeTranscriptU64Slice(h, &scratch, c.LowLimbs)
	writeTranscriptU64Slice(h, &scratch, c.TopLimbs)
	writeTranscriptStr(h, &scratch, c.Sci)
	writeTranscriptStr(h, &scratch, strconv.Itoa(c.SciPrecision))
	writeTranscriptBool(h, c.ParentCassiniOK)
	writeTranscriptBool(h, c.StepModOK)
	writeTranscriptU64Slice(h, &scratch, c.ChallengePrimes)
	writeTranscriptU64Slice(h, &scratch, c.Residues)

	if c.CertVersion == VersionV11 || c.CertVersion == VersionV12 {
		writeTranscriptU64(h, &scratch, c.MerkleChunkBytes)
		writeTranscriptStr(h, &scratch, c.MerkleRootSHA256)
		writeTranscriptU64(h, &scratch, *c.PeakDiskBytes)
		writeTranscriptU64(h, &scratch, *c.RAMPeakBytes)
		writeTranscriptU64(h, &scratch, *c.ElapsedMS)
		writeTranscriptU64(h, &scratch, *c.LocalCUCost)
	}
	if c.CertVersion == VersionV12 {
		writeV12Transcript(h, &scratch, c)
	}
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0])), nil
}

func writeV12Transcript(h hash.Hash, scratch *[8]byte, c *TitanCertificate) {
	writeTranscriptStr(h, scratch, c.Sequence)
	writeTranscriptU64(h, scratch, c.LucasBitlen)
	writeTranscriptU64(h, scratch, c.LucasLimbs)
	writeTranscriptStr(h, scratch, c.LUCCSHA256)
	writeTranscriptStr(h, scratch, c.LucasBoundarySHA256)
	writeTranscriptU64Slice(h, scratch, c.LucasLowLimbs)
	writeTranscriptU64Slice(h, scratch, c.LucasTopLimbs)
	writeTranscriptStr(h, scratch, c.LucasSci)
	writeTranscriptU64Slice(h, scratch, c.LucasResidues)
	writeTranscriptStr(h, scratch, c.LucasMerkleRootSHA256)
	writeTranscriptBool(h, c.LucasIdentityOK != nil && *c.LucasIdentityOK)
}

// Seal applies default version/protocol fields if unset, validates
// structural invariants, and populates c.CertSHA256.
func Seal(c *TitanCertificate) error {
	if c == nil {
		return errors.New("cert: nil certificate")
	}
	if c.CertVersion == "" {
		switch {
		case hasAnyV12Field(c):
			c.CertVersion = VersionV12
		case hasAnyV11Field(c):
			c.CertVersion = VersionV11
		default:
			c.CertVersion = VersionV1
		}
	}
	if c.ProtocolVersion == 0 {
		c.ProtocolVersion = ProtocolVersion
	}
	digest, err := ComputeSHA256(c)
	if err != nil {
		return err
	}
	c.CertSHA256 = digest
	return nil
}

func validateVersionFields(c *TitanCertificate) error {
	switch c.CertVersion {
	case VersionV1:
		if hasAnyV11Field(c) || hasAnyV12Field(c) {
			return errors.New("cert: v1.1/v1.2 fields are forbidden on titancert-v1")
		}
		return nil
	case VersionV11:
		if hasAnyV12Field(c) {
			return errors.New("cert: v1.2 fields are forbidden on titancert-v1.1")
		}
		if c.PeakDiskBytes == nil || c.RAMPeakBytes == nil || c.ElapsedMS == nil || c.LocalCUCost == nil {
			return errors.New("cert: titancert-v1.1 requires all 4 execution stat pointers")
		}
		return validateV11OptionalPairs(c)
	case VersionV12:
		return validateV12VersionFields(c)
	default:
		return fmt.Errorf("cert: unsupported cert_version %q", c.CertVersion)
	}
}

func validateV11OptionalPairs(c *TitanCertificate) error {
	hasChunk := c.MerkleChunkBytes != 0
	hasRoot := c.MerkleRootSHA256 != ""
	if hasChunk != hasRoot {
		return errors.New("cert: partial merkle_chunk_bytes/merkle_root_sha256 pair")
	}
	if hasChunk {
		if fibc.ValidateMerkleChunkBytes(c.MerkleChunkBytes) != nil || !isLowerHexOfLen(c.MerkleRootSHA256, 64) {
			return errors.New("cert: invalid merkle_chunk_bytes or merkle_root_sha256")
		}
	}
	return validateEd25519OptionalPair(c)
}

func validateV12VersionFields(c *TitanCertificate) error {
	if c.PeakDiskBytes == nil || c.RAMPeakBytes == nil || c.ElapsedMS == nil || c.LocalCUCost == nil {
		return errors.New("cert: titancert-v1.2 requires all 4 execution stat pointers")
	}
	if c.Sequence != SequenceLucas && c.Sequence != SequencePair {
		return fmt.Errorf("cert: titancert-v1.2 sequence must be %q or %q, got %q", SequenceLucas, SequencePair, c.Sequence)
	}
	if c.LucasIdentityOK == nil || !*c.LucasIdentityOK {
		return errors.New("cert: titancert-v1.2 requires lucas_identity_ok=true")
	}
	if c.Sequence == SequenceLucas && hasAnyFibField(c) {
		return errors.New("cert: fibonacci fields are forbidden on titancert-v1.2 when sequence is lucas")
	}
	return validateV12OptionalPairs(c)
}

func validateV12OptionalPairs(c *TitanCertificate) error {
	hasChunk := c.MerkleChunkBytes != 0
	hasFibRoot := c.MerkleRootSHA256 != ""
	hasLucasRoot := c.LucasMerkleRootSHA256 != ""
	if c.Sequence == SequenceLucas {
		if hasChunk != hasLucasRoot {
			return errors.New("cert: partial merkle_chunk_bytes/lucas_merkle_root_sha256 pair")
		}
		if hasChunk && (fibc.ValidateMerkleChunkBytes(c.MerkleChunkBytes) != nil || !isLowerHexOfLen(c.LucasMerkleRootSHA256, 64)) {
			return errors.New("cert: invalid merkle_chunk_bytes or lucas_merkle_root_sha256")
		}
	} else {
		if hasChunk != hasFibRoot || hasChunk != hasLucasRoot {
			return errors.New("cert: partial merkle fields in pair mode")
		}
		if hasChunk && (fibc.ValidateMerkleChunkBytes(c.MerkleChunkBytes) != nil ||
			!isLowerHexOfLen(c.MerkleRootSHA256, 64) ||
			!isLowerHexOfLen(c.LucasMerkleRootSHA256, 64)) {
			return errors.New("cert: invalid merkle_chunk_bytes or merkle roots in pair mode")
		}
	}
	return validateEd25519OptionalPair(c)
}

func validateEd25519OptionalPair(c *TitanCertificate) error {
	hasPub := c.Ed25519Pubkey != ""
	hasSig := c.Ed25519Sig != ""
	if hasPub != hasSig {
		return errors.New("cert: partial ed25519_pubkey/ed25519_sig pair")
	}
	if hasPub && (!isLowerHexOfLen(c.Ed25519Pubkey, 64) || !isLowerHexOfLen(c.Ed25519Sig, 128)) {
		return errors.New("cert: invalid ed25519_pubkey or ed25519_sig hex")
	}
	return nil
}

func hasAnyV11Field(c *TitanCertificate) bool {
	return c.PeakDiskBytes != nil ||
		c.RAMPeakBytes != nil ||
		c.ElapsedMS != nil ||
		c.LocalCUCost != nil ||
		c.MerkleChunkBytes != 0 ||
		c.MerkleRootSHA256 != "" ||
		c.Ed25519Pubkey != "" ||
		c.Ed25519Sig != ""
}

func hasAnyV12Field(c *TitanCertificate) bool {
	return c.Sequence != "" ||
		c.LucasBitlen != 0 ||
		c.LucasLimbs != 0 ||
		c.LUCCSHA256 != "" ||
		c.LucasBoundarySHA256 != "" ||
		len(c.LucasLowLimbs) != 0 ||
		len(c.LucasTopLimbs) != 0 ||
		c.LucasSci != "" ||
		len(c.LucasResidues) != 0 ||
		c.LucasMerkleRootSHA256 != "" ||
		c.LucasIdentityOK != nil
}

func hasAnyFibField(c *TitanCertificate) bool {
	return c.Bitlen != 0 ||
		c.Limbs != 0 ||
		c.FIBCSHA256 != "" ||
		c.BoundarySHA256 != "" ||
		len(c.LowLimbs) != 0 ||
		len(c.TopLimbs) != 0 ||
		c.Sci != "" ||
		len(c.Residues) != 0 ||
		c.MerkleRootSHA256 != ""
}

func hasFibSection(c *TitanCertificate) bool {
	return c.CertVersion != VersionV12 || c.Sequence == SequencePair
}

func hasLucasSection(c *TitanCertificate) bool {
	return c.CertVersion == VersionV12
}

func isLowerHexOfLen(s string, wantLen int) bool {
	if len(s) != wantLen {
		return false
	}
	for i := range len(s) {
		ch := s[i]
		isDigit := ch >= '0' && ch <= '9'
		isHex := ch >= 'a' && ch <= 'f'
		if !isDigit && !isHex {
			return false
		}
	}
	return true
}

func writeTranscriptU64(h hash.Hash, scratch *[8]byte, v uint64) {
	binary.LittleEndian.PutUint64(scratch[:], v)
	_, _ = h.Write(scratch[:])
}

func writeTranscriptStr(h hash.Hash, scratch *[8]byte, s string) {
	writeTranscriptU64(h, scratch, uint64(len(s)))
	_, _ = h.Write([]byte(s))
}

func writeTranscriptBool(h hash.Hash, b bool) {
	if b {
		_, _ = h.Write([]byte{1})
		return
	}
	_, _ = h.Write([]byte{0})
}

func writeTranscriptU64Slice(h hash.Hash, scratch *[8]byte, xs []uint64) {
	writeTranscriptU64(h, scratch, uint64(len(xs)))
	for _, x := range xs {
		writeTranscriptU64(h, scratch, x)
	}
}

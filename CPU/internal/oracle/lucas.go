package oracle

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"slices"
)

const (
	// CertVersionV12 is the TitanCert v1.2 schema version identifier (Lucas / pair).
	CertVersionV12 = "titancert-v1.2"
	// CertDomainV12 is the SHA-256 domain separation prefix for TitanCert v1.2.
	CertDomainV12 = "FIBTITAN-CERT-V1.2"
	// MaxCertPairJSONBytes is the normative upper bound (6 KiB) for serialized
	// TitanCert v1.2 JSON in pair mode.
	MaxCertPairJSONBytes = 6144

	// SequenceFib selects Fibonacci numbers F(N).
	SequenceFib = "fib"
	// SequenceLucas selects Lucas numbers L(N).
	SequenceLucas = "lucas"
	// SequencePair selects both F(N) and L(N).
	SequencePair = "pair"

	lucasBoundaryDomain = "FIBTITAN-LUCAS-BOUNDARY-V1"
)

// EffectiveSequence normalizes a certificate's sequence field: empty (v1/v1.1)
// maps to SequenceFib.
func EffectiveSequence(c *TitanCertificate) string {
	if c == nil || c.Sequence == "" {
		return SequenceFib
	}
	return c.Sequence
}

// ExactBitlenLucas computes the exact bit length of L(n) for all n in
// [0, MaxSupportedIndex] using 128-bit fixed-point arithmetic (zero float64).
// L(0) = 2 (bitlen 2); for all n >= 1 in range, bitlen(L(n)) = floor(n*log2(phi)) + 1.
func ExactBitlenLucas(n uint64) uint64 {
	if n == 0 {
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, _ := bits.Mul64(n, log2PhiLo)
	_, c1 := bits.Add64(p1, q1, 0)
	return p2 + c1 + 1
}

// FastDoublingLucasModUint64 computes L(n) mod mod without overflow using
// L(n) = 2*F(n+1) - F(n) (mod mod).
func FastDoublingLucasModUint64(n, mod uint64) uint64 {
	if mod <= 1 {
		return 0
	}
	fn, fn1 := FastDoublingModUint64(n, mod)
	return subMod64(addMod64(fn1, fn1, mod), fn, mod)
}

// FastDoublingLucasMod2Pow64W computes L(n) mod 2^(64*words) as a little-endian
// slice of uint64 limbs using L(n) = 2*F(n+1) - F(n) mod 2^(64*words).
func FastDoublingLucasMod2Pow64W(n uint64, words int) []uint64 {
	if words <= 0 {
		return []uint64{}
	}
	const stackWordCap = 8
	var stackBuf [6 * stackWordCap]uint64
	var work []uint64
	if words <= stackWordCap {
		work = stackBuf[:6*words]
	} else {
		work = make([]uint64, 6*words)
	}
	a := work[0*words : 1*words]
	b := work[1*words : 2*words]
	c := work[2*words : 3*words]
	d := work[3*words : 4*words]
	t1 := work[4*words : 5*words]
	t2 := work[5*words : 6*words]
	b[0] = 1

	for i := bits.Len64(n) - 1; i >= 0; i-- {
		addModW(t1, b, b)
		subModW(t1, t1, a)
		mulModW(c, a, t1)
		mulModW(t1, a, a)
		mulModW(t2, b, b)
		addModW(d, t1, t2)
		if (n>>(uint(i)&0x3f))&1 != 0 {
			addModW(t1, c, d)
			a, d = d, a
			b, t1 = t1, b
		} else {
			a, c = c, a
			b, d = d, b
		}
	}
	addModW(t1, b, b)
	out := make([]uint64, words)
	subModW(out, t1, a)
	return out
}

// CheckPellIdentityMod verifies the Lucas-Fibonacci Pell identity modulo p:
// L(n)^2 - 5*F(n)^2 == 4*(-1)^n (mod p).
func CheckPellIdentityMod(n, fnModP, lnModP, p uint64) bool {
	if p < 2 {
		return false
	}
	f := fnModP % p
	l := lnModP % p
	l2 := mulMod64(l, l, p)
	f2 := mulMod64(f, f, p)
	fiveF2 := mulMod64(5%p, f2, p)
	lhs := subMod64(l2, fiveF2, p)
	four := uint64(4) % p
	want := four
	if n&1 != 0 && four != 0 {
		want = p - four
	}
	return lhs == want
}

// VerifyLucasTopLimbsBinet validates Lucas topLimbs against exact 1-limb values
// (n <= 92, where L(92) < 2^64) or 832-bit Binet bounds for n in [93, MaxSupportedIndex].
func VerifyLucasTopLimbsBinet(n, bitlen uint64, topLimbs []uint64) error {
	if n > MaxSupportedIndex {
		return fmt.Errorf("oracle: index %d exceeds max %d", n, MaxSupportedIndex)
	}
	wantBitlen := ExactBitlenLucas(n)
	if bitlen != wantBitlen {
		return fmt.Errorf("oracle: lucas bitlen %d != exact %d", bitlen, wantBitlen)
	}
	if n <= 92 {
		want := FastDoublingLucasMod2Pow64W(n, 1)[0]
		if len(topLimbs) != 1 || topLimbs[0] != want {
			return fmt.Errorf("oracle: exact top limb mismatch for L(%d)", n)
		}
		return nil
	}

	totalLimbs := limbsCount(bitlen)
	if len(topLimbs) == 0 || len(topLimbs) > boundaryLimbWindow || uint64(len(topLimbs)) > totalLimbs {
		return fmt.Errorf("oracle: invalid lucas top limbs count %d for total limbs %d", len(topLimbs), totalLimbs)
	}
	expectedTopBits := bitlen - 64*(totalLimbs-1)
	if uint64(bits.Len64(topLimbs[len(topLimbs)-1])&0x7f) != expectedTopBits {
		return errors.New("oracle: lucas top limb bit length mismatch")
	}

	return checkLucasBinetHighPrecision(n, bitlen, totalLimbs, topLimbs)
}

func checkLucasBinetHighPrecision(n, bitlen, totalLimbs uint64, topLimbs []uint64) error {
	initBinetConstants()

	nFloat := new(big.Float).SetPrec(binetPrec).SetUint64(n)
	log2Val := new(big.Float).SetPrec(binetPrec).Mul(nFloat, log2PhiConst)

	intPart := new(big.Float).SetPrec(binetPrec).SetUint64(bitlen - 1)
	frac := new(big.Float).SetPrec(binetPrec).Sub(log2Val, intPart)
	scaled := exp2BigFloat(frac)

	skipped := totalLimbs - uint64(len(topLimbs))
	shiftExp := int(((bitlen - 1) - 64*skipped) & 0x3ff)
	scaled.SetMantExp(scaled, shiftExp)

	gotInt := limbsToBigInt(topLimbs)
	if skipped == 0 {
		half := new(big.Float).SetPrec(binetPrec).SetMantExp(new(big.Float).SetPrec(binetPrec).SetUint64(1), -1)
		rounded, _ := new(big.Float).SetPrec(binetPrec).Add(scaled, half).Int(nil)
		if gotInt.Cmp(rounded) != 0 {
			return fmt.Errorf("oracle: top limbs do not match exact Binet value for L(%d)", n)
		}
		return nil
	}

	eps := new(big.Float).SetPrec(binetPrec).SetMantExp(new(big.Float).SetPrec(binetPrec).SetUint64(1), -120)
	loInt, _ := new(big.Float).SetPrec(binetPrec).Sub(scaled, eps).Int(nil)
	hiInt, _ := new(big.Float).SetPrec(binetPrec).Add(scaled, eps).Int(nil)
	if gotInt.Cmp(loInt) < 0 || gotInt.Cmp(hiInt) > 0 {
		return fmt.Errorf("oracle: top limbs outside Binet enclosure for L(%d)", n)
	}
	return nil
}

func lucasBoundarySHA256(n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(lucasBoundaryDomain))
	var scratch [8]byte
	writeTranscriptU64(h, &scratch, n)
	writeTranscriptU64(h, &scratch, bitlen)
	writeTranscriptU64(h, &scratch, limbs)
	writeTranscriptU64Slice(h, &scratch, lowLimbs)
	writeTranscriptU64Slice(h, &scratch, topLimbs)
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0]))
}

// titanCertLucasWire omits all Fibonacci keys so TitanCert v1.2 JSON in
// sequence=="lucas" mode strictly separates Lucas keys from Fibonacci keys.
type titanCertLucasWire struct {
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

// titanCertFullWire mirrors TitanCertificate without custom MarshalJSON to
// serialize v1, v1.1, and v1.2 pair certificates while keeping bitlen:0/limbs:0 for F(0).
type titanCertFullWire TitanCertificate

// MarshalJSON enforces strict key separation between Fibonacci and Lucas fields:
// v1/v1.1/pair always serialize bitlen and limbs (preserving 0 for F(0)), while
// v1.2 sequence=="lucas" never emits Fibonacci keys.
func (c TitanCertificate) MarshalJSON() ([]byte, error) {
	if c.CertVersion == CertVersionV12 && c.Sequence == SequenceLucas {
		return json.Marshal(titanCertLucasWire{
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
	return json.Marshal(titanCertFullWire(c))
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

func validateRawCertJSONKeys(raw []byte, cert *TitanCertificate) error {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return fmt.Errorf("oracle: inspect certificate JSON keys: %w", err)
	}
	switch cert.CertVersion {
	case CertVersionV1, CertVersionV11:
		for _, k := range v12OnlyJSONKeys {
			if _, exists := rawMap[k]; exists {
				return fmt.Errorf("oracle: v1.2 key %q is forbidden on %s", k, cert.CertVersion)
			}
		}
	case CertVersionV12:
		if cert.Sequence == SequenceLucas {
			for _, k := range fibOnlyJSONKeys {
				if _, exists := rawMap[k]; exists {
					return fmt.Errorf("oracle: fibonacci key %q is forbidden when sequence is %q", k, SequenceLucas)
				}
			}
		}
	}
	return nil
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
	return c.CertVersion != CertVersionV12 || c.Sequence == SequencePair
}

func hasLucasSection(c *TitanCertificate) bool {
	return c.CertVersion == CertVersionV12
}

func validateV12VersionFields(c *TitanCertificate) error {
	if c.PeakDiskBytes == nil || c.RAMPeakBytes == nil || c.ElapsedMS == nil || c.LocalCUCost == nil {
		return errors.New("oracle: titancert-v1.2 requires all 4 execution stat pointers")
	}
	if c.Sequence != SequenceLucas && c.Sequence != SequencePair {
		return fmt.Errorf("oracle: titancert-v1.2 sequence must be %q or %q, got %q", SequenceLucas, SequencePair, c.Sequence)
	}
	if c.LucasIdentityOK == nil || !*c.LucasIdentityOK {
		return errors.New("oracle: titancert-v1.2 requires lucas_identity_ok=true")
	}
	if c.Sequence == SequenceLucas && hasAnyFibField(c) {
		return errors.New("oracle: fibonacci fields are forbidden on titancert-v1.2 when sequence is lucas")
	}
	return validateV12OptionalPairs(c)
}

func validateV12OptionalPairs(c *TitanCertificate) error {
	hasChunk := c.MerkleChunkBytes != 0
	hasFibRoot := c.MerkleRootSHA256 != ""
	hasLucasRoot := c.LucasMerkleRootSHA256 != ""
	if c.Sequence == SequenceLucas {
		if hasChunk != hasLucasRoot {
			return errors.New("oracle: partial merkle_chunk_bytes/lucas_merkle_root_sha256 pair")
		}
		if hasChunk && (!isValidMerkleChunkBytes(c.MerkleChunkBytes) || !isLowerHexOfLen(c.LucasMerkleRootSHA256, 64)) {
			return errors.New("oracle: invalid merkle_chunk_bytes or lucas_merkle_root_sha256")
		}
	} else {
		if hasChunk != hasFibRoot || hasChunk != hasLucasRoot {
			return errors.New("oracle: partial merkle fields in pair mode")
		}
		if hasChunk && (!isValidMerkleChunkBytes(c.MerkleChunkBytes) ||
			!isLowerHexOfLen(c.MerkleRootSHA256, 64) ||
			!isLowerHexOfLen(c.LucasMerkleRootSHA256, 64)) {
			return errors.New("oracle: invalid merkle_chunk_bytes or merkle roots in pair mode")
		}
	}
	return validateEd25519OptionalPair(c)
}

func validateEd25519OptionalPair(c *TitanCertificate) error {
	hasPub := c.Ed25519Pubkey != ""
	hasSig := c.Ed25519Sig != ""
	if hasPub != hasSig {
		return errors.New("oracle: partial ed25519_pubkey/ed25519_sig pair")
	}
	if hasPub && (!isLowerHexOfLen(c.Ed25519Pubkey, 64) || !isLowerHexOfLen(c.Ed25519Sig, 128)) {
		return errors.New("oracle: invalid ed25519_pubkey or ed25519_sig hex")
	}
	return nil
}

func validateLucasMetadata(c *TitanCertificate) error {
	if c.LucasSci == "" {
		return errors.New("oracle: empty lucas_sci in titancert-v1.2")
	}
	if !isLowerHexOfLen(c.LUCCSHA256, 64) || !isLowerHexOfLen(c.LucasBoundarySHA256, 64) {
		return errors.New("oracle: invalid lucas hex digest in certificate")
	}
	wantBitlen := ExactBitlenLucas(c.N)
	if c.LucasBitlen != wantBitlen {
		return fmt.Errorf("oracle: lucas_bitlen %d != exact %d", c.LucasBitlen, wantBitlen)
	}
	wantLimbs := limbsCount(wantBitlen)
	if c.LucasLimbs != wantLimbs {
		return fmt.Errorf("oracle: lucas_limbs %d != expected %d", c.LucasLimbs, wantLimbs)
	}
	return nil
}

func validateLucasBoundaries(c *TitanCertificate) error {
	expectedWindow := min(c.LucasLimbs, boundaryLimbWindow)
	if uint64(len(c.LucasLowLimbs)) != expectedWindow || uint64(len(c.LucasTopLimbs)) != expectedWindow {
		return fmt.Errorf("oracle: lucas boundary limbs length mismatch for L=%d", c.LucasLimbs)
	}
	if c.LucasLimbs > 0 && c.LucasLimbs <= boundaryLimbWindow {
		if !slices.Equal(c.LucasLowLimbs, c.LucasTopLimbs) {
			return errors.New("oracle: lucas_low_limbs and lucas_top_limbs must match when L <= 8")
		}
	} else if c.LucasLimbs > boundaryLimbWindow && c.LucasLimbs < 2*boundaryLimbWindow {
		overlap := int((2*boundaryLimbWindow - c.LucasLimbs) & 0xf)
		if !slices.Equal(c.LucasLowLimbs[boundaryLimbWindow-overlap:], c.LucasTopLimbs[:overlap]) {
			return errors.New("oracle: lucas_low_limbs and lucas_top_limbs overlap mismatch")
		}
	}

	wantBoundary := lucasBoundarySHA256(c.N, c.LucasBitlen, c.LucasLimbs, c.LucasLowLimbs, c.LucasTopLimbs)
	if subtle.ConstantTimeCompare([]byte(c.LucasBoundarySHA256), []byte(wantBoundary)) != 1 {
		return errors.New("oracle: lucas_boundary_sha256 mismatch")
	}

	wantLow := FastDoublingLucasMod2Pow64W(c.N, len(c.LucasLowLimbs))
	if !slices.Equal(c.LucasLowLimbs, wantLow) {
		return errors.New("oracle: lucas_low_limbs do not match L(n) mod 2^(64*w)")
	}
	return VerifyLucasTopLimbsBinet(c.N, c.LucasBitlen, c.LucasTopLimbs)
}

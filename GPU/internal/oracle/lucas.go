package oracle

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/bits"
	"slices"
)

const lucasMaxUint64Index uint64 = 92

var (
	fibOnlyJSONKeys = []string{
		"bitlen",
		"limbs",
		"fibc_sha256",
		"boundary_sha256",
		"low_limbs",
		"top_limbs",
		"sci",
		"residues",
		"merkle_root_sha256",
	}
	v12OnlyJSONKeys = []string{
		"sequence",
		"lucas_bitlen",
		"lucas_limbs",
		"lucc_sha256",
		"lucas_boundary_sha256",
		"lucas_low_limbs",
		"lucas_top_limbs",
		"lucas_sci",
		"lucas_residues",
		"lucas_merkle_root_sha256",
		"lucas_identity_ok",
	}
)

type lucasOnlyCertWire struct {
	CertVersion           string   `json:"cert_version"`
	ProtocolVersion       int      `json:"protocol_version"`
	Sequence              string   `json:"sequence"`
	Engine                string   `json:"engine"`
	Regime                string   `json:"regime"`
	N                     uint64   `json:"n"`
	SciPrecision          int      `json:"sci_precision"`
	ParentCassiniOK       bool     `json:"parent_cassini_ok"`
	StepModOK             bool     `json:"step_mod_ok"`
	ChallengePrimes       []uint64 `json:"challenge_primes"`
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
	PeakDiskBytes         *uint64  `json:"peak_disk_bytes,omitempty"`
	RAMPeakBytes          *uint64  `json:"ram_peak_bytes,omitempty"`
	ElapsedMS             *uint64  `json:"elapsed_ms,omitempty"`
	LocalCUCost           *uint64  `json:"local_cu_cost,omitempty"`
	MerkleChunkBytes      uint64   `json:"merkle_chunk_bytes,omitempty"`
	CertSHA256            string   `json:"cert_sha256"`
	Ed25519Pubkey         string   `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig            string   `json:"ed25519_sig,omitempty"`
}

// MarshalJSON enforces strict key separation for TitanCert v1.2 lucas-only certificates
// (omitting all Fibonacci keys) while preserving explicit zero bitlen/limbs for F(0)
// on v1, v1.1, and v1.2 pair certificates.
func (c TitanCertificate) MarshalJSON() ([]byte, error) {
	if c.isLucasOnly() {
		return json.Marshal(lucasOnlyCertWire{
			CertVersion:           c.CertVersion,
			ProtocolVersion:       c.ProtocolVersion,
			Sequence:              c.Sequence,
			Engine:                c.Engine,
			Regime:                c.Regime,
			N:                     c.N,
			SciPrecision:          c.SciPrecision,
			ParentCassiniOK:       c.ParentCassiniOK,
			StepModOK:             c.StepModOK,
			ChallengePrimes:       c.ChallengePrimes,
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
			PeakDiskBytes:         c.PeakDiskBytes,
			RAMPeakBytes:          c.RAMPeakBytes,
			ElapsedMS:             c.ElapsedMS,
			LocalCUCost:           c.LocalCUCost,
			MerkleChunkBytes:      c.MerkleChunkBytes,
			CertSHA256:            c.CertSHA256,
			Ed25519Pubkey:         c.Ed25519Pubkey,
			Ed25519Sig:            c.Ed25519Sig,
		})
	}
	type plainTitanCert TitanCertificate
	return json.Marshal(plainTitanCert(c))
}

// ParseCertJSON decodes raw JSON bytes into a TitanCertificate while enforcing
// strict DisallowUnknownFields, strict JSON key separation between v1/v1.1/v1.2-lucas/pair,
// and exact size limits (<= 4096B for v1/v1.1/lucas, <= 6144B for pair).
func ParseCertJSON(raw []byte) (*TitanCertificate, error) {
	if len(raw) > MaxCertPairJSONBytes {
		return nil, fmt.Errorf("oracle: certificate JSON %d bytes exceeds max %d", len(raw), MaxCertPairJSONBytes)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("oracle: empty certificate JSON")
	}

	var keyMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &keyMap); err != nil {
		return nil, fmt.Errorf("oracle: decode certificate JSON keys: %w", err)
	}
	if err := validateRawCertKeySeparation(keyMap); err != nil {
		return nil, err
	}

	var cert TitanCertificate
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cert); err != nil {
		return nil, fmt.Errorf("oracle: decode certificate JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("oracle: trailing data after certificate JSON")
	}
	limit := MaxCertJSONBytes
	if cert.CertVersion == CertVersionV12 && cert.Sequence == SequencePair {
		limit = MaxCertPairJSONBytes
	}
	if len(raw) > limit {
		return nil, fmt.Errorf("oracle: certificate JSON %d bytes exceeds %d", len(raw), limit)
	}
	return &cert, nil
}

// VerifyCertJSON parses raw JSON bytes with strict key separation and runs VerifyCertV11.
func VerifyCertJSON(raw []byte, opts VerifyCertOptions) (*TitanCertificate, error) {
	cert, err := ParseCertJSON(raw)
	if err != nil {
		return nil, err
	}
	if err := VerifyCertV11(cert, opts); err != nil {
		return nil, err
	}
	return cert, nil
}

func validateRawCertKeySeparation(keyMap map[string]json.RawMessage) error {
	var ver, seq string
	if rawVer, ok := keyMap["cert_version"]; ok {
		_ = json.Unmarshal(rawVer, &ver)
	}
	if rawSeq, ok := keyMap["sequence"]; ok {
		_ = json.Unmarshal(rawSeq, &seq)
	}

	switch ver {
	case CertVersionV1, CertVersionV11:
		for _, k := range v12OnlyJSONKeys {
			if _, present := keyMap[k]; present {
				return fmt.Errorf("oracle: key %q is forbidden on %s", k, ver)
			}
		}
	case CertVersionV12:
		if seq == SequenceLucas {
			for _, k := range fibOnlyJSONKeys {
				if _, present := keyMap[k]; present {
					return fmt.Errorf("oracle: Fibonacci key %q is forbidden on titancert-v1.2 sequence=lucas", k)
				}
			}
		}
	}
	return nil
}

func (c *TitanCertificate) isLucasOnly() bool {
	return c != nil && c.CertVersion == CertVersionV12 && c.Sequence == SequenceLucas
}

func hasAnyV12Field(c *TitanCertificate) bool {
	return c.Sequence != "" ||
		c.LucasBitlen != 0 ||
		c.LucasLimbs != 0 ||
		c.LUCCSHA256 != "" ||
		c.LucasBoundarySHA256 != "" ||
		len(c.LucasLowLimbs) > 0 ||
		len(c.LucasTopLimbs) > 0 ||
		c.LucasSci != "" ||
		len(c.LucasResidues) > 0 ||
		c.LucasMerkleRootSHA256 != "" ||
		c.LucasIdentityOK != nil
}

func hasAnyFibField(c *TitanCertificate) bool {
	return c.Bitlen != 0 ||
		c.Limbs != 0 ||
		c.FIBCSHA256 != "" ||
		c.BoundarySHA256 != "" ||
		len(c.LowLimbs) > 0 ||
		len(c.TopLimbs) > 0 ||
		c.Sci != "" ||
		len(c.Residues) > 0 ||
		c.MerkleRootSHA256 != ""
}

func validateV12Fields(c *TitanCertificate) error {
	if c.Sequence != SequenceLucas && c.Sequence != SequencePair {
		return fmt.Errorf("oracle: titancert-v1.2 requires sequence %q or %q, got %q", SequenceLucas, SequencePair, c.Sequence)
	}
	if c.LucasIdentityOK == nil || !*c.LucasIdentityOK {
		return errors.New("oracle: titancert-v1.2 requires lucas_identity_ok == true")
	}
	if c.Sequence == SequenceLucas && hasAnyFibField(c) {
		return errors.New("oracle: Fibonacci fields are forbidden on titancert-v1.2 sequence=lucas")
	}
	return validateV12OptionalPairs(c)
}

func validateV12OptionalPairs(c *TitanCertificate) error {
	hasChunk := c.MerkleChunkBytes != 0
	hasFibRoot := c.MerkleRootSHA256 != ""
	hasLucasRoot := c.LucasMerkleRootSHA256 != ""
	if hasChunk {
		if !isValidMerkleChunkBytes(c.MerkleChunkBytes) {
			return errors.New("oracle: invalid merkle_chunk_bytes")
		}
		if !hasLucasRoot || !isLowerHexOfLen(c.LucasMerkleRootSHA256, 64) {
			return errors.New("oracle: titancert-v1.2 with merkle_chunk_bytes requires valid lucas_merkle_root_sha256")
		}
		if c.Sequence == SequencePair && (!hasFibRoot || !isLowerHexOfLen(c.MerkleRootSHA256, 64)) {
			return errors.New("oracle: titancert-v1.2 pair with merkle_chunk_bytes requires valid merkle_root_sha256")
		}
	} else if hasFibRoot || hasLucasRoot {
		return errors.New("oracle: merkle root present without merkle_chunk_bytes")
	}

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

func validateLucasCertInvariants(c *TitanCertificate) error {
	if c.LucasSci == "" {
		return errors.New("oracle: empty lucas_sci in titancert-v1.2")
	}
	if !isLowerHexOfLen(c.LUCCSHA256, 64) || !isLowerHexOfLen(c.LucasBoundarySHA256, 64) {
		return errors.New("oracle: invalid lucc_sha256 or lucas_boundary_sha256 hex")
	}
	wantBitlen := ExactBitlenLucas(c.N)
	if c.LucasBitlen != wantBitlen {
		return fmt.Errorf("oracle: lucas_bitlen %d != exact %d", c.LucasBitlen, wantBitlen)
	}
	wantLimbs := limbsCount(wantBitlen)
	if c.LucasLimbs != wantLimbs {
		return fmt.Errorf("oracle: lucas_limbs %d != expected %d", c.LucasLimbs, wantLimbs)
	}
	if err := validateLucasBoundaries(c); err != nil {
		return err
	}
	return validateLucasChallengesAndPell(c)
}

func validateLucasBoundaries(c *TitanCertificate) error {
	expectedWindow := min(c.LucasLimbs, boundaryLimbWindow)
	if uint64(len(c.LucasLowLimbs)) != expectedWindow || uint64(len(c.LucasTopLimbs)) != expectedWindow {
		return fmt.Errorf("oracle: lucas boundary limbs length mismatch for L=%d", c.LucasLimbs)
	}
	if c.LucasLimbs <= boundaryLimbWindow {
		if !slices.Equal(c.LucasLowLimbs, c.LucasTopLimbs) {
			return errors.New("oracle: lucas_low_limbs and lucas_top_limbs must match when L <= 8")
		}
	} else if c.LucasLimbs < 2*boundaryLimbWindow {
		overlap := int(2*boundaryLimbWindow - c.LucasLimbs)
		if !slices.Equal(c.LucasLowLimbs[boundaryLimbWindow-overlap:], c.LucasTopLimbs[:overlap]) {
			return errors.New("oracle: lucas_low_limbs and lucas_top_limbs overlap mismatch")
		}
	}

	wantBound := lucasBoundarySHA256(c.N, c.LucasBitlen, c.LucasLimbs, c.LucasLowLimbs, c.LucasTopLimbs)
	if subtle.ConstantTimeCompare([]byte(c.LucasBoundarySHA256), []byte(wantBound)) != 1 {
		return errors.New("oracle: lucas_boundary_sha256 mismatch")
	}
	wantLow := FastDoublingLucasMod2Pow64W(c.N, len(c.LucasLowLimbs))
	if !slices.Equal(c.LucasLowLimbs, wantLow) {
		return errors.New("oracle: lucas_low_limbs do not match L(n) mod 2^(64*w)")
	}
	return VerifyLucasTopLimbsBinet(c.N, c.LucasBitlen, c.LucasTopLimbs)
}

func validateLucasChallengesAndPell(c *TitanCertificate) error {
	if len(c.LucasResidues) != len(c.ChallengePrimes) {
		return fmt.Errorf("oracle: lucas_residues count %d != challenge_primes count %d", len(c.LucasResidues), len(c.ChallengePrimes))
	}
	for i, p := range c.ChallengePrimes {
		fnMod, fn1Mod := FastDoublingModUint64(c.N, p)
		wantLucas := lucasFromFibPairMod(c.N, fnMod, fn1Mod, p)
		if c.LucasResidues[i] != wantLucas {
			return fmt.Errorf("oracle: lucas modular residue mismatch at index %d", i)
		}
		fibForPell := fnMod
		if c.Sequence == SequencePair {
			fibForPell = c.Residues[i]
		}
		if !CheckPellIdentityMod(c.N, fibForPell, c.LucasResidues[i], p) {
			return fmt.Errorf("oracle: Pell identity L(n)^2 - 5*F(n)^2 == 4*(-1)^n failed at prime index %d", i)
		}
	}
	for _, wp := range [2]uint64{StepWitnessPrimeM1, StepWitnessPrimeM2} {
		fnMod, fn1Mod := FastDoublingModUint64(c.N, wp)
		lnMod := lucasFromFibPairMod(c.N, fnMod, fn1Mod, wp)
		if !CheckPellIdentityMod(c.N, fnMod, lnMod, wp) {
			return fmt.Errorf("oracle: Pell witness check failed mod %d", wp)
		}
	}
	return nil
}

func lucasBoundarySHA256(n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(LucasBoundaryDomain))
	var scratch [8]byte
	writeTranscriptU64(h, &scratch, n)
	writeTranscriptU64(h, &scratch, bitlen)
	writeTranscriptU64(h, &scratch, limbs)
	writeTranscriptU64Slice(h, &scratch, lowLimbs)
	writeTranscriptU64Slice(h, &scratch, topLimbs)
	return hex.EncodeToString(h.Sum(nil))
}

// ExactBitlenLucas computes the exact bit length of L(n) for all n in [0, MaxSupportedIndex]
// using Q128 fixed-point arithmetic (zero float64): ExactBitlenLucas(0) = 2 and
// ExactBitlenLucas(n >= 1) = floor(n * log2(phi)) + 1.
func ExactBitlenLucas(n uint64) uint64 {
	if n == 0 {
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, _ := bits.Mul64(n, log2PhiLo)
	_, c1 := bits.Add64(p1, q1, 0)
	return p2 + c1 + 1
}

// FastDoublingLucasModUint64 computes L(n) mod mod in O(log n) without overflow.
func FastDoublingLucasModUint64(n, mod uint64) uint64 {
	if mod <= 1 {
		return 0
	}
	if n == 0 {
		return 2 % mod
	}
	fn, fn1 := FastDoublingModUint64(n, mod)
	return lucasFromFibPairMod(n, fn, fn1, mod)
}

func lucasFromFibPairMod(n, fn, fn1, mod uint64) uint64 {
	if n == 0 {
		return 2 % mod
	}
	twoFn1 := addMod64(fn1, fn1, mod)
	return subMod64(twoFn1, fn, mod)
}

// FastDoublingLucasMod2Pow64W computes L(n) mod 2^(64*words) as a little-endian uint64 slice.
func FastDoublingLucasMod2Pow64W(n uint64, words int) []uint64 {
	if words <= 0 {
		return []uint64{}
	}
	if n == 0 {
		out := make([]uint64, words)
		out[0] = 2
		return out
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
		if (n>>uint(i))&1 != 0 {
			addModW(t1, c, d)
			a, d = d, a
			b, t1 = t1, b
		} else {
			a, c = c, a
			b, d = d, b
		}
	}
	// L(n) = 2*F(n+1) - F(n) mod 2^(64*words).
	out := make([]uint64, words)
	addModW(t1, b, b)
	subModW(out, t1, a)
	return out
}

// CheckPellIdentityMod checks L(n)^2 - 5*F(n)^2 == 4*(-1)^n (mod mod).
func CheckPellIdentityMod(n, fnMod, lnMod, mod uint64) bool {
	if mod <= 1 {
		return false
	}
	ln := lnMod % mod
	fn := fnMod % mod
	lnSq := mulMod64(ln, ln, mod)
	fnSq := mulMod64(fn, fn, mod)
	fiveFnSq := mulMod64(5%mod, fnSq, mod)
	lhs := subMod64(lnSq, fiveFnSq, mod)
	rhs := uint64(4) % mod
	if n&1 == 1 {
		rhs = subMod64(0, rhs, mod)
	}
	return lhs == rhs
}

// VerifyLucasTopLimbsBinet validates Lucas topLimbs against exact values (n <= 92)
// or zero-float 832-bit Binet bounds (phi^n) for n in [93, MaxSupportedIndex].
func VerifyLucasTopLimbsBinet(n, bitlen uint64, topLimbs []uint64) error {
	if n > MaxSupportedIndex {
		return fmt.Errorf("oracle: index %d exceeds max %d", n, MaxSupportedIndex)
	}
	wantBitlen := ExactBitlenLucas(n)
	if bitlen != wantBitlen {
		return fmt.Errorf("oracle: lucas bitlen %d != exact %d", bitlen, wantBitlen)
	}
	if n <= lucasMaxUint64Index {
		want := FastDoublingLucasMod2Pow64W(n, 1)[0]
		if len(topLimbs) != 1 || topLimbs[0] != want {
			return fmt.Errorf("oracle: exact lucas top limb mismatch for L(%d)", n)
		}
		return nil
	}

	totalLimbs := limbsCount(bitlen)
	if len(topLimbs) == 0 || len(topLimbs) > boundaryLimbWindow || uint64(len(topLimbs)) > totalLimbs {
		return fmt.Errorf("oracle: invalid lucas top limbs count %d for total limbs %d", len(topLimbs), totalLimbs)
	}
	expectedTopBits := int(bitlen - 64*(totalLimbs-1))
	if bits.Len64(topLimbs[len(topLimbs)-1]) != expectedTopBits {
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
	shiftExp := int((bitlen - 1) - 64*skipped)
	scaled.SetMantExp(scaled, shiftExp)

	gotInt := limbsToBigInt(topLimbs)
	if skipped == 0 {
		half := new(big.Float).SetPrec(binetPrec).SetMantExp(new(big.Float).SetPrec(binetPrec).SetUint64(1), -1)
		rounded, _ := new(big.Float).SetPrec(binetPrec).Add(scaled, half).Int(nil)
		if gotInt.Cmp(rounded) != 0 {
			return fmt.Errorf("oracle: lucas top limbs do not match exact Binet value for L(%d)", n)
		}
		return nil
	}

	eps := new(big.Float).SetPrec(binetPrec).SetMantExp(new(big.Float).SetPrec(binetPrec).SetUint64(1), -120)
	loInt, _ := new(big.Float).SetPrec(binetPrec).Sub(scaled, eps).Int(nil)
	hiInt, _ := new(big.Float).SetPrec(binetPrec).Add(scaled, eps).Int(nil)
	if gotInt.Cmp(loInt) < 0 || gotInt.Cmp(hiInt) > 0 {
		return fmt.Errorf("oracle: lucas top limbs outside Binet enclosure for L(%d)", n)
	}
	return nil
}

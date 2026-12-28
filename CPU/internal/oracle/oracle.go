package oracle

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"sync"
)

const (
	// CertVersionV1 is the TitanCert v1 schema version identifier.
	CertVersionV1 = "titancert-v1"
	// CertVersionV11 is the TitanCert v1.1 schema version identifier.
	CertVersionV11 = "titancert-v1.1"
	// CertDomainV1 is the SHA-256 domain separation prefix for TitanCert v1.
	CertDomainV1 = "FIBTITAN-CERT-V1"
	// CertDomainV11 is the SHA-256 domain separation prefix for TitanCert v1.1.
	CertDomainV11 = "FIBTITAN-CERT-V1.1"
	// SigDomainV1 is the domain separation prefix for Ed25519 signatures over TitanCert v1.1.
	SigDomainV1 = "FIBTITAN-SIG-V1"
	// MaxCertJSONBytes is the normative upper bound (4 KiB) for serialized TitanCert JSON.
	MaxCertJSONBytes = 4096
	// MaxCertFileBytes is the bounded reader limit (64 KiB) for loading certificate files.
	MaxCertFileBytes = 64 * 1024
	// ProtocolVersion is the normative FibTitan control protocol version.
	ProtocolVersion = 4

	// MaxSupportedIndex is the maximum Fibonacci index supported by the oracle (2.5 * 10^18).
	MaxSupportedIndex uint64 = 2_500_000_000_000_000_000
	// MaxBitlen is the maximum supported bit length (2^61).
	MaxBitlen uint64 = 1 << 61

	// MinChallengePrimes is the strict lower bound on interactive 63-bit challenge primes.
	MinChallengePrimes = 16
	// MaxChallengePrimes is the strict upper bound on interactive 63-bit challenge primes.
	MaxChallengePrimes = 32
	// DefaultChallengePrimes is the default count of interactive 63-bit challenge primes.
	DefaultChallengePrimes = 16

	// MinChallengePrime is the inclusive lower bound (2^62) of challenge primes.
	MinChallengePrime uint64 = 1 << 62
	// MaxChallengePrimeExclusive is the exclusive upper bound (2^63) of challenge primes.
	MaxChallengePrimeExclusive uint64 = 1 << 63

	// StepWitnessPrimeM1 is the primary step-witness prime (2^63 - 25).
	StepWitnessPrimeM1 uint64 = (1 << 63) - 25
	// StepWitnessPrimeM2 is the secondary step-witness prime (2^62 - 57).
	StepWitnessPrimeM2 uint64 = (1 << 62) - 57

	log2PhiHi          uint64 = 0xb1b9d68a8e53425d
	log2PhiLo          uint64 = 0xe48fc7426f0c4428
	fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a

	boundaryDomain     = "FIBTITAN-BOUNDARY-V1"
	boundaryLimbWindow = 8
	minMerkleChunk     = uint64(1 << 20)
	maxMerkleChunk     = uint64(64 << 20)
	binetPrec          = 832

	ln2Hex          = "0x.b17217f7d1cf79abc9e3b39803f2f6af40f343267298b62d8a0d175b8baafa2be7b876206debac98559552fb4afa1b10ed2eae35c138214427573b291169b8253e96ca16224ae8c51acbda11317c387eb9ea9bc3b136603b256fa0ec7657f74b72ce87b19d6548cbp+0"
	log2PhiHex      = "0x.b1b9d68a8e53425de48fc7426f0c442820d63c23e0c56cb09b14c6aff5c5ce4eca8130f6a8cdaf54d6a4f85ab021bbe6502f5184485975552a6bd6e0c435558617ef18dedaf5e87e546b89a12de145a903f6ab24ef11ebd1abe84f6217aaa2ce42df204945d79728p+0"
	halfLog2FiveHex = "0x.949a784bcd1b8afe492bf6ff4dafdb4cd96c55fe37b3ad4e91b6ac8082e7859d06650fde9dd51f3a3e24beab63ad0bd61435ee480565ca54cff162cd4f603381f64f96c17d9b5d4dfee6c26b8f8c9bd0385e5f901cc2d1ac8e8f75775109530b8658c6dfea3eed71p+1"
)

var (
	sinclair7Bases = [7]uint64{2, 325, 9375, 28178, 450775, 9780504, 1795265022}

	// ForbiddenPrimes lists the 42 fixed NTT and witness primes excluded from interactive challenges.
	ForbiddenPrimes = [42]uint64{
		18446744069414584321,
		18446744056529682433,
		2305843009213693951,
		6597069766657,
		39582418599937,
		46179488366593,
		50577534877697,
		79164837199873,
		96757023244289,
		171523813933057,
		215504279044097,
		217703302299649,
		255086697644033,
		263882790666241,
		310062279032833,
		321057395310593,
		340848604610561,
		409018325532673,
		420013441810433,
		435406604599297,
		448600744132609,
		474989023199233,
		505775348776961,
		560750930165761,
		600333348765697,
		659706976665601,
		699289395265537,
		815837627809793,
		837827860365313,
		864216139431937,
		868614185943041,
		910395627798529,
		1013749720809473,
		1022545813831681,
		1086317488242689,
		1108307720798209,
		18446742974197923841,
		18446743038622433281,
		1000000007,
		StepWitnessPrimeM1,
		StepWitnessPrimeM2,
		18446744073709551557,
	}

	binetOnce       sync.Once
	ln2Const        *big.Float
	log2PhiConst    *big.Float
	halfLog2FiveVal *big.Float
)

// TitanCertificate holds the TitanCert v1 / v1.1 / v1.2 cryptographic execution
// integrity attestation, wire-identical to GPU/internal/oracle.TitanCertificate.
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

// ExactBitlen computes the exact bit length of F(n) for all n in [0, MaxSupportedIndex]
// using 128-bit fixed-point arithmetic (zero float64).
func ExactBitlen(n uint64) uint64 {
	switch n {
	case 0:
		return 0
	case 1, 2:
		return 1
	case 3:
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, q0 := bits.Mul64(n, log2PhiLo)
	w1, c1 := bits.Add64(p1, q1, 0)
	w2 := p2 + c1
	_, b0 := bits.Sub64(q0, fracHalfLog2FiveLo, 0)
	_, b1 := bits.Sub64(w1, fracHalfLog2FiveHi, b0)
	return w2 - b1
}

// IsPrime64 deterministically tests primality for any 64-bit unsigned integer
// using a small-prime pre-sieve and the 7-base Sinclair Miller-Rabin set.
func IsPrime64(n uint64) bool {
	if n < 2 {
		return false
	}
	if smallPrime, decided := checkSmallPrimes(n); decided {
		return smallPrime
	}
	if n < 59*59 {
		return true
	}

	s := bits.TrailingZeros64(n - 1)
	d := (n - 1) >> (uint(s) & 0x3f)
	m := newMont64Base(n)
	negOneMont := n - m.r1
	base2Mont := addMod64(m.r1, m.r1, n)
	if !passesMillerRabinBaseMont(m, base2Mont, d, s, negOneMont) {
		return false
	}
	_, m.r2 = bits.Div64(m.r1, 0, n)
	for _, a := range sinclair7Bases[1:] {
		base := a
		if base >= n {
			base %= n
			if base == 0 {
				continue
			}
		}
		if !passesMillerRabinBaseMont(m, m.mul(base, m.r2), d, s, negOneMont) {
			return false
		}
	}
	return true
}

func checkSmallPrimes(n uint64) (isPrime, decided bool) {
	if n&1 == 0 {
		return n == 2, true
	}
	if n <= 53 {
		switch n {
		case 3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53:
			return true, true
		default:
			return false, true
		}
	}
	if dividesSmallPrimeLo(n) || dividesSmallPrimeHi(n) {
		return false, true
	}
	return false, false
}

func dividesSmallPrimeLo(n uint64) bool {
	return n%3 == 0 || n%5 == 0 || n%7 == 0 || n%11 == 0 ||
		n%13 == 0 || n%17 == 0 || n%19 == 0 || n%23 == 0
}

func dividesSmallPrimeHi(n uint64) bool {
	return n%29 == 0 || n%31 == 0 || n%37 == 0 || n%41 == 0 ||
		n%43 == 0 || n%47 == 0 || n%53 == 0
}

func passesMillerRabinBaseMont(m mont64, baseMont, d uint64, s int, negOneMont uint64) bool {
	x := m.pow(baseMont, d)
	if x == m.r1 || x == negOneMont {
		return true
	}
	for range s - 1 {
		x = m.mul(x, x)
		if x == negOneMont {
			return true
		}
	}
	return false
}

// IsForbiddenPrime reports whether p belongs to the 42 fixed NTT/witness forbidden primes.
func IsForbiddenPrime(p uint64) bool {
	return slices.Contains(ForbiddenPrimes[:], p)
}

// ValidateChallengePrime reports whether p is a valid 63-bit prime in [2^62, 2^63) outside ForbiddenPrimes.
func ValidateChallengePrime(p uint64) bool {
	if p < MinChallengePrime || p >= MaxChallengePrimeExclusive {
		return false
	}
	if IsForbiddenPrime(p) {
		return false
	}
	return IsPrime64(p)
}

// DrawChallengePrimes samples count distinct 63-bit challenge primes from crypto/rand.Reader.
func DrawChallengePrimes(count int) ([]uint64, error) {
	return DrawChallengePrimesFrom(rand.Reader, count)
}

// DrawChallengePrimesFrom samples count distinct 63-bit challenge primes in
// [2^62, 2^63) outside ForbiddenPrimes from rng.
func DrawChallengePrimesFrom(rng io.Reader, count int) ([]uint64, error) {
	if rng == nil {
		return nil, errors.New("oracle: nil random reader")
	}
	if count < MinChallengePrimes || count > MaxChallengePrimes {
		return nil, fmt.Errorf("oracle: challenge prime count %d not in [%d,%d]", count, MinChallengePrimes, MaxChallengePrimes)
	}

	primes := make([]uint64, 0, count)
	var buf [512]byte
	for len(primes) < count {
		if _, err := io.ReadFull(rng, buf[:]); err != nil {
			return nil, fmt.Errorf("oracle: read random bytes: %w", err)
		}
		for off := 0; off < len(buf) && len(primes) < count; off += 8 {
			v := binary.LittleEndian.Uint64(buf[off : off+8])
			cand := (v & ((uint64(1) << 62) - 1)) | MinChallengePrime | 1
			if ValidateChallengePrime(cand) && !slices.Contains(primes, cand) {
				primes = append(primes, cand)
			}
		}
	}
	return primes, nil
}

// FastDoublingModUint64 computes (F(n) mod mod, F(n+1) mod mod) without overflow
// for any uint64 modulus, using 64-bit Montgomery multiplication for odd moduli.
func FastDoublingModUint64(n, mod uint64) (fn, fn1 uint64) {
	if mod <= 1 {
		return 0, 0
	}
	if mod&1 == 1 {
		return fastDoublingModOddMont(n, mod)
	}
	a, b := uint64(0), uint64(1)
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		twoB := addMod64(b, b, mod)
		twoBMinusA := subMod64(twoB, a, mod)
		c := mulMod64(a, twoBMinusA, mod)
		d := addMod64(mulMod64(a, a, mod), mulMod64(b, b, mod), mod)
		if (n>>(uint(i)&0x3f))&1 != 0 {
			a = d
			b = addMod64(c, d, mod)
		} else {
			a = c
			b = d
		}
	}
	return a, b
}

func fastDoublingModOddMont(n, mod uint64) (fn, fn1 uint64) {
	m := newMont64Base(mod)
	a := uint64(0)
	b := m.r1
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		twoB := addMod64(b, b, mod)
		twoBMinusA := subMod64(twoB, a, mod)
		c := m.mul(a, twoBMinusA)
		d := addMod64(m.mul(a, a), m.mul(b, b), mod)
		if (n>>(uint(i)&0x3f))&1 != 0 {
			a = d
			b = addMod64(c, d, mod)
		} else {
			a = c
			b = d
		}
	}
	return m.mul(a, 1), m.mul(b, 1)
}

// CheckCassiniModM1 verifies Cassini's identity modulo StepWitnessPrimeM1:
// F(n+1)^2 - F(n+1)*F(n) - F(n)^2 == (-1)^n (mod M1).
func CheckCassiniModM1(n, fnModM1, fn1ModM1 uint64) bool {
	p := StepWitnessPrimeM1
	a := fnModM1 % p
	b := fn1ModM1 % p
	b2 := mulMod64(b, b, p)
	ab := mulMod64(a, b, p)
	a2 := mulMod64(a, a, p)
	lhs := subMod64(subMod64(b2, ab, p), a2, p)
	want := uint64(1)
	if n&1 != 0 {
		want = p - 1
	}
	return lhs == want
}

// FastDoublingMod2Pow64W computes F(n) mod 2^(64*words) as a little-endian
// slice of uint64 limbs.
func FastDoublingMod2Pow64W(n uint64, words int) []uint64 {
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
	out := make([]uint64, words)
	copy(out, a)
	return out
}

// VerifyTopLimbsBinet validates topLimbs against exact values (n <= 93) or
// 832-bit high-precision Binet bounds for n in [94, MaxSupportedIndex].
func VerifyTopLimbsBinet(n, bitlen uint64, topLimbs []uint64) error {
	if n > MaxSupportedIndex {
		return fmt.Errorf("oracle: index %d exceeds max %d", n, MaxSupportedIndex)
	}
	wantBitlen := ExactBitlen(n)
	if bitlen != wantBitlen {
		return fmt.Errorf("oracle: bitlen %d != exact %d", bitlen, wantBitlen)
	}
	if n == 0 {
		if len(topLimbs) != 0 {
			return errors.New("oracle: non-empty top limbs for F(0)")
		}
		return nil
	}
	if n <= 93 {
		want := FastDoublingMod2Pow64W(n, 1)[0]
		if len(topLimbs) != 1 || topLimbs[0] != want {
			return fmt.Errorf("oracle: exact top limb mismatch for F(%d)", n)
		}
		return nil
	}

	totalLimbs := limbsCount(bitlen)
	if len(topLimbs) == 0 || len(topLimbs) > boundaryLimbWindow || uint64(len(topLimbs)) > totalLimbs {
		return fmt.Errorf("oracle: invalid top limbs count %d for total limbs %d", len(topLimbs), totalLimbs)
	}
	expectedTopBits := bitlen - 64*(totalLimbs-1)
	if uint64(bits.Len64(topLimbs[len(topLimbs)-1])&0x7f) != expectedTopBits {
		return errors.New("oracle: top limb bit length mismatch")
	}

	return checkBinetHighPrecision(n, bitlen, totalLimbs, topLimbs)
}

func checkBinetHighPrecision(n, bitlen, totalLimbs uint64, topLimbs []uint64) error {
	initBinetConstants()

	nFloat := new(big.Float).SetPrec(binetPrec).SetUint64(n)
	log2Val := new(big.Float).SetPrec(binetPrec).Mul(nFloat, log2PhiConst)
	log2Val.Sub(log2Val, halfLog2FiveVal)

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
			return fmt.Errorf("oracle: top limbs do not match exact Binet value for F(%d)", n)
		}
		return nil
	}

	eps := new(big.Float).SetPrec(binetPrec).SetMantExp(new(big.Float).SetPrec(binetPrec).SetUint64(1), -120)
	loInt, _ := new(big.Float).SetPrec(binetPrec).Sub(scaled, eps).Int(nil)
	hiInt, _ := new(big.Float).SetPrec(binetPrec).Add(scaled, eps).Int(nil)
	if gotInt.Cmp(loInt) < 0 || gotInt.Cmp(hiInt) > 0 {
		return fmt.Errorf("oracle: top limbs outside Binet enclosure for F(%d)", n)
	}
	return nil
}

func initBinetConstants() {
	binetOnce.Do(func() {
		ln2Const = mustParseBigFloatHex(ln2Hex)
		log2PhiConst = mustParseBigFloatHex(log2PhiHex)
		halfLog2FiveVal = mustParseBigFloatHex(halfLog2FiveHex)
	})
}

func mustParseBigFloatHex(s string) *big.Float {
	f, _, err := big.ParseFloat(s, 0, binetPrec, big.ToNearestEven)
	if err != nil {
		panic(fmt.Sprintf("oracle: invalid hex constant: %v", err))
	}
	return f
}

func exp2BigFloat(frac *big.Float) *big.Float {
	const reduceShift = 10
	x := new(big.Float).SetPrec(binetPrec).Mul(frac, ln2Const)
	y := new(big.Float).SetPrec(binetPrec).SetMantExp(x, -reduceShift)

	sum := new(big.Float).SetPrec(binetPrec).SetUint64(1)
	term := new(big.Float).SetPrec(binetPrec).SetUint64(1)
	denom := new(big.Float).SetPrec(binetPrec)
	for k := uint64(1); k <= 80; k++ {
		term.Mul(term, y)
		denom.SetUint64(k)
		term.Quo(term, denom)
		sum.Add(sum, term)
		if term.MantExp(nil) < -binetPrec-16 {
			break
		}
	}
	for range reduceShift {
		sum.Mul(sum, sum)
	}
	return sum
}

// ComputeCertSHA256 computes the canonical SHA-256 transcript digest for
// TitanCert v1, v1.1, or v1.2 (wire-identical to GPU/internal/oracle).
func ComputeCertSHA256(c *TitanCertificate) (string, error) {
	if c == nil {
		return "", errors.New("oracle: nil certificate")
	}
	if c.ProtocolVersion < 0 {
		return "", fmt.Errorf("oracle: negative protocol_version %d", c.ProtocolVersion)
	}
	if err := validateCertVersionFields(c); err != nil {
		return "", err
	}

	domain := CertDomainV1
	switch c.CertVersion {
	case CertVersionV11:
		domain = CertDomainV11
	case CertVersionV12:
		domain = CertDomainV12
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

	if c.CertVersion == CertVersionV11 || c.CertVersion == CertVersionV12 {
		writeTranscriptU64(h, &scratch, c.MerkleChunkBytes)
		writeTranscriptStr(h, &scratch, c.MerkleRootSHA256)
		writeTranscriptU64(h, &scratch, *c.PeakDiskBytes)
		writeTranscriptU64(h, &scratch, *c.RAMPeakBytes)
		writeTranscriptU64(h, &scratch, *c.ElapsedMS)
		writeTranscriptU64(h, &scratch, *c.LocalCUCost)
	}
	if c.CertVersion == CertVersionV12 {
		writeV12CertTranscript(h, &scratch, c)
	}
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0])), nil
}

func writeV12CertTranscript(h hash.Hash, scratch *[8]byte, c *TitanCertificate) {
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

// SealCert applies default version/protocol fields if unset, validates
// structural invariants, and populates c.CertSHA256.
func SealCert(c *TitanCertificate) error {
	if c == nil {
		return errors.New("oracle: nil certificate")
	}
	if c.CertVersion == "" {
		switch {
		case hasAnyV12Field(c):
			c.CertVersion = CertVersionV12
		case hasAnyV11Field(c):
			c.CertVersion = CertVersionV11
		default:
			c.CertVersion = CertVersionV1
		}
	}
	if c.ProtocolVersion == 0 {
		c.ProtocolVersion = ProtocolVersion
	}
	digest, err := ComputeCertSHA256(c)
	if err != nil {
		return err
	}
	c.CertSHA256 = digest
	return nil
}

// MarshalCertJSON serializes c into compact JSON while enforcing MaxCertJSONBytes
// (4096 B for v1, v1.1, and v1.2 lucas) or MaxCertPairJSONBytes (6144 B for v1.2 pair).
func MarshalCertJSON(c *TitanCertificate) ([]byte, error) {
	if c == nil {
		return nil, errors.New("oracle: nil certificate")
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	maxBytes := MaxCertJSONBytes
	if c.CertVersion == CertVersionV12 && c.Sequence == SequencePair {
		maxBytes = MaxCertPairJSONBytes
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("oracle: serialized certificate %d bytes exceeds %d", len(raw), maxBytes)
	}
	return raw, nil
}

// UnmarshalCertJSON decodes a TitanCertificate JSON payload strictly
// (disallowing unknown fields, forbidden version/sequence keys, and trailing JSON tokens).
func UnmarshalCertJSON(raw []byte) (*TitanCertificate, error) {
	if len(raw) > MaxCertFileBytes {
		return nil, fmt.Errorf("oracle: certificate payload %d bytes exceeds %d", len(raw), MaxCertFileBytes)
	}
	var cert TitanCertificate
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cert); err != nil {
		return nil, fmt.Errorf("oracle: decode certificate JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("oracle: unexpected trailing data after certificate JSON")
	}
	if err := validateRawCertJSONKeys(raw, &cert); err != nil {
		return nil, err
	}
	return &cert, nil
}

// VerifyCertCore performs full fail-closed cryptographic and algebraic
// verification of a TitanCertificate (v1 or v1.1 core invariants).
func VerifyCertCore(c *TitanCertificate) error {
	if c == nil {
		return errors.New("oracle: nil certificate")
	}
	if err := validateCertVersionFields(c); err != nil {
		return err
	}
	if err := validateCertMetadata(c); err != nil {
		return err
	}
	if err := validateCertBoundaries(c); err != nil {
		return err
	}
	if err := validateCertChallenges(c); err != nil {
		return err
	}

	expectedSHA, err := ComputeCertSHA256(c)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(c.CertSHA256), []byte(expectedSHA)) != 1 {
		return errors.New("oracle: cert_sha256 mismatch")
	}
	if _, mErr := MarshalCertJSON(c); mErr != nil {
		return mErr
	}
	if c.Ed25519Pubkey != "" {
		return VerifyCertificateEd25519(c, nil)
	}
	return nil
}

func validateCertMetadata(c *TitanCertificate) error {
	if c.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("oracle: unsupported protocol_version %d", c.ProtocolVersion)
	}
	if c.Engine == "" || c.Regime == "" {
		return errors.New("oracle: empty engine or regime")
	}
	if c.N > MaxSupportedIndex {
		return fmt.Errorf("oracle: index %d exceeds max %d", c.N, MaxSupportedIndex)
	}
	if c.SciPrecision < 1 || c.SciPrecision > 34 {
		return errors.New("oracle: invalid sci or sci_precision")
	}
	if !isLowerHexOfLen(c.CertSHA256, 64) {
		return errors.New("oracle: invalid hex digest in certificate")
	}
	if !c.ParentCassiniOK || !c.StepModOK {
		return errors.New("oracle: witness flags parent_cassini_ok and step_mod_ok must be true")
	}
	if hasFibSection(c) {
		if err := validateFibMetadata(c); err != nil {
			return err
		}
	}
	if hasLucasSection(c) {
		return validateLucasMetadata(c)
	}
	return nil
}

func validateFibMetadata(c *TitanCertificate) error {
	if c.Sci == "" {
		return errors.New("oracle: invalid sci or sci_precision")
	}
	if !isLowerHexOfLen(c.FIBCSHA256, 64) || !isLowerHexOfLen(c.BoundarySHA256, 64) {
		return errors.New("oracle: invalid hex digest in certificate")
	}
	wantBitlen := ExactBitlen(c.N)
	if c.Bitlen != wantBitlen {
		return fmt.Errorf("oracle: bitlen %d != exact %d", c.Bitlen, wantBitlen)
	}
	wantLimbs := limbsCount(wantBitlen)
	if c.Limbs != wantLimbs {
		return fmt.Errorf("oracle: limbs %d != expected %d", c.Limbs, wantLimbs)
	}
	return nil
}

func validateCertBoundaries(c *TitanCertificate) error {
	if hasFibSection(c) {
		if err := validateFibBoundaries(c); err != nil {
			return err
		}
	}
	if hasLucasSection(c) {
		return validateLucasBoundaries(c)
	}
	return nil
}

func validateFibBoundaries(c *TitanCertificate) error {
	expectedWindow := min(c.Limbs, boundaryLimbWindow)
	if uint64(len(c.LowLimbs)) != expectedWindow || uint64(len(c.TopLimbs)) != expectedWindow {
		return fmt.Errorf("oracle: boundary limbs length mismatch for L=%d", c.Limbs)
	}
	if c.Limbs > 0 && c.Limbs <= boundaryLimbWindow {
		if !slices.Equal(c.LowLimbs, c.TopLimbs) {
			return errors.New("oracle: low_limbs and top_limbs must match when L <= 8")
		}
	} else if c.Limbs > boundaryLimbWindow && c.Limbs < 2*boundaryLimbWindow {
		overlap := int((2*boundaryLimbWindow - c.Limbs) & 0xf)
		if !slices.Equal(c.LowLimbs[boundaryLimbWindow-overlap:], c.TopLimbs[:overlap]) {
			return errors.New("oracle: low_limbs and top_limbs overlap mismatch")
		}
	}

	wantBoundary := boundarySHA256(c.N, c.Bitlen, c.Limbs, c.LowLimbs, c.TopLimbs)
	if subtle.ConstantTimeCompare([]byte(c.BoundarySHA256), []byte(wantBoundary)) != 1 {
		return errors.New("oracle: boundary_sha256 mismatch")
	}

	if len(c.LowLimbs) > 0 {
		wantLow := FastDoublingMod2Pow64W(c.N, len(c.LowLimbs))
		if !slices.Equal(c.LowLimbs, wantLow) {
			return errors.New("oracle: low_limbs do not match F(n) mod 2^(64*w)")
		}
	}
	return VerifyTopLimbsBinet(c.N, c.Bitlen, c.TopLimbs)
}

func validateCertChallenges(c *TitanCertificate) error {
	count := len(c.ChallengePrimes)
	if count < MinChallengePrimes || count > MaxChallengePrimes {
		return fmt.Errorf("oracle: challenge_primes count %d not in [%d,%d]", count, MinChallengePrimes, MaxChallengePrimes)
	}
	checkFib := hasFibSection(c)
	checkLucas := hasLucasSection(c)
	if checkFib && len(c.Residues) != count {
		return fmt.Errorf("oracle: residues count %d != challenge_primes count %d", len(c.Residues), count)
	}
	if checkLucas && len(c.LucasResidues) != count {
		return fmt.Errorf("oracle: lucas_residues count %d != challenge_primes count %d", len(c.LucasResidues), count)
	}
	for i, p := range c.ChallengePrimes {
		if !ValidateChallengePrime(p) {
			return fmt.Errorf("oracle: invalid challenge prime at index %d", i)
		}
		if slices.Contains(c.ChallengePrimes[:i], p) {
			return fmt.Errorf("oracle: duplicate challenge prime at index %d", i)
		}
		wantFn, wantFn1 := FastDoublingModUint64(c.N, p)
		if checkFib && c.Residues[i] != wantFn {
			return fmt.Errorf("oracle: modular residue mismatch at index %d", i)
		}
		if checkLucas {
			wantLn := subMod64(addMod64(wantFn1, wantFn1, p), wantFn, p)
			if c.LucasResidues[i] != wantLn {
				return fmt.Errorf("oracle: lucas modular residue mismatch at index %d", i)
			}
			if !CheckPellIdentityMod(c.N, wantFn, c.LucasResidues[i], p) {
				return fmt.Errorf("oracle: pell identity failed at index %d", i)
			}
		}
	}
	return nil
}

func validateCertVersionFields(c *TitanCertificate) error {
	switch c.CertVersion {
	case CertVersionV1:
		if hasAnyV11Field(c) || hasAnyV12Field(c) {
			return errors.New("oracle: v1.1/v1.2 fields are forbidden on titancert-v1")
		}
		return nil
	case CertVersionV11:
		if hasAnyV12Field(c) {
			return errors.New("oracle: v1.2 fields are forbidden on titancert-v1.1")
		}
		if c.PeakDiskBytes == nil || c.RAMPeakBytes == nil || c.ElapsedMS == nil || c.LocalCUCost == nil {
			return errors.New("oracle: titancert-v1.1 requires all 4 execution stat pointers")
		}
		return validateV11OptionalPairs(c)
	case CertVersionV12:
		return validateV12VersionFields(c)
	default:
		return fmt.Errorf("oracle: unsupported cert_version %q", c.CertVersion)
	}
}

func validateV11OptionalPairs(c *TitanCertificate) error {
	hasChunk := c.MerkleChunkBytes != 0
	hasRoot := c.MerkleRootSHA256 != ""
	if hasChunk != hasRoot {
		return errors.New("oracle: partial merkle_chunk_bytes/merkle_root_sha256 pair")
	}
	if hasChunk {
		if !isValidMerkleChunkBytes(c.MerkleChunkBytes) || !isLowerHexOfLen(c.MerkleRootSHA256, 64) {
			return errors.New("oracle: invalid merkle_chunk_bytes or merkle_root_sha256")
		}
	}
	return validateEd25519OptionalPair(c)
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

func isValidMerkleChunkBytes(v uint64) bool {
	return v >= minMerkleChunk && v <= maxMerkleChunk && bits.OnesCount64(v) == 1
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

func limbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return ((bitlen - 1) / 64) + 1
}

func boundarySHA256(n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(boundaryDomain))
	var scratch [8]byte
	writeTranscriptU64(h, &scratch, n)
	writeTranscriptU64(h, &scratch, bitlen)
	writeTranscriptU64(h, &scratch, limbs)
	writeTranscriptU64Slice(h, &scratch, lowLimbs)
	writeTranscriptU64Slice(h, &scratch, topLimbs)
	var sum [sha256.Size]byte
	return hex.EncodeToString(h.Sum(sum[:0]))
}

func limbsToBigInt(limbs []uint64) *big.Int {
	be := make([]byte, len(limbs)*8)
	for i, w := range limbs {
		off := (len(limbs) - 1 - i) * 8
		binary.BigEndian.PutUint64(be[off:off+8], w)
	}
	return new(big.Int).SetBytes(be)
}

func mulMod64(a, b, mod uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, mod)
	return rem
}

func addMod64(a, b, mod uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 || sum >= mod {
		sum -= mod
	}
	return sum
}

func subMod64(a, b, mod uint64) uint64 {
	if a >= b {
		return a - b
	}
	return mod - (b - a)
}

type mont64 struct {
	p    uint64
	nInv uint64
	r1   uint64
	r2   uint64
}

func newMont64Base(p uint64) mont64 {
	inv := p
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	inv *= 2 - p*inv
	_, r1 := bits.Div64(1, 0, p)
	return mont64{p: p, nInv: -inv, r1: r1}
}

func (m mont64) mul(a, b uint64) uint64 {
	tHi, tLo := bits.Mul64(a, b)
	q := tLo * m.nInv
	mpHi, mpLo := bits.Mul64(q, m.p)
	_, c := bits.Add64(tLo, mpLo, 0)
	u, carry := bits.Add64(tHi, mpHi, c)
	if carry != 0 || u >= m.p {
		u -= m.p
	}
	return u
}

func (m mont64) pow(baseMont, exp uint64) uint64 {
	res := m.r1
	cur := baseMont
	for exp > 0 {
		if exp&1 != 0 {
			res = m.mul(res, cur)
		}
		cur = m.mul(cur, cur)
		exp >>= 1
	}
	return res
}

func addModW(dst, x, y []uint64) {
	var carry uint64
	for i := range dst {
		dst[i], carry = bits.Add64(x[i], y[i], carry)
	}
}

func subModW(dst, x, y []uint64) {
	var borrow uint64
	for i := range dst {
		dst[i], borrow = bits.Sub64(x[i], y[i], borrow)
	}
}

func mulModW(dst, x, y []uint64) {
	clear(dst)
	w := len(dst)
	if w == 0 {
		return
	}
	_ = x[w-1]
	_ = y[w-1]
	_ = dst[w-1]
	for i := range w {
		xi := x[i]
		if xi == 0 {
			continue
		}
		var carry uint64
		for j := 0; i+j < w; j++ {
			hi, lo := bits.Mul64(xi, y[j])
			s1, c1 := bits.Add64(dst[i+j], lo, 0)
			s2, c2 := bits.Add64(s1, carry, 0)
			dst[i+j] = s2
			carry = hi + c1 + c2
		}
	}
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

package config

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"
)

const (
	// DefaultChallengePrimes is the default count of interactive 63-bit challenge primes.
	DefaultChallengePrimes = 16
	// MinChallengePrimes is the minimum allowed count of challenge primes.
	MinChallengePrimes = 16
	// MaxChallengePrimes is the maximum allowed count of challenge primes.
	MaxChallengePrimes = 32
	// MinMerkleChunkBytes is the minimum allowed RFC 6962 Merkle chunk size (1 MiB).
	MinMerkleChunkBytes uint64 = 1 << 20
	// DefaultMerkleChunkBytes is the default RFC 6962 Merkle chunk size (16 MiB).
	DefaultMerkleChunkBytes uint64 = 16 << 20
	// MaxMerkleChunkBytes is the maximum allowed RFC 6962 Merkle chunk size (64 MiB).
	MaxMerkleChunkBytes uint64 = 64 << 20
)

// ParseMerkleChunkSize parses a Merkle chunk size specification matching GPU's
// fibtitan CLI: "0" disables Merkle, or a power of two in [1 MiB, 64 MiB]
// written as bytes, "<N>M", or "<N>MiB".
func ParseMerkleChunkSize(raw string) (uint64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "0" {
		return 0, nil
	}
	var bytesVal uint64
	upper := strings.ToUpper(trimmed)
	switch {
	case strings.HasSuffix(upper, "MIB"):
		n, err := strconv.ParseUint(trimmed[:len(trimmed)-3], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid merkle chunk size %q", raw)
		}
		bytesVal = n << 20
	case strings.HasSuffix(upper, "M"):
		n, err := strconv.ParseUint(trimmed[:len(trimmed)-1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid merkle chunk size %q", raw)
		}
		bytesVal = n << 20
	default:
		n, err := strconv.ParseUint(trimmed, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid merkle chunk size %q", raw)
		}
		bytesVal = n
	}

	if bytesVal < MinMerkleChunkBytes || bytesVal > MaxMerkleChunkBytes || bits.OnesCount64(bytesVal) != 1 {
		return 0, fmt.Errorf("merkle chunk size %q must be 0 or a power of 2 in [1M, 64M]", raw)
	}
	return bytesVal, nil
}

// IsCryptoActive reports whether calculation should emit or compare a TitanCert.
func (c AppConfig) IsCryptoActive() bool {
	return c.CertOut != "" || c.CompareCertPath != "" || c.SignKey != ""
}

// EffectiveChallengePrimes returns the validated challenge prime count,
// defaulting to DefaultChallengePrimes (16) when unset.
func (c AppConfig) EffectiveChallengePrimes() int {
	if c.ChallengePrimes <= 0 {
		return DefaultChallengePrimes
	}
	return c.ChallengePrimes
}

// EffectiveMerkleChunkBytes resolves the RFC 6962 Merkle chunk size in bytes.
// When -merkle-chunk was explicitly set, its parsed value is honored (0 disables).
// Otherwise, it defaults to DefaultMerkleChunkBytes (16 MiB) when -cert-out,
// -compare-cert, or -merkle-root is active, and 0 otherwise.
func (c AppConfig) EffectiveMerkleChunkBytes() uint64 {
	if c.MerkleChunkExplicit || c.MerkleChunk != "" {
		v, err := ParseMerkleChunkSize(c.MerkleChunk)
		if err != nil {
			return 0
		}
		return v
	}
	if c.CertOut != "" || c.CompareCertPath != "" || c.ExpectedMerkleRoot != "" {
		return DefaultMerkleChunkBytes
	}
	return 0
}

func (c AppConfig) validateTUIConflicts(add func(string, ...any)) {
	if c.IsListMode() {
		add("--tui is incompatible with --list / --range: the TUI dashboard computes a single F(N)")
	}
	if strings.EqualFold(strings.TrimSpace(c.Format), FormatBin) {
		add("--tui is incompatible with --format bin: the TUI dashboard renders interactive UI")
	}
	if c.OutputFile != "" {
		add("--tui is incompatible with --output: the TUI dashboard does not save results to a file")
	}
	if c.EffectiveSequence() == SequencePair {
		add("--tui is incompatible with --sequence pair: the TUI dashboard renders a single value")
	}
}

func (c AppConfig) validateCryptoFlags(add func(string, ...any)) {
	c.validateCryptoValues(add)
	c.validateCryptoFlagCombos(add)
}

func (c AppConfig) validateCryptoValues(add func(string, ...any)) {
	if c.ChallengePrimes != 0 && (c.ChallengePrimes < MinChallengePrimes || c.ChallengePrimes > MaxChallengePrimes) {
		add("challenge-primes must be between %d and %d: %d", MinChallengePrimes, MaxChallengePrimes, c.ChallengePrimes)
	}
	if c.MerkleChunk != "" {
		if _, err := ParseMerkleChunkSize(c.MerkleChunk); err != nil {
			add("%v", err)
		}
	}
	if c.ExpectedMerkleRoot != "" && !isLowerHex64(c.ExpectedMerkleRoot) {
		add("merkle-root must be 64 lowercase hexadecimal characters: %q", c.ExpectedMerkleRoot)
	}
}

func (c AppConfig) validateCryptoFlagCombos(add func(string, ...any)) {
	hasCertOrCompare := c.CertOut != "" || c.CompareCertPath != ""
	if c.TUI && (c.VerifyPath != "" || hasCertOrCompare) {
		add("--tui is incompatible with --verify, --cert-out, and --compare-cert")
	}
	if c.IsListMode() && hasCertOrCompare {
		add("--list / --range is incompatible with --cert-out and --compare-cert")
	}
	if c.SignKey != "" && !hasCertOrCompare {
		add("--sign-key requires --cert-out or --compare-cert")
	}
	if (c.VerifyPubkey != "" || c.RequireEd25519) && c.VerifyPath == "" && c.CompareCertPath == "" {
		add("--verify-pubkey and --require-ed25519 require --verify or --compare-cert")
	}
	if c.ExpectedMerkleRoot != "" && c.VerifyPath == "" {
		add("--merkle-root requires --verify")
	}
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		ch := s[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

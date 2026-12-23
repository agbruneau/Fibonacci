package config

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseMerkleChunkSize(t *testing.T) {
	t.Parallel()

	valid := map[string]uint64{
		"":         0,
		"0":        0,
		"1M":       1 << 20,
		"16m":      16 << 20,
		"16MiB":    16 << 20,
		"64M":      64 << 20,
		"16777216": 16 << 20,
	}
	for raw, want := range valid {
		got, err := ParseMerkleChunkSize(raw)
		if err != nil {
			t.Errorf("ParseMerkleChunkSize(%q) unexpected error: %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ParseMerkleChunkSize(%q) = %d, want %d", raw, got, want)
		}
	}

	invalid := []string{"3M", "512K", "128M", "abc", "abcM", "abcMiB", "1024", "-1M"}
	for _, raw := range invalid {
		if _, err := ParseMerkleChunkSize(raw); err == nil {
			t.Errorf("ParseMerkleChunkSize(%q) expected error, got nil", raw)
		}
	}
}

func TestCryptoConfigHelpersAndValidation(t *testing.T) {
	t.Parallel()

	algos := []string{"fast", "matrix", "fft"}

	// Default: crypto inactive, merkle chunk 0, challenge primes 16
	cfg, err := ParseConfig("fibcalc", []string{"-n", "100", "-algo", "fast"}, &bytes.Buffer{}, algos)
	if err != nil {
		t.Fatalf("ParseConfig default: %v", err)
	}
	if cfg.IsCryptoActive() {
		t.Error("expected IsCryptoActive=false by default")
	}
	if cfg.EffectiveMerkleChunkBytes() != 0 {
		t.Errorf("expected default merkle chunk 0, got %d", cfg.EffectiveMerkleChunkBytes())
	}
	if cfg.EffectiveChallengePrimes() != DefaultChallengePrimes {
		t.Errorf("expected default challenge primes 16, got %d", cfg.EffectiveChallengePrimes())
	}

	// With -cert-out: defaults to 16M merkle chunk
	cfgCert, err := ParseConfig("fibcalc", []string{"-n", "100", "-algo", "fast", "-cert-out", "out.cert.json"}, &bytes.Buffer{}, algos)
	if err != nil {
		t.Fatalf("ParseConfig -cert-out: %v", err)
	}
	if !cfgCert.IsCryptoActive() || cfgCert.EffectiveMerkleChunkBytes() != DefaultMerkleChunkBytes {
		t.Errorf("cert-out config active=%v merkle=%d", cfgCert.IsCryptoActive(), cfgCert.EffectiveMerkleChunkBytes())
	}

	// Explicit -merkle-chunk 0 overrides default
	cfgNoMerkle, err := ParseConfig("fibcalc", []string{"-n", "100", "-algo", "fast", "-cert-out", "out.cert.json", "-merkle-chunk", "0"}, &bytes.Buffer{}, algos)
	if err != nil {
		t.Fatalf("ParseConfig -merkle-chunk 0: %v", err)
	}
	if cfgNoMerkle.EffectiveMerkleChunkBytes() != 0 {
		t.Errorf("explicit -merkle-chunk 0 got %d", cfgNoMerkle.EffectiveMerkleChunkBytes())
	}

	// EffectiveChallengePrimes when 0
	var zeroCfg AppConfig
	if zeroCfg.EffectiveChallengePrimes() != DefaultChallengePrimes {
		t.Errorf("zero EffectiveChallengePrimes = %d", zeroCfg.EffectiveChallengePrimes())
	}
	badMerkleCfg := AppConfig{MerkleChunk: "bad"}
	if badMerkleCfg.EffectiveMerkleChunkBytes() != 0 {
		t.Errorf("invalid merkle chunk should resolve to 0")
	}

	// Validation error cases
	badArgSets := [][]string{
		{"-challenge-primes", "8"},
		{"-challenge-primes", "64"},
		{"-merkle-chunk", "3M"},
		{"-verify", "a.fibc", "-merkle-root", "nothex"},
		{"-verify", "a.fibc", "-merkle-root", strings.Repeat("z", 64)},
		{"-tui", "-cert-out", "a.json"},
		{"-tui", "-verify", "a.fibc"},
		{"-list", "10", "-cert-out", "a.json"},
		{"-sign-key", "priv.key"},
		{"-verify-pubkey", "pub.key"},
		{"-require-ed25519"},
		{"-merkle-root", strings.Repeat("a", 64)},
	}
	for _, args := range badArgSets {
		if _, pErr := ParseConfig("fibcalc", args, &bytes.Buffer{}, algos); pErr == nil {
			t.Errorf("ParseConfig(%v) expected validation error, got nil", args)
		}
	}

	// Valid -verify + -merkle-root + -verify-pubkey + -require-ed25519
	validVerifyArgs := []string{
		"-verify", "a.fibc",
		"-merkle-root", strings.Repeat("A", 64),
		"-verify-pubkey", "pub.key",
		"-require-ed25519",
	}
	vCfg, err := ParseConfig("fibcalc", validVerifyArgs, &bytes.Buffer{}, algos)
	if err != nil {
		t.Fatalf("ParseConfig valid verify: %v", err)
	}
	if vCfg.ExpectedMerkleRoot != strings.Repeat("a", 64) {
		t.Errorf("ExpectedMerkleRoot not lowercased: %q", vCfg.ExpectedMerkleRoot)
	}
	if vCfg.EffectiveMerkleChunkBytes() != DefaultMerkleChunkBytes {
		t.Errorf("verify with merkle-root expected default 16M chunk, got %d", vCfg.EffectiveMerkleChunkBytes())
	}
}

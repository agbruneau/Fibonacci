package cli

import (
	"bytes"
	"flag"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/cert"
	"github.com/agbruneau/Fib/CPU/internal/fib"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

func TestFlagSetExact37AndRemovedFlags(t *testing.T) {
	t.Parallel()

	fs := flag.NewFlagSet("fibcalc", flag.ContinueOnError)
	registerFlags(fs, &AppConfig{}, nil)
	var got []string
	fs.VisitAll(func(f *flag.Flag) { got = append(got, f.Name) })
	slices.Sort(got)

	want := []string{
		"algo", "c", "calculate", "cert-out", "challenge-primes", "compare-cert",
		"cpuprofile", "d", "details", "fft-threshold", "format", "gc-control",
		"list", "log-level", "machine", "memory-limit", "memprofile", "merkle-chunk",
		"merkle-root", "n", "o", "output", "precision", "progress-stderr",
		"q", "quiet", "range", "require-ed25519", "sequence", "sign-key",
		"strassen-threshold", "threshold", "timeout", "v", "verbose", "verify",
		"verify-pubkey",
	}
	slices.Sort(want)

	if len(got) != 37 {
		t.Fatalf("FlagSet count = %d, want 37: %v", len(got), got)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("FlagSet mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	removed := []string{
		"-tui", "--tui",
		"-tui-theme", "--tui-theme",
		"-calibrate", "--calibrate",
		"-auto-calibrate", "--auto-calibrate",
		"-calibration-profile", "--calibration-profile",
		"-profile-max-age", "--profile-max-age",
		"-completion", "--completion",
	}
	for _, fl := range removed {
		var errBuf bytes.Buffer
		if _, err := ParseConfig("fibcalc", []string{fl}, &errBuf, nil); err == nil {
			t.Errorf("removed flag %q should be rejected by ParseConfig", fl)
		}
	}

	for _, algo := range []string{"fft", "FFT", "bogus"} {
		var errBuf bytes.Buffer
		if _, err := ParseConfig("fibcalc", []string{"-algo", algo}, &errBuf, nil); err == nil {
			t.Errorf("-algo %q should be rejected", algo)
		}
	}
}

func TestStrictUint64ValidateRulesAndAdaptiveThresholds(t *testing.T) {
	t.Parallel()

	t.Run("strict decimal -n", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			raw  string
			want uint64
		}{
			{"0", 0},
			{"1", 1},
			{"10", 10},
			{"18446744073709551615", math.MaxUint64},
		} {
			cfg, err := ParseConfig("fibcalc", []string{"-n", tc.raw}, &bytes.Buffer{}, nil)
			if err != nil {
				t.Fatalf("-n %q: unexpected error %v", tc.raw, err)
			}
			if cfg.N != tc.want {
				t.Errorf("-n %q: got %d, want %d", tc.raw, cfg.N, tc.want)
			}
		}

		for _, invalid := range []string{
			"", "-5", "+5", " 5 ", "00", "010", "008",
			"0x10", "0X10", "0b10", "0o10", "1_000", "1e9",
			"18446744073709551616", "abc",
		} {
			if _, err := ParseConfig("fibcalc", []string{"-n", invalid}, &bytes.Buffer{}, nil); err == nil {
				t.Errorf("-n %q: expected error, got nil", invalid)
			}
		}
	})

	t.Run("rejects positionals with numeric hint", func(t *testing.T) {
		t.Parallel()
		var errBuf bytes.Buffer
		_, err := ParseConfig("fibcalc", []string{"100"}, &errBuf, nil)
		if err == nil || !strings.Contains(err.Error(), "-n 100") {
			t.Fatalf("expected -n 100 hint in error, got %v", err)
		}

		errBuf.Reset()
		_, err = ParseConfig("fibcalc", []string{"stray"}, &errBuf, nil)
		if err == nil || strings.Contains(err.Error(), "-n stray") {
			t.Fatalf("unexpected -n hint for non-numeric positional: %v", err)
		}
	})

	t.Run("Validate 7 rules and explicit zero rejections", func(t *testing.T) {
		t.Parallel()
		badCases := [][]string{
			{"-timeout", "0s"},
			{"-threshold", "-2"},
			{"-fft-threshold", "-2"},
			{"-strassen-threshold", "-1"},
			{"-precision", "0"},
			{"-precision", "35"},
			{"-challenge-primes", "0"},
			{"-challenge-primes", "15"},
			{"-challenge-primes", "33"},
			{"-sequence", "bogus"},
			{"-format", "json"},
			{"-gc-control", "manual"},
			{"-log-level", "trace"},
			{"-memory-limit", "bad"},
			{"-list", "10", "-range", "1..10"},
			{"-list", "1..5,6"},
			{"-list", "1,,2"},
			{"-list", "5,5"},
			{"-list", "01"},
			{"-range", "10..5"},
			{"-range", "1..2..3"},
			{"-list", "10", "-cert-out", "c.json"},
			{"-range", "1..5", "-compare-cert", "c.json"},
			{"-sign-key", "priv.key"},
			{"-verify-pubkey", "pub.key"},
			{"-require-ed25519"},
			{"-merkle-root", strings.Repeat("a", 64)},
			{"-verify", "a.fibc", "-merkle-root", "bad"},
			{"-verify", "a.fibc", "-merkle-root", strings.Repeat("z", 64)},
			{"-verify", "a.fibc", "-cert-out", "c.json"},
			{"-verify", "a.fibc", "-sign-key", "priv.key"},
			{"-verify", "a.fibc", "-list", "10"},
			{"-verify", "a.fibc", "-range", "1..10"},
			{"-verify", "a.fibc", "-o", "out.bin"},
			{"-merkle-chunk", "3M"},
			{"-merkle-chunk", "512K"},
			{"-merkle-chunk", "128M"},
			{"-merkle-chunk", "016M"},
			{"-merkle-chunk", "1024"},
		}
		for _, args := range badCases {
			if _, err := ParseConfig("fibcalc", args, &bytes.Buffer{}, nil); err == nil {
				t.Errorf("ParseConfig(%v): expected validation error, got nil", args)
			}
		}

		// Valid verify + upper hex merkle-root + pubkey + require-ed25519
		cfg, err := ParseConfig("fibcalc", []string{
			"-verify", "a.fibc",
			"-merkle-root", strings.Repeat("A", 64),
			"-verify-pubkey", "pub.key",
			"-require-ed25519",
		}, &bytes.Buffer{}, nil)
		if err != nil {
			t.Fatalf("valid verify args failed: %v", err)
		}
		if cfg.ExpectedMerkleRoot != strings.Repeat("a", 64) {
			t.Errorf("ExpectedMerkleRoot = %q, want lowercase", cfg.ExpectedMerkleRoot)
		}
		if cfg.EffectiveMerkleChunkBytes() != fibc.DefaultMerkleChunkBytes {
			t.Errorf("EffectiveMerkleChunkBytes = %d, want %d", cfg.EffectiveMerkleChunkBytes(), fibc.DefaultMerkleChunkBytes)
		}

		// -verify compatible with -compare-cert
		if _, err := ParseConfig("fibcalc", []string{"-verify", "a.fibc", "-compare-cert", "b.cert.json"}, &bytes.Buffer{}, nil); err != nil {
			t.Fatalf("-verify + -compare-cert should be allowed: %v", err)
		}
	})

	t.Run("AppConfig helpers and ListSpec", func(t *testing.T) {
		t.Parallel()
		var zero AppConfig
		if zero.EffectiveSequence() != SequenceFib || zero.EffectiveFormat() != FormatNone {
			t.Errorf("unexpected defaults: seq=%q fmt=%q", zero.EffectiveSequence(), zero.EffectiveFormat())
		}
		if zero.EffectivePrecision() != fibc.DefaultSciPrecision {
			t.Errorf("EffectivePrecision = %d, want %d", zero.EffectivePrecision(), fibc.DefaultSciPrecision)
		}
		if (AppConfig{Precision: 99}).EffectivePrecision() != fibc.MaxSciPrecision {
			t.Error("EffectivePrecision should clamp > 34 to 34")
		}
		if zero.EffectiveChallengePrimes() != cert.DefaultChallengePrimes {
			t.Errorf("EffectiveChallengePrimes = %d, want %d", zero.EffectiveChallengePrimes(), cert.DefaultChallengePrimes)
		}
		if (AppConfig{MerkleChunk: "bad"}).EffectiveMerkleChunkBytes() != 0 {
			t.Error("invalid MerkleChunk should resolve to 0")
		}
		if (AppConfig{CertOut: "c.json", MerkleChunkExplicit: true, MerkleChunk: "0"}).EffectiveMerkleChunkBytes() != 0 {
			t.Error("explicit -merkle-chunk 0 should override default 16M")
		}

		fullRange := ListSpec{IsRange: true, Start: 0, End: math.MaxUint64}
		if fullRange.Count() != math.MaxUint64 || fullRange.MaxN() != math.MaxUint64 {
			t.Errorf("fullRange Count=%d MaxN=%d", fullRange.Count(), fullRange.MaxN())
		}
		if (ListSpec{IsRange: true, Start: 5, End: 2}).Count() != 0 {
			t.Error("inverted range Count must be 0")
		}
		listSpec, err := ParseListSpec("10,2,50,3", "")
		if err != nil || listSpec.Count() != 4 || listSpec.MaxN() != 50 {
			t.Fatalf("listSpec = %+v, err=%v", listSpec, err)
		}
		emptySpec, err := ParseListSpec("", "")
		if err != nil || emptySpec.Count() != 0 {
			t.Fatalf("emptySpec = %+v, err=%v", emptySpec, err)
		}
	})

	t.Run("ParseMerkleChunkSize", func(t *testing.T) {
		t.Parallel()
		for raw, want := range map[string]uint64{
			"":         0,
			"0":        0,
			"1M":       1 << 20,
			"16m":      16 << 20,
			"16MiB":    16 << 20,
			"64M":      64 << 20,
			"16777216": 16 << 20,
		} {
			got, err := ParseMerkleChunkSize(raw)
			if err != nil || got != want {
				t.Errorf("ParseMerkleChunkSize(%q) = %d, %v; want %d", raw, got, err, want)
			}
		}
	})

	t.Run("ApplyAdaptiveThresholds and parallelThresholdFromCPUCount", func(t *testing.T) {
		t.Parallel()
		if parallelThresholdFromCPUCount(1) != 0 {
			t.Error("1 CPU should return 0")
		}
		if parallelThresholdFromCPUCount(2) != 16384 || parallelThresholdFromCPUCount(16) != 16384 {
			t.Error("2..16 CPUs should return 16384")
		}
		if parallelThresholdFromCPUCount(24) != 32768 {
			t.Error(">16 CPUs should return 32768")
		}

		adapted := ApplyAdaptiveThresholds(AppConfig{})
		if adapted.FFTThreshold != 220_000 {
			t.Errorf("FFTThreshold = %d, want 220000", adapted.FFTThreshold)
		}
		if adapted.StrassenThreshold != 1024 && adapted.StrassenThreshold != 2048 {
			t.Errorf("StrassenThreshold = %d, want 1024 or 2048", adapted.StrassenThreshold)
		}

		pinned := ApplyAdaptiveThresholds(AppConfig{
			Threshold:         123,
			FFTThreshold:      456,
			StrassenThreshold: 789,
		})
		if pinned.Threshold != 123 || pinned.FFTThreshold != 456 || pinned.StrassenThreshold != 789 {
			t.Errorf("pinned thresholds altered: %+v", pinned)
		}
	})

	t.Run("HasVersionFlag, HasMachineOutput, and PrintVersion", func(t *testing.T) {
		t.Parallel()
		if !HasVersionFlag([]string{"-n", "10", "--version"}) || !HasVersionFlag([]string{"-V"}) || !HasVersionFlag([]string{"-version"}) {
			t.Error("HasVersionFlag failed to detect version flag")
		}
		if HasVersionFlag([]string{"--", "--version"}) {
			t.Error("HasVersionFlag must stop at --")
		}
		if !HasMachineOutput([]string{"-machine"}) || !HasMachineOutput([]string{"--machine=true"}) {
			t.Error("HasMachineOutput failed on flag")
		}
		if HasMachineOutput([]string{"--machine=false"}) || HasMachineOutput([]string{"--", "-machine"}) {
			t.Error("HasMachineOutput false positive")
		}

		var buf bytes.Buffer
		PrintVersion(&buf, BuildInfo{Version: "v2.0.0", Commit: "deadbeef", BuildDate: "2026-12-30"})
		lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
		if len(lines) != 5 {
			t.Fatalf("PrintVersion lines = %d, want 5:\n%s", len(lines), buf.String())
		}
		if lines[0] != "fibcalc v2.0.0" || lines[1] != "  Commit:     deadbeef" || lines[2] != "  Built:      2026-12-30" {
			t.Errorf("unexpected version lines:\n%s", buf.String())
		}
		if !strings.HasPrefix(lines[3], "  Go version: ") || !strings.HasPrefix(lines[4], "  OS/Arch:    ") {
			t.Errorf("unexpected Go/OS lines:\n%s", buf.String())
		}

		buf.Reset()
		PrintVersion(&buf, BuildInfo{})
		if !strings.Contains(buf.String(), "fibcalc dev\n  Commit:     unknown\n  Built:      unknown\n") {
			t.Errorf("unexpected default PrintVersion:\n%s", buf.String())
		}
	})

	t.Run("ThresholdDisabled preserved", func(t *testing.T) {
		t.Parallel()
		cfg, err := ParseConfig("fibcalc", []string{"-threshold", "-1", "-fft-threshold", "-1"}, &bytes.Buffer{}, nil)
		if err != nil {
			t.Fatalf("ParseConfig ThresholdDisabled: %v", err)
		}
		if cfg.Threshold != fib.ThresholdDisabled || cfg.FFTThreshold != fib.ThresholdDisabled {
			t.Errorf("thresholds = %d/%d, want -1/-1", cfg.Threshold, cfg.FFTThreshold)
		}
		// Ensure Timeout default is positive
		if cfg.Timeout != 5*time.Minute {
			t.Errorf("Timeout = %v, want 5m", cfg.Timeout)
		}
	})

	t.Run("Usage suppresses ANSI regardless of -machine/-q flag order", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"-h", "-machine"},
			{"-h", "-q"},
			{"--tui", "-machine"},
			{"--tui", "--quiet"},
		} {
			var errBuf bytes.Buffer
			_, err := ParseConfig("fibcalc", args, &errBuf, nil)
			if err == nil {
				t.Fatalf("ParseConfig(%v) expected error", args)
			}
			if strings.Contains(errBuf.String(), "\033[") {
				t.Errorf("ParseConfig(%v) emitted ANSI escapes in Usage:\n%q", args, errBuf.String())
			}
		}
	})
}

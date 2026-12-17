package config

import (
	"bytes"
	"math"
	"testing"
)

func TestParseConfig_StrictDecimalN(t *testing.T) {
	t.Parallel()
	algos := []string{"fast", "matrix", "fft"}

	t.Run("valid canonical decimals", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			raw  string
			want uint64
		}{
			{"0", 0},
			{"1", 1},
			{"10", 10},
			{"18446744073709551615", math.MaxUint64},
		}
		for _, tc := range cases {
			var errBuf bytes.Buffer
			cfg, err := ParseConfig("fibcalc", []string{"-n", tc.raw}, &errBuf, algos)
			if err != nil {
				t.Fatalf("-n %q: unexpected error %v", tc.raw, err)
			}
			if cfg.N != tc.want {
				t.Errorf("-n %q: N = %d, want %d", tc.raw, cfg.N, tc.want)
			}
		}
	})

	t.Run("invalid non-decimal or non-canonical values rejected", func(t *testing.T) {
		t.Parallel()
		invalid := []string{
			"",
			"-5",
			"+5",
			" 5 ",
			"00",
			"010",
			"008",
			"0x10",
			"0X10",
			"0b10",
			"0o10",
			"1_000",
			"1e9",
			"18446744073709551616",
			"abc",
		}
		for _, raw := range invalid {
			var errBuf bytes.Buffer
			if _, err := ParseConfig("fibcalc", []string{"-n", raw}, &errBuf, algos); err == nil {
				t.Errorf("-n %q: expected parse error, got nil", raw)
			}
		}
	})
}

func TestEnvOverride_StrictDecimalN(t *testing.T) {
	algos := []string{"fast", "matrix", "fft"}
	for _, raw := range []string{"010", "00", "0x10", "+5", "-5", " 5 ", "1_000", "1e9", "18446744073709551616"} {
		t.Run(raw, func(t *testing.T) {
			t.Setenv("FIBCALC_N", raw)
			var errBuf bytes.Buffer
			if _, err := ParseConfig("fibcalc", nil, &errBuf, algos); err == nil {
				t.Errorf("FIBCALC_N=%q: expected config error, got nil", raw)
			}
		})
	}
}

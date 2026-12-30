package cli

import (
	"bytes"
	"flag"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEnvOverridesIntegrity(t *testing.T) {
	t.Parallel()

	if len(envOverrides) != 21 {
		t.Fatalf("envOverrides count = %d, want 21", len(envOverrides))
	}

	fs := flag.NewFlagSet("envcheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerFlags(fs, &AppConfig{}, nil)

	if err := validateEnvOverridesFor(envOverrides, fs); err != nil {
		t.Fatalf("validateEnvOverridesFor(envOverrides): %v", err)
	}

	keys := make([]string, 0, len(envOverrides))
	for _, o := range envOverrides {
		keys = append(keys, o.envKey)
	}
	slices.Sort(keys)

	wantKeys := []string{
		"ALGO", "CALCULATE", "DETAILS", "FFT_THRESHOLD", "FORMAT",
		"GC_CONTROL", "LIST", "LOG_LEVEL", "MACHINE_OUTPUT", "MEMORY_LIMIT",
		"N", "OUTPUT", "PRECISION", "PROGRESS_STDERR", "QUIET",
		"RANGE", "SEQUENCE", "STRASSEN_THRESHOLD", "THRESHOLD", "TIMEOUT", "VERBOSE",
	}
	if !slices.Equal(keys, wantKeys) {
		t.Fatalf("envKeys mismatch:\ngot:  %v\nwant: %v", keys, wantKeys)
	}

	// Ensure removed env keys are not present.
	removed := []string{"TUI", "TUI_THEME", "CALIBRATE", "AUTO_CALIBRATE", "CALIBRATION_PROFILE", "PROFILE_MAX_AGE"}
	for _, rk := range removed {
		if slices.Contains(keys, rk) {
			t.Errorf("removed env key %q must not be in envOverrides", rk)
		}
	}

	// Validate structural error branches without mutating package-level state.
	var dummy string
	testFS := flag.NewFlagSet("verrs", flag.ContinueOnError)
	testFS.SetOutput(io.Discard)
	testFS.StringVar(&dummy, "x", "", "")
	noop := func(*AppConfig, string) error { return nil }

	for _, tc := range []struct {
		name    string
		table   []envOverride
		wantSub string
	}{
		{"empty envKey", []envOverride{{envKey: "", flags: []string{"x"}, apply: noop}}, "empty envKey"},
		{"prefixed envKey", []envOverride{{envKey: EnvPrefix + "N", flags: []string{"x"}, apply: noop}}, "must not include"},
		{"duplicate envKey", []envOverride{{envKey: "A", flags: []string{"x"}, apply: noop}, {envKey: "A", flags: []string{"x"}, apply: noop}}, "duplicate envKey"},
		{"empty flags", []envOverride{{envKey: "A", flags: nil, apply: noop}}, "empty flags slice"},
		{"unknown flag", []envOverride{{envKey: "A", flags: []string{"missing"}, apply: noop}}, "unknown flag"},
		{"nil apply", []envOverride{{envKey: "A", flags: []string{"x"}, apply: nil}}, "nil apply"},
	} {
		err := validateEnvOverridesFor(tc.table, testFS)
		if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("%s: got err=%v, want substring %q", tc.name, err, tc.wantSub)
		}
	}
}

func TestEnvOverridesPriorityAndErrors(t *testing.T) {
	t.Setenv(EnvPrefix+"N", "42")
	t.Setenv(EnvPrefix+"ALGO", "matrix")
	t.Setenv(EnvPrefix+"SEQUENCE", "pair")
	t.Setenv(EnvPrefix+"FORMAT", "sci")
	t.Setenv(EnvPrefix+"PRECISION", "12")
	t.Setenv(EnvPrefix+"TIMEOUT", "30s")
	t.Setenv(EnvPrefix+"THRESHOLD", "4096")
	t.Setenv(EnvPrefix+"FFT_THRESHOLD", "500000")
	t.Setenv(EnvPrefix+"STRASSEN_THRESHOLD", "2048")
	t.Setenv(EnvPrefix+"OUTPUT", "env.out")
	t.Setenv(EnvPrefix+"MEMORY_LIMIT", "4G")
	t.Setenv(EnvPrefix+"GC_CONTROL", "disabled")
	t.Setenv(EnvPrefix+"LOG_LEVEL", "debug")
	t.Setenv(EnvPrefix+"VERBOSE", "1")
	t.Setenv(EnvPrefix+"DETAILS", "yes")
	t.Setenv(EnvPrefix+"QUIET", "true")
	t.Setenv(EnvPrefix+"MACHINE_OUTPUT", "1")
	t.Setenv(EnvPrefix+"PROGRESS_STDERR", "yes")
	t.Setenv(EnvPrefix+"CALCULATE", "1")

	cfg, err := ParseConfig("fibcalc", nil, &bytes.Buffer{}, nil)
	if err != nil {
		t.Fatalf("ParseConfig with env: %v", err)
	}
	if cfg.N != 42 || cfg.Algo != "matrix" || cfg.Sequence != SequencePair ||
		cfg.Format != FormatSci || cfg.Precision != 12 || cfg.Timeout != 30*time.Second ||
		cfg.Threshold != 4096 || cfg.FFTThreshold != 500000 || cfg.StrassenThreshold != 2048 ||
		cfg.OutputFile != "env.out" || cfg.MemoryLimit != "4G" || cfg.GCControl != "disabled" ||
		cfg.LogLevel != "debug" || !cfg.Verbose || !cfg.Details || !cfg.Quiet ||
		!cfg.MachineOutput || !cfg.ProgressStderr || !cfg.ShowValue {
		t.Fatalf("unexpected env config: %+v", cfg)
	}
	if !cfg.PrecisionExplicit || !cfg.FormatExplicit || !cfg.ThresholdExplicit {
		t.Errorf("expected explicit flags set from env: prec=%v fmt=%v thr=%v",
			cfg.PrecisionExplicit, cfg.FormatExplicit, cfg.ThresholdExplicit)
	}
	if !HasMachineOutput(nil) {
		t.Error("HasMachineOutput(nil) should honor FIBCALC_MACHINE_OUTPUT")
	}

	// CLI > env
	cliCfg, err := ParseConfig("fibcalc", []string{"-n", "7", "-o", "cli.out", "-machine=false"}, &bytes.Buffer{}, nil)
	if err != nil {
		t.Fatalf("ParseConfig CLI>env: %v", err)
	}
	if cliCfg.N != 7 || cliCfg.OutputFile != "cli.out" || cliCfg.MachineOutput {
		t.Errorf("CLI did not override env: N=%d O=%q Machine=%v", cliCfg.N, cliCfg.OutputFile, cliCfg.MachineOutput)
	}
	if HasMachineOutput([]string{"-machine=false"}) {
		t.Error("HasMachineOutput(-machine=false) should override env")
	}
}

func TestEnvOverridesMalformedJoined(t *testing.T) {
	t.Setenv(EnvPrefix+"N", "010")
	t.Setenv(EnvPrefix+"VERBOSE", "notabool")
	t.Setenv(EnvPrefix+"TIMEOUT", "notadur")

	_, err := ParseConfig("fibcalc", nil, &bytes.Buffer{}, nil)
	if err == nil {
		t.Fatal("expected joined env errors, got nil")
	}
	msg := err.Error()
	for _, want := range []string{"FIBCALC_N", "FIBCALC_VERBOSE", "FIBCALC_TIMEOUT"} {
		if !strings.Contains(msg, want) {
			t.Errorf("expected %s in joined error:\n%s", want, msg)
		}
	}

	// FIBCALC_PRECISION=0 marks PrecisionExplicit and rejects 0.
	t.Setenv(EnvPrefix+"N", "10")
	t.Setenv(EnvPrefix+"VERBOSE", "false")
	t.Setenv(EnvPrefix+"TIMEOUT", "1m")
	t.Setenv(EnvPrefix+"PRECISION", "0")
	if _, err := ParseConfig("fibcalc", nil, &bytes.Buffer{}, nil); err == nil {
		t.Fatal("expected FIBCALC_PRECISION=0 to be rejected")
	}
}

func TestParseBoolEnv(t *testing.T) {
	t.Parallel()
	for val, want := range map[string]bool{
		"true": true, "1": true, "YES": true,
		"false": false, "0": false, "No": false,
	} {
		got, err := parseBoolEnv(val)
		if err != nil || got != want {
			t.Errorf("parseBoolEnv(%q) = %v, %v; want %v", val, got, err, want)
		}
	}
	if _, err := parseBoolEnv("maybe"); err == nil {
		t.Fatal("expected parseBoolEnv error for invalid string")
	}
}

func TestUsageHonorsMachineAndQuietEnv(t *testing.T) {
	t.Setenv(EnvPrefix+"MACHINE_OUTPUT", "1")
	var errBuf bytes.Buffer
	_, _ = ParseConfig("fibcalc", []string{"-h"}, &errBuf, nil)
	if strings.Contains(errBuf.String(), "\033[") {
		t.Errorf("FIBCALC_MACHINE_OUTPUT=1 emitted ANSI in Usage:\n%q", errBuf.String())
	}

	t.Setenv(EnvPrefix+"MACHINE_OUTPUT", "")
	t.Setenv(EnvPrefix+"QUIET", "true")
	errBuf.Reset()
	_, _ = ParseConfig("fibcalc", []string{"-h"}, &errBuf, nil)
	if strings.Contains(errBuf.String(), "\033[") {
		t.Errorf("FIBCALC_QUIET=true emitted ANSI in Usage:\n%q", errBuf.String())
	}
}

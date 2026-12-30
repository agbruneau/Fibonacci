package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// EnvPrefix is the environment variable prefix for CLI configuration overrides.
const EnvPrefix = "FIBCALC_"

func isFlagSet(fs *flag.FlagSet, names ...string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		for _, name := range names {
			if f.Name == name {
				found = true
			}
		}
	})
	return found
}

type envOverride struct {
	envKey string
	flags  []string
	apply  func(*AppConfig, string) error
}

func override[T any](envKey string, flags []string, field func(*AppConfig) *T, parse func(string) (T, error)) envOverride {
	return envOverride{envKey: envKey, flags: flags, apply: func(c *AppConfig, v string) error {
		parsed, err := parse(v)
		if err != nil {
			return malformedEnvError(envKey, v, err)
		}
		*field(c) = parsed
		return nil
	}}
}

func parseString(v string) (string, error) { return v, nil }
func parseUint64(v string) (uint64, error) { return parseStrictDecimalUint64(v) }
func flagsOf(names ...string) []string     { return names }

var envOverrides = []envOverride{
	override("N", flagsOf("n"), func(c *AppConfig) *uint64 { return &c.N }, parseUint64),
	override("THRESHOLD", flagsOf("threshold"), func(c *AppConfig) *int { return &c.Threshold }, strconv.Atoi),
	override("FFT_THRESHOLD", flagsOf("fft-threshold"), func(c *AppConfig) *int { return &c.FFTThreshold }, strconv.Atoi),
	override("STRASSEN_THRESHOLD", flagsOf("strassen-threshold"), func(c *AppConfig) *int { return &c.StrassenThreshold }, strconv.Atoi),
	override("PRECISION", flagsOf("precision"), func(c *AppConfig) *int { return &c.Precision }, strconv.Atoi),
	override("TIMEOUT", flagsOf("timeout"), func(c *AppConfig) *time.Duration { return &c.Timeout }, time.ParseDuration),
	override("ALGO", flagsOf("algo"), func(c *AppConfig) *string { return &c.Algo }, parseString),
	override("SEQUENCE", flagsOf("sequence"), func(c *AppConfig) *string { return &c.Sequence }, parseString),
	override("FORMAT", flagsOf("format"), func(c *AppConfig) *string { return &c.Format }, parseString),
	override("LIST", flagsOf("list"), func(c *AppConfig) *string { return &c.List }, parseString),
	override("RANGE", flagsOf("range"), func(c *AppConfig) *string { return &c.Range }, parseString),
	override("OUTPUT", flagsOf("output", "o"), func(c *AppConfig) *string { return &c.OutputFile }, parseString),
	override("MEMORY_LIMIT", flagsOf("memory-limit"), func(c *AppConfig) *string { return &c.MemoryLimit }, parseString),
	override("GC_CONTROL", flagsOf("gc-control"), func(c *AppConfig) *string { return &c.GCControl }, parseString),
	override("LOG_LEVEL", flagsOf("log-level"), func(c *AppConfig) *string { return &c.LogLevel }, parseString),
	override("VERBOSE", flagsOf("v", "verbose"), func(c *AppConfig) *bool { return &c.Verbose }, parseBoolEnv),
	override("DETAILS", flagsOf("d", "details"), func(c *AppConfig) *bool { return &c.Details }, parseBoolEnv),
	override("QUIET", flagsOf("quiet", "q"), func(c *AppConfig) *bool { return &c.Quiet }, parseBoolEnv),
	override("MACHINE_OUTPUT", flagsOf("machine"), func(c *AppConfig) *bool { return &c.MachineOutput }, parseBoolEnv),
	override("PROGRESS_STDERR", flagsOf("progress-stderr"), func(c *AppConfig) *bool { return &c.ProgressStderr }, parseBoolEnv),
	override("CALCULATE", flagsOf("calculate", "c"), func(c *AppConfig) *bool { return &c.ShowValue }, parseBoolEnv),
}

func malformedEnvError(envKey, value string, cause error) error {
	return NewConfigError("invalid value %q for environment variable %s%s: %v",
		value, EnvPrefix, envKey, cause)
}

func parseBoolEnv(val string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true", "1", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	}
	return false, fmt.Errorf("unrecognized boolean value %q (expected true/1/yes or false/0/no)", val)
}

func envLookup(key string) string {
	return os.Getenv(EnvPrefix + key)
}

func envProvided(key string) bool {
	return envLookup(key) != ""
}

func markExplicitFlags(config *AppConfig, fs *flag.FlagSet) {
	config.ThresholdExplicit = isFlagSet(fs, "threshold") || envProvided("THRESHOLD")
	config.FFTThresholdExplicit = isFlagSet(fs, "fft-threshold") || envProvided("FFT_THRESHOLD")
	config.StrassenThresholdExplicit = isFlagSet(fs, "strassen-threshold") || envProvided("STRASSEN_THRESHOLD")
	config.FormatExplicit = isFlagSet(fs, "format") || envProvided("FORMAT")
	config.PrecisionExplicit = isFlagSet(fs, "precision") || envProvided("PRECISION")
	config.MerkleChunkExplicit = isFlagSet(fs, "merkle-chunk")
	config.ChallengePrimesExplicit = isFlagSet(fs, "challenge-primes")
}

func applyEnvOverrides(config *AppConfig, fs *flag.FlagSet) error {
	var errs []error
	for _, o := range envOverrides {
		if isFlagSet(fs, o.flags...) {
			continue
		}
		if val := envLookup(o.envKey); val != "" {
			if err := o.apply(config, val); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func validateEnvOverridesFor(table []envOverride, fs *flag.FlagSet) error {
	seen := make(map[string]struct{}, len(table))
	for _, o := range table {
		if o.envKey == "" {
			return errors.New("env override has empty envKey")
		}
		if strings.HasPrefix(o.envKey, EnvPrefix) {
			return fmt.Errorf("env override %q must not include %q prefix", o.envKey, EnvPrefix)
		}
		if _, dup := seen[o.envKey]; dup {
			return fmt.Errorf("duplicate envKey %q in envOverrides", o.envKey)
		}
		seen[o.envKey] = struct{}{}
		if len(o.flags) == 0 {
			return fmt.Errorf("env override %q has empty flags slice", o.envKey)
		}
		for _, fl := range o.flags {
			if fs.Lookup(fl) == nil {
				return fmt.Errorf("env override %q references unknown flag %q", o.envKey, fl)
			}
		}
		if o.apply == nil {
			return fmt.Errorf("env override %q has nil apply", o.envKey)
		}
	}
	return nil
}

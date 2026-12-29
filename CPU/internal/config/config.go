package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
)

const (
	// EnvPrefix is the prefix for all environment variables used by fibcalc.
	// Environment variables provide an alternative to CLI flags for configuration,
	// following the 12-Factor App methodology.
	EnvPrefix = "FIBCALC_"
)

// Default configuration values.
// These can be overridden via command-line flags or environment variables.
const (
	// DefaultN is the default Fibonacci index to calculate.
	DefaultN uint64 = 100_000_000
	// DefaultTimeout is the default calculation timeout.
	DefaultTimeout = 5 * time.Minute
	// DefaultAlgo is the default algorithm selection.
	DefaultAlgo = "all"
	// DefaultSequence is the default sequence selection ("fib", "lucas", or "pair").
	DefaultSequence = "fib"
	// SequenceFib selects Fibonacci numbers F(N).
	SequenceFib = "fib"
	// SequenceLucas selects Lucas numbers L(N).
	SequenceLucas = "lucas"
	// SequencePair selects both F(N) and L(N).
	SequencePair = "pair"
	// DefaultFormat is the default CLI output format ("none", "bin", or "sci").
	DefaultFormat = "none"
	// FormatNone disables raw binary/scientific streaming (standard summary).
	FormatNone = "none"
	// FormatBin selects canonical FIBC v1 binary framing.
	FormatBin = "bin"
	// FormatSci selects canonical O(1) scientific notation.
	FormatSci = "sci"
	// DefaultPrecision is the default scientific notation precision (7 digits).
	DefaultPrecision = 7
	// MinPrecision is the minimum supported scientific precision.
	MinPrecision = 1
	// MaxPrecision is the maximum supported scientific precision.
	MaxPrecision = 34
)

// ThresholdDisabled is the value that turns a threshold OFF, as opposed to 0
// which means "auto" (fill from the hardware heuristic, then from the static
// default in fibonacci/constants.go).
//
// It is the single source of truth for a contract shared by calibration and
// validation (audit H-02). The calibration candidate lists use -1 as their
// genuine no-parallelism / no-FFT baseline (FIB-02), because normalizeOptions
// only substitutes a default for ==0 and a 0 candidate would silently
// re-measure the default. When that baseline wins, calibration persists -1
// into the profile; were Validate to reject it, app.New would discard the
// whole profile without a word on every subsequent start. Accepting -1 is what makes the calibration
// result usable on hosts where sequential (or non-FFT) really is fastest.
//
// It applies to Threshold and FFTThreshold ONLY. Every consumer of those two
// gates on `> 0` — fastdoubling.go and matrix_framework.go for parallelism,
// fft.go and strategy.go for FFT — so a negative value reads as "never".
// StrassenThreshold has no such gate: multiplyMatrices compares
// `maxBitLen <= strassenThreshold`, so a negative value would force Strassen
// always, the opposite of disabling it. It keeps rejecting anything below 0,
// and no candidate generator produces -1 for it.
const ThresholdDisabled = -1

// AppConfig aggregates the application's configuration parameters, parsed from
// command-line flags. It encapsulates all settings that control the execution,
// from the Fibonacci index to calculate, to performance-tuning parameters.
type AppConfig struct {
	// N is the index of the Fibonacci number to be calculated.
	N uint64
	// Verbose, if true, instructs the application to display the full calculated number.
	Verbose bool
	// Details, if true, provides a detailed report including performance metrics.
	Details bool
	// Timeout sets the maximum duration for the calculation.
	Timeout time.Duration
	// Algo specifies the algorithm to use ("all", "fast", "matrix", etc.).
	Algo string
	// Sequence selects which sequence to compute: "fib" (default), "lucas", or "pair".
	Sequence string
	// Threshold determines the bit size at which multiplications are parallelized.
	Threshold int
	// FFTThreshold is the bit size threshold for using FFT-based multiplication.
	FFTThreshold int
	// StrassenThreshold controls when matrix multiplication switches to Strassen.
	StrassenThreshold int
	// Calibrate, if true, runs the application in calibration mode to find the
	// optimal parallelism threshold.
	Calibrate bool
	// AutoCalibrate, if true, runs a short automatic calibration at startup to
	// refine Threshold and FFTThreshold for the current machine.
	AutoCalibrate bool
	// CalibrationProfile is the path to a calibration profile file.
	// If set, the application will load/save calibration results from/to this file.
	// If empty, uses the default path (~/.fibcalc_calibration.json).
	CalibrationProfile string
	// OutputFile, if specified, saves the result to this file path.
	OutputFile string
	// Quiet mode - minimal output for scripting purposes.
	// Suppresses progress bars, banners, and informational messages.
	Quiet bool
	// MachineOutput requests predictable, non-ANSI CLI output for pipelines
	// (stderr and themed text). Combine with -quiet for minimal stdout.
	MachineOutput bool
	// ProgressStderr emits machine-parseable worker progress lines to stderr
	// ("[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms") when N >= 1_000_000,
	// compatible with -machine and -q without polluting stdout.
	ProgressStderr bool
	// Completion, if set, generates shell completion script for the specified shell.
	// Valid values are: "bash", "zsh", "fish", "powershell".
	Completion string
	// ShowValue, if true, displays the calculated Fibonacci value. Set with -c/--calculate.
	ShowValue bool
	// TUI, if true, launches the interactive TUI dashboard instead of CLI mode.
	TUI bool
	// Format selects the output format: "none" (default summary), "bin"
	// (canonical FIBC v1 binary stream), or "sci" (canonical O(1) scientific).
	Format string
	// Precision configures significant digits for O(1) scientific notation (1..34, default 7).
	Precision int
	// List specifies a Fibonacci list target: "N" (0..N), "A..B" (contiguous
	// range), or "n1,n2,..." (arbitrary indices).
	List string
	// Range specifies a contiguous inclusive Fibonacci range "A..B".
	Range string
	// MemoryLimit, if set, specifies the maximum memory budget for calculation.
	// Accepts human-readable formats like "8G", "512M", "1024K".
	// The application warns and exits if the estimated memory exceeds this limit.
	MemoryLimit string
	// MemoryLimitBytes is MemoryLimit resolved to bytes, or 0 when no limit was
	// requested. It is not a flag: the parser never fills it, because parsing
	// belongs to ValidateMemoryBudget, which is also where a malformed value is
	// reported. app.validateMemoryBudget writes it once, before either the CLI
	// or the TUI path builds fibonacci.Options.
	//
	// It exists because fibonacci.Options.MemoryLimitBytes and CanCalculate —
	// documented as defense in depth behind this validator — were dead from the
	// binary: no production caller ever set the field, so the calculator-level
	// guard could only fire for programmatic callers and tests (audit MEM-01).
	MemoryLimitBytes uint64
	// GCControl sets the GC control mode ("auto", "aggressive", "disabled").
	GCControl string
	// ProfileMaxAge is the freshness window for a cached calibration profile.
	// Past it, --auto-calibrate re-measures instead of replaying the file.
	// Zero means the package default (calibration.DefaultProfileMaxAge).
	//
	// It is here, rather than read straight from the environment by
	// internal/calibration, because a setting the parser does not know about
	// cannot be reported by --help, cannot be overridden by a flag, and is
	// invisible to the test that keeps the flag set and the env table in sync
	// (audit CFG-02).
	ProfileMaxAge time.Duration
	// TUITheme selects the TUI palette: "" or "dark" for the default,
	// "high-contrast" for the accessible one. Same reasoning as ProfileMaxAge:
	// internal/ui does not read FIBCALC_TUI_THEME itself.
	TUITheme string
	// CPUProfile and MemProfile, when set, write pprof profiles for the run to
	// those paths. Empty disables each independently.
	//
	// Without them pprof is reachable only through `go test -bench`, and a
	// user who hits an unexpected slowdown at their own n cannot profile the
	// binary that produced it (audit OBS-02).
	CPUProfile string
	MemProfile string
	// LogLevel selects the verbosity of the diagnostic log written to stderr:
	// "off" (default), "error", "warn", "info" or "debug".
	//
	// The records it gates already existed and were unreachable (audit OBS-01):
	// GC disable/re-enable with heap sizes and cycle counts, FFT
	// transform-cache hit rates, and a per-calculation
	// summary. They live at debug level, so "off" and "info" both stay silent
	// in normal use; this is a diagnostic channel, not program output, and it
	// never touches stdout.
	LogLevel string

	// Cryptographic certification, verification, and cross-engine comparison flags
	// (TitanCert v1/v1.1, RFC 6962 Merkle, Ed25519 — zero overhead when unused).
	CertOut            string
	MerkleChunk        string
	ChallengePrimes    int
	SignKey            string
	VerifyPath         string
	ExpectedMerkleRoot string
	VerifyPubkey       string
	RequireEd25519     bool
	CompareCertPath    string

	// ThresholdExplicit, FFTThresholdExplicit and StrassenThresholdExplicit
	// record whether the user pinned the corresponding threshold — on the
	// command line or through its FIBCALC_* variable — rather than leaving it
	// at 0 for the tool to choose.
	//
	// They exist so a cached calibration profile can fill only what the user
	// did not pin (audit M-03). Until then a valid profile overwrote all three
	// unconditionally, so `--fft-threshold 800000` was silently discarded on
	// any machine that had ever run --calibrate, with no way to tell from the
	// output. They are set by ParseConfig and are not themselves configurable.
	ThresholdExplicit         bool
	FFTThresholdExplicit      bool
	StrassenThresholdExplicit bool
	FormatExplicit            bool
	PrecisionExplicit         bool
	MerkleChunkExplicit       bool
}

// IsListMode reports whether a list or range target is configured.
func (c AppConfig) IsListMode() bool {
	return c.List != "" || c.Range != ""
}

// ParsedListSpec parses the configured List / Range specification.
func (c AppConfig) ParsedListSpec() (ListSpec, error) {
	return ParseListSpec(c.List, c.Range)
}

// EffectiveSequence returns the normalized sequence ("fib", "lucas", or "pair").
func (c AppConfig) EffectiveSequence() string {
	switch strings.ToLower(strings.TrimSpace(c.Sequence)) {
	case SequenceLucas:
		return SequenceLucas
	case SequencePair:
		return SequencePair
	default:
		return SequenceFib
	}
}

// EffectiveFormat returns the normalized output format ("none", "bin", or "sci").
func (c AppConfig) EffectiveFormat() string {
	switch strings.ToLower(strings.TrimSpace(c.Format)) {
	case FormatBin:
		return FormatBin
	case FormatSci:
		return FormatSci
	default:
		return FormatNone
	}
}

// EffectivePrecision returns the scientific notation precision, defaulting to
// DefaultPrecision when unset (0).
func (c AppConfig) EffectivePrecision() int {
	if c.Precision < MinPrecision {
		return DefaultPrecision
	}
	if c.Precision > MaxPrecision {
		return MaxPrecision
	}
	return c.Precision
}

// Validate checks the semantic consistency of the configuration parameters.
// It ensures that numerical values are within valid ranges and that the chosen
// algorithm is supported.
//
// Parameters:
//   - availableAlgos: A slice of strings listing the valid algorithm names
//     (e.g., ["fast", "matrix"]).
//
// Returns:
//   - error: nil when the configuration is valid; otherwise every problem
//     found, joined with errors.Join. Each joined element is an
//     apperrors.ConfigError, so errors.As still recognizes the chain.
func (c AppConfig) Validate(availableAlgos []string) error {
	// Every check runs; the failures are joined (audit API-07 / CFG-01).
	//
	// Returning on the first problem would make a command line with two bad
	// flags take two runs to fix — the user corrects one, re-runs, and learns
	// about the next. The book asks for the opposite (ch. 12, p. 342: the
	// Validate method "joins all errors to return all incorrect configurations
	// and make maintenance easy"), and nothing here is expensive enough to
	// justify stopping early.
	//
	// errors.Join returns nil for an all-nil list, so the success path needs no
	// special case. Each element stays an apperrors.ConfigError, so
	// errors.As still finds one in the chain — the property
	// TestValidationFailureReturnsTypedError pins.
	var problems []error

	add := func(format string, args ...any) {
		problems = append(problems, apperrors.NewConfigError(format, args...))
	}

	if c.Timeout <= 0 {
		add("timeout value must be strictly positive")
	}

	// ThresholdDisabled (-1) is accepted for the two thresholds whose consumers
	// gate on `> 0`; see its doc comment for why Strassen is excluded.
	if c.Threshold < ThresholdDisabled {
		add("parallelism threshold must be >= %d (%d disables parallelism, 0 is auto): %d",
			ThresholdDisabled, ThresholdDisabled, c.Threshold)
	}
	if c.FFTThreshold < ThresholdDisabled {
		add("FFT threshold must be >= %d (%d disables FFT, 0 is auto): %d",
			ThresholdDisabled, ThresholdDisabled, c.FFTThreshold)
	}
	if c.StrassenThreshold < 0 {
		add("Strassen threshold cannot be negative: %d", c.StrassenThreshold)
	}

	if c.Precision < 0 || c.Precision > MaxPrecision || (c.PrecisionExplicit && c.Precision < MinPrecision) {
		add("precision must be between %d and %d: %d", MinPrecision, MaxPrecision, c.Precision)
	}

	c.validateSequenceAndModes(add)

	if c.IsListMode() {
		if _, err := ParseListSpec(c.List, c.Range); err != nil {
			add("%v", err)
		}
	}

	// Parse --memory-limit here so a malformed value is a configuration error
	// on every mode.
	if c.MemoryLimit != "" {
		if _, err := memory.ParseMemoryLimit(c.MemoryLimit); err != nil {
			add("invalid memory limit %q: %v", c.MemoryLimit, err)
		}
	}

	if c.TUI && (c.IsListMode() || strings.EqualFold(strings.TrimSpace(c.Format), FormatBin) || c.OutputFile != "" || c.EffectiveSequence() == SequencePair) {
		c.validateTUIConflicts(add)
	}

	if c.ProfileMaxAge < 0 {
		add("profile-max-age cannot be negative: %v (0 uses the default)", c.ProfileMaxAge)
	}

	if c.Algo != "all" && !slices.Contains(availableAlgos, c.Algo) {
		add("unrecognized algorithm: '%s'. Valid algorithms are: 'all' or [%s]",
			c.Algo, strings.Join(availableAlgos, ", "))
	}

	c.validateCryptoFlags(add)

	return errors.Join(problems...)
}

func (c AppConfig) validateSequenceAndModes(add func(string, ...any)) {
	switch strings.ToLower(strings.TrimSpace(c.Sequence)) {
	case "", SequenceFib, SequenceLucas, SequencePair:
		// valid
	default:
		add("unrecognized sequence: '%s'. Valid sequences are: fib, lucas, pair", c.Sequence)
	}

	switch strings.ToLower(strings.TrimSpace(c.Format)) {
	case "", FormatNone, FormatBin, FormatSci:
		// valid
	default:
		add("unrecognized format: '%s'. Valid formats are: none, bin, sci", c.Format)
	}

	switch strings.ToLower(strings.TrimSpace(c.GCControl)) {
	case "", string(memory.GCModeAuto), string(memory.GCModeAggressive), string(memory.GCModeDisabled):
		// valid
	default:
		add("unrecognized gc-control mode: '%s'. Valid modes are: auto, aggressive, disabled", c.GCControl)
	}

	switch strings.ToLower(strings.TrimSpace(c.LogLevel)) {
	case "", "off", "error", "warn", "warning", "info", "debug":
		// valid
	default:
		add("unrecognized log-level: '%s'. Valid levels are: off, error, warn, info, debug", c.LogLevel)
	}

	switch strings.ToLower(strings.TrimSpace(c.Completion)) {
	case "", "bash", "zsh", "fish", "powershell":
		// valid
	default:
		add("unrecognized completion shell: '%s'. Valid shells are: bash, zsh, fish, powershell", c.Completion)
	}

	switch strings.ToLower(strings.TrimSpace(c.TUITheme)) {
	case "", "dark", "high-contrast", "highcontrast":
		// valid
	default:
		add("unrecognized tui-theme: '%s'. Valid themes are: dark, high-contrast", c.TUITheme)
	}
}

// parseStrictDecimalUint64 parses a canonical unsigned base-10 integer
// ("0" or [1-9][0-9]* within uint64 range). It rejects signs (+/-),
// whitespace, non-decimal prefixes (0x, 0b, 0o), octal-looking leading zeros
// (010, 00), underscores, and scientific notation.
func parseStrictDecimalUint64(s string) (uint64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty unsigned decimal integer")
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, fmt.Errorf("leading zeros are not allowed in base-10 integer %q", s)
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid base-10 unsigned integer %q", s)
		}
	}
	return strconv.ParseUint(s, 10, 64)
}

// strictUint64Value implements flag.Value for -n so base auto-detection in
// flag.FlagSet.Uint64Var (strconv.ParseUint base 0: octal 010, hex 0x10,
// underscores) cannot silently misinterpret decimal indices.
type strictUint64Value uint64

func newStrictUint64Value(val uint64, p *uint64) *strictUint64Value {
	*p = val
	return (*strictUint64Value)(p)
}

func (v *strictUint64Value) Set(s string) error {
	parsed, err := parseStrictDecimalUint64(s)
	if err != nil {
		return err
	}
	*v = strictUint64Value(parsed)
	return nil
}

func (v *strictUint64Value) String() string {
	return strconv.FormatUint(uint64(*v), 10)
}

// registerFlags binds all CLI flags to the given AppConfig on the provided
// FlagSet. It is the single source of truth for flag names and defaults, and
// is shared between ParseConfig and integrity tests that verify env-override
// flag references stay in sync with the actual flag set.
func registerFlags(fs *flag.FlagSet, config *AppConfig, availableAlgos []string) {
	algoHelp := fmt.Sprintf("Algorithm to use: 'all' (default) or one of [%s].", strings.Join(availableAlgos, ", "))

	fs.Var(newStrictUint64Value(DefaultN, &config.N), "n", "Index `uint` of the Fibonacci number to calculate.")
	fs.BoolVar(&config.Verbose, "v", false, "Display the full value of the result (can be very long).")
	fs.BoolVar(&config.Verbose, "verbose", false, "Alias for -v.")
	fs.BoolVar(&config.Details, "d", false, "Display performance details and result metadata.")
	fs.BoolVar(&config.Details, "details", false, "Alias for -d.")
	fs.DurationVar(&config.Timeout, "timeout", DefaultTimeout, "Maximum execution time for the calculation.")
	fs.StringVar(&config.Algo, "algo", DefaultAlgo, algoHelp)
	fs.StringVar(&config.Sequence, "sequence", DefaultSequence, "Sequence to compute: fib (default), lucas, or pair (F(N) and L(N)).")
	fs.IntVar(&config.Threshold, "threshold", 0, "Threshold (in bits) for activating parallelism in multiplications (0 for auto, -1 to disable).")
	fs.IntVar(&config.FFTThreshold, "fft-threshold", 0, "Threshold (in bits) to enable FFT multiplication (0 for auto, -1 to disable).")
	fs.IntVar(&config.StrassenThreshold, "strassen-threshold", 0, "Threshold (in bits) to switch to Strassen's algorithm in matrix multiplication (0 for auto).")
	fs.BoolVar(&config.Calibrate, "calibrate", false, "Runs calibration mode to determine the optimal parallelism threshold.")
	fs.BoolVar(&config.AutoCalibrate, "auto-calibrate", false, "Enables quick automatic calibration at startup (may increase loading time).")
	fs.StringVar(&config.CalibrationProfile, "calibration-profile", "", "Path to calibration profile file (default: ~/.fibcalc_calibration.json).")
	// New CLI enhancement flags
	fs.StringVar(&config.OutputFile, "output", "", "Output file path for the result.")
	fs.StringVar(&config.OutputFile, "o", "", "Output file path (shorthand).")
	fs.BoolVar(&config.Quiet, "quiet", false, "Quiet mode - minimal output for scripts.")
	fs.BoolVar(&config.Quiet, "q", false, "Quiet mode (shorthand).")
	fs.BoolVar(&config.MachineOutput, "machine", false, "Machine-readable output: no ANSI colors (for scripts and CI).")
	fs.BoolVar(&config.ProgressStderr, "progress-stderr", false, "Emit structured [worker] progress lines to stderr when N >= 1000000 (compatible with -machine -q).")
	fs.StringVar(&config.Completion, "completion", "", "Generate shell completion script (bash, zsh, fish, powershell).")
	fs.BoolVar(&config.ShowValue, "calculate", false, "Display the calculated value (disabled by default).")
	fs.BoolVar(&config.ShowValue, "c", false, "Display the calculated value (shorthand).")
	fs.BoolVar(&config.TUI, "tui", false, "Launch interactive TUI dashboard.")
	fs.StringVar(&config.Format, "format", DefaultFormat, "Output format: none (default summary), bin (FIBC v1 binary), or sci (O(1) scientific).")
	fs.IntVar(&config.Precision, "precision", DefaultPrecision, "Significant digits for O(1) scientific notation (1..34).")
	fs.StringVar(&config.List, "list", "", "Compute a Fibonacci list: N (0..N), A..B (range), or n1,n2,... (indices).")
	fs.StringVar(&config.Range, "range", "", "Compute a contiguous Fibonacci range A..B.")
	fs.StringVar(&config.MemoryLimit, "memory-limit", "", "Maximum memory budget (e.g., 8G, 512M). Aborts with a config error if the estimate exceeds it.")
	fs.StringVar(&config.GCControl, "gc-control", "auto", "GC control during calculation (auto, aggressive, disabled).")
	fs.StringVar(&config.LogLevel, "log-level", "off", "Diagnostic log verbosity on stderr (off, error, warn, info, debug).")
	fs.DurationVar(&config.ProfileMaxAge, "profile-max-age", 0, "Freshness window for a cached calibration profile (0 uses the default of 7 days).")
	fs.StringVar(&config.TUITheme, "tui-theme", "", "TUI palette: dark (default) or high-contrast.")
	fs.StringVar(&config.CPUProfile, "cpuprofile", "", "Write a pprof CPU profile of the run to this file.")
	fs.StringVar(&config.MemProfile, "memprofile", "", "Write a pprof heap profile, taken after the run, to this file.")
	fs.StringVar(&config.CertOut, "cert-out", "", "Write a TitanCert v1.1/v1.2 JSON cryptographic attestation for F(N)/L(N) to this file.")
	fs.StringVar(&config.MerkleChunk, "merkle-chunk", "", "RFC 6962 Merkle chunk size (0 disables; power-of-2 in 1M..64M; default 16M with -cert-out).")
	fs.IntVar(&config.ChallengePrimes, "challenge-primes", DefaultChallengePrimes, "Number of 63-bit CSPRNG challenge primes for TitanCert/verification (16..32).")
	fs.StringVar(&config.SignKey, "sign-key", "", "Optional Ed25519 private key file to sign the emitted TitanCert v1.1/v1.2.")
	fs.StringVar(&config.VerifyPath, "verify", "", "Verify a .fibc/.lucc frame stream or .cert.json TitanCert file and exit.")
	fs.StringVar(&config.ExpectedMerkleRoot, "merkle-root", "", "Expected 64-hex RFC 6962 Merkle root SHA-256 for -verify.")
	fs.StringVar(&config.VerifyPubkey, "verify-pubkey", "", "Expected Ed25519 public key file for -verify or -compare-cert.")
	fs.BoolVar(&config.RequireEd25519, "require-ed25519", false, "Require a valid Ed25519 signature when verifying a TitanCert.")
	fs.StringVar(&config.CompareCertPath, "compare-cert", "", "Compare the generated or verified TitanCert against an external certificate file.")
}

// FlagNames returns the names of every CLI flag registered by registerFlags.
// It is the canonical flag list and exists so shell-completion generation (and
// its sync test) can verify it never drifts from the real flag set. Note: it
// does not include --version/-V or --help/-h, which are handled outside the
// FlagSet (HasVersionFlag and flag.ErrHelp respectively).
func FlagNames() []string {
	fs := flag.NewFlagSet("fibcalc", flag.ContinueOnError)
	registerFlags(fs, &AppConfig{}, nil)
	var names []string
	fs.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	return names
}

// ParseConfig parses the command-line arguments and populates an AppConfig
// struct. It defines all the command-line flags, sets their default values, and
// handles the parsing process. After parsing, it performs validation on the
// resulting configuration.
//
// The function is designed to be testable by allowing the input arguments and
// output writer to be specified.
//
// Parameters:
//   - programName: The name of the program, used in the usage message.
//   - args: A slice of strings representing the command-line arguments
//     (typically os.Args[1:]).
//   - errorWriter: An io.Writer where parsing errors and usage information
//     will be printed.
//   - availableAlgos: A slice of valid algorithm names for validation.
//
// Returns:
//   - AppConfig: The populated configuration struct.
//   - error: An error if flag parsing fails or validation fails.
func ParseConfig(programName string, args []string, errorWriter io.Writer, availableAlgos []string) (AppConfig, error) {
	fs := flag.NewFlagSet(programName, flag.ContinueOnError)
	fs.SetOutput(errorWriter)

	config := AppConfig{}
	registerFlags(fs, &config, availableAlgos)
	setCustomUsage(fs)

	if err := fs.Parse(args); err != nil {
		return AppConfig{}, err
	}

	// fibcalc takes no positional argument. The flag package stops at the
	// first non-flag and leaves the rest in fs.Args(), so `fibcalc 100` used to
	// compute the default F(100000000), and `fibcalc 100 -n 5` or
	// `fibcalc -- -algo bogus` ignored every flag after the stray word and
	// exited 0 (audit 2026-11-07).
	if rest := fs.Args(); len(rest) > 0 {
		hint := ""
		if _, numErr := strconv.ParseUint(rest[0], 10, 64); numErr == nil {
			hint = fmt.Sprintf(" (for the index, use -n %s)", rest[0])
		}
		err := apperrors.NewConfigError("unexpected argument %q: fibcalc takes flags only%s", rest[0], hint)
		fmt.Fprintln(errorWriter, "Configuration error:", err)
		fs.Usage()
		return AppConfig{}, err
	}

	// Apply environment variable overrides for flags not explicitly set.
	// A malformed, explicitly-set override is a hard configuration error
	// rather than a silent fallback to the default.
	if err := applyEnvOverrides(&config, fs); err != nil {
		fmt.Fprintln(errorWriter, "Configuration error:", err)
		fs.Usage()
		return AppConfig{}, err
	}

	// Must follow applyEnvOverrides: the two agree on what counts as provided.
	markExplicitThresholds(&config, fs)

	config.Algo = strings.ToLower(config.Algo)
	config.Sequence = strings.ToLower(strings.TrimSpace(config.Sequence))
	if config.Sequence == "" {
		config.Sequence = DefaultSequence
	}
	config.Format = strings.ToLower(strings.TrimSpace(config.Format))
	if config.Format == "" {
		config.Format = DefaultFormat
	}
	config.Completion = strings.ToLower(strings.TrimSpace(config.Completion))
	config.GCControl = strings.ToLower(strings.TrimSpace(config.GCControl))
	config.LogLevel = strings.ToLower(strings.TrimSpace(config.LogLevel))
	config.TUITheme = strings.ToLower(strings.TrimSpace(config.TUITheme))
	config.ExpectedMerkleRoot = strings.ToLower(strings.TrimSpace(config.ExpectedMerkleRoot))
	config.MerkleChunkExplicit = isFlagSet(fs, "merkle-chunk")
	if err := config.Validate(availableAlgos); err != nil {
		fmt.Fprintln(errorWriter, "Configuration error:", err)
		fs.Usage()
		return AppConfig{}, err
	}
	return config, nil
}

// HasMachineOutput reports whether machine-readable stderr output is enabled
// for args (flag -machine / --machine before "--") or FIBCALC_MACHINE_OUTPUT.
func HasMachineOutput(args []string) bool {
	flagSet := false
	flagVal := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "-machine" || arg == "--machine" {
			flagSet = true
			flagVal = true
			continue
		}
		var rawVal string
		var matched bool
		if v, ok := strings.CutPrefix(arg, "-machine="); ok {
			rawVal, matched = v, true
		} else if v, ok := strings.CutPrefix(arg, "--machine="); ok {
			rawVal, matched = v, true
		}
		if matched {
			if b, err := strconv.ParseBool(rawVal); err == nil {
				flagSet = true
				flagVal = b
			}
		}
	}
	if flagSet {
		return flagVal
	}
	if envVal := os.Getenv(EnvPrefix + "MACHINE_OUTPUT"); envVal != "" {
		if b, err := parseBoolEnv(envVal); err == nil {
			return b
		}
	}
	return false
}

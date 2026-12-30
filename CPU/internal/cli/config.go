package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/cert"
	"github.com/agbruneau/Fib/CPU/internal/fib"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

// Default configuration constants.
const (
	DefaultN        uint64 = 100_000_000
	DefaultTimeout         = 5 * time.Minute
	DefaultAlgo            = "all"
	DefaultSequence        = "fib"
	SequenceFib            = "fib"
	SequenceLucas          = "lucas"
	SequencePair           = "pair"
	DefaultFormat          = "none"
	FormatNone             = "none"
	FormatBin              = "bin"
	FormatSci              = "sci"
)

var defaultAvailableAlgos = []string{"fast", "matrix"}

// BuildInfo carries version metadata injected at link time.
type BuildInfo struct {
	Version   string
	Commit    string
	BuildDate string
}

// AppConfig holds parsed and validated CLI configuration.
type AppConfig struct {
	N                  uint64
	Verbose            bool
	Details            bool
	Timeout            time.Duration
	Algo               string
	Sequence           string
	Threshold          int
	FFTThreshold       int
	StrassenThreshold  int
	OutputFile         string
	Quiet              bool
	MachineOutput      bool
	ProgressStderr     bool
	ShowValue          bool
	Format             string
	Precision          int
	List               string
	Range              string
	MemoryLimit        string
	MemoryLimitBytes   uint64
	GCControl          string
	LogLevel           string
	CPUProfile         string
	MemProfile         string
	CertOut            string
	MerkleChunk        string
	ChallengePrimes    int
	SignKey            string
	VerifyPath         string
	ExpectedMerkleRoot string
	VerifyPubkey       string
	RequireEd25519     bool
	CompareCertPath    string

	ThresholdExplicit         bool
	FFTThresholdExplicit      bool
	StrassenThresholdExplicit bool
	FormatExplicit            bool
	PrecisionExplicit         bool
	MerkleChunkExplicit       bool
	ChallengePrimesExplicit   bool
}

// IsListMode reports whether -list or -range is configured.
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

// EffectivePrecision returns the scientific precision, defaulting to 7 when unset.
func (c AppConfig) EffectivePrecision() int {
	if c.Precision < fibc.MinSciPrecision {
		return fibc.DefaultSciPrecision
	}
	if c.Precision > fibc.MaxSciPrecision {
		return fibc.MaxSciPrecision
	}
	return c.Precision
}

// IsCryptoActive reports whether calculation should emit or compare a TitanCert.
func (c AppConfig) IsCryptoActive() bool {
	return c.CertOut != "" || c.CompareCertPath != "" || c.SignKey != ""
}

// EffectiveChallengePrimes returns the challenge prime count, defaulting to 16.
func (c AppConfig) EffectiveChallengePrimes() int {
	if c.ChallengePrimes <= 0 {
		return cert.DefaultChallengePrimes
	}
	return c.ChallengePrimes
}

// EffectiveMerkleChunkBytes resolves the RFC 6962 Merkle chunk size in bytes.
func (c AppConfig) EffectiveMerkleChunkBytes() uint64 {
	if c.MerkleChunkExplicit || c.MerkleChunk != "" {
		v, err := ParseMerkleChunkSize(c.MerkleChunk)
		if err != nil {
			return 0
		}
		return v
	}
	if c.CertOut != "" || c.CompareCertPath != "" || c.ExpectedMerkleRoot != "" {
		return fibc.DefaultMerkleChunkBytes
	}
	return 0
}

// Validate checks semantic consistency of c across core, threshold, list, and crypto rules.
func (c AppConfig) Validate(availableAlgos []string) error {
	var problems []error
	add := func(format string, args ...any) {
		problems = append(problems, NewConfigError(format, args...))
	}

	c.validateCore(availableAlgos, add)
	c.validateThresholds(add)
	c.validateList(add)
	c.validateCrypto(add)

	return errors.Join(problems...)
}

func (c AppConfig) validateCore(availableAlgos []string, add func(string, ...any)) {
	if c.Timeout <= 0 {
		add("timeout value must be strictly positive")
	}
	if c.Precision < 0 || c.Precision > fibc.MaxSciPrecision || (c.PrecisionExplicit && c.Precision < fibc.MinSciPrecision) {
		add("precision must be between %d and %d: %d", fibc.MinSciPrecision, fibc.MaxSciPrecision, c.Precision)
	}
	c.validateEnumModes(add)
	if c.MemoryLimit != "" {
		if _, err := fib.ParseMemoryLimit(c.MemoryLimit); err != nil {
			add("invalid memory limit %q: %v", c.MemoryLimit, err)
		}
	}
	algos := availableAlgos
	if algos == nil {
		algos = defaultAvailableAlgos
	}
	if c.Algo != "all" && !slices.Contains(algos, c.Algo) {
		add("unrecognized algorithm: '%s'. Valid algorithms are: 'all' or [%s]",
			c.Algo, strings.Join(algos, ", "))
	}
}

func (c AppConfig) validateEnumModes(add func(string, ...any)) {
	switch strings.ToLower(strings.TrimSpace(c.Sequence)) {
	case "", SequenceFib, SequenceLucas, SequencePair:
	default:
		add("unrecognized sequence: '%s'. Valid sequences are: fib, lucas, pair", c.Sequence)
	}
	switch strings.ToLower(strings.TrimSpace(c.Format)) {
	case "", FormatNone, FormatBin, FormatSci:
	default:
		add("unrecognized format: '%s'. Valid formats are: none, bin, sci", c.Format)
	}
	switch strings.ToLower(strings.TrimSpace(c.GCControl)) {
	case "", string(fib.GCModeAuto), string(fib.GCModeAggressive), string(fib.GCModeDisabled):
	default:
		add("unrecognized gc-control mode: '%s'. Valid modes are: auto, aggressive, disabled", c.GCControl)
	}
	switch strings.ToLower(strings.TrimSpace(c.LogLevel)) {
	case "", "off", "error", "warn", "warning", "info", "debug":
	default:
		add("unrecognized log-level: '%s'. Valid levels are: off, error, warn, info, debug", c.LogLevel)
	}
}

func (c AppConfig) validateThresholds(add func(string, ...any)) {
	if c.Threshold < fib.ThresholdDisabled {
		add("parallelism threshold must be >= %d (%d disables parallelism, 0 is auto): %d",
			fib.ThresholdDisabled, fib.ThresholdDisabled, c.Threshold)
	}
	if c.FFTThreshold < fib.ThresholdDisabled {
		add("FFT threshold must be >= %d (%d disables FFT, 0 is auto): %d",
			fib.ThresholdDisabled, fib.ThresholdDisabled, c.FFTThreshold)
	}
	if c.StrassenThreshold < 0 {
		add("Strassen threshold cannot be negative: %d", c.StrassenThreshold)
	}
}

func (c AppConfig) validateList(add func(string, ...any)) {
	if c.IsListMode() {
		if _, err := ParseListSpec(c.List, c.Range); err != nil {
			add("%v", err)
		}
	}
}

func (c AppConfig) validateCrypto(add func(string, ...any)) {
	c.validateCryptoValues(add)
	c.validateCryptoCombos(add)
}

func (c AppConfig) validateCryptoValues(add func(string, ...any)) {
	if c.ChallengePrimes < 0 || c.ChallengePrimes > cert.MaxChallengePrimes ||
		(c.ChallengePrimes != 0 && c.ChallengePrimes < cert.MinChallengePrimes) ||
		(c.ChallengePrimesExplicit && c.ChallengePrimes < cert.MinChallengePrimes) {
		add("challenge-primes must be between %d and %d: %d",
			cert.MinChallengePrimes, cert.MaxChallengePrimes, c.ChallengePrimes)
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

func (c AppConfig) validateCryptoCombos(add func(string, ...any)) {
	hasCertOrCompare := c.CertOut != "" || c.CompareCertPath != ""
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
	c.validateVerifyCombos(add)
}

func (c AppConfig) validateVerifyCombos(add func(string, ...any)) {
	if c.VerifyPath == "" {
		return
	}
	if c.CertOut != "" || c.SignKey != "" || c.IsListMode() || c.OutputFile != "" {
		add("--verify is incompatible with --cert-out, --sign-key, --list, --range, and --output")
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

func registerFlags(fs *flag.FlagSet, config *AppConfig, availableAlgos []string) {
	if availableAlgos == nil {
		availableAlgos = defaultAvailableAlgos
	}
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
	fs.StringVar(&config.OutputFile, "output", "", "Output file path for the result.")
	fs.StringVar(&config.OutputFile, "o", "", "Output file path (shorthand).")
	fs.BoolVar(&config.Quiet, "quiet", false, "Quiet mode - minimal output for scripts.")
	fs.BoolVar(&config.Quiet, "q", false, "Quiet mode (shorthand).")
	fs.BoolVar(&config.MachineOutput, "machine", false, "Machine-readable output: no ANSI colors (for scripts and CI).")
	fs.BoolVar(&config.ProgressStderr, "progress-stderr", false, "Emit structured [worker] progress lines to stderr when N >= 1000000 (compatible with -machine -q).")
	fs.BoolVar(&config.ShowValue, "calculate", false, "Display the calculated value (disabled by default).")
	fs.BoolVar(&config.ShowValue, "c", false, "Display the calculated value (shorthand).")
	fs.StringVar(&config.Format, "format", DefaultFormat, "Output format: none (default summary), bin (FIBC v1 binary), or sci (O(1) scientific).")
	fs.IntVar(&config.Precision, "precision", fibc.DefaultSciPrecision, "Significant digits for O(1) scientific notation (1..34).")
	fs.StringVar(&config.List, "list", "", "Compute a Fibonacci list: N (0..N), A..B (range), or n1,n2,... (indices).")
	fs.StringVar(&config.Range, "range", "", "Compute a contiguous Fibonacci range A..B.")
	fs.StringVar(&config.MemoryLimit, "memory-limit", "", "Maximum memory budget (e.g., 8G, 512M). Aborts with a config error if the estimate exceeds it.")
	fs.StringVar(&config.GCControl, "gc-control", "auto", "GC control during calculation (auto, aggressive, disabled).")
	fs.StringVar(&config.LogLevel, "log-level", "off", "Diagnostic log verbosity on stderr (off, error, warn, info, debug).")
	fs.StringVar(&config.CPUProfile, "cpuprofile", "", "Write a pprof CPU profile of the run to this file.")
	fs.StringVar(&config.MemProfile, "memprofile", "", "Write a pprof heap profile, taken after the run, to this file.")
	fs.StringVar(&config.CertOut, "cert-out", "", "Write a TitanCert v1.1/v1.2 JSON cryptographic attestation for F(N)/L(N) to this file.")
	fs.StringVar(&config.MerkleChunk, "merkle-chunk", "", "RFC 6962 Merkle chunk size (0 disables; power-of-2 in 1M..64M; default 16M with -cert-out).")
	fs.IntVar(&config.ChallengePrimes, "challenge-primes", cert.DefaultChallengePrimes, "Number of 63-bit CSPRNG challenge primes for TitanCert/verification (16..32).")
	fs.StringVar(&config.SignKey, "sign-key", "", "Optional Ed25519 private key file to sign the emitted TitanCert v1.1/v1.2.")
	fs.StringVar(&config.VerifyPath, "verify", "", "Verify a .fibc/.lucc frame stream or .cert.json TitanCert file and exit.")
	fs.StringVar(&config.ExpectedMerkleRoot, "merkle-root", "", "Expected 64-hex RFC 6962 Merkle root SHA-256 for -verify.")
	fs.StringVar(&config.VerifyPubkey, "verify-pubkey", "", "Expected Ed25519 public key file for -verify or -compare-cert.")
	fs.BoolVar(&config.RequireEd25519, "require-ed25519", false, "Require a valid Ed25519 signature when verifying a TitanCert.")
	fs.StringVar(&config.CompareCertPath, "compare-cert", "", "Compare the generated or verified TitanCert against an external certificate file.")
}

func setCustomUsage(fs *flag.FlagSet, args []string) {
	fs.Usage = func() {
		noColor := isFlagSet(fs, "machine", "quiet", "q") || HasMachineOutput(args) || hasQuietOutput(args)
		pal := newPalette(noColor)
		out := fs.Output()

		_, _ = fmt.Fprintf(out, "\n%sFibonacci Calculator%s\n", pal.bold, pal.reset)
		_, _ = fmt.Fprintf(out, "High-performance modular Fibonacci calculator.\n\n")
		_, _ = fmt.Fprintf(out, "%sUsage:%s\n  %s [flags]\n\n%sFlags:%s\n", pal.warning, pal.reset, fs.Name(), pal.warning, pal.reset)

		fs.VisitAll(func(f *flag.Flag) {
			name, usage := flag.UnquoteUsage(f)
			flagSig := "-" + f.Name
			if name != "" {
				flagSig += " " + name
			}
			_, _ = fmt.Fprintf(out, "  %s%-25s%s %s", pal.primary, flagSig, pal.reset, usage)
			if f.DefValue != "" && f.DefValue != "0" && f.DefValue != "false" {
				_, _ = fmt.Fprintf(out, " %s(default %s)%s", pal.secondary, f.DefValue, pal.reset)
			}
			_, _ = fmt.Fprintln(out)
		})

		_, _ = fmt.Fprintf(out, "  %s%-25s%s %s\n", pal.primary, "-version, -V", pal.reset, "Print version information and exit.")
		_, _ = fmt.Fprintf(out, "  %s%-25s%s %s\n", pal.primary, "-h, --help", pal.reset, "Show this help and exit.")
		_, _ = fmt.Fprintln(out)
	}
}

// ParseConfig parses CLI arguments and FIBCALC_* environment overrides into AppConfig.
func ParseConfig(programName string, args []string, errorWriter io.Writer, availableAlgos []string) (AppConfig, error) {
	if errorWriter == nil {
		errorWriter = io.Discard
	}
	if availableAlgos == nil {
		availableAlgos = defaultAvailableAlgos
	}

	fs := flag.NewFlagSet(programName, flag.ContinueOnError)
	fs.SetOutput(errorWriter)

	config := AppConfig{}
	registerFlags(fs, &config, availableAlgos)
	setCustomUsage(fs, args)

	if err := fs.Parse(args); err != nil {
		return AppConfig{}, err
	}

	if rest := fs.Args(); len(rest) > 0 {
		hint := ""
		if _, numErr := strconv.ParseUint(rest[0], 10, 64); numErr == nil {
			hint = fmt.Sprintf(" (for the index, use -n %s)", rest[0])
		}
		err := NewConfigError("unexpected argument %q: fibcalc takes flags only%s", rest[0], hint)
		_, _ = fmt.Fprintln(errorWriter, "Configuration error:", err)
		fs.Usage()
		return AppConfig{}, err
	}

	if err := applyEnvOverrides(&config, fs); err != nil {
		_, _ = fmt.Fprintln(errorWriter, "Configuration error:", err)
		fs.Usage()
		return AppConfig{}, err
	}

	markExplicitFlags(&config, fs)

	config.Algo = strings.ToLower(config.Algo)
	config.Sequence = strings.ToLower(strings.TrimSpace(config.Sequence))
	if config.Sequence == "" {
		config.Sequence = DefaultSequence
	}
	config.Format = strings.ToLower(strings.TrimSpace(config.Format))
	if config.Format == "" {
		config.Format = DefaultFormat
	}
	config.GCControl = strings.ToLower(strings.TrimSpace(config.GCControl))
	config.LogLevel = strings.ToLower(strings.TrimSpace(config.LogLevel))
	config.ExpectedMerkleRoot = strings.ToLower(strings.TrimSpace(config.ExpectedMerkleRoot))

	if err := config.Validate(availableAlgos); err != nil {
		_, _ = fmt.Fprintln(errorWriter, "Configuration error:", err)
		fs.Usage()
		return AppConfig{}, err
	}
	return config, nil
}

// ApplyAdaptiveThresholds resolves zero-valued thresholds using runtime CPU count.
func ApplyAdaptiveThresholds(cfg AppConfig) AppConfig {
	numCPU := max(runtime.GOMAXPROCS(0), 1)
	if cfg.Threshold == 0 {
		cfg.Threshold = parallelThresholdFromCPUCount(numCPU)
	}
	if cfg.FFTThreshold == 0 {
		cfg.FFTThreshold = fib.DefaultFFTThreshold
	}
	if cfg.StrassenThreshold == 0 {
		if numCPU >= 4 {
			cfg.StrassenThreshold = fib.DefaultStrassenThreshold
		} else {
			cfg.StrassenThreshold = 2 * fib.DefaultStrassenThreshold
		}
	}
	return cfg
}

func parallelThresholdFromCPUCount(numCPU int) int {
	switch {
	case numCPU <= 1:
		return 0
	case numCPU <= 16:
		return fib.DefaultParallelThreshold
	default:
		return 2 * fib.DefaultParallelThreshold
	}
}

// HasVersionFlag reports whether args contains --version, -version, or -V before "--".
func HasVersionFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--version" || arg == "-version" || arg == "-V" {
			return true
		}
	}
	return false
}

// PrintVersion prints the 5-line version block to out.
func PrintVersion(out io.Writer, info BuildInfo) {
	if out == nil {
		return
	}
	version := fallbackBuildField(info.Version, "dev")
	commit := fallbackBuildField(info.Commit, "unknown")
	buildDate := fallbackBuildField(info.BuildDate, "unknown")
	_, _ = fmt.Fprintf(out, "fibcalc %s\n", version)
	_, _ = fmt.Fprintf(out, "  Commit:     %s\n", commit)
	_, _ = fmt.Fprintf(out, "  Built:      %s\n", buildDate)
	_, _ = fmt.Fprintf(out, "  Go version: %s\n", runtime.Version())
	_, _ = fmt.Fprintf(out, "  OS/Arch:    %s/%s\n", runtime.GOOS, runtime.GOARCH)
}

func fallbackBuildField(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// HasMachineOutput reports whether machine-readable stderr output is enabled via
// -machine / --machine (before "--") or FIBCALC_MACHINE_OUTPUT.
func HasMachineOutput(args []string) bool {
	return hasBoolFlagOrEnv(args, "MACHINE_OUTPUT", "-machine", "--machine")
}

func hasQuietOutput(args []string) bool {
	return hasBoolFlagOrEnv(args, "QUIET", "-q", "--q", "-quiet", "--quiet")
}

func hasBoolFlagOrEnv(args []string, envKey string, names ...string) bool {
	flagSet := false
	flagVal := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if matched, val := matchBoolArg(arg, names...); matched {
			flagSet = true
			flagVal = val
		}
	}
	if flagSet {
		return flagVal
	}
	if envVal := envLookup(envKey); envVal != "" {
		if b, err := parseBoolEnv(envVal); err == nil {
			return b
		}
	}
	return false
}

func matchBoolArg(arg string, names ...string) (matched, val bool) {
	for _, name := range names {
		if arg == name {
			return true, true
		}
		if rawVal, ok := strings.CutPrefix(arg, name+"="); ok {
			if b, err := strconv.ParseBool(rawVal); err == nil {
				return true, b
			}
		}
	}
	return false, false
}

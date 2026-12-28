package completion

// FlagCompletion describes a CLI flag for shell completion generation.
// All shell completion functions generate from this registry, so adding
// a new flag only requires appending to flagRegistry. TestFlagRegistryInSyncWithConfig
// enforces that this list stays in sync with config.registerFlags (the canonical
// flag set), so a new CLI flag added there fails the build until it is added here.
type FlagCompletion struct {
	Long                 string   // long flag name without "--" (e.g., "help")
	Short                string   // short flag without "-" (e.g., "h")
	Help                 string   // description text
	Values               []string // suggested completion values (nil = boolean/no suggestions)
	ValueName            string   // label for the value in zsh (e.g., "number", "duration")
	IsFile               bool     // true if the flag takes a file path
	IsAlgo               bool     // true if values come from algorithm list (dynamic)
	OmitPowerShellSwitch bool     // true if PowerShell omits a dedicated static value switch entry
}

// flagRegistry is the central list of all CLI flags for completion generation.
// The order matches the original completion output for each shell.
var flagRegistry = []FlagCompletion{
	{Long: "help", Short: "h", Help: "Show help message"},
	{Long: "version", Short: "V", Help: "Show version information"},
	{Short: "n", Help: "Fibonacci index to calculate", ValueName: "number"},
	{Long: "verbose", Short: "v", Help: "Display the full result value (can be very long)"},
	{Long: "details", Short: "d", Help: "Show performance details"},
	{Long: "timeout", Help: "Maximum execution time", Values: []string{"1m", "5m", "10m", "30m", "1h"}, ValueName: "duration"},
	{Long: "algo", Help: "Algorithm to use", IsAlgo: true, ValueName: "algorithm"},
	{Long: "sequence", Help: "Sequence to compute (fib, lucas, pair)", Values: []string{"fib", "lucas", "pair"}, ValueName: "sequence"},
	// "-1" disables the threshold outright (config.ThresholdDisabled); it is a
	// valid value since audit H-02 and is what calibration persists when the
	// sequential / no-FFT baseline wins, so it belongs in the suggestions.
	{Long: "threshold", Help: "Parallelism threshold in bits (-1 disables)", Values: []string{"-1", "1024", "2048", "4096", "8192", "16384"}, ValueName: "bits", OmitPowerShellSwitch: true},
	{Long: "fft-threshold", Help: "FFT threshold in bits (-1 disables)", Values: []string{"-1", "100000", "500000", "1000000"}, ValueName: "bits", OmitPowerShellSwitch: true},
	{Long: "strassen-threshold", Help: "Strassen threshold", Values: []string{"1024", "2048", "3072", "4096"}, ValueName: "bits", OmitPowerShellSwitch: true},
	{Long: "calibrate", Help: "Run calibration mode"},
	{Long: "auto-calibrate", Help: "Enable auto-calibration"},
	{Long: "calibration-profile", Help: "Calibration profile file", IsFile: true, ValueName: "file"},
	{Long: "output", Short: "o", Help: "Output file path", IsFile: true, ValueName: "file"},
	{Long: "quiet", Short: "q", Help: "Quiet mode for scripts"},
	{Long: "machine", Help: "Machine-readable output (no ANSI colors)"},
	{Long: "progress-stderr", Help: "Emit structured [worker] progress lines to stderr"},
	{Long: "completion", Help: "Generate completion script", Values: []string{"bash", "zsh", "fish", "powershell"}, ValueName: "shell"},
	{Long: "calculate", Short: "c", Help: "Display the calculated value (disabled by default)"},
	{Long: "tui", Help: "Launch interactive TUI dashboard"},
	{Long: "format", Help: "Output format (none, bin, sci)", Values: []string{"none", "bin", "sci"}, ValueName: "format"},
	{Long: "precision", Help: "Significant digits for O(1) scientific notation (1..34)", Values: []string{"1", "7", "17", "34"}, ValueName: "digits"},
	{Long: "list", Help: "Compute a Fibonacci list: N, A..B, or n1,n2,...", ValueName: "spec"},
	{Long: "range", Help: "Compute a contiguous Fibonacci range A..B", ValueName: "range"},
	{Long: "memory-limit", Help: "Maximum memory budget (e.g., 8G, 512M)", ValueName: "size"},
	{Long: "gc-control", Help: "GC control during calculation", Values: []string{"auto", "aggressive", "disabled"}, ValueName: "mode"},
	{Long: "log-level", Help: "Diagnostic log verbosity on stderr", Values: []string{"off", "error", "warn", "info", "debug"}, ValueName: "level"},
	{Long: "tui-theme", Help: "TUI palette", Values: []string{"dark", "high-contrast"}, ValueName: "theme"},
	{Long: "profile-max-age", Help: "Freshness window for a cached calibration profile", ValueName: "duration"},
	{Long: "cpuprofile", Help: "Write a pprof CPU profile to this file", IsFile: true, ValueName: "file"},
	{Long: "memprofile", Help: "Write a pprof heap profile to this file", IsFile: true, ValueName: "file"},
	{Long: "cert-out", Help: "Write a TitanCert v1.1 JSON attestation file", IsFile: true, ValueName: "file"},
	{Long: "merkle-chunk", Help: "RFC 6962 Merkle chunk size (0 or 1M..64M)", Values: []string{"0", "1M", "4M", "16M", "64M"}, ValueName: "size", OmitPowerShellSwitch: true},
	{Long: "challenge-primes", Help: "Interactive 63-bit challenge prime count (16..32)", Values: []string{"16", "24", "32"}, ValueName: "count", OmitPowerShellSwitch: true},
	{Long: "sign-key", Help: "Ed25519 private key file to sign TitanCert v1.1", IsFile: true, ValueName: "file"},
	{Long: "verify", Help: "Verify a .fibc or .cert.json file", IsFile: true, ValueName: "file"},
	{Long: "merkle-root", Help: "Expected RFC 6962 Merkle root SHA-256 for -verify", ValueName: "sha256"},
	{Long: "verify-pubkey", Help: "Expected Ed25519 public key file for verification", IsFile: true, ValueName: "file"},
	{Long: "require-ed25519", Help: "Require valid Ed25519 signature on verified TitanCert"},
	{Long: "compare-cert", Help: "Compare certificate against an external TitanCert JSON file", IsFile: true, ValueName: "file"},
}

// flagKey returns the identifier used for lookups: Long name if present, else Short.
func flagKey(f FlagCompletion) string {
	if f.Long != "" {
		return f.Long
	}
	return f.Short
}

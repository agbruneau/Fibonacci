package cli

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Target constants.
const (
	TargetLocal = "local"
	TargetColab = "colab"
)

// Engine constants.
const (
	EngineAuto      = "auto"
	EngineCPUFlint  = "cpu-flint"
	EngineCUDACuFFT = "cuda-cufft"
	EngineCUDANTT   = "cuda-ntt"
	// EngineAutoGPU marks --engine auto on a Colab GPU target prior to J1/J2 engine delivery.
	EngineAutoGPU = "auto-gpu"
)

// Accelerator constants (case-sensitive).
const (
	AccelCPU  = "cpu"
	AccelT4   = "T4"
	AccelL4   = "L4"
	AccelA100 = "A100"
	AccelG4   = "G4"
	AccelH100 = "H100"
)

// Colab action constants.
const (
	ColabActionStatus  = "status"
	ColabActionUsage   = "usage"
	ColabActionStopAll = "stop-all"
	ColabActionDoctor  = "doctor"
)

// DefaultTimeout is the default global orchestrator wall timeout.
const DefaultTimeout = 15 * time.Minute

// RootUsage matches PRD 5.1 byte-for-byte.
const RootUsage = "" +
	"usage: fibaccel run [OPTIONS] N\n" +
	"       fibaccel verify [OPTIONS] <file.fibc>\n" +
	"       fibaccel bench [OPTIONS] N [N...]\n" +
	"       fibaccel colab <status|usage|stop-all|doctor> [OPTIONS]\n" +
	"       fibaccel --help | -h\n" +
	"       fibaccel --version | -V\n"

// RunUsage describes the run subcommand.
const RunUsage = "" +
	"usage: fibaccel run [OPTIONS] N\n" +
	"\n" +
	"Options:\n" +
	"  --target <local|colab>                 Execution target (default: local)\n" +
	"  --engine <auto|cpu-flint|cuda-cufft|cuda-ntt>\n" +
	"                                         Compute engine (default: auto)\n" +
	"  --accelerator <cpu|T4|L4|A100|G4|H100> Colab accelerator (default: cpu on colab)\n" +
	"  --high-mem                             Request Colab high-RAM VM (ignored on L4)\n" +
	"  --session NAME                         Reuse or create named Colab session\n" +
	"  --keep                                 Keep created Colab session alive\n" +
	"  --threads N                            Worker thread count >= 0 (cpu-flint only)\n" +
	"  --allow-slow-fp64                      Allow cuda-cufft on T4/L4/G4\n" +
	"  --timeout DURATION                     Global wall timeout > 0 (default: 15m)\n" +
	"  --remote-build                         Build CUDA binary on Colab VM\n" +
	"  --export-bin PATH                      Export canonical FIBC v1 file\n" +
	"  --zstd                                 Wrap --export-bin output in zstd frame\n" +
	"  --export-dec PATH                      Export decimal output (cpu-flint only)\n" +
	"  --fibgo-bin PATH                       Path to local fibcalc binary\n" +
	"  --no-fibgo                             Disable external fibcalc cross-check\n" +
	"  --colab-config PATH                    Path to colab CLI config directory\n" +
	"  --json                                 Emit canonical JSON (schema_version 1)\n" +
	"  --quiet, -q                            Suppress progress lines on stderr\n" +
	"  --help, -h                             Show this help message\n"

// VerifyUsage describes the verify subcommand.
const VerifyUsage = "" +
	"usage: fibaccel verify [OPTIONS] <file.fibc>\n" +
	"\n" +
	"Options:\n" +
	"  --parity             Verify full SHA-256 parity against FibGo (N <= 10^8)\n" +
	"  --fibgo-bin PATH     Path to local fibcalc binary\n" +
	"  --no-fibgo           Disable external fibcalc cross-check\n" +
	"  --json               Emit canonical JSON (schema_version 1)\n" +
	"  --quiet, -q          Suppress progress lines on stderr\n" +
	"  --help, -h           Show this help message\n"

// BenchUsage describes the bench subcommand.
const BenchUsage = "" +
	"usage: fibaccel bench [OPTIONS] N [N...]\n" +
	"\n" +
	"Options:\n" +
	"  --target <local|colab>                 Execution target (default: local)\n" +
	"  --engine <auto|cpu-flint|cuda-cufft|cuda-ntt>\n" +
	"                                         Compute engine (default: auto)\n" +
	"  --accelerator <cpu|T4|L4|A100|G4|H100> Colab accelerator (default: cpu on colab)\n" +
	"  --high-mem                             Request Colab high-RAM VM (ignored on L4)\n" +
	"  --session NAME                         Reuse or create named Colab session\n" +
	"  --keep                                 Keep created Colab session alive\n" +
	"  --threads N                            Worker thread count >= 0 (cpu-flint only)\n" +
	"  --allow-slow-fp64                      Allow cuda-cufft on T4/L4/G4\n" +
	"  --timeout DURATION                     Global wall timeout > 0 (default: 15m)\n" +
	"  --remote-build                         Build CUDA binary on Colab VM\n" +
	"  --warmup N                             Warmup runs >= 0 (default: 1)\n" +
	"  --runs N                               Measured runs >= 1 (default: 5)\n" +
	"  --out PATH                             Write structured audit report to PATH\n" +
	"  --fibgo-bin PATH                       Path to local fibcalc binary\n" +
	"  --no-fibgo                             Disable external fibcalc cross-check\n" +
	"  --colab-config PATH                    Path to colab CLI config directory\n" +
	"  --json                                 Emit canonical JSON (schema_version 1)\n" +
	"  --quiet, -q                            Suppress progress lines on stderr\n" +
	"  --help, -h                             Show this help message\n"

// ColabUsage describes the colab subcommand.
const ColabUsage = "" +
	"usage: fibaccel colab <status|usage|stop-all|doctor> [OPTIONS]\n" +
	"\n" +
	"Actions:\n" +
	"  status               Show active Colab sessions and orphan endpoints\n" +
	"  usage                Show Compute Units balance and active rate\n" +
	"  stop-all             Terminate all active Colab sessions and orphans\n" +
	"  doctor               Verify WSL/Linux, SSH key, ADC scopes, and build tools\n" +
	"\n" +
	"Options:\n" +
	"  --yes                Confirm stop-all without interactive prompt (required non-TTY)\n" +
	"  --check-mcp          Include Windows colab-mcp verification (doctor only)\n" +
	"  --colab-config PATH  Path to colab CLI config directory\n" +
	"  --json               Emit canonical JSON (schema_version 1)\n" +
	"  --quiet, -q          Suppress progress lines on stderr\n" +
	"  --help, -h           Show this help message\n"

// Action identifies the parsed top-level CLI operation.
type Action int

const (
	// ActionHelp outputs root or subcommand help text.
	ActionHelp Action = iota
	// ActionVersion outputs version metadata.
	ActionVersion
	// ActionRun dispatches the run subcommand.
	ActionRun
	// ActionVerify dispatches the verify subcommand.
	ActionVerify
	// ActionBench dispatches the bench subcommand.
	ActionBench
	// ActionColab dispatches the colab subcommand.
	ActionColab
)

// TargetConfig captures shared targeting and engine configuration for run and bench.
type TargetConfig struct {
	Target          string
	Engine          string
	EffectiveEngine string
	Accelerator     string
	Session         string
	FibGoBin        string
	ColabConfig     string
	Threads         int
	Timeout         time.Duration
	HighMem         bool
	Keep            bool
	AllowSlowFP64   bool
	RemoteBuild     bool
	NoFibGo         bool
	JSON            bool
	Quiet           bool

	acceleratorSet bool
	threadsSet     bool
}

// RunConfig holds validated options and operand for fibaccel run.
type RunConfig struct {
	TargetConfig
	N         uint64
	ExportBin string
	ExportDec string
	Zstd      bool
}

// VerifyConfig holds validated options and file path for fibaccel verify.
type VerifyConfig struct {
	File     string
	FibGoBin string
	Parity   bool
	NoFibGo  bool
	JSON     bool
	Quiet    bool
}

// BenchConfig holds validated options and operands for fibaccel bench.
type BenchConfig struct {
	TargetConfig
	Warmup int
	Runs   int
	Out    string
	Ns     []uint64
}

// ColabConfig holds validated options and action for fibaccel colab.
type ColabConfig struct {
	Action      string
	ColabConfig string
	Yes         bool
	CheckMCP    bool
	JSON        bool
	Quiet       bool
}

// Command holds the complete result of parsing and static validation.
type Command struct {
	Action   Action
	HelpText string
	Quiet    bool
	JSON     bool
	Warnings []string
	Run      RunConfig
	Verify   VerifyConfig
	Bench    BenchConfig
	Colab    ColabConfig
}

// Parse parses and statically validates CLI arguments according to PRD 5.1-5.2 and ADR-0001 D2.
func Parse(args []string) (Command, error) {
	if len(args) == 0 {
		return Command{}, errors.New("missing command (run 'fibaccel --help' for usage)")
	}

	first := args[0]
	if first == "--help" || first == "-h" {
		return Command{Action: ActionHelp, HelpText: RootUsage}, nil
	}

	if !isSubcommand(first) {
		if first == "--version" || first == "-V" {
			if len(args) != 1 {
				return Command{}, errors.New("--version takes no additional arguments")
			}
			return Command{Action: ActionVersion}, nil
		}
		if strings.HasPrefix(first, "-") {
			return Command{}, fmt.Errorf("unknown option %q", first)
		}
		return Command{}, fmt.Errorf("unknown command %q", first)
	}

	if hasHelpBeforeTerminator(args[1:]) {
		return Command{Action: ActionHelp, HelpText: subcommandUsage(first)}, nil
	}

	switch first {
	case "run":
		return parseRun(args[1:])
	case "verify":
		return parseVerify(args[1:])
	case "bench":
		return parseBench(args[1:])
	case "colab":
		return parseColab(args[1:])
	default:
		return Command{}, fmt.Errorf("unknown command %q", first)
	}
}

func isSubcommand(name string) bool {
	switch name {
	case "run", "verify", "bench", "colab":
		return true
	default:
		return false
	}
}

func subcommandUsage(name string) string {
	switch name {
	case "run":
		return RunUsage
	case "verify":
		return VerifyUsage
	case "bench":
		return BenchUsage
	case "colab":
		return ColabUsage
	default:
		return RootUsage
	}
}

func hasHelpBeforeTerminator(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--help" || a == "-h" {
			return true
		}
	}
	return false
}

// ParseUint64Strict validates strict byte-by-byte ^[0-9]+$ before uint64 conversion.
func ParseUint64Strict(s string) (uint64, error) {
	if s == "" {
		return 0, errors.New("operand N must not be empty")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid N %q: ASCII digits 0-9 required", s)
		}
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("operand N %q overflows uint64", s)
	}
	return v, nil
}

// ParseIntNonNegativeStrict parses a strict ASCII non-negative integer bounded by math.MaxInt.
func ParseIntNonNegativeStrict(flagName, s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("%s requires a non-negative integer", flagName)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid %s value %q: expected non-negative integer", flagName, s)
		}
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil || v > math.MaxInt {
		return 0, fmt.Errorf("%s value %q out of range", flagName, s)
	}
	return int(v), nil
}

// ValidateSessionName checks ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$.
func ValidateSessionName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	if !isAlphaNum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		b := s[i]
		if !isAlphaNum(b) && b != '.' && b != '_' && b != '-' {
			return false
		}
	}
	return true
}

func isAlphaNum(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

// ResolveEffectiveEngine centralizes --engine auto resolution per ADR-0001 D2.
// In J0, local or cpu accelerator resolves to cpu-flint; GPU accelerators resolve to EngineAutoGPU.
func ResolveEffectiveEngine(target, accelerator, engine string) string {
	if engine != EngineAuto {
		return engine
	}
	if target == TargetLocal || accelerator == AccelCPU {
		return EngineCPUFlint
	}
	return EngineAutoGPU
}

func defaultTargetConfig() TargetConfig {
	return TargetConfig{
		Target:  TargetLocal,
		Engine:  EngineAuto,
		Timeout: DefaultTimeout,
	}
}

func parseRun(args []string) (Command, error) {
	cfg := RunConfig{TargetConfig: defaultTargetConfig()}
	var positionals []string

	afterTerminator := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !afterTerminator && arg == "--" {
			afterTerminator = true
			continue
		}
		if afterTerminator || !strings.HasPrefix(arg, "-") {
			positionals = append(positionals, arg)
			continue
		}
		name, val, hasEq := splitFlag(arg)
		consumed, err := applyRunFlag(&cfg, name, val, hasEq, args, i)
		if err != nil {
			return Command{}, err
		}
		if consumed {
			i++
		}
	}

	if len(positionals) != 1 {
		return Command{}, fmt.Errorf("run expects exactly 1 positional argument N, got %d", len(positionals))
	}
	nVal, err := ParseUint64Strict(positionals[0])
	if err != nil {
		return Command{}, err
	}
	cfg.N = nVal

	warnings, err := validateTargetConfig(&cfg.TargetConfig)
	if err != nil {
		return Command{}, err
	}
	if exportErr := validateRunExports(&cfg); exportErr != nil {
		return Command{}, exportErr
	}

	return Command{
		Action:   ActionRun,
		Quiet:    cfg.Quiet,
		JSON:     cfg.JSON,
		Warnings: warnings,
		Run:      cfg,
	}, nil
}

func applyRunFlag(cfg *RunConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	switch name {
	case "--export-bin", "--export-dec":
		v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
		if err != nil {
			return false, err
		}
		if name == "--export-bin" {
			cfg.ExportBin = v
		} else {
			cfg.ExportDec = v
		}
		return consumed, nil
	case "--zstd":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.Zstd = true
		return false, nil
	default:
		return applyTargetFlag(&cfg.TargetConfig, name, val, hasEq, args, idx)
	}
}

func parseBench(args []string) (Command, error) {
	cfg := BenchConfig{
		TargetConfig: defaultTargetConfig(),
		Warmup:       1,
		Runs:         5,
	}
	var positionals []string

	afterTerminator := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !afterTerminator && arg == "--" {
			afterTerminator = true
			continue
		}
		if afterTerminator || !strings.HasPrefix(arg, "-") {
			positionals = append(positionals, arg)
			continue
		}
		name, val, hasEq := splitFlag(arg)
		consumed, err := applyBenchFlag(&cfg, name, val, hasEq, args, i)
		if err != nil {
			return Command{}, err
		}
		if consumed {
			i++
		}
	}

	if len(positionals) < 1 {
		return Command{}, errors.New("bench requires at least 1 positional argument N")
	}
	cfg.Ns = make([]uint64, 0, len(positionals))
	for _, p := range positionals {
		nVal, err := ParseUint64Strict(p)
		if err != nil {
			return Command{}, err
		}
		cfg.Ns = append(cfg.Ns, nVal)
	}

	warnings, err := validateTargetConfig(&cfg.TargetConfig)
	if err != nil {
		return Command{}, err
	}

	return Command{
		Action:   ActionBench,
		Quiet:    cfg.Quiet,
		JSON:     cfg.JSON,
		Warnings: warnings,
		Bench:    cfg,
	}, nil
}

func applyBenchFlag(cfg *BenchConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	switch name {
	case "--warmup":
		v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
		if err != nil {
			return false, err
		}
		parsed, err := ParseIntNonNegativeStrict("--warmup", v)
		if err != nil {
			return false, err
		}
		cfg.Warmup = parsed
		return consumed, nil
	case "--runs":
		v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
		if err != nil {
			return false, err
		}
		parsed, err := ParseIntNonNegativeStrict("--runs", v)
		if err != nil {
			return false, err
		}
		if parsed < 1 {
			return false, errors.New("--runs must be >= 1")
		}
		cfg.Runs = parsed
		return consumed, nil
	case "--out":
		v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
		if err != nil {
			return false, err
		}
		cfg.Out = v
		return consumed, nil
	default:
		return applyTargetFlag(&cfg.TargetConfig, name, val, hasEq, args, idx)
	}
}

func applyTargetFlag(cfg *TargetConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	switch name {
	case "--target", "--engine", "--accelerator", "--session", "--threads", "--timeout", "--fibgo-bin", "--colab-config":
		return applyTargetValueFlag(cfg, name, val, hasEq, args, idx)
	case "--high-mem", "--keep", "--allow-slow-fp64", "--remote-build", "--no-fibgo", "--json", "--quiet", "-q":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		applyTargetBoolFlag(cfg, name)
		return false, nil
	default:
		return false, fmt.Errorf("unknown option %q", name)
	}
}

func applyTargetValueFlag(cfg *TargetConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
	if err != nil {
		return false, err
	}
	switch name {
	case "--target", "--engine", "--accelerator", "--session":
		if pErr := applyColabAndEngineValue(cfg, name, v); pErr != nil {
			return false, pErr
		}
	case "--threads", "--timeout", "--fibgo-bin", "--colab-config":
		if pErr := applyRuntimeValue(cfg, name, v); pErr != nil {
			return false, pErr
		}
	}
	return consumed, nil
}

func applyColabAndEngineValue(cfg *TargetConfig, name, v string) error {
	switch name {
	case "--target":
		if v != TargetLocal && v != TargetColab {
			return fmt.Errorf("invalid --target %q: expected local or colab", v)
		}
		cfg.Target = v
	case "--engine":
		if !isValidEngine(v) {
			return fmt.Errorf("invalid --engine %q", v)
		}
		cfg.Engine = v
	case "--accelerator":
		if !isValidAccelerator(v) {
			return fmt.Errorf("invalid --accelerator %q: expected one of cpu, T4, L4, A100, G4, H100", v)
		}
		cfg.Accelerator = v
		cfg.acceleratorSet = true
	case "--session":
		if !ValidateSessionName(v) {
			return fmt.Errorf("invalid --session %q", v)
		}
		cfg.Session = v
	}
	return nil
}

func applyRuntimeValue(cfg *TargetConfig, name, v string) error {
	switch name {
	case "--threads":
		tVal, pErr := ParseIntNonNegativeStrict("--threads", v)
		if pErr != nil {
			return pErr
		}
		cfg.Threads = tVal
		cfg.threadsSet = true
	case "--timeout":
		d, dErr := time.ParseDuration(v)
		if dErr != nil || d <= 0 {
			return fmt.Errorf("invalid --timeout %q: expected positive Go duration", v)
		}
		cfg.Timeout = d
	case "--fibgo-bin":
		cfg.FibGoBin = v
	case "--colab-config":
		cfg.ColabConfig = v
	}
	return nil
}

func applyTargetBoolFlag(cfg *TargetConfig, name string) {
	switch name {
	case "--high-mem":
		cfg.HighMem = true
	case "--keep":
		cfg.Keep = true
	case "--allow-slow-fp64":
		cfg.AllowSlowFP64 = true
	case "--remote-build":
		cfg.RemoteBuild = true
	case "--no-fibgo":
		cfg.NoFibGo = true
	case "--json":
		cfg.JSON = true
	case "--quiet", "-q":
		cfg.Quiet = true
	}
}

func isValidEngine(v string) bool {
	switch v {
	case EngineAuto, EngineCPUFlint, EngineCUDACuFFT, EngineCUDANTT:
		return true
	default:
		return false
	}
}

func isValidAccelerator(v string) bool {
	switch v {
	case AccelCPU, AccelT4, AccelL4, AccelA100, AccelG4, AccelH100:
		return true
	default:
		return false
	}
}

func validateTargetConfig(cfg *TargetConfig) ([]string, error) {
	var warnings []string

	if cfg.Target == TargetLocal {
		if err := validateLocalTargetConstraints(cfg); err != nil {
			return nil, err
		}
	} else {
		if !cfg.acceleratorSet {
			cfg.Accelerator = AccelCPU
		}
		if cfg.Accelerator == AccelL4 && cfg.HighMem {
			cfg.HighMem = false
			warnings = append(warnings, "--high-mem is ignored on L4 accelerator")
		}
	}

	cfg.EffectiveEngine = ResolveEffectiveEngine(cfg.Target, cfg.Accelerator, cfg.Engine)

	if err := validateEngineConstraints(cfg); err != nil {
		return nil, err
	}
	if cfg.FibGoBin != "" && cfg.NoFibGo {
		return nil, errors.New("--fibgo-bin and --no-fibgo are mutually exclusive")
	}
	if cfg.Timeout <= 0 {
		return nil, errors.New("--timeout must be > 0")
	}
	return warnings, nil
}

func validateLocalTargetConstraints(cfg *TargetConfig) error {
	switch {
	case cfg.acceleratorSet:
		return errors.New("--accelerator is not allowed with --target local")
	case cfg.HighMem:
		return errors.New("--high-mem is not allowed with --target local")
	case cfg.Session != "":
		return errors.New("--session is not allowed with --target local")
	case cfg.Keep:
		return errors.New("--keep is not allowed with --target local")
	case cfg.RemoteBuild:
		return errors.New("--remote-build is not allowed with --target local")
	case cfg.ColabConfig != "":
		return errors.New("--colab-config is not allowed with --target local")
	default:
		return nil
	}
}

func validateEngineConstraints(cfg *TargetConfig) error {
	if err := validateEngineAccelerator(cfg); err != nil {
		return err
	}
	return validateEngineFlags(cfg)
}

func validateEngineAccelerator(cfg *TargetConfig) error {
	if cfg.Target != TargetColab {
		return nil
	}
	switch cfg.EffectiveEngine {
	case EngineCUDACuFFT, EngineCUDANTT:
		if cfg.Accelerator == AccelCPU {
			return fmt.Errorf("--engine %s cannot be used with --accelerator cpu", cfg.EffectiveEngine)
		}
	}
	if cfg.EffectiveEngine == EngineCUDACuFFT && !cfg.AllowSlowFP64 && isSlowFP64Accelerator(cfg.Accelerator) {
		return fmt.Errorf("cuda-cufft on %s requires --allow-slow-fp64 (use cuda-ntt for native speed)", cfg.Accelerator)
	}
	return nil
}

func validateEngineFlags(cfg *TargetConfig) error {
	if cfg.RemoteBuild && cfg.EffectiveEngine == EngineCPUFlint {
		return errors.New("--remote-build is not allowed with cpu-flint")
	}
	if cfg.threadsSet && cfg.EffectiveEngine != EngineCPUFlint {
		return errors.New("--threads is only valid when effective engine is cpu-flint")
	}
	if cfg.AllowSlowFP64 && cfg.EffectiveEngine != EngineCUDACuFFT {
		return errors.New("--allow-slow-fp64 is only valid when effective engine is cuda-cufft")
	}
	return nil
}

func isSlowFP64Accelerator(acc string) bool {
	return acc == AccelT4 || acc == AccelL4 || acc == AccelG4
}

func validateRunExports(cfg *RunConfig) error {
	if cfg.Zstd && cfg.ExportBin == "" {
		return errors.New("--zstd requires --export-bin")
	}
	if cfg.ExportDec != "" && cfg.EffectiveEngine != EngineCPUFlint {
		return errors.New("--export-dec is only valid when effective engine is cpu-flint")
	}
	if cfg.ExportBin != "" && cfg.ExportDec != "" && sameNormalizedPath(cfg.ExportBin, cfg.ExportDec) {
		return errors.New("--export-bin and --export-dec must resolve to distinct paths")
	}
	return nil
}

func sameNormalizedPath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	cleanA := filepath.Clean(a)
	cleanB := filepath.Clean(b)
	if errA == nil && errB == nil {
		cleanA = filepath.Clean(absA)
		cleanB = filepath.Clean(absB)
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(cleanA, cleanB)
	}
	return cleanA == cleanB
}

func parseVerify(args []string) (Command, error) {
	var cfg VerifyConfig
	var positionals []string

	afterTerminator := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !afterTerminator && arg == "--" {
			afterTerminator = true
			continue
		}
		if afterTerminator || !strings.HasPrefix(arg, "-") {
			positionals = append(positionals, arg)
			continue
		}
		name, val, hasEq := splitFlag(arg)
		consumed, err := applyVerifyFlag(&cfg, name, val, hasEq, args, i)
		if err != nil {
			return Command{}, err
		}
		if consumed {
			i++
		}
	}

	if len(positionals) != 1 || positionals[0] == "" {
		return Command{}, fmt.Errorf("verify expects exactly 1 file argument, got %d", len(positionals))
	}
	cfg.File = positionals[0]

	if cfg.FibGoBin != "" && cfg.NoFibGo {
		return Command{}, errors.New("--fibgo-bin and --no-fibgo are mutually exclusive")
	}
	if cfg.Parity && cfg.NoFibGo {
		return Command{}, errors.New("--parity cannot be combined with --no-fibgo")
	}

	return Command{
		Action: ActionVerify,
		Quiet:  cfg.Quiet,
		JSON:   cfg.JSON,
		Verify: cfg,
	}, nil
}

func applyVerifyFlag(cfg *VerifyConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	switch name {
	case "--fibgo-bin":
		v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
		if err != nil {
			return false, err
		}
		cfg.FibGoBin = v
		return consumed, nil
	case "--parity":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.Parity = true
		return false, nil
	case "--no-fibgo":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.NoFibGo = true
		return false, nil
	case "--json":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.JSON = true
		return false, nil
	case "--quiet", "-q":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.Quiet = true
		return false, nil
	default:
		return false, fmt.Errorf("unknown option %q", name)
	}
}

func parseColab(args []string) (Command, error) {
	var cfg ColabConfig
	var positionals []string

	afterTerminator := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !afterTerminator && arg == "--" {
			afterTerminator = true
			continue
		}
		if afterTerminator || !strings.HasPrefix(arg, "-") {
			positionals = append(positionals, arg)
			continue
		}
		name, val, hasEq := splitFlag(arg)
		consumed, err := applyColabFlag(&cfg, name, val, hasEq, args, i)
		if err != nil {
			return Command{}, err
		}
		if consumed {
			i++
		}
	}

	if len(positionals) != 1 {
		return Command{}, fmt.Errorf("colab expects exactly 1 action (status, usage, stop-all, doctor), got %d", len(positionals))
	}
	action := positionals[0]
	if !isValidColabAction(action) {
		return Command{}, fmt.Errorf("unknown colab action %q: expected status, usage, stop-all, or doctor", action)
	}
	cfg.Action = action

	if cfg.Yes && cfg.Action != ColabActionStopAll {
		return Command{}, errors.New("--yes is only valid with colab stop-all")
	}
	if cfg.CheckMCP && cfg.Action != ColabActionDoctor {
		return Command{}, errors.New("--check-mcp is only valid with colab doctor")
	}

	return Command{
		Action: ActionColab,
		Quiet:  cfg.Quiet,
		JSON:   cfg.JSON,
		Colab:  cfg,
	}, nil
}

func isValidColabAction(action string) bool {
	switch action {
	case ColabActionStatus, ColabActionUsage, ColabActionStopAll, ColabActionDoctor:
		return true
	default:
		return false
	}
}

func applyColabFlag(cfg *ColabConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	switch name {
	case "--colab-config":
		v, consumed, err := requireFlagValue(name, val, hasEq, args, idx)
		if err != nil {
			return false, err
		}
		cfg.ColabConfig = v
		return consumed, nil
	case "--yes":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.Yes = true
		return false, nil
	case "--check-mcp":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.CheckMCP = true
		return false, nil
	case "--json":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.JSON = true
		return false, nil
	case "--quiet", "-q":
		if hasEq {
			return false, fmt.Errorf("%s does not accept a value", name)
		}
		cfg.Quiet = true
		return false, nil
	default:
		return false, fmt.Errorf("unknown option %q", name)
	}
}

func splitFlag(arg string) (name, val string, hasEq bool) {
	idx := strings.IndexByte(arg, '=')
	if idx < 0 {
		return arg, "", false
	}
	return arg[:idx], arg[idx+1:], true
}

func requireFlagValue(name, val string, hasEq bool, args []string, idx int) (resolved string, consumed bool, err error) {
	if hasEq {
		if val == "" {
			return "", false, fmt.Errorf("option %s requires a non-empty value", name)
		}
		return val, false, nil
	}
	if idx+1 >= len(args) {
		return "", false, fmt.Errorf("option %s requires a value", name)
	}
	next := args[idx+1]
	if next == "" {
		return "", false, fmt.Errorf("option %s requires a non-empty value", name)
	}
	return next, true, nil
}

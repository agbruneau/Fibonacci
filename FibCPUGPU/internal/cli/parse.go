package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/colab"
)

// Target, engine, spill, and format constants.
const (
	TargetLocal = "local"

	EngineAuto = "auto"
	EngineCUDA = "cuda"
	EngineCPU  = "cpu"

	SpillAuto = "auto"
	SpillOff  = "off"
	SpillOn   = "on"

	FormatNone   = "none"
	FormatBin    = "bin"
	FormatSci    = "sci"
	FormatDigest = "digest"
	FormatSciBin = "sci-bin"
	FormatMod    = "mod"

	DefaultTimeout       = 15 * time.Minute
	DefaultStreamTimeout = 30 * time.Minute
)

// Root and per-subcommand usage texts.
const (
	RootUsage = "" +
		"usage: fibcpugpu calc [OPTIONS] N\n" +
		"       fibcpugpu list [OPTIONS] <n1,n2,... | --stdin>\n" +
		"       fibcpugpu range [OPTIONS] A..B\n" +
		"       fibcpugpu stride [OPTIONS] A..B --step DELTA\n" +
		"       fibcpugpu stream [OPTIONS] A..B\n" +
		"       fibcpugpu verify [OPTIONS] <file.fibc|.fibc.zst|.fibs|.fibm>\n" +
		"       fibcpugpu bench [OPTIONS] N [N...]\n" +
		"       fibcpugpu doctor [OPTIONS]\n" +
		"       fibcpugpu --help | -h\n" +
		"       fibcpugpu --version | -V\n"

	CalcUsage = "" +
		"usage: fibcpugpu calc [OPTIONS] N\n\n" +
		"Options:\n" +
		"  --engine <auto|cuda|cpu>  Compute engine (default: auto)\n" +
		"  --threads N               Worker thread count >= 0 (default: 0)\n" +
		"  --format <none|bin|sci>   Output format (default: none)\n" +
		"  --precision P             Significant digits 1..34 (default: 7)\n" +
		"  -o, --output PATH         Output file path\n" +
		"  --zstd                    Compress bin output with zstd\n" +
		"  --spill <auto|off|on>     Host O_DIRECT spill policy (default: auto)\n" +
		"  --spill-dir DIR           Directory for O_DIRECT spill files\n" +
		"  --timeout DUR             Global timeout > 0 (default: 15m)\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"

	ListUsage = "" +
		"usage: fibcpugpu list [OPTIONS] <n1,n2,... | --stdin>\n\n" +
		"Options:\n" +
		"  --stdin                   Read one Fibonacci index per line from stdin\n" +
		"  --preserve-order[=false]  Preserve requested output order (default: true)\n" +
		"  --engine <auto|cuda|cpu>  Compute engine (default: auto)\n" +
		"  --threads N               Worker thread count >= 0 (default: 0)\n" +
		"  --format <none|bin|sci>   Output format (default: none)\n" +
		"  --precision P             Significant digits 1..34 (default: 7)\n" +
		"  -o, --output PATH         Output file path\n" +
		"  --zstd                    Compress bin output with zstd\n" +
		"  --spill <auto|off|on>     Host O_DIRECT spill policy (default: auto)\n" +
		"  --spill-dir DIR           Directory for O_DIRECT spill files\n" +
		"  --timeout DUR             Global timeout > 0 (default: 15m)\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"

	RangeUsage = "" +
		"usage: fibcpugpu range [OPTIONS] A..B\n\n" +
		"Options:\n" +
		"  --engine <auto|cpu>       Compute engine (default: auto)\n" +
		"  --threads N               Worker thread count >= 0 (default: 0)\n" +
		"  --format <none|bin|sci|digest>  Output format (default: none)\n" +
		"  --precision P             Significant digits 1..34 (default: 7)\n" +
		"  -o, --output PATH         Output file path\n" +
		"  --zstd                    Compress bin output with zstd\n" +
		"  --tile-s N                Limb stripe size [64..65536] % 64 (default: 1024)\n" +
		"  --tile-k N                Batch terms [2..4096] even (default: 256)\n" +
		"  --force-large             Override 10 GB bin safety cap\n" +
		"  --timeout DUR             Global timeout > 0 (default: 15m)\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"

	StrideUsage = "" +
		"usage: fibcpugpu stride [OPTIONS] A..B --step DELTA\n\n" +
		"Options:\n" +
		"  --step DELTA              Required step >= 1 (accepts K/M/B)\n" +
		"  --engine <auto|cpu>       Compute engine (default: auto)\n" +
		"  --threads N               Worker thread count >= 0 (default: 0)\n" +
		"  --format <none|bin|sci|digest>  Output format (default: none)\n" +
		"  --precision P             Significant digits 1..34 (default: 7)\n" +
		"  -o, --output PATH         Output file path\n" +
		"  --zstd                    Compress bin output with zstd\n" +
		"  --tile-s N                Limb stripe size [64..65536] % 64 (default: 1024)\n" +
		"  --tile-k N                Batch terms [2..4096] even (default: 256)\n" +
		"  --force-large             Override 10 GB bin safety cap\n" +
		"  --timeout DUR             Global timeout > 0 (default: 15m)\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"

	StreamUsage = "" +
		"usage: fibcpugpu stream [OPTIONS] A..B\n\n" +
		"Options:\n" +
		"  --engine <auto|cuda|cpu>  Compute engine (default: auto)\n" +
		"  --threads N               Worker thread count >= 0 (default: 0)\n" +
		"  --format <digest|sci|sci-bin|mod>  Output format (default: digest)\n" +
		"  --precision P             Significant digits 1..34 (default: 7)\n" +
		"  --modulus M               2^64, 10^9+7, 2^61-1, crt2x32, or P >= 2 (default: 2^64)\n" +
		"  -o, --output PATH         Output file path\n" +
		"  --zstd                    Compress sci text output with zstd\n" +
		"  --timeout DUR             Global timeout > 0 (default: 30m)\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"

	VerifyUsage = "" +
		"usage: fibcpugpu verify [OPTIONS] <file.fibc|.fibc.zst|.fibs|.fibm>\n\n" +
		"Options:\n" +
		"  --parity                  Cross-check SHA-256 against FibCPU (N <= 10^8)\n" +
		"  --precision P             Significant digits 1..34 (default: 7)\n" +
		"  --fibcpu-bin PATH         Path to local fibcalc binary\n" +
		"  --no-fibcpu               Disable external fibcalc cross-check\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"

	BenchUsage = "" +
		"usage: fibcpugpu bench [OPTIONS] N [N...]\n\n" +
		"Options:\n" +
		"  --engine <auto|cuda|cpu>  Compute engine (default: auto)\n" +
		"  --threads N               Worker thread count >= 0 (default: 0)\n" +
		"  --spill <auto|off|on>     Host O_DIRECT spill policy (default: auto)\n" +
		"  --spill-dir DIR           Directory for O_DIRECT spill files\n" +
		"  --warmup N                Warmup runs >= 0 (default: 1)\n" +
		"  --runs N                  Measured runs >= 1 (default: 5)\n" +
		"  --out PATH                Write benchmark output report to PATH\n" +
		"  --calibrate               Run 3-tour ABBA threshold calibration\n" +
		"  --profile PATH            Calibration JSON profile path (requires --calibrate)\n" +
		"  --timeout DUR             Global timeout > 0 (default: 15m)\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"

	DoctorUsage = "" +
		"usage: fibcpugpu doctor [OPTIONS]\n\n" +
		"Options:\n" +
		"  --json                    Emit canonical JSON (schema_version 1)\n" +
		"  -q, --quiet               Suppress progress on stderr\n" +
		"  -h, --help                Show help\n"
)

// Action identifies the parsed top-level CLI operation.
type Action int

const (
	// ActionHelp outputs root or subcommand help text.
	ActionHelp Action = iota
	// ActionVersion outputs version metadata.
	ActionVersion
	// ActionCalc dispatches the calc subcommand.
	ActionCalc
	// ActionList dispatches the list subcommand.
	ActionList
	// ActionRange dispatches the range subcommand.
	ActionRange
	// ActionStride dispatches the stride subcommand.
	ActionStride
	// ActionStream dispatches the stream subcommand.
	ActionStream
	// ActionVerify dispatches the verify subcommand.
	ActionVerify
	// ActionBench dispatches the bench subcommand.
	ActionBench
	// ActionDoctor dispatches the doctor subcommand.
	ActionDoctor
)

// CommonConfig captures shared local execution options.
type CommonConfig struct {
	Target   string
	Engine   string
	Threads  int
	Spill    string
	SpillDir string
	Timeout  time.Duration
	JSON     bool
	Quiet    bool
}

// CalcConfig holds validated options for fibcpugpu calc.
type CalcConfig struct {
	CommonConfig
	N            uint64
	Format       string
	Precision    int
	PrecisionSet bool
	Output       string
	Zstd         bool
}

// ListConfig holds validated options for fibcpugpu list.
type ListConfig struct {
	CommonConfig
	Values        []uint64
	UseStdin      bool
	PreserveOrder bool
	Format        string
	Precision     int
	PrecisionSet  bool
	Output        string
	Zstd          bool
}

// RangeConfig holds validated options for fibcpugpu range and stride.
type RangeConfig struct {
	CommonConfig
	Start        uint64
	End          uint64
	Step         uint64
	StepSet      bool
	Format       string
	Precision    int
	PrecisionSet bool
	Output       string
	Zstd         bool
	TileS        int
	TileK        int
	ForceLarge   bool
}

// StreamConfig holds validated options for fibcpugpu stream.
type StreamConfig struct {
	CommonConfig
	Start        uint64
	End          uint64
	Format       string
	Precision    int
	PrecisionSet bool
	Modulus      ModulusSpec
	ModulusSet   bool
	Output       string
	Zstd         bool
}

// VerifyConfig holds validated options for fibcpugpu verify.
type VerifyConfig struct {
	File         string
	FibCPUBin    string
	Precision    int
	PrecisionSet bool
	Parity       bool
	NoFibCPU     bool
	JSON         bool
	Quiet        bool
}

// BenchConfig holds validated options for fibcpugpu bench.
type BenchConfig struct {
	CommonConfig
	Warmup    int
	Runs      int
	Out       string
	Calibrate bool
	Profile   string
	Ns        []uint64
}

// DoctorConfig holds validated options for fibcpugpu doctor.
type DoctorConfig struct {
	JSON  bool
	Quiet bool
}

// Command holds the complete parsed CLI invocation.
type Command struct {
	Action   Action
	HelpText string
	Quiet    bool
	JSON     bool
	Calc     CalcConfig
	List     ListConfig
	Range    RangeConfig
	Stride   RangeConfig
	Stream   StreamConfig
	Verify   VerifyConfig
	Bench    BenchConfig
	Doctor   DoctorConfig
}

// Parse parses and statically validates CLI arguments without using flag stdlib.
func Parse(args []string) (Command, error) {
	if len(args) == 0 {
		return Command{}, errors.New("invalid command: missing subcommand (run 'fibcpugpu --help' for usage)")
	}
	first := args[0]
	if first == "--help" || first == "-h" {
		return Command{Action: ActionHelp, HelpText: RootUsage}, nil
	}
	if !isSubcommand(first) {
		if first == "--version" || first == "-V" {
			if len(args) != 1 {
				return Command{}, errors.New("invalid arguments: --version takes no additional arguments")
			}
			return Command{Action: ActionVersion}, nil
		}
		if strings.HasPrefix(first, "-") {
			return Command{}, fmt.Errorf("invalid option %q", first)
		}
		return Command{}, fmt.Errorf("invalid command %q", first)
	}
	if hasHelpBeforeTerminator(args[1:]) {
		return Command{Action: ActionHelp, HelpText: subcommandUsage(first)}, nil
	}
	return parseSubcommand(first, args[1:])
}

func parseSubcommand(name string, args []string) (Command, error) {
	switch name {
	case "calc":
		return parseCalc(args)
	case "list":
		return parseList(args)
	case "range":
		return parseRangeOrStride(args, false)
	case "stride":
		return parseRangeOrStride(args, true)
	case "stream":
		return parseStream(args)
	case "verify":
		return parseVerify(args)
	case "bench":
		return parseBench(args)
	case "doctor":
		return parseDoctor(args)
	default:
		return Command{}, fmt.Errorf("invalid command %q", name)
	}
}

func isSubcommand(name string) bool {
	switch name {
	case "calc", "list", "range", "stride", "stream", "verify", "bench", "doctor":
		return true
	default:
		return false
	}
}

func subcommandUsage(name string) string {
	switch name {
	case "calc":
		return CalcUsage
	case "list":
		return ListUsage
	case "range":
		return RangeUsage
	case "stride":
		return StrideUsage
	case "stream":
		return StreamUsage
	case "verify":
		return VerifyUsage
	case "bench":
		return BenchUsage
	case "doctor":
		return DoctorUsage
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

func defaultCommonConfig() CommonConfig {
	return CommonConfig{
		Target:  TargetLocal,
		Engine:  EngineAuto,
		Spill:   SpillAuto,
		Timeout: DefaultTimeout,
	}
}

type flagHandler func(name, val string, hasEq bool, args []string, idx int) (bool, error)

func collectArgs(args []string, handler flagHandler) ([]string, error) {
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
		consumed, err := handler(name, val, hasEq, args, i)
		if err != nil {
			return nil, err
		}
		if consumed {
			i++
		}
	}
	return positionals, nil
}

func applyCommonFlag(cfg *CommonConfig, allowSpill bool, name, val string, hasEq bool, args []string, idx int) (handled, consumed bool, err error) {
	if handled, consumed, execErr := applyExecutionFlag(cfg, name, val, hasEq, args, idx); handled {
		return true, consumed, execErr
	}
	switch name {
	case "--spill", "--spill-dir":
		if !allowSpill {
			return false, false, nil
		}
		return applySpillFlag(cfg, name, val, hasEq, args, idx)
	case "--json", "--quiet", "-q":
		if bErr := rejectBoolFlagValue(name, hasEq); bErr != nil {
			return true, false, bErr
		}
		if name == "--json" {
			cfg.JSON = true
		} else {
			cfg.Quiet = true
		}
		return true, false, nil
	default:
		return false, false, nil
	}
}

func applyExecutionFlag(cfg *CommonConfig, name, val string, hasEq bool, args []string, idx int) (handled, consumed bool, err error) {
	switch name {
	case "--target":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return true, false, fErr
		}
		if colab.IsTPUAccelerator(v) {
			return true, false, fmt.Errorf("invalid --target %q: %w", v, colab.ErrTPUForbidden)
		}
		if v != TargetLocal {
			return true, false, fmt.Errorf("invalid --target %q: only %q is supported (0 CU)", v, TargetLocal)
		}
		cfg.Target = v
		return true, c, nil
	case "--engine":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return true, false, fErr
		}
		if v != EngineAuto && v != EngineCUDA && v != EngineCPU {
			return true, false, fmt.Errorf("invalid --engine %q: expected auto, cuda, or cpu", v)
		}
		cfg.Engine = v
		return true, c, nil
	case "--threads":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return true, false, fErr
		}
		parsed, pErr := ParseIntNonNegativeStrict(name, v)
		if pErr != nil {
			return true, false, pErr
		}
		cfg.Threads = parsed
		return true, c, nil
	case "--timeout":
		d, c, tErr := parseTimeoutFlag(name, val, hasEq, args, idx)
		if tErr != nil {
			return true, false, tErr
		}
		cfg.Timeout = d
		return true, c, nil
	default:
		return false, false, nil
	}
}

func rejectBoolFlagValue(name string, hasEq bool) error {
	if hasEq {
		return fmt.Errorf("invalid %s: does not accept a value", name)
	}
	return nil
}

type outputTarget struct {
	format       *string
	precision    *int
	precisionSet *bool
	output       *string
	zstd         *bool
	allowed      []string
}

func applyOutputFlag(t outputTarget, name, val string, hasEq bool, args []string, idx int) (handled, consumed bool, err error) {
	switch name {
	case "--format":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return true, false, fErr
		}
		for _, a := range t.allowed {
			if v == a {
				*t.format = v
				return true, c, nil
			}
		}
		return true, false, fmt.Errorf("invalid --format %q: expected %s", v, strings.Join(t.allowed, ", "))
	case "--precision":
		p, c, pErr := parsePrecisionFlag(name, val, hasEq, args, idx)
		if pErr != nil {
			return true, false, pErr
		}
		*t.precision = p
		*t.precisionSet = true
		return true, c, nil
	case "-o", "--output":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return true, false, fErr
		}
		*t.output = v
		return true, c, nil
	case "--zstd":
		if bErr := rejectBoolFlagValue(name, hasEq); bErr != nil {
			return true, false, bErr
		}
		*t.zstd = true
		return true, false, nil
	default:
		return false, false, nil
	}
}

func applySpillFlag(cfg *CommonConfig, name, val string, hasEq bool, args []string, idx int) (handled, consumed bool, err error) {
	v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
	if fErr != nil {
		return true, false, fErr
	}
	if name == "--spill" {
		if v != SpillAuto && v != SpillOff && v != SpillOn {
			return true, false, fmt.Errorf("invalid --spill %q: expected auto, off, or on", v)
		}
		cfg.Spill = v
		return true, c, nil
	}
	cfg.SpillDir = v
	return true, c, nil
}

func validateCalcListOutput(common CommonConfig, format, output string, zstd, precisionSet bool) error {
	if common.Spill == SpillOff && common.SpillDir != "" {
		return errors.New("invalid options: --spill-dir is forbidden when --spill off")
	}
	if common.JSON && (format == FormatBin || format == FormatSci) && output == "" {
		return errors.New("invalid options: --json cannot be combined with --format bin|sci without -o")
	}
	if zstd && format != FormatBin {
		return fmt.Errorf("invalid options: --zstd requires --format bin (got %s)", format)
	}
	if precisionSet && format == FormatBin && !common.JSON {
		return errors.New("invalid options: --precision is forbidden with --format bin without --json")
	}
	return nil
}

func parseCalc(args []string) (Command, error) {
	cfg := CalcConfig{
		CommonConfig: defaultCommonConfig(),
		Format:       FormatNone,
		Precision:    DefaultSciPrecision,
	}
	outTarget := outputTarget{
		format:       &cfg.Format,
		precision:    &cfg.Precision,
		precisionSet: &cfg.PrecisionSet,
		output:       &cfg.Output,
		zstd:         &cfg.Zstd,
		allowed:      []string{FormatNone, FormatBin, FormatSci},
	}
	pos, err := collectArgs(args, func(name, val string, hasEq bool, a []string, idx int) (bool, error) {
		if handled, consumed, cErr := applyCommonFlag(&cfg.CommonConfig, true, name, val, hasEq, a, idx); handled {
			return consumed, cErr
		}
		if handled, consumed, oErr := applyOutputFlag(outTarget, name, val, hasEq, a, idx); handled {
			return consumed, oErr
		}
		return false, fmt.Errorf("invalid flag %q for calc", name)
	})
	if err != nil {
		return Command{}, err
	}
	if len(pos) != 1 {
		return Command{}, fmt.Errorf("invalid calc arguments: expected 1 positional N, got %d", len(pos))
	}
	nVal, nErr := ParseUint64Suffix(pos[0])
	if nErr != nil {
		return Command{}, nErr
	}
	cfg.N = nVal
	if vErr := validateCalcListOutput(cfg.CommonConfig, cfg.Format, cfg.Output, cfg.Zstd, cfg.PrecisionSet); vErr != nil {
		return Command{}, vErr
	}
	return Command{Action: ActionCalc, Quiet: cfg.Quiet, JSON: cfg.JSON, Calc: cfg}, nil
}

func parseList(args []string) (Command, error) {
	cfg := ListConfig{
		CommonConfig:  defaultCommonConfig(),
		PreserveOrder: true,
		Format:        FormatNone,
		Precision:     DefaultSciPrecision,
	}
	outTarget := outputTarget{
		format:       &cfg.Format,
		precision:    &cfg.Precision,
		precisionSet: &cfg.PrecisionSet,
		output:       &cfg.Output,
		zstd:         &cfg.Zstd,
		allowed:      []string{FormatNone, FormatBin, FormatSci},
	}
	pos, err := collectArgs(args, func(name, val string, hasEq bool, a []string, idx int) (bool, error) {
		if handled, consumed, cErr := applyCommonFlag(&cfg.CommonConfig, true, name, val, hasEq, a, idx); handled {
			return consumed, cErr
		}
		if handled, consumed, oErr := applyOutputFlag(outTarget, name, val, hasEq, a, idx); handled {
			return consumed, oErr
		}
		return applyListSpecificFlag(&cfg, name, val, hasEq)
	})
	if err != nil {
		return Command{}, err
	}
	if cfg.UseStdin {
		if len(pos) != 0 {
			return Command{}, errors.New("invalid list arguments: --stdin is mutually exclusive with positional list")
		}
	} else {
		if len(pos) != 1 {
			return Command{}, fmt.Errorf("invalid list arguments: expected <n1,n2,...> or --stdin, got %d positionals", len(pos))
		}
		vals, vErr := ParseValuesList(pos[0])
		if vErr != nil {
			return Command{}, vErr
		}
		cfg.Values = vals
	}
	if vErr := validateCalcListOutput(cfg.CommonConfig, cfg.Format, cfg.Output, cfg.Zstd, cfg.PrecisionSet); vErr != nil {
		return Command{}, vErr
	}
	return Command{Action: ActionList, Quiet: cfg.Quiet, JSON: cfg.JSON, List: cfg}, nil
}

func applyListSpecificFlag(cfg *ListConfig, name, val string, hasEq bool) (bool, error) {
	switch name {
	case "--stdin":
		if bErr := rejectBoolFlagValue(name, hasEq); bErr != nil {
			return false, bErr
		}
		cfg.UseStdin = true
		return false, nil
	case "--preserve-order":
		if !hasEq {
			cfg.PreserveOrder = true
			return false, nil
		}
		switch val {
		case "false":
			cfg.PreserveOrder = false
		case "true":
			cfg.PreserveOrder = true
		default:
			return false, fmt.Errorf("invalid --preserve-order=%q: expected false or true", val)
		}
		return false, nil
	default:
		return false, fmt.Errorf("invalid flag %q for list", name)
	}
}

func parseRangeOrStride(args []string, isStride bool) (Command, error) {
	cfg := RangeConfig{
		CommonConfig: defaultCommonConfig(),
		Format:       FormatNone,
		Precision:    DefaultSciPrecision,
		TileS:        DefaultTileS,
		TileK:        DefaultTileK,
	}
	cmdName := "range"
	if isStride {
		cmdName = "stride"
	}
	outTarget := outputTarget{
		format:       &cfg.Format,
		precision:    &cfg.Precision,
		precisionSet: &cfg.PrecisionSet,
		output:       &cfg.Output,
		zstd:         &cfg.Zstd,
		allowed:      []string{FormatNone, FormatBin, FormatSci, FormatDigest},
	}
	pos, err := collectArgs(args, func(name, val string, hasEq bool, a []string, idx int) (bool, error) {
		if handled, consumed, cErr := applyCommonFlag(&cfg.CommonConfig, false, name, val, hasEq, a, idx); handled {
			return consumed, cErr
		}
		if handled, consumed, oErr := applyOutputFlag(outTarget, name, val, hasEq, a, idx); handled {
			return consumed, oErr
		}
		return applyRangeSpecificFlag(&cfg, isStride, cmdName, name, val, hasEq, a, idx)
	})
	if err != nil {
		return Command{}, err
	}
	if cfg.Engine == EngineCUDA {
		return Command{}, fmt.Errorf("invalid --engine cuda: not supported for %s in J0-J4", cmdName)
	}
	if isStride {
		if !cfg.StepSet {
			return Command{}, errors.New("invalid stride arguments: missing required --step DELTA")
		}
		if cfg.Step == 0 {
			return Command{}, errors.New("invalid --step 0: DELTA must be >= 1")
		}
	}
	if len(pos) != 1 {
		return Command{}, fmt.Errorf("invalid %s arguments: expected 1 range A..B, got %d", cmdName, len(pos))
	}
	start, end, rErr := ParseRange(pos[0])
	if rErr != nil {
		return Command{}, rErr
	}
	cfg.Start = start
	cfg.End = end
	if vErr := validateRangeOutput(&cfg); vErr != nil {
		return Command{}, vErr
	}
	if isStride {
		return Command{Action: ActionStride, Quiet: cfg.Quiet, JSON: cfg.JSON, Stride: cfg}, nil
	}
	return Command{Action: ActionRange, Quiet: cfg.Quiet, JSON: cfg.JSON, Range: cfg}, nil
}

func applyRangeSpecificFlag(cfg *RangeConfig, isStride bool, cmdName, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	switch name {
	case "--step":
		if !isStride {
			return false, fmt.Errorf("invalid flag %q for %s", name, cmdName)
		}
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return false, fErr
		}
		stepVal, sErr := ParseUint64Suffix(v)
		if sErr != nil {
			return false, fmt.Errorf("invalid --step: %w", sErr)
		}
		cfg.Step = stepVal
		cfg.StepSet = true
		return c, nil
	case "--tile-s":
		s, c, tErr := parseTileSFlag(name, val, hasEq, args, idx)
		if tErr != nil {
			return false, tErr
		}
		cfg.TileS = s
		return c, nil
	case "--tile-k":
		k, c, tErr := parseTileKFlag(name, val, hasEq, args, idx)
		if tErr != nil {
			return false, tErr
		}
		cfg.TileK = k
		return c, nil
	case "--force-large":
		if bErr := rejectBoolFlagValue(name, hasEq); bErr != nil {
			return false, bErr
		}
		cfg.ForceLarge = true
		return false, nil
	default:
		return false, fmt.Errorf("invalid flag %q for %s", name, cmdName)
	}
}

func validateRangeOutput(cfg *RangeConfig) error {
	if cfg.JSON && (cfg.Format == FormatBin || cfg.Format == FormatSci) && cfg.Output == "" {
		return errors.New("invalid options: --json cannot be combined with --format bin|sci without -o")
	}
	if cfg.Zstd && cfg.Format != FormatBin {
		return fmt.Errorf("invalid options: --zstd requires --format bin (got %s)", cfg.Format)
	}
	if cfg.PrecisionSet && (cfg.Format == FormatBin || cfg.Format == FormatDigest) && !cfg.JSON {
		return fmt.Errorf("invalid options: --precision is forbidden with --format %s without --json", cfg.Format)
	}
	return nil
}

func parseStream(args []string) (Command, error) {
	cfg := StreamConfig{
		CommonConfig: defaultCommonConfig(),
		Format:       FormatDigest,
		Precision:    DefaultSciPrecision,
		Modulus:      ModulusSpec{Label: "2^64", ID: ModulusIDPow2_64, Value: 0},
	}
	cfg.Timeout = DefaultStreamTimeout
	outTarget := outputTarget{
		format:       &cfg.Format,
		precision:    &cfg.Precision,
		precisionSet: &cfg.PrecisionSet,
		output:       &cfg.Output,
		zstd:         &cfg.Zstd,
		allowed:      []string{FormatDigest, FormatSci, FormatSciBin, FormatMod},
	}
	pos, err := collectArgs(args, func(name, val string, hasEq bool, a []string, idx int) (bool, error) {
		if handled, consumed, cErr := applyCommonFlag(&cfg.CommonConfig, false, name, val, hasEq, a, idx); handled {
			return consumed, cErr
		}
		if handled, consumed, oErr := applyOutputFlag(outTarget, name, val, hasEq, a, idx); handled {
			return consumed, oErr
		}
		return applyStreamSpecificFlag(&cfg, name, val, hasEq, a, idx)
	})
	if err != nil {
		return Command{}, err
	}
	if len(pos) != 1 {
		return Command{}, fmt.Errorf("invalid stream arguments: expected 1 range A..B, got %d", len(pos))
	}
	start, end, rErr := ParseRange(pos[0])
	if rErr != nil {
		return Command{}, rErr
	}
	cfg.Start = start
	cfg.End = end
	if vErr := validateStreamOptions(&cfg); vErr != nil {
		return Command{}, vErr
	}
	return Command{Action: ActionStream, Quiet: cfg.Quiet, JSON: cfg.JSON, Stream: cfg}, nil
}

func applyStreamSpecificFlag(cfg *StreamConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	if name != "--modulus" {
		return false, fmt.Errorf("invalid flag %q for stream", name)
	}
	v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
	if fErr != nil {
		return false, fErr
	}
	spec, mErr := ParseModulus(v)
	if mErr != nil {
		return false, mErr
	}
	cfg.Modulus = spec
	cfg.ModulusSet = true
	return c, nil
}

func validateStreamOptions(cfg *StreamConfig) error {
	if cfg.ModulusSet && cfg.Format != FormatMod && cfg.Format != FormatDigest {
		return fmt.Errorf("invalid options: --modulus is forbidden with --format %s", cfg.Format)
	}
	if cfg.PrecisionSet && cfg.Format == FormatMod {
		return errors.New("invalid options: --precision is forbidden with --format mod")
	}
	if cfg.Format == FormatDigest && cfg.PrecisionSet && cfg.ModulusSet {
		return errors.New("invalid options: --precision and --modulus are mutually exclusive under --format digest")
	}
	if cfg.JSON && cfg.Format != FormatDigest && cfg.Output == "" {
		return errors.New("invalid options: --json cannot be combined with raw stdout streaming without -o")
	}
	if cfg.Zstd && cfg.Format != FormatSci {
		return fmt.Errorf("invalid options: --zstd is forbidden with --format %s (only sci supported on stream)", cfg.Format)
	}
	return nil
}

func parseVerify(args []string) (Command, error) {
	cfg := VerifyConfig{
		Precision: DefaultSciPrecision,
	}
	pos, err := collectArgs(args, func(name, val string, hasEq bool, a []string, idx int) (bool, error) {
		return applyVerifyFlag(&cfg, name, val, hasEq, a, idx)
	})
	if err != nil {
		return Command{}, err
	}
	if len(pos) != 1 || pos[0] == "" {
		return Command{}, fmt.Errorf("invalid verify arguments: expected 1 file path, got %d", len(pos))
	}
	if cfg.Parity && cfg.NoFibCPU {
		return Command{}, errors.New("invalid options: --parity and --no-fibcpu are mutually exclusive")
	}
	if cfg.FibCPUBin != "" && cfg.NoFibCPU {
		return Command{}, errors.New("invalid options: --fibcpu-bin and --no-fibcpu are mutually exclusive")
	}
	cfg.File = pos[0]
	return Command{Action: ActionVerify, Quiet: cfg.Quiet, JSON: cfg.JSON, Verify: cfg}, nil
}

func applyVerifyFlag(cfg *VerifyConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	boolTargets := map[string]*bool{
		"--parity":    &cfg.Parity,
		"--no-fibcpu": &cfg.NoFibCPU,
		"--json":      &cfg.JSON,
		"--quiet":     &cfg.Quiet,
		"-q":          &cfg.Quiet,
	}
	if dst, ok := boolTargets[name]; ok {
		if bErr := rejectBoolFlagValue(name, hasEq); bErr != nil {
			return false, bErr
		}
		*dst = true
		return false, nil
	}
	switch name {
	case "--precision":
		p, c, pErr := parsePrecisionFlag(name, val, hasEq, args, idx)
		if pErr != nil {
			return false, pErr
		}
		cfg.Precision = p
		cfg.PrecisionSet = true
		return c, nil
	case "--fibcpu-bin":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return false, fErr
		}
		cfg.FibCPUBin = v
		return c, nil
	default:
		return false, fmt.Errorf("invalid flag %q for verify", name)
	}
}

func parseBench(args []string) (Command, error) {
	cfg := BenchConfig{
		CommonConfig: defaultCommonConfig(),
		Warmup:       1,
		Runs:         5,
	}
	pos, err := collectArgs(args, func(name, val string, hasEq bool, a []string, idx int) (bool, error) {
		if handled, consumed, cErr := applyCommonFlag(&cfg.CommonConfig, true, name, val, hasEq, a, idx); handled {
			return consumed, cErr
		}
		return applyBenchSpecificFlag(&cfg, name, val, hasEq, a, idx)
	})
	if err != nil {
		return Command{}, err
	}
	if cfg.Spill == SpillOff && cfg.SpillDir != "" {
		return Command{}, errors.New("invalid options: --spill-dir is forbidden when --spill off")
	}
	if cfg.Profile != "" && !cfg.Calibrate {
		return Command{}, errors.New("invalid options: --profile requires --calibrate")
	}
	if !cfg.Calibrate && len(pos) < 1 {
		return Command{}, errors.New("invalid bench arguments: requires at least 1 N operand (or --calibrate)")
	}
	cfg.Ns = make([]uint64, 0, len(pos))
	for _, p := range pos {
		nVal, nErr := ParseUint64Suffix(p)
		if nErr != nil {
			return Command{}, nErr
		}
		cfg.Ns = append(cfg.Ns, nVal)
	}
	return Command{Action: ActionBench, Quiet: cfg.Quiet, JSON: cfg.JSON, Bench: cfg}, nil
}

func applyBenchSpecificFlag(cfg *BenchConfig, name, val string, hasEq bool, args []string, idx int) (bool, error) {
	switch name {
	case "--warmup":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return false, fErr
		}
		parsed, pErr := ParseIntNonNegativeStrict(name, v)
		if pErr != nil {
			return false, pErr
		}
		cfg.Warmup = parsed
		return c, nil
	case "--runs":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return false, fErr
		}
		parsed, pErr := ParseIntNonNegativeStrict(name, v)
		if pErr != nil {
			return false, pErr
		}
		if parsed < 1 {
			return false, errors.New("invalid --runs: must be >= 1")
		}
		cfg.Runs = parsed
		return c, nil
	case "--out", "--profile":
		v, c, fErr := requireFlagValue(name, val, hasEq, args, idx)
		if fErr != nil {
			return false, fErr
		}
		if name == "--out" {
			cfg.Out = v
		} else {
			cfg.Profile = v
		}
		return c, nil
	case "--calibrate":
		if hasEq {
			return false, fmt.Errorf("invalid %s: does not accept a value", name)
		}
		cfg.Calibrate = true
		return false, nil
	default:
		return false, fmt.Errorf("invalid flag %q for bench", name)
	}
}

func parseDoctor(args []string) (Command, error) {
	var cfg DoctorConfig
	pos, err := collectArgs(args, func(name, _ string, hasEq bool, _ []string, _ int) (bool, error) {
		if hasEq {
			return false, fmt.Errorf("invalid %s: does not accept a value", name)
		}
		switch name {
		case "--json":
			cfg.JSON = true
			return false, nil
		case "--quiet", "-q":
			cfg.Quiet = true
			return false, nil
		default:
			return false, fmt.Errorf("invalid flag %q for doctor", name)
		}
	})
	if err != nil {
		return Command{}, err
	}
	if len(pos) != 0 {
		return Command{}, fmt.Errorf("invalid doctor arguments: unexpected positional argument %q", pos[0])
	}
	return Command{Action: ActionDoctor, Quiet: cfg.Quiet, JSON: cfg.JSON, Doctor: cfg}, nil
}

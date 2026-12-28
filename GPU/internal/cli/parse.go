package cli

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
	"github.com/agbruneau/Fib/GPU/internal/sysinfo"
)

const (
	// ExitOK indicates successful completion (ARC-07).
	ExitOK = 0
	// ExitUsage indicates invalid CLI usage, syntax, or parameter bounds (ARC-07).
	ExitUsage = 2
	// ExitVerifyFail indicates cryptographic, format, certificate, or protocol verification failure (ARC-07).
	ExitVerifyFail = 3
	// ExitRuntimeIO indicates infrastructure, resource, disk, RAM, worker, or I/O failure (ARC-07, D-07).
	ExitRuntimeIO = 4
	// ExitTimeout indicates --timeout expiration or OS signal cancellation (ARC-07, D-07).
	ExitTimeout = 5

	// MaxCertFileBytes is the upper bound enforced via io.LimitReader when reading .cert.json (E-14).
	MaxCertFileBytes = 64 * 1024
	// DefaultCalcTimeout is the default execution timeout for calc and list subcommands (120m / 7200s).
	DefaultCalcTimeout = 120 * time.Minute

	maxThreads         = 4096
	minMerkleChunkSize = uint64(1 << 20)
	maxMerkleChunkSize = uint64(64 << 20)
)

// ErrUsage wraps CLI syntax and argument validation errors mapped to ExitUsage (2).
var ErrUsage = errors.New("cli: usage error")

// Command holds the parsed subcommand, targets, and validated flag values.
type Command struct {
	Subcommand           string
	Sequence             string
	Targets              []uint64
	TargetPath           string
	Engine               string
	Format               string
	FormatExplicit       bool
	Precision            int
	ChallengePrimes      int
	LeafLimbs            uint64
	SpillDir             string
	PunchHole            bool
	Compact              string
	Output               string
	CertOut              string
	MerkleChunkBytes     uint64
	VerifyMerkleChunk    uint64
	VerifyMerkleChunkSet bool
	ExpectedMerkleRoot   string
	SignKey              string
	VerifyPubkey         string
	RequireEd25519       bool
	CheckpointDir        string
	CheckpointPolicy     string
	KeepCheckpoints      bool
	Resume               string
	WorkerDir            string
	Threads              int
	Timeout              time.Duration
	JSON                 bool
	Quiet                bool
	Profile              string
	CampaignSteps        []uint64
	CampaignStepsSet     bool
	DryRun               bool
	MaxTBWGiB            uint64
	MinNVMeGBs           float64
	OutDir               string
	Include1TBinE2E      bool
	CompactExplicit      bool
	PrecisionExplicit    bool
	PrimesExplicit       bool
}

// ParseIndex parses a strict ENG-ALL-01 Fibonacci index literal: "0" or [1-9](_?[0-9])*[kKmMbBgGtT]?.
// Values must lie in [0, oracle.MaxSupportedIndex].
func ParseIndex(raw string) (uint64, error) {
	if raw == "" {
		return 0, fmt.Errorf("%w: empty index", ErrUsage)
	}
	if raw == "0" {
		return 0, nil
	}

	digitsPart, mult := splitIndexSuffix(raw)
	val, err := parseStrictUnsignedDigits(digitsPart)
	if err != nil {
		return 0, err
	}

	hi, lo := bits.Mul64(val, mult)
	if hi != 0 || lo > oracle.MaxSupportedIndex {
		return 0, fmt.Errorf("%w: index %q exceeds max %d", ErrUsage, raw, oracle.MaxSupportedIndex)
	}
	return lo, nil
}

func splitIndexSuffix(raw string) (digits string, mult uint64) {
	last := raw[len(raw)-1]
	switch last {
	case 'k', 'K':
		return raw[:len(raw)-1], 1_000
	case 'm', 'M':
		return raw[:len(raw)-1], 1_000_000
	case 'b', 'B', 'g', 'G':
		return raw[:len(raw)-1], 1_000_000_000
	case 't', 'T':
		return raw[:len(raw)-1], 1_000_000_000_000
	default:
		return raw, 1
	}
}

func parseStrictUnsignedDigits(s string) (uint64, error) {
	if s == "" || s[0] < '1' || s[0] > '9' {
		return 0, fmt.Errorf("%w: invalid index literal %q", ErrUsage, s)
	}
	if s[len(s)-1] == '_' {
		return 0, fmt.Errorf("%w: trailing underscore in index %q", ErrUsage, s)
	}
	var acc uint64
	prevUnderscore := false
	for i := range len(s) {
		ch := s[i]
		if ch == '_' {
			if prevUnderscore {
				return 0, fmt.Errorf("%w: consecutive underscores in index %q", ErrUsage, s)
			}
			prevUnderscore = true
			continue
		}
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("%w: invalid character %q in index %q", ErrUsage, ch, s)
		}
		prevUnderscore = false
		hi, lo := bits.Mul64(acc, 10)
		if hi != 0 {
			return 0, fmt.Errorf("%w: index overflow in %q", ErrUsage, s)
		}
		next, carry := bits.Add64(lo, uint64(ch-'0'), 0)
		if carry != 0 {
			return 0, fmt.Errorf("%w: index overflow in %q", ErrUsage, s)
		}
		acc = next
	}
	return acc, nil
}

// ParseArgs manually parses CLI arguments without stdlib flag and validates all constraints.
func ParseArgs(args []string) (*Command, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("%w: missing subcommand (see 'fibtitan help')", ErrUsage)
	}

	sub, ok := normalizeSubcommand(args[0])
	if !ok {
		return nil, fmt.Errorf("%w: unknown subcommand %q", ErrUsage, args[0])
	}

	cmd := &Command{
		Subcommand:       sub,
		Sequence:         "fib",
		Engine:           "auto",
		Format:           "sci",
		Precision:        fibc.DefaultSciPrecision,
		ChallengePrimes:  oracle.DefaultChallengePrimes,
		PunchHole:        true,
		Compact:          "auto",
		CheckpointPolicy: "auto",
		Profile:          sysinfo.DiskProfileA,
		MaxTBWGiB:        DefaultMaxTBWGiB,
		MinNVMeGBs:       DefaultMinNVMeGBs,
	}
	if sub == "version" || sub == "help" {
		if len(args) > 1 {
			return nil, fmt.Errorf("%w: %s takes no arguments", ErrUsage, sub)
		}
		return cmd, nil
	}

	posArgs, wantHelp, err := parseSubcommandFlags(cmd, args[1:])
	if err != nil {
		return nil, err
	}
	if wantHelp {
		cmd.Subcommand = "help"
		return cmd, nil
	}
	if err := bindPositionals(cmd, posArgs); err != nil {
		return nil, err
	}
	if err := finalizeAndValidateCommand(cmd); err != nil {
		return nil, err
	}
	return cmd, nil
}

func normalizeSubcommand(tok string) (string, bool) {
	switch tok {
	case "calc", "list", "verify", "plan", "doctor", "campaign":
		return tok, true
	case "version", "-v", "--version":
		return "version", true
	case "help", "-h", "--help":
		return "help", true
	default:
		return "", false
	}
}

func parseSubcommandFlags(cmd *Command, rest []string) (pos []string, wantHelp bool, err error) {
	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		if tok == "-h" || tok == "--help" {
			return nil, true, nil
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			pos = append(pos, tok)
			continue
		}
		name, eqVal, hasEq := strings.Cut(tok, "=")
		consumedNext, fErr := applyFlag(cmd, name, eqVal, hasEq, rest, i)
		if fErr != nil {
			return nil, false, fErr
		}
		if consumedNext {
			i++
		}
	}
	return pos, false, nil
}

func applyFlag(cmd *Command, name, eqVal string, hasEq bool, rest []string, idx int) (bool, error) {
	if handled, err := applyBoolFlag(cmd, name, eqVal, hasEq); handled {
		return false, err
	}
	val, consumedNext, err := resolveFlagValue(name, eqVal, hasEq, rest, idx)
	if err != nil {
		return false, err
	}
	if handled, sErr := applyStringFlag(cmd, name, val); handled {
		return consumedNext, sErr
	}
	if handled, cErr := applyCampaignFlag(cmd, name, val); handled {
		return consumedNext, cErr
	}
	if handled, nErr := applyNumericFlag(cmd, name, val); handled {
		return consumedNext, nErr
	}
	return false, fmt.Errorf("%w: unknown flag %q", ErrUsage, name)
}

func applyBoolFlag(cmd *Command, name, eqVal string, hasEq bool) (bool, error) {
	var target *bool
	invert := false
	switch name {
	case "--json":
		target = &cmd.JSON
	case "-q", "--quiet":
		target = &cmd.Quiet
	case "--punch-hole":
		target = &cmd.PunchHole
	case "--no-punch-hole":
		target = &cmd.PunchHole
		invert = true
	case "--keep-checkpoints":
		target = &cmd.KeepCheckpoints
	case "--require-ed25519":
		target = &cmd.RequireEd25519
	case "--dry-run":
		target = &cmd.DryRun
	case "--include-1t-bin-e2e":
		target = &cmd.Include1TBinE2E
	default:
		return false, nil
	}

	bVal := true
	if hasEq {
		parsed, err := parseStrictBool(eqVal)
		if err != nil {
			return true, fmt.Errorf("%w: invalid boolean for %s: %q", ErrUsage, name, eqVal)
		}
		bVal = parsed
	}
	if invert {
		*target = !bVal
	} else {
		*target = bVal
	}
	return true, nil
}

func parseStrictBool(raw string) (bool, error) {
	switch strings.ToLower(raw) {
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	default:
		return false, errors.New("invalid boolean")
	}
}

func resolveFlagValue(name, eqVal string, hasEq bool, rest []string, idx int) (val string, consumedNext bool, err error) {
	if hasEq {
		return eqVal, false, nil
	}
	if idx+1 >= len(rest) {
		return "", false, fmt.Errorf("%w: flag %s requires a value", ErrUsage, name)
	}
	return rest[idx+1], true, nil
}

func applyStringFlag(cmd *Command, name, val string) (bool, error) {
	if handled, err := applyEnumStringFlag(cmd, name, val); handled {
		return true, err
	}
	return applyPathStringFlag(cmd, name, val)
}

func applyEnumStringFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--sequence":
		return true, setEnumValue(&cmd.Sequence, val, "--sequence", "fib", "lucas", "pair")
	case "--engine":
		return true, setEnumValue(&cmd.Engine, val, "--engine", "auto", "inproc", "cpu", "cuda")
	case "--format":
		cmd.FormatExplicit = true
		return true, setEnumValue(&cmd.Format, val, "--format", "sci", "bin", "none")
	case "--compact":
		cmd.CompactExplicit = true
		return true, setEnumValue(&cmd.Compact, val, "--compact", "auto", "off", "sb2", "sb3")
	case "--checkpoint-policy":
		return true, setEnumValue(&cmd.CheckpointPolicy, val, "--checkpoint-policy", "auto", "half", "quarter", "all", "off")
	default:
		return false, nil
	}
}

func applyPathStringFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--spill-dir":
		cmd.SpillDir = val
		return true, nil
	case "-o", "--output":
		cmd.Output = val
		return true, nil
	case "--cert-out":
		cmd.CertOut = val
		return true, nil
	case "--sign-key", "--sign-ed25519":
		cmd.SignKey = val
		return true, nil
	case "--verify-pubkey", "--pubkey":
		cmd.VerifyPubkey = val
		return true, nil
	case "--merkle-root":
		low := strings.ToLower(strings.TrimSpace(val))
		if !isLowerHex64(low) {
			return true, fmt.Errorf("%w: --merkle-root must be 64 hex characters", ErrUsage)
		}
		cmd.ExpectedMerkleRoot = low
		return true, nil
	case "--checkpoint-dir":
		cmd.CheckpointDir = val
		return true, nil
	case "--resume":
		cmd.Resume = val
		return true, nil
	case "--worker-dir":
		cmd.WorkerDir = val
		return true, nil
	default:
		return false, nil
	}
}

func setEnumValue(dst *string, val, flagName string, allowed ...string) error {
	low := strings.ToLower(strings.TrimSpace(val))
	for _, a := range allowed {
		if low == a {
			*dst = low
			return nil
		}
	}
	return fmt.Errorf("%w: invalid %s value %q", ErrUsage, flagName, val)
}

func applyNumericFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "-p", "--precision":
		cmd.PrecisionExplicit = true
		return true, parseBoundedInt(&cmd.Precision, val, "--precision", fibc.MinSciPrecision, fibc.MaxSciPrecision)
	case "--challenge-primes":
		cmd.PrimesExplicit = true
		return true, parseBoundedInt(&cmd.ChallengePrimes, val, "--challenge-primes", oracle.MinChallengePrimes, oracle.MaxChallengePrimes)
	case "-t", "--threads":
		return true, parseBoundedInt(&cmd.Threads, val, "--threads", 0, maxThreads)
	case "--leaf-limbs":
		return true, parseLeafLimbsFlag(&cmd.LeafLimbs, val)
	case "--merkle-chunk":
		chunk, err := parseMerkleChunkSize(val)
		if err != nil {
			return true, err
		}
		cmd.MerkleChunkBytes = chunk
		return true, nil
	case "--verify-merkle-chunk":
		idx, err := strconv.ParseUint(strings.TrimSpace(val), 10, 64)
		if err != nil {
			return true, fmt.Errorf("%w: invalid --verify-merkle-chunk %q", ErrUsage, val)
		}
		cmd.VerifyMerkleChunk = idx
		cmd.VerifyMerkleChunkSet = true
		return true, nil
	case "--timeout":
		dur, err := time.ParseDuration(val)
		if err != nil || dur <= 0 {
			return true, fmt.Errorf("%w: --timeout must be a positive duration", ErrUsage)
		}
		cmd.Timeout = dur
		return true, nil
	default:
		return false, nil
	}
}

func parseBoundedInt(dst *int, raw, flagName string, minVal, maxVal int) error {
	v, err := strconv.Atoi(raw)
	if err != nil || v < minVal || v > maxVal {
		return fmt.Errorf("%w: %s must be in [%d,%d]", ErrUsage, flagName, minVal, maxVal)
	}
	*dst = v
	return nil
}

func parseLeafLimbsFlag(dst *uint64, raw string) error {
	limbs, err := ParseIndex(raw)
	if err != nil {
		return fmt.Errorf("%w: invalid --leaf-limbs %q: %w", ErrUsage, raw, err)
	}
	if limbs != 0 && (limbs < sysinfo.MinConfigurableLeafLimbs || limbs > sysinfo.Max15SmoothNTTLen/2) {
		return fmt.Errorf("%w: --leaf-limbs must be 0 or in [%d,%d]", ErrUsage, sysinfo.MinConfigurableLeafLimbs, sysinfo.Max15SmoothNTTLen/2)
	}
	*dst = limbs
	return nil
}

func parseMerkleChunkSize(raw string) (uint64, error) {
	if raw == "0" {
		return 0, nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, fmt.Errorf("%w: empty --merkle-chunk", ErrUsage)
	}
	var bytesVal uint64
	if strings.HasSuffix(strings.ToUpper(trimmed), "MIB") {
		n, err := strconv.ParseUint(trimmed[:len(trimmed)-3], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%w: invalid --merkle-chunk %q", ErrUsage, raw)
		}
		bytesVal = n << 20
	} else if last := trimmed[len(trimmed)-1]; last == 'm' || last == 'M' {
		n, err := strconv.ParseUint(trimmed[:len(trimmed)-1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%w: invalid --merkle-chunk %q", ErrUsage, raw)
		}
		bytesVal = n << 20
	} else {
		n, err := strconv.ParseUint(trimmed, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%w: invalid --merkle-chunk %q", ErrUsage, raw)
		}
		bytesVal = n
	}

	if bytesVal < minMerkleChunkSize || bytesVal > maxMerkleChunkSize || bits.OnesCount64(bytesVal) != 1 {
		return 0, fmt.Errorf("%w: --merkle-chunk %q must be a power of 2 in [1M, 64M]", ErrUsage, raw)
	}
	return bytesVal, nil
}

func bindPositionals(cmd *Command, pos []string) error {
	switch cmd.Subcommand {
	case "calc", "plan":
		if len(pos) != 1 {
			return fmt.Errorf("%w: %s requires exactly 1 index argument", ErrUsage, cmd.Subcommand)
		}
		n, err := ParseIndex(pos[0])
		if err != nil {
			return err
		}
		cmd.Targets = []uint64{n}
		return nil
	case "list":
		if len(pos) != 1 {
			return fmt.Errorf("%w: list requires a comma-separated index list", ErrUsage)
		}
		parts := strings.Split(pos[0], ",")
		targets := make([]uint64, 0, len(parts))
		for _, part := range parts {
			n, err := ParseIndex(part)
			if err != nil {
				return err
			}
			targets = append(targets, n)
		}
		cmd.Targets = targets
		return nil
	case "verify":
		if len(pos) != 1 {
			return fmt.Errorf("%w: verify requires exactly 1 file path", ErrUsage)
		}
		cmd.TargetPath = pos[0]
		return nil
	case "doctor", "campaign":
		if len(pos) != 0 {
			return fmt.Errorf("%w: %s takes no positional arguments", ErrUsage, cmd.Subcommand)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported subcommand %q", ErrUsage, cmd.Subcommand)
	}
}

func finalizeAndValidateCommand(cmd *Command) error {
	if cmd.Output != "" {
		if cmd.FormatExplicit && cmd.Format != "bin" {
			return fmt.Errorf("%w: -o/--output requires --format bin", ErrUsage)
		}
		if !cmd.FormatExplicit {
			wantExt := ".fibc"
			if cmd.Sequence == "lucas" {
				wantExt = ".lucc"
			}
			if !strings.HasSuffix(strings.ToLower(cmd.Output), wantExt) {
				return fmt.Errorf("%w: -o/--output without --format bin must end in %s", ErrUsage, wantExt)
			}
			cmd.Format = "bin"
		}
	}
	if cmd.Format == "bin" && cmd.Output == "" {
		return fmt.Errorf("%w: --format bin requires -o/--output <path>", ErrUsage)
	}
	if (cmd.VerifyMerkleChunkSet || cmd.ExpectedMerkleRoot != "") && cmd.MerkleChunkBytes == 0 {
		cmd.MerkleChunkBytes = fibc.DefaultMerkleChunkBytes
	}
	if cmd.Timeout == 0 && (cmd.Subcommand == "calc" || cmd.Subcommand == "list") {
		cmd.Timeout = DefaultCalcTimeout
	}
	return nil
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

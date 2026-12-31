package cli

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/orchestrator"
	"github.com/agbruneau/Fib/Colab/internal/remoteprobe"
)

const (
	// ExitOK indicates successful completion (ARC-07).
	ExitOK = orchestrator.ExitOK
	// ExitUsage indicates invalid CLI usage, syntax, consent, or budget bounds (ARC-07).
	ExitUsage = orchestrator.ExitUsage
	// ExitVerifyFail indicates cryptographic or cross-engine verification failure (ARC-07).
	ExitVerifyFail = orchestrator.ExitVerifyFail
	// ExitRuntimeIO indicates auth, quota, disk/RAM, toolchain, or transport error (ARC-07).
	ExitRuntimeIO = orchestrator.ExitRuntimeIO
	// ExitTimeout indicates --timeout expiration or OS signal cancellation (ARC-07).
	ExitTimeout = orchestrator.ExitTimeout

	minPrecision       = 1
	maxPrecision       = 34
	minChallengePrimes = 16
	maxChallengePrimes = 32
	minMerkleChunk     = uint64(1 << 20)
	maxMerkleChunk     = uint64(64 << 20)

	defaultSSHPort       = 22
	defaultRemoteWorkDir = "/var/tmp/fibcolab"
)

// ErrUsage wraps CLI syntax and validation errors mapped to ExitUsage (2).
var ErrUsage = errors.New("cli: usage error")

var (
	sessionNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)
	stopTargetRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,80}$`)
	sshHostRe     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,252}$`)
	sshUserRe     = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	resumeRunIDRe = regexp.MustCompile(`^fibcolab-[a-z0-9-]+$`)

	// Mirrors colabcli.ValidateRemoteWorkDir (SEC-P5-03) while respecting the 9/10/5 DAG.
	forbiddenWorkDirPrefixes = []string{
		"/tmp",
		"/dev",
		"/etc",
		"/usr",
		"/root",
		"/home",
		"/proc",
		"/sys",
		"/boot",
		"/bin",
		"/sbin",
		"/lib",
		"/run",
		"/content/drive",
		"/mnt/g",
	}
)

// Command holds the parsed subcommand, positional arguments, and validated flags.
type Command struct {
	Subcommand       string
	HelpTarget       string
	SessionAction    string
	TargetN          uint64
	Provider         string
	SSHHost          string
	SSHPort          int
	SSHUser          string
	SSHKey           string
	SSHKnownHosts    string
	RemoteWorkDir    string
	Mode             string
	Sequence         string
	GPUTier          string
	GPUProfile       string
	FallbackTier     bool
	FallbackCPU      bool
	AuthMode         string
	YesSpendCU       bool
	MaxCU            float64
	BurnRate         float64
	YesSpendUSD      bool
	HourlyRateUSD    float64
	MaxUSD           float64
	Timeout          time.Duration
	CampaignTimeout  time.Duration
	TTL              time.Duration
	AllowUnmeasured  bool
	HighMem          bool
	SessionName      string
	KeepSession      bool
	Orphans          bool
	All              bool
	Precision        int
	PrecisionSet     bool
	ChallengePrimes  int
	PrimesSet        bool
	MerkleChunk      string
	CPUAlgo          string
	RemoteFIBCVerify bool
	PullFIBC         string
	MaxPullBytes     uint64
	Checkpoint       bool
	CheckpointPolicy string
	Resume           bool
	ResumeRunID      string
	Profile          string
	Steps            string
	DryRun           bool
	MaxTBWGiB        uint64
	MinNVMeGBs       float64
	OutDir           string
	LeafLimbs        uint64
	CertOut          string
	ReportOut        string
	ExportNotebook   string
	LeaseFile        string
	JSON             bool
	Quiet            bool
	ProgressStderr   bool
}

// ParseIndex parses a strict Fibonacci index literal: "0" or [1-9](_?[0-9])*[kKmMbBgGtT]?.
// Values must lie in [0, remoteprobe.MaxSupportedIndex] (2.5e18).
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
	if hi != 0 || lo > remoteprobe.MaxSupportedIndex {
		return 0, fmt.Errorf("%w: index %q exceeds max %d", ErrUsage, raw, remoteprobe.MaxSupportedIndex)
	}
	return lo, nil
}

func splitIndexSuffix(raw string) (digits string, mult uint64) {
	switch raw[len(raw)-1] {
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

// ParseByteSize parses a positive byte size with optional binary suffix K, M, G (or KiB/MiB/GiB).
func ParseByteSize(raw string) (uint64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("%w: empty byte size", ErrUsage)
	}
	upper := strings.ToUpper(s)
	mult := uint64(1)
	numPart := s
	switch {
	case strings.HasSuffix(upper, "GIB"):
		mult = 1 << 30
		numPart = s[:len(s)-3]
	case strings.HasSuffix(upper, "MIB"):
		mult = 1 << 20
		numPart = s[:len(s)-3]
	case strings.HasSuffix(upper, "KIB"):
		mult = 1 << 10
		numPart = s[:len(s)-3]
	case strings.HasSuffix(upper, "G"):
		mult = 1 << 30
		numPart = s[:len(s)-1]
	case strings.HasSuffix(upper, "M"):
		mult = 1 << 20
		numPart = s[:len(s)-1]
	case strings.HasSuffix(upper, "K"):
		mult = 1 << 10
		numPart = s[:len(s)-1]
	}
	val, err := strconv.ParseUint(numPart, 10, 64)
	if err != nil || val == 0 {
		return 0, fmt.Errorf("%w: invalid byte size %q", ErrUsage, raw)
	}
	hi, lo := bits.Mul64(val, mult)
	if hi != 0 {
		return 0, fmt.Errorf("%w: byte size overflow %q", ErrUsage, raw)
	}
	return lo, nil
}

// ParseMerkleChunk validates --merkle-chunk as "0" or a power of 2 in [1M, 64M].
func ParseMerkleChunk(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "0" {
		return "0", nil
	}
	sz, err := ParseByteSize(trimmed)
	if err != nil || sz < minMerkleChunk || sz > maxMerkleChunk || bits.OnesCount64(sz) != 1 {
		return "", fmt.Errorf("%w: --merkle-chunk %q must be 0 or a power of 2 in [1M, 64M]", ErrUsage, raw)
	}
	return fmt.Sprintf("%dM", sz>>20), nil
}

// ValidateSessionName enforces SEC-COL-03 regex ^[a-z0-9][a-z0-9-]{1,30}$.
func ValidateSessionName(name string) error {
	if !sessionNameRe.MatchString(name) {
		return fmt.Errorf("%w: invalid --session %q (must match ^[a-z0-9][a-z0-9-]{1,30}$)", ErrUsage, name)
	}
	return nil
}

// ParseArgs manually parses CLI arguments without stdlib flag and validates all constraints.
func ParseArgs(args []string) (*Command, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("%w: missing subcommand (see 'fibcolab help')", ErrUsage)
	}
	sub, ok := normalizeSubcommand(args[0])
	if !ok {
		return nil, fmt.Errorf("%w: unknown subcommand %q (see 'fibcolab help')", ErrUsage, args[0])
	}

	cmd := &Command{
		Subcommand:      sub,
		Provider:        orchestrator.ProviderColab,
		SSHPort:         defaultSSHPort,
		RemoteWorkDir:   defaultRemoteWorkDir,
		Mode:            "gpu",
		Sequence:        remoteprobe.SequenceFib,
		GPUProfile:      "L4",
		AuthMode:        "adc",
		MaxCU:           budget.DefaultMaxCU,
		MaxUSD:          budget.DefaultMaxUSD,
		Precision:       7,
		ChallengePrimes: 16,
		MerkleChunk:     "16M",
		CPUAlgo:         "fast",
		Profile:         "B",
		MaxPullBytes:    orchestrator.DefaultMaxPullBytes,
	}
	if sub == "help" {
		return parseHelpArgs(cmd, args[1:])
	}

	posArgs, seenFlags, wantHelp, err := parseFlags(cmd, args[1:])
	if err != nil {
		return nil, err
	}
	if wantHelp {
		cmd.HelpTarget = sub
		cmd.Subcommand = "help"
		return cmd, nil
	}
	if err := bindPositionals(cmd, posArgs); err != nil {
		return nil, err
	}
	if err := finalizeCommand(cmd, seenFlags); err != nil {
		return nil, err
	}
	return cmd, nil
}

func parseHelpArgs(cmd *Command, rest []string) (*Command, error) {
	if len(rest) == 0 {
		return cmd, nil
	}
	if len(rest) == 1 {
		if rest[0] == "-h" || rest[0] == "--help" {
			return cmd, nil
		}
		target, ok := normalizeSubcommand(rest[0])
		if !ok {
			return nil, fmt.Errorf("%w: unknown subcommand %q for help (see 'fibcolab help')", ErrUsage, rest[0])
		}
		cmd.HelpTarget = target
		return cmd, nil
	}
	return nil, fmt.Errorf("%w: help accepts at most 1 subcommand argument", ErrUsage)
}

func normalizeSubcommand(tok string) (string, bool) {
	switch tok {
	case "auth-check", "plan", "probe", "run", "cross-verify", "campaign", "session", "stop":
		return tok, true
	case "version", "-v", "--version":
		return "version", true
	case "help", "-h", "--help":
		return "help", true
	default:
		return "", false
	}
}

func parseFlags(cmd *Command, rest []string) (pos []string, seen map[string]bool, wantHelp bool, err error) {
	seen = make(map[string]bool, 8)
	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		if tok == "--" {
			pos = append(pos, rest[i+1:]...)
			break
		}
		if tok == "-h" || tok == "--help" {
			return nil, nil, true, nil
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			pos = append(pos, tok)
			continue
		}
		name, eqVal, hasEq := strings.Cut(tok, "=")
		if name == "--tpu" {
			return nil, nil, false, fmt.Errorf("%w: --tpu is forbidden (TPUs are unsupported for exact 3x64-bit modular NTT)", ErrUsage)
		}
		if name == "--with-gmp" {
			return nil, nil, false, fmt.Errorf("%w: --with-gmp is unsupported (use --cpu-algo fast|matrix|all)", ErrUsage)
		}
		consumedNext, fErr := applyFlag(cmd, name, eqVal, hasEq, rest, i)
		if fErr != nil {
			return nil, nil, false, fErr
		}
		seen[canonicalFlagName(name)] = true
		if consumedNext {
			i++
		}
	}
	return pos, seen, false, nil
}

func applyFlag(cmd *Command, name, eqVal string, hasEq bool, rest []string, idx int) (bool, error) {
	if handled, err := applyBoolFlag(cmd, name, eqVal, hasEq); handled {
		return false, err
	}
	if !isValueFlag(name) {
		return false, fmt.Errorf("%w: unknown flag %q", ErrUsage, name)
	}
	val, consumedNext, err := resolveFlagVal(name, eqVal, hasEq, rest, idx)
	if err != nil {
		return false, err
	}
	if handled, sErr := applyStringFlag(cmd, name, val); handled {
		return consumedNext, sErr
	}
	if handled, nErr := applyValueFlag(cmd, name, val); handled {
		return consumedNext, nErr
	}
	return false, fmt.Errorf("%w: unknown flag %q", ErrUsage, name)
}

func applyBoolFlag(cmd *Command, name, eqVal string, hasEq bool) (bool, error) {
	dst := lookupBoolFlagPtr(cmd, name)
	if dst == nil {
		return false, nil
	}
	b := true
	if hasEq {
		parsed, err := parseStrictBool(eqVal)
		if err != nil {
			return true, fmt.Errorf("%w: invalid boolean for %s: %q", ErrUsage, name, eqVal)
		}
		b = parsed
	}
	*dst = b
	return true, nil
}

func lookupBoolFlagPtr(cmd *Command, name string) *bool {
	if p := lookupColabBoolFlagPtr(cmd, name); p != nil {
		return p
	}
	return lookupExecBoolFlagPtr(cmd, name)
}

func lookupColabBoolFlagPtr(cmd *Command, name string) *bool {
	switch name {
	case "--fallback-tier":
		return &cmd.FallbackTier
	case "--fallback-cpu":
		return &cmd.FallbackCPU
	case "--yes-spend-cu":
		return &cmd.YesSpendCU
	case "--yes-spend-usd":
		return &cmd.YesSpendUSD
	case "--allow-unmeasured":
		return &cmd.AllowUnmeasured
	case "--high-mem":
		return &cmd.HighMem
	case "--keep-session":
		return &cmd.KeepSession
	case "--orphans":
		return &cmd.Orphans
	case "--all":
		return &cmd.All
	default:
		return nil
	}
}

func lookupExecBoolFlagPtr(cmd *Command, name string) *bool {
	switch name {
	case "--remote-fibc-verify":
		return &cmd.RemoteFIBCVerify
	case "--checkpoint":
		return &cmd.Checkpoint
	case "--resume":
		return &cmd.Resume
	case "--dry-run":
		return &cmd.DryRun
	case "--json":
		return &cmd.JSON
	case "-q", "--quiet":
		return &cmd.Quiet
	case "--progress-stderr":
		return &cmd.ProgressStderr
	default:
		return nil
	}
}

func parseStrictBool(raw string) (bool, error) {
	switch strings.ToLower(raw) {
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	default:
		return false, errors.New("invalid bool")
	}
}

func resolveFlagVal(name, eqVal string, hasEq bool, rest []string, idx int) (val string, consumedNext bool, err error) {
	if hasEq {
		return eqVal, false, nil
	}
	if idx+1 >= len(rest) {
		return "", false, fmt.Errorf("%w: flag %s requires a value", ErrUsage, name)
	}
	return rest[idx+1], true, nil
}

func applyStringFlag(cmd *Command, name, val string) (bool, error) {
	if handled, err := applyTargetStringFlag(cmd, name, val); handled {
		return true, err
	}
	if handled, err := applySSHStringFlag(cmd, name, val); handled {
		return true, err
	}
	if handled, err := applyCampaignStringFlag(cmd, name, val); handled {
		return true, err
	}
	return applyPathStringFlag(cmd, name, val)
}

func applySSHStringFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--provider":
		low := strings.ToLower(strings.TrimSpace(val))
		if low != orchestrator.ProviderColab && low != orchestrator.ProviderSSH {
			return true, fmt.Errorf("%w: invalid --provider %q (allowed: colab, ssh)", ErrUsage, val)
		}
		cmd.Provider = low
		return true, nil
	case "--ssh-host":
		if err := validateSSHHostSyntax(val); err != nil {
			return true, err
		}
		cmd.SSHHost = val
		return true, nil
	case "--ssh-user":
		if !sshUserRe.MatchString(val) {
			return true, fmt.Errorf("%w: invalid --ssh-user %q (must match ^[a-z_][a-z0-9_-]{0,31}$)", ErrUsage, val)
		}
		cmd.SSHUser = val
		return true, nil
	case "--ssh-key":
		if err := validateSSHLocalPathSyntax("--ssh-key", val); err != nil {
			return true, err
		}
		cmd.SSHKey = val
		return true, nil
	case "--ssh-known-hosts":
		if err := validateSSHLocalPathSyntax("--ssh-known-hosts", val); err != nil {
			return true, err
		}
		cmd.SSHKnownHosts = val
		return true, nil
	case "--remote-work-dir":
		if err := validateRemoteWorkDirSyntax(val); err != nil {
			return true, err
		}
		cmd.RemoteWorkDir = path.Clean(val)
		return true, nil
	default:
		return false, nil
	}
}

func applyCampaignStringFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--profile":
		up := strings.ToUpper(strings.TrimSpace(val))
		if up != "A" && up != "B" {
			return true, fmt.Errorf("%w: invalid --profile %q (allowed: A, B)", ErrUsage, val)
		}
		cmd.Profile = up
		return true, nil
	case "--steps":
		trimmed := strings.TrimSpace(val)
		if trimmed == "" {
			return true, fmt.Errorf("%w: --steps cannot be empty", ErrUsage)
		}
		parts := strings.Split(trimmed, ",")
		norm := make([]string, 0, len(parts))
		for _, tok := range parts {
			clean := strings.TrimSpace(tok)
			if _, err := ParseIndex(clean); err != nil {
				return true, fmt.Errorf("%w: invalid step in --steps: %w", ErrUsage, err)
			}
			norm = append(norm, clean)
		}
		cmd.Steps = strings.Join(norm, ",")
		return true, nil
	case "--checkpoint-policy":
		low := strings.ToLower(strings.TrimSpace(val))
		switch low {
		case "auto", "half", "quarter", "all", "off":
			cmd.CheckpointPolicy = low
			return true, nil
		default:
			return true, fmt.Errorf("%w: invalid --checkpoint-policy %q (allowed: auto, half, quarter, all, off)", ErrUsage, val)
		}
	case "--resume-run-id":
		if !resumeRunIDRe.MatchString(val) {
			return true, fmt.Errorf("%w: invalid --resume-run-id %q (must match ^fibcolab-[a-z0-9-]+$)", ErrUsage, val)
		}
		cmd.ResumeRunID = val
		return true, nil
	case "--out-dir":
		if err := validateLocalPathSyntax("--out-dir", val); err != nil {
			return true, err
		}
		cmd.OutDir = val
		return true, nil
	default:
		return false, nil
	}
}

func applyTargetStringFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--mode":
		return true, setMode(cmd, val)
	case "--sequence":
		return true, setSequence(cmd, val)
	case "--gpu":
		tier, err := budget.ValidateGPUTier(val)
		if err != nil {
			return true, fmt.Errorf("%w: %w", ErrUsage, err)
		}
		cmd.GPUTier = tier
		return true, nil
	case "--gpu-profile":
		prof, err := remoteprobe.LookupProfile(val)
		if err != nil {
			return true, fmt.Errorf("%w: %w", ErrUsage, err)
		}
		cmd.GPUProfile = prof.Name
		return true, nil
	case "--auth":
		low := strings.ToLower(strings.TrimSpace(val))
		if low != "adc" && low != "oauth2" {
			return true, fmt.Errorf("%w: invalid --auth %q (allowed: adc, oauth2)", ErrUsage, val)
		}
		cmd.AuthMode = low
		return true, nil
	case "--cpu-algo":
		return true, setCPUAlgo(cmd, val)
	case "--merkle-chunk":
		chunk, err := ParseMerkleChunk(val)
		if err != nil {
			return true, err
		}
		cmd.MerkleChunk = chunk
		return true, nil
	default:
		return false, nil
	}
}

func setMode(cmd *Command, val string) error {
	low := strings.ToLower(strings.TrimSpace(val))
	if low != "gpu" && low != "cpu" && low != "cross-verify" {
		return fmt.Errorf("%w: invalid --mode %q (allowed: gpu, cpu, cross-verify)", ErrUsage, val)
	}
	cmd.Mode = low
	return nil
}

func setSequence(cmd *Command, val string) error {
	seq, err := remoteprobe.NormalizeSequence(val)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUsage, err)
	}
	cmd.Sequence = seq
	return nil
}

func setCPUAlgo(cmd *Command, val string) error {
	low := strings.ToLower(strings.TrimSpace(val))
	if low == "gmp" {
		return fmt.Errorf("%w: --cpu-algo gmp is unsupported (use fast, matrix, or all)", ErrUsage)
	}
	if low != "fast" && low != "matrix" && low != "all" {
		return fmt.Errorf("%w: invalid --cpu-algo %q (allowed: fast, matrix, all)", ErrUsage, val)
	}
	cmd.CPUAlgo = low
	return nil
}

func applyPathStringFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "-s", "--session":
		cmd.SessionName = strings.TrimSpace(val)
		return true, nil
	case "--pull-fibc":
		if err := validateLocalPathSyntax(name, val); err != nil {
			return true, err
		}
		cmd.PullFIBC = val
		return true, nil
	case "--cert-out":
		if err := validateLocalPathSyntax(name, val); err != nil {
			return true, err
		}
		cmd.CertOut = val
		return true, nil
	case "--report-out":
		if err := validateLocalPathSyntax(name, val); err != nil {
			return true, err
		}
		cmd.ReportOut = val
		return true, nil
	case "--export-notebook":
		if err := validateLocalPathSyntax(name, val); err != nil {
			return true, err
		}
		cmd.ExportNotebook = val
		return true, nil
	case "--lease-file":
		if err := validateLocalPathSyntax(name, val); err != nil {
			return true, err
		}
		cmd.LeaseFile = val
		return true, nil
	default:
		return false, nil
	}
}

func applyValueFlag(cmd *Command, name, val string) (bool, error) {
	if handled, err := applyBudgetValueFlag(cmd, name, val); handled {
		return true, err
	}
	if handled, err := applyUSDValueFlag(cmd, name, val); handled {
		return true, err
	}
	if handled, err := applyCampaignNumericFlag(cmd, name, val); handled {
		return true, err
	}
	return applyCryptoValueFlag(cmd, name, val)
}

func parsePositiveFiniteFloat(val string) (float64, bool) {
	v, err := strconv.ParseFloat(val, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return v, true
}

func parsePositiveDuration(val string) (time.Duration, bool) {
	d, err := time.ParseDuration(val)
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

func applyBudgetValueFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--max-cu":
		v, ok := parsePositiveFiniteFloat(val)
		if !ok || v > budget.MaxAllowedMaxCU {
			return true, fmt.Errorf("%w: --max-cu must be in (0, %.0f]", ErrUsage, budget.MaxAllowedMaxCU)
		}
		cmd.MaxCU = v
		return true, nil
	case "--burn-rate":
		v, ok := parsePositiveFiniteFloat(val)
		if !ok || v < budget.MinRateFloor {
			return true, fmt.Errorf("%w: --burn-rate must be finite and >= %.3f", ErrUsage, budget.MinRateFloor)
		}
		cmd.BurnRate = v
		return true, nil
	case "--timeout":
		d, ok := parsePositiveDuration(val)
		if !ok {
			return true, fmt.Errorf("%w: invalid --timeout %q (must be positive duration)", ErrUsage, val)
		}
		cmd.Timeout = d
		return true, nil
	case "--ttl":
		d, ok := parsePositiveDuration(val)
		if !ok {
			return true, fmt.Errorf("%w: invalid --ttl %q (must be positive duration)", ErrUsage, val)
		}
		cmd.TTL = d
		return true, nil
	default:
		return false, nil
	}
}

func applyUSDValueFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--ssh-port":
		v, err := strconv.Atoi(val)
		if err != nil || v < 1 || v > 65535 {
			return true, fmt.Errorf("%w: --ssh-port must be in 1..65535", ErrUsage)
		}
		cmd.SSHPort = v
		return true, nil
	case "--hourly-rate-usd":
		v, ok := parsePositiveFiniteFloat(val)
		if !ok || v < budget.MinRateFloor {
			return true, fmt.Errorf("%w: --hourly-rate-usd must be finite and >= %.3f", ErrUsage, budget.MinRateFloor)
		}
		cmd.HourlyRateUSD = v
		return true, nil
	case "--max-usd":
		v, ok := parsePositiveFiniteFloat(val)
		if !ok || v > budget.MaxAllowedMaxUSD {
			return true, fmt.Errorf("%w: --max-usd must be in (0, %.2f]", ErrUsage, budget.MaxAllowedMaxUSD)
		}
		cmd.MaxUSD = v
		return true, nil
	case "--campaign-timeout":
		d, ok := parsePositiveDuration(val)
		if !ok || budget.ValidateSSHCampaignTimeout(d) != nil {
			return true, fmt.Errorf("%w: --campaign-timeout must be in (0, %s]", ErrUsage, budget.MaxSSHCampaignTimeout)
		}
		cmd.CampaignTimeout = d
		return true, nil
	default:
		return false, nil
	}
}

func applyCampaignNumericFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--max-tbw-gib":
		v, err := strconv.ParseUint(val, 10, 64)
		if err != nil || v == 0 {
			return true, fmt.Errorf("%w: --max-tbw-gib must be > 0", ErrUsage)
		}
		cmd.MaxTBWGiB = v
		return true, nil
	case "--min-nvme-gbs":
		v, ok := parsePositiveFiniteFloat(val)
		if !ok {
			return true, fmt.Errorf("%w: --min-nvme-gbs must be > 0", ErrUsage)
		}
		cmd.MinNVMeGBs = v
		return true, nil
	case "--leaf-limbs":
		v, err := strconv.ParseUint(val, 10, 64)
		if err != nil || v == 0 {
			return true, fmt.Errorf("%w: --leaf-limbs must be > 0", ErrUsage)
		}
		cmd.LeafLimbs = v
		return true, nil
	default:
		return false, nil
	}
}

func applyCryptoValueFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "-p", "--precision":
		v, err := strconv.Atoi(val)
		if err != nil || v < minPrecision || v > maxPrecision {
			return true, fmt.Errorf("%w: --precision must be in [%d, %d]", ErrUsage, minPrecision, maxPrecision)
		}
		cmd.Precision = v
		cmd.PrecisionSet = true
		return true, nil
	case "--challenge-primes":
		v, err := strconv.Atoi(val)
		if err != nil || v < minChallengePrimes || v > maxChallengePrimes {
			return true, fmt.Errorf("%w: --challenge-primes must be in [%d, %d]", ErrUsage, minChallengePrimes, maxChallengePrimes)
		}
		cmd.ChallengePrimes = v
		cmd.PrimesSet = true
		return true, nil
	case "--max-pull-bytes":
		sz, err := ParseByteSize(val)
		if err != nil {
			return true, err
		}
		cmd.MaxPullBytes = sz
		return true, nil
	default:
		return false, nil
	}
}

func bindPositionals(cmd *Command, pos []string) error {
	switch cmd.Subcommand {
	case "version", "auth-check", "probe", "stop", "campaign":
		if len(pos) != 0 {
			return fmt.Errorf("%w: %s takes no positional arguments", ErrUsage, cmd.Subcommand)
		}
		return nil
	case "plan", "run", "cross-verify":
		if len(pos) != 1 {
			return fmt.Errorf("%w: %s requires exactly 1 index argument <N>", ErrUsage, cmd.Subcommand)
		}
		n, err := ParseIndex(pos[0])
		if err != nil {
			return err
		}
		cmd.TargetN = n
		return nil
	case "session":
		if len(pos) != 1 {
			return fmt.Errorf("%w: session requires 1 action (up|status|url|stop)", ErrUsage)
		}
		act := strings.ToLower(pos[0])
		if act != "up" && act != "status" && act != "url" && act != "stop" {
			return fmt.Errorf("%w: unknown session action %q (allowed: up, status, url, stop)", ErrUsage, pos[0])
		}
		cmd.SessionAction = act
		return nil
	default:
		return fmt.Errorf("%w: unsupported subcommand %q", ErrUsage, cmd.Subcommand)
	}
}

func finalizeCommand(cmd *Command, seenFlags map[string]bool) error {
	if err := validateProviderSubcommandCompat(cmd); err != nil {
		return err
	}
	if err := validateFlagAllowlist(cmd, seenFlags); err != nil {
		return err
	}
	if err := validateSessionFlag(cmd); err != nil {
		return err
	}
	if err := validateProviderDurations(cmd); err != nil {
		return err
	}
	if cmd.Subcommand == "cross-verify" {
		if !cmd.PrecisionSet {
			cmd.Precision = 34
		}
		if !cmd.PrimesSet {
			cmd.ChallengePrimes = 32
		}
	}
	if err := validateSubcommandReqs(cmd); err != nil {
		return err
	}
	if err := validateCrossFlagConstraints(cmd); err != nil {
		return err
	}
	return validateLocalOutputPathTargets(cmd)
}

func validateProviderSubcommandCompat(cmd *Command) error {
	if cmd.Provider == orchestrator.ProviderSSH {
		switch cmd.Subcommand {
		case "auth-check":
			return fmt.Errorf("%w: auth-check is only supported with --provider colab", ErrUsage)
		case "session":
			return fmt.Errorf("%w: session is only supported with --provider colab (FibColab does not manage external SSH VM lifecycles)", ErrUsage)
		}
		return nil
	}
	if cmd.Subcommand == "campaign" {
		return fmt.Errorf("%w: campaign requires --provider ssh", ErrUsage)
	}
	return nil
}

func validateCrossFlagConstraints(cmd *Command) error {
	if cmd.BurnRate > 0 && (cmd.GPUTier == budget.TierBest || cmd.FallbackTier) {
		return fmt.Errorf("%w: --burn-rate cannot be combined with --gpu best or --fallback-tier", ErrUsage)
	}
	if cmd.Subcommand == "run" && cmd.Mode == "cpu" &&
		(cmd.Checkpoint || cmd.CheckpointPolicy != "" || cmd.Resume || cmd.ResumeRunID != "") {
		return fmt.Errorf("%w: --checkpoint/--checkpoint-policy/--resume/--resume-run-id are not supported with --mode cpu", ErrUsage)
	}
	if cmd.PullFIBC != "" && (cmd.Subcommand == "run" || cmd.Subcommand == "cross-verify") {
		if sz := remoteprobe.EstimateSequenceBytes(cmd.TargetN, cmd.Sequence); sz > cmd.MaxPullBytes {
			return fmt.Errorf("%w: target N=%d (%s) binary frame size (%d bytes) exceeds --max-pull-bytes (%d bytes)",
				ErrUsage, cmd.TargetN, cmd.Sequence, sz, cmd.MaxPullBytes)
		}
	}
	return nil
}

func validateLocalOutputPathTargets(cmd *Command) error {
	fileFlags := []struct {
		name string
		val  string
	}{
		{"--cert-out", cmd.CertOut},
		{"--report-out", cmd.ReportOut},
		{"--pull-fibc", cmd.PullFIBC},
		{"--export-notebook", cmd.ExportNotebook},
		{"--lease-file", cmd.LeaseFile},
	}
	for _, ff := range fileFlags {
		if ff.val == "" {
			continue
		}
		if info, err := os.Stat(ff.val); err == nil && info.IsDir() {
			return fmt.Errorf("%w: %s %q points to an existing directory (expected a file path)", ErrUsage, ff.name, ff.val)
		}
	}
	if cmd.OutDir != "" {
		if info, err := os.Stat(cmd.OutDir); err == nil && !info.IsDir() {
			return fmt.Errorf("%w: --out-dir %q points to an existing non-directory file", ErrUsage, cmd.OutDir)
		}
	}
	return nil
}

func validateProviderDurations(cmd *Command) error {
	if cmd.Provider == orchestrator.ProviderSSH {
		if cmd.Timeout > 0 && budget.ValidateSSHTimeout(cmd.Timeout) != nil {
			return fmt.Errorf("%w: --timeout on --provider ssh must be in (0, %s]", ErrUsage, budget.MaxSSHStepTimeout)
		}
		if cmd.TTL > 0 && budget.ValidateSSHTimeout(cmd.TTL) != nil {
			return fmt.Errorf("%w: --ttl on --provider ssh must be in (0, %s]", ErrUsage, budget.MaxSSHStepTimeout)
		}
		return nil
	}
	if cmd.Timeout > 0 && budget.ValidateTimeout(cmd.Timeout) != nil {
		return fmt.Errorf("%w: --timeout must be in (0, %s]", ErrUsage, budget.MaxSyncTimeout)
	}
	if cmd.TTL > 0 && budget.ValidateTimeout(cmd.TTL) != nil {
		return fmt.Errorf("%w: --ttl must be in (0, %s]", ErrUsage, budget.MaxSyncTimeout)
	}
	return nil
}

func validateSessionFlag(cmd *Command) error {
	if cmd.SessionName == "" {
		return nil
	}
	if cmd.Subcommand == "stop" || (cmd.Subcommand == "session" && cmd.SessionAction == "stop") {
		if !stopTargetRe.MatchString(cmd.SessionName) {
			return fmt.Errorf("%w: invalid session or endpoint identifier %q", ErrUsage, cmd.SessionName)
		}
		return nil
	}
	return ValidateSessionName(cmd.SessionName)
}

func validateSubcommandReqs(cmd *Command) error {
	if cmd.Provider == orchestrator.ProviderSSH {
		return validateSSHSubcommandReqs(cmd)
	}
	return validateColabSubcommandReqs(cmd)
}

func validateColabSubcommandReqs(cmd *Command) error {
	switch cmd.Subcommand {
	case "run":
		return validateColabRunReqs(cmd)
	case "probe", "cross-verify":
		if cmd.GPUTier == "" {
			return fmt.Errorf("%w: --gpu <best|none|T4|L4|G4|A100|H100> is mandatory for %s", ErrUsage, cmd.Subcommand)
		}
	case "session":
		return validateColabSessionReqs(cmd)
	case "stop":
		if countStopModes(cmd) != 1 {
			return fmt.Errorf("%w: stop requires exactly one of -s <session|endpoint>, --orphans, or --all", ErrUsage)
		}
	}
	return nil
}

func validateColabRunReqs(cmd *Command) error {
	if cmd.Mode != "gpu" && cmd.Mode != "cpu" {
		return fmt.Errorf("%w: run --mode must be gpu or cpu", ErrUsage)
	}
	if cmd.GPUTier == "" {
		return fmt.Errorf("%w: --gpu <best|none|T4|L4|G4|A100|H100> is mandatory for run", ErrUsage)
	}
	return nil
}

func validateColabSessionReqs(cmd *Command) error {
	if cmd.SessionAction == "up" && cmd.GPUTier == "" {
		return fmt.Errorf("%w: --gpu <best|none|T4|L4|G4|A100|H100> is mandatory for session up", ErrUsage)
	}
	if (cmd.SessionAction == "url" || cmd.SessionAction == "stop") && cmd.SessionName == "" {
		return fmt.Errorf("%w: -s/--session is mandatory for session %s", ErrUsage, cmd.SessionAction)
	}
	return nil
}

func validateSSHSubcommandReqs(cmd *Command) error {
	switch cmd.Subcommand {
	case "plan":
		return nil
	case "run":
		if cmd.Mode != "gpu" && cmd.Mode != "cpu" {
			return fmt.Errorf("%w: run --mode must be gpu or cpu", ErrUsage)
		}
		return requireSSHConnectionFlags(cmd)
	case "probe", "cross-verify":
		return requireSSHConnectionFlags(cmd)
	case "campaign":
		if cmd.DryRun {
			return nil
		}
		return requireSSHConnectionFlags(cmd)
	case "stop":
		if countStopModes(cmd) != 1 {
			return fmt.Errorf("%w: stop requires exactly one of -s <session|endpoint>, --orphans, or --all", ErrUsage)
		}
		return requireSSHConnectionFlags(cmd)
	default:
		return nil
	}
}

func requireSSHConnectionFlags(cmd *Command) error {
	if cmd.SSHHost == "" {
		return fmt.Errorf("%w: --ssh-host is required for --provider ssh", ErrUsage)
	}
	if cmd.SSHUser == "" {
		return fmt.Errorf("%w: --ssh-user is required for --provider ssh", ErrUsage)
	}
	if cmd.SSHKey == "" {
		return fmt.Errorf("%w: --ssh-key is required for --provider ssh", ErrUsage)
	}
	return nil
}

func validateSSHHostSyntax(host string) error {
	if host == "" || strings.HasPrefix(host, "-") || hasControlOrSpace(host) {
		return fmt.Errorf("%w: invalid --ssh-host %q", ErrUsage, host)
	}
	if strings.ContainsRune(host, '%') {
		return fmt.Errorf("%w: zone identifier forbidden in --ssh-host %q", ErrUsage, host)
	}
	if net.ParseIP(host) != nil {
		return nil
	}
	if !sshHostRe.MatchString(host) {
		return fmt.Errorf("%w: --ssh-host %q must be a hostname or IP literal", ErrUsage, host)
	}
	return nil
}

func validateLocalPathSyntax(flagName, p string) error {
	if p == "" || strings.TrimSpace(p) != p || strings.HasPrefix(p, "-") || hasControlChar(p) {
		return fmt.Errorf("%w: invalid %s path %q", ErrUsage, flagName, p)
	}
	return nil
}

func validateSSHLocalPathSyntax(flagName, p string) error {
	if err := validateLocalPathSyntax(flagName, p); err != nil {
		return err
	}
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, "/") {
		return fmt.Errorf("%w: %s %q must be an absolute path", ErrUsage, flagName, p)
	}
	return nil
}

func validateRemoteWorkDirSyntax(dir string) error {
	if dir == "" || strings.HasPrefix(dir, "-") || !strings.HasPrefix(dir, "/") {
		return fmt.Errorf("%w: --remote-work-dir %q must be an absolute POSIX path", ErrUsage, dir)
	}
	if hasControlOrSpace(dir) || strings.ContainsAny(dir, ";|&$`'\"\\") || strings.Contains(dir, "//") {
		return fmt.Errorf("%w: --remote-work-dir %q contains forbidden characters", ErrUsage, dir)
	}
	for seg := range strings.SplitSeq(dir, "/") {
		if seg == "." || seg == ".." {
			return fmt.Errorf("%w: --remote-work-dir %q must not contain '.' or '..'", ErrUsage, dir)
		}
	}
	clean := path.Clean(dir)
	if clean == "/" || clean == "/var" {
		return fmt.Errorf("%w: --remote-work-dir %q is not permitted", ErrUsage, dir)
	}
	low := strings.ToLower(clean)
	for _, pref := range forbiddenWorkDirPrefixes {
		if low == pref || strings.HasPrefix(low, pref+"/") {
			return fmt.Errorf("%w: --remote-work-dir %q points to a forbidden prefix %q", ErrUsage, dir, pref)
		}
	}
	return nil
}

func hasControlOrSpace(s string) bool {
	for i := range len(s) {
		if s[i] <= 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func hasControlChar(s string) bool {
	for i := range len(s) {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func countStopModes(cmd *Command) int {
	n := 0
	if cmd.SessionName != "" {
		n++
	}
	if cmd.Orphans {
		n++
	}
	if cmd.All {
		n++
	}
	return n
}

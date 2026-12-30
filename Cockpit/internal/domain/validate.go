package domain

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"net"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	artifactIDRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`)
	sessionNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)
	stopTargetRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,80}$`)
	memLimitRe    = regexp.MustCompile(`^[1-9]\d*[kKmMgGtT]?$`)
	hex64Re       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	sshHostRe     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,252}$`)
	sshUserRe     = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
)

// ValidateLoopbackAddr verifies that addr is strictly a loopback host:port
// binding (127.0.0.1, localhost, or ::1).
func ValidateLoopbackAddr(addr string) (host, port string, err error) {
	host, port, err = net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "", "", fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	portNum, pErr := strconv.Atoi(port)
	if pErr != nil || portNum < 0 || portNum > 65535 {
		return "", "", fmt.Errorf("invalid port %q in listen address", port)
	}
	lowHost := strings.ToLower(host)
	if lowHost != "127.0.0.1" && lowHost != "localhost" && lowHost != "::1" {
		return "", "", fmt.Errorf("refusing non-loopback listen host %q (only 127.0.0.1, localhost, or ::1 allowed)", host)
	}
	return host, port, nil
}

// ValidateArtifactID checks that id is a safe filename with no traversal or separators.
func ValidateArtifactID(id string) error {
	if !artifactIDRe.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("invalid artifact id %q", id)
	}
	return nil
}

// ValidateStateFileID checks that a confined state filename (e.g. lease_file) is a safe artifact ID.
func ValidateStateFileID(field, id string) error {
	if err := ValidateArtifactID(id); err != nil {
		return fmt.Errorf("invalid %s %q: %w", field, id, err)
	}
	return nil
}

// ValidateCPUAlgo validates and normalizes a CPU/ fibcalc algorithm ("fast", "matrix", or "all").
// An empty string defaults to "fast".
func ValidateCPUAlgo(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "fast":
		return "fast", nil
	case "matrix":
		return "matrix", nil
	case "all":
		return "all", nil
	default:
		return "", fmt.Errorf("invalid cpu_algo %q (allowed: fast, matrix, all)", raw)
	}
}

// ValidateArtifactScope checks that scope is one of certs, exports, or contracts.
func ValidateArtifactScope(scope string) error {
	switch scope {
	case ScopeCerts, ScopeExports, ScopeContracts:
		return nil
	default:
		return fmt.Errorf("invalid artifact scope %q (allowed: certs, exports, contracts)", scope)
	}
}

// ValidateMemoryLimit validates fibcalc -memory-limit syntax (<positive int>[K|M|G|T]).
func ValidateMemoryLimit(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if !memLimitRe.MatchString(s) {
		return fmt.Errorf("invalid memory_limit %q (expected <positive integer>[K|M|G|T], e.g. 8G or 512M)", raw)
	}
	return nil
}

// ValidateMerkleChunk validates and normalizes --merkle-chunk as "0" or a power of 2 in [1M, 64M].
func ValidateMerkleChunk(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultMerkleChunk, nil
	}
	if s == "0" {
		return "0", nil
	}
	upper := strings.ToUpper(s)
	var bytesVal uint64
	switch {
	case strings.HasSuffix(upper, "MIB"):
		v, err := strconv.ParseUint(s[:len(s)-3], 10, 64)
		if err != nil {
			return "", fmt.Errorf("invalid merkle_chunk %q", raw)
		}
		bytesVal = v << 20
	case strings.HasSuffix(upper, "M"):
		v, err := strconv.ParseUint(s[:len(s)-1], 10, 64)
		if err != nil {
			return "", fmt.Errorf("invalid merkle_chunk %q", raw)
		}
		bytesVal = v << 20
	default:
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return "", fmt.Errorf("invalid merkle_chunk %q", raw)
		}
		bytesVal = v
	}
	const (
		minChunk = uint64(1 << 20)
		maxChunk = uint64(64 << 20)
	)
	if bytesVal < minChunk || bytesVal > maxChunk || bits.OnesCount64(bytesVal) != 1 {
		return "", fmt.Errorf("merkle_chunk %q must be 0 or a power of 2 in [1M, 64M]", raw)
	}
	return fmt.Sprintf("%dM", bytesVal>>20), nil
}

// ValidateGPUTier validates a Colab GPU tier and returns its canonical casing.
func ValidateGPUTier(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "BEST", "AUTO":
		return "best", nil
	case "NONE":
		return "none", nil
	case "T4":
		return "T4", nil
	case "L4":
		return "L4", nil
	case "G4":
		return "G4", nil
	case "A100":
		return "A100", nil
	case "H100":
		return "H100", nil
	default:
		return "", fmt.Errorf("unsupported gpu_tier %q (allowed: best, none, T4, L4, G4, A100, H100)", raw)
	}
}

// ValidateGPUProfile validates a Colab 0-CU planning profile among the 7 supported profiles.
func ValidateGPUProfile(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "T4":
		return "T4", nil
	case "L4":
		return "L4", nil
	case "A100-40":
		return "A100-40", nil
	case "A100-80":
		return "A100-80", nil
	case "H100-80":
		return "H100-80", nil
	case "G4-96":
		return "G4-96", nil
	case "CPU":
		return "CPU", nil
	default:
		return "", fmt.Errorf("unsupported gpu_profile %q (allowed: T4, L4, A100-40, A100-80, H100-80, G4-96, CPU)", raw)
	}
}

// TierRequiresBurnRate reports whether tier lacks an empirically measured burn rate
// in fibcolab and therefore requires an explicit burn_rate (unless allow_unmeasured).
func TierRequiresBurnRate(tier string) bool {
	canon, err := ValidateGPUTier(tier)
	if err != nil {
		return true
	}
	return canon != "L4" && canon != "A100" && canon != "best"
}

// ValidateSessionName enforces SEC-COL-03 session naming ^[a-z0-9][a-z0-9-]{1,30}$.
func ValidateSessionName(name string) error {
	if !sessionNameRe.MatchString(name) {
		return fmt.Errorf("invalid session name %q (must match ^[a-z0-9][a-z0-9-]{1,30}$)", name)
	}
	return nil
}

// ValidateStopTarget enforces safe session or endpoint naming for fibcolab stop.
func ValidateStopTarget(name string) error {
	if !stopTargetRe.MatchString(name) {
		return fmt.Errorf("invalid stop target %q", name)
	}
	return nil
}

// IsValidHex64 reports whether s is a 64-character lowercase hexadecimal string.
func IsValidHex64(s string) bool {
	return hex64Re.MatchString(strings.ToLower(strings.TrimSpace(s)))
}

// ValidateSequence validates and normalizes sequence ("fib", "lucas", or "pair").
// An empty string defaults to "fib".
func ValidateSequence(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", SequenceFib:
		return SequenceFib, nil
	case SequenceLucas:
		return SequenceLucas, nil
	case SequencePair:
		return SequencePair, nil
	default:
		return "", fmt.Errorf("invalid sequence %q (allowed: fib, lucas, pair)", raw)
	}
}

// ValidateCreateJobRequest validates and normalizes a job creation request.
func ValidateCreateJobRequest(req *CreateJobRequestDTO) error {
	if req == nil {
		return errors.New("nil request")
	}
	if len(req.Targets) == 0 {
		return errors.New("targets must contain at least one target")
	}
	if len(req.Targets) > MaxJobTargets {
		return fmt.Errorf("targets must contain at most %d targets", MaxJobTargets)
	}
	if err := validateJobGlobalOptions(req); err != nil {
		return err
	}
	if err := validateJobInputMode(req); err != nil {
		return err
	}
	return validateUniqueTargets(req.Targets, req.List != "" || req.Range != "", req.TimeoutSec)
}

func validateUniqueTargets(targets []TargetSpecDTO, isListOrRange bool, timeoutSec int) error {
	seenTargets := make(map[string]bool, len(targets))
	seenGPUEngines := make(map[string]bool, len(targets))
	for i := range targets {
		if err := validateTargetSpec(&targets[i], isListOrRange, timeoutSec); err != nil {
			return fmt.Errorf("targets[%d] (%s): %w", i, targets[i].TargetID, err)
		}
		if seenTargets[targets[i].TargetID] {
			return fmt.Errorf("targets[%d] (%s): duplicate target_id", i, targets[i].TargetID)
		}
		seenTargets[targets[i].TargetID] = true
		if EngineForTargetID(targets[i].TargetID) == EngineGPU {
			eng := resolvedGPUEngineKey(targets[i])
			if seenGPUEngines[eng] {
				return fmt.Errorf("targets[%d] (%s): duplicate resolved gpu_engine %q", i, targets[i].TargetID, eng)
			}
			seenGPUEngines[eng] = true
		}
	}
	return nil
}

func resolvedGPUEngineKey(spec TargetSpecDTO) string {
	if spec.GPUEngine != "" {
		return spec.GPUEngine
	}
	switch spec.TargetID {
	case TargetGPUInproc:
		return "inproc"
	case TargetGPUCPU:
		return "cpu"
	case TargetGPUCUDA:
		return "cuda"
	default:
		return "auto"
	}
}

func validateJobGlobalOptions(req *CreateJobRequestDTO) error {
	seq, err := ValidateSequence(req.Sequence)
	if err != nil {
		return err
	}
	req.Sequence = seq

	mc, err := ValidateMerkleChunk(req.MerkleChunk)
	if err != nil {
		return err
	}
	req.MerkleChunk = mc

	if req.Precision != 0 && (req.Precision < MinPrecision || req.Precision > MaxPrecision) {
		return fmt.Errorf("precision must be in [%d, %d]", MinPrecision, MaxPrecision)
	}
	if req.ChallengePrimes != 0 && (req.ChallengePrimes < MinChallengePrimes || req.ChallengePrimes > MaxChallengePrimes) {
		return fmt.Errorf("challenge_primes must be in [%d, %d]", MinChallengePrimes, MaxChallengePrimes)
	}
	if req.TimeoutSec < 0 {
		return errors.New("timeout_sec cannot be negative")
	}
	return nil
}

func validateJobInputMode(req *CreateJobRequestDTO) error {
	modes := countInputModes(req)
	if modes == 0 {
		if allTargetsAreProbe(req.Targets) {
			req.N = "0"
			return nil
		}
		return errors.New("one of n, list, or range is required")
	}
	if modes > 1 {
		return errors.New("specify only one of n, list, or range")
	}
	if strings.TrimSpace(req.N) != "" {
		if _, err := ParseIndex(req.N); err != nil {
			return fmt.Errorf("invalid n: %w", err)
		}
	}
	if strings.TrimSpace(req.List) != "" {
		if _, err := ParseList(req.List); err != nil {
			return fmt.Errorf("invalid list: %w", err)
		}
	}
	if strings.TrimSpace(req.Range) != "" {
		return validateRangeForTargets(req.Range, req.Targets)
	}
	return nil
}

func countInputModes(req *CreateJobRequestDTO) int {
	modes := 0
	if strings.TrimSpace(req.N) != "" {
		modes++
	}
	if strings.TrimSpace(req.List) != "" {
		modes++
	}
	if strings.TrimSpace(req.Range) != "" {
		modes++
	}
	return modes
}

func allTargetsAreProbe(targets []TargetSpecDTO) bool {
	for i := range targets {
		if targets[i].TargetID != TargetColabProbe {
			return false
		}
	}
	return true
}

func validateRangeForTargets(rawRange string, targets []TargetSpecDTO) error {
	start, end, err := ParseRange(rawRange)
	if err != nil {
		return err
	}
	for i := range targets {
		if EngineForTargetID(targets[i].TargetID) == EngineGPU {
			if _, expErr := ExpandRange(start, end, MaxGPUListExpansion); expErr != nil {
				return fmt.Errorf("GPU range expansion: %w", expErr)
			}
		}
	}
	return nil
}

func validateTargetSpec(spec *TargetSpecDTO, isListOrRange bool, timeoutSec int) error {
	if !IsValidTargetID(spec.TargetID) {
		return fmt.Errorf("unknown target_id %q", spec.TargetID)
	}
	switch EngineForTargetID(spec.TargetID) {
	case EngineCPU:
		return validateCPUTargetSpec(spec)
	case EngineGPU:
		return validateGPUTargetSpec(spec)
	case EngineColab:
		return validateColabTargetSpec(spec, isListOrRange, timeoutSec)
	default:
		return fmt.Errorf("unsupported target %q", spec.TargetID)
	}
}

func validateCPUTargetSpec(spec *TargetSpecDTO) error {
	if spec.CPUAlgo != "" {
		algo, err := ValidateCPUAlgo(spec.CPUAlgo)
		if err != nil {
			return err
		}
		spec.CPUAlgo = algo
	}
	if err := ValidateMemoryLimit(spec.MemoryLimit); err != nil {
		return err
	}
	if spec.GCControl != "" {
		switch strings.ToLower(strings.TrimSpace(spec.GCControl)) {
		case "auto", "aggressive", "disabled":
			spec.GCControl = strings.ToLower(strings.TrimSpace(spec.GCControl))
		default:
			return fmt.Errorf("invalid gc_control %q", spec.GCControl)
		}
	}
	if spec.Threshold < -1 || spec.FFTThreshold < -1 || spec.StrassenThreshold < 0 {
		return errors.New("invalid negative CPU threshold")
	}
	return nil
}

func validateGPUTargetSpec(spec *TargetSpecDTO) error {
	if err := validateGPUEngineAndCompact(spec); err != nil {
		return err
	}
	if spec.CheckpointPolicy != "" {
		if err := validateCheckpointPolicy(spec.CheckpointPolicy); err != nil {
			return err
		}
		spec.CheckpointPolicy = strings.ToLower(strings.TrimSpace(spec.CheckpointPolicy))
	}
	if spec.LeafLimbs != "" && spec.LeafLimbs != "0" {
		if _, err := ParseIndex(spec.LeafLimbs); err != nil {
			return fmt.Errorf("invalid leaf_limbs: %w", err)
		}
	}
	if spec.Threads < 0 || spec.Threads > 4096 {
		return errors.New("threads must be in [0, 4096]")
	}
	if spec.Resume != "" {
		if err := ValidateArtifactID(spec.Resume); err != nil {
			return fmt.Errorf("invalid resume job id: %w", err)
		}
	}
	if spec.ResumeCheckpointID != "" {
		if err := ValidateArtifactID(spec.ResumeCheckpointID); err != nil {
			return fmt.Errorf("invalid resume_checkpoint_id: %w", err)
		}
	}
	return nil
}

func validateGPUEngineAndCompact(spec *TargetSpecDTO) error {
	if spec.GPUEngine != "" {
		switch strings.ToLower(strings.TrimSpace(spec.GPUEngine)) {
		case "auto", "inproc", "cpu", "cuda":
			spec.GPUEngine = strings.ToLower(strings.TrimSpace(spec.GPUEngine))
		default:
			return fmt.Errorf("invalid gpu_engine %q", spec.GPUEngine)
		}
	}
	if spec.Compact != "" {
		switch strings.ToLower(strings.TrimSpace(spec.Compact)) {
		case "auto", "off", "sb2", "sb3":
			spec.Compact = strings.ToLower(strings.TrimSpace(spec.Compact))
		default:
			return fmt.Errorf("invalid compact mode %q", spec.Compact)
		}
	}
	return nil
}

func validateColabTargetSpec(spec *TargetSpecDTO, isListOrRange bool, timeoutSec int) error {
	if isListOrRange {
		return errors.New("colab targets do not support list or range modes")
	}
	provider := strings.ToLower(strings.TrimSpace(spec.Provider))
	if provider == "" {
		provider = ProviderColab
	}
	spec.Provider = provider
	switch provider {
	case ProviderSSH:
		return validateSSHTargetSpec(spec, timeoutSec)
	case ProviderColab:
		return validateColabProviderSpec(spec)
	default:
		return fmt.Errorf("invalid provider %q (allowed: colab, ssh)", spec.Provider)
	}
}

func validateColabProviderSpec(spec *TargetSpecDTO) error {
	if !spec.ConfirmSpendCU && !spec.ConfirmSpend {
		return errors.New("confirm_spend_cu=true is mandatory for Colab targets")
	}
	spec.ConfirmSpendCU = true
	tier, err := ValidateGPUTier(spec.GPUTier)
	if err != nil {
		return err
	}
	spec.GPUTier = tier

	maxCU := DefaultColabMaxCU
	if spec.TargetID == TargetColabProbe {
		maxCU = DefaultColabProbeMaxCU
	}
	if spec.MaxCU != nil {
		maxCU = *spec.MaxCU
	}
	if err := validateMaxCU(maxCU); err != nil {
		return err
	}
	spec.MaxCU = &maxCU

	if err := validateBurnRate(tier, spec.BurnRate, spec.AllowUnmeasured); err != nil {
		return err
	}
	return validateCommonRemoteTargetOptions(spec)
}

func validateSSHTargetSpec(spec *TargetSpecDTO, timeoutSec int) error {
	if !spec.ConfirmSpend {
		return errors.New("confirm_spend=true is mandatory for SSH targets")
	}
	if timeoutSec > MaxSSHTimeoutSec {
		return fmt.Errorf("timeout_sec on ssh provider must be <= %d (12h)", MaxSSHTimeoutSec)
	}
	if err := validateSSHBudgetFields(spec); err != nil {
		return err
	}
	if err := validateSSHConnectionFields(spec); err != nil {
		return err
	}
	if spec.GPUTier != "" {
		tier, err := ValidateGPUTier(spec.GPUTier)
		if err != nil {
			return err
		}
		spec.GPUTier = tier
	}
	if spec.CheckpointPolicy != "" {
		if err := validateCheckpointPolicy(spec.CheckpointPolicy); err != nil {
			return err
		}
		spec.CheckpointPolicy = strings.ToLower(strings.TrimSpace(spec.CheckpointPolicy))
	}
	return validateCommonRemoteTargetOptions(spec)
}

func validateSSHBudgetFields(spec *TargetSpecDTO) error {
	if spec.HourlyRateUSD == nil {
		return errors.New("hourly_rate_usd is required for SSH targets")
	}
	rate := *spec.HourlyRateUSD
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
		return errors.New("hourly_rate_usd must be finite and > 0")
	}
	maxUSD := DefaultSSHMaxUSD
	if spec.MaxUSD != nil {
		maxUSD = *spec.MaxUSD
	}
	if math.IsNaN(maxUSD) || math.IsInf(maxUSD, 0) || maxUSD <= 0 || maxUSD > MaxSSHMaxUSD {
		return fmt.Errorf("max_usd must be finite and in (0, %.2f]", MaxSSHMaxUSD)
	}
	spec.MaxUSD = &maxUSD
	return nil
}

func validateSSHConnectionFields(spec *TargetSpecDTO) error {
	if err := ValidateSSHHost(spec.SSHHost); err != nil {
		return err
	}
	if err := ValidateSSHUser(spec.SSHUser); err != nil {
		return err
	}
	if spec.SSHPort == 0 {
		spec.SSHPort = DefaultSSHPort
	}
	if spec.SSHPort < 1 || spec.SSHPort > 65535 {
		return fmt.Errorf("ssh_port %d must be in 1..65535", spec.SSHPort)
	}
	if err := ValidateSSHLocalPath("ssh_key", spec.SSHKey); err != nil {
		return err
	}
	if strings.TrimSpace(spec.SSHKnownHosts) != "" {
		if err := ValidateSSHLocalPath("ssh_known_hosts", spec.SSHKnownHosts); err != nil {
			return err
		}
	}
	if strings.TrimSpace(spec.RemoteWorkDir) == "" {
		spec.RemoteWorkDir = DefaultRemoteWorkDir
	}
	if err := ValidateRemoteWorkDir(spec.RemoteWorkDir); err != nil {
		return err
	}
	spec.RemoteWorkDir = strings.TrimRight(spec.RemoteWorkDir, "/")
	return nil
}

func validateCommonRemoteTargetOptions(spec *TargetSpecDTO) error {
	if spec.Session != "" {
		if err := ValidateSessionName(spec.Session); err != nil {
			return err
		}
	}
	if spec.CPUAlgo != "" {
		algo, err := ValidateCPUAlgo(spec.CPUAlgo)
		if err != nil {
			return fmt.Errorf("invalid colab cpu_algo %q (allowed: fast, matrix, all)", spec.CPUAlgo)
		}
		spec.CPUAlgo = algo
	}
	if spec.LeaseFile != "" {
		if err := ValidateStateFileID("lease_file", spec.LeaseFile); err != nil {
			return err
		}
	}
	return nil
}

func validateCheckpointPolicy(raw string) error {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto", "half", "quarter", "all", "off":
		return nil
	default:
		return fmt.Errorf("invalid checkpoint_policy %q", raw)
	}
}

// ValidateSSHHost enforces SEC-P2-02 / SEC-P5-02 safe hostname or IP literal syntax.
func ValidateSSHHost(host string) error {
	if host == "" || strings.HasPrefix(host, "-") || hasControlOrSpace(host) {
		return fmt.Errorf("invalid ssh_host %q", host)
	}
	if strings.ContainsRune(host, '%') {
		return fmt.Errorf("zone identifier forbidden in ssh_host %q", host)
	}
	if net.ParseIP(host) != nil {
		return nil
	}
	if !sshHostRe.MatchString(host) {
		return fmt.Errorf("ssh_host %q must be a hostname or IP literal", host)
	}
	return nil
}

// ValidateSSHUser enforces POSIX SSH username syntax ^[a-z_][a-z0-9_-]{0,31}$.
func ValidateSSHUser(user string) error {
	if !sshUserRe.MatchString(user) {
		return fmt.Errorf("invalid ssh_user %q (must match ^[a-z_][a-z0-9_-]{0,31}$)", user)
	}
	return nil
}

// ValidateSSHLocalPath checks that a local SSH key or known_hosts path is absolute and never starts with '-'.
func ValidateSSHLocalPath(field, p string) error {
	if p == "" || strings.HasPrefix(p, "-") || hasControlChar(p) || strings.TrimSpace(p) != p {
		return fmt.Errorf("invalid %s path %q", field, p)
	}
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, "/") {
		return fmt.Errorf("%s %q must be an absolute path", field, p)
	}
	return nil
}

// ValidateRemoteWorkDir validates an absolute POSIX remote work directory for SSH VMs.
func ValidateRemoteWorkDir(dir string) error {
	if dir == "" || strings.HasPrefix(dir, "-") || !strings.HasPrefix(dir, "/") {
		return fmt.Errorf("remote_work_dir %q must be an absolute POSIX path", dir)
	}
	if hasControlOrSpace(dir) || strings.ContainsAny(dir, ";|&$`'\"\\") {
		return fmt.Errorf("remote_work_dir %q contains forbidden characters", dir)
	}
	for seg := range strings.SplitSeq(dir, "/") {
		if seg == ".." {
			return fmt.Errorf("remote_work_dir %q must not contain '..'", dir)
		}
	}
	clean := strings.TrimRight(dir, "/")
	if clean == "" {
		return errors.New("remote_work_dir cannot be '/'")
	}
	low := strings.ToLower(clean)
	switch low {
	case "/tmp", "/home", "/root", "/etc", "/usr", "/var", "/dev", "/dev/shm":
		return fmt.Errorf("remote_work_dir %q is not permitted", dir)
	}
	if low == "/content/drive" || strings.HasPrefix(low, "/content/drive/") ||
		low == "/mnt/g" || strings.HasPrefix(low, "/mnt/g/") ||
		strings.HasPrefix(low, "/home/") {
		return fmt.Errorf("remote_work_dir %q points to a forbidden mount", dir)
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

// ValidateVerifyRequest validates and normalizes POST /api/v1/verify inputs.
func ValidateVerifyRequest(req *VerifyRequestDTO) error {
	if req == nil {
		return errors.New("nil request")
	}
	if err := ValidateArtifactScope(req.Scope); err != nil {
		return err
	}
	if err := ValidateArtifactID(req.ID); err != nil {
		return err
	}
	verifier, err := normalizeVerifier(req.Verifier)
	if err != nil {
		return err
	}
	req.Verifier = verifier

	if req.ChallengePrimes != 0 && (req.ChallengePrimes < MinChallengePrimes || req.ChallengePrimes > MaxChallengePrimes) {
		return fmt.Errorf("challenge_primes must be in [%d, %d]", MinChallengePrimes, MaxChallengePrimes)
	}
	return validateVerifyMerkleOptions(req)
}

func normalizeVerifier(raw string) (string, error) {
	verifier := strings.ToLower(strings.TrimSpace(raw))
	if verifier == "" {
		return "fibtitan", nil
	}
	if verifier != "fibtitan" && verifier != "fibcalc" {
		return "", fmt.Errorf("unsupported verifier %q (allowed: fibtitan, fibcalc)", raw)
	}
	return verifier, nil
}

func validateVerifyMerkleOptions(req *VerifyRequestDTO) error {
	if req.MerkleRoot != "" && !IsValidHex64(req.MerkleRoot) {
		return errors.New("merkle_root must be 64 hex characters")
	}
	if req.MerkleChunk != "" {
		mc, err := ValidateMerkleChunk(req.MerkleChunk)
		if err != nil {
			return err
		}
		req.MerkleChunk = mc
	}
	if req.VerifyMerkleChunk == nil {
		return nil
	}
	if req.Verifier == "fibcalc" {
		return errors.New("verify_merkle_chunk is only supported by fibtitan verifier")
	}
	if req.MerkleChunk == "0" {
		return errors.New("verify_merkle_chunk cannot be combined with merkle_chunk=0")
	}
	return nil
}

// ValidateColabSessionUpRequest validates POST /api/v1/colab/sessions/up inputs.
func ValidateColabSessionUpRequest(req *ColabSessionUpRequestDTO) error {
	if req == nil {
		return errors.New("nil request")
	}
	if !req.ConfirmSpendCU {
		return errors.New("confirm_spend_cu=true is mandatory to allocate a Colab session")
	}
	tier, err := ValidateGPUTier(req.GPUTier)
	if err != nil {
		return err
	}
	req.GPUTier = tier
	if req.TTLSec <= 0 || req.TTLSec > MaxColabTTLSec {
		return fmt.Errorf("ttl_sec must be in (0, %d]", MaxColabTTLSec)
	}
	if req.MaxCU == 0 {
		req.MaxCU = DefaultColabMaxCU
	}
	if err := validateMaxCU(req.MaxCU); err != nil {
		return err
	}
	if err := validateBurnRate(tier, req.BurnRate, req.AllowUnmeasured); err != nil {
		return err
	}
	if req.Session != "" {
		if err := ValidateSessionName(req.Session); err != nil {
			return err
		}
	}
	if req.LeaseFile != "" {
		if err := ValidateStateFileID("lease_file", req.LeaseFile); err != nil {
			return err
		}
	}
	return nil
}

func validateMaxCU(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > MaxColabMaxCU {
		return fmt.Errorf("max_cu must be finite and in (0, %.0f]", MaxColabMaxCU)
	}
	return nil
}

func validateBurnRate(tier string, rate *float64, allowUnmeasured bool) error {
	if rate != nil {
		if math.IsNaN(*rate) || math.IsInf(*rate, 0) || *rate <= 0 {
			return errors.New("burn_rate must be finite and > 0")
		}
		return nil
	}
	if TierRequiresBurnRate(tier) && !allowUnmeasured {
		return fmt.Errorf("burn_rate is required for unmeasured tier %s", tier)
	}
	return nil
}

package domain

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"net"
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
		return "", fmt.Errorf("unsupported gpu_tier %q (allowed: none, T4, L4, G4, A100, H100)", raw)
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
	return canon != "L4" && canon != "A100"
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

// ValidateCreateJobRequest validates and normalizes a job creation request.
func ValidateCreateJobRequest(req *CreateJobRequestDTO) error {
	if req == nil {
		return errors.New("nil request")
	}
	if len(req.Targets) == 0 {
		return errors.New("targets must contain at least one target")
	}
	if err := validateJobGlobalOptions(req); err != nil {
		return err
	}
	if err := validateJobInputMode(req); err != nil {
		return err
	}
	for i := range req.Targets {
		if err := validateTargetSpec(&req.Targets[i], req.List != "" || req.Range != ""); err != nil {
			return fmt.Errorf("targets[%d] (%s): %w", i, req.Targets[i].TargetID, err)
		}
	}
	return nil
}

func validateJobGlobalOptions(req *CreateJobRequestDTO) error {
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

func validateTargetSpec(spec *TargetSpecDTO, isListOrRange bool) error {
	if !IsValidTargetID(spec.TargetID) {
		return fmt.Errorf("unknown target_id %q", spec.TargetID)
	}
	switch EngineForTargetID(spec.TargetID) {
	case EngineCPU:
		return validateCPUTargetSpec(spec)
	case EngineGPU:
		return validateGPUTargetSpec(spec)
	case EngineColab:
		return validateColabTargetSpec(spec, isListOrRange)
	default:
		return fmt.Errorf("unsupported target %q", spec.TargetID)
	}
}

func validateCPUTargetSpec(spec *TargetSpecDTO) error {
	if spec.CPUAlgo != "" {
		switch strings.ToLower(strings.TrimSpace(spec.CPUAlgo)) {
		case "fast", "matrix", "fft", "all", "gmp":
			spec.CPUAlgo = strings.ToLower(strings.TrimSpace(spec.CPUAlgo))
		default:
			return fmt.Errorf("invalid cpu_algo %q", spec.CPUAlgo)
		}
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
	if spec.CheckpointPolicy != "" {
		switch strings.ToLower(strings.TrimSpace(spec.CheckpointPolicy)) {
		case "auto", "half", "quarter", "all", "off":
			spec.CheckpointPolicy = strings.ToLower(strings.TrimSpace(spec.CheckpointPolicy))
		default:
			return fmt.Errorf("invalid checkpoint_policy %q", spec.CheckpointPolicy)
		}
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
	return nil
}

func validateColabTargetSpec(spec *TargetSpecDTO, isListOrRange bool) error {
	if isListOrRange {
		return errors.New("colab targets do not support list or range modes")
	}
	if !spec.ConfirmSpendCU {
		return errors.New("confirm_spend_cu=true is mandatory for Colab targets")
	}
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
	if spec.Session != "" {
		if err := ValidateSessionName(spec.Session); err != nil {
			return err
		}
	}
	if spec.CPUAlgo != "" {
		low := strings.ToLower(strings.TrimSpace(spec.CPUAlgo))
		if low != "fast" && low != "matrix" && low != "fft" && low != "all" {
			return fmt.Errorf("invalid colab cpu_algo %q (allowed: fast, matrix, fft, all)", spec.CPUAlgo)
		}
		spec.CPUAlgo = low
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

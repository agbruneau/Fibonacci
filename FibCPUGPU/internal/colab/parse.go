package colab

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Target and accelerator identifiers normalized across CLI and Colab runner layers.
const (
	TargetLocal  = "local"
	TargetColab  = "colab"
	TargetHybrid = "hybrid"

	AccelCPU  = "cpu"
	AccelT4   = "t4"
	AccelL4   = "l4"
	AccelA100 = "a100"
	AccelH100 = "h100"
	AccelG4   = "g4"
	AccelAuto = "auto"
	AccelNone = "none"

	highMemThresholdN  uint64 = 10_000_000_000
	autoGPUNThreshold  uint64 = 100_000_000
	autoA100NThreshold uint64 = 100_000_000_000
	autoStreamCountMin uint64 = 10_000_000
)

// RequiredADCScopes lists the four OAuth scopes mandated for headless `--auth=adc` Colab access.
var RequiredADCScopes = []string{
	"openid",
	"https://www.googleapis.com/auth/cloud-platform",
	"https://www.googleapis.com/auth/userinfo.email",
	"https://www.googleapis.com/auth/colaboratory",
}

// WhoamiInfo holds the parsed output of `colab --auth=adc whoami`.
type WhoamiInfo struct {
	AuthProvider  string
	Email         string
	Audience      string
	ExpiresIn     string
	Scopes        []string
	MissingScopes []string
}

// HasAllRequiredScopes reports whether all four RequiredADCScopes were granted.
func (w WhoamiInfo) HasAllRequiredScopes() bool {
	return len(w.MissingScopes) == 0 && w.AuthProvider == "adc"
}

// SessionInfo holds a parsed row from `colab sessions` or `colab status`.
type SessionInfo struct {
	Name        string `json:"name"`
	Endpoint    string `json:"endpoint"`
	Accelerator string `json:"accelerator"`
	Hardware    string `json:"hardware,omitempty"`
	Shape       string `json:"shape,omitempty"`
	Variant     string `json:"variant,omitempty"`
	Status      string `json:"status,omitempty"`
	Orphan      bool   `json:"orphan"`
}

// StopTarget returns the identifier to pass to `colab stop -s`: the backend endpoint
// for orphan `[?]` sessions, or the session name otherwise.
func (s SessionInfo) StopTarget() string {
	if s.Orphan || s.Name == "" || s.Name == "?" {
		return s.Endpoint
	}
	return s.Name
}

// UsageInfo holds account Compute Units metrics parsed from `colab --auth=adc usage`.
type UsageInfo struct {
	Balance           float64
	RatePerHour       float64
	ActiveAssignments int
}

// IsTPUAccelerator reports whether raw names a forbidden Colab TPU accelerator (NoColabTPU).
func IsTPUAccelerator(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "" {
		return false
	}
	return strings.HasPrefix(low, "tpu") ||
		strings.HasPrefix(low, "v5e") ||
		strings.HasPrefix(low, "v6e") ||
		strings.HasPrefix(low, "v2") ||
		strings.HasPrefix(low, "v3")
}

// NormalizeCLIAccelerator validates and normalizes an accelerator token to lowercase,
// rejecting TPUs with ErrTPUForbidden and unknown tokens with ErrInvalidCommand.
func NormalizeCLIAccelerator(raw string, allowAuto, allowNone bool) (string, error) {
	low := strings.ToLower(strings.TrimSpace(raw))
	if IsTPUAccelerator(low) {
		return "", fmt.Errorf("%w: %q", ErrTPUForbidden, raw)
	}
	switch low {
	case AccelCPU, AccelT4, AccelL4, AccelA100, AccelH100, AccelG4:
		return low, nil
	case AccelAuto:
		if allowAuto {
			return AccelAuto, nil
		}
	case AccelNone:
		if allowNone {
			return AccelNone, nil
		}
	}
	return "", fmt.Errorf("%w: unsupported accelerator %q", ErrInvalidCommand, raw)
}

// GPUFlagValue strictly converts lower-case GPU names to uppercase `colab new --gpu`
// tokens (T4|L4|A100|H100|G4) to prevent google-colab-cli's silent fallback to A100.
func GPUFlagValue(accel string) (string, error) {
	low := strings.ToLower(strings.TrimSpace(accel))
	if IsTPUAccelerator(low) {
		return "", fmt.Errorf("%w: %q", ErrTPUForbidden, accel)
	}
	switch low {
	case "", AccelCPU, AccelNone:
		return "", nil
	case AccelT4:
		return "T4", nil
	case AccelL4:
		return "L4", nil
	case AccelA100:
		return "A100", nil
	case AccelH100:
		return "H100", nil
	case AccelG4:
		return "G4", nil
	default:
		return "", fmt.Errorf("%w: unknown GPU accelerator %q (anti-A100 fallback guard)", ErrInvalidCommand, accel)
	}
}

// IsGPUAccelerator reports whether accel resolves to one of the five supported Colab GPUs.
func IsGPUAccelerator(accel string) bool {
	switch strings.ToLower(strings.TrimSpace(accel)) {
	case AccelT4, AccelL4, AccelA100, AccelH100, AccelG4:
		return true
	default:
		return false
	}
}

// ResolveAutoAccelerator resolves `--accelerator auto` conservatively before budget lookup (GM-COLAB-09).
func ResolveAutoAccelerator(cmdKind, engine string, maxN, streamCount uint64) string {
	if strings.EqualFold(strings.TrimSpace(engine), "cpu") {
		return AccelCPU
	}
	if strings.EqualFold(strings.TrimSpace(cmdKind), "stream") {
		if streamCount >= autoStreamCountMin {
			return AccelL4
		}
		return AccelCPU
	}
	if maxN < autoGPUNThreshold {
		return AccelCPU
	}
	if maxN <= autoA100NThreshold {
		return AccelL4
	}
	return AccelA100
}

// ResolveHighMemPolicy enforces the per-accelerator `--high-mem` contract (GM-COLAB-09):
//   - a100: always enabled automatically
//   - l4/g4/h100: never passed to colab new; emits warning if requested by user
//   - cpu/t4: required whenever N > 10B on calc/list/range/stride (never on stream)
func ResolveHighMemPolicy(accel, cmdKind string, maxN uint64, userHighMem bool) (effective bool, warning string, err error) {
	low := strings.ToLower(strings.TrimSpace(accel))
	switch low {
	case AccelA100:
		return true, "", nil
	case AccelL4, AccelG4, AccelH100:
		if userHighMem {
			return false, fmt.Sprintf("--high-mem is ignored on Colab %s (single machine shape)", strings.ToUpper(low)), nil
		}
		return false, "", nil
	case AccelCPU, AccelT4:
		if !strings.EqualFold(strings.TrimSpace(cmdKind), "stream") && maxN > highMemThresholdN && !userHighMem {
			return false, "", fmt.Errorf("%w: --high-mem is required for %s at N=%d > 10B on %s", ErrHighMemRequired, low, maxN, cmdKind)
		}
		return userHighMem, "", nil
	case "", AccelNone:
		return false, "", nil
	default:
		return false, "", fmt.Errorf("%w: unsupported accelerator %q for high-mem policy", ErrInvalidCommand, accel)
	}
}

// ParseVersion parses the CLI version string from `colab version`.
func ParseVersion(output string) (string, error) {
	norm := normalizeLF(output)
	for line := range strings.SplitSeq(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isColabChatterLine(trimmed) {
			continue
		}
		if val, ok := strings.CutPrefix(trimmed, "Version:"); ok {
			ver := strings.TrimSpace(val)
			if ver != "" {
				return ver, nil
			}
		}
	}
	return "", fmt.Errorf("%w: missing version in colab version output", ErrParse)
}

// ParseWhoami parses `colab --auth=adc whoami` output and computes MissingScopes.
func ParseWhoami(output string) (WhoamiInfo, error) {
	norm := normalizeLF(output)
	var info WhoamiInfo
	inScopes := false
	seenProvider := false

	for line := range strings.SplitSeq(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isColabChatterLine(trimmed) {
			continue
		}
		applyWhoamiLine(&info, &inScopes, &seenProvider, trimmed)
	}

	if !seenProvider {
		return WhoamiInfo{}, fmt.Errorf("%w: missing Auth provider in whoami output", ErrParse)
	}

	for _, req := range RequiredADCScopes {
		if !slices.Contains(info.Scopes, req) {
			info.MissingScopes = append(info.MissingScopes, req)
		}
	}
	return info, nil
}

func applyWhoamiLine(info *WhoamiInfo, inScopes, seenProvider *bool, trimmed string) {
	if *inScopes && strings.HasPrefix(trimmed, "- ") {
		if scope := strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")); scope != "" {
			info.Scopes = append(info.Scopes, scope)
		}
		return
	}
	*inScopes = false

	switch {
	case strings.HasPrefix(trimmed, "Auth provider:"):
		info.AuthProvider = strings.TrimSpace(strings.TrimPrefix(trimmed, "Auth provider:"))
		*seenProvider = true
	case strings.HasPrefix(trimmed, "Email:"):
		info.Email = strings.TrimSpace(strings.TrimPrefix(trimmed, "Email:"))
	case strings.HasPrefix(trimmed, "Audience:"):
		info.Audience = strings.TrimSpace(strings.TrimPrefix(trimmed, "Audience:"))
	case strings.HasPrefix(trimmed, "Expires in:"):
		info.ExpiresIn = strings.TrimSpace(strings.TrimPrefix(trimmed, "Expires in:"))
	case trimmed == "Scopes:":
		*inScopes = true
	case strings.HasPrefix(trimmed, "Scopes:"):
		val := strings.TrimSpace(strings.TrimPrefix(trimmed, "Scopes:"))
		if val != "" && val != "<none>" {
			info.Scopes = append(info.Scopes, strings.Fields(val)...)
		}
	}
}

// ParseSessions parses server-side assignments emitted by `colab --auth=adc sessions`.
func ParseSessions(output string) ([]SessionInfo, error) {
	return parseSessionLines(output)
}

// ParseStatus parses locally tracked sessions emitted by `colab --auth=adc status`.
func ParseStatus(output string) ([]SessionInfo, error) {
	return parseSessionLines(output)
}

func parseSessionLines(output string) ([]SessionInfo, error) {
	norm := normalizeLF(output)
	sessions := []SessionInfo{}

	for line := range strings.SplitSeq(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isColabChatterLine(trimmed) || isLastExecutionLine(trimmed) {
			continue
		}
		info, err := parseSingleSessionLine(trimmed)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, info)
	}
	return sessions, nil
}

func parseSingleSessionLine(line string) (SessionInfo, error) {
	if !strings.HasPrefix(line, "[") {
		return SessionInfo{}, fmt.Errorf("%w: unexpected session line %q", ErrParse, line)
	}
	closeIdx := strings.IndexByte(line, ']')
	if closeIdx <= 1 {
		return SessionInfo{}, fmt.Errorf("%w: invalid session header in %q", ErrParse, line)
	}
	name := strings.TrimSpace(line[1:closeIdx])
	rest := strings.TrimSpace(line[closeIdx+1:])
	parts := strings.Split(rest, " | ")
	if len(parts) == 0 {
		return SessionInfo{}, fmt.Errorf("%w: missing endpoint in %q", ErrParse, line)
	}
	endpoint := strings.TrimSpace(parts[0])
	if endpoint == "" {
		return SessionInfo{}, fmt.Errorf("%w: empty endpoint in %q", ErrParse, line)
	}

	info := SessionInfo{
		Name:        name,
		Endpoint:    endpoint,
		Accelerator: AccelCPU,
		Orphan:      name == "?",
	}
	for _, field := range parts[1:] {
		k, v, ok := strings.Cut(field, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "Hardware":
			info.Hardware = val
			info.Accelerator = normalizeParsedAccelerator(val)
		case "Shape":
			info.Shape = val
		case "Variant":
			info.Variant = val
		case "Status":
			info.Status = val
		}
	}
	if info.Orphan {
		info.Name = endpoint
	}
	return info, nil
}

// MergeSessionsAndStatus combines authoritative server assignments from `colab sessions`
// with local status metadata from `colab status`.
func MergeSessionsAndStatus(sessions, statuses []SessionInfo) []SessionInfo {
	byEndpoint := make(map[string]SessionInfo, len(statuses))
	for i := range statuses {
		if statuses[i].Endpoint != "" {
			byEndpoint[statuses[i].Endpoint] = statuses[i]
		}
	}
	merged := make([]SessionInfo, len(sessions))
	for i := range sessions {
		s := sessions[i]
		if st, ok := byEndpoint[s.Endpoint]; ok {
			if st.Status != "" {
				s.Status = st.Status
			}
			if s.Orphan && !st.Orphan && st.Name != "" && st.Name != "?" {
				s.Name = st.Name
				s.Orphan = false
			}
		}
		merged[i] = s
	}
	return merged
}

// ParseUsage parses CU balance, hourly rate, and active assignments from `colab --auth=adc usage`.
func ParseUsage(output string) (UsageInfo, error) {
	norm := normalizeLF(output)
	var usage UsageInfo
	var seenBalance, seenRate, seenCount bool

	for line := range strings.SplitSeq(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isColabChatterLine(trimmed) {
			continue
		}
		if err := applyUsageLine(&usage, &seenBalance, &seenRate, &seenCount, trimmed); err != nil {
			return UsageInfo{}, err
		}
	}

	if !seenBalance || !seenRate || !seenCount {
		return UsageInfo{}, fmt.Errorf("%w: incomplete usage output", ErrParse)
	}
	return usage, nil
}

func applyUsageLine(usage *UsageInfo, seenBalance, seenRate, seenCount *bool, trimmed string) error {
	switch {
	case strings.HasPrefix(trimmed, "Current balance:"):
		raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "Current balance:"))
		raw = strings.TrimSuffix(raw, "compute units")
		raw = strings.TrimSuffix(raw, "compute unit")
		raw = strings.TrimSpace(raw)
		v, err := parseFiniteFloat(raw)
		if err != nil || v < 0 {
			return fmt.Errorf("%w: invalid CU balance %q", ErrParse, raw)
		}
		usage.Balance = v
		*seenBalance = true
	case strings.HasPrefix(trimmed, "Usage rate:"):
		raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "Usage rate:"))
		raw = strings.TrimSpace(strings.TrimSuffix(raw, "/hr"))
		v, err := parseFiniteFloat(raw)
		if err != nil || v < 0 {
			return fmt.Errorf("%w: invalid CU usage rate %q", ErrParse, raw)
		}
		usage.RatePerHour = v
		*seenRate = true
	case strings.HasPrefix(trimmed, "Active assignments:"):
		raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "Active assignments:"))
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return fmt.Errorf("%w: invalid active assignments %q", ErrParse, raw)
		}
		usage.ActiveAssignments = n
		*seenCount = true
	}
	return nil
}

// ComputeCUDelta calculates non-negative Compute Units consumed between before and after snapshots.
func ComputeCUDelta(before, after float64) float64 {
	if math.IsNaN(before) || math.IsNaN(after) || math.IsInf(before, 0) || math.IsInf(after, 0) {
		return 0
	}
	delta := before - after
	if delta <= 0 {
		return 0
	}
	return delta
}

func normalizeLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func normalizeParsedAccelerator(hw string) string {
	switch strings.ToUpper(strings.TrimSpace(hw)) {
	case "", "CPU", "NONE":
		return AccelCPU
	default:
		return strings.ToLower(strings.TrimSpace(hw))
	}
}

func isColabChatterLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "[colab] ") || trimmed == "[colab]"
}

func isLastExecutionLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "Last Execution:")
}

func parseFiniteFloat(raw string) (float64, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("non-finite float %q", raw)
	}
	return v, nil
}

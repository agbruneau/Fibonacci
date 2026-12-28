package colabcli

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	sessionLineRe = regexp.MustCompile(`^\[([^\]]+)\]\s+(\S+)\s+\|\s+Hardware:\s*([^|]+?)\s+\|\s+Shape:\s*([^|]+?)\s+\|\s+Variant:\s*([^|]+?)(?:\s+\|\s+Status:\s*(.+))?$`)
	endpointRe    = regexp.MustCompile(`\b(?:m|gpu|tpu)-[a-z0-9-]{6,}\b`)
	urlRe         = regexp.MustCompile(`https://\S+`)
	floatTokenRe  = regexp.MustCompile(`(\d+(?:\.\d+)?)`)
	intTokenRe    = regexp.MustCompile(`(\d+)`)
	httpStatusRe  = regexp.MustCompile(`(?:^|[^a-z0-9_.:/-])(400|401|403|404|412|429|502|503|504)(?:$|[^0-9])`)
)

// StripColabBanners removes `[colab] ...` status and auto_update notice lines from stdout.
func StripColabBanners(raw string) string {
	var kept []string
	for line := range strings.SplitSeq(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[colab]") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// ExtractSentinelPayload extracts the JSON payload framed between
// AgentSentinelBegin and AgentSentinelEnd, ignoring surrounding [colab] banners.
func ExtractSentinelPayload(raw string) ([]byte, bool) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	startIdx := strings.Index(norm, AgentSentinelBegin)
	if startIdx < 0 {
		return nil, false
	}
	afterBegin := norm[startIdx+len(AgentSentinelBegin):]
	endIdx := strings.Index(afterBegin, AgentSentinelEnd)
	if endIdx < 0 {
		return nil, false
	}
	payload := strings.TrimSpace(afterBegin[:endIdx])
	if payload == "" {
		return nil, false
	}
	return []byte(payload), true
}

// ParseAgentResponse decodes a sentinel-framed JSON response emitted by remote_agent.py.
func ParseAgentResponse(rawStdout string) (*AgentResponse, error) {
	payload, ok := ExtractSentinelPayload(rawStdout)
	if !ok {
		return nil, fmt.Errorf("%w: missing remote agent sentinel in output", ErrTransport)
	}
	var wire struct {
		RC       int             `json:"rc"`
		Stdout   string          `json:"stdout,omitempty"`
		Stderr   string          `json:"stderr,omitempty"`
		Error    string          `json:"error,omitempty"`
		Data     json.RawMessage `json:"data,omitempty"`
		Residual uint64          `json:"residual_bytes,omitempty"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return nil, fmt.Errorf("%w: parse remote agent JSON: %w", ErrTransport, err)
	}
	return &AgentResponse{
		RC:       wire.RC,
		Stdout:   wire.Stdout,
		Stderr:   wire.Stderr,
		Error:    wire.Error,
		DataJSON: wire.Data,
		Residual: wire.Residual,
	}, nil
}

// ParseVersionOutput extracts the semantic version from `colab version`.
func ParseVersionOutput(raw string) string {
	clean := StripColabBanners(raw)
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(strings.ToLower(trimmed), "version:"); ok {
			return strings.TrimSpace(rest)
		}
		return trimmed
	}
	return ""
}

// ParseWhoAmIOutput parses `colab --auth=<mode> whoami`.
func ParseWhoAmIOutput(raw string) *WhoAmIResult {
	res := &WhoAmIResult{RawOutput: raw}
	clean := StripColabBanners(raw)
	inScopes := false
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		low := strings.ToLower(trimmed)
		switch {
		case strings.HasPrefix(low, "auth provider:"):
			res.AuthProvider = strings.TrimSpace(trimmed[len("auth provider:"):])
			inScopes = false
		case strings.HasPrefix(low, "email:"):
			res.Email = strings.TrimSpace(trimmed[len("email:"):])
			inScopes = false
		case strings.HasPrefix(low, "expires in:"):
			res.ExpiresIn = strings.TrimSpace(trimmed[len("expires in:"):])
			inScopes = false
		case strings.HasPrefix(low, "scopes:"):
			inScopes = true
			rest := strings.TrimSpace(trimmed[len("scopes:"):])
			if rest != "" {
				res.Scopes = append(res.Scopes, splitScopes(rest)...)
			}
		case inScopes:
			s := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if s != "" {
				res.Scopes = append(res.Scopes, splitScopes(s)...)
			}
		default:
			if strings.HasPrefix(trimmed, "https://www.googleapis.com/auth/") || trimmed == "openid" || trimmed == "email" {
				res.Scopes = append(res.Scopes, trimmed)
			}
		}
	}
	return res
}

func splitScopes(raw string) []string {
	cleaned := strings.ReplaceAll(raw, ",", " ")
	var out []string
	for tok := range strings.FieldsSeq(cleaned) {
		t := strings.Trim(tok, "[]'\"")
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ParseUsageOutput parses `colab --auth=<mode> usage` (0 CU read-only).
func ParseUsageOutput(raw string) *UsageResult {
	res := &UsageResult{RawOutput: raw}
	clean := StripColabBanners(raw)
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		low := strings.ToLower(trimmed)
		switch {
		case strings.HasPrefix(low, "current balance:"):
			if m := floatTokenRe.FindStringSubmatch(trimmed[len("current balance:"):]); m != nil {
				res.BalanceCU, _ = strconv.ParseFloat(m[1], 64)
			}
		case strings.HasPrefix(low, "usage rate:"):
			if m := floatTokenRe.FindStringSubmatch(trimmed[len("usage rate:"):]); m != nil {
				res.UsageRateCUHour, _ = strconv.ParseFloat(m[1], 64)
			}
		case strings.HasPrefix(low, "active assignments:"):
			if m := intTokenRe.FindStringSubmatch(trimmed[len("active assignments:"):]); m != nil {
				res.ActiveAssignments, _ = strconv.Atoi(m[1])
			}
		}
	}
	return res
}

// ParseSessionsOutput parses `colab sessions` or `colab status` output lines.
func ParseSessionsOutput(raw string) []SessionInfo {
	clean := StripColabBanners(raw)
	var out []SessionInfo
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		m := sessionLineRe.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		out = append(out, SessionInfo{
			Name:     strings.TrimSpace(m[1]),
			Endpoint: strings.TrimSpace(m[2]),
			Hardware: strings.TrimSpace(m[3]),
			Shape:    strings.TrimSpace(m[4]),
			Variant:  strings.TrimSpace(m[5]),
			Status:   strings.TrimSpace(m[6]),
		})
	}
	return out
}

// ParseURLOutput extracts the browser URL printed by `colab url`.
func ParseURLOutput(raw string) (string, error) {
	clean := StripColabBanners(raw)
	if m := urlRe.FindString(clean); m != "" {
		return m, nil
	}
	return "", fmt.Errorf("%w: no Colab URL found in output", ErrTransport)
}

// ParseEndpointFromOutput extracts a server endpoint token if present in `colab new` output.
func ParseEndpointFromOutput(raw string) string {
	if sessions := ParseSessionsOutput(raw); len(sessions) > 0 && sessions[0].Endpoint != "" {
		return sessions[0].Endpoint
	}
	if m := endpointRe.FindString(raw); m != "" {
		return m
	}
	return ""
}

var cliErrorMatchers = []struct {
	sentinel error
	statuses []string
	tokens   []string
}{
	{
		ErrAuthRequired,
		[]string{"401", "403"},
		[]string{"unauthorized", "credentials", "application default", "reauth"},
	},
	{
		ErrRateLimited,
		[]string{"429"},
		[]string{"too many ssh"},
	},
	{
		ErrSessionNotFound,
		[]string{"404"},
		[]string{"not found", "no active session"},
	},
	{
		ErrQuotaUnavailable,
		[]string{"400", "412", "502", "503", "504"},
		[]string{
			"rejected accelerator", "allocation refused", "precondition failed",
			"allocation request", "read timed out", "remotedisconnected", "connection aborted",
			"capacity", "quota",
		},
	},
	{
		ErrSSHUnavailable,
		nil,
		[]string{
			"no ssh key",
			"ssh executable not found",
			"permission denied (publickey)",
			"host key verification failed",
			"remote host identification has changed",
			"could not resolve hostname",
			"connection refused",
			"connection timed out",
			"no route to host",
			"bad permissions",
			"unprotected private key file",
		},
	},
}

// ClassifyCLIError maps google-colab-cli output and exit code to a typed sentinel.
// Python/Rich traceback frames are stripped before classification so source line
// numbers (e.g. `:404`, `│ 503 │`) never false-match HTTP status codes.
func ClassifyCLIError(rc int, stdout, stderr string) error {
	cleanOut := stripTracebackFrames(stdout)
	cleanErr := stripTracebackFrames(stderr)
	combined := strings.ToLower(cleanOut + "\n" + cleanErr)
	statuses := extractHTTPStatusCodes(combined)

	for _, m := range cliErrorMatchers {
		for _, code := range m.statuses {
			if statuses[code] {
				return fmt.Errorf("%w (rc=%d): %s", m.sentinel, rc, compactErrText(stderr, stdout))
			}
		}
		for _, tok := range m.tokens {
			if strings.Contains(combined, tok) {
				return fmt.Errorf("%w (rc=%d): %s", m.sentinel, rc, compactErrText(stderr, stdout))
			}
		}
	}
	return fmt.Errorf("%w (rc=%d): %s", ErrTransport, rc, compactErrText(stderr, stdout))
}

func extractHTTPStatusCodes(text string) map[string]bool {
	matches := httpStatusRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make(map[string]bool, len(matches))
	for _, m := range matches {
		if len(m) >= 2 {
			out[m[1]] = true
		}
	}
	return out
}

func stripTracebackFrames(raw string) string {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	if stripped, ok := stripRichTracebackBox(norm); ok {
		return stripped
	}
	if !strings.Contains(norm, "Traceback (most recent call last):") {
		return strings.TrimSpace(norm)
	}
	return stripStdPythonTraceback(norm)
}

func stripRichTracebackBox(norm string) (string, bool) {
	start := strings.Index(norm, "╭")
	if start < 0 {
		return "", false
	}
	end := strings.LastIndex(norm, "╯")
	if end <= start {
		return "", false
	}
	before := strings.TrimSpace(norm[:start])
	after := strings.TrimSpace(norm[end+len("╯"):])
	if before != "" && after != "" {
		return before + "\n" + after, true
	}
	if after != "" {
		return after, true
	}
	if before != "" {
		return before, true
	}
	return "", false
}

func stripStdPythonTraceback(norm string) string {
	var kept []string
	inTraceback := false
	for line := range strings.SplitSeq(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "Traceback (most recent call last):" {
			inTraceback = true
			continue
		}
		if inTraceback && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t") || trimmed == "") {
			continue
		}
		inTraceback = false
		if trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	if len(kept) == 0 {
		return strings.TrimSpace(norm)
	}
	return strings.Join(kept, "\n")
}

func compactErrText(stderr, stdout string) string {
	s := strings.TrimSpace(stderr)
	if s == "" {
		s = strings.TrimSpace(stdout)
	}
	if cleaned := strings.TrimSpace(stripTracebackFrames(s)); cleaned != "" {
		s = cleaned
	}
	runes := []rune(s)
	if len(runes) > 400 {
		s = string(runes[:180]) + "..." + string(runes[len(runes)-220:])
	}
	if s == "" {
		return "no error output"
	}
	return s
}

// ToWSLPath converts a Windows drive path (e.g. C:\Github\Fib\a) into its WSL2
// mount equivalent (/mnt/c/Github/Fib/a). POSIX paths are returned unchanged.
func ToWSLPath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", errors.New("colabcli: empty path")
	}
	if strings.HasPrefix(trimmed, "/") {
		return trimmed, nil
	}
	slash := strings.ReplaceAll(trimmed, "\\", "/")
	if len(slash) >= 2 && slash[1] == ':' {
		drive := strings.ToLower(slash[:1])
		if drive[0] < 'a' || drive[0] > 'z' {
			return "", fmt.Errorf("colabcli: invalid drive letter in %q", p)
		}
		rest := strings.TrimPrefix(slash[2:], "/")
		if rest == "" {
			return "/mnt/" + drive, nil
		}
		return "/mnt/" + drive + "/" + rest, nil
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	slash = strings.ReplaceAll(abs, "\\", "/")
	if strings.HasPrefix(slash, "/") {
		return slash, nil
	}
	if len(slash) >= 2 && slash[1] == ':' {
		drive := strings.ToLower(slash[:1])
		rest := strings.TrimPrefix(slash[2:], "/")
		return "/mnt/" + drive + "/" + rest, nil
	}
	return slash, nil
}

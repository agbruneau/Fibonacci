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
	sessionHeaderRe = regexp.MustCompile(`^\[([^\]]+)\]\s+(\S+)\s+\|\s+(.+)$`)
	endpointRe      = regexp.MustCompile(`\b(?:m|gpu|tpu)-[a-z0-9-]{6,}\b`)
	urlRe           = regexp.MustCompile(`https://\S+`)
	floatTokenRe    = regexp.MustCompile(`((?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?)`)
	intTokenRe      = regexp.MustCompile(`((?:\d{1,3}(?:,\d{3})+|\d+))`)
	semverRe        = regexp.MustCompile(`\bv?(\d+)\.(\d+)\.(\d+)\b`)
	headerKeyLineRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 _-]{0,30}:\s*`)
	httpStatusRe    = regexp.MustCompile(
		`(?i)(?:\b(?:http(?:/[0-9.]+)?|status(?:[_\s]?code)?|error|code)[:=\s]+(400|401|403|404|412|429|502|503|504)\b|` +
			`\b(400|401|403|404|412|429|502|503|504)\s+(?:bad request|unauthorized|forbidden|not found|session|client error|precondition|too many|bad gateway|service|gateway|capacity|quota)\b)`,
	)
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

func sentinelMarkers(nonce string) (beginMark, endMark string) {
	if nonce != "" {
		return AgentSentinelBegin + ":" + nonce, AgentSentinelEnd + ":" + nonce
	}
	return AgentSentinelBegin, AgentSentinelEnd
}

// ExtractSentinelPayload extracts the JSON payload framed between dedicated
// AgentSentinelBegin and AgentSentinelEnd lines, ignoring surrounding banners.
func ExtractSentinelPayload(raw string) ([]byte, bool) {
	return ExtractSentinelPayloadWithNonce(raw, "")
}

// ExtractSentinelPayloadWithNonce extracts the JSON payload framed between
// dedicated sentinel lines (tagged with nonce when non-empty).
func ExtractSentinelPayloadWithNonce(raw, nonce string) ([]byte, bool) {
	beginMark, endMark := sentinelMarkers(nonce)
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	var payloadLines []string
	inBlock := false
	for line := range strings.SplitSeq(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inBlock {
			if trimmed == beginMark {
				inBlock = true
				payloadLines = payloadLines[:0]
			}
			continue
		}
		if trimmed == endMark {
			payload := strings.TrimSpace(strings.Join(payloadLines, "\n"))
			if payload == "" {
				return nil, false
			}
			return []byte(payload), true
		}
		payloadLines = append(payloadLines, line)
	}
	return nil, false
}

// ParseAgentResponse decodes a sentinel-framed JSON response emitted by remote_agent.py.
func ParseAgentResponse(rawStdout string) (*AgentResponse, error) {
	return ParseAgentResponseWithNonce(rawStdout, "")
}

// ParseAgentResponseWithNonce decodes a nonce-tagged sentinel-framed JSON
// response emitted by remote_agent.py.
func ParseAgentResponseWithNonce(rawStdout, nonce string) (*AgentResponse, error) {
	payload, ok := ExtractSentinelPayloadWithNonce(rawStdout, nonce)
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
		if m := semverRe.FindStringSubmatch(trimmed); len(m) == 4 {
			return m[1] + "." + m[2] + "." + m[3]
		}
		if rest, ok := strings.CutPrefix(strings.ToLower(trimmed), "version:"); ok {
			return strings.TrimSpace(rest)
		}
		return trimmed
	}
	return ""
}

func parseSemverTuple(raw string) (major, minor, patch int, ok bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) != 4 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(m[1])
	minV, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return maj, minV, pat, true
}

// CheckMinColabVersion verifies ver is a valid semantic version >= minVer.
func CheckMinColabVersion(ver, minVer string) error {
	maj, minV, pat, ok := parseSemverTuple(ver)
	if !ok {
		return fmt.Errorf("%w: unparseable version %q (require >= %s)", ErrColabVersionUnsupported, ver, minVer)
	}
	reqMaj, reqMin, reqPat, reqOK := parseSemverTuple(minVer)
	if !reqOK {
		return fmt.Errorf("%w: invalid minimum version %q", ErrColabVersionUnsupported, minVer)
	}
	if maj < reqMaj || (maj == reqMaj && minV < reqMin) || (maj == reqMaj && minV == reqMin && pat < reqPat) {
		return fmt.Errorf("%w: got %s, require >= %s", ErrColabVersionUnsupported, ver, minVer)
	}
	return nil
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
		inScopes = parseWhoAmILine(res, trimmed, inScopes)
	}
	return res
}

func parseWhoAmILine(res *WhoAmIResult, trimmed string, inScopes bool) bool {
	low := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(low, "auth provider:"):
		res.AuthProvider = strings.TrimSpace(trimmed[len("auth provider:"):])
		return false
	case strings.HasPrefix(low, "email:"):
		res.Email = strings.TrimSpace(trimmed[len("email:"):])
		return false
	case strings.HasPrefix(low, "expires in:"):
		res.ExpiresIn = strings.TrimSpace(trimmed[len("expires in:"):])
		return false
	case strings.HasPrefix(low, "scopes:"):
		rest := strings.TrimSpace(trimmed[len("scopes:"):])
		if rest != "" {
			res.Scopes = append(res.Scopes, splitScopes(rest)...)
		}
		return true
	case inScopes:
		if isNewHeaderField(trimmed) {
			return false
		}
		s := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
		if s != "" {
			res.Scopes = append(res.Scopes, splitScopes(s)...)
		}
		return true
	default:
		if strings.HasPrefix(trimmed, "https://www.googleapis.com/auth/") || trimmed == "openid" || trimmed == "email" {
			res.Scopes = append(res.Scopes, trimmed)
		}
		return false
	}
}

func isNewHeaderField(trimmed string) bool {
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		return false
	}
	return headerKeyLineRe.MatchString(trimmed)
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
				res.BalanceCU, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
			}
		case strings.HasPrefix(low, "usage rate:"):
			if m := floatTokenRe.FindStringSubmatch(trimmed[len("usage rate:"):]); m != nil {
				res.UsageRateCUHour, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
			}
		case strings.HasPrefix(low, "active assignments:"):
			if m := intTokenRe.FindStringSubmatch(trimmed[len("active assignments:"):]); m != nil {
				res.ActiveAssignments, _ = strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
			}
		}
	}
	return res
}

// ParseSessionsOutput parses `colab sessions` or `colab status` output lines,
// tolerating additional future `| Key: Value` columns.
func ParseSessionsOutput(raw string) []SessionInfo {
	clean := StripColabBanners(raw)
	var out []SessionInfo
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if info, ok := parseSessionLine(trimmed); ok {
			out = append(out, info)
		}
	}
	return out
}

func parseSessionLine(trimmed string) (SessionInfo, bool) {
	m := sessionHeaderRe.FindStringSubmatch(trimmed)
	if m == nil {
		return SessionInfo{}, false
	}
	info := SessionInfo{
		Name:     strings.TrimSpace(m[1]),
		Endpoint: strings.TrimSpace(m[2]),
	}
	for part := range strings.SplitSeq(m[3], "|") {
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		val := strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "hardware":
			info.Hardware = val
		case "shape":
			info.Shape = val
		case "variant":
			info.Variant = val
		case "status":
			info.Status = val
		}
	}
	if info.Hardware == "" && info.Shape == "" && info.Variant == "" {
		return SessionInfo{}, false
	}
	return info, true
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
		[]string{"session not found", "no active session", "session does not exist", "endpoint not found", "404 not found", "404 session"},
	},
	{
		ErrQuotaUnavailable,
		[]string{"400", "412", "502", "503", "504"},
		[]string{
			"rejected accelerator", "allocation refused", "precondition failed",
			"allocation request", "read timed out", "remotedisconnected", "connection aborted",
			"capacity unavailable", "quota exceeded", "insufficient quota", "out of quota",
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

// ClassifyCLIError maps google-colab-cli / OpenSSH output and exit code to a typed sentinel.
// Python/Rich traceback frames are stripped before classification so source line
// numbers (e.g. `:404`, `│ 503 │`) never false-match HTTP status codes, and
// generic phrases like "command not found" never false-match ErrSessionNotFound.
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
		for _, group := range m[1:] {
			if group != "" {
				out[group] = true
			}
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
	if !strings.Contains(norm, "╭") {
		return "", false
	}
	var kept []string
	rest := norm
	strippedAny := false
	for {
		start := strings.Index(rest, "╭")
		if start < 0 {
			if tail := strings.TrimSpace(rest); tail != "" {
				kept = append(kept, tail)
			}
			break
		}
		afterStart := rest[start+len("╭"):]
		endRel := strings.Index(afterStart, "╯")
		if endRel < 0 {
			if tail := strings.TrimSpace(rest); tail != "" {
				kept = append(kept, tail)
			}
			break
		}
		if before := strings.TrimSpace(rest[:start]); before != "" {
			kept = append(kept, before)
		}
		rest = afterStart[endRel+len("╯"):]
		strippedAny = true
	}
	if !strippedAny {
		return "", false
	}
	return strings.Join(kept, "\n"), true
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
// UNC paths (\\server\share) and control characters are rejected.
func ToWSLPath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", errors.New("colabcli: empty path")
	}
	if hasControlChar(trimmed) {
		return "", fmt.Errorf("colabcli: control character in path %q", p)
	}
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") {
		return "", fmt.Errorf("colabcli: UNC paths are not supported in WSL2: %q", p)
	}
	if strings.HasPrefix(trimmed, "/") {
		return trimmed, nil
	}
	slash := strings.ReplaceAll(trimmed, "\\", "/")
	if len(slash) >= 2 && slash[1] == ':' {
		return windowsDriveToWSL(p, trimmed, slash)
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
		return windowsDriveToWSL(p, abs, slash)
	}
	return slash, nil
}

func windowsDriveToWSL(orig, trimmed, slash string) (string, error) {
	drive := strings.ToLower(slash[:1])
	if drive[0] < 'a' || drive[0] > 'z' {
		return "", fmt.Errorf("colabcli: invalid drive letter in %q", orig)
	}
	// Drive-relative path (e.g. C:foo.txt) must be resolved to absolute first.
	if len(slash) > 2 && slash[2] != '/' {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return "", err
		}
		slash = strings.ReplaceAll(abs, "\\", "/")
	}
	rest := strings.TrimPrefix(slash[2:], "/")
	if rest == "" {
		return "/mnt/" + drive, nil
	}
	return "/mnt/" + drive + "/" + rest, nil
}

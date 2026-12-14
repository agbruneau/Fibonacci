package colab

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Sentinel errors returned by internal/colab and mapped to CLI exit codes by internal/cli.
var (
	ErrInfra           = errors.New("colab infrastructure error")
	ErrTimeout         = errors.New("colab operation timed out")
	ErrCanceled        = errors.New("colab operation canceled")
	ErrAuth            = errors.New("colab authentication error")
	ErrNotFound        = errors.New("colab session or resource not found")
	ErrRateLimit       = errors.New("colab rate or session limit reached")
	ErrSSH             = errors.New("colab ssh transport error")
	ErrInvalidCommand  = errors.New("invalid colab command configuration")
	ErrParse           = errors.New("failed to parse colab output")
	ErrBudgetPreflight = errors.New("colab CU budget preflight rejected")
	ErrBudgetWallClock = errors.New("colab CU wall-clock budget exceeded")
	ErrHighMemRequired = errors.New("colab --high-mem required for N > 10B on cpu/t4")
	ErrTPUForbidden    = errors.New("colab TPU accelerators are forbidden")
)

// CommandError describes a classified failure from google-colab-cli or SSH execution.
type CommandError struct {
	Action          string
	ExitCode        int
	HTTPStatus      int
	Kind            error
	SessionNotFound bool
	Message         string
	Err             error
}

// Error returns a concise single-line description of the failure.
func (e *CommandError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Kind != nil {
		return e.Kind.Error()
	}
	return ErrInfra.Error()
}

// Unwrap exposes the underlying error cause for errors.Is and errors.As.
func (e *CommandError) Unwrap() error {
	if e == nil {
		return nil
	}
	if e.Err != nil {
		return e.Err
	}
	return e.Kind
}

// Is reports whether target matches the classified sentinel kind or ErrInfra for infrastructure errors.
func (e *CommandError) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	if target == e.Kind {
		return true
	}
	if target == ErrInfra {
		switch e.Kind {
		case ErrInfra, ErrAuth, ErrNotFound, ErrRateLimit, ErrSSH:
			return true
		}
	}
	return false
}

// IsSessionNotFound reports whether err represents a missing Colab session message.
func IsSessionNotFound(err error) bool {
	var ce *CommandError
	return errors.As(err, &ce) && ce.SessionNotFound
}

// IsHTTP503 reports whether err represents an HTTP 503 backend/concurrency rejection.
func IsHTTP503(err error) bool {
	var ce *CommandError
	if errors.As(err, &ce) && ce.HTTPStatus == 503 {
		return true
	}
	return false
}

// IsRateLimit reports whether err indicates a rate limit or concurrency ceiling (412/429/503).
func IsRateLimit(err error) bool {
	return errors.Is(err, ErrRateLimit)
}

var httpStatusRe = regexp.MustCompile(`(?i)\bhttp(?:\s+status)?\s*:?\s*(400|401|403|404|412|429|502|503|504)\b`)

// ClassifyCommandError inspects execution outcome, HTTP/SSH diagnostics, and exit code
// to produce a typed sentinel-compatible error.
func ClassifyCommandError(action string, res RunResult, execErr error) error {
	if execErr != nil {
		if errors.Is(execErr, context.DeadlineExceeded) {
			return &CommandError{
				Action:   action,
				ExitCode: res.ExitCode,
				Kind:     ErrTimeout,
				Message:  fmt.Sprintf("colab %s timed out", action),
				Err:      execErr,
			}
		}
		if errors.Is(execErr, context.Canceled) {
			return &CommandError{
				Action:   action,
				ExitCode: res.ExitCode,
				Kind:     ErrCanceled,
				Message:  fmt.Sprintf("colab %s canceled", action),
				Err:      execErr,
			}
		}
	}

	combined := combineStreams(res.Stderr, res.Stdout)
	lower := strings.ToLower(combined)

	// EXT-02.4: colab sessions/status exit 0 when local store is empty and ADC is missing,
	// while printing the gcloud ADC remediation message to stderr.
	if strings.Contains(lower, "no valid default credentials found") {
		return &CommandError{
			Action:   action,
			ExitCode: res.ExitCode,
			Kind:     ErrAuth,
			Message:  fmt.Sprintf("colab %s: missing valid ADC credentials", action),
			Err:      execErr,
		}
	}

	if execErr == nil && res.ExitCode == 0 {
		return classifyExitZeroStderrAuth(action, res)
	}

	if isSessionNotFoundText(lower) {
		return &CommandError{
			Action:          action,
			ExitCode:        res.ExitCode,
			Kind:            ErrNotFound,
			SessionNotFound: true,
			Message:         fmt.Sprintf("colab %s: %s", action, firstNonEmptyLine(combined, "session not found")),
			Err:             execErr,
		}
	}

	if status, ok, kind := classifyHTTPStatus(lower); ok {
		return &CommandError{
			Action:     action,
			ExitCode:   res.ExitCode,
			HTTPStatus: status,
			Kind:       kind,
			Message:    fmt.Sprintf("colab %s failed (HTTP %d): %s", action, status, firstNonEmptyLine(combined, kind.Error())),
			Err:        execErr,
		}
	}

	if isSSHTransportFailure(action, res.ExitCode, lower) {
		return &CommandError{
			Action:   action,
			ExitCode: res.ExitCode,
			Kind:     ErrSSH,
			Message:  fmt.Sprintf("colab %s ssh failure (exit %d): %s", action, res.ExitCode, firstNonEmptyLine(combined, ErrSSH.Error())),
			Err:      execErr,
		}
	}

	if isAuthFailureText(lower) {
		return &CommandError{
			Action:   action,
			ExitCode: res.ExitCode,
			Kind:     ErrAuth,
			Message:  fmt.Sprintf("colab %s auth failure: %s", action, firstNonEmptyLine(combined, ErrAuth.Error())),
			Err:      execErr,
		}
	}

	detail := firstNonEmptyLine(combined, "")
	if detail == "" && execErr != nil {
		detail = execErr.Error()
	}
	if detail == "" {
		detail = fmt.Sprintf("exit code %d", res.ExitCode)
	}
	return &CommandError{
		Action:   action,
		ExitCode: res.ExitCode,
		Kind:     ErrInfra,
		Message:  fmt.Sprintf("colab %s failed: %s", action, detail),
		Err:      execErr,
	}
}

// classifyExitZeroStderrAuth detects auth and HTTP 401/403 failures printed to stderr when
// google-colab-cli exits 0 on an empty local store (EXT-02.4).
func classifyExitZeroStderrAuth(action string, res RunResult) error {
	lowerStderr := strings.ToLower(strings.TrimSpace(res.Stderr))
	if lowerStderr == "" {
		return nil
	}
	if status, ok, kind := classifyHTTPStatus(lowerStderr); ok && kind == ErrAuth {
		return &CommandError{
			Action:     action,
			ExitCode:   res.ExitCode,
			HTTPStatus: status,
			Kind:       ErrAuth,
			Message:    fmt.Sprintf("colab %s failed (HTTP %d): %s", action, status, firstNonEmptyLine(res.Stderr, ErrAuth.Error())),
		}
	}
	if isAuthFailureText(lowerStderr) {
		return &CommandError{
			Action:   action,
			ExitCode: res.ExitCode,
			Kind:     ErrAuth,
			Message:  fmt.Sprintf("colab %s auth failure: %s", action, firstNonEmptyLine(res.Stderr, ErrAuth.Error())),
		}
	}
	return nil
}

func combineStreams(stderr, stdout string) string {
	sErr := strings.TrimSpace(stderr)
	sOut := strings.TrimSpace(stdout)
	switch {
	case sErr != "" && sOut != "":
		return sErr + "\n" + sOut
	case sErr != "":
		return sErr
	default:
		return sOut
	}
}

func isSessionNotFoundText(lower string) bool {
	if !strings.Contains(lower, "not found") {
		return false
	}
	return strings.Contains(lower, "session '") ||
		strings.Contains(lower, `session "`) ||
		strings.Contains(lower, "session not found")
}

func classifyHTTPStatus(lower string) (status int, ok bool, kind error) {
	if m := httpStatusRe.FindStringSubmatch(lower); len(m) == 2 {
		parsed, err := strconv.Atoi(m[1])
		if err == nil {
			return parsed, true, kindForHTTPStatus(parsed)
		}
	}
	switch {
	case strings.Contains(lower, "toomanyassignmentserror") || strings.Contains(lower, "precondition failed"):
		return 412, true, ErrRateLimit
	case strings.Contains(lower, "already-active-session") || strings.Contains(lower, "ssh session limit reached"):
		return 429, true, ErrRateLimit
	case strings.Contains(lower, "service unavailable"):
		return 503, true, ErrRateLimit
	case strings.Contains(lower, "unsupported key type") || strings.Contains(lower, "missing pubkey"):
		return 400, true, ErrInfra
	case strings.Contains(lower, "bad gateway"):
		return 502, true, ErrInfra
	case strings.Contains(lower, "runtime-proxy token is invalid"):
		return 401, true, ErrAuth
	default:
		return 0, false, nil
	}
}

func kindForHTTPStatus(status int) error {
	switch status {
	case 401, 403:
		return ErrAuth
	case 404:
		return ErrNotFound
	case 412, 429, 503:
		return ErrRateLimit
	default:
		return ErrInfra
	}
}

func isSSHTransportFailure(action string, exitCode int, lower string) bool {
	if exitCode == 255 {
		return true
	}
	if action == "ssh" && (strings.Contains(lower, "websocket") ||
		strings.Contains(lower, "permission denied (publickey)") ||
		strings.Contains(lower, "connection closed") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "no ssh public key found")) {
		return true
	}
	return false
}

func isAuthFailureText(lower string) bool {
	return strings.Contains(lower, "no valid default credentials") ||
		strings.Contains(lower, "could not find default credentials") ||
		(strings.Contains(lower, "application default credentials") && strings.Contains(lower, "not found")) ||
		strings.Contains(lower, "missing valid adc credentials") ||
		strings.Contains(lower, "failed to refresh credentials") ||
		strings.Contains(lower, "invalid_grant") ||
		strings.Contains(lower, "invalid_token")
}

func firstNonEmptyLine(text, fallback string) string {
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return fallback
}

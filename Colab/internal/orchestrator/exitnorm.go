package orchestrator

import (
	"context"
	"errors"
	"fmt"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/bundle"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/remoteprobe"
)

const (
	// ExitOK indicates full success including verification and teardown (ARC-07).
	ExitOK = 0
	// ExitUsage indicates invalid usage, missing consent, or budget/pull limit exceeded (ARC-07).
	ExitUsage = 2
	// ExitVerifyFail indicates cryptographic, cross-engine, or self-test verification failure (ARC-07).
	ExitVerifyFail = 3
	// ExitRuntimeIO indicates auth, quota, disk/RAM, toolchain, or transport failure (ARC-07).
	ExitRuntimeIO = 4
	// ExitTimeout indicates --timeout expiration or OS signal cancellation (ARC-07).
	ExitTimeout = 5
)

// Canonical structured error codes aligned across CPU, GPU, Colab, and Cockpit.
const (
	ErrCodeOK               = "OK"
	ErrCodeUsage            = "ERR_USAGE"
	ErrCodeVerifyFailed     = "ERR_VERIFY_FAILED"
	ErrCodeBinaryMissing    = "ERR_BINARY_MISSING"
	ErrCodePreflightRAM     = "ERR_PREFLIGHT_RAM"
	ErrCodePreflightDisk    = "ERR_PREFLIGHT_DISK"
	ErrCodeAuthColab        = "ERR_AUTH_COLAB"
	ErrCodeQuotaColab       = "ERR_QUOTA_COLAB"
	ErrCodeUnmeasuredRange  = "ERR_UNMEASURED_RANGE"
	ErrCodeToolchainMissing = "ERR_TOOLCHAIN_MISSING"
	ErrCodeRuntimeIO        = "ERR_RUNTIME_IO"
	ErrCodeTimeout          = "ERR_TIMEOUT"
	ErrCodeCanceled         = "ERR_CANCELED"
)

// ExitError attaches a deterministic ARC-07 exit code to an error.
type ExitError struct {
	Code int
	Err  error
}

// Error implements error.
func (e *ExitError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

// Unwrap exposes the underlying error for errors.Is / errors.As.
func (e *ExitError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// WithExitCode wraps err with an explicit ARC-07 exit code.
func WithExitCode(code int, err error) error {
	if err == nil {
		return nil
	}
	return &ExitError{Code: code, Err: err}
}

// NormalizeFibcalcExit maps fibcalc exit codes (CPU/internal/cli) to ARC-07 (§6.4).
func NormalizeFibcalcExit(remoteCode int) int {
	switch remoteCode {
	case 0:
		return ExitOK
	case 2, 130:
		return ExitTimeout
	case 3:
		return ExitVerifyFail
	default:
		return ExitRuntimeIO
	}
}

// NormalizeFibtitanExit maps fibtitan exit codes to ARC-07 (§6.4).
// Remote ExitUsage (2) is reclassified as ExitRuntimeIO (4) since fibcolab validates locally.
func NormalizeFibtitanExit(remoteCode int) int {
	switch remoteCode {
	case 0:
		return ExitOK
	case 3:
		return ExitVerifyFail
	case 5:
		return ExitTimeout
	default:
		return ExitRuntimeIO
	}
}

// NormalizeColabCLIExit maps google-colab-cli exit codes to ARC-07 (§6.4).
func NormalizeColabCLIExit(remoteCode int) int {
	if remoteCode == 0 {
		return ExitOK
	}
	return ExitRuntimeIO
}

var usageErrorSentinels = []error{
	budget.ErrConsentRequired,
	budget.ErrInvalidGPUTier,
	budget.ErrInvalidMaxCU,
	budget.ErrInvalidBurnRate,
	budget.ErrUnmeasuredBurnRate,
	budget.ErrInvalidTimeout,
	budget.ErrInvalidProvisionOverhead,
	budget.ErrBudgetExceeded,
	budget.ErrUSDConsentRequired,
	budget.ErrInvalidHourlyRateUSD,
	budget.ErrInvalidMaxUSD,
	budget.ErrInvalidSSHTimeout,
	budget.ErrUSDBudgetExceeded,
	colabcli.ErrInvalidSSHConfig,
	bundle.ErrUnsupportedArch,
	remoteprobe.ErrInvalidIndex,
	remoteprobe.ErrInvalidNTTLen,
	remoteprobe.ErrUnknownProfile,
	remoteprobe.ErrInvalidMode,
	remoteprobe.ErrInvalidSequence,
}

// ExitCodeOf extracts the canonical ARC-07 exit code from any orchestrator error.
func ExitCodeOf(err error) int {
	if err == nil {
		return ExitOK
	}
	var ee *ExitError
	if errors.As(err, &ee) && ee.Code != 0 {
		return ee.Code
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return ExitTimeout
	}
	for _, sentinel := range usageErrorSentinels {
		if errors.Is(err, sentinel) {
			return ExitUsage
		}
	}
	return ExitRuntimeIO
}

func exitCodeForOp(err error, fallback int) int {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ExitTimeout
	}
	var ee *ExitError
	if errors.As(err, &ee) && ee.Code != 0 {
		return ee.Code
	}
	return fallback
}

var errorCodeSentinels = []struct {
	sentinel error
	code     string
}{
	{context.Canceled, ErrCodeCanceled},
	{context.DeadlineExceeded, ErrCodeTimeout},
	{colabcli.ErrColabNotFound, ErrCodeBinaryMissing},
	{colabcli.ErrColabVersionUnsupported, ErrCodeBinaryMissing},
	{colabcli.ErrAuthRequired, ErrCodeAuthColab},
	{colabcli.ErrQuotaUnavailable, ErrCodeQuotaColab},
	{colabcli.ErrRateLimited, ErrCodeQuotaColab},
	{budget.ErrUnmeasuredBurnRate, ErrCodeUnmeasuredRange},
	{remoteprobe.ErrUnmeasuredRange, ErrCodeUnmeasuredRange},
	{remoteprobe.ErrMissingToolchain, ErrCodeToolchainMissing},
	{remoteprobe.ErrCUDAAarch64Unsupported, ErrCodeToolchainMissing},
	{remoteprobe.ErrExceedsColabLimit, ErrCodePreflightDisk},
	{remoteprobe.ErrInsufficientDisk, ErrCodePreflightDisk},
	{remoteprobe.ErrUnsafeSpillFS, ErrCodePreflightDisk},
	{remoteprobe.ErrInsufficientRAM, ErrCodePreflightRAM},
	{remoteprobe.ErrMissingDevShm, ErrCodePreflightRAM},
}

// ClassifyErrorCode maps any orchestrator error to its canonical structured error code
// while preserving the ARC-07 exit status table (including ExitTimeout == 5 for
// both context.Canceled and context.DeadlineExceeded).
func ClassifyErrorCode(err error) string {
	if err == nil {
		return ErrCodeOK
	}
	for _, entry := range errorCodeSentinels {
		if errors.Is(err, entry.sentinel) {
			return entry.code
		}
	}
	for _, sentinel := range usageErrorSentinels {
		if errors.Is(err, sentinel) {
			return ErrCodeUsage
		}
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		switch ee.Code {
		case ExitUsage:
			return ErrCodeUsage
		case ExitVerifyFail:
			return ErrCodeVerifyFailed
		case ExitTimeout:
			return ErrCodeTimeout
		}
	}
	return ErrCodeRuntimeIO
}

func remoteCommandError(engine string, remoteRC int, stderr string) error {
	var code int
	switch engine {
	case "fibcalc":
		code = NormalizeFibcalcExit(remoteRC)
	case "fibtitan":
		code = NormalizeFibtitanExit(remoteRC)
	default:
		code = NormalizeColabCLIExit(remoteRC)
	}
	msg := stderr
	if len(msg) > 400 {
		msg = msg[:400] + "..."
	}
	return WithExitCode(code, fmt.Errorf("%s failed on VM (remote exit %d -> ARC-07 %d): %s", engine, remoteRC, code, msg))
}

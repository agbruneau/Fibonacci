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

// NormalizeFibcalcExit maps fibcalc exit codes (CPU/internal/apperrors) to ARC-07 (§6.4).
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
	budget.ErrBudgetExceeded,
	budget.ErrUSDConsentRequired,
	budget.ErrInvalidHourlyRateUSD,
	budget.ErrInvalidMaxUSD,
	budget.ErrInvalidSSHTimeout,
	budget.ErrUSDBudgetExceeded,
	colabcli.ErrInvalidSSHConfig,
	bundle.ErrUnsupportedArch,
	remoteprobe.ErrInvalidIndex,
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

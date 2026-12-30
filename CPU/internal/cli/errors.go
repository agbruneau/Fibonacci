package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/agbruneau/Fib/CPU/internal/fib"
)

// POSIX exit codes returned by Main and Run.
const (
	ExitSuccess       = 0
	ExitErrorGeneric  = 1
	ExitErrorTimeout  = 2
	ExitErrorMismatch = 3
	ExitErrorConfig   = 4
	ExitErrorCanceled = 130
)

// Canonical machine-readable error codes emitted under -machine.
const (
	ErrCodeOK            = "OK"
	ErrCodeUsage         = "ERR_USAGE"
	ErrCodeVerifyFailed  = "ERR_VERIFY_FAILED"
	ErrCodePreflightRAM  = "ERR_PREFLIGHT_RAM"
	ErrCodePreflightDisk = "ERR_PREFLIGHT_DISK"
	ErrCodeRuntimeIO     = "ERR_RUNTIME_IO"
	ErrCodeTimeout       = "ERR_TIMEOUT"
	ErrCodeCanceled      = "ERR_CANCELED"
)

// ErrorCoder is implemented by typed errors that expose a canonical ERR_* code.
type ErrorCoder interface {
	ErrorCode() string
}

// ErrorCodeFor maps err to its canonical ERR_* code.
func ErrorCodeFor(err error) string {
	if err == nil {
		return ErrCodeOK
	}
	var coder ErrorCoder
	if errors.As(err, &coder) {
		if code := coder.ErrorCode(); code != "" {
			return code
		}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return ErrCodeTimeout
	case errors.Is(err, context.Canceled):
		return ErrCodeCanceled
	}
	var memErr fib.MemoryError
	if errors.As(err, &memErr) {
		if memErr.Unaddressable {
			return ErrCodeUsage
		}
		return ErrCodePreflightRAM
	}
	var optErr fib.InvalidOptionError
	if errors.As(err, &optErr) {
		return ErrCodeUsage
	}
	return ErrCodeRuntimeIO
}

// ExitCodeFor maps err to the POSIX exit code returned by the CLI.
func ExitCodeFor(err error) int {
	if err == nil {
		return ExitSuccess
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return ExitErrorTimeout
	case errors.Is(err, context.Canceled):
		return ExitErrorCanceled
	}
	switch ErrorCodeFor(err) {
	case ErrCodeUsage, ErrCodePreflightRAM, ErrCodePreflightDisk:
		return ExitErrorConfig
	case ErrCodeVerifyFailed:
		return ExitErrorMismatch
	default:
		return ExitErrorGeneric
	}
}

// ConfigError represents an invalid CLI flag, environment variable, or option.
type ConfigError struct {
	Message string
}

// Error returns the human-readable configuration error message.
func (e ConfigError) Error() string { return e.Message }

// ErrorCode returns ErrCodeUsage.
func (ConfigError) ErrorCode() string { return ErrCodeUsage }

// NewConfigError builds a formatted ConfigError.
func NewConfigError(format string, args ...any) error {
	return ConfigError{Message: fmt.Sprintf(format, args...)}
}

// CalculationContext records diagnostic metadata for a failed calculation.
type CalculationContext struct {
	N                     uint64
	ParallelThresholdBits int
	FFTThresholdBits      int
	StrassenThresholdBits int
	MemoryEstimateBytes   uint64
}

// CalculationError wraps a calculation failure with its execution context.
type CalculationError struct {
	Cause error
	CalculationContext
}

// Error returns the underlying cause message.
func (e CalculationError) Error() string {
	if e.Cause == nil {
		return "calculation error"
	}
	return e.Cause.Error()
}

// Unwrap returns the wrapped cause.
func (e CalculationError) Unwrap() error { return e.Cause }

// HasDiagnostic reports whether any diagnostic metadata is populated.
func (e CalculationError) HasDiagnostic() bool {
	return e.N != 0 || e.MemoryEstimateBytes != 0 ||
		e.ParallelThresholdBits != 0 || e.FFTThresholdBits != 0 || e.StrassenThresholdBits != 0
}

func formatThresholdBits(v int) string {
	if v == 0 {
		return "auto"
	}
	return strconv.Itoa(v)
}

// FormatDiagnostic formats a single-line non-ANSI diagnostic summary.
func (e CalculationError) FormatDiagnostic() string {
	if !e.HasDiagnostic() {
		return ""
	}
	var b strings.Builder
	if e.N != 0 {
		fmt.Fprintf(&b, "n=%d", e.N)
	}
	if b.Len() > 0 {
		b.WriteString("; ")
	}
	fmt.Fprintf(&b, "parallel_bits=%s; fft_bits=%s; strassen_bits=%s",
		formatThresholdBits(e.ParallelThresholdBits),
		formatThresholdBits(e.FFTThresholdBits),
		formatThresholdBits(e.StrassenThresholdBits))
	if e.MemoryEstimateBytes != 0 {
		fmt.Fprintf(&b, "; mem_est=%s", fib.FormatBytes(e.MemoryEstimateBytes))
	}
	return b.String()
}

func wrapCalculationFailure(err error, n uint64, opts fib.Options) error {
	if err == nil {
		return nil
	}
	est := fib.EstimateMemory(n)
	return CalculationError{
		Cause: err,
		CalculationContext: CalculationContext{
			N:                     n,
			ParallelThresholdBits: opts.ParallelThreshold,
			FFTThresholdBits:      opts.FFTThreshold,
			StrassenThresholdBits: opts.StrassenThreshold,
			MemoryEstimateBytes:   est.TotalBytes,
		},
	}
}

func calculationDiagnostic(err error) string {
	var ce CalculationError
	if !errors.As(err, &ce) || !ce.HasDiagnostic() {
		return ""
	}
	return ce.FormatDiagnostic()
}

// MemoryLimitParseError indicates an unparseable --memory-limit value.
type MemoryLimitParseError struct {
	Raw   string
	Cause error
}

// Error returns a formatted parse error message.
func (e MemoryLimitParseError) Error() string {
	return fmt.Sprintf("invalid memory limit %q: %v", e.Raw, e.Cause)
}

// ErrorCode returns ErrCodePreflightRAM.
func (MemoryLimitParseError) ErrorCode() string { return ErrCodePreflightRAM }

// Unwrap returns the underlying parse error.
func (e MemoryLimitParseError) Unwrap() error { return e.Cause }

// IndexTooLargeError indicates that F(N) exceeds the runtime's addressable heap.
type IndexTooLargeError struct {
	N             uint64
	EstimateBytes uint64
}

// Error returns a formatted message naming the index, estimate, and ceiling.
func (e IndexTooLargeError) Error() string {
	return fmt.Sprintf("F(%d) cannot be computed in full on this platform: its memory estimate (%s) exceeds the %s the Go runtime can address",
		e.N, fib.FormatBytes(e.EstimateBytes), fib.FormatBytes(fib.AddressableHeapBytes))
}

// ErrorCode returns ErrCodeUsage.
func (IndexTooLargeError) ErrorCode() string { return ErrCodeUsage }

// DiskSpaceError indicates insufficient free disk space for an output target.
type DiskSpaceError struct {
	Path           string
	RequiredBytes  uint64
	AvailableBytes uint64
}

// Error returns a formatted message naming the path, required, and free bytes.
func (e DiskSpaceError) Error() string {
	return fmt.Sprintf("insufficient disk space for %q: estimated output requires %s, only %s available",
		e.Path, fib.FormatBytes(e.RequiredBytes), fib.FormatBytes(e.AvailableBytes))
}

// ErrorCode returns ErrCodePreflightDisk.
func (DiskSpaceError) ErrorCode() string { return ErrCodePreflightDisk }

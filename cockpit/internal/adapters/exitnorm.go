// Package adapters provides exit-code normalization and shared interfaces for
// local module adapters (FibCPU, FibGPU, FibPolyglotte, suites, identities).
package adapters

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// Module identifiers accepted by NormalizeExit.
const (
	ModuleFibCPU        = "fibcpu"
	ModuleFibPolyglotte = "fibpoly"
	ModuleFibGPU        = "fibgpu"
)

// EventSink publishes real-time SSE job/target events.
// It is satisfied by scheduler.EventSink and api.SSEHub without importing them.
type EventSink interface {
	Publish(jobID, eventType string, payload any)
}

// NormalizedError is the structured domain error mapped from a module's raw
// exit code and stderr (DashboardPRD.md §3.5, §7.4, K13-K15, RF-BE-07).
type NormalizedError struct {
	Code             config.ErrorCode `json:"code"`
	Message          string           `json:"message"`
	MaxSupportedN    string           `json:"max_supported_n,omitempty"`
	SuggestedActions []string         `json:"suggested_actions,omitempty"`
}

var (
	reMaxSupportedN = regexp.MustCompile(`max_supported_n=([0-9]+)`)
	reReqFreeBytes  = regexp.MustCompile(`requested_bytes=([0-9]+).*?free_bytes=([0-9]+)`)
)

// NormalizeExit maps raw subprocess exit codes and stderr output from FibCPU,
// FibPolyglotte, and FibGPU to stable cockpit ErrorCodes and UI actions.
// Any sensitive tokens/keys present in stderr are redacted via proc.RedactSecrets.
func NormalizeExit(module string, exitCode int, stderr string, subcmd string) NormalizedError {
	cleanStderr := proc.RedactSecrets(strings.TrimSpace(stderr))
	lower := strings.ToLower(cleanStderr)
	mod := strings.ToLower(strings.TrimSpace(module))
	sub := strings.ToLower(strings.TrimSpace(subcmd))

	// K13 / EXT-02.4: Google Colab CLI can exit 0 while reporting missing ADC credentials on stderr.
	if exitCode == 0 {
		if mod == ModuleFibGPU && containsAny(lower, "no valid default credentials found") {
			return NormalizedError{
				Code:             config.ErrColabAuth,
				Message:          firstUsefulLine(cleanStderr, "Colab ADC credentials missing (EXT-02.4)"),
				SuggestedActions: []string{"open_colab_doctor"},
			}
		}
		return NormalizedError{}
	}

	if exitCode == 130 {
		return NormalizedError{
			Code:    config.ErrCanceled,
			Message: firstUsefulLine(cleanStderr, "execution canceled by signal (exit 130)"),
		}
	}

	switch mod {
	case ModuleFibCPU:
		return normalizeFibCPUExit(exitCode, cleanStderr, lower)
	case ModuleFibPolyglotte, "fibpolyglotte":
		return normalizeFibPolyExit(exitCode, cleanStderr, sub)
	case ModuleFibGPU:
		return normalizeFibGPUExit(exitCode, cleanStderr, lower)
	default:
		return NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, fmt.Sprintf("module %q failed with exit code %d", module, exitCode)),
		}
	}
}

func normalizeFibCPUExit(exitCode int, cleanStderr, lower string) NormalizedError {
	switch exitCode {
	case 1:
		return NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, "FibCPU runtime or I/O error (exit 1)"),
		}
	case 2:
		return NormalizedError{
			Code:             config.ErrTimeout,
			Message:          firstUsefulLine(cleanStderr, "FibCPU calculation timed out (exit 2)"),
			SuggestedActions: []string{"increase_timeout", "reduce_n"},
		}
	case 3:
		return NormalizedError{
			Code:    config.ErrMismatch,
			Message: firstUsefulLine(cleanStderr, "FibCPU algorithm result mismatch (exit 3)"),
		}
	case 4:
		if containsAny(lower, "exceeds limit", "estimated memory", "addressableheapbytes", "memory limit", "out of memory") &&
			!containsAny(lower, "invalid --memory-limit", "invalid memory limit") {
			return NormalizedError{
				Code:             config.ErrPreflightRAM,
				Message:          firstUsefulLine(cleanStderr, "FibCPU estimated memory exceeds configured limit (exit 4)"),
				SuggestedActions: []string{"reduce_n", "adjust_memory_limit"},
			}
		}
		return NormalizedError{
			Code:    config.ErrConfig,
			Message: firstUsefulLine(cleanStderr, "FibCPU configuration error (exit 4)"),
		}
	default:
		return NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, fmt.Sprintf("FibCPU failed with exit code %d", exitCode)),
		}
	}
}

func normalizeFibPolyExit(exitCode int, cleanStderr, sub string) NormalizedError {
	isSuiteBench := sub == "differentiel" || sub == "differentiel.ts" ||
		sub == "echelle" || sub == "echelle.ts" ||
		sub == "bench" || sub == "bench.ts"

	switch exitCode {
	case 1:
		if isSuiteBench {
			return NormalizedError{
				Code:    config.ErrSuiteFailed,
				Message: firstUsefulLine(cleanStderr, fmt.Sprintf("FibPolyglotte %s failed (exit 1)", sub)),
			}
		}
		return NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, "FibPolyglotte runtime or I/O error (exit 1)"),
		}
	case 2:
		return NormalizedError{
			Code:    config.ErrUsage,
			Message: firstUsefulLine(cleanStderr, "FibPolyglotte usage error (exit 2)"),
		}
	case 3:
		// RF-BE-07 / §3.5: differentiel.ts exit 3 is witness()/build/selection failure -> ERR_SUITE_FAILED;
		// fib --algo all exit 3 is algorithm mismatch -> ERR_MISMATCH.
		if sub == "differentiel" || sub == "differentiel.ts" {
			return NormalizedError{
				Code:    config.ErrSuiteFailed,
				Message: firstUsefulLine(cleanStderr, "FibPolyglotte differentiel witness or build failure (exit 3)"),
			}
		}
		return NormalizedError{
			Code:    config.ErrMismatch,
			Message: firstUsefulLine(cleanStderr, "FibPolyglotte algorithm mismatch (exit 3)"),
		}
	default:
		return NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, fmt.Sprintf("FibPolyglotte failed with exit code %d", exitCode)),
		}
	}
}

func normalizeFibGPUExit(exitCode int, cleanStderr, lower string) NormalizedError {
	switch exitCode {
	case 2:
		if containsAny(lower, "--allow-slow-fp64", "slow fp64") {
			return NormalizedError{
				Code:             config.ErrSlowFP64,
				Message:          firstUsefulLine(cleanStderr, "cuda-cufft requires --allow-slow-fp64 on this GPU"),
				SuggestedActions: []string{"enable_allow_slow_fp64", "switch_cuda_ntt"},
			}
		}
		return NormalizedError{
			Code:    config.ErrUsage,
			Message: firstUsefulLine(cleanStderr, "FibGPU usage error (exit 2)"),
		}
	case 3:
		return NormalizedError{
			Code:    config.ErrVerifyFailed,
			Message: firstUsefulLine(cleanStderr, "FibGPU verification or max_roe check failed (exit 3)"),
		}
	case 4:
		return classifyFibGPUExit4(cleanStderr, lower)
	case 5:
		if containsAny(lower, "cancel", "sigint", "sigterm", "interrupt") {
			return NormalizedError{
				Code:    config.ErrCanceled,
				Message: firstUsefulLine(cleanStderr, "FibGPU execution canceled (exit 5)"),
			}
		}
		return NormalizedError{
			Code:             config.ErrTimeout,
			Message:          firstUsefulLine(cleanStderr, "FibGPU execution timed out (exit 5)"),
			SuggestedActions: []string{"increase_timeout", "reduce_n"},
		}
	default:
		return NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, fmt.Sprintf("FibGPU failed with exit code %d", exitCode)),
		}
	}
}

func classifyFibGPUExit4(cleanStderr, lower string) NormalizedError {
	// 1. Colab authentication / EXT-02.4
	if containsAny(lower, "no valid default credentials found", "invalid_grant", "colab auth", "adc credentials", "unauthorized", "ssh key") {
		return NormalizedError{
			Code:             config.ErrColabAuth,
			Message:          firstUsefulLine(cleanStderr, "Colab authentication error (exit 4)"),
			SuggestedActions: []string{"open_colab_doctor"},
		}
	}

	// 2. Colab HTTP rate limit / single active GPU conflict
	if containsAny(lower, "http 412", "http 429", "http 503", "status 429", "status 503", "rate limit", "too many sessions", "active gpu") {
		return NormalizedError{
			Code:             config.ErrColabRateLimit,
			Message:          firstUsefulLine(cleanStderr, "Colab rate limit or GPU quota conflict (exit 4)"),
			SuggestedActions: []string{"colab_stop_all"},
		}
	}

	// 3. Slow FP64 guard
	if containsAny(lower, "allow-slow-fp64", "slow fp64", "fp64 ratio") {
		return NormalizedError{
			Code:             config.ErrSlowFP64,
			Message:          firstUsefulLine(cleanStderr, "cuda-cufft blocked by slow FP64 guard (exit 4)"),
			SuggestedActions: []string{"enable_allow_slow_fp64", "switch_cuda_ntt"},
		}
	}

	// 4. K15 split: cuda-ntt OOM emits max_supported_n=<N>; cuda-cufft emits requested_bytes/free_bytes (never max_supported_n=).
	if m := reMaxSupportedN.FindStringSubmatch(cleanStderr); len(m) == 2 {
		return NormalizedError{
			Code:             config.ErrPreflightVRAM,
			Message:          firstUsefulLine(cleanStderr, fmt.Sprintf("cuda-ntt VRAM limit exceeded (max_supported_n=%s)", m[1])),
			MaxSupportedN:    m[1],
			SuggestedActions: []string{"apply_max_supported_n", "use_larger_colab_gpu"},
		}
	}
	if reReqFreeBytes.MatchString(cleanStderr) ||
		containsAny(lower, "vram pre-allocation guard exceeded", "vram live free_bytes insufficient", "insufficient vram", "cuda out of memory", "vram") {
		return NormalizedError{
			Code:             config.ErrPreflightVRAM,
			Message:          firstUsefulLine(cleanStderr, "cuda-cufft VRAM limit exceeded (exit 4)"),
			MaxSupportedN:    "",
			SuggestedActions: []string{"switch_cuda_ntt", "use_larger_colab_gpu"},
		}
	}

	// 5. Host / WSL RAM preflight guard (cpu-flint)
	if containsAny(lower, "memavailable", "ram guard", "insufficient ram", "ram pre-allocation", "out of memory", "host memory") {
		return NormalizedError{
			Code:             config.ErrPreflightRAM,
			Message:          firstUsefulLine(cleanStderr, "FibGPU host RAM guard exceeded (exit 4)"),
			SuggestedActions: []string{"reduce_n", "adjust_threads"},
		}
	}

	// 6. Missing binary / FibCPU oracle (K14)
	if containsAny(lower, "fibcalc", "fib_flint", "fib_cuda", "not found", "no such file", "executable file not found", "missing binary") {
		actions := []string{"build_target"}
		if containsAny(lower, "fibcalc", "fibcpu") {
			actions = []string{"build_fibcpu", "enable_no_fibcpu"}
		}
		return NormalizedError{
			Code:             config.ErrBinaryMissing,
			Message:          firstUsefulLine(cleanStderr, "required FibGPU or FibCPU binary missing (exit 4)"),
			SuggestedActions: actions,
		}
	}

	return NormalizedError{
		Code:    config.ErrConfig,
		Message: firstUsefulLine(cleanStderr, "FibGPU infrastructure or configuration error (exit 4)"),
	}
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func firstUsefulLine(stderr, fallback string) string {
	for _, line := range strings.Split(stderr, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			if len(trimmed) > 320 {
				return trimmed[:320]
			}
			return trimmed
		}
	}
	return fallback
}

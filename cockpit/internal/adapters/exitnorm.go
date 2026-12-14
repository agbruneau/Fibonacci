// Package adapters provides exit-code normalization and shared interfaces for
// local module adapters (FibCPU, FibGPU, FibPolyglotte, suites, identities).
package adapters

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// Module identifiers accepted by NormalizeExit.
const (
	ModuleFibCPU        = "fibcpu"
	ModuleFibPolyglotte = "fibpoly"
	ModuleFibGPU        = "fibgpu"
	ModuleFibCPUGPU     = "fibcpugpu"
)

// MaxStderrExcerptBytes caps NormalizedError.StderrExcerpt and TargetExecutionResult.StderrExcerpt.
const MaxStderrExcerptBytes = 1024

// EventSink publishes real-time SSE job/target events.
// It is satisfied by scheduler.EventSink and api.SSEHub without importing them.
type EventSink interface {
	Publish(jobID, eventType string, payload any)
}

// NormalizedError is the structured domain error mapped from a module's raw
// exit code and stderr (DashboardPRD.md §3.5, §7.4, K13-K15, RF-BE-07).
type NormalizedError struct {
	Code             config.ErrorCode       `json:"code"`
	Message          string                 `json:"message"`
	MaxSupportedN    string                 `json:"max_supported_n,omitempty"`
	SuggestedActions []config.ErrorActionID `json:"suggested_actions,omitempty"`
	StderrExcerpt    string                 `json:"stderr_excerpt,omitempty"`
}

// BuildStderrExcerpt redacts secrets and caps stderr to MaxStderrExcerptBytes (<= 1024 bytes, UTF-8 safe).
func BuildStderrExcerpt(stderr string) string {
	cleaned := proc.RedactSecrets(strings.TrimSpace(stderr))
	if len(cleaned) <= MaxStderrExcerptBytes {
		return cleaned
	}
	trimmed := cleaned[len(cleaned)-MaxStderrExcerptBytes:]
	for len(trimmed) > 0 && !utf8.ValidString(trimmed) {
		trimmed = trimmed[1:]
	}
	return trimmed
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
	excerpt := BuildStderrExcerpt(cleanStderr)
	lower := strings.ToLower(cleanStderr)
	mod := strings.ToLower(strings.TrimSpace(module))
	sub := strings.ToLower(strings.TrimSpace(subcmd))

	// K13 / EXT-02.4: Google Colab CLI can exit 0 while reporting missing ADC credentials on stderr.
	if exitCode == 0 {
		if (mod == ModuleFibGPU || mod == ModuleFibCPUGPU) && containsAny(lower,
			"no valid default credentials found",
			"could not find default credentials",
			"missing valid adc credentials",
			"failed to refresh credentials",
			"invalid_grant",
			"invalid_token",
			"runtime-proxy token is invalid",
		) {
			return NormalizedError{
				Code:             config.ErrColabAuth,
				Message:          firstUsefulLine(cleanStderr, "Colab ADC credentials missing (EXT-02.4)"),
				SuggestedActions: []config.ErrorActionID{config.ErrorActionOpenColabDoctor},
				StderrExcerpt:    excerpt,
			}
		}
		return NormalizedError{}
	}

	if exitCode == 130 {
		return NormalizedError{
			Code:          config.ErrCanceled,
			Message:       firstUsefulLine(cleanStderr, "execution canceled by signal (exit 130)"),
			StderrExcerpt: excerpt,
		}
	}

	var out NormalizedError
	switch mod {
	case ModuleFibCPU:
		out = normalizeFibCPUExit(exitCode, cleanStderr, lower)
	case ModuleFibPolyglotte, "fibpolyglotte":
		out = normalizeFibPolyExit(exitCode, cleanStderr, sub)
	case ModuleFibGPU:
		out = normalizeFibGPUExit(exitCode, cleanStderr, lower)
	case ModuleFibCPUGPU:
		out = normalizeFibCPUGPUExit(exitCode, cleanStderr, lower)
	default:
		out = NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, fmt.Sprintf("module %q failed with exit code %d", module, exitCode)),
		}
	}
	out.StderrExcerpt = excerpt
	return out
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
			SuggestedActions: []config.ErrorActionID{config.ErrorActionIncreaseTimeout, config.ErrorActionReduceN},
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
				SuggestedActions: []config.ErrorActionID{config.ErrorActionReduceN, config.ErrorActionAdjustMemoryLimit},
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
				SuggestedActions: []config.ErrorActionID{config.ErrorActionEnableAllowSlowFP64, config.ErrorActionSwitchCudaNTT},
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
			SuggestedActions: []config.ErrorActionID{config.ErrorActionIncreaseTimeout, config.ErrorActionReduceN},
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
			SuggestedActions: []config.ErrorActionID{config.ErrorActionOpenColabDoctor},
		}
	}

	// 2. Colab HTTP rate limit / single active GPU conflict
	if containsAny(lower, "http 412", "http 429", "http 503", "status 429", "status 503", "rate limit", "too many sessions", "active gpu") {
		return NormalizedError{
			Code:             config.ErrColabRateLimit,
			Message:          firstUsefulLine(cleanStderr, "Colab rate limit or GPU quota conflict (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionColabStopAll},
		}
	}

	// 3. Slow FP64 guard
	if containsAny(lower, "allow-slow-fp64", "slow fp64", "fp64 ratio") {
		return NormalizedError{
			Code:             config.ErrSlowFP64,
			Message:          firstUsefulLine(cleanStderr, "cuda-cufft blocked by slow FP64 guard (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionEnableAllowSlowFP64, config.ErrorActionSwitchCudaNTT},
		}
	}

	// 4. K15 split: cuda-ntt OOM emits max_supported_n=<N>; cuda-cufft emits requested_bytes/free_bytes (never max_supported_n=).
	if m := reMaxSupportedN.FindStringSubmatch(cleanStderr); len(m) == 2 {
		return NormalizedError{
			Code:             config.ErrPreflightVRAM,
			Message:          firstUsefulLine(cleanStderr, fmt.Sprintf("cuda-ntt VRAM limit exceeded (max_supported_n=%s)", m[1])),
			MaxSupportedN:    m[1],
			SuggestedActions: []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN, config.ErrorActionUseLargerColabGPU},
		}
	}
	if reReqFreeBytes.MatchString(cleanStderr) ||
		containsAny(lower, "vram pre-allocation guard exceeded", "vram live free_bytes insufficient", "insufficient vram", "cuda out of memory", "vram") {
		return NormalizedError{
			Code:             config.ErrPreflightVRAM,
			Message:          firstUsefulLine(cleanStderr, "cuda-cufft VRAM limit exceeded (exit 4)"),
			MaxSupportedN:    "",
			SuggestedActions: []config.ErrorActionID{config.ErrorActionSwitchCudaNTT, config.ErrorActionUseLargerColabGPU},
		}
	}

	// 5. Host / WSL RAM preflight guard (cpu-flint)
	if containsAny(lower, "memavailable", "ram guard", "insufficient ram", "ram pre-allocation", "out of memory", "host memory") {
		return NormalizedError{
			Code:             config.ErrPreflightRAM,
			Message:          firstUsefulLine(cleanStderr, "FibGPU host RAM guard exceeded (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionReduceN, config.ErrorActionAdjustThreads},
		}
	}

	// 6. Missing binary / FibCPU oracle (K14)
	if containsAny(lower, "fibcalc", "fib_flint", "fib_cuda", "not found", "no such file", "executable file not found", "missing binary") {
		actions := []config.ErrorActionID{config.ErrorActionBuildMissingTarget}
		if containsAny(lower, "fibcalc", "fibcpu") {
			actions = []config.ErrorActionID{config.ErrorActionBuildMissingTarget, config.ErrorActionEnableNoFibCPU}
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

func normalizeFibCPUGPUExit(exitCode int, cleanStderr, lower string) NormalizedError {
	switch exitCode {
	case 2:
		return NormalizedError{
			Code:    config.ErrUsage,
			Message: firstUsefulLine(cleanStderr, "FibCPUGPU usage error (exit 2)"),
		}
	case 3:
		return NormalizedError{
			Code:    config.ErrVerifyFailed,
			Message: firstUsefulLine(cleanStderr, "FibCPUGPU verification, sentinel tail_zero, or parity check failed (exit 3)"),
		}
	case 4:
		return classifyFibCPUGPUExit4(cleanStderr, lower)
	case 5:
		if containsAny(lower, "cancel", "sigint", "sigterm", "interrupt") {
			return NormalizedError{
				Code:    config.ErrCanceled,
				Message: firstUsefulLine(cleanStderr, "FibCPUGPU execution canceled (exit 5)"),
			}
		}
		return NormalizedError{
			Code:             config.ErrTimeout,
			Message:          firstUsefulLine(cleanStderr, "FibCPUGPU execution timed out (exit 5)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionIncreaseTimeout, config.ErrorActionReduceN},
		}
	default:
		return NormalizedError{
			Code:    config.ErrRuntimeIO,
			Message: firstUsefulLine(cleanStderr, fmt.Sprintf("FibCPUGPU failed with exit code %d", exitCode)),
		}
	}
}

func classifyFibCPUGPUExit4(cleanStderr, lower string) NormalizedError {
	// 0. Colab authentication / EXT-02.4, rate limits, and --max-cu budget guards.
	if containsAny(lower, "no valid default credentials found", "could not find default credentials", "invalid_grant", "invalid_token", "colab auth", "adc credentials", "unauthorized", "ssh key") {
		return NormalizedError{
			Code:             config.ErrColabAuth,
			Message:          firstUsefulLine(cleanStderr, "Colab authentication error (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionOpenColabDoctor},
		}
	}
	if containsAny(lower, "http 412", "http 429", "http 503", "status 429", "status 503", "rate limit", "too many sessions", "active gpu") {
		return NormalizedError{
			Code:             config.ErrColabRateLimit,
			Message:          firstUsefulLine(cleanStderr, "Colab rate limit or GPU quota conflict (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionColabStopAll},
		}
	}
	if containsAny(lower, "--max-cu", "cu_balance", "estimated colab cost", "budget cap") {
		return NormalizedError{
			Code:             config.ErrColabBudget,
			Message:          firstUsefulLine(cleanStderr, "Colab CU budget cap exceeded (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionConfirmBudgetOverride},
		}
	}

	// 1. Missing executable / worker / WSL delegation dependency.
	if containsAny(lower, "fibcpugpu-cpu", "fibcpugpu-cuda", "fibcalc", "not found", "no such file", "executable file not found", "missing binary") {
		return NormalizedError{
			Code:             config.ErrBinaryMissing,
			Message:          firstUsefulLine(cleanStderr, "required FibCPUGPU binary or worker missing (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}
	}

	// 2. CUDA VRAM / Bailey C(iii) floor guard.
	if containsAny(lower, "vram", "v_budget", "bailey", "cuda out of memory", "c(iii)") {
		var maxN string
		actions := []config.ErrorActionID{config.ErrorActionReduceN}
		if m := reMaxSupportedN.FindStringSubmatch(cleanStderr); len(m) == 2 && m[1] != "0" {
			maxN = m[1]
			actions = []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN}
		}
		return NormalizedError{
			Code:             config.ErrPreflightVRAM,
			Message:          firstUsefulLine(cleanStderr, "FibCPUGPU CUDA VRAM guard exceeded (exit 4)"),
			MaxSupportedN:    maxN,
			SuggestedActions: actions,
		}
	}

	// 3. Disk budget, Theta(N^2) range cap, or forbidden FAT32/G: volume.
	if containsAny(lower, "disk_required_bytes=", "fat32", "quadratic range guard", "10 gb safety cap", "spill dir", "insufficient free space") {
		return NormalizedError{
			Code:             config.ErrConfig,
			Message:          firstUsefulLine(cleanStderr, "FibCPUGPU disk budget or FAT32 guard rejected path (exit 4)"),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionReduceN},
		}
	}

	// 4. Host / WSL2 RAM preflight guard (< 23 GiB or < 1.15 * peak_needed).
	if containsAny(lower, "mem_available_bytes=", "memavailable", "ram guard", "insufficient ram", "host memory", "23.00 gib", "23 gio") {
		var maxN string
		actions := []config.ErrorActionID{config.ErrorActionReduceN}
		if m := reMaxSupportedN.FindStringSubmatch(cleanStderr); len(m) == 2 && m[1] != "0" {
			maxN = m[1]
			actions = append([]config.ErrorActionID{config.ErrorActionApplyMaxSupportedN}, actions...)
		}
		return NormalizedError{
			Code:             config.ErrPreflightRAM,
			Message:          firstUsefulLine(cleanStderr, "FibCPUGPU host RAM guard exceeded (exit 4)"),
			MaxSupportedN:    maxN,
			SuggestedActions: actions,
		}
	}

	return NormalizedError{
		Code:    config.ErrConfig,
		Message: firstUsefulLine(cleanStderr, "FibCPUGPU infrastructure or configuration error (exit 4)"),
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

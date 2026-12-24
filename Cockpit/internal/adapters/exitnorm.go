package adapters

import (
	"context"
	"errors"
	"strings"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

// NormalizeExitCode maps raw CPU/, GPU/, and Colab/ CLI exit codes and
// diagnostic stderr/reason text into the canonical FibCockpit error code enum (§6.3).
func NormalizeExitCode(engine string, exitCode int, ctxErr error, stderrText, jsonReason string) string {
	if exitCode == 0 && ctxErr == nil {
		return domain.ErrCodeOK
	}
	combined := strings.ToLower(stderrText + " " + jsonReason)
	switch engine {
	case domain.EngineCPU:
		return normalizeCPUExit(exitCode, ctxErr, combined)
	case domain.EngineGPU:
		return normalizeGPUExit(exitCode, ctxErr, combined)
	case domain.EngineColab:
		return normalizeColabExit(exitCode, ctxErr, combined)
	default:
		if errors.Is(ctxErr, context.Canceled) {
			return domain.ErrCodeCanceled
		}
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			return domain.ErrCodeTimeout
		}
		return domain.ErrCodeRuntimeIO
	}
}

func normalizeCPUExit(exitCode int, ctxErr error, combined string) string {
	switch exitCode {
	case 0:
		return domain.ErrCodeOK
	case 1:
		return domain.ErrCodeRuntimeIO
	case 2:
		return domain.ErrCodeTimeout
	case 3:
		return domain.ErrCodeVerifyFailed
	case 4:
		return classifyCPUConfigExit(combined)
	case 130:
		return domain.ErrCodeCanceled
	default:
		return normalizeContextOrIO(ctxErr)
	}
}

func classifyCPUConfigExit(combined string) string {
	if containsAny(combined, "disk", "space", "enospc", "storage") {
		return domain.ErrCodePreflightDisk
	}
	if containsAny(combined, "memory", "ram", "memory-limit", "out of memory", "oom") {
		return domain.ErrCodePreflightRAM
	}
	return domain.ErrCodeUsage
}

func normalizeGPUExit(exitCode int, ctxErr error, combined string) string {
	switch exitCode {
	case 0:
		return domain.ErrCodeOK
	case 2:
		return domain.ErrCodeUsage
	case 3:
		return domain.ErrCodeVerifyFailed
	case 4:
		return classifyGPURuntimeExit(combined)
	case 5:
		if errors.Is(ctxErr, context.Canceled) {
			return domain.ErrCodeCanceled
		}
		return domain.ErrCodeTimeout
	default:
		return normalizeContextOrIO(ctxErr)
	}
}

func classifyGPURuntimeExit(combined string) string {
	if containsAny(combined, "worker", "binary", "not found", "no such file", "executable") {
		return domain.ErrCodeBinaryMissing
	}
	if containsAny(combined, "disk", "spill", "space", "fat32", "9p", "drvfs", "punch_hole", "filesystem") {
		return domain.ErrCodePreflightDisk
	}
	if containsAny(combined, "ram", "memory", "vram", "inproc") {
		return domain.ErrCodePreflightRAM
	}
	return domain.ErrCodeRuntimeIO
}

func normalizeColabExit(exitCode int, ctxErr error, combined string) string {
	switch exitCode {
	case 0:
		return domain.ErrCodeOK
	case 2:
		return domain.ErrCodeUsage
	case 3:
		return domain.ErrCodeVerifyFailed
	case 4:
		return classifyColabRuntimeExit(combined)
	case 5:
		if errors.Is(ctxErr, context.Canceled) {
			return domain.ErrCodeCanceled
		}
		return domain.ErrCodeTimeout
	default:
		return normalizeContextOrIO(ctxErr)
	}
}

func classifyColabRuntimeExit(combined string) string {
	switch {
	case containsAny(combined, "auth", "scope", "adc", "gcloud", "token", "login", "credential"):
		return domain.ErrCodeAuthColab
	case containsAny(combined, "quota", "assignment", "balance", "compute unit", "exhausted", "capacity"):
		return domain.ErrCodeQuotaColab
	case containsAny(combined, "unmeasured", "allow-unmeasured"):
		return domain.ErrCodeUnmeasuredRange
	case containsAny(combined, "toolchain", "nvcc", "g++", "avx2", "x86-64-v3", "compiler"):
		return domain.ErrCodeToolchainMissing
	case containsAny(combined, "binary", "not found", "no such file", "executable"):
		return domain.ErrCodeBinaryMissing
	case containsAny(combined, "disk", "spill", "/tmp", "space", "filesystem"):
		return domain.ErrCodePreflightDisk
	case containsAny(combined, "ram", "memory", "vram"):
		return domain.ErrCodePreflightRAM
	default:
		return domain.ErrCodeRuntimeIO
	}
}

func normalizeContextOrIO(ctxErr error) string {
	if errors.Is(ctxErr, context.Canceled) {
		return domain.ErrCodeCanceled
	}
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return domain.ErrCodeTimeout
	}
	return domain.ErrCodeRuntimeIO
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

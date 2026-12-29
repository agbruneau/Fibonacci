package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

var (
	workerProgressLineRe  = regexp.MustCompile(`^\[worker\]\s+phase=`)
	reStructuredErrorLine = regexp.MustCompile(`^\[error\]\s+code=([A-Z0-9_]+)(?:\s|$)`)
	reExplicitOOM         = regexp.MustCompile(`(?i)\boom\b|out of memory|oom-killer|cannot allocate memory`)
	reBinaryMissing       = regexp.MustCompile(`(?i)\b(?:native\s+)?worker\s+(?:binary\s+)?(?:not found|disallowed)\b|executable file not found|\bbinary not found\b|no such file or directory.*(?:fibcalc|fibtitan|fibcolab|colab)`)
	rePreflightDisk       = regexp.MustCompile(`(?i)\benospc\b|no space left|disk space|disk budget|spill filesystem|spill fs|\bfat32\b|\b9p\b|\bdrvfs\b|\bpunch_hole\b|/tmp.*(?:full|no space|disk)`)
	rePreflightRAM        = regexp.MustCompile(`(?i)\bram\b|\bvram\b|\boom\b|out of memory|memory error|memory[- ]limit|inproc ram|insufficient.*memory`)
	reAuthColab           = regexp.MustCompile(`(?i)\bauth(?:entication|enticate|orization|orize)?\b|\bscopes?\b|\badc\b|\btoken\b|\blogin\b|\bcredentials?\b|\bgcloud\b`)
	reQuotaColab          = regexp.MustCompile(`(?i)\bquota\b|\bassignments?\b|\bbalance\b|compute unit|\bexhausted\b|\bcapacity\b|rate limit`)
	reUnmeasuredRange     = regexp.MustCompile(`(?i)\bunmeasured\b|allow-unmeasured`)
	reToolchainMissing    = regexp.MustCompile(`(?i)\btoolchain\b|\bnvcc\b|(?:^|[^a-z0-9_])g\+\+(?:$|[^a-z0-9_])|\bavx2\b|\bx86-64-v3\b|\bcompiler\b`)
)

func stripWorkerProgressLines(stderr string) string {
	if stderr == "" {
		return ""
	}
	var kept []string
	for line := range strings.SplitSeq(stderr, "\n") {
		if workerProgressLineRe.MatchString(strings.TrimSpace(line)) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// NormalizeExitCode maps raw CPU/, GPU/, and Colab/ CLI exit codes and
// diagnostic stderr/reason text into the canonical FibCockpit error code enum (§6.3)
// using a deterministic 5-tier priority order.
func NormalizeExitCode(engine string, exitCode int, ctxErr error, stderrText, jsonReason string) string {
	// Tier 1: clean success only when both exitCode == 0 and ctxErr == nil.
	if exitCode == 0 && ctxErr == nil {
		return domain.ErrCodeOK
	}

	cleanedStderr := stripWorkerProgressLines(stderrText)
	combined := strings.ToLower(cleanedStderr + " " + jsonReason)

	// Tier 2: unambiguous engine verdicts taking precedence over late ctxErr races.
	if exitCode == 3 {
		return domain.ErrCodeVerifyFailed
	}
	if (engine == domain.EngineGPU || engine == domain.EngineColab) && exitCode == 2 {
		return domain.ErrCodeUsage
	}
	if exitCode == 137 && reExplicitOOM.MatchString(combined) {
		return domain.ErrCodePreflightRAM
	}

	// Tier 3: context cancellation or deadline expiration.
	if ctxErr != nil {
		return normalizeContextOrIO(ctxErr)
	}

	// Tier 4: POSIX 128+sig codes without ctxErr.
	switch exitCode {
	case 130, 143:
		return domain.ErrCodeCanceled
	case 137:
		return domain.ErrCodeRuntimeIO
	}

	// Tier 5: engine-specific exit code table.
	switch engine {
	case domain.EngineCPU:
		return normalizeCPUExit(exitCode, combined)
	case domain.EngineGPU:
		return normalizeGPUExit(exitCode, combined)
	case domain.EngineColab:
		return normalizeColabExit(exitCode, combined)
	default:
		return domain.ErrCodeRuntimeIO
	}
}

// ExtractStructuredErrorCode extracts a canonical failure error_code from engine
// outputs using strict priority: (1) JSON stdout "error_code", then (2) the
// last valid "[error] code=<CODE>" line on stderr. Unknown or OK codes are ignored.
func ExtractStructuredErrorCode(stdout []byte, stderr string) string {
	if trimmed := bytes.TrimSpace(stdout); len(trimmed) > 0 {
		var payload struct {
			ErrorCode string `json:"error_code"`
		}
		if json.Unmarshal(trimmed, &payload) == nil && isCanonicalFailureCode(payload.ErrorCode) {
			return payload.ErrorCode
		}
	}
	var lastCode string
	for line := range strings.SplitSeq(stderr, "\n") {
		if m := reStructuredErrorLine.FindStringSubmatch(strings.TrimSpace(line)); len(m) > 1 && isCanonicalFailureCode(m[1]) {
			lastCode = m[1]
		}
	}
	return lastCode
}

// NormalizeFailureCode guarantees a non-OK canonical error code on any failure path.
func NormalizeFailureCode(engine string, exitCode int, ctxErr error, structuredCode, stderrText, jsonReason, fallbackCode string) string {
	if isCanonicalFailureCode(structuredCode) {
		return structuredCode
	}
	if code := NormalizeExitCode(engine, exitCode, ctxErr, stderrText, jsonReason); code != "" && code != domain.ErrCodeOK {
		return code
	}
	if isCanonicalFailureCode(fallbackCode) {
		return fallbackCode
	}
	return domain.ErrCodeRuntimeIO
}

func isCanonicalFailureCode(code string) bool {
	switch code {
	case domain.ErrCodeUsage,
		domain.ErrCodeVerifyFailed,
		domain.ErrCodeBinaryMissing,
		domain.ErrCodePreflightRAM,
		domain.ErrCodePreflightDisk,
		domain.ErrCodeAuthColab,
		domain.ErrCodeQuotaColab,
		domain.ErrCodeUnmeasuredRange,
		domain.ErrCodeToolchainMissing,
		domain.ErrCodeRuntimeIO,
		domain.ErrCodeTimeout,
		domain.ErrCodeCanceled,
		domain.ErrCodeForbidden,
		domain.ErrCodeNotFound,
		domain.ErrCodeQueueFull:
		return true
	default:
		return false
	}
}

func normalizeCPUExit(exitCode int, combined string) string {
	switch exitCode {
	case 1:
		return domain.ErrCodeRuntimeIO
	case 2:
		return domain.ErrCodeTimeout
	case 4:
		return classifyCPUConfigExit(combined)
	default:
		return domain.ErrCodeRuntimeIO
	}
}

func classifyCPUConfigExit(combined string) string {
	if rePreflightDisk.MatchString(combined) {
		return domain.ErrCodePreflightDisk
	}
	if rePreflightRAM.MatchString(combined) {
		return domain.ErrCodePreflightRAM
	}
	return domain.ErrCodeUsage
}

func normalizeGPUExit(exitCode int, combined string) string {
	switch exitCode {
	case 4:
		return classifyGPURuntimeExit(combined)
	case 5:
		return domain.ErrCodeTimeout
	default:
		return domain.ErrCodeRuntimeIO
	}
}

func classifyGPURuntimeExit(combined string) string {
	if reBinaryMissing.MatchString(combined) {
		return domain.ErrCodeBinaryMissing
	}
	if rePreflightDisk.MatchString(combined) {
		return domain.ErrCodePreflightDisk
	}
	if rePreflightRAM.MatchString(combined) {
		return domain.ErrCodePreflightRAM
	}
	return domain.ErrCodeRuntimeIO
}

func normalizeColabExit(exitCode int, combined string) string {
	switch exitCode {
	case 4:
		return classifyColabRuntimeExit(combined)
	case 5:
		return domain.ErrCodeTimeout
	default:
		return domain.ErrCodeRuntimeIO
	}
}

func classifyColabRuntimeExit(combined string) string {
	switch {
	case reAuthColab.MatchString(combined):
		return domain.ErrCodeAuthColab
	case reQuotaColab.MatchString(combined):
		return domain.ErrCodeQuotaColab
	case reUnmeasuredRange.MatchString(combined):
		return domain.ErrCodeUnmeasuredRange
	case reToolchainMissing.MatchString(combined):
		return domain.ErrCodeToolchainMissing
	case reBinaryMissing.MatchString(combined):
		return domain.ErrCodeBinaryMissing
	case rePreflightDisk.MatchString(combined):
		return domain.ErrCodePreflightDisk
	case rePreflightRAM.MatchString(combined):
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

package adapters_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/Cockpit/internal/adapters"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

var (
	fuzzValidEngineCodes = map[string]bool{
		domain.ErrCodeOK:               true,
		domain.ErrCodeUsage:            true,
		domain.ErrCodeVerifyFailed:     true,
		domain.ErrCodeBinaryMissing:    true,
		domain.ErrCodePreflightRAM:     true,
		domain.ErrCodePreflightDisk:    true,
		domain.ErrCodeAuthColab:        true,
		domain.ErrCodeQuotaColab:       true,
		domain.ErrCodeUnmeasuredRange:  true,
		domain.ErrCodeToolchainMissing: true,
		domain.ErrCodeRuntimeIO:        true,
		domain.ErrCodeTimeout:          true,
		domain.ErrCodeCanceled:         true,
	}
	fuzzReExplicitOOM        = regexp.MustCompile(`(?i)\boom\b|out of memory|oom-killer|cannot allocate memory`)
	fuzzReWorkerProgressLine = regexp.MustCompile(`(?i)^\[worker\]\s+phase=`)
)

func toASCIILower(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

func toASCIIUpper(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

func stripProgressCaseInsensitive(s string) string {
	if s == "" {
		return ""
	}
	var kept []string
	for line := range strings.SplitSeq(s, "\n") {
		if fuzzReWorkerProgressLine.MatchString(strings.TrimSpace(line)) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func FuzzNormalizeExitCode(f *testing.F) {
	f.Add(uint8(0), 0, uint8(0), "", "")
	f.Add(uint8(0), 1, uint8(0), "io error", "")
	f.Add(uint8(0), 3, uint8(1), "", "")
	f.Add(uint8(1), 2, uint8(2), "", "")
	f.Add(uint8(2), 2, uint8(1), "", "")
	f.Add(uint8(1), 137, uint8(0), "killed by oom-killer", "")
	f.Add(uint8(2), 137, uint8(1), "out of memory", "")
	f.Add(uint8(0), 130, uint8(0), "", "")
	f.Add(uint8(1), 143, uint8(0), "", "")
	f.Add(uint8(2), 0, uint8(1), "", "")
	f.Add(uint8(0), 0, uint8(2), "", "")
	f.Add(uint8(1), 4, uint8(0), "[worker] phase=compute\nprotocol: native error", "")
	f.Add(uint8(0), 4, uint8(0), "invalid parameter frame in program", "")
	f.Add(uint8(2), 4, uint8(0), "whitespace in /tmp/fibcolab-123", "")
	f.Add(uint8(2), 4, uint8(0), "author metadata", "")
	f.Add(uint8(2), 4, uint8(0), "AUTHENTICATION OR SCOPES INVALID", "")
	f.Add(uint8(0), 4, uint8(0), "memory error: requested 1 bytes", "")
	f.Add(uint8(3), 5, uint8(3), "unknown", "reason")

	engines := []string{
		domain.EngineCPU,
		domain.EngineGPU,
		domain.EngineColab,
		"unknown",
	}
	errOther := errors.New("other ctx error")

	f.Fuzz(func(t *testing.T, engineIdx uint8, exitCode int, ctxKind uint8, stderrText, jsonReason string) {
		engine := engines[int(engineIdx)%len(engines)]
		var ctxErr error
		switch ctxKind % 4 {
		case 1:
			ctxErr = context.Canceled
		case 2:
			ctxErr = context.DeadlineExceeded
		case 3:
			ctxErr = errOther
		}

		res := adapters.NormalizeExitCode(engine, exitCode, ctxErr, stderrText, jsonReason)

		if !fuzzValidEngineCodes[res] {
			t.Fatalf("result %q not in closed 13-code engine image", res)
		}
		if exitCode == 0 && ctxErr == nil && res != domain.ErrCodeOK {
			t.Fatalf("exit=0, ctxErr=nil returned %q, want OK", res)
		}
		if exitCode != 0 && res == domain.ErrCodeOK {
			t.Fatalf("exit=%d != 0 returned OK", exitCode)
		}
		if ctxErr != nil && res == domain.ErrCodeOK {
			t.Fatalf("ctxErr=%v != nil returned OK", ctxErr)
		}

		// Determinism.
		if res2 := adapters.NormalizeExitCode(engine, exitCode, ctxErr, stderrText, jsonReason); res2 != res {
			t.Fatalf("non-deterministic result: %q vs %q", res, res2)
		}

		// ASCII case-insensitivity (excluding case-sensitive [worker] phase= prefix stripping).
		if !fuzzReWorkerProgressLine.MatchString(strings.TrimSpace(stderrText)) && !strings.Contains(toASCIILower(stderrText), "[worker]") {
			resLower := adapters.NormalizeExitCode(engine, exitCode, ctxErr, toASCIILower(stderrText), toASCIILower(jsonReason))
			resUpper := adapters.NormalizeExitCode(engine, exitCode, ctxErr, toASCIIUpper(stderrText), toASCIIUpper(jsonReason))
			if resLower != resUpper {
				t.Fatalf("ASCII case-sensitivity mismatch: lower=%q upper=%q (stderr=%q reason=%q)", resLower, resUpper, stderrText, jsonReason)
			}
		}

		// 5-tier priority invariants.
		strippedLower := toASCIILower(stripProgressCaseInsensitive(stderrText) + " " + jsonReason)
		hasExplicitOOM := fuzzReExplicitOOM.MatchString(strippedLower)
		if !fuzzReWorkerProgressLine.MatchString(strings.TrimSpace(stderrText)) && !strings.Contains(toASCIILower(stderrText), "[worker]") {
			switch {
			case exitCode == 3:
				if res != domain.ErrCodeVerifyFailed {
					t.Fatalf("tier 2 exit=3 returned %q, want ERR_VERIFY_FAILED", res)
				}
			case (engine == domain.EngineGPU || engine == domain.EngineColab) && exitCode == 2:
				if res != domain.ErrCodeUsage {
					t.Fatalf("tier 2 %s exit=2 returned %q, want ERR_USAGE", engine, res)
				}
			case exitCode == 137 && hasExplicitOOM:
				if res != domain.ErrCodePreflightRAM {
					t.Fatalf("tier 2 exit=137+OOM returned %q, want ERR_PREFLIGHT_RAM", res)
				}
			case ctxErr != nil:
				wantCtx := domain.ErrCodeRuntimeIO
				if errors.Is(ctxErr, context.Canceled) {
					wantCtx = domain.ErrCodeCanceled
				} else if errors.Is(ctxErr, context.DeadlineExceeded) {
					wantCtx = domain.ErrCodeTimeout
				}
				if res != wantCtx {
					t.Fatalf("tier 3 ctxErr=%v returned %q, want %q", ctxErr, res, wantCtx)
				}
			case exitCode == 130 || exitCode == 143:
				if res != domain.ErrCodeCanceled {
					t.Fatalf("tier 4 exit=%d returned %q, want ERR_CANCELED", exitCode, res)
				}
			case exitCode == 137:
				if res != domain.ErrCodeRuntimeIO {
					t.Fatalf("tier 4 exit=137 without OOM returned %q, want ERR_RUNTIME_IO", res)
				}
			}
		}

		// Absence of known false positives on clean exit=4 without ctxErr.
		if exitCode == 4 && ctxErr == nil && jsonReason == "" {
			switch stderrText {
			case "param", "invalid parameter frame":
				if res == domain.ErrCodePreflightRAM {
					t.Fatalf("false positive ERR_PREFLIGHT_RAM on %q", stderrText)
				}
			case "whitespace", "whitespace in /tmp/fibcolab":
				if res == domain.ErrCodePreflightDisk {
					t.Fatalf("false positive ERR_PREFLIGHT_DISK on %q", stderrText)
				}
			case "[worker] phase=compute\nprotocol error":
				if res == domain.ErrCodeBinaryMissing {
					t.Fatalf("false positive ERR_BINARY_MISSING on %q", stderrText)
				}
			}
		}
	})
}

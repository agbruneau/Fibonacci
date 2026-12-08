package app

import (
	"bytes"
	"context"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/cli"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/testutil"
)

func computeFibForAppTest(t *testing.T, n uint64) *big.Int {
	t.Helper()
	calc, err := fibonacci.NewCalculator(&fibonacci.FastDoublingCalculator{})
	if err != nil {
		t.Fatalf("NewCalculator failed: %v", err)
	}
	res, err := calc.Calculate(context.Background(), nil, 0, n, fibonacci.Options{})
	if err != nil {
		t.Fatalf("Calculate(%d) failed: %v", n, err)
	}
	return res
}

// TestPresentAndExport_DeduplicatesDecimalConversion verifies that:
//   - `-d -c -o`, `-v -c -o`, and `-q -o` capture the already-formatted decimal
//     string in present() and pass it through to --output export without a
//     second conversion;
//   - `-d -o` without `-c` keeps present() in O(1) (formatted == "") for
//     unambiguous numbers and falls back + reuses the formatted string for
//     ambiguous 128-bit boundaries like 10^200 - 1 (PERF-12, ANOM-06).
func TestPresentAndExport_DeduplicatesDecimalConversion(t *testing.T) {
	t.Parallel()

	f100K := computeFibForAppTest(t, 100_000)
	f100KStr := f100K.String()
	ambiguous := new(big.Int).Sub(new(big.Int).Exp(big.NewInt(10), big.NewInt(200), nil), big.NewInt(1))
	ambiguousStr := ambiguous.String()

	cases := []struct {
		name               string
		n                  uint64
		val                *big.Int
		wantStr            string
		quiet              bool
		details            bool
		showValue          bool
		verbose            bool
		wantPresentNonVoid bool
	}{
		{
			name:      "details_and_calculate_with_output",
			n:         100_000,
			val:       f100K,
			wantStr:   f100KStr,
			details:   true,
			showValue: true,
			// Non-verbose -c now uses the O(1) TruncatedDecimalPreview, so
			// present() avoids materializing the full string; --output then
			// converts once when exporting.
			wantPresentNonVoid: false,
		},
		{
			name:               "verbose_calculate_with_output",
			n:                  100_000,
			val:                f100K,
			wantStr:            f100KStr,
			showValue:          true,
			verbose:            true,
			wantPresentNonVoid: true,
		},
		{
			name:               "quiet_with_output",
			n:                  100_000,
			val:                f100K,
			wantStr:            f100KStr,
			quiet:              true,
			wantPresentNonVoid: true,
		},
		{
			name:               "details_only_unambiguous_o1_with_output",
			n:                  100_000,
			val:                f100K,
			wantStr:            f100KStr,
			details:            true,
			showValue:          false,
			wantPresentNonVoid: false,
		},
		{
			name:               "details_only_ambiguous_fallback_reused_for_output",
			n:                  0,
			val:                ambiguous,
			wantStr:            ambiguousStr,
			details:            true,
			showValue:          false,
			wantPresentNonVoid: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			outPath := filepath.Join(t.TempDir(), "result.txt")
			app := &Application{
				Config: config.AppConfig{
					N:          tc.n,
					Quiet:      tc.quiet,
					Details:    tc.details,
					ShowValue:  tc.showValue,
					Verbose:    tc.verbose,
					OutputFile: outPath,
				},
				ErrWriter: &bytes.Buffer{},
			}
			outCfg := cli.OutputConfig{
				OutputFile: outPath,
				Quiet:      tc.quiet,
				Verbose:    tc.verbose,
				ShowValue:  tc.showValue,
			}

			// 1. Check present() directly to verify whether it produced a
			//    reusable base-10 string.
			resultsForPresent := []orchestration.CalculationResult{
				{Name: "fast", Result: tc.val, Duration: 5 * time.Millisecond},
			}
			var presentBuf bytes.Buffer
			code, formatted := app.present(resultsForPresent, &resultsForPresent[0], outCfg, &presentBuf)
			if code != apperrors.ExitSuccess {
				t.Fatalf("present() exit code = %d, want 0", code)
			}
			if tc.wantPresentNonVoid {
				if formatted != tc.wantStr {
					t.Fatalf("present() formatted len=%d, want %d", len(formatted), len(tc.wantStr))
				}
			} else if formatted != "" {
				t.Fatalf("present() formatted len=%d, want empty (O(1) path)", len(formatted))
			}

			// 2. Run full analyzeResultsWithOutput and verify exact exported file content.
			resultsForExport := []orchestration.CalculationResult{
				{Name: "fast", Result: tc.val, Duration: 5 * time.Millisecond},
			}
			var outBuf bytes.Buffer
			exitCode := app.analyzeResultsWithOutput(resultsForExport, outCfg, &outBuf)
			if exitCode != apperrors.ExitSuccess {
				t.Fatalf("analyzeResultsWithOutput exit code = %d, want 0", exitCode)
			}

			raw, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("failed to read exported file: %v", err)
			}
			content := string(raw)
			if !strings.Contains(content, "\n"+tc.wantStr+"\n") {
				t.Errorf("exported file does not contain exact decimal value (len=%d)", len(tc.wantStr))
			}
			if !tc.quiet && !strings.Contains(testutil.StripAnsiCodes(outBuf.String()), "Result saved to:") {
				t.Errorf("non-quiet output missing save confirmation:\n%s", outBuf.String())
			}
		})
	}
}

// TestPresent_DetailsOnlyO1AllocationsAtF1M verifies end-to-end through
// Application.present -> orchestration.AnalyzeComparisonResults ->
// capturingCLIResultPresenter -> cli.DisplayResultWithFormatted that `-d`
// without `-c`/`-v` runs in O(1) memory at F(1M) without allocating a full
// decimal string (PERF-12, ANOM-06).
func TestPresent_DetailsOnlyO1AllocationsAtF1M(t *testing.T) {
	f1M := computeFibForAppTest(t, 1_000_000)

	app := &Application{
		Config: config.AppConfig{
			N:         1_000_000,
			Details:   true,
			ShowValue: false,
		},
		ErrWriter: io.Discard,
	}
	outCfg := cli.OutputConfig{}
	results := []orchestration.CalculationResult{
		{Name: "fast", Result: f1M, Duration: 10 * time.Millisecond},
	}

	// Warm up pooled sciScratch once.
	code, formatted := app.present(results, &results[0], outCfg, io.Discard)
	if code != apperrors.ExitSuccess || formatted != "" {
		t.Fatalf("warm-up present() = (%d, len=%d), want (0, 0)", code, len(formatted))
	}

	benchRes := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = app.present(results, &results[0], outCfg, io.Discard)
		}
	})
	const maxO1BytesPerOp = 20 * 1024
	if got := benchRes.AllocedBytesPerOp(); got > maxO1BytesPerOp {
		t.Errorf("app.present(F(1M), -d without -c) allocated %d B/op, want <= %d B/op",
			got, maxO1BytesPerOp)
	}
}

package cli

import (
	"bytes"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/format"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/testutil"
)

// fastFibTest computes F(n) using big.Int fast doubling without importing
// internal/fibonacci, keeping test dependencies aligned with package cli's
// architectural boundary.
func fastFibTest(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a := big.NewInt(0)
	b := big.NewInt(1)
	t1 := new(big.Int)
	t2 := new(big.Int)
	t3 := new(big.Int)

	bit := uint64(1)
	for bit <= n>>1 {
		bit <<= 1
	}
	for ; bit > 0; bit >>= 1 {
		t1.Lsh(b, 1)
		t1.Sub(t1, a)
		t2.Mul(a, t1)
		t1.Mul(a, a)
		t3.Mul(b, b)
		t3.Add(t3, t1)

		if n&bit != 0 {
			a.Set(t3)
			b.Add(t2, t3)
		} else {
			a.Set(t2)
			b.Set(t3)
		}
	}
	return a
}

// TestDisplayResult_DetailsOnlyO1AtLargeN proves that --details without -c/-v
// resolves digit count and scientific notation in O(1) via
// orchestration.DecimalMetadata without materializing the full decimal string
// at F(100K) and F(1M) (PERF-12, ANOM-06).
func TestDisplayResult_DetailsOnlyO1AtLargeN(t *testing.T) {
	f100K := fastFibTest(100_000)
	f1M := fastFibTest(1_000_000)

	// Verify exact text parity against full decimal conversion at F(100K).
	wantStr100K := f100K.String()
	wantDigits100K := format.FormatNumberString(fmt.Sprintf("%d", len(wantStr100K)))
	wantSci100K := scientificNotation(wantStr100K)

	var buf bytes.Buffer
	returned := DisplayResultWithFormatted(f100K, 100_000, 10*time.Millisecond, false, true, false, &buf)
	if returned != "" {
		t.Fatalf("DisplayResultWithFormatted(-d without -c) returned non-empty formatted string (len=%d), want \"\"", len(returned))
	}
	out := testutil.StripAnsiCodes(buf.String())
	if !strings.Contains(out, "Number of digits      : "+wantDigits100K) {
		t.Errorf("details output missing exact digit count %s:\n%s", wantDigits100K, out)
	}
	if !strings.Contains(out, "Scientific notation    : "+wantSci100K) {
		t.Errorf("details output missing exact scientific notation %s:\n%s", wantSci100K, out)
	}

	// Verify exact text parity at F(1M) and tiny constant heap allocation
	// (f1M.String() allocates > 500 KiB for 208,988 digits; O(1) --details
	// allocates only a few kilobytes of header/indicator formatting strings).
	wantStr1M := f1M.String()
	wantDigits1M := format.FormatNumberString(fmt.Sprintf("%d", len(wantStr1M)))
	wantSci1M := scientificNotation(wantStr1M)

	buf.Reset()
	returned1M := DisplayResultWithFormatted(f1M, 1_000_000, 10*time.Millisecond, false, true, false, &buf)
	if returned1M != "" {
		t.Fatalf("DisplayResultWithFormatted(F(1M), -d without -c) returned len=%d, want \"\"", len(returned1M))
	}
	out1M := testutil.StripAnsiCodes(buf.String())
	if !strings.Contains(out1M, "Number of digits      : "+wantDigits1M) {
		t.Errorf("F(1M) details output missing exact digit count %s:\n%s", wantDigits1M, out1M)
	}
	if !strings.Contains(out1M, "Scientific notation    : "+wantSci1M) {
		t.Errorf("F(1M) details output missing exact scientific notation %s:\n%s", wantSci1M, out1M)
	}

	// Warm up pooled sciScratch before measuring per-call heap bytes.
	DisplayResult(f1M, 1_000_000, 10*time.Millisecond, false, true, false, io.Discard)
	benchRes := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			DisplayResult(f1M, 1_000_000, 10*time.Millisecond, false, true, false, io.Discard)
		}
	})
	const maxO1BytesPerOp = 16 * 1024
	if got := benchRes.AllocedBytesPerOp(); got > maxO1BytesPerOp {
		t.Errorf("DisplayResult(F(1M), details=true, showValue=false) allocated %d B/op, want <= %d B/op (full decimal conversion must not run)",
			got, maxO1BytesPerOp)
	}
}

// TestDisplayResult_DetailsFallbackWhenMetadataAmbiguous verifies that when
// orchestration.DecimalMetadata returns ok == false (e.g. 10^200 - 1 where the
// top-128-bit enclosure straddles a decade boundary), DisplayResultWithFormatted
// falls back to orchestration.FormatDecimal, prints exact metadata, and returns
// the materialized string so a subsequent --output export can reuse it
// (PERF-12, ANOM-06).
func TestDisplayResult_DetailsFallbackWhenMetadataAmbiguous(t *testing.T) {
	t.Parallel()

	ambiguous := new(big.Int).Sub(new(big.Int).Exp(big.NewInt(10), big.NewInt(200), nil), big.NewInt(1))
	if _, _, ok := orchestration.DecimalMetadata(ambiguous); ok {
		t.Fatal("precondition failed: expected DecimalMetadata(10^200-1) to return ok=false")
	}

	wantStr := ambiguous.String()
	var buf bytes.Buffer
	formatted := DisplayResultWithFormatted(ambiguous, 0, 0, false, true, false, &buf)
	if formatted != wantStr {
		t.Fatalf("fallback formatted string len=%d, want %d", len(formatted), len(wantStr))
	}

	out := testutil.StripAnsiCodes(buf.String())
	if !strings.Contains(out, "Number of digits      : 200") {
		t.Errorf("fallback details output missing digit count 200:\n%s", out)
	}
	if !strings.Contains(out, "Scientific notation    : 1.000000e+200") {
		t.Errorf("fallback details output missing scientific notation 1.000000e+200:\n%s", out)
	}
}

// TestDisplayResultWithFormatted_ShowValueAndDetails verifies that combining
// -d and -c without -v uses the O(1) truncated preview (formatted == "") while
// rendering both sections accurately, and that adding -v converts once and
// returns the full decimal string for --output reuse (PERF-12, ANOM-06).
func TestDisplayResultWithFormatted_ShowValueAndDetails(t *testing.T) {
	t.Parallel()

	f10K := fastFibTest(10_000)
	wantStr := f10K.String()

	var buf bytes.Buffer
	formatted := DisplayResultWithFormatted(f10K, 10_000, 5*time.Millisecond, false, true, true, &buf)
	if formatted != "" {
		t.Fatalf("truncated -d -c returned formatted string len=%d, want empty (O(1) preview)", len(formatted))
	}

	out := testutil.StripAnsiCodes(buf.String())
	if !strings.Contains(out, "--- Detailed result analysis ---") {
		t.Errorf("missing detailed analysis section:\n%s", out)
	}
	if !strings.Contains(out, "--- Calculated value ---") {
		t.Errorf("missing calculated value section:\n%s", out)
	}
	wantTrunc := wantStr[:DisplayEdges] + "..." + wantStr[len(wantStr)-DisplayEdges:]
	if !strings.Contains(out, wantTrunc) {
		t.Errorf("truncated preview mismatch: missing %s in:\n%s", wantTrunc, out)
	}
	if !strings.Contains(out, "Scientific notation    : "+scientificNotation(wantStr)) {
		t.Errorf("scientific notation mismatch:\n%s", out)
	}

	// Verbose -d -c -v materializes the full string once, streams comma-grouped
	// digits, and returns the raw decimal string for --output reuse.
	var verboseBuf bytes.Buffer
	verboseFormatted := DisplayResultWithFormatted(f10K, 10_000, 5*time.Millisecond, true, true, true, &verboseBuf)
	if verboseFormatted != wantStr {
		t.Fatalf("verbose returned formatted string len=%d, want %d", len(verboseFormatted), len(wantStr))
	}
	if !strings.Contains(testutil.StripAnsiCodes(verboseBuf.String()), ",") {
		t.Error("verbose output missing thousand separators")
	}

	// Nil guards must not panic.
	if got := DisplayResultWithFormatted(nil, 10, time.Millisecond, true, true, true, &bytes.Buffer{}); got != "" {
		t.Errorf("DisplayResultWithFormatted(nil) = %q, want empty", got)
	}
	if got := DisplayQuietResultWithFormatted(&bytes.Buffer{}, nil); got != "" {
		t.Errorf("DisplayQuietResultWithFormatted(nil) = %q, want empty", got)
	}
	if err := writeFormattedResult(&bytes.Buffer{}, nil, "", 10, time.Millisecond, "fast"); err == nil {
		t.Error("writeFormattedResult(nil) expected error, got nil")
	}

	// PrintExecutionMode with empty names must not panic.
	var modeBuf bytes.Buffer
	PrintExecutionMode(nil, &modeBuf)
	if modeBuf.Len() != 0 {
		t.Errorf("PrintExecutionMode(nil) wrote %q, want nothing", modeBuf.String())
	}
	if got := FormatDuration(42 * time.Microsecond); got != "42µs" {
		t.Errorf("FormatDuration(42µs) = %q, want 42µs", got)
	}
}

// TestWriteFormattedResultToFile_ReusesPreformattedString proves that when a
// non-empty pre-formatted string is supplied, writeFormattedResult writes it
// directly without re-converting result, and falls back to FormatDecimal when
// empty (PERF-12, ANOM-06).
func TestWriteFormattedResultToFile_ReusesPreformattedString(t *testing.T) {
	t.Parallel()

	t.Run("Reuses provided resultStr without re-formatting result", func(t *testing.T) {
		t.Parallel()
		const sentinel = "PREFORMATTED_SENTINEL_VALUE"
		var buf bytes.Buffer
		if err := writeFormattedResult(&buf, big.NewInt(55), sentinel, 10, time.Millisecond, "fast"); err != nil {
			t.Fatalf("writeFormattedResult failed: %v", err)
		}
		got := buf.String()
		for _, want := range []string{
			"# Bits: 6\n",
			fmt.Sprintf("# Digits: %d\n", len(sentinel)),
			"F(10) =\n" + sentinel + "\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("output missing %q:\n%s", want, got)
			}
		}
	})

	t.Run("Writes file and handles empty path no-op", func(t *testing.T) {
		t.Parallel()
		if err := WriteFormattedResultToFile(big.NewInt(55), "55", 10, time.Millisecond, "fast", OutputConfig{}); err != nil {
			t.Fatalf("empty OutputFile should be no-op, got %v", err)
		}

		outPath := filepath.Join(t.TempDir(), "formatted.txt")
		f1000 := fastFibTest(1000)
		wantStr := f1000.String()
		cfg := OutputConfig{OutputFile: outPath}
		if err := WriteFormattedResultToFile(f1000, wantStr, 1000, 2*time.Millisecond, "fast", cfg); err != nil {
			t.Fatalf("WriteFormattedResultToFile failed: %v", err)
		}
		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("ReadFile failed: %v", err)
		}
		content := string(raw)
		if !strings.Contains(content, fmt.Sprintf("# Digits: %d\n", len(wantStr))) {
			t.Errorf("missing Digits header:\n%s", content)
		}
		if !strings.Contains(content, "F(1000) =\n"+wantStr+"\n") {
			t.Errorf("missing exact body for F(1000)")
		}
	})

	t.Run("Surfaces write error on payload larger than 256 KiB buffer", func(t *testing.T) {
		t.Parallel()
		oversized := strings.Repeat("9", fileWriteBufferSize+1024)
		if err := writeFormattedResult(errWriter{}, big.NewInt(1), oversized, 1, 0, "fast"); err == nil {
			t.Error("writeFormattedResult must surface WriteString error on >256 KiB payload")
		}
		if err := writeLastDigits(errWriter{}, oversized, 1, 0); err == nil {
			t.Error("writeLastDigits must surface WriteString error on >256 KiB payload")
		}
	})
}

// TestDisplayQuietResultWithFormatted verifies quiet output formatting and
// returned string reuse for -q -o (PERF-12, ANOM-06).
func TestDisplayQuietResultWithFormatted(t *testing.T) {
	t.Parallel()

	f1000 := fastFibTest(1000)
	want := f1000.String()

	var buf bytes.Buffer
	got := DisplayQuietResultWithFormatted(&buf, f1000)
	if got != want {
		t.Errorf("returned string mismatch: len got=%d want=%d", len(got), len(want))
	}
	if buf.String() != want+"\n" {
		t.Errorf("written quiet output mismatch: len got=%d want=%d", buf.Len(), len(want)+1)
	}
}

type failAfterNWriter struct {
	remaining int
}

func (w *failAfterNWriter) Write(p []byte) (int, error) {
	if w.remaining <= 0 {
		return 0, io.ErrShortWrite
	}
	w.remaining--
	return len(p), nil
}

func TestDisplayWriteErrors(t *testing.T) {
	t.Parallel()

	f1000 := fastFibTest(1000)

	t.Run("WriteQuietResult surfaces first write error", func(t *testing.T) {
		t.Parallel()
		got, err := WriteQuietResult(errWriter{}, f1000)
		if err == nil {
			t.Fatal("WriteQuietResult(errWriter) expected error, got nil")
		}
		if got != f1000.String() {
			t.Errorf("WriteQuietResult still returns formatted string on write error: len=%d", len(got))
		}
	})

	t.Run("WriteQuietResult surfaces newline write error", func(t *testing.T) {
		t.Parallel()
		w := &failAfterNWriter{remaining: 1}
		if _, err := WriteQuietResult(w, f1000); err == nil {
			t.Fatal("WriteQuietResult expected newline write error, got nil")
		}
	})

	t.Run("WriteQuietResult handles nil", func(t *testing.T) {
		t.Parallel()
		got, err := WriteQuietResult(errWriter{}, nil)
		if err != nil || got != "" {
			t.Errorf("WriteQuietResult(nil) = (%q, %v), want (\"\", nil)", got, err)
		}
	})

	t.Run("displayCalculatedValue verbose surfaces write and flush errors", func(t *testing.T) {
		t.Parallel()
		// Failing immediately on header.
		if err := displayCalculatedValue(errWriter{}, "1234567890", 10, true); err == nil {
			t.Error("expected header write error")
		}
		// Header succeeds, buffered verbose flush fails.
		if err := displayCalculatedValue(&failAfterNWriter{remaining: 1}, "1234567890", 10, true); err == nil {
			t.Error("expected buffered verbose flush error")
		}
		// Header succeeds, streaming >256 KiB payload fails mid-stream in WriteNumberString.
		oversized := strings.Repeat("9", fileWriteBufferSize+1024)
		if err := displayCalculatedValue(&failAfterNWriter{remaining: 1}, oversized, 10, true); err == nil {
			t.Error("expected WriteNumberString streaming error")
		}
	})

	t.Run("WriteDisplayResult surfaces errors on header, details, and value", func(t *testing.T) {
		t.Parallel()
		if _, err := WriteDisplayResult(f1000, 1000, time.Millisecond, true, true, true, errWriter{}); err == nil {
			t.Error("expected header error")
		}
		if _, err := WriteDisplayResult(f1000, 1000, time.Millisecond, false, true, false, &failAfterNWriter{remaining: 1}); err == nil {
			t.Error("expected details analysis write error")
		}
		if _, err := WriteDisplayResult(f1000, 1000, time.Millisecond, false, false, true, &failAfterNWriter{remaining: 1}); err == nil {
			t.Error("expected truncated value write error")
		}
	})
}

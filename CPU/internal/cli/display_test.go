package cli

import (
	"bytes"
	"io"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/testutil"
)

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

func TestDisplayResult_O1AtLargeN(t *testing.T) {
	f100K := fastFibTest(100_000)
	f1M := fastFibTest(1_000_000)

	var buf bytes.Buffer
	if err := WriteDisplayResult(f100K, 100_000, 10*time.Millisecond, false, true, true, 7, &buf); err != nil {
		t.Fatalf("WriteDisplayResult F(100K): %v", err)
	}
	out := testutil.StripAnsiCodes(buf.String())
	if !strings.Contains(out, "Number of digits") || !strings.Contains(out, "Scientific notation") {
		t.Errorf("details output missing expected metadata:\n%s", out)
	}
	if !strings.Contains(out, "Indicators of interest") || !strings.Contains(out, "Parity") {
		t.Errorf("details output missing O(1) indicators:\n%s", out)
	}
	if strings.Contains(out, "Digital root") || strings.Contains(out, "Last 20 digits") {
		t.Errorf("details output must not contain removed O(n) base-10 indicators:\n%s", out)
	}

	// Verify O(1) allocation budget at F(1M) (no base-10 string conversion).
	if err := WriteDisplayResult(f1M, 1_000_000, 10*time.Millisecond, false, true, true, orchestration.DefaultScientificPrecision, io.Discard); err != nil {
		t.Fatalf("WriteDisplayResult F(1M): %v", err)
	}
	benchRes := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := WriteDisplayResult(f1M, 1_000_000, 10*time.Millisecond, false, true, true, orchestration.DefaultScientificPrecision, io.Discard); err != nil {
				b.Fatalf("WriteDisplayResult: %v", err)
			}
		}
	})
	const maxO1BytesPerOp = 16 * 1024
	if got := benchRes.AllocedBytesPerOp(); got > maxO1BytesPerOp {
		t.Errorf("WriteDisplayResult(F(1M)) allocated %d B/op, want <= %d B/op", got, maxO1BytesPerOp)
	}
}

func TestWriteDisplayResult_ZeroAndNilAndErrors(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if err := WriteDisplayResult(nil, 0, 0, false, true, true, 7, &buf); err != nil {
		t.Fatalf("nil result: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("nil result wrote %q, want empty", buf.String())
	}

	if err := WriteDisplayResult(big.NewInt(0), 0, 0, false, true, true, 7, &buf); err != nil {
		t.Fatalf("zero result: %v", err)
	}
	out := testutil.StripAnsiCodes(buf.String())
	if !strings.Contains(out, "F(0) = 0") || !strings.Contains(out, "Scientific notation     : 0") {
		t.Errorf("zero result output unexpected:\n%s", out)
	}

	// Write error propagation
	if err := WriteDisplayResult(big.NewInt(55), 10, time.Millisecond, false, true, true, 7, errWriter{}); err == nil {
		t.Error("expected write error from errWriter")
	}
}

func TestWriteFormattedOutput(t *testing.T) {
	t.Parallel()

	f100 := fastFibTest(100)

	t.Run("bin FIBC v1", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		if err := WriteFormattedOutput(&buf, f100, 100, config.FormatBin, 7); err != nil {
			t.Fatalf("WriteFormattedOutput bin: %v", err)
		}
		gotN, gotVal, err := fibc.ReadBigInt(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("fibc.ReadBigInt: %v", err)
		}
		if gotN != 100 || gotVal.Cmp(f100) != 0 {
			t.Fatalf("FIBC round-trip mismatch: n=%d", gotN)
		}
	})

	t.Run("sci precision", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		if err := WriteFormattedOutput(&buf, f100, 100, config.FormatSci, 1); err != nil {
			t.Fatalf("WriteFormattedOutput sci: %v", err)
		}
		if buf.String() != "4e+20\n" {
			t.Errorf("got %q, want %q", buf.String(), "4e+20\n")
		}
	})

	t.Run("none and nil", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		if err := WriteFormattedOutput(&buf, f100, 100, config.FormatNone, 7); err != nil || buf.Len() != 0 {
			t.Fatalf("none: err=%v len=%d", err, buf.Len())
		}
		if err := WriteFormattedOutput(&buf, nil, 0, config.FormatBin, 7); err != nil || buf.Len() != 0 {
			t.Fatalf("nil: err=%v len=%d", err, buf.Len())
		}
	})

	t.Run("write errors", func(t *testing.T) {
		t.Parallel()
		if err := WriteFormattedOutput(errWriter{}, f100, 100, config.FormatBin, 7); err == nil {
			t.Error("expected error for bin on errWriter")
		}
		if err := WriteFormattedOutput(errWriter{}, f100, 100, config.FormatSci, 7); err == nil {
			t.Error("expected error for sci on errWriter")
		}
	})
}

func TestStreamListOutputAndSummary(t *testing.T) {
	t.Parallel()

	terms := []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(1), big.NewInt(2), big.NewInt(3), big.NewInt(5)}

	t.Run("bin stream", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		emit, flush := StreamListOutput(&buf, config.FormatBin, 7)
		for i, v := range terms {
			if err := emit(uint64(i), v.Bits()); err != nil {
				t.Fatalf("emit(%d): %v", i, err)
			}
		}
		if err := flush(); err != nil {
			t.Fatalf("flush: %v", err)
		}
		r := bytes.NewReader(buf.Bytes())
		for i, want := range terms {
			n, got, err := fibc.ReadFrame(r)
			if err != nil || n != uint64(i) || got.Cmp(want) != 0 {
				t.Fatalf("frame %d mismatch: n=%d err=%v", i, n, err)
			}
		}
	})

	t.Run("sci stream", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		emit, flush := StreamListOutput(&buf, config.FormatSci, 7)
		for i, v := range terms {
			if err := emit(uint64(i), v.Bits()); err != nil {
				t.Fatalf("emit(%d): %v", i, err)
			}
		}
		if err := flush(); err != nil {
			t.Fatalf("flush: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if len(lines) != len(terms) || lines[0] != "0" || lines[5] != "5.000000e+00" {
			t.Errorf("unexpected sci lines: %q", lines)
		}
	})

	t.Run("none stream and summary", func(t *testing.T) {
		t.Parallel()
		emit, flush := StreamListOutput(io.Discard, config.FormatNone, 7)
		if emit != nil {
			t.Error("expected nil emit for FormatNone")
		}
		if err := flush(); err != nil {
			t.Fatalf("flush none: %v", err)
		}
		var out bytes.Buffer
		DisplayListSummary(&out, config.ListSpec{IsRange: true, Start: 0, End: 5}, 6, time.Millisecond, config.FormatNone)
		if !strings.Contains(testutil.StripAnsiCodes(out.String()), "0..5") {
			t.Errorf("summary missing range: %s", out.String())
		}
		out.Reset()
		DisplayListSummary(&out, config.ListSpec{IsRange: false, Indices: []uint64{1, 10}}, 2, 0, config.FormatSci)
		if !strings.Contains(testutil.StripAnsiCodes(out.String()), "arbitrary list") {
			t.Errorf("summary missing arbitrary list: %s", out.String())
		}
	})

	t.Run("presenter precision", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		p := CLIResultPresenter{Precision: 3}
		p.PresentResult(orchestration.CalculationResult{Name: "Fast", Result: big.NewInt(55), Duration: time.Millisecond}, 10, false, true, true, &out)
		if !strings.Contains(testutil.StripAnsiCodes(out.String()), "5.50e+01") {
			t.Errorf("expected 3-digit scientific 5.50e+01, got:\n%s", out.String())
		}
	})
}

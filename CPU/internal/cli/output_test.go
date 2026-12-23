package cli

import (
	"bytes"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/config"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
	"github.com/agbruneau/Fib/CPU/internal/metrics"
)

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriteMetadataReport_FailingWriter(t *testing.T) {
	t.Parallel()
	if err := writeMetadataReport(errWriter{}, big.NewInt(55), 10, 100*time.Millisecond, "fast", 7); err == nil {
		t.Fatal("writeMetadataReport must surface write errors, got nil")
	}
}

func TestWriteResultToFile(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	t.Run("default metadata report", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(tmpDir, "result.txt")
		err := WriteResultToFile(big.NewInt(55), 10, 100*time.Millisecond, "fast", OutputConfig{
			OutputFile: path,
			Format:     config.FormatNone,
			Precision:  7,
		})
		if err != nil {
			t.Fatalf("WriteResultToFile: %v", err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		s := string(raw)
		for _, want := range []string{"# N: 10", "# Bits: 6", "# Digits: 2", "# Scientific: 5.500000e+01", "F(10) ≈ 5.500000e+01"} {
			if !strings.Contains(s, want) {
				t.Errorf("metadata file missing %q:\n%s", want, s)
			}
		}
	})

	t.Run("binary FIBC v1 file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(tmpDir, "nested", "result.fibc")
		val := big.NewInt(55)
		err := WriteResultToFile(val, 10, 100*time.Millisecond, "fast", OutputConfig{
			OutputFile: path,
			Format:     config.FormatBin,
		})
		if err != nil {
			t.Fatalf("WriteResultToFile bin: %v", err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		gotN, gotVal, err := fibc.ReadBigInt(bytes.NewReader(raw))
		if err != nil || gotN != 10 || gotVal.Cmp(val) != 0 {
			t.Fatalf("FIBC file round-trip mismatch: n=%d err=%v", gotN, err)
		}
	})

	t.Run("scientific file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(tmpDir, "result.sci")
		err := WriteResultToFile(big.NewInt(55), 10, 100*time.Millisecond, "fast", OutputConfig{
			OutputFile: path,
			Format:     config.FormatSci,
			Precision:  4,
		})
		if err != nil {
			t.Fatalf("WriteResultToFile sci: %v", err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(raw) != "5.500e+01\n" {
			t.Errorf("sci file = %q, want %q", string(raw), "5.500e+01\n")
		}
	})

	t.Run("zero value metadata", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(tmpDir, "zero.txt")
		if err := WriteResultToFile(big.NewInt(0), 0, 0, "fast", OutputConfig{OutputFile: path}); err != nil {
			t.Fatalf("zero file: %v", err)
		}
		raw, _ := os.ReadFile(path)
		if !strings.Contains(string(raw), "F(0) = 0\n") {
			t.Errorf("zero metadata unexpected:\n%s", string(raw))
		}
	})

	t.Run("empty path and nil result", func(t *testing.T) {
		t.Parallel()
		if err := WriteResultToFile(big.NewInt(1), 1, 0, "fast", OutputConfig{}); err != nil {
			t.Errorf("empty OutputFile should be no-op, got %v", err)
		}
		if err := WriteResultToFile(nil, 1, 0, "fast", OutputConfig{OutputFile: filepath.Join(tmpDir, "nil.txt")}); err == nil {
			t.Error("nil result with non-empty path must fail")
		}
	})
}

type failOnNthWrite struct {
	failAt int
	calls  int
}

func (w *failOnNthWrite) Write(p []byte) (int, error) {
	w.calls++
	if w.calls >= w.failAt {
		return 0, errors.New("write error")
	}
	return len(p), nil
}

func TestWriteOutputFileAndDisplayIndicatorsCoverage(t *testing.T) {
	t.Parallel()

	// writeOutputFile empty path is a no-op.
	if err := writeOutputFile("", func(io.Writer) error { return errors.New("must not run") }); err != nil {
		t.Fatalf("writeOutputFile empty path: got %v, want nil", err)
	}

	// writeOutputFile cleans up temp file on callback failure and does not create target.
	tmpDir := t.TempDir()
	failPath := filepath.Join(tmpDir, "should-not-exist.out")
	boom := errors.New("callback failed")
	if err := writeOutputFile(failPath, func(io.Writer) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("writeOutputFile callback failure: got %v, want %v", err, boom)
	}
	if _, err := os.Stat(failPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("target file should not exist after failed write, stat err=%v", err)
	}

	// writeOutputFile rejects impossible parent directory (existing regular file).
	blocker := filepath.Join(tmpDir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if err := writeOutputFile(filepath.Join(blocker, "child.out"), func(io.Writer) error { return nil }); err == nil {
		t.Fatal("expected error when parent directory is a regular file")
	}

	// displayIndicators: even and odd parity + error propagation on each Fprintf call.
	for _, isEven := range []bool{true, false} {
		ind := &metrics.Indicators{
			BitsPerSecond:        1e6,
			DigitsPerSecond:      3e5,
			DoublingSteps:        20,
			StepsPerSecond:       1000,
			GoldenRatioDeviation: 0.0012,
			IsEven:               isEven,
		}
		var buf bytes.Buffer
		if err := displayIndicators(&buf, ind); err != nil {
			t.Fatalf("displayIndicators(isEven=%v): %v", isEven, err)
		}
		wantParity := "odd"
		if isEven {
			wantParity = "even"
		}
		if !strings.Contains(buf.String(), wantParity) {
			t.Errorf("displayIndicators missing parity %q:\n%s", wantParity, buf.String())
		}
		for failAt := 1; failAt <= 6; failAt++ {
			if err := displayIndicators(&failOnNthWrite{failAt: failAt}, ind); err == nil {
				t.Errorf("displayIndicators should fail when write #%d errors", failAt)
			}
		}
	}

	// formatThreshold disabled + PrintExecutionMode empty slice.
	if got := formatThreshold(config.ThresholdDisabled); got != "disabled" {
		t.Errorf("formatThreshold(disabled) = %q, want \"disabled\"", got)
	}
	var emptyBuf bytes.Buffer
	PrintExecutionMode(nil, &emptyBuf)
	if emptyBuf.Len() != 0 {
		t.Errorf("PrintExecutionMode(nil) wrote %q, want empty", emptyBuf.String())
	}
}

func TestWriteListToFile(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	path := filepath.Join(tmpDir, "list.fibc")
	err := WriteListToFile(path, config.FormatNone, 7, func(emit func(uint64, []big.Word) error) error {
		if err := emit(0, nil); err != nil {
			return err
		}
		return emit(1, big.NewInt(1).Bits())
	})
	if err != nil {
		t.Fatalf("WriteListToFile: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	r := bytes.NewReader(raw)
	n0, v0, err := fibc.ReadFrame(r)
	if err != nil || n0 != 0 || v0.Sign() != 0 {
		t.Fatalf("frame 0: n=%d err=%v", n0, err)
	}
	n1, v1, err := fibc.ReadFrame(r)
	if err != nil || n1 != 1 || v1.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("frame 1: n=%d err=%v", n1, err)
	}
}

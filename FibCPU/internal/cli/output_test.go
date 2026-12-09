package cli

import (
	"bytes"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibc"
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

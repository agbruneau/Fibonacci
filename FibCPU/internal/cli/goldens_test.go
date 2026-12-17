package cli

import (
	"bytes"
	"math/big"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/testutil"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

func TestDisplayResult_Golden(t *testing.T) {
	ui.InitTheme(false)

	tests := []struct {
		name      string
		result    *big.Int
		n         uint64
		duration  time.Duration
		verbose   bool
		details   bool
		showValue bool
		expected  string
	}{
		{
			name:      "Simple Result",
			result:    big.NewInt(55),
			n:         10,
			duration:  1 * time.Millisecond,
			verbose:   false,
			details:   false,
			showValue: true,
			expected:  "Result binary size: 6 bits.\n\n--- Calculated value ---\nF(10) ≈ 5.500000e+01 (6 bits)\n",
		},
		{
			name:      "Detailed Result",
			result:    big.NewInt(55),
			n:         10,
			duration:  0,
			verbose:   false,
			details:   true,
			showValue: false,
			expected:  "Result binary size: 6 bits.\n\n--- Detailed result analysis ---\nCalculation time        : < 1µs\nNumber of digits        : 2\nScientific notation     : 5.500000e+01\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteDisplayResult(tt.result, tt.n, tt.duration, tt.verbose, tt.details, tt.showValue, config.DefaultPrecision, &buf); err != nil {
				t.Fatalf("WriteDisplayResult(%s): %v", tt.name, err)
			}
			got := testutil.StripAnsiCodes(buf.String())

			if got != tt.expected {
				t.Errorf("Golden mismatch for %s.\nWant:\n%q\nGot:\n%q", tt.name, tt.expected, got)
			}
		})
	}
}

func TestWriteFormattedOutput_SciGolden(t *testing.T) {
	ui.InitTheme(false)
	var buf bytes.Buffer
	if err := WriteFormattedOutput(&buf, big.NewInt(12345), 0, config.FormatSci, 7); err != nil {
		t.Fatalf("WriteFormattedOutput: %v", err)
	}
	expected := "1.234500e+04\n"
	if buf.String() != expected {
		t.Errorf("Golden mismatch sci. Want %q, Got %q", expected, buf.String())
	}
}

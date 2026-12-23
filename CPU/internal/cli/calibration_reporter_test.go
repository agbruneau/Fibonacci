package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/calibration"
	"github.com/agbruneau/Fib/CPU/internal/ui"
)

func TestCalibrationReporter(t *testing.T) {
	t.Parallel()
	ui.InitTheme(true)

	var buf bytes.Buffer
	rep := NewCalibrationReporter(&buf)
	if rep == nil {
		t.Fatal("NewCalibrationReporter returned nil")
	}

	rep.Notice("calibrated threshold=%d", 220000)
	rep.Warning("profile stale (%s)", "7d")
	rep.Error("calibration failed: %s", "timeout")

	results := []calibration.PassResult{
		{Threshold: -1, Duration: 0, Err: nil},
		{Threshold: 16384, Duration: 250 * time.Microsecond, Err: nil},
		{Threshold: 65536, Duration: 5 * time.Millisecond, Err: errors.New("canceled")},
	}
	rep.Summary(results, 16384)

	out := buf.String()
	for _, want := range []string{
		"calibrated threshold=220000",
		"Warning: profile stale (7d)",
		"Error: calibration failed: timeout",
		"--- Calibration Summary ---",
		"Sequential",
		"< 1µs",
		"16384 bits",
		"(Optimal)",
		"65536 bits",
		"N/A",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("CalibrationReporter output missing %q:\n%s", want, out)
		}
	}
}

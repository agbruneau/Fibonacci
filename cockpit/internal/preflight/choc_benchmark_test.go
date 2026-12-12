package preflight_test

import (
	"net/http"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestBenchmarkChocPresetAndShortScales(t *testing.T) {
	t.Parallel()

	// 1. Scale shorthand parsing.
	for _, tc := range []struct {
		raw       string
		wantN     uint64
		wantCanon string
	}{
		{"100K", 100_000, "100000"},
		{"1m", 1_000_000, "1000000"},
		{"10M", 10_000_000, "10000000"},
		{"1B", 1_000_000_000, "1000000000"},
		{"100000", 100_000, "100000"},
	} {
		n, canon, err := preflight.ParseBenchmarkScale(tc.raw)
		if err != nil || n != tc.wantN || canon != tc.wantCanon {
			t.Errorf("ParseBenchmarkScale(%q) = (%d, %q, %v), want (%d, %q, nil)",
				tc.raw, n, canon, err, tc.wantN, tc.wantCanon)
		}
	}
	for _, bad := range []string{"", "1.5M", "-100K", "10G", "1e6", "99999999999999999B"} {
		if _, _, err := preflight.ParseBenchmarkScale(bad); err == nil {
			t.Errorf("ParseBenchmarkScale(%q) expected error, got nil", bad)
		}
	}

	// 2. Preset expansion.
	chocScales, err := preflight.ExpandBenchmarkPreset("choc")
	if err != nil || len(chocScales) != 3 || chocScales[0] != "100000" || chocScales[1] != "1000000" || chocScales[2] != "10000000" {
		t.Fatalf("ExpandBenchmarkPreset(choc) = (%v, %v)", chocScales, err)
	}
	if _, err := preflight.ExpandBenchmarkPreset("unknown"); err == nil {
		t.Fatalf("ExpandBenchmarkPreset(unknown) expected error")
	}

	// 3. EvaluateBenchmark accepts choc short scales & pedagogical local targets at 0 CU without override_warnings.
	env := readyEnv(15400, "44238162944", true)
	cfg := config.DefaultConfig()
	resChoc := preflight.EvaluateBenchmark(preflight.BenchmarkPreflightInput{
		Scales: []string{"100K", "1M", "10M"},
		Targets: []runner.TargetID{
			runner.PolyPy,
			runner.PolyTS,
			runner.FibCPUMatrix,
			runner.FibCPUFFT,
			runner.FibCPUFast,
			runner.PolyRust,
		},
	}, env, cfg, 0)
	if !resChoc.OK {
		t.Fatalf("expected choc benchmark preflight OK, got %+v", resChoc)
	}

	// 4. Guardrail preserved: poly:py above 10M (e.g. "100M") still requires override_warnings=true.
	resAbove10M := preflight.EvaluateBenchmark(preflight.BenchmarkPreflightInput{
		Scales:  []string{"100K", "1M", "100M"},
		Targets: []runner.TargetID{runner.PolyPy, runner.FibCPUFast},
	}, env, cfg, 0)
	if resAbove10M.OK || resAbove10M.HTTPStatus != http.StatusUnprocessableEntity ||
		resAbove10M.Error == nil || resAbove10M.Error.Error.Code != config.ErrWarningConfirmRequired {
		t.Fatalf("expected 422 ERR_WARNING_CONFIRM_REQUIRED for poly:py at 100M, got %+v", resAbove10M)
	}

	// 5. SEC-CU-01 preserved: Colab targets remain forbidden by default (0 CU).
	resColab := preflight.EvaluateBenchmark(preflight.BenchmarkPreflightInput{
		Scales:  []string{"100K", "1M"},
		Targets: []runner.TargetID{config.TargetColabCudaNTT},
	}, env, cfg, 0)
	if resColab.OK || resColab.HTTPStatus != http.StatusForbidden ||
		resColab.Error == nil || resColab.Error.Error.Code != config.ErrColabDisabled {
		t.Fatalf("expected 403 ERR_COLAB_DISABLED, got %+v", resColab)
	}
}

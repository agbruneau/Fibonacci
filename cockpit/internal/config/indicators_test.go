package config_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestComputeIndicatorsO1ExactQ64AndJSONContract(t *testing.T) {
	t.Parallel()

	ind := config.ComputeIndicatorsO1(1_000_000, 694_241, 2.5)
	if ind.EstimatedDigits != 208_988 {
		t.Fatalf("EstimatedDigits(1M) = %d, want 208988", ind.EstimatedDigits)
	}
	if ind.DoublingSteps != 20 {
		t.Fatalf("DoublingSteps(1M) = %d, want 20", ind.DoublingSteps)
	}
	if ind.NMod3Even {
		t.Fatalf("F(1M) must be odd (1_000_000 %% 3 != 0)")
	}
	if ind.GoldenRatioDeviation <= 0 || ind.GoldenRatioDeviation > 1e-4 {
		t.Fatalf("unexpected GoldenRatioDeviation = %g", ind.GoldenRatioDeviation)
	}
	if math.Abs(ind.BitsPerSec-694_241/0.0025) > 1e-3 {
		t.Fatalf("BitsPerSec = %v, want %v", ind.BitsPerSec, 694_241/0.0025)
	}
	if math.Abs(ind.DigitsPerSec-208_988/0.0025) > 1e-3 {
		t.Fatalf("DigitsPerSec = %v, want %v", ind.DigitsPerSec, 208_988/0.0025)
	}
	if math.Abs(ind.StepsPerSec-20/0.0025) > 1e-3 {
		t.Fatalf("StepsPerSec = %v, want %v", ind.StepsPerSec, 20/0.0025)
	}

	if !config.ComputeIndicatorsO1(9, 6, 1.0).NMod3Even {
		t.Fatalf("F(9)=34 must have n_mod_3_even=true")
	}

	raw, err := json.Marshal(ind)
	if err != nil {
		t.Fatalf("marshal IndicatorsO1: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal IndicatorsO1: %v", err)
	}
	for _, key := range []string{
		"estimated_digits",
		"golden_ratio_deviation",
		"n_mod_3_even",
		"doubling_steps",
		"bits_per_sec",
		"digits_per_sec",
		"steps_per_sec",
	} {
		if _, ok := m[key]; !ok {
			t.Errorf("JSON contract missing key %q in %s", key, string(raw))
		}
	}
}

func TestAttachIndicatorsO1Behavior(t *testing.T) {
	t.Parallel()

	cms := 4.0
	res := config.TargetExecutionResult{
		TargetID:  runner.PolyRust,
		Status:    config.JobStateSucceeded,
		Bitlen:    "694241",
		ComputeMS: &cms,
		WallMS:    10.0,
	}
	config.AttachIndicatorsO1(&res, "1000000")
	if res.IndicatorsO1 == nil {
		t.Fatalf("expected IndicatorsO1 attached on succeeded result")
	}
	if res.IndicatorsO1.EstimatedDigits != 208_988 {
		t.Fatalf("EstimatedDigits = %d, want 208988", res.IndicatorsO1.EstimatedDigits)
	}
	// Must use ComputeMS (4 ms) when positive.
	if math.Abs(res.IndicatorsO1.BitsPerSec-694_241/0.004) > 1e-3 {
		t.Fatalf("BitsPerSec = %v, expected ComputeMS-based throughput", res.IndicatorsO1.BitsPerSec)
	}

	// Fallback to WallMS when ComputeMS is nil.
	wallOnly := config.TargetExecutionResult{
		TargetID: runner.PolyPy,
		Status:   config.JobStateSucceeded,
		Bitlen:   "694241",
		WallMS:   20.0,
	}
	config.AttachIndicatorsO1(&wallOnly, "1000000")
	if wallOnly.IndicatorsO1 == nil || math.Abs(wallOnly.IndicatorsO1.BitsPerSec-694_241/0.020) > 1e-3 {
		t.Fatalf("expected WallMS fallback throughput, got %+v", wallOnly.IndicatorsO1)
	}

	// Must skip failed results or bitlen == 0.
	failed := config.TargetExecutionResult{Status: config.JobStateFailed, Bitlen: "694241"}
	config.AttachIndicatorsO1(&failed, "1000000")
	if failed.IndicatorsO1 != nil {
		t.Fatalf("failed result must not get IndicatorsO1")
	}
	zeroBit := config.TargetExecutionResult{Status: config.JobStateSucceeded, Bitlen: "0"}
	config.AttachIndicatorsO1(&zeroBit, "0")
	if zeroBit.IndicatorsO1 != nil {
		t.Fatalf("bitlen=0 result must not get IndicatorsO1")
	}
}

func TestCloneEnvProvenanceDeepCopy(t *testing.T) {
	t.Parallel()

	orig := &config.EnvProvenance{
		HostOS:       "windows",
		HostArch:     "amd64",
		CPUModel:     "AMD Ryzen 9",
		CPUCores:     16,
		RAMGiB:       64.0,
		GPUName:      "RTX 5080",
		GPUVRAMMiB:   16303,
		GitCommit:    "abc1234",
		GitDirty:     true,
		StaleTargets: []string{"fibcpu:fast"},
		Toolchains:   map[string]string{"go": "go1.26.0"},
	}
	cp := config.CloneEnvProvenance(orig)
	cp.StaleTargets[0] = "mutated"
	cp.Toolchains["go"] = "mutated"

	if orig.StaleTargets[0] != "fibcpu:fast" || orig.Toolchains["go"] != "go1.26.0" {
		t.Fatalf("CloneEnvProvenance did not deep-copy slices/maps: %+v", orig)
	}
	if config.CloneEnvProvenance(nil) != nil {
		t.Fatalf("CloneEnvProvenance(nil) must return nil")
	}
}

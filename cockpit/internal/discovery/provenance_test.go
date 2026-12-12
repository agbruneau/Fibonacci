package discovery_test

import (
	"slices"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestBuildEnvProvenanceFromCachedSnapshot(t *testing.T) {
	t.Parallel()

	snap := discovery.EnvSnapshot{
		HostOS:   "linux",
		HostArch: "amd64",
		CPUModel: "Intel Core i9-14900K",
		CPUCores: 24,
		RAMGiB:   63.5,
		GPU: &discovery.GPUStaticInfo{
			Name:         "NVIDIA RTX 5080",
			Driver:       "572.16",
			VRAMTotalMiB: 16303,
			VRAMFreeMiB:  15000,
			FP64Ratio:    64,
		},
		Toolchains: []discovery.ToolchainStatus{
			{Name: "go", Version: "go version go1.26.0 linux/amd64", Available: true},
			{Name: "rustc", Version: "rustc 1.85.0", Available: true},
			{Name: "zstd", Version: "", Available: false},
		},
		Targets: []discovery.TargetStatus{
			{Info: runner.TargetInfo{ID: runner.PolyRust}, State: discovery.StateStale},
			{Info: runner.TargetInfo{ID: runner.FibCPUFast}, State: discovery.StateStale},
			{Info: runner.TargetInfo{ID: runner.PolyGo}, State: discovery.StateReady},
		},
	}

	prov := discovery.BuildEnvProvenance(snap, "deadbeef", true)
	if prov == nil {
		t.Fatalf("expected non-nil EnvProvenance")
	}
	if prov.HostOS != "linux" || prov.HostArch != "amd64" {
		t.Fatalf("unexpected host: %s/%s", prov.HostOS, prov.HostArch)
	}
	if prov.CPUModel != "Intel Core i9-14900K" || prov.CPUCores != 24 || prov.RAMGiB != 63.5 {
		t.Fatalf("unexpected CPU/RAM: %+v", prov)
	}
	if prov.GPUName != "NVIDIA RTX 5080" || prov.GPUVRAMMiB != 16303 {
		t.Fatalf("unexpected GPU: %+v", prov)
	}
	if prov.GitCommit != "deadbeef" || !prov.GitDirty {
		t.Fatalf("unexpected git provenance: %+v", prov)
	}
	wantStale := []string{"fibcpu:fast", "poly:rust"}
	if !slices.Equal(prov.StaleTargets, wantStale) {
		t.Fatalf("StaleTargets = %v, want %v", prov.StaleTargets, wantStale)
	}
	if len(prov.Toolchains) != 2 || prov.Toolchains["go"] != "go version go1.26.0 linux/amd64" || prov.Toolchains["rustc"] != "rustc 1.85.0" {
		t.Fatalf("unexpected Toolchains: %+v", prov.Toolchains)
	}
}

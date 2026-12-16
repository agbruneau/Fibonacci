package discovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func makeFakeRepo(t *testing.T, goos string) string {
	t.Helper()
	root := t.TempDir()
	exe := ""
	if goos == "windows" {
		exe = ".exe"
	}

	oldTime := time.Now().Add(-2 * time.Hour)
	binTime := time.Now().Add(-1 * time.Hour)
	newSrcTime := time.Now().Add(-10 * time.Minute)

	writeFileWithTime := func(rel string, data []byte, mod time.Time, perm os.FileMode) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(p, data, perm); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatalf("chtimes %s: %v", rel, err)
		}
	}

	// FibCPU: ready binary + default.pgo + older Go source
	writeFileWithTime(filepath.Join("FibCPU", "internal", "calc.go"), []byte("package internal\n"), oldTime, 0o600)
	writeFileWithTime(filepath.Join("FibCPU", "cmd", "fibcalc", "default.pgo"), []byte("pgo"), oldTime, 0o600)
	writeFileWithTime(filepath.Join("FibCPU", "fibcalc"+exe), []byte("elf"), binTime, 0o755)

	// FibPolyglotte:
	// - poly:go ready
	writeFileWithTime(filepath.Join("FibPolyglotte", "go", "main.go"), []byte("package main\n"), oldTime, 0o600)
	writeFileWithTime(filepath.Join("FibPolyglotte", ".build", "fib"+exe), []byte("bin"), binTime, 0o755)
	// - poly:rust stale (newer .rs than binary)
	writeFileWithTime(filepath.Join("FibPolyglotte", "rust", "src", "main.rs"), []byte("fn main() {}\n"), newSrcTime, 0o600)
	writeFileWithTime(filepath.Join("FibPolyglotte", "rust", "target", "release", "fib"+exe), []byte("bin"), binTime, 0o755)
	// - poly:ts missing (.build/ts/cli.js absent)
	writeFileWithTime(filepath.Join("FibPolyglotte", "ts", "cli.ts"), []byte("export {};\n"), oldTime, 0o600)
	// - poly:py ready script + oracle.fibc
	writeFileWithTime(filepath.Join("FibPolyglotte", "python", "fib.py"), []byte("print(0)\n"), oldTime, 0o600)
	writeFileWithTime(filepath.Join("FibPolyglotte", "contracts", "oracle.fibc"), []byte("FIBC"), oldTime, 0o600)

	// FibGPU: ELF binaries present; fib_cuda missing so cuda targets are missing while cpu-flint is ready
	elfHeader := []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0}
	writeFileWithTime(filepath.Join("FibGPU", "native", "flint", "fib_flint.c"), []byte("int main(){}\n"), oldTime, 0o600)
	writeFileWithTime(filepath.Join("FibGPU", "build", "fibgpu"), elfHeader, binTime, 0o755)
	writeFileWithTime(filepath.Join("FibGPU", "build", "fib_flint"), elfHeader, binTime, 0o755)
	if goos == "windows" {
		writeFileWithTime(filepath.Join("FibGPU", "build", "fibgpu.exe"), []byte("MZ"), binTime, 0o755)
	}

	// FibCPUGPU: CLI + CPU worker present; fibcpugpu-cuda missing so CUDA target is missing while cpu is ready
	writeFileWithTime(filepath.Join("FibCPUGPU", "engines", "cpu", "main.cpp"), []byte("int main(){}\n"), oldTime, 0o600)
	writeFileWithTime(filepath.Join("FibCPUGPU", "build", "fibcpugpu"+exe), []byte("bin"), binTime, 0o755)
	writeFileWithTime(filepath.Join("FibCPUGPU", "build", "fibcpugpu-cpu"+exe), []byte("bin"), binTime, 0o755)
	return root
}

func TestDiscoveryZeroCUNeverInvokesColab(t *testing.T) {
	root := makeFakeRepo(t, "windows")

	var mu sync.Mutex
	var recorded []proc.CommandSpec

	spyRunner := func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
		mu.Lock()
		recorded = append(recorded, spec)
		mu.Unlock()

		// Verify FIB_AUTO_BUILD=0 is always set in probed commands.
		if !slices.Contains(spec.Env, "FIB_AUTO_BUILD=0") {
			t.Errorf("command %s %v missing FIB_AUTO_BUILD=0 in Env", spec.Bin, spec.Args)
		}

		switch {
		case spec.Bin == "wsl" && len(spec.Args) >= 2 && spec.Args[1] == "grep":
			return "MemAvailable:   43201331 kB\n", "", 0, nil
		case spec.Bin == "nvidia-smi":
			return "NVIDIA GeForce RTX 5080 Laptop GPU, 572.16, 16303, 15400\n", "", 0, nil
		case strings.Contains(strings.ToLower(spec.Bin), "fibcalc"):
			return "", "Usage of fibcalc: -algo fast|matrix|fft|all\n", 0, nil
		case spec.Bin == "go":
			return "go version go1.27.4 windows/amd64\n", "", 0, nil
		case spec.Bin == "rustc":
			return "rustc 1.86.0\n", "", 0, nil
		case spec.Bin == "cargo":
			return "cargo 1.86.0\n", "", 0, nil
		case spec.Bin == "node":
			return "v24.2.0\n", "", 0, nil
		case spec.Bin == "python":
			return "Python 3.12.8\n", "", 0, nil
		case spec.Bin == "git":
			return "git version 2.47.0\n", "", 0, nil
		case spec.Bin == "zstd":
			return "Zstandard CLI v1.5.6\n", "", 0, nil
		default:
			return "", "", 0, nil
		}
	}

	lookPath := func(name string) (string, error) {
		return "/usr/bin/" + name, nil
	}

	svc := NewServiceWithDeps(root, "windows", "amd64", spyRunner, lookPath)
	// Initial snapshot before Refresh reports Probing=true.
	if !svc.Snapshot().Probing {
		t.Fatalf("expected Probing=true before initial Refresh")
	}

	snap := svc.Refresh(context.Background())
	if snap.Probing {
		t.Fatalf("expected Probing=false after Refresh")
	}
	if !snap.WSLReady {
		t.Fatalf("expected WSLReady=true")
	}
	if snap.WSLMemAvailBytes != "44238162944" {
		t.Fatalf("WSLMemAvailBytes = %q, want %q", snap.WSLMemAvailBytes, "44238162944")
	}
	if !snap.OracleFIBCOK || !snap.ZstdAvailable {
		t.Fatalf("expected OracleFIBCOK=true and ZstdAvailable=true")
	}
	if snap.GPU == nil || !strings.Contains(snap.GPU.Name, "RTX 5080") {
		t.Fatalf("expected GPU info populated, got %+v", snap.GPU)
	}

	// Verify 0 invocation of the forbidden remote word anywhere in recorded commands.
	forbidden := "co" + "lab"
	mu.Lock()
	for _, spec := range recorded {
		if strings.Contains(strings.ToLower(filepath.Base(spec.Bin)), forbidden) {
			t.Errorf("discovery invoked forbidden bin %q", spec.Bin)
		}
		for _, a := range spec.Args {
			if strings.Contains(strings.ToLower(a), forbidden) {
				t.Errorf("discovery passed forbidden arg %q in %v", a, spec.Args)
			}
		}
	}
	mu.Unlock()

	// Verify all 13 base local targets are classified accurately.
	byID := make(map[runner.TargetID]TargetStatus, len(snap.Targets))
	for _, ts := range snap.Targets {
		byID[ts.Info.ID] = ts
	}
	if len(byID) != 13 {
		t.Fatalf("expected 13 base local targets (no gmp), got %d", len(byID))
	}
	if byID[runner.FibCPUGPUCPU].State != StateReady {
		t.Errorf("fibcpugpu:cpu state = %q, want ready", byID[runner.FibCPUGPUCPU].State)
	}
	if byID[runner.FibCPUGPUCUDA].State != StateMissing {
		t.Errorf("fibcpugpu:cuda state = %q, want missing", byID[runner.FibCPUGPUCUDA].State)
	}
	if byID[runner.FibCPUFast].State != StateReady {
		t.Errorf("fibcpu:fast state = %q, want ready", byID[runner.FibCPUFast].State)
	}
	if byID[runner.PolyGo].State != StateReady {
		t.Errorf("poly:go state = %q, want ready", byID[runner.PolyGo].State)
	}
	if byID[runner.PolyRust].State != StateStale {
		t.Errorf("poly:rust state = %q, want stale", byID[runner.PolyRust].State)
	}
	if byID[runner.PolyTS].State != StateMissing {
		t.Errorf("poly:ts state = %q, want missing", byID[runner.PolyTS].State)
	}
	if byID[runner.PolyPy].State != StateReady {
		t.Errorf("poly:py state = %q, want ready", byID[runner.PolyPy].State)
	}
	if byID[runner.FibGPUFlint].State != StateReady {
		t.Errorf("fibgpu:cpu-flint state = %q, want ready", byID[runner.FibGPUFlint].State)
	}
	if byID[runner.FibGPUCudaNTT].State != StateMissing {
		t.Errorf("fibgpu:cuda-ntt state = %q, want missing", byID[runner.FibGPUCudaNTT].State)
	}

	// Verify macOS marks local FibGPU and FibCPUGPU CUDA targets as unavailable.
	macSvc := NewServiceWithDeps(makeFakeRepo(t, "darwin"), "darwin", "arm64", spyRunner, lookPath)
	macSnap := macSvc.Refresh(context.Background())
	for _, ts := range macSnap.Targets {
		if (ts.Info.Approach == runner.ApproachFibGPU || ts.Info.ID == runner.FibCPUGPUCUDA) && ts.State != StateUnavailable {
			t.Errorf("macOS target %s state = %q, want unavailable", ts.Info.ID, ts.State)
		}
	}
}

func TestDiscoveryDetectsFibCPUGMPFromHelpStderr(t *testing.T) {
	root := makeFakeRepo(t, "linux")
	lookPath := func(name string) (string, error) { return "/usr/bin/" + name, nil }

	for _, tc := range []struct {
		name       string
		helpStderr string
		wantGMP    bool
	}{
		{
			name:       "without_gmp",
			helpStderr: "  -algo string\n    algorithm: fast, matrix, fft, all\n",
			wantGMP:    false,
		},
		{
			name:       "with_gmp",
			helpStderr: "  -algo string\n    algorithm: fast, matrix, fft, gmp, all\n",
			wantGMP:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runnerFn := func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
				if strings.Contains(spec.Bin, "fibcalc") {
					return "", tc.helpStderr, 0, nil
				}
				return "", "", 0, nil
			}
			svc := NewServiceWithDeps(root, "linux", "amd64", runnerFn, lookPath)
			snap := svc.Refresh(context.Background())
			if snap.FibCPUGMPAvailable != tc.wantGMP {
				t.Fatalf("FibCPUGMPAvailable = %v, want %v", snap.FibCPUGMPAvailable, tc.wantGMP)
			}
			foundGMP := false
			for _, ts := range snap.Targets {
				if ts.Info.ID == config.TargetFibCPUGMP {
					foundGMP = true
				}
			}
			if foundGMP != tc.wantGMP {
				t.Fatalf("TargetFibCPUGMP exposed = %v, want %v", foundGMP, tc.wantGMP)
			}
		})
	}
}

func TestDiscoveryPythonResolutionLinuxVsWindows(t *testing.T) {
	runnerFn := func(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
		if strings.Contains(spec.Bin, "python") {
			return "Python 3.12.7\n", "", 0, nil
		}
		return "", "", 0, nil
	}

	// On Linux when only python3 is present (no `python`), K09 warning must be surfaced.
	linuxRoot := makeFakeRepo(t, "linux")
	onlyPython3 := func(name string) (string, error) {
		if name == "python" {
			return "", errors.New("not found")
		}
		if name == "python3" {
			return "/usr/bin/python3", nil
		}
		return "/usr/bin/" + name, nil
	}
	svcLinuxMissing := NewServiceWithDeps(linuxRoot, "linux", "amd64", runnerFn, onlyPython3)
	snapMissing := svcLinuxMissing.Refresh(context.Background())
	var pyTC *ToolchainStatus
	for i := range snapMissing.Toolchains {
		if snapMissing.Toolchains[i].Name == "python" {
			pyTC = &snapMissing.Toolchains[i]
			break
		}
	}
	if pyTC == nil {
		t.Fatalf("expected python toolchain status entry")
	}
	if pyTC.Available {
		t.Fatalf("Linux without `python` binary must mark python toolchain unavailable (K09), got %+v", pyTC)
	}
	if !strings.Contains(pyTC.Note, "python3") {
		t.Fatalf("expected K09 note mentioning python3 fallback issue, got %q", pyTC.Note)
	}

	// On Linux when `python` >= 3.12 is present, it is available.
	hasPython := func(name string) (string, error) { return "/usr/bin/" + name, nil }
	svcLinuxOK := NewServiceWithDeps(linuxRoot, "linux", "amd64", runnerFn, hasPython)
	snapOK := svcLinuxOK.Refresh(context.Background())
	for _, tc := range snapOK.Toolchains {
		if tc.Name == "python" && !tc.Available {
			t.Fatalf("expected python available when `python` 3.12 is on PATH, got %+v", tc)
		}
	}
}

func TestBuildCommandSpecs(t *testing.T) {
	root := makeFakeRepo(t, "windows")
	svc := NewServiceWithDeps(root, "windows", "amd64", nil, func(s string) (string, error) { return s, nil })

	cpuSpec, err := svc.BuildCommandSpec(runner.FibCPUFast)
	if err != nil {
		t.Fatalf("BuildCommandSpec(fibcpu:fast) failed: %v", err)
	}
	if cpuSpec.Bin != "go" || !slices.Contains(cpuSpec.Args, "-pgo=cmd/fibcalc/default.pgo") {
		t.Fatalf("unexpected FibCPU build spec: %+v", cpuSpec)
	}

	polyGoSpec, err := svc.BuildCommandSpec(runner.PolyGo)
	if err != nil {
		t.Fatalf("BuildCommandSpec(poly:go) failed: %v", err)
	}
	if polyGoSpec.Bin != "go" || !slices.Contains(polyGoSpec.Args, "./cmd/fib") {
		t.Fatalf("unexpected poly:go build spec: %+v", polyGoSpec)
	}

	polyRustSpec, err := svc.BuildCommandSpec(runner.PolyRust)
	if err != nil {
		t.Fatalf("BuildCommandSpec(poly:rust) failed: %v", err)
	}
	if polyRustSpec.Bin != "cargo" || !slices.Contains(polyRustSpec.Args, "--release") {
		t.Fatalf("unexpected poly:rust build spec: %+v", polyRustSpec)
	}

	polyTSSpec, err := svc.BuildCommandSpec(runner.PolyTS)
	if err != nil {
		t.Fatalf("BuildCommandSpec(poly:ts) failed: %v", err)
	}
	if polyTSSpec.Bin != "node" || !slices.Contains(polyTSSpec.Args, "tsconfig.build.json") {
		t.Fatalf("unexpected poly:ts build spec: %+v", polyTSSpec)
	}

	flintSpec, err := svc.BuildCommandSpec(runner.FibGPUFlint)
	if err != nil {
		t.Fatalf("BuildCommandSpec(fibgpu:cpu-flint) failed: %v", err)
	}
	if flintSpec.Bin != "wsl" || !flintSpec.IsWSL || !strings.HasSuffix(flintSpec.Args[len(flintSpec.Args)-1], "build-flint-wsl.sh") {
		t.Fatalf("unexpected fibgpu:cpu-flint build spec: %+v", flintSpec)
	}

	cudaSpec, err := svc.BuildCommandSpec(runner.FibGPUCudaNTT)
	if err != nil {
		t.Fatalf("BuildCommandSpec(fibgpu:cuda-ntt) failed: %v", err)
	}
	if cudaSpec.Bin != "wsl" || !cudaSpec.IsWSL || !strings.HasSuffix(cudaSpec.Args[len(cudaSpec.Args)-1], "build-cuda-wsl.sh") {
		t.Fatalf("unexpected fibgpu:cuda-ntt build spec: %+v", cudaSpec)
	}

	fibCPUGPUCPUSpecs, err := svc.BuildCommandSpecs(runner.FibCPUGPUCPU)
	if err != nil {
		t.Fatalf("BuildCommandSpecs(fibcpugpu:cpu) failed: %v", err)
	}
	if len(fibCPUGPUCPUSpecs) != 2 {
		t.Fatalf("expected 2 build steps for fibcpugpu:cpu on windows, got %d: %+v", len(fibCPUGPUCPUSpecs), fibCPUGPUCPUSpecs)
	}
	if fibCPUGPUCPUSpecs[0].Bin != "powershell" || !slices.Contains(fibCPUGPUCPUSpecs[0].Args, "-File") || !strings.HasSuffix(fibCPUGPUCPUSpecs[0].Args[len(fibCPUGPUCPUSpecs[0].Args)-1], "build-cpu.ps1") {
		t.Fatalf("unexpected fibcpugpu:cpu step 0 on windows: %+v", fibCPUGPUCPUSpecs[0])
	}
	if fibCPUGPUCPUSpecs[1].Bin != "go" || !slices.Contains(fibCPUGPUCPUSpecs[1].Args, "./cmd/fibcpugpu") {
		t.Fatalf("unexpected fibcpugpu:cpu step 1 on windows: %+v", fibCPUGPUCPUSpecs[1])
	}
	fibCPUGPUCPUSpec0, err := svc.BuildCommandSpec(runner.FibCPUGPUCPU)
	if err != nil || fibCPUGPUCPUSpec0.Bin != fibCPUGPUCPUSpecs[0].Bin {
		t.Fatalf("BuildCommandSpec(fibcpugpu:cpu) must delegate to specs[0], got %+v err=%v", fibCPUGPUCPUSpec0, err)
	}

	fibCPUGPUCUDASpecs, err := svc.BuildCommandSpecs(runner.FibCPUGPUCUDA)
	if err != nil {
		t.Fatalf("BuildCommandSpecs(fibcpugpu:cuda) failed: %v", err)
	}
	if len(fibCPUGPUCUDASpecs) != 2 {
		t.Fatalf("expected 2 build steps for fibcpugpu:cuda on windows, got %d: %+v", len(fibCPUGPUCUDASpecs), fibCPUGPUCUDASpecs)
	}
	if fibCPUGPUCUDASpecs[0].Bin != "wsl" || !fibCPUGPUCUDASpecs[0].IsWSL || !strings.HasSuffix(fibCPUGPUCUDASpecs[0].Args[len(fibCPUGPUCUDASpecs[0].Args)-1], "build-cuda-wsl.sh") {
		t.Fatalf("unexpected fibcpugpu:cuda step 0 on windows: %+v", fibCPUGPUCUDASpecs[0])
	}
	if fibCPUGPUCUDASpecs[1].Bin != "go" || !slices.Contains(fibCPUGPUCUDASpecs[1].Args, "./cmd/fibcpugpu") {
		t.Fatalf("unexpected fibcpugpu:cuda step 1 on windows: %+v", fibCPUGPUCUDASpecs[1])
	}
	fibCPUGPUCUDASpec0, err := svc.BuildCommandSpec(runner.FibCPUGPUCUDA)
	if err != nil || fibCPUGPUCUDASpec0.Bin != fibCPUGPUCUDASpecs[0].Bin {
		t.Fatalf("BuildCommandSpec(fibcpugpu:cuda) must delegate to specs[0], got %+v err=%v", fibCPUGPUCUDASpec0, err)
	}

	// Single-step targets must return a 1-element slice.
	for _, singleTarget := range []runner.TargetID{runner.FibCPUFast, runner.PolyGo, runner.PolyRust, runner.PolyTS, runner.FibGPUFlint, runner.FibGPUCudaNTT} {
		specs, sErr := svc.BuildCommandSpecs(singleTarget)
		if sErr != nil || len(specs) != 1 {
			t.Fatalf("BuildCommandSpecs(%s) = (%d specs, %v), want 1 spec", singleTarget, len(specs), sErr)
		}
	}

	// Verify Linux multi-step specs for FibCPUGPU (both C++/CUDA worker and Go CLI).
	linuxSvc := NewServiceWithDeps(makeFakeRepo(t, "linux"), "linux", "amd64", nil, func(s string) (string, error) { return s, nil })
	linuxCPUSpecs, err := linuxSvc.BuildCommandSpecs(runner.FibCPUGPUCPU)
	if err != nil || len(linuxCPUSpecs) != 2 {
		t.Fatalf("linux BuildCommandSpecs(fibcpugpu:cpu) = (%+v, %v), want 2 steps", linuxCPUSpecs, err)
	}
	if linuxCPUSpecs[0].Bin != "make" || !slices.Contains(linuxCPUSpecs[0].Args, "build-cpu") {
		t.Fatalf("unexpected linux fibcpugpu:cpu step 0: %+v", linuxCPUSpecs[0])
	}
	if linuxCPUSpecs[1].Bin != "go" || !slices.Contains(linuxCPUSpecs[1].Args, "build/fibcpugpu") {
		t.Fatalf("unexpected linux fibcpugpu:cpu step 1: %+v", linuxCPUSpecs[1])
	}
	linuxCUDASpecs, err := linuxSvc.BuildCommandSpecs(runner.FibCPUGPUCUDA)
	if err != nil || len(linuxCUDASpecs) != 2 {
		t.Fatalf("linux BuildCommandSpecs(fibcpugpu:cuda) = (%+v, %v), want 2 steps", linuxCUDASpecs, err)
	}
	if !strings.HasSuffix(linuxCUDASpecs[0].Bin, "build-cuda-wsl.sh") || linuxCUDASpecs[0].IsWSL {
		t.Fatalf("unexpected linux fibcpugpu:cuda step 0: %+v", linuxCUDASpecs[0])
	}
	if linuxCUDASpecs[1].Bin != "go" || !slices.Contains(linuxCUDASpecs[1].Args, "build/fibcpugpu") {
		t.Fatalf("unexpected linux fibcpugpu:cuda step 1: %+v", linuxCUDASpecs[1])
	}

	// Colab targets cannot be built locally.
	if _, err := svc.BuildCommandSpec(config.TargetColabCudaNTT); err == nil {
		t.Fatalf("expected error building remote target locally")
	}
	if _, err := svc.BuildCommandSpecs(config.TargetColabCudaNTT); err == nil {
		t.Fatalf("expected BuildCommandSpecs error building remote target locally")
	}
}

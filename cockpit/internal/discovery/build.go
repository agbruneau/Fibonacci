package discovery

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// BuildCommandSpec returns the first shell-free build command for a local target.
// Prefer BuildCommandSpecs for multi-step targets (e.g. FibCPUGPU native worker + Go CLI).
func (s *Service) BuildCommandSpec(target runner.TargetID) (proc.CommandSpec, error) {
	specs, err := s.BuildCommandSpecs(target)
	if err != nil {
		return proc.CommandSpec{}, err
	}
	if len(specs) == 0 {
		return proc.CommandSpec{}, fmt.Errorf("discovery: no build command for target %q", target)
	}
	return specs[0], nil
}

// BuildCommandSpecs returns the ordered list of shell-free build commands required
// to rebuild a local target completely (native worker + Go CLI when applicable).
func (s *Service) BuildCommandSpecs(target runner.TargetID) ([]proc.CommandSpec, error) {
	if config.IsColabTarget(target) {
		return nil, fmt.Errorf("discovery: target %q is remote and cannot be built locally", target)
	}

	exeSuffix := ""
	if s.goos == "windows" {
		exeSuffix = ".exe"
	}

	switch target {
	case runner.FibCPUFast, runner.FibCPUMatrix, runner.FibCPUFFT, runner.FibCPUAll:
		fibCPUDir := filepath.Join(s.repoRoot, "FibCPU")
		args := []string{"build", "-trimpath"}
		pgoPath := filepath.Join(fibCPUDir, "cmd", "fibcalc", "default.pgo")
		if fileExists(pgoPath) {
			args = append(args, "-pgo=cmd/fibcalc/default.pgo")
		}
		args = append(args, "-o", "fibcalc"+exeSuffix, "./cmd/fibcalc")
		return []proc.CommandSpec{{
			Bin:  "go",
			Args: args,
			Dir:  fibCPUDir,
		}}, nil

	case config.TargetFibCPUGMP:
		if s.goos == "windows" {
			return nil, fmt.Errorf("discovery: target %q requires Linux/WSL with libgmp-dev", target)
		}
		fibCPUDir := filepath.Join(s.repoRoot, "FibCPU")
		return []proc.CommandSpec{{
			Bin:  "go",
			Args: []string{"build", "-trimpath", "-tags", "gmp", "-o", "fibcalc", "./cmd/fibcalc"},
			Dir:  fibCPUDir,
		}}, nil

	case runner.PolyGo:
		return []proc.CommandSpec{{
			Bin:  "go",
			Args: []string{"-C", "go", "build", "-o", "../.build/fib" + exeSuffix, "./cmd/fib"},
			Dir:  filepath.Join(s.repoRoot, "FibPolyglotte"),
		}}, nil

	case runner.PolyRust:
		return []proc.CommandSpec{{
			Bin:  "cargo",
			Args: []string{"build", "--release", "--manifest-path", "rust/Cargo.toml"},
			Dir:  filepath.Join(s.repoRoot, "FibPolyglotte"),
		}}, nil

	case runner.PolyTS:
		return []proc.CommandSpec{{
			Bin:  "node",
			Args: []string{"node_modules/typescript/bin/tsc", "-p", "tsconfig.build.json"},
			Dir:  filepath.Join(s.repoRoot, "FibPolyglotte"),
		}}, nil

	case runner.PolyPy:
		return nil, fmt.Errorf("discovery: target %q is interpreted and requires no build", target)

	case runner.FibGPUFlint:
		spec, err := s.fibGPUScriptBuildSpec("build-flint-wsl.sh")
		if err != nil {
			return nil, err
		}
		return []proc.CommandSpec{spec}, nil

	case runner.FibGPUCudaNTT, runner.FibGPUCudaCuFFT:
		spec, err := s.fibGPUScriptBuildSpec("build-cuda-wsl.sh")
		if err != nil {
			return nil, err
		}
		return []proc.CommandSpec{spec}, nil

	case runner.FibCPUGPUCPU:
		fibCPUGPUDir := filepath.Join(s.repoRoot, "FibCPUGPU")
		if s.goos == "windows" {
			return []proc.CommandSpec{
				{
					Bin:  "powershell",
					Args: []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(fibCPUGPUDir, "scripts", "build-cpu.ps1")},
					Dir:  fibCPUGPUDir,
				},
				{
					Bin:  "go",
					Args: []string{"build", "-trimpath", "-o", filepath.Join("build", "fibcpugpu.exe"), "./cmd/fibcpugpu"},
					Dir:  fibCPUGPUDir,
				},
			}, nil
		}
		// FibCPUGPU/Makefile `build-cpu` only compiles the C++ engine via scripts/build-cpu-wsl.sh;
		// step 2 rebuilds the Go CLI binary build/fibcpugpu.
		return []proc.CommandSpec{
			{
				Bin:  "make",
				Args: []string{"build-cpu"},
				Dir:  fibCPUGPUDir,
			},
			{
				Bin:  "go",
				Args: []string{"build", "-trimpath", "-o", "build/fibcpugpu", "./cmd/fibcpugpu"},
				Dir:  fibCPUGPUDir,
			},
		}, nil

	case runner.FibCPUGPUCUDA:
		if s.goos == "darwin" {
			return nil, fmt.Errorf("discovery: FibCPUGPU CUDA engine is unavailable on macOS")
		}
		fibCPUGPUDir := filepath.Join(s.repoRoot, "FibCPUGPU")
		scriptHost := filepath.Join(fibCPUGPUDir, "scripts", "build-cuda-wsl.sh")
		if s.goos == "windows" {
			return []proc.CommandSpec{
				{
					Bin:   "wsl",
					Args:  []string{"-e", runner.ToWSLPath(scriptHost)},
					Dir:   fibCPUGPUDir,
					IsWSL: true,
				},
				{
					Bin:  "go",
					Args: []string{"build", "-trimpath", "-o", filepath.Join("build", "fibcpugpu.exe"), "./cmd/fibcpugpu"},
					Dir:  fibCPUGPUDir,
				},
			}, nil
		}
		return []proc.CommandSpec{
			{
				Bin: scriptHost,
				Dir: fibCPUGPUDir,
			},
			{
				Bin:  "go",
				Args: []string{"build", "-trimpath", "-o", "build/fibcpugpu", "./cmd/fibcpugpu"},
				Dir:  fibCPUGPUDir,
			},
		}, nil

	default:
		return nil, fmt.Errorf("discovery: unknown target %q", target)
	}
}

func (s *Service) fibGPUScriptBuildSpec(scriptName string) (proc.CommandSpec, error) {
	if s.goos == "darwin" {
		return proc.CommandSpec{}, fmt.Errorf("discovery: FibGPU local native engines are unavailable on macOS")
	}
	scriptHost := filepath.Join(s.repoRoot, "FibGPU", "scripts", scriptName)
	if s.goos == "windows" {
		return proc.CommandSpec{
			Bin:   "wsl",
			Args:  []string{"-e", runner.ToWSLPath(scriptHost)},
			Dir:   filepath.Join(s.repoRoot, "FibGPU"),
			IsWSL: true,
		}, nil
	}
	return proc.CommandSpec{
		Bin: scriptHost,
		Dir: filepath.Join(s.repoRoot, "FibGPU"),
	}, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

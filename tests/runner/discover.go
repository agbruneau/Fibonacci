package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var buildMu sync.Mutex

// Environment holds discovered binary paths and target availability for the monorepo.
type Environment struct {
	Root string

	FibCPUDir    string
	FibPolyDir   string
	FibGPUDir    string
	FibCPUGPUDir string

	FibCPUBin    string
	PolyGoBin    string
	PolyRustBin  string
	PolyTSCli    string
	PolyPyScript string
	FibCPUGPUBin string

	NodeBin   string
	PythonBin string

	// FibGPUNativeBin is the host-native fibgpu binary used for offline `fibgpu verify`.
	FibGPUNativeBin string
	// FibGPULocalBin is the binary path executed for local FibGPU engines
	// (WSL2 POSIX path when UseWSLForFibGPU is true, native Linux path otherwise).
	FibGPULocalBin  string
	UseWSLForFibGPU bool

	Targets map[TargetID]TargetInfo
}

// Target returns the discovered TargetInfo for id.
func (e *Environment) Target(id TargetID) (TargetInfo, bool) {
	if e == nil {
		return TargetInfo{}, false
	}
	info, ok := e.Targets[id]
	return info, ok
}

// AvailableTargets returns all available targets in canonical order.
func (e *Environment) AvailableTargets() []TargetInfo {
	if e == nil {
		return nil
	}
	var out []TargetInfo
	for _, id := range orderedTargets {
		if info, ok := e.Targets[id]; ok && info.Available {
			out = append(out, info)
		}
	}
	return out
}

// TargetsForN returns all available targets whose MaxSingleN >= n, in canonical order.
func (e *Environment) TargetsForN(n uint64) []TargetInfo {
	if e == nil {
		return nil
	}
	var out []TargetInfo
	for _, id := range orderedTargets {
		if info, ok := e.Targets[id]; ok && info.Available && info.MaxSingleN >= n {
			out = append(out, info)
		}
	}
	return out
}

// TargetsForList returns all available targets supporting streaming FIBC v1 lists.
func (e *Environment) TargetsForList() []TargetInfo {
	if e == nil {
		return nil
	}
	var out []TargetInfo
	for _, id := range orderedTargets {
		if info, ok := e.Targets[id]; ok && info.Available && info.SupportsList {
			out = append(out, info)
		}
	}
	return out
}

// CanVerifyWithFibGPU reports whether the host-native fibgpu binary is available for `verify`.
func (e *Environment) CanVerifyWithFibGPU() bool {
	return e != nil && e.FibGPUNativeBin != ""
}

// CanVerifyWithFibCPUGPU reports whether the host-native fibcpugpu binary is available for `verify`.
func (e *Environment) CanVerifyWithFibCPUGPU() bool {
	return e != nil && e.FibCPUGPUBin != ""
}

// Discover locates the monorepo root, checks binary freshness (auto-building stale or
// missing binaries unless FIB_AUTO_BUILD=0), and probes local WSL2/CUDA capabilities
// strictly at 0 CU (never touching Colab).
func Discover(ctx context.Context) (*Environment, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	root, err := findMonorepoRoot()
	if err != nil {
		return nil, err
	}

	autoBuild := strings.TrimSpace(os.Getenv("FIB_AUTO_BUILD")) != "0"

	env := &Environment{
		Root:         root,
		FibCPUDir:    filepath.Join(root, "FibCPU"),
		FibPolyDir:   filepath.Join(root, "FibPolyglotte"),
		FibGPUDir:    filepath.Join(root, "FibGPU"),
		FibCPUGPUDir: filepath.Join(root, "FibCPUGPU"),
		Targets:      make(map[TargetID]TargetInfo, len(orderedTargets)),
	}
	for _, id := range orderedTargets {
		info, _ := DefaultTargetInfo(id)
		env.Targets[id] = info
	}

	buildMu.Lock()
	defer buildMu.Unlock()

	discoverFibCPU(ctx, env, autoBuild)
	discoverFibPolyglotte(ctx, env, autoBuild)
	discoverFibGPU(ctx, env, autoBuild)
	discoverFibCPUGPU(ctx, env, autoBuild)

	return env, nil
}

func findMonorepoRoot() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("FIB_MONOREPO_ROOT")); explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", fmt.Errorf("resolve FIB_MONOREPO_ROOT: %w", err)
		}
		if isMonorepoRoot(abs) {
			return abs, nil
		}
		return "", fmt.Errorf("FIB_MONOREPO_ROOT %q does not contain FibCPU, FibPolyglotte, and FibGPU", abs)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("getwd: %w", err)
	}
	dir := cwd
	for {
		if isMonorepoRoot(dir) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("monorepo root containing FibCPU, FibPolyglotte, and FibGPU not found above %q", cwd)
}

func isMonorepoRoot(dir string) bool {
	return dirExists(filepath.Join(dir, "FibCPU")) &&
		dirExists(filepath.Join(dir, "FibPolyglotte")) &&
		dirExists(filepath.Join(dir, "FibGPU"))
}

func discoverFibCPU(ctx context.Context, env *Environment, autoBuild bool) {
	binName := "fibcalc"
	if runtime.GOOS == "windows" {
		binName = "fibcalc.exe"
	}
	binPath := filepath.Join(env.FibCPUDir, binName)
	cpuTargets := []TargetID{FibCPUFast, FibCPUMatrix, FibCPUFFT, FibCPUAll}

	needBuild := false
	if !fileExists(binPath) {
		needBuild = true
	} else {
		stale, err := isStaleAgainstSources(binPath, env.FibCPUDir, isGoSourceFile)
		if err == nil && stale {
			needBuild = true
		}
	}

	var buildErr error
	if needBuild && autoBuild {
		args := []string{"build", "-trimpath"}
		pgoPath := filepath.Join(env.FibCPUDir, "cmd", "fibcalc", "default.pgo")
		if fileExists(pgoPath) {
			args = append(args, "-pgo=cmd/fibcalc/default.pgo")
		}
		args = append(args, "-o", binName, "./cmd/fibcalc")
		buildErr = runBuildCmd(ctx, env.FibCPUDir, "go", args...)
	}

	if buildErr != nil {
		reason := fmt.Sprintf("FibCPU rebuild failed: %v", buildErr)
		for _, id := range cpuTargets {
			setUnavailable(env, id, reason)
		}
		return
	}
	if !fileExists(binPath) {
		reason := fmt.Sprintf("missing %s (FIB_AUTO_BUILD=0)", binPath)
		for _, id := range cpuTargets {
			setUnavailable(env, id, reason)
		}
		return
	}

	env.FibCPUBin = binPath
	for _, id := range cpuTargets {
		setAvailable(env, id)
	}
}

func discoverFibPolyglotte(ctx context.Context, env *Environment, autoBuild bool) {
	exeSuffix := ""
	if runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}

	// 1. poly:go
	polyGoBin := filepath.Join(env.FibPolyDir, ".build", "fib"+exeSuffix)
	goNeed := !fileExists(polyGoBin)
	if !goNeed {
		if stale, err := isStaleAgainstSources(polyGoBin, filepath.Join(env.FibPolyDir, "go"), isGoSourceFile); err == nil && stale {
			goNeed = true
		}
	}
	if goNeed && autoBuild {
		_ = os.MkdirAll(filepath.Join(env.FibPolyDir, ".build"), 0o755)
		if err := runBuildCmd(ctx, env.FibPolyDir, "go", "-C", "go", "build", "-o", "../.build/fib"+exeSuffix, "./cmd/fib"); err != nil {
			setUnavailable(env, PolyGo, fmt.Sprintf("poly:go build failed: %v", err))
		}
	}
	if fileExists(polyGoBin) && env.Targets[PolyGo].SkipReason == "" {
		env.PolyGoBin = polyGoBin
		setAvailable(env, PolyGo)
	} else if env.Targets[PolyGo].SkipReason == "" {
		setUnavailable(env, PolyGo, fmt.Sprintf("missing %s", polyGoBin))
	}

	// 2. poly:rust
	polyRustBin := filepath.Join(env.FibPolyDir, "rust", "target", "release", "fib"+exeSuffix)
	rustNeed := !fileExists(polyRustBin)
	if !rustNeed {
		if stale, err := isStaleAgainstSources(polyRustBin, filepath.Join(env.FibPolyDir, "rust"), isRustSourceFile); err == nil && stale {
			rustNeed = true
		}
	}
	if rustNeed && autoBuild {
		if _, err := exec.LookPath("cargo"); err != nil {
			setUnavailable(env, PolyRust, "cargo not found on PATH")
		} else if err := runBuildCmd(ctx, env.FibPolyDir, "cargo", "build", "-q", "--release", "--manifest-path", "rust/Cargo.toml"); err != nil {
			setUnavailable(env, PolyRust, fmt.Sprintf("poly:rust build failed: %v", err))
		}
	}
	if fileExists(polyRustBin) && env.Targets[PolyRust].SkipReason == "" {
		env.PolyRustBin = polyRustBin
		setAvailable(env, PolyRust)
	} else if env.Targets[PolyRust].SkipReason == "" {
		setUnavailable(env, PolyRust, fmt.Sprintf("missing %s", polyRustBin))
	}

	// 3. poly:ts
	nodeBin, nodeErr := exec.LookPath("node")
	if nodeErr != nil {
		setUnavailable(env, PolyTS, "node not found on PATH")
	} else {
		env.NodeBin = nodeBin
		polyTSCli := filepath.Join(env.FibPolyDir, ".build", "ts", "cli.js")
		tsNeed := !fileExists(polyTSCli)
		if !tsNeed {
			if stale, err := isStaleAgainstSources(polyTSCli, filepath.Join(env.FibPolyDir, "ts"), isTSSourceFile); err == nil && stale {
				tsNeed = true
			}
		}
		if tsNeed && autoBuild {
			tscJS := filepath.Join(env.FibPolyDir, "node_modules", "typescript", "bin", "tsc")
			if !fileExists(tscJS) {
				setUnavailable(env, PolyTS, "typescript compiler not installed in FibPolyglotte/node_modules")
			} else if err := runBuildCmd(ctx, env.FibPolyDir, nodeBin, "node_modules/typescript/bin/tsc", "-p", "tsconfig.build.json"); err != nil {
				setUnavailable(env, PolyTS, fmt.Sprintf("poly:ts build failed: %v", err))
			}
		}
		if fileExists(polyTSCli) && env.Targets[PolyTS].SkipReason == "" {
			env.PolyTSCli = polyTSCli
			setAvailable(env, PolyTS)
		} else if env.Targets[PolyTS].SkipReason == "" {
			setUnavailable(env, PolyTS, fmt.Sprintf("missing %s", polyTSCli))
		}
	}

	// 4. poly:py
	polyPyScript := filepath.Join(env.FibPolyDir, "python", "fib.py")
	pyBin := findPythonBinary()
	switch {
	case pyBin == "":
		setUnavailable(env, PolyPy, "python not found on PATH")
	case !fileExists(polyPyScript):
		setUnavailable(env, PolyPy, fmt.Sprintf("missing %s", polyPyScript))
	default:
		env.PythonBin = pyBin
		env.PolyPyScript = polyPyScript
		setAvailable(env, PolyPy)
	}
}

func discoverFibGPU(ctx context.Context, env *Environment, autoBuild bool) {
	// 1. Native fibgpu binary for offline `verify` (and local execution on Linux).
	nativeName := "fibgpu"
	if runtime.GOOS == "windows" {
		nativeName = "fibgpu.exe"
	}
	nativeBin := filepath.Join(env.FibGPUDir, "build", nativeName)
	nativeNeed := !fileExists(nativeBin)
	if !nativeNeed {
		if stale, err := isStaleAgainstSources(nativeBin, env.FibGPUDir, isGoSourceFile); err == nil && stale {
			nativeNeed = true
		}
	}
	if nativeNeed && autoBuild {
		_ = os.MkdirAll(filepath.Join(env.FibGPUDir, "build"), 0o755)
		_ = runBuildCmd(ctx, env.FibGPUDir, "go", "build", "-trimpath", "-o", filepath.Join("build", nativeName), "./cmd/fibgpu")
	}
	if fileExists(nativeBin) {
		env.FibGPUNativeBin = nativeBin
	}

	// 2. Local native engines (WSL2 on Windows; direct host binaries on Linux/Unix).
	if runtime.GOOS == "windows" {
		discoverFibGPUViaWSL(ctx, env)
		return
	}
	discoverFibGPUDirectLinux(ctx, env)
}

func discoverFibGPUViaWSL(ctx context.Context, env *Environment) {
	if _, err := exec.LookPath("wsl"); err != nil {
		reason := "wsl not found on PATH"
		setUnavailable(env, FibGPUFlint, reason)
		setUnavailable(env, FibGPUCudaNTT, reason)
		setUnavailable(env, FibGPUCudaCuFFT, reason)
		return
	}

	wslFibGPU := ToWSLPath(filepath.Join(env.FibGPUDir, "build", "fibgpu"))
	wslFlint := ToWSLPath(filepath.Join(env.FibGPUDir, "build", "fib_flint"))
	wslCuda := ToWSLPath(filepath.Join(env.FibGPUDir, "build", "fib_cuda"))

	probeScript := fmt.Sprintf(
		"test -x %s && echo FIBGPU=1 || echo FIBGPU=0; "+
			"test -x %s && echo FLINT=1 || echo FLINT=0; "+
			"test -x %s && echo CUDA_BIN=1 || echo CUDA_BIN=0; "+
			"(command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi -L >/dev/null 2>&1) && echo NVIDIA=1 || echo NVIDIA=0",
		shellSingleQuote(wslFibGPU),
		shellSingleQuote(wslFlint),
		shellSingleQuote(wslCuda),
	)

	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, "wsl", "-e", "bash", "-lc", probeScript)
	out, err := cmd.Output()
	if err != nil {
		reason := fmt.Sprintf("WSL2 probe failed: %v", err)
		setUnavailable(env, FibGPUFlint, reason)
		setUnavailable(env, FibGPUCudaNTT, reason)
		setUnavailable(env, FibGPUCudaCuFFT, reason)
		return
	}

	flags := parseProbeKeyValues(string(out))
	env.UseWSLForFibGPU = true
	if flags["FIBGPU"] {
		env.FibGPULocalBin = wslFibGPU
	}

	if flags["FIBGPU"] && flags["FLINT"] {
		setAvailable(env, FibGPUFlint)
	} else {
		setUnavailable(env, FibGPUFlint, "missing executable WSL2 FibGPU/build/fibgpu or FibGPU/build/fib_flint")
	}

	switch {
	case !flags["FIBGPU"] || !flags["CUDA_BIN"]:
		reason := "missing executable WSL2 FibGPU/build/fibgpu or FibGPU/build/fib_cuda"
		setUnavailable(env, FibGPUCudaNTT, reason)
		setUnavailable(env, FibGPUCudaCuFFT, reason)
	case !flags["NVIDIA"]:
		reason := "no CUDA GPU visible via nvidia-smi in WSL2"
		setUnavailable(env, FibGPUCudaNTT, reason)
		setUnavailable(env, FibGPUCudaCuFFT, reason)
	default:
		setAvailable(env, FibGPUCudaNTT)
		setAvailable(env, FibGPUCudaCuFFT)
	}
}

func discoverFibGPUDirectLinux(ctx context.Context, env *Environment) {
	fibgpuBin := filepath.Join(env.FibGPUDir, "build", "fibgpu")
	flintBin := filepath.Join(env.FibGPUDir, "build", "fib_flint")
	cudaBin := filepath.Join(env.FibGPUDir, "build", "fib_cuda")

	hasFibGPU := isExecutableFile(fibgpuBin)
	if hasFibGPU {
		env.FibGPULocalBin = fibgpuBin
	}

	if hasFibGPU && isExecutableFile(flintBin) {
		setAvailable(env, FibGPUFlint)
	} else {
		setUnavailable(env, FibGPUFlint, "missing executable FibGPU/build/fibgpu or FibGPU/build/fib_flint")
	}

	if !hasFibGPU || !isExecutableFile(cudaBin) {
		reason := "missing executable FibGPU/build/fibgpu or FibGPU/build/fib_cuda"
		setUnavailable(env, FibGPUCudaNTT, reason)
		setUnavailable(env, FibGPUCudaCuFFT, reason)
		return
	}

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := exec.CommandContext(probeCtx, "nvidia-smi", "-L").Run(); err != nil {
		reason := "no CUDA GPU visible via nvidia-smi"
		setUnavailable(env, FibGPUCudaNTT, reason)
		setUnavailable(env, FibGPUCudaCuFFT, reason)
		return
	}

	setAvailable(env, FibGPUCudaNTT)
	setAvailable(env, FibGPUCudaCuFFT)
}

func discoverFibCPUGPU(ctx context.Context, env *Environment, autoBuild bool) {
	if !dirExists(env.FibCPUGPUDir) {
		reason := "FibCPUGPU directory not found"
		setUnavailable(env, FibCPUGPUCPU, reason)
		setUnavailable(env, FibCPUGPUCUDA, reason)
		return
	}

	binName := "fibcpugpu"
	cpuWorkerName := "fibcpugpu-cpu"
	if runtime.GOOS == "windows" {
		binName = "fibcpugpu.exe"
		cpuWorkerName = "fibcpugpu-cpu.exe"
	}

	binPath := filepath.Join(env.FibCPUGPUDir, "build", binName)
	needBuild := !fileExists(binPath)
	if !needBuild {
		if stale, err := isStaleAgainstSources(binPath, env.FibCPUGPUDir, isGoSourceFile); err == nil && stale {
			needBuild = true
		}
	}

	var buildErr error
	if needBuild && autoBuild {
		_ = os.MkdirAll(filepath.Join(env.FibCPUGPUDir, "build"), 0o755)
		buildErr = runBuildCmd(ctx, env.FibCPUGPUDir, "go", "build", "-trimpath", "-o", filepath.Join("build", binName), "./cmd/fibcpugpu")
	}
	if buildErr != nil {
		reason := fmt.Sprintf("FibCPUGPU rebuild failed: %v", buildErr)
		setUnavailable(env, FibCPUGPUCPU, reason)
		setUnavailable(env, FibCPUGPUCUDA, reason)
		return
	}
	if !fileExists(binPath) {
		reason := fmt.Sprintf("missing %s (FIB_AUTO_BUILD=0)", binPath)
		setUnavailable(env, FibCPUGPUCPU, reason)
		setUnavailable(env, FibCPUGPUCUDA, reason)
		return
	}
	env.FibCPUGPUBin = binPath

	cpuWorkerBin := filepath.Join(env.FibCPUGPUDir, "build", cpuWorkerName)
	if isExecutableFile(cpuWorkerBin) {
		setAvailable(env, FibCPUGPUCPU)
	} else {
		setUnavailable(env, FibCPUGPUCPU, fmt.Sprintf("missing executable %s", cpuWorkerBin))
	}

	cudaWorkerBin := filepath.Join(env.FibCPUGPUDir, "build", "fibcpugpu-cuda")
	if runtime.GOOS == "windows" {
		discoverFibCPUGPUCUDAWSL(ctx, env, cudaWorkerBin)
		return
	}
	if !isExecutableFile(cudaWorkerBin) {
		setUnavailable(env, FibCPUGPUCUDA, fmt.Sprintf("missing executable %s", cudaWorkerBin))
		return
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := exec.CommandContext(probeCtx, "nvidia-smi", "-L").Run(); err != nil {
		setUnavailable(env, FibCPUGPUCUDA, "no CUDA GPU visible via nvidia-smi")
		return
	}
	setAvailable(env, FibCPUGPUCUDA)
}

func discoverFibCPUGPUCUDAWSL(ctx context.Context, env *Environment, hostCUDAPath string) {
	if _, err := exec.LookPath("wsl"); err != nil {
		setUnavailable(env, FibCPUGPUCUDA, "wsl not found on PATH")
		return
	}
	wslCUDA := ToWSLPath(hostCUDAPath)
	probeScript := fmt.Sprintf(
		"test -x %s && echo CUDA_BIN=1 || echo CUDA_BIN=0; "+
			"(command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi -L >/dev/null 2>&1) && echo NVIDIA=1 || echo NVIDIA=0",
		shellSingleQuote(wslCUDA),
	)
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(probeCtx, "wsl", "-e", "bash", "-lc", probeScript).Output()
	if err != nil {
		setUnavailable(env, FibCPUGPUCUDA, fmt.Sprintf("WSL2 probe failed: %v", err))
		return
	}
	flags := parseProbeKeyValues(string(out))
	switch {
	case !flags["CUDA_BIN"]:
		setUnavailable(env, FibCPUGPUCUDA, "missing executable WSL2 FibCPUGPU/build/fibcpugpu-cuda")
	case !flags["NVIDIA"]:
		setUnavailable(env, FibCPUGPUCUDA, "no CUDA GPU visible via nvidia-smi in WSL2")
	default:
		setAvailable(env, FibCPUGPUCUDA)
	}
}

func parseProbeKeyValues(s string) map[string]bool {
	res := make(map[string]bool)
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := strings.Cut(line, "=")
		if ok {
			res[strings.TrimSpace(k)] = strings.TrimSpace(v) == "1"
		}
	}
	return res
}

func setAvailable(env *Environment, id TargetID) {
	info := env.Targets[id]
	info.Available = true
	info.SkipReason = ""
	env.Targets[id] = info
}

func setUnavailable(env *Environment, id TargetID, reason string) {
	info := env.Targets[id]
	info.Available = false
	info.SkipReason = reason
	env.Targets[id] = info
}

func runBuildCmd(ctx context.Context, dir, bin string, args ...string) error {
	buildCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(buildCtx, bin, args...)
	cmd.Dir = dir
	stderr := newLimitedBuffer(16 * 1024)
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("%s %s: %w (%s)", bin, strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("%s %s: %w", bin, strings.Join(args, " "), err)
	}
	return nil
}

func findPythonBinary() string {
	candidates := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		candidates = []string{"python", "python3"}
	}
	for _, name := range candidates {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func isStaleAgainstSources(binPath, rootDir string, match func(name string) bool) (bool, error) {
	binInfo, err := os.Stat(binPath)
	if err != nil {
		return true, err
	}
	binMod := binInfo.ModTime()
	stale := false
	errStop := errors.New("stale")

	walkErr := filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "target", ".build", "build", "bin", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !match(d.Name()) {
			return nil
		}
		info, sErr := d.Info()
		if sErr != nil {
			return nil
		}
		if info.ModTime().After(binMod) {
			stale = true
			return errStop
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, errStop) {
		return false, walkErr
	}
	return stale, nil
}

func isGoSourceFile(name string) bool {
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	return strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum"
}

func isRustSourceFile(name string) bool {
	return strings.HasSuffix(name, ".rs") || name == "Cargo.toml" || name == "Cargo.lock"
}

func isTSSourceFile(name string) bool {
	if strings.HasSuffix(name, ".test.ts") {
		return false
	}
	return strings.HasSuffix(name, ".ts") || name == "tsconfig.build.json"
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

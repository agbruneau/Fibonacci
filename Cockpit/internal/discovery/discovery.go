// Package discovery probes CPU/, GPU/, and Colab/ binaries on Windows and
// WSL2 (0 CU) and executes allowlisted local engine builds without shell calls.
package discovery

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

// ErrUnknownBuildTarget indicates a requested build target outside the 9-target allowlist.
var ErrUnknownBuildTarget = errors.New("discovery: unknown build target")

const wslGoProbeScript = `import glob, os, shutil, subprocess, sys
def ver_tuple(v):
    if not v.startswith("go1."):
        return None
    parts = v[2:].split(".")
    out = []
    for p in parts[:3]:
        digits = "".join(ch for ch in p if ch.isdigit())
        if not digits:
            break
        out.append(int(digits))
    return tuple(out) if len(out) >= 2 and out[1] >= 26 else None

cands = []
path_go = shutil.which("go")
if path_go:
    cands.append(path_go)
home = os.path.expanduser("~")
cands.append("/usr/local/go/bin/go")
cands.extend(glob.glob(os.path.join(home, "sdk", "go1.*", "bin", "go")))
cands.extend(glob.glob(os.path.join(home, "go", "pkg", "mod", "golang.org", "toolchain@v0.0.1-go1.*.linux-*", "bin", "go")))

best = None
best_path = ""
env = dict(os.environ)
env["GOTOOLCHAIN"] = "local"
seen = set()
for c in cands:
    if not c or c in seen or not os.access(c, os.X_OK):
        continue
    seen.add(c)
    try:
        out = subprocess.check_output([c, "env", "GOVERSION"], env=env, stderr=subprocess.DEVNULL, timeout=5).decode("utf-8", "replace").strip()
    except Exception:
        continue
    vt = ver_tuple(out)
    if vt is not None and (best is None or vt > best):
        best = vt
        best_path = c
if best_path:
    sys.stdout.write(best_path)
`

// CommandRunner executes a command directly without a shell and streams output.
type CommandRunner func(ctx context.Context, bin string, args []string, extraEnv []string, onLog func(stream, line string)) error

// ProbeRunner executes a quick probe command and returns trimmed stdout.
type ProbeRunner func(ctx context.Context, bin string, args []string) (string, error)

// Service discovers monorepo engine binaries and runs allowlisted local builds.
type Service struct {
	repoRoot   string
	goos       string
	lookPathFn func(string) (string, error)
	runCmdFn   CommandRunner
	probeFn    ProbeRunner
}

// New creates a discovery Service rooted at the Fib monorepo directory.
func New(repoRoot string) *Service {
	absRoot, err := filepath.Abs(repoRoot)
	if err == nil {
		repoRoot = absRoot
	}
	return &Service{
		repoRoot:   repoRoot,
		goos:       runtime.GOOS,
		lookPathFn: exec.LookPath,
		runCmdFn:   defaultCommandRunner,
		probeFn:    defaultProbeRunner,
	}
}

// WithOverrides allows deterministic unit testing without invoking real WSL or compilers.
func (s *Service) WithOverrides(goos string, lookPath func(string) (string, error), runCmd CommandRunner, probe ProbeRunner) *Service {
	if goos != "" {
		s.goos = goos
	}
	if lookPath != nil {
		s.lookPathFn = lookPath
	}
	if runCmd != nil {
		s.runCmdFn = runCmd
	}
	if probe != nil {
		s.probeFn = probe
	}
	return s
}

// RepoRoot returns the absolute Fib monorepo root directory.
func (s *Service) RepoRoot() string {
	return s.repoRoot
}

// Discover inspects CPU/, GPU/, and Colab/ binaries and host toolchains at 0 CU.
func (s *Service) Discover(ctx context.Context) domain.DiscoveryDTO {
	_, goErr := s.lookPathFn("go")
	goAvail := goErr == nil

	wslAvail := s.detectWSL(ctx)
	wslGoPath := ""
	if wslAvail || s.goos == "linux" {
		wslGoPath = s.resolveWSLGo(ctx)
	}

	return domain.DiscoveryDTO{
		RepoRoot:     s.repoRoot,
		WSLAvailable: wslAvail,
		GoAvailable:  goAvail,
		WSLGoPath:    wslGoPath,
		Engines: domain.EnginesDiscoveryDTO{
			CPU:   s.discoverCPU(),
			GPU:   s.discoverGPU(),
			Colab: s.discoverColab(),
		},
	}
}

func (s *Service) detectWSL(ctx context.Context) bool {
	if s.goos == "linux" {
		return true
	}
	if s.goos != "windows" {
		return false
	}
	wslBin, err := s.lookPathFn("wsl.exe")
	if err != nil {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, pErr := s.probeFn(probeCtx, wslBin, []string{"-e", "/usr/bin/true"})
	return pErr == nil
}

func (s *Service) resolveWSLGo(ctx context.Context) string {
	if s.goos == "linux" {
		return s.resolveLocalLinuxGo(ctx)
	}
	if s.goos != "windows" {
		return ""
	}
	wslBin, err := s.lookPathFn("wsl.exe")
	if err != nil {
		return ""
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, pErr := s.probeFn(probeCtx, wslBin, []string{"-e", "/usr/bin/python3", "-I", "-c", wslGoProbeScript})
	if pErr != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (s *Service) resolveLocalLinuxGo(ctx context.Context) string {
	type versionedPath struct {
		path  string
		minor int
		patch int
	}
	var valid []versionedPath
	seen := map[string]bool{}
	for _, c := range s.collectLinuxGoCandidates() {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		info, statErr := os.Stat(c)
		if statErr != nil || info.IsDir() {
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		out, pErr := s.probeFn(probeCtx, c, []string{"env", "GOVERSION"})
		cancel()
		if pErr != nil {
			continue
		}
		if minor, patch, ok := parseGo1Version(strings.TrimSpace(out)); ok && minor >= 26 {
			valid = append(valid, versionedPath{path: c, minor: minor, patch: patch})
		}
	}
	if len(valid) == 0 {
		return ""
	}
	sort.Slice(valid, func(i, j int) bool {
		if valid[i].minor != valid[j].minor {
			return valid[i].minor > valid[j].minor
		}
		return valid[i].patch > valid[j].patch
	})
	return valid[0].path
}

func (s *Service) collectLinuxGoCandidates() []string {
	candidates := make([]string, 0, 8)
	if p, err := s.lookPathFn("go"); err == nil {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, "/usr/local/go/bin/go")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if matches, gErr := filepath.Glob(filepath.Join(home, "sdk", "go1.*", "bin", "go")); gErr == nil {
			candidates = append(candidates, matches...)
		}
		if matches, gErr := filepath.Glob(filepath.Join(home, "go", "pkg", "mod", "golang.org", "toolchain@v0.0.1-go1.*.linux-*", "bin", "go")); gErr == nil {
			candidates = append(candidates, matches...)
		}
	}
	return candidates
}

func parseGo1Version(ver string) (minor, patch int, ok bool) {
	rest, found := strings.CutPrefix(ver, "go1.")
	if !found {
		return 0, 0, false
	}
	parts := strings.Split(rest, ".")
	m, err := strconv.Atoi(leadingDigits(parts[0]))
	if err != nil {
		return 0, 0, false
	}
	p := 0
	if len(parts) > 1 {
		if parsed, pErr := strconv.Atoi(leadingDigits(parts[1])); pErr == nil {
			p = parsed
		}
	}
	return m, p, true
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

func (s *Service) discoverCPU() domain.EngineDiscoveryDTO {
	cpuDir := filepath.Join(s.repoRoot, "CPU")
	winPrimary := filepath.Join(cpuDir, "build", "fibcalc.exe")
	winFallback := filepath.Join(cpuDir, "fibcalc.exe")
	winPath := winPrimary
	if _, err := os.Stat(winPrimary); err != nil {
		if _, fbErr := os.Stat(winFallback); fbErr == nil {
			winPath = winFallback
		}
	}
	return domain.EngineDiscoveryDTO{
		Name:    domain.EngineCPU,
		Present: dirExists(cpuDir),
		Binaries: []domain.BinaryInfoDTO{
			statBinary("fibcalc-win", "windows", winPath),
			statBinary("fibcalc-wsl", "wsl", filepath.Join(cpuDir, "build", "fibcalc")),
			statBinary("fibcalc-gmp", "wsl", filepath.Join(cpuDir, "build", "fibcalc-gmp")),
		},
	}
}

func (s *Service) discoverGPU() domain.EngineDiscoveryDTO {
	gpuDir := filepath.Join(s.repoRoot, "GPU")
	return domain.EngineDiscoveryDTO{
		Name:    domain.EngineGPU,
		Present: dirExists(gpuDir),
		Binaries: []domain.BinaryInfoDTO{
			statBinary("fibtitan-win", "windows", filepath.Join(gpuDir, "build", "fibtitan.exe")),
			statBinary("fibtitan-wsl", "wsl", filepath.Join(gpuDir, "build", "fibtitan")),
			statBinary("fibtitan-cpu", "wsl", filepath.Join(gpuDir, "build", "fibtitan-cpu")),
			statBinary("fibtitan-cuda", "wsl", filepath.Join(gpuDir, "build", "fibtitan-cuda")),
		},
	}
}

func (s *Service) discoverColab() domain.EngineDiscoveryDTO {
	colabDir := filepath.Join(s.repoRoot, "Colab")
	return domain.EngineDiscoveryDTO{
		Name:    domain.EngineColab,
		Present: dirExists(colabDir),
		Binaries: []domain.BinaryInfoDTO{
			statBinary("fibcolab-win", "windows", filepath.Join(colabDir, "build", "fibcolab.exe")),
			statBinary("fibcolab-wsl", "wsl", filepath.Join(colabDir, "build", "fibcolab")),
		},
	}
}

func statBinary(id, platform, absPath string) domain.BinaryInfoDTO {
	dto := domain.BinaryInfoDTO{
		ID:       id,
		Platform: platform,
		Path:     absPath,
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		return dto
	}
	dto.Exists = true
	if sz := info.Size(); sz > 0 {
		dto.SizeBytes = uint64(sz)
	}
	dto.ModTime = info.ModTime().UTC().Format(time.RFC3339)
	return dto
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Build compiles one allowlisted local engine target (0 CU, 0 shell).
func (s *Service) Build(ctx context.Context, target string, onLog func(stream, line string)) error {
	if !domain.IsValidBuildTarget(target) {
		return fmt.Errorf("%w: %q", ErrUnknownBuildTarget, target)
	}
	switch target {
	case domain.BuildCPUWin:
		return s.buildWindowsGo(ctx, "CPU", "fibcalc.exe", "./cmd/fibcalc", onLog)
	case domain.BuildGPUWin:
		return s.buildWindowsGo(ctx, "GPU", "fibtitan.exe", "./cmd/fibtitan", onLog)
	case domain.BuildColabWin:
		return s.buildWindowsGo(ctx, "Colab", "fibcolab.exe", "./cmd/fibcolab", onLog)
	case domain.BuildCPUWSL:
		return s.buildWSLGo(ctx, "CPU", "fibcalc", "./cmd/fibcalc", nil, false, onLog)
	case domain.BuildCPUGMP:
		return s.buildWSLGo(ctx, "CPU", "fibcalc-gmp", "./cmd/fibcalc", []string{"-tags", "gmp"}, true, onLog)
	case domain.BuildGPUWSL:
		return s.buildWSLGo(ctx, "GPU", "fibtitan", "./cmd/fibtitan", nil, false, onLog)
	case domain.BuildColabWSL:
		return s.buildWSLGo(ctx, "Colab", "fibcolab", "./cmd/fibcolab", nil, false, onLog)
	case domain.BuildGPUCPU:
		return s.buildWSLMake(ctx, filepath.Join("GPU", "engines", "cpu"), onLog)
	case domain.BuildGPUCUDA:
		return s.buildWSLMake(ctx, filepath.Join("GPU", "engines", "cuda"), onLog)
	default:
		return fmt.Errorf("%w: %q", ErrUnknownBuildTarget, target)
	}
}

func (s *Service) buildWindowsGo(ctx context.Context, moduleDir, binName, pkg string, onLog func(stream, line string)) error {
	goBin, err := s.lookPathFn("go")
	if err != nil {
		return fmt.Errorf("discovery: go binary not found: %w", err)
	}
	modPath := filepath.Join(s.repoRoot, moduleDir)
	outDir := filepath.Join(modPath, "build")
	if mkErr := os.MkdirAll(outDir, 0o750); mkErr != nil {
		return fmt.Errorf("discovery: mkdir %s: %w", outDir, mkErr)
	}
	outPath := filepath.Join(outDir, binName)
	args := []string{"build", "-C", modPath, "-trimpath", "-o", outPath, pkg}
	env := []string{"GOTOOLCHAIN=local", "GOOS=windows", "GOARCH=amd64"}
	return s.runCmdFn(ctx, goBin, args, env, onLog)
}

func (s *Service) buildWSLGo(ctx context.Context, moduleDir, binName, pkg string, extraFlags []string, enableCGO bool, onLog func(stream, line string)) error {
	wslGo := s.resolveWSLGo(ctx)
	if wslGo == "" {
		return errors.New("discovery: WSL2/Linux Go >= 1.26.1 toolchain not found")
	}
	modPath := filepath.Join(s.repoRoot, moduleDir)
	if mkErr := os.MkdirAll(filepath.Join(modPath, "build"), 0o750); mkErr != nil {
		return fmt.Errorf("discovery: mkdir build dir: %w", mkErr)
	}

	if s.goos == "linux" {
		outPath := filepath.Join(modPath, "build", binName)
		args := make([]string, 0, 8+len(extraFlags))
		args = append(args, "build", "-C", modPath, "-trimpath")
		args = append(args, extraFlags...)
		args = append(args, "-o", outPath, pkg)
		env := []string{"GOTOOLCHAIN=local", "GOOS=linux", "GOARCH=amd64"}
		if enableCGO {
			env = append(env, "CGO_ENABLED=1")
		}
		return s.runCmdFn(ctx, wslGo, args, env, onLog)
	}

	wslBin, err := s.lookPathFn("wsl.exe")
	if err != nil {
		return fmt.Errorf("discovery: wsl.exe not found: %w", err)
	}
	wslModPath, err := domain.WindowsToWSLPath(modPath)
	if err != nil {
		return fmt.Errorf("discovery: translate %s: %w", modPath, err)
	}
	wslOutPath := wslModPath + "/build/" + binName

	args := make([]string, 0, 14+len(extraFlags))
	args = append(args, "-e", "/usr/bin/env", "GOTOOLCHAIN=local", "GOOS=linux", "GOARCH=amd64")
	if enableCGO {
		args = append(args, "CGO_ENABLED=1")
	}
	args = append(args, wslGo, "build", "-C", wslModPath, "-trimpath")
	args = append(args, extraFlags...)
	args = append(args, "-o", wslOutPath, pkg)
	return s.runCmdFn(ctx, wslBin, args, nil, onLog)
}

func (s *Service) buildWSLMake(ctx context.Context, relDir string, onLog func(stream, line string)) error {
	targetDir := filepath.Join(s.repoRoot, relDir)
	if s.goos == "linux" {
		makeBin, err := s.lookPathFn("make")
		if err != nil {
			return fmt.Errorf("discovery: make not found: %w", err)
		}
		return s.runCmdFn(ctx, makeBin, []string{"-C", targetDir}, nil, onLog)
	}
	wslBin, err := s.lookPathFn("wsl.exe")
	if err != nil {
		return fmt.Errorf("discovery: wsl.exe not found: %w", err)
	}
	wslDir, err := domain.WindowsToWSLPath(targetDir)
	if err != nil {
		return fmt.Errorf("discovery: translate %s: %w", targetDir, err)
	}
	return s.runCmdFn(ctx, wslBin, []string{"-e", "/usr/bin/make", "-C", wslDir}, nil, onLog)
}

// SanitizeDiscoveryEnv filters baseEnv using a denylist only so toolchain
// variables (GOPATH, GOCACHE, GOFLAGS, CC, CGO_*, CUDA_PATH, etc.) pass through
// while engine overrides (FIBCALC_*, FIBTITAN_*, FIBCOLAB_* except
// FIBCOLAB_COLAB_BIN and FIBCOLAB_SSH_BIN) are stripped.
func SanitizeDiscoveryEnv(baseEnv []string) []string {
	out := make([]string, 0, len(baseEnv))
	for _, kv := range baseEnv {
		if kv == "" || strings.HasPrefix(kv, "=") {
			continue
		}
		key, _, hasEq := strings.Cut(kv, "=")
		if !hasEq || key == "" {
			continue
		}
		upperKey := strings.ToUpper(key)
		if upperKey != "FIBCOLAB_COLAB_BIN" && upperKey != "FIBCOLAB_SSH_BIN" {
			if strings.HasPrefix(upperKey, "FIBCALC_") ||
				strings.HasPrefix(upperKey, "FIBTITAN_") ||
				strings.HasPrefix(upperKey, "FIBCOLAB_") {
				continue
			}
		}
		out = append(out, kv)
	}
	return out
}

func defaultProbeRunner(ctx context.Context, bin string, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(SanitizeDiscoveryEnv(os.Environ()), "GOTOOLCHAIN=local")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func defaultCommandRunner(ctx context.Context, bin string, args, extraEnv []string, onLog func(stream, line string)) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(SanitizeDiscoveryEnv(os.Environ()), extraEnv...)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	done := make(chan struct{}, 2)
	scanStream := func(r io.Reader, name string) {
		defer func() { done <- struct{}{} }()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 4096), 64*1024)
		for sc.Scan() {
			line := string(bytes.TrimRight(sc.Bytes(), "\r"))
			if onLog != nil {
				onLog(name, line)
			}
		}
	}
	go scanStream(stdoutPipe, "stdout")
	go scanStream(stderrPipe, "stderr")

	<-done
	<-done
	return cmd.Wait()
}

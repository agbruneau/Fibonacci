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

// ErrUnknownBuildTarget indicates a requested build target outside the 8-target allowlist.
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

// SupervisedCommandRunner executes a local or WSL2 build command under OS/WSL
// process-group supervision so cancellations leave zero orphaned compilers.
type SupervisedCommandRunner func(ctx context.Context, useWSL bool, wslBin, bin string, args, extraEnv []string, onLog func(stream, line string)) error

// ProbeRunner executes a quick probe command and returns trimmed stdout.
type ProbeRunner func(ctx context.Context, bin string, args []string) (string, error)

// Service discovers monorepo engine binaries and runs allowlisted local builds.
type Service struct {
	repoRoot     string
	goos         string
	goarch       string
	lookPathFn   func(string) (string, error)
	runCmdFn     CommandRunner
	supervisedFn SupervisedCommandRunner
	probeFn      ProbeRunner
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
		goarch:     runtime.GOARCH,
		lookPathFn: exec.LookPath,
		runCmdFn:   defaultCommandRunner,
		probeFn:    defaultProbeRunner,
	}
}

// WithSupervisedRunner installs an OS/WSL supervised build executor (e.g. wired
// to adapters.RunProcess from cmd/cockpit without coupling discovery to adapters).
func (s *Service) WithSupervisedRunner(fn SupervisedCommandRunner) *Service {
	s.supervisedFn = fn
	return s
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
	present := dirExists(cpuDir)
	bins := []domain.BinaryInfoDTO{
		statBinary("fibcalc-win", "windows", winPath),
		statBinary("fibcalc-wsl", "wsl", filepath.Join(cpuDir, "build", "fibcalc")),
	}
	return domain.EngineDiscoveryDTO{
		Name:     domain.EngineCPU,
		Present:  present,
		Ready:    present && anyBinaryExists(bins),
		Binaries: bins,
	}
}

func (s *Service) discoverGPU() domain.EngineDiscoveryDTO {
	gpuDir := filepath.Join(s.repoRoot, "GPU")
	present := dirExists(gpuDir)
	bins := []domain.BinaryInfoDTO{
		statBinary("fibtitan-win", "windows", filepath.Join(gpuDir, "build", "fibtitan.exe")),
		statBinary("fibtitan-wsl", "wsl", filepath.Join(gpuDir, "build", "fibtitan")),
		statBinary("fibtitan-cpu", "wsl", filepath.Join(gpuDir, "build", "fibtitan-cpu")),
		statBinary("fibtitan-cuda", "wsl", filepath.Join(gpuDir, "build", "fibtitan-cuda")),
	}
	return domain.EngineDiscoveryDTO{
		Name:     domain.EngineGPU,
		Present:  present,
		Ready:    present && anyBinaryExists(bins),
		Binaries: bins,
	}
}

func (s *Service) discoverColab() domain.EngineDiscoveryDTO {
	colabDir := filepath.Join(s.repoRoot, "Colab")
	present := dirExists(colabDir)
	bins := []domain.BinaryInfoDTO{
		statBinary("fibcolab-win", "windows", filepath.Join(colabDir, "build", "fibcolab.exe")),
		statBinary("fibcolab-wsl", "wsl", filepath.Join(colabDir, "build", "fibcolab")),
	}
	return domain.EngineDiscoveryDTO{
		Name:     domain.EngineColab,
		Present:  present,
		Ready:    present && anyBinaryExists(bins),
		Binaries: bins,
	}
}

func anyBinaryExists(bins []domain.BinaryInfoDTO) bool {
	for i := range bins {
		if bins[i].Exists {
			return true
		}
	}
	return false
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
		return s.buildWindowsGo(ctx, "CPU", "fibcalc.exe", "./cmd/fibcalc", []string{"-pgo=auto"}, onLog)
	case domain.BuildGPUWin:
		return s.buildWindowsGo(ctx, "GPU", "fibtitan.exe", "./cmd/fibtitan", nil, onLog)
	case domain.BuildColabWin:
		return s.buildWindowsGo(ctx, "Colab", "fibcolab.exe", "./cmd/fibcolab", nil, onLog)
	case domain.BuildCPUWSL:
		return s.buildWSLGo(ctx, "CPU", "fibcalc", "./cmd/fibcalc", []string{"-pgo=auto"}, onLog)
	case domain.BuildGPUWSL:
		return s.buildWSLGo(ctx, "GPU", "fibtitan", "./cmd/fibtitan", nil, onLog)
	case domain.BuildColabWSL:
		return s.buildWSLGo(ctx, "Colab", "fibcolab", "./cmd/fibcolab", nil, onLog)
	case domain.BuildGPUCPU:
		return s.buildWSLMake(ctx, filepath.Join("GPU", "engines", "cpu"), onLog)
	case domain.BuildGPUCUDA:
		return s.buildWSLMake(ctx, filepath.Join("GPU", "engines", "cuda"), onLog)
	default:
		return fmt.Errorf("%w: %q", ErrUnknownBuildTarget, target)
	}
}

func (s *Service) execBuild(ctx context.Context, useWSL bool, wslBin, bin string, args, extraEnv []string, onLog func(stream, line string)) error {
	if s.supervisedFn != nil {
		return s.supervisedFn(ctx, useWSL, wslBin, bin, args, extraEnv, onLog)
	}
	if useWSL {
		wslArgs := make([]string, 0, len(args)+2)
		wslArgs = append(wslArgs, "-e", bin)
		wslArgs = append(wslArgs, args...)
		return s.runCmdFn(ctx, wslBin, wslArgs, extraEnv, onLog)
	}
	return s.runCmdFn(ctx, bin, args, extraEnv, onLog)
}

func (s *Service) buildWindowsGo(ctx context.Context, moduleDir, binName, pkg string, extraFlags []string, onLog func(stream, line string)) error {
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
	args := make([]string, 0, 8+len(extraFlags))
	args = append(args, "build", "-C", modPath)
	args = append(args, extraFlags...)
	args = append(args, "-trimpath", "-o", outPath, pkg)
	env := []string{"GOTOOLCHAIN=local", "GOOS=windows", "GOARCH=" + s.goarch}
	return s.execBuild(ctx, false, "", goBin, args, env, onLog)
}

func (s *Service) buildWSLGo(ctx context.Context, moduleDir, binName, pkg string, extraFlags []string, onLog func(stream, line string)) error {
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
		args = append(args, "build", "-C", modPath)
		args = append(args, extraFlags...)
		args = append(args, "-trimpath", "-o", outPath, pkg)
		env := []string{"GOTOOLCHAIN=local", "GOOS=linux", "GOARCH=" + s.goarch}
		return s.execBuild(ctx, false, "", wslGo, args, env, onLog)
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

	envArgs := make([]string, 0, 12+len(extraFlags))
	envArgs = append(envArgs, "GOTOOLCHAIN=local", "GOOS=linux", "GOARCH="+s.goarch, wslGo, "build", "-C", wslModPath)
	envArgs = append(envArgs, extraFlags...)
	envArgs = append(envArgs, "-trimpath", "-o", wslOutPath, pkg)
	return s.execBuild(ctx, true, wslBin, "/usr/bin/env", envArgs, nil, onLog)
}

func (s *Service) buildWSLMake(ctx context.Context, relDir string, onLog func(stream, line string)) error {
	targetDir := filepath.Join(s.repoRoot, relDir)
	if s.goos == "linux" {
		makeBin, err := s.lookPathFn("make")
		if err != nil {
			return fmt.Errorf("discovery: make not found: %w", err)
		}
		return s.execBuild(ctx, false, "", makeBin, []string{"-C", targetDir}, nil, onLog)
	}
	wslBin, err := s.lookPathFn("wsl.exe")
	if err != nil {
		return fmt.Errorf("discovery: wsl.exe not found: %w", err)
	}
	wslDir, err := domain.WindowsToWSLPath(targetDir)
	if err != nil {
		return fmt.Errorf("discovery: translate %s: %w", targetDir, err)
	}
	return s.execBuild(ctx, true, wslBin, "/usr/bin/make", []string{"-C", wslDir}, nil, onLog)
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

const maxBuildLogLineBytes = 4096

// DrainBoundedLines reads arbitrarily long lines from r without deadlocking
// pipes (unlike bufio.Scanner's 64 KiB token limit), truncating lines longer
// than 4096 bytes before passing them to onLine.
func DrainBoundedLines(r io.Reader, onLine func(line string)) {
	br := bufio.NewReaderSize(r, 8192)
	var lineBuf []byte
	truncated := false
	for {
		chunk, err := br.ReadSlice('\n')
		hasNL := len(chunk) > 0 && chunk[len(chunk)-1] == '\n'
		if hasNL {
			chunk = chunk[:len(chunk)-1]
		}
		lineBuf, truncated = appendBoundedChunk(lineBuf, truncated, chunk)
		done := err != nil && !errors.Is(err, bufio.ErrBufferFull)
		if hasNL || done {
			emitBoundedLine(lineBuf, truncated, onLine)
			lineBuf = lineBuf[:0]
			truncated = false
		}
		if done {
			return
		}
	}
}

func appendBoundedChunk(buf []byte, truncated bool, chunk []byte) ([]byte, bool) {
	if truncated || len(chunk) == 0 {
		return buf, truncated
	}
	rem := maxBuildLogLineBytes - len(buf)
	if len(chunk) <= rem {
		return append(buf, chunk...), false
	}
	return append(buf, chunk[:rem]...), true
}

func emitBoundedLine(lineBuf []byte, truncated bool, onLine func(line string)) {
	if onLine == nil || (len(lineBuf) == 0 && !truncated) {
		return
	}
	trimmed := string(bytes.TrimRight(lineBuf, "\r"))
	if truncated {
		onLine(trimmed + "...[truncated]")
		return
	}
	onLine(trimmed)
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
		DrainBoundedLines(r, func(line string) {
			if onLog != nil {
				onLog(name, line)
			}
		})
	}
	go scanStream(stdoutPipe, "stdout")
	go scanStream(stderrPipe, "stderr")

	<-done
	<-done
	return cmd.Wait()
}

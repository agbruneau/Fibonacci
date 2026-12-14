package discovery

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// TargetState represents the build and availability status of a local target (FR-ENV-02).
type TargetState string

const (
	StateReady       TargetState = "ready"
	StateStale       TargetState = "stale"
	StateMissing     TargetState = "missing"
	StateUnavailable TargetState = "unavailable"
)

// TargetStatus combines static runner.TargetInfo with discovered local binary state.
type TargetStatus struct {
	Info       runner.TargetInfo `json:"info"`
	State      TargetState       `json:"state"`
	BinaryPath string            `json:"binary_path,omitempty"`
	SkipReason string            `json:"skip_reason,omitempty"`
	BuiltAt    *time.Time        `json:"built_at,omitempty"`
}

// ToolchainStatus reports presence, version and diagnostic note for a required host tool.
type ToolchainStatus struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Path      string `json:"path,omitempty"`
	Available bool   `json:"available"`
	Note      string `json:"note,omitempty"`
}

// GPUStaticInfo holds static local NVIDIA GPU metadata from nvidia-smi.
type GPUStaticInfo struct {
	Name         string `json:"name"`
	Driver       string `json:"driver"`
	VRAMTotalMiB int    `json:"vram_total_mib"`
	VRAMFreeMiB  int    `json:"vram_free_mib"`
	FP64Ratio    int    `json:"fp64_ratio"`
}

// EnvSnapshot is the complete 0-CU local environment snapshot returned by GET /api/v1/env.
type EnvSnapshot struct {
	Probing            bool              `json:"probing"`
	HostOS             string            `json:"host_os"`
	HostArch           string            `json:"host_arch"`
	CPUModel           string            `json:"cpu_model,omitempty"`
	CPUCores           int               `json:"cpu_cores,omitempty"`
	RAMGiB             float64           `json:"ram_gib,omitempty"`
	WSLReady           bool              `json:"wsl_ready"`
	WSLMemAvailBytes   string            `json:"wsl_mem_avail_bytes,omitempty"` // uint64 ASCII
	GPU                *GPUStaticInfo    `json:"gpu,omitempty"`
	Toolchains         []ToolchainStatus `json:"toolchains"`
	Targets            []TargetStatus    `json:"targets"`
	OracleFIBCOK       bool              `json:"oracle_fibc_ok"`
	ZstdAvailable      bool              `json:"zstd_available"`
	FibCPUGMPAvailable bool              `json:"fibcpu_gmp_available"`
	ColabEnabled       bool              `json:"colab_enabled"`
	ProbedAt           time.Time         `json:"probed_at"`
}

// CommandRunner executes a probe command directly without a shell and returns captured outputs.
type CommandRunner func(ctx context.Context, spec proc.CommandSpec) (stdout, stderr string, exitCode int, err error)

// LookPathFunc resolves an executable on PATH.
type LookPathFunc func(file string) (string, error)

// Service performs asynchronous 0-CU environment discovery with FIB_AUTO_BUILD=0.
type Service struct {
	repoRoot string
	goos     string
	goarch   string
	runCmd   CommandRunner
	lookPath LookPathFunc

	mu         sync.RWMutex
	snapshot   EnvSnapshot
	binaries   map[runner.TargetID]string
	refreshing bool
}

// NewService creates a discovery service targeting the current host OS and monorepo root.
func NewService(repoRoot string) *Service {
	return NewServiceWithDeps(repoRoot, runtime.GOOS, runtime.GOARCH, defaultCommandRunner, exec.LookPath)
}

// NewServiceWithDeps constructs a Service with injectable OS/runner/lookPath seams for testing.
func NewServiceWithDeps(repoRoot, goos, goarch string, runCmd CommandRunner, lookPath LookPathFunc) *Service {
	if runCmd == nil {
		runCmd = defaultCommandRunner
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	var cpuModel string
	var cpuCores int
	var ramGiB float64
	if goos == runtime.GOOS {
		cpuModel, cpuCores, ramGiB = probeHostHardware()
	} else {
		cpuCores = runtime.NumCPU()
	}
	return &Service{
		repoRoot: repoRoot,
		goos:     goos,
		goarch:   goarch,
		runCmd:   runCmd,
		lookPath: lookPath,
		snapshot: EnvSnapshot{
			Probing:  true,
			HostOS:   goos,
			HostArch: goarch,
			CPUModel: cpuModel,
			CPUCores: cpuCores,
			RAMGiB:   ramGiB,
		},
		binaries: make(map[runner.TargetID]string),
	}
}

func defaultCommandRunner(ctx context.Context, spec proc.CommandSpec) (string, string, int, error) {
	var stdoutBuf, stderrBuf bytes.Buffer
	res, err := proc.RunStreamed(
		ctx,
		spec,
		func(r io.Reader) error {
			_, copyErr := io.Copy(&stdoutBuf, io.LimitReader(r, 64*1024))
			return copyErr
		},
		func(r io.Reader) error {
			_, copyErr := io.Copy(&stderrBuf, io.LimitReader(r, 64*1024))
			return copyErr
		},
	)
	return stdoutBuf.String(), stderrBuf.String(), res.ExitCode, err
}

// RepoRoot returns the configured monorepo root path.
func (s *Service) RepoRoot() string {
	return s.repoRoot
}

// UseWSLForFibGPU reports whether local FibGPU execution must route through WSL2.
func (s *Service) UseWSLForFibGPU() bool {
	return s.goos == "windows"
}

// Snapshot returns a copy of the latest environment snapshot.
func (s *Service) Snapshot() EnvSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := s.snapshot
	snap.Targets = append([]TargetStatus(nil), s.snapshot.Targets...)
	snap.Toolchains = append([]ToolchainStatus(nil), s.snapshot.Toolchains...)
	if s.snapshot.GPU != nil {
		g := *s.snapshot.GPU
		snap.GPU = &g
	}
	return snap
}

// BuildEnvProvenance derives a reproducible 0-CU EnvProvenance record purely from a
// cached EnvSnapshot and Git HEAD metadata, performing zero blocking or remote probes.
func BuildEnvProvenance(snap EnvSnapshot, gitCommit string, gitDirty bool) *config.EnvProvenance {
	hostOS := snap.HostOS
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	hostArch := snap.HostArch
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	cpuCores := snap.CPUCores
	if cpuCores <= 0 {
		cpuCores = runtime.NumCPU()
	}

	prov := &config.EnvProvenance{
		HostOS:    hostOS,
		HostArch:  hostArch,
		CPUModel:  snap.CPUModel,
		CPUCores:  cpuCores,
		RAMGiB:    snap.RAMGiB,
		GitCommit: gitCommit,
		GitDirty:  gitDirty,
	}

	if snap.GPU != nil {
		prov.GPUName = snap.GPU.Name
		prov.GPUVRAMMiB = snap.GPU.VRAMTotalMiB
	}

	var stale []string
	for _, ts := range snap.Targets {
		if ts.State == StateStale && ts.Info.ID != "" {
			stale = append(stale, string(ts.Info.ID))
		}
	}
	if len(stale) > 0 {
		slices.Sort(stale)
		prov.StaleTargets = stale
	}

	toolchains := make(map[string]string)
	for _, tc := range snap.Toolchains {
		if tc.Available && tc.Name != "" && tc.Version != "" {
			toolchains[tc.Name] = tc.Version
		}
	}
	if len(toolchains) > 0 {
		prov.Toolchains = toolchains
	}

	return prov
}

// SetColabEnabled updates the displayed opt-in flag in the cached snapshot (0 CU).
func (s *Service) SetColabEnabled(enabled bool) {
	s.mu.Lock()
	s.snapshot.ColabEnabled = enabled
	s.mu.Unlock()
}

// ResolveTargetBinary returns the resolved local binary path for id, if discovered.
func (s *Service) ResolveTargetBinary(id runner.TargetID) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.binaries[id]
	return p, ok && p != ""
}

// RefreshAsync triggers a background Refresh if one is not already running.
func (s *Service) RefreshAsync(ctx context.Context) {
	s.mu.Lock()
	if s.refreshing {
		s.mu.Unlock()
		return
	}
	s.refreshing = true
	s.snapshot.Probing = true
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			s.refreshing = false
			s.mu.Unlock()
		}()
		s.Refresh(ctx)
	}()
}

// Refresh executes a strict 0-CU local discovery pass with FIB_AUTO_BUILD=0.
func (s *Service) Refresh(ctx context.Context) EnvSnapshot {
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.RLock()
	colabEnabled := s.snapshot.ColabEnabled
	s.mu.RUnlock()

	var cpuModel string
	var cpuCores int
	var ramGiB float64
	if s.goos == runtime.GOOS {
		cpuModel, cpuCores, ramGiB = probeHostHardware()
	} else {
		cpuCores = runtime.NumCPU()
	}

	snap := EnvSnapshot{
		Probing:      false,
		HostOS:       s.goos,
		HostArch:     s.goarch,
		CPUModel:     cpuModel,
		CPUCores:     cpuCores,
		RAMGiB:       ramGiB,
		ColabEnabled: colabEnabled,
		ProbedAt:     time.Now().UTC(),
	}
	bins := make(map[runner.TargetID]string)

	// 1. Probe host toolchains (strictly 0 CU, FIB_AUTO_BUILD=0).
	toolchains, nodeOK, pyOK, zstdOK := s.probeToolchains(ctx)
	snap.Toolchains = toolchains
	snap.ZstdAvailable = zstdOK
	snap.OracleFIBCOK = fileExists(filepath.Join(s.repoRoot, "FibPolyglotte", "contracts", "oracle.fibc"))

	// 2. Probe WSL2 (Windows) and local NVIDIA GPU.
	wslReady, wslMemAvail := s.probeWSL(ctx)
	snap.WSLReady = wslReady
	snap.WSLMemAvailBytes = wslMemAvail
	snap.GPU = s.probeGPU(ctx)

	// 3. Probe targets across FibCPU, FibPolyglotte, FibGPU, and FibCPUGPU.
	fibCPUTargets, gmpAvailable := s.probeFibCPU(ctx, bins)
	snap.FibCPUGMPAvailable = gmpAvailable
	snap.Targets = append(snap.Targets, fibCPUTargets...)

	polyTargets := s.probeFibPolyglotte(nodeOK, pyOK, bins)
	snap.Targets = append(snap.Targets, polyTargets...)

	gpuTargets := s.probeFibGPU(wslReady, snap.GPU != nil, bins)
	snap.Targets = append(snap.Targets, gpuTargets...)

	fibCPUGPUTargets := s.probeFibCPUGPU(wslReady, snap.GPU != nil, bins)
	snap.Targets = append(snap.Targets, fibCPUGPUTargets...)

	s.mu.Lock()
	s.snapshot = snap
	s.binaries = bins
	s.mu.Unlock()

	return s.Snapshot()
}

func (s *Service) probeEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "FIB_AUTO_BUILD=") {
			out = append(out, kv)
		}
	}
	out = append(out, "FIB_AUTO_BUILD=0")
	return out
}

func (s *Service) runProbe(ctx context.Context, bin string, args ...string) (string, string, int, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.runCmd(probeCtx, proc.CommandSpec{
		Bin:  bin,
		Args: args,
		Env:  s.probeEnv(),
	})
}

func (s *Service) probeToolchains(ctx context.Context) (list []ToolchainStatus, nodeOK, pyOK, zstdOK bool) {
	probeOne := func(name, bin string, args ...string) ToolchainStatus {
		path, err := s.lookPath(bin)
		if err != nil {
			return ToolchainStatus{Name: name, Available: false, Note: bin + " introuvable sur PATH"}
		}
		stdout, stderr, _, runErr := s.runProbe(ctx, bin, args...)
		ver := firstLine(stdout)
		if ver == "" {
			ver = firstLine(stderr)
		}
		if runErr != nil && ver == "" {
			return ToolchainStatus{Name: name, Path: path, Available: false, Note: runErr.Error()}
		}
		return ToolchainStatus{Name: name, Path: path, Version: ver, Available: true}
	}

	goTC := probeOne("go", "go", "version")
	rustcTC := probeOne("rustc", "rustc", "--version")
	cargoTC := probeOne("cargo", "cargo", "--version")
	nodeTC := probeOne("node", "node", "--version")
	if nodeTC.Available {
		nodeMods := filepath.Join(s.repoRoot, "FibPolyglotte", "node_modules")
		if info, err := os.Stat(nodeMods); err != nil || !info.IsDir() {
			nodeTC.Note = "FibPolyglotte/node_modules absent (npm install requis pour build/bancs)"
		}
		nodeOK = true
	}

	pyTC := s.probePython(ctx)
	pyOK = pyTC.Available

	gitTC := probeOne("git", "git", "--version")
	zstdTC := probeOne("zstd", "zstd", "--version")
	zstdOK = zstdTC.Available

	return []ToolchainStatus{goTC, rustcTC, cargoTC, nodeTC, pyTC, gitTC, zstdTC}, nodeOK, pyOK, zstdOK
}

var rePythonVer = regexp.MustCompile(`Python\s+(\d+)\.(\d+)`)

func (s *Service) probePython(ctx context.Context) ToolchainStatus {
	// K09: FibPolyglotte/contracts/lancement.ts invokes exact "python" (not "python3").
	path, err := s.lookPath("python")
	if err != nil {
		if s.goos == "linux" {
			if p3, err3 := s.lookPath("python3"); err3 == nil {
				return ToolchainStatus{
					Name:      "python",
					Path:      p3,
					Available: false,
					Note:      "K09: binaire `python` absent sur PATH (`python3` trouvé, mais FibPolyglotte invoque `python`)",
				}
			}
			return ToolchainStatus{Name: "python", Available: false, Note: "python introuvable sur PATH"}
		}
		// macOS fallback check if python not symlinked
		if s.goos == "darwin" {
			if p3, err3 := s.lookPath("python3"); err3 == nil {
				path = p3
			} else {
				return ToolchainStatus{Name: "python", Available: false, Note: "python/python3 introuvable sur PATH"}
			}
		} else {
			return ToolchainStatus{Name: "python", Available: false, Note: "python introuvable sur PATH"}
		}
	}

	bin := "python"
	if strings.HasSuffix(path, "python3") {
		bin = "python3"
	}
	stdout, stderr, _, runErr := s.runProbe(ctx, bin, "--version")
	ver := firstLine(stdout)
	if ver == "" {
		ver = firstLine(stderr)
	}
	if runErr != nil && ver == "" {
		return ToolchainStatus{Name: "python", Path: path, Available: false, Note: runErr.Error()}
	}
	tc := ToolchainStatus{Name: "python", Path: path, Version: ver, Available: true}
	if m := rePythonVer.FindStringSubmatch(ver); len(m) == 3 {
		maj, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		if maj < 3 || (maj == 3 && min < 12) {
			tc.Available = false
			tc.Note = "Python >= 3.12 requis"
		}
	}
	return tc
}

var reMemAvailKB = regexp.MustCompile(`MemAvailable:\s+(\d+)\s*kB`)

func (s *Service) probeWSL(ctx context.Context) (ready bool, memAvailBytes string) {
	if s.goos != "windows" {
		return false, ""
	}
	if _, err := s.lookPath("wsl"); err != nil {
		return false, ""
	}
	stdout, _, exitCode, err := s.runProbe(ctx, "wsl", "-e", "grep", "MemAvailable", "/proc/meminfo")
	if err != nil || exitCode != 0 {
		return false, ""
	}
	if m := reMemAvailKB.FindStringSubmatch(stdout); len(m) == 2 {
		if kb, parseErr := strconv.ParseUint(m[1], 10, 64); parseErr == nil {
			memAvailBytes = config.FormatUint64Decimal(kb * 1024)
		}
	}
	return true, memAvailBytes
}

func (s *Service) probeGPU(ctx context.Context) *GPUStaticInfo {
	if s.goos == "darwin" {
		return nil
	}
	if _, err := s.lookPath("nvidia-smi"); err != nil {
		return nil
	}
	stdout, _, exitCode, err := s.runProbe(
		ctx,
		"nvidia-smi",
		"--query-gpu=name,driver_version,memory.total,memory.free",
		"--format=csv,noheader,nounits",
	)
	if err != nil || exitCode != 0 {
		return nil
	}
	line := firstLine(stdout)
	if line == "" {
		return nil
	}
	parts := strings.Split(line, ",")
	if len(parts) < 4 {
		return nil
	}
	totalMiB, err1 := strconv.Atoi(strings.TrimSpace(parts[2]))
	freeMiB, err2 := strconv.Atoi(strings.TrimSpace(parts[3]))
	if err1 != nil || err2 != nil {
		return nil
	}
	name := strings.TrimSpace(parts[0])
	return &GPUStaticInfo{
		Name:         name,
		Driver:       strings.TrimSpace(parts[1]),
		VRAMTotalMiB: totalMiB,
		VRAMFreeMiB:  freeMiB,
		FP64Ratio:    estimateFP64Ratio(name),
	}
}

func estimateFP64Ratio(gpuName string) int {
	upper := strings.ToUpper(gpuName)
	for _, fast := range []string{"A100", "H100", "H200", "V100", "P100", "A30", "B100", "B200"} {
		if strings.Contains(upper, fast) {
			return 2
		}
	}
	return 64
}

func (s *Service) probeFibCPU(ctx context.Context, bins map[runner.TargetID]string) ([]TargetStatus, bool) {
	exe := ""
	if s.goos == "windows" {
		exe = ".exe"
	}
	fibCPUDir := filepath.Join(s.repoRoot, "FibCPU")
	binPath := filepath.Join(fibCPUDir, "fibcalc"+exe)

	cpuTargets := []runner.TargetID{runner.FibCPUFast, runner.FibCPUMatrix, runner.FibCPUFFT, runner.FibCPUAll}
	state := StateMissing
	skipReason := "binaire FibCPU/fibcalc" + exe + " manquant"
	var builtAt *time.Time

	if info, err := os.Stat(binPath); err == nil && !info.IsDir() {
		mod := info.ModTime().UTC()
		builtAt = &mod
		stale, staleErr := IsStaleAgainstSources(info.ModTime(), []string{fibCPUDir}, IsGoSourceFile)
		if staleErr == nil && stale {
			state = StateStale
			skipReason = "sources FibCPU plus récentes que le binaire"
		} else {
			state = StateReady
			skipReason = ""
		}
	}

	out := make([]TargetStatus, 0, len(cpuTargets)+1)
	for _, id := range cpuTargets {
		ti, _ := runner.DefaultTargetInfo(id)
		ti.Available = state == StateReady || state == StateStale
		ti.SkipReason = skipReason
		ts := TargetStatus{
			Info:       ti,
			State:      state,
			SkipReason: skipReason,
			BuiltAt:    builtAt,
		}
		if state == StateReady || state == StateStale {
			ts.BinaryPath = binPath
			bins[id] = binPath
		}
		out = append(out, ts)
	}

	// FR-CPU-04: probe `fibcalc --help` stderr for `-algo gmp`.
	gmpAvailable := false
	if state == StateReady || state == StateStale {
		stdout, stderr, _, _ := s.runProbe(ctx, binPath, "--help")
		if mentionsGMP(stderr) || mentionsGMP(stdout) {
			gmpAvailable = true
			bins[config.TargetFibCPUGMP] = binPath
			out = append(out, TargetStatus{
				Info: runner.TargetInfo{
					ID:                    config.TargetFibCPUGMP,
					Approach:              runner.ApproachFibCPU,
					Available:             true,
					SkipReason:            skipReason,
					MaxSingleN:            10_000_000_000,
					SupportsList:          true,
					SupportsSci:           true,
					SupportsRawFIBCStdout: true,
				},
				State:      state,
				BinaryPath: binPath,
				SkipReason: skipReason,
				BuiltAt:    builtAt,
			})
		}
	}

	return out, gmpAvailable
}

var reGMPWord = regexp.MustCompile(`(?i)\bgmp\b`)

func mentionsGMP(text string) bool {
	return reGMPWord.MatchString(text)
}

func (s *Service) probeFibPolyglotte(nodeOK, pyOK bool, bins map[runner.TargetID]string) []TargetStatus {
	exe := ""
	if s.goos == "windows" {
		exe = ".exe"
	}
	polyDir := filepath.Join(s.repoRoot, "FibPolyglotte")
	out := make([]TargetStatus, 0, 4)

	// 1. poly:go
	out = append(out, probeCompiledTarget(
		runner.PolyGo,
		filepath.Join(polyDir, ".build", "fib"+exe),
		[]string{filepath.Join(polyDir, "go")},
		IsGoSourceFile,
		bins,
	))

	// 2. poly:rust
	out = append(out, probeCompiledTarget(
		runner.PolyRust,
		filepath.Join(polyDir, "rust", "target", "release", "fib"+exe),
		[]string{filepath.Join(polyDir, "rust")},
		IsRustSourceFile,
		bins,
	))

	// 3. poly:ts
	if !nodeOK {
		ti, _ := runner.DefaultTargetInfo(runner.PolyTS)
		ti.SkipReason = "node introuvable sur PATH"
		out = append(out, TargetStatus{Info: ti, State: StateUnavailable, SkipReason: ti.SkipReason})
	} else {
		out = append(out, probeCompiledTarget(
			runner.PolyTS,
			filepath.Join(polyDir, ".build", "ts", "cli.js"),
			[]string{filepath.Join(polyDir, "ts")},
			IsTSSourceFile,
			bins,
		))
	}

	// 4. poly:py
	tiPy, _ := runner.DefaultTargetInfo(runner.PolyPy)
	pyScript := filepath.Join(polyDir, "python", "fib.py")
	switch {
	case !pyOK:
		tiPy.SkipReason = "python >= 3.12 introuvable sur PATH"
		out = append(out, TargetStatus{Info: tiPy, State: StateUnavailable, SkipReason: tiPy.SkipReason})
	case !fileExists(pyScript):
		tiPy.SkipReason = "script FibPolyglotte/python/fib.py manquant"
		out = append(out, TargetStatus{Info: tiPy, State: StateMissing, SkipReason: tiPy.SkipReason})
	default:
		tiPy.Available = true
		bins[runner.PolyPy] = pyScript
		var builtAt *time.Time
		if info, err := os.Stat(pyScript); err == nil {
			mod := info.ModTime().UTC()
			builtAt = &mod
		}
		out = append(out, TargetStatus{
			Info:       tiPy,
			State:      StateReady,
			BinaryPath: pyScript,
			BuiltAt:    builtAt,
		})
	}

	return out
}

func probeCompiledTarget(
	id runner.TargetID,
	binPath string,
	srcDirs []string,
	match func(string) bool,
	bins map[runner.TargetID]string,
) TargetStatus {
	ti, _ := runner.DefaultTargetInfo(id)
	info, err := os.Stat(binPath)
	if err != nil || info.IsDir() {
		ti.SkipReason = "binaire manquant : " + filepath.Base(binPath)
		return TargetStatus{Info: ti, State: StateMissing, SkipReason: ti.SkipReason}
	}
	mod := info.ModTime().UTC()
	stale, staleErr := IsStaleAgainstSources(info.ModTime(), srcDirs, match)
	ti.Available = true
	bins[id] = binPath
	if staleErr == nil && stale {
		ti.SkipReason = "sources plus récentes que le binaire"
		return TargetStatus{
			Info:       ti,
			State:      StateStale,
			BinaryPath: binPath,
			SkipReason: ti.SkipReason,
			BuiltAt:    &mod,
		}
	}
	return TargetStatus{
		Info:       ti,
		State:      StateReady,
		BinaryPath: binPath,
		BuiltAt:    &mod,
	}
}

func (s *Service) probeFibGPU(wslReady, hasGPU bool, bins map[runner.TargetID]string) []TargetStatus {
	gpuTargets := []runner.TargetID{runner.FibGPUFlint, runner.FibGPUCudaNTT, runner.FibGPUCudaCuFFT}

	if s.goos == "darwin" {
		return unavailableTargets(gpuTargets, "moteurs locaux FibGPU indisponibles sur macOS (Linux/WSL2 requis)")
	}
	if s.goos == "windows" && !wslReady {
		return unavailableTargets(gpuTargets, "WSL2 indisponible sur cet hôte Windows")
	}

	fibGPUDir := filepath.Join(s.repoRoot, "FibGPU")
	fibgpuELF := filepath.Join(fibGPUDir, "build", "fibgpu")
	flintELF := filepath.Join(fibGPUDir, "build", "fib_flint")
	cudaELF := filepath.Join(fibGPUDir, "build", "fib_cuda")

	fibgpuInfo, fibgpuErr := os.Stat(fibgpuELF)
	hasFibGPU := fibgpuErr == nil && !fibgpuInfo.IsDir()
	fibgpuGoStale := false
	if hasFibGPU {
		if stale, err := IsStaleAgainstSources(fibgpuInfo.ModTime(), []string{fibGPUDir}, IsGoSourceFile); err == nil {
			fibgpuGoStale = stale
		}
	}

	execPath := fibgpuELF
	if s.goos == "windows" {
		execPath = runner.ToWSLPath(fibgpuELF)
	}

	out := make([]TargetStatus, 0, 3)

	// 1. fibgpu:cpu-flint
	tiFlint, _ := runner.DefaultTargetInfo(runner.FibGPUFlint)
	flintInfo, flintErr := os.Stat(flintELF)
	if !hasFibGPU || flintErr != nil || flintInfo.IsDir() {
		tiFlint.SkipReason = "binaire ELF FibGPU/build/fibgpu ou fib_flint manquant"
		out = append(out, TargetStatus{Info: tiFlint, State: StateMissing, SkipReason: tiFlint.SkipReason})
	} else {
		flintStale, _ := IsStaleAgainstSources(flintInfo.ModTime(), []string{filepath.Join(fibGPUDir, "native", "flint")}, IsFibGPUNativeSourceFile)
		mod := flintInfo.ModTime().UTC()
		tiFlint.Available = true
		bins[runner.FibGPUFlint] = execPath
		if fibgpuGoStale || flintStale {
			tiFlint.SkipReason = "sources FibGPU/FLINT plus récentes que le binaire ELF"
			out = append(out, TargetStatus{
				Info:       tiFlint,
				State:      StateStale,
				BinaryPath: execPath,
				SkipReason: tiFlint.SkipReason,
				BuiltAt:    &mod,
			})
		} else {
			out = append(out, TargetStatus{
				Info:       tiFlint,
				State:      StateReady,
				BinaryPath: execPath,
				BuiltAt:    &mod,
			})
		}
	}

	// 2. fibgpu:cuda-ntt & fibgpu:cuda-cufft
	for _, id := range []runner.TargetID{runner.FibGPUCudaNTT, runner.FibGPUCudaCuFFT} {
		ti, _ := runner.DefaultTargetInfo(id)
		cudaInfo, cudaErr := os.Stat(cudaELF)
		switch {
		case !hasGPU:
			ti.SkipReason = "aucun GPU CUDA local détecté via nvidia-smi"
			out = append(out, TargetStatus{Info: ti, State: StateUnavailable, SkipReason: ti.SkipReason})
		case !hasFibGPU || cudaErr != nil || cudaInfo.IsDir():
			ti.SkipReason = "binaire ELF FibGPU/build/fibgpu ou fib_cuda manquant"
			out = append(out, TargetStatus{Info: ti, State: StateMissing, SkipReason: ti.SkipReason})
		default:
			cudaStale, _ := IsStaleAgainstSources(cudaInfo.ModTime(), []string{filepath.Join(fibGPUDir, "native", "cuda")}, IsFibGPUNativeSourceFile)
			mod := cudaInfo.ModTime().UTC()
			ti.Available = true
			bins[id] = execPath
			if fibgpuGoStale || cudaStale {
				ti.SkipReason = "sources FibGPU/CUDA plus récentes que le binaire ELF"
				out = append(out, TargetStatus{
					Info:       ti,
					State:      StateStale,
					BinaryPath: execPath,
					SkipReason: ti.SkipReason,
					BuiltAt:    &mod,
				})
			} else {
				out = append(out, TargetStatus{
					Info:       ti,
					State:      StateReady,
					BinaryPath: execPath,
					BuiltAt:    &mod,
				})
			}
		}
	}

	return out
}

func (s *Service) probeFibCPUGPU(wslReady, hasGPU bool, bins map[runner.TargetID]string) []TargetStatus {
	out := make([]TargetStatus, 0, 2)
	fibCPUGPUDir := filepath.Join(s.repoRoot, "FibCPUGPU")
	exe := ""
	if s.goos == "windows" {
		exe = ".exe"
	}
	cliBin := filepath.Join(fibCPUGPUDir, "build", "fibcpugpu"+exe)
	cliInfo, cliErr := os.Stat(cliBin)
	hasCLI := cliErr == nil && !cliInfo.IsDir()
	cliGoStale := false
	if hasCLI {
		if stale, err := IsStaleAgainstSources(cliInfo.ModTime(), []string{fibCPUGPUDir}, IsGoSourceFile); err == nil {
			cliGoStale = stale
		}
	}

	// 1. fibcpugpu:cpu (native Windows worker or WSL2 ELF fallback on Windows, native ELF on Linux).
	tiCPU, _ := runner.DefaultTargetInfo(runner.FibCPUGPUCPU)
	cpuWorkerNative := filepath.Join(fibCPUGPUDir, "build", "fibcpugpu-cpu"+exe)
	cpuWorkerWSL := filepath.Join(fibCPUGPUDir, "build", "fibcpugpu-cpu")
	cpuInfo, cpuErr := os.Stat(cpuWorkerNative)
	hasCPUWorker := cpuErr == nil && !cpuInfo.IsDir()
	if !hasCPUWorker && s.goos == "windows" && wslReady {
		if info, err := os.Stat(cpuWorkerWSL); err == nil && !info.IsDir() {
			cpuInfo = info
			hasCPUWorker = true
		}
	}
	if !hasCLI || !hasCPUWorker {
		tiCPU.SkipReason = "binaire FibCPUGPU/build/fibcpugpu ou fibcpugpu-cpu manquant"
		out = append(out, TargetStatus{Info: tiCPU, State: StateMissing, SkipReason: tiCPU.SkipReason})
	} else {
		cpuStale, _ := IsStaleAgainstSources(
			cpuInfo.ModTime(),
			[]string{filepath.Join(fibCPUGPUDir, "engines", "cpu"), filepath.Join(fibCPUGPUDir, "engines", "common")},
			IsFibGPUNativeSourceFile,
		)
		mod := cpuInfo.ModTime().UTC()
		tiCPU.Available = true
		bins[runner.FibCPUGPUCPU] = cliBin
		if cliGoStale || cpuStale {
			tiCPU.SkipReason = "sources FibCPUGPU/CPU plus récentes que le binaire"
			out = append(out, TargetStatus{
				Info:       tiCPU,
				State:      StateStale,
				BinaryPath: cliBin,
				SkipReason: tiCPU.SkipReason,
				BuiltAt:    &mod,
			})
		} else {
			out = append(out, TargetStatus{
				Info:       tiCPU,
				State:      StateReady,
				BinaryPath: cliBin,
				BuiltAt:    &mod,
			})
		}
	}

	// 2. fibcpugpu:cuda (CUDA ELF worker via Linux or Windows WSL2 delegation).
	tiCUDA, _ := runner.DefaultTargetInfo(runner.FibCPUGPUCUDA)
	cudaELF := filepath.Join(fibCPUGPUDir, "build", "fibcpugpu-cuda")
	cudaInfo, cudaErr := os.Stat(cudaELF)
	switch {
	case s.goos == "darwin":
		tiCUDA.SkipReason = "moteur CUDA FibCPUGPU indisponible sur macOS (Linux/WSL2 requis)"
		out = append(out, TargetStatus{Info: tiCUDA, State: StateUnavailable, SkipReason: tiCUDA.SkipReason})
	case s.goos == "windows" && !wslReady:
		tiCUDA.SkipReason = "WSL2 indisponible : FibCPUGPU CUDA requiert WSL2 sur Windows"
		out = append(out, TargetStatus{Info: tiCUDA, State: StateUnavailable, SkipReason: tiCUDA.SkipReason})
	case !hasGPU:
		tiCUDA.SkipReason = "aucun GPU CUDA local détecté via nvidia-smi"
		out = append(out, TargetStatus{Info: tiCUDA, State: StateUnavailable, SkipReason: tiCUDA.SkipReason})
	case !hasCLI || cudaErr != nil || cudaInfo.IsDir():
		tiCUDA.SkipReason = "binaire ELF FibCPUGPU/build/fibcpugpu ou fibcpugpu-cuda manquant"
		out = append(out, TargetStatus{Info: tiCUDA, State: StateMissing, SkipReason: tiCUDA.SkipReason})
	default:
		cudaStale, _ := IsStaleAgainstSources(
			cudaInfo.ModTime(),
			[]string{filepath.Join(fibCPUGPUDir, "engines", "cuda"), filepath.Join(fibCPUGPUDir, "engines", "common")},
			IsFibGPUNativeSourceFile,
		)
		mod := cudaInfo.ModTime().UTC()
		tiCUDA.Available = true
		bins[runner.FibCPUGPUCUDA] = cliBin
		if cliGoStale || cudaStale {
			tiCUDA.SkipReason = "sources FibCPUGPU/CUDA plus récentes que le binaire ELF"
			out = append(out, TargetStatus{
				Info:       tiCUDA,
				State:      StateStale,
				BinaryPath: cliBin,
				SkipReason: tiCUDA.SkipReason,
				BuiltAt:    &mod,
			})
		} else {
			out = append(out, TargetStatus{
				Info:       tiCUDA,
				State:      StateReady,
				BinaryPath: cliBin,
				BuiltAt:    &mod,
			})
		}
	}

	return out
}

func unavailableTargets(ids []runner.TargetID, reason string) []TargetStatus {
	out := make([]TargetStatus, 0, len(ids))
	for _, id := range ids {
		ti, _ := runner.DefaultTargetInfo(id)
		ti.SkipReason = reason
		out = append(out, TargetStatus{Info: ti, State: StateUnavailable, SkipReason: reason})
	}
	return out
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

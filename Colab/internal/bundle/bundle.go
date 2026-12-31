package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	minGoMajor = 1
	minGoMinor = 26
	minGoPatch = 1

	maxRepoWalkDepth  = 8
	headerReadBytes   = 4096
	maxPEHeaderOffset = 1 << 20
	maxMachOFatArches = 16

	elfClass64        byte   = 2
	elfData2LSB       byte   = 1
	elfMachineAMD64   uint16 = 62
	elfMachineARM64   uint16 = 183
	peMachineAMD64    uint16 = 0x8664
	peMachineARM64    uint16 = 0xAA64
	machOMagic64      uint32 = 0xFEEDFACF
	machOFatMagic     uint32 = 0xCAFEBABE
	machOFatMagic64   uint32 = 0xCAFEBABF
	machOCPUTypeAMD64 uint32 = 0x01000007
	machOCPUTypeARM64 uint32 = 0x0100000C
)

var (
	// ErrUnsupportedArch indicates an unrecognized or unsupported remote target architecture.
	ErrUnsupportedArch = errors.New("bundle: unsupported target architecture")
	// ErrRepoPathsNotFound indicates sibling CPU/ and GPU/ modules could not be located.
	ErrRepoPathsNotFound = errors.New("bundle: could not locate sibling CPU/ and GPU/ modules")

	errStalePrebuilt = errors.New("stale prebuilt binary")
)

// RepoPaths identifies the sibling CPU/ and GPU/ module roots in the Fib monorepo.
type RepoPaths struct {
	CPUDir string
	GPUDir string
}

// BuildLinuxOptions configures local cross-compilation for remote Linux VMs
// (linux/amd64 default, linux/arm64 supported via TargetArch).
type BuildLinuxOptions struct {
	StagingDir   string
	TargetArch   string
	BuildCPU     bool
	BuildGPU     bool
	BuildEngines bool
	GoBin        string
}

// LinuxArtifacts holds the paths and SHA-256 digests of staged Linux deployment artifacts.
type LinuxArtifacts struct {
	TargetArch       string
	FibcalcPath      string
	FibcalcSHA256    string
	FibtitanPath     string
	FibtitanSHA256   string
	EnginesTarGzPath string
	EnginesSHA256    string
	BundleSHA256     string
}

// GoArchFromUname maps a POSIX `uname -m` or Go architecture identifier to a
// supported Linux GOARCH ("amd64" default when empty, or "arm64").
func GoArchFromUname(unameM string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(unameM)) {
	case "", "x86_64", "amd64":
		return "amd64", nil
	case "aarch64", "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("%w: %q (supported: x86_64/amd64, aarch64/arm64)", ErrUnsupportedArch, unameM)
	}
}

// BuildHostOptions configures native host binaries for local verification and 0-CU E2E tests.
type BuildHostOptions struct {
	StagingDir    string
	BuildCPU      bool
	BuildGPU      bool
	ReusePrebuilt bool
	GoBin         string
}

// HostArtifacts holds paths to native host executables (.exe on Windows).
type HostArtifacts struct {
	FibcalcPath  string
	FibtitanPath string
}

// ResolveRepoPaths locates sibling CPU/ and GPU/ directories relative to startDir
// (walking upward if needed). When startDir is empty, it probes FIBCOLAB_REPO_ROOT,
// the current working directory, and the running executable's directory (including
// symlink target) so binaries launched outside the monorepo still resolve cleanly.
func ResolveRepoPaths(startDir string) (RepoPaths, error) {
	return resolveRepoPathsWith(startDir, os.Getwd, os.Executable, os.Getenv("FIBCOLAB_REPO_ROOT"))
}

func resolveRepoPathsWith(
	startDir string,
	getwdFn func() (string, error),
	execPathFn func() (string, error),
	envRoot string,
) (RepoPaths, error) {
	trimmed := strings.TrimSpace(startDir)
	if trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return RepoPaths{}, err
		}
		if paths, ok := walkRepoPaths(abs); ok {
			return paths, nil
		}
		return RepoPaths{}, fmt.Errorf("%w from %s; run inside the Fib monorepo or set FIBCOLAB_REPO_ROOT",
			ErrRepoPathsNotFound, abs)
	}

	candidates := collectAutoRepoRoots(getwdFn, execPathFn, envRoot)
	searched := make([]string, 0, len(candidates))
	for _, cand := range candidates {
		abs, err := filepath.Abs(cand)
		if err != nil {
			continue
		}
		searched = append(searched, abs)
		if paths, ok := walkRepoPaths(abs); ok {
			return paths, nil
		}
	}
	return RepoPaths{}, fmt.Errorf("%w (searched: %s); run inside the Fib monorepo or set FIBCOLAB_REPO_ROOT",
		ErrRepoPathsNotFound, strings.Join(searched, ", "))
}

func collectAutoRepoRoots(
	getwdFn func() (string, error),
	execPathFn func() (string, error),
	envRoot string,
) []string {
	var roots []string
	addUnique := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || slices.Contains(roots, dir) {
			return
		}
		roots = append(roots, dir)
	}
	addUnique(envRoot)
	if cwd, err := getwdFn(); err == nil {
		addUnique(cwd)
	}
	if exe, err := execPathFn(); err == nil && strings.TrimSpace(exe) != "" {
		addUnique(filepath.Dir(exe))
		if realExe, sErr := filepath.EvalSymlinks(exe); sErr == nil {
			addUnique(filepath.Dir(realExe))
		}
	}
	return roots
}

func walkRepoPaths(abs string) (RepoPaths, bool) {
	cur := abs
	for range maxRepoWalkDepth {
		cpuDir := filepath.Join(cur, "CPU")
		gpuDir := filepath.Join(cur, "GPU")
		if hasGoMod(cpuDir) && hasGoMod(gpuDir) {
			return RepoPaths{CPUDir: cpuDir, GPUDir: gpuDir}, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return RepoPaths{}, false
}

func hasGoMod(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil && !info.IsDir()
}

type goSemVer struct {
	major int
	minor int
	patch int
}

type goBuildSpec struct {
	goBin     string
	moduleDir string
	goos      string
	goarch    string
	outPath   string
	pkg       string
	pgoAuto   bool
	strip     bool
}

type engineFileEntry struct {
	relPath string
	mode    int64
}

func validateRepoPathsForTargets(paths RepoPaths, needCPU, needGPU bool) error {
	if needCPU && strings.TrimSpace(paths.CPUDir) == "" {
		return fmt.Errorf("%w: CPUDir is empty; run inside the Fib monorepo or set FIBCOLAB_REPO_ROOT", ErrRepoPathsNotFound)
	}
	if needGPU && strings.TrimSpace(paths.GPUDir) == "" {
		return fmt.Errorf("%w: GPUDir is empty; run inside the Fib monorepo or set FIBCOLAB_REPO_ROOT", ErrRepoPathsNotFound)
	}
	return nil
}

// BuildLocalLinuxArtifacts cross-compiles fibcalc and/or fibtitan for linux/<TargetArch>
// (CGO_ENABLED=0, -ldflags=-s -w, defaulting to linux/amd64, also supporting linux/arm64)
// in parallel and builds a deterministic engines.tar.gz archive before any remote VM is
// used (0 CU).
func BuildLocalLinuxArtifacts(ctx context.Context, paths RepoPaths, opts BuildLinuxOptions) (*LinuxArtifacts, error) {
	if strings.TrimSpace(opts.StagingDir) == "" {
		return nil, errors.New("bundle: StagingDir is required")
	}
	targetArch, err := GoArchFromUname(opts.TargetArch)
	if err != nil {
		return nil, err
	}
	if vErr := validateRepoPathsForTargets(paths, opts.BuildCPU, opts.BuildGPU || opts.BuildEngines); vErr != nil {
		return nil, vErr
	}
	var goBin string
	if opts.BuildCPU || opts.BuildGPU {
		goBin, err = resolveGoBin(ctx, opts.GoBin)
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(opts.StagingDir, 0o700); err != nil {
		return nil, fmt.Errorf("bundle: create staging dir: %w", err)
	}
	res := &LinuxArtifacts{TargetArch: targetArch}
	if err := buildLinuxTargetsParallel(ctx, paths, opts, targetArch, goBin, res); err != nil {
		return nil, err
	}

	h := sha256.New()
	_, _ = io.WriteString(h, res.FibcalcSHA256+"\n"+res.FibtitanSHA256+"\n"+res.EnginesSHA256+"\n")
	res.BundleSHA256 = hex.EncodeToString(h.Sum(nil))
	return res, nil
}

func buildLinuxTargetsParallel(
	ctx context.Context,
	paths RepoPaths,
	opts BuildLinuxOptions,
	targetArch, goBin string,
	res *LinuxArtifacts,
) error {
	buildCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	runAsync := func(fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				cancel()
			}
		}()
	}

	if opts.BuildCPU {
		runAsync(func() error {
			dst, sum, bErr := buildAndHashBinary(buildCtx, goBuildSpec{
				goBin: goBin, moduleDir: paths.CPUDir, goos: "linux", goarch: targetArch,
				outPath: filepath.Join(opts.StagingDir, "fibcalc"), pkg: "./cmd/fibcalc",
				pgoAuto: true, strip: true,
			})
			if bErr != nil {
				return fmt.Errorf("bundle: cross-build fibcalc: %w", bErr)
			}
			mu.Lock()
			res.FibcalcPath, res.FibcalcSHA256 = dst, sum
			mu.Unlock()
			return nil
		})
	}
	if opts.BuildGPU {
		runAsync(func() error {
			dst, sum, bErr := buildAndHashBinary(buildCtx, goBuildSpec{
				goBin: goBin, moduleDir: paths.GPUDir, goos: "linux", goarch: targetArch,
				outPath: filepath.Join(opts.StagingDir, "fibtitan"), pkg: "./cmd/fibtitan",
				strip: true,
			})
			if bErr != nil {
				return fmt.Errorf("bundle: cross-build fibtitan: %w", bErr)
			}
			mu.Lock()
			res.FibtitanPath, res.FibtitanSHA256 = dst, sum
			mu.Unlock()
			return nil
		})
	}
	if opts.BuildEngines {
		runAsync(func() error {
			tarBytes, sum, eErr := BuildEnginesTarGz(paths.GPUDir)
			if eErr != nil {
				return eErr
			}
			dst := filepath.Join(opts.StagingDir, "engines.tar.gz")
			if wErr := os.WriteFile(dst, tarBytes, 0o600); wErr != nil {
				return fmt.Errorf("bundle: write engines.tar.gz: %w", wErr)
			}
			mu.Lock()
			res.EnginesTarGzPath, res.EnginesSHA256 = dst, sum
			mu.Unlock()
			return nil
		})
	}

	wg.Wait()
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func buildAndHashBinary(ctx context.Context, spec goBuildSpec) (path, sum string, err error) {
	if bErr := runGoBuild(ctx, spec); bErr != nil {
		return "", "", bErr
	}
	sum, err = sha256File(spec.outPath)
	if err != nil {
		return "", "", err
	}
	return spec.outPath, sum, nil
}

// BuildLocalHostArtifacts builds (or reuses verified fresh, matching-arch prebuilt)
// native host executables of fibcalc and/or fibtitan in parallel for local
// cryptographic verification (C3).
func BuildLocalHostArtifacts(ctx context.Context, paths RepoPaths, opts BuildHostOptions) (*HostArtifacts, error) {
	if strings.TrimSpace(opts.StagingDir) == "" {
		return nil, errors.New("bundle: StagingDir is required")
	}
	if err := validateRepoPathsForTargets(paths, opts.BuildCPU, opts.BuildGPU); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(opts.StagingDir, 0o700); err != nil {
		return nil, fmt.Errorf("bundle: create host staging dir: %w", err)
	}
	ext := hostExeExt(runtime.GOOS)
	res := &HostArtifacts{}

	needGPU := opts.BuildGPU
	if needGPU && opts.ReusePrebuilt {
		prebuilt := filepath.Join(paths.GPUDir, "build", "fibtitan"+ext)
		if canReusePrebuilt(prebuilt, paths.GPUDir, runtime.GOOS, runtime.GOARCH) {
			res.FibtitanPath = prebuilt
			needGPU = false
		}
	}
	needCPU := opts.BuildCPU
	if needCPU && opts.ReusePrebuilt {
		prebuilt := filepath.Join(paths.CPUDir, "build", "fibcalc"+ext)
		if canReusePrebuilt(prebuilt, paths.CPUDir, runtime.GOOS, runtime.GOARCH) {
			res.FibcalcPath = prebuilt
			needCPU = false
		}
	}
	if !needGPU && !needCPU {
		return res, nil
	}

	goBin, err := resolveGoBin(ctx, opts.GoBin)
	if err != nil {
		return nil, err
	}
	if err := buildHostTargetsParallel(ctx, paths, opts.StagingDir, ext, goBin, needGPU, needCPU, res); err != nil {
		return nil, err
	}
	return res, nil
}

func buildHostTargetsParallel(
	ctx context.Context,
	paths RepoPaths,
	stagingDir, ext, goBin string,
	needGPU, needCPU bool,
	res *HostArtifacts,
) error {
	buildCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	runAsync := func(fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				cancel()
			}
		}()
	}

	if needGPU {
		runAsync(func() error {
			dst := filepath.Join(stagingDir, "fibtitan"+ext)
			if bErr := runGoBuild(buildCtx, goBuildSpec{
				goBin: goBin, moduleDir: paths.GPUDir, goos: runtime.GOOS, goarch: runtime.GOARCH,
				outPath: dst, pkg: "./cmd/fibtitan",
			}); bErr != nil {
				return fmt.Errorf("bundle: build host fibtitan: %w", bErr)
			}
			mu.Lock()
			res.FibtitanPath = dst
			mu.Unlock()
			return nil
		})
	}
	if needCPU {
		runAsync(func() error {
			dst := filepath.Join(stagingDir, "fibcalc"+ext)
			if bErr := runGoBuild(buildCtx, goBuildSpec{
				goBin: goBin, moduleDir: paths.CPUDir, goos: runtime.GOOS, goarch: runtime.GOARCH,
				outPath: dst, pkg: "./cmd/fibcalc", pgoAuto: true,
			}); bErr != nil {
				return fmt.Errorf("bundle: build host fibcalc: %w", bErr)
			}
			mu.Lock()
			res.FibcalcPath = dst
			mu.Unlock()
			return nil
		})
	}

	wg.Wait()
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func hostExeExt(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

// BuildEnginesTarGz creates a deterministic in-memory tar.gz archive of
// GPU/engines/{common,cpu,cuda}/ excluding tests/, build/, and compiled artifacts.
func BuildEnginesTarGz(gpuDir string) (archiveBytes []byte, sha256Hex string, err error) {
	entries, err := collectEngineFiles(gpuDir)
	if err != nil {
		return nil, "", err
	}
	return writeEnginesTarGz(gpuDir, entries)
}

func collectEngineFiles(gpuDir string) ([]engineFileEntry, error) {
	enginesRoot := filepath.Join(gpuDir, "engines")
	var entries []engineFileEntry
	for _, sub := range []string{"common", "cpu", "cuda"} {
		subAbs := filepath.Join(enginesRoot, sub)
		if _, statErr := os.Stat(subAbs); statErr != nil {
			return nil, fmt.Errorf("bundle: missing GPU/engines/%s: %w", sub, statErr)
		}
		walkErr := filepath.WalkDir(subAbs, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				if d.Name() == "tests" || d.Name() == "build" || d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if isExcludedEngineFile(d.Name()) {
				return nil
			}
			relFromGPU, rErr := filepath.Rel(gpuDir, path)
			if rErr != nil {
				return rErr
			}
			mode := int64(0o644)
			if strings.HasSuffix(d.Name(), ".sh") {
				mode = 0o755
			}
			entries = append(entries, engineFileEntry{relPath: filepath.ToSlash(relFromGPU), mode: mode})
			return nil
		})
		if walkErr != nil {
			return nil, fmt.Errorf("bundle: walk %s: %w", subAbs, walkErr)
		}
	}
	slices.SortFunc(entries, func(a, b engineFileEntry) int {
		return strings.Compare(a.relPath, b.relPath)
	})
	return entries, nil
}

func writeEnginesTarGz(gpuDir string, entries []engineFileEntry) (archiveBytes []byte, sha256Hex string, err error) {
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, "", err
	}
	gz.ModTime = time.Unix(0, 0).UTC()
	gz.OS = 255
	tw := tar.NewWriter(gz)

	root, err := os.OpenRoot(gpuDir)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = root.Close() }()

	for _, e := range entries {
		data, rErr := root.ReadFile(filepath.FromSlash(e.relPath))
		if rErr != nil {
			return nil, "", fmt.Errorf("bundle: read %s: %w", e.relPath, rErr)
		}
		hdr := &tar.Header{
			Name:     e.relPath,
			Mode:     e.mode,
			Size:     int64(len(data)),
			ModTime:  time.Unix(0, 0).UTC(),
			Typeflag: tar.TypeReg,
			Format:   tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, "", err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, "", err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, "", err
	}
	if err := gz.Close(); err != nil {
		return nil, "", err
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

func isExcludedEngineFile(name string) bool {
	for _, suf := range []string{".o", ".a", ".so", ".exe", ".gcda", ".gcno", ".gcov", ".d", ".tmp", ".log"} {
		if strings.HasSuffix(name, suf) {
			return true
		}
	}
	return false
}

func resolveGoBin(ctx context.Context, explicit string) (string, error) {
	return resolveGoBinWith(ctx, explicit, probeGoVersion, discoverGoCandidates)
}

func resolveGoBinWith(
	ctx context.Context,
	explicit string,
	probeFn func(context.Context, string) (string, error),
	discoverFn func() []string,
) (string, error) {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		if err := validateExplicitGoBin(explicit); err != nil {
			return "", err
		}
		raw, err := probeFn(ctx, explicit)
		if err != nil {
			return "", fmt.Errorf("bundle: probe GoBin %q: %w", explicit, err)
		}
		ver, ok := parseGoVersion(raw)
		if !ok || !isSupportedGoVersion(ver) {
			return "", fmt.Errorf("bundle: GoBin %q reports %q, require >= go%d.%d.%d",
				explicit, raw, minGoMajor, minGoMinor, minGoPatch)
		}
		return explicit, nil
	}

	rawPath, pathErr := probeFn(ctx, "go")
	if pathErr == nil {
		if ver, ok := parseGoVersion(rawPath); ok && isSupportedGoVersion(ver) {
			return "go", nil
		}
	}

	bestBin, found := pickBestGoCandidate(ctx, discoverFn(), probeFn)
	if found {
		return bestBin, nil
	}

	detail := fmt.Sprintf("%q", rawPath)
	if pathErr != nil {
		detail = pathErr.Error()
	}
	return "", fmt.Errorf("bundle: no Go toolchain >= go%d.%d.%d found (PATH go: %s); set GoBin or install Go >= go%d.%d.%d",
		minGoMajor, minGoMinor, minGoPatch, detail, minGoMajor, minGoMinor, minGoPatch)
}

func pickBestGoCandidate(
	ctx context.Context,
	candidates []string,
	probeFn func(context.Context, string) (string, error),
) (string, bool) {
	seen := make(map[string]struct{}, len(candidates))
	var (
		bestBin string
		bestVer goSemVer
		found   bool
	)
	for _, cand := range candidates {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		if _, dup := seen[cand]; dup {
			continue
		}
		seen[cand] = struct{}{}
		raw, err := probeFn(ctx, cand)
		if err != nil {
			continue
		}
		ver, ok := parseGoVersion(raw)
		if !ok || !isSupportedGoVersion(ver) {
			continue
		}
		if !found || compareGoSemVer(ver, bestVer) > 0 {
			bestBin, bestVer, found = cand, ver, true
		}
	}
	return bestBin, found
}

func validateExplicitGoBin(goBin string) error {
	if strings.HasPrefix(goBin, "-") || strings.ContainsAny(goBin, "\r\n\x00") {
		return fmt.Errorf("bundle: invalid GoBin %q", goBin)
	}
	return nil
}

func probeGoVersion(ctx context.Context, goBin string) (string, error) {
	cmd := exec.CommandContext(ctx, goBin, "env", "GOVERSION")
	cmd.Env = overrideEnv(os.Environ(), map[string]string{
		"GOTOOLCHAIN": "local",
	})
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("%w: %s", err, msg)
		}
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

func discoverGoCandidates() []string {
	home, _ := os.UserHomeDir()
	return collectGoCandidatesFromDirs(home, os.Getenv("GOPATH"), runtime.GOOS)
}

func collectGoCandidatesFromDirs(home, gopath, goos string) []string {
	binName := "go" + hostExeExt(goos)
	var raw []string
	home = strings.TrimSpace(home)
	gopath = strings.TrimSpace(gopath)

	if home != "" {
		if matches, err := filepath.Glob(filepath.Join(home, "sdk", "go*", "bin", binName)); err == nil {
			raw = append(raw, matches...)
		}
		if gopath == "" {
			gopath = filepath.Join(home, "go")
		}
	}
	if gopath != "" {
		for _, gp := range filepath.SplitList(gopath) {
			gp = strings.TrimSpace(gp)
			if gp == "" {
				continue
			}
			pattern := filepath.Join(gp, "pkg", "mod", "golang.org", "toolchain@*", "bin", binName)
			if matches, err := filepath.Glob(pattern); err == nil {
				raw = append(raw, matches...)
			}
		}
	}
	if goos == "windows" {
		raw = append(raw, `C:\Program Files\Go\bin\`+binName)
	} else {
		raw = append(raw, "/usr/local/go/bin/"+binName)
	}

	out := make([]string, 0, len(raw))
	for _, cand := range raw {
		if isExecutable(cand) && !slices.Contains(out, cand) {
			out = append(out, cand)
		}
	}
	slices.Sort(out)
	return out
}

func parseGoVersion(raw string) (goSemVer, bool) {
	for tok := range strings.FieldsSeq(raw) {
		if !strings.HasPrefix(tok, "go") || len(tok) < 4 {
			continue
		}
		if tok[2] < '0' || tok[2] > '9' {
			continue
		}
		parts := strings.Split(tok[2:], ".")
		if len(parts) < 2 {
			continue
		}
		maj, okMaj := parseLeadingDigits(parts[0])
		minVal, okMin := parseLeadingDigits(parts[1])
		if !okMaj || !okMin {
			continue
		}
		var patch int
		if len(parts) >= 3 {
			if p, okPatch := parseLeadingDigits(parts[2]); okPatch {
				patch = p
			}
		}
		return goSemVer{major: maj, minor: minVal, patch: patch}, true
	}
	return goSemVer{}, false
}

func parseLeadingDigits(s string) (int, bool) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	v, err := strconv.Atoi(s[:end])
	if err != nil {
		return 0, false
	}
	return v, true
}

func isSupportedGoVersion(v goSemVer) bool {
	return compareGoSemVer(v, goSemVer{major: minGoMajor, minor: minGoMinor, patch: minGoPatch}) >= 0
}

func compareGoSemVer(a, b goSemVer) int {
	if a.major != b.major {
		return a.major - b.major
	}
	if a.minor != b.minor {
		return a.minor - b.minor
	}
	return a.patch - b.patch
}

func canReusePrebuilt(binPath, moduleDir, goos, goarch string) bool {
	return isExecutable(binPath) &&
		isPrebuiltMatchingArch(binPath, goos, goarch) &&
		isPrebuiltFresh(binPath, moduleDir)
}

func isPrebuiltMatchingArch(path, goos, goarch string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(abs))
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	buf := make([]byte, headerReadBytes)
	n, rErr := io.ReadFull(f, buf)
	if rErr != nil && !errors.Is(rErr, io.EOF) && !errors.Is(rErr, io.ErrUnexpectedEOF) {
		return false
	}
	hdr := buf[:n]

	switch goos {
	case "linux":
		return matchELFArch(hdr, goarch)
	case "windows":
		return matchPEArch(f, hdr, goarch)
	case "darwin":
		return matchMachOArch(hdr, goarch)
	default:
		return false
	}
}

func matchELFArch(hdr []byte, goarch string) bool {
	if len(hdr) < 20 {
		return false
	}
	if hdr[0] != 0x7f || hdr[1] != 'E' || hdr[2] != 'L' || hdr[3] != 'F' {
		return false
	}
	if hdr[4] != elfClass64 || hdr[5] != elfData2LSB {
		return false
	}
	mach := binary.LittleEndian.Uint16(hdr[18:20])
	switch goarch {
	case "amd64":
		return mach == elfMachineAMD64
	case "arm64":
		return mach == elfMachineARM64
	default:
		return false
	}
}

func matchPEArch(r io.ReaderAt, hdr []byte, goarch string) bool {
	if len(hdr) < 64 || hdr[0] != 'M' || hdr[1] != 'Z' {
		return false
	}
	peOff := binary.LittleEndian.Uint32(hdr[60:64])
	if peOff > maxPEHeaderOffset {
		return false
	}
	var peHdr [6]byte
	off := int(peOff)
	if off+6 <= len(hdr) {
		copy(peHdr[:], hdr[off:off+6])
	} else {
		if _, err := r.ReadAt(peHdr[:], int64(peOff)); err != nil {
			return false
		}
	}
	if peHdr[0] != 'P' || peHdr[1] != 'E' || peHdr[2] != 0 || peHdr[3] != 0 {
		return false
	}
	mach := binary.LittleEndian.Uint16(peHdr[4:6])
	switch goarch {
	case "amd64":
		return mach == peMachineAMD64
	case "arm64":
		return mach == peMachineARM64
	default:
		return false
	}
}

func matchMachOArch(hdr []byte, goarch string) bool {
	if len(hdr) < 8 {
		return false
	}
	wantCPU, ok := machOCPUType(goarch)
	if !ok {
		return false
	}
	if binary.LittleEndian.Uint32(hdr[0:4]) == machOMagic64 {
		return binary.LittleEndian.Uint32(hdr[4:8]) == wantCPU
	}
	beMagic := binary.BigEndian.Uint32(hdr[0:4])
	if beMagic != machOFatMagic && beMagic != machOFatMagic64 {
		return false
	}
	nfat := binary.BigEndian.Uint32(hdr[4:8])
	if nfat == 0 || nfat > maxMachOFatArches {
		return false
	}
	stride := 20
	if beMagic == machOFatMagic64 {
		stride = 32
	}
	for i := range int(nfat) {
		pos := 8 + i*stride
		if pos+4 > len(hdr) {
			return false
		}
		if binary.BigEndian.Uint32(hdr[pos:pos+4]) == wantCPU {
			return true
		}
	}
	return false
}

func machOCPUType(goarch string) (uint32, bool) {
	switch goarch {
	case "amd64":
		return machOCPUTypeAMD64, true
	case "arm64":
		return machOCPUTypeARM64, true
	default:
		return 0, false
	}
}

func isPrebuiltFresh(binPath, moduleDir string) bool {
	binInfo, err := os.Stat(binPath)
	if err != nil || binInfo.IsDir() {
		return false
	}
	binMod := binInfo.ModTime()
	seenInput := false

	walkErr := filepath.WalkDir(moduleDir, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if d.IsDir() {
			if path != moduleDir && isSkippedSourceDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isGoBuildInputFile(d.Name()) {
			return nil
		}
		seenInput = true
		info, iErr := d.Info()
		if iErr != nil {
			return iErr
		}
		if info.ModTime().After(binMod) {
			return errStalePrebuilt
		}
		return nil
	})
	return walkErr == nil && seenInput
}

func isSkippedSourceDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "build", "dist", "web", "engines", "docs", "scripts", "testdata":
		return true
	default:
		return false
	}
}

func isGoBuildInputFile(name string) bool {
	if name == "go.mod" || name == "go.sum" {
		return true
	}
	if strings.HasSuffix(name, ".go") {
		return !strings.HasSuffix(name, "_test.go")
	}
	return strings.HasSuffix(name, ".s") || strings.HasSuffix(name, ".h") || strings.HasSuffix(name, ".pgo")
}

func runGoBuild(ctx context.Context, spec goBuildSpec) error {
	args := []string{"build", "-trimpath"}
	if spec.strip {
		args = append(args, "-ldflags=-s -w")
	}
	if spec.pgoAuto {
		args = append(args, "-pgo=auto")
	}
	args = append(args, "-o", spec.outPath, spec.pkg)

	goBin := strings.TrimSpace(spec.goBin)
	if goBin == "" {
		goBin = "go"
	}
	cmd := exec.CommandContext(ctx, goBin, args...)
	cmd.Dir = spec.moduleDir
	cmd.Env = overrideEnv(os.Environ(), map[string]string{
		"GOOS":        spec.goos,
		"GOARCH":      spec.goarch,
		"CGO_ENABLED": "0",
		"GOTOOLCHAIN": "local",
	})
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build %s (%s/%s) failed: %w: %s", spec.pkg, spec.goos, spec.goarch, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func overrideEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok {
			if _, replaced := overrides[k]; replaced {
				continue
			}
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func sha256File(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(abs))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func isExecutable(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()

	info, err := root.Stat(filepath.Base(abs))
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

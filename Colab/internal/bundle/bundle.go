package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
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
	"strings"
	"sync"
	"time"
)

// ErrUnsupportedArch indicates an unrecognized or unsupported remote target architecture.
var ErrUnsupportedArch = errors.New("bundle: unsupported target architecture")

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
// (walking upward if needed to support invocations from Colab/ or subdirectories).
func ResolveRepoPaths(startDir string) (RepoPaths, error) {
	dir := strings.TrimSpace(startDir)
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return RepoPaths{}, err
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return RepoPaths{}, err
	}

	cur := abs
	for range 6 {
		cpuDir := filepath.Join(cur, "CPU")
		gpuDir := filepath.Join(cur, "GPU")
		if hasGoMod(cpuDir) && hasGoMod(gpuDir) {
			return RepoPaths{CPUDir: cpuDir, GPUDir: gpuDir}, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return RepoPaths{}, fmt.Errorf("bundle: could not locate sibling CPU/ and GPU/ modules from %s", abs)
}

func hasGoMod(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil && !info.IsDir()
}

type goBuildSpec struct {
	moduleDir string
	goos      string
	goarch    string
	outPath   string
	pkg       string
	pgoAuto   bool
}

type engineFileEntry struct {
	relPath string
	mode    int64
}

// BuildLocalLinuxArtifacts cross-compiles fibcalc and/or fibtitan for linux/<TargetArch>
// (CGO_ENABLED=0, defaulting to linux/amd64, also supporting linux/arm64) in parallel
// and builds a deterministic engines.tar.gz archive before any remote VM is used (0 CU).
func BuildLocalLinuxArtifacts(ctx context.Context, paths RepoPaths, opts BuildLinuxOptions) (*LinuxArtifacts, error) {
	if strings.TrimSpace(opts.StagingDir) == "" {
		return nil, errors.New("bundle: StagingDir is required")
	}
	targetArch, err := GoArchFromUname(opts.TargetArch)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(opts.StagingDir, 0o700); err != nil {
		return nil, fmt.Errorf("bundle: create staging dir: %w", err)
	}
	res := &LinuxArtifacts{TargetArch: targetArch}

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
			}
		}()
	}

	if opts.BuildCPU {
		runAsync(func() error {
			dst, sum, err := buildAndHashBinary(ctx, goBuildSpec{
				moduleDir: paths.CPUDir, goos: "linux", goarch: targetArch,
				outPath: filepath.Join(opts.StagingDir, "fibcalc"), pkg: "./cmd/fibcalc", pgoAuto: true,
			})
			if err != nil {
				return fmt.Errorf("bundle: cross-build fibcalc: %w", err)
			}
			mu.Lock()
			res.FibcalcPath, res.FibcalcSHA256 = dst, sum
			mu.Unlock()
			return nil
		})
	}
	if opts.BuildGPU {
		runAsync(func() error {
			dst, sum, err := buildAndHashBinary(ctx, goBuildSpec{
				moduleDir: paths.GPUDir, goos: "linux", goarch: targetArch,
				outPath: filepath.Join(opts.StagingDir, "fibtitan"), pkg: "./cmd/fibtitan",
			})
			if err != nil {
				return fmt.Errorf("bundle: cross-build fibtitan: %w", err)
			}
			mu.Lock()
			res.FibtitanPath, res.FibtitanSHA256 = dst, sum
			mu.Unlock()
			return nil
		})
	}
	if opts.BuildEngines {
		runAsync(func() error {
			tarBytes, sum, err := BuildEnginesTarGz(paths.GPUDir)
			if err != nil {
				return err
			}
			dst := filepath.Join(opts.StagingDir, "engines.tar.gz")
			if err := os.WriteFile(dst, tarBytes, 0o600); err != nil {
				return fmt.Errorf("bundle: write engines.tar.gz: %w", err)
			}
			mu.Lock()
			res.EnginesTarGzPath, res.EnginesSHA256 = dst, sum
			mu.Unlock()
			return nil
		})
	}

	wg.Wait()
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	h := sha256.New()
	_, _ = io.WriteString(h, res.FibcalcSHA256+"\n"+res.FibtitanSHA256+"\n"+res.EnginesSHA256+"\n")
	res.BundleSHA256 = hex.EncodeToString(h.Sum(nil))
	return res, nil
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

// BuildLocalHostArtifacts builds (or reuses prebuilt) native host executables
// of fibcalc and/or fibtitan for local cryptographic verification (C3).
func BuildLocalHostArtifacts(ctx context.Context, paths RepoPaths, opts BuildHostOptions) (*HostArtifacts, error) {
	if strings.TrimSpace(opts.StagingDir) == "" {
		return nil, errors.New("bundle: StagingDir is required")
	}
	if err := os.MkdirAll(opts.StagingDir, 0o700); err != nil {
		return nil, fmt.Errorf("bundle: create host staging dir: %w", err)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	res := &HostArtifacts{}

	if opts.BuildGPU {
		prebuilt := filepath.Join(paths.GPUDir, "build", "fibtitan"+ext)
		if opts.ReusePrebuilt && isExecutable(prebuilt) {
			res.FibtitanPath = prebuilt
		} else {
			dst := filepath.Join(opts.StagingDir, "fibtitan"+ext)
			if err := runGoBuild(ctx, goBuildSpec{
				moduleDir: paths.GPUDir, goos: runtime.GOOS, goarch: runtime.GOARCH,
				outPath: dst, pkg: "./cmd/fibtitan",
			}); err != nil {
				return nil, fmt.Errorf("bundle: build host fibtitan: %w", err)
			}
			res.FibtitanPath = dst
		}
	}

	if opts.BuildCPU {
		prebuilt := filepath.Join(paths.CPUDir, "build", "fibcalc"+ext)
		if opts.ReusePrebuilt && isExecutable(prebuilt) {
			res.FibcalcPath = prebuilt
		} else {
			dst := filepath.Join(opts.StagingDir, "fibcalc"+ext)
			if err := runGoBuild(ctx, goBuildSpec{
				moduleDir: paths.CPUDir, goos: runtime.GOOS, goarch: runtime.GOARCH,
				outPath: dst, pkg: "./cmd/fibcalc", pgoAuto: true,
			}); err != nil {
				return nil, fmt.Errorf("bundle: build host fibcalc: %w", err)
			}
			res.FibcalcPath = dst
		}
	}
	return res, nil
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

func runGoBuild(ctx context.Context, spec goBuildSpec) error {
	args := []string{"build", "-trimpath"}
	if spec.pgoAuto {
		args = append(args, "-pgo=auto")
	}
	args = append(args, "-o", spec.outPath, spec.pkg)

	cmd := exec.CommandContext(ctx, "go", args...)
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
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

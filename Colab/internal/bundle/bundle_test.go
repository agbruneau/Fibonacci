package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"debug/elf"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestResolveRepoPathsAndDeterministicEnginesTarGz(t *testing.T) {
	t.Parallel()

	paths, err := ResolveRepoPaths(".")
	if err != nil {
		t.Fatalf("ResolveRepoPaths failed: %v", err)
	}
	if !hasGoMod(paths.CPUDir) || !hasGoMod(paths.GPUDir) {
		t.Fatalf("unexpected repo paths: %+v", paths)
	}
	if autoPaths, autoErr := ResolveRepoPaths(""); autoErr != nil || !hasGoMod(autoPaths.CPUDir) || !hasGoMod(autoPaths.GPUDir) {
		t.Fatalf("ResolveRepoPaths(\"\") = (%+v, %v)", autoPaths, autoErr)
	}

	raw1, sum1, err := BuildEnginesTarGz(paths.GPUDir)
	if err != nil {
		t.Fatalf("BuildEnginesTarGz #1 failed: %v", err)
	}
	raw2, sum2, err := BuildEnginesTarGz(paths.GPUDir)
	if err != nil {
		t.Fatalf("BuildEnginesTarGz #2 failed: %v", err)
	}
	if sum1 != sum2 || !bytes.Equal(raw1, raw2) {
		t.Fatalf("engines.tar.gz is not deterministic: sum1=%s sum2=%s", sum1, sum2)
	}

	// Verify archive contents: includes Makefiles/sources, excludes tests/ and build/.
	gz, err := gzip.NewReader(bytes.NewReader(raw1))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)

	var seenCUDA, seenCPU, seenCommon bool
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar.Next: %v", err)
		}
		if strings.Contains(hdr.Name, "/tests/") || strings.Contains(hdr.Name, "/build/") {
			t.Errorf("archive must exclude tests/ and build/: found %q", hdr.Name)
		}
		if hdr.Name == "engines/cuda/Makefile" {
			seenCUDA = true
		}
		if hdr.Name == "engines/cpu/Makefile" {
			seenCPU = true
		}
		if strings.HasPrefix(hdr.Name, "engines/common/") {
			seenCommon = true
		}
	}
	if !seenCUDA || !seenCPU || !seenCommon {
		t.Errorf("missing expected engine directories: cuda=%t cpu=%t common=%t", seenCUDA, seenCPU, seenCommon)
	}

	if _, _, err := BuildEnginesTarGz(t.TempDir()); err == nil {
		t.Error("expected error for missing GPU/engines/")
	}
	if _, err := ResolveRepoPaths(t.TempDir()); !errors.Is(err, ErrRepoPathsNotFound) {
		t.Errorf("ResolveRepoPaths(TempDir) err = %v, want ErrRepoPathsNotFound", err)
	}
}

func TestResolveRepoPathsAutoFallback(t *testing.T) {
	t.Parallel()

	fakeRepo := t.TempDir()
	mustWriteFile(t, filepath.Join(fakeRepo, "CPU", "go.mod"), "module example.com/cpu\n\ngo 1.26.1\n", 0o600)
	mustWriteFile(t, filepath.Join(fakeRepo, "GPU", "go.mod"), "module example.com/gpu\n\ngo 1.26.1\n", 0o600)
	fakeBin := filepath.Join(fakeRepo, "Colab", "build", "fibcolab"+hostExeExt(runtime.GOOS))
	mustWriteFile(t, fakeBin, "bin", 0o700)

	outside := t.TempDir()
	outsideBin := filepath.Join(outside, "fibcolab"+hostExeExt(runtime.GOOS))
	mustWriteFile(t, outsideBin, "bin", 0o700)

	// 1. Executable inside monorepo resolves even when CWD is outside.
	got, err := resolveRepoPathsWith(
		"",
		func() (string, error) { return outside, nil },
		func() (string, error) { return fakeBin, nil },
		"",
	)
	if err != nil || got.CPUDir != filepath.Join(fakeRepo, "CPU") || got.GPUDir != filepath.Join(fakeRepo, "GPU") {
		t.Fatalf("resolveRepoPathsWith(exec fallback) = (%+v, %v)", got, err)
	}

	// 2. FIBCOLAB_REPO_ROOT resolves when both CWD and executable are outside.
	gotEnv, err := resolveRepoPathsWith(
		"",
		func() (string, error) { return outside, nil },
		func() (string, error) { return outsideBin, nil },
		fakeRepo,
	)
	if err != nil || gotEnv.CPUDir != filepath.Join(fakeRepo, "CPU") {
		t.Fatalf("resolveRepoPathsWith(env fallback) = (%+v, %v)", gotEnv, err)
	}

	// 3. Nothing matches -> explicit ErrRepoPathsNotFound.
	if _, missErr := resolveRepoPathsWith(
		"",
		func() (string, error) { return outside, nil },
		func() (string, error) { return outsideBin, nil },
		"",
	); !errors.Is(missErr, ErrRepoPathsNotFound) {
		t.Errorf("resolveRepoPathsWith(outside) err = %v, want ErrRepoPathsNotFound", missErr)
	}

	// 4. Both getwd and executable fail -> ErrRepoPathsNotFound.
	if _, errFail := resolveRepoPathsWith(
		"",
		func() (string, error) { return "", errors.New("getwd failed") },
		func() (string, error) { return "", errors.New("exec failed") },
		"",
	); !errors.Is(errFail, ErrRepoPathsNotFound) {
		t.Errorf("resolveRepoPathsWith(all errors) err = %v, want ErrRepoPathsNotFound", errFail)
	}
}

func TestBuildArtifactsRejectsEmptyRepoPaths(t *testing.T) {
	t.Parallel()

	stage := t.TempDir()
	linuxCases := []struct {
		name  string
		paths RepoPaths
		opts  BuildLinuxOptions
	}{
		{"linux-empty-cpu", RepoPaths{GPUDir: stage}, BuildLinuxOptions{StagingDir: stage, BuildCPU: true}},
		{"linux-empty-gpu", RepoPaths{CPUDir: stage}, BuildLinuxOptions{StagingDir: stage, BuildGPU: true}},
		{"linux-empty-engines", RepoPaths{CPUDir: stage}, BuildLinuxOptions{StagingDir: stage, BuildEngines: true}},
	}
	for _, tc := range linuxCases {
		if _, err := BuildLocalLinuxArtifacts(t.Context(), tc.paths, tc.opts); !errors.Is(err, ErrRepoPathsNotFound) || !strings.Contains(err.Error(), "FIBCOLAB_REPO_ROOT") {
			t.Errorf("%s: err = %v, want ErrRepoPathsNotFound with FIBCOLAB_REPO_ROOT hint", tc.name, err)
		}
	}

	hostCases := []struct {
		name  string
		paths RepoPaths
		opts  BuildHostOptions
	}{
		{"host-empty-cpu", RepoPaths{GPUDir: stage}, BuildHostOptions{StagingDir: stage, BuildCPU: true}},
		{"host-empty-gpu", RepoPaths{CPUDir: stage}, BuildHostOptions{StagingDir: stage, BuildGPU: true}},
		{"host-empty-gpu-reuse", RepoPaths{}, BuildHostOptions{StagingDir: stage, BuildGPU: true, ReusePrebuilt: true}},
	}
	for _, tc := range hostCases {
		if _, err := BuildLocalHostArtifacts(t.Context(), tc.paths, tc.opts); !errors.Is(err, ErrRepoPathsNotFound) || !strings.Contains(err.Error(), "FIBCOLAB_REPO_ROOT") {
			t.Errorf("%s: err = %v, want ErrRepoPathsNotFound with FIBCOLAB_REPO_ROOT hint", tc.name, err)
		}
	}
}

func TestBuildLocalLinuxAndHostArtifacts(t *testing.T) {
	t.Parallel()

	paths, err := ResolveRepoPaths(".")
	if err != nil {
		t.Fatalf("ResolveRepoPaths: %v", err)
	}

	linuxStage := t.TempDir()
	linuxArts, err := BuildLocalLinuxArtifacts(t.Context(), paths, BuildLinuxOptions{
		StagingDir:   linuxStage,
		BuildCPU:     true,
		BuildGPU:     true,
		BuildEngines: true,
	})
	if err != nil {
		t.Fatalf("BuildLocalLinuxArtifacts failed: %v", err)
	}
	if len(linuxArts.FibcalcSHA256) != 64 || len(linuxArts.FibtitanSHA256) != 64 || len(linuxArts.EnginesSHA256) != 64 || len(linuxArts.BundleSHA256) != 64 {
		t.Fatalf("unexpected LinuxArtifacts hashes: %+v", linuxArts)
	}
	// Verify ELF64 amd64 magic and -ldflags=-s -w symbol/DWARF stripping.
	for _, p := range []string{linuxArts.FibcalcPath, linuxArts.FibtitanPath} {
		if !isPrebuiltMatchingArch(p, "linux", "amd64") {
			t.Errorf("%s did not match linux/amd64 ELF header", p)
		}
		ef, eErr := elf.Open(p)
		if eErr != nil {
			t.Fatalf("elf.Open(%s): %v", p, eErr)
		}
		if ef.Section(".symtab") != nil {
			t.Errorf("%s still contains .symtab despite -ldflags=-s -w", p)
		}
		if ef.Section(".debug_info") != nil {
			t.Errorf("%s still contains .debug_info despite -ldflags=-s -w", p)
		}
		_ = ef.Close()
	}

	// Engines-only build must not require Go binary resolution.
	engOnly, err := BuildLocalLinuxArtifacts(t.Context(), paths, BuildLinuxOptions{
		StagingDir:   t.TempDir(),
		BuildEngines: true,
		GoBin:        "-not-consulted",
	})
	if err != nil || len(engOnly.EnginesSHA256) != 64 || engOnly.FibcalcPath != "" || engOnly.FibtitanPath != "" {
		t.Fatalf("engines-only BuildLocalLinuxArtifacts = (%+v, %v)", engOnly, err)
	}

	hostStage := t.TempDir()
	hostArts, err := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{
		StagingDir:    hostStage,
		BuildCPU:      true,
		BuildGPU:      true,
		ReusePrebuilt: false,
	})
	if err != nil {
		t.Fatalf("BuildLocalHostArtifacts failed: %v", err)
	}
	if !isExecutable(hostArts.FibcalcPath) || !isExecutable(hostArts.FibtitanPath) {
		t.Errorf("host artifacts not executable: %+v", hostArts)
	}
	if !isPrebuiltMatchingArch(hostArts.FibcalcPath, runtime.GOOS, runtime.GOARCH) {
		t.Errorf("host fibcalc arch mismatch for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	// Validation errors and helper coverage.
	if _, bErr := BuildLocalLinuxArtifacts(t.Context(), paths, BuildLinuxOptions{}); bErr == nil {
		t.Error("expected error on empty StagingDir")
	}
	if _, bErr := BuildLocalLinuxArtifacts(t.Context(), paths, BuildLinuxOptions{
		StagingDir: t.TempDir(),
		BuildGPU:   true,
		GoBin:      "-bad-flag",
	}); bErr == nil {
		t.Error("expected error on invalid GoBin in BuildLocalLinuxArtifacts")
	}
	if _, bErr := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{}); bErr == nil {
		t.Error("expected error on empty host StagingDir")
	}
	if _, bErr := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{
		StagingDir: t.TempDir(),
		BuildGPU:   true,
		GoBin:      "-bad-flag",
	}); bErr == nil {
		t.Error("expected error on invalid GoBin in BuildLocalHostArtifacts")
	}
	if _, bErr := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{
		StagingDir:    t.TempDir(),
		BuildGPU:      true,
		ReusePrebuilt: true,
	}); bErr != nil {
		t.Errorf("ReusePrebuilt host GPU failed: %v", bErr)
	}
	if _, bErr := BuildLocalLinuxArtifacts(t.Context(), RepoPaths{CPUDir: t.TempDir(), GPUDir: t.TempDir()}, BuildLinuxOptions{
		StagingDir:   t.TempDir(),
		BuildCPU:     true,
		BuildGPU:     true,
		BuildEngines: true,
	}); bErr == nil {
		t.Error("expected error building from empty repo dirs")
	}
	if _, bErr := BuildLocalHostArtifacts(t.Context(), RepoPaths{CPUDir: t.TempDir(), GPUDir: t.TempDir()}, BuildHostOptions{
		StagingDir: t.TempDir(),
		BuildCPU:   true,
		BuildGPU:   true,
	}); bErr == nil {
		t.Error("expected error building host binaries from empty repo dirs")
	}
	if !isExcludedEngineFile("foo.o") || isExcludedEngineFile("Makefile") {
		t.Error("unexpected isExcludedEngineFile result")
	}
	if isExecutable(t.TempDir()) {
		t.Error("directory should not be executable")
	}
	if _, sErr := sha256File(filepath.Join(t.TempDir(), "missing")); sErr == nil {
		t.Error("expected sha256File error on missing file")
	}
}

func TestGoArchFromUnameAndARM64CrossBuild(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		in   string
		want string
	}{
		{"", "amd64"},
		{"x86_64", "amd64"},
		{"AMD64", "amd64"},
		{"aarch64", "arm64"},
		{"arm64", "arm64"},
		{" AARCH64 ", "arm64"},
	} {
		got, err := GoArchFromUname(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("GoArchFromUname(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"riscv64", "i386", "ppc64le"} {
		if _, err := GoArchFromUname(bad); !errors.Is(err, ErrUnsupportedArch) {
			t.Errorf("GoArchFromUname(%q) err = %v, want ErrUnsupportedArch", bad, err)
		}
	}

	paths, err := ResolveRepoPaths(".")
	if err != nil {
		t.Fatalf("ResolveRepoPaths: %v", err)
	}
	if _, bErr := BuildLocalLinuxArtifacts(t.Context(), paths, BuildLinuxOptions{
		StagingDir: t.TempDir(),
		TargetArch: "riscv64",
		BuildGPU:   true,
	}); !errors.Is(bErr, ErrUnsupportedArch) {
		t.Errorf("BuildLocalLinuxArtifacts(riscv64) err = %v, want ErrUnsupportedArch", bErr)
	}

	armStage := t.TempDir()
	armArts, err := BuildLocalLinuxArtifacts(t.Context(), paths, BuildLinuxOptions{
		StagingDir:   armStage,
		TargetArch:   "aarch64",
		BuildCPU:     true,
		BuildGPU:     true,
		BuildEngines: true,
	})
	if err != nil {
		t.Fatalf("BuildLocalLinuxArtifacts(aarch64) failed: %v", err)
	}
	if armArts.TargetArch != "arm64" || len(armArts.FibcalcSHA256) != 64 || len(armArts.FibtitanSHA256) != 64 || len(armArts.BundleSHA256) != 64 {
		t.Fatalf("unexpected arm64 LinuxArtifacts: %+v", armArts)
	}

	// Verify ELF64 EM_AARCH64 (0x00B7 = 183) on both cross-compiled binaries.
	for _, p := range []string{armArts.FibcalcPath, armArts.FibtitanPath} {
		if !isPrebuiltMatchingArch(p, "linux", "arm64") {
			t.Errorf("%s did not match linux/arm64 ELF header", p)
		}
	}
}

func TestGoVersionParsingAndResolveGoBin(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw   string
		want  goSemVer
		ok    bool
		valid bool
	}{
		{"go1.26.1", goSemVer{1, 26, 1}, true, true},
		{"go1.27.5", goSemVer{1, 27, 5}, true, true},
		{"go2.0.0", goSemVer{2, 0, 0}, true, true},
		{"go1.26.1-rc1", goSemVer{1, 26, 1}, true, true},
		{"go version go1.26.2 linux/amd64", goSemVer{1, 26, 2}, true, true},
		{"go1.26", goSemVer{1, 26, 0}, true, false},
		{"go1.25.9", goSemVer{1, 25, 9}, true, false},
		{"devel go1.27-abc123", goSemVer{1, 27, 0}, true, true},
		{"", goSemVer{}, false, false},
		{"go1", goSemVer{}, false, false},
		{"not-a-version", goSemVer{}, false, false},
		{"go1.bad", goSemVer{}, false, false},
	} {
		got, ok := parseGoVersion(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseGoVersion(%q) = (%+v, %t), want (%+v, %t)", tc.raw, got, ok, tc.want, tc.ok)
		}
		if ok && isSupportedGoVersion(got) != tc.valid {
			t.Errorf("isSupportedGoVersion(%+v) = %t, want %t", got, !tc.valid, tc.valid)
		}
	}

	// Explicit GoBin: valid, invalid flag, control char, probe error, too old.
	gotBin, err := resolveGoBinWith(t.Context(), "/custom/go", func(_ context.Context, bin string) (string, error) {
		if bin != "/custom/go" {
			t.Fatalf("unexpected bin probed: %q", bin)
		}
		return "go1.27.5", nil
	}, nil)
	if err != nil || gotBin != "/custom/go" {
		t.Fatalf("explicit valid GoBin = (%q, %v)", gotBin, err)
	}
	if _, gErr := resolveGoBinWith(t.Context(), "-flag", nil, nil); gErr == nil {
		t.Error("expected error on flag-prefixed GoBin")
	}
	if _, gErr := resolveGoBinWith(t.Context(), "go\nbin", nil, nil); gErr == nil {
		t.Error("expected error on control-char GoBin")
	}
	if _, gErr := resolveGoBinWith(t.Context(), "/bad/go", func(_ context.Context, _ string) (string, error) {
		return "", errors.New("not found")
	}, nil); gErr == nil {
		t.Error("expected error on failing explicit GoBin")
	}
	if _, gErr := resolveGoBinWith(t.Context(), "/old/go", func(_ context.Context, _ string) (string, error) {
		return "go1.25.8", nil
	}, nil); gErr == nil {
		t.Error("expected error on too-old explicit GoBin")
	}

	// Auto-detect: PATH satisfies >= 1.26.1.
	gotPath, err := resolveGoBinWith(t.Context(), "", func(_ context.Context, bin string) (string, error) {
		if bin != "go" {
			t.Fatalf("unexpected fallback probe for %q", bin)
		}
		return "go1.26.1", nil
	}, func() []string {
		t.Fatal("discoverFn should not be called when PATH go is >= 1.26.1")
		return nil
	})
	if err != nil || gotPath != "go" {
		t.Fatalf("PATH go = (%q, %v)", gotPath, err)
	}

	// Auto-detect: PATH too old, fallback chooses highest candidate >= 1.26.1.
	versions := map[string]string{
		"go":        "go1.24.0",
		"/sdk/125":  "go1.25.9",
		"/sdk/1261": "go1.26.1",
		"/sdk/1275": "go1.27.5",
		"/sdk/bad":  "garbage",
	}
	gotBest, err := resolveGoBinWith(t.Context(), "", func(_ context.Context, bin string) (string, error) {
		if v, ok := versions[bin]; ok {
			return v, nil
		}
		return "", errors.New("missing")
	}, func() []string {
		return []string{"", "/sdk/missing", "/sdk/bad", "/sdk/125", "/sdk/1261", "/sdk/1261", "/sdk/1275"}
	})
	if err != nil || gotBest != "/sdk/1275" {
		t.Fatalf("fallback best GoBin = (%q, %v), want /sdk/1275", gotBest, err)
	}

	// Auto-detect: PATH fails and no valid candidate.
	if _, err := resolveGoBinWith(t.Context(), "", func(_ context.Context, _ string) (string, error) {
		return "", errors.New("exec not found")
	}, func() []string { return nil }); err == nil {
		t.Error("expected error when no Go toolchain is found")
	}

	// Auto-detect: PATH old and no valid candidate.
	if _, err := resolveGoBinWith(t.Context(), "", func(_ context.Context, _ string) (string, error) {
		return "go1.24.1", nil
	}, func() []string { return nil }); err == nil {
		t.Error("expected error when only old Go toolchain is found")
	}

	// Candidate directory discovery across SDK + GOPATH module toolchain cache.
	fakeHome := t.TempDir()
	fakeGopath := t.TempDir()
	binName := "go" + hostExeExt(runtime.GOOS)
	sdkBin := filepath.Join(fakeHome, "sdk", "go1.26.1", "bin", binName)
	modBin := filepath.Join(fakeGopath, "pkg", "mod", "golang.org", "toolchain@v0.0.1-go1.27.5", "bin", binName)
	mustWriteFile(t, sdkBin, "go", 0o755)
	mustWriteFile(t, modBin, "go", 0o755)

	cands := collectGoCandidatesFromDirs(fakeHome, fakeGopath, runtime.GOOS)
	foundSDK, foundMod := false, false
	for _, c := range cands {
		if c == sdkBin {
			foundSDK = true
		}
		if c == modBin {
			foundMod = true
		}
	}
	if !foundSDK || !foundMod {
		t.Errorf("collectGoCandidatesFromDirs missing expected bins: foundSDK=%t foundMod=%t cands=%v", foundSDK, foundMod, cands)
	}
	// Also test default GOPATH under fakeHome/go and non-windows branch.
	defaultModBin := filepath.Join(fakeHome, "go", "pkg", "mod", "golang.org", "toolchain@v0.0.1-go1.26.2", "bin", "go")
	mustWriteFile(t, defaultModBin, "go", 0o755)
	_ = collectGoCandidatesFromDirs(fakeHome, "", "linux")
	_ = discoverGoCandidates()

	// Real host resolveGoBin + failing probeGoVersion.
	if bin, rErr := resolveGoBin(t.Context(), ""); rErr != nil || bin == "" {
		t.Fatalf("resolveGoBin(host) = (%q, %v)", bin, rErr)
	}
	if _, pErr := probeGoVersion(t.Context(), filepath.Join(t.TempDir(), "nonexistent-go")); pErr == nil {
		t.Error("expected probeGoVersion error for nonexistent binary")
	}
}

func TestPrebuiltArchAndFreshnessValidation(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()

	// ELF synthetic fixtures.
	elfAMD64 := makeELFHeader(elfClass64, elfData2LSB, elfMachineAMD64)
	elfARM64 := makeELFHeader(elfClass64, elfData2LSB, elfMachineARM64)
	elf32 := makeELFHeader(1, elfData2LSB, elfMachineAMD64)
	elfAMD64Path := filepath.Join(tmp, "elf_amd64")
	elfARM64Path := filepath.Join(tmp, "elf_arm64")
	elf32Path := filepath.Join(tmp, "elf_32")
	shortPath := filepath.Join(tmp, "short")
	mustWriteFile(t, elfAMD64Path, string(elfAMD64), 0o755)
	mustWriteFile(t, elfARM64Path, string(elfARM64), 0o755)
	mustWriteFile(t, elf32Path, string(elf32), 0o755)
	mustWriteFile(t, shortPath, "ELF", 0o755)

	if !isPrebuiltMatchingArch(elfAMD64Path, "linux", "amd64") || isPrebuiltMatchingArch(elfAMD64Path, "linux", "arm64") {
		t.Error("ELF amd64 arch check failed")
	}
	if !isPrebuiltMatchingArch(elfARM64Path, "linux", "arm64") || isPrebuiltMatchingArch(elfARM64Path, "linux", "amd64") {
		t.Error("ELF arm64 arch check failed")
	}
	if isPrebuiltMatchingArch(elfAMD64Path, "linux", "riscv64") || isPrebuiltMatchingArch(elf32Path, "linux", "amd64") || isPrebuiltMatchingArch(shortPath, "linux", "amd64") {
		t.Error("invalid ELF should not match")
	}

	// PE synthetic fixtures (in-buffer offset 0x80 and ReadAt offset > 4096).
	peAMD64Path := filepath.Join(tmp, "pe_amd64.exe")
	peARM64FarPath := filepath.Join(tmp, "pe_arm64_far.exe")
	peBadOffPath := filepath.Join(tmp, "pe_badoff.exe")
	peBadSigPath := filepath.Join(tmp, "pe_badsig.exe")
	mustWriteFile(t, peAMD64Path, string(makePEHeader(0x80, peMachineAMD64, true)), 0o755)
	mustWriteFile(t, peARM64FarPath, string(makePEHeader(0x1100, peMachineARM64, true)), 0o755)
	mustWriteFile(t, peBadOffPath, string(makePEHeader(maxPEHeaderOffset+16, peMachineAMD64, false)), 0o755)
	badSig := makePEHeader(0x80, peMachineAMD64, true)
	badSig[0x80] = 'X'
	mustWriteFile(t, peBadSigPath, string(badSig), 0o755)

	if !isPrebuiltMatchingArch(peAMD64Path, "windows", "amd64") || isPrebuiltMatchingArch(peAMD64Path, "windows", "arm64") {
		t.Error("PE amd64 arch check failed")
	}
	if !isPrebuiltMatchingArch(peARM64FarPath, "windows", "arm64") || isPrebuiltMatchingArch(peARM64FarPath, "windows", "amd64") {
		t.Error("PE far-offset arm64 arch check failed")
	}
	if isPrebuiltMatchingArch(peAMD64Path, "windows", "386") || isPrebuiltMatchingArch(peBadOffPath, "windows", "amd64") || isPrebuiltMatchingArch(peBadSigPath, "windows", "amd64") || isPrebuiltMatchingArch(shortPath, "windows", "amd64") {
		t.Error("invalid PE should not match")
	}

	// Mach-O 64-bit and universal FAT fixtures.
	machAMD64Path := filepath.Join(tmp, "macho_amd64")
	machARM64Path := filepath.Join(tmp, "macho_arm64")
	machFatPath := filepath.Join(tmp, "macho_fat")
	machFat64Path := filepath.Join(tmp, "macho_fat64")
	machBadPath := filepath.Join(tmp, "macho_bad")
	mustWriteFile(t, machAMD64Path, string(makeMachO64Header(machOCPUTypeAMD64)), 0o755)
	mustWriteFile(t, machARM64Path, string(makeMachO64Header(machOCPUTypeARM64)), 0o755)
	mustWriteFile(t, machFatPath, string(makeMachOFatHeader(false, machOCPUTypeAMD64, machOCPUTypeARM64)), 0o755)
	mustWriteFile(t, machFat64Path, string(makeMachOFatHeader(true, machOCPUTypeARM64)), 0o755)
	mustWriteFile(t, machBadPath, string([]byte{0xCA, 0xFE, 0xBA, 0xBE, 0, 0, 0, 0}), 0o755)

	if !isPrebuiltMatchingArch(machAMD64Path, "darwin", "amd64") || isPrebuiltMatchingArch(machAMD64Path, "darwin", "arm64") {
		t.Error("Mach-O amd64 check failed")
	}
	if !isPrebuiltMatchingArch(machARM64Path, "darwin", "arm64") || isPrebuiltMatchingArch(machARM64Path, "darwin", "amd64") {
		t.Error("Mach-O arm64 check failed")
	}
	if !isPrebuiltMatchingArch(machFatPath, "darwin", "amd64") || !isPrebuiltMatchingArch(machFatPath, "darwin", "arm64") {
		t.Error("Mach-O fat universal check failed")
	}
	if !isPrebuiltMatchingArch(machFat64Path, "darwin", "arm64") || isPrebuiltMatchingArch(machFat64Path, "darwin", "amd64") {
		t.Error("Mach-O fat64 check failed")
	}
	if isPrebuiltMatchingArch(machBadPath, "darwin", "amd64") || isPrebuiltMatchingArch(machAMD64Path, "darwin", "riscv64") || isPrebuiltMatchingArch(machAMD64Path, "plan9", "amd64") || isPrebuiltMatchingArch(filepath.Join(tmp, "missing"), "linux", "amd64") {
		t.Error("invalid Mach-O / OS / missing path should not match")
	}

	// Freshness checks.
	modDir := filepath.Join(tmp, "mod")
	oldTime := time.Now().Add(-2 * time.Hour)
	binTime := time.Now().Add(-1 * time.Hour)
	newTime := time.Now()

	goModPath := filepath.Join(modDir, "go.mod")
	mainGoPath := filepath.Join(modDir, "main.go")
	testGoPath := filepath.Join(modDir, "main_test.go")
	ignoredPath := filepath.Join(modDir, "engines", "kernel.cu")
	hiddenPath := filepath.Join(modDir, ".git", "HEAD")
	binPath := filepath.Join(modDir, "build", "app")

	mustWriteFile(t, goModPath, "module example.com/app\n\ngo 1.26.1\n", 0o600)
	mustWriteFile(t, mainGoPath, "package main\nfunc main() {}\n", 0o600)
	mustWriteFile(t, testGoPath, "package main\n", 0o600)
	mustWriteFile(t, ignoredPath, "// cu\n", 0o600)
	mustWriteFile(t, hiddenPath, "ref: refs/heads/main\n", 0o600)
	mustWriteFile(t, binPath, "bin", 0o755)

	mustChtimes(t, goModPath, oldTime)
	mustChtimes(t, mainGoPath, oldTime)
	mustChtimes(t, binPath, binTime)
	// Test files and skipped dirs newer than bin must NOT invalidate freshness.
	mustChtimes(t, testGoPath, newTime)
	mustChtimes(t, ignoredPath, newTime)
	mustChtimes(t, hiddenPath, newTime)

	if !isPrebuiltFresh(binPath, modDir) {
		t.Error("expected prebuilt binary to be fresh")
	}
	mustChtimes(t, mainGoPath, newTime)
	if isPrebuiltFresh(binPath, modDir) {
		t.Error("expected prebuilt binary to be stale after newer main.go")
	}
	if isPrebuiltFresh(filepath.Join(tmp, "missing-bin"), modDir) || isPrebuiltFresh(binPath, t.TempDir()) {
		t.Error("missing binary or empty module dir must not be fresh")
	}
}

func TestReusePrebuiltFreshStaleAndWrongArch(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	cpuDir := filepath.Join(repo, "CPU")
	gpuDir := filepath.Join(repo, "GPU")
	mustWriteFile(t, filepath.Join(cpuDir, "go.mod"), "module example.com/fake-cpu\n\ngo 1.26.1\n", 0o600)
	mustWriteFile(t, filepath.Join(cpuDir, "cmd", "fibcalc", "main.go"), "package main\nfunc main() {}\n", 0o600)
	mustWriteFile(t, filepath.Join(gpuDir, "go.mod"), "module example.com/fake-gpu\n\ngo 1.26.1\n", 0o600)
	mustWriteFile(t, filepath.Join(gpuDir, "cmd", "fibtitan", "main.go"), "package main\nfunc main() {}\n", 0o600)

	paths := RepoPaths{CPUDir: cpuDir, GPUDir: gpuDir}
	ext := hostExeExt(runtime.GOOS)

	// Step 1: Build real host binaries and copy them into CPU/build and GPU/build.
	built, err := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{
		StagingDir: t.TempDir(),
		BuildCPU:   true,
		BuildGPU:   true,
	})
	if err != nil {
		t.Fatalf("initial BuildLocalHostArtifacts failed: %v", err)
	}
	prebuiltCPU := filepath.Join(cpuDir, "build", "fibcalc"+ext)
	prebuiltGPU := filepath.Join(gpuDir, "build", "fibtitan"+ext)
	copyFile(t, built.FibcalcPath, prebuiltCPU)
	copyFile(t, built.FibtitanPath, prebuiltGPU)

	future := time.Now().Add(2 * time.Second)
	mustChtimes(t, prebuiltCPU, future)
	mustChtimes(t, prebuiltGPU, future)

	// Step 2: Fresh + matching arch -> reused directly (even with invalid GoBin, proving zero rebuild).
	reused, err := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{
		StagingDir:    t.TempDir(),
		BuildCPU:      true,
		BuildGPU:      true,
		ReusePrebuilt: true,
		GoBin:         "-not-needed-when-reused",
	})
	if err != nil {
		t.Fatalf("ReusePrebuilt fresh failed: %v", err)
	}
	if reused.FibcalcPath != prebuiltCPU || reused.FibtitanPath != prebuiltGPU {
		t.Fatalf("expected direct prebuilt reuse, got %+v", reused)
	}

	// Step 3: Corrupt GPU prebuilt to wrong arch + make CPU source newer than prebuilt -> both rebuilt into StagingDir.
	mustWriteFile(t, prebuiltGPU, string(makeELFHeader(elfClass64, elfData2LSB, elfMachineARM64)), 0o755)
	mustChtimes(t, prebuiltGPU, future)
	mustChtimes(t, filepath.Join(cpuDir, "cmd", "fibcalc", "main.go"), future.Add(2*time.Second))

	rebuildStage := t.TempDir()
	rebuilt, err := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{
		StagingDir:    rebuildStage,
		BuildCPU:      true,
		BuildGPU:      true,
		ReusePrebuilt: true,
	})
	if err != nil {
		t.Fatalf("ReusePrebuilt stale/wrong-arch rebuild failed: %v", err)
	}
	if filepath.Dir(rebuilt.FibcalcPath) != rebuildStage || filepath.Dir(rebuilt.FibtitanPath) != rebuildStage {
		t.Errorf("expected stale/wrong-arch binaries to rebuild into %s, got %+v", rebuildStage, rebuilt)
	}
}

func TestEnginesTarGzScriptPermissionsAndErrors(t *testing.T) {
	t.Parallel()

	fakeGPU := t.TempDir()
	mustWriteFile(t, filepath.Join(fakeGPU, "engines", "common", "helper.hpp"), "// hdr\n", 0o600)
	mustWriteFile(t, filepath.Join(fakeGPU, "engines", "cpu", "run.sh"), "#!/bin/sh\n", 0o600)
	mustWriteFile(t, filepath.Join(fakeGPU, "engines", "cpu", "skip.o"), "obj", 0o600)
	mustWriteFile(t, filepath.Join(fakeGPU, "engines", "cpu", "tests", "t.cpp"), "// test\n", 0o600)
	mustWriteFile(t, filepath.Join(fakeGPU, "engines", "cuda", "Makefile"), "all:\n", 0o600)
	mustWriteFile(t, filepath.Join(fakeGPU, "engines", "cuda", "build", "x.o"), "obj", 0o600)

	raw, sum, err := BuildEnginesTarGz(fakeGPU)
	if err != nil || len(sum) != 64 {
		t.Fatalf("BuildEnginesTarGz(fake) = (%d bytes, %q, %v)", len(raw), sum, err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	modes := map[string]int64{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar.Next: %v", err)
		}
		modes[hdr.Name] = hdr.Mode
	}
	if modes["engines/cpu/run.sh"] != 0o755 {
		t.Errorf("expected .sh mode 0755, got %o", modes["engines/cpu/run.sh"])
	}
	if modes["engines/common/helper.hpp"] != 0o644 {
		t.Errorf("expected .hpp mode 0644, got %o", modes["engines/common/helper.hpp"])
	}
	if _, found := modes["engines/cpu/skip.o"]; found {
		t.Error("excluded .o file should not appear in archive")
	}

	if _, _, err := writeEnginesTarGz(fakeGPU, []engineFileEntry{{relPath: "engines/missing.txt", mode: 0o644}}); err == nil {
		t.Error("expected error reading missing entry in writeEnginesTarGz")
	}
	if _, _, err := writeEnginesTarGz(filepath.Join(t.TempDir(), "no-such-dir"), nil); err == nil {
		t.Error("expected error opening missing root in writeEnginesTarGz")
	}
}

func mustWriteFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustChtimes(t *testing.T, path string, ts time.Time) {
	t.Helper()
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatalf("chtimes %s: %v", path, err)
	}
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dst, err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

func makeELFHeader(class, data byte, machine uint16) []byte {
	hdr := make([]byte, 64)
	copy(hdr[0:4], []byte{0x7f, 'E', 'L', 'F'})
	hdr[4] = class
	hdr[5] = data
	binary.LittleEndian.PutUint16(hdr[18:20], machine)
	return hdr
}

func makePEHeader(peOff uint32, machine uint16, writeSig bool) []byte {
	size := 64
	if writeSig {
		size = int(peOff) + 16
	}
	buf := make([]byte, size)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[60:64], peOff)
	if writeSig {
		copy(buf[peOff:peOff+4], []byte{'P', 'E', 0, 0})
		binary.LittleEndian.PutUint16(buf[peOff+4:peOff+6], machine)
	}
	return buf
}

func makeMachO64Header(cpuType uint32) []byte {
	buf := make([]byte, 32)
	binary.LittleEndian.PutUint32(buf[0:4], machOMagic64)
	binary.LittleEndian.PutUint32(buf[4:8], cpuType)
	return buf
}

func makeMachOFatHeader(fat64 bool, cpuTypes ...uint32) []byte {
	magic := machOFatMagic
	stride := 20
	if fat64 {
		magic = machOFatMagic64
		stride = 32
	}
	buf := make([]byte, 8+len(cpuTypes)*stride)
	binary.BigEndian.PutUint32(buf[0:4], magic)
	binary.BigEndian.PutUint32(buf[4:8], uint32(len(cpuTypes)))
	for i, cpu := range cpuTypes {
		binary.BigEndian.PutUint32(buf[8+i*stride:8+i*stride+4], cpu)
	}
	return buf
}

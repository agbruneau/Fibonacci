package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if _, err := ResolveRepoPaths(t.TempDir()); err == nil {
		t.Error("expected error for directory outside Fib monorepo")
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
	// Verify ELF magic on cross-compiled linux/amd64 binaries.
	for _, p := range []string{linuxArts.FibcalcPath, linuxArts.FibtitanPath} {
		raw, rErr := os.ReadFile(p)
		if rErr != nil {
			t.Fatalf("read %s: %v", p, rErr)
		}
		if len(raw) < 4 || !bytes.Equal(raw[:4], []byte{0x7f, 'E', 'L', 'F'}) {
			t.Errorf("%s does not start with ELF magic", p)
		}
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

	// Validation errors and helper coverage.
	if _, bErr := BuildLocalLinuxArtifacts(t.Context(), paths, BuildLinuxOptions{}); bErr == nil {
		t.Error("expected error on empty StagingDir")
	}
	if _, bErr := BuildLocalHostArtifacts(t.Context(), paths, BuildHostOptions{}); bErr == nil {
		t.Error("expected error on empty host StagingDir")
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
	const elfMachineAArch64 uint16 = 183
	for _, p := range []string{armArts.FibcalcPath, armArts.FibtitanPath} {
		raw, rErr := os.ReadFile(p)
		if rErr != nil {
			t.Fatalf("read %s: %v", p, rErr)
		}
		if len(raw) < 20 || !bytes.Equal(raw[:4], []byte{0x7f, 'E', 'L', 'F'}) {
			t.Fatalf("%s missing ELF magic", p)
		}
		if mach := binary.LittleEndian.Uint16(raw[18:20]); mach != elfMachineAArch64 {
			t.Errorf("%s ELF e_machine = %d, want %d (EM_AARCH64)", p, mach, elfMachineAArch64)
		}
	}
}

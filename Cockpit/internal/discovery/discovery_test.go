package discovery_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/Cockpit/internal/discovery"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

func setupFakeMonorepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range []string{
		"CPU/build/fibcalc.exe",
		"CPU/build/fibcalc",
		"GPU/build/fibtitan.exe",
		"GPU/build/fibtitan",
		"GPU/build/fibtitan-cpu",
		"GPU/build/fibtitan-cuda",
		"GPU/engines/cpu/Makefile",
		"GPU/engines/cuda/Makefile",
		"Colab/build/fibcolab.exe",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, []byte("stub"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	return root
}

func TestDiscoverWindowsLinuxAndDarwin(t *testing.T) {
	t.Parallel()
	root := setupFakeMonorepo(t)

	// Windows discovery with mocked WSL + Go probes.
	svcWin := discovery.New(root).WithOverrides(
		"windows",
		func(name string) (string, error) {
			if name == "go" {
				return `C:\Go\bin\go.exe`, nil
			}
			if name == "wsl.exe" {
				return `C:\Windows\System32\wsl.exe`, nil
			}
			return "", errors.New("not found")
		},
		nil,
		func(_ context.Context, _ string, args []string) (string, error) {
			if slices.Contains(args, "/usr/bin/true") {
				return "", nil
			}
			return "/home/user/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.5.linux-amd64/bin/go", nil
		},
	)

	if svcWin.RepoRoot() != root {
		t.Errorf("RepoRoot = %q, want %q", svcWin.RepoRoot(), root)
	}
	dto := svcWin.Discover(t.Context())
	if !dto.WSLAvailable || !dto.GoAvailable {
		t.Fatalf("expected WSL and Go available: %+v", dto)
	}
	if !strings.Contains(dto.WSLGoPath, "go1.27.5") {
		t.Errorf("unexpected WSLGoPath: %q", dto.WSLGoPath)
	}
	if !dto.Engines.CPU.Present || !dto.Engines.CPU.Ready || !dto.Engines.GPU.Present || !dto.Engines.GPU.Ready || !dto.Engines.Colab.Present || !dto.Engines.Colab.Ready {
		t.Errorf("expected all 3 engines present and ready: %+v", dto.Engines)
	}
	// B-6a: directory exists with 0 binaries -> Present=true, Ready=false.
	emptyColabRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(emptyColabRoot, "Colab"), 0o700); err != nil {
		t.Fatal(err)
	}
	dtoNotReady := discovery.New(emptyColabRoot).WithOverrides("darwin", func(string) (string, error) { return "", errors.New("no") }, nil, nil).Discover(t.Context())
	if !dtoNotReady.Engines.Colab.Present || dtoNotReady.Engines.Colab.Ready {
		t.Errorf("B-6a: expected Colab Present=true Ready=false when binaries missing, got %+v", dtoNotReady.Engines.Colab)
	}
	if len(dto.Engines.CPU.Binaries) != 2 || !dto.Engines.CPU.Binaries[0].Exists || !dto.Engines.CPU.Binaries[1].Exists {
		t.Errorf("unexpected CPU binaries: %+v", dto.Engines.CPU.Binaries)
	}
	if dto.Engines.CPU.Binaries[0].ID != "fibcalc-win" || dto.Engines.CPU.Binaries[1].ID != "fibcalc-wsl" {
		t.Errorf("unexpected CPU binary IDs: %+v", dto.Engines.CPU.Binaries)
	}

	// Fallback CPU/fibcalc.exe when CPU/build/fibcalc.exe absent.
	if err := os.Remove(filepath.Join(root, "CPU", "build", "fibcalc.exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CPU", "fibcalc.exe"), []byte("fb"), 0o600); err != nil {
		t.Fatal(err)
	}
	dtoFallback := svcWin.Discover(t.Context())
	if !dtoFallback.Engines.CPU.Binaries[0].Exists || !strings.HasSuffix(dtoFallback.Engines.CPU.Binaries[0].Path, filepath.Join("CPU", "fibcalc.exe")) {
		t.Errorf("expected fallback CPU/fibcalc.exe, got %+v", dtoFallback.Engines.CPU.Binaries[0])
	}

	// Darwin OS reports no WSL.
	svcDarwin := discovery.New(root).WithOverrides("darwin", func(string) (string, error) { return "", errors.New("no") }, nil, nil)
	dtoDar := svcDarwin.Discover(t.Context())
	if dtoDar.WSLAvailable || dtoDar.GoAvailable || dtoDar.WSLGoPath != "" {
		t.Errorf("unexpected darwin discovery: %+v", dtoDar)
	}

	// Linux discovery path (resolves local Go >= 1.26, rejects go1.22).
	fakeGo := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(fakeGo, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	svcLin := discovery.New(root).WithOverrides(
		"linux",
		func(name string) (string, error) {
			if name == "go" {
				return fakeGo, nil
			}
			return "", errors.New("not found")
		},
		nil,
		func(_ context.Context, _ string, _ []string) (string, error) {
			return "go1.26.1", nil
		},
	)
	dtoLin := svcLin.Discover(t.Context())
	if !dtoLin.WSLAvailable || dtoLin.WSLGoPath != fakeGo {
		t.Errorf("linux discovery failed: wsl=%v goPath=%q", dtoLin.WSLAvailable, dtoLin.WSLGoPath)
	}

	// Old Go 1.22 rejected cleanly; unparseable version string ignored.
	svcOldGo := discovery.New(root).WithOverrides(
		"linux",
		func(name string) (string, error) { return fakeGo, nil },
		nil,
		func(_ context.Context, _ string, _ []string) (string, error) { return "go1.22.2", nil },
	)
	if dtoOld := svcOldGo.Discover(t.Context()); dtoOld.WSLGoPath != "" {
		t.Errorf("expected go1.22.2 rejected, got %q", dtoOld.WSLGoPath)
	}
	svcBadVer := discovery.New(root).WithOverrides(
		"linux",
		func(name string) (string, error) { return fakeGo, nil },
		nil,
		func(_ context.Context, _ string, _ []string) (string, error) { return "notgo", nil },
	)
	if dtoBad := svcBadVer.Discover(t.Context()); dtoBad.WSLGoPath != "" {
		t.Errorf("expected unparseable version rejected, got %q", dtoBad.WSLGoPath)
	}
	svcWinFailProbe := discovery.New(root).WithOverrides(
		"windows",
		func(name string) (string, error) { return name, nil },
		nil,
		func(_ context.Context, _ string, _ []string) (string, error) { return "", errors.New("wsl down") },
	)
	if dtoFail := svcWinFailProbe.Discover(t.Context()); dtoFail.WSLAvailable || dtoFail.WSLGoPath != "" {
		t.Errorf("expected failed WSL probe to report unavailable, got %+v", dtoFail)
	}
}

func TestBuildAllEightAllowlistedTargetsAndRealDefaultRunner(t *testing.T) {
	t.Parallel()
	root := setupFakeMonorepo(t)

	type call struct {
		bin  string
		args []string
		env  []string
	}
	var calls []call

	fakeGo := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(fakeGo, []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	svcLinux := discovery.New(root).WithOverrides(
		"linux",
		func(name string) (string, error) {
			if name == "go" {
				return fakeGo, nil
			}
			return "/usr/bin/" + name, nil
		},
		func(_ context.Context, bin string, args, extraEnv []string, onLog func(string, string)) error {
			calls = append(calls, call{bin: bin, args: slices.Clone(args), env: slices.Clone(extraEnv)})
			if onLog != nil {
				onLog("stdout", "built "+bin)
			}
			return nil
		},
		func(_ context.Context, _ string, _ []string) (string, error) {
			return "go1.26.1", nil
		},
	)

	for _, target := range domain.ValidBuildTargets() {
		var logged bool
		if err := svcLinux.Build(t.Context(), target, func(_, _ string) { logged = true }); err != nil {
			t.Errorf("Build(%q) linux error: %v", target, err)
		}
		if !logged {
			t.Errorf("Build(%q) did not stream log", target)
		}
	}
	if len(calls) != 8 {
		t.Fatalf("expected 8 build calls, got %d", len(calls))
	}
	// Verify CPU builds pass -pgo=auto (aligned with CPU/Makefile and default.pgo).
	if !slices.Contains(calls[0].args, "-pgo=auto") || !slices.Contains(calls[1].args, "-pgo=auto") {
		t.Errorf("expected cpu-win and cpu-wsl builds to pass -pgo=auto: win=%v wsl=%v", calls[0].args, calls[1].args)
	}

	// Verify unknown and retired cpu-gmp targets rejected.
	for _, badTarget := range []string{"rm-rf", "cpu-gmp"} {
		if err := svcLinux.Build(t.Context(), badTarget, nil); !errors.Is(err, discovery.ErrUnknownBuildTarget) {
			t.Errorf("Build(%q) expected ErrUnknownBuildTarget, got %v", badTarget, err)
		}
	}

	// Verify Windows WSL build routing when root has a drive letter.
	if len(root) >= 2 && root[1] == ':' {
		var winCalls []call
		svcWin := discovery.New(root).WithOverrides(
			"windows",
			func(name string) (string, error) { return name, nil },
			func(_ context.Context, bin string, args, extraEnv []string, _ func(string, string)) error {
				winCalls = append(winCalls, call{bin: bin, args: slices.Clone(args), env: slices.Clone(extraEnv)})
				return nil
			},
			func(_ context.Context, _ string, _ []string) (string, error) {
				return "/usr/local/go/bin/go", nil
			},
		)
		for _, target := range []string{domain.BuildCPUWSL, domain.BuildGPUCPU, domain.BuildGPUCUDA} {
			if err := svcWin.Build(t.Context(), target, nil); err != nil {
				t.Errorf("windows WSL build(%q) error: %v", target, err)
			}
		}
		if len(winCalls) != 3 {
			t.Fatalf("expected 3 windows WSL build calls, got %d", len(winCalls))
		}
		if !slices.Contains(winCalls[0].args, "-pgo=auto") {
			t.Errorf("expected windows cpu-wsl build to pass -pgo=auto: %v", winCalls[0].args)
		}
		for _, c := range winCalls {
			if c.bin != "wsl.exe" {
				t.Errorf("expected wsl.exe for WSL build, got %q", c.bin)
			}
		}
	}

	// Error paths: missing go / missing WSL Go / missing make.
	svcMissing := discovery.New(root).WithOverrides(
		"windows",
		func(string) (string, error) { return "", errors.New("missing") },
		nil,
		func(context.Context, string, []string) (string, error) { return "", errors.New("fail") },
	)
	if err := svcMissing.Build(t.Context(), domain.BuildCPUWin, nil); err == nil {
		t.Error("expected error when go missing")
	}
	if err := svcMissing.Build(t.Context(), domain.BuildCPUWSL, nil); err == nil {
		t.Error("expected error when WSL go missing")
	}
	if err := svcMissing.Build(t.Context(), domain.BuildGPUCPU, nil); err == nil {
		t.Error("expected error when wsl.exe missing")
	}
	svcLinNoMake := discovery.New(root).WithOverrides("linux", func(string) (string, error) { return "", errors.New("no make") }, nil, nil)
	if err := svcLinNoMake.Build(t.Context(), domain.BuildGPUCPU, nil); err == nil {
		t.Error("expected error when linux make missing")
	}

	// Exercise real defaultCommandRunner and defaultProbeRunner with a real tiny Go module in TempDir.
	realRoot := t.TempDir()
	cpuPkg := filepath.Join(realRoot, "CPU", "cmd", "fibcalc")
	if err := os.MkdirAll(cpuPkg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "CPU", "go.mod"), []byte("module example.com/fakefib\n\ngo 1.26.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpuPkg, "main.go"), []byte("package main\nfunc main(){}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svcReal := discovery.New(realRoot)
	_ = svcReal.Discover(t.Context())
	if err := svcReal.Build(t.Context(), domain.BuildCPUWin, func(_, _ string) {}); err != nil {
		t.Errorf("real defaultCommandRunner build cpu-win failed: %v", err)
	}
}

func TestDiscoverySanitizesEngineEnv(t *testing.T) {
	t.Setenv("FIBCALC_SEQUENCE", "lucas")
	t.Setenv("FIBTITAN_FOO", "1")
	t.Setenv("FIBCOLAB_BAR", "1")
	t.Setenv("FIBCOLAB_COLAB_BIN", "/opt/colab")
	t.Setenv("FIBCOLAB_SSH_BIN", "/usr/bin/ssh")
	t.Setenv("GOFLAGS", "-mod=readonly")
	t.Setenv("CC", "gcc")

	filtered := discovery.SanitizeDiscoveryEnv(os.Environ())
	envMap := make(map[string]string, len(filtered))
	for _, kv := range filtered {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			envMap[strings.ToUpper(k)] = v
		}
	}

	for _, blocked := range []string{"FIBCALC_SEQUENCE", "FIBTITAN_FOO", "FIBCOLAB_BAR"} {
		if _, found := envMap[blocked]; found {
			t.Errorf("expected %s to be stripped from discovery env", blocked)
		}
	}
	if envMap["FIBCOLAB_COLAB_BIN"] != "/opt/colab" || envMap["FIBCOLAB_SSH_BIN"] != "/usr/bin/ssh" {
		t.Errorf("expected FIBCOLAB_COLAB_BIN/FIBCOLAB_SSH_BIN preserved: %v", envMap)
	}
	if envMap["GOFLAGS"] != "-mod=readonly" || envMap["CC"] != "gcc" {
		t.Errorf("expected denylist-only behavior to preserve GOFLAGS and CC, got GOFLAGS=%q CC=%q", envMap["GOFLAGS"], envMap["CC"])
	}

	// Verify real defaultCommandRunner strips FIBCALC_* while preserving GOFLAGS.
	realRoot := t.TempDir()
	cpuPkg := filepath.Join(realRoot, "CPU", "cmd", "fibcalc")
	if err := os.MkdirAll(cpuPkg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "CPU", "go.mod"), []byte("module example.com/fakefibenv\n\ngo 1.26.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cpuPkg, "main.go"), []byte("package main\nfunc main(){}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := discovery.New(realRoot)
	if err := svc.Build(t.Context(), domain.BuildCPUWin, nil); err != nil {
		t.Errorf("real Build with sanitized env and GOFLAGS failed: %v", err)
	}
}

func TestDrainBoundedLinesAndSupervisedRunner(t *testing.T) {
	t.Parallel()

	// #36 #15: > 64 KiB single line must drain completely without deadlocking and truncate cleanly.
	hugeLine := strings.Repeat("A", 128*1024) + "\nnext-line\r\n"
	var lines []string
	discovery.DrainBoundedLines(strings.NewReader(hugeLine), func(line string) {
		lines = append(lines, line)
	})
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "...[truncated]") || lines[1] != "next-line" {
		t.Fatalf("DrainBoundedLines unexpected lines: len=%d firstSuffix=%v second=%q",
			len(lines), len(lines) > 0 && strings.HasSuffix(lines[0], "...[truncated]"), func() string {
				if len(lines) > 1 {
					return lines[1]
				}
				return ""
			}())
	}

	// #36 #15: WithSupervisedRunner routes Windows WSL builds with useWSL=true and local builds with useWSL=false.
	root := setupFakeMonorepo(t)
	if len(root) >= 2 && root[1] == ':' {
		type supCall struct {
			useWSL bool
			wslBin string
			bin    string
			args   []string
		}
		var supCalls []supCall
		svc := discovery.New(root).WithOverrides(
			"windows",
			func(name string) (string, error) { return name, nil },
			nil,
			func(_ context.Context, _ string, _ []string) (string, error) { return "/usr/local/go/bin/go", nil },
		).WithSupervisedRunner(func(_ context.Context, useWSL bool, wslBin, bin string, args, _ []string, _ func(string, string)) error {
			supCalls = append(supCalls, supCall{useWSL: useWSL, wslBin: wslBin, bin: bin, args: slices.Clone(args)})
			return nil
		})
		if err := svc.Build(t.Context(), domain.BuildCPUWin, nil); err != nil {
			t.Fatalf("supervised cpu-win: %v", err)
		}
		if err := svc.Build(t.Context(), domain.BuildGPUCUDA, nil); err != nil {
			t.Fatalf("supervised gpu-cuda: %v", err)
		}
		if len(supCalls) != 2 || supCalls[0].useWSL || !supCalls[1].useWSL || supCalls[1].bin != "/usr/bin/make" {
			t.Fatalf("unexpected supervised build routing: %+v", supCalls)
		}
	}
}

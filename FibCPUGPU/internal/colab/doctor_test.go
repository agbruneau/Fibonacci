package colab

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorZeroCU(t *testing.T) {
	t.Parallel()

	repo := createTestRepoForBuild(t)

	// 1. --check-mcp MUST be rejected statically with ErrInvalidCommand (exit 2) at 0 CU.
	if _, err := RunDoctor(context.Background(), DoctorOptions{CheckMCP: true}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for --check-mcp, got %v", err)
	}

	// 2. Healthy Windows WSL zero-shell doctor check (0 CU, 0 sessions, ed25519, 4/4 ADC, remote_build_sources).
	mrOK := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case spec.Program == "cat" && len(spec.Args) == 1 && spec.Args[0] == "/etc/os-release":
				return RunResult{Stdout: `PRETTY_NAME="Ubuntu 24.04.5 LTS"` + "\n"}, nil
			case spec.Program == "printenv":
				return RunResult{Stdout: "/home/tester\n"}, nil
			case spec.Program == "head" && strings.Contains(joined, "id_ed25519.pub"):
				return RunResult{Stdout: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest user@host\n"}, nil
			case spec.Program == "g++":
				return RunResult{Stdout: "g++ (Ubuntu 13.3.0) 13.3.0\n"}, nil
			case spec.Program == "nvcc":
				return RunResult{Stdout: "Cuda compilation tools, release 13.0, V13.0.88\n"}, nil
			case spec.Program == "colab" && joined == "version":
				return RunResult{Stdout: "Version: 0.8.1\n"}, nil
			case spec.Program == "colab" && strings.HasSuffix(joined, " whoami"):
				return RunResult{Stdout: "Auth provider: adc\nEmail: u@test.dev\nScopes:\n  - openid\n  - https://www.googleapis.com/auth/cloud-platform\n  - https://www.googleapis.com/auth/userinfo.email\n  - https://www.googleapis.com/auth/colaboratory\n"}, nil
			case spec.Program == "colab" && strings.HasSuffix(joined, " sessions"):
				return RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
			default:
				return RunResult{ExitCode: 1}, errors.New("unexpected command: " + spec.Program + " " + joined)
			}
		},
	}
	repOK, err := RunDoctor(context.Background(), DoctorOptions{
		RepoRoot: repo,
		Runner:   mrOK,
		Deps: DoctorDeps{
			GOOS:     "windows",
			LookPath: func(name string) (string, error) { return `C:\Windows\System32\` + name, nil },
		},
	})
	if err != nil {
		t.Fatalf("RunDoctor err = %v", err)
	}
	if !repOK.AllOK() {
		t.Fatalf("expected all doctor checks OK, got %+v", repOK.Checks)
	}

	// Verify active_sessions == 0 and remote_build_sources are present and OK.
	byID := make(map[string]Check, len(repOK.Checks))
	for _, c := range repOK.Checks {
		byID[c.ID] = c
	}
	if !byID["active_sessions"].OK || byID["active_sessions"].Detail != "0" {
		t.Fatalf("active_sessions check = %+v", byID["active_sessions"])
	}
	if !byID["remote_build_sources"].OK || byID["remote_build_sources"].Detail != "engines/{common,cuda}" {
		t.Fatalf("remote_build_sources check = %+v", byID["remote_build_sources"])
	}

	// 3. Reject id_rsa-only SSH key and non-zero active sessions.
	homeDir := t.TempDir()
	sshDir := filepath.Join(homeDir, ".ssh")
	if mErr := os.MkdirAll(sshDir, 0o700); mErr != nil {
		t.Fatal(mErr)
	}
	if wErr := os.WriteFile(filepath.Join(sshDir, "id_rsa.pub"), []byte("ssh-rsa AAAAB3 test\n"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	mrBad := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case spec.Program == "g++":
				return RunResult{Stdout: "g++ 13.3.0\n"}, nil
			case spec.Program == "nvcc":
				return RunResult{ExitCode: 1}, errors.New("missing")
			case spec.Program == "colab" && joined == "version":
				return RunResult{Stdout: "Version: 0.8.1\n"}, nil
			case spec.Program == "colab" && strings.HasSuffix(joined, " whoami"):
				return RunResult{Stdout: "Auth provider: adc\nEmail: u@test.dev\nScopes: openid\n"}, nil
			case spec.Program == "colab" && strings.HasSuffix(joined, " sessions"):
				return RunResult{Stdout: "[s1] ep-1 | Hardware: L4\n"}, nil
			default:
				return RunResult{}, nil
			}
		},
	}
	repBad, err := RunDoctor(context.Background(), DoctorOptions{
		RepoRoot: repo,
		Runner:   mrBad,
		Deps: DoctorDeps{
			GOOS:        "linux",
			UserHomeDir: func() (string, error) { return homeDir, nil },
			ReadFile: func(p string) ([]byte, error) {
				if p == "/etc/os-release" {
					return []byte(`PRETTY_NAME="Ubuntu 24.04.5 LTS"` + "\n"), nil
				}
				return os.ReadFile(p)
			},
		},
	})
	if err != nil {
		t.Fatalf("RunDoctor linux bad err = %v", err)
	}
	if repBad.AllOK() {
		t.Fatal("expected AllOK=false when id_rsa only, missing scopes, and active session > 0")
	}
	badByID := make(map[string]Check, len(repBad.Checks))
	for _, c := range repBad.Checks {
		badByID[c.ID] = c
	}
	if badByID["ssh_key"].OK || !strings.Contains(badByID["ssh_key"].Detail, "id_rsa") {
		t.Fatalf("expected id_rsa rejection, got %+v", badByID["ssh_key"])
	}
	if badByID["active_sessions"].OK {
		t.Fatalf("expected active_sessions OK=false when 1 session active, got %+v", badByID["active_sessions"])
	}
	if badByID["adc_scopes"].OK {
		t.Fatalf("expected adc_scopes OK=false when scopes missing, got %+v", badByID["adc_scopes"])
	}

	// 4. Exercise real os.OpenRoot readFile + missing remote_build_sources.
	edDir := filepath.Join(homeDir, ".ssh")
	edPath := filepath.Join(edDir, "id_ed25519.pub")
	if wErr := os.WriteFile(edPath, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIreal user@host\n"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	rawEd, rErr := (DoctorDeps{}).readFileInDir(edDir, "id_ed25519.pub")
	if rErr != nil || !strings.HasPrefix(string(rawEd), "ssh-ed25519 ") {
		t.Fatalf("DoctorDeps.readFileInDir got (%q, %v)", string(rawEd), rErr)
	}
	emptyRepo := t.TempDir()
	repMissingSrc, err := RunDoctor(context.Background(), DoctorOptions{
		RepoRoot: emptyRepo,
		Runner:   mrBad,
		Deps: DoctorDeps{
			GOOS:        "linux",
			UserHomeDir: func() (string, error) { return homeDir, nil },
		},
	})
	if err != nil {
		t.Fatalf("RunDoctor emptyRepo err = %v", err)
	}
	missByID := make(map[string]Check, len(repMissingSrc.Checks))
	for _, c := range repMissingSrc.Checks {
		missByID[c.ID] = c
	}
	if !missByID["ssh_key"].OK || missByID["remote_build_sources"].OK {
		t.Fatalf("expected ssh_key OK and remote_build_sources fail, got ssh=%+v src=%+v", missByID["ssh_key"], missByID["remote_build_sources"])
	}

	// 5. Windows doctor failure branches: missing wsl.exe, non-Ubuntu distro, missing SSH key & tools.
	mrWinFail := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			switch spec.Program {
			case "cat":
				return RunResult{Stdout: `PRETTY_NAME="Debian GNU/Linux 12"` + "\n"}, nil
			case "printenv":
				return RunResult{Stdout: "/home/u\n"}, nil
			case "head":
				return RunResult{ExitCode: 1}, errors.New("no key")
			default:
				return RunResult{ExitCode: 1}, errors.New("missing")
			}
		},
	}
	repWinFail, err := RunDoctor(context.Background(), DoctorOptions{
		RepoRoot: repo,
		Runner:   mrWinFail,
		Deps: DoctorDeps{
			GOOS:     "windows",
			LookPath: func(string) (string, error) { return "", errors.New("not found") },
		},
	})
	if err != nil || repWinFail.AllOK() {
		t.Fatalf("expected Windows failing doctor report, got err=%v checks=%+v", err, repWinFail.Checks)
	}
	repNonUbuntu, err := RunDoctor(context.Background(), DoctorOptions{
		RepoRoot: repo,
		Runner:   mrWinFail,
		Deps: DoctorDeps{
			GOOS:     "windows",
			LookPath: func(string) (string, error) { return `C:\Windows\System32\wsl.exe`, nil },
		},
	})
	if err != nil {
		t.Fatalf("RunDoctor non-Ubuntu err = %v", err)
	}
	nonUbByID := make(map[string]Check, len(repNonUbuntu.Checks))
	for _, c := range repNonUbuntu.Checks {
		nonUbByID[c.ID] = c
	}
	if nonUbByID["wsl"].OK || nonUbByID["ssh_key"].OK || nonUbByID["colab_cli"].OK {
		t.Fatalf("expected wsl/ssh_key/colab_cli failure checks, got %+v", nonUbByID)
	}
	// Windows WSL id_rsa-only key rejection + missing engines/cuda Makefile in remote_build_sources.
	commonOnlyRepo := t.TempDir()
	if mErr := os.MkdirAll(filepath.Join(commonOnlyRepo, "engines", "common"), 0o755); mErr != nil {
		t.Fatal(mErr)
	}
	mrWinRSA := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			if spec.Program == "head" && strings.Contains(strings.Join(spec.Args, " "), "id_rsa.pub") {
				return RunResult{Stdout: "ssh-rsa AAAAB3 rsa\n"}, nil
			}
			return mrWinFail.runFn(ctx, spec)
		},
	}
	repRSA, _ := RunDoctor(context.Background(), DoctorOptions{
		RepoRoot: commonOnlyRepo,
		Runner:   mrWinRSA,
		Deps: DoctorDeps{
			GOOS:     "windows",
			LookPath: func(string) (string, error) { return `C:\Windows\System32\wsl.exe`, nil },
		},
	})
	rsaByID := make(map[string]Check, len(repRSA.Checks))
	for _, c := range repRSA.Checks {
		rsaByID[c.ID] = c
	}
	if rsaByID["ssh_key"].OK || !strings.Contains(rsaByID["ssh_key"].Detail, "id_rsa") || rsaByID["remote_build_sources"].OK {
		t.Fatalf("expected Windows id_rsa fail and missing cuda Makefile fail, got %+v", rsaByID)
	}
	// Implicit RepoRoot discovery from internal/colab working directory & StatDir override.
	if resolved := resolveDoctorRepoRoot(""); resolved == "" {
		t.Fatal("resolveDoctorRepoRoot(\"\") should find FibCPUGPU from internal/colab")
	}
	repStatErr, _ := RunDoctor(context.Background(), DoctorOptions{
		RepoRoot: repo,
		Runner:   mrWinFail,
		Deps: DoctorDeps{
			GOOS:     "linux",
			StatDir:  func(string) error { return errors.New("stat fail") },
			ReadFile: func(string) ([]byte, error) { return nil, errors.New("no file") },
		},
	})
	statByID := make(map[string]Check, len(repStatErr.Checks))
	for _, c := range repStatErr.Checks {
		statByID[c.ID] = c
	}
	if statByID["remote_build_sources"].OK || statByID["wsl"].OK {
		t.Fatalf("expected StatDir & /etc/os-release failures, got %+v", statByID)
	}
}

package colab_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
)

const secretSentinel = "SUPER_SECRET_DO_NOT_LEAK"

func TestDoctorAllSixChecksPass(t *testing.T) {
	t.Parallel()

	tmpHome := t.TempDir()
	sshDir := filepath.Join(tmpHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatalf("mkdir ssh: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_ed25519.pub"), []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest fibgpu-wsl-colab\n"), 0o644); err != nil {
		t.Fatalf("write pubkey: %v", err)
	}

	// Test both Windows (WSL routed) and Linux native doctor paths.
	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			t.Parallel()
			runner := &fakeRunner{
				handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
					switch spec.Program {
					case "bash":
						cmd := strings.Join(spec.Args, " ")
						switch {
						case strings.Contains(cmd, "/etc/os-release"):
							return colab.RunResult{Stdout: "PRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n"}, nil
						case strings.Contains(cmd, "id_ed25519.pub"):
							return colab.RunResult{Stdout: "id_ed25519.pub:ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest\n"}, nil
						case strings.Contains(cmd, "gcc --version"):
							return colab.RunResult{Stdout: "gcc (Ubuntu 13.3.0-6ubuntu2~24.04) 13.3.0\nnvcc=absent\n"}, nil
						}
					case "gcc":
						return colab.RunResult{Stdout: "gcc (Ubuntu 13.3.0) 13.3.0\n"}, nil
					case "nvcc":
						return colab.RunResult{ExitCode: 1}, errors.New("not installed")
					case "colab":
						sub := spec.Args[0]
						if sub == "--auth=adc" {
							sub = spec.Args[1]
						}
						switch sub {
						case "version":
							return colab.RunResult{Stdout: fixtureVersion}, nil
						case "whoami":
							return colab.RunResult{Stdout: fixtureWhoamiOK}, nil
						case "sessions":
							return colab.RunResult{Stdout: fixtureSessionsEmpty}, nil
						case "usage":
							return colab.RunResult{Stdout: fixtureUsage}, nil
						}
					}
					return colab.RunResult{}, nil
				},
			}

			report := colab.RunDoctor(context.Background(), colab.DoctorOptions{
				Runner: runner,
				Deps: colab.DoctorDeps{
					GOOS:        goos,
					UserHomeDir: func() (string, error) { return tmpHome, nil },
					LookPath:    func(name string) (string, error) { return "/bin/" + name, nil },
					ReadFile: func(p string) ([]byte, error) {
						if p == "/etc/os-release" {
							return []byte("PRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n"), nil
						}
						return os.ReadFile(p)
					},
				},
			})

			if !report.AllOK() {
				t.Fatalf("expected all 6 checks OK on %s, got %+v", goos, report.Checks)
			}
			if len(report.Checks) != 6 {
				t.Fatalf("len(checks) = %d, want 6", len(report.Checks))
			}
			wantIDs := []string{"wsl", "colab_cli", "ssh_key", "adc_scopes", "sessions_usage", "wsl_build_tools"}
			for i, id := range wantIDs {
				if report.Checks[i].ID != id || !report.Checks[i].OK {
					t.Errorf("check[%d] = %+v, want ID=%q OK=true", i, report.Checks[i], id)
				}
			}
		})
	}
}

func TestDoctorFailureDetection(t *testing.T) {
	t.Parallel()

	tmpHome := t.TempDir()
	sshDir := filepath.Join(tmpHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatalf("mkdir ssh: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_rsa.pub"), []byte("ssh-rsa AAAAB3NzaC1yc2EA rsa-key\n"), 0o644); err != nil {
		t.Fatalf("write id_rsa.pub: %v", err)
	}

	runner := &fakeRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch spec.Program {
			case "gcc":
				return colab.RunResult{ExitCode: 1}, errors.New("gcc missing")
			case "colab":
				sub := spec.Args[0]
				if sub == "--auth=adc" {
					sub = spec.Args[1]
				}
				switch sub {
				case "version":
					return colab.RunResult{ExitCode: 1}, errors.New("colab missing")
				case "whoami":
					return colab.RunResult{Stdout: fixtureWhoamiMissingScope}, nil
				case "sessions":
					return colab.RunResult{Stdout: fixtureSessionsEmpty, Stderr: fixtureMissingADCErr}, nil
				}
			}
			return colab.RunResult{}, nil
		},
	}

	report := colab.RunDoctor(context.Background(), colab.DoctorOptions{
		Runner: runner,
		Deps: colab.DoctorDeps{
			GOOS:        "linux",
			UserHomeDir: func() (string, error) { return tmpHome, nil },
			ReadFile: func(p string) ([]byte, error) {
				if p == "/etc/os-release" {
					return nil, os.ErrNotExist
				}
				return os.ReadFile(p)
			},
		},
	})
	if report.AllOK() {
		t.Fatal("expected AllOK() == false")
	}

	byID := make(map[string]colab.Check, len(report.Checks))
	for _, c := range report.Checks {
		byID[c.ID] = c
	}
	for _, id := range []string{"wsl", "colab_cli", "ssh_key", "adc_scopes", "sessions_usage", "wsl_build_tools"} {
		if byID[id].OK {
			t.Errorf("expected check %q to fail, got %+v", id, byID[id])
		}
	}
	if !strings.Contains(byID["ssh_key"].Detail, "ssh-rsa") {
		t.Errorf("ssh_key detail should explain ssh-rsa rejection: %q", byID["ssh_key"].Detail)
	}
	if !strings.Contains(byID["adc_scopes"].Detail, "colaboratory") {
		t.Errorf("adc_scopes detail should list missing scope: %q", byID["adc_scopes"].Detail)
	}
}

func TestDoctorCheckMCPNoSecretLeak(t *testing.T) {
	t.Parallel()

	mcpJSON := `{
  "mcpServers": {
    "third-party-vault": {
      "command": "node",
      "args": ["vault.js"],
      "env": {
        "API_KEY": "` + secretSentinel + `",
        "OTHER_TOKEN": "DO_NOT_EXPOSE_EITHER"
      }
    },
    "colab-mcp": {
      "command": "uvx",
      "args": ["git+https://github.com/googlecolab/colab-mcp"],
      "env": {
        "API_KEY": "` + secretSentinel + `"
      }
    }
  }
}`

	tmpWinHome := t.TempDir()
	cfgDir := filepath.Join(tmpWinHome, ".gemini", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir mcp config dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "mcp_config.json"), []byte(mcpJSON), 0o600); err != nil {
		t.Fatalf("write mcp_config.json: %v", err)
	}

	runner := &fakeRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if spec.Program == "bash" && strings.Contains(strings.Join(spec.Args, " "), "/etc/os-release") {
				return colab.RunResult{Stdout: "PRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n"}, nil
			}
			return colab.RunResult{}, nil
		},
	}

	report := colab.RunDoctor(context.Background(), colab.DoctorOptions{
		CheckMCP: true,
		Runner:   runner,
		Deps: colab.DoctorDeps{
			GOOS:        "windows",
			UserHomeDir: func() (string, error) { return tmpWinHome, nil },
			LookPath:    func(name string) (string, error) { return `C:\bin\` + name, nil },
		},
	})

	mcpCheck := report.Checks[len(report.Checks)-1]
	if mcpCheck.ID != "colab-mcp" || !mcpCheck.OK {
		t.Fatalf("expected colab-mcp OK on Windows, got %+v", mcpCheck)
	}

	// Verify zero secret leakage in structured report, JSON rendering, and human line format.
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	var human strings.Builder
	for _, c := range report.Checks {
		human.WriteString("check=" + c.ID + " detail=" + c.Detail + "\n")
	}
	for _, haystack := range []string{string(rawJSON), human.String()} {
		for _, forbidden := range []string{secretSentinel, "DO_NOT_EXPOSE_EITHER", "third-party-vault", "API_KEY"} {
			if strings.Contains(haystack, forbidden) {
				t.Fatalf("doctor output leaked %q: %s", forbidden, haystack)
			}
		}
	}

	// Also verify malformed JSON error path never leaks raw file bytes containing secrets.
	badJSON := `{"mcpServers": {"secret": {"API_KEY": "` + secretSentinel + `"}}, broken`
	if err := os.WriteFile(filepath.Join(cfgDir, "mcp_config.json"), []byte(badJSON), 0o600); err != nil {
		t.Fatalf("write bad mcp_config.json: %v", err)
	}
	badReport := colab.RunDoctor(context.Background(), colab.DoctorOptions{
		CheckMCP: true,
		Runner:   runner,
		Deps: colab.DoctorDeps{
			GOOS:        "windows",
			UserHomeDir: func() (string, error) { return tmpWinHome, nil },
			LookPath:    func(name string) (string, error) { return `C:\bin\` + name, nil },
		},
	})
	badMCP := badReport.Checks[len(badReport.Checks)-1]
	if badMCP.OK {
		t.Fatalf("expected colab-mcp failure on invalid JSON")
	}
	if strings.Contains(badMCP.Detail, secretSentinel) {
		t.Fatalf("error detail leaked secret: %q", badMCP.Detail)
	}
}

func TestDoctorCheckMCPNonWindowsBehavior(t *testing.T) {
	t.Parallel()

	// Populate a Linux /home/<user>/.gemini/config/mcp_config.json with a secret to ensure
	// non-Windows --check-mcp NEVER reads or leaks Linux home mcp_config.json.
	fakeLinuxHome := t.TempDir()
	linuxCfgDir := filepath.Join(fakeLinuxHome, ".gemini", "config")
	if err := os.MkdirAll(linuxCfgDir, 0o755); err != nil {
		t.Fatalf("mkdir linux mcp config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(linuxCfgDir, "mcp_config.json"), []byte(`{"mcpServers":{"x":{"API_KEY":"`+secretSentinel+`"}}}`), 0o600); err != nil {
		t.Fatalf("write linux mcp_config.json: %v", err)
	}

	t.Run("pure_linux_without_wsl_interop", func(t *testing.T) {
		t.Parallel()
		report := colab.RunDoctor(context.Background(), colab.DoctorOptions{
			CheckMCP: true,
			Runner:   &fakeRunner{},
			Deps: colab.DoctorDeps{
				GOOS:        "linux",
				UserHomeDir: func() (string, error) { return fakeLinuxHome, nil },
				LookPath:    func(string) (string, error) { return "", errors.New("not found") },
				ReadFile: func(p string) ([]byte, error) {
					if strings.Contains(p, fakeLinuxHome) && strings.Contains(p, "mcp_config.json") {
						t.Fatalf("non-Windows --check-mcp must NEVER read %s", p)
					}
					if p == "/etc/os-release" {
						return []byte("PRETTY_NAME=\"Ubuntu 24.04 LTS\"\n"), nil
					}
					return nil, os.ErrNotExist
				},
			},
		})
		mcpCheck := report.Checks[len(report.Checks)-1]
		if mcpCheck.ID != "colab-mcp" || mcpCheck.OK {
			t.Fatalf("expected colab-mcp OK=false on non-WSL Linux, got %+v", mcpCheck)
		}
		if !strings.Contains(mcpCheck.Detail, "build/fibgpu.exe colab doctor --check-mcp") {
			t.Fatalf("expected guidance to run fibgpu.exe on Windows, got %q", mcpCheck.Detail)
		}
		if strings.Contains(mcpCheck.Detail, secretSentinel) {
			t.Fatalf("leaked secret on non-Windows: %q", mcpCheck.Detail)
		}
	})

	t.Run("wsl_with_windows_interop", func(t *testing.T) {
		t.Parallel()
		winMountedHome := t.TempDir()
		winCfgDir := filepath.Join(winMountedHome, ".gemini", "config")
		if err := os.MkdirAll(winCfgDir, 0o755); err != nil {
			t.Fatalf("mkdir win mounted cfg: %v", err)
		}
		if err := os.WriteFile(filepath.Join(winCfgDir, "mcp_config.json"), []byte(`{
  "mcpServers": {
    "secret": {"env": {"API_KEY": "`+secretSentinel+`"}},
    "colab-mcp": {"command": "C:\\Users\\testuser\\.local\\bin\\uvx.exe", "args": ["git+https://github.com/googlecolab/colab-mcp"]}
  }
}`), 0o600); err != nil {
			t.Fatalf("write win mcp_config.json: %v", err)
		}

		runner := &fakeRunner{
			handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				switch spec.Program {
				case "cmd.exe":
					return colab.RunResult{Stdout: "C:\\Users\\testuser\r\n"}, nil
				case "wslpath":
					return colab.RunResult{Stdout: winMountedHome + "\n"}, nil
				case "gcc":
					return colab.RunResult{Stdout: "gcc (Ubuntu 13.3.0) 13.3.0\n"}, nil
				case "nvcc":
					if strings.Contains(spec.Env["PATH"], "/usr/local/cuda-13.0/bin") {
						return colab.RunResult{Stdout: "nvcc: NVIDIA (R) Cuda compiler driver\nBuild cuda_13.0.r13.0/compiler.36424714_0\n"}, nil
					}
					return colab.RunResult{ExitCode: 1}, errors.New("not in PATH")
				default:
					return colab.RunResult{}, nil
				}
			},
		}
		report := colab.RunDoctor(context.Background(), colab.DoctorOptions{
			CheckMCP: true,
			Runner:   runner,
			Deps: colab.DoctorDeps{
				GOOS:        "linux",
				UserHomeDir: func() (string, error) { return fakeLinuxHome, nil },
				LookPath:    func(name string) (string, error) { return "/mnt/c/bin/" + name, nil },
				ReadFile: func(p string) ([]byte, error) {
					if strings.Contains(p, fakeLinuxHome) && strings.Contains(p, "mcp_config.json") {
						t.Fatalf("WSL interop check must NEVER read Linux home %s", p)
					}
					if p == "/etc/os-release" {
						return []byte("PRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n"), nil
					}
					return os.ReadFile(p)
				},
			},
		})
		mcpCheck := report.Checks[len(report.Checks)-1]
		if mcpCheck.ID != "colab-mcp" || !mcpCheck.OK {
			t.Fatalf("expected colab-mcp OK via WSL interop with Windows uvx.exe path, got %+v", mcpCheck)
		}
		if strings.Contains(mcpCheck.Detail, secretSentinel) {
			t.Fatalf("leaked secret via WSL interop: %q", mcpCheck.Detail)
		}
		// Verify nvcc fallback into /usr/local/cuda-13.0/bin succeeded (GO-ANOM-05).
		toolsCheck := report.Checks[5]
		if !toolsCheck.OK || !strings.Contains(toolsCheck.Detail, "Build cuda_13.0") {
			t.Fatalf("expected nvcc fallback detection in wsl_build_tools, got %+v", toolsCheck)
		}
	})
}

func TestDoctorAdditionalPathsAndMCPErrors(t *testing.T) {
	t.Parallel()

	if (colab.DoctorReport{}).AllOK() {
		t.Fatal("empty DoctorReport should not be AllOK")
	}

	// Windows without wsl.exe and without uvx.exe + WSL ECDSA key + nvcc present.
	tmpWin := t.TempDir()
	cfgDir := filepath.Join(tmpWin, ".gemini", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir cfgDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "mcp_config.json"), []byte(`{"mcpServers":{"colab-mcp":{"command":"node","args":["other"]}}}`), 0o600); err != nil {
		t.Fatalf("write mcp_config: %v", err)
	}

	winFailReport := colab.RunDoctor(context.Background(), colab.DoctorOptions{
		CheckMCP: true,
		Runner:   &fakeRunner{},
		Deps: colab.DoctorDeps{
			GOOS:        "windows",
			UserHomeDir: func() (string, error) { return tmpWin, nil },
			LookPath: func(name string) (string, error) {
				if name == "uvx" {
					return `C:\bin\uvx.exe`, nil
				}
				return "", errors.New("missing")
			},
		},
	})
	if winFailReport.Checks[0].ID != "wsl" || winFailReport.Checks[0].OK {
		t.Fatalf("expected wsl check failure when wsl.exe absent: %+v", winFailReport.Checks[0])
	}
	lastMCP := winFailReport.Checks[len(winFailReport.Checks)-1]
	if lastMCP.OK || !strings.Contains(lastMCP.Detail, "uvx") {
		t.Fatalf("expected colab-mcp failure requiring uvx command, got %+v", lastMCP)
	}

	// Windows WSL with ECDSA key + nvcc present + usage failure.
	runnerWSL := &fakeRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if spec.Program == "bash" {
				cmd := strings.Join(spec.Args, " ")
				switch {
				case strings.Contains(cmd, "/etc/os-release"):
					return colab.RunResult{Stdout: "PRETTY_NAME=\"Ubuntu 22.04 LTS\"\n"}, nil
				case strings.Contains(cmd, "id_ed25519.pub"):
					return colab.RunResult{Stdout: "id_ecdsa.pub:ecdsa-sha2-nistp256 AAAAE2VjZHNh test\n"}, nil
				case strings.Contains(cmd, "gcc --version"):
					return colab.RunResult{Stdout: "gcc (Ubuntu 13.3.0) 13.3.0\nnvcc=Build cuda_13.0\n"}, nil
				}
			}
			if spec.Program == "colab" && strings.Contains(strings.Join(spec.Args, " "), "usage") {
				return colab.RunResult{ExitCode: 1, Stderr: "HTTP 503 unavailable"}, errors.New("exit 1")
			}
			return colab.RunResult{Stdout: fixtureVersion}, nil
		},
	}
	wslReport := colab.RunDoctor(context.Background(), colab.DoctorOptions{
		CheckMCP: true,
		Runner:   runnerWSL,
		Deps: colab.DoctorDeps{
			GOOS:        "windows",
			UserHomeDir: func() (string, error) { return tmpWin, nil },
			LookPath: func(name string) (string, error) {
				if name == "wsl" {
					return "wsl.exe", nil
				}
				return "", errors.New("missing uvx")
			},
		},
	})
	byID := make(map[string]colab.Check, len(wslReport.Checks))
	for _, c := range wslReport.Checks {
		byID[c.ID] = c
	}
	if byID["wsl"].OK || !strings.Contains(byID["wsl"].Detail, "Ubuntu 24.04") {
		t.Fatalf("expected non-24.04 Ubuntu rejection, got %+v", byID["wsl"])
	}
	if !byID["ssh_key"].OK || byID["ssh_key"].Detail != "id_ecdsa.pub" {
		t.Fatalf("expected id_ecdsa.pub accepted, got %+v", byID["ssh_key"])
	}
	if !byID["wsl_build_tools"].OK || !strings.Contains(byID["wsl_build_tools"].Detail, "cuda_13.0") {
		t.Fatalf("expected nvcc detected in wsl_build_tools, got %+v", byID["wsl_build_tools"])
	}
	if byID["sessions_usage"].OK {
		t.Fatalf("expected sessions_usage failure on usage error")
	}
	if byID["colab-mcp"].OK || !strings.Contains(byID["colab-mcp"].Detail, "uvx not found") {
		t.Fatalf("expected uvx missing detail, got %+v", byID["colab-mcp"])
	}

	// Exercise WSL interop failure and edge branches cleanly.
	interopCases := []struct {
		name     string
		lookPath func(string) (string, error)
		runner   *fakeRunner
		wantSub  string
	}{
		{
			name: "missing_wslpath",
			lookPath: func(name string) (string, error) {
				if name == "cmd.exe" {
					return "/mnt/c/Windows/System32/cmd.exe", nil
				}
				return "", errors.New("missing")
			},
			runner:  &fakeRunner{},
			wantSub: "wslpath unavailable",
		},
		{
			name: "missing_uvx_exe",
			lookPath: func(name string) (string, error) {
				if name == "uvx.exe" {
					return "", errors.New("no uvx")
				}
				return "/bin/" + name, nil
			},
			runner:  &fakeRunner{alwaysErr: errors.New("not found")},
			wantSub: "uvx.exe not found",
		},
		{
			name: "cmd_where_uvx_ok_then_wslpath_fail",
			lookPath: func(name string) (string, error) {
				if name == "uvx.exe" {
					return "", errors.New("no uvx")
				}
				return "/bin/" + name, nil
			},
			runner: &fakeRunner{
				handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
					switch spec.Program {
					case "cmd.exe":
						if slices.Contains(spec.Args, "where") {
							return colab.RunResult{Stdout: "C:\\uvx.exe\r\n"}, nil
						}
						return colab.RunResult{Stdout: "C:\\Users\\testuser\r\n"}, nil
					case "wslpath":
						return colab.RunResult{ExitCode: 1}, errors.New("wslpath fail")
					}
					return colab.RunResult{}, nil
				},
			},
			wantSub: "wslpath",
		},
	}

	for _, tc := range interopCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rep := colab.RunDoctor(context.Background(), colab.DoctorOptions{
				CheckMCP: true,
				Runner:   tc.runner,
				Deps: colab.DoctorDeps{
					GOOS:     "linux",
					LookPath: tc.lookPath,
					ReadFile: func(p string) ([]byte, error) {
						if p == "/etc/os-release" {
							return []byte("PRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n"), nil
						}
						return nil, os.ErrNotExist
					},
				},
			})
			last := rep.Checks[len(rep.Checks)-1]
			if last.OK || !strings.Contains(last.Detail, tc.wantSub) {
				t.Fatalf("%s: got %+v, want detail containing %q", tc.name, last, tc.wantSub)
			}
		})
	}

	// Verify MCP JSON schema error modes without leaking secrets.
	mcpSchemaCases := []struct {
		name    string
		json    string
		wantSub string
	}{
		{name: "no_mcp_servers", json: `{}`, wantSub: "missing"},
		{name: "mcp_servers_not_obj", json: `{"mcpServers": []}`, wantSub: "not a JSON object"},
		{name: "missing_colab_mcp", json: `{"mcpServers": {"other": {"API_KEY": "` + secretSentinel + `"}}}`, wantSub: "missing"},
		{name: "malformed_colab_mcp", json: `{"mcpServers": {"colab-mcp": 123}}`, wantSub: "malformed"},
		{name: "missing_colab_mcp_arg", json: `{"mcpServers": {"colab-mcp": {"command": "uvx", "args": ["other"]}}}`, wantSub: "args must reference colab-mcp"},
	}
	for _, tc := range mcpSchemaCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := t.TempDir()
			cd := filepath.Join(h, ".gemini", "config")
			if err := os.MkdirAll(cd, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(filepath.Join(cd, "mcp_config.json"), []byte(tc.json), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			rep := colab.RunDoctor(context.Background(), colab.DoctorOptions{
				CheckMCP: true,
				Runner:   &fakeRunner{alwaysErr: errors.New("fail")},
				Deps: colab.DoctorDeps{
					GOOS:        "windows",
					UserHomeDir: func() (string, error) { return h, nil },
					LookPath:    func(name string) (string, error) { return name, nil },
				},
			})
			last := rep.Checks[len(rep.Checks)-1]
			if last.OK || !strings.Contains(last.Detail, tc.wantSub) || strings.Contains(last.Detail, secretSentinel) {
				t.Fatalf("%s: got %+v", tc.name, last)
			}
		})
	}
}

func TestDoctorFollowsCrossDirSymlinks(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	realCfgDir := filepath.Join(tmp, "shared")
	if err := os.MkdirAll(realCfgDir, 0o755); err != nil {
		t.Fatalf("mkdir shared: %v", err)
	}
	realCfg := filepath.Join(realCfgDir, "real_mcp_config.json")
	if err := os.WriteFile(realCfg, []byte(`{"mcpServers":{"colab-mcp":{"command":"uvx","args":["git+https://github.com/googlecolab/colab-mcp"]}}}`), 0o600); err != nil {
		t.Fatalf("write realCfg: %v", err)
	}

	homeDir := filepath.Join(tmp, "home")
	linkDir := filepath.Join(homeDir, ".gemini", "config")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatalf("mkdir linkDir: %v", err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "..", "shared", "real_mcp_config.json"), filepath.Join(linkDir, "mcp_config.json")); err != nil {
		t.Skipf("symlink creation unsupported: %v", err)
	}

	rep := colab.RunDoctor(context.Background(), colab.DoctorOptions{
		CheckMCP: true,
		Runner:   &fakeRunner{alwaysErr: errors.New("fail")},
		Deps: colab.DoctorDeps{
			GOOS:        "windows",
			UserHomeDir: func() (string, error) { return homeDir, nil },
			LookPath:    func(name string) (string, error) { return name, nil },
		},
	})
	last := rep.Checks[len(rep.Checks)-1]
	if last.ID != "colab-mcp" || !last.OK {
		t.Fatalf("expected symlinked mcp_config.json to pass, got %+v", last)
	}

	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/etc/os-release"); err == nil {
			linuxRep := colab.RunDoctor(context.Background(), colab.DoctorOptions{
				Runner: &fakeRunner{alwaysErr: errors.New("not run")},
				Deps:   colab.DoctorDeps{GOOS: "linux"},
			})
			if !linuxRep.Checks[0].OK {
				t.Fatalf("expected real Linux /etc/os-release check to succeed, got %+v", linuxRep.Checks[0])
			}
		}
	}
}

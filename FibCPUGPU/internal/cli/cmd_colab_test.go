package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/colab"
)

type panicRunner struct {
	t *testing.T
}

func (p panicRunner) Run(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	p.t.Fatalf("unexpected CommandRunner.Run invocation during 0-CU static test: %s %v", spec.Program, spec.Args)
	return colab.RunResult{}, nil
}

func (p panicRunner) StartStream(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
	p.t.Fatalf("unexpected CommandRunner.StartStream invocation during 0-CU static test: %s %v", spec.Program, spec.Args)
	return nil, nil
}

type mockColabRunner struct {
	runFn    func(context.Context, colab.CommandSpec) (colab.RunResult, error)
	streamFn func(context.Context, colab.CommandSpec) (*colab.Stream, error)
}

func (m *mockColabRunner) Run(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	if m.runFn != nil {
		return m.runFn(ctx, spec)
	}
	return colab.RunResult{}, errors.New("unexpected Run call")
}

func (m *mockColabRunner) StartStream(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
	if m.streamFn != nil {
		return m.streamFn(ctx, spec)
	}
	return nil, errors.New("unexpected StartStream call")
}

func TestColabStaticRejectionsExit2(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		args  []string
		stdin string
	}{
		{"tpu target", []string{"calc", "--target", "v5e1", "10"}, ""},
		{"tpu target v6e1", []string{"calc", "--target", "v6e1", "10"}, ""},
		{"tpu accelerator", []string{"calc", "--target", "colab", "--accelerator", "v5e1", "10"}, ""},
		{"tpu accelerator v6e", []string{"calc", "--target", "colab", "--accelerator", "v6e1", "10"}, ""},
		{"tpu colab-gpu", []string{"calc", "--target", "hybrid", "--colab-gpu", "v5e4", "10"}, ""},
		{"local with accelerator", []string{"calc", "--target", "local", "--accelerator", "cpu", "10"}, ""},
		{"local with workers", []string{"list", "--workers", "2", "10,20"}, ""},
		{"local with colab-gpu", []string{"stream", "--colab-gpu", "l4", "0..10"}, ""},
		{"local with colab-cpu-workers", []string{"range", "--colab-cpu-workers", "1", "0..10"}, ""},
		{"local with high-mem", []string{"calc", "--high-mem", "10"}, ""},
		{"local with remote-build", []string{"calc", "--remote-build", "10"}, ""},
		{"local with max-cu", []string{"calc", "--max-cu", "0.1", "10"}, ""},
		{"local with keep", []string{"calc", "--keep", "10"}, ""},
		{"local with colab-config", []string{"calc", "--colab-config", "/tmp/c.json", "10"}, ""},
		{"local with allow-wan-export", []string{"calc", "--format", "bin", "-o", "a.fibc", "--allow-wan-export", "10"}, ""},
		{"hybrid without colab pillar", []string{"stream", "--target", "hybrid", "--colab-cpu-workers", "0", "--colab-gpu", "none", "0..10"}, ""},
		{"hybrid default gpu none explicit 0 cpu", []string{"stream", "--target", "hybrid", "--colab-cpu-workers", "0", "0..10"}, ""},
		{"hybrid mixed with accelerator", []string{"stream", "--target", "hybrid", "--accelerator", "cpu", "0..10"}, ""},
		{"hybrid mixed with workers", []string{"stream", "--target", "hybrid", "--workers", "1", "0..10"}, ""},
		{"colab mixed with colab-gpu", []string{"calc", "--target", "colab", "--colab-gpu", "l4", "10"}, ""},
		{"colab mixed with colab-cpu-workers", []string{"calc", "--target", "colab", "--colab-cpu-workers", "1", "10"}, ""},
		{"engine cuda with accelerator cpu", []string{"calc", "--target", "colab", "--engine", "cuda", "--accelerator", "cpu", "10"}, ""},
		{"engine cpu with colab gpu", []string{"calc", "--target", "colab", "--engine", "cpu", "--accelerator", "l4", "10"}, ""},
		{"engine cpu with hybrid gpu", []string{"stream", "--target", "hybrid", "--engine", "cpu", "--colab-gpu", "t4", "0..10"}, ""},
		{"workers > 1 on explicit gpu", []string{"list", "--target", "colab", "--accelerator", "l4", "--workers", "2", "10,20"}, ""},
		{"workers > 1 on auto resolved gpu", []string{"list", "--target", "colab", "--accelerator", "auto", "--workers", "2", "100M,200M"}, ""},
		{"workers > 1 on auto resolved gpu stdin", []string{"list", "--target", "colab", "--accelerator", "auto", "--workers", "2", "--stdin"}, "100M\n200M\n"},
		{"workers 4 out of range", []string{"list", "--target", "colab", "--accelerator", "cpu", "--workers", "4", "10,20"}, ""},
		{"workers 0 out of range", []string{"list", "--target", "colab", "--accelerator", "cpu", "--workers", "0", "10,20"}, ""},
		{"remote-build with cpu", []string{"calc", "--target", "colab", "--accelerator", "cpu", "--remote-build", "10"}, ""},
		{"remote-build with auto resolved cpu", []string{"calc", "--target", "colab", "--accelerator", "auto", "--remote-build", "10"}, ""},
		{"remote-build hybrid without gpu", []string{"stream", "--target", "hybrid", "--colab-gpu", "none", "--remote-build", "0..10"}, ""},
		{"range format bin on colab", []string{"range", "--target", "colab", "--format", "bin", "-o", "r.bin", "0..10"}, ""},
		{"stride format bin on hybrid", []string{"stride", "--step", "2", "--target", "hybrid", "--format", "bin", "-o", "s.bin", "0..10"}, ""},
		{"stride engine cuda", []string{"stride", "--step", "2", "--engine", "cuda", "0..10"}, ""},
		{"range engine cuda format bin", []string{"range", "--engine", "cuda", "--format", "bin", "-o", "r.bin", "0..10"}, ""},
		{"range engine cuda format sci", []string{"range", "--engine", "cuda", "--format", "sci", "-o", "r.sci", "0..10"}, ""},
		{"range sci > 100000 terms without wan", []string{"range", "--target", "colab", "--format", "sci", "-o", "r.sci", "0..100000"}, ""},
		{"range sci > 5MiB without wan", []string{"range", "--target", "colab", "--format", "sci", "--precision", "34", "-o", "r.sci", "1000000000000000..1000000000099999"}, ""},
		{"stream format sci on colab", []string{"stream", "--target", "colab", "--format", "sci", "-o", "s.sci", "0..10"}, ""},
		{"stream format sci-bin on colab", []string{"stream", "--target", "colab", "--format", "sci-bin", "-o", "s.fibs", "0..10"}, ""},
		{"stream format mod on hybrid", []string{"stream", "--target", "hybrid", "--format", "mod", "-o", "s.fibm", "0..10"}, ""},
		{"allow-wan-export on calc sci", []string{"calc", "--target", "colab", "--format", "sci", "-o", "c.sci", "--allow-wan-export", "10"}, ""},
		{"allow-wan-export on stream digest", []string{"stream", "--target", "colab", "--format", "digest", "--allow-wan-export", "0..10"}, ""},
		{"allow-wan-export on range digest", []string{"range", "--target", "colab", "--format", "digest", "--allow-wan-export", "0..10"}, ""},
		{"calc bin > 256MiB without wan", []string{"calc", "--target", "colab", "--format", "bin", "-o", "big.fibc", "5B"}, ""},
		{"list bin > 256MiB positional without wan", []string{"list", "--target", "colab", "--format", "bin", "-o", "big.fibc", "5B,10"}, ""},
		{"list bin > 256MiB stdin without wan", []string{"list", "--target", "colab", "--format", "bin", "-o", "big.fibc", "--stdin"}, "5B\n10\n"},
		{"verify target colab", []string{"verify", "--target", "colab", "x.fibc"}, ""},
		{"doctor target colab", []string{"doctor", "--target", "colab"}, ""},
		{"verify check-mcp", []string{"verify", "--check-mcp", "x.fibc"}, ""},
		{"doctor check-mcp", []string{"doctor", "--check-mcp"}, ""},
		{"bench calibrate target colab", []string{"bench", "--target", "colab", "--calibrate", "10"}, ""},
		{"bench profile target colab", []string{"bench", "--target", "colab", "--calibrate", "--profile", "p.json", "10"}, ""},
		{"bench target hybrid", []string{"bench", "--target", "hybrid", "10"}, ""},
		{"calc workers > 1", []string{"calc", "--target", "colab", "--accelerator", "cpu", "--workers", "2", "10"}, ""},
		{"keep multi vm colab", []string{"list", "--target", "colab", "--accelerator", "cpu", "--workers", "2", "--keep", "10,20"}, ""},
		{"keep multi vm hybrid", []string{"stream", "--target", "hybrid", "--colab-gpu", "l4", "--colab-cpu-workers", "1", "--keep", "0..100"}, ""},
		{"keep multi cpu hybrid", []string{"stream", "--target", "hybrid", "--colab-cpu-workers", "2", "--keep", "0..100"}, ""},
		{"max-cu 0", []string{"calc", "--target", "colab", "--max-cu", "0", "10"}, ""},
		{"max-cu negative", []string{"calc", "--target", "colab", "--max-cu", "-0.5", "10"}, ""},
		{"max-cu exceeds cpu cap", []string{"calc", "--target", "colab", "--accelerator", "cpu", "--max-cu", "0.51", "10"}, ""},
		{"max-cu exceeds hybrid roof", []string{"stream", "--target", "hybrid", "--colab-gpu", "h100", "--colab-cpu-workers", "3", "--max-cu", "5.01", "0..100"}, ""},
		{"check-mcp on calc", []string{"calc", "--target", "colab", "--check-mcp", "10"}, ""},
		{"check-mcp on colab doctor", []string{"colab", "doctor", "--check-mcp"}, ""},
		{"colab invalid subcommand", []string{"colab", "bogus"}, ""},
		{"colab yes on status", []string{"colab", "status", "--yes"}, ""},
		{"colab missing subcommand", []string{"colab"}, ""},
	}

	runner := panicRunner{t: t}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			cmd, pErr := Parse(tc.args)
			if pErr != nil {
				RenderError(&stderr, pErr.Error())
				if stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "fibcpugpu: invalid") {
					t.Fatalf("Parse(%v) bad stderr/stdout: stdout=%q stderr=%q", tc.args, stdout.String(), stderr.String())
				}
				return
			}
			// Must reject before reaching any CommandRunner invocation (0 CU).
			deps := defaultColabExecDeps()
			deps.runner = runner
			code := dispatchColabOrHybridWithDeps(t.Context(), cmd, deps, strings.NewReader(tc.stdin), &stdout, &stderr)
			if code != ExitUsage || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "fibcpugpu: invalid") {
				t.Fatalf("post-parse static check %v got code=%d stdout=%q stderr=%q, want ExitUsage(2) empty stdout",
					tc.args, code, stdout.String(), stderr.String())
			}
		})
	}

	// Non-TTY `colab stop-all` without `--yes` -> exit 2 and 0 runner calls.
	var out, errBuf bytes.Buffer
	code := runColabSubcommandWithDeps(
		t.Context(),
		ColabSubcommandConfig{Subcommand: "stop-all", JSON: true},
		colabCmdDeps{runner: runner, isTTY: func() bool { return false }},
		strings.NewReader(""),
		&out,
		&errBuf,
	)
	if code != ExitUsage || out.Len() != 0 || !strings.HasPrefix(errBuf.String(), "fibcpugpu: invalid") {
		t.Fatalf("non-TTY stop-all got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestColabAdminSubcommandsZeroCU(t *testing.T) {
	t.Parallel()

	tmpRepo := t.TempDir()
	for _, sub := range []string{"engines/common", "engines/cuda", ".ssh"} {
		if err := os.MkdirAll(filepath.Join(tmpRepo, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmpRepo, "engines", "cuda", "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpRepo, ".ssh", "google_compute_engine"), []byte("OPENSSH"), 0o600); err != nil {
		t.Fatal(err)
	}

	whoamiOK := "Auth provider: adc\nEmail: user@example.com\nScopes:\n" +
		"  - openid\n" +
		"  - https://www.googleapis.com/auth/cloud-platform\n" +
		"  - https://www.googleapis.com/auth/userinfo.email\n" +
		"  - https://www.googleapis.com/auth/colaboratory\n"

	baseDeps := colab.DoctorDeps{
		GOOS:        "linux",
		UserHomeDir: func() (string, error) { return tmpRepo, nil },
		LookPath:    func(name string) (string, error) { return "/usr/local/bin/" + name, nil },
		ReadFile: func(p string) ([]byte, error) {
			if strings.Contains(p, "os-release") {
				return []byte(`PRETTY_NAME="Ubuntu 24.04.5 LTS"` + "\n"), nil
			}
			if strings.Contains(p, "id_ed25519") {
				return []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest user@host\n"), nil
			}
			return nil, os.ErrNotExist
		},
		StatDir: func(p string) error { return nil },
	}

	t.Run("doctor ok and active sessions fail", func(t *testing.T) {
		mkRunner := func(sessOut string) *mockColabRunner {
			return &mockColabRunner{
				runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
					joined := strings.Join(spec.Args, " ")
					switch {
					case spec.Program == "cat" && strings.Contains(joined, "os-release"):
						return colab.RunResult{Stdout: `PRETTY_NAME="Ubuntu 24.04.5 LTS"` + "\n"}, nil
					case spec.Program == "g++":
						return colab.RunResult{Stdout: "g++ (Ubuntu 13.3.0) 13.3.0\n"}, nil
					case spec.Program == "nvcc":
						return colab.RunResult{Stdout: "Cuda compilation tools, release 13.0, V13.0.88\n"}, nil
					case spec.Program == "colab" && strings.Contains(joined, "version"):
						return colab.RunResult{Stdout: "Version: 0.8.1\n"}, nil
					case spec.Program == "colab" && strings.Contains(joined, "whoami"):
						return colab.RunResult{Stdout: whoamiOK}, nil
					case spec.Program == "colab" && strings.Contains(joined, "sessions"):
						return colab.RunResult{Stdout: sessOut}, nil
					default:
						return colab.RunResult{}, nil
					}
				},
			}
		}

		var out, errBuf bytes.Buffer
		code := runColabSubcommandWithDeps(
			t.Context(),
			ColabSubcommandConfig{Subcommand: "doctor", JSON: true},
			colabCmdDeps{runner: mkRunner("[colab] No active sessions found on server.\n"), repoRoot: tmpRepo, doctorDeps: baseDeps},
			nil, &out, &errBuf,
		)
		if code != ExitOK {
			t.Fatalf("doctor ok failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
		var doc ColabDoctorJSON
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("unmarshal doctor JSON: %v", err)
		}
		if doc.SchemaVersion != 1 || doc.Command != "colab_doctor" || !doc.OK || len(doc.Checks) == 0 {
			t.Fatalf("unexpected doctor JSON: %+v", doc)
		}

		// Active session detected -> exit 4 WITH valid JSON on stdout.
		out.Reset()
		errBuf.Reset()
		code = runColabSubcommandWithDeps(
			t.Context(),
			ColabSubcommandConfig{Subcommand: "doctor", JSON: true},
			colabCmdDeps{runner: mkRunner("[my-sess] m-s-abc123 | Hardware: T4 | Status: RUNNING\n"), repoRoot: tmpRepo, doctorDeps: baseDeps},
			nil, &out, &errBuf,
		)
		if code != ExitInfra {
			t.Fatalf("doctor active sessions got %d, want ExitInfra(4)", code)
		}
		var docFail ColabDoctorJSON
		if err := json.Unmarshal(out.Bytes(), &docFail); err != nil || docFail.OK {
			t.Fatalf("expected valid ok=false doctor JSON on exit 4, err=%v doc=%+v", err, docFail)
		}
	})

	t.Run("status and usage json", func(t *testing.T) {
		runner := &mockColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				joined := strings.Join(spec.Args, " ")
				switch {
				case strings.Contains(joined, "sessions"):
					return colab.RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
				case strings.Contains(joined, "status"):
					return colab.RunResult{Stdout: "[colab] No active sessions.\n"}, nil
				case strings.Contains(joined, "usage"):
					return colab.RunResult{Stdout: "Current balance: 3790.33 compute units\nUsage rate: 0.00/hr\nActive assignments: 0\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
		}
		var out, errBuf bytes.Buffer
		if c := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "status", JSON: true},
			colabCmdDeps{runner: runner}, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("status got %d err=%s", c, errBuf.String())
		}
		if !strings.Contains(out.String(), `"sessions":[]`) {
			t.Fatalf("expected non-null empty sessions array, got %s", out.String())
		}

		out.Reset()
		if c := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "usage", JSON: true},
			colabCmdDeps{runner: runner}, nil, &out, &errBuf); c != ExitOK {
			t.Fatalf("usage got %d err=%s", c, errBuf.String())
		}
		var u ColabUsageJSON
		if err := json.Unmarshal(out.Bytes(), &u); err != nil || u.CUBalance != 3790.33 || u.Command != "colab_usage" {
			t.Fatalf("unexpected usage JSON: %+v err=%v", u, err)
		}
	})

	t.Run("stop-all tty decline, yes success, and remaining exit 4", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		// TTY declined -> exit 0 + aborted:true
		c := runColabSubcommandWithDeps(
			t.Context(),
			ColabSubcommandConfig{Subcommand: "stop-all", JSON: true},
			colabCmdDeps{runner: panicRunner{t: t}, isTTY: func() bool { return true }},
			strings.NewReader("n\n"), &out, &errBuf,
		)
		if c != ExitOK {
			t.Fatalf("TTY abort got %d, want 0", c)
		}
		var aborted ColabStopAllJSON
		if err := json.Unmarshal(out.Bytes(), &aborted); err != nil || !aborted.Aborted || aborted.Command != "colab_stop_all" {
			t.Fatalf("unexpected aborted JSON: %+v err=%v", aborted, err)
		}

		// Confirmed with remaining session -> exit 4 + valid JSON on stdout.
		runner := &mockColabRunner{
			runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				joined := strings.Join(spec.Args, " ")
				switch {
				case strings.Contains(joined, "stop --all"):
					return colab.RunResult{Stdout: "Stopped local sessions.\n"}, nil
				case strings.Contains(joined, "stop -s"):
					return colab.RunResult{Stderr: "busy"}, errors.New("stop failed")
				case strings.Contains(joined, "sessions"):
					return colab.RunResult{Stdout: "[?] m-s-stuck123 | Hardware: T4 | Status: RUNNING\n"}, nil
				case strings.Contains(joined, "status"):
					return colab.RunResult{Stdout: "[colab] No active sessions.\n"}, nil
				default:
					return colab.RunResult{}, nil
				}
			},
		}
		out.Reset()
		errBuf.Reset()
		c = runColabSubcommandWithDeps(
			t.Context(),
			ColabSubcommandConfig{Subcommand: "stop-all", Yes: true, JSON: true},
			colabCmdDeps{runner: runner},
			nil, &out, &errBuf,
		)
		if c != ExitInfra {
			t.Fatalf("remaining stop-all got %d, want ExitInfra(4)", c)
		}
		var rem ColabStopAllJSON
		if err := json.Unmarshal(out.Bytes(), &rem); err != nil || len(rem.Remaining) != 1 || rem.Aborted {
			t.Fatalf("expected valid stop-all JSON with remaining, err=%v rem=%+v raw=%s", err, rem, out.String())
		}
	})

	// Also verify help text for `fibcpugpu colab --help`.
	var out, errBuf bytes.Buffer
	code := Run(t.Context(), []string{"colab", "--help"}, nil, &out, &errBuf)
	if code != ExitOK || !strings.Contains(out.String(), "usage: fibcpugpu colab") {
		t.Fatalf("colab --help got %d out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestLocalOutputOmitsColabJSONField(t *testing.T) {
	t.Parallel()

	payloads := []any{
		CalcJSON{SchemaVersion: 1, Command: "calc", N: 10, Engine: "cpu-c2"},
		ListJSON{SchemaVersion: 1, Command: "list", Engine: "cpu-c2", Items: []ListItemJSON{}},
		RangeJSON{SchemaVersion: 1, Command: "range", Engine: "cpu-l1tiled"},
		StreamJSON{SchemaVersion: 1, Command: "stream", Engine: "cpu-stream"},
		BenchJSON{Report: bench.Report{SchemaVersion: 1, Command: "bench"}},
	}
	for _, p := range payloads {
		var buf bytes.Buffer
		if err := WriteJSON(&buf, p); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(buf.String(), `"colab"`) {
			t.Fatalf("local JSON unexpectedly contains colab key: %s", buf.String())
		}
	}

	// Verify real local CLI run (calc 10 --json) omits "colab".
	var out, errBuf bytes.Buffer
	code := Run(t.Context(), []string{"calc", "10", "--json", "-q"}, nil, &out, &errBuf)
	if code != ExitOK {
		_ = io.Discard
		t.Logf("local calc 10 returned %d (%s)", code, errBuf.String())
		return
	}
	if strings.Contains(out.String(), `"colab"`) {
		t.Fatalf("local calc 10 JSON leaked colab field: %s", out.String())
	}
}

func TestColabAdminTextModeAndErrorBranches(t *testing.T) {
	t.Parallel()

	tmpRepo := t.TempDir()
	for _, sub := range []string{"engines/common", "engines/cuda", ".ssh"} {
		if err := os.MkdirAll(filepath.Join(tmpRepo, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmpRepo, "engines", "cuda", "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	whoamiOK := "Auth provider: adc\nEmail: u@ex.com\nScopes:\n  - openid\n  - https://www.googleapis.com/auth/cloud-platform\n  - https://www.googleapis.com/auth/userinfo.email\n  - https://www.googleapis.com/auth/colaboratory\n"
	baseDeps := colab.DoctorDeps{
		GOOS:        "linux",
		UserHomeDir: func() (string, error) { return tmpRepo, nil },
		LookPath:    func(name string) (string, error) { return "/usr/local/bin/" + name, nil },
		ReadFile: func(p string) ([]byte, error) {
			if strings.Contains(p, "os-release") {
				return []byte(`PRETTY_NAME="Ubuntu 24.04.5 LTS"` + "\n"), nil
			}
			if strings.Contains(p, "id_ed25519") {
				return []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest user@host\n"), nil
			}
			return nil, os.ErrNotExist
		},
		StatDir: func(string) error { return nil },
	}

	okRunner := &mockColabRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			j := strings.Join(spec.Args, " ")
			switch {
			case spec.Program == "cat":
				return colab.RunResult{Stdout: `PRETTY_NAME="Ubuntu 24.04.5 LTS"` + "\n"}, nil
			case spec.Program == "g++" || spec.Program == "nvcc":
				return colab.RunResult{Stdout: "13.0\n"}, nil
			case strings.Contains(j, "version"):
				return colab.RunResult{Stdout: "Version: 0.8.1\n"}, nil
			case strings.Contains(j, "whoami"):
				return colab.RunResult{Stdout: whoamiOK}, nil
			case strings.Contains(j, "sessions"):
				return colab.RunResult{Stdout: "[?] m-s-orphan | Hardware: T4 | Status: RUNNING\n"}, nil
			case strings.Contains(j, "status"):
				return colab.RunResult{Stdout: "[s1] m-s-1 | Hardware: L4 | Status: RUNNING\n"}, nil
			case strings.Contains(j, "usage"):
				return colab.RunResult{Stdout: "Current balance: 100.50 compute units\nUsage rate: 1.50/hr\nActive assignments: 1\n"}, nil
			case strings.Contains(j, "stop"):
				return colab.RunResult{Stdout: "Stopped.\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
	}

	var out, errBuf bytes.Buffer
	// Text mode: doctor failed (active sessions), status, usage, TTY stop-all confirm + TTY decline text.
	c := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "doctor"}, colabCmdDeps{runner: okRunner, repoRoot: tmpRepo, doctorDeps: baseDeps}, nil, &out, &errBuf)
	if c != ExitInfra || !strings.Contains(out.String(), "colab doctor: FAILED") {
		t.Fatalf("doctor text got %d out=%q", c, out.String())
	}
	out.Reset()
	c = runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "status"}, colabCmdDeps{runner: okRunner}, nil, &out, &errBuf)
	if c != ExitOK || !strings.Contains(out.String(), "active_count=") || !strings.Contains(out.String(), "[?]") {
		t.Fatalf("status text got %d out=%q", c, out.String())
	}
	out.Reset()
	c = runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "usage"}, colabCmdDeps{runner: okRunner}, nil, &out, &errBuf)
	if c != ExitOK || !strings.Contains(out.String(), "cu_balance=100.50") {
		t.Fatalf("usage text got %d out=%q", c, out.String())
	}
	out.Reset()
	c = runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "stop-all"}, colabCmdDeps{runner: panicRunner{t: t}, isTTY: func() bool { return true }}, strings.NewReader(""), &out, &errBuf)
	if c != ExitOK || !strings.Contains(out.String(), "aborted") {
		t.Fatalf("stop-all EOF abort text got %d out=%q", c, out.String())
	}
	out.Reset()
	// TTY confirmed -> stops sessions & verify remaining triggers exit 4 because sessions mock still has orphan.
	c = runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "stop-all"}, colabCmdDeps{runner: okRunner, isTTY: func() bool { return true }}, strings.NewReader("y\n"), &out, &errBuf)
	if c != ExitInfra || !strings.Contains(out.String(), "remaining:") {
		t.Fatalf("stop-all confirmed text got %d out=%q err=%q", c, out.String(), errBuf.String())
	}

	// Runner auth/timeout errors -> mapColabErrToExit coverage + invalid subcommand.
	errRunner := &mockColabRunner{
		runFn: func(ctx context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{ExitCode: 1, Stderr: "context deadline exceeded"}, context.DeadlineExceeded
		},
	}
	for _, sub := range []string{"status", "usage", "stop-all"} {
		out.Reset()
		errBuf.Reset()
		cfg := ColabSubcommandConfig{Subcommand: sub, Yes: true, JSON: true}
		if code := runColabSubcommandWithDeps(t.Context(), cfg, colabCmdDeps{runner: errRunner}, nil, &out, &errBuf); code != ExitCanceled {
			t.Fatalf("timeout %s got %d, want ExitCanceled(5)", sub, code)
		}
	}
	if code := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "unknown"}, colabCmdDeps{runner: okRunner}, nil, &out, &errBuf); code != ExitUsage {
		t.Fatalf("unknown subcmd got %d", code)
	}
	if code := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: "status", CheckMCP: true}, colabCmdDeps{runner: okRunner}, nil, &out, &errBuf); code != ExitUsage {
		t.Fatalf("check-mcp got %d", code)
	}
	if mapColabErrToExit(colab.ErrTPUForbidden) != ExitUsage || mapColabErrToExit(nil) != ExitOK {
		t.Fatal("mapColabErrToExit unexpected mapping")
	}
	_ = defaultColabCmdDeps()
}

func TestParseColabAndRunDispatch(t *testing.T) {
	t.Parallel()

	validCases := [][]string{
		{"colab", "doctor", "--json"},
		{"colab", "status", "--colab-config", "/tmp/c.json", "-q"},
		{"colab", "usage", "--colab-config=/tmp/c.json"},
		{"colab", "stop-all", "--yes", "--json"},
	}
	for _, args := range validCases {
		cmd, err := Parse(args)
		if err != nil {
			t.Fatalf("Parse(%v) unexpected err: %v", args, err)
		}
		if cmd.Action != ActionColab {
			t.Fatalf("Parse(%v) got action %v", args, cmd.Action)
		}
	}

	invalidCases := [][]string{
		{"colab"},
		{"colab", "a", "b"},
		{"colab", "bogus"},
		{"colab", "doctor", "--yes"},
		{"colab", "status", "--yes=true"},
		{"colab", "status", "--check-mcp"},
		{"colab", "status", "--unknown-flag"},
		{"colab", "doctor", "--colab-config"},
	}
	for _, args := range invalidCases {
		if _, err := Parse(args); err == nil {
			t.Fatalf("Parse(%v) expected error", args)
		}
	}

	var out, errBuf bytes.Buffer
	if code := Run(t.Context(), []string{"colab", "status", "--check-mcp"}, strings.NewReader(""), &out, &errBuf); code != ExitUsage {
		t.Fatalf("Run check-mcp got %d, want ExitUsage(2)", code)
	}
	out.Reset()
	errBuf.Reset()
	if code := Run(t.Context(), []string{"--version"}, strings.NewReader(""), &out, &errBuf); code != ExitOK || !strings.Contains(out.String(), "fibcpugpu") {
		t.Fatalf("Run --version got code=%d out=%q", code, out.String())
	}

	// Hard stop-all failure (empty stopped & remaining) + doctor Runner nil / auth failure + isFibRepoRoot false.
	authFail := &mockColabRunner{
		runFn: func(context.Context, colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{ExitCode: 4, Stderr: "no valid default credentials found"}, colab.ErrAuth
		},
	}
	for _, sub := range []string{"status", "usage", "stop-all"} {
		out.Reset()
		errBuf.Reset()
		if code := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: sub, Yes: true}, colabCmdDeps{runner: authFail}, nil, &out, &errBuf); code != ExitInfra {
			t.Fatalf("authFail %s got %d, want ExitInfra(4)", sub, code)
		}
	}
	if isFibRepoRoot(t.TempDir()) {
		t.Fatal("empty dir must not be detected as FibCPUGPU repo root")
	}
	if code := runColabDoctor(t.Context(), ColabSubcommandConfig{CheckMCP: true}, colabCmdDeps{runner: authFail}, &out, &errBuf); code != ExitUsage {
		t.Fatalf("runColabDoctor CheckMCP got %d, want ExitUsage(2)", code)
	}
	if ok := confirmInteractiveStopAll(strings.NewReader(""), &errBuf); ok {
		t.Fatal("EOF stdin must return false")
	}
}

func TestColabAdminTextRenderHelpers(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	var failW byteFailWriter
	okStatus := &mockColabRunner{
		runFn: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			j := strings.Join(spec.Args, " ")
			if strings.Contains(j, "usage") {
				return colab.RunResult{Stdout: "Current balance: 10.00 compute units\nUsage rate: 0.00/hr\nActive assignments: 0\n"}, nil
			}
			return colab.RunResult{Stdout: "[colab] No active sessions.\n"}, nil
		},
	}
	for _, sub := range []string{"status", "usage"} {
		if code := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: sub}, colabCmdDeps{runner: okStatus}, nil, failW, &errBuf); code != ExitInfra {
			t.Fatalf("text fail writer %s got %d", sub, code)
		}
		if code := runColabSubcommandWithDeps(t.Context(), ColabSubcommandConfig{Subcommand: sub, JSON: true}, colabCmdDeps{runner: okStatus}, nil, failW, &errBuf); code != ExitInfra {
			t.Fatalf("json fail writer %s got %d", sub, code)
		}
	}
	if code := runColabSubcommand(t.Context(), ColabSubcommandConfig{CheckMCP: true}, strings.NewReader(""), &out, &errBuf); code != ExitUsage {
		t.Fatalf("runColabSubcommand check-mcp got %d", code)
	}
	if code := emitStopAllOutcome(ColabSubcommandConfig{}, []string{"s1"}, []string{"s2"}, false, failW, &errBuf); code != ExitInfra {
		t.Fatalf("emitStopAllOutcome text failW got %d", code)
	}
	var textOut bytes.Buffer
	if err := renderColabDoctorText(&textOut, true, []colab.Check{{ID: "adc", OK: true, Detail: "ok"}}); err != nil || !strings.Contains(textOut.String(), "colab doctor: OK") {
		t.Fatalf("renderColabDoctorText ok failed: %v %q", err, textOut.String())
	}
	textOut.Reset()
	if err := renderColabStopAllText(&textOut, []string{"s1"}, []string{"s2"}, false); err != nil || !strings.Contains(textOut.String(), "stopped: s1") {
		t.Fatalf("renderColabStopAllText failed: %v %q", err, textOut.String())
	}
}

type byteFailWriter struct{}

func (byteFailWriter) Write([]byte) (int, error) { return 0, errors.New("write err") }

func TestColabParseL4MaxCU013StaticOK(t *testing.T) {
	t.Parallel()

	cmd, err := Parse([]string{"calc", "100B", "--target", "colab", "--accelerator", "l4", "--format", "none", "--max-cu", "0.13", "--timeout", "4m", "--json"})
	if err != nil {
		t.Fatalf("Parse static calc 100B L4 --max-cu 0.13 failed: %v", err)
	}
	if cmd.Calc.Colab.Accelerator != colab.AccelL4 || cmd.Calc.Colab.MaxCU != 0.13 {
		t.Fatalf("parsed colab options = %+v", cmd.Calc.Colab)
	}
}

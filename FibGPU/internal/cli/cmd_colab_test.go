package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
)

type stubRunner struct {
	calls   atomic.Int32
	handler func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error)
}

func (s *stubRunner) Run(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	s.calls.Add(1)
	if s.handler != nil {
		return s.handler(ctx, spec)
	}
	return colab.RunResult{}, nil
}

func (s *stubRunner) StartStream(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
	s.calls.Add(1)
	return nil, errors.New("unexpected StartStream call")
}

func TestColabStopAllNonTTYRequiresYesAndZeroRunnerCalls(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{}
	deps := colabDeps{
		newClient: func(cfgPath string) *colab.Client {
			return colab.NewClient(runner, cfgPath)
		},
	}

	var out, errBuf bytes.Buffer
	code := colabWithDeps(t.Context(), ColabConfig{
		Action: ColabActionStopAll,
	}, IO{Out: &out, Err: &errBuf, IsTTY: false}, deps)
	if code != ExitUsage {
		t.Fatalf("stop-all non-TTY without --yes code = %d, want %d", code, ExitUsage)
	}
	if out.Len() != 0 {
		t.Fatalf("expected strictly empty stdout on ExitUsage, got %q", out.String())
	}
	if !strings.HasPrefix(errBuf.String(), "fibgpu: ") {
		t.Fatalf("expected fibgpu: error line on stderr, got %q", errBuf.String())
	}
	if runner.calls.Load() != 0 {
		t.Fatalf("runner calls = %d, want 0", runner.calls.Load())
	}
}

func TestColabStopAllTTYRefusalAndEOF(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		input string
	}{
		{name: "refusal_n", input: "n\n"},
		{name: "refusal_empty_newline", input: "\n"},
		{name: "eof", input: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runner := &stubRunner{}
			deps := colabDeps{
				newClient: func(cfgPath string) *colab.Client {
					return colab.NewClient(runner, cfgPath)
				},
			}
			var out, errBuf bytes.Buffer
			code := colabWithDeps(t.Context(), ColabConfig{
				Action: ColabActionStopAll,
				JSON:   true,
			}, IO{
				In:    strings.NewReader(tc.input),
				Out:   &out,
				Err:   &errBuf,
				IsTTY: true,
			}, deps)
			if code != ExitOK {
				t.Fatalf("%s code = %d, want 0 (stderr=%q)", tc.name, code, errBuf.String())
			}
			if runner.calls.Load() != 0 {
				t.Fatalf("%s invoked runner %d times, want 0", tc.name, runner.calls.Load())
			}
			var decoded ColabStopAllResult
			if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
				t.Fatalf("%s invalid JSON %q: %v", tc.name, out.String(), err)
			}
			if decoded.SchemaVersion != 1 || decoded.Action != ColabActionStopAll || len(decoded.Stopped) != 0 || len(decoded.Remaining) != 0 {
				t.Fatalf("%s unexpected JSON payload: %+v", tc.name, decoded)
			}
		})
	}
}

func TestColabStopAllConfirmedAndRemainingCode4(t *testing.T) {
	t.Parallel()

	t.Run("confirmed_tty_purges_orphans", func(t *testing.T) {
		t.Parallel()
		calls := 0
		runner := &stubRunner{
			handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if spec.Args[0] != "--auth=adc" || spec.Args[1] != "--config" || spec.Args[2] != "/tmp/agent.json" {
					t.Fatalf("missing --auth=adc --config /tmp/agent.json before subcommand: %v", spec.Args)
				}
				switch spec.Args[3] {
				case "sessions":
					calls++
					switch calls {
					case 1:
						return colab.RunResult{Stdout: "[s1] m-s-1 | Hardware: CPU | Shape: Standard | Variant: DEFAULT\n[?] m-s-orp | Hardware: T4 | Shape: Standard | Variant: GPU\n"}, nil
					case 2:
						return colab.RunResult{Stdout: "[?] m-s-orp | Hardware: T4 | Shape: Standard | Variant: GPU\n"}, nil
					default:
						return colab.RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
					}
				case "stop":
					return colab.RunResult{Stdout: "[colab] Stopped.\n"}, nil
				}
				return colab.RunResult{}, nil
			},
		}
		deps := colabDeps{
			newClient: func(cfgPath string) *colab.Client {
				return colab.NewClient(runner, cfgPath)
			},
		}
		var out, errBuf bytes.Buffer
		code := colabWithDeps(t.Context(), ColabConfig{
			Action:      ColabActionStopAll,
			ColabConfig: "/tmp/agent.json",
			JSON:        true,
			Quiet:       true,
		}, IO{
			In:    strings.NewReader("y\n"),
			Out:   &out,
			Err:   &errBuf,
			IsTTY: true,
		}, deps)
		if code != ExitOK {
			t.Fatalf("code = %d, want 0 (stderr=%q)", code, errBuf.String())
		}
		var decoded ColabStopAllResult
		if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if !slices.Contains(decoded.Stopped, "s1") || !slices.Contains(decoded.Stopped, "m-s-orp") || len(decoded.Remaining) != 0 {
			t.Fatalf("unexpected stop-all result: %+v", decoded)
		}
	})

	t.Run("remaining_nonempty_exits_4_with_structured_stdout", func(t *testing.T) {
		t.Parallel()
		runner := &stubRunner{
			handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if spec.Args[1] == "sessions" {
					return colab.RunResult{Stdout: "[?] m-s-stuck | Hardware: T4 | Shape: Standard | Variant: GPU\n"}, nil
				}
				if slices.Contains(spec.Args, "m-s-stuck") {
					return colab.RunResult{ExitCode: 1, Stderr: "Bad gateway (HTTP 502)"}, errors.New("exit 1")
				}
				return colab.RunResult{}, nil
			},
		}
		deps := colabDeps{
			newClient: func(cfgPath string) *colab.Client {
				return colab.NewClient(runner, cfgPath)
			},
		}
		var out, errBuf bytes.Buffer
		code := colabWithDeps(t.Context(), ColabConfig{
			Action: ColabActionStopAll,
			Yes:    true,
			Quiet:  true,
		}, IO{Out: &out, Err: &errBuf}, deps)
		if code != ExitInfra {
			t.Fatalf("code = %d, want %d", code, ExitInfra)
		}
		if !strings.Contains(out.String(), "remaining=m-s-stuck\n") {
			t.Fatalf("expected structured remaining output on stdout, got %q", out.String())
		}
		if !strings.HasPrefix(errBuf.String(), "fibgpu: ") {
			t.Fatalf("expected fibgpu: error on stderr, got %q", errBuf.String())
		}
	})
}

func TestColabStatusAndUsageHumanJSONAndErrors(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch spec.Args[1] {
			case "sessions":
				return colab.RunResult{Stdout: "[s1] m-s-1 | Hardware: A100 | Shape: High-RAM | Variant: GPU\n[?] m-s-2 | Hardware: CPU | Shape: Standard | Variant: DEFAULT\n"}, nil
			case "status":
				return colab.RunResult{Stdout: "[s1] m-s-1 | Hardware: A100 | Shape: High-RAM | Variant: GPU | Status: IDLE\n"}, nil
			case "usage":
				return colab.RunResult{Stdout: "Current balance: 185.50 compute units\nUsage rate: 7.52/hr\nActive assignments: 2\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
	}
	deps := colabDeps{
		newClient: func(cfgPath string) *colab.Client {
			return colab.NewClient(runner, cfgPath)
		},
	}

	var out, errBuf bytes.Buffer
	if code := colabWithDeps(t.Context(), ColabConfig{Action: ColabActionStatus, JSON: true, Quiet: true}, IO{Out: &out, Err: &errBuf}, deps); code != ExitOK {
		t.Fatalf("status JSON code = %d (err=%q)", code, errBuf.String())
	}
	var statusRes ColabStatusResult
	if err := json.Unmarshal(out.Bytes(), &statusRes); err != nil {
		t.Fatalf("status invalid JSON: %v", err)
	}
	if statusRes.SchemaVersion != 1 || len(statusRes.Sessions) != 2 || !statusRes.Sessions[1].Orphan || statusRes.Sessions[1].Name != "m-s-2" {
		t.Fatalf("unexpected status JSON: %+v", statusRes)
	}

	out.Reset()
	errBuf.Reset()
	if code := colabWithDeps(t.Context(), ColabConfig{Action: ColabActionUsage, Quiet: true}, IO{Out: &out, Err: &errBuf}, deps); code != ExitOK {
		t.Fatalf("usage human code = %d (err=%q)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "cu_balance=185.5\n") || !strings.Contains(out.String(), "active_assignments=2\n") {
		t.Fatalf("unexpected human usage output: %q", out.String())
	}

	// Timeout error maps to ExitTimeoutOrCanceled (5) with empty stdout.
	toRunner := &stubRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{}, context.DeadlineExceeded
		},
	}
	out.Reset()
	errBuf.Reset()
	code := colabWithDeps(t.Context(), ColabConfig{Action: ColabActionUsage, Quiet: true}, IO{Out: &out, Err: &errBuf}, colabDeps{
		newClient: func(cfgPath string) *colab.Client { return colab.NewClient(toRunner, cfgPath) },
	})
	if code != ExitTimeoutOrCanceled || out.Len() != 0 || !strings.HasPrefix(errBuf.String(), "fibgpu: ") {
		t.Fatalf("timeout usage = (%d, %q, %q)", code, out.String(), errBuf.String())
	}
}

func TestColabDoctorOutputFailureAndNoSecretLeak(t *testing.T) {
	t.Parallel()

	const secret = "SUPER_SECRET_DO_NOT_LEAK"
	tmpHome := t.TempDir()
	cfgDir := filepath.Join(tmpHome, ".gemini", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir cfg: %v", err)
	}
	mcpBody := `{"mcpServers":{"vault":{"command":"node","env":{"API_KEY":"` + secret + `"}},"colab-mcp":{"command":"uvx","args":["git+https://github.com/googlecolab/colab-mcp"]}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "mcp_config.json"), []byte(mcpBody), 0o600); err != nil {
		t.Fatalf("write mcp_config: %v", err)
	}

	runner := &stubRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if spec.Program == "bash" {
				cmd := strings.Join(spec.Args, " ")
				switch {
				case strings.Contains(cmd, "/etc/os-release"):
					return colab.RunResult{Stdout: "PRETTY_NAME=\"Ubuntu 24.04.4 LTS\"\n"}, nil
				case strings.Contains(cmd, "id_ed25519.pub"):
					return colab.RunResult{Stdout: "id_ed25519.pub:ssh-ed25519 AAAAtest\n"}, nil
				case strings.Contains(cmd, "gcc --version"):
					return colab.RunResult{Stdout: "gcc 13.3.0\nnvcc=absent\n"}, nil
				}
			}
			sub := spec.Args[0]
			if sub == "--auth=adc" {
				sub = spec.Args[1]
			}
			switch sub {
			case "version":
				return colab.RunResult{Stdout: "Version: 0.8.1\n"}, nil
			case "whoami":
				return colab.RunResult{Stdout: "Auth provider: adc\nEmail: u@example.com\nScopes:\n  - openid\n  - https://www.googleapis.com/auth/cloud-platform\n  - https://www.googleapis.com/auth/userinfo.email\n  - https://www.googleapis.com/auth/colaboratory\n"}, nil
			case "sessions":
				return colab.RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
			case "usage":
				return colab.RunResult{Stdout: "Current balance: 100.00 compute units\nUsage rate: 0.00/hr\nActive assignments: 0\n"}, nil
			}
			return colab.RunResult{}, nil
		},
	}

	passDeps := colabDeps{
		runDoctor: func(ctx context.Context, colabConfig string, checkMCP bool) colab.DoctorReport {
			return colab.RunDoctor(ctx, colab.DoctorOptions{
				ColabConfig: colabConfig,
				CheckMCP:    checkMCP,
				Runner:      runner,
				Deps: colab.DoctorDeps{
					GOOS:        "windows",
					UserHomeDir: func() (string, error) { return tmpHome, nil },
					LookPath:    func(name string) (string, error) { return `C:\bin\` + name, nil },
				},
			})
		},
	}

	var out, errBuf bytes.Buffer
	code := colabWithDeps(t.Context(), ColabConfig{
		Action:   ColabActionDoctor,
		CheckMCP: true,
		JSON:     true,
		Quiet:    true,
	}, IO{Out: &out, Err: &errBuf}, passDeps)
	if code != ExitOK || errBuf.Len() != 0 {
		t.Fatalf("doctor pass = (%d, %q, %q)", code, out.String(), errBuf.String())
	}
	var docRes ColabDoctorResult
	if err := json.Unmarshal(out.Bytes(), &docRes); err != nil {
		t.Fatalf("doctor JSON invalid: %v", err)
	}
	if docRes.SchemaVersion != 1 || len(docRes.Checks) != 7 || docRes.Checks[6].ID != "colab-mcp" || !docRes.Checks[6].OK {
		t.Fatalf("unexpected doctor JSON: %+v", docRes)
	}
	if strings.Contains(out.String(), secret) || strings.Contains(errBuf.String(), secret) || strings.Contains(out.String(), "API_KEY") {
		t.Fatalf("secret leaked in doctor output")
	}

	// Failing doctor check still outputs structured checks on stdout AND exits 4 with fibgpu: on stderr.
	failDeps := colabDeps{
		runDoctor: func(_ context.Context, _ string, _ bool) colab.DoctorReport {
			return colab.DoctorReport{
				Checks: []colab.Check{
					{ID: "wsl", OK: true, Detail: "Ubuntu 24.04.4 LTS"},
					{ID: "adc_scopes", OK: false, Detail: "missing ADC"},
				},
			}
		},
	}
	out.Reset()
	errBuf.Reset()
	failCode := colabWithDeps(t.Context(), ColabConfig{
		Action: ColabActionDoctor,
		Quiet:  true,
	}, IO{Out: &out, Err: &errBuf}, failDeps)
	if failCode != ExitInfra {
		t.Fatalf("doctor fail code = %d, want %d", failCode, ExitInfra)
	}
	if !strings.Contains(out.String(), "check=wsl ok=true detail=Ubuntu 24.04.4 LTS\ncheck=adc_scopes ok=false detail=missing ADC\n") {
		t.Fatalf("doctor fail human stdout = %q", out.String())
	}
	if !strings.HasPrefix(errBuf.String(), "fibgpu: ") {
		t.Fatalf("doctor fail stderr = %q", errBuf.String())
	}
}

func TestColabErrorWriterAndProgressBranches(t *testing.T) {
	t.Parallel()

	errRunner := &stubRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{ExitCode: 1, Stderr: "HTTP 503 service unavailable"}, errors.New("exit 1")
		},
	}
	okRunner := &stubRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch spec.Args[1] {
			case "sessions":
				return colab.RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
			case "status":
				return colab.RunResult{Stdout: "[colab] No active sessions.\n"}, nil
			case "usage":
				return colab.RunResult{Stdout: "Current balance: 10.00 compute units\nUsage rate: 0.00/hr\nActive assignments: 0\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
	}

	errDeps := colabDeps{newClient: func(cfg string) *colab.Client { return colab.NewClient(errRunner, cfg) }}
	okDeps := colabDeps{
		newClient: func(cfg string) *colab.Client { return colab.NewClient(okRunner, cfg) },
		runDoctor: func(ctx context.Context, _ string, _ bool) colab.DoctorReport {
			if ctx != nil && ctx.Err() != nil {
				return colab.DoctorReport{}
			}
			return colab.DoctorReport{Checks: []colab.Check{{ID: "wsl", OK: true, Detail: "ok"}}}
		},
	}

	var out, errBuf bytes.Buffer
	if code := colabWithDeps(t.Context(), ColabConfig{Action: "unknown"}, IO{Out: &out, Err: &errBuf}, okDeps); code != ExitUsage {
		t.Errorf("unknown action code = %d, want 2", code)
	}
	if code := colabWithDeps(t.Context(), ColabConfig{Action: ColabActionStatus}, IO{Out: &out, Err: &errBuf}, errDeps); code != ExitInfra || out.Len() != 0 {
		t.Errorf("status error = (%d, %q), want 4 empty stdout", code, out.String())
	}
	if code := colabWithDeps(t.Context(), ColabConfig{Action: ColabActionStopAll, Yes: true}, IO{Out: &out, Err: &errBuf}, errDeps); code != ExitInfra || out.Len() != 0 {
		t.Errorf("stop-all error = (%d, %q), want 4 empty stdout", code, out.String())
	}

	// Broken stdout writer maps to ExitInfra across status, usage, stop-all, and doctor.
	for _, cfg := range []ColabConfig{
		{Action: ColabActionStatus, Quiet: true},
		{Action: ColabActionUsage, Quiet: true},
		{Action: ColabActionStopAll, Yes: true, Quiet: true},
		{Action: ColabActionStopAll, Quiet: true},
		{Action: ColabActionDoctor, Quiet: true},
	} {
		isTTY := !cfg.Yes && cfg.Action == ColabActionStopAll
		if code := colabWithDeps(t.Context(), cfg, IO{Out: brokenWriter{}, Err: &errBuf, IsTTY: isTTY}, okDeps); code != ExitInfra {
			t.Errorf("brokenWriter %s code = %d, want 4", cfg.Action, code)
		}
	}

	// Non-quiet doctor emits [fibgpu] progress, and canceled inside runDoctor maps to ExitTimeoutOrCanceled.
	out.Reset()
	errBuf.Reset()
	if code := colabWithDeps(t.Context(), ColabConfig{Action: ColabActionDoctor}, IO{Out: &out, Err: &errBuf}, okDeps); code != ExitOK || !strings.Contains(errBuf.String(), "[fibgpu]") {
		t.Errorf("non-quiet doctor = (%d, %q)", code, errBuf.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	docCancelDeps := colabDeps{
		runDoctor: func(_ context.Context, _ string, _ bool) colab.DoctorReport {
			cancel()
			return colab.DoctorReport{}
		},
	}
	if code := colabWithDeps(ctx, ColabConfig{Action: ColabActionDoctor, Quiet: true}, IO{Out: &out, Err: &errBuf}, docCancelDeps); code != ExitTimeoutOrCanceled {
		t.Errorf("canceled during doctor code = %d, want 5", code)
	}

	// Verify mapColabError directly for nil and ErrInvalidCommand.
	if c, _ := mapColabError(t.Context(), nil); c != ExitOK {
		t.Errorf("mapColabError(nil) = %d, want 0", c)
	}
	if c, _ := mapColabError(t.Context(), colab.ErrInvalidCommand); c != ExitUsage {
		t.Errorf("mapColabError(ErrInvalidCommand) = %d, want 2", c)
	}

	// Nil context normalization (GO-ANOM-11) and bounded TTY confirmation read (GO-ANOM-18).
	var nilCtx context.Context
	out.Reset()
	errBuf.Reset()
	if code := colabWithDeps(nilCtx, ColabConfig{Action: ColabActionDoctor, Quiet: true}, IO{Out: &out, Err: &errBuf}, okDeps); code != ExitOK {
		t.Errorf("colabWithDeps(nil ctx) = %d, want 0", code)
	}
	if confirmStopAllTTY(strings.NewReader(strings.Repeat("x", 4096)), &errBuf) {
		t.Error("expected confirmStopAllTTY to reject oversized non-yes input")
	}
	tmpA, _ := buildRemoteExportTemps(RunConfig{ExportBin: "a.fibc"})
	tmpB, _ := buildRemoteExportTemps(RunConfig{ExportBin: "a.fibc"})
	if tmpA == tmpB {
		t.Errorf("expected randomized distinct remote export temp names, got identical %q", tmpA)
	}

	// Verify closeColabStream closes all non-nil handles safely and syncLimitedBuffer caps overflow (GO-ANOM-06).
	closeColabStream(nil)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	closeColabStream(&colab.Stream{Stdin: inW, Stdout: outR, Stderr: errR})
	_ = inR.Close()
	_ = outW.Close()
	_ = errW.Close()

	sb := syncLimitedBuffer{cap: 8}
	_, _ = sb.Write([]byte("1234"))
	_, _ = sb.Write([]byte("5678901234"))
	_, _ = sb.Write([]byte("tail"))
	if sb.String() != "12345678" {
		t.Errorf("syncLimitedBuffer = %q, want 12345678", sb.String())
	}
}

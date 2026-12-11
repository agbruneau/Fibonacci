package colab_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
)

type recordedCall struct {
	spec        colab.CommandSpec
	ctxCanceled bool
	hasDeadline bool
}

type mockHandler func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error)

type fakeRunner struct {
	mu           sync.Mutex
	calls        []recordedCall
	handler      mockHandler
	streamFn     func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error)
	alwaysErr    error
	alwaysResult colab.RunResult
}

func (f *fakeRunner) Run(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	_, hasDeadline := ctx.Deadline()
	f.mu.Lock()
	f.calls = append(f.calls, recordedCall{
		spec:        spec,
		ctxCanceled: ctx.Err() != nil,
		hasDeadline: hasDeadline,
	})
	h := f.handler
	res := f.alwaysResult
	err := f.alwaysErr
	f.mu.Unlock()

	if h != nil {
		return h(ctx, spec)
	}
	return res, err
}

func (f *fakeRunner) StartStream(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
	_, hasDeadline := ctx.Deadline()
	f.mu.Lock()
	f.calls = append(f.calls, recordedCall{
		spec:        spec,
		ctxCanceled: ctx.Err() != nil,
		hasDeadline: hasDeadline,
	})
	fn := f.streamFn
	f.mu.Unlock()

	if fn != nil {
		return fn(ctx, spec)
	}
	return nil, errors.New("stream not configured")
}

func (f *fakeRunner) snapshotCalls() []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedCall, len(f.calls))
	copy(out, f.calls)
	return out
}

// Anonymized EXT-02-verified fixtures captured from google-colab-cli 0.8.1 formats.
const (
	fixtureVersion = "Version: 0.8.1\n"

	fixtureWhoamiOK = "" +
		"Auth provider: adc\n" +
		"Email:         researcher@example.com\n" +
		"Audience:      764086051850-example.apps.googleusercontent.com\n" +
		"Expires in:    58m\n" +
		"Scopes:\n" +
		"  - https://www.googleapis.com/auth/cloud-platform\n" +
		"  - https://www.googleapis.com/auth/colaboratory\n" +
		"  - https://www.googleapis.com/auth/userinfo.email\n" +
		"  - openid\n"

	fixtureWhoamiMissingScope = "" +
		"Auth provider: adc\n" +
		"Email:         <unavailable: token has no userinfo.email scope>\n" +
		"Audience:      764086051850-example.apps.googleusercontent.com\n" +
		"Expires in:    59m\n" +
		"Scopes:\n" +
		"  - https://www.googleapis.com/auth/cloud-platform\n" +
		"  - openid\n"

	fixtureSessionsEmpty = "[colab] No active sessions found on server.\n"

	fixtureSessionsWithOrphan = "" +
		"[colab] Pruned 1 stale local session(s).\n" +
		"[fibgpu-a1b2c3] m-s-abc123 | Hardware: A100 | Shape: High-RAM | Variant: GPU\n" +
		"[?] m-s-orphan99 | Hardware: T4 | Shape: Standard | Variant: GPU\n"

	fixtureStatusMixed = "" +
		"[fibgpu-a1b2c3] m-s-abc123 | Hardware: A100 | Shape: High-RAM | Variant: GPU | Status: BUSY (exec(stdin))\n" +
		"  Last Execution: fib_flint | Cell: main at 2026-12-05 18:55:00\n"

	fixtureStatusEmpty = "[colab] No active sessions.\n"

	fixtureUsage = "" +
		"Current balance: 199.95 compute units\n" +
		"Usage rate: 0.14/hr\n" +
		"Active assignments: 1\n"

	fixtureMissingADCErr = "" +
		"No valid default credentials found. To authenticate, run:\n\n" +
		"  gcloud auth application-default login \\\n" +
		"      --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory\n"
)

func TestBuildColabArgsAndInvocation(t *testing.T) {
	t.Parallel()

	args, err := colab.BuildColabArgs("/tmp/agent-1.json", "sessions")
	if err != nil {
		t.Fatalf("BuildColabArgs failed: %v", err)
	}
	want := []string{"--auth=adc", "--config", "/tmp/agent-1.json", "sessions"}
	if !slices.Equal(args, want) {
		t.Fatalf("args = %v, want %v", args, want)
	}

	if _, badErr := colab.BuildColabArgs("", "ssh", "-s", "s1", "--timeout", "0", "--", "uname"); !errors.Is(badErr, colab.ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for --timeout on colab ssh, got %v", badErr)
	}
	if _, badErr := colab.BuildColabArgs("", "ssh", "-s", "s1", "--timeout=30", "--", "uname"); !errors.Is(badErr, colab.ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for --timeout= on colab ssh, got %v", badErr)
	}

	sshArgs, err := colab.BuildColabArgs("", "ssh", "-s", "s1", "--", "worker", "--timeout", "0")
	if err != nil {
		t.Fatalf("remote --timeout after -- should be allowed: %v", err)
	}
	if !slices.Equal(sshArgs, []string{"--auth=adc", "ssh", "-s", "s1", "--", "worker", "--timeout", "0"}) {
		t.Fatalf("sshArgs = %v", sshArgs)
	}

	winBin, winArgs := colab.BuildInvocation("windows", colab.CommandSpec{
		Program:   "colab",
		Args:      []string{"--auth=adc", "--config", "/tmp/c.json", "ssh", "-s", "s1", "--", "rm -f '/tmp/a b'"},
		Env:       map[string]string{"COLAB_CLI_REQUEST_TIMEOUT": "60"},
		NullStdin: true,
	})
	if winBin != "wsl" {
		t.Fatalf("windows bin = %q, want wsl", winBin)
	}
	if len(winArgs) != 4 || winArgs[0] != "-e" || winArgs[1] != "bash" || winArgs[2] != "-lc" {
		t.Fatalf("windows args prefix = %v, want [-e bash -lc ...]", winArgs)
	}
	script := winArgs[3]
	if !strings.Contains(script, `export PATH="$HOME/.local/bin:$PATH"`) ||
		!strings.Contains(script, `export COLAB_CLI_REQUEST_TIMEOUT='60'`) ||
		!strings.Contains(script, `</dev/null`) ||
		strings.Contains(script, "--timeout") {
		t.Fatalf("unexpected Windows WSL bash script: %q", script)
	}

	linBin, linArgs := colab.BuildInvocation("linux", colab.CommandSpec{
		Program: "colab",
		Args:    []string{"--auth=adc", "status"},
	})
	if linBin != "colab" || !slices.Equal(linArgs, []string{"--auth=adc", "status"}) {
		t.Fatalf("linux invocation = (%q, %v)", linBin, linArgs)
	}
}

func TestParseWhoamiSessionsStatusUsage(t *testing.T) {
	t.Parallel()

	ver, err := colab.ParseVersion(fixtureVersion)
	if err != nil || ver != "0.8.1" {
		t.Fatalf("ParseVersion = (%q, %v), want (0.8.1, nil)", ver, err)
	}

	wOK, err := colab.ParseWhoami(fixtureWhoamiOK)
	if err != nil {
		t.Fatalf("ParseWhoami OK failed: %v", err)
	}
	if !wOK.HasAllRequiredScopes() || wOK.Email != "researcher@example.com" || len(wOK.Scopes) != 4 {
		t.Fatalf("unexpected WhoamiInfo: %+v", wOK)
	}

	wMiss, err := colab.ParseWhoami(fixtureWhoamiMissingScope)
	if err != nil {
		t.Fatalf("ParseWhoami missing scope failed: %v", err)
	}
	if wMiss.HasAllRequiredScopes() {
		t.Fatalf("expected HasAllRequiredScopes() == false, got true")
	}
	if !slices.Contains(wMiss.MissingScopes, "https://www.googleapis.com/auth/colaboratory") ||
		!slices.Contains(wMiss.MissingScopes, "https://www.googleapis.com/auth/userinfo.email") {
		t.Fatalf("MissingScopes = %v", wMiss.MissingScopes)
	}

	emptySess, err := colab.ParseSessions(fixtureSessionsEmpty)
	if err != nil || len(emptySess) != 0 {
		t.Fatalf("ParseSessions empty = (%v, %v)", emptySess, err)
	}

	sessions, err := colab.ParseSessions(fixtureSessionsWithOrphan)
	if err != nil {
		t.Fatalf("ParseSessions orphan failed: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("len(sessions) = %d, want 2", len(sessions))
	}
	if sessions[0].Name != "fibgpu-a1b2c3" || sessions[0].Accelerator != "A100" || sessions[0].Orphan {
		t.Fatalf("session[0] = %+v", sessions[0])
	}
	if !sessions[1].Orphan || sessions[1].Endpoint != "m-s-orphan99" || sessions[1].StopTarget() != "m-s-orphan99" || sessions[1].Accelerator != "T4" {
		t.Fatalf("session[1] = %+v", sessions[1])
	}

	statuses, err := colab.ParseStatus(fixtureStatusMixed)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "BUSY (exec(stdin))" {
		t.Fatalf("ParseStatus = (%+v, %v)", statuses, err)
	}

	merged := colab.MergeSessionsAndStatus(sessions, statuses)
	if merged[0].Status != "BUSY (exec(stdin))" || !merged[1].Orphan {
		t.Fatalf("MergeSessionsAndStatus = %+v", merged)
	}

	if stEmpty, sErr := colab.ParseStatus(fixtureStatusEmpty); sErr != nil || len(stEmpty) != 0 {
		t.Fatalf("ParseStatus empty = (%v, %v)", stEmpty, sErr)
	}
	if _, badErr := colab.ParseSessions("garbled unparseable line\n"); !errors.Is(badErr, colab.ErrParse) {
		t.Fatalf("expected ErrParse on invalid session line, got %v", badErr)
	}

	u, err := colab.ParseUsage(fixtureUsage)
	if err != nil {
		t.Fatalf("ParseUsage failed: %v", err)
	}
	if u.Balance != 199.95 || u.RatePerHour != 0.14 || u.ActiveAssignments != 1 {
		t.Fatalf("unexpected UsageInfo: %+v", u)
	}

	if d := colab.ComputeCUDelta(200.00, 199.85); d < 0.1499 || d > 0.1501 {
		t.Fatalf("ComputeCUDelta = %v, want ~0.15", d)
	}
	if d := colab.ComputeCUDelta(100.0, 110.0); d != 0 {
		t.Fatalf("ComputeCUDelta clamp = %v, want 0", d)
	}
}

func TestClassifyCommandErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name            string
		action          string
		res             colab.RunResult
		execErr         error
		wantErr         error
		wantInfra       bool
		wantHTTP        int
		wantSessMissing bool
	}{
		{
			name:      "missing_adc_despite_exit_zero",
			action:    "sessions",
			res:       colab.RunResult{ExitCode: 0, Stdout: fixtureSessionsEmpty, Stderr: fixtureMissingADCErr},
			wantErr:   colab.ErrAuth,
			wantInfra: true,
		},
		{
			name:      "http_400_rsa_rejected",
			action:    "ssh",
			res:       colab.RunResult{ExitCode: 1, Stderr: "[colab] Server rejected pubkey: unsupported key type. RSA keys (ssh-rsa) are NOT accepted."},
			execErr:   errors.New("exit 1"),
			wantErr:   colab.ErrInfra,
			wantInfra: true,
			wantHTTP:  400,
		},
		{
			name:      "http_401_proxy_expired",
			action:    "ssh",
			res:       colab.RunResult{ExitCode: 1, Stderr: "[colab] Authentication failed (HTTP 401): the runtime-proxy token is invalid."},
			execErr:   errors.New("exit 1"),
			wantErr:   colab.ErrAuth,
			wantInfra: true,
			wantHTTP:  401,
		},
		{
			name:      "http_403_forbidden",
			action:    "whoami",
			res:       colab.RunResult{ExitCode: 1, Stderr: "HTTP 403 Forbidden"},
			execErr:   errors.New("exit 1"),
			wantErr:   colab.ErrAuth,
			wantInfra: true,
			wantHTTP:  403,
		},
		{
			name:      "http_404_endpoint",
			action:    "ssh",
			res:       colab.RunResult{ExitCode: 1, Stderr: "[colab] Endpoint not found (HTTP 404): this runtime does not expose /colab/ssh"},
			execErr:   errors.New("exit 1"),
			wantErr:   colab.ErrNotFound,
			wantInfra: true,
			wantHTTP:  404,
		},
		{
			name:      "http_412_too_many_assignments",
			action:    "new",
			res:       colab.RunResult{ExitCode: 1, Stderr: "[colab] Allocation refused (precondition failed). TooManyAssignmentsError"},
			execErr:   errors.New("exit 1"),
			wantErr:   colab.ErrRateLimit,
			wantInfra: true,
			wantHTTP:  412,
		},
		{
			name:      "http_429_ssh_limit",
			action:    "ssh",
			res:       colab.RunResult{ExitCode: 1, Stderr: "[colab] SSH session limit reached (HTTP 429): 5 of 5 SSH sessions in use"},
			execErr:   errors.New("exit 1"),
			wantErr:   colab.ErrRateLimit,
			wantInfra: true,
			wantHTTP:  429,
		},
		{
			name:      "http_502_bad_gateway",
			action:    "ssh",
			res:       colab.RunResult{ExitCode: 1, Stderr: "[colab] Bad gateway (HTTP 502): the runtime's local sshd is unreachable."},
			execErr:   errors.New("exit 1"),
			wantErr:   colab.ErrInfra,
			wantInfra: true,
			wantHTTP:  502,
		},
		{
			name:      "ssh_255",
			action:    "ssh",
			res:       colab.RunResult{ExitCode: 255, Stderr: "ssh_exchange_identification: Connection closed"},
			execErr:   errors.New("exit status 255"),
			wantErr:   colab.ErrSSH,
			wantInfra: true,
		},
		{
			name:            "session_not_found_tolerated_by_guard",
			action:          "stop",
			res:             colab.RunResult{ExitCode: 1, Stderr: "[colab] Session 'fibgpu-abc123' not found."},
			execErr:         errors.New("exit status 1"),
			wantErr:         colab.ErrNotFound,
			wantInfra:       true,
			wantSessMissing: true,
		},
		{
			name:      "deadline_exceeded",
			action:    "new",
			execErr:   context.DeadlineExceeded,
			wantErr:   colab.ErrTimeout,
			wantInfra: false,
		},
		{
			name:      "canceled",
			action:    "new",
			execErr:   context.Canceled,
			wantErr:   colab.ErrCanceled,
			wantInfra: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := colab.ClassifyCommandError(tc.action, tc.res, tc.execErr)
			if err == nil {
				t.Fatal("expected non-nil error")
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("errors.Is(%v, %v) = false", err, tc.wantErr)
			}
			if errors.Is(err, colab.ErrInfra) != tc.wantInfra {
				t.Errorf("errors.Is(err, ErrInfra) = %v, want %v", errors.Is(err, colab.ErrInfra), tc.wantInfra)
			}
			if colab.IsSessionNotFound(err) != tc.wantSessMissing {
				t.Errorf("IsSessionNotFound = %v, want %v", colab.IsSessionNotFound(err), tc.wantSessMissing)
			}
			var ce *colab.CommandError
			if tc.wantHTTP != 0 && (!errors.As(err, &ce) || ce.HTTPStatus != tc.wantHTTP) {
				t.Errorf("HTTPStatus = %+v, want %d", ce, tc.wantHTTP)
			}
		})
	}
}

func TestClientSSHConfigAndStopAllOrphans(t *testing.T) {
	t.Parallel()

	sessionsCall := 0
	runner := &fakeRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			if spec.Program != "colab" {
				t.Fatalf("unexpected program %q", spec.Program)
			}
			if len(spec.Args) < 4 || spec.Args[0] != "--auth=adc" || spec.Args[1] != "--config" || spec.Args[2] != "/tmp/c.json" {
				t.Fatalf("expected --auth=adc --config /tmp/c.json before subcommand, got %v", spec.Args)
			}
			sub := spec.Args[3]
			switch sub {
			case "sessions":
				sessionsCall++
				switch sessionsCall {
				case 1:
					return colab.RunResult{Stdout: fixtureSessionsWithOrphan}, nil
				case 2:
					return colab.RunResult{Stdout: "[?] m-s-orphan99 | Hardware: T4 | Shape: Standard | Variant: GPU\n"}, nil
				default:
					return colab.RunResult{Stdout: fixtureSessionsEmpty}, nil
				}
			case "stop":
				return colab.RunResult{Stdout: "[colab] Stopped.\n"}, nil
			case "ssh":
				if !spec.NullStdin {
					t.Fatalf("expected NullStdin=true on stateless SSHRun")
				}
				if spec.Env["COLAB_CLI_REQUEST_TIMEOUT"] == "" {
					t.Fatalf("expected COLAB_CLI_REQUEST_TIMEOUT env var on SSHRun")
				}
				return colab.RunResult{Stdout: "ok\n"}, nil
			case "exec":
				return colab.RunResult{Stdout: "done\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
	}

	client := colab.NewClient(runner, "/tmp/c.json")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	sshRes, err := client.SSHRun(ctx, "s1", "uname -a")
	if err != nil || sshRes.Stdout != "ok\n" {
		t.Fatalf("SSHRun = (%+v, %v)", sshRes, err)
	}
	if _, execErr := client.Exec(ctx, "s1", 0, "-f", "script.py"); execErr != nil {
		t.Fatalf("Exec with --timeout 0 failed: %v", execErr)
	}

	stopRes, err := client.StopAll(ctx)
	if err != nil {
		t.Fatalf("StopAll failed: %v", err)
	}
	if len(stopRes.Remaining) != 0 {
		t.Fatalf("Remaining = %v, want empty", stopRes.Remaining)
	}
	if !slices.Contains(stopRes.Stopped, "fibgpu-a1b2c3") || !slices.Contains(stopRes.Stopped, "m-s-orphan99") {
		t.Fatalf("Stopped = %v, want named session and orphan endpoint", stopRes.Stopped)
	}
}

func TestExecRunnerRunAndStream(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("wsl"); err != nil {
			t.Skip("wsl.exe not found on Windows PATH")
		}
	}

	r := colab.NewDefaultRunner()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	res, err := r.Run(ctx, colab.CommandSpec{
		Program:   "bash",
		Args:      []string{"-c", "printf '%s' \"$TEST_COLAB_ENV\""},
		Env:       map[string]string{"TEST_COLAB_ENV": "value-42"},
		NullStdin: true,
	})
	if err != nil || res.Stdout != "value-42" {
		t.Fatalf("ExecRunner.Run = (%+v, %v)", res, err)
	}

	failRes, failErr := r.Run(ctx, colab.CommandSpec{
		Program:   "bash",
		Args:      []string{"-c", "echo oops >&2; exit 7"},
		NullStdin: true,
	})
	if failErr == nil || failRes.ExitCode != 7 || !strings.Contains(failRes.Stderr, "oops") {
		t.Fatalf("ExecRunner.Run failure = (%+v, %v)", failRes, failErr)
	}

	if _, badErr := (&colab.ExecRunner{GOOS: "linux"}).Run(ctx, colab.CommandSpec{Program: "not-allowed-bin"}); !errors.Is(badErr, colab.ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for unsupported binary, got %v", badErr)
	}

	stream, err := r.StartStream(ctx, colab.CommandSpec{
		Program: "bash",
		Args:    []string{"-c", "cat"},
	})
	if err != nil {
		t.Fatalf("StartStream failed: %v", err)
	}
	rawPayload := []byte{0x00, 'a', '\n', '\r', 0xff, 'z'}
	if _, wErr := stream.Stdin.Write(rawPayload); wErr != nil {
		t.Fatalf("stdin write: %v", wErr)
	}
	_ = stream.Stdin.Close()

	gotOut, err := io.ReadAll(stream.Stdout)
	if err != nil {
		t.Fatalf("stdout read: %v", err)
	}
	_, _ = io.ReadAll(stream.Stderr)
	code, waitErr := stream.Wait()
	if waitErr != nil || code != 0 {
		t.Fatalf("stream.Wait = (%d, %v)", code, waitErr)
	}
	if !bytes.Equal(gotOut, rawPayload) {
		t.Fatalf("raw stream mismatch: got %x, want %x", gotOut, rawPayload)
	}

	nullStream, err := r.StartStream(ctx, colab.CommandSpec{
		Program:   "bash",
		Args:      []string{"-c", "echo hi; exit 3"},
		NullStdin: true,
	})
	if err != nil {
		t.Fatalf("StartStream NullStdin failed: %v", err)
	}
	if nullStream.Stdin != nil {
		t.Fatalf("expected nil Stdin when NullStdin=true")
	}
	outBytes, _ := io.ReadAll(nullStream.Stdout)
	_, _ = io.ReadAll(nullStream.Stderr)
	nullCode, nullErr := nullStream.Wait()
	if nullErr == nil || nullCode != 3 || string(outBytes) != "hi\n" {
		t.Fatalf("nullStream = (%d, %v, %q)", nullCode, nullErr, string(outBytes))
	}
}

func TestClientStatusNewSessionSSHStreamAndStopAllFailure(t *testing.T) {
	t.Parallel()

	runner := &fakeRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			sub := spec.Args[1]
			switch sub {
			case "sessions":
				return colab.RunResult{Stdout: fixtureSessionsWithOrphan}, nil
			case "status":
				return colab.RunResult{Stdout: fixtureStatusMixed}, nil
			case "new":
				if !slices.Contains(spec.Args, "--gpu") || !slices.Contains(spec.Args, "A100") || !slices.Contains(spec.Args, "--high-mem") {
					t.Fatalf("expected --gpu A100 --high-mem in colab new args: %v", spec.Args)
				}
				return colab.RunResult{Stdout: "[colab] Session READY.\n"}, nil
			case "stop":
				if slices.Contains(spec.Args, "m-s-orphan99") {
					return colab.RunResult{ExitCode: 1, Stderr: "Bad gateway (HTTP 502)"}, errors.New("exit 1")
				}
				return colab.RunResult{}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			if !slices.Contains(spec.Args, "ssh") || slices.Contains(spec.Args, "--timeout") {
				t.Fatalf("unexpected SSHStream args: %v", spec.Args)
			}
			return &colab.Stream{
				Stdout: io.NopCloser(strings.NewReader("stream-ok")),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait:   func() (int, error) { return 0, nil },
			}, nil
		},
	}

	client := colab.NewClient(runner, "")
	ctx := context.Background()

	statuses, err := client.Status(ctx)
	if err != nil || len(statuses) != 2 || statuses[0].Status != "BUSY (exec(stdin))" {
		t.Fatalf("Client.Status = (%+v, %v)", statuses, err)
	}

	if newErr := client.NewSession(ctx, colab.NewSessionOptions{
		Session:     "gpu-run",
		Accelerator: "A100",
		HighMem:     true,
	}); newErr != nil {
		t.Fatalf("Client.NewSession = %v", newErr)
	}
	if badNew := client.NewSession(ctx, colab.NewSessionOptions{}); !errors.Is(badNew, colab.ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty session new, got %v", badNew)
	}
	if badExec := func() error { _, e := client.Exec(ctx, "", 0); return e }(); !errors.Is(badExec, colab.ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty exec session, got %v", badExec)
	}
	if badExecTO := func() error { _, e := client.Exec(ctx, "s1", -1); return e }(); !errors.Is(badExecTO, colab.ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for negative exec timeout, got %v", badExecTO)
	}
	if badSSH := func() error { _, e := client.SSHRun(ctx, "s1"); return e }(); !errors.Is(badSSH, colab.ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty ssh remote cmd, got %v", badSSH)
	}

	st, err := client.SSHStream(ctx, "s1", true, "cat /tmp/out.fibc")
	if err != nil {
		t.Fatalf("SSHStream failed: %v", err)
	}
	data, _ := io.ReadAll(st.Stdout)
	if code, wErr := st.Wait(); wErr != nil || code != 0 || string(data) != "stream-ok" {
		t.Fatalf("SSHStream wait = (%d, %v, %q)", code, wErr, string(data))
	}

	stopRes, stopErr := client.StopAll(ctx)
	if !errors.Is(stopErr, colab.ErrInfra) {
		t.Fatalf("expected ErrInfra when orphan remains, got %v", stopErr)
	}
	if len(stopRes.Remaining) != 2 {
		t.Fatalf("Remaining = %v, want 2 remaining", stopRes.Remaining)
	}
}

func TestParseAndErrorEdgeCases(t *testing.T) {
	t.Parallel()

	var nilErr *colab.CommandError
	if nilErr.Error() != "" || nilErr.Unwrap() != nil || nilErr.Is(colab.ErrInfra) {
		t.Fatal("nil CommandError should behave safely")
	}
	kindOnly := &colab.CommandError{Kind: colab.ErrAuth}
	if kindOnly.Error() != colab.ErrAuth.Error() || !errors.Is(kindOnly, colab.ErrAuth) || !errors.Is(kindOnly, colab.ErrInfra) {
		t.Fatalf("kindOnly CommandError mismatch: %v", kindOnly)
	}
	generic := colab.ClassifyCommandError("usage", colab.RunResult{ExitCode: 9}, errors.New("boom"))
	if !errors.Is(generic, colab.ErrInfra) || colab.IsSessionNotFound(generic) {
		t.Fatalf("unexpected generic error classification: %v", generic)
	}
	authRefresh := colab.ClassifyCommandError("whoami", colab.RunResult{ExitCode: 1, Stderr: "failed to refresh credentials"}, errors.New("exit 1"))
	if !errors.Is(authRefresh, colab.ErrAuth) || !errors.Is(authRefresh, colab.ErrInfra) {
		t.Fatalf("unexpected authRefresh classification: %v", authRefresh)
	}

	if _, err := colab.ParseVersion("no version here\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on missing version, got %v", err)
	}
	if _, err := colab.ParseWhoami("Email: foo@example.com\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on missing Auth provider, got %v", err)
	}
	if wNone, err := colab.ParseWhoami("Auth provider: adc\nScopes: <none>\n"); err != nil || wNone.HasAllRequiredScopes() || len(wNone.Scopes) != 0 {
		t.Fatalf("ParseWhoami <none> = (%+v, %v)", wNone, err)
	}
	if _, err := colab.ParseSessions("[bad\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on unclosed bracket, got %v", err)
	}
	if _, err := colab.ParseSessions("[name]   \n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on empty endpoint, got %v", err)
	}
	if _, err := colab.ParseUsage("Current balance: NaN compute units\nUsage rate: 0.1/hr\nActive assignments: 0\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on NaN balance, got %v", err)
	}
	if _, err := colab.ParseUsage("Current balance: 10 compute units\nUsage rate: 0.1/hr\nActive assignments: -1\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on negative assignments, got %v", err)
	}
	if _, err := colab.ParseUsage("Current balance: 10 compute units\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on incomplete usage, got %v", err)
	}
	if uOne, err := colab.ParseUsage("Current balance: 1.00 compute unit\nUsage rate: 0.00/hr\nActive assignments: 0\n"); err != nil || uOne.Balance != 1.0 {
		t.Fatalf("singular compute unit ParseUsage = (%+v, %v)", uOne, err)
	}
	if _, err := colab.ParseUsage("Current balance: -1.5 compute units\nUsage rate: 0.1/hr\nActive assignments: 0\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on negative balance, got %v", err)
	}
	if _, err := colab.ParseUsage("Current balance: 10 compute units\nUsage rate: -0.1/hr\nActive assignments: 0\n"); !errors.Is(err, colab.ErrParse) {
		t.Fatalf("expected ErrParse on negative rate, got %v", err)
	}
	if colab.ComputeCUDelta(math.NaN(), 10) != 0 || colab.ComputeCUDelta(10, math.Inf(1)) != 0 {
		t.Fatal("ComputeCUDelta should clamp non-finite inputs to 0")
	}

	// Verify Client error propagation across Status/Usage/Whoami/StopSession/StopAll.
	errRunner := &fakeRunner{
		alwaysResult: colab.RunResult{ExitCode: 1, Stderr: "HTTP 503 service unavailable"},
		alwaysErr:    errors.New("exit 1"),
	}
	errClient := colab.NewClient(errRunner, "")
	if _, err := errClient.Version(context.Background()); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("Version err = %v", err)
	}
	if _, err := errClient.Whoami(context.Background()); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("Whoami err = %v", err)
	}
	if _, err := errClient.Status(context.Background()); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("Status err = %v", err)
	}
	if _, err := errClient.Usage(context.Background()); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("Usage err = %v", err)
	}
	if _, err := errClient.StopAll(context.Background()); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("StopAll err = %v", err)
	}
	if err := errClient.StopSession(context.Background(), ""); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("empty StopSession err = %v", err)
	}

	// Verify BuildColabArgs invalid inputs.
	if _, err := colab.BuildColabArgs(""); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("empty subcmd err = %v", err)
	}
	if _, err := colab.BuildColabArgs("", "--auth=adc"); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("flag-first subcmd err = %v", err)
	}
}

func TestExecRunnerAllowedBinariesAndStartFailure(t *testing.T) {
	// Not parallel because t.Setenv mutates PATH.
	emptyDir := t.TempDir()
	t.Setenv("PATH", emptyDir)

	r := &colab.ExecRunner{GOOS: "linux", LocalBinDir: emptyDir}
	for _, bin := range []string{"wsl", "colab", "bash", "gcc", "nvcc", "cmd.exe", "wslpath", "uvx", "uvx.exe"} {
		if _, err := r.Run(context.Background(), colab.CommandSpec{Program: bin, Args: []string{"--version"}}); err == nil {
			t.Errorf("expected start failure for missing %s", bin)
		}
		if _, err := r.StartStream(context.Background(), colab.CommandSpec{Program: bin, Args: []string{"--version"}}); err == nil {
			t.Errorf("expected stream start failure for missing %s", bin)
		}
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Run(canceledCtx, colab.CommandSpec{Program: "bash", Args: []string{"-c", "true"}}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled Run err = %v, want context.Canceled", err)
	}
	if _, err := r.StartStream(canceledCtx, colab.CommandSpec{Program: "bash", Args: []string{"-c", "true"}}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled StartStream err = %v, want context.Canceled", err)
	}

	// Verify empty string quoting, invalid env keys, and WebSocket SSH errors.
	_, winQuotedArgs := colab.BuildInvocation("windows", colab.CommandSpec{
		Program: "colab",
		Args:    []string{"ssh", "-s", "", "--", "echo"},
		Env:     map[string]string{"BAD-KEY": "1", "OK_KEY": "2"},
	})
	if strings.Contains(winQuotedArgs[3], "BAD-KEY") || !strings.Contains(winQuotedArgs[3], "''") {
		t.Fatalf("unexpected WSL quoting/env handling: %q", winQuotedArgs[3])
	}
	wsErr := colab.ClassifyCommandError("ssh", colab.RunResult{ExitCode: 1, Stderr: "WebSocket connection failed"}, errors.New("exit 1"))
	if !errors.Is(wsErr, colab.ErrSSH) || !errors.Is(wsErr, colab.ErrInfra) {
		t.Fatalf("wsErr = %v, want ErrSSH+ErrInfra", wsErr)
	}
	c := colab.NewClient(nil, "")
	if _, err := c.SSHStream(context.Background(), "", false, "ls"); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Fatalf("empty SSHStream session err = %v", err)
	}
	if _, err := colab.NewClient(&fakeRunner{alwaysErr: errors.New("boom")}, "").Status(context.Background()); err == nil {
		t.Fatal("expected Status error")
	}

	// Verify ExecRunner resolves binaries located in LocalBinDir when absent from parent PATH (GO-ANOM-01).
	if runtime.GOOS != "windows" {
		localBin := t.TempDir()
		colabStub := filepath.Join(localBin, "colab")
		if err := os.WriteFile(colabStub, []byte("#!/bin/sh\necho 'Version: 0.9.9'\n"), 0o755); err != nil {
			t.Fatalf("write localBin colab stub: %v", err)
		}
		t.Setenv("PATH", emptyDir)
		rLocal := &colab.ExecRunner{GOOS: "linux", LocalBinDir: localBin}
		res, err := rLocal.Run(context.Background(), colab.CommandSpec{
			Program:   "colab",
			Args:      []string{"version"},
			NullStdin: true,
		})
		if err != nil || !strings.Contains(res.Stdout, "0.9.9") {
			t.Fatalf("LocalBinDir resolution failed: res=%+v err=%v", res, err)
		}
	}
}

func TestClassifyCommandErrorExitZeroAuthAndBenignStderr(t *testing.T) {
	t.Parallel()

	authCases := []struct {
		name     string
		stderr   string
		wantHTTP int
	}{
		{
			name:   "invalid_grant_exit_zero",
			stderr: "google.auth.exceptions.RefreshError: ('invalid_grant: Token has been expired or revoked.')\n",
		},
		{
			name:   "failed_to_refresh_credentials_exit_zero",
			stderr: "Failed to refresh credentials. Run gcloud auth application-default login.\n",
		},
		{
			name:   "invalid_token_exit_zero",
			stderr: "OAuth2 error: invalid_token\n",
		},
		{
			name:     "http_401_exit_zero",
			stderr:   "[colab] Authentication failed (HTTP 401): unauthorized\n",
			wantHTTP: 401,
		},
		{
			name:     "http_403_exit_zero",
			stderr:   "HTTP 403 Forbidden: insufficient scopes\n",
			wantHTTP: 403,
		},
		{
			name:     "proxy_token_invalid_exit_zero",
			stderr:   "[colab] the runtime-proxy token is invalid.\n",
			wantHTTP: 401,
		},
	}

	for _, tc := range authCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := colab.ClassifyCommandError("sessions", colab.RunResult{
				ExitCode: 0,
				Stdout:   fixtureSessionsEmpty,
				Stderr:   tc.stderr,
			}, nil)
			if err == nil {
				t.Fatalf("expected ErrAuth on exit 0 stderr %q, got nil", tc.stderr)
			}
			if !errors.Is(err, colab.ErrAuth) || !errors.Is(err, colab.ErrInfra) {
				t.Fatalf("err = %v, want ErrAuth + ErrInfra", err)
			}
			var ce *colab.CommandError
			if !errors.As(err, &ce) {
				t.Fatalf("expected *CommandError, got %T", err)
			}
			if ce.HTTPStatus != tc.wantHTTP {
				t.Fatalf("HTTPStatus = %d, want %d", ce.HTTPStatus, tc.wantHTTP)
			}
		})
	}

	benignCases := []struct {
		name   string
		stdout string
		stderr string
	}{
		{
			name:   "empty_stderr",
			stdout: fixtureSessionsEmpty,
		},
		{
			name:   "pruned_chatter_on_stderr",
			stdout: fixtureSessionsEmpty,
			stderr: "[colab] Pruned 1 stale local session(s).\n",
		},
		{
			name:   "benign_warning_on_stderr",
			stdout: fixtureSessionsEmpty,
			stderr: "warning: transient retry succeeded\n",
		},
		{
			name:   "non_auth_http_404_on_stderr",
			stdout: fixtureSessionsEmpty,
			stderr: "note: cache miss HTTP 404 ignored\n",
		},
		{
			name:   "auth_text_only_in_stdout_not_stderr",
			stdout: "log line: HTTP 401 invalid_grant\n",
			stderr: "",
		},
	}

	for _, tc := range benignCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := colab.ClassifyCommandError("sessions", colab.RunResult{
				ExitCode: 0,
				Stdout:   tc.stdout,
				Stderr:   tc.stderr,
			}, nil)
			if err != nil {
				t.Fatalf("expected nil on benign exit 0, got %v", err)
			}
		})
	}
}

func TestBuildInvocationWindowsColabConfigTranslation(t *testing.T) {
	t.Parallel()

	winCases := []struct {
		name       string
		args       []string
		wantWSL    bool
		wantSubstr []string
		forbidSub  []string
	}{
		{
			name:    "windows_drive_backslash",
			args:    []string{"--auth=adc", "--config", `C:\secure\colab.json`, "status"},
			wantWSL: true,
			wantSubstr: []string{
				`_fibgpu_cfg="$(wslpath -u 'C:\secure\colab.json' </dev/null)" || exit $?;`,
				`exec 'colab' '--auth=adc' '--config' "$_fibgpu_cfg" 'status'`,
			},
		},
		{
			name:    "windows_drive_forward_slash",
			args:    []string{"--auth=adc", "--config", "D:/work/colab.json", "usage"},
			wantWSL: true,
			wantSubstr: []string{
				`_fibgpu_cfg="$(wslpath -u 'D:/work/colab.json' </dev/null)" || exit $?;`,
				`'--config' "$_fibgpu_cfg" 'usage'`,
			},
		},
		{
			name:    "windows_unc_path",
			args:    []string{"--auth=adc", "--config", `\\wsl$\Ubuntu\tmp\c.json`, "sessions"},
			wantWSL: true,
			wantSubstr: []string{
				`_fibgpu_cfg="$(wslpath -u '\\wsl$\Ubuntu\tmp\c.json' </dev/null)" || exit $?;`,
				`'--config' "$_fibgpu_cfg" 'sessions'`,
			},
		},
		{
			name:    "windows_relative_backslash",
			args:    []string{"--auth=adc", "--config", `.\cfg\colab.json`, "sessions"},
			wantWSL: true,
			wantSubstr: []string{
				`_fibgpu_cfg="$(wslpath -u '.\cfg\colab.json' </dev/null)" || exit $?;`,
			},
		},
		{
			name:    "windows_special_chars_quoted",
			args:    []string{"--auth=adc", "--config", `C:\Users\o'connor\$(id)\c.json`, "status"},
			wantWSL: true,
			wantSubstr: []string{
				`_fibgpu_cfg="$(wslpath -u 'C:\Users\o'"'"'connor\$(id)\c.json' </dev/null)" || exit $?;`,
				`'--config' "$_fibgpu_cfg"`,
			},
		},
		{
			name:    "windows_inline_config_equals",
			args:    []string{"--auth=adc", `--config=C:\secure\colab.json`, "status"},
			wantWSL: true,
			wantSubstr: []string{
				`_fibgpu_cfg="$(wslpath -u 'C:\secure\colab.json' </dev/null)" || exit $?;`,
				`exec 'colab' '--auth=adc' '--config='"$_fibgpu_cfg" 'status'`,
			},
		},
		{
			name:    "windows_separate_auth_before_config",
			args:    []string{"--auth", "adc", "--config", `C:\secure\colab.json`, "status"},
			wantWSL: true,
			wantSubstr: []string{
				`_fibgpu_cfg="$(wslpath -u 'C:\secure\colab.json' </dev/null)" || exit $?;`,
				`exec 'colab' '--auth' 'adc' '--config' "$_fibgpu_cfg" 'status'`,
			},
		},
		{
			name:       "posix_absolute_untouched",
			args:       []string{"--auth=adc", "--config", "/tmp/agent-1.json", "status"},
			wantWSL:    false,
			wantSubstr: []string{`exec 'colab' '--auth=adc' '--config' '/tmp/agent-1.json' 'status'`},
			forbidSub:  []string{"wslpath"},
		},
		{
			name:       "posix_relative_untouched",
			args:       []string{"--auth=adc", "--config", "configs/colab.json", "status"},
			wantWSL:    false,
			wantSubstr: []string{`'--config' 'configs/colab.json'`},
			forbidSub:  []string{"wslpath"},
		},
		{
			name:       "config_after_subcommand_untouched",
			args:       []string{"--auth=adc", "ssh", "-s", "s1", "--", "worker", "--config", `C:\remote\arg`},
			wantWSL:    false,
			wantSubstr: []string{`'--config' 'C:\remote\arg'`},
			forbidSub:  []string{"wslpath"},
		},
	}

	for _, tc := range winCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bin, args := colab.BuildInvocation("windows", colab.CommandSpec{
				Program:   "colab",
				Args:      tc.args,
				NullStdin: true,
			})
			if bin != "wsl" || len(args) != 4 {
				t.Fatalf("BuildInvocation = (%q, %v)", bin, args)
			}
			script := args[3]
			if tc.wantWSL && !strings.Contains(script, "wslpath -u") {
				t.Fatalf("expected wslpath -u in script: %q", script)
			}
			for _, sub := range tc.wantSubstr {
				if !strings.Contains(script, sub) {
					t.Errorf("script %q missing %q", script, sub)
				}
			}
			for _, forbid := range tc.forbidSub {
				if strings.Contains(script, forbid) {
					t.Errorf("script %q must not contain %q", script, forbid)
				}
			}
		})
	}

	// Non-colab commands must never rewrite --config.
	_, bashArgs := colab.BuildInvocation("windows", colab.CommandSpec{
		Program: "bash",
		Args:    []string{"-lc", "echo --config C:\\foo"},
	})
	if strings.Contains(bashArgs[3], "wslpath") {
		t.Fatalf("non-colab script should not invoke wslpath: %q", bashArgs[3])
	}

	// Linux invocation leaves arguments untouched.
	linBin, linArgs := colab.BuildInvocation("linux", colab.CommandSpec{
		Program: "colab",
		Args:    []string{"--auth=adc", "--config", `C:\secure\colab.json`, "status"},
	})
	if linBin != "colab" || !slices.Equal(linArgs, []string{"--auth=adc", "--config", `C:\secure\colab.json`, "status"}) {
		t.Fatalf("linux BuildInvocation = (%q, %v)", linBin, linArgs)
	}

	// End-to-end wslpath -u execution test when running on Windows with WSL available.
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("wsl"); err == nil {
			r := colab.NewDefaultRunner()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			res, err := r.Run(ctx, colab.CommandSpec{
				Program:   "bash",
				Args:      []string{"-c", `_fibgpu_cfg="$(wslpath -u 'C:\Users\o'"'"'connor\my dir\colab.json' </dev/null)" || exit $?; printf '%s' "$_fibgpu_cfg"`},
				NullStdin: true,
			})
			if err != nil || res.Stdout != "/mnt/c/Users/o'connor/my dir/colab.json" {
				t.Fatalf("WSL wslpath -u probe = (%+v, %v)", res, err)
			}
		}
	}
}

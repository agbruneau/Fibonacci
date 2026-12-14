package colab

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type mockInvocation struct {
	Spec  CommandSpec
	Stdin string
}

type mockRunner struct {
	mu          sync.Mutex
	invocations []mockInvocation
	runFn       func(ctx context.Context, spec CommandSpec) (RunResult, error)
	streamFn    func(ctx context.Context, spec CommandSpec) (*Stream, error)
}

func (m *mockRunner) Run(ctx context.Context, spec CommandSpec) (RunResult, error) {
	var stdinText string
	if spec.Stdin != nil {
		b, _ := io.ReadAll(spec.Stdin)
		stdinText = string(b)
	}
	m.mu.Lock()
	m.invocations = append(m.invocations, mockInvocation{Spec: spec, Stdin: stdinText})
	m.mu.Unlock()
	if m.runFn != nil {
		return m.runFn(ctx, spec)
	}
	return RunResult{}, nil
}

func (m *mockRunner) StartStream(ctx context.Context, spec CommandSpec) (*Stream, error) {
	m.mu.Lock()
	m.invocations = append(m.invocations, mockInvocation{Spec: spec})
	m.mu.Unlock()
	if m.streamFn != nil {
		return m.streamFn(ctx, spec)
	}
	return nil, errors.New("stream not configured")
}

func (m *mockRunner) calls() []mockInvocation {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]mockInvocation, len(m.invocations))
	copy(out, m.invocations)
	return out
}

func TestParseOutputsAndExitZeroAuth(t *testing.T) {
	t.Parallel()

	ver, err := ParseVersion("[colab] checking...\nVersion: 0.8.1\n")
	if err != nil || ver != "0.8.1" {
		t.Fatalf("ParseVersion got (%q, %v), want 0.8.1", ver, err)
	}
	if _, vErr := ParseVersion("no version line"); !errors.Is(vErr, ErrParse) {
		t.Fatalf("ParseVersion missing error = %v, want ErrParse", vErr)
	}

	whoamiOut := `Auth provider: adc
Email:         user@example.com
Audience:      client-id
Expires in:    59m
Scopes:
  - email
  - openid
  - https://www.googleapis.com/auth/cloud-platform
  - https://www.googleapis.com/auth/userinfo.email
  - https://www.googleapis.com/auth/colaboratory
`
	w, err := ParseWhoami(whoamiOut)
	if err != nil {
		t.Fatalf("ParseWhoami err = %v", err)
	}
	if !w.HasAllRequiredScopes() || w.Email != "user@example.com" || w.ExpiresIn != "59m" {
		t.Fatalf("unexpected WhoamiInfo: %+v", w)
	}
	wMissing, err := ParseWhoami("Auth provider: oauth2\nScopes: openid\n")
	if err != nil || wMissing.HasAllRequiredScopes() || len(wMissing.MissingScopes) != 3 {
		t.Fatalf("expected missing scopes for oauth2, got (%+v, %v)", wMissing, err)
	}
	if _, wErr := ParseWhoami("Email: nobody"); !errors.Is(wErr, ErrParse) {
		t.Fatalf("expected ErrParse on missing Auth provider, got %v", wErr)
	}

	sessOut := `[colab] fetching...
[fib-1] m-s-abc123 | Hardware: L4 | Shape: standard | Variant: GPU | Status: Running
[?] m-s-orphan99 | Hardware: A100 | Shape: highmem | Variant: GPU
Last Execution: never
`
	sessions, err := ParseSessions(sessOut)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("ParseSessions got (%+v, %v)", sessions, err)
	}
	if sessions[0].Accelerator != AccelL4 || sessions[0].StopTarget() != "fib-1" {
		t.Fatalf("session 0 unexpected: %+v", sessions[0])
	}
	if !sessions[1].Orphan || sessions[1].Accelerator != AccelA100 || sessions[1].StopTarget() != "m-s-orphan99" {
		t.Fatalf("session 1 orphan unexpected: %+v", sessions[1])
	}

	merged := MergeSessionsAndStatus(
		[]SessionInfo{{Name: "m-s-orphan99", Endpoint: "m-s-orphan99", Orphan: true}},
		[]SessionInfo{{Name: "recovered", Endpoint: "m-s-orphan99", Status: "Running"}},
	)
	if len(merged) != 1 || merged[0].Orphan || merged[0].Name != "recovered" || merged[0].Status != "Running" {
		t.Fatalf("MergeSessionsAndStatus got %+v", merged)
	}

	usage, err := ParseUsage("Current balance: 3790.33 compute units\nUsage rate: 3.09/hr\nActive assignments: 1\n")
	if err != nil || usage.Balance != 3790.33 || usage.RatePerHour != 3.09 || usage.ActiveAssignments != 1 {
		t.Fatalf("ParseUsage got (%+v, %v)", usage, err)
	}
	if ComputeCUDelta(10.5, 10.2) < 0.29 || ComputeCUDelta(10.0, 11.0) != 0 {
		t.Fatalf("ComputeCUDelta mismatch")
	}

	// EXT-02.4: exit 0 with ADC failure message on stderr MUST classify as ErrAuth.
	authErr := ClassifyCommandError("sessions", RunResult{
		ExitCode: 0,
		Stdout:   "",
		Stderr:   "ERROR: (gcloud) No valid default credentials found. Run gcloud auth application-default login.\n",
	}, nil)
	if !errors.Is(authErr, ErrAuth) || !errors.Is(authErr, ErrInfra) {
		t.Fatalf("EXT-02.4 exit 0 auth error = %v, want ErrAuth", authErr)
	}
	authErr2 := ClassifyCommandError("status", RunResult{
		ExitCode: 0,
		Stderr:   "HTTP 401: runtime-proxy token is invalid",
	}, nil)
	if !errors.Is(authErr2, ErrAuth) {
		t.Fatalf("exit 0 HTTP 401 stderr error = %v, want ErrAuth", authErr2)
	}

	// HTTP 503, 412, 429, 404, 255 SSH, DeadlineExceeded, Canceled classifications.
	err503 := ClassifyCommandError("new", RunResult{ExitCode: 1, Stderr: "HTTP status 503 Service Unavailable"}, errors.New("exit 1"))
	if !IsHTTP503(err503) || !IsRateLimit(err503) {
		t.Fatalf("HTTP 503 classification = %v", err503)
	}
	errNotFound := ClassifyCommandError("stop", RunResult{ExitCode: 1, Stderr: "Session 'x' not found"}, errors.New("exit 1"))
	if !IsSessionNotFound(errNotFound) {
		t.Fatalf("session not found classification = %v", errNotFound)
	}
	if errTimeout := ClassifyCommandError("new", RunResult{}, context.DeadlineExceeded); !errors.Is(errTimeout, ErrTimeout) {
		t.Fatalf("timeout classification = %v", errTimeout)
	}
	if errCancel := ClassifyCommandError("new", RunResult{}, context.Canceled); !errors.Is(errCancel, ErrCanceled) {
		t.Fatalf("cancel classification = %v", errCancel)
	}
	if errSSH := ClassifyCommandError("ssh", RunResult{ExitCode: 255, Stderr: "Permission denied (publickey)"}, errors.New("exit 255")); !errors.Is(errSSH, ErrSSH) {
		t.Fatalf("ssh classification = %v", errSSH)
	}
}

func TestBuildColabArgsAndNoShellRunner(t *testing.T) {
	t.Parallel()

	// --auth=adc and --config MUST precede the subcommand.
	args, err := BuildColabArgs("/home/u/.cfg.json", "new", "-s", "s1", "--gpu", "L4")
	if err != nil {
		t.Fatalf("BuildColabArgs err = %v", err)
	}
	want := []string{"--auth=adc", "--config", "/home/u/.cfg.json", "new", "-s", "s1", "--gpu", "L4"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Fatalf("BuildColabArgs = %v, want %v", args, want)
	}

	// --timeout on colab ssh MUST be rejected before --.
	if _, sErr := BuildColabArgs("", "ssh", "-s", "s1", "--timeout", "10s", "--", "uname"); !errors.Is(sErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for --timeout on colab ssh, got %v", sErr)
	}
	if _, sErr := BuildColabArgs("", "ssh", "-s", "s1", "--timeout=5s", "--", "uname"); !errors.Is(sErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for --timeout= on colab ssh, got %v", sErr)
	}
	// --timeout after -- belongs to the remote command and is allowed.
	if _, sErr := BuildColabArgs("", "ssh", "-s", "s1", "--", "fibcpugpu-cpu", "--timeout", "10s"); sErr != nil {
		t.Fatalf("unexpected error for remote --timeout after --: %v", sErr)
	}

	// Zero-shell BuildInvocation on Windows uses /usr/bin/env PATH=<home>/.local/bin:...
	prog, wslArgs, err := BuildInvocation("windows", "/home/agbruneau", CommandSpec{
		Program:   "colab",
		Args:      []string{"--auth=adc", "sessions"},
		Env:       map[string]string{"COLAB_CLI_REQUEST_TIMEOUT": "120"},
		NullStdin: true,
	})
	if err != nil {
		t.Fatalf("BuildInvocation windows err = %v", err)
	}
	if prog != "wsl.exe" {
		t.Fatalf("BuildInvocation windows prog = %q, want wsl.exe", prog)
	}
	joined := strings.Join(wslArgs, " ")
	for _, banned := range []string{"bash", "-lc", "sh -c", "cmd /c", "powershell"} {
		if strings.Contains(strings.ToLower(joined), banned) {
			t.Fatalf("shell invocation leaked into BuildInvocation: %q", joined)
		}
	}
	expectedPrefix := "-e /usr/bin/env PATH=/home/agbruneau/.local/bin:/usr/local/bin:/usr/bin:/bin COLAB_CLI_REQUEST_TIMEOUT=120 colab --auth=adc sessions"
	if joined != expectedPrefix {
		t.Fatalf("BuildInvocation args = %q, want %q", joined, expectedPrefix)
	}

	// Accelerator normalization lower -> UPPER + anti-A100-fallback + NoColabTPU.
	for in, wantUpper := range map[string]string{
		"cpu":  "",
		"t4":   "T4",
		"T4":   "T4",
		"l4":   "L4",
		"a100": "A100",
		"h100": "H100",
		"g4":   "G4",
	} {
		got, gErr := GPUFlagValue(in)
		if gErr != nil || got != wantUpper {
			t.Fatalf("GPUFlagValue(%q) = (%q, %v), want (%q, nil)", in, got, gErr, wantUpper)
		}
	}
	for _, bad := range []string{"v5e1", "v6e1", "tpu-v5e", "v2-8", "v3-8"} {
		if _, gErr := GPUFlagValue(bad); !errors.Is(gErr, ErrTPUForbidden) {
			t.Fatalf("expected ErrTPUForbidden for %q, got %v", bad, gErr)
		}
		if _, nErr := NormalizeCLIAccelerator(bad, true, true); !errors.Is(nErr, ErrTPUForbidden) {
			t.Fatalf("NormalizeCLIAccelerator(%q) got %v, want ErrTPUForbidden", bad, nErr)
		}
	}
	if _, gErr := GPUFlagValue("rtx5090"); !errors.Is(gErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for unknown GPU, got %v", gErr)
	}

	// ResolveAutoAccelerator checks.
	if got := ResolveAutoAccelerator("calc", "auto", 1_000_000, 0); got != AccelCPU {
		t.Fatalf("auto calc 1M = %q, want cpu", got)
	}
	if got := ResolveAutoAccelerator("calc", "auto", 100_000_000, 0); got != AccelL4 {
		t.Fatalf("auto calc 100M = %q, want l4", got)
	}
	if got := ResolveAutoAccelerator("calc", "auto", 250_000_000_000, 0); got != AccelA100 {
		t.Fatalf("auto calc 250B = %q, want a100", got)
	}
	if got := ResolveAutoAccelerator("stream", "auto", 0, 10_000_000); got != AccelL4 {
		t.Fatalf("auto stream 10M = %q, want l4", got)
	}
	if got := ResolveAutoAccelerator("stream", "cpu", 0, 100_000_000); got != AccelCPU {
		t.Fatalf("auto stream --engine cpu = %q, want cpu", got)
	}

	// --high-mem policy per accelerator and command kind.
	if eff, warn, hErr := ResolveHighMemPolicy("a100", "calc", 1_000_000_000, false); hErr != nil || !eff || warn != "" {
		t.Fatalf("a100 high-mem = (%v, %q, %v)", eff, warn, hErr)
	}
	for _, fixed := range []string{"l4", "g4", "h100"} {
		eff, warn, hErr := ResolveHighMemPolicy(fixed, "calc", 100_000_000_000, true)
		if hErr != nil || eff || warn == "" {
			t.Fatalf("%s high-mem = (%v, %q, %v), want false + warning", fixed, eff, warn, hErr)
		}
	}
	for _, smallHost := range []string{"cpu", "t4"} {
		if _, _, hErr := ResolveHighMemPolicy(smallHost, "calc", 50_000_000_000, false); !errors.Is(hErr, ErrHighMemRequired) {
			t.Fatalf("%s 50B calc without --high-mem = %v, want ErrHighMemRequired", smallHost, hErr)
		}
		if eff, _, hErr := ResolveHighMemPolicy(smallHost, "stream", 50_000_000_000, false); hErr != nil || eff {
			t.Fatalf("%s 50B stream without --high-mem = (%v, %v), want (false, nil)", smallHost, eff, hErr)
		}
	}

	// Client.NewSession sends uppercase GPU flag and honors --high-mem.
	mr := &mockRunner{}
	client := NewClient(mr, "/tmp/cfg.json")
	if err := client.NewSession(context.Background(), NewSessionOptions{
		Session:     "s-l4",
		Accelerator: "l4",
		HighMem:     false,
	}); err != nil {
		t.Fatalf("NewSession err = %v", err)
	}
	calls := mr.calls()
	if len(calls) != 1 || !strings.Contains(strings.Join(calls[0].Spec.Args, " "), "--auth=adc --config /tmp/cfg.json new -s s-l4 --gpu L4") {
		t.Fatalf("NewSession recorded args = %+v", calls)
	}

	// ExecRunner real invocation path checks (cross-platform without touching Colab).
	r := &ExecRunner{GOOS: "linux", LocalBinDir: t.TempDir()}
	if r.effectiveGOOS() != "linux" {
		t.Fatalf("effectiveGOOS = %q", r.effectiveGOOS())
	}
	tmpBin := filepath.Join(r.LocalBinDir, "colab")
	if _, lErr := lookPathInEnv("colab", r.LocalBinDir); lErr == nil {
		t.Fatalf("expected not found for %s", tmpBin)
	}
	if _, _, bErr := BuildInvocation("windows", "", CommandSpec{Program: "colab"}); bErr == nil {
		t.Fatal("expected error when WSL HOME is empty")
	}
	if idx, raw, inl := findWindowsConfigArg(CommandSpec{Program: "colab", Args: []string{"--auth=adc", "--config", `C:\tmp\c.json`, "status"}}); idx != 2 || raw != `C:\tmp\c.json` || inl {
		t.Fatalf("findWindowsConfigArg got (%d, %q, %v)", idx, raw, inl)
	}
	if mergedEnv := mergeEnv([]string{"PATH=/usr/bin", "FOO=1"}, "/home/u/.local/bin", map[string]string{"FOO": "2"}); !strings.Contains(strings.Join(mergedEnv, ";"), "PATH=/home/u/.local/bin"+string(os.PathListSeparator)+"/usr/bin") {
		t.Fatalf("mergeEnv got %v", mergedEnv)
	}
	var lb limitedBuffer
	lb.cap = 4
	_, _ = io.Copy(&lb, bytes.NewBufferString("abcdef"))
	if lb.buf.String() != "abcd" {
		t.Fatalf("limitedBuffer = %q, want abcd", lb.buf.String())
	}
	// Client Status & Usage & ParseStatus & StopAll error paths.
	mrStatus := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case strings.HasSuffix(joined, " sessions"):
				return RunResult{Stdout: "[?] ep-1 | Hardware: T4\n"}, nil
			case strings.HasSuffix(joined, " status"):
				return RunResult{Stdout: "[s1] ep-1 | Hardware: T4 | Status: Running\n"}, nil
			case strings.HasSuffix(joined, " usage"):
				return RunResult{Stdout: "Current balance: 100.5 compute units\nUsage rate: 1.50/hr\nActive assignments: 1\n"}, nil
			default:
				return RunResult{}, nil
			}
		},
	}
	cStatus := NewClient(mrStatus, "")
	stList, stErr := cStatus.Status(context.Background())
	if stErr != nil || len(stList) != 1 || stList[0].Name != "s1" || stList[0].Orphan {
		t.Fatalf("Client.Status got (%+v, %v)", stList, stErr)
	}
	uInfo, uErr := cStatus.Usage(context.Background())
	if uErr != nil || uInfo.Balance != 100.5 || uInfo.RatePerHour != 1.50 || uInfo.ActiveAssignments != 1 {
		t.Fatalf("Client.Usage got (%+v, %v)", uInfo, uErr)
	}
	if _, pErr := ParseStatus("[bad line"); !errors.Is(pErr, ErrParse) {
		t.Fatalf("expected ErrParse on invalid status, got %v", pErr)
	}

	// ExecRunner real Run & StartStream tests using a self-contained stub executable in TempDir (0 CU).
	testExecRunnerEndToEnd(t)
}

func testExecRunnerEndToEnd(t *testing.T) {
	t.Helper()
	stubDir := t.TempDir()
	stubSrc := filepath.Join(stubDir, "main.go")
	stubCode := `package main
import (
	"fmt"
	"io"
	"os"
	"strings"
)
func main() {
	args := os.Args[1:]
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "printenv HOME") {
		fmt.Println("/home/wslstub")
		return
	}
	if strings.Contains(joined, "wslpath -u") {
		fmt.Println("/mnt/c/stubcfg.json")
		return
	}
	if strings.Contains(joined, "stream-echo") {
		b, _ := io.ReadAll(os.Stdin)
		fmt.Print("OUT:" + string(b))
		return
	}
	if strings.Contains(joined, "fail-me") {
		fmt.Fprintln(os.Stderr, "stub error")
		os.Exit(2)
	}
	fmt.Println(joined)
}
`
	if wErr := os.WriteFile(stubSrc, []byte(stubCode), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	fakeWSL := filepath.Join(stubDir, "wsl"+ext)
	buildCmd := exec.CommandContext(context.Background(), "go", "build", "-o", fakeWSL, stubSrc)
	if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
		t.Fatalf("build stub executable: %v\n%s", bErr, string(out))
	}

	// Windows mode ExecRunner path (probing HOME + wslpath -u + /usr/bin/env PATH=...).
	winRunner := &ExecRunner{
		GOOS: "windows",
		LookPath: func(name string) (string, error) {
			if name == "wsl.exe" {
				return fakeWSL, nil
			}
			return "", exec.ErrNotFound
		},
	}
	res, err := winRunner.Run(context.Background(), CommandSpec{
		Program:   "colab",
		Args:      []string{"--auth=adc", "--config", `C:\tmp\cfg.json`, "sessions"},
		Env:       map[string]string{"COLAB_CLI_REQUEST_TIMEOUT": "30"},
		NullStdin: true,
	})
	if err != nil {
		t.Fatalf("winRunner.Run err = %v", err)
	}
	if !strings.Contains(res.Stdout, "PATH=/home/wslstub/.local/bin:/usr/local/bin:/usr/bin:/bin") ||
		!strings.Contains(res.Stdout, "--config /mnt/c/stubcfg.json sessions") {
		t.Fatalf("winRunner stdout unexpected: %q", res.Stdout)
	}
	resInline, errInline := winRunner.Run(context.Background(), CommandSpec{
		Program:   "colab",
		Args:      []string{"--auth=adc", `--config=C:\tmp\cfg.json`, "sessions"},
		NullStdin: true,
	})
	if errInline != nil || !strings.Contains(resInline.Stdout, "--config=/mnt/c/stubcfg.json") {
		t.Fatalf("inline --config= run got (%+v, %v)", resInline, errInline)
	}

	// StartStream + stdin/stdout pipes + Wait on winRunner (both success and non-zero fail-me).
	st, err := winRunner.StartStream(context.Background(), CommandSpec{
		Program: "colab",
		Args:    []string{"stream-echo"},
	})
	if err != nil {
		t.Fatalf("winRunner.StartStream err = %v", err)
	}
	_, _ = io.WriteString(st.Stdin, "hello-wsl")
	_ = st.Stdin.Close()
	gotOut, _ := io.ReadAll(st.Stdout)
	_ = st.Stdout.Close()
	_, _ = io.Copy(io.Discard, st.Stderr)
	_ = st.Stderr.Close()
	code, waitErr := st.Wait()
	if waitErr != nil || code != 0 || string(gotOut) != "OUT:hello-wsl" {
		t.Fatalf("StartStream got code=%d waitErr=%v out=%q", code, waitErr, string(gotOut))
	}

	stFail, err := winRunner.StartStream(context.Background(), CommandSpec{
		Program:   "colab",
		Args:      []string{"fail-me"},
		NullStdin: true,
	})
	if err != nil {
		t.Fatalf("winRunner.StartStream fail-me err = %v", err)
	}
	_, _ = io.Copy(io.Discard, stFail.Stdout)
	_, _ = io.Copy(io.Discard, stFail.Stderr)
	if fCode, fErr := stFail.Wait(); fErr == nil || fCode != 2 {
		t.Fatalf("StartStream fail-me = (%d, %v), want (2, err)", fCode, fErr)
	}
	missingRunner := &ExecRunner{GOOS: "windows", LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}
	if _, mErr := missingRunner.Run(context.Background(), CommandSpec{Program: "colab", Args: []string{"status"}}); !errors.Is(mErr, ErrInfra) {
		t.Fatalf("expected ErrInfra when wsl.exe missing, got %v", mErr)
	}
	if _, mErr := missingRunner.StartStream(context.Background(), CommandSpec{Program: "colab", Args: []string{"status"}}); !errors.Is(mErr, ErrInfra) {
		t.Fatalf("expected ErrInfra when wsl.exe missing on StartStream, got %v", mErr)
	}

	// Non-zero exit capture.
	failRes, failErr := winRunner.Run(context.Background(), CommandSpec{
		Program:   "colab",
		Args:      []string{"fail-me"},
		NullStdin: true,
	})
	if failErr == nil || failRes.ExitCode != 2 || !strings.Contains(failRes.Stderr, "stub error") {
		t.Fatalf("fail-me got res=%+v err=%v", failRes, failErr)
	}

	// Linux mode ExecRunner path with custom LocalBinDir.
	if runtime.GOOS != "windows" {
		linuxBin := filepath.Join(stubDir, "colab")
		if cErr := os.WriteFile(linuxBin, nil, 0o755); cErr != nil {
			t.Fatal(cErr)
		}
		_ = os.Remove(linuxBin)
		if lErr := os.Rename(fakeWSL, linuxBin); lErr == nil {
			linRunner := &ExecRunner{GOOS: "linux", LocalBinDir: stubDir}
			lRes, lRunErr := linRunner.Run(context.Background(), CommandSpec{Program: "colab", Args: []string{"sessions"}, NullStdin: true})
			if lRunErr != nil || strings.TrimSpace(lRes.Stdout) != "sessions" {
				t.Fatalf("linRunner got (%+v, %v)", lRes, lRunErr)
			}
		}
	}
	if _, err := commandForAllowedBinary(context.Background(), "bash", nil); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for bash in commandForAllowedBinary, got %v", err)
	}
	for _, allowed := range []string{"colab", "printenv", "wslpath", "cat", "head", "g++", "nvcc"} {
		if _, cErr := commandForAllowedBinary(context.Background(), allowed, []string{"--version"}); cErr != nil {
			t.Fatalf("commandForAllowedBinary(%q) unexpected err = %v", allowed, cErr)
		}
	}
	if IsGPUAccelerator("cpu") || !IsGPUAccelerator("l4") || !IsGPUAccelerator("t4") {
		t.Fatal("IsGPUAccelerator mismatch")
	}
	if eff, warn, hErr := ResolveHighMemPolicy("cpu", "calc", 50_000_000_000, true); hErr != nil || !eff || warn != "" {
		t.Fatalf("cpu 50B --high-mem got (%v, %q, %v)", eff, warn, hErr)
	}
	if idx, raw, inl := findWindowsConfigArg(CommandSpec{Program: "colab", Args: []string{"--auth=adc", `--config=C:\tmp\c.json`, "status"}}); idx != 1 || raw != `C:\tmp\c.json` || !inl {
		t.Fatalf("inline --config= findWindowsConfigArg got (%d, %q, %v)", idx, raw, inl)
	}
	if pathFromEnv([]string{"A=1", "PATH=/bin:/usr/bin"}) != "/bin:/usr/bin" {
		t.Fatal("pathFromEnv mismatch")
	}
	linPrepare := &ExecRunner{GOOS: "linux", LocalBinDir: stubDir}
	if _, pErr := linPrepare.prepareCmd(context.Background(), CommandSpec{Program: "colab", Args: []string{"status"}}); pErr != nil {
		t.Fatalf("prepareCmd linux unexpected err = %v", pErr)
	}
	_ = NewDefaultRunner()

	// CommandError helpers + HTTP 400/403/404/412/429/502 + SSH/Auth + Client error paths.
	var nilCE *CommandError
	if nilCE.Error() != "" || nilCE.Unwrap() != nil || nilCE.Is(ErrInfra) {
		t.Fatal("nil CommandError mismatch")
	}
	for _, tc := range []struct {
		action string
		res    RunResult
		want   error
	}{
		{"new", RunResult{ExitCode: 1, Stderr: "TooManyAssignmentsError"}, ErrRateLimit},
		{"new", RunResult{ExitCode: 1, Stderr: "already-active-session"}, ErrRateLimit},
		{"new", RunResult{ExitCode: 1, Stderr: "HTTP 403 Forbidden"}, ErrAuth},
		{"new", RunResult{ExitCode: 1, Stderr: "HTTP 404 Not Found"}, ErrNotFound},
		{"new", RunResult{ExitCode: 1, Stderr: "bad gateway"}, ErrInfra},
		{"new", RunResult{ExitCode: 1, Stderr: "unsupported key type"}, ErrInfra},
		{"new", RunResult{ExitCode: 1, Stderr: "invalid_grant"}, ErrAuth},
		{"ssh", RunResult{ExitCode: 1, Stderr: "websocket handshake failed"}, ErrSSH},
		{"status", RunResult{ExitCode: 0, Stderr: "failed to refresh credentials"}, ErrAuth},
		{"status", RunResult{ExitCode: 0, Stderr: "harmless notice"}, nil},
		{"new", RunResult{ExitCode: 1, Stdout: "msg-out", Stderr: "msg-err"}, ErrInfra},
	} {
		got := ClassifyCommandError(tc.action, tc.res, func() error {
			if tc.res.ExitCode == 0 {
				return nil
			}
			return errors.New("exit 1")
		}())
		if tc.want == nil && got != nil {
			t.Fatalf("expected nil error for %+v, got %v", tc, got)
		}
		if tc.want != nil && !errors.Is(got, tc.want) {
			t.Fatalf("ClassifyCommandError(%+v) = %v, want %v", tc, got, tc.want)
		}
	}

	mrErr := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			return RunResult{ExitCode: 1, Stderr: "HTTP 502 Bad Gateway"}, errors.New("exit 1")
		},
	}
	errClient := NewClient(mrErr, "")
	if _, err := errClient.Version(context.Background()); !errors.Is(err, ErrInfra) {
		t.Fatalf("Version err = %v", err)
	}
	if _, err := errClient.Whoami(context.Background()); !errors.Is(err, ErrInfra) {
		t.Fatalf("Whoami err = %v", err)
	}
	if _, err := errClient.Sessions(context.Background()); !errors.Is(err, ErrInfra) {
		t.Fatalf("Sessions err = %v", err)
	}
	if _, err := errClient.Status(context.Background()); !errors.Is(err, ErrInfra) {
		t.Fatalf("Status err = %v", err)
	}
	if _, err := errClient.Usage(context.Background()); !errors.Is(err, ErrInfra) {
		t.Fatalf("Usage err = %v", err)
	}
	if err := errClient.StopSession(context.Background(), "s1"); !errors.Is(err, ErrInfra) {
		t.Fatalf("StopSession err = %v", err)
	}
	if _, err := errClient.StopAll(context.Background()); !errors.Is(err, ErrInfra) {
		t.Fatalf("StopAll err = %v", err)
	}
	if _, err := errClient.SSHRun(context.Background(), "", "uname"); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("SSHRun empty session err = %v", err)
	}
	if _, err := errClient.SSHStream(context.Background(), "s1", true); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("SSHStream empty cmd err = %v", err)
	}
	if NewClient(nil, "").runner() == nil {
		t.Fatal("NewClient(nil).runner() returned nil")
	}
	// StopAll zero sessions & remaining orphan error branch.
	mrEmpty := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			return RunResult{Stdout: "[colab] No active sessions found on server.\n"}, nil
		},
	}
	if saEmpty, saErr := NewClient(mrEmpty, "").StopAll(context.Background()); saErr != nil || len(saEmpty.Remaining) != 0 {
		t.Fatalf("StopAll empty = (%+v, %v)", saEmpty, saErr)
	}
	mrStuckOrphan := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.HasSuffix(joined, " sessions") {
				return RunResult{Stdout: "[?] ep-stuck | Hardware: CPU\n"}, nil
			}
			if strings.Contains(joined, " stop -s ep-stuck") {
				return RunResult{ExitCode: 1, Stderr: "HTTP 502 Bad Gateway"}, errors.New("exit 1")
			}
			return RunResult{}, nil
		},
	}
	if saStuck, saStuckErr := NewClient(mrStuckOrphan, "").StopAll(context.Background()); !errors.Is(saStuckErr, ErrInfra) || len(saStuck.Remaining) != 1 {
		t.Fatalf("StopAll stuck orphan = (%+v, %v)", saStuck, saStuckErr)
	}
	// NewSession CPU + high-mem + empty session error + StopSession empty session error.
	mrCPUHM := &mockRunner{}
	cHM := NewClient(mrCPUHM, "")
	if nErr := cHM.NewSession(context.Background(), NewSessionOptions{Session: "cpu-hm", Accelerator: "cpu", HighMem: true}); nErr != nil {
		t.Fatalf("NewSession CPU high-mem err = %v", nErr)
	}
	if cHM.NewSession(context.Background(), NewSessionOptions{Accelerator: "cpu"}) == nil {
		t.Fatal("expected error for empty session in NewSession")
	}
	if !errors.Is(cHM.StopSession(context.Background(), ""), ErrInvalidCommand) {
		t.Fatal("expected ErrInvalidCommand for empty session in StopSession")
	}
	// Helper boundary branches for parse & runner.
	if isWindowsPath("") || isWindowsPath("/posix/cfg.json") || !isWindowsPath(`sub\cfg.json`) {
		t.Fatal("isWindowsPath edge mismatch")
	}
	if isValidEnvKey("") || isValidEnvKey("1BAD") || isValidEnvKey("BAD-KEY") || !isValidEnvKey("VALID_1") {
		t.Fatal("isValidEnvKey edge mismatch")
	}
	if (&ExecRunner{}).localBinDir() == "" {
		t.Fatal("default localBinDir should not be empty")
	}
	if _, uErr := ParseUsage("Usage rate: bad\n"); !errors.Is(uErr, ErrParse) {
		t.Fatalf("expected ErrParse on invalid Usage line, got %v", uErr)
	}
	if _, _, hErr := ResolveHighMemPolicy("cpu", "calc", 1_000, false); hErr != nil {
		t.Fatalf("cpu calc 1000 high-mem err = %v", hErr)
	}
	if err := cHM.NewSession(context.Background(), NewSessionOptions{Session: "bad-gpu", Accelerator: "v5e1"}); !errors.Is(err, ErrTPUForbidden) {
		t.Fatalf("expected ErrTPUForbidden in NewSession, got %v", err)
	}
	if !errors.Is((&CommandError{Kind: ErrAuth}).Unwrap(), ErrAuth) || (&CommandError{Kind: ErrAuth}).Error() == "" || (&CommandError{}).Error() == "" || IsHTTP503(errors.New("plain")) {
		t.Fatal("CommandError helper methods mismatch")
	}
	if IsTPUAccelerator("") {
		t.Fatal("IsTPUAccelerator(\"\") must be false")
	}
	if _, _, hErr := ResolveHighMemPolicy("unknown", "calc", 10, false); !errors.Is(hErr, ErrInvalidCommand) {
		t.Fatalf("ResolveHighMemPolicy unknown = %v", hErr)
	}
	if eff, _, hErr := ResolveHighMemPolicy("", "calc", 10, true); hErr != nil || eff {
		t.Fatalf("ResolveHighMemPolicy empty = (%v, %v)", eff, hErr)
	}
	if _, _, bErr := BuildInvocation("linux", "", CommandSpec{Program: ""}); !errors.Is(bErr, ErrInvalidCommand) {
		t.Fatalf("BuildInvocation empty program = %v", bErr)
	}
	if _, _, bErr := BuildInvocation("linux", "", CommandSpec{Program: "bash"}); !errors.Is(bErr, ErrInvalidCommand) {
		t.Fatalf("BuildInvocation banned program = %v", bErr)
	}
	emptyBinDir := t.TempDir()
	linMissing := &ExecRunner{GOOS: "linux", LocalBinDir: emptyBinDir}
	if _, sErr := linMissing.StartStream(context.Background(), CommandSpec{
		Program: "colab",
		Args:    []string{"status"},
		Env:     map[string]string{"PATH": emptyBinDir},
	}); sErr == nil {
		t.Fatal("expected StartStream start failure for missing linux binary")
	}
	ctxDL, cancelDL := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelDL()
	if envMap := NewClient(&mockRunner{}, "").requestEnv(ctxDL); envMap["COLAB_CLI_REQUEST_TIMEOUT"] == "" {
		t.Fatalf("expected COLAB_CLI_REQUEST_TIMEOUT in requestEnv, got %v", envMap)
	}
	mrStopAllFail := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.HasSuffix(joined, " sessions") {
				return RunResult{Stdout: "[s1] ep-1 | Hardware: L4\n"}, nil
			}
			return RunResult{ExitCode: 1, Stderr: "HTTP 502 Bad Gateway"}, errors.New("exit 1")
		},
	}
	if _, saErr := NewClient(mrStopAllFail, "").StopAll(context.Background()); !errors.Is(saErr, ErrInfra) {
		t.Fatalf("expected ErrInfra when stop --all fails, got %v", saErr)
	}
	if _, exc := CheckWallClockBudget(0, 10, 10, 1); exc {
		t.Fatal("elapsed=0 must not exceed budget")
	}
	if _, exc := CheckWallClockBudget(time.Second, 0, 0, 1); exc {
		t.Fatal("rate=0 must not exceed budget")
	}
	if proj, exc := CheckWallClockBudget(time.Hour, 13.10, 13.10, 1.0); !exc || proj < 13.0 {
		t.Fatalf("1h @ 13.10 CU/h must exceed 1.0, got (%v, %v)", proj, exc)
	}
	if _, err := BuildColabArgs("", "ssh", "--timeout", "10s", "s1"); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("BuildColabArgs ssh --timeout must reject with ErrInvalidCommand, got %v", err)
	}
	if _, err := BuildColabArgs("", "ssh", "--timeout=10s", "s1"); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("BuildColabArgs ssh --timeout= must reject with ErrInvalidCommand, got %v", err)
	}
	if _, err := BuildColabArgs("", ""); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("BuildColabArgs empty subcmd must reject, got %v", err)
	}
	if _, err := BuildColabArgs("", "-flag"); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("BuildColabArgs flag before subcmd must reject, got %v", err)
	}
	if _, err := NormalizeCLIAccelerator("v5e1", false, false); !errors.Is(err, ErrTPUForbidden) {
		t.Fatalf("NormalizeCLIAccelerator(v5e1) must reject with ErrTPUForbidden, got %v", err)
	}
	if cErr := cHM.NewSession(context.Background(), NewSessionOptions{Session: "   ", Accelerator: "l4"}); !errors.Is(cErr, ErrInvalidCommand) {
		t.Fatalf("NewSession whitespace name got %v", cErr)
	}
	if aErr := cHM.NewSession(context.Background(), NewSessionOptions{Session: "a100-hm", Accelerator: "a100"}); aErr != nil {
		t.Fatalf("NewSession a100-hm err = %v", aErr)
	}
}

func TestDeployValidationErrors(t *testing.T) {
	t.Parallel()

	fPath := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := NewClient(&mockRunner{}, "")
	for _, opts := range []RemoteBuildOptions{
		{RepoRoot: t.TempDir()},
		{Session: "s1"},
		{Session: "s1", RepoRoot: filepath.Join(t.TempDir(), "missing")},
		{Session: "s1", RepoRoot: fPath},
		{Session: "s1", RepoRoot: t.TempDir(), RemotePath: "rel/bad"},
	} {
		if _, err := DeployRemoteCUDABuild(context.Background(), c, opts); err == nil {
			t.Fatalf("expected DeployRemoteCUDABuild rejection for %+v", opts)
		}
	}
	if _, err := computeLocalFileSHA256(t.TempDir()); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand hashing dir, got %v", err)
	}
	merged := mergeEnv([]string{"NOEQUALS", "PATH=/a", "FOO=1"}, "/loc", map[string]string{"PATH": "/b", "FOO": "2", "BAR": "3"})
	if pathFromEnv(merged) == "" || len(merged) < 3 {
		t.Fatalf("mergeEnv unexpected: %v", merged)
	}
	if _, lErr := lookPathInEnv("colab", ""); lErr == nil {
		t.Fatal("expected ErrNotFound for empty PATH")
	}
	if _, err := commandForAllowedBinary(context.Background(), "bash", nil); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for bash, got %v", err)
	}
	if p, a, bErr := BuildInvocation("windows", "", CommandSpec{Program: "printenv", Args: []string{"HOME"}}); bErr != nil || p != "wsl.exe" || len(a) != 3 {
		t.Fatalf("BuildInvocation printenv windows got (%q, %v, %v)", p, a, bErr)
	}
	if _, _, bErr := BuildInvocation("windows", "", CommandSpec{Program: "colab"}); !errors.Is(bErr, ErrInfra) {
		t.Fatalf("BuildInvocation missing wslHome got %v, want ErrInfra", bErr)
	}
	if p, a, bErr := BuildInvocation("windows", "/home/u", CommandSpec{Program: "colab", Env: map[string]string{"PATH": "/opt/bin", "FOO": "1"}}); bErr != nil || p != "wsl.exe" || len(a) < 5 {
		t.Fatalf("BuildInvocation colab env got (%q, %v, %v)", p, a, bErr)
	}
	if sErr := streamBinaryAtomic(context.Background(), c, "s1", filepath.Join(t.TempDir(), "missing"), "/tmp/fibcpugpu/bin"); sErr == nil {
		t.Fatal("expected streamBinaryAtomic error for missing local file")
	}
	if sErr := streamBinaryAtomic(context.Background(), c, "s1", fPath, "rel/bad"); !errors.Is(sErr, ErrInvalidCommand) {
		t.Fatalf("expected streamBinaryAtomic invalid remote path error, got %v", sErr)
	}
	nilStreamClient := NewClient(&mockRunner{streamFn: func(context.Context, CommandSpec) (*Stream, error) { return &Stream{}, nil }}, "")
	if sErr := streamReaderOverSSH(context.Background(), nilStreamClient, "s1", strings.NewReader("x"), "dd"); !errors.Is(sErr, ErrSSH) {
		t.Fatalf("expected ErrSSH on incomplete deploy stream handle, got %v", sErr)
	}
	for _, failCmd := range []string{"mkdir", "chmod"} {
		fc := failCmd
		mrCmdFail := &mockRunner{
			runFn: func(_ context.Context, spec CommandSpec) (RunResult, error) {
				if strings.Contains(strings.Join(spec.Args, " "), fc) {
					return RunResult{ExitCode: 1}, errors.New("ssh cmd fail")
				}
				return RunResult{}, nil
			},
			streamFn: func(context.Context, CommandSpec) (*Stream, error) {
				return &Stream{
					Stdin:  nopWriteCloser{},
					Stdout: io.NopCloser(strings.NewReader("")),
					Stderr: io.NopCloser(strings.NewReader("")),
					Wait:   func() (int, error) { return 0, nil },
				}, nil
			},
		}
		if sErr := streamBinaryAtomic(context.Background(), NewClient(mrCmdFail, ""), "s1", fPath, "/tmp/fibcpugpu/b"); sErr == nil {
			t.Fatalf("expected streamBinaryAtomic fail at %s", fc)
		}
	}
	closeStreamPipes(nil)
	if _, maj := parseDriverVersion(""); maj != 0 {
		t.Fatal("empty driver version should have major 0")
	}
	if _, maj := parseDriverVersion("bad.1"); maj != 0 {
		t.Fatal("non-numeric driver version should have major 0")
	}
	if parseGLIBCVersion("") != "" || isGLIBCAtLeast239("") || isGLIBCAtLeast239("bad") || isGLIBCAtLeast239("2.bad") || !isGLIBCAtLeast239("3.0") {
		t.Fatal("GLIBC helper edge mismatch")
	}
}

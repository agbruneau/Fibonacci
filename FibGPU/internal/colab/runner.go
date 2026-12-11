package colab

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultRequestTimeout caps individual HTTP provisioning and CLI API requests.
	DefaultRequestTimeout = 120 * time.Second
	defaultCmdWaitDelay   = 5 * time.Second
	maxCapturedStderrSize = 64 * 1024
)

type limitedBuffer struct {
	buf bytes.Buffer
	cap int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.cap - l.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = l.buf.Write(p)
		} else {
			_, _ = l.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

// CommandSpec describes a subprocess invocation to execute locally or inside WSL.
type CommandSpec struct {
	Program   string
	Args      []string
	Env       map[string]string
	Stdin     io.Reader
	NullStdin bool
}

// RunResult holds the exit status and captured standard streams of a completed command.
type RunResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// Stream provides live pipe handles for a running colab/SSH process.
// Callers must drain Stdout and Stderr before calling Wait.
type Stream struct {
	Stdout io.ReadCloser
	Stdin  io.WriteCloser
	Stderr io.ReadCloser
	Wait   func() (int, error)
}

// CommandRunner executes subprocesses either synchronously or as live byte streams.
type CommandRunner interface {
	Run(ctx context.Context, spec CommandSpec) (RunResult, error)
	StartStream(ctx context.Context, spec CommandSpec) (*Stream, error)
}

// ExecRunner is the default CommandRunner using WSL bash on Windows and direct execution on Linux/WSL.
type ExecRunner struct {
	GOOS        string
	LocalBinDir string
}

// NewDefaultRunner returns an ExecRunner configured for the current host OS.
func NewDefaultRunner() *ExecRunner {
	return &ExecRunner{GOOS: runtime.GOOS}
}

func (r *ExecRunner) effectiveGOOS() string {
	if r != nil && r.GOOS != "" {
		return r.GOOS
	}
	return runtime.GOOS
}

func (r *ExecRunner) localBinDir() string {
	if r != nil && r.LocalBinDir != "" {
		return r.LocalBinDir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "bin")
}

// BuildInvocation converts a CommandSpec into an OS-specific executable and argument list.
// On Windows it delegates to `wsl -e bash -lc ...` with safe POSIX quoting and ~/.local/bin on PATH.
func BuildInvocation(goos string, spec CommandSpec) (program string, args []string) {
	if goos == "windows" {
		return "wsl", []string{"-e", "bash", "-lc", buildWSLScript(spec)}
	}
	return spec.Program, slices.Clone(spec.Args)
}

func buildWSLScript(spec CommandSpec) string {
	var b strings.Builder
	b.WriteString(`export PATH="$HOME/.local/bin:$PATH"; `)

	if len(spec.Env) > 0 {
		keys := make([]string, 0, len(spec.Env))
		for k := range spec.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !isValidEnvKey(k) {
				continue
			}
			b.WriteString("export ")
			b.WriteString(k)
			b.WriteByte('=')
			b.WriteString(shellQuote(spec.Env[k]))
			b.WriteString("; ")
		}
	}

	cfgIdx, cfgWinPath, cfgInline := findWindowsConfigArg(spec)
	if cfgIdx >= 0 {
		b.WriteString(`_fibgpu_cfg="$(wslpath -u `)
		b.WriteString(shellQuote(cfgWinPath))
		b.WriteString(` </dev/null)" || exit $?; `)
	}

	b.WriteString("exec ")
	b.WriteString(shellQuote(spec.Program))
	for i, a := range spec.Args {
		b.WriteByte(' ')
		switch {
		case i == cfgIdx && cfgInline:
			b.WriteString(`'--config='"$_fibgpu_cfg"`)
		case i == cfgIdx:
			b.WriteString(`"$_fibgpu_cfg"`)
		default:
			b.WriteString(shellQuote(a))
		}
	}
	if spec.NullStdin {
		b.WriteString(" </dev/null")
	}
	return b.String()
}

func findWindowsConfigArg(spec CommandSpec) (argIdx int, rawPath string, inlineFlag bool) {
	if spec.Program != "colab" {
		return -1, "", false
	}
	for i := 0; i < len(spec.Args); i++ {
		arg := spec.Args[i]
		if arg == "--" || !strings.HasPrefix(arg, "-") {
			break
		}
		if arg == "--config" {
			if i+1 < len(spec.Args) && isWindowsPath(spec.Args[i+1]) {
				return i + 1, spec.Args[i+1], false
			}
			i++
			continue
		}
		if val, ok := strings.CutPrefix(arg, "--config="); ok {
			if isWindowsPath(val) {
				return i, val, true
			}
			continue
		}
		if arg == "--auth" {
			i++
		}
	}
	return -1, "", false
}

func isWindowsPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") {
		return false
	}
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		return true
	}
	return strings.ContainsRune(p, '\\')
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isValidEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		isAlpha := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// Run executes spec to completion and captures its stdout, stderr, and exit code.
func (r *ExecRunner) Run(ctx context.Context, spec CommandSpec) (RunResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd, err := r.prepareCmd(ctx, spec)
	if err != nil {
		return RunResult{}, err
	}

	var outBuf bytes.Buffer
	errBuf := limitedBuffer{cap: maxCapturedStderrSize}
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if !spec.NullStdin && spec.Stdin != nil {
		cmd.Stdin = spec.Stdin
	}

	runErr := cmd.Run()
	res := RunResult{
		Stdout: outBuf.String(),
		Stderr: errBuf.buf.String(),
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return res, ctxErr
		}
		return res, runErr
	}
	return res, nil
}

// StartStream launches spec with live stdin, stdout, and stderr pipes.
func (r *ExecRunner) StartStream(ctx context.Context, spec CommandSpec) (*Stream, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd, err := r.prepareCmd(ctx, spec)
	if err != nil {
		return nil, err
	}

	var stdinPipe io.WriteCloser
	if !spec.NullStdin {
		stdinPipe, err = cmd.StdinPipe()
		if err != nil {
			return nil, fmt.Errorf("%w: open stdin pipe: %w", ErrInfra, err)
		}
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		if stdinPipe != nil {
			_ = stdinPipe.Close()
		}
		return nil, fmt.Errorf("%w: open stdout pipe: %w", ErrInfra, err)
	}

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		if stdinPipe != nil {
			_ = stdinPipe.Close()
		}
		_ = stdoutPipe.Close()
		return nil, fmt.Errorf("%w: open stderr pipe: %w", ErrInfra, err)
	}

	if startErr := cmd.Start(); startErr != nil {
		if stdinPipe != nil {
			_ = stdinPipe.Close()
		}
		_ = stdoutPipe.Close()
		_ = stderrPipe.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, startErr
	}

	return &Stream{
		Stdout: stdoutPipe,
		Stdin:  stdinPipe,
		Stderr: stderrPipe,
		Wait: func() (int, error) {
			waitErr := cmd.Wait()
			exitCode := 0
			if waitErr != nil {
				var exitErr *exec.ExitError
				if errors.As(waitErr, &exitErr) {
					exitCode = exitErr.ExitCode()
				}
				if ctxErr := ctx.Err(); ctxErr != nil {
					return exitCode, ctxErr
				}
				return exitCode, waitErr
			}
			return 0, nil
		},
	}, nil
}

func (r *ExecRunner) prepareCmd(ctx context.Context, spec CommandSpec) (*exec.Cmd, error) {
	goos := r.effectiveGOOS()
	bin, args := BuildInvocation(goos, spec)
	cmd, err := commandForAllowedBinary(ctx, bin, args)
	if err != nil {
		return nil, err
	}
	cmd.WaitDelay = defaultCmdWaitDelay
	if goos != "windows" {
		cmd.Env = mergeEnv(os.Environ(), r.localBinDir(), spec.Env)
		if resolved, lpErr := lookPathInEnv(bin, pathFromEnv(cmd.Env)); lpErr == nil {
			cmd.Path = resolved
			cmd.Err = nil
		} else {
			cmd.Err = lpErr
		}
	}
	return cmd, nil
}

func commandForAllowedBinary(ctx context.Context, bin string, args []string) (*exec.Cmd, error) {
	switch bin {
	case "wsl":
		return exec.CommandContext(ctx, "wsl", args...), nil
	case "colab":
		return exec.CommandContext(ctx, "colab", args...), nil
	case "bash":
		return exec.CommandContext(ctx, "bash", args...), nil
	case "gcc":
		return exec.CommandContext(ctx, "gcc", args...), nil
	case "nvcc":
		return exec.CommandContext(ctx, "nvcc", args...), nil
	case "cmd.exe":
		return exec.CommandContext(ctx, "cmd.exe", args...), nil
	case "wslpath":
		return exec.CommandContext(ctx, "wslpath", args...), nil
	case "uvx":
		return exec.CommandContext(ctx, "uvx", args...), nil
	case "uvx.exe":
		return exec.CommandContext(ctx, "uvx.exe", args...), nil
	default:
		return nil, fmt.Errorf("%w: unsupported executable %q", ErrInvalidCommand, bin)
	}
}

func mergeEnv(base []string, localBinDir string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides)+1)
	pathVal := ""
	hasPath := false
	for _, entry := range base {
		k, v, hasEq := strings.Cut(entry, "=")
		if !hasEq {
			continue
		}
		if k == "PATH" {
			pathVal = v
			hasPath = true
			continue
		}
		if _, overridden := overrides[k]; overridden {
			continue
		}
		out = append(out, entry)
	}
	if overridePath, ok := overrides["PATH"]; ok {
		pathVal = overridePath
		hasPath = true
	}
	if localBinDir != "" {
		if pathVal == "" {
			pathVal = localBinDir
		} else if !pathContainsDir(pathVal, localBinDir) {
			pathVal = localBinDir + string(os.PathListSeparator) + pathVal
		}
		hasPath = true
	}
	if hasPath {
		out = append(out, "PATH="+pathVal)
	}
	if len(overrides) > 0 {
		keys := make([]string, 0, len(overrides))
		for k := range overrides {
			if k == "PATH" {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, k+"="+overrides[k])
		}
	}
	return out
}

func pathFromEnv(env []string) string {
	for _, entry := range env {
		if v, ok := strings.CutPrefix(entry, "PATH="); ok {
			return v
		}
	}
	return ""
}

func lookPathInEnv(bin, pathVal string) (string, error) {
	for dir := range strings.SplitSeq(pathVal, string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, bin)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return candidate, nil
	}
	return "", &exec.Error{Name: bin, Err: exec.ErrNotFound}
}

func pathContainsDir(pathVal, dir string) bool {
	for elem := range strings.SplitSeq(pathVal, string(os.PathListSeparator)) {
		if elem == dir {
			return true
		}
	}
	return false
}

// BuildColabArgs constructs argument slices for google-colab-cli, guaranteeing that
// --auth=adc and optional --config PATH appear before the subcommand and that
// --timeout is never passed to `colab ssh` (EXT-02).
func BuildColabArgs(colabConfig string, subcmdArgs ...string) ([]string, error) {
	if len(subcmdArgs) == 0 || strings.TrimSpace(subcmdArgs[0]) == "" {
		return nil, fmt.Errorf("%w: missing colab subcommand", ErrInvalidCommand)
	}
	subcmd := subcmdArgs[0]
	if strings.HasPrefix(subcmd, "-") {
		return nil, fmt.Errorf("%w: subcommand must precede subcommand flags, got %q", ErrInvalidCommand, subcmd)
	}

	if subcmd == "ssh" {
		if err := rejectTimeoutFlagOnSSH(subcmdArgs[1:]); err != nil {
			return nil, err
		}
	}

	args := make([]string, 0, 3+len(subcmdArgs))
	args = append(args, "--auth=adc")
	if colabConfig != "" {
		args = append(args, "--config", colabConfig)
	}
	args = append(args, subcmdArgs...)
	return args, nil
}

func rejectTimeoutFlagOnSSH(sshArgs []string) error {
	for _, a := range sshArgs {
		if a == "--" {
			break
		}
		if a == "--timeout" || strings.HasPrefix(a, "--timeout=") {
			return fmt.Errorf("%w: --timeout is not supported by colab ssh; use Go context timeout and COLAB_CLI_REQUEST_TIMEOUT", ErrInvalidCommand)
		}
	}
	return nil
}

// NewSessionOptions configures `colab --auth=adc new`.
type NewSessionOptions struct {
	Session     string
	Accelerator string
	HighMem     bool
}

// Client wraps google-colab-cli operations behind CommandRunner.
type Client struct {
	Runner         CommandRunner
	ColabConfig    string
	RequestTimeout time.Duration
}

// NewClient constructs a Client using runner (or NewDefaultRunner if nil).
func NewClient(runner CommandRunner, colabConfig string) *Client {
	if runner == nil {
		runner = NewDefaultRunner()
	}
	return &Client{
		Runner:         runner,
		ColabConfig:    colabConfig,
		RequestTimeout: DefaultRequestTimeout,
	}
}

func (c *Client) runner() CommandRunner {
	if c != nil && c.Runner != nil {
		return c.Runner
	}
	return NewDefaultRunner()
}

func (c *Client) requestEnv(ctx context.Context) map[string]string {
	timeout := c.RequestTimeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok {
			if rem := time.Until(deadline); rem > 0 && rem < timeout {
				timeout = rem
			}
		}
	}
	secs := math.Max(1, math.Ceil(timeout.Seconds()))
	return map[string]string{
		"COLAB_CLI_REQUEST_TIMEOUT": strconv.FormatInt(int64(secs), 10),
	}
}

func (c *Client) runColab(ctx context.Context, action string, subcmdArgs ...string) (RunResult, error) {
	args, err := BuildColabArgs(c.ColabConfig, subcmdArgs...)
	if err != nil {
		return RunResult{}, err
	}
	res, runErr := c.runner().Run(ctx, CommandSpec{
		Program:   "colab",
		Args:      args,
		Env:       c.requestEnv(ctx),
		NullStdin: true,
	})
	if cErr := ClassifyCommandError(action, res, runErr); cErr != nil {
		return res, cErr
	}
	return res, nil
}

// Version queries `colab version` without requiring ADC credentials.
func (c *Client) Version(ctx context.Context) (string, error) {
	res, runErr := c.runner().Run(ctx, CommandSpec{
		Program:   "colab",
		Args:      []string{"version"},
		NullStdin: true,
	})
	if cErr := ClassifyCommandError("version", res, runErr); cErr != nil {
		return "", cErr
	}
	return ParseVersion(res.Stdout)
}

// Whoami queries `colab --auth=adc whoami` and returns identity and scopes.
func (c *Client) Whoami(ctx context.Context) (WhoamiInfo, error) {
	res, err := c.runColab(ctx, "whoami", "whoami")
	if err != nil {
		return WhoamiInfo{}, err
	}
	return ParseWhoami(res.Stdout)
}

// Sessions lists active server-side sessions and orphan [?] endpoints via `colab --auth=adc sessions`.
func (c *Client) Sessions(ctx context.Context) ([]SessionInfo, error) {
	res, err := c.runColab(ctx, "sessions", "sessions")
	if err != nil {
		return nil, err
	}
	return ParseSessions(res.Stdout)
}

// Status combines `colab --auth=adc sessions` and `colab --auth=adc status` (0 CU) in parallel.
func (c *Client) Status(ctx context.Context) ([]SessionInfo, error) {
	var (
		serverSessions []SessionInfo
		sessionsErr    error
		statusRes      RunResult
		statusErr      error
		wg             sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		serverSessions, sessionsErr = c.Sessions(ctx)
	}()
	go func() {
		defer wg.Done()
		statusRes, statusErr = c.runColab(ctx, "status", "status")
	}()
	wg.Wait()

	if sessionsErr != nil {
		return nil, sessionsErr
	}
	if statusErr != nil {
		return nil, statusErr
	}
	localStatus, err := ParseStatus(statusRes.Stdout)
	if err != nil {
		return nil, err
	}
	return MergeSessionsAndStatus(serverSessions, localStatus), nil
}

// Usage returns the account CU balance, hourly rate, and active assignments count (0 CU).
func (c *Client) Usage(ctx context.Context) (UsageInfo, error) {
	res, err := c.runColab(ctx, "usage", "usage")
	if err != nil {
		return UsageInfo{}, err
	}
	return ParseUsage(res.Stdout)
}

// NewSession allocates a Colab runtime using `colab --auth=adc new -s <name>`.
func (c *Client) NewSession(ctx context.Context, opts NewSessionOptions) error {
	if strings.TrimSpace(opts.Session) == "" {
		return fmt.Errorf("%w: session name is required for colab new", ErrInvalidCommand)
	}
	args := []string{"new", "-s", opts.Session}
	if opts.Accelerator != "" && opts.Accelerator != "cpu" {
		args = append(args, "--gpu", opts.Accelerator)
	}
	if opts.HighMem {
		args = append(args, "--high-mem")
	}
	_, err := c.runColab(ctx, "new", args...)
	return err
}

// StopSession terminates a named session or orphan endpoint using `colab --auth=adc stop -s <target>`.
func (c *Client) StopSession(ctx context.Context, nameOrEndpoint string) error {
	if strings.TrimSpace(nameOrEndpoint) == "" {
		return fmt.Errorf("%w: session name or endpoint is required for stop", ErrInvalidCommand)
	}
	_, err := c.runColab(ctx, "stop", "stop", "-s", nameOrEndpoint)
	return err
}

// StopAllResult reports sessions stopped and any remaining sessions after cleanup.
type StopAllResult struct {
	Stopped   []string
	Remaining []string
}

// StopAll stops all locally tracked sessions (`stop --all`), stops each remaining
// orphan `[?]` endpoint individually (`stop -s <endpoint>`), and verifies `sessions` is empty.
func (c *Client) StopAll(ctx context.Context) (StopAllResult, error) {
	before, err := c.Sessions(ctx)
	if err != nil {
		return StopAllResult{}, err
	}
	if _, stopErr := c.runColab(ctx, "stop", "stop", "--all"); stopErr != nil {
		return StopAllResult{}, stopErr
	}
	afterAll, err := c.Sessions(ctx)
	if err != nil {
		return StopAllResult{}, err
	}

	stopped := stoppedTargets(before, afterAll)
	stoppedOrphans, stopOrphanErr := c.stopOrphans(ctx, afterAll)
	stopped = append(stopped, stoppedOrphans...)

	finalSessions, err := c.Sessions(ctx)
	if err != nil {
		return StopAllResult{Stopped: stopped}, err
	}

	remaining := make([]string, 0, len(finalSessions))
	for i := range finalSessions {
		remaining = append(remaining, finalSessions[i].StopTarget())
	}
	res := StopAllResult{Stopped: stopped, Remaining: remaining}
	if len(remaining) == 0 {
		return res, nil
	}
	if stopOrphanErr != nil {
		return res, fmt.Errorf("%w: %d session(s) remain active: %w", ErrInfra, len(remaining), stopOrphanErr)
	}
	return res, fmt.Errorf("%w: %d session(s) remain active after stop-all", ErrInfra, len(remaining))
}

func stoppedTargets(before, after []SessionInfo) []string {
	remainingSet := make(map[string]struct{}, len(after))
	for i := range after {
		remainingSet[after[i].StopTarget()] = struct{}{}
	}
	stopped := make([]string, 0, len(before))
	for i := range before {
		target := before[i].StopTarget()
		if _, stillThere := remainingSet[target]; !stillThere {
			stopped = append(stopped, target)
		}
	}
	return stopped
}

func (c *Client) stopOrphans(ctx context.Context, sessions []SessionInfo) ([]string, error) {
	var stopped []string
	var firstErr error
	for i := range sessions {
		if !sessions[i].Orphan {
			continue
		}
		target := sessions[i].StopTarget()
		if sErr := c.StopSession(ctx, target); sErr != nil {
			if !IsSessionNotFound(sErr) && firstErr == nil {
				firstErr = sErr
			}
			continue
		}
		stopped = append(stopped, target)
	}
	return stopped, firstErr
}

// SSHRun executes a stateless shell command on session over SSH with </dev/null attached.
func (c *Client) SSHRun(ctx context.Context, session string, remoteCmd ...string) (RunResult, error) {
	args, err := buildSSHCommandArgs(c.ColabConfig, session, remoteCmd...)
	if err != nil {
		return RunResult{}, err
	}
	res, runErr := c.runner().Run(ctx, CommandSpec{
		Program:   "colab",
		Args:      args,
		Env:       c.requestEnv(ctx),
		NullStdin: true,
	})
	if cErr := ClassifyCommandError("ssh", res, runErr); cErr != nil {
		return res, cErr
	}
	return res, nil
}

// SSHStream starts a byte-exact non-PTY SSH stream to session.
// When nullStdin is true, </dev/null is attached and Stream.Stdin is nil.
func (c *Client) SSHStream(ctx context.Context, session string, nullStdin bool, remoteCmd ...string) (*Stream, error) {
	args, err := buildSSHCommandArgs(c.ColabConfig, session, remoteCmd...)
	if err != nil {
		return nil, err
	}
	return c.runner().StartStream(ctx, CommandSpec{
		Program:   "colab",
		Args:      args,
		Env:       c.requestEnv(ctx),
		NullStdin: nullStdin,
	})
}

// Exec runs `colab --auth=adc exec -s <session> --timeout <timeoutSec>` (supports 0 for no limit).
func (c *Client) Exec(ctx context.Context, session string, timeoutSec int, extraArgs ...string) (RunResult, error) {
	if strings.TrimSpace(session) == "" {
		return RunResult{}, fmt.Errorf("%w: session name is required for exec", ErrInvalidCommand)
	}
	if timeoutSec < 0 {
		return RunResult{}, fmt.Errorf("%w: exec timeout must be >= 0", ErrInvalidCommand)
	}
	cmdArgs := make([]string, 0, 5+len(extraArgs))
	cmdArgs = append(cmdArgs, "exec", "-s", session, "--timeout", strconv.Itoa(timeoutSec))
	cmdArgs = append(cmdArgs, extraArgs...)
	return c.runColab(ctx, "exec", cmdArgs...)
}

func buildSSHCommandArgs(colabConfig, session string, remoteCmd ...string) ([]string, error) {
	if strings.TrimSpace(session) == "" {
		return nil, fmt.Errorf("%w: session name is required for ssh", ErrInvalidCommand)
	}
	if len(remoteCmd) == 0 {
		return nil, fmt.Errorf("%w: remote command is required for non-interactive ssh", ErrInvalidCommand)
	}
	subArgs := make([]string, 0, 4+len(remoteCmd))
	subArgs = append(subArgs, "ssh", "-s", session, "--")
	subArgs = append(subArgs, remoteCmd...)
	return BuildColabArgs(colabConfig, subArgs...)
}

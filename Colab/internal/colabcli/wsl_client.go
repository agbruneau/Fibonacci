package colabcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type cmdRunFunc func(ctx context.Context, bin string, args []string) (stdout, stderr string, rc int, err error)

type assignEnvContextKey struct{}

type assignEnvOverride struct {
	retries *int
}

func withAssignRetries(ctx context.Context, retries *int) context.Context {
	if retries == nil {
		return ctx
	}
	v := max(0, *retries)
	return context.WithValue(ctx, assignEnvContextKey{}, assignEnvOverride{retries: &v})
}

func assignRetriesFromContext(ctx context.Context) (int, bool) {
	if ctx == nil {
		return 0, false
	}
	ov, ok := ctx.Value(assignEnvContextKey{}).(assignEnvOverride)
	if !ok || ov.retries == nil {
		return 0, false
	}
	return *ov.retries, true
}

// WSLClientConfig configures WSLClient construction.
type WSLClientConfig struct {
	ColabBin   string
	AuthMode   string
	ConfigPath string
	GOOS       string
	RunFn      cmdRunFunc
	SleepFn    func(context.Context, time.Duration) error
}

// WSLClient implements Client by invoking google-colab-cli directly on Linux
// or via `wsl.exe -e <abs_colab>` on Windows with zero shell interpolation.
type WSLClient struct {
	colabBin   string
	authMode   string
	configPath string
	goos       string
	runFn      cmdRunFunc
	sleepFn    func(context.Context, time.Duration) error
}

// NewWSLClient constructs a real google-colab-cli transport resolving the
// colab binary without any shell invocation (SEC-EXEC-01, C1).
func NewWSLClient(ctx context.Context, cfg WSLClientConfig) (*WSLClient, error) {
	goos := cfg.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	runFn := cfg.RunFn
	if runFn == nil {
		runFn = defaultExecRunner
	}
	sleepFn := cfg.SleepFn
	if sleepFn == nil {
		sleepFn = sleepWithContext
	}
	authMode := strings.TrimSpace(cfg.AuthMode)
	if authMode == "" {
		authMode = "adc"
	}

	colabBin := strings.TrimSpace(cfg.ColabBin)
	if colabBin == "" {
		colabBin = strings.TrimSpace(os.Getenv("FIBCOLAB_COLAB_BIN"))
	}
	if colabBin == "" {
		var err error
		colabBin, err = ResolveColabBin(ctx, goos, runFn)
		if err != nil {
			return nil, err
		}
	}
	if err := validateColabBinPath(colabBin); err != nil {
		return nil, err
	}

	return &WSLClient{
		colabBin:   colabBin,
		authMode:   authMode,
		configPath: strings.TrimSpace(cfg.ConfigPath),
		goos:       goos,
		runFn:      runFn,
		sleepFn:    sleepFn,
	}, nil
}

// ResolveColabBin locates the absolute path of `colab` without invoking any shell:
// on Windows via `wsl.exe -e /usr/bin/printenv HOME` + `wsl.exe -e /usr/bin/test -x`,
// and on Linux via direct os.Stat over standard install locations.
func ResolveColabBin(ctx context.Context, goos string, runFn cmdRunFunc) (string, error) {
	if runFn == nil {
		runFn = defaultExecRunner
	}
	if goos == "windows" {
		homeOut, _, rc, err := runFn(ctx, "wsl.exe", []string{"-e", "/usr/bin/printenv", "HOME"})
		if err != nil || rc != 0 {
			return "", fmt.Errorf("%w: could not resolve WSL HOME via /usr/bin/printenv: %v", ErrColabNotFound, err)
		}
		home := strings.TrimSpace(homeOut)
		candidates := []string{
			home + "/.local/bin/colab",
			"/usr/local/bin/colab",
			"/usr/bin/colab",
		}
		for _, cand := range candidates {
			if cand == "/.local/bin/colab" {
				continue
			}
			_, _, trc, terr := runFn(ctx, "wsl.exe", []string{"-e", "/usr/bin/test", "-x", cand})
			if terr == nil && trc == 0 {
				return cand, nil
			}
		}
		return "", fmt.Errorf("%w: checked %v in WSL2 (set FIBCOLAB_COLAB_BIN to override)", ErrColabNotFound, candidates)
	}

	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", "colab"),
		"/usr/local/bin/colab",
		"/usr/bin/colab",
	}
	for _, cand := range candidates {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return cand, nil
		}
	}
	if found, err := exec.LookPath("colab"); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("%w: checked %v and PATH (set FIBCOLAB_COLAB_BIN to override)", ErrColabNotFound, candidates)
}

func validateColabBinPath(p string) error {
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, " \t\r\n;|&$`") {
		return fmt.Errorf("%w: invalid colab binary path %q", ErrColabNotFound, p)
	}
	return nil
}

// BinaryPath returns the resolved absolute POSIX path of `colab`.
func (c *WSLClient) BinaryPath() string {
	return c.colabBin
}

func (c *WSLClient) invokeColab(ctx context.Context, subArgs ...string) (stdout, stderr string, rc int, err error) {
	globalArgs := make([]string, 0, len(subArgs)+5)
	globalArgs = append(globalArgs, "--auth="+c.authMode)
	if c.configPath != "" {
		globalArgs = append(globalArgs, "--config", c.configPath)
	}
	globalArgs = append(globalArgs, subArgs...)

	if c.goos == "windows" {
		wslArgs := make([]string, 0, len(globalArgs)+2)
		wslArgs = append(wslArgs, "-e", c.colabBin)
		wslArgs = append(wslArgs, globalArgs...)
		return c.runFn(ctx, "wsl.exe", wslArgs)
	}
	return c.runFn(ctx, c.colabBin, globalArgs)
}

// Version queries `colab version` (v0.8.1 rejects --version).
func (c *WSLClient) Version(ctx context.Context) (string, error) {
	stdout, stderr, rc, err := c.invokeColab(ctx, "version")
	if err != nil {
		return "", err
	}
	if rc != 0 {
		return "", ClassifyCLIError(rc, stdout, stderr)
	}
	return ParseVersionOutput(stdout), nil
}

// WhoAmI queries `colab whoami` (0 CU).
func (c *WSLClient) WhoAmI(ctx context.Context) (*WhoAmIResult, error) {
	stdout, stderr, rc, err := c.invokeColab(ctx, "whoami")
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		return nil, ClassifyCLIError(rc, stdout, stderr)
	}
	return ParseWhoAmIOutput(stdout), nil
}

// Usage queries `colab usage` (0 CU read-only).
func (c *WSLClient) Usage(ctx context.Context) (*UsageResult, error) {
	stdout, stderr, rc, err := c.invokeColab(ctx, "usage")
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		return nil, ClassifyCLIError(rc, stdout, stderr)
	}
	return ParseUsageOutput(stdout), nil
}

// Sessions queries `colab sessions` (0 CU).
func (c *WSLClient) Sessions(ctx context.Context) ([]SessionInfo, error) {
	stdout, stderr, rc, err := c.invokeColab(ctx, "sessions")
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		return nil, ClassifyCLIError(rc, stdout, stderr)
	}
	return ParseSessionsOutput(stdout), nil
}

// Status queries `colab status -s <session>` (0 CU).
func (c *WSLClient) Status(ctx context.Context, session string) (*SessionInfo, error) {
	args := []string{"status"}
	if session != "" {
		args = append(args, "-s", session)
	}
	stdout, stderr, rc, err := c.invokeColab(ctx, args...)
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		return nil, ClassifyCLIError(rc, stdout, stderr)
	}
	parsed := ParseSessionsOutput(stdout)
	if len(parsed) == 0 {
		return nil, fmt.Errorf("%w: session %q not reported by status", ErrSessionNotFound, session)
	}
	return &parsed[0], nil
}

// NewSession allocates a Colab VM via `colab new -s <name> [--gpu <tier>] [--high-mem]`.
// Single-shape accelerators (L4, G4, H100) omit --high-mem to avoid HTTP 400
// on google-colab-cli 0.8.1.
func (c *WSLClient) NewSession(ctx context.Context, opts NewSessionOptions) (*SessionInfo, error) {
	args := []string{"new", "-s", opts.SessionName}
	if opts.GPUTier != "" && !strings.EqualFold(opts.GPUTier, "none") {
		args = append(args, "--gpu", opts.GPUTier)
	}
	if opts.HighMem && SupportsHighMem(opts.GPUTier) {
		args = append(args, "--high-mem")
	}
	callCtx := withAssignRetries(ctx, opts.AssignRetries)
	stdout, stderr, rc, err := c.invokeColab(callCtx, args...)
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		return nil, ClassifyCLIError(rc, stdout, stderr)
	}
	if info, stErr := c.Status(ctx, opts.SessionName); stErr == nil && info != nil {
		return info, nil
	}
	return &SessionInfo{
		Name:     opts.SessionName,
		Endpoint: ParseEndpointFromOutput(stdout),
		Hardware: opts.GPUTier,
	}, nil
}

// StopSession terminates a session or server endpoint with 3-attempt backoff (1s/3s/7s).
func (c *WSLClient) StopSession(ctx context.Context, sessionOrEndpoint string) error {
	backoffs := []time.Duration{1 * time.Second, 3 * time.Second, 7 * time.Second}
	var lastErr error
	for attempt := range len(backoffs) {
		stdout, stderr, rc, err := c.invokeColab(ctx, "stop", "-s", sessionOrEndpoint)
		if err == nil && rc == 0 {
			return nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = ClassifyCLIError(rc, stdout, stderr)
			if errors.Is(lastErr, ErrSessionNotFound) {
				return nil
			}
		}
		if attempt+1 < len(backoffs) {
			if sErr := c.sleepFn(ctx, backoffs[attempt]); sErr != nil {
				return lastErr
			}
		}
	}
	return lastErr
}

// SessionURL retrieves the attachable browser URL via `colab url -s <session>`.
func (c *WSLClient) SessionURL(ctx context.Context, session string) (string, error) {
	stdout, stderr, rc, err := c.invokeColab(ctx, "url", "-s", session)
	if err != nil {
		return "", err
	}
	if rc != 0 {
		return "", ClassifyCLIError(rc, stdout, stderr)
	}
	return ParseURLOutput(stdout)
}

// ExportLog exports the session execution log via `colab log -s <session> -o <localPath>`.
func (c *WSLClient) ExportLog(ctx context.Context, session, localPath string) error {
	targetPath, err := c.hostPathForColab(localPath)
	if err != nil {
		return err
	}
	stdout, stderr, rc, err := c.invokeColab(ctx, "log", "-s", session, "-o", targetPath)
	if err != nil {
		return err
	}
	if rc != 0 {
		return ClassifyCLIError(rc, stdout, stderr)
	}
	return nil
}

// Upload transfers a local file to remotePath via `colab upload -s <session>`.
func (c *WSLClient) Upload(ctx context.Context, session, localPath, remotePath string) error {
	srcPath, err := c.hostPathForColab(localPath)
	if err != nil {
		return err
	}
	stdout, stderr, rc, err := c.invokeColab(ctx, "upload", "-s", session, srcPath, remotePath)
	if err != nil {
		return err
	}
	if rc != 0 {
		return ClassifyCLIError(rc, stdout, stderr)
	}
	return nil
}

// Download fetches remotePath into a staging file, verifies it fits within
// maxBytes using io.LimitReader, and atomically publishes it to localPath.
func (c *WSLClient) Download(ctx context.Context, session, remotePath, localPath string, maxBytes int64) error {
	absLocal, err := filepath.Abs(localPath)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absLocal)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return mkErr
	}
	stageFile, err := os.CreateTemp(dir, ".fibcolab-dl-*.tmp")
	if err != nil {
		return err
	}
	stagePath := stageFile.Name()
	_ = stageFile.Close()
	defer func() { _ = os.Remove(stagePath) }()

	colabDst, err := c.hostPathForColab(stagePath)
	if err != nil {
		return err
	}
	stdout, stderr, rc, err := c.invokeColab(ctx, "download", "-s", session, remotePath, colabDst)
	if err != nil {
		return err
	}
	if rc != 0 {
		return ClassifyCLIError(rc, stdout, stderr)
	}
	return copyBoundedAtomic(stagePath, absLocal, maxBytes)
}

func copyBoundedAtomic(srcPath, dstPath string, maxBytes int64) error {
	root, err := os.OpenRoot(filepath.Dir(srcPath))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	in, err := root.Open(filepath.Base(srcPath))
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.CreateTemp(filepath.Dir(dstPath), ".fibcolab-pub-*.tmp")
	if err != nil {
		return err
	}
	outPath := out.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(outPath)
		}
	}()

	var reader io.Reader = in
	if maxBytes > 0 {
		reader = io.LimitReader(in, maxBytes+1)
	}
	n, err := io.Copy(out, reader)
	if err != nil {
		_ = out.Close()
		return err
	}
	if maxBytes > 0 && n > maxBytes {
		_ = out.Close()
		return fmt.Errorf("%w: remote file exceeded %d bytes", ErrDownloadLimitExceeded, maxBytes)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(outPath, dstPath); err != nil {
		return err
	}
	published = true
	return nil
}

// RunSSH executes argv on an existing Colab session via `colab ssh -s <session> -- <argv...>`.
// On HTTP 429, it automatically retries once with `--force`.
func (c *WSLClient) RunSSH(ctx context.Context, session string, argv []string) (*ExecResult, error) {
	args := make([]string, 0, len(argv)+4)
	args = append(args, "ssh", "-s", session, "--")
	args = append(args, argv...)

	stdout, stderr, rc, err := c.invokeColab(ctx, args...)
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		classified := ClassifyCLIError(rc, stdout, stderr)
		if errors.Is(classified, ErrRateLimited) {
			forceArgs := make([]string, 0, len(argv)+5)
			forceArgs = append(forceArgs, "ssh", "--force", "-s", session, "--")
			forceArgs = append(forceArgs, argv...)
			stdout, stderr, rc, err = c.invokeColab(ctx, forceArgs...)
			if err != nil {
				return nil, err
			}
			if rc != 0 {
				retryErr := ClassifyCLIError(rc, stdout, stderr)
				if errors.Is(retryErr, ErrRateLimited) || errors.Is(retryErr, ErrSSHUnavailable) || errors.Is(retryErr, ErrSessionNotFound) {
					return &ExecResult{ExitCode: rc, Stdout: stdout, Stderr: stderr}, retryErr
				}
			}
		} else if errors.Is(classified, ErrSSHUnavailable) || errors.Is(classified, ErrSessionNotFound) || errors.Is(classified, ErrAuthRequired) {
			return &ExecResult{ExitCode: rc, Stdout: stdout, Stderr: stderr}, classified
		}
	}
	return &ExecResult{ExitCode: rc, Stdout: stdout, Stderr: stderr}, nil
}

const controlExecAttemptTimeout = 45 * time.Second

func isFastControlExecOp(op string) bool {
	switch op {
	case "probe", "write_secret", "purge":
		return true
	default:
		return false
	}
}

// RunExec executes the embedded stdlib remote_agent.py via
// `colab exec -s <session> --timeout <0|30> --env FIBCOLAB_SPEC_B64=<b64> --file <agent.py>`.
// Idempotent fast control operations (probe, write_secret, purge) use a bounded
// 45s per-attempt deadline and retry once on dropped/stalled Jupyter WebSockets.
func (c *WSLClient) RunExec(ctx context.Context, session string, spec AgentSpec) (*AgentResponse, error) {
	specB64, err := EncodeAgentSpec(spec)
	if err != nil {
		return nil, err
	}
	tmpAgent, err := os.CreateTemp("", "fibcolab-agent-*.py")
	if err != nil {
		return nil, err
	}
	agentPath := tmpAgent.Name()
	defer func() { _ = os.Remove(agentPath) }()

	if _, wErr := tmpAgent.Write(remoteAgentScript); wErr != nil {
		_ = tmpAgent.Close()
		return nil, wErr
	}
	if cErr := tmpAgent.Close(); cErr != nil {
		return nil, cErr
	}
	colabAgentPath, err := c.hostPathForColab(agentPath)
	if err != nil {
		return nil, err
	}

	fastControl := isFastControlExecOp(spec.Op)
	timeoutArg := "0"
	maxAttempts := 1
	if fastControl {
		timeoutArg = "30"
		maxAttempts = 2
	}

	var lastErr error
	for attempt := range maxAttempts {
		callCtx := ctx
		var cancel context.CancelFunc
		if fastControl {
			callCtx, cancel = context.WithTimeout(ctx, controlExecAttemptTimeout)
		}
		stdout, stderr, rc, runErr := c.invokeColab(
			callCtx,
			"exec",
			"-s", session,
			"--timeout", timeoutArg,
			"--env", "FIBCOLAB_SPEC_B64="+specB64,
			"--file", colabAgentPath,
		)
		attemptTimedOut := cancel != nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		if cancel != nil {
			cancel()
		}

		resp, stepErr := decodeRunExecOutcome(stdout, stderr, rc, runErr, attemptTimedOut)
		if stepErr == nil {
			return resp, nil
		}
		lastErr = stepErr
		if !shouldRetryControlExec(ctx, fastControl, attempt, maxAttempts, stepErr) {
			return nil, lastErr
		}
		if sErr := c.sleepFn(ctx, 1*time.Second); sErr != nil {
			return nil, lastErr
		}
	}
	return nil, lastErr
}

func decodeRunExecOutcome(stdout, stderr string, rc int, runErr error, attemptTimedOut bool) (*AgentResponse, error) {
	if runErr != nil {
		if attemptTimedOut {
			return nil, fmt.Errorf("%w: colab exec timed out waiting for kernel reply", ErrTransport)
		}
		return nil, runErr
	}
	if rc != 0 {
		if resp, pErr := ParseAgentResponse(stdout); pErr == nil {
			return resp, nil
		}
		return nil, ClassifyCLIError(rc, stdout, stderr)
	}
	return ParseAgentResponse(stdout)
}

func shouldRetryControlExec(parentCtx context.Context, fastControl bool, attempt, maxAttempts int, err error) bool {
	if !fastControl || attempt+1 >= maxAttempts || parentCtx.Err() != nil {
		return false
	}
	return errors.Is(err, ErrTransport) || errors.Is(err, context.DeadlineExceeded)
}

func (c *WSLClient) hostPathForColab(localPath string) (string, error) {
	if c.goos == "windows" {
		return ToWSLPath(localPath)
	}
	return filepath.Abs(localPath)
}

func defaultExecRunner(ctx context.Context, bin string, args []string) (stdout, stderr string, rc int, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var retriesOverride *int
	if r, ok := assignRetriesFromContext(ctx); ok {
		retriesOverride = &r
	}
	isWSL := strings.EqualFold(filepath.Base(bin), "wsl.exe")
	cmd.Env = buildColabExecEnv(os.Environ(), isWSL, retriesOverride)
	cmd.Stdin = bytes.NewReader(nil)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if runErr == nil {
		return outBuf.String(), errBuf.String(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode(), nil
	}
	return outBuf.String(), errBuf.String(), -1, runErr
}

// buildColabExecEnv configures google-colab-cli's HTTP assign retry loop and
// request timeout, and registers those variables in WSLENV on Windows so
// wsl.exe forwards them into the Linux guest instead of dropping them.
func buildColabExecEnv(env []string, isWSL bool, retriesOverride *int) []string {
	out := make([]string, 0, len(env)+4)
	var hasRetries, hasBackoff, hasTimeout bool
	wslEnvIdx := -1

	for _, kv := range env {
		switch {
		case strings.HasPrefix(kv, "COLAB_CLI_ASSIGN_RETRIES="):
			if retriesOverride != nil {
				continue
			}
			hasRetries = true
		case strings.HasPrefix(kv, "COLAB_CLI_RETRY_BACKOFF="):
			hasBackoff = true
		case strings.HasPrefix(kv, "COLAB_CLI_REQUEST_TIMEOUT="):
			hasTimeout = true
		case isWSL && hasEnvKeyFold(kv, "WSLENV"):
			wslEnvIdx = len(out)
		}
		out = append(out, kv)
	}

	if retriesOverride != nil {
		out = append(out, "COLAB_CLI_ASSIGN_RETRIES="+strconv.Itoa(*retriesOverride))
	} else if !hasRetries {
		out = append(out, "COLAB_CLI_ASSIGN_RETRIES=1")
	}
	if !hasBackoff {
		out = append(out, "COLAB_CLI_RETRY_BACKOFF=5")
	}
	if !hasTimeout {
		out = append(out, "COLAB_CLI_REQUEST_TIMEOUT=120")
	}
	if isWSL {
		required := []string{
			"COLAB_CLI_ASSIGN_RETRIES",
			"COLAB_CLI_RETRY_BACKOFF",
			"COLAB_CLI_REQUEST_TIMEOUT",
		}
		if wslEnvIdx >= 0 {
			_, val, _ := strings.Cut(out[wslEnvIdx], "=")
			out[wslEnvIdx] = "WSLENV=" + mergeWSLEnvValue(val, required)
		} else {
			out = append(out, "WSLENV="+strings.Join(required, ":"))
		}
	}
	return out
}

func hasEnvKeyFold(kv, key string) bool {
	k, _, ok := strings.Cut(kv, "=")
	return ok && strings.EqualFold(k, key)
}

func mergeWSLEnvValue(existing string, required []string) string {
	var parts []string
	seen := make(map[string]bool)
	for tok := range strings.SplitSeq(existing, ":") {
		t := strings.TrimSpace(tok)
		if t == "" {
			continue
		}
		name, _, _ := strings.Cut(t, "/")
		seen[strings.ToUpper(name)] = true
		parts = append(parts, t)
	}
	for _, req := range required {
		if !seen[strings.ToUpper(req)] {
			parts = append(parts, req)
			seen[strings.ToUpper(req)] = true
		}
	}
	return strings.Join(parts, ":")
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

package adapters

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

//go:embed embedded/wsl_supervisor.py
var wslSupervisorScript string

// ProcessMode selects teardown supervision strategy (D3).
type ProcessMode int

const (
	// ProcessModeLocal runs a native local engine under a Windows Job Object or POSIX pgid.
	ProcessModeLocal ProcessMode = iota
	// ProcessModeWSLSupervised runs a WSL2 engine inside wsl_supervisor.py with stdin EOF watchdog.
	ProcessModeWSLSupervised
	// ProcessModeColabCooperative runs fibcolab with CTRL_BREAK_EVENT / SIGINT + 35s grace.
	ProcessModeColabCooperative
)

// ColabGracePeriod is the cooperative shutdown grace period allowing fibcolab
// SessionLease (colab stop with retries) to terminate remote VMs cleanly.
const ColabGracePeriod = 35 * time.Second

// DefaultWSLGracePeriod is the default SIGTERM-to-SIGKILL grace window used by wsl_supervisor.py.
const DefaultWSLGracePeriod = 5 * time.Second

// WSLSupervisorOuterMargin gives wsl_supervisor.py extra headroom beyond its
// inner grace period to send SIGKILL and run safe_cleanup before hard kill.
const WSLSupervisorOuterMargin = 3 * time.Second

const (
	minWSLGracePeriod = 1 * time.Second
	maxWSLGracePeriod = 120 * time.Second
)

func clampWSLGracePeriod(d time.Duration) time.Duration {
	if d <= 0 {
		return DefaultWSLGracePeriod
	}
	if d < minWSLGracePeriod {
		return minWSLGracePeriod
	}
	if d > maxWSLGracePeriod {
		return maxWSLGracePeriod
	}
	return d
}

// WSLSupervisorScript returns the embedded Python stdlib WSL2 supervisor script.
func WSLSupervisorScript() string {
	return wslSupervisorScript
}

// ProcessSpec describes one direct black-box subprocess invocation (zero shell).
type ProcessSpec struct {
	Bin            string
	Args           []string
	Mode           ProcessMode
	EnsureWSLDirs  []string
	CleanupWSLDirs []string
	GracePeriod    time.Duration
	ExtraEnv       []string
	CaptureStdout  bool
	OnStdoutLine   func(line string)
	OnStderrLine   func(line string)
	WSLBinary      string
}

// ProcessResult holds captured bounded stdout/stderr and exit code from RunProcess.
type ProcessResult struct {
	Stdout   []byte
	Stderr   string
	Logs     []string
	ExitCode int
	Err      error
}

// ProcessExecutor runs a ProcessSpec and returns its ProcessResult.
type ProcessExecutor func(ctx context.Context, spec ProcessSpec) ProcessResult

// BuildWSLSupervisedCommand builds argv for wsl.exe -e /usr/bin/python3 -I -c <script> ...
func BuildWSLSupervisedCommand(wslBin, targetBin string, targetArgs, cleanupDirs []string, gracePeriod time.Duration) (bin string, args []string) {
	return buildWSLSupervisedCommandWithEnsure(wslBin, targetBin, targetArgs, nil, cleanupDirs, gracePeriod)
}

func buildWSLSupervisedCommandWithEnsure(wslBin, targetBin string, targetArgs, ensureDirs, cleanupDirs []string, gracePeriod time.Duration) (bin string, args []string) {
	if wslBin == "" {
		wslBin = "wsl.exe"
	}
	innerGrace := clampWSLGracePeriod(gracePeriod)
	args = make([]string, 0, 10+len(ensureDirs)*2+len(cleanupDirs)*2+len(targetArgs))
	args = append(args, "-e", "/usr/bin/python3", "-I", "-c", wslSupervisorScript,
		"--grace-seconds", strconv.FormatFloat(innerGrace.Seconds(), 'f', 1, 64))
	for _, d := range ensureDirs {
		if d != "" {
			args = append(args, "--ensure-dir", d)
		}
	}
	for _, d := range cleanupDirs {
		if d != "" {
			args = append(args, "--cleanup-dir", d)
		}
	}
	args = append(args, "--", targetBin)
	args = append(args, targetArgs...)
	return wslBin, args
}

// BuildSanitizedEnv builds a clean subprocess environment from baseEnv using an
// explicit allowlist (plus Windows/CUDA runtime paths verified on host) while
// stripping FIBCALC_*, FIBTITAN_*, FIBCOLAB_* (except FIBCOLAB_COLAB_BIN and
// FIBCOLAB_SSH_BIN), NO_COLOR, CLICOLOR_FORCE, and Windows '=' drive-dir keys,
// merging extraEnv, and enforcing GOTOOLCHAIN=local.
func BuildSanitizedEnv(baseEnv, extraEnv []string) []string {
	out := make([]string, 0, len(baseEnv)+len(extraEnv)+1)
	indexByKey := make(map[string]int, len(baseEnv)+len(extraEnv)+1)

	setEntry := func(kv string) {
		if kv == "" || strings.HasPrefix(kv, "=") {
			return
		}
		key, _, hasEq := strings.Cut(kv, "=")
		if !hasEq || key == "" {
			return
		}
		upperKey := strings.ToUpper(key)
		if idx, exists := indexByKey[upperKey]; exists {
			out[idx] = kv
			return
		}
		indexByKey[upperKey] = len(out)
		out = append(out, kv)
	}

	for _, kv := range baseEnv {
		if kv == "" || strings.HasPrefix(kv, "=") {
			continue
		}
		key, _, hasEq := strings.Cut(kv, "=")
		if !hasEq || key == "" {
			continue
		}
		upperKey := strings.ToUpper(key)
		if isBlockedEngineEnvKey(upperKey) || !isAllowedBaseEnvKey(upperKey) {
			continue
		}
		setEntry(kv)
	}

	for _, kv := range extraEnv {
		setEntry(kv)
	}
	setEntry("GOTOOLCHAIN=local")
	return out
}

func isBlockedEngineEnvKey(upperKey string) bool {
	if upperKey == "FIBCOLAB_COLAB_BIN" || upperKey == "FIBCOLAB_SSH_BIN" {
		return false
	}
	if strings.HasPrefix(upperKey, "FIBCALC_") ||
		strings.HasPrefix(upperKey, "FIBTITAN_") ||
		strings.HasPrefix(upperKey, "FIBCOLAB_") {
		return true
	}
	return upperKey == "NO_COLOR" || upperKey == "CLICOLOR_FORCE"
}

func isAllowedBaseEnvKey(upperKey string) bool {
	switch upperKey {
	case "PATH", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT",
		"SYSTEMDRIVE", "PROGRAMDATA", "PROGRAMFILES", "PROGRAMFILES(X86)", "CUDA_PATH",
		"TEMP", "TMP", "TMPDIR",
		"USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA",
		"HOME", "USER", "LOGNAME",
		"LANG", "LC_ALL", "TZ",
		"NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE",
		"CUDA_VISIBLE_DEVICES", "LD_LIBRARY_PATH",
		"GOOGLE_APPLICATION_CREDENTIALS",
		"SSH_AUTH_SOCK",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY",
		"SSL_CERT_FILE", "WSLENV",
		"FIBCOLAB_COLAB_BIN", "FIBCOLAB_SSH_BIN":
		return true
	}
	return strings.HasPrefix(upperKey, "XDG_") ||
		strings.HasPrefix(upperKey, "CLOUDSDK_") ||
		strings.HasPrefix(upperKey, "GCLOUD_")
}

// RunProcess executes spec directly (no shell), enforcing OS-specific
// supervision, bounded output capture, and cooperative teardown.
func RunProcess(ctx context.Context, spec ProcessSpec) ProcessResult {
	// Use a dedicated child context so cooperative/supervised cancel can close stdin
	// (WSL) or deliver CTRL_BREAK_EVENT (Colab) before escalating to hard kill.
	procCtx, procCancel := context.WithCancel(context.Background())
	defer procCancel()

	var stdoutBuf limitedBuffer
	stdoutBuf.limit = MaxJSONOutputBytes
	stdoutWriter := NewLineCapWriter(spec.OnStdoutLine)
	stderrWriter := NewLineCapWriter(spec.OnStderrLine)

	cmd, stdinCloser, err := buildSupervisedCmd(procCtx, spec, &stdoutBuf, stdoutWriter, stderrWriter)
	if err != nil {
		return ProcessResult{ExitCode: -1, Err: err}
	}

	preJob, preErr := newPreallocatedJobObject()
	if preErr != nil {
		_, _ = fmt.Fprintf(stderrWriter, "[cockpit] process supervision prealloc failed: %v\n", preErr)
	}

	if startErr := cmd.Start(); startErr != nil {
		if preJob != nil {
			preJob.release()
		}
		if stdinCloser != nil {
			_ = stdinCloser.Close()
		}
		return ProcessResult{ExitCode: -1, Err: startErr}
	}

	jobTerminate, jobRelease := attachPreallocatedJob(preJob, cmd.Process.Pid, stderrWriter)

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	waitErr := awaitProcessWithCancel(ctx, cmd, spec, stdinCloser, jobTerminate, waitCh)
	if stdinCloser != nil {
		_ = stdinCloser.Close()
	}
	if jobRelease != nil {
		jobRelease()
	}
	stdoutWriter.Flush()
	stderrWriter.Flush()

	return ProcessResult{
		Stdout:   stdoutBuf.Bytes(),
		Stderr:   stderrWriter.Joined(),
		Logs:     mergeLogs(stdoutWriter.Lines(), stderrWriter.Lines()),
		ExitCode: extractExitCode(waitErr),
		Err:      waitErr,
	}
}

func buildSupervisedCmd(
	procCtx context.Context,
	spec ProcessSpec,
	stdoutBuf *limitedBuffer,
	stdoutWriter, stderrWriter *LineCapWriter,
) (*exec.Cmd, io.WriteCloser, error) {
	bin := spec.Bin
	args := spec.Args
	if spec.Mode == ProcessModeWSLSupervised {
		bin, args = buildWSLSupervisedCommandWithEnsure(spec.WSLBinary, spec.Bin, spec.Args, spec.EnsureWSLDirs, spec.CleanupWSLDirs, spec.GracePeriod)
	}

	cmd := exec.CommandContext(procCtx, bin, args...)
	cmd.Env = BuildSanitizedEnv(os.Environ(), spec.ExtraEnv)
	switch spec.Mode {
	case ProcessModeColabCooperative:
		configureColabProcess(cmd)
	default:
		configureLocalProcess(cmd)
	}

	var stdinCloser io.WriteCloser
	if spec.Mode == ProcessModeWSLSupervised {
		pipe, err := cmd.StdinPipe()
		if err != nil {
			return nil, nil, fmt.Errorf("adapters: stdin pipe: %w", err)
		}
		stdinCloser = pipe
	}

	if spec.CaptureStdout {
		cmd.Stdout = io.MultiWriter(stdoutBuf, stdoutWriter)
	} else {
		cmd.Stdout = stdoutWriter
	}
	cmd.Stderr = stderrWriter
	return cmd, stdinCloser, nil
}

func attachPreallocatedJob(preJob *localJob, pid int, stderrWriter io.Writer) (terminate, release func()) {
	if preJob == nil {
		return nil, nil
	}
	if attachErr := preJob.attach(pid); attachErr != nil {
		preJob.release()
		_, _ = fmt.Fprintf(stderrWriter, "[cockpit] process supervision attach failed: %v\n", attachErr)
		return nil, nil
	}
	return preJob.terminate, preJob.release
}

func awaitProcessWithCancel(
	ctx context.Context,
	cmd *exec.Cmd,
	spec ProcessSpec,
	stdinCloser io.WriteCloser,
	jobTerminate func(),
	waitCh <-chan error,
) error {
	select {
	case err := <-waitCh:
		return err
	case <-ctx.Done():
	}

	grace := spec.GracePeriod
	switch spec.Mode {
	case ProcessModeWSLSupervised:
		if stdinCloser != nil {
			_ = stdinCloser.Close()
		}
		grace = clampWSLGracePeriod(spec.GracePeriod) + WSLSupervisorOuterMargin
	case ProcessModeColabCooperative:
		if grace <= 0 {
			grace = ColabGracePeriod
		}
		if sigErr := signalColabBreak(cmd.Process.Pid); sigErr != nil {
			if jobTerminate != nil {
				jobTerminate()
			}
			_ = cmd.Process.Kill()
			return <-waitCh
		}
	default:
		if jobTerminate != nil {
			jobTerminate()
		}
		_ = cmd.Process.Kill()
		return <-waitCh
	}

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err := <-waitCh:
		return err
	case <-timer.C:
		if jobTerminate != nil {
			jobTerminate()
		}
		_ = cmd.Process.Kill()
		return <-waitCh
	}
}

func extractExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

func mergeLogs(stdoutLines, stderrLines []string) []string {
	out := make([]string, 0, len(stdoutLines)+len(stderrLines))
	out = append(out, stdoutLines...)
	out = append(out, stderrLines...)
	return out
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte {
	return b.buf.Bytes()
}

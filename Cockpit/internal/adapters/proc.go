package adapters

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os/exec"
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

// WSLSupervisorScript returns the embedded Python stdlib WSL2 supervisor script.
func WSLSupervisorScript() string {
	return wslSupervisorScript
}

// ProcessSpec describes one direct black-box subprocess invocation (zero shell).
type ProcessSpec struct {
	Bin            string
	Args           []string
	Mode           ProcessMode
	CleanupWSLDirs []string
	GracePeriod    time.Duration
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
func BuildWSLSupervisedCommand(wslBin, targetBin string, targetArgs, cleanupDirs []string) (bin string, args []string) {
	if wslBin == "" {
		wslBin = "wsl.exe"
	}
	args = make([]string, 0, 8+len(cleanupDirs)*2+len(targetArgs))
	args = append(args, "-e", "/usr/bin/python3", "-I", "-c", wslSupervisorScript)
	for _, d := range cleanupDirs {
		if d != "" {
			args = append(args, "--cleanup-dir", d)
		}
	}
	args = append(args, "--", targetBin)
	args = append(args, targetArgs...)
	return wslBin, args
}

// RunProcess executes spec directly (no shell), enforcing OS-specific
// supervision, bounded output capture, and cooperative teardown.
func RunProcess(ctx context.Context, spec ProcessSpec) ProcessResult {
	bin := spec.Bin
	args := spec.Args
	if spec.Mode == ProcessModeWSLSupervised {
		bin, args = BuildWSLSupervisedCommand(spec.WSLBinary, spec.Bin, spec.Args, spec.CleanupWSLDirs)
	}

	// Use a dedicated child context so cooperative/supervised cancel can close stdin
	// (WSL) or deliver CTRL_BREAK_EVENT (Colab) before escalating to hard kill.
	procCtx, procCancel := context.WithCancel(context.Background())
	defer procCancel()
	cmd := exec.CommandContext(procCtx, bin, args...)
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
			return ProcessResult{ExitCode: -1, Err: fmt.Errorf("adapters: stdin pipe: %w", err)}
		}
		stdinCloser = pipe
	}

	var stdoutBuf limitedBuffer
	stdoutBuf.limit = MaxJSONOutputBytes
	stdoutWriter := NewLineCapWriter(spec.OnStdoutLine)
	stderrWriter := NewLineCapWriter(spec.OnStderrLine)

	if spec.CaptureStdout {
		cmd.Stdout = io.MultiWriter(&stdoutBuf, stdoutWriter)
	} else {
		cmd.Stdout = stdoutWriter
	}
	cmd.Stderr = stderrWriter

	if err := cmd.Start(); err != nil {
		if stdinCloser != nil {
			_ = stdinCloser.Close()
		}
		return ProcessResult{ExitCode: -1, Err: err}
	}

	var jobTerminate, jobRelease func()
	if spec.Mode == ProcessModeLocal {
		if termFn, relFn, err := attachLocalJobObject(cmd.Process.Pid); err == nil {
			jobTerminate = termFn
			jobRelease = relFn
		}
	}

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

	exitCode := extractExitCode(waitErr)
	return ProcessResult{
		Stdout:   stdoutBuf.Bytes(),
		Stderr:   stderrWriter.Joined(),
		Logs:     mergeLogs(stdoutWriter.Lines(), stderrWriter.Lines()),
		ExitCode: exitCode,
		Err:      waitErr,
	}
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
		if grace <= 0 {
			grace = 6 * time.Second
		}
	case ProcessModeColabCooperative:
		if grace <= 0 {
			grace = ColabGracePeriod
		}
		if sigErr := signalColabBreak(cmd.Process.Pid); sigErr != nil {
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

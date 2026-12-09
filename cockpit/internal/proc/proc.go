package proc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Resource caps and graceful termination windows (DashboardPRD.md NFR-MEM-02, §4.6C).
const (
	DefaultMaxStderrBytes   = 32 * 1024 // 32 KiB
	DefaultMaxLines         = 4096
	DefaultMaxLogBytes      = 2 << 20 // 2 MiB
	DefaultLocalGracePeriod = 5 * time.Second
	DefaultColabGracePeriod = 30 * time.Second

	wslPGIDPrefix = "__COCKPIT_PGID__="
)

// CommandSpec describes a direct, shell-free subprocess invocation.
type CommandSpec struct {
	Bin         string
	Args        []string
	Dir         string
	Env         []string
	IsWSL       bool
	GracePeriod time.Duration
}

// ExecResult summarizes the execution of a streamed subprocess.
type ExecResult struct {
	ExitCode       int
	StderrTail     string
	Duration       time.Duration
	Canceled       bool
	TimedOut       bool
	TruncatedLines int
}

// LimitedBuffer captures up to maxBytes without ever returning a write error to the producer.
type LimitedBuffer struct {
	mu       sync.Mutex
	maxBytes int
	buf      []byte
	dropped  int64
}

// NewLimitedBuffer returns a bounded byte buffer defaulting to DefaultMaxStderrBytes (32 KiB).
func NewLimitedBuffer(maxBytes int) *LimitedBuffer {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxStderrBytes
	}
	return &LimitedBuffer{
		maxBytes: maxBytes,
		buf:      make([]byte, 0, min(maxBytes, 4096)),
	}
}

// Write appends as many bytes as fit within maxBytes and silently drops the overflow.
func (b *LimitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	rem := b.maxBytes - len(b.buf)
	if rem > 0 {
		take := min(rem, len(p))
		b.buf = append(b.buf, p[:take]...)
		if take < len(p) {
			b.dropped += int64(len(p) - take)
		}
	} else {
		b.dropped += int64(len(p))
	}
	return len(p), nil
}

// Bytes returns a copy of the retained bytes.
func (b *LimitedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, len(b.buf))
	copy(out, b.buf)
	return out
}

// String returns the retained bytes as a string.
func (b *LimitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// Truncated reports whether any written bytes were dropped.
func (b *LimitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dropped > 0
}

// DroppedBytes returns the number of dropped bytes.
func (b *LimitedBuffer) DroppedBytes() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dropped
}

// LineCapWriter splits incoming chunks into lines and delivers at most maxLines lines
// and maxBytes total bytes to onLine, counting all dropped lines accurately.
type LineCapWriter struct {
	mu          sync.Mutex
	maxLines    int
	maxBytes    int
	onLine      func(line string)
	pending     bytes.Buffer
	emittedLine int
	emittedByte int
	droppedLine int
	dropCurrent bool
}

// NewLineCapWriter returns a bounded line writer defaulting to 4,096 lines and 2 MiB.
func NewLineCapWriter(maxLines int, maxBytes int, onLine func(line string)) *LineCapWriter {
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxLogBytes
	}
	return &LineCapWriter{
		maxLines: maxLines,
		maxBytes: maxBytes,
		onLine:   onLine,
	}
}

// Write consumes p, emitting complete newline-delimited lines within the configured caps.
func (w *LineCapWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	rem := p
	for len(rem) > 0 {
		idx := bytes.IndexByte(rem, '\n')
		if idx < 0 {
			w.appendPendingLocked(rem)
			break
		}
		w.appendPendingLocked(rem[:idx])
		w.finishLineLocked()
		rem = rem[idx+1:]
	}
	return len(p), nil
}

// Flush emits any trailing partial line buffered without a terminating newline.
func (w *LineCapWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending.Len() > 0 || w.dropCurrent {
		w.finishLineLocked()
	}
}

func (w *LineCapWriter) appendPendingLocked(chunk []byte) {
	if w.dropCurrent {
		return
	}
	// Prevent unbounded growth on an adversarial line without newline.
	if w.pending.Len()+len(chunk) > w.maxBytes+1 {
		w.pending.Reset()
		w.dropCurrent = true
		return
	}
	_, _ = w.pending.Write(chunk)
}

func (w *LineCapWriter) finishLineLocked() {
	if w.dropCurrent {
		w.dropCurrent = false
		w.pending.Reset()
		w.droppedLine++
		return
	}
	raw := w.pending.Bytes()
	if len(raw) > 0 && raw[len(raw)-1] == '\r' {
		raw = raw[:len(raw)-1]
	}
	line := string(raw)
	w.pending.Reset()

	if w.emittedLine >= w.maxLines || w.emittedByte+len(line) > w.maxBytes {
		w.droppedLine++
		return
	}
	w.emittedLine++
	w.emittedByte += len(line)
	if w.onLine != nil {
		w.onLine(line)
	}
}

// Lines returns the number of emitted lines.
func (w *LineCapWriter) Lines() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.emittedLine
}

// Bytes returns the total number of bytes emitted across all delivered lines.
func (w *LineCapWriter) Bytes() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.emittedByte
}

// Dropped returns the number of dropped lines.
func (w *LineCapWriter) Dropped() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.droppedLine
}

// Truncated reports whether at least one line was dropped.
func (w *LineCapWriter) Truncated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.droppedLine > 0
}

// wslKillRunner and wslBypassWrapForTest are package-internal seams for deterministic WSL cancel tests.
var (
	wslKillRunner = func(ctx context.Context, args ...string) error {
		return exec.CommandContext(ctx, "wsl", args...).Run()
	}
	wslBypassWrapForTest = false
)

// BuildWSLWrappedArgs wraps a WSL command in a dedicated setsid process group that reports
// its Linux PGID on stderr before exec-ing the target argv without any string concatenation.
func BuildWSLWrappedArgs(spec CommandSpec) (string, []string) {
	innerBin := spec.Bin
	innerArgs := spec.Args
	baseBin := strings.ToLower(spec.Bin)
	if (baseBin == "wsl" || baseBin == "wsl.exe") && len(spec.Args) >= 2 && spec.Args[0] == "-e" {
		innerBin = spec.Args[1]
		innerArgs = spec.Args[2:]
	}

	// Fixed POSIX wrapper: setsid -w waits for the child in a new session/process group (PGID == $$),
	// prints the internal marker to stderr, then replaces itself with "$@" verbatim.
	const wrapperScript = `printf '%s%d\n' '` + wslPGIDPrefix + `' "$$" >&2; exec "$@"`
	args := make([]string, 0, 8+len(innerArgs))
	args = append(args, "-e", "setsid", "-w", "sh", "-c", wrapperScript, "_", innerBin)
	args = append(args, innerArgs...)
	return "wsl", args
}

// wslPGIDFilterReader intercepts a leading "__COCKPIT_PGID__=<pid>\n" line on stderr
// and forwards all remaining bytes untouched.
type wslPGIDFilterReader struct {
	br      *bufio.Reader
	checked bool
	pgid    *atomic.Int64
	prefix  []byte
}

func newWSLPGIDFilterReader(r io.Reader, pgid *atomic.Int64) *wslPGIDFilterReader {
	return &wslPGIDFilterReader{
		br:   bufio.NewReaderSize(r, 4096),
		pgid: pgid,
	}
}

func (f *wslPGIDFilterReader) Read(p []byte) (int, error) {
	if !f.checked {
		f.checked = true
		line, err := f.br.ReadString('\n')
		if strings.HasPrefix(line, wslPGIDPrefix) {
			rawID := strings.TrimSpace(strings.TrimPrefix(line, wslPGIDPrefix))
			if parsed, parseErr := strconv.ParseInt(rawID, 10, 64); parseErr == nil && parsed > 0 {
				f.pgid.Store(parsed)
			}
			// Drop marker line; if EOF happened on the marker line itself, return EOF.
			if err != nil && len(line) > 0 && !strings.HasSuffix(line, "\n") {
				return 0, err
			}
		} else if len(line) > 0 {
			f.prefix = []byte(line)
			if err != nil && !errors.Is(err, io.EOF) {
				n := copy(p, f.prefix)
				f.prefix = f.prefix[n:]
				return n, err
			}
		} else if err != nil {
			return 0, err
		}
	}

	if len(f.prefix) > 0 {
		n := copy(p, f.prefix)
		f.prefix = f.prefix[n:]
		return n, nil
	}
	return f.br.Read(p)
}

// RunStreamed executes spec directly (zero shell concatenation), reading stdout and stderr
// concurrently in two goroutines, draining stdout on early handler errors to avoid pipe
// deadlocks (RF-BE-01), and terminating the entire process tree cleanly on context cancellation
// (RF-BE-02).
func RunStreamed(
	ctx context.Context,
	spec CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (ExecResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ExecResult{
			ExitCode: -1,
			Canceled: errors.Is(err, context.Canceled),
			TimedOut: errors.Is(err, context.DeadlineExceeded),
		}, err
	}

	grace := spec.GracePeriod
	if grace <= 0 {
		grace = DefaultLocalGracePeriod
	}

	bin := spec.Bin
	args := spec.Args
	if spec.IsWSL && !wslBypassWrapForTest {
		bin, args = BuildWSLWrappedArgs(spec)
	}

	cmd := exec.Command(bin, args...)
	cmd.Dir = spec.Dir
	if len(spec.Env) > 0 {
		cmd.Env = spec.Env
	}
	configureProcessGroup(cmd)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return ExecResult{ExitCode: -1}, fmt.Errorf("proc: stdout pipe: %w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return ExecResult{ExitCode: -1}, fmt.Errorf("proc: stderr pipe: %w", err)
	}

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return ExecResult{ExitCode: -1, Duration: time.Since(start)}, fmt.Errorf("proc: start %q: %w", bin, err)
	}

	handle := attachProcessControl(cmd)
	defer handle.close()

	var wslPGID atomic.Int64
	doneCh := make(chan struct{})
	cancelDoneCh := make(chan struct{})

	go func() {
		defer close(cancelDoneCh)
		select {
		case <-doneCh:
			return
		case <-ctx.Done():
		}

		if spec.IsWSL {
			// Wait briefly for the leading PGID marker line if stderr is still flushing it.
			pgid := wslPGID.Load()
			if pgid == 0 {
				waitDeadline := time.Now().Add(min(grace, 50*time.Millisecond))
				for pgid == 0 && time.Now().Before(waitDeadline) {
					select {
					case <-doneCh:
						return
					case <-time.After(5 * time.Millisecond):
						pgid = wslPGID.Load()
					}
				}
			}
			if pgid > 0 {
				killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = wslKillRunner(killCtx, "-e", "kill", "-INT", fmt.Sprintf("-%d", pgid))
				killCancel()

				timer := time.NewTimer(grace)
				select {
				case <-doneCh:
					timer.Stop()
					return
				case <-timer.C:
				}

				killCtx2, killCancel2 := context.WithTimeout(context.Background(), 3*time.Second)
				_ = wslKillRunner(killCtx2, "-e", "kill", "-KILL", fmt.Sprintf("-%d", pgid))
				killCancel2()

				handle.forceKill()
				return
			}
		}

		handle.terminate(grace, doneCh)
	}()

	tail := NewLimitedBuffer(DefaultMaxStderrBytes)
	var stdoutErr, stderrErr error
	var wg sync.WaitGroup
	wg.Add(2)

	// Goroutine 1: stdout stream + guaranteed drain before cmd.Wait() (RF-BE-01).
	go func() {
		defer wg.Done()
		if stdoutHandler != nil {
			stdoutErr = stdoutHandler(stdoutPipe)
		}
		_, _ = io.Copy(io.Discard, stdoutPipe)
	}()

	// Goroutine 2: stderr stream + PGID filter (WSL) + bounded 32 KiB tail + drain (RF-BE-01).
	go func() {
		defer wg.Done()
		var src io.Reader = stderrPipe
		if spec.IsWSL {
			src = newWSLPGIDFilterReader(src, &wslPGID)
		}
		tee := io.TeeReader(src, tail)
		if stderrHandler != nil {
			stderrErr = stderrHandler(tee)
		}
		_, _ = io.Copy(io.Discard, tee)
	}()

	wg.Wait()
	waitErr := cmd.Wait()
	close(doneCh)
	<-cancelDoneCh

	res := ExecResult{
		ExitCode:   0,
		StderrTail: RedactSecrets(tail.String()),
		Duration:   time.Since(start),
	}

	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		res.Canceled = errors.Is(ctxErr, context.Canceled)
		res.TimedOut = errors.Is(ctxErr, context.DeadlineExceeded)
		return res, ctxErr
	}
	if stdoutErr != nil {
		return res, stdoutErr
	}
	if stderrErr != nil {
		return res, stderrErr
	}
	if waitErr != nil {
		return res, waitErr
	}
	return res, nil
}

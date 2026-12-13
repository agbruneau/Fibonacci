package fibc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxZstdStderrBytes = 64 * 1024
	zstdWaitDelay      = 5 * time.Second
	zstdReadBufSize    = 256 * 1024
)

// ZstdMagic is the 4-byte RFC 8878 frame magic header (0xFD2FB528 little-endian).
var ZstdMagic = [4]byte{0x28, 0xB5, 0x2F, 0xFD}

// HasZstdMagic reports whether prefix begins with RFC 8878 zstd magic bytes.
func HasZstdMagic(prefix []byte) bool {
	return len(prefix) >= len(ZstdMagic) &&
		prefix[0] == ZstdMagic[0] &&
		prefix[1] == ZstdMagic[1] &&
		prefix[2] == ZstdMagic[2] &&
		prefix[3] == ZstdMagic[3]
}

type zstdInvocation struct {
	binPath string
	argv    []string
}

func resolveZstdInvocation(ctx context.Context, args ...string) (zstdInvocation, error) {
	if zPath, err := resolveNativeZstd(); err == nil {
		argv := append([]string{zPath}, args...)
		return zstdInvocation{binPath: zPath, argv: argv}, nil
	}
	if runtime.GOOS == "windows" {
		return resolveWSLZstd(ctx, args...)
	}
	return zstdInvocation{}, fmt.Errorf("%w: zstd binary not found on PATH", ErrZstdUnavailable)
}

func resolveNativeZstd() (string, error) {
	if p, err := exec.LookPath("zstd"); err == nil {
		return p, nil
	}
	if runtime.GOOS != "windows" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cand := filepath.Join(home, ".local", "bin", "zstd")
			if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
				return cand, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

func resolveWSLZstd(ctx context.Context, args ...string) (zstdInvocation, error) {
	wslPath, err := exec.LookPath("wsl.exe")
	if err != nil {
		return zstdInvocation{}, fmt.Errorf("%w: wsl.exe not found (%w)", ErrZstdUnavailable, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCmd := exec.CommandContext(ctx, "wsl.exe", "-e", "printenv", "HOME")
	probeCmd.Path = wslPath
	probeCmd.WaitDelay = zstdWaitDelay
	var errBuf limitedBuffer
	errBuf.cap = maxZstdStderrBytes
	probeCmd.Stderr = &errBuf
	homeOut, hErr := probeCmd.Output()
	if hErr != nil {
		return zstdInvocation{}, fmt.Errorf("%w: wsl printenv HOME failed (%w: %s)", ErrZstdUnavailable, hErr, strings.TrimSpace(errBuf.buf.String()))
	}
	home := strings.TrimSpace(string(homeOut))
	if home == "" || strings.ContainsAny(home, "\r\n") {
		return zstdInvocation{}, fmt.Errorf("%w: invalid WSL HOME %q", ErrZstdUnavailable, home)
	}
	pathEnv := fmt.Sprintf("PATH=%s/.local/bin:/usr/local/bin:/usr/bin:/bin", home)
	argv := make([]string, 0, 5+len(args))
	argv = append(argv, wslPath, "-e", "/usr/bin/env", pathEnv, "zstd")
	argv = append(argv, args...)
	return zstdInvocation{binPath: wslPath, argv: argv}, nil
}

func buildZstdCmd(ctx context.Context, inv zstdInvocation) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "./zstd")
	cmd.Path = inv.binPath
	cmd.Args = inv.argv
	cmd.WaitDelay = zstdWaitDelay
	return cmd
}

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

// ZstdStreamReader decodes a zstd stream from an external zstd process.
type ZstdStreamReader struct {
	ctx     context.Context
	cancel  context.CancelFunc
	cmd     *exec.Cmd
	stdout  io.ReadCloser
	errBuf  *limitedBuffer
	waited  bool
	waitErr error
}

// OpenZstdReader opens a streaming `zstd -dc` reader over src with zero shell wrappers.
func OpenZstdReader(ctx context.Context, src io.Reader) (*ZstdStreamReader, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inv, err := resolveZstdInvocation(ctx, "-dc")
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	cmd := buildZstdCmd(runCtx, inv)
	cmd.Stdin = src
	errBuf := &limitedBuffer{cap: maxZstdStderrBytes}
	cmd.Stderr = errBuf
	stdoutPipe, pErr := cmd.StdoutPipe()
	if pErr != nil {
		cancel()
		return nil, fmt.Errorf("%w: zstd stdout pipe: %w", ErrReadIO, pErr)
	}
	if sErr := cmd.Start(); sErr != nil {
		cancel()
		return nil, mapZstdProcessErr(ctx, sErr, "")
	}
	return &ZstdStreamReader{
		ctx:    ctx,
		cancel: cancel,
		cmd:    cmd,
		stdout: stdoutPipe,
		errBuf: errBuf,
	}, nil
}

// Read implements io.Reader and propagates non-zero zstd exit codes as ErrInvalidFormat on EOF.
func (r *ZstdStreamReader) Read(p []byte) (int, error) {
	n, err := r.stdout.Read(p)
	if errors.Is(err, io.EOF) {
		if wErr := r.waitOnce(); wErr != nil {
			return n, wErr
		}
		return n, io.EOF
	}
	return n, err
}

// Close cancels the underlying zstd process if still running and waits cleanly.
func (r *ZstdStreamReader) Close() error {
	if r == nil {
		return nil
	}
	if !r.waited {
		r.cancel()
	}
	err := r.waitOnce()
	r.cancel()
	return err
}

func (r *ZstdStreamReader) waitOnce() error {
	if r.waited {
		return r.waitErr
	}
	r.waited = true
	err := r.cmd.Wait()
	r.waitErr = mapZstdProcessErr(r.ctx, err, r.errBuf.buf.String())
	return r.waitErr
}

// ZstdStreamWriter encodes bytes through `zstd -1 -T0` directly into dst.
type ZstdStreamWriter struct {
	ctx     context.Context
	cancel  context.CancelFunc
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	errBuf  *limitedBuffer
	copyErr chan error
	closed  bool
}

// NewZstdWriter opens a streaming `zstd -1 -T0` writer directly to dst with zero shell wrappers.
func NewZstdWriter(ctx context.Context, dst io.Writer) (*ZstdStreamWriter, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if dst == nil {
		return nil, errors.New("nil zstd destination writer")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inv, err := resolveZstdInvocation(ctx, "-1", "-T0")
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	cmd := buildZstdCmd(runCtx, inv)
	errBuf := &limitedBuffer{cap: maxZstdStderrBytes}
	cmd.Stderr = errBuf

	stdinPipe, inErr := cmd.StdinPipe()
	if inErr != nil {
		cancel()
		return nil, fmt.Errorf("zstd stdin pipe: %w", inErr)
	}
	stdoutPipe, outErr := cmd.StdoutPipe()
	if outErr != nil {
		_ = stdinPipe.Close()
		cancel()
		return nil, fmt.Errorf("zstd stdout pipe: %w", outErr)
	}
	if sErr := cmd.Start(); sErr != nil {
		_ = stdinPipe.Close()
		_ = stdoutPipe.Close()
		cancel()
		return nil, mapZstdProcessErr(ctx, sErr, "")
	}

	copyDone := make(chan error, 1)
	go func() {
		_, cErr := io.Copy(dst, stdoutPipe)
		_ = stdoutPipe.Close()
		copyDone <- cErr
	}()

	return &ZstdStreamWriter{
		ctx:     ctx,
		cancel:  cancel,
		cmd:     cmd,
		stdin:   stdinPipe,
		errBuf:  errBuf,
		copyErr: copyDone,
	}, nil
}

// Write implements io.Writer.
func (w *ZstdStreamWriter) Write(p []byte) (int, error) {
	return w.stdin.Write(p)
}

// Close flushes zstd stdin, waits for output copy completion, and propagates zstd exit status.
func (w *ZstdStreamWriter) Close() error {
	if w == nil || w.closed {
		return nil
	}
	w.closed = true
	inCloseErr := w.stdin.Close()
	cErr := <-w.copyErr
	waitErr := w.cmd.Wait()
	w.cancel()

	if zErr := mapZstdProcessErr(w.ctx, waitErr, w.errBuf.buf.String()); zErr != nil {
		return zErr
	}
	if cErr != nil {
		return cErr
	}
	return inCloseErr
}

func mapZstdProcessErr(ctx context.Context, err error, stderr string) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		return nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrZstdUnavailable, err)
	}
	msg := strings.TrimSpace(stderr)
	if strings.Contains(msg, "not found") || strings.Contains(msg, "No such file") {
		return fmt.Errorf("%w: %s", ErrZstdUnavailable, msg)
	}
	if msg != "" {
		return fmt.Errorf("%w: zstd failed: %s (%w)", ErrInvalidFormat, msg, err)
	}
	return fmt.Errorf("%w: zstd failed: %w", ErrInvalidFormat, err)
}

// AnalyzeAutoWithHeaderCheck auto-detects RFC 8878 zstd compression and validates a single FIBC v1 frame.
func AnalyzeAutoWithHeaderCheck(
	ctx context.Context,
	r io.Reader,
	primes []uint64,
	onHeader func(Header) error,
) (Summary, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return Summary{}, false, fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
	}
	br := bufio.NewReaderSize(r, zstdReadBufSize)
	prefix, pErr := br.Peek(len(ZstdMagic))
	if pErr != nil && !errors.Is(pErr, io.EOF) {
		return Summary{}, false, fmt.Errorf("%w: %w", ErrReadIO, pErr)
	}
	if HasZstdMagic(prefix) {
		zr, zErr := OpenZstdReader(ctx, br)
		if zErr != nil {
			return Summary{}, true, zErr
		}
		defer func() { _ = zr.Close() }()
		sum, vErr := ValidateFIBCFrame(ctx, bufio.NewReaderSize(zr, zstdReadBufSize), primes, onHeader)
		if vErr != nil {
			return Summary{}, true, vErr
		}
		if cErr := zr.Close(); cErr != nil {
			return Summary{}, true, cErr
		}
		return sum, true, nil
	}
	sum, vErr := ValidateFIBCFrame(ctx, br, primes, onHeader)
	return sum, false, vErr
}

// ValidateFIBCStreamAuto auto-detects RFC 8878 zstd compression and validates 1..N FIBC v1 frames.
func ValidateFIBCStreamAuto(ctx context.Context, r io.Reader, primes []uint64, onHeader func(Header) error) ([]Summary, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, false, fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
	}
	br := bufio.NewReaderSize(r, zstdReadBufSize)
	prefix, pErr := br.Peek(len(ZstdMagic))
	if pErr != nil && !errors.Is(pErr, io.EOF) {
		return nil, false, fmt.Errorf("%w: %w", ErrReadIO, pErr)
	}
	if HasZstdMagic(prefix) {
		zr, zErr := OpenZstdReader(ctx, br)
		if zErr != nil {
			return nil, true, zErr
		}
		defer func() { _ = zr.Close() }()
		frames, vErr := ValidateFIBCStreamWithHeaderCheck(ctx, bufio.NewReaderSize(zr, zstdReadBufSize), primes, onHeader)
		if vErr != nil {
			return nil, true, vErr
		}
		if cErr := zr.Close(); cErr != nil {
			return nil, true, cErr
		}
		return frames, true, nil
	}
	frames, vErr := ValidateFIBCStreamWithHeaderCheck(ctx, br, primes, onHeader)
	return frames, false, vErr
}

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
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxZstdStderrBytes  = 64 * 1024
	zstdWaitDelay       = 5 * time.Second
	zstdReadBufSize     = 256 * 1024
	maxWSLZstdCacheSize = 16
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

type wslZstdCacheKey struct {
	wslPath   string
	pathEnv   string
	wslDistro string
}

var (
	wslZstdCacheMu sync.RWMutex
	wslZstdCache   = make(map[wslZstdCacheKey]string)
)

func resolveZstdInvocation(ctx context.Context, args ...string) (zstdInvocation, error) {
	if zPath, err := resolveNativeZstd(); err == nil {
		argv := make([]string, 0, 1+len(args))
		argv = append(argv, zPath)
		argv = append(argv, args...)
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
	if cErr := ctx.Err(); cErr != nil {
		return zstdInvocation{}, cErr
	}
	key := wslZstdCacheKey{
		wslPath:   wslPath,
		pathEnv:   os.Getenv("PATH"),
		wslDistro: os.Getenv("WSL_DISTRO_NAME"),
	}
	home, ok := lookupWSLZstdHome(key)
	if !ok {
		home, err = probeWSLZstdHome(ctx, wslPath)
		if err != nil {
			return zstdInvocation{}, err
		}
		storeWSLZstdHome(key, home)
	}
	pathEnv := fmt.Sprintf("PATH=%s/.local/bin:/usr/local/bin:/usr/bin:/bin", home)
	argv := make([]string, 0, 6+len(args))
	argv = append(argv, wslPath, "-e", "/usr/bin/env", "LC_ALL=C", pathEnv, "zstd")
	argv = append(argv, args...)
	return zstdInvocation{binPath: wslPath, argv: argv}, nil
}

func lookupWSLZstdHome(key wslZstdCacheKey) (string, bool) {
	wslZstdCacheMu.RLock()
	home, ok := wslZstdCache[key]
	wslZstdCacheMu.RUnlock()
	return home, ok
}

func storeWSLZstdHome(key wslZstdCacheKey, home string) {
	wslZstdCacheMu.Lock()
	if len(wslZstdCache) >= maxWSLZstdCacheSize {
		clear(wslZstdCache)
	}
	wslZstdCache[key] = home
	wslZstdCacheMu.Unlock()
}

func probeWSLZstdHome(ctx context.Context, wslPath string) (string, error) {
	probeCmd := exec.CommandContext(ctx, "wsl.exe", "-e", "printenv", "HOME")
	probeCmd.Path = wslPath
	probeCmd.WaitDelay = zstdWaitDelay
	var errBuf limitedBuffer
	errBuf.cap = maxZstdStderrBytes
	probeCmd.Stderr = &errBuf
	homeOut, hErr := probeCmd.Output()
	if hErr != nil {
		if cErr := ctx.Err(); cErr != nil {
			return "", cErr
		}
		return "", fmt.Errorf("%w: wsl printenv HOME failed (%w: %s)", ErrZstdUnavailable, hErr, strings.TrimSpace(errBuf.String()))
	}
	home := strings.TrimSpace(string(homeOut))
	if !strings.HasPrefix(home, "/") || strings.ContainsAny(home, "\r\n:") {
		return "", fmt.Errorf("%w: invalid WSL HOME %q", ErrZstdUnavailable, home)
	}
	return home, nil
}

func buildZstdCmd(ctx context.Context, inv zstdInvocation) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "./zstd")
	cmd.Path = inv.binPath
	cmd.Args = inv.argv
	cmd.WaitDelay = zstdWaitDelay
	return cmd
}

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	cap int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	rem := l.cap - l.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = l.buf.Write(p)
		} else {
			_, _ = l.buf.Write(p[:rem])
		}
	}
	l.mu.Unlock()
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	s := l.buf.String()
	l.mu.Unlock()
	return s
}

// ZstdStreamReader decodes a zstd stream from an external zstd process.
type ZstdStreamReader struct {
	ctx             context.Context
	cancel          context.CancelFunc
	cmd             *exec.Cmd
	stdout          io.ReadCloser
	errBuf          *limitedBuffer
	mu              sync.Mutex
	waitOnce        sync.Once
	waited          bool
	waitErr         error
	canceledByClose bool
	closed          bool
}

// OpenZstdReader opens a streaming `zstd -dc` reader over src with zero shell wrappers.
func OpenZstdReader(ctx context.Context, src io.Reader) (*ZstdStreamReader, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if src == nil {
		return nil, fmt.Errorf("%w: nil zstd source reader", ErrInvalidFormat)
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
		_ = stdoutPipe.Close()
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
	if r == nil || r.stdout == nil {
		return 0, io.ErrClosedPipe
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	n, err := r.stdout.Read(p)
	if errors.Is(err, io.EOF) {
		if wErr := r.waitProcess(); wErr != nil {
			return n, wErr
		}
		return n, io.EOF
	}
	return n, err
}

// Close cancels the underlying zstd process if still running and waits cleanly.
func (r *ZstdStreamReader) Close() error {
	if r == nil || r.cmd == nil {
		return nil
	}
	r.mu.Lock()
	alreadyWaited := r.waited
	r.closed = true
	if !alreadyWaited {
		r.canceledByClose = true
	}
	r.mu.Unlock()
	if !alreadyWaited && r.cancel != nil {
		r.cancel()
	}
	err := r.waitProcess()
	if r.cancel != nil {
		r.cancel()
	}
	return err
}

func (r *ZstdStreamReader) waitProcess() error {
	r.waitOnce.Do(func() {
		err := r.cmd.Wait()
		mapped := mapZstdProcessErr(r.ctx, err, r.errBuf.String())
		r.mu.Lock()
		r.waited = true
		r.waitErr = mapped
		r.mu.Unlock()
	})
	r.mu.Lock()
	err := r.waitErr
	canceled := r.canceledByClose
	r.mu.Unlock()
	if canceled {
		if r.ctx != nil {
			return r.ctx.Err()
		}
		return nil
	}
	return err
}

// ZstdStreamWriter encodes bytes through `zstd -1 -T0` directly into dst.
type ZstdStreamWriter struct {
	ctx       context.Context
	cancel    context.CancelFunc
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	errBuf    *limitedBuffer
	copyErr   chan error
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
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
		if cErr != nil {
			cancel()
		}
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
	if w == nil || w.stdin == nil || w.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	return w.stdin.Write(p)
}

// Close flushes zstd stdin, waits for output copy completion, and propagates zstd exit status.
func (w *ZstdStreamWriter) Close() error {
	if w == nil || w.cmd == nil {
		return nil
	}
	w.closeOnce.Do(func() {
		w.closed.Store(true)
		inCloseErr := w.stdin.Close()
		cErr := <-w.copyErr
		waitErr := w.cmd.Wait()
		w.cancel()

		if w.ctx != nil && w.ctx.Err() != nil {
			w.closeErr = w.ctx.Err()
			return
		}
		if cErr != nil {
			w.closeErr = cErr
			return
		}
		if zErr := mapZstdProcessErr(w.ctx, waitErr, w.errBuf.String()); zErr != nil {
			w.closeErr = zErr
			return
		}
		w.closeErr = inCloseErr
	})
	return w.closeErr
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
	var exitErr *exec.ExitError
	if (errors.As(err, &exitErr) && exitErr.ExitCode() == 127) ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "No such file") {
		if msg != "" {
			return fmt.Errorf("%w: %s", ErrZstdUnavailable, msg)
		}
		return fmt.Errorf("%w: %w", ErrZstdUnavailable, err)
	}
	if msg != "" {
		return fmt.Errorf("%w: zstd failed: %s (%w)", ErrInvalidFormat, msg, err)
	}
	return fmt.Errorf("%w: zstd failed: %w", ErrInvalidFormat, err)
}

type prefixReader struct {
	prefix [len(ZstdMagic)]byte
	off    int
	n      int
	eof    bool
	rest   io.Reader
}

func (p *prefixReader) Read(dst []byte) (int, error) {
	if p.off < p.n {
		copied := copy(dst, p.prefix[p.off:p.n])
		p.off += copied
		return copied, nil
	}
	if p.eof {
		return 0, io.EOF
	}
	return p.rest.Read(dst)
}

func runWithAutoZstd[T any](
	ctx context.Context,
	r io.Reader,
	fn func(io.Reader) (T, error),
) (res T, isZstd bool, err error) {
	var zero T
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return zero, false, fmt.Errorf("%w: nil input reader", ErrInvalidFormat)
	}
	if cErr := ctx.Err(); cErr != nil {
		return zero, false, cErr
	}
	pr := prefixReader{rest: r}
	n, pErr := io.ReadFull(r, pr.prefix[:])
	pr.n = n
	if pErr != nil {
		if !errors.Is(pErr, io.EOF) && !errors.Is(pErr, io.ErrUnexpectedEOF) {
			return zero, false, wrapReadErr(pErr)
		}
		pr.eof = true
	}
	if HasZstdMagic(pr.prefix[:pr.n]) {
		zr, zErr := OpenZstdReader(ctx, &pr)
		if zErr != nil {
			return zero, true, zErr
		}
		defer func() { _ = zr.Close() }()
		out, vErr := fn(bufio.NewReaderSize(zr, zstdReadBufSize))
		if vErr != nil {
			return zero, true, vErr
		}
		if cErr := zr.Close(); cErr != nil {
			return zero, true, cErr
		}
		return out, true, nil
	}
	out, vErr := fn(&pr)
	return out, false, vErr
}

// AnalyzeAutoWithHeaderCheck auto-detects RFC 8878 zstd compression and validates a single FIBC v1 frame.
func AnalyzeAutoWithHeaderCheck(
	ctx context.Context,
	r io.Reader,
	primes []uint64,
	onHeader func(Header) error,
) (Summary, bool, error) {
	return runWithAutoZstd(ctx, r, func(src io.Reader) (Summary, error) {
		return ValidateFIBCFrame(ctx, src, primes, onHeader)
	})
}

// ValidateFIBCStreamAuto auto-detects RFC 8878 zstd compression and validates 1..N FIBC v1 frames.
func ValidateFIBCStreamAuto(ctx context.Context, r io.Reader, primes []uint64, onHeader func(Header) error) ([]Summary, bool, error) {
	return runWithAutoZstd(ctx, r, func(src io.Reader) ([]Summary, error) {
		return ValidateFIBCStreamWithHeaderCheck(ctx, src, primes, onHeader)
	})
}

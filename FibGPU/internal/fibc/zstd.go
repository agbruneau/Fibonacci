package fibc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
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

// HasZstdMagic reports whether prefix starts with the RFC 8878 zstd magic header.
func HasZstdMagic(prefix []byte) bool {
	return len(prefix) >= len(ZstdMagic) &&
		prefix[0] == ZstdMagic[0] &&
		prefix[1] == ZstdMagic[1] &&
		prefix[2] == ZstdMagic[2] &&
		prefix[3] == ZstdMagic[3]
}

// ZstdDecompressor decodes a zstd stream from src into dst.
type ZstdDecompressor interface {
	Decompress(ctx context.Context, src io.Reader, dst io.Writer) error
}

// CmdSpec defines a single subprocess invocation used by ExternalZstdDecompressor.
type CmdSpec struct {
	Path string
	Args []string
	In   io.Reader
	Out  io.Writer
}

// ExternalZstdDecompressor implements ADR-0001 D7 using `zstd -dc`, falling back
// to `build/fib_flint --decompress-zstd` only when `zstd` is missing (exec.ErrNotFound).
type ExternalZstdDecompressor struct {
	ZstdBin     string
	FibFlintBin string
	RunCmd      func(ctx context.Context, spec CmdSpec) (exitCode int, err error)
}

// NewDefaultZstdDecompressor returns the default zero-dependency external decompressor.
func NewDefaultZstdDecompressor() *ExternalZstdDecompressor {
	return &ExternalZstdDecompressor{
		ZstdBin:     "zstd",
		FibFlintBin: resolveDefaultFibFlintBin(),
	}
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

// Decompress decodes src into dst using zstd -dc, falling back to fib_flint --decompress-zstd
// strictly on exec.ErrNotFound.
func (d *ExternalZstdDecompressor) Decompress(ctx context.Context, src io.Reader, dst io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	resolvedPath, flag, isFlint, err := d.resolveTool()
	if err != nil {
		return err
	}
	code, rErr := d.runTool(ctx, resolvedPath, flag, src, dst)
	return mapToolOutcome(ctx, isFlint, code, rErr)
}

func (d *ExternalZstdDecompressor) resolveTool() (resolvedPath, flag string, isFlint bool, err error) {
	zstdPath := d.ZstdBin
	if zstdPath == "" {
		zstdPath = "zstd"
	}
	if p, zErr := resolveExecutable(zstdPath); zErr == nil {
		return p, "-dc", false, nil
	} else if !errors.Is(zErr, exec.ErrNotFound) {
		return "", "", false, fmt.Errorf("%w: %w", ErrZstdUnavailable, zErr)
	}

	flintBin := d.FibFlintBin
	if flintBin == "" {
		flintBin = resolveDefaultFibFlintBin()
	}
	resolvedFlint, fErr := resolveExecutable(flintBin)
	if fErr != nil {
		return "", "", true, fmt.Errorf("%w: neither zstd nor %s was found", ErrZstdUnavailable, flintBin)
	}
	return resolvedFlint, "--decompress-zstd", true, nil
}

func (d *ExternalZstdDecompressor) runTool(ctx context.Context, resolvedPath, flag string, src io.Reader, dst io.Writer) (int, error) {
	if d.RunCmd != nil {
		return d.RunCmd(ctx, CmdSpec{Path: resolvedPath, Args: []string{flag}, In: src, Out: dst})
	}
	cmd := prepareDecompressCmd(ctx, resolvedPath, flag)
	return runPreparedCmd(cmd, src, dst)
}

func prepareDecompressCmd(ctx context.Context, resolvedPath, flag string) *exec.Cmd {
	placeholder := "./zstd"
	if flag == "--decompress-zstd" {
		placeholder = "./fib_flint"
	}
	cmd := exec.CommandContext(ctx, placeholder, flag)
	cmd.Path = resolvedPath
	cmd.Args = []string{resolvedPath, flag}
	cmd.WaitDelay = zstdWaitDelay
	return cmd
}

func runPreparedCmd(cmd *exec.Cmd, src io.Reader, dst io.Writer) (int, error) {
	cmd.Stdin = src
	cmd.Stdout = dst
	errBuf := limitedBuffer{cap: maxZstdStderrBytes}
	cmd.Stderr = &errBuf
	return exitCodeAndErr(cmd.Run(), errBuf.buf.String())
}

func exitCodeAndErr(err error, stderr string) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), fmt.Errorf("%s: %s", err.Error(), strings.TrimSpace(stderr))
	}
	return -1, err
}

func (d *ExternalZstdDecompressor) streamConsume(ctx context.Context, src io.Reader, consume func(io.Reader) error) error {
	resolvedPath, flag, isFlint, err := d.resolveTool()
	if err != nil {
		return err
	}

	decCtx, decCancel := context.WithCancel(ctx)
	defer decCancel()

	cmd := prepareDecompressCmd(decCtx, resolvedPath, flag)
	cmd.Stdin = src
	errBuf := limitedBuffer{cap: maxZstdStderrBytes}
	cmd.Stderr = &errBuf

	stdoutPipe, pipeErr := cmd.StdoutPipe()
	if pipeErr != nil {
		return fmt.Errorf("%w: %w", ErrReadIO, pipeErr)
	}
	if startErr := cmd.Start(); startErr != nil {
		return mapToolOutcome(ctx, isFlint, -1, startErr)
	}

	consumeErr := consume(bufio.NewReaderSize(stdoutPipe, zstdReadBufSize))
	if consumeErr != nil && !isConsumerStreamEndOrIO(consumeErr) {
		decCancel()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return consumeErr
	}

	code, waitErr := exitCodeAndErr(cmd.Wait(), errBuf.buf.String())
	decErr := mapToolOutcome(ctx, isFlint, code, waitErr)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if decErr != nil {
		return decErr
	}
	return consumeErr
}

func resolveExecutable(bin string) (string, error) {
	if bin == "" {
		return "", exec.ErrNotFound
	}
	if strings.ContainsAny(bin, `/\`) {
		return statExecutable(bin)
	}
	p, err := exec.LookPath(bin)
	if err == nil {
		return p, nil
	}
	if runtime.GOOS != "windows" && bin == "zstd" {
		if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
			candidate := filepath.Join(home, ".local", "bin", "zstd")
			if verified, sErr := statExecutable(candidate); sErr == nil {
				return verified, nil
			}
		}
	}
	return "", fmt.Errorf("%w: %w", exec.ErrNotFound, err)
}

func statExecutable(bin string) (string, error) {
	info, err := os.Stat(bin)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("%w: %s", exec.ErrNotFound, bin)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("%w: %s is not executable", exec.ErrNotFound, bin)
	}
	return bin, nil
}

func resolveDefaultFibFlintBin() string {
	name := "fib_flint"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, err := os.Executable()
	if err == nil {
		resolved, symErr := filepath.EvalSymlinks(exe)
		if symErr == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == "build" {
			return filepath.Join(dir, name)
		}
	}
	return filepath.Join("build", name)
}

func mapToolOutcome(ctx context.Context, isFlint bool, code int, err error) error {
	if isFlint {
		return mapFlintDecompressOutcome(ctx, code, err)
	}
	return mapZstdOutcome(ctx, code, err)
}

func mapZstdOutcome(ctx context.Context, code int, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && code == 0 {
		return nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrZstdUnavailable, err)
	}
	return fmt.Errorf("%w: zstd exited %d: %w", ErrInvalidFormat, code, err)
}

func mapFlintDecompressOutcome(ctx context.Context, code int, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && code == 0 {
		return nil
	}
	if errors.Is(err, exec.ErrNotFound) || code == 4 {
		return fmt.Errorf("%w: fib_flint exited %d: %w", ErrZstdUnavailable, code, err)
	}
	return fmt.Errorf("%w: fib_flint --decompress-zstd exited %d: %w", ErrInvalidFormat, code, err)
}

// AnalyzeAuto detects zstd magic RFC 8878 and runs single-pass FIBC v1 analysis.
func AnalyzeAuto(ctx context.Context, r io.Reader, primes []uint64, dec ZstdDecompressor) (Summary, bool, error) {
	return AnalyzeAutoWithHeaderCheck(ctx, r, primes, dec, nil)
}

// AnalyzeAutoWithHeaderCheck detects zstd magic RFC 8878, invokes onHeader right after
// reading the 24-byte FIBC v1 header (canceling decompression immediately if onHeader fails),
// and runs single-pass FIBC v1 analysis.
func AnalyzeAutoWithHeaderCheck(
	ctx context.Context,
	r io.Reader,
	primes []uint64,
	dec ZstdDecompressor,
	onHeader func(Header) error,
) (Summary, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	full, isZstd, err := sniffZstdPrefix(r)
	if err != nil {
		return Summary{}, false, err
	}
	if !isZstd {
		sum, aErr := AnalyzeWithHeaderCheck(ctx, full, primes, onHeader)
		return sum, false, aErr
	}

	var sum Summary
	runErr := runZstdConsumer(ctx, full, dec, func(plain io.Reader) error {
		var aErr error
		sum, aErr = AnalyzeWithHeaderCheck(ctx, plain, primes, onHeader)
		return aErr
	})
	if runErr != nil {
		return Summary{}, true, runErr
	}
	return sum, true, nil
}

// ReadBigIntAuto detects zstd magic RFC 8878 and decodes FIBC v1 into (n, val).
func ReadBigIntAuto(ctx context.Context, r io.Reader, dec ZstdDecompressor) (uint64, *big.Int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	full, isZstd, err := sniffZstdPrefix(r)
	if err != nil {
		return 0, nil, err
	}
	if !isZstd {
		return ReadBigInt(full)
	}

	var (
		n   uint64
		val *big.Int
	)
	runErr := runZstdConsumer(ctx, full, dec, func(plain io.Reader) error {
		var rErr error
		n, val, rErr = ReadBigInt(plain)
		return rErr
	})
	if runErr != nil {
		return 0, nil, runErr
	}
	return n, val, nil
}

func runZstdConsumer(ctx context.Context, src io.Reader, dec ZstdDecompressor, consume func(io.Reader) error) error {
	if dec == nil {
		dec = NewDefaultZstdDecompressor()
	}
	if ext, ok := dec.(*ExternalZstdDecompressor); ok && ext.RunCmd == nil {
		return ext.streamConsume(ctx, src, consume)
	}

	decCtx, decCancel := context.WithCancel(ctx)
	defer decCancel()

	pr, pw := io.Pipe()
	decErrCh := make(chan error, 1)
	go func() {
		dErr := dec.Decompress(decCtx, src, pw)
		_ = pw.CloseWithError(dErr)
		decErrCh <- dErr
	}()

	consumeErr := consume(pr)
	earlyAbort := consumeErr != nil && !isConsumerStreamEndOrIO(consumeErr)
	if earlyAbort {
		decCancel()
	}
	_ = pr.CloseWithError(consumeErr)
	decErr := <-decErrCh
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if earlyAbort {
		return consumeErr
	}
	if decErr != nil {
		return decErr
	}
	return consumeErr
}

func isConsumerStreamEndOrIO(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, ErrReadIO)
}

func sniffZstdPrefix(r io.Reader) (full io.Reader, isZstd bool, err error) {
	var prefix [4]byte
	if rErr := readExact(r, prefix[:]); rErr != nil {
		return nil, false, rErr
	}
	isZstd = HasZstdMagic(prefix[:])
	if rs, ok := r.(io.ReadSeeker); ok {
		if _, sErr := rs.Seek(-int64(len(prefix)), io.SeekCurrent); sErr == nil {
			return r, isZstd, nil
		}
	}
	return io.MultiReader(bytes.NewReader(prefix[:]), r), isZstd, nil
}

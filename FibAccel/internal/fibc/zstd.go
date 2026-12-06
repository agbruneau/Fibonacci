package fibc

import (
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

// Decompress decodes src into dst using zstd -dc, falling back to fib_flint --decompress-zstd
// strictly on exec.ErrNotFound.
func (d *ExternalZstdDecompressor) Decompress(ctx context.Context, src io.Reader, dst io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	zstdPath := d.ZstdBin
	if zstdPath == "" {
		zstdPath = "zstd"
	}

	resolvedZstd, zErr := resolveExecutable(zstdPath)
	if zErr == nil {
		code, rErr := d.runZstd(ctx, resolvedZstd, src, dst)
		return mapZstdOutcome(ctx, code, rErr)
	}
	if !errors.Is(zErr, exec.ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrZstdUnavailable, zErr)
	}

	flintBin := d.FibFlintBin
	if flintBin == "" {
		flintBin = resolveDefaultFibFlintBin()
	}
	resolvedFlint, fErr := resolveExecutable(flintBin)
	if fErr != nil {
		return fmt.Errorf("%w: neither zstd nor %s was found", ErrZstdUnavailable, flintBin)
	}

	code, rErr := d.runFibFlint(ctx, resolvedFlint, src, dst)
	return mapFlintDecompressOutcome(ctx, code, rErr)
}

func (d *ExternalZstdDecompressor) runZstd(ctx context.Context, resolvedPath string, src io.Reader, dst io.Writer) (int, error) {
	if d.RunCmd != nil {
		return d.RunCmd(ctx, CmdSpec{Path: resolvedPath, Args: []string{"-dc"}, In: src, Out: dst})
	}
	cmd := exec.CommandContext(ctx, "./zstd", "-dc")
	cmd.Path = resolvedPath
	cmd.Args = []string{resolvedPath, "-dc"}
	return runPreparedCmd(cmd, src, dst)
}

func (d *ExternalZstdDecompressor) runFibFlint(ctx context.Context, resolvedPath string, src io.Reader, dst io.Writer) (int, error) {
	if d.RunCmd != nil {
		return d.RunCmd(ctx, CmdSpec{Path: resolvedPath, Args: []string{"--decompress-zstd"}, In: src, Out: dst})
	}
	cmd := exec.CommandContext(ctx, "./fib_flint", "--decompress-zstd")
	cmd.Path = resolvedPath
	cmd.Args = []string{resolvedPath, "--decompress-zstd"}
	return runPreparedCmd(cmd, src, dst)
}

func runPreparedCmd(cmd *exec.Cmd, src io.Reader, dst io.Writer) (int, error) {
	cmd.Stdin = src
	cmd.Stdout = dst
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), fmt.Errorf("%s: %s", err.Error(), strings.TrimSpace(errBuf.String()))
	}
	return -1, err
}

func resolveExecutable(bin string) (string, error) {
	if bin == "" {
		return "", exec.ErrNotFound
	}
	if strings.ContainsAny(bin, `/\`) {
		info, err := os.Stat(bin)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("%w: %s", exec.ErrNotFound, bin)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			return "", fmt.Errorf("%w: %s is not executable", exec.ErrNotFound, bin)
		}
		return bin, nil
	}
	p, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%w: %w", exec.ErrNotFound, err)
	}
	return p, nil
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
	full, isZstd, err := sniffZstdPrefix(r)
	if err != nil {
		return Summary{}, false, err
	}
	if !isZstd {
		sum, aErr := Analyze(full, primes)
		return sum, false, aErr
	}
	if dec == nil {
		dec = NewDefaultZstdDecompressor()
	}

	pr, pw := io.Pipe()
	decErrCh := make(chan error, 1)
	go func() {
		dErr := dec.Decompress(ctx, full, pw)
		_ = pw.CloseWithError(dErr)
		decErrCh <- dErr
	}()

	sum, aErr := Analyze(pr, primes)
	_ = pr.CloseWithError(aErr)
	decErr := <-decErrCh

	if decErr != nil {
		return Summary{}, true, decErr
	}
	if aErr != nil {
		return Summary{}, true, aErr
	}
	return sum, true, nil
}

// ReadBigIntAuto detects zstd magic RFC 8878 and decodes FIBC v1 into (n, val).
func ReadBigIntAuto(ctx context.Context, r io.Reader, dec ZstdDecompressor) (uint64, *big.Int, error) {
	full, isZstd, err := sniffZstdPrefix(r)
	if err != nil {
		return 0, nil, err
	}
	if !isZstd {
		return ReadBigInt(full)
	}
	if dec == nil {
		dec = NewDefaultZstdDecompressor()
	}

	pr, pw := io.Pipe()
	decErrCh := make(chan error, 1)
	go func() {
		dErr := dec.Decompress(ctx, full, pw)
		_ = pw.CloseWithError(dErr)
		decErrCh <- dErr
	}()

	n, val, rErr := ReadBigInt(pr)
	_ = pr.CloseWithError(rErr)
	decErr := <-decErrCh

	if decErr != nil {
		return 0, nil, decErr
	}
	if rErr != nil {
		return 0, nil, rErr
	}
	return n, val, nil
}

func sniffZstdPrefix(r io.Reader) (full io.Reader, isZstd bool, err error) {
	var prefix [4]byte
	if rErr := readExact(r, prefix[:]); rErr != nil {
		return nil, false, rErr
	}
	return io.MultiReader(bytes.NewReader(prefix[:]), r), HasZstdMagic(prefix[:]), nil
}

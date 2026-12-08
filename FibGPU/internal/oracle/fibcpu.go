package oracle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxFibCPUStderrBytes = 64 * 1024
	fibCPUWaitDelay      = 5 * time.Second
)

var (
	// ErrFibCPUNotFound indicates the local fibcalc binary could not be located.
	ErrFibCPUNotFound = errors.New("fibcalc binary not found")
	// ErrFibCPUFailed indicates fibcalc ran and returned an error or malformed output.
	ErrFibCPUFailed = errors.New("fibcalc execution failed")
)

// FibCPURunner executes a local fibcalc invocation for testability and production use.
type FibCPURunner interface {
	Run(ctx context.Context, bin string, args ...string) (stdout string, stderr string, err error)
}

type execFibCPURunner struct{}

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

func (execFibCPURunner) Run(ctx context.Context, bin string, args ...string) (stdout, stderr string, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = fibCPUWaitDelay
	var outBuf bytes.Buffer
	errBuf := limitedBuffer{cap: maxFibCPUStderrBytes}
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.buf.String(), err
}

// FibCPUAdapter invokes the local FibCPU fibcalc binary with named flags only.
type FibCPUAdapter struct {
	Runner FibCPURunner
}

// ResolveFibCPUBin resolves explicit --fibcpu-bin or auto-discovers <FibGPURoot>/../FibCPU/fibcalc(.exe)
// per ADR-0001 D4. Missing binaries return ErrFibCPUNotFound naming --fibcpu-bin and --no-fibcpu.
func ResolveFibCPUBin(explicit string) (string, error) {
	if explicit != "" {
		return checkBinaryPath(explicit)
	}
	exe, err := os.Executable()
	if err == nil {
		return ResolveFibCPUBinFromExe(exe)
	}
	return "", fmt.Errorf("%w: pass --fibcpu-bin PATH or --no-fibcpu", ErrFibCPUNotFound)
}

// ResolveFibCPUBinFromExe resolves <FibGPURoot>/../FibCPU/fibcalc(.exe) given the running executable path.
func ResolveFibCPUBinFromExe(exe string) (string, error) {
	if exe != "" {
		if resolved, sErr := filepath.EvalSymlinks(exe); sErr == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		if filepath.Base(exeDir) == "build" {
			fibGPURoot := filepath.Dir(exeDir)
			binName := "fibcalc"
			if runtime.GOOS == "windows" {
				binName += ".exe"
			}
			candidate := filepath.Join(filepath.Dir(fibGPURoot), "FibCPU", binName)
			if verified, cErr := checkBinaryPath(candidate); cErr == nil {
				return verified, nil
			}
		}
	}
	return "", fmt.Errorf("%w: pass --fibcpu-bin PATH or --no-fibcpu", ErrFibCPUNotFound)
}

func checkBinaryPath(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("%w (%s): pass --fibcpu-bin PATH or --no-fibcpu", ErrFibCPUNotFound, path)
	}
	return path, nil
}

// CrossCheckLastDigits18 runs `<fibcalc> -n <N> -last-digits 18 -q -machine` and validates
// the 18 zero-padded ASCII decimal digits returned on stdout.
func (a FibCPUAdapter) CrossCheckLastDigits18(ctx context.Context, bin string, n uint64) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if bin == "" {
		return "", fmt.Errorf("%w: empty fibcalc path; pass --fibcpu-bin PATH or --no-fibcpu", ErrFibCPUNotFound)
	}
	runner := a.Runner
	if runner == nil {
		runner = execFibCPURunner{}
	}
	stdout, stderr, err := runner.Run(ctx, bin,
		"-n", strconv.FormatUint(n, 10),
		"-last-digits", "18",
		"-q",
		"-machine",
	)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %w (%s)", ErrFibCPUFailed, err, strings.TrimSpace(stderr))
	}
	digits := strings.TrimSpace(stdout)
	if len(digits) != 18 || !isAllDigits(digits) {
		return "", fmt.Errorf("%w: unexpected fibcalc -last-digits 18 output %q", ErrFibCPUFailed, digits)
	}
	return digits, nil
}

// ComputeFullBigInt runs `<fibcalc> -n <N> -algo fast -q -machine` and parses F(n) into *big.Int.
func (a FibCPUAdapter) ComputeFullBigInt(ctx context.Context, bin string, n uint64) (*big.Int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if bin == "" {
		return nil, fmt.Errorf("%w: empty fibcalc path; pass --fibcpu-bin PATH or --no-fibcpu", ErrFibCPUNotFound)
	}
	runner := a.Runner
	if runner == nil {
		runner = execFibCPURunner{}
	}
	stdout, stderr, err := runner.Run(ctx, bin,
		"-n", strconv.FormatUint(n, 10),
		"-algo", "fast",
		"-q",
		"-machine",
	)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w (%s)", ErrFibCPUFailed, err, strings.TrimSpace(stderr))
	}
	dec := strings.TrimSpace(stdout)
	if dec == "" {
		return nil, fmt.Errorf("%w: malformed fibcalc decimal output", ErrFibCPUFailed)
	}
	val, pErr := parseDecimalBigIntContext(ctx, dec)
	if pErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w", ErrFibCPUFailed, pErr)
	}
	return val, nil
}

const (
	// decimalChunkDigits fits 19 base-10 digits exactly inside uint64 (10^19 < 2^64).
	decimalChunkDigits = 19
	// decimalLeafChunks groups 16 chunks of 19 digits (304 digits) per base leaf big.Int.
	decimalLeafChunks = 16
	decimalLeafDigits = decimalChunkDigits * decimalLeafChunks
	ten19Uint64       = uint64(10_000_000_000_000_000_000)
)

// parseDecimalBigIntContext validates ASCII digits and converts dec to *big.Int using
// bottom-up power-of-2 pairing with a single squaring per level (zero big.Int.Exp calls),
// parallelized across GOMAXPROCS workers and responsive to ctx cancellation.
func parseDecimalBigIntContext(ctx context.Context, dec string) (*big.Int, error) {
	if dec == "" {
		return nil, errors.New("empty decimal string")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(dec) <= decimalChunkDigits {
		v, ok := parseDigitsUint64(dec)
		if !ok {
			return nil, errors.New("malformed fibcalc decimal output")
		}
		return new(big.Int).SetUint64(v), nil
	}
	if len(dec) <= decimalLeafDigits {
		v, ok := parseDecimalLeaf(dec)
		if !ok {
			return nil, errors.New("malformed fibcalc decimal output")
		}
		return v, nil
	}

	leaves, err := parseDecimalLeavesParallel(ctx, dec)
	if err != nil {
		return nil, err
	}
	return reduceDecimalLeaves(ctx, leaves)
}

func parseDigitsUint64(s string) (uint64, bool) {
	if s == "" || len(s) > decimalChunkDigits {
		return 0, false
	}
	var v uint64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + uint64(c-'0')
	}
	return v, true
}

func parseDecimalLeaf(s string) (*big.Int, bool) {
	rem := len(s) % decimalChunkDigits
	acc := new(big.Int)
	pos := 0
	if rem > 0 {
		v, ok := parseDigitsUint64(s[:rem])
		if !ok {
			return nil, false
		}
		acc.SetUint64(v)
		pos = rem
	}
	var (
		ten19 = new(big.Int).SetUint64(ten19Uint64)
		chunk = new(big.Int)
	)
	for pos < len(s) {
		v, ok := parseDigitsUint64(s[pos : pos+decimalChunkDigits])
		if !ok {
			return nil, false
		}
		if acc.Sign() != 0 {
			acc.Mul(acc, ten19)
		}
		chunk.SetUint64(v)
		acc.Add(acc, chunk)
		pos += decimalChunkDigits
	}
	return acc, true
}

func parseDecimalLeavesParallel(ctx context.Context, dec string) ([]*big.Int, error) {
	// Align full decimalLeafDigits blocks from the least-significant (right) end
	// so every pair merge at level L multiplies by exact 10^(decimalLeafDigits * 2^L).
	nLeaves := (len(dec) + decimalLeafDigits - 1) / decimalLeafDigits
	firstLen := len(dec) - (nLeaves-1)*decimalLeafDigits
	leaves := make([]*big.Int, nLeaves)

	workers := min(runtime.GOMAXPROCS(0), nLeaves)
	if workers <= 1 || nLeaves < 8 {
		return parseDecimalLeavesRange(ctx, dec, firstLen, leaves)
	}

	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	chunkSize := (nLeaves + workers - 1) / workers
	for w := 0; w < workers; w++ {
		lo := w * chunkSize
		if lo >= nLeaves {
			break
		}
		hi := min(lo+chunkSize, nLeaves)
		wg.Add(1)
		go func(start, end int) {
			defer wg.Done()
			for idx := start; idx < end; idx++ {
				if cErr := ctx.Err(); cErr != nil {
					errOnce.Do(func() { firstErr = cErr })
					return
				}
				sub := leafSlice(dec, firstLen, idx)
				v, ok := parseDecimalLeaf(sub)
				if !ok {
					errOnce.Do(func() { firstErr = errors.New("malformed fibcalc decimal output") })
					return
				}
				leaves[idx] = v
			}
		}(lo, hi)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return leaves, nil
}

func parseDecimalLeavesRange(ctx context.Context, dec string, firstLen int, leaves []*big.Int) ([]*big.Int, error) {
	for idx := range leaves {
		if cErr := ctx.Err(); cErr != nil {
			return nil, cErr
		}
		v, ok := parseDecimalLeaf(leafSlice(dec, firstLen, idx))
		if !ok {
			return nil, errors.New("malformed fibcalc decimal output")
		}
		leaves[idx] = v
	}
	return leaves, nil
}

func leafSlice(dec string, firstLen, idx int) string {
	if idx == 0 {
		return dec[:firstLen]
	}
	start := firstLen + (idx-1)*decimalLeafDigits
	return dec[start : start+decimalLeafDigits]
}

var (
	baseLeafPow10Once sync.Once
	baseLeafPow10Val  *big.Int
)

func getBaseLeafPow10() *big.Int {
	baseLeafPow10Once.Do(func() {
		p := new(big.Int).SetUint64(ten19Uint64)
		// decimalLeafChunks = 16 = 2^4 => 4 squarings produce exact 10^304.
		for i := 0; i < 4; i++ {
			p.Mul(p, p)
		}
		baseLeafPow10Val = p
	})
	return baseLeafPow10Val
}

func reduceDecimalLeaves(ctx context.Context, cur []*big.Int) (*big.Int, error) {
	pow := getBaseLeafPow10()
	for len(cur) > 1 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Pair from the right so every pair's right child has exact width decimalLeafDigits * 2^level.
		// If len(cur) is odd, cur[0] (the leftmost partial/full block) carries forward unmodified.
		offset := len(cur) & 1
		pairs := len(cur) / 2
		next := make([]*big.Int, offset+pairs)
		if offset == 1 {
			next[0] = cur[0]
		}
		if err := mergeDecimalLevel(ctx, cur, next, offset, pairs, pow); err != nil {
			return nil, err
		}
		cur = next
		if len(cur) > 1 {
			pow = new(big.Int).Mul(pow, pow)
		}
	}
	return cur[0], nil
}

func mergeDecimalLevel(ctx context.Context, cur, next []*big.Int, offset, pairs int, pow *big.Int) error {
	workers := min(runtime.GOMAXPROCS(0), pairs)
	if workers <= 1 || pairs < 2 {
		for p := 0; p < pairs; p++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			hi := cur[offset+2*p]
			lo := cur[offset+2*p+1]
			hi.Mul(hi, pow)
			hi.Add(hi, lo)
			next[offset+p] = hi
		}
		return nil
	}

	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	chunk := (pairs + workers - 1) / workers
	for w := 0; w < workers; w++ {
		loP := w * chunk
		if loP >= pairs {
			break
		}
		hiP := min(loP+chunk, pairs)
		wg.Add(1)
		go func(start, end int) {
			defer wg.Done()
			for p := start; p < end; p++ {
				if err := ctx.Err(); err != nil {
					errOnce.Do(func() { firstErr = err })
					return
				}
				hi := cur[offset+2*p]
				lo := cur[offset+2*p+1]
				hi.Mul(hi, pow)
				hi.Add(hi, lo)
				next[offset+p] = hi
			}
		}(loP, hiP)
	}
	wg.Wait()
	return firstErr
}

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

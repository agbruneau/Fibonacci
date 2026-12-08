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

func (execFibCPURunner) Run(ctx context.Context, bin string, args ...string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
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
		if ctx != nil && ctx.Err() != nil {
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
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w (%s)", ErrFibCPUFailed, err, strings.TrimSpace(stderr))
	}
	dec := strings.TrimSpace(stdout)
	if dec == "" || !isAllDigits(dec) {
		return nil, fmt.Errorf("%w: malformed fibcalc decimal output", ErrFibCPUFailed)
	}
	val, ok := parseDecimalBigInt(dec)
	if !ok {
		return nil, fmt.Errorf("%w: failed to parse decimal output", ErrFibCPUFailed)
	}
	return val, nil
}

const decimalBaseCaseDigits = 4096

func parseDecimalBigInt(dec string) (*big.Int, bool) {
	if dec == "" {
		return nil, false
	}
	if len(dec) <= decimalBaseCaseDigits {
		return new(big.Int).SetString(dec, 10)
	}
	pow10Cache := make(map[int]*big.Int, 32)
	ten := big.NewInt(10)
	getPow10 := func(exp int) *big.Int {
		if p, ok := pow10Cache[exp]; ok {
			return p
		}
		p := new(big.Int).Exp(ten, big.NewInt(int64(exp)), nil)
		pow10Cache[exp] = p
		return p
	}
	var rec func(s string) (*big.Int, bool)
	rec = func(s string) (*big.Int, bool) {
		if len(s) <= decimalBaseCaseDigits {
			return new(big.Int).SetString(s, 10)
		}
		mid := len(s) / 2
		hi, okHi := rec(s[:mid])
		lo, okLo := rec(s[mid:])
		if !okHi || !okLo {
			return nil, false
		}
		hi.Mul(hi, getPow10(len(s)-mid))
		hi.Add(hi, lo)
		return hi, true
	}
	return rec(dec)
}

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

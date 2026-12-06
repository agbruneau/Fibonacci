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
	// ErrFibGoNotFound indicates the local fibcalc binary could not be located.
	ErrFibGoNotFound = errors.New("fibcalc binary not found")
	// ErrFibGoFailed indicates fibcalc ran and returned an error or malformed output.
	ErrFibGoFailed = errors.New("fibcalc execution failed")
)

// FibGoRunner executes a local fibcalc invocation for testability and production use.
type FibGoRunner interface {
	Run(ctx context.Context, bin string, args ...string) (stdout string, stderr string, err error)
}

type execFibGoRunner struct{}

func (execFibGoRunner) Run(ctx context.Context, bin string, args ...string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

// FibGoAdapter invokes the local FibGo fibcalc binary with named flags only.
type FibGoAdapter struct {
	Runner FibGoRunner
}

// ResolveFibGoBin resolves explicit --fibgo-bin or auto-discovers <FibAccelRoot>/../FibGo/fibcalc(.exe)
// per ADR-0001 D4. Missing binaries return ErrFibGoNotFound naming --fibgo-bin and --no-fibgo.
func ResolveFibGoBin(explicit string) (string, error) {
	if explicit != "" {
		return checkBinaryPath(explicit)
	}
	exe, err := os.Executable()
	if err == nil {
		return ResolveFibGoBinFromExe(exe)
	}
	return "", fmt.Errorf("%w: pass --fibgo-bin PATH or --no-fibgo", ErrFibGoNotFound)
}

// ResolveFibGoBinFromExe resolves <FibAccelRoot>/../FibGo/fibcalc(.exe) given the running executable path.
func ResolveFibGoBinFromExe(exe string) (string, error) {
	if exe != "" {
		if resolved, sErr := filepath.EvalSymlinks(exe); sErr == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		if filepath.Base(exeDir) == "build" {
			fibAccelRoot := filepath.Dir(exeDir)
			binName := "fibcalc"
			if runtime.GOOS == "windows" {
				binName += ".exe"
			}
			candidate := filepath.Join(filepath.Dir(fibAccelRoot), "FibGo", binName)
			if verified, cErr := checkBinaryPath(candidate); cErr == nil {
				return verified, nil
			}
		}
	}
	return "", fmt.Errorf("%w: pass --fibgo-bin PATH or --no-fibgo", ErrFibGoNotFound)
}

func checkBinaryPath(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("%w (%s): pass --fibgo-bin PATH or --no-fibgo", ErrFibGoNotFound, path)
	}
	return path, nil
}

// CrossCheckLastDigits18 runs `<fibcalc> -n <N> -last-digits 18 -q -machine` and validates
// the 18 zero-padded ASCII decimal digits returned on stdout.
func (a FibGoAdapter) CrossCheckLastDigits18(ctx context.Context, bin string, n uint64) (string, error) {
	if bin == "" {
		return "", fmt.Errorf("%w: empty fibcalc path; pass --fibgo-bin PATH or --no-fibgo", ErrFibGoNotFound)
	}
	runner := a.Runner
	if runner == nil {
		runner = execFibGoRunner{}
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
		return "", fmt.Errorf("%w: %w (%s)", ErrFibGoFailed, err, strings.TrimSpace(stderr))
	}
	digits := strings.TrimSpace(stdout)
	if len(digits) != 18 || !isAllDigits(digits) {
		return "", fmt.Errorf("%w: unexpected fibcalc -last-digits 18 output %q", ErrFibGoFailed, digits)
	}
	return digits, nil
}

// ComputeFullBigInt runs `<fibcalc> -n <N> -algo fast -q -machine` and parses F(n) into *big.Int.
func (a FibGoAdapter) ComputeFullBigInt(ctx context.Context, bin string, n uint64) (*big.Int, error) {
	if bin == "" {
		return nil, fmt.Errorf("%w: empty fibcalc path; pass --fibgo-bin PATH or --no-fibgo", ErrFibGoNotFound)
	}
	runner := a.Runner
	if runner == nil {
		runner = execFibGoRunner{}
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
		return nil, fmt.Errorf("%w: %w (%s)", ErrFibGoFailed, err, strings.TrimSpace(stderr))
	}
	dec := strings.TrimSpace(stdout)
	if dec == "" || !isAllDigits(dec) {
		return nil, fmt.Errorf("%w: malformed fibcalc decimal output", ErrFibGoFailed)
	}
	val, ok := new(big.Int).SetString(dec, 10)
	if !ok {
		return nil, fmt.Errorf("%w: failed to parse decimal output", ErrFibGoFailed)
	}
	return val, nil
}

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

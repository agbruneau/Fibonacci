package oracle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// MaxFibCPUParityN is the maximum Fibonacci index supported for full FibCPU binary parity.
	MaxFibCPUParityN     uint64 = 100_000_000
	maxFibCPUStderrBytes        = 64 * 1024
	fibCPUWaitDelay             = 5 * time.Second
	fibcHeaderSize              = 24
	fibcStreamChunkBytes        = 64 * 1024
)

var (
	// ErrFibCPUNotFound indicates the local fibcalc binary could not be located.
	ErrFibCPUNotFound = errors.New("fibcalc binary not found")
	// ErrFibCPUFailed indicates fibcalc ran and returned an error or malformed FIBC v1 output.
	ErrFibCPUFailed = errors.New("fibcalc execution failed")
)

// FibCPURunner executes a local fibcalc invocation returning raw stdout bytes and bounded stderr.
type FibCPURunner interface {
	Run(ctx context.Context, bin string, args ...string) (stdout []byte, stderr string, err error)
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

// FibCPUAdapter invokes the local FibCPU fibcalc binary in canonical FIBC v1 binary mode.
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

// ComputeFIBCSHA256 runs `<fibcalc> -n <N> -algo fast -format bin -q`, validates the canonical
// FIBC v1 binary frame emitted on stdout in O(1) memory, and returns its lowercase SHA-256 hex digest.
func (a FibCPUAdapter) ComputeFIBCSHA256(ctx context.Context, bin string, n uint64) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if bin == "" {
		return "", fmt.Errorf("%w: empty fibcalc path; pass --fibcpu-bin PATH or --no-fibcpu", ErrFibCPUNotFound)
	}
	args := []string{
		"-n", strconv.FormatUint(n, 10),
		"-algo", "fast",
		"-format", "bin",
		"-q",
	}

	if a.Runner != nil {
		stdout, stderr, err := a.Runner.Run(ctx, bin, args...)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("%w: %w (%s)", ErrFibCPUFailed, err, strings.TrimSpace(stderr))
		}
		shaHex, hErr := hashValidatedFIBCStream(ctx, bytes.NewReader(stdout), n)
		if hErr != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("%w: %w", ErrFibCPUFailed, hErr)
		}
		return shaHex, nil
	}

	return streamFibCalcFIBC(ctx, bin, args, n)
}

func streamFibCalcFIBC(ctx context.Context, bin string, args []string, expectedN uint64) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = fibCPUWaitDelay
	errBuf := limitedBuffer{cap: maxFibCPUStderrBytes}
	cmd.Stderr = &errBuf
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("%w: stdout pipe: %w", ErrFibCPUFailed, err)
	}
	if startErr := cmd.Start(); startErr != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %w", ErrFibCPUFailed, startErr)
	}

	shaHex, hashErr := hashValidatedFIBCStream(ctx, stdoutPipe, expectedN)
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if waitErr != nil {
		return "", fmt.Errorf("%w: %w (%s)", ErrFibCPUFailed, waitErr, strings.TrimSpace(errBuf.buf.String()))
	}
	if hashErr != nil {
		return "", fmt.Errorf("%w: %w", ErrFibCPUFailed, hashErr)
	}
	return shaHex, nil
}

func hashValidatedFIBCStream(ctx context.Context, r io.Reader, expectedN uint64) (string, error) {
	var rawHdr [fibcHeaderSize]byte
	if _, err := io.ReadFull(r, rawHdr[:]); err != nil {
		return "", fmt.Errorf("truncated FIBC header: %w", err)
	}
	if string(rawHdr[0:4]) != "FIBC" {
		return "", fmt.Errorf("bad FIBC magic %x", rawHdr[0:4])
	}
	if ver := binary.LittleEndian.Uint32(rawHdr[4:8]); ver != 1 {
		return "", fmt.Errorf("unsupported FIBC version %d", ver)
	}
	hdrN := binary.LittleEndian.Uint64(rawHdr[8:16])
	if hdrN != expectedN {
		return "", fmt.Errorf("FIBC header n=%d != requested %d", hdrN, expectedN)
	}
	bitlen := binary.LittleEndian.Uint64(rawHdr[16:24])
	if (bitlen == 0) != (hdrN == 0) {
		return "", fmt.Errorf("invalid FIBC header (n=%d bitlen=%d)", hdrN, bitlen)
	}

	hasher := sha256.New()
	_, _ = hasher.Write(rawHdr[:])

	var limbs uint64
	if bitlen > 0 {
		limbs = (bitlen-1)/64 + 1
	}
	if limbs > 0 {
		if err := hashValidatedFIBCPayload(ctx, r, hasher, limbs, bitlen); err != nil {
			return "", err
		}
	}

	var extra [1]byte
	if nExtra, eErr := r.Read(extra[:]); nExtra > 0 {
		return "", errors.New("unexpected trailing bytes after FIBC payload")
	} else if eErr != nil && !errors.Is(eErr, io.EOF) {
		return "", eErr
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func hashValidatedFIBCPayload(ctx context.Context, r io.Reader, hasher io.Writer, limbs, bitlen uint64) error {
	buf := make([]byte, fibcStreamChunkBytes)
	const chunkLimbs = uint64(fibcStreamChunkBytes / 8)
	remaining := limbs
	var topLimb uint64

	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := min(remaining, chunkLimbs)
		nBytes := int(batch * 8)
		if _, err := io.ReadFull(r, buf[:nBytes]); err != nil {
			return fmt.Errorf("truncated FIBC payload: %w", err)
		}
		_, _ = hasher.Write(buf[:nBytes])
		remaining -= batch
		if remaining == 0 {
			topLimb = binary.LittleEndian.Uint64(buf[nBytes-8 : nBytes])
		}
	}

	if topLimb == 0 {
		return errors.New("FIBC leading zero limb")
	}
	actualBits := 64*(limbs-1) + uint64(bits.Len64(topLimb))
	if actualBits != bitlen {
		return fmt.Errorf("FIBC bitlen mismatch (header=%d actual=%d)", bitlen, actualBits)
	}
	return nil
}

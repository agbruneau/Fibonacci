package runner

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/tests/fibc"
)

const (
	// fibgpuExportThresholdN is the upper bound for exporting a physical .fibc file
	// during ComputeFIBC on FibGPU targets. Above this threshold (e.g. 100M..10B),
	// we rely on FibGPU's COMMIT+PROOF verified JSON to avoid writing up to 868 MB to disk.
	fibgpuExportThresholdN uint64 = 10_000_000

	maxCapturedStderrBytes = 32 * 1024
	maxRawCaptureBytes     = 16 * 1024 * 1024
)

// ErrColabForbidden is returned if any caller attempts to invoke FibGPU against Colab (0-CU guard).
var ErrColabForbidden = errors.New("runner: Colab execution is forbidden in consolidated tests (strict 0-CU guard)")

// ComputeResult holds the unified verification and timing output of ComputeFIBC.
type ComputeResult struct {
	Target       TargetID
	N            uint64
	SHA256       [32]byte
	SHA256Hex    string
	Bitlen       uint64
	NumLimbs     uint64
	Low64        uint64
	HasLow64     bool
	Residues     []uint64
	Sci          string // populated when available (e.g. FibGPU JSON)
	Verified     bool   // true if FIBC streamed & validated OR FibGPU COMMIT+PROOF verified
	MaxROE       *float64
	Duration     time.Duration
	ComputeMS    float64
	VerifyMS     float64
	FrameSummary *fibc.FrameSummary
}

// VerifyResult represents the JSON output of `fibgpu verify --no-fibcpu --json`.
type VerifyResult struct {
	SchemaVersion        int           `json:"schema_version"`
	File                 string        `json:"file"`
	N                    uint64        `json:"n"`
	Bitlen               uint64        `json:"bitlen"`
	NumLimbs             uint64        `json:"num_limbs"`
	SHA256               string        `json:"sha256"`
	Sci                  string        `json:"sci"`
	Verified             bool          `json:"verified"`
	ChallengePrimesCount int           `json:"challenge_primes_count"`
	FibCPUCrossCheck     *bool         `json:"fibcpu_cross_check"`
	ParityOK             *bool         `json:"parity_ok"`
	VerifyMS             float64       `json:"verify_ms"`
	Duration             time.Duration `json:"-"`
}

// RawResult captures stdout, stderr, exit code, and wall time for RunRaw.
type RawResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	Duration time.Duration
}

type fibgpuRunJSON struct {
	SchemaVersion        int      `json:"schema_version"`
	N                    uint64   `json:"n"`
	Engine               string   `json:"engine"`
	Target               string   `json:"target"`
	Accelerator          string   `json:"accelerator"`
	Bitlen               uint64   `json:"bitlen"`
	NumLimbs             uint64   `json:"num_limbs"`
	SHA256               string   `json:"sha256"`
	Sci                  string   `json:"sci"`
	MaxROE               *float64 `json:"max_roe"`
	Verified             bool     `json:"verified"`
	ChallengePrimesCount int      `json:"challenge_primes_count"`
	CassiniOK            bool     `json:"cassini_ok"`
	DoublingOK           bool     `json:"doubling_ok"`
	ComputeMS            float64  `json:"compute_ms"`
	VerifyMS             float64  `json:"verify_ms"`
	WallMS               float64  `json:"wall_ms"`
	CUDelta              float64  `json:"cu_delta"`
}

// ComputeFIBC computes F(n) on target id and validates the result.
//
// For FibCPU and FibPolyglotte targets, stdout is streamed directly into
// fibc.ValidateFrame in O(1) RAM while capturing bounded stderr.
// For FibGPU targets, `fibgpu run --target local --no-fibcpu --json` is executed;
// when n <= 10_000_000, a temporary .fibc file is also exported via `--export-bin`
// and validated byte-for-byte with fibc.ValidateFrame.
func (e *Environment) ComputeFIBC(ctx context.Context, id TargetID, n uint64, primes []uint64) (ComputeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := e.requireAvailable(id)
	if err != nil {
		return ComputeResult{}, err
	}
	if primes == nil {
		primes = fibc.DefaultPrimes[:]
	}

	switch info.Approach {
	case ApproachFibCPU:
		return e.computeFIBCSingleStream(ctx, id, n, primes, e.buildFibCPUComputeCmd(ctx, id, n))
	case ApproachFibPolyglotte:
		cmd, err := e.buildPolyCmd(ctx, id, "--format", "bin", strconv.FormatUint(n, 10))
		if err != nil {
			return ComputeResult{}, err
		}
		return e.computeFIBCSingleStream(ctx, id, n, primes, cmd)
	case ApproachFibGPU:
		return e.computeFIBCGPU(ctx, id, n, primes)
	default:
		return ComputeResult{}, fmt.Errorf("runner: unsupported approach %q for target %q", info.Approach, id)
	}
}

func (e *Environment) computeFIBCSingleStream(
	ctx context.Context,
	id TargetID,
	n uint64,
	primes []uint64,
	cmd *exec.Cmd,
) (ComputeResult, error) {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ComputeResult{}, fmt.Errorf("%s: stdout pipe: %w", id, err)
	}
	stderr := newLimitedBuffer(maxCapturedStderrBytes)
	cmd.Stderr = stderr

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return ComputeResult{}, fmt.Errorf("%s: start: %w", id, err)
	}

	summary, parseErr := fibc.ValidateFrame(stdout, primes)
	// Drain any residual bytes only if validation failed early so child can exit cleanly.
	if parseErr != nil {
		_, _ = io.Copy(io.Discard, stdout)
	}
	waitErr := cmd.Wait()
	elapsed := time.Since(start)

	if waitErr != nil {
		return ComputeResult{}, formatProcessError(id, waitErr, stderr.String(), parseErr)
	}
	if parseErr != nil {
		return ComputeResult{}, fmt.Errorf("%s: validate FIBC frame for N=%d: %w (stderr=%q)", id, n, parseErr, strings.TrimSpace(stderr.String()))
	}
	if summary.N != n {
		return ComputeResult{}, fmt.Errorf("%s: FIBC frame N mismatch: got %d, want %d", id, summary.N, n)
	}

	verified := true
	if len(primes) > 0 {
		if err := fibc.VerifyResidues(n, primes, summary.Residues); err != nil {
			return ComputeResult{}, fmt.Errorf("%s: residue verification failed for N=%d: %w", id, n, err)
		}
	}

	sumCopy := summary
	return ComputeResult{
		Target:       id,
		N:            summary.N,
		SHA256:       summary.SHA256,
		SHA256Hex:    hex.EncodeToString(summary.SHA256[:]),
		Bitlen:       summary.Bitlen,
		NumLimbs:     summary.NumLimbs,
		Low64:        summary.Low64,
		HasLow64:     true,
		Residues:     summary.Residues,
		Verified:     verified,
		Duration:     elapsed,
		ComputeMS:    float64(elapsed.Microseconds()) / 1000.0,
		FrameSummary: &sumCopy,
	}, nil
}

func (e *Environment) computeFIBCGPU(ctx context.Context, id TargetID, n uint64, primes []uint64) (ComputeResult, error) {
	engine, ok := fibGPUEngine(id)
	if !ok {
		return ComputeResult{}, fmt.Errorf("runner: unknown FibGPU target %q", id)
	}

	var tmpDir, hostExportPath, cliExportPath string
	if n <= fibgpuExportThresholdN {
		var err error
		tmpDir, err = os.MkdirTemp("", "fibgpu-export-*")
		if err != nil {
			return ComputeResult{}, fmt.Errorf("%s: create temp dir: %w", id, err)
		}
		defer func() { _ = os.RemoveAll(tmpDir) }()
		hostExportPath = filepath.Join(tmpDir, fmt.Sprintf("fib_%d.fibc", n))
		cliExportPath = hostExportPath
		if e.UseWSLForFibGPU {
			cliExportPath = ToWSLPath(hostExportPath)
		}
	}

	args := e.buildFibGPURunArgs(ctx, engine, n, 7, cliExportPath)
	cmd := e.buildFibGPUCmd(ctx, args...)

	var stdout bytes.Buffer
	stderr := newLimitedBuffer(maxCapturedStderrBytes)
	cmd.Stdout = &stdout
	cmd.Stderr = stderr

	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start)
	if runErr != nil {
		return ComputeResult{}, formatProcessError(id, runErr, stderr.String(), nil)
	}

	gpuRes, err := parseFibGPURunJSON(stdout.Bytes())
	if err != nil {
		return ComputeResult{}, fmt.Errorf("%s: parse fibgpu JSON: %w (stdout=%q stderr=%q)", id, err, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	if gpuRes.CUDelta != 0 {
		return ComputeResult{}, fmt.Errorf("%s: 0-CU guard violated: cu_delta=%v", id, gpuRes.CUDelta)
	}
	if gpuRes.N != n {
		return ComputeResult{}, fmt.Errorf("%s: JSON N mismatch: got %d, want %d", id, gpuRes.N, n)
	}
	if !gpuRes.Verified {
		return ComputeResult{}, fmt.Errorf("%s: fibgpu reported verified=false for N=%d", id, n)
	}
	shaBytes, err := decodeSHA256Hex(gpuRes.SHA256)
	if err != nil {
		return ComputeResult{}, fmt.Errorf("%s: invalid sha256 %q: %w", id, gpuRes.SHA256, err)
	}

	res := ComputeResult{
		Target:    id,
		N:         gpuRes.N,
		SHA256:    shaBytes,
		SHA256Hex: strings.ToLower(gpuRes.SHA256),
		Bitlen:    gpuRes.Bitlen,
		NumLimbs:  gpuRes.NumLimbs,
		Sci:       gpuRes.Sci,
		Verified:  gpuRes.Verified,
		MaxROE:    gpuRes.MaxROE,
		Duration:  elapsed,
		ComputeMS: gpuRes.ComputeMS,
		VerifyMS:  gpuRes.VerifyMS,
	}

	if hostExportPath != "" {
		f, err := os.Open(hostExportPath)
		if err != nil {
			return ComputeResult{}, fmt.Errorf("%s: open exported FIBC %s: %w", id, hostExportPath, err)
		}
		summary, parseErr := fibc.ValidateFrame(f, primes)
		closeErr := f.Close()
		if parseErr != nil {
			return ComputeResult{}, fmt.Errorf("%s: validate exported FIBC %s: %w", id, hostExportPath, parseErr)
		}
		if closeErr != nil {
			return ComputeResult{}, fmt.Errorf("%s: close exported FIBC %s: %w", id, hostExportPath, closeErr)
		}
		if summary.N != n || summary.Bitlen != gpuRes.Bitlen || summary.NumLimbs != gpuRes.NumLimbs || summary.SHA256 != shaBytes {
			return ComputeResult{}, fmt.Errorf("%s: exported FIBC metadata disagrees with fibgpu JSON (file sha=%x bitlen=%d, json sha=%s bitlen=%d)",
				id, summary.SHA256, summary.Bitlen, gpuRes.SHA256, gpuRes.Bitlen)
		}
		if len(primes) > 0 {
			if err := fibc.VerifyResidues(n, primes, summary.Residues); err != nil {
				return ComputeResult{}, fmt.Errorf("%s: exported FIBC residue mismatch for N=%d: %w", id, n, err)
			}
		}
		sumCopy := summary
		res.Low64 = summary.Low64
		res.HasLow64 = true
		res.Residues = summary.Residues
		res.FrameSummary = &sumCopy
	}

	return res, nil
}

// ComputeFIBCFile computes F(n) on target id, writes a real FIBC v1 file to outPath,
// and validates the file on disk with fibc.ValidateFrame.
func (e *Environment) ComputeFIBCFile(ctx context.Context, id TargetID, n uint64, outPath string) (fibc.FrameSummary, time.Duration, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := e.requireAvailable(id)
	if err != nil {
		return fibc.FrameSummary{}, 0, err
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return fibc.FrameSummary{}, 0, fmt.Errorf("resolve outPath %q: %w", outPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return fibc.FrameSummary{}, 0, fmt.Errorf("create parent dir for %q: %w", absOut, err)
	}

	start := time.Now()
	switch info.Approach {
	case ApproachFibCPU:
		algo, _ := fibCPUAlgo(id)
		args := []string{"-n", strconv.FormatUint(n, 10), "-algo", algo, "-format", "bin", "-q", "-o", absOut}
		args = appendFibCPUTimeoutArg(ctx, args, n)
		cmd := exec.CommandContext(ctx, e.FibCPUBin, args...)
		stderr := newLimitedBuffer(maxCapturedStderrBytes)
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			return fibc.FrameSummary{}, time.Since(start), formatProcessError(id, err, stderr.String(), nil)
		}
	case ApproachFibPolyglotte:
		cmd, err := e.buildPolyCmd(ctx, id, "--format", "bin", strconv.FormatUint(n, 10))
		if err != nil {
			return fibc.FrameSummary{}, 0, err
		}
		f, err := os.Create(absOut)
		if err != nil {
			return fibc.FrameSummary{}, 0, fmt.Errorf("create %q: %w", absOut, err)
		}
		stderr := newLimitedBuffer(maxCapturedStderrBytes)
		cmd.Stdout = f
		cmd.Stderr = stderr
		runErr := cmd.Run()
		closeErr := f.Close()
		if runErr != nil {
			_ = os.Remove(absOut)
			return fibc.FrameSummary{}, time.Since(start), formatProcessError(id, runErr, stderr.String(), nil)
		}
		if closeErr != nil {
			return fibc.FrameSummary{}, time.Since(start), fmt.Errorf("close %q: %w", absOut, closeErr)
		}
	case ApproachFibGPU:
		engine, _ := fibGPUEngine(id)
		cliPath := absOut
		if e.UseWSLForFibGPU {
			cliPath = ToWSLPath(absOut)
		}
		args := e.buildFibGPURunArgs(ctx, engine, n, 7, cliPath)
		cmd := e.buildFibGPUCmd(ctx, args...)
		var stdout bytes.Buffer
		stderr := newLimitedBuffer(maxCapturedStderrBytes)
		cmd.Stdout = &stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			return fibc.FrameSummary{}, time.Since(start), formatProcessError(id, err, stderr.String(), nil)
		}
		gpuRes, err := parseFibGPURunJSON(stdout.Bytes())
		if err != nil {
			return fibc.FrameSummary{}, time.Since(start), fmt.Errorf("%s: parse fibgpu JSON: %w", id, err)
		}
		if !gpuRes.Verified {
			return fibc.FrameSummary{}, time.Since(start), fmt.Errorf("%s: fibgpu reported verified=false for N=%d", id, n)
		}
	default:
		return fibc.FrameSummary{}, 0, fmt.Errorf("runner: unsupported approach %q", info.Approach)
	}
	elapsed := time.Since(start)

	f, err := os.Open(absOut)
	if err != nil {
		return fibc.FrameSummary{}, elapsed, fmt.Errorf("%s: open written file %q: %w", id, absOut, err)
	}
	summary, parseErr := fibc.ValidateFrame(f, fibc.DefaultPrimes[:])
	closeErr := f.Close()
	if parseErr != nil {
		return fibc.FrameSummary{}, elapsed, fmt.Errorf("%s: validate written FIBC file %q: %w", id, absOut, parseErr)
	}
	if closeErr != nil {
		return fibc.FrameSummary{}, elapsed, fmt.Errorf("%s: close written FIBC file %q: %w", id, absOut, closeErr)
	}
	if summary.N != n {
		return fibc.FrameSummary{}, elapsed, fmt.Errorf("%s: file FIBC N mismatch: got %d, want %d", id, summary.N, n)
	}
	if err := fibc.VerifyResidues(n, fibc.DefaultPrimes[:], summary.Residues); err != nil {
		return fibc.FrameSummary{}, elapsed, fmt.Errorf("%s: file residue check failed: %w", id, err)
	}
	return summary, elapsed, nil
}

// ComputeSci returns the O(1) scientific-notation string for F(n) at the requested
// precision (1..34; 0 defaults to 7).
func (e *Environment) ComputeSci(ctx context.Context, id TargetID, n uint64, precision int) (string, time.Duration, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if precision == 0 {
		precision = 7
	}
	if precision < 1 || precision > 34 {
		return "", 0, fmt.Errorf("runner: precision must be in [1, 34], got %d", precision)
	}
	info, err := e.requireAvailable(id)
	if err != nil {
		return "", 0, err
	}

	var cmd *exec.Cmd
	switch info.Approach {
	case ApproachFibCPU:
		algo, _ := fibCPUAlgo(id)
		args := []string{
			"-n", strconv.FormatUint(n, 10),
			"-algo", algo,
			"-format", "sci",
			"-precision", strconv.Itoa(precision),
			"-q",
		}
		args = appendFibCPUTimeoutArg(ctx, args, n)
		cmd = exec.CommandContext(ctx, e.FibCPUBin, args...)
	case ApproachFibPolyglotte:
		cmd, err = e.buildPolyCmd(ctx, id, "--format", "exp", "--precision", strconv.Itoa(precision), strconv.FormatUint(n, 10))
		if err != nil {
			return "", 0, err
		}
	case ApproachFibGPU:
		engine, _ := fibGPUEngine(id)
		args := e.buildFibGPURunArgs(ctx, engine, n, precision, "")
		cmd = e.buildFibGPUCmd(ctx, args...)
	default:
		return "", 0, fmt.Errorf("runner: unsupported approach %q", info.Approach)
	}

	var stdout bytes.Buffer
	stderr := newLimitedBuffer(maxCapturedStderrBytes)
	cmd.Stdout = &stdout
	cmd.Stderr = stderr

	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start)
	if runErr != nil {
		return "", elapsed, formatProcessError(id, runErr, stderr.String(), nil)
	}

	if info.Approach == ApproachFibGPU {
		gpuRes, err := parseFibGPURunJSON(stdout.Bytes())
		if err != nil {
			return "", elapsed, fmt.Errorf("%s: parse fibgpu JSON: %w", id, err)
		}
		if !gpuRes.Verified {
			return "", elapsed, fmt.Errorf("%s: fibgpu reported verified=false for N=%d", id, n)
		}
		return strings.TrimSpace(gpuRes.Sci), elapsed, nil
	}

	return strings.TrimSpace(stdout.String()), elapsed, nil
}

// ComputeListFIBC streams a multi-frame FIBC v1 list specification (e.g. "0..100",
// "90..100", or "0,1,2,10,93,94,1000") directly into fibc.ValidateStreamList in O(1) RAM.
func (e *Environment) ComputeListFIBC(ctx context.Context, id TargetID, spec string, primes []uint64) (fibc.StreamListSummary, time.Duration, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := e.requireAvailable(id)
	if err != nil {
		return fibc.StreamListSummary{}, 0, err
	}
	if !info.SupportsList {
		return fibc.StreamListSummary{}, 0, fmt.Errorf("runner: target %q does not support list mode", id)
	}
	if primes == nil {
		primes = fibc.DefaultPrimes[:]
	}

	var cmd *exec.Cmd
	switch info.Approach {
	case ApproachFibCPU:
		algo, _ := fibCPUAlgo(id)
		cmd = exec.CommandContext(ctx, e.FibCPUBin, "-list", spec, "-algo", algo, "-format", "bin", "-q")
	case ApproachFibPolyglotte:
		// Note: --algo is mutually exclusive with --list in FibPolyglotte.
		cmd, err = e.buildPolyCmd(ctx, id, "--list", "--format", "bin", spec)
		if err != nil {
			return fibc.StreamListSummary{}, 0, err
		}
	case ApproachFibGPU:
		engine, _ := fibGPUEngine(id)
		cmd = e.buildFibGPUCmd(ctx, "list", "--target", "local", "--engine", engine, "--no-fibcpu", "--format", "bin", "-q", spec)
	default:
		return fibc.StreamListSummary{}, 0, fmt.Errorf("runner: unsupported approach %q", info.Approach)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fibc.StreamListSummary{}, 0, fmt.Errorf("%s: stdout pipe: %w", id, err)
	}
	stderr := newLimitedBuffer(maxCapturedStderrBytes)
	cmd.Stderr = stderr

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return fibc.StreamListSummary{}, 0, fmt.Errorf("%s: start list: %w", id, err)
	}

	summary, parseErr := fibc.ValidateStreamList(stdout, primes)
	if parseErr != nil {
		_, _ = io.Copy(io.Discard, stdout)
	}
	waitErr := cmd.Wait()
	elapsed := time.Since(start)

	if waitErr != nil {
		return fibc.StreamListSummary{}, elapsed, formatProcessError(id, waitErr, stderr.String(), parseErr)
	}
	if parseErr != nil {
		return fibc.StreamListSummary{}, elapsed, fmt.Errorf("%s: validate FIBC stream list %q: %w (stderr=%q)", id, spec, parseErr, strings.TrimSpace(stderr.String()))
	}
	return summary, elapsed, nil
}

// VerifyWithFibGPU invokes the host-native `fibgpu(.exe) verify --no-fibcpu --precision P --json -q <fibcPath>`.
func (e *Environment) VerifyWithFibGPU(ctx context.Context, fibcPath string, precision int) (VerifyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !e.CanVerifyWithFibGPU() {
		return VerifyResult{}, errors.New("runner: native fibgpu binary not available for offline verify")
	}
	if precision == 0 {
		precision = 7
	}
	if precision < 1 || precision > 34 {
		return VerifyResult{}, fmt.Errorf("runner: precision must be in [1, 34], got %d", precision)
	}

	cmd := exec.CommandContext(
		ctx,
		e.FibGPUNativeBin,
		"verify",
		"--no-fibcpu",
		"--precision", strconv.Itoa(precision),
		"--json",
		"-q",
		fibcPath,
	)
	var stdout bytes.Buffer
	stderr := newLimitedBuffer(maxCapturedStderrBytes)
	cmd.Stdout = &stdout
	cmd.Stderr = stderr

	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start)
	if runErr != nil {
		return VerifyResult{}, formatProcessError("fibgpu:verify", runErr, stderr.String(), nil)
	}

	var res VerifyResult
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &res); err != nil {
		return VerifyResult{}, fmt.Errorf("fibgpu verify: parse JSON: %w (stdout=%q)", err, strings.TrimSpace(stdout.String()))
	}
	res.Duration = elapsed
	return res, nil
}

// RunRaw executes the target binary with arbitrary arguments, returning stdout, stderr,
// exit code, and duration. Non-zero child exit codes are returned in RawResult.ExitCode
// with err == nil so callers can assert negative/error contracts directly.
//
// For FibGPU targets, a strict 0-CU guard rejects any invocation referencing Colab.
func (e *Environment) RunRaw(ctx context.Context, id TargetID, args ...string) (RawResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := e.requireAvailable(id)
	if err != nil {
		return RawResult{}, err
	}

	var cmd *exec.Cmd
	switch info.Approach {
	case ApproachFibCPU:
		cmd = exec.CommandContext(ctx, e.FibCPUBin, args...)
	case ApproachFibPolyglotte:
		cmd, err = e.buildPolyCmd(ctx, id, args...)
		if err != nil {
			return RawResult{}, err
		}
	case ApproachFibGPU:
		if hasForbiddenColabArgs(args) {
			return RawResult{}, ErrColabForbidden
		}
		cmd = e.buildFibGPUCmd(ctx, args...)
	default:
		return RawResult{}, fmt.Errorf("runner: unsupported approach %q", info.Approach)
	}

	stdout := newLimitedBuffer(maxRawCaptureBytes)
	stderr := newLimitedBuffer(maxRawCaptureBytes)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start)

	res := RawResult{
		Stdout:   append([]byte(nil), stdout.Bytes()...),
		Stderr:   append([]byte(nil), stderr.Bytes()...),
		ExitCode: 0,
		Duration: elapsed,
	}

	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			return res, nil
		}
		return res, fmt.Errorf("%s: run raw: %w", id, runErr)
	}
	return res, nil
}

func (e *Environment) requireAvailable(id TargetID) (TargetInfo, error) {
	if e == nil {
		return TargetInfo{}, errors.New("runner: nil Environment")
	}
	info, ok := e.Targets[id]
	if !ok {
		return TargetInfo{}, fmt.Errorf("runner: unknown target %q", id)
	}
	if !info.Available {
		return TargetInfo{}, fmt.Errorf("runner: target %q unavailable: %s", id, info.SkipReason)
	}
	return info, nil
}

func (e *Environment) buildFibCPUComputeCmd(ctx context.Context, id TargetID, n uint64) *exec.Cmd {
	algo, _ := fibCPUAlgo(id)
	args := []string{"-n", strconv.FormatUint(n, 10), "-algo", algo, "-format", "bin", "-q"}
	args = appendFibCPUTimeoutArg(ctx, args, n)
	return exec.CommandContext(ctx, e.FibCPUBin, args...)
}

func appendFibCPUTimeoutArg(ctx context.Context, args []string, n uint64) []string {
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem > 5*time.Minute {
			return append(args, "-timeout", rem.Truncate(time.Second).String())
		}
	}
	if n >= 1_000_000_000 {
		return append(args, "-timeout", "15m")
	}
	return args
}

func (e *Environment) buildPolyCmd(ctx context.Context, id TargetID, args ...string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	switch id {
	case PolyGo:
		cmd = exec.CommandContext(ctx, e.PolyGoBin, args...)
	case PolyRust:
		cmd = exec.CommandContext(ctx, e.PolyRustBin, args...)
	case PolyTS:
		fullArgs := make([]string, 0, len(args)+1)
		fullArgs = append(fullArgs, e.PolyTSCli)
		fullArgs = append(fullArgs, args...)
		cmd = exec.CommandContext(ctx, e.NodeBin, fullArgs...)
	case PolyPy:
		fullArgs := make([]string, 0, len(args)+3)
		fullArgs = append(fullArgs, "-I", "-S", e.PolyPyScript)
		fullArgs = append(fullArgs, args...)
		cmd = exec.CommandContext(ctx, e.PythonBin, fullArgs...)
	default:
		return nil, fmt.Errorf("runner: unknown FibPolyglotte target %q", id)
	}
	cmd.Dir = e.FibPolyDir
	return cmd, nil
}

func (e *Environment) buildFibGPURunArgs(ctx context.Context, engine string, n uint64, precision int, exportBin string) []string {
	args := []string{
		"run",
		"--target", "local",
		"--engine", engine,
		"--no-fibcpu",
		"--precision", strconv.Itoa(precision),
		"--json",
		"-q",
	}
	if engine == "cuda-cufft" {
		args = append(args, "--allow-slow-fp64")
	}
	if exportBin != "" {
		args = append(args, "--export-bin", exportBin)
	}
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem > 15*time.Minute {
			args = append(args, "--timeout", rem.Truncate(time.Second).String())
		}
	}
	args = append(args, strconv.FormatUint(n, 10))
	return args
}

func (e *Environment) buildFibGPUCmd(ctx context.Context, args ...string) *exec.Cmd {
	if e.UseWSLForFibGPU {
		wslArgs := make([]string, 0, len(args)+2)
		wslArgs = append(wslArgs, "-e", e.FibGPULocalBin)
		wslArgs = append(wslArgs, args...)
		return exec.CommandContext(ctx, "wsl", wslArgs...)
	}
	return exec.CommandContext(ctx, e.FibGPULocalBin, args...)
}

func hasForbiddenColabArgs(args []string) bool {
	for i, arg := range args {
		low := strings.ToLower(strings.TrimSpace(arg))
		if low == "colab" || strings.HasPrefix(low, "--target=colab") || strings.HasPrefix(low, "--colab-config") {
			return true
		}
		if low == "--target" && i+1 < len(args) && strings.ToLower(strings.TrimSpace(args[i+1])) == "colab" {
			return true
		}
	}
	return false
}

func parseFibGPURunJSON(raw []byte) (fibgpuRunJSON, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fibgpuRunJSON{}, errors.New("empty stdout")
	}
	var res fibgpuRunJSON
	if err := json.Unmarshal(trimmed, &res); err != nil {
		return fibgpuRunJSON{}, err
	}
	return res, nil
}

func decodeSHA256Hex(s string) ([32]byte, error) {
	var out [32]byte
	b, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return out, err
	}
	if len(b) != 32 {
		return out, fmt.Errorf("expected 32 bytes, got %d", len(b))
	}
	copy(out[:], b)
	return out, nil
}

func formatProcessError(id TargetID, waitErr error, stderr string, parseErr error) error {
	exitCode := -1
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		exitCode = exitErr.ExitCode()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: process failed (exit=%d): %v", id, exitCode, waitErr)
	if msg := strings.TrimSpace(stderr); msg != "" {
		fmt.Fprintf(&b, " | stderr=%q", msg)
	}
	if parseErr != nil {
		fmt.Fprintf(&b, " | parse=%v", parseErr)
	}
	return errors.New(b.String())
}

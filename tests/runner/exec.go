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

// ErrColabForbidden is returned if any caller attempts to invoke FibGPU or FibCPUGPU against Colab (0-CU guard).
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

// StreamDigestResult holds the O(1)-memory 3-hash digest output from `fibcpugpu stream --format digest --json`.
type StreamDigestResult struct {
	Target             TargetID
	Engine             string
	Start              uint64
	End                uint64
	Count              uint64
	Xor64              string
	Sum64              string
	IndexedMixXor64    string
	FallbackBF512Count uint64
	ComputeMS          float64
	WallMS             float64
	Duration           time.Duration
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

type fibcpugpuCalcJSON struct {
	SchemaVersion        int              `json:"schema_version"`
	Command              string           `json:"command"`
	N                    uint64           `json:"n"`
	Engine               string           `json:"engine"`
	MemoryMode           string           `json:"memory_mode"`
	VRAMTier             string           `json:"vram_tier"`
	Bitlen               uint64           `json:"bitlen"`
	NumLimbs             uint64           `json:"num_limbs"`
	SHA256               string           `json:"sha256"`
	Sci                  string           `json:"sci"`
	Verified             bool             `json:"verified"`
	ChallengePrimesCount int              `json:"challenge_primes_count"`
	CassiniOK            bool             `json:"cassini_ok"`
	StepCheckOK          bool             `json:"step_check_ok"`
	TailZeroOK           bool             `json:"tail_zero_ok"`
	OutputPath           string           `json:"output_path"`
	ComputeMS            float64          `json:"compute_ms"`
	VerifyMS             float64          `json:"verify_ms"`
	WallMS               float64          `json:"wall_ms"`
	Colab                *json.RawMessage `json:"colab"`
}

type fibcpugpuVerifyJSON struct {
	SchemaVersion        int     `json:"schema_version"`
	Command              string  `json:"command"`
	File                 string  `json:"file"`
	Format               string  `json:"format"`
	FrameCount           int     `json:"frame_count"`
	Verified             bool    `json:"verified"`
	ChallengePrimesCount int     `json:"challenge_primes_count"`
	FibCPUCrossCheck     *bool   `json:"fibcpu_cross_check"`
	ParityOK             *bool   `json:"parity_ok"`
	VerifyMS             float64 `json:"verify_ms"`
	Items                []struct {
		N      uint64 `json:"n"`
		Bitlen uint64 `json:"bitlen"`
		SHA256 string `json:"sha256"`
		Sci    string `json:"sci"`
	} `json:"items"`
}

type fibcpugpuStreamJSON struct {
	SchemaVersion int    `json:"schema_version"`
	Command       string `json:"command"`
	Engine        string `json:"engine"`
	Start         uint64 `json:"start"`
	End           uint64 `json:"end"`
	Format        string `json:"format"`
	Count         uint64 `json:"count"`
	Digest        *struct {
		Xor64           string `json:"xor64"`
		Sum64           string `json:"sum64"`
		IndexedMixXor64 string `json:"indexed_mix_xor64"`
	} `json:"digest"`
	FallbackBF512Count uint64           `json:"fallback_bf512_count"`
	ComputeMS          float64          `json:"compute_ms"`
	WallMS             float64          `json:"wall_ms"`
	Colab              *json.RawMessage `json:"colab"`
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
	case ApproachFibCPUGPU:
		return e.computeFIBCPUGPU(ctx, id, n, primes)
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

func (e *Environment) computeFIBCPUGPU(ctx context.Context, id TargetID, n uint64, primes []uint64) (ComputeResult, error) {
	engine, ok := fibCPUGPUEngine(id)
	if !ok {
		return ComputeResult{}, fmt.Errorf("runner: unknown FibCPUGPU target %q", id)
	}
	if id == FibCPUGPUCPU {
		args := []string{
			"calc",
			"--target", "local",
			"--engine", engine,
			"--format", "bin",
			"-q",
		}
		args = appendFibCPUGPUTimeoutArg(ctx, args)
		args = append(args, strconv.FormatUint(n, 10))
		cmd := exec.CommandContext(ctx, e.FibCPUGPUBin, args...)
		return e.computeFIBCSingleStream(ctx, id, n, primes, cmd)
	}

	var tmpDir, exportPath string
	format := "none"
	if n <= fibgpuExportThresholdN {
		var err error
		tmpDir, err = os.MkdirTemp("", "fibcpugpu-export-*")
		if err != nil {
			return ComputeResult{}, fmt.Errorf("%s: create temp dir: %w", id, err)
		}
		defer func() { _ = os.RemoveAll(tmpDir) }()
		exportPath = filepath.Join(tmpDir, fmt.Sprintf("fib_%d.fibc", n))
		format = "bin"
	}

	args := e.buildFibCPUGPUCalcArgs(ctx, engine, n, format, 7, exportPath, true)
	cmd := exec.CommandContext(ctx, e.FibCPUGPUBin, args...)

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

	calcRes, err := parseFibCPUGPUCalcJSON(stdout.Bytes())
	if err != nil {
		return ComputeResult{}, fmt.Errorf("%s: parse fibcpugpu JSON: %w (stdout=%q stderr=%q)", id, err, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()))
	}
	if err := validateFibCPUGPUCalcResult(id, n, calcRes); err != nil {
		return ComputeResult{}, err
	}
	shaBytes, err := decodeSHA256Hex(calcRes.SHA256)
	if err != nil {
		return ComputeResult{}, fmt.Errorf("%s: invalid sha256 %q: %w", id, calcRes.SHA256, err)
	}

	res := ComputeResult{
		Target:    id,
		N:         calcRes.N,
		SHA256:    shaBytes,
		SHA256Hex: strings.ToLower(calcRes.SHA256),
		Bitlen:    calcRes.Bitlen,
		NumLimbs:  calcRes.NumLimbs,
		Sci:       calcRes.Sci,
		Verified:  calcRes.Verified,
		MaxROE:    nil,
		Duration:  elapsed,
		ComputeMS: calcRes.ComputeMS,
		VerifyMS:  calcRes.VerifyMS,
	}

	if exportPath != "" {
		f, err := os.Open(exportPath)
		if err != nil {
			return ComputeResult{}, fmt.Errorf("%s: open exported FIBC %s: %w", id, exportPath, err)
		}
		summary, parseErr := fibc.ValidateFrame(f, primes)
		closeErr := f.Close()
		if parseErr != nil {
			return ComputeResult{}, fmt.Errorf("%s: validate exported FIBC %s: %w", id, exportPath, parseErr)
		}
		if closeErr != nil {
			return ComputeResult{}, fmt.Errorf("%s: close exported FIBC %s: %w", id, exportPath, closeErr)
		}
		if summary.N != n || summary.Bitlen != calcRes.Bitlen || summary.NumLimbs != calcRes.NumLimbs || summary.SHA256 != shaBytes {
			return ComputeResult{}, fmt.Errorf("%s: exported FIBC metadata disagrees with fibcpugpu JSON (file sha=%x bitlen=%d, json sha=%s bitlen=%d)",
				id, summary.SHA256, summary.Bitlen, calcRes.SHA256, calcRes.Bitlen)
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
	case ApproachFibCPUGPU:
		engine, _ := fibCPUGPUEngine(id)
		args := e.buildFibCPUGPUCalcArgs(ctx, engine, n, "bin", 7, absOut, true)
		cmd := exec.CommandContext(ctx, e.FibCPUGPUBin, args...)
		var stdout bytes.Buffer
		stderr := newLimitedBuffer(maxCapturedStderrBytes)
		cmd.Stdout = &stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			return fibc.FrameSummary{}, time.Since(start), formatProcessError(id, err, stderr.String(), nil)
		}
		calcRes, err := parseFibCPUGPUCalcJSON(stdout.Bytes())
		if err != nil {
			return fibc.FrameSummary{}, time.Since(start), fmt.Errorf("%s: parse fibcpugpu JSON: %w", id, err)
		}
		if err := validateFibCPUGPUCalcResult(id, n, calcRes); err != nil {
			return fibc.FrameSummary{}, time.Since(start), err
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
	case ApproachFibCPUGPU:
		engine, _ := fibCPUGPUEngine(id)
		if id == FibCPUGPUCPU {
			args := e.buildFibCPUGPUCalcArgs(ctx, engine, n, "sci", precision, "", false)
			cmd = exec.CommandContext(ctx, e.FibCPUGPUBin, args...)
		} else {
			args := e.buildFibCPUGPUCalcArgs(ctx, engine, n, "none", precision, "", true)
			cmd = exec.CommandContext(ctx, e.FibCPUGPUBin, args...)
		}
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
	if id == FibCPUGPUCUDA {
		calcRes, err := parseFibCPUGPUCalcJSON(stdout.Bytes())
		if err != nil {
			return "", elapsed, fmt.Errorf("%s: parse fibcpugpu JSON: %w", id, err)
		}
		if err := validateFibCPUGPUCalcResult(id, n, calcRes); err != nil {
			return "", elapsed, err
		}
		return strings.TrimSpace(calcRes.Sci), elapsed, nil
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
	case ApproachFibCPUGPU:
		engine, _ := fibCPUGPUEngine(id)
		if strings.Contains(spec, "..") {
			if id == FibCPUGPUCPU {
				cmd = exec.CommandContext(ctx, e.FibCPUGPUBin, "range", "--target", "local", "--engine", engine, "--format", "bin", "-q", spec)
			} else {
				csvSpec, expErr := expandRangeToCSV(spec, 4096)
				if expErr != nil {
					return fibc.StreamListSummary{}, 0, fmt.Errorf("%s: %w", id, expErr)
				}
				cmd = exec.CommandContext(ctx, e.FibCPUGPUBin, "list", "--target", "local", "--engine", engine, "--format", "bin", "-q", csvSpec)
			}
		} else {
			cmd = exec.CommandContext(ctx, e.FibCPUGPUBin, "list", "--target", "local", "--engine", engine, "--format", "bin", "-q", spec)
		}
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

// VerifyWithFibCPUGPU invokes the host-native `fibcpugpu(.exe) verify --no-fibcpu --precision P --json -q <fibcPath>`.
func (e *Environment) VerifyWithFibCPUGPU(ctx context.Context, fibcPath string, precision int) (VerifyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !e.CanVerifyWithFibCPUGPU() {
		return VerifyResult{}, errors.New("runner: native fibcpugpu binary not available for offline verify")
	}
	if precision == 0 {
		precision = 7
	}
	if precision < 1 || precision > 34 {
		return VerifyResult{}, fmt.Errorf("runner: precision must be in [1, 34], got %d", precision)
	}

	cmd := exec.CommandContext(
		ctx,
		e.FibCPUGPUBin,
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
		return VerifyResult{}, formatProcessError("fibcpugpu:verify", runErr, stderr.String(), nil)
	}

	var raw fibcpugpuVerifyJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &raw); err != nil {
		return VerifyResult{}, fmt.Errorf("fibcpugpu verify: parse JSON: %w (stdout=%q)", err, strings.TrimSpace(stdout.String()))
	}
	if raw.SchemaVersion != 1 || raw.Command != "verify" || raw.Format != "FIBC-v1" {
		return VerifyResult{}, fmt.Errorf("fibcpugpu verify: unexpected schema/format (%d/%s/%s)", raw.SchemaVersion, raw.Command, raw.Format)
	}
	res := VerifyResult{
		SchemaVersion:        raw.SchemaVersion,
		File:                 raw.File,
		Verified:             raw.Verified,
		ChallengePrimesCount: raw.ChallengePrimesCount,
		FibCPUCrossCheck:     raw.FibCPUCrossCheck,
		ParityOK:             raw.ParityOK,
		VerifyMS:             raw.VerifyMS,
		Duration:             elapsed,
	}
	if len(raw.Items) > 0 {
		last := raw.Items[len(raw.Items)-1]
		res.N = last.N
		res.Bitlen = last.Bitlen
		if last.Bitlen > 0 {
			res.NumLimbs = (last.Bitlen-1)/64 + 1
		}
		res.SHA256 = last.SHA256
		res.Sci = last.Sci
	}
	return res, nil
}

// ComputeStreamDigest executes `fibcpugpu stream --target local --engine <cpu|cuda> --format digest --json`
// over [startN..endN] in O(1) memory and 0 CU. Pass precision == 0 for mod 2^64 digest or precision in [1..34] for sci digest.
func (e *Environment) ComputeStreamDigest(ctx context.Context, id TargetID, startN, endN uint64, precision int) (StreamDigestResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := e.requireAvailable(id)
	if err != nil {
		return StreamDigestResult{}, err
	}
	if info.Approach != ApproachFibCPUGPU {
		return StreamDigestResult{}, fmt.Errorf("runner: ComputeStreamDigest requires a FibCPUGPU target, got %q", id)
	}
	if startN > endN {
		return StreamDigestResult{}, fmt.Errorf("runner: invalid stream range %d..%d", startN, endN)
	}
	if precision < 0 || precision > 34 {
		return StreamDigestResult{}, fmt.Errorf("runner: precision must be 0 or in [1, 34], got %d", precision)
	}
	engine, ok := fibCPUGPUEngine(id)
	if !ok {
		return StreamDigestResult{}, fmt.Errorf("runner: unknown FibCPUGPU target %q", id)
	}

	args := []string{
		"stream",
		"--target", "local",
		"--engine", engine,
		"--format", "digest",
	}
	if precision > 0 {
		args = append(args, "--precision", strconv.Itoa(precision))
	} else {
		args = append(args, "--modulus", "2^64")
	}
	args = appendFibCPUGPUTimeoutArg(ctx, args)
	args = append(args, "--json", "-q", fmt.Sprintf("%d..%d", startN, endN))

	cmd := exec.CommandContext(ctx, e.FibCPUGPUBin, args...)
	var stdout bytes.Buffer
	stderr := newLimitedBuffer(maxCapturedStderrBytes)
	cmd.Stdout = &stdout
	cmd.Stderr = stderr

	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start)
	if runErr != nil {
		return StreamDigestResult{}, formatProcessError(id, runErr, stderr.String(), nil)
	}

	var parsed fibcpugpuStreamJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &parsed); err != nil {
		return StreamDigestResult{}, fmt.Errorf("%s: parse stream JSON: %w (stdout=%q)", id, err, strings.TrimSpace(stdout.String()))
	}
	if parsed.Colab != nil {
		return StreamDigestResult{}, fmt.Errorf("%s: 0-CU guard violated: unexpected colab block in stream JSON", id)
	}
	if parsed.SchemaVersion != 1 || parsed.Command != "stream" || parsed.Format != "digest" {
		return StreamDigestResult{}, fmt.Errorf("%s: unexpected stream JSON schema/command/format (%d/%s/%s)", id, parsed.SchemaVersion, parsed.Command, parsed.Format)
	}
	wantCount := endN - startN + 1
	if parsed.Start != startN || parsed.End != endN || parsed.Count != wantCount {
		return StreamDigestResult{}, fmt.Errorf("%s: stream range/count mismatch: got (%d..%d, count=%d), want (%d..%d, count=%d)",
			id, parsed.Start, parsed.End, parsed.Count, startN, endN, wantCount)
	}
	if parsed.Digest == nil || len(parsed.Digest.Xor64) != 16 || len(parsed.Digest.Sum64) != 16 || len(parsed.Digest.IndexedMixXor64) != 16 {
		return StreamDigestResult{}, fmt.Errorf("%s: incomplete 3-hash digest in stream JSON", id)
	}

	return StreamDigestResult{
		Target:             id,
		Engine:             parsed.Engine,
		Start:              parsed.Start,
		End:                parsed.End,
		Count:              parsed.Count,
		Xor64:              strings.ToLower(parsed.Digest.Xor64),
		Sum64:              strings.ToLower(parsed.Digest.Sum64),
		IndexedMixXor64:    strings.ToLower(parsed.Digest.IndexedMixXor64),
		FallbackBF512Count: parsed.FallbackBF512Count,
		ComputeMS:          parsed.ComputeMS,
		WallMS:             parsed.WallMS,
		Duration:           elapsed,
	}, nil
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
	case ApproachFibCPUGPU:
		if hasForbiddenColabArgs(args) {
			return RawResult{}, ErrColabForbidden
		}
		cmd = exec.CommandContext(ctx, e.FibCPUGPUBin, args...)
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
		if low == "colab" ||
			strings.HasPrefix(low, "--target=colab") ||
			strings.HasPrefix(low, "--target=hybrid") ||
			strings.HasPrefix(low, "--colab-config") ||
			strings.HasPrefix(low, "--colab-gpu") ||
			strings.HasPrefix(low, "--colab-cpu-workers") ||
			strings.HasPrefix(low, "--accelerator") ||
			strings.HasPrefix(low, "--max-cu") ||
			strings.HasPrefix(low, "--remote-build") ||
			strings.HasPrefix(low, "--allow-wan-export") {
			return true
		}
		if low == "--target" && i+1 < len(args) {
			next := strings.ToLower(strings.TrimSpace(args[i+1]))
			if next == "colab" || next == "hybrid" {
				return true
			}
		}
	}
	return false
}

func (e *Environment) buildFibCPUGPUCalcArgs(ctx context.Context, engine string, n uint64, format string, precision int, outPath string, asJSON bool) []string {
	args := []string{
		"calc",
		"--target", "local",
		"--engine", engine,
		"--format", format,
		"--precision", strconv.Itoa(precision),
	}
	if outPath != "" {
		args = append(args, "-o", outPath)
	}
	if asJSON {
		args = append(args, "--json")
	}
	args = appendFibCPUGPUTimeoutArg(ctx, args)
	args = append(args, "-q", strconv.FormatUint(n, 10))
	return args
}

func appendFibCPUGPUTimeoutArg(ctx context.Context, args []string) []string {
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem > 15*time.Minute {
			return append(args, "--timeout", rem.Truncate(time.Second).String())
		}
	}
	return args
}

func parseFibCPUGPUCalcJSON(raw []byte) (fibcpugpuCalcJSON, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fibcpugpuCalcJSON{}, errors.New("empty stdout")
	}
	var res fibcpugpuCalcJSON
	if err := json.Unmarshal(trimmed, &res); err != nil {
		return fibcpugpuCalcJSON{}, err
	}
	return res, nil
}

func validateFibCPUGPUCalcResult(id TargetID, n uint64, res fibcpugpuCalcJSON) error {
	if res.Colab != nil {
		return fmt.Errorf("%s: 0-CU guard violated: unexpected colab block in JSON", id)
	}
	if res.SchemaVersion != 1 || res.Command != "calc" {
		return fmt.Errorf("%s: unexpected schema/command (%d/%q)", id, res.SchemaVersion, res.Command)
	}
	if res.N != n {
		return fmt.Errorf("%s: JSON N mismatch: got %d, want %d", id, res.N, n)
	}
	if !res.Verified {
		return fmt.Errorf("%s: fibcpugpu reported verified=false for N=%d", id, n)
	}
	if res.ChallengePrimesCount < 8 {
		return fmt.Errorf("%s: challenge_primes_count=%d, want >= 8", id, res.ChallengePrimesCount)
	}
	if !res.CassiniOK || !res.StepCheckOK || !res.TailZeroOK {
		return fmt.Errorf("%s: invariant flags failed (cassini=%v step=%v tail_zero=%v)",
			id, res.CassiniOK, res.StepCheckOK, res.TailZeroOK)
	}
	return nil
}

func expandRangeToCSV(spec string, maxTerms uint64) (string, error) {
	parts := strings.Split(spec, "..")
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid range spec %q", spec)
	}
	start, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid range start in %q: %w", spec, err)
	}
	end, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid range end in %q: %w", spec, err)
	}
	if start > end {
		return "", fmt.Errorf("invalid range %q: start > end", spec)
	}
	count := end - start + 1
	if count > maxTerms {
		return "", fmt.Errorf("range %q exceeds %d terms for CSV list expansion", spec, maxTerms)
	}
	var b strings.Builder
	for i := uint64(0); i < count; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatUint(start+i, 10))
	}
	return b.String(), nil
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

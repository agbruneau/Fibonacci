package config

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
)

// hostAvailableMemory probes available physical RAM on the host.
// Replaced in unit tests to verify budget refusal deterministically.
var hostAvailableMemory = defaultHostAvailableMemory

func defaultHostAvailableMemory() (uint64, error) {
	vm, err := mem.VirtualMemory()
	if err != nil {
		return 0, err
	}
	if vm.Available > 0 {
		return vm.Available, nil
	}
	return vm.Total, nil
}

// availableDiskSpace probes free bytes on the filesystem containing dir.
// Replaced in unit tests to verify disk-space refusal deterministically.
var availableDiskSpace = defaultAvailableDiskSpace

func defaultAvailableDiskSpace(dir string) (uint64, error) {
	usage, err := disk.Usage(dir)
	if err != nil {
		return 0, err
	}
	return usage.Free, nil
}

// MemoryBudgetReport summarizes the result of a memory budget validation.
// It is returned even when the budget is satisfied so callers can present
// the estimate to the user.
type MemoryBudgetReport struct {
	// Estimate is the predicted memory usage breakdown for F(N).
	Estimate memory.MemoryEstimate
	// LimitBytes is the parsed user-provided limit (or probed host RAM), in bytes.
	LimitBytes uint64
	// LimitRaw is the human-readable limit string (e.g. "8G" or "40.2 GB available host RAM").
	LimitRaw string
}

// MemoryLimitParseError indicates that the user-supplied --memory-limit value
// could not be parsed (e.g. unrecognized suffix or non-numeric).
type MemoryLimitParseError struct {
	// Raw is the offending value as supplied by the user.
	Raw string
	// Cause is the underlying parse error.
	Cause error
}

// Error returns a formatted message describing the parse failure.
func (e MemoryLimitParseError) Error() string {
	return fmt.Sprintf("invalid memory limit %q: %v", e.Raw, e.Cause)
}

// ErrorCode returns the canonical structured error code for MemoryLimitParseError.
func (MemoryLimitParseError) ErrorCode() string { return apperrors.ErrCodePreflightRAM }

// Unwrap exposes the underlying error for errors.Is / errors.As.
func (e MemoryLimitParseError) Unwrap() error { return e.Cause }

// IndexTooLargeError reports an n whose full F(n) cannot be computed on this
// platform at all: its memory estimate exceeds memory.AddressableHeapBytes.
// It is refused whether or not --memory-limit is set (audit 2026-11-07); before,
// such an n reached the arena allocation and crashed the process there.
type IndexTooLargeError struct {
	// N is the requested index.
	N uint64
	// EstimateBytes is memory.EstimateMemoryUsage(N).TotalBytes.
	EstimateBytes uint64
}

// Error returns a one-line description naming the estimate and the ceiling.
func (e IndexTooLargeError) Error() string {
	return fmt.Sprintf("F(%d) cannot be computed in full on this platform: its memory estimate (%s) exceeds the %s the Go runtime can address",
		e.N, memory.FormatBytes(e.EstimateBytes), memory.FormatBytes(memory.AddressableHeapBytes))
}

// ErrorCode returns the canonical structured error code for IndexTooLargeError.
func (IndexTooLargeError) ErrorCode() string { return apperrors.ErrCodeUsage }

// DiskSpaceError reports that the filesystem targeted by -o does not have
// enough free space to hold the estimated output file.
type DiskSpaceError struct {
	Path           string
	RequiredBytes  uint64
	AvailableBytes uint64
}

// Error returns a one-line message naming the required and available bytes.
func (e DiskSpaceError) Error() string {
	return fmt.Sprintf("insufficient disk space for %q: estimated output requires %s, only %s available",
		e.Path, memory.FormatBytes(e.RequiredBytes), memory.FormatBytes(e.AvailableBytes))
}

// ErrorCode returns the canonical structured error code for DiskSpaceError.
func (DiskSpaceError) ErrorCode() string { return apperrors.ErrCodePreflightDisk }

// ValidateMemoryBudget checks whether the estimated memory usage for F(cfg.N)
// fits within the configured memory limit, or within available host RAM when
// no explicit --memory-limit is provided.
//
// Returns a zero-value report and nil error when cfg.MemoryLimit is empty
// and the estimate fits both AddressableHeapBytes and available host RAM.
//
// Error contract:
//   - IndexTooLargeError when the estimate exceeds memory.AddressableHeapBytes,
//     with or without a limit; the report carries the estimate.
//   - MemoryLimitParseError when --memory-limit cannot be parsed.
//   - apperrors.MemoryError when the estimate exceeds the explicit limit or
//     available host RAM. The report is also returned so callers can format
//     the estimate and limit.
//   - nil when the estimate fits.
func ValidateMemoryBudget(cfg AppConfig) (MemoryBudgetReport, error) {
	targetN := cfg.N
	if cfg.IsListMode() {
		if spec, err := cfg.ParsedListSpec(); err == nil {
			targetN = spec.MaxN()
		}
	}
	est := memory.EstimateMemoryUsage(targetN)
	if !memory.IsAddressable(est) {
		return MemoryBudgetReport{Estimate: est}, IndexTooLargeError{N: targetN, EstimateBytes: est.TotalBytes}
	}

	if cfg.MemoryLimit == "" {
		if avail, err := hostAvailableMemory(); err == nil && avail > 0 && est.TotalBytes > avail {
			report := MemoryBudgetReport{
				Estimate:   est,
				LimitBytes: avail,
				LimitRaw:   memory.FormatBytes(avail) + " available host RAM",
			}
			return report, apperrors.MemoryError{
				Requested: est.TotalBytes,
				Available: avail,
				Limit:     avail,
			}
		}
		return MemoryBudgetReport{}, nil
	}

	limit, err := memory.ParseMemoryLimit(cfg.MemoryLimit)
	if err != nil {
		return MemoryBudgetReport{}, MemoryLimitParseError{Raw: cfg.MemoryLimit, Cause: err}
	}

	report := MemoryBudgetReport{
		Estimate:   est,
		LimitBytes: limit,
		LimitRaw:   cfg.MemoryLimit,
	}

	if est.TotalBytes > limit {
		return report, apperrors.MemoryError{
			Requested: est.TotalBytes,
			Available: limit,
			Limit:     limit,
		}
	}

	return report, nil
}

// EstimateOutputBytes estimates the output file size in bytes for cfg.OutputFile.
func EstimateOutputBytes(cfg AppConfig) uint64 {
	if cfg.OutputFile == "" {
		return 0
	}
	formatMode := cfg.EffectiveFormat()
	isPair := cfg.EffectiveSequence() == SequencePair
	if cfg.IsListMode() {
		return estimateListOutputBytes(cfg, formatMode, isPair)
	}
	if formatMode == FormatBin {
		return scaleForPair(memory.EstimateFIBCBytes(cfg.N), isPair)
	}
	// Scientific or metadata report is O(1) (< 4 KiB).
	return 4096
}

func estimateListOutputBytes(cfg AppConfig, formatMode string, isPair bool) uint64 {
	spec, err := cfg.ParsedListSpec()
	if err != nil {
		return 0
	}
	if formatMode == FormatSci {
		prec := max(cfg.EffectivePrecision(), 0)
		perLine := scaleForPair(uint64(prec)+16, isPair)
		count := spec.Count()
		if count > 0 && perLine > math.MaxUint64/count {
			return math.MaxUint64
		}
		return count * perLine
	}
	// List mode with -o defaults to FIBC/LUCC v1 binary when format == none.
	if spec.IsRange {
		return scaleForPair(memory.EstimateFIBCRangeBytes(spec.Start, spec.End), isPair)
	}
	var total uint64
	for _, n := range spec.Indices {
		frame := memory.EstimateFIBCBytes(n)
		if total > math.MaxUint64-frame {
			return math.MaxUint64
		}
		total += frame
	}
	return scaleForPair(total, isPair)
}

func scaleForPair(v uint64, isPair bool) uint64 {
	if !isPair {
		return v
	}
	if v > math.MaxUint64/2 {
		return math.MaxUint64
	}
	return v * 2
}

// ValidateOutputDiskSpace verifies that the filesystem hosting cfg.OutputFile
// has enough free space for the estimated output before computation begins.
func ValidateOutputDiskSpace(cfg AppConfig) error {
	if cfg.OutputFile == "" {
		return nil
	}
	required := EstimateOutputBytes(cfg)
	if required == 0 {
		return nil
	}
	dir, err := nearestExistingDir(cfg.OutputFile)
	if err != nil {
		return nil
	}
	free, err := availableDiskSpace(dir)
	if err != nil {
		return nil
	}
	if required > free {
		return DiskSpaceError{
			Path:           cfg.OutputFile,
			RequiredBytes:  required,
			AvailableBytes: free,
		}
	}
	return nil
}

func nearestExistingDir(path string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(absPath)
	for range 64 {
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("no existing parent directory for %q", path)
}

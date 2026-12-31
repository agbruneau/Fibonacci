package cli

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/agbruneau/Fib/CPU/internal/cert"
	"github.com/agbruneau/Fib/CPU/internal/fib"
)

type preflightProbes struct {
	hostAvailMem func(estTotalBytes uint64) (uint64, error)
	availDisk    func(dir string) (uint64, error)
	sameVolume   func(dirA, dirB string) bool
}

func defaultPreflightProbes() preflightProbes {
	return preflightProbes{
		hostAvailMem: defaultHostAvailableMemory,
		availDisk:    defaultAvailableDiskSpace,
		sameVolume:   defaultSameVolume,
	}
}

type memoryBudgetReport struct {
	Estimate   fib.MemoryEstimate
	LimitBytes uint64
	LimitRaw   string
}

func estimateEffectiveMemory(cfg AppConfig, targetN uint64) fib.MemoryEstimate {
	est := fib.EstimateMemory(targetN)
	// Single-index "-algo all" (also the default when Algo == "") executes fast
	// and matrix concurrently in errgroup goroutines with independent state and
	// FFT/NTT scratch buffers.
	if !cfg.IsListMode() && len(selectAlgos(cfg.Algo)) > 1 {
		est.StateBytes = satMulU64(est.StateBytes, 2)
		est.FFTBufferBytes = satMulU64(est.FFTBufferBytes, 2)
	}
	// "-sequence pair" materializes both F(N) and L(N) concurrently (e.g. sa and
	// sc in executeFastPairFinal without Compact NTT reduction).
	if cfg.EffectiveSequence() == SequencePair {
		pairExtra := satMulU64(fib.EstimateLUCCBytes(targetN), 2)
		est.StateBytes = satAddU64(est.StateBytes, pairExtra)
	}
	est.TotalBytes = satAddU64(satAddU64(satAddU64(est.StateBytes, est.FFTBufferBytes), est.CacheBytes), est.OverheadBytes)
	return est
}

func validateMemoryBudget(cfg AppConfig, probes preflightProbes) (memoryBudgetReport, error) {
	targetN := cfg.N
	if cfg.IsListMode() {
		if spec, err := cfg.ParsedListSpec(); err == nil {
			targetN = spec.MaxN()
		}
	}
	est := estimateEffectiveMemory(cfg, targetN)
	if !fib.IsAddressable(est) {
		return memoryBudgetReport{Estimate: est}, IndexTooLargeError{
			N:             targetN,
			EstimateBytes: est.TotalBytes,
		}
	}

	if cfg.MemoryLimit == "" {
		if probes.hostAvailMem != nil {
			if avail, err := probes.hostAvailMem(est.TotalBytes); err == nil && avail > 0 && est.TotalBytes > avail {
				report := memoryBudgetReport{
					Estimate:   est,
					LimitBytes: avail,
					LimitRaw:   fib.FormatBytes(avail) + " available host RAM",
				}
				return report, fib.MemoryError{
					Requested: est.TotalBytes,
					Available: avail,
					Limit:     avail,
				}
			}
		}
		return memoryBudgetReport{}, nil
	}

	limit, err := fib.ParseMemoryLimit(cfg.MemoryLimit)
	if err != nil {
		return memoryBudgetReport{}, MemoryLimitParseError{
			Raw:   cfg.MemoryLimit,
			Cause: err,
		}
	}

	report := memoryBudgetReport{
		Estimate:   est,
		LimitBytes: limit,
		LimitRaw:   cfg.MemoryLimit,
	}
	if est.TotalBytes > limit {
		return report, fib.MemoryError{
			Requested: est.TotalBytes,
			Available: limit,
			Limit:     limit,
		}
	}
	return report, nil
}

func validateOutputDiskSpace(cfg AppConfig, probes preflightProbes) error {
	if probes.availDisk == nil {
		return nil
	}
	outReq := estimateOutputBytes(cfg)
	var certReq uint64
	if cfg.CertOut != "" {
		certReq = cert.MaxPairJSONBytes
	}
	if outReq == 0 && certReq == 0 {
		return nil
	}

	if outReq > 0 && certReq > 0 {
		return validateCombinedDiskSpace(cfg.OutputFile, outReq, cfg.CertOut, certReq, probes)
	}
	if outReq > 0 {
		return checkDiskTarget(cfg.OutputFile, outReq, probes.availDisk)
	}
	return checkDiskTarget(cfg.CertOut, certReq, probes.availDisk)
}

func validateCombinedDiskSpace(outPath string, outReq uint64, certPath string, certReq uint64, probes preflightProbes) error {
	dirOut, errOut := nearestExistingDir(outPath)
	dirCert, errCert := nearestExistingDir(certPath)
	if errOut == nil && errCert == nil && probes.sameVolume != nil && probes.sameVolume(dirOut, dirCert) {
		combined := satAddU64(outReq, certReq)
		if free, err := probes.availDisk(dirOut); err == nil && combined > free {
			return DiskSpaceError{
				Path:           outPath,
				RequiredBytes:  combined,
				AvailableBytes: free,
			}
		}
		return nil
	}
	if err := checkDiskTarget(outPath, outReq, probes.availDisk); err != nil {
		return err
	}
	return checkDiskTarget(certPath, certReq, probes.availDisk)
}

func checkDiskTarget(path string, required uint64, availDisk func(string) (uint64, error)) error {
	if path == "" || required == 0 {
		return nil
	}
	dir, err := nearestExistingDir(path)
	if err != nil {
		return nil
	}
	free, err := availDisk(dir)
	if err != nil {
		return nil
	}
	if required > free {
		return DiskSpaceError{
			Path:           path,
			RequiredBytes:  required,
			AvailableBytes: free,
		}
	}
	return nil
}

func estimateOutputBytes(cfg AppConfig) uint64 {
	if cfg.OutputFile == "" {
		return 0
	}
	formatMode := cfg.EffectiveFormat()
	seq := cfg.EffectiveSequence()
	isPair := seq == SequencePair
	isLucas := seq == SequenceLucas

	if cfg.IsListMode() {
		return estimateListOutputBytes(cfg, formatMode, isLucas, isPair)
	}
	if formatMode == FormatBin {
		switch {
		case isPair:
			return satAddU64(fib.EstimateFIBCBytes(cfg.N), fib.EstimateLUCCBytes(cfg.N))
		case isLucas:
			return fib.EstimateLUCCBytes(cfg.N)
		default:
			return fib.EstimateFIBCBytes(cfg.N)
		}
	}
	return 4096
}

func estimateListOutputBytes(cfg AppConfig, formatMode string, isLucas, isPair bool) uint64 {
	spec, err := cfg.ParsedListSpec()
	if err != nil {
		return 0
	}
	if formatMode == FormatSci {
		prec := max(cfg.EffectivePrecision(), 0)
		perLine := uint64(prec) + 16
		if isPair {
			perLine = satMulU64(perLine, 2)
		}
		return satMulU64(spec.Count(), perLine)
	}
	if spec.IsRange {
		base := fib.EstimateFIBCRangeBytes(spec.Start, spec.End)
		if isPair {
			total := satMulU64(base, 2)
			if spec.Start == 0 {
				total = satAddU64(total, 8)
			}
			return total
		}
		if isLucas && spec.Start == 0 {
			return satAddU64(base, 8)
		}
		return base
	}
	var total uint64
	for _, n := range spec.Indices {
		var frame uint64
		switch {
		case isPair:
			frame = satAddU64(fib.EstimateFIBCBytes(n), fib.EstimateLUCCBytes(n))
		case isLucas:
			frame = fib.EstimateLUCCBytes(n)
		default:
			frame = fib.EstimateFIBCBytes(n)
		}
		total = satAddU64(total, frame)
	}
	return total
}

func satAddU64(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

func satMulU64(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > math.MaxUint64/b {
		return math.MaxUint64
	}
	return a * b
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

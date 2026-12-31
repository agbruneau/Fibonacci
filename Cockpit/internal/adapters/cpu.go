package adapters

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

// BuildFibCalcArgs constructs strict §6.2 CLI arguments for CPU/ fibcalc.
// Never passes -d; always passes explicit -algo and -timeout; omits -cert-out
// on -list / -range modes; uses pure decimal -n.
func BuildFibCalcArgs(req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, n uint64, certOutPath, binOutPath string) []string {
	algo := spec.CPUAlgo
	if algo == "" {
		algo = "fast"
	}
	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = domain.DefaultCalcTimeoutSec
	}
	merkleChunk := req.MerkleChunk
	if merkleChunk == "" {
		merkleChunk = domain.DefaultMerkleChunk
	}

	args := make([]string, 0, 30)
	args = append(args, "-algo", algo, "-timeout", fmt.Sprintf("%ds", timeoutSec))
	if seq := normalizedSequence(req.Sequence); seq != domain.SequenceFib {
		args = append(args, "-sequence", seq)
	}

	isListOrRange := strings.TrimSpace(req.List) != "" || strings.TrimSpace(req.Range) != ""
	switch {
	case strings.TrimSpace(req.List) != "":
		args = append(args, "-list", canonicalFibCalcListArg(req.List))
	case strings.TrimSpace(req.Range) != "":
		args = append(args, "-range", canonicalFibCalcRangeArg(req.Range))
	default:
		// Strict pure base-10 decimal integer (no K/M/B/G/T suffixes or underscores).
		args = append(args, "-n", strconv.FormatUint(n, 10))
	}

	if req.ExportFIBC && binOutPath != "" {
		args = append(args, "-format", "bin", "-o", binOutPath)
	} else {
		args = append(args, "-format", "sci")
	}
	args = append(args, "-machine", "-q")
	if !isListOrRange && n >= 1_000_000 {
		args = append(args, "-progress-stderr")
	}
	args = appendFibCalcTuningArgs(args, req, spec)
	if !isListOrRange && certOutPath != "" {
		args = append(args, "-cert-out", certOutPath, "-merkle-chunk", merkleChunk)
	}
	return args
}

func canonicalFibCalcListArg(raw string) string {
	trimmed := strings.TrimSpace(raw)
	nums, err := domain.ParseList(trimmed)
	if err != nil {
		return trimmed
	}
	return formatUint64CSV(nums)
}

func canonicalFibCalcRangeArg(raw string) string {
	trimmed := strings.TrimSpace(raw)
	start, end, err := domain.ParseRange(trimmed)
	if err != nil {
		return trimmed
	}
	return strconv.FormatUint(start, 10) + ".." + strconv.FormatUint(end, 10)
}

func appendFibCalcTuningArgs(args []string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO) []string {
	if req.Precision > 0 {
		args = append(args, "-precision", strconv.Itoa(req.Precision))
	}
	if req.ChallengePrimes > 0 {
		args = append(args, "-challenge-primes", strconv.Itoa(req.ChallengePrimes))
	}
	if spec.MemoryLimit != "" {
		args = append(args, "-memory-limit", spec.MemoryLimit)
	}
	if spec.GCControl != "" {
		args = append(args, "-gc-control", spec.GCControl)
	}
	if spec.Threshold != 0 {
		args = append(args, "-threshold", strconv.Itoa(spec.Threshold))
	}
	if spec.FFTThreshold != 0 {
		args = append(args, "-fft-threshold", strconv.Itoa(spec.FFTThreshold))
	}
	if spec.StrassenThreshold != 0 {
		args = append(args, "-strassen-threshold", strconv.Itoa(spec.StrassenThreshold))
	}
	return args
}

func (r *Runner) planCPU(n uint64, rawAlgo string) domain.CPUPlanDTO {
	estRAM := domain.EstimateCPURAMBytes(n)
	algo, err := domain.ValidateCPUAlgo(rawAlgo)
	if err != nil {
		return domain.CPUPlanDTO{
			OK:                false,
			Algo:              rawAlgo,
			EstimatedRAMBytes: estRAM,
			Feasible:          false,
			Reason:            err.Error(),
			Warnings:          []string{err.Error()},
		}
	}
	plan := domain.CPUPlanDTO{
		OK:                true,
		Algo:              algo,
		EstimatedRAMBytes: estRAM,
		Feasible:          true,
		Warnings:          []string{},
	}
	if n > 1_000_000_000 {
		plan.Warnings = append(plan.Warnings, "Large N on CPU may require substantial RAM; pass -memory-limit < 48G to activate NTT Compact mode (<= 32 GiB at 100B) or use GPU/Colab")
	}
	return plan
}

type cpuExecutionSpec struct {
	bin     string
	args    []string
	certID  string
	fibcID  string
	errCode string
	errMsg  string
}

func (r *Runner) resolveCPUExecutionSpec(
	jobID string,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	seq string,
	isListOrRange bool,
) cpuExecutionSpec {
	var n uint64
	if !isListOrRange {
		parsed, err := domain.ParseIndex(req.N)
		if err != nil {
			return cpuExecutionSpec{errCode: domain.ErrCodeUsage, errMsg: err.Error()}
		}
		n = parsed
	}

	certID, certArg, fibcID, fibcArg, pathErr := r.prepareCPUArtifactPaths(jobID, seq, isListOrRange, req.ExportFIBC)
	if pathErr != nil {
		return cpuExecutionSpec{errCode: domain.ErrCodeUsage, errMsg: pathErr.Error()}
	}

	return cpuExecutionSpec{
		bin:    r.fibCalcNativeBin(),
		args:   BuildFibCalcArgs(req, spec, n, certArg, fibcArg),
		certID: certID,
		fibcID: fibcID,
	}
}

func (r *Runner) executeCPU(
	ctx context.Context,
	jobID string,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	cb ExecutionCallbacks,
) domain.TargetResultDTO {
	start := time.Now()
	algo, algoErr := domain.ValidateCPUAlgo(spec.CPUAlgo)
	if algoErr != nil {
		return domain.TargetResultDTO{
			TargetID:     spec.TargetID,
			Engine:       "fibcalc",
			Regime:       "CPU",
			Sequence:     normalizedSequence(req.Sequence),
			Status:       domain.JobStatusFailed,
			ErrorCode:    domain.ErrCodeUsage,
			ErrorMessage: algoErr.Error(),
			DiskReleased: true,
			ElapsedMS:    elapsedMS(start),
			Logs:         []string{},
		}
	}
	spec.CPUAlgo = algo
	seq := normalizedSequence(req.Sequence)
	res := domain.TargetResultDTO{
		TargetID:     spec.TargetID,
		Engine:       "fibcalc-" + algo,
		Regime:       "CPU",
		Sequence:     seq,
		Status:       domain.JobStatusFailed,
		ErrorCode:    domain.ErrCodeRuntimeIO,
		DiskReleased: true,
		Logs:         []string{},
	}

	isListOrRange := strings.TrimSpace(req.List) != "" || strings.TrimSpace(req.Range) != ""
	execSpec := r.resolveCPUExecutionSpec(jobID, req, spec, seq, isListOrRange)
	if execSpec.errCode != "" {
		res.ErrorCode = execSpec.errCode
		res.ErrorMessage = execSpec.errMsg
		res.ElapsedMS = elapsedMS(start)
		return res
	}

	procRes := r.execFn(ctx, ProcessSpec{
		Bin:           execSpec.bin,
		Args:          execSpec.args,
		Mode:          ProcessModeLocal,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
		OnStdoutLine:  makeStreamLogger(cb.OnLog, "stdout"),
		OnStderrLine:  buildWorkerProgressStderrHandler(jobID, spec.TargetID, cb),
	})

	res.Logs = procRes.Logs
	res.ElapsedMS = elapsedMS(start)
	return r.finalizeCPUResult(ctx, res, req, isListOrRange, execSpec.certID, execSpec.fibcID, procRes)
}

func (r *Runner) finalizeCPUResult(
	ctx context.Context,
	res domain.TargetResultDTO,
	req domain.CreateJobRequestDTO,
	isListOrRange bool,
	certID, fibcID string,
	procRes ProcessResult,
) domain.TargetResultDTO {
	if procRes.Err != nil || procRes.ExitCode != 0 {
		structured := ExtractStructuredErrorCode(procRes.Stdout, procRes.Stderr)
		res.ErrorCode = NormalizeFailureCode(domain.EngineCPU, procRes.ExitCode, ctx.Err(), structured, procRes.Stderr, errString(procRes.Err), domain.ErrCodeRuntimeIO)
		res.ErrorMessage = firstNonEmpty(strings.TrimSpace(procRes.Stderr), errString(procRes.Err), fmt.Sprintf("fibcalc exited %d", procRes.ExitCode))
		if res.ErrorCode == domain.ErrCodeCanceled {
			res.Status = domain.JobStatusCanceled
		}
		return res
	}
	res.Status = domain.JobStatusCompleted
	res.ErrorCode = domain.ErrCodeOK
	if fibcID != "" {
		res.FIBCArtifactID = fibcID
	}
	if !isListOrRange && certID != "" && r.artifacts != nil {
		if raw, rErr := r.artifacts.ReadArtifact(domain.ScopeCerts, certID, MaxJSONOutputBytes); rErr == nil {
			if cert, pErr := domain.ParseNativeTitanCertificate(raw); pErr == nil {
				applyCertToTargetResult(&res, cert, certID)
				return res
			}
		}
	}
	applyFallbackSciStdout(&res, req.Precision, string(procRes.Stdout))
	res.ProofStatus = domain.ProofNone
	return res
}

func applyFallbackSciStdout(res *domain.TargetResultDTO, reqPrecision int, stdout string) {
	prev, last := extractLastTwoNonEmptyLines(stdout)
	if last == "" {
		return
	}
	prec := reqPrecision
	if prec == 0 {
		prec = domain.DefaultPrecision
	}
	switch res.Sequence {
	case domain.SequenceLucas:
		res.LucasSci = last
		res.SciPrecision = prec
	case domain.SequencePair:
		if prev != "" {
			res.Sci = prev
			res.LucasSci = last
		} else {
			res.Sci = last
		}
		res.SciPrecision = prec
	default:
		res.Sci = last
		res.SciPrecision = prec
	}
}

func (r *Runner) prepareCPUArtifactPaths(jobID, seq string, isListOrRange, exportFIBC bool) (certID, certArg, fibcID, fibcArg string, err error) {
	if r.artifacts == nil {
		return "", "", "", "", nil
	}
	if !isListOrRange {
		certID = jobID + "_cpu_fibcalc.cert.json"
		p, pErr := r.artifacts.CertPath(certID)
		if pErr != nil {
			return "", "", "", "", pErr
		}
		certArg = p
	}
	if exportFIBC {
		ext := ".fibc"
		if seq == domain.SequenceLucas {
			ext = ".lucc"
		}
		fibcID = jobID + "_cpu_fibcalc" + ext
		p, pErr := r.artifacts.ExportPath(fibcID)
		if pErr != nil {
			return "", "", "", "", pErr
		}
		fibcArg = p
	}
	return certID, certArg, fibcID, fibcArg, nil
}

func applyCertToTargetResult(res *domain.TargetResultDTO, cert *domain.NativeTitanCertificate, certID string) {
	res.CertArtifactID = certID
	if cert.Sequence != "" {
		res.Sequence = cert.Sequence
	}
	if cert.Sequence != domain.SequenceLucas {
		res.Bitlen = uint64Ptr(cert.Bitlen)
		res.Limbs = uint64Ptr(cert.Limbs)
	}
	res.Sci = cert.Sci
	res.SciPrecision = cert.SciPrecision
	res.FIBCSHA256 = cert.FIBCSHA256
	res.BoundarySHA256 = cert.BoundarySHA256
	res.MerkleRootSHA256 = cert.MerkleRootSHA256
	if cert.LucasBitlen != nil {
		res.LucasBitlen = uint64Ptr(*cert.LucasBitlen)
	}
	if cert.LucasLimbs != nil {
		res.LucasLimbs = uint64Ptr(*cert.LucasLimbs)
	}
	res.LucasSci = cert.LucasSci
	res.LUCCSHA256 = cert.LUCCSHA256
	res.LucasBoundarySHA256 = cert.LucasBoundarySHA256
	res.LucasMerkleRootSHA256 = cert.LucasMerkleRootSHA256
	if cert.LucasIdentityOK != nil {
		res.LucasIdentityOK = boolPtr(*cert.LucasIdentityOK)
	}
	if cert.RAMPeakBytes != nil {
		res.PeakRAMBytes = uint64Ptr(*cert.RAMPeakBytes)
	}
	if cert.PeakDiskBytes != nil {
		res.PeakDiskBytes = uint64Ptr(*cert.PeakDiskBytes)
	}
	if cert.ElapsedMS != nil && *cert.ElapsedMS > 0 {
		res.ElapsedMS = *cert.ElapsedMS
	}
	if cert.LocalCUCost != nil {
		res.LocalCUCost = *cert.LocalCUCost
	}
	res.ProofStatus = domain.ProofCertConsistent
	if present, valid := domain.VerifyNativeCertEd25519(cert); present {
		res.Ed25519Verified = boolPtr(valid)
	}
}

func makeStreamLogger(onLog func(stream, line string), stream string) func(line string) {
	if onLog == nil {
		return nil
	}
	return func(line string) {
		onLog(stream, line)
	}
}

func extractLastTwoNonEmptyLines(s string) (prev, last string) {
	for line := range strings.SplitSeq(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			prev = last
			last = trimmed
		}
	}
	return prev, last
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

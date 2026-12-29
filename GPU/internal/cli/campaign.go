package cli

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
	"github.com/agbruneau/Fib/GPU/internal/sysinfo"
)

const (
	// CampaignSchemaVersion identifies the normative JSON report schema emitted by `fibtitan campaign`.
	CampaignSchemaVersion = "fibtitan-campaign-v1"
	// DefaultMaxTBWGiB is the default fail-closed cumulative write ceiling in GiB (SEC-P3-01).
	DefaultMaxTBWGiB uint64 = 2500
	// DefaultMinNVMeGBs is the minimum sustained NVMe I/O rate in GB/s enforced at F(500B) (SEC-P3-02).
	DefaultMinNVMeGBs = 3.0
	// MinReclaimRatio is the minimum VHDX sparse reclaim ratio enforced after F(1T) (SEC-P3-02).
	MinReclaimRatio = 0.90

	campaignMilestone500B  uint64 = 500_000_000_000
	campaignMilestone1T    uint64 = 1_000_000_000_000
	campaignMilestone2420B uint64 = 2_420_000_000_000
	campaignMilestone4T    uint64 = 4_000_000_000_000
	bytesPerGiB                   = float64(uint64(1) << 30)
)

// ErrCampaignAbort wraps fail-closed campaign circuit-breaker errors mapped to ExitRuntimeIO (4).
var ErrCampaignAbort = errors.New("cli: campaign circuit breaker triggered")

// CampaignHostTelemetry captures host-level VHDX sparse and NVMe SMART telemetry (PRD §4.4).
type CampaignHostTelemetry struct {
	SparseVHDXOK          bool    `json:"sparse_vhdx_ok"`
	VHDXPhysBeforeBytes   uint64  `json:"vhdx_phys_before_bytes,string"`
	VHDXPhysPeakBytes     uint64  `json:"vhdx_phys_peak_bytes,string"`
	VHDXPhysAfterBytes    uint64  `json:"vhdx_phys_after_bytes,string"`
	VHDXReclaimRatio      float64 `json:"vhdx_reclaim_ratio"`
	SmartAvailable        bool    `json:"smart_available"`
	SmartWrittenBeforeGiB float64 `json:"smart_written_before_gib"`
	SmartWrittenAfterGiB  float64 `json:"smart_written_after_gib"`
	MaxTBWGiB             float64 `json:"max_tbw_gib"`
}

// CampaignStepReport records the projected and measured outcome of one campaign milestone.
type CampaignStepReport struct {
	N               uint64  `json:"n,string"`
	Regime          string  `json:"regime"`
	Compact         string  `json:"compact"`
	Bitlen          uint64  `json:"bitlen,string,omitempty"`
	ToomChain       []int   `json:"toom_chain,omitempty"`
	IOBackendMode   string  `json:"io_backend_mode"`
	Status          string  `json:"status"`
	ElapsedMS       uint64  `json:"elapsed_ms,string"`
	PeakRAMBytes    uint64  `json:"peak_ram_bytes,string"`
	PeakDiskBytes   uint64  `json:"peak_disk_bytes,string"`
	TotalReadBytes  uint64  `json:"total_read_bytes,string,omitempty"`
	TotalWriteBytes uint64  `json:"total_write_bytes,string"`
	EstimatedTBWGiB float64 `json:"estimated_tbw_gib,omitempty"`
	SustainedIOGBs  float64 `json:"sustained_io_gbs"`
	ResidualBytes   uint64  `json:"residual_bytes,string"`
	CertSHA256      string  `json:"cert_sha256,omitempty"`
	CertPath        string  `json:"cert_path,omitempty"`
	Verified        bool    `json:"verified"`
	BinE2EVerified  bool    `json:"bin_e2e_verified,omitempty"`
	Feasible        bool    `json:"feasible"`
	Reason          string  `json:"reason,omitempty"`
}

// CampaignReport is the structured JSON report emitted by `fibtitan campaign --json` (fibtitan-campaign-v1).
type CampaignReport struct {
	SchemaVersion   string                `json:"schema_version"`
	Sequence        string                `json:"sequence,omitempty"`
	Profile         string                `json:"profile"`
	DryRun          bool                  `json:"dry_run"`
	StartedAt       string                `json:"started_at"`
	LocalCUCost     uint64                `json:"local_cu_cost"`
	ProjectedTBWGiB float64               `json:"projected_tbw_gib"`
	MeasuredTBWGiB  float64               `json:"measured_tbw_gib"`
	HostTelemetry   CampaignHostTelemetry `json:"host_telemetry"`
	Steps           []CampaignStepReport  `json:"steps"`
	OverallStatus   string                `json:"overall_status"`
	ErrorCode       string                `json:"error_code,omitempty"`
	StopReason      string                `json:"stop_reason,omitempty"`
}

type campaignStepSpec struct {
	N               uint64
	Compact         string
	Precision       int
	ChallengePrimes int
}

func applyCampaignFlag(cmd *Command, name, val string) (bool, error) {
	switch name {
	case "--profile":
		up := strings.ToUpper(strings.TrimSpace(val))
		if up != sysinfo.DiskProfileA && up != sysinfo.DiskProfileB {
			return true, fmt.Errorf("%w: --profile must be A or B, got %q", ErrUsage, val)
		}
		cmd.Profile = up
		return true, nil
	case "--steps":
		steps, err := parseCampaignStepsFlag(val)
		if err != nil {
			return true, err
		}
		cmd.CampaignSteps = steps
		cmd.CampaignStepsSet = true
		return true, nil
	case "--out-dir":
		cmd.OutDir = val
		return true, nil
	case "--max-tbw-gib":
		v, err := strconv.ParseUint(strings.TrimSpace(val), 10, 64)
		if err != nil || v == 0 {
			return true, fmt.Errorf("%w: --max-tbw-gib must be a positive integer", ErrUsage)
		}
		cmd.MaxTBWGiB = v
		return true, nil
	case "--min-nvme-gbs":
		v, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return true, fmt.Errorf("%w: --min-nvme-gbs must be a finite non-negative number", ErrUsage)
		}
		cmd.MinNVMeGBs = v
		return true, nil
	default:
		return false, nil
	}
}

func parseCampaignStepsFlag(val string) ([]uint64, error) {
	parts := strings.Split(val, ",")
	steps := make([]uint64, 0, len(parts))
	for _, p := range parts {
		n, err := ParseIndex(strings.TrimSpace(p))
		if err != nil {
			return nil, err
		}
		steps = append(steps, n)
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("%w: --steps must not be empty", ErrUsage)
	}
	return steps, nil
}

// DeriveCampaignStepTimeout computes max(120m, 2 * estimatedCostSec) for one campaign step.
func DeriveCampaignStepTimeout(estimatedCostSec float64) time.Duration {
	if math.IsNaN(estimatedCostSec) || math.IsInf(estimatedCostSec, 0) || estimatedCostSec <= 0 {
		return DefaultCalcTimeout
	}
	derived := time.Duration(math.Ceil(estimatedCostSec*2.0)) * time.Second
	if derived < DefaultCalcTimeout {
		return DefaultCalcTimeout
	}
	return derived
}

// ValidateReclaimRatio enforces the fail-closed VHDX sparse reclaim ratio gate (SEC-P3-02).
func ValidateReclaimRatio(ratio, minRatio float64) error {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < minRatio {
		return fmt.Errorf("%w: VHDX reclaim_ratio %.4f < %.2f threshold (SEC-P3-02)", ErrCampaignAbort, ratio, minRatio)
	}
	return nil
}

func resolveCampaignStepSpecs(cmd *Command) []campaignStepSpec {
	if !cmd.CampaignStepsSet {
		if cmd.Profile == sysinfo.DiskProfileB {
			return []campaignStepSpec{
				{N: 3_210_000_000_000, Compact: "off", Precision: 7, ChallengePrimes: 16},
				{N: campaignMilestone4T, Compact: "sb2", Precision: 7, ChallengePrimes: 16},
				{N: 4_390_000_000_000, Compact: "off", Precision: 7, ChallengePrimes: 16},
			}
		}
		return []campaignStepSpec{
			{N: 250_000_000_000, Compact: "off", Precision: 7, ChallengePrimes: 16},
			{N: campaignMilestone500B, Compact: "off", Precision: 7, ChallengePrimes: 16},
			{N: campaignMilestone1T, Compact: "off", Precision: 7, ChallengePrimes: 16},
			{N: 1_500_000_000_000, Compact: "off", Precision: 7, ChallengePrimes: 16},
			{N: 2_000_000_000_000, Compact: "off", Precision: 7, ChallengePrimes: 16},
			{N: campaignMilestone2420B, Compact: "sb2", Precision: 34, ChallengePrimes: 32},
		}
	}

	specs := make([]campaignStepSpec, 0, len(cmd.CampaignSteps))
	for _, n := range cmd.CampaignSteps {
		spec := campaignStepSpec{
			N:               n,
			Compact:         cmd.Compact,
			Precision:       cmd.Precision,
			ChallengePrimes: cmd.ChallengePrimes,
		}
		if !cmd.CompactExplicit {
			switch n {
			case campaignMilestone2420B, campaignMilestone4T:
				spec.Compact = "sb2"
			default:
				spec.Compact = "off"
			}
		}
		if n == campaignMilestone2420B {
			if !cmd.PrecisionExplicit {
				spec.Precision = 34
			}
			if !cmd.PrimesExplicit {
				spec.ChallengePrimes = 32
			}
		}
		specs = append(specs, spec)
	}
	return specs
}

func (r *runner) runCampaign(ctx context.Context, cmd *Command, stdout, stderr io.Writer, emittedJSON *bool) error {
	if err := validateUnsafeCheckpointPaths(cmd.CheckpointDir, ""); err != nil {
		return err
	}
	privKey, err := loadOptionalSigningKey(cmd.SignKey)
	if err != nil {
		return err
	}
	host, err := r.probeFn(ctx, cmd.SpillDir, cmd.WorkerDir)
	if err != nil {
		return err
	}
	if err := validateCampaignHost(cmd, host); err != nil {
		return err
	}

	specs := resolveCampaignStepSpecs(cmd)
	report := newCampaignReport(cmd, len(specs))

	plans, preflightErr := r.preflightCampaignSteps(cmd, specs, host, report)
	if preflightErr != nil {
		report.OverallStatus = "FAIL"
		report.StopReason = preflightErr.Error()
		return finishCampaignOutput(stdout, cmd, report, preflightErr, emittedJSON)
	}

	if cmd.DryRun {
		report.OverallStatus = "PASS"
		return emitCampaignOutput(stdout, cmd, report)
	}

	execErr := r.executeCampaignSteps(ctx, cmd, specs, plans, host, privKey, report, stderr)
	if cmd.OutDir != "" {
		if wErr := persistCampaignReports(cmd.OutDir, report); wErr != nil && execErr == nil {
			execErr = wErr
		}
	}
	return finishCampaignOutput(stdout, cmd, report, execErr, emittedJSON)
}

func newCampaignReport(cmd *Command, stepCount int) *CampaignReport {
	campSeq := ""
	if cmd.Sequence != "" && cmd.Sequence != "fib" {
		campSeq = cmd.Sequence
	}
	return &CampaignReport{
		SchemaVersion: CampaignSchemaVersion,
		Sequence:      campSeq,
		Profile:       cmd.Profile,
		DryRun:        cmd.DryRun,
		StartedAt:     time.Now().UTC().Format(time.RFC3339),
		LocalCUCost:   0,
		HostTelemetry: CampaignHostTelemetry{
			MaxTBWGiB: float64(cmd.MaxTBWGiB),
		},
		Steps:         make([]CampaignStepReport, stepCount),
		OverallStatus: "FAIL",
	}
}

func finishCampaignOutput(stdout io.Writer, cmd *Command, report *CampaignReport, err error, emittedJSON *bool) error {
	if err != nil {
		report.ErrorCode = ClassifyErrorCode(err)
	}
	_ = emitCampaignOutput(stdout, cmd, report)
	if cmd.JSON && emittedJSON != nil {
		*emittedJSON = true
	}
	return err
}

func validateCampaignHost(cmd *Command, host *sysinfo.HostInfo) error {
	spillPath := cmd.SpillDir
	if strings.TrimSpace(spillPath) == "" {
		spillPath = host.SpillDir
	}
	if unsafe, reason := sysinfo.IsUnsafeSpillPath(spillPath, host.SpillFS); unsafe {
		return fmt.Errorf("%w: %s", sysinfo.ErrSpillFilesystemRejected, reason)
	}
	// Unidirectional profile check: --profile B requires DiskProfileB, while --profile A is allowed on both A and B.
	if cmd.Profile == sysinfo.DiskProfileB && host.DiskProfile != sysinfo.DiskProfileB {
		return fmt.Errorf("%w: --profile B requires disk_profile B (>= 515 GiB free), got %q",
			ErrCampaignAbort, host.DiskProfile)
	}
	return nil
}

func (r *runner) preflightCampaignSteps(
	cmd *Command,
	specs []campaignStepSpec,
	host *sysinfo.HostInfo,
	report *CampaignReport,
) ([]*sysinfo.ExecutionPlan, error) {
	plans := make([]*sysinfo.ExecutionPlan, len(specs))
	var projectedTBW float64
	var firstErr error
	binTargetN := r.resolveBinE2ETargetN()

	for i, spec := range specs {
		plan, pErr := planCampaignStep(cmd, spec, host, "sci")
		plans[i] = plan
		stepRep := CampaignStepReport{
			N:             spec.N,
			Compact:       spec.Compact,
			IOBackendMode: host.IOBackendMode,
			Status:        "DRY_RUN",
		}
		if plan != nil {
			stepRep.Regime = plan.Regime
			stepRep.Bitlen = plan.Bitlen
			stepRep.ToomChain = plan.ToomChain
			stepRep.PeakRAMBytes = plan.PeakRAMBytes
			stepRep.PeakDiskBytes = plan.PeakDiskBytes
			stepRep.EstimatedTBWGiB = plan.EstimatedTBWGiB
		}
		if pErr != nil {
			stepRep.Feasible = false
			stepRep.Status = "INFEASIBLE"
			stepRep.Reason = pErr.Error()
			if firstErr == nil {
				firstErr = pErr
			}
			report.Steps[i] = stepRep
			continue
		}
		if dErr := checkStepDiskMargin(plan, host); dErr != nil {
			stepRep.Feasible = false
			stepRep.Status = "INFEASIBLE"
			stepRep.Reason = dErr.Error()
			if firstErr == nil {
				firstErr = dErr
			}
			report.Steps[i] = stepRep
			continue
		}
		stepRep.Feasible = true
		projectedTBW += plan.EstimatedTBWGiB
		if cmd.Include1TBinE2E && spec.N == binTargetN {
			if binPlan, bErr := planCampaignStep(cmd, spec, host, "bin"); bErr == nil && binPlan != nil {
				projectedTBW += binPlan.EstimatedTBWGiB
			}
		}
		report.Steps[i] = stepRep
	}

	report.ProjectedTBWGiB = projectedTBW
	if firstErr != nil {
		return plans, firstErr
	}
	if projectedTBW > float64(cmd.MaxTBWGiB) {
		return plans, fmt.Errorf("%w: projected TBW %.2f GiB exceeds --max-tbw-gib %d (SEC-P3-01)",
			ErrCampaignAbort, projectedTBW, cmd.MaxTBWGiB)
	}
	return plans, nil
}

func planCampaignStep(cmd *Command, spec campaignStepSpec, host *sysinfo.HostInfo, format string) (*sysinfo.ExecutionPlan, error) {
	opts := sysinfo.PlanOptions{
		TargetN:           spec.N,
		Sequence:          cmd.Sequence,
		Engine:            cmd.Engine,
		Format:            format,
		LeafLimbsOverride: cmd.LeafLimbs,
		CompactMode:       spec.Compact,
		SpillDir:          cmd.SpillDir,
		WorkerDir:         cmd.WorkerDir,
		PunchHole:         cmd.PunchHole,
		CheckpointPolicy:  cmd.CheckpointPolicy,
	}
	plan, err := sysinfo.PlanExecution(opts, host)
	if err != nil {
		return plan, err
	}
	if cmd.Engine == "auto" && plan.Engine == "cuda" && host.CUDAWorkerPath == "" && host.CPUWorkerPath != "" {
		opts.Engine = "cpu"
		return sysinfo.PlanExecution(opts, host)
	}
	return plan, nil
}

func checkStepDiskMargin(plan *sysinfo.ExecutionPlan, host *sysinfo.HostInfo) error {
	if plan == nil || plan.PeakDiskBytes == 0 {
		return nil
	}
	required := plan.PeakDiskBytes + sysinfo.DiskSafetyMarginBytes
	avail := host.DiskFreeBytes
	if host.WSL2 && host.WSLMntCFreeBytes > 0 && host.WSLMntCFreeBytes < avail {
		avail = host.WSLMntCFreeBytes
	}
	if avail < required {
		return fmt.Errorf("%w: step N=%d requires %d bytes free (peak %d + 35 GiB margin), available %d bytes",
			sysinfo.ErrInsufficientDiskBudget, plan.N, required, plan.PeakDiskBytes, avail)
	}
	return nil
}

func (r *runner) executeCampaignSteps(
	ctx context.Context,
	cmd *Command,
	specs []campaignStepSpec,
	plans []*sysinfo.ExecutionPlan,
	host *sysinfo.HostInfo,
	privKey ed25519.PrivateKey,
	report *CampaignReport,
	stderr io.Writer,
) error {
	if err := ensureCampaignDirs(cmd); err != nil {
		report.OverallStatus = "FAIL"
		report.StopReason = err.Error()
		return err
	}

	var cumWriteBytes uint64
	binTargetN := r.resolveBinE2ETargetN()

	for i, spec := range specs {
		if err := r.executeAndGateCampaignStep(ctx, cmd, spec, plans[i], host, privKey, &report.Steps[i], report, &cumWriteBytes, binTargetN, stderr); err != nil {
			report.OverallStatus = "FAIL"
			report.StopReason = err.Error()
			return err
		}
	}

	report.OverallStatus = "PASS"
	return nil
}

func (r *runner) executeAndGateCampaignStep(
	ctx context.Context,
	cmd *Command,
	spec campaignStepSpec,
	plan *sysinfo.ExecutionPlan,
	host *sysinfo.HostInfo,
	privKey ed25519.PrivateKey,
	stepRep *CampaignStepReport,
	report *CampaignReport,
	cumWriteBytes *uint64,
	binTargetN uint64,
	stderr io.Writer,
) error {
	if err := checkMeasuredTBWBudget(*cumWriteBytes, cmd.MaxTBWGiB, spec.N); err != nil {
		stepRep.Status = "ABORTED"
		stepRep.Reason = err.Error()
		return err
	}

	calcRep, stepErr := r.runOneCampaignStep(ctx, cmd, spec, plan, privKey, stderr)
	if stepErr != nil {
		stepRep.Status = "FAIL"
		stepRep.Reason = stepErr.Error()
		return stepErr
	}

	if r.afterStepHookFn != nil {
		r.afterStepHookFn(spec.N, cmd.SpillDir, cmd.CheckpointDir)
	}

	resEntries, resBytes := measureCampaignResiduals(cmd.SpillDir, cmd.CheckpointDir)
	fillStepMeasuredFields(stepRep, calcRep, host.IOBackendMode, resBytes)

	*cumWriteBytes += calcRep.TotalWriteBytes
	report.MeasuredTBWGiB = float64(*cumWriteBytes) / bytesPerGiB

	if err := evaluatePostStepCircuitBreakers(cmd, spec.N, calcRep, resEntries, resBytes, *cumWriteBytes, stepRep); err != nil {
		return err
	}

	if cmd.Include1TBinE2E && spec.N == binTargetN {
		binWrite, bErr := r.runCampaignBinE2E(ctx, cmd, spec, plan, stderr)
		if bErr != nil {
			stepRep.Status = "FAIL"
			stepRep.Reason = bErr.Error()
			return bErr
		}
		*cumWriteBytes += binWrite
		report.MeasuredTBWGiB = float64(*cumWriteBytes) / bytesPerGiB
		stepRep.BinE2EVerified = true
	}
	return nil
}

func evaluatePostStepCircuitBreakers(
	cmd *Command,
	stepN uint64,
	calcRep *CalcJSONReport,
	resEntries int,
	resBytes, cumWriteBytes uint64,
	stepRep *CampaignStepReport,
) error {
	if resEntries > 0 || resBytes > 0 {
		resErr := fmt.Errorf("%w: D-08 residual detected after N=%d (%d entries, %d bytes) (SEC-P3-03)",
			ErrCampaignAbort, stepN, resEntries, resBytes)
		stepRep.Status = "FAIL"
		stepRep.Reason = resErr.Error()
		return resErr
	}
	if err := checkMeasuredTBWBudget(cumWriteBytes, cmd.MaxTBWGiB, stepN); err != nil {
		stepRep.Status = "ABORTED"
		stepRep.Reason = err.Error()
		return err
	}
	if stepN == campaignMilestone500B && cmd.MinNVMeGBs > 0 && calcRep.SustainedIOGBs < cmd.MinNVMeGBs {
		ioErr := fmt.Errorf("%w: F(500B) sustained_io_gbs %.2f < %.2f threshold (SEC-P3-02)",
			ErrCampaignAbort, calcRep.SustainedIOGBs, cmd.MinNVMeGBs)
		stepRep.Status = "FAIL"
		stepRep.Reason = ioErr.Error()
		return ioErr
	}
	return nil
}

func (r *runner) runOneCampaignStep(
	ctx context.Context,
	cmd *Command,
	spec campaignStepSpec,
	plan *sysinfo.ExecutionPlan,
	privKey ed25519.PrivateKey,
	stderr io.Writer,
) (*CalcJSONReport, error) {
	timeout := cmd.Timeout
	if timeout == 0 {
		var estSec float64
		if plan != nil {
			estSec = plan.EstimatedCostSec
		}
		timeout = DeriveCampaignStepTimeout(estSec)
	}
	stepCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stepCmd := &Command{
		Subcommand:       "calc",
		Sequence:         cmd.Sequence,
		Targets:          []uint64{spec.N},
		Engine:           cmd.Engine,
		Format:           "sci",
		Precision:        spec.Precision,
		ChallengePrimes:  spec.ChallengePrimes,
		LeafLimbs:        cmd.LeafLimbs,
		SpillDir:         cmd.SpillDir,
		PunchHole:        cmd.PunchHole,
		Compact:          spec.Compact,
		MerkleChunkBytes: cmd.MerkleChunkBytes,
		CheckpointDir:    cmd.CheckpointDir,
		CheckpointPolicy: cmd.CheckpointPolicy,
		KeepCheckpoints:  false,
		WorkerDir:        cmd.WorkerDir,
		Threads:          cmd.Threads,
		Timeout:          timeout,
		Quiet:            cmd.Quiet,
	}

	succeeded := false
	defer func() {
		purgeRunArtifacts(stepCmd.SpillDir, stepCmd.CheckpointDir, succeeded, false)
	}()

	calcRep, err := r.executeCalcTarget(stepCtx, stepCmd, spec.N, stderr)
	if err != nil {
		return nil, err
	}
	verifyOpts := oracle.VerifyCertOptions{}
	if privKey != nil {
		if sErr := oracle.SignCertificateEd25519(&calcRep.Certificate, privKey); sErr != nil {
			return nil, sErr
		}
		if pub, ok := privKey.Public().(ed25519.PublicKey); ok {
			verifyOpts.ExpectedEd25519Pubkey = pub
			verifyOpts.RequireEd25519 = true
		}
	}
	if vErr := oracle.VerifyCertV11(&calcRep.Certificate, verifyOpts); vErr != nil {
		return nil, fmt.Errorf("%w: certificate self-verify for N=%d: %w", errVerifyIntegrity, spec.N, vErr)
	}
	if cmd.OutDir != "" {
		prefix := "fib"
		if cmd.Sequence == "lucas" || cmd.Sequence == "pair" {
			prefix = cmd.Sequence
		}
		certPath := filepath.Join(cmd.OutDir, fmt.Sprintf("%s_%d.cert.json", prefix, spec.N))
		if wErr := writeCertAtomically(certPath, &calcRep.Certificate); wErr != nil {
			return nil, wErr
		}
		calcRep.CertPath = certPath
	}
	succeeded = true
	return calcRep, nil
}

func (r *runner) runCampaignBinE2E(
	ctx context.Context,
	cmd *Command,
	spec campaignStepSpec,
	plan *sysinfo.ExecutionPlan,
	stderr io.Writer,
) (uint64, error) {
	binDir := cmd.SpillDir
	if strings.TrimSpace(binDir) == "" {
		binDir = os.TempDir()
	}
	ext := ".fibc"
	prefix := "fib"
	switch cmd.Sequence {
	case "lucas":
		ext = ".lucc"
		prefix = "lucas"
	case "pair":
		prefix = "pair"
	}
	fibcPath := filepath.Join(binDir, fmt.Sprintf("%s_%d_e2e%s", prefix, spec.N, ext))
	defer func() {
		_ = os.Remove(fibcPath)
	}()

	timeout := cmd.Timeout
	if timeout == 0 {
		var estSec float64
		if plan != nil {
			estSec = plan.EstimatedCostSec
		}
		timeout = DeriveCampaignStepTimeout(estSec)
	}
	stepCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	binCmd := &Command{
		Subcommand:       "calc",
		Sequence:         cmd.Sequence,
		Targets:          []uint64{spec.N},
		Engine:           cmd.Engine,
		Format:           "bin",
		FormatExplicit:   true,
		Output:           fibcPath,
		Precision:        spec.Precision,
		ChallengePrimes:  spec.ChallengePrimes,
		LeafLimbs:        cmd.LeafLimbs,
		SpillDir:         cmd.SpillDir,
		PunchHole:        cmd.PunchHole,
		Compact:          spec.Compact,
		MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
		WorkerDir:        cmd.WorkerDir,
		Threads:          cmd.Threads,
		Timeout:          timeout,
		Quiet:            cmd.Quiet,
	}

	calcRep, err := r.executeCalcTarget(stepCtx, binCmd, spec.N, stderr)
	if err != nil {
		return 0, err
	}

	expRoot := calcRep.Certificate.MerkleRootSHA256
	if cmd.Sequence == "lucas" {
		expRoot = calcRep.Certificate.LucasMerkleRootSHA256
	}
	verifyCmd := &Command{
		Subcommand:         "verify",
		TargetPath:         fibcPath,
		Precision:          spec.Precision,
		ChallengePrimes:    oracle.MaxChallengePrimes,
		MerkleChunkBytes:   fibc.DefaultMerkleChunkBytes,
		ExpectedMerkleRoot: expRoot,
		Quiet:              true,
	}
	if vErr := r.runVerify(verifyCmd, io.Discard); vErr != nil {
		return calcRep.TotalWriteBytes, vErr
	}
	if rmErr := os.Remove(fibcPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		return calcRep.TotalWriteBytes, fmt.Errorf("%w: failed removing opt-in .fibc %s: %w", ErrCampaignAbort, fibcPath, rmErr)
	}
	return calcRep.TotalWriteBytes, nil
}

func (r *runner) resolveBinE2ETargetN() uint64 {
	if r.binE2ETargetN > 0 {
		return r.binE2ETargetN
	}
	return campaignMilestone1T
}

func fillStepMeasuredFields(dst *CampaignStepReport, calcRep *CalcJSONReport, fallbackIO string, residualBytes uint64) {
	dst.Regime = calcRep.Regime
	if calcRep.Sequence == "lucas" {
		dst.Bitlen = calcRep.LucasBitlen
	} else {
		dst.Bitlen = calcRep.Bitlen
	}
	if calcRep.IOBackendMode != "" {
		dst.IOBackendMode = calcRep.IOBackendMode
	} else {
		dst.IOBackendMode = fallbackIO
	}
	dst.Status = "PASS"
	dst.ElapsedMS = calcRep.ElapsedMS
	dst.PeakRAMBytes = calcRep.RAMPeakBytes
	dst.PeakDiskBytes = calcRep.PeakDiskBytes
	dst.TotalReadBytes = calcRep.TotalReadBytes
	dst.TotalWriteBytes = calcRep.TotalWriteBytes
	dst.SustainedIOGBs = calcRep.SustainedIOGBs
	dst.ResidualBytes = residualBytes
	dst.CertSHA256 = calcRep.Certificate.CertSHA256
	dst.CertPath = calcRep.CertPath
	dst.Verified = true
}

func checkMeasuredTBWBudget(cumWriteBytes, maxTBWGiB, stepN uint64) error {
	measuredGiB := float64(cumWriteBytes) / bytesPerGiB
	if measuredGiB > float64(maxTBWGiB) {
		return fmt.Errorf("%w: cumulative written %.2f GiB exceeds --max-tbw-gib %d at N=%d (SEC-P3-01)",
			ErrCampaignAbort, measuredGiB, maxTBWGiB, stepN)
	}
	return nil
}

func ensureCampaignDirs(cmd *Command) error {
	for _, dir := range []string{cmd.SpillDir, cmd.CheckpointDir, cmd.OutDir} {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create campaign dir %s: %w", dir, err)
		}
	}
	return nil
}

func measureCampaignResiduals(spillDir, ckptDir string) (entries int, totalBytes uint64) {
	e1, b1 := measureDirResidual(spillDir)
	e2, b2 := measureDirResidual(ckptDir)
	return e1 + e2, b1 + b2
}

func measureDirResidual(dir string) (entries int, totalBytes uint64) {
	if strings.TrimSpace(dir) == "" {
		return 0, 0
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	for _, e := range list {
		entries++
		if info, iErr := e.Info(); iErr == nil {
			if sz := info.Size(); sz > 0 {
				totalBytes += uint64(sz)
			}
		}
	}
	return entries, totalBytes
}

func persistCampaignReports(outDir string, report *CampaignReport) error {
	jsonPath := filepath.Join(outDir, "campaign_report.json")
	if err := writeCertAtomically(jsonPath, report); err != nil {
		return err
	}
	mdPath := filepath.Join(outDir, "campaign_report.md")
	return writeBytesAtomically(mdPath, []byte(formatCampaignMarkdown(report)))
}

func formatCampaignMarkdown(rep *CampaignReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# FibTitan Campaign Report (`%s` · Profile `%s`)\n\n", rep.SchemaVersion, rep.Profile)
	fmt.Fprintf(&b, "- **Status**: `%s` (`dry_run=%t`, `local_cu_cost=%d`)\n", rep.OverallStatus, rep.DryRun, rep.LocalCUCost)
	fmt.Fprintf(&b, "- **Started**: `%s`\n", rep.StartedAt)
	fmt.Fprintf(&b, "- **Projected TBW**: `%.2f GiB` · **Measured TBW**: `%.2f GiB` (limit `%.0f GiB`)\n\n",
		rep.ProjectedTBWGiB, rep.MeasuredTBWGiB, rep.HostTelemetry.MaxTBWGiB)
	b.WriteString("| N | Regime | Compact | I/O Backend | Status | Elapsed (ms) | Peak RAM (B) | Peak Disk (B) | Written (B) | I/O (GB/s) | Residual (B) | Verified |\n")
	b.WriteString("|---:|---|---|---|---|---:|---:|---:|---:|---:|---:|---|\n")
	for i := range rep.Steps {
		s := &rep.Steps[i]
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s [MESURÉ] | %d | %d | %d | %d | %.2f | %d | %t |\n",
			s.N, s.Regime, s.Compact, s.IOBackendMode, s.Status,
			s.ElapsedMS, s.PeakRAMBytes, s.PeakDiskBytes, s.TotalWriteBytes,
			s.SustainedIOGBs, s.ResidualBytes, s.Verified)
	}
	return b.String()
}

func emitCampaignOutput(stdout io.Writer, cmd *Command, rep *CampaignReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	_, _ = fmt.Fprintf(stdout, "fibtitan campaign profile=%s dry_run=%t steps=%d projected_tbw_gib=%.2f measured_tbw_gib=%.2f status=%s local_cu_cost=0\n",
		rep.Profile, rep.DryRun, len(rep.Steps), rep.ProjectedTBWGiB, rep.MeasuredTBWGiB, rep.OverallStatus)
	return nil
}

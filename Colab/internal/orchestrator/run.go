package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/bundle"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/remoteprobe"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

// DefaultMaxPullBytes is the default anti-WAN-wall ceiling for --pull-fibc (64 MiB).
const DefaultMaxPullBytes uint64 = 64 << 20

// RunRequest configures `fibcolab run <N>`.
type RunRequest struct {
	N                  uint64
	Sequence           string // "fib" (default), "lucas", or "pair"
	Mode               string // "gpu" or "cpu"
	Provider           string // "colab" (default) or "ssh"
	RemoteWorkDir      string
	GPUTier            string
	HighMem            bool
	FallbackTier       bool
	FallbackCPU        bool
	AllowUnmeasured    bool
	YesSpendCU         bool
	MaxCU              float64
	BurnRateOverride   float64
	YesSpendUSD        bool
	HourlyRateUSD      float64
	MaxUSD             float64
	Timeout            time.Duration
	TTL                time.Duration
	SessionName        string
	KeepSession        bool
	Precision          int
	ChallengePrimes    int
	MerkleChunk        string
	CPUAlgo            string
	Checkpoint         bool
	CheckpointPolicy   string
	Resume             bool
	ResumeRunID        string
	PullFIBCPath       string
	MaxPullBytes       uint64
	CertOutPath        string
	ReportOutPath      string
	ExportNotebookPath string
}

type runBudgetOutcome struct {
	GPUTier                   string
	Candidates                []TierCandidate
	AllowA100StandardFallback bool
	Timeout                   time.Duration
	EffectiveTTL              time.Duration
	TimeoutByTier             map[string]time.Duration
	EstimatedMaxCU            float64
	EstimatedCUByTier         map[string]float64
	HourlyRateUSD             float64
	EstimatedMaxUSD           float64
	SSHMode                   bool
}

func (b runBudgetOutcome) estimatedCUFor(tier string) float64 {
	if v, ok := b.EstimatedCUByTier[tier]; ok {
		return v
	}
	return b.EstimatedMaxCU
}

func (b runBudgetOutcome) timeoutFor(tier string) time.Duration {
	if d, ok := b.TimeoutByTier[tier]; ok && d > 0 {
		return d
	}
	return b.Timeout
}

// Run orchestrates a single-engine remote computation (`gpu` or `cpu`) with
// local 0-CU / 0-USD pre-flight checks, ephemeral Ed25519 signing, local verification,
// and guaranteed remote cleanup + teardown (EF-COL-05, EF-P5-02).
func (o *Orchestrator) Run(ctx context.Context, req RunRequest) (*report.RunReport, error) {
	start := time.Now()
	sshMode := o.isSSH(req.Provider)
	norm, offPlan, bOut, err := prepareRunPreFlight(req, sshMode)
	if err != nil {
		return nil, err
	}

	localStage, err := os.MkdirTemp("", "fibcolab-run-*")
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create local staging dir: %w", err))
	}
	defer func() { _ = os.RemoveAll(localStage) }()

	// On Colab, build Linux binaries BEFORE allocating any paid VM (0 CU).
	// On SSH, probe remote architecture first so TargetArch matches x86_64/aarch64.
	var linuxArts *bundle.LinuxArtifacts
	if !sshMode {
		linuxArts, err = o.BuildLinuxFn(ctx, o.RepoPaths, bundle.BuildLinuxOptions{
			StagingDir:   filepath.Join(localStage, "linux"),
			BuildCPU:     norm.Mode == "cpu",
			BuildGPU:     norm.Mode == "gpu",
			BuildEngines: norm.Mode == "gpu" && norm.N > remoteprobe.R1AutoMaxIndex,
		})
		if err != nil {
			return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
		}
	}
	hostArts, err := o.BuildHostFn(ctx, o.RepoPaths, bundle.BuildHostOptions{
		StagingDir:    filepath.Join(localStage, "host"),
		BuildCPU:      false,
		BuildGPU:      true,
		ReusePrebuilt: true,
	})
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
	}
	if !sshMode {
		o.emitProgress("bundle", 1, 6, start)
	}

	kp, err := generateEphemeralKeypair(localStage)
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, err)
	}
	defer clear(kp.Seed)

	workDir := ""
	if sshMode {
		workDir = o.remoteWorkDir(norm.RemoteWorkDir)
	}
	lease, err := o.acquireLease(ctx, buildRunLeaseOptions(norm, workDir, bOut))
	if err != nil {
		return nil, err
	}
	execTimeout := bOut.timeoutFor(lease.GPUTier)
	norm.Timeout = execTimeout
	runCtx, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()

	o.emitProvisionAndHook(lease, sshMode, 6, start)

	rep := newRunReport("run", norm.Mode, norm.N, offPlan, lease, norm.Precision, norm.ExportNotebookPath, bOut)
	execErr := o.executeRunInLease(runCtx, lease, norm, linuxArts, hostArts, kp, localStage, sshMode, workDir, start, rep)
	return finalizeRunOutput(rep, lease, start, norm.ReportOutPath, execErr)
}

func buildRunLeaseOptions(norm RunRequest, workDir string, bOut runBudgetOutcome) AcquireLeaseOptions {
	return AcquireLeaseOptions{
		Provider:                  norm.Provider,
		RemoteWorkDir:             workDir,
		SessionName:               norm.SessionName,
		GPUTier:                   bOut.GPUTier,
		HighMem:                   norm.HighMem,
		FallbackTier:              len(bOut.Candidates) > 1,
		Candidates:                bOut.Candidates,
		AllowA100StandardFallback: bOut.AllowA100StandardFallback,
		KeepSession:               norm.KeepSession,
		ReuseExisting:             norm.SessionName != "",
		TTL:                       bOut.EffectiveTTL,
		ExportPath:                norm.ExportNotebookPath,
		RunID:                     norm.ResumeRunID,
	}
}

func (o *Orchestrator) emitProvisionAndHook(lease *SessionLease, sshMode bool, totalPhases uint64, start time.Time) {
	if sshMode {
		o.emitProgress("provision", 1, totalPhases, start)
	} else {
		o.emitProgress("provision", 2, totalPhases, start)
	}
	lease.OnTeardown = func() {
		o.emitProgress("teardown", totalPhases, totalPhases, start)
	}
}

func finalizeRunOutput(rep *report.RunReport, lease *SessionLease, start time.Time, reportOutPath string, execErr error) (*report.RunReport, error) {
	rep.SessionStopped = lease.Stopped
	rep.RemotePurged = lease.Purged
	rep.ElapsedMS = uint64(max(int64(0), time.Since(start).Milliseconds()))
	if execErr != nil {
		rep.OK = false
		rep.Reason = execErr.Error()
		return rep, execErr
	}
	rep.OK = true
	if reportOutPath != "" {
		if wErr := report.WriteJSONAtomic(reportOutPath, rep); wErr != nil {
			return rep, WithExitCode(ExitRuntimeIO, fmt.Errorf("write --report-out: %w", wErr))
		}
	}
	return rep, nil
}

func newRunReport(
	command, mode string,
	n uint64,
	offPlan *remoteprobe.OfflinePlan,
	lease *SessionLease,
	precision int,
	nbPath string,
	bOut runBudgetOutcome,
) *report.RunReport {
	rep := &report.RunReport{
		SchemaVersion:      report.SchemaVersion,
		Command:            command,
		Mode:               mode,
		Sequence:           offPlan.Sequence,
		N:                  n,
		Bitlen:             offPlan.Bitlen,
		Limbs:              offPlan.Limbs,
		LucasBitlen:        offPlan.LucasBitlen,
		LucasLimbs:         offPlan.LucasLimbs,
		ResultBytes:        offPlan.ResultBytes,
		Session:            lease.SessionName,
		Endpoint:           lease.Endpoint,
		GPUTier:            lease.GPUTier,
		Transport:          "ssh",
		ProofStatus:        report.ProofNone,
		SciPrecision:       precision,
		EstimatedMaxCU:     bOut.estimatedCUFor(lease.GPUTier),
		NotebookExportPath: nbPath,
	}
	if bOut.SSHMode {
		rep.Provider = ProviderSSH
		rep.HourlyRateUSD = bOut.HourlyRateUSD
		rep.EstimatedMaxUSD = bOut.EstimatedMaxUSD
		rep.TeardownNotice = report.DefaultSSHTeardownNotice
	} else {
		rep.RateVersion = budget.RateVersion
	}
	return rep
}

func prepareRunPreFlight(req RunRequest, sshMode bool) (RunRequest, *remoteprobe.OfflinePlan, runBudgetOutcome, error) {
	norm := normalizeRunDefaults(req, sshMode)
	seq, seqErr := remoteprobe.NormalizeSequence(norm.Sequence)
	if seqErr != nil {
		return norm, nil, runBudgetOutcome{}, WithExitCode(ExitUsage, seqErr)
	}
	norm.Sequence = seq
	if err := validateRunCheckpointAndResume(&norm); err != nil {
		return norm, nil, runBudgetOutcome{}, err
	}
	if norm.PullFIBCPath != "" {
		frameBytes := remoteprobe.EstimateSequenceBytes(norm.N, norm.Sequence)
		if frameBytes > norm.MaxPullBytes {
			return norm, nil, runBudgetOutcome{}, WithExitCode(ExitUsage, fmt.Errorf(
				"target N=%d (%s) binary frame size (%d bytes) exceeds --max-pull-bytes (%d bytes)", norm.N, norm.Sequence, frameBytes, norm.MaxPullBytes))
		}
	}

	tier, profileName, err := resolveRunTierAndProfile(norm.GPUTier, sshMode)
	if err != nil {
		return norm, nil, runBudgetOutcome{}, WithExitCode(ExitUsage, err)
	}
	norm.GPUTier = tier

	if !sshMode && tier == budget.TierBest {
		offPlan, bOut, bErr := prepareColabBestPreFlight(norm, false)
		if bErr != nil {
			return norm, nil, runBudgetOutcome{}, bErr
		}
		norm.Timeout = bOut.Timeout
		return norm, offPlan, bOut, nil
	}

	provider := ProviderColab
	if sshMode {
		provider = ProviderSSH
	}
	offPlan, planErr := remoteprobe.PlanOffline(remoteprobe.OfflinePlanRequest{
		N:               norm.N,
		Sequence:        norm.Sequence,
		Provider:        provider,
		ProfileName:     profileName,
		Mode:            norm.Mode,
		AllowUnmeasured: norm.AllowUnmeasured,
		HighMem:         norm.HighMem,
	})
	if planErr != nil {
		return norm, nil, runBudgetOutcome{}, WithExitCode(ExitCodeOf(planErr), planErr)
	}

	bOut, err := checkRunBudget(norm, offPlan, sshMode, false)
	if err != nil {
		return norm, nil, runBudgetOutcome{}, WithExitCode(ExitUsage, err)
	}
	if !sshMode {
		bOut.AllowA100StandardFallback = isA100StandardFeasible(norm.N, norm.Sequence, norm.Mode, norm.AllowUnmeasured, false)
	}
	norm.Timeout = bOut.Timeout
	return norm, offPlan, bOut, nil
}

func validateRunCheckpointAndResume(norm *RunRequest) error {
	norm.ResumeRunID = strings.TrimSpace(norm.ResumeRunID)
	hasCkptFlags := norm.Checkpoint || norm.Resume || norm.CheckpointPolicy != "" || norm.ResumeRunID != ""
	if norm.Mode == "cpu" && hasCkptFlags {
		return WithExitCode(ExitUsage, errors.New("--checkpoint, --checkpoint-policy, --resume, and --resume-run-id are not supported in --mode cpu"))
	}
	if norm.ResumeRunID != "" {
		if err := validateResumeRunID(norm.ResumeRunID); err != nil {
			return err
		}
		norm.Resume = true
	}
	return nil
}

func isA100StandardFeasible(n uint64, sequence, mode string, allowUnmeasured, remoteFIBCVerify bool) bool {
	_, err := remoteprobe.PlanOffline(remoteprobe.OfflinePlanRequest{
		N:                n,
		Sequence:         sequence,
		Provider:         ProviderColab,
		ProfileName:      "A100-40",
		Mode:             mode,
		RemoteFIBCVerify: remoteFIBCVerify,
		AllowUnmeasured:  allowUnmeasured,
		HighMem:          false,
	})
	return err == nil
}

func prepareColabBestPreFlight(norm RunRequest, remoteFIBCVerify bool) (*remoteprobe.OfflinePlan, runBudgetOutcome, error) {
	if norm.BurnRateOverride != 0 {
		return nil, runBudgetOutcome{}, WithExitCode(ExitUsage, fmt.Errorf("%w: --burn-rate cannot be combined with --gpu best", budget.ErrInvalidBurnRate))
	}
	order := budget.BestGPUTiers()
	if norm.FallbackCPU && norm.Mode != "cross-verify" {
		order = append(order, "none")
	}

	candidates := make([]TierCandidate, 0, len(order))
	cuByTier := make(map[string]float64, len(order))
	timeoutByTier := make(map[string]time.Duration, len(order))
	var (
		bestPlan       *remoteprobe.OfflinePlan
		bestTimeout    time.Duration
		bestTTL        time.Duration
		bestEstCU      float64
		firstPlanErr   error
		firstBudgetErr error
	)

	for _, tier := range order {
		plan, hm, pErr := planOfflineForCandidateTier(norm, tier, remoteFIBCVerify)
		if pErr != nil {
			if firstPlanErr == nil {
				firstPlanErr = pErr
			}
			continue
		}
		candTimeout := derivePlanTimeout(norm.Timeout, plan, false)
		candTTL, ttlErr := resolveEffectiveKeepSessionTTL(norm.KeepSession, candTimeout, norm.TTL, false)
		if ttlErr != nil {
			if firstBudgetErr == nil {
				firstBudgetErr = ttlErr
			}
			continue
		}
		bRes, bErr := budget.Check(budget.CheckRequest{
			YesSpendCU:      norm.YesSpendCU,
			GPUTier:         tier,
			MaxCU:           norm.MaxCU,
			AllowUnmeasured: true,
			Timeout:         candTimeout,
			TTL:             candTTL,
		})
		if bErr != nil {
			if firstBudgetErr == nil {
				firstBudgetErr = bErr
			}
			continue
		}
		candidates = append(candidates, TierCandidate{GPUTier: tier, HighMem: hm})
		cuByTier[tier] = bRes.EstimatedMaxCU
		timeoutByTier[tier] = bRes.Timeout
		if bestPlan == nil {
			bestPlan = plan
			bestTimeout = bRes.Timeout
			bestTTL = candTTL
			bestEstCU = bRes.EstimatedMaxCU
		}
	}

	if len(candidates) == 0 {
		if firstBudgetErr != nil {
			return nil, runBudgetOutcome{}, WithExitCode(ExitUsage, firstBudgetErr)
		}
		return nil, runBudgetOutcome{}, WithExitCode(ExitCodeOf(firstPlanErr), firstPlanErr)
	}
	return bestPlan, runBudgetOutcome{
		GPUTier:                   candidates[0].GPUTier,
		Candidates:                candidates,
		AllowA100StandardFallback: isA100StandardFeasible(norm.N, norm.Sequence, norm.Mode, norm.AllowUnmeasured, remoteFIBCVerify),
		Timeout:                   bestTimeout,
		EffectiveTTL:              bestTTL,
		TimeoutByTier:             timeoutByTier,
		EstimatedMaxCU:            bestEstCU,
		EstimatedCUByTier:         cuByTier,
	}, nil
}

func planOfflineForCandidateTier(norm RunRequest, tier string, remoteFIBCVerify bool) (*remoteprobe.OfflinePlan, bool, error) {
	hm := norm.HighMem && colabcli.SupportsHighMem(tier)
	plan, err := remoteprobe.PlanOffline(remoteprobe.OfflinePlanRequest{
		N:                norm.N,
		Sequence:         norm.Sequence,
		Provider:         ProviderColab,
		ProfileName:      profileForTier(tier),
		Mode:             norm.Mode,
		RemoteFIBCVerify: remoteFIBCVerify,
		AllowUnmeasured:  norm.AllowUnmeasured,
		HighMem:          hm,
	})
	if err == nil {
		return plan, hm, nil
	}
	if !hm && colabcli.SupportsHighMem(tier) {
		hmPlan, hmErr := remoteprobe.PlanOffline(remoteprobe.OfflinePlanRequest{
			N:                norm.N,
			Sequence:         norm.Sequence,
			Provider:         ProviderColab,
			ProfileName:      profileForTier(tier),
			Mode:             norm.Mode,
			RemoteFIBCVerify: remoteFIBCVerify,
			AllowUnmeasured:  norm.AllowUnmeasured,
			HighMem:          true,
		})
		if hmErr == nil {
			return hmPlan, true, nil
		}
	}
	return nil, hm, err
}

func normalizeRunDefaults(req RunRequest, sshMode bool) RunRequest {
	norm := req
	if norm.Mode == "" {
		norm.Mode = "gpu"
	}
	if norm.Precision <= 0 {
		norm.Precision = 7
	}
	if norm.ChallengePrimes <= 0 {
		norm.ChallengePrimes = 16
	}
	if norm.MerkleChunk == "" {
		norm.MerkleChunk = "16M"
	}
	if norm.CPUAlgo == "" {
		norm.CPUAlgo = "fast"
	}
	if norm.MaxPullBytes == 0 {
		norm.MaxPullBytes = DefaultMaxPullBytes
	}
	if sshMode && norm.Mode != "cpu" && (norm.Checkpoint || norm.Resume || strings.TrimSpace(norm.ResumeRunID) != "") && norm.CheckpointPolicy == "" {
		norm.CheckpointPolicy = "auto"
	}
	return norm
}

func resolveRunTierAndProfile(rawTier string, sshMode bool) (tier, profileName string, err error) {
	if sshMode && strings.TrimSpace(rawTier) == "" {
		return "none", "A100-80", nil
	}
	tier, err = budget.ValidateGPUTier(rawTier)
	if err != nil {
		return "", "", err
	}
	return tier, profileForTier(tier), nil
}

func checkRunBudget(norm RunRequest, offPlan *remoteprobe.OfflinePlan, sshMode, remoteFIBCVerify bool) (runBudgetOutcome, error) {
	timeout := derivePlanTimeout(norm.Timeout, offPlan, sshMode)
	effTTL, ttlErr := resolveEffectiveKeepSessionTTL(norm.KeepSession, timeout, norm.TTL, sshMode)
	if ttlErr != nil {
		return runBudgetOutcome{}, ttlErr
	}
	if sshMode {
		maxUSD := norm.MaxUSD
		if maxUSD == 0 {
			maxUSD = budget.DefaultMaxUSD
		}
		uRes, err := budget.CheckBudgetUSD(budget.CheckUSDRequest{
			YesSpendUSD:   norm.YesSpendUSD,
			HourlyRateUSD: norm.HourlyRateUSD,
			MaxUSD:        maxUSD,
			Timeout:       timeout,
			TTL:           effTTL,
		})
		if err != nil {
			return runBudgetOutcome{}, err
		}
		return runBudgetOutcome{
			GPUTier:         norm.GPUTier,
			Timeout:         timeout,
			EffectiveTTL:    effTTL,
			HourlyRateUSD:   uRes.HourlyRateUSD,
			EstimatedMaxUSD: uRes.EstimatedMaxUSD,
			SSHMode:         true,
		}, nil
	}

	if norm.FallbackTier && norm.BurnRateOverride != 0 {
		return runBudgetOutcome{}, fmt.Errorf("%w: --burn-rate cannot be combined with --fallback-tier", budget.ErrInvalidBurnRate)
	}
	bRes, err := budget.Check(budget.CheckRequest{
		YesSpendCU:       norm.YesSpendCU,
		GPUTier:          norm.GPUTier,
		MaxCU:            norm.MaxCU,
		BurnRateOverride: norm.BurnRateOverride,
		AllowUnmeasured:  norm.AllowUnmeasured,
		Timeout:          timeout,
		TTL:              effTTL,
	})
	if err != nil {
		return runBudgetOutcome{}, err
	}
	out := runBudgetOutcome{
		GPUTier: bRes.GPUTier,
		Candidates: []TierCandidate{{
			GPUTier: bRes.GPUTier,
			HighMem: norm.HighMem && colabcli.SupportsHighMem(bRes.GPUTier),
		}},
		Timeout:           bRes.Timeout,
		EffectiveTTL:      effTTL,
		TimeoutByTier:     map[string]time.Duration{bRes.GPUTier: bRes.Timeout},
		EstimatedMaxCU:    bRes.EstimatedMaxCU,
		EstimatedCUByTier: map[string]float64{bRes.GPUTier: bRes.EstimatedMaxCU},
		SSHMode:           false,
	}
	if norm.FallbackTier {
		appendValidatedFallbackCandidates(&out, norm, remoteFIBCVerify)
	}
	return out, nil
}

func appendValidatedFallbackCandidates(out *runBudgetOutcome, norm RunRequest, remoteFIBCVerify bool) {
	cheaper, err := budget.FallbackTiers(out.GPUTier)
	if err != nil {
		return
	}
	for _, ft := range cheaper {
		plan, hm, pErr := planOfflineForCandidateTier(norm, ft, remoteFIBCVerify)
		if pErr != nil {
			continue
		}
		candTimeout := derivePlanTimeout(norm.Timeout, plan, false)
		candTTL, ttlErr := resolveEffectiveKeepSessionTTL(norm.KeepSession, candTimeout, norm.TTL, false)
		if ttlErr != nil {
			continue
		}
		fRes, cErr := budget.Check(budget.CheckRequest{
			YesSpendCU:      norm.YesSpendCU,
			GPUTier:         ft,
			MaxCU:           norm.MaxCU,
			AllowUnmeasured: norm.AllowUnmeasured,
			Timeout:         candTimeout,
			TTL:             candTTL,
		})
		if cErr != nil {
			continue
		}
		out.Candidates = append(out.Candidates, TierCandidate{GPUTier: fRes.GPUTier, HighMem: hm})
		out.TimeoutByTier[fRes.GPUTier] = fRes.Timeout
		out.EstimatedCUByTier[fRes.GPUTier] = fRes.EstimatedMaxCU
	}
}

func (o *Orchestrator) executeRunInLease(
	ctx context.Context,
	lease *SessionLease,
	req RunRequest,
	linuxArts *bundle.LinuxArtifacts,
	hostArts *bundle.HostArtifacts,
	kp *ephemeralEd25519,
	localStage string,
	sshMode bool,
	workDir string,
	start time.Time,
	rep *report.RunReport,
) error {
	defer lease.Release()

	var err error
	linuxArts, err = o.ensureRunLinuxArtifacts(ctx, lease.SessionName, req, linuxArts, localStage, sshMode, workDir, rep)
	if err != nil {
		return err
	}
	if sshMode {
		o.emitProgress("bundle", 2, 6, start)
	}

	dp, vm, spillDir, ckptDir, err := o.prepareRemoteRunEnv(ctx, lease, req, linuxArts, sshMode, workDir)
	if err != nil {
		return err
	}
	o.emitProgress("remote_build", 3, 6, start)
	o.recordSSHRuntimeMeta(sshMode, vm, &rep.IOBackendMode, &rep.RemoteArch)

	remoteSeed := lease.RemoteShmDir + "/ed25519.seed"
	remoteCert := lease.RemoteShmDir + "/result.cert.json"
	remoteFIBC := ""
	if req.PullFIBCPath != "" {
		remoteFIBC = lease.RemoteTmpDir + "/result" + remoteBinExt(req.Sequence)
	}
	if err := o.writeRemoteSecret(ctx, lease.SessionName, remoteSeed, kp.Seed); err != nil {
		clear(kp.Seed)
		return err
	}
	clear(kp.Seed)

	if err := o.executeRemoteEngineForRun(ctx, lease, dp, vm, req, spillDir, ckptDir, remoteCert, remoteSeed, remoteFIBC); err != nil {
		o.handleSSHRemoteFailure(ctx, lease, sshMode, req.Checkpoint || req.Resume || req.CheckpointPolicy != "", workDir)
		return err
	}
	if req.Mode == "gpu" {
		o.emitProgress("remote_gpu", 4, 6, start)
	} else {
		o.emitProgress("remote_cpu", 4, 6, start)
	}

	localCert := filepath.Join(localStage, "result.cert.json")
	stagedFIBC := ""
	if remoteFIBC != "" {
		stagedFIBC = filepath.Join(localStage, "pulled"+remoteBinExt(req.Sequence))
	}
	if err := o.downloadAndPurgeRun(ctx, lease, remoteCert, localCert, remoteFIBC, stagedFIBC, req); err != nil {
		return err
	}
	rep.Transport = dp.Transport
	if err := o.finalizeLocalRunVerification(ctx, hostArts.FibtitanPath, localCert, stagedFIBC, kp.PubPath, req, rep); err != nil {
		return err
	}
	o.emitProgress("verify", 5, 6, start)
	return nil
}

func (o *Orchestrator) ensureRunLinuxArtifacts(
	ctx context.Context,
	session string,
	req RunRequest,
	linuxArts *bundle.LinuxArtifacts,
	localStage string,
	sshMode bool,
	workDir string,
	rep *report.RunReport,
) (*bundle.LinuxArtifacts, error) {
	if !sshMode || linuxArts != nil {
		return linuxArts, nil
	}
	arch, goArch, err := o.probeRemoteArchAndGoArch(ctx, session, workDir)
	if err != nil {
		return nil, err
	}
	rep.RemoteArch = arch
	arts, bErr := o.BuildLinuxFn(ctx, o.RepoPaths, bundle.BuildLinuxOptions{
		StagingDir:   filepath.Join(localStage, "linux"),
		TargetArch:   goArch,
		BuildCPU:     req.Mode == "cpu",
		BuildGPU:     req.Mode == "gpu",
		BuildEngines: req.Mode == "gpu" && req.N > remoteprobe.R1AutoMaxIndex,
	})
	if bErr != nil {
		return nil, WithExitCode(exitCodeForOp(bErr, ExitRuntimeIO), bErr)
	}
	return arts, nil
}

func (o *Orchestrator) recordSSHRuntimeMeta(sshMode bool, vm *remoteprobe.VMInfo, ioBackendOut, archOut *string) {
	if !sshMode {
		return
	}
	*ioBackendOut = o.logIOBackend(vm)
	if *archOut == "" && vm != nil && vm.Extra != nil {
		*archOut = vm.Extra.Arch
	}
}

func (o *Orchestrator) handleSSHRemoteFailure(ctx context.Context, lease *SessionLease, sshMode, hasCheckpoint bool, workDir string) {
	if sshMode && hasCheckpoint {
		lease.PreserveCheckpoints = true
	}
	o.shredRemoteDir(ctx, lease.SessionName, lease.RemoteShmDir, workDir)
}

func (o *Orchestrator) prepareRemoteRunEnv(
	ctx context.Context,
	lease *SessionLease,
	req RunRequest,
	linuxArts *bundle.LinuxArtifacts,
	sshMode bool,
	workDir string,
) (dp *deployedPaths, vm *remoteprobe.VMInfo, spillDir, ckptDir string, err error) {
	needNative := req.Mode == "gpu" && req.N > remoteprobe.R1AutoMaxIndex
	dp, err = o.deployRemoteBinaries(ctx, lease.SessionName, linuxArts, sshMode, workDir)
	if err != nil {
		return nil, nil, "", "", err
	}

	if req.Resume {
		ckptDir, err = o.resolveRemoteResumeCkptDir(ctx, lease, dp, req.N, req.ResumeRunID, sshMode, workDir)
		if err != nil {
			return nil, nil, "", "", err
		}
	} else if req.Checkpoint || req.CheckpointPolicy != "" {
		ckptDir = lease.RemoteTmpDir + "/ckpt"
	}
	spillDir = lease.RemoteTmpDir + "/spill"
	dp.SpillDir = spillDir

	vm, err = o.probeVMInfo(ctx, lease.SessionName, dp.FibtitanPath, spillDir, workDir, req.N, req.Sequence, req.CheckpointPolicy, &dp.Transport)
	if err != nil {
		return nil, nil, "", "", err
	}
	if vErr := o.validateAndBuildRemoteEngine(ctx, lease, dp, vm, req.N, req.Sequence, req.Mode, linuxArts.EnginesTarGzPath, needNative, req.FallbackCPU, false, sshMode); vErr != nil {
		return nil, nil, "", "", vErr
	}
	dirs := []string{spillDir}
	if ckptDir != "" && !req.Resume {
		dirs = append(dirs, ckptDir)
	}
	if mErr := o.mkdirRemote(ctx, lease.SessionName, dirs, "remote spill dir", dp); mErr != nil {
		return nil, nil, "", "", mErr
	}
	return dp, vm, spillDir, ckptDir, nil
}

func resolvePreferCUDA(mode, gpuTier string, vm *remoteprobe.VMInfo, sshMode bool) bool {
	if mode == "cpu" {
		return false
	}
	if sshMode {
		return vm != nil && vm.Extra != nil && vm.Extra.GPUName != "" && vm.Extra.NVCCVersion != ""
	}
	return gpuTier != "none"
}

func (o *Orchestrator) executeRemoteEngineForRun(
	ctx context.Context,
	lease *SessionLease,
	dp *deployedPaths,
	vm *remoteprobe.VMInfo,
	req RunRequest,
	spillDir, ckptDir, remoteCert, remoteSeed, remoteFIBC string,
) error {
	if req.Mode == "gpu" {
		return o.invokeRemoteFibtitan(ctx, lease, dp, req, spillDir, ckptDir, remoteCert, remoteSeed, remoteFIBC)
	}
	return o.invokeRemoteFibcalc(ctx, lease, dp, vm, req, remoteCert, remoteSeed, remoteFIBC)
}

func (o *Orchestrator) downloadAndPurgeRun(
	ctx context.Context,
	lease *SessionLease,
	remoteCert, localCert, remoteFIBC, stagedFIBC string,
	req RunRequest,
) error {
	if err := o.Client.Download(ctx, lease.SessionName, remoteCert, localCert, remoteprobe.DefaultMaxCertBytes); err != nil {
		return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("download remote certificate: %w", err))
	}
	if remoteFIBC != "" && stagedFIBC != "" {
		if err := o.Client.Download(ctx, lease.SessionName, remoteFIBC, stagedFIBC, clampUint64ToInt64(req.MaxPullBytes)); err != nil {
			return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("download remote binary artifact: %w", err))
		}
	}
	resp, pErr := o.Client.RunExec(ctx, lease.SessionName, buildAgentSpecWithDeadline(ctx, colabcli.AgentSpec{
		Op:        "purge",
		WorkDir:   lease.RemoteWorkDir,
		ShredDirs: []string{lease.RemoteShmDir},
		Dirs:      []string{lease.RemoteTmpDir},
	}))
	if pErr == nil && resp != nil && resp.RC == 0 && resp.Residual == 0 {
		lease.Purged = true
	}
	return nil
}

func (o *Orchestrator) invokeRemoteFibtitan(
	ctx context.Context,
	lease *SessionLease,
	dp *deployedPaths,
	req RunRequest,
	spillDir, ckptDir, remoteCert, remoteSeed, remoteFIBC string,
) error {
	engine := "auto"
	if req.N > remoteprobe.R1AutoMaxIndex && dp.EngineBuilt != "" {
		engine = dp.EngineBuilt
	}
	remTimeout := remainingTimeout(ctx, req.Timeout)
	args := []string{
		dp.FibtitanPath, "calc", strconv.FormatUint(req.N, 10),
		"--engine", engine,
		"-p", strconv.Itoa(req.Precision),
		"--challenge-primes", strconv.Itoa(req.ChallengePrimes),
		"--merkle-chunk", req.MerkleChunk,
		"--worker-dir", dp.WorkerDir,
		"--spill-dir", spillDir,
		"--cert-out", remoteCert,
		"--sign-key", remoteSeed,
		"--timeout", remTimeout.String(),
		"--json",
	}
	if req.Sequence != "" && req.Sequence != remoteprobe.SequenceFib {
		args = append(args, "--sequence", req.Sequence)
	}
	if remoteFIBC != "" {
		args = append(args, "--format", "bin", "-o", remoteFIBC)
	} else {
		args = append(args, "--format", "sci")
	}
	if ckptDir != "" {
		args = append(args, "--checkpoint-dir", ckptDir)
	}
	if req.CheckpointPolicy != "" {
		args = append(args, "--checkpoint-policy", req.CheckpointPolicy)
	}
	if req.Resume && ckptDir != "" {
		args = append(args, "--resume", ckptDir)
	}

	res, tr, err := o.execRemote(ctx, lease.SessionName, args, dp.Transport)
	dp.Transport = tr
	if err != nil {
		return WithExitCode(ExitCodeOf(err), err)
	}
	if res.ExitCode != 0 {
		return remoteCommandError("fibtitan", res.ExitCode, res.Stderr)
	}
	return nil
}

func (o *Orchestrator) invokeRemoteFibcalc(
	ctx context.Context,
	lease *SessionLease,
	dp *deployedPaths,
	vm *remoteprobe.VMInfo,
	req RunRequest,
	remoteCert, remoteSeed, remoteFIBC string,
) error {
	remTimeout := remainingTimeout(ctx, req.Timeout)
	args := []string{
		dp.FibcalcPath,
		"-n", strconv.FormatUint(req.N, 10),
		"-algo", req.CPUAlgo,
		"-precision", strconv.Itoa(req.Precision),
		"-challenge-primes", strconv.Itoa(req.ChallengePrimes),
		"-merkle-chunk", req.MerkleChunk,
		"-cert-out", remoteCert,
		"-sign-key", remoteSeed,
		"-timeout", remTimeout.String(),
		"-q", "-machine",
	}
	if o.progressEnabled() {
		args = append(args, "-progress-stderr")
	}
	if req.Sequence != "" && req.Sequence != remoteprobe.SequenceFib {
		args = append(args, "-sequence", req.Sequence)
	}
	if remoteFIBC != "" {
		args = append(args, "-format", "bin", "-o", remoteFIBC)
	} else {
		args = append(args, "-format", "sci")
	}
	if ramAvail := liveRAMForFibcalc(vm); ramAvail > 0 {
		if memFlag := remoteprobe.FormatCPUMemoryLimit(ramAvail); memFlag != "" {
			args = append(args, "-memory-limit", memFlag)
		}
	}

	res, tr, err := o.execRemote(ctx, lease.SessionName, args, dp.Transport)
	dp.Transport = tr
	if err != nil {
		return WithExitCode(ExitCodeOf(err), err)
	}
	if res.ExitCode != 0 {
		return remoteCommandError("fibcalc", res.ExitCode, res.Stderr)
	}
	return nil
}

func (o *Orchestrator) finalizeLocalRunVerification(
	ctx context.Context,
	localFibtitan, localCert, stagedFIBC, localPub string,
	req RunRequest,
	rep *report.RunReport,
) error {
	certBytes, err := readBoundedFile(localCert, remoteprobe.DefaultMaxCertBytes)
	if err != nil {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("read downloaded certificate: %w", err))
	}
	cert, err := report.ParseNativeTitanCertificate(certBytes)
	if err != nil {
		return WithExitCode(ExitVerifyFail, err)
	}
	if idErr := verifyCertIdentity(cert, req.N, req.Sequence); idErr != nil {
		return idErr
	}

	ver, err := o.verifyLocalCert(ctx, localFibtitan, localCert, localPub)
	if err != nil {
		return err
	}

	summary := certToSummary(cert, ver.Status, ver.Ed25519Verified)
	if req.Mode == "gpu" {
		rep.GPU = summary
	} else {
		rep.CPU = summary
	}
	applyCertFieldsToRunReport(rep, cert, ver.Ed25519Verified, ver.Status)
	rep.ProofStatus = report.ProofRemoteCertConsistent

	if req.PullFIBCPath != "" && stagedFIBC != "" {
		expRoot := expectedPulledMerkleRoot(req.Sequence, cert)
		fVer, fErr := o.verifyLocalFIBC(ctx, localFibtitan, stagedFIBC, req.ChallengePrimes, req.MerkleChunk, expRoot)
		if fErr != nil {
			return fErr
		}
		if hErr := verifyPulledArtifactHashes(req.Sequence, fVer, cert); hErr != nil {
			return hErr
		}
		if pErr := publishStagedFileAtomic(stagedFIBC, req.PullFIBCPath, clampUint64ToInt64(req.MaxPullBytes)); pErr != nil {
			return pErr
		}
		rep.PulledFIBCPath = req.PullFIBCPath
		rep.LocalVerifyStatus = fVer.Status
		rep.ProofStatus = report.ProofLocalFIBCVerified
	}

	if req.CertOutPath != "" {
		if wErr := report.WriteBytesAtomic(req.CertOutPath, certBytes, 0o600); wErr != nil {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("write --cert-out: %w", wErr))
		}
		rep.CertPath = req.CertOutPath
	}
	return nil
}

func profileForTier(tier string) string {
	switch tier {
	case "none":
		return "CPU"
	case "A100":
		return "A100-80"
	case "H100", budget.TierBest:
		return "H100-80"
	case "G4":
		return "G4-96"
	default:
		return tier
	}
}

func liveRAMForFibcalc(vm *remoteprobe.VMInfo) uint64 {
	if vm == nil {
		return 0
	}
	if vm.Doctor != nil && vm.Doctor.RAMAvailBytes > 0 {
		return vm.Doctor.RAMAvailBytes
	}
	if vm.Extra != nil && vm.Extra.RAMAvailBytes > 0 {
		return vm.Extra.RAMAvailBytes
	}
	return 0
}

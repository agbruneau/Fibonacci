package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"path"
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

const (
	campaignSchemaVersion        = "fibtitan-campaign-v1"
	defaultCampaignStepDur       = 2 * time.Hour
	defaultCampaignMerkleChunk   = "16M"
	maxCampaignReportPullByte    = 1 << 20 // 1 MiB bounded pull for campaign_report.json
	maxCampaignCertPullBytes     = 4096    // 4 KiB strict TitanCert v1.1/v1.2-lucas bound (EF-P5-04)
	maxCampaignPairCertPullBytes = 6144    // 6 KiB strict TitanCert v1.2 pair bound (J6)
	campaignTBWWriteMultiplier   = 1.5
	bytesPerGiBFloat             = float64(uint64(1) << 30)
)

// CampaignRequest configures `fibcolab campaign` (EF-P5-04, SEC-P5-01, ISS-02).
type CampaignRequest struct {
	Provider         string
	Sequence         string // "fib" (default), "lucas", or "pair"
	Profile          string // "A" or "B" (default "B")
	Steps            string // optional comma-separated override (e.g. "3210B,4T,4390B")
	DryRun           bool
	MaxTBWGiB        uint64
	MinNVMeGBs       float64
	MerkleChunk      string
	OutDir           string
	ReportOutPath    string
	RemoteWorkDir    string
	CheckpointPolicy string
	Resume           bool
	FallbackCPU      bool
	YesSpendUSD      bool
	HourlyRateUSD    float64
	MaxUSD           float64
	StepTimeout      time.Duration
	CampaignTimeout  time.Duration
	TTL              time.Duration
	SessionName      string
	KeepSession      bool
	LeafLimbs        uint64
}

type rawRemoteCampaignReport struct {
	SchemaVersion   string                       `json:"schema_version"`
	Sequence        string                       `json:"sequence,omitempty"`
	Profile         string                       `json:"profile"`
	DryRun          bool                         `json:"dry_run"`
	ProjectedTBWGiB float64                      `json:"projected_tbw_gib"`
	MeasuredTBWGiB  float64                      `json:"measured_tbw_gib"`
	Steps           []report.CampaignStepSummary `json:"steps"`
	OverallStatus   string                       `json:"overall_status"`
	StopReason      string                       `json:"stop_reason,omitempty"`
}

type normalizedCampaign struct {
	req          CampaignRequest
	stepIndices  []uint64
	stepTimeouts []time.Duration
	campTimeout  time.Duration
	clampedCap   bool
}

// Campaign orchestrates `fibtitan campaign` over the generic SSH transport
// (--provider ssh, --timeout <= 12h per step, --campaign-timeout <= 24h) with
// FinOps USD/h pre-flight, bounded TitanCert v1.1/v1.2 pull (<= 4/6 KiB, 0 .fibc WAN),
// local Ed25519 + (N, Sequence) re-verification, atomic publish-after-verify,
// and D-08 remote purge (EF-P5-04).
func (o *Orchestrator) Campaign(ctx context.Context, req CampaignRequest) (*report.CampaignReport, error) {
	start := time.Now()
	nc, err := normalizeCampaignRequest(req, o.isSSH(req.Provider))
	if err != nil {
		return nil, err
	}
	norm := nc.req
	if nc.clampedCap {
		o.logf("warn: sum of campaign step timeouts (%d * %s) exceeds 24h cap; clamping campaign timeout to %s\n",
			len(nc.stepTimeouts), norm.StepTimeout, budget.MaxSSHCampaignTimeout)
	}

	if norm.DryRun {
		return o.runCampaignDryRun(norm, nc.stepIndices, nc.stepTimeouts, nc.campTimeout, start)
	}

	effTTL, ttlErr := resolveEffectiveKeepSessionTTL(norm.KeepSession, norm.StepTimeout, norm.TTL, true)
	if ttlErr != nil {
		return nil, WithExitCode(ExitUsage, ttlErr)
	}
	uRes, err := budget.CheckBudgetUSD(budget.CheckUSDRequest{
		YesSpendUSD:     norm.YesSpendUSD,
		HourlyRateUSD:   norm.HourlyRateUSD,
		MaxUSD:          norm.MaxUSD,
		TTL:             effTTL,
		StepTimeouts:    nc.stepTimeouts,
		CampaignTimeout: nc.campTimeout,
	})
	if err != nil {
		return nil, WithExitCode(ExitUsage, err)
	}

	localStage, err := os.MkdirTemp("", "fibcolab-campaign-*")
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create local staging dir: %w", err))
	}
	defer func() { _ = os.RemoveAll(localStage) }()

	hostArts, err := o.BuildHostFn(ctx, o.RepoPaths, bundle.BuildHostOptions{
		StagingDir:    filepath.Join(localStage, "host"),
		BuildCPU:      false,
		BuildGPU:      true,
		ReusePrebuilt: true,
	})
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
	}

	kp, err := generateEphemeralKeypair(localStage)
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, err)
	}
	defer clear(kp.Seed)

	runCtx, cancel := context.WithTimeout(ctx, uRes.EffectiveTimeout)
	defer cancel()

	workDir := o.remoteWorkDir(norm.RemoteWorkDir)
	lease, err := o.acquireLease(runCtx, AcquireLeaseOptions{
		Provider:      ProviderSSH,
		RemoteWorkDir: workDir,
		SessionName:   norm.SessionName,
		GPUTier:       "none",
		KeepSession:   norm.KeepSession,
		ReuseExisting: norm.SessionName != "",
		TTL:           effTTL,
	})
	if err != nil {
		return nil, err
	}
	o.emitProgress("provision", 1, 6, start)
	lease.OnTeardown = func() {
		o.emitProgress("teardown", 6, 6, start)
	}

	rep := &report.CampaignReport{
		ReportSchemaVersion: report.SchemaVersion,
		SchemaVersion:       campaignSchemaVersion,
		Provider:            ProviderSSH,
		Profile:             norm.Profile,
		DryRun:              false,
		Session:             lease.SessionName,
		Endpoint:            lease.Endpoint,
		Transport:           "ssh",
		HourlyRateUSD:       uRes.HourlyRateUSD,
		EstimatedMaxUSD:     uRes.EstimatedMaxUSD,
		TeardownNotice:      report.DefaultSSHTeardownNotice,
	}
	if norm.Sequence != remoteprobe.SequenceFib {
		rep.Sequence = norm.Sequence
	}

	execErr := o.executeCampaignInLease(runCtx, lease, norm, nc.stepIndices, hostArts, kp, localStage, workDir, start, rep)
	return finalizeCampaignOutput(rep, lease, start, norm, execErr)
}

func finalizeCampaignOutput(rep *report.CampaignReport, lease *SessionLease, start time.Time, norm CampaignRequest, execErr error) (*report.CampaignReport, error) {
	rep.SessionStopped = lease.Stopped
	rep.RemotePurged = lease.Purged
	rep.ElapsedMS = uint64(max(int64(0), time.Since(start).Milliseconds()))
	if execErr != nil {
		rep.OK = false
		if rep.OverallStatus == "" {
			rep.OverallStatus = "FAIL"
		}
		rep.Reason = execErr.Error()
		return rep, execErr
	}
	rep.OK = true
	if err := persistCampaignReport(norm, rep); err != nil {
		return rep, WithExitCode(ExitRuntimeIO, err)
	}
	return rep, nil
}

func normalizeCampaignRequest(req CampaignRequest, sshMode bool) (normalizedCampaign, error) {
	if !sshMode {
		return normalizedCampaign{}, WithExitCode(ExitUsage, errors.New("campaign requires --provider ssh (Colab 50m proxy cap cannot host multi-step OOC campaigns)"))
	}
	if req.Resume {
		return normalizedCampaign{}, WithExitCode(ExitUsage, errors.New("campaign does not support --resume (fibtitan campaign manages per-step checkpoints independently)"))
	}
	norm := req
	norm.Provider = ProviderSSH
	seq, seqErr := remoteprobe.NormalizeSequence(req.Sequence)
	if seqErr != nil {
		return normalizedCampaign{}, WithExitCode(ExitUsage, seqErr)
	}
	norm.Sequence = seq
	norm.Profile = strings.ToUpper(strings.TrimSpace(norm.Profile))
	if norm.Profile == "" {
		norm.Profile = "B"
	}
	if norm.Profile != "A" && norm.Profile != "B" {
		return normalizedCampaign{}, WithExitCode(ExitUsage, fmt.Errorf("invalid --profile %q (allowed: A, B)", req.Profile))
	}
	if strings.TrimSpace(norm.MerkleChunk) == "" {
		norm.MerkleChunk = defaultCampaignMerkleChunk
	}
	if norm.MaxUSD == 0 {
		norm.MaxUSD = budget.DefaultMaxUSD
	}
	stepIndices, err := resolveCampaignSteps(norm.Profile, norm.Steps)
	if err != nil {
		return normalizedCampaign{}, WithExitCode(ExitUsage, err)
	}
	stepTimeouts, campTimeout, clampedCap, err := resolveCampaignTimeouts(&norm, len(stepIndices))
	if err != nil {
		return normalizedCampaign{}, err
	}
	return normalizedCampaign{
		req:          norm,
		stepIndices:  stepIndices,
		stepTimeouts: stepTimeouts,
		campTimeout:  campTimeout,
		clampedCap:   clampedCap,
	}, nil
}

func resolveCampaignTimeouts(norm *CampaignRequest, stepCount int) (stepTimeouts []time.Duration, campTimeout time.Duration, clampedCap bool, err error) {
	if norm.StepTimeout == 0 {
		norm.StepTimeout = defaultCampaignStepDur
	}
	if vErr := budget.ValidateSSHTimeout(norm.StepTimeout); vErr != nil {
		return nil, 0, false, WithExitCode(ExitUsage, vErr)
	}
	stepTimeouts = make([]time.Duration, stepCount)
	for i := range stepTimeouts {
		stepTimeouts[i] = norm.StepTimeout
	}
	campTimeout = norm.CampaignTimeout
	if campTimeout == 0 {
		totalSteps := time.Duration(stepCount) * norm.StepTimeout
		if totalSteps > budget.MaxSSHCampaignTimeout {
			campTimeout = budget.MaxSSHCampaignTimeout
			clampedCap = true
		} else {
			campTimeout = totalSteps
		}
	}
	if vErr := budget.ValidateSSHCampaignTimeout(campTimeout); vErr != nil {
		return nil, 0, false, WithExitCode(ExitUsage, vErr)
	}
	return stepTimeouts, campTimeout, clampedCap, nil
}

func resolveCampaignSteps(profile, rawSteps string) ([]uint64, error) {
	if strings.TrimSpace(rawSteps) == "" {
		if profile == "A" {
			return []uint64{
				250_000_000_000,
				500_000_000_000,
				1_000_000_000_000,
				1_500_000_000_000,
				2_000_000_000_000,
				2_420_000_000_000,
			}, nil
		}
		return []uint64{
			3_210_000_000_000,
			4_000_000_000_000,
			4_390_000_000_000,
		}, nil
	}
	parts := strings.Split(rawSteps, ",")
	out := make([]uint64, 0, len(parts))
	for _, p := range parts {
		tok := strings.TrimSpace(p)
		if tok == "" {
			continue
		}
		n, err := parseCampaignIndex(tok)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, errors.New("campaign --steps must contain at least one index")
	}
	return out, nil
}

func parseCampaignIndex(raw string) (uint64, error) {
	if raw == "0" {
		return 0, nil
	}
	mult := uint64(1)
	digits := raw
	switch raw[len(raw)-1] {
	case 'k', 'K':
		mult, digits = 1_000, raw[:len(raw)-1]
	case 'm', 'M':
		mult, digits = 1_000_000, raw[:len(raw)-1]
	case 'b', 'B', 'g', 'G':
		mult, digits = 1_000_000_000, raw[:len(raw)-1]
	case 't', 'T':
		mult, digits = 1_000_000_000_000, raw[:len(raw)-1]
	}
	digits = strings.ReplaceAll(digits, "_", "")
	val, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid campaign step %q", remoteprobe.ErrInvalidIndex, raw)
	}
	hi, lo := bits.Mul64(val, mult)
	if hi != 0 || lo > remoteprobe.MaxSupportedIndex {
		return 0, fmt.Errorf("%w: step %q exceeds max", remoteprobe.ErrInvalidIndex, raw)
	}
	return lo, nil
}

func estimateDryRunStepTBWGiB(peakDiskBytes uint64) float64 {
	if peakDiskBytes == 0 {
		return 0
	}
	return (float64(peakDiskBytes) * campaignTBWWriteMultiplier) / bytesPerGiBFloat
}

func (o *Orchestrator) runCampaignDryRun(
	norm CampaignRequest,
	stepIndices []uint64,
	stepTimeouts []time.Duration,
	campTimeout time.Duration,
	start time.Time,
) (*report.CampaignReport, error) {
	effective := min(time.Duration(len(stepTimeouts))*norm.StepTimeout, campTimeout)
	var estUSD float64
	if norm.HourlyRateUSD > 0 {
		estUSD = norm.HourlyRateUSD * (effective + budget.DefaultProvisionOverhead).Hours()
	}

	steps := make([]report.CampaignStepSummary, 0, len(stepIndices))
	allFeasible := true
	overallStatus := "PASS"
	firstReason := ""
	var projectedTBW float64
	for _, n := range stepIndices {
		offPlan, pErr := remoteprobe.PlanOffline(remoteprobe.OfflinePlanRequest{
			N:           n,
			Sequence:    norm.Sequence,
			Provider:    ProviderSSH,
			ProfileName: "A100-80",
			Mode:        "gpu",
		})
		st := report.CampaignStepSummary{
			N:      n,
			Status: "DRY_RUN",
		}
		if offPlan != nil {
			st.Regime = offPlan.Regime
			st.Bitlen = offPlan.Bitlen
			st.PeakRAMBytes = offPlan.PeakRAMBytes
			st.PeakDiskBytes = offPlan.PeakDiskBytes
			st.EstimatedTBWGiB = estimateDryRunStepTBWGiB(offPlan.PeakDiskBytes)
			projectedTBW += st.EstimatedTBWGiB
			st.Feasible = offPlan.Feasible
			st.Reason = offPlan.Reason
		}
		if pErr != nil {
			allFeasible = false
			overallStatus = "FAIL"
			st.Status = "INFEASIBLE"
			if firstReason == "" {
				firstReason = pErr.Error()
			}
		}
		steps = append(steps, st)
	}
	if allFeasible && norm.MaxTBWGiB > 0 && projectedTBW > float64(norm.MaxTBWGiB) {
		allFeasible = false
		overallStatus = "ABORT_TBW"
		firstReason = fmt.Sprintf("projected campaign TBW %.2f GiB exceeds --max-tbw-gib %d", projectedTBW, norm.MaxTBWGiB)
	}

	rep := &report.CampaignReport{
		ReportSchemaVersion: report.SchemaVersion,
		SchemaVersion:       campaignSchemaVersion,
		Provider:            ProviderSSH,
		Profile:             norm.Profile,
		DryRun:              true,
		Transport:           "offline",
		HourlyRateUSD:       norm.HourlyRateUSD,
		EstimatedMaxUSD:     estUSD,
		ProjectedTBWGiB:     projectedTBW,
		Steps:               steps,
		OverallStatus:       overallStatus,
		ElapsedMS:           uint64(max(int64(0), time.Since(start).Milliseconds())),
		TeardownNotice:      report.DefaultSSHTeardownNotice,
		OK:                  allFeasible,
		Reason:              firstReason,
	}
	if norm.Sequence != remoteprobe.SequenceFib {
		rep.Sequence = norm.Sequence
	}
	if !allFeasible {
		return rep, WithExitCode(ExitRuntimeIO, errors.New(firstReason))
	}
	if err := persistCampaignReport(norm, rep); err != nil {
		return rep, WithExitCode(ExitRuntimeIO, err)
	}
	return rep, nil
}

func (o *Orchestrator) executeCampaignInLease(
	ctx context.Context,
	lease *SessionLease,
	req CampaignRequest,
	stepIndices []uint64,
	hostArts *bundle.HostArtifacts,
	kp *ephemeralEd25519,
	localStage string,
	workDir string,
	start time.Time,
	rep *report.CampaignReport,
) error {
	defer lease.Release()

	arch, goArch, err := o.probeRemoteArchAndGoArch(ctx, lease.SessionName, workDir)
	if err != nil {
		return err
	}
	rep.RemoteArch = arch

	needNative := campaignNeedsNative(stepIndices, req.LeafLimbs)
	linuxArts, err := o.BuildLinuxFn(ctx, o.RepoPaths, bundle.BuildLinuxOptions{
		StagingDir:   filepath.Join(localStage, "linux"),
		TargetArch:   goArch,
		BuildCPU:     false,
		BuildGPU:     true,
		BuildEngines: needNative,
	})
	if err != nil {
		return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
	}
	o.emitProgress("bundle", 2, 6, start)

	spillDir := lease.RemoteTmpDir + "/spill"
	ckptDir := lease.RemoteTmpDir + "/ckpt"
	outDir := lease.RemoteTmpDir + "/out"
	dp, vm, err := o.prepareRemoteCampaignEnv(ctx, lease, req, stepIndices, linuxArts, spillDir, ckptDir, outDir, workDir, needNative)
	if err != nil {
		return err
	}
	o.emitProgress("remote_build", 3, 6, start)
	rep.IOBackendMode = o.logIOBackend(vm)

	remoteSeed := lease.RemoteShmDir + "/ed25519.seed"
	if err := o.writeRemoteSecret(ctx, lease.SessionName, remoteSeed, kp.Seed); err != nil {
		clear(kp.Seed)
		return err
	}
	clear(kp.Seed)

	args := buildRemoteCampaignArgs(ctx, dp, req, spillDir, ckptDir, outDir, remoteSeed)
	res, tr, execErr := o.execRemote(ctx, lease.SessionName, args, dp.Transport)
	dp.Transport = tr
	rep.Transport = dp.Transport
	if execErr != nil || res.ExitCode != 0 {
		lease.PreserveCheckpoints = true
		collectCtx, collectCancel := context.WithTimeout(context.Background(), partialCollectTimeout)
		_ = o.collectAndVerifyCampaignArtifacts(collectCtx, lease, req, outDir, stdoutOrEmpty(res), hostArts.FibtitanPath, kp.PubPath, localStage, rep)
		collectCancel()
		o.shredRemoteDir(ctx, lease.SessionName, lease.RemoteShmDir, workDir)
		if execErr != nil {
			return WithExitCode(ExitCodeOf(execErr), execErr)
		}
		return remoteCommandError("fibtitan", res.ExitCode, res.Stderr)
	}
	o.emitProgress("remote_gpu", 4, 6, start)

	if err := o.collectAndVerifyCampaignArtifacts(ctx, lease, req, outDir, res.Stdout, hostArts.FibtitanPath, kp.PubPath, localStage, rep); err != nil {
		o.shredRemoteDir(ctx, lease.SessionName, lease.RemoteShmDir, workDir)
		return err
	}
	o.emitProgress("verify", 5, 6, start)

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

func campaignNeedsNative(steps []uint64, leafLimbs uint64) bool {
	if leafLimbs > 0 {
		return true
	}
	for _, n := range steps {
		if n > remoteprobe.R1AutoMaxIndex {
			return true
		}
	}
	return false
}

func maxStepIndex(steps []uint64) uint64 {
	var maxN uint64
	for _, n := range steps {
		if n > maxN {
			maxN = n
		}
	}
	return maxN
}

func (o *Orchestrator) prepareRemoteCampaignEnv(
	ctx context.Context,
	lease *SessionLease,
	req CampaignRequest,
	stepIndices []uint64,
	linuxArts *bundle.LinuxArtifacts,
	spillDir, ckptDir, outDir, workDir string,
	needNative bool,
) (*deployedPaths, *remoteprobe.VMInfo, error) {
	dp, err := o.deployRemoteBinaries(ctx, lease.SessionName, linuxArts, true, workDir)
	if err != nil {
		return nil, nil, err
	}
	dp.SpillDir = spillDir

	targetN := maxStepIndex(stepIndices)
	vm, err := o.probeVMInfo(ctx, lease.SessionName, dp.FibtitanPath, spillDir, workDir, targetN, req.Sequence, req.CheckpointPolicy, &dp.Transport)
	if err != nil {
		return nil, nil, err
	}
	if vErr := o.validateAndBuildRemoteEngine(ctx, lease, dp, vm, targetN, req.Sequence, "gpu", linuxArts.EnginesTarGzPath, needNative, req.FallbackCPU, false, true); vErr != nil {
		return nil, nil, vErr
	}
	if mErr := o.mkdirRemote(ctx, lease.SessionName, []string{spillDir, ckptDir, outDir}, "remote campaign dirs", dp); mErr != nil {
		return nil, nil, mErr
	}
	return dp, vm, nil
}

func buildRemoteCampaignArgs(ctx context.Context, dp *deployedPaths, req CampaignRequest, spillDir, ckptDir, outDir, remoteSeed string) []string {
	engine := "auto"
	if dp.EngineBuilt != "" {
		engine = dp.EngineBuilt
	}
	merkleChunk := strings.TrimSpace(req.MerkleChunk)
	if merkleChunk == "" {
		merkleChunk = defaultCampaignMerkleChunk
	}
	stepTimeout := remainingTimeout(ctx, req.StepTimeout)
	args := []string{
		dp.FibtitanPath, "campaign",
		"--profile", req.Profile,
		"--engine", engine,
		"--merkle-chunk", merkleChunk,
		"--spill-dir", spillDir,
		"--checkpoint-dir", ckptDir,
		"--out-dir", outDir,
		"--sign-key", remoteSeed,
		"--worker-dir", dp.WorkerDir,
		"--timeout", stepTimeout.String(),
		"--json",
	}
	if req.Sequence != "" && req.Sequence != remoteprobe.SequenceFib {
		args = append(args, "--sequence", req.Sequence)
	}
	if strings.TrimSpace(req.Steps) != "" {
		args = append(args, "--steps", req.Steps)
	}
	if req.MaxTBWGiB > 0 {
		args = append(args, "--max-tbw-gib", strconv.FormatUint(req.MaxTBWGiB, 10))
	}
	if req.MinNVMeGBs > 0 {
		args = append(args, "--min-nvme-gbs", strconv.FormatFloat(req.MinNVMeGBs, 'f', 2, 64))
	}
	if req.CheckpointPolicy != "" {
		args = append(args, "--checkpoint-policy", req.CheckpointPolicy)
	}
	if req.LeafLimbs > 0 {
		args = append(args, "--leaf-limbs", strconv.FormatUint(req.LeafLimbs, 10))
	}
	return args
}

func (o *Orchestrator) collectAndVerifyCampaignArtifacts(
	ctx context.Context,
	lease *SessionLease,
	req CampaignRequest,
	remoteOutDir string,
	stdout string,
	localFibtitan, localPub, localStage string,
	rep *report.CampaignReport,
) error {
	rawPayload, err := o.fetchCampaignReportPayload(ctx, lease.SessionName, remoteOutDir, stdout, localStage)
	if err != nil {
		return err
	}
	var parsed rawRemoteCampaignReport
	if err := json.Unmarshal(rawPayload, &parsed); err != nil {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("parse remote fibtitan-campaign-v1 JSON: %w", err))
	}
	rep.SchemaVersion = parsed.SchemaVersion
	if rep.SchemaVersion == "" {
		rep.SchemaVersion = campaignSchemaVersion
	}
	if rep.Sequence == "" && parsed.Sequence != "" {
		rep.Sequence = parsed.Sequence
	}
	rep.ProjectedTBWGiB = parsed.ProjectedTBWGiB
	rep.MeasuredTBWGiB = parsed.MeasuredTBWGiB
	rep.OverallStatus = parsed.OverallStatus
	rep.Steps = parsed.Steps
	rep.CampaignPayload = json.RawMessage(rawPayload)

	publishOutDir := strings.TrimSpace(req.OutDir)
	for i := range rep.Steps {
		if err := o.pullAndVerifyStepCert(ctx, lease.SessionName, remoteOutDir, &rep.Steps[i], localStage, publishOutDir, localFibtitan, localPub, rep); err != nil {
			return err
		}
	}
	if !strings.EqualFold(rep.OverallStatus, "PASS") {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("remote campaign finished with overall_status=%q (%s)", rep.OverallStatus, parsed.StopReason))
	}
	return nil
}

func (o *Orchestrator) fetchCampaignReportPayload(ctx context.Context, session, remoteOutDir, stdout, localStage string) ([]byte, error) {
	remoteReport := remoteOutDir + "/campaign_report.json"
	localTmpReport := filepath.Join(localStage, "remote_campaign_report.json")
	if err := o.Client.Download(ctx, session, remoteReport, localTmpReport, maxCampaignReportPullByte); err == nil {
		raw, rErr := readBoundedFile(localTmpReport, maxCampaignReportPullByte)
		if rErr == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	cleaned := strings.TrimSpace(colabcli.StripColabBanners(stdout))
	if cleaned == "" {
		return nil, WithExitCode(ExitVerifyFail, errors.New("empty remote campaign_report.json payload"))
	}
	return []byte(cleaned), nil
}

func validateRemoteStepCertBaseName(rawCertPath string) (string, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(rawCertPath), "\\", "/")
	if strings.Contains(normalized, "..") {
		return "", WithExitCode(ExitVerifyFail, fmt.Errorf("invalid remote cert path %q", rawCertPath))
	}
	baseName := path.Base(normalized)
	if baseName == "." || baseName == "/" || baseName == "" {
		return "", WithExitCode(ExitVerifyFail, fmt.Errorf("invalid remote cert path %q", rawCertPath))
	}
	return baseName, nil
}

func (o *Orchestrator) pullAndVerifyStepCert(
	ctx context.Context,
	session, remoteOutDir string,
	step *report.CampaignStepSummary,
	localStage, publishOutDir, localFibtitan, localPub string,
	rep *report.CampaignReport,
) error {
	if strings.TrimSpace(step.CertPath) == "" {
		return nil
	}
	baseName, err := validateRemoteStepCertBaseName(step.CertPath)
	if err != nil {
		return err
	}
	// Confine pulls strictly inside remoteOutDir and stage locally before verification (SEC-P5-03).
	remoteCertPath := remoteOutDir + "/" + baseName
	stagedCertPath := filepath.Join(localStage, "certs", baseName)
	maxCertBytes := int64(maxCampaignCertPullBytes)
	if rep.Sequence == remoteprobe.SequencePair {
		maxCertBytes = maxCampaignPairCertPullBytes
	}
	if dErr := o.Client.Download(ctx, session, remoteCertPath, stagedCertPath, maxCertBytes); dErr != nil {
		return WithExitCode(exitCodeForOp(dErr, ExitRuntimeIO), fmt.Errorf("download step cert %s: %w", baseName, dErr))
	}
	certBytes, err := o.verifyStagedStepCert(ctx, stagedCertPath, baseName, step.N, rep.Sequence, maxCertBytes, localFibtitan, localPub)
	if err != nil {
		return err
	}
	step.Ed25519Verified = true
	step.Verified = true
	return publishVerifiedStepCert(step, rep, publishOutDir, baseName, certBytes)
}

func (o *Orchestrator) verifyStagedStepCert(
	ctx context.Context,
	stagedCertPath, baseName string,
	expectedN uint64,
	seq string,
	maxCertBytes int64,
	localFibtitan, localPub string,
) ([]byte, error) {
	certBytes, rErr := readBoundedFile(stagedCertPath, maxCertBytes)
	if rErr != nil {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("read staged step cert %s: %w", baseName, rErr))
	}
	cert, pErr := report.ParseNativeTitanCertificate(certBytes)
	if pErr != nil {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("parse step cert %s: %w", baseName, pErr))
	}
	expectedSeq := seq
	if expectedSeq == "" {
		expectedSeq = remoteprobe.SequenceFib
	}
	if idErr := verifyCertIdentity(cert, expectedN, expectedSeq); idErr != nil {
		return nil, fmt.Errorf("step cert %s %w", baseName, idErr)
	}
	ver, err := o.verifyLocalCert(ctx, localFibtitan, stagedCertPath, localPub)
	if err != nil {
		return nil, err
	}
	if !ver.Ed25519Verified {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("step cert %s missing valid Ed25519 signature", baseName))
	}
	return certBytes, nil
}

func publishVerifiedStepCert(step *report.CampaignStepSummary, rep *report.CampaignReport, publishOutDir, baseName string, certBytes []byte) error {
	if publishOutDir == "" {
		step.CertPath = ""
		return nil
	}
	finalCertPath := filepath.Join(publishOutDir, baseName)
	if wErr := report.WriteBytesAtomic(finalCertPath, certBytes, 0o600); wErr != nil {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("publish step cert %s: %w", finalCertPath, wErr))
	}
	step.CertPath = finalCertPath
	rep.CertPaths = append(rep.CertPaths, finalCertPath)
	return nil
}

func persistCampaignReport(req CampaignRequest, rep *report.CampaignReport) error {
	target := strings.TrimSpace(req.ReportOutPath)
	if target == "" && strings.TrimSpace(req.OutDir) != "" {
		target = filepath.Join(req.OutDir, "campaign_report.json")
	}
	if target == "" {
		return nil
	}
	if err := report.WriteJSONAtomic(target, rep); err != nil {
		return fmt.Errorf("write campaign report %s: %w", target, err)
	}
	rep.ReportPath = target
	return nil
}

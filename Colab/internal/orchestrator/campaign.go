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
	maxCampaignReportPullByte    = 1 << 20 // 1 MiB bounded pull for campaign_report.json
	maxCampaignCertPullBytes     = 4096    // 4 KiB strict TitanCert v1.1/v1.2-lucas bound (EF-P5-04)
	maxCampaignPairCertPullBytes = 6144    // 6 KiB strict TitanCert v1.2 pair bound (J6)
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

// Campaign orchestrates `fibtitan campaign` over the generic SSH transport
// (--provider ssh, --timeout <= 12h per step, --campaign-timeout <= 24h) with
// FinOps USD/h pre-flight, bounded TitanCert v1.1 pull (<= 4 KiB, 0 .fibc WAN),
// local Ed25519 re-verification, and D-08 remote purge (EF-P5-04).
func (o *Orchestrator) Campaign(ctx context.Context, req CampaignRequest) (*report.CampaignReport, error) {
	start := time.Now()
	norm, stepIndices, stepTimeouts, campTimeout, err := normalizeCampaignRequest(req, o.isSSH(req.Provider))
	if err != nil {
		return nil, err
	}

	if norm.DryRun {
		return o.runCampaignDryRun(norm, stepIndices, stepTimeouts, campTimeout, start)
	}

	uRes, err := budget.CheckBudgetUSD(budget.CheckUSDRequest{
		YesSpendUSD:     norm.YesSpendUSD,
		HourlyRateUSD:   norm.HourlyRateUSD,
		MaxUSD:          norm.MaxUSD,
		StepTimeouts:    stepTimeouts,
		CampaignTimeout: campTimeout,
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
		return nil, WithExitCode(ExitRuntimeIO, err)
	}

	kp, err := generateEphemeralKeypair(localStage)
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, err)
	}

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
	})
	if err != nil {
		return nil, err
	}
	o.emitProgress("provision", 1, 6, start)
	lease.OnTeardown = func() {
		o.emitProgress("teardown", 6, 6, start)
	}

	rep := &report.CampaignReport{
		SchemaVersion:   campaignSchemaVersion,
		Provider:        ProviderSSH,
		Profile:         norm.Profile,
		DryRun:          false,
		Session:         lease.SessionName,
		Endpoint:        lease.Endpoint,
		Transport:       "ssh",
		HourlyRateUSD:   uRes.HourlyRateUSD,
		EstimatedMaxUSD: uRes.EstimatedMaxUSD,
		TeardownNotice:  report.DefaultSSHTeardownNotice,
	}
	if norm.Sequence != remoteprobe.SequenceFib {
		rep.Sequence = norm.Sequence
	}

	execErr := o.executeCampaignInLease(runCtx, lease, norm, stepIndices, hostArts, kp, localStage, workDir, start, rep)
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

func normalizeCampaignRequest(req CampaignRequest, sshMode bool) (norm CampaignRequest, stepIndices []uint64, stepTimeouts []time.Duration, campTimeout time.Duration, err error) {
	if !sshMode {
		return req, nil, nil, 0, WithExitCode(ExitUsage, errors.New("campaign requires --provider ssh (Colab 50m proxy cap cannot host multi-step OOC campaigns)"))
	}
	norm = req
	norm.Provider = ProviderSSH
	seq, seqErr := remoteprobe.NormalizeSequence(req.Sequence)
	if seqErr != nil {
		return norm, nil, nil, 0, WithExitCode(ExitUsage, seqErr)
	}
	norm.Sequence = seq
	norm.Profile = strings.ToUpper(strings.TrimSpace(norm.Profile))
	if norm.Profile == "" {
		norm.Profile = "B"
	}
	if norm.Profile != "A" && norm.Profile != "B" {
		return norm, nil, nil, 0, WithExitCode(ExitUsage, fmt.Errorf("invalid --profile %q (allowed: A, B)", req.Profile))
	}
	if norm.MaxUSD == 0 {
		norm.MaxUSD = budget.DefaultMaxUSD
	}
	if norm.StepTimeout == 0 {
		norm.StepTimeout = defaultCampaignStepDur
	}
	if vErr := budget.ValidateSSHTimeout(norm.StepTimeout); vErr != nil {
		return norm, nil, nil, 0, WithExitCode(ExitUsage, vErr)
	}

	stepIndices, err = resolveCampaignSteps(norm.Profile, norm.Steps)
	if err != nil {
		return norm, nil, nil, 0, WithExitCode(ExitUsage, err)
	}
	stepTimeouts = make([]time.Duration, len(stepIndices))
	for i := range stepIndices {
		stepTimeouts[i] = norm.StepTimeout
	}

	campTimeout = norm.CampaignTimeout
	if campTimeout == 0 {
		campTimeout = min(time.Duration(len(stepIndices))*norm.StepTimeout, budget.MaxSSHCampaignTimeout)
	}
	if vErr := budget.ValidateSSHCampaignTimeout(campTimeout); vErr != nil {
		return norm, nil, nil, 0, WithExitCode(ExitUsage, vErr)
	}
	return norm, stepIndices, stepTimeouts, campTimeout, nil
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
	firstReason := ""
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
			st.Feasible = offPlan.Feasible
			st.Reason = offPlan.Reason
		}
		if pErr != nil {
			allFeasible = false
			st.Status = "INFEASIBLE"
			if firstReason == "" {
				firstReason = pErr.Error()
			}
		}
		steps = append(steps, st)
	}

	rep := &report.CampaignReport{
		SchemaVersion:   campaignSchemaVersion,
		Provider:        ProviderSSH,
		Profile:         norm.Profile,
		DryRun:          true,
		Transport:       "offline",
		HourlyRateUSD:   norm.HourlyRateUSD,
		EstimatedMaxUSD: estUSD,
		Steps:           steps,
		OverallStatus:   "PASS",
		ElapsedMS:       uint64(max(int64(0), time.Since(start).Milliseconds())),
		TeardownNotice:  report.DefaultSSHTeardownNotice,
		OK:              allFeasible,
		Reason:          firstReason,
	}
	if norm.Sequence != remoteprobe.SequenceFib {
		rep.Sequence = norm.Sequence
	}
	if !allFeasible {
		rep.OverallStatus = "FAIL"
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
		return WithExitCode(ExitRuntimeIO, err)
	}
	o.emitProgress("bundle", 2, 6, start)

	spillDir := lease.RemoteTmpDir + "/spill"
	ckptDir := lease.RemoteTmpDir + "/ckpt"
	outDir := lease.RemoteTmpDir + "/out"
	dp, vm, err := o.prepareRemoteCampaignEnv(ctx, lease, req, linuxArts, spillDir, ckptDir, outDir, workDir, needNative)
	if err != nil {
		return err
	}
	o.emitProgress("remote_build", 3, 6, start)
	rep.IOBackendMode = o.logIOBackend(vm)

	remoteSeed := lease.RemoteShmDir + "/ed25519.seed"
	if err := o.writeRemoteSecret(ctx, lease.SessionName, remoteSeed, kp.Seed); err != nil {
		return err
	}

	args := buildRemoteCampaignArgs(dp, req, spillDir, ckptDir, outDir, remoteSeed)
	res, tr, execErr := o.execRemote(ctx, lease.SessionName, args, dp.Transport)
	dp.Transport = tr
	rep.Transport = dp.Transport
	if execErr != nil || res.ExitCode != 0 {
		lease.PreserveCheckpoints = true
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

	resp, pErr := o.Client.RunExec(ctx, lease.SessionName, colabcli.AgentSpec{
		Op:        "purge",
		WorkDir:   lease.RemoteWorkDir,
		ShredDirs: []string{lease.RemoteShmDir},
		Dirs:      []string{lease.RemoteTmpDir},
	})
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

func (o *Orchestrator) prepareRemoteCampaignEnv(
	ctx context.Context,
	lease *SessionLease,
	req CampaignRequest,
	linuxArts *bundle.LinuxArtifacts,
	spillDir, ckptDir, outDir, workDir string,
	needNative bool,
) (*deployedPaths, *remoteprobe.VMInfo, error) {
	dp, err := o.deployAndBuild(ctx, lease.SessionName, linuxArts, nil, false, false, false, "ssh", true, workDir)
	if err != nil {
		return nil, nil, err
	}
	vm, err := o.probeVMInfo(ctx, lease.SessionName, dp.FibtitanPath, spillDir, workDir, 0, &dp.Transport)
	if err != nil {
		return nil, nil, err
	}
	preferCUDA := resolvePreferCUDA("gpu", lease.GPUTier, vm, true)
	if vm != nil && vm.Extra != nil {
		if bad, reason := remoteprobe.IsUnsafeSpillFS(vm.Extra.WorkFSType, "", workDir); bad {
			return nil, nil, WithExitCode(ExitRuntimeIO, errors.New(reason))
		}
	}
	if needNative {
		built, bErr := o.buildRemoteNativeWorker(ctx, lease.SessionName, linuxArts.EnginesTarGzPath, dp, vm, preferCUDA, req.FallbackCPU)
		if bErr != nil {
			return nil, nil, bErr
		}
		dp.EngineBuilt = built
	}
	_, tr, mErr := o.execRemote(ctx, lease.SessionName, []string{"mkdir", "-p", spillDir, ckptDir, outDir}, dp.Transport)
	if mErr != nil {
		return nil, nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create remote campaign dirs: %w", mErr))
	}
	dp.Transport = tr
	return dp, vm, nil
}

func buildRemoteCampaignArgs(dp *deployedPaths, req CampaignRequest, spillDir, ckptDir, outDir, remoteSeed string) []string {
	args := []string{
		dp.FibtitanPath, "campaign",
		"--profile", req.Profile,
		"--spill-dir", spillDir,
		"--checkpoint-dir", ckptDir,
		"--out-dir", outDir,
		"--sign-key", remoteSeed,
		"--worker-dir", dp.WorkerDir,
		"--timeout", req.StepTimeout.String(),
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
	if parsed.Sequence != "" {
		rep.Sequence = parsed.Sequence
	}
	rep.ProjectedTBWGiB = parsed.ProjectedTBWGiB
	rep.MeasuredTBWGiB = parsed.MeasuredTBWGiB
	rep.OverallStatus = parsed.OverallStatus
	rep.Steps = parsed.Steps
	rep.CampaignPayload = json.RawMessage(rawPayload)

	certDestDir := filepath.Join(localStage, "certs")
	if strings.TrimSpace(req.OutDir) != "" {
		certDestDir = req.OutDir
	}
	for i := range rep.Steps {
		if err := o.pullAndVerifyStepCert(ctx, lease.SessionName, remoteOutDir, &rep.Steps[i], certDestDir, localFibtitan, localPub, rep); err != nil {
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

func (o *Orchestrator) pullAndVerifyStepCert(
	ctx context.Context,
	session, remoteOutDir string,
	step *report.CampaignStepSummary,
	certDestDir, localFibtitan, localPub string,
	rep *report.CampaignReport,
) error {
	if strings.TrimSpace(step.CertPath) == "" {
		return nil
	}
	normalized := strings.ReplaceAll(strings.TrimSpace(step.CertPath), "\\", "/")
	if strings.Contains(normalized, "..") {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("invalid remote cert path %q", step.CertPath))
	}
	baseName := path.Base(normalized)
	if baseName == "." || baseName == "/" || baseName == "" {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("invalid remote cert path %q", step.CertPath))
	}
	// Always confine certificate pulls strictly inside remoteOutDir (SEC-P5-03).
	remoteCertPath := remoteOutDir + "/" + baseName
	localCertPath := filepath.Join(certDestDir, baseName)
	maxCertBytes := int64(maxCampaignCertPullBytes)
	if rep.Sequence == remoteprobe.SequencePair {
		maxCertBytes = maxCampaignPairCertPullBytes
	}
	if err := o.Client.Download(ctx, session, remoteCertPath, localCertPath, maxCertBytes); err != nil {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("download step cert %s: %w", baseName, err))
	}
	ver, err := o.verifyLocalCert(ctx, localFibtitan, localCertPath, localPub)
	if err != nil {
		return err
	}
	if !ver.Ed25519Verified {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("step cert %s missing valid Ed25519 signature", baseName))
	}
	step.Ed25519Verified = true
	step.Verified = true
	step.CertPath = localCertPath
	rep.CertPaths = append(rep.CertPaths, localCertPath)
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

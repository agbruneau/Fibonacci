package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/remoteprobe"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

var requiredADCScopes = []string{
	"openid",
	"https://www.googleapis.com/auth/cloud-platform",
	"https://www.googleapis.com/auth/userinfo.email",
	"https://www.googleapis.com/auth/colaboratory",
}

const adcRemediationCmd = "gcloud auth application-default login --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory"

// AuthCheck verifies local google-colab-cli presence, minimum version (>= 0.8.1),
// identity/scopes, usage, and active/orphan sessions at strictly 0 CU (EF-COL-01).
func (o *Orchestrator) AuthCheck(ctx context.Context) (*report.AuthCheckReport, error) {
	rep := &report.AuthCheckReport{
		SchemaVersion: report.SchemaVersion,
		ColabBin:      o.Client.BinaryPath(),
		AuthMode:      o.AuthMode,
	}
	ver, err := o.Client.Version(ctx)
	if err != nil {
		return rep, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("colab version failed: %w", err))
	}
	rep.ColabVersion = ver
	if vErr := colabcli.CheckMinColabVersion(ver, colabcli.MinColabCLIVersion); vErr != nil {
		rep.OK = false
		rep.RemediationHint = "pip install -U 'google-colab-cli>=" + colabcli.MinColabCLIVersion + "'"
		return rep, WithExitCode(ExitRuntimeIO, vErr)
	}

	who, err := o.Client.WhoAmI(ctx)
	if err != nil {
		rep.RemediationHint = adcRemediationCmd
		return rep, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("colab whoami failed: %w", err))
	}
	rep.Email = who.Email
	rep.ExpiresIn = who.ExpiresIn
	rep.Scopes = who.Scopes

	if o.AuthMode == "adc" {
		for _, req := range requiredADCScopes {
			if !slices.Contains(who.Scopes, req) {
				rep.MissingScopes = append(rep.MissingScopes, req)
			}
		}
	}

	if usage, uErr := o.Client.Usage(ctx); uErr == nil && usage != nil {
		rep.UsageBalanceCU = usage.BalanceCU
		rep.UsageRateCUHour = usage.UsageRateCUHour
		rep.ActiveAssignments = usage.ActiveAssignments
	}

	if sErr := o.populateAuthCheckSessions(ctx, rep); sErr != nil {
		return rep, sErr
	}

	if len(rep.MissingScopes) > 0 {
		rep.OK = false
		rep.RemediationHint = adcRemediationCmd
		return rep, WithExitCode(ExitRuntimeIO, fmt.Errorf("missing required ADC scope(s): %s", strings.Join(rep.MissingScopes, ", ")))
	}
	rep.OK = true
	return rep, nil
}

func (o *Orchestrator) populateAuthCheckSessions(ctx context.Context, rep *report.AuthCheckReport) error {
	active, sErr := o.Client.Sessions(ctx)
	if sErr != nil {
		return WithExitCode(exitCodeForOp(sErr, ExitRuntimeIO), fmt.Errorf("colab sessions failed: %w", sErr))
	}
	var orphanSet map[string]bool
	if o.LeaseStore != nil {
		if orphans, oErr := o.LeaseStore.FindOrphans(active, "", ""); oErr == nil && len(orphans) > 0 {
			orphanSet = make(map[string]bool, len(orphans))
			for _, orp := range orphans {
				orphanSet[orp.Endpoint] = true
				rep.OrphanSessions = append(rep.OrphanSessions, sessionToSummary(orp, true))
			}
		}
	}
	for _, s := range active {
		rep.Sessions = append(rep.Sessions, sessionToSummary(s, orphanSet[s.Endpoint]))
	}
	return nil
}

// PlanRequest configures 0-CU / 0-USD offline sizing and cost estimation (EF-COL-02, EF-P5-03).
type PlanRequest struct {
	N                uint64
	Sequence         string
	Provider         string
	ProfileName      string
	Mode             string
	RemoteFIBCVerify bool
	AllowUnmeasured  bool
	HighMem          bool
	BurnRateOverride float64
	HourlyRateUSD    float64
	WorkFreeBytes    uint64
	RAMAvailBytes    uint64
	TimeoutOverride  time.Duration
}

// Plan executes 0-CU / 0-USD offline sizing, feasibility, and worst-case cost projection.
func (o *Orchestrator) Plan(req PlanRequest) (*report.PlanReport, error) {
	sshMode := o.isSSH(req.Provider)
	offPlan, planErr := remoteprobe.PlanOffline(remoteprobe.OfflinePlanRequest{
		N:                req.N,
		Sequence:         req.Sequence,
		Provider:         req.Provider,
		ProfileName:      req.ProfileName,
		Mode:             req.Mode,
		RemoteFIBCVerify: req.RemoteFIBCVerify,
		AllowUnmeasured:  req.AllowUnmeasured,
		HighMem:          req.HighMem,
		WorkFreeBytes:    req.WorkFreeBytes,
		RAMAvailBytes:    req.RAMAvailBytes,
	})
	if offPlan == nil {
		return nil, WithExitCode(ExitCodeOf(planErr), planErr)
	}

	derivedTimeout := derivePlanTimeout(req.TimeoutOverride, offPlan, sshMode)
	rep := buildPlanReport(offPlan, derivedTimeout, req, sshMode)
	if planErr != nil {
		return rep, WithExitCode(ExitRuntimeIO, planErr)
	}
	return rep, nil
}

func derivePlanTimeout(override time.Duration, offPlan *remoteprobe.OfflinePlan, sshMode bool) time.Duration {
	if override > 0 {
		return override
	}
	if sshMode {
		runDur := clampedSecondsToSSHDuration(offPlan.EstimatedRunSec)
		buildDur := clampedSecondsToSSHDuration(offPlan.EstimatedBuildS)
		cand := 2*runDur + buildDur
		if cand < budget.MinRunTimeout {
			cand = budget.MinRunTimeout
		}
		if cand > budget.MaxSSHStepTimeout {
			cand = budget.MaxSSHStepTimeout
		}
		return cand
	}
	return budget.DeriveTimeout(
		clampedSecondsToDuration(offPlan.EstimatedRunSec),
		clampedSecondsToDuration(offPlan.EstimatedBuildS),
		false,
	)
}

func buildPlanReport(offPlan *remoteprobe.OfflinePlan, derivedTimeout time.Duration, req PlanRequest, sshMode bool) *report.PlanReport {
	rep := &report.PlanReport{
		SchemaVersion:     report.SchemaVersion,
		N:                 offPlan.N,
		Sequence:          offPlan.Sequence,
		Bitlen:            offPlan.Bitlen,
		Limbs:             offPlan.Limbs,
		LucasBitlen:       offPlan.LucasBitlen,
		LucasLimbs:        offPlan.LucasLimbs,
		ResultBytes:       offPlan.ResultBytes,
		Mode:              offPlan.Mode,
		GPUProfile:        offPlan.Profile.Name,
		GPUTier:           offPlan.Profile.GPUTier,
		Regime:            offPlan.Regime,
		Strategy:          offPlan.Strategy,
		RAMMode:           offPlan.RAMMode,
		LeafLimbs:         offPlan.LeafLimbs,
		LeafNTTLen:        offPlan.LeafNTTLen,
		PeakRAMBytes:      offPlan.PeakRAMBytes,
		CPUPeakRAMBytes:   offPlan.CPUPeakRAMBytes,
		PeakDiskBytes:     offPlan.PeakDiskBytes,
		EstimatedRunSec:   offPlan.EstimatedRunSec,
		DerivedTimeoutSec: durationToUint64Seconds(derivedTimeout),
		Feasible:          offPlan.Feasible,
		Reason:            offPlan.Reason,
		Warnings:          slices.Clone(offPlan.Warnings),
	}
	if sshMode {
		rep.Provider = ProviderSSH
		rep.HourlyRateUSD = req.HourlyRateUSD
		rep.TeardownNotice = report.DefaultSSHTeardownNotice
		if req.HourlyRateUSD > 0 {
			rep.EstimatedMaxUSD = req.HourlyRateUSD * (derivedTimeout + budget.DefaultProvisionOverhead).Hours()
		} else {
			rep.Warnings = append(rep.Warnings, "hourly USD rate not provided; pass --hourly-rate-usd to project worst-case USD cost")
		}
		return rep
	}

	rep.RateVersion = budget.RateVersion
	rate, measured, rateErr := budget.ResolveBurnRateWithPolicy(offPlan.Profile.GPUTier, req.BurnRateOverride, req.AllowUnmeasured)
	if rateErr == nil {
		rep.BurnRateCUHour = rate
		rep.BurnRateMeasured = measured
		rep.EstimatedMaxCU = rate * (derivedTimeout + budget.DefaultProvisionOverhead).Hours()
		if !measured {
			if req.BurnRateOverride > 0 {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("tier %s CU projection uses unmeasured explicit --burn-rate %.2f CU/h", offPlan.Profile.GPUTier, rate))
			} else {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("tier %s burn rate is an unmeasured conservative estimate (%.2f CU/h); pass --burn-rate to override", offPlan.Profile.GPUTier, rate))
			}
		}
	} else {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("tier %s burn rate is unmeasured (%v); pass --burn-rate <CU/h> or --allow-unmeasured to project CU cost", offPlan.Profile.GPUTier, rateErr))
	}
	return rep
}

// ProbeRequest configures live remote VM hardware probing (EF-COL-03, EF-P5-02).
type ProbeRequest struct {
	Provider         string
	RemoteWorkDir    string
	GPUTier          string
	HighMem          bool
	FallbackTier     bool
	AllowUnmeasured  bool
	SessionName      string
	KeepSession      bool
	YesSpendCU       bool
	MaxCU            float64
	BurnRateOverride float64
	YesSpendUSD      bool
	HourlyRateUSD    float64
	MaxUSD           float64
	Timeout          time.Duration
	TTL              time.Duration
	ExportNotebook   string
}

type probeBudgetOutcome struct {
	Tier              string
	Candidates        []TierCandidate
	EffectiveTTL      time.Duration
	EstimatedMaxCU    float64
	EstimatedCUByTier map[string]float64
	HourlyRateUSD     float64
	EstimatedMaxUSD   float64
}

func (p probeBudgetOutcome) estimatedCUFor(tier string) float64 {
	if v, ok := p.EstimatedCUByTier[tier]; ok {
		return v
	}
	return p.EstimatedMaxCU
}

// Probe allocates (or connects to) a remote VM, probes real hardware/toolchain/FS
// facts via embedded remote_agent.py, and guarantees session teardown.
func (o *Orchestrator) Probe(ctx context.Context, req ProbeRequest) (*report.ProbeReport, error) {
	start := time.Now()
	sshMode := o.isSSH(req.Provider)
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = budget.DeriveTimeout(0, 0, true)
	}

	bOut, err := validateProbeBudget(req, timeout, sshMode)
	if err != nil {
		return nil, WithExitCode(ExitUsage, err)
	}

	workDir := ""
	if sshMode {
		workDir = o.remoteWorkDir(req.RemoteWorkDir)
	}
	lease, err := o.acquireLease(ctx, AcquireLeaseOptions{
		Provider:                  req.Provider,
		RemoteWorkDir:             workDir,
		SessionName:               req.SessionName,
		GPUTier:                   bOut.Tier,
		HighMem:                   req.HighMem,
		FallbackTier:              len(bOut.Candidates) > 1,
		Candidates:                bOut.Candidates,
		AllowA100StandardFallback: true,
		KeepSession:               req.KeepSession,
		ReuseExisting:             req.SessionName != "",
		TTL:                       bOut.EffectiveTTL,
		ExportPath:                req.ExportNotebook,
	})
	if err != nil {
		return nil, err
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	rep := newProbeReport(lease, sshMode, bOut.estimatedCUFor(lease.GPUTier), bOut.HourlyRateUSD, bOut.EstimatedMaxUSD)
	probeErr := o.runProbeInLease(runCtx, lease, workDir, sshMode, rep)

	rep.SessionStopped = lease.Stopped
	rep.ElapsedMS = uint64(max(int64(0), time.Since(start).Milliseconds()))
	if probeErr != nil {
		rep.OK = false
		rep.Reason = probeErr.Error()
		return rep, probeErr
	}
	rep.OK = true
	return rep, nil
}

func validateProbeBudget(req ProbeRequest, timeout time.Duration, sshMode bool) (probeBudgetOutcome, error) {
	effTTL, ttlErr := resolveEffectiveKeepSessionTTL(req.KeepSession, timeout, req.TTL, sshMode)
	if ttlErr != nil {
		return probeBudgetOutcome{}, ttlErr
	}
	if sshMode {
		maxUSD := req.MaxUSD
		if maxUSD == 0 {
			maxUSD = budget.DefaultMaxUSD
		}
		uRes, uErr := budget.CheckBudgetUSD(budget.CheckUSDRequest{
			YesSpendUSD:   req.YesSpendUSD,
			HourlyRateUSD: req.HourlyRateUSD,
			MaxUSD:        maxUSD,
			Timeout:       timeout,
			TTL:           effTTL,
		})
		if uErr != nil {
			return probeBudgetOutcome{}, uErr
		}
		t := req.GPUTier
		if t == "" {
			t = "none"
		}
		return probeBudgetOutcome{
			Tier:            t,
			EffectiveTTL:    effTTL,
			HourlyRateUSD:   uRes.HourlyRateUSD,
			EstimatedMaxUSD: uRes.EstimatedMaxUSD,
		}, nil
	}

	canonTier, tErr := budget.ValidateGPUTier(req.GPUTier)
	if tErr != nil {
		return probeBudgetOutcome{}, tErr
	}
	if canonTier == budget.TierBest {
		return validateProbeBestBudget(req, timeout, effTTL)
	}
	return validateProbeConcreteBudget(req, canonTier, timeout, effTTL)
}

func validateProbeBestBudget(req ProbeRequest, timeout, effTTL time.Duration) (probeBudgetOutcome, error) {
	cands, cErr := budget.ResolveBestCandidateTiers(budget.CheckRequest{
		YesSpendCU:       req.YesSpendCU,
		GPUTier:          budget.TierBest,
		MaxCU:            req.MaxCU,
		BurnRateOverride: req.BurnRateOverride,
		AllowUnmeasured:  true,
		Timeout:          timeout,
		TTL:              effTTL,
	}, false)
	if cErr != nil {
		return probeBudgetOutcome{}, cErr
	}
	tierCands := make([]TierCandidate, 0, len(cands))
	cuByTier := make(map[string]float64, len(cands))
	for _, c := range cands {
		tierCands = append(tierCands, TierCandidate{
			GPUTier: c.GPUTier,
			HighMem: req.HighMem && colabcli.SupportsHighMem(c.GPUTier),
		})
		cuByTier[c.GPUTier] = c.EstimatedMaxCU
	}
	return probeBudgetOutcome{
		Tier:              cands[0].GPUTier,
		Candidates:        tierCands,
		EffectiveTTL:      effTTL,
		EstimatedMaxCU:    cands[0].EstimatedMaxCU,
		EstimatedCUByTier: cuByTier,
	}, nil
}

func validateProbeConcreteBudget(req ProbeRequest, canonTier string, timeout, effTTL time.Duration) (probeBudgetOutcome, error) {
	if req.FallbackTier && req.BurnRateOverride != 0 {
		return probeBudgetOutcome{}, fmt.Errorf("%w: --burn-rate cannot be combined with --fallback-tier", budget.ErrInvalidBurnRate)
	}
	bRes, bErr := budget.Check(budget.CheckRequest{
		YesSpendCU:       req.YesSpendCU,
		GPUTier:          canonTier,
		MaxCU:            req.MaxCU,
		BurnRateOverride: req.BurnRateOverride,
		AllowUnmeasured:  req.AllowUnmeasured,
		Timeout:          timeout,
		TTL:              effTTL,
	})
	if bErr != nil {
		return probeBudgetOutcome{}, bErr
	}
	tierCands := []TierCandidate{{
		GPUTier: bRes.GPUTier,
		HighMem: req.HighMem && colabcli.SupportsHighMem(bRes.GPUTier),
	}}
	cuByTier := map[string]float64{bRes.GPUTier: bRes.EstimatedMaxCU}
	if req.FallbackTier {
		if cheaper, fErr := budget.FallbackTiers(bRes.GPUTier); fErr == nil {
			for _, ft := range cheaper {
				fRes, cErr := budget.Check(budget.CheckRequest{
					YesSpendCU:      req.YesSpendCU,
					GPUTier:         ft,
					MaxCU:           req.MaxCU,
					AllowUnmeasured: req.AllowUnmeasured,
					Timeout:         timeout,
					TTL:             effTTL,
				})
				if cErr != nil {
					continue
				}
				tierCands = append(tierCands, TierCandidate{
					GPUTier: fRes.GPUTier,
					HighMem: req.HighMem && colabcli.SupportsHighMem(fRes.GPUTier),
				})
				cuByTier[fRes.GPUTier] = fRes.EstimatedMaxCU
			}
		}
	}
	return probeBudgetOutcome{
		Tier:              bRes.GPUTier,
		Candidates:        tierCands,
		EffectiveTTL:      effTTL,
		EstimatedMaxCU:    bRes.EstimatedMaxCU,
		EstimatedCUByTier: cuByTier,
	}, nil
}

func newProbeReport(lease *SessionLease, sshMode bool, estCU, usdRate, estUSD float64) *report.ProbeReport {
	rep := &report.ProbeReport{
		SchemaVersion:  report.SchemaVersion,
		Session:        lease.SessionName,
		Endpoint:       lease.Endpoint,
		GPUTier:        lease.GPUTier,
		Transport:      "exec",
		EstimatedMaxCU: estCU,
	}
	if sshMode {
		rep.Provider = ProviderSSH
		rep.Transport = "ssh"
		rep.HourlyRateUSD = usdRate
		rep.EstimatedMaxUSD = estUSD
		rep.TeardownNotice = report.DefaultSSHTeardownNotice
	} else {
		rep.RateVersion = budget.RateVersion
	}
	return rep
}

func (o *Orchestrator) runProbeInLease(ctx context.Context, lease *SessionLease, workDir string, sshMode bool, rep *report.ProbeReport) error {
	defer lease.Release()
	extra, pErr := o.probeExtraVM(ctx, lease.SessionName, workDir)
	if pErr != nil {
		return pErr
	}
	populateProbeReport(rep, extra, workDir, sshMode)
	rep.IOBackendMode = o.logIOBackend(&remoteprobe.VMInfo{Extra: extra})
	if sshMode {
		if bad, reason := remoteprobe.IsUnsafeSpillFS(extra.WorkFSType, "", workDir); bad {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("%w: %s", remoteprobe.ErrUnsafeSpillFS, reason))
		}
		return nil
	}
	if bad, reason := remoteprobe.IsUnsafeSpillFS(extra.TmpFSType, "", "/tmp"); bad {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("%w: %s", remoteprobe.ErrUnsafeSpillFS, reason))
	}
	return nil
}

func populateProbeReport(rep *report.ProbeReport, extra *remoteprobe.ExtraVMProbe, workDir string, sshMode bool) {
	rep.GPUName = extra.GPUName
	rep.GPUComputeCap = extra.GPUComputeCap
	rep.GPUVRAMTotalBytes = extra.GPUVRAMTotalMiB << 20
	rep.GPUVRAMFreeBytes = extra.GPUVRAMFreeMiB << 20
	rep.RAMTotalBytes = extra.RAMTotalBytes
	rep.RAMAvailBytes = extra.RAMAvailBytes
	rep.TmpFSType = extra.TmpFSType
	rep.SpillFS = extra.TmpFSType
	rep.TmpFreeBytes = extra.TmpFreeBytes
	rep.DevShmBytes = extra.DevShmBytes
	rep.NVCCVersion = extra.NVCCVersion
	rep.GXXVersion = extra.GXXVersion
	rep.AVX2 = extra.AVX2
	rep.BMI2 = extra.BMI2
	rep.IOUringOK = extra.IOUringOK
	rep.PunchHoleOK = extra.PunchHoleOK
	if sshMode {
		rep.RemoteArch = extra.Arch
		rep.WorkDir = extra.WorkDir
		if rep.WorkDir == "" {
			rep.WorkDir = workDir
		}
		rep.WorkFSType = extra.WorkFSType
		rep.WorkFreeBytes = extra.WorkFreeBytes
		if extra.WorkFSType != "" {
			rep.SpillFS = extra.WorkFSType
		}
	}
	rep.ToolchainReady = remoteprobe.IsToolchainReady(extra, false)
}

func (o *Orchestrator) probeExtraVM(ctx context.Context, session, workDir string) (*remoteprobe.ExtraVMProbe, error) {
	resp, err := o.Client.RunExec(ctx, session, buildAgentSpecWithDeadline(ctx, colabcli.AgentSpec{
		Op:      "probe",
		WorkDir: workDir,
	}))
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("remote VM probe failed: %w", err))
	}
	if resp.RC != 0 {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("remote VM probe exited %d: %s", resp.RC, resp.Error))
	}
	extra, err := remoteprobe.ParseExtraProbeJSON(resp.DataJSON)
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, err)
	}
	return extra, nil
}

func (o *Orchestrator) probeVMInfo(
	ctx context.Context,
	session, fibtitanRemote, spillDir, workDir string,
	targetN uint64,
	sequence, checkpointPolicy string,
	transport *string,
) (*remoteprobe.VMInfo, error) {
	extra, err := o.probeExtraVM(ctx, session, workDir)
	if err != nil {
		return nil, err
	}
	vm := &remoteprobe.VMInfo{Extra: extra}
	if fibtitanRemote == "" {
		return vm, nil
	}
	docDir := spillDir
	if workDir != "" {
		docDir = workDir
	}
	doc, dErr := o.probeRemoteDoctor(ctx, session, fibtitanRemote, docDir, transport)
	if dErr != nil {
		return nil, dErr
	}
	vm.Doctor = doc

	if targetN > 0 {
		pl, pErr := o.probeRemotePlan(ctx, session, fibtitanRemote, docDir, targetN, sequence, checkpointPolicy, transport)
		if pErr != nil {
			return nil, pErr
		}
		vm.Plan = pl
	}
	return vm, nil
}

func (o *Orchestrator) probeRemoteDoctor(ctx context.Context, session, fibtitanRemote, docDir string, transport *string) (*remoteprobe.DoctorReport, error) {
	docRes, tr, dErr := o.execRemote(ctx, session, []string{fibtitanRemote, "doctor", "--spill-dir", docDir, "--json"}, *transport)
	*transport = tr
	if dErr != nil {
		if errors.Is(dErr, context.Canceled) || errors.Is(dErr, context.DeadlineExceeded) {
			return nil, WithExitCode(ExitTimeout, fmt.Errorf("remote fibtitan doctor: %w", dErr))
		}
		return nil, nil
	}
	if docRes == nil || strings.TrimSpace(docRes.Stdout) == "" {
		return nil, nil
	}
	doc, _ := remoteprobe.ParseDoctorJSON([]byte(colabcli.StripColabBanners(docRes.Stdout)))
	return doc, nil
}

func (o *Orchestrator) probeRemotePlan(
	ctx context.Context,
	session, fibtitanRemote, docDir string,
	targetN uint64,
	sequence, checkpointPolicy string,
	transport *string,
) (*remoteprobe.EnginePlanReport, error) {
	planArgs := []string{fibtitanRemote, "plan", strconv.FormatUint(targetN, 10), "--spill-dir", docDir, "--json"}
	if sequence != "" && sequence != remoteprobe.SequenceFib {
		planArgs = append(planArgs, "--sequence", sequence)
	}
	if checkpointPolicy != "" {
		planArgs = append(planArgs, "--checkpoint-policy", checkpointPolicy)
	}
	planRes, tr, pErr := o.execRemote(ctx, session, planArgs, *transport)
	*transport = tr
	if pErr != nil {
		if errors.Is(pErr, context.Canceled) || errors.Is(pErr, context.DeadlineExceeded) {
			return nil, WithExitCode(ExitTimeout, fmt.Errorf("remote fibtitan plan: %w", pErr))
		}
		return nil, nil
	}
	// Parse plan JSON even when ExitCode != 0 (fibtitan plan emits ok=false JSON with exit 4).
	if planRes == nil || strings.TrimSpace(planRes.Stdout) == "" {
		return nil, nil
	}
	pl, _ := remoteprobe.ParsePlanJSON([]byte(colabcli.StripColabBanners(planRes.Stdout)))
	return pl, nil
}

func sessionToSummary(s colabcli.SessionInfo, orphan bool) report.SessionSummary {
	return report.SessionSummary{
		Name:     s.Name,
		Endpoint: s.Endpoint,
		Hardware: s.Hardware,
		Shape:    s.Shape,
		Variant:  s.Variant,
		Status:   s.Status,
		Orphan:   orphan,
	}
}

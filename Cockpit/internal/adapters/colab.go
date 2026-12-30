package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

type rawColabSession struct {
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	Hardware string `json:"hardware"`
	Shape    string `json:"shape"`
	Variant  string `json:"variant"`
	Status   string `json:"status"`
	Orphan   bool   `json:"orphan"`
}

type rawColabAuthCheck struct {
	ColabBin          string            `json:"colab_bin"`
	ColabVersion      string            `json:"colab_version"`
	AuthMode          string            `json:"auth_mode"`
	Email             string            `json:"email"`
	MissingScopes     []string          `json:"missing_scopes"`
	UsageBalanceCU    float64           `json:"usage_balance_cu"`
	UsageRateCUHour   float64           `json:"usage_rate_cu_hour"`
	ActiveAssignments int               `json:"active_assignments"`
	Sessions          []rawColabSession `json:"sessions"`
	OrphanSessions    []rawColabSession `json:"orphan_sessions"`
	OK                bool              `json:"ok"`
	RemediationHint   string            `json:"remediation_hint"`
}

type rawColabPlan struct {
	N                 uint64   `json:"n,string"`
	Mode              string   `json:"mode"`
	GPUProfile        string   `json:"gpu_profile"`
	GPUTier           string   `json:"gpu_tier"`
	Regime            string   `json:"regime"`
	DerivedTimeoutSec uint64   `json:"derived_timeout_sec,string"`
	BurnRateCUHour    float64  `json:"burn_rate_cu_hour"`
	BurnRateMeasured  bool     `json:"burn_rate_measured"`
	EstimatedMaxCU    float64  `json:"estimated_max_cu"`
	Feasible          bool     `json:"feasible"`
	Reason            string   `json:"reason"`
	Warnings          []string `json:"warnings"`
}

type rawColabRun struct {
	Command               string                 `json:"command"`
	Mode                  string                 `json:"mode"`
	Sequence              string                 `json:"sequence,omitempty"`
	Bitlen                uint64                 `json:"bitlen,string"`
	Limbs                 uint64                 `json:"limbs,string"`
	Session               string                 `json:"session"`
	GPUTier               string                 `json:"gpu_tier"`
	ProofStatus           string                 `json:"proof_status"`
	Sci                   string                 `json:"sci"`
	SciPrecision          int                    `json:"sci_precision"`
	FIBCSHA256            string                 `json:"fibc_sha256"`
	BoundarySHA256        string                 `json:"boundary_sha256"`
	MerkleRootSHA256      string                 `json:"merkle_root_sha256"`
	LucasBitlen           *uint64                `json:"lucas_bitlen,string,omitempty"`
	LucasLimbs            *uint64                `json:"lucas_limbs,string,omitempty"`
	LucasSci              string                 `json:"lucas_sci,omitempty"`
	LUCCSHA256            string                 `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string                 `json:"lucas_boundary_sha256,omitempty"`
	LucasMerkleRootSHA256 string                 `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool                  `json:"lucas_identity_ok,omitempty"`
	Ed25519Verified       bool                   `json:"ed25519_verified"`
	ElapsedMS             uint64                 `json:"elapsed_ms,string"`
	RemotePurged          bool                   `json:"remote_purged"`
	OK                    bool                   `json:"ok"`
	Reason                string                 `json:"reason"`
	GPU                   *rawColabEngineSummary `json:"gpu,omitempty"`
	CPU                   *rawColabEngineSummary `json:"cpu,omitempty"`
}

type rawColabEngineSummary struct {
	Engine        string `json:"engine"`
	Regime        string `json:"regime"`
	PeakRAMBytes  uint64 `json:"peak_ram_bytes,string"`
	PeakDiskBytes uint64 `json:"peak_disk_bytes,string"`
}

type rawColabProbe struct {
	Session       string `json:"session"`
	GPUTier       string `json:"gpu_tier"`
	GPUName       string `json:"gpu_name"`
	RAMTotalBytes uint64 `json:"ram_total_bytes,string"`
	ElapsedMS     uint64 `json:"elapsed_ms,string"`
	OK            bool   `json:"ok"`
	Reason        string `json:"reason"`
}

type rawColabSessionReport struct {
	Action          string            `json:"action"`
	Session         string            `json:"session"`
	Endpoint        string            `json:"endpoint"`
	GPUTier         string            `json:"gpu_tier"`
	URL             string            `json:"url"`
	Sessions        []rawColabSession `json:"sessions"`
	StoppedSessions []string          `json:"stopped_sessions"`
	FailedSessions  []string          `json:"failed_sessions"`
	OK              bool              `json:"ok"`
	Reason          string            `json:"reason"`
}

// ColabStatus queries fibcolab auth-check --json (0 CU).
func (r *Runner) ColabStatus(ctx context.Context) domain.ColabStatusDTO {
	bin, useWSL, err := r.fibColabBin()
	if err != nil {
		return emptyColabStatus(err.Error())
	}
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	mode := ProcessModeLocal
	if useWSL {
		mode = ProcessModeWSLSupervised
	}
	proc := r.execFn(probeCtx, ProcessSpec{
		Bin:           bin,
		Args:          []string{"auth-check", "--auth", "adc", "--json"},
		Mode:          mode,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
	})

	var raw rawColabAuthCheck
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		missing := raw.MissingScopes
		if missing == nil {
			missing = []string{}
		}
		dto := domain.ColabStatusDTO{
			OK:                raw.OK && proc.ExitCode == 0,
			ColabBin:          raw.ColabBin,
			ColabVersion:      raw.ColabVersion,
			AuthMode:          firstNonEmpty(raw.AuthMode, "adc"),
			Email:             raw.Email,
			ScopesValid:       len(missing) == 0 && raw.OK,
			MissingScopes:     missing,
			UsageBalanceCU:    raw.UsageBalanceCU,
			UsageRateCUHour:   raw.UsageRateCUHour,
			ActiveAssignments: raw.ActiveAssignments,
			Sessions:          mapColabSessions(raw.Sessions),
			Orphans:           mapColabSessions(raw.OrphanSessions),
		}
		if !dto.OK {
			dto.Error = firstNonEmpty(raw.RemediationHint, strings.TrimSpace(proc.Stderr), errString(proc.Err))
		}
		return dto
	}
	return emptyColabStatus(firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab auth-check exited %d", proc.ExitCode)))
}

func (r *Runner) planColab(ctx context.Context, n uint64, gpuProfile, mode string) domain.ColabPlanDTO {
	prof, err := domain.ValidateGPUProfile(gpuProfile)
	if err != nil {
		return domain.ColabPlanDTO{OK: false, GPUProfile: gpuProfile, Mode: mode, Reason: err.Error(), Warnings: []string{}}
	}
	bin, useWSL, bErr := r.fibColabBin()
	if bErr != nil {
		return domain.ColabPlanDTO{OK: false, GPUProfile: prof, Mode: mode, Reason: bErr.Error(), Warnings: []string{}}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	procMode := ProcessModeLocal
	if useWSL {
		procMode = ProcessModeWSLSupervised
	}
	proc := r.execFn(probeCtx, ProcessSpec{
		Bin:           bin,
		Args:          []string{"plan", strconv.FormatUint(n, 10), "--gpu-profile", prof, "--mode", mode, "--json"},
		Mode:          procMode,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
	})

	var raw rawColabPlan
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		warnings := raw.Warnings
		if warnings == nil {
			warnings = []string{}
		}
		tier := raw.GPUTier
		if tier == "" {
			tier = prof
		}
		feasible := raw.Feasible && proc.ExitCode == 0
		reason := strings.TrimSpace(raw.Reason)
		if !feasible {
			if reason == "" {
				reason = firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab plan exited %d", proc.ExitCode))
			}
			if len(warnings) == 0 {
				warnings = append(warnings, reason)
			}
		}
		return domain.ColabPlanDTO{
			OK:                feasible,
			GPUProfile:        firstNonEmpty(raw.GPUProfile, prof),
			Mode:              firstNonEmpty(raw.Mode, mode),
			Regime:            raw.Regime,
			Feasible:          feasible,
			EstimatedMaxCU:    raw.EstimatedMaxCU,
			DerivedTimeoutSec: raw.DerivedTimeoutSec,
			BurnRateCUHour:    raw.BurnRateCUHour,
			RequiresBurnRate:  !raw.BurnRateMeasured && domain.TierRequiresBurnRate(tier),
			Reason:            reason,
			Warnings:          warnings,
		}
	}
	reason := firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab plan exited %d", proc.ExitCode))
	return domain.ColabPlanDTO{
		OK:               false,
		GPUProfile:       prof,
		Mode:             mode,
		RequiresBurnRate: domain.TierRequiresBurnRate(prof),
		Reason:           reason,
		Warnings:         []string{reason},
	}
}

// BuildFibColabArgs constructs strict §6.2 CLI arguments for Colab/ fibcolab
// for both default --provider colab (CU) and opt-in --provider ssh (USD/h).
func BuildFibColabArgs(req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, n uint64, sessionName, certOutPath string) []string {
	args := make([]string, 0, 40)
	switch spec.TargetID {
	case domain.TargetColabProbe:
		args = append(args, "probe")
	case domain.TargetColabCrossVerify:
		args = append(args, "cross-verify", strconv.FormatUint(n, 10))
	case domain.TargetColabCPU:
		args = append(args, "run", strconv.FormatUint(n, 10), "--mode", "cpu")
	default:
		args = append(args, "run", strconv.FormatUint(n, 10), "--mode", "gpu")
	}

	args = append(args, "--json")
	if strings.EqualFold(strings.TrimSpace(spec.Provider), domain.ProviderSSH) {
		args = appendSSHProviderFlags(args, req, spec, sessionName)
		if spec.TargetID != domain.TargetColabProbe {
			args = appendColabComputeFlags(args, req, spec, certOutPath)
		}
		return args
	}

	args = append(args, "--auth", "adc", "--gpu", spec.GPUTier)
	if sessionName != "" {
		args = append(args, "-s", sessionName)
	}
	maxCU := domain.DefaultColabMaxCU
	if spec.TargetID == domain.TargetColabProbe {
		maxCU = domain.DefaultColabProbeMaxCU
	}
	if spec.MaxCU != nil {
		maxCU = *spec.MaxCU
	}
	args = append(args, "--max-cu", strconv.FormatFloat(maxCU, 'f', -1, 64))
	args = appendColabBudgetAndSessionFlags(args, req, spec)
	if spec.TargetID != domain.TargetColabProbe {
		args = appendColabComputeFlags(args, req, spec, certOutPath)
	}
	return args
}

func appendSSHProviderFlags(args []string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, sessionName string) []string {
	args = appendSSHConnFlags(args, spec)
	return appendSSHBudgetAndExecFlags(args, req, spec, sessionName)
}

func appendSSHConnFlags(args []string, spec domain.TargetSpecDTO) []string {
	args = append(args, "--provider", domain.ProviderSSH)
	if spec.SSHHost != "" {
		args = append(args, "--ssh-host", spec.SSHHost)
	}
	if spec.SSHPort > 0 {
		args = append(args, "--ssh-port", strconv.Itoa(spec.SSHPort))
	}
	if spec.SSHUser != "" {
		args = append(args, "--ssh-user", spec.SSHUser)
	}
	if spec.SSHKey != "" {
		args = append(args, "--ssh-key", spec.SSHKey)
	}
	if spec.SSHKnownHosts != "" {
		args = append(args, "--ssh-known-hosts", spec.SSHKnownHosts)
	}
	if spec.RemoteWorkDir != "" {
		args = append(args, "--remote-work-dir", spec.RemoteWorkDir)
	}
	return args
}

func appendSSHBudgetAndExecFlags(args []string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, sessionName string) []string {
	if spec.HourlyRateUSD != nil && *spec.HourlyRateUSD > 0 {
		args = append(args, "--hourly-rate-usd", strconv.FormatFloat(*spec.HourlyRateUSD, 'f', -1, 64))
	}
	maxUSD := domain.DefaultSSHMaxUSD
	if spec.MaxUSD != nil {
		maxUSD = *spec.MaxUSD
	}
	args = append(args, "--max-usd", strconv.FormatFloat(maxUSD, 'f', -1, 64))
	if spec.ConfirmSpend {
		args = append(args, "--yes-spend-usd")
	}
	if spec.GPUTier != "" {
		args = append(args, "--gpu", spec.GPUTier)
	}
	if sessionName != "" {
		args = append(args, "-s", sessionName)
	}
	if spec.FallbackCPU {
		args = append(args, "--fallback-cpu")
	}
	if spec.CheckpointPolicy != "" {
		args = append(args, "--checkpoint-policy", spec.CheckpointPolicy)
	}
	if spec.Resume != "" || spec.ResumeCheckpointID != "" {
		args = append(args, "--resume")
	}
	if spec.LeaseFile != "" {
		args = append(args, "--lease-file", spec.LeaseFile)
	}
	if req.TimeoutSec > 0 {
		clamped := min(req.TimeoutSec, domain.MaxSSHTimeoutSec)
		args = append(args, "--timeout", fmt.Sprintf("%ds", clamped))
	}
	return args
}

func appendColabBudgetAndSessionFlags(args []string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO) []string {
	if spec.ConfirmSpendCU || spec.ConfirmSpend {
		args = append(args, "--yes-spend-cu")
	}
	if spec.BurnRate != nil && *spec.BurnRate > 0 {
		args = append(args, "--burn-rate", strconv.FormatFloat(*spec.BurnRate, 'f', -1, 64))
	}
	if spec.FallbackTier {
		args = append(args, "--fallback-tier")
	}
	if spec.FallbackCPU {
		args = append(args, "--fallback-cpu")
	}
	if spec.HighMem {
		args = append(args, "--high-mem")
	}
	if spec.AllowUnmeasured {
		args = append(args, "--allow-unmeasured")
	}
	if spec.KeepSession {
		args = append(args, "--keep-session")
	}
	if spec.LeaseFile != "" {
		args = append(args, "--lease-file", spec.LeaseFile)
	}
	if req.TimeoutSec > 0 {
		clamped := min(req.TimeoutSec, domain.MaxColabTTLSec)
		args = append(args, "--timeout", fmt.Sprintf("%ds", clamped))
	}
	return args
}

func appendColabComputeFlags(args []string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, certOutPath string) []string {
	merkleChunk := req.MerkleChunk
	if merkleChunk == "" {
		merkleChunk = domain.DefaultMerkleChunk
	}
	args = append(args, "--merkle-chunk", merkleChunk)
	if seq := normalizedSequence(req.Sequence); seq != domain.SequenceFib {
		args = append(args, "--sequence", seq)
	}
	if req.Precision > 0 {
		args = append(args, "-p", strconv.Itoa(req.Precision))
	}
	if req.ChallengePrimes > 0 {
		args = append(args, "--challenge-primes", strconv.Itoa(req.ChallengePrimes))
	}
	if spec.CPUAlgo != "" {
		args = append(args, "--cpu-algo", spec.CPUAlgo)
	}
	if spec.RemoteFIBCVerify {
		args = append(args, "--remote-fibc-verify")
	}
	if spec.ColabCheckpoint {
		args = append(args, "--checkpoint")
	}
	if certOutPath != "" {
		args = append(args, "--cert-out", certOutPath)
	}
	return args
}

type preparedColabRun struct {
	n           uint64
	bin         string
	useWSL      bool
	sessionName string
	certID      string
	certArg     string
	errCode     string
	errMsg      string
}

func (r *Runner) prepareColabRun(
	jobID string,
	req domain.CreateJobRequestDTO,
	spec *domain.TargetSpecDTO,
	isSSH bool,
	cb ExecutionCallbacks,
) preparedColabRun {
	if consentErr := validateRemoteSpendConsent(*spec, isSSH); consentErr != "" {
		return preparedColabRun{errCode: domain.ErrCodeUsage, errMsg: consentErr}
	}
	n, nErr := parseRemoteTargetIndex(req, *spec)
	if nErr != nil {
		return preparedColabRun{errCode: domain.ErrCodeUsage, errMsg: nErr.Error()}
	}
	bin, useWSL, err := r.fibColabBin()
	if err != nil {
		return preparedColabRun{errCode: domain.ErrCodeBinaryMissing, errMsg: err.Error()}
	}
	sessionName := prepareRemoteSessionName(*spec, isSSH, cb)
	certID, certArg, certErr := r.prepareColabCertPath(jobID, spec.TargetID, useWSL)
	if certErr != nil {
		return preparedColabRun{errCode: domain.ErrCodeUsage, errMsg: certErr.Error()}
	}
	if spec.LeaseFile != "" {
		resolvedLease, lErr := r.resolveLeaseFilePath(spec.LeaseFile, useWSL)
		if lErr != nil {
			return preparedColabRun{errCode: domain.ErrCodeUsage, errMsg: lErr.Error()}
		}
		spec.LeaseFile = resolvedLease
	}
	return preparedColabRun{
		n:           n,
		bin:         bin,
		useWSL:      useWSL,
		sessionName: sessionName,
		certID:      certID,
		certArg:     certArg,
	}
}

func (r *Runner) executeColab(
	ctx context.Context,
	jobID string,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	cb ExecutionCallbacks,
) domain.TargetResultDTO {
	start := time.Now()
	isSSH := strings.EqualFold(strings.TrimSpace(spec.Provider), domain.ProviderSSH)
	engineLabel := "colab-" + spec.GPUTier
	if isSSH {
		engineLabel = "ssh-" + firstNonEmpty(spec.SSHHost, "remote")
	}
	res := domain.TargetResultDTO{
		TargetID:     spec.TargetID,
		Engine:       engineLabel,
		Sequence:     normalizedSequence(req.Sequence),
		Status:       domain.JobStatusFailed,
		ErrorCode:    domain.ErrCodeRuntimeIO,
		DiskReleased: true,
		Logs:         []string{},
	}

	prep := r.prepareColabRun(jobID, req, &spec, isSSH, cb)
	if prep.errCode != "" {
		res.ErrorCode = prep.errCode
		res.ErrorMessage = prep.errMsg
		res.ElapsedMS = elapsedMS(start)
		return res
	}

	args := BuildFibColabArgs(req, spec, prep.n, prep.sessionName, prep.certArg)
	mode := ProcessModeColabCooperative
	if prep.useWSL {
		mode = ProcessModeWSLSupervised
	}
	procRes := r.execFn(ctx, ProcessSpec{
		Bin:           prep.bin,
		Args:          args,
		Mode:          mode,
		GracePeriod:   ColabGracePeriod,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
		OnStdoutLine:  makeStreamLogger(cb.OnLog, "stdout"),
		OnStderrLine:  buildWorkerProgressStderrHandler(jobID, spec.TargetID, cb),
	})

	// Safety net on cancel: unconditionally stop pre-generated Colab session unless keep_session.
	if !isSSH && ctx.Err() != nil && !spec.KeepSession && prep.sessionName != "" {
		stopCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_ = r.ColabStop(stopCtx, domain.ColabStopRequestDTO{Scope: "single", Session: prep.sessionName})
		cancel()
	}

	res.Logs = procRes.Logs
	res.ElapsedMS = elapsedMS(start)
	if spec.TargetID == domain.TargetColabProbe {
		return finalizeColabProbeResult(res, ctx.Err(), procRes)
	}
	return finalizeColabRunResult(res, prep.certID, ctx.Err(), procRes)
}

func validateRemoteSpendConsent(spec domain.TargetSpecDTO, isSSH bool) string {
	if isSSH {
		if !spec.ConfirmSpend {
			return "confirm_spend=true is required for SSH execution"
		}
		return ""
	}
	if !spec.ConfirmSpendCU && !spec.ConfirmSpend {
		return "confirm_spend_cu=true is required for Colab execution"
	}
	return ""
}

func parseRemoteTargetIndex(req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO) (uint64, error) {
	if spec.TargetID == domain.TargetColabProbe {
		return 0, nil
	}
	return domain.ParseIndex(req.N)
}

func prepareRemoteSessionName(spec domain.TargetSpecDTO, isSSH bool, cb ExecutionCallbacks) string {
	sessionName := spec.Session
	if !isSSH && sessionName == "" {
		sessionName = GenerateColabSessionName()
	}
	if !isSSH && cb.OnColabSession != nil {
		cb.OnColabSession(sessionName)
	}
	return sessionName
}

func (r *Runner) prepareColabCertPath(jobID, targetID string, useWSL bool) (certID, certArg string, err error) {
	if targetID == domain.TargetColabProbe || r.artifacts == nil {
		return "", "", nil
	}
	safeTarget := strings.ReplaceAll(targetID, ":", "_")
	certID = fmt.Sprintf("%s_%s.cert.json", jobID, safeTarget)
	p, err := r.artifacts.CertPath(certID)
	if err != nil {
		return "", "", err
	}
	if useWSL {
		p, err = r.toLinuxPathIfWindows(p)
		if err != nil {
			return "", "", err
		}
	}
	return certID, p, nil
}

func (r *Runner) resolveLeaseFilePath(leaseID string, useWSL bool) (string, error) {
	if err := domain.ValidateStateFileID("lease_file", leaseID); err != nil {
		return "", err
	}
	if r.artifacts == nil {
		return leaseID, nil
	}
	p, err := r.artifacts.LeasePath(leaseID)
	if err != nil {
		return "", err
	}
	if useWSL {
		return r.toLinuxPathIfWindows(p)
	}
	return p, nil
}

func unmarshalColabStdout(stdout []byte, dst any, label string) string {
	if len(stdout) == 0 {
		return label + " produced empty stdout"
	}
	if err := json.Unmarshal(stdout, dst); err != nil {
		return fmt.Sprintf("parse %s JSON: %v", label, err)
	}
	return ""
}

func finalizeColabProbeResult(res domain.TargetResultDTO, ctxErr error, proc ProcessResult) domain.TargetResultDTO {
	var raw rawColabProbe
	parseErrMsg := unmarshalColabStdout(proc.Stdout, &raw, "fibcolab probe")
	parsed := parseErrMsg == ""
	if proc.Err != nil || proc.ExitCode != 0 || !parsed || !raw.OK {
		rawReason := ""
		if parsed {
			rawReason = raw.Reason
		}
		reason := firstNonEmpty(rawReason, parseErrMsg)
		structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
		res.ErrorCode = NormalizeFailureCode(domain.EngineColab, proc.ExitCode, ctxErr, structured, proc.Stderr, reason, domain.ErrCodeRuntimeIO)
		res.ErrorMessage = firstNonEmpty(rawReason, strings.TrimSpace(proc.Stderr), errString(proc.Err), parseErrMsg, fmt.Sprintf("fibcolab probe exited %d", proc.ExitCode))
		if res.ErrorCode == domain.ErrCodeCanceled {
			res.Status = domain.JobStatusCanceled
		}
		return res
	}
	res.Status = domain.JobStatusCompleted
	res.ErrorCode = domain.ErrCodeOK
	res.Regime = raw.GPUName
	if raw.ElapsedMS > 0 {
		res.ElapsedMS = raw.ElapsedMS
	}
	res.PeakRAMBytes = uint64Ptr(raw.RAMTotalBytes)
	res.ProofStatus = domain.ProofNone
	return res
}

func finalizeColabRunResult(res domain.TargetResultDTO, certID string, ctxErr error, proc ProcessResult) domain.TargetResultDTO {
	var raw rawColabRun
	parseErrMsg := unmarshalColabStdout(proc.Stdout, &raw, "fibcolab")
	parsed := parseErrMsg == ""
	if proc.Err != nil || proc.ExitCode != 0 || !parsed || !raw.OK {
		rawReason := ""
		if parsed {
			rawReason = raw.Reason
		}
		reason := firstNonEmpty(rawReason, parseErrMsg)
		structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
		res.ErrorCode = NormalizeFailureCode(domain.EngineColab, proc.ExitCode, ctxErr, structured, proc.Stderr, reason, domain.ErrCodeRuntimeIO)
		res.ErrorMessage = firstNonEmpty(rawReason, strings.TrimSpace(proc.Stderr), errString(proc.Err), parseErrMsg, fmt.Sprintf("fibcolab exited %d", proc.ExitCode))
		if res.ErrorCode == domain.ErrCodeCanceled {
			res.Status = domain.JobStatusCanceled
		}
		return res
	}
	res.Status = domain.JobStatusCompleted
	res.ErrorCode = domain.ErrCodeOK
	applyColabLucasFields(&res, &raw)
	if res.Sequence != domain.SequenceLucas {
		res.Bitlen = uint64Ptr(raw.Bitlen)
		res.Limbs = uint64Ptr(raw.Limbs)
	}
	res.Sci = raw.Sci
	res.SciPrecision = raw.SciPrecision
	res.FIBCSHA256 = raw.FIBCSHA256
	res.BoundarySHA256 = raw.BoundarySHA256
	res.MerkleRootSHA256 = raw.MerkleRootSHA256
	res.ProofStatus = firstNonEmpty(raw.ProofStatus, domain.ProofRemoteCertConsistent)
	res.Ed25519Verified = boolPtr(raw.Ed25519Verified)
	res.DiskReleased = raw.RemotePurged
	if raw.ElapsedMS > 0 {
		res.ElapsedMS = raw.ElapsedMS
	}
	if raw.GPU != nil {
		res.Regime = raw.GPU.Regime
		res.PeakRAMBytes = uint64Ptr(raw.GPU.PeakRAMBytes)
		res.PeakDiskBytes = uint64Ptr(raw.GPU.PeakDiskBytes)
	} else if raw.CPU != nil {
		res.Regime = raw.CPU.Regime
		res.PeakRAMBytes = uint64Ptr(raw.CPU.PeakRAMBytes)
		res.PeakDiskBytes = uint64Ptr(raw.CPU.PeakDiskBytes)
	}
	if certID != "" {
		res.CertArtifactID = certID
	}
	return res
}

func applyColabLucasFields(res *domain.TargetResultDTO, raw *rawColabRun) {
	if raw.Sequence != "" {
		res.Sequence = raw.Sequence
	}
	if raw.LucasBitlen != nil {
		res.LucasBitlen = uint64Ptr(*raw.LucasBitlen)
	}
	if raw.LucasLimbs != nil {
		res.LucasLimbs = uint64Ptr(*raw.LucasLimbs)
	}
	res.LucasSci = raw.LucasSci
	res.LUCCSHA256 = raw.LUCCSHA256
	res.LucasBoundarySHA256 = raw.LucasBoundarySHA256
	res.LucasMerkleRootSHA256 = raw.LucasMerkleRootSHA256
	if raw.LucasIdentityOK != nil {
		res.LucasIdentityOK = boolPtr(*raw.LucasIdentityOK)
	}
}

// ColabSessionUp starts a bounded reusable Colab session (opt-in CU).
func (r *Runner) ColabSessionUp(ctx context.Context, req domain.ColabSessionUpRequestDTO) domain.ColabSessionUpResponseDTO {
	if err := domain.ValidateColabSessionUpRequest(&req); err != nil {
		return domain.ColabSessionUpResponseDTO{OK: false, GPUTier: req.GPUTier, TTLSec: req.TTLSec, Error: err.Error()}
	}
	bin, useWSL, err := r.fibColabBin()
	if err != nil {
		return domain.ColabSessionUpResponseDTO{OK: false, GPUTier: req.GPUTier, TTLSec: req.TTLSec, Error: err.Error()}
	}
	sessionName := req.Session
	if sessionName == "" {
		sessionName = GenerateColabSessionName()
	}
	args := []string{
		"session", "up",
		"--gpu", req.GPUTier,
		"--ttl", fmt.Sprintf("%ds", req.TTLSec),
		"--max-cu", strconv.FormatFloat(req.MaxCU, 'f', -1, 64),
		"-s", sessionName,
		"--yes-spend-cu",
		"--auth", "adc",
		"--json",
	}
	if req.BurnRate != nil && *req.BurnRate > 0 {
		args = append(args, "--burn-rate", strconv.FormatFloat(*req.BurnRate, 'f', -1, 64))
	}
	if req.HighMem {
		args = append(args, "--high-mem")
	}
	if req.AllowUnmeasured {
		args = append(args, "--allow-unmeasured")
	}
	if req.LeaseFile != "" {
		resolvedLease, lErr := r.resolveLeaseFilePath(req.LeaseFile, useWSL)
		if lErr != nil {
			return domain.ColabSessionUpResponseDTO{OK: false, Session: sessionName, GPUTier: req.GPUTier, TTLSec: req.TTLSec, Error: lErr.Error()}
		}
		args = append(args, "--lease-file", resolvedLease)
	}

	mode := ProcessModeColabCooperative
	if useWSL {
		mode = ProcessModeWSLSupervised
	}
	proc := r.execFn(ctx, ProcessSpec{
		Bin:           bin,
		Args:          args,
		Mode:          mode,
		GracePeriod:   ColabGracePeriod,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
	})

	var raw rawColabSessionReport
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		ok := raw.OK && proc.ExitCode == 0
		errMsg := ""
		if !ok {
			structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
			code := NormalizeFailureCode(domain.EngineColab, proc.ExitCode, ctx.Err(), structured, proc.Stderr, raw.Reason, domain.ErrCodeRuntimeIO)
			errMsg = firstNonEmpty(raw.Reason, strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab session up failed (%s)", code))
		}
		return domain.ColabSessionUpResponseDTO{
			OK:       ok,
			Session:  firstNonEmpty(raw.Session, sessionName),
			Endpoint: raw.Endpoint,
			GPUTier:  firstNonEmpty(raw.GPUTier, req.GPUTier),
			TTLSec:   req.TTLSec,
			URL:      raw.URL,
			Error:    errMsg,
		}
	}
	structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
	code := NormalizeFailureCode(domain.EngineColab, proc.ExitCode, ctx.Err(), structured, proc.Stderr, errString(proc.Err), domain.ErrCodeRuntimeIO)
	return domain.ColabSessionUpResponseDTO{
		OK:      false,
		Session: sessionName,
		GPUTier: req.GPUTier,
		TTLSec:  req.TTLSec,
		Error:   firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab session up exited %d (%s)", proc.ExitCode, code)),
	}
}

// ColabSessionURL fetches the web URL of an active Colab session (0 CU).
func (r *Runner) ColabSessionURL(ctx context.Context, session string) domain.ColabSessionURLResponseDTO {
	if err := domain.ValidateSessionName(session); err != nil {
		return domain.ColabSessionURLResponseDTO{OK: false, Session: session, Error: err.Error()}
	}
	bin, useWSL, err := r.fibColabBin()
	if err != nil {
		return domain.ColabSessionURLResponseDTO{OK: false, Session: session, Error: err.Error()}
	}
	mode := ProcessModeLocal
	if useWSL {
		mode = ProcessModeWSLSupervised
	}
	proc := r.execFn(ctx, ProcessSpec{
		Bin:           bin,
		Args:          []string{"session", "url", "-s", session, "--json"},
		Mode:          mode,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
	})
	var raw rawColabSessionReport
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		return domain.ColabSessionURLResponseDTO{
			OK:      raw.OK && proc.ExitCode == 0,
			Session: firstNonEmpty(raw.Session, session),
			URL:     raw.URL,
			Error:   firstNonEmpty(raw.Reason, strings.TrimSpace(proc.Stderr)),
		}
	}
	return domain.ColabSessionURLResponseDTO{
		OK:      false,
		Session: session,
		Error:   firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab session url exited %d", proc.ExitCode)),
	}
}

// ColabStop executes an immediate 0-CU kill switch (single, orphans, or all).
// For Scope == "orphans", it invokes fibcolab stop --orphans once for the default
// lease store and once per confined lease file returned by artifacts.ListLeasePaths().
func (r *Runner) ColabStop(ctx context.Context, req domain.ColabStopRequestDTO) domain.ColabStopResponseDTO {
	baseArgs, err := buildColabStopBaseArgs(req)
	if err != nil {
		return emptyColabStopError(req.Scope, err.Error())
	}
	bin, useWSL, err := r.fibColabBin()
	if err != nil {
		return emptyColabStopError(req.Scope, err.Error())
	}
	mode := ProcessModeLocal
	if useWSL {
		mode = ProcessModeWSLSupervised
	}

	invocations, errs := r.expandColabStopInvocations(req.Scope, baseArgs, useWSL)
	allOK := len(errs) == 0
	stopped := []string{}
	seenStopped := make(map[string]bool)
	remaining := []domain.ColabSessionDTO{}

	for _, args := range invocations {
		ok, storeRemaining, errMsg := r.stopColabStore(ctx, bin, mode, args, &stopped, seenStopped)
		if len(storeRemaining) > 0 || ok {
			remaining = storeRemaining
		}
		if !ok {
			allOK = false
			errs = append(errs, errMsg)
		}
	}

	return domain.ColabStopResponseDTO{
		OK:                allOK,
		Scope:             req.Scope,
		Stopped:           stopped,
		RemainingSessions: remaining,
		Error:             strings.Join(errs, "; "),
	}
}

func emptyColabStopError(scope, errMsg string) domain.ColabStopResponseDTO {
	return domain.ColabStopResponseDTO{
		OK:                false,
		Scope:             scope,
		Stopped:           []string{},
		RemainingSessions: []domain.ColabSessionDTO{},
		Error:             errMsg,
	}
}

func buildColabStopBaseArgs(req domain.ColabStopRequestDTO) ([]string, error) {
	baseArgs := []string{"stop", "--json"}
	switch req.Scope {
	case "single":
		if err := domain.ValidateStopTarget(req.Session); err != nil {
			return nil, err
		}
		return append(baseArgs, "-s", req.Session), nil
	case "orphans":
		return append(baseArgs, "--orphans"), nil
	case "all":
		return append(baseArgs, "--all"), nil
	default:
		return nil, fmt.Errorf("scope must be single, orphans, or all")
	}
}

func (r *Runner) expandColabStopInvocations(scope string, baseArgs []string, useWSL bool) (invocations [][]string, preErrs []string) {
	invocations = [][]string{baseArgs}
	if scope != "orphans" || r.artifacts == nil {
		return invocations, nil
	}
	leasePaths, lErr := r.artifacts.ListLeasePaths()
	if lErr != nil {
		return invocations, []string{lErr.Error()}
	}
	for _, lp := range leasePaths {
		argPath := lp
		if useWSL {
			translated, tErr := r.toLinuxPathIfWindows(lp)
			if tErr != nil {
				preErrs = append(preErrs, tErr.Error())
				continue
			}
			argPath = translated
		}
		storeArgs := make([]string, len(baseArgs), len(baseArgs)+2)
		copy(storeArgs, baseArgs)
		storeArgs = append(storeArgs, "--lease-file", argPath)
		invocations = append(invocations, storeArgs)
	}
	return invocations, preErrs
}

func (r *Runner) stopColabStore(
	ctx context.Context,
	bin string,
	mode ProcessMode,
	args []string,
	stopped *[]string,
	seenStopped map[string]bool,
) (ok bool, remaining []domain.ColabSessionDTO, errMsg string) {
	proc := r.execFn(ctx, ProcessSpec{
		Bin:           bin,
		Args:          args,
		Mode:          mode,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
	})
	var raw rawColabSessionReport
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		for _, s := range raw.StoppedSessions {
			if !seenStopped[s] {
				seenStopped[s] = true
				*stopped = append(*stopped, s)
			}
		}
		remaining = mapColabSessions(raw.Sessions)
		if raw.OK && proc.ExitCode == 0 {
			return true, remaining, ""
		}
		structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
		code := NormalizeFailureCode(domain.EngineColab, proc.ExitCode, ctx.Err(), structured, proc.Stderr, raw.Reason, domain.ErrCodeRuntimeIO)
		return false, remaining, firstNonEmpty(raw.Reason, strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab stop failed (%s)", code))
	}
	structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
	code := NormalizeFailureCode(domain.EngineColab, proc.ExitCode, ctx.Err(), structured, proc.Stderr, errString(proc.Err), domain.ErrCodeRuntimeIO)
	return false, nil, firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibcolab stop exited %d (%s)", proc.ExitCode, code))
}

func emptyColabStatus(errMsg string) domain.ColabStatusDTO {
	return domain.ColabStatusDTO{
		OK:            false,
		AuthMode:      "adc",
		MissingScopes: []string{},
		Sessions:      []domain.ColabSessionDTO{},
		Orphans:       []domain.ColabSessionDTO{},
		Error:         errMsg,
	}
}

func mapColabSessions(in []rawColabSession) []domain.ColabSessionDTO {
	out := make([]domain.ColabSessionDTO, len(in))
	for i, s := range in {
		out[i] = domain.ColabSessionDTO{
			Name:     s.Name,
			Endpoint: s.Endpoint,
			Hardware: s.Hardware,
			Shape:    s.Shape,
			Variant:  s.Variant,
			Status:   s.Status,
			Orphan:   s.Orphan,
		}
	}
	return out
}

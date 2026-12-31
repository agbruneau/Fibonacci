package orchestrator

import (
	"context"
	"encoding/json"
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

// CrossVerifyRequest configures `fibcolab cross-verify <N>` (EF-COL-06, EF-P5-02).
type CrossVerifyRequest struct {
	N                  uint64
	Sequence           string // "fib" (default), "lucas", or "pair"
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
	RemoteFIBCVerify   bool
	PullFIBCPath       string
	MaxPullBytes       uint64
	CertOutPath        string
	ReportOutPath      string
	ExportNotebookPath string
}

// CrossVerify runs independent CPU (fibcalc) and GPU (fibtitan) engines on the
// same remote VM (Colab or SSH), compares TitanCert v1.1/v1.2 (zero .fibc disk
// by default, or 2-pass sequential .fibc verification when --remote-fibc-verify
// is set), re-verifies locally via host binaries, and guarantees teardown.
func (o *Orchestrator) CrossVerify(ctx context.Context, req CrossVerifyRequest) (*report.RunReport, error) {
	start := time.Now()
	sshMode := o.isSSH(req.Provider)
	norm, offPlan, bOut, err := prepareCrossVerifyPreFlight(req, sshMode)
	if err != nil {
		return nil, err
	}

	localStage, err := os.MkdirTemp("", "fibcolab-xver-*")
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create local staging dir: %w", err))
	}
	defer func() { _ = os.RemoveAll(localStage) }()

	// On Colab, build local Linux binaries BEFORE allocating any VM (0 CU).
	// On SSH, probe remote architecture first so TargetArch matches x86_64/aarch64.
	var linuxArts *bundle.LinuxArtifacts
	if !sshMode {
		linuxArts, err = o.BuildLinuxFn(ctx, o.RepoPaths, bundle.BuildLinuxOptions{
			StagingDir:   filepath.Join(localStage, "linux"),
			BuildCPU:     true,
			BuildGPU:     true,
			BuildEngines: norm.N > remoteprobe.R1AutoMaxIndex,
		})
		if err != nil {
			return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
		}
	}
	hostArts, err := o.BuildHostFn(ctx, o.RepoPaths, bundle.BuildHostOptions{
		StagingDir:    filepath.Join(localStage, "host"),
		BuildCPU:      true,
		BuildGPU:      true,
		ReusePrebuilt: true,
	})
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
	}
	if !sshMode {
		o.emitProgress("bundle", 1, 7, start)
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
	lease, err := o.acquireLease(ctx, AcquireLeaseOptions{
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
	})
	if err != nil {
		return nil, err
	}
	execTimeout := bOut.timeoutFor(lease.GPUTier)
	norm.Timeout = execTimeout
	runCtx, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()

	o.emitProvisionAndHook(lease, sshMode, 7, start)

	rep := newRunReport("cross-verify", "cross-verify", norm.N, offPlan, lease, norm.Precision, norm.ExportNotebookPath, bOut)
	execErr := o.executeCrossVerifyInLease(runCtx, lease, norm, linuxArts, hostArts, kp, localStage, sshMode, workDir, start, rep)
	return finalizeRunOutput(rep, lease, start, norm.ReportOutPath, execErr)
}

func prepareCrossVerifyPreFlight(req CrossVerifyRequest, sshMode bool) (CrossVerifyRequest, *remoteprobe.OfflinePlan, runBudgetOutcome, error) {
	norm := normalizeCrossVerifyDefaults(req, sshMode)
	seq, seqErr := remoteprobe.NormalizeSequence(norm.Sequence)
	if seqErr != nil {
		return norm, nil, runBudgetOutcome{}, WithExitCode(ExitUsage, seqErr)
	}
	norm.Sequence = seq
	norm.ResumeRunID = strings.TrimSpace(norm.ResumeRunID)
	if norm.ResumeRunID != "" {
		if err := validateResumeRunID(norm.ResumeRunID); err != nil {
			return norm, nil, runBudgetOutcome{}, err
		}
		norm.Resume = true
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

	budgetProxy := RunRequest{
		N:                norm.N,
		Sequence:         norm.Sequence,
		Mode:             "cross-verify",
		Provider:         norm.Provider,
		GPUTier:          tier,
		HighMem:          norm.HighMem,
		FallbackTier:     norm.FallbackTier,
		FallbackCPU:      norm.FallbackCPU,
		AllowUnmeasured:  norm.AllowUnmeasured,
		YesSpendCU:       norm.YesSpendCU,
		MaxCU:            norm.MaxCU,
		BurnRateOverride: norm.BurnRateOverride,
		YesSpendUSD:      norm.YesSpendUSD,
		HourlyRateUSD:    norm.HourlyRateUSD,
		MaxUSD:           norm.MaxUSD,
		Timeout:          norm.Timeout,
		TTL:              norm.TTL,
		KeepSession:      norm.KeepSession,
	}

	if !sshMode && tier == budget.TierBest {
		offPlan, bOut, bErr := prepareColabBestPreFlight(budgetProxy, norm.RemoteFIBCVerify)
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
		N:                norm.N,
		Sequence:         norm.Sequence,
		Provider:         provider,
		ProfileName:      profileName,
		Mode:             "cross-verify",
		RemoteFIBCVerify: norm.RemoteFIBCVerify,
		AllowUnmeasured:  norm.AllowUnmeasured,
		HighMem:          norm.HighMem,
	})
	if planErr != nil {
		return norm, nil, runBudgetOutcome{}, WithExitCode(ExitCodeOf(planErr), planErr)
	}

	bOut, err := checkRunBudget(budgetProxy, offPlan, sshMode, norm.RemoteFIBCVerify)
	if err != nil {
		return norm, nil, runBudgetOutcome{}, WithExitCode(ExitUsage, err)
	}
	if !sshMode {
		bOut.AllowA100StandardFallback = isA100StandardFeasible(norm.N, norm.Sequence, "cross-verify", norm.AllowUnmeasured, norm.RemoteFIBCVerify)
	}
	norm.Timeout = bOut.Timeout
	return norm, offPlan, bOut, nil
}

func normalizeCrossVerifyDefaults(req CrossVerifyRequest, sshMode bool) CrossVerifyRequest {
	norm := req
	if norm.Precision <= 0 {
		norm.Precision = 34
	}
	if norm.ChallengePrimes <= 0 {
		norm.ChallengePrimes = 32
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
	if sshMode && (norm.Checkpoint || norm.Resume || strings.TrimSpace(norm.ResumeRunID) != "") && norm.CheckpointPolicy == "" {
		norm.CheckpointPolicy = "auto"
	}
	return norm
}

func (o *Orchestrator) executeCrossVerifyInLease(
	ctx context.Context,
	lease *SessionLease,
	req CrossVerifyRequest,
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
	linuxArts, err = o.ensureCrossVerifyLinuxArtifacts(ctx, lease.SessionName, req, linuxArts, localStage, sshMode, workDir, rep)
	if err != nil {
		return err
	}
	if sshMode {
		o.emitProgress("bundle", 2, 7, start)
	}

	dp, vm, spillDir, ckptDir, err := o.prepareRemoteCrossVerifyEnv(ctx, lease, req, linuxArts, sshMode, workDir)
	if err != nil {
		return err
	}
	o.emitProgress("remote_build", 3, 7, start)
	o.recordSSHRuntimeMeta(sshMode, vm, &rep.IOBackendMode, &rep.RemoteArch)

	remoteSeed := lease.RemoteShmDir + "/ed25519.seed"
	remoteCPUCert := lease.RemoteShmDir + "/cpu.cert.json"
	remoteGPUCert := lease.RemoteShmDir + "/gpu.cert.json"
	if err := o.writeRemoteSecret(ctx, lease.SessionName, remoteSeed, kp.Seed); err != nil {
		clear(kp.Seed)
		return err
	}
	clear(kp.Seed)

	stagedFIBC := ""
	if req.PullFIBCPath != "" {
		stagedFIBC = filepath.Join(localStage, "pulled"+remoteBinExt(req.Sequence))
	}
	if err := o.runTwoPassCrossVerify(ctx, lease, dp, vm, req, spillDir, ckptDir, remoteSeed, remoteCPUCert, remoteGPUCert, stagedFIBC, start); err != nil {
		o.handleSSHRemoteFailure(ctx, lease, sshMode, req.Checkpoint || req.Resume || req.CheckpointPolicy != "", workDir)
		return err
	}

	localCPUCert := filepath.Join(localStage, "cpu.cert.json")
	localGPUCert := filepath.Join(localStage, "gpu.cert.json")
	if err := o.downloadAndPurgeCrossVerify(ctx, lease, remoteCPUCert, remoteGPUCert, localCPUCert, localGPUCert); err != nil {
		return err
	}
	rep.Transport = dp.Transport
	if err := o.finalizeCrossVerifyLocal(ctx, hostArts, localCPUCert, localGPUCert, stagedFIBC, kp.PubPath, req, rep); err != nil {
		return err
	}
	o.emitProgress("verify", 6, 7, start)
	return nil
}

func (o *Orchestrator) ensureCrossVerifyLinuxArtifacts(
	ctx context.Context,
	session string,
	req CrossVerifyRequest,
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
		BuildCPU:     true,
		BuildGPU:     true,
		BuildEngines: req.N > remoteprobe.R1AutoMaxIndex,
	})
	if bErr != nil {
		return nil, WithExitCode(exitCodeForOp(bErr, ExitRuntimeIO), bErr)
	}
	return arts, nil
}

func (o *Orchestrator) prepareRemoteCrossVerifyEnv(
	ctx context.Context,
	lease *SessionLease,
	req CrossVerifyRequest,
	linuxArts *bundle.LinuxArtifacts,
	sshMode bool,
	workDir string,
) (dp *deployedPaths, vm *remoteprobe.VMInfo, spillDir, ckptDir string, err error) {
	needNative := req.N > remoteprobe.R1AutoMaxIndex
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
	if vErr := o.validateAndBuildRemoteEngine(ctx, lease, dp, vm, req.N, req.Sequence, "cross-verify", linuxArts.EnginesTarGzPath, needNative, req.FallbackCPU, req.RemoteFIBCVerify, sshMode); vErr != nil {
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

func (o *Orchestrator) downloadAndPurgeCrossVerify(ctx context.Context, lease *SessionLease, remoteCPUCert, remoteGPUCert, localCPUCert, localGPUCert string) error {
	if err := o.Client.Download(ctx, lease.SessionName, remoteCPUCert, localCPUCert, remoteprobe.DefaultMaxCertBytes); err != nil {
		return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("download CPU cert: %w", err))
	}
	if err := o.Client.Download(ctx, lease.SessionName, remoteGPUCert, localGPUCert, remoteprobe.DefaultMaxCertBytes); err != nil {
		return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("download GPU cert: %w", err))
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

func (o *Orchestrator) runTwoPassCrossVerify(
	ctx context.Context,
	lease *SessionLease,
	dp *deployedPaths,
	vm *remoteprobe.VMInfo,
	req CrossVerifyRequest,
	spillDir, ckptDir, remoteSeed, remoteCPUCert, remoteGPUCert, stagedFIBC string,
	start time.Time,
) error {
	// Pass 1: CPU (fibcalc).
	binExt := remoteBinExt(req.Sequence)
	remoteCPUFIBC := ""
	if req.RemoteFIBCVerify {
		remoteCPUFIBC = lease.RemoteTmpDir + "/cpu" + binExt
	}
	cpuRunReq := RunRequest{
		N:               req.N,
		Sequence:        req.Sequence,
		Mode:            "cpu",
		Precision:       req.Precision,
		ChallengePrimes: req.ChallengePrimes,
		MerkleChunk:     req.MerkleChunk,
		CPUAlgo:         req.CPUAlgo,
		Timeout:         req.Timeout,
	}
	if err := o.invokeRemoteFibcalc(ctx, lease, dp, vm, cpuRunReq, remoteCPUCert, remoteSeed, remoteCPUFIBC); err != nil {
		return err
	}
	o.emitProgress("remote_cpu", 4, 7, start)

	var cpuVer *fibtitanVerifyJSON
	if req.RemoteFIBCVerify {
		ver, vErr := o.verifyRemoteFIBCAndUnlink(ctx, lease.SessionName, dp, remoteCPUFIBC, req.ChallengePrimes, req.MerkleChunk, true)
		if vErr != nil {
			return vErr
		}
		cpuVer = ver
	}

	// Pass 2: GPU (fibtitan).
	remoteGPUFIBC := ""
	if req.RemoteFIBCVerify || req.PullFIBCPath != "" {
		remoteGPUFIBC = lease.RemoteTmpDir + "/gpu" + binExt
	}
	gpuRunReq := RunRequest{
		N:                req.N,
		Sequence:         req.Sequence,
		Mode:             "gpu",
		Precision:        req.Precision,
		ChallengePrimes:  req.ChallengePrimes,
		MerkleChunk:      req.MerkleChunk,
		Checkpoint:       req.Checkpoint,
		CheckpointPolicy: req.CheckpointPolicy,
		Resume:           req.Resume,
		ResumeRunID:      req.ResumeRunID,
		Timeout:          req.Timeout,
	}
	if err := o.invokeRemoteFibtitan(ctx, lease, dp, gpuRunReq, spillDir, ckptDir, remoteGPUCert, remoteSeed, remoteGPUFIBC); err != nil {
		return err
	}
	o.emitProgress("remote_gpu", 5, 7, start)

	if req.RemoteFIBCVerify {
		gpuVer, vErr := o.verifyRemoteFIBCAndUnlink(ctx, lease.SessionName, dp, remoteGPUFIBC, req.ChallengePrimes, req.MerkleChunk, false)
		if vErr != nil {
			return vErr
		}
		if dErr := verifyRemoteCrossVerifyDigests(req.Sequence, cpuVer, gpuVer); dErr != nil {
			return dErr
		}
	}
	if stagedFIBC != "" && remoteGPUFIBC != "" {
		if err := o.Client.Download(ctx, lease.SessionName, remoteGPUFIBC, stagedFIBC, clampUint64ToInt64(req.MaxPullBytes)); err != nil {
			return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("download remote binary artifact: %w", err))
		}
	}
	if remoteGPUFIBC != "" {
		_, tr, _ := o.execRemote(ctx, lease.SessionName, []string{"rm", "-f", remoteGPUFIBC}, dp.Transport)
		dp.Transport = tr
	}
	return nil
}

func verifyRemoteCrossVerifyDigests(sequence string, cpuVer, gpuVer *fibtitanVerifyJSON) error {
	if sequence != remoteprobe.SequenceLucas {
		if cpuVer.FIBCSHA256 == "" || !strings.EqualFold(cpuVer.FIBCSHA256, gpuVer.FIBCSHA256) {
			return WithExitCode(ExitVerifyFail, fmt.Errorf("remote .fibc SHA-256 mismatch: cpu=%s gpu=%s", cpuVer.FIBCSHA256, gpuVer.FIBCSHA256))
		}
	}
	if sequence == remoteprobe.SequenceLucas || sequence == remoteprobe.SequencePair {
		if cpuVer.LUCCSHA256 == "" || !strings.EqualFold(cpuVer.LUCCSHA256, gpuVer.LUCCSHA256) {
			return WithExitCode(ExitVerifyFail, fmt.Errorf("remote .lucc SHA-256 mismatch: cpu=%s gpu=%s", cpuVer.LUCCSHA256, gpuVer.LUCCSHA256))
		}
		if cpuVer.LucasIdentityOK == nil || !*cpuVer.LucasIdentityOK || gpuVer.LucasIdentityOK == nil || !*gpuVer.LucasIdentityOK {
			return WithExitCode(ExitVerifyFail, fmt.Errorf("remote .lucc verify did not confirm lucas_identity_ok=true"))
		}
	}
	return nil
}

func (o *Orchestrator) verifyRemoteFIBCAndUnlink(
	ctx context.Context,
	session string,
	dp *deployedPaths,
	remoteFIBC string,
	challengePrimes int,
	merkleChunk string,
	unlinkAfter bool,
) (*fibtitanVerifyJSON, error) {
	args := []string{
		dp.FibtitanPath, "verify", remoteFIBC,
		"--challenge-primes", strconv.Itoa(challengePrimes),
		"--json",
	}
	if merkleChunk != "" && merkleChunk != "0" {
		args = append(args, "--merkle-chunk", merkleChunk)
	}
	res, tr, err := o.execRemote(ctx, session, args, dp.Transport)
	dp.Transport = tr
	if unlinkAfter {
		_, tr2, _ := o.execRemote(ctx, session, []string{"rm", "-f", remoteFIBC}, dp.Transport)
		dp.Transport = tr2
	}
	if err != nil {
		return nil, WithExitCode(ExitCodeOf(err), err)
	}
	if res.ExitCode != 0 {
		return nil, remoteCommandError("fibtitan", res.ExitCode, res.Stderr)
	}
	var ver fibtitanVerifyJSON
	if jErr := json.Unmarshal([]byte(colabcli.StripColabBanners(res.Stdout)), &ver); jErr != nil {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("parse remote fibtitan verify JSON: %w", jErr))
	}
	if !ver.Verified || ver.Status != "VERIFIED_END_TO_END" {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("remote binary verify failed: status=%s", ver.Status))
	}
	return &ver, nil
}

func loadCrossVerifyCertPair(localCPUCert, localGPUCert string) (cpuCert, gpuCert *report.NativeTitanCertificate, gpuBytes []byte, err error) {
	cpuBytes, err := readBoundedFile(localCPUCert, remoteprobe.DefaultMaxCertBytes)
	if err != nil {
		return nil, nil, nil, WithExitCode(ExitVerifyFail, fmt.Errorf("read CPU cert: %w", err))
	}
	gpuBytes, err = readBoundedFile(localGPUCert, remoteprobe.DefaultMaxCertBytes)
	if err != nil {
		return nil, nil, nil, WithExitCode(ExitVerifyFail, fmt.Errorf("read GPU cert: %w", err))
	}
	cpuCert, err = report.ParseNativeTitanCertificate(cpuBytes)
	if err != nil {
		return nil, nil, nil, WithExitCode(ExitVerifyFail, err)
	}
	gpuCert, err = report.ParseNativeTitanCertificate(gpuBytes)
	if err != nil {
		return nil, nil, nil, WithExitCode(ExitVerifyFail, err)
	}
	return cpuCert, gpuCert, gpuBytes, nil
}

func (o *Orchestrator) finalizeCrossVerifyLocal(
	ctx context.Context,
	hostArts *bundle.HostArtifacts,
	localCPUCert, localGPUCert, stagedFIBC, localPub string,
	req CrossVerifyRequest,
	rep *report.RunReport,
) error {
	cpuCert, gpuCert, gpuBytes, err := loadCrossVerifyCertPair(localCPUCert, localGPUCert)
	if err != nil {
		return err
	}
	if idErr := verifyCertIdentity(cpuCert, req.N, req.Sequence); idErr != nil {
		return fmt.Errorf("CPU %w", idErr)
	}
	if idErr := verifyCertIdentity(gpuCert, req.N, req.Sequence); idErr != nil {
		return fmt.Errorf("GPU %w", idErr)
	}

	cpuVer, err := o.verifyLocalCert(ctx, hostArts.FibtitanPath, localCPUCert, localPub)
	if err != nil {
		return err
	}
	gpuVer, err := o.verifyLocalCert(ctx, hostArts.FibtitanPath, localGPUCert, localPub)
	if err != nil {
		return err
	}

	cmpRC, cmpErr := o.compareLocalCerts(ctx, hostArts.FibcalcPath, localCPUCert, localGPUCert, localPub)
	cpuSum := certToSummary(cpuCert, cpuVer.Status, cpuVer.Ed25519Verified)
	gpuSum := certToSummary(gpuCert, gpuVer.Status, gpuVer.Ed25519Verified)
	cmp := report.CompareEngineSummaries(cpuSum, gpuSum, req.RemoteFIBCVerify)
	cmp.CompareCertExitCode = cmpRC

	populateCrossVerifyReport(rep, cpuSum, gpuSum, gpuCert, &cmp, cpuVer.Ed25519Verified && gpuVer.Ed25519Verified, gpuVer.Status)
	if cmpErr != nil {
		return cmpErr
	}
	if !cmp.Match {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("CPU vs GPU certificate mismatch (%d diff(s))", len(cmp.Diffs)))
	}

	rep.ProofStatus = report.ProofRemoteDualEngine
	if req.PullFIBCPath != "" && stagedFIBC != "" {
		if fErr := o.verifyPulledCrossVerifyFIBC(ctx, hostArts.FibtitanPath, req, stagedFIBC, gpuCert, rep); fErr != nil {
			return fErr
		}
	}
	if req.CertOutPath != "" {
		if wErr := report.WriteBytesAtomic(req.CertOutPath, gpuBytes, 0o600); wErr != nil {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("write --cert-out: %w", wErr))
		}
		rep.CertPath = req.CertOutPath
	}
	return nil
}

func populateCrossVerifyReport(
	rep *report.RunReport,
	cpuSum, gpuSum *report.EngineRunSummary,
	gpuCert *report.NativeTitanCertificate,
	cmp *report.CrossVerifyComparison,
	edVerified bool,
	localStatus string,
) {
	rep.CPU = cpuSum
	rep.GPU = gpuSum
	rep.Comparison = cmp
	applyCertFieldsToRunReport(rep, gpuCert, edVerified, localStatus)
}

func (o *Orchestrator) verifyPulledCrossVerifyFIBC(
	ctx context.Context,
	localFibtitan string,
	req CrossVerifyRequest,
	stagedFIBC string,
	gpuCert *report.NativeTitanCertificate,
	rep *report.RunReport,
) error {
	expRoot := expectedPulledMerkleRoot(req.Sequence, gpuCert)
	fVer, fErr := o.verifyLocalFIBC(ctx, localFibtitan, stagedFIBC, req.ChallengePrimes, req.MerkleChunk, expRoot)
	if fErr != nil {
		return fErr
	}
	if hErr := verifyPulledArtifactHashes(req.Sequence, fVer, gpuCert); hErr != nil {
		return hErr
	}
	if pErr := publishStagedFileAtomic(stagedFIBC, req.PullFIBCPath, clampUint64ToInt64(req.MaxPullBytes)); pErr != nil {
		return pErr
	}
	rep.PulledFIBCPath = req.PullFIBCPath
	rep.LocalVerifyStatus = fVer.Status
	rep.ProofStatus = report.ProofLocalFIBCVerified
	return nil
}

package orchestrator

import (
	"context"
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
	Mode               string // "gpu" or "cpu"
	GPUTier            string
	HighMem            bool
	FallbackTier       bool
	FallbackCPU        bool
	AllowUnmeasured    bool
	YesSpendCU         bool
	MaxCU              float64
	BurnRateOverride   float64
	Timeout            time.Duration
	TTL                time.Duration
	SessionName        string
	KeepSession        bool
	Precision          int
	ChallengePrimes    int
	MerkleChunk        string
	CPUAlgo            string
	Checkpoint         bool
	PullFIBCPath       string
	MaxPullBytes       uint64
	CertOutPath        string
	ReportOutPath      string
	ExportNotebookPath string
}

// Run orchestrates a single-engine remote computation (`gpu` or `cpu`) with
// local 0-CU pre-flight checks, ephemeral Ed25519 signing, local verification,
// and guaranteed remote cleanup + VM teardown (EF-COL-05).
func (o *Orchestrator) Run(ctx context.Context, req RunRequest) (*report.RunReport, error) {
	start := time.Now()
	norm, offPlan, bRes, err := prepareRunPreFlight(req)
	if err != nil {
		return nil, err
	}

	localStage, err := os.MkdirTemp("", "fibcolab-run-*")
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create local staging dir: %w", err))
	}
	defer func() { _ = os.RemoveAll(localStage) }()

	// Build local Linux and host binaries BEFORE allocating any Colab VM (0 CU).
	linuxArts, err := o.BuildLinuxFn(ctx, o.RepoPaths, bundle.BuildLinuxOptions{
		StagingDir:   filepath.Join(localStage, "linux"),
		BuildCPU:     norm.Mode == "cpu",
		BuildGPU:     norm.Mode == "gpu",
		BuildEngines: norm.Mode == "gpu" && norm.N > remoteprobe.R1AutoMaxIndex,
	})
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, err)
	}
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

	runCtx, cancel := context.WithTimeout(ctx, bRes.Timeout)
	defer cancel()

	lease, err := o.acquireLease(runCtx, AcquireLeaseOptions{
		SessionName:   norm.SessionName,
		GPUTier:       bRes.GPUTier,
		HighMem:       norm.HighMem,
		FallbackTier:  norm.FallbackTier,
		KeepSession:   norm.KeepSession,
		ReuseExisting: norm.SessionName != "",
		TTL:           norm.TTL,
		ExportPath:    norm.ExportNotebookPath,
	})
	if err != nil {
		return nil, err
	}

	rep := &report.RunReport{
		Command:            "run",
		Mode:               norm.Mode,
		N:                  norm.N,
		Bitlen:             offPlan.Bitlen,
		Limbs:              offPlan.Limbs,
		ResultBytes:        offPlan.ResultBytes,
		Session:            lease.SessionName,
		Endpoint:           lease.Endpoint,
		GPUTier:            lease.GPUTier,
		Transport:          "ssh",
		ProofStatus:        report.ProofNone,
		SciPrecision:       norm.Precision,
		EstimatedMaxCU:     bRes.EstimatedMaxCU,
		NotebookExportPath: norm.ExportNotebookPath,
	}

	execErr := o.executeRunInLease(runCtx, lease, norm, linuxArts, hostArts, kp, localStage, rep)
	rep.SessionStopped = lease.Stopped
	rep.RemotePurged = lease.Purged
	rep.ElapsedMS = uint64(max(int64(0), time.Since(start).Milliseconds()))
	if execErr != nil {
		rep.OK = false
		rep.Reason = execErr.Error()
		return rep, execErr
	}
	rep.OK = true
	if norm.ReportOutPath != "" {
		if wErr := report.WriteJSONAtomic(norm.ReportOutPath, rep); wErr != nil {
			return rep, WithExitCode(ExitRuntimeIO, fmt.Errorf("write --report-out: %w", wErr))
		}
	}
	return rep, nil
}

func prepareRunPreFlight(req RunRequest) (RunRequest, *remoteprobe.OfflinePlan, budget.CheckResult, error) {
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

	if norm.PullFIBCPath != "" {
		fibcBytes := remoteprobe.EstimateFIBCBytes(norm.N)
		if fibcBytes > norm.MaxPullBytes {
			return norm, nil, budget.CheckResult{}, WithExitCode(ExitUsage, fmt.Errorf(
				"F(%d) .fibc size (%d bytes) exceeds --max-pull-bytes (%d bytes)", norm.N, fibcBytes, norm.MaxPullBytes))
		}
	}

	tier, err := budget.ValidateGPUTier(norm.GPUTier)
	if err != nil {
		return norm, nil, budget.CheckResult{}, WithExitCode(ExitUsage, err)
	}
	norm.GPUTier = tier

	offPlan, planErr := remoteprobe.PlanOffline(remoteprobe.OfflinePlanRequest{
		N:               norm.N,
		ProfileName:     profileForTier(tier),
		Mode:            norm.Mode,
		AllowUnmeasured: norm.AllowUnmeasured,
		HighMem:         norm.HighMem,
	})
	if planErr != nil {
		return norm, nil, budget.CheckResult{}, WithExitCode(ExitCodeOf(planErr), planErr)
	}

	timeout := norm.Timeout
	if timeout <= 0 {
		timeout = budget.DeriveTimeout(
			clampedSecondsToDuration(offPlan.EstimatedRunSec),
			clampedSecondsToDuration(offPlan.EstimatedBuildS),
			false,
		)
	}
	bRes, err := budget.Check(budget.CheckRequest{
		YesSpendCU:       norm.YesSpendCU,
		GPUTier:          tier,
		MaxCU:            norm.MaxCU,
		BurnRateOverride: norm.BurnRateOverride,
		Timeout:          timeout,
	})
	if err != nil {
		return norm, nil, budget.CheckResult{}, WithExitCode(ExitUsage, err)
	}
	norm.Timeout = bRes.Timeout
	return norm, offPlan, bRes, nil
}

func (o *Orchestrator) executeRunInLease(
	ctx context.Context,
	lease *SessionLease,
	req RunRequest,
	linuxArts *bundle.LinuxArtifacts,
	hostArts *bundle.HostArtifacts,
	kp *ephemeralEd25519,
	localStage string,
	rep *report.RunReport,
) error {
	defer lease.Release()

	spillDir := lease.RemoteTmpDir + "/spill"
	dp, vm, err := o.prepareRemoteRunEnv(ctx, lease, req, linuxArts, spillDir)
	if err != nil {
		return err
	}

	remoteSeed := lease.RemoteShmDir + "/ed25519.seed"
	remoteCert := lease.RemoteShmDir + "/result.cert.json"
	remoteFIBC := ""
	if req.PullFIBCPath != "" {
		remoteFIBC = lease.RemoteTmpDir + "/result.fibc"
	}
	if err := o.writeRemoteSecret(ctx, lease.SessionName, remoteSeed, kp.Seed); err != nil {
		return err
	}

	if err := o.executeRemoteEngineForRun(ctx, lease, dp, vm, req, spillDir, remoteCert, remoteSeed, remoteFIBC); err != nil {
		o.shredRemoteDir(ctx, lease.SessionName, lease.RemoteShmDir)
		return err
	}

	localCert := filepath.Join(localStage, "result.cert.json")
	if err := o.downloadAndPurgeRun(ctx, lease, remoteCert, localCert, remoteFIBC, req, rep); err != nil {
		return err
	}
	rep.Transport = dp.Transport
	return o.finalizeLocalRunVerification(ctx, hostArts.FibtitanPath, localCert, kp.PubPath, req, rep)
}

func (o *Orchestrator) prepareRemoteRunEnv(
	ctx context.Context,
	lease *SessionLease,
	req RunRequest,
	linuxArts *bundle.LinuxArtifacts,
	spillDir string,
) (*deployedPaths, *remoteprobe.VMInfo, error) {
	needNative := req.Mode == "gpu" && req.N > remoteprobe.R1AutoMaxIndex
	preferCUDA := req.Mode == "gpu" && lease.GPUTier != "none"

	dp, err := o.deployAndBuild(ctx, lease.SessionName, linuxArts, nil, false, false, false, "ssh")
	if err != nil {
		return nil, nil, err
	}
	vm, err := o.probeVMInfo(ctx, lease.SessionName, dp.FibtitanPath, spillDir, req.N, &dp.Transport)
	if err != nil {
		return nil, nil, err
	}
	if vErr := remoteprobe.ValidateVMForMode(vm, req.N, req.Mode, needNative, preferCUDA && !req.FallbackCPU, false); vErr != nil {
		return nil, nil, WithExitCode(ExitRuntimeIO, vErr)
	}
	if needNative {
		built, bErr := o.buildRemoteNativeWorker(ctx, lease.SessionName, linuxArts.EnginesTarGzPath, dp, vm, preferCUDA, req.FallbackCPU)
		if bErr != nil {
			return nil, nil, bErr
		}
		dp.EngineBuilt = built
	}
	_, tr, mErr := o.execRemote(ctx, lease.SessionName, []string{"mkdir", "-p", spillDir}, dp.Transport)
	if mErr != nil {
		return nil, nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create remote spill dir: %w", mErr))
	}
	dp.Transport = tr
	return dp, vm, nil
}

func (o *Orchestrator) executeRemoteEngineForRun(
	ctx context.Context,
	lease *SessionLease,
	dp *deployedPaths,
	vm *remoteprobe.VMInfo,
	req RunRequest,
	spillDir, remoteCert, remoteSeed, remoteFIBC string,
) error {
	if req.Mode == "gpu" {
		return o.invokeRemoteFibtitan(ctx, lease, dp, req, spillDir, remoteCert, remoteSeed, remoteFIBC)
	}
	return o.invokeRemoteFibcalc(ctx, lease, dp, vm, req, remoteCert, remoteSeed, remoteFIBC)
}

func (o *Orchestrator) downloadAndPurgeRun(
	ctx context.Context,
	lease *SessionLease,
	remoteCert, localCert, remoteFIBC string,
	req RunRequest,
	rep *report.RunReport,
) error {
	if err := o.Client.Download(ctx, lease.SessionName, remoteCert, localCert, remoteprobe.DefaultMaxCertBytes); err != nil {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("download remote certificate: %w", err))
	}
	if remoteFIBC != "" {
		if err := o.Client.Download(ctx, lease.SessionName, remoteFIBC, req.PullFIBCPath, clampUint64ToInt64(req.MaxPullBytes)); err != nil {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("download remote .fibc: %w", err))
		}
		rep.PulledFIBCPath = req.PullFIBCPath
	}
	resp, pErr := o.Client.RunExec(ctx, lease.SessionName, colabcli.AgentSpec{
		Op:        "purge",
		ShredDirs: []string{lease.RemoteShmDir},
		Dirs:      []string{lease.RemoteTmpDir},
	})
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
	spillDir, remoteCert, remoteSeed, remoteFIBC string,
) error {
	engine := "auto"
	if req.N > remoteprobe.R1AutoMaxIndex && dp.EngineBuilt != "" {
		engine = dp.EngineBuilt
	}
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
		"--timeout", req.Timeout.String(),
		"--json",
	}
	if remoteFIBC != "" {
		// finalizeAndValidateCommand rejects -o + --format sci; omit --format so -o *.fibc implies bin.
		args = append(args, "-o", remoteFIBC)
	} else {
		args = append(args, "--format", "sci")
	}
	if req.Checkpoint {
		args = append(args, "--checkpoint-dir", lease.RemoteTmpDir+"/ckpt")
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
	args := []string{
		dp.FibcalcPath,
		"-n", strconv.FormatUint(req.N, 10),
		"-algo", req.CPUAlgo,
		"-precision", strconv.Itoa(req.Precision),
		"-challenge-primes", strconv.Itoa(req.ChallengePrimes),
		"-merkle-chunk", req.MerkleChunk,
		"-cert-out", remoteCert,
		"-sign-key", remoteSeed,
		"-timeout", req.Timeout.String(),
		"-q", "-machine",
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
	localFibtitan, localCert, localPub string,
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
	rep.Sci = cert.Sci
	rep.SciPrecision = cert.SciPrecision
	rep.FIBCSHA256 = cert.FIBCSHA256
	rep.BoundarySHA256 = cert.BoundarySHA256
	rep.MerkleChunkBytes = cert.MerkleChunkBytes
	rep.MerkleRootSHA256 = cert.MerkleRootSHA256
	rep.Ed25519Verified = ver.Ed25519Verified
	rep.LocalVerifyStatus = ver.Status
	rep.ProofStatus = report.ProofRemoteCertConsistent

	if req.PullFIBCPath != "" {
		fVer, fErr := o.verifyLocalFIBC(ctx, localFibtitan, req.PullFIBCPath, req.ChallengePrimes, req.MerkleChunk, cert.MerkleRootSHA256)
		if fErr != nil {
			return fErr
		}
		if !strings.EqualFold(fVer.FIBCSHA256, cert.FIBCSHA256) {
			return WithExitCode(ExitVerifyFail, fmt.Errorf("pulled .fibc sha256 %s != cert sha256 %s", fVer.FIBCSHA256, cert.FIBCSHA256))
		}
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
	case "H100":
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

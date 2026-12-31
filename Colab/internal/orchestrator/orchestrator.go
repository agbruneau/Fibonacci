package orchestrator

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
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
	// ProviderColab selects the default Google Colab transport via google-colab-cli.
	ProviderColab = "colab"
	// ProviderSSH selects the opt-in generic hardened OpenSSH transport (P5).
	ProviderSSH = "ssh"

	maxResumeDiscoveryCandidates = 32
)

// LocalExecFunc executes a compiled local host binary (fibtitan or fibcalc).
type LocalExecFunc func(ctx context.Context, bin string, args []string) (stdout, stderr string, rc int, err error)

// Config configures an Orchestrator instance.
type Config struct {
	Client         colabcli.Client
	LeaseStore     *colabcli.LeaseStore
	RepoPaths      bundle.RepoPaths
	Provider       string
	RemoteWorkDir  string
	SSHHost        string
	AuthMode       string
	ConfigPath     string
	EphemeralState bool
	LocalRunner    LocalExecFunc
	BuildLinuxFn   func(context.Context, bundle.RepoPaths, bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error)
	BuildHostFn    func(context.Context, bundle.RepoPaths, bundle.BuildHostOptions) (*bundle.HostArtifacts, error)
	Stderr         io.Writer
	Quiet          bool
	ProgressStderr bool
}

// Orchestrator executes FibColab workflows using an injectable colabcli.Client.
type Orchestrator struct {
	Client         colabcli.Client
	LeaseStore     *colabcli.LeaseStore
	RepoPaths      bundle.RepoPaths
	Provider       string
	RemoteWorkDir  string
	SSHHost        string
	AuthMode       string
	ConfigPath     string
	EphemeralState bool
	LocalRunner    LocalExecFunc
	BuildLinuxFn   func(context.Context, bundle.RepoPaths, bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error)
	BuildHostFn    func(context.Context, bundle.RepoPaths, bundle.BuildHostOptions) (*bundle.HostArtifacts, error)
	Stderr         io.Writer
	Quiet          bool
	ProgressStderr bool
}

// DefaultConfig configures NewDefault for production CLI execution.
type DefaultConfig struct {
	Provider       string
	SSHBin         string
	SSHHost        string
	SSHPort        int
	SSHUser        string
	SSHKeyPath     string
	SSHKnownHosts  string
	RemoteWorkDir  string
	AuthMode       string
	LeaseFile      string
	EphemeralState bool
	RepoStartDir   string
	Stderr         io.Writer
	Quiet          bool
	ProgressStderr bool
}

// NewDefault wires a real WSLClient (provider=colab) or hardened SSHClient
// (provider=ssh), persistent LeaseStore, and resolved sibling CPU/ & GPU/ paths
// without exposing colabcli/bundle to internal/cli.
func NewDefault(ctx context.Context, cfg DefaultConfig) (*Orchestrator, error) {
	provider := normalizeProvider(cfg.Provider)
	if provider == "" {
		return nil, WithExitCode(ExitUsage, fmt.Errorf("unsupported --provider %q (allowed: colab, ssh)", cfg.Provider))
	}
	leaseStore, err := colabcli.NewLeaseStore(cfg.LeaseFile)
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("open lease store: %w", err))
	}
	paths, _ := bundle.ResolveRepoPaths(cfg.RepoStartDir)

	if provider == ProviderSSH {
		sshClient, sErr := colabcli.NewSSHClient(colabcli.SSHClientConfig{
			SSHBin:        cfg.SSHBin,
			Host:          cfg.SSHHost,
			Port:          cfg.SSHPort,
			User:          cfg.SSHUser,
			KeyPath:       cfg.SSHKeyPath,
			KnownHosts:    cfg.SSHKnownHosts,
			RemoteWorkDir: cfg.RemoteWorkDir,
			LeaseStore:    leaseStore,
		})
		if sErr != nil {
			return nil, WithExitCode(ExitCodeOf(sErr), sErr)
		}
		return New(Config{
			Client:         sshClient,
			LeaseStore:     leaseStore,
			RepoPaths:      paths,
			Provider:       ProviderSSH,
			RemoteWorkDir:  sshClient.RemoteWorkDir(),
			SSHHost:        sshClient.Host(),
			Stderr:         cfg.Stderr,
			Quiet:          cfg.Quiet,
			ProgressStderr: cfg.ProgressStderr,
		}), nil
	}

	authMode := cfg.AuthMode
	if authMode == "" {
		authMode = "adc"
	}
	stateDir, sErr := colabcli.ResolvePrivateStateDir(ctx, "", nil)
	if sErr != nil {
		return nil, WithExitCode(ExitRuntimeIO, sErr)
	}
	configPath := stateDir + "/fibcolab-state.json"
	if cfg.EphemeralState {
		configPath = stateDir + "/fibcolab-" + GenerateRunID() + ".json"
	}
	client, err := colabcli.NewWSLClient(ctx, colabcli.WSLClientConfig{
		AuthMode:   authMode,
		ConfigPath: configPath,
	})
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, err)
	}
	return New(Config{
		Client:         client,
		LeaseStore:     leaseStore,
		RepoPaths:      paths,
		Provider:       ProviderColab,
		AuthMode:       authMode,
		ConfigPath:     configPath,
		EphemeralState: cfg.EphemeralState,
		Stderr:         cfg.Stderr,
		Quiet:          cfg.Quiet,
		ProgressStderr: cfg.ProgressStderr,
	}), nil
}

// New constructs an Orchestrator with safe defaults.
func New(cfg Config) *Orchestrator {
	provider := normalizeProvider(cfg.Provider)
	if provider == "" {
		provider = ProviderColab
	}
	workDir := strings.TrimRight(strings.TrimSpace(cfg.RemoteWorkDir), "/")
	if provider == ProviderSSH && workDir == "" {
		workDir = colabcli.DefaultRemoteWorkDir
	}
	authMode := cfg.AuthMode
	if authMode == "" {
		authMode = "adc"
	}
	localRunner := cfg.LocalRunner
	if localRunner == nil {
		localRunner = defaultLocalExec
	}
	buildLinux := cfg.BuildLinuxFn
	if buildLinux == nil {
		buildLinux = bundle.BuildLocalLinuxArtifacts
	}
	buildHost := cfg.BuildHostFn
	if buildHost == nil {
		buildHost = bundle.BuildLocalHostArtifacts
	}
	stderr := cfg.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	return &Orchestrator{
		Client:         cfg.Client,
		LeaseStore:     cfg.LeaseStore,
		RepoPaths:      cfg.RepoPaths,
		Provider:       provider,
		RemoteWorkDir:  workDir,
		SSHHost:        strings.TrimSpace(cfg.SSHHost),
		AuthMode:       authMode,
		ConfigPath:     cfg.ConfigPath,
		EphemeralState: cfg.EphemeralState,
		LocalRunner:    localRunner,
		BuildLinuxFn:   buildLinux,
		BuildHostFn:    buildHost,
		Stderr:         stderr,
		Quiet:          cfg.Quiet,
		ProgressStderr: cfg.ProgressStderr,
	}
}

func normalizeProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ProviderColab:
		return ProviderColab
	case ProviderSSH:
		return ProviderSSH
	default:
		return ""
	}
}

func isSSHProvider(raw string) bool {
	return strings.EqualFold(strings.TrimSpace(raw), ProviderSSH)
}

func (o *Orchestrator) isSSH(reqProvider string) bool {
	if strings.TrimSpace(reqProvider) != "" {
		return isSSHProvider(reqProvider)
	}
	return o.Provider == ProviderSSH
}

func (o *Orchestrator) remoteWorkDir(reqWorkDir string) string {
	if w := strings.TrimRight(strings.TrimSpace(reqWorkDir), "/"); w != "" {
		return w
	}
	if o.RemoteWorkDir != "" {
		return o.RemoteWorkDir
	}
	return colabcli.DefaultRemoteWorkDir
}

func (o *Orchestrator) remoteCacheBase(sshMode bool, workDir string) string {
	if sshMode {
		return o.remoteWorkDir(workDir) + "/cache"
	}
	return "/content/fibcolab/cache"
}

func shortDigestKey(primary, fallback string) string {
	key := strings.TrimSpace(primary)
	if key == "" {
		key = strings.TrimSpace(fallback)
	}
	if key == "" {
		return "default"
	}
	if len(key) > 16 {
		return key[:16]
	}
	return key
}

func buildAgentSpecWithDeadline(ctx context.Context, spec colabcli.AgentSpec) colabcli.AgentSpec {
	if spec.Nonce == "" {
		spec.Nonce = colabcli.GenerateAgentNonce()
	}
	if spec.TimeoutSec == 0 {
		if deadline, ok := ctx.Deadline(); ok {
			rem := int(math.Ceil(time.Until(deadline).Seconds()))
			if rem < 1 {
				rem = 1
			}
			const maxAgentTimeoutSec = 24 * 60 * 60
			if rem > maxAgentTimeoutSec {
				rem = maxAgentTimeoutSec
			}
			spec.TimeoutSec = rem
		}
	}
	return spec
}

func remainingTimeout(ctx context.Context, fallback time.Duration) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem < time.Second {
			return time.Second
		}
		if fallback <= 0 || rem < fallback {
			return rem.Truncate(time.Second)
		}
	}
	if fallback <= 0 {
		return time.Minute
	}
	return fallback
}

func (o *Orchestrator) probeRemoteArchAndGoArch(ctx context.Context, session, workDir string) (remoteArch, goArch string, err error) {
	extra, err := o.probeExtraVM(ctx, session, workDir)
	if err != nil {
		return "", "", err
	}
	arch := strings.TrimSpace(extra.Arch)
	if arch == "" {
		res, _, uErr := o.execRemote(ctx, session, []string{"uname", "-m"}, "ssh")
		if uErr == nil && res != nil && res.ExitCode == 0 {
			arch = strings.TrimSpace(res.Stdout)
		}
	}
	goArch, gErr := bundle.GoArchFromUname(arch)
	if gErr != nil {
		return arch, "", WithExitCode(ExitUsage, gErr)
	}
	return arch, goArch, nil
}

func (o *Orchestrator) logIOBackend(vm *remoteprobe.VMInfo) string {
	mode := remoteprobe.ResolveIOBackendMode(vm)
	if mode != "" {
		o.logf("info: remote I/O backend mode: %s\n", mode)
	}
	if warn := remoteprobe.IOBackendWarning(vm); warn != "" {
		o.logf("warn: %s\n", warn)
	}
	return mode
}

func (o *Orchestrator) logf(format string, args ...any) {
	if o.Quiet || o.Stderr == nil {
		return
	}
	_, _ = fmt.Fprintf(o.Stderr, format, args...)
}

func (o *Orchestrator) progressEnabled() bool {
	return o.Stderr != nil && (!o.Quiet || o.ProgressStderr)
}

func (o *Orchestrator) emitProgress(phase string, step, total uint64, start time.Time) {
	if !o.progressEnabled() {
		return
	}
	elapsedMS := uint64(max(int64(0), time.Since(start).Milliseconds()))
	_, _ = fmt.Fprintf(o.Stderr, "[worker] phase=%s step=%d/%d elapsed=%dms\n", phase, step, total, elapsedMS)
}

func (o *Orchestrator) relayRemoteWorkerLines(remoteStderr string) {
	if !o.progressEnabled() || remoteStderr == "" {
		return
	}
	norm := strings.ReplaceAll(remoteStderr, "\r\n", "\n")
	for line := range strings.SplitSeq(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[worker] ") {
			_, _ = fmt.Fprintf(o.Stderr, "%s\n", trimmed)
		}
	}
}

// execRemote runs argv over colab ssh first, falling back transparently to
// colab exec (embedded remote_agent.py) on ErrSSHUnavailable or ErrRateLimited
// for Colab sessions (EF-COL-08). On ProviderSSH, RunSSH already uses the
// hardened OpenSSH agent transport directly, so no redundant RunExec retry runs.
func (o *Orchestrator) execRemote(ctx context.Context, session string, argv []string, transport string) (*colabcli.ExecResult, string, error) {
	if transport != "exec" {
		res, err := o.Client.RunSSH(ctx, session, argv)
		if err == nil {
			if res != nil {
				o.relayRemoteWorkerLines(res.Stderr)
			}
			return res, "ssh", nil
		}
		if o.Provider == ProviderSSH || (!errors.Is(err, colabcli.ErrSSHUnavailable) && !errors.Is(err, colabcli.ErrRateLimited)) {
			if res != nil {
				o.relayRemoteWorkerLines(res.Stderr)
			}
			return res, "ssh", err
		}
		o.logf("info: SSH unavailable/rate-limited (%v); falling back to colab exec agent\n", err)
	}

	resp, err := o.Client.RunExec(ctx, session, buildAgentSpecWithDeadline(ctx, colabcli.AgentSpec{
		Op:   "exec",
		Argv: argv,
	}))
	if err != nil {
		return nil, "exec", err
	}
	stderr := resp.Stderr
	if stderr == "" && resp.Error != "" {
		stderr = resp.Error
	}
	o.relayRemoteWorkerLines(stderr)
	return &colabcli.ExecResult{
		ExitCode: resp.RC,
		Stdout:   resp.Stdout,
		Stderr:   stderr,
	}, "exec", nil
}

// writeRemoteSecret writes secretBytes directly in mode 0600 inside a 0700
// /dev/shm directory via remote_agent.py (never via colab upload, C7/M6).
func (o *Orchestrator) writeRemoteSecret(ctx context.Context, session, remotePath string, secretBytes []byte) error {
	resp, err := o.Client.RunExec(ctx, session, buildAgentSpecWithDeadline(ctx, colabcli.AgentSpec{
		Op:      "write_secret",
		Path:    remotePath,
		DataB64: base64.StdEncoding.EncodeToString(secretBytes),
	}))
	if err != nil {
		return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("write remote secret %s: %w", remotePath, err))
	}
	if resp.RC != 0 {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("write remote secret %s failed (rc=%d): %s", remotePath, resp.RC, resp.Error))
	}
	return nil
}

func (o *Orchestrator) shredRemoteDir(ctx context.Context, session, shmDir, workDir string) {
	if shmDir == "" {
		return
	}
	shredCtx := ctx
	var cancel context.CancelFunc
	if shredCtx == nil || shredCtx.Err() != nil {
		shredCtx, cancel = context.WithTimeout(context.Background(), shredBgTimeout)
		defer cancel()
	}
	_, _ = o.Client.RunExec(shredCtx, session, buildAgentSpecWithDeadline(shredCtx, colabcli.AgentSpec{
		Op:        "purge",
		WorkDir:   workDir,
		ShredDirs: []string{shmDir},
	}))
}

type deployedPaths struct {
	CacheRoot    string
	FibcalcPath  string
	FibtitanPath string
	WorkerDir    string
	SpillDir     string
	EngineBuilt  string
	Transport    string
}

func (o *Orchestrator) deployRemoteBinaries(
	ctx context.Context,
	session string,
	arts *bundle.LinuxArtifacts,
	sshMode bool,
	workDir string,
) (*deployedPaths, error) {
	cacheBase := o.remoteCacheBase(sshMode, workDir)
	engKey := shortDigestKey(arts.EnginesSHA256, arts.BundleSHA256)
	cacheRoot := cacheBase + "/engines/" + engKey
	workerDir := cacheRoot + "/build"

	mkDirs := []string{"mkdir", "-p", workerDir}
	var fibcalcDir, fibtitanDir string
	if arts.FibcalcPath != "" {
		fibcalcDir = cacheBase + "/bin/" + shortDigestKey(arts.FibcalcSHA256, arts.BundleSHA256)
		mkDirs = append(mkDirs, fibcalcDir)
	}
	if arts.FibtitanPath != "" {
		fibtitanDir = cacheBase + "/bin/" + shortDigestKey(arts.FibtitanSHA256, arts.BundleSHA256)
		if fibtitanDir != fibcalcDir {
			mkDirs = append(mkDirs, fibtitanDir)
		}
	}

	res, tr, err := o.execRemote(ctx, session, mkDirs, "ssh")
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("create remote cache dirs: %w", err))
	}
	if res.ExitCode != 0 {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create remote cache dirs failed (rc=%d): %s", res.ExitCode, stderrOrEmpty(res)))
	}

	dp := &deployedPaths{
		CacheRoot: cacheRoot,
		WorkerDir: workerDir,
		Transport: tr,
	}

	if arts.FibcalcPath != "" {
		dp.FibcalcPath = fibcalcDir + "/fibcalc"
		if err := o.uploadIfMissing(ctx, session, arts.FibcalcPath, dp.FibcalcPath, true, &dp.Transport); err != nil {
			return nil, err
		}
	}
	if arts.FibtitanPath != "" {
		dp.FibtitanPath = fibtitanDir + "/fibtitan"
		if err := o.uploadIfMissing(ctx, session, arts.FibtitanPath, dp.FibtitanPath, true, &dp.Transport); err != nil {
			return nil, err
		}
	}
	return dp, nil
}

func (o *Orchestrator) uploadIfMissing(ctx context.Context, session, localPath, remotePath string, makeExec bool, transport *string) error {
	testFlag := "-f"
	if makeExec {
		testFlag = "-x"
	}
	chk, tr, err := o.execRemote(ctx, session, []string{"test", testFlag, remotePath}, *transport)
	*transport = tr
	if err == nil && chk.ExitCode == 0 {
		return nil
	}
	if err != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return WithExitCode(ExitTimeout, fmt.Errorf("check remote %s: %w", remotePath, err))
	}
	if uErr := o.Client.Upload(ctx, session, localPath, remotePath); uErr != nil {
		return WithExitCode(exitCodeForOp(uErr, ExitRuntimeIO), fmt.Errorf("upload %s to %s: %w", filepath.Base(localPath), remotePath, uErr))
	}
	if makeExec {
		chm, tr2, cErr := o.execRemote(ctx, session, []string{"chmod", "755", remotePath}, *transport)
		*transport = tr2
		if cErr != nil {
			return WithExitCode(exitCodeForOp(cErr, ExitRuntimeIO), fmt.Errorf("chmod +x %s: %w", remotePath, cErr))
		}
		if chm.ExitCode != 0 {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("chmod +x %s failed (rc=%d): %s", remotePath, chm.ExitCode, stderrOrEmpty(chm)))
		}
	}
	return nil
}

func (o *Orchestrator) ensureRemoteEnginesExtracted(ctx context.Context, session, localTarPath string, dp *deployedPaths) error {
	remoteTar := dp.CacheRoot + "/engines.tar.gz"
	if err := o.uploadIfMissing(ctx, session, localTarPath, remoteTar, false, &dp.Transport); err != nil {
		return err
	}
	extRes, tr, err := o.execRemote(ctx, session, []string{"tar", "-xzf", remoteTar, "-C", dp.CacheRoot}, dp.Transport)
	dp.Transport = tr
	if err != nil {
		return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("extract engines.tar.gz: %w", err))
	}
	if extRes.ExitCode != 0 {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("extract engines.tar.gz failed (rc=%d): %s", extRes.ExitCode, stderrOrEmpty(extRes)))
	}
	return nil
}

func (o *Orchestrator) remoteFileExecutable(ctx context.Context, session, remotePath string, dp *deployedPaths) (bool, error) {
	chk, tr, err := o.execRemote(ctx, session, []string{"test", "-x", remotePath}, dp.Transport)
	dp.Transport = tr
	if err != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return false, WithExitCode(ExitTimeout, fmt.Errorf("check executable %s: %w", remotePath, err))
	}
	return err == nil && chk != nil && chk.ExitCode == 0, nil
}

func (o *Orchestrator) buildRemoteNativeWorker(
	ctx context.Context,
	session, localTarPath string,
	dp *deployedPaths,
	vm *remoteprobe.VMInfo,
	preferCUDA, fallbackCPU bool,
) (string, error) {
	extracted := false
	ensureExtracted := func() error {
		if extracted {
			return nil
		}
		if err := o.ensureRemoteEnginesExtracted(ctx, session, localTarPath, dp); err != nil {
			return err
		}
		extracted = true
		return nil
	}

	if preferCUDA {
		cudaBin := dp.WorkerDir + "/fibtitan-cuda"
		cached, cErr := o.remoteFileExecutable(ctx, session, cudaBin, dp)
		if cErr != nil {
			return "", cErr
		}
		if !cached {
			if err := ensureExtracted(); err != nil {
				return "", err
			}
		}
		cudaErr := o.buildAndTestRemoteCUDA(ctx, session, dp, vm)
		if cudaErr == nil {
			return "cuda", nil
		}
		if !fallbackCPU || ExitCodeOf(cudaErr) == ExitTimeout {
			return "", cudaErr
		}
		o.logf("warn: CUDA worker unavailable (%v); falling back to fibtitan-cpu (--fallback-cpu)\n", cudaErr)
	}

	cpuBin := dp.WorkerDir + "/fibtitan-cpu"
	cachedCPU, cErr := o.remoteFileExecutable(ctx, session, cpuBin, dp)
	if cErr != nil {
		return "", cErr
	}
	if !cachedCPU {
		if err := ensureExtracted(); err != nil {
			return "", err
		}
	}
	return o.buildRemoteCPUWorker(ctx, session, dp)
}

func (o *Orchestrator) buildAndTestRemoteCUDA(ctx context.Context, session string, dp *deployedPaths, vm *remoteprobe.VMInfo) error {
	cudaBin := dp.WorkerDir + "/fibtitan-cuda"
	cached, cErr := o.remoteFileExecutable(ctx, session, cudaBin, dp)
	if cErr != nil {
		return cErr
	}
	if !cached {
		o.logf("info: compiling fibtitan-cuda (-arch=native) on Colab VM...\n")
		bRes, tr2, bErr := o.execRemote(ctx, session, []string{"make", "-C", dp.CacheRoot + "/engines/cuda", "remote-build"}, dp.Transport)
		dp.Transport = tr2
		if bErr != nil {
			return WithExitCode(exitCodeForOp(bErr, ExitRuntimeIO), fmt.Errorf("nvcc remote-build: %w", bErr))
		}
		if bRes.ExitCode != 0 {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("nvcc remote-build failed (rc=%d): %s", bRes.ExitCode, stderrOrEmpty(bRes)))
		}
	}
	if err := o.runPostBuildCUDASelfTest(ctx, session, dp, vm); err != nil {
		// Remove faulty fibtitan-cuda so --fallback-cpu and --engine auto cannot invoke it.
		_, tr3, _ := o.execRemote(ctx, session, []string{"rm", "-f", cudaBin}, dp.Transport)
		dp.Transport = tr3
		return err
	}
	return nil
}

func (o *Orchestrator) buildRemoteCPUWorker(ctx context.Context, session string, dp *deployedPaths) (string, error) {
	cpuBin := dp.WorkerDir + "/fibtitan-cpu"
	cached, cErr := o.remoteFileExecutable(ctx, session, cpuBin, dp)
	if cErr != nil {
		return "", cErr
	}
	if !cached {
		o.logf("info: compiling fibtitan-cpu (release) on Colab VM...\n")
		bRes, tr2, bErr := o.execRemote(ctx, session, []string{"make", "-C", dp.CacheRoot + "/engines/cpu", "release"}, dp.Transport)
		dp.Transport = tr2
		if bErr != nil {
			return "", WithExitCode(exitCodeForOp(bErr, ExitRuntimeIO), fmt.Errorf("fibtitan-cpu build: %w", bErr))
		}
		if bRes.ExitCode != 0 {
			return "", WithExitCode(ExitRuntimeIO, fmt.Errorf("fibtitan-cpu build failed (rc=%d): %s", bRes.ExitCode, stderrOrEmpty(bRes)))
		}
	}
	return "cpu", nil
}

func (o *Orchestrator) mkdirRemote(ctx context.Context, session string, dirs []string, label string, dp *deployedPaths) error {
	args := make([]string, 0, 2+len(dirs))
	args = append(args, "mkdir", "-p")
	args = append(args, dirs...)
	res, tr, err := o.execRemote(ctx, session, args, dp.Transport)
	dp.Transport = tr
	if err != nil {
		return WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("create %s: %w", label, err))
	}
	if res != nil && res.ExitCode != 0 {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("create %s failed (rc=%d): %s", label, res.ExitCode, stderrOrEmpty(res)))
	}
	return nil
}

func (o *Orchestrator) validateAndBuildRemoteEngine(
	ctx context.Context,
	lease *SessionLease,
	dp *deployedPaths,
	vm *remoteprobe.VMInfo,
	targetN uint64,
	sequence, mode, enginesTarPath string,
	needNative, fallbackCPU, remoteFIBCVerify, sshMode bool,
) error {
	preferCUDA := resolvePreferCUDA(mode, lease.GPUTier, vm, sshMode)
	if needNative && preferCUDA && vm != nil && vm.Extra != nil && remoteprobe.IsARM64Arch(vm.Extra.Arch) && fallbackCPU {
		o.logf("warn: CUDA native build unsupported on aarch64; falling back to fibtitan-cpu (--fallback-cpu)\n")
		preferCUDA = false
	}
	if vErr := remoteprobe.ValidateVMForModeSeq(vm, targetN, sequence, mode, needNative, preferCUDA && !fallbackCPU, remoteFIBCVerify); vErr != nil {
		return WithExitCode(ExitRuntimeIO, vErr)
	}
	if !needNative {
		return nil
	}
	built, bErr := o.buildRemoteNativeWorker(ctx, lease.SessionName, enginesTarPath, dp, vm, preferCUDA, fallbackCPU)
	if bErr != nil {
		return bErr
	}
	dp.EngineBuilt = built
	return nil
}

type selfTestCalcJSON struct {
	Sci        string `json:"sci"`
	FIBCSHA256 string `json:"fibc_sha256,omitempty"`
}

func (o *Orchestrator) runSelfTestCalc(ctx context.Context, session string, dp *deployedPaths, engine, spillDir string) (*selfTestCalcJSON, error) {
	args := []string{
		dp.FibtitanPath, "calc", "1M", "--engine", engine, "--format", "sci", "-p", "34",
		"--spill-dir", spillDir, "--timeout", "2m", "--json",
	}
	if engine == "cuda" {
		args = append(args, "--worker-dir", dp.WorkerDir)
	}
	res, tr, err := o.execRemote(ctx, session, args, dp.Transport)
	dp.Transport = tr
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitVerifyFail), fmt.Errorf("%s 1M self-test execution: %w", engine, err))
	}
	if res.ExitCode != 0 {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("%s 1M self-test execution failed (rc=%d): %s", engine, res.ExitCode, stderrOrEmpty(res)))
	}
	var out selfTestCalcJSON
	if jErr := json.Unmarshal([]byte(colabcli.StripColabBanners(res.Stdout)), &out); jErr != nil {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("parse %s self-test JSON: %w", engine, jErr))
	}
	return &out, nil
}

// runPostBuildCUDASelfTest enforces EF-COL-04: verifies `fibtitan calc 1M --engine cuda`
// matches `--engine inproc` on sci P=34 and fibc_sha256 after every remote CUDA build
// (including sm_75 T4).
func (o *Orchestrator) runPostBuildCUDASelfTest(ctx context.Context, session string, dp *deployedPaths, vm *remoteprobe.VMInfo) error {
	if vm != nil && vm.Extra != nil && remoteprobe.NeedsComputeCapSelfTest(vm.Extra.GPUComputeCap) {
		o.logf("info: running mandatory sm_%s CUDA parity self-test on F(1M)...\n", vm.Extra.GPUComputeCap)
	}
	spillDir := dp.SpillDir
	if spillDir == "" {
		spillDir = "/tmp"
	}
	cudaJSON, err := o.runSelfTestCalc(ctx, session, dp, "cuda", spillDir)
	if err != nil {
		return err
	}
	inprocJSON, err := o.runSelfTestCalc(ctx, session, dp, "inproc", spillDir)
	if err != nil {
		return err
	}
	if cudaJSON.Sci == "" || cudaJSON.Sci != inprocJSON.Sci {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("CUDA 1M self-test sci mismatch: cuda=%q inproc=%q", cudaJSON.Sci, inprocJSON.Sci))
	}
	if (cudaJSON.FIBCSHA256 != "" || inprocJSON.FIBCSHA256 != "") && !strings.EqualFold(cudaJSON.FIBCSHA256, inprocJSON.FIBCSHA256) {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("CUDA 1M self-test fibc_sha256 mismatch: cuda=%q inproc=%q", cudaJSON.FIBCSHA256, inprocJSON.FIBCSHA256))
	}
	return nil
}

// resolveRemoteResumeCkptDir validates an explicit --resume-run-id checkpoint
// directory or auto-discovers the most recent preserved <root>/fibcolab-*/ckpt
// matching targetN when bare --resume is set (Cockpit compatibility).
func (o *Orchestrator) resolveRemoteResumeCkptDir(
	ctx context.Context,
	lease *SessionLease,
	dp *deployedPaths,
	targetN uint64,
	resumeRunID string,
	sshMode bool,
	workDir string,
) (string, error) {
	searchRoot := "/tmp"
	if sshMode {
		searchRoot = o.remoteWorkDir(workDir)
	}
	if strings.TrimSpace(resumeRunID) != "" {
		ckptDir := searchRoot + "/" + strings.TrimSpace(resumeRunID) + "/ckpt"
		ok, err := o.checkRemoteCheckpointMatchesN(ctx, lease.SessionName, ckptDir, targetN, dp)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", WithExitCode(ExitRuntimeIO, fmt.Errorf("resume checkpoint %s missing or does not match target_n=%d", ckptDir, targetN))
		}
		return ckptDir, nil
	}

	lsRes, tr, err := o.execRemote(ctx, lease.SessionName, []string{"ls", "-1t", searchRoot}, dp.Transport)
	dp.Transport = tr
	if err != nil {
		return "", WithExitCode(exitCodeForOp(err, ExitRuntimeIO), fmt.Errorf("list remote checkpoints under %s: %w", searchRoot, err))
	}
	if lsRes == nil || lsRes.ExitCode != 0 {
		return "", WithExitCode(ExitRuntimeIO, fmt.Errorf("no preserved checkpoint found under %s for target_n=%d", searchRoot, targetN))
	}

	checked := 0
	for line := range strings.SplitSeq(strings.ReplaceAll(lsRes.Stdout, "\r\n", "\n"), "\n") {
		entry := strings.TrimSpace(line)
		if !resumeRunIDRe.MatchString(entry) {
			continue
		}
		checked++
		if checked > maxResumeDiscoveryCandidates {
			break
		}
		candCkpt := searchRoot + "/" + entry + "/ckpt"
		ok, cErr := o.checkRemoteCheckpointMatchesN(ctx, lease.SessionName, candCkpt, targetN, dp)
		if cErr != nil {
			return "", cErr
		}
		if ok {
			lease.RunID = entry
			lease.RemoteTmpDir = searchRoot + "/" + entry
			return candCkpt, nil
		}
	}
	return "", WithExitCode(ExitRuntimeIO, fmt.Errorf("resume requested for N=%d, but no preserved checkpoint matching target_n=%d was found under %s/fibcolab-*/ckpt", targetN, targetN, searchRoot))
}

func (o *Orchestrator) checkRemoteCheckpointMatchesN(ctx context.Context, session, ckptDir string, targetN uint64, dp *deployedPaths) (bool, error) {
	catRes, tr, err := o.execRemote(ctx, session, []string{"cat", ckptDir + "/checkpoint.json"}, dp.Transport)
	dp.Transport = tr
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false, WithExitCode(ExitTimeout, fmt.Errorf("read remote checkpoint %s: %w", ckptDir, err))
		}
		return false, nil
	}
	if catRes == nil || catRes.ExitCode != 0 {
		return false, nil
	}
	parsedN, ok := parseCheckpointTargetN(catRes.Stdout)
	return ok && parsedN == targetN, nil
}

func parseCheckpointTargetN(raw string) (uint64, bool) {
	cleaned := strings.TrimSpace(colabcli.StripColabBanners(raw))
	if cleaned == "" {
		return 0, false
	}
	var manifest struct {
		TargetN json.RawMessage `json:"target_n"`
		N       json.RawMessage `json:"n"`
	}
	if err := json.Unmarshal([]byte(cleaned), &manifest); err != nil {
		return 0, false
	}
	tok := bytes.TrimSpace(manifest.TargetN)
	if len(tok) == 0 {
		tok = bytes.TrimSpace(manifest.N)
	}
	if len(tok) == 0 {
		return 0, false
	}
	unquoted := strings.Trim(string(tok), `"`)
	n, err := strconv.ParseUint(unquoted, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

type ephemeralEd25519 struct {
	Seed    []byte
	Pub     ed25519.PublicKey
	PubPath string
}

func generateEphemeralKeypair(localStageDir string) (*ephemeralEd25519, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ephemeral Ed25519 key: %w", err)
	}
	pubPath := filepath.Join(localStageDir, "local.pub")
	if err := report.WriteBytesAtomic(pubPath, []byte(pub), 0o600); err != nil {
		return nil, fmt.Errorf("write local Ed25519 public key: %w", err)
	}
	return &ephemeralEd25519{
		Seed:    priv.Seed(),
		Pub:     pub,
		PubPath: pubPath,
	}, nil
}

type fibtitanVerifyJSON struct {
	Status                string `json:"status"`
	Sequence              string `json:"sequence,omitempty"`
	Verified              bool   `json:"verified"`
	FIBCSHA256            string `json:"fibc_sha256,omitempty"`
	Sci                   string `json:"sci,omitempty"`
	LUCCSHA256            string `json:"lucc_sha256,omitempty"`
	LucasSci              string `json:"lucas_sci,omitempty"`
	MerkleRootSHA256      string `json:"merkle_root_sha256,omitempty"`
	LucasMerkleRootSHA256 string `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool  `json:"lucas_identity_ok,omitempty"`
	Ed25519Verified       bool   `json:"ed25519_verified"`
}

func remoteBinExt(sequence string) string {
	if sequence == remoteprobe.SequenceLucas {
		return ".lucc"
	}
	return ".fibc"
}

func expectedPulledMerkleRoot(sequence string, cert *report.NativeTitanCertificate) string {
	switch sequence {
	case remoteprobe.SequenceLucas:
		return cert.LucasMerkleRootSHA256
	case remoteprobe.SequencePair:
		// Pair binary output concatenates two frames (FIBC + LUCC), whereas TitanCert v1.2
		// stores per-frame Merkle roots; verify both frame SHA-256 digests and Pell identity.
		return ""
	default:
		return cert.MerkleRootSHA256
	}
}

func verifyCertIdentity(cert *report.NativeTitanCertificate, expectedN uint64, expectedSeq string) error {
	if cert == nil {
		return WithExitCode(ExitVerifyFail, errors.New("nil certificate cannot be verified"))
	}
	if cert.N != expectedN {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("certificate index mismatch: cert.n=%d != expected %d", cert.N, expectedN))
	}
	wantSeq, err := remoteprobe.NormalizeSequence(expectedSeq)
	if err != nil {
		return WithExitCode(ExitVerifyFail, err)
	}
	gotSeq, err := remoteprobe.NormalizeSequence(cert.Sequence)
	if err != nil {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("certificate sequence invalid: %w", err))
	}
	if gotSeq != wantSeq {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("certificate sequence mismatch: cert.sequence=%q != expected %q", gotSeq, wantSeq))
	}
	return nil
}

func verifyPulledArtifactHashes(sequence string, fVer *fibtitanVerifyJSON, cert *report.NativeTitanCertificate) error {
	if sequence != remoteprobe.SequenceLucas {
		if fVer.FIBCSHA256 == "" || !strings.EqualFold(fVer.FIBCSHA256, cert.FIBCSHA256) {
			return WithExitCode(ExitVerifyFail, fmt.Errorf("pulled .fibc sha256 %s != cert sha256 %s", fVer.FIBCSHA256, cert.FIBCSHA256))
		}
	}
	if sequence == remoteprobe.SequenceLucas || sequence == remoteprobe.SequencePair {
		if fVer.LUCCSHA256 == "" || !strings.EqualFold(fVer.LUCCSHA256, cert.LUCCSHA256) {
			return WithExitCode(ExitVerifyFail, fmt.Errorf("pulled .lucc sha256 %s != cert sha256 %s", fVer.LUCCSHA256, cert.LUCCSHA256))
		}
		if fVer.LucasIdentityOK == nil || !*fVer.LucasIdentityOK {
			return WithExitCode(ExitVerifyFail, errors.New("pulled .lucc verify did not confirm lucas_identity_ok=true"))
		}
	}
	return nil
}

func publishStagedFileAtomic(stagedPath, dstPath string, maxBytes int64) error {
	data, err := readBoundedFile(stagedPath, maxBytes)
	if err != nil {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("read staged artifact %s: %w", filepath.Base(stagedPath), err))
	}
	if err := report.WriteBytesAtomic(dstPath, data, 0o600); err != nil {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("publish artifact %s: %w", dstPath, err))
	}
	return nil
}

func applyCertFieldsToRunReport(rep *report.RunReport, cert *report.NativeTitanCertificate, edVerified bool, localStatus string) {
	if rep.Sequence == "" && cert.Sequence != "" {
		rep.Sequence = cert.Sequence
	}
	rep.Sci = cert.Sci
	rep.SciPrecision = cert.SciPrecision
	rep.FIBCSHA256 = cert.FIBCSHA256
	rep.BoundarySHA256 = cert.BoundarySHA256
	rep.MerkleChunkBytes = cert.MerkleChunkBytes
	rep.MerkleRootSHA256 = cert.MerkleRootSHA256
	if cert.LucasBitlen > 0 {
		rep.LucasBitlen = cert.LucasBitlen
		rep.LucasLimbs = cert.LucasLimbs
	}
	rep.LucasSci = cert.LucasSci
	rep.LUCCSHA256 = cert.LUCCSHA256
	rep.LucasBoundarySHA256 = cert.LucasBoundarySHA256
	rep.LucasMerkleRootSHA256 = cert.LucasMerkleRootSHA256
	rep.LucasIdentityOK = cert.LucasIdentityOK
	rep.Ed25519Verified = edVerified
	rep.LocalVerifyStatus = localStatus
}

func (o *Orchestrator) verifyLocalCert(ctx context.Context, fibtitanBin, certPath, pubKeyPath string) (*fibtitanVerifyJSON, error) {
	args := []string{"verify", certPath, "--json"}
	if pubKeyPath != "" {
		args = append(args, "--verify-pubkey", pubKeyPath, "--require-ed25519")
	}
	stdout, stderr, rc, err := o.LocalRunner(ctx, fibtitanBin, args)
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitVerifyFail), fmt.Errorf("local fibtitan verify %s: %w", filepath.Base(certPath), err))
	}
	if rc != 0 {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibtitan verify %s failed (rc=%d): %s", filepath.Base(certPath), rc, strings.TrimSpace(stderr)))
	}
	var out fibtitanVerifyJSON
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out); err != nil {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("parse local fibtitan verify JSON: %w", err))
	}
	if !out.Verified {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibtitan verify returned verified=false (status=%s)", out.Status))
	}
	if pubKeyPath != "" && !out.Ed25519Verified {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibtitan verify %s did not confirm ed25519_verified=true", filepath.Base(certPath)))
	}
	return &out, nil
}

func (o *Orchestrator) verifyLocalFIBC(ctx context.Context, fibtitanBin, fibcPath string, challengePrimes int, merkleChunk, expectedMerkleRoot string) (*fibtitanVerifyJSON, error) {
	args := []string{"verify", fibcPath, "--challenge-primes", strconv.Itoa(challengePrimes), "--json"}
	if merkleChunk != "" && merkleChunk != "0" {
		args = append(args, "--merkle-chunk", merkleChunk)
		if expectedMerkleRoot != "" {
			args = append(args, "--merkle-root", expectedMerkleRoot)
		}
	}
	stdout, stderr, rc, err := o.LocalRunner(ctx, fibtitanBin, args)
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitVerifyFail), fmt.Errorf("local fibtitan verify .fibc: %w", err))
	}
	if rc != 0 {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibtitan verify .fibc failed (rc=%d): %s", rc, strings.TrimSpace(stderr)))
	}
	var out fibtitanVerifyJSON
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out); err != nil {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("parse local .fibc verify JSON: %w", err))
	}
	if !out.Verified || out.Status != "VERIFIED_END_TO_END" {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("expected VERIFIED_END_TO_END, got %s", out.Status))
	}
	return &out, nil
}

func (o *Orchestrator) compareLocalCerts(ctx context.Context, fibcalcBin, cpuCertPath, gpuCertPath, pubKeyPath string) (int, error) {
	args := []string{"-verify", cpuCertPath, "-compare-cert", gpuCertPath}
	if pubKeyPath != "" {
		args = append(args, "-verify-pubkey", pubKeyPath, "-require-ed25519")
	}
	stdout, stderr, rc, err := o.LocalRunner(ctx, fibcalcBin, args)
	if err != nil {
		return rc, WithExitCode(exitCodeForOp(err, ExitVerifyFail), fmt.Errorf("local fibcalc -compare-cert: %w", err))
	}
	if rc != 0 {
		return rc, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibcalc -compare-cert failed (rc=%d): %s %s", rc, strings.TrimSpace(stdout), strings.TrimSpace(stderr)))
	}
	if !strings.Contains(stdout, "CERT_COMPARE: MATCH") {
		return rc, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibcalc -compare-cert did not report MATCH: %s", strings.TrimSpace(stdout)))
	}
	return 0, nil
}

func defaultLocalExec(ctx context.Context, bin string, args []string) (stdout, stderr string, rc int, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = bytes.NewReader(nil)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if runErr == nil {
		return outBuf.String(), errBuf.String(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode(), nil
	}
	return outBuf.String(), errBuf.String(), -1, runErr
}

func readBoundedFile(path string, maxBytes int64) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(abs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("file %s exceeds %d bytes", filepath.Base(abs), maxBytes)
	}
	return raw, nil
}

func stderrOrEmpty(r *colabcli.ExecResult) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Stderr)
}

func stdoutOrEmpty(r *colabcli.ExecResult) string {
	if r == nil {
		return ""
	}
	return r.Stdout
}

func clampedSecondsToDuration(sec uint64) time.Duration {
	const maxSec = uint64(budget.MaxSyncTimeout / time.Second)
	if sec > maxSec {
		sec = maxSec
	}
	return time.Duration(sec) * time.Second
}

func clampedSecondsToSSHDuration(sec uint64) time.Duration {
	const maxSec = uint64(budget.MaxSSHStepTimeout / time.Second)
	if sec > maxSec {
		sec = maxSec
	}
	return time.Duration(sec) * time.Second
}

func durationToUint64Seconds(d time.Duration) uint64 {
	if d <= 0 {
		return 0
	}
	return uint64(d / time.Second)
}

func clampUint64ToInt64(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

func certToSummary(c *report.NativeTitanCertificate, verifyStatus string, edVerified bool) *report.EngineRunSummary {
	var peakRAM, peakDisk, elapsed uint64
	if c.RAMPeakBytes != nil {
		peakRAM = *c.RAMPeakBytes
	}
	if c.PeakDiskBytes != nil {
		peakDisk = *c.PeakDiskBytes
	}
	if c.ElapsedMS != nil {
		elapsed = *c.ElapsedMS
	}
	return &report.EngineRunSummary{
		Engine:                c.Engine,
		Sequence:              c.Sequence,
		Regime:                c.Regime,
		Bitlen:                c.Bitlen,
		Limbs:                 c.Limbs,
		Sci:                   c.Sci,
		SciPrecision:          c.SciPrecision,
		FIBCSHA256:            c.FIBCSHA256,
		BoundarySHA256:        c.BoundarySHA256,
		LucasBitlen:           c.LucasBitlen,
		LucasLimbs:            c.LucasLimbs,
		LucasSci:              c.LucasSci,
		LUCCSHA256:            c.LUCCSHA256,
		LucasBoundarySHA256:   c.LucasBoundarySHA256,
		LucasMerkleRootSHA256: c.LucasMerkleRootSHA256,
		LucasIdentityOK:       c.LucasIdentityOK,
		MerkleChunkBytes:      c.MerkleChunkBytes,
		MerkleRootSHA256:      c.MerkleRootSHA256,
		CertSHA256:            c.CertSHA256,
		Ed25519Verified:       edVerified,
		VerifyStatus:          verifyStatus,
		ElapsedMS:             elapsed,
		PeakRAMBytes:          peakRAM,
		PeakDiskBytes:         peakDisk,
	}
}

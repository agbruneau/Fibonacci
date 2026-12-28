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
	configPath := "/tmp/fibcolab-state.json"
	if cfg.EphemeralState {
		configPath = "/tmp/fibcolab-" + GenerateRunID() + ".json"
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

func (o *Orchestrator) remoteCacheRoot(shortSHA string, sshMode bool, workDir string) string {
	if sshMode {
		return o.remoteWorkDir(workDir) + "/cache/" + shortSHA
	}
	return "/content/fibcolab/cache/" + shortSHA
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
// colab exec (embedded remote_agent.py) on ErrSSHUnavailable or ErrRateLimited (EF-COL-08).
func (o *Orchestrator) execRemote(ctx context.Context, session string, argv []string, transport string) (*colabcli.ExecResult, string, error) {
	if transport != "exec" {
		res, err := o.Client.RunSSH(ctx, session, argv)
		if err == nil {
			if res != nil {
				o.relayRemoteWorkerLines(res.Stderr)
			}
			return res, "ssh", nil
		}
		if !errors.Is(err, colabcli.ErrSSHUnavailable) && !errors.Is(err, colabcli.ErrRateLimited) {
			if res != nil {
				o.relayRemoteWorkerLines(res.Stderr)
			}
			return res, "ssh", err
		}
		o.logf("info: SSH unavailable/rate-limited (%v); falling back to colab exec agent\n", err)
	}

	resp, err := o.Client.RunExec(ctx, session, colabcli.AgentSpec{
		Op:   "exec",
		Argv: argv,
	})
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
	resp, err := o.Client.RunExec(ctx, session, colabcli.AgentSpec{
		Op:      "write_secret",
		Path:    remotePath,
		DataB64: base64.StdEncoding.EncodeToString(secretBytes),
	})
	if err != nil {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("write remote secret %s: %w", remotePath, err))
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
	_, _ = o.Client.RunExec(ctx, session, colabcli.AgentSpec{
		Op:        "purge",
		WorkDir:   workDir,
		ShredDirs: []string{shmDir},
	})
}

type deployedPaths struct {
	CacheRoot    string
	FibcalcPath  string
	FibtitanPath string
	WorkerDir    string
	EngineBuilt  string
	Transport    string
}

func (o *Orchestrator) deployAndBuild(
	ctx context.Context,
	session string,
	arts *bundle.LinuxArtifacts,
	vm *remoteprobe.VMInfo,
	needNativeBuild bool,
	preferCUDA bool,
	fallbackCPU bool,
	transport string,
	sshMode bool,
	workDir string,
) (*deployedPaths, error) {
	shortSHA := arts.BundleSHA256
	if len(shortSHA) > 16 {
		shortSHA = shortSHA[:16]
	}
	cacheRoot := o.remoteCacheRoot(shortSHA, sshMode, workDir)
	binDir := cacheRoot + "/bin"
	workerDir := cacheRoot + "/build"

	res, tr, err := o.execRemote(ctx, session, []string{"mkdir", "-p", binDir, workerDir}, transport)
	if err != nil || res.ExitCode != 0 {
		return nil, WithExitCode(ExitRuntimeIO, fmt.Errorf("create remote cache dirs: err=%v rc=%d", err, exitCodeOrZero(res)))
	}
	transport = tr

	dp := &deployedPaths{
		CacheRoot: cacheRoot,
		WorkerDir: workerDir,
		Transport: transport,
	}

	if arts.FibcalcPath != "" {
		dp.FibcalcPath = binDir + "/fibcalc"
		if err := o.uploadIfMissing(ctx, session, arts.FibcalcPath, dp.FibcalcPath, true, &dp.Transport); err != nil {
			return nil, err
		}
	}
	if arts.FibtitanPath != "" {
		dp.FibtitanPath = binDir + "/fibtitan"
		if err := o.uploadIfMissing(ctx, session, arts.FibtitanPath, dp.FibtitanPath, true, &dp.Transport); err != nil {
			return nil, err
		}
	}

	if needNativeBuild && arts.EnginesTarGzPath != "" {
		engineBuilt, err := o.buildRemoteNativeWorker(ctx, session, arts.EnginesTarGzPath, dp, vm, preferCUDA, fallbackCPU)
		if err != nil {
			return nil, err
		}
		dp.EngineBuilt = engineBuilt
	}
	return dp, nil
}

func (o *Orchestrator) uploadIfMissing(ctx context.Context, session, localPath, remotePath string, makeExec bool, transport *string) error {
	chk, tr, err := o.execRemote(ctx, session, []string{"test", "-f", remotePath}, *transport)
	*transport = tr
	if err == nil && chk.ExitCode == 0 {
		return nil
	}
	if err := o.Client.Upload(ctx, session, localPath, remotePath); err != nil {
		return WithExitCode(ExitRuntimeIO, fmt.Errorf("upload %s to %s: %w", filepath.Base(localPath), remotePath, err))
	}
	if makeExec {
		chm, tr2, cErr := o.execRemote(ctx, session, []string{"chmod", "755", remotePath}, *transport)
		*transport = tr2
		if cErr != nil || chm.ExitCode != 0 {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("chmod +x %s failed: err=%v rc=%d", remotePath, cErr, exitCodeOrZero(chm)))
		}
	}
	return nil
}

func (o *Orchestrator) buildRemoteNativeWorker(
	ctx context.Context,
	session, localTarPath string,
	dp *deployedPaths,
	vm *remoteprobe.VMInfo,
	preferCUDA, fallbackCPU bool,
) (string, error) {
	remoteTar := dp.CacheRoot + "/engines.tar.gz"
	if err := o.uploadIfMissing(ctx, session, localTarPath, remoteTar, false, &dp.Transport); err != nil {
		return "", err
	}
	extRes, tr, err := o.execRemote(ctx, session, []string{"tar", "-xzf", remoteTar, "-C", dp.CacheRoot}, dp.Transport)
	dp.Transport = tr
	if err != nil || extRes.ExitCode != 0 {
		return "", WithExitCode(ExitRuntimeIO, fmt.Errorf("extract engines.tar.gz: err=%v rc=%d stderr=%s", err, exitCodeOrZero(extRes), stderrOrEmpty(extRes)))
	}

	if preferCUDA {
		cudaErr := o.buildAndTestRemoteCUDA(ctx, session, dp, vm)
		if cudaErr == nil {
			return "cuda", nil
		}
		if !fallbackCPU {
			return "", cudaErr
		}
		o.logf("warn: CUDA worker unavailable (%v); falling back to fibtitan-cpu (--fallback-cpu)\n", cudaErr)
	}
	return o.buildRemoteCPUWorker(ctx, session, dp)
}

func (o *Orchestrator) buildAndTestRemoteCUDA(ctx context.Context, session string, dp *deployedPaths, vm *remoteprobe.VMInfo) error {
	cudaBin := dp.WorkerDir + "/fibtitan-cuda"
	chk, tr, _ := o.execRemote(ctx, session, []string{"test", "-x", cudaBin}, dp.Transport)
	dp.Transport = tr
	if chk == nil || chk.ExitCode != 0 {
		o.logf("info: compiling fibtitan-cuda (-arch=native) on Colab VM...\n")
		bRes, tr2, bErr := o.execRemote(ctx, session, []string{"make", "-C", dp.CacheRoot + "/engines/cuda", "remote-build"}, dp.Transport)
		dp.Transport = tr2
		if bErr != nil || bRes.ExitCode != 0 {
			return WithExitCode(ExitRuntimeIO, fmt.Errorf("nvcc remote-build failed (rc=%d): %s", exitCodeOrZero(bRes), stderrOrEmpty(bRes)))
		}
	}
	return o.runPostBuildCUDASelfTest(ctx, session, dp, vm)
}

func (o *Orchestrator) buildRemoteCPUWorker(ctx context.Context, session string, dp *deployedPaths) (string, error) {
	cpuBin := dp.WorkerDir + "/fibtitan-cpu"
	chk, tr, _ := o.execRemote(ctx, session, []string{"test", "-x", cpuBin}, dp.Transport)
	dp.Transport = tr
	if chk == nil || chk.ExitCode != 0 {
		o.logf("info: compiling fibtitan-cpu (release) on Colab VM...\n")
		bRes, tr2, bErr := o.execRemote(ctx, session, []string{"make", "-C", dp.CacheRoot + "/engines/cpu", "release"}, dp.Transport)
		dp.Transport = tr2
		if bErr != nil || bRes.ExitCode != 0 {
			return "", WithExitCode(ExitRuntimeIO, fmt.Errorf("fibtitan-cpu build failed (rc=%d): %s", exitCodeOrZero(bRes), stderrOrEmpty(bRes)))
		}
	}
	return "cpu", nil
}

// runPostBuildCUDASelfTest enforces EF-COL-04: verifies `fibtitan calc 1M --engine cuda`
// matches `--engine inproc` on sci P=34 after every remote CUDA build (and sm_75 T4).
func (o *Orchestrator) runPostBuildCUDASelfTest(ctx context.Context, session string, dp *deployedPaths, vm *remoteprobe.VMInfo) error {
	if vm != nil && vm.Extra != nil && remoteprobe.NeedsComputeCapSelfTest(vm.Extra.GPUComputeCap) {
		o.logf("info: running mandatory sm_%s CUDA parity self-test on F(1M)...\n", vm.Extra.GPUComputeCap)
	}
	cudaRes, tr1, err := o.execRemote(ctx, session, []string{
		dp.FibtitanPath, "calc", "1M", "--engine", "cuda", "--format", "sci", "-p", "34",
		"--worker-dir", dp.WorkerDir, "--timeout", "2m", "--json",
	}, dp.Transport)
	dp.Transport = tr1
	if err != nil || cudaRes.ExitCode != 0 {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("CUDA 1M self-test execution failed (rc=%d): %s", exitCodeOrZero(cudaRes), stderrOrEmpty(cudaRes)))
	}
	inprocRes, tr2, err := o.execRemote(ctx, session, []string{
		dp.FibtitanPath, "calc", "1M", "--engine", "inproc", "--format", "sci", "-p", "34",
		"--timeout", "2m", "--json",
	}, dp.Transport)
	dp.Transport = tr2
	if err != nil || inprocRes.ExitCode != 0 {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("inproc 1M self-test execution failed (rc=%d): %s", exitCodeOrZero(inprocRes), stderrOrEmpty(inprocRes)))
	}

	var cudaJSON, inprocJSON struct {
		Sci string `json:"sci"`
	}
	if err := json.Unmarshal([]byte(colabcli.StripColabBanners(cudaRes.Stdout)), &cudaJSON); err != nil {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("parse CUDA self-test JSON: %w", err))
	}
	if err := json.Unmarshal([]byte(colabcli.StripColabBanners(inprocRes.Stdout)), &inprocJSON); err != nil {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("parse inproc self-test JSON: %w", err))
	}
	if cudaJSON.Sci == "" || cudaJSON.Sci != inprocJSON.Sci {
		return WithExitCode(ExitVerifyFail, fmt.Errorf("CUDA 1M self-test sci mismatch: cuda=%q inproc=%q", cudaJSON.Sci, inprocJSON.Sci))
	}
	return nil
}

type ephemeralEd25519 struct {
	Seed       []byte
	Pub        ed25519.PublicKey
	PubPath    string
	CleanupDir string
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

func applyCertFieldsToRunReport(rep *report.RunReport, cert *report.NativeTitanCertificate, edVerified bool, localStatus string) {
	if cert.Sequence != "" {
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
	if err != nil || rc != 0 {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibtitan verify %s failed (rc=%d, err=%v): %s", filepath.Base(certPath), rc, err, strings.TrimSpace(stderr)))
	}
	var out fibtitanVerifyJSON
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out); err != nil {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("parse local fibtitan verify JSON: %w", err))
	}
	if !out.Verified {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibtitan verify returned verified=false (status=%s)", out.Status))
	}
	return &out, nil
}

func (o *Orchestrator) verifyLocalFIBC(ctx context.Context, fibtitanBin, fibcPath string, challengePrimes int, merkleChunk, expectedMerkleRoot string) (*fibtitanVerifyJSON, error) {
	args := []string{"verify", fibcPath, "--challenge-primes", fmt.Sprintf("%d", challengePrimes), "--json"}
	if merkleChunk != "" && merkleChunk != "0" {
		args = append(args, "--merkle-chunk", merkleChunk)
		if expectedMerkleRoot != "" {
			args = append(args, "--merkle-root", expectedMerkleRoot)
		}
	}
	stdout, stderr, rc, err := o.LocalRunner(ctx, fibtitanBin, args)
	if err != nil || rc != 0 {
		return nil, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibtitan verify .fibc failed (rc=%d, err=%v): %s", rc, err, strings.TrimSpace(stderr)))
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
	if err != nil || rc != 0 {
		return rc, WithExitCode(ExitVerifyFail, fmt.Errorf("local fibcalc -compare-cert failed (rc=%d, err=%v): %s %s", rc, err, strings.TrimSpace(stdout), strings.TrimSpace(stderr)))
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

func exitCodeOrZero(r *colabcli.ExecResult) int {
	if r == nil {
		return -1
	}
	return r.ExitCode
}

func stderrOrEmpty(r *colabcli.ExecResult) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Stderr)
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

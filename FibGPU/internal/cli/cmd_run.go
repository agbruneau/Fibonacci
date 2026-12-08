package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/protocol"
)

const (
	workerWaitDelay    = 5 * time.Second
	maxWorkerStderrCap = 64 * 1024
)

type syncLimitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	cap int
}

func (l *syncLimitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rem := l.cap - l.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = l.buf.Write(p)
		} else {
			_, _ = l.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

func (l *syncLimitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

type workerProcess interface {
	Stdout() io.Reader
	Stdin() io.WriteCloser
	StderrText() string
	Wait() (exitCode int, err error)
	Kill() error
}

type runDeps struct {
	resolveWorkerBin     func(target, engine string) (string, error)
	resolveCUDASourceDir func() (string, error)
	resolveFibCPU        func(explicit string) (string, error)
	startWorker          func(ctx context.Context, bin string, args []string) (workerProcess, error)
	newColabClient       func(colabConfig string) *colab.Client
	colabPreflight       func(ctx context.Context, client *colab.Client, colabConfig string) error
	deployBinary         func(ctx context.Context, client *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error)
	deployRemoteBuild    func(ctx context.Context, client *colab.Client, opts colab.RemoteBuildOptions) (colab.DeployResult, error)
	streamExport         func(ctx context.Context, client *colab.Client, opts colab.ExportOptions) error
	removeRemoteTmp      func(ctx context.Context, client *colab.Client, session, remotePath string) error
	crossCheckFn         func(ctx context.Context, n uint64) (string, error)
	primeSource          io.Reader
}

func defaultRunDeps() runDeps {
	return runDeps{
		resolveWorkerBin:     resolveLocalWorkerBin,
		resolveCUDASourceDir: resolveLocalCUDASourceDir,
		resolveFibCPU:        oracle.ResolveFibCPUBin,
		startWorker:          startOSWorker,
		newColabClient: func(colabConfig string) *colab.Client {
			return colab.NewClient(colab.NewDefaultRunner(), colabConfig)
		},
		colabPreflight:    defaultColabRunPreflight,
		deployBinary:      colab.EnsureBinaryDeployed,
		deployRemoteBuild: colab.DeployRemoteBuild,
		streamExport:      colab.StreamRemoteFile,
		removeRemoteTmp:   colab.RemoveRemoteTemp,
	}
}

func runSubcommand(ctx context.Context, cfg RunConfig, streams IO) int {
	return runWithDeps(ctx, cfg, streams, defaultRunDeps())
}

func runWithDeps(ctx context.Context, cfg RunConfig, streams IO, deps runDeps) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}
	if cfg.Target == TargetColab && cfg.EffectiveEngine == EngineCUDACuFFT && !cfg.AllowSlowFP64 && isSlowFP64Accelerator(cfg.Accelerator) {
		RenderError(streams.Err, fmt.Sprintf("cuda-cufft on %s requires --allow-slow-fp64 (use cuda-ntt for native speed)", cfg.Accelerator))
		return ExitUsage
	}
	if cfg.RemoteBuild && (cfg.Target != TargetColab || cfg.EffectiveEngine == EngineCPUFlint) {
		RenderError(streams.Err, "--remote-build requires --target colab and a CUDA engine")
		return ExitUsage
	}
	if cfg.Target == TargetColab {
		return runColabWorker(ctx, cfg, streams, deps)
	}

	return runLocalWorker(ctx, cfg, streams, deps)
}

func runLocalWorker(ctx context.Context, cfg RunConfig, streams IO, deps runDeps) int {
	start := time.Now()
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	}

	workerBin, fibcpuBin, code, err := prepareLocalDependencies(cfg, deps)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return code
	}
	if fibcpuBin != "" {
		cfg.FibCPUBin = fibcpuBin
	}

	tmpBin, tmpDec, eErr := prepareLocalExportTemps(cfg)
	if eErr != nil {
		RenderError(streams.Err, eErr.Error())
		return ExitInfra
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if tmpBin != "" {
			_ = os.Remove(tmpBin)
		}
		if tmpDec != "" {
			_ = os.Remove(tmpDec)
		}
	}()

	if !cfg.Quiet {
		RenderProgress(streams.Err, fmt.Sprintf("computing F(%d) locally with %s", cfg.N, cfg.EffectiveEngine))
	}

	args := buildWorkerArgs(cfg, tmpBin, tmpDec)
	protoRes, pCode, pErr := executeWorkerProtocol(ctx, cfg, deps, workerBin, args)
	if pErr != nil {
		RenderError(streams.Err, pErr.Error())
		return pCode
	}

	if fErr := finalizeExportRenames(tmpBin, cfg.ExportBin, tmpDec, cfg.ExportDec); fErr != nil {
		RenderError(streams.Err, fErr.Error())
		return ExitInfra
	}
	committed = true

	res := buildRunResult(cfg, TargetLocal, protoRes, time.Since(start), 0)
	if wErr := RenderRun(streams.Out, res, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func runColabWorker(ctx context.Context, cfg RunConfig, streams IO, deps runDeps) int {
	start := time.Now()
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	}

	workerBin, fibcpuBin, code, err := prepareLocalDependencies(cfg, deps)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return code
	}
	if fibcpuBin != "" {
		cfg.FibCPUBin = fibcpuBin
	}

	client := resolveRunColabClient(cfg, deps)
	if !cfg.Quiet {
		RenderProgress(streams.Err, "running 0-CU Colab preflight checks")
	}
	preflight := deps.colabPreflight
	if preflight == nil {
		preflight = defaultColabRunPreflight
	}
	if pErr := preflight(ctx, client, cfg.ColabConfig); pErr != nil {
		pCode, msg := mapColabError(ctx, pErr)
		RenderError(streams.Err, msg)
		return pCode
	}

	usageBefore, uErr := client.Usage(ctx)
	if uErr != nil {
		uCode, msg := mapColabError(ctx, uErr)
		RenderError(streams.Err, msg)
		return uCode
	}

	acc := cfg.Accelerator
	if acc == "" {
		acc = AccelCPU
	}
	protoRes, rCode, rErr := executeColabSession(ctx, cfg, deps, client, acc, workerBin, streams)
	if rErr != nil {
		RenderError(streams.Err, rErr.Error())
		return rCode
	}

	usageAfter, afterErr := client.Usage(ctx)
	if afterErr != nil {
		aCode, msg := mapColabError(ctx, afterErr)
		RenderError(streams.Err, msg)
		return aCode
	}
	cuDelta := colab.ComputeCUDelta(usageBefore.Balance, usageAfter.Balance)

	res := buildRunResult(cfg, acc, protoRes, time.Since(start), cuDelta)
	if wErr := RenderRun(streams.Out, res, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func executeColabSession(
	ctx context.Context,
	cfg RunConfig,
	deps runDeps,
	client *colab.Client,
	acc string,
	workerBin string,
	streams IO,
) (protoRes protocol.Result, code int, err error) {
	if !cfg.Quiet {
		RenderProgress(streams.Err, fmt.Sprintf("provisioning Colab session (%s)", acc))
	}
	guard, _, provErr := colab.ProvisionSession(ctx, client, colab.ProvisionOptions{
		Session:     cfg.Session,
		Accelerator: acc,
		HighMem:     cfg.HighMem,
		Keep:        cfg.Keep,
	}, streams.Err)
	if provErr != nil {
		gCode, msg := mapColabError(ctx, provErr)
		return protocol.Result{}, gCode, errors.New(msg)
	}
	defer func() { _ = guard.Close() }()

	remoteBinTmp, remoteDecTmp := buildRemoteExportTemps(cfg)
	defer func() {
		cleanupColabExportTemps(ctx, deps, client, guard.SessionName(), remoteBinTmp, remoteDecTmp)
	}()

	remotePath, dCode, dErr := deployColabWorker(ctx, cfg, deps, client, guard.SessionName(), workerBin, streams)
	if dErr != nil {
		return protocol.Result{}, dCode, dErr
	}

	if !cfg.Quiet {
		RenderProgress(streams.Err, fmt.Sprintf("computing F(%d) on Colab (%s) with %s", cfg.N, acc, cfg.EffectiveEngine))
	}
	protoRes, rCode, rErr := runColabWorkerStream(
		ctx, cfg, deps, client, guard.SessionName(), remotePath, remoteBinTmp, remoteDecTmp, streams)
	if rErr != nil {
		return protocol.Result{}, rCode, rErr
	}
	return protoRes, ExitOK, nil
}

func buildRemoteExportTemps(cfg RunConfig) (remoteBinTmp, remoteDecTmp string) {
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	stamp := fmt.Sprintf("%d-%d-%s", os.Getpid(), time.Now().UnixNano(), hex.EncodeToString(rnd[:]))
	if cfg.ExportBin != "" {
		ext := ".fibc"
		if cfg.Zstd {
			ext = ".fibc.zst"
		}
		remoteBinTmp = colab.RemoteExportTempPath("export-" + stamp + ext)
	}
	if cfg.ExportDec != "" {
		remoteDecTmp = colab.RemoteExportTempPath("export-" + stamp + ".dec")
	}
	return remoteBinTmp, remoteDecTmp
}

func cleanupColabExportTemps(
	ctx context.Context,
	deps runDeps,
	client *colab.Client,
	session string,
	remoteBinTmp string,
	remoteDecTmp string,
) {
	if remoteBinTmp == "" && remoteDecTmp == "" {
		return
	}
	removeFn := deps.removeRemoteTmp
	if removeFn == nil {
		removeFn = colab.RemoveRemoteTemp
	}
	cleanCtx := context.WithoutCancel(ctx)
	if remoteBinTmp != "" {
		_ = removeFn(cleanCtx, client, session, remoteBinTmp)
	}
	if remoteDecTmp != "" {
		_ = removeFn(cleanCtx, client, session, remoteDecTmp)
	}
}

func resolveRunColabClient(cfg RunConfig, deps runDeps) *colab.Client {
	if deps.newColabClient != nil {
		return deps.newColabClient(cfg.ColabConfig)
	}
	return colab.NewClient(colab.NewDefaultRunner(), cfg.ColabConfig)
}

func defaultColabRunPreflight(ctx context.Context, client *colab.Client, colabConfig string) error {
	report := colab.RunDoctor(ctx, colab.DoctorOptions{
		ColabConfig: colabConfig,
		Runner:      client.Runner,
	})
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if !report.AllOK() {
		var failed []string
		for i := range report.Checks {
			if !report.Checks[i].OK {
				failed = append(failed, report.Checks[i].ID)
			}
		}
		return fmt.Errorf("%w: colab doctor preflight failed: %s", colab.ErrInfra, strings.Join(failed, ", "))
	}
	return nil
}

func deployColabWorker(
	ctx context.Context,
	cfg RunConfig,
	deps runDeps,
	client *colab.Client,
	session string,
	workerArtifact string,
	streams IO,
) (remotePath string, code int, err error) {
	if cfg.RemoteBuild {
		if !cfg.Quiet {
			RenderProgress(streams.Err, fmt.Sprintf("streaming CUDA sources and building remotely on session %s", session))
		}
		remoteBuildFn := deps.deployRemoteBuild
		if remoteBuildFn == nil {
			remoteBuildFn = colab.DeployRemoteBuild
		}
		res, dErr := remoteBuildFn(ctx, client, colab.RemoteBuildOptions{
			Session:    session,
			SourceDir:  workerArtifact,
			RemotePath: colab.RemoteWorkerPath("fib_cuda"),
		})
		if dErr != nil {
			dCode, msg := mapColabError(ctx, dErr)
			return "", dCode, errors.New(msg)
		}
		return res.RemotePath, ExitOK, nil
	}

	if !cfg.Quiet {
		RenderProgress(streams.Err, fmt.Sprintf("deploying %s to session %s", filepath.Base(workerArtifact), session))
	}
	deployFn := deps.deployBinary
	if deployFn == nil {
		deployFn = colab.EnsureBinaryDeployed
	}
	res, dErr := deployFn(ctx, client, colab.DeployOptions{
		Session:    session,
		LocalPath:  workerArtifact,
		RemotePath: colab.RemoteWorkerPath(filepath.Base(workerArtifact)),
	})
	if dErr != nil {
		dCode, msg := mapColabError(ctx, dErr)
		return "", dCode, errors.New(msg)
	}
	return res.RemotePath, ExitOK, nil
}

func runColabWorkerStream(
	ctx context.Context,
	cfg RunConfig,
	deps runDeps,
	client *colab.Client,
	session string,
	remotePath string,
	remoteBinTmp string,
	remoteDecTmp string,
	streams IO,
) (protoRes protocol.Result, code int, err error) {
	remoteArgs := append([]string{remotePath}, buildRemoteWorkerArgs(cfg, remoteBinTmp, remoteDecTmp)...)

	sshCtx, sshCancel := context.WithCancel(ctx)
	stream, sErr := client.SSHStream(sshCtx, session, false, remoteArgs...)
	if sErr != nil {
		sshCancel()
		sCode, msg := mapColabError(ctx, sErr)
		return protocol.Result{}, sCode, errors.New(msg)
	}
	if stream == nil || stream.Stdout == nil || stream.Stdin == nil || stream.Wait == nil {
		closeColabStream(stream)
		sshCancel()
		return protocol.Result{}, ExitInfra, errors.New("incomplete Colab SSH stream")
	}
	proc := newColabStreamWorkerProc(stream, sshCancel)
	protoRes, rCode, rErr := runProtocolOnWorker(ctx, cfg, deps, proc)
	if rErr != nil {
		return protocol.Result{}, rCode, rErr
	}

	streamFn := deps.streamExport
	if streamFn == nil {
		streamFn = colab.StreamRemoteFile
	}
	if cfg.ExportBin != "" {
		if !cfg.Quiet {
			RenderProgress(streams.Err, fmt.Sprintf("streaming binary export from %s to %s", session, cfg.ExportBin))
		}
		if eErr := streamFn(ctx, client, colab.ExportOptions{
			Session:    session,
			RemotePath: remoteBinTmp,
			LocalPath:  cfg.ExportBin,
		}); eErr != nil {
			eCode, msg := mapColabError(ctx, eErr)
			return protocol.Result{}, eCode, errors.New(msg)
		}
	}
	if cfg.ExportDec != "" {
		if !cfg.Quiet {
			RenderProgress(streams.Err, fmt.Sprintf("streaming decimal export from %s to %s", session, cfg.ExportDec))
		}
		if eErr := streamFn(ctx, client, colab.ExportOptions{
			Session:    session,
			RemotePath: remoteDecTmp,
			LocalPath:  cfg.ExportDec,
		}); eErr != nil {
			eCode, msg := mapColabError(ctx, eErr)
			return protocol.Result{}, eCode, errors.New(msg)
		}
	}
	return protoRes, ExitOK, nil
}

func buildRunResult(cfg RunConfig, accelerator string, protoRes protocol.Result, elapsed time.Duration, cuDelta float64) RunResult {
	return RunResult{
		N:                    protoRes.N,
		Engine:               protoRes.Engine,
		Target:               cfg.Target,
		Accelerator:          accelerator,
		Bitlen:               protoRes.Bitlen,
		NumLimbs:             protoRes.NumLimbs,
		SHA256:               protoRes.SHA256,
		Top18Digits:          protoRes.Top18Digits,
		Mod10e18:             protoRes.Mod10e18,
		MaxROE:               protoRes.MaxROE,
		Verified:             true,
		ChallengePrimesCount: protoRes.ChallengePrimesCount,
		CassiniOK:            protoRes.CassiniOK,
		DoublingOK:           protoRes.DoublingOK,
		FibCPUCrossCheck:     protoRes.FibCPUCrossCheck,
		ComputeMS:            protoRes.ComputeMS,
		VerifyMS:             protoRes.VerifyMS,
		WallMS:               float64(elapsed.Microseconds()) / 1000.0,
		CUDelta:              cuDelta,
	}
}

func prepareLocalDependencies(cfg RunConfig, deps runDeps) (workerArtifact, fibcpuBin string, code int, err error) {
	if cfg.Target == TargetColab && cfg.RemoteBuild {
		resolveSource := deps.resolveCUDASourceDir
		if resolveSource == nil {
			resolveSource = resolveLocalCUDASourceDir
		}
		srcDir, sErr := resolveSource()
		if sErr != nil {
			return "", "", ExitInfra, sErr
		}
		workerArtifact = srcDir
	} else {
		resolveWorker := deps.resolveWorkerBin
		if resolveWorker == nil {
			resolveWorker = resolveLocalWorkerBin
		}
		workerBin, wErr := resolveWorker(cfg.Target, cfg.EffectiveEngine)
		if wErr != nil {
			return "", "", ExitInfra, wErr
		}
		workerArtifact = workerBin
	}

	fibcpuBin = cfg.FibCPUBin
	if !cfg.NoFibCPU && deps.crossCheckFn == nil {
		resolveFG := deps.resolveFibCPU
		if resolveFG == nil {
			resolveFG = oracle.ResolveFibCPUBin
		}
		resolved, fErr := resolveFG(cfg.FibCPUBin)
		if fErr != nil {
			return "", "", ExitInfra, fErr
		}
		fibcpuBin = resolved
	}

	if dErr := validateExportDest(cfg.ExportBin); dErr != nil {
		return "", "", ExitInfra, dErr
	}
	if dErr := validateExportDest(cfg.ExportDec); dErr != nil {
		return "", "", ExitInfra, dErr
	}
	return workerArtifact, fibcpuBin, ExitOK, nil
}

func validateExportDest(dest string) error {
	if dest == "" {
		return nil
	}
	info, err := os.Stat(dest)
	if err == nil && info.IsDir() {
		return fmt.Errorf("export path %q is a directory", dest)
	}
	dir := filepath.Dir(dest)
	dirInfo, dirErr := os.Stat(dir)
	if dirErr != nil || !dirInfo.IsDir() {
		return fmt.Errorf("export parent directory %q is invalid or missing", dir)
	}
	return nil
}

func prepareLocalExportTemps(cfg RunConfig) (tmpBin, tmpDec string, err error) {
	if cfg.ExportBin != "" {
		tmpBin, err = createAdjacentTemp(cfg.ExportBin)
		if err != nil {
			return "", "", err
		}
	}
	if cfg.ExportDec != "" {
		tmpDec, err = createAdjacentTemp(cfg.ExportDec)
		if err != nil {
			if tmpBin != "" {
				_ = os.Remove(tmpBin)
			}
			return "", "", err
		}
	}
	return tmpBin, tmpDec, nil
}

func createAdjacentTemp(dest string) (string, error) {
	dir := filepath.Dir(dest)
	f, err := os.CreateTemp(dir, ".fibgpu-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp export in %q: %w", dir, err)
	}
	name := f.Name()
	if cErr := f.Close(); cErr != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("close temp export %q: %w", name, cErr)
	}
	return name, nil
}

func finalizeExportRenames(tmpBin, dstBin, tmpDec, dstDec string) error {
	if tmpBin != "" {
		if err := os.Rename(tmpBin, dstBin); err != nil {
			return fmt.Errorf("finalize --export-bin %q: %w", dstBin, err)
		}
	}
	if tmpDec != "" {
		if err := os.Rename(tmpDec, dstDec); err != nil {
			return fmt.Errorf("finalize --export-dec %q: %w", dstDec, err)
		}
	}
	return nil
}

func buildCUDAWorkerArgs(cfg RunConfig, mode, exportBin string) []string {
	args := []string{
		"--mode", mode,
		"--n", strconv.FormatUint(cfg.N, 10),
	}
	if mode == "cufft" && cfg.AllowSlowFP64 {
		args = append(args, "--allow-slow-fp64")
	}
	if exportBin != "" {
		args = append(args, "--export-bin", exportBin)
	}
	if cfg.Zstd {
		args = append(args, "--zstd")
	}
	return args
}

func buildWorkerArgs(cfg RunConfig, tmpBin, tmpDec string) []string {
	switch cfg.EffectiveEngine {
	case EngineCUDACuFFT:
		return buildCUDAWorkerArgs(cfg, "cufft", tmpBin)
	case EngineCUDANTT:
		return buildCUDAWorkerArgs(cfg, "ntt", tmpBin)
	default:
		return buildFlintWorkerArgs(cfg, tmpBin, tmpDec)
	}
}

func buildRemoteWorkerArgs(cfg RunConfig, remoteBinTmp, remoteDecTmp string) []string {
	switch cfg.EffectiveEngine {
	case EngineCUDACuFFT:
		return buildCUDAWorkerArgs(cfg, "cufft", remoteBinTmp)
	case EngineCUDANTT:
		return buildCUDAWorkerArgs(cfg, "ntt", remoteBinTmp)
	default:
		args := []string{"--n", strconv.FormatUint(cfg.N, 10)}
		if cfg.Threads > 0 {
			args = append(args, "--threads", strconv.Itoa(cfg.Threads))
		}
		if remoteBinTmp != "" {
			args = append(args, "--export-bin", remoteBinTmp)
		}
		if cfg.Zstd {
			args = append(args, "--zstd")
		}
		if remoteDecTmp != "" {
			args = append(args, "--export-dec", remoteDecTmp)
		}
		return args
	}
}

func buildFlintWorkerArgs(cfg RunConfig, tmpBin, tmpDec string) []string {
	args := []string{
		"--n", strconv.FormatUint(cfg.N, 10),
		"--threads", strconv.Itoa(cfg.Threads),
	}
	if tmpBin != "" {
		args = append(args, "--export-bin", tmpBin)
	}
	if cfg.Zstd {
		args = append(args, "--zstd")
	}
	if tmpDec != "" {
		args = append(args, "--export-dec", tmpDec)
	}
	return args
}

func executeWorkerProtocol(
	ctx context.Context,
	cfg RunConfig,
	deps runDeps,
	workerBin string,
	args []string,
) (protocol.Result, int, error) {
	starter := deps.startWorker
	if starter == nil {
		starter = startOSWorker
	}
	proc, sErr := starter(ctx, workerBin, args)
	if sErr != nil {
		if ctx.Err() != nil {
			return protocol.Result{}, ExitTimeoutOrCanceled, ctx.Err()
		}
		return protocol.Result{}, ExitInfra, fmt.Errorf("start worker %s: %w", workerBin, sErr)
	}

	return runProtocolOnWorker(ctx, cfg, deps, proc)
}

func runProtocolOnWorker(
	ctx context.Context,
	cfg RunConfig,
	deps runDeps,
	proc workerProcess,
) (protocol.Result, int, error) {
	protoCfg := protocol.Config{
		N:              cfg.N,
		ExpectedEngine: cfg.EffectiveEngine,
		FibCPUBin:      cfg.FibCPUBin,
		NoFibCPU:       cfg.NoFibCPU,
		PrimeSource:    deps.primeSource,
		CrossCheckFn:   deps.crossCheckFn,
	}

	protoRes, protoErr := protocol.RunSession(ctx, protoCfg, proc.Stdout(), proc.Stdin())
	killedByOrchestrator := false
	if protoErr != nil && !errors.Is(protoErr, protocol.ErrUnexpectedWorkerEOF) {
		// Kill immediately before Wait so post-PROOF exports cannot run on verification failure.
		// When stdout already reached EOF (worker exited before COMMIT/PROOF), wait without
		// canceling the transport so the worker's real exit code (3 or 4) is preserved.
		killedByOrchestrator = true
		_ = proc.Kill()
	}

	workerCode, waitErr := proc.Wait()
	canceledOrTimedOut := (ctx.Err() != nil) ||
		errors.Is(protoErr, context.Canceled) ||
		errors.Is(protoErr, context.DeadlineExceeded) ||
		(!killedByOrchestrator && (errors.Is(waitErr, context.Canceled) || errors.Is(waitErr, context.DeadlineExceeded)))

	mapped := protocol.MapWorkerExit(workerCode, canceledOrTimedOut, protoErr)
	if mapped != ExitOK {
		return protocol.Result{}, mapped, formatWorkerFailure(protoErr, waitErr, proc.StderrText())
	}
	return protoRes, ExitOK, nil
}

func formatWorkerFailure(protoErr, waitErr error, stderrText string) error {
	detail := strings.TrimSpace(stderrText)
	if protoErr != nil {
		if errors.Is(protoErr, protocol.ErrUnexpectedWorkerEOF) && detail != "" {
			return fmt.Errorf("%s", firstLine(detail))
		}
		if detail != "" {
			return fmt.Errorf("%w (%s)", protoErr, firstLine(detail))
		}
		return protoErr
	}
	if detail != "" {
		return fmt.Errorf("%s", firstLine(detail))
	}
	if waitErr != nil {
		return waitErr
	}
	return errors.New("worker exited with failure")
}

func firstLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			return t
		}
	}
	return strings.TrimSpace(s)
}

func resolveLocalWorkerBin(target, engine string) (string, error) {
	return resolveWorkerBinForHost(runtime.GOOS, target, engine)
}

func resolveWorkerBinForHost(hostGOOS, target, engine string) (string, error) {
	var name, buildHint string
	switch engine {
	case EngineCPUFlint:
		name = "fib_flint"
		buildHint = "scripts/build-flint-wsl.sh (or make build-flint)"
	case EngineCUDACuFFT, EngineCUDANTT:
		name = "fib_cuda"
		buildHint = "scripts/build-cuda-wsl.sh (or make build-cuda)"
	default:
		return "", fmt.Errorf("unsupported local worker engine %q", engine)
	}
	if hostGOOS == "windows" && target == TargetLocal {
		name += ".exe"
	}

	var candidates []string
	if exe, err := os.Executable(); err == nil {
		if resolved, sErr := filepath.EvalSymlinks(exe); sErr == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == "build" {
			candidates = append(candidates, filepath.Join(dir, name))
		}
	}
	candidates = append(candidates, filepath.Join("build", name))

	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err != nil || info.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return cand, nil
	}
	return "", fmt.Errorf("worker binary %s not found; run %s", name, buildHint)
}

func resolveLocalCUDASourceDir() (string, error) {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		if resolved, sErr := filepath.EvalSymlinks(exe); sErr == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == "build" {
			candidates = append(candidates, filepath.Join(filepath.Dir(dir), "engines", "cuda"))
		}
	}
	candidates = append(candidates, filepath.Join("engines", "cuda"))

	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err != nil || !info.IsDir() {
			continue
		}
		mkInfo, mErr := os.Stat(filepath.Join(cand, "Makefile"))
		if mErr != nil || mkInfo.IsDir() {
			continue
		}
		return cand, nil
	}
	return "", errors.New("CUDA source directory engines/cuda (with Makefile) not found")
}

type osWorkerProcess struct {
	cmd    *exec.Cmd
	stdout io.ReadCloser
	stdin  io.WriteCloser
	stderr syncLimitedBuffer
}

func startOSWorker(ctx context.Context, bin string, args []string) (workerProcess, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, "./fib_flint")
	cmd.Path = bin
	cmd.Args = append([]string{bin}, args...)
	cmd.WaitDelay = workerWaitDelay
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = stdout.Close()
		return nil, err
	}
	proc := &osWorkerProcess{
		cmd:    cmd,
		stdout: stdout,
		stdin:  stdin,
		stderr: syncLimitedBuffer{cap: maxWorkerStderrCap},
	}
	cmd.Stderr = &proc.stderr
	if sErr := cmd.Start(); sErr != nil {
		_ = stdout.Close()
		_ = stdin.Close()
		return nil, sErr
	}
	return proc, nil
}

func (p *osWorkerProcess) Stdout() io.Reader {
	return p.stdout
}

func (p *osWorkerProcess) Stdin() io.WriteCloser {
	return p.stdin
}

func (p *osWorkerProcess) StderrText() string {
	return p.stderr.String()
}

func (p *osWorkerProcess) Wait() (int, error) {
	err := p.cmd.Wait()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), err
	}
	return -1, err
}

func (p *osWorkerProcess) Kill() error {
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Kill()
	}
	return nil
}

func closeColabStream(stream *colab.Stream) {
	if stream == nil {
		return
	}
	if stream.Stdin != nil {
		_ = stream.Stdin.Close()
	}
	if stream.Stdout != nil {
		_ = stream.Stdout.Close()
	}
	if stream.Stderr != nil {
		_ = stream.Stderr.Close()
	}
}

type colabStreamWorkerProc struct {
	stream   *colab.Stream
	cancel   context.CancelFunc
	errBuf   syncLimitedBuffer
	stderrWG sync.WaitGroup
}

func newColabStreamWorkerProc(stream *colab.Stream, cancel context.CancelFunc) *colabStreamWorkerProc {
	w := &colabStreamWorkerProc{
		stream: stream,
		cancel: cancel,
		errBuf: syncLimitedBuffer{cap: maxWorkerStderrCap},
	}
	if stream != nil && stream.Stderr != nil {
		w.stderrWG.Add(1)
		go func() {
			defer w.stderrWG.Done()
			_, _ = io.Copy(&w.errBuf, stream.Stderr)
		}()
	}
	return w
}

func (w *colabStreamWorkerProc) Stdout() io.Reader {
	return w.stream.Stdout
}

func (w *colabStreamWorkerProc) Stdin() io.WriteCloser {
	return w.stream.Stdin
}

func (w *colabStreamWorkerProc) StderrText() string {
	return w.errBuf.String()
}

func (w *colabStreamWorkerProc) Wait() (int, error) {
	if w.cancel != nil {
		defer w.cancel()
	}
	w.stderrWG.Wait()
	if w.stream == nil || w.stream.Wait == nil {
		return -1, errors.New("missing stream Wait")
	}
	return w.stream.Wait()
}

func (w *colabStreamWorkerProc) Kill() error {
	if w.cancel != nil {
		w.cancel()
	}
	if w.stream != nil && w.stream.Stdin != nil {
		return w.stream.Stdin.Close()
	}
	return nil
}

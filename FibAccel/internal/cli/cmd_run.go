package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibAccel/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibAccel/internal/protocol"
)

type workerProcess interface {
	Stdout() io.Reader
	Stdin() io.WriteCloser
	StderrText() string
	Wait() (exitCode int, err error)
	Kill() error
}

type runDeps struct {
	resolveWorkerBin func(engine string) (string, error)
	resolveFibGo     func(explicit string) (string, error)
	startWorker      func(ctx context.Context, bin string, args []string) (workerProcess, error)
	crossCheckFn     func(ctx context.Context, n uint64) (string, error)
	primeSource      io.Reader
}

func defaultRunDeps() runDeps {
	return runDeps{
		resolveWorkerBin: resolveLocalWorkerBin,
		resolveFibGo:     oracle.ResolveFibGoBin,
		startWorker:      startOSWorker,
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
	if cfg.EffectiveEngine == EngineAutoGPU {
		RenderError(streams.Err, fmt.Sprintf("GPU engines are not yet available in J0 (target=%s, accelerator=%s)", cfg.Target, cfg.Accelerator))
		return ExitInfra
	}
	if cfg.Target != TargetLocal {
		RenderError(streams.Err, fmt.Sprintf("colab execution is not yet implemented (target=%s, engine=%s)", cfg.Target, cfg.EffectiveEngine))
		return ExitInfra
	}
	if cfg.EffectiveEngine != EngineCPUFlint {
		RenderError(streams.Err, fmt.Sprintf("local engine %s requires GPU worker (not yet available in J0)", cfg.EffectiveEngine))
		return ExitInfra
	}

	return runLocalCPUFlint(ctx, cfg, streams, deps)
}

func runLocalCPUFlint(ctx context.Context, cfg RunConfig, streams IO, deps runDeps) int {
	start := time.Now()
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	}

	workerBin, code, err := prepareLocalDependencies(cfg, deps)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return code
	}

	tmpBin, tmpDec, eErr := prepareLocalExportTemps(cfg)
	if eErr != nil {
		RenderError(streams.Err, eErr.Error())
		return ExitInfra
	}
	cleanTemps := func() {
		if tmpBin != "" {
			_ = os.Remove(tmpBin)
		}
		if tmpDec != "" {
			_ = os.Remove(tmpDec)
		}
	}

	if !cfg.Quiet {
		RenderProgress(streams.Err, fmt.Sprintf("computing F(%d) locally with %s", cfg.N, cfg.EffectiveEngine))
	}

	args := buildFlintWorkerArgs(cfg, tmpBin, tmpDec)
	protoRes, pCode, pErr := executeWorkerProtocol(ctx, cfg, deps, workerBin, args)
	if pErr != nil {
		cleanTemps()
		RenderError(streams.Err, pErr.Error())
		return pCode
	}

	if fErr := finalizeExportRenames(tmpBin, cfg.ExportBin, tmpDec, cfg.ExportDec); fErr != nil {
		cleanTemps()
		RenderError(streams.Err, fErr.Error())
		return ExitInfra
	}

	res := RunResult{
		N:                    protoRes.N,
		Engine:               protoRes.Engine,
		Target:               cfg.Target,
		Accelerator:          TargetLocal,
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
		FibGoCrossCheck:      protoRes.FibGoCrossCheck,
		ComputeMS:            protoRes.ComputeMS,
		VerifyMS:             protoRes.VerifyMS,
		WallMS:               float64(time.Since(start).Microseconds()) / 1000.0,
		CUDelta:              0,
	}
	if wErr := RenderRun(streams.Out, res, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func prepareLocalDependencies(cfg RunConfig, deps runDeps) (workerBin string, code int, err error) {
	resolveWorker := deps.resolveWorkerBin
	if resolveWorker == nil {
		resolveWorker = resolveLocalWorkerBin
	}
	workerBin, wErr := resolveWorker(cfg.EffectiveEngine)
	if wErr != nil {
		return "", ExitInfra, wErr
	}

	if !cfg.NoFibGo && deps.crossCheckFn == nil {
		resolveFG := deps.resolveFibGo
		if resolveFG == nil {
			resolveFG = oracle.ResolveFibGoBin
		}
		if _, fErr := resolveFG(cfg.FibGoBin); fErr != nil {
			return "", ExitInfra, fErr
		}
	}

	if dErr := validateExportDest(cfg.ExportBin); dErr != nil {
		return "", ExitInfra, dErr
	}
	if dErr := validateExportDest(cfg.ExportDec); dErr != nil {
		return "", ExitInfra, dErr
	}
	return workerBin, ExitOK, nil
}

func validateExportDest(dest string) error {
	if dest == "" {
		return nil
	}
	info, err := os.Stat(dest)
	if err == nil && info.IsDir() {
		return fmt.Errorf("export path %q is a directory", dest)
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
	f, err := os.CreateTemp(dir, ".fibaccel-*.tmp")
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

	protoCfg := protocol.Config{
		N:              cfg.N,
		ExpectedEngine: cfg.EffectiveEngine,
		FibGoBin:       cfg.FibGoBin,
		NoFibGo:        cfg.NoFibGo,
		PrimeSource:    deps.primeSource,
		CrossCheckFn:   deps.crossCheckFn,
	}

	protoRes, protoErr := protocol.RunSession(ctx, protoCfg, proc.Stdout(), proc.Stdin())
	if protoErr != nil {
		// Kill immediately before Wait so post-PROOF exports cannot run on verification failure.
		_ = proc.Kill()
	}

	workerCode, waitErr := proc.Wait()
	canceledOrTimedOut := (ctx.Err() != nil) ||
		errors.Is(protoErr, context.Canceled) ||
		errors.Is(protoErr, context.DeadlineExceeded) ||
		errors.Is(waitErr, context.Canceled) ||
		errors.Is(waitErr, context.DeadlineExceeded)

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

func resolveLocalWorkerBin(engine string) (string, error) {
	if engine != EngineCPUFlint {
		return "", fmt.Errorf("unsupported local worker engine %q", engine)
	}
	name := "fib_flint"
	if runtime.GOOS == "windows" {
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
	return "", fmt.Errorf("worker binary %s not found; run scripts/build-flint-wsl.sh (or make build-flint)", name)
}

type osWorkerProcess struct {
	cmd    *exec.Cmd
	stdout io.ReadCloser
	stdin  io.WriteCloser
	stderr bytes.Buffer
}

func startOSWorker(ctx context.Context, bin string, args []string) (workerProcess, error) {
	cmd := exec.CommandContext(ctx, "./fib_flint")
	cmd.Path = bin
	cmd.Args = append([]string{bin}, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	proc := &osWorkerProcess{
		cmd:    cmd,
		stdout: stdout,
		stdin:  stdin,
	}
	cmd.Stderr = &proc.stderr
	if sErr := cmd.Start(); sErr != nil {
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

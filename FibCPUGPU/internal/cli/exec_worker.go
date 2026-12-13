package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

const maxWorkerStderrBytes = 8192

type cpuWorkerSpec struct {
	binPath string
	useWSL  bool
	wslExe  string
}

type workerResolverDeps struct {
	goos     string
	workers  sysinfo.WorkersInfo
	findBin  func(string) string
	lookExe  func(string) (string, error)
	toWSL    func(context.Context, string) (string, error)
	probeGPU func(context.Context) (string, uint64)
}

func defaultWorkerDeps(ctx context.Context) workerResolverDeps {
	return workerResolverDeps{
		goos:     runtime.GOOS,
		workers:  sysinfo.ResolveWorkers(ctx),
		findBin:  findWorkerFallback,
		lookExe:  exec.LookPath,
		toWSL:    sysinfo.ToWSLPath,
		probeGPU: sysinfo.ProbeGPU,
	}
}

func resolveCPUWorkerSpec(ctx context.Context, needWSL bool) (cpuWorkerSpec, error) {
	return selectCPUWorkerSpec(ctx, defaultWorkerDeps(ctx), needWSL)
}

func selectWSLWorkerSpec(ctx context.Context, deps workerResolverDeps, bin, binLabel, reason string) (cpuWorkerSpec, error) {
	wslExe, err := deps.lookExe("wsl.exe")
	if err != nil {
		return cpuWorkerSpec{}, fmt.Errorf("%w: wsl.exe unavailable for %s: %w", protocol.ErrWorkerInfra, reason, err)
	}
	linuxBin := bin
	if linuxBin == "" {
		linuxBin = deps.findBin(binLabel)
	}
	if linuxBin == "" {
		return cpuWorkerSpec{}, fmt.Errorf("%w: build/%s unavailable for %s", protocol.ErrWorkerInfra, binLabel, reason)
	}
	wslBinPath, pErr := deps.toWSL(ctx, linuxBin)
	if pErr != nil {
		return cpuWorkerSpec{}, fmt.Errorf("%w: convert worker path for WSL2: %w", protocol.ErrWorkerInfra, pErr)
	}
	return cpuWorkerSpec{binPath: wslBinPath, useWSL: true, wslExe: wslExe}, nil
}

func selectCPUWorkerSpec(ctx context.Context, deps workerResolverDeps, needWSL bool) (cpuWorkerSpec, error) {
	if deps.goos != "windows" {
		bin := deps.workers.CPUBin
		if !deps.workers.CPUOK {
			bin = deps.findBin("fibcpugpu-cpu")
		}
		if bin == "" {
			return cpuWorkerSpec{}, fmt.Errorf("%w: build/fibcpugpu-cpu not found", protocol.ErrWorkerInfra)
		}
		return cpuWorkerSpec{binPath: bin}, nil
	}

	if !needWSL {
		bin := deps.workers.CPUBin
		if !deps.workers.CPUOK {
			bin = deps.findBin("fibcpugpu-cpu.exe")
		}
		if bin == "" {
			return cpuWorkerSpec{}, fmt.Errorf("%w: build/fibcpugpu-cpu.exe not found", protocol.ErrWorkerInfra)
		}
		return cpuWorkerSpec{binPath: bin}, nil
	}

	return selectWSLWorkerSpec(ctx, deps, "", "fibcpugpu-cpu", "WSL2 fallback")
}

func selectCUDAWorkerSpec(ctx context.Context, deps workerResolverDeps) (cpuWorkerSpec, error) {
	bin := deps.workers.CUDABin
	if !deps.workers.CUDAOK {
		bin = deps.findBin("fibcpugpu-cuda")
	}
	if bin == "" {
		return cpuWorkerSpec{}, fmt.Errorf("%w: worker_cuda unavailable: build/fibcpugpu-cuda not found", protocol.ErrWorkerInfra)
	}
	if deps.goos != "windows" {
		return cpuWorkerSpec{binPath: bin}, nil
	}
	return selectWSLWorkerSpec(ctx, deps, bin, "fibcpugpu-cuda", "CUDA WSL2 execution")
}

func findWorkerFallback(name string) string {
	var dirs []string
	if exe, err := os.Executable(); err == nil && exe != "" {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		dirs = append(dirs,
			filepath.Join(wd, "build"),
			filepath.Join(wd, "..", "build"),
			filepath.Join(wd, "..", "..", "build"),
			wd,
		)
	}
	for _, d := range dirs {
		cand := filepath.Join(d, name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func translateWorkerPathArg(ctx context.Context, spec cpuWorkerSpec, hostPath string) (string, error) {
	if hostPath == "" || !spec.useWSL {
		return hostPath, nil
	}
	absPath, err := filepath.Abs(hostPath)
	if err == nil {
		hostPath = absPath
	}
	wslPath, pErr := sysinfo.ToWSLPath(ctx, hostPath)
	if pErr != nil {
		return "", fmt.Errorf("%w: translate path %q for WSL2: %w", protocol.ErrWorkerInfra, hostPath, pErr)
	}
	return wslPath, nil
}

func buildWorkerCmd(ctx context.Context, spec cpuWorkerSpec, workerArgs []string) *exec.Cmd {
	if spec.useWSL {
		allArgs := make([]string, 0, 2+len(workerArgs))
		allArgs = append(allArgs, "-e", spec.binPath)
		allArgs = append(allArgs, workerArgs...)
		cmd := exec.CommandContext(ctx, "./wsl.exe", allArgs...)
		cmd.Path = spec.wslExe
		return cmd
	}
	argv0 := "./" + filepath.Base(spec.binPath)
	if argv0 == "./." || argv0 == "./" {
		argv0 = "./fibcpugpu-cpu"
	}
	cmd := exec.CommandContext(ctx, argv0, workerArgs...)
	cmd.Path = spec.binPath
	return cmd
}

type boundedStderr struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *boundedStderr) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := maxWorkerStderrBytes - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = b.buf.Write(p[:rem])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *boundedStderr) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

func runWorkerModeA(ctx context.Context, spec cpuWorkerSpec, workerArgs []string, protoCfg protocol.Config, needStdin bool) (protocol.Result, int, error) {
	cmd := buildWorkerCmd(ctx, spec, workerArgs)
	var errCap boundedStderr
	cmd.Stderr = &errCap

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return protocol.Result{}, ExitInfra, fmt.Errorf("%w: worker stdout pipe: %w", protocol.ErrWorkerInfra, err)
	}
	var stdinPipe io.WriteCloser
	if needStdin {
		stdinPipe, err = cmd.StdinPipe()
		if err != nil {
			return protocol.Result{}, ExitInfra, fmt.Errorf("%w: worker stdin pipe: %w", protocol.ErrWorkerInfra, err)
		}
	}
	if sErr := cmd.Start(); sErr != nil {
		if ctx.Err() != nil {
			_, msg := checkCanceledOrExpired(ctx)
			return protocol.Result{}, ExitCanceled, errors.New(msg)
		}
		return protocol.Result{}, ExitInfra, fmt.Errorf("%w: start cpu worker: %w", protocol.ErrWorkerInfra, sErr)
	}

	res, protoErr := protocol.RunSession(ctx, protoCfg, stdoutPipe, stdinPipe)
	if stdinPipe != nil {
		_ = stdinPipe.Close()
	}

	waitErr := cmd.Wait()
	return finalizeModeAOutcome(ctx, res, waitErr, protoErr, errCap.String())
}

func finalizeModeAOutcome(ctx context.Context, res protocol.Result, waitErr, protoErr error, stderrText string) (protocol.Result, int, error) {
	workerCode := extractProcessExitCode(waitErr)
	canceledOrExpired := ctx.Err() != nil
	if protoErr != nil && stderrText != "" && errors.Is(protoErr, protocol.ErrWorkerInfra) {
		protoErr = fmt.Errorf("%w (%s)", protoErr, stderrText)
	} else if protoErr == nil && waitErr != nil && !canceledOrExpired {
		protoErr = fmt.Errorf("%w: worker exited %d (%s)", protocol.ErrWorkerInfra, workerCode, stderrText)
	}

	cliCode := protocol.MapWorkerExit(workerCode, canceledOrExpired, protoErr)
	if cliCode == ExitOK {
		return res, ExitOK, nil
	}
	if canceledOrExpired {
		_, msg := checkCanceledOrExpired(ctx)
		if msg == "" {
			msg = "canceled"
		}
		return res, ExitCanceled, errors.New(msg)
	}
	if protoErr != nil {
		return res, cliCode, protoErr
	}
	return res, cliCode, fmt.Errorf("worker failed (exit %d)", workerCode)
}

func runWorkerModeB(ctx context.Context, spec cpuWorkerSpec, workerArgs []string, protoCfg protocol.Config, dataDst io.Writer, useZstd bool) (protocol.Result, int, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := buildWorkerCmd(runCtx, spec, workerArgs)
	var errCap boundedStderr
	cmd.Stderr = &errCap

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return protocol.Result{}, ExitInfra, fmt.Errorf("%w: worker stdout pipe: %w", protocol.ErrWorkerInfra, err)
	}
	if sErr := cmd.Start(); sErr != nil {
		if ctx.Err() != nil {
			_, msg := checkCanceledOrExpired(ctx)
			return protocol.Result{}, ExitCanceled, errors.New(msg)
		}
		return protocol.Result{}, ExitInfra, fmt.Errorf("%w: start cpu worker: %w", protocol.ErrWorkerInfra, sErr)
	}

	copyErr := streamWorkerStdout(runCtx, stdoutPipe, dataDst, useZstd)
	if copyErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	workerCode := extractProcessExitCode(waitErr)
	canceledOrExpired := ctx.Err() != nil

	if canceledOrExpired {
		_, msg := checkCanceledOrExpired(ctx)
		if msg == "" {
			msg = "canceled"
		}
		return protocol.Result{}, ExitCanceled, errors.New(msg)
	}
	if copyErr != nil {
		return protocol.Result{}, ExitInfra, fmt.Errorf("write output stream: %w", copyErr)
	}
	if waitErr != nil {
		code := protocol.MapWorkerExit(workerCode, false, nil)
		msg := errCap.String()
		if msg == "" {
			msg = fmt.Sprintf("worker failed (exit %d)", workerCode)
		}
		return protocol.Result{}, code, errors.New(msg)
	}

	res, protoErr := protocol.RunSession(ctx, protoCfg, nil, nil)
	cliCode := protocol.MapWorkerExit(0, false, protoErr)
	if cliCode != ExitOK {
		return res, cliCode, protoErr
	}
	return res, ExitOK, nil
}

func streamWorkerStdout(ctx context.Context, src io.Reader, dst io.Writer, useZstd bool) error {
	bw := bufio.NewWriterSize(dst, 64*1024)
	var copyErr error
	if useZstd {
		zw, zErr := fibc.NewZstdWriter(ctx, bw)
		if zErr != nil {
			return zErr
		}
		_, copyErr = io.Copy(zw, src)
		cErr := zw.Close()
		if copyErr == nil {
			copyErr = cErr
		}
	} else {
		_, copyErr = io.Copy(bw, src)
	}
	if copyErr != nil {
		return copyErr
	}
	return bw.Flush()
}

func extractProcessExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 4
}

func createReservedTempPath(destOrDir string) (string, error) {
	path, f, err := protocol.CreateTempPath(destOrDir)
	if err != nil {
		return "", err
	}
	if cErr := f.Close(); cErr != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("%w: close reserved temp %s: %w", protocol.ErrWorkerInfra, path, cErr)
	}
	return path, nil
}

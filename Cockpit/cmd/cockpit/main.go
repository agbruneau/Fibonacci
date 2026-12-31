// Command cockpit starts the local-only FibCockpit HTTP/SSE server and embedded
// web UI for controlling CPU/, GPU/, and Colab/ engines from Windows 11 or WSL2.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/adapters"
	"github.com/agbruneau/Fib/Cockpit/internal/api"
	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/discovery"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/scheduler"
	"github.com/agbruneau/Fib/Cockpit/internal/store"
)

var (
	version = "0.1.0-dev"
	commit  = "unknown"
)

func main() {
	os.Exit(runMain())
}

func runMain() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cockpit", flag.ContinueOnError)
	fs.SetOutput(stderr)

	addr := fs.String("addr", "127.0.0.1:8787", "Loopback HTTP listen address (127.0.0.1, localhost, or [::1]).")
	repoRoot := fs.String("repo-root", "", "Path to Fib monorepo root containing CPU/, GPU/, and Colab/.")
	dataDir := fs.String("data-dir", "", "Directory for FibCockpit certs, exports, spill, checkpoints, and history.")
	openBrowser := fs.Bool("open", false, "Open the local Cockpit URL in the default browser after startup.")
	showVersion := fs.Bool("version", false, "Print version information and exit.")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return domain.ExitOK
		}
		return domain.ExitUsage
	}
	if len(fs.Args()) > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional argument %q\n", fs.Args()[0])
		return domain.ExitUsage
	}
	if *showVersion {
		ver, rev := resolveBuildMetadata(version, commit)
		_, _ = fmt.Fprintf(stdout, "cockpit %s (commit %s)\n", ver, rev)
		return domain.ExitOK
	}

	host, port, err := domain.ValidateLoopbackAddr(*addr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return domain.ExitUsage
	}

	resolvedRepo, err := resolveRepoRoot(*repoRoot, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return domain.ExitUsage
	}
	resolvedData, err := resolveDataDir(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: resolve data-dir: %v\n", err)
		return 1
	}

	return serve(ctx, serveOptions{
		Addr:        net.JoinHostPort(host, port),
		Port:        port,
		RepoRoot:    resolvedRepo,
		DataDir:     resolvedData,
		OpenBrowser: *openBrowser,
		Stdout:      stdout,
		Stderr:      stderr,
	})
}

type serveOptions struct {
	Addr        string
	Port        string
	RepoRoot    string
	DataDir     string
	OpenBrowser bool
	Stdout      io.Writer
	Stderr      io.Writer
}

func serve(ctx context.Context, opts serveOptions) int {
	if supErr := adapters.InitProcessSupervision(); supErr != nil {
		_, _ = fmt.Fprintf(opts.Stderr, "warning: process supervision init failed: %v\n", supErr)
	}

	artMgr, err := artifacts.Open(opts.DataDir, opts.RepoRoot)
	if err != nil {
		_, _ = fmt.Fprintf(opts.Stderr, "error: open artifacts: %v\n", err)
		return 1
	}
	defer func() { _ = artMgr.Close() }()

	histStore, err := store.Open(opts.DataDir)
	if err != nil {
		_, _ = fmt.Fprintf(opts.Stderr, "error: open history store: %v\n", err)
		return 1
	}
	defer func() { _ = histStore.Close() }()

	discSvc := discovery.New(opts.RepoRoot).WithSupervisedRunner(runSupervisedBuild)
	runner := adapters.New(opts.RepoRoot, artMgr)
	sseHub := api.NewSSEHub()
	sched := scheduler.New(scheduler.Config{
		Executor:  runner,
		Builder:   discSvc,
		Artifacts: artMgr,
		Store:     histStore,
		Events:    sseHub,
	})

	lc := net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp", opts.Addr)
	if err != nil {
		_, _ = fmt.Fprintf(opts.Stderr, "error: listen %s: %v\n", opts.Addr, err)
		_ = sched.Shutdown(context.Background())
		return 1
	}
	actualPort := opts.Port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = fmt.Sprintf("%d", tcpAddr.Port)
	}

	resolvedVer, _ := resolveBuildMetadata(version, commit)
	apiSrv, err := api.NewServer(api.Config{
		Version:      resolvedVer,
		ExpectedPort: actualPort,
		Runner:       runner,
		Scheduler:    sched,
		Discovery:    discSvc,
		Artifacts:    artMgr,
		Store:        histStore,
		SSE:          sseHub,
	})
	if err != nil {
		_ = ln.Close()
		_ = sched.Shutdown(context.Background())
		_, _ = fmt.Fprintf(opts.Stderr, "error: init api server: %v\n", err)
		return 1
	}

	httpSrv := &http.Server{
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpSrv.Serve(ln)
	}()

	url := "http://" + ln.Addr().String() + "/"
	_, _ = fmt.Fprintf(opts.Stdout, "FibCockpit %s listening on %s (repo=%s, data=%s)\n", resolvedVer, url, opts.RepoRoot, opts.DataDir)
	if opts.OpenBrowser {
		openURLNonShell(url)
	}

	var serveErr error
	select {
	case <-ctx.Done():
		shutdownServerParallel(sseHub, httpSrv, sched)
		serveErr = <-errCh
	case serveErr = <-errCh:
		sseHub.Close()
		_ = sched.Shutdown(context.Background())
	}

	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		_, _ = fmt.Fprintf(opts.Stderr, "error: server exited: %v\n", serveErr)
		return 1
	}
	return domain.ExitOK
}

func shutdownServerParallel(sseHub *api.SSEHub, httpSrv *http.Server, sched *scheduler.Scheduler) {
	// ISS-04b / CTRL_CLOSE_EVENT (< 3 s Windows console close deadline):
	// 1. Immediately close open SSE streams (< 50 ms) so HTTP shutdown unblocks.
	// 2. Shut down HTTP (2.0 s) and cancel/flush active jobs (2.2 s) in parallel.
	// 3. Recovery contract for remote Colab/SSH sessions: if a remote session
	//    teardown exceeds the 2.2 s CTRL_CLOSE_EVENT budget, the session remains
	//    recorded in FibColab's persistent leases.json (0600) so the operator or
	//    next Cockpit startup detects it via GET /api/v1/colab/status and stops it
	//    deterministically with `fibcolab stop --orphans` (0 CU).
	sseHub.Close()

	httpCtx, cancelHTTP := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelHTTP()
	graceCtx, cancelGrace := context.WithTimeout(context.Background(), 2200*time.Millisecond)
	defer cancelGrace()

	var shutdownWG sync.WaitGroup
	shutdownWG.Add(2)
	go func(c context.Context) {
		defer shutdownWG.Done()
		if sErr := httpSrv.Shutdown(c); sErr != nil {
			_ = httpSrv.Close()
		}
	}(httpCtx)
	go func(c context.Context) {
		defer shutdownWG.Done()
		_ = sched.Shutdown(c)
	}(graceCtx)
	shutdownWG.Wait()
}

func resolveBuildMetadata(ver, rev string) (resolvedVer, resolvedCommit string) {
	resolvedVer, resolvedCommit = ver, rev
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return resolvedVer, resolvedCommit
	}
	if resolvedVer == "0.1.0-dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		resolvedVer = info.Main.Version
	}
	if resolvedCommit == "" || resolvedCommit == "unknown" {
		var vcsRev string
		var vcsDirty bool
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				vcsRev = s.Value
			case "vcs.modified":
				vcsDirty = s.Value == "true"
			}
		}
		if vcsRev != "" {
			if len(vcsRev) > 7 {
				vcsRev = vcsRev[:7]
			}
			if vcsDirty {
				vcsRev += "-dirty"
			}
			resolvedCommit = vcsRev
		}
	}
	return resolvedVer, resolvedCommit
}

func runSupervisedBuild(ctx context.Context, useWSL bool, wslBin, bin string, args, extraEnv []string, onLog func(stream, line string)) error {
	mode := adapters.ProcessModeLocal
	if useWSL {
		mode = adapters.ProcessModeWSLSupervised
	}
	buildEnv := append(discovery.SanitizeDiscoveryEnv(os.Environ()), extraEnv...)
	var onOut, onErr func(string)
	if onLog != nil {
		onOut = func(line string) { onLog("stdout", line) }
		onErr = func(line string) { onLog("stderr", line) }
	}
	res := adapters.RunProcess(ctx, adapters.ProcessSpec{
		Bin:          bin,
		Args:         args,
		Mode:         mode,
		ExtraEnv:     buildEnv,
		WSLBinary:    wslBin,
		OnStdoutLine: onOut,
		OnStderrLine: onErr,
	})
	if res.Err != nil {
		return res.Err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("build exited %d", res.ExitCode)
	}
	return nil
}

func resolveRepoRoot(explicit string, stderr io.Writer) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return "", fmt.Errorf("invalid --repo-root %q: %w", explicit, err)
		}
		info, statErr := os.Stat(abs)
		if statErr != nil || !info.IsDir() {
			return "", fmt.Errorf("invalid --repo-root %q: directory does not exist", explicit)
		}
		if !hasEngineDirs(abs) && stderr != nil {
			_, _ = fmt.Fprintf(stderr, "warning: --repo-root %s is missing one or more engine directories (CPU/, GPU/, Colab/)\n", abs)
		}
		return abs, nil
	}
	if cwd, err := os.Getwd(); err == nil {
		if found := walkUpForMonorepo(cwd); found != "" {
			return found, nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		if found := walkUpForMonorepo(filepath.Dir(exe)); found != "" {
			return found, nil
		}
	}
	cwd, _ := os.Getwd()
	return cwd, nil
}

func walkUpForMonorepo(start string) string {
	dir := start
	for range 6 {
		if hasEngineDirs(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func hasEngineDirs(dir string) bool {
	for _, sub := range []string{"CPU", "GPU", "Colab"} {
		info, err := os.Stat(filepath.Join(dir, sub))
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

func resolveDataDir(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return filepath.Abs(explicit)
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Abs(filepath.Join(os.TempDir(), "fibcockpit"))
	}
	return filepath.Join(cfgDir, "FibCockpit"), nil
}

func openURLNonShell(targetURL string) {
	bin, args := buildOpenURLCommand(runtime.GOOS, targetURL)
	cmd := exec.CommandContext(context.Background(), bin, args...)
	if err := cmd.Start(); err == nil {
		go func() {
			_ = cmd.Wait()
		}()
	}
}

func buildOpenURLCommand(goos, targetURL string) (bin string, args []string) {
	switch goos {
	case "windows":
		return "rundll32.exe", []string{"url.dll,FileProtocolHandler", targetURL}
	case "darwin":
		return "open", []string{targetURL}
	default:
		return "xdg-open", []string{targetURL}
	}
}

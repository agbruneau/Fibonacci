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
		_, _ = fmt.Fprintf(stdout, "cockpit %s (commit %s)\n", version, commit)
		return domain.ExitOK
	}

	_, port, err := domain.ValidateLoopbackAddr(*addr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return domain.ExitUsage
	}

	resolvedRepo := resolveRepoRoot(*repoRoot)
	resolvedData, err := resolveDataDir(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: resolve data-dir: %v\n", err)
		return 1
	}

	return serve(ctx, serveOptions{
		Addr:        *addr,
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

	discSvc := discovery.New(opts.RepoRoot)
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

	apiSrv, err := api.NewServer(api.Config{
		Version:      version,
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

	url := "http://" + ln.Addr().String() + "/"
	_, _ = fmt.Fprintf(opts.Stdout, "FibCockpit %s listening on %s (repo=%s, data=%s)\n", version, url, opts.RepoRoot, opts.DataDir)
	if opts.OpenBrowser {
		openURLNonShell(ctx, url)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpSrv.Serve(ln)
	}()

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
	// ISS-04b / CTRL_CLOSE_EVENT (< 3 s): immediately release open SSE streams (< 50 ms),
	// then shut down HTTP and cancel/flush active jobs in parallel.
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

func resolveRepoRoot(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		if abs, err := filepath.Abs(explicit); err == nil {
			return abs
		}
		return explicit
	}
	if cwd, err := os.Getwd(); err == nil {
		if found := walkUpForMonorepo(cwd); found != "" {
			return found
		}
	}
	if exe, err := os.Executable(); err == nil {
		if found := walkUpForMonorepo(filepath.Dir(exe)); found != "" {
			return found
		}
	}
	cwd, _ := os.Getwd()
	return cwd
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

func openURLNonShell(ctx context.Context, targetURL string) {
	bin, args := buildOpenURLCommand(runtime.GOOS, targetURL)
	_ = exec.CommandContext(ctx, bin, args...).Start()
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

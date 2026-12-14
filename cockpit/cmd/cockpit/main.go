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
	"syscall"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibcpu"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibcpugpu"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibgpu"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibpoly"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/identities"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/suites"
	"github.com/agbruneau/Fibonacci/cockpit/internal/api"
	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/docsapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/cockpit/internal/telemetry"
	"github.com/agbruneau/Fibonacci/cockpit/web"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// Build metadata injected via -ldflags="-X main.Version=... -X main.Commit=...".
var (
	Version = "1.0.0-dev"
	Commit  = "local"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	// SEC-NET-01: explicitly reject remote-binding flags before flag parsing.
	for _, a := range args {
		low := strings.ToLower(strings.TrimSpace(a))
		if low == "--addr" || low == "-addr" || strings.HasPrefix(low, "--addr=") || strings.HasPrefix(low, "-addr=") ||
			low == "--allow-remote" || low == "-allow-remote" || strings.HasPrefix(low, "--allow-remote=") || strings.HasPrefix(low, "-allow-remote=") {
			_, _ = fmt.Fprintf(stderr, "cockpit: flag interdit par SEC-NET-01 (%s) — écoute strictement limitée à 127.0.0.1\n", a)
			return 2
		}
	}

	defaults := config.DefaultServerOptions()
	fs := flag.NewFlagSet("cockpit", flag.ContinueOnError)
	fs.SetOutput(stderr)

	port := fs.Int("port", defaults.Port, "port IPv4 local sur 127.0.0.1 (0 autorisé pour port éphémère)")
	openBrowser := fs.Bool("open", true, "ouvrir automatiquement le navigateur au démarrage")
	noOpen := fs.Bool("no-open", false, "ne pas ouvrir automatiquement le navigateur")
	dataDir := fs.String("data-dir", "", "répertoire persistant .cockpit-data")
	rootFlag := fs.String("root", "", "racine du monorepo Fibonacci (auto-détectée si vide)")
	maxUpload := fs.Int64("max-upload-bytes", defaults.MaxUploadBytes, "taille maximale d'upload .fibc/.fibc.zst en octets")
	devMode := fs.Bool("dev", false, "mode développement opt-in (écrit .cockpit-data/.dev-token et autorise --dev-origin)")
	devOrigin := fs.String("dev-origin", defaults.DevOrigin, "origine Vite autorisée en mode --dev")
	storeKind := fs.String("store", defaults.StoreKind, "moteur de persistance : jsonl ou sqlite")
	showVersion := fs.Bool("version", false, "afficher la version et quitter")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "cockpit: arguments positionnels inattendus : %v\n", fs.Args())
		return 2
	}
	if *showVersion {
		_, _ = fmt.Fprintf(stdout, "cockpit %s (%s)\n", Version, Commit)
		return 0
	}

	repoRoot, err := resolveMonorepoRoot(*rootFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: %v\n", err)
		return 1
	}

	resolvedDataDir := strings.TrimSpace(*dataDir)
	if resolvedDataDir == "" {
		resolvedDataDir = filepath.Join(repoRoot, "cockpit", config.DefaultDataDir)
	}
	absDataDir, err := filepath.Abs(resolvedDataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: résoudre data-dir : %v\n", err)
		return 1
	}

	opts := config.ServerOptions{
		Port:           *port,
		OpenBrowser:    *openBrowser && !*noOpen,
		DataDir:        absDataDir,
		RepoRoot:       repoRoot,
		MaxUploadBytes: *maxUpload,
		Dev:            *devMode,
		DevOrigin:      *devOrigin,
		StoreKind:      strings.ToLower(strings.TrimSpace(*storeKind)),
	}
	if err := config.ValidateServerOptions(opts); err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: options invalides : %v\n", err)
		return 2
	}

	// 1. Load or initialize persisted configuration (.cockpit-data/config.json).
	cfgPath := filepath.Join(absDataDir, "config.json")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: chargement config.json : %v\n", err)
		return 1
	}

	// 2. Open confined FileStore (os.Root) and purge stale tmp/ staging files on startup (RF-BE-05).
	fileStore, err := fibcapi.NewFileStore(absDataDir, repoRoot)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: initialisation FileStore : %v\n", err)
		return 1
	}
	defer func() { _ = fileStore.Close() }()
	if err := fileStore.PurgeTmp(); err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: avertissement purge tmp/ : %v\n", err)
	}

	docsStore, err := docsapi.NewStore(repoRoot)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: avertissement initialisation DocsStore : %v\n", err)
	} else {
		defer func() { _ = docsStore.Close() }()
	}

	// 3. Open persistence store (jsonl or pure-Go sqlite with idempotent JSONL migration).
	st, err := openPersistenceStore(absDataDir, opts.StoreKind, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: initialisation store (%s) : %v\n", opts.StoreKind, err)
		return 1
	}
	defer func() { _ = st.Close() }()

	// Reconcile any non-terminal jobs left after a crash -> failed (ERR_SERVER_RESTARTED, Q25).
	reconciled, hadColab, recErr := st.ReconcileInterrupted()
	if recErr != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: avertissement réconciliation post-crash : %v\n", recErr)
	} else if reconciled > 0 {
		_, _ = fmt.Fprintf(stderr, "cockpit: %d job(s) interrompu(s) réconcilié(s) en ERR_SERVER_RESTARTED\n", reconciled)
		if hadColab && cfg.ColabEnabled {
			_, _ = fmt.Fprintf(stderr, "cockpit: AVERTISSEMENT — un job Colab était actif avant l'arrêt brutal ; exécutez `colab status --json` ou `stop-all` pour vérifier les sessions orphelines [?]\n")
		}
	}

	// 4. Construct core services (strictly 0 CU at startup).
	sseHub := api.NewSSEHub(api.DefaultSSERingSize, api.DefaultSSERetention, api.DefaultHeartbeatInterval)
	eventSink := api.NewPersistingEventSink(sseHub, st)
	disc := discovery.NewService(repoRoot)
	disc.SetColabEnabled(cfg.ColabEnabled)

	sched := scheduler.New(st, eventSink, cfg.CPUPool)
	tel := telemetry.NewService(sched)
	defer tel.Close()
	sched.SetOnLockChange(func(snap scheduler.LockSnapshot) {
		tel.EmitLocks(snap)
	})
	tel.EmitLocks(sched.Locks())

	// 5. Construct local adapters (0 CU) and isolated opt-in Colab service (ADR-C04).
	cpuAdapter := fibcpu.NewAdapter(disc, fileStore)
	gpuAdapter := fibgpu.NewAdapter(disc, fileStore)
	fibCPUGPUAdapter := fibcpugpu.NewAdapter(disc, fileStore)
	polyAdapter := fibpoly.NewAdapter(disc, fileStore)
	idAdapter := identities.NewAdapter(disc, fileStore)
	suitesAdapter := suites.NewAdapter(repoRoot, fileStore.ReportsDir())
	colabSvc := colab.NewService(repoRoot, cfg.ConfigPath)

	var srv *api.Server
	sched.SetDefaultTimeoutProvider(func() int {
		if srv != nil {
			return srv.ConfigSnapshot().DefaultTimeoutSec
		}
		return cfg.DefaultTimeoutSec
	})

	targetExec := func(runCtx context.Context, jobID string, req config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
		if config.IsColabTarget(target) {
			// Double barrier SEC-CU-01 enforced at execution layer as well.
			curCfg := cfg
			if srv != nil {
				curCfg = srv.ConfigSnapshot()
			}
			hasOptIn := (req.FibGPU != nil && req.FibGPU.Colab != nil && req.FibGPU.Colab.ConfirmedCUOptIn) ||
				(config.IsFibCPUGPUColabTarget(target) && req.FibCPUGPU != nil && req.FibCPUGPU.Colab != nil && req.FibCPUGPU.Colab.ConfirmedCUOptIn)
			if !curCfg.ColabEnabled || !hasOptIn {
				return config.TargetExecutionResult{
					TargetID:     target,
					Status:       "failed",
					ErrorCode:    config.ErrColabDisabled,
					ErrorMessage: "Google Colab est désactivé (garantie 0 CU)",
					ExitCode:     1,
					CUDelta:      0,
				}
			}
			exportPath := ""
			if req.ExportBin {
				ext := ".fibc"
				if req.ExportZstd {
					ext = ".fibc.zst"
				}
				exportPath = filepath.Join(fileStore.ExportsDir(), fmt.Sprintf("%s_%s%s", jobID, sanitizeTargetForFile(target), ext))
			}
			res, runErr := colabSvc.Run(runCtx, jobID, req, target, exportPath, sink)
			if runErr != nil && res.Status == "" {
				res.TargetID = target
				res.Status = "failed"
				res.ErrorCode = config.ErrRuntimeIO
				res.ErrorMessage = runErr.Error()
				res.ExitCode = 1
			}
			return res
		}

		switch target {
		case runner.FibCPUFast, runner.FibCPUMatrix, runner.FibCPUFFT, runner.FibCPUAll, config.TargetFibCPUGMP:
			return cpuAdapter.Execute(runCtx, jobID, req, target, sink)
		case runner.PolyGo, runner.PolyRust, runner.PolyTS, runner.PolyPy:
			return polyAdapter.Execute(runCtx, jobID, req, target, sink)
		case runner.FibGPUFlint, runner.FibGPUCudaNTT, runner.FibGPUCudaCuFFT:
			return gpuAdapter.Execute(runCtx, jobID, req, target, sink)
		case runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA:
			return fibCPUGPUAdapter.Execute(runCtx, jobID, req, target, sink)
		default:
			return config.TargetExecutionResult{
				TargetID:     target,
				Status:       "failed",
				ErrorCode:    config.ErrUsage,
				ErrorMessage: fmt.Sprintf("cible inconnue %q", target),
				ExitCode:     2,
			}
		}
	}

	// 6. Wire API server with all 44 /api/v1/* (42 REST + 2 SSE), 2 /architecture-docs*, and embedded SPA routes.
	srv, err = api.NewServer(api.Deps{
		Config:            &cfg,
		ConfigPath:        cfgPath,
		Options:           opts,
		Store:             st,
		Discovery:         disc,
		Scheduler:         sched,
		Telemetry:         tel,
		Files:             fileStore,
		Docs:              docsStore,
		Colab:             colabSvc,
		Suites:            suitesAdapter,
		TargetExecutor:    targetExec,
		FibCPUCalibrator:  &fibCPUCalibratorBridge{adapter: cpuAdapter},
		FibGPUVerifier:    &fibGPUVerifierBridge{adapter: gpuAdapter},
		FibGPUBenchRunner: &fibGPUBenchBridge{adapter: gpuAdapter},
		FibPolyRunner:     &fibPolyBridge{adapter: polyAdapter},
		IdentitiesRunner:  &identitiesBridge{adapter: idAdapter},
		FibCPUGPUExpert:   fibCPUGPUAdapter,
		WebFS:             web.DistFS,
		SSEHub:            sseHub,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: initialisation serveur API : %v\n", err)
		return 1
	}
	defer func() { _ = srv.Close() }()

	// 7. Bind strictly to IPv4 loopback 127.0.0.1:<port> (SEC-NET-01).
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", opts.Port))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: impossible d'écouter sur 127.0.0.1:%d : %v\n", opts.Port, err)
		return 1
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		_, _ = fmt.Fprintf(stderr, "cockpit: adresse d'écoute inattendue %v\n", ln.Addr())
		return 1
	}
	actualPort := tcpAddr.Port
	srv.SetBoundPort(actualPort)

	// Start non-blocking 0-CU environment discovery after binding.
	disc.RefreshAsync(ctx)

	serverCtx, cancelServerCtx := context.WithCancel(context.Background())
	defer cancelServerCtx()

	httpSrv := srv.HTTPServer(ln.Addr().String(), serverCtx)
	serveErrCh := make(chan error, 1)
	go func() {
		if sErr := httpSrv.Serve(ln); sErr != nil && !errors.Is(sErr, http.ErrServerClosed) {
			serveErrCh <- sErr
		}
		close(serveErrCh)
	}()

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", actualPort)
	_, _ = fmt.Fprintf(stdout, "COCKPIT_READY url=%s\n", baseURL)

	if opts.OpenBrowser {
		go openInBrowser(baseURL)
	}

	// 8. Wait for shutdown signal or fatal listen error.
	select {
	case sErr := <-serveErrCh:
		if sErr != nil {
			_, _ = fmt.Fprintf(stderr, "cockpit: erreur serveur HTTP : %v\n", sErr)
			return 1
		}
		return 0
	case <-ctx.Done():
	}

	// 9. Ordered graceful shutdown (Spec §8.1 #2, Q25):
	//    1) Cancel BaseContext + close SSEHub/colabStream/telemetry -> unblocks active SSE streams (< 50 ms).
	//    2) Drain short REST requests via httpSrv.Shutdown (5 s).
	//    3) Allow running jobs to finish and persist cleanly (5 s local / 30 s if Colab active).
	//    4) Deferred store, docsStore, and fileStore closes execute on return.
	cancelServerCtx()
	_ = srv.Close()
	tel.Close()

	httpShutCtx, httpShutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer httpShutCancel()
	if err := httpSrv.Shutdown(httpShutCtx); err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: avertissement arrêt HTTP : %v\n", err)
	}

	schedBudget := 5 * time.Second
	if sched.LockStatus().GPUColabHeld {
		schedBudget = 30 * time.Second
	}
	schedShutCtx, schedShutCancel := context.WithTimeout(context.Background(), schedBudget)
	defer schedShutCancel()
	if err := sched.Shutdown(schedShutCtx); err != nil {
		_, _ = fmt.Fprintf(stderr, "cockpit: avertissement arrêt ordonnanceur : %v\n", err)
	}
	return 0
}

func openPersistenceStore(dataDir, kind string, stderr io.Writer) (store.Store, error) {
	switch kind {
	case "", "jsonl":
		js, err := store.OpenJSONL(dataDir)
		if err != nil {
			return nil, err
		}
		for _, w := range js.Warnings() {
			_, _ = fmt.Fprintf(stderr, "cockpit: avertissement store jsonl : %s\n", w)
		}
		return js, nil
	case "sqlite":
		sq, err := store.OpenSQLite(dataDir)
		if err != nil {
			return nil, err
		}
		runsPath := filepath.Join(dataDir, "runs.jsonl")
		if _, statErr := os.Stat(runsPath); statErr == nil {
			stats, migErr := store.MigrateJSONLToSQLite(dataDir, sq)
			if migErr != nil {
				_ = sq.Close()
				return nil, fmt.Errorf("migration jsonl -> sqlite : %w", migErr)
			}
			if stats.JobsImported > 0 || stats.CampaignsImported > 0 {
				_, _ = fmt.Fprintf(stderr, "cockpit: migration SQLite idempotente (%d jobs, %d campagnes importés)\n",
					stats.JobsImported, stats.CampaignsImported)
			}
		}
		return sq, nil
	default:
		return nil, fmt.Errorf("type de store non supporté %q (attendu jsonl ou sqlite)", kind)
	}
}

func resolveMonorepoRoot(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", fmt.Errorf("résolution --root %q : %w", explicit, err)
		}
		return abs, nil
	}
	if envRoot := strings.TrimSpace(os.Getenv("FIB_MONOREPO_ROOT")); envRoot != "" {
		abs, err := filepath.Abs(envRoot)
		if err == nil && isMonorepoRoot(abs) {
			return abs, nil
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("getwd : %w", err)
	}
	dir := cwd
	for {
		if isMonorepoRoot(dir) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return cwd, nil
}

func isMonorepoRoot(dir string) bool {
	for _, sub := range []string{"FibCPU", "FibPolyglotte", "FibGPU"} {
		info, err := os.Stat(filepath.Join(dir, sub))
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

func sanitizeTargetForFile(id runner.TargetID) string {
	r := strings.NewReplacer(":", "_", "/", "_", "\\", "_")
	return r.Replace(string(id))
}

func openInBrowser(rawURL string) {
	// Zero-shell browser launch (SEC-EXEC-01: never invoke cmd /c or bash -lc).
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	case "darwin":
		c = exec.Command("open", rawURL)
	default:
		c = exec.Command("xdg-open", rawURL)
	}
	_ = c.Start()
}

// --- Adapter bridges wiring concrete internal adapters to api.Deps interfaces ---

type fibCPUCalibratorBridge struct {
	adapter *fibcpu.Adapter
}

type apiCalibrationResponse struct {
	ProfileVersion    int            `json:"profile_version"`
	CPUModel          string         `json:"cpu_model"`
	NumCPU            int            `json:"num_cpu"`
	CPUHeuristicKey   string         `json:"cpu_heuristic_key"`
	Valid             bool           `json:"valid"`
	Fresh             bool           `json:"fresh"`
	AgeSec            int64          `json:"age_sec"`
	Confidence        float64        `json:"confidence"`
	ParallelThreshold int            `json:"parallel_threshold"`
	FFTThreshold      int            `json:"fft_threshold"`
	StrassenThreshold int            `json:"strassen_threshold"`
	UpdatedAt         string         `json:"updated_at,omitempty"`
	Thresholds        map[string]int `json:"thresholds,omitempty"`
}

func (b *fibCPUCalibratorBridge) ReadCalibration(_ context.Context) (any, error) {
	prof, err := fibcpu.ReadHomeCalibration(fibcpu.DefaultCalibrationMaxAge)
	if err != nil {
		return nil, err
	}
	return apiCalibrationResponse{
		ProfileVersion:    prof.ProfileVersion,
		CPUModel:          prof.CPUModel,
		NumCPU:            prof.NumCPU,
		CPUHeuristicKey:   prof.CPUHeuristicKey,
		Valid:             prof.ProfileVersion >= 5,
		Fresh:             prof.Fresh,
		AgeSec:            int64(prof.AgeHours * 3600),
		Confidence:        prof.Confidence,
		ParallelThreshold: prof.Thresholds["parallel"],
		FFTThreshold:      prof.Thresholds["fft"],
		StrassenThreshold: prof.Thresholds["strassen"],
		UpdatedAt:         prof.CalibratedAt,
		Thresholds:        prof.Thresholds,
	}, nil
}

func (b *fibCPUCalibratorBridge) RunCalibration(ctx context.Context, jobID string, req api.CalibrateRequest, sink scheduler.EventSink) (config.TargetExecutionResult, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "calibrate"
	}
	if mode == "auto_calibrate" {
		mode = "auto"
	}
	isolated := req.Isolated || strings.EqualFold(req.CalibrationProfile, "isolated")
	return b.adapter.Calibrate(ctx, jobID, fibcpu.CalibrateOptions{
		Mode:          mode,
		Isolated:      isolated,
		ProfileMaxAge: req.ProfileMaxAge,
	}, sink)
}

type fibGPUVerifierBridge struct {
	adapter *fibgpu.Adapter
}

func (b *fibGPUVerifierBridge) VerifyFile(ctx context.Context, filePath string, parity, noFibCPU bool) (any, error) {
	return b.adapter.VerifyFile(ctx, filePath, parity, noFibCPU)
}

type fibGPUBenchBridge struct {
	adapter *fibgpu.Adapter
}

func (b *fibGPUBenchBridge) RunLocalBench(ctx context.Context, jobID string, scales []string, warmup, runs int, opts config.FibGPUOptions, sink scheduler.EventSink) (config.BenchmarkCampaignResult, string, error) {
	return b.adapter.RunLocalBench(ctx, jobID, scales, warmup, runs, opts, sink)
}

type fibPolyBridge struct {
	adapter *fibpoly.Adapter
}

func (b *fibPolyBridge) RunBench(ctx context.Context, jobID string, req api.FibPolyBenchRequest, sink scheduler.EventSink) (any, error) {
	return b.adapter.RunBench(ctx, fibpoly.BenchRequest{
		JobID:     jobID,
		ContreRef: req.Contre,
		Runs:      req.Runs,
	}, sink)
}

func (b *fibPolyBridge) RunDifferentiel(ctx context.Context, jobID string, req api.FibPolyDifferentielRequest, sink scheduler.EventSink) (any, error) {
	return b.adapter.RunDifferentiel(ctx, fibpoly.DifferentielRequest{
		JobID:      jobID,
		Targets:    req.Langs,
		Dimensions: req.Dimensions,
		Tokens:     req.TokensK,
		Revision:   req.Revision,
	}, sink)
}

func (b *fibPolyBridge) RunEchelle(ctx context.Context, jobID string, req api.FibPolyEchelleRequest, sink scheduler.EventSink) (any, error) {
	return b.adapter.RunEchelle(ctx, fibpoly.EchelleRequest{
		JobID:   jobID,
		Targets: req.Langs,
		Scales:  req.Scales,
	}, sink)
}

func (b *fibPolyBridge) CleanRevisions(ctx context.Context) (string, error) {
	res, err := b.adapter.CleanRevisions(ctx)
	if err != nil {
		return res.Message, err
	}
	return res.Message, nil
}

type identitiesBridge struct {
	adapter *identities.Adapter
}

func (b *identitiesBridge) RunCheck(ctx context.Context, jobID string, req api.IdentitiesCheckRequest, sink scheduler.EventSink) (any, error) {
	targets := make([]runner.TargetID, 0, len(req.Targets))
	for _, t := range req.Targets {
		targets = append(targets, runner.TargetID(t))
	}

	results := make([]identities.IdentityResult, 0, len(req.Identities))
	for _, idName := range req.Identities {
		names := []string{idName}
		if idName == "doubling" {
			names = []string{identities.IdentityDoublingEven, identities.IdentityDoublingOdd}
		}
		for _, name := range names {
			res, err := b.adapter.Check(ctx, jobID, identities.IdentityRequest{
				Identity:         name,
				N:                req.N,
				Multiplier:       req.Multiplier,
				Targets:          targets,
				AllowLargeFibGPU: req.AllowLargeTmpExport,
			}, sink)
			if err != nil {
				return results, err
			}
			results = append(results, res)
		}
	}
	return results, nil
}

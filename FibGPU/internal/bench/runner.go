package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/protocol"
)

const (
	// SchemaVersion is the benchmark JSON schema version (PRD 5.3).
	SchemaVersion      = 1
	maxWorkerStderrCap = 64 * 1024
)

type limitedBuffer struct {
	buf bytes.Buffer
	cap int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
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

var (
	// ErrUsage indicates invalid benchmark parameters (maps to exit 2).
	ErrUsage = errors.New("invalid benchmark configuration")
	// ErrVerify indicates worker protocol or verification failure (maps to exit 3).
	ErrVerify = errors.New("benchmark verification failed")
	// ErrInfra indicates infrastructure, preflight, or execution failure (maps to exit 4).
	ErrInfra = errors.New("benchmark infrastructure error")
	// ErrTimeoutOrCanceled indicates timeout expiration or context cancellation (maps to exit 5).
	ErrTimeoutOrCanceled = errors.New("benchmark timed out or canceled")
)

// WorkerProcess abstracts a live worker stream speaking the JSONL protocol.
type WorkerProcess interface {
	Stdout() io.Reader
	Stdin() io.WriteCloser
	StderrText() string
	Wait() (exitCode int, err error)
	Kill() error
}

// Config configures a serial benchmark campaign across one or more N operands.
type Config struct {
	Target         string
	Engine         string
	Accelerator    string
	HighMem        bool
	Session        string
	Keep           bool
	Threads        int
	AllowSlowFP64  bool
	RemoteBuild    bool
	Timeout        time.Duration
	Warmup         int
	Runs           int
	OutPath        string
	JSON           bool
	Quiet          bool
	FibCPUBin      string
	NoFibCPU       bool
	ColabConfig    string
	LocalWorkerBin string
	CUDASourceDir  string
	ErrOut         io.Writer
	Ns             []uint64
}

// Entry holds verified summary metrics for a single Fibonacci index N.
type Entry struct {
	N         uint64 `json:"n"`
	Verified  bool   `json:"verified"`
	ComputeMS Stats  `json:"compute_ms"`
	WallMS    Stats  `json:"wall_ms"`
}

// Result holds the complete output of a benchmark campaign.
type Result struct {
	SchemaVersion int      `json:"schema_version"`
	Engine        string   `json:"engine"`
	Target        string   `json:"target"`
	Accelerator   string   `json:"accelerator"`
	Warmup        int      `json:"warmup"`
	Runs          int      `json:"runs"`
	CUBefore      *float64 `json:"cu_before"`
	CUAfter       *float64 `json:"cu_after"`
	CUDelta       float64  `json:"cu_delta"`
	Results       []Entry  `json:"results"`
}

// Deps injects external execution hooks for deterministic unit testing.
type Deps struct {
	Client            *colab.Client
	Preflight         func(ctx context.Context) error
	DeployBinary      func(ctx context.Context, client *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error)
	DeployRemoteBuild func(ctx context.Context, client *colab.Client, opts colab.RemoteBuildOptions) (colab.DeployResult, error)
	StartLocalWorker  func(ctx context.Context, bin string, args []string) (WorkerProcess, error)
	PrimeSource       io.Reader
	CrossCheckFn      func(ctx context.Context, n uint64) (string, error)
	Now               func() time.Time
}

type runStarter func(ctx context.Context, n uint64) (WorkerProcess, error)

// Run executes the benchmark campaign strictly serially on a single local or warm Colab session.
func Run(ctx context.Context, cfg Config, deps Deps) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrTimeoutOrCanceled, err)
	}
	if err := validateConfig(cfg); err != nil {
		return Result{}, err
	}
	if err := validateOutDestination(cfg.OutPath); err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrInfra, err)
	}

	campaignCtx, cancel := withOptionalTimeout(ctx, cfg.Timeout)
	defer cancel()

	var res Result
	var err error
	if cfg.Target == "colab" {
		res, err = runColabCampaign(campaignCtx, cfg, deps)
	} else {
		res, err = runLocalCampaign(campaignCtx, cfg, deps)
	}
	if err != nil {
		return Result{}, err
	}

	if cfg.OutPath != "" {
		if wErr := WriteAuditReport(cfg.OutPath, res, cfg.JSON); wErr != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrInfra, wErr)
		}
	}
	return res, nil
}

func validateConfig(cfg Config) error {
	if err := validateTargetAndEngine(cfg); err != nil {
		return err
	}
	if len(cfg.Ns) == 0 {
		return fmt.Errorf("%w: at least one N is required", ErrUsage)
	}
	if cfg.Warmup < 0 {
		return fmt.Errorf("%w: warmup must be >= 0", ErrUsage)
	}
	if cfg.Runs < 1 {
		return fmt.Errorf("%w: runs must be >= 1", ErrUsage)
	}
	return nil
}

func validateTargetAndEngine(cfg Config) error {
	if cfg.Target != "local" && cfg.Target != "colab" {
		return fmt.Errorf("%w: invalid target %q", ErrUsage, cfg.Target)
	}
	if cfg.Engine != "cpu-flint" && cfg.Engine != "cuda-cufft" && cfg.Engine != "cuda-ntt" {
		return fmt.Errorf("%w: unsupported bench engine %q", ErrInfra, cfg.Engine)
	}
	if cfg.Target == "colab" && cfg.Engine == "cuda-cufft" && !cfg.AllowSlowFP64 && isSlowFP64Acc(cfg.Accelerator) {
		return fmt.Errorf("%w: cuda-cufft on %s requires --allow-slow-fp64", ErrUsage, cfg.Accelerator)
	}
	if cfg.RemoteBuild && (cfg.Target != "colab" || cfg.Engine == "cpu-flint") {
		return fmt.Errorf("%w: --remote-build requires --target colab and a CUDA engine", ErrUsage)
	}
	return nil
}

func isSlowFP64Acc(acc string) bool {
	return acc == "T4" || acc == "L4" || acc == "G4"
}

func runLocalCampaign(ctx context.Context, cfg Config, deps Deps) (Result, error) {
	if deps.StartLocalWorker == nil {
		return Result{}, fmt.Errorf("%w: local worker starter is not configured", ErrInfra)
	}
	if cfg.LocalWorkerBin == "" {
		return Result{}, fmt.Errorf("%w: local worker binary path is required", ErrInfra)
	}

	starter := func(runCtx context.Context, n uint64) (WorkerProcess, error) {
		args := buildWorkerArgs(cfg, n)
		return deps.StartLocalWorker(runCtx, cfg.LocalWorkerBin, args)
	}

	entries, err := executeSerialCampaign(ctx, cfg, deps, starter)
	if err != nil {
		return Result{}, err
	}

	return Result{
		SchemaVersion: SchemaVersion,
		Engine:        cfg.Engine,
		Target:        "local",
		Accelerator:   "local",
		Warmup:        cfg.Warmup,
		Runs:          cfg.Runs,
		CUBefore:      nil,
		CUAfter:       nil,
		CUDelta:       0,
		Results:       entries,
	}, nil
}

func validateColabArtifacts(cfg Config) error {
	if cfg.RemoteBuild {
		if cfg.CUDASourceDir == "" {
			return fmt.Errorf("%w: CUDA source directory is required for Colab remote build", ErrInfra)
		}
		return nil
	}
	if cfg.LocalWorkerBin == "" {
		return fmt.Errorf("%w: local worker binary path is required for Colab deploy", ErrInfra)
	}
	return nil
}

func newColabWorkerStarter(cfg Config, client *colab.Client, session, remotePath string) runStarter {
	return func(runCtx context.Context, n uint64) (WorkerProcess, error) {
		sshCtx, sshCancel := context.WithCancel(runCtx)
		cmdArgs := append([]string{remotePath}, buildWorkerArgs(cfg, n)...)
		stream, sErr := client.SSHStream(sshCtx, session, false, cmdArgs...)
		if sErr != nil {
			sshCancel()
			return nil, sErr
		}
		if stream == nil || stream.Stdout == nil || stream.Stdin == nil || stream.Wait == nil {
			closeColabStreamPipes(stream)
			sshCancel()
			return nil, fmt.Errorf("%w: incomplete SSH stream handle", ErrInfra)
		}
		return newColabStreamWorker(stream, sshCancel), nil
	}
}

func closeColabStreamPipes(stream *colab.Stream) {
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

func runColabCampaign(ctx context.Context, cfg Config, deps Deps) (Result, error) {
	if err := validateColabArtifacts(cfg); err != nil {
		return Result{}, err
	}
	client := deps.Client
	if client == nil {
		client = colab.NewClient(colab.NewDefaultRunner(), cfg.ColabConfig)
	}

	if err := runPreflightDoctor(ctx, cfg, deps, client); err != nil {
		return Result{}, err
	}

	usageBefore, err := client.Usage(ctx)
	if err != nil {
		return Result{}, classifyColabError(ctx, err)
	}
	cuBefore := usageBefore.Balance

	emitProgress(cfg, fmt.Sprintf("provisioning Colab session (%s)", cfg.Accelerator))
	guard, remotePath, err := provisionAndDeploySession(ctx, cfg, deps, client)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = guard.Close() }()

	starter := newColabWorkerStarter(cfg, client, guard.SessionName(), remotePath)
	entries, err := executeSerialCampaign(ctx, cfg, deps, starter)
	if err != nil {
		return Result{}, err
	}

	// Close the managed session before querying final CU usage so cu_after reflects release.
	if closeErr := guard.Close(); closeErr != nil {
		if ctx.Err() != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrTimeoutOrCanceled, ctx.Err())
		}
	}

	usageAfter, err := client.Usage(ctx)
	if err != nil {
		return Result{}, classifyColabError(ctx, err)
	}
	cuAfter := usageAfter.Balance
	cuDelta := colab.ComputeCUDelta(cuBefore, cuAfter)

	acc := cfg.Accelerator
	if acc == "" {
		acc = "cpu"
	}

	return Result{
		SchemaVersion: SchemaVersion,
		Engine:        cfg.Engine,
		Target:        "colab",
		Accelerator:   acc,
		Warmup:        cfg.Warmup,
		Runs:          cfg.Runs,
		CUBefore:      &cuBefore,
		CUAfter:       &cuAfter,
		CUDelta:       cuDelta,
		Results:       entries,
	}, nil
}

func runPreflightDoctor(ctx context.Context, cfg Config, deps Deps, client *colab.Client) error {
	emitProgress(cfg, "running 0-CU Colab preflight checks")
	if deps.Preflight != nil {
		if err := deps.Preflight(ctx); err != nil {
			return classifyColabError(ctx, err)
		}
		return nil
	}

	report := colab.RunDoctor(ctx, colab.DoctorOptions{
		ColabConfig: cfg.ColabConfig,
		Runner:      client.Runner,
	})
	if ctx.Err() != nil {
		return fmt.Errorf("%w: %w", ErrTimeoutOrCanceled, ctx.Err())
	}
	if !report.AllOK() {
		var failed []string
		for i := range report.Checks {
			if !report.Checks[i].OK {
				failed = append(failed, report.Checks[i].ID)
			}
		}
		return fmt.Errorf("%w: colab doctor preflight failed: %s", ErrInfra, strings.Join(failed, ", "))
	}
	return nil
}

func provisionAndDeploySession(
	ctx context.Context,
	cfg Config,
	deps Deps,
	client *colab.Client,
) (guard *colab.SessionGuard, remotePath string, err error) {
	guard, _, provErr := colab.ProvisionSession(ctx, client, colab.ProvisionOptions{
		Session:     cfg.Session,
		Accelerator: cfg.Accelerator,
		HighMem:     cfg.HighMem,
		Keep:        cfg.Keep,
	}, cfg.ErrOut)
	if provErr != nil {
		return nil, "", classifyColabError(ctx, provErr)
	}

	var deployRes colab.DeployResult
	var dErr error
	if cfg.RemoteBuild {
		remoteBuildFn := deps.DeployRemoteBuild
		if remoteBuildFn == nil {
			remoteBuildFn = colab.DeployRemoteBuild
		}
		emitProgress(cfg, fmt.Sprintf("streaming CUDA sources and building remotely on session %s", guard.SessionName()))
		deployRes, dErr = remoteBuildFn(ctx, client, colab.RemoteBuildOptions{
			Session:    guard.SessionName(),
			SourceDir:  cfg.CUDASourceDir,
			RemotePath: colab.RemoteWorkerPath("fib_cuda"),
		})
	} else {
		deployFn := deps.DeployBinary
		if deployFn == nil {
			deployFn = colab.EnsureBinaryDeployed
		}
		targetRemote := colab.RemoteWorkerPath(filepath.Base(cfg.LocalWorkerBin))
		emitProgress(cfg, fmt.Sprintf("deploying %s to session %s", filepath.Base(cfg.LocalWorkerBin), guard.SessionName()))
		deployRes, dErr = deployFn(ctx, client, colab.DeployOptions{
			Session:    guard.SessionName(),
			LocalPath:  cfg.LocalWorkerBin,
			RemotePath: targetRemote,
		})
	}
	if dErr != nil {
		_ = guard.Close()
		return nil, "", classifyColabError(ctx, dErr)
	}
	return guard, deployRes.RemotePath, nil
}

func executeSerialCampaign(ctx context.Context, cfg Config, deps Deps, starter runStarter) ([]Entry, error) {
	entries := make([]Entry, 0, len(cfg.Ns))
	for _, n := range cfg.Ns {
		emitProgress(cfg, fmt.Sprintf("benchmarking F(%d) (warmup=%d, runs=%d)", n, cfg.Warmup, cfg.Runs))
		for w := 0; w < cfg.Warmup; w++ {
			if _, _, err := executeSingleRun(ctx, cfg, deps, starter, n); err != nil {
				return nil, fmt.Errorf("warmup %d/%d for n=%d: %w", w+1, cfg.Warmup, n, err)
			}
		}

		computeSamples := make([]float64, 0, cfg.Runs)
		wallSamples := make([]float64, 0, cfg.Runs)
		for r := 0; r < cfg.Runs; r++ {
			protoRes, wallMS, err := executeSingleRun(ctx, cfg, deps, starter, n)
			if err != nil {
				return nil, fmt.Errorf("run %d/%d for n=%d: %w", r+1, cfg.Runs, n, err)
			}
			computeSamples = append(computeSamples, protoRes.ComputeMS)
			wallSamples = append(wallSamples, wallMS)
		}

		entries = append(entries, Entry{
			N:         n,
			Verified:  true,
			ComputeMS: ComputeStats(computeSamples),
			WallMS:    ComputeStats(wallSamples),
		})
	}
	return entries, nil
}

func executeSingleRun(
	ctx context.Context,
	cfg Config,
	deps Deps,
	starter runStarter,
	n uint64,
) (protocol.Result, float64, error) {
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	start := nowFn()

	proc, sErr := starter(ctx, n)
	if sErr != nil {
		if ctx.Err() != nil || errors.Is(sErr, context.Canceled) || errors.Is(sErr, context.DeadlineExceeded) {
			return protocol.Result{}, 0, fmt.Errorf("%w: %w", ErrTimeoutOrCanceled, sErr)
		}
		return protocol.Result{}, 0, fmt.Errorf("%w: start worker: %w", ErrInfra, sErr)
	}

	protoCfg := protocol.Config{
		N:              n,
		ExpectedEngine: cfg.Engine,
		FibCPUBin:      cfg.FibCPUBin,
		NoFibCPU:       cfg.NoFibCPU,
		PrimeSource:    deps.PrimeSource,
		CrossCheckFn:   deps.CrossCheckFn,
	}

	protoRes, protoErr := protocol.RunSession(ctx, protoCfg, proc.Stdout(), proc.Stdin())
	killedByOrchestrator := false
	if protoErr != nil && !errors.Is(protoErr, protocol.ErrUnexpectedWorkerEOF) {
		killedByOrchestrator = true
		_ = proc.Kill()
	}
	workerCode, waitErr := proc.Wait()
	wallMS := float64(nowFn().Sub(start).Microseconds()) / 1000.0
	if wallMS < 0 {
		wallMS = 0
	}

	if err := classifyRunOutcome(ctx, workerCode, killedByOrchestrator, protoErr, waitErr, proc.StderrText()); err != nil {
		return protocol.Result{}, 0, err
	}
	return protoRes, wallMS, nil
}

func classifyRunOutcome(
	ctx context.Context,
	workerCode int,
	killedByOrchestrator bool,
	protoErr error,
	waitErr error,
	stderrText string,
) error {
	canceledOrTimedOut := (ctx.Err() != nil) ||
		errors.Is(protoErr, context.Canceled) ||
		errors.Is(protoErr, context.DeadlineExceeded) ||
		(!killedByOrchestrator && (errors.Is(waitErr, context.Canceled) || errors.Is(waitErr, context.DeadlineExceeded)))

	mapped := protocol.MapWorkerExit(workerCode, canceledOrTimedOut, protoErr)
	if mapped == 0 {
		return nil
	}
	detailErr := formatRunFailure(protoErr, waitErr, stderrText)
	switch mapped {
	case 5:
		return fmt.Errorf("%w: %w", ErrTimeoutOrCanceled, detailErr)
	case 3:
		return fmt.Errorf("%w: %w", ErrVerify, detailErr)
	default:
		return fmt.Errorf("%w: %w", ErrInfra, detailErr)
	}
}

func formatRunFailure(protoErr, waitErr error, stderrText string) error {
	detail := firstNonEmptyLine(stderrText)
	if protoErr != nil {
		if errors.Is(protoErr, protocol.ErrUnexpectedWorkerEOF) && detail != "" {
			return errors.New(detail)
		}
		if detail != "" {
			return fmt.Errorf("%w (%s)", protoErr, detail)
		}
		return protoErr
	}
	if detail != "" {
		return errors.New(detail)
	}
	if waitErr != nil {
		return waitErr
	}
	return errors.New("worker exited with failure")
}

func firstNonEmptyLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func buildWorkerArgs(cfg Config, n uint64) []string {
	switch cfg.Engine {
	case "cuda-cufft":
		args := []string{
			"--mode", "cufft",
			"--n", strconv.FormatUint(n, 10),
		}
		if cfg.AllowSlowFP64 {
			args = append(args, "--allow-slow-fp64")
		}
		return args
	case "cuda-ntt":
		return []string{
			"--mode", "ntt",
			"--n", strconv.FormatUint(n, 10),
		}
	default:
		args := []string{"--n", strconv.FormatUint(n, 10)}
		if cfg.Threads > 0 {
			args = append(args, "--threads", strconv.Itoa(cfg.Threads))
		}
		return args
	}
}

func withOptionalTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(ctx, d)
	}
	return context.WithCancel(ctx)
}

func classifyColabError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if (ctx != nil && ctx.Err() != nil) ||
		errors.Is(err, colab.ErrTimeout) ||
		errors.Is(err, colab.ErrCanceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %w", ErrTimeoutOrCanceled, err)
	}
	if errors.Is(err, colab.ErrInvalidCommand) {
		return fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return fmt.Errorf("%w: %w", ErrInfra, err)
}

func emitProgress(cfg Config, msg string) {
	if cfg.Quiet || cfg.ErrOut == nil {
		return
	}
	_, _ = fmt.Fprintf(cfg.ErrOut, "[fibgpu] %s\n", msg)
}

func validateOutDestination(outPath string) error {
	if outPath == "" {
		return nil
	}
	info, err := os.Stat(outPath)
	if err == nil && info.IsDir() {
		return fmt.Errorf("--out path %q is a directory", outPath)
	}
	dir := filepath.Dir(outPath)
	dirInfo, dirErr := os.Stat(dir)
	if dirErr != nil {
		return fmt.Errorf("--out parent directory %q unavailable: %w", dir, dirErr)
	}
	if !dirInfo.IsDir() {
		return fmt.Errorf("--out parent %q is not a directory", dir)
	}
	return nil
}

// WriteAuditReport atomically writes res to outPath as deterministic audit text (or JSON if asJSON is true).
func WriteAuditReport(outPath string, res Result, asJSON bool) error {
	if strings.TrimSpace(outPath) == "" {
		return fmt.Errorf("%w: --out path is empty", ErrUsage)
	}
	if err := validateOutDestination(outPath); err != nil {
		return err
	}
	res.SchemaVersion = SchemaVersion
	if res.CUDelta < 0 {
		res.CUDelta = 0
	}
	if res.Results == nil {
		res.Results = []Entry{}
	}

	var payload []byte
	if asJSON {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(res); err != nil {
			return err
		}
		payload = buf.Bytes()
	} else {
		payload = []byte(FormatAuditText(res))
	}

	dir := filepath.Dir(outPath)
	tmpFile, err := os.CreateTemp(dir, ".fibgpu-bench-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp audit report in %q: %w", dir, err)
	}
	tmpName := tmpFile.Name()
	cleanupTmp := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmpFile.Write(payload); err != nil {
		cleanupTmp()
		return fmt.Errorf("write audit report %q: %w", tmpName, err)
	}
	if err := tmpFile.Sync(); err != nil {
		cleanupTmp()
		return fmt.Errorf("sync audit report %q: %w", tmpName, err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close audit report %q: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, outPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename audit report to %q: %w", outPath, err)
	}
	return nil
}

// FormatAuditText renders a deterministic LF-only ASCII audit table aligned with FibCPU/docs/audits/.
func FormatAuditText(res Result) string {
	res.SchemaVersion = SchemaVersion
	if res.CUDelta < 0 {
		res.CUDelta = 0
	}

	var buf strings.Builder
	buf.WriteString("# FibGPU benchmark audit report\n")
	fmt.Fprintf(&buf, "# schema_version: %d\n", res.SchemaVersion)
	fmt.Fprintf(&buf, "# engine: %s\n", res.Engine)
	fmt.Fprintf(&buf, "# target: %s\n", res.Target)
	fmt.Fprintf(&buf, "# accelerator: %s\n", res.Accelerator)
	fmt.Fprintf(&buf, "# warmup: %d\n", res.Warmup)
	fmt.Fprintf(&buf, "# runs: %d\n", res.Runs)
	fmt.Fprintf(&buf, "# cu_before: %s\n", formatFloatPtr(res.CUBefore))
	fmt.Fprintf(&buf, "# cu_after: %s\n", formatFloatPtr(res.CUAfter))
	fmt.Fprintf(&buf, "# cu_delta: %s\n", formatFloat(res.CUDelta))

	tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "n\tverified\tcompute_ms_min\tcompute_ms_median\tcompute_ms_p95\tcompute_ms_max\twall_ms_min\twall_ms_median\twall_ms_p95\twall_ms_max")
	for _, entry := range res.Results {
		_, _ = fmt.Fprintf(tw, "%d\t%t\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			entry.N,
			entry.Verified,
			formatFloat(entry.ComputeMS.Min),
			formatFloat(entry.ComputeMS.Median),
			formatFloat(entry.ComputeMS.P95),
			formatFloat(entry.ComputeMS.Max),
			formatFloat(entry.WallMS.Min),
			formatFloat(entry.WallMS.Median),
			formatFloat(entry.WallMS.P95),
			formatFloat(entry.WallMS.Max),
		)
	}
	_ = tw.Flush()
	return buf.String()
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatFloatPtr(p *float64) string {
	if p == nil {
		return "null"
	}
	return formatFloat(*p)
}

type colabStreamWorker struct {
	stream   *colab.Stream
	cancel   context.CancelFunc
	errBuf   limitedBuffer
	errMu    sync.Mutex
	stderrWG sync.WaitGroup
}

func newColabStreamWorker(stream *colab.Stream, cancel context.CancelFunc) *colabStreamWorker {
	w := &colabStreamWorker{
		stream: stream,
		cancel: cancel,
		errBuf: limitedBuffer{cap: maxWorkerStderrCap},
	}
	if stream != nil && stream.Stderr != nil {
		w.stderrWG.Add(1)
		go func() {
			defer w.stderrWG.Done()
			buf := limitedBuffer{cap: maxWorkerStderrCap}
			_, _ = io.Copy(&buf, stream.Stderr)
			w.errMu.Lock()
			_, _ = w.errBuf.Write(buf.buf.Bytes())
			w.errMu.Unlock()
		}()
	}
	return w
}

func (w *colabStreamWorker) Stdout() io.Reader {
	return w.stream.Stdout
}

func (w *colabStreamWorker) Stdin() io.WriteCloser {
	return w.stream.Stdin
}

func (w *colabStreamWorker) StderrText() string {
	w.errMu.Lock()
	defer w.errMu.Unlock()
	return w.errBuf.buf.String()
}

func (w *colabStreamWorker) Wait() (int, error) {
	if w.cancel != nil {
		defer w.cancel()
	}
	w.stderrWG.Wait()
	if w.stream == nil || w.stream.Wait == nil {
		return -1, errors.New("missing stream Wait")
	}
	return w.stream.Wait()
}

func (w *colabStreamWorker) Kill() error {
	if w.cancel != nil {
		w.cancel()
	}
	if w.stream != nil && w.stream.Stdin != nil {
		return w.stream.Stdin.Close()
	}
	return nil
}

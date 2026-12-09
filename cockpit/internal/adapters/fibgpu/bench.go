package fibgpu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type rawBenchStats struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	Max    float64 `json:"max"`
}

type rawBenchEntry struct {
	N         uint64        `json:"n"`
	Verified  bool          `json:"verified"`
	ComputeMS rawBenchStats `json:"compute_ms"`
	WallMS    rawBenchStats `json:"wall_ms"`
}

type rawBenchJSON struct {
	SchemaVersion int             `json:"schema_version"`
	Engine        string          `json:"engine"`
	Target        string          `json:"target"`
	Accelerator   string          `json:"accelerator"`
	Warmup        int             `json:"warmup"`
	Runs          int             `json:"runs"`
	CUBefore      *float64        `json:"cu_before"`
	CUAfter       *float64        `json:"cu_after"`
	CUDelta       float64         `json:"cu_delta"`
	Results       []rawBenchEntry `json:"results"`
}

// RunLocalBench runs `fibgpu bench --target local` (0 CU), selecting the local
// engine automatically from opts ("cuda-cufft" if AllowSlowFP64, "cpu-flint" if
// Threads is set, otherwise "auto"), parses JSON v2 statistics, and saves both
// JSON and LF ASCII audit text reports into `.cockpit-data/reports/`.
func (a *Adapter) RunLocalBench(
	ctx context.Context,
	jobID string,
	scales []string,
	warmup, runs int,
	opts config.FibGPUOptions,
	sink adapters.EventSink,
) (config.BenchmarkCampaignResult, string, error) {
	engine := "auto"
	switch {
	case opts.AllowSlowFP64:
		engine = "cuda-cufft"
	case opts.Threads != nil && *opts.Threads > 0:
		engine = "cpu-flint"
	}
	return a.RunLocalBenchForEngine(ctx, jobID, engine, scales, warmup, runs, opts, sink)
}

// RunLocalBenchForEngine executes `fibgpu bench --target local --engine <engine>`
// at 0 CU, writes `<jobID>.json` and `<jobID>.txt` into `.cockpit-data/reports/`,
// and returns the structured BenchmarkCampaignResult and LF audit report text.
func (a *Adapter) RunLocalBenchForEngine(
	ctx context.Context,
	jobID string,
	engine string,
	scales []string,
	warmup, runs int,
	opts config.FibGPUOptions,
	sink adapters.EventSink,
) (config.BenchmarkCampaignResult, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(scales) == 0 {
		return config.BenchmarkCampaignResult{}, "", fmt.Errorf("fibgpu bench: at least one scale N is required")
	}
	if warmup < 0 {
		return config.BenchmarkCampaignResult{}, "", fmt.Errorf("fibgpu bench: warmup must be >= 0")
	}
	if runs < 1 {
		runs = 5
	}
	if engine == "" {
		engine = "auto"
	}
	switch engine {
	case "auto", "cpu-flint", "cuda-ntt", "cuda-cufft":
	default:
		return config.BenchmarkCampaignResult{}, "", fmt.Errorf("fibgpu bench: unsupported local engine %q", engine)
	}

	target := engineToTargetID(engine)
	subArgs := []string{
		"bench",
		"--target", "local",
		"--engine", engine,
		"--warmup", strconv.Itoa(warmup),
		"--runs", strconv.Itoa(runs),
		"--json",
	}
	if opts.Threads != nil && *opts.Threads > 0 && (engine == "cpu-flint" || engine == "auto") {
		subArgs = append(subArgs, "--threads", strconv.Itoa(*opts.Threads))
	}
	if opts.AllowSlowFP64 && engine == "cuda-cufft" {
		subArgs = append(subArgs, "--allow-slow-fp64")
	}
	if a.shouldPassNoFibCPU(opts.NoFibCPU) {
		subArgs = append(subArgs, "--no-fibcpu")
	}
	subArgs = append(subArgs, scales...)

	spec, err := a.buildLocalCommandSpec(target, subArgs)
	if err != nil {
		return config.BenchmarkCampaignResult{}, "", err
	}

	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       target,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339),
	})

	stdoutBuf := proc.NewLimitedBuffer(512 * 1024)
	stderrH := makePhaseStderrHandler(jobID, target, sink)
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		stderrH,
	)

	if execRes.Canceled {
		return config.BenchmarkCampaignResult{}, "", context.Canceled
	}
	if execRes.TimedOut {
		return config.BenchmarkCampaignResult{}, "", context.DeadlineExceeded
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibGPU, execRes.ExitCode, execRes.StderrTail, "bench")
		return config.BenchmarkCampaignResult{}, "", fmt.Errorf("%s: %s", norm.Code, norm.Message)
	}
	if runErr != nil {
		return config.BenchmarkCampaignResult{}, "", runErr
	}

	var parsed rawBenchJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		return config.BenchmarkCampaignResult{}, "", fmt.Errorf("fibgpu bench: decode JSON v2 output: %w", err)
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		return config.BenchmarkCampaignResult{}, "", fmt.Errorf("fibgpu bench: unexpected schema_version %d (want %d)", parsed.SchemaVersion, expectedSchemaVersion)
	}

	resolvedTarget := engineToTargetID(parsed.Engine)
	stale := a.isTargetStale(resolvedTarget)

	campaign := config.BenchmarkCampaignResult{
		JobID:  jobID,
		Warmup: parsed.Warmup,
		Runs:   parsed.Runs,
		Scales: make([]config.BenchmarkScaleResult, 0, len(parsed.Results)),
	}
	for _, entry := range parsed.Results {
		cStats := config.DurationStats{
			Min:    entry.ComputeMS.Min,
			Median: entry.ComputeMS.Median,
			P95:    entry.ComputeMS.P95,
			Max:    entry.ComputeMS.Max,
		}
		wStats := config.DurationStats{
			Min:    entry.WallMS.Min,
			Median: entry.WallMS.Median,
			P95:    entry.WallMS.P95,
			Max:    entry.WallMS.Max,
		}
		campaign.Scales = append(campaign.Scales, config.BenchmarkScaleResult{
			N: config.FormatUint64Decimal(entry.N),
			Entries: []config.BenchmarkEntryResult{
				{
					TargetID:    resolvedTarget,
					BinaryStale: stale,
					ComputeMS:   &cStats,
					WallMS:      wStats,
					CUDelta:     0, // local 0 CU guarantee
				},
			},
		})
	}

	auditText := formatBenchAuditText(parsed)

	if a.fs != nil && jobID != "" {
		safeID := sanitizeID(jobID)
		txtName := safeID + ".txt"
		if fibcapi.ValidateFileID(txtName) == nil {
			if err := a.fs.WriteReport(txtName, []byte(auditText)); err != nil {
				return campaign, auditText, fmt.Errorf("fibgpu bench: write txt report: %w", err)
			}
		}
		jsonName := safeID + ".json"
		if fibcapi.ValidateFileID(jsonName) == nil {
			if rawJSON, mErr := json.MarshalIndent(campaign, "", "  "); mErr == nil {
				rawJSON = append(rawJSON, '\n')
				if err := a.fs.WriteReport(jsonName, rawJSON); err != nil {
					return campaign, auditText, fmt.Errorf("fibgpu bench: write json report: %w", err)
				}
			}
		}
	}

	return campaign, auditText, nil
}

func engineToTargetID(engine string) runner.TargetID {
	switch engine {
	case "cuda-ntt":
		return runner.FibGPUCudaNTT
	case "cuda-cufft":
		return runner.FibGPUCudaCuFFT
	default:
		return runner.FibGPUFlint
	}
}

func formatBenchAuditText(res rawBenchJSON) string {
	var b strings.Builder
	fmt.Fprintf(&b, "engine=%s\n", res.Engine)
	fmt.Fprintf(&b, "target=%s\n", res.Target)
	fmt.Fprintf(&b, "accelerator=%s\n", res.Accelerator)
	fmt.Fprintf(&b, "warmup=%d\n", res.Warmup)
	fmt.Fprintf(&b, "runs=%d\n", res.Runs)
	fmt.Fprintf(&b, "cu_delta=0.0000\n")
	for _, entry := range res.Results {
		fmt.Fprintf(
			&b,
			"n=%d verified=%t compute_ms_min=%.3f compute_ms_median=%.3f compute_ms_p95=%.3f compute_ms_max=%.3f "+
				"wall_ms_min=%.3f wall_ms_median=%.3f wall_ms_p95=%.3f wall_ms_max=%.3f\n",
			entry.N,
			entry.Verified,
			entry.ComputeMS.Min,
			entry.ComputeMS.Median,
			entry.ComputeMS.P95,
			entry.ComputeMS.Max,
			entry.WallMS.Min,
			entry.WallMS.Median,
			entry.WallMS.P95,
			entry.WallMS.Max,
		)
	}
	return b.String()
}

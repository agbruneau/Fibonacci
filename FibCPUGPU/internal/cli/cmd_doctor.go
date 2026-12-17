package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

// DoctorCheck represents one diagnostic probe entry in fibcpugpu doctor output.
type DoctorCheck struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// DoctorReport is the canonical schema_version=1 JSON payload for fibcpugpu doctor.
type DoctorReport struct {
	SchemaVersion int              `json:"schema_version"`
	Command       string           `json:"command"`
	OK            bool             `json:"ok"`
	Host          sysinfo.HostInfo `json:"host"`
	Checks        []DoctorCheck    `json:"checks"`
}

func runDoctor(ctx context.Context, cfg DoctorConfig, stdout, stderr io.Writer) int {
	return runDoctorWithProbes(
		ctx,
		cfg,
		stdout,
		stderr,
		sysinfo.Probe,
		sysinfo.ResolveWorkers,
		sysinfo.CheckSpillDir,
	)
}

func runDoctorWithProbes(
	ctx context.Context,
	cfg DoctorConfig,
	stdout, stderr io.Writer,
	probeFn func(context.Context) sysinfo.HostInfo,
	workersFn func(context.Context) sysinfo.WorkersInfo,
	spillCheckFn func(string) error,
) int {
	if ctx.Err() != nil {
		RenderError(stderr, "canceled")
		return ExitCanceled
	}

	host := probeFn(ctx)
	workers := workersFn(ctx)
	report := buildDoctorReport(host, workers, spillCheckFn)

	if cfg.JSON {
		if err := WriteJSON(stdout, report); err != nil {
			if IsEPIPE(err) {
				return ExitInfra
			}
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	} else if !cfg.Quiet {
		if err := renderDoctorText(stdout, report); err != nil {
			if IsEPIPE(err) {
				return ExitInfra
			}
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}

	if !report.OK {
		return ExitInfra
	}
	return ExitOK
}

func buildDoctorReport(
	host sysinfo.HostInfo,
	workers sysinfo.WorkersInfo,
	spillCheckFn func(string) error,
) DoctorReport {
	cpuDetail := "missing native CPU worker (build via scripts/build-cpu.ps1 or scripts/build-cpu-wsl.sh)"
	if workers.CPUOK {
		cpuDetail = workers.CPUBin
	}
	cudaDetail := "missing native CUDA worker (optional on CPU-only host; build via scripts/build-cuda-wsl.sh)"
	if workers.CUDAOK {
		cudaDetail = workers.CUDABin
	}

	availGiB := float64(host.MemAvailableBytes) / float64(sysinfo.GiB)
	ramOK := true
	var ramDetail string
	switch host.MemoryMode100B {
	case sysinfo.MemoryModeRAM:
		ramDetail = fmt.Sprintf("%.2f GiB avail -> ram (peak 28.80 GiB)", availGiB)
	case sysinfo.MemoryModeSpillODirect:
		ramDetail = fmt.Sprintf("%.2f GiB avail -> spill-odirect (peak 20.72 GiB)", availGiB)
	default:
		ramOK = false
		ramDetail = fmt.Sprintf("%.2f GiB avail < 23.00 GiB minimum (mem_available_bytes=%d)", availGiB, host.MemAvailableBytes)
	}

	spillErr := spillCheckFn(host.SpillDir)
	spillOK := spillErr == nil
	fsLabel := strings.TrimSpace(host.SpillFSType)
	if fsLabel == "" {
		fsLabel = "unknown"
	}
	spillDetail := fmt.Sprintf("%s (%s, non-FAT32)", host.SpillDir, fsLabel)
	if spillErr != nil {
		spillDetail = spillErr.Error()
	}

	checks := []DoctorCheck{
		{ID: "worker_cpu", OK: workers.CPUOK, Detail: cpuDetail},
		{ID: "worker_cuda", OK: workers.CUDAOK, Detail: cudaDetail},
		{ID: "ram_100b", OK: ramOK, Detail: ramDetail},
		{ID: "spill_dir", OK: spillOK, Detail: spillDetail},
		{ID: "zero_cu", OK: true, Detail: "local only (0 CU)"},
	}

	overallOK := workers.CPUOK && ramOK && spillOK
	return DoctorReport{
		SchemaVersion: SchemaVersion,
		Command:       "doctor",
		OK:            overallOK,
		Host:          host,
		Checks:        checks,
	}
}

func renderDoctorText(stdout io.Writer, report DoctorReport) error {
	var b strings.Builder
	status := "OK"
	if !report.OK {
		status = "DEGRADED"
	}
	fmt.Fprintf(&b, "fibcpugpu doctor: %s (os=%s cores=%d memory_mode_100b=%s)\n",
		status, report.Host.OS, report.Host.CPUCores, report.Host.MemoryMode100B)
	for _, chk := range report.Checks {
		mark := "PASS"
		if !chk.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "  [%s] %s: %s\n", mark, chk.ID, chk.Detail)
	}
	return writeASCII(stdout, b.String())
}

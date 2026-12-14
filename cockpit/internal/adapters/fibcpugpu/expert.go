package fibcpugpu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

var reStepToken = regexp.MustCompile(`^[0-9]+[KMBkmb]?$`)

// DoctorCheck represents one diagnostic probe returned by `fibcpugpu doctor --json`.
type DoctorCheck struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// DoctorHost holds host RAM/VRAM/CPU/NVMe telemetry emitted by `fibcpugpu doctor --json`.
// uint64 byte counts are encoded as decimal ASCII strings for Q24 JS precision safety.
type DoctorHost struct {
	OS                   string `json:"os"`
	CPUCores             int    `json:"cpu_cores"`
	MemTotalBytes        string `json:"mem_total_bytes"`
	MemAvailableBytes    string `json:"mem_available_bytes"`
	GPUName              string `json:"gpu_name"`
	VRAMFreeBytes        string `json:"vram_free_bytes"`
	NVMeFreeBytes        string `json:"nvme_free_bytes"`
	MemoryMode100B       string `json:"memory_mode_100b"`
	WSLConfigRecommended bool   `json:"wslconfig_recommended"`
}

// DoctorReport is the parsed response for GET /api/v1/fibcpugpu/doctor.
type DoctorReport struct {
	SchemaVersion  int           `json:"schema_version"`
	Command        string        `json:"command"`
	OK             bool          `json:"ok"`
	Host           DoctorHost    `json:"host"`
	Checks         []DoctorCheck `json:"checks"`
	CommandPreview string        `json:"command_preview,omitempty"`
}

// RangeRequest configures POST /api/v1/fibcpugpu/range.
type RangeRequest struct {
	Start      string `json:"start"`
	End        string `json:"end"`
	Engine     string `json:"engine,omitempty"` // "auto" | "cpu"
	Threads    *int   `json:"threads,omitempty"`
	Format     string `json:"format,omitempty"` // "digest" | "sci" | "bin" | "none"
	Precision  int    `json:"precision,omitempty"`
	TileS      *int   `json:"tile_s,omitempty"`
	TileK      *int   `json:"tile_k,omitempty"`
	ForceLarge bool   `json:"force_large,omitempty"`
	ExportBin  bool   `json:"export_bin,omitempty"`
	ExportZstd bool   `json:"export_zstd,omitempty"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

// StrideRequest configures POST /api/v1/fibcpugpu/stride.
type StrideRequest struct {
	Start      string `json:"start"`
	End        string `json:"end"`
	Step       string `json:"step"`
	Engine     string `json:"engine,omitempty"` // "auto" | "cpu"
	Threads    *int   `json:"threads,omitempty"`
	Format     string `json:"format,omitempty"` // "digest" | "sci" | "bin" | "none"
	Precision  int    `json:"precision,omitempty"`
	TileS      *int   `json:"tile_s,omitempty"`
	TileK      *int   `json:"tile_k,omitempty"`
	ForceLarge bool   `json:"force_large,omitempty"`
	ExportBin  bool   `json:"export_bin,omitempty"`
	ExportZstd bool   `json:"export_zstd,omitempty"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

// StreamRequest configures POST /api/v1/fibcpugpu/stream.
type StreamRequest struct {
	Start      string `json:"start"`
	End        string `json:"end"`
	Engine     string `json:"engine,omitempty"` // "auto" | "cpu" | "cuda"
	Threads    *int   `json:"threads,omitempty"`
	Format     string `json:"format,omitempty"`  // "digest" | "sci" | "sci-bin" | "mod"
	Modulus    string `json:"modulus,omitempty"` // "2^64" | "10^9+7" | "2^61-1" | "crt2x32" | P>=2
	Precision  int    `json:"precision,omitempty"`
	ExportBin  bool   `json:"export_bin,omitempty"`
	ExportZstd bool   `json:"export_zstd,omitempty"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

// CalibrateRequest configures POST /api/v1/fibcpugpu/calibrate.
type CalibrateRequest struct {
	Engine     string `json:"engine,omitempty"` // "auto" | "cpu" | "cuda"
	Threads    *int   `json:"threads,omitempty"`
	Spill      string `json:"spill,omitempty"` // "auto" | "off" | "on"
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

// DigestSummary represents the 3-hash parallel commutative digest triplet.
type DigestSummary struct {
	XOR64           string `json:"xor64"`
	Sum64           string `json:"sum64"`
	IndexedMixXOR64 string `json:"indexed_mix_xor64"`
}

// RangeReport is the structured result of `fibcpugpu range` or `fibcpugpu stride`.
type RangeReport struct {
	SchemaVersion  int            `json:"schema_version"`
	Command        string         `json:"command"`
	Engine         string         `json:"engine"`
	MemoryMode     string         `json:"memory_mode"`
	Start          string         `json:"start"`
	End            string         `json:"end"`
	Step           string         `json:"step"`
	Format         string         `json:"format"`
	Count          string         `json:"count"`
	LastBitlen     string         `json:"last_bitlen"`
	LastSci        string         `json:"last_sci"`
	TotalBits      string         `json:"total_bits"`
	Digest         *DigestSummary `json:"digest,omitempty"`
	ExportFileID   string         `json:"export_file_id,omitempty"`
	SeedMS         float64        `json:"seed_ms"`
	StepMS         float64        `json:"step_ms"`
	ComputeMS      float64        `json:"compute_ms"`
	WallMS         float64        `json:"wall_ms"`
	CUDelta        float64        `json:"cu_delta"`
	CommandPreview string         `json:"command_preview,omitempty"`
}

// StreamReport is the structured result of `fibcpugpu stream`.
type StreamReport struct {
	SchemaVersion      int            `json:"schema_version"`
	Command            string         `json:"command"`
	Engine             string         `json:"engine"`
	Start              string         `json:"start"`
	End                string         `json:"end"`
	Format             string         `json:"format"`
	Modulus            *string        `json:"modulus,omitempty"`
	Precision          *int           `json:"precision,omitempty"`
	Count              string         `json:"count"`
	Digest             *DigestSummary `json:"digest,omitempty"`
	FallbackBF512Count string         `json:"fallback_bf512_count"`
	SHA256File         string         `json:"sha256_file,omitempty"`
	ExportFileID       string         `json:"export_file_id,omitempty"`
	ComputeMS          float64        `json:"compute_ms"`
	WallMS             float64        `json:"wall_ms"`
	CUDelta            float64        `json:"cu_delta"`
	CommandPreview     string         `json:"command_preview,omitempty"`
}

// CalibrateHostSignature identifies the calibrated machine.
type CalibrateHostSignature struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	CPUModel  string `json:"cpu_model"`
	CPUCores  int    `json:"cpu_cores"`
	GPUName   string `json:"gpu_name,omitempty"`
	VRAMBytes string `json:"vram_bytes,omitempty"`
}

// CalibrateThresholds holds the calibrated auto-routing thresholds.
type CalibrateThresholds struct {
	AutoCUDAMinN string `json:"auto_cuda_min_n"`
	Toom3Limbs   int    `json:"toom3_limbs"`
	NTTLimbs24T  int    `json:"ntt_limbs_24t"`
}

// CalibrateReport is the structured result of `fibcpugpu bench --calibrate --json`.
type CalibrateReport struct {
	SchemaVersion   int                     `json:"schema_version"`
	Command         string                  `json:"command"`
	MemoryMode      string                  `json:"memory_mode,omitempty"`
	ProfilePath     string                  `json:"profile_path,omitempty"`
	CalibratedAt    string                  `json:"calibrated_at,omitempty"`
	TTLDays         int                     `json:"ttl_days,omitempty"`
	HostSignature   *CalibrateHostSignature `json:"host_signature,omitempty"`
	Thresholds      *CalibrateThresholds    `json:"thresholds,omitempty"`
	ABBATours       int                     `json:"abba_tours,omitempty"`
	ConfidenceScore float64                 `json:"confidence_score,omitempty"`
	CUDelta         float64                 `json:"cu_delta"`
	CommandPreview  string                  `json:"command_preview,omitempty"`
}

type rawDoctorHost struct {
	OS                   string `json:"os"`
	CPUCores             int    `json:"cpu_cores"`
	MemTotalBytes        uint64 `json:"mem_total_bytes"`
	MemAvailableBytes    uint64 `json:"mem_available_bytes"`
	GPUName              string `json:"gpu_name"`
	VRAMFreeBytes        uint64 `json:"vram_free_bytes"`
	NVMeFreeBytes        uint64 `json:"nvme_free_bytes"`
	MemoryMode100B       string `json:"memory_mode_100b"`
	WSLConfigRecommended bool   `json:"wslconfig_recommended"`
}

type rawDoctorJSON struct {
	SchemaVersion int           `json:"schema_version"`
	Command       string        `json:"command"`
	OK            bool          `json:"ok"`
	Host          rawDoctorHost `json:"host"`
	Checks        []DoctorCheck `json:"checks"`
}

type rawDigestSummary struct {
	XOR64           string `json:"xor64"`
	Sum64           string `json:"sum64"`
	IndexedMixXOR64 string `json:"indexed_mix_xor64"`
}

type rawStreamJSON struct {
	SchemaVersion      int               `json:"schema_version"`
	Command            string            `json:"command"`
	Engine             string            `json:"engine"`
	Start              uint64            `json:"start"`
	End                uint64            `json:"end"`
	Format             string            `json:"format"`
	Modulus            *string           `json:"modulus"`
	Precision          *int              `json:"precision"`
	Count              uint64            `json:"count"`
	Digest             *rawDigestSummary `json:"digest,omitempty"`
	FallbackBF512Count uint64            `json:"fallback_bf512_count"`
	SHA256File         string            `json:"sha256_file,omitempty"`
	OutputPath         string            `json:"output_path"`
	ComputeMS          float64           `json:"compute_ms"`
	WallMS             float64           `json:"wall_ms"`
}

type rawCalibrateJSON struct {
	SchemaVersion int    `json:"schema_version"`
	Command       string `json:"command"`
	MemoryMode    string `json:"memory_mode,omitempty"`
	ProfilePath   string `json:"profile_path,omitempty"`
	CalibratedAt  string `json:"calibrated_at,omitempty"`
	TTLDays       *int   `json:"ttl_days,omitempty"`
	HostSignature *struct {
		OS        string `json:"os"`
		Arch      string `json:"arch"`
		CPUModel  string `json:"cpu_model"`
		CPUCores  int    `json:"cpu_cores"`
		GPUName   string `json:"gpu_name,omitempty"`
		VRAMBytes uint64 `json:"vram_bytes,omitempty"`
	} `json:"host_signature,omitempty"`
	Thresholds *struct {
		AutoCUDAMinN uint64 `json:"auto_cuda_min_n"`
		Toom3Limbs   int    `json:"toom3_limbs"`
		NTTLimbs24T  int    `json:"ntt_limbs_24t"`
	} `json:"thresholds,omitempty"`
	ABBATours       *int     `json:"abba_tours,omitempty"`
	ConfidenceScore *float64 `json:"confidence_score,omitempty"`
}

// ValidateRangeRequest validates POST /api/v1/fibcpugpu/range inputs statically.
func ValidateRangeRequest(req RangeRequest) error {
	start, err := preflight.ParseUint64Strict(strings.TrimSpace(req.Start))
	if err != nil {
		return fmt.Errorf("start invalide : %w", err)
	}
	end, err := preflight.ParseUint64Strict(strings.TrimSpace(req.End))
	if err != nil {
		return fmt.Errorf("end invalide : %w", err)
	}
	if end < start {
		return fmt.Errorf("plage inversée : end (%d) < start (%d)", end, start)
	}
	switch strings.ToLower(strings.TrimSpace(req.Engine)) {
	case "", "auto", "cpu":
	default:
		return fmt.Errorf("moteur range invalide %q (attendu auto ou cpu)", req.Engine)
	}
	switch strings.ToLower(strings.TrimSpace(req.Format)) {
	case "", "digest", "sci", "bin", "none":
	default:
		return fmt.Errorf("format range invalide %q (attendu digest, sci, bin ou none)", req.Format)
	}
	if req.ExportZstd && !req.ExportBin {
		return fmt.Errorf("export_zstd exige export_bin=true")
	}
	if req.Threads != nil && *req.Threads < 1 {
		return fmt.Errorf("threads doit être >= 1")
	}
	if req.Precision != 0 && (req.Precision < 1 || req.Precision > 34) {
		return fmt.Errorf("precision doit être dans [1, 34]")
	}
	if req.TileS != nil && (*req.TileS < 64 || *req.TileS > 65536 || *req.TileS%64 != 0) {
		return fmt.Errorf("tile_s doit être un multiple de 64 dans [64, 65536]")
	}
	if req.TileK != nil && (*req.TileK < 2 || *req.TileK > 4096 || *req.TileK%2 != 0) {
		return fmt.Errorf("tile_k doit être pair dans [2, 4096]")
	}
	return nil
}

// ValidateStrideRequest validates POST /api/v1/fibcpugpu/stride inputs statically.
func ValidateStrideRequest(req StrideRequest) error {
	if err := ValidateRangeRequest(RangeRequest{
		Start:      req.Start,
		End:        req.End,
		Engine:     req.Engine,
		Threads:    req.Threads,
		Format:     req.Format,
		Precision:  req.Precision,
		TileS:      req.TileS,
		TileK:      req.TileK,
		ForceLarge: req.ForceLarge,
		ExportBin:  req.ExportBin,
		ExportZstd: req.ExportZstd,
		TimeoutSec: req.TimeoutSec,
	}); err != nil {
		return err
	}
	step := strings.TrimSpace(req.Step)
	if step == "" || !reStepToken.MatchString(step) {
		return fmt.Errorf("step stride invalide %q (entier >= 1 avec suffixe optionnel K/M/B attendu)", req.Step)
	}
	if step == "0" {
		return fmt.Errorf("step stride doit être >= 1")
	}
	return nil
}

// ValidateStreamRequest validates POST /api/v1/fibcpugpu/stream inputs statically.
func ValidateStreamRequest(req StreamRequest) error {
	start, err := preflight.ParseUint64Strict(strings.TrimSpace(req.Start))
	if err != nil {
		return fmt.Errorf("start invalide : %w", err)
	}
	end, err := preflight.ParseUint64Strict(strings.TrimSpace(req.End))
	if err != nil {
		return fmt.Errorf("end invalide : %w", err)
	}
	if end < start {
		return fmt.Errorf("plage inversée : end (%d) < start (%d)", end, start)
	}
	switch strings.ToLower(strings.TrimSpace(req.Engine)) {
	case "", "auto", "cpu", "cuda":
	default:
		return fmt.Errorf("moteur stream invalide %q (attendu auto, cpu ou cuda)", req.Engine)
	}
	fmtLow := strings.ToLower(strings.TrimSpace(req.Format))
	switch fmtLow {
	case "", "digest", "sci", "sci-bin", "mod":
	default:
		return fmt.Errorf("format stream invalide %q (attendu digest, sci, sci-bin ou mod)", req.Format)
	}
	if req.ExportZstd && (fmtLow == "" || fmtLow == "digest" || fmtLow == "sci-bin" || fmtLow == "mod") {
		return fmt.Errorf("--zstd stream exige --format sci")
	}
	if req.ExportZstd && !req.ExportBin {
		return fmt.Errorf("export_zstd exige export_bin=true")
	}
	if req.Threads != nil && *req.Threads < 1 {
		return fmt.Errorf("threads doit être >= 1")
	}
	if req.Precision != 0 && (req.Precision < 1 || req.Precision > 34) {
		return fmt.Errorf("precision doit être dans [1, 34]")
	}
	return nil
}

// ValidateCalibrateRequest validates POST /api/v1/fibcpugpu/calibrate inputs statically.
func ValidateCalibrateRequest(req CalibrateRequest) error {
	switch strings.ToLower(strings.TrimSpace(req.Engine)) {
	case "", "auto", "cpu", "cuda":
	default:
		return fmt.Errorf("moteur calibrate invalide %q (attendu auto, cpu ou cuda)", req.Engine)
	}
	switch strings.ToLower(strings.TrimSpace(req.Spill)) {
	case "", "auto", "off", "on":
	default:
		return fmt.Errorf("politique spill invalide %q (attendu auto, off ou on)", req.Spill)
	}
	if req.Threads != nil && *req.Threads < 1 {
		return fmt.Errorf("threads doit être >= 1")
	}
	return nil
}

// Doctor executes `fibcpugpu doctor --json` at 0 CU and returns structured host/engine probes.
func (a *Adapter) Doctor(ctx context.Context) (DoctorReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	binPath, err := a.resolveBinary(runner.FibCPUGPUCPU)
	if err != nil {
		return DoctorReport{}, fmt.Errorf("%s: %s", config.ErrBinaryMissing, err.Error())
	}
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        []string{"doctor", "--json"},
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	stdoutBuf := proc.NewLimitedBuffer(256 * 1024)
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		nil,
	)
	if execRes.Canceled {
		return DoctorReport{}, context.Canceled
	}
	if execRes.TimedOut {
		return DoctorReport{}, context.DeadlineExceeded
	}
	rawBytes := bytes.TrimSpace(stdoutBuf.Bytes())
	if len(rawBytes) > 0 {
		var parsed rawDoctorJSON
		if jErr := json.Unmarshal(rawBytes, &parsed); jErr == nil && parsed.SchemaVersion == expectedSchemaVersion {
			checks := parsed.Checks
			if checks == nil {
				checks = []DoctorCheck{}
			}
			return DoctorReport{
				SchemaVersion: parsed.SchemaVersion,
				Command:       parsed.Command,
				OK:            parsed.OK,
				Host: DoctorHost{
					OS:                   parsed.Host.OS,
					CPUCores:             parsed.Host.CPUCores,
					MemTotalBytes:        config.FormatUint64Decimal(parsed.Host.MemTotalBytes),
					MemAvailableBytes:    config.FormatUint64Decimal(parsed.Host.MemAvailableBytes),
					GPUName:              parsed.Host.GPUName,
					VRAMFreeBytes:        config.FormatUint64Decimal(parsed.Host.VRAMFreeBytes),
					NVMeFreeBytes:        config.FormatUint64Decimal(parsed.Host.NVMeFreeBytes),
					MemoryMode100B:       parsed.Host.MemoryMode100B,
					WSLConfigRecommended: parsed.Host.WSLConfigRecommended,
				},
				Checks:         checks,
				CommandPreview: cmdPreview,
			}, nil
		}
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibCPUGPU, execRes.ExitCode, execRes.StderrTail, "doctor")
		return DoctorReport{CommandPreview: cmdPreview}, fmt.Errorf("%s: %s", norm.Code, norm.Message)
	}
	if runErr != nil {
		return DoctorReport{CommandPreview: cmdPreview}, runErr
	}
	return DoctorReport{CommandPreview: cmdPreview}, fmt.Errorf("fibcpugpu doctor: invalid JSON v1 response")
}

// RunRange executes `fibcpugpu range` under a scheduled expert job and returns RangeReport.
func (a *Adapter) RunRange(ctx context.Context, jobID string, req RangeRequest, sink adapters.EventSink) (RangeReport, error) {
	if err := ValidateRangeRequest(req); err != nil {
		return RangeReport{}, err
	}
	return a.runRangeOrStride(ctx, jobID, false, RangeRequest{
		Start:      strings.TrimSpace(req.Start),
		End:        strings.TrimSpace(req.End),
		Engine:     strings.ToLower(strings.TrimSpace(req.Engine)),
		Threads:    req.Threads,
		Format:     strings.ToLower(strings.TrimSpace(req.Format)),
		Precision:  req.Precision,
		TileS:      req.TileS,
		TileK:      req.TileK,
		ForceLarge: req.ForceLarge,
		ExportBin:  req.ExportBin,
		ExportZstd: req.ExportZstd,
		TimeoutSec: req.TimeoutSec,
	}, "", sink)
}

// RunStride executes `fibcpugpu stride` under a scheduled expert job and returns RangeReport.
func (a *Adapter) RunStride(ctx context.Context, jobID string, req StrideRequest, sink adapters.EventSink) (RangeReport, error) {
	if err := ValidateStrideRequest(req); err != nil {
		return RangeReport{}, err
	}
	return a.runRangeOrStride(ctx, jobID, true, RangeRequest{
		Start:      strings.TrimSpace(req.Start),
		End:        strings.TrimSpace(req.End),
		Engine:     strings.ToLower(strings.TrimSpace(req.Engine)),
		Threads:    req.Threads,
		Format:     strings.ToLower(strings.TrimSpace(req.Format)),
		Precision:  req.Precision,
		TileS:      req.TileS,
		TileK:      req.TileK,
		ForceLarge: req.ForceLarge,
		ExportBin:  req.ExportBin,
		ExportZstd: req.ExportZstd,
		TimeoutSec: req.TimeoutSec,
	}, strings.TrimSpace(req.Step), sink)
}

func (a *Adapter) runRangeOrStride(
	ctx context.Context,
	jobID string,
	isStride bool,
	req RangeRequest,
	step string,
	sink adapters.EventSink,
) (RangeReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	binPath, err := a.resolveBinary(runner.FibCPUGPUCPU)
	if err != nil {
		return RangeReport{}, fmt.Errorf("%s: %s", config.ErrBinaryMissing, err.Error())
	}

	subcmd := "range"
	if isStride {
		subcmd = "stride"
	}
	engine := req.Engine
	if engine == "" {
		engine = "auto"
	}
	format := req.Format
	if format == "" {
		format = "digest"
	}
	precision := req.Precision
	if precision <= 0 {
		precision = 7
	}

	subArgs := []string{
		subcmd,
		"--engine", engine,
		"--precision", strconv.Itoa(precision),
	}
	if isStride {
		subArgs = append(subArgs, "--step", step)
	}
	if req.Threads != nil && *req.Threads > 0 {
		subArgs = append(subArgs, "--threads", strconv.Itoa(*req.Threads))
	}
	if req.TileS != nil {
		subArgs = append(subArgs, "--tile-s", strconv.Itoa(*req.TileS))
	}
	if req.TileK != nil {
		subArgs = append(subArgs, "--tile-k", strconv.Itoa(*req.TileK))
	}
	if req.ForceLarge {
		subArgs = append(subArgs, "--force-large")
	}
	if req.TimeoutSec > 0 {
		subArgs = append(subArgs, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}

	var exportFileID string
	if (format == "bin" || format == "sci") && !req.ExportBin {
		// --json requires -o PATH when format is bin or sci; fall back to digest for JSON telemetry unless ExportBin=true.
		format = "digest"
	}
	if req.ExportBin && a.fs != nil {
		ext := ".fibc"
		if format == "sci" {
			ext = ".sci.txt"
		}
		if req.ExportZstd {
			ext += ".zst"
		}
		exportFileID = fmt.Sprintf("fibcpugpu_%s_%s%s", subcmd, sanitizeID(jobID), ext)
		if format == "digest" || format == "none" {
			format = "bin"
			exportFileID = fmt.Sprintf("fibcpugpu_%s_%s.fibc", subcmd, sanitizeID(jobID))
			if req.ExportZstd {
				exportFileID += ".zst"
			}
		}
		subArgs = append(subArgs, "--format", format, "-o", filepath.Join(a.fs.ExportsDir(), exportFileID))
		if req.ExportZstd {
			subArgs = append(subArgs, "--zstd")
		}
	} else {
		subArgs = append(subArgs, "--format", format)
	}

	subArgs = append(subArgs, "--json", req.Start+".."+req.End)
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       runner.FibCPUGPUCPU,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339),
	})

	stdoutBuf := proc.NewLimitedBuffer(256 * 1024)
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		makePhaseStderrHandler(jobID, runner.FibCPUGPUCPU, sink),
	)
	if execRes.Canceled {
		return RangeReport{CommandPreview: cmdPreview}, context.Canceled
	}
	if execRes.TimedOut {
		return RangeReport{CommandPreview: cmdPreview}, context.DeadlineExceeded
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibCPUGPU, execRes.ExitCode, execRes.StderrTail, subcmd)
		return RangeReport{CommandPreview: cmdPreview}, fmt.Errorf("%s: %s", norm.Code, norm.Message)
	}
	if runErr != nil {
		return RangeReport{CommandPreview: cmdPreview}, runErr
	}

	var parsed fibcpugpuRangeJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		return RangeReport{CommandPreview: cmdPreview}, fmt.Errorf("fibcpugpu %s: decode JSON v1 output: %w", subcmd, err)
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		return RangeReport{CommandPreview: cmdPreview}, fmt.Errorf("fibcpugpu %s: unexpected schema_version %d", subcmd, parsed.SchemaVersion)
	}

	var dig *DigestSummary
	if parsed.Digest != nil {
		dig = &DigestSummary{
			XOR64:           parsed.Digest.XOR64,
			Sum64:           parsed.Digest.Sum64,
			IndexedMixXOR64: parsed.Digest.IndexedMixXOR64,
		}
	}
	return RangeReport{
		SchemaVersion:  parsed.SchemaVersion,
		Command:        parsed.Command,
		Engine:         parsed.Engine,
		MemoryMode:     parsed.MemoryMode,
		Start:          config.FormatUint64Decimal(parsed.Start),
		End:            config.FormatUint64Decimal(parsed.End),
		Step:           config.FormatUint64Decimal(parsed.Step),
		Format:         parsed.Format,
		Count:          config.FormatUint64Decimal(parsed.Count),
		LastBitlen:     config.FormatUint64Decimal(parsed.LastBitlen),
		LastSci:        parsed.LastSci,
		TotalBits:      config.FormatUint64Decimal(parsed.TotalBits),
		Digest:         dig,
		ExportFileID:   exportFileID,
		SeedMS:         parsed.SeedMS,
		StepMS:         parsed.StepMS,
		ComputeMS:      parsed.ComputeMS,
		WallMS:         parsed.WallMS,
		CUDelta:        0,
		CommandPreview: cmdPreview,
	}, nil
}

// RunStream executes `fibcpugpu stream` under a scheduled expert job and returns StreamReport.
func (a *Adapter) RunStream(ctx context.Context, jobID string, req StreamRequest, sink adapters.EventSink) (StreamReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ValidateStreamRequest(req); err != nil {
		return StreamReport{}, err
	}
	engine := strings.ToLower(strings.TrimSpace(req.Engine))
	if engine == "" {
		engine = "auto"
	}
	targetID := runner.FibCPUGPUCPU
	if engine == "cuda" {
		targetID = runner.FibCPUGPUCUDA
	}
	binPath, err := a.resolveBinary(targetID)
	if err != nil {
		return StreamReport{}, fmt.Errorf("%s: %s", config.ErrBinaryMissing, err.Error())
	}

	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "digest"
	}
	precision := req.Precision
	if precision <= 0 {
		precision = 7
	}
	modulus := strings.TrimSpace(req.Modulus)
	if modulus == "" {
		modulus = "2^64"
	}

	subArgs := []string{
		"stream",
		"--engine", engine,
		"--precision", strconv.Itoa(precision),
		"--modulus", modulus,
	}
	if req.Threads != nil && *req.Threads > 0 {
		subArgs = append(subArgs, "--threads", strconv.Itoa(*req.Threads))
	}
	if req.TimeoutSec > 0 {
		subArgs = append(subArgs, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}

	var exportFileID string
	needsFileOutput := req.ExportBin || format == "sci-bin" || format == "mod"
	if needsFileOutput && a.fs != nil {
		ext := ".fibs"
		switch format {
		case "mod":
			ext = ".fibm"
		case "sci":
			ext = ".sci.txt"
			if req.ExportZstd {
				ext += ".zst"
			}
		case "digest":
			format = "sci"
			ext = ".sci.txt"
		}
		exportFileID = fmt.Sprintf("fibcpugpu_stream_%s%s", sanitizeID(jobID), ext)
		subArgs = append(subArgs, "--format", format, "-o", filepath.Join(a.fs.ExportsDir(), exportFileID))
		if req.ExportZstd && format == "sci" {
			subArgs = append(subArgs, "--zstd")
		}
	} else {
		if format == "sci" && !req.ExportBin {
			format = "digest"
		}
		subArgs = append(subArgs, "--format", format)
	}

	subArgs = append(subArgs, "--json", strings.TrimSpace(req.Start)+".."+strings.TrimSpace(req.End))
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       targetID,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339),
	})

	stdoutBuf := proc.NewLimitedBuffer(256 * 1024)
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		makePhaseStderrHandler(jobID, targetID, sink),
	)
	if execRes.Canceled {
		return StreamReport{CommandPreview: cmdPreview}, context.Canceled
	}
	if execRes.TimedOut {
		return StreamReport{CommandPreview: cmdPreview}, context.DeadlineExceeded
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibCPUGPU, execRes.ExitCode, execRes.StderrTail, "stream")
		return StreamReport{CommandPreview: cmdPreview}, fmt.Errorf("%s: %s", norm.Code, norm.Message)
	}
	if runErr != nil {
		return StreamReport{CommandPreview: cmdPreview}, runErr
	}

	var parsed rawStreamJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		return StreamReport{CommandPreview: cmdPreview}, fmt.Errorf("fibcpugpu stream: decode JSON v1 output: %w", err)
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		return StreamReport{CommandPreview: cmdPreview}, fmt.Errorf("fibcpugpu stream: unexpected schema_version %d", parsed.SchemaVersion)
	}

	var dig *DigestSummary
	if parsed.Digest != nil {
		dig = &DigestSummary{
			XOR64:           parsed.Digest.XOR64,
			Sum64:           parsed.Digest.Sum64,
			IndexedMixXOR64: parsed.Digest.IndexedMixXOR64,
		}
	}
	return StreamReport{
		SchemaVersion:      parsed.SchemaVersion,
		Command:            parsed.Command,
		Engine:             parsed.Engine,
		Start:              config.FormatUint64Decimal(parsed.Start),
		End:                config.FormatUint64Decimal(parsed.End),
		Format:             parsed.Format,
		Modulus:            parsed.Modulus,
		Precision:          parsed.Precision,
		Count:              config.FormatUint64Decimal(parsed.Count),
		Digest:             dig,
		FallbackBF512Count: config.FormatUint64Decimal(parsed.FallbackBF512Count),
		SHA256File:         parsed.SHA256File,
		ExportFileID:       exportFileID,
		ComputeMS:          parsed.ComputeMS,
		WallMS:             parsed.WallMS,
		CUDelta:            0,
		CommandPreview:     cmdPreview,
	}, nil
}

// RunCalibrate executes `fibcpugpu bench --calibrate --json` at 0 CU.
func (a *Adapter) RunCalibrate(ctx context.Context, jobID string, req CalibrateRequest, sink adapters.EventSink) (CalibrateReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ValidateCalibrateRequest(req); err != nil {
		return CalibrateReport{}, err
	}
	engine := strings.ToLower(strings.TrimSpace(req.Engine))
	if engine == "" {
		engine = "auto"
	}
	targetID := runner.FibCPUGPUCPU
	if engine == "cuda" {
		targetID = runner.FibCPUGPUCUDA
	}
	binPath, err := a.resolveBinary(targetID)
	if err != nil {
		return CalibrateReport{}, fmt.Errorf("%s: %s", config.ErrBinaryMissing, err.Error())
	}

	subArgs := []string{
		"bench",
		"--calibrate",
		"--engine", engine,
	}
	if req.Threads != nil && *req.Threads > 0 {
		subArgs = append(subArgs, "--threads", strconv.Itoa(*req.Threads))
	}
	if spill := strings.ToLower(strings.TrimSpace(req.Spill)); spill != "" {
		subArgs = append(subArgs, "--spill", spill)
	}
	if req.TimeoutSec > 0 {
		subArgs = append(subArgs, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}
	subArgs = append(subArgs, "--json")

	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       targetID,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339),
	})

	stdoutBuf := proc.NewLimitedBuffer(256 * 1024)
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		makePhaseStderrHandler(jobID, targetID, sink),
	)
	if execRes.Canceled {
		return CalibrateReport{CommandPreview: cmdPreview}, context.Canceled
	}
	if execRes.TimedOut {
		return CalibrateReport{CommandPreview: cmdPreview}, context.DeadlineExceeded
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibCPUGPU, execRes.ExitCode, execRes.StderrTail, "bench")
		return CalibrateReport{CommandPreview: cmdPreview}, fmt.Errorf("%s: %s", norm.Code, norm.Message)
	}
	if runErr != nil {
		return CalibrateReport{CommandPreview: cmdPreview}, runErr
	}

	var parsed rawCalibrateJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		return CalibrateReport{CommandPreview: cmdPreview}, fmt.Errorf("fibcpugpu calibrate: decode JSON v1 output: %w", err)
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		return CalibrateReport{CommandPreview: cmdPreview}, fmt.Errorf("fibcpugpu calibrate: unexpected schema_version %d", parsed.SchemaVersion)
	}

	rep := CalibrateReport{
		SchemaVersion:  parsed.SchemaVersion,
		Command:        parsed.Command,
		MemoryMode:     parsed.MemoryMode,
		ProfilePath:    parsed.ProfilePath,
		CalibratedAt:   parsed.CalibratedAt,
		CUDelta:        0,
		CommandPreview: cmdPreview,
	}
	if parsed.TTLDays != nil {
		rep.TTLDays = *parsed.TTLDays
	}
	if parsed.ABBATours != nil {
		rep.ABBATours = *parsed.ABBATours
	}
	if parsed.ConfidenceScore != nil {
		rep.ConfidenceScore = *parsed.ConfidenceScore
	}
	if parsed.HostSignature != nil {
		rep.HostSignature = &CalibrateHostSignature{
			OS:        parsed.HostSignature.OS,
			Arch:      parsed.HostSignature.Arch,
			CPUModel:  parsed.HostSignature.CPUModel,
			CPUCores:  parsed.HostSignature.CPUCores,
			GPUName:   parsed.HostSignature.GPUName,
			VRAMBytes: config.FormatUint64Decimal(parsed.HostSignature.VRAMBytes),
		}
	}
	if parsed.Thresholds != nil {
		rep.Thresholds = &CalibrateThresholds{
			AutoCUDAMinN: config.FormatUint64Decimal(parsed.Thresholds.AutoCUDAMinN),
			Toom3Limbs:   parsed.Thresholds.Toom3Limbs,
			NTTLimbs24T:  parsed.Thresholds.NTTLimbs24T,
		}
	}
	return rep, nil
}

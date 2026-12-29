package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/dag"
	"github.com/agbruneau/Fib/GPU/internal/fastpath"
	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
	"github.com/agbruneau/Fib/GPU/internal/protocol"
	"github.com/agbruneau/Fib/GPU/internal/sysinfo"
)

var (
	// Version is the semantic milestone version overridden at link time via -ldflags.
	Version = "0.2.0-m2"
	// Commit is the short git commit hash overridden at link time via -ldflags.
	Commit = "unknown"
)

var errVerifyIntegrity = errors.New("cli: verification failed")

// Canonical structured error codes aligned across CPU, GPU, Colab, and Cockpit.
const (
	ErrCodeOK               = "OK"
	ErrCodeUsage            = "ERR_USAGE"
	ErrCodeVerifyFailed     = "ERR_VERIFY_FAILED"
	ErrCodeBinaryMissing    = "ERR_BINARY_MISSING"
	ErrCodePreflightRAM     = "ERR_PREFLIGHT_RAM"
	ErrCodePreflightDisk    = "ERR_PREFLIGHT_DISK"
	ErrCodeAuthColab        = "ERR_AUTH_COLAB"
	ErrCodeQuotaColab       = "ERR_QUOTA_COLAB"
	ErrCodeUnmeasuredRange  = "ERR_UNMEASURED_RANGE"
	ErrCodeToolchainMissing = "ERR_TOOLCHAIN_MISSING"
	ErrCodeRuntimeIO        = "ERR_RUNTIME_IO"
	ErrCodeTimeout          = "ERR_TIMEOUT"
	ErrCodeCanceled         = "ERR_CANCELED"
)

// ErrorJSONReport is emitted on stdout in --json mode when a CLI command
// fails before emitting a subcommand-specific JSON report.
type ErrorJSONReport struct {
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code"`
	ExitCode  int    `json:"exit_code"`
	Error     string `json:"error"`
}

// DoctorJSONReport is the structured JSON output emitted by `fibtitan doctor --json`.
type DoctorJSONReport struct {
	Version           string `json:"version"`
	Commit            string `json:"commit"`
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	GoVersion         string `json:"go_version"`
	CPUCores          int    `json:"cpu_cores"`
	RAMTotalBytes     uint64 `json:"ram_total_bytes"`
	RAMAvailBytes     uint64 `json:"ram_avail_bytes"`
	SpillDir          string `json:"spill_dir"`
	SpillFS           string `json:"spill_fs"`
	SpillFSSafe       bool   `json:"spill_fs_safe"`
	DiskFreeBytes     uint64 `json:"disk_free_bytes"`
	DiskUsableBytes   uint64 `json:"disk_usable_bytes"`
	WSL2              bool   `json:"wsl2"`
	WSLMntCFreeBytes  uint64 `json:"wsl_mnt_c_free_bytes"`
	DiskProfile       string `json:"disk_profile"`
	IOBackendMode     string `json:"io_backend_mode,omitempty"`
	HasGPU            bool   `json:"has_gpu"`
	GPUName           string `json:"gpu_name,omitempty"`
	GPUVRAMTotalBytes uint64 `json:"gpu_vram_total_bytes"`
	GPUVRAMFreeBytes  uint64 `json:"gpu_vram_free_bytes"`
	CPUWorkerPath     string `json:"cpu_worker_path,omitempty"`
	CUDAWorkerPath    string `json:"cuda_worker_path,omitempty"`
	LocalCUCost       uint64 `json:"local_cu_cost"`
	OK                bool   `json:"ok"`
	ErrorCode         string `json:"error_code,omitempty"`
}

// CalcJSONReport is the structured JSON output emitted by `fibtitan calc --json`.
type CalcJSONReport struct {
	N                   uint64                  `json:"n"`
	Sequence            string                  `json:"sequence,omitempty"`
	Regime              string                  `json:"regime"`
	Engine              string                  `json:"engine"`
	Bitlen              uint64                  `json:"bitlen"`
	Limbs               uint64                  `json:"limbs"`
	FIBCSHA256          string                  `json:"fibc_sha256,omitempty"`
	BoundarySHA256      string                  `json:"boundary_sha256,omitempty"`
	Sci                 string                  `json:"sci,omitempty"`
	LucasBitlen         uint64                  `json:"lucas_bitlen,omitempty"`
	LucasLimbs          uint64                  `json:"lucas_limbs,omitempty"`
	LUCCSHA256          string                  `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256 string                  `json:"lucas_boundary_sha256,omitempty"`
	LucasSci            string                  `json:"lucas_sci,omitempty"`
	LucasIdentityOK     *bool                   `json:"lucas_identity_ok,omitempty"`
	SciPrecision        int                     `json:"sci_precision"`
	PeakDiskBytes       uint64                  `json:"peak_disk_bytes"`
	RAMPeakBytes        uint64                  `json:"ram_peak_bytes"`
	TotalReadBytes      uint64                  `json:"total_read_bytes,omitempty"`
	TotalWriteBytes     uint64                  `json:"total_write_bytes,omitempty"`
	SustainedIOGBs      float64                 `json:"sustained_io_gbs,omitempty"`
	IOBackendMode       string                  `json:"io_backend_mode,omitempty"`
	ElapsedMS           uint64                  `json:"elapsed_ms"`
	LocalCUCost         uint64                  `json:"local_cu_cost"`
	DiskReleased        bool                    `json:"disk_released"`
	OutputPath          string                  `json:"output_path,omitempty"`
	CertPath            string                  `json:"cert_path,omitempty"`
	ErrorCode           string                  `json:"error_code,omitempty"`
	Certificate         oracle.TitanCertificate `json:"certificate"`
}

// ListJSONReport is the structured JSON output emitted by `fibtitan list --json`.
type ListJSONReport struct {
	Targets       []uint64         `json:"targets"`
	DAGNodes      int              `json:"dag_nodes"`
	DAGPeakLive   int              `json:"dag_peak_live"`
	Engine        string           `json:"engine"`
	Regime        string           `json:"regime"`
	Items         []CalcJSONReport `json:"items"`
	PeakDiskBytes uint64           `json:"peak_disk_bytes"`
	RAMPeakBytes  uint64           `json:"ram_peak_bytes"`
	ElapsedMS     uint64           `json:"elapsed_ms"`
	LocalCUCost   uint64           `json:"local_cu_cost"`
	DiskReleased  bool             `json:"disk_released"`
	OutputPath    string           `json:"output_path,omitempty"`
	CertPath      string           `json:"cert_path,omitempty"`
	ErrorCode     string           `json:"error_code,omitempty"`
}

// VerifyMerkleSiblingJSON describes one sibling hash and side ("left"|"right")
// along an RFC 6962 inclusion proof branch.
type VerifyMerkleSiblingJSON struct {
	Hash string `json:"hash"`
	Side string `json:"side"`
}

// VerifyMerkleProofJSON is the structured RFC 6962 inclusion proof emitted by
// `fibtitan verify --verify-merkle-chunk <idx> --json`.
type VerifyMerkleProofJSON struct {
	ChunkIndex  uint64                    `json:"chunk_index"`
	TotalChunks uint64                    `json:"total_chunks"`
	ChunkBytes  uint64                    `json:"chunk_bytes"`
	LeafSHA256  string                    `json:"leaf_sha256"`
	RootSHA256  string                    `json:"root_sha256"`
	Siblings    []VerifyMerkleSiblingJSON `json:"siblings"`
	Verified    bool                      `json:"verified"`
}

// VerifyJSONReport is the structured JSON output emitted by `fibtitan verify --json`.
// ParentCassiniOK and StepModOK are intentionally omitted on .fibc/.lucc targets (E-01).
type VerifyJSONReport struct {
	Status                string                 `json:"status"`
	TargetKind            string                 `json:"target_kind"`
	Sequence              string                 `json:"sequence,omitempty"`
	Verified              bool                   `json:"verified"`
	Items                 int                    `json:"items"`
	N                     uint64                 `json:"n"`
	Bitlen                uint64                 `json:"bitlen"`
	Limbs                 uint64                 `json:"limbs"`
	FIBCSHA256            string                 `json:"fibc_sha256,omitempty"`
	Sci                   string                 `json:"sci,omitempty"`
	LucasBitlen           uint64                 `json:"lucas_bitlen,omitempty"`
	LucasLimbs            uint64                 `json:"lucas_limbs,omitempty"`
	LUCCSHA256            string                 `json:"lucc_sha256,omitempty"`
	LucasSci              string                 `json:"lucas_sci,omitempty"`
	LucasIdentityOK       *bool                  `json:"lucas_identity_ok,omitempty"`
	CertVersion           string                 `json:"cert_version,omitempty"`
	ChallengePrimesCount  int                    `json:"challenge_primes_count"`
	ParentCassiniOK       *bool                  `json:"parent_cassini_ok,omitempty"`
	StepModOK             *bool                  `json:"step_mod_ok,omitempty"`
	MerkleRootSHA256      string                 `json:"merkle_root_sha256,omitempty"`
	LucasMerkleRootSHA256 string                 `json:"lucas_merkle_root_sha256,omitempty"`
	MerkleVerified        bool                   `json:"merkle_verified"`
	MerkleProof           *VerifyMerkleProofJSON `json:"merkle_proof,omitempty"`
	Ed25519Verified       bool                   `json:"ed25519_verified"`
	VerifyMS              uint64                 `json:"verify_ms"`
	ErrorCode             string                 `json:"error_code,omitempty"`
	Notice                string                 `json:"notice,omitempty"`
}

const minInprocProgressIndex uint64 = 1_000_000

type runner struct {
	probeFn         func(ctx context.Context, spillDir, workerDir string) (*sysinfo.HostInfo, error)
	probeRAMFn      func() (uint64, uint64, error)
	runWorkerFn     func(ctx context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error)
	binE2ETargetN   uint64
	afterStepHookFn func(stepN uint64, spillDir, ckptDir string)
}

func defaultRunner() *runner {
	return &runner{
		probeFn:     sysinfo.Probe,
		probeRAMFn:  sysinfo.ProbeRAMOnly,
		runWorkerFn: protocol.RunWorkerProcess,
	}
}

// Run parses args, executes the requested FibTitan subcommand, and returns an ARC-07 exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return defaultRunner().run(ctx, args, stdout, stderr)
}

func (r *runner) run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	cmd, err := ParseArgs(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		_, _ = fmt.Fprintf(stderr, "[error] code=%s exit=%d\n", ErrCodeUsage, ExitUsage)
		if hasJSONFlag(args) {
			_ = writeJSONOutput(stdout, ErrorJSONReport{
				OK:        false,
				ErrorCode: ErrCodeUsage,
				ExitCode:  ExitUsage,
				Error:     err.Error(),
			})
		}
		return ExitUsage
	}

	if cmd.Timeout > 0 && cmd.Subcommand != "campaign" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cmd.Timeout)
		defer cancel()
	}

	var emittedJSON bool
	execErr := r.dispatch(ctx, cmd, stdout, stderr, &emittedJSON)
	if execErr == nil {
		return ExitOK
	}
	code := classifyError(execErr)
	errCode := ClassifyErrorCode(execErr)
	if !cmd.Quiet {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", execErr)
	}
	_, _ = fmt.Fprintf(stderr, "[error] code=%s exit=%d\n", errCode, code)
	if cmd.JSON && !emittedJSON {
		_ = writeJSONOutput(stdout, ErrorJSONReport{
			OK:        false,
			ErrorCode: errCode,
			ExitCode:  code,
			Error:     execErr.Error(),
		})
	}
	return code
}

func (r *runner) dispatch(ctx context.Context, cmd *Command, stdout, stderr io.Writer, emittedJSON *bool) error {
	switch cmd.Subcommand {
	case "version":
		_, _ = fmt.Fprintf(stdout, "fibtitan %s (commit %s)\n", Version, Commit)
		return nil
	case "help":
		printHelp(stdout)
		return nil
	case "doctor":
		return r.runDoctor(ctx, cmd, stdout)
	case "plan":
		return r.runPlan(ctx, cmd, stdout, emittedJSON)
	case "calc":
		return r.runCalc(ctx, cmd, stdout, stderr)
	case "list":
		return r.runList(ctx, cmd, stdout, stderr)
	case "verify":
		return r.runVerify(cmd, stdout)
	case "campaign":
		return r.runCampaign(ctx, cmd, stdout, stderr, emittedJSON)
	default:
		return fmt.Errorf("%w: unsupported subcommand %q", ErrUsage, cmd.Subcommand)
	}
}

func (r *runner) runDoctor(ctx context.Context, cmd *Command, stdout io.Writer) error {
	host, err := r.probeFn(ctx, cmd.SpillDir, cmd.WorkerDir)
	if err != nil {
		return err
	}
	rep := DoctorJSONReport{
		Version:           Version,
		Commit:            Commit,
		OS:                host.OS,
		Arch:              host.Arch,
		GoVersion:         host.GoVersion,
		CPUCores:          host.CPUCores,
		RAMTotalBytes:     host.RAMTotalBytes,
		RAMAvailBytes:     host.RAMAvailBytes,
		SpillDir:          host.SpillDir,
		SpillFS:           host.SpillFS,
		SpillFSSafe:       host.SpillFSSafe,
		DiskFreeBytes:     host.DiskFreeBytes,
		DiskUsableBytes:   host.DiskUsableBytes,
		WSL2:              host.WSL2,
		WSLMntCFreeBytes:  host.WSLMntCFreeBytes,
		DiskProfile:       host.DiskProfile,
		IOBackendMode:     host.IOBackendMode,
		HasGPU:            host.HasGPU,
		GPUName:           host.GPUName,
		GPUVRAMTotalBytes: host.GPUVRAMTotalBytes,
		GPUVRAMFreeBytes:  host.GPUVRAMFreeBytes,
		CPUWorkerPath:     host.CPUWorkerPath,
		CUDAWorkerPath:    host.CUDAWorkerPath,
		LocalCUCost:       0,
		OK:                true,
	}
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	_, _ = fmt.Fprintf(stdout, "fibtitan doctor: os=%s/%s cores=%d ram_avail=%d spill_fs=%s safe=%t disk_usable=%d profile=%s gpu=%t local_cu_cost=0\n",
		rep.OS, rep.Arch, rep.CPUCores, rep.RAMAvailBytes, rep.SpillFS, rep.SpillFSSafe, rep.DiskUsableBytes, rep.DiskProfile, rep.HasGPU)
	return nil
}

func (r *runner) runPlan(ctx context.Context, cmd *Command, stdout io.Writer, emittedJSON *bool) error {
	targetN := cmd.Targets[0]
	var host *sysinfo.HostInfo
	if !sysinfo.ShouldUseInproc(cmd.Engine, targetN, cmd.LeafLimbs) {
		var err error
		host, err = r.probeFn(ctx, cmd.SpillDir, cmd.WorkerDir)
		if err != nil {
			return err
		}
	}
	planOpts := buildPlanOptions(cmd, targetN, cmd.Engine)
	plan, err := sysinfo.PlanExecution(planOpts, host)
	if err != nil {
		if plan != nil {
			plan.ErrorCode = ClassifyErrorCode(err)
			if cmd.JSON {
				_ = writeJSONOutput(stdout, plan)
				if emittedJSON != nil {
					*emittedJSON = true
				}
			}
		}
		return err
	}
	if cmd.JSON {
		return writeJSONOutput(stdout, plan)
	}
	_, _ = fmt.Fprintf(stdout, "plan N=%d regime=%s engine=%s strategy=%s peak_ram=%d peak_disk=%d probe=%t local_cu_cost=0\n",
		plan.N, plan.Regime, plan.Engine, plan.Strategy, plan.PeakRAMBytes, plan.PeakDiskBytes, plan.ProbeInvoked)
	return nil
}

func (r *runner) runCalc(ctx context.Context, cmd *Command, stdout, stderr io.Writer) error {
	if err := validateUnsafeCheckpointPaths(cmd.CheckpointDir, cmd.Resume); err != nil {
		return err
	}

	var privKey ed25519.PrivateKey
	succeeded := false
	defer func() {
		finalizeCalcArtifacts(cmd, privKey, succeeded)
	}()

	var err error
	privKey, err = loadOptionalSigningKey(cmd.SignKey)
	if err != nil {
		return err
	}

	targetN := cmd.Targets[0]
	if cmd.Resume != "" {
		if _, vErr := ValidateResumeCheckpointDir(cmd.Resume, targetN, cmd.VerifyPubkey, cmd.RequireEd25519); vErr != nil {
			return vErr
		}
	}

	rep, err := r.executeCalcTarget(ctx, cmd, targetN, stderr)
	if err != nil {
		return err
	}
	if privKey != nil {
		if sErr := oracle.SignCertificateEd25519(&rep.Certificate, privKey); sErr != nil {
			return sErr
		}
	}
	if cmd.CertOut != "" {
		if cErr := writeCertAtomically(cmd.CertOut, &rep.Certificate); cErr != nil {
			return cErr
		}
		rep.CertPath = cmd.CertOut
	}
	succeeded = true
	return emitCalcOutput(stdout, cmd, rep)
}

func (r *runner) executeCalcTarget(ctx context.Context, cmd *Command, targetN uint64, stderr io.Writer) (*CalcJSONReport, error) {
	if cmd.Resume == "" && sysinfo.ShouldUseInproc(cmd.Engine, targetN, cmd.LeafLimbs) {
		return r.runCalcInproc(ctx, cmd, targetN, stderr)
	}
	return r.runCalcWorker(ctx, cmd, targetN, stderr)
}

func finalizeCalcArtifacts(cmd *Command, privKey ed25519.PrivateKey, succeeded bool) {
	if privKey != nil && (cmd.KeepCheckpoints || !succeeded) {
		_ = SignCheckpointFileIfPresent(cmd.CheckpointDir, privKey)
		if cmd.Resume != "" && cmd.Resume != cmd.CheckpointDir {
			_ = SignCheckpointFileIfPresent(cmd.Resume, privKey)
		}
	}
	purgeRunArtifacts(cmd.SpillDir, cmd.CheckpointDir, succeeded, cmd.KeepCheckpoints)
	if cmd.Resume != "" && cmd.Resume != cmd.CheckpointDir {
		purgeCheckpointDir(cmd.Resume, succeeded, cmd.KeepCheckpoints)
	}
}

func (r *runner) runCalcInproc(ctx context.Context, cmd *Command, targetN uint64, stderr io.Writer) (*CalcJSONReport, error) {
	maxRAM, err := r.resolveInprocRAMLimit(targetN)
	if err != nil {
		return nil, err
	}

	var (
		binBuf  bytes.Buffer
		mc      *perFrameMerkleCollector
		merkleW io.Writer
	)
	if cmd.MerkleChunkBytes > 0 {
		mc = newPerFrameMerkleCollector(cmd.MerkleChunkBytes)
		merkleW = mc
	}

	fpOpts := fastpath.Options{
		Sequence:        cmd.Sequence,
		SciPrecision:    cmd.Precision,
		ChallengePrimes: cmd.ChallengePrimes,
		MaxRAMBytes:     maxRAM,
		EmitV11Stats:    true,
		WriteFIBC:       selectInprocWriter(cmd.Format == "bin", &binBuf, merkleW),
	}
	if !cmd.Quiet && targetN >= minInprocProgressIndex && stderr != nil {
		fpOpts.OnProgress = func(phase string, step, total, elapsedMS uint64) {
			_, _ = fmt.Fprintf(stderr, "[worker] phase=%s step=%d/%d elapsed=%dms\n", phase, step, total, elapsedMS)
		}
	}

	res, err := fastpath.ComputeSingle(ctx, targetN, fpOpts)
	if err != nil {
		return nil, err
	}
	if mc != nil {
		if mErr := attachMerkleToCert(&res.Certificate, cmd.MerkleChunkBytes, mc.roots); mErr != nil {
			return nil, mErr
		}
	}
	if cmd.Format == "bin" {
		if wErr := writeBytesAtomically(cmd.Output, binBuf.Bytes()); wErr != nil {
			return nil, wErr
		}
	}
	return calcReportFromFastpath(res, cmd), nil
}

func (r *runner) runCalcWorker(ctx context.Context, cmd *Command, targetN uint64, stderr io.Writer) (*CalcJSONReport, error) {
	plan, workerBin, err := r.resolveNativePlanAndWorker(ctx, cmd, targetN)
	if err != nil {
		return nil, err
	}
	cfg := buildProtocolSessionConfig(cmd, plan, workerBin, "calc", []uint64{targetN}, nil, stderr)
	sessRes, err := r.runWorkerFn(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return calcReportFromCommitted(&sessRes.Items[0], sessRes, cmd), nil
}

func (r *runner) runList(ctx context.Context, cmd *Command, stdout, stderr io.Writer) error {
	if err := validateUnsafeCheckpointPaths(cmd.CheckpointDir, cmd.Resume); err != nil {
		return err
	}
	succeeded := false
	defer func() {
		purgeRunArtifacts(cmd.SpillDir, cmd.CheckpointDir, succeeded, cmd.KeepCheckpoints)
	}()

	privKey, err := loadOptionalSigningKey(cmd.SignKey)
	if err != nil {
		return err
	}
	dagPlan, err := dag.BuildPlan(cmd.Targets)
	if err != nil {
		return err
	}
	maxN := slices.Max(cmd.Targets)

	var rep *ListJSONReport
	if sysinfo.ShouldUseInproc(cmd.Engine, maxN, cmd.LeafLimbs) {
		rep, err = r.runListInproc(ctx, cmd, dagPlan, maxN)
	} else {
		rep, err = r.runListWorker(ctx, cmd, dagPlan, maxN, stderr)
	}
	if err != nil {
		return err
	}

	if privKey != nil {
		for i := range rep.Items {
			if sErr := oracle.SignCertificateEd25519(&rep.Items[i].Certificate, privKey); sErr != nil {
				return sErr
			}
		}
	}
	if cmd.CertOut != "" {
		certs := make([]oracle.TitanCertificate, len(rep.Items))
		for i := range rep.Items {
			certs[i] = rep.Items[i].Certificate
		}
		if cErr := writeCertAtomically(cmd.CertOut, certs); cErr != nil {
			return cErr
		}
		rep.CertPath = cmd.CertOut
	}
	succeeded = true
	return emitListOutput(stdout, cmd, rep)
}

func (r *runner) runListInproc(ctx context.Context, cmd *Command, dagPlan *dag.Plan, maxN uint64) (*ListJSONReport, error) {
	maxRAM, err := r.resolveInprocRAMLimit(maxN)
	if err != nil {
		return nil, err
	}
	var (
		binBuf  bytes.Buffer
		mc      *perFrameMerkleCollector
		merkleW io.Writer
	)
	if cmd.MerkleChunkBytes > 0 {
		mc = newPerFrameMerkleCollector(cmd.MerkleChunkBytes)
		merkleW = mc
	}
	fpOpts := fastpath.Options{
		Sequence:        cmd.Sequence,
		SciPrecision:    cmd.Precision,
		ChallengePrimes: cmd.ChallengePrimes,
		MaxRAMBytes:     maxRAM,
		EmitV11Stats:    true,
		WriteFIBC:       selectInprocWriter(cmd.Format == "bin", &binBuf, merkleW),
	}

	results, err := fastpath.ComputeDAG(ctx, mapDAGToFastpath(dagPlan), fpOpts)
	if err != nil {
		return nil, err
	}
	if mc != nil {
		if mErr := attachPerFrameMerkle(results, cmd.MerkleChunkBytes, mc.roots); mErr != nil {
			return nil, mErr
		}
	}
	if cmd.Format == "bin" {
		if wErr := writeBytesAtomically(cmd.Output, binBuf.Bytes()); wErr != nil {
			return nil, wErr
		}
	}

	items := make([]CalcJSONReport, len(results))
	var maxRAMPeak, totalElapsed uint64
	regime := "R0"
	for i, res := range results {
		items[i] = *calcReportFromFastpath(res, cmd)
		if res.RAMPeakBytes > maxRAMPeak {
			maxRAMPeak = res.RAMPeakBytes
		}
		if res.ElapsedMS > totalElapsed {
			totalElapsed = res.ElapsedMS
		}
		if res.Regime == "R1" {
			regime = "R1"
		}
	}
	return &ListJSONReport{
		Targets:       dagPlan.Targets,
		DAGNodes:      len(dagPlan.Nodes),
		DAGPeakLive:   dagPlan.PeakLiveNodes,
		Engine:        "inproc",
		Regime:        regime,
		Items:         items,
		PeakDiskBytes: 0,
		RAMPeakBytes:  maxRAMPeak,
		ElapsedMS:     totalElapsed,
		LocalCUCost:   0,
		DiskReleased:  true,
		OutputPath:    cmd.Output,
	}, nil
}

func (r *runner) runListWorker(ctx context.Context, cmd *Command, dagPlan *dag.Plan, maxN uint64, stderr io.Writer) (*ListJSONReport, error) {
	plan, workerBin, err := r.resolveNativePlanAndWorker(ctx, cmd, maxN)
	if err != nil {
		return nil, err
	}
	cfg := buildProtocolSessionConfig(cmd, plan, workerBin, "list", dagPlan.Targets, mapDAGToProtocol(dagPlan), stderr)
	sessRes, err := r.runWorkerFn(ctx, cfg)
	if err != nil {
		return nil, err
	}
	items := make([]CalcJSONReport, len(sessRes.Items))
	for i := range sessRes.Items {
		items[i] = *calcReportFromCommitted(&sessRes.Items[i], sessRes, cmd)
	}
	return &ListJSONReport{
		Targets:       dagPlan.Targets,
		DAGNodes:      len(dagPlan.Nodes),
		DAGPeakLive:   dagPlan.PeakLiveNodes,
		Engine:        plan.Engine,
		Regime:        plan.Regime,
		Items:         items,
		PeakDiskBytes: sessRes.PeakDiskBytes,
		RAMPeakBytes:  sessRes.RAMPeakBytes,
		ElapsedMS:     sessRes.ElapsedMS,
		LocalCUCost:   0,
		DiskReleased:  true,
		OutputPath:    cmd.Output,
	}, nil
}

func (r *runner) resolveInprocRAMLimit(maxN uint64) (uint64, error) {
	if maxN <= sysinfo.R1AutoMaxIndex {
		return 0, nil
	}
	_, avail, err := r.probeRAMFn()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", sysinfo.ErrInprocRAMExceeded, err)
	}
	if avail == 0 {
		return 0, fmt.Errorf("%w: available RAM reported as 0", sysinfo.ErrInprocRAMExceeded)
	}
	return avail, nil
}

func (r *runner) resolveNativePlanAndWorker(ctx context.Context, cmd *Command, maxN uint64) (*sysinfo.ExecutionPlan, string, error) {
	host, err := r.probeFn(ctx, cmd.SpillDir, cmd.WorkerDir)
	if err != nil {
		return nil, "", err
	}
	plan, err := sysinfo.PlanExecution(buildPlanOptions(cmd, maxN, cmd.Engine), host)
	if err != nil {
		return nil, "", err
	}
	workerBin := selectWorkerPath(plan.Engine, host)
	if workerBin == "" && cmd.Engine == "auto" && plan.Engine == "cuda" && host.CPUWorkerPath != "" {
		// E-09: Re-plan cleanly for CPU when CUDA worker is unavailable.
		plan, err = sysinfo.PlanExecution(buildPlanOptions(cmd, maxN, "cpu"), host)
		if err != nil {
			return nil, "", err
		}
		workerBin = host.CPUWorkerPath
	}
	if workerBin == "" {
		return nil, "", fmt.Errorf("%w: native worker for engine %q not found", protocol.ErrWorkerBinaryMissing, plan.Engine)
	}
	return plan, workerBin, nil
}

func selectWorkerPath(engine string, host *sysinfo.HostInfo) string {
	if engine == "cuda" {
		return host.CUDAWorkerPath
	}
	return host.CPUWorkerPath
}

func buildPlanOptions(cmd *Command, targetN uint64, engine string) sysinfo.PlanOptions {
	return sysinfo.PlanOptions{
		TargetN:           targetN,
		Sequence:          cmd.Sequence,
		Engine:            engine,
		Format:            cmd.Format,
		LeafLimbsOverride: cmd.LeafLimbs,
		CompactMode:       cmd.Compact,
		SpillDir:          cmd.SpillDir,
		WorkerDir:         cmd.WorkerDir,
		PunchHole:         cmd.PunchHole,
		CheckpointPolicy:  cmd.CheckpointPolicy,
	}
}

func buildProtocolSessionConfig(
	cmd *Command,
	plan *sysinfo.ExecutionPlan,
	workerBin, mode string,
	targets []uint64,
	dagPayload *protocol.DAGPayload,
	stderr io.Writer,
) protocol.SessionConfig {
	seq := ""
	if cmd.Sequence != "" && cmd.Sequence != "fib" {
		seq = cmd.Sequence
	}
	return protocol.SessionConfig{
		WorkerBinaryPath: workerBin,
		Init: protocol.InitMessage{
			Mode:             mode,
			Sequence:         seq,
			Targets:          targets,
			Format:           cmd.Format,
			SciPrecision:     cmd.Precision,
			PunchHole:        cmd.PunchHole,
			LeafLimbs:        plan.LeafLimbs,
			Regime:           plan.Regime,
			RAMBudgetBytes:   plan.RAMAvailBytes,
			CompactMode:      cmd.Compact,
			SpillDir:         cmd.SpillDir,
			Threads:          cmd.Threads,
			MerkleChunkBytes: cmd.MerkleChunkBytes,
			CheckpointDir:    cmd.CheckpointDir,
			CheckpointPolicy: cmd.CheckpointPolicy,
			ResumePath:       cmd.Resume,
			KeepCheckpoints:  cmd.KeepCheckpoints,
			DAG:              dagPayload,
		},
		ChallengePrimes: cmd.ChallengePrimes,
		FinalOutputPath: cmd.Output,
		EmitV11Stats:    true,
		ProgressWriter:  stderr,
		Quiet:           cmd.Quiet,
	}
}

func calcReportFromCommitted(it *protocol.CommittedResult, sessRes *protocol.SessionResult, cmd *Command) *CalcJSONReport {
	seq := ""
	if it.Sequence != "" && it.Sequence != "fib" {
		seq = it.Sequence
	}
	return &CalcJSONReport{
		N:                   it.N,
		Sequence:            seq,
		Regime:              it.Regime,
		Engine:              it.Engine,
		Bitlen:              it.Bitlen,
		Limbs:               it.Limbs,
		FIBCSHA256:          it.FIBCSHA256,
		BoundarySHA256:      it.BoundarySHA256,
		Sci:                 it.Sci,
		LucasBitlen:         it.LucasBitlen,
		LucasLimbs:          it.LucasLimbs,
		LUCCSHA256:          it.LUCCSHA256,
		LucasBoundarySHA256: it.LucasBoundarySHA256,
		LucasSci:            it.LucasSci,
		LucasIdentityOK:     it.Certificate.LucasIdentityOK,
		SciPrecision:        cmd.Precision,
		PeakDiskBytes:       sessRes.PeakDiskBytes,
		RAMPeakBytes:        sessRes.RAMPeakBytes,
		TotalReadBytes:      sessRes.TotalReadBytes,
		TotalWriteBytes:     sessRes.TotalWriteBytes,
		SustainedIOGBs:      computeSustainedIOGBs(sessRes.TotalReadBytes, sessRes.TotalWriteBytes, sessRes.ElapsedMS),
		IOBackendMode:       sessRes.IOBackendMode,
		ElapsedMS:           sessRes.ElapsedMS,
		LocalCUCost:         0,
		DiskReleased:        true,
		OutputPath:          cmd.Output,
		Certificate:         it.Certificate,
	}
}

func calcReportFromFastpath(res *fastpath.Result, cmd *Command) *CalcJSONReport {
	seq := ""
	if res.Sequence != "" && res.Sequence != "fib" {
		seq = res.Sequence
	}
	return &CalcJSONReport{
		N:                   res.N,
		Sequence:            seq,
		Regime:              res.Regime,
		Engine:              "inproc",
		Bitlen:              res.Bitlen,
		Limbs:               res.Limbs,
		FIBCSHA256:          res.FIBCSHA256,
		BoundarySHA256:      res.BoundarySHA256,
		Sci:                 res.Sci,
		LucasBitlen:         res.LucasBitlen,
		LucasLimbs:          res.LucasLimbs,
		LUCCSHA256:          res.LUCCSHA256,
		LucasBoundarySHA256: res.LucasBoundarySHA256,
		LucasSci:            res.LucasSci,
		LucasIdentityOK:     res.Certificate.LucasIdentityOK,
		SciPrecision:        cmd.Precision,
		PeakDiskBytes:       0,
		RAMPeakBytes:        res.RAMPeakBytes,
		ElapsedMS:           res.ElapsedMS,
		LocalCUCost:         0,
		DiskReleased:        true,
		OutputPath:          cmd.Output,
		Certificate:         res.Certificate,
	}
}

func mapDAGToFastpath(p *dag.Plan) fastpath.DAGPlan {
	nodes := make([]fastpath.DAGNode, len(p.Nodes))
	for i := range p.Nodes {
		n := &p.Nodes[i]
		nodes[i] = fastpath.DAGNode{
			ID:          n.ID,
			N:           n.N,
			Op:          fastpath.DAGOp(n.Op),
			ParentA:     n.ParentA,
			ParentB:     n.ParentB,
			Delta:       n.Delta,
			FreeParents: n.FreeParents,
		}
	}
	return fastpath.DAGPlan{
		Nodes:         nodes,
		TargetNodeIDs: p.TargetNodeIDs,
	}
}

func mapDAGToProtocol(p *dag.Plan) *protocol.DAGPayload {
	nodes := make([]protocol.DAGNodePayload, len(p.Nodes))
	for i := range p.Nodes {
		n := &p.Nodes[i]
		nodes[i] = protocol.DAGNodePayload{
			ID:          n.ID,
			N:           n.N,
			Op:          string(n.Op),
			ParentA:     n.ParentA,
			ParentB:     n.ParentB,
			Delta:       n.Delta,
			FreeParents: n.FreeParents,
		}
	}
	return &protocol.DAGPayload{
		Nodes:         nodes,
		TargetNodeIDs: p.TargetNodeIDs,
	}
}

// ClassifyErrorCode maps any FibTitan error to its canonical structured error code
// while preserving the ARC-07 exit status table (including ExitTimeout == 5 for
// both context.Canceled and context.DeadlineExceeded).
func ClassifyErrorCode(err error) string {
	switch {
	case err == nil:
		return ErrCodeOK
	case errors.Is(err, context.Canceled):
		return ErrCodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return ErrCodeTimeout
	case errors.Is(err, ErrUsage),
		errors.Is(err, dag.ErrEmptyTargets),
		errors.Is(err, dag.ErrTargetOutOfRange),
		errors.Is(err, dag.ErrTooManyTargets),
		errors.Is(err, fibc.ErrInvalidPrecision),
		errors.Is(err, fastpath.ErrInvalidSequence),
		errors.Is(err, sysinfo.ErrInvalidSequence),
		errors.Is(err, sysinfo.ErrInvalidLeafLimbs):
		return ErrCodeUsage
	case errors.Is(err, errVerifyIntegrity),
		errors.Is(err, fibc.ErrInvalidFormat),
		errors.Is(err, fibc.ErrTrailingBytes),
		errors.Is(err, fibc.ErrInvalidTopLimbs),
		errors.Is(err, fibc.ErrInvalidMerkleChunk),
		errors.Is(err, fibc.ErrInvalidMerkleProof),
		errors.Is(err, oracle.ErrInvalidEd25519Key),
		errors.Is(err, oracle.ErrInsecureKeyPermissions),
		errors.Is(err, oracle.ErrEd25519SignatureInvalid),
		errors.Is(err, oracle.ErrEd25519SignatureRequired),
		errors.Is(err, protocol.ErrLineTooLong),
		errors.Is(err, protocol.ErrProtocolViolation),
		errors.Is(err, protocol.ErrChallengeMismatch),
		errors.Is(err, protocol.ErrCommittedFileMismatch):
		return ErrCodeVerifyFailed
	case errors.Is(err, protocol.ErrWorkerBinaryMissing),
		errors.Is(err, protocol.ErrWorkerBinaryDisallowed):
		return ErrCodeBinaryMissing
	case errors.Is(err, sysinfo.ErrInsufficientRAMBudget),
		errors.Is(err, sysinfo.ErrInprocRAMExceeded),
		errors.Is(err, fastpath.ErrRAMBudgetExceeded):
		return ErrCodePreflightRAM
	case errors.Is(err, sysinfo.ErrSpillFilesystemRejected),
		errors.Is(err, sysinfo.ErrInsufficientDiskBudget):
		return ErrCodePreflightDisk
	default:
		return ErrCodeRuntimeIO
	}
}

func hasJSONFlag(args []string) bool {
	jsonMode := false
	for _, tok := range args {
		if tok == "--" {
			break
		}
		if tok == "--json" {
			jsonMode = true
			continue
		}
		if val, ok := strings.CutPrefix(tok, "--json="); ok {
			switch strings.ToLower(val) {
			case "true", "1":
				jsonMode = true
			case "false", "0":
				jsonMode = false
			}
		}
	}
	return jsonMode
}

func classifyError(err error) int {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return ExitTimeout
	case errors.Is(err, ErrUsage),
		errors.Is(err, dag.ErrEmptyTargets),
		errors.Is(err, dag.ErrTargetOutOfRange),
		errors.Is(err, dag.ErrTooManyTargets),
		errors.Is(err, fibc.ErrInvalidPrecision),
		errors.Is(err, fastpath.ErrInvalidSequence),
		errors.Is(err, sysinfo.ErrInvalidSequence),
		errors.Is(err, sysinfo.ErrInvalidLeafLimbs):
		return ExitUsage
	case errors.Is(err, errVerifyIntegrity),
		errors.Is(err, fibc.ErrInvalidFormat),
		errors.Is(err, fibc.ErrTrailingBytes),
		errors.Is(err, fibc.ErrInvalidTopLimbs),
		errors.Is(err, fibc.ErrInvalidMerkleChunk),
		errors.Is(err, fibc.ErrInvalidMerkleProof),
		errors.Is(err, oracle.ErrInvalidEd25519Key),
		errors.Is(err, oracle.ErrInsecureKeyPermissions),
		errors.Is(err, oracle.ErrEd25519SignatureInvalid),
		errors.Is(err, oracle.ErrEd25519SignatureRequired),
		errors.Is(err, protocol.ErrLineTooLong),
		errors.Is(err, protocol.ErrProtocolViolation),
		errors.Is(err, protocol.ErrChallengeMismatch),
		errors.Is(err, protocol.ErrCommittedFileMismatch):
		return ExitVerifyFail
	default:
		return ExitRuntimeIO
	}
}

func printHelp(w io.Writer) {
	const helpText = `fibtitan - Universal autonomous Fibonacci engine (0 CU local, zero residual disk default)

Usage:
  fibtitan calc <N> [flags]
  fibtitan list <N1,N2,...> [flags]
  fibtitan verify <path> [flags]
  fibtitan plan <N> [flags]
  fibtitan doctor [flags]
  fibtitan campaign [flags]
  fibtitan version | -v | --version
  fibtitan help | -h | --help

Flags:
  --sequence <fib|lucas|pair>              Sequence to evaluate (default: fib)
  --engine <auto|inproc|cpu|cuda>          Execution engine (default: auto)
  --format <sci|bin|none>                  Output format (default: sci; bin opt-in with -o)
  -p, --precision <1..34>                  Scientific significant digits (default: 7)
  --challenge-primes <16..32>              Interactive 63-bit challenge prime count (default: 16)
  --leaf-limbs <0|>=32>                    Override leaf limb size (default: 0 auto)
  --spill-dir <dir>                        Temporary OOC spill directory (purged on exit)
  --punch-hole / --no-punch-hole           Enable/disable FALLOC_FL_PUNCH_HOLE (default: true)
  --compact <auto|off|sb2|sb3>             Compact OOC decomposition mode (default: auto)
  -o, --output <path>                      Opt-in atomic .fibc/.lucc output path
  --cert-out <path>                        Atomic TitanCert v1/v1.1/v1.2 JSON output path
  --merkle-chunk <0|1M..64M>               Power-of-2 RFC 6962 Merkle chunk size
  --merkle-root <64-hex>                   Expected RFC 6962 Merkle root during verify
  --verify-merkle-chunk <idx>              Verify O(log C) RFC 6962 inclusion proof for chunk idx
  --sign-key, --sign-ed25519 <path>        Opt-in Ed25519 private key path (0600)
  --verify-pubkey, --pubkey <path>         Opt-in Ed25519 public key path
  --require-ed25519                        Require valid Ed25519 signature during verify
  --checkpoint-dir <dir>                   Opt-in R3 checkpoint directory (auto-purged on success)
  --checkpoint-policy <auto|half|quarter|all|off>  Checkpoint boundary policy (default: auto)
  --keep-checkpoints                       Preserve checkpoint frames after successful completion
  --resume <dir>                           Resume an R3 run from a validated checkpoint directory
  --worker-dir <dir>                       Priority directory for fibtitan-cpu / fibtitan-cuda
  -t, --threads <0..4096>                  Worker thread count (default: 0 auto)
  --timeout <duration>                     Global timeout (default: 120m for calc/list; exit 5 on expiration)
  --json                                   Emit structured JSON output on stdout
  -q, --quiet                              Suppress progress and non-essential output

Campaign flags (fibtitan campaign):
  --profile <A|B>                          Disk campaign profile (default: A)
  --steps <N1,N2,...>                      Override default ordered campaign milestones
  --dry-run                                Run doctor + plan pre-flight only (0 bytes written)
  --max-tbw-gib <uint>                     Fail-closed cumulative TBW ceiling in GiB (default: 2500)
  --min-nvme-gbs <float>                   Minimum sustained I/O on 500B in GB/s (default: 3.0)
  --out-dir <dir>                          Directory for archived TitanCerts and campaign reports
  --include-1t-bin-e2e                     Opt-in F(1T) bin + Merkle 16M verify + immediate delete
`
	_, _ = io.WriteString(w, helpText)
}

func computeSustainedIOGBs(readBytes, writeBytes, elapsedMS uint64) float64 {
	if elapsedMS == 0 || (readBytes == 0 && writeBytes == 0) {
		return 0.0
	}
	return (float64(readBytes) + float64(writeBytes)) / (float64(elapsedMS) * 1e6)
}

func durationToUint64MS(d time.Duration) uint64 {
	if d <= 0 {
		return 0
	}
	return uint64(d / time.Millisecond)
}

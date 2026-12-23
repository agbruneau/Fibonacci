package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibTitan/internal/dag"
	"github.com/agbruneau/Fibonacci/FibTitan/internal/fastpath"
	"github.com/agbruneau/Fibonacci/FibTitan/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibTitan/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibTitan/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibTitan/internal/sysinfo"
)

var (
	// Version is the semantic milestone version overridden at link time via -ldflags.
	Version = "0.2.0-m2"
	// Commit is the short git commit hash overridden at link time via -ldflags.
	Commit = "unknown"
)

var errVerifyIntegrity = errors.New("cli: verification failed")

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
	HasGPU            bool   `json:"has_gpu"`
	GPUName           string `json:"gpu_name,omitempty"`
	GPUVRAMTotalBytes uint64 `json:"gpu_vram_total_bytes"`
	GPUVRAMFreeBytes  uint64 `json:"gpu_vram_free_bytes"`
	CPUWorkerPath     string `json:"cpu_worker_path,omitempty"`
	CUDAWorkerPath    string `json:"cuda_worker_path,omitempty"`
	LocalCUCost       uint64 `json:"local_cu_cost"`
	OK                bool   `json:"ok"`
}

// CalcJSONReport is the structured JSON output emitted by `fibtitan calc --json`.
type CalcJSONReport struct {
	N              uint64                  `json:"n"`
	Regime         string                  `json:"regime"`
	Engine         string                  `json:"engine"`
	Bitlen         uint64                  `json:"bitlen"`
	Limbs          uint64                  `json:"limbs"`
	FIBCSHA256     string                  `json:"fibc_sha256"`
	BoundarySHA256 string                  `json:"boundary_sha256"`
	Sci            string                  `json:"sci"`
	SciPrecision   int                     `json:"sci_precision"`
	PeakDiskBytes  uint64                  `json:"peak_disk_bytes"`
	RAMPeakBytes   uint64                  `json:"ram_peak_bytes"`
	ElapsedMS      uint64                  `json:"elapsed_ms"`
	LocalCUCost    uint64                  `json:"local_cu_cost"`
	DiskReleased   bool                    `json:"disk_released"`
	OutputPath     string                  `json:"output_path,omitempty"`
	CertPath       string                  `json:"cert_path,omitempty"`
	Certificate    oracle.TitanCertificate `json:"certificate"`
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
}

// VerifyJSONReport is the structured JSON output emitted by `fibtitan verify --json`.
// ParentCassiniOK and StepModOK are intentionally omitted on .fibc targets (E-01).
type VerifyJSONReport struct {
	Status               string `json:"status"`
	TargetKind           string `json:"target_kind"`
	Verified             bool   `json:"verified"`
	Items                int    `json:"items"`
	N                    uint64 `json:"n"`
	Bitlen               uint64 `json:"bitlen"`
	Limbs                uint64 `json:"limbs"`
	FIBCSHA256           string `json:"fibc_sha256"`
	Sci                  string `json:"sci"`
	CertVersion          string `json:"cert_version,omitempty"`
	ChallengePrimesCount int    `json:"challenge_primes_count"`
	ParentCassiniOK      *bool  `json:"parent_cassini_ok,omitempty"`
	StepModOK            *bool  `json:"step_mod_ok,omitempty"`
	MerkleRootSHA256     string `json:"merkle_root_sha256,omitempty"`
	MerkleVerified       bool   `json:"merkle_verified"`
	Ed25519Verified      bool   `json:"ed25519_verified"`
	VerifyMS             uint64 `json:"verify_ms"`
	Notice               string `json:"notice,omitempty"`
}

type runner struct {
	probeFn     func(ctx context.Context, spillDir, workerDir string) (*sysinfo.HostInfo, error)
	probeRAMFn  func() (uint64, uint64, error)
	runWorkerFn func(ctx context.Context, cfg protocol.SessionConfig) (*protocol.SessionResult, error)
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
		return ExitUsage
	}

	if cmd.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cmd.Timeout)
		defer cancel()
	}

	execErr := r.dispatch(ctx, cmd, stdout, stderr)
	if execErr == nil {
		return ExitOK
	}
	code := classifyError(execErr)
	if !cmd.Quiet {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", execErr)
	}
	return code
}

func (r *runner) dispatch(ctx context.Context, cmd *Command, stdout, stderr io.Writer) error {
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
		return r.runPlan(ctx, cmd, stdout)
	case "calc":
		return r.runCalc(ctx, cmd, stdout, stderr)
	case "list":
		return r.runList(ctx, cmd, stdout, stderr)
	case "verify":
		return r.runVerify(cmd, stdout)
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

func (r *runner) runPlan(ctx context.Context, cmd *Command, stdout io.Writer) error {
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
		return r.runCalcInproc(ctx, cmd, targetN)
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

func (r *runner) runCalcInproc(ctx context.Context, cmd *Command, targetN uint64) (*CalcJSONReport, error) {
	maxRAM, err := r.resolveInprocRAMLimit(targetN)
	if err != nil {
		return nil, err
	}

	var (
		binBuf  bytes.Buffer
		mb      *fibc.MerkleBuilder
		merkleW io.Writer
	)
	if cmd.MerkleChunkBytes > 0 {
		mb, err = fibc.NewMerkleBuilder(cmd.MerkleChunkBytes)
		if err != nil {
			return nil, err
		}
		merkleW = mb
	}

	fpOpts := fastpath.Options{
		SciPrecision:    cmd.Precision,
		ChallengePrimes: cmd.ChallengePrimes,
		MaxRAMBytes:     maxRAM,
		EmitV11Stats:    true,
		WriteFIBC:       selectInprocWriter(cmd.Format == "bin", &binBuf, merkleW),
	}

	res, err := fastpath.ComputeSingle(ctx, targetN, fpOpts)
	if err != nil {
		return nil, err
	}
	if mb != nil {
		if mErr := attachMerkleToCert(&res.Certificate, cmd.MerkleChunkBytes, mb); mErr != nil {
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
	item := sessRes.Items[0]
	return &CalcJSONReport{
		N:              item.N,
		Regime:         item.Regime,
		Engine:         item.Engine,
		Bitlen:         item.Bitlen,
		Limbs:          item.Limbs,
		FIBCSHA256:     item.FIBCSHA256,
		BoundarySHA256: item.BoundarySHA256,
		Sci:            item.Sci,
		SciPrecision:   cmd.Precision,
		PeakDiskBytes:  sessRes.PeakDiskBytes,
		RAMPeakBytes:   sessRes.RAMPeakBytes,
		ElapsedMS:      sessRes.ElapsedMS,
		LocalCUCost:    0,
		DiskReleased:   true,
		OutputPath:     cmd.Output,
		Certificate:    item.Certificate,
	}, nil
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
		it := &sessRes.Items[i]
		items[i] = CalcJSONReport{
			N:              it.N,
			Regime:         it.Regime,
			Engine:         it.Engine,
			Bitlen:         it.Bitlen,
			Limbs:          it.Limbs,
			FIBCSHA256:     it.FIBCSHA256,
			BoundarySHA256: it.BoundarySHA256,
			Sci:            it.Sci,
			SciPrecision:   cmd.Precision,
			PeakDiskBytes:  sessRes.PeakDiskBytes,
			RAMPeakBytes:   sessRes.RAMPeakBytes,
			ElapsedMS:      sessRes.ElapsedMS,
			LocalCUCost:    0,
			DiskReleased:   true,
			OutputPath:     cmd.Output,
			Certificate:    it.Certificate,
		}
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

func (r *runner) runVerify(cmd *Command, stdout io.Writer) error {
	start := time.Now()
	absPath, err := filepath.Abs(cmd.TargetPath)
	if err != nil {
		return fmt.Errorf("%w: resolve path: %w", errVerifyIntegrity, err)
	}
	root, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return fmt.Errorf("%w: open dir: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filepath.Base(absPath))
	if err != nil {
		return fmt.Errorf("%w: open target: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = f.Close() }()

	var magic [4]byte
	nRead, readErr := io.ReadFull(f, magic[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: read header: %w", errVerifyIntegrity, readErr)
	}
	stream := io.MultiReader(bytes.NewReader(magic[:nRead]), f)

	var rep *VerifyJSONReport
	if nRead == 4 && string(magic[:]) == fibc.Magic {
		rep, err = verifyFIBCStream(stream, absPath, cmd, start)
	} else {
		rep, err = verifyCertStream(stream, cmd, start)
	}
	if err != nil {
		return err
	}
	return emitVerifyOutput(stdout, cmd, rep)
}

func verifyFIBCStream(r io.Reader, absPath string, cmd *Command, start time.Time) (*VerifyJSONReport, error) {
	primes, err := oracle.DrawChallengePrimes(cmd.ChallengePrimes)
	if err != nil {
		return nil, fmt.Errorf("%w: draw challenge primes: %w", errVerifyIntegrity, err)
	}

	var (
		mb      *fibc.MerkleBuilder
		inspect = r
	)
	if cmd.MerkleChunkBytes > 0 {
		mb, err = fibc.NewMerkleBuilder(cmd.MerkleChunkBytes)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errVerifyIntegrity, err)
		}
		inspect = io.TeeReader(r, mb)
	}

	var (
		lastFrame *fibc.FrameSummary
		lastSci   string
	)
	count, err := fibc.InspectFrameStream(inspect, primes, func(s *fibc.FrameSummary) error {
		if vErr := verifySingleFrameMath(s, primes); vErr != nil {
			return vErr
		}
		sci, sErr := fibc.FormatScientific61(s.Bitlen, s.TopLimbs, s.Limbs <= fibc.BoundaryLimbWindow, cmd.Precision)
		if sErr != nil {
			return fmt.Errorf("%w: format sci61: %w", errVerifyIntegrity, sErr)
		}
		lastFrame = s
		lastSci = sci
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errVerifyIntegrity, err)
	}

	merkleRootHex, merkleVerified, err := finalizeFIBCMerkleChecks(absPath, cmd, mb)
	if err != nil {
		return nil, err
	}
	return &VerifyJSONReport{
		Status:               "VERIFIED_END_TO_END",
		TargetKind:           "fibc",
		Verified:             true,
		Items:                count,
		N:                    lastFrame.N,
		Bitlen:               lastFrame.Bitlen,
		Limbs:                lastFrame.Limbs,
		FIBCSHA256:           lastFrame.FIBCSHA256,
		Sci:                  lastSci,
		ChallengePrimesCount: len(primes),
		MerkleRootSHA256:     merkleRootHex,
		MerkleVerified:       merkleVerified,
		VerifyMS:             durationToUint64MS(time.Since(start)),
	}, nil
}

func finalizeFIBCMerkleChecks(absPath string, cmd *Command, mb *fibc.MerkleBuilder) (rootHex string, verified bool, err error) {
	if mb == nil {
		return "", false, nil
	}
	rootArr, _, sumErr := mb.Sum()
	if sumErr != nil {
		return "", false, fmt.Errorf("%w: %w", errVerifyIntegrity, sumErr)
	}
	rootHex = hex.EncodeToString(rootArr[:])
	expectedRoot := rootArr
	if cmd.ExpectedMerkleRoot != "" {
		if subtle.ConstantTimeCompare([]byte(rootHex), []byte(cmd.ExpectedMerkleRoot)) != 1 {
			return "", false, fmt.Errorf("%w: merkle_root_sha256 mismatch (got %s, want %s)",
				errVerifyIntegrity, rootHex, cmd.ExpectedMerkleRoot)
		}
		rawExp, _ := hex.DecodeString(cmd.ExpectedMerkleRoot)
		copy(expectedRoot[:], rawExp)
		verified = true
	}
	if cmd.VerifyMerkleChunkSet {
		if pErr := verifyFIBCChunkInclusion(absPath, cmd.MerkleChunkBytes, cmd.VerifyMerkleChunk, expectedRoot); pErr != nil {
			return "", false, pErr
		}
		verified = true
	}
	return rootHex, verified, nil
}

func verifyFIBCChunkInclusion(absPath string, chunkBytes, chunkIdx uint64, expectedRoot [32]byte) error {
	rootDir, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return fmt.Errorf("%w: open dir for merkle proof: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = rootDir.Close() }()

	pf, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return fmt.Errorf("%w: open file for merkle proof: %w", errVerifyIntegrity, err)
	}
	proof, _, pErr := fibc.BuildMerkleProofFromReader(pf, chunkBytes, chunkIdx)
	_ = pf.Close()
	if pErr != nil {
		return fmt.Errorf("%w: build merkle proof: %w", errVerifyIntegrity, pErr)
	}

	cf, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return fmt.Errorf("%w: reopen file for chunk verification: %w", errVerifyIntegrity, err)
	}
	defer func() { _ = cf.Close() }()

	offset := chunkIdx * chunkBytes
	if offset > math.MaxInt64 || proof.ChunkLen > math.MaxInt {
		return fmt.Errorf("%w: chunk offset or length overflow", errVerifyIntegrity)
	}
	if _, sErr := cf.Seek(int64(offset), io.SeekStart); sErr != nil {
		return fmt.Errorf("%w: seek chunk %d: %w", errVerifyIntegrity, chunkIdx, sErr)
	}
	chunkData := make([]byte, int(proof.ChunkLen))
	if _, rErr := io.ReadFull(cf, chunkData); rErr != nil {
		return fmt.Errorf("%w: read chunk %d: %w", errVerifyIntegrity, chunkIdx, rErr)
	}
	if vErr := fibc.VerifyMerkleInclusion(chunkData, proof, expectedRoot); vErr != nil {
		return fmt.Errorf("%w: %w", errVerifyIntegrity, vErr)
	}
	return nil
}

func verifySingleFrameMath(s *fibc.FrameSummary, primes []uint64) error {
	if s.N > oracle.MaxSupportedIndex {
		return fmt.Errorf("%w: index %d exceeds max", errVerifyIntegrity, s.N)
	}
	wantBitlen := oracle.ExactBitlen(s.N)
	if s.Bitlen != wantBitlen {
		return fmt.Errorf("%w: bitlen %d != exact %d", errVerifyIntegrity, s.Bitlen, wantBitlen)
	}
	if len(s.LowLimbs) > 0 {
		wantLow := oracle.FastDoublingMod2Pow64W(s.N, len(s.LowLimbs))
		if !slices.Equal(s.LowLimbs, wantLow) {
			return fmt.Errorf("%w: low_limbs mismatch for F(%d)", errVerifyIntegrity, s.N)
		}
	}
	if err := oracle.VerifyTopLimbsBinet(s.N, s.Bitlen, s.TopLimbs); err != nil {
		return fmt.Errorf("%w: %w", errVerifyIntegrity, err)
	}
	for i, p := range primes {
		want, _ := oracle.FastDoublingModUint64(s.N, p)
		if s.Residues[i] != want {
			return fmt.Errorf("%w: modular residue mismatch at prime %d for F(%d)", errVerifyIntegrity, i, s.N)
		}
	}
	return nil
}

func verifyCertStream(r io.Reader, cmd *Command, start time.Time) (*VerifyJSONReport, error) {
	limited := io.LimitReader(r, MaxCertFileBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("%w: read cert: %w", errVerifyIntegrity, err)
	}
	if len(raw) > MaxCertFileBytes {
		return nil, fmt.Errorf("%w: certificate exceeds %d bytes", errVerifyIntegrity, MaxCertFileBytes)
	}

	var cert oracle.TitanCertificate
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dErr := dec.Decode(&cert); dErr != nil {
		return nil, fmt.Errorf("%w: decode certificate JSON: %w", errVerifyIntegrity, dErr)
	}

	var expectedPub ed25519.PublicKey
	if cmd.VerifyPubkey != "" {
		var kErr error
		expectedPub, kErr = oracle.LoadEd25519PublicKeyFile(cmd.VerifyPubkey)
		if kErr != nil {
			return nil, fmt.Errorf("%w: load verify pubkey: %w", errVerifyIntegrity, kErr)
		}
	}
	if vErr := oracle.VerifyCertV11(&cert, oracle.VerifyCertOptions{
		ExpectedEd25519Pubkey: expectedPub,
		RequireEd25519:        cmd.RequireEd25519,
	}); vErr != nil {
		return nil, fmt.Errorf("%w: %w", errVerifyIntegrity, vErr)
	}
	derivedSci, err := fibc.FormatScientific61(cert.Bitlen, cert.TopLimbs, cert.Limbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
	if err != nil || derivedSci != cert.Sci {
		return nil, fmt.Errorf("%w: certificate sci %q disagrees with sci61 %q", errVerifyIntegrity, cert.Sci, derivedSci)
	}

	cassini := cert.ParentCassiniOK
	stepMod := cert.StepModOK
	ed25519Verified := cert.Ed25519Pubkey != "" && cert.Ed25519Sig != ""
	return &VerifyJSONReport{
		Status:               "CERT_CONSISTENT_NOT_E2E_PROOF",
		TargetKind:           "cert",
		Verified:             true,
		Items:                1,
		N:                    cert.N,
		Bitlen:               cert.Bitlen,
		Limbs:                cert.Limbs,
		FIBCSHA256:           cert.FIBCSHA256,
		Sci:                  cert.Sci,
		CertVersion:          cert.CertVersion,
		ChallengePrimesCount: len(cert.ChallengePrimes),
		ParentCassiniOK:      &cassini,
		StepModOK:            &stepMod,
		MerkleRootSHA256:     cert.MerkleRootSHA256,
		MerkleVerified:       false,
		Ed25519Verified:      ed25519Verified,
		VerifyMS:             durationToUint64MS(time.Since(start)),
		Notice:               "TitanCert internal consistency verified; only a .fibc frame verified with fresh challenge primes constitutes an end-to-end proof.",
	}, nil
}

func loadOptionalSigningKey(path string) (ed25519.PrivateKey, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	priv, err := oracle.LoadEd25519PrivateKeyFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: load signing key: %w", errVerifyIntegrity, err)
	}
	return priv, nil
}

func selectInprocWriter(wantBin bool, binBuf *bytes.Buffer, merkleWriter io.Writer) io.Writer {
	switch {
	case wantBin && merkleWriter != nil:
		return io.MultiWriter(binBuf, merkleWriter)
	case wantBin:
		return binBuf
	case merkleWriter != nil:
		return merkleWriter
	default:
		return nil
	}
}

func attachMerkleToCert(cert *oracle.TitanCertificate, chunkBytes uint64, mb *fibc.MerkleBuilder) error {
	root, _, err := mb.Sum()
	if err != nil {
		return err
	}
	cert.MerkleChunkBytes = chunkBytes
	cert.MerkleRootSHA256 = hex.EncodeToString(root[:])
	return oracle.SealCert(cert)
}

func attachPerFrameMerkle(results []*fastpath.Result, chunkBytes uint64, roots []string) error {
	if len(roots) != len(results) {
		return fmt.Errorf("%w: merkle frame count %d != results %d", errVerifyIntegrity, len(roots), len(results))
	}
	for i := 0; i < len(results) && i < len(roots); i++ {
		res := results[i]
		res.Certificate.MerkleChunkBytes = chunkBytes
		res.Certificate.MerkleRootSHA256 = roots[i]
		if err := oracle.SealCert(&res.Certificate); err != nil {
			return err
		}
	}
	return nil
}

type perFrameMerkleCollector struct {
	chunkBytes uint64
	hdrBuf     [fibc.HeaderSize]byte
	hdrLen     int
	remaining  uint64
	active     *fibc.MerkleBuilder
	roots      []string
}

func newPerFrameMerkleCollector(chunkBytes uint64) *perFrameMerkleCollector {
	return &perFrameMerkleCollector{chunkBytes: chunkBytes}
}

func (c *perFrameMerkleCollector) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		if c.active == nil {
			need := fibc.HeaderSize - c.hdrLen
			take := min(len(p), need)
			copy(c.hdrBuf[c.hdrLen:], p[:take])
			c.hdrLen += take
			p = p[take:]
			if c.hdrLen < fibc.HeaderSize {
				continue
			}
			hdr, err := fibc.DecodeHeader(c.hdrBuf[:])
			if err != nil {
				return 0, err
			}
			mb, err := fibc.NewMerkleBuilder(c.chunkBytes)
			if err != nil {
				return 0, err
			}
			_, _ = mb.Write(c.hdrBuf[:])
			c.active = mb
			c.hdrLen = 0
			c.remaining = hdr.Limbs * 8
			if c.remaining == 0 {
				if err := c.finishFrame(); err != nil {
					return 0, err
				}
			}
			continue
		}
		take := min(uint64(len(p)), c.remaining)
		_, _ = c.active.Write(p[:take])
		p = p[take:]
		c.remaining -= take
		if c.remaining == 0 {
			if err := c.finishFrame(); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

func (c *perFrameMerkleCollector) finishFrame() error {
	root, _, err := c.active.Sum()
	if err != nil {
		return err
	}
	c.roots = append(c.roots, hex.EncodeToString(root[:]))
	c.active = nil
	return nil
}

func buildPlanOptions(cmd *Command, targetN uint64, engine string) sysinfo.PlanOptions {
	return sysinfo.PlanOptions{
		TargetN:           targetN,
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
	return protocol.SessionConfig{
		WorkerBinaryPath: workerBin,
		Init: protocol.InitMessage{
			Mode:             mode,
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

func calcReportFromFastpath(res *fastpath.Result, cmd *Command) *CalcJSONReport {
	return &CalcJSONReport{
		N:              res.N,
		Regime:         res.Regime,
		Engine:         "inproc",
		Bitlen:         res.Bitlen,
		Limbs:          res.Limbs,
		FIBCSHA256:     res.FIBCSHA256,
		BoundarySHA256: res.BoundarySHA256,
		Sci:            res.Sci,
		SciPrecision:   cmd.Precision,
		PeakDiskBytes:  0,
		RAMPeakBytes:   res.RAMPeakBytes,
		ElapsedMS:      res.ElapsedMS,
		LocalCUCost:    0,
		DiskReleased:   true,
		OutputPath:     cmd.Output,
		Certificate:    res.Certificate,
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

func purgeRunArtifacts(spillDir, ckptDir string, succeeded, keepCheckpoints bool) {
	purgeSpillDir(spillDir)
	purgeCheckpointDir(ckptDir, succeeded, keepCheckpoints)
}

func purgeSpillDir(spillDir string) {
	if strings.TrimSpace(spillDir) == "" {
		return
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if isTempSpillName(e.Name()) {
			_ = os.Remove(filepath.Join(spillDir, e.Name()))
		}
	}
}

func isTempSpillName(name string) bool {
	if strings.HasPrefix(name, ".fibtitan_slab_") || strings.HasSuffix(name, ".fibc.tmp") {
		return true
	}
	return strings.HasPrefix(name, ".fibtitan-") && strings.HasSuffix(name, ".tmp")
}

func purgeCheckpointDir(ckptDir string, succeeded, keepCheckpoints bool) {
	if strings.TrimSpace(ckptDir) == "" {
		return
	}
	if entries, err := os.ReadDir(ckptDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".tmp") {
				_ = os.Remove(filepath.Join(ckptDir, e.Name()))
			}
		}
	}
	if succeeded {
		_ = os.Remove(filepath.Join(ckptDir, ".fibtitan.lock"))
		if !keepCheckpoints {
			for _, name := range []string{"state_a.fibc", "state_b.fibc", "checkpoint.json"} {
				_ = os.Remove(filepath.Join(ckptDir, name))
			}
		}
	}
}

func writeCertAtomically(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeBytesAtomically(path, data)
}

func writeBytesAtomically(path string, data []byte) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absPath)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return mkErr
	}
	tmp, err := os.CreateTemp(dir, ".fibtitan-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, wErr := tmp.Write(data); wErr != nil {
		_ = tmp.Close()
		return wErr
	}
	if sErr := tmp.Sync(); sErr != nil {
		_ = tmp.Close()
		return sErr
	}
	if cErr := tmp.Close(); cErr != nil {
		return cErr
	}
	if rErr := os.Rename(tmpPath, absPath); rErr != nil {
		return rErr
	}
	published = true
	return nil
}

func emitCalcOutput(stdout io.Writer, cmd *Command, rep *CalcJSONReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	switch cmd.Format {
	case "none":
		_, _ = fmt.Fprintf(stdout, "F(%d) bitlen=%d limbs=%d sha256=%s regime=%s engine=%s\n",
			rep.N, rep.Bitlen, rep.Limbs, rep.FIBCSHA256, rep.Regime, rep.Engine)
	default:
		_, _ = fmt.Fprintf(stdout, "F(%d) = %s (bitlen=%d, sha256=%s)\n",
			rep.N, rep.Sci, rep.Bitlen, rep.FIBCSHA256)
	}
	return nil
}

func emitListOutput(stdout io.Writer, cmd *Command, rep *ListJSONReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	for i := range rep.Items {
		it := &rep.Items[i]
		_, _ = fmt.Fprintf(stdout, "F(%d) = %s (bitlen=%d, sha256=%s)\n",
			it.N, it.Sci, it.Bitlen, it.FIBCSHA256)
	}
	return nil
}

func emitVerifyOutput(stdout io.Writer, cmd *Command, rep *VerifyJSONReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	if cmd.Quiet {
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "%s: kind=%s items=%d N=%d sha256=%s\n",
		rep.Status, rep.TargetKind, rep.Items, rep.N, rep.FIBCSHA256)
	if rep.Notice != "" {
		_, _ = fmt.Fprintf(stdout, "notice: %s\n", rep.Notice)
	}
	return nil
}

func writeJSONOutput(w io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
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
  fibtitan version | -v | --version
  fibtitan help | -h | --help

Flags:
  --engine <auto|inproc|cpu|cuda>          Execution engine (default: auto)
  --format <sci|bin|none>                  Output format (default: sci; bin opt-in with -o)
  -p, --precision <1..34>                  Scientific significant digits (default: 7)
  --challenge-primes <16..32>              Interactive 63-bit challenge prime count (default: 16)
  --leaf-limbs <0|>=32>                    Override leaf limb size (default: 0 auto)
  --spill-dir <dir>                        Temporary OOC spill directory (purged on exit)
  --punch-hole / --no-punch-hole           Enable/disable FALLOC_FL_PUNCH_HOLE (default: true)
  --compact <auto|off|sb2|sb3>             Compact OOC decomposition mode (default: auto)
  -o, --output <path>                      Opt-in atomic .fibc output path
  --cert-out <path>                        Atomic TitanCert v1/v1.1 JSON output path (<= 4 KiB)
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
`
	_, _ = io.WriteString(w, helpText)
}

func durationToUint64MS(d time.Duration) uint64 {
	if d <= 0 {
		return 0
	}
	return uint64(d / time.Millisecond)
}

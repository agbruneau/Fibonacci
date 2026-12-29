package report

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// ProofLocalFIBCVerified indicates a .fibc artifact was pulled locally and
	// verified end-to-end with fresh local challenge primes (strongest proof).
	ProofLocalFIBCVerified = "LOCAL_FIBC_VERIFIED_END_TO_END"
	// ProofRemoteDualEngine indicates independent CPU (fibcalc) and GPU (fibtitan)
	// engines agreed cryptographically on the remote VM and passed local cert verification.
	ProofRemoteDualEngine = "REMOTE_DUAL_ENGINE_AGREEMENT"
	// ProofRemoteCertConsistent indicates a signed remote TitanCert passed local
	// algebraic and Ed25519 signature verification (not an E2E .fibc proof).
	ProofRemoteCertConsistent = "REMOTE_CERT_CONSISTENT"
	// ProofNone indicates no cryptographic proof was produced.
	ProofNone = "NONE"

	// DefaultSSHTeardownNotice reminds operators that FibColab never calls cloud
	// provider billing APIs and cannot terminate external SSH VMs automatically.
	DefaultSSHTeardownNotice = "REMINDER: FibColab purged remote run artifacts and /dev/shm secrets, but does NOT call cloud provider APIs. Manually stop or terminate your external SSH VM in your provider console to stop hourly USD billing."
)

// ProofRank returns an integer strength rank for SEC-COL-06 proof statuses.
func ProofRank(status string) int {
	switch status {
	case ProofLocalFIBCVerified:
		return 3
	case ProofRemoteDualEngine:
		return 2
	case ProofRemoteCertConsistent:
		return 1
	default:
		return 0
	}
}

// NativeTitanCertificate mirrors the native JSON format emitted by fibcalc and
// fibtitan for .cert.json files (preserved verbatim for native verify tools).
type NativeTitanCertificate struct {
	CertVersion           string   `json:"cert_version"`
	ProtocolVersion       int      `json:"protocol_version"`
	Sequence              string   `json:"sequence,omitempty"`
	Engine                string   `json:"engine"`
	Regime                string   `json:"regime"`
	N                     uint64   `json:"n"`
	Bitlen                uint64   `json:"bitlen,omitempty"`
	Limbs                 uint64   `json:"limbs,omitempty"`
	FIBCSHA256            string   `json:"fibc_sha256,omitempty"`
	BoundarySHA256        string   `json:"boundary_sha256,omitempty"`
	LowLimbs              []uint64 `json:"low_limbs,omitempty"`
	TopLimbs              []uint64 `json:"top_limbs,omitempty"`
	Sci                   string   `json:"sci,omitempty"`
	SciPrecision          int      `json:"sci_precision"`
	ParentCassiniOK       bool     `json:"parent_cassini_ok"`
	StepModOK             bool     `json:"step_mod_ok"`
	ChallengePrimes       []uint64 `json:"challenge_primes"`
	Residues              []uint64 `json:"residues,omitempty"`
	LucasBitlen           uint64   `json:"lucas_bitlen,omitempty"`
	LucasLimbs            uint64   `json:"lucas_limbs,omitempty"`
	LUCCSHA256            string   `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string   `json:"lucas_boundary_sha256,omitempty"`
	LucasLowLimbs         []uint64 `json:"lucas_low_limbs,omitempty"`
	LucasTopLimbs         []uint64 `json:"lucas_top_limbs,omitempty"`
	LucasSci              string   `json:"lucas_sci,omitempty"`
	LucasResidues         []uint64 `json:"lucas_residues,omitempty"`
	LucasMerkleRootSHA256 string   `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool    `json:"lucas_identity_ok,omitempty"`
	PeakDiskBytes         *uint64  `json:"peak_disk_bytes,omitempty"`
	RAMPeakBytes          *uint64  `json:"ram_peak_bytes,omitempty"`
	ElapsedMS             *uint64  `json:"elapsed_ms,omitempty"`
	LocalCUCost           *uint64  `json:"local_cu_cost,omitempty"`
	MerkleChunkBytes      uint64   `json:"merkle_chunk_bytes,omitempty"`
	MerkleRootSHA256      string   `json:"merkle_root_sha256,omitempty"`
	CertSHA256            string   `json:"cert_sha256"`
	Ed25519Pubkey         string   `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig            string   `json:"ed25519_sig,omitempty"`
}

// ParseNativeTitanCertificate decodes a .cert.json document from fibcalc or fibtitan.
func ParseNativeTitanCertificate(data []byte) (*NativeTitanCertificate, error) {
	if len(data) == 0 {
		return nil, errors.New("report: empty certificate payload")
	}
	var cert NativeTitanCertificate
	if err := json.Unmarshal(bytes.TrimSpace(data), &cert); err != nil {
		return nil, fmt.Errorf("report: parse TitanCert JSON: %w", err)
	}
	return &cert, nil
}

// SessionSummary describes a Colab session line in reports.
type SessionSummary struct {
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	Hardware string `json:"hardware,omitempty"`
	Shape    string `json:"shape,omitempty"`
	Variant  string `json:"variant,omitempty"`
	Status   string `json:"status,omitempty"`
	Orphan   bool   `json:"orphan,omitempty"`
}

// ErrorReport is emitted on stdout in --json mode when a CLI command fails
// before producing a subcommand-specific report.
type ErrorReport struct {
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code"`
	ExitCode  int    `json:"exit_code"`
	Error     string `json:"error"`
}

// AuthCheckReport is the structured JSON output of `fibcolab auth-check --json`.
type AuthCheckReport struct {
	ColabBin          string           `json:"colab_bin"`
	ColabVersion      string           `json:"colab_version"`
	AuthMode          string           `json:"auth_mode"`
	Email             string           `json:"email,omitempty"`
	ExpiresIn         string           `json:"expires_in,omitempty"`
	Scopes            []string         `json:"scopes,omitempty"`
	MissingScopes     []string         `json:"missing_scopes,omitempty"`
	UsageBalanceCU    float64          `json:"usage_balance_cu"`
	UsageRateCUHour   float64          `json:"usage_rate_cu_hour"`
	ActiveAssignments int              `json:"active_assignments"`
	Sessions          []SessionSummary `json:"sessions,omitempty"`
	OrphanSessions    []SessionSummary `json:"orphan_sessions,omitempty"`
	OK                bool             `json:"ok"`
	ErrorCode         string           `json:"error_code,omitempty"`
	RemediationHint   string           `json:"remediation_hint,omitempty"`
}

// PlanReport is the structured JSON output of `fibcolab plan --json`.
type PlanReport struct {
	N                 uint64   `json:"n,string"`
	Sequence          string   `json:"sequence,omitempty"`
	Bitlen            uint64   `json:"bitlen,string"`
	Limbs             uint64   `json:"limbs,string"`
	LucasBitlen       uint64   `json:"lucas_bitlen,string,omitempty"`
	LucasLimbs        uint64   `json:"lucas_limbs,string,omitempty"`
	ResultBytes       uint64   `json:"result_bytes,string"`
	Mode              string   `json:"mode"`
	GPUProfile        string   `json:"gpu_profile"`
	GPUTier           string   `json:"gpu_tier"`
	Regime            string   `json:"regime"`
	Strategy          string   `json:"strategy"`
	RAMMode           string   `json:"ram_mode,omitempty"`
	LeafLimbs         uint64   `json:"leaf_limbs,string"`
	LeafNTTLen        uint64   `json:"leaf_ntt_len,string"`
	PeakRAMBytes      uint64   `json:"peak_ram_bytes,string"`
	CPUPeakRAMBytes   uint64   `json:"cpu_peak_ram_bytes,string"`
	PeakDiskBytes     uint64   `json:"peak_disk_bytes,string"`
	EstimatedRunSec   uint64   `json:"estimated_run_sec,string"`
	DerivedTimeoutSec uint64   `json:"derived_timeout_sec,string"`
	BurnRateCUHour    float64  `json:"burn_rate_cu_hour"`
	BurnRateMeasured  bool     `json:"burn_rate_measured"`
	EstimatedMaxCU    float64  `json:"estimated_max_cu"`
	Provider          string   `json:"provider,omitempty"`
	HourlyRateUSD     float64  `json:"hourly_rate_usd,omitempty"`
	EstimatedMaxUSD   float64  `json:"estimated_max_usd,omitempty"`
	IOBackendMode     string   `json:"io_backend_mode,omitempty"`
	RemoteArch        string   `json:"remote_arch,omitempty"`
	TeardownNotice    string   `json:"teardown_notice,omitempty"`
	Feasible          bool     `json:"feasible"`
	ErrorCode         string   `json:"error_code,omitempty"`
	Reason            string   `json:"reason,omitempty"`
	Warnings          []string `json:"warnings,omitempty"`
}

// ProbeReport is the structured JSON output of `fibcolab probe --json`.
type ProbeReport struct {
	Session           string  `json:"session"`
	Endpoint          string  `json:"endpoint,omitempty"`
	Provider          string  `json:"provider,omitempty"`
	GPUTier           string  `json:"gpu_tier"`
	Transport         string  `json:"transport"`
	RemoteArch        string  `json:"remote_arch,omitempty"`
	GPUName           string  `json:"gpu_name,omitempty"`
	GPUComputeCap     string  `json:"gpu_compute_cap,omitempty"`
	GPUVRAMTotalBytes uint64  `json:"gpu_vram_total_bytes,string"`
	GPUVRAMFreeBytes  uint64  `json:"gpu_vram_free_bytes,string"`
	RAMTotalBytes     uint64  `json:"ram_total_bytes,string"`
	RAMAvailBytes     uint64  `json:"ram_avail_bytes,string"`
	TmpFSType         string  `json:"tmp_fs_type,omitempty"`
	SpillFS           string  `json:"spill_fs,omitempty"`
	TmpFreeBytes      uint64  `json:"tmp_free_bytes,string"`
	WorkDir           string  `json:"work_dir,omitempty"`
	WorkFSType        string  `json:"work_fs_type,omitempty"`
	WorkFreeBytes     uint64  `json:"work_free_bytes,string,omitempty"`
	DevShmBytes       uint64  `json:"dev_shm_bytes,string"`
	NVCCVersion       string  `json:"nvcc_version,omitempty"`
	GXXVersion        string  `json:"gxx_version,omitempty"`
	AVX2              bool    `json:"avx2"`
	BMI2              bool    `json:"bmi2"`
	IOUringOK         bool    `json:"io_uring_ok"`
	PunchHoleOK       bool    `json:"punch_hole_ok"`
	IOBackendMode     string  `json:"io_backend_mode,omitempty"`
	ToolchainReady    bool    `json:"toolchain_ready"`
	ElapsedMS         uint64  `json:"elapsed_ms,string"`
	EstimatedMaxCU    float64 `json:"estimated_max_cu"`
	HourlyRateUSD     float64 `json:"hourly_rate_usd,omitempty"`
	EstimatedMaxUSD   float64 `json:"estimated_max_usd,omitempty"`
	SessionStopped    bool    `json:"session_stopped"`
	TeardownNotice    string  `json:"teardown_notice,omitempty"`
	OK                bool    `json:"ok"`
	ErrorCode         string  `json:"error_code,omitempty"`
	Reason            string  `json:"reason,omitempty"`
}

// EngineRunSummary records the canonical output of one engine (CPU or GPU).
type EngineRunSummary struct {
	Engine                string `json:"engine"`
	Sequence              string `json:"sequence,omitempty"`
	Regime                string `json:"regime,omitempty"`
	Bitlen                uint64 `json:"bitlen,string"`
	Limbs                 uint64 `json:"limbs,string"`
	Sci                   string `json:"sci"`
	SciPrecision          int    `json:"sci_precision"`
	FIBCSHA256            string `json:"fibc_sha256"`
	BoundarySHA256        string `json:"boundary_sha256,omitempty"`
	LucasBitlen           uint64 `json:"lucas_bitlen,string,omitempty"`
	LucasLimbs            uint64 `json:"lucas_limbs,string,omitempty"`
	LucasSci              string `json:"lucas_sci,omitempty"`
	LUCCSHA256            string `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string `json:"lucas_boundary_sha256,omitempty"`
	LucasMerkleRootSHA256 string `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool  `json:"lucas_identity_ok,omitempty"`
	MerkleChunkBytes      uint64 `json:"merkle_chunk_bytes,string"`
	MerkleRootSHA256      string `json:"merkle_root_sha256,omitempty"`
	CertSHA256            string `json:"cert_sha256,omitempty"`
	Ed25519Verified       bool   `json:"ed25519_verified"`
	VerifyStatus          string `json:"verify_status,omitempty"`
	ElapsedMS             uint64 `json:"elapsed_ms,string"`
	PeakRAMBytes          uint64 `json:"peak_ram_bytes,string"`
	PeakDiskBytes         uint64 `json:"peak_disk_bytes,string"`
}

// FieldDiff captures a single field discrepancy between two engines.
type FieldDiff struct {
	Field string `json:"field"`
	Left  string `json:"left"`
	Right string `json:"right"`
}

// CrossVerifyComparison records deterministic parity assertions between CPU and GPU.
type CrossVerifyComparison struct {
	Match                    bool        `json:"match"`
	SciMatch                 bool        `json:"sci_match"`
	FIBCSHA256Match          bool        `json:"fibc_sha256_match"`
	BoundarySHA256Match      bool        `json:"boundary_sha256_match"`
	MerkleRootMatch          bool        `json:"merkle_root_match"`
	LucasSciMatch            bool        `json:"lucas_sci_match,omitempty"`
	LUCCSHA256Match          bool        `json:"lucc_sha256_match,omitempty"`
	LucasBoundarySHA256Match bool        `json:"lucas_boundary_sha256_match,omitempty"`
	LucasMerkleRootMatch     bool        `json:"lucas_merkle_root_match,omitempty"`
	LucasIdentityMatch       bool        `json:"lucas_identity_match,omitempty"`
	RemoteFIBCVerified       bool        `json:"remote_fibc_verified"`
	CompareCertExitCode      int         `json:"compare_cert_exit_code"`
	Diffs                    []FieldDiff `json:"diffs,omitempty"`
}

// RunReport is the structured JSON output of `fibcolab run` and `fibcolab cross-verify`.
type RunReport struct {
	Command               string                 `json:"command"`
	Mode                  string                 `json:"mode"`
	Sequence              string                 `json:"sequence,omitempty"`
	N                     uint64                 `json:"n,string"`
	Bitlen                uint64                 `json:"bitlen,string"`
	Limbs                 uint64                 `json:"limbs,string"`
	LucasBitlen           uint64                 `json:"lucas_bitlen,string,omitempty"`
	LucasLimbs            uint64                 `json:"lucas_limbs,string,omitempty"`
	ResultBytes           uint64                 `json:"result_bytes,string"`
	Session               string                 `json:"session"`
	Endpoint              string                 `json:"endpoint,omitempty"`
	GPUTier               string                 `json:"gpu_tier"`
	Transport             string                 `json:"transport"`
	ProofStatus           string                 `json:"proof_status"`
	Sci                   string                 `json:"sci"`
	SciPrecision          int                    `json:"sci_precision"`
	FIBCSHA256            string                 `json:"fibc_sha256"`
	BoundarySHA256        string                 `json:"boundary_sha256,omitempty"`
	LucasSci              string                 `json:"lucas_sci,omitempty"`
	LUCCSHA256            string                 `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string                 `json:"lucas_boundary_sha256,omitempty"`
	LucasMerkleRootSHA256 string                 `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool                  `json:"lucas_identity_ok,omitempty"`
	MerkleChunkBytes      uint64                 `json:"merkle_chunk_bytes,string"`
	MerkleRootSHA256      string                 `json:"merkle_root_sha256,omitempty"`
	Ed25519Verified       bool                   `json:"ed25519_verified"`
	LocalVerifyStatus     string                 `json:"local_verify_status,omitempty"`
	CertPath              string                 `json:"cert_path,omitempty"`
	PulledFIBCPath        string                 `json:"pulled_fibc_path,omitempty"`
	NotebookExportPath    string                 `json:"notebook_export_path,omitempty"`
	GPU                   *EngineRunSummary      `json:"gpu,omitempty"`
	CPU                   *EngineRunSummary      `json:"cpu,omitempty"`
	Comparison            *CrossVerifyComparison `json:"comparison,omitempty"`
	ElapsedMS             uint64                 `json:"elapsed_ms,string"`
	EstimatedMaxCU        float64                `json:"estimated_max_cu"`
	Provider              string                 `json:"provider,omitempty"`
	HourlyRateUSD         float64                `json:"hourly_rate_usd,omitempty"`
	EstimatedMaxUSD       float64                `json:"estimated_max_usd,omitempty"`
	IOBackendMode         string                 `json:"io_backend_mode,omitempty"`
	RemoteArch            string                 `json:"remote_arch,omitempty"`
	TeardownNotice        string                 `json:"teardown_notice,omitempty"`
	SessionStopped        bool                   `json:"session_stopped"`
	RemotePurged          bool                   `json:"remote_purged"`
	OK                    bool                   `json:"ok"`
	ErrorCode             string                 `json:"error_code,omitempty"`
	Reason                string                 `json:"reason,omitempty"`
}

// SessionReport is the structured JSON output of `fibcolab session` and `fibcolab stop`.
type SessionReport struct {
	Action          string           `json:"action"`
	Provider        string           `json:"provider,omitempty"`
	Session         string           `json:"session,omitempty"`
	Endpoint        string           `json:"endpoint,omitempty"`
	GPUTier         string           `json:"gpu_tier,omitempty"`
	URL             string           `json:"url,omitempty"`
	HourlyRateUSD   float64          `json:"hourly_rate_usd,omitempty"`
	EstimatedMaxUSD float64          `json:"estimated_max_usd,omitempty"`
	IOBackendMode   string           `json:"io_backend_mode,omitempty"`
	RemoteArch      string           `json:"remote_arch,omitempty"`
	TeardownNotice  string           `json:"teardown_notice,omitempty"`
	Sessions        []SessionSummary `json:"sessions,omitempty"`
	StoppedSessions []string         `json:"stopped_sessions,omitempty"`
	FailedSessions  []string         `json:"failed_sessions,omitempty"`
	OK              bool             `json:"ok"`
	ErrorCode       string           `json:"error_code,omitempty"`
	Reason          string           `json:"reason,omitempty"`
}

// CampaignStepSummary mirrors one step entry from `fibtitan campaign --json`
// (`fibtitan-campaign-v1`) with unconditional string-encoded uint64 counters.
type CampaignStepSummary struct {
	N               uint64  `json:"n,string"`
	Regime          string  `json:"regime"`
	Compact         string  `json:"compact,omitempty"`
	Bitlen          uint64  `json:"bitlen,string,omitempty"`
	IOBackendMode   string  `json:"io_backend_mode,omitempty"`
	Status          string  `json:"status"`
	ElapsedMS       uint64  `json:"elapsed_ms,string"`
	PeakRAMBytes    uint64  `json:"peak_ram_bytes,string"`
	PeakDiskBytes   uint64  `json:"peak_disk_bytes,string"`
	TotalReadBytes  uint64  `json:"total_read_bytes,string,omitempty"`
	TotalWriteBytes uint64  `json:"total_write_bytes,string"`
	EstimatedTBWGiB float64 `json:"estimated_tbw_gib,omitempty"`
	SustainedIOGBs  float64 `json:"sustained_io_gbs"`
	ResidualBytes   uint64  `json:"residual_bytes,string"`
	CertSHA256      string  `json:"cert_sha256,omitempty"`
	CertPath        string  `json:"cert_path,omitempty"`
	Verified        bool    `json:"verified"`
	Ed25519Verified bool    `json:"ed25519_verified,omitempty"`
	Feasible        bool    `json:"feasible"`
	Reason          string  `json:"reason,omitempty"`
}

// CampaignReport is the structured JSON output of `fibcolab campaign --json`.
type CampaignReport struct {
	SchemaVersion   string                `json:"schema_version,omitempty"`
	Sequence        string                `json:"sequence,omitempty"`
	Provider        string                `json:"provider"`
	Profile         string                `json:"profile"`
	DryRun          bool                  `json:"dry_run"`
	Session         string                `json:"session,omitempty"`
	Endpoint        string                `json:"endpoint,omitempty"`
	Transport       string                `json:"transport,omitempty"`
	HourlyRateUSD   float64               `json:"hourly_rate_usd,omitempty"`
	EstimatedMaxUSD float64               `json:"estimated_max_usd,omitempty"`
	EstimatedMaxCU  float64               `json:"estimated_max_cu,omitempty"`
	IOBackendMode   string                `json:"io_backend_mode,omitempty"`
	RemoteArch      string                `json:"remote_arch,omitempty"`
	ProjectedTBWGiB float64               `json:"projected_tbw_gib,omitempty"`
	MeasuredTBWGiB  float64               `json:"measured_tbw_gib,omitempty"`
	OverallStatus   string                `json:"overall_status,omitempty"`
	Steps           []CampaignStepSummary `json:"steps,omitempty"`
	CampaignPayload json.RawMessage       `json:"campaign_payload,omitempty"`
	CertPaths       []string              `json:"cert_paths,omitempty"`
	ReportPath      string                `json:"report_path,omitempty"`
	ElapsedMS       uint64                `json:"elapsed_ms,string"`
	RemotePurged    bool                  `json:"remote_purged"`
	SessionStopped  bool                  `json:"session_stopped"`
	TeardownNotice  string                `json:"teardown_notice,omitempty"`
	OK              bool                  `json:"ok"`
	ErrorCode       string                `json:"error_code,omitempty"`
	Reason          string                `json:"reason,omitempty"`
}

// CompareEngineSummaries performs a deterministic cryptographic comparison
// between CPU (fibcalc) and GPU (fibtitan) summaries across fib, lucas, and pair modes.
func CompareEngineSummaries(cpu, gpu *EngineRunSummary, remoteFIBCVerified bool) CrossVerifyComparison {
	cmp := CrossVerifyComparison{
		RemoteFIBCVerified: remoteFIBCVerified,
	}
	if cpu == nil || gpu == nil {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "summary", Left: fmt.Sprintf("%v", cpu != nil), Right: fmt.Sprintf("%v", gpu != nil)})
		return cmp
	}

	cpuSeq := normalizeSummarySequence(cpu.Sequence)
	gpuSeq := normalizeSummarySequence(gpu.Sequence)
	if cpuSeq != gpuSeq {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "sequence", Left: cpuSeq, Right: gpuSeq})
		return cmp
	}

	if cpu.MerkleChunkBytes != gpu.MerkleChunkBytes {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{
			Field: "merkle_chunk_bytes",
			Left:  fmt.Sprintf("%d", cpu.MerkleChunkBytes),
			Right: fmt.Sprintf("%d", gpu.MerkleChunkBytes),
		})
	}
	if cpuSeq != "lucas" {
		compareFibFields(&cmp, cpu, gpu)
	}
	if cpuSeq == "lucas" || cpuSeq == "pair" {
		compareLucasFields(&cmp, cpu, gpu)
	}
	cmp.Match = len(cmp.Diffs) == 0
	return cmp
}

func normalizeSummarySequence(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "fib":
		return "fib"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func compareFibFields(cmp *CrossVerifyComparison, cpu, gpu *EngineRunSummary) {
	if cpu.Bitlen != gpu.Bitlen {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "bitlen", Left: fmt.Sprintf("%d", cpu.Bitlen), Right: fmt.Sprintf("%d", gpu.Bitlen)})
	}
	if cpu.Limbs != gpu.Limbs {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "limbs", Left: fmt.Sprintf("%d", cpu.Limbs), Right: fmt.Sprintf("%d", gpu.Limbs)})
	}

	cmp.SciMatch = cpu.Sci != "" && cpu.Sci == gpu.Sci && cpu.SciPrecision == gpu.SciPrecision
	if !cmp.SciMatch {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "sci", Left: cpu.Sci, Right: gpu.Sci})
	}

	cmp.FIBCSHA256Match = cpu.FIBCSHA256 != "" && equalConstantTime(cpu.FIBCSHA256, gpu.FIBCSHA256)
	if !cmp.FIBCSHA256Match {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "fibc_sha256", Left: cpu.FIBCSHA256, Right: gpu.FIBCSHA256})
	}

	cmp.BoundarySHA256Match = equalConstantTime(cpu.BoundarySHA256, gpu.BoundarySHA256)
	if !cmp.BoundarySHA256Match {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "boundary_sha256", Left: cpu.BoundarySHA256, Right: gpu.BoundarySHA256})
	}

	cmp.MerkleRootMatch = equalConstantTime(cpu.MerkleRootSHA256, gpu.MerkleRootSHA256)
	if !cmp.MerkleRootMatch {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "merkle_root_sha256", Left: cpu.MerkleRootSHA256, Right: gpu.MerkleRootSHA256})
	}
}

func compareLucasFields(cmp *CrossVerifyComparison, cpu, gpu *EngineRunSummary) {
	if cpu.LucasBitlen != gpu.LucasBitlen {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "lucas_bitlen", Left: fmt.Sprintf("%d", cpu.LucasBitlen), Right: fmt.Sprintf("%d", gpu.LucasBitlen)})
	}
	if cpu.LucasLimbs != gpu.LucasLimbs {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "lucas_limbs", Left: fmt.Sprintf("%d", cpu.LucasLimbs), Right: fmt.Sprintf("%d", gpu.LucasLimbs)})
	}

	cmp.LucasSciMatch = cpu.LucasSci != "" && cpu.LucasSci == gpu.LucasSci && cpu.SciPrecision == gpu.SciPrecision
	if !cmp.LucasSciMatch {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "lucas_sci", Left: cpu.LucasSci, Right: gpu.LucasSci})
	}

	cmp.LUCCSHA256Match = cpu.LUCCSHA256 != "" && equalConstantTime(cpu.LUCCSHA256, gpu.LUCCSHA256)
	if !cmp.LUCCSHA256Match {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "lucc_sha256", Left: cpu.LUCCSHA256, Right: gpu.LUCCSHA256})
	}

	cmp.LucasBoundarySHA256Match = cpu.LucasBoundarySHA256 != "" && equalConstantTime(cpu.LucasBoundarySHA256, gpu.LucasBoundarySHA256)
	if !cmp.LucasBoundarySHA256Match {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "lucas_boundary_sha256", Left: cpu.LucasBoundarySHA256, Right: gpu.LucasBoundarySHA256})
	}

	cmp.LucasMerkleRootMatch = equalConstantTime(cpu.LucasMerkleRootSHA256, gpu.LucasMerkleRootSHA256)
	if !cmp.LucasMerkleRootMatch {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{Field: "lucas_merkle_root_sha256", Left: cpu.LucasMerkleRootSHA256, Right: gpu.LucasMerkleRootSHA256})
	}

	cpuIDOK := cpu.LucasIdentityOK != nil && *cpu.LucasIdentityOK
	gpuIDOK := gpu.LucasIdentityOK != nil && *gpu.LucasIdentityOK
	cmp.LucasIdentityMatch = cpuIDOK && gpuIDOK
	if !cmp.LucasIdentityMatch {
		cmp.Diffs = append(cmp.Diffs, FieldDiff{
			Field: "lucas_identity_ok",
			Left:  fmt.Sprintf("%t", cpuIDOK),
			Right: fmt.Sprintf("%t", gpuIDOK),
		})
	}
}

func equalConstantTime(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(a)), []byte(strings.ToLower(b))) == 1
}

// MarshalCanonicalJSON encodes v as deterministic indented UTF-8 JSON with trailing LF.
func MarshalCanonicalJSON(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// WriteJSONAtomic serializes v as canonical JSON and persists it atomically via temp + rename.
func WriteJSONAtomic(path string, v any) error {
	data, err := MarshalCanonicalJSON(v)
	if err != nil {
		return err
	}
	return WriteBytesAtomic(path, data, 0o600)
}

// WriteBytesAtomic writes data to a temporary sibling file, fsyncs it, and atomically renames it to path.
func WriteBytesAtomic(path string, data []byte, perm os.FileMode) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("report: empty output path")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absPath)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return mkErr
	}
	tmp, err := os.CreateTemp(dir, ".fibcolab-*.tmp")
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
	if perm != 0 {
		_ = tmp.Chmod(perm)
	}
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

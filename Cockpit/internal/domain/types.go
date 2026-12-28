package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// Uint64Slice marshals and unmarshals a slice of uint64 values as JSON decimal
// strings so JavaScript clients never lose precision above 2^53 - 1.
type Uint64Slice []uint64

// MarshalJSON encodes s as a JSON array of decimal strings (never null).
func (s Uint64Slice) MarshalJSON() ([]byte, error) {
	if len(s) == 0 {
		return []byte("[]"), nil
	}
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, v := range s {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.WriteByte('"')
		buf.WriteString(strconv.FormatUint(v, 10))
		buf.WriteByte('"')
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// UnmarshalJSON decodes a JSON array of decimal strings into Uint64Slice.
func (s *Uint64Slice) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*s = nil
		return nil
	}
	var raw []string
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return fmt.Errorf("Uint64Slice requires string array: %w", err)
	}
	out := make(Uint64Slice, len(raw))
	for i, elem := range raw {
		v, err := strconv.ParseUint(elem, 10, 64)
		if err != nil {
			return fmt.Errorf("Uint64Slice[%d] invalid uint64 %q: %w", i, elem, err)
		}
		out[i] = v
	}
	*s = out
	return nil
}

// APIErrorDTO is the standard JSON error payload for non-2xx responses.
type APIErrorDTO struct {
	Error     string `json:"error"`
	ErrorCode string `json:"error_code"`
}

// HealthDTO is returned by GET /api/v1/health.
type HealthDTO struct {
	OK         bool   `json:"ok"`
	Version    string `json:"version"`
	UptimeMS   uint64 `json:"uptime_ms,string"`
	EmbeddedUI bool   `json:"embedded_ui"`
}

// BinaryInfoDTO describes one engine binary discovered on Windows or WSL2.
type BinaryInfoDTO struct {
	ID        string `json:"id"`
	Platform  string `json:"platform"`
	Path      string `json:"path"`
	Exists    bool   `json:"exists"`
	SizeBytes uint64 `json:"size_bytes,string"`
	ModTime   string `json:"mod_time,omitempty"`
}

// EngineDiscoveryDTO describes one monorepo engine module (CPU, GPU, or Colab).
type EngineDiscoveryDTO struct {
	Name     string          `json:"name"`
	Present  bool            `json:"present"`
	Binaries []BinaryInfoDTO `json:"binaries"`
}

// EnginesDiscoveryDTO groups discovery results for the three engines.
type EnginesDiscoveryDTO struct {
	CPU   EngineDiscoveryDTO `json:"cpu"`
	GPU   EngineDiscoveryDTO `json:"gpu"`
	Colab EngineDiscoveryDTO `json:"colab"`
}

// DiscoveryDTO is returned by GET /api/v1/discovery.
type DiscoveryDTO struct {
	RepoRoot     string              `json:"repo_root"`
	WSLAvailable bool                `json:"wsl_available"`
	GoAvailable  bool                `json:"go_available"`
	WSLGoPath    string              `json:"wsl_go_path"`
	Engines      EnginesDiscoveryDTO `json:"engines"`
}

// DoctorSnapshotDTO captures a local Windows or WSL2 hardware/disk probe.
type DoctorSnapshotDTO struct {
	OK                bool    `json:"ok"`
	OS                string  `json:"os"`
	CPUModel          string  `json:"cpu_model"`
	CPUCores          int     `json:"cpu_cores"`
	RAMTotalBytes     uint64  `json:"ram_total_bytes,string"`
	RAMFreeBytes      uint64  `json:"ram_free_bytes,string"`
	GPUName           string  `json:"gpu_name"`
	GPUVRAMBytes      uint64  `json:"gpu_vram_bytes,string"`
	GPUVRAMFreeBytes  uint64  `json:"gpu_vram_free_bytes,string"`
	SpillDir          string  `json:"spill_dir"`
	SpillFS           string  `json:"spill_fs"`
	DiskFreeBytes     uint64  `json:"disk_free_bytes,string"`
	DiskProfile       string  `json:"disk_profile"`
	WSL2HostFreeBytes *uint64 `json:"wsl2_host_free_bytes,string,omitempty"`
	WorkersReady      bool    `json:"workers_ready"`
	RawError          string  `json:"raw_error,omitempty"`
}

// ColabSessionDTO represents one active or orphaned Colab session.
type ColabSessionDTO struct {
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	Hardware string `json:"hardware"`
	Shape    string `json:"shape"`
	Variant  string `json:"variant"`
	Status   string `json:"status"`
	Orphan   bool   `json:"orphan"`
}

// ColabStatusDTO is returned by GET /api/v1/colab/status and embedded in DoctorDTO.
type ColabStatusDTO struct {
	OK                bool              `json:"ok"`
	ColabBin          string            `json:"colab_bin"`
	ColabVersion      string            `json:"colab_version"`
	AuthMode          string            `json:"auth_mode"`
	Email             string            `json:"email"`
	ScopesValid       bool              `json:"scopes_valid"`
	MissingScopes     []string          `json:"missing_scopes"`
	UsageBalanceCU    float64           `json:"usage_balance_cu"`
	UsageRateCUHour   float64           `json:"usage_rate_cu_hour"`
	ActiveAssignments int               `json:"active_assignments"`
	Sessions          []ColabSessionDTO `json:"sessions"`
	Orphans           []ColabSessionDTO `json:"orphans"`
	Error             string            `json:"error,omitempty"`
}

// DoctorDTO is returned by GET /api/v1/doctor.
type DoctorDTO struct {
	CheckedAt    string             `json:"checked_at"`
	LocalWindows *DoctorSnapshotDTO `json:"local_windows,omitempty"`
	LocalWSL     *DoctorSnapshotDTO `json:"local_wsl,omitempty"`
	Colab        *ColabStatusDTO    `json:"colab,omitempty"`
	Warnings     []string           `json:"warnings"`
}

// PlanRequestDTO is the request payload for POST /api/v1/plan.
type PlanRequestDTO struct {
	N          string   `json:"n"`
	Sequence   string   `json:"sequence,omitempty"`
	Targets    []string `json:"targets,omitempty"`
	GPUProfile string   `json:"gpu_profile,omitempty"`
	ColabMode  string   `json:"colab_mode,omitempty"`
	CPUAlgo    string   `json:"cpu_algo,omitempty"`
	Compact    string   `json:"compact,omitempty"`
}

// CPUPlanDTO summarizes pre-flight planning for CPU/ fibcalc.
type CPUPlanDTO struct {
	OK                bool     `json:"ok"`
	Algo              string   `json:"algo"`
	EstimatedRAMBytes uint64   `json:"estimated_ram_bytes,string"`
	Feasible          bool     `json:"feasible"`
	Reason            string   `json:"reason,omitempty"`
	Warnings          []string `json:"warnings"`
}

// GPUPlanDTO summarizes pre-flight planning for GPU/ fibtitan.
type GPUPlanDTO struct {
	OK            bool     `json:"ok"`
	Engine        string   `json:"engine"`
	Regime        string   `json:"regime"`
	LeafLimbs     uint64   `json:"leaf_limbs,string"`
	PeakRAMBytes  uint64   `json:"peak_ram_bytes,string"`
	PeakDiskBytes uint64   `json:"peak_disk_bytes,string"`
	ToomChain     []int    `json:"toom_chain"`
	Feasible      bool     `json:"feasible"`
	Reason        string   `json:"reason,omitempty"`
	Warnings      []string `json:"warnings"`
}

// ColabPlanDTO summarizes 0-CU pre-flight planning for Colab/ fibcolab.
type ColabPlanDTO struct {
	OK                bool     `json:"ok"`
	GPUProfile        string   `json:"gpu_profile"`
	Mode              string   `json:"mode"`
	Regime            string   `json:"regime"`
	Feasible          bool     `json:"feasible"`
	EstimatedMaxCU    float64  `json:"estimated_max_cu"`
	DerivedTimeoutSec uint64   `json:"derived_timeout_sec,string"`
	BurnRateCUHour    float64  `json:"burn_rate_cu_hour"`
	RequiresBurnRate  bool     `json:"requires_burn_rate"`
	Reason            string   `json:"reason,omitempty"`
	Warnings          []string `json:"warnings"`
}

// PlanResponseDTO is returned by POST /api/v1/plan (always HTTP 200 on valid input).
type PlanResponseDTO struct {
	N                   uint64        `json:"n,string"`
	Bitlen              uint64        `json:"bitlen,string"`
	Limbs               uint64        `json:"limbs,string"`
	FIBCBytes           uint64        `json:"fibc_bytes,string"`
	DecimalDigitsApprox uint64        `json:"decimal_digits_approx,string"`
	CPU                 *CPUPlanDTO   `json:"cpu,omitempty"`
	GPU                 *GPUPlanDTO   `json:"gpu,omitempty"`
	Colab               *ColabPlanDTO `json:"colab,omitempty"`
	Warnings            []string      `json:"warnings"`
}

// TargetSpecDTO configures one execution target inside POST /api/v1/jobs.
type TargetSpecDTO struct {
	TargetID           string   `json:"target_id"`
	CPUAlgo            string   `json:"cpu_algo,omitempty"`
	MemoryLimit        string   `json:"memory_limit,omitempty"`
	GCControl          string   `json:"gc_control,omitempty"`
	Threshold          int      `json:"threshold,omitempty"`
	FFTThreshold       int      `json:"fft_threshold,omitempty"`
	StrassenThreshold  int      `json:"strassen_threshold,omitempty"`
	Calibrate          bool     `json:"calibrate,omitempty"`
	AutoCalibrate      bool     `json:"auto_calibrate,omitempty"`
	CalibrationProfile string   `json:"calibration_profile,omitempty"`
	GPUEngine          string   `json:"gpu_engine,omitempty"`
	Compact            string   `json:"compact,omitempty"`
	LeafLimbs          string   `json:"leaf_limbs,omitempty"`
	PunchHole          *bool    `json:"punch_hole,omitempty"`
	CheckpointPolicy   string   `json:"checkpoint_policy,omitempty"`
	KeepCheckpoints    bool     `json:"keep_checkpoints,omitempty"`
	Resume             string   `json:"resume,omitempty"`
	ResumeCheckpointID string   `json:"resume_checkpoint_id,omitempty"`
	Threads            int      `json:"threads,omitempty"`
	Provider           string   `json:"provider,omitempty"`
	GPUTier            string   `json:"gpu_tier,omitempty"`
	ConfirmSpendCU     bool     `json:"confirm_spend_cu,omitempty"`
	ConfirmSpend       bool     `json:"confirm_spend,omitempty"`
	MaxCU              *float64 `json:"max_cu,omitempty"`
	BurnRate           *float64 `json:"burn_rate,omitempty"`
	SSHHost            string   `json:"ssh_host,omitempty"`
	SSHPort            int      `json:"ssh_port,omitempty"`
	SSHUser            string   `json:"ssh_user,omitempty"`
	SSHKey             string   `json:"ssh_key,omitempty"`
	SSHKnownHosts      string   `json:"ssh_known_hosts,omitempty"`
	RemoteWorkDir      string   `json:"remote_work_dir,omitempty"`
	HourlyRateUSD      *float64 `json:"hourly_rate_usd,omitempty"`
	MaxUSD             *float64 `json:"max_usd,omitempty"`
	FallbackTier       bool     `json:"fallback_tier,omitempty"`
	FallbackCPU        bool     `json:"fallback_cpu,omitempty"`
	HighMem            bool     `json:"high_mem,omitempty"`
	AllowUnmeasured    bool     `json:"allow_unmeasured,omitempty"`
	RemoteFIBCVerify   bool     `json:"remote_fibc_verify,omitempty"`
	ColabCheckpoint    bool     `json:"colab_checkpoint,omitempty"`
	Session            string   `json:"session,omitempty"`
	KeepSession        bool     `json:"keep_session,omitempty"`
	ExportNotebook     bool     `json:"export_notebook,omitempty"`
	LeaseFile          string   `json:"lease_file,omitempty"`
}

// CreateJobRequestDTO is the request payload for POST /api/v1/jobs.
type CreateJobRequestDTO struct {
	N               string          `json:"n,omitempty"`
	List            string          `json:"list,omitempty"`
	Range           string          `json:"range,omitempty"`
	Sequence        string          `json:"sequence,omitempty"`
	Targets         []TargetSpecDTO `json:"targets"`
	MerkleChunk     string          `json:"merkle_chunk,omitempty"`
	Precision       int             `json:"precision,omitempty"`
	ChallengePrimes int             `json:"challenge_primes,omitempty"`
	ExportFIBC      bool            `json:"export_fibc,omitempty"`
	TimeoutSec      int             `json:"timeout_sec,omitempty"`
}

// TargetResultDTO records execution outcome and metrics for one target of a job.
type TargetResultDTO struct {
	TargetID              string   `json:"target_id"`
	Engine                string   `json:"engine"`
	Regime                string   `json:"regime,omitempty"`
	Sequence              string   `json:"sequence,omitempty"`
	Status                string   `json:"status"`
	ErrorCode             string   `json:"error_code"`
	ErrorMessage          string   `json:"error_message,omitempty"`
	Bitlen                *uint64  `json:"bitlen,string,omitempty"`
	Limbs                 *uint64  `json:"limbs,string,omitempty"`
	Sci                   string   `json:"sci,omitempty"`
	SciPrecision          int      `json:"sci_precision,omitempty"`
	FIBCSHA256            string   `json:"fibc_sha256,omitempty"`
	BoundarySHA256        string   `json:"boundary_sha256,omitempty"`
	MerkleRootSHA256      string   `json:"merkle_root_sha256,omitempty"`
	LucasBitlen           *uint64  `json:"lucas_bitlen,string,omitempty"`
	LucasLimbs            *uint64  `json:"lucas_limbs,string,omitempty"`
	LucasSci              string   `json:"lucas_sci,omitempty"`
	LUCCSHA256            string   `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string   `json:"lucas_boundary_sha256,omitempty"`
	LucasMerkleRootSHA256 string   `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool    `json:"lucas_identity_ok,omitempty"`
	PeakRAMBytes          *uint64  `json:"peak_ram_bytes,string,omitempty"`
	PeakDiskBytes         *uint64  `json:"peak_disk_bytes,string,omitempty"`
	ElapsedMS             uint64   `json:"elapsed_ms,string"`
	LocalCUCost           uint64   `json:"local_cu_cost,string"`
	DiskReleased          bool     `json:"disk_released"`
	ProofStatus           string   `json:"proof_status,omitempty"`
	Ed25519Verified       *bool    `json:"ed25519_verified,omitempty"`
	CertArtifactID        string   `json:"cert_artifact_id,omitempty"`
	CertArtifactIDs       []string `json:"cert_artifact_ids,omitempty"`
	FIBCArtifactID        string   `json:"fibc_artifact_id,omitempty"`
	Logs                  []string `json:"logs"`
}

// JobDTO is the canonical job representation across REST, SSE, and history.
type JobDTO struct {
	JobID       string            `json:"job_id"`
	JobKind     string            `json:"job_kind"`
	Sequence    string            `json:"sequence,omitempty"`
	N           uint64            `json:"n,string"`
	List        string            `json:"list,omitempty"`
	Range       string            `json:"range,omitempty"`
	Status      string            `json:"status"`
	CreatedAt   string            `json:"created_at"`
	StartedAt   string            `json:"started_at,omitempty"`
	FinishedAt  string            `json:"finished_at,omitempty"`
	ElapsedMS   uint64            `json:"elapsed_ms,string"`
	ExportFIBC  bool              `json:"export_fibc"`
	MerkleChunk string            `json:"merkle_chunk"`
	Targets     []TargetResultDTO `json:"targets"`
	Error       string            `json:"error,omitempty"`
}

// JobListDTO is returned by GET /api/v1/jobs.
type JobListDTO struct {
	Jobs []JobDTO `json:"jobs"`
}

// ColabSessionUpRequestDTO is the request payload for POST /api/v1/colab/sessions/up.
type ColabSessionUpRequestDTO struct {
	GPUTier         string   `json:"gpu_tier"`
	TTLSec          int      `json:"ttl_sec"`
	MaxCU           float64  `json:"max_cu"`
	BurnRate        *float64 `json:"burn_rate,omitempty"`
	HighMem         bool     `json:"high_mem,omitempty"`
	AllowUnmeasured bool     `json:"allow_unmeasured,omitempty"`
	LeaseFile       string   `json:"lease_file,omitempty"`
	Session         string   `json:"session,omitempty"`
	ConfirmSpendCU  bool     `json:"confirm_spend_cu"`
}

// ColabSessionUpResponseDTO is returned by POST /api/v1/colab/sessions/up.
type ColabSessionUpResponseDTO struct {
	OK       bool   `json:"ok"`
	Session  string `json:"session"`
	Endpoint string `json:"endpoint,omitempty"`
	GPUTier  string `json:"gpu_tier"`
	TTLSec   int    `json:"ttl_sec"`
	URL      string `json:"url,omitempty"`
	Error    string `json:"error,omitempty"`
}

// ColabSessionURLRequestDTO is the request payload for POST /api/v1/colab/sessions/url.
type ColabSessionURLRequestDTO struct {
	Session string `json:"session"`
}

// ColabSessionURLResponseDTO is returned by POST /api/v1/colab/sessions/url.
type ColabSessionURLResponseDTO struct {
	OK      bool   `json:"ok"`
	Session string `json:"session"`
	URL     string `json:"url"`
	Error   string `json:"error,omitempty"`
}

// ColabStopRequestDTO is the request payload for POST /api/v1/colab/stop.
type ColabStopRequestDTO struct {
	Scope   string `json:"scope"`
	Session string `json:"session,omitempty"`
}

// ColabStopResponseDTO is returned by POST /api/v1/colab/stop.
type ColabStopResponseDTO struct {
	OK                bool              `json:"ok"`
	Scope             string            `json:"scope"`
	Stopped           []string          `json:"stopped"`
	RemainingSessions []ColabSessionDTO `json:"remaining_sessions"`
	Error             string            `json:"error,omitempty"`
}

// VerifyRequestDTO is the request payload for POST /api/v1/verify.
type VerifyRequestDTO struct {
	Scope             string  `json:"scope"`
	ID                string  `json:"id"`
	Verifier          string  `json:"verifier"`
	ChallengePrimes   int     `json:"challenge_primes,omitempty"`
	MerkleChunk       string  `json:"merkle_chunk,omitempty"`
	MerkleRoot        string  `json:"merkle_root,omitempty"`
	VerifyMerkleChunk *uint64 `json:"verify_merkle_chunk,string,omitempty"`
	RequireEd25519    bool    `json:"require_ed25519,omitempty"`
}

// TitanCertDTO is the Cockpit API representation of a TitanCert v1/v1.1/v1.2 JSON
// with all uint64 and []uint64 fields encoded as decimal strings.
type TitanCertDTO struct {
	CertVersion           string      `json:"cert_version"`
	ProtocolVersion       int         `json:"protocol_version"`
	Engine                string      `json:"engine"`
	Regime                string      `json:"regime"`
	Sequence              string      `json:"sequence,omitempty"`
	N                     uint64      `json:"n,string"`
	Bitlen                uint64      `json:"bitlen,string"`
	Limbs                 uint64      `json:"limbs,string"`
	FIBCSHA256            string      `json:"fibc_sha256"`
	BoundarySHA256        string      `json:"boundary_sha256"`
	LowLimbs              Uint64Slice `json:"low_limbs"`
	TopLimbs              Uint64Slice `json:"top_limbs"`
	Sci                   string      `json:"sci"`
	SciPrecision          int         `json:"sci_precision"`
	ParentCassiniOK       bool        `json:"parent_cassini_ok"`
	StepModOK             bool        `json:"step_mod_ok"`
	ChallengePrimes       Uint64Slice `json:"challenge_primes"`
	Residues              Uint64Slice `json:"residues"`
	PeakDiskBytes         *uint64     `json:"peak_disk_bytes,string,omitempty"`
	RAMPeakBytes          *uint64     `json:"ram_peak_bytes,string,omitempty"`
	ElapsedMS             *uint64     `json:"elapsed_ms,string,omitempty"`
	LocalCUCost           *uint64     `json:"local_cu_cost,string,omitempty"`
	MerkleChunkBytes      uint64      `json:"merkle_chunk_bytes,string,omitempty"`
	MerkleRootSHA256      string      `json:"merkle_root_sha256,omitempty"`
	LucasBitlen           *uint64     `json:"lucas_bitlen,string,omitempty"`
	LucasLimbs            *uint64     `json:"lucas_limbs,string,omitempty"`
	LUCCSHA256            string      `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string      `json:"lucas_boundary_sha256,omitempty"`
	LucasLowLimbs         Uint64Slice `json:"lucas_low_limbs,omitempty"`
	LucasTopLimbs         Uint64Slice `json:"lucas_top_limbs,omitempty"`
	LucasSci              string      `json:"lucas_sci,omitempty"`
	LucasResidues         Uint64Slice `json:"lucas_residues,omitempty"`
	LucasMerkleRootSHA256 string      `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool       `json:"lucas_identity_ok,omitempty"`
	CertSHA256            string      `json:"cert_sha256"`
	Ed25519Pubkey         string      `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig            string      `json:"ed25519_sig,omitempty"`
}

// NativeTitanCertificate matches raw .cert.json files produced by fibcalc and fibtitan.
type NativeTitanCertificate struct {
	CertVersion           string   `json:"cert_version"`
	ProtocolVersion       int      `json:"protocol_version"`
	Engine                string   `json:"engine"`
	Regime                string   `json:"regime"`
	Sequence              string   `json:"sequence,omitempty"`
	N                     uint64   `json:"n"`
	Bitlen                uint64   `json:"bitlen"`
	Limbs                 uint64   `json:"limbs"`
	FIBCSHA256            string   `json:"fibc_sha256"`
	BoundarySHA256        string   `json:"boundary_sha256"`
	LowLimbs              []uint64 `json:"low_limbs"`
	TopLimbs              []uint64 `json:"top_limbs"`
	Sci                   string   `json:"sci"`
	SciPrecision          int      `json:"sci_precision"`
	ParentCassiniOK       bool     `json:"parent_cassini_ok"`
	StepModOK             bool     `json:"step_mod_ok"`
	ChallengePrimes       []uint64 `json:"challenge_primes"`
	Residues              []uint64 `json:"residues"`
	PeakDiskBytes         *uint64  `json:"peak_disk_bytes,omitempty"`
	RAMPeakBytes          *uint64  `json:"ram_peak_bytes,omitempty"`
	ElapsedMS             *uint64  `json:"elapsed_ms,omitempty"`
	LocalCUCost           *uint64  `json:"local_cu_cost,omitempty"`
	MerkleChunkBytes      uint64   `json:"merkle_chunk_bytes,omitempty"`
	MerkleRootSHA256      string   `json:"merkle_root_sha256,omitempty"`
	LucasBitlen           *uint64  `json:"lucas_bitlen,omitempty"`
	LucasLimbs            *uint64  `json:"lucas_limbs,omitempty"`
	LUCCSHA256            string   `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string   `json:"lucas_boundary_sha256,omitempty"`
	LucasLowLimbs         []uint64 `json:"lucas_low_limbs,omitempty"`
	LucasTopLimbs         []uint64 `json:"lucas_top_limbs,omitempty"`
	LucasSci              string   `json:"lucas_sci,omitempty"`
	LucasResidues         []uint64 `json:"lucas_residues,omitempty"`
	LucasMerkleRootSHA256 string   `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool    `json:"lucas_identity_ok,omitempty"`
	CertSHA256            string   `json:"cert_sha256"`
	Ed25519Pubkey         string   `json:"ed25519_pubkey,omitempty"`
	Ed25519Sig            string   `json:"ed25519_sig,omitempty"`
}

// ParseNativeTitanCertificate decodes raw fibcalc/fibtitan .cert.json bytes.
func ParseNativeTitanCertificate(data []byte) (*NativeTitanCertificate, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty TitanCert payload")
	}
	var cert NativeTitanCertificate
	if err := json.Unmarshal(trimmed, &cert); err != nil {
		return nil, fmt.Errorf("parse TitanCert JSON: %w", err)
	}
	return &cert, nil
}

// ToDTO converts a raw NativeTitanCertificate into a string-encoded TitanCertDTO.
func (c *NativeTitanCertificate) ToDTO() *TitanCertDTO {
	if c == nil {
		return nil
	}
	return &TitanCertDTO{
		CertVersion:           c.CertVersion,
		ProtocolVersion:       c.ProtocolVersion,
		Engine:                c.Engine,
		Regime:                c.Regime,
		Sequence:              c.Sequence,
		N:                     c.N,
		Bitlen:                c.Bitlen,
		Limbs:                 c.Limbs,
		FIBCSHA256:            c.FIBCSHA256,
		BoundarySHA256:        c.BoundarySHA256,
		LowLimbs:              Uint64Slice(c.LowLimbs),
		TopLimbs:              Uint64Slice(c.TopLimbs),
		Sci:                   c.Sci,
		SciPrecision:          c.SciPrecision,
		ParentCassiniOK:       c.ParentCassiniOK,
		StepModOK:             c.StepModOK,
		ChallengePrimes:       Uint64Slice(c.ChallengePrimes),
		Residues:              Uint64Slice(c.Residues),
		PeakDiskBytes:         copyUint64Ptr(c.PeakDiskBytes),
		RAMPeakBytes:          copyUint64Ptr(c.RAMPeakBytes),
		ElapsedMS:             copyUint64Ptr(c.ElapsedMS),
		LocalCUCost:           copyUint64Ptr(c.LocalCUCost),
		MerkleChunkBytes:      c.MerkleChunkBytes,
		MerkleRootSHA256:      c.MerkleRootSHA256,
		LucasBitlen:           copyUint64Ptr(c.LucasBitlen),
		LucasLimbs:            copyUint64Ptr(c.LucasLimbs),
		LUCCSHA256:            c.LUCCSHA256,
		LucasBoundarySHA256:   c.LucasBoundarySHA256,
		LucasLowLimbs:         Uint64Slice(c.LucasLowLimbs),
		LucasTopLimbs:         Uint64Slice(c.LucasTopLimbs),
		LucasSci:              c.LucasSci,
		LucasResidues:         Uint64Slice(c.LucasResidues),
		LucasMerkleRootSHA256: c.LucasMerkleRootSHA256,
		LucasIdentityOK:       copyBoolPtr(c.LucasIdentityOK),
		CertSHA256:            c.CertSHA256,
		Ed25519Pubkey:         c.Ed25519Pubkey,
		Ed25519Sig:            c.Ed25519Sig,
	}
}

func copyUint64Ptr(p *uint64) *uint64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// MerkleSiblingDTO represents one sibling hash node along an RFC 6962 inclusion path.
type MerkleSiblingDTO struct {
	Hash string `json:"hash"`
	Side string `json:"side"`
}

// MerkleProofDTO carries an RFC 6962 Merkle chunk inclusion proof with string-encoded uint64 fields.
type MerkleProofDTO struct {
	ChunkIndex  uint64             `json:"chunk_index,string"`
	TotalChunks uint64             `json:"total_chunks,string"`
	ChunkBytes  uint64             `json:"chunk_bytes,string"`
	LeafSHA256  string             `json:"leaf_sha256"`
	RootSHA256  string             `json:"root_sha256"`
	Siblings    []MerkleSiblingDTO `json:"siblings"`
	Verified    bool               `json:"verified"`
}

// CheckpointItemDTO describes one confined fibtitan-ckpt-v1 checkpoint directory.
type CheckpointItemDTO struct {
	ID            string `json:"id"`
	N             uint64 `json:"n,string"`
	M             uint64 `json:"m,string"`
	Bitlen        uint64 `json:"bitlen,string"`
	SizeBytes     uint64 `json:"size_bytes,string"`
	CreatedAt     string `json:"created_at"`
	Location      string `json:"location"`
	SignedEd25519 bool   `json:"signed_ed25519"`
}

// CheckpointListDTO is returned by GET /api/v1/checkpoints.
type CheckpointListDTO struct {
	Checkpoints []CheckpointItemDTO `json:"checkpoints"`
}

// VerifyResponseDTO is returned by POST /api/v1/verify.
type VerifyResponseDTO struct {
	OK                    bool            `json:"ok"`
	Verifier              string          `json:"verifier"`
	Scope                 string          `json:"scope"`
	ID                    string          `json:"id"`
	Status                string          `json:"status"`
	Sequence              string          `json:"sequence,omitempty"`
	N                     *uint64         `json:"n,string,omitempty"`
	Bitlen                *uint64         `json:"bitlen,string,omitempty"`
	Limbs                 *uint64         `json:"limbs,string,omitempty"`
	Sci                   string          `json:"sci,omitempty"`
	FIBCSHA256            string          `json:"fibc_sha256,omitempty"`
	BoundarySHA256        string          `json:"boundary_sha256,omitempty"`
	MerkleRootSHA256      string          `json:"merkle_root_sha256,omitempty"`
	LucasBitlen           *uint64         `json:"lucas_bitlen,string,omitempty"`
	LucasLimbs            *uint64         `json:"lucas_limbs,string,omitempty"`
	LucasSci              string          `json:"lucas_sci,omitempty"`
	LUCCSHA256            string          `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256   string          `json:"lucas_boundary_sha256,omitempty"`
	LucasMerkleRootSHA256 string          `json:"lucas_merkle_root_sha256,omitempty"`
	LucasIdentityOK       *bool           `json:"lucas_identity_ok,omitempty"`
	MerkleVerified        *bool           `json:"merkle_verified,omitempty"`
	Ed25519Verified       *bool           `json:"ed25519_verified,omitempty"`
	ElapsedMS             uint64          `json:"elapsed_ms,string"`
	Details               *TitanCertDTO   `json:"details,omitempty"`
	MerkleProof           *MerkleProofDTO `json:"merkle_proof,omitempty"`
	ErrorCode             string          `json:"error_code"`
	Error                 string          `json:"error,omitempty"`
}

// CompareCertsRequestDTO is the request payload for POST /api/v1/compare-certs.
type CompareCertsRequestDTO struct {
	LeftScope  string `json:"left_scope"`
	LeftID     string `json:"left_id"`
	RightScope string `json:"right_scope"`
	RightID    string `json:"right_id"`
}

// CertDiffDTO captures a field discrepancy reported by fibcalc -compare-cert.
type CertDiffDTO struct {
	Field string `json:"field"`
	Left  string `json:"left"`
	Right string `json:"right"`
}

// CompareCertsResponseDTO is returned by POST /api/v1/compare-certs.
type CompareCertsResponseDTO struct {
	Match     bool          `json:"match"`
	Status    string        `json:"status"`
	Diffs     []CertDiffDTO `json:"diffs"`
	RawOutput string        `json:"raw_output"`
	ElapsedMS uint64        `json:"elapsed_ms,string"`
	ErrorCode string        `json:"error_code"`
	Error     string        `json:"error,omitempty"`
}

// ArtifactItemDTO describes one confined artifact in certs/, exports/, or contracts/.
type ArtifactItemDTO struct {
	Scope     string        `json:"scope"`
	ID        string        `json:"id"`
	SizeBytes uint64        `json:"size_bytes,string"`
	ModTime   string        `json:"mod_time"`
	Kind      string        `json:"kind"`
	Preview   *TitanCertDTO `json:"preview,omitempty"`
}

// ArtifactListDTO is returned by GET /api/v1/artifacts.
type ArtifactListDTO struct {
	Certs     []ArtifactItemDTO `json:"certs"`
	Exports   []ArtifactItemDTO `json:"exports"`
	Contracts []ArtifactItemDTO `json:"contracts"`
}

// DownloadTicketDTO is returned by POST /api/v1/artifacts/{scope}/{id}/ticket.
type DownloadTicketDTO struct {
	Ticket      string `json:"ticket"`
	ExpiresAt   string `json:"expires_at"`
	DownloadURL string `json:"download_url"`
}

// HistoryQuery filters compute jobs stored in history/jobs.jsonl.
type HistoryQuery struct {
	Engine string
	Status string
	MinN   *uint64
	MaxN   *uint64
	Limit  int
}

// HistoryDTO is returned by GET /api/v1/history?format=json.
type HistoryDTO struct {
	Jobs  []JobDTO `json:"jobs"`
	Total int      `json:"total"`
}

// SSESnapshotDTO is emitted as the initial "snapshot" SSE event.
type SSESnapshotDTO struct {
	Jobs  []JobDTO        `json:"jobs"`
	Colab *ColabStatusDTO `json:"colab,omitempty"`
}

// TargetProgressDTO is emitted as "target.progress" SSE events.
type TargetProgressDTO struct {
	JobID     string  `json:"job_id"`
	TargetID  string  `json:"target_id"`
	Phase     string  `json:"phase"`
	Step      uint64  `json:"step,string"`
	Total     uint64  `json:"total,string"`
	Percent   float64 `json:"percent"`
	ElapsedMS uint64  `json:"elapsed_ms,string"`
}

// TargetLogDTO is emitted as "target.log" SSE events.
type TargetLogDTO struct {
	JobID    string `json:"job_id"`
	TargetID string `json:"target_id"`
	Stream   string `json:"stream"`
	Line     string `json:"line"`
}

/**
 * Canonical JSON API contracts aligned 100% with Cockpit Go backend (internal/domain).
 * Every uint64 / []uint64 / duration / progress counter is encoded as a decimal string
 * (`json:",string"`) and MUST be parsed with BigInt(), never Number().
 */

export type Uint64String = string;

export type BuildTarget =
  | 'cpu-win'
  | 'cpu-wsl'
  | 'cpu-gmp'
  | 'gpu-win'
  | 'gpu-wsl'
  | 'gpu-cpu'
  | 'gpu-cuda'
  | 'colab-win'
  | 'colab-wsl';

export type TargetID =
  | 'cpu:fibcalc'
  | 'gpu:inproc'
  | 'gpu:cpu'
  | 'gpu:cuda'
  | 'colab:probe'
  | 'colab:gpu'
  | 'colab:cpu'
  | 'colab:cross-verify';

export type CPUAlgo = 'fast' | 'matrix' | 'fft' | 'all' | 'gmp';
export type SequenceMode = 'fib' | 'lucas' | 'pair';
export type CPUGCControl = 'auto' | 'aggressive' | 'disabled';
export type GPUEngine = 'auto' | 'inproc' | 'cpu' | 'cuda';
export type GPUCompactMode = 'auto' | 'off' | 'sb2' | 'sb3';
export type GPUCheckpointPolicy = 'auto' | 'half' | 'quarter' | 'all' | 'off';

export type ColabProfileID =
  | 'T4'
  | 'L4'
  | 'A100-40'
  | 'A100-80'
  | 'H100-80'
  | 'G4-96'
  | 'CPU';

export type ColabGPUTier = 'best' | 'A100' | 'L4' | 'T4' | 'G4' | 'H100' | 'none';
export type RemoteProvider = 'colab' | 'ssh';
export type CheckpointLocation = 'windows' | 'wsl2';

export type JobKind = 'compute' | 'build';
export type JobStatus = 'queued' | 'running' | 'completed' | 'failed' | 'canceled';

export type ErrorCode =
  | 'OK'
  | 'ERR_USAGE'
  | 'ERR_BINARY_MISSING'
  | 'ERR_TOOLCHAIN_MISSING'
  | 'ERR_PREFLIGHT_RAM'
  | 'ERR_PREFLIGHT_DISK'
  | 'ERR_VERIFY_FAILED'
  | 'ERR_TIMEOUT'
  | 'ERR_CANCELED'
  | 'ERR_AUTH_COLAB'
  | 'ERR_QUOTA_COLAB'
  | 'ERR_UNMEASURED_RANGE'
  | 'ERR_RUNTIME_IO'
  | 'ERR_FORBIDDEN'
  | 'ERR_NOT_FOUND'
  | 'ERR_QUEUE_FULL';

export type ProofStatus =
  | 'LOCAL_FIBC_VERIFIED_END_TO_END'
  | 'VERIFIED_END_TO_END'
  | 'REMOTE_DUAL_ENGINE_AGREEMENT'
  | 'CERT_CONSISTENT_NOT_E2E_PROOF'
  | 'REMOTE_CERT_CONSISTENT'
  | 'NONE';

export type ArtifactScope = 'certs' | 'exports' | 'contracts';
export type ArtifactKind = 'cert' | 'fibc' | 'lucc' | 'other';

export interface HealthDTO {
  ok: boolean;
  version: string;
  uptime_ms: Uint64String;
  embedded_ui: boolean;
}

export interface BinaryInfoDTO {
  id: string;
  platform: string;
  path: string;
  exists: boolean;
  size_bytes: Uint64String;
  mod_time: string;
}

export interface EngineDiscoveryDTO {
  name: string;
  present: boolean;
  binaries: BinaryInfoDTO[];
}

export interface DiscoveryDTO {
  repo_root: string;
  wsl_available: boolean;
  go_available: boolean;
  wsl_go_path: string;
  engines: {
    cpu: EngineDiscoveryDTO;
    gpu: EngineDiscoveryDTO;
    colab: EngineDiscoveryDTO;
  };
}

export interface DoctorSnapshotDTO {
  ok: boolean;
  os: string;
  cpu_model: string;
  cpu_cores: number;
  ram_total_bytes: Uint64String;
  ram_free_bytes: Uint64String;
  gpu_name: string;
  gpu_vram_bytes: Uint64String;
  gpu_vram_free_bytes: Uint64String;
  spill_dir: string;
  spill_fs: string;
  disk_free_bytes: Uint64String;
  disk_profile: string;
  wsl2_host_free_bytes?: Uint64String;
  workers_ready: boolean;
  raw_error?: string;
}

export interface ColabSessionDTO {
  name: string;
  endpoint: string;
  hardware: string;
  shape: string;
  variant: string;
  status: string;
  orphan: boolean;
}

export interface ColabStatusDTO {
  ok: boolean;
  colab_bin: string;
  colab_version: string;
  auth_mode: string;
  email: string;
  scopes_valid: boolean;
  missing_scopes: string[];
  usage_balance_cu: number;
  usage_rate_cu_hour: number;
  active_assignments: number;
  sessions: ColabSessionDTO[];
  orphans: ColabSessionDTO[];
  error?: string;
}

export interface DoctorDTO {
  checked_at: string;
  local_windows?: DoctorSnapshotDTO;
  local_wsl?: DoctorSnapshotDTO;
  colab?: ColabStatusDTO;
  warnings: string[];
}

export interface PlanRequest {
  n: string;
  sequence?: SequenceMode;
  targets?: TargetID[];
  gpu_profile?: ColabProfileID;
  colab_mode?: string;
  cpu_algo?: CPUAlgo;
  compact?: GPUCompactMode;
}

export interface CPUPlanDTO {
  ok: boolean;
  algo: string;
  estimated_ram_bytes: Uint64String;
  feasible: boolean;
  reason?: string;
  warnings: string[];
}

export interface GPUPlanDTO {
  ok: boolean;
  engine: string;
  regime: string;
  leaf_limbs: Uint64String;
  peak_ram_bytes: Uint64String;
  peak_disk_bytes: Uint64String;
  toom_chain: number[];
  feasible: boolean;
  reason?: string;
  warnings: string[];
}

export interface ColabPlanDTO {
  ok: boolean;
  gpu_profile: string;
  mode: string;
  regime: string;
  feasible: boolean;
  estimated_max_cu: number;
  derived_timeout_sec: Uint64String;
  burn_rate_cu_hour: number;
  requires_burn_rate: boolean;
  reason?: string;
  warnings: string[];
}

export interface PlanResponseDTO {
  n: Uint64String;
  bitlen: Uint64String;
  limbs: Uint64String;
  fibc_bytes: Uint64String;
  decimal_digits_approx: Uint64String;
  cpu?: CPUPlanDTO;
  gpu?: GPUPlanDTO;
  colab?: ColabPlanDTO;
  warnings: string[];
}

export interface JobTargetRequest {
  target_id: TargetID;
  cpu_algo?: CPUAlgo;
  memory_limit?: string;
  gc_control?: CPUGCControl;
  threshold?: number;
  fft_threshold?: number;
  strassen_threshold?: number;
  calibrate?: boolean;
  auto_calibrate?: boolean;
  calibration_profile?: string;
  gpu_engine?: GPUEngine;
  compact?: GPUCompactMode;
  leaf_limbs?: string;
  punch_hole?: boolean;
  checkpoint_policy?: GPUCheckpointPolicy;
  keep_checkpoints?: boolean;
  resume?: string;
  resume_checkpoint_id?: string;
  threads?: number;
  provider?: RemoteProvider;
  gpu_tier?: ColabGPUTier;
  confirm_spend_cu?: boolean;
  confirm_spend?: boolean;
  max_cu?: number;
  burn_rate?: number;
  ssh_host?: string;
  ssh_port?: number;
  ssh_user?: string;
  ssh_key?: string;
  ssh_known_hosts?: string;
  remote_work_dir?: string;
  hourly_rate_usd?: number;
  max_usd?: number;
  fallback_tier?: boolean;
  fallback_cpu?: boolean;
  high_mem?: boolean;
  allow_unmeasured?: boolean;
  remote_fibc_verify?: boolean;
  colab_checkpoint?: boolean;
  session?: string;
  keep_session?: boolean;
  export_notebook?: boolean;
  lease_file?: string;
}

export interface CreateJobRequest {
  n?: string;
  list?: string;
  range?: string;
  sequence?: SequenceMode;
  targets: JobTargetRequest[];
  merkle_chunk?: string;
  precision?: number;
  challenge_primes?: number;
  export_fibc?: boolean;
  timeout_sec?: number;
}

export interface TargetLogLineDTO {
  stream: 'stdout' | 'stderr';
  line: string;
}

export interface TargetResultDTO {
  target_id: string;
  engine: string;
  regime?: string;
  sequence?: SequenceMode;
  status: JobStatus;
  error_code: ErrorCode;
  error_message?: string;
  bitlen?: Uint64String;
  limbs?: Uint64String;
  sci?: string;
  sci_precision?: number;
  fibc_sha256?: string;
  boundary_sha256?: string;
  merkle_root_sha256?: string;
  lucas_bitlen?: Uint64String;
  lucas_limbs?: Uint64String;
  lucas_sci?: string;
  lucc_sha256?: string;
  lucas_boundary_sha256?: string;
  lucas_merkle_root_sha256?: string;
  lucas_identity_ok?: boolean;
  peak_ram_bytes?: Uint64String;
  peak_disk_bytes?: Uint64String;
  elapsed_ms: Uint64String;
  local_cu_cost: Uint64String;
  disk_released: boolean;
  proof_status?: ProofStatus;
  ed25519_verified?: boolean;
  cert_artifact_id?: string;
  cert_artifact_ids?: string[];
  fibc_artifact_id?: string;
  logs?: (TargetLogLineDTO | string)[];
}

export interface JobDTO {
  job_id: string;
  job_kind: JobKind;
  sequence?: SequenceMode;
  n: Uint64String;
  list?: string;
  range?: string;
  status: JobStatus;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  elapsed_ms: Uint64String;
  export_fibc: boolean;
  merkle_chunk: string;
  targets: TargetResultDTO[];
  error?: string;
}

export interface JobsListDTO {
  jobs: JobDTO[];
}

export interface ColabSessionUpRequest {
  gpu_tier: ColabGPUTier;
  ttl_sec: number;
  max_cu: number;
  burn_rate?: number;
  high_mem?: boolean;
  allow_unmeasured?: boolean;
  lease_file?: string;
  session?: string;
  confirm_spend_cu: boolean;
}

export interface ColabSessionUpResponse {
  ok: boolean;
  session: string;
  endpoint?: string;
  gpu_tier: string;
  ttl_sec: number;
  url?: string;
  error?: string;
}

export interface ColabSessionUrlRequest {
  session: string;
}

export interface ColabSessionUrlResponse {
  ok: boolean;
  session: string;
  url: string;
  error?: string;
}

export interface ColabStopRequest {
  scope: 'single' | 'orphans' | 'all';
  session?: string;
}

export interface ColabStopResponse {
  ok: boolean;
  scope: string;
  stopped: string[];
  remaining_sessions: ColabSessionDTO[];
  error?: string;
}

export interface TitanCertDTO {
  cert_version: string;
  protocol_version: number;
  engine: string;
  regime: string;
  sequence?: SequenceMode;
  n: Uint64String;
  bitlen: Uint64String;
  limbs: Uint64String;
  fibc_sha256: string;
  boundary_sha256: string;
  low_limbs: Uint64String[];
  top_limbs: Uint64String[];
  sci: string;
  sci_precision: number;
  parent_cassini_ok: boolean;
  step_mod_ok: boolean;
  challenge_primes: Uint64String[];
  residues: Uint64String[];
  peak_disk_bytes?: Uint64String;
  ram_peak_bytes?: Uint64String;
  elapsed_ms?: Uint64String;
  local_cu_cost?: Uint64String;
  merkle_chunk_bytes?: Uint64String;
  merkle_root_sha256?: string;
  lucas_bitlen?: Uint64String;
  lucas_limbs?: Uint64String;
  lucc_sha256?: string;
  lucas_boundary_sha256?: string;
  lucas_low_limbs?: Uint64String[];
  lucas_top_limbs?: Uint64String[];
  lucas_sci?: string;
  lucas_residues?: Uint64String[];
  lucas_merkle_root_sha256?: string;
  lucas_identity_ok?: boolean;
  cert_sha256: string;
  ed25519_pubkey?: string;
  ed25519_sig?: string;
}

export interface VerifyRequest {
  scope: ArtifactScope;
  id: string;
  verifier: 'fibtitan' | 'fibcalc';
  challenge_primes?: number;
  merkle_chunk?: string;
  merkle_root?: string;
  verify_merkle_chunk?: Uint64String;
  require_ed25519?: boolean;
}

export interface MerkleSiblingDTO {
  hash: string;
  side: 'left' | 'right';
}

export interface MerkleProofDTO {
  chunk_index: Uint64String;
  total_chunks: Uint64String;
  chunk_bytes: Uint64String;
  leaf_sha256: string;
  root_sha256: string;
  siblings: MerkleSiblingDTO[];
  verified: boolean;
}

export interface CheckpointItemDTO {
  id: string;
  n: Uint64String;
  m: Uint64String;
  bitlen: Uint64String;
  size_bytes: Uint64String;
  created_at: string;
  location: CheckpointLocation;
  signed_ed25519: boolean;
}

export interface CheckpointListDTO {
  checkpoints: CheckpointItemDTO[];
}

export interface VerifyResponseDTO {
  ok: boolean;
  verifier: string;
  scope: ArtifactScope;
  id: string;
  status: string;
  sequence?: SequenceMode;
  n?: Uint64String;
  bitlen?: Uint64String;
  limbs?: Uint64String;
  sci?: string;
  fibc_sha256?: string;
  boundary_sha256?: string;
  merkle_root_sha256?: string;
  lucas_bitlen?: Uint64String;
  lucas_limbs?: Uint64String;
  lucas_sci?: string;
  lucc_sha256?: string;
  lucas_boundary_sha256?: string;
  lucas_merkle_root_sha256?: string;
  lucas_identity_ok?: boolean;
  merkle_verified?: boolean;
  ed25519_verified?: boolean;
  elapsed_ms: Uint64String;
  details?: TitanCertDTO;
  merkle_proof?: MerkleProofDTO;
  error_code: ErrorCode;
  error?: string;
}

export interface CompareCertsRequest {
  left_scope: ArtifactScope;
  left_id: string;
  right_scope: ArtifactScope;
  right_id: string;
}

export interface CertDiffDTO {
  field: string;
  left: string;
  right: string;
}

export interface CompareCertsResponseDTO {
  match: boolean;
  status: string;
  diffs: CertDiffDTO[];
  raw_output: string;
  elapsed_ms: Uint64String;
  error_code: ErrorCode;
  error?: string;
}

export interface ArtifactItemDTO {
  scope: ArtifactScope;
  id: string;
  size_bytes: Uint64String;
  mod_time: string;
  kind: ArtifactKind;
  preview?: TitanCertDTO;
}

export interface ArtifactsListDTO {
  certs: ArtifactItemDTO[];
  exports: ArtifactItemDTO[];
  contracts: ArtifactItemDTO[];
}

export interface ArtifactTicketDTO {
  ticket: string;
  expires_at: string;
  download_url: string;
}

export interface HistoryQuery {
  engine?: string;
  status?: string;
  min_n?: string;
  max_n?: string;
  format?: 'json' | 'csv';
}

export interface HistoryResponseDTO {
  jobs: JobDTO[];
  total: number;
}

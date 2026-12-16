export type TargetID =
  | "fibcpu:fast"
  | "fibcpu:matrix"
  | "fibcpu:fft"
  | "fibcpu:all"
  | "fibcpu:gmp"
  | "poly:go"
  | "poly:rust"
  | "poly:ts"
  | "poly:py"
  | "fibgpu:cpu-flint"
  | "fibgpu:cuda-ntt"
  | "fibgpu:cuda-cufft"
  | "fibgpu:colab:cpu-flint"
  | "fibgpu:colab:cuda-ntt"
  | "fibgpu:colab:cuda-cufft"
  | "fibcpugpu:cpu"
  | "fibcpugpu:cuda"
  | "fibcpugpu:colab:cpu"
  | "fibcpugpu:colab:cuda"
  | "fibcpugpu:hybrid";

export const ALL_ERROR_CODES = [
  "ERR_USAGE",
  "ERR_CONFIG",
  "ERR_WARNING_CONFIRM_REQUIRED",
  "ERR_PREFLIGHT_RAM",
  "ERR_PREFLIGHT_VRAM",
  "ERR_SLOW_FP64",
  "ERR_BINARY_MISSING",
  "ERR_VERIFY_FAILED",
  "ERR_MISMATCH",
  "ERR_COLAB_DISABLED",
  "ERR_COLAB_BUDGET",
  "ERR_COLAB_AUTH",
  "ERR_COLAB_RATE_LIMIT",
  "ERR_TIMEOUT",
  "ERR_CANCELED",
  "ERR_SERVER_RESTARTED",
  "ERR_RUNTIME_IO",
  "ERR_SUITE_FAILED",
  "ERR_LOCK_BUSY",
  "ERR_UPLOAD_TOO_LARGE",
  "ERR_FORBIDDEN",
  "ERR_NOT_FOUND",
] as const;

export type ErrorCode = (typeof ALL_ERROR_CODES)[number];

export const ALL_ERROR_ACTION_IDS = [
  "apply_max_supported_n",
  "switch_cuda_ntt",
  "enable_allow_slow_fp64",
  "build_missing_target",
  "enable_no_fibcpu",
  "confirm_override_warnings",
  "open_colab_optin",
  "open_colab_doctor",
  "colab_stop_all",
  "confirm_budget_override",
  "reduce_n",
  "increase_timeout",
  "adjust_threads",
  "adjust_memory_limit",
  "use_colab_gpu",
  "use_larger_colab_gpu",
] as const;

export type ErrorActionId = (typeof ALL_ERROR_ACTION_IDS)[number];

const ERROR_ACTION_ID_SET: ReadonlySet<string> = new Set(ALL_ERROR_ACTION_IDS);

export function isErrorActionId(value: string): value is ErrorActionId {
  return ERROR_ACTION_ID_SET.has(value);
}

export interface ErrorDetail {
  code: ErrorCode;
  message: string;
  field?: string;
  details?: unknown;
  max_supported_n?: string;
  suggested_actions?: ErrorActionId[];
}

export interface ErrorEnvelope {
  error: ErrorDetail;
}

export type ColabAccelerator = "cpu" | "T4" | "L4" | "A100" | "G4" | "H100";

export interface FibCPUOptions {
  threshold?: number;
  fft_threshold?: number;
  strassen_threshold?: number;
  gc_control?: "auto" | "aggressive" | "disabled";
  gomaxprocs?: number;
  memory_limit?: string;
  profile_max_age?: string;
  calibration_profile?: "default" | "isolated" | string;
  cpuprofile?: boolean;
  memprofile?: boolean;
  log_level?: "off" | "error" | "warn" | "warning" | "info" | "debug";
}

export interface FibPolyOptions {
  algo?: "fast" | "matrix" | "iterative" | "all";
}

export interface ColabRunOptions {
  target?: "colab" | "hybrid";
  accelerator?: ColabAccelerator | "auto";
  workers?: number;
  colab_gpu?: "none" | "auto" | ColabAccelerator;
  colab_cpu_workers?: number;
  high_mem?: boolean;
  session?: string;
  keep?: boolean;
  remote_build?: boolean;
  allow_wan_export?: boolean;
  max_cu?: number;
  hard_max_cu?: boolean;
  confirmed_cu_optin: boolean;
  budget_override_confirmed?: boolean;
}

export interface FibGPUColabOptions {
  accelerator: ColabAccelerator;
  high_mem?: boolean;
  session?: string;
  keep?: boolean;
  remote_build?: boolean;
  confirmed_cu_optin: boolean;
  budget_override_confirmed?: boolean;
}

export interface FibGPUOptions {
  threads?: number;
  allow_slow_fp64?: boolean;
  no_fibcpu?: boolean;
  colab?: FibGPUColabOptions;
}

export interface FibCPUGPUOptions {
  threads?: number;
  spill?: "auto" | "off" | "on";
  colab?: ColabRunOptions;
}

export interface RunRequest {
  mode: "single" | "list";
  n?: string;
  list_spec?: string;
  targets: TargetID[];
  format: "bin" | "sci" | "none";
  precision?: number;
  timeout_sec?: number;
  export_bin?: boolean;
  export_zstd?: boolean;
  override_warnings?: boolean;
  fibcpu?: FibCPUOptions;
  fibpoly?: FibPolyOptions;
  fibgpu?: FibGPUOptions;
  fibcpugpu?: FibCPUGPUOptions;
}

export type TargetExecutionStatus =
  | "succeeded"
  | "failed"
  | "verify_failed"
  | "timed_out"
  | "canceled"
  | "skipped";

export interface FramePreview {
  n: string;
  bitlen: string;
  sha256: string;
}

export interface ProofSummary {
  verified: boolean;
  challenge_primes_count: number;
  binet_ok: boolean;
  cassini_ok?: boolean | null;
  doubling_ok?: boolean | null;
  fibcpu_cross_check?: boolean | null;
}

export interface IndicatorsO1 {
  estimated_digits: number;
  golden_ratio_deviation: number;
  n_mod_3_even: boolean;
  doubling_steps: number;
  bits_per_sec: number;
  digits_per_sec: number;
  steps_per_sec: number;
}

export interface EnvProvenance {
  host_os?: string;
  host_arch?: string;
  cpu_model?: string;
  cpu_cores?: number;
  ram_gib?: number;
  gpu_name?: string;
  gpu_vram_mib?: number;
  git_commit?: string;
  git_dirty?: boolean;
  stale_targets?: TargetID[];
  toolchains?: Record<string, string>;
}

export interface TargetExecutionResult {
  target_id: TargetID;
  status: TargetExecutionStatus;
  error_code?: ErrorCode;
  error_message?: string;
  exit_code: number;
  command_preview: string;
  binary_stale?: boolean;
  compute_ms: number | null;
  compute_ms_includes_io?: boolean;
  verify_ms: number | null;
  wall_ms: number;
  bitlen?: string;
  num_limbs?: string;
  sha256?: string;
  sci?: string;
  top_limbs?: string[];
  decimal_preview?: string;
  frames_count?: number;
  total_bytes?: string;
  first_frame_preview?: FramePreview;
  last_frame_preview?: FramePreview;
  max_roe?: number | null;
  memory_mode?: "ram" | "spill-odirect" | string;
  vram_tier?: string;
  proof?: ProofSummary;
  indicators_o1?: IndicatorsO1;
  cu_delta: number;
  max_supported_n?: string;
  suggested_actions?: ErrorActionId[];
  stderr_excerpt?: string;
  export_file_id?: string;
  profile_files?: { cpu?: string; mem?: string };
}

export interface ParityGroup {
  value: string;
  targets: TargetID[];
}

export interface ParityResult {
  evaluated: boolean;
  mode: "sha256" | "sci";
  unanimous: boolean;
  value?: string;
  divergent_groups?: ParityGroup[];
}

export type JobKind =
  | "run"
  | "build"
  | "bench"
  | "suite"
  | "identities"
  | "calibrate"
  | "differentiel"
  | "echelle"
  | "range"
  | "stride"
  | "stream"
  | "verify";

export type JobState =
  | "queued"
  | "preflight"
  | "waiting_lock"
  | "running"
  | "verifying"
  | "canceling"
  | "succeeded"
  | "failed"
  | "verify_failed"
  | "timed_out"
  | "canceled";

export interface JobLogEntry {
  target_id: TargetID | string;
  stream: "stderr" | "stdout" | string;
  line: string;
  level: string;
  timestamp: string;
}

export type ExpertJobKind =
  | "fibpoly_bench"
  | "differentiel"
  | "echelle"
  | "identities"
  | "fibc_verify"
  | "fibcpugpu_range"
  | "fibcpugpu_stride"
  | "fibcpugpu_stream"
  | "fibcpugpu_calibrate"
  | "benchmark_campaign";

export interface FibPolyBenchStdEntry {
  target: string;
  wall_ms: number;
  compute_ms: number | null;
}

export interface FibPolyBenchStdRow {
  scenario: string;
  entries: FibPolyBenchStdEntry[];
}

export interface FibPolyBenchABRow {
  scenario: string;
  median_a_ms: number;
  median_b_ms: number;
  median_diff_ms: number;
  percent_diff: number;
  faster_count: number;
  total_pairs: number;
  compute_ms: number | null;
}

export interface FibPolyBenchABTarget {
  target: string;
  rows: FibPolyBenchABRow[];
}

export interface FibPolyBenchReport {
  mode: "standard" | "ab" | string;
  wall_only: boolean;
  requested_runs?: number;
  effective_runs: number;
  rounded_even?: boolean;
  rounding_note?: string;
  targets: string[];
  ref?: string;
  ref_sha7?: string;
  standard_rows?: FibPolyBenchStdRow[];
  ab_targets?: FibPolyBenchABTarget[];
  source?: string;
}

export interface FibPolyBenchResult {
  exit_code: number;
  status: string;
  error_code?: ErrorCode;
  error_message?: string;
  command_preview: string;
  wall_ms: number;
  stderr_tail?: string;
  report: FibPolyBenchReport;
}

export interface DifferentielGroup {
  targets: string[];
  exit_code: number | null;
  stdout_bytes: number;
  stdout_kind: "hex" | "text" | string;
  stdout_head: string;
  stderr_head: string;
  raw_preview: string;
}

export interface DifferentielGap {
  dimension: string;
  entry: string;
  groups: DifferentielGroup[];
}

export interface DifferentielDimensionSummary {
  name: string;
  entries: number;
  gaps: number;
}

export interface DifferentielReport {
  witness_passed: boolean;
  targets: string[];
  source: string;
  revision?: string;
  revision_sha7?: string;
  gaps: DifferentielGap[];
  dimensions: DifferentielDimensionSummary[];
  total_entries: number;
  total_gaps: number;
}

export interface DifferentielResult {
  exit_code: number;
  status: string;
  error_code?: ErrorCode;
  error_message?: string;
  command_preview: string;
  wall_ms: number;
  stderr_tail?: string;
  report: DifferentielReport;
}

export interface EchelleBadges {
  f2000_ok: boolean;
  mod_1e9p7_ok: boolean;
  mod_998244353_ok: boolean;
  low64_ok: boolean;
  bitlen_ok: boolean;
  exp_ok?: boolean | null;
}

export interface EchelleCell {
  n: string;
  scale_label?: string;
  target: string;
  ok: boolean;
  status: "PASS" | "FAIL" | string;
  errors?: string[];
  calc_ms: number | null;
  wall_ms: number | null;
  badges: EchelleBadges;
  bitlen?: string;
  low64?: string;
  sha256?: string;
  r_f2000?: string;
  r_mod1?: string;
  r_mod2?: string;
}

export interface EchelleScaleSummary {
  n: string;
  scale_label?: string;
  bitlen: string;
  parity_ok: boolean;
  parity_detail: string;
  sha256?: string;
}

export interface EchelleReport {
  cells: EchelleCell[];
  summaries: EchelleScaleSummary[];
  scale_summaries?: EchelleScaleSummary[];
  global_pass: boolean;
  global_verdict: string;
  source?: string;
}

export interface EchelleResult {
  exit_code: number;
  status: string;
  error_code?: ErrorCode;
  error_message?: string;
  command_preview: string;
  wall_ms: number;
  stderr_tail?: string;
  report: EchelleReport;
}

export interface TermVerification {
  n: string;
  target_id: TargetID;
  bitlen: string;
  sha256: string;
  used_temp_export?: boolean;
}

export interface IdentityResult {
  identity: string;
  n: string;
  mode: "exact_bigint" | "modular_o1" | string;
  ok: boolean;
  detail: string;
  terms: TermVerification[];
  wall_ms: number;
}

export interface IdentitiesCheckResultPayload {
  results: IdentityResult[];
}

export interface FibcVerifyOutput {
  schema_version: number;
  file: string;
  n: string;
  bitlen: string;
  num_limbs: string;
  sha256: string;
  sci: string;
  verified: boolean;
  challenge_primes_count: number;
  fibcpu_cross_check?: boolean | null;
  parity_ok?: boolean | null;
  verify_ms: number;
  used_pure_go_zstd?: boolean;
  command_preview?: string;
  verifier?: "fibgpu" | "fibcpugpu";
  format?: string;
  frame_count?: number;
}

export interface FibCpuGpuDoctorCheck {
  id: string;
  ok: boolean;
  detail: string;
}

export interface FibCpuGpuDoctorHost {
  os: string;
  cpu_cores: number;
  mem_total_bytes: string;
  mem_available_bytes: string;
  gpu_name: string;
  vram_free_bytes: string;
  nvme_free_bytes: string;
  memory_mode_100b: string;
  wslconfig_recommended: boolean;
}

export interface FibCpuGpuDoctorReport {
  schema_version: number;
  command: string;
  ok: boolean;
  host: FibCpuGpuDoctorHost;
  checks: FibCpuGpuDoctorCheck[];
  command_preview?: string;
}

export interface FibCpuGpuRangeRequest {
  start: string;
  end: string;
  engine?: "auto" | "cpu";
  threads?: number;
  format?: "digest" | "sci" | "bin" | "none";
  precision?: number;
  tile_s?: number;
  tile_k?: number;
  force_large?: boolean;
  export_bin?: boolean;
  export_zstd?: boolean;
  timeout_sec?: number;
}

export interface FibCpuGpuStrideRequest {
  start: string;
  end: string;
  step: string;
  engine?: "auto" | "cpu";
  threads?: number;
  format?: "digest" | "sci" | "bin" | "none";
  precision?: number;
  tile_s?: number;
  tile_k?: number;
  force_large?: boolean;
  export_bin?: boolean;
  export_zstd?: boolean;
  timeout_sec?: number;
}

export interface FibCpuGpuStreamRequest {
  start: string;
  end: string;
  engine?: "auto" | "cpu" | "cuda";
  threads?: number;
  format?: "digest" | "sci" | "sci-bin" | "mod";
  modulus?: string;
  precision?: number;
  export_bin?: boolean;
  export_zstd?: boolean;
  timeout_sec?: number;
}

export interface FibCpuGpuCalibrateRequest {
  engine?: "auto" | "cpu" | "cuda";
  threads?: number;
  spill?: "auto" | "off" | "on";
  timeout_sec?: number;
}

export interface FibCpuGpuDigestSummary {
  xor64: string;
  sum64: string;
  indexed_mix_xor64: string;
}

export interface FibCpuGpuRangeReport {
  schema_version: number;
  command: string;
  engine: string;
  memory_mode: string;
  start: string;
  end: string;
  step: string;
  format: string;
  count: string;
  last_bitlen: string;
  last_sci: string;
  total_bits: string;
  digest?: FibCpuGpuDigestSummary;
  export_file_id?: string;
  seed_ms: number;
  step_ms: number;
  compute_ms: number;
  wall_ms: number;
  cu_delta: number;
  command_preview?: string;
}

export interface FibCpuGpuStreamReport {
  schema_version: number;
  command: string;
  engine: string;
  start: string;
  end: string;
  format: string;
  modulus?: string | null;
  precision?: number | null;
  count: string;
  digest?: FibCpuGpuDigestSummary;
  fallback_bf512_count: string;
  sha256_file?: string;
  export_file_id?: string;
  compute_ms: number;
  wall_ms: number;
  cu_delta: number;
  command_preview?: string;
}

export interface FibCpuGpuCalibrateHostSignature {
  os: string;
  arch: string;
  cpu_model: string;
  cpu_cores: number;
  gpu_name?: string;
  vram_bytes?: string;
}

export interface FibCpuGpuCalibrateThresholds {
  auto_cuda_min_n: string;
  toom3_limbs: number;
  ntt_limbs_24t: number;
}

export interface FibCpuGpuCalibrateReport {
  schema_version: number;
  command: string;
  memory_mode?: string;
  profile_path?: string;
  calibrated_at?: string;
  ttl_days?: number;
  host_signature?: FibCpuGpuCalibrateHostSignature;
  thresholds?: FibCpuGpuCalibrateThresholds;
  abba_tours?: number;
  confidence_score?: number;
  cu_delta: number;
  command_preview?: string;
}

export type ExpertJobPayload =
  | { kind: "fibpoly_bench"; payload: FibPolyBenchResult }
  | { kind: "differentiel"; payload: DifferentielResult }
  | { kind: "echelle"; payload: EchelleResult }
  | { kind: "identities"; payload: IdentitiesCheckResultPayload }
  | { kind: "fibc_verify"; payload: FibcVerifyOutput }
  | { kind: "fibcpugpu_range"; payload: FibCpuGpuRangeReport }
  | { kind: "fibcpugpu_stride"; payload: FibCpuGpuRangeReport }
  | { kind: "fibcpugpu_stream"; payload: FibCpuGpuStreamReport }
  | { kind: "fibcpugpu_calibrate"; payload: FibCpuGpuCalibrateReport };

export interface JobRecord {
  id: string;
  kind: JobKind;
  state: JobState;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  git_commit?: string;
  git_dirty?: boolean;
  env_provenance?: EnvProvenance;
  request: unknown;
  results: TargetExecutionResult[];
  parity?: ParityResult;
  total_cu_delta: number;
  logs?: JobLogEntry[];
  extra_kind?: ExpertJobKind;
  extra_result?: unknown;
}

export interface FibcResidue {
  prime: string;
  actual: string;
  expected: string;
  ok: boolean;
}

export interface FibcFrameSummary {
  n: string;
  bitlen: string;
  num_limbs: string;
  byte_count: string;
  sha256: string;
  low64: string;
  top_limbs: string[];
  sci: string;
  binet_ok: boolean;
  binet_bounds: { min_bitlen: string; max_bitlen: string };
  residues: FibcResidue[];
}

export interface FibcInspectResponse {
  compressed_zst: boolean;
  multi_frame: boolean;
  total_frames: number;
  stream_sha256: string;
  page: number;
  page_size: number;
  frames: FibcFrameSummary[];
}

export interface FibcFileEntry {
  id: string;
  name: string;
  source:
    | "exports"
    | "fibgpu_contracts"
    | "fibpoly_contracts"
    | "fibcpugpu_contracts";
  size_bytes: string;
  compressed_zst: boolean;
  modified_at?: string;
}

export interface FibcFilesResponse {
  files: FibcFileEntry[];
}

export interface FibcSciRequest {
  bitlen: string;
  top_limbs: string[];
  precision: number;
}

export interface FibcSciResponse {
  sci: string;
  precision: number;
}

export interface FibcVerifyRequest {
  file_id?: string;
  source?: FibcFileEntry["source"];
  parity?: boolean;
  no_fibcpu?: boolean;
  verifier?: "fibgpu" | "fibcpugpu";
}

export interface BenchmarkMetricStats {
  min: number;
  median: number;
  p95: number;
  max: number;
}

export interface BenchmarkCampaignResult {
  job_id: string;
  created_at?: string;
  git_commit: string;
  git_dirty: boolean;
  env_provenance?: EnvProvenance;
  warmup: number;
  runs: number;
  scales: Array<{
    n: string;
    parity?: ParityResult;
    entries: Array<{
      target_id: TargetID;
      binary_stale?: boolean;
      compute_ms_includes_io?: boolean;
      compute_ms: BenchmarkMetricStats | null;
      wall_ms: BenchmarkMetricStats;
      peak_ram_bytes?: string;
      peak_vram_mib?: number | null;
      cu_delta: number;
    }>;
  }>;
}

export interface BenchmarksListResponse {
  campaigns: BenchmarkCampaignResult[];
  total: number;
}

export type TargetState = "ready" | "stale" | "missing" | "unavailable";

export interface TargetInfo {
  id: TargetID;
  approach: string;
  available: boolean;
  skip_reason?: string;
  max_single_n: string;
  supports_list: boolean;
  supports_sci: boolean;
  supports_raw_fibc_stdout: boolean;
}

export interface TargetStatus {
  info: TargetInfo;
  state: TargetState;
  binary_path?: string;
  skip_reason?: string;
  built_at?: string | null;
}

export interface ToolchainStatus {
  name: string;
  version?: string;
  path?: string;
  available: boolean;
  note?: string;
}

export interface GPUStaticInfo {
  name: string;
  driver: string;
  vram_total_mib: number;
  vram_free_mib: number;
  fp64_ratio: number;
}

export interface LockSnapshot {
  build_held: boolean;
  gpu_colab_held: boolean;
  heavy_ram_held: boolean;
  gpu_local_held: boolean;
  cpu_used: number;
  cpu_capacity: number;
}

export interface EnvSnapshot {
  probing: boolean;
  host_os: string;
  host_arch: string;
  wsl_ready: boolean;
  wsl_mem_avail_bytes: string;
  gpu: GPUStaticInfo | null;
  toolchains: ToolchainStatus[];
  targets: TargetStatus[];
  oracle_fibc_ok: boolean;
  zstd_available: boolean;
  fibcpu_gmp_available: boolean;
  colab_enabled: boolean;
  locks?: LockSnapshot;
  probed_at?: string;
}

export interface RecordEntry {
  scale: "1M" | "10M" | "100M" | "1B" | "10B" | "50B" | "100B" | string;
  n: string;
  target_id: TargetID;
  compute_ms: number;
  wall_ms: number;
  job_id: string;
  recorded_at: string;
}

export interface RecordsResponse {
  records: RecordEntry[];
}

export type CockpitTheme = "dark" | "high-contrast";

export interface ColabConfig {
  enabled: boolean;
  colab_enabled?: boolean;
  warn_cu: number;
  soft_block_cu: number;
  cumulated_cu: number;
  budget_reset_at?: string;
  reset_cumulated_cu?: boolean;
}

export interface CockpitConfig {
  theme: CockpitTheme;
  default_timeout_sec: number;
  cpu_pool: number;
  disk_quota_bytes: string;
  colab_enabled: boolean;
  warn_cu: number;
  soft_block_cu: number;
  cumulated_cu?: number;
}

export interface PreflightWarning {
  code: string;
  message: string;
  blocking_without_override: boolean;
  target_id?: TargetID;
}

export interface PreflightResult {
  ok: boolean;
  http_status?: number;
  error?: ErrorEnvelope;
  warnings: PreflightWarning[];
  est_fibc_bytes: string;
  est_max_ram_bytes: string;
  est_vram_bytes: string;
  required_locks: string[];
}

export interface CalibrationProfile {
  profile_version: number;
  cpu_model: string;
  num_cpu: number;
  cpu_heuristic_key: string;
  valid: boolean;
  fresh: boolean;
  age_sec: number;
  confidence: number;
  parallel_threshold: number;
  fft_threshold: number;
  strassen_threshold: number;
  updated_at?: string;
}

export interface CalibrateRequest {
  mode: "calibrate" | "auto" | "auto_calibrate";
  calibration_profile?: "default" | "isolated";
  isolated?: boolean;
  profile_max_age?: string;
}

export interface GitRefEntry {
  name: string;
  kind: "branch" | "tag" | "commit";
  sha: string;
  subject?: string;
}

export interface HistoryQuery {
  kind?: JobKind;
  target?: TargetID;
  status?: JobState;
  min_n?: string;
  max_n?: string;
  from?: string;
  to?: string;
  colab_only?: boolean;
  cursor?: string;
  limit?: number;
}

export interface HistoryResponse {
  items: JobRecord[];
  total: number;
  next_cursor?: string;
}

export interface StorageBucket {
  name: "runs.jsonl" | "logs" | "reports" | "exports" | "profiles" | "tmp" | string;
  bytes: string;
  file_count: number;
}

export interface StorageSummary {
  total_bytes: string;
  quota_bytes: string;
  rotation_warning?: boolean;
  categories?: Record<string, string>;
  buckets: StorageBucket[];
}

export interface StoragePurgeRequest {
  scope: "exports" | "profiles" | "logs" | "reports";
  older_than_days?: number;
  file_ids?: string[];
}

export interface StoragePurgeResponse {
  scope: string;
  deleted_files: number;
  freed_bytes: string;
}

export interface DownloadTicketRequest {
  route: string;
}

export interface DownloadTicketResponse {
  ticket: string;
  expires_in_sec: number;
}

export interface JobAcceptedResponse {
  job_id: string;
  stream_url: string;
}

export interface BuildsRequest {
  targets: TargetID[];
}

export interface BenchmarkRequest {
  preset?: "choc" | "standard" | "high" | "extreme" | "ultra";
  targets: TargetID[];
  scales: string[];
  warmup: number;
  runs: number;
  override_warnings?: boolean;
  fibgpu?: FibGPUOptions;
  fibcpu?: FibCPUOptions;
  fibcpugpu?: FibCPUGPUOptions;
}

export interface SuiteRunRequest {
  tier: "standard" | "high" | "extreme" | "ultra";
  short?: boolean;
  packages?: Array<"conformance" | "highvalue" | "fibc" | "runner">;
  run_filter?: string;
}

export interface IdentitiesCheckRequest {
  n: string;
  identities: Array<"recurrence" | "cassini" | "doubling" | "divisibility">;
  targets: TargetID[];
  allow_large_tmp_export?: boolean;
  multiplier?: number;
}

export interface FibPolyBenchRequest {
  contre?: string;
  runs?: number;
}

export interface FibPolyDifferentielRequest {
  langs: Array<"go" | "rust" | "ts" | "py">;
  dimensions: Array<"grammaire" | "valeurs" | "environnement" | "descripteurs">;
  tokens_k?: number;
  revision?: string;
}

export interface FibPolyEchelleRequest {
  langs: Array<"go" | "rust" | "ts" | "py">;
  scales: Array<"1M" | "10M" | "100M" | "1B" | "10B">;
}

export interface ColabDoctorCheck {
  name: string;
  ok: boolean;
  detail: string;
}

export interface ColabDoctorResponse {
  ok: boolean;
  checks: ColabDoctorCheck[];
}

export interface ColabSession {
  name: string;
  accelerator: string;
  orphan: boolean;
  age_sec: number;
  proxy_warning?: boolean;
}

export interface ColabStatusResponse {
  sessions: ColabSession[];
}

export interface ColabUsageResponse {
  cu_balance: number;
  cu_rate_per_hour?: number;
  active_assignments?: number;
}

export type CockpitView =
  | "dashboard"
  | "studio"
  | "experts"
  | "benchmarks"
  | "conformance"
  | "history"
  | "architecture";

export interface ArchitectureDiagramItem {
  id: string;
  type: string;
  title: string;
  description: string;
  file: string;
  citations: number;
  highlights?: string[];
}

export interface ArchitectureDiagnosticFindings {
  total: number;
  error: number;
  warning: number;
  info: number;
}

export interface ArchitectureDiagnosticItem {
  id: string;
  scope: string;
  language: string;
  title: string;
  description: string;
  file: string;
  analyzedFiles: number;
  modules: number;
  edges: number;
  findings: ArchitectureDiagnosticFindings;
  topLead?: string;
}

export interface ArchitectureSadDocument {
  id: string;
  title: string;
  path: string;
  kind: string;
}

export interface ArchitectureManifestSummary {
  diagramsCount: number;
  diagnosticsCount: number;
  verifiedCitations: number;
  analyzedFiles: number;
  errors: number;
  cycles: number;
}

export interface ArchitectureManifest {
  schemaVersion: number;
  title: string;
  revision: string;
  generatedAt: string;
  portalEntry: string;
  summary: ArchitectureManifestSummary;
  diagrams: ArchitectureDiagramItem[];
  diagnostics: ArchitectureDiagnosticItem[];
  sadDocuments?: ArchitectureSadDocument[];
}

export interface ArchitectureDocsResponse {
  available: boolean;
  base_url: string;
  portal_url: string;
  manifest: ArchitectureManifest | null;
}

export interface ColabStopAllResponse {
  stopped: string[];
  remaining: string[];
  aborted?: boolean;
}

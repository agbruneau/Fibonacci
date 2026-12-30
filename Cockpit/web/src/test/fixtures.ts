import { vi } from 'vitest';
import { CockpitApiClient } from '../api/client';
import type {
  ArtifactTicketDTO,
  ArtifactsListDTO,
  CheckpointListDTO,
  ColabSessionUpResponse,
  ColabSessionUrlResponse,
  ColabStatusDTO,
  ColabStopResponse,
  CompareCertsResponseDTO,
  DiscoveryDTO,
  DoctorDTO,
  HealthDTO,
  HistoryResponseDTO,
  JobDTO,
  PlanResponseDTO,
  TitanCertDTO,
  VerifyResponseDTO,
} from '../types/api';

export const mockHealth: HealthDTO = {
  ok: true,
  version: '1.0.0',
  uptime_ms: '125400',
  embedded_ui: true,
};

export const mockDiscovery: DiscoveryDTO = {
  repo_root: 'C:\\Github\\Fib',
  wsl_available: true,
  go_available: true,
  wsl_go_path: '/home/user/go/bin/go',
  engines: {
    cpu: {
      name: 'CPU',
      present: true,
      ready: true,
      binaries: [
        {
          id: 'fibcalc-win',
          platform: 'windows',
          path: 'C:\\Github\\Fib\\CPU\\build\\fibcalc.exe',
          exists: true,
          size_bytes: '4194304',
          mod_time: '2026-12-24T10:00:00Z',
        },
        {
          id: 'fibcalc-wsl',
          platform: 'wsl',
          path: 'C:\\Github\\Fib\\CPU\\build\\fibcalc',
          exists: false,
          size_bytes: '0',
          mod_time: '',
        },
      ],
    },
    gpu: {
      name: 'GPU',
      present: true,
      ready: true,
      binaries: [
        {
          id: 'fibtitan.exe',
          platform: 'windows',
          path: 'C:\\Github\\Fib\\GPU\\build\\fibtitan.exe',
          exists: true,
          size_bytes: '6291456',
          mod_time: '2026-12-24T10:00:00Z',
        },
      ],
    },
    colab: {
      name: 'Colab',
      present: true,
      ready: true,
      binaries: [
        {
          id: 'fibcolab.exe',
          platform: 'windows',
          path: 'C:\\Github\\Fib\\Colab\\build\\fibcolab.exe',
          exists: true,
          size_bytes: '5242880',
          mod_time: '2026-12-24T10:00:00Z',
        },
      ],
    },
  },
};

export const mockColabStatus: ColabStatusDTO = {
  ok: true,
  colab_bin: 'colab',
  colab_version: '0.4.2',
  auth_mode: 'adc',
  email: 'dev@example.com',
  scopes_valid: true,
  missing_scopes: [],
  usage_balance_cu: 92.5,
  usage_rate_cu_hour: 4.82,
  active_assignments: 1,
  sessions: [
    {
      name: 'fc-ckp-1234',
      endpoint: 'm-s-abc',
      hardware: 'L4',
      shape: 'standard',
      variant: 'gpu',
      status: 'running',
      orphan: false,
    },
  ],
  orphans: [],
};

export const mockDoctor: DoctorDTO = {
  checked_at: '2026-12-24T12:00:00Z',
  local_windows: {
    ok: true,
    os: 'windows',
    cpu_model: 'AMD Ryzen 9',
    cpu_cores: 16,
    ram_total_bytes: '68719476736',
    ram_free_bytes: '42949672960',
    gpu_name: 'NVIDIA GeForce RTX 5080 Laptop GPU',
    gpu_vram_bytes: '17179869184',
    gpu_vram_free_bytes: '13958643712',
    spill_dir: 'C:\\Users\\dev\\AppData\\Local\\FibCockpit\\spill',
    spill_fs: 'NTFS',
    disk_free_bytes: '214748364800',
    disk_profile: 'A',
    workers_ready: true,
  },
  local_wsl: {
    ok: true,
    os: 'linux',
    cpu_model: 'AMD Ryzen 9',
    cpu_cores: 16,
    ram_total_bytes: '34359738368',
    ram_free_bytes: '25769803776',
    gpu_name: 'NVIDIA GeForce RTX 5080 Laptop GPU',
    gpu_vram_bytes: '17179869184',
    gpu_vram_free_bytes: '13958643712',
    spill_dir: '/var/tmp',
    spill_fs: 'ext4',
    disk_free_bytes: '107374182400',
    disk_profile: 'A',
    wsl2_host_free_bytes: '214748364800',
    workers_ready: true,
  },
  colab: mockColabStatus,
  warnings: ['Budget WDDM utile ~12-14 Go sur RTX 5080 Laptop'],
};

export const mockCert: TitanCertDTO = {
  cert_version: '1.1',
  protocol_version: 1,
  engine: 'cuda',
  regime: 'R2',
  n: '1000000000',
  bitlen: '694241913',
  limbs: '10847530',
  fibc_sha256: 'a'.repeat(64),
  boundary_sha256: 'b'.repeat(64),
  low_limbs: ['1', '2'],
  top_limbs: ['9999999999999999999'],
  sci: '4.346656e+208987639',
  sci_precision: 7,
  parent_cassini_ok: true,
  step_mod_ok: true,
  challenge_primes: ['18446744073709551557'],
  residues: ['42'],
  merkle_chunk_bytes: '16777216',
  merkle_root_sha256: 'c'.repeat(64),
  cert_sha256: 'd'.repeat(64),
};

export const mockComputeJob: JobDTO = {
  job_id: 'job_20261224_120000_a1b2',
  job_kind: 'compute',
  n: '1000000000',
  status: 'completed',
  created_at: '2026-12-24T12:00:00Z',
  elapsed_ms: '412',
  export_fibc: false,
  merkle_chunk: '16M',
  targets: [
    {
      target_id: 'gpu:cuda',
      engine: 'cuda',
      regime: 'R2',
      status: 'completed',
      error_code: 'OK',
      bitlen: '694241913',
      limbs: '10847530',
      sci: '4.346656e+208987639',
      sci_precision: 7,
      fibc_sha256: 'a'.repeat(64),
      merkle_root_sha256: 'c'.repeat(64),
      peak_ram_bytes: '6442450944',
      peak_disk_bytes: '0',
      elapsed_ms: '412',
      local_cu_cost: '0',
      disk_released: true,
      proof_status: 'CERT_CONSISTENT_NOT_E2E_PROOF',
      cert_artifact_id: 'job_20261224_120000_a1b2_gpu_cuda.cert.json',
      logs: ['[worker] phase=ntt step=10/10 elapsed=412ms'],
    },
    {
      target_id: 'cpu:fibcalc',
      engine: 'fast',
      status: 'completed',
      error_code: 'OK',
      sci: '4.346656e+208987639',
      fibc_sha256: 'a'.repeat(64),
      merkle_root_sha256: 'c'.repeat(64),
      peak_ram_bytes: '536870912',
      peak_disk_bytes: '0',
      elapsed_ms: '1240',
      local_cu_cost: '0',
      disk_released: true,
      proof_status: 'LOCAL_FIBC_VERIFIED_END_TO_END',
      cert_artifact_id: 'job_20261224_120000_a1b2_cpu.cert.json',
      logs: ['fibcalc done'],
    },
  ],
};

export const mockPlanResponse: PlanResponseDTO = {
  n: '1000000000',
  bitlen: '694241913',
  limbs: '10847530',
  fibc_bytes: '86780304',
  decimal_digits_approx: '208987640',
  cpu: {
    ok: true,
    algo: 'fast',
    estimated_ram_bytes: '536870912',
    feasible: true,
    warnings: [],
  },
  gpu: {
    ok: true,
    engine: 'cuda',
    regime: 'R2',
    leaf_limbs: '262144',
    peak_ram_bytes: '4294967296',
    peak_disk_bytes: '0',
    toom_chain: [3, 3],
    feasible: true,
    warnings: [],
  },
  colab: {
    ok: true,
    gpu_profile: 'L4',
    mode: 'gpu',
    regime: 'R2',
    feasible: true,
    estimated_max_cu: 2.5,
    derived_timeout_sec: '1800',
    burn_rate_cu_hour: 4.82,
    requires_burn_rate: false,
    warnings: [],
  },
  warnings: [],
};

export const mockArtifacts: ArtifactsListDTO = {
  certs: [
    {
      scope: 'certs',
      id: 'job_gpu.cert.json',
      size_bytes: '2048',
      mod_time: '2026-12-24T12:00:00Z',
      kind: 'cert',
      preview: mockCert,
    },
    {
      scope: 'certs',
      id: 'job_cpu.cert.json',
      size_bytes: '2048',
      mod_time: '2026-12-24T12:01:00Z',
      kind: 'cert',
      preview: mockCert,
    },
  ],
  exports: [
    {
      scope: 'exports',
      id: 'fib_100000.fibc',
      size_bytes: '8192',
      mod_time: '2026-12-24T12:02:00Z',
      kind: 'fibc',
    },
  ],
  contracts: [
    {
      scope: 'contracts',
      id: 'fib_94.fibc',
      size_bytes: '80',
      mod_time: '2026-12-24T08:00:00Z',
      kind: 'fibc',
    },
  ],
};

export const mockCheckpoints: CheckpointListDTO = {
  checkpoints: [
    {
      id: 'job_20261228_ckpt_wsl',
      n: '1000000000000',
      m: '500000000000',
      bitlen: '694241913630',
      size_bytes: '4194304',
      created_at: '2026-12-28T12:00:00Z',
      location: 'wsl2',
      signed_ed25519: true,
    },
    {
      id: 'job_20261228_ckpt_win',
      n: '1000000',
      m: '500000',
      bitlen: '694242',
      size_bytes: '65536',
      created_at: '2026-12-28T11:30:00Z',
      location: 'windows',
      signed_ed25519: false,
    },
  ],
};

export const mockVerifyResponse: VerifyResponseDTO = {
  ok: true,
  verifier: 'fibtitan',
  scope: 'certs',
  id: 'job_gpu.cert.json',
  status: 'VERIFIED_END_TO_END',
  n: '1000000000',
  bitlen: '694241913',
  limbs: '10847530',
  sci: '4.346656e+208987639',
  fibc_sha256: 'a'.repeat(64),
  boundary_sha256: 'b'.repeat(64),
  merkle_root_sha256: 'c'.repeat(64),
  merkle_verified: true,
  ed25519_verified: true,
  elapsed_ms: '88',
  details: mockCert,
  merkle_proof: {
    chunk_index: '0',
    total_chunks: '4',
    chunk_bytes: '16777216',
    leaf_sha256: '1'.repeat(64),
    root_sha256: 'c'.repeat(64),
    siblings: [
      { hash: '2'.repeat(64), side: 'right' },
      { hash: '3'.repeat(64), side: 'left' },
    ],
    verified: true,
  },
  error_code: 'OK',
};

export const mockCompareResponse: CompareCertsResponseDTO = {
  match: true,
  status: 'MATCH',
  diffs: [],
  raw_output: 'status=MATCH',
  elapsed_ms: '45',
  error_code: 'OK',
};

export const mockTicket: ArtifactTicketDTO = {
  ticket: 'tok_30s_abc',
  expires_at: '2026-12-24T12:05:30Z',
  download_url: '/api/v1/artifacts/certs/job_gpu.cert.json?ticket=tok_30s_abc',
};

export const mockHistory: HistoryResponseDTO = {
  jobs: [mockComputeJob],
  total: 1,
};

export const mockColabUp: ColabSessionUpResponse = {
  ok: true,
  session: 'fc-ckp-9999',
  gpu_tier: 'L4',
  ttl_sec: 1800,
};

export const mockColabUrl: ColabSessionUrlResponse = {
  ok: true,
  session: 'fc-ckp-1234',
  url: 'https://colab.research.google.com/drive/mock',
};

export const mockColabStop: ColabStopResponse = {
  ok: true,
  scope: 'all',
  stopped: ['fc-ckp-1234'],
  remaining_sessions: [],
};

export function createMockApiClient(
  overrides: Partial<Record<keyof CockpitApiClient, unknown>> = {},
): CockpitApiClient {
  const client = new CockpitApiClient({ getToken: () => 'test-token' });
  vi.spyOn(client, 'getHealth').mockResolvedValue(mockHealth);
  vi.spyOn(client, 'getDiscovery').mockResolvedValue(mockDiscovery);
  vi.spyOn(client, 'getDoctor').mockResolvedValue(mockDoctor);
  vi.spyOn(client, 'getColabStatus').mockResolvedValue(mockColabStatus);
  vi.spyOn(client, 'listJobs').mockResolvedValue({ jobs: [mockComputeJob] });
  vi.spyOn(client, 'getJob').mockResolvedValue(mockComputeJob);
  vi.spyOn(client, 'createJob').mockResolvedValue(mockComputeJob);
  vi.spyOn(client, 'cancelJob').mockResolvedValue({ ...mockComputeJob, status: 'canceled' });
  vi.spyOn(client, 'triggerBuild').mockResolvedValue({
    ...mockComputeJob,
    job_id: 'build_cpu_win',
    job_kind: 'build',
    status: 'running',
  });
  vi.spyOn(client, 'runPlan').mockResolvedValue(mockPlanResponse);
  vi.spyOn(client, 'colabSessionUp').mockResolvedValue(mockColabUp);
  vi.spyOn(client, 'colabSessionUrl').mockResolvedValue(mockColabUrl);
  vi.spyOn(client, 'colabStop').mockResolvedValue(mockColabStop);
  vi.spyOn(client, 'listArtifacts').mockResolvedValue(mockArtifacts);
  vi.spyOn(client, 'listCheckpoints').mockResolvedValue(mockCheckpoints);
  vi.spyOn(client, 'deleteCheckpoint').mockResolvedValue(undefined);
  vi.spyOn(client, 'verifyArtifact').mockResolvedValue(mockVerifyResponse);
  vi.spyOn(client, 'compareCerts').mockResolvedValue(mockCompareResponse);
  vi.spyOn(client, 'createArtifactTicket').mockResolvedValue(mockTicket);
  vi.spyOn(client, 'getHistory').mockResolvedValue(mockHistory);
  vi.spyOn(client, 'getHistoryCsv').mockResolvedValue('job_id,n\njob_1,1000000000\n');

  for (const [key, val] of Object.entries(overrides)) {
    const method = key as keyof CockpitApiClient;
    Object.assign(client, { [method]: val });
  }

  return client;
}

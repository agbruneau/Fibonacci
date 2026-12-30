import type { ColabGPUTier, ColabProfileID, EngineDiscoveryDTO, JobDTO, TargetID } from '../types/api';
import { formatUint64Grouped, parseIndexBigInt } from './bigint';

export const MERKLE_CHUNK_OPTIONS = ['16M', '0', '1M', '2M', '4M', '8M', '32M', '64M'] as const;

export const RATE_VERSION = '2026-12-23' as const;

export const UNMEASURED_COLAB_TIERS: ReadonlySet<ColabGPUTier> = new Set<ColabGPUTier>([
  'T4',
  'G4',
  'H100',
  'none',
]);

export interface ColabProfileSpec {
  readonly id: ColabProfileID;
  readonly label: string;
  readonly gpuTier: ColabGPUTier;
  readonly vramLabel: string;
  readonly measured: boolean;
  readonly suggestedBurnRate: number;
}

export const COLAB_PROFILES: readonly ColabProfileSpec[] = [
  { id: 'T4', label: 'NVIDIA T4', gpuTier: 'T4', vramLabel: '16 Go VRAM', measured: false, suggestedBurnRate: 1.96 },
  { id: 'L4', label: 'NVIDIA L4', gpuTier: 'L4', vramLabel: '24 Go VRAM', measured: true, suggestedBurnRate: 3.09 },
  { id: 'A100-40', label: 'NVIDIA A100 40 Go', gpuTier: 'A100', vramLabel: '40 Go VRAM', measured: true, suggestedBurnRate: 13.10 },
  { id: 'A100-80', label: 'NVIDIA A100 80 Go', gpuTier: 'A100', vramLabel: '80 Go VRAM', measured: true, suggestedBurnRate: 13.10 },
  { id: 'H100-80', label: 'NVIDIA H100 80 Go', gpuTier: 'H100', vramLabel: '80 Go VRAM', measured: false, suggestedBurnRate: 25.0 },
  { id: 'G4-96', label: 'NVIDIA G4 96 Go', gpuTier: 'G4', vramLabel: '96 Go VRAM', measured: false, suggestedBurnRate: 18.0 },
  { id: 'CPU', label: 'Colab CPU', gpuTier: 'none', vramLabel: 'CPU uniquement', measured: false, suggestedBurnRate: 0.1 },
];

export function isColabTarget(targetId: TargetID): boolean {
  return targetId.startsWith('colab:');
}

export function isStreamingProgressTarget(targetId: string): boolean {
  return (
    targetId.startsWith('cpu:') ||
    targetId.startsWith('gpu:') ||
    targetId.startsWith('colab:')
  );
}

export const COMPACT_NTT_MEMORY_THRESHOLD_BYTES = 48n * 1024n * 1024n * 1024n;

export function parseMemoryLimitBytes(raw: string): bigint | null {
  const trimmed = raw.trim();
  const match = /^([1-9][0-9]*)([kKmMgGtT]?)$/.exec(trimmed);
  if (!match || !match[1]) {
    return null;
  }
  const value = BigInt(match[1]);
  const unit = (match[2] ?? '').toUpperCase();
  if (unit === 'K') {
    return value * 1024n;
  }
  if (unit === 'M') {
    return value * 1024n * 1024n;
  }
  if (unit === 'G') {
    return value * 1024n * 1024n * 1024n;
  }
  if (unit === 'T') {
    return value * 1024n * 1024n * 1024n * 1024n;
  }
  return value;
}

export function isCompactNTTMemoryLimit(raw: string): boolean {
  const bytes = parseMemoryLimitBytes(raw);
  return bytes !== null && bytes > 0n && bytes < COMPACT_NTT_MEMORY_THRESHOLD_BYTES;
}

export function validateMemoryLimit(raw: string): string | null {
  const trimmed = raw.trim();
  if (trimmed === '') {
    return null;
  }
  if (parseMemoryLimitBytes(trimmed) === null) {
    return 'Format requis par fibcalc : <entier>[K|M|G|T] ou octets nus (ex. 8G, 512M — sans GiB, MB ni décimales).';
  }
  return null;
}

export function validateCPUThreshold(raw: string, min: -1 | 0, flagName: string): string | null {
  const trimmed = raw.trim();
  if (trimmed === '') {
    return null;
  }
  if (!/^-?[0-9]+$/.test(trimmed)) {
    return `${flagName} doit être un entier (≥ ${min}).`;
  }
  const val = Number(trimmed);
  if (!Number.isSafeInteger(val) || val < min) {
    return min === 0
      ? `${flagName} doit être ≥ 0 (0 = auto, négatif rejeté par fibcalc).`
      : `${flagName} doit être ≥ -1 (0 = auto, -1 = désactivé).`;
  }
  return null;
}

export function validateMerkleChunk(raw: string): string | null {
  const trimmed = raw.trim();
  if (trimmed === '0') {
    return null;
  }
  const match = /^([0-9]+)M$/.exec(trimmed);
  if (!match || !match[1]) {
    return 'Valeurs autorisées : 0 ou 1M..64M (défaut synchronisé 16M).';
  }
  const mb = Number(match[1]);
  if (mb < 1 || mb > 64 || (mb & (mb - 1)) !== 0) {
    return 'La taille de bloc Merkle doit être 0 ou une puissance de 2 entre 1M et 64M.';
  }
  return null;
}

export type EngineAvailability = 'loading' | 'ready' | 'unbuilt' | 'missing';

export function getEngineAvailability(
  engine: EngineDiscoveryDTO | undefined | null,
): EngineAvailability {
  if (!engine) {
    return 'loading';
  }
  if (!engine.present) {
    return 'missing';
  }
  if (engine.ready ?? engine.binaries.some((b) => b.exists)) {
    return 'ready';
  }
  return 'unbuilt';
}

export function formatJobInputSpec(
  job: Pick<JobDTO, 'n' | 'list' | 'range'>,
  mode: 'plain' | 'label' | 'short' = 'plain',
): string {
  const listVal = job.list?.trim() ?? '';
  if (listVal !== '') {
    if (mode === 'label') {
      return `Liste : ${listVal}`;
    }
    if (mode === 'short') {
      return `list:${listVal}`;
    }
    return listVal;
  }
  const rangeVal = job.range?.trim() ?? '';
  if (rangeVal !== '') {
    if (mode === 'label') {
      return `Plage : ${rangeVal}`;
    }
    if (mode === 'short') {
      return `range:${rangeVal}`;
    }
    return rangeVal;
  }
  if (mode === 'label') {
    return `N = ${formatUint64Grouped(job.n)}`;
  }
  if (mode === 'short') {
    return `N=${job.n}`;
  }
  return formatUint64Grouped(job.n);
}

export function validateIndexList(raw: string): { ok: true; items: string[] } | { ok: false; error: string } {
  const trimmed = raw.trim();
  if (trimmed === '') {
    return { ok: false, error: 'Saisissez au moins un indice séparé par des virgules (ex. 1000,100000,1M).' };
  }
  const rawParts = trimmed.split(',');
  const canonical: string[] = [];
  const seen = new Set<string>();
  for (const rawPart of rawParts) {
    const part = rawPart.trim();
    if (part === '') {
      return {
        ok: false,
        error: 'Élément vide dans la liste (virgule superflue ou consécutive interdite).',
      };
    }
    const parsed = parseIndexBigInt(part);
    if (!parsed.ok) {
      return { ok: false, error: `Élément « ${part} » invalide : ${parsed.error}` };
    }
    if (seen.has(parsed.canonical)) {
      return { ok: false, error: `Indice dupliqué « ${parsed.canonical} » interdit par fibcalc.` };
    }
    seen.add(parsed.canonical);
    canonical.push(parsed.canonical);
  }
  return { ok: true, items: canonical };
}

export function validateIndexRange(
  raw: string,
): { ok: true; start: bigint; end: bigint; count: bigint; canonical: string } | { ok: false; error: string } {
  const match = /^([^.]+)\.\.([^.]+)$/.exec(raw.trim());
  if (!match || !match[1] || !match[2]) {
    return { ok: false, error: 'Format de plage requis : A..B (ex. 90..100).' };
  }
  const start = parseIndexBigInt(match[1]);
  if (!start.ok) {
    return { ok: false, error: `Borne de début invalide : ${start.error}` };
  }
  const end = parseIndexBigInt(match[2]);
  if (!end.ok) {
    return { ok: false, error: `Borne de fin invalide : ${end.error}` };
  }
  if (start.value > end.value) {
    return { ok: false, error: 'La borne de début doit être inférieure ou égale à la borne de fin.' };
  }
  const count = end.value - start.value + 1n;
  return {
    ok: true,
    start: start.value,
    end: end.value,
    count,
    canonical: `${start.canonical}..${end.canonical}`,
  };
}

export interface ColabBudgetValidation {
  valid: boolean;
  error: string | null;
  needsBurnRate: boolean;
}

export function validateColabBudget(params: {
  gpuTier: ColabGPUTier;
  maxCu: number;
  burnRate: number | undefined;
  allowUnmeasured: boolean;
}): ColabBudgetValidation {
  if (!Number.isFinite(params.maxCu) || params.maxCu <= 0 || params.maxCu > 50) {
    return {
      valid: false,
      error: '--max-cu doit être strictement compris dans (0, 50.0] (défaut 10.0, probe 1.0).',
      needsBurnRate: false,
    };
  }
  const isUnmeasured = UNMEASURED_COLAB_TIERS.has(params.gpuTier);
  const missingBurnRate = params.burnRate === undefined || !Number.isFinite(params.burnRate) || params.burnRate <= 0;
  if (isUnmeasured && missingBurnRate && !params.allowUnmeasured) {
    return {
      valid: false,
      error: `Le tier ${params.gpuTier} exige un --burn-rate > 0 (ou --allow-unmeasured explicite).`,
      needsBurnRate: true,
    };
  }
  return { valid: true, error: null, needsBurnRate: isUnmeasured };
}

export const MAX_SSH_USD = 100.0;
export const MAX_SSH_TIMEOUT_SEC = 43_200;

export interface SSHBudgetValidation {
  valid: boolean;
  error: string | null;
  estimatedWorstCaseUsd: number | null;
}

const SSH_HOST_RE = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,252}$/;
const SSH_IPV6_RE = /^[0-9a-fA-F:]+$/;
const SSH_USER_RE = /^[a-z_][a-z0-9_-]{0,31}$/;

export function validateSSHBudget(params: {
  sshHost: string;
  sshPort: number;
  sshUser: string;
  sshKey: string;
  sshKnownHosts?: string;
  remoteWorkDir?: string;
  hourlyRateUsd: number | undefined;
  maxUsd: number;
  timeoutSec: number;
}): SSHBudgetValidation {
  const host = params.sshHost.trim();
  if (
    !host ||
    host.startsWith('-') ||
    host.includes('%') ||
    /\s/.test(host) ||
    (!SSH_HOST_RE.test(host) && !SSH_IPV6_RE.test(host))
  ) {
    return {
      valid: false,
      error: '--ssh-host invalide (nom d’hôte ou IP sans préfixe "-" ni espace).',
      estimatedWorstCaseUsd: null,
    };
  }
  if (!Number.isInteger(params.sshPort) || params.sshPort < 1 || params.sshPort > 65535) {
    return {
      valid: false,
      error: '--ssh-port doit être un entier compris entre 1 et 65535.',
      estimatedWorstCaseUsd: null,
    };
  }
  if (!SSH_USER_RE.test(params.sshUser.trim())) {
    return {
      valid: false,
      error: '--ssh-user doit correspondre à ^[a-z_][a-z0-9_-]{0,31}$.',
      estimatedWorstCaseUsd: null,
    };
  }
  const key = params.sshKey.trim();
  if (!key || key.startsWith('-') || (!key.startsWith('/') && !/^[A-Za-z]:[\\/]/.test(key))) {
    return {
      valid: false,
      error: '--ssh-key doit être un chemin absolu ne commençant pas par "-".',
      estimatedWorstCaseUsd: null,
    };
  }
  const knownHosts = (params.sshKnownHosts ?? '').trim();
  if (
    knownHosts &&
    (knownHosts.startsWith('-') ||
      (!knownHosts.startsWith('/') && !/^[A-Za-z]:[\\/]/.test(knownHosts)))
  ) {
    return {
      valid: false,
      error: '--ssh-known-hosts doit être un chemin absolu ne commençant pas par "-".',
      estimatedWorstCaseUsd: null,
    };
  }
  const workDir = (params.remoteWorkDir ?? '').trim();
  if (workDir) {
    const low = workDir.replace(/\/+$/, '').toLowerCase();
    if (
      workDir.startsWith('-') ||
      !workDir.startsWith('/') ||
      workDir.includes('..') ||
      /\s/.test(workDir) ||
      low === '' ||
      low === '/tmp' ||
      low === '/mnt/g' ||
      low.startsWith('/mnt/g/') ||
      low === '/content/drive' ||
      low.startsWith('/content/drive/')
    ) {
      return {
        valid: false,
        error: '--remote-work-dir doit être un chemin POSIX absolu valide hors /tmp, /mnt/g et Google Drive.',
        estimatedWorstCaseUsd: null,
      };
    }
  }
  if (
    params.hourlyRateUsd === undefined ||
    !Number.isFinite(params.hourlyRateUsd) ||
    params.hourlyRateUsd <= 0
  ) {
    return {
      valid: false,
      error: '--hourly-rate-usd est obligatoire et strictement supérieur à 0 USD/h.',
      estimatedWorstCaseUsd: null,
    };
  }
  if (!Number.isFinite(params.maxUsd) || params.maxUsd <= 0 || params.maxUsd > MAX_SSH_USD) {
    return {
      valid: false,
      error: `--max-usd doit être strictement compris dans (0, ${MAX_SSH_USD.toFixed(2)}] USD.`,
      estimatedWorstCaseUsd: null,
    };
  }
  if (!Number.isFinite(params.timeoutSec) || params.timeoutSec <= 0 || params.timeoutSec > MAX_SSH_TIMEOUT_SEC) {
    return {
      valid: false,
      error: `--timeout en mode SSH doit être dans (0, ${MAX_SSH_TIMEOUT_SEC}] s (≤ 12 h).`,
      estimatedWorstCaseUsd: null,
    };
  }

  const estimatedWorstCaseUsd = params.hourlyRateUsd * ((params.timeoutSec + 45) / 3600);
  if (estimatedWorstCaseUsd > params.maxUsd) {
    return {
      valid: false,
      error: `Pire cas estimé (${estimatedWorstCaseUsd.toFixed(2)} USD) supérieur au plafond --max-usd (${params.maxUsd.toFixed(2)} USD).`,
      estimatedWorstCaseUsd,
    };
  }
  return { valid: true, error: null, estimatedWorstCaseUsd };
}

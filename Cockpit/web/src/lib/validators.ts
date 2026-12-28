import type { ColabGPUTier, ColabProfileID, TargetID } from '../types/api';
import { parseIndexBigInt } from './bigint';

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
  return targetId === 'gpu:cpu' || targetId === 'gpu:cuda';
}

export function validateMemoryLimit(raw: string): string | null {
  const trimmed = raw.trim();
  if (trimmed === '') {
    return null;
  }
  if (!/^[1-9][0-9]*[KMGT]$/.test(trimmed)) {
    return 'Format requis par fibcalc : <entier>[K|M|G|T] (ex. 8G, 512M — sans GiB, MB ni décimales).';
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

export function validateIndexList(raw: string): { ok: true; items: string[] } | { ok: false; error: string } {
  const parts = raw
    .split(',')
    .map((p) => p.trim())
    .filter((p) => p.length > 0);
  if (parts.length === 0) {
    return { ok: false, error: 'Saisissez au moins un indice séparé par des virgules (ex. 1000,100000,1M).' };
  }
  const canonical: string[] = [];
  for (const part of parts) {
    const parsed = parseIndexBigInt(part);
    if (!parsed.ok) {
      return { ok: false, error: `Élément « ${part} » invalide : ${parsed.error}` };
    }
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

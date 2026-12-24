/**
 * Strict BigInt utilities for Fibonacci indices up to 2,500,000,000,000,000,000 (2.5e18)
 * and all uint64 decimal-string DTO fields. Never uses Number() on uint64 values.
 */

export const MAX_FIB_INDEX = 2_500_000_000_000_000_000n;

// Fixed-point 18-decimal constants for O(1) BigInt telemetry without precision loss:
// log2(phi)   = 0.69424191363061730173879...
// log10(phi)  = 0.20898764024997873376927...
// log2(sqrt5) = 1.16096404744368117393515...
// log10(sqrt5)= 0.34948500216800940239313...
const SCALE_18 = 1_000_000_000_000_000_000n;
const LOG2_PHI_18 = 694_241_913_630_617_302n;
const LOG10_PHI_18 = 208_987_640_249_978_734n;
const LOG2_SQRT5_18 = 1_160_964_047_443_681_174n;
const LOG10_SQRT5_18 = 349_485_002_168_009_402n;

const FIBC_HEADER_BYTES = 64n;

const SUFFIX_MULTIPLIERS: Readonly<Record<string, bigint>> = {
  K: 1_000n,
  M: 1_000_000n,
  B: 1_000_000_000n,
  G: 1_000_000_000n,
  T: 1_000_000_000_000n,
};

export interface IndexPreset {
  readonly label: string;
  readonly raw: string;
  readonly value: bigint;
}

export const INDEX_PRESETS: readonly IndexPreset[] = [
  { label: '1M', raw: '1000000', value: 1_000_000n },
  { label: '100M', raw: '100000000', value: 100_000_000n },
  { label: '1B', raw: '1000000000', value: 1_000_000_000n },
  { label: '10B', raw: '10000000000', value: 10_000_000_000n },
  { label: '100B', raw: '100000000000', value: 100_000_000_000n },
  { label: '500B', raw: '500000000000', value: 500_000_000_000n },
  { label: '1T', raw: '1000000000000', value: 1_000_000_000_000n },
];

export type ParseIndexResult =
  | { ok: true; value: bigint; canonical: string }
  | { ok: false; error: string };

export function parseIndexBigInt(raw: string): ParseIndexResult {
  const cleaned = raw.trim().replaceAll('_', '').replaceAll(' ', '');
  if (cleaned.length === 0) {
    return { ok: false, error: "L'indice N est requis." };
  }
  if (cleaned.startsWith('-')) {
    return { ok: false, error: "L'indice N doit être positif ou nul (≥ 0)." };
  }

  const match = /^([0-9]+)([KMBGTkmbgt])?$/.exec(cleaned);
  if (!match) {
    return {
      ok: false,
      error: 'Format invalide : saisissez un entier décimal ou un suffixe K, M, B, G ou T.',
    };
  }

  const digits = match[1];
  if (!digits) {
    return { ok: false, error: 'Format numérique invalide.' };
  }
  const suffix = match[2]?.toUpperCase();

  let value: bigint;
  try {
    value = BigInt(digits);
  } catch {
    return { ok: false, error: 'Entier non analysable.' };
  }

  if (suffix) {
    const mult = SUFFIX_MULTIPLIERS[suffix];
    if (!mult) {
      return { ok: false, error: `Suffixe inconnu : ${suffix}.` };
    }
    value *= mult;
  }

  if (value > MAX_FIB_INDEX) {
    return {
      ok: false,
      error: `Indice hors borne : maximum autorisé ${formatBigIntGrouped(MAX_FIB_INDEX)} (2,5e18).`,
    };
  }

  return { ok: true, value, canonical: value.toString() };
}

export function parseUint64(raw: string | bigint | undefined): bigint {
  if (typeof raw === 'bigint') {
    return raw < 0n ? 0n : raw;
  }
  if (!raw) {
    return 0n;
  }
  const trimmed = raw.trim();
  if (!/^[0-9]+$/.test(trimmed)) {
    return 0n;
  }
  return BigInt(trimmed);
}

export interface EstimatedFibMetrics {
  bitlen: bigint;
  limbs: bigint;
  fibcBytes: bigint;
  decimalDigitsApprox: bigint;
}

export function estimateFibonacciMetrics(n: bigint): EstimatedFibMetrics {
  if (n <= 0n) {
    return { bitlen: 0n, limbs: 0n, fibcBytes: FIBC_HEADER_BYTES, decimalDigitsApprox: 1n };
  }
  if (n === 1n || n === 2n) {
    return { bitlen: 1n, limbs: 1n, fibcBytes: FIBC_HEADER_BYTES + 8n, decimalDigitsApprox: 1n };
  }

  const bitScaled = n * LOG2_PHI_18 - LOG2_SQRT5_18;
  const bitlen = bitScaled <= 0n ? 1n : bitScaled / SCALE_18 + 1n;
  const limbs = (bitlen + 63n) / 64n;
  const fibcBytes = FIBC_HEADER_BYTES + limbs * 8n;

  const decScaled = n * LOG10_PHI_18 - LOG10_SQRT5_18;
  const decimalDigitsApprox = decScaled <= 0n ? 1n : decScaled / SCALE_18 + 1n;

  return { bitlen, limbs, fibcBytes, decimalDigitsApprox };
}

export function formatBigIntGrouped(value: bigint): string {
  const negative = value < 0n;
  const digits = (negative ? -value : value).toString();
  const grouped = digits.replace(/\B(?=(\d{3})+(?!\d))/g, '\u202f');
  return negative ? `-${grouped}` : grouped;
}

export function formatUint64Grouped(raw: string | bigint | undefined): string {
  if (raw === undefined || raw === '') {
    return '—';
  }
  return formatBigIntGrouped(parseUint64(raw));
}

export function formatCompactIndex(value: bigint): string {
  if (value >= 1_000_000_000_000n && value % 1_000_000_000_000n === 0n) {
    return `${(value / 1_000_000_000_000n).toString()}T`;
  }
  if (value >= 1_000_000_000n && value % 1_000_000_000n === 0n) {
    return `${(value / 1_000_000_000n).toString()}B`;
  }
  if (value >= 1_000_000n && value % 1_000_000n === 0n) {
    return `${(value / 1_000_000n).toString()}M`;
  }
  if (value >= 1_000n && value % 1_000n === 0n) {
    return `${(value / 1_000n).toString()}K`;
  }
  return formatBigIntGrouped(value);
}

const BYTE_UNITS: readonly { label: string; factor: bigint }[] = [
  { label: 'Tio', factor: 1_099_511_627_776n },
  { label: 'Gio', factor: 1_073_741_824n },
  { label: 'Mio', factor: 1_048_576n },
  { label: 'Kio', factor: 1_024n },
];

export function formatBytes(raw: string | bigint | undefined): string {
  if (raw === undefined || raw === '') {
    return '—';
  }
  const bytes = parseUint64(raw);
  for (const unit of BYTE_UNITS) {
    if (bytes >= unit.factor) {
      const whole = bytes / unit.factor;
      const frac = ((bytes % unit.factor) * 100n) / unit.factor;
      const fracStr = frac.toString().padStart(2, '0');
      return `${formatBigIntGrouped(whole)},${fracStr} ${unit.label}`;
    }
  }
  return `${formatBigIntGrouped(bytes)} o`;
}

export function formatDurationMs(raw: string | bigint | undefined): string {
  if (raw === undefined || raw === '') {
    return '—';
  }
  const ms = parseUint64(raw);
  if (ms < 1_000n) {
    return `${ms.toString()} ms`;
  }
  if (ms < 60_000n) {
    const sec = ms / 1_000n;
    const rem = (ms % 1_000n) / 10n;
    return `${sec.toString()},${rem.toString().padStart(2, '0')} s`;
  }
  if (ms < 3_600_000n) {
    const min = ms / 60_000n;
    const sec = (ms % 60_000n) / 1_000n;
    return `${min.toString()} min ${sec.toString().padStart(2, '0')} s`;
  }
  const hrs = ms / 3_600_000n;
  const min = (ms % 3_600_000n) / 60_000n;
  return `${hrs.toString()} h ${min.toString().padStart(2, '0')} min`;
}

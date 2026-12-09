const KIO = 1024n;
const MIO = KIO * 1024n;
const GIO = MIO * 1024n;
const TIO = GIO * 1024n;

function toNonNegativeBigInt(value: string | bigint): bigint {
  if (typeof value === "bigint") {
    return value < 0n ? 0n : value;
  }
  const trimmed = value.trim();
  if (!/^[0-9]+$/.test(trimmed)) {
    return 0n;
  }
  return BigInt(trimmed);
}

function formatScaledUnit(value: bigint, unitBytes: bigint, suffix: string): string {
  const tenths = (value * 10n + unitBytes / 2n) / unitBytes;
  const whole = tenths / 10n;
  const frac = tenths % 10n;
  return `${whole.toString()}.${frac.toString()} ${suffix}`;
}

export function formatBytesIEC(bytes: string | bigint): string {
  const value = toNonNegativeBigInt(bytes);
  if (value < KIO) {
    return `${value.toString()} o`;
  }
  if (value < MIO) {
    return formatScaledUnit(value, KIO, "Kio");
  }
  if (value < GIO) {
    return formatScaledUnit(value, MIO, "Mio");
  }
  if (value < TIO) {
    return formatScaledUnit(value, GIO, "Gio");
  }
  return formatScaledUnit(value, TIO, "Tio");
}

export function formatUint64Grouped(n: string): string {
  const trimmed = n.trim();
  if (!/^[0-9]+$/.test(trimmed)) {
    return trimmed;
  }
  const normalized = trimmed.replace(/^0+(?=[0-9])/, "");
  const parts: string[] = [];
  for (let i = normalized.length; i > 0; i -= 3) {
    const start = Math.max(0, i - 3);
    parts.unshift(normalized.slice(start, i));
  }
  return parts.join(" ");
}

export function formatDurationMs(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || !Number.isFinite(ms)) {
    return "—";
  }
  if (ms < 0) {
    return "0.0 ms";
  }
  if (ms < 1) {
    return `${ms.toFixed(2)} ms`;
  }
  if (ms < 1000) {
    return `${ms.toFixed(1)} ms`;
  }
  if (ms < 60_000) {
    return `${(ms / 1000).toFixed(2)} s`;
  }
  const minutes = Math.floor(ms / 60_000);
  const seconds = (ms % 60_000) / 1000;
  return `${minutes}m ${seconds.toFixed(1)}s`;
}

export interface DecimalPreviewResult {
  preview: string;
  truncated: boolean;
  totalDigits: number;
}

export function truncateDecimalPreview(
  dec: string,
  limit = 500,
): DecimalPreviewResult {
  const totalDigits = dec.length;
  if (totalDigits <= limit) {
    return {
      preview: dec,
      truncated: false,
      totalDigits,
    };
  }
  return {
    preview: dec.slice(0, limit),
    truncated: true,
    totalDigits,
  };
}

export function estimateFibcBytes(nStr: string): bigint {
  const n = toNonNegativeBigInt(nStr);
  if (n === 0n) {
    return 24n;
  }
  return (n * 868n) / 10_000n + 24n;
}

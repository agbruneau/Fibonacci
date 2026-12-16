import type { BenchmarkCampaignResult, TargetID } from "../types/api";
import { formatUint64Grouped } from "./format";

export interface LogLogSlopePoint {
  n: string | number;
  ms: number | null;
}

export interface LogLogSlopeResult {
  slope: number;
  intercept: number;
  rSquared: number;
  pointCount: number;
}

export type ReferenceSlopeId = "nlogn" | "karatsuba" | "quadratic";

export interface ReferenceSlopeCurve {
  id: ReferenceSlopeId;
  label: string;
  points: Array<{ logX: number; logY: number }>;
}

const LOG2_3 = Math.log2(3); // ~1.5849625 (Karatsuba)
const LOG2_PHI = Math.log2((1 + Math.sqrt(5)) / 2); // ~0.6942419

export function isColabOrHybridTarget(id: string): boolean {
  return (
    id.startsWith("fibgpu:colab:") ||
    id.startsWith("fibcpugpu:colab:") ||
    id === "fibcpugpu:hybrid"
  );
}

export const TARGET_SHORT_LABELS: Readonly<Partial<Record<TargetID, string>>> = {
  "fibcpu:fast": "Go Fast Doubling",
  "fibcpu:matrix": "Go Matrice 2×2",
  "fibcpu:fft": "Go FFT",
  "fibcpu:all": "Go Multi-algo",
  "fibcpu:gmp": "Go + GMP",
  "poly:go": "Go Takahashi",
  "poly:rust": "Rust NTT",
  "poly:ts": "TS BigInt",
  "poly:py": "Python Karatsuba",
  "fibgpu:cpu-flint": "FLINT CPU",
  "fibgpu:cuda-ntt": "CUDA NTT",
  "fibgpu:cuda-cufft": "CUDA cuFFT FP64",
  "fibgpu:colab:cpu-flint": "Colab FLINT CPU",
  "fibgpu:colab:cuda-ntt": "Colab CUDA NTT",
  "fibgpu:colab:cuda-cufft": "Colab CUDA cuFFT FP64",
  "fibcpugpu:cpu": "FibCPUGPU CPU",
  "fibcpugpu:cuda": "FibCPUGPU CUDA",
  "fibcpugpu:colab:cpu": "FibCPUGPU Colab CPU",
  "fibcpugpu:colab:cuda": "FibCPUGPU Colab CUDA",
  "fibcpugpu:hybrid": "FibCPUGPU Hybride J5",
};

/**
 * Calcule l'exposant empirique α̂ par régression linéaire (moindres carrés ordinaires)
 * sur log10(ms) en fonction de log10(N). Retourne null si moins de 2 paliers valides distincts.
 */
export function computeLogLogSlope(
  points: readonly LogLogSlopePoint[],
): LogLogSlopeResult | null {
  const valid: Array<{ x: number; y: number }> = [];
  for (const pt of points) {
    if (pt.ms === null || !Number.isFinite(pt.ms) || pt.ms <= 0) {
      continue;
    }
    const nVal = typeof pt.n === "number" ? pt.n : Number(pt.n);
    if (!Number.isFinite(nVal) || nVal <= 0) {
      continue;
    }
    valid.push({ x: Math.log10(nVal), y: Math.log10(pt.ms) });
  }

  if (valid.length < 2) {
    return null;
  }

  let sumX = 0;
  let sumY = 0;
  for (const pt of valid) {
    sumX += pt.x;
    sumY += pt.y;
  }
  const meanX = sumX / valid.length;
  const meanY = sumY / valid.length;

  let sxx = 0;
  let sxy = 0;
  let syy = 0;
  for (const pt of valid) {
    const dx = pt.x - meanX;
    const dy = pt.y - meanY;
    sxx += dx * dx;
    sxy += dx * dy;
    syy += dy * dy;
  }

  if (sxx <= 1e-12) {
    return null;
  }

  const slope = sxy / sxx;
  const intercept = meanY - slope * meanX;
  const rSquared =
    syy <= 1e-12 ? 1 : Math.max(0, Math.min(1, (sxy * sxy) / (sxx * syy)));

  return {
    slope,
    intercept,
    rSquared,
    pointCount: valid.length,
  };
}

export function formatEmpiricalExponent(
  result: LogLogSlopeResult | null,
): string {
  if (!result || !Number.isFinite(result.slope)) {
    return "—";
  }
  return `α̂ = ${result.slope.toFixed(2)}`;
}

/**
 * Construit les courbes asymptotiques de référence O(n log n), O(n^1.585) et O(n²),
 * ancrées sur le point (anchorN, anchorMs) en coordonnées log10.
 */
export function buildAsymptoticReferenceCurves(
  anchorN: number,
  anchorMs: number,
  minLogX: number,
  maxLogX: number,
  sampleCount = 24,
): ReferenceSlopeCurve[] {
  if (
    !Number.isFinite(anchorN) ||
    anchorN <= 1 ||
    !Number.isFinite(anchorMs) ||
    anchorMs <= 0 ||
    !Number.isFinite(minLogX) ||
    !Number.isFinite(maxLogX) ||
    maxLogX <= minLogX
  ) {
    return [];
  }

  const steps = Math.max(2, sampleCount);
  const anchorNLogN = anchorN * Math.log2(Math.max(2, anchorN));

  const nlognPts: Array<{ logX: number; logY: number }> = [];
  const karatsubaPts: Array<{ logX: number; logY: number }> = [];
  const quadraticPts: Array<{ logX: number; logY: number }> = [];

  for (let i = 0; i <= steps; i += 1) {
    const lx = minLogX + ((maxLogX - minLogX) * i) / steps;
    const nVal = 10 ** lx;
    const ratio = nVal / anchorN;

    const msNlogN =
      anchorMs * ((nVal * Math.log2(Math.max(2, nVal))) / anchorNLogN);
    const msKaratsuba = anchorMs * ratio ** LOG2_3;
    const msQuadratic = anchorMs * ratio * ratio;

    nlognPts.push({ logX: lx, logY: Math.log10(Math.max(0.01, msNlogN)) });
    karatsubaPts.push({
      logX: lx,
      logY: Math.log10(Math.max(0.01, msKaratsuba)),
    });
    quadraticPts.push({
      logX: lx,
      logY: Math.log10(Math.max(0.01, msQuadratic)),
    });
  }

  return [
    { id: "nlogn", label: "O(n log n)", points: nlognPts },
    { id: "karatsuba", label: "O(n^1.585)", points: karatsubaPts },
    { id: "quadratic", label: "O(n²)", points: quadraticPts },
  ];
}

export function formatCompactScale(nStr: string): string {
  const trimmed = nStr.trim();
  if (!/^[0-9]+$/.test(trimmed)) {
    return trimmed;
  }
  const value = BigInt(trimmed);
  if (value >= 1_000_000_000n && value % 1_000_000_000n === 0n) {
    return `${(value / 1_000_000_000n).toString()}B`;
  }
  if (value >= 1_000_000n && value % 1_000_000n === 0n) {
    return `${(value / 1_000_000n).toString()}M`;
  }
  if (value >= 1_000n && value % 1_000n === 0n) {
    return `${(value / 1_000n).toString()}K`;
  }
  return formatUint64Grouped(trimmed);
}

function formatUtcTimestamp(iso?: string): string | null {
  if (!iso) {
    return null;
  }
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return null;
  }
  const yyyy = d.getUTCFullYear();
  const mm = String(d.getUTCMonth() + 1).padStart(2, "0");
  const dd = String(d.getUTCDate()).padStart(2, "0");
  const hh = String(d.getUTCHours()).padStart(2, "0");
  const min = String(d.getUTCMinutes()).padStart(2, "0");
  return `${yyyy}-${mm}-${dd} ${hh}:${min}`;
}

export function formatCampaignBaseLabel(
  campaign: BenchmarkCampaignResult,
): string {
  const parts: string[] = [];
  const ts = formatUtcTimestamp(campaign.created_at);
  if (ts) {
    parts.push(ts);
  }

  const parsedScales = campaign.scales
    .map((s) => s.n.trim())
    .filter((s) => /^[0-9]+$/.test(s))
    .toSorted((a, b) => {
      const ba = BigInt(a);
      const bb = BigInt(b);
      return ba < bb ? -1 : ba > bb ? 1 : 0;
    });

  if (parsedScales.length === 1) {
    parts.push(formatCompactScale(parsedScales[0]!));
  } else if (parsedScales.length > 1) {
    parts.push(
      `${formatCompactScale(parsedScales[0]!)}..${formatCompactScale(parsedScales[parsedScales.length - 1]!)}`,
    );
  }

  const targetIds = new Set<string>();
  for (const sc of campaign.scales) {
    for (const entry of sc.entries) {
      targetIds.add(entry.target_id);
    }
  }
  const count = targetIds.size;
  parts.push(`${count} cible${count > 1 ? "s" : ""}`);

  return parts.join(" · ");
}

/**
 * Formate les libellés humains des campagnes A/B (`YYYY-MM-DD HH:MM · 1M..1B · 4 cibles`)
 * et ajoute le suffixe d'ID court uniquement si le libellé est ambigu ou sans date.
 */
export function formatCampaignLabels(
  campaigns: readonly BenchmarkCampaignResult[],
): string[] {
  const bases = campaigns.map((c) => formatCampaignBaseLabel(c));
  const counts = new Map<string, number>();
  for (const base of bases) {
    counts.set(base, (counts.get(base) ?? 0) + 1);
  }
  return campaigns.map((c, idx) => {
    const base = bases[idx]!;
    const needsSuffix = (counts.get(base) ?? 0) > 1 || !c.created_at;
    return needsSuffix ? `${base} · ${c.job_id.slice(0, 8)}` : base;
  });
}

export function estimateFibonacciBitlen(nStr: string): number | null {
  const trimmed = nStr.trim();
  if (!/^[0-9]+$/.test(trimmed)) {
    return null;
  }
  const nVal = Number(trimmed);
  if (!Number.isFinite(nVal)) {
    return null;
  }
  if (nVal <= 0) return 0;
  if (nVal <= 2) return 1;
  return Math.max(1, Math.floor(nVal * LOG2_PHI - 0.5 * Math.log2(5) + 1));
}

export interface TableExportOptions {
  metric?: "compute_ms" | "wall_ms";
  hwFilter?: "all" | "local" | "colab";
  caption?: string;
  label?: string;
}

function filterEntryByHardware(
  targetId: TargetID,
  cuDelta: number,
  hwFilter: "all" | "local" | "colab",
): boolean {
  const isColab = isColabOrHybridTarget(targetId) || cuDelta > 0;
  if (hwFilter === "local") return !isColab;
  if (hwFilter === "colab") return isColab;
  return true;
}

function computeTargetSlopesMap(
  campaign: BenchmarkCampaignResult,
  metric: "compute_ms" | "wall_ms",
  hwFilter: "all" | "local" | "colab",
): Map<TargetID, LogLogSlopeResult | null> {
  const byTarget = new Map<TargetID, LogLogSlopePoint[]>();
  for (const sc of campaign.scales) {
    for (const entry of sc.entries) {
      if (!filterEntryByHardware(entry.target_id, entry.cu_delta, hwFilter)) {
        continue;
      }
      const list = byTarget.get(entry.target_id) ?? [];
      const ms =
        metric === "compute_ms"
          ? (entry.compute_ms?.median ?? null)
          : entry.wall_ms.median;
      list.push({ n: sc.n, ms });
      byTarget.set(entry.target_id, list);
    }
  }
  const result = new Map<TargetID, LogLogSlopeResult | null>();
  for (const [tid, pts] of byTarget.entries()) {
    result.set(tid, computeLogLogSlope(pts));
  }
  return result;
}

function escapeMarkdownCell(text: string): string {
  return text.replace(/\|/g, "\\|").replace(/\r?\n/g, " ");
}

export function escapeLatex(text: string): string {
  return text
    .replace(/\\/g, "\\textbackslash{}")
    .replace(/([&%$#_{}])/g, "\\$1")
    .replace(/~/g, "\\textasciitilde{}")
    .replace(/\^/g, "\\textasciicircum{}");
}

function formatMsNumber(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || !Number.isFinite(ms)) {
    return "—";
  }
  return ms < 1 ? ms.toFixed(2) : ms.toFixed(1);
}

/**
 * Formate une campagne benchmark en tableau Markdown GFM autonome.
 */
export function formatCampaignMarkdownTable(
  campaign: BenchmarkCampaignResult,
  options: TableExportOptions = {},
): string {
  const metric = options.metric ?? "compute_ms";
  const hwFilter = options.hwFilter ?? "all";
  const slopes = computeTargetSlopesMap(campaign, metric, hwFilter);

  const lines: string[] = [
    "| Palier N | Cible | Matériel | compute_ms médiane | wall_ms médiane | p95 (ms) | Exposant α̂ | CU |",
    "| ---: | :--- | :--- | ---: | ---: | ---: | ---: | ---: |",
  ];

  for (const sc of campaign.scales) {
    for (const entry of sc.entries) {
      if (!filterEntryByHardware(entry.target_id, entry.cu_delta, hwFilter)) {
        continue;
      }
      const hw = entry.cu_delta > 0 || isColabOrHybridTarget(entry.target_id)
        ? "Colab"
        : "Local";
      const p95 =
        metric === "compute_ms" && entry.compute_ms
          ? entry.compute_ms.p95
          : entry.wall_ms.p95;
      const slopeObj = slopes.get(entry.target_id) ?? null;
      const slopeStr = slopeObj ? slopeObj.slope.toFixed(2) : "—";

      lines.push(
        `| ${escapeMarkdownCell(formatUint64Grouped(sc.n))} | \`${escapeMarkdownCell(entry.target_id)}\` | ${hw} | ${formatMsNumber(entry.compute_ms?.median)} | ${formatMsNumber(entry.wall_ms.median)} | ${formatMsNumber(p95)} | ${slopeStr} | ${entry.cu_delta.toFixed(2)} |`,
      );
    }
  }

  return lines.join("\n");
}

/**
 * Formate une campagne benchmark en tableau LaTeX (style booktabs).
 */
export function formatCampaignLatexTable(
  campaign: BenchmarkCampaignResult,
  options: TableExportOptions = {},
): string {
  const metric = options.metric ?? "compute_ms";
  const hwFilter = options.hwFilter ?? "all";
  const slopes = computeTargetSlopesMap(campaign, metric, hwFilter);
  const caption =
    options.caption ??
    `Résultats expérimentaux — campagne ${campaign.job_id.slice(0, 12)} (${campaign.runs} mesures, ${campaign.warmup} chauffe)`;
  const label = options.label ?? "tab:fibonacci-benchmark";

  const rows: string[] = [];
  for (const sc of campaign.scales) {
    for (const entry of sc.entries) {
      if (!filterEntryByHardware(entry.target_id, entry.cu_delta, hwFilter)) {
        continue;
      }
      const hw = entry.cu_delta > 0 || isColabOrHybridTarget(entry.target_id)
        ? "Colab"
        : "Local";
      const p95 =
        metric === "compute_ms" && entry.compute_ms
          ? entry.compute_ms.p95
          : entry.wall_ms.p95;
      const slopeObj = slopes.get(entry.target_id) ?? null;
      const slopeStr = slopeObj ? slopeObj.slope.toFixed(2) : "--";
      const compStr =
        entry.compute_ms !== null && Number.isFinite(entry.compute_ms.median)
          ? formatMsNumber(entry.compute_ms.median)
          : "--";
      const wallStr = formatMsNumber(entry.wall_ms.median);
      const p95Str = formatMsNumber(p95);

      rows.push(
        `    ${escapeLatex(formatUint64Grouped(sc.n))} & \\texttt{${escapeLatex(entry.target_id)}} & ${hw} & ${compStr} & ${wallStr} & ${p95Str} & ${slopeStr} & ${entry.cu_delta.toFixed(2)} \\\\`,
      );
    }
  }

  return [
    "\\begin{table}[htbp]",
    "  \\centering",
    `  \\caption{${escapeLatex(caption)}}`,
    `  \\label{${escapeLatex(label)}}`,
    "  \\begin{tabular}{r l l r r r r r}",
    "    \\toprule",
    "    $N$ & Cible & Matériel & $\\mathrm{compute}_{\\mathrm{med}}$ (ms) & $\\mathrm{wall}_{\\mathrm{med}}$ (ms) & $p_{95}$ (ms) & $\\hat{\\alpha}$ & CU \\\\",
    "    \\midrule",
    ...rows,
    "    \\bottomrule",
    "  \\end{tabular}",
    "\\end{table}",
  ].join("\n");
}

const DEFAULT_SVG_TOKEN_FALLBACKS: Readonly<Record<string, string>> = {
  "--bg-void": "#05070B",
  "--bg-canvas": "#090C12",
  "--bg-surface": "#111622",
  "--bg-elevated": "#171E2E",
  "--bp-grid-major": "rgba(56, 189, 248, 0.14)",
  "--border-strong": "rgba(255, 255, 255, 0.22)",
  "--text-primary": "#F1F5F9",
  "--text-secondary": "#A3B1C6",
  "--text-muted": "#7D8EA8",
  "--accent-cpu": "#38BDF8",
  "--accent-poly": "#F59E0B",
  "--accent-gpu": "#A855F7",
  "--accent-gpu-text": "#C084FC",
  "--accent-emerald": "#10B981",
  "--accent-rose-text": "#FB7185",
  "--accent-colab": "#2DD4BF",
  "--font-sans": "Inter, 'Segoe UI', system-ui, sans-serif",
  "--font-mono": "'JetBrains Mono', Consolas, ui-monospace, monospace",
};

function resolveCssToken(
  tokenName: string,
  computedStyle: CSSStyleDeclaration | null,
): string {
  const fromDom = computedStyle?.getPropertyValue(tokenName).trim();
  if (fromDom) {
    return fromDom;
  }
  return DEFAULT_SVG_TOKEN_FALLBACKS[tokenName] ?? "#F1F5F9";
}

function replaceCssVars(
  raw: string,
  computedStyle: CSSStyleDeclaration | null,
): string {
  return raw.replace(/var\(\s*(--[a-zA-Z0-9-]+)\s*\)/g, (_match, name: string) =>
    resolveCssToken(name, computedStyle),
  );
}

/**
 * Sérialise un élément <svg> du DOM en document SVG autonome (styles & couleurs
 * personnalisées résolus, fond explicite) prêt pour diapositive ou article.
 */
export function serializeStandaloneSvg(
  svgEl: SVGSVGElement,
  options: { background?: string } = {},
): string {
  const clone = svgEl.cloneNode(true) as SVGSVGElement;
  clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
  clone.setAttribute("xmlns:xlink", "http://www.w3.org/1999/xlink");

  const computed =
    typeof window !== "undefined" && typeof window.getComputedStyle === "function"
      ? window.getComputedStyle(document.documentElement)
      : null;

  const bg = options.background ?? resolveCssToken("--bg-void", computed);
  const textPrimary = resolveCssToken("--text-primary", computed);
  const textSecondary = resolveCssToken("--text-secondary", computed);
  const fontSans = resolveCssToken("--font-sans", computed);
  const fontMono = resolveCssToken("--font-mono", computed);

  // Résoudre tous les attributs contenant var(--...)
  const allElements = [clone, ...Array.from(clone.querySelectorAll("*"))];
  const colorAttrs = ["fill", "stroke", "color", "stop-color", "font-family"];
  for (const el of allElements) {
    for (const attr of colorAttrs) {
      const val = el.getAttribute(attr);
      if (val && val.includes("var(")) {
        el.setAttribute(attr, replaceCssVars(val, computed));
      }
    }
  }

  // Injecter un <style> autonome pour les classes typographiques SVG
  const svgNs = "http://www.w3.org/2000/svg";
  const styleEl = document.createElementNS(svgNs, "style");
  styleEl.textContent = [
    `.chart-tick-label { font-family: ${fontMono}; font-size: 12px; fill: ${textSecondary}; }`,
    `.chart-axis-label { font-family: ${fontSans}; font-size: 12.5px; font-weight: 600; fill: ${textSecondary}; }`,
    `.chart-annotation-label { font-family: ${fontSans}; font-size: 12px; font-weight: 600; fill: ${textPrimary}; }`,
    `.chart-ref-label { font-family: ${fontMono}; font-size: 11.5px; font-weight: 600; fill: ${textSecondary}; }`,
    `.chart-row-label { font-family: ${fontMono}; font-size: 12px; font-weight: 500; fill: ${textPrimary}; }`,
  ].join("\n");

  const bgRect = document.createElementNS(svgNs, "rect");
  bgRect.setAttribute("x", "0");
  bgRect.setAttribute("y", "0");
  bgRect.setAttribute("width", "100%");
  bgRect.setAttribute("height", "100%");
  bgRect.setAttribute("fill", bg);

  const firstChild = clone.firstChild;
  clone.insertBefore(styleEl, firstChild);
  clone.insertBefore(bgRect, styleEl.nextSibling);

  const serializer = new XMLSerializer();
  const serialized = serializer.serializeToString(clone);
  return `<?xml version="1.0" encoding="UTF-8"?>\n${serialized}`;
}

export function downloadSvgElement(
  svgEl: SVGSVGElement,
  filename: string,
): boolean {
  if (typeof document === "undefined" || typeof URL === "undefined") {
    return false;
  }
  const svgContent = serializeStandaloneSvg(svgEl);
  const blob = new Blob([svgContent], { type: "image/svg+xml;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  try {
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = filename.endsWith(".svg") ? filename : `${filename}.svg`;
    anchor.rel = "noopener";
    anchor.hidden = true;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    return true;
  } finally {
    URL.revokeObjectURL(url);
  }
}

function legacyCopyText(text: string): boolean {
  if (typeof document === "undefined") {
    return false;
  }
  const previousFocus =
    document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null;
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.className = "sr-only";
  document.body.append(textarea);
  textarea.select();
  try {
    return typeof document.execCommand === "function"
      ? document.execCommand("copy")
      : false;
  } finally {
    textarea.remove();
    previousFocus?.focus({ preventScroll: true });
  }
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) {
    return false;
  }
  try {
    if (
      typeof navigator !== "undefined" &&
      navigator.clipboard &&
      typeof navigator.clipboard.writeText === "function"
    ) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Repli sur legacyCopyText si la permission presse-papiers est refusée
  }
  return legacyCopyText(text);
}

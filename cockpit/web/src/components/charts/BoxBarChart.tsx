import { type ReactNode, type RefObject, useId } from "react";
import { formatCompactScale } from "../../lib/academicExport";
import {
  formatBytesIEC,
  formatDurationMs,
  formatUint64Grouped,
} from "../../lib/format";
import "../../styles/academic.css";
import type { BenchmarkMetricStats, TargetID } from "../../types/api";
import { accentColorForTarget } from "./LogLogChart";

export interface BoxBarEntry {
  target_id: TargetID;
  stats: BenchmarkMetricStats;
  peak_ram_bytes?: string;
  peak_vram_mib?: number | null;
  cu_delta?: number;
}

export interface BoxBarComparePair {
  target_id: TargetID;
  baseline_median_ms: number;
  candidate_median_ms: number;
}

export interface BoxBarChartProps {
  title?: string;
  entries: readonly BoxBarEntry[];
  comparison?: readonly BoxBarComparePair[];
  width?: number;
  availableScales?: readonly string[];
  selectedScale?: string;
  onScaleChange?: (n: string) => void;
  svgRef?: RefObject<SVGSVGElement | null>;
  headerActions?: ReactNode;
}

export function computeAbDelta(
  baselineMs: number,
  candidateMs: number,
): { deltaPct: number; speedupFactor: number } {
  if (baselineMs <= 0 || candidateMs <= 0) {
    return { deltaPct: 0, speedupFactor: 1 };
  }
  const deltaPct = ((candidateMs - baselineMs) / baselineMs) * 100;
  const speedupFactor = baselineMs / candidateMs;
  return { deltaPct, speedupFactor };
}

export function BoxBarChart({
  title = "Distribution min / médiane / p95 / max",
  entries,
  comparison = [],
  width = 640,
  availableScales,
  selectedScale,
  onScaleChange,
  svgRef,
  headerActions,
}: BoxBarChartProps) {
  const statsCaptionId = useId();
  const abCaptionId = useId();
  const scaleSelectId = useId();

  const rowH = 36;
  const padTop = 16;
  const padBottom = 36;
  const height = Math.max(104, entries.length * rowH + padTop + padBottom);
  const labelW = 212;
  const plotW = Math.max(120, width - labelW - 24);
  const maxVal = Math.max(
    1,
    ...entries.map((e) => Math.max(e.stats.max, e.stats.p95, e.stats.median)),
  );

  const scaleX = (v: number) => labelW + (Math.max(0, v) / maxVal) * plotW;
  const xTickFractions = [0, 0.25, 0.5, 0.75, 1];
  const axisY = height - padBottom + 4;

  const showScaleSelector =
    availableScales !== undefined &&
    availableScales.length > 0 &&
    onScaleChange !== undefined;

  return (
    <div className="stack gap-2">
      <div className="row justify-between">
        <strong className="text-base">{title}</strong>
        {(showScaleSelector || headerActions) && (
          <div className="row">
            {showScaleSelector && (
              <label className="row text-xs" htmlFor={scaleSelectId}>
                <span>Palier N :</span>
                <select
                  id={scaleSelectId}
                  className="select mono-num"
                  aria-label="Palier N affiché"
                  value={
                    selectedScale ??
                    availableScales[availableScales.length - 1] ??
                    ""
                  }
                  onChange={(e) => onScaleChange(e.target.value)}
                >
                  {availableScales.map((sc) => (
                    <option key={sc} value={sc}>
                      {formatUint64Grouped(sc)} ({formatCompactScale(sc)})
                    </option>
                  ))}
                </select>
              </label>
            )}
            {headerActions}
          </div>
        )}
      </div>

      <svg
        ref={svgRef}
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={title}
        className="chart-svg"
      >
        <title>{title}</title>

        {/* Grille verticale blueprint + axe X gradué */}
        {xTickFractions.map((frac) => {
          const val = maxVal * frac;
          const x = scaleX(val);
          return (
            <g key={frac}>
              <line
                x1={x}
                y1={padTop}
                x2={x}
                y2={axisY}
                stroke="var(--bp-grid-major)"
                strokeWidth="1"
              />
              <text
                x={x}
                y={axisY + 18}
                textAnchor={frac === 0 ? "start" : frac === 1 ? "end" : "middle"}
                className="chart-tick-label"
              >
                {formatDurationMs(val)}
              </text>
            </g>
          );
        })}

        <line
          x1={labelW}
          y1={axisY}
          x2={labelW + plotW}
          y2={axisY}
          stroke="var(--border-strong)"
        />

        {entries.map((entry, idx) => {
          const y = padTop + 5 + idx * rowH;
          const xMin = scaleX(entry.stats.min);
          const xMed = scaleX(entry.stats.median);
          const xP95 = scaleX(entry.stats.p95);
          const xMax = scaleX(entry.stats.max);
          const fill = accentColorForTarget(entry.target_id);

          return (
            <g key={entry.target_id}>
              <text x="8" y={y + 13} className="chart-row-label">
                <title>{entry.target_id}</title>
                {entry.target_id}
              </text>
              {/* Moustache min -> max */}
              <line
                x1={xMin}
                y1={y + 8}
                x2={xMax}
                y2={y + 8}
                stroke="var(--text-muted)"
                strokeWidth="1.5"
              />
              {/* Boîte min -> p95 colorée par famille de cible */}
              <rect
                x={xMin}
                y={y + 2}
                width={Math.max(4, xP95 - xMin)}
                height="12"
                rx="2"
                fill={fill}
                opacity="0.55"
                data-box-target={entry.target_id}
              >
                <title>
                  {entry.target_id} : min {formatDurationMs(entry.stats.min)},
                  médiane {formatDurationMs(entry.stats.median)}, p95{" "}
                  {formatDurationMs(entry.stats.p95)}, max{" "}
                  {formatDurationMs(entry.stats.max)}
                </title>
              </rect>
              {/* Marqueur médiane */}
              <line
                x1={xMed}
                y1={y}
                x2={xMed}
                y2={y + 16}
                stroke="var(--text-primary)"
                strokeWidth="2.5"
              />
            </g>
          );
        })}
      </svg>

      {/* Tableau mémoire & stats détaillées enveloppé dans .table-wrap */}
      {entries.length > 0 && (
        <div
          className="table-wrap"
          tabIndex={0}
          role="region"
          aria-labelledby={statsCaptionId}
        >
          <table className="data-table">
            <caption id={statsCaptionId}>
              Statistiques détaillées, mémoire et CU par cible
            </caption>
            <thead>
              <tr>
                <th scope="col">Cible</th>
                <th scope="col">min / médiane / p95 / max</th>
                <th scope="col">RAM pic</th>
                <th scope="col">VRAM pic</th>
                <th scope="col">CU consommés</th>
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={`mem-${e.target_id}`}>
                  <th scope="row" className="mono-num">
                    {e.target_id}
                  </th>
                  <td className="mono-num">
                    {formatDurationMs(e.stats.min)} /{" "}
                    <strong>{formatDurationMs(e.stats.median)}</strong> /{" "}
                    {formatDurationMs(e.stats.p95)} /{" "}
                    {formatDurationMs(e.stats.max)}
                  </td>
                  <td className="mono-num">
                    {e.peak_ram_bytes ? formatBytesIEC(e.peak_ram_bytes) : "—"}
                  </td>
                  <td className="mono-num">
                    {e.peak_vram_mib !== undefined && e.peak_vram_mib !== null
                      ? `${e.peak_vram_mib} Mio`
                      : "—"}
                  </td>
                  <td className="mono-num">
                    {(e.cu_delta ?? 0).toFixed(2)} CU
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Comparaison A/B entre 2 campagnes enveloppée dans .table-wrap */}
      {comparison.length > 0 && (
        <div className="stack gap-2">
          <strong className="text-sm">
            Comparaison A/B historique (delta % et facteur d&apos;accélération)
          </strong>
          <div
            className="table-wrap"
            tabIndex={0}
            role="region"
            aria-labelledby={abCaptionId}
          >
            <table className="data-table">
              <caption id={abCaptionId}>
                Comparaison A/B entre campagne de référence et candidate
              </caption>
              <thead>
                <tr>
                  <th scope="col">Cible</th>
                  <th scope="col">Campagne A</th>
                  <th scope="col">Campagne B</th>
                  <th scope="col">Delta %</th>
                  <th scope="col">Accélération</th>
                </tr>
              </thead>
              <tbody>
                {comparison.map((pair) => {
                  const { deltaPct, speedupFactor } = computeAbDelta(
                    pair.baseline_median_ms,
                    pair.candidate_median_ms,
                  );
                  const sign = deltaPct > 0 ? "+" : "";
                  const isGain = deltaPct < 0;
                  const isRegression = deltaPct > 0;
                  const deltaClass = isGain
                    ? "chart-delta--gain"
                    : isRegression
                      ? "chart-delta--regression"
                      : "";
                  return (
                    <tr key={`ab-${pair.target_id}`}>
                      <th scope="row" className="mono-num">
                        {pair.target_id}
                      </th>
                      <td className="mono-num">
                        {formatDurationMs(pair.baseline_median_ms)}
                      </td>
                      <td className="mono-num">
                        {formatDurationMs(pair.candidate_median_ms)}
                      </td>
                      <td className={`mono-num ${deltaClass}`}>
                        {isGain && <span aria-hidden="true">▼ </span>}
                        {isRegression && <span aria-hidden="true">▲ </span>}
                        <span>
                          {sign}
                          {deltaPct.toFixed(1)} %
                        </span>
                      </td>
                      <td className="mono-num">{speedupFactor.toFixed(2)}x</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

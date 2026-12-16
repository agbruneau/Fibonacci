import { type RefObject, type ReactNode, useId, useMemo, useState } from "react";
import {
  buildAsymptoticReferenceCurves,
  computeLogLogSlope,
  formatEmpiricalExponent,
  isColabOrHybridTarget,
  type ReferenceSlopeId,
} from "../../lib/academicExport";
import { formatDurationMs } from "../../lib/format";
import "../../styles/academic.css";
import type { TargetID } from "../../types/api";
import { StatusBadge } from "../StatusBadge";

export interface LogLogPoint {
  n: string;
  compute_ms: number | null;
  wall_ms: number;
  compute_ms_includes_io?: boolean;
  cu_delta?: number;
}

export interface LogLogSeries {
  target_id: TargetID;
  label?: string;
  points: LogLogPoint[];
}

export interface LogLogChartProps {
  series: readonly LogLogSeries[];
  metric: "compute_ms" | "wall_ms";
  onMetricChange?: (metric: "compute_ms" | "wall_ms") => void;
  width?: number;
  height?: number;
  defaultShowReferenceSlopes?: boolean;
  svgRef?: RefObject<SVGSVGElement | null>;
  headerActions?: ReactNode;
}

const FAMILY_DASHES: ReadonlyArray<string | undefined> = [
  undefined,
  "6 3",
  "2 3",
  "8 3 2 3",
];

const REFERENCE_SLOPE_DASHES: Record<ReferenceSlopeId, string> = {
  nlogn: "5 4",
  karatsuba: "2 4",
  quadratic: "8 4 2 4",
};

type MarkerShape = "circle" | "square" | "triangle" | "diamond";
const FAMILY_MARKERS: readonly MarkerShape[] = [
  "circle",
  "square",
  "triangle",
  "diamond",
];

function targetFamily(
  targetId: TargetID,
): "cpu" | "poly" | "colab" | "fibcpugpu" | "gpu" {
  if (targetId.startsWith("fibcpu:")) return "cpu";
  if (targetId.startsWith("poly:")) return "poly";
  if (isColabOrHybridTarget(targetId)) return "colab";
  if (targetId.startsWith("fibcpugpu:")) return "fibcpugpu";
  return "gpu";
}

export function accentColorForTarget(targetId: TargetID): string {
  const family = targetFamily(targetId);
  if (family === "cpu") return "var(--accent-cpu)";
  if (family === "poly") return "var(--accent-poly)";
  if (family === "colab") return "var(--accent-colab)";
  if (family === "fibcpugpu") return "var(--accent-emerald)";
  return "var(--accent-gpu-text)";
}

function formatPowerOfTenN(exp: number): string {
  if (exp === 5) return "100K";
  if (exp === 6) return "1M";
  if (exp === 7) return "10M";
  if (exp === 8) return "100M";
  if (exp === 9) return "1B";
  if (exp === 10) return "10B";
  if (exp === 11) return "100B";
  return `10^${exp}`;
}

function formatPowerOfTenMs(exp: number): string {
  const ms = 10 ** exp;
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(ms >= 10_000 ? 0 : 1)}s`;
  }
  if (ms >= 1) {
    return `${ms.toFixed(0)}ms`;
  }
  return `${ms.toFixed(2)}ms`;
}

function renderPointMarker(
  shape: MarkerShape,
  x: number,
  y: number,
  color: string,
  tooltip: string,
  key: number,
  isIo: boolean,
) {
  if (isIo) {
    return (
      <polygon
        key={key}
        points={`${x},${y - 5} ${x + 5},${y} ${x},${y + 5} ${x - 5},${y}`}
        fill="var(--accent-poly)"
        stroke="var(--bg-void)"
        strokeWidth="1"
        tabIndex={0}
        data-io-marker="true"
      >
        <title>{tooltip}</title>
      </polygon>
    );
  }

  switch (shape) {
    case "square":
      return (
        <rect
          key={key}
          x={x - 3.5}
          y={y - 3.5}
          width="7"
          height="7"
          fill={color}
          stroke="var(--bg-void)"
          strokeWidth="1"
          tabIndex={0}
        >
          <title>{tooltip}</title>
        </rect>
      );
    case "triangle":
      return (
        <polygon
          key={key}
          points={`${x},${y - 4.5} ${x + 4.5},${y + 3.5} ${x - 4.5},${y + 3.5}`}
          fill={color}
          stroke="var(--bg-void)"
          strokeWidth="1"
          tabIndex={0}
        >
          <title>{tooltip}</title>
        </polygon>
      );
    case "diamond":
      return (
        <polygon
          key={key}
          points={`${x},${y - 4.5} ${x + 4.5},${y} ${x},${y + 4.5} ${x - 4.5},${y}`}
          fill={color}
          stroke="var(--bg-void)"
          strokeWidth="1"
          tabIndex={0}
        >
          <title>{tooltip}</title>
        </polygon>
      );
    case "circle":
    default:
      return (
        <circle
          key={key}
          cx={x}
          cy={y}
          r="3.5"
          fill={color}
          stroke="var(--bg-void)"
          strokeWidth="1"
          tabIndex={0}
        >
          <title>{tooltip}</title>
        </circle>
      );
  }
}

export function LogLogChart({
  series,
  metric,
  onMetricChange,
  width = 640,
  height = 296,
  defaultShowReferenceSlopes = false,
  svgRef,
  headerActions,
}: LogLogChartProps) {
  const plotClipId = useId();
  const [showRefSlopes, setShowRefSlopes] = useState(
    defaultShowReferenceSlopes,
  );

  const padL = 68;
  const padR = 26;
  const padT = 26;
  const padB = 48;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const {
    minLogX,
    maxLogX,
    minLogY,
    maxLogY,
    anchorN,
    anchorMs,
    hasIoWarning,
    hasNullCompute,
  } = useMemo(() => {
    let loX = Number.POSITIVE_INFINITY;
    let hiX = Number.NEGATIVE_INFINITY;
    let loY = Number.POSITIVE_INFINITY;
    let hiY = Number.NEGATIVE_INFINITY;
    let smallestN = Number.POSITIVE_INFINITY;
    let smallestNMinMs = Number.POSITIVE_INFINITY;
    let ioWarn = false;
    let nullComp = false;

    for (const s of series) {
      for (const pt of s.points) {
        if (pt.compute_ms_includes_io) ioWarn = true;
        if (pt.compute_ms === null) nullComp = true;
        const xVal = Math.max(1, Number(pt.n));
        const yRaw = metric === "compute_ms" ? pt.compute_ms : pt.wall_ms;
        if (yRaw === null || yRaw <= 0) continue;
        const lx = Math.log10(xVal);
        const ly = Math.log10(Math.max(0.01, yRaw));
        if (lx < loX) loX = lx;
        if (lx > hiX) hiX = lx;
        if (ly < loY) loY = ly;
        if (ly > hiY) hiY = ly;

        if (xVal < smallestN) {
          smallestN = xVal;
          smallestNMinMs = yRaw;
        } else if (xVal === smallestN && yRaw < smallestNMinMs) {
          smallestNMinMs = yRaw;
        }
      }
    }

    if (!Number.isFinite(loX)) {
      loX = 6;
      hiX = 10;
    }
    if (loX === hiX) {
      loX -= 0.5;
      hiX += 0.5;
    }
    if (!Number.isFinite(loY)) {
      loY = 0;
      hiY = 4;
    }
    if (loY === hiY) {
      loY -= 0.5;
      hiY += 0.5;
    }

    return {
      minLogX: loX,
      maxLogX: hiX,
      minLogY: loY,
      maxLogY: hiY,
      anchorN: Number.isFinite(smallestN) ? smallestN : null,
      anchorMs: Number.isFinite(smallestNMinMs) ? smallestNMinMs : null,
      hasIoWarning: ioWarn,
      hasNullCompute: nullComp,
    };
  }, [series, metric]);

  const seriesStyles = useMemo(() => {
    const familyCounts: Record<string, number> = {};
    return series.map((s) => {
      const fam = targetFamily(s.target_id);
      const indexInFamily = familyCounts[fam] ?? 0;
      familyCounts[fam] = indexInFamily + 1;
      return {
        color: accentColorForTarget(s.target_id),
        dash: FAMILY_DASHES[indexInFamily % FAMILY_DASHES.length],
        marker: FAMILY_MARKERS[indexInFamily % FAMILY_MARKERS.length] ?? "circle",
      };
    });
  }, [series]);

  const seriesSlopes = useMemo(
    () =>
      series.map((s) =>
        computeLogLogSlope(
          s.points.map((pt) => ({
            n: pt.n,
            ms: metric === "compute_ms" ? pt.compute_ms : pt.wall_ms,
          })),
        ),
      ),
    [series, metric],
  );

  const referenceCurves = useMemo(() => {
    if (!showRefSlopes || anchorN === null || anchorMs === null) {
      return [];
    }
    return buildAsymptoticReferenceCurves(
      anchorN,
      anchorMs,
      minLogX,
      maxLogX,
    );
  }, [showRefSlopes, anchorN, anchorMs, minLogX, maxLogX]);

  const mapLogX = (lx: number) =>
    padL + ((lx - minLogX) / (maxLogX - minLogX)) * plotW;
  const mapLogY = (ly: number) =>
    padT + plotH - ((ly - minLogY) / (maxLogY - minLogY)) * plotH;

  const mapX = (nStr: string) => mapLogX(Math.log10(Math.max(1, Number(nStr))));
  const mapY = (ms: number) => mapLogY(Math.log10(Math.max(0.01, ms)));

  const xTicks: number[] = [];
  for (let e = Math.ceil(minLogX); e <= Math.floor(maxLogX); e += 1) {
    xTicks.push(e);
  }
  const yTicks: number[] = [];
  for (let e = Math.ceil(minLogY); e <= Math.floor(maxLogY); e += 1) {
    yTicks.push(e);
  }

  const cross1BX = 9 >= minLogX && 9 <= maxLogX ? mapLogX(9) : null;
  const crossLabelAlignEnd =
    cross1BX !== null && cross1BX > padL + plotW - 170;

  return (
    <div className="stack gap-2">
      <div className="row justify-between">
        <div className="row">
          <strong className="text-base">
            Courbe log-log N vs {metric}
          </strong>
          {hasIoWarning && <StatusBadge variant="compute_ms_includes_io" />}
          {hasNullCompute && metric === "compute_ms" && (
            <StatusBadge variant="compute_ms_null" />
          )}
        </div>
        <div className="row">
          <label className="check-pill">
            <input
              type="checkbox"
              checked={showRefSlopes}
              onChange={(e) => setShowRefSlopes(e.target.checked)}
            />
            <span>Pentes asymptotiques de référence</span>
          </label>
          {onMetricChange && (
            <div className="row" role="group" aria-label="Métrique graphique">
              <button
                type="button"
                className={`btn btn--sm${metric === "compute_ms" ? " btn--primary" : ""}`}
                aria-pressed={metric === "compute_ms"}
                onClick={() => onMetricChange("compute_ms")}
              >
                compute_ms
              </button>
              <button
                type="button"
                className={`btn btn--sm${metric === "wall_ms" ? " btn--primary" : ""}`}
                aria-pressed={metric === "wall_ms"}
                onClick={() => onMetricChange("wall_ms")}
              >
                wall_ms
              </button>
            </div>
          )}
          {headerActions}
        </div>
      </div>

      <svg
        ref={svgRef}
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={`Graphique log-log comparatif (${metric})`}
        className="chart-svg"
      >
        <title>Courbe log-log N vs {metric}</title>

        <defs>
          <clipPath id={plotClipId}>
            <rect x={padL} y={padT} width={plotW} height={plotH} />
          </clipPath>
        </defs>

        {/* Grille blueprint graduée X / Y */}
        {xTicks.map((exp) => {
          const x = mapLogX(exp);
          return (
            <g key={`x-${exp}`}>
              <line
                x1={x}
                y1={padT}
                x2={x}
                y2={padT + plotH}
                stroke="var(--bp-grid-major)"
                strokeWidth="1"
              />
              <text
                x={x}
                y={padT + plotH + 18}
                textAnchor="middle"
                className="chart-tick-label"
              >
                {formatPowerOfTenN(exp)}
              </text>
            </g>
          );
        })}

        {yTicks.map((exp) => {
          const y = mapLogY(exp);
          return (
            <g key={`y-${exp}`}>
              <line
                x1={padL}
                y1={y}
                x2={padL + plotW}
                y2={y}
                stroke="var(--bp-grid-major)"
                strokeWidth="1"
              />
              <text
                x={padL - 8}
                y={y + 4}
                textAnchor="end"
                className="chart-tick-label"
              >
                {formatPowerOfTenMs(exp)}
              </text>
            </g>
          );
        })}

        {/* Axes principaux */}
        <line
          x1={padL}
          y1={padT}
          x2={padL}
          y2={padT + plotH}
          stroke="var(--border-strong)"
        />
        <line
          x1={padL}
          y1={padT + plotH}
          x2={padL + plotW}
          y2={padT + plotH}
          stroke="var(--border-strong)"
        />

        {/* Courbes asymptotiques de référence (optionnelles) */}
        {referenceCurves.length > 0 && (
          <g
            clipPath={`url(#${plotClipId})`}
            data-testid="reference-slopes-layer"
          >
            {referenceCurves.map((curve, curveIdx) => {
              const mapped = curve.points.map((p) => ({
                x: mapLogX(p.logX),
                y: mapLogY(p.logY),
              }));
              const ptsAttr = mapped
                .map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`)
                .join(" ");

              // Positionner le libellé au dernier point visible dans la zone de tracé
              let labelPt = mapped[mapped.length - 1] ?? {
                x: padL + plotW - 8,
                y: padT + 16 + curveIdx * 16,
              };
              for (let i = mapped.length - 1; i >= 0; i -= 1) {
                const candidate = mapped[i]!;
                if (
                  candidate.y >= padT + 14 &&
                  candidate.y <= padT + plotH - 8
                ) {
                  labelPt = candidate;
                  break;
                }
              }
              const clampedX = Math.max(
                padL + 64,
                Math.min(padL + plotW - 6, labelPt.x - 4),
              );
              const clampedY = Math.max(
                padT + 15 + curveIdx * 14,
                Math.min(padT + plotH - 8, labelPt.y - 4),
              );

              return (
                <g key={curve.id} data-ref-slope={curve.id}>
                  <polyline
                    fill="none"
                    stroke="var(--text-muted)"
                    strokeWidth="1.35"
                    strokeDasharray={REFERENCE_SLOPE_DASHES[curve.id]}
                    opacity="0.72"
                    points={ptsAttr}
                  />
                  <text
                    x={clampedX}
                    y={clampedY}
                    textAnchor="end"
                    className="chart-ref-label"
                  >
                    {curve.label}
                  </text>
                </g>
              );
            })}
          </g>
        )}

        {/* Repère point de croisement CPU <-> GPU autour de 1B */}
        {cross1BX !== null && (
          <g data-testid="crossover-1b-marker">
            <line
              x1={cross1BX}
              y1={padT}
              x2={cross1BX}
              y2={padT + plotH}
              stroke="var(--accent-gpu-text)"
              strokeDasharray="4 4"
              opacity="0.75"
            />
            <text
              x={crossLabelAlignEnd ? cross1BX - 6 : cross1BX + 6}
              y={padT + 14}
              textAnchor={crossLabelAlignEnd ? "end" : "start"}
              className="chart-annotation-label"
            >
              Croisement CPU↔GPU (1B)
            </text>
          </g>
        )}

        {/* Séries */}
        {series.map((s, seriesIdx) => {
          const style = seriesStyles[seriesIdx] ?? {
            color: accentColorForTarget(s.target_id),
            dash: undefined,
            marker: "circle" as MarkerShape,
          };
          const validCoords = s.points
            .map((pt) => {
              const yVal =
                metric === "compute_ms" ? pt.compute_ms : pt.wall_ms;
              if (yVal === null || yVal <= 0) return null;
              return {
                x: mapX(pt.n),
                y: mapY(yVal),
                yVal,
                pt,
              };
            })
            .filter(
              (c): c is { x: number; y: number; yVal: number; pt: LogLogPoint } =>
                c !== null,
            );

          const polylinePoints = validCoords
            .map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`)
            .join(" ");

          return (
            <g key={s.target_id} data-series-target={s.target_id}>
              {validCoords.length >= 2 && (
                <polyline
                  fill="none"
                  stroke={style.color}
                  strokeWidth="2"
                  strokeDasharray={style.dash}
                  points={polylinePoints}
                />
              )}
              {validCoords.map((c, idx) =>
                renderPointMarker(
                  style.marker,
                  c.x,
                  c.y,
                  style.color,
                  `${s.label ?? s.target_id} · N=${c.pt.n} · ${metric}=${formatDurationMs(c.yVal)}`,
                  idx,
                  Boolean(c.pt.compute_ms_includes_io),
                ),
              )}
            </g>
          );
        })}

        <text
          x={padL + plotW / 2}
          y={height - 8}
          textAnchor="middle"
          className="chart-axis-label"
        >
          Échelle N (log10)
        </text>
      </svg>

      {/* Légende colorée accessible + exposant empirique α̂ par série (>= 2 paliers) */}
      <div className="chart-legend">
        {series.map((s, idx) => {
          const style = seriesStyles[idx] ?? {
            color: accentColorForTarget(s.target_id),
            dash: undefined,
            marker: "circle" as MarkerShape,
          };
          const slopeResult = seriesSlopes[idx] ?? null;
          return (
            <span
              key={s.target_id}
              className="chart-legend-item mono-num"
              data-legend-target={s.target_id}
            >
              <svg
                width="18"
                height="10"
                viewBox="0 0 18 10"
                aria-hidden="true"
              >
                <line
                  x1="0"
                  y1="5"
                  x2="18"
                  y2="5"
                  stroke={style.color}
                  strokeWidth="2.2"
                  strokeDasharray={style.dash}
                />
                <rect
                  x="6"
                  y="2"
                  width="6"
                  height="6"
                  rx="1"
                  fill={style.color}
                />
              </svg>
              <span>{s.label ?? s.target_id}</span>
              {slopeResult && (
                <span
                  className="chart-slope-badge"
                  data-slope-target={s.target_id}
                  title={`Exposant empirique (${metric} vs N, R² = ${slopeResult.rSquared.toFixed(3)}, ${slopeResult.pointCount} paliers)`}
                >
                  {formatEmpiricalExponent(slopeResult)}
                </span>
              )}
            </span>
          );
        })}
      </div>
    </div>
  );
}

import { useMemo } from "react";
import { formatDurationMs } from "../lib/format";
import { getTargetSublabel } from "../lib/indicatorsO1";
import type { TargetExecutionResult } from "../types/api";
import { accentColorForTarget } from "./charts/LogLogChart";

export interface StudioSpeedupChartProps {
  results: readonly TargetExecutionResult[];
  width?: number;
}

interface ChartRow {
  result: TargetExecutionResult;
  computeMs: number | null;
  wallMs: number;
  ratioToLeader: number | null;
}

export function StudioSpeedupChart({
  results,
  width = 680,
}: StudioSpeedupChartProps) {
  const { rows, maxMs, leaderComputeMs } = useMemo(() => {
    const valid = results.filter(
      (r) =>
        r.status === "succeeded" &&
        ((r.compute_ms !== null && r.compute_ms > 0) || r.wall_ms > 0),
    );
    const sorted = valid.toSorted((a, b) => {
      const aVal = a.compute_ms ?? a.wall_ms;
      const bVal = b.compute_ms ?? b.wall_ms;
      return aVal - bVal;
    });

    let leader: number | null = null;
    for (const item of sorted) {
      if (item.compute_ms !== null && item.compute_ms > 0) {
        leader = item.compute_ms;
        break;
      }
    }

    let peak = 1;
    const mapped: ChartRow[] = sorted.map((res) => {
      const cMs =
        res.compute_ms !== null && res.compute_ms > 0 ? res.compute_ms : null;
      const wMs = Math.max(0, res.wall_ms);
      if (cMs !== null && cMs > peak) peak = cMs;
      if (wMs > peak) peak = wMs;
      return {
        result: res,
        computeMs: cMs,
        wallMs: wMs,
        ratioToLeader: leader !== null && cMs !== null ? cMs / leader : null,
      };
    });

    return { rows: mapped, maxMs: peak, leaderComputeMs: leader };
  }, [results]);

  if (rows.length === 0) {
    return null;
  }

  const labelW = 192;
  const valueW = 112;
  const plotW = Math.max(140, width - labelW - valueW - 16);
  const rowH = 42;
  const padTop = 14;
  const padBottom = 30;
  const height = Math.max(96, rows.length * rowH + padTop + padBottom);
  const axisY = height - padBottom + 4;
  const tickFractions = [0, 0.25, 0.5, 0.75, 1];
  const scaleW = (ms: number) =>
    Math.max(3, (Math.max(0, ms) / maxMs) * plotW);

  const title = "Comparatif temps de calcul (compute_ms) et temps total (wall_ms)";

  return (
    <div className="card" data-testid="studio-speedup-chart">
      <div className="row justify-between">
        <h3 className="card-title">Comparatif visuel des temps par cible</h3>
        <div className="chart-legend" aria-label="Légende du graphique">
          <span className="chart-legend-item">
            <span
              className="chart-legend-swatch chart-swatch--cpu"
              aria-hidden="true"
            />
            <span>compute_ms (calcul pur)</span>
          </span>
          <span className="chart-legend-item">
            <span
              className="chart-legend-swatch chart-swatch--wall"
              aria-hidden="true"
            />
            <span>wall_ms (processus total)</span>
          </span>
        </div>
      </div>

      <svg
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={title}
        className="chart-svg"
      >
        <title>{title}</title>
        <desc>
          Graphique en barres horizontales comparant compute_ms et wall_ms pour{" "}
          {rows.length} cible(s) réussie(s).
        </desc>

        {tickFractions.map((frac) => {
          const val = maxMs * frac;
          const x = labelW + frac * plotW;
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
                y={axisY + 15}
                textAnchor={
                  frac === 0 ? "start" : frac === 1 ? "end" : "middle"
                }
                fill="var(--text-muted)"
                className="chart-axis-tick"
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

        {rows.map((row, idx) => {
          const y = padTop + idx * rowH;
          const fill = accentColorForTarget(row.result.target_id);
          const computeW =
            row.computeMs !== null ? scaleW(row.computeMs) : 0;
          const wallW = row.wallMs > 0 ? scaleW(row.wallMs) : 0;
          const sublabel = getTargetSublabel(row.result.target_id);
          const summaryLabel =
            row.computeMs !== null
              ? `${formatDurationMs(row.computeMs)}${
                  row.ratioToLeader !== null && leaderComputeMs !== null
                    ? ` (${row.ratioToLeader.toFixed(2)}×)`
                    : ""
                }`
              : `wall ${formatDurationMs(row.wallMs)}`;

          return (
            <g
              key={row.result.target_id}
              data-speedup-row={row.result.target_id}
            >
              <text
                x="8"
                y={y + 14}
                fill="var(--text-primary)"
                className="chart-bar-label"
              >
                <title>
                  {row.result.target_id} — {sublabel}
                </title>
                {row.result.target_id}
              </text>
              <text
                x="8"
                y={y + 28}
                fill="var(--text-muted)"
                className="chart-bar-sublabel"
              >
                {sublabel}
              </text>

              {row.computeMs !== null && (
                <rect
                  x={labelW}
                  y={y + 5}
                  width={computeW}
                  height="12"
                  rx="2"
                  fill={fill}
                  data-bar-kind="compute"
                >
                  <title>
                    {row.result.target_id} compute_ms :{" "}
                    {formatDurationMs(row.computeMs)}
                  </title>
                </rect>
              )}

              {row.wallMs > 0 && (
                <rect
                  x={labelW}
                  y={y + 20}
                  width={wallW}
                  height="8"
                  rx="2"
                  fill="var(--accent-neutral)"
                  opacity="0.5"
                  data-bar-kind="wall"
                >
                  <title>
                    {row.result.target_id} wall_ms :{" "}
                    {formatDurationMs(row.wallMs)}
                  </title>
                </rect>
              )}

              <text
                x={labelW + plotW + 8}
                y={y + 18}
                fill="var(--text-primary)"
                className="chart-bar-value"
              >
                {summaryLabel}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

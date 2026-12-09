import { useMemo } from "react";
import { StatusBadge } from "../StatusBadge";
import type { TargetID } from "../../types/api";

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
}

function accentColorForTarget(targetId: TargetID): string {
  if (targetId.startsWith("fibcpu:")) return "var(--accent-cpu)";
  if (targetId.startsWith("poly:")) return "var(--accent-poly)";
  if (targetId.startsWith("fibgpu:colab:")) return "var(--accent-emerald)";
  return "var(--accent-gpu)";
}

export function LogLogChart({
  series,
  metric,
  onMetricChange,
  width = 640,
  height = 280,
}: LogLogChartProps) {
  const padL = 56;
  const padR = 24;
  const padT = 22;
  const padB = 38;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const { minLogX, maxLogX, minLogY, maxLogY, hasIoWarning, hasNullCompute } =
    useMemo(() => {
      let loX = Number.POSITIVE_INFINITY;
      let hiX = Number.NEGATIVE_INFINITY;
      let loY = Number.POSITIVE_INFINITY;
      let hiY = Number.NEGATIVE_INFINITY;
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
        hasIoWarning: ioWarn,
        hasNullCompute: nullComp,
      };
    }, [series, metric]);

  const mapX = (nStr: string) => {
    const lx = Math.log10(Math.max(1, Number(nStr)));
    return padL + ((lx - minLogX) / (maxLogX - minLogX)) * plotW;
  };

  const mapY = (ms: number) => {
    const ly = Math.log10(Math.max(0.01, ms));
    return padT + plotH - ((ly - minLogY) / (maxLogY - minLogY)) * plotH;
  };

  const cross1BX =
    9 >= minLogX && 9 <= maxLogX
      ? padL + ((9 - minLogX) / (maxLogX - minLogX)) * plotW
      : null;

  return (
    <div className="stack" style={{ gap: "8px" }}>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <div className="row">
          <strong style={{ fontSize: "0.9rem" }}>
            Courbe log-log N vs {metric}
          </strong>
          {hasIoWarning && <StatusBadge variant="compute_ms_includes_io" />}
          {hasNullCompute && metric === "compute_ms" && (
            <StatusBadge variant="compute_ms_null" />
          )}
        </div>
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
      </div>

      <svg
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={`Graphique log-log comparatif (${metric})`}
        style={{
          width: "100%",
          height: "auto",
          background: "var(--bg-void)",
          borderRadius: "var(--radius-sm)",
          border: "1px solid var(--border-subtle)",
        }}
      >
        <title>Courbe log-log N vs {metric}</title>

        {/* Axes */}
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

        {/* Repère point de croisement CPU <-> GPU autour de 1B */}
        {cross1BX !== null && (
          <g data-testid="crossover-1b-marker">
            <line
              x1={cross1BX}
              y1={padT}
              x2={cross1BX}
              y2={padT + plotH}
              stroke="var(--accent-gpu)"
              strokeDasharray="4 4"
              opacity="0.7"
            />
            <text
              x={cross1BX + 4}
              y={padT + 12}
              fill="var(--text-secondary)"
              fontSize="10"
            >
              Croisement CPU↔GPU (1B)
            </text>
          </g>
        )}

        {/* Séries */}
        {series.map((s) => {
          const color = accentColorForTarget(s.target_id);
          const validCoords = s.points
            .map((pt) => {
              const yVal =
                metric === "compute_ms" ? pt.compute_ms : pt.wall_ms;
              if (yVal === null || yVal <= 0) return null;
              return {
                x: mapX(pt.n),
                y: mapY(yVal),
                pt,
              };
            })
            .filter(
              (c): c is { x: number; y: number; pt: LogLogPoint } => c !== null,
            );

          const polylinePoints = validCoords
            .map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`)
            .join(" ");

          return (
            <g key={s.target_id} data-series-target={s.target_id}>
              {validCoords.length >= 2 && (
                <polyline
                  fill="none"
                  stroke={color}
                  strokeWidth="2"
                  points={polylinePoints}
                />
              )}
              {validCoords.map((c, idx) =>
                c.pt.compute_ms_includes_io ? (
                  <polygon
                    key={idx}
                    points={`${c.x},${c.y - 5} ${c.x + 5},${c.y} ${c.x},${c.y + 5} ${c.x - 5},${c.y}`}
                    fill="var(--accent-poly)"
                    stroke="var(--bg-void)"
                    strokeWidth="1"
                    data-io-marker="true"
                  />
                ) : (
                  <circle
                    key={idx}
                    cx={c.x}
                    cy={c.y}
                    r="3.5"
                    fill={color}
                    stroke="var(--bg-void)"
                    strokeWidth="1"
                  />
                ),
              )}
            </g>
          );
        })}

        <text
          x={padL + plotW / 2}
          y={height - 8}
          textAnchor="middle"
          fill="var(--text-secondary)"
          fontSize="11"
        >
          Échelle N (log10)
        </text>
      </svg>

      {/* Légende textuelle accessible */}
      <div className="row" style={{ fontSize: "0.78rem" }}>
        {series.map((s) => (
          <span key={s.target_id} className="mono-num">
            ■ {s.label ?? s.target_id}
          </span>
        ))}
      </div>
    </div>
  );
}

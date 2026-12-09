import type { TelemetryGpuEventPayload } from "../../types/sse";

export interface GpuSparklineProps {
  samples: readonly TelemetryGpuEventPayload[];
  width?: number;
  height?: number;
}

export function GpuSparkline({
  samples,
  width = 240,
  height = 56,
}: GpuSparklineProps) {
  const latest = samples[samples.length - 1] ?? null;

  const points = samples
    .map((sample, idx) => {
      const x =
        samples.length <= 1
          ? width
          : (idx / (samples.length - 1)) * (width - 8) + 4;
      const clamped = Math.max(0, Math.min(100, sample.util_pct));
      const y = height - 4 - (clamped / 100) * (height - 8);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");

  return (
    <div className="stack" style={{ gap: "6px" }}>
      <div className="row" style={{ justifyContent: "space-between", fontSize: "0.78rem" }}>
        <span>{latest ? latest.name : "Télémétrie GPU"}</span>
        {latest ? (
          <span className="mono-num" style={{ color: "var(--accent-gpu)" }}>
            {latest.util_pct.toFixed(0)}% · {latest.vram_used_mib}/{latest.vram_total_mib} Mio ·{" "}
            {latest.temp_c}°C · {latest.power_w.toFixed(0)}W
          </span>
        ) : (
          <span style={{ color: "var(--text-muted)" }}>Inactif</span>
        )}
      </div>

      <svg
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={
          latest
            ? `Utilisation GPU ${latest.util_pct.toFixed(0)} pour cent`
            : "Graphique GPU sans échantillon"
        }
        style={{
          width: "100%",
          height: `${height}px`,
          background: "var(--bg-void)",
          borderRadius: "var(--radius-sm)",
          border: "1px solid var(--border-subtle)",
        }}
      >
        <line
          x1="0"
          y1={height / 2}
          x2={width}
          y2={height / 2}
          stroke="var(--border-subtle)"
          strokeDasharray="3 3"
        />
        {points && (
          <polyline
            fill="none"
            stroke="var(--accent-gpu)"
            strokeWidth="2"
            strokeLinejoin="round"
            strokeLinecap="round"
            points={points}
          />
        )}
      </svg>
    </div>
  );
}

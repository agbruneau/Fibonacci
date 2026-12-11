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

  const coords = samples.map((sample, idx) => {
    const x =
      samples.length <= 1
        ? width / 2
        : (idx / (samples.length - 1)) * (width - 8) + 4;
    const clamped = Math.max(0, Math.min(100, sample.util_pct));
    const y = height - 6 - (clamped / 100) * (height - 12);
    return { x, y };
  });

  const points = coords
    .map((pt) => `${pt.x.toFixed(1)},${pt.y.toFixed(1)}`)
    .join(" ");

  return (
    <div className="stack gap-1">
      <div className="row justify-between text-xs">
        <span>{latest ? latest.name : "Télémétrie GPU"}</span>
        {latest ? (
          <span className="mono-num text-gpu">
            {latest.util_pct.toFixed(0)}% · {latest.vram_used_mib}/
            {latest.vram_total_mib} Mio · {latest.temp_c}°C ·{" "}
            {latest.power_w.toFixed(0)}W
          </span>
        ) : (
          <span className="text-muted">Inactif</span>
        )}
      </div>

      <svg
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        preserveAspectRatio="none"
        role="img"
        aria-label={
          latest
            ? `Utilisation GPU ${latest.util_pct.toFixed(0)} pour cent`
            : "Graphique GPU sans échantillon"
        }
        className="gpu-sparkline-svg"
      >
        <line
          x1="0"
          y1={height / 2}
          x2={width}
          y2={height / 2}
          stroke="var(--border-subtle)"
          strokeDasharray="3 3"
          vectorEffect="non-scaling-stroke"
        />
        {coords.length >= 2 && (
          <polyline
            fill="none"
            stroke="var(--accent-gpu-text)"
            strokeWidth="2"
            strokeLinejoin="round"
            strokeLinecap="round"
            vectorEffect="non-scaling-stroke"
            points={points}
          />
        )}
        {coords.length === 1 && coords[0] && (
          <circle
            cx={coords[0].x}
            cy={coords[0].y}
            r="4"
            fill="var(--accent-gpu-text)"
            stroke="var(--bg-void)"
            strokeWidth="1.5"
            data-testid="gpu-sparkline-single-point"
          />
        )}
      </svg>
    </div>
  );
}

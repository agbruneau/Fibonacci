import { formatBytesIEC, formatDurationMs } from "../../lib/format";
import type { BenchmarkMetricStats, TargetID } from "../../types/api";

export interface BoxBarEntry {
  target_id: TargetID;
  stats: BenchmarkMetricStats;
  peak_ram_bytes?: string;
  peak_vram_mib?: number;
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
  width = 600,
}: BoxBarChartProps) {
  const rowH = 34;
  const height = Math.max(80, entries.length * rowH + 24);
  const labelW = 160;
  const plotW = width - labelW - 30;
  const maxVal = Math.max(
    1,
    ...entries.map((e) => Math.max(e.stats.max, e.stats.p95, e.stats.median)),
  );

  const scaleX = (v: number) => labelW + (Math.max(0, v) / maxVal) * plotW;

  return (
    <div className="stack" style={{ gap: "10px" }}>
      <strong style={{ fontSize: "0.9rem" }}>{title}</strong>

      <svg
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={title}
        style={{
          width: "100%",
          height: "auto",
          background: "var(--bg-void)",
          borderRadius: "var(--radius-sm)",
          border: "1px solid var(--border-subtle)",
        }}
      >
        <title>{title}</title>
        {entries.map((entry, idx) => {
          const y = 16 + idx * rowH;
          const xMin = scaleX(entry.stats.min);
          const xMed = scaleX(entry.stats.median);
          const xP95 = scaleX(entry.stats.p95);
          const xMax = scaleX(entry.stats.max);

          return (
            <g key={entry.target_id}>
              <text
                x="8"
                y={y + 12}
                fill="var(--text-primary)"
                fontSize="11"
                fontFamily="var(--font-mono)"
              >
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
              {/* Boîte min -> p95 */}
              <rect
                x={xMin}
                y={y + 2}
                width={Math.max(4, xP95 - xMin)}
                height="12"
                rx="2"
                fill="var(--accent-cpu)"
                opacity="0.45"
              />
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

      {/* Tableau mémoire & stats détaillées */}
      {entries.length > 0 && (
        <table className="data-table">
          <thead>
            <tr>
              <th>Cible</th>
              <th>min / médiane / p95 / max</th>
              <th>RAM pic</th>
              <th>VRAM pic</th>
              <th>CU consommés</th>
            </tr>
          </thead>
          <tbody>
            {entries.map((e) => (
              <tr key={`mem-${e.target_id}`}>
                <td className="mono-num">{e.target_id}</td>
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
                  {e.peak_vram_mib !== undefined ? `${e.peak_vram_mib} Mio` : "—"}
                </td>
                <td className="mono-num">
                  {(e.cu_delta ?? 0).toFixed(2)} CU
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {/* Comparaison A/B entre 2 campagnes */}
      {comparison.length > 0 && (
        <div className="stack" style={{ gap: "6px" }}>
          <strong style={{ fontSize: "0.85rem" }}>
            Comparaison A/B historique (delta % et facteur d&apos;accélération)
          </strong>
          <table className="data-table">
            <thead>
              <tr>
                <th>Cible</th>
                <th>Campagne A</th>
                <th>Campagne B</th>
                <th>Delta %</th>
                <th>Accélération</th>
              </tr>
            </thead>
            <tbody>
              {comparison.map((pair) => {
                const { deltaPct, speedupFactor } = computeAbDelta(
                  pair.baseline_median_ms,
                  pair.candidate_median_ms,
                );
                const sign = deltaPct > 0 ? "+" : "";
                return (
                  <tr key={`ab-${pair.target_id}`}>
                    <td className="mono-num">{pair.target_id}</td>
                    <td className="mono-num">
                      {formatDurationMs(pair.baseline_median_ms)}
                    </td>
                    <td className="mono-num">
                      {formatDurationMs(pair.candidate_median_ms)}
                    </td>
                    <td className="mono-num">
                      {sign}
                      {deltaPct.toFixed(1)} %
                    </td>
                    <td className="mono-num">{speedupFactor.toFixed(2)}x</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

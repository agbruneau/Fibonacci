import type { ReactElement } from 'react';
import { formatDurationMs, parseUint64 } from '../lib/bigint';

export interface LatencyBarItem {
  id: string;
  label: string;
  engineGroup: 'cpu' | 'gpu' | 'colab' | 'other';
  elapsedMs: string;
}

export interface LatencyChartProps {
  items: readonly LatencyBarItem[];
  title?: string;
}

function barClassForEngine(group: LatencyBarItem['engineGroup']): string {
  switch (group) {
    case 'cpu':
      return 'chart-bar-cpu';
    case 'gpu':
      return 'chart-bar-gpu';
    case 'colab':
      return 'chart-bar-colab';
    default:
      return 'chart-bar-other';
  }
}

export function LatencyChart({
  items,
  title = 'Comparatif des latences par exécution',
}: LatencyChartProps): ReactElement {
  if (items.length === 0) {
    return <div className="empty-state">Aucune exécution terminée à tracer dans le graphique.</div>;
  }

  const visible = items.slice(0, 12);
  const durations = visible.map((item) => parseUint64(item.elapsedMs));
  let maxMs = 1n;
  for (const ms of durations) {
    if (ms > maxMs) {
      maxMs = ms;
    }
  }

  const rowHeight = 32;
  const topPad = 16;
  const labelWidth = 220;
  const barMaxWidth = 460;
  const valueWidth = 116;
  const svgWidth = labelWidth + barMaxWidth + valueWidth + 24;
  const svgHeight = topPad + visible.length * rowHeight + 16;

  return (
    <div className="chart-container">
      <svg
        className="chart-svg"
        viewBox={`0 0 ${svgWidth} ${svgHeight}`}
        role="img"
        aria-label={title}
      >
        <title>{title}</title>
        <desc>
          Graphique à barres horizontales comparant la durée d&apos;exécution en millisecondes entre les moteurs CPU, GPU et Colab.
        </desc>

        {[0, 0.25, 0.5, 0.75, 1].map((ratio) => {
          const x = Math.round(labelWidth + ratio * barMaxWidth);
          return (
            <line
              key={ratio}
              x1={x}
              y1={topPad - 6}
              x2={x}
              y2={svgHeight - 10}
              className="chart-grid-line"
            />
          );
        })}

        {visible.map((item, idx) => {
          const ms = durations[idx] ?? 0n;
          const scaled = Number((ms * BigInt(barMaxWidth)) / maxMs);
          const width = Math.max(4, Math.min(barMaxWidth, scaled));
          const y = topPad + idx * rowHeight;
          const shortLabel = item.label.length > 30 ? `${item.label.slice(0, 29)}…` : item.label;

          return (
            <g key={item.id}>
              <text x={8} y={y + 16} className="chart-axis-text">
                {shortLabel}
              </text>
              <rect
                x={labelWidth}
                y={y + 4}
                width={width}
                height={18}
                rx={3}
                className={barClassForEngine(item.engineGroup)}
              />
              <text x={labelWidth + width + 8} y={y + 16} className="chart-value-text">
                {formatDurationMs(item.elapsedMs)}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

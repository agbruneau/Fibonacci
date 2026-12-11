import { StatusBadge, type BadgeVariant } from "../StatusBadge";

export interface MaxRoeGaugeProps {
  value: number;
}

interface RoeZone {
  label: string;
  badgeVariant: BadgeVariant;
  color: string;
}

export function classifyMaxRoe(value: number): RoeZone {
  if (!Number.isFinite(value) || value >= 0.4) {
    return {
      label: "Échec >= 0.40",
      badgeVariant: "verify_failed",
      color: "var(--accent-rose)",
    };
  }
  if (value >= 0.3) {
    return {
      label: "Alerte >= 0.30",
      badgeVariant: "failed",
      color: "var(--accent-rose)",
    };
  }
  if (value >= 0.15) {
    return {
      label: "Modéré 0.15–0.30",
      badgeVariant: "stale",
      color: "var(--accent-poly)",
    };
  }
  return {
    label: "Sûr < 0.15",
    badgeVariant: "ready",
    color: "var(--accent-emerald)",
  };
}

const BAR_X0 = 12;
const BAR_WIDTH = 276;

export function MaxRoeGauge({ value }: MaxRoeGaugeProps) {
  const zone = classifyMaxRoe(value);
  const clamped = Number.isFinite(value)
    ? Math.max(0, Math.min(0.4, value))
    : 0.4;
  const pct = (clamped / 0.4) * 100;
  const markerX = BAR_X0 + (pct / 100) * BAR_WIDTH;

  const wSafe = BAR_WIDTH * 0.375; // 0..0.15 -> 37.5%
  const wWarn = BAR_WIDTH * 0.375; // 0.15..0.30 -> 37.5%
  const wDanger = BAR_WIDTH * 0.25; // 0.30..0.40 -> 25%

  const ticks: ReadonlyArray<{
    pct: string;
    x: number;
    label: string;
    anchor: "start" | "middle" | "end";
  }> = [
    { pct: "0", x: BAR_X0, label: "0.00", anchor: "start" },
    { pct: "37.5", x: BAR_X0 + wSafe, label: "0.15", anchor: "middle" },
    { pct: "75", x: BAR_X0 + wSafe + wWarn, label: "0.30", anchor: "middle" },
    {
      pct: "100",
      x: BAR_X0 + BAR_WIDTH,
      label: "0.40 (limite)",
      anchor: "end",
    },
  ];

  return (
    <div
      className="stack gap-1"
      role="meter"
      aria-label="Jauge max_roe cuda-cufft"
      aria-valuemin={0}
      aria-valuemax={0.4}
      aria-valuenow={Number.isFinite(value) ? value : 0.4}
      aria-valuetext={`${Number.isFinite(value) ? value.toFixed(4) : "NaN"} (${zone.label})`}
    >
      <div className="row justify-between">
        <span className="mono-num text-sm">
          max_roe :{" "}
          <strong>{Number.isFinite(value) ? value.toFixed(4) : "NaN"}</strong>
        </span>
        <StatusBadge variant={zone.badgeVariant} label={zone.label} />
      </div>

      <svg
        width="300"
        height="44"
        viewBox="0 0 300 44"
        aria-hidden="true"
        className="max-roe-svg"
      >
        <title>Jauge max_roe [0, 0.40]</title>
        {/* Zone 0..0.15 (0% -> 37.5%) */}
        <rect
          x={BAR_X0}
          y="8"
          width={wSafe}
          height="10"
          rx="2"
          fill="var(--accent-emerald)"
          opacity="0.6"
        />
        {/* Zone 0.15..0.30 (37.5% -> 75%) */}
        <rect
          x={BAR_X0 + wSafe}
          y="8"
          width={wWarn}
          height="10"
          fill="var(--accent-poly)"
          opacity="0.65"
        />
        {/* Zone 0.30..0.40 (75% -> 100%) */}
        <rect
          x={BAR_X0 + wSafe + wWarn}
          y="8"
          width={wDanger}
          height="10"
          rx="2"
          fill="var(--accent-rose)"
          opacity="0.72"
        />

        {/* Graduations alignées dans le même repère SVG exact */}
        {ticks.map((tick) => (
          <g key={tick.pct} data-tick-pct={tick.pct}>
            <line
              x1={tick.x}
              y1="19"
              x2={tick.x}
              y2="24"
              stroke="var(--border-control)"
              strokeWidth="1"
            />
            <text
              x={tick.x}
              y="36"
              textAnchor={tick.anchor}
              fill="var(--text-muted)"
              fontSize="9.5"
              fontFamily="var(--font-mono)"
            >
              {tick.label}
            </text>
          </g>
        ))}

        {/* Curseur */}
        <line
          x1={markerX}
          y1="3"
          x2={markerX}
          y2="23"
          stroke="var(--text-primary)"
          strokeWidth="2.5"
        />
      </svg>
    </div>
  );
}

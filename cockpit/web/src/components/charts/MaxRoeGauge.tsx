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

export function MaxRoeGauge({ value }: MaxRoeGaugeProps) {
  const zone = classifyMaxRoe(value);
  const clamped = Number.isFinite(value)
    ? Math.max(0, Math.min(0.4, value))
    : 0.4;
  const pct = (clamped / 0.4) * 100;
  const markerX = 8 + (pct / 100) * 284;

  return (
    <div
      className="stack"
      style={{ gap: "6px" }}
      role="meter"
      aria-label="Jauge max_roe cuda-cufft"
      aria-valuemin={0}
      aria-valuemax={0.4}
      aria-valuenow={Number.isFinite(value) ? value : 0.4}
      aria-valuetext={`${Number.isFinite(value) ? value.toFixed(4) : "NaN"} (${zone.label})`}
    >
      <div className="row" style={{ justifyContent: "space-between" }}>
        <span className="mono-num" style={{ fontSize: "0.84rem" }}>
          max_roe :{" "}
          <strong>{Number.isFinite(value) ? value.toFixed(4) : "NaN"}</strong>
        </span>
        <StatusBadge variant={zone.badgeVariant} label={zone.label} />
      </div>

      <svg
        width="300"
        height="26"
        viewBox="0 0 300 26"
        aria-hidden="true"
        style={{ width: "100%", height: "26px" }}
      >
        <title>Jauge max_roe [0, 0.40]</title>
        {/* Zone 0..0.15 (37.5%) */}
        <rect
          x="8"
          y="8"
          width="106.5"
          height="10"
          rx="3"
          fill="var(--accent-emerald)"
          opacity="0.55"
        />
        {/* Zone 0.15..0.30 (37.5%) */}
        <rect
          x="114.5"
          y="8"
          width="106.5"
          height="10"
          fill="var(--accent-poly)"
          opacity="0.6"
        />
        {/* Zone 0.30..0.40 (25%) */}
        <rect
          x="221"
          y="8"
          width="71"
          height="10"
          rx="3"
          fill="var(--accent-rose)"
          opacity="0.7"
        />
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

      <div
        className="row mono-num"
        style={{
          justifyContent: "space-between",
          fontSize: "0.7rem",
          color: "var(--text-muted)",
        }}
      >
        <span>0.00</span>
        <span>0.15</span>
        <span>0.30</span>
        <span>0.40 (limite)</span>
      </div>
    </div>
  );
}

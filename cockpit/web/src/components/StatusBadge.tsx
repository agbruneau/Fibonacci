import type { ReactElement } from "react";

export type BadgeVariant =
  | "ready"
  | "stale"
  | "missing"
  | "unavailable"
  | "succeeded"
  | "running"
  | "queued"
  | "preflight"
  | "waiting_lock"
  | "verifying"
  | "canceling"
  | "failed"
  | "verify_failed"
  | "timed_out"
  | "canceled"
  | "skipped"
  | "0cu"
  | "colab"
  | "binary_stale"
  | "compute_ms_includes_io"
  | "compute_ms_null"
  | "parity_ok"
  | "parity_fail"
  | "cpu"
  | "poly"
  | "gpu";

interface BadgeSpec {
  tone: "emerald" | "poly" | "rose" | "cpu" | "gpu" | "colab" | "neutral";
  defaultLabel: string;
  icon:
    | "check"
    | "warn"
    | "cross"
    | "ban"
    | "pulse"
    | "shield"
    | "clock"
    | "cloud"
    | "info";
}

const BADGE_SPECS: Record<BadgeVariant, BadgeSpec> = {
  ready: { tone: "emerald", defaultLabel: "Prêt", icon: "check" },
  stale: { tone: "poly", defaultLabel: "Périmé", icon: "warn" },
  missing: { tone: "rose", defaultLabel: "Manquant", icon: "cross" },
  unavailable: { tone: "neutral", defaultLabel: "Indisponible", icon: "ban" },
  succeeded: { tone: "emerald", defaultLabel: "Réussi", icon: "check" },
  running: { tone: "cpu", defaultLabel: "En cours", icon: "pulse" },
  queued: { tone: "neutral", defaultLabel: "En file", icon: "clock" },
  preflight: { tone: "cpu", defaultLabel: "Pré-vol", icon: "clock" },
  waiting_lock: { tone: "poly", defaultLabel: "Attente verrou", icon: "clock" },
  verifying: { tone: "gpu", defaultLabel: "Vérification", icon: "shield" },
  canceling: { tone: "poly", defaultLabel: "Annulation", icon: "warn" },
  failed: { tone: "rose", defaultLabel: "Échec", icon: "cross" },
  verify_failed: {
    tone: "rose",
    defaultLabel: "Échec vérification",
    icon: "cross",
  },
  timed_out: { tone: "poly", defaultLabel: "Délai dépassé", icon: "clock" },
  canceled: { tone: "neutral", defaultLabel: "Annulé", icon: "ban" },
  skipped: { tone: "neutral", defaultLabel: "Ignoré", icon: "ban" },
  "0cu": {
    tone: "emerald",
    defaultLabel: "0 CU — Mode local strict",
    icon: "shield",
  },
  colab: {
    tone: "colab",
    defaultLabel: "Colab Opt-in",
    icon: "cloud",
  },
  binary_stale: {
    tone: "poly",
    defaultLabel: "Binaire périmé",
    icon: "warn",
  },
  compute_ms_includes_io: {
    tone: "poly",
    defaultLabel: "compute_ms inclut I/O",
    icon: "info",
  },
  compute_ms_null: {
    tone: "neutral",
    defaultLabel: "compute_ms N/A",
    icon: "info",
  },
  parity_ok: {
    tone: "emerald",
    defaultLabel: "PARITÉ UNANIME",
    icon: "shield",
  },
  parity_fail: {
    tone: "rose",
    defaultLabel: "DISCORDANCE",
    icon: "cross",
  },
  cpu: { tone: "cpu", defaultLabel: "FibCPU", icon: "info" },
  poly: { tone: "poly", defaultLabel: "FibPolyglotte", icon: "info" },
  gpu: { tone: "gpu", defaultLabel: "FibGPU", icon: "info" },
};

function renderBadgeIcon(icon: BadgeSpec["icon"]): ReactElement {
  switch (icon) {
    case "check":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M3 8.5L6.5 12L13 4.5"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      );
    case "warn":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M8 2L14.5 13.5H1.5L8 2Z"
            stroke="currentColor"
            strokeWidth="1.6"
            strokeLinejoin="round"
          />
          <path
            d="M8 6.5V9.5M8 11.5V12"
            stroke="currentColor"
            strokeWidth="1.6"
            strokeLinecap="round"
          />
        </svg>
      );
    case "cross":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M4 4L12 12M12 4L4 12"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
          />
        </svg>
      );
    case "ban":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <circle
            cx="8"
            cy="8"
            r="5.5"
            stroke="currentColor"
            strokeWidth="1.6"
          />
          <path
            d="M4.2 11.8L11.8 4.2"
            stroke="currentColor"
            strokeWidth="1.6"
          />
        </svg>
      );
    case "pulse":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M1.5 8H4.5L6.5 3.5L9.5 12.5L11.5 8H14.5"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      );
    case "shield":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M8 1.5L13.5 4V8.2C13.5 11.2 11.2 13.6 8 14.5C4.8 13.6 2.5 11.2 2.5 8.2V4L8 1.5Z"
            stroke="currentColor"
            strokeWidth="1.6"
            strokeLinejoin="round"
          />
        </svg>
      );
    case "clock":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <circle
            cx="8"
            cy="8"
            r="5.5"
            stroke="currentColor"
            strokeWidth="1.6"
          />
          <path
            d="M8 5V8.5L10.5 10"
            stroke="currentColor"
            strokeWidth="1.6"
            strokeLinecap="round"
          />
        </svg>
      );
    case "cloud":
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M4.5 12.5H12a2.5 2.5 0 0 0 .3-4.98A4 4 0 0 0 4.6 6.2 2.8 2.8 0 0 0 4.5 12.5Z"
            stroke="currentColor"
            strokeWidth="1.5"
            strokeLinejoin="round"
          />
        </svg>
      );
    case "info":
    default:
      return (
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
        >
          <circle
            cx="8"
            cy="8"
            r="5.5"
            stroke="currentColor"
            strokeWidth="1.6"
          />
          <path
            d="M8 7V11M8 5V5.4"
            stroke="currentColor"
            strokeWidth="1.6"
            strokeLinecap="round"
          />
        </svg>
      );
  }
}

export interface StatusBadgeProps {
  variant: BadgeVariant;
  label?: string;
  title?: string;
  className?: string;
}

export function StatusBadge({
  variant,
  label,
  title,
  className,
}: StatusBadgeProps) {
  const spec = BADGE_SPECS[variant];
  const text = label && label.trim().length > 0 ? label : spec.defaultLabel;

  return (
    <span
      className={`status-badge status-badge--${spec.tone}${className ? ` ${className}` : ""}`}
      title={title}
      data-badge-variant={variant}
    >
      {renderBadgeIcon(spec.icon)}
      <span>{text}</span>
    </span>
  );
}

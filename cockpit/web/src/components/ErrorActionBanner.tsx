import type { ErrorCode } from "../types/api";
import { StatusBadge } from "./StatusBadge";

export type ErrorActionId =
  | "apply_max_supported_n"
  | "switch_cuda_ntt"
  | "enable_allow_slow_fp64"
  | "build_missing_target"
  | "enable_no_fibcpu"
  | "open_colab_doctor"
  | "colab_stop_all"
  | "confirm_override_warnings";

export interface ErrorActionBannerProps {
  code: ErrorCode;
  message: string;
  commandPreview?: string;
  stderrExcerpt?: string;
  maxSupportedN?: string;
  suggestedActions?: string[];
  onAction?: (action: ErrorActionId, payload?: { maxSupportedN?: string }) => void;
}

interface ActionDescriptor {
  id: ErrorActionId;
  label: string;
  variant?: "primary" | "danger" | "default";
}

function resolveActions(props: ErrorActionBannerProps): ActionDescriptor[] {
  const { code, maxSupportedN, suggestedActions = [] } = props;
  const actions: ActionDescriptor[] = [];
  const pushUnique = (desc: ActionDescriptor) => {
    if (!actions.some((a) => a.id === desc.id)) {
      actions.push(desc);
    }
  };

  if (code === "ERR_PREFLIGHT_VRAM") {
    if (maxSupportedN) {
      pushUnique({
        id: "apply_max_supported_n",
        label: `Relancer avec N = ${maxSupportedN}`,
        variant: "primary",
      });
    } else {
      pushUnique({
        id: "switch_cuda_ntt",
        label: "Basculer vers cuda-ntt",
        variant: "primary",
      });
    }
  }

  if (code === "ERR_SLOW_FP64") {
    pushUnique({
      id: "enable_allow_slow_fp64",
      label: "Activer --allow-slow-fp64",
      variant: "primary",
    });
    pushUnique({
      id: "switch_cuda_ntt",
      label: "Basculer vers cuda-ntt",
    });
  }

  if (code === "ERR_BINARY_MISSING") {
    pushUnique({
      id: "build_missing_target",
      label: "Compiler la cible manquante",
      variant: "primary",
    });
    pushUnique({
      id: "enable_no_fibcpu",
      label: "Activer --no-fibcpu",
    });
  }

  if (code === "ERR_WARNING_CONFIRM_REQUIRED") {
    pushUnique({
      id: "confirm_override_warnings",
      label: "Confirmer override_warnings",
      variant: "primary",
    });
  }

  if (code === "ERR_COLAB_AUTH") {
    pushUnique({
      id: "open_colab_doctor",
      label: "Lancer colab doctor",
      variant: "primary",
    });
  }

  if (code === "ERR_COLAB_RATE_LIMIT") {
    pushUnique({
      id: "colab_stop_all",
      label: "Arrêter toutes les sessions Colab",
      variant: "danger",
    });
  }

  for (const suggested of suggestedActions) {
    if (suggested === "apply_max_supported_n" && maxSupportedN) {
      pushUnique({
        id: "apply_max_supported_n",
        label: `Relancer avec N = ${maxSupportedN}`,
        variant: "primary",
      });
    } else if (suggested === "switch_cuda_ntt") {
      pushUnique({
        id: "switch_cuda_ntt",
        label: "Basculer vers cuda-ntt",
      });
    } else if (suggested === "enable_allow_slow_fp64") {
      pushUnique({
        id: "enable_allow_slow_fp64",
        label: "Activer --allow-slow-fp64",
      });
    } else if (suggested === "build_missing_target") {
      pushUnique({
        id: "build_missing_target",
        label: "Compiler la cible manquante",
      });
    } else if (suggested === "enable_no_fibcpu") {
      pushUnique({
        id: "enable_no_fibcpu",
        label: "Activer --no-fibcpu",
      });
    }
  }

  return actions;
}

export function ErrorActionBanner(props: ErrorActionBannerProps) {
  const { code, message, commandPreview, stderrExcerpt, maxSupportedN, onAction } =
    props;
  const actions = resolveActions(props);

  return (
    <div className="banner banner--error" role="alert">
      <div className="row" style={{ justifyContent: "space-between" }}>
        <div className="row">
          <StatusBadge variant="failed" label={code} />
          <strong>{message}</strong>
        </div>
      </div>

      {commandPreview && (
        <div className="mono-num" style={{ fontSize: "0.78rem", color: "var(--text-secondary)" }}>
          Commande : <code>{commandPreview}</code>
        </div>
      )}

      {stderrExcerpt && (
        <pre className="log-viewer" style={{ maxHeight: "120px", margin: 0 }}>
          {stderrExcerpt}
        </pre>
      )}

      {actions.length > 0 && (
        <div className="row">
          {actions.map((act) => (
            <button
              key={act.id}
              type="button"
              className={`btn btn--sm${act.variant === "primary" ? " btn--primary" : act.variant === "danger" ? " btn--danger" : ""}`}
              onClick={() => onAction?.(act.id, { maxSupportedN })}
            >
              {act.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

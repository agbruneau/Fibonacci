import {
  isErrorActionId,
  type ErrorActionId,
  type ErrorCode,
} from "../types/api";
import { StatusBadge } from "./StatusBadge";

export type { ErrorActionId };

export interface ErrorActionBannerProps {
  code: ErrorCode;
  message: string;
  commandPreview?: string;
  stderrExcerpt?: string;
  maxSupportedN?: string;
  suggestedActions?: readonly (ErrorActionId | string)[];
  onAction?: (action: ErrorActionId, payload?: { maxSupportedN?: string }) => void;
}

interface ActionDescriptor {
  id: ErrorActionId;
  label: string;
  variant?: "primary" | "danger" | "default";
}

function descriptorForAction(
  id: ErrorActionId,
  maxSupportedN?: string,
  preferredVariant?: "primary" | "danger" | "default",
): ActionDescriptor {
  switch (id) {
    case "apply_max_supported_n":
      return {
        id,
        label: maxSupportedN
          ? `Relancer avec N = ${maxSupportedN}`
          : "Appliquer le N maximal supporté",
        variant: preferredVariant ?? "primary",
      };
    case "switch_cuda_ntt":
      return {
        id,
        label: "Basculer vers cuda-ntt",
        variant: preferredVariant,
      };
    case "enable_allow_slow_fp64":
      return {
        id,
        label: "Activer --allow-slow-fp64",
        variant: preferredVariant,
      };
    case "build_missing_target":
      return {
        id,
        label: "Compiler la cible manquante",
        variant: preferredVariant,
      };
    case "enable_no_fibcpu":
      return {
        id,
        label: "Activer --no-fibcpu",
        variant: preferredVariant,
      };
    case "confirm_override_warnings":
      return {
        id,
        label: "Confirmer malgré l'avertissement",
        variant: preferredVariant ?? "primary",
      };
    case "open_colab_optin":
      return {
        id,
        label: "Ouvrir Colab Opt-in",
        variant: preferredVariant ?? "primary",
      };
    case "open_colab_doctor":
      return {
        id,
        label: "Lancer colab doctor",
        variant: preferredVariant ?? "primary",
      };
    case "colab_stop_all":
      return {
        id,
        label: "Arrêter toutes les sessions Colab",
        variant: preferredVariant ?? "danger",
      };
    case "confirm_budget_override":
      return {
        id,
        label: "Confirmer dépassement budgétaire",
        variant: preferredVariant ?? "primary",
      };
    case "reduce_n":
      return {
        id,
        label: "Réduire N",
        variant: preferredVariant,
      };
    case "increase_timeout":
      return {
        id,
        label: "Augmenter le délai (timeout)",
        variant: preferredVariant,
      };
    case "adjust_threads":
      return {
        id,
        label: "Ajuster le nombre de threads",
        variant: preferredVariant,
      };
    case "adjust_memory_limit":
      return {
        id,
        label: "Ajuster la limite mémoire",
        variant: preferredVariant,
      };
    case "use_colab_gpu":
      return {
        id,
        label: "Ouvrir FibGPU Colab (0 CU)",
        variant: preferredVariant,
      };
    case "use_larger_colab_gpu":
      return {
        id,
        label: "Choisir un GPU Colab plus grand",
        variant: preferredVariant,
      };
  }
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
      pushUnique(
        descriptorForAction("apply_max_supported_n", maxSupportedN, "primary"),
      );
    } else {
      pushUnique(
        descriptorForAction("switch_cuda_ntt", maxSupportedN, "primary"),
      );
    }
  }

  if (code === "ERR_SLOW_FP64") {
    pushUnique(
      descriptorForAction("enable_allow_slow_fp64", maxSupportedN, "primary"),
    );
    pushUnique(descriptorForAction("switch_cuda_ntt", maxSupportedN));
  }

  if (code === "ERR_BINARY_MISSING") {
    pushUnique(
      descriptorForAction("build_missing_target", maxSupportedN, "primary"),
    );
    pushUnique(descriptorForAction("enable_no_fibcpu", maxSupportedN));
  }

  if (code === "ERR_WARNING_CONFIRM_REQUIRED") {
    pushUnique(
      descriptorForAction("confirm_override_warnings", maxSupportedN, "primary"),
    );
  }

  if (code === "ERR_COLAB_DISABLED") {
    pushUnique(
      descriptorForAction("open_colab_optin", maxSupportedN, "primary"),
    );
  }

  if (code === "ERR_COLAB_AUTH") {
    pushUnique(
      descriptorForAction("open_colab_doctor", maxSupportedN, "primary"),
    );
  }

  if (code === "ERR_COLAB_RATE_LIMIT") {
    pushUnique(descriptorForAction("colab_stop_all", maxSupportedN, "danger"));
  }

  if (code === "ERR_COLAB_BUDGET") {
    pushUnique(
      descriptorForAction("confirm_budget_override", maxSupportedN, "primary"),
    );
  }

  if (code === "ERR_TIMEOUT") {
    pushUnique(descriptorForAction("increase_timeout", maxSupportedN));
  }

  if (code === "ERR_PREFLIGHT_RAM") {
    pushUnique(descriptorForAction("reduce_n", maxSupportedN));
  }

  for (const suggested of suggestedActions) {
    if (isErrorActionId(suggested)) {
      pushUnique(descriptorForAction(suggested, maxSupportedN));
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
      <div className="row justify-between">
        <div className="row">
          <StatusBadge variant="failed" label={code} />
          <strong>{message}</strong>
        </div>
      </div>

      {commandPreview && (
        <div className="mono-num text-xs text-secondary">
          Commande : <code>{commandPreview}</code>
        </div>
      )}

      {stderrExcerpt && (
        <pre className="log-viewer log-viewer--compact">{stderrExcerpt}</pre>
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

import type { ReactNode } from "react";
import type { ColabAccelerator } from "../types/api";
import { ModalDialog } from "./ModalDialog";
import { StatusBadge } from "./StatusBadge";

export interface ColabConfirmModalProps {
  open: boolean;
  title?: string;
  target?: "colab" | "hybrid" | string;
  accelerator: ColabAccelerator | "auto" | "none";
  colabGpu?: string;
  colabCpuWorkers?: number;
  maxCu?: number;
  hardMaxCu?: boolean;
  estimateText: string;
  overBudget: boolean;
  budgetOverrideConfirmed: boolean;
  onToggleBudgetOverride: (checked: boolean) => void;
  onConfirm: () => void;
  onClose: () => void;
  confirming?: boolean;
  details?: ReactNode;
}

export function ColabConfirmModal({
  open,
  title = "Confirmation exécution Google Colab (CU opt-in)",
  target,
  accelerator,
  colabGpu,
  colabCpuWorkers,
  maxCu,
  hardMaxCu,
  estimateText,
  overBudget,
  budgetOverrideConfirmed,
  onToggleBudgetOverride,
  onConfirm,
  onClose,
  confirming = false,
  details,
}: ColabConfirmModalProps) {
  const confirmDisabled =
    confirming || (overBudget && !budgetOverrideConfirmed);

  return (
    <ModalDialog
      open={open}
      title={title}
      onClose={onClose}
      footer={
        <>
          <button
            type="button"
            className="btn btn--ghost"
            onClick={onClose}
            disabled={confirming}
          >
            Annuler
          </button>
          <button
            type="button"
            className="btn btn--colab"
            disabled={confirmDisabled}
            onClick={onConfirm}
          >
            {confirming
              ? "Lancement..."
              : "Confirmer et lancer (confirmed_cu_optin)"}
          </button>
        </>
      }
    >
      <div className="banner banner--colab">
        <div className="row justify-between">
          <StatusBadge variant="colab" label={`Accélérateur : ${accelerator}`} />
          <span className="mono-num text-colab font-semibold">
            {estimateText}
          </span>
        </div>
        {(target || colabGpu || colabCpuWorkers !== undefined || maxCu !== undefined) && (
          <div className="row mono-num text-xs text-secondary">
            {target && <span>cible={target}</span>}
            {colabGpu && <span>colab_gpu={colabGpu}</span>}
            {colabCpuWorkers !== undefined && (
              <span>colab_cpu_workers={colabCpuWorkers}</span>
            )}
            {maxCu !== undefined && (
              <span>
                max_cu={maxCu.toFixed(2)}
                {hardMaxCu ? " (coupe-circuit strict)" : ""}
              </span>
            )}
          </div>
        )}
        <p className="text-sm text-secondary m-0">
          Cette action consomme des Compute Units (CU) Google Colab et requiert
          votre confirmation explicite (<code>confirmed_cu_optin</code>).
        </p>
      </div>

      {details}

      {overBudget && (
        <div className="banner banner--warn" role="alert">
          <strong className="text-sm">
            Blocage souple budgétaire atteint
          </strong>
          <label className="check-pill">
            <input
              type="checkbox"
              checked={budgetOverrideConfirmed}
              onChange={(e) => onToggleBudgetOverride(e.target.checked)}
            />
            <span>
              Je confirme le dépassement du plafond budgétaire (
              <code>budget_override_confirmed</code>)
            </span>
          </label>
        </div>
      )}
    </ModalDialog>
  );
}

import { useEffect, useId, useRef, type ReactElement } from 'react';
import { AlertIcon } from './Icons';

export interface ColabConfirmSummary {
  actionLabel: string;
  gpuTier: string;
  estimatedMaxCu: number;
  derivedTimeoutSec?: string | number;
  burnRateCuHour?: number;
  balanceCu?: number;
  extraNote?: string;
}

export interface ColabConfirmModalProps {
  open: boolean;
  summary: ColabConfirmSummary | null;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * Native <dialog> confirmation gate (SEC-CKP-08):
 * - showModal() + closedby="closerequest" (Esc closes; backdrop click cannot dismiss/confirm)
 * - aria-labelledby + <h1> + <form method="dialog">
 * - autoFocus on safe "Annuler" button
 * - Resets dialog.returnValue = '' on close
 * - ZERO redundant role="dialog" or aria-modal attributes
 */
export function ColabConfirmModal({
  open,
  summary,
  onConfirm,
  onCancel,
}: ColabConfirmModalProps): ReactElement {
  const dialogRef = useRef<HTMLDialogElement | null>(null);
  const cancelBtnRef = useRef<HTMLButtonElement | null>(null);
  const titleId = useId();

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    dialog.setAttribute('closedby', 'closerequest');
  }, []);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && summary) {
      if (!dialog.open) {
        dialog.returnValue = '';
        dialog.showModal();
      }
      cancelBtnRef.current?.focus();
    } else if (dialog.open) {
      dialog.returnValue = '';
      dialog.close();
    }
  }, [open, summary]);

  const handleClose = (): void => {
    const dialog = dialogRef.current;
    const outcome = dialog?.returnValue ?? '';
    if (dialog) {
      dialog.returnValue = '';
    }
    if (outcome === 'confirm') {
      onConfirm();
    } else {
      onCancel();
    }
  };

  const balancePct =
    summary && summary.balanceCu !== undefined && summary.balanceCu > 0
      ? Math.min(100, (summary.estimatedMaxCu / summary.balanceCu) * 100)
      : null;

  return (
    <dialog ref={dialogRef} aria-labelledby={titleId} onClose={handleClose}>
      {summary && (
        <form method="dialog" className="modal-card">
          <div className="modal-header">
            <AlertIcon className="text-accent" />
            <h1 id={titleId} className="modal-title">
              Confirmation de dépense Google Colab (CU)
            </h1>
          </div>

          <p className="text-sm text-secondary">
            Cette opération engage des unités de calcul (CU) Google Colab via{' '}
            <code>--yes-spend-cu</code>. Vérifiez le plafond avant de confirmer.
          </p>

          <div className="modal-metrics">
            <div className="telemetry-cell">
              <span className="telemetry-label">Action demandée</span>
              <span className="telemetry-value">{summary.actionLabel}</span>
            </div>
            <div className="telemetry-cell">
              <span className="telemetry-label">Tier GPU cible</span>
              <span className="telemetry-value">{summary.gpuTier}</span>
            </div>
            <div className="telemetry-cell">
              <span className="telemetry-label">Plafond max (--max-cu)</span>
              <span className="telemetry-value text-accent">
                {summary.estimatedMaxCu.toFixed(2)} CU
              </span>
            </div>
            <div className="telemetry-cell">
              <span className="telemetry-label">Timeout dérivé</span>
              <span className="telemetry-value">
                {summary.derivedTimeoutSec !== undefined && summary.derivedTimeoutSec !== ''
                  ? `${summary.derivedTimeoutSec} s`
                  : 'Automatique'}
              </span>
            </div>
            <div className="telemetry-cell">
              <span className="telemetry-label">Part du solde réel</span>
              <span className="telemetry-value">
                {summary.balanceCu !== undefined && balancePct !== null
                  ? `${balancePct.toFixed(1)} % (solde ${summary.balanceCu.toFixed(2)} CU)`
                  : 'Solde non mesuré'}
              </span>
            </div>
            <div className="telemetry-cell">
              <span className="telemetry-label">Taux horaire (--burn-rate)</span>
              <span className="telemetry-value">
                {summary.burnRateCuHour !== undefined
                  ? `${summary.burnRateCuHour.toFixed(2)} CU/h`
                  : 'Mesuré par fibcolab'}
              </span>
            </div>
          </div>

          {summary.extraNote && (
            <div className="banner banner-warn">
              <span className="text-xs">{summary.extraNote}</span>
            </div>
          )}

          <div className="modal-actions">
            <button
              ref={cancelBtnRef}
              type="submit"
              value="cancel"
              className="btn btn-secondary"
              autoFocus
            >
              Annuler
            </button>
            <button type="submit" value="confirm" className="btn btn-primary">
              Confirmer la dépense (≤ {summary.estimatedMaxCu.toFixed(2)} CU)
            </button>
          </div>
        </form>
      )}
    </dialog>
  );
}

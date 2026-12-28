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
  currency?: 'CU' | 'USD';
  provider?: 'colab' | 'ssh';
  sshHost?: string;
  hourlyRateUsd?: number;
  estimatedMaxUsd?: number;
  manualTeardownNotice?: string;
}

export interface ColabConfirmModalProps {
  open: boolean;
  summary: ColabConfirmSummary | null;
  onConfirm: () => void;
  onCancel: () => void;
}

const DEFAULT_SSH_TEARDOWN_NOTICE =
  "RAPPEL : FibColab purge /dev/shm et le spill distant, mais n'appelle aucune API cloud fournisseur. Arrêtez ou résiliez manuellement votre VM SSH externe dans votre console fournisseur pour stopper la facturation horaire USD.";

/**
 * Native <dialog> confirmation gate (SEC-CKP-08 / SEC-P2-02):
 * - Unified CU (Google Colab) and USD (SSH VM) cost barrier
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

  const isUsd = summary?.currency === 'USD' || summary?.provider === 'ssh';
  const maxCeiling = isUsd ? (summary?.estimatedMaxUsd ?? summary?.estimatedMaxCu ?? 0) : (summary?.estimatedMaxCu ?? 0);
  const unit = isUsd ? 'USD' : 'CU';

  const balancePct =
    !isUsd && summary && summary.balanceCu !== undefined && summary.balanceCu > 0
      ? Math.min(100, (summary.estimatedMaxCu / summary.balanceCu) * 100)
      : null;

  return (
    <dialog ref={dialogRef} aria-labelledby={titleId} onClose={handleClose}>
      {summary && (
        <form method="dialog" className="modal-card">
          <div className="modal-header">
            <AlertIcon className="text-accent" />
            <h1 id={titleId} className="modal-title">
              {isUsd
                ? 'Confirmation de dépense VM SSH (USD)'
                : 'Confirmation de dépense Google Colab (CU)'}
            </h1>
          </div>

          <p className="text-sm text-secondary">
            {isUsd ? (
              <>
                Cette opération ouvre une connexion SSH externe facturée à l&apos;heure via{' '}
                <code>--yes-spend-usd</code>. Vérifiez le plafond USD avant de confirmer.
              </>
            ) : (
              <>
                Cette opération engage des unités de calcul (CU) Google Colab via{' '}
                <code>--yes-spend-cu</code>. Vérifiez le plafond avant de confirmer.
              </>
            )}
          </p>

          <div className="modal-metrics">
            <div className="telemetry-cell">
              <span className="telemetry-label">Action demandée</span>
              <span className="telemetry-value">{summary.actionLabel}</span>
            </div>
            <div className="telemetry-cell">
              <span className="telemetry-label">{isUsd ? 'Hôte SSH cible' : 'Tier GPU cible'}</span>
              <span className="telemetry-value">
                {isUsd ? (summary.sshHost || summary.gpuTier || 'ssh') : summary.gpuTier}
              </span>
            </div>
            <div className="telemetry-cell">
              <span className="telemetry-label">
                {isUsd ? 'Plafond max (--max-usd)' : 'Plafond max (--max-cu)'}
              </span>
              <span className="telemetry-value text-accent">
                {maxCeiling.toFixed(2)} {unit}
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
            {isUsd ? (
              <>
                <div className="telemetry-cell">
                  <span className="telemetry-label">Taux horaire (--hourly-rate-usd)</span>
                  <span className="telemetry-value">
                    {summary.hourlyRateUsd !== undefined
                      ? `${summary.hourlyRateUsd.toFixed(2)} USD/h`
                      : 'Requis'}
                  </span>
                </div>
                <div className="telemetry-cell">
                  <span className="telemetry-label">Devise &amp; fournisseur</span>
                  <span className="telemetry-value">USD · SSH VM externe</span>
                </div>
              </>
            ) : (
              <>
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
              </>
            )}
          </div>

          {isUsd && (
            <div className="banner banner-warn">
              <span className="text-xs">
                {summary.manualTeardownNotice ?? DEFAULT_SSH_TEARDOWN_NOTICE}
              </span>
            </div>
          )}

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
              Confirmer la dépense (≤ {maxCeiling.toFixed(2)} {unit})
            </button>
          </div>
        </form>
      )}
    </dialog>
  );
}

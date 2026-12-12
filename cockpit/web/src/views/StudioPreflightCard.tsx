import { formatBytesIEC } from "../lib/format";
import type { ValidationWarning } from "../lib/validators";
import type { PreflightResult } from "../types/api";

export interface StudioPreflightCardProps {
  preflight: PreflightResult | null;
  estFibcLocal: string | null;
  clientWarnings: readonly ValidationWarning[];
  hasBlockingWarning: boolean;
  overrideWarnings: boolean;
  onOverrideWarningsChange: (next: boolean) => void;
  onCheckPreflight: () => void;
  canSubmit: boolean;
  submitting: boolean;
  selectedTargetCount: number;
  isRunning: boolean;
  onCancel: () => void;
}

export function StudioPreflightCard({
  preflight,
  estFibcLocal,
  clientWarnings,
  hasBlockingWarning,
  overrideWarnings,
  onOverrideWarningsChange,
  onCheckPreflight,
  canSubmit,
  submitting,
  selectedTargetCount,
  isRunning,
  onCancel,
}: StudioPreflightCardProps) {
  return (
    <section className="card bp-frame" aria-label="Pré-vol et estimations">
      <div className="row justify-between">
        <h2 className="card-title">Pré-vol &amp; Estimations</h2>
        <button
          type="button"
          className="btn btn--sm"
          onClick={onCheckPreflight}
        >
          Évaluer pré-vol
        </button>
      </div>

      <div className="stack gap-1 mono-num text-xs">
        <div>
          Taille .fibc :{" "}
          <strong>
            {preflight
              ? formatBytesIEC(preflight.est_fibc_bytes)
              : (estFibcLocal ?? "—")}
          </strong>
        </div>
        <div>
          RAM max estimée :{" "}
          <strong>
            {preflight ? formatBytesIEC(preflight.est_max_ram_bytes) : "—"}
          </strong>
        </div>
        <div>
          VRAM estimée :{" "}
          <strong>
            {preflight ? formatBytesIEC(preflight.est_vram_bytes) : "—"}
          </strong>
        </div>
        <div>
          Verrous requis :{" "}
          <strong>
            {preflight && preflight.required_locks.length > 0
              ? preflight.required_locks.join(", ")
              : "—"}
          </strong>
        </div>
        <div>
          Coût estimé : <strong>0.00 CU (Local)</strong>
        </div>
      </div>

      {(clientWarnings.length > 0 || (preflight?.warnings.length ?? 0) > 0) && (
        <div className="banner banner--warn" role="status">
          {clientWarnings.map((w) => (
            <div key={w.code} className="text-xs">
              <strong>{w.code}</strong> : {w.message}
            </div>
          ))}
          {preflight?.warnings.map((w, idx) => (
            <div key={`srv-${idx}`} className="text-xs">
              <strong>{w.code}</strong> : {w.message}
            </div>
          ))}
        </div>
      )}

      {hasBlockingWarning && (
        <label className="check-pill font-semibold">
          <input
            type="checkbox"
            checked={overrideWarnings}
            onChange={(e) => onOverrideWarningsChange(e.target.checked)}
          />
          <span>
            Confirmer l&apos;exécution malgré l&apos;avertissement de durée
          </span>
        </label>
      )}

      <div className="row mt-2">
        <button
          type="submit"
          className="btn btn--primary"
          disabled={!canSubmit}
        >
          {submitting
            ? "Lancement..."
            : `Lancer (${selectedTargetCount} cible(s))`}
        </button>

        {isRunning && (
          <button
            type="button"
            className="btn btn--danger"
            onClick={onCancel}
          >
            Annuler
          </button>
        )}
      </div>
    </section>
  );
}

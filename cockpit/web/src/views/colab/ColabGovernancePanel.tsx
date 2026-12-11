import { StatusBadge } from "../../components/StatusBadge";
import type { ColabStopAllResponse } from "../../types/api";

export interface ColabGovernancePanelProps {
  enabled: boolean;
  toggling: boolean;
  stopAllResult: ColabStopAllResponse | null;
  onToggleOptIn: (nextEnabled: boolean) => void;
  onEmergencyStopAll: () => void;
}

export function ColabGovernancePanel({
  enabled,
  toggling,
  stopAllResult,
  onToggleOptIn,
  onEmergencyStopAll,
}: ColabGovernancePanelProps) {
  return (
    <div className="stack">
      <section
        className="card card--colab"
        aria-label="Gouvernance Google Colab"
      >
        <div className="row justify-between">
          <div className="row">
            <label className="check-pill check-pill--colab font-semibold">
              <input
                type="checkbox"
                checked={enabled}
                disabled={toggling}
                onChange={(e) => onToggleOptIn(e.target.checked)}
              />
              <span>Activer Google Colab (consomme des CU)</span>
            </label>
            <StatusBadge
              variant={enabled ? "colab" : "0cu"}
              label={
                enabled ? "Opt-in Colab actif" : "0 CU — Mode local strict"
              }
            />
          </div>

          <button
            type="button"
            className="btn btn--danger btn--sm"
            onClick={onEmergencyStopAll}
          >
            Arrêter toutes les sessions Colab (stop-all)
          </button>
        </div>

        {stopAllResult && (
          <div
            className={`banner ${stopAllResult.remaining.length === 0 ? "banner--ok" : "banner--error"}`}
            role={stopAllResult.remaining.length === 0 ? "status" : "alert"}
          >
            {stopAllResult.remaining.length === 0 ? (
              <span>0 session restante</span>
            ) : (
              <span>
                Arrêt partiel (409) — arrêtées :{" "}
                {stopAllResult.stopped.join(", ") || "aucune"} · restantes :{" "}
                <strong>{stopAllResult.remaining.join(", ")}</strong>
              </span>
            )}
          </div>
        )}
      </section>

      {!enabled && (
        <section className="card">
          <p className="text-secondary m-0">
            Google Colab est désactivé par défaut (garantie{" "}
            <strong>0 CU</strong>). Aucun appel{" "}
            <code>/api/v1/colab/&#123;doctor,status,usage&#125;</code> n&apos;est
            émis tant que l&apos;interrupteur opt-in reste désactivé. Le bouton
            d&apos;arrêt d&apos;urgence <code>stop-all</code> demeure accessible
            en permanence.
          </p>
        </section>
      )}
    </div>
  );
}

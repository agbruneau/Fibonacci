import { StatusBadge } from "../../components/StatusBadge";
import type { ColabConfig, ColabDoctorResponse } from "../../types/api";
import type { ColabSessionsEventPayload } from "../../types/sse";

const PROXY_WARN_SEC = 3000;
const LOW_BALANCE_CU = 5;

export interface ColabSessionsPanelProps {
  config: ColabConfig;
  sessionData: ColabSessionsEventPayload | null;
  doctor: ColabDoctorResponse | null;
  checkMcp: boolean;
  onToggleCheckMcp: (checked: boolean) => void;
  onRefreshTelemetry: () => void;
  onResetCumulatedCu: () => void;
  onRunDoctor: () => void;
}

export function ColabSessionsPanel({
  config,
  sessionData,
  doctor,
  checkMcp,
  onToggleCheckMcp,
  onRefreshTelemetry,
  onResetCumulatedCu,
  onRunDoctor,
}: ColabSessionsPanelProps) {
  const cuBalance =
    sessionData !== null &&
    typeof sessionData.cu_balance === "number" &&
    Number.isFinite(sessionData.cu_balance) &&
    sessionData.cu_balance >= 0
      ? sessionData.cu_balance
      : null;

  const sessions = Array.isArray(sessionData?.sessions)
    ? sessionData.sessions
    : null;

  const isWarnBudget = config.cumulated_cu >= config.warn_cu;
  const isSoftBlocked = config.cumulated_cu >= config.soft_block_cu;
  const isLowBalance = cuBalance !== null && cuBalance < LOW_BALANCE_CU;

  return (
    <div className="stack">
      <section className="card card--colab" aria-label="Budget CU et sessions Colab">
        <div className="row justify-between">
          <h2 className="card-title">Budget CU &amp; Sessions actives</h2>
          <div className="row">
            <button
              type="button"
              className="btn btn--sm"
              onClick={onRefreshTelemetry}
            >
              Rafraîchir statut
            </button>
            <button
              type="button"
              className="btn btn--sm btn--ghost"
              onClick={onResetCumulatedCu}
            >
              Réinitialiser cumul CU
            </button>
          </div>
        </div>

        <div className="row mono-num text-sm">
          <span>
            Cumul local : <strong>{config.cumulated_cu.toFixed(2)} CU</strong>{" "}
            (alerte {config.warn_cu} CU / blocage {config.soft_block_cu} CU)
          </span>
          <span>
            Solde Colab :{" "}
            <strong>
              {cuBalance !== null ? `${cuBalance.toFixed(2)} CU` : "—"}
            </strong>
          </span>
        </div>

        {isWarnBudget && (
          <div className="banner banner--warn" role="status">
            <span>
              Alerte budgétaire : cumul {config.cumulated_cu.toFixed(2)} CU
              &ge; seuil d&apos;alerte ({config.warn_cu} CU).
            </span>
          </div>
        )}

        {isSoftBlocked && (
          <div className="banner banner--error" role="alert">
            <span>
              Blocage souple budgétaire ({config.soft_block_cu} CU atteint) :
              confirmation explicite <code>budget_override_confirmed</code>{" "}
              requise.
            </span>
          </div>
        )}

        {isLowBalance && (
          <div className="banner banner--warn" role="alert">
            <span>
              Solde CU bas ({cuBalance.toFixed(2)} CU &lt; {LOW_BALANCE_CU} CU).
            </span>
          </div>
        )}

        {sessions !== null && (
          <div className="stack gap-2" data-testid="colab-sessions-list">
            {sessions.length === 0 ? (
              <span className="text-xs text-secondary">
                Aucune session Colab active.
              </span>
            ) : (
              sessions.map((sess) => {
                const proxyWarning =
                  Boolean(sess.proxy_warning) || sess.age_sec >= PROXY_WARN_SEC;
                return (
                  <div key={sess.name} className="row justify-between">
                    <span className="mono-num text-xs">
                      <strong>{sess.name}</strong> ({sess.accelerator || "cpu"}) ·{" "}
                      {Math.floor(sess.age_sec / 60)} min
                    </span>
                    <div className="row">
                      {sess.orphan && (
                        <StatusBadge variant="failed" label="Session [?]" />
                      )}
                      {proxyWarning && (
                        <StatusBadge variant="stale" label="Proxy >= 50 min" />
                      )}
                    </div>
                  </div>
                );
              })
            )}
          </div>
        )}
      </section>

      <section className="card" aria-label="Diagnostic colab doctor">
        <h2 className="card-title">Diagnostic colab doctor</h2>
        <div className="row">
          <label className="check-pill">
            <input
              type="checkbox"
              checked={checkMcp}
              onChange={(e) => onToggleCheckMcp(e.target.checked)}
            />
            <span>--check-mcp (7e contrôle)</span>
          </label>
          <button type="button" className="btn btn--sm" onClick={onRunDoctor}>
            Exécuter colab doctor
          </button>
        </div>

        {doctor && (
          <div className="stack gap-2">
            {doctor.checks.map((chk) => (
              <div
                key={chk.name}
                className="row justify-between items-start"
              >
                <div className="stack gap-1">
                  <span className="mono-num text-xs">{chk.name}</span>
                  {chk.detail && (
                    <span className="mono-num text-xs text-secondary">
                      {chk.detail}
                    </span>
                  )}
                </div>
                <StatusBadge
                  variant={chk.ok ? "ready" : "failed"}
                  label={chk.ok ? "OK" : "Échec"}
                />
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

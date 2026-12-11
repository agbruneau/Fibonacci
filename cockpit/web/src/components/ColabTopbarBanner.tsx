import { useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import { StatusBadge } from "./StatusBadge";
import type { ColabStopAllResponse } from "../types/api";
import type { ColabSessionsEventPayload } from "../types/sse";

const PROXY_WARN_SEC = 3000; // 50 minutes (expiration proxy SSH < 60 min, K13)
const LOW_BALANCE_CU = 5;

export interface ColabTopbarBannerProps {
  colabEnabled: boolean;
  sessionData?: ColabSessionsEventPayload | null;
  onStopAllComplete?: (res: ColabStopAllResponse) => void;
}

export function extractStopAllConflict(
  err: unknown,
): ColabStopAllResponse | null {
  if (!(err instanceof ApiError) || err.status !== 409) {
    return null;
  }
  const candidate =
    (err.details as Partial<ColabStopAllResponse> | undefined) ??
    (() => {
      try {
        return JSON.parse(err.message) as Partial<ColabStopAllResponse>;
      } catch {
        return undefined;
      }
    })();

  if (
    candidate &&
    Array.isArray(candidate.stopped) &&
    Array.isArray(candidate.remaining)
  ) {
    return {
      stopped: candidate.stopped,
      remaining: candidate.remaining,
    };
  }
  return null;
}

export function ColabTopbarBanner({
  colabEnabled,
  sessionData = null,
  onStopAllComplete,
}: ColabTopbarBannerProps) {
  const [stopping, setStopping] = useState(false);
  const [stopNotice, setStopNotice] = useState<string | null>(null);
  const [stopError, setStopError] = useState<string | null>(null);
  const [stopConflict, setStopConflict] = useState<ColabStopAllResponse | null>(
    null,
  );

  const handleStopAll = async () => {
    setStopping(true);
    setStopNotice(null);
    setStopError(null);
    setStopConflict(null);
    try {
      const res = await cockpitApi.stopAllColab();
      if (res.remaining.length === 0) {
        setStopNotice("0 session restante");
      } else {
        setStopConflict(res);
      }
      onStopAllComplete?.(res);
    } catch (err) {
      const conflict = extractStopAllConflict(err);
      if (conflict) {
        setStopConflict(conflict);
        onStopAllComplete?.(conflict);
      } else {
        setStopError(
          err instanceof Error && err.message.trim().length > 0
            ? err.message
            : "Erreur réseau lors de l'arrêt d'urgence Colab",
        );
      }
    } finally {
      setStopping(false);
    }
  };

  const sessions = Array.isArray(sessionData?.sessions)
    ? sessionData.sessions
    : [];
  const orphanSessions = sessions.filter((s) => s.orphan);
  const expiringFromSessions = sessions.filter(
    (s) => Boolean(s.proxy_warning) || s.age_sec >= PROXY_WARN_SEC,
  );
  const expiringSessions =
    expiringFromSessions.length > 0
      ? expiringFromSessions
      : (sessionData?.proxy_warnings ?? []);
  const hasBalance =
    sessionData !== null &&
    typeof sessionData.cu_balance === "number" &&
    Number.isFinite(sessionData.cu_balance) &&
    sessionData.cu_balance >= 0;
  const lowBalance = hasBalance && sessionData.cu_balance < LOW_BALANCE_CU;

  return (
    <div className="row" data-testid="colab-topbar-banner">
      {!colabEnabled ? (
        <>
          <StatusBadge variant="0cu" />
          <button
            type="button"
            className="btn btn--danger btn--sm"
            disabled={stopping}
            aria-label="Arrêter toutes les sessions Colab"
            onClick={() => void handleStopAll()}
          >
            {stopping ? "Arrêt..." : "Stop Colab"}
          </button>
        </>
      ) : (
        <>
          <StatusBadge
            variant={lowBalance ? "stale" : "gpu"}
            label={
              hasBalance
                ? `Colab Opt-in · ${sessionData.cu_balance.toFixed(2)} CU`
                : "Colab Opt-in actif"
            }
          />

          {lowBalance && (
            <StatusBadge
              variant="stale"
              label="Solde CU bas (< 5 CU)"
            />
          )}

          {sessions.length > 0 && (
            <span className="mono-num" style={{ fontSize: "0.78rem" }}>
              Sessions : {sessions.length}
            </span>
          )}

          {orphanSessions.length > 0 && (
            <StatusBadge
              variant="failed"
              label={`Orphelin [?] (${orphanSessions.length})`}
            />
          )}

          {expiringSessions.length > 0 && (
            <div
              role="alert"
              aria-live="assertive"
              className="status-badge status-badge--rose"
            >
              <span>
                Alerte proxy SSH &lt; 60 min (
                {Math.floor(expiringSessions[0]!.age_sec / 60)} min)
              </span>
            </div>
          )}

          <button
            type="button"
            className="btn btn--danger btn--sm"
            disabled={stopping}
            onClick={() => void handleStopAll()}
          >
            {stopping ? "Arrêt..." : "Arrêter toutes les sessions Colab"}
          </button>
        </>
      )}

      {stopNotice && (
        <span role="status" className="mono-num" style={{ fontSize: "0.78rem" }}>
          {stopNotice}
        </span>
      )}

      {stopError && (
        <span
          role="alert"
          aria-live="assertive"
          className="mono-num"
          style={{ fontSize: "0.78rem", color: "var(--accent-rose)" }}
        >
          {stopError}
        </span>
      )}

      {stopConflict && (
        <span
          role="alert"
          aria-live="assertive"
          className="mono-num"
          style={{ fontSize: "0.78rem", color: "var(--accent-rose)" }}
        >
          Sessions restantes : {stopConflict.remaining.join(", ")} (arrêtées :{" "}
          {stopConflict.stopped.join(", ") || "aucune"})
        </span>
      )}
    </div>
  );
}

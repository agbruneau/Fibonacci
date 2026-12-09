import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import {
  ColabTopbarBanner,
  extractStopAllConflict,
} from "../components/ColabTopbarBanner";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { ModalDialog } from "../components/ModalDialog";
import { StatusBadge } from "../components/StatusBadge";
import { useCockpitState } from "../hooks/useCockpitState";
import { validateFibGpuD2, validateUint64 } from "../lib/validators";
import type {
  ColabAccelerator,
  ColabConfig,
  ColabDoctorResponse,
  ColabStatusResponse,
  ColabStopAllResponse,
  ColabUsageResponse,
  ErrorCode,
  TargetID,
} from "../types/api";

interface AcceleratorMeta {
  id: ColabAccelerator;
  vramLabel: string;
  cuRatePerHour: number;
  slowFp64: boolean;
}

export const COLAB_ACCELERATORS: readonly AcceleratorMeta[] = [
  { id: "cpu", vramLabel: "CPU (0 Gio VRAM)", cuRatePerHour: 0.14, slowFp64: false },
  { id: "T4", vramLabel: "16 Gio VRAM", cuRatePerHour: 1.96, slowFp64: true },
  { id: "L4", vramLabel: "24 Gio VRAM", cuRatePerHour: 4.82, slowFp64: true },
  { id: "A100", vramLabel: "80 Gio VRAM", cuRatePerHour: 7.52, slowFp64: false },
  { id: "G4", vramLabel: "96 Gio VRAM", cuRatePerHour: 11.4, slowFp64: true },
  { id: "H100", vramLabel: "80 Gio VRAM", cuRatePerHour: 18.05, slowFp64: false },
];

export interface FibGpuColabViewProps {
  initialConfig?: ColabConfig;
  initialUsage?: ColabUsageResponse | null;
  initialStatus?: ColabStatusResponse | null;
}

export function FibGpuColabView({
  initialConfig,
  initialUsage = null,
  initialStatus = null,
}: FibGpuColabViewProps) {
  const {
    colabEnabled,
    setColabEnabled,
    setActiveJobId,
    announcePolite,
    announceAssertive,
  } = useCockpitState();

  const [config, setConfig] = useState<ColabConfig>(
    initialConfig ?? {
      enabled: colabEnabled,
      warn_cu: 25,
      soft_block_cu: 30,
      cumulated_cu: 0,
    },
  );
  const [usage, setUsage] = useState<ColabUsageResponse | null>(initialUsage);
  const [status, setStatus] = useState<ColabStatusResponse | null>(
    initialStatus,
  );
  const [doctor, setDoctor] = useState<ColabDoctorResponse | null>(null);
  const [checkMcp, setCheckMcp] = useState(false);

  // Formulaire D2 Colab (zéro champ --colab-config, SEC-FS-01)
  const [accelerator, setAccelerator] = useState<ColabAccelerator>("A100");
  const [engine, setEngine] = useState<"cpu-flint" | "cuda-ntt" | "cuda-cufft">(
    "cuda-ntt",
  );
  const [nValue, setNValue] = useState("10000000000");
  const [allowSlowFp64, setAllowSlowFp64] = useState(false);
  const [highMem, setHighMem] = useState(false);
  const [sessionName, setSessionName] = useState("");
  const [keepSession, setKeepSession] = useState(false);
  const [remoteBuild, setRemoteBuild] = useState(false);

  // Bench Colab
  const [benchMode, setBenchMode] = useState(false);
  const [benchScales, setBenchScales] = useState("1000000000,10000000000");
  const [benchWarmup, setBenchWarmup] = useState(1);
  const [benchRuns, setBenchRuns] = useState(3);

  // Modale de confirmation tarifaire & budget (focus trap RF-FE-05)
  const [confirmModalOpen, setConfirmModalOpen] = useState(false);
  const [budgetOverrideConfirmed, setBudgetOverrideConfirmed] = useState(false);

  const [submitting, setSubmitting] = useState(false);
  const [stopAllResult, setStopAllResult] =
    useState<ColabStopAllResponse | null>(null);
  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
  } | null>(null);

  const loadColabTelemetry = useCallback(async () => {
    try {
      const [statusRes, usageRes] = await Promise.all([
        cockpitApi.getColabStatus(),
        cockpitApi.getColabUsage(),
      ]);
      setStatus(statusRes);
      setUsage(usageRes);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    }
  }, []);

  // RF-FE-07: Zéro appel GET /api/v1/colab/* tant que config.enabled === false
  useEffect(() => {
    if (!config.enabled) {
      return;
    }
    if (!initialUsage && !initialStatus) {
      void loadColabTelemetry();
    }
  }, [config.enabled, initialStatus, initialUsage, loadColabTelemetry]);

  const handleToggleOptIn = async (nextEnabled: boolean) => {
    setError(null);
    const prevConfig = config;
    setConfig((prev) => ({ ...prev, enabled: nextEnabled }));
    setColabEnabled(nextEnabled);
    try {
      const updated = await cockpitApi.updateColabConfig({
        enabled: nextEnabled,
      });
      setConfig(updated);
      setColabEnabled(updated.enabled);
      announcePolite(
        updated.enabled
          ? "Google Colab opt-in activé."
          : "Google Colab désactivé (0 CU).",
      );
    } catch (err) {
      setConfig(prevConfig);
      setColabEnabled(prevConfig.enabled);
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    }
  };

  const handleResetCumulatedCu = async () => {
    try {
      const updated = await cockpitApi.updateColabConfig({
        reset_cumulated_cu: true,
      });
      setConfig(updated);
      announcePolite("Cumul cu_delta réinitialisé.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    }
  };

  const handleRunDoctor = async () => {
    setError(null);
    try {
      const res = await cockpitApi.getColabDoctor(checkMcp);
      setDoctor(res);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    }
  };

  const handleEmergencyStopAll = async () => {
    setError(null);
    setStopAllResult(null);
    try {
      const res = await cockpitApi.stopAllColab();
      setStopAllResult(res);
      announcePolite("Arrêt d'urgence Colab exécuté.");
    } catch (err) {
      const conflict = extractStopAllConflict(err);
      if (conflict) {
        setStopAllResult(conflict);
        announceAssertive(
          `Sessions Colab restantes : ${conflict.remaining.join(", ")}`,
        );
      } else if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    }
  };

  const d2Validation = useMemo(
    () =>
      validateFibGpuD2({
        subcmd: benchMode ? "bench" : "run",
        target: "colab",
        engine,
        accelerator,
        allow_slow_fp64: engine === "cuda-cufft" ? allowSlowFp64 : undefined,
        high_mem: highMem,
        session: sessionName.trim() || undefined,
        keep: keepSession,
        remote_build: remoteBuild,
      }),
    [
      benchMode,
      engine,
      accelerator,
      allowSlowFp64,
      highMem,
      sessionName,
      keepSession,
      remoteBuild,
    ],
  );

  const selectedAccelMeta =
    COLAB_ACCELERATORS.find((a) => a.id === accelerator) ??
    COLAB_ACCELERATORS[0]!;

  const isWarnBudget = config.cumulated_cu >= config.warn_cu;
  const isSoftBlocked = config.cumulated_cu >= config.soft_block_cu;
  const isLowBalance = usage !== null && usage.cu_balance < 5;

  const handleOpenConfirmModal = (e: React.FormEvent) => {
    e.preventDefault();
    if (!d2Validation.ok) {
      setError({ code: d2Validation.code, message: d2Validation.message });
      return;
    }
    if (!benchMode) {
      const nCheck = validateUint64(nValue);
      if (!nCheck.ok) {
        setError({ code: nCheck.code, message: nCheck.message });
        return;
      }
    }
    setError(null);
    setConfirmModalOpen(true);
  };

  const handleConfirmLaunchColab = async () => {
    if (isSoftBlocked && !budgetOverrideConfirmed) {
      setError({
        code: "ERR_COLAB_BUDGET",
        message: `Seuil budgétaire (${config.soft_block_cu} CU) atteint : confirmation budget_override_confirmed requise.`,
      });
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const targetId: TargetID =
        engine === "cpu-flint"
          ? "fibgpu:colab:cpu-flint"
          : engine === "cuda-ntt"
            ? "fibgpu:colab:cuda-ntt"
            : "fibgpu:colab:cuda-cufft";

      const fibgpuOpts = {
        allow_slow_fp64: engine === "cuda-cufft" ? allowSlowFp64 : undefined,
        colab: {
          accelerator,
          high_mem: highMem || undefined,
          session: sessionName.trim() || undefined,
          keep: keepSession || undefined,
          remote_build: remoteBuild || undefined,
          confirmed_cu_optin: true,
          budget_override_confirmed: budgetOverrideConfirmed || undefined,
        },
      };

      const accepted = benchMode
        ? await cockpitApi.startBenchmark({
            targets: [targetId],
            scales: benchScales
              .split(",")
              .map((s) => s.trim())
              .filter(Boolean),
            warmup: benchWarmup,
            runs: benchRuns,
            fibgpu: fibgpuOpts,
          })
        : await cockpitApi.createRun({
            mode: "single",
            n: nValue.trim(),
            targets: [targetId],
            format: "bin",
            fibgpu: fibgpuOpts,
          });

      setConfirmModalOpen(false);
      setActiveJobId(accepted.job_id);
      announcePolite(`Job Colab (${accelerator} / ${engine}) lancé.`);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
        announceAssertive(err.message);
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="stack">
      {/* Interrupteur maître opt-in + bouton d'urgence stop-all toujours accessible */}
      <section className="card card--gpu" aria-label="Gouvernance Google Colab">
        <div className="row" style={{ justifyContent: "space-between" }}>
          <div className="row">
            <label className="row" style={{ cursor: "pointer", fontWeight: 600 }}>
              <input
                type="checkbox"
                checked={config.enabled}
                onChange={(e) => void handleToggleOptIn(e.target.checked)}
              />
              <span>Activer Google Colab (consomme des CU)</span>
            </label>
            <StatusBadge
              variant={config.enabled ? "gpu" : "0cu"}
              label={
                config.enabled ? "Opt-in Colab actif" : "0 CU — Mode local strict"
              }
            />
          </div>

          <button
            type="button"
            className="btn btn--danger btn--sm"
            onClick={() => void handleEmergencyStopAll()}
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

      {error && <ErrorActionBanner code={error.code} message={error.message} />}

      {!config.enabled ? (
        <section className="card">
          <p style={{ color: "var(--text-secondary)", margin: 0 }}>
            Google Colab est désactivé par défaut (garantie <strong>0 CU</strong>).
            Aucun appel <code>/api/v1/colab/*</code> n&apos;est émis tant que l&apos;interrupteur opt-in reste désactivé.
            Le bouton d&apos;arrêt d&apos;urgence <code>stop-all</code> demeure accessible en permanence.
          </p>
        </section>
      ) : (
        <div className="stack">
          {/* Bandeau budget & statut live */}
          <section className="card" aria-label="Budget CU et sessions Colab">
            <div className="row" style={{ justifyContent: "space-between" }}>
              <h2 className="card-title">Budget CU &amp; Sessions actives</h2>
              <div className="row">
                <button
                  type="button"
                  className="btn btn--sm"
                  onClick={() => void loadColabTelemetry()}
                >
                  Rafraîchir statut
                </button>
                <button
                  type="button"
                  className="btn btn--sm btn--ghost"
                  onClick={() => void handleResetCumulatedCu()}
                >
                  Réinitialiser cumul CU
                </button>
              </div>
            </div>

            <div className="row mono-num" style={{ fontSize: "0.84rem" }}>
              <span>
                Cumul local : <strong>{config.cumulated_cu.toFixed(2)} CU</strong>{" "}
                (alerte {config.warn_cu} CU / blocage {config.soft_block_cu} CU)
              </span>
              {usage && (
                <span>
                  Solde Colab : <strong>{usage.cu_balance.toFixed(2)} CU</strong>
                </span>
              )}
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
                  confirmation explicite <code>budget_override_confirmed</code> requise.
                </span>
              </div>
            )}

            {isLowBalance && (
              <div className="banner banner--warn" role="alert">
                <span>
                  Solde CU bas ({usage.cu_balance.toFixed(2)} CU &lt; 5 CU).
                </span>
              </div>
            )}

            {status && (
              <ColabTopbarBanner
                colabEnabled={config.enabled}
                sessionData={{
                  cu_balance: usage?.cu_balance ?? 0,
                  sessions: status.sessions,
                }}
              />
            )}
          </section>

          <div className="grid-60-40">
            {/* Formulaire D2 Colab */}
            <form
              className="card"
              onSubmit={handleOpenConfirmModal}
              aria-label="Configuration run Colab"
            >
              <h2 className="card-title">Lancement FibGPU Colab (D2)</h2>

              <div className="row">
                <label className="row">
                  <span>Accélérateur :</span>
                  <select
                    className="select mono-num"
                    aria-label="Accélérateur Colab"
                    value={accelerator}
                    onChange={(e) =>
                      setAccelerator(e.target.value as ColabAccelerator)
                    }
                  >
                    {COLAB_ACCELERATORS.map((acc) => (
                      <option key={acc.id} value={acc.id}>
                        {acc.id} — {acc.vramLabel} (~{acc.cuRatePerHour.toFixed(2)} CU/h)
                      </option>
                    ))}
                  </select>
                </label>

                <label className="row">
                  <span>Moteur :</span>
                  <select
                    className="select mono-num"
                    aria-label="Moteur Colab"
                    value={engine}
                    onChange={(e) =>
                      setEngine(
                        e.target.value as
                          | "cpu-flint"
                          | "cuda-ntt"
                          | "cuda-cufft",
                      )
                    }
                  >
                    <option value="cpu-flint">cpu-flint</option>
                    <option value="cuda-ntt">cuda-ntt</option>
                    <option value="cuda-cufft">cuda-cufft</option>
                  </select>
                </label>
              </div>

              <div className="row">
                <label className="row" style={{ cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={benchMode}
                    onChange={(e) => setBenchMode(e.target.checked)}
                  />
                  <span>Mode fibgpu bench --target colab</span>
                </label>
              </div>

              {benchMode ? (
                <div className="row">
                  <label className="row">
                    <span>Échelles :</span>
                    <input
                      type="text"
                      className="input mono-num"
                      value={benchScales}
                      onChange={(e) => setBenchScales(e.target.value)}
                    />
                  </label>
                  <label className="row">
                    <span>warmup :</span>
                    <input
                      type="number"
                      min={0}
                      className="input mono-num"
                      style={{ width: "64px" }}
                      value={benchWarmup}
                      onChange={(e) => setBenchWarmup(Number(e.target.value))}
                    />
                  </label>
                  <label className="row">
                    <span>runs :</span>
                    <input
                      type="number"
                      min={1}
                      className="input mono-num"
                      style={{ width: "64px" }}
                      value={benchRuns}
                      onChange={(e) => setBenchRuns(Number(e.target.value))}
                    />
                  </label>
                </div>
              ) : (
                <label className="row">
                  <span>N :</span>
                  <input
                    type="text"
                    className="input mono-num"
                    aria-label="Indice N Colab"
                    value={nValue}
                    onChange={(e) => setNValue(e.target.value)}
                  />
                </label>
              )}

              <div className="row">
                <label className="row">
                  <span>--session :</span>
                  <input
                    type="text"
                    className="input mono-num"
                    aria-label="Nom de session Colab"
                    placeholder="demo-a100"
                    value={sessionName}
                    onChange={(e) => setSessionName(e.target.value)}
                  />
                </label>
                <label className="row" style={{ cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={keepSession}
                    onChange={(e) => setKeepSession(e.target.checked)}
                  />
                  <span>--keep</span>
                </label>
                <label className="row" style={{ cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={highMem}
                    onChange={(e) => setHighMem(e.target.checked)}
                  />
                  <span>--high-mem</span>
                </label>
                <label className="row" style={{ cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={remoteBuild}
                    onChange={(e) => setRemoteBuild(e.target.checked)}
                  />
                  <span>--remote-build</span>
                </label>
                <label className="row" style={{ cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={allowSlowFp64}
                    onChange={(e) => setAllowSlowFp64(e.target.checked)}
                  />
                  <span>--allow-slow-fp64</span>
                </label>
              </div>

              {!d2Validation.ok && (
                <div className="banner banner--error" role="alert">
                  <span>{d2Validation.message}</span>
                </div>
              )}

              {d2Validation.ok && d2Validation.warnings.length > 0 && (
                <div className="banner banner--warn" role="status">
                  {d2Validation.warnings.map((w) => (
                    <div key={w.code}>{w.message}</div>
                  ))}
                </div>
              )}

              <div className="row">
                <button
                  type="submit"
                  className="btn btn--primary"
                  disabled={!d2Validation.ok || submitting}
                >
                  Lancer sur Colab
                </button>
              </div>
            </form>

            {/* colab doctor */}
            <section className="card" aria-label="Diagnostic colab doctor">
              <h2 className="card-title">Diagnostic colab doctor</h2>
              <div className="row">
                <label className="row" style={{ cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={checkMcp}
                    onChange={(e) => setCheckMcp(e.target.checked)}
                  />
                  <span>--check-mcp (7e contrôle)</span>
                </label>
                <button
                  type="button"
                  className="btn btn--sm"
                  onClick={() => void handleRunDoctor()}
                >
                  Exécuter colab doctor
                </button>
              </div>

              {doctor && (
                <div className="stack" style={{ gap: "6px" }}>
                  {doctor.checks.map((chk) => (
                    <div
                      key={chk.name}
                      className="row"
                      style={{ justifyContent: "space-between" }}
                    >
                      <span className="mono-num" style={{ fontSize: "0.8rem" }}>
                        {chk.name}
                      </span>
                      <StatusBadge
                        variant={chk.ok ? "ready" : "failed"}
                        label={chk.ok ? "OK" : chk.detail || "Échec"}
                      />
                    </div>
                  ))}
                </div>
              )}
            </section>
          </div>
        </div>
      )}

      {/* Modale focus-trapped de confirmation tarifaire & budget CU */}
      <ModalDialog
        open={confirmModalOpen}
        title="Confirmer la consommation de CU Google Colab"
        onClose={() => setConfirmModalOpen(false)}
        footer={
          <>
            <button
              type="button"
              className="btn btn--ghost"
              onClick={() => setConfirmModalOpen(false)}
            >
              Annuler
            </button>
            <button
              type="button"
              className="btn btn--primary"
              disabled={submitting || (isSoftBlocked && !budgetOverrideConfirmed)}
              onClick={() => void handleConfirmLaunchColab()}
            >
              Confirmer et lancer (confirmed_cu_optin)
            </button>
          </>
        }
      >
        <div className="stack">
          <p style={{ margin: 0 }}>
            Accélérateur : <strong>{selectedAccelMeta.id}</strong> (
            {selectedAccelMeta.vramLabel}) — Tarif indicatif :{" "}
            <strong className="mono-num">
              ~{selectedAccelMeta.cuRatePerHour.toFixed(2)} CU/h
            </strong>
            .
          </p>
          <p style={{ margin: 0, color: "var(--text-secondary)" }}>
            Moteur : <code>{engine}</code> · Cumul actuel :{" "}
            <span className="mono-num">{config.cumulated_cu.toFixed(2)} CU</span>.
          </p>
          {isSoftBlocked && (
            <label className="row" style={{ cursor: "pointer", fontWeight: 600 }}>
              <input
                type="checkbox"
                checked={budgetOverrideConfirmed}
                onChange={(e) => setBudgetOverrideConfirmed(e.target.checked)}
              />
              <span>
                Dépasser le seuil budgétaire {config.soft_block_cu} CU
                (budget_override_confirmed)
              </span>
            </label>
          )}
        </div>
      </ModalDialog>
    </div>
  );
}

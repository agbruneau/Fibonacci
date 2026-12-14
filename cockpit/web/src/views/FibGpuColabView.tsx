import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ColabConfirmModal } from "../components/ColabConfirmModal";
import { extractStopAllConflict } from "../components/ColabTopbarBanner";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useNavUi } from "../hooks/useNavUi";
import { useLocksColabTelemetry } from "../hooks/useTelemetry";
import { toViewError, type ViewErrorState } from "../lib/errors";
import {
  validateFibGpuD2,
  validateUint64,
  type ValidationResult,
} from "../lib/validators";
import type {
  ColabAccelerator,
  ColabConfig,
  ColabDoctorResponse,
  ColabSession,
  ColabStatusResponse,
  ColabStopAllResponse,
  ColabUsageResponse,
  JobRecord,
  TargetID,
} from "../types/api";
import type { ColabSessionsEventPayload } from "../types/sse";
import { ColabGovernancePanel } from "./colab/ColabGovernancePanel";
import { ColabLiveMonitor } from "./colab/ColabLiveMonitor";
import {
  COLAB_ACCELERATORS,
  ColabRunBenchForm,
  type ColabEngine,
} from "./colab/ColabRunBenchForm";
import { ColabSessionsPanel } from "./colab/ColabSessionsPanel";

export { COLAB_ACCELERATORS };

const TELEMETRY_REFRESH_INTERVAL_MS = 60_000;
const TELEMETRY_FRESH_WINDOW_MS = 55_000;

function normalizeColabConfig(
  raw: Partial<ColabConfig>,
  fallbackEnabled: boolean,
): ColabConfig {
  const enabled =
    typeof raw.enabled === "boolean"
      ? raw.enabled
      : typeof raw.colab_enabled === "boolean"
        ? raw.colab_enabled
        : fallbackEnabled;
  return {
    enabled,
    colab_enabled: enabled,
    warn_cu:
      typeof raw.warn_cu === "number" && Number.isFinite(raw.warn_cu)
        ? raw.warn_cu
        : 25,
    soft_block_cu:
      typeof raw.soft_block_cu === "number" &&
      Number.isFinite(raw.soft_block_cu)
        ? raw.soft_block_cu
        : 30,
    cumulated_cu:
      typeof raw.cumulated_cu === "number" && Number.isFinite(raw.cumulated_cu)
        ? raw.cumulated_cu
        : 0,
    budget_reset_at: raw.budget_reset_at,
  };
}

function parseAndValidateBenchScales(raw: string): ValidationResult<string[]> {
  const trimmed = raw.trim();
  if (!trimmed) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message:
        "Au moins une échelle N (uint64) est requise pour le benchmark Colab.",
      field: "scales",
    };
  }
  const tokens = trimmed.split(",").map((s) => s.trim());
  const validated: string[] = [];
  for (const tok of tokens) {
    if (!tok) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "La liste d'échelles contient une entrée vide.",
        field: "scales",
      };
    }
    const check = validateUint64(tok);
    if (!check.ok) {
      return {
        ok: false,
        code: check.code,
        message: `Échelle invalide "${tok}" : ${check.message}`,
        field: "scales",
      };
    }
    validated.push(tok);
  }
  return { ok: true, value: validated, warnings: [] };
}

function targetIdToColabEngine(targetId: TargetID): ColabEngine | null {
  if (targetId === "fibgpu:colab:cpu-flint") return "cpu-flint";
  if (targetId === "fibgpu:colab:cuda-ntt") return "cuda-ntt";
  if (targetId === "fibgpu:colab:cuda-cufft") return "cuda-cufft";
  return null;
}

export interface FibGpuColabViewProps {
  initialConfig?: ColabConfig;
  initialUsage?: ColabUsageResponse | null;
  initialStatus?: ColabStatusResponse | null;
  connectFn?: typeof connectSseStream;
}

export function FibGpuColabView({
  initialConfig,
  initialUsage = null,
  initialStatus = null,
  connectFn,
}: FibGpuColabViewProps) {
  const { colabEnabled, setColabEnabled, colabPreset, clearColabPreset } =
    useEnv();
  const { colabSessions, setColabSessions } = useLocksColabTelemetry();
  const { setActiveJobId } = useJobs();
  const { announcePolite, announceAssertive } = useNavUi();

  const [config, setConfig] = useState<ColabConfig>(
    initialConfig
      ? normalizeColabConfig(initialConfig, initialConfig.enabled)
      : {
          enabled: colabEnabled,
          warn_cu: 25,
          soft_block_cu: 30,
          cumulated_cu: 0,
        },
  );
  const [doctor, setDoctor] = useState<ColabDoctorResponse | null>(null);
  const [checkMcp, setCheckMcp] = useState(false);

  // Formulaire D2 Colab (zéro champ --colab-config, SEC-FS-01)
  const [accelerator, setAccelerator] = useState<ColabAccelerator>("A100");
  const [engine, setEngine] = useState<ColabEngine>("cuda-ntt");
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

  // Modale de confirmation tarifaire & suivi live post-modale
  const [confirmModalOpen, setConfirmModalOpen] = useState(false);
  const [budgetOverrideConfirmed, setBudgetOverrideConfirmed] = useState(false);
  const [colabJobId, setColabJobId] = useState<string | null>(null);

  const [toggling, setToggling] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [stopAllResult, setStopAllResult] =
    useState<ColabStopAllResponse | null>(null);
  const [error, setError] = useState<ViewErrorState | null>(null);

  const lastConfirmedConfigEnabledRef = useRef<boolean | null>(null);
  const lastTelemetrySyncRef = useRef<number>(
    colabSessions !== null ? Date.now() : 0,
  );
  const sseSyncSeqRef = useRef<number>(colabSessions !== null ? 1 : 0);
  const mountedRef = useRef<boolean>(true);
  const lastLocalTelemetryPayloadRef = useRef<ColabSessionsEventPayload | null>(
    null,
  );
  const prevSseSessionsRef = useRef<ColabSessionsEventPayload | null>(
    colabSessions,
  );

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  // Marquer la fraîcheur SSE (sans effet ni état dupliqué) pour ne jamais écraser un événement SSE par un poll HTTP en vol
  if (prevSseSessionsRef.current !== colabSessions) {
    prevSseSessionsRef.current = colabSessions;
    if (
      colabSessions !== null &&
      colabSessions !== lastLocalTelemetryPayloadRef.current
    ) {
      lastTelemetrySyncRef.current = Date.now();
      sseSyncSeqRef.current += 1;
    }
  }

  // Source de vérité unique : TelemetryContext (avec fallback props pour tests unitaires isolés)
  const effectiveSessionData = useMemo<ColabSessionsEventPayload | null>(() => {
    if (colabSessions !== null) {
      return colabSessions;
    }
    if (initialStatus !== null || initialUsage !== null) {
      const balance =
        initialUsage !== null &&
        typeof initialUsage.cu_balance === "number" &&
        Number.isFinite(initialUsage.cu_balance)
          ? initialUsage.cu_balance
          : null;
      return {
        cu_balance: balance,
        cu_rate_per_hour: initialUsage?.cu_rate_per_hour,
        sessions: initialStatus?.sessions ?? [],
      };
    }
    return null;
  }, [colabSessions, initialStatus, initialUsage]);

  const fetchAndSyncConfig = useCallback(
    async (signal?: { cancelled: boolean }) => {
      try {
        const raw = await cockpitApi.getColabConfig();
        if (signal?.cancelled) {
          return;
        }
        const normalized = normalizeColabConfig(raw, colabEnabled);
        lastConfirmedConfigEnabledRef.current = normalized.enabled;
        setConfig(normalized);
        setColabEnabled(normalized.enabled);
      } catch (err) {
        if (signal?.cancelled) {
          return;
        }
        const mapped = toViewError(
          err,
          "ERR_RUNTIME_IO",
          "Impossible de charger la configuration Google Colab",
        );
        setError(mapped);
        announceAssertive(mapped.message);
      }
    },
    [announceAssertive, colabEnabled, setColabEnabled],
  );

  // Charger GET /api/v1/colab/config (0 CU) au montage et sur bascule externe de colabEnabled
  useEffect(() => {
    if (initialConfig !== undefined) {
      return;
    }
    if (lastConfirmedConfigEnabledRef.current === colabEnabled) {
      return;
    }
    const signal = { cancelled: false };
    void fetchAndSyncConfig(signal);
    return () => {
      signal.cancelled = true;
    };
  }, [initialConfig, colabEnabled, fetchAndSyncConfig]);

  // Appliquer un preset issu de l'historique Colab (sans auto-lancement ni confirmed_cu_optin)
  useEffect(() => {
    if (!colabPreset) {
      return;
    }
    setBenchMode(false);
    if (colabPreset.n) {
      setNValue(colabPreset.n);
    }
    const firstColabTarget = colabPreset.targets?.find((t) =>
      t.startsWith("fibgpu:colab:"),
    );
    if (firstColabTarget) {
      const mappedEngine = targetIdToColabEngine(firstColabTarget);
      if (mappedEngine) {
        setEngine(mappedEngine);
      }
    }
    if (colabPreset.fibgpu) {
      setAllowSlowFp64(Boolean(colabPreset.fibgpu.allow_slow_fp64));
      if (colabPreset.fibgpu.colab) {
        setAccelerator(colabPreset.fibgpu.colab.accelerator);
        setHighMem(Boolean(colabPreset.fibgpu.colab.high_mem));
        setSessionName(colabPreset.fibgpu.colab.session ?? "");
        setKeepSession(Boolean(colabPreset.fibgpu.colab.keep));
        setRemoteBuild(Boolean(colabPreset.fibgpu.colab.remote_build));
      }
    }
    clearColabPreset();
  }, [colabPreset, clearColabPreset]);

  const loadColabTelemetry = useCallback(
    async (manual = false) => {
      const seqBefore = sseSyncSeqRef.current;
      try {
        const [statusRes, usageRes] = await Promise.all([
          cockpitApi.getColabStatus(),
          cockpitApi.getColabUsage(),
        ]);
        if (!mountedRef.current) {
          return;
        }
        if (!manual && sseSyncSeqRef.current !== seqBefore) {
          return;
        }
        lastTelemetrySyncRef.current = Date.now();
        const payload: ColabSessionsEventPayload = {
          cu_balance: usageRes.cu_balance,
          cu_rate_per_hour: usageRes.cu_rate_per_hour,
          sessions: statusRes.sessions,
        };
        lastLocalTelemetryPayloadRef.current = payload;
        setColabSessions(payload);
      } catch (err) {
        const mapped = toViewError(
          err,
          "ERR_RUNTIME_IO",
          "Échec de lecture du statut et du solde Google Colab",
        );
        setError(mapped);
        announceAssertive(mapped.message);
      }
    },
    [announceAssertive, setColabSessions],
  );

  // Zéro appel /api/v1/colab/{doctor,status,usage} tant que config.enabled === false ;
  // chargement initial + rafraîchissement 60 s uniquement lorsque actif et hors PUT en vol.
  useEffect(() => {
    if (!config.enabled || toggling || initialUsage || initialStatus) {
      return;
    }
    if (sseSyncSeqRef.current === 0) {
      void loadColabTelemetry();
    }

    const intervalId = setInterval(() => {
      if (
        Date.now() - lastTelemetrySyncRef.current >=
        TELEMETRY_FRESH_WINDOW_MS
      ) {
        void loadColabTelemetry();
      }
    }, TELEMETRY_REFRESH_INTERVAL_MS);

    return () => {
      clearInterval(intervalId);
    };
  }, [config.enabled, toggling, initialStatus, initialUsage, loadColabTelemetry]);

  const handleToggleOptIn = async (nextEnabled: boolean) => {
    if (toggling) {
      return;
    }
    setError(null);
    setToggling(true);
    const prevConfig = config;
    setConfig((prev) => ({
      ...prev,
      enabled: nextEnabled,
      colab_enabled: nextEnabled,
    }));
    try {
      const updated = normalizeColabConfig(
        await cockpitApi.updateColabConfig({ enabled: nextEnabled }),
        nextEnabled,
      );
      lastConfirmedConfigEnabledRef.current = updated.enabled;
      setConfig(updated);
      setColabEnabled(updated.enabled);
      announcePolite(
        updated.enabled
          ? "Google Colab opt-in activé."
          : "Google Colab désactivé (0 CU).",
      );
    } catch (err) {
      lastConfirmedConfigEnabledRef.current = prevConfig.enabled;
      setConfig(prevConfig);
      setColabEnabled(prevConfig.enabled);
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Impossible de mettre à jour l'interrupteur Google Colab",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setToggling(false);
    }
  };

  const handleResetCumulatedCu = async () => {
    setError(null);
    try {
      const updated = normalizeColabConfig(
        await cockpitApi.updateColabConfig({ reset_cumulated_cu: true }),
        config.enabled,
      );
      lastConfirmedConfigEnabledRef.current = updated.enabled;
      setConfig(updated);
      setBudgetOverrideConfirmed(false);
      announcePolite("Cumul cu_delta réinitialisé.");
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Impossible de réinitialiser le cumul CU local",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    }
  };

  const handleRunDoctor = async () => {
    setError(null);
    try {
      const res = await cockpitApi.getColabDoctor(checkMcp);
      setDoctor(res);
      announcePolite(
        res.ok
          ? "Diagnostic colab doctor terminé : tous les contrôles sont OK."
          : "Diagnostic colab doctor terminé avec au moins un contrôle en échec.",
      );
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Échec de l'exécution du diagnostic colab doctor",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    }
  };

  // Ajout optimiste de tout orphelin inconnu restant après 409 stop-all
  const applyStopAllSessionUpdate = useCallback(
    (res: ColabStopAllResponse) => {
      const remainingSet = new Set(res.remaining);
      setColabSessions((prev) => {
        const existingSessions = prev?.sessions ?? initialStatus?.sessions ?? [];
        const kept = existingSessions.filter((s) => remainingSet.has(s.name));
        const keptNames = new Set(kept.map((s) => s.name));
        const optimisticOrphans: ColabSession[] = res.remaining
          .filter((name) => !keptNames.has(name))
          .map((name) => ({
            name,
            accelerator: "inconnu",
            orphan: true,
            age_sec: 0,
          }));
        const nextSessions = [...kept, ...optimisticOrphans];
        if (!prev && nextSessions.length === 0) {
          return prev;
        }
        return {
          cu_balance: prev?.cu_balance ?? initialUsage?.cu_balance ?? null,
          cu_rate_per_hour:
            prev?.cu_rate_per_hour ?? initialUsage?.cu_rate_per_hour,
          sessions: nextSessions,
          proxy_warnings: prev?.proxy_warnings?.filter((s) =>
            remainingSet.has(s.name),
          ),
        };
      });
    },
    [initialStatus, initialUsage, setColabSessions],
  );

  const handleEmergencyStopAll = async () => {
    setError(null);
    setStopAllResult(null);
    try {
      const res = await cockpitApi.stopAllColab();
      setStopAllResult(res);
      applyStopAllSessionUpdate(res);
      announcePolite("Arrêt d'urgence Colab exécuté.");
    } catch (err) {
      const conflict = extractStopAllConflict(err);
      if (conflict) {
        setStopAllResult(conflict);
        applyStopAllSessionUpdate(conflict);
        announceAssertive(
          `Sessions Colab restantes : ${conflict.remaining.join(", ")}`,
        );
      } else {
        const mapped = toViewError(
          err,
          "ERR_RUNTIME_IO",
          "Échec de l'arrêt d'urgence Google Colab (stop-all)",
        );
        setError(mapped);
        announceAssertive(mapped.message);
      }
    }
  };

  const handleColabJobCompleted = useCallback(
    (_completedJob: JobRecord) => {
      void fetchAndSyncConfig();
    },
    [fetchAndSyncConfig],
  );

  const handleErrorAction = (
    action: ErrorActionId,
    payload?: { maxSupportedN?: string },
  ) => {
    if (action === "open_colab_doctor") {
      void handleRunDoctor();
    } else if (action === "colab_stop_all") {
      void handleEmergencyStopAll();
    } else if (action === "enable_allow_slow_fp64") {
      setEngine("cuda-cufft");
      setAllowSlowFp64(true);
      setError(null);
    } else if (action === "switch_cuda_ntt") {
      setEngine("cuda-ntt");
      setError(null);
    } else if (action === "apply_max_supported_n" && payload?.maxSupportedN) {
      setBenchMode(false);
      setNValue(payload.maxSupportedN);
      setError(null);
    } else if (action === "confirm_budget_override") {
      setBudgetOverrideConfirmed(true);
      setError(null);
      setConfirmModalOpen(true);
    } else if (action === "use_larger_colab_gpu") {
      setAccelerator(accelerator === "A100" ? "G4" : "A100");
      setError(null);
    }
  };

  const effectiveHighMem =
    accelerator === "L4" || accelerator === "G4" || accelerator === "H100"
      ? false
      : highMem;
  const effectiveRemoteBuild = engine === "cpu-flint" ? false : remoteBuild;
  const effectiveAllowSlowFp64 =
    engine === "cuda-cufft" ? allowSlowFp64 : false;

  const d2Validation = useMemo(
    () =>
      validateFibGpuD2({
        subcmd: benchMode ? "bench" : "run",
        target: "colab",
        engine,
        accelerator,
        allow_slow_fp64:
          engine === "cuda-cufft" ? effectiveAllowSlowFp64 : undefined,
        high_mem: effectiveHighMem,
        session: sessionName.trim() || undefined,
        keep: keepSession,
        remote_build: effectiveRemoteBuild,
      }),
    [
      benchMode,
      engine,
      accelerator,
      effectiveAllowSlowFp64,
      effectiveHighMem,
      sessionName,
      keepSession,
      effectiveRemoteBuild,
    ],
  );

  const selectedAccelMeta =
    COLAB_ACCELERATORS.find((a) => a.id === accelerator) ??
    COLAB_ACCELERATORS[0]!;
  const effectiveCuRate =
    accelerator === "cpu" &&
    effectiveHighMem &&
    selectedAccelMeta.highMemCuRatePerHour !== undefined
      ? selectedAccelMeta.highMemCuRatePerHour
      : selectedAccelMeta.cuRatePerHour;
  const isSoftBlocked = config.cumulated_cu >= config.soft_block_cu;

  const handleOpenConfirmModal = (e: React.FormEvent) => {
    e.preventDefault();
    if (!d2Validation.ok) {
      setError({ code: d2Validation.code, message: d2Validation.message });
      return;
    }
    if (benchMode) {
      const scalesCheck = parseAndValidateBenchScales(benchScales);
      if (!scalesCheck.ok) {
        setError({ code: scalesCheck.code, message: scalesCheck.message });
        return;
      }
      if (!Number.isInteger(benchWarmup) || benchWarmup < 0) {
        setError({
          code: "ERR_USAGE",
          message: "warmup doit être un entier >= 0.",
        });
        return;
      }
      if (!Number.isInteger(benchRuns) || benchRuns < 1) {
        setError({
          code: "ERR_USAGE",
          message: "runs doit être un entier >= 1.",
        });
        return;
      }
    } else {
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

    let validatedScales: string[] = [];
    if (benchMode) {
      const scalesCheck = parseAndValidateBenchScales(benchScales);
      if (!scalesCheck.ok) {
        setError({ code: scalesCheck.code, message: scalesCheck.message });
        return;
      }
      validatedScales = scalesCheck.value;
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
        allow_slow_fp64:
          engine === "cuda-cufft" ? effectiveAllowSlowFp64 : undefined,
        colab: {
          accelerator,
          high_mem: effectiveHighMem || undefined,
          session: sessionName.trim() || undefined,
          keep: keepSession || undefined,
          remote_build: effectiveRemoteBuild || undefined,
          confirmed_cu_optin: true,
          budget_override_confirmed: budgetOverrideConfirmed || undefined,
        },
      };

      const accepted = benchMode
        ? await cockpitApi.startBenchmark({
            targets: [targetId],
            scales: validatedScales,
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
      setBudgetOverrideConfirmed(false);
      setColabJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(`Job Colab (${accelerator} / ${engine}) lancé.`);
    } catch (err) {
      setConfirmModalOpen(false);
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Échec du lancement du job Google Colab",
      );
      setError(mapped);
      announceAssertive(mapped.message);
      if (mapped.code === "ERR_COLAB_BUDGET" && initialConfig === undefined) {
        void fetchAndSyncConfig();
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="stack">
      <ColabGovernancePanel
        enabled={config.enabled}
        toggling={toggling}
        stopAllResult={stopAllResult}
        onToggleOptIn={(next) => void handleToggleOptIn(next)}
        onEmergencyStopAll={() => void handleEmergencyStopAll()}
      />

      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
          onAction={handleErrorAction}
        />
      )}

      {config.enabled && (
        <div className="stack">
          <ColabLiveMonitor
            jobId={colabJobId}
            onJobCompleted={handleColabJobCompleted}
            connectFn={connectFn}
          />

          <div className="grid-60-40">
            <ColabRunBenchForm
              accelerator={accelerator}
              engine={engine}
              nValue={nValue}
              benchMode={benchMode}
              benchScales={benchScales}
              benchWarmup={benchWarmup}
              benchRuns={benchRuns}
              sessionName={sessionName}
              keepSession={keepSession}
              highMem={highMem}
              remoteBuild={remoteBuild}
              allowSlowFp64={allowSlowFp64}
              d2Validation={d2Validation}
              submitting={submitting}
              onAcceleratorChange={setAccelerator}
              onEngineChange={setEngine}
              onNValueChange={setNValue}
              onBenchModeChange={setBenchMode}
              onBenchScalesChange={setBenchScales}
              onBenchWarmupChange={setBenchWarmup}
              onBenchRunsChange={setBenchRuns}
              onSessionNameChange={setSessionName}
              onKeepSessionChange={setKeepSession}
              onHighMemChange={setHighMem}
              onRemoteBuildChange={setRemoteBuild}
              onAllowSlowFp64Change={setAllowSlowFp64}
              onSubmit={handleOpenConfirmModal}
            />

            <ColabSessionsPanel
              config={config}
              sessionData={effectiveSessionData}
              doctor={doctor}
              checkMcp={checkMcp}
              onToggleCheckMcp={setCheckMcp}
              onRefreshTelemetry={() => void loadColabTelemetry(true)}
              onResetCumulatedCu={() => void handleResetCumulatedCu()}
              onRunDoctor={() => void handleRunDoctor()}
            />
          </div>
        </div>
      )}

      <ColabConfirmModal
        open={confirmModalOpen}
        title="Confirmer la consommation de CU Google Colab"
        accelerator={accelerator}
        estimateText={`~${effectiveCuRate.toFixed(2)} CU/h (${selectedAccelMeta.vramLabel})`}
        overBudget={isSoftBlocked}
        budgetOverrideConfirmed={budgetOverrideConfirmed}
        onToggleBudgetOverride={setBudgetOverrideConfirmed}
        confirming={submitting}
        onConfirm={() => void handleConfirmLaunchColab()}
        onClose={() => {
          setConfirmModalOpen(false);
          setBudgetOverrideConfirmed(false);
        }}
        details={
          <p className="text-sm text-secondary m-0">
            Moteur : <code>{engine}</code> · Cumul actuel :{" "}
            <span className="mono-num">
              {config.cumulated_cu.toFixed(2)} CU
            </span>
            .
          </p>
        }
      />
    </div>
  );
}

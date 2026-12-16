import { useCallback, useEffect, useMemo, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ActiveJobBar } from "../components/ActiveJobBar";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useJobStream } from "../hooks/useJobStream";
import { useNavUi } from "../hooks/useNavUi";
import { isColabOrHybridTarget } from "../lib/academicExport";
import { toViewError, type ViewErrorState } from "../lib/errors";
import { estimateFibcBytes, formatBytesIEC } from "../lib/format";
import {
  evaluateClientRunWarnings,
  isExportZstdAllowedForTargets,
  parseListSpecCount,
  validateUint64,
} from "../lib/validators";
import type { PreflightResult, RunRequest, TargetID } from "../types/api";
import { StudioConfigForm } from "./StudioConfigForm";
import { StudioLiveExecution } from "./StudioLiveExecution";
import { StudioPreflightCard } from "./StudioPreflightCard";
import { StudioResultsPanel } from "./StudioResultsPanel";

export interface StudioViewProps {
  initialRequest?: Partial<RunRequest>;
  connectFn?: typeof connectSseStream;
}

export function StudioView({ initialRequest, connectFn }: StudioViewProps) {
  const {
    logPaused,
    setLogPaused,
    setActiveView,
    setExpertTab,
    studioAutoSubmitPending,
    setStudioAutoSubmitPending,
    announcePolite,
    announceAssertive,
  } = useNavUi();
  const {
    env,
    colabEnabled,
    refreshEnv,
    studioPreset,
    clearStudioPreset,
    openColabReplayPreset,
  } = useEnv();
  const { activeJobId, setActiveJobId, refreshJobs } = useJobs();

  const [mode, setMode] = useState<"single" | "list">(
    initialRequest?.mode ?? "single",
  );
  const [nValue, setNValue] = useState(initialRequest?.n ?? "1000");
  const [listSpec, setListSpec] = useState(
    initialRequest?.list_spec ?? "0..100",
  );
  const [selectedTargets, setSelectedTargets] = useState<TargetID[]>(
    initialRequest?.targets ?? ["fibcpu:fast", "poly:rust"],
  );
  const [format, setFormat] = useState<"bin" | "sci" | "none">(
    initialRequest?.format ?? "bin",
  );
  const [precision, setPrecision] = useState(initialRequest?.precision ?? 7);
  const [timeoutSec, setTimeoutSec] = useState(
    initialRequest?.timeout_sec ?? 300,
  );
  const [exportBin, setExportBin] = useState(
    initialRequest?.export_bin ?? false,
  );
  const [exportZstd, setExportZstd] = useState(
    initialRequest?.export_zstd ?? false,
  );
  const [allowSlowFp64, setAllowSlowFp64] = useState(
    initialRequest?.fibgpu?.allow_slow_fp64 ?? false,
  );
  const [noFibCpu, setNoFibCpu] = useState(
    initialRequest?.fibgpu?.no_fibcpu ?? false,
  );
  const [fibgpuThreads, setFibgpuThreads] = useState<number | undefined>(
    initialRequest?.fibgpu?.threads,
  );
  const [fibcpugpuThreads, setFibcpugpuThreads] = useState<string>(
    initialRequest?.fibcpugpu?.threads !== undefined
      ? String(initialRequest.fibcpugpu.threads)
      : "",
  );
  const [fibcpugpuSpill, setFibcpugpuSpill] = useState<"auto" | "off" | "on">(
    initialRequest?.fibcpugpu?.spill ?? "auto",
  );
  const [overrideWarnings, setOverrideWarnings] = useState(
    initialRequest?.override_warnings ?? false,
  );

  const [inputTouched, setInputTouched] = useState(false);
  const [formSubmitted, setFormSubmitted] = useState(false);

  const [preflight, setPreflight] = useState<PreflightResult | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<ViewErrorState | null>(null);
  const [buildJobId, setBuildJobId] = useState<string | null>(null);

  const jobStream = useJobStream(activeJobId, { paused: logPaused, connectFn });

  // Appliquer intégralement un preset lancé depuis DashboardView ou Historique
  useEffect(() => {
    if (!studioPreset) return;
    if (studioPreset.mode !== undefined) setMode(studioPreset.mode);
    if (studioPreset.n !== undefined) setNValue(studioPreset.n);
    if (studioPreset.list_spec !== undefined) {
      setListSpec(studioPreset.list_spec);
    }
    if (studioPreset.targets !== undefined) {
      setSelectedTargets(studioPreset.targets);
    }
    if (studioPreset.format !== undefined) setFormat(studioPreset.format);
    if (studioPreset.precision !== undefined) {
      setPrecision(studioPreset.precision);
    }
    if (studioPreset.timeout_sec !== undefined) {
      setTimeoutSec(studioPreset.timeout_sec);
    }
    if (studioPreset.export_bin !== undefined) {
      setExportBin(studioPreset.export_bin);
    }
    if (studioPreset.export_zstd !== undefined) {
      setExportZstd(studioPreset.export_zstd);
    }
    if (studioPreset.override_warnings !== undefined) {
      setOverrideWarnings(studioPreset.override_warnings);
    }
    if (studioPreset.fibgpu !== undefined) {
      setAllowSlowFp64(Boolean(studioPreset.fibgpu.allow_slow_fp64));
      setNoFibCpu(Boolean(studioPreset.fibgpu.no_fibcpu));
      setFibgpuThreads(studioPreset.fibgpu.threads);
    }
    if (studioPreset.fibcpugpu !== undefined) {
      setFibcpugpuThreads(
        studioPreset.fibcpugpu.threads !== undefined
          ? String(studioPreset.fibcpugpu.threads)
          : "",
      );
      setFibcpugpuSpill(studioPreset.fibcpugpu.spill ?? "auto");
    }
    setInputTouched(false);
    setFormSubmitted(false);

    // Auto-lancement strictement limité aux presets courts 0 CU (single <= 100M ou list <= 1001 termes, maxN <= 100k) sans avertissement bloquant
    const shouldAutoRun = studioAutoSubmitPending;
    if (shouldAutoRun) {
      setStudioAutoSubmitPending(false);
      const presetMode = studioPreset.mode ?? "single";
      const presetTargets = (studioPreset.targets ?? []).filter(
        (id) =>
          !isColabOrHybridTarget(id) &&
          !(presetMode === "list" && id === "fibgpu:cuda-cufft"),
      );
      let autoReq: RunRequest | null = null;
      if (presetMode === "single" && presetTargets.length > 0) {
        const presetN = (studioPreset.n ?? "").trim();
        const nCheck = validateUint64(presetN);
        if (nCheck.ok && nCheck.value <= 100_000_000n) {
          autoReq = {
            mode: "single",
            n: presetN,
            targets: presetTargets,
            format: studioPreset.format ?? "bin",
            precision: studioPreset.precision ?? 7,
            timeout_sec: studioPreset.timeout_sec ?? 300,
            export_bin: Boolean(studioPreset.export_bin),
            export_zstd:
              Boolean(studioPreset.export_bin) &&
              Boolean(studioPreset.export_zstd),
            override_warnings: false,
          };
        }
      } else if (presetMode === "list" && presetTargets.length > 0) {
        const presetListSpec = (studioPreset.list_spec ?? "").trim();
        const listCheck = parseListSpecCount(presetListSpec);
        if (
          listCheck.ok &&
          listCheck.value.count <= 1_001 &&
          listCheck.value.maxN <= 100_000n
        ) {
          autoReq = {
            mode: "list",
            list_spec: presetListSpec,
            targets: presetTargets,
            format: studioPreset.format ?? "bin",
            precision: studioPreset.precision ?? 7,
            timeout_sec: studioPreset.timeout_sec ?? 300,
            export_bin: Boolean(studioPreset.export_bin),
            export_zstd:
              Boolean(studioPreset.export_bin) &&
              Boolean(studioPreset.export_zstd),
            override_warnings: false,
          };
        }
      }

      if (autoReq !== null) {
        const warnings = evaluateClientRunWarnings(autoReq);
        const hasBlock = warnings.some((w) => w.blockingWithoutOverride);
        if (!hasBlock) {
          setSubmitting(true);
          setSubmitError(null);
          void cockpitApi
            .createRun(autoReq)
            .then((accepted) => {
              setActiveJobId(accepted.job_id);
              void refreshJobs().catch(() => undefined);
              announcePolite(
                `Scénario lancé sur ${presetTargets.length} cible(s).`,
              );
            })
            .catch((err) => {
              const viewErr = toViewError(
                err,
                "ERR_RUNTIME_IO",
                "Erreur au lancement du scénario",
              );
              setSubmitError(viewErr);
              announceAssertive(viewErr.message);
            })
            .finally(() => {
              setSubmitting(false);
            });
        }
      }
    }

    clearStudioPreset();
  }, [
    studioPreset,
    studioAutoSubmitPending,
    setStudioAutoSubmitPending,
    clearStudioPreset,
    setActiveJobId,
    refreshJobs,
    announcePolite,
    announceAssertive,
  ]);

  // Purger toute cible Colab ou hybride lors de la désactivation Colab (SEC-CU-01)
  useEffect(() => {
    if (!colabEnabled) {
      setSelectedTargets((prev) => {
        const next = prev.filter((id) => !isColabOrHybridTarget(id));
        return next.length === prev.length ? prev : next;
      });
    }
  }, [colabEnabled]);

  // K02 : en mode liste, retirer automatiquement fibgpu:cuda-cufft
  useEffect(() => {
    if (mode === "list" && selectedTargets.includes("fibgpu:cuda-cufft")) {
      setSelectedTargets((prev) =>
        prev.filter((id) => id !== "fibgpu:cuda-cufft"),
      );
    }
  }, [mode, selectedTargets]);

  // Invalider immédiatement le pré-vol dès modification des paramètres structurants
  useEffect(() => {
    setPreflight(null);
  }, [
    mode,
    nValue,
    listSpec,
    selectedTargets,
    format,
    allowSlowFp64,
    noFibCpu,
    fibgpuThreads,
    fibcpugpuThreads,
    fibcpugpuSpill,
    exportBin,
    exportZstd,
  ]);

  const hasFibGpuTarget = useMemo(
    () => selectedTargets.some((t) => t.startsWith("fibgpu:")),
    [selectedTargets],
  );
  const hasFibCpuGpuTarget = useMemo(
    () => selectedTargets.some((t) => t.startsWith("fibcpugpu:")),
    [selectedTargets],
  );

  const inputValidation = useMemo(() => {
    if (mode === "single") {
      return validateUint64(nValue);
    }
    return parseListSpecCount(listSpec);
  }, [mode, nValue, listSpec]);

  const showInputError = !inputValidation.ok && (inputTouched || formSubmitted);

  const buildRequest = useCallback((): RunRequest => {
    const zstdAllowed = isExportZstdAllowedForTargets(mode, selectedTargets);
    const req: RunRequest = {
      mode,
      targets: selectedTargets,
      format,
      precision,
      timeout_sec: timeoutSec,
      export_bin: exportBin,
      export_zstd: exportBin && zstdAllowed ? exportZstd : false,
      override_warnings: overrideWarnings,
    };
    if (mode === "single") {
      req.n = nValue.trim();
    } else {
      req.list_spec = listSpec.trim();
    }
    if (
      hasFibGpuTarget &&
      (allowSlowFp64 || noFibCpu || fibgpuThreads !== undefined)
    ) {
      req.fibgpu = {
        ...(allowSlowFp64 ? { allow_slow_fp64: true } : {}),
        ...(noFibCpu ? { no_fibcpu: true } : {}),
        ...(fibgpuThreads !== undefined ? { threads: fibgpuThreads } : {}),
      };
    }
    const parsedCpuGpuThreads = Number(fibcpugpuThreads.trim());
    const hasCustomThreads =
      fibcpugpuThreads.trim() !== "" &&
      Number.isInteger(parsedCpuGpuThreads) &&
      parsedCpuGpuThreads > 0;
    if (
      hasFibCpuGpuTarget &&
      (hasCustomThreads || fibcpugpuSpill !== "auto")
    ) {
      req.fibcpugpu = {
        ...(hasCustomThreads ? { threads: parsedCpuGpuThreads } : {}),
        ...(fibcpugpuSpill !== "auto" ? { spill: fibcpugpuSpill } : {}),
      };
    }
    return req;
  }, [
    mode,
    selectedTargets,
    format,
    precision,
    timeoutSec,
    exportBin,
    exportZstd,
    overrideWarnings,
    nValue,
    listSpec,
    hasFibGpuTarget,
    allowSlowFp64,
    noFibCpu,
    fibgpuThreads,
    hasFibCpuGpuTarget,
    fibcpugpuThreads,
    fibcpugpuSpill,
  ]);

  const clientWarnings = useMemo(
    () => evaluateClientRunWarnings(buildRequest()),
    [buildRequest],
  );

  const hasBlockingWarning = useMemo(() => {
    const localBlock = clientWarnings.some((w) => w.blockingWithoutOverride);
    const serverBlock =
      preflight?.warnings?.some((w) => w.blocking_without_override) ?? false;
    return localBlock || serverBlock;
  }, [clientWarnings, preflight]);

  const toggleTarget = (id: TargetID) => {
    setSelectedTargets((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const handleModeChange = (next: "single" | "list") => {
    setMode(next);
    setInputTouched(false);
    setFormSubmitted(false);
  };

  const handleNChange = (next: string) => {
    setNValue(next);
    setInputTouched(false);
    setFormSubmitted(false);
  };

  const handleListSpecChange = (next: string) => {
    setListSpec(next);
    setInputTouched(false);
    setFormSubmitted(false);
  };

  const handlePreflightCheck = async () => {
    setFormSubmitted(true);
    if (!inputValidation.ok || selectedTargets.length === 0) return;
    setSubmitError(null);
    try {
      const res = await cockpitApi.preflight(buildRequest());
      setPreflight(res);
    } catch (err) {
      const viewErr = toViewError(err, "ERR_RUNTIME_IO", "Échec du pré-vol");
      setSubmitError(viewErr);
      announceAssertive(viewErr.message);
    }
  };

  const handleSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    setFormSubmitted(true);
    if (!inputValidation.ok || selectedTargets.length === 0) return;
    if (hasBlockingWarning && !overrideWarnings) {
      setSubmitError({
        code: "ERR_WARNING_CONFIRM_REQUIRED",
        message:
          "Un avertissement de temps de calcul élevé nécessite votre confirmation explicite avant le lancement.",
        suggestedActions: ["confirm_override_warnings"],
      });
      return;
    }

    setSubmitting(true);
    setSubmitError(null);
    try {
      const accepted = await cockpitApi.createRun(buildRequest());
      setActiveJobId(accepted.job_id);
      void refreshJobs().catch(() => undefined);
      announcePolite(
        `Exécution lancée sur ${selectedTargets.length} cible(s).`,
      );
    } catch (err) {
      const viewErr = toViewError(err, "ERR_RUNTIME_IO", "Erreur au lancement");
      setSubmitError(viewErr);
      announceAssertive(viewErr.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleCancel = async () => {
    if (!activeJobId) return;
    try {
      await cockpitApi.cancelJob(activeJobId);
      announcePolite("Demande d'annulation envoyée.");
    } catch {
      // ignore
    }
  };

  const handleBuildMissingTarget = useCallback(async () => {
    const missingFromSelection = selectedTargets.filter((tid) => {
      const st = env?.targets.find((t) => t.info.id === tid);
      return st?.state === "missing" || st?.state === "stale";
    });
    const toBuild =
      missingFromSelection.length > 0
        ? missingFromSelection
        : selectedTargets.length > 0
          ? selectedTargets
          : (["fibcpu:fast"] as TargetID[]);
    try {
      const accepted = await cockpitApi.startBuilds({ targets: toBuild });
      setBuildJobId(accepted.job_id);
      setSubmitError(null);
      void refreshJobs().catch(() => undefined);
      announcePolite(`Compilation lancée (${toBuild.join(", ")}).`);
    } catch (err) {
      const viewErr = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Impossible de compiler la cible manquante",
      );
      setSubmitError(viewErr);
      announceAssertive(viewErr.message);
    }
  }, [announceAssertive, announcePolite, env?.targets, refreshJobs, selectedTargets]);

  const handleErrorAction = (
    action: ErrorActionId,
    payload?: { maxSupportedN?: string },
  ) => {
    switch (action) {
      case "apply_max_supported_n":
        if (payload?.maxSupportedN) {
          setMode("single");
          setNValue(payload.maxSupportedN);
          setSubmitError(null);
        }
        break;
      case "switch_cuda_ntt":
        setSelectedTargets((prev) => [
          ...prev.filter((id) => id !== "fibgpu:cuda-cufft"),
          ...(prev.includes("fibgpu:cuda-ntt")
            ? []
            : (["fibgpu:cuda-ntt"] as TargetID[])),
        ]);
        setSubmitError(null);
        break;
      case "enable_allow_slow_fp64":
        setAllowSlowFp64(true);
        setSubmitError(null);
        break;
      case "enable_no_fibcpu":
        setNoFibCpu(true);
        setSubmitError(null);
        break;
      case "confirm_override_warnings":
        setOverrideWarnings(true);
        setSubmitError(null);
        break;
      case "build_missing_target":
        void handleBuildMissingTarget();
        break;
      case "use_colab_gpu":
      case "open_colab_optin":
      case "open_colab_doctor":
      case "use_larger_colab_gpu":
        // Redirection vers Experts -> FibGPU Colab sans jamais activer Colab (0 CU strict)
        openColabReplayPreset({
          mode: "single",
          n: mode === "single" ? nValue.trim() : undefined,
          format,
        });
        setSubmitError(null);
        break;
      case "reduce_n":
        document.getElementById("studio-n-input")?.focus();
        setSubmitError(null);
        break;
      case "increase_timeout":
        setTimeoutSec((prev) => Math.min(3600, Math.max(prev * 2, 600)));
        setSubmitError(null);
        break;
      case "adjust_threads":
      case "adjust_memory_limit":
        setExpertTab("fibcpu");
        setActiveView("experts");
        setSubmitError(null);
        break;
      default:
        break;
    }
  };

  const canSubmit =
    !submitting &&
    inputValidation.ok &&
    selectedTargets.length > 0 &&
    (!hasBlockingWarning || overrideWarnings);

  const estFibcLocal =
    mode === "single" && inputValidation.ok
      ? formatBytesIEC(estimateFibcBytes(nValue))
      : null;

  const isRunning =
    jobStream.job !== null &&
    [
      "queued",
      "preflight",
      "waiting_lock",
      "running",
      "verifying",
      "canceling",
    ].includes(jobStream.job.state);

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <span className="bp-section-tag">
            STUDIO D&apos;EXÉCUTION · COMPARATIF LOCAL
          </span>
          <h1 className="view-title">
            Studio d&apos;exécution — Duel &amp; Parité
          </h1>
          <p className="view-subtitle">
            Exécutez et confrontez jusqu&apos;à 13 cibles locales avec preuve
            SHA-256 et streaming SSE
          </p>
        </div>
        <StatusBadge variant="0cu" />
      </div>

      <form
        className="stack"
        data-primary-form=""
        onSubmit={(e) => void handleSubmit(e)}
      >
        <div className="grid-60-40">
          <StudioConfigForm
            env={env}
            mode={mode}
            onModeChange={handleModeChange}
            nValue={nValue}
            onNChange={handleNChange}
            listSpec={listSpec}
            onListSpecChange={handleListSpecChange}
            inputValidation={inputValidation}
            showInputError={showInputError}
            onInputBlur={() => setInputTouched(true)}
            estFibcLocal={estFibcLocal}
            selectedTargets={selectedTargets}
            onToggleTarget={toggleTarget}
            onSelectTargets={setSelectedTargets}
            format={format}
            onFormatChange={setFormat}
            precision={precision}
            onPrecisionChange={setPrecision}
            timeoutSec={timeoutSec}
            onTimeoutChange={setTimeoutSec}
            exportBin={exportBin}
            onExportBinChange={setExportBin}
            exportZstd={exportZstd}
            onExportZstdChange={setExportZstd}
            allowSlowFp64={allowSlowFp64}
            onAllowSlowFp64Change={setAllowSlowFp64}
            noFibCpu={noFibCpu}
            onNoFibCpuChange={setNoFibCpu}
            hasFibGpuTarget={hasFibGpuTarget}
            hasFibCpuGpuTarget={hasFibCpuGpuTarget}
            fibcpugpuThreads={fibcpugpuThreads}
            onFibcpugpuThreadsChange={setFibcpugpuThreads}
            fibcpugpuSpill={fibcpugpuSpill}
            onFibcpugpuSpillChange={setFibcpugpuSpill}
          />

          <StudioPreflightCard
            preflight={preflight}
            estFibcLocal={estFibcLocal}
            clientWarnings={clientWarnings}
            hasBlockingWarning={hasBlockingWarning}
            overrideWarnings={overrideWarnings}
            onOverrideWarningsChange={setOverrideWarnings}
            onCheckPreflight={() => void handlePreflightCheck()}
            canSubmit={canSubmit}
            submitting={submitting}
            selectedTargetCount={selectedTargets.length}
            isRunning={isRunning}
            onCancel={() => void handleCancel()}
          />
        </div>
      </form>

      {submitError && (
        <ErrorActionBanner
          code={submitError.code}
          message={submitError.message}
          maxSupportedN={submitError.maxSupportedN}
          suggestedActions={submitError.suggestedActions}
          onAction={handleErrorAction}
        />
      )}

      {buildJobId && (
        <ActiveJobBar
          jobId={buildJobId}
          title="Compilation de la cible manquante"
          onJobCompleted={() => {
            void refreshEnv().catch(() => undefined);
            void refreshJobs().catch(() => undefined);
            announcePolite("Compilation terminée — cibles actualisées.");
          }}
        />
      )}

      {jobStream.job && (
        <StudioResultsPanel
          job={jobStream.job}
          onErrorAction={handleErrorAction}
        />
      )}

      <StudioLiveExecution
        activeJobId={activeJobId}
        jobStream={jobStream}
        isRunning={isRunning}
        logPaused={logPaused}
        onToggleLogPause={() => setLogPaused(!logPaused)}
        onCancel={() => void handleCancel()}
      />
    </div>
  );
}

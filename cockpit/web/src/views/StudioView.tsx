import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { LogViewer } from "../components/LogViewer";
import { StatusBadge } from "../components/StatusBadge";
import { GpuSparkline } from "../components/charts/GpuSparkline";
import { useCockpitState } from "../hooks/useCockpitState";
import { useJobStream } from "../hooks/useJobStream";
import {
  estimateFibcBytes,
  formatBytesIEC,
  formatUint64Grouped,
} from "../lib/format";
import {
  evaluateClientRunWarnings,
  parseListSpecCount,
  validateUint64,
} from "../lib/validators";
import type {
  ErrorCode,
  PreflightResult,
  RunRequest,
  TargetID,
} from "../types/api";
import { StudioResultsPanel } from "./StudioResultsPanel";

const PRESETS: Array<{ label: string; value: string }> = [
  { label: "93", value: "93" },
  { label: "1000", value: "1000" },
  { label: "1M", value: "1000000" },
  { label: "10M", value: "10000000" },
  { label: "100M", value: "100000000" },
  { label: "1B", value: "1000000000" },
  { label: "10B", value: "10000000000" },
];

const LOCAL_TARGET_GROUPS: Array<{
  title: string;
  targets: TargetID[];
}> = [
  {
    title: "FibCPU",
    targets: ["fibcpu:fast", "fibcpu:matrix", "fibcpu:fft", "fibcpu:all"],
  },
  {
    title: "FibPolyglotte",
    targets: ["poly:go", "poly:rust", "poly:ts", "poly:py"],
  },
  {
    title: "FibGPU (WSL2 / Linux)",
    targets: ["fibgpu:cpu-flint", "fibgpu:cuda-ntt", "fibgpu:cuda-cufft"],
  },
];

export interface StudioViewProps {
  initialRequest?: Partial<RunRequest>;
}

export function StudioView({ initialRequest }: StudioViewProps) {
  const {
    env,
    activeJobId,
    setActiveJobId,
    logPaused,
    setLogPaused,
    studioPreset,
    clearStudioPreset,
    announcePolite,
    announceAssertive,
  } = useCockpitState();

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
  const [overrideWarnings, setOverrideWarnings] = useState(
    initialRequest?.override_warnings ?? false,
  );

  const [preflight, setPreflight] = useState<PreflightResult | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<{
    code: ErrorCode;
    message: string;
    maxSupportedN?: string;
    suggestedActions?: string[];
  } | null>(null);

  const jobStream = useJobStream(activeJobId, { paused: logPaused });

  // Appliquer un preset lancé depuis DashboardView ou Historique
  useEffect(() => {
    if (!studioPreset) return;
    if (studioPreset.mode) setMode(studioPreset.mode);
    if (studioPreset.n) setNValue(studioPreset.n);
    if (studioPreset.list_spec) setListSpec(studioPreset.list_spec);
    if (studioPreset.targets) setSelectedTargets(studioPreset.targets);
    if (studioPreset.format) setFormat(studioPreset.format);
    clearStudioPreset();
  }, [studioPreset, clearStudioPreset]);

  // K02 : en mode liste, retirer automatiquement fibgpu:cuda-cufft
  useEffect(() => {
    if (mode === "list" && selectedTargets.includes("fibgpu:cuda-cufft")) {
      setSelectedTargets((prev) =>
        prev.filter((id) => id !== "fibgpu:cuda-cufft"),
      );
    }
  }, [mode, selectedTargets]);

  const inputValidation = useMemo(() => {
    if (mode === "single") {
      return validateUint64(nValue);
    }
    return parseListSpecCount(listSpec);
  }, [mode, nValue, listSpec]);

  const buildRequest = useCallback((): RunRequest => {
    const req: RunRequest = {
      mode,
      targets: selectedTargets,
      format,
      precision,
      timeout_sec: timeoutSec,
      export_bin: exportBin,
      export_zstd: exportBin ? exportZstd : false,
      override_warnings: overrideWarnings,
    };
    if (mode === "single") {
      req.n = nValue.trim();
    } else {
      req.list_spec = listSpec.trim();
    }
    if (allowSlowFp64 || noFibCpu) {
      req.fibgpu = {
        allow_slow_fp64: allowSlowFp64 || undefined,
        no_fibcpu: noFibCpu || undefined,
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
    allowSlowFp64,
    noFibCpu,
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

  const handlePreflightCheck = async () => {
    if (!inputValidation.ok || selectedTargets.length === 0) return;
    setSubmitError(null);
    try {
      const res = await cockpitApi.preflight(buildRequest());
      setPreflight(res);
    } catch (err) {
      if (err instanceof ApiError) {
        setSubmitError({
          code: err.code,
          message: err.message,
          maxSupportedN: err.maxSupportedN,
          suggestedActions: err.suggestedActions,
        });
      }
    }
  };

  const handleSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!inputValidation.ok || selectedTargets.length === 0) return;
    if (hasBlockingWarning && !overrideWarnings) {
      setSubmitError({
        code: "ERR_WARNING_CONFIRM_REQUIRED",
        message:
          "Un avertissement bloquant nécessite la confirmation explicite override_warnings (K08/K11).",
      });
      return;
    }

    setSubmitting(true);
    setSubmitError(null);
    try {
      const accepted = await cockpitApi.createRun(buildRequest());
      setActiveJobId(accepted.job_id);
      announcePolite(
        `Exécution lancée sur ${selectedTargets.length} cible(s).`,
      );
    } catch (err) {
      if (err instanceof ApiError) {
        setSubmitError({
          code: err.code,
          message: err.message,
          maxSupportedN: err.maxSupportedN,
          suggestedActions: err.suggestedActions,
        });
        announceAssertive(err.message);
      } else {
        const msg = err instanceof Error ? err.message : "Erreur au lancement";
        setSubmitError({ code: "ERR_RUNTIME_IO", message: msg });
        announceAssertive(msg);
      }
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

  const handleErrorAction = (
    action: ErrorActionId,
    payload?: { maxSupportedN?: string },
  ) => {
    if (action === "apply_max_supported_n" && payload?.maxSupportedN) {
      setMode("single");
      setNValue(payload.maxSupportedN);
      setSubmitError(null);
    } else if (action === "switch_cuda_ntt") {
      setSelectedTargets((prev) => [
        ...prev.filter((id) => id !== "fibgpu:cuda-cufft"),
        ...(prev.includes("fibgpu:cuda-ntt") ? [] : (["fibgpu:cuda-ntt"] as TargetID[])),
      ]);
      setSubmitError(null);
    } else if (action === "enable_allow_slow_fp64") {
      setAllowSlowFp64(true);
      setSubmitError(null);
    } else if (action === "enable_no_fibcpu") {
      setNoFibCpu(true);
      setSubmitError(null);
    } else if (action === "confirm_override_warnings") {
      setOverrideWarnings(true);
      setSubmitError(null);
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
    ["queued", "preflight", "waiting_lock", "running", "verifying", "canceling"].includes(
      jobStream.job.state,
    );

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <h1 className="view-title">Studio d&apos;exécution — Duel &amp; Parité</h1>
          <p className="view-subtitle">
            Exécutez et confrontez jusqu&apos;à 11 cibles locales avec preuve SHA-256 et streaming SSE
          </p>
        </div>
        <StatusBadge variant="0cu" />
      </div>

      <form className="stack" onSubmit={(e) => void handleSubmit(e)}>
        {/* Mode + Entrée N / Liste */}
        <section className="card">
          <div className="row" style={{ justifyContent: "space-between" }}>
            <div className="row" role="radiogroup" aria-label="Mode d'entrée">
              <label className="row" style={{ cursor: "pointer" }}>
                <input
                  type="radio"
                  name="studio-mode"
                  checked={mode === "single"}
                  onChange={() => setMode("single")}
                />
                <span>Terme unique (N)</span>
              </label>
              <label className="row" style={{ cursor: "pointer" }}>
                <input
                  type="radio"
                  name="studio-mode"
                  checked={mode === "list"}
                  onChange={() => setMode("list")}
                />
                <span>Liste / Plage</span>
              </label>
            </div>

            {mode === "single" && (
              <div className="row" aria-label="Préréglages N">
                {PRESETS.map((p) => (
                  <button
                    key={p.label}
                    type="button"
                    className={`btn btn--sm mono-num${nValue === p.value ? " btn--primary" : ""}`}
                    onClick={() => setNValue(p.value)}
                  >
                    {p.label}
                  </button>
                ))}
              </div>
            )}
          </div>

          {mode === "single" ? (
            <div className="row">
              <label htmlFor="studio-n-input" style={{ fontWeight: 600 }}>
                Indice N (uint64) :
              </label>
              <input
                id="studio-n-input"
                type="text"
                inputMode="numeric"
                className="input mono-num"
                value={nValue}
                onChange={(e) => setNValue(e.target.value)}
                style={{ minWidth: "240px" }}
              />
              {inputValidation.ok && (
                <span className="mono-num" style={{ color: "var(--text-secondary)", fontSize: "0.8rem" }}>
                  F({formatUint64Grouped(nValue)}) · .fibc estimé : {estFibcLocal}
                </span>
              )}
            </div>
          ) : (
            <div className="row">
              <label htmlFor="studio-list-input" style={{ fontWeight: 600 }}>
                Spécification (N, A..B ou n1,n2,...) :
              </label>
              <input
                id="studio-list-input"
                type="text"
                className="input mono-num"
                value={listSpec}
                onChange={(e) => setListSpec(e.target.value)}
                style={{ minWidth: "260px" }}
              />
              {inputValidation.ok && (
                <span className="mono-num" style={{ color: "var(--text-secondary)", fontSize: "0.8rem" }}>
                  {(inputValidation.value as { count: number }).count} terme(s) (plafond 100 001)
                </span>
              )}
            </div>
          )}

          {!inputValidation.ok && (
            <div className="banner banner--error" role="alert">
              <span>{inputValidation.message}</span>
            </div>
          )}
        </section>

        {/* Sélection des cibles + Pré-vol */}
        <div className="grid-60-40">
          <section className="card" aria-label="Sélection des cibles">
            <h2 className="card-title">Sélection des cibles ({selectedTargets.length})</h2>
            <div className="stack">
              {LOCAL_TARGET_GROUPS.map((grp) => (
                <div key={grp.title} className="stack" style={{ gap: "6px" }}>
                  <strong style={{ fontSize: "0.82rem", color: "var(--text-secondary)" }}>
                    {grp.title}
                  </strong>
                  <div className="row">
                    {grp.targets.map((targetId) => {
                      const isCufftListBlocked =
                        mode === "list" && targetId === "fibgpu:cuda-cufft";
                      const statusItem = env?.targets.find(
                        (t) => t.info.id === targetId,
                      );
                      const isUnavailable =
                        statusItem?.state === "unavailable" ||
                        statusItem?.state === "missing";
                      const disabled = isCufftListBlocked || isUnavailable;
                      const checked = selectedTargets.includes(targetId);

                      return (
                        <label
                          key={targetId}
                          className="row"
                          title={
                            isCufftListBlocked
                              ? "Bloqué en mode list (K02 : utilisez cuda-ntt ou cpu-flint)"
                              : statusItem?.skip_reason
                          }
                          style={{
                            padding: "5px 9px",
                            borderRadius: "var(--radius-sm)",
                            border: `1px solid ${checked ? "var(--accent-cpu)" : "var(--border-subtle)"}`,
                            background: checked
                              ? "var(--accent-cpu-soft)"
                              : "var(--bg-canvas)",
                            opacity: disabled ? 0.5 : 1,
                            cursor: disabled ? "not-allowed" : "pointer",
                          }}
                        >
                          <input
                            type="checkbox"
                            checked={checked}
                            disabled={disabled}
                            aria-label={targetId}
                            onChange={() => toggleTarget(targetId)}
                          />
                          <span className="mono-num" style={{ fontSize: "0.82rem" }}>
                            {targetId}
                          </span>
                          {isCufftListBlocked && (
                            <span style={{ fontSize: "0.7rem", color: "var(--accent-poly)" }}>
                              (K02)
                            </span>
                          )}
                        </label>
                      );
                    })}
                  </div>
                </div>
              ))}
            </div>

            <div className="row" style={{ marginTop: "6px" }}>
              <label className="row">
                <span>Format :</span>
                <select
                  className="select"
                  value={format}
                  onChange={(e) =>
                    setFormat(e.target.value as "bin" | "sci" | "none")
                  }
                >
                  <option value="bin">FIBC vérifié (bin)</option>
                  <option value="sci">Scientifique O(1) (sci)</option>
                  <option value="none">Aucun (none)</option>
                </select>
              </label>

              <label className="row">
                <span>Précision :</span>
                <input
                  type="number"
                  min={1}
                  max={34}
                  className="input mono-num"
                  style={{ width: "68px" }}
                  value={precision}
                  onChange={(e) => setPrecision(Number(e.target.value))}
                />
              </label>

              <label className="row">
                <span>Timeout (s) :</span>
                <input
                  type="number"
                  min={5}
                  max={3600}
                  className="input mono-num"
                  style={{ width: "80px" }}
                  value={timeoutSec}
                  onChange={(e) => setTimeoutSec(Number(e.target.value))}
                />
              </label>
            </div>

            <div className="row">
              <label className="row" style={{ cursor: "pointer" }}>
                <input
                  type="checkbox"
                  checked={exportBin}
                  onChange={(e) => setExportBin(e.target.checked)}
                />
                <span>Exporter .fibc</span>
              </label>
              <label className="row" style={{ cursor: "pointer" }}>
                <input
                  type="checkbox"
                  checked={exportZstd}
                  disabled={!exportBin}
                  onChange={(e) => setExportZstd(e.target.checked)}
                />
                <span>Compresser .zst (FibGPU)</span>
              </label>
              <label className="row" style={{ cursor: "pointer" }}>
                <input
                  type="checkbox"
                  checked={allowSlowFp64}
                  onChange={(e) => setAllowSlowFp64(e.target.checked)}
                />
                <span>--allow-slow-fp64</span>
              </label>
              <label className="row" style={{ cursor: "pointer" }}>
                <input
                  type="checkbox"
                  checked={noFibCpu}
                  onChange={(e) => setNoFibCpu(e.target.checked)}
                />
                <span>--no-fibcpu</span>
              </label>
            </div>
          </section>

          <section className="card" aria-label="Pré-vol et estimations">
            <div className="row" style={{ justifyContent: "space-between" }}>
              <h2 className="card-title">Pré-vol &amp; Estimations</h2>
              <button
                type="button"
                className="btn btn--sm"
                onClick={() => {
                  void handlePreflightCheck();
                }}
              >
                Évaluer pré-vol
              </button>
            </div>

            <div className="stack mono-num" style={{ gap: "4px", fontSize: "0.82rem" }}>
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
                Coût estimé : <strong>0.00 CU (Local)</strong>
              </div>
            </div>

            {(clientWarnings.length > 0 || (preflight?.warnings.length ?? 0) > 0) && (
              <div className="banner banner--warn" role="status">
                {clientWarnings.map((w) => (
                  <div key={w.code} style={{ fontSize: "0.82rem" }}>
                    <strong>{w.code}</strong> : {w.message}
                  </div>
                ))}
                {preflight?.warnings.map((w, idx) => (
                  <div key={`srv-${idx}`} style={{ fontSize: "0.82rem" }}>
                    <strong>{w.code}</strong> : {w.message}
                  </div>
                ))}
              </div>
            )}

            {hasBlockingWarning && (
              <label className="row" style={{ cursor: "pointer", fontWeight: 600 }}>
                <input
                  type="checkbox"
                  checked={overrideWarnings}
                  onChange={(e) => setOverrideWarnings(e.target.checked)}
                />
                <span>Confirmer malgré l&apos;avertissement (override_warnings)</span>
              </label>
            )}

            <div className="row" style={{ marginTop: "auto" }}>
              <button
                type="submit"
                className="btn btn--primary"
                disabled={!canSubmit}
              >
                {submitting
                  ? "Lancement..."
                  : `Lancer (${selectedTargets.length} cible(s))`}
              </button>

              {isRunning && (
                <button
                  type="button"
                  className="btn btn--danger"
                  onClick={() => {
                    void handleCancel();
                  }}
                >
                  Annuler
                </button>
              )}
            </div>
          </section>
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

      {jobStream.gpuSamples.length > 0 && (
        <div className="card">
          <GpuSparkline samples={jobStream.gpuSamples} />
        </div>
      )}

      {jobStream.job && (
        <StudioResultsPanel
          job={jobStream.job}
          onErrorAction={handleErrorAction}
        />
      )}

      {activeJobId && (
        <LogViewer
          logs={jobStream.logs}
          paused={logPaused}
          droppedCount={jobStream.droppedLogCount}
          isDegraded={jobStream.isDegraded}
          onTogglePause={() => setLogPaused(!logPaused)}
          onClear={jobStream.clearLogs}
        />
      )}
    </div>
  );
}

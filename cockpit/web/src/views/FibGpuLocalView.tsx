import { useCallback, useMemo, useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ActiveJobBar } from "../components/ActiveJobBar";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { MaxRoeGauge } from "../components/charts/MaxRoeGauge";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useNavUi } from "../hooks/useNavUi";
import { toViewError, type ViewErrorState } from "../lib/errors";
import { formatDurationMs, formatUint64Grouped } from "../lib/format";
import {
  parseListSpecCount,
  validateFibGpuD2,
  validateUint64,
  type ValidationResult,
} from "../lib/validators";
import type {
  BenchmarkCampaignResult,
  JobRecord,
  TargetID,
} from "../types/api";

export interface FibGpuLocalOomState {
  engine: "cuda-ntt" | "cuda-cufft";
  message: string;
  maxSupportedN?: string;
  requestedBytes?: string;
  freeBytes?: string;
}

interface LocalBenchRow {
  n: string;
  target_id: TargetID;
  minMs: number | null;
  medianMs: number | null;
  p95Ms: number | null;
  maxMs: number | null;
  wallMedianMs: number;
  cuDelta: number;
}

const LOCAL_BENCH_COLUMNS: readonly DataTableColumn<LocalBenchRow>[] = [
  {
    key: "n",
    header: "N",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (row) => formatUint64Grouped(row.n),
  },
  {
    key: "target",
    header: "Cible",
    cellClassName: "mono-num",
    render: (row) => row.target_id,
  },
  {
    key: "min",
    header: "min",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.minMs),
  },
  {
    key: "median",
    header: "médiane",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.medianMs),
  },
  {
    key: "p95",
    header: "p95",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.p95Ms),
  },
  {
    key: "max",
    header: "max",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.maxMs),
  },
  {
    key: "wall",
    header: "wall médiane",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.wallMedianMs),
  },
  {
    key: "cu",
    header: "CU",
    cellClassName: "mono-num",
    render: (row) => `${row.cuDelta.toFixed(2)} CU`,
  },
];

function parseAndValidateLocalBenchScales(
  raw: string,
): ValidationResult<string[]> {
  const trimmed = raw.trim();
  if (!trimmed) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message:
        "Au moins une échelle N (uint64) est requise pour le benchmark FibGPU local.",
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

function engineToLocalTargetId(
  engine: "cpu-flint" | "cuda-ntt" | "cuda-cufft",
): TargetID {
  if (engine === "cpu-flint") return "fibgpu:cpu-flint";
  if (engine === "cuda-ntt") return "fibgpu:cuda-ntt";
  return "fibgpu:cuda-cufft";
}

export interface FibGpuLocalViewProps {
  initialMaxRoe?: number | null;
  initialOom?: FibGpuLocalOomState | null;
  initialBenchResult?: BenchmarkCampaignResult | null;
  connectFn?: typeof connectSseStream;
}

export function FibGpuLocalView({
  initialMaxRoe = null,
  initialOom = null,
  initialBenchResult = null,
  connectFn,
}: FibGpuLocalViewProps) {
  const { refreshEnv } = useEnv();
  const { setActiveJobId } = useJobs();
  const { announcePolite, announceAssertive, setActiveView, setExpertTab } =
    useNavUi();

  const [subcmd, setSubcmd] = useState<"run" | "list">("run");
  const [engine, setEngine] = useState<"cpu-flint" | "cuda-ntt" | "cuda-cufft">(
    "cuda-ntt",
  );
  const [nValue, setNValue] = useState("1000000000");
  const [listSpec, setListSpec] = useState("0..1000");
  const [threads, setThreads] = useState("7");
  const [allowSlowFp64, setAllowSlowFp64] = useState(false);
  const [noFibCpu, setNoFibCpu] = useState(false);
  const [exportBin, setExportBin] = useState(false);
  const [exportZstd, setExportZstd] = useState(false);

  // Bench local
  const [benchScales, setBenchScales] = useState("100000000,1000000000");
  const [warmup, setWarmup] = useState(1);
  const [runs, setRuns] = useState(5);
  const [benchResult, setBenchResult] =
    useState<BenchmarkCampaignResult | null>(initialBenchResult);
  const [maxRoe, setMaxRoe] = useState<number | null>(initialMaxRoe);

  const [localJobId, setLocalJobId] = useState<string | null>(null);
  const [localJobKind, setLocalJobKind] = useState<
    "run" | "bench" | "build" | null
  >(null);

  const [submitting, setSubmitting] = useState(false);
  const [oomState, setOomState] = useState<FibGpuLocalOomState | null>(
    initialOom,
  );
  const [error, setError] = useState<ViewErrorState | null>(null);

  const d2Validation = useMemo(
    () =>
      validateFibGpuD2({
        subcmd,
        target: "local",
        engine,
        threads: engine === "cpu-flint" && threads ? Number(threads) : undefined,
        allow_slow_fp64: engine === "cuda-cufft" ? allowSlowFp64 : undefined,
        no_fibcpu: noFibCpu,
        export_bin: exportBin,
        export_zstd: subcmd === "run" && exportBin ? exportZstd : false,
        format: "bin",
      }),
    [subcmd, engine, threads, allowSlowFp64, noFibCpu, exportBin, exportZstd],
  );

  const handleSubcmdChange = (next: "run" | "list") => {
    setSubcmd(next);
    if (next === "list" && engine === "cuda-cufft") {
      setEngine("cuda-ntt");
    }
    if (next === "list") {
      setExportZstd(false);
    }
  };

  const handleRunLocal = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!d2Validation.ok) {
      setError({ code: d2Validation.code, message: d2Validation.message });
      return;
    }
    if (subcmd === "run") {
      const nCheck = validateUint64(nValue);
      if (!nCheck.ok) {
        setError({ code: nCheck.code, message: nCheck.message });
        return;
      }
    } else {
      const listCheck = parseListSpecCount(listSpec);
      if (!listCheck.ok) {
        setError({ code: listCheck.code, message: listCheck.message });
        return;
      }
    }

    setSubmitting(true);
    setError(null);
    setOomState(null);
    try {
      const targetId = engineToLocalTargetId(engine);
      const accepted = await cockpitApi.createRun({
        mode: subcmd === "run" ? "single" : "list",
        n: subcmd === "run" ? nValue.trim() : undefined,
        list_spec: subcmd === "list" ? listSpec.trim() : undefined,
        targets: [targetId],
        format: "bin",
        export_bin: exportBin,
        export_zstd: subcmd === "run" && exportBin ? exportZstd : false,
        fibgpu: {
          threads: engine === "cpu-flint" ? Number(threads) : undefined,
          allow_slow_fp64:
            engine === "cuda-cufft" ? allowSlowFp64 : undefined,
          no_fibcpu: noFibCpu,
        },
      });
      setLocalJobKind("run");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(`Job FibGPU local (${targetId}) lancé (0 CU).`);
    } catch (err) {
      if (err instanceof ApiError && err.code === "ERR_PREFLIGHT_VRAM") {
        setOomState({
          engine: engine === "cuda-cufft" ? "cuda-cufft" : "cuda-ntt",
          message: err.message,
          maxSupportedN: err.maxSupportedN,
        });
      } else {
        const mapped = toViewError(err, "ERR_RUNTIME_IO", "Erreur FibGPU local");
        setError(mapped);
        announceAssertive(mapped.message);
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunBenchLocal = async (e: React.FormEvent) => {
    e.preventDefault();
    const scalesCheck = parseAndValidateLocalBenchScales(benchScales);
    if (!scalesCheck.ok) {
      setError({ code: scalesCheck.code, message: scalesCheck.message });
      return;
    }
    if (!Number.isInteger(warmup) || warmup < 0) {
      setError({ code: "ERR_USAGE", message: "warmup doit être un entier >= 0." });
      return;
    }
    if (!Number.isInteger(runs) || runs < 1) {
      setError({ code: "ERR_USAGE", message: "runs doit être un entier >= 1." });
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const targetId = engineToLocalTargetId(engine);
      const accepted = await cockpitApi.startBenchmark({
        targets: [targetId],
        scales: scalesCheck.value,
        warmup,
        runs,
        fibgpu: {
          threads: engine === "cpu-flint" ? Number(threads) : undefined,
          allow_slow_fp64:
            engine === "cuda-cufft" ? allowSlowFp64 : undefined,
          no_fibcpu: noFibCpu,
        },
      });
      setLocalJobKind("bench");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(
        `Benchmark fibgpu local lancé (${scalesCheck.value.length} palier(s), 0 CU).`,
      );
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Erreur benchmark FibGPU local",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleBuildMissingTarget = useCallback(async () => {
    const targetId = engineToLocalTargetId(engine);
    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.startBuilds({ targets: [targetId] });
      setLocalJobKind("build");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(`Compilation de ${targetId} lancée.`);
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        `Impossible de compiler ${targetId}`,
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  }, [engine, setActiveJobId, announcePolite, announceAssertive]);

  const handleJobCompleted = useCallback(
    (completedJob: JobRecord) => {
      const gpuResult =
        completedJob.results.find((r) => typeof r.max_roe === "number") ??
        completedJob.results[0];
      if (gpuResult && typeof gpuResult.max_roe === "number") {
        setMaxRoe(gpuResult.max_roe);
      }
      if (gpuResult && gpuResult.status !== "succeeded" && gpuResult.error_code) {
        if (gpuResult.error_code === "ERR_PREFLIGHT_VRAM") {
          setOomState({
            engine:
              gpuResult.target_id === "fibgpu:cuda-cufft"
                ? "cuda-cufft"
                : "cuda-ntt",
            message: gpuResult.error_message ?? "VRAM insuffisante",
            maxSupportedN: gpuResult.max_supported_n,
          });
        } else {
          setError({
            code: gpuResult.error_code,
            message: gpuResult.error_message ?? "Échec FibGPU local",
            maxSupportedN: gpuResult.max_supported_n,
            suggestedActions: gpuResult.suggested_actions,
          });
        }
      }

      if (
        (localJobKind === "bench" || completedJob.kind === "bench") &&
        completedJob.state === "succeeded"
      ) {
        void (async () => {
          try {
            const campaign = await cockpitApi.getBenchmark(completedJob.id);
            setBenchResult(campaign);
          } catch {
            try {
              const list = await cockpitApi.getBenchmarks(5);
              const match = list.campaigns.find(
                (c) => c.job_id === completedJob.id,
              );
              if (match) {
                setBenchResult(match);
              }
            } catch {
              // ignore fallback failure
            }
          }
        })();
      }

      if (
        (localJobKind === "build" || completedJob.kind === "build") &&
        completedJob.state === "succeeded"
      ) {
        void refreshEnv().catch(() => undefined);
        announcePolite("Compilation FibGPU terminée et environnement actualisé.");
      }
    },
    [localJobKind, refreshEnv, announcePolite],
  );

  const handleErrorAction = (
    action: ErrorActionId,
    payload?: { maxSupportedN?: string },
  ) => {
    if (action === "apply_max_supported_n" && payload?.maxSupportedN) {
      setNValue(payload.maxSupportedN);
      setOomState(null);
      setError(null);
    } else if (action === "switch_cuda_ntt") {
      setEngine("cuda-ntt");
      setOomState(null);
      setError(null);
    } else if (action === "enable_allow_slow_fp64") {
      setAllowSlowFp64(true);
      setError(null);
    } else if (action === "enable_no_fibcpu") {
      setNoFibCpu(true);
      setError(null);
    } else if (action === "build_missing_target") {
      void handleBuildMissingTarget();
    } else if (action === "use_colab_gpu") {
      setExpertTab("fibgpu-colab");
      setActiveView("experts");
    }
  };

  const benchRows = useMemo<LocalBenchRow[]>(() => {
    if (!benchResult) return [];
    return benchResult.scales.flatMap((scale) =>
      scale.entries.map((entry) => ({
        n: scale.n,
        target_id: entry.target_id,
        minMs: entry.compute_ms?.min ?? null,
        medianMs: entry.compute_ms?.median ?? null,
        p95Ms: entry.compute_ms?.p95 ?? null,
        maxMs: entry.compute_ms?.max ?? null,
        wallMedianMs: entry.wall_ms.median,
        cuDelta: entry.cu_delta,
      })),
    );
  }, [benchResult]);

  return (
    <div className="stack">
      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
          onAction={handleErrorAction}
        />
      )}

      {/* Assistance OOM différenciée K15 */}
      {oomState && (
        <div className="banner banner--error" role="alert">
          <div className="row">
            <StatusBadge variant="failed" label="ERR_PREFLIGHT_VRAM" />
            <strong>{oomState.message}</strong>
          </div>
          {oomState.engine === "cuda-ntt" && oomState.maxSupportedN ? (
            <div className="row">
              <button
                type="button"
                className="btn btn--sm btn--primary"
                onClick={() => {
                  setNValue(oomState.maxSupportedN!);
                  setOomState(null);
                }}
              >
                Appliquer N = {formatUint64Grouped(oomState.maxSupportedN)}
              </button>
            </div>
          ) : (
            <div className="row">
              <button
                type="button"
                className="btn btn--sm btn--primary"
                onClick={() => {
                  setEngine("cuda-ntt");
                  setOomState(null);
                }}
              >
                Basculer vers cuda-ntt
              </button>
            </div>
          )}
        </div>
      )}

      {localJobId && (
        <ActiveJobBar
          jobId={localJobId}
          title={
            localJobKind === "bench"
              ? "Suivi benchmark FibGPU local"
              : localJobKind === "build"
                ? "Suivi compilation FibGPU"
                : "Suivi FibGPU local (0 CU)"
          }
          onJobCompleted={handleJobCompleted}
          connectFn={connectFn}
        />
      )}

      <div className="grid-60-40">
        {/* Formulaire D2 Local (0 CU) */}
        <form
          className="card card--gpu"
          onSubmit={(e) => void handleRunLocal(e)}
          aria-label="FibGPU Local 0 CU"
        >
          <div className="row justify-between">
            <h2 className="card-title">FibGPU Local (WSL2 / Linux · 0 CU)</h2>
            <StatusBadge variant="0cu" />
          </div>

          <div className="row">
            <label className="row">
              <span>Sous-commande :</span>
              <select
                className="select"
                aria-label="Sous-commande FibGPU"
                value={subcmd}
                onChange={(e) =>
                  handleSubcmdChange(e.target.value as "run" | "list")
                }
              >
                <option value="run">run (terme unique)</option>
                <option value="list">list (plage/liste)</option>
              </select>
            </label>

            <label className="row">
              <span>Moteur :</span>
              <select
                className="select mono-num"
                aria-label="Moteur FibGPU"
                value={engine}
                onChange={(e) =>
                  setEngine(
                    e.target.value as "cpu-flint" | "cuda-ntt" | "cuda-cufft",
                  )
                }
              >
                <option value="cpu-flint">cpu-flint</option>
                <option value="cuda-ntt">cuda-ntt</option>
                <option value="cuda-cufft" disabled={subcmd === "list"}>
                  cuda-cufft{subcmd === "list" ? " (interdit en list — K02)" : ""}
                </option>
              </select>
            </label>
          </div>

          {subcmd === "run" ? (
            <label className="row">
              <span>N :</span>
              <input
                type="text"
                className="input mono-num"
                aria-label="Indice N FibGPU"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                value={nValue}
                onChange={(e) => setNValue(e.target.value)}
              />
            </label>
          ) : (
            <label className="row">
              <span>list_spec :</span>
              <input
                type="text"
                className="input mono-num"
                aria-label="Spécification list FibGPU"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                value={listSpec}
                onChange={(e) => setListSpec(e.target.value)}
              />
            </label>
          )}

          <div className="row">
            <label className="row">
              <span>--threads (cpu-flint) :</span>
              <input
                type="number"
                min={1}
                className="input mono-num"
                aria-label="Threads cpu-flint"
                disabled={engine !== "cpu-flint"}
                value={threads}
                onChange={(e) => setThreads(e.target.value)}
              />
            </label>

            <label className="check-pill">
              <input
                type="checkbox"
                aria-label="--allow-slow-fp64"
                disabled={engine !== "cuda-cufft"}
                checked={allowSlowFp64}
                onChange={(e) => setAllowSlowFp64(e.target.checked)}
              />
              <span>--allow-slow-fp64</span>
            </label>

            <label className="check-pill">
              <input
                type="checkbox"
                checked={noFibCpu}
                onChange={(e) => setNoFibCpu(e.target.checked)}
              />
              <span>--no-fibcpu</span>
            </label>
          </div>

          <div className="row">
            <label className="check-pill">
              <input
                type="checkbox"
                checked={exportBin}
                onChange={(e) => setExportBin(e.target.checked)}
              />
              <span>--export-bin</span>
            </label>

            <label className="check-pill">
              <input
                type="checkbox"
                disabled={!exportBin || subcmd === "list"}
                checked={exportZstd}
                onChange={(e) => setExportZstd(e.target.checked)}
              />
              <span>--zstd</span>
            </label>
          </div>

          {!d2Validation.ok && (
            <div className="banner banner--error" role="alert">
              <span>{d2Validation.message}</span>
            </div>
          )}

          <div className="row">
            <button
              type="submit"
              className="btn btn--primary"
              disabled={submitting || !d2Validation.ok}
            >
              {submitting ? "Exécution..." : "Lancer FibGPU Local (0 CU)"}
            </button>
          </div>
        </form>

        {/* Jauge max_roe + fibgpu bench --target local */}
        <div className="stack">
          {maxRoe !== null && (
            <section className="card" aria-label="Précision FP64 max_roe">
              <h2 className="card-title">Jauge max_roe (cuda-cufft)</h2>
              <MaxRoeGauge value={maxRoe} />
            </section>
          )}

          <form
            className="card"
            onSubmit={(e) => void handleRunBenchLocal(e)}
            aria-label="fibgpu bench local"
          >
            <h2 className="card-title">fibgpu bench --target local (0 CU)</h2>
            <label className="form-field">
              <span className="form-label">
                Échelles N (séparées par virgules)
              </span>
              <input
                type="text"
                className="input mono-num"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                value={benchScales}
                onChange={(e) => setBenchScales(e.target.value)}
              />
            </label>
            <div className="row">
              <label className="row">
                <span>--warmup :</span>
                <input
                  type="number"
                  min={0}
                  className="input mono-num"
                  value={warmup}
                  onChange={(e) => setWarmup(Number(e.target.value))}
                />
              </label>
              <label className="row">
                <span>--runs :</span>
                <input
                  type="number"
                  min={1}
                  className="input mono-num"
                  value={runs}
                  onChange={(e) => setRuns(Number(e.target.value))}
                />
              </label>
            </div>
            <button
              type="submit"
              className="btn btn--primary btn--sm"
              disabled={submitting}
            >
              Lancer bench local
            </button>
          </form>
        </div>
      </div>

      {/* Tableau résultats bench local */}
      {benchResult && (
        <section className="card" aria-label="Résultats fibgpu bench local">
          <div className="row justify-between">
            <h2 className="card-title">
              Résultats fibgpu bench (warmup={benchResult.warmup}, runs=
              {benchResult.runs})
            </h2>
            <div className="row">
              <button
                type="button"
                className="btn btn--sm"
                onClick={() =>
                  void cockpitApi.downloadJobReport(
                    benchResult.job_id,
                    "txt",
                    `fibgpu_bench_${benchResult.job_id}.txt`,
                  )
                }
              >
                Télécharger rapport (.txt)
              </button>
              <button
                type="button"
                className="btn btn--sm"
                onClick={() =>
                  void cockpitApi.downloadJobReport(
                    benchResult.job_id,
                    "json",
                    `fibgpu_bench_${benchResult.job_id}.json`,
                  )
                }
              >
                Télécharger JSON
              </button>
            </div>
          </div>

          <DataTable
            caption="Percentiles compute_ms et wall_ms — fibgpu bench local"
            columns={LOCAL_BENCH_COLUMNS}
            rows={benchRows}
            rowKey={(row) => `${row.n}-${row.target_id}`}
          />
        </section>
      )}
    </div>
  );
}

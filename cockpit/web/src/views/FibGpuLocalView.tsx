import { useMemo, useState } from "react";
import { ApiError, cockpitApi, downloadWithTicket } from "../api/client";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { MaxRoeGauge } from "../components/charts/MaxRoeGauge";
import { useCockpitState } from "../hooks/useCockpitState";
import { formatDurationMs, formatUint64Grouped } from "../lib/format";
import { validateFibGpuD2, validateUint64 } from "../lib/validators";
import type {
  BenchmarkCampaignResult,
  ErrorCode,
  TargetID,
} from "../types/api";

export interface FibGpuLocalOomState {
  engine: "cuda-ntt" | "cuda-cufft";
  message: string;
  maxSupportedN?: string;
  requestedBytes?: string;
  freeBytes?: string;
}

export interface FibGpuLocalViewProps {
  initialMaxRoe?: number | null;
  initialOom?: FibGpuLocalOomState | null;
  initialBenchResult?: BenchmarkCampaignResult | null;
}

export function FibGpuLocalView({
  initialMaxRoe = null,
  initialOom = null,
  initialBenchResult = null,
}: FibGpuLocalViewProps) {
  const { setActiveJobId, announcePolite } = useCockpitState();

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
  const [benchResult] = useState<BenchmarkCampaignResult | null>(
    initialBenchResult,
  );

  const [submitting, setSubmitting] = useState(false);
  const [oomState, setOomState] = useState<FibGpuLocalOomState | null>(
    initialOom,
  );
  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
    maxSupportedN?: string;
  } | null>(null);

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
    }

    setSubmitting(true);
    setError(null);
    setOomState(null);
    try {
      const targetId: TargetID =
        engine === "cpu-flint"
          ? "fibgpu:cpu-flint"
          : engine === "cuda-ntt"
            ? "fibgpu:cuda-ntt"
            : "fibgpu:cuda-cufft";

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
      setActiveJobId(accepted.job_id);
      announcePolite(`Job FibGPU local (${targetId}) lancé (0 CU).`);
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code === "ERR_PREFLIGHT_VRAM") {
          setOomState({
            engine: engine === "cuda-cufft" ? "cuda-cufft" : "cuda-ntt",
            message: err.message,
            maxSupportedN: err.maxSupportedN,
          });
        } else {
          setError({
            code: err.code,
            message: err.message,
            maxSupportedN: err.maxSupportedN,
          });
        }
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunBenchLocal = async (e: React.FormEvent) => {
    e.preventDefault();
    const scales = benchScales
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    if (scales.length === 0) return;

    setSubmitting(true);
    setError(null);
    try {
      const targetId: TargetID =
        engine === "cpu-flint"
          ? "fibgpu:cpu-flint"
          : engine === "cuda-ntt"
            ? "fibgpu:cuda-ntt"
            : "fibgpu:cuda-cufft";
      const accepted = await cockpitApi.startBenchmark({
        targets: [targetId],
        scales,
        warmup,
        runs,
        fibgpu: {
          threads: engine === "cpu-flint" ? Number(threads) : undefined,
          allow_slow_fp64:
            engine === "cuda-cufft" ? allowSlowFp64 : undefined,
          no_fibcpu: noFibCpu,
        },
      });
      setActiveJobId(accepted.job_id);
      announcePolite(`Benchmark fibgpu local lancé (${scales.length} palier(s), 0 CU).`);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setSubmitting(false);
    }
  };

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
    }
  };

  return (
    <div className="stack">
      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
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

      <div className="grid-60-40">
        {/* Formulaire D2 Local (0 CU) */}
        <form
          className="card card--gpu"
          onSubmit={(e) => void handleRunLocal(e)}
          aria-label="FibGPU Local 0 CU"
        >
          <div className="row" style={{ justifyContent: "space-between" }}>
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
                style={{ width: "80px" }}
              />
            </label>

            <label className="row" style={{ cursor: "pointer" }}>
              <input
                type="checkbox"
                aria-label="--allow-slow-fp64"
                disabled={engine !== "cuda-cufft"}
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

          <div className="row">
            <label className="row" style={{ cursor: "pointer" }}>
              <input
                type="checkbox"
                checked={exportBin}
                onChange={(e) => setExportBin(e.target.checked)}
              />
              <span>--export-bin</span>
            </label>

            <label className="row" style={{ cursor: "pointer" }}>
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
          {initialMaxRoe !== null && (
            <section className="card" aria-label="Précision FP64 max_roe">
              <h2 className="card-title">Jauge max_roe (cuda-cufft)</h2>
              <MaxRoeGauge value={initialMaxRoe} />
            </section>
          )}

          <form
            className="card"
            onSubmit={(e) => void handleRunBenchLocal(e)}
            aria-label="fibgpu bench local"
          >
            <h2 className="card-title">fibgpu bench --target local (0 CU)</h2>
            <label className="stack" style={{ gap: "4px" }}>
              <span>Échelles N (séparées par virgules)</span>
              <input
                type="text"
                className="input mono-num"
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
                  style={{ width: "70px" }}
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
                  style={{ width: "70px" }}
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
          <div className="row" style={{ justifyContent: "space-between" }}>
            <h2 className="card-title">
              Résultats fibgpu bench (warmup={benchResult.warmup}, runs={benchResult.runs})
            </h2>
            <div className="row">
              <button
                type="button"
                className="btn btn--sm"
                onClick={() =>
                  void downloadWithTicket(
                    `/api/v1/jobs/${encodeURIComponent(benchResult.job_id)}/report?format=txt`,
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
                  void downloadWithTicket(
                    `/api/v1/jobs/${encodeURIComponent(benchResult.job_id)}/report?format=json`,
                    `fibgpu_bench_${benchResult.job_id}.json`,
                  )
                }
              >
                Télécharger JSON
              </button>
            </div>
          </div>

          <table className="data-table">
            <thead>
              <tr>
                <th>N</th>
                <th>Cible</th>
                <th>min</th>
                <th>médiane</th>
                <th>p95</th>
                <th>max</th>
                <th>wall médiane</th>
                <th>CU</th>
              </tr>
            </thead>
            <tbody>
              {benchResult.scales.flatMap((scale) =>
                scale.entries.map((entry) => (
                  <tr key={`${scale.n}-${entry.target_id}`}>
                    <td className="mono-num">{formatUint64Grouped(scale.n)}</td>
                    <td className="mono-num">{entry.target_id}</td>
                    <td className="mono-num">
                      {formatDurationMs(entry.compute_ms?.min ?? null)}
                    </td>
                    <td className="mono-num">
                      {formatDurationMs(entry.compute_ms?.median ?? null)}
                    </td>
                    <td className="mono-num">
                      {formatDurationMs(entry.compute_ms?.p95 ?? null)}
                    </td>
                    <td className="mono-num">
                      {formatDurationMs(entry.compute_ms?.max ?? null)}
                    </td>
                    <td className="mono-num">
                      {formatDurationMs(entry.wall_ms.median)}
                    </td>
                    <td className="mono-num">{entry.cu_delta.toFixed(2)} CU</td>
                  </tr>
                )),
              )}
            </tbody>
          </table>
        </section>
      )}
    </div>
  );
}

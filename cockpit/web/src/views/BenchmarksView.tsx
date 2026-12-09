import { useMemo, useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import {
  BoxBarChart,
  type BoxBarComparePair,
  type BoxBarEntry,
} from "../components/charts/BoxBarChart";
import {
  LogLogChart,
  type LogLogSeries,
} from "../components/charts/LogLogChart";
import { useCockpitState } from "../hooks/useCockpitState";
import { formatDurationMs, formatUint64Grouped } from "../lib/format";
import type {
  BenchmarkCampaignResult,
  ErrorCode,
  TargetID,
} from "../types/api";

type HardwareFilter = "all" | "local" | "colab";

const PRESET_SCALES: Record<"standard" | "high" | "extreme", string[]> = {
  standard: ["1000000", "10000000"],
  high: ["100000000", "1000000000"],
  extreme: ["1000000000", "10000000000"],
};

export interface BenchmarksViewProps {
  initialCampaigns?: BenchmarkCampaignResult[];
}

export function BenchmarksView({ initialCampaigns = [] }: BenchmarksViewProps) {
  const { setActiveJobId, announcePolite } = useCockpitState();

  const [campaigns] = useState<BenchmarkCampaignResult[]>(initialCampaigns);
  const [selectedIdx, setSelectedIdx] = useState(0);
  const [compareIdx, setCompareIdx] = useState(
    initialCampaigns.length > 1 ? 1 : -1,
  );
  const [metric, setMetric] = useState<"compute_ms" | "wall_ms">("compute_ms");
  const [hwFilter, setHwFilter] = useState<HardwareFilter>("all");

  // Formulaire de nouvelle campagne
  const [scalesInput, setScalesInput] = useState("1000000,10000000,100000000");
  const [warmup, setWarmup] = useState(1);
  const [runs, setRuns] = useState(5);
  const [targets, setTargets] = useState<TargetID[]>([
    "fibcpu:fast",
    "poly:rust",
    "fibgpu:cpu-flint",
    "fibgpu:cuda-ntt",
  ]);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
  } | null>(null);

  const activeCampaign = campaigns[selectedIdx] ?? null;
  const compareCampaign =
    compareIdx >= 0 && compareIdx !== selectedIdx
      ? (campaigns[compareIdx] ?? null)
      : null;

  const filterEntry = (targetId: TargetID, cuDelta: number): boolean => {
    const isColab = targetId.startsWith("fibgpu:colab:") || cuDelta > 0;
    if (hwFilter === "local") return !isColab;
    if (hwFilter === "colab") return isColab;
    return true;
  };

  const logLogSeries: LogLogSeries[] = useMemo(() => {
    if (!activeCampaign) return [];
    const byTarget = new Map<TargetID, LogLogSeries>();
    for (const scale of activeCampaign.scales) {
      for (const entry of scale.entries) {
        if (!filterEntry(entry.target_id, entry.cu_delta)) continue;
        const existing = byTarget.get(entry.target_id) ?? {
          target_id: entry.target_id,
          points: [],
        };
        existing.points.push({
          n: scale.n,
          compute_ms: entry.compute_ms?.median ?? null,
          wall_ms: entry.wall_ms.median,
          compute_ms_includes_io: entry.compute_ms_includes_io,
          cu_delta: entry.cu_delta,
        });
        byTarget.set(entry.target_id, existing);
      }
    }
    return Array.from(byTarget.values());
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeCampaign, hwFilter]);

  const latestScale = activeCampaign
    ? activeCampaign.scales[activeCampaign.scales.length - 1]
    : null;

  const boxEntries: BoxBarEntry[] = useMemo(() => {
    if (!latestScale) return [];
    return latestScale.entries
      .filter((e) => filterEntry(e.target_id, e.cu_delta))
      .map((e) => ({
        target_id: e.target_id,
        stats:
          metric === "compute_ms" && e.compute_ms
            ? e.compute_ms
            : e.wall_ms,
        peak_ram_bytes: e.peak_ram_bytes,
        peak_vram_mib: e.peak_vram_mib,
        cu_delta: e.cu_delta,
      }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [latestScale, metric, hwFilter]);

  const abComparison: BoxBarComparePair[] = useMemo(() => {
    if (!activeCampaign || !compareCampaign || !latestScale) return [];
    const otherScale = compareCampaign.scales.find(
      (s) => s.n === latestScale.n,
    );
    if (!otherScale) return [];

    const pairs: BoxBarComparePair[] = [];
    for (const baseEntry of latestScale.entries) {
      const candEntry = otherScale.entries.find(
        (e) => e.target_id === baseEntry.target_id,
      );
      if (!candEntry) continue;
      const baseMs =
        metric === "compute_ms"
          ? (baseEntry.compute_ms?.median ?? baseEntry.wall_ms.median)
          : baseEntry.wall_ms.median;
      const candMs =
        metric === "compute_ms"
          ? (candEntry.compute_ms?.median ?? candEntry.wall_ms.median)
          : candEntry.wall_ms.median;
      pairs.push({
        target_id: baseEntry.target_id,
        baseline_median_ms: baseMs,
        candidate_median_ms: candMs,
      });
    }
    return pairs;
  }, [activeCampaign, compareCampaign, latestScale, metric]);

  const handleLaunchCampaign = async (e: React.FormEvent) => {
    e.preventDefault();
    const scales = scalesInput
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    if (scales.length === 0 || targets.length === 0) return;

    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.startBenchmark({
        targets,
        scales,
        warmup,
        runs,
      });
      setActiveJobId(accepted.job_id);
      announcePolite(`Campagne benchmark lancée (${scales.length} palier(s)).`);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setSubmitting(false);
    }
  };

  const toggleTarget = (id: TargetID) => {
    setTargets((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  };

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <h1 className="view-title">
            Laboratoire Benchmarks &amp; Analytique Local vs Colab
          </h1>
          <p className="view-subtitle">
            Exécution sérielle isolée (heavyRamMu + gpuLocalMu) · Courbes log-log SVG hors ligne (0 CDN)
          </p>
        </div>
        <div className="row" role="group" aria-label="Filtre matériel">
          {(
            [
              ["all", "Tous"],
              ["local", "Local (0 CU)"],
              ["colab", "Colab (Opt-in)"],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              className={`btn btn--sm${hwFilter === id ? " btn--primary" : ""}`}
              aria-pressed={hwFilter === id}
              onClick={() => setHwFilter(id)}
            >
              {label}
            </button>
          ))}
        </div>
      </div>

      {error && <ErrorActionBanner code={error.code} message={error.message} />}

      {/* Formulaire nouvelle campagne */}
      <form
        className="card"
        onSubmit={(e) => void handleLaunchCampaign(e)}
        aria-label="Configurer une campagne benchmark"
      >
        <div className="row" style={{ justifyContent: "space-between" }}>
          <h2 className="card-title">Nouvelle campagne multi-paliers</h2>
          <div className="row">
            {(["standard", "high", "extreme"] as const).map((tier) => (
              <button
                key={tier}
                type="button"
                className="btn btn--sm"
                onClick={() => setScalesInput(PRESET_SCALES[tier].join(","))}
              >
                Palier {tier}
              </button>
            ))}
          </div>
        </div>

        <div className="row">
          {(
            [
              "fibcpu:fast",
              "poly:go",
              "poly:rust",
              "fibgpu:cpu-flint",
              "fibgpu:cuda-ntt",
            ] as TargetID[]
          ).map((tid) => (
            <label key={tid} className="row" style={{ cursor: "pointer" }}>
              <input
                type="checkbox"
                checked={targets.includes(tid)}
                onChange={() => toggleTarget(tid)}
              />
              <span className="mono-num">{tid}</span>
            </label>
          ))}
        </div>

        <div className="row">
          <label className="row">
            <span>Paliers N :</span>
            <input
              type="text"
              className="input mono-num"
              style={{ minWidth: "240px" }}
              value={scalesInput}
              onChange={(e) => setScalesInput(e.target.value)}
            />
          </label>
          <label className="row">
            <span>warmup :</span>
            <input
              type="number"
              min={0}
              className="input mono-num"
              style={{ width: "68px" }}
              value={warmup}
              onChange={(e) => setWarmup(Number(e.target.value))}
            />
          </label>
          <label className="row">
            <span>runs :</span>
            <input
              type="number"
              min={1}
              className="input mono-num"
              style={{ width: "68px" }}
              value={runs}
              onChange={(e) => setRuns(Number(e.target.value))}
            />
          </label>
          <button
            type="submit"
            className="btn btn--primary btn--sm"
            disabled={submitting}
          >
            Lancer la campagne
          </button>
        </div>
      </form>

      {/* Sélecteur de campagnes & visualisations SVG */}
      {activeCampaign ? (
        <div className="stack">
          <section className="card">
            <div className="row" style={{ justifyContent: "space-between" }}>
              <div className="row mono-num" style={{ fontSize: "0.82rem" }}>
                <span>
                  Campagne : <strong>{activeCampaign.job_id}</strong> (commit{" "}
                  {activeCampaign.git_commit.slice(0, 8)}
                  {activeCampaign.git_dirty ? " dirty" : ""})
                </span>
              </div>
              {campaigns.length > 1 && (
                <div className="row">
                  <select
                    className="select mono-num"
                    aria-label="Campagne principale"
                    value={selectedIdx}
                    onChange={(e) => setSelectedIdx(Number(e.target.value))}
                  >
                    {campaigns.map((c, idx) => (
                      <option key={c.job_id} value={idx}>
                        A: {c.job_id}
                      </option>
                    ))}
                  </select>
                  <select
                    className="select mono-num"
                    aria-label="Campagne de comparaison"
                    value={compareIdx}
                    onChange={(e) => setCompareIdx(Number(e.target.value))}
                  >
                    <option value={-1}>Sans comparaison B</option>
                    {campaigns.map((c, idx) => (
                      <option key={`cmp-${c.job_id}`} value={idx}>
                        B: {c.job_id}
                      </option>
                    ))}
                  </select>
                </div>
              )}
            </div>

            <LogLogChart
              series={logLogSeries}
              metric={metric}
              onMetricChange={setMetric}
            />
          </section>

          {latestScale && (
            <section className="card">
              <BoxBarChart
                title={`Distribution & Coût à N = ${formatUint64Grouped(latestScale.n)}`}
                entries={boxEntries}
                comparison={abComparison}
              />
            </section>
          )}

          {/* Tableau analytique coût / temps Local vs Colab (Task 32) */}
          <section className="card" aria-label="Analytique Local vs Colab">
            <h2 className="card-title">
              <span>Analytique coût / temps — Local (0 CU) vs Colab</span>
              <StatusBadge variant="gpu" label="Multi-matériel" />
            </h2>
            <table className="data-table">
              <thead>
                <tr>
                  <th>Palier N</th>
                  <th>Cible / Matériel</th>
                  <th>compute_ms médiane</th>
                  <th>wall_ms médiane</th>
                  <th>CU consommés</th>
                  <th>Coût / s</th>
                </tr>
              </thead>
              <tbody>
                {activeCampaign.scales.flatMap((sc) =>
                  sc.entries
                    .filter((e) => filterEntry(e.target_id, e.cu_delta))
                    .map((entry) => {
                      const computeMed = entry.compute_ms?.median ?? null;
                      const wallSec = entry.wall_ms.median / 1000;
                      const cuPerSec =
                        wallSec > 0 && entry.cu_delta > 0
                          ? (entry.cu_delta / wallSec).toFixed(4)
                          : "0.0000";
                      return (
                        <tr key={`cost-${sc.n}-${entry.target_id}`}>
                          <td className="mono-num">
                            {formatUint64Grouped(sc.n)}
                          </td>
                          <td className="mono-num">
                            {entry.target_id}
                            {entry.cu_delta === 0 ? " (Local)" : " (Colab)"}
                          </td>
                          <td className="mono-num">
                            {formatDurationMs(computeMed)}
                          </td>
                          <td className="mono-num">
                            {formatDurationMs(entry.wall_ms.median)}
                          </td>
                          <td className="mono-num">
                            {entry.cu_delta.toFixed(2)} CU
                          </td>
                          <td className="mono-num">{cuPerSec} CU/s</td>
                        </tr>
                      );
                    }),
                )}
              </tbody>
            </table>
          </section>
        </div>
      ) : (
        <section className="card">
          <p style={{ color: "var(--text-secondary)", margin: 0 }}>
            Aucune campagne enregistrée. Lancez une campagne ci-dessus pour générer les courbes log-log SVG.
          </p>
        </section>
      )}
    </div>
  );
}

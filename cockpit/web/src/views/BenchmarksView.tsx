import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ColabConfirmModal } from "../components/ColabConfirmModal";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { LogViewer } from "../components/LogViewer";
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
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useJobStream } from "../hooks/useJobStream";
import { useNavUi } from "../hooks/useNavUi";
import {
  TARGET_SHORT_LABELS,
  copyTextToClipboard,
  downloadSvgElement,
  formatCampaignLabels,
  formatCampaignLatexTable,
  formatCampaignMarkdownTable,
  isColabOrHybridTarget,
} from "../lib/academicExport";
import { toViewError, type ViewErrorState } from "../lib/errors";
import {
  formatBytesIEC,
  formatDurationMs,
  formatUint64Grouped,
} from "../lib/format";
import "../styles/academic.css";
import type {
  BenchmarkCampaignResult,
  BenchmarkRequest,
  ColabAccelerator,
  TargetID,
} from "../types/api";
import type { BenchIterationEventPayload } from "../types/sse";

type HardwareFilter = "all" | "local" | "colab";

const PRESET_SCALES: Record<
  "choc" | "standard" | "high" | "extreme" | "ultra",
  { label: string; scales: string[]; targets?: TargetID[] }
> = {
  choc: {
    label: "Choc des complexités (100K, 1M, 10M)",
    scales: ["100000", "1000000", "10000000"],
    targets: [
      "fibcpu:fast",
      "fibcpu:matrix",
      "poly:rust",
      "poly:ts",
      "poly:py",
    ],
  },
  standard: {
    label: "Standard (1M, 10M)",
    scales: ["1000000", "10000000"],
    targets: [
      "fibcpu:fast",
      "poly:rust",
      "fibgpu:cpu-flint",
      "fibgpu:cuda-ntt",
      "fibcpugpu:cpu",
      "fibcpugpu:cuda",
    ],
  },
  high: {
    label: "Haute échelle (100M, 1B)",
    scales: ["100000000", "1000000000"],
    targets: [
      "fibcpu:fast",
      "poly:rust",
      "fibgpu:cpu-flint",
      "fibgpu:cuda-ntt",
      "fibcpugpu:cpu",
      "fibcpugpu:cuda",
    ],
  },
  extreme: {
    label: "Extrême (1B, 10B)",
    scales: ["1000000000", "10000000000"],
    targets: [
      "fibcpu:fast",
      "poly:rust",
      "fibgpu:cpu-flint",
      "fibgpu:cuda-ntt",
      "fibcpugpu:cpu",
      "fibcpugpu:cuda",
    ],
  },
  ultra: {
    label: "Ultra (50B, 100B)",
    scales: ["50000000000", "100000000000"],
    targets: ["fibcpugpu:cuda", "fibcpu:fast"],
  },
};

const LOCAL_BENCH_TARGETS: readonly TargetID[] = [
  "fibcpu:fast",
  "fibcpu:matrix",
  "fibcpu:fft",
  "poly:go",
  "poly:rust",
  "poly:ts",
  "poly:py",
  "fibgpu:cpu-flint",
  "fibgpu:cuda-ntt",
  "fibgpu:cuda-cufft",
  "fibcpugpu:cpu",
  "fibcpugpu:cuda",
];

const POLY_PY_BENCH_WARN_THRESHOLD = 10_000_000n;

const COLAB_BENCH_TARGETS: readonly TargetID[] = [
  "fibgpu:colab:cpu-flint",
  "fibgpu:colab:cuda-ntt",
  "fibgpu:colab:cuda-cufft",
  "fibcpugpu:colab:cpu",
  "fibcpugpu:colab:cuda",
];

const COLAB_ACCELERATORS: readonly ColabAccelerator[] = [
  "cpu",
  "T4",
  "L4",
  "A100",
  "G4",
  "H100",
];

const ACCEL_CU_PER_HOUR: Record<ColabAccelerator, number> = {
  cpu: 0.07,
  T4: 1.96,
  L4: 4.82,
  A100: 11.77,
  G4: 5.5,
  H100: 21.0,
};

const TERMINAL_JOB_STATES = new Set([
  "succeeded",
  "failed",
  "verify_failed",
  "timed_out",
  "canceled",
]);

function matchesHardwareFilter(
  targetId: TargetID,
  cuDelta: number,
  hwFilter: HardwareFilter,
): boolean {
  const isColab = isColabOrHybridTarget(targetId) || cuDelta > 0;
  if (hwFilter === "local") return !isColab;
  if (hwFilter === "colab") return isColab;
  return true;
}

interface CostAnalyticRow {
  key: string;
  n: string;
  target_id: TargetID;
  compute_ms: number | null;
  wall_ms: number;
  cu_delta: number;
  cu_per_sec: string;
}

export interface BenchmarksViewProps {
  initialCampaigns?: BenchmarkCampaignResult[];
  connectFn?: typeof connectSseStream;
}

export function BenchmarksView({
  initialCampaigns,
  connectFn,
}: BenchmarksViewProps) {
  const { logPaused, setLogPaused, announcePolite, announceAssertive } =
    useNavUi();
  const { colabEnabled } = useEnv();
  const { jobs, activeJobId, setActiveJobId, refreshJobs } = useJobs();

  const [campaigns, setCampaigns] = useState<BenchmarkCampaignResult[]>(
    initialCampaigns ?? [],
  );
  const [loadingCampaigns, setLoadingCampaigns] = useState(
    initialCampaigns === undefined,
  );
  const [selectedIdx, setSelectedIdx] = useState(0);
  const [compareIdx, setCompareIdx] = useState(
    (initialCampaigns?.length ?? 0) > 1 ? 1 : -1,
  );
  const [metric, setMetric] = useState<"compute_ms" | "wall_ms">("compute_ms");
  const [hwFilter, setHwFilter] = useState<HardwareFilter>("all");
  const [selectedBoxScaleN, setSelectedBoxScaleN] = useState<string | null>(
    null,
  );
  const [exportFeedback, setExportFeedback] = useState<{
    text: string;
    state: "ok" | "error";
  } | null>(null);

  const logLogSvgRef = useRef<SVGSVGElement | null>(null);
  const boxBarSvgRef = useRef<SVGSVGElement | null>(null);
  const feedbackTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Formulaire de nouvelle campagne
  const [scalesInput, setScalesInput] = useState("1000000,10000000,100000000");
  const [warmup, setWarmup] = useState(1);
  const [runs, setRuns] = useState(5);
  const [overrideWarnings, setOverrideWarnings] = useState(false);
  const [targets, setTargets] = useState<TargetID[]>([
    "fibcpu:fast",
    "poly:rust",
    "fibgpu:cpu-flint",
    "fibgpu:cuda-ntt",
  ]);
  const [fibcpugpuThreads, setFibcpugpuThreads] = useState("");
  const [fibcpugpuSpill, setFibcpugpuSpill] = useState<"auto" | "off" | "on">(
    "auto",
  );

  // Options Colab (visibles et soumises uniquement si colabEnabled === true et cible Colab cochée)
  const [colabAccelerator, setColabAccelerator] =
    useState<ColabAccelerator>("T4");
  const [colabHighMem, setColabHighMem] = useState(false);
  const [colabRemoteBuild, setColabRemoteBuild] = useState(false);
  const [colabAllowSlowFp64, setColabAllowSlowFp64] = useState(false);
  const [colabKeep, setColabKeep] = useState(false);
  const [colabSession, setColabSession] = useState("");
  const [confirmModalOpen, setConfirmModalOpen] = useState(false);
  const [budgetOverrideConfirmed, setBudgetOverrideConfirmed] = useState(false);
  const [overBudget, setOverBudget] = useState(false);

  const [activeBenchJobId, setActiveBenchJobId] = useState<string | null>(
    () => {
      if (!activeJobId) return null;
      const match = jobs.find(
        (j) =>
          j.id === activeJobId &&
          j.kind === "bench" &&
          j.extra_kind !== "fibpoly_bench",
      );
      return match ? match.id : null;
    },
  );
  const [logsExpanded, setLogsExpanded] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ViewErrorState | null>(null);

  const jobStream = useJobStream(activeBenchJobId, {
    paused: logPaused,
    connectFn,
  });

  const completedJobRef = useRef<string | null>(null);

  useEffect(() => {
    return () => {
      if (feedbackTimerRef.current !== null) {
        clearTimeout(feedbackTimerRef.current);
      }
    };
  }, []);

  const showExportFeedback = useCallback(
    (text: string, state: "ok" | "error") => {
      if (feedbackTimerRef.current !== null) {
        clearTimeout(feedbackTimerRef.current);
      }
      setExportFeedback({ text, state });
      announcePolite(text);
      feedbackTimerRef.current = setTimeout(() => {
        setExportFeedback(null);
        feedbackTimerRef.current = null;
      }, 2500);
    },
    [announcePolite],
  );

  const loadCampaigns = useCallback(
    async (signal?: AbortSignal) => {
      setLoadingCampaigns(true);
      try {
        const res = await cockpitApi.getBenchmarks(50, { signal });
        if (signal?.aborted) {
          return;
        }
        const loaded = res.campaigns ?? [];
        setCampaigns(loaded);
        setSelectedIdx((prev) => (prev < loaded.length ? prev : 0));
        setCompareIdx((prev) =>
          prev >= 0 && prev < loaded.length
            ? prev
            : loaded.length > 1
              ? 1
              : -1,
        );
      } catch (err) {
        if (signal?.aborted) {
          return;
        }
        setError(
          toViewError(
            err,
            "ERR_RUNTIME_IO",
            "Impossible de charger les campagnes benchmark",
          ),
        );
      } finally {
        if (!signal?.aborted) {
          setLoadingCampaigns(false);
        }
      }
    },
    [],
  );

  // Chargement au montage via GET /api/v1/benchmarks (sauf si initialCampaigns fourni par un test)
  useEffect(() => {
    if (initialCampaigns !== undefined) {
      return;
    }
    const controller = new AbortController();
    void loadCampaigns(controller.signal);
    return () => {
      controller.abort();
    };
  }, [initialCampaigns, loadCampaigns]);

  // Nettoyer toute cible Colab sélectionnée si Colab repasse à OFF (SEC-CU-01)
  useEffect(() => {
    if (!colabEnabled) {
      setTargets((prev) => prev.filter((t) => !isColabOrHybridTarget(t)));
      setConfirmModalOpen(false);
    }
  }, [colabEnabled]);

  // Recharger les campagnes à la fin d'un job benchmark live
  useEffect(() => {
    const job = jobStream.job;
    if (!job || !TERMINAL_JOB_STATES.has(job.state)) {
      return;
    }
    if (completedJobRef.current === job.id) {
      return;
    }
    completedJobRef.current = job.id;
    void loadCampaigns();
    void refreshJobs().catch(() => undefined);
    announcePolite(`Campagne benchmark ${job.id.slice(0, 10)} terminée (${job.state}).`);
  }, [announcePolite, jobStream.job, loadCampaigns, refreshJobs]);

  const hasColabTargets = useMemo(
    () => colabEnabled && targets.some((t) => isColabOrHybridTarget(t)),
    [colabEnabled, targets],
  );
  const hasFibGpuColabTargets = useMemo(
    () => colabEnabled && targets.some((t) => t.startsWith("fibgpu:colab:")),
    [colabEnabled, targets],
  );
  const hasFibCpuGpuColabTargets = useMemo(
    () =>
      colabEnabled && targets.some((t) => t.startsWith("fibcpugpu:colab:")),
    [colabEnabled, targets],
  );
  const hasFibCpuGpuTarget = useMemo(
    () => targets.some((t) => t.startsWith("fibcpugpu:")),
    [targets],
  );
  const hasColabFlint = targets.includes("fibgpu:colab:cpu-flint");
  const hasColabCuFft = targets.includes("fibgpu:colab:cuda-cufft");
  const hasColabFibCpuGpuCpu = targets.includes("fibcpugpu:colab:cpu");
  const highMemDisabled =
    colabAccelerator === "L4" ||
    (colabAccelerator === "cpu" && !hasFibCpuGpuColabTargets);

  const activeCampaign = campaigns[selectedIdx] ?? null;
  const compareCampaign =
    compareIdx >= 0 && compareIdx !== selectedIdx
      ? (campaigns[compareIdx] ?? null)
      : null;

  const campaignLabels = useMemo(
    () => formatCampaignLabels(campaigns),
    [campaigns],
  );

  const logLogSeries: LogLogSeries[] = useMemo(() => {
    if (!activeCampaign) return [];
    const byTarget = new Map<TargetID, LogLogSeries>();
    for (const scale of activeCampaign.scales) {
      for (const entry of scale.entries) {
        if (!matchesHardwareFilter(entry.target_id, entry.cu_delta, hwFilter)) {
          continue;
        }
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
  }, [activeCampaign, hwFilter]);

  const availableScales = useMemo(
    () => (activeCampaign ? activeCampaign.scales.map((s) => s.n) : []),
    [activeCampaign],
  );

  const selectedBoxScale = useMemo(() => {
    if (!activeCampaign || activeCampaign.scales.length === 0) return null;
    if (selectedBoxScaleN) {
      const match = activeCampaign.scales.find((s) => s.n === selectedBoxScaleN);
      if (match) return match;
    }
    return activeCampaign.scales[activeCampaign.scales.length - 1] ?? null;
  }, [activeCampaign, selectedBoxScaleN]);

  const boxEntries: BoxBarEntry[] = useMemo(() => {
    if (!selectedBoxScale) return [];
    return selectedBoxScale.entries
      .filter((e) => matchesHardwareFilter(e.target_id, e.cu_delta, hwFilter))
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
  }, [selectedBoxScale, metric, hwFilter]);

  const abComparison: BoxBarComparePair[] = useMemo(() => {
    if (!activeCampaign || !compareCampaign || !selectedBoxScale) return [];
    const otherScale = compareCampaign.scales.find(
      (s) => s.n === selectedBoxScale.n,
    );
    if (!otherScale) return [];

    const pairs: BoxBarComparePair[] = [];
    for (const baseEntry of selectedBoxScale.entries) {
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
  }, [activeCampaign, compareCampaign, selectedBoxScale, metric]);

  const costRows = useMemo<CostAnalyticRow[]>(() => {
    if (!activeCampaign) return [];
    return activeCampaign.scales.flatMap((sc) =>
      sc.entries
        .filter((e) => matchesHardwareFilter(e.target_id, e.cu_delta, hwFilter))
        .map((entry) => {
          const wallSec = entry.wall_ms.median / 1000;
          const cuPerSec =
            wallSec > 0 && entry.cu_delta > 0
              ? (entry.cu_delta / wallSec).toFixed(4)
              : "0.0000";
          return {
            key: `cost-${sc.n}-${entry.target_id}`,
            n: sc.n,
            target_id: entry.target_id,
            compute_ms: entry.compute_ms?.median ?? null,
            wall_ms: entry.wall_ms.median,
            cu_delta: entry.cu_delta,
            cu_per_sec: cuPerSec,
          };
        }),
    );
  }, [activeCampaign, hwFilter]);

  const costColumns = useMemo<readonly DataTableColumn<CostAnalyticRow>[]>(
    () => [
      {
        key: "n",
        header: "Palier N",
        isRowHeader: true,
        cellClassName: "mono-num",
        render: (row) => formatUint64Grouped(row.n),
      },
      {
        key: "target",
        header: "Cible / Matériel",
        cellClassName: "mono-num",
        render: (row) =>
          `${row.target_id}${row.cu_delta === 0 && !isColabOrHybridTarget(row.target_id) ? " (Local)" : " (Colab)"}`,
      },
      {
        key: "compute",
        header: "compute_ms médiane",
        cellClassName: "mono-num",
        render: (row) => formatDurationMs(row.compute_ms),
      },
      {
        key: "wall",
        header: "wall_ms médiane",
        cellClassName: "mono-num",
        render: (row) => formatDurationMs(row.wall_ms),
      },
      {
        key: "cu",
        header: "CU consommés",
        cellClassName: "mono-num",
        render: (row) => `${row.cu_delta.toFixed(2)} CU`,
      },
      {
        key: "rate",
        header: "Coût / s",
        cellClassName: "mono-num",
        render: (row) => `${row.cu_per_sec} CU/s`,
      },
    ],
    [],
  );

  const iterationColumns = useMemo<
    readonly DataTableColumn<BenchIterationEventPayload>[]
  >(
    () => [
      {
        key: "target",
        header: "Cible",
        isRowHeader: true,
        cellClassName: "mono-num",
        render: (it) => it.target_id,
      },
      {
        key: "n",
        header: "N",
        cellClassName: "mono-num",
        render: (it) => formatUint64Grouped(it.n),
      },
      {
        key: "iter",
        header: "Itération",
        cellClassName: "mono-num",
        render: (it) =>
          it.phase === "warmup"
            ? `warmup ${it.iteration}/${it.total}`
            : `run ${it.iteration}/${it.total}`,
      },
      {
        key: "compute",
        header: "compute_ms",
        cellClassName: "mono-num",
        render: (it) => formatDurationMs(it.compute_ms),
      },
      {
        key: "wall",
        header: "wall_ms",
        cellClassName: "mono-num",
        render: (it) => formatDurationMs(it.wall_ms),
      },
    ],
    [],
  );

  const parseScales = (): string[] =>
    scalesInput
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);

  const buildBenchmarkRequest = (
    confirmedCuOptIn: boolean,
  ): BenchmarkRequest => {
    const scales = parseScales();
    const req: BenchmarkRequest = {
      targets,
      scales,
      warmup,
      runs,
      ...(overrideWarnings ? { override_warnings: true } : {}),
    };

    if (hasFibGpuColabTargets) {
      req.fibgpu = {
        ...(hasColabCuFft && colabAllowSlowFp64
          ? { allow_slow_fp64: true }
          : {}),
        colab: {
          accelerator: colabAccelerator,
          ...(colabHighMem && !highMemDisabled && colabAccelerator !== "cpu"
            ? { high_mem: true }
            : {}),
          ...(colabRemoteBuild && !hasColabFlint ? { remote_build: true } : {}),
          ...(colabKeep ? { keep: true } : {}),
          ...(colabSession.trim() ? { session: colabSession.trim() } : {}),
          confirmed_cu_optin: confirmedCuOptIn,
          ...(budgetOverrideConfirmed
            ? { budget_override_confirmed: true }
            : {}),
        },
      };
    }

    const parsedCpuGpuThreads = Number(fibcpugpuThreads.trim());
    const hasCustomCpuGpuThreads =
      fibcpugpuThreads.trim() !== "" &&
      Number.isInteger(parsedCpuGpuThreads) &&
      parsedCpuGpuThreads > 0;
    const hasCustomCpuGpuSpill = fibcpugpuSpill !== "auto";

    if (
      hasFibCpuGpuTarget &&
      (hasCustomCpuGpuThreads ||
        hasCustomCpuGpuSpill ||
        hasFibCpuGpuColabTargets)
    ) {
      req.fibcpugpu = {
        ...(hasCustomCpuGpuThreads ? { threads: parsedCpuGpuThreads } : {}),
        ...(hasCustomCpuGpuSpill ? { spill: fibcpugpuSpill } : {}),
        ...(hasFibCpuGpuColabTargets
          ? {
              colab: {
                target: "colab",
                accelerator: colabAccelerator,
                ...(colabHighMem && !highMemDisabled ? { high_mem: true } : {}),
                ...(colabSession.trim()
                  ? { session: colabSession.trim() }
                  : {}),
                ...(colabKeep ? { keep: true } : {}),
                ...(colabRemoteBuild && !hasColabFibCpuGpuCpu
                  ? { remote_build: true }
                  : {}),
                confirmed_cu_optin: confirmedCuOptIn,
                ...(budgetOverrideConfirmed
                  ? { budget_override_confirmed: true }
                  : {}),
              },
            }
          : {}),
      };
    }

    return req;
  };

  const executeBenchmarkSubmission = async (confirmedCuOptIn: boolean) => {
    const scales = parseScales();
    if (scales.length === 0 || targets.length === 0) return;

    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.startBenchmark(
        buildBenchmarkRequest(confirmedCuOptIn),
      );
      completedJobRef.current = null;
      setConfirmModalOpen(false);
      setOverBudget(false);
      setActiveBenchJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      void refreshJobs().catch(() => undefined);
      announcePolite(`Campagne benchmark lancée (${scales.length} palier(s)).`);
    } catch (err) {
      const viewErr = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Échec de lancement de la campagne benchmark",
      );
      if (viewErr.code === "ERR_COLAB_BUDGET") {
        setOverBudget(true);
      } else {
        setConfirmModalOpen(false);
      }
      setError(viewErr);
      announceAssertive(viewErr.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleLaunchCampaign = (e: React.FormEvent) => {
    e.preventDefault();
    const scales = parseScales();
    if (scales.length === 0 || targets.length === 0) return;

    if (hasColabTargets) {
      // Barrière SEC-CU-01 : 0 CU tant que non confirmé dans ColabConfirmModal
      setConfirmModalOpen(true);
      return;
    }

    void executeBenchmarkSubmission(false);
  };

  const handleErrorAction = (action: ErrorActionId) => {
    if (action === "confirm_override_warnings") {
      setOverrideWarnings(true);
      setError(null);
    } else if (action === "confirm_budget_override") {
      setOverBudget(true);
      setBudgetOverrideConfirmed(true);
      setConfirmModalOpen(true);
      setError(null);
    }
  };

  const handleCancelBenchJob = async () => {
    if (!activeBenchJobId) return;
    try {
      await cockpitApi.cancelJob(activeBenchJobId);
      announcePolite(`Annulation demandée pour ${activeBenchJobId.slice(0, 10)}.`);
    } catch {
      // ignore
    }
  };

  const toggleTarget = (id: TargetID) => {
    setTargets((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  };

  const parsedScales = parseScales();
  const parsedScalesCount = Math.max(1, parsedScales.length);
  const hasPolyPyBeyond10M = useMemo(() => {
    if (!targets.includes("poly:py")) return false;
    return parsedScales.some((sc) => {
      if (!/^[0-9]+$/.test(sc)) return false;
      return BigInt(sc) > POLY_PY_BENCH_WARN_THRESHOLD;
    });
  }, [targets, parsedScales]);

  const handleDownloadLogLogSvg = () => {
    if (!logLogSvgRef.current || !activeCampaign) return;
    const ok = downloadSvgElement(
      logLogSvgRef.current,
      `fibonacci-loglog-${activeCampaign.job_id.slice(0, 8)}.svg`,
    );
    showExportFeedback(
      ok ? "Figure .svg téléchargée" : "Échec de l'export .svg",
      ok ? "ok" : "error",
    );
  };

  const handleDownloadBoxBarSvg = () => {
    if (!boxBarSvgRef.current || !selectedBoxScale) return;
    const ok = downloadSvgElement(
      boxBarSvgRef.current,
      `fibonacci-distribution-${selectedBoxScale.n}.svg`,
    );
    showExportFeedback(
      ok ? "Figure .svg téléchargée" : "Échec de l'export .svg",
      ok ? "ok" : "error",
    );
  };

  const handleCopyMarkdownTable = async () => {
    if (!activeCampaign) return;
    const md = formatCampaignMarkdownTable(activeCampaign, {
      metric,
      hwFilter,
    });
    const ok = await copyTextToClipboard(md);
    showExportFeedback(
      ok ? "Copié (Markdown)" : "Échec de copie Markdown",
      ok ? "ok" : "error",
    );
  };

  const handleCopyLatexTable = async () => {
    if (!activeCampaign) return;
    const latex = formatCampaignLatexTable(activeCampaign, {
      metric,
      hwFilter,
    });
    const ok = await copyTextToClipboard(latex);
    showExportFeedback(
      ok ? "Copié (LaTeX)" : "Échec de copie LaTeX",
      ok ? "ok" : "error",
    );
  };
  const estColabHours = Math.max(
    0.02,
    (parsedScalesCount * Math.max(1, warmup + runs) * 15) / 3600,
  );
  const estColabCu = (ACCEL_CU_PER_HOUR[colabAccelerator] * estColabHours).toFixed(
    2,
  );

  const activeBenchState = jobStream.job?.state ?? "queued";
  const isBenchActive =
    activeBenchJobId !== null && !TERMINAL_JOB_STATES.has(activeBenchState);
  const progressEntries = Object.values(jobStream.targetProgress).filter(
    (entry): entry is NonNullable<typeof entry> => entry !== undefined,
  );

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <span className="bp-section-tag">BENCHMARKS &amp; ANALYTIQUE</span>
          <h1 className="view-title">
            Laboratoire Benchmarks &amp; Analytique Local vs Colab
          </h1>
          <p className="view-subtitle">
            Exécution sérielle isolée (mémoire et GPU exclusifs) · Courbes
            log-log SVG hors ligne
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

      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
          onAction={handleErrorAction}
        />
      )}

      {/* Formulaire nouvelle campagne */}
      <form
        className="card"
        onSubmit={handleLaunchCampaign}
        aria-label="Configurer une campagne benchmark"
      >
        <div className="row justify-between">
          <h2 className="card-title">Nouvelle campagne multi-paliers</h2>
          <div className="row">
            {(["choc", "standard", "high", "extreme", "ultra"] as const).map(
              (tier) => (
              <button
                key={tier}
                type="button"
                className="btn btn--sm"
                onClick={() => {
                  const preset = PRESET_SCALES[tier];
                  setScalesInput(preset.scales.join(","));
                  if (preset.targets) {
                    setTargets(preset.targets);
                  }
                }}
              >
                {PRESET_SCALES[tier].label}
              </button>
            ))}
          </div>
        </div>

        <fieldset className="form-fieldset">
          <legend className="form-legend">Cibles locales (0 CU)</legend>
          <div className="row">
            {LOCAL_BENCH_TARGETS.map((tid) => (
              <label key={tid} className="check-pill">
                <input
                  type="checkbox"
                  checked={targets.includes(tid)}
                  aria-label={tid}
                  onChange={() => toggleTarget(tid)}
                />
                <span className="mono-num">{tid}</span>
                {TARGET_SHORT_LABELS[tid] && (
                  <span className="target-sublabel">
                    {TARGET_SHORT_LABELS[tid]}
                  </span>
                )}
              </label>
            ))}
          </div>
        </fieldset>

        {hasFibCpuGpuTarget && (
          <fieldset className="form-fieldset">
            <legend className="form-legend">Options FibCPUGPU</legend>
            <div className="row">
              <div className="form-field">
                <label
                  htmlFor="bench-fibcpugpu-threads"
                  className="form-label"
                >
                  FibCPUGPU threads
                </label>
                <input
                  id="bench-fibcpugpu-threads"
                  type="number"
                  min={1}
                  size={6}
                  placeholder="Auto"
                  className="input mono-num"
                  value={fibcpugpuThreads}
                  onChange={(e) => setFibcpugpuThreads(e.target.value)}
                />
              </div>
              <div className="form-field">
                <label
                  htmlFor="bench-fibcpugpu-spill"
                  className="form-label"
                >
                  FibCPUGPU spill
                </label>
                <select
                  id="bench-fibcpugpu-spill"
                  className="select"
                  value={fibcpugpuSpill}
                  onChange={(e) =>
                    setFibcpugpuSpill(e.target.value as "auto" | "off" | "on")
                  }
                >
                  <option value="auto">auto</option>
                  <option value="off">off</option>
                  <option value="on">on (O_DIRECT)</option>
                </select>
              </div>
            </div>
          </fieldset>
        )}

        {colabEnabled && (
          <fieldset className="form-fieldset card--colab">
            <legend className="form-legend text-colab">
              Cibles Google Colab (Opt-in · confirmation CU requise)
            </legend>
            <div className="row">
              {COLAB_BENCH_TARGETS.map((tid) => (
                <label key={tid} className="check-pill check-pill--colab">
                  <input
                    type="checkbox"
                    checked={targets.includes(tid)}
                    aria-label={tid}
                    onChange={() => toggleTarget(tid)}
                  />
                  <span className="mono-num">{tid}</span>
                  {TARGET_SHORT_LABELS[tid] && (
                    <span className="target-sublabel">
                      {TARGET_SHORT_LABELS[tid]}
                    </span>
                  )}
                </label>
              ))}
            </div>

            {hasColabTargets && (
              <div className="stack gap-2 mt-2">
                <div className="row">
                  <div className="form-field">
                    <label
                      htmlFor="bench-colab-accel"
                      className="form-label text-colab"
                    >
                      Accélérateur Colab
                    </label>
                    <select
                      id="bench-colab-accel"
                      className="select mono-num"
                      value={colabAccelerator}
                      onChange={(e) =>
                        setColabAccelerator(e.target.value as ColabAccelerator)
                      }
                    >
                      {COLAB_ACCELERATORS.map((acc) => (
                        <option key={acc} value={acc}>
                          {acc} ({ACCEL_CU_PER_HOUR[acc].toFixed(2)} CU/h)
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="form-field">
                    <label
                      htmlFor="bench-colab-session"
                      className="form-label"
                    >
                      Session Colab (optionnel)
                    </label>
                    <input
                      id="bench-colab-session"
                      type="text"
                      size={20}
                      autoCorrect="off"
                      autoCapitalize="none"
                      spellCheck={false}
                      placeholder="ex. bench-l4"
                      className="input mono-num"
                      value={colabSession}
                      onChange={(e) => setColabSession(e.target.value)}
                    />
                  </div>
                </div>

                <div className="row">
                  <label className="check-pill check-pill--colab">
                    <input
                      type="checkbox"
                      checked={colabHighMem}
                      disabled={highMemDisabled}
                      onChange={(e) => setColabHighMem(e.target.checked)}
                    />
                    <span>--high-mem</span>
                  </label>
                  <label className="check-pill check-pill--colab">
                    <input
                      type="checkbox"
                      checked={colabRemoteBuild}
                      disabled={hasColabFlint || hasColabFibCpuGpuCpu}
                      onChange={(e) => setColabRemoteBuild(e.target.checked)}
                    />
                    <span>--remote-build</span>
                  </label>
                  <label className="check-pill check-pill--colab">
                    <input
                      type="checkbox"
                      checked={colabAllowSlowFp64}
                      disabled={!hasColabCuFft}
                      onChange={(e) => setColabAllowSlowFp64(e.target.checked)}
                    />
                    <span>--allow-slow-fp64</span>
                  </label>
                  <label className="check-pill check-pill--colab">
                    <input
                      type="checkbox"
                      checked={colabKeep}
                      onChange={(e) => setColabKeep(e.target.checked)}
                    />
                    <span>--keep</span>
                  </label>
                </div>
              </div>
            )}
          </fieldset>
        )}

        <div className="row">
          <div className="form-field">
            <label htmlFor="bench-scales-input" className="form-label">
              Paliers N
            </label>
            <input
              id="bench-scales-input"
              type="text"
              size={30}
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              className="input mono-num"
              value={scalesInput}
              onChange={(e) => setScalesInput(e.target.value)}
            />
          </div>
          <div className="form-field">
            <label htmlFor="bench-warmup-input" className="form-label">
              Chauffe (warmup)
            </label>
            <input
              id="bench-warmup-input"
              type="number"
              min={0}
              size={6}
              className="input mono-num"
              value={warmup}
              onChange={(e) => setWarmup(Number(e.target.value))}
            />
          </div>
          <div className="form-field">
            <label htmlFor="bench-runs-input" className="form-label">
              Mesures (runs)
            </label>
            <input
              id="bench-runs-input"
              type="number"
              min={1}
              size={6}
              className="input mono-num"
              value={runs}
              onChange={(e) => setRuns(Number(e.target.value))}
            />
          </div>

          <label className="check-pill">
            <input
              type="checkbox"
              checked={overrideWarnings}
              onChange={(e) => setOverrideWarnings(e.target.checked)}
            />
            <span>Autoriser les paliers longs (&gt; 10M, cibles lentes)</span>
          </label>

          <button
            type="submit"
            className={`btn btn--sm${hasColabTargets ? " btn--colab" : " btn--primary"}`}
            disabled={submitting || targets.length === 0}
          >
            Lancer la campagne
          </button>
        </div>

        {hasPolyPyBeyond10M && !overrideWarnings && (
          <p className="form-hint" role="status">
            Garde-fou actif : <code>poly:py</code> (Karatsuba monothread) au-delà
            de 10M exige de cocher « Autoriser les paliers longs ».
          </p>
        )}
      </form>

      {/* Suivi en direct de la campagne active & itérations bench.iteration */}
      {activeBenchJobId && (
        <section
          className="card bp-frame active-job-bar"
          aria-label={`Campagne benchmark active ${activeBenchJobId.slice(0, 12)}`}
        >
          <div className="row justify-between">
            <div className="row">
              <strong className="text-sm">Suivi campagne benchmark</strong>
              <span className="mono-num text-xs text-secondary">
                {activeBenchJobId.slice(0, 12)}
              </span>
              <StatusBadge variant={activeBenchState} />
              {jobStream.queuePosition > 0 && (
                <span className="mono-num text-xs text-muted">
                  File #{jobStream.queuePosition}
                </span>
              )}
              {jobStream.locksHeld.length > 0 && (
                <span className="mono-num text-xs text-cpu">
                  Verrous : {jobStream.locksHeld.join(", ")}
                </span>
              )}
            </div>

            <div className="row">
              <button
                type="button"
                className="btn btn--ghost btn--sm mono-num"
                aria-expanded={logsExpanded}
                onClick={() => setLogsExpanded((prev) => !prev)}
              >
                Journaux ({jobStream.logs.length})
              </button>
              {isBenchActive && (
                <button
                  type="button"
                  className="btn btn--danger btn--sm"
                  aria-label={`Annuler la campagne ${activeBenchJobId.slice(0, 12)}`}
                  onClick={() => void handleCancelBenchJob()}
                >
                  Annuler
                </button>
              )}
            </div>
          </div>

          {progressEntries.length > 0 && (
            <div className="active-job-progress-list">
              {progressEntries.map((prog) => (
                <div
                  key={prog.target_id}
                  className="active-job-progress-chip mono-num"
                >
                  <span className="font-semibold">{prog.target_id}</span>
                  {prog.phase && <span className="text-muted">{prog.phase}</span>}
                  {prog.bytes_streamed !== undefined && (
                    <span>{formatBytesIEC(prog.bytes_streamed)}</span>
                  )}
                  {prog.elapsed_ms !== undefined && (
                    <span className="text-secondary">
                      {formatDurationMs(prog.elapsed_ms)}
                    </span>
                  )}
                </div>
              ))}
            </div>
          )}

          {jobStream.benchIterations.length > 0 && (
            <DataTable
              caption="Itérations benchmark en temps réel"
              columns={iterationColumns}
              rows={jobStream.benchIterations}
              rowKey={(it, idx) =>
                `${it.target_id}-${it.n}-${it.phase}-${it.iteration}-${idx}`
              }
            />
          )}

          {logsExpanded && (
            <LogViewer
              logs={jobStream.logs}
              paused={logPaused}
              droppedCount={jobStream.droppedLogCount}
              isDegraded={jobStream.isDegraded}
              onTogglePause={() => setLogPaused(!logPaused)}
              onClear={jobStream.clearLogs}
              title={`Journaux benchmark — ${activeBenchJobId.slice(0, 12)}`}
            />
          )}
        </section>
      )}

      {/* Sélecteur de campagnes & visualisations SVG */}
      {loadingCampaigns && campaigns.length === 0 ? (
        <section className="card" aria-label="Chargement des campagnes">
          <div className="skeleton" />
          <div className="skeleton" />
        </section>
      ) : activeCampaign ? (
        <div className="stack">
          <section className="card">
            <div className="row justify-between">
              <div className="row mono-num text-xs">
                <span>
                  Campagne : <strong>{activeCampaign.job_id}</strong> (commit{" "}
                  {activeCampaign.git_commit.slice(0, 8)}
                  {activeCampaign.git_dirty ? " dirty" : ""})
                </span>
              </div>
              <div className="academic-export-bar">
                {campaigns.length > 1 && (
                  <div className="row">
                    <select
                      className="select mono-num"
                      aria-label="Campagne principale"
                      value={selectedIdx}
                      onChange={(e) => {
                        setSelectedIdx(Number(e.target.value));
                        setSelectedBoxScaleN(null);
                      }}
                    >
                      {campaigns.map((c, idx) => (
                        <option key={c.job_id} value={idx}>
                          A : {campaignLabels[idx]}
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
                          B : {campaignLabels[idx]}
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                <div
                  className="row"
                  role="group"
                  aria-label="Exports scientifiques de la campagne"
                >
                  <button
                    type="button"
                    className="btn btn--sm"
                    onClick={() => void handleCopyMarkdownTable()}
                  >
                    Copier tableau Markdown
                  </button>
                  <button
                    type="button"
                    className="btn btn--sm"
                    onClick={() => void handleCopyLatexTable()}
                  >
                    Copier tableau LaTeX
                  </button>
                </div>
                <span
                  className="academic-feedback-status"
                  role="status"
                  data-visible={exportFeedback ? "true" : "false"}
                  data-state={exportFeedback?.state ?? "ok"}
                >
                  {exportFeedback?.text ?? ""}
                </span>
              </div>
            </div>

            <LogLogChart
              series={logLogSeries}
              metric={metric}
              onMetricChange={setMetric}
              svgRef={logLogSvgRef}
              headerActions={
                <button
                  type="button"
                  className="btn btn--sm"
                  aria-label="Télécharger .svg (courbe log-log)"
                  onClick={handleDownloadLogLogSvg}
                >
                  Télécharger .svg
                </button>
              }
            />
          </section>

          {selectedBoxScale && (
            <section className="card">
              <BoxBarChart
                title={`Distribution & Coût à N = ${formatUint64Grouped(selectedBoxScale.n)}`}
                entries={boxEntries}
                comparison={abComparison}
                availableScales={availableScales}
                selectedScale={selectedBoxScale.n}
                onScaleChange={setSelectedBoxScaleN}
                svgRef={boxBarSvgRef}
                headerActions={
                  <button
                    type="button"
                    className="btn btn--sm"
                    aria-label="Télécharger .svg (distribution)"
                    onClick={handleDownloadBoxBarSvg}
                  >
                    Télécharger .svg
                  </button>
                }
              />
            </section>
          )}

          {/* Tableau analytique coût / temps Local vs Colab */}
          <section className="card" aria-label="Analytique Local vs Colab">
            <h2 className="card-title">
              <span>Analytique coût / temps — Local (0 CU) vs Colab</span>
              <StatusBadge variant="gpu" label="Multi-matériel" />
            </h2>
            <DataTable
              caption="Synthèse coût CU et latence médiane par palier et matériel"
              columns={costColumns}
              rows={costRows}
              rowKey={(row) => row.key}
              responsiveStack
            />
          </section>
        </div>
      ) : (
        <section className="card">
          <p className="text-secondary m-0">
            Aucune campagne enregistrée. Lancez une campagne ci-dessus pour
            générer les courbes log-log SVG.
          </p>
        </section>
      )}

      <ColabConfirmModal
        open={confirmModalOpen}
        title="Confirmation campagne benchmark Colab (CU opt-in)"
        accelerator={colabAccelerator}
        estimateText={`~${estColabCu} CU estimés`}
        overBudget={overBudget}
        budgetOverrideConfirmed={budgetOverrideConfirmed}
        onToggleBudgetOverride={setBudgetOverrideConfirmed}
        confirming={submitting}
        onConfirm={() => void executeBenchmarkSubmission(true)}
        onClose={() => setConfirmModalOpen(false)}
        details={
          <div className="mono-num text-xs text-secondary">
            Cibles : {targets.join(", ")} · Paliers : {scalesInput} ·{" "}
            {warmup} warmup + {runs} run(s)
          </div>
        }
      />
    </div>
  );
}

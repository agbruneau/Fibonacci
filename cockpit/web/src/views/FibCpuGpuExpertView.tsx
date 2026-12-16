import { useCallback, useEffect, useId, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ActiveJobBar } from "../components/ActiveJobBar";
import { ColabConfirmModal } from "../components/ColabConfirmModal";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useNavUi } from "../hooks/useNavUi";
import { toViewError, type ViewErrorState } from "../lib/errors";
import {
  formatBytesIEC,
  formatDurationMs,
  formatUint64Grouped,
} from "../lib/format";
import {
  validateFibCpuGpuRange,
  validateStepToken,
  validateUint64,
} from "../lib/validators";
import type {
  ColabAccelerator,
  FibCpuGpuCalibrateReport,
  FibCpuGpuDoctorCheck,
  FibCpuGpuDoctorReport,
  FibCpuGpuRangeReport,
  FibCpuGpuStreamReport,
  JobRecord,
  RunRequest,
  TargetID,
} from "../types/api";
import { COLAB_ACCELERATORS } from "./colab/ColabRunBenchForm";

export interface FibCpuGpuExpertViewProps {
  initialDoctor?: FibCpuGpuDoctorReport | null;
  initialRangeReport?: FibCpuGpuRangeReport | null;
  initialStreamReport?: FibCpuGpuStreamReport | null;
  initialCalibrateReport?: FibCpuGpuCalibrateReport | null;
  connectFn?: typeof connectSseStream;
}

const DOCTOR_CHECK_COLUMNS: readonly DataTableColumn<FibCpuGpuDoctorCheck>[] = [
  {
    key: "id",
    header: "Sonde",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (row) => row.id,
  },
  {
    key: "ok",
    header: "Statut",
    render: (row) => (
      <StatusBadge
        variant={row.ok ? "ready" : "failed"}
        label={row.ok ? "OK" : "KO"}
      />
    ),
  },
  {
    key: "detail",
    header: "Détail",
    cellClassName: "text-xs text-secondary mono-num",
    render: (row) => row.detail || "—",
  },
];

function MemoryModeBadge({
  mode,
  testId,
}: {
  mode: string;
  testId?: string;
}) {
  const normalized = mode.trim();
  const variant =
    normalized === "ram"
      ? "ready"
      : normalized === "spill-odirect"
        ? "stale"
        : "unavailable";
  return (
    <span data-testid={testId}>
      <StatusBadge variant={variant} label={normalized || "inconnu"} />
    </span>
  );
}

function parseOptionalInt(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  const parsed = Number(trimmed);
  return Number.isInteger(parsed) && parsed > 0 ? parsed : undefined;
}

function isFibCpuGpuColabPreset(preset: Partial<RunRequest>): boolean {
  const targets = preset.targets ?? [];
  if (
    targets.some(
      (t) => t.startsWith("fibcpugpu:colab:") || t === "fibcpugpu:hybrid",
    )
  ) {
    return true;
  }
  const hasFibGpuColab = targets.some((t) => t.startsWith("fibgpu:colab:"));
  return preset.fibcpugpu?.colab !== undefined && !hasFibGpuColab;
}

export function FibCpuGpuExpertView({
  initialDoctor,
  initialRangeReport = null,
  initialStreamReport = null,
  initialCalibrateReport = null,
  connectFn,
}: FibCpuGpuExpertViewProps) {
  const { colabEnabled, colabPreset, clearColabPreset } = useEnv();
  const { setActiveJobId } = useJobs();
  const { announcePolite, announceAssertive } = useNavUi();

  const [doctor, setDoctor] = useState<FibCpuGpuDoctorReport | null>(
    initialDoctor ?? null,
  );
  const [doctorLoading, setDoctorLoading] = useState(
    initialDoctor === undefined,
  );
  const [doctorError, setDoctorError] = useState<ViewErrorState | null>(null);

  // Range / Stride state
  const [rangeMode, setRangeMode] = useState<"range" | "stride">("range");
  const [rangeStart, setRangeStart] = useState("0");
  const [rangeEnd, setRangeEnd] = useState("1000");
  const [strideStep, setStrideStep] = useState("10");
  const [rangeEngine, setRangeEngine] = useState<"auto" | "cpu">("auto");
  const [rangeFormat, setRangeFormat] = useState<
    "digest" | "sci" | "bin" | "none"
  >("digest");
  const [rangePrecision, setRangePrecision] = useState(7);
  const [rangeThreads, setRangeThreads] = useState("");
  const [rangeTileS, setRangeTileS] = useState("");
  const [rangeTileK, setRangeTileK] = useState("");
  const [rangeForceLarge, setRangeForceLarge] = useState(false);
  const [rangeExportBin, setRangeExportBin] = useState(false);
  const [rangeExportZstd, setRangeExportZstd] = useState(false);
  const [rangeTimeoutSec, setRangeTimeoutSec] = useState(300);

  // Stream 0..100B state
  const [streamStart, setStreamStart] = useState("0");
  const [streamEnd, setStreamEnd] = useState("1000000000");
  const [streamEngine, setStreamEngine] = useState<"auto" | "cpu" | "cuda">(
    "auto",
  );
  const [streamFormat, setStreamFormat] = useState<
    "digest" | "sci" | "sci-bin" | "mod"
  >("digest");
  const [streamModulus, setStreamModulus] = useState("2^64");
  const [streamPrecision, setStreamPrecision] = useState(7);
  const [streamThreads, setStreamThreads] = useState("");
  const [streamExportBin, setStreamExportBin] = useState(false);
  const [streamExportZstd, setStreamExportZstd] = useState(false);
  const [streamTimeoutSec, setStreamTimeoutSec] = useState(600);

  // Calibration ABBA state
  const [calEngine, setCalEngine] = useState<"auto" | "cpu" | "cuda">("auto");
  const [calThreads, setCalThreads] = useState("");
  const [calSpill, setCalSpill] = useState<"auto" | "off" | "on">("auto");
  const [calTimeoutSec, setCalTimeoutSec] = useState(300);

  // Colab / Hybrid 4-pillar opt-in state (SEC-CU-01)
  const [colabTarget, setColabTarget] = useState<
    "fibcpugpu:colab:cpu" | "fibcpugpu:colab:cuda" | "fibcpugpu:hybrid"
  >("fibcpugpu:colab:cuda");
  const [colabN, setColabN] = useState("1000000000");
  const [colabAccel, setColabAccel] = useState<ColabAccelerator | "auto">("L4");
  const [colabHybridGpu, setColabHybridGpu] = useState<
    "none" | "auto" | ColabAccelerator
  >("T4");
  const [colabWorkers, setColabWorkers] = useState(1);
  const [colabCpuWorkers, setColabCpuWorkers] = useState(2);
  const [colabHighMem, setColabHighMem] = useState(false);
  const [colabSession, setColabSession] = useState("");
  const [colabKeep, setColabKeep] = useState(false);
  const [colabRemoteBuild, setColabRemoteBuild] = useState(true);
  const [colabAllowWanExport, setColabAllowWanExport] = useState(false);
  const [colabMaxCu, setColabMaxCu] = useState("0.15");
  const [colabHardMaxCu, setColabHardMaxCu] = useState(true);
  const [colabModalOpen, setColabModalOpen] = useState(false);
  const [colabBudgetOverride, setColabBudgetOverride] = useState(false);

  // Job & reports state
  const [localJobId, setLocalJobId] = useState<string | null>(null);
  const [localJobLabel, setLocalJobLabel] = useState("Job FibCPUGPU");
  const [submittingAction, setSubmittingAction] = useState<string | null>(null);
  const [error, setError] = useState<ViewErrorState | null>(null);

  const [rangeReport, setRangeReport] = useState<FibCpuGpuRangeReport | null>(
    initialRangeReport,
  );
  const [streamReport, setStreamReport] =
    useState<FibCpuGpuStreamReport | null>(initialStreamReport);
  const [calibrateReport, setCalibrateReport] =
    useState<FibCpuGpuCalibrateReport | null>(initialCalibrateReport);

  const rangeStartId = useId();
  const rangeEndId = useId();
  const strideStepId = useId();
  const streamStartId = useId();
  const streamEndId = useId();

  const loadDoctor = useCallback(async () => {
    setDoctorLoading(true);
    setDoctorError(null);
    try {
      const rep = await cockpitApi.getFibCpuGpuDoctor();
      setDoctor(rep);
    } catch (err) {
      setDoctorError(
        toViewError(err, "ERR_RUNTIME_IO", "Échec du diagnostic FibCPUGPU"),
      );
    } finally {
      setDoctorLoading(false);
    }
  }, []);

  useEffect(() => {
    if (initialDoctor === undefined) {
      void loadDoctor();
      return;
    }
    setDoctor(initialDoctor);
    setDoctorLoading(false);
  }, [initialDoctor, loadDoctor]);

  // Appliquer un preset issu de l'historique Colab/Hybride FibCPUGPU (sans jamais soumettre automatiquement : 0 CU strict)
  useEffect(() => {
    if (!colabPreset || !isFibCpuGpuColabPreset(colabPreset)) {
      return;
    }
    setColabModalOpen(false);
    setColabBudgetOverride(false);
    if (colabPreset.n) {
      setColabN(colabPreset.n);
    }
    const matchingTarget = colabPreset.targets?.find(
      (t): t is "fibcpugpu:colab:cpu" | "fibcpugpu:colab:cuda" | "fibcpugpu:hybrid" =>
        t === "fibcpugpu:colab:cpu" ||
        t === "fibcpugpu:colab:cuda" ||
        t === "fibcpugpu:hybrid",
    );
    const colab = colabPreset.fibcpugpu?.colab;
    if (matchingTarget) {
      setColabTarget(matchingTarget);
    } else if (colab) {
      if (colab.target === "hybrid") {
        setColabTarget("fibcpugpu:hybrid");
      } else if (colab.accelerator === "cpu") {
        setColabTarget("fibcpugpu:colab:cpu");
      } else {
        setColabTarget("fibcpugpu:colab:cuda");
      }
    }
    if (colab) {
      if (colab.accelerator && colab.accelerator !== "cpu") {
        setColabAccel(colab.accelerator);
      }
      if (colab.colab_gpu) {
        setColabHybridGpu(colab.colab_gpu);
      }
      if (typeof colab.workers === "number" && Number.isFinite(colab.workers)) {
        setColabWorkers(colab.workers);
      }
      if (
        typeof colab.colab_cpu_workers === "number" &&
        Number.isFinite(colab.colab_cpu_workers)
      ) {
        setColabCpuWorkers(colab.colab_cpu_workers);
      }
      setColabHighMem(Boolean(colab.high_mem));
      setColabSession(colab.session ?? "");
      setColabKeep(Boolean(colab.keep));
      if (colab.remote_build !== undefined) {
        setColabRemoteBuild(Boolean(colab.remote_build));
      }
      setColabAllowWanExport(Boolean(colab.allow_wan_export));
      if (
        typeof colab.max_cu === "number" &&
        Number.isFinite(colab.max_cu) &&
        colab.max_cu > 0
      ) {
        setColabMaxCu(String(colab.max_cu));
      }
      if (colab.hard_max_cu !== undefined) {
        setColabHardMaxCu(Boolean(colab.hard_max_cu));
      }
    }
    clearColabPreset();
  }, [colabPreset, clearColabPreset]);

  const handleSubmitRangeOrStride = async (e: React.FormEvent) => {
    e.preventDefault();
    const boundsRes = validateFibCpuGpuRange(rangeStart, rangeEnd);
    if (!boundsRes.ok) {
      setError({ code: boundsRes.code, message: boundsRes.message });
      return;
    }
    let validStep = "";
    if (rangeMode === "stride") {
      const stepRes = validateStepToken(strideStep);
      if (!stepRes.ok) {
        setError({ code: stepRes.code, message: stepRes.message });
        return;
      }
      validStep = stepRes.value;
    }

    setSubmittingAction(rangeMode);
    setError(null);
    try {
      const common = {
        start: rangeStart.trim(),
        end: rangeEnd.trim(),
        engine: rangeEngine,
        threads: parseOptionalInt(rangeThreads),
        format: rangeFormat,
        precision: rangePrecision,
        tile_s: parseOptionalInt(rangeTileS),
        tile_k: parseOptionalInt(rangeTileK),
        force_large: rangeForceLarge || undefined,
        export_bin: rangeExportBin || undefined,
        export_zstd: rangeExportBin && rangeExportZstd ? true : undefined,
        timeout_sec: rangeTimeoutSec,
      };
      const accepted =
        rangeMode === "stride"
          ? await cockpitApi.startFibCpuGpuStride({
              ...common,
              step: validStep,
            })
          : await cockpitApi.startFibCpuGpuRange(common);
      setLocalJobLabel(
        rangeMode === "stride"
          ? `FibCPUGPU stride (${rangeStart.trim()}..${rangeEnd.trim()}, step=${validStep})`
          : `FibCPUGPU range (${rangeStart.trim()}..${rangeEnd.trim()})`,
      );
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(`Job FibCPUGPU ${rangeMode} lancé.`);
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        `Erreur FibCPUGPU ${rangeMode}`,
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmittingAction(null);
    }
  };

  const handleSubmitStream = async (e: React.FormEvent) => {
    e.preventDefault();
    const boundsRes = validateFibCpuGpuRange(streamStart, streamEnd);
    if (!boundsRes.ok) {
      setError({ code: boundsRes.code, message: boundsRes.message });
      return;
    }

    setSubmittingAction("stream");
    setError(null);
    try {
      const accepted = await cockpitApi.startFibCpuGpuStream({
        start: streamStart.trim(),
        end: streamEnd.trim(),
        engine: streamEngine,
        threads: parseOptionalInt(streamThreads),
        format: streamFormat,
        modulus:
          streamFormat === "mod" ? streamModulus.trim() || "2^64" : undefined,
        precision: streamPrecision,
        export_bin: streamExportBin || undefined,
        export_zstd: streamExportBin && streamExportZstd ? true : undefined,
        timeout_sec: streamTimeoutSec,
      });
      setLocalJobLabel(
        `FibCPUGPU stream (${streamStart.trim()}..${streamEnd.trim()})`,
      );
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Job FibCPUGPU stream lancé.");
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Erreur FibCPUGPU stream",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmittingAction(null);
    }
  };

  const handleSubmitCalibrate = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmittingAction("calibrate");
    setError(null);
    try {
      const accepted = await cockpitApi.startFibCpuGpuCalibrate({
        engine: calEngine,
        threads: parseOptionalInt(calThreads),
        spill: calSpill,
        timeout_sec: calTimeoutSec,
      });
      setLocalJobLabel("FibCPUGPU calibration ABBA");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Calibration ABBA FibCPUGPU lancée.");
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Erreur calibration FibCPUGPU",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmittingAction(null);
    }
  };

  const handleJobCompleted = useCallback(
    (completedJob: JobRecord) => {
      if (completedJob.extra_result && completedJob.extra_kind) {
        switch (completedJob.extra_kind) {
          case "fibcpugpu_range":
          case "fibcpugpu_stride":
            setRangeReport(completedJob.extra_result as FibCpuGpuRangeReport);
            announcePolite("Résultat FibCPUGPU range/stride reçu.");
            break;
          case "fibcpugpu_stream":
            setStreamReport(completedJob.extra_result as FibCpuGpuStreamReport);
            announcePolite("Résultat FibCPUGPU stream reçu.");
            break;
          case "fibcpugpu_calibrate":
            setCalibrateReport(
              completedJob.extra_result as FibCpuGpuCalibrateReport,
            );
            announcePolite("Calibration ABBA FibCPUGPU terminée.");
            break;
          default:
            break;
        }
      }
    },
    [announcePolite],
  );

  const handleDownloadExport = async (fileId: string) => {
    try {
      await cockpitApi.downloadFibcExport(fileId, fileId);
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Impossible de télécharger l'archive FIBC",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    }
  };

  const resolvedColabAccel: ColabAccelerator | "auto" | "none" =
    colabTarget === "fibcpugpu:colab:cpu"
      ? "cpu"
      : colabTarget === "fibcpugpu:hybrid"
        ? colabHybridGpu
        : colabAccel;
  const colabHighMemDisabled =
    resolvedColabAccel === "L4" ||
    resolvedColabAccel === "G4" ||
    resolvedColabAccel === "H100";
  const colabEffectiveHighMem = colabHighMemDisabled ? false : colabHighMem;
  const colabRemoteBuildDisabled =
    colabTarget === "fibcpugpu:colab:cpu" ||
    (colabTarget === "fibcpugpu:hybrid" && colabHybridGpu === "none");
  const parsedMaxCu = Number(colabMaxCu);
  const colabAccelMeta = COLAB_ACCELERATORS.find(
    (a) => a.id === resolvedColabAccel,
  );
  const colabCpuRate = colabEffectiveHighMem ? 0.26 : 0.08;
  const colabRateLabel = (() => {
    if (colabTarget === "fibcpugpu:hybrid") {
      const gpuRate = colabAccelMeta?.cuRatePerHour ?? 0;
      const total = gpuRate + colabCpuWorkers * colabCpuRate;
      return `~${total.toFixed(2)} CU/h (GPU ${colabHybridGpu} + ${colabCpuWorkers}×CPU ${colabCpuRate.toFixed(2)})`;
    }
    if (colabTarget === "fibcpugpu:colab:cpu") {
      return `~${(colabWorkers * colabCpuRate).toFixed(2)} CU/h (${colabWorkers}×CPU @ ${colabCpuRate.toFixed(2)} CU/h)`;
    }
    const rate = colabAccelMeta?.cuRatePerHour ?? 3.09;
    return `~${rate.toFixed(2)} CU/h (${resolvedColabAccel})`;
  })();

  const handleOpenColabConfirm = (e: React.FormEvent) => {
    e.preventDefault();
    if (!colabEnabled) {
      setError({
        code: "ERR_COLAB_DISABLED",
        message:
          "Google Colab est désactivé (garantie 0 CU) : activez l'opt-in Colab.",
      });
      return;
    }
    const nCheck = validateUint64(colabN);
    if (!nCheck.ok) {
      setError({ code: nCheck.code, message: nCheck.message });
      return;
    }
    if (!Number.isFinite(parsedMaxCu) || parsedMaxCu <= 0) {
      setError({
        code: "ERR_USAGE",
        message: "max_cu doit être un nombre positif (ex. 0.15).",
      });
      return;
    }
    setError(null);
    setColabModalOpen(true);
  };

  const handleConfirmLaunchColab = async () => {
    if (!colabEnabled) {
      return;
    }
    setSubmittingAction("colab");
    setError(null);
    try {
      const cliTarget: "colab" | "hybrid" =
        colabTarget === "fibcpugpu:hybrid" ? "hybrid" : "colab";
      const accepted = await cockpitApi.createRun({
        mode: "single",
        n: colabN.trim(),
        targets: [colabTarget as TargetID],
        format: "none",
        fibcpugpu: {
          colab: {
            target: cliTarget,
            accelerator:
              cliTarget === "colab"
                ? (resolvedColabAccel as ColabAccelerator | "auto")
                : undefined,
            workers:
              colabTarget === "fibcpugpu:colab:cpu" ? colabWorkers : undefined,
            colab_gpu:
              cliTarget === "hybrid" ? colabHybridGpu : undefined,
            colab_cpu_workers:
              cliTarget === "hybrid" ? colabCpuWorkers : undefined,
            high_mem: colabEffectiveHighMem || undefined,
            session: colabSession.trim() || undefined,
            keep: colabKeep || undefined,
            remote_build:
              !colabRemoteBuildDisabled && colabRemoteBuild ? true : undefined,
            allow_wan_export: colabAllowWanExport || undefined,
            max_cu: parsedMaxCu,
            hard_max_cu: colabHardMaxCu || undefined,
            confirmed_cu_optin: true,
            budget_override_confirmed: colabBudgetOverride || undefined,
          },
        },
      });
      setColabModalOpen(false);
      setColabBudgetOverride(false);
      setLocalJobLabel(`FibCPUGPU ${colabTarget} (N=${colabN.trim()})`);
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(`Job Colab ${colabTarget} lancé (opt-in confirmé).`);
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        `Erreur lancement ${colabTarget}`,
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmittingAction(null);
    }
  };

  return (
    <div className="stack">
      <div className="row justify-between">
        <div className="row">
          <StatusBadge variant="0cu" />
          <StatusBadge variant="ready" label="C++20 AVX2 + CUDA sm_120 (C2-C5)" />
        </div>
        <span className="text-xs text-muted mono-num">
          0 CU · Exécution boîte noire locale
        </span>
      </div>

      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
          onAction={() => setError(null)}
        />
      )}

      {localJobId && (
        <ActiveJobBar
          jobId={localJobId}
          title={localJobLabel}
          defaultLogsExpanded={true}
          connectFn={connectFn}
          onJobCompleted={handleJobCompleted}
        />
      )}

      {/* 1. Doctor & Mode Mémoire (RAM vs spill-odirect) */}
      <section
        className="card card--emerald bp-frame"
        aria-label="Diagnostic hôte FibCPUGPU"
      >
        <div className="row justify-between">
          <h2 className="card-title">
            <span>
              Diagnostic FibCPUGPU (<code>doctor --json</code>)
            </span>
            {doctor && (
              <span className="row">
                <StatusBadge
                  variant={doctor.ok ? "ready" : "failed"}
                  label={doctor.ok ? "Hôte prêt" : "Anomalie"}
                />
                <MemoryModeBadge
                  mode={doctor.host.memory_mode_100b}
                  testId="fibcpugpu-memory-mode"
                />
              </span>
            )}
          </h2>
          <button
            type="button"
            className="btn btn--sm btn--ghost"
            onClick={() => void loadDoctor()}
          >
            Actualiser Doctor
          </button>
        </div>

        {doctorError && (
          <ErrorActionBanner
            code={doctorError.code}
            message={doctorError.message}
            suggestedActions={doctorError.suggestedActions}
            onAction={() => void loadDoctor()}
          />
        )}

        {doctorLoading ? (
          <div className="skeleton" data-testid="fibcpugpu-doctor-skeleton" />
        ) : doctor ? (
          <div className="stack gap-2">
            <div className="grid-2 mono-num text-sm">
              <div className="kpi-tile">
                <span className="text-muted">Système / CPU</span>
                <strong>
                  {doctor.host.os} · {doctor.host.cpu_cores} cœurs
                </strong>
              </div>
              <div className="kpi-tile">
                <span className="text-muted">RAM disponible / totale</span>
                <strong>
                  {formatBytesIEC(doctor.host.mem_available_bytes)} /{" "}
                  {formatBytesIEC(doctor.host.mem_total_bytes)}
                </strong>
              </div>
              <div className="kpi-tile">
                <span className="text-muted">GPU / VRAM libre</span>
                <strong>
                  {doctor.host.gpu_name || "Aucun GPU"} ·{" "}
                  {formatBytesIEC(doctor.host.vram_free_bytes)}
                </strong>
              </div>
              <div className="kpi-tile">
                <span className="text-muted">NVMe libre · Mode 100B</span>
                <strong>
                  {formatBytesIEC(doctor.host.nvme_free_bytes)} ·{" "}
                  {doctor.host.memory_mode_100b}
                </strong>
              </div>
            </div>

            {doctor.host.wslconfig_recommended && (
              <div className="banner banner--warn" role="note">
                <span>
                  {doctor.host.memory_mode_100b === "spill-odirect" ? (
                    <>
                      RAM disponible insuffisante pour le mode <code>ram</code>{" "}
                      intégral à 100B : mode <code>spill-odirect</code> actif
                      (un réglage <code>.wslconfig</code> &ge; 35 Gio permettrait
                      le mode <code>ram</code> intégral).
                    </>
                  ) : (
                    <>
                      Exécution CUDA WSL2 : vérifiez l&apos;allocation RAM dans{" "}
                      <code>.wslconfig</code> (mode <code>spill-odirect</code>{" "}
                      activé automatiquement sous WSL2 si RAM &lt; 33 Gio ;{" "}
                      &ge; 35 Gio recommandé pour <code>ram</code> intégral à
                      100B).
                    </>
                  )}
                </span>
              </div>
            )}

            {doctor.checks.length > 0 && (
              <DataTable
                caption="Sondes matérielles et binaires FibCPUGPU"
                columns={DOCTOR_CHECK_COLUMNS}
                rows={doctor.checks}
                rowKey={(row) => row.id}
              />
            )}
          </div>
        ) : (
          <p className="text-secondary m-0">
            Aucun diagnostic FibCPUGPU disponible.
          </p>
        )}
      </section>

      <div className="grid-2">
        {/* 2. Range / Stride */}
        <form
          className="card"
          onSubmit={(e) => void handleSubmitRangeOrStride(e)}
          aria-label="Exécution FibCPUGPU Range et Stride"
        >
          <div className="row justify-between">
            <h2 className="card-title">Range &amp; Stride (L1-Tiled C2/C3)</h2>
            <div className="row" role="group" aria-label="Mode Range ou Stride">
              <button
                type="button"
                className={`btn btn--sm${rangeMode === "range" ? " btn--primary" : ""}`}
                aria-pressed={rangeMode === "range"}
                onClick={() => setRangeMode("range")}
              >
                range
              </button>
              <button
                type="button"
                className={`btn btn--sm${rangeMode === "stride" ? " btn--primary" : ""}`}
                aria-pressed={rangeMode === "stride"}
                onClick={() => setRangeMode("stride")}
              >
                stride
              </button>
            </div>
          </div>

          <div className="row">
            <div className="form-field">
              <label htmlFor={rangeStartId} className="form-label">
                start (uint64)
              </label>
              <input
                id={rangeStartId}
                type="text"
                className="input mono-num"
                value={rangeStart}
                onChange={(e) => setRangeStart(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor={rangeEndId} className="form-label">
                end (uint64)
              </label>
              <input
                id={rangeEndId}
                type="text"
                className="input mono-num"
                value={rangeEnd}
                onChange={(e) => setRangeEnd(e.target.value)}
              />
            </div>

            {rangeMode === "stride" && (
              <div className="form-field">
                <label htmlFor={strideStepId} className="form-label">
                  step (ex. 10, 1K)
                </label>
                <input
                  id={strideStepId}
                  type="text"
                  className="input mono-num"
                  value={strideStep}
                  onChange={(e) => setStrideStep(e.target.value)}
                />
              </div>
            )}
          </div>

          <div className="row">
            <div className="form-field">
              <label htmlFor="fibcpugpu-range-engine" className="form-label">
                Moteur
              </label>
              <select
                id="fibcpugpu-range-engine"
                className="select"
                value={rangeEngine}
                onChange={(e) =>
                  setRangeEngine(e.target.value as "auto" | "cpu")
                }
              >
                <option value="auto">auto</option>
                <option value="cpu">cpu (AVX2)</option>
              </select>
            </div>

            <div className="form-field">
              <label htmlFor="fibcpugpu-range-format" className="form-label">
                Format
              </label>
              <select
                id="fibcpugpu-range-format"
                className="select"
                value={rangeFormat}
                onChange={(e) =>
                  setRangeFormat(
                    e.target.value as "digest" | "sci" | "bin" | "none",
                  )
                }
              >
                <option value="digest">digest (3-hash)</option>
                <option value="sci">sci</option>
                <option value="bin">bin (FIBC v1)</option>
                <option value="none">none</option>
              </select>
            </div>

            <div className="form-field">
              <label htmlFor="fibcpugpu-range-prec" className="form-label">
                Précision
              </label>
              <input
                id="fibcpugpu-range-prec"
                type="number"
                min={1}
                max={34}
                size={5}
                className="input mono-num"
                value={rangePrecision}
                onChange={(e) => setRangePrecision(Number(e.target.value))}
              />
            </div>

            <div className="form-field">
              <label htmlFor="fibcpugpu-range-threads" className="form-label">
                Threads
              </label>
              <input
                id="fibcpugpu-range-threads"
                type="number"
                min={1}
                size={5}
                placeholder="Auto"
                className="input mono-num"
                value={rangeThreads}
                onChange={(e) => setRangeThreads(e.target.value)}
              />
            </div>
          </div>

          <div className="row">
            <div className="form-field">
              <label htmlFor="fibcpugpu-tile-s" className="form-label">
                tile_s
              </label>
              <input
                id="fibcpugpu-tile-s"
                type="number"
                min={1}
                size={5}
                placeholder="Auto"
                className="input mono-num"
                value={rangeTileS}
                onChange={(e) => setRangeTileS(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor="fibcpugpu-tile-k" className="form-label">
                tile_k
              </label>
              <input
                id="fibcpugpu-tile-k"
                type="number"
                min={1}
                size={5}
                placeholder="Auto"
                className="input mono-num"
                value={rangeTileK}
                onChange={(e) => setRangeTileK(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor="fibcpugpu-range-timeout" className="form-label">
                Timeout (s)
              </label>
              <input
                id="fibcpugpu-range-timeout"
                type="number"
                min={5}
                max={3600}
                size={6}
                className="input mono-num"
                value={rangeTimeoutSec}
                onChange={(e) => setRangeTimeoutSec(Number(e.target.value))}
              />
            </div>
          </div>

          <div className="row">
            <label className="check-pill">
              <input
                type="checkbox"
                checked={rangeForceLarge}
                onChange={(e) => setRangeForceLarge(e.target.checked)}
              />
              <span>--force-large</span>
            </label>
            <label className="check-pill">
              <input
                type="checkbox"
                checked={rangeExportBin}
                onChange={(e) => setRangeExportBin(e.target.checked)}
              />
              <span>Exporter .fibc</span>
            </label>
            <label className="check-pill">
              <input
                type="checkbox"
                checked={rangeExportZstd}
                disabled={!rangeExportBin}
                onChange={(e) => setRangeExportZstd(e.target.checked)}
              />
              <span>Compresser .zst</span>
            </label>
          </div>

          <div className="row mt-2">
            <button
              type="submit"
              className="btn btn--primary"
              disabled={submittingAction !== null}
            >
              {submittingAction === "range" || submittingAction === "stride"
                ? "Soumission..."
                : rangeMode === "stride"
                  ? "Lancer fibcpugpu stride"
                  : "Lancer fibcpugpu range"}
            </button>
          </div>

          {rangeReport && (
            <div
              className="stack gap-1 mono-num text-xs"
              data-testid="fibcpugpu-range-result"
            >
              <div className="row">
                <strong>
                  {rangeReport.command} ({rangeReport.engine})
                </strong>
                <MemoryModeBadge
                  mode={rangeReport.memory_mode}
                  testId="range-memory-mode"
                />
                <span>{rangeReport.cu_delta.toFixed(2)} CU</span>
              </div>
              <div>
                Termes : {formatUint64Grouped(rangeReport.count)} · Dernier
                bitlen : {formatUint64Grouped(rangeReport.last_bitlen)} ·
                Total bits : {formatUint64Grouped(rangeReport.total_bits)}
              </div>
              {rangeReport.last_sci && <div>sci : {rangeReport.last_sci}</div>}
              <div>
                seed={formatDurationMs(rangeReport.seed_ms)} · step=
                {formatDurationMs(rangeReport.step_ms)} · compute=
                {formatDurationMs(rangeReport.compute_ms)} · wall=
                {formatDurationMs(rangeReport.wall_ms)}
              </div>
              {rangeReport.digest && (
                <div>
                  Digest 3-hash : xor={rangeReport.digest.xor64} · sum=
                  {rangeReport.digest.sum64} · mix=
                  {rangeReport.digest.indexed_mix_xor64}
                </div>
              )}
              {rangeReport.export_file_id && (
                <div>
                  <button
                    type="button"
                    className="btn btn--sm"
                    onClick={() =>
                      void handleDownloadExport(rangeReport.export_file_id!)
                    }
                  >
                    Télécharger .fibc ({rangeReport.export_file_id})
                  </button>
                </div>
              )}
              {rangeReport.command_preview && (
                <code>{rangeReport.command_preview}</code>
              )}
            </div>
          )}
        </form>

        {/* 3. Stream 0..100B */}
        <form
          className="card"
          onSubmit={(e) => void handleSubmitStream(e)}
          aria-label="Streaming FibCPUGPU 0..100B"
        >
          <h2 className="card-title">Stream 0..100B (GPU / CPU Digest)</h2>

          <div className="row">
            <div className="form-field">
              <label htmlFor={streamStartId} className="form-label">
                start
              </label>
              <input
                id={streamStartId}
                type="text"
                className="input mono-num"
                value={streamStart}
                onChange={(e) => setStreamStart(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor={streamEndId} className="form-label">
                end
              </label>
              <input
                id={streamEndId}
                type="text"
                className="input mono-num"
                value={streamEnd}
                onChange={(e) => setStreamEnd(e.target.value)}
              />
            </div>
          </div>

          <div className="row">
            <div className="form-field">
              <label htmlFor="fibcpugpu-stream-engine" className="form-label">
                Moteur
              </label>
              <select
                id="fibcpugpu-stream-engine"
                className="select"
                value={streamEngine}
                onChange={(e) =>
                  setStreamEngine(e.target.value as "auto" | "cpu" | "cuda")
                }
              >
                <option value="auto">auto</option>
                <option value="cpu">cpu</option>
                <option value="cuda">cuda</option>
              </select>
            </div>

            <div className="form-field">
              <label htmlFor="fibcpugpu-stream-format" className="form-label">
                Format
              </label>
              <select
                id="fibcpugpu-stream-format"
                className="select"
                value={streamFormat}
                onChange={(e) =>
                  setStreamFormat(
                    e.target.value as "digest" | "sci" | "sci-bin" | "mod",
                  )
                }
              >
                <option value="digest">digest</option>
                <option value="sci">sci</option>
                <option value="sci-bin">sci-bin</option>
                <option value="mod">mod</option>
              </select>
            </div>

            {streamFormat === "mod" && (
              <div className="form-field">
                <label htmlFor="fibcpugpu-stream-mod" className="form-label">
                  Modulus
                </label>
                <input
                  id="fibcpugpu-stream-mod"
                  type="text"
                  className="input mono-num"
                  value={streamModulus}
                  onChange={(e) => setStreamModulus(e.target.value)}
                />
              </div>
            )}

            <div className="form-field">
              <label htmlFor="fibcpugpu-stream-prec" className="form-label">
                Précision
              </label>
              <input
                id="fibcpugpu-stream-prec"
                type="number"
                min={1}
                max={34}
                size={5}
                className="input mono-num"
                value={streamPrecision}
                onChange={(e) => setStreamPrecision(Number(e.target.value))}
              />
            </div>
          </div>

          <div className="row">
            <div className="form-field">
              <label htmlFor="fibcpugpu-stream-threads" className="form-label">
                Threads
              </label>
              <input
                id="fibcpugpu-stream-threads"
                type="number"
                min={1}
                size={5}
                placeholder="Auto"
                className="input mono-num"
                value={streamThreads}
                onChange={(e) => setStreamThreads(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor="fibcpugpu-stream-timeout" className="form-label">
                Timeout (s)
              </label>
              <input
                id="fibcpugpu-stream-timeout"
                type="number"
                min={5}
                max={3600}
                size={6}
                className="input mono-num"
                value={streamTimeoutSec}
                onChange={(e) => setStreamTimeoutSec(Number(e.target.value))}
              />
            </div>

            <label className="check-pill">
              <input
                type="checkbox"
                checked={streamExportBin}
                onChange={(e) => setStreamExportBin(e.target.checked)}
              />
              <span>Exporter .fibc</span>
            </label>
            <label className="check-pill">
              <input
                type="checkbox"
                checked={streamExportZstd}
                disabled={!streamExportBin}
                onChange={(e) => setStreamExportZstd(e.target.checked)}
              />
              <span>Compresser .zst</span>
            </label>
          </div>

          <div className="row mt-2">
            <button
              type="submit"
              className="btn btn--primary"
              disabled={submittingAction !== null}
            >
              {submittingAction === "stream"
                ? "Soumission..."
                : "Lancer fibcpugpu stream"}
            </button>
          </div>

          {streamReport && (
            <div
              className="stack gap-1 mono-num text-xs"
              data-testid="fibcpugpu-stream-result"
            >
              <div className="row">
                <strong>
                  stream ({streamReport.engine}) · {streamReport.format}
                </strong>
                <StatusBadge
                  variant={
                    streamReport.fallback_bf512_count === "0" ? "ready" : "stale"
                  }
                  label={`BF512_hits=${streamReport.fallback_bf512_count}`}
                />
                <span>{streamReport.cu_delta.toFixed(2)} CU</span>
              </div>
              <div>
                Termes : {formatUint64Grouped(streamReport.count)} · compute=
                {formatDurationMs(streamReport.compute_ms)} · wall=
                {formatDurationMs(streamReport.wall_ms)}
              </div>
              {streamReport.digest && (
                <div>
                  Digest 3-hash : xor={streamReport.digest.xor64} · sum=
                  {streamReport.digest.sum64} · mix=
                  {streamReport.digest.indexed_mix_xor64}
                </div>
              )}
              {streamReport.sha256_file && (
                <div>sha256 : {streamReport.sha256_file}</div>
              )}
              {streamReport.export_file_id && (
                <div>
                  <button
                    type="button"
                    className="btn btn--sm"
                    onClick={() =>
                      void handleDownloadExport(streamReport.export_file_id!)
                    }
                  >
                    Télécharger .fibc ({streamReport.export_file_id})
                  </button>
                </div>
              )}
              {streamReport.command_preview && (
                <code>{streamReport.command_preview}</code>
              )}
            </div>
          )}
        </form>
      </div>

      {/* 4. Calibration ABBA & Seuils */}
      <form
        className="card"
        onSubmit={(e) => void handleSubmitCalibrate(e)}
        aria-label="Calibration ABBA FibCPUGPU"
      >
        <div className="row justify-between">
          <h2 className="card-title">
            <span>
              Calibration ABBA (<code>bench --calibrate</code>)
            </span>
          </h2>
          {calibrateReport?.memory_mode && (
            <MemoryModeBadge
              mode={calibrateReport.memory_mode}
              testId="calibrate-memory-mode"
            />
          )}
        </div>

        <div className="row">
          <div className="form-field">
            <label htmlFor="fibcpugpu-cal-engine" className="form-label">
              Moteur
            </label>
            <select
              id="fibcpugpu-cal-engine"
              className="select"
              value={calEngine}
              onChange={(e) =>
                setCalEngine(e.target.value as "auto" | "cpu" | "cuda")
              }
            >
              <option value="auto">auto</option>
              <option value="cpu">cpu</option>
              <option value="cuda">cuda</option>
            </select>
          </div>

          <div className="form-field">
            <label htmlFor="fibcpugpu-cal-spill" className="form-label">
              Mode Spill (--spill)
            </label>
            <select
              id="fibcpugpu-cal-spill"
              className="select"
              value={calSpill}
              onChange={(e) =>
                setCalSpill(e.target.value as "auto" | "off" | "on")
              }
            >
              <option value="auto">auto</option>
              <option value="off">off</option>
              <option value="on">on</option>
            </select>
          </div>

          <div className="form-field">
            <label htmlFor="fibcpugpu-cal-threads" className="form-label">
              Threads
            </label>
            <input
              id="fibcpugpu-cal-threads"
              type="number"
              min={1}
              size={5}
              placeholder="Auto"
              className="input mono-num"
              value={calThreads}
              onChange={(e) => setCalThreads(e.target.value)}
            />
          </div>

          <div className="form-field">
            <label htmlFor="fibcpugpu-cal-timeout" className="form-label">
              Timeout (s)
            </label>
            <input
              id="fibcpugpu-cal-timeout"
              type="number"
              min={5}
              max={3600}
              size={6}
              className="input mono-num"
              value={calTimeoutSec}
              onChange={(e) => setCalTimeoutSec(Number(e.target.value))}
            />
          </div>

          <button
            type="submit"
            className="btn btn--primary"
            disabled={submittingAction !== null}
          >
            {submittingAction === "calibrate"
              ? "Calibration..."
              : "Lancer --calibrate"}
          </button>
        </div>

        {calibrateReport && (
          <div
            className="stack gap-1 mono-num text-xs"
            data-testid="fibcpugpu-calibrate-result"
          >
            <div>
              Profil : <code>{calibrateReport.profile_path ?? "—"}</code> ·
              Calibré : {calibrateReport.calibrated_at ?? "—"} · TTL :{" "}
              {calibrateReport.ttl_days ?? 0} j · Tours ABBA :{" "}
              {calibrateReport.abba_tours ?? 0} · Confiance :{" "}
              {calibrateReport.confidence_score !== undefined
                ? calibrateReport.confidence_score.toFixed(2)
                : "—"}{" "}
              · {calibrateReport.cu_delta.toFixed(2)} CU
            </div>
            {calibrateReport.thresholds && (
              <div>
                Seuils : auto_cuda_min_n=
                {formatUint64Grouped(
                  calibrateReport.thresholds.auto_cuda_min_n,
                )}{" "}
                · toom3_limbs={calibrateReport.thresholds.toom3_limbs} ·
                ntt_limbs_24t={calibrateReport.thresholds.ntt_limbs_24t}
              </div>
            )}
            {calibrateReport.host_signature && (
              <div>
                Signature : {calibrateReport.host_signature.cpu_model} (
                {calibrateReport.host_signature.cpu_cores} cœurs) · GPU :{" "}
                {calibrateReport.host_signature.gpu_name ?? "—"}
              </div>
            )}
            {calibrateReport.command_preview && (
              <code>{calibrateReport.command_preview}</code>
            )}
          </div>
        )}
      </form>

      {/* 5. Opt-in Colab CPU/GPU & Hybride 4 piliers (SEC-CU-01) */}
      <form
        className="card card--colab"
        onSubmit={handleOpenColabConfirm}
        aria-label="Exécution Colab CPU/GPU et Hybride 4 piliers"
      >
        <div className="row justify-between">
          <h2 className="card-title">
            <span>Colab CPU/GPU &amp; Hybride 4 piliers (Opt-in CU)</span>
          </h2>
          <StatusBadge
            variant={colabEnabled ? "colab" : "0cu"}
            label={colabEnabled ? "Opt-in Colab actif" : "Verrouillé 0 CU"}
          />
        </div>

        {!colabEnabled && (
          <div className="banner banner--warn" role="status">
            <span>
              SEC-CU-01 : Opt-in Colab verrouillé par défaut (0 CU garanti).
              Activez l&apos;opt-in Colab global pour déverrouiller les
              exécutions distantes et hybrides 4 piliers.
            </span>
          </div>
        )}

        <div className="row">
          <div className="form-field">
            <label htmlFor="fibcpugpu-colab-target" className="form-label">
              Cible Colab / Hybride
            </label>
            <select
              id="fibcpugpu-colab-target"
              className="select mono-num"
              value={colabTarget}
              onChange={(e) =>
                setColabTarget(
                  e.target.value as
                    | "fibcpugpu:colab:cpu"
                    | "fibcpugpu:colab:cuda"
                    | "fibcpugpu:hybrid",
                )
              }
            >
              <option value="fibcpugpu:colab:cpu">
                fibcpugpu:colab:cpu (CPU Colab ~0.08/0.26 CU/h)
              </option>
              <option value="fibcpugpu:colab:cuda">
                fibcpugpu:colab:cuda (GPU T4/L4 ~3.09 / A100 13.10 CU/h)
              </option>
              <option value="fibcpugpu:hybrid">
                fibcpugpu:hybrid (4 piliers Local + Colab GPU/CPU)
              </option>
            </select>
          </div>

          <div className="form-field">
            <label htmlFor="fibcpugpu-colab-n" className="form-label">
              Indice N
            </label>
            <input
              id="fibcpugpu-colab-n"
              type="text"
              className="input mono-num"
              value={colabN}
              onChange={(e) => setColabN(e.target.value)}
            />
          </div>

          {colabTarget === "fibcpugpu:colab:cuda" && (
            <div className="form-field">
              <label htmlFor="fibcpugpu-colab-accel" className="form-label">
                Accélérateur GPU
              </label>
              <select
                id="fibcpugpu-colab-accel"
                className="select mono-num"
                value={colabAccel}
                onChange={(e) =>
                  setColabAccel(e.target.value as ColabAccelerator | "auto")
                }
              >
                <option value="T4">T4 (~1.07 CU/h)</option>
                <option value="L4">L4 (~3.09 CU/h)</option>
                <option value="A100">A100 (13.10 CU/h)</option>
                <option value="G4">G4 (~8.90 CU/h)</option>
                <option value="H100">H100 (~18.05 CU/h)</option>
                <option value="auto">auto</option>
              </select>
            </div>
          )}

          {colabTarget === "fibcpugpu:colab:cpu" && (
            <div className="form-field">
              <label htmlFor="fibcpugpu-colab-workers" className="form-label">
                Workers CPU Colab (1..3)
              </label>
              <input
                id="fibcpugpu-colab-workers"
                type="number"
                min={1}
                max={3}
                className="input mono-num"
                value={colabWorkers}
                onChange={(e) => setColabWorkers(Number(e.target.value))}
              />
            </div>
          )}

          {colabTarget === "fibcpugpu:hybrid" && (
            <>
              <div className="form-field">
                <label htmlFor="fibcpugpu-hybrid-gpu" className="form-label">
                  --colab-gpu
                </label>
                <select
                  id="fibcpugpu-hybrid-gpu"
                  className="select mono-num"
                  value={colabHybridGpu}
                  onChange={(e) =>
                    setColabHybridGpu(
                      e.target.value as "none" | "auto" | ColabAccelerator,
                    )
                  }
                >
                  <option value="none">none (CPU seul)</option>
                  <option value="T4">T4 (~1.07 CU/h)</option>
                  <option value="L4">L4 (~3.09 CU/h)</option>
                  <option value="A100">A100 (13.10 CU/h)</option>
                  <option value="G4">G4 (~8.90 CU/h)</option>
                  <option value="H100">H100 (~18.05 CU/h)</option>
                  <option value="auto">auto</option>
                </select>
              </div>
              <div className="form-field">
                <label
                  htmlFor="fibcpugpu-hybrid-cpu-workers"
                  className="form-label"
                >
                  --colab-cpu-workers (0..3)
                </label>
                <input
                  id="fibcpugpu-hybrid-cpu-workers"
                  type="number"
                  min={0}
                  max={3}
                  className="input mono-num"
                  value={colabCpuWorkers}
                  onChange={(e) => setColabCpuWorkers(Number(e.target.value))}
                />
              </div>
            </>
          )}

          <div className="form-field">
            <label htmlFor="fibcpugpu-colab-max-cu" className="form-label">
              Plafond --max-cu
            </label>
            <input
              id="fibcpugpu-colab-max-cu"
              type="text"
              className="input mono-num"
              value={colabMaxCu}
              onChange={(e) => setColabMaxCu(e.target.value)}
            />
          </div>

          <div className="form-field">
            <label htmlFor="fibcpugpu-colab-session" className="form-label">
              Session Colab (--session)
            </label>
            <input
              id="fibcpugpu-colab-session"
              type="text"
              className="input mono-num"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              placeholder="optionnel"
              value={colabSession}
              onChange={(e) => setColabSession(e.target.value)}
            />
          </div>
        </div>

        <div className="row">
          <label
            className={`check-pill${colabHighMemDisabled ? " text-muted" : ""}`}
            title={
              colabHighMemDisabled
                ? `--high-mem désactivé sur ${resolvedColabAccel}`
                : undefined
            }
          >
            <input
              type="checkbox"
              disabled={colabHighMemDisabled}
              checked={!colabHighMemDisabled && colabHighMem}
              onChange={(e) => setColabHighMem(e.target.checked)}
            />
            <span>--high-mem (0.26 CU/h sur CPU)</span>
          </label>

          <label className="check-pill">
            <input
              type="checkbox"
              checked={colabKeep}
              onChange={(e) => setColabKeep(e.target.checked)}
            />
            <span>--keep</span>
          </label>

          <label
            className={`check-pill${colabRemoteBuildDisabled ? " text-muted" : ""}`}
          >
            <input
              type="checkbox"
              disabled={colabRemoteBuildDisabled}
              checked={!colabRemoteBuildDisabled && colabRemoteBuild}
              onChange={(e) => setColabRemoteBuild(e.target.checked)}
            />
            <span>--remote-build</span>
          </label>

          <label className="check-pill">
            <input
              type="checkbox"
              checked={colabAllowWanExport}
              onChange={(e) => setColabAllowWanExport(e.target.checked)}
            />
            <span>--allow-wan-export</span>
          </label>

          <label className="check-pill">
            <input
              type="checkbox"
              checked={colabHardMaxCu}
              onChange={(e) => setColabHardMaxCu(e.target.checked)}
            />
            <span>hard_max_cu</span>
          </label>

          <button
            type="submit"
            className="btn btn--colab"
            disabled={!colabEnabled || submittingAction !== null}
          >
            Lancer FibCPUGPU sur Colab
          </button>
        </div>
      </form>

      <ColabConfirmModal
        open={colabModalOpen}
        title={`Confirmer ${colabTarget} (SEC-CU-01)`}
        target={colabTarget === "fibcpugpu:hybrid" ? "hybrid" : "colab"}
        accelerator={resolvedColabAccel}
        colabGpu={
          colabTarget === "fibcpugpu:hybrid" ? colabHybridGpu : undefined
        }
        colabCpuWorkers={
          colabTarget === "fibcpugpu:hybrid" ? colabCpuWorkers : undefined
        }
        maxCu={Number.isFinite(parsedMaxCu) ? parsedMaxCu : undefined}
        hardMaxCu={colabHardMaxCu}
        estimateText={colabRateLabel}
        overBudget={false}
        budgetOverrideConfirmed={colabBudgetOverride}
        onToggleBudgetOverride={setColabBudgetOverride}
        confirming={submittingAction === "colab"}
        onConfirm={() => void handleConfirmLaunchColab()}
        onClose={() => {
          setColabModalOpen(false);
          setColabBudgetOverride(false);
        }}
      />
    </div>
  );
}

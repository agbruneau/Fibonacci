import type { ViewId } from "../hooks/useKeyboardShortcuts";
import { isColabOrHybridTarget } from "../lib/academicExport";
import type { ConformanceTabId, ExpertTabId } from "../lib/hashRouter";
import type { JobRecord } from "../types/api";
import { useNativeDialog } from "./ModalDialog";
import { StatusBadge } from "./StatusBadge";

export interface JobTargetRoute {
  view: ViewId;
  expertTab?: ExpertTabId;
  conformanceTab?: ConformanceTabId;
}

function isFibCpuGpuColabTarget(id: string): boolean {
  return id.startsWith("fibcpugpu:colab:") || id === "fibcpugpu:hybrid";
}

function jobUsesFibCpuGpuColab(job: JobRecord): boolean {
  if (job.results.some((r) => isFibCpuGpuColabTarget(r.target_id))) {
    return true;
  }
  if (job.request && typeof job.request === "object") {
    const req = job.request as {
      targets?: unknown;
      fibcpugpu?: { colab?: unknown } | null;
    };
    if (
      Array.isArray(req.targets) &&
      req.targets.some(
        (t) => typeof t === "string" && isFibCpuGpuColabTarget(t),
      )
    ) {
      return true;
    }
    if (
      req.fibcpugpu &&
      typeof req.fibcpugpu === "object" &&
      req.fibcpugpu.colab !== undefined &&
      req.fibcpugpu.colab !== null
    ) {
      return true;
    }
  }
  return false;
}

function isFibCpuGpuCalibrateRequest(request: unknown): boolean {
  if (!request || typeof request !== "object") {
    return false;
  }
  const req = request as {
    mode?: unknown;
    spill?: unknown;
    engine?: unknown;
  };
  const hasMode =
    req.mode !== undefined &&
    req.mode !== null &&
    (typeof req.mode !== "string" || req.mode.trim() !== "");
  if (hasMode) {
    return false;
  }
  return req.spill !== undefined || req.engine !== undefined;
}

export function jobUsesColabTarget(job: JobRecord): boolean {
  if (jobUsesFibCpuGpuColab(job)) {
    return true;
  }
  if (job.results.some((r) => isColabOrHybridTarget(r.target_id))) {
    return true;
  }
  if (job.request && typeof job.request === "object") {
    const req = job.request as {
      targets?: unknown;
      fibgpu?: { colab?: unknown } | null;
      fibcpugpu?: { colab?: unknown } | null;
    };
    if (
      Array.isArray(req.targets) &&
      req.targets.some(
        (t) => typeof t === "string" && isColabOrHybridTarget(t),
      )
    ) {
      return true;
    }
    if (
      req.fibgpu &&
      typeof req.fibgpu === "object" &&
      req.fibgpu.colab !== undefined &&
      req.fibgpu.colab !== null
    ) {
      return true;
    }
    if (
      req.fibcpugpu &&
      typeof req.fibcpugpu === "object" &&
      req.fibcpugpu.colab !== undefined &&
      req.fibcpugpu.colab !== null
    ) {
      return true;
    }
  }
  return false;
}

export function resolveRouteForJob(job: JobRecord): JobTargetRoute {
  if (job.extra_kind) {
    switch (job.extra_kind) {
      case "fibpoly_bench":
      case "differentiel":
      case "echelle":
        return { view: "experts", expertTab: "fibpoly" };
      case "fibcpugpu_range":
      case "fibcpugpu_stride":
      case "fibcpugpu_stream":
      case "fibcpugpu_calibrate":
        return { view: "experts", expertTab: "fibcpugpu" };
      case "identities":
        return { view: "conformance", conformanceTab: "identities" };
      case "fibc_verify":
        return { view: "conformance", conformanceTab: "fibc" };
    }
  }

  switch (job.kind) {
    case "bench":
      return { view: "benchmarks" };
    case "run":
      if (jobUsesFibCpuGpuColab(job)) {
        return { view: "experts", expertTab: "fibcpugpu" };
      }
      return jobUsesColabTarget(job)
        ? { view: "experts", expertTab: "fibgpu-colab" }
        : { view: "studio" };
    case "build":
      return { view: "dashboard" };
    case "calibrate":
      return isFibCpuGpuCalibrateRequest(job.request)
        ? { view: "experts", expertTab: "fibcpugpu" }
        : { view: "experts", expertTab: "fibcpu" };
    case "range":
    case "stride":
    case "stream":
      return { view: "experts", expertTab: "fibcpugpu" };
    case "differentiel":
    case "echelle":
      return { view: "experts", expertTab: "fibpoly" };
    case "suite":
      return { view: "conformance", conformanceTab: "suites" };
    case "identities":
      return { view: "conformance", conformanceTab: "identities" };
    case "verify":
      return { view: "conformance", conformanceTab: "fibc" };
    default:
      return { view: "studio" };
  }
}

export interface JobsDrawerProps {
  open: boolean;
  jobs: readonly JobRecord[];
  activeJobId: string | null;
  onClose: () => void;
  onSelectJob: (jobId: string, job?: JobRecord) => void;
  onCancelJob: (jobId: string) => void;
}

const TERMINAL_STATES = new Set([
  "succeeded",
  "failed",
  "verify_failed",
  "timed_out",
  "canceled",
]);

export function JobsDrawer({
  open,
  jobs,
  activeJobId,
  onClose,
  onSelectJob,
  onCancelJob,
}: JobsDrawerProps) {
  const dialogRef = useNativeDialog(open, onClose);

  if (!open) {
    return null;
  }

  return (
    <dialog
      id="jobs-drawer"
      ref={dialogRef}
      className="drawer-dialog"
      aria-labelledby="jobs-drawer-title"
    >
      <div className="drawer-panel-inner">
        <div className="row justify-between">
          <h2 id="jobs-drawer-title" className="view-title text-md">
            Jobs actifs et récents ({jobs.length})
          </h2>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            aria-label="Fermer la file des jobs"
            onClick={onClose}
          >
            Fermer
          </button>
        </div>

        {jobs.length === 0 ? (
          <p className="text-secondary m-0">
            Aucun job exécuté durant cette session.
          </p>
        ) : (
          <div className="stack">
            {jobs.map((job) => {
              const isTerminal = TERMINAL_STATES.has(job.state);
              const isSelected = job.id === activeJobId;
              const shortId = job.id.slice(0, 12);
              const kindLabel = job.extra_kind ?? job.kind;

              return (
                <div
                  key={job.id}
                  className={`card${isSelected ? " card--selected" : ""}`}
                >
                  <div className="row justify-between">
                    <span className="mono-num text-xs">
                      {shortId} · {kindLabel}
                    </span>
                    <StatusBadge variant={job.state} />
                  </div>
                  <div className="row justify-between">
                    <span className="text-xs text-secondary">
                      {job.results.length} cible(s) ·{" "}
                      {job.total_cu_delta.toFixed(2)} CU
                    </span>
                    <div className="row">
                      <button
                        type="button"
                        className="btn btn--sm"
                        aria-label={`Suivre le job ${shortId}`}
                        onClick={() => onSelectJob(job.id, job)}
                      >
                        Suivre
                      </button>
                      {!isTerminal && (
                        <button
                          type="button"
                          className="btn btn--danger btn--sm"
                          aria-label={`Annuler le job ${shortId}`}
                          onClick={() => onCancelJob(job.id)}
                        >
                          Annuler
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </dialog>
  );
}

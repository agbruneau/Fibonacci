import type { JobRecord } from "../types/api";
import { StatusBadge } from "./StatusBadge";

export interface JobsDrawerProps {
  open: boolean;
  jobs: readonly JobRecord[];
  activeJobId: string | null;
  onClose: () => void;
  onSelectJob: (jobId: string) => void;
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
  if (!open) {
    return null;
  }

  return (
    <div
      className="drawer-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) {
          onClose();
        }
      }}
    >
      <aside
        className="drawer-panel"
        role="dialog"
        aria-modal="true"
        aria-label="File des jobs"
      >
        <div className="row" style={{ justifyContent: "space-between" }}>
          <h2 className="view-title" style={{ fontSize: "1rem" }}>
            Jobs actifs et récents ({jobs.length})
          </h2>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            onClick={onClose}
          >
            Fermer
          </button>
        </div>

        {jobs.length === 0 ? (
          <p style={{ color: "var(--text-secondary)", margin: 0 }}>
            Aucun job exécuté durant cette session.
          </p>
        ) : (
          <div className="stack">
            {jobs.map((job) => {
              const isTerminal = TERMINAL_STATES.has(job.state);
              const isSelected = job.id === activeJobId;
              return (
                <div
                  key={job.id}
                  className="card"
                  style={{
                    borderColor: isSelected
                      ? "var(--accent-cpu)"
                      : "var(--border-subtle)",
                  }}
                >
                  <div className="row" style={{ justifyContent: "space-between" }}>
                    <span className="mono-num" style={{ fontSize: "0.78rem" }}>
                      {job.id.slice(0, 12)} · {job.kind}
                    </span>
                    <StatusBadge variant={job.state} />
                  </div>
                  <div className="row" style={{ justifyContent: "space-between" }}>
                    <span style={{ fontSize: "0.76rem", color: "var(--text-secondary)" }}>
                      {job.results.length} cible(s) · {job.total_cu_delta.toFixed(2)} CU
                    </span>
                    <div className="row">
                      <button
                        type="button"
                        className="btn btn--sm"
                        onClick={() => onSelectJob(job.id)}
                      >
                        Suivre
                      </button>
                      {!isTerminal && (
                        <button
                          type="button"
                          className="btn btn--danger btn--sm"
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
      </aside>
    </div>
  );
}

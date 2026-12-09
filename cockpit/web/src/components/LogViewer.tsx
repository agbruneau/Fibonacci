import type { LogEntry } from "../lib/ringBuffer";
import { StatusBadge } from "./StatusBadge";

export interface LogViewerProps {
  logs: readonly LogEntry[];
  paused: boolean;
  droppedCount?: number;
  isDegraded?: boolean;
  onTogglePause: () => void;
  onClear?: () => void;
  title?: string;
}

export function LogViewer({
  logs,
  paused,
  droppedCount = 0,
  isDegraded = false,
  onTogglePause,
  onClear,
  title = "Journaux temps réel (bornés 10 000 lignes)",
}: LogViewerProps) {
  return (
    <section className="card" aria-label={title}>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <div className="row">
          <h3 className="card-title">{title}</h3>
          <span className="mono-num" style={{ fontSize: "0.75rem", color: "var(--text-muted)" }}>
            {logs.length} ligne(s)
            {droppedCount > 0 ? ` (${droppedCount} élaguées)` : ""}
          </span>
        </div>
        <div className="row">
          <button
            type="button"
            className="btn btn--sm"
            aria-pressed={paused}
            onClick={onTogglePause}
          >
            {paused ? "Reprendre affichage" : "Pause affichage"}
          </button>
          {onClear && (
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={onClear}
            >
              Effacer
            </button>
          )}
        </div>
      </div>

      {isDegraded && (
        <div className="banner banner--warn" role="status">
          <div className="row">
            <StatusBadge variant="stale" label="Reconnexion SSE..." />
            <span>
              Reconnexion SSE... tentative de reprise via Last-Event-ID / job.snapshot.
            </span>
          </div>
        </div>
      )}

      <div className="log-viewer mono-num" role="log" aria-live="off">
        {logs.length === 0 ? (
          <span style={{ color: "var(--text-muted)" }}>
            En attente de lignes de journal...
          </span>
        ) : (
          logs.map((entry) => {
            const levelClass =
              entry.level === "error"
                ? " log-line--error"
                : entry.level === "warn" || entry.level === "warning"
                  ? " log-line--warn"
                  : "";
            return (
              <div key={entry.id} className={`log-line${levelClass}`}>
                {entry.target_id ? `[${entry.target_id}] ` : ""}
                {entry.line}
              </div>
            );
          })
        )}
      </div>
    </section>
  );
}

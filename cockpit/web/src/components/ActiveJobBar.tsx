import { useEffect, useRef, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { useJobStream } from "../hooks/useJobStream";
import { useOptionalNavUi } from "../hooks/useNavUi";
import { formatBytesIEC, formatDurationMs } from "../lib/format";
import type { JobRecord } from "../types/api";
import { LogViewer } from "./LogViewer";
import { StatusBadge } from "./StatusBadge";

const TERMINAL_STATES = new Set([
  "succeeded",
  "failed",
  "verify_failed",
  "timed_out",
  "canceled",
]);

export interface ActiveJobBarProps {
  jobId: string | null;
  onJobCompleted?: (job: JobRecord) => void;
  title?: string;
  defaultLogsExpanded?: boolean;
  connectFn?: typeof connectSseStream;
}

export function ActiveJobBar({
  jobId,
  onJobCompleted,
  title = "Suivi du job actif",
  defaultLogsExpanded = false,
  connectFn,
}: ActiveJobBarProps) {
  const navUi = useOptionalNavUi();
  const stream = useJobStream(jobId, { connectFn });
  const [logsExpanded, setLogsExpanded] = useState(defaultLogsExpanded);
  const [canceling, setCanceling] = useState(false);

  const completedNotifiedRef = useRef<string | null>(null);
  const onJobCompletedRef = useRef(onJobCompleted);
  onJobCompletedRef.current = onJobCompleted;

  useEffect(() => {
    completedNotifiedRef.current = null;
  }, [jobId]);

  useEffect(() => {
    const job = stream.job;
    if (!job || !TERMINAL_STATES.has(job.state)) {
      return;
    }
    if (completedNotifiedRef.current === job.id) {
      return;
    }
    completedNotifiedRef.current = job.id;
    onJobCompletedRef.current?.(job);
  }, [stream.job]);

  if (!jobId) {
    return null;
  }

  const state = stream.job?.state ?? "queued";
  const isTerminal = TERMINAL_STATES.has(state);
  const shortId = jobId.slice(0, 12);
  const progressEntries = Object.values(stream.targetProgress).filter(
    (entry): entry is NonNullable<typeof entry> => entry !== undefined,
  );

  const handleCancel = async () => {
    setCanceling(true);
    try {
      await cockpitApi.cancelJob(jobId);
      navUi?.announcePolite(`Annulation demandée pour ${shortId}.`);
    } catch {
      navUi?.announceAssertive(`Impossible d'annuler le job ${shortId}.`);
    } finally {
      setCanceling(false);
    }
  };

  return (
    <section
      className="card bp-frame active-job-bar"
      aria-label={`${title} ${shortId}`}
    >
      <div className="row justify-between">
        <div className="row">
          <strong className="text-sm">{title}</strong>
          <span className="mono-num text-xs text-secondary">{shortId}</span>
          <StatusBadge variant={state} />
          {stream.queuePosition > 0 && (
            <span className="mono-num text-xs text-muted">
              File #{stream.queuePosition}
            </span>
          )}
          {stream.locksHeld.length > 0 && (
            <span className="mono-num text-xs text-cpu">
              Verrous : {stream.locksHeld.join(", ")}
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
            Journaux ({stream.logs.length})
          </button>
          {!isTerminal && (
            <button
              type="button"
              className="btn btn--danger btn--sm"
              aria-label={`Annuler le job ${shortId}`}
              disabled={canceling}
              onClick={() => void handleCancel()}
            >
              {canceling ? "Annulation..." : "Annuler"}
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
              {prog.frames_validated !== undefined && (
                <span>{prog.frames_validated} trame(s)</span>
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

      {logsExpanded && (
        <LogViewer
          logs={stream.logs}
          paused={stream.paused}
          droppedCount={stream.droppedLogCount}
          isDegraded={stream.isDegraded}
          onTogglePause={() => stream.setPaused(!stream.paused)}
          onClear={stream.clearLogs}
          title={`Journaux — ${shortId}`}
        />
      )}
    </section>
  );
}

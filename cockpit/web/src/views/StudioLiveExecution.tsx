import { LogViewer } from "../components/LogViewer";
import { StatusBadge } from "../components/StatusBadge";
import { GpuSparkline } from "../components/charts/GpuSparkline";
import type { JobStreamState } from "../hooks/useJobStream";
import { formatBytesIEC, formatDurationMs } from "../lib/format";

export interface StudioLiveExecutionProps {
  activeJobId: string | null;
  jobStream: JobStreamState;
  isRunning: boolean;
  logPaused: boolean;
  onToggleLogPause: () => void;
  onCancel: () => void;
}

export function StudioLiveExecution({
  activeJobId,
  jobStream,
  isRunning,
  logPaused,
  onToggleLogPause,
  onCancel,
}: StudioLiveExecutionProps) {
  if (!activeJobId) {
    return null;
  }

  const state = jobStream.job?.state ?? "queued";
  const shortId = activeJobId.slice(0, 12);
  const progressEntries = Object.values(jobStream.targetProgress).filter(
    (entry): entry is NonNullable<typeof entry> => entry !== undefined,
  );

  return (
    <div className="stack">
      <section
        className="card bp-frame active-job-bar"
        aria-label={`Exécution Studio ${shortId}`}
      >
        <div className="row justify-between">
          <div className="row">
            <strong className="text-sm">Suivi d&apos;exécution Studio</strong>
            <span className="mono-num text-xs text-secondary">{shortId}</span>
            <StatusBadge variant={state} />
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

          {isRunning && (
            <button
              type="button"
              className="btn btn--danger btn--sm"
              aria-label={`Annuler le job ${shortId}`}
              onClick={onCancel}
            >
              Annuler
            </button>
          )}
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
      </section>

      {jobStream.gpuSamples.length > 0 && (
        <div className="card">
          <GpuSparkline samples={jobStream.gpuSamples} />
        </div>
      )}

      <LogViewer
        logs={jobStream.logs}
        paused={logPaused}
        droppedCount={jobStream.droppedLogCount}
        isDegraded={jobStream.isDegraded}
        onTogglePause={onToggleLogPause}
        onClear={jobStream.clearLogs}
      />
    </div>
  );
}

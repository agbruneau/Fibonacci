import { useEffect, type ReactElement } from 'react';
import type { JobDTO } from '../types/api';
import type { SSETargetProgressPayload } from '../types/sse';
import { formatDurationMs } from '../lib/bigint';
import { formatJobInputSpec, isStreamingProgressTarget } from '../lib/validators';
import { StatusBadge } from './StatusBadge';

export interface JobsDrawerProps {
  open: boolean;
  jobs: readonly JobDTO[];
  progressMap: Readonly<Record<string, SSETargetProgressPayload>>;
  onClose: () => void;
  onCancelJob: (jobId: string) => void;
  onSelectJob?: (jobId: string) => void;
}

export function JobsDrawer({
  open,
  jobs,
  progressMap,
  onClose,
  onCancelJob,
  onSelectJob,
}: JobsDrawerProps): ReactElement | null {
  useEffect(() => {
    if (!open) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === 'Escape') {
        event.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open, onClose]);

  if (!open) {
    return null;
  }

  return (
    <div
      className="drawer-backdrop"
      role="presentation"
      onClick={(event) => {
        if (event.target === event.currentTarget) {
          onClose();
        }
      }}
    >
      <aside className="drawer-panel" aria-label="Tiroir global des jobs">
        <div className="card-header">
          <div>
            <h2 className="card-title">Jobs actifs et récents</h2>
            <p className="card-subtitle tabular-nums">
              {jobs.length} {jobs.length <= 1 ? 'job suivi en direct' : 'jobs suivis en direct'}
            </p>
          </div>
          <button type="button" className="btn btn-ghost btn-sm" onClick={onClose}>
            Fermer
          </button>
        </div>

        {jobs.length === 0 ? (
          <div className="empty-state">Aucun job en file ou récent pour le moment.</div>
        ) : (
          <div className="flex-col gap-3">
            {jobs.map((job) => {
              const canCancel = job.status === 'queued' || job.status === 'running';
              return (
                <article key={job.job_id} className="drawer-job-card">
                  <div className="flex-between gap-2">
                    <span className="mono text-xs truncate">{job.job_id}</span>
                    <StatusBadge status={job.status} />
                  </div>

                  <div className="flex-between gap-2 text-xs text-secondary tabular-nums">
                    <span className="truncate" title={job.job_kind === 'build' ? 'Build local (0 CU)' : formatJobInputSpec(job, 'label')}>
                      {job.job_kind === 'build'
                        ? 'Build local (0 CU)'
                        : formatJobInputSpec(job, 'label')}
                    </span>
                    <span className="nowrap">{formatDurationMs(job.elapsed_ms)}</span>
                  </div>

                  {job.targets.map((target) => {
                    const progKey = `${job.job_id}:${target.target_id}`;
                    const progress = progressMap[progKey];
                    const streaming = isStreamingProgressTarget(target.target_id);
                    const isRunning = target.status === 'running';
                    return (
                      <div key={target.target_id} className="progress-wrap">
                        <div className="progress-meta">
                          <span className="mono">{target.target_id}</span>
                          <span className="tabular-nums">
                            {isRunning
                              ? progress && streaming
                                ? `${progress.phase} (${progress.percent.toFixed(0)} %)`
                                : 'En cours (indéterminé)'
                              : target.status}
                          </span>
                        </div>
                        {isRunning &&
                          (progress && streaming ? (
                            <progress
                              className="progress-bar"
                              value={Math.max(0, Math.min(100, progress.percent))}
                              max={100}
                              aria-label={`Avancement ${target.target_id}`}
                            />
                          ) : (
                            <progress
                              className="progress-bar"
                              aria-label={`Exécution ${target.target_id} (non granulaire)`}
                            />
                          ))}
                      </div>
                    );
                  })}

                  <div className="flex-row gap-2">
                    {onSelectJob && (
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={() => onSelectJob(job.job_id)}
                      >
                        Inspecter
                      </button>
                    )}
                    {canCancel && (
                      <button
                        type="button"
                        className="btn btn-danger-outline btn-sm"
                        onClick={() => onCancelJob(job.job_id)}
                      >
                        Annuler
                      </button>
                    )}
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </aside>
    </div>
  );
}

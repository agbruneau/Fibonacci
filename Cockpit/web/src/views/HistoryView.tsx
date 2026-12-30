import { useCallback, useEffect, useMemo, useState, type ReactElement } from 'react';
import { LatencyChart, type LatencyBarItem } from '../components/LatencyChart';
import { ProofBadge } from '../components/ProofBadge';
import { StatusBadge } from '../components/StatusBadge';
import { useCockpit } from '../context/CockpitContext';
import { formatDurationMs, parseIndexBigInt, parseUint64 } from '../lib/bigint';
import { jobsToCsv, triggerTextDownload } from '../lib/export';
import { formatJobInputSpec } from '../lib/validators';
import type { HistoryQuery, JobDTO } from '../types/api';

type SortKey = 'date_desc' | 'n_desc' | 'elapsed_asc' | 'elapsed_desc';

function classifyTargetEngine(targetId: string): LatencyBarItem['engineGroup'] {
  if (targetId.startsWith('cpu:')) {
    return 'cpu';
  }
  if (targetId.startsWith('gpu:')) {
    return 'gpu';
  }
  if (targetId.startsWith('colab:')) {
    return 'colab';
  }
  return 'other';
}

function formatHistoryTimestamp(iso: string): string {
  const match = /^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2})/.exec(iso);
  if (match && match[1] && match[2]) {
    return `${match[1]} ${match[2]}`;
  }
  return iso;
}

export function HistoryView(): ReactElement {
  const { api, setActiveJobId, navigate, reportError, announce } = useCockpit();

  const [engineFilter, setEngineFilter] = useState<string>('all');
  const [statusFilter, setStatusFilter] = useState<string>('all');
  const [minN, setMinN] = useState<string>('');
  const [maxN, setMaxN] = useState<string>('');
  const [sortBy, setSortBy] = useState<SortKey>('date_desc');
  const [jobs, setJobs] = useState<JobDTO[]>([]);
  const [total, setTotal] = useState<number>(0);
  const [loading, setLoading] = useState<boolean>(false);

  const buildQuery = useCallback((): HistoryQuery => {
    const query: HistoryQuery = {};
    if (engineFilter !== 'all') {
      query.engine = engineFilter;
    }
    if (statusFilter !== 'all') {
      query.status = statusFilter;
    }
    if (minN.trim()) {
      query.min_n = minN.trim();
    }
    if (maxN.trim()) {
      query.max_n = maxN.trim();
    }
    return query;
  }, [engineFilter, statusFilter, minN, maxN]);

  const rangeFilterError = useMemo(() => {
    const rawMin = minN.trim();
    const rawMax = maxN.trim();
    if (!rawMin && !rawMax) {
      return null;
    }
    const parsedMin = rawMin ? parseIndexBigInt(rawMin) : null;
    if (parsedMin && !parsedMin.ok) {
      return `Indice minimal invalide : ${parsedMin.error}`;
    }
    const parsedMax = rawMax ? parseIndexBigInt(rawMax) : null;
    if (parsedMax && !parsedMax.ok) {
      return `Indice maximal invalide : ${parsedMax.error}`;
    }
    if (parsedMin?.ok && parsedMax?.ok && parsedMin.value > parsedMax.value) {
      return 'Indice N minimal supérieur à l’indice N maximal.';
    }
    return null;
  }, [minN, maxN]);

  const fetchHistory = useCallback(async () => {
    if (rangeFilterError) {
      return;
    }
    setLoading(true);
    try {
      const res = await api.getHistory(buildQuery());
      setJobs(res.jobs ?? []);
      setTotal(res.total ?? (res.jobs ?? []).length);
    } catch (err) {
      reportError(err, "Impossible de charger l'historique des calculs.");
    } finally {
      setLoading(false);
    }
  }, [api, buildQuery, rangeFilterError, reportError]);

  useEffect(() => {
    void fetchHistory();
  }, [fetchHistory]);

  const sortedJobs = useMemo(() => {
    const copy = jobs.slice();
    copy.sort((a, b) => {
      if (sortBy === 'n_desc') {
        const diff = parseUint64(b.n) - parseUint64(a.n);
        return diff > 0n ? 1 : diff < 0n ? -1 : 0;
      }
      if (sortBy === 'elapsed_asc') {
        const diff = parseUint64(a.elapsed_ms) - parseUint64(b.elapsed_ms);
        return diff > 0n ? 1 : diff < 0n ? -1 : 0;
      }
      if (sortBy === 'elapsed_desc') {
        const diff = parseUint64(b.elapsed_ms) - parseUint64(a.elapsed_ms);
        return diff > 0n ? 1 : diff < 0n ? -1 : 0;
      }
      return b.created_at.localeCompare(a.created_at);
    });
    return copy;
  }, [jobs, sortBy]);

  const chartItems = useMemo<LatencyBarItem[]>(
    () =>
      sortedJobs.flatMap((j) =>
        j.targets
          .filter((t) => t.status === 'completed')
          .map((t) => ({
            id: `${j.job_id}:${t.target_id}`,
            label: `${t.target_id} (${formatJobInputSpec(j, 'short')})`,
            engineGroup: classifyTargetEngine(t.target_id),
            elapsedMs: t.elapsed_ms,
          })),
      ),
    [sortedJobs],
  );

  const handleExportJson = (): void => {
    triggerTextDownload(
      'fibcockpit-history.json',
      JSON.stringify({ jobs: sortedJobs, total }, null, 2),
      'application/json;charset=utf-8',
    );
    announce('Historique exporté en JSON (précision uint64 string).');
  };

  const handleExportCsv = async (): Promise<void> => {
    try {
      const csv = await api.getHistoryCsv(buildQuery());
      triggerTextDownload('fibcockpit-history.csv', csv, 'text/csv;charset=utf-8');
      announce('Historique exporté en CSV depuis le serveur.');
    } catch {
      const fallbackCsv = jobsToCsv(sortedJobs);
      triggerTextDownload('fibcockpit-history.csv', fallbackCsv, 'text/csv;charset=utf-8');
      announce('Historique exporté en CSV local.');
    }
  };

  return (
    <div className="flex-col gap-4">
      <header className="view-header">
        <div>
          <h1 className="view-title">Historique des calculs (JSONL)</h1>
          <p className="view-subtitle">
            Jobs mathématiques persistés (<code>job_kind: compute</code>, hors builds locaux) ·{' '}
            <span className="tabular-nums">{total} entrée(s)</span>.
          </p>
        </div>
        <div className="flex-row gap-2 flex-wrap">
          <button type="button" className="btn btn-secondary btn-sm" onClick={handleExportJson}>
            Exporter JSON
          </button>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => void handleExportCsv()}>
            Exporter CSV
          </button>
        </div>
      </header>

      <section className="card" aria-label="Filtres de l'historique">
        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="hist-engine">
              <span>Moteur</span>
            </label>
            <select
              id="hist-engine"
              className="select"
              value={engineFilter}
              onChange={(e) => setEngineFilter(e.target.value)}
            >
              <option value="all">Tous les moteurs</option>
              <option value="cpu">CPU (fibcalc)</option>
              <option value="gpu">GPU (fibtitan)</option>
              <option value="colab">Colab (fibcolab)</option>
            </select>
          </div>
          <div className="field">
            <label className="field-label" htmlFor="hist-status">
              <span>Statut</span>
            </label>
            <select
              id="hist-status"
              className="select"
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
            >
              <option value="all">Tous les statuts</option>
              <option value="completed">Terminés</option>
              <option value="failed">Échecs</option>
              <option value="canceled">Annulés</option>
            </select>
          </div>
          <div className="field">
            <label className="field-label" htmlFor="hist-sort">
              <span>Tri</span>
            </label>
            <select
              id="hist-sort"
              className="select"
              value={sortBy}
              onChange={(e) => setSortBy(e.target.value as SortKey)}
            >
              <option value="date_desc">Plus récents</option>
              <option value="n_desc">Indice N décroissant</option>
              <option value="elapsed_asc">Durée croissante</option>
              <option value="elapsed_desc">Durée décroissante</option>
            </select>
          </div>
        </div>

        <div className="form-grid-2">
          <div className="field">
            <label className="field-label" htmlFor="hist-min-n">
              <span>Indice N minimal</span>
            </label>
            <input
              id="hist-min-n"
              type="text"
              className="input mono tabular-nums"
              value={minN}
              onChange={(e) => setMinN(e.target.value)}
              placeholder="Ex. 1000000"
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="hist-max-n">
              <span>Indice N maximal</span>
            </label>
            <input
              id="hist-max-n"
              type="text"
              className="input mono tabular-nums"
              value={maxN}
              onChange={(e) => setMaxN(e.target.value)}
              placeholder="Ex. 1000000000000"
            />
          </div>
        </div>

        <div className="flex-row gap-2 flex-wrap">
          <button
            type="button"
            className="btn btn-primary btn-sm"
            onClick={() => void fetchHistory()}
            disabled={loading || rangeFilterError !== null}
          >
            {loading ? 'Chargement…' : 'Appliquer les filtres'}
          </button>
          {rangeFilterError && <span className="field-error">{rangeFilterError}</span>}
        </div>
      </section>

      <section className="card" aria-label="Graphique comparatif des latences">
        <div className="card-header">
          <h2 className="card-title">Latences comparées (SVG natif)</h2>
          <div className="flex-row gap-2 text-xs">
            <span className="badge badge-info">CPU</span>
            <span className="badge badge-accent">GPU</span>
            <span className="badge badge-warn">Colab</span>
          </div>
        </div>
        <LatencyChart items={chartItems} />
      </section>

      <section className="card" aria-label="Tableau des calculs persistés">
        {sortedJobs.length === 0 ? (
          <div className="empty-state">Aucun job mathématique ne correspond aux filtres sélectionnés.</div>
        ) : (
          <div className="table-wrap">
            <table className="data-table history-table">
              <thead>
                <tr>
                  <th>Job / Date</th>
                  <th>Entrée / Séq.</th>
                  <th>Cibles</th>
                  <th>Statut</th>
                  <th>Durée</th>
                  <th>sci</th>
                  <th>Preuve</th>
                  <th>Action</th>
                </tr>
              </thead>
              <tbody>
                {sortedJobs.map((job) => {
                  const firstTarget = job.targets[0];
                  const seq = job.sequence ?? firstTarget?.sequence ?? 'fib';
                  const inputSpec = formatJobInputSpec(job, 'plain');
                  return (
                    <tr key={job.job_id}>
                      <td className="mono text-xs tabular-nums">
                        <div className="flex-col">
                          <span className="history-job-id" title={job.job_id}>
                            {job.job_id}
                          </span>
                          <span className="text-muted nowrap">{formatHistoryTimestamp(job.created_at)}</span>
                        </div>
                      </td>
                      <td>
                        <div className="flex-col gap-1">
                          <span className="mono tabular-nums history-spec" title={inputSpec}>
                            {inputSpec}
                          </span>
                          <div className="flex-row gap-1 flex-wrap">
                            <span className="badge badge-info mono">{seq}</span>
                            {firstTarget?.lucas_identity_ok !== undefined && (
                              <StatusBadge
                                status={firstTarget.lucas_identity_ok ? 'ok' : 'failed'}
                                label={firstTarget.lucas_identity_ok ? 'Pell Identity OK' : 'Pell Identity FAIL'}
                              />
                            )}
                          </div>
                        </div>
                      </td>
                      <td className="mono text-xs">{job.targets.map((t) => t.target_id).join(', ')}</td>
                      <td className="nowrap">
                        <StatusBadge status={job.status} />
                      </td>
                      <td className="mono tabular-nums nowrap">{formatDurationMs(job.elapsed_ms)}</td>
                      <td className="mono text-xs tabular-nums">
                        <div className="flex-col">
                          {firstTarget?.sci && (
                            <span>{firstTarget.lucas_sci ? `F:${firstTarget.sci}` : firstTarget.sci}</span>
                          )}
                          {firstTarget?.lucas_sci && (
                            <span>{firstTarget.sci ? `L:${firstTarget.lucas_sci}` : firstTarget.lucas_sci}</span>
                          )}
                          {!firstTarget?.sci && !firstTarget?.lucas_sci && <span>—</span>}
                        </div>
                      </td>
                      <td>
                        <ProofBadge status={firstTarget?.proof_status} />
                      </td>
                      <td>
                        <button
                          type="button"
                          className="btn btn-ghost btn-sm"
                          onClick={() => {
                            setActiveJobId(job.job_id);
                            navigate('studio');
                          }}
                        >
                          Ouvrir
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}

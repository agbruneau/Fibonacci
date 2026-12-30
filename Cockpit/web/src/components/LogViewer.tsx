import { useId, useMemo, useState, type ReactElement } from 'react';
import { copyToClipboard } from '../lib/export';

export interface LogEntry {
  targetId: string;
  stream: 'stdout' | 'stderr';
  line: string;
}

export interface LogViewerProps {
  logs: readonly LogEntry[];
  title?: string;
  onAnnounce?: (message: string) => void;
}

export function LogViewer({ logs, title = 'Journal temps réel (SSE)', onAnnounce }: LogViewerProps): ReactElement {
  const [selectedTarget, setSelectedTarget] = useState<string>('all');
  const [query, setQuery] = useState<string>('');
  const [copied, setCopied] = useState<boolean>(false);
  const targetSelectId = useId();
  const searchInputId = useId();

  const targets = useMemo(() => {
    const unique = new Set<string>();
    for (const entry of logs) {
      unique.add(entry.targetId);
    }
    return Array.from(unique).sort();
  }, [logs]);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return logs.filter((entry) => {
      if (selectedTarget !== 'all' && entry.targetId !== selectedTarget) {
        return false;
      }
      if (needle && !entry.line.toLowerCase().includes(needle) && !entry.targetId.toLowerCase().includes(needle)) {
        return false;
      }
      return true;
    });
  }, [logs, selectedTarget, query]);

  const handleCopy = async (): Promise<void> => {
    const payload = filtered.map((e) => `[${e.targetId}:${e.stream}] ${e.line}`).join('\n');
    const ok = await copyToClipboard(payload);
    setCopied(ok);
    onAnnounce?.(ok ? 'Journaux copiés dans le presse-papiers.' : 'Impossible de copier les journaux.');
    if (ok) {
      setTimeout(() => setCopied(false), 1800);
    }
  };

  return (
    <section className="card log-viewer" aria-label={title}>
      <div className="card-header">
        <h3 className="card-title">{title}</h3>
        <span className="badge badge-muted tabular-nums">
          {filtered.length} / {logs.length} lignes
        </span>
      </div>

      <div className="log-toolbar">
        <label className="sr-only" htmlFor={targetSelectId}>
          Filtrer les journaux par cible
        </label>
        <select
          id={targetSelectId}
          aria-label="Filtrer les journaux par cible"
          className="select"
          value={selectedTarget}
          onChange={(e) => setSelectedTarget(e.target.value)}
        >
          <option value="all">Toutes les cibles ({targets.length})</option>
          {targets.map((t) => (
            <option key={t} value={t}>
              {t}
            </option>
          ))}
        </select>

        <div className="log-toolbar-search">
          <label className="sr-only" htmlFor={searchInputId}>
            Rechercher dans les journaux
          </label>
          <input
            id={searchInputId}
            type="search"
            className="input"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filtrer stdout/stderr…"
          />
        </div>

        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={() => void handleCopy()}
          disabled={filtered.length === 0}
        >
          {copied ? 'Copié' : 'Copier'}
        </button>
      </div>

      {filtered.length === 0 ? (
        <div className="empty-state">Aucune ligne de journal à afficher pour ce filtre.</div>
      ) : (
        <div className="log-console" role="log" aria-live="off" tabIndex={0}>
          {filtered.map((entry, idx) => (
            <div key={`${entry.targetId}-${idx}`} className="log-line">
              <span className="log-target-tag">[{entry.targetId}]</span>
              <span className={entry.stream === 'stderr' ? 'log-stream-stderr' : 'log-stream-stdout'}>
                {entry.line}
              </span>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

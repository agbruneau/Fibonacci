import { useCallback, useEffect, useState } from "react";
import { ApiError, cockpitApi, downloadWithTicket } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { ModalDialog } from "../components/ModalDialog";
import { StatusBadge } from "../components/StatusBadge";
import { useCockpitState } from "../hooks/useCockpitState";
import { formatBytesIEC, formatDurationMs } from "../lib/format";
import type {
  ErrorCode,
  HistoryQuery,
  JobKind,
  JobRecord,
  JobState,
  RunRequest,
  StoragePurgeRequest,
  StorageSummary,
  TargetID,
} from "../types/api";

function isColabRunRecord(job: JobRecord): boolean {
  if (job.total_cu_delta > 0) {
    return true;
  }
  if (
    job.results.some(
      (r) => r.target_id.startsWith("fibgpu:colab:") || r.cu_delta > 0,
    )
  ) {
    return true;
  }
  if (job.request !== null && typeof job.request === "object") {
    const req = job.request as Partial<RunRequest>;
    if (req.fibgpu?.colab !== undefined) {
      return true;
    }
    if (
      Array.isArray(req.targets) &&
      req.targets.some((t) => String(t).startsWith("fibgpu:colab:"))
    ) {
      return true;
    }
  }
  return false;
}

export function HistoryView() {
  const { replayInStudio, openColabReplayPreset, setActiveView, announcePolite } =
    useCockpitState();

  const [kind, setKind] = useState<JobKind | "">("");
  const [target, setTarget] = useState<TargetID | "">("");
  const [status, setStatus] = useState<JobState | "">("");
  const [minN, setMinN] = useState("");
  const [maxN, setMaxN] = useState("");
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");
  const [colabOnly, setColabOnly] = useState(false);

  const [items, setItems] = useState<JobRecord[]>([]);
  const [total, setTotal] = useState(0);
  const [nextCursor, setNextCursor] = useState<string | undefined>(undefined);
  const [cursorHistory, setCursorHistory] = useState<Array<string | undefined>>(
    [],
  );
  const [currentCursor, setCurrentCursor] = useState<string | undefined>(
    undefined,
  );
  const [loading, setLoading] = useState(true);

  const [selectedDetails, setSelectedDetails] = useState<JobRecord | null>(
    null,
  );
  const [compareIds, setCompareIds] = useState<string[]>([]);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const [storage, setStorage] = useState<StorageSummary | null>(null);
  const [purgeScope, setPurgeScope] = useState<
    StoragePurgeRequest["scope"] | null
  >(null);
  const [purging, setPurging] = useState(false);

  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
  } | null>(null);

  const buildQuery = useCallback(
    (cursor?: string): HistoryQuery => ({
      kind: kind || undefined,
      target: target || undefined,
      status: status || undefined,
      min_n: minN.trim() || undefined,
      max_n: maxN.trim() || undefined,
      from: fromDate.trim() || undefined,
      to: toDate.trim() || undefined,
      colab_only: colabOnly || undefined,
      cursor,
      limit: 50,
    }),
    [kind, target, status, minN, maxN, fromDate, toDate, colabOnly],
  );

  const loadHistory = useCallback(
    async (cursor?: string) => {
      setLoading(true);
      setError(null);
      try {
        const res = await cockpitApi.getHistory(buildQuery(cursor));
        setItems(res.items ?? []);
        setTotal(res.total ?? 0);
        setNextCursor(res.next_cursor);
        setCurrentCursor(cursor);
      } catch (err) {
        if (err instanceof ApiError) {
          setError({ code: err.code, message: err.message });
        }
      } finally {
        setLoading(false);
      }
    },
    [buildQuery],
  );

  const loadStorage = useCallback(async () => {
    try {
      const s = await cockpitApi.getStorage();
      setStorage(s);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    void loadHistory(undefined);
    void loadStorage();
  }, [loadHistory, loadStorage]);

  const handleApplyFilters = (e: React.FormEvent) => {
    e.preventDefault();
    setCursorHistory([]);
    void loadHistory(undefined);
  };

  const handleNextPage = () => {
    if (!nextCursor) return;
    setCursorHistory((prev) => [...prev, currentCursor]);
    void loadHistory(nextCursor);
  };

  const handlePrevPage = () => {
    if (cursorHistory.length === 0) return;
    const prev = cursorHistory[cursorHistory.length - 1];
    setCursorHistory((stack) => stack.slice(0, -1));
    void loadHistory(prev);
  };

  const handleOpenDetails = async (jobId: string) => {
    try {
      const full = await cockpitApi.getJob(jobId);
      setSelectedDetails(full);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    }
  };

  const handleToggleCompare = (jobId: string) => {
    setCompareIds((prev) => {
      if (prev.includes(jobId)) {
        return prev.filter((id) => id !== jobId);
      }
      if (prev.length >= 2) {
        return [prev[1]!, jobId];
      }
      return [...prev, jobId];
    });
  };

  const handleExport = async (format: "json" | "csv" | "md") => {
    const q = buildQuery(undefined);
    const params = new URLSearchParams({ format });
    if (q.kind) params.set("kind", q.kind);
    if (q.target) params.set("target", q.target);
    if (q.status) params.set("status", q.status);
    if (q.min_n) params.set("min_n", q.min_n);
    if (q.max_n) params.set("max_n", q.max_n);
    if (q.colab_only) params.set("colab_only", "true");
    await downloadWithTicket(
      `/api/v1/history/export?${params.toString()}`,
      `fibonacci_history.${format}`,
    );
  };

  const handleConfirmPurge = async () => {
    if (!purgeScope) return;
    setPurging(true);
    try {
      const res = await cockpitApi.purgeStorage({ scope: purgeScope });
      setPurgeScope(null);
      announcePolite(
        `Purge ${res.scope} effectuée (${res.deleted_files} fichier(s)).`,
      );
      await loadStorage();
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setPurging(false);
    }
  };

  const handleCopyCli = async (cmd: string, key: string) => {
    try {
      await navigator.clipboard?.writeText(cmd);
    } catch {
      // ignore
    }
    setCopiedId(key);
  };

  const comparedRecords = compareIds
    .map((id) => items.find((j) => j.id === id))
    .filter((j): j is JobRecord => j !== undefined);

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <h1 className="view-title">
            Historique, Journalisation &amp; Stockage local
          </h1>
          <p className="view-subtitle">
            Journal paginé (curseur UUIDv7), comparaison côte à côte, re-run 1-clic et purge contrôlée .cockpit-data/
          </p>
        </div>

        <div className="row">
          <button
            type="button"
            className="btn btn--sm"
            onClick={() => void handleExport("json")}
          >
            Export JSON
          </button>
          <button
            type="button"
            className="btn btn--sm"
            onClick={() => void handleExport("csv")}
          >
            Export CSV
          </button>
          <button
            type="button"
            className="btn btn--sm"
            onClick={() => void handleExport("md")}
          >
            Export Markdown
          </button>
        </div>
      </div>

      {error && <ErrorActionBanner code={error.code} message={error.message} />}

      {/* Filtres */}
      <form
        className="card"
        onSubmit={handleApplyFilters}
        aria-label="Filtres historique"
      >
        <div className="row">
          <select
            className="select"
            aria-label="Filtre kind"
            value={kind}
            onChange={(e) => setKind(e.target.value as JobKind | "")}
          >
            <option value="">Tous types</option>
            <option value="run">run</option>
            <option value="bench">bench</option>
            <option value="suite">suite</option>
            <option value="build">build</option>
            <option value="verify">verify</option>
          </select>

          <select
            className="select"
            aria-label="Filtre target"
            value={target}
            onChange={(e) => setTarget(e.target.value as TargetID | "")}
          >
            <option value="">Toutes cibles</option>
            <option value="fibcpu:fast">fibcpu:fast</option>
            <option value="poly:rust">poly:rust</option>
            <option value="poly:go">poly:go</option>
            <option value="fibgpu:cpu-flint">fibgpu:cpu-flint</option>
            <option value="fibgpu:cuda-ntt">fibgpu:cuda-ntt</option>
            <option value="fibgpu:colab:cpu-flint">fibgpu:colab:cpu-flint</option>
            <option value="fibgpu:colab:cuda-ntt">fibgpu:colab:cuda-ntt</option>
            <option value="fibgpu:colab:cuda-cufft">fibgpu:colab:cuda-cufft</option>
          </select>

          <select
            className="select"
            aria-label="Filtre status"
            value={status}
            onChange={(e) => setStatus(e.target.value as JobState | "")}
          >
            <option value="">Tous statuts</option>
            <option value="succeeded">succeeded</option>
            <option value="failed">failed</option>
            <option value="verify_failed">verify_failed</option>
            <option value="canceled">canceled</option>
          </select>

          <input
            type="text"
            className="input mono-num"
            aria-label="Filtre min_n"
            placeholder="min_n"
            style={{ width: "110px" }}
            value={minN}
            onChange={(e) => setMinN(e.target.value)}
          />
          <input
            type="text"
            className="input mono-num"
            aria-label="Filtre max_n"
            placeholder="max_n"
            style={{ width: "110px" }}
            value={maxN}
            onChange={(e) => setMaxN(e.target.value)}
          />
          <input
            type="date"
            className="input"
            aria-label="Date début"
            value={fromDate}
            onChange={(e) => setFromDate(e.target.value)}
          />
          <input
            type="date"
            className="input"
            aria-label="Date fin"
            value={toDate}
            onChange={(e) => setToDate(e.target.value)}
          />

          <label className="row" style={{ cursor: "pointer" }}>
            <input
              type="checkbox"
              checked={colabOnly}
              onChange={(e) => setColabOnly(e.target.checked)}
            />
            <span>Colab uniquement</span>
          </label>

          <button type="submit" className="btn btn--primary btn--sm">
            Filtrer
          </button>
        </div>
      </form>

      {/* Tableau paginé */}
      <section className="card" aria-label="Journal des exécutions">
        <div className="row" style={{ justifyContent: "space-between" }}>
          <h2 className="card-title">Exécutions ({total})</h2>
          <div className="row">
            <button
              type="button"
              className="btn btn--sm"
              disabled={cursorHistory.length === 0}
              onClick={handlePrevPage}
            >
              Page précédente
            </button>
            <button
              type="button"
              className="btn btn--sm"
              disabled={!nextCursor}
              onClick={handleNextPage}
            >
              Page suivante
            </button>
          </div>
        </div>

        {loading ? (
          <div className="skeleton" />
        ) : items.length === 0 ? (
          <div className="stack">
            <p style={{ color: "var(--text-secondary)", margin: 0 }}>
              Aucune entrée dans runs.jsonl pour ces filtres.
            </p>
            <div>
              <button
                type="button"
                className="btn btn--primary btn--sm"
                onClick={() => setActiveView("studio")}
              >
                Lancer un duel 100M
              </button>
            </div>
          </div>
        ) : (
          <table className="data-table">
            <thead>
              <tr>
                <th>Comparer</th>
                <th>Job ID</th>
                <th>Type</th>
                <th>Statut</th>
                <th>Cibles</th>
                <th>CU</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {items.map((job) => (
                <tr key={job.id}>
                  <td>
                    <input
                      type="checkbox"
                      aria-label={`Comparer ${job.id}`}
                      checked={compareIds.includes(job.id)}
                      onChange={() => handleToggleCompare(job.id)}
                    />
                  </td>
                  <td className="mono-num">{job.id}</td>
                  <td className="mono-num">{job.kind}</td>
                  <td>
                    <StatusBadge variant={job.state} />
                  </td>
                  <td className="mono-num">
                    {job.results.map((r) => r.target_id).join(", ") || "—"}
                  </td>
                  <td className="mono-num">
                    {job.total_cu_delta.toFixed(2)} CU
                  </td>
                  <td>
                    <div className="row">
                      <button
                        type="button"
                        className="btn btn--sm"
                        onClick={() => void handleOpenDetails(job.id)}
                      >
                        Détails &amp; logs
                      </button>
                      {job.kind === "run" &&
                        job.request !== null &&
                        typeof job.request === "object" &&
                        (isColabRunRecord(job) ? (
                          <button
                            type="button"
                            className="btn btn--primary btn--sm"
                            onClick={() =>
                              openColabReplayPreset(
                                job.request as Partial<RunRequest>,
                              )
                            }
                          >
                            Ouvrir dans FibGPU Colab
                          </button>
                        ) : (
                          <button
                            type="button"
                            className="btn btn--primary btn--sm"
                            onClick={() =>
                              replayInStudio(job.request as Partial<RunRequest>)
                            }
                          >
                            Rejouer dans le Studio
                          </button>
                        ))}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {/* Comparaison côte à côte de 2 entrées */}
      {comparedRecords.length === 2 && (
        <section className="card" aria-label="Comparaison côte à côte">
          <h2 className="card-title">Comparaison côte à côte</h2>
          <div className="grid-2">
            {comparedRecords.map((rec) => (
              <div key={`cmp-${rec.id}`} className="card">
                <div className="row" style={{ justifyContent: "space-between" }}>
                  <strong className="mono-num">{rec.id}</strong>
                  <StatusBadge variant={rec.state} />
                </div>
                {rec.results.map((r) => {
                  const copyKey = `${rec.id}-${r.target_id}`;
                  return (
                    <div
                      key={copyKey}
                      className="stack mono-num"
                      style={{ fontSize: "0.78rem", gap: "4px" }}
                    >
                      <div>
                        <strong>{r.target_id}</strong> · compute :{" "}
                        {formatDurationMs(r.compute_ms)} · wall :{" "}
                        {formatDurationMs(r.wall_ms)}
                      </div>
                      <div className="row">
                        <code>{r.command_preview}</code>
                        <button
                          type="button"
                          className="btn btn--sm btn--ghost"
                          onClick={() =>
                            void handleCopyCli(r.command_preview, copyKey)
                          }
                        >
                          {copiedId === copyKey
                            ? "Copié"
                            : "Copier la commande CLI"}
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Détails & logs archivés */}
      {selectedDetails && (
        <section className="card" aria-label="Détails du job archivé">
          <div className="row" style={{ justifyContent: "space-between" }}>
            <h2 className="card-title">
              Détails archivés — {selectedDetails.id}
            </h2>
            <button
              type="button"
              className="btn btn--sm btn--ghost"
              onClick={() => setSelectedDetails(null)}
            >
              Fermer
            </button>
          </div>
          <pre className="log-viewer" style={{ margin: 0 }}>
            {JSON.stringify(selectedDetails.results, null, 2)}
          </pre>
        </section>
      )}

      {/* Stockage .cockpit-data/ & purges */}
      {storage && (
        <section className="card" aria-label="Occupation disque .cockpit-data/">
          <h2 className="card-title">
            <span>Stockage .cockpit-data/</span>
            <span className="mono-num" style={{ fontSize: "0.8rem" }}>
              {formatBytesIEC(storage.total_bytes)} /{" "}
              {formatBytesIEC(storage.quota_bytes)}
            </span>
          </h2>
          <table className="data-table">
            <thead>
              <tr>
                <th>Répertoire</th>
                <th>Fichiers</th>
                <th>Taille</th>
                <th>Purge</th>
              </tr>
            </thead>
            <tbody>
              {storage.buckets.map((bucket) => {
                const purgeable =
                  bucket.name === "exports" ||
                  bucket.name === "profiles" ||
                  bucket.name === "logs" ||
                  bucket.name === "reports";
                return (
                  <tr key={bucket.name}>
                    <td className="mono-num">{bucket.name}</td>
                    <td className="mono-num">{bucket.file_count}</td>
                    <td className="mono-num">{formatBytesIEC(bucket.bytes)}</td>
                    <td>
                      {purgeable ? (
                        <button
                          type="button"
                          className="btn btn--danger btn--sm"
                          onClick={() =>
                            setPurgeScope(
                              bucket.name as StoragePurgeRequest["scope"],
                            )
                          }
                        >
                          Purger {bucket.name}
                        </button>
                      ) : (
                        "—"
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </section>
      )}

      <ModalDialog
        open={purgeScope !== null}
        title={`Confirmer la purge de ${purgeScope ?? ""}`}
        onClose={() => setPurgeScope(null)}
        footer={
          <>
            <button
              type="button"
              className="btn btn--ghost"
              onClick={() => setPurgeScope(null)}
            >
              Annuler
            </button>
            <button
              type="button"
              className="btn btn--danger"
              disabled={purging}
              onClick={() => void handleConfirmPurge()}
            >
              Confirmer la purge
            </button>
          </>
        }
      >
        <p style={{ margin: 0 }}>
          Supprimer les fichiers confinés de{" "}
          <code>.cockpit-data/{purgeScope}/</code> ?
        </p>
      </ModalDialog>
    </div>
  );
}

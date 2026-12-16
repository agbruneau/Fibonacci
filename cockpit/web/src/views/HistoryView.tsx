import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { cockpitApi } from "../api/client";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { LogViewer } from "../components/LogViewer";
import { ModalDialog } from "../components/ModalDialog";
import { StatusBadge } from "../components/StatusBadge";
import { useEnv } from "../hooks/useEnv";
import { useNavUi } from "../hooks/useNavUi";
import { toViewError, type ViewErrorState } from "../lib/errors";
import {
  formatBytesIEC,
  formatDurationMs,
  formatUint64Grouped,
} from "../lib/format";
import type { LogEntry } from "../lib/ringBuffer";
import type {
  HistoryQuery,
  JobKind,
  JobRecord,
  JobState,
  RunRequest,
  StorageBucket,
  StoragePurgeRequest,
  StorageSummary,
  TargetExecutionResult,
  TargetID,
} from "../types/api";

type HistoryKindFilter = JobKind | "fibpoly_bench" | "";

const KIND_OPTIONS: ReadonlyArray<{ value: HistoryKindFilter; label: string }> =
  [
    { value: "", label: "Tous types" },
    { value: "run", label: "run" },
    { value: "build", label: "build" },
    { value: "bench", label: "bench" },
    { value: "fibpoly_bench", label: "fibpoly_bench" },
    { value: "suite", label: "suite" },
    { value: "identities", label: "identities" },
    { value: "calibrate", label: "calibrate" },
    { value: "differentiel", label: "differentiel" },
    { value: "echelle", label: "echelle" },
    { value: "range", label: "range" },
    { value: "stride", label: "stride" },
    { value: "stream", label: "stream" },
    { value: "verify", label: "verify" },
  ];

const ALL_TARGETS: readonly TargetID[] = [
  "fibcpu:fast",
  "fibcpu:matrix",
  "fibcpu:fft",
  "fibcpu:all",
  "fibcpu:gmp",
  "poly:go",
  "poly:rust",
  "poly:ts",
  "poly:py",
  "fibgpu:cpu-flint",
  "fibgpu:cuda-ntt",
  "fibgpu:cuda-cufft",
  "fibcpugpu:cpu",
  "fibcpugpu:cuda",
  "fibgpu:colab:cpu-flint",
  "fibgpu:colab:cuda-ntt",
  "fibgpu:colab:cuda-cufft",
  "fibcpugpu:colab:cpu",
  "fibcpugpu:colab:cuda",
  "fibcpugpu:hybrid",
];

const ALL_STATUSES: readonly JobState[] = [
  "queued",
  "preflight",
  "waiting_lock",
  "running",
  "verifying",
  "canceling",
  "succeeded",
  "failed",
  "verify_failed",
  "timed_out",
  "canceled",
];

function formatTimestamp(iso: string | undefined): string {
  if (!iso) return "—";
  const trimmed = iso.trim();
  const match = trimmed.match(/^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2})/);
  if (match) {
    return `${match[1]} ${match[2]}`;
  }
  return trimmed;
}

function isColabTargetId(id: string): boolean {
  return (
    id.startsWith("fibgpu:colab:") ||
    id.startsWith("fibcpugpu:colab:") ||
    id === "fibcpugpu:hybrid"
  );
}

function isFibCpuGpuColabTargetId(id: string): boolean {
  return id.startsWith("fibcpugpu:colab:") || id === "fibcpugpu:hybrid";
}

function isColabRunRecord(job: JobRecord): boolean {
  if (job.total_cu_delta > 0) {
    return true;
  }
  if (
    job.results.some((r) => isColabTargetId(r.target_id) || r.cu_delta > 0)
  ) {
    return true;
  }
  if (job.request !== null && typeof job.request === "object") {
    const req = job.request as Partial<RunRequest>;
    if (req.fibgpu?.colab !== undefined || req.fibcpugpu?.colab !== undefined) {
      return true;
    }
    if (
      Array.isArray(req.targets) &&
      req.targets.some((t) => isColabTargetId(String(t)))
    ) {
      return true;
    }
  }
  return false;
}

function isFibCpuGpuColabRunRecord(job: JobRecord): boolean {
  if (job.results.some((r) => isFibCpuGpuColabTargetId(r.target_id))) {
    return true;
  }
  if (job.request !== null && typeof job.request === "object") {
    const req = job.request as Partial<RunRequest>;
    const targets = Array.isArray(req.targets) ? req.targets.map(String) : [];
    if (targets.some(isFibCpuGpuColabTargetId)) {
      return true;
    }
    const hasFibGpuColab =
      targets.some((t) => t.startsWith("fibgpu:colab:")) ||
      job.results.some((r) => r.target_id.startsWith("fibgpu:colab:"));
    if (req.fibcpugpu?.colab !== undefined && !hasFibGpuColab) {
      return true;
    }
  }
  return false;
}

export function HistoryView() {
  const { announcePolite, announceAssertive } = useNavUi();
  const { env, launchStudioPreset, replayInStudio, openColabReplayPreset } =
    useEnv();

  const [kind, setKind] = useState<HistoryKindFilter>("");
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
  const [detailsLogsPaused, setDetailsLogsPaused] = useState(false);
  const [compareIds, setCompareIds] = useState<string[]>([]);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const [storage, setStorage] = useState<StorageSummary | null>(null);
  const [purgeScope, setPurgeScope] = useState<
    StoragePurgeRequest["scope"] | null
  >(null);
  const [purging, setPurging] = useState(false);

  const [error, setError] = useState<ViewErrorState | null>(null);

  const didMountRef = useRef(false);
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const detailsPanelRef = useRef<HTMLElement | null>(null);

  const buildQuery = useCallback(
    (cursor?: string): HistoryQuery => {
      const apiKind: JobKind | undefined =
        kind === ""
          ? undefined
          : kind === "fibpoly_bench"
            ? "bench"
            : kind;
      return {
        kind: apiKind,
        target: target || undefined,
        status: status || undefined,
        min_n: minN.trim() || undefined,
        max_n: maxN.trim() || undefined,
        from: fromDate.trim() || undefined,
        to: toDate.trim() || undefined,
        colab_only: colabOnly || undefined,
        cursor,
        limit: 50,
      };
    },
    [kind, target, status, minN, maxN, fromDate, toDate, colabOnly],
  );

  const loadHistory = useCallback(
    async (query: HistoryQuery, cursor?: string) => {
      setLoading(true);
      setError(null);
      try {
        const res = await cockpitApi.getHistory({ ...query, cursor });
        setItems(res.items ?? []);
        setTotal(res.total ?? 0);
        setNextCursor(res.next_cursor);
        setCurrentCursor(cursor);
      } catch (err) {
        const viewErr = toViewError(
          err,
          "ERR_RUNTIME_IO",
          "Impossible de charger l'historique",
        );
        setError(viewErr);
        announceAssertive(viewErr.message);
      } finally {
        setLoading(false);
      }
    },
    [announceAssertive],
  );

  const loadStorage = useCallback(async () => {
    try {
      const s = await cockpitApi.getStorage();
      setStorage(s);
    } catch {
      // ignore storage probe error
    }
  }, []);

  // Chargement initial unique (historique + stockage)
  useEffect(() => {
    void loadHistory({ limit: 50 }, undefined);
    void loadStorage();
  }, [loadHistory, loadStorage]);

  // Debounce 300 ms sur modification des filtres + reset cursorHistory (0 fetch par caractère)
  useEffect(() => {
    if (!didMountRef.current) {
      didMountRef.current = true;
      return;
    }
    if (debounceTimerRef.current !== null) {
      clearTimeout(debounceTimerRef.current);
    }
    const query = buildQuery(undefined);
    debounceTimerRef.current = setTimeout(() => {
      debounceTimerRef.current = null;
      setCursorHistory([]);
      void loadHistory(query, undefined);
    }, 300);

    return () => {
      if (debounceTimerRef.current !== null) {
        clearTimeout(debounceTimerRef.current);
        debounceTimerRef.current = null;
      }
    };
  }, [buildQuery, loadHistory]);

  // Focus et défilement automatiques sur ouverture des détails archivés
  useEffect(() => {
    if (!selectedDetails) {
      return;
    }
    const panel = detailsPanelRef.current;
    if (panel) {
      panel.focus();
      if (typeof panel.scrollIntoView === "function") {
        panel.scrollIntoView({ block: "nearest" });
      }
    }
  }, [selectedDetails]);

  const handleApplyFilters = (e: React.FormEvent) => {
    e.preventDefault();
    if (debounceTimerRef.current !== null) {
      clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    setCursorHistory([]);
    void loadHistory(buildQuery(undefined), undefined);
  };

  const handleNextPage = () => {
    if (!nextCursor) return;
    setCursorHistory((prev) => [...prev, currentCursor]);
    void loadHistory(buildQuery(nextCursor), nextCursor);
  };

  const handlePrevPage = () => {
    if (cursorHistory.length === 0) return;
    const prev = cursorHistory[cursorHistory.length - 1];
    setCursorHistory((stack) => stack.slice(0, -1));
    void loadHistory(buildQuery(prev), prev);
  };

  const handleOpenDetails = useCallback(
    async (jobId: string) => {
      try {
        const full = await cockpitApi.getJob(jobId);
        setSelectedDetails(full);
        setDetailsLogsPaused(false);
      } catch (err) {
        const viewErr = toViewError(
          err,
          "ERR_RUNTIME_IO",
          "Impossible de charger les détails du job",
        );
        setError(viewErr);
        announceAssertive(viewErr.message);
      }
    },
    [announceAssertive],
  );

  const handleToggleCompare = useCallback((jobId: string) => {
    setCompareIds((prev) => {
      if (prev.includes(jobId)) {
        return prev.filter((id) => id !== jobId);
      }
      if (prev.length >= 2) {
        return [prev[1]!, jobId];
      }
      return [...prev, jobId];
    });
  }, []);

  const handleExport = async (format: "json" | "csv" | "md") => {
    try {
      await cockpitApi.exportHistory(
        format,
        buildQuery(undefined),
        `fibonacci_history.${format}`,
      );
    } catch (err) {
      setError(toViewError(err, "ERR_RUNTIME_IO", "Échec de l'export"));
    }
  };

  const handleDownloadJobReport = async (
    jobId: string,
    format: "json" | "md" | "txt",
  ) => {
    try {
      await cockpitApi.downloadJobReport(
        jobId,
        format,
        `${jobId}_report.${format}`,
      );
    } catch (err) {
      setError(
        toViewError(err, "ERR_RUNTIME_IO", "Échec du téléchargement du rapport"),
      );
    }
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
      setError(toViewError(err, "ERR_RUNTIME_IO", "Échec de la purge"));
    } finally {
      setPurging(false);
    }
  };

  const handleCopyCli = async (cmd: string, key: string) => {
    try {
      await navigator.clipboard?.writeText(cmd);
    } catch {
      // ignore clipboard errors
    }
    setCopiedId(key);
  };

  const displayedItems = useMemo(() => {
    if (kind === "fibpoly_bench") {
      return items.filter((job) => job.extra_kind === "fibpoly_bench");
    }
    return items;
  }, [items, kind]);

  const comparedRecords = compareIds
    .map((id) => displayedItems.find((j) => j.id === id))
    .filter((j): j is JobRecord => j !== undefined);

  const archivedLogEntries = useMemo<LogEntry[]>(() => {
    if (!selectedDetails?.logs || selectedDetails.logs.length === 0) {
      return [];
    }
    return selectedDetails.logs.map((entry, idx) => ({
      id: idx + 1,
      target_id: entry.target_id,
      stream: entry.stream === "stdout" ? "stdout" : "stderr",
      line: entry.line,
      level: entry.level,
      timestamp: entry.timestamp,
    }));
  }, [selectedDetails?.logs]);

  const historyColumns = useMemo<readonly DataTableColumn<JobRecord>[]>(
    () => [
      {
        key: "compare",
        header: "Comparer",
        render: (job) => (
          <input
            type="checkbox"
            aria-label={`Comparer ${job.id}`}
            checked={compareIds.includes(job.id)}
            onChange={() => handleToggleCompare(job.id)}
          />
        ),
      },
      {
        key: "created_at",
        header: "Date / Heure",
        cellClassName: "mono-num text-xs",
        render: (job) => formatTimestamp(job.created_at),
      },
      {
        key: "id",
        header: "Job ID",
        isRowHeader: true,
        cellClassName: "mono-num",
        render: (job) => job.id,
      },
      {
        key: "kind",
        header: "Type",
        cellClassName: "mono-num",
        render: (job) =>
          job.extra_kind ? `${job.kind} (${job.extra_kind})` : job.kind,
      },
      {
        key: "state",
        header: "Statut",
        render: (job) => <StatusBadge variant={job.state} />,
      },
      {
        key: "targets",
        header: "Cibles",
        cellClassName: "mono-num text-xs",
        render: (job) => job.results.map((r) => r.target_id).join(", ") || "—",
      },
      {
        key: "cu",
        header: "CU",
        cellClassName: "mono-num",
        render: (job) => `${job.total_cu_delta.toFixed(2)} CU`,
      },
      {
        key: "actions",
        header: "Actions",
        render: (job) => (
          <div className="row">
            <button
              type="button"
              className="btn btn--sm"
              aria-label={`Détails et logs du job ${job.id}`}
              onClick={() => void handleOpenDetails(job.id)}
            >
              Détails &amp; logs
            </button>
            {job.kind === "run" &&
              job.request !== null &&
              typeof job.request === "object" &&
              (isColabRunRecord(job) ? (
                isFibCpuGpuColabRunRecord(job) ? (
                  <button
                    type="button"
                    className="btn btn--colab btn--sm"
                    aria-label={`Ouvrir dans FibCPUGPU — ${job.id}`}
                    onClick={() =>
                      openColabReplayPreset(job.request as Partial<RunRequest>)
                    }
                  >
                    Ouvrir dans FibCPUGPU
                  </button>
                ) : (
                  <button
                    type="button"
                    className="btn btn--colab btn--sm"
                    aria-label={`Ouvrir dans FibGPU Colab — ${job.id}`}
                    onClick={() =>
                      openColabReplayPreset(job.request as Partial<RunRequest>)
                    }
                  >
                    Ouvrir dans FibGPU Colab
                  </button>
                )
              ) : (
                <button
                  type="button"
                  className="btn btn--primary btn--sm"
                  aria-label={`Rejouer dans le Studio — ${job.id}`}
                  onClick={() =>
                    replayInStudio(job.request as Partial<RunRequest>)
                  }
                >
                  Rejouer dans le Studio
                </button>
              ))}
          </div>
        ),
      },
    ],
    [
      compareIds,
      handleOpenDetails,
      handleToggleCompare,
      openColabReplayPreset,
      replayInStudio,
    ],
  );

  const detailsResultColumns = useMemo<
    readonly DataTableColumn<TargetExecutionResult>[]
  >(
    () => [
      {
        key: "target",
        header: "Cible",
        isRowHeader: true,
        cellClassName: "mono-num font-semibold",
        render: (r) => r.target_id,
      },
      {
        key: "status",
        header: "Statut",
        render: (r) => <StatusBadge variant={r.status} />,
      },
      {
        key: "compute",
        header: "compute_ms",
        cellClassName: "mono-num",
        render: (r) => formatDurationMs(r.compute_ms),
      },
      {
        key: "verify",
        header: "verify_ms",
        cellClassName: "mono-num",
        render: (r) => formatDurationMs(r.verify_ms),
      },
      {
        key: "wall",
        header: "wall_ms",
        cellClassName: "mono-num",
        render: (r) => formatDurationMs(r.wall_ms),
      },
      {
        key: "digest",
        header: "bitlen / SHA-256",
        cellClassName: "mono-num text-xs",
        render: (r) => (
          <>
            {r.bitlen ? `${formatUint64Grouped(r.bitlen)} bits` : "—"}
            {r.sha256 ? ` · ${r.sha256.slice(0, 16)}` : ""}
          </>
        ),
      },
      {
        key: "cmd",
        header: "Commande CLI",
        cellClassName: "mono-num text-xs",
        render: (r) => <code>{r.command_preview}</code>,
      },
    ],
    [],
  );

  const storageColumns = useMemo<readonly DataTableColumn<StorageBucket>[]>(
    () => [
      {
        key: "name",
        header: "Répertoire",
        isRowHeader: true,
        cellClassName: "mono-num",
        render: (b) => b.name,
      },
      {
        key: "files",
        header: "Fichiers",
        cellClassName: "mono-num",
        render: (b) => b.file_count,
      },
      {
        key: "size",
        header: "Taille",
        cellClassName: "mono-num",
        render: (b) => formatBytesIEC(b.bytes),
      },
      {
        key: "purge",
        header: "Purge",
        render: (b) => {
          const purgeable =
            b.name === "exports" ||
            b.name === "profiles" ||
            b.name === "logs" ||
            b.name === "reports";
          return purgeable ? (
            <button
              type="button"
              className="btn btn--danger btn--sm"
              onClick={() =>
                setPurgeScope(b.name as StoragePurgeRequest["scope"])
              }
            >
              Purger {b.name}
            </button>
          ) : (
            "—"
          );
        },
      },
    ],
    [],
  );

  const emptyDuelTargets = useMemo<TargetID[]>(() => {
    const base: TargetID[] = ["fibcpu:fast", "poly:rust"];
    if (!env || env.targets.length === 0) {
      return [...base, "fibcpugpu:cpu"];
    }
    const fibCpuGpuCpu = env.targets.find((t) => t.info.id === "fibcpugpu:cpu");
    if (
      fibCpuGpuCpu &&
      fibCpuGpuCpu.info.available &&
      fibCpuGpuCpu.state !== "unavailable" &&
      fibCpuGpuCpu.state !== "missing"
    ) {
      return [...base, "fibcpugpu:cpu"];
    }
    return base;
  }, [env]);

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <span className="bp-section-tag">SEC-06 // HISTORIQUE</span>
          <h1 className="view-title">
            Historique, Journalisation &amp; Stockage local
          </h1>
          <p className="view-subtitle">
            Journal paginé (curseur UUIDv7), comparaison côte à côte, re-run
            1-clic et purge contrôlée .cockpit-data/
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

      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
        />
      )}

      {/* Filtres dans landmark <search> */}
      <search className="card" aria-label="Recherche et filtres historique">
        <form onSubmit={handleApplyFilters} aria-label="Filtres historique">
          <div className="row">
            <div className="form-field">
              <label htmlFor="hist-kind" className="form-label">
                Filtre kind
              </label>
              <select
                id="hist-kind"
                className="select"
                value={kind}
                onChange={(e) => setKind(e.target.value as HistoryKindFilter)}
              >
                {KIND_OPTIONS.map((opt) => (
                  <option key={opt.value || "all"} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>

            <div className="form-field">
              <label htmlFor="hist-target" className="form-label">
                Filtre target
              </label>
              <select
                id="hist-target"
                className="select"
                value={target}
                onChange={(e) => setTarget(e.target.value as TargetID | "")}
              >
                <option value="">Toutes cibles</option>
                {ALL_TARGETS.map((tid) => (
                  <option key={tid} value={tid}>
                    {tid}
                  </option>
                ))}
              </select>
            </div>

            <div className="form-field">
              <label htmlFor="hist-status" className="form-label">
                Filtre status
              </label>
              <select
                id="hist-status"
                className="select"
                value={status}
                onChange={(e) => setStatus(e.target.value as JobState | "")}
              >
                <option value="">Tous statuts</option>
                {ALL_STATUSES.map((st) => (
                  <option key={st} value={st}>
                    {st}
                  </option>
                ))}
              </select>
            </div>

            <div className="form-field">
              <label htmlFor="hist-min-n" className="form-label">
                Filtre min_n
              </label>
              <input
                id="hist-min-n"
                type="text"
                inputMode="numeric"
                size={12}
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                className="input mono-num"
                placeholder="min_n"
                value={minN}
                onChange={(e) => setMinN(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor="hist-max-n" className="form-label">
                Filtre max_n
              </label>
              <input
                id="hist-max-n"
                type="text"
                inputMode="numeric"
                size={12}
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                className="input mono-num"
                placeholder="max_n"
                value={maxN}
                onChange={(e) => setMaxN(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor="hist-from" className="form-label">
                Date début
              </label>
              <input
                id="hist-from"
                type="date"
                className="input"
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
              />
            </div>

            <div className="form-field">
              <label htmlFor="hist-to" className="form-label">
                Date fin
              </label>
              <input
                id="hist-to"
                type="date"
                className="input"
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
              />
            </div>

            <label className="check-pill check-pill--colab">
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
      </search>

      {/* Tableau paginé */}
      <section className="card" aria-label="Journal des exécutions">
        <div className="row justify-between">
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
        ) : displayedItems.length === 0 ? (
          <div className="stack">
            <p className="text-secondary m-0">
              Aucune entrée dans runs.jsonl pour ces filtres.
            </p>
            <div>
              <button
                type="button"
                className="btn btn--primary btn--sm"
                onClick={() =>
                  launchStudioPreset({
                    mode: "single",
                    n: "100000000",
                    targets: emptyDuelTargets,
                    format: "bin",
                  })
                }
              >
                Lancer un duel 100M
              </button>
            </div>
          </div>
        ) : (
          <DataTable
            caption="Journal paginé des exécutions"
            columns={historyColumns}
            rows={displayedItems}
            rowKey={(job) => job.id}
            responsiveStack
          />
        )}
      </section>

      {/* Comparaison côte à côte de 2 entrées */}
      {comparedRecords.length === 2 && (
        <section className="card" aria-label="Comparaison côte à côte">
          <h2 className="card-title">Comparaison côte à côte</h2>
          <div className="grid-2">
            {comparedRecords.map((rec) => (
              <div key={`cmp-${rec.id}`} className="card">
                <div className="row justify-between">
                  <strong className="mono-num">{rec.id}</strong>
                  <StatusBadge variant={rec.state} />
                </div>
                {rec.results.map((r) => {
                  const copyKey = `${rec.id}-${r.target_id}`;
                  return (
                    <div
                      key={copyKey}
                      className="stack gap-1 mono-num text-xs"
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
                          aria-label={`Copier la commande CLI de ${r.target_id} (${rec.id})`}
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

      {/* Panneau structuré Détails & logs archivés */}
      {selectedDetails && (
        <section
          ref={detailsPanelRef}
          tabIndex={-1}
          className="card bp-frame"
          aria-label={`Détails du job archivé ${selectedDetails.id}`}
        >
          <div className="row justify-between">
            <div className="row">
              <h2 className="card-title">
                Détails archivés — {selectedDetails.id}
              </h2>
              <StatusBadge variant={selectedDetails.state} />
              {selectedDetails.parity?.evaluated && (
                <StatusBadge
                  variant={
                    selectedDetails.parity.unanimous
                      ? "parity_ok"
                      : "parity_fail"
                  }
                />
              )}
            </div>
            <div className="row">
              <button
                type="button"
                className="btn btn--sm"
                onClick={() =>
                  void handleDownloadJobReport(selectedDetails.id, "json")
                }
              >
                Rapport JSON
              </button>
              <button
                type="button"
                className="btn btn--sm"
                onClick={() =>
                  void handleDownloadJobReport(selectedDetails.id, "md")
                }
              >
                Rapport Markdown
              </button>
              <button
                type="button"
                className="btn btn--sm"
                onClick={() =>
                  void handleDownloadJobReport(selectedDetails.id, "txt")
                }
              >
                Rapport Texte
              </button>
              <button
                type="button"
                className="btn btn--sm btn--ghost"
                onClick={() => setSelectedDetails(null)}
              >
                Fermer
              </button>
            </div>
          </div>

          <div className="kpi-grid">
            <div className="kpi-tile">
              <span className="kpi-label">Créé le</span>
              <span className="kpi-value text-xs">
                {formatTimestamp(selectedDetails.created_at)}
              </span>
            </div>
            <div className="kpi-tile">
              <span className="kpi-label">Type</span>
              <span className="kpi-value text-xs">
                {selectedDetails.extra_kind
                  ? `${selectedDetails.kind} (${selectedDetails.extra_kind})`
                  : selectedDetails.kind}
              </span>
            </div>
            <div className="kpi-tile">
              <span className="kpi-label">Révision Git</span>
              <span className="kpi-value text-xs">
                {selectedDetails.git_commit
                  ? `${selectedDetails.git_commit.slice(0, 8)}${selectedDetails.git_dirty ? " dirty" : ""}`
                  : "—"}
              </span>
            </div>
            <div className="kpi-tile">
              <span className="kpi-label">CU consommés</span>
              <span className="kpi-value text-xs">
                {selectedDetails.total_cu_delta.toFixed(2)} CU
              </span>
            </div>
          </div>

          {selectedDetails.results.length > 0 && (
            <DataTable
              caption={`Résultats archivés du job ${selectedDetails.id}`}
              columns={detailsResultColumns}
              rows={selectedDetails.results}
              rowKey={(r) => r.target_id}
            />
          )}

          {selectedDetails.extra_result !== undefined && (
            <details className="card">
              <summary className="text-sm font-semibold">
                Résultat expert ({selectedDetails.extra_kind ?? "extra"})
              </summary>
              <pre className="log-viewer log-viewer--compact mt-2">
                {JSON.stringify(selectedDetails.extra_result, null, 2)}
              </pre>
            </details>
          )}

          <LogViewer
            logs={archivedLogEntries}
            paused={detailsLogsPaused}
            onTogglePause={() => setDetailsLogsPaused((prev) => !prev)}
            title={`Journaux archivés — ${selectedDetails.id}`}
          />
        </section>
      )}

      {/* Stockage .cockpit-data/ & purges */}
      {storage && (
        <section
          className="card"
          aria-label="Occupation disque .cockpit-data/"
        >
          <h2 className="card-title">
            <span>Stockage .cockpit-data/</span>
            <span className="mono-num text-xs">
              {formatBytesIEC(storage.total_bytes)} /{" "}
              {formatBytesIEC(storage.quota_bytes)}
            </span>
          </h2>
          {storage.rotation_warning && (
            <div className="banner banner--warn" role="status">
              <span className="text-xs">
                Seuil de rotation de runs.jsonl approché : envisagez une purge
                des journaux ou exports anciens.
              </span>
            </div>
          )}
          <DataTable
            caption="Répartition du stockage confiné .cockpit-data/"
            columns={storageColumns}
            rows={storage.buckets}
            rowKey={(b) => b.name}
            responsiveStack
          />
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
        <p className="m-0">
          Supprimer les fichiers confinés de{" "}
          <code>.cockpit-data/{purgeScope}/</code> ?
        </p>
      </ModalDialog>
    </div>
  );
}

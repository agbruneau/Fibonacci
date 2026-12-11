import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useOptionalNavUi } from "../hooks/useNavUi";
import type { LogEntry } from "../lib/ringBuffer";
import { StatusBadge } from "./StatusBadge";

const ROW_HEIGHT = 22;
const OVERSCAN = 20;
const VIRTUAL_THRESHOLD = 200;
const DEFAULT_VIEWPORT_HEIGHT = 280;

export interface LogViewerProps {
  logs: readonly LogEntry[];
  paused: boolean;
  droppedCount?: number;
  isDegraded?: boolean;
  onTogglePause: () => void;
  onClear?: () => void;
  title?: string;
}

type LevelFilter = "all" | "warn" | "error";

function matchesLevel(entry: LogEntry, level: LevelFilter): boolean {
  if (level === "all") {
    return true;
  }
  const normalized = (entry.level ?? "").toLowerCase();
  if (level === "error") {
    return normalized === "error";
  }
  return (
    normalized === "warn" ||
    normalized === "warning" ||
    normalized === "error"
  );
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
  const navUi = useOptionalNavUi();
  const registerLogViewer = navUi?.registerLogViewer;
  const announcePolite = navUi?.announcePolite;

  const viewportRef = useRef<HTMLDivElement | null>(null);
  const spacerRef = useRef<HTMLDivElement | null>(null);
  const windowRef = useRef<HTMLDivElement | null>(null);

  const [targetFilter, setTargetFilter] = useState<string>("all");
  const [levelFilter, setLevelFilter] = useState<LevelFilter>("all");
  const [query, setQuery] = useState<string>("");
  const [scrollTop, setScrollTop] = useState<number>(0);
  const [followTail, setFollowTail] = useState<boolean>(true);
  const [copyStatus, setCopyStatus] = useState<string>("");

  useEffect(() => {
    if (!registerLogViewer) {
      return;
    }
    return registerLogViewer();
  }, [registerLogViewer]);

  const availableTargets = useMemo(() => {
    const seen = new Set<string>();
    for (let i = 0; i < logs.length; i += 1) {
      const tid = logs[i]?.target_id;
      if (tid) {
        seen.add(tid);
      }
    }
    return Array.from(seen).sort();
  }, [logs]);

  const filteredLogs = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (targetFilter === "all" && levelFilter === "all" && q.length === 0) {
      return logs;
    }
    return logs.filter((entry) => {
      if (targetFilter !== "all" && entry.target_id !== targetFilter) {
        return false;
      }
      if (!matchesLevel(entry, levelFilter)) {
        return false;
      }
      if (q.length > 0) {
        const haystack = `${entry.target_id ?? ""} ${entry.line}`.toLowerCase();
        if (!haystack.includes(q)) {
          return false;
        }
      }
      return true;
    });
  }, [logs, targetFilter, levelFilter, query]);

  const isVirtualized = filteredLogs.length > VIRTUAL_THRESHOLD;
  const viewportHeight =
    viewportRef.current && viewportRef.current.clientHeight > 0
      ? viewportRef.current.clientHeight
      : DEFAULT_VIEWPORT_HEIGHT;
  const visibleRowCount = Math.ceil(viewportHeight / ROW_HEIGHT);
  const startIdx = isVirtualized
    ? Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN)
    : 0;
  const endIdx = isVirtualized
    ? Math.min(filteredLogs.length, startIdx + visibleRowCount + OVERSCAN * 2)
    : filteredLogs.length;

  const visibleEntries = useMemo(
    () => (isVirtualized ? filteredLogs.slice(startIdx, endIdx) : filteredLogs),
    [isVirtualized, filteredLogs, startIdx, endIdx],
  );

  // Unique exception CSSOM autorisée pour la virtualisation (--lv-total-h / --lv-offset-y)
  useLayoutEffect(() => {
    if (!isVirtualized) {
      return;
    }
    spacerRef.current?.style.setProperty(
      "--lv-total-h",
      `${filteredLogs.length * ROW_HEIGHT}px`,
    );
    windowRef.current?.style.setProperty(
      "--lv-offset-y",
      `${startIdx * ROW_HEIGHT}px`,
    );
  }, [isVirtualized, filteredLogs.length, startIdx]);

  // Suivi automatique de la fin (follow-tail) sauf si l'utilisateur a défilé vers le haut
  useEffect(() => {
    if (!followTail || paused) {
      return;
    }
    const el = viewportRef.current;
    if (!el) {
      return;
    }
    const targetTop = isVirtualized
      ? Math.max(0, filteredLogs.length * ROW_HEIGHT - viewportHeight)
      : el.scrollHeight;
    el.scrollTop = targetTop;
    if (isVirtualized) {
      setScrollTop(targetTop);
    }
  }, [filteredLogs.length, followTail, paused, isVirtualized, viewportHeight]);

  const handleScroll = useCallback(() => {
    const el = viewportRef.current;
    if (!el) {
      return;
    }
    const nextTop = el.scrollTop;
    if (isVirtualized) {
      setScrollTop(nextTop);
    }
    const totalHeight = isVirtualized
      ? filteredLogs.length * ROW_HEIGHT
      : el.scrollHeight;
    const height = el.clientHeight > 0 ? el.clientHeight : DEFAULT_VIEWPORT_HEIGHT;
    const distanceFromBottom = totalHeight - nextTop - height;
    const nearBottom = distanceFromBottom <= ROW_HEIGHT * 2;
    setFollowTail(nearBottom);
  }, [isVirtualized, filteredLogs.length]);

  const scrollToBottom = useCallback(() => {
    setFollowTail(true);
    const el = viewportRef.current;
    if (!el) {
      return;
    }
    const targetTop = isVirtualized
      ? Math.max(0, filteredLogs.length * ROW_HEIGHT - viewportHeight)
      : el.scrollHeight;
    el.scrollTop = targetTop;
    if (isVirtualized) {
      setScrollTop(targetTop);
    }
  }, [isVirtualized, filteredLogs.length, viewportHeight]);

  const handleCopy = useCallback(async () => {
    const text = filteredLogs
      .map((entry) =>
        entry.target_id ? `[${entry.target_id}] ${entry.line}` : entry.line,
      )
      .join("\n");
    try {
      await navigator.clipboard?.writeText(text);
      setCopyStatus("Logs copiés");
      announcePolite?.("Journaux copiés dans le presse-papiers.");
    } catch {
      setCopyStatus("Copie indisponible");
    }
  }, [filteredLogs, announcePolite]);

  const renderLine = (entry: LogEntry, flowMode: boolean) => {
    const levelClass =
      entry.level === "error"
        ? " log-line--error"
        : entry.level === "warn" || entry.level === "warning"
          ? " log-line--warn"
          : "";
    return (
      <div
        key={entry.id}
        className={`log-line${flowMode ? " log-line--flow" : ""}${levelClass}`}
      >
        {entry.target_id ? `[${entry.target_id}] ` : ""}
        {entry.line}
      </div>
    );
  };

  return (
    <section className="card" aria-label={title}>
      <div className="row justify-between">
        <div className="row">
          <h3 className="card-title">{title}</h3>
          <span className="mono-num text-xs text-muted">
            {filteredLogs.length} / {logs.length} ligne(s)
            {droppedCount > 0 ? ` (${droppedCount} élaguées)` : ""}
          </span>
          {copyStatus && (
            <span className="text-xs text-emerald" role="status">
              {copyStatus}
            </span>
          )}
        </div>
        <div className="row">
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={filteredLogs.length === 0}
            onClick={() => void handleCopy()}
          >
            Copier
          </button>
          <button
            type="button"
            className="btn btn--sm"
            aria-pressed={paused}
            onClick={onTogglePause}
          >
            Pause logs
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

      <search className="log-viewer-search" aria-label="Filtres de journaux">
        <select
          className="select text-xs"
          aria-label="Filtrer par cible"
          value={targetFilter}
          onChange={(e) => setTargetFilter(e.target.value)}
        >
          <option value="all">Toutes les cibles</option>
          {availableTargets.map((tid) => (
            <option key={tid} value={tid}>
              {tid}
            </option>
          ))}
        </select>

        <select
          className="select text-xs"
          aria-label="Filtrer par niveau"
          value={levelFilter}
          onChange={(e) => setLevelFilter(e.target.value as LevelFilter)}
        >
          <option value="all">Tous les niveaux</option>
          <option value="warn">Avertissements + erreurs</option>
          <option value="error">Erreurs seules</option>
        </select>

        <input
          type="search"
          className="input text-xs flex-1"
          aria-label="Rechercher dans les journaux"
          placeholder="Rechercher dans les journaux..."
          value={query}
          autoCapitalize="none"
          spellCheck={false}
          onChange={(e) => setQuery(e.target.value)}
        />
      </search>

      {isDegraded && (
        <div className="banner banner--warn" role="status">
          <div className="row">
            <StatusBadge variant="stale" label="Reconnexion SSE..." />
            <span>
              Reconnexion SSE... tentative de reprise via Last-Event-ID /
              job.snapshot.
            </span>
          </div>
        </div>
      )}

      <div className="log-viewer-wrap">
        <div
          ref={viewportRef}
          className="log-viewer mono-num"
          role="log"
          aria-live="off"
          tabIndex={0}
          onScroll={handleScroll}
        >
          {filteredLogs.length === 0 ? (
            <span className="text-muted">
              {logs.length === 0
                ? "En attente de lignes de journal..."
                : "Aucune ligne ne correspond au filtre."}
            </span>
          ) : isVirtualized ? (
            <div
              ref={spacerRef}
              className="lv-spacer"
              data-testid="log-viewer-spacer"
            >
              <div
                ref={windowRef}
                className="lv-window"
                data-testid="log-viewer-window"
              >
                {visibleEntries.map((entry) => renderLine(entry, false))}
              </div>
            </div>
          ) : (
            visibleEntries.map((entry) => renderLine(entry, true))
          )}
        </div>

        {!followTail && filteredLogs.length > 0 && (
          <button
            type="button"
            className="btn btn--primary btn--sm log-follow-btn"
            onClick={scrollToBottom}
          >
            Revenir en bas
          </button>
        )}
      </div>
    </section>
  );
}

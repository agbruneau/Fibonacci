import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { useCockpitState } from "../hooks/useCockpitState";
import { formatUint64Grouped } from "../lib/format";
import type {
  ArchitectureDiagramItem,
  ArchitectureDiagnosticItem,
  ArchitectureDocsResponse,
  ErrorCode,
} from "../types/api";

type ArchitectureMode = "portal" | "diagrams" | "diagnostics";

const DIAGRAM_TYPE_LABELS: Record<string, string> = {
  architecture: "Architecture",
  tree: "Arborescence",
  sequence: "Séquence",
  lifecycle: "Cycle de vie",
  dataflow: "Flux de données",
};

function formatCountFr(count: number, singular: string, plural: string): string {
  const formatted = formatUint64Grouped(String(Math.max(0, Math.trunc(count))));
  return `${formatted} ${count > 1 ? plural : singular}`;
}

function normalizeBaseUrl(baseUrl: string | undefined): string {
  const trimmed = (baseUrl ?? "").trim();
  if (!trimmed.startsWith("/") || trimmed.startsWith("//")) {
    return "/architecture-docs/";
  }
  return trimmed.endsWith("/") ? trimmed : `${trimmed}/`;
}

function normalizePortalUrl(
  portalUrl: string | undefined,
  baseUrl: string | undefined,
): string {
  const trimmed = (portalUrl ?? "").trim();
  if (trimmed.startsWith("/") && !trimmed.startsWith("//")) {
    return trimmed;
  }
  return `${normalizeBaseUrl(baseUrl)}index.html`;
}

function buildPortalEmbedUrl(
  portalUrl: string | undefined,
  baseUrl: string | undefined,
): string {
  const standalone = normalizePortalUrl(portalUrl, baseUrl);
  const sep = standalone.includes("?") ? "&" : "?";
  return `${standalone}${sep}embed=1&theme=dark`;
}

function buildArtifactUrl(
  baseUrl: string | undefined,
  relativeFile: string,
): string {
  const base = normalizeBaseUrl(baseUrl);
  const clean = relativeFile.trim().replace(/^\/+/, "");
  if (
    !clean ||
    clean.includes("..") ||
    clean.includes("\\") ||
    /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(clean)
  ) {
    return `${base}index.html`;
  }
  return `${base}${clean}`;
}

export function ArchitectureView() {
  const { announcePolite, announceAssertive } = useCockpitState();

  const [docs, setDocs] = useState<ArchitectureDocsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<{ code: ErrorCode; message: string } | null>(
    null,
  );
  const [mode, setMode] = useState<ArchitectureMode>("portal");
  const [selectedDiagramId, setSelectedDiagramId] = useState<string>("");
  const [selectedDiagnosticId, setSelectedDiagnosticId] = useState<string>("");
  const [fullscreen, setFullscreen] = useState(false);
  const [iframeLoaded, setIframeLoaded] = useState(false);
  const [reloadNonce, setReloadNonce] = useState(0);

  const requestIdRef = useRef(0);

  const loadDocs = useCallback(
    async (isRefresh = false) => {
      const reqId = ++requestIdRef.current;
      if (isRefresh) {
        setRefreshing(true);
      } else {
        setLoading(true);
      }
      setError(null);

      try {
        const res = await cockpitApi.getArchitectureDocs();
        if (reqId !== requestIdRef.current) {
          return;
        }
        setDocs(res);
        if (res.available && res.manifest) {
          const diagrams = res.manifest.diagrams ?? [];
          const diagnostics = res.manifest.diagnostics ?? [];
          setSelectedDiagramId((prev) =>
            diagrams.some((item) => item.id === prev)
              ? prev
              : (diagrams[0]?.id ?? ""),
          );
          setSelectedDiagnosticId((prev) =>
            diagnostics.some((item) => item.id === prev)
              ? prev
              : (diagnostics[0]?.id ?? ""),
          );
        } else {
          setFullscreen(false);
        }
        if (isRefresh) {
          setReloadNonce((prev) => prev + 1);
          announcePolite("Documentation d'architecture actualisée.");
        }
      } catch (err) {
        if (reqId !== requestIdRef.current) {
          return;
        }
        const code: ErrorCode =
          err instanceof ApiError ? err.code : "ERR_RUNTIME_IO";
        const message =
          err instanceof Error
            ? err.message
            : "Impossible de charger le portail d'architecture.";
        setError({ code, message });
        announceAssertive(message);
      } finally {
        if (reqId === requestIdRef.current) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [announceAssertive, announcePolite],
  );

  useEffect(() => {
    void loadDocs(false);
    return () => {
      requestIdRef.current += 1;
    };
  }, [loadDocs]);

  useEffect(() => {
    if (!fullscreen) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setFullscreen(false);
      }
    };
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [fullscreen]);

  const manifest = docs?.available ? docs.manifest : null;
  const diagrams = useMemo<ArchitectureDiagramItem[]>(
    () => manifest?.diagrams ?? [],
    [manifest],
  );
  const diagnostics = useMemo<ArchitectureDiagnosticItem[]>(
    () => manifest?.diagnostics ?? [],
    [manifest],
  );

  const activeDiagram = useMemo<ArchitectureDiagramItem | null>(() => {
    if (diagrams.length === 0) return null;
    return (
      diagrams.find((item) => item.id === selectedDiagramId) ??
      diagrams[0] ??
      null
    );
  }, [diagrams, selectedDiagramId]);

  const activeDiagnostic = useMemo<ArchitectureDiagnosticItem | null>(() => {
    if (diagnostics.length === 0) return null;
    return (
      diagnostics.find((item) => item.id === selectedDiagnosticId) ??
      diagnostics[0] ??
      null
    );
  }, [diagnostics, selectedDiagnosticId]);

  const portalStandaloneUrl = normalizePortalUrl(
    docs?.portal_url,
    docs?.base_url,
  );
  const portalEmbedUrl = buildPortalEmbedUrl(docs?.portal_url, docs?.base_url);

  const { activeIframeUrl, openInNewTabUrl, iframeTitle } = useMemo(() => {
    if (mode === "diagrams" && activeDiagram) {
      const artifactUrl = buildArtifactUrl(docs?.base_url, activeDiagram.file);
      return {
        activeIframeUrl: artifactUrl,
        openInNewTabUrl: artifactUrl,
        iframeTitle: `Diagramme Archify — ${activeDiagram.title}`,
      };
    }
    if (mode === "diagnostics" && activeDiagnostic) {
      const artifactUrl = buildArtifactUrl(
        docs?.base_url,
        activeDiagnostic.file,
      );
      return {
        activeIframeUrl: artifactUrl,
        openInNewTabUrl: artifactUrl,
        iframeTitle: `Diagnostic Code Analysis — ${activeDiagnostic.title}`,
      };
    }
    return {
      activeIframeUrl: portalEmbedUrl,
      openInNewTabUrl: portalStandaloneUrl,
      iframeTitle: manifest?.title ?? "Portail d'architecture Fibonacci",
    };
  }, [
    activeDiagram,
    activeDiagnostic,
    docs?.base_url,
    manifest?.title,
    mode,
    portalEmbedUrl,
    portalStandaloneUrl,
  ]);

  useEffect(() => {
    setIframeLoaded(false);
  }, [activeIframeUrl, reloadNonce]);

  const summary = manifest?.summary;
  const shortRevision = manifest?.revision
    ? manifest.revision.slice(0, 8)
    : "";

  return (
    <div
      className={`arch-view${fullscreen ? " arch-view--fullscreen" : ""}`}
      data-testid="architecture-view"
    >
      <div className="view-header arch-header">
        <div>
          <h1 className="view-title">
            {manifest?.title ?? "Atlas d'architecture — Fibonacci"}
          </h1>
          {!fullscreen && (
            <p className="view-subtitle">
              Portail Archify hors ligne intégré · Diagrammes interactifs et diagnostics Code Analysis
              {shortRevision ? ` · Révision ${shortRevision}` : ""}
              {manifest?.generatedAt ? ` (${manifest.generatedAt})` : ""}
            </p>
          )}
        </div>

        <div className="row">
          <button
            type="button"
            className="btn btn--sm"
            disabled={loading || refreshing}
            onClick={() => {
              void loadDocs(true);
            }}
          >
            {refreshing ? "Actualisation..." : "Actualiser"}
          </button>

          {manifest && (
            <>
              <button
                type="button"
                className={`btn btn--sm${fullscreen ? " btn--primary" : ""}`}
                aria-pressed={fullscreen}
                onClick={() => setFullscreen((prev) => !prev)}
              >
                {fullscreen ? "Quitter le plein écran" : "Plein écran"}
              </button>

              <a
                className="btn btn--sm"
                href={openInNewTabUrl}
                target="_blank"
                rel="noopener noreferrer"
              >
                Ouvrir dans un nouvel onglet
              </a>
            </>
          )}
        </div>
      </div>

      {error && (
        <div className="stack">
          <ErrorActionBanner code={error.code} message={error.message} />
          <div className="row">
            <button
              type="button"
              className="btn btn--sm btn--primary"
              onClick={() => {
                void loadDocs(false);
              }}
            >
              Réessayer
            </button>
          </div>
        </div>
      )}

      {loading && !docs && !error && (
        <section
          className="card"
          aria-label="Chargement de la documentation d'architecture"
          data-testid="arch-loading"
        >
          <div className="grid-3">
            <div className="skeleton" />
            <div className="skeleton" />
            <div className="skeleton" />
          </div>
          <div className="skeleton arch-skeleton-viewer" />
        </section>
      )}

      {!loading && !error && docs && (!docs.available || !manifest) && (
        <section
          className="banner banner--warn"
          role="status"
          data-testid="arch-unavailable"
        >
          <div className="arch-controls-bar">
            <div className="row">
              <StatusBadge variant="unavailable" label="Portail absent" />
              <strong>
                Le portail d&apos;architecture hors ligne n&apos;est pas disponible.
              </strong>
            </div>
            <button
              type="button"
              className="btn btn--sm"
              disabled={refreshing}
              onClick={() => {
                void loadDocs(true);
              }}
            >
              Vérifier à nouveau
            </button>
          </div>
          <p className="arch-meta-desc">
            Vérifiez la présence du dossier <code className="mono-num">architecture/atlas/</code>{" "}
            et de son fichier <code className="mono-num">manifest.json</code> dans le dépôt.
          </p>
        </section>
      )}

      {manifest && (
        <>
          <section
            className="card arch-controls"
            aria-label="Navigation et indicateurs d'architecture"
          >
            <div className="arch-controls-bar">
              <div
                className="row"
                role="tablist"
                aria-label="Mode de consultation"
              >
                <button
                  type="button"
                  role="tab"
                  aria-selected={mode === "portal"}
                  className={`btn btn--sm${mode === "portal" ? " btn--primary" : ""}`}
                  onClick={() => setMode("portal")}
                >
                  Portail complet
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={mode === "diagrams"}
                  disabled={diagrams.length === 0}
                  className={`btn btn--sm${mode === "diagrams" ? " btn--primary" : ""}`}
                  onClick={() => setMode("diagrams")}
                >
                  Diagrammes Archify ({diagrams.length})
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={mode === "diagnostics"}
                  disabled={diagnostics.length === 0}
                  className={`btn btn--sm${mode === "diagnostics" ? " btn--primary" : ""}`}
                  onClick={() => setMode("diagnostics")}
                >
                  Diagnostics Code Analysis ({diagnostics.length})
                </button>
              </div>

              {summary && !fullscreen && (
                <div className="row" aria-label="Indicateurs clés de l'atlas">
                  <StatusBadge
                    variant="cpu"
                    label={formatCountFr(
                      summary.diagramsCount,
                      "diagramme",
                      "diagrammes",
                    )}
                  />
                  <StatusBadge
                    variant="gpu"
                    label={formatCountFr(
                      summary.diagnosticsCount,
                      "diagnostic",
                      "diagnostics",
                    )}
                  />
                  <StatusBadge
                    variant="ready"
                    label={formatCountFr(
                      summary.verifiedCitations,
                      "citation vérifiée",
                      "citations vérifiées",
                    )}
                  />
                  <StatusBadge
                    variant={
                      summary.errors === 0 && summary.cycles === 0
                        ? "ready"
                        : "failed"
                    }
                    label={`${formatCountFr(summary.errors, "erreur", "erreurs")} · ${formatCountFr(summary.cycles, "cycle", "cycles")}`}
                  />
                </div>
              )}
            </div>

            {mode === "diagrams" && diagrams.length > 0 && (
              <div
                className="arch-pills"
                role="tablist"
                aria-label="Diagrammes Archify"
              >
                {diagrams.map((diagram) => {
                  const selected = diagram.id === activeDiagram?.id;
                  return (
                    <button
                      key={diagram.id}
                      type="button"
                      role="tab"
                      aria-selected={selected}
                      className={`btn btn--sm${selected ? " btn--primary" : " btn--ghost"}`}
                      onClick={() => setSelectedDiagramId(diagram.id)}
                    >
                      <span>{diagram.title}</span>
                      <span className="arch-pill-meta">
                        {diagram.citations} réf.
                      </span>
                    </button>
                  );
                })}
              </div>
            )}

            {mode === "diagnostics" && diagnostics.length > 0 && (
              <div
                className="arch-pills"
                role="tablist"
                aria-label="Diagnostics Code Analysis"
              >
                {diagnostics.map((diag) => {
                  const selected = diag.id === activeDiagnostic?.id;
                  return (
                    <button
                      key={diag.id}
                      type="button"
                      role="tab"
                      aria-selected={selected}
                      className={`btn btn--sm${selected ? " btn--primary" : " btn--ghost"}`}
                      onClick={() => setSelectedDiagnosticId(diag.id)}
                    >
                      <span>{diag.scope || diag.title}</span>
                      <span className="arch-pill-meta">{diag.language}</span>
                    </button>
                  );
                })}
              </div>
            )}
          </section>

          {!fullscreen && (
            <section
              className="arch-meta-strip"
              aria-label="Métadonnées du document actif"
              data-testid="arch-meta-strip"
            >
              {mode === "portal" && summary && (
                <div className="arch-controls-bar">
                  <p className="arch-meta-desc">
                    Vue unifiée du portail hors ligne : navigation interactive, recherche instantanée, tableau de santé statique et accès aux documents SAD.
                  </p>
                  <div className="row">
                    <span className="arch-highlight-chip mono-num">
                      {formatCountFr(
                        summary.analyzedFiles,
                        "fichier analysé",
                        "fichiers analysés",
                      )}
                    </span>
                    {manifest.sadDocuments && manifest.sadDocuments.length > 0 && (
                      <span className="arch-highlight-chip mono-num">
                        {formatCountFr(
                          manifest.sadDocuments.length,
                          "document SAD",
                          "documents SAD",
                        )}
                      </span>
                    )}
                    {shortRevision && (
                      <span className="arch-highlight-chip mono-num">
                        HEAD {shortRevision}
                      </span>
                    )}
                  </div>
                </div>
              )}

              {mode === "diagrams" && activeDiagram && (
                <>
                  <div className="arch-controls-bar">
                    <div className="row">
                      <StatusBadge
                        variant="cpu"
                        label={
                          DIAGRAM_TYPE_LABELS[activeDiagram.type] ??
                          activeDiagram.type
                        }
                      />
                      <strong>{activeDiagram.title}</strong>
                    </div>
                    <StatusBadge
                      variant="ready"
                      label={formatCountFr(
                        activeDiagram.citations,
                        "citation vérifiée",
                        "citations vérifiées",
                      )}
                    />
                  </div>
                  <p className="arch-meta-desc">{activeDiagram.description}</p>
                  {activeDiagram.highlights &&
                    activeDiagram.highlights.length > 0 && (
                      <div className="row">
                        {activeDiagram.highlights.map((hl, idx) => (
                          <span
                            key={`${activeDiagram.id}-hl-${idx}`}
                            className="arch-highlight-chip"
                          >
                            {hl}
                          </span>
                        ))}
                      </div>
                    )}
                </>
              )}

              {mode === "diagnostics" && activeDiagnostic && (
                <>
                  <div className="arch-controls-bar">
                    <div className="row">
                      <StatusBadge
                        variant="gpu"
                        label={`${activeDiagnostic.scope} · ${activeDiagnostic.language}`}
                      />
                      <strong>{activeDiagnostic.title}</strong>
                    </div>
                    <div className="row">
                      <span className="arch-highlight-chip mono-num">
                        {formatCountFr(
                          activeDiagnostic.analyzedFiles,
                          "fichier",
                          "fichiers",
                        )}{" "}
                        · {activeDiagnostic.modules} modules ·{" "}
                        {activeDiagnostic.edges} arêtes
                      </span>
                      <StatusBadge
                        variant={
                          activeDiagnostic.findings.error > 0
                            ? "failed"
                            : activeDiagnostic.findings.warning > 0
                              ? "stale"
                              : "ready"
                        }
                        label={`${activeDiagnostic.findings.error} err. · ${activeDiagnostic.findings.warning} avert. · ${activeDiagnostic.findings.info} info`}
                      />
                    </div>
                  </div>
                  <p className="arch-meta-desc">
                    {activeDiagnostic.description}
                    {activeDiagnostic.topLead
                      ? ` — Piste principale : ${activeDiagnostic.topLead}`
                      : ""}
                  </p>
                </>
              )}
            </section>
          )}

          <div className="arch-viewer-shell" role="tabpanel">
            {!iframeLoaded && (
              <div className="arch-viewer-loading">
                <StatusBadge variant="running" label="Chargement..." />
              </div>
            )}
            <iframe
              key={reloadNonce}
              className="arch-iframe"
              title={iframeTitle}
              src={activeIframeUrl}
              onLoad={() => setIframeLoaded(true)}
            />
          </div>
        </>
      )}
    </div>
  );
}

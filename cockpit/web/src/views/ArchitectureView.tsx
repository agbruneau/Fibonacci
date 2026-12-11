import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { cockpitApi } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { TabList, type TabItem } from "../components/TabList";
import { useNavUi } from "../hooks/useNavUi";
import { toViewError, type ViewErrorState } from "../lib/errors";
import { formatUint64Grouped } from "../lib/format";
import type { ArchitectureMode } from "../lib/hashRouter";
import type {
  ArchitectureDiagramItem,
  ArchitectureDiagnosticItem,
  ArchitectureDocsResponse,
  CockpitTheme,
} from "../types/api";

const THEME_SYNC_TYPE = "fibonacci:theme-sync";
const THEME_SYNC_VERSION = 1;

const DIAGRAM_TYPE_LABELS: Record<string, string> = {
  architecture: "Architecture",
  tree: "Arborescence",
  sequence: "Séquence",
  lifecycle: "Cycle de vie",
  dataflow: "Flux de données",
};

interface ThemeSyncMessage {
  type: typeof THEME_SYNC_TYPE;
  version: typeof THEME_SYNC_VERSION;
  theme: CockpitTheme;
  contrast: "normal" | "high";
  present?: boolean;
}

function formatCountFr(
  count: number,
  singular: string,
  plural: string,
): string {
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
  theme: CockpitTheme,
): string {
  const standalone = normalizePortalUrl(portalUrl, baseUrl);
  const sep = standalone.includes("?") ? "&" : "?";
  return `${standalone}${sep}embed=1&theme=${theme === "high-contrast" ? "high-contrast" : "dark"}`;
}

function buildArtifactBaseUrl(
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

function isPresentableDiagnostic(diag: ArchitectureDiagnosticItem | null): boolean {
  if (!diag) return false;
  return (
    diag.id === "root-ts" ||
    diag.file.toLowerCase().includes("analysis-root-ts")
  );
}

function buildArtifactEmbedUrl(
  baseUrl: string | undefined,
  relativeFile: string,
  theme: CockpitTheme,
  present: boolean,
): string {
  const standalone = buildArtifactBaseUrl(baseUrl, relativeFile);
  const sep = standalone.includes("?") ? "&" : "?";
  const contrast = theme === "high-contrast" ? "high" : "normal";
  return `${standalone}${sep}theme=dark&contrast=${contrast}${present ? "&present=1" : ""}`;
}

function extractBaseName(pathname: string): string {
  const clean = pathname.split("?")[0]?.split("#")[0] ?? "";
  const parts = clean.split("/");
  return parts[parts.length - 1] ?? "";
}

function buildThemeSyncPayload(
  theme: CockpitTheme,
  present: boolean,
): ThemeSyncMessage {
  const isHighContrast = theme === "high-contrast";
  return {
    type: THEME_SYNC_TYPE,
    version: THEME_SYNC_VERSION,
    theme: isHighContrast ? "high-contrast" : "dark",
    contrast: isHighContrast ? "high" : "normal",
    ...(present ? { present: true } : {}),
  };
}

function getSafeTargetOrigin(): string | null {
  if (typeof window === "undefined") {
    return null;
  }
  const origin = window.location.origin;
  if (!origin || origin === "null" || window.location.protocol === "file:") {
    return null;
  }
  return origin;
}

export function ArchitectureView() {
  const {
    theme,
    architectureRoute,
    setArchitectureRoute,
    helpModalOpen,
    jobsDrawerOpen,
    mobileNavOpen,
    announcePolite,
    announceAssertive,
  } = useNavUi();

  const panelId = useId();
  const iframeRef = useRef<HTMLIFrameElement | null>(null);
  const requestIdRef = useRef(0);

  const [docs, setDocs] = useState<ArchitectureDocsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<ViewErrorState | null>(null);
  const [mode, setMode] = useState<ArchitectureMode>(architectureRoute.mode);
  const [selectedDiagramId, setSelectedDiagramId] = useState<string>(
    architectureRoute.mode === "diagrams" ? (architectureRoute.itemId ?? "") : "",
  );
  const [selectedDiagnosticId, setSelectedDiagnosticId] = useState<string>(
    architectureRoute.mode === "diagnostics"
      ? (architectureRoute.itemId ?? "")
      : "",
  );
  const [fullscreen, setFullscreen] = useState(false);
  const [iframeLoaded, setIframeLoaded] = useState(false);
  const [reloadNonce, setReloadNonce] = useState(0);

  // Ref de mémorisation pour ne jamais recharger l'iframe sur bascule de thème ou drilldown interne
  const iframeStateRef = useRef<{
    docKey: string;
    src: string;
    syncedDrilldownKey: string | null;
  }>({
    docKey: "",
    src: "",
    syncedDrilldownKey: null,
  });

  // Synchronisation sur navigation hash externe (Précédent/Suivant navigateur)
  useEffect(() => {
    setMode(architectureRoute.mode);
    if (architectureRoute.mode === "diagrams" && architectureRoute.itemId) {
      setSelectedDiagramId(architectureRoute.itemId);
    } else if (
      architectureRoute.mode === "diagnostics" &&
      architectureRoute.itemId
    ) {
      setSelectedDiagnosticId(architectureRoute.itemId);
    }
  }, [architectureRoute]);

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
          const diags = res.manifest.diagrams ?? [];
          const analyses = res.manifest.diagnostics ?? [];
          setSelectedDiagramId((prev) =>
            diags.some((item) => item.id === prev) ? prev : (diags[0]?.id ?? ""),
          );
          setSelectedDiagnosticId((prev) =>
            analyses.some((item) => item.id === prev)
              ? prev
              : (analyses[0]?.id ?? ""),
          );
        } else {
          setFullscreen(false);
        }
        if (isRefresh) {
          iframeStateRef.current.syncedDrilldownKey = null;
          setReloadNonce((prev) => prev + 1);
          announcePolite("Documentation d'architecture actualisée.");
        }
      } catch (err) {
        if (reqId !== requestIdRef.current) {
          return;
        }
        const viewErr = toViewError(
          err,
          "ERR_RUNTIME_IO",
          "Impossible de charger le portail d'architecture",
        );
        setError(viewErr);
        announceAssertive(viewErr.message);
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

  // Arbitrage Escape : ne ferme fullscreen que si aucune modale/tiroir n'est au-dessus
  useEffect(() => {
    if (!fullscreen) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") {
        return;
      }
      if (
        helpModalOpen ||
        jobsDrawerOpen ||
        mobileNavOpen ||
        document.querySelector("dialog[open]") !== null
      ) {
        return;
      }
      event.stopPropagation();
      setFullscreen(false);
    };
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [fullscreen, helpModalOpen, jobsDrawerOpen, mobileNavOpen]);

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

  const isPresentableActive =
    mode === "diagrams" ||
    (mode === "diagnostics" && isPresentableDiagnostic(activeDiagnostic));

  const portalStandaloneUrl = normalizePortalUrl(
    docs?.portal_url,
    docs?.base_url,
  );

  const currentDocKey =
    mode === "diagrams"
      ? `diagrams:${activeDiagram?.id ?? ""}:${reloadNonce}`
      : mode === "diagnostics"
        ? `diagnostics:${activeDiagnostic?.id ?? ""}:${reloadNonce}`
        : `portal:portal:${reloadNonce}`;

  const { activeIframeUrl, openInNewTabUrl, iframeTitle } = useMemo(() => {
    const computeSrc = (initialTheme: CockpitTheme): string => {
      if (mode === "diagrams" && activeDiagram) {
        return buildArtifactEmbedUrl(
          docs?.base_url,
          activeDiagram.file,
          initialTheme,
          true,
        );
      }
      if (mode === "diagnostics" && activeDiagnostic) {
        return buildArtifactEmbedUrl(
          docs?.base_url,
          activeDiagnostic.file,
          initialTheme,
          isPresentableDiagnostic(activeDiagnostic),
        );
      }
      return buildPortalEmbedUrl(docs?.portal_url, docs?.base_url, initialTheme);
    };

    const meta =
      mode === "diagrams" && activeDiagram
        ? {
            openInNewTabUrl: buildArtifactBaseUrl(
              docs?.base_url,
              activeDiagram.file,
            ),
            iframeTitle: `Diagramme Archify — ${activeDiagram.title}`,
          }
        : mode === "diagnostics" && activeDiagnostic
          ? {
              openInNewTabUrl: buildArtifactBaseUrl(
                docs?.base_url,
                activeDiagnostic.file,
              ),
              iframeTitle: `Diagnostic Code Analysis — ${activeDiagnostic.title}`,
            }
          : {
              openInNewTabUrl: portalStandaloneUrl,
              iframeTitle: manifest?.title ?? "Portail d'architecture Fibonacci",
            };

    if (iframeStateRef.current.docKey !== currentDocKey) {
      if (iframeStateRef.current.syncedDrilldownKey === currentDocKey) {
        // Drilldown interne déjà chargé dans l'iframe : conserver src intact (0 double-reload)
        iframeStateRef.current = {
          docKey: currentDocKey,
          src: iframeStateRef.current.src || computeSrc(theme),
          syncedDrilldownKey: null,
        };
      } else {
        iframeStateRef.current = {
          docKey: currentDocKey,
          src: computeSrc(theme),
          syncedDrilldownKey: null,
        };
      }
    }

    return {
      activeIframeUrl: iframeStateRef.current.src,
      ...meta,
    };
  }, [
    activeDiagram,
    activeDiagnostic,
    currentDocKey,
    docs?.base_url,
    docs?.portal_url,
    manifest?.title,
    mode,
    portalStandaloneUrl,
    theme,
  ]);

  const sendThemeSync = useCallback(
    (present: boolean) => {
      const win = iframeRef.current?.contentWindow;
      const targetOrigin = getSafeTargetOrigin();
      if (!win || !targetOrigin) {
        return;
      }
      try {
        win.postMessage(buildThemeSyncPayload(theme, present), targetOrigin);
      } catch {
        // Ignore transient iframe detachment
      }
    },
    [theme],
  );

  // Diffusion live postMessage même origine sur chaque changement de thème (sans recharger l'iframe)
  useEffect(() => {
    if (!manifest) {
      return;
    }
    sendThemeSync(isPresentableActive);
  }, [isPresentableActive, manifest, sendThemeSync]);

  useEffect(() => {
    setIframeLoaded(false);
  }, [activeIframeUrl, reloadNonce]);

  const handleModeChange = (nextMode: ArchitectureMode) => {
    iframeStateRef.current.syncedDrilldownKey = null;
    setMode(nextMode);
    if (nextMode === "diagrams") {
      setArchitectureRoute({
        mode: "diagrams",
        itemId: activeDiagram?.id ?? diagrams[0]?.id,
      });
    } else if (nextMode === "diagnostics") {
      setArchitectureRoute({
        mode: "diagnostics",
        itemId: activeDiagnostic?.id ?? diagnostics[0]?.id,
      });
    } else {
      setArchitectureRoute({ mode: "portal" });
    }
  };

  const handleSelectDiagram = (diagramId: string) => {
    iframeStateRef.current.syncedDrilldownKey = null;
    setSelectedDiagramId(diagramId);
    setArchitectureRoute({ mode: "diagrams", itemId: diagramId });
  };

  const handleSelectDiagnostic = (diagId: string) => {
    iframeStateRef.current.syncedDrilldownKey = null;
    setSelectedDiagnosticId(diagId);
    setArchitectureRoute({ mode: "diagnostics", itemId: diagId });
  };

  const handleIframeLoad = () => {
    setIframeLoaded(true);
    let effectivePresent = isPresentableActive;

    // Resynchronisation des drilldowns internes sans réinitialiser iframe.src
    try {
      const pathname = iframeRef.current?.contentWindow?.location?.pathname;
      if (pathname && manifest) {
        const baseName = extractBaseName(pathname);
        const matchedDiagram = diagrams.find(
          (d) =>
            pathname.endsWith(`/${d.file}`) ||
            extractBaseName(d.file) === baseName,
        );
        if (matchedDiagram) {
          effectivePresent = true;
          if (mode !== "diagrams" || activeDiagram?.id !== matchedDiagram.id) {
            iframeStateRef.current.syncedDrilldownKey = `diagrams:${matchedDiagram.id}:${reloadNonce}`;
            setMode("diagrams");
            setSelectedDiagramId(matchedDiagram.id);
            setArchitectureRoute({
              mode: "diagrams",
              itemId: matchedDiagram.id,
            });
          }
        } else {
          const matchedDiag = diagnostics.find(
            (d) =>
              pathname.endsWith(`/${d.file}`) ||
              extractBaseName(d.file) === baseName,
          );
          if (matchedDiag) {
            effectivePresent = isPresentableDiagnostic(matchedDiag);
            if (
              mode !== "diagnostics" ||
              activeDiagnostic?.id !== matchedDiag.id
            ) {
              iframeStateRef.current.syncedDrilldownKey = `diagnostics:${matchedDiag.id}:${reloadNonce}`;
              setMode("diagnostics");
              setSelectedDiagnosticId(matchedDiag.id);
              setArchitectureRoute({
                mode: "diagnostics",
                itemId: matchedDiag.id,
              });
            }
          }
        }
      }
    } catch {
      // Ignore cross-origin / restricted location reads safely
    }

    sendThemeSync(effectivePresent);
  };

  const modeTabs = useMemo<readonly TabItem<ArchitectureMode>[]>(
    () => [
      { id: "portal", label: "Portail complet", controlsId: panelId },
      {
        id: "diagrams",
        label: `Diagrammes Archify (${diagrams.length})`,
        disabled: diagrams.length === 0,
        controlsId: panelId,
      },
      {
        id: "diagnostics",
        label: `Diagnostics Code Analysis (${diagnostics.length})`,
        disabled: diagnostics.length === 0,
        controlsId: panelId,
      },
    ],
    [diagrams.length, diagnostics.length, panelId],
  );

  const diagramTabs = useMemo<readonly TabItem<string>[]>(
    () =>
      diagrams.map((diagram) => ({
        id: diagram.id,
        label: diagram.title,
        badge: <span className="arch-pill-meta">{diagram.citations} réf.</span>,
        controlsId: panelId,
      })),
    [diagrams, panelId],
  );

  const diagnosticTabs = useMemo<readonly TabItem<string>[]>(
    () =>
      diagnostics.map((diag) => ({
        id: diag.id,
        label: diag.scope || diag.title,
        badge: <span className="arch-pill-meta">{diag.language}</span>,
        controlsId: panelId,
      })),
    [diagnostics, panelId],
  );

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
          {!fullscreen && (
            <span className="bp-section-tag">SEC-07 // ARCHITECTURE</span>
          )}
          <h1 className="view-title">
            {manifest?.title ?? "Atlas d'architecture — Fibonacci"}
          </h1>
          {!fullscreen && (
            <p className="view-subtitle">
              Portail Archify hors ligne intégré · Diagrammes interactifs et
              diagnostics Code Analysis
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
                Plein écran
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
          <ErrorActionBanner
            code={error.code}
            message={error.message}
            maxSupportedN={error.maxSupportedN}
            suggestedActions={error.suggestedActions}
          />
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
                Le portail d&apos;architecture hors ligne n&apos;est pas
                disponible.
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
            Vérifiez la présence du dossier{" "}
            <code className="mono-num">architecture/atlas/</code> et de son
            fichier <code className="mono-num">manifest.json</code> dans le
            dépôt.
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
              <TabList
                ariaLabel="Mode de consultation"
                tabs={modeTabs}
                activeId={mode}
                onChange={handleModeChange}
              />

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
              <TabList
                ariaLabel="Diagrammes Archify"
                className="arch-pills"
                tabs={diagramTabs}
                activeId={activeDiagram?.id ?? ""}
                onChange={handleSelectDiagram}
              />
            )}

            {mode === "diagnostics" && diagnostics.length > 0 && (
              <TabList
                ariaLabel="Diagnostics Code Analysis"
                className="arch-pills"
                tabs={diagnosticTabs}
                activeId={activeDiagnostic?.id ?? ""}
                onChange={handleSelectDiagnostic}
              />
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
                    Vue unifiée du portail hors ligne : navigation interactive,
                    recherche instantanée, tableau de santé statique et accès
                    aux documents SAD.
                  </p>
                  <div className="row">
                    <span className="arch-highlight-chip mono-num">
                      {formatCountFr(
                        summary.analyzedFiles,
                        "fichier analysé",
                        "fichiers analysés",
                      )}
                    </span>
                    {manifest.sadDocuments &&
                      manifest.sadDocuments.length > 0 && (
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

          <div
            id={panelId}
            className="arch-viewer-shell bp-frame"
            role="tabpanel"
            aria-label={iframeTitle}
          >
            {!iframeLoaded && (
              <div className="arch-viewer-loading">
                <StatusBadge variant="running" label="Chargement..." />
              </div>
            )}
            <iframe
              ref={iframeRef}
              key={reloadNonce}
              className="arch-iframe"
              title={iframeTitle}
              src={activeIframeUrl}
              allowFullScreen
              allow="fullscreen; clipboard-write"
              onLoad={handleIframeLoad}
            />
          </div>
        </>
      )}
    </div>
  );
}

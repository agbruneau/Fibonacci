import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { cockpitApi } from "../api/client";
import {
  formatCockpitHash,
  hasExplicitHash,
  parseCockpitHash,
  titleForRoute,
  type ArchitectureRoute,
  type ConformanceTabId,
  type ExpertTabId,
  type ParsedRoute,
} from "../lib/hashRouter";
import type { CockpitConfig, CockpitTheme } from "../types/api";
import type { ViewId } from "./useKeyboardShortcuts";

export type { ArchitectureRoute, ConformanceTabId, ExpertTabId };

export interface NavUiStateValue {
  activeView: ViewId;
  setActiveView: (view: ViewId) => void;
  expertTab: ExpertTabId;
  setExpertTab: (tab: ExpertTabId) => void;
  conformanceTab: ConformanceTabId;
  setConformanceTab: (tab: ConformanceTabId) => void;
  requestedFibcFile: string | null;
  setRequestedFibcFile: (filename: string | null) => void;
  studioAutoSubmitPending: boolean;
  setStudioAutoSubmitPending: (pending: boolean) => void;
  architectureRoute: ArchitectureRoute;
  setArchitectureRoute: (route: ArchitectureRoute) => void;
  theme: CockpitTheme;
  setTheme: (theme: CockpitTheme) => Promise<void>;
  toggleTheme: () => Promise<void>;
  projectorMode: boolean;
  setProjectorMode: (enabled: boolean) => void;
  toggleProjectorMode: () => void;
  railCollapsed: boolean;
  toggleRail: () => void;
  mobileNavOpen: boolean;
  setMobileNavOpen: (open: boolean) => void;
  jobsDrawerOpen: boolean;
  setJobsDrawerOpen: (open: boolean) => void;
  helpModalOpen: boolean;
  setHelpModalOpen: (open: boolean) => void;
  logPaused: boolean;
  setLogPaused: (paused: boolean) => void;
  toggleLogPause: () => void;
  hasActiveLogViewer: boolean;
  registerLogViewer: () => () => void;
  politeMessage: string;
  assertiveMessage: string;
  announcePolite: (msg: string) => void;
  announceAssertive: (msg: string) => void;
}

interface NavUiActionsValue {
  setActiveView: (view: ViewId) => void;
  setExpertTab: (tab: ExpertTabId) => void;
  setConformanceTab: (tab: ConformanceTabId) => void;
  setArchitectureRoute: (route: ArchitectureRoute) => void;
}

const NavUiContext = createContext<NavUiStateValue | null>(null);
const NavUiActionsContext = createContext<NavUiActionsValue | null>(null);

export interface NavUiProviderProps {
  children: ReactNode;
  initialView?: ViewId;
  initialExpertTab?: ExpertTabId;
  initialConformanceTab?: ConformanceTabId;
  initialArchitectureRoute?: ArchitectureRoute;
  initialTheme?: CockpitTheme;
  hydrateConfig?: boolean;
  onHydratedConfig?: (cfg: CockpitConfig) => void;
}

function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return false;
  }
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function focusMainContent(): void {
  if (typeof document === "undefined") {
    return;
  }
  const mainEl = document.getElementById("main-content");
  if (mainEl instanceof HTMLElement) {
    mainEl.focus();
  }
}

const PROJECTOR_STORAGE_KEY = "fibonacci-cockpit:projector-mode";

function readPersistedProjectorMode(): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  try {
    return window.localStorage.getItem(PROJECTOR_STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

function writePersistedProjectorMode(enabled: boolean): void {
  if (typeof window === "undefined") {
    return;
  }
  try {
    if (enabled) {
      window.localStorage.setItem(PROJECTOR_STORAGE_KEY, "1");
    } else {
      window.localStorage.removeItem(PROJECTOR_STORAGE_KEY);
    }
  } catch {
    // Ignore storage quota or restricted-mode errors
  }
}

function applyProjectorModeToDocument(enabled: boolean): void {
  if (typeof document === "undefined") {
    return;
  }
  if (enabled) {
    document.documentElement.setAttribute("data-present", "1");
  } else {
    document.documentElement.removeAttribute("data-present");
  }
}

function applyThemeToDocument(theme: CockpitTheme): void {
  if (typeof document === "undefined") {
    return;
  }
  if (theme === "high-contrast") {
    document.documentElement.setAttribute("data-theme", "high-contrast");
  } else {
    document.documentElement.removeAttribute("data-theme");
  }
  const colorSchemeMeta = document.querySelector<HTMLMetaElement>(
    'meta[name="color-scheme"]',
  );
  if (colorSchemeMeta) {
    colorSchemeMeta.content = "dark";
  }
  const themeColorMeta = document.querySelector<HTMLMetaElement>(
    'meta[name="theme-color"]',
  );
  if (themeColorMeta) {
    themeColorMeta.content = theme === "high-contrast" ? "#000000" : "#05070B";
  }
}

function resolveInitialRoute(props: NavUiProviderProps): {
  view: ViewId;
  expertTab: ExpertTabId;
  conformanceTab: ConformanceTabId;
  architectureRoute: ArchitectureRoute;
} {
  if (
    props.initialView === undefined &&
    typeof window !== "undefined" &&
    hasExplicitHash(window.location.hash)
  ) {
    const parsed = parseCockpitHash(window.location.hash);
    return {
      view: parsed.view,
      expertTab: parsed.expertTab ?? props.initialExpertTab ?? "fibcpu",
      conformanceTab:
        parsed.conformanceTab ?? props.initialConformanceTab ?? "suites",
      architectureRoute:
        parsed.architecture ??
        props.initialArchitectureRoute ?? { mode: "portal" },
    };
  }
  return {
    view: props.initialView ?? "dashboard",
    expertTab: props.initialExpertTab ?? "fibcpu",
    conformanceTab: props.initialConformanceTab ?? "suites",
    architectureRoute: props.initialArchitectureRoute ?? { mode: "portal" },
  };
}

export function NavUiProvider(props: NavUiProviderProps) {
  const { children, initialTheme = "dark", hydrateConfig = false } = props;
  const initialRouteRef = useRef<ReturnType<typeof resolveInitialRoute> | null>(
    null,
  );
  if (initialRouteRef.current === null) {
    initialRouteRef.current = resolveInitialRoute(props);
  }
  const initial = initialRouteRef.current;

  const [activeView, setActiveViewState] = useState<ViewId>(initial.view);
  const [expertTab, setExpertTabState] = useState<ExpertTabId>(
    initial.expertTab,
  );
  const [conformanceTab, setConformanceTabState] = useState<ConformanceTabId>(
    initial.conformanceTab,
  );
  const [requestedFibcFile, setRequestedFibcFile] = useState<string | null>(
    null,
  );
  const [studioAutoSubmitPending, setStudioAutoSubmitPending] = useState(false);
  const [architectureRoute, setArchitectureRouteState] =
    useState<ArchitectureRoute>(initial.architectureRoute);
  const [theme, setThemeState] = useState<CockpitTheme>(initialTheme);
  const [projectorMode, setProjectorModeState] = useState<boolean>(() =>
    readPersistedProjectorMode(),
  );
  const [railCollapsed, setRailCollapsed] = useState<boolean>(() =>
    readPersistedProjectorMode(),
  );
  const railBeforeProjectorRef = useRef<boolean>(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [jobsDrawerOpen, setJobsDrawerOpen] = useState(false);
  const [helpModalOpen, setHelpModalOpen] = useState(false);
  const [logPaused, setLogPaused] = useState(false);
  const [hasActiveLogViewer, setHasActiveLogViewer] = useState(false);
  const [politeMessage, setPoliteMessage] = useState("");
  const [assertiveMessage, setAssertiveMessage] = useState("");

  const logViewerCountRef = useRef(0);
  const didNavigateRef = useRef(false);
  const skipHashWriteRef = useRef(false);
  const prevViewRef = useRef<ViewId>(initial.view);
  const handledFocusInTransitionRef = useRef(false);
  const onHydratedConfigRef = useRef(props.onHydratedConfig);
  onHydratedConfigRef.current = props.onHydratedConfig;

  const registerLogViewer = useCallback(() => {
    logViewerCountRef.current += 1;
    if (logViewerCountRef.current === 1) {
      setHasActiveLogViewer(true);
    }
    let released = false;
    return () => {
      if (released) {
        return;
      }
      released = true;
      logViewerCountRef.current = Math.max(0, logViewerCountRef.current - 1);
      if (logViewerCountRef.current === 0) {
        setHasActiveLogViewer(false);
      }
    };
  }, []);

  const setActiveView = useCallback((nextView: ViewId) => {
    didNavigateRef.current = true;
    skipHashWriteRef.current = false;

    const shouldTransition =
      typeof document !== "undefined" &&
      typeof document.startViewTransition === "function" &&
      !prefersReducedMotion() &&
      prevViewRef.current !== nextView;

    if (shouldTransition) {
      handledFocusInTransitionRef.current = true;
      const vt = document.startViewTransition(() => {
        setActiveViewState(nextView);
      });
      void vt.finished.finally(() => {
        focusMainContent();
      });
    } else {
      handledFocusInTransitionRef.current = false;
      setActiveViewState(nextView);
    }
  }, []);

  const setExpertTab = useCallback((tab: ExpertTabId) => {
    didNavigateRef.current = true;
    skipHashWriteRef.current = false;
    setExpertTabState(tab);
  }, []);

  const setConformanceTab = useCallback((tab: ConformanceTabId) => {
    didNavigateRef.current = true;
    skipHashWriteRef.current = false;
    setConformanceTabState(tab);
  }, []);

  const setArchitectureRoute = useCallback((route: ArchitectureRoute) => {
    didNavigateRef.current = true;
    skipHashWriteRef.current = false;
    setArchitectureRouteState(route);
  }, []);

  // Synchronisation document.title, URL hash & focus <main id="main-content">
  useEffect(() => {
    const route: ParsedRoute = {
      view: activeView,
      expertTab,
      conformanceTab,
      architecture: architectureRoute,
    };

    if (typeof document !== "undefined") {
      document.title = titleForRoute(route);
    }

    if (
      typeof window !== "undefined" &&
      didNavigateRef.current &&
      !skipHashWriteRef.current
    ) {
      const nextHash = formatCockpitHash(route);
      if (window.location.hash !== nextHash) {
        window.location.hash = nextHash;
      }
    }
    skipHashWriteRef.current = false;

    if (prevViewRef.current !== activeView) {
      prevViewRef.current = activeView;
      if (!handledFocusInTransitionRef.current) {
        focusMainContent();
      }
      handledFocusInTransitionRef.current = false;
    }
  }, [activeView, expertTab, conformanceTab, architectureRoute]);

  // Écoute hashchange (boutons Précédent/Suivant navigateur et liens hash)
  useEffect(() => {
    if (typeof window === "undefined") {
      return;
    }
    const onHashChange = () => {
      if (!hasExplicitHash(window.location.hash)) {
        return;
      }
      const parsed = parseCockpitHash(window.location.hash);
      skipHashWriteRef.current = true;
      didNavigateRef.current = true;
      setActiveViewState(parsed.view);
      if (parsed.expertTab) {
        setExpertTabState(parsed.expertTab);
      }
      if (parsed.conformanceTab) {
        setConformanceTabState(parsed.conformanceTab);
      }
      if (parsed.architecture) {
        setArchitectureRouteState(parsed.architecture);
      }
    };
    window.addEventListener("hashchange", onHashChange);
    return () => {
      window.removeEventListener("hashchange", onHashChange);
    };
  }, []);

  // Application du thème sur <html> et <meta>
  useEffect(() => {
    applyThemeToDocument(theme);
  }, [theme]);

  // Application du mode Projecteur sur <html> (data-present="1")
  useEffect(() => {
    applyProjectorModeToDocument(projectorMode);
  }, [projectorMode]);

  // Hydratation optionnelle GET /api/v1/config au montage (true dans App.tsx, false par défaut en tests)
  useEffect(() => {
    if (!hydrateConfig) {
      return;
    }
    const controller = new AbortController();
    void (async () => {
      try {
        const cfg = await cockpitApi.getConfig({ signal: controller.signal });
        if (controller.signal.aborted) {
          return;
        }
        if (cfg.theme === "high-contrast" || cfg.theme === "dark") {
          setThemeState(cfg.theme);
        }
        onHydratedConfigRef.current?.(cfg);
      } catch {
        // Ignore network/abort errors during optional config hydration
      }
    })();
    return () => {
      controller.abort();
    };
  }, [hydrateConfig]);

  const setTheme = useCallback(async (next: CockpitTheme) => {
    setThemeState(next);
    try {
      await cockpitApi.updateConfig({ theme: next });
    } catch {
      // Keep UI responsive even if backend config persistence is temporarily unreachable
    }
  }, []);

  const toggleTheme = useCallback(async () => {
    const next: CockpitTheme = theme === "dark" ? "high-contrast" : "dark";
    await setTheme(next);
  }, [setTheme, theme]);

  const toggleRail = useCallback(() => {
    setRailCollapsed((prev) => !prev);
  }, []);

  const setProjectorMode = useCallback((enabled: boolean) => {
    setProjectorModeState((prev) => {
      if (prev === enabled) {
        return prev;
      }
      writePersistedProjectorMode(enabled);
      if (enabled) {
        setRailCollapsed((wasCollapsed) => {
          railBeforeProjectorRef.current = wasCollapsed;
          return true;
        });
        setPoliteMessage("Mode projecteur activé.");
      } else {
        setRailCollapsed(railBeforeProjectorRef.current);
        setPoliteMessage("Mode projecteur désactivé.");
      }
      return enabled;
    });
  }, []);

  const toggleProjectorMode = useCallback(() => {
    setProjectorModeState((prev) => {
      const next = !prev;
      writePersistedProjectorMode(next);
      if (next) {
        setRailCollapsed((wasCollapsed) => {
          railBeforeProjectorRef.current = wasCollapsed;
          return true;
        });
        setPoliteMessage("Mode projecteur activé.");
      } else {
        setRailCollapsed(railBeforeProjectorRef.current);
        setPoliteMessage("Mode projecteur désactivé.");
      }
      return next;
    });
  }, []);

  const toggleLogPause = useCallback(() => {
    setLogPaused((prev) => !prev);
  }, []);

  const announcePolite = useCallback((msg: string) => {
    setPoliteMessage(msg);
  }, []);

  const announceAssertive = useCallback((msg: string) => {
    setAssertiveMessage(msg);
  }, []);

  const actionsValue = useMemo<NavUiActionsValue>(
    () => ({
      setActiveView,
      setExpertTab,
      setConformanceTab,
      setArchitectureRoute,
    }),
    [setActiveView, setExpertTab, setConformanceTab, setArchitectureRoute],
  );

  const stateValue = useMemo<NavUiStateValue>(
    () => ({
      activeView,
      setActiveView,
      expertTab,
      setExpertTab,
      conformanceTab,
      setConformanceTab,
      requestedFibcFile,
      setRequestedFibcFile,
      studioAutoSubmitPending,
      setStudioAutoSubmitPending,
      architectureRoute,
      setArchitectureRoute,
      theme,
      setTheme,
      toggleTheme,
      projectorMode,
      setProjectorMode,
      toggleProjectorMode,
      railCollapsed,
      toggleRail,
      mobileNavOpen,
      setMobileNavOpen,
      jobsDrawerOpen,
      setJobsDrawerOpen,
      helpModalOpen,
      setHelpModalOpen,
      logPaused,
      setLogPaused,
      toggleLogPause,
      hasActiveLogViewer,
      registerLogViewer,
      politeMessage,
      assertiveMessage,
      announcePolite,
      announceAssertive,
    }),
    [
      activeView,
      setActiveView,
      expertTab,
      setExpertTab,
      conformanceTab,
      setConformanceTab,
      requestedFibcFile,
      studioAutoSubmitPending,
      architectureRoute,
      setArchitectureRoute,
      theme,
      setTheme,
      toggleTheme,
      projectorMode,
      setProjectorMode,
      toggleProjectorMode,
      railCollapsed,
      toggleRail,
      mobileNavOpen,
      jobsDrawerOpen,
      helpModalOpen,
      logPaused,
      toggleLogPause,
      hasActiveLogViewer,
      registerLogViewer,
      politeMessage,
      assertiveMessage,
      announcePolite,
      announceAssertive,
    ],
  );

  return (
    <NavUiActionsContext.Provider value={actionsValue}>
      <NavUiContext.Provider value={stateValue}>{children}</NavUiContext.Provider>
    </NavUiActionsContext.Provider>
  );
}

export function useNavUi(): NavUiStateValue {
  const ctx = useContext(NavUiContext);
  if (!ctx) {
    throw new Error("useNavUi must be used inside NavUiProvider");
  }
  return ctx;
}

export function useOptionalNavUi(): NavUiStateValue | null {
  return useContext(NavUiContext);
}

export function useNavUiActions(): NavUiActionsValue {
  const ctx = useContext(NavUiActionsContext);
  if (!ctx) {
    throw new Error("useNavUiActions must be used inside NavUiProvider");
  }
  return ctx;
}

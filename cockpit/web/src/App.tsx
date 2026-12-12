import { lazy, Suspense, useCallback } from "react";
import { cockpitApi } from "./api/client";
import type { SseOptions } from "./api/sse";
import { AppShell } from "./components/AppShell";
import { ColabTopbarBanner } from "./components/ColabTopbarBanner";
import { ErrorBoundary } from "./components/ErrorBoundary";
import {
  CockpitProvider,
  type ExpertTabId,
} from "./hooks/useCockpitState";
import { useEnv } from "./hooks/useEnv";
import { useJobs } from "./hooks/useJobs";
import {
  useKeyboardShortcuts,
  type ViewId,
} from "./hooks/useKeyboardShortcuts";
import { useNavUi } from "./hooks/useNavUi";
import { useLocksColabTelemetry } from "./hooks/useTelemetry";
import type { ColabStopAllResponse, EnvSnapshot } from "./types/api";

const DashboardView = lazy(() =>
  import("./views/DashboardView").then((m) => ({ default: m.DashboardView })),
);
const StudioView = lazy(() =>
  import("./views/StudioView").then((m) => ({ default: m.StudioView })),
);
const ExpertsView = lazy(() =>
  import("./views/ExpertsView").then((m) => ({ default: m.ExpertsView })),
);
const BenchmarksView = lazy(() =>
  import("./views/BenchmarksView").then((m) => ({ default: m.BenchmarksView })),
);
const ConformanceView = lazy(() =>
  import("./views/ConformanceView").then((m) => ({
    default: m.ConformanceView,
  })),
);
const HistoryView = lazy(() =>
  import("./views/HistoryView").then((m) => ({ default: m.HistoryView })),
);
const ArchitectureView = lazy(() =>
  import("./views/ArchitectureView").then((m) => ({
    default: m.ArchitectureView,
  })),
);

export interface AppProps {
  enableTelemetry?: boolean;
  telemetrySseOptions?: SseOptions;
  initialView?: ViewId;
  initialExpertTab?: ExpertTabId;
  initialEnv?: EnvSnapshot | null;
  hydrateConfig?: boolean;
}

function ViewSkeleton() {
  return (
    <div
      className="view-skeleton"
      role="status"
      aria-label="Chargement de la vue"
    >
      <div className="skeleton view-skeleton-title" />
      <div className="skeleton view-skeleton-card" />
      <div className="skeleton view-skeleton-card" />
    </div>
  );
}

function TopbarColabBannerSlot() {
  const { colabEnabled } = useEnv();
  const { colabSessions, setColabSessions } = useLocksColabTelemetry();

  const handleTopbarStopAllComplete = useCallback(
    (res: ColabStopAllResponse) => {
      setColabSessions((prev) => {
        if (!prev) {
          return prev;
        }
        const remainingSet = new Set(res.remaining);
        return {
          ...prev,
          sessions: prev.sessions.filter((s) => remainingSet.has(s.name)),
          proxy_warnings: prev.proxy_warnings?.filter((s) =>
            remainingSet.has(s.name),
          ),
        };
      });
    },
    [setColabSessions],
  );

  return (
    <ColabTopbarBanner
      colabEnabled={colabEnabled}
      sessionData={colabEnabled ? colabSessions : null}
      onStopAllComplete={handleTopbarStopAllComplete}
    />
  );
}

function CockpitWorkspace({
  enableTelemetry = true,
}: Pick<AppProps, "enableTelemetry">) {
  const {
    activeView,
    setActiveView,
    toggleLogPause,
    hasActiveLogViewer,
    toggleProjectorMode,
    helpModalOpen,
    setHelpModalOpen,
    mobileNavOpen,
    setMobileNavOpen,
    jobsDrawerOpen,
    setJobsDrawerOpen,
    announcePolite,
  } = useNavUi();

  const { refreshJobs } = useJobs();

  // Arbitrage Escape strict par pile d'overlays :
  // 1. KeyboardHelpModal -> 2. MobileNavDrawer -> 3. JobsDrawer -> 4. ArchitectureView fullscreen
  const handleEscape = useCallback(() => {
    if (helpModalOpen) {
      setHelpModalOpen(false);
      return;
    }
    if (mobileNavOpen) {
      setMobileNavOpen(false);
      return;
    }
    if (jobsDrawerOpen) {
      setJobsDrawerOpen(false);
    }
  }, [
    helpModalOpen,
    setHelpModalOpen,
    mobileNavOpen,
    setMobileNavOpen,
    jobsDrawerOpen,
    setJobsDrawerOpen,
  ]);

  const handleSubmitActiveForm = useCallback(() => {
    if (typeof document === "undefined") {
      return;
    }
    const triggerFormSubmit = (form: HTMLFormElement) => {
      if (typeof form.requestSubmit === "function") {
        form.requestSubmit();
      } else {
        form.dispatchEvent(
          new Event("submit", { bubbles: true, cancelable: true }),
        );
      }
    };

    const active = document.activeElement;
    if (active instanceof HTMLElement) {
      const closestForm = active.closest("form");
      if (
        closestForm instanceof HTMLFormElement &&
        !closestForm.closest("[hidden]")
      ) {
        triggerFormSubmit(closestForm);
        return;
      }
    }

    const mainEl = document.getElementById("main-content");
    if (!mainEl) {
      return;
    }
    const visibleForms = Array.from(mainEl.querySelectorAll("form")).filter(
      (f) => !f.closest("[hidden]"),
    );
    const targetForm =
      visibleForms.find((f) => f.hasAttribute("data-primary-form")) ??
      visibleForms[0];
    if (targetForm) {
      triggerFormSubmit(targetForm);
    }
  }, []);

  useKeyboardShortcuts({
    onNavigate: setActiveView,
    onToggleLogPause: toggleLogPause,
    hasActiveLogViewer,
    onSubmitActiveForm: handleSubmitActiveForm,
    onToggleProjectorMode: toggleProjectorMode,
    onOpenHelp: () => setHelpModalOpen(true),
    onEscape: handleEscape,
  });

  const handleCancelJob = useCallback(
    async (jobId: string) => {
      try {
        await cockpitApi.cancelJob(jobId);
        announcePolite(`Annulation demandée pour ${jobId}.`);
        await refreshJobs();
      } catch {
        // ignore network/cancel race errors
      }
    },
    [announcePolite, refreshJobs],
  );

  return (
    <AppShell
      colabBanner={<TopbarColabBannerSlot />}
      onCancelJob={(id) => void handleCancelJob(id)}
    >
      <ErrorBoundary key={activeView}>
        <Suspense fallback={<ViewSkeleton />}>
          {activeView === "dashboard" && (
            <DashboardView enableTelemetry={enableTelemetry} />
          )}
          {activeView === "studio" && <StudioView />}
          {activeView === "experts" && <ExpertsView />}
          {activeView === "benchmarks" && <BenchmarksView />}
          {activeView === "conformance" && <ConformanceView />}
          {activeView === "history" && <HistoryView />}
          {activeView === "architecture" && <ArchitectureView />}
        </Suspense>
      </ErrorBoundary>
    </AppShell>
  );
}

export function App({
  enableTelemetry = true,
  telemetrySseOptions,
  initialView,
  initialExpertTab,
  initialEnv,
  hydrateConfig,
}: AppProps = {}) {
  const resolvedHydrateConfig = hydrateConfig ?? initialEnv === undefined;

  return (
    <CockpitProvider
      initialView={initialView}
      initialExpertTab={initialExpertTab}
      initialEnv={initialEnv}
      hydrateConfig={resolvedHydrateConfig}
      enableTelemetry={enableTelemetry}
      telemetrySseOptions={telemetrySseOptions}
    >
      <CockpitWorkspace enableTelemetry={enableTelemetry} />
    </CockpitProvider>
  );
}

export default App;

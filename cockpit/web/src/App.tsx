import { useCallback, useEffect } from "react";
import { cockpitApi } from "./api/client";
import type { SseOptions } from "./api/sse";
import { AppShell } from "./components/AppShell";
import { ColabTopbarBanner } from "./components/ColabTopbarBanner";
import {
  CockpitProvider,
  useCockpitState,
  type ExpertTabId,
} from "./hooks/useCockpitState";
import {
  useKeyboardShortcuts,
  type ViewId,
} from "./hooks/useKeyboardShortcuts";
import { useTelemetryStream } from "./hooks/useTelemetryStream";
import type { ColabStopAllResponse, EnvSnapshot } from "./types/api";
import { ArchitectureView } from "./views/ArchitectureView";
import { BenchmarksView } from "./views/BenchmarksView";
import { ConformanceView } from "./views/ConformanceView";
import { DashboardView } from "./views/DashboardView";
import { ExpertsView } from "./views/ExpertsView";
import { HistoryView } from "./views/HistoryView";
import { StudioView } from "./views/StudioView";

export interface AppProps {
  enableTelemetry?: boolean;
  telemetrySseOptions?: SseOptions;
  initialView?: ViewId;
  initialExpertTab?: ExpertTabId;
  initialEnv?: EnvSnapshot | null;
}

function CockpitWorkspace({
  enableTelemetry = true,
  telemetrySseOptions,
}: Pick<AppProps, "enableTelemetry" | "telemetrySseOptions">) {
  const {
    activeView,
    setActiveView,
    toggleLogPause,
    jobsDrawerOpen,
    setJobsDrawerOpen,
    refreshJobs,
    colabEnabled,
    colabSessions,
    setColabSessions,
    announcePolite,
  } = useCockpitState();

  const telemetry = useTelemetryStream(enableTelemetry, telemetrySseOptions);

  useEffect(() => {
    if (telemetry.colabSessions !== null) {
      setColabSessions(telemetry.colabSessions);
    }
  }, [telemetry.colabSessions, setColabSessions]);

  useKeyboardShortcuts({
    onNavigate: setActiveView,
    onToggleLogPause: toggleLogPause,
    onEscape: () => {
      if (jobsDrawerOpen) {
        setJobsDrawerOpen(false);
      }
    },
  });

  const handleCancelJob = useCallback(
    async (jobId: string) => {
      try {
        await cockpitApi.cancelJob(jobId);
        announcePolite(`Annulation demandée pour ${jobId}.`);
        await refreshJobs();
      } catch {
        // ignore
      }
    },
    [announcePolite, refreshJobs],
  );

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
    <AppShell
      colabBanner={
        <ColabTopbarBanner
          colabEnabled={colabEnabled}
          sessionData={colabEnabled ? colabSessions : null}
          onStopAllComplete={handleTopbarStopAllComplete}
        />
      }
      onCancelJob={(id) => void handleCancelJob(id)}
    >
      {activeView === "dashboard" && (
        <DashboardView
          enableTelemetry={enableTelemetry}
          telemetry={telemetry}
        />
      )}
      {activeView === "studio" && <StudioView />}
      {activeView === "experts" && <ExpertsView />}
      {activeView === "benchmarks" && <BenchmarksView />}
      {activeView === "conformance" && <ConformanceView />}
      {activeView === "history" && <HistoryView />}
      {activeView === "architecture" && <ArchitectureView />}
    </AppShell>
  );
}

export function App({
  enableTelemetry = true,
  telemetrySseOptions,
  initialView,
  initialExpertTab,
  initialEnv,
}: AppProps = {}) {
  return (
    <CockpitProvider
      initialView={initialView}
      initialExpertTab={initialExpertTab}
      initialEnv={initialEnv}
    >
      <CockpitWorkspace
        enableTelemetry={enableTelemetry}
        telemetrySseOptions={telemetrySseOptions}
      />
    </CockpitProvider>
  );
}

export default App;

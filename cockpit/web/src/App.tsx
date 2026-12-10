import { useCallback } from "react";
import { cockpitApi } from "./api/client";
import { AppShell } from "./components/AppShell";
import { ColabTopbarBanner } from "./components/ColabTopbarBanner";
import { CockpitProvider, useCockpitState } from "./hooks/useCockpitState";
import { useKeyboardShortcuts } from "./hooks/useKeyboardShortcuts";
import { ArchitectureView } from "./views/ArchitectureView";
import { BenchmarksView } from "./views/BenchmarksView";
import { ConformanceView } from "./views/ConformanceView";
import { DashboardView } from "./views/DashboardView";
import { ExpertsView } from "./views/ExpertsView";
import { HistoryView } from "./views/HistoryView";
import { StudioView } from "./views/StudioView";

function CockpitWorkspace() {
  const {
    activeView,
    setActiveView,
    toggleLogPause,
    jobsDrawerOpen,
    setJobsDrawerOpen,
    refreshJobs,
    colabEnabled,
    announcePolite,
  } = useCockpitState();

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

  return (
    <AppShell
      colabBanner={<ColabTopbarBanner colabEnabled={colabEnabled} />}
      onCancelJob={(id) => void handleCancelJob(id)}
    >
      {activeView === "dashboard" && <DashboardView />}
      {activeView === "studio" && <StudioView />}
      {activeView === "experts" && <ExpertsView />}
      {activeView === "benchmarks" && <BenchmarksView />}
      {activeView === "conformance" && <ConformanceView />}
      {activeView === "history" && <HistoryView />}
      {activeView === "architecture" && <ArchitectureView />}
    </AppShell>
  );
}

export function App() {
  return (
    <CockpitProvider>
      <CockpitWorkspace />
    </CockpitProvider>
  );
}

export default App;

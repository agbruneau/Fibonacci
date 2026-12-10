import type { ReactNode } from "react";
import { useCockpitState } from "../hooks/useCockpitState";
import type { ViewId } from "../hooks/useKeyboardShortcuts";
import { JobsDrawer } from "./JobsDrawer";
import { StatusBadge } from "./StatusBadge";

interface NavItem {
  id: ViewId;
  num: string;
  label: string;
  shortcut: string;
}

const NAV_ITEMS: readonly NavItem[] = [
  { id: "dashboard", num: "1", label: "Tableau de bord", shortcut: "g d" },
  { id: "studio", num: "2", label: "Studio", shortcut: "g s" },
  { id: "experts", num: "3", label: "Experts", shortcut: "g e" },
  { id: "benchmarks", num: "4", label: "Benchmarks", shortcut: "g b" },
  { id: "conformance", num: "5", label: "Conformité & .fibc", shortcut: "g i" },
  { id: "history", num: "6", label: "Historique", shortcut: "g h" },
  { id: "architecture", num: "7", label: "Architecture", shortcut: "g a" },
];

export interface AppShellProps {
  children: ReactNode;
  colabBanner?: ReactNode;
  onCancelJob?: (jobId: string) => void;
}

export function AppShell({
  children,
  colabBanner,
  onCancelJob,
}: AppShellProps) {
  const {
    activeView,
    setActiveView,
    theme,
    toggleTheme,
    railCollapsed,
    toggleRail,
    jobsDrawerOpen,
    setJobsDrawerOpen,
    activeJobId,
    setActiveJobId,
    env,
    jobs,
    politeMessage,
    assertiveMessage,
  } = useCockpitState();

  const activeCount = jobs.filter(
    (j) =>
      j.state === "queued" ||
      j.state === "preflight" ||
      j.state === "waiting_lock" ||
      j.state === "running" ||
      j.state === "verifying" ||
      j.state === "canceling",
  ).length;

  const gpuBusy = Boolean(env?.locks?.gpu_local_held);
  const ramBusy = Boolean(env?.locks?.heavy_ram_held);

  return (
    <div className="cockpit-shell">
      <header className="cockpit-topbar" style={{ height: "48px" }}>
        <div className="topbar-group">
          <div className="topbar-brand">
            <span className="topbar-brand-mark">FIB</span>
            <span>Fibonacci Cockpit</span>
          </div>

          <StatusBadge
            variant={gpuBusy ? "running" : "ready"}
            label={gpuBusy ? "GPU Occupé" : "GPU Libre"}
          />
          <StatusBadge
            variant={ramBusy ? "running" : "ready"}
            label={ramBusy ? "RAM Occupée" : "RAM Libre"}
          />
        </div>

        <div className="topbar-group">
          {colabBanner ?? <StatusBadge variant="0cu" />}

          <button
            type="button"
            className="btn btn--sm"
            aria-pressed={theme === "high-contrast"}
            onClick={() => {
              void toggleTheme();
            }}
          >
            {theme === "high-contrast" ? "Thème sombre" : "Haut contraste"}
          </button>

          <button
            type="button"
            className="btn btn--sm mono-num"
            aria-expanded={jobsDrawerOpen}
            onClick={() => setJobsDrawerOpen(!jobsDrawerOpen)}
          >
            Jobs: {activeCount}
          </button>
        </div>
      </header>

      <div
        className={`cockpit-body${railCollapsed ? " cockpit-body--collapsed" : ""}`}
      >
        <nav className="cockpit-rail" aria-label="Navigation principale">
          <button
            type="button"
            className="rail-toggle"
            aria-expanded={!railCollapsed}
            aria-label={
              railCollapsed
                ? "Déplier le panneau latéral"
                : "Replier le panneau latéral"
            }
            onClick={toggleRail}
          >
            <span aria-hidden="true">{railCollapsed ? "»" : "«"}</span>
            {!railCollapsed && <span>Replier</span>}
          </button>

          {NAV_ITEMS.map((item) => (
            <button
              key={item.id}
              type="button"
              className="rail-nav-btn"
              aria-current={activeView === item.id ? "page" : undefined}
              title={`${item.label} (${item.shortcut})`}
              onClick={() => setActiveView(item.id)}
            >
              <span className="rail-nav-num">{item.num}</span>
              {!railCollapsed && <span>{item.label}</span>}
            </button>
          ))}
        </nav>

        <main className="cockpit-main" tabIndex={-1}>
          {children}
        </main>
      </div>

      {/* Régions d'accessibilité aria-live */}
      <div className="sr-only" aria-live="polite" role="status">
        {politeMessage}
      </div>
      <div className="sr-only" aria-live="assertive" role="alert">
        {assertiveMessage}
      </div>

      <JobsDrawer
        open={jobsDrawerOpen}
        jobs={jobs}
        activeJobId={activeJobId}
        onClose={() => setJobsDrawerOpen(false)}
        onSelectJob={(id) => {
          setActiveJobId(id);
          setActiveView("studio");
          setJobsDrawerOpen(false);
        }}
        onCancelJob={(id) => {
          onCancelJob?.(id);
        }}
      />
    </div>
  );
}

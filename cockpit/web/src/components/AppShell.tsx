import type { ReactElement, ReactNode } from "react";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import type { ViewId } from "../hooks/useKeyboardShortcuts";
import { useNavUi } from "../hooks/useNavUi";
import { useLocksColabTelemetry } from "../hooks/useTelemetry";
import type { JobRecord } from "../types/api";
import { JobsDrawer, resolveRouteForJob } from "./JobsDrawer";
import { KeyboardHelpModal } from "./KeyboardHelpModal";
import { useNativeDialog } from "./ModalDialog";
import { StatusBadge } from "./StatusBadge";

interface NavItem {
  id: ViewId;
  label: string;
  shortcut: string;
  icon: ReactElement;
}

const NAV_ITEMS: readonly NavItem[] = [
  {
    id: "dashboard",
    label: "Tableau de bord",
    shortcut: "g d",
    icon: (
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <rect x="2" y="2" width="5" height="5" rx="1" stroke="currentColor" strokeWidth="1.5" />
        <rect x="9" y="2" width="5" height="5" rx="1" stroke="currentColor" strokeWidth="1.5" />
        <rect x="2" y="9" width="5" height="5" rx="1" stroke="currentColor" strokeWidth="1.5" />
        <rect x="9" y="9" width="5" height="5" rx="1" stroke="currentColor" strokeWidth="1.5" />
      </svg>
    ),
  },
  {
    id: "studio",
    label: "Studio",
    shortcut: "g s",
    icon: (
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="M5 3.5L13 8L5 12.5V3.5Z" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" />
      </svg>
    ),
  },
  {
    id: "experts",
    label: "Experts",
    shortcut: "g e",
    icon: (
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <rect x="4" y="4" width="8" height="8" rx="1.5" stroke="currentColor" strokeWidth="1.5" />
        <path d="M6 1.5V4M10 1.5V4M6 12V14.5M10 12V14.5M1.5 6H4M1.5 10H4M12 6H14.5M12 10H14.5" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
      </svg>
    ),
  },
  {
    id: "benchmarks",
    label: "Benchmarks",
    shortcut: "g b",
    icon: (
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="M2.5 13.5H13.5M4 13.5V8.5M8 13.5V4.5M12 13.5V6.5" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
      </svg>
    ),
  },
  {
    id: "conformance",
    label: "Conformité & .fibc",
    shortcut: "g i",
    icon: (
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="M8 1.5L13.5 4V8.2C13.5 11.2 11.2 13.6 8 14.5C4.8 13.6 2.5 11.2 2.5 8.2V4L8 1.5Z" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" />
        <path d="M5.5 8.2L7.2 10L10.8 6.2" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    ),
  },
  {
    id: "history",
    label: "Historique",
    shortcut: "g h",
    icon: (
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <circle cx="8" cy="8" r="5.8" stroke="currentColor" strokeWidth="1.5" />
        <path d="M8 4.8V8.2L10.6 9.8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
      </svg>
    ),
  },
  {
    id: "architecture",
    label: "Architecture",
    shortcut: "g a",
    icon: (
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <rect x="6" y="1.8" width="4" height="3.2" rx="0.8" stroke="currentColor" strokeWidth="1.4" />
        <rect x="1.8" y="11" width="4" height="3.2" rx="0.8" stroke="currentColor" strokeWidth="1.4" />
        <rect x="10.2" y="11" width="4" height="3.2" rx="0.8" stroke="currentColor" strokeWidth="1.4" />
        <path d="M8 5V8M3.8 11V8H12.2V11" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
      </svg>
    ),
  },
];

function TopbarLockBadges() {
  const { env } = useEnv();
  const { locks } = useLocksColabTelemetry();
  const effectiveLocks = locks ?? env?.locks ?? null;
  const gpuBusy = Boolean(effectiveLocks?.gpu_local_held);
  const ramBusy = Boolean(effectiveLocks?.heavy_ram_held);

  return (
    <div className="topbar-locks">
      <StatusBadge
        variant={gpuBusy ? "running" : "ready"}
        label={gpuBusy ? "GPU Occupé" : "GPU Libre"}
      />
      <StatusBadge
        variant={ramBusy ? "running" : "ready"}
        label={ramBusy ? "RAM Occupée" : "RAM Libre"}
      />
    </div>
  );
}

interface MobileNavDrawerProps {
  open: boolean;
  activeView: ViewId;
  onClose: () => void;
  onSelectView: (view: ViewId) => void;
}

function MobileNavDrawer({
  open,
  activeView,
  onClose,
  onSelectView,
}: MobileNavDrawerProps) {
  const dialogRef = useNativeDialog(open, onClose);
  if (!open) {
    return null;
  }

  return (
    <dialog
      id="mobile-nav-drawer"
      ref={dialogRef}
      className="mobile-nav-dialog"
      aria-label="Menu de navigation"
    >
      <div className="mobile-nav-inner">
        <div className="row justify-between mb-2">
          <strong className="text-sm">Navigation</strong>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            aria-label="Fermer le menu de navigation"
            onClick={onClose}
          >
            Fermer
          </button>
        </div>

        <nav aria-label="Menu mobile" className="stack gap-1">
          {NAV_ITEMS.map((item) => (
            <button
              key={item.id}
              type="button"
              className="rail-nav-btn"
              aria-label={item.label}
              aria-current={activeView === item.id ? "page" : undefined}
              onClick={() => {
                onSelectView(item.id);
                onClose();
              }}
            >
              <span className="rail-nav-icon">{item.icon}</span>
              <span>{item.label}</span>
            </button>
          ))}
        </nav>
      </div>
    </dialog>
  );
}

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
    setExpertTab,
    setConformanceTab,
    theme,
    toggleTheme,
    projectorMode,
    toggleProjectorMode,
    railCollapsed,
    toggleRail,
    mobileNavOpen,
    setMobileNavOpen,
    jobsDrawerOpen,
    setJobsDrawerOpen,
    helpModalOpen,
    setHelpModalOpen,
    politeMessage,
    assertiveMessage,
  } = useNavUi();

  const { jobs, activeJobId, setActiveJobId } = useJobs();

  const activeCount = jobs.filter(
    (j) =>
      j.state === "queued" ||
      j.state === "preflight" ||
      j.state === "waiting_lock" ||
      j.state === "running" ||
      j.state === "verifying" ||
      j.state === "canceling",
  ).length;

  const handleSelectJob = (jobId: string, selectedJob?: JobRecord) => {
    setActiveJobId(jobId);
    const job = selectedJob ?? jobs.find((j) => j.id === jobId);
    if (job) {
      const route = resolveRouteForJob(job);
      if (route.expertTab) {
        setExpertTab(route.expertTab);
      }
      if (route.conformanceTab) {
        setConformanceTab(route.conformanceTab);
      }
      setActiveView(route.view);
    } else {
      setActiveView("studio");
    }
    setJobsDrawerOpen(false);
  };

  return (
    <div className="cockpit-shell">
      <a className="skip-link" href="#main-content">
        Aller au contenu principal
      </a>

      <div className="cockpit-header-wrap">
        <header className="cockpit-topbar">
          <div className="topbar-group">
            <button
              type="button"
              className="btn btn--ghost btn--sm topbar-mobile-menu-btn"
              aria-label="Ouvrir le menu de navigation"
              aria-controls="mobile-nav-drawer"
              aria-expanded={mobileNavOpen}
              onClick={() => setMobileNavOpen(true)}
            >
              <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <path d="M2.5 4H13.5M2.5 8H13.5M2.5 12H13.5" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
              </svg>
            </button>

            <div className="topbar-brand">
              <span className="topbar-brand-mark">FIB</span>
              <span className="topbar-brand-name">Fibonacci Cockpit</span>
            </div>

            <TopbarLockBadges />
          </div>

          <div className="topbar-group">
            {colabBanner ?? <StatusBadge variant="0cu" />}

            <button
              type="button"
              className="btn btn--ghost btn--sm"
              aria-pressed={projectorMode}
              aria-label="Mode projecteur"
              title="Mode projecteur : agrandit la typographie et les graphiques (p)"
              onClick={toggleProjectorMode}
            >
              Projecteur
            </button>

            <button
              type="button"
              className="btn btn--sm"
              aria-pressed={theme === "high-contrast"}
              onClick={() => {
                void toggleTheme();
              }}
            >
              Haut contraste
            </button>

            <button
              type="button"
              className="btn btn--sm mono-num"
              aria-controls="jobs-drawer"
              aria-expanded={jobsDrawerOpen}
              onClick={() => setJobsDrawerOpen(!jobsDrawerOpen)}
            >
              Jobs ({activeCount})
            </button>

            <button
              type="button"
              className="btn btn--ghost btn--sm mono-num"
              aria-label="Aide raccourcis clavier"
              aria-expanded={helpModalOpen}
              onClick={() => setHelpModalOpen(true)}
            >
              ?
            </button>
          </div>
        </header>
      </div>

      <div
        className={`cockpit-body${railCollapsed ? " cockpit-body--collapsed" : ""}`}
      >
        <nav className="cockpit-rail" aria-label="Principale">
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
              aria-label={item.label}
              aria-current={activeView === item.id ? "page" : undefined}
              title={`${item.label} (${item.shortcut})`}
              onClick={() => setActiveView(item.id)}
            >
              <span className="rail-nav-icon">{item.icon}</span>
              {!railCollapsed && <span>{item.label}</span>}
            </button>
          ))}
        </nav>

        <main id="main-content" className="cockpit-main" tabIndex={-1}>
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

      <MobileNavDrawer
        open={mobileNavOpen}
        activeView={activeView}
        onClose={() => setMobileNavOpen(false)}
        onSelectView={setActiveView}
      />

      <JobsDrawer
        open={jobsDrawerOpen}
        jobs={jobs}
        activeJobId={activeJobId}
        onClose={() => setJobsDrawerOpen(false)}
        onSelectJob={handleSelectJob}
        onCancelJob={(id) => {
          onCancelJob?.(id);
        }}
      />

      <KeyboardHelpModal
        open={helpModalOpen}
        onClose={() => setHelpModalOpen(false)}
      />
    </div>
  );
}

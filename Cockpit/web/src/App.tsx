import { useCallback, useEffect, useState, type ReactElement } from 'react';
import type { CockpitApiClient } from './api/client';
import { ErrorBanner } from './components/ErrorBanner';
import {
  CloudIcon,
  CpuIcon,
  DashboardIcon,
  GpuIcon,
  HistoryIcon,
  MenuIcon,
  ShieldIcon,
  SidebarIcon,
  StudioIcon,
} from './components/Icons';
import { JobsDrawer } from './components/JobsDrawer';
import { StatusBadge } from './components/StatusBadge';
import { ThemeToggle } from './components/ThemeToggle';
import { CockpitProvider, useCockpit, type RouteID } from './context/CockpitContext';
import { getEngineAvailability, type EngineAvailability } from './lib/validators';
import { CPUView } from './views/CPUView';
import { ColabView } from './views/ColabView';
import { DashboardView } from './views/DashboardView';
import { GPUView } from './views/GPUView';
import { HistoryView } from './views/HistoryView';
import { StudioView } from './views/StudioView';
import { VerifyView } from './views/VerifyView';

interface NavEntry {
  readonly id: RouteID;
  readonly label: string;
  readonly renderIcon: () => ReactElement;
}

const NAV_ITEMS: readonly NavEntry[] = [
  { id: 'dashboard', label: 'Tableau de bord', renderIcon: () => <DashboardIcon /> },
  { id: 'studio', label: 'Studio comparatif', renderIcon: () => <StudioIcon /> },
  { id: 'cpu', label: 'Expert CPU', renderIcon: () => <CpuIcon /> },
  { id: 'gpu', label: 'Expert GPU', renderIcon: () => <GpuIcon /> },
  { id: 'colab', label: 'Expert Colab', renderIcon: () => <CloudIcon /> },
  { id: 'verify', label: 'Vérification', renderIcon: () => <ShieldIcon /> },
  { id: 'history', label: 'Historique', renderIcon: () => <HistoryIcon /> },
];

const VALID_ROUTES = new Set<RouteID>(NAV_ITEMS.map((item) => item.id));

export function parseRouteFromHash(hash: string): RouteID {
  const cleaned = hash.replace(/^#\/?/, '').trim().toLowerCase() as RouteID;
  if (VALID_ROUTES.has(cleaned)) {
    return cleaned;
  }
  return 'dashboard';
}

function engineBadgeProps(avail: EngineAvailability): { status: string; label: string } {
  switch (avail) {
    case 'ready':
      return { status: 'ok', label: 'OK' };
    case 'unbuilt':
      return { status: 'warning', label: 'À compiler' };
    case 'missing':
      return { status: 'missing', label: 'Absent' };
    default:
      return { status: 'muted', label: '…' };
  }
}

function CockpitShell({ route }: { route: RouteID }): ReactElement {
  const {
    health,
    discovery,
    colabStatus,
    jobs,
    progressMap,
    sseState,
    criticalError,
    announcement,
    drawerOpen,
    setDrawerOpen,
    setActiveJobId,
    navigate,
    announce,
    clearCriticalError,
    cancelJob,
    stopColab,
  } = useCockpit();

  const [mobileMenuOpen, setMobileMenuOpen] = useState<boolean>(false);
  const [sidebarCollapsed, setSidebarCollapsed] = useState<boolean>(false);

  useEffect(() => {
    if (!mobileMenuOpen) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === 'Escape') {
        setMobileMenuOpen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [mobileMenuOpen]);

  const runningCount = jobs.filter((j) => j.status === 'running' || j.status === 'queued').length;
  const activeColabSessions = colabStatus?.sessions ?? [];
  const colabOrphans = colabStatus?.orphans ?? [];
  const emergencyStopCount = activeColabSessions.length + colabOrphans.length;
  const cpuBadge = engineBadgeProps(getEngineAvailability(discovery?.engines.cpu));
  const gpuBadge = engineBadgeProps(getEngineAvailability(discovery?.engines.gpu));
  const colabBadge = engineBadgeProps(getEngineAvailability(discovery?.engines.colab));

  const renderView = (): ReactElement => {
    switch (route) {
      case 'dashboard':
        return <DashboardView />;
      case 'studio':
        return <StudioView />;
      case 'cpu':
        return <CPUView />;
      case 'gpu':
        return <GPUView />;
      case 'colab':
        return <ColabView />;
      case 'verify':
        return <VerifyView />;
      case 'history':
        return <HistoryView />;
    }
  };

  return (
    <div className="app-shell">
      <a href="#main-content" className="skip-link">
        Aller au contenu principal
      </a>

      <header className="topbar" aria-label="Barre supérieure de supervision">
        <div className="topbar-group">
          <button
            type="button"
            className="btn btn-ghost btn-sm nav-mobile-toggle"
            aria-expanded={mobileMenuOpen}
            aria-controls="cockpit-sidenav"
            onClick={() => setMobileMenuOpen((prev) => !prev)}
          >
            <MenuIcon />
            <span>Menu</span>
          </button>

          <button
            type="button"
            className="btn btn-ghost btn-sm nav-desktop-toggle"
            aria-expanded={!sidebarCollapsed}
            aria-controls="cockpit-sidenav"
            aria-label={sidebarCollapsed ? 'Déplier la barre latérale' : 'Replier la barre latérale'}
            title={sidebarCollapsed ? 'Déplier la barre latérale' : 'Replier la barre latérale'}
            onClick={() => setSidebarCollapsed((prev) => !prev)}
          >
            <SidebarIcon />
          </button>

          <a
            href="#dashboard"
            className="topbar-brand"
            onClick={(e) => {
              e.preventDefault();
              navigate('dashboard');
            }}
          >
            <span className="topbar-brand-mark" aria-hidden="true">
              F
            </span>
            <span>FibCockpit</span>
            {health && <span className="topbar-version">v{health.version}</span>}
          </a>

          <StatusBadge status={sseState} />

          <div className="topbar-group" aria-label="Santé des 3 moteurs">
            <span className="topbar-pill">
              <span>CPU</span>
              <StatusBadge status={cpuBadge.status} label={cpuBadge.label} />
            </span>
            <span className="topbar-pill">
              <span>GPU</span>
              <StatusBadge status={gpuBadge.status} label={gpuBadge.label} />
            </span>
            <span className="topbar-pill">
              <span>Colab</span>
              <StatusBadge status={colabBadge.status} label={colabBadge.label} />
            </span>
          </div>
        </div>

        <div className="topbar-group">
          <span className="topbar-pill tabular-nums" aria-label="Solde et sessions Colab">
            <span>CU</span>
            <span className="topbar-pill-value text-accent">
              {colabStatus ? colabStatus.usage_balance_cu.toFixed(2) : '—'}
            </span>
            <span>· Sessions</span>
            <span className="topbar-pill-value">{activeColabSessions.length}</span>
          </span>

          <button
            type="button"
            className="btn btn-danger btn-sm"
            title="Arrêt d'urgence Google Colab (0 CU)"
            onClick={() => void stopColab({ scope: 'all' })}
          >
            {emergencyStopCount > 0 ? `Stop all (${emergencyStopCount})` : 'Stop all (0 CU)'}
          </button>

          <button
            type="button"
            className="btn btn-secondary btn-sm tabular-nums"
            onClick={() => setDrawerOpen(!drawerOpen)}
            aria-expanded={drawerOpen}
          >
            {runningCount === 1 ? 'Jobs (1 actif)' : `Jobs (${runningCount} actifs)`}
          </button>

          <ThemeToggle onAnnounce={announce} />
        </div>
      </header>

      <div className={`app-body${sidebarCollapsed ? ' app-body-collapsed' : ''}`}>
        <aside
          id="cockpit-sidenav"
          className={`sidebar${mobileMenuOpen ? ' sidebar-open' : ''}`}
          aria-label="Navigation principale"
        >
          {mobileMenuOpen && (
            <div className="sidebar-mobile-header">
              <span className="text-xs text-muted">Navigation</span>
              <button
                type="button"
                className="btn btn-ghost btn-sm nav-mobile-close"
                aria-label="Fermer le menu"
                onClick={() => setMobileMenuOpen(false)}
              >
                Fermer
              </button>
            </div>
          )}
          <nav aria-label="Vues du cockpit">
            <ul className="sidenav-list">
              {NAV_ITEMS.map((item) => {
                const current = route === item.id;
                return (
                  <li key={item.id}>
                    <a
                      href={`#${item.id}`}
                      className="sidenav-link"
                      aria-current={current ? 'page' : undefined}
                      onClick={(e) => {
                        e.preventDefault();
                        navigate(item.id);
                        setMobileMenuOpen(false);
                      }}
                    >
                      {item.renderIcon()}
                      <span>{item.label}</span>
                    </a>
                  </li>
                );
              })}
            </ul>
          </nav>

          <div className="sidebar-footer">
            <span>127.0.0.1 · Hors-ligne strict</span>
            <span>Politique D-08 · 0 CU par défaut</span>
          </div>
        </aside>

        <main id="main-content" className="main-stage" tabIndex={-1}>
          {criticalError && (
            <ErrorBanner
              title="Erreur critique"
              message={criticalError}
              severity="danger"
              onDismiss={clearCriticalError}
            />
          )}

          {colabOrphans.length > 0 && (
            <ErrorBanner
              title={`Alerte orphelins Colab (${colabOrphans.length})`}
              message={`Sessions orphelines détectées : ${colabOrphans.map((o) => o.name).join(', ')}.`}
              severity="danger"
              actionLabel="Purger orphelins (0 CU)"
              onAction={() => void stopColab({ scope: 'orphans' })}
            />
          )}

          {renderView()}
        </main>
      </div>

      <JobsDrawer
        open={drawerOpen}
        jobs={jobs}
        progressMap={progressMap}
        onClose={() => setDrawerOpen(false)}
        onCancelJob={(id) => void cancelJob(id)}
        onSelectJob={(id) => {
          setActiveJobId(id);
          setDrawerOpen(false);
          navigate('studio');
        }}
      />

      <div className="sr-only" aria-live="polite" aria-atomic="true">
        {announcement}
      </div>
    </div>
  );
}

export interface AppProps {
  apiClient?: CockpitApiClient;
  initialRoute?: RouteID;
  enableSSE?: boolean;
}

export function App({ apiClient, initialRoute, enableSSE = true }: AppProps): ReactElement {
  const [route, setRoute] = useState<RouteID>(() =>
    initialRoute ?? parseRouteFromHash(typeof window !== 'undefined' ? window.location.hash : ''),
  );

  const navigate = useCallback((next: RouteID) => {
    setRoute(next);
    if (typeof window !== 'undefined') {
      const targetHash = `#${next}`;
      if (window.location.hash !== targetHash) {
        window.location.hash = targetHash;
      }
    }
  }, []);

  useEffect(() => {
    if (typeof window === 'undefined') {
      return;
    }
    const onHashChange = (): void => {
      setRoute(parseRouteFromHash(window.location.hash));
    };
    window.addEventListener('hashchange', onHashChange);
    return () => {
      window.removeEventListener('hashchange', onHashChange);
    };
  }, []);

  return (
    <CockpitProvider
      {...(apiClient ? { apiClient } : {})}
      navigate={navigate}
      enableSSE={enableSSE}
    >
      <CockpitShell route={route} />
    </CockpitProvider>
  );
}

export default App;

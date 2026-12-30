import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactElement,
  type ReactNode,
} from 'react';
import { ApiError, CockpitApiClient, defaultApiClient } from '../api/client';
import { CockpitSSEClient } from '../api/sse';
import type { LogEntry } from '../components/LogViewer';
import type {
  BuildTarget,
  ColabStatusDTO,
  ColabStopRequest,
  CreateJobRequest,
  DiscoveryDTO,
  DoctorDTO,
  HealthDTO,
  JobDTO,
  JobStatus,
} from '../types/api';
import type { CockpitSSEEvent, SSEConnectionState, SSETargetProgressPayload } from '../types/sse';

export type RouteID = 'dashboard' | 'studio' | 'cpu' | 'gpu' | 'colab' | 'verify' | 'history';

export interface CockpitContextValue {
  api: CockpitApiClient;
  health: HealthDTO | null;
  discovery: DiscoveryDTO | null;
  doctor: DoctorDTO | null;
  colabStatus: ColabStatusDTO | null;
  jobs: JobDTO[];
  progressMap: Readonly<Record<string, SSETargetProgressPayload>>;
  logsByJob: Readonly<Record<string, LogEntry[]>>;
  sseState: SSEConnectionState;
  loadingInitial: boolean;
  criticalError: string | null;
  announcement: string;
  activeJobId: string | null;
  drawerOpen: boolean;
  setActiveJobId: (jobId: string | null) => void;
  setDrawerOpen: (open: boolean) => void;
  navigate: (route: RouteID) => void;
  announce: (msg: string) => void;
  clearCriticalError: () => void;
  reportError: (err: unknown, fallback?: string) => void;
  refreshAll: () => Promise<void>;
  refreshDiscovery: () => Promise<void>;
  refreshDoctor: () => Promise<void>;
  refreshColabStatus: () => Promise<void>;
  triggerBuild: (target: BuildTarget) => Promise<JobDTO | null>;
  submitJob: (req: CreateJobRequest) => Promise<JobDTO | null>;
  cancelJob: (jobId: string) => Promise<void>;
  stopColab: (req: ColabStopRequest) => Promise<void>;
}

const CockpitContext = createContext<CockpitContextValue | null>(null);

export function formatErrorMessage(err: unknown, fallback = 'Erreur inattendue.'): string {
  if (err instanceof ApiError) {
    return `${err.message} (${err.code})`;
  }
  if (err instanceof Error && err.message) {
    return err.message;
  }
  return fallback;
}

const JOB_STATUS_RANK: Readonly<Record<JobStatus, number>> = {
  queued: 0,
  running: 1,
  completed: 2,
  failed: 2,
  canceled: 2,
};

function jobStatusRank(status: JobStatus): number {
  return JOB_STATUS_RANK[status] ?? 0;
}

function countTargetsAtLeast(job: JobDTO, minRank: number): number {
  let count = 0;
  for (const target of job.targets) {
    if (jobStatusRank(target.status) >= minRank) {
      count += 1;
    }
  }
  return count;
}

/**
 * Monotonic merge between two snapshots of the same job:
 * queued (0) < running (1) < completed|failed|canceled (2).
 * Prevents a slower HTTP 202 response or stale snapshot from regressing a fast
 * job that already advanced or completed via live SSE.
 */
export function selectMoreAdvancedJob(existing: JobDTO, incoming: JobDTO): JobDTO {
  const existingRank = jobStatusRank(existing.status);
  const incomingRank = jobStatusRank(incoming.status);
  if (incomingRank < existingRank) {
    return existing;
  }
  if (incomingRank > existingRank) {
    return incoming;
  }
  if (existingRank >= 2) {
    if (existing.finished_at && !incoming.finished_at) {
      return existing;
    }
    return incoming;
  }
  const existingTerminal = countTargetsAtLeast(existing, 2);
  const incomingTerminal = countTargetsAtLeast(incoming, 2);
  if (incomingTerminal < existingTerminal) {
    return existing;
  }
  const existingActive = countTargetsAtLeast(existing, 1);
  const incomingActive = countTargetsAtLeast(incoming, 1);
  if (incomingActive < existingActive) {
    return existing;
  }
  return incoming;
}

export function mergeJobList(prev: readonly JobDTO[], incoming: JobDTO): JobDTO[] {
  const idx = prev.findIndex((j) => j.job_id === incoming.job_id);
  if (idx === -1) {
    return [incoming, ...prev].slice(0, 100);
  }
  const copy = prev.slice();
  const existing = copy[idx]!;
  copy[idx] = selectMoreAdvancedJob(existing, incoming);
  return copy;
}

export function mergeJobBatch(prev: readonly JobDTO[], incomingList: readonly JobDTO[]): JobDTO[] {
  const byId = new Map<string, JobDTO>();
  for (const job of prev) {
    byId.set(job.job_id, job);
  }
  const orderedIds: string[] = [];
  const seen = new Set<string>();
  for (const incoming of incomingList) {
    const existing = byId.get(incoming.job_id);
    const merged = existing ? selectMoreAdvancedJob(existing, incoming) : incoming;
    byId.set(incoming.job_id, merged);
    if (!seen.has(incoming.job_id)) {
      seen.add(incoming.job_id);
      orderedIds.push(incoming.job_id);
    }
  }
  for (const job of prev) {
    if (!seen.has(job.job_id)) {
      seen.add(job.job_id);
      orderedIds.push(job.job_id);
    }
  }
  return orderedIds.slice(0, 100).map((id) => byId.get(id)!);
}

export function collectJobLogs(
  job: JobDTO | undefined,
  liveEntries: readonly LogEntry[] | undefined,
): LogEntry[] {
  if (liveEntries && liveEntries.length > 0) {
    return [...liveEntries];
  }
  if (!job) {
    return [];
  }
  const entries: LogEntry[] = [];
  for (const target of job.targets) {
    for (const raw of target.logs ?? []) {
      if (typeof raw === 'string') {
        entries.push({ targetId: target.target_id, stream: 'stdout', line: raw });
      } else {
        entries.push({
          targetId: target.target_id,
          stream: raw.stream === 'stderr' ? 'stderr' : 'stdout',
          line: raw.line,
        });
      }
    }
  }
  return entries;
}

export interface CockpitProviderProps {
  children: ReactNode;
  apiClient?: CockpitApiClient;
  navigate: (route: RouteID) => void;
  enableSSE?: boolean;
}

export function CockpitProvider({
  children,
  apiClient = defaultApiClient,
  navigate,
  enableSSE = true,
}: CockpitProviderProps): ReactElement {
  const [health, setHealth] = useState<HealthDTO | null>(null);
  const [discovery, setDiscovery] = useState<DiscoveryDTO | null>(null);
  const [doctor, setDoctor] = useState<DoctorDTO | null>(null);
  const [colabStatus, setColabStatus] = useState<ColabStatusDTO | null>(null);
  const [jobs, setJobs] = useState<JobDTO[]>([]);
  const [progressMap, setProgressMap] = useState<Record<string, SSETargetProgressPayload>>({});
  const [logsByJob, setLogsByJob] = useState<Record<string, LogEntry[]>>({});
  const [sseState, setSseState] = useState<SSEConnectionState>(enableSSE ? 'connecting' : 'closed');
  const [loadingInitial, setLoadingInitial] = useState<boolean>(true);
  const [criticalError, setCriticalError] = useState<string | null>(null);
  const [announcement, setAnnouncement] = useState<string>('');
  const [activeJobId, setActiveJobId] = useState<string | null>(null);
  const [drawerOpen, setDrawerOpen] = useState<boolean>(false);

  const announceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const mountedRef = useRef<boolean>(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (announceTimerRef.current !== null) {
        clearTimeout(announceTimerRef.current);
      }
    };
  }, []);

  const announce = useCallback((msg: string) => {
    if (announceTimerRef.current !== null) {
      clearTimeout(announceTimerRef.current);
    }
    announceTimerRef.current = setTimeout(() => {
      if (mountedRef.current) {
        setAnnouncement(msg);
      }
      announceTimerRef.current = null;
    }, 60);
  }, []);

  const clearCriticalError = useCallback(() => {
    setCriticalError(null);
  }, []);

  const reportError = useCallback(
    (err: unknown, fallback = 'Erreur de communication avec le serveur FibCockpit.') => {
      if (err instanceof DOMException && err.name === 'AbortError') {
        return;
      }
      if (!mountedRef.current) {
        return;
      }
      const msg = formatErrorMessage(err, fallback);
      setCriticalError(msg);
      announce(msg);
    },
    [announce],
  );

  const refreshDiscovery = useCallback(async () => {
    try {
      const data = await apiClient.getDiscovery();
      setDiscovery(data);
    } catch (err) {
      reportError(err, 'Échec de la découverte des moteurs.');
    }
  }, [apiClient, reportError]);

  const refreshDoctor = useCallback(async () => {
    try {
      const data = await apiClient.getDoctor();
      setDoctor(data);
      if (data.colab) {
        setColabStatus(data.colab);
      }
      announce('Diagnostic matériel et Colab (0 CU) actualisé.');
    } catch (err) {
      reportError(err, 'Échec du diagnostic matériel.');
    }
  }, [apiClient, announce, reportError]);

  const refreshColabStatus = useCallback(async () => {
    try {
      const data = await apiClient.getColabStatus();
      setColabStatus(data);
      announce('Statut Google Colab (0 CU) actualisé.');
    } catch (err) {
      reportError(err, 'Échec de la sonde Google Colab (0 CU).');
    }
  }, [apiClient, announce, reportError]);

  const refreshAll = useCallback(async () => {
    setLoadingInitial(true);
    const healthPromise = apiClient.getHealth().then((data) => {
      if (mountedRef.current) {
        setHealth(data);
      }
      return data;
    });
    const discPromise = apiClient.getDiscovery().then((data) => {
      if (mountedRef.current) {
        setDiscovery(data);
      }
      return data;
    });
    const jobsPromise = apiClient.listJobs('all', 50).then((data) => {
      if (mountedRef.current) {
        setJobs((prev) => mergeJobBatch(prev, data.jobs ?? []));
      }
      return data;
    });
    const docPromise = apiClient.getDoctor().then((data) => {
      if (mountedRef.current) {
        setDoctor(data);
        if (data.colab) {
          setColabStatus(data.colab);
        }
      }
      return data;
    });

    const results = await Promise.allSettled([healthPromise, discPromise, docPromise, jobsPromise]);
    if (!mountedRef.current) {
      return;
    }
    const firstFailure = results.find(
      (r): r is PromiseRejectedResult => r.status === 'rejected',
    );
    if (firstFailure) {
      reportError(firstFailure.reason, 'Impossible de charger toutes les données initiales.');
    } else {
      setCriticalError(null);
    }
    setLoadingInitial(false);
  }, [apiClient, reportError]);

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  const handleSSEEvent = useCallback(
    (evt: CockpitSSEEvent) => {
      switch (evt.type) {
        case 'snapshot':
          if (Array.isArray(evt.data.jobs)) {
            setJobs((prev) => mergeJobBatch(prev, evt.data.jobs));
          }
          if (evt.data.colab) {
            setColabStatus(evt.data.colab);
          }
          break;
        case 'job.updated':
          setJobs((prev) => mergeJobList(prev, evt.data));
          if (evt.data.status === 'completed' || evt.data.status === 'failed' || evt.data.status === 'canceled') {
            announce(`Job ${evt.data.job_id} : ${evt.data.status}.`);
          }
          break;
        case 'target.progress': {
          const key = `${evt.data.job_id}:${evt.data.target_id}`;
          setProgressMap((prev) => ({ ...prev, [key]: evt.data }));
          break;
        }
        case 'target.log': {
          const entry: LogEntry = {
            targetId: evt.data.target_id,
            stream: evt.data.stream,
            line: evt.data.line,
          };
          setLogsByJob((prev) => {
            const existing = prev[evt.data.job_id] ?? [];
            const next = [...existing, entry].slice(-500);
            return { ...prev, [evt.data.job_id]: next };
          });
          break;
        }
        case 'colab.status':
          setColabStatus(evt.data);
          break;
      }
    },
    [announce],
  );

  useEffect(() => {
    if (!enableSSE) {
      return;
    }
    const client = new CockpitSSEClient({
      onEvent: handleSSEEvent,
      onStateChange: setSseState,
    });
    client.start();
    return () => {
      client.stop();
    };
  }, [enableSSE, handleSSEEvent]);

  const triggerBuild = useCallback(
    async (target: BuildTarget): Promise<JobDTO | null> => {
      try {
        const job = await apiClient.triggerBuild(target);
        setJobs((prev) => mergeJobList(prev, job));
        setActiveJobId(job.job_id);
        setDrawerOpen(true);
        announce(`Build local ${target} (0 CU) lancé : ${job.job_id}.`);
        return job;
      } catch (err) {
        reportError(err, `Échec du lancement du build ${target}.`);
        return null;
      }
    },
    [apiClient, announce, reportError],
  );

  const submitJob = useCallback(
    async (req: CreateJobRequest): Promise<JobDTO | null> => {
      try {
        const job = await apiClient.createJob(req);
        setJobs((prev) => mergeJobList(prev, job));
        setActiveJobId(job.job_id);
        announce(`Job ${job.job_id} mis en file.`);
        return job;
      } catch (err) {
        reportError(err, 'Échec de soumission du job.');
        return null;
      }
    },
    [apiClient, announce, reportError],
  );

  const cancelJob = useCallback(
    async (jobId: string): Promise<void> => {
      try {
        const updated = await apiClient.cancelJob(jobId);
        setJobs((prev) => mergeJobList(prev, updated));
        announce(`Annulation demandée pour ${jobId}.`);
      } catch (err) {
        reportError(err, `Impossible d'annuler ${jobId}.`);
      }
    },
    [apiClient, announce, reportError],
  );

  const stopColab = useCallback(
    async (req: ColabStopRequest): Promise<void> => {
      try {
        const res = await apiClient.colabStop(req);
        if (!res.ok && res.error) {
          setCriticalError(res.error);
          return;
        }
        announce(
          `Coupe-circuit Colab (${req.scope}) exécuté : ${res.stopped.length} session(s) arrêtée(s).`,
        );
        await refreshColabStatus();
      } catch (err) {
        reportError(err, "Échec de l'arrêt Colab (0 CU).");
      }
    },
    [apiClient, announce, refreshColabStatus, reportError],
  );

  const value = useMemo<CockpitContextValue>(
    () => ({
      api: apiClient,
      health,
      discovery,
      doctor,
      colabStatus,
      jobs,
      progressMap,
      logsByJob,
      sseState,
      loadingInitial,
      criticalError,
      announcement,
      activeJobId,
      drawerOpen,
      setActiveJobId,
      setDrawerOpen,
      navigate,
      announce,
      clearCriticalError,
      reportError,
      refreshAll,
      refreshDiscovery,
      refreshDoctor,
      refreshColabStatus,
      triggerBuild,
      submitJob,
      cancelJob,
      stopColab,
    }),
    [
      apiClient,
      health,
      discovery,
      doctor,
      colabStatus,
      jobs,
      progressMap,
      logsByJob,
      sseState,
      loadingInitial,
      criticalError,
      announcement,
      activeJobId,
      drawerOpen,
      navigate,
      announce,
      clearCriticalError,
      reportError,
      refreshAll,
      refreshDiscovery,
      refreshDoctor,
      refreshColabStatus,
      triggerBuild,
      submitJob,
      cancelJob,
      stopColab,
    ],
  );

  return <CockpitContext.Provider value={value}>{children}</CockpitContext.Provider>;
}

export function useCockpit(): CockpitContextValue {
  const ctx = useContext(CockpitContext);
  if (!ctx) {
    throw new Error('useCockpit doit être utilisé à l’intérieur de CockpitProvider.');
  }
  return ctx;
}

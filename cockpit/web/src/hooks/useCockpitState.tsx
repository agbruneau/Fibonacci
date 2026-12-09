import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { cockpitApi } from "../api/client";
import type {
  CockpitTheme,
  EnvSnapshot,
  JobRecord,
  RunRequest,
} from "../types/api";
import type { ViewId } from "./useKeyboardShortcuts";

export interface CockpitStateValue {
  activeView: ViewId;
  setActiveView: (view: ViewId) => void;
  theme: CockpitTheme;
  setTheme: (theme: CockpitTheme) => Promise<void>;
  toggleTheme: () => Promise<void>;
  railCollapsed: boolean;
  toggleRail: () => void;
  jobsDrawerOpen: boolean;
  setJobsDrawerOpen: (open: boolean) => void;
  activeJobId: string | null;
  setActiveJobId: (jobId: string | null) => void;
  env: EnvSnapshot | null;
  setEnv: (env: EnvSnapshot | null) => void;
  refreshEnv: () => Promise<void>;
  jobs: JobRecord[];
  setJobs: (jobs: JobRecord[]) => void;
  refreshJobs: () => Promise<void>;
  logPaused: boolean;
  setLogPaused: (paused: boolean) => void;
  toggleLogPause: () => void;
  studioPreset: Partial<RunRequest> | null;
  launchStudioPreset: (preset: Partial<RunRequest>) => void;
  replayInStudio: (preset: Partial<RunRequest>) => void;
  clearStudioPreset: () => void;
  colabEnabled: boolean;
  setColabEnabled: (enabled: boolean) => void;
  politeMessage: string;
  assertiveMessage: string;
  announcePolite: (msg: string) => void;
  announceAssertive: (msg: string) => void;
}

const CockpitContext = createContext<CockpitStateValue | null>(null);

export interface CockpitProviderProps {
  children: ReactNode;
  initialView?: ViewId;
  initialTheme?: CockpitTheme;
  initialEnv?: EnvSnapshot | null;
  initialJobs?: JobRecord[];
}

export function CockpitProvider({
  children,
  initialView = "dashboard",
  initialTheme = "dark",
  initialEnv = null,
  initialJobs = [],
}: CockpitProviderProps) {
  const [activeView, setActiveView] = useState<ViewId>(initialView);
  const [theme, setThemeState] = useState<CockpitTheme>(initialTheme);
  const [railCollapsed, setRailCollapsed] = useState(false);
  const [jobsDrawerOpen, setJobsDrawerOpen] = useState(false);
  const [activeJobId, setActiveJobId] = useState<string | null>(null);
  const [env, setEnv] = useState<EnvSnapshot | null>(initialEnv);
  const [jobs, setJobs] = useState<JobRecord[]>(initialJobs);
  const [logPaused, setLogPaused] = useState(false);
  const [studioPreset, setStudioPreset] = useState<Partial<RunRequest> | null>(
    null,
  );
  const [colabEnabled, setColabEnabled] = useState<boolean>(
    initialEnv?.colab_enabled ?? false,
  );
  const [politeMessage, setPoliteMessage] = useState("");
  const [assertiveMessage, setAssertiveMessage] = useState("");

  useEffect(() => {
    if (env) {
      setColabEnabled(env.colab_enabled);
    }
  }, [env]);

  useEffect(() => {
    if (typeof document !== "undefined") {
      if (theme === "high-contrast") {
        document.documentElement.setAttribute("data-theme", "high-contrast");
      } else {
        document.documentElement.removeAttribute("data-theme");
      }
    }
  }, [theme]);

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

  const toggleLogPause = useCallback(() => {
    setLogPaused((prev) => !prev);
  }, []);

  const refreshEnv = useCallback(async () => {
    const snapshot = await cockpitApi.refreshEnv();
    setEnv(snapshot);
  }, []);

  const refreshJobs = useCallback(async () => {
    const data = await cockpitApi.listJobs();
    setJobs(data.jobs);
  }, []);

  const launchStudioPreset = useCallback((preset: Partial<RunRequest>) => {
    setStudioPreset(preset);
    setActiveView("studio");
  }, []);

  const clearStudioPreset = useCallback(() => {
    setStudioPreset(null);
  }, []);

  const announcePolite = useCallback((msg: string) => {
    setPoliteMessage(msg);
  }, []);

  const announceAssertive = useCallback((msg: string) => {
    setAssertiveMessage(msg);
  }, []);

  const value = useMemo<CockpitStateValue>(
    () => ({
      activeView,
      setActiveView,
      theme,
      setTheme,
      toggleTheme,
      railCollapsed,
      toggleRail,
      jobsDrawerOpen,
      setJobsDrawerOpen,
      activeJobId,
      setActiveJobId,
      env,
      setEnv,
      refreshEnv,
      jobs,
      setJobs,
      refreshJobs,
      logPaused,
      setLogPaused,
      toggleLogPause,
      studioPreset,
      launchStudioPreset,
      replayInStudio: launchStudioPreset,
      clearStudioPreset,
      colabEnabled,
      setColabEnabled,
      politeMessage,
      assertiveMessage,
      announcePolite,
      announceAssertive,
    }),
    [
      activeView,
      theme,
      setTheme,
      toggleTheme,
      railCollapsed,
      toggleRail,
      jobsDrawerOpen,
      activeJobId,
      env,
      refreshEnv,
      jobs,
      refreshJobs,
      logPaused,
      toggleLogPause,
      studioPreset,
      launchStudioPreset,
      clearStudioPreset,
      colabEnabled,
      politeMessage,
      assertiveMessage,
      announcePolite,
      announceAssertive,
    ],
  );

  return (
    <CockpitContext.Provider value={value}>{children}</CockpitContext.Provider>
  );
}

export function useCockpitState(): CockpitStateValue {
  const ctx = useContext(CockpitContext);
  if (!ctx) {
    throw new Error("useCockpitState must be used inside CockpitProvider");
  }
  return ctx;
}

import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { cockpitApi } from "../api/client";
import type { JobRecord } from "../types/api";

export interface JobsStateValue {
  jobs: JobRecord[];
  setJobs: (jobs: JobRecord[]) => void;
  refreshJobs: () => Promise<void>;
  activeJobId: string | null;
  setActiveJobId: (jobId: string | null) => void;
}

const JobsContext = createContext<JobsStateValue | null>(null);

export interface JobsProviderProps {
  children: ReactNode;
  initialJobs?: JobRecord[];
}

export function JobsProvider({
  children,
  initialJobs = [],
}: JobsProviderProps) {
  const [jobs, setJobs] = useState<JobRecord[]>(initialJobs);
  const [activeJobId, setActiveJobId] = useState<string | null>(null);

  const refreshJobs = useCallback(async () => {
    const data = await cockpitApi.listJobs();
    setJobs(data.jobs);
  }, []);

  const value = useMemo<JobsStateValue>(
    () => ({
      jobs,
      setJobs,
      refreshJobs,
      activeJobId,
      setActiveJobId,
    }),
    [jobs, refreshJobs, activeJobId],
  );

  return <JobsContext.Provider value={value}>{children}</JobsContext.Provider>;
}

export function useJobs(): JobsStateValue {
  const ctx = useContext(JobsContext);
  if (!ctx) {
    throw new Error("useJobs must be used inside JobsProvider");
  }
  return ctx;
}

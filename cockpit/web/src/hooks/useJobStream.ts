import { useCallback, useEffect, useRef, useState } from "react";
import { connectSseStream, type SseOptions } from "../api/sse";
import { LogRingBuffer, type LogEntry } from "../lib/ringBuffer";
import type {
  JobRecord,
  TargetExecutionResult,
  TargetID,
} from "../types/api";
import type {
  BenchIterationEventPayload,
  JobCompletedEventPayload,
  JobStateEventPayload,
  ParityEvaluatedEventPayload,
  SseConnectionState,
  SuiteTestEventPayload,
  TargetLogEventPayload,
  TargetPhaseEventPayload,
  TargetProgressEventPayload,
  TargetStartedEventPayload,
  TelemetryGpuEventPayload,
} from "../types/sse";

const MAX_LOG_LINES = 10_000;
const MAX_GPU_SAMPLES = 60;

export interface TargetLiveProgress {
  target_id: TargetID;
  phase?: string;
  detail?: string;
  command_preview?: string;
  started_at?: string;
  elapsed_ms?: number;
  bytes_streamed?: string;
  frames_validated?: number;
  progress_supported?: boolean;
}

export interface JobStreamState {
  job: JobRecord | null;
  connectionState: SseConnectionState;
  isDegraded: boolean;
  locksHeld: string[];
  queuePosition: number;
  targetProgress: Partial<Record<TargetID, TargetLiveProgress>>;
  logs: readonly LogEntry[];
  droppedLogCount: number;
  paused: boolean;
  setPaused: (paused: boolean) => void;
  clearLogs: () => void;
  gpuSamples: readonly TelemetryGpuEventPayload[];
  suiteTests: readonly SuiteTestEventPayload[];
  benchIterations: readonly BenchIterationEventPayload[];
}

export interface UseJobStreamOptions {
  paused?: boolean;
  sseOpts?: SseOptions;
  connectFn?: typeof connectSseStream;
}

function upsertTargetResult(
  existing: TargetExecutionResult[],
  incoming: TargetExecutionResult,
): TargetExecutionResult[] {
  const idx = existing.findIndex((r) => r.target_id === incoming.target_id);
  if (idx === -1) {
    return [...existing, incoming];
  }
  const copy = [...existing];
  copy[idx] = incoming;
  return copy;
}

export function useJobStream(
  jobId: string | null,
  opts: UseJobStreamOptions = {},
): JobStreamState {
  const connectFn = opts.connectFn ?? connectSseStream;
  const ringRef = useRef<LogRingBuffer<LogEntry>>(
    new LogRingBuffer<LogEntry>(MAX_LOG_LINES),
  );
  const logSeqRef = useRef(0);

  const [job, setJob] = useState<JobRecord | null>(null);
  const [connectionState, setConnectionState] =
    useState<SseConnectionState>("closed");
  const [locksHeld, setLocksHeld] = useState<string[]>([]);
  const [queuePosition, setQueuePosition] = useState(0);
  const [targetProgress, setTargetProgress] = useState<
    Partial<Record<TargetID, TargetLiveProgress>>
  >({});
  const [logs, setLogs] = useState<readonly LogEntry[]>([]);
  const [droppedLogCount, setDroppedLogCount] = useState(0);
  const [internalPaused, setInternalPaused] = useState(opts.paused ?? false);
  const [gpuSamples, setGpuSamples] = useState<TelemetryGpuEventPayload[]>([]);
  const [suiteTests, setSuiteTests] = useState<SuiteTestEventPayload[]>([]);
  const [benchIterations, setBenchIterations] = useState<
    BenchIterationEventPayload[]
  >([]);

  const paused = opts.paused ?? internalPaused;

  useEffect(() => {
    ringRef.current.setPaused(paused);
    setLogs(ringRef.current.getVisible());
  }, [paused]);

  const setPaused = useCallback((next: boolean) => {
    setInternalPaused(next);
    ringRef.current.setPaused(next);
    setLogs(ringRef.current.getVisible());
  }, []);

  const clearLogs = useCallback(() => {
    ringRef.current.clear();
    setLogs([]);
    setDroppedLogCount(0);
  }, []);

  useEffect(() => {
    ringRef.current = new LogRingBuffer<LogEntry>(MAX_LOG_LINES);
    ringRef.current.setPaused(paused);
    logSeqRef.current = 0;
    setLogs([]);
    setDroppedLogCount(0);
    setTargetProgress({});
    setGpuSamples([]);
    setSuiteTests([]);
    setBenchIterations([]);
    setLocksHeld([]);
    setQueuePosition(0);

    if (!jobId) {
      setJob(null);
      setConnectionState("closed");
      return;
    }

    setJob({
      id: jobId,
      kind: "run",
      state: "queued",
      created_at: new Date().toISOString(),
      request: null,
      results: [],
      total_cu_delta: 0,
    });

    const conn = connectFn(
      `/api/v1/jobs/${encodeURIComponent(jobId)}/events`,
      {
        onStateChange: setConnectionState,
        onSnapshot(snapshot) {
          // Remplacement atomique sans duplication des résultats déjà reçus
          setJob(snapshot);
        },
        onEvent(event, data) {
          if (!data || typeof data !== "object") {
            return;
          }
          switch (event) {
            case "job.state": {
              const payload = data as JobStateEventPayload;
              setLocksHeld(payload.locks_held ?? []);
              setQueuePosition(payload.queue_position ?? 0);
              setJob((prev) =>
                prev
                  ? { ...prev, state: payload.state }
                  : {
                      id: payload.job_id,
                      kind: "run",
                      state: payload.state,
                      created_at: new Date().toISOString(),
                      request: null,
                      results: [],
                      total_cu_delta: 0,
                    },
              );
              break;
            }
            case "target.started": {
              const payload = data as TargetStartedEventPayload;
              setTargetProgress((prev) => ({
                ...prev,
                [payload.target_id]: {
                  ...prev[payload.target_id],
                  target_id: payload.target_id,
                  command_preview: payload.command_preview,
                  started_at: payload.started_at,
                },
              }));
              break;
            }
            case "target.phase": {
              const payload = data as TargetPhaseEventPayload;
              setTargetProgress((prev) => ({
                ...prev,
                [payload.target_id]: {
                  ...prev[payload.target_id],
                  target_id: payload.target_id,
                  phase: payload.phase,
                  detail: payload.detail,
                },
              }));
              break;
            }
            case "target.progress": {
              const payload = data as TargetProgressEventPayload;
              setTargetProgress((prev) => ({
                ...prev,
                [payload.target_id]: {
                  ...prev[payload.target_id],
                  target_id: payload.target_id,
                  elapsed_ms: payload.elapsed_ms,
                  bytes_streamed: payload.bytes_streamed,
                  frames_validated: payload.frames_validated,
                  progress_supported: payload.progress_supported,
                },
              }));
              break;
            }
            case "target.log": {
              const payload = data as TargetLogEventPayload;
              logSeqRef.current += 1;
              ringRef.current.push({
                id: logSeqRef.current,
                target_id: payload.target_id,
                stream: payload.stream,
                line: payload.line,
                level: payload.level,
              });
              setDroppedLogCount(ringRef.current.droppedCount);
              if (!ringRef.current.isPaused()) {
                setLogs(ringRef.current.getVisible());
              }
              break;
            }
            case "telemetry.gpu": {
              const sample = data as TelemetryGpuEventPayload;
              setGpuSamples((prev) => [
                ...prev.slice(-(MAX_GPU_SAMPLES - 1)),
                sample,
              ]);
              break;
            }
            case "suite.test": {
              const payload = data as SuiteTestEventPayload;
              setSuiteTests((prev) => [...prev, payload]);
              break;
            }
            case "bench.iteration": {
              const payload = data as BenchIterationEventPayload;
              setBenchIterations((prev) => [...prev, payload]);
              break;
            }
            case "target.completed": {
              const res = data as TargetExecutionResult;
              setJob((prev) =>
                prev
                  ? {
                      ...prev,
                      results: upsertTargetResult(prev.results, res),
                    }
                  : prev,
              );
              break;
            }
            case "parity.evaluated": {
              const payload = data as ParityEvaluatedEventPayload;
              setJob((prev) =>
                prev
                  ? {
                      ...prev,
                      parity: {
                        evaluated: true,
                        mode: payload.mode,
                        unanimous: payload.unanimous,
                        value: payload.value,
                        divergent_groups: payload.divergent_groups,
                      },
                    }
                  : prev,
              );
              break;
            }
            case "job.completed": {
              const payload = data as JobCompletedEventPayload;
              setJob((prev) =>
                prev
                  ? {
                      ...prev,
                      state: payload.state,
                      finished_at: payload.finished_at,
                      total_cu_delta: payload.total_cu_delta,
                    }
                  : prev,
              );
              break;
            }
            default:
              break;
          }
        },
      },
      opts.sseOpts,
    );

    return () => {
      conn.close();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jobId, connectFn]);

  const isDegraded =
    connectionState === "reconnecting" || connectionState === "degraded";

  return {
    job,
    connectionState,
    isDegraded,
    locksHeld,
    queuePosition,
    targetProgress,
    logs,
    droppedLogCount,
    paused,
    setPaused,
    clearLogs,
    gpuSamples,
    suiteTests,
    benchIterations,
  };
}

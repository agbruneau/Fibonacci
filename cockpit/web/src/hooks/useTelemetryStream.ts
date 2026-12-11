import { useEffect, useState } from "react";
import { connectSseStream, type SseOptions } from "../api/sse";
import type { LockSnapshot } from "../types/api";
import type {
  ColabSessionsEventPayload,
  LocksUpdatedEventPayload,
  SseConnectionState,
  TelemetryGpuEventPayload,
  TelemetryHostEventPayload,
} from "../types/sse";

const MAX_GPU_HISTORY = 60;

export interface TelemetryStreamState {
  host: TelemetryHostEventPayload | null;
  gpu: TelemetryGpuEventPayload | null;
  gpuHistory: readonly TelemetryGpuEventPayload[];
  locks: LockSnapshot | null;
  colabSessions: ColabSessionsEventPayload | null;
  connectionState: SseConnectionState;
}

export function useTelemetryStream(
  enabled = true,
  sseOpts?: SseOptions,
): TelemetryStreamState {
  const [host, setHost] = useState<TelemetryHostEventPayload | null>(null);
  const [gpu, setGpu] = useState<TelemetryGpuEventPayload | null>(null);
  const [gpuHistory, setGpuHistory] = useState<TelemetryGpuEventPayload[]>([]);
  const [locks, setLocks] = useState<LockSnapshot | null>(null);
  const [colabSessions, setColabSessions] =
    useState<ColabSessionsEventPayload | null>(null);
  const [connectionState, setConnectionState] =
    useState<SseConnectionState>("closed");

  const baseBackoffMs = sseOpts?.baseBackoffMs;
  const maxBackoffMs = sseOpts?.maxBackoffMs;
  const initialLastEventId = sseOpts?.initialLastEventId;
  const fetchImpl = sseOpts?.fetchImpl;

  useEffect(() => {
    if (!enabled) {
      setConnectionState("closed");
      return;
    }

    const conn = connectSseStream(
      "/api/v1/telemetry/stream",
      {
        onStateChange: setConnectionState,
        onEvent(event, data) {
          if (event === "telemetry.host" && data && typeof data === "object") {
            setHost(data as TelemetryHostEventPayload);
          } else if (
            event === "telemetry.gpu" &&
            data &&
            typeof data === "object"
          ) {
            const sample = data as TelemetryGpuEventPayload;
            setGpu(sample);
            setGpuHistory((prev) => [
              ...prev.slice(-(MAX_GPU_HISTORY - 1)),
              sample,
            ]);
          } else if (
            event === "locks.updated" &&
            data &&
            typeof data === "object"
          ) {
            setLocks(data as LocksUpdatedEventPayload);
          } else if (
            event === "colab.sessions" &&
            data &&
            typeof data === "object"
          ) {
            const raw = data as Partial<ColabSessionsEventPayload>;
            const normalized: ColabSessionsEventPayload = {
              cu_balance:
                typeof raw.cu_balance === "number" &&
                Number.isFinite(raw.cu_balance)
                  ? raw.cu_balance
                  : null,
              cu_rate_per_hour:
                typeof raw.cu_rate_per_hour === "number" &&
                Number.isFinite(raw.cu_rate_per_hour)
                  ? raw.cu_rate_per_hour
                  : undefined,
              sessions: Array.isArray(raw.sessions) ? raw.sessions : [],
              proxy_warnings: Array.isArray(raw.proxy_warnings)
                ? raw.proxy_warnings
                : undefined,
            };
            setColabSessions(normalized);
          }
        },
      },
      {
        baseBackoffMs,
        maxBackoffMs,
        initialLastEventId,
        fetchImpl,
        closeOnJobCompleted: false,
      },
    );

    return () => {
      conn.close();
    };
  }, [enabled, baseBackoffMs, maxBackoffMs, initialLastEventId, fetchImpl]);

  return {
    host,
    gpu,
    gpuHistory,
    locks,
    colabSessions,
    connectionState,
  };
}

import { useEffect, useState } from "react";
import { connectSseStream, type SseOptions } from "../api/sse";
import type {
  ColabSessionsEventPayload,
  SseConnectionState,
  TelemetryGpuEventPayload,
  TelemetryHostEventPayload,
} from "../types/sse";

const MAX_GPU_HISTORY = 60;

export interface TelemetryStreamState {
  host: TelemetryHostEventPayload | null;
  gpu: TelemetryGpuEventPayload | null;
  gpuHistory: readonly TelemetryGpuEventPayload[];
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
  const [colabSessions, setColabSessions] =
    useState<ColabSessionsEventPayload | null>(null);
  const [connectionState, setConnectionState] =
    useState<SseConnectionState>("closed");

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
            setGpuHistory((prev) => [...prev.slice(-(MAX_GPU_HISTORY - 1)), sample]);
          } else if (
            event === "colab.sessions" &&
            data &&
            typeof data === "object"
          ) {
            setColabSessions(data as ColabSessionsEventPayload);
          }
        },
      },
      {
        ...sseOpts,
        closeOnJobCompleted: false,
      },
    );

    return () => {
      conn.close();
    };
  }, [enabled, sseOpts]);

  return {
    host,
    gpu,
    gpuHistory,
    colabSessions,
    connectionState,
  };
}

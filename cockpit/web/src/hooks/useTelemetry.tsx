import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type MutableRefObject,
  type ReactNode,
} from "react";
import type { SseOptions } from "../api/sse";
import type { LockSnapshot } from "../types/api";
import type {
  ColabSessionsEventPayload,
  SseConnectionState,
  TelemetryGpuEventPayload,
  TelemetryHostEventPayload,
} from "../types/sse";
import { useTelemetryStream } from "./useTelemetryStream";

export interface HostGpuTelemetryValue {
  host: TelemetryHostEventPayload | null;
  gpu: TelemetryGpuEventPayload | null;
  gpuHistory: readonly TelemetryGpuEventPayload[];
  connectionState: SseConnectionState;
}

export interface LocksColabTelemetryValue {
  locks: LockSnapshot | null;
  colabSessions: ColabSessionsEventPayload | null;
  setColabSessions: (
    next:
      | ColabSessionsEventPayload
      | null
      | ((
          prev: ColabSessionsEventPayload | null,
        ) => ColabSessionsEventPayload | null),
  ) => void;
}

const HostGpuTelemetryContext = createContext<HostGpuTelemetryValue | null>(
  null,
);
const LocksColabTelemetryContext =
  createContext<LocksColabTelemetryValue | null>(null);

export interface TelemetryProviderProps {
  children: ReactNode;
  enabled?: boolean;
  sseOptions?: SseOptions;
  initialLocks?: LockSnapshot | null;
  initialColabSessions?: ColabSessionsEventPayload | null;
  clearColabSessionsRef?: MutableRefObject<(() => void) | null>;
}

export function TelemetryProvider({
  children,
  enabled = false,
  sseOptions,
  initialLocks = null,
  initialColabSessions = null,
  clearColabSessionsRef,
}: TelemetryProviderProps) {
  const stream = useTelemetryStream(enabled, sseOptions);
  const [colabSessions, setColabSessionsState] =
    useState<ColabSessionsEventPayload | null>(initialColabSessions);

  useEffect(() => {
    if (stream.colabSessions !== null) {
      setColabSessionsState(stream.colabSessions);
    }
  }, [stream.colabSessions]);

  const setColabSessions = useCallback(
    (
      next:
        | ColabSessionsEventPayload
        | null
        | ((
            prev: ColabSessionsEventPayload | null,
          ) => ColabSessionsEventPayload | null),
    ) => {
      setColabSessionsState(next);
    },
    [],
  );

  useEffect(() => {
    if (clearColabSessionsRef) {
      clearColabSessionsRef.current = () => setColabSessionsState(null);
      return () => {
        clearColabSessionsRef.current = null;
      };
    }
  }, [clearColabSessionsRef]);

  const locks = stream.locks ?? initialLocks;

  const hostGpuValue = useMemo<HostGpuTelemetryValue>(
    () => ({
      host: stream.host,
      gpu: stream.gpu,
      gpuHistory: stream.gpuHistory,
      connectionState: stream.connectionState,
    }),
    [stream.host, stream.gpu, stream.gpuHistory, stream.connectionState],
  );

  const locksColabValue = useMemo<LocksColabTelemetryValue>(
    () => ({
      locks,
      colabSessions,
      setColabSessions,
    }),
    [locks, colabSessions, setColabSessions],
  );

  return (
    <HostGpuTelemetryContext.Provider value={hostGpuValue}>
      <LocksColabTelemetryContext.Provider value={locksColabValue}>
        {children}
      </LocksColabTelemetryContext.Provider>
    </HostGpuTelemetryContext.Provider>
  );
}

export function useHostGpuTelemetry(): HostGpuTelemetryValue {
  const ctx = useContext(HostGpuTelemetryContext);
  if (!ctx) {
    throw new Error(
      "useHostGpuTelemetry must be used inside TelemetryProvider",
    );
  }
  return ctx;
}

export function useLocksColabTelemetry(): LocksColabTelemetryValue {
  const ctx = useContext(LocksColabTelemetryContext);
  if (!ctx) {
    throw new Error(
      "useLocksColabTelemetry must be used inside TelemetryProvider",
    );
  }
  return ctx;
}

export function useTelemetry(): HostGpuTelemetryValue &
  LocksColabTelemetryValue {
  const hostGpu = useHostGpuTelemetry();
  const locksColab = useLocksColabTelemetry();
  return useMemo(() => ({ ...hostGpu, ...locksColab }), [hostGpu, locksColab]);
}

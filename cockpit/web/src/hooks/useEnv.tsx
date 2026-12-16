import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type MutableRefObject,
  type ReactNode,
} from "react";
import { cockpitApi } from "../api/client";
import type { EnvSnapshot, RunRequest } from "../types/api";
import { useNavUiActions } from "./useNavUi";

export interface EnvStateValue {
  env: EnvSnapshot | null;
  setEnv: (env: EnvSnapshot | null) => void;
  refreshEnv: () => Promise<void>;
  colabEnabled: boolean;
  setColabEnabled: (enabled: boolean) => void;
  studioPreset: Partial<RunRequest> | null;
  launchStudioPreset: (preset: Partial<RunRequest>) => void;
  replayInStudio: (preset: Partial<RunRequest>) => void;
  clearStudioPreset: () => void;
  colabPreset: Partial<RunRequest> | null;
  openColabReplayPreset: (preset: Partial<RunRequest>) => void;
  clearColabPreset: () => void;
}

const EnvContext = createContext<EnvStateValue | null>(null);

export interface EnvProviderProps {
  children: ReactNode;
  initialEnv?: EnvSnapshot | null;
  hydrateColabRef?: MutableRefObject<((enabled: boolean) => void) | null>;
  onColabDisabled?: () => void;
}

function stripColabFromLocalPreset(
  preset: Partial<RunRequest>,
): Partial<RunRequest> {
  const localTargets = preset.targets?.filter(
    (t) =>
      !t.startsWith("fibgpu:colab:") &&
      !t.startsWith("fibcpugpu:colab:") &&
      t !== ("fibcpugpu:hybrid" as string),
  );
  const fibgpu = preset.fibgpu
    ? {
        threads: preset.fibgpu.threads,
        allow_slow_fp64: preset.fibgpu.allow_slow_fp64,
        no_fibcpu: preset.fibgpu.no_fibcpu,
      }
    : undefined;
  const fibcpugpu = preset.fibcpugpu
    ? {
        threads: preset.fibcpugpu.threads,
        spill: preset.fibcpugpu.spill,
      }
    : undefined;
  return {
    ...preset,
    targets: localTargets && localTargets.length > 0 ? localTargets : undefined,
    fibgpu,
    fibcpugpu,
  };
}

function isFibCpuGpuColabPreset(preset: Partial<RunRequest>): boolean {
  const targets = preset.targets ?? [];
  const hasFibCpuGpuColabTarget = targets.some(
    (t) => t.startsWith("fibcpugpu:colab:") || t === "fibcpugpu:hybrid",
  );
  if (hasFibCpuGpuColabTarget) {
    return true;
  }
  const hasFibGpuColabTarget = targets.some((t) =>
    t.startsWith("fibgpu:colab:"),
  );
  return preset.fibcpugpu?.colab !== undefined && !hasFibGpuColabTarget;
}

export function EnvProvider({
  children,
  initialEnv = null,
  hydrateColabRef,
  onColabDisabled,
}: EnvProviderProps) {
  const { setActiveView, setExpertTab } = useNavUiActions();

  const [env, setEnv] = useState<EnvSnapshot | null>(initialEnv);
  const [colabEnabled, setColabEnabledState] = useState<boolean>(
    initialEnv?.colab_enabled ?? false,
  );
  const [studioPreset, setStudioPreset] = useState<Partial<RunRequest> | null>(
    null,
  );
  const [colabPreset, setColabPreset] = useState<Partial<RunRequest> | null>(
    null,
  );

  const onColabDisabledRef = useRef(onColabDisabled);
  onColabDisabledRef.current = onColabDisabled;

  const setColabEnabled = useCallback((enabled: boolean) => {
    setColabEnabledState(enabled);
    if (!enabled) {
      onColabDisabledRef.current?.();
    }
  }, []);

  useEffect(() => {
    if (hydrateColabRef) {
      hydrateColabRef.current = setColabEnabled;
      return () => {
        hydrateColabRef.current = null;
      };
    }
  }, [hydrateColabRef, setColabEnabled]);

  useEffect(() => {
    if (env) {
      setColabEnabled(env.colab_enabled);
    }
  }, [env, setColabEnabled]);

  const refreshEnv = useCallback(async () => {
    const snapshot = await cockpitApi.refreshEnv();
    setEnv(snapshot);
  }, []);

  const launchStudioPreset = useCallback(
    (preset: Partial<RunRequest>) => {
      setStudioPreset(stripColabFromLocalPreset(preset));
      setActiveView("studio");
    },
    [setActiveView],
  );

  const clearStudioPreset = useCallback(() => {
    setStudioPreset(null);
  }, []);

  const openColabReplayPreset = useCallback(
    (preset: Partial<RunRequest>) => {
      setColabPreset(preset);
      setExpertTab(
        isFibCpuGpuColabPreset(preset) ? "fibcpugpu" : "fibgpu-colab",
      );
      setActiveView("experts");
    },
    [setActiveView, setExpertTab],
  );

  const clearColabPreset = useCallback(() => {
    setColabPreset(null);
  }, []);

  const value = useMemo<EnvStateValue>(
    () => ({
      env,
      setEnv,
      refreshEnv,
      colabEnabled,
      setColabEnabled,
      studioPreset,
      launchStudioPreset,
      replayInStudio: launchStudioPreset,
      clearStudioPreset,
      colabPreset,
      openColabReplayPreset,
      clearColabPreset,
    }),
    [
      env,
      refreshEnv,
      colabEnabled,
      setColabEnabled,
      studioPreset,
      launchStudioPreset,
      clearStudioPreset,
      colabPreset,
      openColabReplayPreset,
      clearColabPreset,
    ],
  );

  return <EnvContext.Provider value={value}>{children}</EnvContext.Provider>;
}

export function useEnv(): EnvStateValue {
  const ctx = useContext(EnvContext);
  if (!ctx) {
    throw new Error("useEnv must be used inside EnvProvider");
  }
  return ctx;
}

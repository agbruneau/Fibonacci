import { useCallback, useMemo, useRef, type ReactNode } from "react";
import type { SseOptions } from "../api/sse";
import type {
  CockpitConfig,
  CockpitTheme,
  EnvSnapshot,
  JobRecord,
} from "../types/api";
import type { ColabSessionsEventPayload } from "../types/sse";
import type { ViewId } from "./useKeyboardShortcuts";
import { EnvProvider, useEnv, type EnvStateValue } from "./useEnv";
import { JobsProvider, useJobs, type JobsStateValue } from "./useJobs";
import {
  NavUiProvider,
  useNavUi,
  type ArchitectureRoute,
  type ConformanceTabId,
  type ExpertTabId,
  type NavUiStateValue,
} from "./useNavUi";
import {
  TelemetryProvider,
  useLocksColabTelemetry,
  type LocksColabTelemetryValue,
} from "./useTelemetry";

export type { ArchitectureRoute, ConformanceTabId, ExpertTabId };

export type CockpitStateValue = NavUiStateValue &
  EnvStateValue &
  JobsStateValue &
  LocksColabTelemetryValue;

export interface CockpitProviderProps {
  children: ReactNode;
  initialView?: ViewId;
  initialExpertTab?: ExpertTabId;
  initialConformanceTab?: ConformanceTabId;
  initialArchitectureRoute?: ArchitectureRoute;
  initialTheme?: CockpitTheme;
  initialEnv?: EnvSnapshot | null;
  initialJobs?: JobRecord[];
  initialColabSessions?: ColabSessionsEventPayload | null;
  hydrateConfig?: boolean;
  enableTelemetry?: boolean;
  telemetrySseOptions?: SseOptions;
}

export function CockpitProvider({
  children,
  initialView,
  initialExpertTab = "fibcpu",
  initialConformanceTab = "suites",
  initialArchitectureRoute,
  initialTheme = "dark",
  initialEnv = null,
  initialJobs = [],
  initialColabSessions = null,
  hydrateConfig = false,
  enableTelemetry = false,
  telemetrySseOptions,
}: CockpitProviderProps) {
  const hydrateColabRef = useRef<((enabled: boolean) => void) | null>(null);
  const clearColabSessionsRef = useRef<(() => void) | null>(null);

  const handleHydratedConfig = useCallback((cfg: CockpitConfig) => {
    hydrateColabRef.current?.(cfg.colab_enabled);
  }, []);

  const handleColabDisabled = useCallback(() => {
    clearColabSessionsRef.current?.();
  }, []);

  return (
    <NavUiProvider
      initialView={initialView}
      initialExpertTab={initialExpertTab}
      initialConformanceTab={initialConformanceTab}
      initialArchitectureRoute={initialArchitectureRoute}
      initialTheme={initialTheme}
      hydrateConfig={hydrateConfig}
      onHydratedConfig={handleHydratedConfig}
    >
      <EnvProvider
        initialEnv={initialEnv}
        hydrateColabRef={hydrateColabRef}
        onColabDisabled={handleColabDisabled}
      >
        <JobsProvider initialJobs={initialJobs}>
          <TelemetryProvider
            enabled={enableTelemetry}
            sseOptions={telemetrySseOptions}
            initialLocks={initialEnv?.locks ?? null}
            initialColabSessions={initialColabSessions}
            clearColabSessionsRef={clearColabSessionsRef}
          >
            {children}
          </TelemetryProvider>
        </JobsProvider>
      </EnvProvider>
    </NavUiProvider>
  );
}

export function useCockpitState(): CockpitStateValue {
  const nav = useNavUi();
  const env = useEnv();
  const jobs = useJobs();
  const locksColab = useLocksColabTelemetry();

  return useMemo<CockpitStateValue>(
    () => ({
      ...nav,
      ...env,
      ...jobs,
      ...locksColab,
    }),
    [nav, env, jobs, locksColab],
  );
}

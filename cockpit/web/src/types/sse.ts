import type {
  ColabSession,
  DifferentielResult,
  EchelleResult,
  FibcVerifyOutput,
  FibPolyBenchResult,
  IdentitiesCheckResultPayload,
  JobRecord,
  JobState,
  LockSnapshot,
  ParityGroup,
  TargetExecutionResult,
  TargetID,
} from "./api";

export interface JobStateEventPayload {
  job_id: string;
  state: JobState;
  locks_held: string[];
  queue_position: number;
}

export interface TargetStartedEventPayload {
  job_id: string;
  target_id: TargetID;
  command_preview: string;
  started_at: string;
}

export interface TargetPhaseEventPayload {
  job_id: string;
  target_id: TargetID;
  phase: string;
  detail?: string;
}

export interface TargetProgressEventPayload {
  job_id: string;
  target_id: TargetID;
  elapsed_ms: number;
  bytes_streamed: string;
  frames_validated: number;
  progress_supported: boolean;
}

export interface TargetLogEventPayload {
  job_id: string;
  target_id: TargetID;
  stream: "stderr" | "stdout";
  line: string;
  level?: string;
}

export interface SuiteTestEventPayload {
  job_id: string;
  package: string;
  test: string;
  action: "run" | "pass" | "fail" | "skip";
  elapsed_sec?: number;
  output?: string;
}

export interface BenchIterationEventPayload {
  job_id: string;
  target_id: TargetID;
  n: string;
  phase: "warmup" | "run";
  iteration: number;
  total: number;
  compute_ms: number | null;
  wall_ms: number;
}

export interface TelemetryHostEventPayload {
  cpu_pct: number;
  ram_used_bytes: string;
  ram_total_bytes: string;
  wsl_mem_avail_bytes: string;
}

export interface TelemetryGpuEventPayload {
  name: string;
  util_pct: number;
  vram_used_mib: number;
  vram_total_mib: number;
  temp_c: number;
  power_w: number;
}

export type LocksUpdatedEventPayload = LockSnapshot;

export interface ParityEvaluatedEventPayload {
  job_id: string;
  mode: "sha256" | "sci";
  unanimous: boolean;
  value?: string;
  divergent_groups?: ParityGroup[];
}

export interface JobCompletedEventPayload {
  job_id: string;
  state: JobState;
  finished_at: string;
  total_cu_delta: number;
}

export interface ColabSessionsEventPayload {
  cu_balance: number | null;
  cu_rate_per_hour?: number;
  sessions: ColabSession[];
  proxy_warnings?: ColabSession[];
}

export type ExpertCompletedEventPayload =
  | {
      job_id: string;
      kind: "fibpoly_bench";
      status: string;
      payload: FibPolyBenchResult;
    }
  | {
      job_id: string;
      kind: "differentiel";
      status: string;
      payload: DifferentielResult;
    }
  | {
      job_id: string;
      kind: "echelle";
      status: string;
      payload: EchelleResult;
    }
  | {
      job_id: string;
      kind: "identities";
      status: string;
      payload: IdentitiesCheckResultPayload;
    }
  | {
      job_id: string;
      kind: "fibc_verify";
      status: string;
      payload: FibcVerifyOutput;
    };

export type CockpitSseEvent =
  | { id?: string; event: "job.snapshot"; data: JobRecord }
  | { id?: string; event: "job.state"; data: JobStateEventPayload }
  | { id?: string; event: "target.started"; data: TargetStartedEventPayload }
  | { id?: string; event: "target.phase"; data: TargetPhaseEventPayload }
  | { id?: string; event: "target.progress"; data: TargetProgressEventPayload }
  | { id?: string; event: "target.log"; data: TargetLogEventPayload }
  | { id?: string; event: "suite.test"; data: SuiteTestEventPayload }
  | { id?: string; event: "bench.iteration"; data: BenchIterationEventPayload }
  | { id?: string; event: "telemetry.host"; data: TelemetryHostEventPayload }
  | { id?: string; event: "telemetry.gpu"; data: TelemetryGpuEventPayload }
  | { id?: string; event: "locks.updated"; data: LocksUpdatedEventPayload }
  | { id?: string; event: "target.completed"; data: TargetExecutionResult }
  | { id?: string; event: "expert.completed"; data: ExpertCompletedEventPayload }
  | { id?: string; event: "parity.evaluated"; data: ParityEvaluatedEventPayload }
  | { id?: string; event: "job.completed"; data: JobCompletedEventPayload }
  | { id?: string; event: "colab.sessions"; data: ColabSessionsEventPayload };

export type CockpitSseEventName = CockpitSseEvent["event"];

export const ALL_SSE_EVENT_NAMES: readonly CockpitSseEventName[] = [
  "job.snapshot",
  "job.state",
  "target.started",
  "target.phase",
  "target.progress",
  "target.log",
  "suite.test",
  "bench.iteration",
  "telemetry.host",
  "telemetry.gpu",
  "locks.updated",
  "target.completed",
  "expert.completed",
  "parity.evaluated",
  "job.completed",
  "colab.sessions",
] as const;

export type SseConnectionState =
  | "connecting"
  | "open"
  | "reconnecting"
  | "degraded"
  | "closed";

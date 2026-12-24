import type { ColabStatusDTO, JobDTO, Uint64String } from './api';

export type SSEConnectionState = 'connecting' | 'open' | 'reconnecting' | 'closed';

export interface SSESnapshotPayload {
  jobs: JobDTO[];
  colab?: ColabStatusDTO;
}

export interface SSETargetProgressPayload {
  job_id: string;
  target_id: string;
  phase: string;
  step: Uint64String;
  total: Uint64String;
  percent: number;
  elapsed_ms: Uint64String;
}

export interface SSETargetLogPayload {
  job_id: string;
  target_id: string;
  stream: 'stdout' | 'stderr';
  line: string;
}

export type CockpitSSEEvent =
  | { type: 'snapshot'; id?: string; data: SSESnapshotPayload }
  | { type: 'job.updated'; id?: string; data: JobDTO }
  | { type: 'target.progress'; id?: string; data: SSETargetProgressPayload }
  | { type: 'target.log'; id?: string; data: SSETargetLogPayload }
  | { type: 'colab.status'; id?: string; data: ColabStatusDTO };

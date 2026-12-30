import type {
  ArtifactScope,
  ArtifactTicketDTO,
  ArtifactsListDTO,
  BuildTarget,
  CheckpointListDTO,
  ColabSessionUpRequest,
  ColabSessionUpResponse,
  ColabSessionUrlRequest,
  ColabSessionUrlResponse,
  ColabStatusDTO,
  ColabStopRequest,
  ColabStopResponse,
  CompareCertsRequest,
  CompareCertsResponseDTO,
  CreateJobRequest,
  DiscoveryDTO,
  DoctorDTO,
  HealthDTO,
  HistoryQuery,
  HistoryResponseDTO,
  JobDTO,
  JobsListDTO,
  PlanRequest,
  PlanResponseDTO,
  VerifyRequest,
  VerifyResponseDTO,
} from '../types/api';

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, message: string, code = 'ERR_HTTP') {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

export function readCockpitToken(): string {
  if (typeof document === 'undefined') {
    return '';
  }
  const meta = document.querySelector('meta[name="cockpit-token"]');
  return meta?.getAttribute('content')?.trim() ?? '';
}

export interface ApiClientOptions {
  baseUrl?: string;
  getToken?: () => string;
  fetchImpl?: typeof fetch;
}

export class CockpitApiClient {
  private readonly baseUrl: string;
  private readonly getToken: () => string;
  private readonly fetchImpl: typeof fetch;
  private inFlightDoctor: Promise<DoctorDTO> | null = null;
  private inFlightDiscovery: Promise<DiscoveryDTO> | null = null;

  constructor(options: ApiClientOptions = {}) {
    this.baseUrl = options.baseUrl ?? '';
    this.getToken = options.getToken ?? readCockpitToken;
    this.fetchImpl = options.fetchImpl ?? ((input, init) => globalThis.fetch(input, init));
  }

  private buildHeaders(requiresToken: boolean, hasBody: boolean): Headers {
    const headers = new Headers();
    headers.set('Accept', 'application/json');
    if (hasBody) {
      headers.set('Content-Type', 'application/json; charset=utf-8');
    }
    if (requiresToken) {
      const token = this.getToken();
      if (token) {
        headers.set('X-Cockpit-Token', token);
      }
    }
    return headers;
  }

  private async requestJson<T>(
    method: 'GET' | 'POST' | 'DELETE',
    path: string,
    body?: unknown,
    requiresToken = true,
  ): Promise<T> {
    const hasBody = body !== undefined;
    const init: RequestInit = {
      method,
      headers: this.buildHeaders(requiresToken, hasBody),
      credentials: 'same-origin',
    };
    if (hasBody) {
      init.body = JSON.stringify(body);
    }

    const res = await this.fetchImpl(`${this.baseUrl}${path}`, init);
    const text = await res.text();

    if (!res.ok) {
      let message = `Erreur HTTP ${res.status}`;
      let code = 'ERR_HTTP';
      if (text) {
        try {
          const parsed: unknown = JSON.parse(text);
          if (typeof parsed === 'object' && parsed !== null) {
            const record = parsed as Record<string, unknown>;
            if (typeof record['error'] === 'string' && record['error']) {
              message = record['error'];
            } else if (typeof record['message'] === 'string' && record['message']) {
              message = record['message'];
            }
            if (typeof record['error_code'] === 'string' && record['error_code']) {
              code = record['error_code'];
            } else if (typeof record['code'] === 'string' && record['code']) {
              code = record['code'];
            }
          }
        } catch {
          message = text.slice(0, 240);
        }
      }
      throw new ApiError(res.status, message, code);
    }

    if (!text) {
      return {} as T;
    }
    return JSON.parse(text) as T;
  }

  getHealth(): Promise<HealthDTO> {
    return this.requestJson<HealthDTO>('GET', '/api/v1/health', undefined, false);
  }

  getDiscovery(): Promise<DiscoveryDTO> {
    if (this.inFlightDiscovery) {
      return this.inFlightDiscovery;
    }
    const req = this.requestJson<DiscoveryDTO>('GET', '/api/v1/discovery').finally(() => {
      this.inFlightDiscovery = null;
    });
    this.inFlightDiscovery = req;
    return req;
  }

  triggerBuild(target: BuildTarget): Promise<JobDTO> {
    return this.requestJson<JobDTO>('POST', `/api/v1/build/${encodeURIComponent(target)}`, {});
  }

  getDoctor(): Promise<DoctorDTO> {
    if (this.inFlightDoctor) {
      return this.inFlightDoctor;
    }
    const req = this.requestJson<DoctorDTO>('GET', '/api/v1/doctor').finally(() => {
      this.inFlightDoctor = null;
    });
    this.inFlightDoctor = req;
    return req;
  }

  getColabStatus(): Promise<ColabStatusDTO> {
    return this.requestJson<ColabStatusDTO>('GET', '/api/v1/colab/status');
  }

  runPlan(req: PlanRequest): Promise<PlanResponseDTO> {
    return this.requestJson<PlanResponseDTO>('POST', '/api/v1/plan', req);
  }

  createJob(req: CreateJobRequest): Promise<JobDTO> {
    return this.requestJson<JobDTO>('POST', '/api/v1/jobs', req);
  }

  listJobs(kind: 'compute' | 'build' | 'all' = 'all', limit = 50): Promise<JobsListDTO> {
    const params = new URLSearchParams({ kind, limit: String(limit) });
    return this.requestJson<JobsListDTO>('GET', `/api/v1/jobs?${params.toString()}`);
  }

  getJob(jobId: string): Promise<JobDTO> {
    return this.requestJson<JobDTO>('GET', `/api/v1/jobs/${encodeURIComponent(jobId)}`);
  }

  cancelJob(jobId: string): Promise<JobDTO> {
    return this.requestJson<JobDTO>('POST', `/api/v1/jobs/${encodeURIComponent(jobId)}/cancel`, {});
  }

  colabSessionUp(req: ColabSessionUpRequest): Promise<ColabSessionUpResponse> {
    return this.requestJson<ColabSessionUpResponse>('POST', '/api/v1/colab/sessions/up', req);
  }

  colabSessionUrl(req: ColabSessionUrlRequest): Promise<ColabSessionUrlResponse> {
    return this.requestJson<ColabSessionUrlResponse>('POST', '/api/v1/colab/sessions/url', req);
  }

  colabStop(req: ColabStopRequest): Promise<ColabStopResponse> {
    return this.requestJson<ColabStopResponse>('POST', '/api/v1/colab/stop', req);
  }

  verifyArtifact(req: VerifyRequest): Promise<VerifyResponseDTO> {
    return this.requestJson<VerifyResponseDTO>('POST', '/api/v1/verify', req);
  }

  compareCerts(req: CompareCertsRequest): Promise<CompareCertsResponseDTO> {
    return this.requestJson<CompareCertsResponseDTO>('POST', '/api/v1/compare-certs', req);
  }

  listArtifacts(): Promise<ArtifactsListDTO> {
    return this.requestJson<ArtifactsListDTO>('GET', '/api/v1/artifacts');
  }

  listCheckpoints(): Promise<CheckpointListDTO> {
    return this.requestJson<CheckpointListDTO>('GET', '/api/v1/checkpoints');
  }

  async deleteCheckpoint(id: string): Promise<void> {
    await this.requestJson<Record<string, never>>(
      'DELETE',
      `/api/v1/checkpoints/${encodeURIComponent(id)}`,
    );
  }

  createArtifactTicket(scope: ArtifactScope, id: string): Promise<ArtifactTicketDTO> {
    return this.requestJson<ArtifactTicketDTO>(
      'POST',
      `/api/v1/artifacts/${encodeURIComponent(scope)}/${encodeURIComponent(id)}/ticket`,
      {},
    );
  }

  getHistory(query: HistoryQuery = {}): Promise<HistoryResponseDTO> {
    const params = buildHistoryParams({ ...query, format: 'json' });
    return this.requestJson<HistoryResponseDTO>('GET', `/api/v1/history?${params.toString()}`);
  }

  async getHistoryCsv(query: HistoryQuery = {}): Promise<string> {
    const params = buildHistoryParams({ ...query, format: 'csv' });
    const headers = this.buildHeaders(true, false);
    headers.set('Accept', 'text/csv');
    const res = await this.fetchImpl(`${this.baseUrl}/api/v1/history?${params.toString()}`, {
      method: 'GET',
      headers,
      credentials: 'same-origin',
    });
    if (!res.ok) {
      throw new ApiError(res.status, `Export CSV refusé (HTTP ${res.status})`);
    }
    return res.text();
  }
}

function buildHistoryParams(query: HistoryQuery): URLSearchParams {
  const params = new URLSearchParams();
  if (query.engine && query.engine !== 'all') {
    params.set('engine', query.engine);
  }
  if (query.status && query.status !== 'all') {
    params.set('status', query.status);
  }
  if (query.min_n) {
    params.set('min_n', query.min_n);
  }
  if (query.max_n) {
    params.set('max_n', query.max_n);
  }
  if (query.format) {
    params.set('format', query.format);
  }
  return params;
}

export const defaultApiClient = new CockpitApiClient();

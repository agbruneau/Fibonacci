import type {
  ArchitectureDocsResponse,
  BenchmarkCampaignResult,
  BenchmarkRequest,
  BenchmarksListResponse,
  BuildsRequest,
  CalibrateRequest,
  CalibrationProfile,
  CockpitConfig,
  ColabConfig,
  ColabDoctorResponse,
  ColabStatusResponse,
  ColabStopAllResponse,
  ColabUsageResponse,
  DownloadTicketResponse,
  EnvSnapshot,
  ErrorActionId,
  ErrorCode,
  ErrorEnvelope,
  FibcFilesResponse,
  FibcInspectResponse,
  FibcSciRequest,
  FibcSciResponse,
  FibcVerifyRequest,
  FibCpuGpuCalibrateRequest,
  FibCpuGpuDoctorReport,
  FibCpuGpuRangeRequest,
  FibCpuGpuStreamRequest,
  FibCpuGpuStrideRequest,
  FibPolyBenchRequest,
  FibPolyDifferentielRequest,
  FibPolyEchelleRequest,
  GitRefEntry,
  HistoryQuery,
  HistoryResponse,
  IdentitiesCheckRequest,
  JobAcceptedResponse,
  JobRecord,
  PreflightResult,
  RecordsResponse,
  RunRequest,
  StoragePurgeRequest,
  StoragePurgeResponse,
  StorageSummary,
  SuiteRunRequest,
} from "../types/api";

const TOKEN_PLACEHOLDER = "__COCKPIT_TOKEN__";

export function getCockpitToken(): string {
  if (typeof document === "undefined") {
    return "";
  }
  const meta = document.querySelector<HTMLMetaElement>(
    'meta[name="cockpit-token"]',
  );
  const value = meta?.getAttribute("content")?.trim() ?? "";
  if (!value || value === TOKEN_PLACEHOLDER) {
    return "";
  }
  return value;
}

export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode;
  readonly field?: string;
  readonly details?: unknown;
  readonly maxSupportedN?: string;
  readonly suggestedActions?: ErrorActionId[];
  readonly envelope?: ErrorEnvelope;

  constructor(
    status: number,
    code: ErrorCode,
    message: string,
    envelope?: ErrorEnvelope,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.field = envelope?.error.field;
    this.details = envelope?.error.details;
    this.maxSupportedN = envelope?.error.max_supported_n;
    this.suggestedActions = envelope?.error.suggested_actions;
    this.envelope = envelope;
  }
}

export interface ApiFetchOptions extends RequestInit {
  timeoutMs?: number;
}

function buildComposedSignal(
  userSignal: AbortSignal | null | undefined,
  timeoutMs: number | undefined,
): AbortSignal | undefined {
  const timeoutSignal =
    typeof timeoutMs === "number" && Number.isFinite(timeoutMs) && timeoutMs > 0
      ? AbortSignal.timeout(timeoutMs)
      : undefined;

  if (userSignal && timeoutSignal) {
    if (typeof AbortSignal.any === "function") {
      return AbortSignal.any([userSignal, timeoutSignal]);
    }
    return userSignal;
  }
  return timeoutSignal ?? userSignal ?? undefined;
}

function defaultErrorCodeForStatus(status: number): ErrorCode {
  if (status === 403) return "ERR_FORBIDDEN";
  if (status === 404) return "ERR_NOT_FOUND";
  if (status === 409) return "ERR_LOCK_BUSY";
  if (status === 413) return "ERR_UPLOAD_TOO_LARGE";
  if (status === 422) return "ERR_USAGE";
  return "ERR_RUNTIME_IO";
}

function isErrorEnvelope(value: unknown): value is ErrorEnvelope {
  if (typeof value !== "object" || value === null || !("error" in value)) {
    return false;
  }
  const err = (value as { error: unknown }).error;
  return (
    typeof err === "object" &&
    err !== null &&
    typeof (err as { code?: unknown }).code === "string" &&
    typeof (err as { message?: unknown }).message === "string"
  );
}

export async function apiFetch<T>(
  path: string,
  init: ApiFetchOptions = {},
): Promise<T> {
  const { timeoutMs, signal: userSignal, ...restInit } = init;
  const headers = new Headers(restInit.headers);
  const token = getCockpitToken();
  if (token && !headers.has("X-Cockpit-Token")) {
    headers.set("X-Cockpit-Token", token);
  }
  if (
    restInit.body !== undefined &&
    typeof restInit.body === "string" &&
    !headers.has("Content-Type")
  ) {
    headers.set("Content-Type", "application/json");
  }

  const composedSignal = buildComposedSignal(userSignal, timeoutMs);
  let response: Response;
  try {
    response = await fetch(path, {
      ...restInit,
      headers,
      credentials: "same-origin",
      ...(composedSignal ? { signal: composedSignal } : {}),
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === "TimeoutError") {
      throw new ApiError(
        408,
        "ERR_TIMEOUT",
        "Délai d'attente dépassé lors de la requête API",
        undefined,
        { cause: err },
      );
    }
    throw err;
  }

  if (response.status === 204) {
    return undefined as T;
  }

  const rawText = await response.text();
  let parsed: unknown = undefined;
  if (rawText.length > 0) {
    try {
      parsed = JSON.parse(rawText);
    } catch {
      parsed = undefined;
    }
  }

  if (!response.ok) {
    if (isErrorEnvelope(parsed)) {
      throw new ApiError(
        response.status,
        parsed.error.code,
        parsed.error.message,
        parsed,
      );
    }
    throw new ApiError(
      response.status,
      defaultErrorCodeForStatus(response.status),
      rawText || `HTTP ${response.status}`,
    );
  }

  return parsed as T;
}

export async function requestDownloadTicket(
  routePath: string,
): Promise<DownloadTicketResponse> {
  return apiFetch<DownloadTicketResponse>("/api/v1/downloads/ticket", {
    method: "POST",
    body: JSON.stringify({ route: routePath }),
  });
}

export async function buildTicketDownloadUrl(
  routePath: string,
): Promise<string> {
  const { ticket } = await requestDownloadTicket(routePath);
  const separator = routePath.includes("?") ? "&" : "?";
  return `${routePath}${separator}ticket=${encodeURIComponent(ticket)}`;
}

export async function downloadWithTicket(
  routePath: string,
  filename?: string,
): Promise<void> {
  const url = await buildTicketDownloadUrl(routePath);
  if (typeof document === "undefined") {
    return;
  }
  const anchor = document.createElement("a");
  anchor.href = url;
  if (filename) {
    anchor.download = filename;
  }
  anchor.rel = "noopener";
  anchor.hidden = true;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
}

function buildQuery(params: Record<string, string | number | boolean | undefined>): string {
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") {
      qs.set(key, String(value));
    }
  }
  const encoded = qs.toString();
  return encoded ? `?${encoded}` : "";
}

export const cockpitApi = {
  // Environnement, records & configuration
  getEnv: () => apiFetch<EnvSnapshot>("/api/v1/env"),
  refreshEnv: () =>
    apiFetch<EnvSnapshot>("/api/v1/env/refresh", { method: "POST" }),
  getRecords: () => apiFetch<RecordsResponse>("/api/v1/records"),
  getConfig: (opts?: Pick<ApiFetchOptions, "signal" | "timeoutMs">) =>
    apiFetch<CockpitConfig>("/api/v1/config", opts),
  updateConfig: (cfg: Partial<CockpitConfig>) =>
    apiFetch<CockpitConfig>("/api/v1/config", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),

  // Tickets & builds
  createDownloadTicket: requestDownloadTicket,
  startBuilds: (req: BuildsRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/builds", {
      method: "POST",
      body: JSON.stringify(req),
    }),

  // Studio & jobs
  preflight: (req: RunRequest) =>
    apiFetch<PreflightResult>("/api/v1/preflight", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  createRun: (req: RunRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/runs", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  listJobs: () => apiFetch<{ jobs: JobRecord[] }>("/api/v1/jobs"),
  getJob: (jobId: string) =>
    apiFetch<JobRecord>(`/api/v1/jobs/${encodeURIComponent(jobId)}`),
  cancelJob: (jobId: string) =>
    apiFetch<{ job_id: string; state: string }>(
      `/api/v1/jobs/${encodeURIComponent(jobId)}`,
      { method: "DELETE" },
    ),
  downloadJobReport: (
    jobId: string,
    format: "json" | "md" | "txt" = "json",
    filename?: string,
  ) =>
    downloadWithTicket(
      `/api/v1/jobs/${encodeURIComponent(jobId)}/report?format=${format}`,
      filename,
    ),

  // Benchmarks, suites & identités
  getBenchmarks: (
    limit?: number,
    opts?: Pick<ApiFetchOptions, "signal" | "timeoutMs">,
  ) =>
    apiFetch<BenchmarksListResponse>(
      `/api/v1/benchmarks${buildQuery({ limit })}`,
      opts,
    ),
  getBenchmark: (
    jobId: string,
    opts?: Pick<ApiFetchOptions, "signal" | "timeoutMs">,
  ) =>
    apiFetch<BenchmarkCampaignResult>(
      `/api/v1/benchmarks/${encodeURIComponent(jobId)}`,
      opts,
    ),
  startBenchmark: (req: BenchmarkRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/benchmarks", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  runSuite: (req: SuiteRunRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/suites/run", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  checkIdentities: (req: IdentitiesCheckRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/identities/check", {
      method: "POST",
      body: JSON.stringify(req),
    }),

  // Inspecteur FIBC
  listFibcFiles: () => apiFetch<FibcFilesResponse>("/api/v1/fibc/files"),
  inspectFibcRef: (opts: {
    file_id: string;
    source: string;
    page?: number;
    page_size?: number;
    precision?: number;
    filter_n?: string;
  }) =>
    apiFetch<FibcInspectResponse>("/api/v1/fibc/inspect", {
      method: "POST",
      body: JSON.stringify(opts),
    }),
  inspectFibcUpload: (
    file: File | Blob,
    opts?: {
      filename?: string;
      page?: number;
      page_size?: number;
      precision?: number;
      filter_n?: string;
    },
  ) => {
    const form = new FormData();
    form.append("file", file, opts?.filename ?? (file instanceof File ? file.name : "upload.fibc"));
    const query = buildQuery({
      page: opts?.page,
      page_size: opts?.page_size,
      precision: opts?.precision,
      filter_n: opts?.filter_n,
    });
    return apiFetch<FibcInspectResponse>(`/api/v1/fibc/inspect${query}`, {
      method: "POST",
      body: form,
    });
  },
  computeFibcSci: (req: FibcSciRequest) =>
    apiFetch<FibcSciResponse>("/api/v1/fibc/sci", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  verifyFibc: (req: FibcVerifyRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibc/verify", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  downloadFibcExport: (fileId: string, filename?: string) =>
    downloadWithTicket(
      `/api/v1/fibc/exports/${encodeURIComponent(fileId)}`,
      filename ?? fileId,
    ),

  // FibCPU expert
  getFibCpuCalibration: () =>
    apiFetch<CalibrationProfile>("/api/v1/fibcpu/calibration"),
  startFibCpuCalibrate: (req: CalibrateRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibcpu/calibrate", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  downloadFibCpuProfile: (fileId: string, filename?: string) =>
    downloadWithTicket(
      `/api/v1/fibcpu/profiles/${encodeURIComponent(fileId)}`,
      filename ?? fileId,
    ),

  // FibCPUGPU expert (C2-C5 local)
  getFibCpuGpuDoctor: () =>
    apiFetch<FibCpuGpuDoctorReport>("/api/v1/fibcpugpu/doctor"),
  startFibCpuGpuRange: (req: FibCpuGpuRangeRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibcpugpu/range", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  startFibCpuGpuStride: (req: FibCpuGpuStrideRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibcpugpu/stride", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  startFibCpuGpuStream: (req: FibCpuGpuStreamRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibcpugpu/stream", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  startFibCpuGpuCalibrate: (req: FibCpuGpuCalibrateRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibcpugpu/calibrate", {
      method: "POST",
      body: JSON.stringify(req),
    }),

  // Git & FibPolyglotte expert
  getGitRefs: () => apiFetch<{ refs: GitRefEntry[] }>("/api/v1/git/refs"),
  startFibPolyBench: (req: FibPolyBenchRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibpoly/bench", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  startFibPolyDifferentiel: (req: FibPolyDifferentielRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibpoly/differentiel", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  startFibPolyEchelle: (req: FibPolyEchelleRequest) =>
    apiFetch<JobAcceptedResponse>("/api/v1/fibpoly/echelle", {
      method: "POST",
      body: JSON.stringify(req),
    }),
  cleanFibPolyRevisions: () =>
    apiFetch<{ ok: boolean; output?: string }>(
      "/api/v1/fibpoly/revisions/clean",
      { method: "POST" },
    ),

  // Colab opt-in
  getColabConfig: () => apiFetch<ColabConfig>("/api/v1/colab/config"),
  updateColabConfig: (cfg: Partial<ColabConfig>) =>
    apiFetch<ColabConfig>("/api/v1/colab/config", {
      method: "PUT",
      body: JSON.stringify(cfg),
    }),
  getColabDoctor: (checkMcp = false) =>
    apiFetch<ColabDoctorResponse>(
      `/api/v1/colab/doctor${buildQuery({ check_mcp: checkMcp })}`,
    ),
  getColabStatus: () => apiFetch<ColabStatusResponse>("/api/v1/colab/status"),
  getColabUsage: () => apiFetch<ColabUsageResponse>("/api/v1/colab/usage"),
  stopAllColab: () =>
    apiFetch<ColabStopAllResponse>("/api/v1/colab/stop-all", {
      method: "POST",
    }),

  // Historique & stockage
  getHistory: (query: HistoryQuery = {}) =>
    apiFetch<HistoryResponse>(
      `/api/v1/history${buildQuery({
        kind: query.kind,
        target: query.target,
        status: query.status,
        min_n: query.min_n,
        max_n: query.max_n,
        from: query.from,
        to: query.to,
        colab_only: query.colab_only,
        cursor: query.cursor,
        limit: query.limit,
      })}`,
    ),
  exportHistory: (
    format: "json" | "csv" | "md",
    query: HistoryQuery = {},
    filename?: string,
  ) =>
    downloadWithTicket(
      `/api/v1/history/export${buildQuery({
        format,
        kind: query.kind,
        target: query.target,
        status: query.status,
        min_n: query.min_n,
        max_n: query.max_n,
        from: query.from,
        to: query.to,
        colab_only: query.colab_only,
      })}`,
      filename ?? `history.${format}`,
    ),
  getStorage: () => apiFetch<StorageSummary>("/api/v1/storage"),
  purgeStorage: (req: StoragePurgeRequest) =>
    apiFetch<StoragePurgeResponse>("/api/v1/storage/purge", {
      method: "POST",
      body: JSON.stringify(req),
    }),

  // Documentation & Atlas d'architecture
  getArchitectureDocs: () =>
    apiFetch<ArchitectureDocsResponse>("/api/v1/docs/architecture"),
};

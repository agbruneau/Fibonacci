import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ApiError,
  apiFetch,
  cockpitApi,
  downloadWithTicket,
  getCockpitToken,
} from "../api/client";
import { connectSseStream } from "../api/sse";
import { toViewError } from "../lib/errors";
import type {
  BenchmarkCampaignResult,
  BenchmarksListResponse,
  FibcInspectResponse,
  JobRecord,
} from "../types/api";
import { ALL_SSE_EVENT_NAMES, type SseConnectionState } from "../types/sse";

function setMetaToken(token: string | null) {
  document.head.innerHTML = "";
  if (token !== null) {
    const meta = document.createElement("meta");
    meta.name = "cockpit-token";
    meta.content = token;
    document.head.appendChild(meta);
  }
}

function makeChunkedStream(chunks: string[]): ReadableStream<Uint8Array> {
  const encoder = new TextEncoder();
  let index = 0;
  return new ReadableStream<Uint8Array>({
    pull(controller) {
      if (index < chunks.length) {
        const chunk = chunks[index];
        index += 1;
        if (chunk !== undefined) {
          controller.enqueue(encoder.encode(chunk));
        }
      } else {
        controller.close();
      }
    },
  });
}

describe("Task 13: REST client, uint64 string integrity & ReadableStream SSE client", () => {
  beforeEach(() => {
    setMetaToken("secret_master_token_256bit");
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
    document.head.innerHTML = "";
    document.body.innerHTML = "";
  });

  it("api_fetch_injects_meta_token_header_and_never_puts_token_in_url", async () => {
    expect(getCockpitToken()).toBe("secret_master_token_256bit");

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: {
              code: "ERR_FORBIDDEN",
              message: "Jeton invalide",
            },
          }),
          {
            status: 403,
            headers: { "Content-Type": "application/json" },
          },
        ),
      );

    const res = await apiFetch<{ ok: boolean }>("/api/v1/env");
    expect(res.ok).toBe(true);

    const [firstUrl, firstInit] = fetchMock.mock.calls[0]!;
    expect(String(firstUrl)).toBe("/api/v1/env");
    expect(String(firstUrl)).not.toContain("token=");
    const firstHeaders = new Headers(firstInit?.headers);
    expect(firstHeaders.get("X-Cockpit-Token")).toBe(
      "secret_master_token_256bit",
    );

    let caught: unknown;
    try {
      await apiFetch("/api/v1/colab/status");
    } catch (err) {
      caught = err;
    }
    expect(caught).toBeInstanceOf(ApiError);
    const apiErr = caught as ApiError;
    expect(apiErr.status).toBe(403);
    expect(apiErr.code).toBe("ERR_FORBIDDEN");
    expect(apiErr.message).toBe("Jeton invalide");
  });

  it("uint64_above_max_safe_integer_preserved_as_string", async () => {
    const payload: FibcInspectResponse = {
      compressed_zst: false,
      multi_frame: false,
      total_frames: 1,
      stream_sha256: "a".repeat(64),
      page: 1,
      page_size: 200,
      frames: [
        {
          n: "222790000000",
          bitlen: "154670160000",
          num_limbs: "2416721250",
          byte_count: "19333770024",
          sha256: "b".repeat(64),
          low64: "0x123456789abcdef0",
          top_limbs: ["0xfedcba9876543210"],
          sci: "1.234567e+46560322700",
          binet_ok: true,
          binet_bounds: {
            min_bitlen: "154670159999",
            max_bitlen: "154670160000",
          },
          residues: [
            {
              prime: "4611686018427387847",
              actual: "4611686018427387845",
              expected: "4611686018427387845",
              ok: true,
            },
          ],
        },
      ],
    };

    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      new Response(JSON.stringify(payload), { status: 200 }),
    );

    const decoded = await apiFetch<FibcInspectResponse>("/api/v1/fibc/inspect", {
      method: "POST",
      body: JSON.stringify({ file_id: "test.fibc", source: "exports" }),
    });

    const frame = decoded.frames[0]!;
    expect(typeof frame.n).toBe("string");
    expect(frame.n).toBe("222790000000");
    expect(typeof frame.residues[0]!.prime).toBe("string");
    expect(frame.residues[0]!.prime).toBe("4611686018427387847");
    expect(Number(frame.residues[0]!.prime).toString()).not.toBe(
      "4611686018427387847",
    );
  });

  it("download_with_ticket_exchanges_one_time_ticket", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      new Response(
        JSON.stringify({ ticket: "tkt_1", expires_in_sec: 30 }),
        { status: 200 },
      ),
    );

    const clickedAnchors: Array<{
      href: string;
      download: string;
      hidden: boolean;
      rel: string;
      styleAttr: string | null;
    }> = [];
    const origCreateElement = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((tagName: string) => {
      const el = origCreateElement(tagName);
      if (tagName.toLowerCase() === "a") {
        vi.spyOn(el as HTMLAnchorElement, "click").mockImplementation(() => {
          clickedAnchors.push({
            href: (el as HTMLAnchorElement).getAttribute("href") ?? "",
            download: (el as HTMLAnchorElement).download,
            hidden: (el as HTMLAnchorElement).hidden,
            rel: (el as HTMLAnchorElement).rel,
            styleAttr: (el as HTMLAnchorElement).getAttribute("style"),
          });
        });
      }
      return el;
    }) as typeof document.createElement);

    await downloadWithTicket("/api/v1/fibc/exports/fib_10B.fibc", "fib_10B.fibc");

    expect(clickedAnchors).toHaveLength(1);
    expect(clickedAnchors[0]!.href).toBe(
      "/api/v1/fibc/exports/fib_10B.fibc?ticket=tkt_1",
    );
    expect(clickedAnchors[0]!.href).not.toContain("secret_master_token_256bit");
    expect(clickedAnchors[0]!.href).not.toContain("token=");
    expect(clickedAnchors[0]!.download).toBe("fib_10B.fibc");
    expect(clickedAnchors[0]!.hidden).toBe(true);
    expect(clickedAnchors[0]!.rel).toBe("noopener");
    expect(clickedAnchors[0]!.styleAttr).toBeNull();
  });

  it("jsdom_recognizes_native_search_landmark_as_html_element", () => {
    const searchEl = document.createElement("search");
    expect(Object.prototype.toString.call(searchEl)).toBe("[object HTMLElement]");
    expect(searchEl.tagName).toBe("SEARCH");
  });

  it("sse_uses_fetch_readable_stream_and_parses_chunked_frames", async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(
        makeChunkedStream([
          ": ping\n\n",
          "id: 7\nevent: target.log\ndata: {\"job_id\":\"j1\",",
          "\"target_id\":\"fibcpu:fast\",\"stream\":\"stderr\",\"line\":\"ok\"}\n\n",
          "id: 8\nevent: job.completed\ndata: {\"job_id\":\"j1\",\"state\":\"succeeded\",\"finished_at\":\"2026-12-09T00:00:00Z\",\"total_cu_delta\":0}\n\n",
        ]),
        {
          status: 200,
          headers: { "Content-Type": "text/event-stream" },
        },
      ),
    );

    const received: Array<{ event: string; data: unknown; id?: string }> = [];
    const donePromise = new Promise<void>((resolve) => {
      connectSseStream(
        "/api/v1/jobs/j1/events",
        {
          onEvent(event, data, id) {
            received.push({ event, data, id });
            if (event === "job.completed") {
              resolve();
            }
          },
        },
        { fetchImpl: fetchMock },
      );
    });

    await donePromise;

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [, init] = fetchMock.mock.calls[0]!;
    const headers = new Headers(init?.headers);
    expect(headers.get("X-Cockpit-Token")).toBe("secret_master_token_256bit");
    expect(received).toHaveLength(2);
    expect(received[0]).toEqual({
      event: "target.log",
      id: "7",
      data: {
        job_id: "j1",
        target_id: "fibcpu:fast",
        stream: "stderr",
        line: "ok",
      },
    });
    expect(received[1]!.event).toBe("job.completed");
    expect(received[1]!.id).toBe("8");
  });

  it("sse_reconnects_with_last_event_id_and_handles_job_snapshot_without_duplication", async () => {
    vi.useFakeTimers();

    const snapshotRecord: JobRecord = {
      id: "j1",
      kind: "run",
      state: "running",
      created_at: "2026-12-09T00:00:00Z",
      request: { mode: "single", n: "1000" },
      results: [],
      total_cu_delta: 0,
    };

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(
          makeChunkedStream([
            'id: 42\nevent: job.state\ndata: {"job_id":"j1","state":"running","locks_held":[],"queue_position":0}\n\n',
          ]),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          makeChunkedStream([
            `id: 43\nevent: job.snapshot\ndata: ${JSON.stringify(snapshotRecord)}\n\n`,
            'id: 44\nevent: job.completed\ndata: {"job_id":"j1","state":"succeeded","finished_at":"2026-12-09T00:00:05Z","total_cu_delta":0}\n\n',
          ]),
          { status: 200 },
        ),
      );

    const states: SseConnectionState[] = [];
    const snapshots: JobRecord[] = [];
    const events: string[] = [];

    connectSseStream(
      "/api/v1/jobs/j1/events",
      {
        onStateChange: (s) => states.push(s),
        onSnapshot: (rec) => snapshots.push(rec),
        onEvent: (ev) => events.push(ev),
      },
      { fetchImpl: fetchMock, baseBackoffMs: 500 },
    );

    await vi.advanceTimersByTimeAsync(0);
    expect(states).toContain("reconnecting");
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(500);

    expect(fetchMock).toHaveBeenCalledTimes(2);
    const [, secondInit] = fetchMock.mock.calls[1]!;
    const secondHeaders = new Headers(secondInit?.headers);
    expect(secondHeaders.get("Last-Event-ID")).toBe("42");

    expect(snapshots).toHaveLength(1);
    expect(snapshots[0]!.id).toBe("j1");
    expect(events).toEqual(["job.state", "job.snapshot", "job.completed"]);
    expect(states[states.length - 1]).toBe("closed");

    // No further reconnects after job.completed
    await vi.advanceTimersByTimeAsync(15_000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("sse_close_aborts_fetch_and_stops_reconnect_timers", async () => {
    vi.useFakeTimers();

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockRejectedValue(new TypeError("network down"));

    const conn = connectSseStream(
      "/api/v1/telemetry/stream",
      {},
      { fetchImpl: fetchMock, baseBackoffMs: 500 },
    );

    await vi.advanceTimersByTimeAsync(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    // Close during reconnect backoff timer
    conn.close();

    await vi.advanceTimersByTimeAsync(60_000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("cockpit_api_get_benchmarks_and_by_id_work_and_sse_names_include_locks_and_expert", async () => {
    const sampleCampaign: BenchmarkCampaignResult = {
      job_id: "bench_01",
      created_at: "2026-12-11T12:00:00Z",
      git_commit: "3941b4e",
      git_dirty: false,
      warmup: 1,
      runs: 3,
      scales: [],
    };
    const listPayload: BenchmarksListResponse = {
      campaigns: [sampleCampaign],
      total: 1,
    };

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(JSON.stringify(listPayload), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(sampleCampaign), { status: 200 }),
      );

    const list = await cockpitApi.getBenchmarks(25);
    expect(list.total).toBe(1);
    expect(list.campaigns[0]?.job_id).toBe("bench_01");
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe(
      "/api/v1/benchmarks?limit=25",
    );

    const one = await cockpitApi.getBenchmark("bench_01");
    expect(one.job_id).toBe("bench_01");
    expect(String(fetchMock.mock.calls[1]?.[0])).toBe(
      "/api/v1/benchmarks/bench_01",
    );

    expect(ALL_SSE_EVENT_NAMES).toContain("locks.updated");
    expect(ALL_SSE_EVENT_NAMES).toContain("expert.completed");
  });

  it("api_error_preserves_cause_and_api_fetch_supports_timeout_signal_and_to_view_error", async () => {
    const rootCause = new TypeError("socket hang up");
    const errWithCause = new ApiError(
      502,
      "ERR_RUNTIME_IO",
      "Passerelle échouée",
      undefined,
      { cause: rootCause },
    );
    expect(errWithCause.cause).toBe(rootCause);

    const timeoutSpy = vi.spyOn(AbortSignal, "timeout");
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ok: true }), { status: 200 }),
      );

    await apiFetch<{ ok: boolean }>("/api/v1/env", { timeoutMs: 2500 });
    expect(timeoutSpy).toHaveBeenCalledWith(2500);
    expect(fetchMock.mock.calls[0]?.[1]?.signal).toBeInstanceOf(AbortSignal);

    const mappedApi = toViewError(
      new ApiError(422, "ERR_PREFLIGHT_VRAM", "VRAM insuffisante", {
        error: {
          code: "ERR_PREFLIGHT_VRAM",
          message: "VRAM insuffisante",
          max_supported_n: "55000000000",
          suggested_actions: ["apply_max_supported_n", "use_colab_gpu"],
        },
      }),
    );
    expect(mappedApi).toEqual({
      code: "ERR_PREFLIGHT_VRAM",
      message: "VRAM insuffisante",
      maxSupportedN: "55000000000",
      suggestedActions: ["apply_max_supported_n", "use_colab_gpu"],
    });

    const mappedGeneric = toViewError(new Error("Échec réseau"), "ERR_TIMEOUT");
    expect(mappedGeneric).toEqual({
      code: "ERR_TIMEOUT",
      message: "Échec réseau",
    });
  });

  it("sse_closes_cleanly_on_terminal_job_snapshot_without_reconnecting", async () => {
    vi.useFakeTimers();

    const terminalSnapshot: JobRecord = {
      id: "j_done",
      kind: "run",
      state: "succeeded",
      created_at: "2026-12-11T12:00:00Z",
      finished_at: "2026-12-11T12:00:02Z",
      request: null,
      results: [],
      total_cu_delta: 0,
    };

    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(
        makeChunkedStream([
          `id: 99\nevent: job.snapshot\ndata: ${JSON.stringify(terminalSnapshot)}\n\n`,
        ]),
        { status: 200 },
      ),
    );

    const states: SseConnectionState[] = [];
    const snapshots: JobRecord[] = [];

    connectSseStream(
      "/api/v1/jobs/j_done/events",
      {
        onStateChange: (s) => states.push(s),
        onSnapshot: (rec) => snapshots.push(rec),
      },
      { fetchImpl: fetchMock, baseBackoffMs: 200 },
    );

    await vi.advanceTimersByTimeAsync(0);
    expect(snapshots).toHaveLength(1);
    expect(states[states.length - 1]).toBe("closed");

    await vi.advanceTimersByTimeAsync(15_000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

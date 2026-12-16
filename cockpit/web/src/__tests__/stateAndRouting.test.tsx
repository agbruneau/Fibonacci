import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { jobUsesColabTarget, resolveRouteForJob } from "../components/JobsDrawer";
import { CockpitProvider } from "../hooks/useCockpitState";
import { useEnv } from "../hooks/useEnv";
import { useJobStream } from "../hooks/useJobStream";
import { useNavUi } from "../hooks/useNavUi";
import {
  useHostGpuTelemetry,
  useLocksColabTelemetry,
} from "../hooks/useTelemetry";
import {
  formatCockpitHash,
  parseCockpitHash,
  titleForRoute,
} from "../lib/hashRouter";
import type { CockpitConfig, ExpertJobKind, JobRecord } from "../types/api";

describe("Task 7: State split (4 providers), hash router, telemetry isolation & rAF job stream", () => {
  beforeEach(() => {
    window.history.replaceState(null, "", "/");
    document.documentElement.removeAttribute("data-theme");
    document.title = "Fibonacci Cockpit";
  });

  afterEach(() => {
    vi.restoreAllMocks();
    window.history.replaceState(null, "", "/");
    document.documentElement.removeAttribute("data-theme");
  });

  it("hydrates_theme_and_colab_enabled_from_get_config_when_hydrate_config_true", async () => {
    const configPayload: CockpitConfig = {
      theme: "high-contrast",
      default_timeout_sec: 300,
      cpu_pool: 4,
      disk_quota_bytes: "10737418240",
      colab_enabled: true,
      warn_cu: 25,
      soft_block_cu: 30,
      cumulated_cu: 1.5,
    };

    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify(configPayload), { status: 200 }),
    );

    function Reader() {
      const { theme } = useNavUi();
      const { colabEnabled } = useEnv();
      return (
        <div>
          <span data-testid="theme">{theme}</span>
          <span data-testid="colab">{String(colabEnabled)}</span>
        </div>
      );
    }

    // Without hydrateConfig -> 0 GET /api/v1/config calls
    const { unmount } = render(
      <CockpitProvider>
        <Reader />
      </CockpitProvider>,
    );
    expect(fetchMock).toHaveBeenCalledTimes(0);
    expect(screen.getByTestId("theme")).toHaveTextContent("dark");
    expect(screen.getByTestId("colab")).toHaveTextContent("false");
    unmount();

    // With hydrateConfig={true} -> restores theme & colab_enabled
    render(
      <CockpitProvider hydrateConfig={true}>
        <Reader />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/config",
        expect.anything(),
      );
      expect(screen.getByTestId("theme")).toHaveTextContent("high-contrast");
      expect(screen.getByTestId("colab")).toHaveTextContent("true");
      expect(document.documentElement.getAttribute("data-theme")).toBe(
        "high-contrast",
      );
    });
  });

  it("hash_router_syncs_url_hash_and_document_title_on_navigation_and_hashchange", () => {
    expect(parseCockpitHash("#experts/fibgpu-colab")).toEqual({
      view: "experts",
      expertTab: "fibgpu-colab",
    });
    expect(parseCockpitHash("#experts/fibcpugpu")).toEqual({
      view: "experts",
      expertTab: "fibcpugpu",
    });
    expect(formatCockpitHash({ view: "experts", expertTab: "fibcpugpu" })).toBe(
      "#experts/fibcpugpu",
    );
    expect(
      titleForRoute({ view: "experts", expertTab: "fibcpugpu" }),
    ).toContain("FibCPUGPU");
    expect(parseCockpitHash("#conformance/fibc")).toEqual({
      view: "conformance",
      conformanceTab: "fibc",
    });
    expect(parseCockpitHash("#architecture/diagrams/lifecycle")).toEqual({
      view: "architecture",
      architecture: { mode: "diagrams", itemId: "lifecycle" },
    });
    expect(
      formatCockpitHash({
        view: "architecture",
        architecture: { mode: "diagnostics", itemId: "root-ts" },
      }),
    ).toBe("#architecture/diagnostics/root-ts");
    expect(
      titleForRoute({ view: "experts", expertTab: "fibgpu-colab" }),
    ).toContain("Fibonacci Cockpit");

    function NavHarness() {
      const {
        activeView,
        expertTab,
        conformanceTab,
        setActiveView,
        setExpertTab,
      } = useNavUi();
      return (
        <div>
          <span data-testid="route">
            {activeView}:{expertTab}:{conformanceTab}
          </span>
          <button
            type="button"
            onClick={() => {
              setExpertTab("fibgpu-colab");
              setActiveView("experts");
            }}
          >
            Go Colab
          </button>
          <main id="main-content" tabIndex={-1}>
            Contenu
          </main>
        </div>
      );
    }

    render(
      <CockpitProvider>
        <NavHarness />
      </CockpitProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Go Colab" }));
    expect(window.location.hash).toBe("#experts/fibgpu-colab");
    expect(document.title).toContain("FibGPU Colab");
    expect(document.activeElement).toBe(document.getElementById("main-content"));

    act(() => {
      window.location.hash = "#conformance/identities";
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    });

    expect(screen.getByTestId("route")).toHaveTextContent(
      "conformance:fibgpu-colab:identities",
    );
    expect(document.title).toContain("Identités");
  });

  it("telemetry_host_ticks_do_not_rerender_nav_ui_consumers", async () => {
    const encoder = new TextEncoder();
    let emitSse!: (chunk: string) => void;
    const sseStream = new ReadableStream<Uint8Array>({
      start(controller) {
        emitSse = (chunk: string) => controller.enqueue(encoder.encode(chunk));
      },
    });
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(sseStream, {
        status: 200,
        headers: { "Content-Type": "text/event-stream" },
      }),
    );

    let navRenders = 0;
    let locksRenders = 0;
    let hostRenders = 0;

    function NavConsumer() {
      navRenders += 1;
      const { activeView } = useNavUi();
      return <span data-testid="nav-view">{activeView}</span>;
    }

    function LocksConsumer() {
      locksRenders += 1;
      const { locks } = useLocksColabTelemetry();
      return (
        <span data-testid="gpu-lock">
          {locks?.gpu_local_held ? "busy" : "free"}
        </span>
      );
    }

    function HostConsumer() {
      hostRenders += 1;
      const { host } = useHostGpuTelemetry();
      return <span data-testid="cpu-pct">{host?.cpu_pct ?? -1}</span>;
    }

    render(
      <CockpitProvider
        enableTelemetry={true}
        telemetrySseOptions={{ fetchImpl: fetchMock }}
      >
        <NavConsumer />
        <LocksConsumer />
        <HostConsumer />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(1);
    });

    const baselineNavRenders = navRenders;
    const baselineLocksRenders = locksRenders;

    for (let i = 1; i <= 5; i += 1) {
      act(() => {
        emitSse(
          `id: ${i}\nevent: telemetry.host\ndata: {"cpu_pct":${i * 10},"ram_used_bytes":"100","ram_total_bytes":"1000","wsl_mem_avail_bytes":"500"}\n\n`,
        );
      });
      await waitFor(() => {
        expect(screen.getByTestId("cpu-pct")).toHaveTextContent(String(i * 10));
      });
    }

    expect(navRenders).toBe(baselineNavRenders);
    expect(locksRenders).toBe(baselineLocksRenders);
    expect(hostRenders).toBeGreaterThan(1);

    // locks.updated updates LocksConsumer cleanly
    act(() => {
      emitSse(
        'id: 6\nevent: locks.updated\ndata: {"build_held":false,"gpu_colab_held":false,"heavy_ram_held":false,"gpu_local_held":true,"cpu_used":1,"cpu_capacity":4}\n\n',
      );
    });

    await waitFor(() => {
      expect(screen.getByTestId("gpu-lock")).toHaveTextContent("busy");
    });
    expect(navRenders).toBe(baselineNavRenders);
  });

  it("use_job_stream_batches_logs_with_raf_and_captures_expert_completed", () => {
    const rafQueue: FrameRequestCallback[] = [];
    vi.spyOn(globalThis, "requestAnimationFrame").mockImplementation((cb) => {
      rafQueue.push(cb);
      return rafQueue.length;
    });
    vi.spyOn(globalThis, "cancelAnimationFrame").mockImplementation(() => {
      // no-op
    });

    let capturedHandlers: SseHandlers | null = null;
    const mockConnect = vi.fn((_url: string, handlers: SseHandlers) => {
      capturedHandlers = handlers;
      return { close: vi.fn() };
    });

    let renderCount = 0;

    function StreamHarness() {
      renderCount += 1;
      const stream = useJobStream("j_expert_1", { connectFn: mockConnect });
      return (
        <div>
          <span data-testid="log-count">{stream.logs.length}</span>
          <span data-testid="expert-kind">{stream.expertResult?.kind ?? ""}</span>
          <span data-testid="expert-status">
            {stream.expertResult?.status ?? ""}
          </span>
        </div>
      );
    }

    render(<StreamHarness />);
    expect(capturedHandlers).not.toBeNull();
    const rendersBeforeLogs = renderCount;

    // Emit 25 target.log events synchronously -> batched in a single rAF
    act(() => {
      for (let i = 0; i < 25; i += 1) {
        capturedHandlers!.onEvent?.("target.log", {
          job_id: "j_expert_1",
          target_id: "poly:go",
          stream: "stderr",
          line: `burst-${i}`,
        });
      }
    });

    expect(rafQueue).toHaveLength(1);
    expect(renderCount).toBe(rendersBeforeLogs);

    act(() => {
      const cb = rafQueue.shift();
      cb?.(16);
    });

    expect(screen.getByTestId("log-count")).toHaveTextContent("25");
    expect(renderCount).toBe(rendersBeforeLogs + 1);

    // Emit expert.completed (e.g., differentiel exit 3 partial result)
    const kind: ExpertJobKind = "differentiel";
    act(() => {
      capturedHandlers!.onEvent?.("expert.completed", {
        job_id: "j_expert_1",
        kind,
        status: "failed",
        payload: {
          exit_code: 3,
          status: "failed",
          command_preview: "node contracts/differentiel.ts",
          wall_ms: 42,
          report: {
            witness_passed: false,
            targets: ["go", "rust"],
            source: "worktree",
            gaps: [],
            dimensions: [],
            total_entries: 1,
            total_gaps: 0,
          },
        },
      });
    });

    expect(screen.getByTestId("expert-kind")).toHaveTextContent("differentiel");
    expect(screen.getByTestId("expert-status")).toHaveTextContent("failed");
  });

  it("jobs_drawer_routes_fibcpugpu_colab_hybrid_and_calibrate_jobs_accurately", () => {
    const baseJob: JobRecord = {
      id: "job_route_test",
      kind: "run",
      state: "succeeded",
      created_at: "2026-12-15T10:00:00Z",
      request: {},
      results: [],
      total_cu_delta: 0,
    };

    // Local run -> Studio
    const localRun: JobRecord = {
      ...baseJob,
      request: { mode: "single", n: "1000", targets: ["fibcpu:fast", "fibcpugpu:cpu"] },
    };
    expect(jobUsesColabTarget(localRun)).toBe(false);
    expect(resolveRouteForJob(localRun)).toEqual({ view: "studio" });

    // FibGPU Colab run -> experts / fibgpu-colab
    const fibgpuColabRun: JobRecord = {
      ...baseJob,
      request: { mode: "single", n: "1000000000", targets: ["fibgpu:colab:cuda-ntt"] },
    };
    expect(jobUsesColabTarget(fibgpuColabRun)).toBe(true);
    expect(resolveRouteForJob(fibgpuColabRun)).toEqual({
      view: "experts",
      expertTab: "fibgpu-colab",
    });

    // FibCPUGPU Colab run -> experts / fibcpugpu
    const fibcpugpuColabRun: JobRecord = {
      ...baseJob,
      request: { mode: "single", n: "1000000000", targets: ["fibcpugpu:colab:cuda"] },
    };
    expect(jobUsesColabTarget(fibcpugpuColabRun)).toBe(true);
    expect(resolveRouteForJob(fibcpugpuColabRun)).toEqual({
      view: "experts",
      expertTab: "fibcpugpu",
    });

    // FibCPUGPU Hybrid J5 run -> experts / fibcpugpu
    const fibcpugpuHybridRun: JobRecord = {
      ...baseJob,
      request: { mode: "single", n: "10000000000", targets: ["fibcpugpu:hybrid"] },
    };
    expect(jobUsesColabTarget(fibcpugpuHybridRun)).toBe(true);
    expect(resolveRouteForJob(fibcpugpuHybridRun)).toEqual({
      view: "experts",
      expertTab: "fibcpugpu",
    });

    // Run with req.fibcpugpu.colab -> detected as Colab and routed to fibcpugpu
    const fibcpugpuColabReqOnly: JobRecord = {
      ...baseJob,
      request: {
        mode: "single",
        n: "1000000000",
        targets: [],
        fibcpugpu: { colab: { target: "colab", confirmed_cu_optin: true } },
      },
    };
    expect(jobUsesColabTarget(fibcpugpuColabReqOnly)).toBe(true);
    expect(resolveRouteForJob(fibcpugpuColabReqOnly)).toEqual({
      view: "experts",
      expertTab: "fibcpugpu",
    });

    // Calibrate with extra_kind="fibcpugpu_calibrate" -> experts / fibcpugpu
    const calExtraKind: JobRecord = {
      ...baseJob,
      kind: "calibrate",
      extra_kind: "fibcpugpu_calibrate",
      request: {},
    };
    expect(resolveRouteForJob(calExtraKind)).toEqual({
      view: "experts",
      expertTab: "fibcpugpu",
    });

    // Calibrate without extra_kind, with spill/engine and no mode -> experts / fibcpugpu
    const calFibCpuGpuReq: JobRecord = {
      ...baseJob,
      kind: "calibrate",
      request: { engine: "cuda", spill: "auto", threads: 8 },
    };
    expect(resolveRouteForJob(calFibCpuGpuReq)).toEqual({
      view: "experts",
      expertTab: "fibcpugpu",
    });

    // Calibrate with FibCPU mode -> experts / fibcpu
    const calFibCpuReq: JobRecord = {
      ...baseJob,
      kind: "calibrate",
      request: { mode: "calibrate", isolated: true },
    };
    expect(resolveRouteForJob(calFibCpuReq)).toEqual({
      view: "experts",
      expertTab: "fibcpu",
    });
  });
});

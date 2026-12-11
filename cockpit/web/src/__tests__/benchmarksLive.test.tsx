import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { CockpitProvider } from "../hooks/useCockpitState";
import type { BenchmarkCampaignResult, EnvSnapshot } from "../types/api";
import { BenchmarksView } from "../views/BenchmarksView";

const SAMPLE_CAMPAIGN: BenchmarkCampaignResult = {
  job_id: "camp_live_001",
  created_at: "2026-12-11T10:00:00Z",
  git_commit: "abcdef123456",
  git_dirty: false,
  warmup: 1,
  runs: 3,
  scales: [
    {
      n: "10000000",
      entries: [
        {
          target_id: "fibcpu:fast",
          compute_ms: { min: 10.1, median: 10.5, p95: 11.0, max: 11.2 },
          wall_ms: { min: 12.0, median: 12.5, p95: 13.0, max: 13.2 },
          peak_ram_bytes: "67108864",
          peak_vram_mib: null,
          cu_delta: 0,
        },
      ],
    },
  ],
};

function makeEnv(colabEnabled: boolean): EnvSnapshot {
  return {
    probing: false,
    host_os: "windows",
    host_arch: "amd64",
    wsl_ready: true,
    wsl_mem_avail_bytes: "17179869184",
    gpu: null,
    toolchains: [],
    targets: [],
    oracle_fibc_ok: true,
    zstd_available: true,
    fibcpu_gmp_available: false,
    colab_enabled: colabEnabled,
  };
}

describe("Task 9: BenchmarksView live loading, override_warnings, benchIterations & Colab confirm modal", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("loads_campaigns_from_get_benchmarks_on_mount_and_streams_live_iterations", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    let listCalls = 0;
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url.startsWith("/api/v1/benchmarks") && !url.includes("POST")) {
          listCalls += 1;
          return Promise.resolve(
            new Response(
              JSON.stringify({ campaigns: [SAMPLE_CAMPAIGN], total: 1 }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/jobs") {
          return Promise.resolve(
            new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    // Distinguish POST /api/v1/benchmarks cleanly
    fetchMock.mockImplementation((input, init) => {
      const url = String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.startsWith("/api/v1/benchmarks") && method === "GET") {
        listCalls += 1;
        return Promise.resolve(
          new Response(
            JSON.stringify({ campaigns: [SAMPLE_CAMPAIGN], total: 1 }),
            { status: 200 },
          ),
        );
      }
      if (url === "/api/v1/benchmarks" && method === "POST") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              job_id: "bench_live_99",
              stream_url: "/api/v1/jobs/bench_live_99/events",
            }),
            { status: 202 },
          ),
        );
      }
      if (url === "/api/v1/jobs") {
        return Promise.resolve(
          new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    render(
      <CockpitProvider initialEnv={makeEnv(false)}>
        <BenchmarksView connectFn={mockConnect} />
      </CockpitProvider>,
    );

    // Mount fetch GET /api/v1/benchmarks
    await waitFor(() => {
      expect(screen.getByText("camp_live_001")).toBeInTheDocument();
    });
    expect(listCalls).toBe(1);

    // Colab targets strictly absent when colabEnabled === false
    expect(screen.queryByText("fibgpu:colab:cuda-ntt")).toBeNull();
    expect(screen.queryByText("fibgpu:colab:cpu-flint")).toBeNull();
    expect(screen.queryByText("fibgpu:colab:cuda-cufft")).toBeNull();

    // Check override_warnings and submit campaign
    const overrideCb = screen.getByRole("checkbox", {
      name: /override_warnings/i,
    });
    fireEvent.click(overrideCb);
    fireEvent.click(screen.getByRole("button", { name: "Lancer la campagne" }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/benchmarks",
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining('"override_warnings":true'),
        }),
      );
    });

    // Emit live bench.iteration and job.completed on SSE
    await waitFor(() => {
      expect(
        handlersByUrl.get("/api/v1/jobs/bench_live_99/events"),
      ).toBeDefined();
    });
    const handlers = handlersByUrl.get("/api/v1/jobs/bench_live_99/events")!;

    act(() => {
      handlers?.onEvent?.("bench.iteration", {
        job_id: "bench_live_99",
        target_id: "fibcpu:fast",
        n: "100000000",
        phase: "run",
        iteration: 1,
        total: 5,
        compute_ms: 71.2,
        wall_ms: 132.4,
      });
    });

    expect(screen.getByText("run 1/5")).toBeInTheDocument();
    expect(screen.getByText("71.2 ms")).toBeInTheDocument();

    act(() => {
      handlers?.onEvent?.("job.completed", {
        job_id: "bench_live_99",
        state: "succeeded",
        finished_at: "2026-12-11T12:00:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(listCalls).toBeGreaterThanOrEqual(2);
    });
  });

  it("shows_3_colab_targets_only_when_colab_enabled_and_requires_confirm_modal_before_post", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input, init) => {
        const url = String(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (url.startsWith("/api/v1/benchmarks") && method === "GET") {
          return Promise.resolve(
            new Response(JSON.stringify({ campaigns: [], total: 0 }), {
              status: 200,
            }),
          );
        }
        if (url === "/api/v1/benchmarks" && method === "POST") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "bench_colab_7",
                stream_url: "/api/v1/jobs/bench_colab_7/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/jobs") {
          return Promise.resolve(
            new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider initialEnv={makeEnv(true)}>
        <BenchmarksView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("fibgpu:colab:cpu-flint")).toBeInTheDocument();
      expect(screen.getByText("fibgpu:colab:cuda-ntt")).toBeInTheDocument();
      expect(screen.getByText("fibgpu:colab:cuda-cufft")).toBeInTheDocument();
    });

    // Check a Colab target -> accelerator selector appears
    fireEvent.click(
      screen.getByRole("checkbox", { name: "fibgpu:colab:cuda-ntt" }),
    );
    const accelSelect = screen.getByLabelText(/Accélérateur Colab/i);
    fireEvent.change(accelSelect, { target: { value: "L4" } });

    // Submit opens ColabConfirmModal WITHOUT calling POST /api/v1/benchmarks (0 CU until confirmed)
    fireEvent.click(screen.getByRole("button", { name: "Lancer la campagne" }));

    const dialog = screen.getByRole("dialog");
    expect(dialog.tagName).toBe("DIALOG");
    expect(dialog).toHaveAttribute("open");
    expect(within(dialog).getByText(/Accélérateur : L4/i)).toBeInTheDocument();
    expect(
      fetchMock.mock.calls.some(
        (c) =>
          String(c[0]) === "/api/v1/benchmarks" &&
          (c[1]?.method ?? "GET").toUpperCase() === "POST",
      ),
    ).toBe(false);

    // Confirming inside modal sends POST /api/v1/benchmarks with confirmed_cu_optin: true
    fireEvent.click(
      within(dialog).getByRole("button", {
        name: /Confirmer et lancer \(confirmed_cu_optin\)/i,
      }),
    );

    await waitFor(() => {
      const postCall = fetchMock.mock.calls.find(
        (c) =>
          String(c[0]) === "/api/v1/benchmarks" &&
          (c[1]?.method ?? "GET").toUpperCase() === "POST",
      );
      expect(postCall).toBeDefined();
      const body = JSON.parse(String(postCall![1]?.body));
      expect(body.fibgpu.colab.accelerator).toBe("L4");
      expect(body.fibgpu.colab.confirmed_cu_optin).toBe(true);
    });
  });
});

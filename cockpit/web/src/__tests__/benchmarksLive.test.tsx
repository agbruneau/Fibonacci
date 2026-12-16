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
import { accentColorForTarget } from "../components/charts/LogLogChart";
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

    // Colab targets strictly absent when colabEnabled === false (all 5 + hybrid)
    expect(screen.queryByText("fibgpu:colab:cuda-ntt")).toBeNull();
    expect(screen.queryByText("fibgpu:colab:cpu-flint")).toBeNull();
    expect(screen.queryByText("fibgpu:colab:cuda-cufft")).toBeNull();
    expect(screen.queryByText("fibcpugpu:colab:cpu")).toBeNull();
    expect(screen.queryByText("fibcpugpu:colab:cuda")).toBeNull();
    expect(screen.queryByText("fibcpugpu:hybrid")).toBeNull();

    // Check long-scale override and submit campaign
    const overrideCb = screen.getByRole("checkbox", {
      name: /Autoriser les paliers longs/i,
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
      expect(screen.getByText("fibcpugpu:colab:cpu")).toBeInTheDocument();
      expect(screen.getByText("fibcpugpu:colab:cuda")).toBeInTheDocument();
      expect(screen.queryByText("fibcpugpu:hybrid")).toBeNull();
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
      expect(body.fibcpugpu).toBeUndefined();
    });
  });

  it("submits_fibcpugpu_colab_payload_after_modal_confirm_and_omits_fibgpu_colab", async () => {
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
                job_id: "bench_fibcpugpu_colab_1",
                stream_url: "/api/v1/jobs/bench_fibcpugpu_colab_1/events",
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
      expect(screen.getByText("fibcpugpu:colab:cuda")).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("checkbox", { name: "fibcpugpu:colab:cuda" }),
    );
    fireEvent.change(screen.getByLabelText(/Accélérateur Colab/i), {
      target: { value: "A100" },
    });
    fireEvent.change(screen.getByLabelText(/Session Colab/i), {
      target: { value: "bench-a100" },
    });
    fireEvent.click(screen.getByRole("checkbox", { name: /--high-mem/i }));
    fireEvent.click(screen.getByRole("checkbox", { name: /--remote-build/i }));
    fireEvent.click(screen.getByRole("checkbox", { name: /--keep/i }));

    // Launch opens confirm modal with 0 POST calls yet
    fireEvent.click(screen.getByRole("button", { name: "Lancer la campagne" }));
    const dialog = screen.getByRole("dialog");
    expect(dialog).toHaveAttribute("open");
    expect(
      fetchMock.mock.calls.some(
        (c) =>
          String(c[0]) === "/api/v1/benchmarks" &&
          (c[1]?.method ?? "GET").toUpperCase() === "POST",
      ),
    ).toBe(false);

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
      expect(body.fibgpu).toBeUndefined();
      expect(body.fibcpugpu.colab).toEqual({
        target: "colab",
        accelerator: "A100",
        high_mem: true,
        session: "bench-a100",
        keep: true,
        remote_build: true,
        confirmed_cu_optin: true,
      });
    });
  });

  it("exposes_local_fibcpugpu_threads_and_spill_options_and_sends_them_at_0_cu", async () => {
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
                job_id: "bench_local_fibcpugpu_1",
                stream_url: "/api/v1/jobs/bench_local_fibcpugpu_1/events",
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
        <BenchmarksView />
      </CockpitProvider>,
    );

    // Local FibCPUGPU options hidden until a fibcpugpu:* target is selected
    expect(screen.queryByLabelText("FibCPUGPU threads")).toBeNull();
    expect(screen.queryByLabelText("FibCPUGPU spill")).toBeNull();

    // Selecting Ultra preset selects fibcpugpu:cuda + fibcpu:fast and exposes FibCPUGPU options
    fireEvent.click(screen.getByRole("button", { name: /Ultra \(50B, 100B\)/i }));
    expect(
      (screen.getByLabelText("Paliers N") as HTMLInputElement).value,
    ).toBe("50000000000,100000000000");
    expect(
      screen.getByRole("checkbox", { name: "fibcpugpu:cuda" }),
    ).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "fibcpu:fast" }),
    ).toBeChecked();

    fireEvent.change(screen.getByLabelText("FibCPUGPU threads"), {
      target: { value: "12" },
    });
    fireEvent.change(screen.getByLabelText("FibCPUGPU spill"), {
      target: { value: "on" },
    });

    fireEvent.click(screen.getByRole("button", { name: "Lancer la campagne" }));

    await waitFor(() => {
      const postCall = fetchMock.mock.calls.find(
        (c) =>
          String(c[0]) === "/api/v1/benchmarks" &&
          (c[1]?.method ?? "GET").toUpperCase() === "POST",
      );
      expect(postCall).toBeDefined();
      const body = JSON.parse(String(postCall![1]?.body));
      expect(body.fibgpu).toBeUndefined();
      expect(body.fibcpugpu).toEqual({ threads: 12, spill: "on" });
    });

    // Verify LogLogChart accent colors classify FibCPUGPU Colab & Hybrid targets under Colab accent
    expect(accentColorForTarget("fibcpugpu:colab:cpu")).toBe(
      "var(--accent-colab)",
    );
    expect(accentColorForTarget("fibcpugpu:colab:cuda")).toBe(
      "var(--accent-colab)",
    );
    expect(accentColorForTarget("fibcpugpu:hybrid")).toBe(
      "var(--accent-colab)",
    );
    expect(accentColorForTarget("fibcpugpu:cuda")).toBe(
      "var(--accent-emerald)",
    );
  });

  it("supports_choc_preset_reference_slopes_scale_selector_ab_labels_and_exports", async () => {
    const campaignA: BenchmarkCampaignResult = {
      job_id: "aaaa11110000",
      created_at: "2026-12-11T10:00:00Z",
      git_commit: "abcdef123456",
      git_dirty: false,
      warmup: 1,
      runs: 5,
      scales: [
        {
          n: "1000000",
          entries: [
            {
              target_id: "fibcpu:fast",
              compute_ms: { min: 1.0, median: 1.1, p95: 1.2, max: 1.3 },
              wall_ms: { min: 2.0, median: 2.2, p95: 2.5, max: 2.8 },
              cu_delta: 0,
            },
            {
              target_id: "poly:py",
              compute_ms: { min: 10.0, median: 11.0, p95: 12.0, max: 13.0 },
              wall_ms: { min: 15.0, median: 16.0, p95: 17.0, max: 18.0 },
              cu_delta: 0,
            },
          ],
        },
        {
          n: "10000000",
          entries: [
            {
              target_id: "fibcpu:fast",
              compute_ms: { min: 11.0, median: 12.0, p95: 13.0, max: 14.0 },
              wall_ms: { min: 14.0, median: 15.0, p95: 16.0, max: 17.0 },
              cu_delta: 0,
            },
            {
              target_id: "poly:py",
              compute_ms: { min: 400.0, median: 420.0, p95: 440.0, max: 450.0 },
              wall_ms: { min: 430.0, median: 450.0, p95: 470.0, max: 480.0 },
              cu_delta: 0,
            },
          ],
        },
      ],
    };

    const campaignB: BenchmarkCampaignResult = {
      ...campaignA,
      job_id: "bbbb22220000",
      created_at: "2026-12-12T11:30:00Z",
    };

    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });

    const createObjectURL = vi.fn(() => "blob:mock-svg");
    const revokeObjectURL = vi.fn();
    vi.stubGlobal("URL", {
      ...URL,
      createObjectURL,
      revokeObjectURL,
    });

    const origCreate = document.createElement.bind(document);
    const downloads: string[] = [];
    vi.spyOn(document, "createElement").mockImplementation(((tag: string) => {
      const el = origCreate(tag);
      if (tag.toLowerCase() === "a") {
        vi.spyOn(el as HTMLAnchorElement, "click").mockImplementation(() => {
          downloads.push((el as HTMLAnchorElement).download);
        });
      }
      return el;
    }) as typeof document.createElement);

    const { container } = render(
      <CockpitProvider initialEnv={makeEnv(false)}>
        <BenchmarksView initialCampaigns={[campaignA, campaignB]} />
      </CockpitProvider>,
    );

    // Preset "Choc des complexités" populates 100K, 1M, 10M & pedagogical targets
    fireEvent.click(
      screen.getByRole("button", { name: /Choc des complexités/i }),
    );
    expect(
      (screen.getByLabelText("Paliers N") as HTMLInputElement).value,
    ).toBe("100000,1000000,10000000");
    expect(screen.getByRole("checkbox", { name: "poly:py" })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "poly:ts" })).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "fibcpu:matrix" }),
    ).toBeChecked();

    // Readable A/B campaign labels (no raw UUID-only option)
    const selectA = screen.getByLabelText(
      "Campagne principale",
    ) as HTMLSelectElement;
    expect(selectA.options[0]?.text).toBe(
      "A : 2026-12-11 10:00 · 1M..10M · 2 cibles",
    );
    expect(selectA.options[1]?.text).toBe(
      "A : 2026-12-12 11:30 · 1M..10M · 2 cibles",
    );

    // Empirical exponents displayed for >= 2 scales
    expect(
      container.querySelector('[data-slope-target="fibcpu:fast"]'),
    ).toHaveTextContent(/α̂ = 1\.04/);
    expect(
      container.querySelector('[data-slope-target="poly:py"]'),
    ).toHaveTextContent(/α̂ = 1\.58/);

    // Reference slopes hidden by default, shown when checked
    expect(screen.queryByTestId("reference-slopes-layer")).toBeNull();
    fireEvent.click(
      screen.getByRole("checkbox", {
        name: /Pentes asymptotiques de référence/i,
      }),
    );
    expect(screen.getByTestId("reference-slopes-layer")).toBeInTheDocument();
    expect(container.querySelector('[data-ref-slope="nlogn"]')).not.toBeNull();
    expect(
      container.querySelector('[data-ref-slope="karatsuba"]'),
    ).not.toBeNull();
    expect(
      container.querySelector('[data-ref-slope="quadratic"]'),
    ).not.toBeNull();

    // BoxBarChart scale selector defaults to largest (10M) and can switch to 1M
    const scaleSelect = screen.getByLabelText(
      "Palier N affiché",
    ) as HTMLSelectElement;
    expect(scaleSelect.value).toBe("10000000");
    fireEvent.change(scaleSelect, { target: { value: "1000000" } });
    expect(
      screen.getByRole("img", {
        name: "Distribution & Coût à N = 1 000 000",
      }),
    ).toBeInTheDocument();

    // Export .svg downloads standalone SVG
    fireEvent.click(
      screen.getByRole("button", { name: "Télécharger .svg (courbe log-log)" }),
    );
    expect(downloads).toContain("fibonacci-loglog-aaaa1111.svg");

    // Copy Markdown & LaTeX tables with "Copié" confirmation
    fireEvent.click(
      screen.getByRole("button", { name: "Copier tableau Markdown" }),
    );
    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith(
        expect.stringContaining("| Palier N | Cible |"),
      );
      expect(screen.getByText("Copié (Markdown)")).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Copier tableau LaTeX" }),
    );
    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith(
        expect.stringContaining("\\toprule"),
      );
      expect(screen.getByText("Copié (LaTeX)")).toBeInTheDocument();
    });

    vi.unstubAllGlobals();
  });
});

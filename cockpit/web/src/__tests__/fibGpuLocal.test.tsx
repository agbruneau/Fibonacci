import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { MaxRoeGauge } from "../components/charts/MaxRoeGauge";
import { CockpitProvider } from "../hooks/useCockpitState";
import type { BenchmarkCampaignResult } from "../types/api";
import { FibGpuLocalView } from "../views/FibGpuLocalView";

describe("Task 24: MaxRoeGauge & FibGpuLocalView (0 CU, D2, K15 OOM, bench local)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("d2_local_controls_enable_threads_only_for_flint_and_forbid_cufft_in_list", () => {
    render(
      <CockpitProvider>
        <FibGpuLocalView />
      </CockpitProvider>,
    );

    const engineSelect = screen.getByLabelText("Moteur FibGPU");
    const threadsInput = screen.getByLabelText("Threads cpu-flint");
    const slowFp64Box = screen.getByLabelText("--allow-slow-fp64");

    // Default cuda-ntt -> threads & allow-slow-fp64 disabled
    expect(threadsInput).toBeDisabled();
    expect(slowFp64Box).toBeDisabled();

    // Switch to cpu-flint -> threads enabled, allow-slow-fp64 disabled
    fireEvent.change(engineSelect, { target: { value: "cpu-flint" } });
    expect(threadsInput).not.toBeDisabled();
    expect(slowFp64Box).toBeDisabled();

    // Switch to cuda-cufft -> allow-slow-fp64 enabled, threads disabled
    fireEvent.change(engineSelect, { target: { value: "cuda-cufft" } });
    expect(threadsInput).toBeDisabled();
    expect(slowFp64Box).not.toBeDisabled();

    // Switch subcmd to list -> cuda-cufft disabled (K02) and engine resets
    const subcmdSelect = screen.getByLabelText("Sous-commande FibGPU");
    fireEvent.change(subcmdSelect, { target: { value: "list" } });
    const cufftOption = screen.getByRole("option", { name: /cuda-cufft/i });
    expect(cufftOption).toBeDisabled();

    // Zero Colab option & zero --export-dec (K12)
    expect(screen.queryByText(/--accelerator/i)).toBeNull();
    expect(screen.queryByText(/--export-dec/i)).toBeNull();
  });

  it("max_roe_gauge_renders_4_labeled_zones", () => {
    const cases: Array<[number, string]> = [
      [0.0472, "Sûr < 0.15"],
      [0.22, "Modéré 0.15–0.30"],
      [0.35, "Alerte >= 0.30"],
      [0.42, "Échec >= 0.40"],
    ];

    const { rerender } = render(<MaxRoeGauge value={0.0472} />);
    for (const [val, expectedLabel] of cases) {
      rerender(<MaxRoeGauge value={val} />);
      const meter = screen.getByRole("meter", {
        name: "Jauge max_roe cuda-cufft",
      });
      expect(meter).toHaveAttribute("aria-valuenow", String(val));
      expect(screen.getByText(expectedLabel)).toBeInTheDocument();
    }
  });

  it("oom_assistance_distinguishes_cuda_ntt_from_cuda_cufft", () => {
    const { rerender } = render(
      <CockpitProvider>
        <FibGpuLocalView
          initialOom={{
            engine: "cuda-ntt",
            message: "VRAM insuffisante sur cuda-ntt",
            maxSupportedN: "55000000000",
          }}
        />
      </CockpitProvider>,
    );

    const applyMaxBtn = screen.getByRole("button", {
      name: "Appliquer N = 55 000 000 000",
    });
    fireEvent.click(applyMaxBtn);
    expect(
      (screen.getByLabelText("Indice N FibGPU") as HTMLInputElement).value,
    ).toBe("55000000000");

    // cuda-cufft OOM (no max_supported_n) -> switch to cuda-ntt
    rerender(
      <CockpitProvider key="cufft-oom">
        <FibGpuLocalView
          initialOom={{
            engine: "cuda-cufft",
            message: "VRAM pre-allocation guard exceeded (19.56 Gio > 15.78 Gio)",
          }}
        />
      </CockpitProvider>,
    );
    expect(
      screen.getByRole("button", { name: "Basculer vers cuda-ntt" }),
    ).toBeInTheDocument();
  });

  it("local_bench_table_shows_percentiles_and_downloads_report_by_ticket", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({ ticket: "tkt_report_1", expires_in_sec: 30 }),
        { status: 200 },
      ),
    );

    const clickedHrefs: string[] = [];
    const origCreate = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((tag: string) => {
      const el = origCreate(tag);
      if (tag.toLowerCase() === "a") {
        vi.spyOn(el as HTMLAnchorElement, "click").mockImplementation(() => {
          clickedHrefs.push((el as HTMLAnchorElement).getAttribute("href") ?? "");
        });
      }
      return el;
    }) as typeof document.createElement);

    const benchResult: BenchmarkCampaignResult = {
      job_id: "bench_local_1",
      git_commit: "abcdef12",
      git_dirty: false,
      warmup: 1,
      runs: 5,
      scales: [
        {
          n: "1000000000",
          entries: [
            {
              target_id: "fibgpu:cuda-ntt",
              compute_ms: { min: 230.1, median: 236.1, p95: 241.5, max: 245.0 },
              wall_ms: { min: 470.0, median: 476.9, p95: 485.0, max: 490.0 },
              cu_delta: 0,
            },
          ],
        },
      ],
    };

    render(
      <CockpitProvider>
        <FibGpuLocalView initialBenchResult={benchResult} />
      </CockpitProvider>,
    );

    expect(screen.getByText("236.1 ms")).toBeInTheDocument();
    expect(screen.getByText("241.5 ms")).toBeInTheDocument();
    expect(screen.getByText("0.00 CU")).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: "Télécharger rapport (.txt)" }),
    );
    await waitFor(() => {
      expect(clickedHrefs).toEqual([
        "/api/v1/jobs/bench_local_1/report?format=txt&ticket=tkt_report_1",
      ]);
    });
  });

  it("live_sse_updates_max_roe_and_bench_result_validates_scales_and_handles_build_missing_target", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const benchCampaign: BenchmarkCampaignResult = {
      job_id: "gpu_bench_live_1",
      git_commit: "1234abcd",
      git_dirty: false,
      warmup: 1,
      runs: 5,
      scales: [
        {
          n: "100000000",
          entries: [
            {
              target_id: "fibgpu:cuda-ntt",
              compute_ms: { min: 19.2, median: 20.4, p95: 21.1, max: 22.0 },
              wall_ms: { min: 40.0, median: 42.3, p95: 44.0, max: 45.0 },
              cu_delta: 0,
            },
          ],
        },
      ],
    };

    let runCalls = 0;
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/runs") {
          runCalls += 1;
          if (runCalls === 1) {
            return Promise.resolve(
              new Response(
                JSON.stringify({
                  job_id: "gpu_cufft_live_1",
                  stream_url: "/api/v1/jobs/gpu_cufft_live_1/events",
                }),
                { status: 202 },
              ),
            );
          }
          return Promise.resolve(
            new Response(
              JSON.stringify({
                error: {
                  code: "ERR_BINARY_MISSING",
                  message: "Binaire fibgpu manquant",
                  suggested_actions: ["build_missing_target"],
                },
              }),
              { status: 422 },
            ),
          );
        }
        if (url === "/api/v1/benchmarks") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "gpu_bench_live_1",
                stream_url: "/api/v1/jobs/gpu_bench_live_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/benchmarks/gpu_bench_live_1") {
          return Promise.resolve(
            new Response(JSON.stringify(benchCampaign), { status: 200 }),
          );
        }
        if (url === "/api/v1/builds") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "build_gpu_1",
                stream_url: "/api/v1/jobs/build_gpu_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider>
        <FibGpuLocalView connectFn={mockConnect} />
      </CockpitProvider>,
    );

    // 1. Live SSE max_roe via target.completed + job.completed
    fireEvent.change(screen.getByLabelText("Moteur FibGPU"), {
      target: { value: "cuda-cufft" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer FibGPU Local (0 CU)" }),
    );

    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/gpu_cufft_live_1/events")).toBe(
        true,
      );
    });

    const runH = handlersByUrl.get("/api/v1/jobs/gpu_cufft_live_1/events")!;
    act(() => {
      runH.onEvent?.("target.completed", {
        target_id: "fibgpu:cuda-cufft",
        status: "succeeded",
        exit_code: 0,
        command_preview: "fibgpu run 1000000000 --engine cuda-cufft",
        compute_ms: 95.0,
        verify_ms: 4.0,
        wall_ms: 130.0,
        max_roe: 0.24,
        cu_delta: 0,
      });
      runH.onEvent?.("job.completed", {
        job_id: "gpu_cufft_live_1",
        state: "succeeded",
        finished_at: "2026-12-11T12:00:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByText("0.2400")).toBeInTheDocument();
      expect(screen.getByText("Modéré 0.15–0.30")).toBeInTheDocument();
    });

    // 2. Client validation on benchScales blocks invalid values
    const scalesInput = screen.getByLabelText(
      /Échelles N \(séparées par virgules\)/i,
    );
    fireEvent.change(scalesInput, { target: { value: "1000,bad_scale" } });
    fireEvent.click(screen.getByRole("button", { name: "Lancer bench local" }));
    expect(screen.getByText(/Échelle invalide "bad_scale"/i)).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalledWith(
      "/api/v1/benchmarks",
      expect.anything(),
    );

    // 3. Valid local bench -> SSE completion fetches GET /api/v1/benchmarks/{jobId}
    fireEvent.change(screen.getByLabelText("Moteur FibGPU"), {
      target: { value: "cuda-ntt" },
    });
    fireEvent.change(scalesInput, { target: { value: "100000000" } });
    fireEvent.click(screen.getByRole("button", { name: "Lancer bench local" }));

    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/gpu_bench_live_1/events")).toBe(
        true,
      );
    });

    const benchH = handlersByUrl.get("/api/v1/jobs/gpu_bench_live_1/events")!;
    act(() => {
      benchH.onEvent?.("job.completed", {
        job_id: "gpu_bench_live_1",
        state: "succeeded",
        finished_at: "2026-12-11T12:01:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByText("20.4 ms")).toBeInTheDocument();
      expect(screen.getByText("42.3 ms")).toBeInTheDocument();
    });

    // 4. ERR_BINARY_MISSING -> build_missing_target calls POST /api/v1/builds
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer FibGPU Local (0 CU)" }),
    );
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Compiler la cible manquante" }),
      ).toBeInTheDocument();
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Compiler la cible manquante" }),
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/builds",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ targets: ["fibgpu:cuda-ntt"] }),
        }),
      );
    });
  });
});

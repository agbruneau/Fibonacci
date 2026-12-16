import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { CockpitProvider, useCockpitState } from "../hooks/useCockpitState";
import type { EnvSnapshot, FibCpuGpuDoctorReport } from "../types/api";
import { ExpertsView } from "../views/ExpertsView";
import { FibCpuGpuExpertView } from "../views/FibCpuGpuExpertView";

function makeDoctor(memoryMode: "ram" | "spill-odirect", wslRec = false): FibCpuGpuDoctorReport {
  return {
    schema_version: 1,
    command: "doctor",
    ok: true,
    host: {
      os: "linux-wsl2",
      cpu_cores: 24,
      mem_total_bytes: "34359738368",
      mem_available_bytes: memoryMode === "ram" ? "27917287424" : "17179869184",
      gpu_name: "NVIDIA RTX 5080 Laptop",
      vram_free_bytes: "16106127360",
      nvme_free_bytes: "107374182400",
      memory_mode_100b: memoryMode,
      wslconfig_recommended: wslRec,
    },
    checks: [
      { id: "avx2", ok: true, detail: "AVX2+BMI2 actifs" },
      { id: "cuda_sm120", ok: true, detail: "RTX 5080 Blackwell détectée" },
    ],
  };
}

describe("T15: FibCpuGpuExpertView (doctor, range/stride, stream, calibrate, 0 CU)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders_doctor_host_metrics_and_memory_mode_badges", () => {
    const { rerender } = render(
      <CockpitProvider>
        <FibCpuGpuExpertView initialDoctor={makeDoctor("ram", false)} />
      </CockpitProvider>,
    );

    expect(screen.getByTestId("fibcpugpu-memory-mode")).toHaveTextContent("ram");
    expect(screen.getByText(/AVX2\+BMI2 actifs/i)).toBeInTheDocument();
    expect(screen.queryByText(/\.wslconfig/i)).toBeNull();

    rerender(
      <CockpitProvider>
        <FibCpuGpuExpertView initialDoctor={makeDoctor("spill-odirect", true)} />
      </CockpitProvider>,
    );

    expect(screen.getByTestId("fibcpugpu-memory-mode")).toHaveTextContent(
      "spill-odirect",
    );
    expect(screen.getByText(/\.wslconfig/i)).toBeInTheDocument();
  });

  it("loads_doctor_from_api_and_refreshes_on_click", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify(makeDoctor("ram", false)), { status: 200 }),
    );

    render(
      <CockpitProvider>
        <FibCpuGpuExpertView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("fibcpugpu-memory-mode")).toHaveTextContent("ram");
    });

    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/fibcpugpu/doctor",
      expect.anything(),
    );

    fireEvent.click(screen.getByRole("button", { name: "Actualiser Doctor" }));
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2);
    });
  });

  it("validates_range_bounds_and_stride_step_and_renders_reports_on_sse_completion", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/fibcpugpu/range") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "job_range_1",
                stream_url: "/api/v1/jobs/job_range_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/fibcpugpu/stream") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "job_stream_1",
                stream_url: "/api/v1/jobs/job_stream_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/fibcpugpu/calibrate") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "job_cal_1",
                stream_url: "/api/v1/jobs/job_cal_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/jobs/job_range_1") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                id: "job_range_1",
                kind: "range",
                state: "succeeded",
                created_at: "2026-12-14T00:00:00Z",
                request: { start: "0", end: "1000" },
                results: [],
                total_cu_delta: 0,
                extra_kind: "fibcpugpu_range",
                extra_result: {
                  schema_version: 1,
                  command: "range",
                  engine: "cpu-avx2",
                  memory_mode: "ram",
                  start: "0",
                  end: "1000",
                  step: "1",
                  format: "digest",
                  count: "1001",
                  last_bitlen: "695",
                  last_sci: "4.346656e+208",
                  total_bits: "348000",
                  digest: {
                    xor64: "0x1111",
                    sum64: "0x2222",
                    indexed_mix_xor64: "0x3333",
                  },
                  seed_ms: 0.1,
                  step_ms: 0.4,
                  compute_ms: 0.5,
                  wall_ms: 1.2,
                  cu_delta: 0,
                  command_preview: "fibcpugpu range --start 0 --end 1000 --json",
                },
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/jobs/job_stream_1") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                id: "job_stream_1",
                kind: "stream",
                state: "succeeded",
                created_at: "2026-12-14T00:00:00Z",
                request: { start: "0", end: "1000000000" },
                results: [],
                total_cu_delta: 0,
                extra_kind: "fibcpugpu_stream",
                extra_result: {
                  schema_version: 1,
                  command: "stream",
                  engine: "cuda",
                  start: "0",
                  end: "1000000000",
                  format: "digest",
                  count: "1000000001",
                  digest: {
                    xor64: "0xaaaa",
                    sum64: "0xbbbb",
                    indexed_mix_xor64: "0xcccc",
                  },
                  fallback_bf512_count: "0",
                  compute_ms: 372.6,
                  wall_ms: 410.2,
                  cu_delta: 0,
                },
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/jobs/job_cal_1") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                id: "job_cal_1",
                kind: "calibrate",
                state: "succeeded",
                created_at: "2026-12-14T00:00:00Z",
                request: { engine: "auto", spill: "auto" },
                results: [],
                total_cu_delta: 0,
                extra_kind: "fibcpugpu_calibrate",
                extra_result: {
                  schema_version: 1,
                  command: "bench --calibrate",
                  memory_mode: "spill-odirect",
                  profile_path: "~/.fibcpugpu_calibration.json",
                  calibrated_at: "2026-12-14T00:00:00Z",
                  ttl_days: 7,
                  thresholds: {
                    auto_cuda_min_n: "50000000",
                    toom3_limbs: 256,
                    ntt_limbs_24t: 8192,
                  },
                  abba_tours: 10,
                  confidence_score: 0.99,
                  cu_delta: 0,
                },
              }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider>
        <FibCpuGpuExpertView
          initialDoctor={makeDoctor("ram", false)}
          connectFn={mockConnect}
        />
      </CockpitProvider>,
    );

    // Bounds validation: end < start blocked client-side
    fireEvent.change(screen.getByLabelText("start (uint64)"), {
      target: { value: "500" },
    });
    fireEvent.change(screen.getByLabelText("end (uint64)"), {
      target: { value: "100" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer fibcpugpu range" }),
    );
    expect(
      screen.getByText(/La borne end doit être supérieure ou égale à start/i),
    ).toBeInTheDocument();

    // Restore valid bounds and verify stride bad step rejected
    fireEvent.change(screen.getByLabelText("start (uint64)"), {
      target: { value: "0" },
    });
    fireEvent.change(screen.getByLabelText("end (uint64)"), {
      target: { value: "1000" },
    });
    fireEvent.click(screen.getByRole("button", { name: "stride" }));
    fireEvent.change(screen.getByLabelText(/step/i), {
      target: { value: "abc" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer fibcpugpu stride" }),
    );
    expect(screen.getByText(/Pas invalide/i)).toBeInTheDocument();

    // Submit valid range
    fireEvent.click(screen.getByRole("button", { name: "range" }));
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer fibcpugpu range" }),
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/fibcpugpu/range",
        expect.objectContaining({ method: "POST" }),
      );
    });

    await waitFor(() => {
      expect(
        handlersByUrl.has("/api/v1/jobs/job_range_1/events"),
      ).toBe(true);
    });

    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/job_range_1/events");
      h?.onEvent?.("expert.completed", {
        job_id: "job_range_1",
        kind: "fibcpugpu_range",
        status: "succeeded",
        payload: {
          schema_version: 1,
          command: "range",
          engine: "cpu-avx2",
          memory_mode: "ram",
          start: "0",
          end: "1000",
          step: "1",
          format: "digest",
          count: "1001",
          last_bitlen: "695",
          last_sci: "4.346656e+208",
          total_bits: "348000",
          digest: {
            xor64: "0x1111",
            sum64: "0x2222",
            indexed_mix_xor64: "0x3333",
          },
          seed_ms: 0.1,
          step_ms: 0.4,
          compute_ms: 0.5,
          wall_ms: 1.2,
          cu_delta: 0,
          command_preview: "fibcpugpu range --start 0 --end 1000 --json",
        },
      });
      h?.onEvent?.("job.completed", {
        job_id: "job_range_1",
        state: "succeeded",
        finished_at: "2026-12-14T00:00:01Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByTestId("fibcpugpu-range-result")).toBeInTheDocument();
      expect(screen.getByTestId("range-memory-mode")).toHaveTextContent("ram");
      expect(screen.getByText(/0x1111/)).toBeInTheDocument();
    });

    // Submit stream
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer fibcpugpu stream" }),
    );
    await waitFor(() => {
      expect(
        handlersByUrl.has("/api/v1/jobs/job_stream_1/events"),
      ).toBe(true);
    });
    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/job_stream_1/events");
      h?.onEvent?.("expert.completed", {
        job_id: "job_stream_1",
        kind: "fibcpugpu_stream",
        status: "succeeded",
        payload: {
          schema_version: 1,
          command: "stream",
          engine: "cuda",
          start: "0",
          end: "1000000000",
          format: "digest",
          count: "1000000001",
          digest: {
            xor64: "0xaaaa",
            sum64: "0xbbbb",
            indexed_mix_xor64: "0xcccc",
          },
          fallback_bf512_count: "0",
          compute_ms: 372.6,
          wall_ms: 410.2,
          cu_delta: 0,
        },
      });
      h?.onEvent?.("job.completed", {
        job_id: "job_stream_1",
        state: "succeeded",
        finished_at: "2026-12-14T00:00:02Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByTestId("fibcpugpu-stream-result")).toBeInTheDocument();
      expect(screen.getByText(/BF512_hits=0/)).toBeInTheDocument();
      expect(screen.getByText(/0xaaaa/)).toBeInTheDocument();
    });

    // Submit calibrate
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer --calibrate" }),
    );
    await waitFor(() => {
      expect(
        handlersByUrl.has("/api/v1/jobs/job_cal_1/events"),
      ).toBe(true);
    });
    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/job_cal_1/events");
      h?.onEvent?.("expert.completed", {
        job_id: "job_cal_1",
        kind: "fibcpugpu_calibrate",
        status: "succeeded",
        payload: {
          schema_version: 1,
          command: "bench --calibrate",
          memory_mode: "spill-odirect",
          profile_path: "~/.fibcpugpu_calibration.json",
          calibrated_at: "2026-12-14T00:00:00Z",
          ttl_days: 7,
          thresholds: {
            auto_cuda_min_n: "50000000",
            toom3_limbs: 256,
            ntt_limbs_24t: 8192,
          },
          abba_tours: 10,
          confidence_score: 0.99,
          cu_delta: 0,
        },
      });
      h?.onEvent?.("job.completed", {
        job_id: "job_cal_1",
        state: "succeeded",
        finished_at: "2026-12-14T00:00:03Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(
        screen.getByTestId("fibcpugpu-calibrate-result"),
      ).toBeInTheDocument();
      expect(screen.getByTestId("calibrate-memory-mode")).toHaveTextContent(
        "spill-odirect",
      );
      expect(screen.getByText(/ntt_limbs_24t=8192/)).toBeInTheDocument();
    });

    // Strictly 0 call to /api/v1/colab
    const urls = fetchMock.mock.calls.map((c) => String(c[0]));
    expect(urls.some((u) => u.includes("/api/v1/colab"))).toBe(false);
  });

  it("experts_view_mounts_fibcpugpu_tab_correctly", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/fibcpugpu/doctor") {
        return Promise.resolve(
          new Response(JSON.stringify(makeDoctor("ram", false)), {
            status: 200,
          }),
        );
      }
      return Promise.resolve(
        new Response(
          JSON.stringify({ error: { code: "ERR_NOT_FOUND", message: "none" } }),
          { status: 404 },
        ),
      );
    });

    render(
      <CockpitProvider initialView="experts" initialExpertTab="fibcpugpu">
        <ExpertsView initialTab="fibcpugpu" />
      </CockpitProvider>,
    );

    const tab = screen.getByRole("tab", { name: /FibCPUGPU \(C2-C5/i });
    expect(tab).toHaveAttribute("aria-selected", "true");
    await waitFor(() => {
      expect(screen.getByTestId("fibcpugpu-memory-mode")).toHaveTextContent("ram");
    });
  });

  it("sec_cu_01_locks_fibcpugpu_colab_hybrid_when_disabled_and_never_calls_colab", () => {
    const fetchMock = vi.spyOn(globalThis, "fetch");
    render(
      <CockpitProvider>
        <FibCpuGpuExpertView initialDoctor={makeDoctor("ram", false)} />
      </CockpitProvider>,
    );

    expect(screen.getByText(/SEC-CU-01 : Opt-in Colab verrouillé par défaut/i)).toBeInTheDocument();
    const colabBtn = screen.getByRole("button", { name: /Lancer FibCPUGPU sur Colab/i });
    expect(colabBtn).toBeDisabled();
    const urls = fetchMock.mock.calls.map((c) => String(c[0]));
    expect(urls.some((u) => u.includes("/api/v1/colab"))).toBe(false);
  });

  it("fibcpugpu_colab_and_hybrid_confirm_modal_submits_confirmed_cu_optin_and_disables_high_mem_on_l4_g4_h100", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/runs") {
        return Promise.resolve(
          new Response(
            JSON.stringify({ job_id: "hyb_1", stream_url: "/api/v1/jobs/hyb_1/events" }),
            { status: 202 },
          ),
        );
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200 }));
    });

    const envWithColab: EnvSnapshot = {
      probing: false,
      host_os: "windows",
      host_arch: "amd64",
      wsl_ready: true,
      wsl_mem_avail_bytes: "32212254720",
      gpu: null,
      toolchains: [],
      targets: [],
      oracle_fibc_ok: true,
      zstd_available: true,
      fibcpu_gmp_available: true,
      colab_enabled: true,
    };
    render(
      <CockpitProvider initialEnv={envWithColab} hydrateConfig={false}>
        <FibCpuGpuExpertView initialDoctor={makeDoctor("ram", false)} />
      </CockpitProvider>,
    );

    const accelSelect = screen.getByLabelText("Accélérateur GPU");
    const highMemBox = screen.getByRole("checkbox", { name: /--high-mem/i });
    for (const gpu of ["L4", "G4", "H100"]) {
      fireEvent.change(accelSelect, { target: { value: gpu } });
      expect(highMemBox).toBeDisabled();
    }

    fireEvent.change(screen.getByLabelText("Cible Colab / Hybride"), {
      target: { value: "fibcpugpu:hybrid" },
    });
    const colabBtn = screen.getByRole("button", { name: /Lancer FibCPUGPU sur Colab/i });
    expect(colabBtn).toBeEnabled();
    fireEvent.click(colabBtn);

    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/cible=hybrid/i)).toBeInTheDocument();
    expect(within(dialog).getByText(/colab_gpu=T4/i)).toBeInTheDocument();
    expect(within(dialog).getByText(/colab_cpu_workers=2/i)).toBeInTheDocument();
    expect(within(dialog).getByText(/max_cu=0\.15 \(coupe-circuit strict\)/i)).toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole("button", { name: /Confirmer et lancer/i }));
    await waitFor(() => {
      const runCall = fetchMock.mock.calls.find((c) => String(c[0]) === "/api/v1/runs");
      expect(runCall).toBeDefined();
      const body = JSON.parse(String(runCall?.[1]?.body ?? "{}"));
      expect(body.targets).toEqual(["fibcpugpu:hybrid"]);
      expect(body.fibcpugpu.colab.confirmed_cu_optin).toBe(true);
      expect(body.fibcpugpu.colab.target).toBe("hybrid");
      expect(body.fibcpugpu.colab.colab_gpu).toBe("T4");
      expect(body.fibcpugpu.colab.colab_cpu_workers).toBe(2);
      expect(body.fibcpugpu.colab.max_cu).toBe(0.15);
      expect(body.fibcpugpu.colab.hard_max_cu).toBe(true);
    });
  });

  it("consumes_fibcpugpu_colab_preset_prefills_form_clears_preset_and_never_auto_submits", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch");

    function PresetDriver() {
      const { activeView, expertTab, colabPreset, openColabReplayPreset } =
        useCockpitState();
      return (
        <div>
          <div data-testid="preset-state">
            {activeView}|{expertTab}|{colabPreset ? "pending" : "cleared"}
          </div>
          <button
            type="button"
            onClick={() =>
              openColabReplayPreset({
                mode: "single",
                n: "50000000000",
                targets: ["fibcpugpu:hybrid"],
                format: "none",
                fibcpugpu: {
                  colab: {
                    target: "hybrid",
                    colab_gpu: "L4",
                    colab_cpu_workers: 3,
                    high_mem: true,
                    session: "exp-hyb-50b",
                    keep: true,
                    remote_build: true,
                    allow_wan_export: true,
                    max_cu: 0.25,
                    hard_max_cu: false,
                    confirmed_cu_optin: true,
                  },
                },
              })
            }
          >
            Injecter preset FibCPUGPU
          </button>
          <button
            type="button"
            onClick={() =>
              openColabReplayPreset({
                mode: "single",
                n: "10000000000",
                targets: ["fibgpu:colab:cuda-ntt"],
                format: "bin",
                fibgpu: {
                  colab: {
                    accelerator: "A100",
                    confirmed_cu_optin: true,
                  },
                },
              })
            }
          >
            Injecter preset FibGPU
          </button>
        </div>
      );
    }

    render(
      <CockpitProvider initialView="history">
        <PresetDriver />
        <FibCpuGpuExpertView initialDoctor={makeDoctor("ram", false)} />
      </CockpitProvider>,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Injecter preset FibCPUGPU" }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("preset-state")).toHaveTextContent(
        "experts|fibcpugpu|cleared",
      );
    });

    expect(
      (screen.getByLabelText("Cible Colab / Hybride") as HTMLSelectElement)
        .value,
    ).toBe("fibcpugpu:hybrid");
    expect((screen.getByLabelText("Indice N") as HTMLInputElement).value).toBe(
      "50000000000",
    );
    expect(
      (screen.getByLabelText("--colab-gpu") as HTMLSelectElement).value,
    ).toBe("L4");
    expect(
      (screen.getByLabelText("--colab-cpu-workers (0..3)") as HTMLInputElement)
        .value,
    ).toBe("3");
    expect(
      (screen.getByLabelText("Plafond --max-cu") as HTMLInputElement).value,
    ).toBe("0.25");
    expect(
      (screen.getByLabelText("Session Colab (--session)") as HTMLInputElement)
        .value,
    ).toBe("exp-hyb-50b");
    expect(screen.getByRole("checkbox", { name: "--keep" })).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "--allow-wan-export" }),
    ).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "hard_max_cu" }),
    ).not.toBeChecked();

    // Strict 0 CU: modal NOT opened and 0 API call submitted automatically
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(fetchMock).not.toHaveBeenCalled();

    // A FibGPU Colab preset routes to fibgpu-colab and is NOT cleared by FibCpuGpuExpertView
    fireEvent.click(
      screen.getByRole("button", { name: "Injecter preset FibGPU" }),
    );
    expect(screen.getByTestId("preset-state")).toHaveTextContent(
      "experts|fibgpu-colab|pending",
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { SseHandlers } from "../api/sse";
import { CockpitProvider, useCockpitState } from "../hooks/useCockpitState";
import { isColabOrHybridTarget } from "../lib/academicExport";
import { buildGuidedScenarios } from "../lib/guidedScenarios";
import { evaluateClientRunWarnings } from "../lib/validators";
import type {
  EnvSnapshot,
  JobRecord,
  RunRequest,
  TargetID,
  TargetStatus,
} from "../types/api";
import { DashboardView } from "../views/DashboardView";
import { StudioResultsPanel } from "../views/StudioResultsPanel";
import { StudioView } from "../views/StudioView";

const THIRTEEN_LOCAL_TARGETS: TargetID[] = [
  "fibcpu:fast",
  "fibcpu:matrix",
  "fibcpu:fft",
  "fibcpu:all",
  "poly:go",
  "poly:rust",
  "poly:ts",
  "poly:py",
  "fibgpu:cpu-flint",
  "fibgpu:cuda-ntt",
  "fibgpu:cuda-cufft",
  "fibcpugpu:cpu",
  "fibcpugpu:cuda",
];

function makeEnvSnapshot(
  staleIds: TargetID[] = [],
  unavailableIds: TargetID[] = [],
): EnvSnapshot {
  const targets: TargetStatus[] = THIRTEEN_LOCAL_TARGETS.map((id) => {
    const unavailable = unavailableIds.includes(id);
    const stale = staleIds.includes(id);
    return {
      info: {
        id,
        approach: id.startsWith("fibcpu:")
          ? "FibCPU"
          : id.startsWith("poly:")
            ? "FibPolyglotte"
            : id.startsWith("fibcpugpu:")
              ? "FibCPUGPU"
              : "FibGPU",
        available: !unavailable,
        max_single_n:
          id === "poly:py"
            ? "10000000"
            : id === "fibcpugpu:cuda" || id === "fibcpu:fast"
              ? "100000000000"
              : "10000000000",
        supports_list: id !== "fibgpu:cuda-cufft",
        supports_sci: true,
        supports_raw_fibc_stdout:
          !id.startsWith("fibgpu:") && id !== "fibcpugpu:cuda",
      },
      state: unavailable ? "unavailable" : stale ? "stale" : "ready",
      ...(unavailable ? { skip_reason: "GPU CUDA absent" } : {}),
    };
  });

  return {
    probing: false,
    host_os: "windows",
    host_arch: "amd64",
    wsl_ready: true,
    wsl_mem_avail_bytes: "42949672960",
    gpu: {
      name: "NVIDIA RTX 5080 Laptop",
      driver: "570.00",
      vram_total_mib: 16303,
      vram_free_mib: 15100,
      fp64_ratio: 64,
    },
    toolchains: [
      { name: "Go", version: "1.26.1", available: true },
      { name: "Rust", version: "1.86.0", available: true },
    ],
    targets,
    oracle_fibc_ok: true,
    zstd_available: true,
    fibcpu_gmp_available: false,
    colab_enabled: false,
  };
}

describe("Task 9 & 16: App, DashboardView, StudioView & StudioResultsPanel", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.documentElement.removeAttribute("data-theme");
    document.documentElement.removeAttribute("data-present");
    try {
      window.localStorage.removeItem("fibonacci-cockpit:projector-mode");
    } catch {
      // ignore
    }
  });

  it("dashboard_shows_probing_skeleton_then_11_targets_stale_rebuild_and_zero_colab", async () => {
    let resolveEnv!: (res: Response) => void;
    const envPromise = new Promise<Response>((resolve) => {
      resolveEnv = resolve;
    });

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/env") {
          return envPromise;
        }
        if (url === "/api/v1/records") {
          return Promise.resolve(
            new Response(JSON.stringify({ records: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/jobs") {
          return Promise.resolve(
            new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/builds") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "build_job_1",
                stream_url: "/api/v1/jobs/build_job_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider>
        <DashboardView enableTelemetry={false} />
      </CockpitProvider>,
    );

    // Probing skeleton visible before GET /api/v1/env resolves
    expect(screen.getByTestId("probing-skeleton")).toBeInTheDocument();

    // Resolve env with 11 local targets, 2 stale
    resolveEnv(
      new Response(
        JSON.stringify(makeEnvSnapshot(["poly:rust", "poly:ts"])),
        { status: 200 },
      ),
    );

    await waitFor(() => {
      expect(screen.queryByTestId("probing-skeleton")).toBeNull();
      expect(screen.getByText("Binaire périmé")).toBeInTheDocument();
    });

    // All 13 local targets rendered
    for (const id of THIRTEEN_LOCAL_TARGETS) {
      expect(screen.getByText(id)).toBeInTheDocument();
    }

    // Rebuild stale targets button calls POST /api/v1/builds
    const rebuildBtn = screen.getByRole("button", {
      name: /Reconstruire les cibles périmées/i,
    });
    fireEvent.click(rebuildBtn);

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/builds",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ targets: ["poly:rust", "poly:ts"] }),
        }),
      );
    });

    // Strictly 0 call to /api/v1/colab/*
    const calledUrls = fetchMock.mock.calls.map((c) => String(c[0]));
    expect(calledUrls.some((u) => u.includes("/api/v1/colab"))).toBe(false);
  });

  it("dashboard_skips_skeleton_flash_when_env_present_shows_active_job_bar_and_refreshes_env_on_build_done", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const pendingEnv = new Promise<Response>(() => {
      // stays pending to ensure no skeleton flash while env already present
    });

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/env") {
          return pendingEnv;
        }
        if (url === "/api/v1/env/refresh") {
          return Promise.resolve(
            new Response(JSON.stringify(makeEnvSnapshot([])), { status: 200 }),
          );
        }
        if (url === "/api/v1/records") {
          return Promise.resolve(
            new Response(JSON.stringify({ records: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/jobs") {
          return Promise.resolve(
            new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/builds") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "build_live_1",
                stream_url: "/api/v1/jobs/build_live_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider initialEnv={makeEnvSnapshot(["poly:rust"])}>
        <DashboardView enableTelemetry={false} buildConnectFn={mockConnect} />
      </CockpitProvider>,
    );

    // No skeleton flash when env is already hydrated
    expect(screen.queryByTestId("probing-skeleton")).toBeNull();
    expect(screen.getByText("poly:rust")).toBeInTheDocument();

    // Launch build -> ActiveJobBar appears
    fireEvent.click(
      screen.getByRole("button", { name: /Reconstruire les cibles périmées/i }),
    );

    await waitFor(() => {
      expect(
        screen.getByRole("region", { name: /Compilation.*build_live_1/i }),
      ).toBeInTheDocument();
    });

    const sseHandlers = handlersByUrl.get("/api/v1/jobs/build_live_1/events");
    expect(sseHandlers).toBeDefined();

    // Complete build -> triggers POST /api/v1/env/refresh automatically
    act(() => {
      sseHandlers?.onEvent?.("job.completed", {
        job_id: "build_live_1",
        state: "succeeded",
        finished_at: "2026-12-11T12:00:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/env/refresh",
        expect.objectContaining({ method: "POST" }),
      );
    });
  });

  it("dashboard_shortcuts_check_cuda_ntt_availability_and_fallback_cleanly", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/env") {
        return Promise.resolve(
          new Response(
            JSON.stringify(makeEnvSnapshot([], ["fibgpu:cuda-ntt"])),
            { status: 200 },
          ),
        );
      }
      if (url === "/api/v1/records") {
        return Promise.resolve(
          new Response(JSON.stringify({ records: [] }), { status: 200 }),
        );
      }
      if (url === "/api/v1/jobs") {
        return Promise.resolve(
          new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    function PresetProbe() {
      const { activeView, studioPreset } = useCockpitState();
      return (
        <div data-testid="shortcut-probe">
          {activeView}|{(studioPreset?.targets ?? []).join(",")}
        </div>
      );
    }

    render(
      <CockpitProvider initialEnv={makeEnvSnapshot([], ["fibgpu:cuda-ntt"])}>
        <PresetProbe />
        <DashboardView enableTelemetry={false} />
      </CockpitProvider>,
    );

    expect(
      screen.getByText(/fibgpu:cuda-ntt indisponible/i),
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Duel 1B CPU vs GPU/i }));
    expect(screen.getByTestId("shortcut-probe").textContent).toBe(
      "studio|fibcpu:fast,poly:rust,fibgpu:cpu-flint,fibcpugpu:cpu,fibcpugpu:cuda",
    );
  });

  it("dashboard_hides_colab_and_hybrid_targets_and_express_fallback_includes_fibcpugpu_cpu", () => {
    const base = makeEnvSnapshot(THIRTEEN_LOCAL_TARGETS, []);
    const envWithColab: EnvSnapshot = {
      ...base,
      targets: [
        ...base.targets,
        {
          info: {
            id: "fibcpugpu:colab:cpu",
            approach: "FibCPUGPU",
            available: true,
            max_single_n: "100000000000",
            supports_list: false,
            supports_sci: true,
            supports_raw_fibc_stdout: false,
          },
          state: "ready",
        },
        {
          info: {
            id: "fibcpugpu:colab:cuda",
            approach: "FibCPUGPU",
            available: true,
            max_single_n: "100000000000",
            supports_list: false,
            supports_sci: true,
            supports_raw_fibc_stdout: false,
          },
          state: "ready",
        },
        {
          info: {
            id: "fibcpugpu:hybrid",
            approach: "FibCPUGPU",
            available: true,
            max_single_n: "100000000000",
            supports_list: false,
            supports_sci: true,
            supports_raw_fibc_stdout: false,
          },
          state: "ready",
        },
      ],
    };

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/env") {
        return Promise.resolve(
          new Response(JSON.stringify(envWithColab), { status: 200 }),
        );
      }
      return Promise.resolve(
        new Response(JSON.stringify({ records: [], jobs: [] }), { status: 200 }),
      );
    });

    function PresetProbe() {
      const { studioPreset } = useCockpitState();
      return (
        <div data-testid="express-probe">
          {(studioPreset?.targets ?? []).join(",")}
        </div>
      );
    }

    render(
      <CockpitProvider initialEnv={envWithColab}>
        <PresetProbe />
        <DashboardView enableTelemetry={false} />
      </CockpitProvider>,
    );

    // Colab & hybrid targets must never appear in the local matrix
    expect(screen.queryByText("fibcpugpu:colab:cpu")).toBeNull();
    expect(screen.queryByText("fibcpugpu:colab:cuda")).toBeNull();
    expect(screen.queryByText("fibcpugpu:hybrid")).toBeNull();
    expect(screen.getByText("fibcpugpu:cpu")).toBeInTheDocument();

    // All targets stale -> readyLocalIds is empty -> expressLocalTargets fallback includes fibcpugpu:cpu
    fireEvent.click(
      screen.getByRole("button", { name: /Polyglotte express/i }),
    );
    expect(screen.getByTestId("express-probe").textContent).toBe(
      "fibcpu:fast,poly:rust,poly:go,fibcpugpu:cpu",
    );
  });

  it("studio_select_four_approaches_picks_available_targets_with_fallbacks_and_purges_colab_when_off", () => {
    // 1. All 13 ready -> prefers fast, rust, cuda-ntt, fibcpugpu:cuda
    const { unmount } = render(
      <CockpitProvider initialEnv={makeEnvSnapshot()}>
        <StudioView
          initialRequest={{
            mode: "single",
            n: "1000",
            targets: ["fibcpu:fast", "fibcpugpu:colab:cuda", "fibcpugpu:hybrid"],
            format: "bin",
          }}
        />
      </CockpitProvider>,
    );

    // Colab & hybrid targets purged immediately when colabEnabled === false
    expect(screen.getByText("Sélection des cibles (1)")).toBeInTheDocument();

    const fourBtn = screen.getByRole("button", {
      name: "Sélectionner 4 approches",
    });
    expect(fourBtn).toHaveAttribute("type", "button");
    fireEvent.click(fourBtn);

    expect(screen.getByText("Sélection des cibles (4)")).toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "fibcpu:fast" })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "poly:rust" })).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "fibgpu:cuda-ntt" }),
    ).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "fibcpugpu:cuda" }),
    ).toBeChecked();
    unmount();

    // 2. Fallbacks when rust, cuda-ntt and fibcpugpu:cuda are unavailable
    render(
      <CockpitProvider
        initialEnv={makeEnvSnapshot(
          [],
          ["poly:rust", "fibgpu:cuda-ntt", "fibcpugpu:cuda"],
        )}
      >
        <StudioView />
      </CockpitProvider>,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Sélectionner 4 approches" }),
    );
    expect(screen.getByText("Sélection des cibles (4)")).toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "fibcpu:fast" })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "poly:go" })).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "fibgpu:cpu-flint" }),
    ).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: "fibcpugpu:cpu" }),
    ).toBeChecked();
  });

  it("studio_preflight_blocks_cufft_in_list_and_requires_override_for_poly_py_1b", () => {
    render(
      <CockpitProvider initialEnv={makeEnvSnapshot()}>
        <StudioView
          initialRequest={{
            mode: "single",
            n: "1000000000",
            targets: ["poly:py"],
            format: "bin",
          }}
        />
      </CockpitProvider>,
    );

    // K08: poly:py at N=1B requires override_warnings before submit button is enabled
    const submitBtn = screen.getByRole("button", { name: /Lancer/i });
    expect(submitBtn).toBeDisabled();
    expect(screen.getByText(/POLY_PY_SLOW_KARATSUBA/i)).toBeInTheDocument();

    const overrideCheckbox = screen.getByRole("checkbox", {
      name: /Confirmer l'exécution malgré l'avertissement/i,
    });
    fireEvent.click(overrideCheckbox);
    expect(submitBtn).not.toBeDisabled();

    // K02: switch to list mode -> fibgpu:cuda-cufft is disabled
    const listRadio = screen.getByRole("radio", { name: /Liste \/ Plage/i });
    fireEvent.click(listRadio);

    const cufftCheckbox = screen.getByRole("checkbox", {
      name: "fibgpu:cuda-cufft",
    });
    expect(cufftCheckbox).toBeDisabled();

    // T15 rules_d2: .zst enabled in list mode for fibcpugpu without fibgpu
    fireEvent.click(screen.getByRole("checkbox", { name: "poly:py" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "fibcpugpu:cpu" }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Exporter \.fibc/i }));
    const zstdCheckbox = screen.getByRole("checkbox", {
      name: /Compresser \.zst/i,
    });
    expect(zstdCheckbox).not.toBeDisabled();

    fireEvent.click(screen.getByRole("checkbox", { name: "fibgpu:cpu-flint" }));
    expect(zstdCheckbox).toBeDisabled();
  });

  it("studio_validates_on_blur_invalidates_preflight_disables_gpu_flags_refreshes_jobs_and_wires_actions", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/preflight") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                ok: true,
                warnings: [],
                est_fibc_bytes: "1024",
                est_max_ram_bytes: "67108864",
                est_vram_bytes: "134217728",
                required_locks: ["cpuSlots"],
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/runs") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "run_studio_1",
                stream_url: "/api/v1/jobs/run_studio_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/jobs") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                jobs: [
                  {
                    id: "run_studio_1",
                    kind: "run",
                    state: "running",
                    created_at: "2026-12-11T12:00:00Z",
                    request: { mode: "single", n: "1000" },
                    results: [],
                    total_cu_delta: 0,
                  },
                ],
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/builds") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "build_missing_1",
                stream_url: "/api/v1/jobs/build_missing_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    function RouteProbe() {
      const { activeView, expertTab, colabEnabled } = useCockpitState();
      return (
        <div data-testid="studio-route-probe">
          {activeView}|{expertTab}|{String(colabEnabled)}
        </div>
      );
    }

    render(
      <CockpitProvider initialView="studio" initialEnv={makeEnvSnapshot()}>
        <RouteProbe />
        <StudioView
          initialRequest={{
            mode: "single",
            n: "1000",
            targets: ["fibcpu:fast", "poly:rust"],
            format: "bin",
          }}
        />
      </CockpitProvider>,
    );

    // Without fibgpu:* target selected, --allow-slow-fp64 & --no-fibcpu are disabled
    const slowFp64Cb = screen.getByRole("checkbox", {
      name: /--allow-slow-fp64/i,
    });
    const noFibCpuCb = screen.getByRole("checkbox", { name: /--no-fibcpu/i });
    expect(slowFp64Cb).toBeDisabled();
    expect(noFibCpuCb).toBeDisabled();

    // Selecting a fibgpu target enables them
    fireEvent.click(screen.getByRole("checkbox", { name: "fibgpu:cuda-ntt" }));
    expect(slowFp64Cb).not.toBeDisabled();
    expect(noFibCpuCb).not.toBeDisabled();

    // Validation on blur (never role="alert" on keystroke)
    const nInput = screen.getByLabelText(/Indice N/i);
    fireEvent.change(nInput, { target: { value: "abc" } });
    expect(screen.queryByRole("alert")).toBeNull();
    expect(nInput).not.toHaveAttribute("aria-invalid", "true");

    fireEvent.blur(nInput);
    expect(nInput).toHaveAttribute("aria-invalid", "true");
    const errId = nInput.getAttribute("aria-describedby");
    expect(errId).toBeTruthy();
    expect(document.getElementById(errId!)).toHaveTextContent(/Entier non signé/i);

    // Restore valid N -> error cleared immediately on input
    fireEvent.change(nInput, { target: { value: "10000" } });
    expect(nInput).not.toHaveAttribute("aria-invalid", "true");

    // Preflight evaluation -> displays RAM/VRAM, then invalidated when N changes
    fireEvent.click(screen.getByRole("button", { name: "Évaluer pré-vol" }));
    await waitFor(() => {
      expect(screen.getByText("64.0 Mio")).toBeInTheDocument();
      expect(screen.getByText("128.0 Mio")).toBeInTheDocument();
    });

    fireEvent.change(nInput, { target: { value: "20000" } });
    expect(screen.queryByText("64.0 Mio")).toBeNull();

    // Submit calls POST /api/v1/runs AND refreshes GET /api/v1/jobs
    fireEvent.click(screen.getByRole("button", { name: /Lancer \(/i }));
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/runs",
        expect.objectContaining({ method: "POST" }),
      );
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/jobs",
        expect.anything(),
      );
    });

    // Test use_colab_gpu and build_missing_target error actions via rejected preflight
    fetchMock.mockImplementationOnce(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            error: {
              code: "ERR_BINARY_MISSING",
              message: "Binaire cible manquant",
              suggested_actions: ["build_missing_target", "use_colab_gpu"],
            },
          }),
          { status: 422 },
        ),
      ),
    );
    fireEvent.click(screen.getByRole("button", { name: "Évaluer pré-vol" }));
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Compiler la cible manquante" }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "Ouvrir FibGPU Colab (0 CU)" }),
      ).toBeInTheDocument();
    });

    // Clicking build_missing_target invokes POST /api/v1/builds
    fireEvent.click(
      screen.getByRole("button", { name: "Compiler la cible manquante" }),
    );
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/builds",
        expect.objectContaining({ method: "POST" }),
      );
    });

    // Re-trigger error and click use_colab_gpu -> navigates to experts/fibgpu-colab at 0 CU
    fetchMock.mockImplementationOnce(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            error: {
              code: "ERR_PREFLIGHT_VRAM",
              message: "VRAM locale insuffisante",
              suggested_actions: ["use_colab_gpu"],
            },
          }),
          { status: 422 },
        ),
      ),
    );
    fireEvent.click(screen.getByRole("button", { name: "Évaluer pré-vol" }));
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Ouvrir FibGPU Colab (0 CU)" }),
      ).toBeInTheDocument();
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Ouvrir FibGPU Colab (0 CU)" }),
    );
    expect(screen.getByTestId("studio-route-probe").textContent).toBe(
      "experts|fibgpu-colab|false",
    );
    expect(
      fetchMock.mock.calls.some((c) => String(c[0]).includes("/api/v1/colab")),
    ).toBe(false);
  });

  it("studio_results_renders_parity_badges_sci_slider_and_truncated_decimal_preview", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/fibc/sci") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                sci: "7.9523180123456789012e+208987639",
                precision: 20,
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/downloads/ticket") {
          return Promise.resolve(
            new Response(
              JSON.stringify({ ticket: "tkt_export_1", expires_in_sec: 30 }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    const clickedHrefs: string[] = [];
    const origCreateElement = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((tag: string) => {
      const el = origCreateElement(tag);
      if (tag.toLowerCase() === "a") {
        vi.spyOn(el as HTMLAnchorElement, "click").mockImplementation(() => {
          clickedHrefs.push(
            (el as HTMLAnchorElement).getAttribute("href") ?? "",
          );
        });
      }
      return el;
    }) as typeof document.createElement);

    const longDecimal = "9".repeat(700);
    const job: JobRecord = {
      id: "job_duel_1",
      kind: "run",
      state: "succeeded",
      created_at: "2026-12-09T00:00:00Z",
      request: { mode: "single", n: "1000" },
      total_cu_delta: 0,
      parity: {
        evaluated: true,
        mode: "sha256",
        unanimous: true,
        value: "c084099bdc04abcdef",
      },
      results: [
        {
          target_id: "fibcpu:fast",
          status: "succeeded",
          exit_code: 0,
          command_preview: "fibcalc -n 1000 -algo fast",
          binary_stale: true,
          compute_ms: 12.5,
          verify_ms: 1.2,
          wall_ms: 25.0,
          bitlen: "694",
          top_limbs: ["0x1234", "0x5678"],
          sha256: "c084099bdc04abcdef",
          sci: "4.346656e+208",
          decimal_preview: longDecimal,
          cu_delta: 0,
          export_file_id: "fib_1000.fibc",
        },
        {
          target_id: "poly:rust",
          status: "succeeded",
          exit_code: 0,
          command_preview: "fib --list 0..1000",
          compute_ms: 18.0,
          compute_ms_includes_io: true,
          verify_ms: 1.0,
          wall_ms: 30.0,
          cu_delta: 0,
        },
        {
          target_id: "poly:go",
          status: "succeeded",
          exit_code: 0,
          command_preview: "fib 1000",
          compute_ms: null,
          verify_ms: 1.0,
          wall_ms: 35.0,
          cu_delta: 0,
        },
      ],
    };

    const { rerender } = render(<StudioResultsPanel job={job} />);

    // Unanimous parity banner & honesty badges
    expect(screen.getByText("PARITÉ UNANIME")).toBeInTheDocument();
    expect(screen.getByText("Binaire périmé")).toBeInTheDocument();
    expect(screen.getByText("compute_ms inclut I/O")).toBeInTheDocument();
    expect(screen.getByText("compute_ms N/A")).toBeInTheDocument();

    // Decimal preview truncated at 500 digits with "Déplier tout" button
    const previewEl = screen.getByTestId("decimal-preview-text");
    expect(previewEl.textContent).toBe(`${"9".repeat(500)}…`);
    fireEvent.click(screen.getByRole("button", { name: "Déplier tout" }));
    expect(previewEl.textContent).toBe(longDecimal);

    // sci slider P=7 -> 20 calls POST /api/v1/fibc/sci
    const slider = screen.getByLabelText("Précision sci");
    fireEvent.change(slider, { target: { value: "20" } });
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/fibc/sci",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            bitlen: "694",
            top_limbs: ["0x1234", "0x5678"],
            precision: 20,
          }),
        }),
      );
      expect(
        screen.getAllByText("7.9523180123456789012e+208987639").length,
      ).toBeGreaterThanOrEqual(1);
    });

    // Verdict banner & StudioSpeedupChart are rendered
    const verdict = screen.getByTestId("studio-verdict-banner");
    expect(verdict).toHaveTextContent("fibcpu:fast");
    expect(verdict).toHaveTextContent("×1.44 max");
    expect(verdict).toHaveTextContent("Unanime");
    const chart = screen.getByTestId("studio-speedup-chart");
    expect(chart.querySelectorAll('[data-bar-kind="compute"]').length).toBe(2);
    expect(chart.querySelectorAll('[data-bar-kind="wall"]').length).toBe(3);

    // Download export uses downloadWithTicket
    fireEvent.click(screen.getByRole("button", { name: "Télécharger .fibc" }));
    await waitFor(() => {
      expect(clickedHrefs).toEqual([
        "/api/v1/fibc/exports/fib_1000.fibc?ticket=tkt_export_1",
      ]);
    });

    // Changing job.id resets liveSci and decimalExpanded cleanly
    const job2: JobRecord = {
      ...job,
      id: "job_duel_2",
      results: [
        {
          ...job.results[0]!,
          sci: "1.220016e+19",
          decimal_preview: "7".repeat(650),
        },
      ],
    };
    rerender(<StudioResultsPanel job={job2} />);

    expect(screen.getAllByText("1.220016e+19").length).toBeGreaterThanOrEqual(1);
    expect(
      screen.queryByText("7.9523180123456789012e+208987639"),
    ).toBeNull();
    expect(screen.getByTestId("decimal-preview-text").textContent).toBe(
      `${"7".repeat(500)}…`,
    );
  });

  it("app_hydrates_config_opens_keyboard_help_and_arbitrates_escape_overlay_stack", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/config") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              theme: "high-contrast",
              default_timeout_sec: 300,
              cpu_pool: 4,
              disk_quota_bytes: "5368709120",
              colab_enabled: false,
              warn_cu: 25,
              soft_block_cu: 30,
            }),
            { status: 200 },
          ),
        );
      }
      if (url === "/api/v1/docs/architecture") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              available: true,
              base_url: "/architecture-docs/",
              portal_url: "/architecture-docs/index.html",
              manifest: {
                schemaVersion: 1,
                title: "Atlas d'architecture — Fibonacci",
                revision: "abc12345",
                generatedAt: "2026-12-11",
                portalEntry: "index.html",
                summary: {
                  diagramsCount: 1,
                  diagnosticsCount: 0,
                  verifiedCitations: 10,
                  analyzedFiles: 20,
                  errors: 0,
                  cycles: 0,
                },
                diagrams: [
                  {
                    id: "architecture",
                    type: "architecture",
                    title: "Vue globale",
                    description: "Desc",
                    file: "artifacts/fibonacci-architecture.html",
                    citations: 10,
                  },
                ],
                diagnostics: [],
              },
            }),
            { status: 200 },
          ),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    render(<App enableTelemetry={false} initialView="architecture" />);

    // Hydrates high-contrast theme from GET /api/v1/config
    await waitFor(() => {
      expect(document.documentElement.getAttribute("data-theme")).toBe(
        "high-contrast",
      );
      expect(screen.getByTestId("architecture-view")).toBeInTheDocument();
    });

    // Stack 3 overlays: ArchitectureView fullscreen -> JobsDrawer -> KeyboardHelpModal
    const fsBtn = await screen.findByRole("button", { name: "Plein écran" });
    fireEvent.click(fsBtn);
    expect(screen.getByTestId("architecture-view")).toHaveClass(
      "arch-view--fullscreen",
    );

    fireEvent.click(screen.getByRole("button", { name: /Jobs \(/i }));
    expect(document.getElementById("jobs-drawer")).toHaveAttribute("open");

    fireEvent.keyDown(document, { key: "?" });
    expect(
      screen.getByRole("heading", { name: "Raccourcis clavier" }),
    ).toBeInTheDocument();

    // 1st Escape: closes KeyboardHelpModal only; JobsDrawer & fullscreen stay open
    fireEvent.keyDown(document, { key: "Escape" });
    expect(
      screen.queryByRole("heading", { name: "Raccourcis clavier" }),
    ).toBeNull();
    expect(document.getElementById("jobs-drawer")).toHaveAttribute("open");
    expect(screen.getByTestId("architecture-view")).toHaveClass(
      "arch-view--fullscreen",
    );

    // 2nd Escape: closes JobsDrawer only; fullscreen stays open
    fireEvent.keyDown(document, { key: "Escape" });
    expect(document.getElementById("jobs-drawer")).toBeNull();
    expect(screen.getByTestId("architecture-view")).toHaveClass(
      "arch-view--fullscreen",
    );

    // 3rd Escape: exits ArchitectureView fullscreen
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.getByTestId("architecture-view")).not.toHaveClass(
      "arch-view--fullscreen",
    );
  });

  it("studio_replays_complete_preset_fields_and_renders_live_progress_locks_and_queue", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/runs") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              job_id: "studio_prog_1",
              stream_url: "/api/v1/jobs/studio_prog_1/events",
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

    function PresetInjector() {
      const { launchStudioPreset } = useCockpitState();
      return (
        <button
          type="button"
          onClick={() =>
            launchStudioPreset({
              mode: "single",
              n: "100000000",
              targets: ["fibcpu:fast", "fibgpu:cuda-cufft"],
              format: "sci",
              precision: 18,
              timeout_sec: 900,
              export_bin: true,
              export_zstd: true,
              override_warnings: true,
              fibgpu: { allow_slow_fp64: true, no_fibcpu: true },
            })
          }
        >
          InjectFullPreset
        </button>
      );
    }

    render(
      <CockpitProvider initialView="studio" initialEnv={makeEnvSnapshot()}>
        <PresetInjector />
        <StudioView connectFn={mockConnect} />
      </CockpitProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: "InjectFullPreset" }));

    expect((screen.getByLabelText(/Indice N/i) as HTMLInputElement).value).toBe(
      "100000000",
    );
    expect(
      (screen.getByLabelText("Précision") as HTMLInputElement).value,
    ).toBe("18");
    expect(
      (screen.getByLabelText("Timeout (s)") as HTMLInputElement).value,
    ).toBe("900");
    expect(
      screen.getByRole("checkbox", { name: "Exporter .fibc" }),
    ).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: /Compresser \.zst/i }),
    ).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: /--allow-slow-fp64/i }),
    ).toBeChecked();
    expect(
      screen.getByRole("checkbox", { name: /--no-fibcpu/i }),
    ).toBeChecked();
    expect(screen.getByTestId("studio-advanced-options")).not.toHaveAttribute(
      "open",
    );

    fireEvent.click(screen.getByRole("button", { name: /Lancer \(/i }));

    await waitFor(() => {
      expect(
        handlersByUrl.get("/api/v1/jobs/studio_prog_1/events"),
      ).toBeDefined();
    });

    const handlers = handlersByUrl.get("/api/v1/jobs/studio_prog_1/events")!;
    act(() => {
      handlers.onEvent?.("job.state", {
        job_id: "studio_prog_1",
        state: "waiting_lock",
        locks_held: ["gpuLocalMu", "heavyRamMu"],
        queue_position: 2,
      });
      handlers.onEvent?.("target.phase", {
        job_id: "studio_prog_1",
        target_id: "fibgpu:cuda-cufft",
        phase: "compute",
      });
      handlers.onEvent?.("target.progress", {
        job_id: "studio_prog_1",
        target_id: "fibgpu:cuda-cufft",
        elapsed_ms: 420,
        bytes_streamed: "1048576",
        frames_validated: 3,
        progress_supported: true,
      });
    });

    expect(screen.getByText("File #2")).toBeInTheDocument();
    expect(
      screen.getByText(/Verrous : gpuLocalMu, heavyRamMu/i),
    ).toBeInTheDocument();
    expect(screen.getByText("1.0 Mio")).toBeInTheDocument();
    expect(screen.getByText("3 trame(s)")).toBeInTheDocument();
  });

  it("dashboard_routes_oracle_fibc_and_recent_runs_via_resolve_route_for_job", async () => {
    const recentJobs: JobRecord[] = [
      {
        id: "bench_job_abcdef",
        kind: "bench",
        state: "succeeded",
        created_at: "2026-12-12T09:00:00Z",
        request: {},
        results: [],
        total_cu_delta: 0,
      },
      {
        id: "ident_job_123456",
        kind: "identities",
        extra_kind: "identities",
        state: "succeeded",
        created_at: "2026-12-12T08:55:00Z",
        request: {},
        results: [],
        total_cu_delta: 0,
      },
    ];

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/env") {
        return Promise.resolve(
          new Response(JSON.stringify(makeEnvSnapshot()), { status: 200 }),
        );
      }
      if (url === "/api/v1/records") {
        return Promise.resolve(
          new Response(JSON.stringify({ records: [] }), { status: 200 }),
        );
      }
      if (url === "/api/v1/jobs") {
        return Promise.resolve(
          new Response(JSON.stringify({ jobs: recentJobs }), { status: 200 }),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    function RouteSpy() {
      const { activeView, conformanceTab, requestedFibcFile } = useCockpitState();
      return (
        <div data-testid="dash-route-spy">
          {activeView}|{conformanceTab}|{requestedFibcFile ?? ""}
        </div>
      );
    }

    render(
      <CockpitProvider initialEnv={makeEnvSnapshot()} initialJobs={recentJobs}>
        <RouteSpy />
        <DashboardView enableTelemetry={false} />
      </CockpitProvider>,
    );

    // 1. Inspecter oracle.fibc -> conformance/fibc + requestedFibcFile="oracle.fibc"
    fireEvent.click(
      screen.getByRole("button", { name: /Inspecter oracle\.fibc/i }),
    );
    expect(screen.getByTestId("dash-route-spy").textContent).toBe(
      "conformance|fibc|oracle.fibc",
    );

    // 2. Ouvrir bench job -> benchmarks (not hardcoded studio)
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /Ouvrir le job bench_job_/i }),
      ).toBeInTheDocument();
    });
    fireEvent.click(
      screen.getByRole("button", { name: /Ouvrir le job bench_job_/i }),
    );
    expect(screen.getByTestId("dash-route-spy").textContent).toMatch(
      /^benchmarks\|/,
    );

    // 3. Ouvrir identities job -> conformance/identities
    fireEvent.click(
      screen.getByRole("button", { name: /Ouvrir le job ident_job_/i }),
    );
    expect(screen.getByTestId("dash-route-spy").textContent).toMatch(
      /^conformance\|identities\|/,
    );
  });

  it("dashboard_short_scenario_auto_submits_while_1b_scenario_only_preconfigures_studio", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/env") {
          return Promise.resolve(
            new Response(JSON.stringify(makeEnvSnapshot()), { status: 200 }),
          );
        }
        if (url === "/api/v1/records") {
          return Promise.resolve(
            new Response(JSON.stringify({ records: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/jobs") {
          return Promise.resolve(
            new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/runs") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "auto_run_93",
                stream_url: "/api/v1/jobs/auto_run_93/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    function Switcher() {
      const { activeView, setActiveView } = useCockpitState();
      return (
        <div>
          <button type="button" onClick={() => setActiveView("dashboard")}>
            Retour Dashboard
          </button>
          {activeView === "dashboard" && (
            <DashboardView enableTelemetry={false} />
          )}
          {activeView === "studio" && <StudioView />}
        </div>
      );
    }

    render(
      <CockpitProvider initialEnv={makeEnvSnapshot()}>
        <Switcher />
      </CockpitProvider>,
    );

    // 1. Short scenario (N=93) auto-submits POST /api/v1/runs
    fireEvent.click(
      screen.getByRole("button", { name: /Parité & arrondi sci O\(1\)/i }),
    );
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/runs",
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining('"n":"93"'),
        }),
      );
    });

    const runsCallsAfterShort = fetchMock.mock.calls.filter(
      (c) => String(c[0]) === "/api/v1/runs",
    ).length;
    expect(runsCallsAfterShort).toBe(1);

    // 2. 1B scenario pre-configures Studio WITHOUT auto-submitting
    fireEvent.click(screen.getByRole("button", { name: "Retour Dashboard" }));
    fireEvent.click(
      screen.getByRole("button", { name: /Duel 1B CPU vs GPU/i }),
    );

    await waitFor(() => {
      expect((screen.getByLabelText(/Indice N/i) as HTMLInputElement).value).toBe(
        "1000000000",
      );
    });
    const runsCallsAfter1B = fetchMock.mock.calls.filter(
      (c) => String(c[0]) === "/api/v1/runs",
    ).length;
    expect(runsCallsAfter1B).toBe(1);
  });

  it("app_wires_ctrl_enter_to_submit_active_studio_form_and_p_shortcut_toggles_projector_mode", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/runs") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "ctrl_enter_run_1",
                stream_url: "/api/v1/jobs/ctrl_enter_run_1/events",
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
      <App
        enableTelemetry={false}
        initialView="studio"
        initialEnv={makeEnvSnapshot()}
        hydrateConfig={false}
      />,
    );

    const nInput = await screen.findByLabelText(/Indice N/i);
    nInput.focus();

    // Ctrl+Enter submits the active Studio form -> POST /api/v1/runs
    fireEvent.keyDown(nInput, { key: "Enter", ctrlKey: true });
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/runs",
        expect.objectContaining({ method: "POST" }),
      );
    });

    // Pressing 'p' on document.body toggles projector mode (data-present="1")
    expect(document.documentElement.getAttribute("data-present")).toBeNull();
    fireEvent.keyDown(document.body, { key: "p" });
    expect(document.documentElement.getAttribute("data-present")).toBe("1");
    fireEvent.keyDown(document.body, { key: "p" });
    expect(document.documentElement.getAttribute("data-present")).toBeNull();
  });

  it("guided_scenarios_catalog_enforces_0cu_and_adapts_targets_and_zstd_fallback", () => {
    const fullEnv = makeEnvSnapshot();
    const scenarios = buildGuidedScenarios(fullEnv);
    expect(scenarios.length).toBeGreaterThanOrEqual(10);

    for (const s of scenarios) {
      if (s.kind !== "studio" || !s.preset) continue;
      const targets = s.preset.targets ?? [];
      expect(targets.length).toBeGreaterThan(0);
      expect(targets.some((id) => isColabOrHybridTarget(id))).toBe(false);

      const req: RunRequest = {
        mode: s.preset.mode ?? "single",
        n: s.preset.n,
        list_spec: s.preset.list_spec,
        targets,
        format: s.preset.format ?? "bin",
        precision: s.preset.precision ?? 7,
        export_bin: Boolean(s.preset.export_bin),
        export_zstd: Boolean(s.preset.export_zstd),
      };
      const blocking = evaluateClientRunWarnings(req).filter(
        (w) => w.blockingWithoutOverride,
      );
      expect(blocking).toEqual([]);
    }

    const listScenario = scenarios.find((s) => s.id === "list-range-1000");
    expect(listScenario?.preset?.mode).toBe("list");
    expect(listScenario?.preset?.list_spec).toBe("0..1000");
    expect(listScenario?.preset?.targets).not.toContain("fibgpu:cuda-cufft");

    const zstdFull = scenarios.find((s) => s.id === "export-zstd-10m");
    expect(zstdFull?.preset?.export_bin).toBe(true);
    expect(zstdFull?.preset?.export_zstd).toBe(true);

    // Without FibGPU / FibCPUGPU available, export-zstd-10m falls back cleanly to export_zstd=false
    const cpuOnlyEnv = makeEnvSnapshot(
      [],
      [
        "fibgpu:cpu-flint",
        "fibgpu:cuda-ntt",
        "fibgpu:cuda-cufft",
        "fibcpugpu:cpu",
        "fibcpugpu:cuda",
      ],
    );
    const zstdFallback = buildGuidedScenarios(cpuOnlyEnv).find(
      (s) => s.id === "export-zstd-10m",
    );
    expect(zstdFallback?.preset?.export_bin).toBe(true);
    expect(zstdFallback?.preset?.export_zstd).toBe(false);
    expect(zstdFallback?.preset?.targets).toEqual(["fibcpu:fast", "poly:rust"]);

    // With fibcpu:gmp discovered, fibcpu-algos-10m includes it
    const gmpEnv: EnvSnapshot = {
      ...fullEnv,
      targets: [
        ...fullEnv.targets,
        {
          info: {
            id: "fibcpu:gmp",
            approach: "FibCPU",
            available: true,
            max_single_n: "10000000000",
            supports_list: true,
            supports_sci: true,
            supports_raw_fibc_stdout: true,
          },
          state: "ready",
        },
      ],
    };
    const fibCpuAlgos = buildGuidedScenarios(gmpEnv).find(
      (s) => s.id === "fibcpu-algos-10m",
    );
    expect(fibCpuAlgos?.preset?.targets).toContain("fibcpu:gmp");
  });

  it("dashboard_guided_scenarios_filter_and_list_auto_submit_and_10b_preconfig", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/env") {
          return Promise.resolve(
            new Response(JSON.stringify(makeEnvSnapshot()), { status: 200 }),
          );
        }
        if (url === "/api/v1/records") {
          return Promise.resolve(
            new Response(JSON.stringify({ records: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/jobs") {
          return Promise.resolve(
            new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/runs") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "auto_list_1000",
                stream_url: "/api/v1/jobs/auto_list_1000/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    function Switcher() {
      const { activeView, setActiveView } = useCockpitState();
      return (
        <div>
          <button type="button" onClick={() => setActiveView("dashboard")}>
            Retour Dashboard
          </button>
          {activeView === "dashboard" && (
            <DashboardView enableTelemetry={false} />
          )}
          {activeView === "studio" && <StudioView />}
        </div>
      );
    }

    render(
      <CockpitProvider initialEnv={makeEnvSnapshot()}>
        <Switcher />
      </CockpitProvider>,
    );

    // 1. Filter pills filter displayed scenarios and reset cleanly to "Tous"
    fireEvent.click(screen.getByRole("button", { name: /^Pré-configurés \(/i }));
    expect(
      screen.getByRole("button", { name: /Paliers extrêmes 10B/i }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Parité & arrondi sci O\(1\)/i }),
    ).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: /^Tous \(/i }));
    expect(
      screen.getByRole("button", { name: /Plage multi-trames 0\.\.1000/i }),
    ).toBeInTheDocument();

    // 2. Short list scenario (0..1000) auto-submits POST /api/v1/runs with mode=list
    fireEvent.click(
      screen.getByRole("button", { name: /Plage multi-trames 0\.\.1000/i }),
    );
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/runs",
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining('"mode":"list"'),
        }),
      );
    });
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/runs",
      expect.objectContaining({
        method: "POST",
        body: expect.stringContaining('"list_spec":"0..1000"'),
      }),
    );

    // 3. 10B pure compute scenario pre-configures Studio WITHOUT auto-submitting
    fireEvent.click(screen.getByRole("button", { name: "Retour Dashboard" }));
    fireEvent.click(
      screen.getByRole("button", { name: /Paliers extrêmes 10B/i }),
    );
    await waitFor(() => {
      expect((screen.getByLabelText(/Indice N/i) as HTMLInputElement).value).toBe(
        "10000000000",
      );
    });
    const runsCalls = fetchMock.mock.calls.filter(
      (c) => String(c[0]) === "/api/v1/runs",
    ).length;
    expect(runsCalls).toBe(1);
  });
});

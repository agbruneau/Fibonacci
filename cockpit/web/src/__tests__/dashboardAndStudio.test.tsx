import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CockpitProvider } from "../hooks/useCockpitState";
import type { EnvSnapshot, JobRecord, TargetID, TargetStatus } from "../types/api";
import { DashboardView } from "../views/DashboardView";
import { StudioResultsPanel } from "../views/StudioResultsPanel";
import { StudioView } from "../views/StudioView";

const ELEVEN_LOCAL_TARGETS: TargetID[] = [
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
];

function makeEnvSnapshot(staleIds: TargetID[] = []): EnvSnapshot {
  const targets: TargetStatus[] = ELEVEN_LOCAL_TARGETS.map((id) => ({
    info: {
      id,
      approach: id.startsWith("fibcpu:")
        ? "FibCPU"
        : id.startsWith("poly:")
          ? "FibPolyglotte"
          : "FibGPU",
      available: true,
      max_single_n: id === "poly:py" ? "10000000" : "10000000000",
      supports_list: id !== "fibgpu:cuda-cufft",
      supports_sci: true,
      supports_raw_fibc_stdout: !id.startsWith("fibgpu:"),
    },
    state: staleIds.includes(id) ? "stale" : "ready",
  }));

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

describe("Task 16: DashboardView, StudioView & StudioResultsPanel", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("dashboard_shows_probing_skeleton_then_11_targets_stale_rebuild_and_zero_colab", async () => {
    let resolveEnv!: (res: Response) => void;
    const envPromise = new Promise<Response>((resolve) => {
      resolveEnv = resolve;
    });

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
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
      expect(screen.getByText("TARGET_STALE")).toBeInTheDocument();
    });

    // All 11 local targets rendered
    for (const id of ELEVEN_LOCAL_TARGETS) {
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
      name: /override_warnings/i,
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
          clickedHrefs.push((el as HTMLAnchorElement).getAttribute("href") ?? "");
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

    render(<StudioResultsPanel job={job} />);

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
        screen.getByText("7.9523180123456789012e+208987639"),
      ).toBeInTheDocument();
    });

    // Download export uses downloadWithTicket
    fireEvent.click(screen.getByRole("button", { name: "Télécharger .fibc" }));
    await waitFor(() => {
      expect(clickedHrefs).toEqual([
        "/api/v1/fibc/exports/fib_1000.fibc?ticket=tkt_export_1",
      ]);
    });
  });
});

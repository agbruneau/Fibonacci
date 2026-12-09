import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CockpitProvider } from "../hooks/useCockpitState";
import type {
  CalibrationProfile,
  EnvSnapshot,
  TargetExecutionResult,
} from "../types/api";
import { FibCpuExpertView } from "../views/FibCpuExpertView";

function makeEnvWithGmp(includeGmp: boolean): EnvSnapshot {
  return {
    probing: false,
    host_os: includeGmp ? "linux" : "windows",
    host_arch: "amd64",
    wsl_ready: true,
    wsl_mem_avail_bytes: "17179869184",
    gpu: null,
    toolchains: [],
    targets: [
      {
        info: {
          id: "fibcpu:fast",
          approach: "FibCPU",
          available: true,
          max_single_n: "10000000000",
          supports_list: true,
          supports_sci: true,
          supports_raw_fibc_stdout: true,
        },
        state: "ready",
      },
      ...(includeGmp
        ? [
            {
              info: {
                id: "fibcpu:gmp" as const,
                approach: "FibCPU",
                available: true,
                max_single_n: "10000000000",
                supports_list: true,
                supports_sci: true,
                supports_raw_fibc_stdout: true,
              },
              state: "ready" as const,
            },
          ]
        : []),
    ],
    oracle_fibc_ok: true,
    zstd_available: true,
    fibcpu_gmp_available: includeGmp,
    colab_enabled: false,
  };
}

describe("Task 23: FibCpuExpertView (tuning K05/K06, calibration K07, O(1) & pprof)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("tuning_form_prevents_strassen_minus_1_and_formats_memory_limit", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ error: { code: "ERR_NOT_FOUND", message: "missing" } }), {
        status: 404,
      }),
    );

    const { rerender } = render(
      <CockpitProvider initialEnv={makeEnvWithGmp(false)}>
        <FibCpuExpertView />
      </CockpitProvider>,
    );

    // fibcpu:gmp absent when not in env.targets
    const algoSelect = screen.getByLabelText("Algorithme FibCPU");
    expect(algoSelect.textContent).not.toContain("fibcpu:gmp");

    // K05: StrassenThreshold rejects -1
    const strassenMode = screen.getByLabelText("Mode StrassenThreshold");
    fireEvent.change(strassenMode, { target: { value: "custom" } });
    const strassenVal = screen.getByLabelText("Valeur StrassenThreshold");
    fireEvent.change(strassenVal, { target: { value: "-1" } });
    expect(screen.getByText(/StrassenThreshold rejette les valeurs négatives/i)).toBeInTheDocument();
    fireEvent.change(strassenVal, { target: { value: "512" } });

    // K06: --memory-limit rejects 1.5 and normalizes 8 + G -> 8G
    const memVal = screen.getByLabelText("Valeur memory-limit");
    fireEvent.change(memVal, { target: { value: "1.5" } });
    expect(screen.getByText(/memory-limit exige un entier non signé/i)).toBeInTheDocument();

    fireEvent.change(memVal, { target: { value: "8" } });
    expect(screen.getByText("Normalisé : 8G")).toBeInTheDocument();

    // fibcpu:gmp exposed when present in env.targets
    rerender(
      <CockpitProvider key="with-gmp" initialEnv={makeEnvWithGmp(true)}>
        <FibCpuExpertView />
      </CockpitProvider>,
    );
    expect(screen.getByLabelText("Algorithme FibCPU").textContent).toContain(
      "fibcpu:gmp",
    );
  });

  it("calibration_card_displays_confidence_freshness_and_safe_auto_calibrate", async () => {
    const profile: CalibrationProfile = {
      profile_version: 5,
      cpu_model: "Intel Core Ultra 9 275HX",
      num_cpu: 24,
      cpu_heuristic_key: "amd64-avx2",
      valid: true,
      fresh: true,
      age_sec: 7200,
      confidence: 0.87,
      parallel_threshold: 4096,
      fft_threshold: 500000,
      strassen_threshold: 256,
    };

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/fibcpu/calibration") {
          return Promise.resolve(
            new Response(JSON.stringify(profile), { status: 200 }),
          );
        }
        if (url === "/api/v1/fibcpu/calibrate") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "cal_1",
                stream_url: "/api/v1/jobs/cal_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider>
        <FibCpuExpertView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("v5")).toBeInTheDocument();
      expect(screen.getByText("amd64-avx2")).toBeInTheDocument();
      expect(screen.getByText(/Frais \(2\.0h \/ 168h\)/)).toBeInTheDocument();
    });

    const bar = screen.getByRole("progressbar", {
      name: "Score de confiance calibration",
    });
    expect(bar).toHaveAttribute("aria-valuenow", "0.87");

    fireEvent.click(
      screen.getByRole("button", { name: "Auto-calibrer (profil isolé)" }),
    );
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/fibcpu/calibrate",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            mode: "auto",
            calibration_profile: "isolated",
          }),
        }),
      );
    });
  });

  it("o1_indicators_and_pprof_download_via_ticket", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/downloads/ticket") {
        return Promise.resolve(
          new Response(
            JSON.stringify({ ticket: "tkt_pprof_1", expires_in_sec: 30 }),
            { status: 200 },
          ),
        );
      }
      return Promise.resolve(new Response("{}", { status: 404 }));
    });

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

    const sampleResult: TargetExecutionResult = {
      target_id: "fibcpu:fast",
      status: "succeeded",
      exit_code: 0,
      command_preview: "fibcalc -n 10000000 -algo fast",
      compute_ms: 13.31,
      verify_ms: 1.0,
      wall_ms: 27.7,
      bitlen: "6942418",
      cu_delta: 0,
      profile_files: {
        cpu: "cpu_job1.pprof",
        mem: "mem_job1.pprof",
      },
    };

    render(
      <CockpitProvider>
        <FibCpuExpertView initialN="10000000" initialResult={sampleResult} />
      </CockpitProvider>,
    );

    expect(screen.getByText(/GoldenRatioDeviation/i)).toBeInTheDocument();
    expect(screen.getByText(/DoublingSteps/i)).toBeInTheDocument();
    expect(screen.getByText(/Bits\/s/i)).toBeInTheDocument();
    expect(screen.getByText(/go tool pprof/i)).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: "Télécharger cpuprofile" }),
    );
    await waitFor(() => {
      expect(clickedHrefs).toEqual([
        "/api/v1/fibcpu/profiles/cpu_job1.pprof?ticket=tkt_pprof_1",
      ]);
    });
  });
});

import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { BoxBarChart } from "../components/charts/BoxBarChart";
import { LogLogChart, type LogLogSeries } from "../components/charts/LogLogChart";
import { CockpitProvider } from "../hooks/useCockpitState";
import type { BenchmarkCampaignResult } from "../types/api";
import { BenchmarksView } from "../views/BenchmarksView";
import { ConformanceView } from "../views/ConformanceView";

describe("Task 26 & Task 32: Benchmarks SVG (incl. Local vs Colab) & ConformanceView", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("log_log_chart_toggles_compute_vs_wall_and_marks_io_or_null_points", () => {
    const series: LogLogSeries[] = [
      {
        target_id: "fibcpu:fast",
        points: [
          { n: "100000000", compute_ms: 72.4, wall_ms: 135.5 },
          { n: "1000000000", compute_ms: 789.8, wall_ms: 1276.6 },
        ],
      },
      {
        target_id: "poly:rust",
        points: [
          {
            n: "100000000",
            compute_ms: 210.0,
            wall_ms: 293.0,
            compute_ms_includes_io: true,
          },
          { n: "1000000000", compute_ms: null, wall_ms: 1939.3 },
        ],
      },
    ];

    function Harness() {
      const [metric, setMetric] = useState<"compute_ms" | "wall_ms">(
        "compute_ms",
      );
      return (
        <LogLogChart
          series={series}
          metric={metric}
          onMetricChange={setMetric}
        />
      );
    }

    const { container } = render(<Harness />);
    expect(screen.getByTestId("crossover-1b-marker")).toBeInTheDocument();
    expect(screen.getByText("compute_ms inclut I/O")).toBeInTheDocument();
    expect(screen.getByText("compute_ms N/A")).toBeInTheDocument();
    expect(container.querySelector('[data-io-marker="true"]')).not.toBeNull();

    // Toggle compute_ms -> wall_ms
    fireEvent.click(screen.getByRole("button", { name: "wall_ms" }));
    expect(
      screen.getByRole("img", {
        name: "Graphique log-log comparatif (wall_ms)",
      }),
    ).toBeInTheDocument();
  });

  it("box_bar_chart_computes_ab_delta_percentage_between_two_campaigns", () => {
    render(
      <BoxBarChart
        entries={[
          {
            target_id: "fibgpu:cuda-ntt",
            stats: { min: 230, median: 236, p95: 242, max: 250 },
            peak_ram_bytes: "147954073",
            peak_vram_mib: 5755,
            cu_delta: 0,
          },
        ]}
        comparison={[
          {
            target_id: "fibgpu:cuda-ntt",
            baseline_median_ms: 400,
            candidate_median_ms: 200,
          },
        ]}
      />,
    );

    expect(screen.getByText("5755 Mio")).toBeInTheDocument();
    expect(screen.getByText("-50.0 %")).toBeInTheDocument();
    expect(screen.getByText("2.00x")).toBeInTheDocument();
  });

  it("conformance_suites_smoke_preset_streams_suite_test_and_downloads_reports", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/suites/run") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "suite_smoke_1",
                stream_url: "/api/v1/jobs/suite_smoke_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/downloads/ticket") {
          return Promise.resolve(
            new Response(
              JSON.stringify({ ticket: "tkt_suite_1", expires_in_sec: 30 }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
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

    render(
      <CockpitProvider>
        <ConformanceView
          initialTab="suites"
          initialSuiteJobId="suite_smoke_1"
          initialSuiteEvents={[
            {
              job_id: "suite_smoke_1",
              package: "tests/conformance",
              test: "TestParityStandard",
              action: "pass",
              elapsed_sec: 0.42,
            },
            {
              job_id: "suite_smoke_1",
              package: "tests/highvalue",
              test: "TestCuFFT10B",
              action: "skip",
              elapsed_sec: 0.0,
            },
          ]}
        />
      </CockpitProvider>,
    );

    expect(screen.getByText("TestParityStandard")).toBeInTheDocument();
    expect(screen.getByText("TestCuFFT10B")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Smoke rapide" }));
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/suites/run",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ tier: "standard", short: true }),
        }),
      );
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Télécharger rapport (.md)" }),
    );
    await waitFor(() => {
      expect(clickedHrefs).toEqual([
        "/api/v1/jobs/suite_smoke_1/report?format=md&ticket=tkt_suite_1",
      ]);
    });
  });

  it("identities_and_sci_lab_enforce_fibgpu_cap_and_rounding_presets", () => {
    render(
      <CockpitProvider>
        <ConformanceView initialTab="identities" />
      </CockpitProvider>,
    );

    // Q17: N=500M with fibgpu target requires opt-in checkbox
    const nInput = screen.getByLabelText("Indice N identités");
    fireEvent.change(nInput, { target: { value: "500000000" } });
    const submitBtn = screen.getByRole("button", {
      name: "Vérifier les identités",
    });
    expect(submitBtn).toBeDisabled();

    fireEvent.click(
      screen.getByRole("checkbox", {
        name: /Autoriser l'export temporaire FibGPU jusqu'à 1B/i,
      }),
    );
    expect(submitBtn).not.toBeDisabled();

    // Switch to sci lab tab and test rounding presets
    fireEvent.click(screen.getByRole("tab", { name: "Labo sci O(1)" }));
    fireEvent.click(
      screen.getByRole("button", { name: /Report 9\.999/i }),
    );
    expect(
      (screen.getByLabelText("Indice N labo sci") as HTMLInputElement).value,
    ).toBe("1000");
    expect(
      (screen.getByLabelText("Précision P labo sci") as HTMLInputElement).value,
    ).toBe("3");
  });

  it("identities_defaults_to_4_approaches_and_requires_optin_above_100m_for_fibcpugpu_only", () => {
    render(
      <CockpitProvider>
        <ConformanceView initialTab="identities" />
      </CockpitProvider>,
    );

    const fibcpuBox = screen.getByRole("checkbox", { name: /fibcpu:fast/i });
    const polyBox = screen.getByRole("checkbox", { name: /poly:rust/i });
    const fibgpuBox = screen.getByRole("checkbox", { name: /fibgpu:cpu-flint/i });
    const fibcpugpuBox = screen.getByRole("checkbox", { name: /fibcpugpu:cpu/i });

    expect(fibcpuBox).toBeChecked();
    expect(polyBox).toBeChecked();
    expect(fibgpuBox).toBeChecked();
    expect(fibcpugpuBox).toBeChecked();

    // Keep only fibcpugpu:cpu selected and test N > 100M opt-in + hard cap > 1B
    fireEvent.click(fibcpuBox);
    fireEvent.click(polyBox);
    fireEvent.click(fibgpuBox);
    expect(fibcpugpuBox).toBeChecked();

    const nInput = screen.getByLabelText("Indice N identités");
    const submitBtn = screen.getByRole("button", {
      name: "Vérifier les identités",
    });

    fireEvent.change(nInput, { target: { value: "500000000" } });
    expect(submitBtn).toBeDisabled();
    const optInBox = screen.getByRole("checkbox", {
      name: /Autoriser l'export temporaire FibGPU jusqu'à 1B/i,
    });
    expect(optInBox).toBeInTheDocument();
    fireEvent.click(optInBox);
    expect(submitBtn).not.toBeDisabled();

    // N > 1B exceeds hard cap for FibCPUGPU temp export
    fireEvent.change(nInput, { target: { value: "2000000000" } });
    expect(submitBtn).toBeDisabled();
    expect(screen.getByRole("alert")).toHaveTextContent(/Plafond absolu 1B dépassé/i);
  });

  it("benchmarks_compares_local_rtx_vs_colab_accelerators_with_cu_delta", () => {
    const campaign: BenchmarkCampaignResult = {
      job_id: "camp_local_vs_colab",
      git_commit: "deadbeef1234",
      git_dirty: false,
      warmup: 1,
      runs: 5,
      scales: [
        {
          n: "10000000000",
          entries: [
            {
              target_id: "fibgpu:cuda-ntt",
              compute_ms: { min: 950, median: 962.8, p95: 980, max: 990 },
              wall_ms: { min: 1410, median: 1429.9, p95: 1450, max: 1470 },
              peak_vram_mib: 5755,
              cu_delta: 0,
            },
            {
              target_id: "fibgpu:colab:cuda-cufft",
              compute_ms: { min: 770, median: 780.5, p95: 790, max: 800 },
              wall_ms: { min: 1800, median: 1850.0, p95: 1900, max: 1950 },
              peak_vram_mib: 20030,
              cu_delta: 0.42,
            },
          ],
        },
      ],
    };

    render(
      <CockpitProvider>
        <BenchmarksView initialCampaigns={[campaign]} />
      </CockpitProvider>,
    );

    expect(screen.getByText(/fibgpu:cuda-ntt \(Local\)/)).toBeInTheDocument();
    expect(
      screen.getByText(/fibgpu:colab:cuda-cufft \(Colab\)/),
    ).toBeInTheDocument();
    expect(screen.getAllByText("0.00 CU").length).toBeGreaterThan(0);
    expect(screen.getAllByText("0.42 CU").length).toBeGreaterThan(0);

    // Filter Colab only
    fireEvent.click(screen.getByRole("button", { name: "Colab (Opt-in)" }));
    expect(screen.queryByText(/fibgpu:cuda-ntt \(Local\)/)).toBeNull();
    expect(
      screen.getByText(/fibgpu:colab:cuda-cufft \(Colab\)/),
    ).toBeInTheDocument();
  });
});

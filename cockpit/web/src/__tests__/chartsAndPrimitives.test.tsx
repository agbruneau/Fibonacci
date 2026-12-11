import { useState } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ActiveJobBar } from "../components/ActiveJobBar";
import { ColabConfirmModal } from "../components/ColabConfirmModal";
import { ColabTopbarBanner } from "../components/ColabTopbarBanner";
import { DataTable } from "../components/DataTable";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { ErrorBoundary } from "../components/ErrorBoundary";
import { KeyboardHelpModal } from "../components/KeyboardHelpModal";
import { LogViewer } from "../components/LogViewer";
import { ModalDialog } from "../components/ModalDialog";
import { TabList } from "../components/TabList";
import { BoxBarChart } from "../components/charts/BoxBarChart";
import { GpuSparkline } from "../components/charts/GpuSparkline";
import { LogLogChart, type LogLogSeries } from "../components/charts/LogLogChart";
import { MaxRoeGauge } from "../components/charts/MaxRoeGauge";
import type { LogEntry } from "../lib/ringBuffer";
import { ALL_ERROR_ACTION_IDS, type ErrorActionId } from "../types/api";

describe("Task 8: Primitives (TabList, DataTable, ColabConfirmModal, ActiveJobBar, ErrorBoundary, KeyboardHelpModal), ColabTopbarBanner, LogViewer & 4 SVG charts", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("colab_topbar_banner_shows_dash_not_low_balance_when_cu_balance_is_null", () => {
    const { rerender } = render(
      <ColabTopbarBanner
        colabEnabled={true}
        sessionData={{
          cu_balance: null,
          sessions: [],
        }}
      />,
    );

    const banner = screen.getByTestId("colab-topbar-banner");
    expect(within(banner).getByText("Colab Opt-in · —")).toBeInTheDocument();
    expect(within(banner).queryByText(/0\.00 CU/)).toBeNull();
    expect(within(banner).queryByText(/Solde CU bas/)).toBeNull();

    // When balance drops below 5 CU with an active orphan session -> Stage 1 + Stage 2 inside data-testid
    rerender(
      <ColabTopbarBanner
        colabEnabled={true}
        sessionData={{
          cu_balance: 3.25,
          sessions: [
            {
              name: "sess-a100",
              accelerator: "A100",
              orphan: true,
              age_sec: 3120,
              proxy_warning: true,
            },
          ],
        }}
      />,
    );

    expect(
      within(banner).getByText("Colab Opt-in · 3.25 CU"),
    ).toBeInTheDocument();
    expect(
      within(banner).getByText("Solde CU bas (< 5 CU)"),
    ).toBeInTheDocument();
    expect(within(banner).getByText("Orphelin [?] (1)")).toBeInTheDocument();
  });

  it("modal_dialog_ignores_inside_drag_backdrop_up_and_log_viewer_caps_dom_nodes", () => {
    const onClose = vi.fn();
    render(
      <ModalDialog open={true} title="Test drag" onClose={onClose}>
        <p data-testid="inside-text">Texte sélectionnable</p>
      </ModalDialog>,
    );

    const dialog = screen.getByRole("dialog");
    vi.spyOn(dialog, "getBoundingClientRect").mockReturnValue({
      left: 100,
      right: 500,
      top: 100,
      bottom: 400,
      width: 400,
      height: 300,
      x: 100,
      y: 100,
      toJSON: () => ({}),
    });

    const inside = screen.getByTestId("inside-text");
    // Start selection inside dialog, release pointer outside backdrop -> must NOT close
    fireEvent.pointerDown(inside, { clientX: 200, clientY: 200 });
    fireEvent.pointerUp(dialog, { clientX: 10, clientY: 10 });
    expect(onClose).toHaveBeenCalledTimes(0);

    // Genuine outside backdrop click (down outside + up outside) -> closes dialog
    fireEvent.pointerDown(dialog, { clientX: 10, clientY: 10 });
    fireEvent.pointerUp(dialog, { clientX: 12, clientY: 12 });
    expect(onClose).toHaveBeenCalledTimes(1);

    // LogViewer virtualization on 10,000 lines
    const bigLogs: LogEntry[] = Array.from({ length: 10_000 }, (_, i) => ({
      id: i + 1,
      target_id: i % 2 === 0 ? "fibcpu:fast" : "fibgpu:cuda-ntt",
      stream: "stderr",
      line: `log-entry-${i + 1}`,
      level: i % 100 === 0 ? "warn" : "info",
    }));

    const onTogglePause = vi.fn();
    const { container } = render(
      <LogViewer
        logs={bigLogs}
        paused={false}
        onTogglePause={onTogglePause}
      />,
    );

    const renderedLines = container.querySelectorAll(".log-line");
    expect(renderedLines.length).toBeGreaterThan(0);
    expect(renderedLines.length).toBeLessThan(80);

    const spacer = screen.getByTestId("log-viewer-spacer");
    const win = screen.getByTestId("log-viewer-window");
    expect(spacer.style.getPropertyValue("--lv-total-h")).toBe(
      `${10_000 * 22}px`,
    );
    expect(win.style.getPropertyValue("--lv-offset-y")).toMatch(/^\d+px$/);

    // Fixed label "Pause logs" + aria-pressed + <search> landmark
    expect(container.querySelector("search")).not.toBeNull();
    const pauseBtn = screen.getByRole("button", { name: "Pause logs" });
    expect(pauseBtn).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(pauseBtn);
    expect(onTogglePause).toHaveBeenCalledTimes(1);
  });

  it("tablist_supports_apg_arrow_home_end_navigation", () => {
    function TabHarness() {
      const [active, setActive] = useState<"a" | "b" | "c">("a");
      return (
        <div>
          <TabList
            ariaLabel="Onglets test"
            activeId={active}
            onChange={setActive}
            tabs={[
              { id: "a", label: "Un", controlsId: "panel-a" },
              { id: "b", label: "Deux", controlsId: "panel-b" },
              { id: "c", label: "Trois", controlsId: "panel-c" },
            ]}
          />
          <div id={`panel-${active}`} role="tabpanel">
            Contenu {active}
          </div>
        </div>
      );
    }

    render(<TabHarness />);
    const tabA = screen.getByRole("tab", { name: "Un" });
    const tabB = screen.getByRole("tab", { name: "Deux" });
    const tabC = screen.getByRole("tab", { name: "Trois" });

    expect(tabA).toHaveAttribute("aria-selected", "true");
    expect(tabA).toHaveAttribute("tabindex", "0");
    expect(tabB).toHaveAttribute("tabindex", "-1");

    tabA.focus();
    fireEvent.keyDown(tabA, { key: "ArrowRight" });
    expect(tabB).toHaveAttribute("aria-selected", "true");
    expect(document.activeElement).toBe(tabB);

    fireEvent.keyDown(tabB, { key: "End" });
    expect(tabC).toHaveAttribute("aria-selected", "true");
    expect(document.activeElement).toBe(tabC);

    fireEvent.keyDown(tabC, { key: "Home" });
    expect(tabA).toHaveAttribute("aria-selected", "true");
    expect(document.activeElement).toBe(tabA);

    fireEvent.keyDown(tabA, { key: "ArrowLeft" });
    expect(tabC).toHaveAttribute("aria-selected", "true");
    expect(document.activeElement).toBe(tabC);
  });

  it("log_log_chart_applies_target_colors_to_legend_and_distinct_dashes", () => {
    const series: LogLogSeries[] = [
      {
        target_id: "fibcpu:fast",
        points: [
          { n: "1000000", compute_ms: 1.5, wall_ms: 4 },
          { n: "1000000000", compute_ms: 780, wall_ms: 1200 },
        ],
      },
      {
        target_id: "fibcpu:fft",
        points: [
          { n: "1000000", compute_ms: 2.1, wall_ms: 5 },
          { n: "1000000000", compute_ms: 690, wall_ms: 1100 },
        ],
      },
      {
        target_id: "fibgpu:colab:cuda-ntt",
        points: [
          { n: "1000000000", compute_ms: 150, wall_ms: 900 },
        ],
      },
    ];

    const { container } = render(
      <LogLogChart series={series} metric="compute_ms" />,
    );

    const swatches = container.querySelectorAll("[data-legend-target]");
    expect(swatches).toHaveLength(3);
    const colabSwatch = container.querySelector(
      '[data-legend-target="fibgpu:colab:cuda-ntt"] rect, [data-legend-target="fibgpu:colab:cuda-ntt"] line',
    );
    expect(colabSwatch).not.toBeNull();

    // Two targets in same family fibcpu:* have distinct stroke-dasharray
    const fastLine = container.querySelector(
      '[data-series-target="fibcpu:fast"] polyline',
    );
    const fftLine = container.querySelector(
      '[data-series-target="fibcpu:fft"] polyline',
    );
    expect(fastLine?.getAttribute("stroke-dasharray")).not.toBe(
      fftLine?.getAttribute("stroke-dasharray"),
    );
  });

  it("max_roe_gauge_aligns_ticks_at_0_375_75_100_percent", () => {
    const { container } = render(<MaxRoeGauge value={0.18} />);
    const ticks = Array.from(container.querySelectorAll("[data-tick-pct]")).map(
      (el) => el.getAttribute("data-tick-pct"),
    );
    expect(ticks).toEqual(["0", "37.5", "75", "100"]);
    // All ticks live inside the same SVG as the gauge bar
    for (const el of Array.from(container.querySelectorAll("[data-tick-pct]"))) {
      expect(el.closest("svg")).not.toBeNull();
    }
  });

  it("gpu_sparkline_renders_circle_for_single_sample", () => {
    render(
      <GpuSparkline
        samples={[
          {
            name: "RTX 4090",
            util_pct: 64,
            vram_used_mib: 4096,
            vram_total_mib: 24576,
            temp_c: 58,
            power_w: 185,
          },
        ]}
      />,
    );

    const point = screen.getByTestId("gpu-sparkline-single-point");
    expect(point.tagName.toLowerCase()).toBe("circle");
  });

  it("box_bar_chart_colors_by_family_and_wraps_table", () => {
    const { container } = render(
      <BoxBarChart
        entries={[
          {
            target_id: "fibcpu:fast",
            stats: { min: 10, median: 12, p95: 14, max: 16 },
          },
          {
            target_id: "fibgpu:colab:cuda-cufft",
            stats: { min: 20, median: 22, p95: 25, max: 30 },
            peak_vram_mib: null,
            cu_delta: 0.42,
          },
        ]}
        comparison={[
          {
            target_id: "fibcpu:fast",
            baseline_median_ms: 20,
            candidate_median_ms: 10,
          },
          {
            target_id: "fibgpu:colab:cuda-cufft",
            baseline_median_ms: 10,
            candidate_median_ms: 15,
          },
        ]}
      />,
    );

    const cpuBox = container.querySelector('[data-box-target="fibcpu:fast"]');
    const colabBox = container.querySelector(
      '[data-box-target="fibgpu:colab:cuda-cufft"]',
    );
    expect(cpuBox?.getAttribute("fill")).toBe("var(--accent-cpu)");
    expect(colabBox?.getAttribute("fill")).toBe("var(--accent-colab)");

    const wraps = container.querySelectorAll(".table-wrap");
    expect(wraps.length).toBe(2);
    expect(wraps[0]).toHaveAttribute("role", "region");
    expect(wraps[0]).toHaveAttribute("tabindex", "0");
    expect(container.querySelector(".chart-delta--gain")).not.toBeNull();
    expect(container.querySelector(".chart-delta--regression")).not.toBeNull();
  });

  it("error_action_banner_handles_all_16_action_ids", () => {
    const onAction = vi.fn();
    expect(ALL_ERROR_ACTION_IDS).toHaveLength(16);

    render(
      <ErrorActionBanner
        code="ERR_USAGE"
        message="Test complet 16 actions"
        maxSupportedN="50000000000"
        suggestedActions={[...ALL_ERROR_ACTION_IDS]}
        onAction={onAction}
      />,
    );

    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(16);

    const invoked = new Set<ErrorActionId>();
    for (const btn of buttons) {
      fireEvent.click(btn);
      const lastCall = onAction.mock.calls[onAction.mock.calls.length - 1];
      if (lastCall?.[0]) {
        invoked.add(lastCall[0] as ErrorActionId);
      }
    }
    expect(invoked.size).toBe(16);
  });

  it("renders_data_table_colab_confirm_modal_active_job_bar_error_boundary_and_help_modal", () => {
    // DataTable
    const { container } = render(
      <DataTable
        caption="Benchmarks récents"
        columns={[
          { key: "name", header: "Cible", isRowHeader: true, render: (r) => r.name },
          { key: "ms", header: "Temps", render: (r) => `${r.ms} ms` },
        ]}
        rows={[{ name: "fibcpu:fast", ms: 12 }]}
        rowKey={(r) => r.name}
      />,
    );
    expect(container.querySelector(".table-wrap")).toHaveAttribute("tabindex", "0");
    expect(screen.getByText("Benchmarks récents")).toBeInTheDocument();
    expect(container.querySelector('th[scope="row"]')).toHaveTextContent(
      "fibcpu:fast",
    );

    // ColabConfirmModal
    const onConfirm = vi.fn();
    const onToggleBudget = vi.fn();
    render(
      <ColabConfirmModal
        open={true}
        title="Confirmer Colab"
        accelerator="A100"
        estimateText="~7.52 CU/h"
        overBudget={true}
        budgetOverrideConfirmed={false}
        onToggleBudgetOverride={onToggleBudget}
        onConfirm={onConfirm}
        onClose={() => undefined}
      />,
    );
    const confirmBtn = screen.getByRole("button", { name: /Confirmer et lancer/i });
    expect(confirmBtn).toBeDisabled();
    fireEvent.click(screen.getByRole("checkbox"));
    expect(onToggleBudget).toHaveBeenCalledTimes(1);

    // KeyboardHelpModal
    render(<KeyboardHelpModal open={true} onClose={() => undefined} />);
    expect(screen.getByText("Raccourcis clavier")).toBeInTheDocument();

    // ActiveJobBar
    const mockConnect = vi.fn(() => ({ close: vi.fn() }));
    render(<ActiveJobBar jobId="job_active_1" connectFn={mockConnect} />);
    expect(screen.getByText(/job_active_1/)).toBeInTheDocument();

    // ErrorBoundary catches render error
    const consoleSpy = vi
      .spyOn(console, "error")
      .mockImplementation(() => undefined);
    function Boom(): never {
      throw new Error("boom-test");
    }
    const { container: ebContainer } = render(
      <ErrorBoundary>
        <Boom />
      </ErrorBoundary>,
    );
    expect(within(ebContainer).getByRole("alert")).toHaveTextContent(
      "boom-test",
    );
    consoleSpy.mockRestore();
  });
});

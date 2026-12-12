import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ColabTopbarBanner } from "../components/ColabTopbarBanner";
import { StudioSpeedupChart } from "../components/StudioSpeedupChart";
import {
  computeIndicatorsO1Fallback,
  getTargetSublabel,
  resolveIndicatorsO1,
} from "../lib/indicatorsO1";
import type { TargetExecutionResult } from "../types/api";

describe("IndicatorsO1 (Q64 parity with Go), StudioSpeedupChart & ColabTopbarBanner 0 CU sobriety", () => {
  it("computes_exact_q64_estimated_digits_and_go_aligned_golden_ratio_deviation", () => {
    // N=93 -> bitlen=64, Go Q64: floor((64 - 1) * log10(2)) + 1 = 19, 93 % 3 === 0
    const ind93 = computeIndicatorsO1Fallback("93", "64", 10);
    expect(ind93).not.toBeNull();
    expect(ind93!.estimated_digits).toBe(19);
    expect(ind93!.n_mod_3_even).toBe(true);
    expect(ind93!.doubling_steps).toBe(7);
    expect(ind93!.bits_per_sec).toBeCloseTo(6400, 3);
    expect(ind93!.digits_per_sec).toBeCloseTo(1900, 3);
    expect(ind93!.steps_per_sec).toBeCloseTo(700, 3);

    // Go formula: expectedBitlen = n*log2(phi) - 0.5*log2(5) + 1.0; dev = |bitlen - expectedBitlen| / bitlen
    const expectedBitlen93 =
      93 * Math.log2((1 + Math.sqrt(5)) / 2) - 0.5 * Math.log2(5) + 1.0;
    const expectedDev93 = Math.abs(64 - expectedBitlen93) / 64;
    expect(ind93!.golden_ratio_deviation).toBeCloseTo(expectedDev93, 12);

    // N=10_000_000 -> bitlen=6_942_418 -> Go Q64: floor((6942418 - 1) * log10(2)) + 1 = 2_089_876
    const ind10m = computeIndicatorsO1Fallback("10000000", "6942418", 13.31);
    expect(ind10m).not.toBeNull();
    expect(ind10m!.estimated_digits).toBe(2089876);
    expect(ind10m!.n_mod_3_even).toBe(false);
    expect(ind10m!.doubling_steps).toBe(24);
    expect(ind10m!.golden_ratio_deviation).toBeLessThan(1e-6);

    // bitlen=0 -> 1 digit, deviation=0
    const ind0 = computeIndicatorsO1Fallback("0", "0", null);
    expect(ind0).not.toBeNull();
    expect(ind0!.estimated_digits).toBe(1);
    expect(ind0!.doubling_steps).toBe(0);
    expect(ind0!.bits_per_sec).toBe(0);
  });

  it("resolveIndicatorsO1_prefers_backend_payload_over_fallback", () => {
    const backendIndicators = {
      estimated_digits: 123456,
      golden_ratio_deviation: 0.00012,
      n_mod_3_even: true,
      doubling_steps: 17,
      bits_per_sec: 999999,
      digits_per_sec: 301030,
      steps_per_sec: 42.5,
    };
    const res: TargetExecutionResult = {
      target_id: "fibcpu:fast",
      status: "succeeded",
      exit_code: 0,
      command_preview: "fibcalc -n 93",
      compute_ms: 5,
      verify_ms: 1,
      wall_ms: 8,
      bitlen: "64",
      cu_delta: 0,
      indicators_o1: backendIndicators,
    };

    expect(resolveIndicatorsO1(res, "93")).toBe(backendIndicators);
    expect(getTargetSublabel("fibcpu:fft")).toBe("Go Takahashi FFT");
    expect(getTargetSublabel("fibgpu:cuda-ntt")).toBe("CUDA NTT");
  });

  it("studio_speedup_chart_renders_sorted_compute_and_wall_bars_without_inline_styles", () => {
    const results: TargetExecutionResult[] = [
      {
        target_id: "poly:go",
        status: "succeeded",
        exit_code: 0,
        command_preview: "fib 1000000",
        compute_ms: 40,
        verify_ms: 1,
        wall_ms: 55,
        cu_delta: 0,
      },
      {
        target_id: "fibgpu:cuda-ntt",
        status: "succeeded",
        exit_code: 0,
        command_preview: "fibgpu run 1000000",
        compute_ms: 10,
        verify_ms: 2,
        wall_ms: 24,
        cu_delta: 0,
      },
    ];

    const { container } = render(<StudioSpeedupChart results={results} />);
    const svg = screen.getByRole("img", {
      name: /Comparatif temps de calcul/i,
    });
    expect(svg).toBeInTheDocument();
    expect(container.querySelector("[style]")).toBeNull();

    const rows = Array.from(container.querySelectorAll("[data-speedup-row]"));
    expect(rows.map((r) => r.getAttribute("data-speedup-row"))).toEqual([
      "fibgpu:cuda-ntt",
      "poly:go",
    ]);
    expect(screen.getByText(/4\.00×/)).toBeInTheDocument();
  });

  it("colab_topbar_banner_uses_discrete_ghost_stop_button_at_0cu_and_danger_when_active", () => {
    const { rerender } = render(
      <ColabTopbarBanner colabEnabled={false} sessionData={null} />,
    );
    const stopBtn = screen.getByRole("button", {
      name: "Arrêter toutes les sessions Colab",
    });
    expect(stopBtn).toHaveClass("btn--ghost");
    expect(stopBtn).not.toHaveClass("btn--danger");

    // Active orphan session even with colabEnabled=false -> danger
    rerender(
      <ColabTopbarBanner
        colabEnabled={false}
        sessionData={{
          cu_balance: 10,
          sessions: [
            {
              name: "s1",
              accelerator: "T4",
              age_sec: 120,
              orphan: true,
            },
          ],
        }}
      />,
    );
    expect(stopBtn).toHaveClass("btn--danger");
    expect(stopBtn).not.toHaveClass("btn--ghost");

    // colabEnabled=true -> danger
    rerender(
      <ColabTopbarBanner
        colabEnabled={true}
        sessionData={{ cu_balance: 20, sessions: [] }}
      />,
    );
    expect(stopBtn).toHaveClass("btn--danger");
  });
});

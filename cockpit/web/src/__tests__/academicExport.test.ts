import { describe, expect, it } from "vitest";
import {
  TARGET_SHORT_LABELS,
  buildAsymptoticReferenceCurves,
  computeLogLogSlope,
  escapeLatex,
  estimateFibonacciBitlen,
  formatCampaignLabels,
  formatCampaignLatexTable,
  formatCampaignMarkdownTable,
  formatEmpiricalExponent,
  isColabOrHybridTarget,
  serializeStandaloneSvg,
} from "../lib/academicExport";
import type { BenchmarkCampaignResult } from "../types/api";

const MULTI_SCALE_CAMPAIGN: BenchmarkCampaignResult = {
  job_id: "camp_2026_alpha_001",
  created_at: "2026-12-11T14:30:00Z",
  git_commit: "deadbeef1234",
  git_dirty: false,
  warmup: 1,
  runs: 5,
  scales: [
    {
      n: "1000000",
      entries: [
        {
          target_id: "fibcpu:fast",
          compute_ms: { min: 0.9, median: 1.0, p95: 1.1, max: 1.2 },
          wall_ms: { min: 2.0, median: 2.2, p95: 2.5, max: 2.8 },
          cu_delta: 0,
        },
        {
          target_id: "poly:py",
          compute_ms: { min: 9.5, median: 10.0, p95: 10.5, max: 11.0 },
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
          compute_ms: { min: 10.0, median: 10.5, p95: 11.0, max: 11.5 },
          wall_ms: { min: 12.0, median: 12.5, p95: 13.0, max: 13.5 },
          cu_delta: 0,
        },
        {
          target_id: "poly:py",
          compute_ms: { min: 375.0, median: 384.6, p95: 390.0, max: 400.0 },
          wall_ms: { min: 400.0, median: 410.0, p95: 420.0, max: 430.0 },
          cu_delta: 0,
        },
      ],
    },
    {
      n: "100000000",
      entries: [
        {
          target_id: "fibcpu:fast",
          compute_ms: { min: 108.0, median: 110.25, p95: 115.0, max: 120.0 },
          wall_ms: { min: 130.0, median: 135.0, p95: 140.0, max: 145.0 },
          cu_delta: 0,
        },
        {
          target_id: "fibgpu:colab:cuda-ntt",
          compute_ms: { min: 18.0, median: 19.0, p95: 20.0, max: 21.0 },
          wall_ms: { min: 120.0, median: 125.0, p95: 130.0, max: 135.0 },
          cu_delta: 0.15,
        },
      ],
    },
  ],
};

describe("academicExport pure utilities", () => {
  it("computeLogLogSlope recovers exact power-law exponents and handles edge cases", () => {
    const karatsubaExp = Math.log2(3); // ~1.58496
    const karatsubaRes = computeLogLogSlope([
      { n: "100000", ms: 2 * 100_000 ** karatsubaExp },
      { n: "1000000", ms: 2 * 1_000_000 ** karatsubaExp },
      { n: "10000000", ms: 2 * 10_000_000 ** karatsubaExp },
    ]);
    expect(karatsubaRes).not.toBeNull();
    expect(karatsubaRes!.slope).toBeCloseTo(karatsubaExp, 4);
    expect(karatsubaRes!.rSquared).toBeCloseTo(1, 6);
    expect(karatsubaRes!.pointCount).toBe(3);
    expect(formatEmpiricalExponent(karatsubaRes)).toBe("α̂ = 1.58");

    const quadraticRes = computeLogLogSlope([
      { n: 1000, ms: 0.5 },
      { n: 10_000, ms: 50 },
      { n: 100_000, ms: 5000 },
    ]);
    expect(quadraticRes?.slope).toBeCloseTo(2.0, 6);

    // Fewer than 2 valid points or duplicate N -> null
    expect(computeLogLogSlope([{ n: "1000000", ms: 5 }])).toBeNull();
    expect(
      computeLogLogSlope([
        { n: "1000000", ms: 5 },
        { n: "1000000", ms: 6 },
      ]),
    ).toBeNull();
    expect(
      computeLogLogSlope([
        { n: "1000000", ms: null },
        { n: "10000000", ms: 12 },
      ]),
    ).toBeNull();
    expect(formatEmpiricalExponent(null)).toBe("—");
  });

  it("buildAsymptoticReferenceCurves orders O(n log n) < O(n^1.585) < O(n^2)", () => {
    const curves = buildAsymptoticReferenceCurves(1_000_000, 1.0, 6, 9, 12);
    expect(curves.map((c) => c.id)).toEqual([
      "nlogn",
      "karatsuba",
      "quadratic",
    ]);

    const endNlogN = curves[0]!.points[curves[0]!.points.length - 1]!.logY;
    const endKaratsuba = curves[1]!.points[curves[1]!.points.length - 1]!.logY;
    const endQuadratic = curves[2]!.points[curves[2]!.points.length - 1]!.logY;
    expect(endNlogN).toBeLessThan(endKaratsuba);
    expect(endKaratsuba).toBeLessThan(endQuadratic);
    // At 10^9 vs anchor 10^6 (ratio 10^3), quadratic log10(ms) = 0 + 2*3 = 6
    expect(endQuadratic).toBeCloseTo(6, 5);
  });

  it("formatCampaignLabels creates human-readable A/B labels and disambiguates duplicates", () => {
    const second: BenchmarkCampaignResult = {
      ...MULTI_SCALE_CAMPAIGN,
      job_id: "camp_2026_beta_002",
    };
    const distinct: BenchmarkCampaignResult = {
      ...MULTI_SCALE_CAMPAIGN,
      job_id: "camp_2026_gamma_003",
      created_at: "2026-12-12T09:15:00Z",
      scales: [MULTI_SCALE_CAMPAIGN.scales[0]!],
    };

    const labels = formatCampaignLabels([MULTI_SCALE_CAMPAIGN, second, distinct]);
    expect(labels[0]).toBe("2026-12-11 14:30 · 1M..100M · 3 cibles · camp_202");
    expect(labels[1]).toBe("2026-12-11 14:30 · 1M..100M · 3 cibles · camp_202");
    expect(labels[2]).toBe("2026-12-12 09:15 · 1M · 2 cibles");

    // Distinct short IDs produce distinct suffixes when base labels collide
    const pair = formatCampaignLabels([
      { ...MULTI_SCALE_CAMPAIGN, job_id: "aaaa1111xxxx" },
      { ...MULTI_SCALE_CAMPAIGN, job_id: "bbbb2222yyyy" },
    ]);
    expect(pair[0]).toBe("2026-12-11 14:30 · 1M..100M · 3 cibles · aaaa1111");
    expect(pair[1]).toBe("2026-12-11 14:30 · 1M..100M · 3 cibles · bbbb2222");
  });

  it("formats Markdown and booktabs LaTeX tables with empirical exponents and escaping", () => {
    const md = formatCampaignMarkdownTable(MULTI_SCALE_CAMPAIGN, {
      metric: "compute_ms",
      hwFilter: "local",
    });
    expect(md).toContain("| Palier N | Cible | Matériel |");
    expect(md).toContain("`fibcpu:fast`");
    expect(md).toContain("`poly:py`");
    expect(md).not.toContain("fibgpu:colab:cuda-ntt");
    // Empirical exponent ~1.02 for fibcpu:fast and ~1.59 for poly:py
    expect(md).toMatch(/1\.02/);
    expect(md).toMatch(/1\.59/);

    const latex = formatCampaignLatexTable(MULTI_SCALE_CAMPAIGN, {
      metric: "compute_ms",
      hwFilter: "all",
    });
    expect(latex).toContain("\\begin{table}[htbp]");
    expect(latex).toContain("\\toprule");
    expect(latex).toContain("\\midrule");
    expect(latex).toContain("\\bottomrule");
    expect(latex).toContain("\\texttt{fibcpu:fast}");
    expect(latex).toContain("\\texttt{fibgpu:colab:cuda-ntt}");
    expect(latex).toContain("\\hat{\\alpha}");
    expect(escapeLatex("a_b & c% $1")).toBe("a\\_b \\& c\\% \\$1");
  });

  it("serializeStandaloneSvg resolves CSS variables and injects background + style", () => {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("width", "640");
    svg.setAttribute("height", "280");
    const line = document.createElementNS("http://www.w3.org/2000/svg", "line");
    line.setAttribute("stroke", "var(--accent-cpu)");
    svg.appendChild(line);

    const out = serializeStandaloneSvg(svg);
    expect(out.startsWith('<?xml version="1.0" encoding="UTF-8"?>')).toBe(true);
    expect(out).toContain('xmlns="http://www.w3.org/2000/svg"');
    expect(out).toContain("#38BDF8");
    expect(out).toContain("#05070B");
    expect(out).toContain(".chart-tick-label");
    expect(out).not.toContain("var(--accent-cpu)");
  });

  it("estimateFibonacciBitlen classifies exact vs modular 65 536-bit threshold", () => {
    expect(estimateFibonacciBitlen("93")).toBe(64);
    expect(estimateFibonacciBitlen("90000")!).toBeLessThanOrEqual(65_536);
    expect(estimateFibonacciBitlen("100000")!).toBeGreaterThan(65_536);
    expect(estimateFibonacciBitlen("invalid")).toBeNull();
  });

  it("isColabOrHybridTarget classifies FibGPU Colab, FibCPUGPU Colab and Hybrid J5 targets", () => {
    expect(isColabOrHybridTarget("fibgpu:colab:cpu-flint")).toBe(true);
    expect(isColabOrHybridTarget("fibgpu:colab:cuda-ntt")).toBe(true);
    expect(isColabOrHybridTarget("fibgpu:colab:cuda-cufft")).toBe(true);
    expect(isColabOrHybridTarget("fibcpugpu:colab:cpu")).toBe(true);
    expect(isColabOrHybridTarget("fibcpugpu:colab:cuda")).toBe(true);
    expect(isColabOrHybridTarget("fibcpugpu:hybrid")).toBe(true);

    expect(isColabOrHybridTarget("fibcpu:fast")).toBe(false);
    expect(isColabOrHybridTarget("poly:rust")).toBe(false);
    expect(isColabOrHybridTarget("fibgpu:cuda-ntt")).toBe(false);
    expect(isColabOrHybridTarget("fibcpugpu:cpu")).toBe(false);
    expect(isColabOrHybridTarget("fibcpugpu:cuda")).toBe(false);

    expect(TARGET_SHORT_LABELS["fibcpugpu:colab:cpu"]).toBe(
      "FibCPUGPU Colab CPU",
    );
    expect(TARGET_SHORT_LABELS["fibcpugpu:colab:cuda"]).toBe(
      "FibCPUGPU Colab CUDA",
    );
    expect(TARGET_SHORT_LABELS["fibcpugpu:hybrid"]).toBe(
      "FibCPUGPU Hybride J5",
    );
  });

  it("filters and labels FibCPUGPU Colab and Hybrid targets as Colab in Markdown and LaTeX tables", () => {
    const campaign: BenchmarkCampaignResult = {
      job_id: "camp_fibcpugpu_colab_01",
      created_at: "2026-12-15T10:00:00Z",
      git_commit: "1234567890ab",
      git_dirty: false,
      warmup: 1,
      runs: 3,
      scales: [
        {
          n: "1000000000",
          entries: [
            {
              target_id: "fibcpugpu:cuda",
              compute_ms: { min: 150, median: 155, p95: 160, max: 165 },
              wall_ms: { min: 210, median: 220, p95: 230, max: 240 },
              cu_delta: 0,
            },
            {
              target_id: "fibcpugpu:colab:cpu",
              compute_ms: { min: 300, median: 310, p95: 320, max: 330 },
              wall_ms: { min: 600, median: 620, p95: 640, max: 660 },
              cu_delta: 0,
            },
            {
              target_id: "fibcpugpu:colab:cuda",
              compute_ms: { min: 180, median: 185, p95: 190, max: 195 },
              wall_ms: { min: 410, median: 420, p95: 430, max: 440 },
              cu_delta: 0.12,
            },
            {
              target_id: "fibcpugpu:hybrid",
              compute_ms: { min: 140, median: 145, p95: 150, max: 155 },
              wall_ms: { min: 380, median: 390, p95: 400, max: 410 },
              cu_delta: 0,
            },
          ],
        },
      ],
    };

    const mdLocal = formatCampaignMarkdownTable(campaign, {
      hwFilter: "local",
    });
    expect(mdLocal).toContain("`fibcpugpu:cuda` | Local");
    expect(mdLocal).not.toContain("fibcpugpu:colab:cpu");
    expect(mdLocal).not.toContain("fibcpugpu:colab:cuda");
    expect(mdLocal).not.toContain("fibcpugpu:hybrid");

    const mdColab = formatCampaignMarkdownTable(campaign, {
      hwFilter: "colab",
    });
    expect(mdColab).not.toContain("`fibcpugpu:cuda`");
    expect(mdColab).toContain("`fibcpugpu:colab:cpu` | Colab");
    expect(mdColab).toContain("`fibcpugpu:colab:cuda` | Colab");
    expect(mdColab).toContain("`fibcpugpu:hybrid` | Colab");

    const latexAll = formatCampaignLatexTable(campaign, { hwFilter: "all" });
    expect(latexAll).toContain("\\texttt{fibcpugpu:cuda} & Local");
    expect(latexAll).toContain("\\texttt{fibcpugpu:colab:cpu} & Colab");
    expect(latexAll).toContain("\\texttt{fibcpugpu:colab:cuda} & Colab");
    expect(latexAll).toContain("\\texttt{fibcpugpu:hybrid} & Colab");
  });
});

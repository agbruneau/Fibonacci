// @vitest-environment node
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { readDevToken } from "../../vite.config";

const WEB_ROOT = path.resolve(__dirname, "../..");

function parseHexToRgb(hex: string): [number, number, number] {
  const clean = hex.replace("#", "").trim();
  const num = Number.parseInt(clean, 16);
  return [(num >> 16) & 255, (num >> 8) & 255, num & 255];
}

function relativeLuminance(hex: string): number {
  const [r, g, b] = parseHexToRgb(hex).map((channel) => {
    const s = channel / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrastRatio(fgHex: string, bgHex: string): number {
  const l1 = relativeLuminance(fgHex);
  const l2 = relativeLuminance(bgHex);
  const lighter = Math.max(l1, l2);
  const darker = Math.min(l1, l2);
  return (lighter + 0.05) / (darker + 0.05);
}

describe("Task 12: tokens, index.html, dev token proxy & WCAG AAA", () => {
  it("black_dark_tokens_match_presentation_css", () => {
    const tokensCss = fs.readFileSync(
      path.join(WEB_ROOT, "src/styles/tokens.css"),
      "utf8",
    );

    const requiredBlackDark = [
      "--bg-void: #05070B;",
      "--bg-canvas: #090C12;",
      "--bg-surface: #111622;",
      "--bg-elevated: #171E2E;",
      "--border-subtle: rgba(255, 255, 255, 0.08);",
      "--border-strong: rgba(255, 255, 255, 0.16);",
      "--text-primary: #F1F5F9;",
      "--text-secondary: #A3B1C6;",
      "--text-muted: #7D8EA8;",
      "--accent-cpu: #38BDF8;",
      "--accent-poly: #F59E0B;",
      "--accent-gpu: #A855F7;",
      "--accent-emerald: #10B981;",
      "--accent-rose: #F43F5E;",
      "--accent-neutral: #94A3B8;",
      "--topbar-h: 48px;",
    ];
    for (const tokenDecl of requiredBlackDark) {
      expect(tokensCss).toContain(tokenDecl);
    }

    const requiredHighContrast = [
      '[data-theme="high-contrast"]',
      "--bg-void: #000000;",
      "--text-primary: #FFFFFF;",
      "--accent-cpu: #7DD3FC;",
      "--accent-poly: #FCD34D;",
      "--accent-gpu: #D8B4FE;",
      "--accent-emerald: #34D399;",
      "--accent-rose: #FB7185;",
    ];
    for (const tokenDecl of requiredHighContrast) {
      expect(tokensCss).toContain(tokenDecl);
    }

    expect(tokensCss).toContain("@media (prefers-reduced-motion: reduce)");
    expect(tokensCss).toContain("tabular-nums");
  });

  it("index_html_has_meta_cockpit_token_and_zero_cdn", () => {
    const indexHtml = fs.readFileSync(path.join(WEB_ROOT, "index.html"), "utf8");
    const tokensCss = fs.readFileSync(
      path.join(WEB_ROOT, "src/styles/tokens.css"),
      "utf8",
    );
    const layoutCss = fs.readFileSync(
      path.join(WEB_ROOT, "src/styles/layout.css"),
      "utf8",
    );

    expect(indexHtml).toMatch(
      /<meta\s+name="cockpit-token"\s+content="__COCKPIT_TOKEN__"\s*\/?>/,
    );

    for (const content of [indexHtml, tokensCss, layoutCss]) {
      expect(content).not.toMatch(/https?:\/\//i);
    }
  });

  it("vite_dev_proxy_reads_dev_token_helper", () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "cockpit-dev-token-"));
    try {
      const tokenFile = path.join(tmpDir, ".dev-token");
      fs.writeFileSync(tokenFile, "  deadbeef0123456789  \n", "utf8");
      expect(readDevToken(tokenFile)).toBe("deadbeef0123456789");

      const missingFile = path.join(tmpDir, "missing-token");
      expect(readDevToken(missingFile)).toBe("");
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("high_contrast_palette_meets_wcag_aaa_7_to_1", () => {
    const pairs: Array<[string, string, string]> = [
      ["text-primary on surface", "#FFFFFF", "#0A0A0A"],
      ["text-secondary on surface", "#E2E8F0", "#0A0A0A"],
      ["text-muted on void", "#CBD5E1", "#000000"],
      ["accent-cpu on surface", "#7DD3FC", "#0A0A0A"],
      ["accent-poly on surface", "#FCD34D", "#0A0A0A"],
      ["accent-gpu on surface", "#D8B4FE", "#0A0A0A"],
      ["accent-emerald on surface", "#34D399", "#0A0A0A"],
      ["accent-rose on surface", "#FB7185", "#0A0A0A"],
      ["accent-neutral on surface", "#CBD5E1", "#0A0A0A"],
    ];

    for (const [label, fg, bg] of pairs) {
      const ratio = contrastRatio(fg, bg);
      expect(ratio, `${label} (${fg} on ${bg})`).toBeGreaterThanOrEqual(7.0);
    }
  });
});

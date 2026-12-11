// @vitest-environment node
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { readDevToken } from "../../vite.config";

const WEB_ROOT = path.resolve(__dirname, "../..");
const REPO_ROOT = path.resolve(WEB_ROOT, "../..");

function parseHexToRgb(hex: string): [number, number, number] {
  const clean = hex.replace("#", "").trim();
  const num = Number.parseInt(clean, 16);
  return [(num >> 16) & 255, (num >> 8) & 255, num & 255];
}

function rgbToHex([r, g, b]: [number, number, number]): string {
  const toHex = (n: number) => Math.round(n).toString(16).padStart(2, "0");
  return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

function compositeRgbaOverHex(
  fgHex: string,
  alpha: number,
  bgHex: string,
): string {
  const [fr, fg, fb] = parseHexToRgb(fgHex);
  const [br, bg, bb] = parseHexToRgb(bgHex);
  return rgbToHex([
    fr * alpha + br * (1 - alpha),
    fg * alpha + bg * (1 - alpha),
    fb * alpha + bb * (1 - alpha),
  ]);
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

describe("Task 6 & 12: Black Dark Blueprint tokens, CSS @layer, MWG config & WCAG AA/AAA/1.4.11", () => {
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
      "--border-control: #64748B;",
      "--focus-ring: #38BDF8;",
      "--text-primary: #F1F5F9;",
      "--text-secondary: #A3B1C6;",
      "--text-muted: #7D8EA8;",
      "--accent-cpu: #38BDF8;",
      "--accent-poly: #F59E0B;",
      "--accent-gpu: #A855F7;",
      "--accent-gpu-text: #C084FC;",
      "--accent-emerald: #10B981;",
      "--accent-rose: #F43F5E;",
      "--accent-rose-text: #FB7185;",
      "--accent-colab: #2DD4BF;",
      "--accent-colab-soft: rgba(45, 212, 191, 0.12);",
      "--accent-neutral: #94A3B8;",
      "--bp-grid-minor:",
      "--bp-grid-major:",
      "--bp-hairline:",
      "--bp-corner:",
      "--topbar-h: 48px;",
    ];
    for (const tokenDecl of requiredBlackDark) {
      expect(tokensCss).toContain(tokenDecl);
    }

    const requiredHighContrast = [
      '[data-theme="high-contrast"]',
      "--bg-void: #000000;",
      "--bg-elevated: #141414;",
      "--text-primary: #FFFFFF;",
      "--accent-cpu: #7DD3FC;",
      "--accent-poly: #FCD34D;",
      "--accent-gpu: #D8B4FE;",
      "--accent-gpu-text: #E9D5FF;",
      "--accent-emerald: #34D399;",
      "--accent-rose: #FB7185;",
      "--accent-rose-text: #FDA4AF;",
      "--accent-colab: #5EEAD4;",
      "--accent-colab-soft: rgba(94, 234, 212, 0.16);",
    ];
    for (const tokenDecl of requiredHighContrast) {
      expect(tokensCss).toContain(tokenDecl);
    }

    expect(tokensCss).toContain("@media (prefers-reduced-motion: reduce)");
    expect(tokensCss).toContain("tabular-nums");
    expect(tokensCss).toContain("color-scheme: dark;");
  });

  it("index_html_has_meta_cockpit_token_mwg_tags_and_zero_cdn_across_all_css_layers", () => {
    const indexHtml = fs.readFileSync(path.join(WEB_ROOT, "index.html"), "utf8");
    const stylesDir = path.join(WEB_ROOT, "src/styles");
    const expectedCssFiles = [
      "index.css",
      "tokens.css",
      "base.css",
      "layout.css",
      "components.css",
      "views.css",
      "utilities.css",
    ];

    for (const file of expectedCssFiles) {
      expect(
        fs.existsSync(path.join(stylesDir, file)),
        `missing CSS layer file ${file}`,
      ).toBe(true);
    }

    const indexCss = fs.readFileSync(path.join(stylesDir, "index.css"), "utf8");
    expect(indexCss).toContain(
      "@layer reset, tokens, base, layout, components, views, utilities;",
    );

    expect(indexHtml).toMatch(
      /<meta\s+name="cockpit-token"\s+content="__COCKPIT_TOKEN__"\s*\/?>/,
    );
    expect(indexHtml).toMatch(
      /<meta\s+name="color-scheme"\s+content="dark"\s*\/?>/,
    );
    expect(indexHtml).toMatch(
      /<meta\s+name="theme-color"\s+content="#05070B"\s*\/?>/,
    );
    expect(indexHtml).toContain("data:image/svg+xml");

    const allCssFiles = fs
      .readdirSync(stylesDir)
      .filter((f) => f.endsWith(".css"))
      .map((f) => ({
        name: f,
        content: fs.readFileSync(path.join(stylesDir, f), "utf8"),
      }));

    expect(allCssFiles.length).toBeGreaterThanOrEqual(expectedCssFiles.length);

    expect(indexHtml).not.toMatch(/https?:\/\//i);
    for (const { name, content } of allCssFiles) {
      expect(content, `${name} contains external URL`).not.toMatch(
        /https?:\/\//i,
      );
      expect(content, `${name} contains destructive 0.01ms hack`).not.toMatch(
        /0\.01ms\s*!important/i,
      );
    }
  });

  it("agents_md_and_tsconfig_enforce_mwg_es2023_policy", () => {
    const agentsPath = path.join(REPO_ROOT, "AGENTS.md");
    expect(fs.existsSync(agentsPath)).toBe(true);
    const agentsContent = fs.readFileSync(agentsPath, "utf8");
    expect(agentsContent).toContain("Baseline Widely Available");
    expect(agentsContent).toContain("ES2023");

    const tsconfig = JSON.parse(
      fs.readFileSync(path.join(WEB_ROOT, "tsconfig.json"), "utf8"),
    ) as { compilerOptions: { target: string; lib: string[] } };
    expect(tsconfig.compilerOptions.target).toBe("ES2023");
    expect(tsconfig.compilerOptions.lib).toContain("ES2023");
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

  it("dark_blueprint_palette_meets_wcag_aa_and_non_text_1411", () => {
    const surfaces: Array<[string, string]> = [
      ["surface", "#111622"],
      ["elevated", "#171E2E"],
    ];

    const textTokens: Array<[string, string]> = [
      ["--text-primary", "#F1F5F9"],
      ["--text-secondary", "#A3B1C6"],
      ["--text-muted", "#7D8EA8"],
      ["--accent-cpu", "#38BDF8"],
      ["--accent-poly", "#F59E0B"],
      ["--accent-gpu-text", "#C084FC"],
      ["--accent-emerald", "#10B981"],
      ["--accent-rose-text", "#FB7185"],
      ["--accent-colab", "#2DD4BF"],
      ["--accent-neutral", "#94A3B8"],
    ];

    for (const [surfaceName, bg] of surfaces) {
      for (const [tokenName, fg] of textTokens) {
        const ratio = contrastRatio(fg, bg);
        expect(
          ratio,
          `${tokenName} (${fg}) on ${surfaceName} (${bg})`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }

    // Alpha-composited tinted badges over surface (#111622) and elevated (#171E2E)
    const tintedBadges: Array<[string, string, string, number]> = [
      ["badge-cpu", "#38BDF8", "#38BDF8", 0.12],
      ["badge-poly", "#F59E0B", "#F59E0B", 0.12],
      ["badge-gpu", "#C084FC", "#A855F7", 0.13],
      ["badge-emerald", "#10B981", "#10B981", 0.12],
      ["badge-rose", "#FB7185", "#F43F5E", 0.14],
      ["badge-colab", "#2DD4BF", "#2DD4BF", 0.12],
      ["badge-neutral", "#94A3B8", "#94A3B8", 0.12],
    ];

    for (const [surfaceName, baseBg] of surfaces) {
      for (const [label, fg, tintHex, alpha] of tintedBadges) {
        const compositedBg = compositeRgbaOverHex(tintHex, alpha, baseBg);
        const ratio = contrastRatio(fg, compositedBg);
        expect(
          ratio,
          `${label} (${fg}) on tinted ${surfaceName} (${compositedBg})`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }

    // WCAG 1.4.11 Non-text contrast (>= 3.0:1)
    for (const [surfaceName, bg] of surfaces) {
      expect(
        contrastRatio("#64748B", bg),
        `--border-control on ${surfaceName}`,
      ).toBeGreaterThanOrEqual(3.0);
      expect(
        contrastRatio("#38BDF8", bg),
        `--focus-ring on ${surfaceName}`,
      ).toBeGreaterThanOrEqual(3.0);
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
      ["accent-gpu-text on surface", "#E9D5FF", "#0A0A0A"],
      ["accent-emerald on surface", "#34D399", "#0A0A0A"],
      ["accent-rose on surface", "#FB7185", "#0A0A0A"],
      ["accent-rose-text on surface", "#FDA4AF", "#0A0A0A"],
      ["accent-colab on surface", "#5EEAD4", "#0A0A0A"],
      ["accent-neutral on surface", "#CBD5E1", "#0A0A0A"],
      // Elevated (#141414)
      ["text-primary on elevated", "#FFFFFF", "#141414"],
      ["text-secondary on elevated", "#E2E8F0", "#141414"],
      ["text-muted on elevated", "#CBD5E1", "#141414"],
      ["accent-cpu on elevated", "#7DD3FC", "#141414"],
      ["accent-poly on elevated", "#FCD34D", "#141414"],
      ["accent-gpu on elevated", "#D8B4FE", "#141414"],
      ["accent-gpu-text on elevated", "#E9D5FF", "#141414"],
      ["accent-emerald on elevated", "#34D399", "#141414"],
      ["accent-rose-text on elevated", "#FDA4AF", "#141414"],
      ["accent-colab on elevated", "#5EEAD4", "#141414"],
      // HC Badges (#000000)
      ["badge-cpu HC", "#7DD3FC", "#000000"],
      ["badge-poly HC", "#FCD34D", "#000000"],
      ["badge-gpu HC", "#E9D5FF", "#000000"],
      ["badge-emerald HC", "#34D399", "#000000"],
      ["badge-rose HC", "#FDA4AF", "#000000"],
      ["badge-colab HC", "#5EEAD4", "#000000"],
      ["badge-neutral HC", "#CBD5E1", "#000000"],
    ];

    for (const [label, fg, bg] of pairs) {
      const ratio = contrastRatio(fg, bg);
      expect(ratio, `${label} (${fg} on ${bg})`).toBeGreaterThanOrEqual(7.0);
    }

    // Non-text 1.4.11 HC border-subtle over #141414
    const hcBorder = compositeRgbaOverHex("#FFFFFF", 0.35, "#141414");
    expect(contrastRatio(hcBorder, "#141414")).toBeGreaterThanOrEqual(3.0);
  });

  it("css_layer_precedence_keeps_mobile_menu_btn_hidden_on_desktop_and_forced_colors_in_final_layer", () => {
    const stylesDir = path.join(WEB_ROOT, "src/styles");
    const layoutCss = fs.readFileSync(path.join(stylesDir, "layout.css"), "utf8");
    const componentsCss = fs.readFileSync(
      path.join(stylesDir, "components.css"),
      "utf8",
    );
    const utilitiesCss = fs.readFileSync(
      path.join(stylesDir, "utilities.css"),
      "utf8",
    );

    // .topbar-mobile-menu-btn must NOT be in @layer layout (where .btn in @layer components would override display: none)
    expect(layoutCss).not.toContain(".topbar-mobile-menu-btn");
    const btnPos = componentsCss.indexOf(".btn {");
    const mobileBtnPos = componentsCss.indexOf(".topbar-mobile-menu-btn {");
    expect(btnPos).toBeGreaterThan(-1);
    expect(mobileBtnPos).toBeGreaterThan(btnPos);
    expect(componentsCss).toMatch(
      /\.topbar-mobile-menu-btn\s*\{\s*display:\s*none;/,
    );
    expect(componentsCss).toMatch(
      /@media\s*\(max-width:\s*768px\)\s*\{\s*\.topbar-mobile-menu-btn\s*\{\s*display:\s*inline-flex;/,
    );

    // forced-colors: active must reside in @layer utilities so it overrides layout/components/views
    expect(utilitiesCss).toContain("@media (forced-colors: active)");

    // High-contrast aria-pressed emphasis, Studio preflight align-self: start, and arch-pills scroll cue
    expect(componentsCss).toContain('[data-theme="high-contrast"] .btn[aria-pressed="true"]');
    const viewsCss = fs.readFileSync(path.join(stylesDir, "views.css"), "utf8");
    expect(viewsCss).toContain("align-self: start;");
    expect(viewsCss).toContain("background-attachment: local, local, scroll, scroll;");
  });
});

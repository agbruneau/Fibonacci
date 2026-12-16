#!/usr/bin/env node
/**
 * Suite de vérification déterministe du Portail Atlas (architecture/atlas/)
 * et de architecture/presentation/styles.css — 0 dépendance externe, 100 % Node natif.
 *
 * Couvre :
 *  1. atlas_has_zero_cdn_and_valid_mwg_markup
 *  2. atlas_high_contrast_tokens_complete_and_3d_claim_accurate
 *  3. atlas_rejects_cross_origin_and_null_theme_sync (Review Focus #3)
 */

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const REPO_ROOT = path.resolve(__dirname, "..", "..");

const PATHS = {
  indexHtml: path.join(REPO_ROOT, "architecture", "atlas", "index.html"),
  atlasCss: path.join(REPO_ROOT, "architecture", "atlas", "styles.css"),
  atlasJs: path.join(REPO_ROOT, "architecture", "atlas", "app.js"),
  atlasReadme: path.join(REPO_ROOT, "architecture", "atlas", "README.md"),
  manifestDataJs: path.join(REPO_ROOT, "architecture", "atlas", "manifest-data.js"),
  presentationCss: path.join(REPO_ROOT, "architecture", "presentation", "styles.css"),
};

function readUtf8(filePath) {
  return fs.readFileSync(filePath, "utf8");
}

function hexToRgb(hex) {
  const clean = hex.replace(/^#/, "").trim();
  assert.match(clean, /^[0-9a-fA-F]{6}$/, `Couleur hex invalide: ${hex}`);
  return [
    parseInt(clean.slice(0, 2), 16),
    parseInt(clean.slice(2, 4), 16),
    parseInt(clean.slice(4, 6), 16),
  ];
}

function relativeLuminance(hex) {
  const [r, g, b] = hexToRgb(hex).map((channel) => {
    const s = channel / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrastRatio(fgHex, bgHex) {
  const l1 = relativeLuminance(fgHex);
  const l2 = relativeLuminance(bgHex);
  const lighter = Math.max(l1, l2);
  const darker = Math.min(l1, l2);
  return (lighter + 0.05) / (darker + 0.05);
}

function extractCssBlock(css, selectorRegex) {
  const match = css.match(selectorRegex);
  assert.ok(match, `Bloc CSS introuvable pour ${selectorRegex}`);
  const startIdx = match.index + match[0].length;
  let depth = 1;
  let i = startIdx;
  while (i < css.length && depth > 0) {
    if (css[i] === "{") depth += 1;
    else if (css[i] === "}") depth -= 1;
    i += 1;
  }
  assert.equal(depth, 0, `Accolades non fermées pour ${selectorRegex}`);
  return css.slice(startIdx, i - 1);
}

function parseCustomProps(block) {
  const map = new Map();
  const re = /(--[a-zA-Z0-9-]+)\s*:\s*([^;]+);/g;
  let m;
  while ((m = re.exec(block)) !== null) {
    map.set(m[1], m[2].trim());
  }
  return map;
}

/* ============================================================================
 * 1. atlas_has_zero_cdn_and_valid_mwg_markup
 * ============================================================================ */
function atlas_has_zero_cdn_and_valid_mwg_markup() {
  const indexHtml = readUtf8(PATHS.indexHtml);
  const atlasCss = readUtf8(PATHS.atlasCss);
  const atlasJs = readUtf8(PATHS.atlasJs);
  const presentationCss = readUtf8(PATHS.presentationCss);

  // 0 CDN / 0 requête externe (aucune URL http(s)://)
  for (const [label, content] of [
    ["architecture/atlas/index.html", indexHtml],
    ["architecture/atlas/styles.css", atlasCss],
    ["architecture/atlas/app.js", atlasJs],
    ["architecture/presentation/styles.css", presentationCss],
  ]) {
    assert.doesNotMatch(
      content,
      /https?:\/\//i,
      `${label} ne doit contenir aucune URL externe http(s):// (0 CDN)`,
    );
  }

  // index.html : primitives Modern Web Guidance
  assert.match(
    indexHtml,
    /<meta\s+name="color-scheme"\s+content="dark light"\s*\/?>/i,
    "index.html doit déclarer <meta name=\"color-scheme\" content=\"dark light\">",
  );
  assert.match(
    indexHtml,
    /<search\b[^>]*class="[^"]*sidebar-search-wrap[^"]*"/i,
    "index.html doit envelopper le filtre dans un landmark <search>",
  );
  assert.match(
    indexHtml,
    /<table\s+class="health-table"[\s\S]*?<caption\b/i,
    "index.html doit fournir un <caption> dans .health-table",
  );
  assert.match(
    indexHtml,
    /<div\s+class="table-wrap"[^>]*tabindex="0"[^>]*role="region"/i,
    "index.html doit rendre .table-wrap focusable (tabindex=\"0\" role=\"region\")",
  );
  assert.match(
    indexHtml,
    /<progress\b[^>]*aria-label="Chargement de l'artefact"/i,
    "index.html doit utiliser <progress aria-label=\"Chargement de l'artefact\">",
  );
  assert.doesNotMatch(
    indexHtml,
    /class="spinner"/i,
    "index.html ne doit plus contenir l'ancien <span class=\"spinner\">",
  );
  assert.doesNotMatch(
    indexHtml,
    /id="viewer-loading"[^>]*aria-live="polite"/i,
    "#viewer-loading ne doit plus utiliser aria-live=\"polite\" sur un spinner",
  );
  assert.match(
    indexHtml,
    /id="btn-embed-sidebar-toggle"/i,
    "index.html doit exposer un bouton #btn-embed-sidebar-toggle discret pour le mode ?embed=1",
  );
  assert.match(
    indexHtml,
    /id="viewer-frame"[\s\S]*?allow="fullscreen;\s*clipboard-write"/i,
    "#viewer-frame doit déclarer allow=\"fullscreen; clipboard-write\"",
  );

  // atlas/styles.css : Black Dark Blueprint & MWG
  const rootBlock = extractCssBlock(atlasCss, /:root\s*\{/);
  const rootProps = parseCustomProps(rootBlock);
  assert.equal(rootProps.get("--bg-void"), "#05070B");
  assert.equal(rootProps.get("--bg-canvas"), "#090C12");
  assert.equal(rootProps.get("--bg-surface"), "#111622");
  assert.equal(rootProps.get("--bg-elevated"), "#171E2E");
  assert.equal(rootProps.get("--accent-gpu-text"), "#C084FC");
  assert.equal(rootProps.get("--accent-rose-text"), "#FB7185");
  assert.equal(rootProps.get("--accent-colab"), "#2DD4BF");
  assert.ok(rootProps.has("--bp-hairline"), "--bp-hairline doit être défini dans :root");
  assert.ok(rootProps.has("--bp-grid-minor"), "--bp-grid-minor doit être défini dans :root");
  assert.ok(rootProps.has("--bp-grid-major"), "--bp-grid-major doit être défini dans :root");
  assert.ok(rootProps.has("--border-control"), "--border-control doit être défini dans :root");
  assert.match(rootBlock, /color-scheme\s*:\s*dark\s*;/, ":root doit définir color-scheme: dark;");

  const lightBlock = extractCssBlock(atlasCss, /\[data-theme="light"\]\s*\{/);
  assert.match(lightBlock, /color-scheme\s*:\s*light\s*;/, "[data-theme=\"light\"] doit définir color-scheme: light;");

  assert.match(
    atlasCss,
    /clip-path\s*:\s*inset\(50%\)/,
    "atlas/styles.css doit moderniser .sr-only avec clip-path: inset(50%)",
  );
  assert.doesNotMatch(
    atlasCss,
    /clip\s*:\s*rect\(0,\s*0,\s*0,\s*0\)/,
    "atlas/styles.css ne doit plus contenir clip: rect(0, 0, 0, 0)",
  );
  assert.match(atlasCss, /100dvh/, "atlas/styles.css doit utiliser dvh");
  assert.doesNotMatch(
    atlasCss,
    /\b(?:100|85)vh\b/,
    "atlas/styles.css ne doit plus conserver 100vh/85vh",
  );
  assert.match(
    atlasCss,
    /@media\s*\(\s*forced-colors\s*:\s*active\s*\)/,
    "atlas/styles.css doit inclure @media (forced-colors: active)",
  );
  assert.match(
    atlasCss,
    /scrollbar-color\s*:/,
    "atlas/styles.css doit configurer scrollbar-color",
  );
  assert.match(
    atlasCss,
    /@supports\s+not\s*\(\s*scrollbar-color\s*:\s*auto\s*\)/,
    "atlas/styles.css doit fournir un fallback @supports not (scrollbar-color: auto)",
  );
  assert.doesNotMatch(
    atlasCss,
    /scrollbar-width\s*:\s*thin/,
    "atlas/styles.css ne doit pas utiliser scrollbar-width: thin",
  );
  assert.match(
    atlasCss,
    /@media\s*\(\s*prefers-reduced-motion\s*:\s*no-preference\s*\)/,
    "atlas/styles.css doit utiliser @media (prefers-reduced-motion: no-preference)",
  );
  assert.doesNotMatch(
    atlasCss,
    /0\.01ms\s*!important/,
    "atlas/styles.css ne doit plus contenir le hack destructeur 0.01ms !important",
  );
  assert.doesNotMatch(
    presentationCss,
    /0\.01ms\s*!important/,
    "presentation/styles.css ne doit plus contenir le hack destructeur 0.01ms !important",
  );
  assert.match(
    atlasCss,
    /\[data-embed="true"\]\s+\.topbar[\s\S]*?display\s*:\s*none\s*;/,
    "atlas/styles.css doit masquer .topbar sous [data-embed=\"true\"]",
  );
  assert.match(
    atlasCss,
    /\.overview-view[\s\S]*?--bp-grid-minor/,
    "atlas/styles.css doit appliquer la grille blueprint subtile sur .overview-view",
  );
  assert.match(
    atlasCss,
    /\[data-theme="high-contrast"\]\s+\.overview-view[\s\S]*?background-image\s*:\s*none\s*;/,
    "atlas/styles.css doit désactiver la grille blueprint sous [data-theme=\"high-contrast\"]",
  );
  const pillarCardBlock = extractCssBlock(atlasCss, /\.pillar-card\s*\{/);
  assert.match(
    pillarCardBlock,
    /min-width\s*:\s*0\s*;/,
    ".pillar-card doit déclarer min-width: 0 pour éviter tout débordement dans la grille 5 colonnes",
  );
  const pillarHeadBlock = extractCssBlock(atlasCss, /\.pillar-head\s*\{/);
  assert.match(
    pillarHeadBlock,
    /flex-wrap\s*:\s*wrap\s*;/,
    ".pillar-head doit déclarer flex-wrap: wrap pour éviter le rognage des pilules longues (ex. FibPolyglotte/)",
  );
  const embedToggleBlock = extractCssBlock(atlasCss, /\.embed-sidebar-toggle\s*\{/);
  assert.doesNotMatch(
    embedToggleBlock,
    /position\s*:\s*(?:absolute|fixed)/,
    "#btn-embed-sidebar-toggle ne doit pas être en position absolute/fixed superposé au contenu",
  );
  const embedDockBlock = extractCssBlock(atlasCss, /\[data-embed="true"\]\s+\.embed-dock\s*\{/);
  assert.match(
    embedDockBlock,
    /display\s*:\s*flex\s*;/,
    ".embed-dock doit placer #btn-embed-sidebar-toggle dans le flux sous [data-embed=\"true\"]",
  );

  // atlas/app.js : MWG JS & accessibilité
  assert.match(atlasJs, /\.replaceChildren\(/, "app.js doit utiliser replaceChildren()");
  assert.doesNotMatch(
    atlasJs,
    /\.textContent\s*=\s*""[\s\S]{0,400}\.appendChild\(/,
    "app.js ne doit plus vider via .textContent = \"\" suivi de boucles .appendChild()",
  );
  assert.match(atlasJs, /event\.isComposing/, "app.js doit ignorer les événements clavier IME (event.isComposing)");
  assert.match(atlasJs, /250/, "app.js doit appliquer un debounce 250 ms sur searchStatus");
  assert.match(atlasJs, /\.inert\s*=/, "app.js doit appliquer inert sur <main> en tiroir mobile <= 860px");
  assert.match(atlasJs, /createEl\("th"/, "app.js doit générer des <th scope=\"row\"> dans la table diagnostics");
  assert.match(atlasJs, /\.scope\s*=\s*"row"/, "app.js doit poser scope=\"row\" sur les en-têtes de ligne");
  assert.match(
    atlasJs,
    /meta\[name="color-scheme"\]/,
    "app.js doit synchroniser <meta name=\"color-scheme\"> dans applyTheme",
  );
  assert.match(
    atlasJs,
    /addEventListener\(\s*"storage"/,
    "app.js doit écouter l'événement window storage pour synchroniser le thème",
  );
  assert.doesNotMatch(
    atlasJs,
    /themeToggleLabel\.textContent\s*=/,
    "app.js ne doit pas alterner le libellé d'un bouton avec aria-pressed (#btn-theme-toggle)",
  );
  assert.doesNotMatch(
    atlasJs,
    /fullscreenLabel\.textContent\s*=/,
    "app.js ne doit pas alterner le libellé d'un bouton avec aria-pressed (#btn-fullscreen)",
  );
}

/* ============================================================================
 * 2. atlas_high_contrast_tokens_complete_and_3d_claim_accurate
 * ============================================================================ */
function atlas_high_contrast_tokens_complete_and_3d_claim_accurate() {
  const atlasCss = readUtf8(PATHS.atlasCss);
  const presentationCss = readUtf8(PATHS.presentationCss);
  const indexHtml = readUtf8(PATHS.indexHtml);
  const atlasJs = readUtf8(PATHS.atlasJs);
  const atlasReadme = readUtf8(PATHS.atlasReadme);

  // Vérification complète des jetons Black Dark + HC AAA sur atlas/styles.css et presentation/styles.css
  for (const [label, css] of [
    ["architecture/atlas/styles.css", atlasCss],
    ["architecture/presentation/styles.css", presentationCss],
  ]) {
    const rootBlock = extractCssBlock(css, /:root\s*\{/);
    const rootProps = parseCustomProps(rootBlock);
    assert.match(rootBlock, /color-scheme\s*:\s*dark\s*;/, `${label}: :root doit déclarer color-scheme: dark;`);
    assert.equal(rootProps.get("--accent-gpu-text"), "#C084FC", `${label}: --accent-gpu-text attendu #C084FC`);
    assert.equal(rootProps.get("--accent-rose-text"), "#FB7185", `${label}: --accent-rose-text attendu #FB7185`);
    assert.equal(rootProps.get("--accent-colab"), "#2DD4BF", `${label}: --accent-colab attendu #2DD4BF`);
    assert.ok(rootProps.has("--bp-hairline"), `${label}: --bp-hairline requis dans :root`);

    // Vérification mathématique AA dark mode (>= 4.5:1) sur #111622 et #171E2E
    for (const bg of ["#111622", "#171E2E"]) {
      for (const token of ["--text-primary", "--text-secondary", "--text-muted", "--accent-cpu", "--accent-poly", "--accent-gpu-text", "--accent-emerald", "--accent-rose-text", "--accent-colab", "--accent-neutral"]) {
        const val = rootProps.get(token);
        assert.ok(val, `${label}: token ${token} manquant dans :root`);
        const ratio = contrastRatio(val, bg);
        assert.ok(ratio >= 4.5, `${label}: ${token} (${val}) sur ${bg} = ${ratio.toFixed(2)}:1 (< 4.5:1 AA)`);
      }
      const borderCtrl = rootProps.get("--border-control");
      assert.ok(borderCtrl, `${label}: --border-control manquant`);
      assert.ok(
        contrastRatio(borderCtrl, bg) >= 3.0,
        `${label}: --border-control (${borderCtrl}) sur ${bg} < 3.0:1 (WCAG 1.4.11)`,
      );
    }

    // Bloc [data-theme="high-contrast"] AAA complet
    const hcBlock = extractCssBlock(css, /\[data-theme="high-contrast"\]\s*\{/);
    const hcProps = parseCustomProps(hcBlock);
    assert.equal(hcProps.get("--bg-void"), "#000000", `${label} HC: --bg-void`);
    assert.equal(hcProps.get("--bg-canvas"), "#000000", `${label} HC: --bg-canvas`);
    assert.equal(hcProps.get("--bg-surface"), "#0A0A0A", `${label} HC: --bg-surface`);
    assert.equal(hcProps.get("--bg-elevated"), "#141414", `${label} HC: --bg-elevated`);
    assert.equal(hcProps.get("--hero-gradient"), "none", `${label} HC: --hero-gradient: none requis`);

    for (const softName of [
      "--accent-cpu-soft",
      "--accent-poly-soft",
      "--accent-gpu-soft",
      "--accent-emerald-soft",
      "--accent-rose-soft",
      "--accent-colab-soft",
      "--accent-neutral-soft",
    ]) {
      assert.ok(hcProps.has(softName), `${label} HC: ${softName} manquant`);
    }

    // Vérification mathématique AAA (>= 7.0:1) sur --bg-elevated (#141414) et badges #000000
    for (const token of [
      "--text-primary",
      "--text-secondary",
      "--text-muted",
      "--accent-cpu",
      "--accent-poly",
      "--accent-gpu-text",
      "--accent-emerald",
      "--accent-rose-text",
      "--accent-colab",
      "--accent-neutral",
    ]) {
      const val = hcProps.get(token);
      assert.ok(val, `${label} HC: ${token} manquant`);
      const ratioElevated = contrastRatio(val, "#141414");
      const ratioBlack = contrastRatio(val, "#000000");
      assert.ok(
        ratioElevated >= 7.0,
        `${label} HC: ${token} (${val}) sur #141414 = ${ratioElevated.toFixed(2)}:1 (< 7.0:1 AAA)`,
      );
      assert.ok(
        ratioBlack >= 7.0,
        `${label} HC: ${token} (${val}) sur #000000 = ${ratioBlack.toFixed(2)}:1 (< 7.0:1 AAA)`,
      );
    }
  }

  // Surcharge .viewer-loading & badges #000000 en HC dans atlas/styles.css
  assert.match(
    atlasCss,
    /\[data-theme="high-contrast"\]\s+\.viewer-loading\s*\{/,
    "atlas/styles.css doit styler [data-theme=\"high-contrast\"] .viewer-loading",
  );
  assert.match(
    atlasCss,
    /\[data-theme="high-contrast"\]\s+\.pill[\s\S]*?background\s*:\s*#000000\s*;/,
    "atlas/styles.css doit imposer des badges HC sur fond #000000",
  );

  // Allégation 3D corrigée dans index.html, app.js et README.md
  assert.doesNotMatch(
    indexHtml,
    /cartes stellaires radiales et vues 3D/i,
    "index.html ne doit plus attribuer les vues 3D aux 6 diagnostics indifféremment",
  );
  assert.match(
    indexHtml,
    /analysis-root-ts\.html/i,
    "index.html doit préciser que la 3D Three.js est propre à analysis-root-ts.html",
  );
  assert.match(
    indexHtml,
    /5 diagnostics Go/i,
    "index.html doit préciser les 5 diagnostics Go autonomes",
  );
  assert.match(
    indexHtml,
    /Atlas 2D/i,
    "index.html doit préciser que les 5 diagnostics Go fournissent l'Atlas 2D",
  );

  assert.doesNotMatch(
    atlasJs,
    /Graphe · étoile · 3D/,
    "app.js ne doit plus afficher 'Graphe · étoile · 3D' pour les 6 diagnostics",
  );
  assert.match(
    atlasJs,
    /1 TS \(3D Three\.js\) · 5 Go \(Atlas 2D\)/i,
    "app.js doit distinguer 1 TS (3D Three.js) et 5 Go (Atlas 2D) dans la carte KPI",
  );

  assert.doesNotMatch(
    atlasReadme,
    /cartes stellaires radiales et vues 3D/i,
    "README.md ne doit plus attribuer les vues 3D aux 6 diagnostics indifféremment",
  );
  assert.match(
    atlasReadme,
    /analysis-root-ts\.html[\s\S]{0,120}5 diagnostics Go/i,
    "README.md doit préciser que seul analysis-root-ts.html a Three.js 3D et les 5 Go l'Atlas 2D",
  );
  assert.match(
    atlasReadme,
    /analysis-root-ts\.html[\s\S]{0,120}Atlas 2D/i,
    "README.md doit préciser que les 5 diagnostics Go utilisent l'Atlas 2D",
  );
}

/* ============================================================================
 * 3. atlas_rejects_cross_origin_and_null_theme_sync (Review Focus #3)
 * ============================================================================ */
function createMockElement(tagName, id = "") {
  const attrs = new Map();
  const classSet = new Set();
  const listeners = new Map();
  const el = {
    tagName: String(tagName || "DIV").toUpperCase(),
    id,
    className: "",
    textContent: "",
    value: "",
    href: "",
    src: "about:blank",
    title: "",
    type: "",
    target: "",
    rel: "",
    scope: "",
    disabled: false,
    inert: false,
    dataset: {},
    children: [],
    classList: {
      add(...names) {
        names.forEach((n) => classSet.add(n));
        el.className = Array.from(classSet).join(" ");
      },
      remove(...names) {
        names.forEach((n) => classSet.delete(n));
        el.className = Array.from(classSet).join(" ");
      },
      toggle(name, force) {
        if (force === undefined) {
          if (classSet.has(name)) classSet.delete(name);
          else classSet.add(name);
        } else if (force) {
          classSet.add(name);
        } else {
          classSet.delete(name);
        }
        el.className = Array.from(classSet).join(" ");
      },
      contains(name) {
        return classSet.has(name);
      },
    },
    setAttribute(name, value) {
      attrs.set(name, String(value));
      if (name === "src") el.src = String(value);
      if (name === "href") el.href = String(value);
      if (name === "content") el.content = String(value);
    },
    getAttribute(name) {
      if (name === "src") return el.src;
      if (name === "href") return el.href;
      return attrs.has(name) ? attrs.get(name) : null;
    },
    removeAttribute(name) {
      attrs.delete(name);
    },
    append(...nodes) {
      el.children.push(...nodes);
    },
    appendChild(node) {
      el.children.push(node);
      return node;
    },
    replaceChildren(...nodes) {
      el.children = [...nodes];
    },
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    dispatchEvent(type, event) {
      const fns = listeners.get(type) || [];
      fns.forEach((fn) => fn(event));
    },
    querySelectorAll(selector) {
      if (selector === ".nav-item") {
        const result = [];
        const walk = (node) => {
          if (!node || !Array.isArray(node.children)) return;
          for (const child of node.children) {
            if (typeof child.className === "string" && child.className.split(/\s+/).includes("nav-item")) {
              result.push(child);
            }
            walk(child);
          }
        };
        walk(el);
        return result;
      }
      return [];
    },
    focus() {},
    select() {},
  };
  return el;
}

function bootAtlasSandbox({ href, protocol, origin, search, storedTheme = null, useOriginApi = false, narrowViewport = false }) {
  const manifestCode = readUtf8(PATHS.manifestDataJs);
  const appCode = readUtf8(PATHS.atlasJs);

  const elementsById = new Map();
  const knownIds = [
    "app-shell",
    "sidebar",
    "sidebar-backdrop",
    "btn-toggle-sidebar",
    "btn-embed-sidebar-toggle",
    "btn-brand-home",
    "btn-top-overview",
    "btn-theme-toggle",
    "icon-theme-sun",
    "icon-theme-moon",
    "theme-toggle-label",
    "brand-title",
    "meta-revision",
    "meta-date",
    "hero-revision",
    "diagrams-rev",
    "overview-heading",
    "diagrams-section-badge",
    "diagnostics-section-badge",
    "sidebar-health-summary",
    "search-input",
    "btn-search-clear",
    "search-kbd",
    "search-status",
    "nav-overview",
    "nav-group-diagrams",
    "nav-group-diagnostics",
    "nav-count-diagrams",
    "nav-count-diagnostics",
    "nav-list-diagrams",
    "nav-list-diagnostics",
    "nav-empty",
    "main-content",
    "error-banner",
    "overview-view",
    "kpi-grid",
    "pillars-grid",
    "diagrams-grid",
    "diagnostics-tbody",
    "diagnostics-tfoot",
    "sad-grid",
    "sad-sandbox-note",
    "viewer-view",
    "btn-viewer-back",
    "viewer-category",
    "viewer-title",
    "viewer-badges",
    "btn-prev-doc",
    "btn-next-doc",
    "btn-toggle-details",
    "viewer-details",
    "viewer-description",
    "viewer-highlights",
    "link-open-tab",
    "btn-fullscreen",
    "icon-fs-enter",
    "icon-fs-exit",
    "fullscreen-label",
    "viewer-loading",
    "viewer-frame",
  ];
  for (const id of knownIds) {
    elementsById.set(id, createMockElement("DIV", id));
  }

  const postedToViewer = [];
  const viewerFrame = elementsById.get("viewer-frame");
  viewerFrame.contentWindow = {
    location: { pathname: "" },
    postMessage(msg, targetOrigin) {
      postedToViewer.push({ msg: JSON.parse(JSON.stringify(msg)), targetOrigin });
    },
  };

  const metaColorScheme = createMockElement("META");
  metaColorScheme.setAttribute("name", "color-scheme");
  metaColorScheme.setAttribute("content", "dark light");

  const storageMap = new Map();
  if (storedTheme !== null) {
    storageMap.set("fibonacci-atlas-theme", storedTheme);
  }

  const windowListeners = new Map();
  const documentListeners = new Map();
  const documentElement = createMockElement("HTML");
  documentElement.dataset.theme = "dark";

  const mockDocument = {
    title: "Atlas",
    documentElement,
    fullscreenElement: null,
    activeElement: null,
    getElementById(id) {
      return elementsById.get(id) || null;
    },
    createElement(tag) {
      return createMockElement(tag);
    },
    querySelector(sel) {
      if (sel === 'meta[name="color-scheme"]') {
        return metaColorScheme;
      }
      return null;
    },
    addEventListener(type, fn) {
      if (!documentListeners.has(type)) documentListeners.set(type, []);
      documentListeners.get(type).push(fn);
    },
    dispatchEvent(type, event) {
      const fns = documentListeners.get(type) || [];
      fns.forEach((fn) => fn(event));
    },
    exitFullscreen() {
      return Promise.resolve();
    },
  };

  let originFromCalls = 0;
  const mockOriginApi = useOriginApi
    ? {
        from(value) {
          originFromCalls += 1;
          const parsed = new URL(value);
          return {
            _origin: parsed.origin,
            isSameOrigin(other) {
              return parsed.origin !== "null" && parsed.origin === other._origin;
            },
          };
        },
      }
    : undefined;

  const mockWindow = {
    location: { href, protocol, origin, search },
    localStorage: {
      getItem(k) {
        return storageMap.has(k) ? storageMap.get(k) : null;
      },
      setItem(k, v) {
        storageMap.set(k, String(v));
      },
    },
    history: {
      replaceState() {},
      pushState() {},
    },
    navigator: {},
    matchMedia(query) {
      return {
        matches: narrowViewport && query === "(max-width: 860px)",
        addEventListener() {},
      };
    },
    setTimeout(fn) {
      fn();
      return 1;
    },
    clearTimeout() {},
    addEventListener(type, fn) {
      if (!windowListeners.has(type)) windowListeners.set(type, []);
      windowListeners.get(type).push(fn);
    },
    dispatchWindowEvent(type, evt) {
      const fns = windowListeners.get(type) || [];
      fns.forEach((fn) => fn(evt));
    },
    URL,
    URLSearchParams,
    document: mockDocument,
  };
  mockWindow.window = mockWindow;

  const sandbox = {
    window: mockWindow,
    document: mockDocument,
    URL,
    URLSearchParams,
    navigator: mockWindow.navigator,
    console,
    Map,
    Set,
    Array,
    String,
    Boolean,
    Object,
    Origin: mockOriginApi,
  };

  vm.createContext(sandbox);
  vm.runInContext(manifestCode, sandbox, { filename: "manifest-data.js" });
  vm.runInContext(appCode, sandbox, { filename: "app.js" });

  return {
    sandbox,
    window: mockWindow,
    document: mockDocument,
    elementsById,
    metaColorScheme,
    postedToViewer,
    getOriginFromCalls: () => originFromCalls,
  };
}

function atlas_rejects_cross_origin_and_null_theme_sync() {
  // Contexte A : HTTP même origine avec ?embed=1&theme=dark (fallback new URL)
  const httpEnv = bootAtlasSandbox({
    href: "http://127.0.0.1:8765/architecture-docs/index.html?embed=1&theme=dark",
    protocol: "http:",
    origin: "http://127.0.0.1:8765",
    search: "?embed=1&theme=dark",
    useOriginApi: false,
  });

  assert.equal(httpEnv.document.documentElement.dataset.embed, "true");
  assert.equal(httpEnv.document.documentElement.dataset.theme, "dark");
  assert.equal(
    httpEnv.elementsById.get("app-shell").dataset.sidebar,
    "collapsed",
    "En mode ?embed=1, la sidebar doit être repliée par défaut",
  );
  assert.equal(httpEnv.metaColorScheme.getAttribute("content"), "dark");

  // Rejet strict des origines hostiles, null, vides, file:// ou port différent
  const rejectedOrigins = [
    "https://evil.example",
    "null",
    "",
    "file://",
    "http://127.0.0.1:9999",
    "http://localhost:8765",
  ];
  for (const badOrigin of rejectedOrigins) {
    httpEnv.window.dispatchWindowEvent("message", {
      origin: badOrigin,
      data: {
        type: "fibonacci:theme-sync",
        version: 1,
        theme: "high-contrast",
        contrast: "high",
      },
    });
    assert.equal(
      httpEnv.document.documentElement.dataset.theme,
      "dark",
      `Le message provenant de l'origine '${badOrigin}' doit être rejeté`,
    );
  }
  assert.equal(httpEnv.postedToViewer.length, 0, "Aucun relais iframe après messages rejetés");

  // Acceptation stricte même origine -> bascule high-contrast + mise à jour meta color-scheme
  httpEnv.window.dispatchWindowEvent("message", {
    origin: "http://127.0.0.1:8765",
    data: {
      type: "fibonacci:theme-sync",
      version: 1,
      theme: "high-contrast",
      contrast: "high",
    },
  });
  assert.equal(httpEnv.document.documentElement.dataset.theme, "high-contrast");
  assert.equal(httpEnv.metaColorScheme.getAttribute("content"), "dark");

  // Ouverture d'un diagramme dans le lecteur : propagation ?theme=dark&contrast=high&present=1
  const sidebarEl = httpEnv.elementsById.get("sidebar");
  sidebarEl.dispatchEvent("click", {
    target: {
      closest(sel) {
        return sel === "[data-doc-id]" ? { dataset: { docId: "architecture" } } : null;
      },
    },
  });
  const viewerFrame = httpEnv.elementsById.get("viewer-frame");
  assert.equal(
    viewerFrame.src,
    "artifacts/fibonacci-architecture.html?theme=dark&contrast=high&present=1",
    "Un diagramme Archify doit recevoir ?theme=dark&contrast=high&present=1 (jamais theme=high-contrast ni embed=1)",
  );

  // Relais postMessage vers #viewer-frame sans rechargement sur nouveau theme-sync même origine
  httpEnv.postedToViewer.length = 0;
  httpEnv.window.dispatchWindowEvent("message", {
    origin: "http://127.0.0.1:8765",
    data: {
      type: "fibonacci:theme-sync",
      version: 1,
      theme: "dark",
      contrast: "normal",
    },
  });
  assert.equal(httpEnv.document.documentElement.dataset.theme, "dark");
  assert.equal(httpEnv.postedToViewer.length, 1, "Le changement de thème doit être relayé à #viewer-frame");
  assert.equal(httpEnv.postedToViewer[0].targetOrigin, "http://127.0.0.1:8765", "postMessage ne doit jamais cibler '*'");
  assert.deepEqual(httpEnv.postedToViewer[0].msg, {
    type: "fibonacci:theme-sync",
    version: 1,
    theme: "dark",
    contrast: "normal",
    present: true,
  });

  // Ouverture d'un diagnostic Go standalone : sans &present=1
  sidebarEl.dispatchEvent("click", {
    target: {
      closest(sel) {
        return sel === "[data-doc-id]" ? { dataset: { docId: "cockpit-go" } } : null;
      },
    },
  });
  assert.equal(
    viewerFrame.src,
    "artifacts/analysis-cockpit-go.html?theme=dark&contrast=normal",
    "Un diagnostic Go standalone doit recevoir ?theme=dark&contrast=normal sans &present=1",
  );

  // Ouverture du diagnostic Go FibCPUGPU standalone : sans &present=1
  sidebarEl.dispatchEvent("click", {
    target: {
      closest(sel) {
        return sel === "[data-doc-id]" ? { dataset: { docId: "fibcpugpu-go" } } : null;
      },
    },
  });
  assert.equal(
    viewerFrame.src,
    "artifacts/analysis-fibcpugpu-go.html?theme=dark&contrast=normal",
    "analysis-fibcpugpu-go.html doit recevoir ?theme=dark&contrast=normal sans &present=1",
  );

  // Ouverture du diagnostic hybride TS (root-ts) : avec &present=1
  sidebarEl.dispatchEvent("click", {
    target: {
      closest(sel) {
        return sel === "[data-doc-id]" ? { dataset: { docId: "root-ts" } } : null;
      },
    },
  });
  assert.equal(
    viewerFrame.src,
    "artifacts/analysis-root-ts.html?theme=dark&contrast=normal&present=1",
    "analysis-root-ts.html doit recevoir ?theme=dark&contrast=normal&present=1",
  );

  // Vérification <th scope="row"> et noms uniques sur les boutons d'action (6 diagnostics)
  const tbody = httpEnv.elementsById.get("diagnostics-tbody");
  assert.equal(tbody.children.length, 6);
  assert.equal(tbody.children[0].children[0].tagName, "TH");
  assert.equal(tbody.children[0].children[0].scope, "row");
  const exploreLabels = tbody.children.map((tr) => tr.children[9].children[0].getAttribute("aria-label"));
  assert.equal(new Set(exploreLabels).size, 6, "Chaque bouton Explorer doit avoir un aria-label unique");
  assert.equal(httpEnv.elementsById.get("pillars-grid").children.length, 6, "Topologie doit afficher 6 piliers");

  // Sync window storage
  httpEnv.window.dispatchWindowEvent("storage", {
    key: "fibonacci-atlas-theme",
    newValue: "high-contrast",
  });
  assert.equal(httpEnv.document.documentElement.dataset.theme, "high-contrast");

  // Garde IME event.isComposing sur keydown '/'
  httpEnv.elementsById.get("app-shell").dataset.sidebar = "collapsed";
  let prevented = false;
  httpEnv.document.dispatchEvent("keydown", {
    key: "/",
    isComposing: true,
    target: { tagName: "BODY" },
    preventDefault() {
      prevented = true;
    },
  });
  assert.equal(prevented, false, "keydown avec event.isComposing=true doit être ignoré");

  // Tiroir mobile <= 860px : inert sur <main> à l'ouverture et retrait à la fermeture
  const mobileEnv = bootAtlasSandbox({
    href: "http://127.0.0.1:8765/architecture-docs/index.html",
    protocol: "http:",
    origin: "http://127.0.0.1:8765",
    search: "",
    narrowViewport: true,
  });
  assert.equal(mobileEnv.elementsById.get("main-content").inert, false);
  mobileEnv.elementsById.get("btn-toggle-sidebar").dispatchEvent("click", {});
  assert.equal(mobileEnv.elementsById.get("main-content").inert, true, "<main> doit être inert quand le tiroir mobile <= 860px est ouvert");
  mobileEnv.elementsById.get("sidebar-backdrop").dispatchEvent("click", {});
  assert.equal(mobileEnv.elementsById.get("main-content").inert, false, "<main> ne doit plus être inert après fermeture du tiroir mobile");

  // Vérification du chemin Origin.from() lorsqu'il est disponible
  const originApiEnv = bootAtlasSandbox({
    href: "http://127.0.0.1:8765/architecture-docs/index.html?theme=dark",
    protocol: "http:",
    origin: "http://127.0.0.1:8765",
    search: "?theme=dark",
    useOriginApi: true,
  });
  originApiEnv.window.dispatchWindowEvent("message", {
    origin: "https://evil.example",
    data: { type: "fibonacci:theme-sync", version: 1, theme: "high-contrast", contrast: "high" },
  });
  assert.equal(originApiEnv.document.documentElement.dataset.theme, "dark");
  assert.ok(originApiEnv.getOriginFromCalls() >= 2, "isSameOrigin doit privilégier Origin.from() quand présent");

  originApiEnv.window.dispatchWindowEvent("message", {
    origin: "http://127.0.0.1:8765",
    data: { type: "fibonacci:theme-sync", version: 1, theme: "high-contrast", contrast: "high" },
  });
  assert.equal(originApiEnv.document.documentElement.dataset.theme, "high-contrast");

  // Contexte B : ouverture hors ligne file:// + high-contrast en localStorage
  const fileEnv = bootAtlasSandbox({
    href: "file:///workspace/Fibonacci/architecture/atlas/index.html",
    protocol: "file:",
    origin: "null",
    search: "",
    storedTheme: "high-contrast",
    useOriginApi: false,
  });
  assert.equal(
    fileEnv.document.documentElement.dataset.theme,
    "high-contrast",
    "resolveInitialTheme doit restaurer high-contrast depuis localStorage",
  );
  for (const anyOrigin of ["null", "file://", "http://127.0.0.1:8765", ""]) {
    fileEnv.window.dispatchWindowEvent("message", {
      origin: anyOrigin,
      data: { type: "fibonacci:theme-sync", version: 1, theme: "light", contrast: "normal" },
    });
    assert.equal(
      fileEnv.document.documentElement.dataset.theme,
      "high-contrast",
      `Sous file://, postMessage (${anyOrigin}) doit être ignoré sans erreur`,
    );
  }
}

const tests = [
  ["atlas_has_zero_cdn_and_valid_mwg_markup", atlas_has_zero_cdn_and_valid_mwg_markup],
  ["atlas_high_contrast_tokens_complete_and_3d_claim_accurate", atlas_high_contrast_tokens_complete_and_3d_claim_accurate],
  ["atlas_rejects_cross_origin_and_null_theme_sync", atlas_rejects_cross_origin_and_null_theme_sync],
];

let failed = 0;
for (const [name, fn] of tests) {
  try {
    fn();
    console.log(`PASS  ${name}`);
  } catch (err) {
    failed += 1;
    console.error(`FAIL  ${name}\n  ${err && err.message ? err.message : String(err)}`);
  }
}

if (failed > 0) {
  console.error(`\n${failed}/${tests.length} test(s) failed.`);
  process.exit(1);
}
console.log(`\nALL ${tests.length}/${tests.length} Atlas portal checks passed.`);

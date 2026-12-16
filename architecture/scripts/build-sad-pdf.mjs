#!/usr/bin/env node
/**
 * build-sad-pdf.mjs
 *
 * Génère le PDF éditorial du Document d'architecture de solution (SAD) exhaustif
 * à partir de architecture/SAD-architecture-detaillee.md :
 *   1. Substitution des marqueurs <!-- SVG:<key> --> (+ bloc Mermaid associé)
 *      par les 8 diagrammes vectoriels de architecture/presentation/diagrams.js.
 *   2. Conversion typographique de toute notation LaTeX ($...$, $$...$$) en HTML
 *      propre (zéro formule LaTeX brute dans le PDF).
 *   3. Conversion Markdown GFM -> HTML5 via Pandoc (ancres compatibles GitHub).
 *   4. Habillage éditorial A4 haute lisibilité (page de garde, en-têtes/pieds
 *      @page avec pagination Page X / Y, répétition thead, zéro débordement).
 *   5. Rendu PDF via Chrome headless (repli Edge) dans un profil temporaire
 *      isolé (os.tmpdir), nettoyé systématiquement en fin d'exécution.
 *
 * Usage :
 *   node architecture/scripts/build-sad-pdf.mjs
 *   node architecture/scripts/build-sad-pdf.mjs --dry-run --input architecture/README.md
 *   node architecture/scripts/build-sad-pdf.mjs --input <md> --output <pdf> [--keep-html <path>]
 */

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import vm from "node:vm";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const ARCH_DIR = path.resolve(__dirname, "..");
const REPO_ROOT = path.resolve(ARCH_DIR, "..");

const DEFAULT_INPUT = path.join(ARCH_DIR, "SAD-architecture-detaillee.md");
const DEFAULT_OUTPUT = path.join(ARCH_DIR, "SAD-architecture-detaillee.pdf");
const DEFAULT_DIAGRAMS = path.join(ARCH_DIR, "presentation", "diagrams.js");
const GITHUB_BLOB_BASE = "https://github.com/agbruneau/Fibonacci/blob/main";

const FIGURE_CAPTIONS = {
  "monorepo-map":
    "Carte d'architecture globale du monorepo agbruneau/Fibonacci — 4 laboratoires, convergence FIBC v1 + sci O(1), suite consolidée tests/ (13 cibles, ultra 100B), Web Cockpit (21 paquets) et Atlas interactif (11 artefacts, 0 CU)",
  "fibcpu-arch":
    "FibCPU (FibCalc) — Clean Architecture (23 paquets, 48 arêtes), ADR-0017 hybride Fermat + NTT 3×64b 5-smooth jusqu'à 100B, format FIBC v1 256 KiB 4×, 7 fuzzers et garde mécanique arch_test.go",
  "fibpoly-contract":
    "FibPolyglotte (Fib) — Hub contrat CLI FIBC v1 + --exp (549 tests, 77 gardes PERF-*), oracle oracle.fibc (2 001 trames), NTT binaire 10B et 4 îlots isolés",
  "fibgpu-pipeline":
    "FibGPU — Orchestrateur Go zéro dépendance (9 paquets / 9 arêtes, 10 invariants, 5 commandes, 118 tests), protocole JSONL v2 < 2 Ko, Colab durci (3941b4e) et moteurs natifs vérifiés jusqu'à 10B",
  "fibcpugpu-pipeline":
    "FibCPUGPU — Orchestrateur Go zéro dépendance (11 paquets / 12 arêtes / 5 feuilles pures dont internal/fibc, 12 invariants, 9 commandes, 126 tests), IPC JSONL v3 < 2 Ko, moteurs C2–C5 + Piste 2 (100B en 18,55 s) et J5 Colab 4 piliers",
  "cockpit-arch":
    "Web Cockpit (cockpit/) & Atlas interactif — Backend Go 1.26 (21 paquets, 47 REST + 2 SSE = 52 HTTP, 6 invariants AST, 183 tests), SPA React 19 Black Dark Blueprint (7/13 vues, 5 Experts, 18 composants, 125 Vitest) et Atlas 11 artefacts sous os.Root (0 CU)",
  "perf-overview":
    "Plages d'indices vérifiées 1M..100B (vs capacité cible FibGPU 2,227×10¹¹) et parité SHA-256 64/64 consolidée à 10B, 50B et 100B (Core Ultra 9 275HX + RTX 5080, 0 CU)",
  "decision-flow":
    "Arbre de décision architectural à 4 approches — orientation entre FibPolyglotte, FibCPU, FibGPU, FibCPUGPU, la suite consolidée tests/ (13 cibles) et le Web Cockpit + Atlas"
};

/* ============================================================================
 * 1. Arguments CLI & détection des binaires (Pandoc, Chrome / Edge)
 * ========================================================================== */

function parseArgs(argv) {
  const opts = {
    input: DEFAULT_INPUT,
    output: DEFAULT_OUTPUT,
    diagrams: DEFAULT_DIAGRAMS,
    keepHtml: null,
    dryRun: false,
    allowUnmarkedMermaid: false
  };

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--input" && argv[i + 1]) {
      opts.input = path.resolve(argv[++i]);
    } else if (arg === "--output" && argv[i + 1]) {
      opts.output = path.resolve(argv[++i]);
    } else if (arg === "--diagrams" && argv[i + 1]) {
      opts.diagrams = path.resolve(argv[++i]);
    } else if (arg === "--keep-html" && argv[i + 1]) {
      opts.keepHtml = path.resolve(argv[++i]);
    } else if (arg === "--dry-run") {
      opts.dryRun = true;
    } else if (arg === "--allow-unmarked-mermaid") {
      opts.allowUnmarkedMermaid = true;
    } else if (arg === "-h" || arg === "--help") {
      console.log(
        "Usage: node architecture/scripts/build-sad-pdf.mjs " +
          "[--input <md>] [--output <pdf>] [--diagrams <js>] [--keep-html <html>] [--dry-run]"
      );
      process.exit(0);
    } else {
      throw new Error(`Option inconnue : ${arg}`);
    }
  }
  return opts;
}

function findPandoc() {
  const candidates = [
    process.env.PANDOC_PATH,
    "C:\\Program Files\\Pandoc\\pandoc.exe",
    "pandoc"
  ].filter(Boolean);

  for (const bin of candidates) {
    if (bin !== "pandoc" && !fs.existsSync(bin)) continue;
    try {
      execFileSync(bin, ["--version"], { stdio: "ignore" });
      return bin;
    } catch {
      // essayer suivant
    }
  }
  throw new Error(
    "Pandoc introuvable (C:\\Program Files\\Pandoc\\pandoc.exe ou PATH)."
  );
}

function findBrowser() {
  const candidates = [
    process.env.CHROME_PATH,
    "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe",
    "C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe",
    "C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe",
    "/usr/bin/google-chrome",
    "/usr/bin/chromium"
  ].filter(Boolean);

  for (const bin of candidates) {
    if (fs.existsSync(bin)) return bin;
  }
  throw new Error(
    "Chrome/Edge introuvable pour l'impression PDF headless."
  );
}

/* ============================================================================
 * 2. Chargement des diagrammes SVG depuis diagrams.js
 * ========================================================================== */

function loadDiagrams(diagramsPath) {
  const source = fs.readFileSync(diagramsPath, "utf8");
  const sandbox = { window: {} };
  vm.createContext(sandbox);
  vm.runInContext(source, sandbox, { filename: diagramsPath });
  const map = sandbox.window.FIB_DIAGRAMS;
  if (!map || typeof map !== "object") {
    throw new Error(`window.FIB_DIAGRAMS introuvable dans ${diagramsPath}`);
  }
  return map;
}

function prepareSvgForPrint(svgRaw) {
  const vbMatch = svgRaw.match(/viewBox="0\s+0\s+(\d+(?:\.\d+)?)\s+(\d+(?:\.\d+)?)"/);
  const width = vbMatch ? Number(vbMatch[1]) : 1000;
  const height = vbMatch ? Number(vbMatch[2]) : 500;
  const isWide = width / height >= 1.75;

  // Remplacer width="100%" height="100%" par un ratio explicite fiable en impression Chrome
  const cleaned = svgRaw.replace(
    /\swidth="100%"\s+height="100%"/,
    ` width="100%" style="display:block;width:100%;height:auto;aspect-ratio:${width}/${height};"`
  );

  return { svg: cleaned, isWide, width, height };
}

function buildSvgFigureHtml(key, svgRaw, figureIndex) {
  const { svg, isWide } = prepareSvgForPrint(svgRaw);
  const caption = FIGURE_CAPTIONS[key] || key;
  const sizeClass = isWide ? "svg-frame-wide" : "svg-frame-compact";
  return [
    `<figure class="svg-figure ${sizeClass}" data-svg-key="${escapeHtml(key)}">`,
    `  <div class="svg-frame">${svg}</div>`,
    `  <figcaption><span class="fig-num">Figure ${figureIndex}</span> — ${escapeHtml(caption)}</figcaption>`,
    `</figure>`
  ].join("\n");
}

/* ============================================================================
 * 3. Pré-traitement Markdown : substitution SVG & conversion LaTeX -> HTML
 * ========================================================================== */

function escapeHtml(str) {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

/**
 * Remplace chaque marqueur `<!-- SVG:<key> -->` (suivi optionnellement d'un
 * bloc ```mermaid ... ```) par un marqueur temporaire qui sera injecté après Pandoc.
 */
function replaceSvgAndMermaid(markdown, diagramsMap, allowUnmarkedMermaid) {
  const svgPlaceholders = [];
  let figureIndex = 0;

  // Normaliser CRLF -> LF pour des regex fiables
  let text = markdown.replace(/\r\n/g, "\n");

  // 1) <!-- SVG:key --> suivi optionnellement d'un bloc ```mermaid ... ```
  const svgMarkerRe =
    /<!--\s*SVG:([a-z0-9-]+)\s*-->[ \t]*(?:\n[ \t]*)*(?:```mermaid[ \t]*\n[\s\S]*?\n```[ \t]*)?/g;

  text = text.replace(svgMarkerRe, (_match, key) => {
    const svgRaw = diagramsMap[key];
    if (!svgRaw) {
      throw new Error(
        `Clé SVG inconnue dans <!-- SVG:${key} -->. Clés valides : ${Object.keys(diagramsMap).join(", ")}`
      );
    }
    figureIndex += 1;
    const token = `SVGPLACEHOLDERTOKEN${svgPlaceholders.length}END`;
    svgPlaceholders.push({
      token,
      key,
      html: buildSvgFigureHtml(key, svgRaw, figureIndex)
    });
    return `\n\n<div class="svg-slot">${token}</div>\n\n`;
  });

  // 2) Vérifier s'il reste des blocs ```mermaid non marqués
  const leftoverMermaidRe = /```mermaid[ \t]*\n([\s\S]*?)\n```/g;
  const leftoverMatches = [...text.matchAll(leftoverMermaidRe)];
  if (leftoverMatches.length > 0) {
    if (!allowUnmarkedMermaid) {
      throw new Error(
        `${leftoverMatches.length} bloc(s) Mermaid sans marqueur <!-- SVG:<key> --> détecté(s). ` +
          `Ajoutez le marqueur SVG ou utilisez --allow-unmarked-mermaid pour un dry-run.`
      );
    }
    // En mode dry-run (ex. architecture/README.md), mapper le schéma connu si possible
    text = text.replace(leftoverMermaidRe, (_m, body) => {
      if (body.includes("Monorepo agbruneau/Fibonacci") && diagramsMap["monorepo-map"]) {
        figureIndex += 1;
        const token = `SVGPLACEHOLDERTOKEN${svgPlaceholders.length}END`;
        svgPlaceholders.push({
          token,
          key: "monorepo-map",
          html: buildSvgFigureHtml("monorepo-map", diagramsMap["monorepo-map"], figureIndex)
        });
        return `\n\n<div class="svg-slot">${token}</div>\n\n`;
      }
      return "\n\n> *[Diagramme Mermaid omis en mode dry-run sans marqueur SVG]*\n\n";
    });
  }

  return { markdown: text, svgPlaceholders };
}

/* ---------- Convertisseur LaTeX math -> HTML typographique ---------- */

const LATEX_SYMBOLS = {
  le: "≤",
  leq: "≤",
  ge: "≥",
  geq: "≥",
  ne: "≠",
  neq: "≠",
  times: "×",
  cdot: "·",
  approx: "≈",
  equiv: "≡",
  sim: "∼",
  simeq: "≃",
  cong: "≅",
  pm: "±",
  mp: "∓",
  to: "→",
  rightarrow: "→",
  leftarrow: "←",
  gets: "←",
  leftrightarrow: "↔",
  Rightarrow: "⇒",
  Leftarrow: "⇐",
  Leftrightarrow: "⇔",
  in: "∈",
  notin: "∉",
  subset: "⊂",
  subseteq: "⊆",
  cup: "∪",
  cap: "∩",
  mid: "∣",
  parallel: "∥",
  lceil: "⌈",
  rceil: "⌉",
  lfloor: "⌊",
  rfloor: "⌋",
  langle: "⟨",
  rangle: "⟩",
  infty: "∞",
  dots: "…",
  ldots: "…",
  cdots: "⋯",
  forall: "∀",
  exists: "∃",
  neg: "¬",
  land: "∧",
  lor: "∨",
  propto: "∝",
  partial: "∂",
  nabla: "∇",
  emptyset: "∅",
  alpha: "α",
  beta: "β",
  gamma: "γ",
  delta: "δ",
  epsilon: "ε",
  varepsilon: "ε",
  zeta: "ζ",
  eta: "η",
  theta: "θ",
  vartheta: "ϑ",
  iota: "ι",
  kappa: "κ",
  lambda: "λ",
  mu: "µ",
  nu: "ν",
  xi: "ξ",
  pi: "π",
  rho: "ρ",
  varrho: "ϱ",
  sigma: "σ",
  tau: "τ",
  upsilon: "υ",
  phi: "φ",
  varphi: "φ",
  chi: "χ",
  psi: "ψ",
  omega: "ω",
  Gamma: "Γ",
  Delta: "Δ",
  Theta: "Θ",
  Lambda: "Λ",
  Xi: "Ξ",
  Pi: "Π",
  Sigma: "Σ",
  Phi: "Φ",
  Psi: "Ψ",
  Omega: "Ω"
};

const LATEX_OPERATORS = new Set([
  "min",
  "max",
  "log",
  "ln",
  "lg",
  "gcd",
  "lcm",
  "lim",
  "sup",
  "inf",
  "exp",
  "sin",
  "cos",
  "tan",
  "arg",
  "det",
  "dim",
  "ker",
  "Pr"
]);

const SPACED_RELATIONS = new Set([
  "=",
  "<",
  ">",
  "≤",
  "≥",
  "≠",
  "≈",
  "≡",
  "∼",
  "≃",
  "→",
  "←",
  "↔",
  "⇒",
  "⇐",
  "⇔",
  "∈",
  "∉",
  "∣",
  "×"
]);

/**
 * Parseur récursif léger de sous-ensemble LaTeX mathématique vers HTML propre.
 */
function texToHtml(expr) {
  let i = 0;
  const n = expr.length;

  function skipSpaces() {
    while (i < n && (expr[i] === " " || expr[i] === "\t" || expr[i] === "\n")) {
      i++;
    }
  }

  function readBracedGroup() {
    skipSpaces();
    if (i >= n || expr[i] !== "{") return null;
    i++; // consume '{'
    const start = i;
    let depth = 1;
    while (i < n && depth > 0) {
      if (expr[i] === "\\" && i + 1 < n) {
        i += 2;
        continue;
      }
      if (expr[i] === "{") depth++;
      else if (expr[i] === "}") depth--;
      i++;
    }
    return expr.slice(start, i - 1);
  }

  function readAtom() {
    skipSpaces();
    if (i >= n) return "";
    if (expr[i] === "{") {
      const inner = readBracedGroup();
      return texToHtml(inner);
    }
    if (expr[i] === "\\") {
      return readCommand();
    }
    const ch = expr[i++];
    if (/[A-Za-z]/.test(ch)) return `<i>${ch}</i>`;
    if (ch === "-") return "−";
    return escapeHtml(ch);
  }

  function readCommand() {
    // expr[i] === '\\'
    i++;
    if (i >= n) return "";

    const ch = expr[i];
    // Commandes à 1 caractère non alphabétique
    if (!/[A-Za-z]/.test(ch)) {
      i++;
      switch (ch) {
        case ",":
          return "&#8239;"; // espace fine insécable (milliers)
        case ";":
        case ":":
        case " ":
          return "&nbsp;";
        case "!":
          return "";
        case "{":
          return "{";
        case "}":
          return "}";
        case "%":
          return "%";
        case "_":
          return "_";
        case "&":
          return "&amp;";
        case "#":
          return "#";
        case "$":
          return "$";
        case "\\":
          return "<br>";
        default:
          return escapeHtml(ch);
      }
    }

    const start = i;
    while (i < n && /[A-Za-z]/.test(expr[i])) i++;
    const cmd = expr.slice(start, i);

    if (cmd === "left" || cmd === "right" || cmd === "big" || cmd === "Big" || cmd === "bigl" || cmd === "bigr") {
      skipSpaces();
      if (i < n && expr[i] === ".") {
        i++;
        return "";
      }
      return "";
    }
    if (cmd === "quad") return "&emsp;";
    if (cmd === "qquad") return "&emsp;&emsp;";
    if (cmd === "bmod") return '<span class="math-op math-mod">mod</span>';

    if (cmd === "pmod") {
      const arg = readBracedGroup();
      return `<span class="math-pmod">(<span class="math-op">mod</span>&#8239;${texToHtml(arg ?? "")})</span>`;
    }

    if (cmd === "text" || cmd === "mathrm" || cmd === "operatorname" || cmd === "textrm" || cmd === "mathsf" || cmd === "tt" || cmd === "texttt") {
      const arg = readBracedGroup();
      const raw = (arg ?? "")
        .replace(/\\,/g, "\u202F")
        .replace(/\\;/g, "\u00A0")
        .replace(/\\%/g, "%")
        .replace(/\\_/g, "_");
      const cls = cmd === "texttt" || cmd === "tt" ? "math-tt" : "math-rm";
      return `<span class="${cls}">${escapeHtml(raw)}</span>`;
    }

    if (cmd === "mathbf" || cmd === "textbf" || cmd === "boldsymbol") {
      const arg = readBracedGroup();
      return `<strong>${texToHtml(arg ?? "")}</strong>`;
    }

    if (cmd === "mathbb") {
      const arg = (readBracedGroup() ?? "").trim();
      const bbMap = { Z: "ℤ", N: "ℕ", R: "ℝ", Q: "ℚ", C: "ℂ", F: "𝔽", P: "ℙ" };
      const mapped = arg
        .split("")
        .map((c) => bbMap[c] || escapeHtml(c))
        .join("");
      return `<span class="math-rm">${mapped}</span>`;
    }

    if (cmd === "frac" || cmd === "dfrac" || cmd === "tfrac") {
      const num = readBracedGroup() ?? readAtom();
      const den = readBracedGroup() ?? readAtom();
      return `<span class="math-frac"><span class="math-num">${texToHtml(num)}</span><span class="math-den">${texToHtml(den)}</span></span>`;
    }

    if (cmd === "sqrt") {
      skipSpaces();
      let rootIdx = "";
      if (i < n && expr[i] === "[") {
        const end = expr.indexOf("]", i);
        if (end !== -1) {
          rootIdx = `<sup>${texToHtml(expr.slice(i + 1, end))}</sup>`;
          i = end + 1;
        }
      }
      const arg = readBracedGroup() ?? readAtom();
      return `${rootIdx}<span class="math-sqrt">√<span class="math-rad">${texToHtml(arg)}</span></span>`;
    }

    if (LATEX_OPERATORS.has(cmd)) {
      const needsSpace = cmd === "log" || cmd === "ln" || cmd === "lg" || cmd === "exp" || cmd === "lim";
      return `<span class="math-op${needsSpace ? " math-op-sp" : ""}">${cmd}</span>`;
    }

    if (Object.prototype.hasOwnProperty.call(LATEX_SYMBOLS, cmd)) {
      const sym = LATEX_SYMBOLS[cmd];
      if (SPACED_RELATIONS.has(sym)) {
        return `<span class="math-rel">${sym}</span>`;
      }
      return sym;
    }

    // Commande inconnue : renvoyer le texte brut sans backslash pour éviter tout LaTeX brut
    return `<span class="math-rm">${escapeHtml(cmd)}</span>`;
  }

  let out = "";
  let prevTokenType = "start"; // start | op | atom

  while (i < n) {
    const ch = expr[i];

    if (ch === " " || ch === "\t" || ch === "\n") {
      i++;
      continue;
    }

    if (ch === "\\") {
      const rendered = readCommand();
      out += rendered;
      prevTokenType = rendered.includes("math-rel") ? "op" : "atom";
      continue;
    }

    if (ch === "{") {
      const inner = readBracedGroup();
      if (inner === ",") {
        // Virgule décimale française {,}
        out += ",";
        prevTokenType = "atom";
      } else {
        out += texToHtml(inner ?? "");
        prevTokenType = "atom";
      }
      continue;
    }

    if (ch === "^" || ch === "_") {
      const tag = ch === "^" ? "sup" : "sub";
      i++;
      const atom = readAtom();
      out += `<${tag}>${atom}</${tag}>`;
      prevTokenType = "atom";
      continue;
    }

    if (/[A-Za-z]/.test(ch)) {
      const start = i;
      while (i < n && /[A-Za-z]/.test(expr[i])) i++;
      const word = expr.slice(start, i);
      if (word.length === 1) {
        out += `<i>${word}</i>`;
      } else {
        out += `<span class="math-rm">${escapeHtml(word)}</span>`;
      }
      prevTokenType = "atom";
      continue;
    }

    if (/[0-9]/.test(ch)) {
      const start = i;
      while (i < n && /[0-9.]/.test(expr[i])) i++;
      out += expr.slice(start, i);
      prevTokenType = "atom";
      continue;
    }

    i++;
    if (ch === "-") {
      if (prevTokenType === "atom") {
        out += "&#8239;−&#8239;";
      } else {
        out += "−";
      }
      prevTokenType = "op";
    } else if (ch === "+") {
      if (prevTokenType === "atom") {
        out += "&#8239;+&#8239;";
      } else {
        out += "+";
      }
      prevTokenType = "op";
    } else if (ch === "=" || ch === "<" || ch === ">") {
      const sym = ch === "<" ? "&lt;" : ch === ">" ? "&gt;" : "=";
      out += `<span class="math-rel">${sym}</span>`;
      prevTokenType = "op";
    } else if (ch === ",") {
      out += ", ";
      prevTokenType = "op";
    } else if (ch === "(" || ch === "[") {
      out += ch;
      prevTokenType = "op";
    } else if (ch === ")" || ch === "]") {
      out += ch;
      prevTokenType = "atom";
    } else if (ch === "'") {
      out += "′";
      prevTokenType = "atom";
    } else {
      out += escapeHtml(ch);
      prevTokenType = "atom";
    }
  }

  return out;
}

/**
 * Convertit $$...$$ et $...$ hors blocs de code (``` / ~~~) et hors code inline (`...`).
 */
function convertMathInMarkdown(markdown) {
  const codeVault = [];
  const stash = (raw) => {
    const idx = codeVault.length;
    codeVault.push(raw);
    return `@@CODEVAULT_${idx}@@`;
  };

  // 1) Protéger les blocs de code clôturés (``` ou ~~~)
  let text = markdown.replace(
    /^([ \t]{0,3}(?:`{3,}|~{3,}))[^\n]*\n[\s\S]*?^[ \t]{0,3}\1[ \t]*$/gm,
    (m) => stash(m)
  );

  // 2) Protéger les spans de code inline (1+ backticks)
  text = text.replace(/(`+)([^\n]*?)\1/g, (m) => stash(m));

  // 3) Math display $$...$$
  text = text.replace(/(?<!\\)\$\$([\s\S]+?)(?<!\\)\$\$/g, (_m, expr) => {
    return `<div class="math-display">${texToHtml(expr.trim())}</div>`;
  });

  // 4) Math inline $...$ (une ligne, non vide, sans espace juste après ouvrant ni avant fermant)
  text = text.replace(
    /(?<!\\)\$(?!\$)(?!\s)([^\n$]+?)(?<!\s)(?<!\\)\$(?!\d)/g,
    (_m, expr) => {
      const html = texToHtml(expr);
      const isShort = expr.length <= 24;
      return `<span class="math-inline${isShort ? " math-nowrap" : ""}">${html}</span>`;
    }
  );

  // 5) Restituer le code protégé (en boucle au cas où imbriqué)
  text = text.replace(/@@CODEVAULT_(\d+)@@/g, (_m, idx) => codeVault[Number(idx)]);

  return text;
}

/* ============================================================================
 * 4. Conversion Pandoc & post-traitement HTML éditorial
 * ========================================================================== */

function runPandoc(pandocBin, markdown) {
  return execFileSync(
    pandocBin,
    ["--from=gfm-tex_math_dollars+raw_html", "--to=html5", "--wrap=none"],
    {
      input: Buffer.from(markdown, "utf8"),
      encoding: "utf8",
      maxBuffer: 64 * 1024 * 1024
    }
  );
}

function postProcessHtml(html, svgPlaceholders, inputPath) {
  let out = html;

  // 1) Réinjecter les figures SVG dans leurs emplacements
  for (const item of svgPlaceholders) {
    const slotRe = new RegExp(
      `<div class="svg-slot">\\s*${item.token}\\s*</div>`,
      "g"
    );
    out = out.replace(slotRe, item.html);
    // Repli si Pandoc a enveloppé dans <p>
    out = out.replace(
      new RegExp(`<p>\\s*${item.token}\\s*</p>`, "g"),
      item.html
    );
  }

  // 2) Supprimer le titre H1 et la barre de navigation Markdown en tête
  //    (remplacés par la page de garde dédiée du PDF)
  out = out.replace(/^\s*<h1[^>]*>[\s\S]*?<\/h1>\s*/, "");
  out = out.replace(
    /^\s*<blockquote>\s*<p><strong>Dossier d'architecture[\s\S]*?<\/blockquote>\s*/,
    ""
  );
  out = out.replace(
    /^\s*<p><em>Structuré selon le chapitre 17[\s\S]*?<\/p>\s*/,
    ""
  );

  // 3) Envelopper toute la Table des matières (listes imbriquées incluses) jusqu'au <hr> ou au <h2> suivant
  out = out.replace(
    /(<h2 id="table-des-matières"[^>]*>[\s\S]*?)(?:<hr\s*\/?>|(?=<h2\b))/,
    '<section class="toc-section">$1</section>\n'
  );

  // 4) Détecter les tableaux denses (>= 5 colonnes) et ajouter des points de césure <wbr>
  //    uniquement dans les chemins/identifiants longs <code> des cellules pour éviter tout
  //    débordement horizontal sans jamais couper les mots normaux en milieu de syllabe
  out = out.replace(/<table>([\s\S]*?)<\/table>/g, (match, inner) => {
    const headMatch = inner.match(/<thead>([\s\S]*?)<\/thead>/);
    const cols = headMatch ? (headMatch[1].match(/<th\b/g) || []).length : 0;
    let cls = "sad-table";
    if (cols >= 6) cls += " table-xdense";
    else if (cols >= 5) cls += " table-dense";
    const withWbr = inner.replace(/<(td|th)([^>]*)>([\s\S]*?)<\/\1>/g, (_m, tag, attrs, cell) => {
      let updated = cell.replace(/<code>([^<]{14,})<\/code>/g, (_cm, codeTxt) => {
        return `<code>${codeTxt.replace(/([/_.-])/g, "$1<wbr>")}</code>`;
      });
      // Permettre une césure propre après '/' uniquement hors balises HTML (jamais dans href="...")
      updated = updated
        .split(/(<[^>]+>)/)
        .map((part) => (part.startsWith("<") ? part : part.replace(/([A-Za-zÀ-ÿ0-9])\/([A-Za-zÀ-ÿ0-9])/g, "$1/<wbr>$2")))
        .join("");
      return `<${tag}${attrs}>${updated}</${tag}>`;
    });
    return `<table class="${cls}">${withWbr}</table>`;
  });

  // 5) Marquer les blocs de code courts (<= 18 lignes) comme insécables
  out = out.replace(/<pre([^>]*)>([\s\S]*?)<\/pre>/g, (match, attrs, body) => {
    const lineCount = body.split("\n").length;
    if (lineCount <= 18) {
      if (attrs.includes('class="')) {
        return `<pre${attrs.replace('class="', 'class="pre-short ')}>${body}</pre>`;
      }
      return `<pre class="pre-short"${attrs}>${body}</pre>`;
    }
    return match;
  });

  // 6) Différencier les callouts d'avertissement / précaution méthodologique
  out = out.replace(/<blockquote>([\s\S]*?)<\/blockquote>/g, (match, body) => {
    if (/(Précaution|Attention|Limite|Avertissement|Note méthodologique)/i.test(body)) {
      return `<blockquote class="callout-warn">${body}</blockquote>`;
    }
    return `<blockquote class="callout-info">${body}</blockquote>`;
  });

  // 7) Réécrire les liens relatifs du dépôt vers des URL GitHub cliquables dans le PDF
  //    tout en conservant intacts les liens d'ancres internes (#...)
  const inputDir = path.dirname(inputPath);
  out = out.replace(/href="([^"]+)"/g, (match, href) => {
    if (
      href.startsWith("#") ||
      href.startsWith("http://") ||
      href.startsWith("https://") ||
      href.startsWith("mailto:")
    ) {
      return match;
    }
    const [filePart, hashPart] = href.split("#");
    const resolved = path.resolve(inputDir, filePart);
    const relFromRepo = path.relative(REPO_ROOT, resolved).replace(/\\/g, "/");
    if (!relFromRepo.startsWith("..")) {
      const suffix = hashPart ? `#${hashPart}` : "";
      return `href="${GITHUB_BLOB_BASE}/${relFromRepo}${suffix}"`;
    }
    return match;
  });

  return out;
}

/* ============================================================================
 * 5. Vérifications d'intégrité avant impression (0 Mermaid brut, 0 LaTeX brut)
 * ========================================================================== */

function assertNoRawArtifacts(htmlBody) {
  // Retirer temporairement les SVG et les blocs <code>/<pre> pour inspecter la prose rendue
  const proseOnly = htmlBody
    .replace(/<svg[\s\S]*?<\/svg>/g, "")
    .replace(/<pre[\s\S]*?<\/pre>/g, "")
    .replace(/<code[\s\S]*?<\/code>/g, "");

  const issues = [];

  if (/<code[^>]*class="[^"]*language-mermaid/i.test(htmlBody)) {
    issues.push("Bloc <code class='language-mermaid'> détecté dans le HTML final.");
  }
  if (/\bflowchart\s+(?:LR|TB|TD)\b/.test(proseOnly) || /\bsubgraph\s+\w+/.test(proseOnly)) {
    issues.push("Syntaxe Mermaid brute détectée dans la prose HTML.");
  }

  const latexLeakRe = /\\(?:times|le|leq|ge|geq|text|lceil|rceil|lfloor|rfloor|pmod|bmod|cdot|approx|equiv|pm|rightarrow|leftarrow|min|max|log|gcd|frac|sqrt|Theta|omega|varepsilon)\b/;
  const latexMatch = proseOnly.match(latexLeakRe);
  if (latexMatch) {
    issues.push(`Commande LaTeX brute résiduelle détectée : "${latexMatch[0]}"`);
  }

  // Vérifier les délimiteurs $...$ non convertis dans la prose (hors $PATH ou monnaie isolée)
  const dollarMathMatch = proseOnly.match(/\$[^$<>\n]{1,60}\$/);
  if (dollarMathMatch) {
    issues.push(`Formule $...$ non convertie détectée : "${dollarMathMatch[0]}"`);
  }

  if (issues.length > 0) {
    throw new Error(
      `Échec du contrôle d'intégrité HTML avant PDF :\n  - ${issues.join("\n  - ")}`
    );
  }
}

/* ============================================================================
 * 6. Gabarit HTML complet (Page de garde + CSS d'impression éditorial A4)
 * ========================================================================== */

function formatDateFr(date) {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, "0");
  const d = String(date.getDate()).padStart(2, "0");
  return `${y}-${m}-${d}`;
}

function buildFullHtmlDocument(bodyHtml, svgCount) {
  const dateStr = formatDateFr(new Date());

  return `<!DOCTYPE html>
<html lang="fr-CA">
<head>
<meta charset="utf-8">
<title>Document d'architecture de solution (SAD) — agbruneau/Fibonacci</title>
<style>
  /* ======================== MISE EN PAGE @page (A4) ======================== */
  @page {
    size: A4 portrait;
    margin: 18mm 16mm 20mm 16mm;

    @top-left {
      content: "SAD — Monorepo agbruneau/Fibonacci";
      font-family: 'Segoe UI', system-ui, -apple-system, sans-serif;
      font-size: 7.5pt;
      font-weight: 600;
      color: #64748B;
      border-bottom: 0.5pt solid #CBD5E1;
      padding-bottom: 2.5mm;
      margin-bottom: 4mm;
      vertical-align: bottom;
    }
    @top-right {
      content: "Architecture détaillée · Chapitre 17";
      font-family: 'Segoe UI', system-ui, -apple-system, sans-serif;
      font-size: 7.5pt;
      color: #64748B;
      border-bottom: 0.5pt solid #CBD5E1;
      padding-bottom: 2.5mm;
      margin-bottom: 4mm;
      vertical-align: bottom;
    }
    @bottom-left {
      content: "agbruneau/Fibonacci · Licence Apache 2.0 · © 2026 André-Guy Bruneau";
      font-family: 'Segoe UI', system-ui, -apple-system, sans-serif;
      font-size: 7.3pt;
      color: #64748B;
      border-top: 0.5pt solid #CBD5E1;
      padding-top: 2.5mm;
      margin-top: 4mm;
      vertical-align: top;
    }
    @bottom-right {
      content: "Page " counter(page) " / " counter(pages);
      font-family: 'Segoe UI', system-ui, -apple-system, sans-serif;
      font-size: 7.5pt;
      font-weight: 600;
      color: #334155;
      border-top: 0.5pt solid #CBD5E1;
      padding-top: 2.5mm;
      margin-top: 4mm;
      vertical-align: top;
    }
  }

  @page :first {
    margin: 14mm 16mm 14mm 16mm;
    @top-left { content: none; border: none; }
    @top-right { content: none; border: none; }
    @bottom-left { content: none; border: none; }
    @bottom-right { content: none; border: none; }
  }

  /* ======================== BASE TYPOGRAPHIQUE ======================== */
  * {
    box-sizing: border-box;
    -webkit-print-color-adjust: exact !important;
    print-color-adjust: exact !important;
  }

  html, body {
    margin: 0;
    padding: 0;
    background: #FFFFFF;
    color: #0F172A;
    font-family: 'Segoe UI', 'Inter', system-ui, -apple-system, sans-serif;
    font-size: 9.4pt;
    line-height: 1.50;
  }

  /* ======================== PAGE DE GARDE ======================== */
  .cover-page {
    height: 267mm;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    page-break-after: always;
    break-after: page;
  }

  .cover-accent-bar {
    height: 4.5pt;
    width: 100%;
    border-radius: 3pt;
    background: linear-gradient(90deg, #0284C7 0%, #0284C7 25%, #D97706 25%, #D97706 50%, #7C3AED 50%, #7C3AED 75%, #0D9488 75%, #0D9488 100%);
    margin-bottom: 9mm;
  }

  .cover-kicker {
    display: inline-block;
    font-size: 7.8pt;
    font-weight: 700;
    letter-spacing: 0.09em;
    text-transform: uppercase;
    color: #0369A1;
    background: #F0F9FF;
    border: 0.75pt solid #BAE6FD;
    padding: 3pt 8.5pt;
    border-radius: 999pt;
    margin-bottom: 5mm;
  }

  .cover-title {
    font-size: 25pt;
    font-weight: 800;
    line-height: 1.13;
    letter-spacing: -0.025em;
    color: #0F172A;
    margin: 0 0 3mm 0;
  }

  .cover-repo {
    display: inline-block;
    font-family: 'Cascadia Mono', 'JetBrains Mono', Consolas, monospace;
    font-size: 16pt;
    font-weight: 700;
    color: #0284C7;
    background: #F8FAFC;
    border: 0.75pt solid #CBD5E1;
    border-radius: 6pt;
    padding: 2pt 8pt;
    margin-top: 2mm;
  }

  .cover-subtitle {
    font-size: 10.2pt;
    line-height: 1.46;
    color: #475569;
    margin: 4mm 0 6mm 0;
    max-width: 98%;
  }

  .cover-meta-card {
    background: #F8FAFC;
    border: 0.75pt solid #CBD5E1;
    border-left: 3.5pt solid #0284C7;
    border-radius: 0 6pt 6pt 0;
    padding: 7pt 11pt;
    margin-bottom: 5.5mm;
  }

  .cover-meta-grid {
    width: 100%;
    border-collapse: collapse;
    font-size: 8.3pt;
  }

  .cover-meta-grid td {
    padding: 2.3pt 4pt;
    vertical-align: top;
    border: none;
  }

  .cover-meta-grid td.meta-label {
    width: 31%;
    font-weight: 700;
    color: #334155;
  }

  .cover-meta-grid td.meta-val {
    color: #0F172A;
  }

  .cover-kpi-title {
    font-size: 7.8pt;
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: #64748B;
    margin: 0 0 3mm 0;
  }

  .cover-kpi-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 3.2mm;
  }

  .kpi-card {
    background: #FFFFFF;
    border: 0.75pt solid #CBD5E1;
    border-radius: 6pt;
    padding: 6.5pt 8.5pt;
    border-top-width: 3pt;
  }

  .kpi-card.cpu { border-top-color: #0284C7; }
  .kpi-card.poly { border-top-color: #D97706; }
  .kpi-card.gpu { border-top-color: #7C3AED; }
  .kpi-card.hybrid { border-top-color: #0D9488; }

  .kpi-badge {
    display: inline-block;
    font-size: 6.8pt;
    font-weight: 700;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    padding: 1.2pt 5.5pt;
    border-radius: 999pt;
    margin-bottom: 3pt;
  }

  .kpi-card.cpu .kpi-badge { color: #0369A1; background: #E0F2FE; }
  .kpi-card.poly .kpi-badge { color: #B45309; background: #FEF3C7; }
  .kpi-card.gpu .kpi-badge { color: #6D28D9; background: #EDE9FE; }
  .kpi-card.hybrid .kpi-badge { color: #0F766E; background: #CCFBF1; }

  .kpi-name {
    font-size: 9.8pt;
    font-weight: 800;
    color: #0F172A;
    margin: 0 0 2pt 0;
  }

  .kpi-metric {
    font-family: 'Cascadia Mono', Consolas, monospace;
    font-size: 7.8pt;
    font-weight: 700;
    color: #1E293B;
    margin: 0 0 3pt 0;
  }

  .kpi-desc {
    font-size: 7.4pt;
    line-height: 1.35;
    color: #475569;
    margin: 0;
  }

  .kpi-banner {
    margin-top: 3.2mm;
    background: #F0FDF4;
    border: 0.75pt solid #86EFAC;
    border-left: 3pt solid #059669;
    border-radius: 6pt;
    padding: 6pt 8.5pt;
    font-size: 7.5pt;
    line-height: 1.38;
    color: #1E293B;
  }

  .kpi-banner strong {
    color: #065F46;
  }

  .cover-footer {
    border-top: 0.75pt solid #CBD5E1;
    padding-top: 5mm;
    display: flex;
    justify-content: space-between;
    align-items: flex-end;
    gap: 8mm;
    font-size: 7.6pt;
    color: #64748B;
  }

  .cover-footer strong {
    color: #334155;
  }

  /* ======================== TABLE DES MATIÈRES ======================== */
  .toc-section {
    background: #F8FAFC;
    border: 0.75pt solid #CBD5E1;
    border-radius: 6pt;
    padding: 10pt 14pt 12pt;
    margin: 0 0 12pt 0;
    page-break-after: always;
    break-after: page;
  }

  .toc-section h2 {
    margin-top: 0;
    border-bottom-color: #0F172A;
    font-size: 13.5pt;
  }

  .toc-section ul {
    margin: 4pt 0;
    padding-left: 14pt;
    list-style-type: none;
  }

  .toc-section > ul {
    padding-left: 0;
  }

  .toc-section li {
    margin: 2.8pt 0;
    font-size: 8.9pt;
    line-height: 1.38;
  }

  .toc-section > ul > li {
    margin-top: 5pt;
    font-weight: 700;
  }

  .toc-section > ul > li > ul > li {
    font-weight: 600;
  }

  .toc-section > ul > li > ul > li > ul > li {
    font-weight: 400;
    font-size: 8.5pt;
  }

  .toc-section a {
    color: #0F172A;
    text-decoration: none;
  }

  .toc-section a:hover {
    color: #0284C7;
  }

  /* ======================== HIÉRARCHIE DES TITRES ======================== */
  h1, h2, h3, h4, h5, h6 {
    break-after: avoid;
    page-break-after: avoid;
    color: #0F172A;
    font-weight: 700;
  }

  h2 {
    font-size: 14pt;
    line-height: 1.24;
    margin: 18pt 0 8pt 0;
    padding-bottom: 3.5pt;
    border-bottom: 1.5pt solid #0284C7;
    letter-spacing: -0.01em;
  }

  h3 {
    font-size: 11.6pt;
    line-height: 1.28;
    color: #0369A1;
    margin: 14pt 0 6pt 0;
  }

  h4 {
    font-size: 10.2pt;
    line-height: 1.3;
    color: #1E293B;
    margin: 11pt 0 5pt 0;
    padding-left: 6.5pt;
    border-left: 2.6pt solid #0284C7;
  }

  h5 {
    font-size: 9.8pt;
    line-height: 1.34;
    color: #0F172A;
    margin: 11pt 0 5pt 0;
    padding-bottom: 2pt;
    border-bottom: 0.6pt solid #E2E8F0;
  }

  h6 {
    font-size: 9.1pt;
    line-height: 1.35;
    color: #334155;
    margin: 8.5pt 0 3.5pt 0;
  }

  p {
    margin: 0 0 6pt 0;
    orphans: 3;
    widows: 3;
    text-align: left;
  }

  ul, ol {
    margin: 0 0 7pt 0;
    padding-left: 16pt;
  }

  li {
    margin-bottom: 2.8pt;
    orphans: 2;
    widows: 2;
  }

  li > ul, li > ol {
    margin-top: 2.5pt;
    margin-bottom: 2.5pt;
  }

  hr {
    border: none;
    border-top: 0.75pt solid #E2E8F0;
    margin: 12pt 0;
  }

  a {
    color: #0369A1;
    text-decoration: none;
  }

  /* ======================== CODE & BLOCS DE CODE ======================== */
  code {
    font-family: 'Cascadia Mono', 'JetBrains Mono', Consolas, ui-monospace, monospace;
    font-size: 8.2pt;
    background: #F1F5F9;
    color: #0F172A;
    padding: 0.8pt 3pt;
    border-radius: 2.5pt;
    overflow-wrap: break-word;
    word-break: normal;
  }

  pre {
    background: #F8FAFC;
    border: 0.75pt solid #CBD5E1;
    border-left: 2.8pt solid #334155;
    border-radius: 4pt;
    padding: 6.5pt 9pt;
    margin: 6pt 0 9pt 0;
    font-family: 'Cascadia Mono', 'JetBrains Mono', Consolas, ui-monospace, monospace;
    font-size: 7.7pt;
    line-height: 1.4;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    word-break: break-word;
  }

  pre.pre-short {
    break-inside: avoid;
    page-break-inside: avoid;
  }

  pre code {
    background: transparent;
    padding: 0;
    font-size: inherit;
    border-radius: 0;
  }

  /* ======================== CALLOUTS (BLOCKQUOTES) ======================== */
  blockquote {
    margin: 7pt 0 10pt 0;
    padding: 6.5pt 10pt;
    border-radius: 0 5pt 5pt 0;
    break-inside: avoid;
    page-break-inside: avoid;
    font-size: 8.8pt;
    line-height: 1.45;
  }

  blockquote p:last-child {
    margin-bottom: 0;
  }

  blockquote.callout-info {
    background: #F0F9FF;
    border-left: 3pt solid #0284C7;
    color: #0C4A6E;
  }

  blockquote.callout-warn {
    background: #FFFBEB;
    border-left: 3pt solid #D97706;
    color: #78350F;
  }

  /* ======================== TABLEAUX (ZÉRO DÉBORDEMENT) ======================== */
  table.sad-table {
    width: 100%;
    max-width: 100%;
    border-collapse: collapse;
    table-layout: auto;
    margin: 7pt 0 11pt 0;
    font-size: 8.0pt;
    line-height: 1.38;
  }

  table.sad-table.table-dense {
    font-size: 7.4pt;
    line-height: 1.34;
  }

  table.sad-table.table-dense th,
  table.sad-table.table-dense td {
    padding: 3.6pt 4.5pt;
  }

  table.sad-table.table-xdense {
    font-size: 6.8pt;
    line-height: 1.28;
  }

  table.sad-table.table-xdense th,
  table.sad-table.table-xdense td {
    padding: 3.2pt 3.8pt;
  }

  table.sad-table thead {
    display: table-header-group;
  }

  table.sad-table tr {
    break-inside: avoid;
    page-break-inside: avoid;
  }

  table.sad-table th {
    background: #0F172A;
    color: #F8FAFC;
    font-weight: 600;
    text-align: left;
    padding: 4.5pt 5.5pt;
    border: 0.5pt solid #1E293B;
    vertical-align: bottom;
    overflow-wrap: break-word;
    word-break: normal;
  }

  table.sad-table th .math-inline {
    color: #F8FAFC;
  }

  table.sad-table td {
    padding: 4.2pt 5.5pt;
    border-bottom: 0.6pt solid #CBD5E1;
    border-left: 0.4pt solid #E2E8F0;
    border-right: 0.4pt solid #E2E8F0;
    vertical-align: top;
    overflow-wrap: break-word;
    word-break: normal;
  }

  table.sad-table tbody tr:nth-child(even) td {
    background: #F8FAFC;
  }

  table.sad-table td code,
  table.sad-table th code {
    font-size: 0.90em;
    padding: 0.5pt 2pt;
    white-space: normal;
    overflow-wrap: break-word;
    word-break: normal;
  }

  table.sad-table th code {
    background: rgba(255, 255, 255, 0.14);
    color: #FFFFFF;
  }

  /* ======================== FIGURES VECTORIELLES SVG ======================== */
  figure.svg-figure {
    margin: 9pt 0 13pt 0;
    padding: 0;
    break-inside: avoid;
    page-break-inside: avoid;
  }

  .svg-frame {
    background: #090C12;
    border: 1pt solid #1E293B;
    border-radius: 7pt;
    padding: 7pt;
    overflow: hidden;
    box-shadow: 0 2pt 8pt rgba(15, 23, 42, 0.12);
  }

  .svg-frame-compact .svg-frame {
    max-width: 146mm;
    margin: 0 auto;
  }

  .svg-frame-wide .svg-frame {
    width: 100%;
  }

  .svg-frame svg {
    display: block;
    width: 100%;
    height: auto;
    max-height: 135mm;
  }

  figure.svg-figure figcaption {
    margin-top: 4.5pt;
    font-size: 8.1pt;
    line-height: 1.35;
    color: #475569;
    text-align: center;
  }

  figure.svg-figure figcaption .fig-num {
    font-weight: 700;
    color: #0F172A;
  }

  /* ======================== MATHÉMATIQUES TYPOGRAPHIQUES ======================== */
  .math-inline {
    font-family: 'Cambria Math', 'STIX Two Math', Georgia, 'Segoe UI', serif;
    font-size: 1.02em;
    color: inherit;
  }

  .math-nowrap {
    white-space: nowrap;
  }

  .math-display {
    display: block;
    text-align: center;
    margin: 7pt 0 9pt 0;
    padding: 5pt 8pt;
    background: #F8FAFC;
    border: 0.5pt solid #E2E8F0;
    border-radius: 4pt;
    font-family: 'Cambria Math', 'STIX Two Math', Georgia, serif;
    font-size: 10pt;
    break-inside: avoid;
    page-break-inside: avoid;
  }

  .math-rm, .math-op {
    font-style: normal;
    font-family: 'Segoe UI', system-ui, sans-serif;
    font-size: 0.93em;
  }

  .math-tt {
    font-style: normal;
    font-family: 'Cascadia Mono', Consolas, monospace;
    font-size: 0.88em;
  }

  .math-rel {
    margin: 0 0.18em;
  }

  .math-mod {
    margin: 0 0.28em;
  }

  .math-pmod {
    margin-left: 0.34em;
  }

  .math-op-sp {
    margin: 0 0.14em;
  }

  .math-frac {
    display: inline-flex;
    flex-direction: column;
    align-items: center;
    vertical-align: middle;
    margin: 0 0.15em;
    font-size: 0.86em;
    line-height: 1.1;
  }

  .math-frac .math-num {
    border-bottom: 0.6pt solid currentColor;
    padding: 0 2pt 1pt;
  }

  .math-frac .math-den {
    padding: 1pt 2pt 0;
  }

  .math-sqrt .math-rad {
    border-top: 0.6pt solid currentColor;
    padding-top: 0.5pt;
  }

  sup, sub {
    font-size: 0.74em;
    line-height: 0;
    position: relative;
    vertical-align: baseline;
  }

  sup { top: -0.40em; }
  sub { bottom: -0.22em; }
</style>
</head>
<body>

  <!-- ======================== PAGE DE GARDE ======================== -->
  <section class="cover-page">
    <div>
      <div class="cover-accent-bar"></div>
      <div class="cover-kicker">Document d'architecture de solution (SAD) · Version exhaustive</div>
      <h1 class="cover-title">
        Architecture détaillée du monorepo<br>
        <span class="cover-repo">agbruneau/Fibonacci</span>
      </h1>
      <p class="cover-subtitle">
        Quatre laboratoires indépendants autour d'un même problème canonique — le calcul exact de
        <span class="math-inline math-nowrap"><i>F</i>(<i>n</i>)</span> — convergés sur le format binaire canonique
        <code>"FIBC"</code> v1 (étendu par <code>"FIBS"</code>/<code>"FIBM"</code> v1) et la notation scientifique
        <code>O(1)</code>, vérifiés en parité SHA-256 64/64 de 10<sup>6</sup> à 10<sup>11</sup>
        (<code>100B</code>, <code>tests/</code>, 13 cibles + <code>ultra</code>, 0 CU) et pilotés par le Web Cockpit
        (<code>cockpit/</code>, Black Dark Blueprint) et l'Atlas interactif hors ligne (11 artefacts).
      </p>

      <div class="cover-meta-card">
        <table class="cover-meta-grid">
          <tr>
            <td class="meta-label">Cadre méthodologique</td>
            <td class="meta-val">Chapitre 17 (<em>Solution Architecture Document</em>) — <em>Solutions Architect's Handbook</em> (4e édition)</td>
          </tr>
          <tr>
            <td class="meta-label">Dépôt de référence</td>
            <td class="meta-val"><code>github.com/agbruneau/Fibonacci</code> (<code>architecture/</code>, <code>AGENTS.md</code>)</td>
          </tr>
          <tr>
            <td class="meta-label">Date de génération</td>
            <td class="meta-val">${dateStr} · Édition complète (${svgCount} diagrammes vectoriels, 25 ADR inventoriés : 17 + 6 + 1 + 1)</td>
          </tr>
          <tr>
            <td class="meta-label">Licence et droits</td>
            <td class="meta-val">Apache 2.0 (© 2026 André-Guy Bruneau) · noyau <code>bigfft</code> sous BSD-3-Clause (<code>NOTICE</code>)</td>
          </tr>
          <tr>
            <td class="meta-label">Parité &amp; gouvernance</td>
            <td class="meta-val">Convergence 100 % binaire <code>FIBC</code>/<code>FIBS</code>/<code>FIBM</code> v1 + <code>sci</code> <code>O(1)</code> (zéro base 10) ; <code>tests/</code> certifié <code>1M..100B</code> (13 cibles + <code>ultra</code>, 0 CU) ; Web Cockpit &amp; Atlas (11 artefacts) conformes <code>AGENTS.md</code></td>
          </tr>
        </table>
      </div>

      <p class="cover-kpi-title">Les quatre approches architecturales (+ suite <code>tests/</code>, Web Cockpit &amp; Atlas)</p>
      <div class="cover-kpi-grid">
        <div class="kpi-card cpu">
          <span class="kpi-badge">Approche 1</span>
          <div class="kpi-name">FibCPU/ (FibCalc)</div>
          <div class="kpi-metric">100B · 1m 59,8 s · 17 ADR</div>
          <p class="kpi-desc">
            Clean Architecture Go (23 paquets, 48 arêtes, 139 <code>.go</code>, 960 tests, 7 fuzzers). ADR-0017 hybride
            Fermat ≤ 192M + NTT 3×64b 5-smooth &gt; 192M (Direct 40,39 Gio / Compact 28,32 Gio), 10B 8,13 s (<code>gc=0</code>), I/O 256 KiB 4× et TUI.
          </p>
        </div>
        <div class="kpi-card poly">
          <span class="kpi-badge">Approche 2</span>
          <div class="kpi-name">FibPolyglotte/ (Fib)</div>
          <div class="kpi-metric">10B · 549 tests · 6 ADR</div>
          <p class="kpi-desc">
            Quatre îlots isolés (Go, Rust, TS, Python) convergés 100 % <code>FIBC</code> v1 + <code>--exp</code> (ADR-0006),
            NTT binaire multi-cœurs jusqu'à 10B (Rust 19,23 s / Go 21,93 s ; Python <code>int</code> ≤ 10M), oracle <code>oracle.fibc</code> (2 001) et 77 gardes <code>PERF-*</code>.
          </p>
        </div>
        <div class="kpi-card gpu">
          <span class="kpi-badge">Approche 3</span>
          <div class="kpi-name">FibGPU/ (fibgpu)</div>
          <div class="kpi-metric">10B en 1,43 s · 0 CU · v2</div>
          <p class="kpi-desc">
            Orchestrateur Go 0 dép. (9 paquets / 9 arêtes / 3 feuilles, 10 invariants, 5 cmd, 118 tests), JSONL v2 &lt; 2 Ko
            (36 primes), Colab durci (<code>3941b4e</code>), live RTX 5080 (<code>cuda-ntt</code> 1,43 s, <code>cpu-flint</code> 9,38 s, A100 <code>cufft</code> 781 ms).
          </p>
        </div>
        <div class="kpi-card hybrid">
          <span class="kpi-badge">Approche 4</span>
          <div class="kpi-name">FibCPUGPU/ (fibcpugpu)</div>
          <div class="kpi-metric">100B en 18,55 s · 0 CU · v3</div>
          <p class="kpi-desc">
            Orchestrateur Go 0 dép. (11 paquets / 12 arêtes / 5 feuilles dont <code>internal/fibc</code> <code>FIBC</code>/<code>FIBS</code>/<code>FIBM</code> v1, 12 invariants, 9 cmd, 126 tests),
            IPC v3 (39 primes), C2–C5 + Piste 2 (0 spill PTX, DAG 19,89 s, <code>stream 0..100B</code>, <code>--spill</code> 20,74 Gio) et J5 Colab (0,19 CU).
          </p>
        </div>
      </div>
      <div class="kpi-banner">
        <strong>Couches transverses (0 CU) — Web Cockpit (<code>cockpit/</code>) &amp; Atlas interactif (<code>architecture/atlas/</code>) :</strong>
        Backend Go 1.26 sur <code>127.0.0.1:8765</code> (21 paquets, 47 REST + 2 SSE = 52 HTTP, 16 événements SSE, 22 <code>ErrorCode</code> / 16 <code>ErrorActionID</code>, 6 invariants AST dont <code>NoHybridFlagOutsideColab</code>, <code>JSONL .bak</code> / <code>SQLite</code> WAL, 183 tests Go),
        SPA React 19 <em>Black Dark Blueprint</em> (7 <code>@layer</code> CSS, WCAG AA/AAA, 0 <code>style={{</code>, 7/13 vues dont 5 Experts avec <code>FibCPUGPU</code>, 21 fichiers <code>views/</code>, 18 composants <code>.tsx</code>, 22 suites / 125 Vitest + 4 specs / 11 Playwright E2E) et Atlas 100 % hors ligne (5 diagrammes Archify · 213 citations + 6 diagnostics Code Analysis · 382 fichiers, 73 modules, 170 arêtes, 243 constats = 11 artefacts HTML incluant <code>analysis-fibcpugpu-go.html</code>, 0 erreur, 0 cycle runtime, rév. <code>f9316d91</code>, confinés par <code>os.Root</code>).
      </div>
    </div>

    <div class="cover-footer">
      <div>
        <strong>Production reproductible</strong> : généré depuis <code>architecture/SAD-architecture-detaillee.md</code>
        via <code>architecture/scripts/build-sad-pdf.mjs</code> (Pandoc GFM + SVG vectoriels + Chrome headless).
      </div>
      <div style="white-space:nowrap;"><strong>Format A4</strong> · UTF-8</div>
    </div>
  </section>

  <!-- ======================== CORPS DU DOCUMENT ======================== -->
  <main class="sad-body">
${bodyHtml}
  </main>

</body>
</html>`;
}

/* ============================================================================
 * 7. Impression PDF headless & validation basique du PDF
 * ========================================================================== */

function renderPdfWithBrowser(browserBin, htmlPath, pdfPath) {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), "sad-chrome-profile-"));
  try {
    fs.mkdirSync(path.dirname(pdfPath), { recursive: true });
    const fileUrl = pathToFileURL(htmlPath).href;
    const args = [
      "--headless=new",
      "--disable-gpu",
      "--no-sandbox",
      "--disable-extensions",
      "--disable-background-networking",
      "--no-first-run",
      "--no-default-browser-check",
      `--user-data-dir=${userDataDir}`,
      "--no-pdf-header-footer",
      `--print-to-pdf=${pdfPath}`,
      fileUrl
    ];
    execFileSync(browserBin, args, {
      stdio: ["ignore", "pipe", "pipe"],
      timeout: 120_000
    });
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
}

function inspectPdfBasic(pdfPath) {
  if (!fs.existsSync(pdfPath)) {
    throw new Error(`Le fichier PDF n'a pas été créé : ${pdfPath}`);
  }
  const buf = fs.readFileSync(pdfPath);
  const header = buf.subarray(0, 5).toString("ascii");
  if (header !== "%PDF-") {
    throw new Error(`En-tête PDF invalide : "${header}"`);
  }
  // Compter les objets /Type /Page (hors /Pages) dans le flux PDF
  const rawLatin = buf.toString("latin1");
  const pageMatches = rawLatin.match(/\/Type\s*\/Page\b(?!s)/g);
  return {
    bytes: buf.length,
    pages: pageMatches ? pageMatches.length : 0
  };
}

/* ============================================================================
 * 8. Orchestration principale
 * ========================================================================== */

function main() {
  const opts = parseArgs(process.argv.slice(2));
  if (!fs.existsSync(opts.input)) {
    throw new Error(`Fichier source introuvable : ${opts.input}`);
  }

  const pandocBin = findPandoc();
  const browserBin = findBrowser();
  const diagramsMap = loadDiagrams(opts.diagrams);

  const rawMarkdown = fs.readFileSync(opts.input, "utf8").replace(/^\uFEFF/, "");

  // Étape 1 : SVG + suppression Mermaid
  const { markdown: mdWithSvgSlots, svgPlaceholders } = replaceSvgAndMermaid(
    rawMarkdown,
    diagramsMap,
    opts.allowUnmarkedMermaid || opts.dryRun
  );

  // Étape 2 : LaTeX -> HTML typographique
  const mdCleanMath = convertMathInMarkdown(mdWithSvgSlots);

  // Étape 3 : Pandoc GFM -> HTML5
  const rawHtml = runPandoc(pandocBin, mdCleanMath);

  // Étape 4 : Post-traitement éditorial + réinjection SVG
  const bodyHtml = postProcessHtml(rawHtml, svgPlaceholders, opts.input);

  // Étape 5 : Contrôle 0 Mermaid / 0 LaTeX brut
  assertNoRawArtifacts(bodyHtml);

  // Étape 6 : Assemblage document complet
  const fullHtml = buildFullHtmlDocument(bodyHtml, svgPlaceholders.length);

  // Fichiers temporaires hors dépôt (os.tmpdir)
  const tmpWorkDir = fs.mkdtempSync(path.join(os.tmpdir(), "sad-pdf-build-"));
  const tmpHtmlPath = path.join(tmpWorkDir, "sad.html");
  const targetPdfPath = opts.dryRun
    ? path.join(tmpWorkDir, "dry-run.pdf")
    : opts.output;

  try {
    fs.writeFileSync(tmpHtmlPath, fullHtml, "utf8");
    if (opts.keepHtml) {
      fs.mkdirSync(path.dirname(opts.keepHtml), { recursive: true });
      fs.writeFileSync(opts.keepHtml, fullHtml, "utf8");
    }

    renderPdfWithBrowser(browserBin, tmpHtmlPath, targetPdfPath);
    const stats = inspectPdfBasic(targetPdfPath);

    const modeLabel = opts.dryRun ? "[DRY-RUN]" : "[OK]";
    console.log(
      `${modeLabel} PDF généré : ${opts.dryRun ? "(temporaire nettoyé)" : targetPdfPath}`
    );
    console.log(
      `  Source : ${path.relative(REPO_ROOT, opts.input)} | Pages : ${stats.pages} | ` +
        `Taille : ${(stats.bytes / 1024).toFixed(1)} Kio | SVG injectés : ${svgPlaceholders.length}`
    );
    console.log(
      `  Outils : Pandoc (${path.basename(pandocBin)}) + ${path.basename(browserBin)}`
    );
  } finally {
    fs.rmSync(tmpWorkDir, { recursive: true, force: true });
  }
}

try {
  main();
} catch (err) {
  console.error(`[ERREUR] ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
}

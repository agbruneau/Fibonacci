#!/usr/bin/env node
/**
 * build-sad-pdf.mjs
 *
 * Génère le PDF académique au gabarit arXiv.org (arxiv.sty / LaTeX article)
 * du Document d'architecture de solution (SAD) exhaustif sur la chaîne :
 *   Node.js (ESM) + Pandoc 3.14 + Typst 0.15.1 + New Computer Modern.
 *
 * Étapes du pipeline :
 *   1. Extraction des métadonnées et prétraitement Markdown : suppression du
 *      titre H1, de la barre de navigation web, du chapô web et de la TDM
 *      manuelle ; promotion des titres d'un cran ; substitution des marqueurs
 *      <!-- SVG:<key> --> (+ bloc Mermaid associé) et conversion des SVG vers
 *      le thème papier clair via ./arxiv-svg-theme.mjs ; préservation des
 *      virgules décimales françaises {,} en math et des balises <br>.
 *   2. Conversion Markdown GFM + math LaTeX -> Typst via Pandoc 3.14.
 *   3. Post-traitement Typst : injection des figures vectorielles (#figure),
 *      habillage booktabs pur (toprule 1.05pt, midrule 0.55pt, bottomrule 1.05pt)
 *      avec répétition d'en-tête multi-pages, réécriture des liens relatifs vers
 *      GitHub, validation/normalisation des ancres internes #link(<label>), et
 *      contrôle 0 Mermaid / 0 LaTeX brut.
 *   4. Assemblage avec arxiv-template.typ dans un répertoire temporaire isolé
 *      (os.tmpdir), compilation PDF via Typst 0.15.1 (et export PNG 150 PPI
 *      optionnel via --render-png-dir), vérification d'intégrité PDF et
 *      nettoyage systématique dans finally.
 *
 * Usage :
 *   node architecture/scripts/build-sad-pdf.mjs
 *   node architecture/scripts/build-sad-pdf.mjs --dry-run
 *   node architecture/scripts/build-sad-pdf.mjs --dry-run --input architecture/README.md --allow-unmarked-mermaid
 *   node architecture/scripts/build-sad-pdf.mjs --render-png-dir <dir> --dry-run
 *   node architecture/scripts/build-sad-pdf.mjs --input <md> --output <pdf> [--keep-typ <typ>]
 */

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  ARXIV_FIGURE_CAPTIONS,
  assertZeroDarkRemnants,
  loadDiagramsMap,
  transformSvgToArxivLight
} from "./arxiv-svg-theme.mjs";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const ARCH_DIR = path.resolve(__dirname, "..");
const REPO_ROOT = path.resolve(ARCH_DIR, "..");

const DEFAULT_INPUT = path.join(ARCH_DIR, "SAD-architecture-detaillee.md");
const DEFAULT_OUTPUT = path.join(ARCH_DIR, "SAD-architecture-detaillee.pdf");
const DEFAULT_DIAGRAMS = path.join(ARCH_DIR, "presentation", "diagrams.js");
const TEMPLATE_PATH = path.join(__dirname, "arxiv-template.typ");
const GITHUB_BLOB_BASE = "https://github.com/agbruneau/Fibonacci/blob/main";

const DEC_COMMA_SENTINEL = "ARXIVDECCOMMA";
const LINEBREAK_SENTINEL = "ARXIVLINEBREAKTOKEN";

const SAD_DEFAULT_ABSTRACT_TYPST = [
  "Ce document présente l'architecture détaillée du monorepo de référence `agbruneau/Fibonacci`, qui articule quatre laboratoires autonomes et isolés (`FibCPU/`, `FibPolyglotte/`, `FibGPU/` et `FibCPUGPU/`) autour d'un problème canonique unique : le calcul exact du $n$-ième terme de la suite de Fibonacci $F(n)$ jusqu'à $F(10^11)$ (`100B`, soit `69 424 191 364` bits ou `13,9716 Go` bruts).",
  "Les quatre approches convergent sur un contrat 100 % binaire sans conversion base 10, centré sur le format canonique `\"FIBC\"` v1 et la notation scientifique `O(1)` (`P` entre `1` et `34`, arrondi #emph[half-to-even]), étendus par les formats de streaming `\"FIBS\"` v1 et `\"FIBM\"` v1 dans `FibCPUGPU/internal/fibc`.",
  "Le jalon $F(10^11)$ est certifié localement à `0 CU` en parité cryptographique SHA-256 `64/64` par deux moteurs indépendants : `FibCPUGPU` CUDA 3×64 bits (`18,55 s` sous Windows, `18,78 s` sous WSL2) et `FibCPU` Go pur (`1m 59,78 s` en mode Direct, `2m 35,72 s` en mode Compact `28,32 Gio`, `ADR-0017`).",
  "L'ensemble est vérifié en boîte noire par la suite consolidée `tests/` (`13` cibles, palier `ultra` à `0 CU`), piloté par le Web Cockpit (`cockpit/`, `6` invariants AST, design system #emph[Black Dark Blueprint]) avec l'Atlas interactif hors ligne (`11` artefacts sous `os.Root`), et gouverné par `25` ADR."
].join(" ");

const SAD_DEFAULT_KEYWORDS_TYPST =
  "architecture logicielle ; arithmétique multiprécision ; suite de Fibonacci ; Transformée en Théorie des Nombres (NTT) ; CUDA ; Go ; Rust ; formats binaires `FIBC`/`FIBS`/`FIBM` v1 ; vérification non tautologique ; Web Cockpit.";

/* ============================================================================
 * 1. Arguments CLI & résolution sécurisée des binaires (Pandoc, Typst)
 * ========================================================================== */

function requireArgValue(argv, index, flag) {
  const val = argv[index + 1];
  if (!val || val.startsWith("-")) {
    throw new Error(`Valeur manquante pour l'option ${flag}`);
  }
  return val;
}

export function parseArgs(argv) {
  const opts = {
    input: DEFAULT_INPUT,
    output: DEFAULT_OUTPUT,
    diagrams: DEFAULT_DIAGRAMS,
    keepTyp: null,
    renderPngDir: null,
    dryRun: false,
    allowUnmarkedMermaid: false
  };

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--input") {
      opts.input = path.resolve(requireArgValue(argv, i, arg));
      i += 1;
    } else if (arg === "--output") {
      opts.output = path.resolve(requireArgValue(argv, i, arg));
      i += 1;
    } else if (arg === "--diagrams") {
      opts.diagrams = path.resolve(requireArgValue(argv, i, arg));
      i += 1;
    } else if (arg === "--keep-typ" || arg === "--keep-html") {
      opts.keepTyp = path.resolve(requireArgValue(argv, i, arg));
      i += 1;
    } else if (arg === "--render-png-dir") {
      opts.renderPngDir = path.resolve(requireArgValue(argv, i, arg));
      i += 1;
    } else if (arg === "--dry-run") {
      opts.dryRun = true;
    } else if (arg === "--allow-unmarked-mermaid") {
      opts.allowUnmarkedMermaid = true;
    } else if (arg === "-h" || arg === "--help") {
      console.log(
        "Usage: node architecture/scripts/build-sad-pdf.mjs " +
          "[--input <md>] [--output <pdf>] [--diagrams <js>] " +
          "[--keep-typ <typ> | --keep-html <typ>] [--render-png-dir <dir>] " +
          "[--dry-run] [--allow-unmarked-mermaid]"
      );
      process.exit(0);
    } else {
      throw new Error(`Option inconnue : ${arg}`);
    }
  }
  return opts;
}

function resolveExecutable(candidates, versionArgs, label) {
  for (const bin of candidates) {
    if (!bin) continue;
    const isBareName = !bin.includes("/") && !bin.includes("\\");
    if (!isBareName && !fs.existsSync(bin)) continue;
    try {
      execFileSync(bin, versionArgs, {
        stdio: "ignore",
        shell: false,
        windowsHide: true
      });
      return bin;
    } catch {
      // essayer candidat suivant
    }
  }
  throw new Error(`${label} introuvable (${candidates.filter(Boolean).join(", ")}).`);
}

export function findPandoc() {
  return resolveExecutable(
    [
      process.env.PANDOC_PATH,
      "pandoc",
      "C:\\Program Files\\Pandoc\\pandoc.exe"
    ],
    ["--version"],
    "Pandoc"
  );
}

export function findTypst() {
  const winGetTypst = process.env.LOCALAPPDATA
    ? path.join(process.env.LOCALAPPDATA, "Microsoft", "WinGet", "Links", "typst.exe")
    : null;
  return resolveExecutable(
    [
      process.env.TYPST_PATH,
      "typst",
      winGetTypst
    ],
    ["--version"],
    "Typst"
  );
}

/* ============================================================================
 * 2. Échappement Typst & extraction dynamique des métadonnées (Page 1 arXiv)
 * ========================================================================== */

/**
 * Échappe un texte brut pour insertion sûre dans un bloc de contenu Typst [...].
 */
export function escapeTypstContent(text) {
  return String(text)
    .replace(/\\/g, "\\\\")
    .replace(/#/g, "\\#")
    .replace(/\$/g, "\\$")
    .replace(/\*/g, "\\*")
    .replace(/_/g, "\\_")
    .replace(/`/g, "\\`")
    .replace(/</g, "\\<")
    .replace(/>/g, "\\>")
    .replace(/@/g, "\\@")
    .replace(/\[/g, "\\[")
    .replace(/\]/g, "\\]")
    .replace(/-{2,}/g, (m) => `#text(ligatures: false)[${"\\-".repeat(m.length)}]`);
}

/**
 * Convertit un court extrait Markdown (titre H1 avec éventuels backticks) en
 * contenu Typst propre sans altérer les spans de code inline.
 */
function markdownInlineToTypst(str) {
  const parts = String(str).split(/(`[^`]+`)/g);
  return parts
    .map((part) => {
      if (part.startsWith("`") && part.endsWith("`") && part.length >= 2) {
        return part;
      }
      return escapeTypstContent(part);
    })
    .join("");
}

function stripMarkdownFormatting(str) {
  return String(str)
    .replace(/`([^`]+)`/g, "$1")
    .replace(/\*\*([^*]+)\*\*/g, "$1")
    .replace(/\*([^*]+)\*/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/\s+/g, " ")
    .trim();
}

function buildDocumentMetadata(rawMarkdown, inputPath) {
  const isPrimarySad =
    path.basename(inputPath).toLowerCase() === "sad-architecture-detaillee.md";

  if (isPrimarySad) {
    return {
      titleTypst: "Document d'architecture de solution (SAD) exhaustif",
      subtitleTypst:
        'Monorepo `agbruneau/Fibonacci` — Quatre laboratoires autonomes, convergence binaire `"FIBC"` v1 et certification locale $F(10^11)$',
      runningTitleTypst: "A.-G. Bruneau — Document d'Architecture de Solution (SAD)",
      abstractTypst: SAD_DEFAULT_ABSTRACT_TYPST,
      keywordsTypst: SAD_DEFAULT_KEYWORDS_TYPST,
      categoriesTypst: "cs.DC · cs.MS · cs.SE · cs.PF"
    };
  }

  const h1Match = rawMarkdown.match(/^#[ \t]+(.+?)[ \t]*$/m);
  const h1Raw = h1Match ? h1Match[1].trim() : path.basename(inputPath, path.extname(inputPath));
  const dashSplit = h1Raw.split(/\s+[—–]\s+/);
  const titleRaw = dashSplit[0].trim();
  const subtitleRaw =
    dashSplit.length > 1
      ? dashSplit.slice(1).join(" — ").trim()
      : "Monorepo `agbruneau/Fibonacci` — Documentation d'architecture";

  const plainShort = stripMarkdownFormatting(titleRaw);
  const clippedTitle =
    plainShort.length > 56 ? `${plainShort.slice(0, 53).trim()}…` : plainShort;
  const relSource = path.relative(REPO_ROOT, inputPath).replace(/\\/g, "/");

  return {
    titleTypst: markdownInlineToTypst(titleRaw),
    subtitleTypst: markdownInlineToTypst(subtitleRaw),
    runningTitleTypst: escapeTypstContent(`A.-G. Bruneau — ${clippedTitle}`),
    abstractTypst:
      `Édition académique générée automatiquement depuis \`${relSource}\` dans le monorepo \`agbruneau/Fibonacci\`. ` +
      "Ce document synthétise les décisions architecturales, les frontières d'isolation et les mesures vérifiées des quatre laboratoires (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `FibCPUGPU/`), de la suite consolidée `tests/` (`0 CU`), du Web Cockpit (`cockpit/`) et de l'Atlas interactif (`11` artefacts), gouvernés par `25` ADR.",
    keywordsTypst: SAD_DEFAULT_KEYWORDS_TYPST,
    categoriesTypst: "cs.DC · cs.MS · cs.SE · cs.PF"
  };
}

/* ============================================================================
 * 3. Prétraitement Markdown : en-tête web, SVG/Mermaid, math {,} & titres
 * ========================================================================== */

/**
 * Supprime le H1 initial, la barre de navigation web, le chapô italique de
 * navigation et la section manuelle `## Table des matières`.
 */
function stripWebHeaderAndManualToc(markdown) {
  let text = markdown;

  // 1) Titre H1 initial
  text = text.replace(/^\s*#[ \t]+[^\n]+\n+/, "");

  // 2) Barre de navigation web (> **Dossier d'architecture globale (SAD)**...)
  text = text.replace(
    /^\s*>[ \t]*\*\*Dossier d'architecture[\s\S]*?(?:\n[ \t]*\n|$)/,
    ""
  );

  // 3) Chapô italique de navigation web qui suit immédiatement
  text = text.replace(
    /^\s*\*Structuré selon le chapitre 17[\s\S]*?\*[ \t]*(?:\n[ \t]*\n|$)/,
    ""
  );

  // 4) Section manuelle ## Table des matières (liste statique jusqu'au --- ou ## suivant)
  text = text.replace(
    /^##[ \t]+Table des matières[ \t]*\n[\s\S]*?(?:^[ \t]*---[ \t]*\n+|(?=^##[ \t]+))/m,
    ""
  );

  return text.trimStart();
}

/**
 * Substitue chaque couple <!-- SVG:<key> --> (+ bloc ```mermaid ... ```) par
 * un marqueur ASCII paragraphe unique, et prépare les SVG en thème papier clair.
 */
function replaceSvgAndMermaid(markdown, diagramsMap, allowUnmarkedMermaid) {
  const figures = [];
  let text = markdown;

  const pushFigure = (key) => {
    const svgRaw = diagramsMap[key];
    if (!svgRaw) {
      throw new Error(
        `Clé SVG inconnue dans <!-- SVG:${key} -->. Clés valides : ${Object.keys(diagramsMap).join(", ")}`
      );
    }
    const svgLight = transformSvgToArxivLight(svgRaw, key);
    assertZeroDarkRemnants(svgLight, key);

    const token = `ARXIVSVGFIGUREPLACEHOLDER${figures.length}END`;
    const fileName = `fig-${key}.svg`;
    const caption = ARXIV_FIGURE_CAPTIONS[key] || key;
    figures.push({
      index: figures.length + 1,
      token,
      key,
      fileName,
      svgLight,
      caption
    });
    return `\n\n${token}\n\n`;
  };

  // 1) <!-- SVG:key --> suivi optionnellement d'un bloc ```mermaid ... ```
  const svgMarkerRe =
    /<!--\s*SVG:([a-z0-9-]+)\s*-->[ \t]*(?:\n[ \t]*)*(?:```mermaid[ \t]*\n[\s\S]*?\n```[ \t]*)?/g;
  text = text.replace(svgMarkerRe, (_match, key) => pushFigure(key));

  // 2) Détection des blocs ```mermaid non marqués restants
  const leftoverMermaidRe = /```mermaid[ \t]*\n([\s\S]*?)\n```/g;
  const leftoverMatches = [...text.matchAll(leftoverMermaidRe)];
  if (leftoverMatches.length > 0) {
    if (!allowUnmarkedMermaid) {
      throw new Error(
        `${leftoverMatches.length} bloc(s) Mermaid sans marqueur <!-- SVG:<key> --> détecté(s). ` +
          "Ajoutez le marqueur SVG ou utilisez --allow-unmarked-mermaid."
      );
    }
    text = text.replace(leftoverMermaidRe, (_m, body) => {
      if (body.includes("Monorepo agbruneau/Fibonacci") && diagramsMap["monorepo-map"]) {
        return pushFigure("monorepo-map");
      }
      return "\n\n> *Diagramme Mermaid omis (mode --allow-unmarked-mermaid sans marqueur SVG).*\n\n";
    });
  }

  return { markdown: text, figures };
}

/**
 * Protège le code clôturé et inline, puis applique :
 *   - préservation des virgules décimales françaises {,} dans le math LaTeX,
 *   - remplacement des <br> HTML par un marqueur de saut de ligne Typst,
 *   - remontée des titres restants d'un cran (## -> # ... ###### -> #####).
 */
function transformMarkdownStructure(markdown) {
  const codeVault = [];
  const stash = (raw) => {
    const idx = codeVault.length;
    codeVault.push(raw);
    return `ARXIVCODEVAULT${idx}END`;
  };

  // 1) Protéger les blocs clôturés (``` ou ~~~)
  let text = markdown.replace(
    /^([ \t]{0,3}(?:`{3,}|~{3,}))[^\n]*\n[\s\S]*?^[ \t]{0,3}\1[ \t]*$/gm,
    (m) => stash(m)
  );

  // 2) Protéger les spans de code inline (`...`)
  text = text.replace(/(`+)([^\n]*?)\1/g, (m) => stash(m));

  // 3) Préserver les virgules décimales françaises {,} dans $$...$$ et $...$
  const fixDecimalCommas = (expr) =>
    expr.replace(/(\d)\{,\}(\d)/g, `$1\\text{${DEC_COMMA_SENTINEL}}$2`);

  text = text.replace(/(?<!\\)\$\$([\s\S]+?)(?<!\\)\$\$/g, (_m, expr) => {
    return `$$${fixDecimalCommas(expr)}$$`;
  });

  text = text.replace(
    /(?<!\\)\$(?!\$)(?!\s)([^\n$]+?)(?<!\s)(?<!\\)\$(?!\d)/g,
    (_m, expr) => `$${fixDecimalCommas(expr)}$`
  );

  // 4) Remplacer les balises HTML <br> / <br/> par un marqueur entouré d'espaces
  //    (évite que Pandoc GFM supprime <br> et fusionne des spans `code` contigus)
  text = text.replace(/<br\s*\/?>/gi, ` ${LINEBREAK_SENTINEL} `);

  // 5) Promouvoir les titres restants d'un cran : ## -> #, ### -> ##, ..., ###### -> #####
  text = text.replace(/^(#{2,6})([ \t]+)/gm, (_m, hashes, sp) => {
    return `${hashes.slice(1)}${sp}`;
  });

  // 6) Restituer le code protégé
  text = text.replace(/ARXIVCODEVAULT(\d+)END/g, (_m, idx) => codeVault[Number(idx)]);

  return text;
}

/* ============================================================================
 * 4. Conversion Pandoc GFM -> Typst & post-traitement Typst académique
 * ========================================================================== */

function runPandocToTypst(pandocBin, markdown) {
  return execFileSync(
    pandocBin,
    ["--from=gfm+tex_math_dollars+smart", "--to=typst", "--wrap=none"],
    {
      input: Buffer.from(markdown, "utf8"),
      encoding: "utf8",
      maxBuffer: 64 * 1024 * 1024,
      shell: false,
      windowsHide: true
    }
  );
}

/**
 * Saute un span raw Typst (`...` ou ```...```) démarrant à idx et retourne
 * l'index immédiatement après la clôture.
 */
function skipRawSpan(src, idx) {
  const n = src.length;
  let i = idx;
  let ticks = 0;
  while (i < n && src[i] === "`") {
    ticks += 1;
    i += 1;
  }
  const closer = "`".repeat(ticks);
  const endTick = src.indexOf(closer, i);
  return endTick === -1 ? n : endTick + ticks;
}

/**
 * Trouve le ']' fermant un bloc de contenu Typst [...] démarrant à openIdx.
 * En mode contenu, '(' et ')' et '"' sont du texte ordinaire ; seuls '[', ']',
 * les échappements '\x', les spans raw `...` et les chaînes dans #func("...")
 * influencent le balancement.
 */
function findMatchingBracket(src, openIdx) {
  let depth = 0;
  let i = openIdx;
  const n = src.length;

  while (i < n) {
    const ch = src[i];
    if (ch === "\\") {
      i += 2;
      continue;
    }
    if (ch === "`") {
      i = skipRawSpan(src, i);
      continue;
    }
    if (ch === "[") {
      depth += 1;
    } else if (ch === "]") {
      depth -= 1;
      if (depth === 0) return i;
    }
    i += 1;
  }
  return -1;
}

/**
 * Trouve le ')' fermant un appel en mode code Typst (...) démarrant à openIdx.
 * Saute les chaînes "...", les spans raw `...` et les blocs de contenu [...]
 * (où des parenthèses non appariées comme `\(ce fichier)` sont licites).
 */
function findMatchingParen(src, openIdx) {
  let depth = 0;
  let i = openIdx;
  const n = src.length;

  while (i < n) {
    const ch = src[i];
    if (ch === "\\") {
      i += 2;
      continue;
    }
    if (ch === '"') {
      i += 1;
      while (i < n) {
        if (src[i] === "\\") {
          i += 2;
          continue;
        }
        if (src[i] === '"') {
          i += 1;
          break;
        }
        i += 1;
      }
      continue;
    }
    if (ch === "`") {
      i = skipRawSpan(src, i);
      continue;
    }
    if (ch === "[") {
      const closeBr = findMatchingBracket(src, i);
      i = closeBr === -1 ? n : closeBr + 1;
      continue;
    }
    if (ch === "(") {
      depth += 1;
    } else if (ch === ")") {
      depth -= 1;
      if (depth === 0) return i;
    }
    i += 1;
  }
  return -1;
}

/**
 * Extrait la longueur visuelle approximative d'une cellule Typst [...] (sans
 * compter les URL des #link("...") ni les noms de commandes Typst).
 */
function visibleCellTextLength(cellContent) {
  let s = cellContent;
  // Remplacer #link("url")[label] ou #link(<lbl>)[label] par son label seul
  s = s.replace(/#link\([^)]*\)\[/g, "[");
  s = s.replace(/#(?:strong|emph|linebreak)\b/g, "");
  s = s.replace(/upright\("([^"]*)"\)/g, "$1");
  s = s.replace(/\\(.)/g, "$1");
  s = s.replace(/[[\]`$()]/g, "");
  s = s.replace(/\s+/g, " ").trim();
  return s.length;
}

/**
 * Collecte les contenus des cellules [...] d'un corps #table(...) dans l'ordre
 * afin de calculer des largeurs de colonnes proportionnelles sans gaspillage.
 */
function extractTableCellLengths(tableInner) {
  const lengths = [];
  let i = 0;
  const n = tableInner.length;

  while (i < n) {
    const ch = tableInner[i];
    if (ch === "\\") {
      i += 2;
      continue;
    }
    if (ch === '"') {
      i += 1;
      while (i < n) {
        if (tableInner[i] === "\\") {
          i += 2;
          continue;
        }
        if (tableInner[i] === '"') {
          i += 1;
          break;
        }
        i += 1;
      }
      continue;
    }
    if (ch === "`") {
      i = skipRawSpan(tableInner, i);
      continue;
    }
    if (ch === "[") {
      const closeBr = findMatchingBracket(tableInner, i);
      if (closeBr === -1) break;
      lengths.push(visibleCellTextLength(tableInner.slice(i + 1, closeBr)));
      i = closeBr + 1;
      continue;
    }
    i += 1;
  }
  return lengths;
}

/**
 * Calcule une spécification Typst `columns: (w0fr, w1fr, ...)` 100 % en unités
 * `fr` (jamais de mélange `auto` + `fr`, qui provoque l'écrasement des pistes
 * `fr` à 0 pt dans `align(center)[#table(...)]` sous Typst).
 * Les colonnes courtes (ex. `#`, `ID`, `Date`, `Coût CU`, `N`, `bitlen`)
 * reçoivent leur part exacte mesurée sur leurs cellules, et le reste est
 * réparti proportionnellement sur les colonnes de prose/code.
 */
function computeSmartColumnsSpec(ncols, cellLengths) {
  if (ncols <= 1 || cellLengths.length < ncols) {
    return `${ncols}`;
  }

  const perCol = Array.from({ length: ncols }, () => []);
  for (let i = 0; i < cellLengths.length; i++) {
    perCol[i % ncols].push(cellLengths[i]);
  }

  const stats = perCol.map((vals) => {
    const sorted = vals.slice().sort((a, b) => a - b);
    const maxLen = sorted[sorted.length - 1] || 1;
    const p80 = sorted[Math.floor((sorted.length - 1) * 0.8)] || maxLen;
    return { maxLen, p80 };
  });

  // Largeur de caractère approximative (% de 164 mm) selon la taille de police du tableau
  const charPct = ncols <= 2 ? 1.05 : ncols <= 3 ? 0.95 : ncols <= 5 ? 0.85 : 0.78;
  const padPct = ncols <= 2 ? 3.5 : ncols <= 3 ? 2.8 : ncols <= 5 ? 2.5 : 2.3;
  const maxFixedShare = ncols <= 2 ? 24.0 : 18.0;

  const fixedShares = new Array(ncols).fill(null);
  let reservedSum = 0;
  const maxReservedPct = 62;

  const shortCandidates = stats
    .map((st, idx) => ({ idx, maxLen: st.maxLen }))
    .filter((c) => c.maxLen <= 22)
    .sort((a, b) => a.maxLen - b.maxLen);

  for (const cand of shortCandidates) {
    const fixedCount = fixedShares.filter((v) => v !== null).length;
    if (fixedCount >= ncols - 1) break;
    const share = Math.min(maxFixedShare, Math.max(4.5, cand.maxLen * charPct + padPct));
    if (reservedSum + share <= maxReservedPct) {
      fixedShares[cand.idx] = share;
      reservedSum += share;
    }
  }

  const flexIndices = [];
  for (let i = 0; i < ncols; i++) {
    if (fixedShares[i] === null) flexIndices.push(i);
  }

  const remainingPct = Math.max(20, 100 - reservedSum);
  const rawFlex = flexIndices.map((idx) => {
    const st = stats[idx];
    const effective = Math.max(12, st.p80 * 0.65 + st.maxLen * 0.35);
    return Math.pow(effective, 0.58);
  });
  const rawFlexSum = rawFlex.reduce((a, b) => a + b, 0) || 1;

  const shares = new Array(ncols).fill(0);
  for (let i = 0; i < ncols; i++) {
    if (fixedShares[i] !== null) {
      shares[i] = fixedShares[i];
    }
  }
  const minFlexFloor = ncols >= 6 ? 9.5 : 12.0;
  flexIndices.forEach((colIdx, k) => {
    shares[colIdx] = Math.max(minFlexFloor, (rawFlex[k] / rawFlexSum) * remainingPct);
  });

  // Normaliser à somme = 100.00fr
  const total = shares.reduce((a, b) => a + b, 0) || 100;
  const tracks = shares.map((s) => `${((s / total) * 100).toFixed(2)}fr`);
  return `(${tracks.join(", ")})`;
}

/**
 * Transforme chaque appel #table(...) émis par Pandoc en tableau booktabs pur :
 *   - largeurs de colonnes proportionnelles (poids `fr` calculés selon le contenu)
 *   - align: left + top
 *   - table.hline(stroke: 1.05pt + black) au sommet de table.header(...) (répété multi-pages)
 *   - table.hline(stroke: 0.55pt + black) au bas de table.header(...) (répété multi-pages)
 *   - table.hline(stroke: 1.05pt + black) en pied de tableau (bottomrule)
 */
function upgradeTablesToBooktabs(typst) {
  let out = "";
  let cursor = 0;
  const needle = "#table(";

  while (cursor < typst.length) {
    const idx = typst.indexOf(needle, cursor);
    if (idx === -1) {
      out += typst.slice(cursor);
      break;
    }

    out += typst.slice(cursor, idx);
    const openParen = idx + needle.length - 1;
    const closeParen = findMatchingParen(typst, openParen);
    if (closeParen === -1) {
      out += typst.slice(idx);
      break;
    }

    let inner = typst.slice(openParen + 1, closeParen);

    // 1) Calculer les largeurs intelligentes à partir du contenu réel des cellules
    const colsMatch = inner.match(/columns:\s*(\d+)\s*,/);
    if (colsMatch) {
      const ncols = Number(colsMatch[1]);
      const cellLengths = extractTableCellLengths(inner);
      const smartSpec = computeSmartColumnsSpec(ncols, cellLengths);
      inner = inner.replace(/columns:\s*\d+\s*,/, `columns: ${smartSpec},`);
    }

    // 2) Forcer align: left + top sur tout le tableau (remplace align: (auto,right,...),)
    inner = inner.replace(/align:\s*\([^)]*\),/, "align: left + top,");

    // 3) Enrichir table.header(...) avec toprule 1.05pt et midrule 0.55pt
    const hdrNeedle = "table.header(";
    const hdrIdx = inner.indexOf(hdrNeedle);
    if (hdrIdx !== -1) {
      const hdrOpen = hdrIdx + hdrNeedle.length - 1;
      const hdrClose = findMatchingParen(inner, hdrOpen);
      if (hdrClose !== -1) {
        const hdrContent = inner.slice(hdrOpen + 1, hdrClose).trim();
        const hdrWithComma = hdrContent.endsWith(",") ? hdrContent : `${hdrContent},`;
        const afterHdr = inner.slice(hdrClose + 1);
        // Retirer le table.hline() immédiatement suivant émis par Pandoc
        const afterWithoutHline = afterHdr.replace(/^\s*,\s*table\.hline\(\)\s*,?/, ",");

        const newHeader =
          "table.header(\n" +
          "      table.hline(stroke: 1.05pt + black),\n" +
          `      ${hdrWithComma}\n` +
          "      table.hline(stroke: 0.55pt + black),\n" +
          "    )";

        inner = inner.slice(0, hdrIdx) + newHeader + afterWithoutHline;
      }
    }

    // 4) Ajouter le bottomrule 1.05pt en fin de tableau
    const trimmedInner = inner.trimEnd();
    const withComma = trimmedInner.endsWith(",") ? trimmedInner : `${trimmedInner},`;
    const upgraded = `${withComma}\n    table.hline(stroke: 1.05pt + black),\n  `;

    out += `#table(${upgraded})`;
    cursor = closeParen + 1;
  }

  return out;
}

/**
 * Réécrit les liens relatifs du dépôt #link("...")[...] vers GitHub blob/main.
 */
function rewriteRelativeLinksToGithub(typst, inputPath) {
  const inputDir = path.dirname(inputPath);
  return typst.replace(/#link\("([^"]+)"\)/g, (match, href) => {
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
      return `#link("${GITHUB_BLOB_BASE}/${relFromRepo}${suffix}")`;
    }
    return match;
  });
}

function normalizeLabelId(label) {
  return String(label)
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

/**
 * Valide et normalise chaque #link(<label>)[...] face aux <label> réellement
 * déclarés dans le document Typst. Toute cible absente est désactivée en texte
 * simple pour garantir zéro ancre cassée et zéro erreur Typst.
 */
function validateAndNormalizeInternalLinks(typst) {
  const exactLabels = new Set();
  const normalizedMap = new Map();

  // Labels de titres émis par Pandoc (sur leur propre ligne) et labels de figures
  const labelDeclRe = /(?:^|\)\s*)<([a-zA-Z0-9_.\u00C0-\u024F-]+)>[ \t]*$/gm;
  for (const m of typst.matchAll(labelDeclRe)) {
    const lbl = m[1];
    exactLabels.add(lbl);
    const norm = normalizeLabelId(lbl);
    if (!normalizedMap.has(norm)) {
      normalizedMap.set(norm, lbl);
    }
  }

  let out = "";
  let cursor = 0;
  let brokenCount = 0;
  let normalizedCount = 0;
  const linkStartRe = /#link\(<([^>]+)>\)\[/g;

  while (cursor < typst.length) {
    linkStartRe.lastIndex = cursor;
    const match = linkStartRe.exec(typst);
    if (!match) {
      out += typst.slice(cursor);
      break;
    }

    const matchStart = match.index;
    const target = match[1];
    const openBracket = matchStart + match[0].length - 1;
    const closeBracket = findMatchingBracket(typst, openBracket);
    if (closeBracket === -1) {
      out += typst.slice(cursor);
      break;
    }

    out += typst.slice(cursor, matchStart);
    const body = typst.slice(openBracket + 1, closeBracket);

    if (exactLabels.has(target)) {
      out += `#link(<${target}>)[${body}]`;
    } else {
      const mapped = normalizedMap.get(normalizeLabelId(target));
      if (mapped) {
        normalizedCount += 1;
        out += `#link(<${mapped}>)[${body}]`;
      } else {
        brokenCount += 1;
        out += body;
      }
    }

    cursor = closeBracket + 1;
  }

  return { typst: out, brokenCount, normalizedCount };
}

function buildTypstFigureBlock(fig) {
  const escapedCaption = escapeTypstContent(fig.caption);
  return [
    "#figure(",
    `  image("${fig.fileName}", width: 100%),`,
    `  caption: [${escapedCaption}],`,
    `) <fig-${fig.key}>`
  ].join("\n");
}

function postProcessTypst(rawTypst, figures, inputPath) {
  let out = rawTypst.replace(/\r\n/g, "\n");

  // 1) Restaurer les virgules décimales françaises serrées en math Typst : 0","69424
  out = out.replace(
    new RegExp(`\\s*upright\\("${DEC_COMMA_SENTINEL}"\\)\\s*`, "g"),
    '","'
  );

  // 2) Restaurer les sauts de ligne issus de <br> dans les cellules de tableaux
  out = out.replace(new RegExp(`[ \\t]*${LINEBREAK_SENTINEL}[ \\t]*`, "g"), " #linebreak() ");

  // 3) Injecter les figures vectorielles SVG (Figure 1 .. Figure 8)
  for (const fig of figures) {
    const figureTypst = buildTypstFigureBlock(fig);
    out = out.replace(new RegExp(fig.token, "g"), figureTypst);
  }

  // 4) Transformer les tableaux Pandoc en tableaux académiques booktabs purs
  out = upgradeTablesToBooktabs(out);

  // 5) Réécrire les liens relatifs du dépôt vers GitHub
  out = rewriteRelativeLinksToGithub(out, inputPath);

  // 6) Valider/normaliser les #link(<label>) internes
  const linkCheck = validateAndNormalizeInternalLinks(out);
  out = linkCheck.typst;

  return {
    typst: out,
    brokenInternalLinksDisabled: linkCheck.brokenCount,
    normalizedInternalLinks: linkCheck.normalizedCount
  };
}

/* ============================================================================
 * 5. Contrôle d'intégrité Typst (0 Mermaid brut, 0 LaTeX brut, 0 marqueur)
 * ========================================================================== */

function assertNoRawArtifacts(typstBody, expectedFiguresCount) {
  // Retirer temporairement les blocs de code et les spans raw pour inspecter la prose
  const proseOnly = typstBody
    .replace(/```[\s\S]*?```/g, "")
    .replace(/`[^`\n]*`/g, "");

  const issues = [];

  if (/```mermaid\b/i.test(typstBody)) {
    issues.push("Bloc ```mermaid résiduel détecté dans le document Typst.");
  }
  if (/\bflowchart\s+(?:LR|TB|TD)\b/.test(proseOnly) || /\bsubgraph\s+\w+/.test(proseOnly)) {
    issues.push("Syntaxe Mermaid brute détectée dans la prose Typst.");
  }

  const latexLeakRe =
    /\\(?:times|le|leq|ge|geq|text|lceil|rceil|lfloor|rfloor|pmod|bmod|cdot|approx|equiv|pm|rightarrow|leftarrow|min|max|log|gcd|frac|sqrt|Theta|omega|varepsilon|mathbb)\b/;
  const latexMatch = proseOnly.match(latexLeakRe);
  if (latexMatch) {
    issues.push(`Commande LaTeX brute résiduelle détectée : "${latexMatch[0]}"`);
  }

  if (/\{,\}/.test(proseOnly)) {
    issues.push("Séparateur décimal LaTeX brut \"{,}\" détecté dans le Typst final.");
  }
  if (/<br\s*\/?>/i.test(proseOnly)) {
    issues.push("Balise HTML <br> non convertie détectée dans le Typst final.");
  }
  if (
    typstBody.includes("ARXIVSVGFIGUREPLACEHOLDER") ||
    typstBody.includes(LINEBREAK_SENTINEL) ||
    typstBody.includes(DEC_COMMA_SENTINEL)
  ) {
    issues.push("Marqueur interne temporaire non substitué détecté dans le Typst final.");
  }

  const injectedFigures = (typstBody.match(/#figure\(\s*\n\s*image\("fig-[a-z0-9-]+\.svg"/g) || []).length;
  if (injectedFigures !== expectedFiguresCount) {
    issues.push(
      `Nombre de figures SVG injectées (${injectedFigures}) différent du nombre attendu (${expectedFiguresCount}).`
    );
  }

  if (issues.length > 0) {
    throw new Error(
      `Échec du contrôle d'intégrité Typst avant compilation PDF :\n  - ${issues.join("\n  - ")}`
    );
  }
}

/* ============================================================================
 * 6. Assemblage main.typ, compilation Typst PDF / PNG & inspection basique
 * ========================================================================== */

function assembleMainTypst(meta, typstBody) {
  return [
    '#import "arxiv-template.typ": arxiv-article, blockquote, divider',
    "",
    "#show: arxiv-article.with(",
    `  title: [${meta.titleTypst}],`,
    `  subtitle: [${meta.subtitleTypst}],`,
    `  running-title: [${meta.runningTitleTypst}],`,
    "  author: [André-Guy Bruneau],",
    "  affiliation: [Monorepo de référence agbruneau/Fibonacci — Architecture logicielle & calcul multiprécision],",
    '  repo-url: "https://github.com/agbruneau/Fibonacci",',
    "  license-label: [Licence Apache-2.0],",
    "  date-fr: [15 décembre 2026],",
    "  running-right: [Preprint · 15 décembre 2026],",
    "  arxiv-stamp: [arXiv:2612.00025v1  \\[cs.DC\\]  15 Dec 2026  —  Solution Architecture Monograph (Preprint)],",
    `  abstract: [${meta.abstractTypst}],`,
    `  keywords: [${meta.keywordsTypst}],`,
    `  categories: [${meta.categoriesTypst}],`,
    "  show-toc: true,",
    "  toc-depth: 3,",
    ")",
    "",
    typstBody.trim(),
    ""
  ].join("\n");
}

function compileTypstPdf(typstBin, tmpWorkDir, mainTypPath, pdfPath) {
  fs.mkdirSync(path.dirname(pdfPath), { recursive: true });
  execFileSync(
    typstBin,
    ["compile", "--root", tmpWorkDir, mainTypPath, pdfPath],
    {
      stdio: ["ignore", "pipe", "pipe"],
      shell: false,
      windowsHide: true,
      timeout: 120_000
    }
  );
}

function compileTypstPngs(typstBin, tmpWorkDir, mainTypPath, pngDir) {
  fs.mkdirSync(pngDir, { recursive: true });
  for (const entry of fs.readdirSync(pngDir)) {
    if (/^page-\d+\.png$/i.test(entry)) {
      fs.unlinkSync(path.join(pngDir, entry));
    }
  }
  const outputPattern = path.join(pngDir, "page-{0p}.png");
  execFileSync(
    typstBin,
    [
      "compile",
      "--root",
      tmpWorkDir,
      "--format",
      "png",
      "--ppi",
      "150",
      mainTypPath,
      outputPattern
    ],
    {
      stdio: ["ignore", "pipe", "pipe"],
      shell: false,
      windowsHide: true,
      timeout: 180_000
    }
  );
  return fs
    .readdirSync(pngDir)
    .filter((f) => /^page-\d+\.png$/i.test(f))
    .sort();
}

export function inspectPdfBasic(pdfPath) {
  if (!fs.existsSync(pdfPath)) {
    throw new Error(`Le fichier PDF n'a pas été créé : ${pdfPath}`);
  }
  const buf = fs.readFileSync(pdfPath);
  const header = buf.subarray(0, 5).toString("ascii");
  if (header !== "%PDF-") {
    throw new Error(`En-tête PDF invalide : "${header}"`);
  }
  const rawLatin = buf.toString("latin1");
  const pageMatches = rawLatin.match(/\/Type\s*\/Page\b(?!s)/g);
  const baseFonts = [
    ...new Set([...rawLatin.matchAll(/\/BaseFont\s*\/([^\s/[\]<>()]+)/g)].map((m) => m[1]))
  ];
  const hasNewComputerModern = baseFonts.some((f) =>
    /NewCM(?:10|Math|08|Sans|Mono)|NewComputerModern/i.test(f)
  );
  return {
    bytes: buf.length,
    pages: pageMatches ? pageMatches.length : 0,
    baseFonts,
    hasNewComputerModern
  };
}

/* ============================================================================
 * 7. Orchestration principale
 * ========================================================================== */

function main() {
  const opts = parseArgs(process.argv.slice(2));
  if (!fs.existsSync(opts.input)) {
    throw new Error(`Fichier source introuvable : ${opts.input}`);
  }
  if (!fs.existsSync(TEMPLATE_PATH)) {
    throw new Error(`Gabarit Typst introuvable : ${TEMPLATE_PATH}`);
  }

  const pandocBin = findPandoc();
  const typstBin = findTypst();
  const diagramsMap = loadDiagramsMap(opts.diagrams);

  const rawMarkdown = fs
    .readFileSync(opts.input, "utf8")
    .replace(/^\uFEFF/, "")
    .replace(/\r\n/g, "\n");

  // Étape 1 : métadonnées dynamiques + nettoyage en-tête web / TDM manuelle
  const meta = buildDocumentMetadata(rawMarkdown, opts.input);
  const cleanedMd = stripWebHeaderAndManualToc(rawMarkdown);

  // Étape 2 : substitution SVG (thème papier clair arXiv) + suppression Mermaid
  const { markdown: mdWithSvgTokens, figures } = replaceSvgAndMermaid(
    cleanedMd,
    diagramsMap,
    opts.allowUnmarkedMermaid
  );

  // Étape 3 : virgules décimales {,} en math, <br> et promotion des titres
  const preprocessedMd = transformMarkdownStructure(mdWithSvgTokens);

  // Étape 4 : conversion Markdown GFM -> Typst via Pandoc 3.14
  const rawTypst = runPandocToTypst(pandocBin, preprocessedMd);

  // Étape 5 : post-traitement Typst (figures, booktabs, liens GitHub & ancres)
  const {
    typst: typstBody,
    brokenInternalLinksDisabled,
    normalizedInternalLinks
  } = postProcessTypst(rawTypst, figures, opts.input);

  // Étape 6 : contrôle d'intégrité (0 Mermaid, 0 LaTeX brut, N/N SVG)
  assertNoRawArtifacts(typstBody, figures.length);

  // Étape 7 : assemblage complet + compilation Typst dans os.tmpdir()
  const fullTypst = assembleMainTypst(meta, typstBody);
  const tmpWorkDir = fs.mkdtempSync(path.join(os.tmpdir(), "sad-arxiv-typst-"));
  const tmpTemplatePath = path.join(tmpWorkDir, "arxiv-template.typ");
  const tmpMainPath = path.join(tmpWorkDir, "main.typ");
  const targetPdfPath = opts.dryRun
    ? path.join(tmpWorkDir, "dry-run.pdf")
    : opts.output;

  try {
    fs.copyFileSync(TEMPLATE_PATH, tmpTemplatePath);
    for (const fig of figures) {
      fs.writeFileSync(path.join(tmpWorkDir, fig.fileName), fig.svgLight, "utf8");
    }
    fs.writeFileSync(tmpMainPath, fullTypst, "utf8");

    if (opts.keepTyp) {
      fs.mkdirSync(path.dirname(opts.keepTyp), { recursive: true });
      fs.writeFileSync(opts.keepTyp, fullTypst, "utf8");
    }

    compileTypstPdf(typstBin, tmpWorkDir, tmpMainPath, targetPdfPath);
    const stats = inspectPdfBasic(targetPdfPath);

    let pngFiles = [];
    if (opts.renderPngDir) {
      pngFiles = compileTypstPngs(typstBin, tmpWorkDir, tmpMainPath, opts.renderPngDir);
    }

    const modeLabel = opts.dryRun ? "[DRY-RUN]" : "[OK]";
    console.log(
      `${modeLabel} PDF arXiv généré : ${opts.dryRun ? "(temporaire nettoyé)" : targetPdfPath}`
    );
    console.log(
      `  Source : ${path.relative(REPO_ROOT, opts.input).replace(/\\/g, "/")} | ` +
        `Pages : ${stats.pages} | Taille : ${(stats.bytes / 1024).toFixed(1)} Kio | ` +
        `SVG injectés : ${figures.length} | NewComputerModern : ${stats.hasNewComputerModern ? "oui" : "non"}`
    );
    console.log(
      `  Outils : Pandoc (${path.basename(pandocBin)}) + Typst (${path.basename(typstBin)}) | ` +
        `Ancres normalisées : ${normalizedInternalLinks} | Ancres désactivées : ${brokenInternalLinksDisabled}`
    );
    if (pngFiles.length > 0) {
      console.log(
        `  PNG 150 PPI : ${pngFiles.length} page(s) exportée(s) dans ${opts.renderPngDir}`
      );
    }
  } finally {
    fs.rmSync(tmpWorkDir, { recursive: true, force: true });
  }
}

const isEntrypoint =
  process.argv[1] && path.resolve(process.argv[1]) === path.resolve(__filename);

if (isEntrypoint) {
  try {
    main();
  } catch (err) {
    const detail =
      err && typeof err === "object" && "stderr" in err && err.stderr
        ? `${err.message}\n${String(err.stderr).trim()}`
        : err instanceof Error
          ? err.message
          : String(err);
    console.error(`[ERREUR] ${detail}`);
    process.exit(1);
  }
}

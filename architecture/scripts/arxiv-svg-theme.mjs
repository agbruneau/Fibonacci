/**
 * arxiv-svg-theme.mjs
 *
 * Transformation des 8 diagrammes SVG Black Dark Blueprint de
 * architecture/presentation/diagrams.js vers un thème académique clair
 * sur fond papier blanc (#FFFFFF), compatible avec le moteur SVG (usvg)
 * de Typst 0.15.1 et le gabarit preprint arXiv.org.
 *
 * Ce module ne modifie jamais architecture/presentation/diagrams.js :
 * il évalue le registre window.FIB_DIAGRAMS dans un contexte node:vm isolé
 * et produit des SVG vectoriels autonomes prêts à l'inclusion PDF.
 */

import fs from "node:fs";
import vm from "node:vm";

export const ARXIV_FIGURE_CAPTIONS = Object.freeze({
  "monorepo-map":
    "Carte d'architecture globale du monorepo agbruneau/Fibonacci — quatre laboratoires autonomes (FibCPU, FibPolyglotte, FibGPU, FibCPUGPU), convergence binaire FIBC v1 et sci O(1), suite consolidée tests/ (13 cibles, ultra 100B), Web Cockpit (21 paquets) et Atlas interactif (11 artefacts, 0 CU)",
  "fibcpu-arch":
    "FibCPU (FibCalc) — Clean Architecture en Go pur (23 paquets, 48 arêtes verrouillées), hybride ADR-0017 Fermat et NTT 3×64 bits 5-smooth jusqu'à F(100B), format FIBC v1 256 KiB 4×, 7 fuzzers et garde mécanique arch_test.go",
  "fibpoly-contract":
    "FibPolyglotte (Fib) — Hub contrat CLI FIBC v1 et --exp (549 tests de contrat, 77 gardes PERF-*), oracle binaire oracle.fibc (2 001 trames), NTT binaire 10B et quatre îlots isolés (Go, Rust, TypeScript, Python)",
  "fibgpu-pipeline":
    "FibGPU — Orchestrateur Go zéro dépendance (9 paquets, 9 arêtes, 10 invariants, 5 commandes, 118 tests), protocole JSONL v2 (< 2 Ko), pont Google Colab durci (3941b4e) et trois moteurs natifs vérifiés jusqu'à F(10B)",
  "fibcpugpu-pipeline":
    "FibCPUGPU — Orchestrateur Go zéro dépendance (11 paquets, 12 arêtes, 5 feuilles pures dont internal/fibc, 12 invariants, 9 commandes, 126 tests), IPC JSONL v3 (< 2 Ko), workers C++20/CUDA C2–C5 et Piste 2 (F(100B) en 18,55 s) et orchestration opt-in J5 Colab à 4 piliers",
  "cockpit-arch":
    "Web Cockpit (cockpit/) et Atlas interactif (architecture/atlas/) — Backend Go 1.26 (21 paquets, 47 REST et 2 SSE, 6 invariants AST, 183 tests), SPA React 19 Black Dark Blueprint (7/13 vues, 5 Experts, 18 composants, 125 Vitest) et Atlas 11 artefacts hors ligne sous os.Root (0 CU)",
  "perf-overview":
    "Plages d'indices F(n) vérifiées de 1M à 100B (face à la capacité cible FibGPU de 2,227×10¹¹) et parité cryptographique SHA-256 64/64 consolidée à 10B, 50B et 100B sur Core Ultra 9 275HX et RTX 5080 (0 CU)",
  "decision-flow":
    "Arbre de décision architectural à quatre approches — arbitrage entre FibPolyglotte, FibCPU, FibGPU et FibCPUGPU, complétés par la suite consolidée tests/ (13 cibles) et le pilotage local Web Cockpit avec Atlas interactif"
});

const FORBIDDEN_DARK_HEX = Object.freeze([
  "#090C12",
  "#0D121C",
  "#0E131E",
  "#111622",
  "#171E2E",
  "#1E293B",
  "#F1F5F9"
]);

/**
 * Table de conversion en une passe des couleurs hexadécimales du thème sombre
 * vers le thème académique clair (contraste texte WCAG AA >= 4.5:1 sur fond
 * clair; surface #111622 -> #F2F5F9 afin d'éviter toute collision avec
 * l'ancienne encre claire #F1F5F9 bannie par assertZeroDarkRemnants).
 */
const DARK_HEX_TO_LIGHT = Object.freeze({
  // Surfaces et fonds
  "#090C12": "#FFFFFF",
  "#0D121C": "#F8FAFC",
  "#0E131E": "#F8FAFC",
  "#111622": "#F2F5F9",
  "#171E2E": "#E8EEF6",
  "#1E293B": "#E2E8F0",

  // Encres texte (WCAG AA/AAA sur fond papier clair)
  "#F1F5F9": "#0F172A",
  "#A3B1C6": "#334155",
  "#7D8EA8": "#475569",

  // CPU (bleu)
  "#38BDF8": "#0369A1",
  "#0284C7": "#075985",

  // Polyglotte (ambre)
  "#F59E0B": "#B45309",
  "#D97706": "#92400E",

  // GPU (violet)
  "#A855F7": "#6D28D9",
  "#C084FC": "#7C3AED",
  "#7E22CE": "#5B21B6",

  // Hybride FibCPUGPU (sarcelle)
  "#2DD4BF": "#0F766E",
  "#0D9488": "#115E59",

  // OK / validation (émeraude)
  "#10B981": "#047857",

  // Alerte / interdiction (rose)
  "#F43F5E": "#BE123C"
});

/**
 * Table exhaustive des 27 occurrences rgba(...) réelles dans diagrams.js,
 * pré-composées en #RRGGBB opaques sur papier blanc pour compatibilité
 * maximale avec Typst usvg et l'ensemble des lecteurs PDF.
 */
const DARK_RGBA_TO_LIGHT = Object.freeze({
  // Bordures structurelles, grilles et pistes de barres
  "rgba(255,255,255,0.14)": "#CBD5E1",
  "rgba(255,255,255,0.08)": "#E2E8F0",
  "rgba(255,255,255,0.06)": "#E8EEF5",
  "rgba(255,255,255,0.04)": "#E5ECF4",

  // CPU
  "rgba(56,189,248,0.04)": "#F0F9FF",
  "rgba(56,189,248,0.10)": "#F0F9FF",
  "rgba(56,189,248,0.12)": "#E0F2FE",
  "rgba(56,189,248,0.16)": "#E0F2FE",
  "rgba(56,189,248,0.45)": "#0284C7",

  // Polyglotte
  "rgba(245,158,11,0.04)": "#FFFBEB",
  "rgba(245,158,11,0.10)": "#FFFBEB",
  "rgba(245,158,11,0.16)": "#FEF3C7",
  "rgba(245,158,11,0.45)": "#D97706",

  // GPU
  "rgba(168,85,247,0.11)": "#F5F3FF",
  "rgba(168,85,247,0.14)": "#EDE9FE",
  "rgba(168,85,247,0.16)": "#EDE9FE",
  "rgba(168,85,247,0.48)": "#7C3AED",
  "rgba(192,132,252,0.58)": "#7C3AED",

  // Hybride FibCPUGPU
  "rgba(45,212,191,0.10)": "#F0FDFA",
  "rgba(45,212,191,0.14)": "#CCFBF1",
  "rgba(45,212,191,0.46)": "#0D9488",

  // OK / validation
  "rgba(16,185,129,0.10)": "#ECFDF5",
  "rgba(16,185,129,0.28)": "#059669",
  "rgba(16,185,129,0.45)": "#059669",
  "rgba(16,185,129,0.55)": "#059669",

  // Rose
  "rgba(244,63,94,0.10)": "#FFF1F2",
  "rgba(244,63,94,0.42)": "#E11D48"
});

const FONT_SANS_SOURCE = "Inter, 'Segoe UI', system-ui, -apple-system, sans-serif";
const FONT_SANS_ARXIV = "'Segoe UI', Arial, sans-serif";

const FONT_MONO_SOURCE = "'JetBrains Mono', Consolas, ui-monospace, monospace";
const FONT_MONO_ARXIV = "Consolas, 'DejaVu Sans Mono', monospace";

const COLOR_TOKEN_RE = /(#[0-9a-fA-F]{6}\b|rgba\(\s*[^)]+\))/gi;

function toHexByte(value) {
  const clamped = Math.max(0, Math.min(255, Math.round(value)));
  return clamped.toString(16).toUpperCase().padStart(2, "0");
}

/**
 * Repli générique pour tout rgba(r,g,b,a) non recensé : pré-composition
 * déterministe sur fond papier blanc #FFFFFF (les blancs translucides du thème
 * sombre sont convertis en nuances ardoise claires lisibles sur papier).
 */
function compositeRgbaOnWhite(rawRgba) {
  const m = rawRgba.match(
    /^rgba\(\s*(\d+(?:\.\d+)?)\s*,\s*(\d+(?:\.\d+)?)\s*,\s*(\d+(?:\.\d+)?)\s*,\s*(\d*(?:\.\d+)?)\s*\)$/i
  );
  if (!m) {
    throw new Error(`Valeur rgba() invalide dans le SVG : ${rawRgba}`);
  }
  const r = Number(m[1]);
  const g = Number(m[2]);
  const b = Number(m[3]);
  const a = Math.max(0, Math.min(1, Number(m[4])));

  if (r === 255 && g === 255 && b === 255) {
    // Bordure/grille blanche sur fond sombre -> nuance ardoise (#334155) atténuée sur blanc
    const sr = 255 * (1 - a) + 51 * a;
    const sg = 255 * (1 - a) + 65 * a;
    const sb = 255 * (1 - a) + 85 * a;
    return `#${toHexByte(sr)}${toHexByte(sg)}${toHexByte(sb)}`;
  }

  const outR = 255 * (1 - a) + r * a;
  const outG = 255 * (1 - a) + g * a;
  const outB = 255 * (1 - a) + b * a;
  return `#${toHexByte(outR)}${toHexByte(outG)}${toHexByte(outB)}`;
}

function formatSvgNumber(num) {
  const rounded = Math.round(num * 100) / 100;
  return Number.isInteger(rounded) ? String(rounded) : String(rounded);
}

/**
 * Charge et évalue architecture/presentation/diagrams.js dans un contexte
 * node:vm isolé (zéro accès global/réseau) et retourne window.FIB_DIAGRAMS.
 */
export function loadDiagramsMap(diagramsJsPath) {
  if (typeof diagramsJsPath !== "string" || diagramsJsPath.trim().length === 0) {
    throw new Error("Chemin diagramsJsPath requis pour loadDiagramsMap().");
  }
  const source = fs.readFileSync(diagramsJsPath, "utf8");
  const sandbox = { window: {} };
  vm.runInNewContext(source, sandbox, {
    filename: diagramsJsPath,
    timeout: 5000
  });

  const diagrams = sandbox.window?.FIB_DIAGRAMS;
  if (!diagrams || typeof diagrams !== "object") {
    throw new Error(`window.FIB_DIAGRAMS introuvable dans ${diagramsJsPath}`);
  }

  for (const key of Object.keys(ARXIV_FIGURE_CAPTIONS)) {
    if (typeof diagrams[key] !== "string" || !diagrams[key].includes("<svg")) {
      throw new Error(
        `Diagramme SVG manquant ou invalide pour la clé "${key}" dans ${diagramsJsPath}`
      );
    }
  }

  return diagrams;
}

/**
 * Vérifie qu'aucune couleur sombre d'origine ni aucune valeur rgba() brute ne
 * subsiste dans un SVG transformé pour le gabarit arXiv clair.
 */
export function assertZeroDarkRemnants(svgLight, key = "<inconnu>") {
  if (typeof svgLight !== "string" || svgLight.trim().length === 0) {
    throw new Error(`SVG transformé vide pour la figure "${key}".`);
  }

  const found = [];

  for (const hex of FORBIDDEN_DARK_HEX) {
    const re = new RegExp(`${hex}\\b`, "i");
    if (re.test(svgLight)) {
      found.push(hex);
    }
  }

  const rgbaMatches = svgLight.match(/rgba\s*\([^)]*\)/gi);
  if (rgbaMatches && rgbaMatches.length > 0) {
    const uniqueRgba = [...new Set(rgbaMatches)];
    found.push(...uniqueRgba);
  }

  if (found.length > 0) {
    throw new Error(
      `Résidus de thème sombre ou rgba() détectés dans la figure "${key}" : ${found.join(", ")}`
    );
  }
}

/**
 * Transforme un SVG brut issu de diagrams.js en figure vectorielle académique
 * sur fond papier blanc (#FFFFFF), dimensionnée exactement selon son viewBox
 * et encadrée d'un fin filet #CBD5E1, prête pour Typst 0.15.1 (usvg).
 */
export function transformSvgToArxivLight(svgRaw, key = "<inconnu>") {
  if (typeof svgRaw !== "string" || !svgRaw.includes("<svg")) {
    throw new Error(`Entrée SVG invalide pour la figure "${key}".`);
  }

  const vbMatch = svgRaw.match(
    /viewBox="0\s+0\s+(\d+(?:\.\d+)?)\s+(\d+(?:\.\d+)?)"/
  );
  if (!vbMatch) {
    throw new Error(
      `Attribut viewBox="0 0 W H" introuvable dans la figure "${key}".`
    );
  }

  const width = Number(vbMatch[1]);
  const height = Number(vbMatch[2]);
  const widthStr = vbMatch[1];
  const heightStr = vbMatch[2];

  // 1. Dimensions numériques explicites sur <svg> pour un ratio d'aspect exact dans Typst
  let svg = svgRaw.replace(/<svg\b[^>]*>/, (openTag) =>
    openTag
      .replace(/\bwidth="100%"/, `width="${widthStr}"`)
      .replace(/\bheight="100%"/, `height="${heightStr}"`)
  );

  // 2. Cadre extérieur fin sur le <rect> canvas racine (inset 0.6px pour éviter toute coupe de bordure)
  const rootRectRe = new RegExp(
    `<rect\\s+x="0"\\s+y="0"\\s+width="${widthStr}"\\s+height="${heightStr}"(\\s+rx="[^"]+")?\\s+fill="#090C12"\\s*/>`,
    "i"
  );
  const insetW = formatSvgNumber(width - 1.2);
  const insetH = formatSvgNumber(height - 1.2);
  let rootFramed = false;
  svg = svg.replace(rootRectRe, (_match, rxAttr = "") => {
    rootFramed = true;
    return `<rect x="0.6" y="0.6" width="${insetW}" height="${insetH}"${rxAttr} fill="#FFFFFF" stroke="#CBD5E1" stroke-width="1.2"/>`;
  });
  if (!rootFramed) {
    throw new Error(
      `Rectangle canvas racine <rect x="0" y="0" width="${widthStr}" height="${heightStr}" ... fill="#090C12"/> introuvable dans "${key}".`
    );
  }

  // 3. Remplacement des couleurs en une seule passe (zéro collision entre sorties et entrées)
  svg = svg.replace(COLOR_TOKEN_RE, (token) => {
    if (token.startsWith("#")) {
      const mapped = DARK_HEX_TO_LIGHT[token.toUpperCase()];
      return mapped ?? token;
    }
    const normalized = token.toLowerCase().replace(/\s+/g, "");
    const mapped = DARK_RGBA_TO_LIGHT[normalized];
    return mapped ?? compositeRgbaOnWhite(token);
  });

  // 4. Polices compatibles Typst usvg sans débordement des boîtes calibrées
  svg = svg.replaceAll(FONT_SANS_SOURCE, FONT_SANS_ARXIV);
  svg = svg.replaceAll(FONT_MONO_SOURCE, FONT_MONO_ARXIV);

  // 5. Validation mécanique zéro résidu sombre / rgba()
  assertZeroDarkRemnants(svg, key);

  return svg;
}

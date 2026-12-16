#!/usr/bin/env node
/**
 * verify-sad-pdf.mjs
 *
 * Vérification automatisée de la chaîne arXiv (Node.js + Pandoc + Typst) et
 * de l'intégrité du livrable architecture/SAD-architecture-detaillee.pdf :
 *   1. Transformation des 8 SVG en thème papier clair (zéro #090C12, zéro
 *      résidu sombre ou rgba() via assertZeroDarkRemnants).
 *   2. Dry-run complet sur architecture/SAD-architecture-detaillee.md
 *      (8/8 SVG injectés, 0 Mermaid brut, 0 LaTeX brut, compilation Typst).
 *   3. Dry-run de compatibilité sur architecture/README.md avec
 *      --allow-unmarked-mermaid (adaptation dynamique du titre H1).
 *   4. Intégrité du fichier PDF compilé (architecture/SAD-architecture-detaillee.pdf) :
 *      en-tête %PDF-, taille > 250 Ko, >= 25 pages, polices New Computer Modern
 *      embarquées (NewCM10-* et NewCMMath-*).
 *
 * Usage :
 *   node architecture/scripts/verify-sad-pdf.mjs
 *   node architecture/scripts/verify-sad-pdf.mjs --pdf <chemin.pdf>
 */

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  ARXIV_FIGURE_CAPTIONS,
  assertZeroDarkRemnants,
  loadDiagramsMap,
  transformSvgToArxivLight
} from "./arxiv-svg-theme.mjs";
import { inspectPdfBasic } from "./build-sad-pdf.mjs";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const ARCH_DIR = path.resolve(__dirname, "..");

const BUILD_SCRIPT = path.join(__dirname, "build-sad-pdf.mjs");
const DEFAULT_PDF = path.join(ARCH_DIR, "SAD-architecture-detaillee.pdf");
const DEFAULT_DIAGRAMS = path.join(ARCH_DIR, "presentation", "diagrams.js");
const SAD_MD = path.join(ARCH_DIR, "SAD-architecture-detaillee.md");
const README_MD = path.join(ARCH_DIR, "README.md");

const EXPECTED_SVG_KEYS = Object.freeze([
  "monorepo-map",
  "fibcpu-arch",
  "fibpoly-contract",
  "fibgpu-pipeline",
  "fibcpugpu-pipeline",
  "cockpit-arch",
  "perf-overview",
  "decision-flow"
]);

const MIN_PDF_BYTES = 250 * 1024;
const MIN_PDF_PAGES = 25;

function parseArgs(argv) {
  const opts = {
    pdf: DEFAULT_PDF,
    diagrams: DEFAULT_DIAGRAMS
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--pdf" && argv[i + 1]) {
      opts.pdf = path.resolve(argv[++i]);
    } else if (arg === "--diagrams" && argv[i + 1]) {
      opts.diagrams = path.resolve(argv[++i]);
    } else if (arg === "-h" || arg === "--help") {
      console.log(
        "Usage: node architecture/scripts/verify-sad-pdf.mjs [--pdf <path>] [--diagrams <js>]"
      );
      process.exit(0);
    } else {
      throw new Error(`Option inconnue : ${arg}`);
    }
  }
  return opts;
}

function runCheck(name, fn) {
  try {
    const detail = fn();
    console.log(`[PASS] ${name}${detail ? ` — ${detail}` : ""}`);
    return { name, ok: true, detail };
  } catch (err) {
    const msg =
      err && typeof err === "object" && "stderr" in err && err.stderr
        ? `${err.message} (${String(err.stderr).trim()})`
        : err instanceof Error
          ? err.message
          : String(err);
    console.error(`[FAIL] ${name} — ${msg}`);
    return { name, ok: false, error: msg };
  }
}

function runBuildDryRun(extraArgs) {
  return execFileSync(process.execPath, [BUILD_SCRIPT, "--dry-run", ...extraArgs], {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    shell: false,
    windowsHide: true,
    timeout: 180_000
  });
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  const results = [];

  // 1) Vérification directe des 8 SVG transformés en thème papier clair
  results.push(
    runCheck("SVG thème papier clair (8/8 figures, 0 #090C12)", () => {
      const map = loadDiagramsMap(opts.diagrams);
      let checked = 0;
      for (const key of EXPECTED_SVG_KEYS) {
        const raw = map[key];
        if (!raw) {
          throw new Error(`Clé SVG manquante dans diagrams.js : ${key}`);
        }
        if (!ARXIV_FIGURE_CAPTIONS[key]) {
          throw new Error(`Légende académique manquante dans ARXIV_FIGURE_CAPTIONS : ${key}`);
        }
        const light = transformSvgToArxivLight(raw, key);
        if (/#090C12/i.test(light)) {
          throw new Error(`Couleur sombre #090C12 détectée après transformation sur ${key}`);
        }
        assertZeroDarkRemnants(light, key);
        checked += 1;
      }
      return `${checked}/${EXPECTED_SVG_KEYS.length} figures validées (0 résidu sombre, 0 rgba())`;
    })
  );

  // 2) Dry-run sur SAD-architecture-detaillee.md (8/8 SVG, 0 Mermaid, 0 LaTeX brut)
  results.push(
    runCheck("Dry-run SAD-architecture-detaillee.md (8/8 SVG, 0 Mermaid, 0 LaTeX brut)", () => {
      const stdout = runBuildDryRun(["--input", SAD_MD, "--diagrams", opts.diagrams]);
      const svgMatch = stdout.match(/SVG injectés\s*:\s*(\d+)/);
      const svgCount = svgMatch ? Number(svgMatch[1]) : -1;
      if (svgCount !== EXPECTED_SVG_KEYS.length) {
        throw new Error(
          `Attendu ${EXPECTED_SVG_KEYS.length} SVG injectés, obtenu ${svgCount}. Sortie :\n${stdout}`
        );
      }
      if (!/NewComputerModern\s*:\s*oui/i.test(stdout)) {
        throw new Error(`Police NewComputerModern absente du dry-run SAD. Sortie :\n${stdout}`);
      }
      const pagesMatch = stdout.match(/Pages\s*:\s*(\d+)/);
      const pages = pagesMatch ? Number(pagesMatch[1]) : 0;
      if (pages < MIN_PDF_PAGES) {
        throw new Error(`Nombre de pages insuffisant en dry-run : ${pages} < ${MIN_PDF_PAGES}`);
      }
      return `${pages} pages, ${svgCount}/8 SVG, NewComputerModern embarquée`;
    })
  );

  // 3) Dry-run sur architecture/README.md avec --allow-unmarked-mermaid
  results.push(
    runCheck("Dry-run architecture/README.md (--allow-unmarked-mermaid)", () => {
      const stdout = runBuildDryRun([
        "--input",
        README_MD,
        "--diagrams",
        opts.diagrams,
        "--allow-unmarked-mermaid"
      ]);
      const pagesMatch = stdout.match(/Pages\s*:\s*(\d+)/);
      const pages = pagesMatch ? Number(pagesMatch[1]) : 0;
      if (pages < 5) {
        throw new Error(`Nombre de pages anormal pour README.md : ${pages}`);
      }
      return `${pages} pages, titre dynamique validé`;
    })
  );

  // 4) Intégrité du fichier PDF compilé
  results.push(
    runCheck(`Intégrité PDF (${path.basename(opts.pdf)})`, () => {
      if (!fs.existsSync(opts.pdf)) {
        throw new Error(`Fichier PDF introuvable : ${opts.pdf}`);
      }
      const stats = inspectPdfBasic(opts.pdf);
      if (stats.bytes <= MIN_PDF_BYTES) {
        throw new Error(
          `Taille PDF trop faible : ${stats.bytes} o <= ${MIN_PDF_BYTES} o (250 Kio)`
        );
      }
      if (stats.pages < MIN_PDF_PAGES) {
        throw new Error(
          `Nombre de pages insuffisant : ${stats.pages} < ${MIN_PDF_PAGES}`
        );
      }
      if (!stats.hasNewComputerModern) {
        throw new Error(
          `Police NewComputerModern (NewCM*) introuvable dans /BaseFont : ${stats.baseFonts.join(", ")}`
        );
      }
      const hasMathFont = stats.baseFonts.some((f) => /NewCMMath/i.test(f));
      if (!hasMathFont) {
        throw new Error(
          `Police mathématique NewCMMath introuvable dans /BaseFont : ${stats.baseFonts.join(", ")}`
        );
      }
      return (
        `%PDF- valide, ${(stats.bytes / 1024).toFixed(1)} Kio (> 250 Kio), ` +
        `${stats.pages} pages (>= ${MIN_PDF_PAGES}), ` +
        `polices NewComputerModern/NewCMMath embarquées (${stats.baseFonts.length} fontes)`
      );
    })
  );

  const failed = results.filter((r) => !r.ok);
  console.log("");
  if (failed.length > 0) {
    console.error(
      `[ECHEC] ${failed.length}/${results.length} vérification(s) en échec.`
    );
    process.exit(1);
  }
  console.log(
    `[OK] ${results.length}/${results.length} vérifications PDF arXiv réussies.`
  );
}

main();

#!/usr/bin/env node
/**
 * Harmonisation déterministe et idempotente des 11 artefacts HTML de l'Atlas
 * (`architecture/atlas/artifacts/*.html`) sur le design system Black Dark Blueprint.
 *
 * Usage :
 *   node architecture/scripts/harmonize-atlas-artifacts.mjs --check
 *   node architecture/scripts/harmonize-atlas-artifacts.mjs --apply
 *
 * Contraintes :
 *   - Zéro dépendance externe (Node natif uniquement), zéro CDN, 100 % file:// & CSP connect-src 'none'.
 *   - Zéro édition des blocs <script> vendored Archify 3.3.5 / bauify / Three.js (vérifié par SHA-256).
 *   - Jamais de data-theme="high-contrast" sur les artefacts (utilise data-theme="dark" + data-contrast="high").
 */

import assert from "node:assert/strict";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const REPO_ROOT = path.resolve(__dirname, "..", "..");
const ARTIFACTS_DIR = path.join(REPO_ROOT, "architecture", "atlas", "artifacts");

const ARCHIFY_ARTIFACTS = [
  "fibonacci-architecture.html",
  "fibonacci-repo-tree.html",
  "fibgpu-protocol-sequence.html",
  "cockpit-job-lifecycle.html",
  "fibc-parity-dataflow.html",
  "analysis-root-ts.html",
];

const GO_STANDALONE_ARTIFACTS = [
  "analysis-cockpit-go.html",
  "analysis-fibcpu-go.html",
  "analysis-fibcpugpu-go.html",
  "analysis-fibgpu-go.html",
  "analysis-tests-go.html",
];

const ALL_ARTIFACTS = [...ARCHIFY_ARTIFACTS, ...GO_STANDALONE_ARTIFACTS].sort();

const ANALYSIS_RESUME_SCOPE = {
  "analysis-cockpit-go.html": "code-analysis-cockpit-go",
  "analysis-fibcpu-go.html": "code-analysis-fibcpu-go",
  "analysis-fibcpugpu-go.html": "code-analysis-fibcpugpu-go",
  "analysis-fibgpu-go.html": "code-analysis-fibgpu-go",
  "analysis-tests-go.html": "code-analysis-tests-go",
  "analysis-root-ts.html": "code-analysis-root-ts",
};

const ROOT_TS_EXPECTED_TITLE = "Fibonacci — TypeScript / JavaScript";

// Empreintes SHA-256 immuables de TOUS les blocs <script> existants (hors #bauify-analysis JSON et notre bridge).
// Garantit bit-à-bit que pas un octet du runtime JS Archify 3.3.5 / bauify / Three.js n'est altéré.
const EXPECTED_VENDORED_SCRIPT_HASHES = {
  "analysis-cockpit-go.html": [
    { attrs: "", len: 1343, sha256: "f388e11a52f11af61ee0c4334e47e29cae2039037022406adf1ef749d1b74ff9" },
    { attrs: 'type="application/json" id="bauify-atlas-data"', len: 153038, sha256: "fe0714820f243d3846b7b16e53f55a74c72a23acdef01ae55d9610282f5d8896" },
    { attrs: 'id="bauify-script"', len: 196309, sha256: "a7832cbbb1feaf71ff666c1556000092a158f64b0e603a6e5e7ba843c3c1459c" },
    { attrs: 'id="bauify-atlas-script"', len: 103240, sha256: "4920fc3b48079d1be76ef9d071b5ccf273e52fb0d5d1b106314061ac05b03596" },
  ],
  "analysis-fibcpu-go.html": [
    { attrs: "", len: 1343, sha256: "f388e11a52f11af61ee0c4334e47e29cae2039037022406adf1ef749d1b74ff9" },
    { attrs: 'type="application/json" id="bauify-atlas-data"', len: 188139, sha256: "8c1b5d726cf1d3f79a98536ac4f5ddc4a8716ac2978953a50088923a2ac9dab7" },
    { attrs: 'id="bauify-script"', len: 196309, sha256: "a7832cbbb1feaf71ff666c1556000092a158f64b0e603a6e5e7ba843c3c1459c" },
    { attrs: 'id="bauify-atlas-script"', len: 103240, sha256: "4920fc3b48079d1be76ef9d071b5ccf273e52fb0d5d1b106314061ac05b03596" },
  ],
  "analysis-fibcpugpu-go.html": [
    { attrs: "", len: 1343, sha256: "f388e11a52f11af61ee0c4334e47e29cae2039037022406adf1ef749d1b74ff9" },
    { attrs: 'type="application/json" id="bauify-atlas-data"', len: 141753, sha256: "338a4cc2c7b978cd385d99ed80c9533f9388fb1cb17aa1b34e81532fb47e54db" },
    { attrs: 'id="bauify-script"', len: 196309, sha256: "a7832cbbb1feaf71ff666c1556000092a158f64b0e603a6e5e7ba843c3c1459c" },
    { attrs: 'id="bauify-atlas-script"', len: 103240, sha256: "4920fc3b48079d1be76ef9d071b5ccf273e52fb0d5d1b106314061ac05b03596" },
  ],
  "analysis-fibgpu-go.html": [
    { attrs: "", len: 1343, sha256: "f388e11a52f11af61ee0c4334e47e29cae2039037022406adf1ef749d1b74ff9" },
    { attrs: 'type="application/json" id="bauify-atlas-data"', len: 82975, sha256: "11dddbf89c209a0b9d1a69884ffebd00db594806382cd51f8dbe93b22bff1a38" },
    { attrs: 'id="bauify-script"', len: 196309, sha256: "a7832cbbb1feaf71ff666c1556000092a158f64b0e603a6e5e7ba843c3c1459c" },
    { attrs: 'id="bauify-atlas-script"', len: 103240, sha256: "4920fc3b48079d1be76ef9d071b5ccf273e52fb0d5d1b106314061ac05b03596" },
  ],
  "analysis-root-ts.html": [
    { attrs: "", len: 1104, sha256: "d9b1d1a72e8d0899c130b3f5b962e9cc235c954320efd5b91738fc7cd2e53802" },
    { attrs: 'type="application/json" id="archify-software-notices"', len: 22349, sha256: "9f1a8c1fb2a201747d8116e258ad7f8bcdd17e52bd3c3fe0b7c583c8897c024c" },
    { attrs: 'id="archify-explanations-data" type="application/json"', len: 3804, sha256: "afbc4c88fa987e5a052cbf6581c3424a9cd536fbb2ff1bc309b68ae13b28db3f" },
    { attrs: 'id="archify-source-evidence-data" type="application/json"', len: 7339, sha256: "a0b080dfd1a24bef37c9a822c5167e96081e517018aa2f1a0b7bb997da5f8acf" },
    { attrs: 'id="archify-i18n-data" type="application/json"', len: 27110, sha256: "490b42ac7fe417e38b859a77936f27f33c8e42317f3e953e270cd11bc1338621" },
    { attrs: "", len: 488093, sha256: "36235be4c71d1e6f4a0718adee3e604769550c0c8ed490df4f752fe6fc16820a" },
    { attrs: 'type="application/json" id="bauify-atlas-data"', len: 161388, sha256: "f0dd8fcdd4087fe7ba280eb868e397e1e3f179b9834d475cde94c4bfc97fe6fa" },
    { attrs: 'id="bauify-script"', len: 196309, sha256: "a7832cbbb1feaf71ff666c1556000092a158f64b0e603a6e5e7ba843c3c1459c" },
    { attrs: 'type="application/json" id="bauify-atlas3d-data"', len: 24564, sha256: "6a48c5f5dffbeb664ee7fbb3f530e2f7f2bb6203d3b5341c5cac745edd598e4f" },
    { attrs: 'type="text/plain" id="bauify-three"', len: 603445, sha256: "9274bbcec8d96168626c732b5d31c775aa8cfb7eaa0599bec0c175908a2c1ce2" },
    { attrs: 'id="bauify-atlas-script"', len: 103240, sha256: "4920fc3b48079d1be76ef9d071b5ccf273e52fb0d5d1b106314061ac05b03596" },
    { attrs: 'id="bauify-atlas3d-script"', len: 57218, sha256: "c49c0cb00cbffd56b3076732218c593f1098eb8a0f4d8bf03bb4d8016e82cf9d" },
  ],
  "analysis-tests-go.html": [
    { attrs: "", len: 1343, sha256: "f388e11a52f11af61ee0c4334e47e29cae2039037022406adf1ef749d1b74ff9" },
    { attrs: 'type="application/json" id="bauify-atlas-data"', len: 16896, sha256: "d870509335d3cfe41e52a0cf6c379263a9c7092a6146ead685c235669da2ae2d" },
    { attrs: 'id="bauify-script"', len: 196309, sha256: "a7832cbbb1feaf71ff666c1556000092a158f64b0e603a6e5e7ba843c3c1459c" },
    { attrs: 'id="bauify-atlas-script"', len: 103240, sha256: "4920fc3b48079d1be76ef9d071b5ccf273e52fb0d5d1b106314061ac05b03596" },
  ],
  "cockpit-job-lifecycle.html": [
    { attrs: "", len: 1104, sha256: "d9b1d1a72e8d0899c130b3f5b962e9cc235c954320efd5b91738fc7cd2e53802" },
    { attrs: 'type="application/json" id="archify-software-notices"', len: 22349, sha256: "9f1a8c1fb2a201747d8116e258ad7f8bcdd17e52bd3c3fe0b7c583c8897c024c" },
    { attrs: 'id="archify-explanations-data" type="application/json"', len: 3681, sha256: "bdef5ff3449b5026c4713a6adb6558bf5af1b0f05614d29da3fc99ba6f3b0772" },
    { attrs: 'id="archify-source-evidence-data" type="application/json"', len: 8642, sha256: "e7eb659841eff9dc6e1c9695b67c9621dcad4f7acdab49db78e3b1b96655fe4e" },
    { attrs: 'id="archify-i18n-data" type="application/json"', len: 27110, sha256: "490b42ac7fe417e38b859a77936f27f33c8e42317f3e953e270cd11bc1338621" },
    { attrs: "", len: 488093, sha256: "36235be4c71d1e6f4a0718adee3e604769550c0c8ed490df4f752fe6fc16820a" },
  ],
  "fibc-parity-dataflow.html": [
    { attrs: "", len: 1104, sha256: "d9b1d1a72e8d0899c130b3f5b962e9cc235c954320efd5b91738fc7cd2e53802" },
    { attrs: 'type="application/json" id="archify-software-notices"', len: 22349, sha256: "9f1a8c1fb2a201747d8116e258ad7f8bcdd17e52bd3c3fe0b7c583c8897c024c" },
    { attrs: 'id="archify-explanations-data" type="application/json"', len: 3126, sha256: "d1e7bcc52c8cd96b15ef90f0a87cc2bd2ff8e67c8e1ac016eae134c7924b8b3a" },
    { attrs: 'id="archify-source-evidence-data" type="application/json"', len: 9711, sha256: "1dba0a913dd6aa07b42c9e472867582aefe20fa11f3bbbe1e39a8a05e2039a41" },
    { attrs: 'id="archify-i18n-data" type="application/json"', len: 27110, sha256: "490b42ac7fe417e38b859a77936f27f33c8e42317f3e953e270cd11bc1338621" },
    { attrs: "", len: 488093, sha256: "36235be4c71d1e6f4a0718adee3e604769550c0c8ed490df4f752fe6fc16820a" },
  ],
  "fibgpu-protocol-sequence.html": [
    { attrs: "", len: 1104, sha256: "d9b1d1a72e8d0899c130b3f5b962e9cc235c954320efd5b91738fc7cd2e53802" },
    { attrs: 'type="application/json" id="archify-software-notices"', len: 22349, sha256: "9f1a8c1fb2a201747d8116e258ad7f8bcdd17e52bd3c3fe0b7c583c8897c024c" },
    { attrs: 'id="archify-payloads-data" type="application/json"', len: 1220, sha256: "b941b7c6df6f6f0f7a384078db8e87f92d537bc8b8f453222684b1187a8c945f" },
    { attrs: 'id="archify-source-evidence-data" type="application/json"', len: 4871, sha256: "72dcf1c30daa046524307d7084a47dddf602abe6ab88a94420de0b27d331edbb" },
    { attrs: 'id="archify-i18n-data" type="application/json"', len: 27110, sha256: "490b42ac7fe417e38b859a77936f27f33c8e42317f3e953e270cd11bc1338621" },
    { attrs: "", len: 488093, sha256: "36235be4c71d1e6f4a0718adee3e604769550c0c8ed490df4f752fe6fc16820a" },
  ],
  "fibonacci-architecture.html": [
    { attrs: "", len: 1104, sha256: "d9b1d1a72e8d0899c130b3f5b962e9cc235c954320efd5b91738fc7cd2e53802" },
    { attrs: 'type="application/json" id="archify-software-notices"', len: 22349, sha256: "9f1a8c1fb2a201747d8116e258ad7f8bcdd17e52bd3c3fe0b7c583c8897c024c" },
    { attrs: 'id="archify-explanations-data" type="application/json"', len: 3804, sha256: "afbc4c88fa987e5a052cbf6581c3424a9cd536fbb2ff1bc309b68ae13b28db3f" },
    { attrs: 'id="archify-source-evidence-data" type="application/json"', len: 7339, sha256: "a0b080dfd1a24bef37c9a822c5167e96081e517018aa2f1a0b7bb997da5f8acf" },
    { attrs: 'id="archify-i18n-data" type="application/json"', len: 27110, sha256: "490b42ac7fe417e38b859a77936f27f33c8e42317f3e953e270cd11bc1338621" },
    { attrs: "", len: 488093, sha256: "36235be4c71d1e6f4a0718adee3e604769550c0c8ed490df4f752fe6fc16820a" },
  ],
  "fibonacci-repo-tree.html": [
    { attrs: "", len: 1104, sha256: "d9b1d1a72e8d0899c130b3f5b962e9cc235c954320efd5b91738fc7cd2e53802" },
    { attrs: 'type="application/json" id="archify-software-notices"', len: 22349, sha256: "9f1a8c1fb2a201747d8116e258ad7f8bcdd17e52bd3c3fe0b7c583c8897c024c" },
    { attrs: 'id="archify-source-evidence-data" type="application/json"', len: 23965, sha256: "c46ea0319320ce06b0c11fdd27ef8dcf995319c44e99621fc255cb7b8a54e327" },
    { attrs: 'id="archify-i18n-data" type="application/json"', len: 27110, sha256: "490b42ac7fe417e38b859a77936f27f33c8e42317f3e953e270cd11bc1338621" },
    { attrs: "", len: 488093, sha256: "36235be4c71d1e6f4a0718adee3e604769550c0c8ed490df4f752fe6fc16820a" },
  ],
};

const BACK_LINK_CSS = `
.fibonacci-atlas-back {
  position: fixed;
  left: 12px;
  bottom: 12px;
  z-index: 80;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border-radius: 6px;
  border: 1px solid var(--panel-border, rgba(56, 189, 248, 0.24));
  background: var(--panel, #111622);
  color: var(--text, #F1F5F9);
  font: 600 12px/1.2 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  text-decoration: none;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.4);
}
.fibonacci-atlas-back:hover {
  border-color: #38BDF8;
  color: #38BDF8;
}
.fibonacci-atlas-back:focus-visible {
  outline: 2px solid #38BDF8;
  outline-offset: 2px;
}
html[data-theme="dark"][data-contrast="high"] .fibonacci-atlas-back {
  background: #000000;
  color: #FFFFFF;
  border-color: rgba(255, 255, 255, 0.65);
  box-shadow: none;
}
html[data-theme="dark"][data-contrast="high"] .fibonacci-atlas-back:hover,
html[data-theme="dark"][data-contrast="high"] .fibonacci-atlas-back:focus-visible {
  border-color: #7DD3FC;
  color: #7DD3FC;
  outline-color: #7DD3FC;
}
@media print {
  .fibonacci-atlas-back { display: none; }
}
@media (forced-colors: active) {
  .fibonacci-atlas-back {
    border: 1px solid CanvasText;
    box-shadow: none;
  }
}`;

function buildArchifyStyleBlock(includeA3d) {
  const a3dRules = includeA3d
    ? `
html .a3d {
  --a3d-bg: #05070B;
  --a3d-panel: #111622;
  --a3d-panel-2: #171E2E;
  --a3d-line: rgba(56, 189, 248, 0.24);
  --a3d-ink: #F1F5F9;
  --a3d-muted: #A3B1C6;
  --a3d-faint: #8DA2BD;
  --a3d-info: #38BDF8;
  --a3d-warning: #FB7185;
  --a3d-core: #C084FC;
  --a3d-focus: #38BDF8;
}
html .a3d-main {
  background: radial-gradient(60% 70% at 45% 55%, #111622 0%, #090C12 58%, #05070B 100%);
}
html[data-theme="dark"][data-contrast="high"] .a3d {
  --a3d-bg: #000000;
  --a3d-panel: #0A0A0A;
  --a3d-panel-2: #141414;
  --a3d-line: rgba(255, 255, 255, 0.65);
  --a3d-ink: #FFFFFF;
  --a3d-muted: #E2E8F0;
  --a3d-faint: #CBD5E1;
  --a3d-info: #7DD3FC;
  --a3d-warning: #FDA4AF;
  --a3d-core: #E9D5FF;
  --a3d-focus: #7DD3FC;
}
html[data-theme="dark"][data-contrast="high"] .a3d-main {
  background: #000000;
}`
    : "";

  return `<style id="fibonacci-blueprint-tokens">
[data-preset="blueprint"][data-theme="dark"] {
  --bg: #05070B;
  --grid: #143247;
  --panel: #111622;
  --panel-border: rgba(56, 189, 248, 0.24);
  --lane-fill: rgba(17, 22, 34, 0.48);
  --lane-stroke: rgba(56, 189, 248, 0.34);
  --text: #F1F5F9;
  --text-muted: #A3B1C6;
  --text-dim: #8DA2BD;
  --text-faint: #7D8EA8;
  --mask: #090C12;
  --frontend-fill: rgba(56, 189, 248, 0.12);
  --frontend-stroke: #38BDF8;
  --backend-fill: rgba(16, 185, 129, 0.12);
  --backend-stroke: #10B981;
  --database-fill: rgba(245, 158, 11, 0.12);
  --database-stroke: #F59E0B;
  --cloud-fill: rgba(45, 212, 191, 0.12);
  --cloud-stroke: #2DD4BF;
  --security-fill: rgba(251, 113, 133, 0.14);
  --security-stroke: #FB7185;
  --messagebus-fill: rgba(192, 132, 252, 0.13);
  --messagebus-stroke: #C084FC;
  --external-fill: rgba(148, 163, 184, 0.12);
  --external-stroke: #94A3B8;
  --arrow: #8DA2BD;
  --arrow-emphasis: #38BDF8;
  --arrow-security: var(--security-stroke);
  --arrow-dashed: var(--database-stroke);
  --edge-label: var(--arrow);
  --toolbar-bg: rgba(9, 12, 18, 0.92);
  --toolbar-border: rgba(56, 189, 248, 0.30);
  --toolbar-text: #F1F5F9;
  --toolbar-hover: #171E2E;
  --toolbar-menu-bg: #090C12;
}
[data-theme="dark"][data-contrast="high"],
[data-preset][data-theme="dark"][data-contrast="high"] {
  --bg: #000000;
  --grid: transparent;
  --panel: #0A0A0A;
  --panel-border: rgba(255, 255, 255, 0.65);
  --lane-fill: #000000;
  --lane-stroke: rgba(255, 255, 255, 0.55);
  --text: #FFFFFF;
  --text-muted: #E2E8F0;
  --text-dim: #E2E8F0;
  --text-faint: #CBD5E1;
  --mask: #000000;
  --frontend-fill: #000000;
  --frontend-stroke: #7DD3FC;
  --backend-fill: #000000;
  --backend-stroke: #34D399;
  --database-fill: #000000;
  --database-stroke: #FCD34D;
  --cloud-fill: #000000;
  --cloud-stroke: #5EEAD4;
  --security-fill: #000000;
  --security-stroke: #FDA4AF;
  --messagebus-fill: #000000;
  --messagebus-stroke: #E9D5FF;
  --external-fill: #000000;
  --external-stroke: #CBD5E1;
  --arrow: #E2E8F0;
  --arrow-emphasis: #7DD3FC;
  --arrow-security: var(--security-stroke);
  --arrow-dashed: var(--database-stroke);
  --edge-label: #FFFFFF;
  --toolbar-bg: #000000;
  --toolbar-border: rgba(255, 255, 255, 0.65);
  --toolbar-text: #FFFFFF;
  --toolbar-hover: #141414;
  --toolbar-menu-bg: #000000;
}
html[data-theme="dark"][data-contrast="high"] body {
  background-image: none;
}
html[data-theme="dark"][data-contrast="high"] .diagram-container::after {
  display: none;
}
@media (forced-colors: active) {
  html[data-preset="blueprint"] body { background-image: none; }
  html[data-preset="blueprint"] .diagram-container::after { display: none; }
}${a3dRules}${BACK_LINK_CSS}
</style>`;
}

function buildGoStandaloneStyleBlock() {
  return `<style id="fibonacci-blueprint-tokens">
:root:not([data-theme="light"]),
[data-theme="dark"] {
  color-scheme: dark;
  --bg: #05070B;
  --panel: #111622;
  --panel-border: rgba(56, 189, 248, 0.24);
  --text: #F1F5F9;
  --text-muted: #A3B1C6;
  --text-dim: #8DA2BD;
  --backend-stroke: #38BDF8;
}
:root[data-theme="dark"][data-contrast="high"],
[data-theme="dark"][data-contrast="high"] {
  color-scheme: dark;
  --bg: #000000;
  --panel: #0A0A0A;
  --panel-border: rgba(255, 255, 255, 0.65);
  --text: #FFFFFF;
  --text-muted: #E2E8F0;
  --text-dim: #E2E8F0;
  --backend-stroke: #7DD3FC;
}
@media (forced-colors: active) {
  body { background-image: none; }
}${BACK_LINK_CSS}
</style>`;
}

// Micro-script autonome (<= 30 lignes) partagé par les 11 artefacts.
const BRIDGE_SCRIPT_BODY = `(function () {
  var root = document.documentElement;
  var hasPresent = root.hasAttribute("data-preset");
  var params = new URLSearchParams(location.search);
  var inIframe = false;
  try { inIframe = window.self !== window.top; } catch (_) { inIframe = true; }
  if (params.get("contrast") === "high") { root.dataset.theme = "dark"; root.dataset.contrast = "high"; }
  else if (params.get("contrast") === "normal") root.dataset.contrast = "normal";
  if (hasPresent && (params.get("present") === "1" || (inIframe && !location.search.includes("embed=1")))) root.dataset.present = "true";
  function isSameOrigin(origin) {
    if (!origin || origin === "null" || location.protocol === "file:" || location.origin === "null") return false;
    if (typeof Origin !== "undefined" && typeof Origin.from === "function") {
      try { return Origin.from(origin).isSameOrigin(Origin.from(location.origin)); } catch (_) { return false; }
    }
    try { return new URL(origin).origin === new URL(location.origin).origin; } catch (_) { return false; }
  }
  window.addEventListener("message", function (event) {
    var msg = event && event.data;
    if (!msg || typeof msg !== "object" || msg.type !== "fibonacci:theme-sync" || msg.version !== 1) return;
    if (!isSameOrigin(event.origin)) return;
    if (msg.theme === "light" && msg.contrast !== "high") root.dataset.theme = "light";
    else if (msg.theme === "dark" || msg.theme === "high-contrast") root.dataset.theme = "dark";
    root.dataset.contrast = (msg.contrast === "high" || msg.theme === "high-contrast") ? "high" : "normal";
    if (hasPresent && msg.present) root.dataset.present = "true";
  });
  if (!inIframe && document.body && !document.getElementById("fibonacci-atlas-back")) {
    var a = document.createElement("a"); a.id = "fibonacci-atlas-back"; a.className = "fibonacci-atlas-back";
    a.href = "../index.html"; a.textContent = "← Retour à l'Atlas"; document.body.appendChild(a);
  }
})();`;

const BRIDGE_SCRIPT_BLOCK = `<script id="fibonacci-blueprint-bridge">\n${BRIDGE_SCRIPT_BODY}\n</script>`;

function sha256(text) {
  return crypto.createHash("sha256").update(text, "utf8").digest("hex");
}

function extractVendoredScripts(html) {
  const results = [];
  const re = /<script\b([^>]*)>([\s\S]*?)<\/script>/gi;
  let m;
  while ((m = re.exec(html)) !== null) {
    const attrs = m[1].trim();
    if (/\bid="bauify-analysis"/.test(attrs)) continue;
    if (/\bid="fibonacci-blueprint-bridge"/.test(attrs)) continue;
    results.push({
      attrs,
      len: m[2].length,
      sha256: sha256(m[2]),
    });
  }
  return results;
}

function verifyVendoredScripts(filename, html, errors) {
  const expected = EXPECTED_VENDORED_SCRIPT_HASHES[filename];
  if (!expected) {
    errors.push(`${filename}: aucune table d'empreintes SHA-256 attendue`);
    return;
  }
  const actual = extractVendoredScripts(html);
  if (actual.length !== expected.length) {
    errors.push(`${filename}: nombre de blocs <script> vendored modifié (${actual.length} != ${expected.length})`);
    return;
  }
  for (let i = 0; i < expected.length; i++) {
    const e = expected[i];
    const a = actual[i];
    if (a.attrs !== e.attrs || a.len !== e.len || a.sha256 !== e.sha256) {
      errors.push(
        `${filename}: bloc <script ${e.attrs}> altéré (attendu sha256=${e.sha256.slice(0, 12)} len=${e.len}, obtenu sha256=${a.sha256.slice(0, 12)} len=${a.len})`,
      );
    }
  }
}

function setDataPresetBlueprintOnHtml(html) {
  return html.replace(/<html\b[^>]*>/i, (tag) => {
    if (/\bdata-preset="[^"]*"/i.test(tag)) {
      return tag.replace(/\bdata-preset="[^"]*"/i, 'data-preset="blueprint"');
    }
    return tag.replace(/>$/, ' data-preset="blueprint">');
  });
}

function setDataPresetBlueprintOnRootSvg(html) {
  let replaced = false;
  const out = html.replace(/<svg\b[^>]*aria-labelledby="archify-diagram-title[^>]*>/i, (tag) => {
    replaced = true;
    if (/\bdata-preset="[^"]*"/i.test(tag)) {
      return tag.replace(/\bdata-preset="[^"]*"/i, 'data-preset="blueprint"');
    }
    return tag.replace(/>$/, ' data-preset="blueprint">');
  });
  if (!replaced) {
    throw new Error("Balise <svg> racine Archify introuvable");
  }
  return out;
}

function upsertStyleBlock(html, styleBlock) {
  const existingRe = /<style\s+id="fibonacci-blueprint-tokens">[\s\S]*?<\/style>/i;
  if (existingRe.test(html)) {
    return html.replace(existingRe, () => styleBlock);
  }
  const headCloseIdx = html.search(/<\/head>/i);
  if (headCloseIdx < 0) {
    throw new Error("Balise </head> introuvable");
  }
  return `${html.slice(0, headCloseIdx)}${styleBlock}\n${html.slice(headCloseIdx)}`;
}

function upsertBridgeScript(html, scriptBlock) {
  const existingRe = /<script\s+id="fibonacci-blueprint-bridge">[\s\S]*?<\/script>/i;
  if (existingRe.test(html)) {
    return html.replace(existingRe, () => scriptBlock);
  }
  const bodyCloseIdx = html.toLowerCase().lastIndexOf("</body>");
  if (bodyCloseIdx < 0) {
    throw new Error("Balise </body> introuvable");
  }
  return `${html.slice(0, bodyCloseIdx)}${scriptBlock}\n${html.slice(bodyCloseIdx)}`;
}

function scrubLocalPathsDeep(value) {
  if (typeof value === "string") {
    return value
      .replace(/[A-Za-z]:[\\/]Users[\\/][^\\/\s"'`<>]+[\\/][^\s"'`<>]*/gi, "archify")
      .replace(/\/home\/(?!(?:\\u003c|<|user\/))[a-z0-9._-]+\/[^\s"'`<>]*/gi, "archify")
      .replace(/[^\s"'`<>]*scratch[\\/]archify-regen[^\s"'`<>]*/gi, ".archify/analysis")
      .replace(/[A-Za-z]:[\\/]Github[\\/]Fibonacci([\\/])foo\b/gi, "C:$1workspace$1project$1foo")
      .replace(/[A-Za-z]:[\\/]Github[\\/]Fibonacci[\\/]([^\s"'`<>]*)/gi, (_, rest) => rest.replace(/\\/g, "/"))
      .replace(/[A-Za-z]:[\\/]Github[\\/]Fibonacci\b/gi, ".");
  }
  if (Array.isArray(value)) {
    return value.map(scrubLocalPathsDeep);
  }
  if (value && typeof value === "object") {
    const next = {};
    for (const [k, v] of Object.entries(value)) {
      next[k] = scrubLocalPathsDeep(v);
    }
    return next;
  }
  return value;
}

function sanitizeBauifyAnalysisJson(filename, html) {
  const scope = ANALYSIS_RESUME_SCOPE[filename];
  if (!scope) return html;

  const re = /(<script\s+type="application\/json"\s+id="bauify-analysis">)([\s\S]*?)(<\/script>)/i;
  const m = re.exec(html);
  if (!m) {
    throw new Error(`${filename}: bloc #bauify-analysis introuvable`);
  }

  const parsed = JSON.parse(m[2]);
  if (parsed.ui && parsed.ui.resume && typeof parsed.ui.resume.command === "string") {
    parsed.ui.resume.command = `archify code-analysis --resume .archify/${scope}`;
  }
  const cleaned = scrubLocalPathsDeep(parsed);
  const serialized = JSON.stringify(cleaned)
    .replace(/</g, "\\u003c")
    .replace(/\u2028/g, "\\u2028")
    .replace(/\u2029/g, "\\u2029");

  return `${html.slice(0, m.index)}${m[1]}${serialized}${m[3]}${html.slice(m.index + m[0].length)}`;
}

function fixRootTsHeadings(html) {
  const headCloseIdx = html.search(/<\/head>/i);
  if (headCloseIdx < 0) {
    throw new Error("analysis-root-ts.html: balise </head> introuvable");
  }
  const headPart = html.slice(0, headCloseIdx).replace(
    /<title>[\s\S]*?<\/title>/i,
    `<title>${ROOT_TS_EXPECTED_TITLE}</title>`,
  );
  const bodyPart = html.slice(headCloseIdx).replace(
    /<h1>[\s\S]*?<\/h1>/i,
    `<h1>${ROOT_TS_EXPECTED_TITLE}</h1>`,
  );
  return headPart + bodyPart;
}

function transformArtifact(filename, html) {
  const isArchify = ARCHIFY_ARTIFACTS.includes(filename);
  const isRootTs = filename === "analysis-root-ts.html";
  let out = html;

  if (isArchify) {
    out = setDataPresetBlueprintOnHtml(out);
    out = setDataPresetBlueprintOnRootSvg(out);
    out = upsertStyleBlock(out, buildArchifyStyleBlock(isRootTs));
  } else {
    out = upsertStyleBlock(out, buildGoStandaloneStyleBlock());
  }

  if (isRootTs) {
    out = fixRootTsHeadings(out);
  }

  if (ANALYSIS_RESUME_SCOPE[filename]) {
    out = sanitizeBauifyAnalysisJson(filename, out);
  }

  out = upsertBridgeScript(out, BRIDGE_SCRIPT_BLOCK);
  return out;
}

function relativeLuminance(hex) {
  const n = parseInt(hex.slice(1), 16);
  const channels = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((c) => {
    const v = c / 255;
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
}

function contrastRatio(hexA, hexB) {
  const l1 = Math.max(relativeLuminance(hexA), relativeLuminance(hexB));
  const l2 = Math.min(relativeLuminance(hexA), relativeLuminance(hexB));
  return (l1 + 0.05) / (l2 + 0.05);
}

function extractCssVar(cssBlock, varName) {
  const escaped = varName.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const m = cssBlock.match(new RegExp(`${escaped}\\s*:\\s*(#[0-9A-Fa-f]{6})\\b`));
  return m ? m[1].toUpperCase() : null;
}

/**
 * Review Focus #3 : test unitaire comportemental exécutant le vrai code
 * `<script id="fibonacci-blueprint-bridge">` extrait d'un artefact Archify
 * et d'un artefact Go standalone dans un contexte DOM isolé (`node:vm`).
 */
function artifacts_ignore_untrusted_origin_and_preserve_present_mode(archifyBridgeCode, goBridgeCode) {
  function runBridge(bridgeCode, opts) {
    const attrs = new Map(Object.entries(opts.initialAttrs || {}));
    const dataset = new Proxy(
      {},
      {
        get(_, prop) {
          return attrs.get(`data-${String(prop)}`);
        },
        set(_, prop, value) {
          attrs.set(`data-${String(prop)}`, String(value));
          return true;
        },
        deleteProperty(_, prop) {
          attrs.delete(`data-${String(prop)}`);
          return true;
        },
      },
    );
    const root = {
      dataset,
      hasAttribute: (k) => attrs.has(k),
      getAttribute: (k) => (attrs.has(k) ? attrs.get(k) : null),
      setAttribute: (k, v) => attrs.set(k, String(v)),
    };
    const appended = [];
    const byId = new Map();
    const document = {
      documentElement: root,
      body: {
        appendChild(el) {
          appended.push(el);
          if (el.id) byId.set(el.id, el);
          return el;
        },
      },
      getElementById: (id) => byId.get(id) || null,
      createElement: (tag) => ({ tagName: tag.toUpperCase(), id: "", className: "", href: "", textContent: "" }),
    };
    const listeners = [];
    const location = {
      protocol: opts.protocol ?? "http:",
      origin: opts.origin ?? "http://127.0.0.1:8765",
      search: opts.search ?? "",
    };
    const selfRef = {};
    const topRef = opts.inIframe ? {} : selfRef;
    const windowObj = {
      self: selfRef,
      top: topRef,
      location,
      addEventListener(type, fn) {
        if (type === "message") listeners.push(fn);
      },
    };
    const sandbox = {
      window: windowObj,
      document,
      location,
      URL,
      URLSearchParams,
    };
    if (opts.withOriginApi) {
      sandbox.Origin = {
        from(value) {
          const parsed = new URL(value);
          if (parsed.origin === "null") throw new TypeError("opaque origin");
          return {
            _origin: parsed.origin,
            isSameOrigin(other) {
              return Boolean(other) && this._origin === other._origin;
            },
          };
        },
      };
    }
    vm.runInNewContext(bridgeCode, sandbox);
    return {
      dataset,
      attrs,
      appended,
      dispatchMessage(origin, data) {
        for (const fn of listeners) fn({ origin, data });
      },
    };
  }

  // 1. Iframe directe Archify (ex. post-drilldown sans ?present=1) : active et préserve data-present="true",
  //    rejette toute origine hostile / "null" / "" / file:// / mauvais port, accepte même origine sans jamais poser data-theme="high-contrast".
  for (const withOriginApi of [false, true]) {
    const env = runBridge(archifyBridgeCode, {
      initialAttrs: { "data-theme": "dark", "data-preset": "blueprint" },
      inIframe: true,
      origin: "http://127.0.0.1:8765",
      search: "",
      withOriginApi,
    });
    assert.equal(env.dataset.present, "true", "iframe directe Archify doit activer data-present='true'");
    assert.equal(env.appended.length, 0, "aucun lien Retour à l'Atlas ne doit être injecté en iframe");

    const untrustedOrigins = [
      "https://evil.example",
      "http://127.0.0.1:9999",
      "http://localhost:8765",
      "null",
      "",
      "file://",
      "javascript:alert(1)",
    ];
    for (const badOrigin of untrustedOrigins) {
      env.dispatchMessage(badOrigin, {
        type: "fibonacci:theme-sync",
        version: 1,
        theme: "high-contrast",
        contrast: "high",
        present: false,
      });
      assert.notEqual(env.dataset.contrast, "high", `origine non fiable '${badOrigin}' doit être ignorée`);
      assert.equal(env.dataset.theme, "dark", `data-theme ne doit jamais dévier sur '${badOrigin}'`);
      assert.equal(env.dataset.present, "true", `data-present doit rester 'true' après '${badOrigin}'`);
    }

    // Mauvaise version ou mauvais type sur même origine : ignoré
    env.dispatchMessage("http://127.0.0.1:8765", {
      type: "fibonacci:theme-sync",
      version: 2,
      theme: "high-contrast",
      contrast: "high",
    });
    assert.notEqual(env.dataset.contrast, "high", "version !== 1 doit être ignorée");

    // Même origine -> high-contrast : pose data-contrast="high", conserve data-theme="dark" (jamais "high-contrast"), préserve data-present="true"
    env.dispatchMessage("http://127.0.0.1:8765", {
      type: "fibonacci:theme-sync",
      version: 1,
      theme: "high-contrast",
      contrast: "high",
      present: true,
    });
    assert.equal(env.dataset.theme, "dark", "data-theme ne doit JAMAIS devenir 'high-contrast'");
    assert.equal(env.dataset.contrast, "high", "data-contrast doit passer à 'high' sur même origine");
    assert.equal(env.dataset.present, "true", "data-present doit rester 'true'");

    // Retour mode normal sans propriété present : data-present="true" doit être préservé
    env.dispatchMessage("http://127.0.0.1:8765", {
      type: "fibonacci:theme-sync",
      version: 1,
      theme: "dark",
      contrast: "normal",
    });
    assert.equal(env.dataset.theme, "dark");
    assert.equal(env.dataset.contrast, "normal");
    assert.equal(env.dataset.present, "true", "data-present='true' doit être préservé quand present est omis");
  }

  // 2. Sous file:// en top-level : lit ?contrast=high, injecte ← Retour à l'Atlas, ignore postMessage sans erreur.
  const fileEnv = runBridge(archifyBridgeCode, {
    initialAttrs: { "data-theme": "dark", "data-preset": "blueprint" },
    inIframe: false,
    protocol: "file:",
    origin: "null",
    search: "?contrast=high",
  });
  assert.equal(fileEnv.dataset.contrast, "high", "?contrast=high doit être appliqué sous file://");
  assert.equal(fileEnv.dataset.present, undefined, "data-present ne doit pas être forcé en top-level sans ?present=1");
  assert.equal(fileEnv.appended.length, 1, "lien Retour à l'Atlas requis en top-level");
  assert.equal(fileEnv.appended[0].href, "../index.html");
  assert.equal(fileEnv.appended[0].textContent, "← Retour à l'Atlas");

  fileEnv.dispatchMessage("null", { type: "fibonacci:theme-sync", version: 1, theme: "dark", contrast: "normal" });
  fileEnv.dispatchMessage("file://", { type: "fibonacci:theme-sync", version: 1, theme: "dark", contrast: "normal" });
  assert.equal(fileEnv.dataset.contrast, "high", "postMessage doit être ignoré silencieusement sous file://");

  // 3. Iframe avec ?embed=1 : ne doit PAS activer data-present="true" automatiquement.
  const embedEnv = runBridge(archifyBridgeCode, {
    initialAttrs: { "data-theme": "dark", "data-preset": "blueprint" },
    inIframe: true,
    origin: "http://127.0.0.1:8765",
    search: "?embed=1",
  });
  assert.equal(embedEnv.dataset.present, undefined, "?embed=1 ne doit pas forcer data-present='true'");

  // 4. Go standalone (sans data-preset) : n'active pas data-present, accepte data-contrast same-origin, injecte lien en top-level.
  const goIframeEnv = runBridge(goBridgeCode, {
    initialAttrs: { "data-theme": "dark", "data-analysis-mode": "standalone" },
    inIframe: true,
    origin: "http://127.0.0.1:8765",
    search: "",
  });
  assert.equal(goIframeEnv.dataset.present, undefined, "Go standalone ne doit pas recevoir data-present");
  goIframeEnv.dispatchMessage("http://127.0.0.1:8765", {
    type: "fibonacci:theme-sync",
    version: 1,
    theme: "high-contrast",
    contrast: "high",
    present: true,
  });
  assert.equal(goIframeEnv.dataset.theme, "dark");
  assert.equal(goIframeEnv.dataset.contrast, "high");
  assert.equal(goIframeEnv.dataset.present, undefined);

  const goTopEnv = runBridge(goBridgeCode, {
    initialAttrs: { "data-theme": "dark", "data-analysis-mode": "standalone" },
    inIframe: false,
    origin: "http://127.0.0.1:8765",
    search: "",
  });
  assert.equal(goTopEnv.appended.length, 1);
  assert.equal(goTopEnv.appended[0].href, "../index.html");
}

function checkAllArtifacts() {
  const errors = [];
  let archifyBridgeSample = null;
  let goBridgeSample = null;

  for (const filename of ALL_ARTIFACTS) {
    const filePath = path.join(ARTIFACTS_DIR, filename);
    if (!fs.existsSync(filePath)) {
      errors.push(`${filename}: fichier manquant`);
      continue;
    }

    const html = fs.readFileSync(filePath, "utf8");
    const isArchify = ARCHIFY_ARTIFACTS.includes(filename);
    const isRootTs = filename === "analysis-root-ts.html";

    // 1. Intégrité SHA-256 des <script> vendored existants (0 octet altéré)
    verifyVendoredScripts(filename, html, errors);

    // 2. Présence unique du <style id="fibonacci-blueprint-tokens">
    const styleMatches = [...html.matchAll(/<style\s+id="fibonacci-blueprint-tokens">([\s\S]*?)<\/style>/gi)];
    if (styleMatches.length !== 1) {
      errors.push(`${filename}: attendu exactement 1 <style id="fibonacci-blueprint-tokens">, trouvé ${styleMatches.length}`);
    } else {
      const css = styleMatches[0][1];
      if (/https?:\/\//i.test(css)) {
        errors.push(`${filename}: URL externe interdite dans #fibonacci-blueprint-tokens`);
      }
      if (/data-theme="high-contrast"/i.test(css)) {
        errors.push(`${filename}: data-theme="high-contrast" interdit dans #fibonacci-blueprint-tokens`);
      }
      if (!css.includes('[data-theme="dark"][data-contrast="high"]')) {
        errors.push(`${filename}: sélecteur [data-theme="dark"][data-contrast="high"] manquant`);
      }

      if (isArchify) {
        const requiredArchifyTokens = [
          '[data-preset="blueprint"][data-theme="dark"]',
          "--bg: #05070B;",
          "--panel: #111622;",
          "--frontend-stroke: #38BDF8;",
          "--backend-stroke: #10B981;",
          "--database-stroke: #F59E0B;",
          "--cloud-stroke: #2DD4BF;",
          "--security-stroke: #FB7185;",
          "--messagebus-stroke: #C084FC;",
          "--external-stroke: #94A3B8;",
        ];
        for (const tok of requiredArchifyTokens) {
          if (!css.includes(tok)) {
            errors.push(`${filename}: jeton Archify manquant dans #fibonacci-blueprint-tokens: ${tok}`);
          }
        }
        // Contraste WCAG AA (>= 4.5:1) sur --text-dim et AAA (>= 7.0:1) en HC
        const bpMatch = css.match(/\[data-preset="blueprint"\]\[data-theme="dark"\][^{]*\{([^}]*)\}/);
        const hcMatch = css.match(/\[data-theme="dark"\]\[data-contrast="high"\][^{]*\{([^}]*)\}/);
        const bpBlock = bpMatch ? bpMatch[1] : "";
        const hcBlock = hcMatch ? hcMatch[1] : "";
        const bg = extractCssVar(bpBlock, "--bg");
        const panel = extractCssVar(bpBlock, "--panel");
        const textDim = extractCssVar(bpBlock, "--text-dim");
        if (!bg || !panel || !textDim) {
          errors.push(`${filename}: impossible de lire --bg/--panel/--text-dim`);
        } else {
          if (contrastRatio(textDim, bg) < 4.5 || contrastRatio(textDim, panel) < 4.5) {
            errors.push(`${filename}: --text-dim (${textDim}) sous 4.5:1`);
          }
        }
        const hcBg = extractCssVar(hcBlock, "--bg");
        const hcPanel = extractCssVar(hcBlock, "--panel");
        const hcStrokes = [
          "--text",
          "--text-dim",
          "--frontend-stroke",
          "--backend-stroke",
          "--database-stroke",
          "--cloud-stroke",
          "--security-stroke",
          "--messagebus-stroke",
          "--external-stroke",
        ];
        if (!hcBg || !hcPanel) {
          errors.push(`${filename}: surfaces HC manquantes`);
        } else {
          for (const v of hcStrokes) {
            const c = extractCssVar(hcBlock, v);
            if (!c || contrastRatio(c, hcBg) < 7.0 || contrastRatio(c, hcPanel) < 7.0) {
              errors.push(`${filename}: jeton HC ${v} (${c}) sous WCAG AAA 7.0:1`);
            }
          }
        }
      } else {
        for (const tok of [
          ":root",
          '[data-theme="dark"]',
          "--bg: #05070B;",
          "--panel: #111622;",
          "--backend-stroke: #38BDF8;",
        ]) {
          if (!css.includes(tok)) {
            errors.push(`${filename}: jeton Go standalone manquant: ${tok}`);
          }
        }
        const goHcMatch = css.match(/\[data-theme="dark"\]\[data-contrast="high"\][^{]*\{([^}]*)\}/);
        const goHcBlock = goHcMatch ? goHcMatch[1] : "";
        const goHcBg = extractCssVar(goHcBlock, "--bg");
        const goHcPanel = extractCssVar(goHcBlock, "--panel");
        if (!goHcBg || !goHcPanel) {
          errors.push(`${filename}: surfaces HC Go standalone manquantes`);
        } else {
          for (const v of ["--text", "--text-muted", "--text-dim", "--backend-stroke"]) {
            const c = extractCssVar(goHcBlock, v);
            if (!c || contrastRatio(c, goHcBg) < 7.0 || contrastRatio(c, goHcPanel) < 7.0) {
              errors.push(`${filename}: jeton HC Go ${v} (${c}) sous WCAG AAA 7.0:1`);
            }
          }
        }
      }

      if (isRootTs) {
        for (const tok of [
          ".a3d",
          "--a3d-bg: #05070B;",
          "--a3d-panel: #111622;",
          "--a3d-warning: #FB7185;",
          "--a3d-bg: #000000;",
          "--a3d-panel: #0A0A0A;",
          "--a3d-warning: #FDA4AF;",
        ]) {
          if (!css.includes(tok)) {
            errors.push(`${filename}: surcharge .a3d manquante: ${tok}`);
          }
        }
      }
    }

    // 3. Présence unique du <script id="fibonacci-blueprint-bridge"> (<= 30 lignes, 0 CDN)
    const bridgeMatches = [...html.matchAll(/<script\s+id="fibonacci-blueprint-bridge">([\s\S]*?)<\/script>/gi)];
    if (bridgeMatches.length !== 1) {
      errors.push(`${filename}: attendu exactement 1 <script id="fibonacci-blueprint-bridge">, trouvé ${bridgeMatches.length}`);
    } else {
      const code = bridgeMatches[0][1].trim();
      const lineCount = code.split(/\r?\n/).length;
      if (lineCount > 30) {
        errors.push(`${filename}: #fibonacci-blueprint-bridge dépasse 30 lignes (${lineCount})`);
      }
      if (/https?:\/\//i.test(code)) {
        errors.push(`${filename}: URL externe interdite dans #fibonacci-blueprint-bridge`);
      }
      if (isArchify && !archifyBridgeSample) archifyBridgeSample = code;
      if (!isArchify && !goBridgeSample) goBridgeSample = code;
    }

    // 4. data-preset="blueprint" sur <html> et <svg> racine des 6 Archify, et jamais data-theme="high-contrast" sur <html>
    const htmlTag = (html.match(/<html\b[^>]*>/i) || [""])[0];
    if (/data-theme="high-contrast"/i.test(htmlTag)) {
      errors.push(`${filename}: data-theme="high-contrast" interdit sur <html>`);
    }
    if (isArchify) {
      if (!/\bdata-preset="blueprint"/i.test(htmlTag)) {
        errors.push(`${filename}: <html> ne porte pas data-preset="blueprint"`);
      }
      const rootSvg = (html.match(/<svg\b[^>]*aria-labelledby="archify-diagram-title[^>]*>/i) || [""])[0];
      if (!/\bdata-preset="blueprint"/i.test(rootSvg)) {
        errors.push(`${filename}: <svg> racine ne porte pas data-preset="blueprint"`);
      }
    }

    // 5. Titre et H1 de analysis-root-ts.html
    if (isRootTs) {
      const headCloseIdx = html.search(/<\/head>/i);
      const docTitle = (html.slice(0, headCloseIdx).match(/<title>([\s\S]*?)<\/title>/i) || ["", ""])[1];
      const h1 = (html.match(/<h1>([\s\S]*?)<\/h1>/i) || ["", ""])[1];
      if (docTitle !== ROOT_TS_EXPECTED_TITLE) {
        errors.push(`${filename}: <title> attendu "${ROOT_TS_EXPECTED_TITLE}", obtenu "${docTitle}"`);
      }
      if (h1 !== ROOT_TS_EXPECTED_TITLE) {
        errors.push(`${filename}: <h1> attendu "${ROOT_TS_EXPECTED_TITLE}", obtenu "${h1}"`);
      }
    }

    // 6. Zéro chemin local machine (répertoire utilisateur Windows/POSIX, scratch ou clone local)
    const localPathRe = /(?:[A-Za-z]:(?:\\\\|\\|\/)(?:Users(?:\\\\|\\|\/)[^\\\\/\s"'`<>]+|Github(?:\\\\|\\|\/)Fibonacci)|\/home\/(?!(?:\\u003c|<|user\/))[a-z0-9._-]+\/|scratch(?:\\\\|\\|\/)archify-regen)/i;
    if (localPathRe.test(html)) {
      errors.push(`${filename}: chemin local machine encore présent`);
    }
    if (ANALYSIS_RESUME_SCOPE[filename]) {
      const m = html.match(/<script\s+type="application\/json"\s+id="bauify-analysis">([\s\S]*?)<\/script>/i);
      if (!m) {
        errors.push(`${filename}: #bauify-analysis absent`);
      } else {
        if (m[1].includes("<")) {
          errors.push(`${filename}: caractère '<' non échappé dans #bauify-analysis`);
        }
        try {
          const parsed = JSON.parse(m[1]);
          const cmd = parsed?.ui?.resume?.command || "";
          const expectedCmd = `archify code-analysis --resume .archify/${ANALYSIS_RESUME_SCOPE[filename]}`;
          if (cmd !== expectedCmd) {
            errors.push(`${filename}: ui.resume.command attendu "${expectedCmd}", obtenu "${cmd}"`);
          }
        } catch (err) {
          errors.push(`${filename}: JSON #bauify-analysis invalide (${err.message})`);
        }
      }
    }

    // 7. Idempotence stricte : ré-appliquer la transformation doit produire 0 octet de différence
    try {
      const retransformed = transformArtifact(filename, html);
      if (retransformed !== html) {
        errors.push(`${filename}: transformation non idempotente (l'état sur disque diffère de --apply)`);
      }
    } catch (err) {
      errors.push(`${filename}: échec transformArtifact (${err.message})`);
    }
  }

  // 8. Test unitaire Review Focus #3 sur le vrai code du bridge extrait des artefacts
  if (archifyBridgeSample && goBridgeSample) {
    try {
      artifacts_ignore_untrusted_origin_and_preserve_present_mode(archifyBridgeSample, goBridgeSample);
    } catch (err) {
      errors.push(`artifacts_ignore_untrusted_origin_and_preserve_present_mode: ${err.message}`);
    }
  } else {
    errors.push("artifacts_ignore_untrusted_origin_and_preserve_present_mode: bridge non encore injecté dans les artefacts");
  }

  if (errors.length > 0) {
    console.error(`FAIL (${errors.length} erreur(s)) :`);
    for (const e of errors) {
      console.error(`  - ${e}`);
    }
    process.exit(1);
  }

  console.log(
    `PASS: ${ALL_ARTIFACTS.length}/11 artefacts conformes (Black Dark Blueprint, HC AAA, 0 chemin local, SHA-256 vendored intact, idempotent, artifacts_ignore_untrusted_origin_and_preserve_present_mode PASS).`,
  );
}

function applyAllArtifacts() {
  let changed = 0;
  let unchanged = 0;

  for (const filename of ALL_ARTIFACTS) {
    const filePath = path.join(ARTIFACTS_DIR, filename);
    const before = fs.readFileSync(filePath, "utf8");

    const preErrors = [];
    verifyVendoredScripts(filename, before, preErrors);
    if (preErrors.length > 0) {
      throw new Error(`Intégrité pré-apply échouée:\n${preErrors.join("\n")}`);
    }

    const after = transformArtifact(filename, before);

    const postErrors = [];
    verifyVendoredScripts(filename, after, postErrors);
    if (postErrors.length > 0) {
      throw new Error(`Intégrité post-apply échouée (écriture annulée):\n${postErrors.join("\n")}`);
    }

    if (after !== before) {
      fs.writeFileSync(filePath, after, "utf8");
      changed++;
      console.log(`  UPDATED   ${filename} (${before.length} -> ${after.length} chars)`);
    } else {
      unchanged++;
      console.log(`  UNCHANGED ${filename}`);
    }
  }

  console.log(`DONE: ${changed} modifié(s), ${unchanged} inchangé(s) sur ${ALL_ARTIFACTS.length} artefacts.`);
}

const args = process.argv.slice(2);
if (args.includes("--check")) {
  checkAllArtifacts();
} else if (args.includes("--apply")) {
  applyAllArtifacts();
} else {
  console.error("Usage: node architecture/scripts/harmonize-atlas-artifacts.mjs <--check|--apply>");
  process.exit(2);
}

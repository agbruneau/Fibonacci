/* global window */
(function () {
  "use strict";

  var FONT_SANS = "Inter, 'Segoe UI', system-ui, -apple-system, sans-serif";
  var FONT_MONO = "'JetBrains Mono', Consolas, ui-monospace, monospace";

  var C = {
    bg: "#090C12",
    panel: "#0E131E",
    surface: "#111622",
    elevated: "#171E2E",
    border: "rgba(255,255,255,0.14)",
    borderSoft: "rgba(255,255,255,0.08)",
    text: "#F1F5F9",
    sec: "#A3B1C6",
    muted: "#7D8EA8",
    cpu: "#38BDF8",
    cpuBg: "rgba(56,189,248,0.10)",
    cpuBorder: "rgba(56,189,248,0.45)",
    poly: "#F59E0B",
    polyBg: "rgba(245,158,11,0.10)",
    polyBorder: "rgba(245,158,11,0.45)",
    gpu: "#A855F7",
    gpuLight: "#C084FC",
    gpuBg: "rgba(168,85,247,0.11)",
    gpuBorder: "rgba(168,85,247,0.48)",
    ok: "#10B981",
    okBg: "rgba(16,185,129,0.10)",
    okBorder: "rgba(16,185,129,0.45)",
    rose: "#F43F5E",
    roseBg: "rgba(244,63,94,0.10)",
    roseBorder: "rgba(244,63,94,0.42)"
  };

  function marker(id, color) {
    return (
      '<marker id="' + id + '" viewBox="0 0 10 10" refX="8.5" refY="5" ' +
      'markerWidth="7" markerHeight="7" orient="auto-start-reverse">' +
      '<path d="M 0 1.2 L 9 5 L 0 8.8 z" fill="' + color + '"/>' +
      "</marker>"
    );
  }

  /* =========================================================================
   * 1. MONOREPO MAP (0 0 1000 554)
   * ========================================================================= */
  var monorepoMap = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 554" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Carte globale du monorepo Fibonacci, convergence FIBC v1, pont lecture seule FibGPU vers FibCPU, suite consolidée tests/, Web Cockpit et Atlas interactif" font-family="' + FONT_SANS + '">',
    "<title>Carte d'architecture globale du monorepo agbruneau/Fibonacci</title>",
    "<defs>",
    marker("monorepo-map-arrow-cpu", C.cpu),
    marker("monorepo-map-arrow-poly", C.poly),
    marker("monorepo-map-arrow-gpu", C.gpu),
    marker("monorepo-map-arrow-ok", C.ok),
    '<linearGradient id="monorepo-map-bar-cpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#38BDF8"/><stop offset="100%" stop-color="#0284C7"/></linearGradient>',
    '<linearGradient id="monorepo-map-bar-poly" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#F59E0B"/><stop offset="100%" stop-color="#D97706"/></linearGradient>',
    '<linearGradient id="monorepo-map-bar-gpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#A855F7"/><stop offset="100%" stop-color="#7E22CE"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="1000" height="554" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="16" y="12" width="968" height="44" rx="10" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="32" y="39" fill="' + C.text + '" font-size="14" font-weight="700">Monorepo agbruneau/Fibonacci</text>',
    '<text x="266" y="38" fill="' + C.sec + '" font-size="11.5">3 laboratoires · tests/ · cockpit/ · Atlas · FIBC v1 · 23 ADR</text>',
    '<rect x="752" y="21" width="218" height="26" rx="13" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="861" y="38" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">MonorepoIsolation · 0 CU</text>',

    // ---------------- COL 1: FibCPU/ ----------------
    '<rect x="16" y="66" width="308" height="322" rx="12" fill="' + C.panel + '" stroke="' + C.cpuBorder + '" stroke-width="1.2"/>',
    '<rect x="16" y="66" width="308" height="4" rx="2" fill="url(#monorepo-map-bar-cpu)"/>',
    '<text x="32" y="92" fill="' + C.cpu + '" font-size="14" font-weight="700">Approche 1 · FibCPU/</text>',
    '<rect x="234" y="76" width="76" height="22" rx="11" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="272" y="91" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">10B · PGO</text>',
    '<text x="32" y="111" fill="' + C.sec + '" font-size="11">Clean Architecture · 23 paquets · 48 arêtes</text>',

    // C1
    '<rect x="30" y="122" width="280" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="170" y="141" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibcalc → app → orchestration</text>',
    '<text x="170" y="158" text-anchor="middle" fill="' + C.sec + '" font-size="11">CLI (-format bin|sci, -list/-range) · TUI</text>',

    '<line x1="170" y1="168" x2="170" y2="184" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-cpu)"/>',

    // C2
    '<rect x="30" y="186" width="280" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="170" y="205" text-anchor="middle" fill="' + C.cpu + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/fibonacci + internal/fibc</text>',
    '<text x="170" y="222" text-anchor="middle" fill="' + C.sec + '" font-size="11">Takahashi · Matrix · FFT · FIBC v1 · sci</text>',

    '<line x1="170" y1="232" x2="170" y2="248" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-cpu)"/>',

    // C3
    '<rect x="30" y="250" width="280" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="170" y="269" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/bigfft + memory/ (ADR-16)</text>',
    '<text x="170" y="286" text-anchor="middle" fill="' + C.sec + '" font-size="11">Schönhage-Strassen · arène ~2,66× · gc=0</text>',

    '<line x1="170" y1="296" x2="170" y2="312" stroke="' + C.ok + '" stroke-width="1.3" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',

    // C4 Oracle
    '<rect x="30" y="314" width="280" height="62" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="170" y="333" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">fibonacci_golden.json (26 goldens)</text>',
    '<text x="170" y="350" text-anchor="middle" fill="' + C.sec + '" font-size="11">10B en 8,80 s PGO (10,9 GiB) · 93,3 % couv.</text>',
    '<text x="170" y="366" text-anchor="middle" fill="' + C.muted + '" font-size="11">16 ADR · arch_test.go · 0 base 10</text>',

    // ---------------- COL 2: FibPolyglotte/ ----------------
    '<rect x="346" y="66" width="308" height="322" rx="12" fill="' + C.panel + '" stroke="' + C.polyBorder + '" stroke-width="1.2"/>',
    '<rect x="346" y="66" width="308" height="4" rx="2" fill="url(#monorepo-map-bar-poly)"/>',
    '<text x="362" y="92" fill="' + C.poly + '" font-size="14" font-weight="700">Approche 2 · FibPolyglotte/</text>',
    '<rect x="576" y="76" width="64" height="22" rx="11" fill="' + C.polyBg + '" stroke="' + C.polyBorder + '"/>',
    '<text x="608" y="91" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">10B · Fib</text>',
    '<text x="362" y="111" fill="' + C.sec + '" font-size="11">4 îlots isolés · ADR-0006 (100 % binaire)</text>',

    // P1 Oracle
    '<rect x="360" y="122" width="280" height="46" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="500" y="141" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">contracts/oracle.fibc (2 001)</text>',
    '<text x="500" y="158" text-anchor="middle" fill="' + C.sec + '" font-size="11">Binet binaire math.isqrt · ORA-01..06</text>',

    '<line x1="500" y1="168" x2="500" y2="184" stroke="' + C.poly + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-poly)"/>',

    // P2 Harness
    '<rect x="360" y="186" width="280" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="500" y="205" text-anchor="middle" fill="' + C.poly + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">contracts/ (cli · diff · echelle · bench)</text>',
    '<text x="500" y="222" text-anchor="middle" fill="' + C.sec + '" font-size="11">549 tests contrat · 77 PERF · 10 scén.</text>',

    '<line x1="500" y1="234" x2="500" y2="250" stroke="' + C.poly + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-poly)"/>',

    // P3 4 Islands
    '<rect x="360" y="252" width="280" height="76" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="500" y="271" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">4 îlots isolés · NTT 10B (Py int ≤ 10M)</text>',
    '<rect x="372" y="283" width="59" height="34" rx="6" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="401.5" y="299" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">Go</text>',
    '<text x="401.5" y="312" text-anchor="middle" fill="' + C.poly + '" font-size="9.5" font-family="' + FONT_MONO + '">NTT 10B</text>',
    '<rect x="438" y="283" width="59" height="34" rx="6" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="467.5" y="299" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">Rust</text>',
    '<text x="467.5" y="312" text-anchor="middle" fill="' + C.poly + '" font-size="9.5" font-family="' + FONT_MONO + '">NTT 10B</text>',
    '<rect x="504" y="283" width="59" height="34" rx="6" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="533.5" y="299" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">TS</text>',
    '<text x="533.5" y="312" text-anchor="middle" fill="' + C.poly + '" font-size="9.5" font-family="' + FONT_MONO + '">NTT 10B</text>',
    '<rect x="570" y="283" width="59" height="34" rx="6" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="599.5" y="299" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">Py</text>',
    '<text x="599.5" y="312" text-anchor="middle" fill="' + C.sec + '" font-size="9.5" font-family="' + FONT_MONO + '">int ≤10M</text>',

    // P4 Isolation badge
    '<rect x="360" y="340" width="280" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.border + '" stroke-dasharray="4 3"/>',
    '<text x="500" y="362" text-anchor="middle" fill="' + C.sec + '" font-size="11">FIBC v1 + --exp · 6 ADR · 0 lien inter-projets</text>',

    // ---------------- COL 3: FibGPU/ ----------------
    '<rect x="676" y="66" width="308" height="322" rx="12" fill="' + C.panel + '" stroke="' + C.gpuBorder + '" stroke-width="1.2"/>',
    '<rect x="676" y="66" width="308" height="4" rx="2" fill="url(#monorepo-map-bar-gpu)"/>',
    '<text x="692" y="92" fill="' + C.gpuLight + '" font-size="14" font-weight="700">Approche 3 · FibGPU/</text>',
    '<rect x="876" y="76" width="94" height="22" rx="11" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="923" y="91" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">10B · 1,43 s</text>',
    '<text x="692" y="111" fill="' + C.sec + '" font-size="11">Orchestrateur Go 0 dép. · 9 paquets / 9 arêtes</text>',

    // G1
    '<rect x="690" y="122" width="280" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="830" y="141" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibgpu → cli · bench</text>',
    '<text x="830" y="158" text-anchor="middle" fill="' + C.sec + '" font-size="11">5 cmd (run/list/verify/bench/colab) · 10 inv.</text>',

    '<line x1="830" y1="168" x2="830" y2="184" stroke="' + C.gpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    // G2
    '<rect x="690" y="186" width="280" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="830" y="205" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/protocol (JSONL v2 &lt; 2 Ko)</text>',
    '<text x="830" y="222" text-anchor="middle" fill="' + C.sec + '" font-size="11">COMMIT (sci) → CHALLENGE (8p) → PROOF</text>',

    '<line x1="830" y1="232" x2="830" y2="248" stroke="' + C.gpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    // G3
    '<rect x="690" y="250" width="280" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="830" y="269" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">Feuilles : fibc · oracle · colab</text>',
    '<text x="830" y="286" text-anchor="middle" fill="' + C.sec + '" font-size="11">"FIBC" v1 (+zstd) · Binet · WSL SSH</text>',

    '<line x1="830" y1="296" x2="830" y2="312" stroke="' + C.gpu + '" stroke-width="1.3" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    // G4 Workers
    '<rect x="690" y="314" width="280" height="62" rx="8" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="830" y="333" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11.5" font-weight="600">Workers natifs vérifiés (RTX 5080 / WSL2)</text>',
    '<text x="830" y="350" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">cuda-ntt 1,43 s · cpu-flint 9,38 s (10B)</text>',
    '<text x="830" y="366" text-anchor="middle" fill="' + C.muted + '" font-size="11">cuda-cufft 0,63 s (1B) · cible ≤ 2,227×10¹¹</text>',

    // ---------------- BOTTOM BUS: Read-only link + Consolidated Suite tests/ + Cockpit & Atlas ----------------
    '<rect x="16" y="398" width="968" height="144" rx="10" fill="#0D121C" stroke="rgba(16,185,129,0.28)"/>',

    // Top rail: Read-only FibGPU -> FibCPU bridge
    '<path d="M 760 388 L 760 420 L 235 420 L 235 393" fill="none" stroke="' + C.cpu + '" stroke-width="1.7" stroke-dasharray="6 4" marker-end="url(#monorepo-map-arrow-cpu)"/>',
    '<circle cx="760" cy="388" r="3.5" fill="' + C.gpuLight + '"/>',
    '<rect x="258" y="408" width="484" height="23" rx="11.5" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="500" y="423" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-family="' + FONT_MONO + '">Lecture seule → FibCPU : -format bin -q (SHA-256 ≤ 10⁸) + 26 goldens</text>',

    // Middle rail: Consolidated cross-approach test suite tests/
    '<line x1="170" y1="388" x2="170" y2="443" stroke="' + C.ok + '" stroke-width="1.5" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<line x1="500" y1="388" x2="500" y2="443" stroke="' + C.ok + '" stroke-width="1.5" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<line x1="830" y1="388" x2="830" y2="443" stroke="' + C.ok + '" stroke-width="1.5" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<rect x="28" y="446" width="944" height="34" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="500" y="467" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">tests/ + scripts/test-consolidated.{ps1,sh} · 11 cibles + verify · 0 CU · parité SHA-256 1M..10B</text>',

    // Bottom rail: Web Cockpit + Interactive Atlas
    '<rect x="28" y="490" width="606" height="40" rx="8" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '" stroke-width="1.2"/>',
    '<text x="331" y="507" text-anchor="middle" fill="' + C.cpu + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">Web Cockpit (cockpit/) · 127.0.0.1:8765 · 20 paq. Go · 42 REST + 2 SSE</text>',
    '<text x="331" y="523" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">SPA React 19 Black Dark Blueprint · 7/12 vues · 5 invariants AST · 102 Vitest · 11 E2E · 0 CU</text>',

    '<rect x="646" y="490" width="326" height="40" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="809" y="507" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">Atlas interactif (architecture/atlas/)</text>',
    '<text x="809" y="523" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">5 Archify + 5 Code Analysis · 100 % hors ligne · os.Root</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 2. FIBCPU ARCHITECTURE (0 0 620 520)
   * ========================================================================= */
  var fibcpuArch = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Architecture Clean Architecture de FibCPU avec 23 paquets et 48 arêtes verrouillées par arch_test.go, FIBC v1 et ADR-0016" font-family="' + FONT_SANS + '">',
    "<title>FibCPU (FibCalc) — Clean Architecture, FIBC v1 et garde arch_test.go</title>",
    "<defs>",
    marker("fibcpu-arch-arrow-sky", C.cpu),
    marker("fibcpu-arch-arrow-sec", C.sec),
    marker("fibcpu-arch-arrow-ok", C.ok),
    '<linearGradient id="fibcpu-arch-grad-core" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="rgba(56,189,248,0.16)"/><stop offset="100%" stop-color="rgba(56,189,248,0.04)"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="520" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="12" width="592" height="36" rx="9" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="28" y="35" fill="' + C.cpu + '" font-size="13.5" font-weight="700">FibCPU — Clean Architecture (post-ADR-0016)</text>',
    '<rect x="438" y="19" width="158" height="22" rx="11" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="517" y="34" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600">16 ADR · 10B (8,80 s)</text>',

    // Flank headers
    '<text x="92" y="108" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-weight="700" letter-spacing="0.6">PRÉSENTATION</text>',
    '<text x="528" y="108" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-weight="700" letter-spacing="0.6">CONFIG &amp; MÉMOIRE</text>',

    // ---------------- CENTRAL SPINE (x=194..426, w=232, cx=310) ----------------
    // 1. cmd/fibcalc
    '<rect x="206" y="58" width="208" height="42" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="76" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">cmd/fibcalc</text>',
    '<text x="310" y="92" text-anchor="middle" fill="' + C.sec + '" font-size="11">CLI (-format bin|sci) · TUI</text>',

    '<line x1="310" y1="100" x2="310" y2="116" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 2. internal/app
    '<rect x="194" y="118" width="232" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="138" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/app</text>',
    '<text x="310" y="155" text-anchor="middle" fill="' + C.sec + '" font-size="11">Composition root · -list/-range</text>',

    '<line x1="310" y1="164" x2="310" y2="182" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 3. internal/orchestration
    '<rect x="194" y="184" width="232" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="204" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/orchestration</text>',
    '<text x="310" y="222" text-anchor="middle" fill="' + C.sec + '" font-size="11">errgroup · comparaison · relais</text>',

    '<line x1="310" y1="232" x2="310" y2="252" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 4. internal/fibonacci
    '<rect x="194" y="254" width="232" height="74" rx="10" fill="url(#fibcpu-arch-grad-core)" stroke="' + C.cpu + '" stroke-width="1.5"/>',
    '<text x="310" y="275" text-anchor="middle" fill="' + C.cpu + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">internal/fibonacci</text>',
    '<text x="310" y="295" text-anchor="middle" fill="' + C.text + '" font-size="11">Takahashi · Matrix Strassen</text>',
    '<text x="310" y="313" text-anchor="middle" fill="' + C.sec + '" font-size="11">FFT · GMP (-tags) · 0 base 10</text>',

    '<line x1="310" y1="328" x2="310" y2="348" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 5. internal/bigfft
    '<rect x="194" y="350" width="232" height="72" rx="10" fill="' + C.elevated + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="310" y="370" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/bigfft</text>',
    '<text x="310" y="388" text-anchor="middle" fill="' + C.cpu + '" font-size="11">Schönhage-Strassen + sci O(1)</text>',
    '<text x="310" y="406" text-anchor="middle" fill="' + C.sec + '" font-size="11">largeWordPools · parallelSteal</text>',

    // ---------------- LEFT FLANK (x=14..170, w=156) ----------------
    // CLI + fibc
    '<rect x="14" y="118" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="92" y="137" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/cli</text>',
    '<text x="92" y="153" text-anchor="middle" fill="' + C.cpu + '" font-size="11">→ internal/fibc</text>',
    '<text x="92" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="11">FIBC v1 · sci · -o</text>',

    // TUI
    '<rect x="14" y="192" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="92" y="211" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/tui</text>',
    '<text x="92" y="227" text-anchor="middle" fill="' + C.cpu + '" font-size="11">Bubble Tea (Elm)</text>',
    '<text x="92" y="242" text-anchor="middle" fill="' + C.sec + '" font-size="11">runtime/metrics</text>',

    // Isolation rule callout
    '<rect x="14" y="266" width="156" height="62" rx="8" fill="' + C.roseBg + '" stroke="' + C.roseBorder + '" stroke-dasharray="4 3"/>',
    '<text x="92" y="286" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗ Jamais fibonacci</text>',
    '<text x="92" y="303" text-anchor="middle" fill="' + C.sec + '" font-size="11">Relais orchestration</text>',
    '<text x="92" y="319" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">ADR-0015 D3</text>',

    // Transverse leaves
    '<rect x="14" y="350" width="156" height="72" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '" stroke-dasharray="4 3"/>',
    '<text x="92" y="369" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700">Feuilles transverses</text>',
    '<text x="92" y="386" text-anchor="middle" fill="' + C.text + '" font-size="11" font-family="' + FONT_MONO + '">fibc · metrics · prog</text>',
    '<text x="92" y="402" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">apperrors · clock</text>',
    '<text x="92" y="416" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">format · ui</text>',

    // Left gutter arrows (x=170..194)
    '<line x1="194" y1="136" x2="173" y2="136" stroke="' + C.sec + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sec)"/>',
    '<path d="M 170 162 L 182 162 L 182 198 L 191 198" fill="none" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',
    '<line x1="170" y1="216" x2="191" y2="216" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // ---------------- RIGHT FLANK (x=450..606, w=156) ----------------
    // Config
    '<rect x="450" y="118" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="528" y="137" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/config</text>',
    '<text x="528" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">Flags · FIBCALC_*</text>',
    '<text x="528" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="11">Cascade des seuils</text>',

    // Calibration
    '<rect x="450" y="192" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="528" y="211" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">internal/calibration</text>',
    '<text x="528" y="227" text-anchor="middle" fill="' + C.sec + '" font-size="11">Profils JSON v5</text>',
    '<text x="528" y="242" text-anchor="middle" fill="' + C.sec + '" font-size="11">Microbench · balayages</text>',

    // Memory (Arena + GCController)
    '<rect x="450" y="264" width="156" height="64" rx="8" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="528" y="283" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">fibonacci/memory</text>',
    '<text x="528" y="300" text-anchor="middle" fill="' + C.text + '" font-size="11">Arène ~2,66× (ADR-16)</text>',
    '<text x="528" y="317" text-anchor="middle" fill="' + C.sec + '" font-size="11">GCController · gc=0</text>',

    // Fibmath
    '<rect x="450" y="350" width="156" height="72" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="528" y="369" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">fibonacci/fibmath</text>',
    '<text x="528" y="386" text-anchor="middle" fill="' + C.ok + '" font-size="11">0 import interne</text>',
    '<text x="528" y="402" text-anchor="middle" fill="' + C.sec + '" font-size="11">BitsFor · n ≤ 93</text>',
    '<text x="528" y="416" text-anchor="middle" fill="' + C.muted + '" font-size="11">GrowthFactor</text>',

    // Right gutter arrows (x=426..450)
    '<line x1="426" y1="136" x2="447" y2="136" stroke="' + C.sec + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sec)"/>',
    '<path d="M 426 152 L 438 152 L 438 212 L 447 212" fill="none" stroke="' + C.sec + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sec)"/>',
    '<path d="M 450 238 L 438 238 L 438 268 L 429 268" fill="none" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',
    '<line x1="426" y1="296" x2="447" y2="296" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',
    '<path d="M 426 318 L 438 318 L 438 380 L 447 380" fill="none" stroke="' + C.ok + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-ok)"/>',

    // ---------------- BOTTOM GUARD BAR ----------------
    '<rect x="14" y="440" width="592" height="68" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="310" y="461" text-anchor="middle" fill="' + C.ok + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">Garde mécanique : internal/arch_test.go</text>',
    '<text x="310" y="480" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">TestArchitectureLayering (go list) : 23 paquets · 48 arêtes exactes · 0 cycle</text>',
    '<text x="310" y="498" text-anchor="middle" fill="' + C.sec + '" font-size="11">cmd/generate-golden (26 goldens) · internal/fibc · 16 ADR (0001–0016)</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 3. FIBPOLYGLOTTE CONTRACT HUB (0 0 620 520)
   * ========================================================================= */
  var fibpolyContract = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Architecture en étoile de FibPolyglotte reliant le contrat CLI FIBC v1 et l oracle oracle.fibc aux quatre implémentations isolées Go, Rust, TypeScript et Python" font-family="' + FONT_SANS + '">',
    "<title>FibPolyglotte (Fib) — Contrat CLI FIBC v1 + --exp et 4 îlots isolés</title>",
    "<defs>",
    marker("fibpoly-contract-arrow-amber", C.poly),
    marker("fibpoly-contract-arrow-sec", C.sec),
    '<linearGradient id="fibpoly-contract-grad-hub" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="rgba(245,158,11,0.16)"/><stop offset="100%" stop-color="rgba(245,158,11,0.04)"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="520" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="34" rx="9" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="28" y="32" fill="' + C.poly + '" font-size="13.5" font-weight="700">FibPolyglotte (Fib) — Hub contrat FIBC v1 &amp; 4 îlots</text>',
    '<rect x="434" y="16" width="162" height="22" rx="11" fill="' + C.polyBg + '" stroke="' + C.polyBorder + '"/>',
    '<text x="515" y="31" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600">ADR-0006 · 100 % binaire</text>',

    // ---------------- TOP 2 ISLANDS (y=54..174, h=120) ----------------
    // Top-Left: Go
    '<rect x="16" y="54" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="28" y="74" fill="' + C.text + '" font-size="12.5" font-weight="700">Go</text>',
    '<text x="52" y="74" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">go/</text>',
    '<text x="278" y="74" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">0 dép. · NTT 2³² (10B)</text>',
    // Seam 1 Bib (top)
    '<rect x="26" y="83" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="153" y="98" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · fib.go + ntt.go</text>',
    '<text x="153" y="113" text-anchor="middle" fill="' + C.sec + '" font-size="11">math/big · NTT 2p 64b CRT · FIBC v1</text>',
    '<line x1="153" y1="129" x2="153" y2="121" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    // Seam 2 CLI (bottom, faces hub)
    '<rect x="26" y="130" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="153" y="145" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · cmd/fib/main.go</text>',
    '<text x="153" y="160" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · streaming 64 Kio</text>',

    // Isolation barrier top
    '<line x1="310" y1="62" x2="310" y2="168" stroke="' + C.roseBorder + '" stroke-width="1.2" stroke-dasharray="4 3"/>',
    '<circle cx="310" cy="114" r="11" fill="' + C.bg + '" stroke="' + C.roseBorder + '"/>',
    '<text x="310" y="118" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗</text>',

    // Top-Right: Rust
    '<rect x="330" y="54" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="342" y="74" fill="' + C.text + '" font-size="12.5" font-weight="700">Rust</text>',
    '<text x="378" y="74" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">rust/</text>',
    '<text x="592" y="74" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">num-bigint · NTT 2³² (10B)</text>',
    // Seam 1 Bib (top)
    '<rect x="340" y="83" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="467" y="98" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · src/lib.rs + ntt.rs</text>',
    '<text x="467" y="113" text-anchor="middle" fill="' + C.sec + '" font-size="11">BinaryTerm · NTT 2p 64b · FIBC v1</text>',
    '<line x1="467" y1="129" x2="467" y2="121" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    // Seam 2 CLI (bottom, faces hub)
    '<rect x="340" y="130" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="467" y="145" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · src/main.rs</text>',
    '<text x="467" y="160" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · BufWriter 64 Kio</text>',

    // ---------------- SPOKES TOP (Hub y=204 -> Islands y=174) ----------------
    '<line x1="153" y1="204" x2="153" y2="177" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',
    '<line x1="467" y1="204" x2="467" y2="177" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',

    // ---------------- CENTRAL HUB (x=40..580, y=204..324, w=540, h=120) ----------------
    '<rect x="40" y="204" width="540" height="120" rx="12" fill="url(#fibpoly-contract-grad-hub)" stroke="' + C.poly + '" stroke-width="1.6"/>',
    '<text x="58" y="226" fill="' + C.poly + '" font-size="12.5" font-weight="700">HUB CONTRAT CLI &amp; HARNAIS (contracts/)</text>',
    '<text x="562" y="226" text-anchor="end" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">lancement.ts · ADR-0005/06</text>',

    // Row 1 inside hub
    '<rect x="54" y="236" width="250" height="38" rx="7" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="179" y="252" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600">Contrat FIBC v1 + --exp O(1)</text>',
    '<text x="179" y="267" text-anchor="middle" fill="' + C.sec + '" font-size="11">N ≤ 10B · --list ≤ 100k · codes 0/2/3</text>',

    '<rect x="316" y="236" width="250" height="38" rx="7" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="441" y="252" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Oracle oracle.fibc (2 001 trames)</text>',
    '<text x="441" y="267" text-anchor="middle" fill="' + C.sec + '" font-size="11">Binet binaire math.isqrt · ORA-01..06</text>',

    // Row 2 inside hub: 3 pillars
    '<rect x="54" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="136" y="296" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="700">549 tests contrat</text>',
    '<text x="136" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">4×132 CLI · 6 ORA · 15 HAR</text>',

    '<rect x="228" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="310" y="296" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">Différentiel &amp; Échelle</text>',
    '<text x="310" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">1M..10B · streaming O(1)</text>',

    '<rect x="402" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="484" y="296" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">Banc A/B apparié</text>',
    '<text x="484" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">10 scén. · --contre REF</text>',

    // ---------------- SPOKES BOTTOM (Hub y=324 -> Islands y=354) ----------------
    '<line x1="153" y1="324" x2="153" y2="351" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',
    '<line x1="467" y1="324" x2="467" y2="351" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',

    // ---------------- BOTTOM 2 ISLANDS (y=354..474, h=120) ----------------
    // Bottom-Left: TypeScript
    '<rect x="16" y="354" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="28" y="374" fill="' + C.text + '" font-size="12.5" font-weight="700">TypeScript</text>',
    '<text x="102" y="374" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">ts/</text>',
    '<text x="278" y="374" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">0 dép. · NTT 2²⁶ (10B)</text>',
    // Seam 2 CLI (top, faces hub)
    '<rect x="26" y="383" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="153" y="398" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · src/cli.ts</text>',
    '<text x="153" y="413" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · worker_threads SAB</text>',
    '<line x1="153" y1="419" x2="153" y2="428" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    // Seam 1 Bib (bottom)
    '<rect x="26" y="430" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="153" y="445" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · src/fib.ts + ntt.ts</text>',
    '<text x="153" y="460" text-anchor="middle" fill="' + C.sec + '" font-size="11">BigInt · NTT 3p 32b · FIBC v1</text>',

    // Isolation barrier bottom
    '<line x1="310" y1="362" x2="310" y2="468" stroke="' + C.roseBorder + '" stroke-width="1.2" stroke-dasharray="4 3"/>',
    '<circle cx="310" cy="414" r="11" fill="' + C.bg + '" stroke="' + C.roseBorder + '"/>',
    '<text x="310" y="418" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗</text>',

    // Bottom-Right: Python
    '<rect x="330" y="354" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="342" y="374" fill="' + C.text + '" font-size="12.5" font-weight="700">Python</text>',
    '<text x="392" y="374" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">python/</text>',
    '<text x="592" y="374" text-anchor="end" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">0 dép. · int pur ≤ 10M</text>',
    // Seam 2 CLI (top, faces hub)
    '<rect x="340" y="383" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="467" y="398" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · fib.py (-I -S)</text>',
    '<text x="467" y="413" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · streaming O(N) RAM</text>',
    '<line x1="467" y1="419" x2="467" y2="428" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    // Seam 1 Bib (bottom)
    '<rect x="340" y="430" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="467" y="445" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · fib.py (ADR-0006)</text>',
    '<text x="467" y="460" text-anchor="middle" fill="' + C.sec + '" font-size="11">100 % int Karatsuba (0 Decimal)</text>',

    // Footer
    '<rect x="16" y="484" width="588" height="26" rx="7" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="310" y="501" text-anchor="middle" fill="' + C.sec + '" font-size="11">77 gardes PERF · 549 tests contrat · 6 ADR (0001–0006) · 0 base 10</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 4. FIBGPU PIPELINE (0 0 620 520)
   * ========================================================================= */
  var fibgpuPipeline = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Pipeline FibGPU reliant l orchestrateur Go zéro dépendance aux trois moteurs natifs vérifiés via le protocole JSONL v2 produisant FIBC v1 et sci O(1)" font-family="' + FONT_SANS + '">',
    "<title>FibGPU — Orchestrateur Go, protocole JSONL v2 &lt; 2 Ko et moteurs natifs vérifiés</title>",
    "<defs>",
    marker("fibgpu-pipeline-arrow-gpu", C.gpuLight),
    marker("fibgpu-pipeline-arrow-cpu", C.cpu),
    marker("fibgpu-pipeline-arrow-ok", C.ok),
    '<linearGradient id="fibgpu-pipeline-grad-proto" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="rgba(168,85,247,0.14)"/><stop offset="100%" stop-color="rgba(16,185,129,0.10)"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="520" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="34" rx="9" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="28" y="32" fill="' + C.gpuLight + '" font-size="13.5" font-weight="700">FibGPU — Orchestrateur Go &amp; moteurs natifs (v2)</text>',
    '<rect x="394" y="16" width="202" height="22" rx="11" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="495" y="31" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">0 dép. Go · 9 paq. / 9 arêtes</text>',

    // ---------------- ZONE 1: GO ORCHESTRATOR (y=52..198, h=146) ----------------
    '<rect x="14" y="52" width="592" height="146" rx="11" fill="' + C.panel + '" stroke="' + C.gpuBorder + '" stroke-width="1.2"/>',

    // Top chain inside Zone 1 (y=62..106)
    '<rect x="26" y="62" width="110" height="44" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="81" y="81" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibgpu</text>',
    '<text x="81" y="97" text-anchor="middle" fill="' + C.sec + '" font-size="11">Signaux OS</text>',

    '<line x1="136" y1="84" x2="152" y2="84" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    '<rect x="154" y="62" width="144" height="44" rx="7" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="226" y="81" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/cli</text>',
    '<text x="226" y="97" text-anchor="middle" fill="' + C.sec + '" font-size="11">5 cmd (list) · 0/2/3/4/5</text>',

    '<line x1="298" y1="84" x2="314" y2="84" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    '<rect x="316" y="62" width="128" height="44" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="380" y="81" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/bench</text>',
    '<text x="380" y="97" text-anchor="middle" fill="' + C.sec + '" font-size="11">Stats · cu_delta</text>',

    '<line x1="444" y1="84" x2="460" y2="84" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    '<rect x="462" y="62" width="132" height="44" rx="7" fill="' + C.gpuBg + '" stroke="' + C.gpu + '" stroke-width="1.3"/>',
    '<text x="528" y="81" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/protocol</text>',
    '<text x="528" y="97" text-anchor="middle" fill="' + C.text + '" font-size="11">JSONL v2 &lt; 2 Ko</text>',

    // Leaves label row
    '<text x="28" y="124" fill="' + C.ok + '" font-size="11" font-weight="700" letter-spacing="0.5">3 FEUILLES PURES (0 IMPORT INTERNE)</text>',
    '<text x="594" y="124" text-anchor="end" fill="' + C.sec + '" font-size="11">10 invariants · schema v2 · 0 base 10</text>',

    // 3 Pure Leaves (y=132..188, h=56)
    '<rect x="26" y="132" width="182" height="56" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="117" y="150" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">internal/fibc</text>',
    '<text x="117" y="166" text-anchor="middle" fill="' + C.text + '" font-size="11">"FIBC" v1 · SHA-256</text>',
    '<text x="117" y="181" text-anchor="middle" fill="' + C.sec + '" font-size="11">zstd RFC 8878 · list</text>',

    '<rect x="219" y="132" width="182" height="56" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="310" y="150" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">internal/oracle</text>',
    '<text x="310" y="166" text-anchor="middle" fill="' + C.text + '" font-size="11">mod 64b · Binet · sci</text>',
    '<text x="310" y="181" text-anchor="middle" fill="' + C.cpu + '" font-size="11">Pont FibCPU (bin ≤10⁸)</text>',

    '<rect x="412" y="132" width="182" height="56" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="503" y="150" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">internal/colab</text>',
    '<text x="503" y="166" text-anchor="middle" fill="' + C.text + '" font-size="11">WSL CLI · --auth=adc</text>',
    '<text x="503" y="181" text-anchor="middle" fill="' + C.sec + '" font-size="11">SessionGuard · SSH</text>',

    // Connector Zone 1 <-> Zone 2
    '<line x1="296" y1="198" x2="296" y2="213" stroke="' + C.gpuLight + '" stroke-width="1.6" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',
    '<line x1="324" y1="215" x2="324" y2="200" stroke="' + C.ok + '" stroke-width="1.6" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',

    // ---------------- ZONE 2: JSONL PROTOCOL (y=215..301, h=86) ----------------
    '<rect x="14" y="215" width="592" height="86" rx="11" fill="url(#fibgpu-pipeline-grad-proto)" stroke="' + C.gpu + '" stroke-width="1.4" stroke-dasharray="6 3"/>',
    '<text x="28" y="236" fill="' + C.text + '" font-size="11.5" font-weight="700">Protocole JSONL v2 &lt; 2 Ko (≤ 2 048 o/ligne)</text>',
    '<rect x="372" y="222" width="96" height="20" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="420" y="236" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600">Local (0 CU)</text>',
    '<rect x="476" y="222" width="118" height="20" rx="10" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="535" y="236" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600">Colab (opt-in)</text>',

    // 3 protocol steps
    '<rect x="26" y="248" width="174" height="42" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="113" y="265" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">1. COMMIT</text>',
    '<text x="113" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="11">sha256 · bitlen · sci O(1)</text>',

    '<line x1="200" y1="269" x2="218" y2="269" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    '<rect x="220" y="248" width="180" height="42" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="310" y="265" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">2. CHALLENGE</text>',
    '<text x="310" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="11">8 premiers hors 36 interdits</text>',

    '<line x1="400" y1="269" x2="418" y2="269" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',

    '<rect x="420" y="248" width="174" height="42" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="507" y="265" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">3. PROOF</text>',
    '<text x="507" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="11">16 résidus · Cassini · doubl.</text>',

    // Fan-out arrows Zone 2 -> 3 Native Engines
    '<line x1="108" y1="301" x2="108" y2="320" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-cpu)"/>',
    '<line x1="310" y1="301" x2="310" y2="320" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',
    '<line x1="512" y1="301" x2="512" y2="320" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    // ---------------- ZONE 3: 3 NATIVE ENGINES (y=323..433, h=110) ----------------
    // Engine 1: cpu-flint
    '<rect x="14" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '" stroke-width="1.3"/>',
    '<text x="26" y="344" fill="' + C.cpu + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cpu-flint</text>',
    '<rect x="148" y="330" width="44" height="19" rx="9.5" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="170" y="343" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-family="' + FONT_MONO + '">AVX2</text>',
    '<text x="26" y="366" fill="' + C.text + '" font-size="11">FLINT 3.6.0 statique (C17)</text>',
    '<text x="26" y="384" fill="' + C.sec + '" font-size="11">flint_mpn_* 64b · RAM ≤ 90 %</text>',
    '<text x="26" y="402" fill="' + C.ok + '" font-size="11" font-weight="600">10B live : 9,38 s (6,7 s calc)</text>',
    '<text x="26" y="422" fill="' + C.muted + '" font-size="11">WSL2 local / Colab CPU</text>',

    // Engine 2: cuda-cufft
    '<rect x="216" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '" stroke-width="1.3"/>',
    '<text x="228" y="344" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cuda-cufft</text>',
    '<rect x="348" y="330" width="46" height="19" rx="9.5" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="371" y="343" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">FP64</text>',
    '<text x="228" y="366" fill="' + C.text + '" font-size="11">CUFFT_D2Z / Z2D (CUDA 13)</text>',
    '<text x="228" y="384" fill="' + C.sec + '" font-size="11">SignedCarryOp · roe &lt; 0,40</text>',
    '<text x="228" y="402" fill="' + C.ok + '" font-size="11" font-weight="600">1B live : 0,63 s · 10B exit 4</text>',
    '<text x="228" y="422" fill="' + C.muted + '" font-size="11">Garde VRAM (&gt;16 Go) vérifiée</text>',

    // Engine 3: cuda-ntt
    '<rect x="418" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.gpu + '" stroke-width="1.5"/>',
    '<text x="430" y="344" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cuda-ntt</text>',
    '<rect x="546" y="330" width="50" height="19" rx="9.5" fill="' + C.gpuBg + '" stroke="' + C.gpu + '"/>',
    '<text x="571" y="343" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">int64</text>',
    '<text x="430" y="366" fill="' + C.text + '" font-size="11">2×64b (p1, p2) + radix-3</text>',
    '<text x="430" y="384" fill="' + C.sec + '" font-size="11">CRT uint128 + CUB · 0 ROE</text>',
    '<text x="430" y="402" fill="' + C.ok + '" font-size="11" font-weight="600">10B RTX 5080 : 1,43 s (wall)</text>',
    '<text x="430" y="422" fill="' + C.gpuLight + '" font-size="11">Cible ≤ 2,227×10¹¹ (~80,8 Go)</text>',

    // Converge arrows -> FIBC v1
    '<line x1="108" y1="433" x2="108" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',
    '<line x1="310" y1="433" x2="310" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',
    '<line x1="512" y1="433" x2="512" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',

    // ---------------- ZONE 4: FIBC v1 OUTPUT (y=453..509, h=56) ----------------
    '<rect x="14" y="453" width="592" height="56" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="28" y="474" fill="' + C.ok + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">Sortie canonique "FIBC" v1 (+ --zstd) &amp; sci O(1)</text>',
    '<text x="28" y="495" fill="' + C.sec + '" font-size="11">En-tête 24 o LE + L limbs uint64_le · list streaming · export post-PROOF</text>',
    '<rect x="448" y="465" width="146" height="30" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="521" y="484" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">P_miss ≤ 1,60×10⁻⁷²</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 5. PERFORMANCE & SCALE OVERVIEW (0 0 1000 440)
   * ========================================================================= */
  var perfOverview = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 440" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Comparatif en deux panneaux : plages d indices vérifiées jusqu à 10B à gauche et mesures live de parité SHA-256 consolidée à 10B et 1B sur Core Ultra 9 275HX et RTX 5080 à droite" font-family="' + FONT_SANS + '">',
    "<title>Plages d'indices vérifiées et mesures live en parité SHA-256 consolidée (1B et 10B)</title>",
    "<defs>",
    '<pattern id="perf-overview-hatch-gpu" width="10" height="10" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">',
    '<rect width="10" height="10" fill="rgba(168,85,247,0.16)"/>',
    '<line x1="0" y1="0" x2="0" y2="10" stroke="rgba(192,132,252,0.58)" stroke-width="3"/>',
    "</pattern>",
    '<linearGradient id="perf-overview-grad-cpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#0284C7"/><stop offset="100%" stop-color="#38BDF8"/></linearGradient>',
    '<linearGradient id="perf-overview-grad-poly" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#D97706"/><stop offset="100%" stop-color="#F59E0B"/></linearGradient>',
    '<linearGradient id="perf-overview-grad-gpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#7E22CE"/><stop offset="100%" stop-color="#C084FC"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="1000" height="440" rx="14" fill="' + C.bg + '"/>',

    // =========================================================================
    // LEFT PANEL: Plages d'indices couvertes (x=16..488, w=472, y=14..426, h=412)
    // =========================================================================
    '<rect x="16" y="14" width="472" height="412" rx="12" fill="' + C.panel + '" stroke="' + C.border + '"/>',
    '<text x="34" y="41" fill="' + C.text + '" font-size="14.5" font-weight="700">Plages d\'indices F(n) vérifiées</text>',
    '<text x="34" y="59" fill="' + C.sec + '" font-size="11">Échelle log (10⁴ → 2,227×10¹¹) · parité FIBC v1 SHA-256 à 10B</text>',

    // Vertical grid lines (log10 4..12 => x = 42 + (d-4)*52.5, x0=42, x1=462)
    '<line x1="42" y1="78" x2="42" y2="332" stroke="' + C.borderSoft + '"/>',
    '<line x1="94.5" y1="78" x2="94.5" y2="332" stroke="rgba(255,255,255,0.04)"/>',
    '<line x1="147" y1="78" x2="147" y2="332" stroke="' + C.borderSoft + '"/>',
    '<line x1="199.5" y1="78" x2="199.5" y2="332" stroke="rgba(255,255,255,0.06)"/>',
    '<line x1="252" y1="78" x2="252" y2="332" stroke="' + C.borderSoft + '"/>',
    '<line x1="304.5" y1="78" x2="304.5" y2="332" stroke="rgba(255,255,255,0.06)"/>',
    '<line x1="357" y1="78" x2="357" y2="332" stroke="rgba(16,185,129,0.45)" stroke-dasharray="4 3"/>',
    '<line x1="409.5" y1="78" x2="409.5" y2="332" stroke="rgba(255,255,255,0.04)"/>',
    '<line x1="462" y1="78" x2="462" y2="332" stroke="' + C.borderSoft + '"/>',

    // Baseline axis
    '<line x1="42" y1="332" x2="462" y2="332" stroke="' + C.border + '"/>',
    '<text x="42" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10⁴</text>',
    '<text x="147" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10⁶</text>',
    '<text x="252" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10⁸</text>',
    '<text x="357" y="349" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">10¹⁰</text>',
    '<text x="462" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10¹²</text>',

    // Track 1: FibPolyglotte (10^4 -> 10^10, x=42..357, w=315; Py marker at 10^7 x=199.5)
    '<text x="42" y="96" fill="' + C.poly + '" font-size="12.5" font-weight="700">FibPolyglotte/</text>',
    '<text x="146" y="96" fill="' + C.sec + '" font-size="11">Certifié 10B (Go/Rust NTT · TS ≤ 10B)</text>',
    '<rect x="42" y="106" width="315" height="28" rx="5" fill="url(#perf-overview-grad-poly)"/>',
    '<line x1="199.5" y1="104" x2="199.5" y2="136" stroke="' + C.bg + '" stroke-width="2"/>',
    '<text x="195" y="124" text-anchor="end" fill="' + C.bg + '" font-size="10.5" font-weight="700" font-family="' + FONT_MONO + '">Py ≤ 10M</text>',
    '<text x="366" y="124" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">10B</text>',
    '<text x="42" y="148" fill="' + C.muted + '" font-size="11">10B : Rust 19,2 s · Go 21,9 s · 549 tests contrat · ADR-0006</text>',

    // Track 2: FibCPU (10^4 -> 10^10, x=42..357, w=315)
    '<text x="42" y="176" fill="' + C.cpu + '" font-size="12.5" font-weight="700">FibCPU/</text>',
    '<text x="104" y="176" fill="' + C.sec + '" font-size="11">Vérifié jusqu\'à 10B (ADR-0016 · gc=0)</text>',
    '<rect x="42" y="186" width="315" height="28" rx="5" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="366" y="204" fill="' + C.cpu + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">10B</text>',
    '<text x="42" y="228" fill="' + C.cpu + '" font-size="11" font-family="' + FONT_MONO + '">10B : 8,80 s PGO (13,56 s suite) · 10,9 GiB PeakWS</text>',

    // Track 3: FibGPU (verified 10^4 -> 10^10 x=42..357, target 10^10 -> 2.227e11 x=357..428)
    '<text x="42" y="256" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700">FibGPU/</text>',
    '<text x="104" y="256" fill="' + C.ok + '" font-size="11">Live 10B (RTX 5080) → cible 2,227×10¹¹</text>',
    '<rect x="42" y="266" width="315" height="28" rx="5" fill="url(#perf-overview-grad-gpu)"/>',
    '<rect x="357" y="266" width="71" height="28" rx="4" fill="url(#perf-overview-hatch-gpu)" stroke="' + C.gpu + '" stroke-width="1.6" stroke-dasharray="5 3"/>',
    '<line x1="428" y1="261" x2="428" y2="299" stroke="' + C.gpuLight + '" stroke-width="1.5"/>',
    '<text x="42" y="312" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">10B live : cuda-ntt 1,43 s · cpu-flint 9,38 s · cible ~80,8 Go</text>',

    // Legend box
    '<rect x="28" y="366" width="448" height="44" rx="8" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<rect x="40" y="381" width="16" height="13" rx="3" fill="' + C.ok + '"/>',
    '<text x="63" y="392" fill="' + C.text + '" font-size="11">Vérifié parité SHA-256 (tests/)</text>',
    '<rect x="248" y="381" width="16" height="13" rx="3" fill="url(#perf-overview-hatch-gpu)" stroke="' + C.gpu + '" stroke-width="1.3" stroke-dasharray="4 2"/>',
    '<text x="271" y="392" fill="' + C.gpuLight + '" font-size="11">Capacité cible GPU 96 Go</text>',

    // =========================================================================
    // RIGHT PANEL: Parité SHA-256 consolidée (x=504..984, w=480, y=14..426, h=412)
    // =========================================================================
    '<rect x="504" y="14" width="480" height="412" rx="12" fill="' + C.panel + '" stroke="' + C.border + '"/>',
    '<text x="522" y="41" fill="' + C.text + '" font-size="14.5" font-weight="700">Parité SHA-256 consolidée</text>',
    '<rect x="746" y="24" width="222" height="24" rx="12" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="857" y="40" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600">✓ 0 CU · Core Ultra 9 + RTX 5080</text>',

    // --- Sub-block A: F(10B) 5/5 targets (linear scale 0..25s, maxW=240) ---
    '<rect x="520" y="58" width="448" height="170" rx="10" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="534" y="78" fill="' + C.gpuLight + '" font-size="12" font-weight="700">F(10B) · 5/5 cibles · ~868 Mo FIBC v1</text>',
    '<text x="954" y="78" text-anchor="end" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">sha256:725499faec5b</text>',
    '<text x="534" y="94" fill="' + C.sec + '" font-size="10.5">Temps wall suite tests/ (calcul + streaming FIBC v1 + SHA-256)</text>',

    // 5 bars (x=612, maxW=240 for 25s => 9.6 px/s)
    // cuda-ntt: 1.43s (w=14)
    '<text x="604" y="116" text-anchor="end" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">cuda-ntt</text>',
    '<rect x="612" y="105" width="240" height="13" rx="3.5" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="105" width="14" height="13" rx="3.5" fill="url(#perf-overview-grad-gpu)"/>',
    '<text x="634" y="116" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">1,43 s</text>',

    // cpu-flint: 9.38s (w=90)
    '<text x="604" y="137" text-anchor="end" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">cpu-flint</text>',
    '<rect x="612" y="126" width="240" height="13" rx="3.5" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="126" width="90" height="13" rx="3.5" fill="url(#perf-overview-grad-gpu)"/>',
    '<text x="710" y="137" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">9,38 s</text>',

    // fibcpu:fast: 13.56s (w=130)
    '<text x="604" y="158" text-anchor="end" fill="' + C.cpu + '" font-size="11" font-family="' + FONT_MONO + '">fibcpu:fast</text>',
    '<rect x="612" y="147" width="240" height="13" rx="3.5" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="147" width="130" height="13" rx="3.5" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="750" y="158" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">13,56 s</text>',

    // poly:rust: 19.23s (w=185)
    '<text x="604" y="179" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">poly:rust</text>',
    '<rect x="612" y="168" width="240" height="13" rx="3.5" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="168" width="185" height="13" rx="3.5" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="805" y="179" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">19,23 s</text>',

    // poly:go: 21.93s (w=211)
    '<text x="604" y="200" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">poly:go</text>',
    '<rect x="612" y="189" width="240" height="13" rx="3.5" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="189" width="211" height="13" rx="3.5" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="831" y="200" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">21,93 s</text>',

    '<text x="534" y="220" fill="' + C.muted + '" font-size="10.5">cuda-cufft garde VRAM exit 4 (288 ms) · FibCPU pur PGO : 8,80 s</text>',

    // --- Sub-block B: F(1B) 6/6 targets (linear scale 0..2500ms, maxW=240) ---
    '<rect x="520" y="238" width="448" height="176" rx="10" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="534" y="258" fill="' + C.cpu + '" font-size="12" font-weight="700">F(1B) · 6/6 cibles · 694,2 M bits</text>',
    '<text x="954" y="258" text-anchor="end" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">sha256:c084099bdc04</text>',
    '<text x="534" y="274" fill="' + C.sec + '" font-size="10.5">sci (P=7) : 7.952318e+208987639 · parité exacte inter-approches</text>',

    // 6 bars (x=612, maxW=240 for 2500ms => 0.096 px/ms)
    // cuda-ntt: 477ms (w=46)
    '<text x="604" y="294" text-anchor="end" fill="' + C.gpuLight + '" font-size="10.5" font-family="' + FONT_MONO + '">cuda-ntt</text>',
    '<rect x="612" y="284" width="240" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="284" width="46" height="12" rx="3" fill="url(#perf-overview-grad-gpu)"/>',
    '<text x="666" y="294" fill="' + C.ok + '" font-size="10.5" font-weight="700" font-family="' + FONT_MONO + '">477 ms</text>',

    // cuda-cufft: 626ms (w=60)
    '<text x="604" y="312" text-anchor="end" fill="' + C.gpuLight + '" font-size="10.5" font-family="' + FONT_MONO + '">cuda-cufft</text>',
    '<rect x="612" y="302" width="240" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="302" width="60" height="12" rx="3" fill="url(#perf-overview-grad-gpu)"/>',
    '<text x="680" y="312" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">626 ms (roe 0,012)</text>',

    // cpu-flint: 757ms (w=73)
    '<text x="604" y="330" text-anchor="end" fill="' + C.gpuLight + '" font-size="10.5" font-family="' + FONT_MONO + '">cpu-flint</text>',
    '<rect x="612" y="320" width="240" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="320" width="73" height="12" rx="3" fill="url(#perf-overview-grad-gpu)"/>',
    '<text x="693" y="330" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">757 ms</text>',

    // fibcpu:fast: 1277ms (w=123)
    '<text x="604" y="348" text-anchor="end" fill="' + C.cpu + '" font-size="10.5" font-family="' + FONT_MONO + '">fibcpu:fast</text>',
    '<rect x="612" y="338" width="240" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="338" width="123" height="12" rx="3" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="743" y="348" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">1 277 ms</text>',

    // poly:rust: 1939ms (w=186)
    '<text x="604" y="366" text-anchor="end" fill="' + C.poly + '" font-size="10.5" font-family="' + FONT_MONO + '">poly:rust</text>',
    '<rect x="612" y="356" width="240" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="356" width="186" height="12" rx="3" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="806" y="366" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">1 939 ms</text>',

    // poly:go: 2231ms (w=214)
    '<text x="604" y="384" text-anchor="end" fill="' + C.poly + '" font-size="10.5" font-family="' + FONT_MONO + '">poly:go</text>',
    '<rect x="612" y="374" width="240" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="612" y="374" width="214" height="12" rx="3" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="834" y="384" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">2 231 ms</text>',

    '<text x="534" y="405" fill="' + C.muted + '" font-size="10.5">1M &amp; 10M : 11/11 cibles · 100M : 8/8 (poly:ts 1,79 s, fibcpu 136 ms)</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 6. DECISION FLOW (0 0 620 508)
   * ========================================================================= */
  var decisionFlow = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 508" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Arbre de décision architectural permettant de choisir entre FibPolyglotte, FibCPU, FibGPU, la suite tests/ et le Web Cockpit avec Atlas interactif" font-family="' + FONT_SANS + '">',
    "<title>Arbre de décision architectural — FibPolyglotte, FibCPU, FibGPU, tests/ et Web Cockpit</title>",
    "<defs>",
    marker("decision-flow-arrow-poly", C.poly),
    marker("decision-flow-arrow-cpu", C.cpu),
    marker("decision-flow-arrow-gpu", C.gpuLight),
    '<linearGradient id="decision-flow-grad-root" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#171E2E"/><stop offset="100%" stop-color="#1E293B"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="508" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="32" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="28" y="31" fill="' + C.text + '" font-size="13.5" font-weight="700">Arbre de décision architectural</text>',
    '<text x="592" y="30" text-anchor="end" fill="' + C.ok + '" font-size="11">FIBC v1 commun · validé par tests/ (0 CU)</text>',

    // ---------------- Q1 ROOT (y=52..98) ----------------
    '<rect x="145" y="52" width="330" height="46" rx="23" fill="url(#decision-flow-grad-root)" stroke="' + C.border + '" stroke-width="1.4"/>',
    '<text x="310" y="73" text-anchor="middle" fill="' + C.text + '" font-size="13" font-weight="700">Quel est l\'objectif principal ?</text>',
    '<text x="310" y="90" text-anchor="middle" fill="' + C.sec + '" font-size="11">Trois laboratoires vérifiés jusqu\'à 10B en parité SHA-256</text>',

    // Bus from Q1 (y=98 -> y=114 -> 3 vertical drops at x=104, 310, 512)
    '<line x1="310" y1="98" x2="310" y2="114" stroke="' + C.sec + '" stroke-width="1.5"/>',
    '<line x1="104" y1="114" x2="512" y2="114" stroke="' + C.sec + '" stroke-width="1.5"/>',
    '<line x1="104" y1="114" x2="104" y2="173" stroke="' + C.poly + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-poly)"/>',
    '<line x1="310" y1="114" x2="310" y2="173" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-cpu)"/>',
    '<line x1="512" y1="114" x2="512" y2="181" stroke="' + C.gpuLight + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-gpu)"/>',

    // 3 Condition pills (y=124..160, h=36)
    '<rect x="18" y="124" width="172" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="104" y="139" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600">Contrat polyglotte</text>',
    '<text x="104" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">4 langages · 10B (Py ≤10M)</text>',

    '<rect x="220" y="124" width="180" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="139" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600">CPU autonome · Go pur</text>',
    '<text x="310" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">CLI / TUI · 10B (8,80 s)</text>',

    '<rect x="420" y="124" width="184" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="512" y="139" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600">Calcul massif · ≥ 10⁸</text>',
    '<text x="512" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">AVX2 / CUDA · preuve &lt;2 Ko</text>',

    // ---------------- ROW 2 (y=176..282) ----------------
    // Result 1: FibPolyglotte
    '<rect x="18" y="176" width="172" height="106" rx="10" fill="' + C.polyBg + '" stroke="' + C.poly + '" stroke-width="1.4"/>',
    '<text x="104" y="195" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="700" letter-spacing="0.5">APPROCHE 2</text>',
    '<text x="104" y="214" text-anchor="middle" fill="' + C.text + '" font-size="13.5" font-weight="700">FibPolyglotte/</text>',
    '<text x="104" y="233" text-anchor="middle" fill="' + C.sec + '" font-size="11">549 tests · FIBC v1 + --exp</text>',
    '<text x="104" y="249" text-anchor="middle" fill="' + C.sec + '" font-size="11">NTT 10B · 77 PERF · 6 ADR</text>',
    '<rect x="38" y="257" width="132" height="19" rx="9.5" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="104" y="270" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">npm run check</text>',

    // Result 2: FibCPU
    '<rect x="220" y="176" width="180" height="106" rx="10" fill="' + C.cpuBg + '" stroke="' + C.cpu + '" stroke-width="1.4"/>',
    '<text x="310" y="195" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="700" letter-spacing="0.5">APPROCHE 1</text>',
    '<text x="310" y="214" text-anchor="middle" fill="' + C.text + '" font-size="13.5" font-weight="700">FibCPU/ (FibCalc)</text>',
    '<text x="310" y="233" text-anchor="middle" fill="' + C.sec + '" font-size="11">10B en 8,80 s PGO · gc=0</text>',
    '<text x="310" y="249" text-anchor="middle" fill="' + C.sec + '" font-size="11">TUI · FIBC v1 · sci O(1)</text>',
    '<rect x="228" y="257" width="164" height="19" rx="9.5" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="270" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5" font-family="' + FONT_MONO + '">fibcalc -n 1000000 -format bin</text>',

    // Q2: Hardware / scale gate
    '<rect x="420" y="184" width="184" height="94" rx="14" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '" stroke-width="1.4" stroke-dasharray="5 3"/>',
    '<text x="512" y="204" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" letter-spacing="0.5">ACCÉLÉRATION &amp; ÉCHELLE</text>',
    '<text x="512" y="224" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">GPU CUDA local,</text>',
    '<text x="512" y="241" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">Colab ou n &gt; 10B</text>',
    '<text x="512" y="258" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">requis ?</text>',

    // ---------------- Q2 SPLIT (y=278 -> y=298 -> x=196 & x=476 -> y=346) ----------------
    '<line x1="512" y1="278" x2="512" y2="298" stroke="' + C.gpuLight + '" stroke-width="1.5"/>',
    '<line x1="196" y1="298" x2="512" y2="298" stroke="' + C.sec + '" stroke-width="1.5"/>',
    '<line x1="196" y1="298" x2="196" y2="345" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-cpu)"/>',
    '<line x1="476" y1="298" x2="476" y2="345" stroke="' + C.gpuLight + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-gpu)"/>',

    // Split pills
    '<rect x="112" y="308" width="168" height="24" rx="12" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="196" y="324" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600">Non · CPU pur / ≤ 10B</text>',

    '<rect x="392" y="308" width="168" height="24" rx="12" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="476" y="324" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600">Oui · CUDA / Colab / &gt;10B</text>',

    // ---------------- ROW 3 (y=348..448, h=100) ----------------
    // Result 2B: FibCPU or cpu-flint
    '<rect x="68" y="348" width="256" height="100" rx="10" fill="' + C.panel + '" stroke="' + C.cpuBorder + '" stroke-width="1.4"/>',
    '<text x="196" y="370" text-anchor="middle" fill="' + C.cpu + '" font-size="13" font-weight="700">FibCPU/ (Go) ou cpu-flint</text>',
    '<text x="196" y="390" text-anchor="middle" fill="' + C.text + '" font-size="11">10B vérifié : 8,80 s PGO / 9,38 s FLINT</text>',
    '<text x="196" y="407" text-anchor="middle" fill="' + C.sec + '" font-size="11">Zéro GPU · FIBC v1 · parité SHA-256</text>',
    '<rect x="86" y="418" width="220" height="20" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="196" y="432" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">test-consolidated.ps1 (0 CU)</text>',

    // Result 3: FibGPU
    '<rect x="348" y="348" width="256" height="100" rx="10" fill="' + C.gpuBg + '" stroke="' + C.gpu + '" stroke-width="1.5"/>',
    '<text x="476" y="370" text-anchor="middle" fill="' + C.gpuLight + '" font-size="13.5" font-weight="700">Choisir FibGPU/ (Approche 3)</text>',
    '<text x="476" y="390" text-anchor="middle" fill="' + C.text + '" font-size="11">cuda-ntt live RTX 5080 : 10B en 1,43 s</text>',
    '<text x="476" y="407" text-anchor="middle" fill="' + C.sec + '" font-size="11">Local 0 CU (WSL2) ou Colab GPU opt-in</text>',
    '<rect x="372" y="418" width="208" height="20" rx="10" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="476" y="432" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">n ≤ 2,227×10¹¹ · preuve &lt; 2 Ko</text>',

    // Bottom bar: Web Cockpit & Interactive Atlas
    '<rect x="18" y="458" width="586" height="38" rx="9" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="311" y="475" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">Pilotage visuel unifié : Web Cockpit (scripts/cockpit.{ps1,sh}) &amp; Atlas (atlas/index.html)</text>',
    '<text x="311" y="490" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">127.0.0.1:8765 · 0 CU · 7/12 vues Black Dark Blueprint · 42 REST + 2 SSE · 10 artefacts hors ligne</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 7. WEB COCKPIT & ATLAS ARCHITECTURE (0 0 620 520)
   * ========================================================================= */
  var cockpitArch = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Architecture du Web Cockpit Go 1.26 et SPA React 19 Black Dark Blueprint reliés aux binaires compilés et à l Atlas interactif hors ligne" font-family="' + FONT_SANS + '">',
    "<title>Web Cockpit (cockpit/) &amp; Atlas interactif — Architecture locale 0 CU</title>",
    "<defs>",
    marker("cockpit-arch-arrow-cpu", C.cpu),
    marker("cockpit-arch-arrow-ok", C.ok),
    marker("cockpit-arch-arrow-gpu", C.gpuLight),
    '<linearGradient id="cockpit-arch-grad-ui" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="rgba(56,189,248,0.12)"/><stop offset="100%" stop-color="rgba(16,185,129,0.10)"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="520" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="34" rx="9" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="28" y="32" fill="' + C.ok + '" font-size="13.5" font-weight="700">Web Cockpit (cockpit/) &amp; Atlas interactif</text>',
    '<rect x="410" y="16" width="186" height="22" rx="11" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="503" y="31" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">127.0.0.1 · 0 CU · MWG</text>',

    // ---------------- ZONE 1: FRONTEND SPA (y=52..164, h=112) ----------------
    '<rect x="14" y="52" width="592" height="112" rx="11" fill="url(#cockpit-arch-grad-ui)" stroke="' + C.cpuBorder + '" stroke-width="1.2"/>',
    '<text x="26" y="71" fill="' + C.cpu + '" font-size="11.5" font-weight="700">SPA React 19 + Vite 6 · Black Dark Blueprint (AGENTS.md)</text>',
    '<rect x="438" y="58" width="156" height="20" rx="10" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="516" y="72" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">102 Vitest · 11 E2E</text>',

    '<rect x="26" y="84" width="182" height="70" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="117" y="102" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">7 / 12 vues · 20 fichiers</text>',
    '<text x="117" y="119" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">AppShell · g d/s/e/b/i/h/a</text>',
    '<text x="117" y="136" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">Studio · Experts · Fibc · Atlas</text>',

    '<rect x="219" y="84" width="182" height="70" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="310" y="102" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">7 @layer CSS · WCAG</text>',
    '<text x="310" y="119" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">AA / AAA HC · forced-colors</text>',
    '<text x="310" y="136" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">0 style={{ · 0 lint ignore</text>',

    '<rect x="412" y="84" width="182" height="70" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="503" y="102" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">17 comp. · 8 hooks / 4 prov.</text>',
    '<text x="503" y="119" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">&lt;dialog&gt; · TabList · LogViewer</text>',
    '<text x="503" y="136" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">LogRingBuffer · 4 SVG charts</text>',

    // Connectors Zone 1 <-> Zone 2 (y=164..198)
    '<line x1="150" y1="164" x2="150" y2="195" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-cpu)"/>',
    '<line x1="164" y1="198" x2="164" y2="167" stroke="' + C.ok + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-ok)"/>',
    '<text x="174" y="185" fill="' + C.text + '" font-size="10.5" font-family="' + FONT_MONO + '">REST/SSE · X-Cockpit-Token</text>',
    '<line x1="468" y1="164" x2="468" y2="195" stroke="' + C.ok + '" stroke-width="1.5" stroke-dasharray="4 3" marker-end="url(#cockpit-arch-arrow-ok)"/>',
    '<text x="478" y="185" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">iframe · theme-sync</text>',

    // ---------------- ZONE 2: GO BACKEND (y=198..378, h=180) ----------------
    '<rect x="14" y="198" width="592" height="180" rx="11" fill="' + C.panel + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="26" y="217" fill="' + C.ok + '" font-size="11.5" font-weight="700">Backend Go 1.26 (cockpit/) · 20 paquets · 158 tests</text>',
    '<rect x="418" y="204" width="176" height="20" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="506" y="218" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">5 invariants AST · 0 shell</text>',

    // Row 1 inside Zone 2 (y=230..294)
    '<rect x="26" y="230" width="182" height="64" rx="7" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="117" y="248" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/api</text>',
    '<text x="117" y="265" text-anchor="middle" fill="' + C.text + '" font-size="10.5">42 REST + 2 SSE · 16 SSE</text>',
    '<text x="117" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">22 Err · 16 Action · CSP</text>',

    '<rect x="219" y="230" width="182" height="64" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="310" y="248" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">scheduler + preflight</text>',
    '<text x="310" y="265" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">5 verrous · EventSink</text>',
    '<text x="310" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">discovery · telemetry</text>',

    '<rect x="412" y="230" width="182" height="64" rx="7" fill="' + C.elevated + '" stroke="' + C.okBorder + '"/>',
    '<text x="503" y="248" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">store + docsapi</text>',
    '<text x="503" y="265" text-anchor="middle" fill="' + C.text + '" font-size="10.5">JSONL .bak · SQLite WAL</text>',
    '<text x="503" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">os.Root (hors pres.html)</text>',

    // Row 2 inside Zone 2 (y=304..368)
    '<rect x="26" y="304" width="182" height="64" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="117" y="322" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">adapters/* + proc</text>',
    '<text x="117" y="339" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">fibcpu · poly · gpu · suites</text>',
    '<text x="117" y="356" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">exec direct · redact</text>',

    '<rect x="219" y="304" width="182" height="64" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="310" y="322" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/fibcapi</text>',
    '<text x="310" y="339" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">FIBC v1 multi-trames</text>',
    '<text x="310" y="356" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">sci O(1) · zstd RFC 8878</text>',

    '<rect x="412" y="304" width="182" height="64" rx="7" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="503" y="322" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/colab</text>',
    '<text x="503" y="339" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">0 CU défaut (SEC-CU-01)</text>',
    '<text x="503" y="356" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">double opt-in · budget</text>',

    // Connectors Zone 2 -> Zone 3
    '<line x1="166" y1="378" x2="166" y2="397" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-cpu)"/>',
    '<line x1="468" y1="378" x2="468" y2="397" stroke="' + C.ok + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-ok)"/>',

    // ---------------- ZONE 3: BINARIES & ATLAS (y=400..508, h=108) ----------------
    '<rect x="14" y="400" width="304" height="108" rx="10" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '" stroke-width="1.3"/>',
    '<text x="166" y="421" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700">Binaires compilés (boîte noire)</text>',
    '<text x="166" y="441" text-anchor="middle" fill="' + C.text + '" font-size="11">FibCPU · FibPolyglotte (4) · FibGPU · tests/</text>',
    '<text x="166" y="459" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">NoNeighborInternalImports · 0 import interne</text>',
    '<rect x="28" y="472" width="276" height="24" rx="7" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="166" y="488" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5" font-family="' + FONT_MONO + '">exec.CommandContext · exitnorm · 0 CU</text>',

    '<rect x="330" y="400" width="276" height="108" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="468" y="421" text-anchor="middle" fill="' + C.ok + '" font-size="12" font-weight="700">Atlas interactif (architecture/atlas/)</text>',
    '<text x="468" y="441" text-anchor="middle" fill="' + C.text + '" font-size="11">5 diagrammes Archify + 5 Code Analysis</text>',
    '<text x="468" y="459" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">100 % hors ligne · Black Dark Blueprint AAA</text>',
    '<rect x="344" y="472" width="248" height="24" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="468" y="488" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">manifest.json · verify-atlas-portal</text>',

    "</svg>"
  ].join("");

  window.FIB_DIAGRAMS = {
    "monorepo-map": monorepoMap,
    "fibcpu-arch": fibcpuArch,
    "fibpoly-contract": fibpolyContract,
    "fibgpu-pipeline": fibgpuPipeline,
    "perf-overview": perfOverview,
    "decision-flow": decisionFlow,
    "cockpit-arch": cockpitArch
  };
})();

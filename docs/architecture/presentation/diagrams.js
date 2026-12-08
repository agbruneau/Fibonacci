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
   * 1. MONOREPO MAP (0 0 1000 500)
   * ========================================================================= */
  var monorepoMap = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 500" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Carte globale du monorepo Fibonacci et des liens en lecture seule de FibGPU vers FibCPU" font-family="' + FONT_SANS + '">',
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
    '<rect x="0" y="0" width="1000" height="500" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="16" y="12" width="968" height="44" rx="10" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="32" y="39" fill="' + C.text + '" font-size="14" font-weight="700">Monorepo agbruneau/Fibonacci</text>',
    '<text x="278" y="38" fill="' + C.sec + '" font-size="11.5">docs/architecture/ · 3 laboratoires volontairement séparés</text>',
    '<rect x="752" y="21" width="218" height="26" rx="13" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="861" y="38" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">MonorepoIsolation vérifié</text>',

    // ---------------- COL 1: FibCPU/ ----------------
    '<rect x="16" y="68" width="308" height="328" rx="12" fill="' + C.panel + '" stroke="' + C.cpuBorder + '" stroke-width="1.2"/>',
    '<rect x="16" y="68" width="308" height="4" rx="2" fill="url(#monorepo-map-bar-cpu)"/>',
    '<text x="32" y="95" fill="' + C.cpu + '" font-size="14" font-weight="700">Approche 1 · FibCPU/</text>',
    '<rect x="242" y="79" width="68" height="22" rx="11" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="276" y="94" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">v5.1.0</text>',
    '<text x="32" y="114" fill="' + C.sec + '" font-size="11">Clean Architecture · 22 paquets · 47 arêtes</text>',

    // C1
    '<rect x="30" y="126" width="280" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="170" y="146" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibcalc → app → orchestration</text>',
    '<text x="170" y="164" text-anchor="middle" fill="' + C.sec + '" font-size="11">CLI · TUI Bubble Tea · runtime/metrics</text>',

    '<line x1="170" y1="174" x2="170" y2="190" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-cpu)"/>',

    // C2
    '<rect x="30" y="192" width="280" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="170" y="212" text-anchor="middle" fill="' + C.cpu + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/fibonacci</text>',
    '<text x="170" y="230" text-anchor="middle" fill="' + C.sec + '" font-size="11">Takahashi · Matrix · FFT · GMP · Modulaire</text>',

    '<line x1="170" y1="240" x2="170" y2="256" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-cpu)"/>',

    // C3
    '<rect x="30" y="258" width="280" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="170" y="278" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/bigfft + memory/</text>',
    '<text x="170" y="296" text-anchor="middle" fill="' + C.sec + '" font-size="11">Schönhage-Strassen · arène · GCController</text>',

    '<line x1="170" y1="306" x2="170" y2="322" stroke="' + C.ok + '" stroke-width="1.3" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',

    // C4 Oracle
    '<rect x="30" y="324" width="280" height="60" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="170" y="343" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">fibonacci_golden.json (26 goldens)</text>',
    '<text x="170" y="360" text-anchor="middle" fill="' + C.sec + '" font-size="11">gopter (4 prop.) · 7 fuzzers · 93,3 % couv.</text>',
    '<text x="170" y="376" text-anchor="middle" fill="' + C.muted + '" font-size="11">N mesuré ≤ 10⁸ · 15 ADR · arch_test.go</text>',

    // ---------------- COL 2: FibPolyglotte/ ----------------
    '<rect x="346" y="68" width="308" height="328" rx="12" fill="' + C.panel + '" stroke="' + C.polyBorder + '" stroke-width="1.2"/>',
    '<rect x="346" y="68" width="308" height="4" rx="2" fill="url(#monorepo-map-bar-poly)"/>',
    '<text x="362" y="95" fill="' + C.poly + '" font-size="14" font-weight="700">Approche 2 · FibPolyglotte/</text>',
    '<rect x="594" y="79" width="46" height="22" rx="11" fill="' + C.polyBg + '" stroke="' + C.polyBorder + '"/>',
    '<text x="617" y="94" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Fib</text>',
    '<text x="362" y="114" fill="' + C.sec + '" font-size="11">4 îlots sans code partagé · ADR-0001</text>',

    // P1 Oracle
    '<rect x="360" y="126" width="280" height="48" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="500" y="146" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">contracts/b000045.txt</text>',
    '<text x="500" y="164" text-anchor="middle" fill="' + C.sec + '" font-size="11">Oracle Binet · 2 001 termes · ORA-01..06</text>',

    '<line x1="500" y1="174" x2="500" y2="190" stroke="' + C.poly + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-poly)"/>',

    // P2 Harness
    '<rect x="360" y="192" width="280" height="50" rx="8" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="500" y="212" text-anchor="middle" fill="' + C.poly + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">contracts/ (cli · diff · bench)</text>',
    '<text x="500" y="230" text-anchor="middle" fill="' + C.sec + '" font-size="11">414 tests contrat · 575 diff · banc A/B</text>',

    '<line x1="500" y1="242" x2="500" y2="258" stroke="' + C.poly + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-poly)"/>',

    // P3 4 Islands
    '<rect x="360" y="260" width="280" height="76" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="500" y="280" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">4 implémentations isolées (2 seams)</text>',
    '<rect x="372" y="292" width="59" height="32" rx="6" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="401.5" y="312" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">Go</text>',
    '<rect x="438" y="292" width="59" height="32" rx="6" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="467.5" y="312" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">Rust</text>',
    '<rect x="504" y="292" width="59" height="32" rx="6" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="533.5" y="312" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">TS</text>',
    '<rect x="570" y="292" width="59" height="32" rx="6" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="599.5" y="312" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">Python</text>',

    // P4 Isolation badge
    '<rect x="360" y="348" width="280" height="34" rx="8" fill="' + C.surface + '" stroke="' + C.border + '" stroke-dasharray="4 3"/>',
    '<text x="500" y="369" text-anchor="middle" fill="' + C.sec + '" font-size="11">Isolation totale · N ≤ 10⁶ · 0 lien inter-projets</text>',

    // ---------------- COL 3: FibGPU/ ----------------
    '<rect x="676" y="68" width="308" height="328" rx="12" fill="' + C.panel + '" stroke="' + C.gpuBorder + '" stroke-width="1.2"/>',
    '<rect x="676" y="68" width="308" height="4" rx="2" fill="url(#monorepo-map-bar-gpu)"/>',
    '<text x="692" y="95" fill="' + C.gpuLight + '" font-size="14" font-weight="700">Approche 3 · FibGPU/</text>',
    '<rect x="876" y="79" width="94" height="22" rx="11" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="923" y="94" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">0 CU défaut</text>',
    '<text x="692" y="114" fill="' + C.sec + '" font-size="11">Orchestrateur Go 0 dép. · 9 paquets / 9 arêtes</text>',

    // G1
    '<rect x="690" y="126" width="280" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="830" y="146" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibgpu → cli · bench</text>',
    '<text x="830" y="164" text-anchor="middle" fill="' + C.sec + '" font-size="11">9 invariants · 90,2 % Win / 91,4 % WSL</text>',

    '<line x1="830" y1="174" x2="830" y2="190" stroke="' + C.gpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    // G2
    '<rect x="690" y="192" width="280" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="830" y="212" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/protocol (JSONL &lt; 2 Ko)</text>',
    '<text x="830" y="230" text-anchor="middle" fill="' + C.sec + '" font-size="11">COMMIT → CHALLENGE (8p) → PROOF</text>',

    '<line x1="830" y1="240" x2="830" y2="256" stroke="' + C.gpu + '" stroke-width="1.5" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    // G3
    '<rect x="690" y="258" width="280" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="830" y="278" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">Feuilles : fibc · oracle · colab</text>',
    '<text x="830" y="296" text-anchor="middle" fill="' + C.sec + '" font-size="11">"FIBC" v1 · Binet/mod 64b · WSL SSH</text>',

    '<line x1="830" y1="306" x2="830" y2="322" stroke="' + C.gpu + '" stroke-width="1.3" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    // G4 Workers
    '<rect x="690" y="324" width="280" height="60" rx="8" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="830" y="343" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11.5" font-weight="600">Workers natifs (local ou Colab opt-in)</text>',
    '<text x="830" y="360" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">cpu-flint · cuda-cufft · cuda-ntt</text>',
    '<text x="830" y="376" text-anchor="middle" fill="' + C.muted + '" font-size="11">Capacité cible : 10⁸ → 2,227×10¹¹ (J0–J3)</text>',

    // ---------------- BOTTOM BUS: Read-only links FibGPU -> FibCPU ----------------
    '<rect x="16" y="408" width="968" height="80" rx="10" fill="#0D121C" stroke="rgba(168,85,247,0.22)"/>',

    // Inner rail (Link 1: fibcalc CLI read-only)
    '<path d="M 760 396 L 760 430 L 235 430 L 235 401" fill="none" stroke="' + C.cpu + '" stroke-width="1.8" stroke-dasharray="6 4" marker-end="url(#monorepo-map-arrow-cpu)"/>',
    '<circle cx="760" cy="396" r="3.5" fill="' + C.gpuLight + '"/>',
    '<rect x="260" y="418" width="474" height="24" rx="12" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="497" y="434" text-anchor="middle" fill="' + C.text + '" font-size="11" font-family="' + FONT_MONO + '">Lecture seule → fibcalc : -last-digits 18 · verify --parity ≤ 10⁸</text>',

    // Outer rail (Link 2: fibonacci_golden.json read-only)
    '<path d="M 890 396 L 890 468 L 95 468 L 95 401" fill="none" stroke="' + C.ok + '" stroke-width="1.8" stroke-dasharray="6 4" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<circle cx="890" cy="396" r="3.5" fill="' + C.ok + '"/>',
    '<rect x="292" y="456" width="410" height="24" rx="12" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="497" y="472" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-family="' + FONT_MONO + '">Lecture seule → oracle : fibonacci_golden.json (26 cas)</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 2. FIBCPU ARCHITECTURE (0 0 620 520)
   * ========================================================================= */
  var fibcpuArch = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Architecture Clean Architecture de FibCPU avec 22 paquets et 47 arêtes verrouillées par arch_test.go" font-family="' + FONT_SANS + '">',
    "<title>FibCPU (FibCalc v5.1.0) — Clean Architecture et garde arch_test.go</title>",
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
    '<text x="28" y="35" fill="' + C.cpu + '" font-size="13.5" font-weight="700">FibCPU (v5.1.0) — Clean Architecture</text>',
    '<rect x="454" y="19" width="142" height="22" rx="11" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="525" y="34" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600">15 ADR · 93,3 % couv.</text>',

    // Flank headers
    '<text x="92" y="108" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-weight="700" letter-spacing="0.6">PRÉSENTATION</text>',
    '<text x="528" y="108" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-weight="700" letter-spacing="0.6">CONFIG &amp; MÉMOIRE</text>',

    // ---------------- CENTRAL SPINE (x=194..426, w=232, cx=310) ----------------
    // 1. cmd/fibcalc
    '<rect x="206" y="58" width="208" height="42" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="76" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">cmd/fibcalc</text>',
    '<text x="310" y="92" text-anchor="middle" fill="' + C.sec + '" font-size="11">Entrée CLI / TUI · codes POSIX</text>',

    '<line x1="310" y1="100" x2="310" y2="116" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 2. internal/app
    '<rect x="194" y="118" width="232" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="138" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/app</text>',
    '<text x="310" y="155" text-anchor="middle" fill="' + C.sec + '" font-size="11">Composition root · dispatch modes</text>',

    '<line x1="310" y1="164" x2="310" y2="182" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 3. internal/orchestration
    '<rect x="194" y="184" width="232" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="204" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/orchestration</text>',
    '<text x="310" y="222" text-anchor="middle" fill="' + C.sec + '" font-size="11">errgroup · comparaison · relais</text>',

    '<line x1="310" y1="232" x2="310" y2="252" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 4. internal/fibonacci
    '<rect x="194" y="254" width="232" height="74" rx="10" fill="url(#fibcpu-arch-grad-core)" stroke="' + C.cpu + '" stroke-width="1.5"/>',
    '<text x="310" y="275" text-anchor="middle" fill="' + C.cpu + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">internal/fibonacci</text>',
    '<text x="310" y="295" text-anchor="middle" fill="' + C.text + '" font-size="11">Fast Doubling · Matrix Strassen</text>',
    '<text x="310" y="313" text-anchor="middle" fill="' + C.sec + '" font-size="11">FFT · GMP (-tags) · Modulaire</text>',

    '<line x1="310" y1="328" x2="310" y2="348" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // 5. internal/bigfft
    '<rect x="194" y="350" width="232" height="72" rx="10" fill="' + C.elevated + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="310" y="370" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/bigfft</text>',
    '<text x="310" y="388" text-anchor="middle" fill="' + C.cpu + '" font-size="11">Schönhage-Strassen récursif</text>',
    '<text x="310" y="406" text-anchor="middle" fill="' + C.sec + '" font-size="11">Pools · bump O(1) · 0 import interne</text>',

    // ---------------- LEFT FLANK (x=14..170, w=156) ----------------
    // CLI
    '<rect x="14" y="118" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="92" y="137" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/cli</text>',
    '<text x="92" y="153" text-anchor="middle" fill="' + C.cpu + '" font-size="11">+ completion</text>',
    '<text x="92" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="11">Spinner · export -o</text>',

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
    '<text x="92" y="386" text-anchor="middle" fill="' + C.text + '" font-size="11" font-family="' + FONT_MONO + '">metrics · progress</text>',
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
    '<text x="528" y="300" text-anchor="middle" fill="' + C.text + '" font-size="11">Arène 2× (5 slots)</text>',
    '<text x="528" y="317" text-anchor="middle" fill="' + C.sec + '" font-size="11">GCController · budget</text>',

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
    '<text x="310" y="480" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600">TestArchitectureLayering (go list) : 22 paquets · 47 arêtes exactes · 0 cycle</text>',
    '<text x="310" y="498" text-anchor="middle" fill="' + C.sec + '" font-size="11">cmd/generate-golden (oracle indépendant, 0 import interne) · ADR-0014 D4</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 3. FIBPOLYGLOTTE CONTRACT HUB (0 0 620 520)
   * ========================================================================= */
  var fibpolyContract = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Architecture en étoile de FibPolyglotte reliant le contrat CLI et l oracle b000045.txt aux quatre implémentations isolées Go, Rust, TypeScript et Python" font-family="' + FONT_SANS + '">',
    "<title>FibPolyglotte (Fib) — Contrat CLI à l'octet près et 4 îlots isolés</title>",
    "<defs>",
    marker("fibpoly-contract-arrow-amber", C.poly),
    marker("fibpoly-contract-arrow-sec", C.sec),
    '<linearGradient id="fibpoly-contract-grad-hub" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="rgba(245,158,11,0.16)"/><stop offset="100%" stop-color="rgba(245,158,11,0.04)"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="520" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="34" rx="9" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="28" y="32" fill="' + C.poly + '" font-size="13.5" font-weight="700">FibPolyglotte (Fib) — Hub contrat &amp; 4 îlots isolés</text>',
    '<rect x="444" y="16" width="152" height="22" rx="11" fill="' + C.polyBg + '" stroke="' + C.polyBorder + '"/>',
    '<text x="520" y="31" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600">0 code partagé · ADR-0001</text>',

    // ---------------- TOP 2 ISLANDS (y=54..174, h=120) ----------------
    // Top-Left: Go
    '<rect x="16" y="54" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="28" y="74" fill="' + C.text + '" font-size="12.5" font-weight="700">Go</text>',
    '<text x="52" y="74" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">go/</text>',
    '<text x="278" y="74" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">0 dép. · 13 PERF-GO</text>',
    // Seam 1 Bib (top)
    '<rect x="26" y="83" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="153" y="98" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · fib.go</text>',
    '<text x="153" y="113" text-anchor="middle" fill="' + C.sec + '" font-size="11">math/big · base 10¹⁸ · GMP 2 carrés</text>',
    '<line x1="153" y1="129" x2="153" y2="121" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    // Seam 2 CLI (bottom, faces hub)
    '<rect x="26" y="130" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="153" y="145" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · cmd/fib/main.go</text>',
    '<text x="153" y="160" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · bufio 64 Kio</text>',

    // Isolation barrier top
    '<line x1="310" y1="62" x2="310" y2="168" stroke="' + C.roseBorder + '" stroke-width="1.2" stroke-dasharray="4 3"/>',
    '<circle cx="310" cy="114" r="11" fill="' + C.bg + '" stroke="' + C.roseBorder + '"/>',
    '<text x="310" y="118" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗</text>',

    // Top-Right: Rust
    '<rect x="330" y="54" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="342" y="74" fill="' + C.text + '" font-size="12.5" font-weight="700">Rust</text>',
    '<text x="378" y="74" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">rust/</text>',
    '<text x="592" y="74" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">num-bigint · 14 PERF-RS</text>',
    // Seam 1 Bib (top)
    '<rect x="340" y="83" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="467" y="98" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · src/lib.rs</text>',
    '<text x="467" y="113" text-anchor="middle" fill="' + C.sec + '" font-size="11">BigUint · base 10¹⁸ · GMP 2 carrés</text>',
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
    '<text x="562" y="226" text-anchor="end" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">lancement.ts · ADR-0002</text>',

    // Row 1 inside hub
    '<rect x="54" y="236" width="250" height="38" rx="7" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="179" y="252" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600">Contrat octet-pour-octet (X-1..X-4)</text>',
    '<text x="179" y="267" text-anchor="middle" fill="' + C.sec + '" font-size="11">ASCII LF · N ≤ 10⁶ · codes 0 / 2 / 3</text>',

    '<rect x="316" y="236" width="250" height="38" rx="7" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="441" y="252" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Oracle b000045.txt (2 001 termes)</text>',
    '<text x="441" y="267" text-anchor="middle" fill="' + C.sec + '" font-size="11">Binet 600 chiffres · ORA-01..06</text>',

    // Row 2 inside hub: 3 pillars
    '<rect x="54" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="136" y="296" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="700">414 tests contrat</text>',
    '<text x="136" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">4×99 CLI · 6 ORA · 12 HAR</text>',

    '<rect x="228" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="310" y="296" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">Différentiel · 575</text>',
    '<text x="310" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">4 dim. · isolé HAR-6</text>',

    '<rect x="402" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="484" y="296" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">Banc A/B apparié</text>',
    '<text x="484" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">8 scén. · --contre REF</text>',

    // ---------------- SPOKES BOTTOM (Hub y=324 -> Islands y=354) ----------------
    '<line x1="153" y1="324" x2="153" y2="351" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',
    '<line x1="467" y1="324" x2="467" y2="351" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',

    // ---------------- BOTTOM 2 ISLANDS (y=354..474, h=120) ----------------
    // Bottom-Left: TypeScript
    '<rect x="16" y="354" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="28" y="374" fill="' + C.text + '" font-size="12.5" font-weight="700">TypeScript</text>',
    '<text x="102" y="374" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">ts/</text>',
    '<text x="278" y="374" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">0 dép. · 12 PERF-TS</text>',
    // Seam 2 CLI (top, faces hub)
    '<rect x="26" y="383" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="153" y="398" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · src/cli.ts</text>',
    '<text x="153" y="413" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · run() injectable</text>',
    '<line x1="153" y1="419" x2="153" y2="428" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    // Seam 1 Bib (bottom)
    '<rect x="26" y="430" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="153" y="445" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · src/fib.ts</text>',
    '<text x="153" y="460" text-anchor="middle" fill="' + C.sec + '" font-size="11">bigint Lucas · Int32Array base 10⁴</text>',

    // Isolation barrier bottom
    '<line x1="310" y1="362" x2="310" y2="468" stroke="' + C.roseBorder + '" stroke-width="1.2" stroke-dasharray="4 3"/>',
    '<circle cx="310" cy="414" r="11" fill="' + C.bg + '" stroke="' + C.roseBorder + '"/>',
    '<text x="310" y="418" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗</text>',

    // Bottom-Right: Python
    '<rect x="330" y="354" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="342" y="374" fill="' + C.text + '" font-size="12.5" font-weight="700">Python</text>',
    '<text x="392" y="374" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">python/</text>',
    '<text x="592" y="374" text-anchor="end" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">0 dép. · 31 PERF-PY</text>',
    // Seam 2 CLI (top, faces hub)
    '<rect x="340" y="383" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="467" y="398" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · fib.py (-I -S)</text>',
    '<text x="467" y="413" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · lots de 50 lignes</text>',
    '<line x1="467" y1="419" x2="467" y2="428" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    // Seam 1 Bib (bottom)
    '<rect x="340" y="430" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="467" y="445" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · fib.py</text>',
    '<text x="467" y="460" text-anchor="middle" fill="' + C.sec + '" font-size="11">int + Decimal (libmpdec ≥ 170 000)</text>',

    // Footer
    '<rect x="16" y="484" width="588" height="26" rx="7" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="310" y="501" text-anchor="middle" fill="' + C.sec + '" font-size="11">70 gardes PERF · 1 274 LOC prod · 2 992 LOC tests + 1 700 LOC contrats · 4 ADR</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 4. FIBGPU PIPELINE (0 0 620 520)
   * ========================================================================= */
  var fibgpuPipeline = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Pipeline FibGPU reliant l orchestrateur Go zéro dépendance aux trois moteurs natifs via le protocole JSONL commit-then-challenge produisant FIBC v1" font-family="' + FONT_SANS + '">',
    "<title>FibGPU — Orchestrateur Go, protocole JSONL &lt; 2 Ko et moteurs natifs</title>",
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
    '<text x="28" y="32" fill="' + C.gpuLight + '" font-size="13.5" font-weight="700">FibGPU — Orchestrateur Go &amp; moteurs natifs</text>',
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
    '<text x="226" y="97" text-anchor="middle" fill="' + C.sec + '" font-size="11">4 cmd · exit 0/2/3/4/5</text>',

    '<line x1="298" y1="84" x2="314" y2="84" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    '<rect x="316" y="62" width="128" height="44" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="380" y="81" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/bench</text>',
    '<text x="380" y="97" text-anchor="middle" fill="' + C.sec + '" font-size="11">Stats · cu_delta</text>',

    '<line x1="444" y1="84" x2="460" y2="84" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    '<rect x="462" y="62" width="132" height="44" rx="7" fill="' + C.gpuBg + '" stroke="' + C.gpu + '" stroke-width="1.3"/>',
    '<text x="528" y="81" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/protocol</text>',
    '<text x="528" y="97" text-anchor="middle" fill="' + C.text + '" font-size="11">JSONL &lt; 2 Ko</text>',

    // Leaves label row
    '<text x="28" y="124" fill="' + C.ok + '" font-size="11" font-weight="700" letter-spacing="0.5">3 FEUILLES PURES (0 IMPORT INTERNE)</text>',
    '<text x="594" y="124" text-anchor="end" fill="' + C.sec + '" font-size="11">9 invariants · 90,2 % Win / 91,4 % WSL</text>',

    // 3 Pure Leaves (y=132..188, h=56)
    '<rect x="26" y="132" width="182" height="56" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="117" y="150" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">internal/fibc</text>',
    '<text x="117" y="166" text-anchor="middle" fill="' + C.text + '" font-size="11">"FIBC" v1 · SHA-256</text>',
    '<text x="117" y="181" text-anchor="middle" fill="' + C.sec + '" font-size="11">zstd (RFC 8878)</text>',

    '<rect x="219" y="132" width="182" height="56" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="310" y="150" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">internal/oracle</text>',
    '<text x="310" y="166" text-anchor="middle" fill="' + C.text + '" font-size="11">mod 64b · Binet interv.</text>',
    '<text x="310" y="181" text-anchor="middle" fill="' + C.cpu + '" font-size="11">Pont FibCPU (lecture)</text>',

    '<rect x="412" y="132" width="182" height="56" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="503" y="150" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">internal/colab</text>',
    '<text x="503" y="166" text-anchor="middle" fill="' + C.text + '" font-size="11">WSL CLI · --auth=adc</text>',
    '<text x="503" y="181" text-anchor="middle" fill="' + C.sec + '" font-size="11">SessionGuard · SSH</text>',

    // Connector Zone 1 <-> Zone 2
    '<line x1="296" y1="198" x2="296" y2="213" stroke="' + C.gpuLight + '" stroke-width="1.6" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',
    '<line x1="324" y1="215" x2="324" y2="200" stroke="' + C.ok + '" stroke-width="1.6" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',

    // ---------------- ZONE 2: JSONL PROTOCOL (y=215..301, h=86) ----------------
    '<rect x="14" y="215" width="592" height="86" rx="11" fill="url(#fibgpu-pipeline-grad-proto)" stroke="' + C.gpu + '" stroke-width="1.4" stroke-dasharray="6 3"/>',
    '<text x="28" y="236" fill="' + C.text + '" font-size="11.5" font-weight="700">Protocole JSONL &lt; 2 Ko (≤ 2 048 o/ligne)</text>',
    '<rect x="372" y="222" width="96" height="20" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="420" y="236" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600">Local (0 CU)</text>',
    '<rect x="476" y="222" width="118" height="20" rx="10" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="535" y="236" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600">Colab (opt-in)</text>',

    // 3 protocol steps
    '<rect x="26" y="248" width="174" height="42" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="113" y="265" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">1. COMMIT</text>',
    '<text x="113" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="11">sha256 · top18 · mod10e18</text>',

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
    '<text x="26" y="384" fill="' + C.sec + '" font-size="11">flint_mpn_sqr 64b (T ≤ 8)</text>',
    '<text x="26" y="402" fill="' + C.sec + '" font-size="11">--export-dec · RAM ≤ 90 %</text>',
    '<text x="26" y="422" fill="' + C.ok + '" font-size="11">Local / Colab CPU</text>',

    // Engine 2: cuda-cufft
    '<rect x="216" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '" stroke-width="1.3"/>',
    '<text x="228" y="344" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cuda-cufft</text>',
    '<rect x="348" y="330" width="46" height="19" rx="9.5" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="371" y="343" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">FP64</text>',
    '<text x="228" y="366" fill="' + C.text + '" font-size="11">CUFFT_D2Z / Z2D (CUDA 13)</text>',
    '<text x="228" y="384" fill="' + C.sec + '" font-size="11">SignedCarryOp + CUB</text>',
    '<text x="228" y="402" fill="' + C.sec + '" font-size="11">maxROE &lt; 0,40 · ratio ≤ 8</text>',
    '<text x="228" y="422" fill="' + C.muted + '" font-size="11">GPU FP64 (A100 · H100)</text>',

    // Engine 3: cuda-ntt
    '<rect x="418" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.gpu + '" stroke-width="1.5"/>',
    '<text x="430" y="344" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cuda-ntt</text>',
    '<rect x="546" y="330" width="50" height="19" rx="9.5" fill="' + C.gpuBg + '" stroke="' + C.gpu + '"/>',
    '<text x="571" y="343" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">int64</text>',
    '<text x="430" y="366" fill="' + C.text + '" font-size="11">2×64b (p1, p2) + radix-3</text>',
    '<text x="430" y="384" fill="' + C.sec + '" font-size="11">CRT uint128 + CarryOp CUB</text>',
    '<text x="430" y="402" fill="' + C.sec + '" font-size="11">n ≤ 2,227×10¹¹ (~80,76 Go)</text>',
    '<text x="430" y="422" fill="' + C.gpuLight + '" font-size="11">T4 · L4 · A100 · G4 · H100</text>',

    // Converge arrows -> FIBC v1
    '<line x1="108" y1="433" x2="108" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',
    '<line x1="310" y1="433" x2="310" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',
    '<line x1="512" y1="433" x2="512" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',

    // ---------------- ZONE 4: FIBC v1 OUTPUT (y=453..509, h=56) ----------------
    '<rect x="14" y="453" width="592" height="56" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="28" y="474" fill="' + C.ok + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">Sortie canonique "FIBC" v1 (+ --zstd)</text>',
    '<text x="28" y="495" fill="' + C.sec + '" font-size="11">En-tête 24 o LE + L limbs uint64_le · export post-PROOF · staging 16 MiB</text>',
    '<rect x="448" y="465" width="146" height="30" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="521" y="484" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">P_miss ≤ 1,60×10⁻⁷²</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 5. PERFORMANCE & SCALE OVERVIEW (0 0 1000 440)
   * ========================================================================= */
  var perfOverview = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 440" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Comparatif en deux panneaux : plages d indices couvertes mesurées contre capacité ciblée à gauche, et repères mesurés vérifiés séparés par environnement à droite" font-family="' + FONT_SANS + '">',
    "<title>Plages d'indices couvertes et repères de performance mesurés vérifiés</title>",
    "<defs>",
    '<pattern id="perf-overview-hatch-gpu" width="10" height="10" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">',
    '<rect width="10" height="10" fill="rgba(168,85,247,0.16)"/>',
    '<line x1="0" y1="0" x2="0" y2="10" stroke="rgba(192,132,252,0.58)" stroke-width="3"/>',
    "</pattern>",
    '<linearGradient id="perf-overview-grad-cpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#0284C7"/><stop offset="100%" stop-color="#38BDF8"/></linearGradient>',
    '<linearGradient id="perf-overview-grad-poly" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#D97706"/><stop offset="100%" stop-color="#F59E0B"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="1000" height="440" rx="14" fill="' + C.bg + '"/>',

    // =========================================================================
    // LEFT PANEL: Plages d'indices couvertes (x=16..488, w=472, y=14..426, h=412)
    // =========================================================================
    '<rect x="16" y="14" width="472" height="412" rx="12" fill="' + C.panel + '" stroke="' + C.border + '"/>',
    '<text x="34" y="41" fill="' + C.text + '" font-size="14.5" font-weight="700">Plages d\'indices F(n) couvertes</text>',
    '<text x="34" y="59" fill="' + C.sec + '" font-size="11">Échelle logarithmique (10⁴ → 2,227 × 10¹¹) · mesuré vs capacité</text>',

    // Vertical grid lines (log10 4..12 => x = 42 + (d-4)*52.5, x0=42, x1=462)
    '<line x1="42" y1="78" x2="42" y2="332" stroke="' + C.borderSoft + '"/>',
    '<line x1="94.5" y1="78" x2="94.5" y2="332" stroke="rgba(255,255,255,0.04)"/>',
    '<line x1="147" y1="78" x2="147" y2="332" stroke="' + C.borderSoft + '"/>',
    '<line x1="199.5" y1="78" x2="199.5" y2="332" stroke="rgba(255,255,255,0.04)"/>',
    '<line x1="252" y1="78" x2="252" y2="332" stroke="rgba(56,189,248,0.28)" stroke-dasharray="4 3"/>',
    '<line x1="304.5" y1="78" x2="304.5" y2="332" stroke="rgba(255,255,255,0.04)"/>',
    '<line x1="357" y1="78" x2="357" y2="332" stroke="' + C.borderSoft + '"/>',
    '<line x1="409.5" y1="78" x2="409.5" y2="332" stroke="rgba(255,255,255,0.04)"/>',
    '<line x1="462" y1="78" x2="462" y2="332" stroke="' + C.borderSoft + '"/>',

    // Baseline axis
    '<line x1="42" y1="332" x2="462" y2="332" stroke="' + C.border + '"/>',
    '<text x="42" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10⁴</text>',
    '<text x="147" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10⁶</text>',
    '<text x="252" y="349" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">10⁸</text>',
    '<text x="357" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10¹⁰</text>',
    '<text x="462" y="349" text-anchor="middle" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">10¹²</text>',

    // Track 1: FibPolyglotte (10^4 -> 10^6, x=42..147, w=105)
    '<text x="42" y="96" fill="' + C.poly + '" font-size="12.5" font-weight="700">FibPolyglotte/</text>',
    '<text x="144" y="96" fill="' + C.sec + '" font-size="11">Borné par contrat : N ≤ 10⁶ (mesuré)</text>',
    '<rect x="42" y="106" width="105" height="28" rx="5" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="157" y="124" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">N ≤ 10⁶ (208 988 ch.)</text>',
    '<text x="42" y="148" fill="' + C.muted + '" font-size="11">--list borné à 10⁴ · 4 langages vérifiés</text>',

    // Track 2: FibCPU (10^4 -> 10^8, x=42..252, w=210)
    '<text x="42" y="176" fill="' + C.cpu + '" font-size="12.5" font-weight="700">FibCPU/</text>',
    '<text x="102" y="176" fill="' + C.sec + '" font-size="11">Mesuré jusqu\'à N = 10⁸ (v5.1.0)</text>',
    '<rect x="42" y="186" width="210" height="28" rx="5" fill="url(#perf-overview-grad-cpu)"/>',
    // Ghost RAM estimate extension 10^8 -> 10^9 (x=252..304.5)
    '<rect x="252" y="189" width="52.5" height="22" rx="4" fill="rgba(56,189,248,0.08)" stroke="rgba(56,189,248,0.35)" stroke-dasharray="3 3"/>',
    '<text x="313" y="204" fill="' + C.sec + '" font-size="11">~14,6 Go est. à 10⁹</text>',
    '<text x="42" y="228" fill="' + C.cpu + '" font-size="11" font-family="' + FONT_MONO + '">10⁸ mesuré (20,9 M ch. · 0,88 s binaire nu)</text>',

    // Track 3: FibGPU (10^8 -> 2.227e11, x=252..427.8, w=175.8)
    '<text x="42" y="256" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700">FibGPU/</text>',
    '<text x="104" y="256" fill="' + C.gpuLight + '" font-size="11">Capacité ciblée (audits J0–J3 non mesurés)</text>',
    '<rect x="252" y="266" width="176" height="28" rx="5" fill="url(#perf-overview-hatch-gpu)" stroke="' + C.gpu + '" stroke-width="1.8" stroke-dasharray="6 4"/>',
    '<line x1="428" y1="261" x2="428" y2="299" stroke="' + C.gpuLight + '" stroke-width="1.5"/>',
    '<text x="242" y="284" text-anchor="end" fill="' + C.muted + '" font-size="11">Relais &gt; 10⁸</text>',
    '<text x="462" y="312" text-anchor="end" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">10⁸ → 2,227×10¹¹ (cuda-ntt 3·2³⁰ · ~80,76 Go)</text>',

    // Legend box
    '<rect x="28" y="366" width="448" height="44" rx="8" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<rect x="42" y="381" width="18" height="13" rx="3" fill="' + C.cpu + '"/>',
    '<text x="68" y="392" fill="' + C.text + '" font-size="11">Mesuré et vérifié</text>',
    '<rect x="192" y="381" width="18" height="13" rx="3" fill="url(#perf-overview-hatch-gpu)" stroke="' + C.gpu + '" stroke-width="1.3" stroke-dasharray="4 2"/>',
    '<text x="218" y="392" fill="' + C.gpuLight + '" font-size="11">Capacité ciblée / non mesurée (J0–J3)</text>',

    // =========================================================================
    // RIGHT PANEL: Repères mesurés vérifiés (x=504..984, w=480, y=14..426, h=412)
    // =========================================================================
    '<rect x="504" y="14" width="480" height="412" rx="12" fill="' + C.panel + '" stroke="' + C.border + '"/>',
    '<text x="522" y="41" fill="' + C.text + '" font-size="14.5" font-weight="700">Repères mesurés vérifiés</text>',
    '<rect x="738" y="24" width="230" height="24" rx="12" fill="' + C.polyBg + '" stroke="' + C.polyBorder + '"/>',
    '<text x="853" y="40" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600">⚠ Hôtes &amp; protocoles distincts</text>',

    // --- Sub-block A: FibCPU v5.1.0 (Linux 2 vCPUs, log scale 0.1ms..1000ms) ---
    '<rect x="520" y="60" width="448" height="168" rx="10" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="534" y="81" fill="' + C.cpu + '" font-size="12" font-weight="700">FibCPU v5.1.0 · FastDoubling (micro-bench Go)</text>',
    '<text x="954" y="81" text-anchor="end" fill="' + C.muted + '" font-size="11">échelle log</text>',
    '<text x="534" y="98" fill="' + C.sec + '" font-size="11">Linux 2 vCPUs Xeon 2,30 GHz · go1.26.1 · médianes</text>',

    // 4 bars (x=592, maxW=265)
    // 100K: 0,49 ms (w=46)
    '<text x="582" y="124" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">100K</text>',
    '<rect x="592" y="111" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="111" width="46" height="16" rx="4" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="648" y="124" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">0,49 ms</text>',

    // 1M: 5,89 ms (w=117)
    '<text x="582" y="150" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">1M</text>',
    '<rect x="592" y="137" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="137" width="117" height="16" rx="4" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="719" y="150" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">5,89 ms</text>',

    // 10M: 58,99 ms (w=184)
    '<text x="582" y="176" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">10M</text>',
    '<rect x="592" y="163" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="163" width="184" height="16" rx="4" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="786" y="176" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">58,99 ms</text>',

    // 100M: 881,2 ms (w=261)
    '<text x="582" y="202" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">100M</text>',
    '<rect x="592" y="189" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="189" width="261" height="16" rx="4" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="863" y="202" fill="' + C.cpu + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">881,2 ms</text>',

    '<text x="534" y="220" fill="' + C.muted + '" font-size="11">À 10M : 1,13× de libgmp · à 100M : FFTBased 825,7 ms</text>',

    // --- Sub-block B: FibPolyglotte (Windows 11, F(1M), linear scale 0..65ms) ---
    '<rect x="520" y="242" width="448" height="170" rx="10" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="534" y="263" fill="' + C.poly + '" font-size="12" font-weight="700">FibPolyglotte · F(1M) (processus complet)</text>',
    '<text x="954" y="263" text-anchor="end" fill="' + C.muted + '" font-size="11">échelle linéaire</text>',
    '<text x="534" y="280" fill="' + C.sec + '" font-size="11">Windows 11 · médiane 15 runs · démarrage + calcul + décimal</text>',

    // 4 bars (x=592, maxW=265 for 65ms => 4.077 px/ms)
    // Go: 21,8 ms (w=89)
    '<text x="582" y="306" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">Go</text>',
    '<rect x="592" y="293" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="293" width="89" height="16" rx="4" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="691" y="306" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">21,8 ms</text>',

    // Rust: 29,1 ms (w=119)
    '<text x="582" y="332" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">Rust</text>',
    '<rect x="592" y="319" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="319" width="119" height="16" rx="4" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="721" y="332" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">29,1 ms</text>',

    // Py: 38,1 ms (w=155)
    '<text x="582" y="358" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">Py</text>',
    '<rect x="592" y="345" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="345" width="155" height="16" rx="4" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="757" y="358" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">38,1 ms</text>',
    '<text x="864" y="358" fill="' + C.muted + '" font-size="11">(Decimal)</text>',

    // TS: 59,7 ms (w=243)
    '<text x="582" y="384" text-anchor="end" fill="' + C.text + '" font-size="11.5" font-family="' + FONT_MONO + '">TS</text>',
    '<rect x="592" y="371" width="265" height="16" rx="4" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="592" y="371" width="243" height="16" rx="4" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="845" y="384" fill="' + C.poly + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">59,7 ms</text>',

    '<text x="534" y="403" fill="' + C.muted + '" font-size="11">Démarrage : ~5–7 ms Go/Rust · ~15 ms Py · ~36 ms Node</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 6. DECISION FLOW (0 0 620 460)
   * ========================================================================= */
  var decisionFlow = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 460" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Arbre de décision architectural permettant de choisir entre FibPolyglotte, FibCPU et FibGPU selon l objectif, la plage d indices et la maturité vérifiée" font-family="' + FONT_SANS + '">',
    "<title>Arbre de décision architectural — FibPolyglotte, FibCPU ou FibGPU</title>",
    "<defs>",
    marker("decision-flow-arrow-poly", C.poly),
    marker("decision-flow-arrow-cpu", C.cpu),
    marker("decision-flow-arrow-gpu", C.gpuLight),
    '<linearGradient id="decision-flow-grad-root" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#171E2E"/><stop offset="100%" stop-color="#1E293B"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="460" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="32" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="28" y="31" fill="' + C.text + '" font-size="13.5" font-weight="700">Arbre de décision architectural</text>',
    '<text x="592" y="30" text-anchor="end" fill="' + C.sec + '" font-size="11">Objectif · plage N · maturité vérifiée</text>',

    // ---------------- Q1 ROOT (y=52..98) ----------------
    '<rect x="145" y="52" width="330" height="46" rx="23" fill="url(#decision-flow-grad-root)" stroke="' + C.border + '" stroke-width="1.4"/>',
    '<text x="310" y="73" text-anchor="middle" fill="' + C.text + '" font-size="13" font-weight="700">Quel est l\'objectif principal ?</text>',
    '<text x="310" y="90" text-anchor="middle" fill="' + C.sec + '" font-size="11">Trois profils d\'usage distincts dans le monorepo</text>',

    // Bus from Q1 (y=98 -> y=114 -> 3 vertical drops at x=104, 310, 512)
    '<line x1="310" y1="98" x2="310" y2="114" stroke="' + C.sec + '" stroke-width="1.5"/>',
    '<line x1="104" y1="114" x2="512" y2="114" stroke="' + C.sec + '" stroke-width="1.5"/>',
    '<line x1="104" y1="114" x2="104" y2="173" stroke="' + C.poly + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-poly)"/>',
    '<line x1="310" y1="114" x2="310" y2="173" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-cpu)"/>',
    '<line x1="512" y1="114" x2="512" y2="181" stroke="' + C.gpuLight + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-gpu)"/>',

    // 3 Condition pills (y=124..160, h=36)
    '<rect x="18" y="124" width="172" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="104" y="139" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600">Contrat polyglotte</text>',
    '<text x="104" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">4 langages · N ≤ 10⁶</text>',

    '<rect x="220" y="124" width="180" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="139" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600">CPU autonome · Go pur</text>',
    '<text x="310" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">CLI / TUI · N ≤ 10⁸</text>',

    '<rect x="420" y="124" width="184" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="512" y="139" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600">Calcul massif · N ≥ 10⁸</text>',
    '<text x="512" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">FIBC v1 · preuve &lt; 2 Ko</text>',

    // ---------------- ROW 2 (y=176..282) ----------------
    // Result 1: FibPolyglotte
    '<rect x="18" y="176" width="172" height="106" rx="10" fill="' + C.polyBg + '" stroke="' + C.poly + '" stroke-width="1.4"/>',
    '<text x="104" y="195" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="700" letter-spacing="0.5">APPROCHE 2</text>',
    '<text x="104" y="214" text-anchor="middle" fill="' + C.text + '" font-size="13.5" font-weight="700">FibPolyglotte/</text>',
    '<text x="104" y="233" text-anchor="middle" fill="' + C.sec + '" font-size="11">414 tests · banc A/B</text>',
    '<text x="104" y="249" text-anchor="middle" fill="' + C.sec + '" font-size="11">Différentiel · 4 ADR</text>',
    '<rect x="38" y="257" width="132" height="19" rx="9.5" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="104" y="270" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-family="' + FONT_MONO + '">npm run check</text>',

    // Result 2: FibCPU
    '<rect x="220" y="176" width="180" height="106" rx="10" fill="' + C.cpuBg + '" stroke="' + C.cpu + '" stroke-width="1.4"/>',
    '<text x="310" y="195" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="700" letter-spacing="0.5">APPROCHE 1</text>',
    '<text x="310" y="214" text-anchor="middle" fill="' + C.text + '" font-size="13.5" font-weight="700">FibCPU/ (FibCalc)</text>',
    '<text x="310" y="233" text-anchor="middle" fill="' + C.sec + '" font-size="11">0,88 s nu à 10⁸ (2 vCPU)</text>',
    '<text x="310" y="249" text-anchor="middle" fill="' + C.sec + '" font-size="11">TUI · -last-digits K</text>',
    '<rect x="234" y="257" width="152" height="19" rx="9.5" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="270" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-family="' + FONT_MONO + '">fibcalc -n 1000000</text>',

    // Q2: Native benchmarks maturity gate
    '<rect x="420" y="184" width="184" height="94" rx="14" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '" stroke-width="1.4" stroke-dasharray="5 3"/>',
    '<text x="512" y="204" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" letter-spacing="0.5">MATURITÉ TERRAIN</text>',
    '<text x="512" y="224" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">Benchmarks natifs</text>',
    '<text x="512" y="241" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">déjà validés requis</text>',
    '<text x="512" y="258" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">aujourd\'hui ?</text>',

    // ---------------- Q2 SPLIT (y=278 -> y=298 -> x=196 & x=476 -> y=346) ----------------
    '<line x1="512" y1="278" x2="512" y2="298" stroke="' + C.gpuLight + '" stroke-width="1.5"/>',
    '<line x1="196" y1="298" x2="512" y2="298" stroke="' + C.sec + '" stroke-width="1.5"/>',
    '<line x1="196" y1="298" x2="196" y2="345" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-cpu)"/>',
    '<line x1="476" y1="298" x2="476" y2="345" stroke="' + C.gpuLight + '" stroke-width="1.6" marker-end="url(#decision-flow-arrow-gpu)"/>',

    // Split pills
    '<rect x="112" y="308" width="168" height="24" rx="12" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="196" y="324" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600">Oui · mesuré aujourd\'hui</text>',

    '<rect x="392" y="308" width="168" height="24" rx="12" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="476" y="324" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="600">Non · AVX2 / GPU / Colab</text>',

    // ---------------- ROW 3 (y=348..448, h=100) ----------------
    // Result 2B: FibCPU now
    '<rect x="68" y="348" width="256" height="100" rx="10" fill="' + C.panel + '" stroke="' + C.cpuBorder + '" stroke-width="1.4"/>',
    '<text x="196" y="370" text-anchor="middle" fill="' + C.cpu + '" font-size="13" font-weight="700">Utiliser FibCPU/ maintenant</text>',
    '<text x="196" y="390" text-anchor="middle" fill="' + C.text + '" font-size="11">Mesures v5.1.0 vérifiées jusqu\'à N = 10⁸</text>',
    '<text x="196" y="407" text-anchor="middle" fill="' + C.sec + '" font-size="11">Mode -last-digits K en O(K) au-delà</text>',
    '<rect x="98" y="418" width="196" height="20" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="196" y="432" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-family="' + FONT_MONO + '">Porte verte · 93,3 % couv.</text>',

    // Result 3: FibGPU
    '<rect x="348" y="348" width="256" height="100" rx="10" fill="' + C.gpuBg + '" stroke="' + C.gpu + '" stroke-width="1.5"/>',
    '<text x="476" y="370" text-anchor="middle" fill="' + C.gpuLight + '" font-size="13.5" font-weight="700">Choisir FibGPU/ (Approche 3)</text>',
    '<text x="476" y="390" text-anchor="middle" fill="' + C.text + '" font-size="11">Local 0 CU (AVX2) ou Colab GPU opt-in</text>',
    '<text x="476" y="407" text-anchor="middle" fill="' + C.sec + '" font-size="11">Exécuter check-wsl.sh puis jalons J0–J3</text>',
    '<rect x="372" y="418" width="208" height="20" rx="10" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="476" y="432" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">n ≤ 2,227×10¹¹ · preuve &lt; 2 Ko</text>',

    "</svg>"
  ].join("");

  window.FIB_DIAGRAMS = {
    "monorepo-map": monorepoMap,
    "fibcpu-arch": fibcpuArch,
    "fibpoly-contract": fibpolyContract,
    "fibgpu-pipeline": fibgpuPipeline,
    "perf-overview": perfOverview,
    "decision-flow": decisionFlow
  };
})();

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
    hybrid: "#2DD4BF",
    hybridBg: "rgba(45,212,191,0.10)",
    hybridBorder: "rgba(45,212,191,0.46)",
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
   * 1. MONOREPO MAP (0 0 1000 560)
   * ========================================================================= */
  var monorepoMap = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 560" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Carte globale du monorepo Fibonacci : 4 laboratoires (FibCPU, FibPolyglotte, FibGPU, FibCPUGPU), ponts lecture seule, suite consolidée tests/ 13 cibles ultra 100B, Web Cockpit et Atlas interactif 11 artefacts" font-family="' + FONT_SANS + '">',
    "<title>Carte d'architecture globale du monorepo agbruneau/Fibonacci (4 laboratoires · 100B · 25 ADR)</title>",
    "<defs>",
    marker("monorepo-map-arrow-cpu", C.cpu),
    marker("monorepo-map-arrow-poly", C.poly),
    marker("monorepo-map-arrow-gpu", C.gpuLight),
    marker("monorepo-map-arrow-hybrid", C.hybrid),
    marker("monorepo-map-arrow-ok", C.ok),
    '<linearGradient id="monorepo-map-bar-cpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#38BDF8"/><stop offset="100%" stop-color="#0284C7"/></linearGradient>',
    '<linearGradient id="monorepo-map-bar-poly" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#F59E0B"/><stop offset="100%" stop-color="#D97706"/></linearGradient>',
    '<linearGradient id="monorepo-map-bar-gpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#A855F7"/><stop offset="100%" stop-color="#7E22CE"/></linearGradient>',
    '<linearGradient id="monorepo-map-bar-hybrid" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#2DD4BF"/><stop offset="100%" stop-color="#0D9488"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="1000" height="560" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="16" y="12" width="968" height="42" rx="10" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="30" y="38" fill="' + C.text + '" font-size="14" font-weight="700">Monorepo agbruneau/Fibonacci</text>',
    '<text x="254" y="37" fill="' + C.sec + '" font-size="11">4 laboratoires · tests/ (13 cibles) · cockpit/ · Atlas (11) · FIBC v1 · 25 ADR</text>',
    '<rect x="780" y="20" width="192" height="26" rx="13" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="876" y="37" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">MonorepoIsolation · 0 CU</text>',

    // ---------------- COL 1: FibCPU/ (x=16, w=233, cx=132.5) ----------------
    '<rect x="16" y="64" width="233" height="324" rx="12" fill="' + C.panel + '" stroke="' + C.cpuBorder + '" stroke-width="1.2"/>',
    '<rect x="16" y="64" width="233" height="4" rx="2" fill="url(#monorepo-map-bar-cpu)"/>',
    '<text x="28" y="88" fill="' + C.cpu + '" font-size="13" font-weight="700">1 · FibCPU/</text>',
    '<rect x="148" y="73" width="91" height="21" rx="10.5" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="193.5" y="87" text-anchor="middle" fill="' + C.cpu + '" font-size="9.5" font-weight="600" font-family="' + FONT_MONO + '">100B · 1m59,8s</text>',
    '<text x="28" y="106" fill="' + C.sec + '" font-size="10.5">Clean Arch · 23 paq. / 48 arêtes</text>',

    '<rect x="26" y="116" width="213" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="132.5" y="135" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibcalc → app → orch.</text>',
    '<text x="132.5" y="151" text-anchor="middle" fill="' + C.sec + '" font-size="10">CLI (-format bin|sci) · TUI</text>',

    '<line x1="132.5" y1="162" x2="132.5" y2="174" stroke="' + C.cpu + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-cpu)"/>',

    '<rect x="26" y="176" width="213" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="132.5" y="195" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">fibonacci + internal/fibc</text>',
    '<text x="132.5" y="211" text-anchor="middle" fill="' + C.sec + '" font-size="10">Takahashi · Matrix · FIBC 256K 4×</text>',

    '<line x1="132.5" y1="222" x2="132.5" y2="234" stroke="' + C.cpu + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-cpu)"/>',

    '<rect x="26" y="236" width="213" height="54" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="132.5" y="254" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">bigfft (ADR-17) + memory/</text>',
    '<text x="132.5" y="269" text-anchor="middle" fill="' + C.sec + '" font-size="10">Fermat ≤192M + NTT 3×64b</text>',
    '<text x="132.5" y="283" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">Direct / Compact &lt;48G · gc=0</text>',

    '<line x1="132.5" y1="290" x2="132.5" y2="302" stroke="' + C.ok + '" stroke-width="1.3" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',

    '<rect x="26" y="304" width="213" height="72" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="132.5" y="321" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">960 tests · 7 fuzz · 26 gold.</text>',
    '<text x="132.5" y="337" text-anchor="middle" fill="' + C.text + '" font-size="10">10B 8,13s · 50B 58,4s · 100B 2m</text>',
    '<text x="132.5" y="352" text-anchor="middle" fill="' + C.sec + '" font-size="10">17 ADR · couv. 93,4 % / 93,3 %</text>',
    '<text x="132.5" y="367" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">139 .go · 0 unsafe · 0 base 10</text>',

    // ---------------- COL 2: FibPolyglotte/ (x=261, w=233, cx=377.5) ----------------
    '<rect x="261" y="64" width="233" height="324" rx="12" fill="' + C.panel + '" stroke="' + C.polyBorder + '" stroke-width="1.2"/>',
    '<rect x="261" y="64" width="233" height="4" rx="2" fill="url(#monorepo-map-bar-poly)"/>',
    '<text x="273" y="88" fill="' + C.poly + '" font-size="13" font-weight="700">2 · FibPolyglotte/</text>',
    '<rect x="422" y="73" width="62" height="21" rx="10.5" fill="' + C.polyBg + '" stroke="' + C.polyBorder + '"/>',
    '<text x="453" y="87" text-anchor="middle" fill="' + C.poly + '" font-size="9.5" font-weight="600" font-family="' + FONT_MONO + '">10B · Fib</text>',
    '<text x="273" y="106" fill="' + C.sec + '" font-size="10.5">4 îlots isolés · ADR-0006</text>',

    '<rect x="271" y="116" width="213" height="46" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="377.5" y="135" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">oracle.fibc (2 001 trames)</text>',
    '<text x="377.5" y="151" text-anchor="middle" fill="' + C.sec + '" font-size="10">Binet math.isqrt · ORA-01..06</text>',

    '<line x1="377.5" y1="162" x2="377.5" y2="174" stroke="' + C.poly + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-poly)"/>',

    '<rect x="271" y="176" width="213" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="377.5" y="195" text-anchor="middle" fill="' + C.poly + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">contracts/ (cli·diff·ech·bench)</text>',
    '<text x="377.5" y="211" text-anchor="middle" fill="' + C.sec + '" font-size="10">549 tests contrat · 77 PERF-*</text>',

    '<line x1="377.5" y1="222" x2="377.5" y2="234" stroke="' + C.poly + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-poly)"/>',

    '<rect x="271" y="236" width="213" height="86" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="377.5" y="253" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600">4 langages · NTT 10B (Py ≤10M)</text>',
    '<rect x="279" y="261" width="95" height="24" rx="5" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="326.5" y="276" text-anchor="middle" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">Go · 21,93 s</text>',
    '<rect x="381" y="261" width="95" height="24" rx="5" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="428.5" y="276" text-anchor="middle" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">Rust · 19,23 s</text>',
    '<rect x="279" y="290" width="95" height="24" rx="5" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="326.5" y="305" text-anchor="middle" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">TS · NTT 2²⁶</text>',
    '<rect x="381" y="290" width="95" height="24" rx="5" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="428.5" y="305" text-anchor="middle" fill="' + C.sec + '" font-size="10" font-family="' + FONT_MONO + '">Py · int ≤10M</text>',

    '<rect x="271" y="332" width="213" height="44" rx="8" fill="' + C.surface + '" stroke="' + C.border + '" stroke-dasharray="4 3"/>',
    '<text x="377.5" y="350" text-anchor="middle" fill="' + C.poly + '" font-size="10.5" font-weight="600">FIBC v1 + --exp · 6 ADR</text>',
    '<text x="377.5" y="366" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">0 code partagé · 0 base 10</text>',

    // ---------------- COL 3: FibGPU/ (x=506, w=233, cx=622.5) ----------------
    '<rect x="506" y="64" width="233" height="324" rx="12" fill="' + C.panel + '" stroke="' + C.gpuBorder + '" stroke-width="1.2"/>',
    '<rect x="506" y="64" width="233" height="4" rx="2" fill="url(#monorepo-map-bar-gpu)"/>',
    '<text x="518" y="88" fill="' + C.gpuLight + '" font-size="13" font-weight="700">3 · FibGPU/</text>',
    '<rect x="646" y="73" width="83" height="21" rx="10.5" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="687.5" y="87" text-anchor="middle" fill="' + C.gpuLight + '" font-size="9.5" font-weight="600" font-family="' + FONT_MONO + '">10B · 1,43 s</text>',
    '<text x="518" y="106" fill="' + C.sec + '" font-size="10.5">Go 0 dép. · 9 paq. / 9 arêtes</text>',

    '<rect x="516" y="116" width="213" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="622.5" y="135" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibgpu → cli · bench</text>',
    '<text x="622.5" y="151" text-anchor="middle" fill="' + C.sec + '" font-size="10">5 cmd · 10 inv. · 28/28 FM</text>',

    '<line x1="622.5" y1="162" x2="622.5" y2="174" stroke="' + C.gpuLight + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    '<rect x="516" y="176" width="213" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="622.5" y="195" text-anchor="middle" fill="' + C.gpuLight + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">protocol (JSONL v2 &lt; 2 Ko)</text>',
    '<text x="622.5" y="211" text-anchor="middle" fill="' + C.sec + '" font-size="10">COMMIT → CHALLENGE → PROOF</text>',

    '<line x1="622.5" y1="222" x2="622.5" y2="234" stroke="' + C.gpuLight + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    '<rect x="516" y="236" width="213" height="54" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="622.5" y="254" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">3 feuilles : fibc·oracle·colab</text>',
    '<text x="622.5" y="269" text-anchor="middle" fill="' + C.sec + '" font-size="10">FIBC v1 (+zstd) · 36 primes</text>',
    '<text x="622.5" y="283" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">Colab durci (3941b4e) · SSH</text>',

    '<line x1="622.5" y1="290" x2="622.5" y2="302" stroke="' + C.gpuLight + '" stroke-width="1.3" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-gpu)"/>',

    '<rect x="516" y="304" width="213" height="72" rx="8" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="622.5" y="321" text-anchor="middle" fill="' + C.gpuLight + '" font-size="10.5" font-weight="600">Workers RTX 5080 / WSL2</text>',
    '<text x="622.5" y="337" text-anchor="middle" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">ntt 1,43 s · flint 9,38 s</text>',
    '<text x="622.5" y="352" text-anchor="middle" fill="' + C.sec + '" font-size="10">cufft 0,63s (1B) · 118 tests</text>',
    '<text x="622.5" y="367" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">1 ADR · 90,4 % / 90,9 %</text>',

    // ---------------- COL 4: FibCPUGPU/ (x=751, w=233, cx=867.5) ----------------
    '<rect x="751" y="64" width="233" height="324" rx="12" fill="' + C.panel + '" stroke="' + C.hybridBorder + '" stroke-width="1.3"/>',
    '<rect x="751" y="64" width="233" height="4" rx="2" fill="url(#monorepo-map-bar-hybrid)"/>',
    '<text x="763" y="88" fill="' + C.hybrid + '" font-size="13" font-weight="700">4 · FibCPUGPU/</text>',
    '<rect x="886" y="73" width="88" height="21" rx="10.5" fill="' + C.hybridBg + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="930" y="87" text-anchor="middle" fill="' + C.hybrid + '" font-size="9.5" font-weight="600" font-family="' + FONT_MONO + '">100B · 18,55 s</text>',
    '<text x="763" y="106" fill="' + C.sec + '" font-size="10.5">Go 0 dép. · 11 paq. / 12 arêtes</text>',

    '<rect x="761" y="116" width="213" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="867.5" y="135" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibcpugpu → cli · bench</text>',
    '<text x="867.5" y="151" text-anchor="middle" fill="' + C.sec + '" font-size="10">9 cmd · 12 inv. · 32/32 FM</text>',

    '<line x1="867.5" y1="162" x2="867.5" y2="174" stroke="' + C.hybrid + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-hybrid)"/>',

    '<rect x="761" y="176" width="213" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="867.5" y="195" text-anchor="middle" fill="' + C.hybrid + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">protocol (IPC JSONL v3 &lt; 2 Ko)</text>',
    '<text x="867.5" y="211" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">INIT → COMMIT → CHAL → PROOF → DONE</text>',

    '<line x1="867.5" y1="222" x2="867.5" y2="234" stroke="' + C.hybrid + '" stroke-width="1.4" marker-end="url(#monorepo-map-arrow-hybrid)"/>',

    '<rect x="761" y="236" width="213" height="54" rx="8" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="867.5" y="254" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">5 feuilles : fibc·dag·ora·sys·col</text>',
    '<text x="867.5" y="269" text-anchor="middle" fill="' + C.sec + '" font-size="10">FIBC/FIBS/FIBM v1 · sci O(1)</text>',
    '<text x="867.5" y="283" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">39 primes · zstd sans shell</text>',

    '<line x1="867.5" y1="290" x2="867.5" y2="302" stroke="' + C.hybrid + '" stroke-width="1.3" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-hybrid)"/>',

    '<rect x="761" y="304" width="213" height="72" rx="8" fill="' + C.hybridBg + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="867.5" y="321" text-anchor="middle" fill="' + C.hybrid + '" font-size="10.5" font-weight="600">C2–C5 + Piste 2 + J5 (0 CU)</text>',
    '<text x="867.5" y="337" text-anchor="middle" fill="' + C.text + '" font-size="9.5" font-family="' + FONT_MONO + '">10B 1,09s · 50B 8,24s · 100B 18,55s</text>',
    '<text x="867.5" y="352" text-anchor="middle" fill="' + C.sec + '" font-size="10">DAG 19,89s · stream 0..100B</text>',
    '<text x="867.5" y="367" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">1 ADR · 0 spill PTX · J5 0,19 CU</text>',

    // ---------------- BOTTOM BUS: Read-only links + tests/ + Cockpit & Atlas ----------------
    '<rect x="16" y="398" width="968" height="150" rx="10" fill="#0D121C" stroke="rgba(16,185,129,0.28)"/>',

    // Top rail: Read-only FibGPU & FibCPUGPU -> FibCPU bridge
    '<path d="M 832 388 L 832 418 L 190 418 L 190 393" fill="none" stroke="' + C.cpu + '" stroke-width="1.6" stroke-dasharray="6 4" marker-end="url(#monorepo-map-arrow-cpu)"/>',
    '<line x1="590" y1="388" x2="590" y2="418" stroke="' + C.cpu + '" stroke-width="1.6" stroke-dasharray="6 4"/>',
    '<circle cx="590" cy="388" r="3.2" fill="' + C.gpuLight + '"/>',
    '<circle cx="832" cy="388" r="3.2" fill="' + C.hybrid + '"/>',
    '<rect x="242" y="406" width="526" height="23" rx="11.5" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="505" y="421" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-family="' + FONT_MONO + '">Lecture seule → FibCPU : -format bin -q (SHA-256 ≤ 10⁸) + 26 goldens</text>',

    // Middle rail: Consolidated cross-approach test suite tests/
    '<line x1="132.5" y1="388" x2="132.5" y2="441" stroke="' + C.ok + '" stroke-width="1.4" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<line x1="377.5" y1="388" x2="377.5" y2="441" stroke="' + C.ok + '" stroke-width="1.4" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<line x1="622.5" y1="388" x2="622.5" y2="441" stroke="' + C.ok + '" stroke-width="1.4" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<line x1="867.5" y1="388" x2="867.5" y2="441" stroke="' + C.ok + '" stroke-width="1.4" stroke-dasharray="4 3" marker-end="url(#monorepo-map-arrow-ok)"/>',
    '<rect x="28" y="444" width="944" height="34" rx="8" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="500" y="465" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">tests/ + scripts/test-consolidated.{ps1,sh} · 13 cibles + verify · 30 tests · ultra 100B · 0 CU</text>',

    // Bottom rail: Web Cockpit + Interactive Atlas
    '<rect x="28" y="488" width="588" height="48" rx="8" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '" stroke-width="1.2"/>',
    '<text x="322" y="507" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">Web Cockpit (cockpit/) · 127.0.0.1:8765 · 21 paq. Go · 47 REST + 2 SSE</text>',
    '<text x="322" y="525" text-anchor="middle" fill="' + C.sec + '" font-size="10">React 19 Black Dark Blueprint · 7/13 vues (5 Experts) · 6 inv. AST · 183 Go · 125 Vitest · 11 E2E</text>',

    '<rect x="628" y="488" width="344" height="48" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="800" y="507" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">Atlas interactif (architecture/atlas/)</text>',
    '<text x="800" y="525" text-anchor="middle" fill="' + C.sec + '" font-size="10">5 Archify + 6 Code Analysis = 11 artefacts · 0 erreur · os.Root</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 2. FIBCPU ARCHITECTURE (0 0 620 520)
   * ========================================================================= */
  var fibcpuArch = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Architecture Clean Architecture de FibCPU post-ADR-0017 avec 23 paquets et 48 arêtes verrouillées, hybride Fermat et NTT 3x64b 5-smooth jusqu à 100B, FIBC v1 256 KiB et 7 fuzzers" font-family="' + FONT_SANS + '">',
    "<title>FibCPU (FibCalc) — Clean Architecture post-ADR-0017, hybride 100B et garde arch_test.go</title>",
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
    '<text x="28" y="35" fill="' + C.cpu + '" font-size="13.5" font-weight="700">FibCPU — Clean Architecture (post-ADR-0017)</text>',
    '<rect x="418" y="19" width="178" height="22" rx="11" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="507" y="34" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">17 ADR · 100B (1m 59,8 s)</text>',

    // Flank headers
    '<text x="92" y="108" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-weight="700" letter-spacing="0.6">PRÉSENTATION</text>',
    '<text x="528" y="108" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-weight="700" letter-spacing="0.6">CONFIG &amp; MÉMOIRE</text>',

    // ---------------- CENTRAL SPINE (x=194..426, w=232, cx=310) ----------------
    '<rect x="206" y="58" width="208" height="42" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="76" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">cmd/fibcalc</text>',
    '<text x="310" y="92" text-anchor="middle" fill="' + C.sec + '" font-size="11">CLI (-format bin|sci) · TUI</text>',

    '<line x1="310" y1="100" x2="310" y2="116" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    '<rect x="194" y="118" width="232" height="46" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="138" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/app</text>',
    '<text x="310" y="155" text-anchor="middle" fill="' + C.sec + '" font-size="11">Composition root · -list/-range</text>',

    '<line x1="310" y1="164" x2="310" y2="182" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    '<rect x="194" y="184" width="232" height="48" rx="8" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="310" y="204" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/orchestration</text>',
    '<text x="310" y="222" text-anchor="middle" fill="' + C.sec + '" font-size="11">errgroup · comparaison · relais</text>',

    '<line x1="310" y1="232" x2="310" y2="252" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    '<rect x="194" y="254" width="232" height="74" rx="10" fill="url(#fibcpu-arch-grad-core)" stroke="' + C.cpu + '" stroke-width="1.5"/>',
    '<text x="310" y="275" text-anchor="middle" fill="' + C.cpu + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">internal/fibonacci</text>',
    '<text x="310" y="295" text-anchor="middle" fill="' + C.text + '" font-size="11">Takahashi 2c · Matrix 2c/3p</text>',
    '<text x="310" y="313" text-anchor="middle" fill="' + C.sec + '" font-size="11">FFT · GMP (-tags) · 0 unsafe</text>',

    '<line x1="310" y1="328" x2="310" y2="348" stroke="' + C.cpu + '" stroke-width="1.7" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    '<rect x="194" y="350" width="232" height="72" rx="10" fill="' + C.elevated + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="310" y="369" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">internal/bigfft (23 src)</text>',
    '<text x="310" y="387" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5">Fermat ≤192M + NTT 3×64b &gt;192M</text>',
    '<text x="310" y="405" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">Direct/Compact &lt;48G · sci O(1)</text>',

    // ---------------- LEFT FLANK (x=14..170, w=156) ----------------
    '<rect x="14" y="118" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="92" y="137" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/cli</text>',
    '<text x="92" y="153" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5">→ internal/fibc</text>',
    '<text x="92" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">256 KiB 4× · sci · -o</text>',

    '<rect x="14" y="192" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="92" y="211" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/tui</text>',
    '<text x="92" y="227" text-anchor="middle" fill="' + C.cpu + '" font-size="11">Bubble Tea (Elm)</text>',
    '<text x="92" y="242" text-anchor="middle" fill="' + C.sec + '" font-size="11">runtime/metrics</text>',

    '<rect x="14" y="266" width="156" height="62" rx="8" fill="' + C.roseBg + '" stroke="' + C.roseBorder + '" stroke-dasharray="4 3"/>',
    '<text x="92" y="286" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗ Jamais fibonacci</text>',
    '<text x="92" y="303" text-anchor="middle" fill="' + C.sec + '" font-size="11">Relais orchestration</text>',
    '<text x="92" y="319" text-anchor="middle" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">ADR-0015 D3</text>',

    '<rect x="14" y="350" width="156" height="72" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '" stroke-dasharray="4 3"/>',
    '<text x="92" y="369" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700">Feuilles transverses</text>',
    '<text x="92" y="386" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-family="' + FONT_MONO + '">fibc · metrics · prog</text>',
    '<text x="92" y="402" text-anchor="middle" fill="' + C.sec + '" font-size="10.5" font-family="' + FONT_MONO + '">apperrors · clock</text>',
    '<text x="92" y="416" text-anchor="middle" fill="' + C.muted + '" font-size="10.5" font-family="' + FONT_MONO + '">format · ui</text>',

    // Left gutter arrows
    '<line x1="194" y1="136" x2="173" y2="136" stroke="' + C.sec + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sec)"/>',
    '<path d="M 170 162 L 182 162 L 182 198 L 191 198" fill="none" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',
    '<line x1="170" y1="216" x2="191" y2="216" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',

    // ---------------- RIGHT FLANK (x=450..606, w=156) ----------------
    '<rect x="450" y="118" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="528" y="137" text-anchor="middle" fill="' + C.text + '" font-size="11.5" font-weight="600" font-family="' + FONT_MONO + '">internal/config</text>',
    '<text x="528" y="153" text-anchor="middle" fill="' + C.sec + '" font-size="11">Flags · FIBCALC_*</text>',
    '<text x="528" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="11">--memory-limit</text>',

    '<rect x="450" y="192" width="156" height="58" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="528" y="211" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">internal/calibration</text>',
    '<text x="528" y="227" text-anchor="middle" fill="' + C.sec + '" font-size="11">Profils JSON v5</text>',
    '<text x="528" y="242" text-anchor="middle" fill="' + C.sec + '" font-size="11">PGO · balayages</text>',

    '<rect x="450" y="264" width="156" height="64" rx="8" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="528" y="283" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">fibonacci/memory</text>',
    '<text x="528" y="300" text-anchor="middle" fill="' + C.text + '" font-size="10.5">Arène ~2,66× · gc=0</text>',
    '<text x="528" y="317" text-anchor="middle" fill="' + C.sec + '" font-size="10">Budget 38,22 GiB</text>',

    '<rect x="450" y="350" width="156" height="72" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="528" y="369" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">fibonacci/fibmath</text>',
    '<text x="528" y="386" text-anchor="middle" fill="' + C.ok + '" font-size="11">0 import interne</text>',
    '<text x="528" y="402" text-anchor="middle" fill="' + C.sec + '" font-size="11">BitsFor · n ≤ 93</text>',
    '<text x="528" y="416" text-anchor="middle" fill="' + C.muted + '" font-size="11">GrowthFactor</text>',

    // Right gutter arrows
    '<line x1="426" y1="136" x2="447" y2="136" stroke="' + C.sec + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sec)"/>',
    '<path d="M 426 152 L 438 152 L 438 212 L 447 212" fill="none" stroke="' + C.sec + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sec)"/>',
    '<path d="M 450 238 L 438 238 L 438 268 L 429 268" fill="none" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',
    '<line x1="426" y1="296" x2="447" y2="296" stroke="' + C.cpu + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-sky)"/>',
    '<path d="M 426 318 L 438 318 L 438 380 L 447 380" fill="none" stroke="' + C.ok + '" stroke-width="1.3" marker-end="url(#fibcpu-arch-arrow-ok)"/>',

    // ---------------- BOTTOM GUARD BAR ----------------
    '<rect x="14" y="440" width="592" height="68" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="310" y="460" text-anchor="middle" fill="' + C.ok + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">Garde mécanique : internal/arch_test.go</text>',
    '<text x="310" y="479" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600">TestArchitectureLayering : 23 paquets · 48 arêtes · 960 tests · 7 fuzzers</text>',
    '<text x="310" y="497" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">Couv. 93,4 % Win / 93,3 % WSL2 · parité 64/64 100B · 17 ADR (0001–0017)</text>',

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
    '<rect x="16" y="54" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="28" y="74" fill="' + C.text + '" font-size="12.5" font-weight="700">Go</text>',
    '<text x="52" y="74" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">go/</text>',
    '<text x="278" y="74" text-anchor="end" fill="' + C.poly + '" font-size="10.5" font-family="' + FONT_MONO + '">3 181 LOC · 10B 21,93 s</text>',
    '<rect x="26" y="83" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="153" y="98" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · fib.go + ntt.go</text>',
    '<text x="153" y="113" text-anchor="middle" fill="' + C.sec + '" font-size="11">math/big · NTT 2p 64b CRT · FIBC v1</text>',
    '<line x1="153" y1="129" x2="153" y2="121" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    '<rect x="26" y="130" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="153" y="145" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · cmd/fib/main.go</text>',
    '<text x="153" y="160" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · streaming 64 Kio</text>',

    '<line x1="310" y1="62" x2="310" y2="168" stroke="' + C.roseBorder + '" stroke-width="1.2" stroke-dasharray="4 3"/>',
    '<circle cx="310" cy="114" r="11" fill="' + C.bg + '" stroke="' + C.roseBorder + '"/>',
    '<text x="310" y="118" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗</text>',

    '<rect x="330" y="54" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="342" y="74" fill="' + C.text + '" font-size="12.5" font-weight="700">Rust</text>',
    '<text x="378" y="74" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">rust/</text>',
    '<text x="592" y="74" text-anchor="end" fill="' + C.poly + '" font-size="10.5" font-family="' + FONT_MONO + '">3 455 LOC · 10B 19,23 s</text>',
    '<rect x="340" y="83" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="467" y="98" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · src/lib.rs + ntt.rs</text>',
    '<text x="467" y="113" text-anchor="middle" fill="' + C.sec + '" font-size="11">BinaryTerm · NTT 2p 64b · FIBC v1</text>',
    '<line x1="467" y1="129" x2="467" y2="121" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    '<rect x="340" y="130" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="467" y="145" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · src/main.rs</text>',
    '<text x="467" y="160" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · BufWriter 64 Kio</text>',

    '<line x1="153" y1="204" x2="153" y2="177" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',
    '<line x1="467" y1="204" x2="467" y2="177" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',

    // ---------------- CENTRAL HUB ----------------
    '<rect x="40" y="204" width="540" height="120" rx="12" fill="url(#fibpoly-contract-grad-hub)" stroke="' + C.poly + '" stroke-width="1.6"/>',
    '<text x="58" y="226" fill="' + C.poly + '" font-size="12.5" font-weight="700">HUB CONTRAT CLI &amp; HARNAIS (contracts/)</text>',
    '<text x="562" y="226" text-anchor="end" fill="' + C.sec + '" font-size="11" font-family="' + FONT_MONO + '">lancement.ts · ADR-0005/06</text>',

    '<rect x="54" y="236" width="250" height="38" rx="7" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="179" y="252" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600">Contrat FIBC v1 + --exp O(1)</text>',
    '<text x="179" y="267" text-anchor="middle" fill="' + C.sec + '" font-size="11">N ≤ 10B · --list ≤ 100k · codes 0/2/3</text>',

    '<rect x="316" y="236" width="250" height="38" rx="7" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="441" y="252" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Oracle oracle.fibc (2 001 trames)</text>',
    '<text x="441" y="267" text-anchor="middle" fill="' + C.sec + '" font-size="11">Binet binaire math.isqrt · ORA-01..06</text>',

    '<rect x="54" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="136" y="296" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="700">549 tests contrat</text>',
    '<text x="136" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">4×132 CLI · 6 ORA · 15 HAR</text>',

    '<rect x="228" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="310" y="296" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">Différentiel &amp; Échelle</text>',
    '<text x="310" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">1M..10B · streaming O(1)</text>',

    '<rect x="402" y="281" width="164" height="35" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="484" y="296" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">Banc A/B apparié</text>',
    '<text x="484" y="311" text-anchor="middle" fill="' + C.sec + '" font-size="11">10 scén. · --contre REF</text>',

    '<line x1="153" y1="324" x2="153" y2="351" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',
    '<line x1="467" y1="324" x2="467" y2="351" stroke="' + C.poly + '" stroke-width="1.8" marker-end="url(#fibpoly-contract-arrow-amber)"/>',

    // ---------------- BOTTOM 2 ISLANDS ----------------
    '<rect x="16" y="354" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="28" y="374" fill="' + C.text + '" font-size="12.5" font-weight="700">TypeScript</text>',
    '<text x="102" y="374" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">ts/</text>',
    '<text x="278" y="374" text-anchor="end" fill="' + C.poly + '" font-size="10.5" font-family="' + FONT_MONO + '">2 973 LOC · NTT 2²⁶</text>',
    '<rect x="26" y="383" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="153" y="398" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · src/cli.ts</text>',
    '<text x="153" y="413" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · worker_threads SAB</text>',
    '<line x1="153" y1="419" x2="153" y2="428" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    '<rect x="26" y="430" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="153" y="445" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · src/fib.ts + ntt.ts</text>',
    '<text x="153" y="460" text-anchor="middle" fill="' + C.sec + '" font-size="11">BigInt · NTT 3p 32b · FIBC v1</text>',

    '<line x1="310" y1="362" x2="310" y2="468" stroke="' + C.roseBorder + '" stroke-width="1.2" stroke-dasharray="4 3"/>',
    '<circle cx="310" cy="414" r="11" fill="' + C.bg + '" stroke="' + C.roseBorder + '"/>',
    '<text x="310" y="418" text-anchor="middle" fill="' + C.rose + '" font-size="11" font-weight="700">✗</text>',

    '<rect x="330" y="354" width="274" height="120" rx="10" fill="' + C.panel + '" stroke="' + C.border + '" stroke-width="1.2"/>',
    '<text x="342" y="374" fill="' + C.text + '" font-size="12.5" font-weight="700">Python</text>',
    '<text x="392" y="374" fill="' + C.muted + '" font-size="11" font-family="' + FONT_MONO + '">python/</text>',
    '<text x="592" y="374" text-anchor="end" fill="' + C.sec + '" font-size="10.5" font-family="' + FONT_MONO + '">671 LOC · int ≤ 10M</text>',
    '<rect x="340" y="383" width="254" height="36" rx="6" fill="' + C.elevated + '" stroke="' + C.polyBorder + '"/>',
    '<text x="467" y="398" text-anchor="middle" fill="' + C.poly + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 2 CLI · fib.py (-I -S)</text>',
    '<text x="467" y="413" text-anchor="middle" fill="' + C.sec + '" font-size="11">argv manuel · streaming O(N) RAM</text>',
    '<line x1="467" y1="419" x2="467" y2="428" stroke="' + C.sec + '" stroke-width="1.2" marker-end="url(#fibpoly-contract-arrow-sec)"/>',
    '<rect x="340" y="430" width="254" height="36" rx="6" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="467" y="445" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">Seam 1 Bib · fib.py (ADR-0006)</text>',
    '<text x="467" y="460" text-anchor="middle" fill="' + C.sec + '" font-size="11">100 % int Karatsuba (0 Decimal)</text>',

    // Footer
    '<rect x="16" y="484" width="588" height="26" rx="7" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<text x="310" y="501" text-anchor="middle" fill="' + C.sec + '" font-size="11">77 gardes PERF-* · 549 tests contrat · 6 ADR (0001–0006) · 0 base 10</text>',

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

    '<text x="28" y="124" fill="' + C.ok + '" font-size="11" font-weight="700" letter-spacing="0.5">3 FEUILLES PURES (0 IMPORT INTERNE)</text>',
    '<text x="594" y="124" text-anchor="end" fill="' + C.sec + '" font-size="10.5">10 inv. · 118 tests · 28/28 FM</text>',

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
    '<text x="503" y="166" text-anchor="middle" fill="' + C.text + '" font-size="11">WSL CLI · durci 3941b4e</text>',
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

    '<line x1="108" y1="301" x2="108" y2="320" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-cpu)"/>',
    '<line x1="310" y1="301" x2="310" y2="320" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',
    '<line x1="512" y1="301" x2="512" y2="320" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-gpu)"/>',

    // ---------------- ZONE 3: 3 NATIVE ENGINES (y=323..433, h=110) ----------------
    '<rect x="14" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '" stroke-width="1.3"/>',
    '<text x="26" y="344" fill="' + C.cpu + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cpu-flint</text>',
    '<rect x="148" y="330" width="44" height="19" rx="9.5" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="170" y="343" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-family="' + FONT_MONO + '">AVX2</text>',
    '<text x="26" y="366" fill="' + C.text + '" font-size="11">FLINT 3.6.0 statique (C17)</text>',
    '<text x="26" y="384" fill="' + C.sec + '" font-size="11">flint_mpn_* 64b · RAM ≤ 90 %</text>',
    '<text x="26" y="402" fill="' + C.ok + '" font-size="11" font-weight="600">10B live : 9,38 s (6,7 s calc)</text>',
    '<text x="26" y="422" fill="' + C.muted + '" font-size="11">WSL2 local / Colab CPU</text>',

    '<rect x="216" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '" stroke-width="1.3"/>',
    '<text x="228" y="344" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cuda-cufft</text>',
    '<rect x="348" y="330" width="46" height="19" rx="9.5" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="371" y="343" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">FP64</text>',
    '<text x="228" y="366" fill="' + C.text + '" font-size="11">CUFFT_D2Z / Z2D (CUDA 13)</text>',
    '<text x="228" y="384" fill="' + C.sec + '" font-size="11">SignedCarryOp · roe &lt; 0,40</text>',
    '<text x="228" y="402" fill="' + C.ok + '" font-size="11" font-weight="600">1B : 0,63 s · A100 10B 781 ms</text>',
    '<text x="228" y="422" fill="' + C.muted + '" font-size="11">Garde VRAM exit 4 (16 Go)</text>',

    '<rect x="418" y="323" width="188" height="110" rx="10" fill="' + C.elevated + '" stroke="' + C.gpu + '" stroke-width="1.5"/>',
    '<text x="430" y="344" fill="' + C.gpuLight + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">cuda-ntt</text>',
    '<rect x="546" y="330" width="50" height="19" rx="9.5" fill="' + C.gpuBg + '" stroke="' + C.gpu + '"/>',
    '<text x="571" y="343" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-family="' + FONT_MONO + '">int64</text>',
    '<text x="430" y="366" fill="' + C.text + '" font-size="11">2×64b (p1, p2) + radix-3</text>',
    '<text x="430" y="384" fill="' + C.sec + '" font-size="11">CRT uint128 + CUB · 0 ROE</text>',
    '<text x="430" y="402" fill="' + C.ok + '" font-size="11" font-weight="600">10B RTX 5080 : 1,43 s (wall)</text>',
    '<text x="430" y="422" fill="' + C.gpuLight + '" font-size="11">Cible ≤ 2,227×10¹¹ (~80,8 Go)</text>',

    '<line x1="108" y1="433" x2="108" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',
    '<line x1="310" y1="433" x2="310" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',
    '<line x1="512" y1="433" x2="512" y2="450" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibgpu-pipeline-arrow-ok)"/>',

    // ---------------- ZONE 4: FIBC v1 OUTPUT ----------------
    '<rect x="14" y="453" width="592" height="56" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="28" y="474" fill="' + C.ok + '" font-size="12.5" font-weight="700" font-family="' + FONT_MONO + '">Sortie canonique "FIBC" v1 (+ --zstd) &amp; sci O(1)</text>',
    '<text x="28" y="495" fill="' + C.sec + '" font-size="11">En-tête 24 o LE + L limbs uint64_le · list streaming · export post-PROOF</text>',
    '<rect x="448" y="465" width="146" height="30" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="521" y="484" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">P_miss ≤ 1,60×10⁻⁷²</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 5. FIBCPUGPU PIPELINE (0 0 620 520) — Approche 4 (Piste 2 + J5)
   * ========================================================================= */
  var fibcpugpuPipeline = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Pipeline FibCPUGPU reliant l orchestrateur Go zéro dépendance (11 paquets, 12 arêtes, 5 feuilles pures dont internal/fibc) aux workers C++20/CUDA C2 à C5 et Piste 2 via IPC JSONL v3 jusqu à 100B et J5 Colab 4 piliers" font-family="' + FONT_SANS + '">',
    "<title>FibCPUGPU — Orchestrateur Go 0-dep, IPC JSONL v3 &lt; 2 Ko et moteurs C2–C5 + Piste 2 (100B)</title>",
    "<defs>",
    marker("fibcpugpu-pipeline-arrow-hybrid", C.hybrid),
    marker("fibcpugpu-pipeline-arrow-cpu", C.cpu),
    marker("fibcpugpu-pipeline-arrow-gpu", C.gpuLight),
    marker("fibcpugpu-pipeline-arrow-ok", C.ok),
    '<linearGradient id="fibcpugpu-pipeline-grad-proto" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="rgba(45,212,191,0.14)"/><stop offset="100%" stop-color="rgba(16,185,129,0.10)"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="520" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="34" rx="9" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="26" y="32" fill="' + C.hybrid + '" font-size="13" font-weight="700">FibCPUGPU — Orchestrateur Go &amp; C++20/CUDA (v3)</text>',
    '<rect x="384" y="16" width="212" height="22" rx="11" fill="' + C.hybridBg + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="490" y="31" text-anchor="middle" fill="' + C.hybrid + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">0 dép. · 11 paq. / 12 arêtes</text>',

    // ---------------- ZONE 1: GO ORCHESTRATOR (y=50..198, h=148) ----------------
    '<rect x="14" y="50" width="592" height="148" rx="11" fill="' + C.panel + '" stroke="' + C.hybridBorder + '" stroke-width="1.2"/>',

    '<rect x="24" y="59" width="112" height="42" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="80" y="77" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">cmd/fibcpugpu</text>',
    '<text x="80" y="93" text-anchor="middle" fill="' + C.sec + '" font-size="10">Signaux OS</text>',

    '<line x1="136" y1="80" x2="148" y2="80" stroke="' + C.hybrid + '" stroke-width="1.4" marker-end="url(#fibcpugpu-pipeline-arrow-hybrid)"/>',

    '<rect x="150" y="59" width="150" height="42" rx="7" fill="' + C.elevated + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="225" y="77" text-anchor="middle" fill="' + C.hybrid + '" font-size="11" font-weight="600" font-family="' + FONT_MONO + '">internal/cli</text>',
    '<text x="225" y="93" text-anchor="middle" fill="' + C.sec + '" font-size="10">9 cmd · JSON v1 · 0/2/3/4/5</text>',

    '<line x1="300" y1="80" x2="312" y2="80" stroke="' + C.hybrid + '" stroke-width="1.4" marker-end="url(#fibcpugpu-pipeline-arrow-hybrid)"/>',

    '<rect x="314" y="59" width="122" height="42" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="375" y="77" text-anchor="middle" fill="' + C.text + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">internal/bench</text>',
    '<text x="375" y="93" text-anchor="middle" fill="' + C.sec + '" font-size="10">ABBA · TTL 7 j</text>',

    '<line x1="436" y1="80" x2="448" y2="80" stroke="' + C.hybrid + '" stroke-width="1.4" marker-end="url(#fibcpugpu-pipeline-arrow-hybrid)"/>',

    '<rect x="450" y="59" width="146" height="42" rx="7" fill="' + C.hybridBg + '" stroke="' + C.hybrid + '" stroke-width="1.3"/>',
    '<text x="523" y="77" text-anchor="middle" fill="' + C.hybrid + '" font-size="10.5" font-weight="700" font-family="' + FONT_MONO + '">internal/protocol</text>',
    '<text x="523" y="93" text-anchor="middle" fill="' + C.text + '" font-size="10">IPC JSONL v3 &lt; 2 Ko</text>',

    // 5 Pure Leaves label
    '<text x="24" y="118" fill="' + C.ok + '" font-size="10.5" font-weight="700" letter-spacing="0.4">5 FEUILLES PURES (0 IMPORT INTERNE)</text>',
    '<text x="596" y="118" text-anchor="end" fill="' + C.sec + '" font-size="10">12/12 inv. · 32/32 FM · 126 tests · 4 fuzz</text>',

    // Leaf 1: fibc (x=24, w=122)
    '<rect x="24" y="125" width="122" height="63" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="85" y="141" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">internal/fibc</text>',
    '<text x="85" y="155" text-anchor="middle" fill="' + C.text + '" font-size="9.5">FIBC·FIBS·FIBM v1</text>',
    '<text x="85" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">sci O(1) · zstd</text>',
    '<text x="85" y="181" text-anchor="middle" fill="' + C.ok + '" font-size="9">96,9 % · 10,7M fuzz</text>',

    // Leaf 2: dag (x=152, w=104)
    '<rect x="152" y="125" width="104" height="63" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="204" y="141" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">internal/dag</text>',
    '<text x="204" y="155" text-anchor="middle" fill="' + C.text + '" font-size="9.5">Milestone DAG</text>',
    '<text x="204" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">29 nœuds · plan</text>',
    '<text x="204" y="181" text-anchor="middle" fill="' + C.muted + '" font-size="9">liveness · Binet</text>',

    // Leaf 3: oracle (x=262, w=110)
    '<rect x="262" y="125" width="110" height="63" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="317" y="141" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">internal/oracle</text>',
    '<text x="317" y="155" text-anchor="middle" fill="' + C.text + '" font-size="9.5">mod 64b · Binet</text>',
    '<text x="317" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">39 primes · 3-hash</text>',
    '<text x="317" y="181" text-anchor="middle" fill="' + C.cpu + '" font-size="9">Pont FibCPU bin</text>',

    // Leaf 4: sysinfo (x=378, w=108)
    '<rect x="378" y="125" width="108" height="63" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="432" y="141" text-anchor="middle" fill="' + C.ok + '" font-size="9.5" font-weight="700" font-family="' + FONT_MONO + '">internal/sysinfo</text>',
    '<text x="432" y="155" text-anchor="middle" fill="' + C.text + '" font-size="9.5">RAM / VRAM</text>',
    '<text x="432" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">garde Θ(N²)</text>',
    '<text x="432" y="181" text-anchor="middle" fill="' + C.muted + '" font-size="9">rejet FAT32/G:</text>',

    // Leaf 5: colab (x=492, w=104)
    '<rect x="492" y="125" width="104" height="63" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="544" y="141" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">internal/colab</text>',
    '<text x="544" y="155" text-anchor="middle" fill="' + C.text + '" font-size="9.5">J5 4 piliers</text>',
    '<text x="544" y="168" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">ClusterGuard</text>',
    '<text x="544" y="181" text-anchor="middle" fill="' + C.hybrid + '" font-size="9">0,19 CU · 0 TPU</text>',

    // Connector Zone 1 <-> Zone 2
    '<line x1="296" y1="198" x2="296" y2="210" stroke="' + C.hybrid + '" stroke-width="1.6" marker-end="url(#fibcpugpu-pipeline-arrow-hybrid)"/>',
    '<line x1="324" y1="212" x2="324" y2="200" stroke="' + C.ok + '" stroke-width="1.6" marker-end="url(#fibcpugpu-pipeline-arrow-ok)"/>',

    // ---------------- ZONE 2: IPC JSONL v3 (y=212..292, h=80) ----------------
    '<rect x="14" y="212" width="592" height="80" rx="11" fill="url(#fibcpugpu-pipeline-grad-proto)" stroke="' + C.hybrid + '" stroke-width="1.4" stroke-dasharray="6 3"/>',
    '<text x="26" y="232" fill="' + C.text + '" font-size="11" font-weight="700">IPC JSONL v3 &lt; 2 Ko (Mode A stdout / Mode B --ipc-out)</text>',
    '<rect x="378" y="219" width="90" height="19" rx="9.5" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="423" y="232" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-weight="600">Local 0 CU</text>',
    '<rect x="476" y="219" width="120" height="19" rx="9.5" fill="' + C.hybridBg + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="536" y="232" text-anchor="middle" fill="' + C.hybrid + '" font-size="10" font-weight="600">J5 Colab 4 piliers</text>',

    '<rect x="24" y="243" width="122" height="39" rx="6" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="85" y="259" text-anchor="middle" fill="' + C.hybrid + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">1. INIT</text>',
    '<text x="85" y="274" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">mode · plan_sha</text>',

    '<line x1="146" y1="262" x2="158" y2="262" stroke="' + C.hybrid + '" stroke-width="1.4" marker-end="url(#fibcpugpu-pipeline-arrow-hybrid)"/>',

    '<rect x="160" y="243" width="136" height="39" rx="6" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="228" y="259" text-anchor="middle" fill="' + C.hybrid + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">2. COMMIT_ITEM</text>',
    '<text x="228" y="274" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">sha256 · bitlen · sci</text>',

    '<line x1="296" y1="262" x2="308" y2="262" stroke="' + C.hybrid + '" stroke-width="1.4" marker-end="url(#fibcpugpu-pipeline-arrow-hybrid)"/>',

    '<rect x="310" y="243" width="138" height="39" rx="6" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="379" y="259" text-anchor="middle" fill="' + C.text + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">3. CHALLENGE</text>',
    '<text x="379" y="274" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">8p hors 39 interdits</text>',

    '<line x1="448" y1="262" x2="460" y2="262" stroke="' + C.ok + '" stroke-width="1.4" marker-end="url(#fibcpugpu-pipeline-arrow-ok)"/>',

    '<rect x="462" y="243" width="134" height="39" rx="6" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="529" y="259" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">4. PROOF / DONE</text>',
    '<text x="529" y="274" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">tail_zero · 3-hash</text>',

    // Fan-out arrows Zone 2 -> Zone 3
    '<line x1="108" y1="292" x2="108" y2="308" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#fibcpugpu-pipeline-arrow-cpu)"/>',
    '<line x1="318" y1="292" x2="318" y2="308" stroke="' + C.hybrid + '" stroke-width="1.5" marker-end="url(#fibcpugpu-pipeline-arrow-hybrid)"/>',
    '<line x1="520" y1="292" x2="520" y2="308" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#fibcpugpu-pipeline-arrow-gpu)"/>',

    // ---------------- ZONE 3: NATIVE C++20/CUDA WORKERS (y=310..440, h=130) ----------------
    // Worker 1: C2 CPU + C5 (x=14, w=188)
    '<rect x="14" y="310" width="188" height="130" rx="10" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '" stroke-width="1.3"/>',
    '<text x="24" y="330" fill="' + C.cpu + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">C2 CPU + C5</text>',
    '<rect x="148" y="317" width="44" height="18" rx="9" fill="' + C.cpuBg + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="170" y="329" text-anchor="middle" fill="' + C.cpu + '" font-size="9.5" font-family="' + FONT_MONO + '">AVX2</text>',
    '<text x="24" y="350" fill="' + C.text + '" font-size="10">C++20 (18 hpp · 0 GMP/zmm)</text>',
    '<text x="24" y="367" fill="' + C.sec + '" font-size="10">Mont 64b (0 DIVQ) · steal</text>',
    '<text x="24" y="384" fill="' + C.sec + '" font-size="10">L1-Tiled 4 567 t/s · stride</text>',
    '<text x="24" y="401" fill="' + C.sec + '" font-size="10">stream Q64/Q116 + BF512</text>',
    '<text x="24" y="424" fill="' + C.ok + '" font-size="10" font-weight="600">1B 4,00 s · 10B 35,6 s Win</text>',

    // Worker 2: C3 CUDA NTT 3x64b + Piste 2 (x=214, w=208)
    '<rect x="214" y="310" width="208" height="130" rx="10" fill="' + C.elevated + '" stroke="' + C.hybrid + '" stroke-width="1.5"/>',
    '<text x="224" y="330" fill="' + C.hybrid + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">C3 CUDA 3×64b</text>',
    '<rect x="356" y="317" width="56" height="18" rx="9" fill="' + C.hybridBg + '" stroke="' + C.hybrid + '"/>',
    '<text x="384" y="329" text-anchor="middle" fill="' + C.hybrid + '" font-size="9.5" font-family="' + FONT_MONO + '">Piste 2</text>',
    '<text x="224" y="350" fill="' + C.text + '" font-size="10">152,55 G-pap/s · 0 spill PTX</text>',
    '<text x="224" y="367" fill="' + C.sec + '" font-size="10">C(0-compact) 0→25B 100% VRAM</text>',
    '<text x="224" y="384" fill="' + C.sec + '" font-size="10">C(i) &gt; C(ii-b) · MADV_HUGEPAGE</text>',
    '<text x="224" y="401" fill="' + C.sec + '" font-size="10">spill-odirect 20,74G · C(iii)</text>',
    '<text x="224" y="424" fill="' + C.ok + '" font-size="10" font-weight="700">100B 18,55s Win / 18,78s WSL</text>',

    // Worker 3: C4 DAG + C5 GDDR7 + J5 (x=434, w=172)
    '<rect x="434" y="310" width="172" height="130" rx="10" fill="' + C.elevated + '" stroke="' + C.gpuBorder + '" stroke-width="1.3"/>',
    '<text x="444" y="330" fill="' + C.gpuLight + '" font-size="11.5" font-weight="700" font-family="' + FONT_MONO + '">C4 DAG · C5</text>',
    '<rect x="546" y="317" width="50" height="18" rx="9" fill="' + C.gpuBg + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="571" y="329" text-anchor="middle" fill="' + C.gpuLight + '" font-size="9.5" font-family="' + FONT_MONO + '">GDDR7</text>',
    '<text x="444" y="350" fill="' + C.text + '" font-size="10">Milestone DAG (29 nœuds)</text>',
    '<text x="444" y="367" fill="' + C.ok + '" font-size="10" font-weight="600">1B..100B : 19,89 s (3,17×)</text>',
    '<text x="444" y="384" fill="' + C.sec + '" font-size="10">stream 0..100B : 819,3 Go/s</text>',
    '<text x="444" y="401" fill="' + C.sec + '" font-size="10">2⁶⁴ 373 ms · P=7 1,44 s</text>',
    '<text x="444" y="424" fill="' + C.hybrid + '" font-size="10" font-weight="600">J5 Colab : 0,19 CU ≤ 0,33</text>',

    // Converge arrows -> Zone 4
    '<line x1="108" y1="440" x2="108" y2="454" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibcpugpu-pipeline-arrow-ok)"/>',
    '<line x1="318" y1="440" x2="318" y2="454" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibcpugpu-pipeline-arrow-ok)"/>',
    '<line x1="520" y1="440" x2="520" y2="454" stroke="' + C.ok + '" stroke-width="1.5" marker-end="url(#fibcpugpu-pipeline-arrow-ok)"/>',

    // ---------------- ZONE 4: OUTPUT & PROOF (y=456..510, h=54) ----------------
    '<rect x="14" y="456" width="592" height="54" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="26" y="476" fill="' + C.ok + '" font-size="12" font-weight="700" font-family="' + FONT_MONO + '">Sorties "FIBC" / "FIBS" / "FIBM" v1 (+ zstd) &amp; sci O(1)</text>',
    '<text x="26" y="496" fill="' + C.sec + '" font-size="10.5">10B 1,092 s · 50B 8,243 s · 100B 18,55 s (38,28 s --spill) · parité 64/64</text>',
    '<rect x="448" y="468" width="146" height="29" rx="8" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="521" y="486" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">P_miss ≤ 1,60×10⁻⁶⁴</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 6. PERFORMANCE & SCALE OVERVIEW (0 0 1000 460)
   * ========================================================================= */
  var perfOverview = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 460" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Comparatif en deux panneaux : plages d indices vérifiées jusqu à 100B (10^11) pour les 4 approches à gauche et mesures live de parité SHA-256 64/64 à 100B, 50B et 10B sur Core Ultra 9 275HX et RTX 5080 à droite" font-family="' + FONT_SANS + '">',
    "<title>Plages d'indices vérifiées (1M..100B) et parité SHA-256 64/64 à 10B, 50B et 100B</title>",
    "<defs>",
    '<pattern id="perf-overview-hatch-gpu" width="10" height="10" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">',
    '<rect width="10" height="10" fill="rgba(168,85,247,0.16)"/>',
    '<line x1="0" y1="0" x2="0" y2="10" stroke="rgba(192,132,252,0.58)" stroke-width="3"/>',
    "</pattern>",
    '<linearGradient id="perf-overview-grad-cpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#0284C7"/><stop offset="100%" stop-color="#38BDF8"/></linearGradient>',
    '<linearGradient id="perf-overview-grad-poly" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#D97706"/><stop offset="100%" stop-color="#F59E0B"/></linearGradient>',
    '<linearGradient id="perf-overview-grad-gpu" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#7E22CE"/><stop offset="100%" stop-color="#C084FC"/></linearGradient>',
    '<linearGradient id="perf-overview-grad-hybrid" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#0D9488"/><stop offset="100%" stop-color="#2DD4BF"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="1000" height="460" rx="14" fill="' + C.bg + '"/>',

    // =========================================================================
    // LEFT PANEL: Plages d'indices couvertes (x=16..488, w=472, y=14..446, h=432)
    // =========================================================================
    '<rect x="16" y="14" width="472" height="432" rx="12" fill="' + C.panel + '" stroke="' + C.border + '"/>',
    '<text x="34" y="40" fill="' + C.text + '" font-size="14" font-weight="700">Plages d\'indices F(n) vérifiées (1M..100B)</text>',
    '<text x="34" y="57" fill="' + C.sec + '" font-size="10.5">Échelle log (10⁴ → 10¹¹ / cible 2,227×10¹¹) · parité SHA-256 64/64</text>',

    // Vertical grid lines (log10 4..12 => x = 42 + (d-4)*52.5, x0=42, x1=462)
    '<line x1="42" y1="70" x2="42" y2="366" stroke="' + C.borderSoft + '"/>',
    '<line x1="94.5" y1="70" x2="94.5" y2="366" stroke="rgba(255,255,255,0.04)"/>',
    '<line x1="147" y1="70" x2="147" y2="366" stroke="' + C.borderSoft + '"/>',
    '<line x1="199.5" y1="70" x2="199.5" y2="366" stroke="rgba(255,255,255,0.06)"/>',
    '<line x1="252" y1="70" x2="252" y2="366" stroke="' + C.borderSoft + '"/>',
    '<line x1="304.5" y1="70" x2="304.5" y2="366" stroke="rgba(255,255,255,0.06)"/>',
    '<line x1="357" y1="70" x2="357" y2="366" stroke="rgba(255,255,255,0.14)" stroke-dasharray="3 3"/>',
    '<line x1="409.5" y1="70" x2="409.5" y2="366" stroke="rgba(16,185,129,0.55)" stroke-dasharray="4 3"/>',
    '<line x1="462" y1="70" x2="462" y2="366" stroke="' + C.borderSoft + '"/>',

    // Baseline axis
    '<line x1="42" y1="366" x2="462" y2="366" stroke="' + C.border + '"/>',
    '<text x="42" y="383" text-anchor="middle" fill="' + C.sec + '" font-size="10.5" font-family="' + FONT_MONO + '">10⁴</text>',
    '<text x="147" y="383" text-anchor="middle" fill="' + C.sec + '" font-size="10.5" font-family="' + FONT_MONO + '">10⁶</text>',
    '<text x="252" y="383" text-anchor="middle" fill="' + C.sec + '" font-size="10.5" font-family="' + FONT_MONO + '">10⁸</text>',
    '<text x="357" y="383" text-anchor="middle" fill="' + C.sec + '" font-size="10.5" font-family="' + FONT_MONO + '">10¹⁰</text>',
    '<text x="409.5" y="383" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="700" font-family="' + FONT_MONO + '">10¹¹</text>',
    '<text x="462" y="383" text-anchor="middle" fill="' + C.sec + '" font-size="10.5" font-family="' + FONT_MONO + '">10¹²</text>',

    // Track 1: FibPolyglotte (10^4 -> 10^10, x=42..357, w=315)
    '<text x="42" y="88" fill="' + C.poly + '" font-size="12" font-weight="700">FibPolyglotte/</text>',
    '<text x="140" y="88" fill="' + C.sec + '" font-size="10.5">Certifié 10B (Go/Rust/TS NTT)</text>',
    '<rect x="42" y="96" width="315" height="22" rx="4.5" fill="url(#perf-overview-grad-poly)"/>',
    '<line x1="199.5" y1="94" x2="199.5" y2="120" stroke="' + C.bg + '" stroke-width="2"/>',
    '<text x="195" y="111" text-anchor="end" fill="' + C.bg + '" font-size="9.5" font-weight="700" font-family="' + FONT_MONO + '">Py ≤10M</text>',
    '<text x="364" y="111" fill="' + C.poly + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">10B</text>',
    '<text x="42" y="132" fill="' + C.muted + '" font-size="10">10B : Rust 19,23 s · Go 21,93 s · 549 tests · 6 ADR</text>',

    // Track 2: FibGPU (verified 10^4 -> 10^10 w=315, target 10^10 -> 2.227e11 w=71)
    '<text x="42" y="158" fill="' + C.gpuLight + '" font-size="12" font-weight="700">FibGPU/</text>',
    '<text x="100" y="158" fill="' + C.sec + '" font-size="10.5">Live 10B (RTX 5080 / A100) → cible 2,227×10¹¹</text>',
    '<rect x="42" y="166" width="315" height="22" rx="4.5" fill="url(#perf-overview-grad-gpu)"/>',
    '<rect x="357" y="166" width="71" height="22" rx="4" fill="url(#perf-overview-hatch-gpu)" stroke="' + C.gpu + '" stroke-width="1.4" stroke-dasharray="4 2.5"/>',
    '<line x1="428" y1="162" x2="428" y2="192" stroke="' + C.gpuLight + '" stroke-width="1.4"/>',
    '<text x="42" y="202" fill="' + C.gpuLight + '" font-size="10" font-family="' + FONT_MONO + '">10B : cuda-ntt 1,43 s · cpu-flint 9,38 s · cible ~80,8 Go</text>',

    // Track 3: FibCPU (10^4 -> 10^11, x=42..409.5, w=367.5)
    '<text x="42" y="228" fill="' + C.cpu + '" font-size="12" font-weight="700">FibCPU/</text>',
    '<text x="100" y="228" fill="' + C.ok + '" font-size="10.5">Certifié 100B Go pur (ADR-0017 · 0 GPU)</text>',
    '<rect x="42" y="236" width="367.5" height="22" rx="4.5" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="416" y="251" fill="' + C.cpu + '" font-size="10.5" font-weight="700" font-family="' + FONT_MONO + '">100B</text>',
    '<text x="42" y="272" fill="' + C.cpu + '" font-size="10" font-family="' + FONT_MONO + '">10B 8,13s · 50B 58,4s · 100B 1m59,8s Direct / 2m35,7s Comp.</text>',

    // Track 4: FibCPUGPU (10^4 -> 10^11, x=42..409.5, w=367.5)
    '<text x="42" y="298" fill="' + C.hybrid + '" font-size="12" font-weight="700">FibCPUGPU/</text>',
    '<text x="124" y="298" fill="' + C.ok + '" font-size="10.5">Certifié 100B local 0 CU (Piste 2 + stream)</text>',
    '<rect x="42" y="306" width="367.5" height="22" rx="4.5" fill="url(#perf-overview-grad-hybrid)"/>',
    '<text x="416" y="321" fill="' + C.hybrid + '" font-size="10.5" font-weight="700" font-family="' + FONT_MONO + '">100B</text>',
    '<text x="42" y="342" fill="' + C.hybrid + '" font-size="10" font-family="' + FONT_MONO + '">10B 1,09s · 50B 8,24s · 100B 18,55s Win / 18,78s WSL2</text>',

    // Legend box
    '<rect x="28" y="396" width="448" height="38" rx="8" fill="' + C.surface + '" stroke="' + C.borderSoft + '"/>',
    '<rect x="40" y="409" width="15" height="12" rx="3" fill="' + C.ok + '"/>',
    '<text x="61" y="419" fill="' + C.text + '" font-size="10.5">Certifié 0 CU parité SHA-256</text>',
    '<rect x="236" y="409" width="15" height="12" rx="3" fill="url(#perf-overview-hatch-gpu)" stroke="' + C.gpu + '" stroke-width="1.2" stroke-dasharray="4 2"/>',
    '<text x="257" y="419" fill="' + C.gpuLight + '" font-size="10.5">Capacité cible FibGPU 96 Go</text>',

    // =========================================================================
    // RIGHT PANEL: Parité SHA-256 64/64 (x=504..984, w=480, y=14..446, h=432)
    // =========================================================================
    '<rect x="504" y="14" width="480" height="432" rx="12" fill="' + C.panel + '" stroke="' + C.border + '"/>',
    '<text x="520" y="40" fill="' + C.text + '" font-size="14" font-weight="700">Parité SHA-256 64/64 (10B · 50B · 100B)</text>',
    '<rect x="786" y="23" width="184" height="23" rx="11.5" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="878" y="38" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-weight="600">✓ 0 CU · Ultra 9 + RTX 5080</text>',

    // --- Sub-block A: F(100B) (scale 0..165s, maxW=225, x=636) ---
    '<rect x="518" y="54" width="452" height="148" rx="10" fill="' + C.surface + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="530" y="73" fill="' + C.hybrid + '" font-size="11.5" font-weight="700">F(100B) · 69,42 Gbits · 13,97 Go FIBC v1</text>',
    '<text x="958" y="73" text-anchor="end" fill="' + C.ok + '" font-size="10" font-family="' + FONT_MONO + '">sha256:a958718e6c54</text>',
    '<text x="530" y="88" fill="' + C.sec + '" font-size="10">sci (P=7) : 4.450291e+20898764024 · parité 64/64 FibCPU ≡ FibCPUGPU</text>',

    // Bars (x=636, maxW=220 for 165s => 1.333 px/s)
    // FibCPUGPU CUDA: 18.55s -> w=25
    '<text x="628" y="109" text-anchor="end" fill="' + C.hybrid + '" font-size="10" font-family="' + FONT_MONO + '">FibCPUGPU CUDA</text>',
    '<rect x="636" y="99" width="220" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="99" width="25" height="12" rx="3" fill="url(#perf-overview-grad-hybrid)"/>',
    '<text x="667" y="109" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">18,55 s Win / 18,78 s WSL</text>',

    // FibCPUGPU --spill on: 38.28s -> w=51
    '<text x="628" y="128" text-anchor="end" fill="' + C.hybrid + '" font-size="10" font-family="' + FONT_MONO + '">FibCPUGPU spill</text>',
    '<rect x="636" y="118" width="220" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="118" width="51" height="12" rx="3" fill="url(#perf-overview-grad-hybrid)" opacity="0.72"/>',
    '<text x="693" y="128" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">38,28 s (20,74 Gio)</text>',

    // FibCPU Direct: 119.78s -> w=160
    '<text x="628" y="147" text-anchor="end" fill="' + C.cpu + '" font-size="10" font-family="' + FONT_MONO + '">FibCPU Direct</text>',
    '<rect x="636" y="137" width="220" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="137" width="160" height="12" rx="3" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="802" y="147" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">1m 59,78 s (40,39 G)</text>',

    // FibCPU Compact: 155.72s -> w=208
    '<text x="628" y="166" text-anchor="end" fill="' + C.cpu + '" font-size="10" font-family="' + FONT_MONO + '">FibCPU Compact</text>',
    '<rect x="636" y="156" width="220" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="156" width="208" height="12" rx="3" fill="url(#perf-overview-grad-cpu)" opacity="0.72"/>',
    '<text x="850" y="166" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">2m 35,72 s (28,3 G)</text>',

    '<text x="530" y="191" fill="' + C.muted + '" font-size="9.5">Milestone DAG {1B,10B,50B,100B} : 19,89 s Win (3,17×) · stream 0..100B : 373 ms</text>',

    // --- Sub-block B: F(50B) (scale 0..70s, maxW=220, x=636 => 3.14 px/s) ---
    '<rect x="518" y="210" width="452" height="82" rx="10" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="530" y="229" fill="' + C.cpu + '" font-size="11.5" font-weight="700">F(50B) · 34,71 Gbits · Parité 64/64</text>',
    '<text x="958" y="229" text-anchor="end" fill="' + C.ok + '" font-size="10" font-family="' + FONT_MONO + '">sha256:684aaf382834</text>',

    // FibCPUGPU CUDA: 8.243s -> w=26
    '<text x="628" y="253" text-anchor="end" fill="' + C.hybrid + '" font-size="10" font-family="' + FONT_MONO + '">FibCPUGPU CUDA</text>',
    '<rect x="636" y="243" width="220" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="243" width="26" height="12" rx="3" fill="url(#perf-overview-grad-hybrid)"/>',
    '<text x="668" y="253" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">8,243 s (2,99× · C(i)-2buf)</text>',

    // FibCPU Direct: 58.36s -> w=183
    '<text x="628" y="275" text-anchor="end" fill="' + C.cpu + '" font-size="10" font-family="' + FONT_MONO + '">FibCPU Direct</text>',
    '<rect x="636" y="265" width="220" height="12" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="265" width="183" height="12" rx="3" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="825" y="275" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">58,36 s WSL / 62,78 s Win</text>',

    // --- Sub-block C: F(10B) (scale 0..25s, maxW=220, x=636 => 8.8 px/s) ---
    '<rect x="518" y="300" width="452" height="134" rx="10" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="530" y="319" fill="' + C.gpuLight + '" font-size="11.5" font-weight="700">F(10B) · 6,94 Gbits · ~868 Mo FIBC v1</text>',
    '<text x="958" y="319" text-anchor="end" fill="' + C.ok + '" font-size="10" font-family="' + FONT_MONO + '">sha256:725499faec5b</text>',

    // FibCPUGPU CUDA: 1.092s -> w=10
    '<text x="628" y="340" text-anchor="end" fill="' + C.hybrid + '" font-size="10" font-family="' + FONT_MONO + '">FibCPUGPU CUDA</text>',
    '<rect x="636" y="330" width="220" height="11" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="330" width="10" height="11" rx="3" fill="url(#perf-overview-grad-hybrid)"/>',
    '<text x="652" y="340" fill="' + C.ok + '" font-size="10" font-weight="700" font-family="' + FONT_MONO + '">1,092 s WSL (4,76×)</text>',

    // FibGPU cuda-ntt: 1.43s -> w=13
    '<text x="628" y="357" text-anchor="end" fill="' + C.gpuLight + '" font-size="10" font-family="' + FONT_MONO + '">FibGPU cuda-ntt</text>',
    '<rect x="636" y="347" width="220" height="11" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="347" width="13" height="11" rx="3" fill="url(#perf-overview-grad-gpu)"/>',
    '<text x="655" y="357" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">1,43 s wall (A100 cufft 0,78 s)</text>',

    // FibCPU fast: 8.13s -> w=72
    '<text x="628" y="374" text-anchor="end" fill="' + C.cpu + '" font-size="10" font-family="' + FONT_MONO + '">FibCPU fast</text>',
    '<rect x="636" y="364" width="220" height="11" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="364" width="72" height="11" rx="3" fill="url(#perf-overview-grad-cpu)"/>',
    '<text x="714" y="374" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">8,13 s Win / 8,78 s WSL (gc=0)</text>',

    // FibGPU cpu-flint: 9.38s -> w=83
    '<text x="628" y="391" text-anchor="end" fill="' + C.gpuLight + '" font-size="10" font-family="' + FONT_MONO + '">FibGPU cpu-flint</text>',
    '<rect x="636" y="381" width="220" height="11" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="381" width="83" height="11" rx="3" fill="url(#perf-overview-grad-gpu)" opacity="0.78"/>',
    '<text x="725" y="391" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">9,38 s AVX2</text>',

    // Poly Rust / Go: 19.23s / 21.93s -> w=193
    '<text x="628" y="408" text-anchor="end" fill="' + C.poly + '" font-size="10" font-family="' + FONT_MONO + '">Poly Rust / Go</text>',
    '<rect x="636" y="398" width="220" height="11" rx="3" fill="rgba(255,255,255,0.04)"/>',
    '<rect x="636" y="398" width="193" height="11" rx="3" fill="url(#perf-overview-grad-poly)"/>',
    '<text x="835" y="408" fill="' + C.text + '" font-size="10" font-family="' + FONT_MONO + '">19,23 s / 21,93 s</text>',

    '<text x="530" y="425" fill="' + C.muted + '" font-size="9.5">1M..10M : 13 cibles (poly:go 10,5 ms) · 1B : FibCPUGPU 346 ms · FibCPU 718 ms</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 7. DECISION FLOW (0 0 620 520) — 4 approches
   * ========================================================================= */
  var decisionFlow = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Arbre de décision architectural à quatre approches : FibPolyglotte, FibCPU, FibGPU et FibCPUGPU, complétés par tests/ 13 cibles et Web Cockpit avec Atlas 11 artefacts" font-family="' + FONT_SANS + '">',
    "<title>Arbre de décision architectural — 4 approches, tests/ et Web Cockpit + Atlas</title>",
    "<defs>",
    marker("decision-flow-arrow-poly", C.poly),
    marker("decision-flow-arrow-cpu", C.cpu),
    marker("decision-flow-arrow-gpu", C.gpuLight),
    marker("decision-flow-arrow-hybrid", C.hybrid),
    '<linearGradient id="decision-flow-grad-root" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="#171E2E"/><stop offset="100%" stop-color="#1E293B"/></linearGradient>',
    "</defs>",

    // Canvas
    '<rect x="0" y="0" width="620" height="520" rx="14" fill="' + C.bg + '"/>',

    // Header
    '<rect x="14" y="10" width="592" height="32" rx="8" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="26" y="31" fill="' + C.text + '" font-size="13" font-weight="700">Arbre de décision architectural (4 approches)</text>',
    '<text x="594" y="30" text-anchor="end" fill="' + C.ok + '" font-size="10.5">FIBC v1 · tests/ 13 cibles (0 CU)</text>',

    // ---------------- Q1 ROOT (y=50..94) ----------------
    '<rect x="115" y="50" width="390" height="44" rx="22" fill="url(#decision-flow-grad-root)" stroke="' + C.border + '" stroke-width="1.4"/>',
    '<text x="310" y="70" text-anchor="middle" fill="' + C.text + '" font-size="12.5" font-weight="700">Quel est l\'objectif principal ?</text>',
    '<text x="310" y="86" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">4 laboratoires convergés FIBC v1 + sci O(1) jusqu\'à 100B</text>',

    // Bus from Q1 -> 4 columns (cx=85, 235, 385, 535)
    '<line x1="310" y1="94" x2="310" y2="108" stroke="' + C.sec + '" stroke-width="1.4"/>',
    '<line x1="85" y1="108" x2="535" y2="108" stroke="' + C.sec + '" stroke-width="1.4"/>',
    '<line x1="85" y1="108" x2="85" y2="171" stroke="' + C.poly + '" stroke-width="1.5" marker-end="url(#decision-flow-arrow-poly)"/>',
    '<line x1="235" y1="108" x2="235" y2="171" stroke="' + C.cpu + '" stroke-width="1.5" marker-end="url(#decision-flow-arrow-cpu)"/>',
    '<line x1="385" y1="108" x2="385" y2="171" stroke="' + C.gpuLight + '" stroke-width="1.5" marker-end="url(#decision-flow-arrow-gpu)"/>',
    '<line x1="535" y1="108" x2="535" y2="171" stroke="' + C.hybrid + '" stroke-width="1.5" marker-end="url(#decision-flow-arrow-hybrid)"/>',

    // 4 Condition pills (x=14, 164, 314, 464; w=142, h=36)
    '<rect x="14" y="120" width="142" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="85" y="135" text-anchor="middle" fill="' + C.poly + '" font-size="10.5" font-weight="600">Contrat polyglotte</text>',
    '<text x="85" y="149" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">4 lang. · 549 tests</text>',

    '<rect x="164" y="120" width="142" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="235" y="135" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5" font-weight="600">Go pur sans GPU</text>',
    '<text x="235" y="149" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">100B · CLI / TUI</text>',

    '<rect x="314" y="120" width="142" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="385" y="135" text-anchor="middle" fill="' + C.gpuLight + '" font-size="10.5" font-weight="600">cuFFT / FLINT</text>',
    '<text x="385" y="149" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">A100 · 1B–10B · v2</text>',

    '<rect x="464" y="120" width="142" height="36" rx="8" fill="' + C.surface + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="535" y="135" text-anchor="middle" fill="' + C.hybrid + '" font-size="10.5" font-weight="600">100B GPU · stream</text>',
    '<text x="535" y="149" text-anchor="middle" fill="' + C.sec + '" font-size="9.5">DAG · J5 4 piliers</text>',

    // ---------------- ROW 2: 4 APPROACH CARDS (y=174..304, h=130) ----------------
    // Card 1: FibPolyglotte
    '<rect x="14" y="174" width="142" height="130" rx="10" fill="' + C.polyBg + '" stroke="' + C.poly + '" stroke-width="1.4"/>',
    '<text x="85" y="193" text-anchor="middle" fill="' + C.poly + '" font-size="10" font-weight="700" letter-spacing="0.4">APPROCHE 2</text>',
    '<text x="85" y="212" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">FibPolyglotte/</text>',
    '<text x="85" y="231" text-anchor="middle" fill="' + C.sec + '" font-size="10">NTT 10B (Py ≤10M)</text>',
    '<text x="85" y="247" text-anchor="middle" fill="' + C.sec + '" font-size="10">oracle.fibc · 77 PERF</text>',
    '<text x="85" y="263" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">0 partagé · 6 ADR</text>',
    '<rect x="24" y="275" width="122" height="20" rx="10" fill="' + C.surface + '" stroke="' + C.polyBorder + '"/>',
    '<text x="85" y="288" text-anchor="middle" fill="' + C.poly + '" font-size="9.5" font-family="' + FONT_MONO + '">npm run check</text>',

    // Card 2: FibCPU
    '<rect x="164" y="174" width="142" height="130" rx="10" fill="' + C.cpuBg + '" stroke="' + C.cpu + '" stroke-width="1.4"/>',
    '<text x="235" y="193" text-anchor="middle" fill="' + C.cpu + '" font-size="10" font-weight="700" letter-spacing="0.4">APPROCHE 1</text>',
    '<text x="235" y="212" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">FibCPU/</text>',
    '<text x="235" y="231" text-anchor="middle" fill="' + C.sec + '" font-size="10">10B 8,13s · 50B 58s</text>',
    '<text x="235" y="247" text-anchor="middle" fill="' + C.sec + '" font-size="10">100B 1m59,8s / 28G</text>',
    '<text x="235" y="263" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">23/48 · 17 ADR</text>',
    '<rect x="174" y="275" width="122" height="20" rx="10" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="235" y="288" text-anchor="middle" fill="' + C.cpu + '" font-size="9.5" font-family="' + FONT_MONO + '">fibcalc -format bin</text>',

    // Card 3: FibGPU
    '<rect x="314" y="174" width="142" height="130" rx="10" fill="' + C.gpuBg + '" stroke="' + C.gpu + '" stroke-width="1.4"/>',
    '<text x="385" y="193" text-anchor="middle" fill="' + C.gpuLight + '" font-size="10" font-weight="700" letter-spacing="0.4">APPROCHE 3</text>',
    '<text x="385" y="212" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">FibGPU/</text>',
    '<text x="385" y="231" text-anchor="middle" fill="' + C.sec + '" font-size="10">cuda-ntt 1,43s (10B)</text>',
    '<text x="385" y="247" text-anchor="middle" fill="' + C.sec + '" font-size="10">A100 cufft 781 ms</text>',
    '<text x="385" y="263" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">flint 9,38s · JSONL v2</text>',
    '<rect x="324" y="275" width="122" height="20" rx="10" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="385" y="288" text-anchor="middle" fill="' + C.gpuLight + '" font-size="9.5" font-family="' + FONT_MONO + '">fibgpu run 10B</text>',

    // Card 4: FibCPUGPU
    '<rect x="464" y="174" width="142" height="130" rx="10" fill="' + C.hybridBg + '" stroke="' + C.hybrid + '" stroke-width="1.5"/>',
    '<text x="535" y="193" text-anchor="middle" fill="' + C.hybrid + '" font-size="10" font-weight="700" letter-spacing="0.4">APPROCHE 4</text>',
    '<text x="535" y="212" text-anchor="middle" fill="' + C.text + '" font-size="12" font-weight="700">FibCPUGPU/</text>',
    '<text x="535" y="231" text-anchor="middle" fill="' + C.sec + '" font-size="10">10B 1,09s · 100B 18,6s</text>',
    '<text x="535" y="247" text-anchor="middle" fill="' + C.sec + '" font-size="10">DAG 19,9s · stream</text>',
    '<text x="535" y="263" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">spill 20,7G · J5 0,19</text>',
    '<rect x="474" y="275" width="122" height="20" rx="10" fill="' + C.surface + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="535" y="288" text-anchor="middle" fill="' + C.hybrid + '" font-size="9.5" font-family="' + FONT_MONO + '">fibcpugpu calc 100B</text>',

    // ---------------- ROW 3: ARBITRAGE & SUITE CONSOLIDÉE (y=318..452, h=134) ----------------
    '<rect x="14" y="318" width="290" height="134" rx="10" fill="' + C.panel + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="159" y="339" text-anchor="middle" fill="' + C.ok + '" font-size="11.5" font-weight="700">Parité multi-approches (tests/ · 0 CU)</text>',
    '<text x="159" y="360" text-anchor="middle" fill="' + C.text + '" font-size="10.5">13 cibles + fibgpu/fibcpugpu verify · 30 tests</text>',
    '<text x="159" y="379" text-anchor="middle" fill="' + C.sec + '" font-size="10">standard (1M/10M) · high (100M/1B) · extreme (10B)</text>',
    '<text x="159" y="397" text-anchor="middle" fill="' + C.sec + '" font-size="10">ultra (50B/100B preuve &lt; 2 Ko + stream 0..1B)</text>',
    '<rect x="34" y="416" width="250" height="24" rx="12" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="159" y="432" text-anchor="middle" fill="' + C.ok + '" font-size="10" font-family="' + FONT_MONO + '">scripts/test-consolidated.{ps1,sh}</text>',

    '<rect x="316" y="318" width="290" height="134" rx="10" fill="' + C.panel + '" stroke="' + C.hybridBorder + '" stroke-width="1.3"/>',
    '<text x="461" y="339" text-anchor="middle" fill="' + C.hybrid + '" font-size="11.5" font-weight="700">Arbitrage GPU &amp; ressources (1B → 100B)</text>',
    '<text x="461" y="360" text-anchor="middle" fill="' + C.text + '" font-size="10.5">Local 1B..100B (0 CU) : FibCPUGPU mène</text>',
    '<text x="461" y="379" text-anchor="middle" fill="' + C.sec + '" font-size="10">RAM ≤ 31 Gio @ 100B : --spill on (20,74 Gio)</text>',
    '<text x="461" y="397" text-anchor="middle" fill="' + C.sec + '" font-size="10">A100 FP64 1:2 : FibGPU cuda-cufft (781 ms)</text>',
    '<rect x="344" y="416" width="234" height="24" rx="12" fill="' + C.hybridBg + '" stroke="' + C.hybridBorder + '"/>',
    '<text x="461" y="432" text-anchor="middle" fill="' + C.hybrid + '" font-size="10" font-family="' + FONT_MONO + '">Sans GPU @ 100B : FibCPU ADR-0017</text>',

    // Bottom bar: Web Cockpit & Interactive Atlas
    '<rect x="14" y="464" width="592" height="44" rx="9" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="310" y="482" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">Pilotage visuel unifié : Web Cockpit (scripts/cockpit.{ps1,sh}) &amp; Atlas (atlas/index.html)</text>',
    '<text x="310" y="499" text-anchor="middle" fill="' + C.sec + '" font-size="10">127.0.0.1:8765 · 0 CU · 21 paq. · 47 REST + 2 SSE · 7/13 vues (5 Experts) · 11 artefacts Atlas</text>',

    "</svg>"
  ].join("");

  /* =========================================================================
   * 8. WEB COCKPIT & ATLAS ARCHITECTURE (0 0 620 520)
   * ========================================================================= */
  var cockpitArch = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 620 520" width="100%" height="100%" preserveAspectRatio="xMidYMid meet" role="img" aria-label="Architecture du Web Cockpit Go 1.26 (21 paquets, 47 REST + 2 SSE, 6 invariants AST) et SPA React 19 Black Dark Blueprint (7/13 vues, 5 Experts, 18 composants, 125 Vitest) reliés aux 4 laboratoires et à l Atlas interactif 11 artefacts" font-family="' + FONT_SANS + '">',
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
    '<text x="516" y="72" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">125 Vitest · 11 E2E</text>',

    '<rect x="26" y="84" width="182" height="70" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="117" y="102" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">7 / 13 vues · 21 fichiers</text>',
    '<text x="117" y="119" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">AppShell · 5 Experts</text>',
    '<text x="117" y="136" text-anchor="middle" fill="' + C.hybrid + '" font-size="10.5">dont FibCPUGPU · Atlas</text>',

    '<rect x="219" y="84" width="182" height="70" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="310" y="102" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">7 @layer CSS · WCAG</text>',
    '<text x="310" y="119" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">AA / AAA HC · forced-colors</text>',
    '<text x="310" y="136" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">0 style={{ · 0 lint ignore</text>',

    '<rect x="412" y="84" width="182" height="70" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="503" y="102" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700">18 comp. · 8 hooks / 4 prov.</text>',
    '<text x="503" y="119" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">&lt;dialog&gt; · TabList · LogViewer</text>',
    '<text x="503" y="136" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">LogRingBuffer · 4 SVG charts</text>',

    // Connectors Zone 1 <-> Zone 2
    '<line x1="150" y1="164" x2="150" y2="195" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-cpu)"/>',
    '<line x1="164" y1="198" x2="164" y2="167" stroke="' + C.ok + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-ok)"/>',
    '<text x="174" y="185" fill="' + C.text + '" font-size="10.5" font-family="' + FONT_MONO + '">REST/SSE · X-Cockpit-Token</text>',
    '<line x1="468" y1="164" x2="468" y2="195" stroke="' + C.ok + '" stroke-width="1.5" stroke-dasharray="4 3" marker-end="url(#cockpit-arch-arrow-ok)"/>',
    '<text x="478" y="185" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">iframe · theme-sync</text>',

    // ---------------- ZONE 2: GO BACKEND (y=198..378, h=180) ----------------
    '<rect x="14" y="198" width="592" height="180" rx="11" fill="' + C.panel + '" stroke="' + C.okBorder + '" stroke-width="1.2"/>',
    '<text x="26" y="217" fill="' + C.ok + '" font-size="11.5" font-weight="700">Backend Go 1.26 (cockpit/) · 21 paquets · 183 tests</text>',
    '<rect x="418" y="204" width="176" height="20" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '"/>',
    '<text x="506" y="218" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-weight="600" font-family="' + FONT_MONO + '">6 invariants AST · 0 shell</text>',

    '<rect x="26" y="230" width="182" height="64" rx="7" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="117" y="248" text-anchor="middle" fill="' + C.cpu + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/api</text>',
    '<text x="117" y="265" text-anchor="middle" fill="' + C.text + '" font-size="10.5">47 REST + 2 SSE = 52 HTTP</text>',
    '<text x="117" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">16 SSE · 22 Err · 16 Action</text>',

    '<rect x="219" y="230" width="182" height="64" rx="7" fill="' + C.elevated + '" stroke="' + C.border + '"/>',
    '<text x="310" y="248" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">scheduler + preflight</text>',
    '<text x="310" y="265" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">5 verrous · EventSink</text>',
    '<text x="310" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">discovery · telemetry</text>',

    '<rect x="412" y="230" width="182" height="64" rx="7" fill="' + C.elevated + '" stroke="' + C.okBorder + '"/>',
    '<text x="503" y="248" text-anchor="middle" fill="' + C.ok + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">store + docsapi</text>',
    '<text x="503" y="265" text-anchor="middle" fill="' + C.text + '" font-size="10.5">JSONL .bak · SQLite WAL</text>',
    '<text x="503" y="282" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">os.Root (hors pres.html)</text>',

    '<rect x="26" y="304" width="182" height="64" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="117" y="322" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">adapters/* + proc</text>',
    '<text x="117" y="339" text-anchor="middle" fill="' + C.sec + '" font-size="10">fibcpu·poly·gpu·cpugpu</text>',
    '<text x="117" y="356" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">exec direct · redact</text>',

    '<rect x="219" y="304" width="182" height="64" rx="7" fill="' + C.surface + '" stroke="' + C.border + '"/>',
    '<text x="310" y="322" text-anchor="middle" fill="' + C.text + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/fibcapi</text>',
    '<text x="310" y="339" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">FIBC v1 multi-trames</text>',
    '<text x="310" y="356" text-anchor="middle" fill="' + C.muted + '" font-size="10.5">sci O(1) · zstd RFC 8878</text>',

    '<rect x="412" y="304" width="182" height="64" rx="7" fill="' + C.surface + '" stroke="' + C.gpuBorder + '"/>',
    '<text x="503" y="322" text-anchor="middle" fill="' + C.gpuLight + '" font-size="11" font-weight="700" font-family="' + FONT_MONO + '">internal/colab</text>',
    '<text x="503" y="339" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">0 CU défaut (SEC-CU-01)</text>',
    '<text x="503" y="356" text-anchor="middle" fill="' + C.muted + '" font-size="9.5">NoHybridFlagOutsideColab</text>',

    // Connectors Zone 2 -> Zone 3
    '<line x1="166" y1="378" x2="166" y2="397" stroke="' + C.cpu + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-cpu)"/>',
    '<line x1="468" y1="378" x2="468" y2="397" stroke="' + C.ok + '" stroke-width="1.6" marker-end="url(#cockpit-arch-arrow-ok)"/>',

    // ---------------- ZONE 3: BINARIES & ATLAS (y=400..508, h=108) ----------------
    '<rect x="14" y="400" width="304" height="108" rx="10" fill="' + C.elevated + '" stroke="' + C.cpuBorder + '" stroke-width="1.3"/>',
    '<text x="166" y="421" text-anchor="middle" fill="' + C.cpu + '" font-size="12" font-weight="700">Binaires compilés (boîte noire)</text>',
    '<text x="166" y="441" text-anchor="middle" fill="' + C.text + '" font-size="10.5">FibCPU · FibPoly (4) · FibGPU · FibCPUGPU · tests/</text>',
    '<text x="166" y="459" text-anchor="middle" fill="' + C.sec + '" font-size="10.5">NoNeighborInternalImports · 0 import interne</text>',
    '<rect x="28" y="472" width="276" height="24" rx="7" fill="' + C.surface + '" stroke="' + C.cpuBorder + '"/>',
    '<text x="166" y="488" text-anchor="middle" fill="' + C.cpu + '" font-size="10.5" font-family="' + FONT_MONO + '">exec.CommandContext · exitnorm · 0 CU</text>',

    '<rect x="330" y="400" width="276" height="108" rx="10" fill="' + C.okBg + '" stroke="' + C.okBorder + '" stroke-width="1.3"/>',
    '<text x="468" y="421" text-anchor="middle" fill="' + C.ok + '" font-size="12" font-weight="700">Atlas interactif (architecture/atlas/)</text>',
    '<text x="468" y="441" text-anchor="middle" fill="' + C.text + '" font-size="10.5">5 Archify + 6 Code Analysis = 11 artefacts</text>',
    '<text x="468" y="459" text-anchor="middle" fill="' + C.sec + '" font-size="10">incl. analysis-fibcpugpu-go.html · 100 % hors ligne</text>',
    '<rect x="344" y="472" width="248" height="24" rx="7" fill="' + C.surface + '" stroke="' + C.okBorder + '"/>',
    '<text x="468" y="488" text-anchor="middle" fill="' + C.ok + '" font-size="10.5" font-family="' + FONT_MONO + '">manifest.json · verify-atlas-portal</text>',

    "</svg>"
  ].join("");

  window.FIB_DIAGRAMS = {
    "monorepo-map": monorepoMap,
    "fibcpu-arch": fibcpuArch,
    "fibpoly-contract": fibpolyContract,
    "fibgpu-pipeline": fibgpuPipeline,
    "fibcpugpu-pipeline": fibcpugpuPipeline,
    "perf-overview": perfOverview,
    "decision-flow": decisionFlow,
    "cockpit-arch": cockpitArch
  };
})();

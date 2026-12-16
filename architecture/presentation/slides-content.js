(function () {
  "use strict";

  window.FIB_SLIDES = [
    {
      id: "titre",
      section: "Introduction",
      kicker: "Monorepo agbruneau/Fibonacci · Architecture globale",
      accent: "neutral",
      title: "Quatre architectures pour calculer exactement F(n)",
      subtitle:
        "Quatre laboratoires indépendants convergés sur FIBC v1 + sci O(1), certifiés jusqu'à F(100B) en parité SHA-256 64/64 à 0 CU et pilotés par Web Cockpit + Atlas.",
      layout: "hero",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">1m 59,8 s</div>
              <div class="kpi__label">FibCPU · 100B Go pur (10B 8,13 s) · 17 ADR</div>
            </div>
            <div class="kpi kpi--poly">
              <div class="kpi__value">549 tests</div>
              <div class="kpi__label">FibPolyglotte · 4 langages · NTT 10B · 6 ADR</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">1,43 s</div>
              <div class="kpi__label">FibGPU · cuda-ntt 10B RTX 5080 · JSONL v2</div>
            </div>
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">18,55 s</div>
              <div class="kpi__label">FibCPUGPU · 100B local 0 CU (10B 1,09 s) · v3</div>
            </div>
          </div>

          <div class="grid-4">
            <div class="card">
              <div class="card__meta"><span class="badge badge--ok">Propriété 1</span></div>
              <h3 class="card__title">Convergence binaire</h3>
              <p>Zéro base 10 dans les 4 laboratoires : trames <span class="code-pill">"FIBC"</span> v1 et <span class="code-pill">sci</span> O(1), étendus par <span class="code-pill">"FIBS"</span> / <span class="code-pill">"FIBM"</span> v1 dans <span class="code-pill">FibCPUGPU</span>.</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--cpu">Propriété 2</span></div>
              <h3 class="card__title">Pluralité algorithmique</h3>
              <p>Takahashi 2 carrés, Matrix 2c/3p, <span class="code-pill">bigfft</span> Fermat + NTT 3×64b, NTT polyglottes, FLINT AVX2, CUDA 2×64b / 3×64b, <span class="code-pill">Milestone DAG</span> et <span class="code-pill">stream</span>.</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--hybrid">Propriété 3</span></div>
              <h3 class="card__title">Échelle 100B certifiée</h3>
              <p>À F(10¹¹) (69,42 Gbits, 13,97 Go), <span class="code-pill">FibCPUGPU</span> (<strong>18,55 s</strong>) et <span class="code-pill">FibCPU</span> (<strong>1m 59,8 s</strong>) partagent le SHA-256 <span class="code-pill">a958718e6c54</span> (64/64).</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--gpu">Propriété 4</span></div>
              <h3 class="card__title">tests/, Cockpit &amp; Atlas</h3>
              <p><span class="code-pill">tests/</span> certifie 13 cibles (<span class="code-pill">ultra</span> 100B, 0 CU)&nbsp;; <span class="code-pill">cockpit/</span> (21 paq., 47 REST + 2 SSE) et l'<span class="code-pill">Atlas</span> (11 artefacts) unifient le pilotage.</p>
            </div>
          </div>
        </div>
      `,
      notes:
        "Bienvenue dans la présentation d'architecture globale du monorepo agbruneau/Fibonacci. " +
        "Le dépôt rassemble quatre laboratoires d'ingénierie volontairement indépendants autour du calcul exact de F(n), tous convergés sur le format binaire canonique FIBC v1 et la notation scientifique O(1) déterministe sans float64 (enrichis par FIBS v1 et FIBM v1 dans FibCPUGPU/internal/fibc), avec zéro conversion décimale base 10. " +
        "Les quatre repères reflètent les mesures vérifiées sur la même station locale (Core Ultra 9 275HX + RTX 5080 Laptop 16 Gio, 0 CU) : FibCPU atteint 10B en 8,13 s et 100B en 1m 59,78 s Direct en Go pur (17 ADR), FibPolyglotte valide 4 langages isolés sous 549 tests de contrat jusqu'à 10B (6 ADR), FibGPU boucle 10B en 1,43 s sur cuda-ntt (JSONL v2), et FibCPUGPU certifie 10B en 1,092 s, 50B en 8,243 s et 100B en 18,55 s Win / 18,78 s WSL2 localement à 0 CU (parité SHA-256 64/64 a958718e6c54 avec FibCPU). " +
        "Deux couches transverses complètent l'ensemble : la suite consolidée tests/ (13 cibles + verify, 30 tests, palier ultra, 0 CU) et le Web Cockpit local (21 paquets Go, 47 REST + 2 SSE, 7/13 vues, 5 Experts) couplé à l'Atlas interactif hors ligne (11 artefacts).",
      sources: [
        { label: "Vue d'ensemble (README.md)", href: "README.md" },
        { label: "Atlas interactif", href: "atlas/index.html" }
      ]
    },

    {
      id: "carte-globale",
      section: "Introduction",
      kicker: "Topologie, isolation & suite consolidée",
      accent: "neutral",
      title: "Carte globale du monorepo, isolation et validation consolidée",
      subtitle:
        "Quatre sous-projets séparés, ponts oracles lecture seule, suite transverse tests/ (13 cibles, 100B) et Web Cockpit + Atlas (11 artefacts) à 0 CU.",
      layout: "diagram-focus",
      diagramId: "monorepo-map",
      html: `
        <div class="stack">
          <div class="grid-4">
            <div class="card card--cpu">
              <div class="card__meta"><span class="badge badge--cpu">FibCPU/ · 23 paq. / 48 ar.</span></div>
              <p>Go pur verrouillé (17 ADR). <span class="code-pill">ADR-0017</span> hybride Fermat + NTT 3×64b : <strong>100B en 1m 59,8 s</strong> Direct / 28,3 Gio Compact.</p>
            </div>
            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">FibPolyglotte/ · 6 ADR</span></div>
              <p>4 îlots isolés (Go, Rust, TS, Py). Post-<span class="code-pill">ADR-0006</span> : 100 % <span class="code-pill">FIBC</span> v1 + <span class="code-pill">--exp</span>, NTT 10B, <strong>549 tests</strong>, 77 <span class="code-pill">PERF-*</span>.</p>
            </div>
            <div class="card card--gpu">
              <div class="card__meta"><span class="badge badge--gpu">FibGPU/ · 9 paq. / 9 ar.</span></div>
              <p>Go 0 dép. (10 inv., 5 cmd, JSONL v2) et moteurs AVX2 / CUDA vérifiés live à <strong>10B en 1,43 s</strong> (Colab durci <span class="code-pill">3941b4e</span>).</p>
            </div>
            <div class="card card--hybrid">
              <div class="card__meta"><span class="badge badge--hybrid">FibCPUGPU/ · 11 paq. / 12 ar.</span></div>
              <p>Go 0 dép. (5 feuilles, 12 inv., 9 cmd, IPC v3) + Piste 2 : <strong>100B en 18,55 s</strong>, DAG 19,89 s, <span class="code-pill">stream 0..100B</span>, <span class="code-pill">J5</span> 0,19 CU.</p>
            </div>
          </div>
          <div class="callout callout--info">
            <strong>Isolation, tests/ &amp; Web Cockpit :</strong>
            <span class="code-pill">MonorepoIsolation</span> interdit toute écriture croisée&nbsp;; <span class="code-pill">tests/</span> certifie <strong>13 cibles + <span class="code-pill">verify</span></strong> (30 tests, <span class="code-pill">ultra</span> 100B, <strong>0 CU</strong>)&nbsp;; <span class="code-pill">cockpit/</span> (21 paq., 47 REST + 2 SSE, 6 inv. AST, 125 Vitest) et l'<span class="code-pill">Atlas</span> (<strong>11 artefacts</strong> dont <span class="code-pill">analysis-fibcpugpu-go.html</span>) pilotent le tout en boîte noire.
          </div>
        </div>
      `,
      notes:
        "Le monorepo maintient quatre laboratoires autonomes afin de préserver la pureté de chaque expérimentation architecturale, reliés uniquement par trois rails transversaux stricts. " +
        "Premièrement, les ponts lecture seule de FibGPU et FibCPUGPU vers FibCPU invoquent fibcalc -n <N> -algo fast -format bin -q pour vérifier la parité SHA-256 FIBC v1 jusqu'à N <= 10^8, en complément des 26 goldens fibonacci_golden.json. " +
        "Deuxièmement, le module autonome tests/ et scripts/test-consolidated.{ps1,sh} réunissent 13 cibles + fibgpu/fibcpugpu verify (30 tests top-level, paliers standard/high/extreme/ultra, strictement 0 CU). " +
        "Troisièmement, Web Cockpit (21 paquets Go, 47 REST + 2 SSE = 52 HTTP, 6 invariants AST, SPA React 19 7/13 vues / 5 Experts, 125 Vitest, 11 E2E) et l'Atlas interactif hors ligne (5 diagrammes Archify + 6 diagnostics Code Analysis = 11 artefacts incluant analysis-fibcpugpu-go.html, confinés par os.Root) pilotent et documentent les 4 laboratoires sans import internal/ voisin.",
      sources: [
        { label: "Vue d'ensemble (README.md)", href: "README.md" },
        { label: "Approche 4 — FibCPUGPU", href: "approche-4-fibcpugpu.md" }
      ]
    },

    {
      id: "panorama-4-approches",
      section: "Introduction",
      kicker: "Tableau synoptique",
      accent: "neutral",
      title: "Panorama comparatif des quatre approches (FIBC v1 & 100B)",
      subtitle:
        "Langages, styles architecturaux, échelles certifiées jusqu'à 100B, vérification et maturité live 0 CU (25 ADR au total).",
      layout: "table",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>Critère</th>
                  <th><span class="badge badge--cpu">1 · FibCPU</span></th>
                  <th><span class="badge badge--poly">2 · FibPolyglotte</span></th>
                  <th><span class="badge badge--gpu">3 · FibGPU</span></th>
                  <th><span class="badge badge--hybrid">4 · FibCPUGPU</span></th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <th scope="row">Langages &amp; style</th>
                  <td>Go 1.26+ · Clean Arch. <strong>23 paq. / 48 ar.</strong>, 139 .go, <strong>17 ADR</strong></td>
                  <td>Go, Rust, TS, Py · <strong>4 bases isolées</strong> (2 seams), <strong>6 ADR</strong></td>
                  <td>Go <strong>0 dép.</strong> (9 paq. / 9 ar.) + C17 FLINT + CUDA 13, <strong>1 ADR</strong></td>
                  <td>Go <strong>0 dép.</strong> (<strong>11 paq. / 12 ar. / 5 feuilles</strong>) + C++20/CUDA, <strong>1 ADR</strong></td>
                </tr>
                <tr>
                  <th scope="row">Algorithmes clés</th>
                  <td>Takahashi 2c, Matrix 2c/3p, <strong>Fermat ≤192M + NTT 3×64b &gt;192M</strong></td>
                  <td><span class="code-pill">iterative</span>, <span class="code-pill">matrix</span>, <span class="code-pill">fast</span> + NTT <span class="code-pill">2³²/2²⁶</span>&nbsp;; Py <span class="code-pill">int</span> pur</td>
                  <td>Takahashi : <span class="code-pill">cpu-flint</span> AVX2, <span class="code-pill">cuda-cufft</span> FP64, <span class="code-pill">cuda-ntt</span> 2×64b</td>
                  <td><span class="code-pill">C2</span> Mont 0 DIVQ, <span class="code-pill">C3</span> CUDA 3×64b <span class="code-pill">C(0)..C(iii)</span>, <span class="code-pill">C4</span> DAG, <span class="code-pill">C5</span> stream</td>
                </tr>
                <tr>
                  <th scope="row">Plage vérifiée</th>
                  <td><strong>100B Go pur</strong> : 10B <strong>8,13 s</strong>, 50B 58,4 s, <strong>100B 1m 59,8 s</strong></td>
                  <td><strong>10B</strong> (Rust 19,2 s / Go 21,9 s)&nbsp;; Py ≤ 10M&nbsp;; <span class="code-pill">--list ≤ 100k</span></td>
                  <td><strong>10B live</strong> RTX 5080 (<strong>1,43 s</strong> <span class="code-pill">ntt</span>, 9,38 s <span class="code-pill">flint</span>)&nbsp;; cible <span class="code-pill">2,227e11</span></td>
                  <td><strong>100B local 0 CU</strong> : 10B <strong>1,09 s</strong>, 50B <strong>8,24 s</strong>, <strong>100B 18,55 s</strong>, DAG 19,9 s</td>
                </tr>
                <tr>
                  <th scope="row">Sortie nominale</th>
                  <td><span class="code-pill">FIBC</span> v1 (256 KiB 4×) + <span class="code-pill">sci</span> O(1), <span class="code-pill">-list/-range</span>, TUI</td>
                  <td><span class="code-pill">FIBC</span> v1 + <span class="code-pill">--exp</span> O(1), listes streaming 64 Kio</td>
                  <td><span class="code-pill">FIBC</span> v1 (+ <span class="code-pill">--zstd</span>) + <span class="code-pill">sci</span> O(1), 5 cmd, JSONL v2 &lt; 2 Ko</td>
                  <td><span class="code-pill">FIBC/FIBS/FIBM</span> v1 (+ zstd sans shell) + <span class="code-pill">sci</span>, 9 cmd, IPC v3</td>
                </tr>
                <tr>
                  <th scope="row">Vérification</th>
                  <td>960 tests, <strong>7 fuzz</strong>, 26 goldens, <span class="code-pill">arch_test</span> (48 ar.)</td>
                  <td><strong>549 tests</strong> contrat, <span class="code-pill">oracle.fibc</span> (2 001), <strong>77 PERF</strong></td>
                  <td>JSONL v2 (36 primes), 118 Go, <strong>10 inv.</strong>, <strong>28/28 FM</strong></td>
                  <td>IPC v3 (39 primes), 126 Go, 4 fuzz (10,7M), <strong>12 inv.</strong>, <strong>32/32 FM</strong></td>
                </tr>
                <tr>
                  <th scope="row">État vérifié</th>
                  <td><span class="badge badge--ok">Vert</span> 93,4 % / 93,3 %, parité 64/64 <strong>100B</strong></td>
                  <td><span class="badge badge--ok">Vert</span> 549/549, SHA-256 <strong>1M..10B</strong></td>
                  <td><span class="badge badge--ok">Vert 0 CU</span> 90,4 % / 90,9 %, Colab durci <span class="code-pill">3941b4e</span></td>
                  <td><span class="badge badge--ok">Vert 0 CU</span> 91,1 % / 90,7 % (<span class="code-pill">fibc</span> 96,9 %), 0 spill, <span class="code-pill">J5</span> 0,19 CU</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="callout callout--info">
            <strong>Gouvernance &amp; couches transverses :</strong> Apache 2.0 (<span class="code-pill">bigfft</span> BSD-3-Clause) · <strong>25 ADR</strong> (17 + 6 + 1 + 1) + <span class="code-pill">AGENTS.md</span> · Suite <span class="code-pill">tests/</span> (13 cibles, 30 tests, <span class="code-pill">ultra</span>, 0 CU) · Web Cockpit (21 paq., 47 REST + 2 SSE, 6 inv. AST, 125 Vitest + 11 E2E) &amp; Atlas (<strong>11 artefacts</strong>).
          </div>
        </div>
      `,
      notes:
        "Ce tableau synoptique réunit les quatre laboratoires du monorepo post-convergence FIBC v1 et passage à l'échelle 100B. " +
        "Aucun laboratoire ne produit de sortie décimale base 10 complète : tous convergent sur FIBC v1 et sci O(1), et FibCPUGPU ajoute FIBS v1 et FIBM v1 dans sa feuille pure internal/fibc. " +
        "Les quatre approches sont vertes à 0 CU : FibCPU et FibCPUGPU certifient toutes deux F(100B) localement en parité SHA-256 64/64 (a958718e6c54) — FibCPUGPU en 18,55 s sur GPU RTX 5080 et FibCPU en 1m 59,78 s Direct (ou 2m 35,72 s Compact 28,32 Gio) en Go pur sans GPU. " +
        "Le registre compte désormais exactement 25 ADR (17 FibCPU + 6 FibPolyglotte + 1 FibGPU + 1 FibCPUGPU).",
      sources: [
        { label: "Vue d'ensemble (README.md)", href: "README.md" },
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" }
      ]
    },

    {
      id: "fibcpu-architecture",
      section: "Approche 1 · FibCPU",
      kicker: "Approche 1 · FibCalc (post-ADR-0017)",
      accent: "cpu",
      title: "Clean Architecture durcie : 23 paquets, 48 arêtes et ADR-0017",
      subtitle:
        "Graphe d'imports verrouillé mécaniquement, 139 fichiers Go prod (27 127 LOC), internal/fibc 256 KiB 4×, 17 ADR et TUI Bubble Tea.",
      layout: "split-diagram",
      diagramId: "fibcpu-arch",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">23 / 48</div>
              <div class="kpi__label">Paquets Go · arêtes verrouillées</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">139 / 143</div>
              <div class="kpi__label">.go prod (27 127) · tests (38 176 LOC)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">17 ADR</div>
              <div class="kpi__label">0001–0017 · 7 fuzz · 0 unsafe</div>
            </div>
          </div>

          <div class="card card--cpu">
            <h3 class="card__title"><span>Chaîne stricte &amp; garde</span> <span class="code-pill">arch_test.go</span></h3>
            <ul class="bullet-list">
              <li><strong>Flux unidirectionnel :</strong> <span class="code-pill">cmd/fibcalc</span> → <span class="code-pill">app</span> → <span class="code-pill">orchestration</span> → <span class="code-pill">fibonacci</span> → <span class="code-pill">bigfft</span> (23 sources).</li>
              <li><strong>Bijection exhaustive :</strong> <span class="code-pill">TestArchitectureLayering</span> (<span class="code-pill">go list</span>) vérifie exactement <strong>23 paquets et 48 arêtes</strong> (arête <span class="code-pill">cli → fibc</span>).</li>
              <li><strong>Feuilles isolées :</strong> <span class="code-pill">bigfft</span>, <span class="code-pill">fibmath</span> et <span class="code-pill">fibc</span> sans dépendance métier&nbsp;; <span class="code-pill">cli</span>/<span class="code-pill">tui</span> isolés de <span class="code-pill">fibonacci</span> (<span class="code-pill">ADR-0015</span> D3).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title">I/O FIBC v1 256 KiB 4×, TUI &amp; résilience</h3>
            <ul class="bullet-list">
              <li><strong>Contrat binaire :</strong> <span class="code-pill">-format none|bin|sci</span>, <span class="code-pill">-precision 1..34</span>, <span class="code-pill">-list/-range</span>&nbsp;; <span class="code-pill">internal/fibc</span> tampon <strong>256 KiB déroulé 4×</strong> (<span class="code-pill">0 unsafe</span>, 10B bin en 9,97 s).</li>
              <li><strong>TUI Elm non-STW :</strong> Bubble Tea, <span class="code-pill">runtime/metrics</span> / 500 ms (0 <span class="code-pill">ReadMemStats</span>), <span class="code-pill">--memory-limit</span>, codes POSIX (<span class="code-pill">0,1,2,3,4,130</span>).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibCPU conserve sa Clean Architecture vérifiée mécaniquement par internal/arch_test.go (23 paquets, 48 arêtes exactes, zéro cycle) même après l'introduction du moteur hybride NTT 3×64 bits dans ADR-0017. " +
        "Le module compte désormais 139 fichiers .go de production (27 127 LOC) et 143 fichiers de test (38 176 LOC), dont 23 sources dans internal/bigfft et 0 unsafe. " +
        "La feuille pure internal/fibc a été optimisée par un tampon de 256 KiB avec lots de 4 096 mots déroulés 4× sur binary.LittleEndian.PutUint64, ramenant le temps binaire 10B de 13,56 s à 9,97 s en WSL2 sans aucun unsafe.",
      sources: [
        { label: "Approche 1 — FibCPU", href: "approche-1-fibcpu.md" }
      ]
    },

    {
      id: "fibcpu-moteurs-mesures",
      section: "Approche 1 · FibCPU",
      kicker: "Moteur hybride ADR-0017 & mesures 10B..100B",
      accent: "cpu",
      title: "Hybride Fermat + NTT 3×64b 5-smooth : 10B en 8,13 s et 100B en 1m 59,8 s",
      subtitle:
        "Bascule automatique > 192M mots (Direct / Compact < 48 GiB) et budget mémoire par morceaux propulsant Go pur jusqu'à F(100B).",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">8,13 s</div>
              <div class="kpi__label">F(10B) Win / 8,78 s WSL2 · gc=0</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">58,36 s</div>
              <div class="kpi__label">F(50B) WSL2 / 62,78 s Win · 23,3 Gio</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">1m 59,8 s</div>
              <div class="kpi__label">F(100B) Direct WSL2 · 40,39 Gio</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">2m 35,7 s</div>
              <div class="kpi__label">F(100B) Compact 44G · 28,32 Gio</div>
            </div>
          </div>

          <div class="grid-3">
            <div class="card card--cpu">
              <h3 class="card__title"><span>Hybride</span> <span class="code-pill">bigfft (ADR-0017)</span></h3>
              <ul class="bullet-list">
                <li><strong>Fermat ≤ 192M mots :</strong> Schönhage-Strassen récursif (&gt; 1 152 mots), Takahashi 2 carrés + <span class="code-pill">takahashiCombine</span> 2 passes, Matrix 2c/3p.</li>
                <li><strong>NTT 3×64b &gt; 192M mots :</strong> 4-step <em>Strip-Mined L2-Fused</em> <span class="code-pill">5-smooth</span>, Garner 192b parallèle, modes <strong>Direct</strong> (≥ 48G) &amp; <strong>Compact</strong> (&lt; 48G).</li>
                <li><strong>Portabilité &amp; <span class="code-pill">sci</span> :</strong> <span class="code-pill">0 unsafe</span>, <span class="code-pill">-tags purego</span>, <span class="code-pill">-tags gmp</span>, <span class="code-pill">scientific.go</span> O(1).</li>
              </ul>
            </div>

            <div class="card card--cpu">
              <h3 class="card__title">Budget par morceaux &amp; GC</h3>
              <ul class="bullet-list">
                <li><strong>Arène &amp; pools :</strong> <span class="code-pill">~2,66×</span> + <span class="code-pill">detachedResult</span>, <span class="code-pill">largeWordPools</span> + <span class="code-pill">PurgeLargeWordPools</span> + <span class="code-pill">parallelSteal</span> (<span class="code-pill">REV-14</span>).</li>
                <li><strong>Budget par morceaux :</strong> <strong>15,81 GiB</strong> (10B), <strong>26,10 GiB</strong> (50B), <strong>38,22 GiB</strong> (100B) — bascule Compact automatique sous <span class="code-pill">48 GiB</span>.</li>
                <li><strong><span class="code-pill">GCController</span> &amp; PGO :</strong> <strong><span class="code-pill">gc=0</span></strong> jusqu'à 10B&nbsp;; <span class="code-pill">default.pgo</span> + calibration JSON v5.</li>
              </ul>
            </div>

            <div class="card card--emerald">
              <h3 class="card__title">Mesures &amp; Qualité vérifiées</h3>
              <ul class="bullet-list">
                <li><strong>Parité 64/64 à 100B :</strong> SHA-256[:12] <span class="code-pill">a958718e6c54</span> identique à <span class="code-pill">FibCPUGPU</span> CUDA (Win Direct : <strong>2m 13,40 s</strong>, 40,41 Gio).</li>
                <li><strong>Couverture :</strong> <strong>93,4 %</strong> Win / <strong>93,3 %</strong> WSL2 (plancher 90 %).</li>
                <li><strong>Suite complète :</strong> <strong>960</strong> <span class="code-pill">Test*</span>, <strong>54</strong> <span class="code-pill">Benchmark*</span>, <strong>7</strong> <span class="code-pill">Fuzz*</span> (dont <span class="code-pill">FuzzNTTMulSqr</span>), 26 goldens, 0 lint, 0 CVE.</li>
              </ul>
            </div>
          </div>
        </div>
      `,
      notes:
        "ADR-0017 franchit la barrière des 100 milliards en Go pur sans GPU (0 unsafe). " +
        "Jusqu'à 192M mots (~F(17,7B)), FibCPU conserve la FFT de Fermat récursive (> 1 152 mots) d'ADR-0016 — atteignant 10B en 8,13 s Win / 8,78 s WSL2 à gc=0. " +
        "Au-delà de 192M mots, il bascule automatiquement vers une NTT 4-step 3×64 bits 5-smooth avec Garner 192 bits parallèle, offrant un mode Direct (~40,4 Gio) et un mode Compact Karatsuba demi-taille sous --memory-limit < 48 GiB (28,32 Gio <= 32 Gio à 100B). " +
        "Le budget mémoire par morceaux prédit 15,81 / 26,10 / 38,22 GiB à 10B / 50B / 100B. La suite totalise 960 tests, 54 benchmarks et 7 fuzzers (dont FuzzNTTMulSqr), avec 93,4 % de couverture Win / 93,3 % WSL2 et parité SHA-256 64/64 avec FibCPUGPU.",
      sources: [
        { label: "Approche 1 — FibCPU", href: "approche-1-fibcpu.md" }
      ]
    },

    {
      id: "fibpoly-contrat",
      section: "Approche 2 · FibPolyglotte",
      kicker: "Approche 2 · Fib (post-ADR-0005 / ADR-0006)",
      accent: "poly",
      title: "Quatre bases isolées convergées sur FIBC v1 + --exp (549 tests)",
      subtitle:
        "Zéro code partagé, oracle binaire oracle.fibc, plage étendue à 10B et listes streaming O(N) jusqu'à 100 000 termes.",
      layout: "split-diagram",
      diagramId: "fibpoly-contract",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--poly">
              <div class="kpi__value">549</div>
              <div class="kpi__label">Tests contrat (4×132 + 21)</div>
            </div>
            <div class="kpi kpi--poly">
              <div class="kpi__value">10B</div>
              <div class="kpi__label">MAX_TERM · --list ≤ 100k</div>
            </div>
            <div class="kpi kpi--poly">
              <div class="kpi__value">6 ADR</div>
              <div class="kpi__label">0001–0006 · 77 PERF-*</div>
            </div>
          </div>

          <div class="card card--poly">
            <h3 class="card__title"><span>Contrat CLI 100 % binaire</span> <span class="code-pill">ADR-0006</span></h3>
            <ul class="bullet-list">
              <li><strong>Isolation totale :</strong> 0 code partagé, 2 seams/langage, <span class="code-pill">argv</span> manuel dans les 4 langages (<span class="code-pill">ADR-0001/0002</span>).</li>
              <li><strong>Formats &amp; listes :</strong> <span class="code-pill">--format bin|exp|none</span> (<span class="code-pill">--exp</span>, <span class="code-pill">--precision 1..34</span>), <span class="code-pill">--list N|A..B|n1,n2</span> en streaming 2 tampons roulants (64 Kio).</li>
              <li><strong>Rigueur sortie :</strong> trames <span class="code-pill">FIBC</span> v1 exactes, <span class="code-pill">--exp</span> entier pur (zéro <span class="code-pill">float64</span>), codes <span class="code-pill">0/2/3</span>, <span class="code-pill">stderr</span> ASCII LF.</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title"><span>Oracle &amp; vérification</span> <span class="code-pill">oracle.fibc</span></h3>
            <ul class="bullet-list">
              <li><strong>Oracle binaire pur :</strong> <span class="code-pill">contracts/oracle.fibc</span> (229 464 o, 2 001 trames <span class="code-pill">F(0)..F(2000)</span>, Binet <span class="code-pill">math.isqrt</span>, <span class="code-pill">ORA-01..06</span>).</li>
              <li><strong><span class="code-pill">cli.test.ts</span> (549) :</strong> 6 ORA + 15 HAR/sonde fd2 + 4×132 cas CLI (<span class="code-pill">T/I/A/L/E/D/H/U/V</span>) jusqu'à 10M.</li>
              <li><strong>Hors contrat :</strong> <span class="code-pill">differentiel.ts</span> (4 dim., <span class="code-pill">HAR-6</span>) + <span class="code-pill">echelle.ts</span> (1M..10B streaming O(1) RAM : <span class="code-pill">bitlen</span>, <span class="code-pill">low64</span>, <span class="code-pill">F(2000)</span>, mod, SHA-256).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibPolyglotte a franchi deux évolutions majeures avec ADR-0005 (passage à 10 milliards par NTT multi-cœurs) puis ADR-0006 (élimination complète de la base 10 au profit de FIBC v1 et --exp en O(1)). " +
        "L'oracle binaire contracts/oracle.fibc (229 464 octets, 2 001 trames FIBC v1 générées par Binet via math.isqrt, vérifiées par ORA-01..06) remplace toute référence décimale. " +
        "La suite contractuelle cli.test.ts compte 549 tests (6 ORA, 15 HAR/sonde fd2 et 132 cas CLI exécutés sur chacun des 4 langages). " +
        "Le mode --list accepte jusqu'à 100 000 termes en streaming O(N) RAM, et contracts/echelle.ts certifie la montée jusqu'à 10B en streaming O(1) RAM.",
      sources: [
        { label: "Approche 2 — FibPolyglotte", href: "approche-2-fibpolyglotte.md" }
      ]
    },

    {
      id: "fibpoly-langages-mesures",
      section: "Approche 2 · FibPolyglotte",
      kicker: "NTT binaires, compromis Python & métrologie",
      accent: "poly",
      title: "Quatre moteurs binaires, 77 gardes PERF-* et mesures jusqu'à 10B",
      subtitle:
        "NTT binaire multi-cœurs en Go (3 181 LOC), Rust (3 455 LOC) et TypeScript (2 973 LOC) ; compromis int pur en Python (671 LOC, ≤ 10M).",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="grid-4">
            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">Go · 3 181 LOC · 10B</span></div>
              <h3 class="card__title">2 premiers 64b + CRT</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">math/big</span> + NTT binaire base <span class="code-pill">2³²</span> (<span class="code-pill">P1, P2</span>, CRT 128b, <span class="code-pill">sync.WaitGroup</span>, seuil 1,5M).</li>
                <li>O(N log N) · 0 dépendance tierce.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>10,5 ms</strong> · 1B <strong>2,23 s</strong> · 10B <strong>21,93 s</strong>.</li>
              </ul>
            </div>

            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">Rust · 3 455 LOC · 10B</span></div>
              <h3 class="card__title">BinaryTerm &amp; threads</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">num-bigint</span> + <span class="code-pill">BinaryTerm(Vec&lt;u64&gt;)</span> + NTT base <span class="code-pill">2³²</span> (<span class="code-pill">std::thread::scope</span>, seuil 500k).</li>
                <li>O(N log N) · LTO actif, binaire 640 Ko.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>11,0 ms</strong> · 1B <strong>1,94 s</strong> · 10B <strong>19,23 s</strong>.</li>
              </ul>
            </div>

            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">TS · 2 973 LOC · 10B</span></div>
              <h3 class="card__title">Workers &amp; SAB</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">BigInt</span> + NTT base <span class="code-pill">2²⁶</span> (3 premiers 32b <span class="code-pill">{1,3,9}·2^k</span>, <span class="code-pill">worker_threads</span> + <span class="code-pill">SharedArrayBuffer</span>, seuil 8M).</li>
                <li>Contourne la limite V8 <span class="code-pill">BigInt</span> <span class="code-pill">2³⁰</span> bits.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>43,5 ms</strong> · 100M <strong>1,79 s</strong> (capacité 10B).</li>
              </ul>
            </div>

            <div class="card">
              <div class="card__meta"><span class="badge badge--warn">Py · 671 LOC · ≤ 10M</span></div>
              <h3 class="card__title">Compromis ADR-0006</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">decimal.Decimal</span> (<span class="code-pill">libmpdec</span>) <strong>retiré</strong> → 100 % <span class="code-pill">int</span> natif (Karatsuba O(N<sup>1,585</sup>), 0 <span class="code-pill">gmpy2</span>).</li>
                <li>CLI accepte 10B, rapide <strong>≤ 10M</strong>, lent à 100M–10B.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>40,8 ms</strong> · 10M <strong>732,8 ms</strong> (<span class="code-pill">-I -S</span>).</li>
              </ul>
            </div>
          </div>

          <div class="callout callout--info">
            <strong>Verrouillage &amp; métrologie :</strong> <strong>77 gardes <span class="code-pill">PERF-*</span></strong> uniques (21 Go, 22 Rust, 20 TS, 14 Py), <strong>549 tests contrat</strong>, <strong>10 scénarios</strong> <span class="code-pill">bench.ts</span> (+ A/B <span class="code-pill">--contre REF</span>) et <span class="code-pill">echelle.ts</span> (1M..10B). Parité octet-à-octet vérifiée avec <span class="code-pill">FibCPU</span>, <span class="code-pill">FibGPU</span> et <span class="code-pill">FibCPUGPU</span> jusqu'à 10B (Go/Rust).
          </div>
        </div>
      `,
      notes:
        "Pour tenir F(10B) en binaire pur sans dépendance GMP externe, Go (3 181 LOC), Rust (3 455 LOC) et TypeScript (2 973 LOC) implémentent chacun leur propre NTT binaire multi-cœurs. " +
        "Go et Rust utilisent une base 2^32 avec 2 nombres premiers 64 bits et CRT 128 bits, atteignant 10B en 21,93 s (Go) et 19,23 s (Rust) dans la suite consolidée. " +
        "TypeScript utilise une NTT base 2^26 sur 3 premiers 32 bits sur worker_threads et SharedArrayBuffer dès 8M, contournant la limite V8 BigInt de 2^30 bits. " +
        "Python (671 LOC) illustre le compromis d'ADR-0006 : 100 % int natif sans gmpy2 (Karatsuba O(N^1.585), rapide <= 10M).",
      sources: [
        { label: "Approche 2 — FibPolyglotte", href: "approche-2-fibpolyglotte.md" }
      ]
    },

    {
      id: "fibgpu-architecture",
      section: "Approche 3 · FibGPU",
      kicker: "Approche 3 · Orchestrateur v2 & moteurs vérifiés",
      accent: "gpu",
      title: "Orchestrateur Go 0 dépendance et 3 moteurs natifs vérifiés live",
      subtitle:
        "9 paquets / 9 arêtes / 3 feuilles pures, 10 invariants, 5 sous-commandes, 118 tests Go (90,4 % / 90,9 %) et RTX 5080 jusqu'à 10B.",
      layout: "split-diagram",
      diagramId: "fibgpu-pipeline",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--gpu">
              <div class="kpi__value">9 / 9 / 3</div>
              <div class="kpi__label">Paquets · arêtes · feuilles pures</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">118 Go</div>
              <div class="kpi__label">10 inv. · 28/28 FM · 90,4 %/90,9 %</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">1,43 s</div>
              <div class="kpi__label">cuda-ntt F(10B) live RTX 5080</div>
            </div>
          </div>

          <div class="card card--gpu">
            <h3 class="card__title"><span>Orchestrateur Go</span> <span class="code-pill">ADR-0001 D1–D13</span></h3>
            <ul class="bullet-list">
              <li><strong>Bijection &amp; feuilles pures :</strong> 9 paquets / 9 arêtes (<span class="code-pill">arch_test.go</span>)&nbsp;; feuilles <span class="code-pill">fibc</span>, <span class="code-pill">oracle</span>, <span class="code-pill">colab</span>.</li>
              <li><strong>5 sous-commandes :</strong> <span class="code-pill">run</span>, <span class="code-pill">list</span> (streaming <span class="code-pill">FIBC</span> v1 / <span class="code-pill">sci</span>), <span class="code-pill">verify</span>, <span class="code-pill">bench</span>, <span class="code-pill">colab</span>.</li>
              <li><strong>10 invariants &amp; discipline :</strong> <span class="code-pill">ZeroThirdPartyDeps</span>, <span class="code-pill">MonorepoIsolation</span>, <span class="code-pill">NoLegacyFlintTypes</span>, <span class="code-pill">NoBase10Residuals</span>&nbsp;; TPU exclus (<span class="code-pill">D12</span>).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title">3 moteurs natifs vérifiés en WSL2 (RTX 5080 16 Gio)</h3>
            <ul class="bullet-list">
              <li><strong><span class="code-pill">cpu-flint</span> :</strong> C17 AVX2, FLINT 3.6.0 / GMP 6.3.0 / MPFR 4.2.2 statiques → <strong>10B en 9,38 s</strong> wall (6,70 s calc).</li>
              <li><strong><span class="code-pill">cuda-cufft</span> :</strong> CUDA 13.0 FP64 R2C (<span class="code-pill">maxROE &lt; 0,40</span>) → <strong>1B en 625,5 ms</strong>, <strong>A100 10B 781 ms</strong>, garde VRAM <span class="code-pill">exit 4</span> à 10B sur 16 Gio.</li>
              <li><strong><span class="code-pill">cuda-ntt</span> :</strong> déterministe <strong>2×64b</strong> + <strong>radix-3</strong> + CRT <span class="code-pill">uint128</span> + CUB → <strong>10B en 1,43 s</strong> wall (963 ms calc, 141 MiB RAM)&nbsp;; cible ≤ <strong>2,227×10¹¹</strong> (G4 96 Go).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibGPU associe un orchestrateur Go zéro dépendance (9 paquets / 9 arêtes / 3 feuilles pures, 10 invariants, 5 commandes, 118 tests Go + TestMain, 90,4 % Win / 90,9 % WSL, 28/28 FM) à trois moteurs natifs compilés et vérifiés sous WSL2 sur RTX 5080 Laptop 16 Gio. " +
        "À 10B à 0 CU, cuda-ntt termine en 963 ms compute / 1,43 s wall avec seulement 141 MiB de RAM hôte; cpu-flint boucle 10B en 6,70 s compute / 9,38 s wall; cuda-cufft valide 1B en 625,5 ms localement, atteint 781 ms à 10B sur A100 Colab (FP64 natif 1:2) et déclenche son garde-fou VRAM exit 4 sur 16 Gio.",
      sources: [
        { label: "Approche 3 — FibGPU", href: "approche-3-fibgpu.md" }
      ]
    },

    {
      id: "fibgpu-protocole-etat",
      section: "Approche 3 · FibGPU",
      kicker: "Protocole v2, topologie & Colab durci",
      accent: "gpu",
      title: "Format FIBC v1, preuve JSONL v2 < 2 Ko et Colab durci (3941b4e)",
      subtitle:
        "Certification cryptographique sans transfert de masse, pont FibCPU binaire et 28/28 scénarios FM validés.",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="grid-3">
            <div class="card card--gpu">
              <h3 class="card__title"><span>Format binaire &amp; zstd</span> <span class="code-pill">"FIBC" v1</span></h3>
              <ul class="bullet-list">
                <li><strong>En-tête 24 o LE :</strong> <span class="code-pill">"FIBC"</span>, <span class="code-pill">version=1</span>, <span class="code-pill">n</span>, <span class="code-pill">bitlen</span> + L limbs <span class="code-pill">uint64_le</span> (<span class="code-pill">24 + 8L</span> o).</li>
                <li><strong>Intégrité &amp; zstd :</strong> SHA-256 sur flux brut&nbsp;; <span class="code-pill">--zstd</span> RFC 8878 + xxHash64 (<span class="code-pill">zstd -dc</span> ou repli <span class="code-pill">fib_flint</span>).</li>
                <li><strong>Zéro base 10 :</strong> <span class="code-pill">--export-dec</span> supprimé&nbsp;; export atomique post-<span class="code-pill">PROOF</span>&nbsp;; <span class="code-pill">list</span> multi-trames.</li>
              </ul>
            </div>

            <div class="card card--gpu">
              <h3 class="card__title"><span>Protocole JSONL v2</span> <span class="code-pill">&lt; 2 Ko</span></h3>
              <ul class="bullet-list">
                <li><strong>3 lignes ≤ 2&nbsp;048 o :</strong> <span class="code-pill">COMMIT</span> (<span class="code-pill">sha256</span>, <span class="code-pill">bitlen</span>, <span class="code-pill">sci</span>, <span class="code-pill">max_roe</span>) → <span class="code-pill">CHALLENGE</span> → <span class="code-pill">PROOF</span> (<span class="code-pill">schema_version=2</span>).</li>
                <li><strong>8 premiers aléatoires :</strong> dans <span class="code-pill">[2⁶², 2⁶³)</span> hors <strong>36 <span class="code-pill">FORBIDDEN_PRIMES</span></strong>&nbsp;; 16 résidus + <span class="code-pill">Cassini</span> + <span class="code-pill">doubling</span>.</li>
                <li><strong>Garantie &amp; pont :</strong> <strong>P_miss ≤ 1,60×10⁻⁷²</strong> à 10¹⁰ + pont <span class="code-pill">FibCPU</span> <span class="code-pill">-format bin -q</span> (SHA-256 ≤ 10⁸).</li>
              </ul>
            </div>

            <div class="card card--gpu">
              <h3 class="card__title">Local (0 CU) vs Colab opt-in</h3>
              <ul class="bullet-list">
                <li><strong>Par défaut local :</strong> <span class="code-pill">--target local</span> à <strong>0 CU</strong> (WSL2 natif <span class="code-pill">build/fibgpu</span> + <span class="code-pill">fib_flint</span> + <span class="code-pill">fib_cuda</span>).</li>
                <li><strong>Colab durci (<span class="code-pill">3941b4e</span>) :</strong> <span class="code-pill">A100/L4/T4</span> (2,53 CU, 0 orphelin), <span class="code-pill">--auth=adc</span>, <span class="code-pill">wslpath -u</span>, <span class="code-pill">classifyExitZeroStderrAuth</span>, <span class="code-pill">colab-mcp</span>, <span class="code-pill">SessionGuard</span>.</li>
                <li><strong>Portes &amp; codes :</strong> <span class="code-pill">check.ps1</span> + <span class="code-pill">check-wsl.sh</span> (<strong>28/28</strong> <span class="code-pill">FM-01..28</span>), 118 tests Go, codes <span class="code-pill">0/2/3/4/5</span>.</li>
              </ul>
            </div>
          </div>

          <div class="callout callout--info">
            <strong>Périmètre vérifié vs capacité cible :</strong>
            Les 3 moteurs <span class="code-pill">FibGPU</span> sont <strong>verts en live</strong> jusqu'à <strong>10B</strong> (RTX 5080 &amp; Colab A100/L4/T4). La zone <strong>&gt; 10B → 2,227×10¹¹</strong> reste une capacité cible matérielle GPU 96 Go propre à <span class="code-pill">cuda-ntt</span> 2×64b, tandis que <strong>100B local 0 CU</strong> est désormais certifié par <span class="code-pill">FibCPUGPU</span> et <span class="code-pill">FibCPU</span>.
          </div>
        </div>
      `,
      notes:
        "Le protocole JSONL v2 (protocol_version = 2, schema_version = 2) maintient un échange inférieur à 2 Ko sur 3 lignes (COMMIT, CHALLENGE, PROOF) avec 8 nombres premiers tirés hors 36 FORBIDDEN_PRIMES (P_miss <= 1,60e-72 à 10B) et pont SHA-256 binaire vers FibCPU pour N <= 10^8. " +
        "Le durcissement Colab 3941b4e a fiabilisé la passerelle WSL (wslpath -u --config), la détection classifyExitZeroStderrAuth, check-colab-smoke.sh et colab-mcp pour 28/28 scénarios FM vérifiés (campagne A100/L4/T4 à 2,53 CU, 0 orphelin). " +
        "Alors que la cible 2,227×10^11 de FibGPU cuda-ntt 2×64b attend un GPU 96 Go, le jalon 100B local à 0 CU est désormais atteint par l'Approche 4 FibCPUGPU et par FibCPU ADR-0017.",
      sources: [
        { label: "Approche 3 — FibGPU", href: "approche-3-fibgpu.md" }
      ]
    },

    {
      id: "fibcpugpu-architecture",
      section: "Approche 4 · FibCPUGPU",
      kicker: "Approche 4 · Orchestrateur Go 0-dep & IPC JSONL v3",
      accent: "hybrid",
      title: "FibCPUGPU : 11 paquets, 12 arêtes, 5 feuilles pures et IPC v3",
      subtitle:
        "Orchestrateur Go 0 dépendance (9 commandes, 12 invariants, 32/32 FM) pilotant des workers C++20/CUDA autonomes (0 GMP/Zstd/cuFFT) jusqu'à 100B.",
      layout: "split-diagram",
      diagramId: "fibcpugpu-pipeline",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">11 / 12 / 5</div>
              <div class="kpi__label">Paquets · arêtes · feuilles pures</div>
            </div>
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">12 / 12</div>
              <div class="kpi__label">Invariants · 9 cmd · 32/32 FM</div>
            </div>
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">91,1 %</div>
              <div class="kpi__label">Couv. Win / 90,7 % WSL · 126 tests</div>
            </div>
          </div>

          <div class="card card--hybrid">
            <h3 class="card__title"><span>Orchestrateur Go 0-dep</span> <span class="code-pill">ADR-0001 (52 GM-*)</span></h3>
            <ul class="bullet-list">
              <li><strong>Bijection &amp; volume :</strong> <strong>58</strong> <span class="code-pill">.go</span> prod / <strong>29</strong> <span class="code-pill">*_test.go</span>, <strong>126</strong> <span class="code-pill">Test*</span>, <strong>7</strong> <span class="code-pill">Benchmark*</span>, <strong>4</strong> <span class="code-pill">Fuzz*</span> (10,7M exéc.), <strong>18</strong> headers <span class="code-pill">engines/common/*.hpp</span>.</li>
              <li><strong>5 feuilles pures :</strong> <span class="code-pill">colab</span>, <span class="code-pill">dag</span>, <span class="code-pill">fibc</span> (<strong>96,9 %</strong> Win / <strong>95,4 %</strong> WSL), <span class="code-pill">oracle</span> et <span class="code-pill">sysinfo</span>.</li>
              <li><strong>9 sous-commandes :</strong> <span class="code-pill">calc</span>, <span class="code-pill">list</span>, <span class="code-pill">range</span>, <span class="code-pill">stride</span>, <span class="code-pill">stream</span>, <span class="code-pill">verify</span>, <span class="code-pill">bench</span>, <span class="code-pill">doctor</span>, <span class="code-pill">colab</span> (JSON <span class="code-pill">schema_version=1</span>).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title"><span>IPC JSONL v3 &amp; sûreté</span> <span class="code-pill">protocol_version = 3</span></h3>
            <ul class="bullet-list">
              <li><strong>Échange &lt; 2 Ko :</strong> <span class="code-pill">INIT → COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM → DONE</span>, Mode A (<span class="code-pill">stdout</span>) / Mode B (<span class="code-pill">--ipc-out</span>), renommage atomique post-<span class="code-pill">DONE</span>.</li>
              <li><strong>Preuve renforcée :</strong> 8 premiers hors <strong>39 <span class="code-pill">FORBIDDEN_PRIMES</span></strong> (<strong>P_miss ≤ 1,60×10⁻⁶⁴</strong> à 100B), sentinelle GPU <span class="code-pill">k_check_tail_zero</span> (<span class="code-pill">exit 3</span>) et garde disque Θ(N²)/<span class="code-pill">FAT32</span>.</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "L'Approche 4 FibCPUGPU franchit le cap des 100 milliards (13,9716 Go exacts) localement à 0 CU tout en ajoutant le Milestone DAG, le streaming 0..100B et l'orchestration opt-in J5 à 4 piliers. " +
        "Son orchestrateur Go zéro dépendance (58 .go prod / 29 *_test.go, 126 Test*, 7 Benchmark*, 4 Fuzz*, couverture 91,1 % Win / 90,7 % WSL) est verrouillé en bijection à 11 paquets, 12 arêtes et 5 feuilles pures (colab, dag, fibc, oracle, sysinfo), avec 12/12 invariants mécanisés et 32/32 scénarios FM sur binaire compilé. " +
        "Les workers natifs C++20/CUDA (18 en-têtes engines/common/*.hpp, zéro lien GMP/Zstd/cuFFT) communiquent en IPC JSONL v3 < 2 Ko (Mode A / Mode B --ipc-out) avec 39 FORBIDDEN_PRIMES et sentinelle GPU k_check_tail_zero.",
      sources: [
        { label: "Approche 4 — FibCPUGPU", href: "approche-4-fibcpugpu.md" }
      ]
    },

    {
      id: "fibcpugpu-moteurs-mesures",
      section: "Approche 4 · FibCPUGPU",
      kicker: "Piste 2, internal/fibc, DAG, stream 0..100B & J5",
      accent: "hybrid",
      title: "Piste 2 (100B en 18,55 s), internal/fibc, DAG, stream et J5 Colab",
      subtitle:
        "NTT 3×64b 0 spill PTX, C(0-compact) 0→25B, MADV_HUGEPAGE, spill-odirect 20,74 Gio, streaming GDDR7 819 Go/s et J5 4 piliers (0,19 CU).",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">1,092 s</div>
              <div class="kpi__label">F(10B) WSL2 (4,76×) · 506 ms calc</div>
            </div>
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">8,243 s</div>
              <div class="kpi__label">F(50B) WSL2 (2,99×) · C(i)-2buf</div>
            </div>
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">18,55 s</div>
              <div class="kpi__label">F(100B) Win / 18,78 s WSL (3,41×/3,56×)</div>
            </div>
            <div class="kpi kpi--hybrid">
              <div class="kpi__value">19,89 s</div>
              <div class="kpi__label">Milestone DAG {1B..100B} Win (3,17×)</div>
            </div>
          </div>

          <div class="grid-3">
            <div class="card card--hybrid">
              <h3 class="card__title"><span>Moteurs</span> <span class="code-pill">C2 &amp; C3 Piste 2</span></h3>
              <ul class="bullet-list">
                <li><strong><span class="code-pill">C2</span> CPU NTT :</strong> Montgomery 64b (<strong>0 DIVQ</strong>), <span class="code-pill">parallelSteal</span>, 0 <span class="code-pill">zmm</span>, <span class="code-pill">L1-Tiled</span> 4 567 t/s.</li>
                <li><strong><span class="code-pill">C3</span> CUDA 3×64b :</strong> <strong>152,55 G-pap/s</strong>, <strong>0 spill PTX</strong> (<span class="code-pill">sm_75..sm_120</span>), <span class="code-pill">C(0-compact)</span> 100 % VRAM (<strong>0→25B</strong>), <span class="code-pill">C(i)</span> prioritaire devant <span class="code-pill">C(ii-b)</span>.</li>
                <li><strong>RAM &amp; repli :</strong> <span class="code-pill">Pipeline3Stage</span> <span class="code-pill">cap_words=2*L+8</span> + <span class="code-pill">MADV_HUGEPAGE</span>&nbsp;; <span class="code-pill">--spill on</span> <strong>38,28 s</strong> (<strong>20,74 Gio</strong>)&nbsp;; <span class="code-pill">C(iii)</span> Bailey (≤ 2,20 GiB).</li>
              </ul>
            </div>

            <div class="card card--emerald">
              <h3 class="card__title"><span>Feuille pure</span> <span class="code-pill">internal/fibc</span></h3>
              <ul class="bullet-list">
                <li><strong>3 codecs v1 streaming :</strong> <span class="code-pill">"FIBC"</span> (Möller–Granlund, 3 833 Mo/s), <span class="code-pill">"FIBS"</span> (blocs 64t + SHA-256, 3 286 Mo/s), <span class="code-pill">"FIBM"</span> (bijection/<span class="code-pill">crt2x32</span>, 3 621 Mo/s).</li>
                <li><strong><span class="code-pill">sci</span> O(1) &amp; <span class="code-pill">zstd</span> :</strong> tables 2 048 bits (3,41 µs à 100B), subprocess <span class="code-pill">zstd</span> sans shell (repli WSL borné 16, priorité <span class="code-pill">EPIPE</span>).</li>
                <li><strong>Preuve :</strong> couv. <strong>96,9 %</strong> Win / <strong>95,4 %</strong> WSL2, <strong>10,7M</strong> exéc. fuzz (0 échec).</li>
              </ul>
            </div>

            <div class="card card--gpu">
              <h3 class="card__title"><span>C4 DAG, C5 stream &amp;</span> <span class="code-pill">J5 Colab</span></h3>
              <ul class="bullet-list">
                <li><strong><span class="code-pill">C4</span> Milestone DAG :</strong> <strong>29 nœuds</strong>, <span class="code-pill">-35,1 %</span> NTT, <strong>19,89 s</strong> Win (<strong>3,17×</strong>) / 24,49 s WSL2 (<span class="code-pill">13,97 Go</span>).</li>
                <li><strong><span class="code-pill">C5</span> Stream 0..100B :</strong> GDDR7 <strong>819,31 Go/s</strong>, digest 3-hash <strong>372,7 ms</strong> (<span class="code-pill">2⁶⁴</span>), <strong>1,44 s</strong> (<span class="code-pill">P=7</span>), <strong>2,64 s</strong> (<span class="code-pill">P=34</span>, <span class="code-pill">bf512=0</span>).</li>
                <li><strong><span class="code-pill">J5</span> Colab 4 piliers :</strong> opt-in <span class="code-pill">--target colab|hybrid</span>, <span class="code-pill">ClusterGuard</span>, <strong>0,19 CU ≤ 0,33 CU</strong>, 0 fuite, 0 TPU.</li>
              </ul>
            </div>
          </div>
        </div>
      `,
      notes:
        "La campagne Piste 2 propulse FibCPUGPU en tête sur toute la plage 1B..100B localement à 0 CU : 10B en 1,092 s WSL2 (4,76× plus rapide), 50B en 8,243 s (2,99×) et 100B en 18,55 s Win / 18,78 s WSL2 (3,41×/3,56×), ou 38,28 s sous --spill on (20,74 Gio RAM). " +
        "Les quatre leviers clés sont C(0-compact) 100 % VRAM de 0 à 25B, la priorité C(i) devant C(ii-b), le correctif Pipeline3Stage cap_words=2*L+8 avec MADV_HUGEPAGE, et 0 spill de registres PTX de sm_75 à sm_120 (152,55 G-papillons/s), avec repli C(iii) Bailey sous 2,20 GiB VRAM. " +
        "En parallèle, la feuille pure internal/fibc atteint 96,9 % / 95,4 % de couverture et 10,7M d'exécutions fuzz (FIBC/FIBS/FIBM v1, sci O(1), zstd sans shell), le Milestone DAG boucle {1B,10B,50B,100B} en 19,89 s Win (3,17×), le streaming 0..100B sature la GDDR7 à 819,31 Go/s, et la campagne J5 Colab 4 piliers consomme 0,19 CU <= 0,33 CU sans aucune fuite.",
      sources: [
        { label: "Approche 4 — FibCPUGPU", href: "approche-4-fibcpugpu.md" }
      ]
    },

    {
      id: "cockpit-atlas",
      section: "Web Cockpit & Atlas",
      kicker: "Poste de pilotage local & documentation interactive",
      accent: "emerald",
      title: "Web Cockpit (Black Dark Blueprint) et Atlas interactif (11 artefacts)",
      subtitle:
        "Serveur local Go 1.26 + SPA React 19 sur 127.0.0.1:8765 (0 CU) pilotant les 4 laboratoires et servant 11 artefacts Atlas hors ligne.",
      layout: "split-diagram",
      diagramId: "cockpit-arch",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi">
              <div class="kpi__value">47 + 2</div>
              <div class="kpi__label">REST + SSE (52 HTTP) · 21 paq. Go</div>
            </div>
            <div class="kpi">
              <div class="kpi__value">7 / 13</div>
              <div class="kpi__label">Vues (5 Experts) · 18 comp. · 0 style={{</div>
            </div>
            <div class="kpi">
              <div class="kpi__value">125 + 11</div>
              <div class="kpi__label">22 suites Vitest + 4 specs E2E</div>
            </div>
          </div>

          <div class="card card--emerald">
            <h3 class="card__title"><span>Backend Go durci</span> <span class="code-pill">cockpit/ (183 Test*)</span></h3>
            <ul class="bullet-list">
              <li><strong>API &amp; SSE :</strong> 47 REST + 2 SSE = <strong>52 HTTP</strong> (dont 5 routes <span class="code-pill">/api/v1/fibcpugpu/*</span>), 16 SSE, 22 <span class="code-pill">ErrorCode</span> / 16 <span class="code-pill">ErrorActionID</span>.</li>
              <li><strong>Sécurité &amp; 6 invariants AST :</strong> <span class="code-pill">127.0.0.1</span>, <span class="code-pill">X-Cockpit-Token</span>, CSP <span class="code-pill">style-src 'self'</span>, <span class="code-pill">os.Root</span> (hors <span class="code-pill">presentation.html</span>), <strong><span class="code-pill">NoHybridFlagOutsideColab</span></strong>, 0 shell, <strong>0 CU défaut</strong>.</li>
              <li><strong>Stockage &amp; boîte noire :</strong> <span class="code-pill">JSONLStore .bak</span> + <span class="code-pill">SQLite</span> WAL, <span class="code-pill">NoNeighborInternalImports</span> (4 labs).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title"><span>Frontend MWG &amp; Atlas</span> <span class="code-pill">11 artefacts</span></h3>
            <ul class="bullet-list">
              <li><strong>Design system :</strong> 7 <span class="code-pill">@layer</span> CSS, WCAG AA/AAA/1.4.11 + <span class="code-pill">high-contrast</span>, <strong>21 fichiers <span class="code-pill">views/</span></strong> (<strong>5 Experts</strong> dont <span class="code-pill">FibCPUGPU</span>), <strong>18 composants <span class="code-pill">.tsx</span></strong>.</li>
              <li><strong>Atlas 100 % hors ligne :</strong> <strong>5 diagrammes Archify</strong> (213 citations) + <strong>6 diagnostics Code Analysis</strong> (382 fichiers, 73 modules, 170 arêtes, 243 constats) = <strong>11 artefacts HTML</strong> (incluant <span class="code-pill">analysis-fibcpugpu-go.html</span>, 0 erreur, 0 cycle runtime, rév. <span class="code-pill">f9316d91</span>, <span class="code-pill">fibonacci:theme-sync</span>).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "Le Web Cockpit (cockpit/) embarque la SPA React 19 + Vite 6 (-tags embed_ui) dans un binaire Go 1.26 autonome sur 127.0.0.1:8765 à 0 CU par défaut. " +
        "Le backend Go (21 paquets, 183 Test*, 6 invariants AST incluant NoHybridFlagOutsideColab et NoNeighborInternalImports sur les 4 laboratoires) expose 52 routes HTTP (47 REST dont 5 /api/v1/fibcpugpu/* + 2 SSE + 2 /architecture-docs* sous os.Root + SPA), 16 événements SSE et 22 ErrorCode / 16 ErrorActionID. " +
        "Le frontend conforme AGENTS.md (7 @layer CSS, WCAG AA/AAA/1.4.11, 0 prop style inline JSX) regroupe 7/13 vues (5 onglets Experts dont FibCPUGPU), 21 fichiers views/, 18 composants .tsx, 22 suites / 125 tests Vitest et 4 specs / 11 tests Playwright E2E. " +
        "L'Atlas interactif hors ligne (révision f9316d91, 2026-12-15) compte désormais 5 diagrammes Archify (213 citations vérifiées) + 6 diagnostics Code Analysis (382 fichiers analysés, 73 modules, 170 arêtes, 243 constats) = 11 artefacts HTML incluant analysis-fibcpugpu-go.html, 0 erreur et 0 cycle d'import runtime.",
      sources: [
        { label: "Web Cockpit (../cockpit/README.md)", href: "../cockpit/README.md" },
        { label: "Atlas interactif", href: "atlas/index.html" }
      ]
    },

    {
      id: "comparaison-perf-verif",
      section: "Analyse comparative",
      kicker: "Suite consolidée tests/ · Parité SHA-256 64/64 (1M..100B, 0 CU)",
      accent: "neutral",
      title: "Mesures consolidées sur hôte unique et parité SHA-256 (1M → 100B)",
      subtitle:
        "Suite Go autonome tests/ (13 cibles + verify, 30 tests, 0 CU) et campagne Piste C / Piste 2 sur Core Ultra 9 275HX + RTX 5080.",
      layout: "diagram-focus",
      diagramId: "perf-overview",
      html: `
        <div class="stack">
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>Échelle</th>
                  <th>Bitlen</th>
                  <th>SHA-256[:12]</th>
                  <th>sci (P=7)</th>
                  <th>Repères vérifiés en direct sur même hôte (0 CU)</th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <th scope="row">1M / 10M</th>
                  <td>694k / 6,94M</td>
                  <td><span class="code-pill">465629b3</span> · <span class="code-pill">eecaad08</span></td>
                  <td><span class="code-pill">1.953e+208987</span></td>
                  <td><strong>13 cibles</strong> : 1M <span class="code-pill">poly:go</span> <strong>10,5 ms</strong> · 10M <span class="code-pill">fibcpu</span> <strong>27,7 ms</strong> · <span class="code-pill">poly:py</span> 733 ms</td>
                </tr>
                <tr>
                  <th scope="row">100M / 1B</th>
                  <td>69,4M / 694M</td>
                  <td><span class="code-pill">db66424f</span> · <span class="code-pill">c084099b</span></td>
                  <td><span class="code-pill">7.952e+208987639</span></td>
                  <td>100M <span class="code-pill">fibcpu</span> <strong>69 ms</strong> calc · 1B <span class="code-pill">fibcpugpu:cuda</span> <strong>345,5 ms</strong> (<span class="code-pill">61,6 ms</span> calc) · <span class="code-pill">cuda-ntt</span> 477 ms</td>
                </tr>
                <tr>
                  <th scope="row">10B</th>
                  <td>6&nbsp;942&nbsp;419&nbsp;136</td>
                  <td><span class="code-pill">725499faec5b</span></td>
                  <td><span class="code-pill">1.413521e+2089876402</span></td>
                  <td><span class="code-pill">fibcpugpu</span> <strong>1,092 s</strong> (4,76×) · <span class="code-pill">cuda-ntt</span> 1,43 s · <span class="code-pill">fibcpu</span> <strong>8,13 s</strong> Win / 8,78 s WSL · <span class="code-pill">flint</span> 9,38 s · <span class="code-pill">rust/go</span> 19,2 / 21,9 s</td>
                </tr>
                <tr>
                  <th scope="row">50B</th>
                  <td>34&nbsp;712&nbsp;095&nbsp;681</td>
                  <td><span class="code-pill">684aaf382834</span></td>
                  <td><span class="code-pill">1.410755e+10449382012</span></td>
                  <td><strong>Parité 64/64</strong> : <span class="code-pill">fibcpugpu:cuda</span> <strong>8,243 s</strong> WSL (2,99×) · <span class="code-pill">fibcpu:fast</span> <strong>58,36 s</strong> WSL / 62,78 s Win</td>
                </tr>
                <tr>
                  <th scope="row">100B</th>
                  <td>69&nbsp;424&nbsp;191&nbsp;362</td>
                  <td><span class="code-pill">a958718e6c54</span></td>
                  <td><span class="code-pill">4.450291e+20898764024</span></td>
                  <td><strong>Parité 64/64 (13,97 Go)</strong> : <span class="code-pill">fibcpugpu</span> <strong>18,55 s</strong> Win / <strong>18,78 s</strong> WSL (38,28 s <span class="code-pill">--spill</span>) · <span class="code-pill">fibcpu</span> <strong>1m 59,78 s</strong> Direct / <strong>2m 35,72 s</strong> Compact</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="callout callout--info">
            <strong>Suite consolidée (<span class="code-pill">tests/</span>, 0 dép., 0 CU) :</strong> 4 paquets, <strong>30 tests top-level</strong>, <strong>13 cibles + <span class="code-pill">verify</span></strong>, garde <span class="code-pill">ErrColabForbidden</span>, paliers <span class="code-pill">standard</span>, <span class="code-pill">high</span>, <span class="code-pill">extreme</span> (10B) et <strong><span class="code-pill">ultra</span></strong> (50B/100B preuve &lt; 2 Ko + <span class="code-pill">stream 0..1B</span>).
          </div>
        </div>
      `,
      notes:
        "Toutes les cibles sont mesurées sur la même station locale (Core Ultra 9 275HX 24T + RTX 5080 Laptop 16 Gio, 0 CU, 0 swap) avec parité SHA-256 64/64 exacte jusqu'à F(100B). " +
        "Les quatre régimes apparaissent nettement : démarrage process à 1M (poly:go 10,5 ms), CPU Go/AVX2 à 10M–100M (fibcpu 27,7 ms et 69 ms calc), domination GPU CUDA dès 1B–10B où FibCPUGPU passe en tête grâce à C(0-compact) (345,5 ms à 1B et 1,092 s à 10B devant FibGPU cuda-ntt à 1,43 s), et enfin 50B–100B local 0 CU certifié par deux moteurs indépendants : FibCPUGPU CUDA (8,243 s à 50B, 18,55 s Win / 18,78 s WSL2 à 100B) et FibCPU Go pur ADR-0017 (58,36 s à 50B, 1m 59,78 s Direct / 2m 35,72 s Compact 28,32 Gio à 100B). " +
        "La suite tests/ (13 cibles + verify, 30 tests top-level) couvre les 4 paliers standard, high, extreme et ultra.",
      sources: [
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" },
        { label: "Suite consolidée (../tests/README.md)", href: "../tests/README.md" }
      ]
    },

    {
      id: "synergies-limites",
      section: "Analyse comparative",
      kicker: "Bilan transversal du monorepo",
      accent: "neutral",
      title: "Convergences livrées, divergences assumées, synergies et limites",
      subtitle:
        "Ce qui est unifié entre les quatre laboratoires, les compromis assumés et les prochains chantiers prioritaires.",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="grid-2">
          <div class="card card--emerald">
            <div class="card__meta"><span class="badge badge--ok">Convergences livrées</span></div>
            <h3 class="card__title">Format binaire, 100B &amp; gardes</h3>
            <ul class="bullet-list">
              <li><strong>100 % binaire :</strong> <span class="code-pill">"FIBC"</span> v1 + <span class="code-pill">sci</span> O(1) partout (0 base 10), étendus par <span class="code-pill">"FIBS"</span>/<span class="code-pill">"FIBM"</span> v1 dans <span class="code-pill">FibCPUGPU/internal/fibc</span>.</li>
              <li><strong>Parité 100B (0 CU) :</strong> <span class="code-pill">FibCPUGPU</span> (18,55 s) et <span class="code-pill">FibCPU</span> (1m 59,8 s) certifient le même SHA-256 <span class="code-pill">a958718e6c54</span>.</li>
              <li><strong>Gardes mécaniques :</strong> <span class="code-pill">arch_test.go</span> (48 / 9 / 12 arêtes), 10 + 12 inv., 6 inv. AST <span class="code-pill">cockpit/</span>, 25 ADR.</li>
            </ul>
          </div>

          <div class="card">
            <div class="card__meta"><span class="badge badge--cpu">Divergences assumées</span></div>
            <h3 class="card__title">Codes de sortie &amp; dépendances</h3>
            <ul class="bullet-list">
              <li><strong>Codes de sortie :</strong> seuls <span class="code-pill">0</span> et <span class="code-pill">3</span> concordent partout&nbsp;; <span class="code-pill">2</span> = timeout (<span class="code-pill">FibCPU</span>) vs usage (<span class="code-pill">Poly/GPU/CPUGPU</span>), signaux <span class="code-pill">130</span> vs <span class="code-pill">5</span>.</li>
              <li><strong>Parallélisme :</strong> 3 niveaux Go (<span class="code-pill">FibCPU</span>), NTT stdlib sauf Py <span class="code-pill">int</span> (<span class="code-pill">Poly</span>), AVX2/CUDA 2×64b (<span class="code-pill">GPU</span>), 3×64b + DAG + stream + 4 piliers (<span class="code-pill">CPUGPU</span>).</li>
              <li><strong>Dépendances :</strong> ciblées (<span class="code-pill">FibCPU</span>), 0 runtime Go/TS/Py (<span class="code-pill">Poly</span>), 0 Go + FLINT (<span class="code-pill">GPU</span>), 0 Go &amp; 0 GMP/Zstd/cuFFT (<span class="code-pill">CPUGPU</span>).</li>
            </ul>
          </div>

          <div class="card card--hybrid">
            <div class="card__meta"><span class="badge badge--hybrid">Synergies actives</span></div>
            <h3 class="card__title">Ponts, suite ultra, Cockpit &amp; Atlas</h3>
            <ul class="bullet-list">
              <li><strong>Ponts lecture seule :</strong> <span class="code-pill">FibGPU</span> &amp; <span class="code-pill">FibCPUGPU → FibCPU</span> (<span class="code-pill">-format bin -q</span> SHA-256 ≤ 10⁸ + 26 goldens + 6 <span class="code-pill">.fibc</span>).</li>
              <li><strong>Validation &amp; pilotage 0 CU :</strong> <span class="code-pill">tests/</span> (13 cibles, 30 tests, <span class="code-pill">ultra</span>), <strong>Web Cockpit</strong> (21 paq., 47 REST + 2 SSE, 5 Experts) &amp; <strong>Atlas</strong> (<strong>11 artefacts</strong> dont <span class="code-pill">analysis-fibcpugpu-go.html</span>).</li>
              <li><strong>Transferts internes :</strong> <span class="code-pill">REV-14</span> &amp; <span class="code-pill">parallelSteal</span> portés entre <span class="code-pill">FibCPU</span> et <span class="code-pill">FibCPUGPU</span>.</li>
            </ul>
          </div>

          <div class="card">
            <div class="card__meta"><span class="badge badge--warn">Limites &amp; prochains chantiers</span></div>
            <h3 class="card__title">Compromis &amp; dette résiduelle</h3>
            <ul class="bullet-list">
              <li><strong>CI racine &amp; Python :</strong> pas de workflow <span class="code-pill">.github/workflows/</span> racine&nbsp;; <span class="code-pill">poly:py</span> cantonné à ≤ 10M (pas de <span class="code-pill">ruff</span>/<span class="code-pill">mypy</span>).</li>
              <li><strong>Coûts assumés :</strong> duplication ×4 + 77 <span class="code-pill">PERF-*</span> (<span class="code-pill">Poly</span>)&nbsp;; <span class="code-pill">go:linkname</span> (<span class="code-pill">FibCPU</span>, repli <span class="code-pill">-tags purego</span>)&nbsp;; <span class="code-pill">cpu-c2</span> en retrait face à <span class="code-pill">FibCPU</span>.</li>
              <li><strong>Spécificités GPU :</strong> <span class="code-pill">fibgpu list --engine cuda-cufft</span> omet <span class="code-pill">--allow-slow-fp64</span>&nbsp;; cible <span class="code-pill">FibGPU</span> G4 96 Go non mesurée.</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "Les quatre chantiers structurants sont désormais livrés : convergence 100 % binaire FIBC v1 + sci O(1), certification locale 100B à 0 CU en parité 64/64 entre FibCPUGPU CUDA et FibCPU ADR-0017, intégration complète dans tests/ (13 cibles, palier ultra) et Web Cockpit (5e onglet Experts FibCPUGPU, 6 invariants AST), ainsi que l'ajout du 6e diagnostic analysis-fibcpugpu-go.html portant l'Atlas hors ligne à 11 artefacts. " +
        "La prochaine amélioration la plus rentable reste l'ajout d'un workflow CI GitHub Actions racine 0 CU exécutant les portes des 4 laboratoires, tests/ et cockpit/.",
      sources: [
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" },
        { label: "Vue d'ensemble (README.md)", href: "README.md" }
      ]
    },

    {
      id: "guide-decision",
      section: "Décision",
      kicker: "Guide opérationnel interactif (4 approches)",
      accent: "neutral",
      title: "Quelle approche choisir selon votre objectif ?",
      subtitle:
        "Sélectionnez l'une des quatre approches pour afficher les cas d'usage, la commande vérifiée et les compromis.",
      layout: "decision",
      diagramId: "decision-flow",
      html: `
        <div class="decision-picker">
          <button type="button" class="decision-btn" data-target="cpu" aria-pressed="true">1 · FibCPU</button>
          <button type="button" class="decision-btn" data-target="poly" aria-pressed="false">2 · FibPolyglotte</button>
          <button type="button" class="decision-btn" data-target="gpu" aria-pressed="false">3 · FibGPU</button>
          <button type="button" class="decision-btn" data-target="hybrid" aria-pressed="false">4 · FibCPUGPU</button>

          <div class="decision-panel" data-panel="cpu">
            <div class="card__meta"><span class="badge badge--cpu">FibCPU / FibCalc</span> <span class="badge badge--ok">Vert · 100B Go pur (1m 59,8 s)</span></div>
            <h3 class="card__title">Calcul CPU Go autonome jusqu'à 100B sans GPU, TUI et Clean Arch.</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> binaire Go pur (<span class="code-pill">0 unsafe</span>), 10B en <strong>8,13 s</strong> (<span class="code-pill">gc=0</span>), 50B en <strong>58,36 s</strong>, 100B en <strong>1m 59,78 s</strong> Direct / <strong>2m 35,72 s</strong> Compact (28,32 Gio), TUI Bubble Tea, 23 paq. / 48 arêtes, 17 ADR.</li>
              <li><strong>Compromis :</strong> ~6,4× plus lent que <span class="code-pill">FibCPUGPU</span> CUDA à 100B&nbsp;; 28–40 Gio RAM requis à 100B&nbsp;; <span class="code-pill">go:linkname</span> par défaut (<span class="code-pill">-tags purego</span> disponible).</li>
            </ul>
            <pre><code>cd FibCPU
go build -trimpath -pgo=cmd/fibcalc/default.pgo -o fibcalc ./cmd/fibcalc
./fibcalc -n 10000000000 -algo fast -format sci -q</code></pre>
          </div>

          <div class="decision-panel" data-panel="poly" hidden>
            <div class="card__meta"><span class="badge badge--poly">FibPolyglotte / Fib</span> <span class="badge badge--ok">Vert · 549 tests · 10B NTT</span></div>
            <h3 class="card__title">Portabilité polyglotte, contrat FIBC v1 exact et banc A/B</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> comparer Go (21,93 s), Rust (19,23 s), TypeScript et Python sans code partagé, étudier le TDD par contrat (549 tests, <span class="code-pill">oracle.fibc</span>, 77 <span class="code-pill">PERF-*</span>, <span class="code-pill">echelle.ts</span> 10B) et le banc A/B (<span class="code-pill">--contre REF</span>).</li>
              <li><strong>Compromis :</strong> duplication ×4&nbsp;; Python 100 % <span class="code-pill">int</span> natif lent au-delà de <span class="code-pill">10M</span> (ADR-0006)&nbsp;; <span class="code-pill">--list</span> borné à 100&nbsp;000 termes.</li>
            </ul>
            <pre><code>cd FibPolyglotte
npm install &amp;&amp; npm run contract
# Portes : npm run check · npm run bench · npm run differentiel · npm run echelle</code></pre>
          </div>

          <div class="decision-panel" data-panel="gpu" hidden>
            <div class="card__meta"><span class="badge badge--gpu">FibGPU</span> <span class="badge badge--ok">Vert 0 CU · 10B 1,43 s / A100 781 ms</span></div>
            <h3 class="card__title">cuFFT FP64 (A100), FLINT AVX2 ou NTT 2×64b dédié (1B–10B)</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> <span class="code-pill">cuda-cufft</span> FP64 natif sur A100 (<strong>781 ms</strong> à 10B), <span class="code-pill">cuda-ntt</span> 2×64b (<strong>1,43 s</strong> RTX 5080), <span class="code-pill">cpu-flint</span> AVX2 (<strong>9,38 s</strong>), preuve JSONL v2 &lt; 2 Ko, <span class="code-pill">--zstd</span>, Colab durci (<span class="code-pill">3941b4e</span>).</li>
              <li><strong>Compromis :</strong> moteurs natifs Linux/WSL2 (FLINT 3.6 + CUDA 13)&nbsp;; <span class="code-pill">cuda-cufft</span> bloqué VRAM à 10B sur 16 Gio&nbsp;; &gt; 10B requiert G4 96 Go.</li>
            </ul>
            <pre><code># WSL2 (0 CU) : ./FibGPU/build/fibgpu run --engine cuda-ntt --no-fibcpu 10000000000
./FibGPU/build/fibgpu verify --no-fibcpu FibGPU/contracts/fib_94.fibc</code></pre>
          </div>

          <div class="decision-panel" data-panel="hybrid" hidden>
            <div class="card__meta"><span class="badge badge--hybrid">FibCPUGPU</span> <span class="badge badge--ok">Vert 0 CU · 100B en 18,55 s · Piste 2 + J5</span></div>
            <h3 class="card__title">Débit GPU maximal 1B..100B, Milestone DAG, stream 0..100B &amp; 4 piliers</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> référence GPU locale <strong>1B..100B</strong> (10B <strong>1,092 s</strong>, 50B <strong>8,243 s</strong>, 100B <strong>18,55 s</strong> Win / <strong>18,78 s</strong> WSL2, <span class="code-pill">--spill on</span> 20,74 Gio), <strong>Milestone DAG</strong> (<strong>19,89 s</strong>), <strong>stream 0..100B</strong> (GDDR7 819 Go/s), <span class="code-pill">FIBC/FIBS/FIBM</span> v1 et <strong>J5 Colab 4 piliers</strong> (0,19 CU).</li>
              <li><strong>Compromis :</strong> init WSL/CUDA sous 100M&nbsp;; CUDA requiert Linux/WSL2&nbsp;; repli CPU <span class="code-pill">cpu-c2</span> plus lent que <span class="code-pill">FibCPU</span>.</li>
            </ul>
            <pre><code># Local 0 CU : ./FibCPUGPU/build/fibcpugpu calc 100B --engine cuda --spill auto --json
./FibCPUGPU/build/fibcpugpu stream 0..100B --format digest --modulus 2^64 --json</code></pre>
          </div>
        </div>
        <div class="callout callout--info">
          <strong>Pilotage visuel &amp; suite globale (0 CU) :</strong> <span class="code-pill">.\\scripts\\cockpit.ps1</span> (21 paq., 7/13 vues, 5 Experts dont <span class="code-pill">FibCPUGPU</span>, Atlas <strong>11 artefacts</strong>) · <span class="code-pill">.\\scripts\\test-consolidated.ps1 -Tier standard</span> (13 cibles, 30 tests).
        </div>
      `,
      notes:
        "Pour conclure, cette diapositive interactive résume l'arbre de décision actualisé sur les quatre approches du monorepo. " +
        "Choisissez FibCPU pour un binaire Go pur autonome jusqu'à 100B sans GPU (10B en 8,13 s, 100B en 1m 59,78 s Direct ou 28,32 Gio Compact), avec TUI et 17 ADR. " +
        "Choisissez FibPolyglotte pour comparer 4 écosystèmes sans code partagé sous 549 tests de contrat FIBC v1 + --exp et 77 gardes PERF-*. " +
        "Choisissez FibGPU pour explorer cuFFT FP64 natif sur A100 (781 ms à 10B), cpu-flint AVX2 ou cuda-ntt 2×64b avec preuve JSONL v2 < 2 Ko. " +
        "Choisissez FibCPUGPU pour le débit GPU maximal local 0 CU de 1B à 100B (10B en 1,092 s, 50B en 8,243 s, 100B en 18,55 s, --spill on 20,74 Gio), le Milestone DAG (19,89 s), le streaming 0..100B GDDR7 (819 Go/s), les codecs FIBS/FIBM v1 ou l'orchestration opt-in J5 Colab 4 piliers (0,19 CU). " +
        "Enfin, scripts/cockpit.{ps1,sh} et scripts/test-consolidated.{ps1,sh} unifient le pilotage visuel (Atlas 11 artefacts) et la validation croisée 13 cibles à 0 CU.",
      sources: [
        { label: "Analyse comparative et décision", href: "analyse-comparative-et-decision.md" },
        { label: "Web Cockpit", href: "../cockpit/README.md" },
        { label: "Atlas interactif", href: "atlas/index.html" }
      ]
    }
  ];
})();

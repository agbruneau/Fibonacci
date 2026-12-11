(function () {
  "use strict";

  window.FIB_SLIDES = [
    {
      id: "titre",
      section: "Introduction",
      kicker: "Monorepo agbruneau/Fibonacci · Architecture globale",
      accent: "neutral",
      title: "Trois architectures pour calculer exactement F(n)",
      subtitle:
        "Trois laboratoires indépendants convergés sur FIBC v1 + sci O(1), vérifiés en parité SHA-256 jusqu'à F(10B) à 0 CU et pilotés par Web Cockpit + Atlas.",
      layout: "hero",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">8,80 s</div>
              <div class="kpi__label">FibCPU · F(10B) PGO Win 24t · gc=0 · 16 ADR</div>
            </div>
            <div class="kpi kpi--poly">
              <div class="kpi__value">549 tests</div>
              <div class="kpi__label">FibPolyglotte · 4 langages · NTT 10B · 6 ADR</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">1,43 s</div>
              <div class="kpi__label">FibGPU · cuda-ntt F(10B) RTX 5080 · 0 CU · v2</div>
            </div>
          </div>

          <div class="grid-4">
            <div class="card">
              <div class="card__meta"><span class="badge badge--ok">Propriété 1</span></div>
              <h3 class="card__title">Convergence FIBC v1</h3>
              <p>Toute sortie décimale base 10 a été éliminée : les 3 laboratoires émettent le format binaire canonique <span class="code-pill">"FIBC"</span> v1 et <span class="code-pill">sci</span> en O(1).</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--cpu">Propriété 2</span></div>
              <h3 class="card__title">Pluralité algorithmique</h3>
              <p>Une même spécification oppose O(n), O(log n) (Takahashi, matrices Strassen) et multiplications <span class="code-pill">bigfft</span>, NTT binaires multi-cœurs, FLINT AVX2 et CUDA.</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--poly">Propriété 3</span></div>
              <h3 class="card__title">Échelle 10B vérifiée</h3>
              <p>À F(10¹⁰), le résultat pèse 6,94 Gbits (~868 Mo FIBC v1) : 5 cibles sur 3 approches produisent le même SHA-256 <span class="code-pill">725499faec5b</span>.</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--gpu">Propriété 4</span></div>
              <h3 class="card__title">Suite tests/ &amp; Web Cockpit</h3>
              <p><span class="code-pill">tests/</span> certifie 11 cibles à 0 CU&nbsp;; <span class="code-pill">cockpit/</span> (Black Dark Blueprint) et l'<span class="code-pill">Atlas</span> unifient pilotage et documentation hors ligne.</p>
            </div>
          </div>
        </div>
      `,
      notes:
        "Bienvenue dans la présentation d'architecture globale du monorepo agbruneau/Fibonacci. " +
        "Le dépôt rassemble trois laboratoires d'ingénierie volontairement séparés autour d'un même problème canonique — le calcul exact de F(n) — mais désormais tous convergés sur un contrat binaire commun : le format canonique FIBC v1 (en-tête 24 octets little-endian + limbs uint64_le) et la notation scientifique O(1) déterministe sans float64. " +
        "Toute conversion décimale base 10 complète a été supprimée dans les trois sous-projets. " +
        "Les trois repères d'ouverture reflètent les mesures vérifiées jusqu'à F(10^10) (10B) sur le même poste local (Core Ultra 9 275HX + RTX 5080 Laptop 16 GiB, strictement 0 CU) : FibCPU atteint 8,80 s PGO avec zéro cycle GC (16 ADR), FibPolyglotte valide 4 langages isolés sous 549 tests de contrat et des NTT binaires jusqu'à 10B (6 ADR), et FibGPU exécute cuda-ntt à 10B en 1,43 s wall avec preuve JSONL v2 inférieure à 2 Ko. " +
        "Deux couches transversales complètent l'ensemble : la suite consolidée multi-approches (tests/, 11 cibles + fibgpu verify, 0 CU) et le Web Cockpit local (cockpit/, Go 1.26 + React 19 Black Dark Blueprint) couplé à l'Atlas interactif hors ligne.",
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
        "Trois sous-projets séparés, un pont lecture seule vérifié, une suite transverse tests/ et le poste local Web Cockpit + Atlas à 0 CU.",
      layout: "diagram-focus",
      diagramId: "monorepo-map",
      html: `
        <div class="stack">
          <div class="grid-3">
            <div class="card card--cpu">
              <div class="card__meta"><span class="badge badge--cpu">FibCPU/ · 23 paq. / 48 arêtes</span></div>
              <p>Clean Architecture Go verrouillée (16 ADR). ADR-0016 pousse <span class="code-pill">bigfft</span> à <strong>10B en 8,80 s</strong> PGO (<span class="code-pill">gc=0</span>) avec <span class="code-pill">internal/fibc</span>.</p>
            </div>
            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">FibPolyglotte/ · 6 ADR</span></div>
              <p>4 îlots isolés sans code partagé (Go, Rust, TS, Python). Post-<span class="code-pill">ADR-0006</span> : 100 % <span class="code-pill">FIBC</span> v1 + <span class="code-pill">--exp</span>, NTT 10B, 549 tests, 77 <span class="code-pill">PERF-*</span>.</p>
            </div>
            <div class="card card--gpu">
              <div class="card__meta"><span class="badge badge--gpu">FibGPU/ · 0 dép. Go · v2</span></div>
              <p>Orchestrateur Go (9 paq. / 9 arêtes, 10 inv., 5 commandes) et moteurs AVX2 / CUDA vérifiés live à <strong>10B en 1,43 s</strong> (RTX 5080).</p>
            </div>
          </div>
          <div class="callout callout--info">
            <strong>Isolation, tests/ &amp; Web Cockpit :</strong>
            <span class="code-pill">MonorepoIsolation</span> interdit toute modification croisée&nbsp;; <span class="code-pill">tests/</span> certifie <strong>11 cibles + <span class="code-pill">verify</span></strong> à <strong>0 CU</strong>&nbsp;; <span class="code-pill">cockpit/</span> (20 paq. Go, 42 REST + 2 SSE, SPA Black Dark Blueprint) et l'<span class="code-pill">Atlas</span> (10 artefacts) pilotent le tout en boîte noire (<span class="code-pill">NoNeighborInternalImports</span>).
          </div>
        </div>
      `,
      notes:
        "Le monorepo conserve la séparation stricte entre les trois laboratoires afin de préserver la pureté de chaque expérience architecturale, tout en articulant trois liens transverses maîtrisés en bas de schéma. " +
        "Premièrement, le pont en lecture seule de FibGPU vers FibCPU invoque fibcalc -n <N> -algo fast -format bin -q pour vérifier la parité SHA-256 directe sur le flux FIBC v1 jusqu'à N <= 10^8, en complément des 26 vecteurs de fibonacci_golden.json. " +
        "Deuxièmement, la couche racine tests/ et les lanceurs scripts/test-consolidated.ps1/.sh réunissent les 11 cibles exécutables plus fibgpu verify dans un module Go autonome sans dépendance tierce à 0 CU. " +
        "Troisièmement, le Web Cockpit (cockpit/, 20 paquets Go, 42 REST + 2 SSE, SPA React 19 Black Dark Blueprint) et l'Atlas interactif (architecture/atlas/, 10 artefacts hors ligne confinés par os.Root) pilotent et documentent les 3 laboratoires sans jamais importer aucun paquet internal/ voisin.",
      sources: [
        { label: "Vue d'ensemble (README.md)", href: "README.md" },
        { label: "Approche 3 — FibGPU", href: "approche-3-fibgpu.md" }
      ]
    },

    {
      id: "panorama-3-approches",
      section: "Introduction",
      kicker: "Tableau synoptique",
      accent: "neutral",
      title: "Panorama comparatif des trois approches (post-convergence FIBC v1)",
      subtitle:
        "Langages, styles architecturaux, échelles vérifiées jusqu'à 10B, vérification et maturité live 0 CU.",
      layout: "table",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>Critère</th>
                  <th><span class="badge badge--cpu">FibCPU (FibCalc)</span></th>
                  <th><span class="badge badge--poly">FibPolyglotte (Fib)</span></th>
                  <th><span class="badge badge--gpu">FibGPU</span></th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <th scope="row">Langages &amp; style</th>
                  <td>Go 1.26+ · Clean Architecture : <strong>23 paquets / 48 arêtes</strong>, <strong>16 ADR</strong></td>
                  <td>Go, Rust, TypeScript, Python · <strong>4 bases isolées</strong> (2 seams), <strong>6 ADR</strong></td>
                  <td>Go 1.26+ (<strong>0 dép.</strong>, 9 paquets / 9 arêtes) + C17 FLINT 3.6.0 + CUDA 13.0, <strong>1 ADR</strong></td>
                </tr>
                <tr>
                  <th scope="row">Algorithmes clés</th>
                  <td>Takahashi 2 carrés, Matrix Strassen, <span class="code-pill">fft</span>, <span class="code-pill">gmp</span>, <span class="code-pill">bigfft</span> récursif (ADR-0016)</td>
                  <td><span class="code-pill">iterative</span>, <span class="code-pill">matrix</span>, <span class="code-pill">fast</span> + <strong>NTT binaire multi-cœurs</strong> (Go/Rust/TS)&nbsp;; Python <span class="code-pill">int</span> pur</td>
                  <td>Takahashi 2 carrés : <span class="code-pill">cpu-flint</span> (AVX2 64b), <span class="code-pill">cuda-cufft</span> (FP64), <span class="code-pill">cuda-ntt</span> (2×64b + radix-3)</td>
                </tr>
                <tr>
                  <th scope="row">Plage vérifiée</th>
                  <td>Vérifié jusqu'à <strong>10B</strong> (<strong>8,80 s</strong> PGO Win 24t, 10,9 GiB, <span class="code-pill">gc=0</span>)</td>
                  <td>Certifié <strong>10B</strong> (Go/Rust/TS NTT)&nbsp;; Python <span class="code-pill">int</span> rapide <strong>≤ 10M</strong>&nbsp;; <span class="code-pill">--list ≤ 100k</span></td>
                  <td><strong>Live 10B</strong> RTX 5080 (<strong>1,43 s</strong> <span class="code-pill">cuda-ntt</span>, <strong>9,38 s</strong> <span class="code-pill">cpu-flint</span>)&nbsp;; cible ≤ <strong>2,227×10¹¹</strong></td>
                </tr>
                <tr>
                  <th scope="row">Sortie nominale</th>
                  <td>100 % binaire <span class="code-pill">"FIBC"</span> v1 (<span class="code-pill">-format bin</span>) + <span class="code-pill">sci</span> O(1), <span class="code-pill">-list/-range</span>, TUI</td>
                  <td>100 % binaire <span class="code-pill">"FIBC"</span> v1 (<span class="code-pill">--format bin</span>) + <span class="code-pill">--exp</span> O(1), listes streaming</td>
                  <td>100 % binaire <span class="code-pill">"FIBC"</span> v1 (+ <span class="code-pill">--zstd</span>) + <span class="code-pill">sci</span> O(1), <span class="code-pill">list</span> local, preuve JSONL v2 &lt; 2 Ko</td>
                </tr>
                <tr>
                  <th scope="row">Vérification</th>
                  <td>26 goldens (≤ 200k), 4 <span class="code-pill">gopter</span>, <strong>6 fuzzers</strong>, <span class="code-pill">arch_test.go</span> (48 arêtes)</td>
                  <td><strong>549 tests</strong> contrat, <span class="code-pill">oracle.fibc</span> (2 001), <strong>77 PERF</strong>, diff + <span class="code-pill">echelle.ts</span> 10B</td>
                  <td><em>Commit-then-challenge</em> v2 (8p), Binet, 6 <span class="code-pill">.fibc</span>, pont <span class="code-pill">FibCPU</span> bin, <strong>10 invariants</strong></td>
                </tr>
                <tr>
                  <th scope="row">État vérifié</th>
                  <td><span class="badge badge--ok">Vert</span> Couv. &gt; 90 % (93,3 %), parité SHA-256 <strong>1M..10B</strong></td>
                  <td><span class="badge badge--ok">Vert</span> 549/549 contrat, parité SHA-256 <strong>1M..10B</strong> (Py ≤ 10M)</td>
                  <td><span class="badge badge--ok">Vert 0 CU</span> WSL2 natif vérifié (<strong>10B</strong> <span class="code-pill">cuda-ntt</span>/<span class="code-pill">cpu-flint</span>, garde VRAM <span class="code-pill">cufft</span>)</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="callout callout--info">
            <strong>Gouvernance &amp; couches transverses :</strong> Apache 2.0 (<span class="code-pill">bigfft</span> BSD-3-Clause) · <strong>23 ADR</strong> (16 + 6 + 1) + <span class="code-pill">AGENTS.md</span> · Suite <span class="code-pill">tests/</span> (11 cibles, 0 CU) · Web Cockpit (<span class="code-pill">cockpit/</span>, 42 REST + 2 SSE, 102 Vitest + 11 E2E) &amp; Atlas (10 artefacts).
          </div>
        </div>
      `,
      notes:
        "Ce tableau synoptique met en lumière la transformation majeure du monorepo : la convergence intégrale vers FIBC v1 et la notation scientifique O(1). " +
        "Aucun des trois laboratoires ne produit plus de chaîne décimale base 10 complète : FibCPU a retiré -last-digits et la conversion décimale, FibPolyglotte a basculé en 100 % binaire sous ADR-0006, et FibGPU a retiré --export-dec et migré vers le protocole JSONL v2 avec champ sci. " +
        "Les trois approches sont désormais toutes vertes et vérifiées jusqu'à 10 milliards (10B) sur matériel local à 0 CU : FibCPU en 8,80 s PGO, FibPolyglotte via ses NTT binaires Go/Rust/TS (Python assumant un compromis int pur jusqu'à 10M), et FibGPU en live WSL2 sur RTX 5080 (1,43 s cuda-ntt, 9,38 s cpu-flint, garde VRAM exit 4 sur cuda-cufft). " +
        "Le registre compte désormais 23 ADR au total (16 + 6 + 1).",
      sources: [
        { label: "Vue d'ensemble (README.md)", href: "README.md" },
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" }
      ]
    },

    {
      id: "fibcpu-architecture",
      section: "Approche 1 · FibCPU",
      kicker: "Approche 1 · FibCalc (post-ADR-0016)",
      accent: "cpu",
      title: "Clean Architecture durcie : 23 paquets, 48 arêtes et FIBC v1",
      subtitle:
        "Graphe d'imports verrouillé mécaniquement, ajout de internal/fibc, 16 ADR et double interface CLI + TUI Bubble Tea.",
      layout: "split-diagram",
      diagramId: "fibcpu-arch",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">23</div>
              <div class="kpi__label">Paquets Go (+ internal/fibc)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">48</div>
              <div class="kpi__label">Arêtes verrouillées</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">16</div>
              <div class="kpi__label">ADR (0001–0016)</div>
            </div>
          </div>

          <div class="card card--cpu">
            <h3 class="card__title"><span>Chaîne stricte &amp; garde</span> <span class="code-pill">arch_test.go</span></h3>
            <ul class="bullet-list">
              <li><strong>Flux unidirectionnel :</strong> <span class="code-pill">cmd/fibcalc</span> → <span class="code-pill">app</span> → <span class="code-pill">orchestration</span> → <span class="code-pill">fibonacci</span> → <span class="code-pill">bigfft</span>.</li>
              <li><strong>Bijection exhaustive :</strong> <span class="code-pill">TestArchitectureLayering</span> (<span class="code-pill">go list</span>) vérifie exactement <strong>23 paquets et 48 arêtes</strong> (ajout <span class="code-pill">cli → fibc</span>).</li>
              <li><strong>Feuilles isolées :</strong> <span class="code-pill">bigfft</span>, <span class="code-pill">fibmath</span> et <span class="code-pill">fibc</span> sans dépendance métier&nbsp;; <span class="code-pill">cli</span>/<span class="code-pill">tui</span> isolés de <span class="code-pill">fibonacci</span> (<span class="code-pill">ADR-0015</span> D3).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title">CLI binaire/streaming, TUI &amp; résilience</h3>
            <ul class="bullet-list">
              <li><strong>Contrat post-convergence :</strong> <span class="code-pill">-format none|bin|sci</span>, <span class="code-pill">-precision 1..34</span>, <span class="code-pill">-list N|A..B|n1,n2</span>, <span class="code-pill">-range A..B</span> (base 10 &amp; <span class="code-pill">-last-digits</span> retirés).</li>
              <li><strong>TUI Elm non-STW :</strong> Bubble Tea, <span class="code-pill">runtime/metrics</span> / 500 ms (0 <span class="code-pill">ReadMemStats</span>), <span class="code-pill">ProgressSubject.Freeze()</span>, codes POSIX (<span class="code-pill">0,1,2,3,4,130</span>).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibCPU conserve sa Clean Architecture vérifiée mécaniquement par internal/arch_test.go, mais le graphe est passé de 22 paquets / 47 arêtes à 23 paquets / 48 arêtes avec l'introduction de internal/fibc et de l'arête internal/cli -> internal/fibc. " +
        "La CLI a supprimé toute conversion décimale base 10 et le flag -last-digits K au profit de trois formats explicites : none, bin (flux FIBC v1 little-endian brut sur stdout ou via -o atomique) et sci (notation scientifique O(1) déterministe dans internal/bigfft/scientific.go, sans float64). " +
        "Les modes -list et -range produisent des flux multi-trames FIBC v1 par concaténation directe sans séparateur, alignés octet pour octet avec FibPolyglotte et FibGPU. " +
        "L'interface TUI Bubble Tea continue d'échantillonner runtime/metrics sans pause STW.",
      sources: [
        { label: "Approche 1 — FibCPU", href: "approche-1-fibcpu.md" }
      ]
    },

    {
      id: "fibcpu-moteurs-mesures",
      section: "Approche 1 · FibCPU",
      kicker: "Moteurs, ADR-0016 & mesures 1M..10B",
      accent: "cpu",
      title: "Takahashi, bigfft récursif, ADR-0016 et 10B en 8,80 s (gc=0)",
      subtitle:
        "L'arène ~2,66×, largeWordPools et parallelSteal propulsent FibCPU en Go pur jusqu'à F(10¹⁰) sous 11 GiB RAM.",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">2,60 ms</div>
              <div class="kpi__label">F(1M) Win 24t PGO (~11 MiB)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">72,39 ms</div>
              <div class="kpi__label">F(100M) Win 24t PGO (~160 MiB)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">790 ms</div>
              <div class="kpi__label">F(1B) Win 24t PGO (~1,54 GiB)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">8,80 s</div>
              <div class="kpi__label">F(10B) PGO · 10,9 GiB · gc=0</div>
            </div>
          </div>

          <div class="grid-3">
            <div class="card card--cpu">
              <h3 class="card__title"><span>Algorithmes &amp;</span> <span class="code-pill">bigfft</span></h3>
              <ul class="bullet-list">
                <li><strong>Takahashi (<span class="code-pill">fast</span>) :</strong> 2 carrés/bit + 1 produit final&nbsp;; seuil FFT <span class="code-pill">220&nbsp;000</span> bits.</li>
                <li><strong>Strassen (<span class="code-pill">matrix</span>) :</strong> 6 produits / 3 carrés symétriques&nbsp;; <span class="code-pill">fft</span> forcé&nbsp;; <span class="code-pill">gmp</span> (<span class="code-pill">-tags gmp</span>).</li>
                <li><strong><span class="code-pill">bigfft</span> récursif :</strong> Schönhage-Strassen O(n log n log log n) + <span class="code-pill">scientific.go</span> O(1) jusqu'à <span class="code-pill">bitLen &lt; 7,66×10¹⁸</span>.</li>
                <li><strong>Repli portable :</strong> <span class="code-pill">-tags purego</span> sans <span class="code-pill">go:linkname</span>.</li>
              </ul>
            </div>

            <div class="card card--cpu">
              <h3 class="card__title">Mémoire ADR-0016, GC &amp; PGO</h3>
              <ul class="bullet-list">
                <li><strong>Arène compacte :</strong> ramenée à <strong>~2,66×</strong> + <span class="code-pill">detachedResult</span> (est. <span class="code-pill">15,8 Go</span> à 10B, pic réel <strong>10,9 GiB</strong>).</li>
                <li><strong>Parallélisme &amp; pools :</strong> <span class="code-pill">largeWordPools</span> + <span class="code-pill">parallelSteal</span> (<span class="code-pill">REV-14</span>) sur 3 niveaux.</li>
                <li><strong><span class="code-pill">GCController</span> :</strong> <strong><span class="code-pill">gc=0</span></strong> vérifié jusqu'à <strong>10B</strong>&nbsp;; budget mémoire protégé contre <span class="code-pill">2⁴⁸</span> o.</li>
                <li><strong>PGO (<span class="code-pill">default.pgo</span>) :</strong> calibration v5 + profilage guidé (<span class="code-pill">win-fast</span>).</li>
              </ul>
            </div>

            <div class="card card--emerald">
              <h3 class="card__title">Mesures &amp; Qualité vérifiées</h3>
              <ul class="bullet-list">
                <li><strong>Win 24t Core Ultra 9 (PGO) :</strong> 1M <strong>2,60 ms</strong> · 10M <strong>13,31 ms</strong> · 100M <strong>72,39 ms</strong> · 1B <strong>790 ms</strong> · 10B <strong>8,80 s</strong>.</li>
                <li><strong>Parité consolidée (wall) :</strong> 10B en <strong>13,56 s</strong> (calcul + ~868 Mo FIBC v1 + SHA-256 <span class="code-pill">725499faec5b</span>).</li>
                <li><strong>Repère v5.1.0 (Linux 2 vCPU) :</strong> 1,13× <span class="code-pill">libgmp</span> à 10M&nbsp;; couverture <strong>93,3 %</strong> (plancher 90 %).</li>
                <li><strong>Vérification :</strong> 943 tests, 54 benchs, 26 goldens, 4 <span class="code-pill">gopter</span>, <strong>6 fuzzers</strong>, 0 finding <span class="code-pill">golangci-lint</span>, 0 CVE.</li>
              </ul>
            </div>
          </div>
        </div>
      `,
      notes:
        "L'ADR-0016 constitue un saut d'échelle majeur pour FibCPU : en réduisant l'empreinte de l'arène à environ 2,66× avec detachedResult, en introduisant largeWordPools et parallelSteal (REV-14) dans bigfft et en éliminant toute conversion décimale, le binaire Go pur passe d'un plafond pratique de 10^8 à 10^10 (10B). " +
        "Sur le poste Windows 24 threads (Core Ultra 9 275HX, 64 GiB RAM) avec PGO, FibCPU calcule 1M en 2,60 ms, 10M en 13,31 ms, 100M en 72,39 ms, 1B en 790 ms et 10B en 8,80 s avec 10,9 GiB de pic mémoire et zéro cycle GC. " +
        "Dans la suite consolidée multi-approches (incluant l'écriture streaming des ~868 Mo FIBC v1 et le hachage SHA-256), fibcpu:fast boucle 10B en 13,56 s en parité bit-à-bit exacte avec FibGPU et FibPolyglotte.",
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
              <div class="kpi__label">0001–0006 · 77 PERF</div>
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
        "L'ancien oracle texte b000045.txt a été remplacé par contracts/oracle.fibc (229 464 octets, 2 001 trames FIBC v1 générées en binaire pur par Binet via math.isqrt, vérifiées par ORA-01..06). " +
        "La suite contractuelle cli.test.ts compte désormais 549 tests (6 ORA, 15 HAR/sonde fd2 et 132 cas CLI exécutés sur chacun des 4 langages). " +
        "Le mode --list accepte N, A..B et les listes arbitraires n1,n2,... jusqu'à 100 000 termes en streaming O(N) RAM, et contracts/echelle.ts vérifie la montée jusqu'à 10B en streaming O(1) RAM via bitlen, low64, divisibilité par F(2000), résidus modulaires et SHA-256 intégral.",
      sources: [
        { label: "Approche 2 — FibPolyglotte", href: "approche-2-fibpolyglotte.md" }
      ]
    },

    {
      id: "fibpoly-langages-mesures",
      section: "Approche 2 · FibPolyglotte",
      kicker: "NTT binaires, compromis Python & métrologie",
      accent: "poly",
      title: "Quatre moteurs binaires, 77 gardes PERF et mesures jusqu'à 10B",
      subtitle:
        "NTT binaire multi-cœurs en Go, Rust et TypeScript jusqu'à 10B ; compromis 100 % int pur assumé en Python (≤ 10M).",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="grid-4">
            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">Go · NTT 2³² · 10B</span></div>
              <h3 class="card__title">2 premiers 64b + CRT</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">math/big</span> + NTT binaire base <span class="code-pill">2³²</span> (<span class="code-pill">P1, P2</span>, CRT 128b, <span class="code-pill">sync.WaitGroup</span>, seuil 1,5M).</li>
                <li>O(N log N) · 0 dépendance tierce.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>10,5 ms</strong> · 1B <strong>2,23 s</strong> · 10B <strong>21,93 s</strong>.</li>
              </ul>
            </div>

            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">Rust · NTT 2³² · 10B</span></div>
              <h3 class="card__title">BinaryTerm &amp; threads</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">num-bigint</span> + <span class="code-pill">BinaryTerm(Vec&lt;u64&gt;)</span> + NTT base <span class="code-pill">2³²</span> (<span class="code-pill">std::thread::scope</span>, seuil 500k).</li>
                <li>O(N log N) · LTO actif, binaire 640 Ko.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>11,0 ms</strong> · 1B <strong>1,94 s</strong> · 10B <strong>19,23 s</strong>.</li>
              </ul>
            </div>

            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">TS · NTT 2²⁶ · 10B</span></div>
              <h3 class="card__title">Workers &amp; SAB</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">BigInt</span> + NTT base <span class="code-pill">2²⁶</span> (3 premiers 32b <span class="code-pill">{1,3,9}·2^k</span>, <span class="code-pill">worker_threads</span> + <span class="code-pill">SharedArrayBuffer</span>, seuil 8M).</li>
                <li>Contourne la limite V8 <span class="code-pill">BigInt</span> <span class="code-pill">2³⁰</span> bits.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>43,5 ms</strong> · 100M <strong>1,79 s</strong> (capacité 10B).</li>
              </ul>
            </div>

            <div class="card">
              <div class="card__meta"><span class="badge badge--warn">Python · int pur ≤ 10M</span></div>
              <h3 class="card__title">Compromis ADR-0006</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">decimal.Decimal</span> (<span class="code-pill">libmpdec</span>) <strong>retiré</strong> → 100 % <span class="code-pill">int</span> natif (Karatsuba O(N<sup>1,585</sup>), 0 <span class="code-pill">gmpy2</span>).</li>
                <li>CLI accepte 10B, rapide <strong>≤ 10M</strong>, lent à 100M–10B.</li>
                <li>Suite <span class="code-pill">tests/</span> : 1M <strong>40,8 ms</strong> · 10M <strong>732,8 ms</strong> (<span class="code-pill">-I -S</span>).</li>
              </ul>
            </div>
          </div>

          <div class="callout callout--info">
            <strong>Verrouillage &amp; métrologie :</strong> <strong>77 gardes <span class="code-pill">PERF-*</span></strong> uniques (21 Go, 22 Rust, 20 TS, 14 Py), <strong>549 tests contrat</strong>, <strong>10 scénarios</strong> <span class="code-pill">bench.ts</span> (+ A/B <span class="code-pill">--contre REF</span>) et <span class="code-pill">echelle.ts</span> (1M..10B). Les 4 cibles concordent octet-à-octet avec <span class="code-pill">FibCPU</span> et <span class="code-pill">FibGPU</span> jusqu'à 10M, et Go/Rust jusqu'à 10B.
          </div>
        </div>
      `,
      notes:
        "Pour tenir F(10B) en binaire pur sans dépendance GMP externe, Go, Rust et TypeScript ont chacun implémenté leur propre NTT binaire multi-cœurs. " +
        "Go et Rust utilisent une base 2^32 avec 2 nombres premiers 64 bits (P1, P2) et reconstruction CRT 128 bits, parallélisés respectivement via sync.WaitGroup (seuil 1,5M) et std::thread::scope (seuil 500k), atteignant 10B en 21,93 s (Go) et 19,23 s (Rust) dans la suite consolidée. " +
        "TypeScript utilise une NTT base 2^26 sur 3 premiers 32 bits à radix mixte {1,3,9}·2^k exécutée sur worker_threads et SharedArrayBuffer dès 8M, ce qui contourne aussi la limite V8 BigInt de 2^30 bits (~1,54B). " +
        "Python illustre un compromis architectural explicite d'ADR-0006 : en retirant decimal.Decimal (libmpdec NTT) pour rester 100 % binaire en int natif sans gmpy2, il retombe en Karatsuba O(N^1.585) — très propre jusqu'à 10M (40,8 ms à 1M, 732,8 ms à 10M), mais volontairement exclu des paliers 1B/10B de la suite rapide.",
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
        "5 sous-commandes (dont list streaming), 10 invariants (+ NoBase10Residuals) et moteurs AVX2 / CUDA mesurés sur RTX 5080 jusqu'à 10B.",
      layout: "split-diagram",
      diagramId: "fibgpu-pipeline",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--gpu">
              <div class="kpi__value">0 dép.</div>
              <div class="kpi__label">Go · 9 paq. / 9 arêtes · 10 inv.</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">5 cmd</div>
              <div class="kpi__label">run · list · verify · bench · colab</div>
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
              <li><strong>Nouvelle commande <span class="code-pill">list</span> :</strong> streaming local <span class="code-pill">N|A..B|n1,n2</span> en <span class="code-pill">none|bin|sci</span> + <span class="code-pill">--export-bin</span> multi-trames.</li>
              <li><strong>10 invariants &amp; discipline :</strong> <span class="code-pill">ZeroThirdPartyDeps</span>, <span class="code-pill">MonorepoIsolation</span>, <span class="code-pill">NoLegacyFlintTypes</span>, <span class="code-pill">NoBase10Residuals</span>&nbsp;; TPU exclus (<span class="code-pill">D12</span>).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title">3 moteurs natifs vérifiés en WSL2 (RTX 5080 16 GiB)</h3>
            <ul class="bullet-list">
              <li><strong><span class="code-pill">cpu-flint</span> :</strong> C17 AVX2, FLINT 3.6.0 / GMP 6.3.0 / MPFR 4.2.2 statiques, 64b <span class="code-pill">flint_mpn_*</span> → <strong>10B en 9,38 s</strong> wall (~6,7 s calc).</li>
              <li><strong><span class="code-pill">cuda-cufft</span> :</strong> CUDA 13.0 FP64 R2C (<span class="code-pill">--allow-slow-fp64</span>, <span class="code-pill">maxROE &lt; 0,40</span>) → <strong>1B en 625,5 ms</strong> (<span class="code-pill">roe=0,0117</span>), garde VRAM <span class="code-pill">exit 4</span> à 10B.</li>
              <li><strong><span class="code-pill">cuda-ntt</span> :</strong> déterministe <strong>2×64b</strong> + <strong>radix-3</strong> + CRT <span class="code-pill">uint128</span> + CUB → <strong>10B en 1,43 s</strong> wall (~963 ms calc, 141 MiB RAM hôte)&nbsp;; cible ≤ <strong>2,227×10¹¹</strong> (~80,8 Go VRAM).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibGPU combine un orchestrateur Go strictement zéro dépendance (9 paquets / 9 arêtes, 10 invariants exécutables dont NoBase10Residuals) avec trois moteurs natifs compilés et vérifiés en exécution réelle sous WSL2 Ubuntu 24.04 (Core Ultra 9 275HX + RTX 5080 Laptop 16 GiB, CUDA 13.0, FLINT 3.6.0 statique). " +
        "La CLI s'est enrichie d'une 5e sous-commande list (streaming local FIBC v1 ou sci) et a supprimé --export-dec. " +
        "Sur RTX 5080 à 0 CU, cuda-ntt calcule F(10B) en ~963 ms compute / 1,43 s wall complet avec seulement 141 MiB de RAM hôte; cpu-flint boucle 10B en ~6,7 s compute / 9,38 s wall; cuda-cufft valide 1B en 625,5 ms (maxROE = 0,0117) et déclenche proprement son garde-fou VRAM (exit 4 en 288 ms) à 10B (19,56 Go requis > 16 Go disponibles). " +
        "La capacité théorique de cuda-ntt en VRAM unique atteint 2,227×10^11 (~80,8 Go sur GPU 96 Go).",
      sources: [
        { label: "Approche 3 — FibGPU", href: "approche-3-fibgpu.md" }
      ]
    },

    {
      id: "fibgpu-protocole-etat",
      section: "Approche 3 · FibGPU",
      kicker: "Protocole v2, topologie & validation live",
      accent: "gpu",
      title: "Format FIBC v1, preuve JSONL v2 < 2 Ko et validation 0 CU",
      subtitle:
        "Certification cryptographique et algébrique sans transfert de masse, pont FibCPU binaire et mesures live RTX 5080.",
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
                <li><strong>8 premiers aléatoires :</strong> dans <span class="code-pill">[2⁶², 2⁶³)</span> hors 36 <span class="code-pill">FORBIDDEN_PRIMES</span>&nbsp;; 16 résidus + <span class="code-pill">Cassini</span> + <span class="code-pill">doubling</span>.</li>
                <li><strong>Garantie &amp; pont :</strong> <strong>P_miss ≤ 1,60×10⁻⁷²</strong> à 10¹⁰ + pont <span class="code-pill">FibCPU</span> <span class="code-pill">-format bin -q</span> (SHA-256 ≤ 10⁸).</li>
              </ul>
            </div>

            <div class="card card--gpu">
              <h3 class="card__title">Local (0 CU) vs Colab opt-in</h3>
              <ul class="bullet-list">
                <li><strong>Par défaut local :</strong> <span class="code-pill">--target local</span> à <strong>0 CU</strong> (WSL2 natif <span class="code-pill">build/fibgpu</span> + <span class="code-pill">fib_flint</span> + <span class="code-pill">fib_cuda</span>).</li>
                <li><strong>Colab opt-in (durci <span class="code-pill">3941b4e</span>) :</strong> <span class="code-pill">A100/L4/T4</span> via WSL (<span class="code-pill">--auth=adc</span>, <span class="code-pill">wslpath -u</span>, <span class="code-pill">classifyExitZeroStderrAuth</span>), <span class="code-pill">colab-mcp</span> validé, <span class="code-pill">SessionGuard</span> (&lt; 30 s), arrêt dur 30 CU.</li>
                <li><strong>Portes &amp; codes :</strong> <span class="code-pill">check.ps1</span> + <span class="code-pill">check-wsl.sh</span> (<strong>28/28</strong> <span class="code-pill">FM-01..28</span> vérifiés), 118 tests Go, codes <span class="code-pill">0/2/3/4/5</span>.</li>
              </ul>
            </div>
          </div>

          <div class="callout callout--info">
            <strong>État vérifié en live (0 CU) vs capacité cible :</strong>
            Les 3 moteurs natifs (<span class="code-pill">cpu-flint</span>, <span class="code-pill">cuda-ntt</span>, <span class="code-pill">cuda-cufft</span>) et la porte complète <span class="code-pill">check-wsl.sh</span> sont <strong>verts en live</strong> sur RTX 5080 jusqu'à <strong>10B</strong> (parité SHA-256 certifiée avec <span class="code-pill">FibCPU</span> et <span class="code-pill">FibPolyglotte</span>). La zone <strong>&gt; 10B → 2,227×10¹¹</strong> demeure une capacité cible matérielle requérant jusqu'à 96 Go de VRAM.
          </div>
        </div>
      `,
      notes:
        "Le protocole JSONL v2 (protocol_version = 2, schema_version = 2) remplace les anciens champs décimaux top18_digits et mod10e18 par sci O(1) déterministe, en conservant le plafond de 2 048 octets par ligne. " +
        "Le worker s'engage d'abord dans COMMIT avant de lire stdin; l'orchestrateur valide bitlen et sci contre l'oracle Binet par intervalles (320..4096 bits) et optionnellement le SHA-256 de FibCPU pour N <= 10^8, tire 8 nombres premiers distincts hors 36 FORBIDDEN_PRIMES, et exige les 16 résidus plus Cassini et doubling dans PROOF avant tout renommage atomique de --export-bin. " +
        "Côté Colab opt-in, le durcissement 3941b4e a fiabilisé la passerelle WSL (wslpath -u --config), la détection classifyExitZeroStderrAuth des erreurs d'authentification masquées sous exit 0, check-colab-smoke.sh et colab-mcp, pour un total de 28/28 scénarios FM-01..28 vérifiés. " +
        "La plage > 10B jusqu'à 2,227×10^11 reste clairement distinguée comme capacité cible nécessitant davantage de VRAM.",
      sources: [
        { label: "Approche 3 — FibGPU", href: "approche-3-fibgpu.md" }
      ]
    },

    {
      id: "cockpit-atlas",
      section: "Web Cockpit & Atlas",
      kicker: "Poste de pilotage local & documentation interactive",
      accent: "emerald",
      title: "Web Cockpit (Black Dark Blueprint) et Atlas interactif hors ligne",
      subtitle:
        "Serveur local Go 1.26 + SPA React 19 sur 127.0.0.1:8765 (0 CU) pilotant les 3 laboratoires et servant 10 artefacts Atlas.",
      layout: "split-diagram",
      diagramId: "cockpit-arch",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi">
              <div class="kpi__value">42 + 2</div>
              <div class="kpi__label">Routes REST + SSE · 20 paq. Go</div>
            </div>
            <div class="kpi">
              <div class="kpi__value">7 / 12</div>
              <div class="kpi__label">Vues SPA · 7 @layer · 0 style={{</div>
            </div>
            <div class="kpi">
              <div class="kpi__value">102 + 11</div>
              <div class="kpi__label">Tests Vitest + Playwright E2E</div>
            </div>
          </div>

          <div class="card card--emerald">
            <h3 class="card__title"><span>Backend Go durci</span> <span class="code-pill">cockpit/</span></h3>
            <ul class="bullet-list">
              <li><strong>API &amp; SSE :</strong> 42 REST + 2 SSE (16 événements dont <span class="code-pill">locks.updated</span>, <span class="code-pill">colab.sessions</span>), 22 <span class="code-pill">ErrorCode</span> / 16 <span class="code-pill">ErrorActionID</span>, <span class="code-pill">PersistingEventSink</span>.</li>
              <li><strong>Sécurité &amp; 5 invariants AST :</strong> <span class="code-pill">127.0.0.1</span>, <span class="code-pill">X-Cockpit-Token</span>, CSP <span class="code-pill">style-src 'self'</span>, <span class="code-pill">os.Root</span> (hors <span class="code-pill">presentation.html</span>), 0 shell, <strong>0 CU défaut</strong>.</li>
              <li><strong>Stockage &amp; boîte noire :</strong> <span class="code-pill">JSONLStore .bak</span> + <span class="code-pill">SQLite</span> WAL, 158 tests Go, <span class="code-pill">NoNeighborInternalImports</span>.</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title"><span>Frontend MWG &amp; Atlas</span> <span class="code-pill">AGENTS.md</span></h3>
            <ul class="bullet-list">
              <li><strong>Design system :</strong> 7 <span class="code-pill">@layer</span> CSS, WCAG AA/AAA/1.4.11 + <span class="code-pill">high-contrast</span>, <span class="code-pill">&lt;dialog&gt;</span>, <span class="code-pill">TabList</span> APG, <span class="code-pill">LogViewer</span> virtualisé (<span class="code-pill">LogRingBuffer</span>), 4 charts SVG.</li>
              <li><strong>Vues &amp; Atlas hors ligne :</strong> 20 fichiers <span class="code-pill">views/</span> (split <span class="code-pill">Studio</span> &amp; <span class="code-pill">Colab</span>, <span class="code-pill">FibcInspectorView</span> multi-trames), <strong>5 Archify</strong> (192 citations) + <strong>5 Code Analysis</strong> (311 fichiers, 0 erreur / 0 cycle runtime, <span class="code-pill">fibonacci:theme-sync</span>).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "Le Web Cockpit (cockpit/) constitue le cinquième module Go du dépôt : il embarque la SPA React 19 + Vite 6 (-tags embed_ui) dans un binaire autonome qui écoute exclusivement sur 127.0.0.1:8765 à 0 CU par défaut. " +
        "Côté backend Go (20 paquets, 158 tests, 5 invariants AST dont NoShellInjection, ZeroCULocalPaths et NoNeighborInternalImports), l'API expose 47 routes HTTP (42 REST + 2 SSE sous /api/v1/*, 2 routes /architecture-docs* confinées par os.Root et excluant presentation.html, plus la SPA), 16 événements SSE, 22 ErrorCode mappés vers 16 ErrorActionID, 5 verrous scheduler, PersistingEventSink et une double persistance JSONL (.bak) ou SQLite WAL. " +
        "Côté frontend, la politique AGENTS.md (Black Dark Blueprint & Modern Web Guidance) impose 7 @layer CSS, le contraste WCAG AA/AAA/1.4.11, zéro prop style inline JSX (compatible CSP style-src 'self'), zéro suppression de lint, 19 suites / 102 tests Vitest et 4 specs / 11 tests E2E Playwright. " +
        "L'Atlas interactif (architecture/atlas/, mis à jour le 2026-12-11 sur e9e53d8) rassemble 5 diagrammes Archify (192 citations vérifiées, 0 diagnostic) et 5 diagnostics Code Analysis (311 fichiers analysés, 63 modules, 149 arêtes, 0 erreur, 0 cycle d'import runtime) 100 % hors ligne, synchronisés avec ArchitectureView via postMessage fibonacci:theme-sync.",
      sources: [
        { label: "Web Cockpit (../cockpit/README.md)", href: "../cockpit/README.md" },
        { label: "Atlas interactif", href: "atlas/index.html" }
      ]
    },

    {
      id: "comparaison-perf-verif",
      section: "Analyse comparative",
      kicker: "Suite consolidée tests/ · Parité SHA-256 1M..10B (0 CU)",
      accent: "neutral",
      title: "Mesures consolidées sur hôte unique et parité SHA-256 (1M → 10B)",
      subtitle:
        "Suite Go autonome tests/ (11 cibles + fibgpu verify, 0 CU) certifiant l'égalité exacte FIBC v1 et sci O(1) sur Core Ultra 9 275HX + RTX 5080.",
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
                  <th>Cibles vérifiées &amp; temps wall (ms, 0 CU)</th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <th scope="row">1M</th>
                  <td>694&nbsp;241</td>
                  <td><span class="code-pill">465629b3b1ae</span></td>
                  <td><span class="code-pill">1.953282e+208987</span></td>
                  <td><strong>11/11</strong> : <span class="code-pill">poly:go</span> 10,5 · <span class="code-pill">poly:rust</span> 11,0 · <span class="code-pill">fibcpu:fast</span> 14,4 · <span class="code-pill">poly:py</span> 40,8 · <span class="code-pill">cpu-flint</span> 129,5 · <span class="code-pill">cuda-ntt</span> 360,8</td>
                </tr>
                <tr>
                  <th scope="row">10M</th>
                  <td>6&nbsp;942&nbsp;418</td>
                  <td><span class="code-pill">eecaad085086</span></td>
                  <td><span class="code-pill">1.129834e+2089876</span></td>
                  <td><strong>11/11</strong> : <span class="code-pill">fibcpu:fast</span> 27,7 · <span class="code-pill">poly:go</span> 37,5 · <span class="code-pill">poly:rust</span> 41,4 · <span class="code-pill">cpu-flint</span> 115,4 · <span class="code-pill">cuda-ntt</span> 323,8 · <span class="code-pill">poly:py</span> 732,8</td>
                </tr>
                <tr>
                  <th scope="row">100M</th>
                  <td>69&nbsp;424&nbsp;191</td>
                  <td><span class="code-pill">db66424f296e</span></td>
                  <td><span class="code-pill">4.737103e+20898763</span></td>
                  <td><strong>8/8</strong> : <span class="code-pill">fibcpu:fast</span> 135,5 · <span class="code-pill">cpu-flint</span> 174,1 · <span class="code-pill">poly:go</span> 266,6 · <span class="code-pill">poly:rust</span> 293,0 · <span class="code-pill">cuda-ntt</span> 350,7 · <span class="code-pill">poly:ts</span> 1&nbsp;785,8</td>
                </tr>
                <tr>
                  <th scope="row">1B</th>
                  <td>694&nbsp;241&nbsp;913</td>
                  <td><span class="code-pill">c084099bdc04</span></td>
                  <td><span class="code-pill">7.952318e+208987639</span></td>
                  <td><strong>6/6</strong> : <span class="code-pill">cuda-ntt</span> <strong>476,9</strong> · <span class="code-pill">cuda-cufft</span> 625,5 (<span class="code-pill">roe=0,012</span>) · <span class="code-pill">cpu-flint</span> 756,6 · <span class="code-pill">fibcpu:fast</span> 1&nbsp;276,6 · <span class="code-pill">poly:rust</span> 1&nbsp;939,3 · <span class="code-pill">poly:go</span> 2&nbsp;231,1</td>
                </tr>
                <tr>
                  <th scope="row">10B</th>
                  <td>6&nbsp;942&nbsp;419&nbsp;136</td>
                  <td><span class="code-pill">725499faec5b</span></td>
                  <td><span class="code-pill">1.413521e+2089876402</span></td>
                  <td><strong>5/5</strong> (~868 Mo) : <span class="code-pill">cuda-ntt</span> <strong>1&nbsp;429,9</strong> · <span class="code-pill">cpu-flint</span> 9&nbsp;377,6 · <span class="code-pill">fibcpu:fast</span> 13&nbsp;557,6 · <span class="code-pill">poly:rust</span> 19&nbsp;229,1 · <span class="code-pill">poly:go</span> 21&nbsp;934,2 (<span class="code-pill">cufft</span> exit 4)</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="callout callout--info">
            <strong>Suite consolidée (<span class="code-pill">tests/</span>, 0 dép., 0 CU) :</strong> 4 paquets (<span class="code-pill">fibc</span>, <span class="code-pill">runner</span>, <span class="code-pill">conformance</span>, <span class="code-pill">highvalue</span>), streaming O(1) RAM, garde <span class="code-pill">ErrColabForbidden</span>, paliers <span class="code-pill">standard</span> (28 s), <span class="code-pill">high</span> (22 s) et <span class="code-pill">extreme</span> (90 s).
          </div>
        </div>
      `,
      notes:
        "Nous disposons désormais d'une comparaison directe sur hôte unique (Core Ultra 9 275HX + RTX 5080 Laptop 16 GiB, strictement 0 CU) grâce à la suite consolidée multi-approches tests/ lancée par scripts/test-consolidated.ps1 et .sh. " +
        "Les quatre régimes d'échelle apparaissent nettement : à 1M, poly:go (10,5 ms) et poly:rust (11,0 ms) mènent sur la latence de processus; à 10M et 100M, fibcpu:fast prend la tête (27,7 ms puis 135,5 ms) devant cpu-flint (174,1 ms) et les NTT de FibPolyglotte; dès 1B, cuda-ntt passe devant tout le monde (476,9 ms) puis creuse l'écart à 10B avec 1,43 s contre 9,38 s pour cpu-flint, 13,56 s pour fibcpu:fast, 19,23 s pour poly:rust et 21,93 s pour poly:go. " +
        "Les cinq cibles à 10B produisent exactement le même flux FIBC v1 de ~868 Mo (SHA-256 725499faec5b, sci 1.413521e+2089876402), vérifié en streaming O(1) RAM.",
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
        "Ce qui est désormais unifié entre les trois laboratoires, les compromis assumés et les chantiers restants.",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="grid-2">
          <div class="card card--emerald">
            <div class="card__meta"><span class="badge badge--ok">Convergences livrées</span></div>
            <h3 class="card__title">Format, algorithmes &amp; parité</h3>
            <ul class="bullet-list">
              <li><strong>100 % binaire :</strong> format <span class="code-pill">"FIBC"</span> v1 + <span class="code-pill">sci</span> O(1) adoptés partout (mur décimal base 10 éliminé).</li>
              <li><strong>Algorithmique :</strong> Takahashi 2 carrés + NTT binaires / <span class="code-pill">bigfft</span> / FLINT / CUDA vérifiés jusqu'à <strong>10B</strong>.</li>
              <li><strong>Garde &amp; suite :</strong> bijection <span class="code-pill">arch_test.go</span> (48 et 9 arêtes) + suite consolidée <span class="code-pill">tests/</span> (11 cibles, 0 CU, SHA-256).</li>
            </ul>
          </div>

          <div class="card">
            <div class="card__meta"><span class="badge badge--cpu">Divergences assumées</span></div>
            <h3 class="card__title">Codes de sortie &amp; stratégies</h3>
            <ul class="bullet-list">
              <li><strong>Codes de sortie :</strong> seuls <span class="code-pill">0</span> (OK) et <span class="code-pill">3</span> (exactitude) concordent&nbsp;; <span class="code-pill">2</span> = timeout (<span class="code-pill">FibCPU</span>) vs usage (<span class="code-pill">FibPolyglotte</span>/<span class="code-pill">FibGPU</span>), signaux <span class="code-pill">130</span> vs <span class="code-pill">5</span>.</li>
              <li><strong>Parallélisme :</strong> 3 niveaux Go (<span class="code-pill">FibCPU</span>), NTT multi-cœurs Go/Rust/TS sauf Python <span class="code-pill">int</span> pur (<span class="code-pill">FibPolyglotte</span>), AVX2/CUDA (<span class="code-pill">FibGPU</span>).</li>
              <li><strong>Dépendances :</strong> ciblées (<span class="code-pill">FibCPU</span>), 0 runtime Go/TS/Py (<span class="code-pill">FibPolyglotte</span>), 0 dép. Go + natif C/CUDA (<span class="code-pill">FibGPU</span>).</li>
            </ul>
          </div>

          <div class="card card--gpu">
            <div class="card__meta"><span class="badge badge--gpu">Synergies actives</span></div>
            <h3 class="card__title">Pont binaire, suite &amp; Web Cockpit</h3>
            <ul class="bullet-list">
              <li><strong>Pont lecture seule :</strong> <span class="code-pill">FibGPU → FibCPU</span> (<span class="code-pill">-format bin -q</span> SHA-256 ≤ 10⁸ + 26 goldens <span class="code-pill">fibonacci_golden.json</span>).</li>
              <li><strong>Validation &amp; pilotage 0 CU :</strong> <span class="code-pill">scripts/test-consolidated.{ps1,sh}</span> (11 cibles) + <strong>Web Cockpit</strong> (<span class="code-pill">scripts/cockpit.{ps1,sh}</span>) &amp; <strong>Atlas</strong> (10 artefacts).</li>
              <li><strong>Prochaine étape :</strong> workflow CI racine <span class="code-pill">.github/workflows/</span> exécutant les 3 portes + <span class="code-pill">tests/</span> + <span class="code-pill">make -C cockpit check</span>.</li>
            </ul>
          </div>

          <div class="card">
            <div class="card__meta"><span class="badge badge--warn">Limites &amp; dette</span></div>
            <h3 class="card__title">Compromis &amp; freins identifiés</h3>
            <ul class="bullet-list">
              <li><strong>CI &amp; Python 10B :</strong> pas de CI racine active&nbsp;; Python <span class="code-pill">FibPolyglotte</span> en Karatsuba O(N<sup>1,585</sup>) reste cantonné à ≤ 10M.</li>
              <li><strong>Coûts structurels :</strong> duplication ×4 + <strong>77 gardes <span class="code-pill">PERF-*</span></strong> (<span class="code-pill">FibPolyglotte</span>)&nbsp;; <span class="code-pill">go:linkname</span> (<span class="code-pill">FibCPU</span>, repli <span class="code-pill">-tags purego</span>).</li>
              <li><strong>Détails natifs :</strong> <span class="code-pill">fibgpu list --engine cuda-cufft</span> omet <span class="code-pill">--allow-slow-fp64</span>&nbsp;; <span class="code-pill">zstd</span> externe et build statique FLINT/CUDA requis.</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "Plusieurs pistes autrefois prospectives sont désormais livrées : le pont FIBC v1 dans FibCPU, l'élimination du mur décimal dans les trois laboratoires, la vérification live des moteurs natifs FibGPU jusqu'à 10B et le banc consolidé commun sur hôte identique dans tests/. " +
        "Certaines divergences restent assumées et documentées : les codes de sortie (seuls 0 et 3 partagent exactement la même sémantique), le choix de laisser Python en int natif sans gmpy2 dans FibPolyglotte (rapide jusqu'à 10M), et le coût d'entretien du zéro dépendance côté FibGPU. " +
        "La prochaine amélioration transversale la plus rentable consiste à brancher un workflow CI racine 0 CU exécutant scripts/test-consolidated.sh --tier standard ainsi que les portes propres à chaque laboratoire.",
      sources: [
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" },
        { label: "Vue d'ensemble (README.md)", href: "README.md" }
      ]
    },

    {
      id: "guide-decision",
      section: "Décision",
      kicker: "Guide opérationnel interactif",
      accent: "neutral",
      title: "Quelle approche choisir selon votre objectif ?",
      subtitle:
        "Sélectionnez un profil ci-dessous pour afficher les cas d'usage, la commande vérifiée et les compromis.",
      layout: "decision",
      diagramId: "decision-flow",
      html: `
        <div class="decision-picker">
          <button type="button" class="decision-btn" data-target="cpu" aria-pressed="true">Approche 1 · FibCPU</button>
          <button type="button" class="decision-btn" data-target="poly" aria-pressed="false">Approche 2 · FibPolyglotte</button>
          <button type="button" class="decision-btn" data-target="gpu" aria-pressed="false">Approche 3 · FibGPU</button>

          <div class="decision-panel" data-panel="cpu">
            <div class="card__meta"><span class="badge badge--cpu">FibCPU / FibCalc</span> <span class="badge badge--ok">Vert · 10B en 8,80 s PGO</span></div>
            <h3 class="card__title">Calcul CPU Go autonome jusqu'à 10B, TUI et Clean Architecture</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> binaire Go autonome sans GPU (<span class="code-pill">8,80 s</span> à 10B, <span class="code-pill">gc=0</span>), flux <span class="code-pill">FIBC</span> v1 + <span class="code-pill">sci</span> O(1), <span class="code-pill">-list/-range</span>, TUI Bubble Tea, Clean Architecture (23 paquets / 48 arêtes, 16 ADR).</li>
              <li><strong>Compromis :</strong> ~10,9 GiB RAM à 10B (~15,8 Go estimés)&nbsp;; limité à la RAM d'un nœud&nbsp;; <span class="code-pill">go:linkname</span> par défaut (<span class="code-pill">-tags purego</span> disponible)&nbsp;; plus de sortie décimale base 10.</li>
            </ul>
            <pre><code>cd FibCPU
go build -trimpath -pgo=cmd/fibcalc/default.pgo -o fibcalc ./cmd/fibcalc
./fibcalc -n 1000000 -algo fast -format sci -q
# Porte globale 0 CU : .\\scripts\\test-consolidated.ps1 -Tier standard</code></pre>
          </div>

          <div class="decision-panel" data-panel="poly" hidden>
            <div class="card__meta"><span class="badge badge--poly">FibPolyglotte / Fib</span> <span class="badge badge--ok">Vert · 549 tests · 10B NTT</span></div>
            <h3 class="card__title">Portabilité polyglotte, contrat FIBC v1 exact et banc A/B</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> comparer Go, Rust, TypeScript et Python sans code partagé, étudier le TDD par contrat (549 tests, <span class="code-pill">oracle.fibc</span>, différentiel, <span class="code-pill">echelle.ts</span> 10B) et mesurer la latence CLI (A/B <span class="code-pill">--contre REF</span>).</li>
              <li><strong>Compromis :</strong> duplication ×4 et <strong>77 gardes <span class="code-pill">PERF-*</span></strong>&nbsp;; Python 100 % <span class="code-pill">int</span> natif lent au-delà de <span class="code-pill">10M</span> (compromis ADR-0006)&nbsp;; <span class="code-pill">--list</span> borné à 100&nbsp;000 termes.</li>
            </ul>
            <pre><code>cd FibPolyglotte
npm install &amp;&amp; npm run contract
# Portes : npm run check · npm run bench · npm run differentiel · npm run echelle</code></pre>
          </div>

          <div class="decision-panel" data-panel="gpu" hidden>
            <div class="card__meta"><span class="badge badge--gpu">FibGPU</span> <span class="badge badge--ok">Vert 0 CU · 10B en 1,43 s (RTX 5080)</span></div>
            <h3 class="card__title">F(n) massif (10⁸ → 2,227×10¹¹), CUDA NTT et preuve v2 &lt; 2 Ko</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> vitesse maximale dès 1B (<span class="code-pill">cuda-ntt</span> <strong>1,43 s</strong> à 10B sur RTX 5080, <span class="code-pill">cpu-flint</span> <strong>9,38 s</strong>), preuve JSONL v2 &lt; 2 Ko, export <span class="code-pill">FIBC</span> v1 + <span class="code-pill">--zstd</span>, <span class="code-pill">list</span> local ou Colab opt-in.</li>
              <li><strong>Compromis :</strong> moteurs natifs compilés sous Linux/WSL2 (FLINT 3.6.0 + CUDA 13.0)&nbsp;; <span class="code-pill">cuda-cufft</span> bloqué par garde VRAM à 10B sur 16 Go&nbsp;; &gt; 10B requiert davantage de VRAM (jusqu'à 96 Go).</li>
            </ul>
            <pre><code># WSL2 (0 CU) : ./FibGPU/build/fibgpu run --engine cuda-ntt --no-fibcpu 10000000000
./FibGPU/build/fibgpu verify --no-fibcpu FibGPU/contracts/fib_94.fibc
# Suite consolidée 10B : .\\scripts\\test-consolidated.ps1 -Tier extreme -Package ./highvalue</code></pre>
          </div>
        </div>
        <div class="callout callout--info">
          <strong>Pilotage visuel unifié (0 CU) :</strong> lancez <span class="code-pill">.\\scripts\\cockpit.ps1</span> (ou <span class="code-pill">bash scripts/cockpit.sh</span>) pour ouvrir le <strong>Web Cockpit</strong> (<span class="code-pill">127.0.0.1:8765</span>, 7/12 vues, inspecteur <span class="code-pill">.fibc</span>, gouvernance Colab) et l'<strong>Atlas interactif</strong> (<span class="code-pill">architecture/atlas/index.html</span>).
        </div>
      `,
      notes:
        "Pour conclure, cette diapositive interactive résume l'arbre de décision actualisé du monorepo. " +
        "Choisissez FibCPU si vous voulez un binaire Go autonome sans GPU déjà vérifié jusqu'à 10B en 8,80 s PGO, une TUI Bubble Tea et un modèle de Clean Architecture verrouillée à 23 paquets et 48 arêtes. " +
        "Choisissez FibPolyglotte pour étudier la portabilité comportementale de quatre écosystèmes sous 549 tests de contrat FIBC v1 + --exp et 77 gardes PERF-*, avec NTT binaires multi-cœurs en Go, Rust et TS (et Python int pur jusqu'à 10M). " +
        "Choisissez FibGPU dès que vous disposez d'un GPU NVIDIA local (cuda-ntt à 10B en 1,43 s sur RTX 5080 à 0 CU), de FLINT AVX2 ou de Colab opt-in durci pour viser au-delà de 10B avec preuve JSONL v2 inférieure à 2 Ko. " +
        "Et pour piloter l'ensemble visuellement, inspecter des flux .fibc ou explorer l'Atlas hors ligne, lancez simplement scripts/cockpit.ps1 ou scripts/cockpit.sh (strictement 0 CU par défaut).",
      sources: [
        { label: "Analyse comparative et décision", href: "analyse-comparative-et-decision.md" },
        { label: "Web Cockpit", href: "../cockpit/README.md" },
        { label: "Atlas interactif", href: "atlas/index.html" }
      ]
    }
  ];
})();

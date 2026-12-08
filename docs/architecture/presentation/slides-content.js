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
        "Un problème canonique volontairement simple comme laboratoire comparatif d'ingénierie logicielle, de performance et de preuve.",
      layout: "hero",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">0,882 s</div>
              <div class="kpi__label">FibCPU v5.1.0 · F(10⁸) nu (Linux 2 vCPUs) · 93,3 % couv.</div>
            </div>
            <div class="kpi kpi--poly">
              <div class="kpi__value">414 tests</div>
              <div class="kpi__label">FibPolyglotte · 4 langages isolés · 0 code partagé</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">&lt; 2 Ko</div>
              <div class="kpi__label">FibGPU · Preuve JSONL · 0 dép. Go · ciblé ≤ 2,227×10¹¹</div>
            </div>
          </div>

          <div class="grid-4">
            <div class="card">
              <div class="card__meta"><span class="badge badge--ok">Propriété 1</span></div>
              <h3 class="card__title">Exactitude sans ambiguïté</h3>
              <p>Chaque bit de F(n) est déterminé et vérifiable par oracle indépendant ou identités algébriques (récurrence, doublement, Cassini, Pisano).</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--cpu">Propriété 2</span></div>
              <h3 class="card__title">Pluralité algorithmique</h3>
              <p>Une même spécification oppose O(n), O(log n) (Takahashi, matrices, Lucas) et multiplications asymptotiques (Karatsuba, FFT, cuFFT, NTT).</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--poly">Propriété 3</span></div>
              <h3 class="card__title">Croissance rapide</h3>
              <p>La taille croît linéairement (B ≈ 0,69424·n bits), exposant démarrage CLI, allocations, GC, bande passante, base 10 et VRAM.</p>
            </div>
            <div class="card">
              <div class="card__meta"><span class="badge badge--gpu">Propriété 4</span></div>
              <h3 class="card__title">Architecture mesurable</h3>
              <p>Sur un calcul aussi épuré, tout surcoût de couches, de sérialisation, d'outillage ou de dépendance devient immédiatement visible.</p>
            </div>
          </div>
        </div>
      `,
      notes:
        "Bienvenue dans la présentation d'architecture globale du monorepo agbruneau/Fibonacci. " +
        "La thèse centrale du dépôt est d'utiliser le calcul exact du n-ième nombre de Fibonacci F(n) non pas comme un exercice académique isolé, mais comme banc d'essai commun à trois laboratoires d'ingénierie volontairement séparés. " +
        "Pourquoi F(n)? Il cumule quatre propriétés rares : son résultat est exact au bit près et vérifiable sans tautologie; il admet plusieurs familles d'algorithmes et de multiplications grands entiers; sa taille binaire d'environ 0,69424·n bits fait apparaître successivement tous les goulots d'étranglement matériels et logiciels; et sa simplicité fonctionnelle rend mesurable chaque décision d'architecture. " +
        "Les trois chiffres d'accroche résument les trois terrains : FibCPU v5.1.0 calcule F(10^8) en 0,882 s binaire nu sur 2 vCPUs avec 93,3 % de couverture; FibPolyglotte réunit quatre implémentations sans code partagé sous 414 tests de contrat à l'octet près; FibGPU orchestre en Go zéro dépendance des moteurs AVX2 et CUDA certifiés par une preuve JSONL de moins de 2 Ko, avec une capacité ciblée jusqu'à 2,227×10^11 (non encore mesurée sur cible).",
      sources: [
        { label: "Vue d'ensemble (README.md)", href: "README.md" },
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" }
      ]
    },

    {
      id: "carte-globale",
      section: "Introduction",
      kicker: "Topologie & isolation",
      accent: "neutral",
      title: "Carte globale du monorepo et invariant d'isolation",
      subtitle:
        "Trois sous-projets volontairement séparés et un unique pont en lecture seule vérifié mécaniquement.",
      layout: "diagram-focus",
      diagramId: "monorepo-map",
      html: `
        <div class="stack">
          <div class="grid-3">
            <div class="card card--cpu">
              <div class="card__meta"><span class="badge badge--cpu">FibCPU/ · FibCalc v5.1.0</span></div>
              <p>Issu d'<span class="code-pill">agbruneau/FiboGo@6b51364</span>. Explore la performance CPU en Go pur et la Clean Architecture verrouillée.</p>
            </div>
            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">FibPolyglotte/ · Fib</span></div>
              <p>Issu d'<span class="code-pill">agbruneau/FiboPolyGlotte@18877d5</span>. Explore le développement polyglotte guidé par contrat (4 langages isolés).</p>
            </div>
            <div class="card card--gpu">
              <div class="card__meta"><span class="badge badge--gpu">FibGPU/ · Natif</span></div>
              <p>Natif au monorepo. Explore l'accélération hybride CPU AVX2 + GPU CUDA et la preuve <span class="code-pill">&lt; 2 Ko</span> pour F(n) massif.</p>
            </div>
          </div>
          <div class="callout callout--info">
            <strong>Invariant d'isolation vérifié (<span class="code-pill">MonorepoIsolation</span>) :</strong>
            <span class="code-pill">FibCPU/</span> et <span class="code-pill">FibPolyglotte/</span> n'ont aucune dépendance croisée. Seul <span class="code-pill">FibGPU/</span> lit <span class="code-pill">../FibCPU/fibcalc</span> (<span class="code-pill">-last-digits 18</span>, <span class="code-pill">verify --parity</span> ≤ 10⁸) et <span class="code-pill">fibonacci_golden.json</span> strictement en lecture seule.
          </div>
        </div>
      `,
      notes:
        "Plutôt que de fusionner les trois approches dans une seule base de code — ce qui détruirait l'expérience polyglotte et brouillerait les frontières de dépendances — le monorepo les garde strictement séparées. " +
        "FibCPU et FibPolyglotte proviennent de deux dépôts existants intégrés en totalité (respectivement FiboGo@6b51364, évolué ici jusqu'à v5.1.0, et FiboPolyGlotte@18877d5), tandis que FibGPU est né directement dans agbruneau/Fibonacci. " +
        "L'unique couplage inter-projets est fléché en pointillés sur le schéma : FibGPU utilise le binaire FibCPU et ses 26 vecteurs golden uniquement en lecture seule comme oracle indépendant. " +
        "Cette règle n'est pas documentaire : le test MonorepoIsolation dans FibGPU/internal/invariants_test.go vérifie que git status --porcelain sur ../FibCPU et ../FibPolyglotte demeure strictement vide.",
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
      title: "Panorama comparatif des trois approches",
      subtitle:
        "Langages, styles architecturaux, plages d'indices, vérification et état réel vérifié dans le dépôt.",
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
                  <td>Go 1.26.1+ · Clean Architecture : <strong>22 paquets / 47 arêtes</strong>, 15 ADR</td>
                  <td>Go 1.26+, Rust 2024, TS 7.0.2, Python 3.12+ · <strong>4 bases isolées</strong> (2 seams), 4 ADR</td>
                  <td>Go 1.26 (<strong>0 dép.</strong>, 9 paquets / 9 arêtes) + C17 FLINT 3.6.0 + C++20/CUDA 13.0, 1 ADR</td>
                </tr>
                <tr>
                  <th scope="row">Algorithmes clés</th>
                  <td>Takahashi 2 carrés, Matrix Strassen, <span class="code-pill">fft</span>, <span class="code-pill">gmp</span>, <span class="code-pill">-last-digits K</span>, <span class="code-pill">bigfft</span></td>
                  <td><span class="code-pill">iterative</span>, <span class="code-pill">matrix</span> (3 carrés), <span class="code-pill">fast</span> (GMP&nbsp;; <strong>Lucas</strong> en TS), <span class="code-pill">fibList</span></td>
                  <td>Takahashi 2 carrés sur <span class="code-pill">cpu-flint</span> (AVX2), <span class="code-pill">cuda-cufft</span> (FP64), <span class="code-pill">cuda-ntt</span> (2×64 bits)</td>
                </tr>
                <tr>
                  <th scope="row">Plage d'indices</th>
                  <td>Mesuré jusqu'à <strong>N = 10⁸</strong> (~14,6 Go estimés à 10⁹)</td>
                  <td>Bornée par contrat : <strong>N ≤ 10⁶</strong> (terme), <strong>N ≤ 10⁴</strong> (<span class="code-pill">--list</span>)</td>
                  <td>Ciblée : <strong>10⁸ ≤ n ≤ 2,227×10¹¹</strong> (<span class="code-pill">3·2³⁰</span> sur GPU 96 Go)</td>
                </tr>
                <tr>
                  <th scope="row">Sortie nominale</th>
                  <td>Résumé binaire / <span class="code-pill">-d</span> en O(1), décimal sur demande (<span class="code-pill">-c/-q/-o</span>), TUI</td>
                  <td>Décimal ASCII/LF exact sur <span class="code-pill">stdout</span>, <span class="code-pill">--time</span> sur <span class="code-pill">stderr</span></td>
                  <td>Binaire canonique <span class="code-pill">"FIBC"</span> v1 (+ <span class="code-pill">--zstd</span>), preuve JSONL &lt; 2 Ko</td>
                </tr>
                <tr>
                  <th scope="row">Vérification</th>
                  <td>140 <span class="code-pill">*_test.go</span>, 26 goldens (≤ 200k), 4 propriétés <span class="code-pill">gopter</span>, 7 fuzzers</td>
                  <td>414 tests contrat, oracle <span class="code-pill">b000045.txt</span>, 70 gardes <span class="code-pill">PERF</span>, différentiel (575)</td>
                  <td><em>Commit-then-challenge</em> (8 premiers), Binet, 6 <span class="code-pill">.fibc</span>, pont <span class="code-pill">FibCPU</span>, 9 invariants</td>
                </tr>
                <tr>
                  <th scope="row">État vérifié</th>
                  <td><span class="badge badge--ok">Vert</span> Couv. <strong>93,3 %</strong> (2026-12-04), mesures ABBA v5.1.0</td>
                  <td><span class="badge badge--ok">Vert</span> Win 11 (2026-11-07) &amp; Linux (2026-10-14), benchs consignés</td>
                  <td><span class="badge badge--warn">Partiel</span> Go 0 CU vert (<strong>90,2 %</strong> Win / <strong>91,4 %</strong> WSL)&nbsp;; audits <span class="code-pill">J0–J3</span> à exécuter</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="callout callout--info">
            <strong>Licence &amp; gouvernance :</strong> Apache 2.0 pour tout le monorepo (<span class="code-pill">bigfft</span> sous BSD-3-Clause) · 20 ADR cumulés (15 + 4 + 1 <em>Proposed</em>).
          </div>
        </div>
      `,
      notes:
        "Ce tableau synoptique condense les six dimensions structurantes du monorepo. " +
        "Remarquez la progression naturelle d'échelle et de représentation : FibPolyglotte borne volontairement N à 10^6 et imprime toujours en décimal ASCII pour évaluer la fidélité comportementale et la latence CLI bout en bout; FibCPU monte jusqu'à 10^8 mesuré en Go pur en rendant la conversion décimale paresseuse grâce à des métadonnées O(1); FibGPU cible 10^8 jusqu'à 2,227×10^11 en sortant directement du binaire canonique FIBC v1 assorti d'une preuve de moins de 2 Ko. " +
        "Sur la dernière ligne, nous appliquons une discipline factuelle stricte : FibCPU et FibPolyglotte disposent de portes vertes et de mesures consignées, tandis que FibGPU a une porte Go 0 CU verte (90,2 % sous Windows, 91,4 % sous WSL), mais ses moteurs natifs et audits J0–J3 restent à exécuter sur matériel cible.",
      sources: [
        { label: "Vue d'ensemble (README.md)", href: "README.md" },
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" }
      ]
    },

    {
      id: "fibcpu-architecture",
      section: "Approche 1 · FibCPU",
      kicker: "Approche 1 · FibCalc v5.1.0",
      accent: "cpu",
      title: "Clean Architecture durcie mécaniquement",
      subtitle:
        "22 paquets Go, 47 arêtes d'import verrouillées par test, 15 ADR et double interface CLI + TUI Bubble Tea.",
      layout: "split-diagram",
      diagramId: "fibcpu-arch",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">22</div>
              <div class="kpi__label">Paquets Go (21&nbsp;532 LOC prod)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">47</div>
              <div class="kpi__label">Arêtes verrouillées</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">15</div>
              <div class="kpi__label">ADR (0001–0015)</div>
            </div>
          </div>

          <div class="card card--cpu">
            <h3 class="card__title"><span>Chaîne stricte &amp; garde</span> <span class="code-pill">arch_test.go</span></h3>
            <ul class="bullet-list">
              <li><strong>Flux unidirectionnel :</strong> <span class="code-pill">cmd/fibcalc</span> → <span class="code-pill">app</span> → <span class="code-pill">orchestration</span> → <span class="code-pill">fibonacci</span> → <span class="code-pill">bigfft</span>.</li>
              <li><strong>Bijection exhaustive :</strong> <span class="code-pill">TestArchitectureLayering</span> (<span class="code-pill">ADR-0014</span> D4) interroge <span class="code-pill">go list</span> et échoue si une arête ou un paquet diverge.</li>
              <li><strong>Feuilles isolées :</strong> <span class="code-pill">bigfft</span> et <span class="code-pill">fibmath</span> ont 0 import interne&nbsp;; <span class="code-pill">cli</span>/<span class="code-pill">tui</span> passent par les relais d'<span class="code-pill">orchestration</span> (<span class="code-pill">ADR-0015</span> D3).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title">CLI, TUI Bubble Tea &amp; résilience</h3>
            <ul class="bullet-list">
              <li><strong>TUI Elm non-STW :</strong> sous-modèles Bubble Tea, pont <span class="code-pill">programRef</span>, <span class="code-pill">runtime/metrics</span> / 500 ms + <span class="code-pill">gopsutil/v4</span>.</li>
              <li><strong>Observabilité légère :</strong> <span class="code-pill">ProgressSubject.Freeze()</span> <em>lock-free</em>, <span class="code-pill">--details</span> O(1), <span class="code-pill">slog</span> JSON optionnel, codes POSIX (<span class="code-pill">0,1,2,3,4,130</span>).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibCPU (binaire fibcalc, version vérifiée v5.1.0 au 2026-12-04) est le laboratoire le plus mature du monorepo : 22 paquets Go, 21 532 lignes de production et 35 921 lignes de tests. " +
        "Son architecture applique une Clean Architecture vérifiée mécaniquement par internal/arch_test.go : chaque arête interne figure dans une liste blanche exacte de 47 arêtes. Si un développeur ajoute une dépendance non autorisée ou oublie de classifier un nouveau paquet, go test échoue immédiatement. " +
        "Les interfaces sont orientées consommateur : internal/cli et internal/tui n'importent jamais internal/fibonacci; le décorateur FibCalculator encapsule le chemin rapide n <= 93, le garde-fou mémoire et GCController. " +
        "L'interface TUI sous Bubble Tea échantillonne runtime/metrics toutes les 500 ms sans aucune pause Stop-The-World (vérifié par une garde AST interdisant runtime.ReadMemStats dans memory/ et tui/).",
      sources: [
        { label: "Approche 1 — FibCPU", href: "approche-1-fibcpu.md" }
      ]
    },

    {
      id: "fibcpu-moteurs-mesures",
      section: "Approche 1 · FibCPU",
      kicker: "Moteurs, mémoire & mesures v5.1.0",
      accent: "cpu",
      title: "Takahashi, bigfft récursif, arène 10× et mesures ABBA",
      subtitle:
        "En Go pur, FastDoubling atteint 1,13× de libgmp à F(10⁷) avec zéro cycle GC mesuré jusqu'à F(10⁸).",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--cpu">
              <div class="kpi__value">5,885 ms</div>
              <div class="kpi__label">FastDoubling F(1M) · 113,1 Kio</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">881,2 / 825,7 ms</div>
              <div class="kpi__label">Fast / FFT à F(100M) (n=5)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">1,13× GMP</div>
              <div class="kpi__label">60,30 vs 53,43 ms à F(10M)</div>
            </div>
            <div class="kpi kpi--cpu">
              <div class="kpi__value">93,3 %</div>
              <div class="kpi__label">Couverture (plancher 90 %)</div>
            </div>
          </div>

          <div class="grid-3">
            <div class="card card--cpu">
              <h3 class="card__title"><span>Algorithmes &amp; noyau FFT</span> <span class="code-pill">bigfft</span></h3>
              <ul class="bullet-list">
                <li><strong>Takahashi (<span class="code-pill">fast</span>) :</strong> 2 carrés/bit + 1 produit final&nbsp;; seuil FFT <span class="code-pill">220&nbsp;000</span> bits (n ≥ 633&nbsp;790).</li>
                <li><strong>Strassen-Winograd (<span class="code-pill">matrix</span>) :</strong> 6 produits / 3 carrés symétriques, <span class="code-pill">localFFTCache</span>.</li>
                <li><strong><span class="code-pill">bigfft</span> récursif :</strong> Schönhage-Strassen O(n log n log log n) (&gt; 1&nbsp;800 mots), repli <span class="code-pill">-tags purego</span>.</li>
                <li><strong>Modulaire <span class="code-pill">-last-digits K</span> :</strong> 3 paliers en O(K) (<span class="code-pill">uint64</span> ≤ 18, <span class="code-pill">big.Int</span>, Barrett sur <span class="code-pill">bigfft</span>).</li>
              </ul>
            </div>

            <div class="card card--cpu">
              <h3 class="card__title">Arène 10×, GC &amp; PGO</h3>
              <ul class="bullet-list">
                <li><strong><span class="code-pill">CalculationArena</span> :</strong> bloc contigu <span class="code-pill">10×</span> (5 slots × <span class="code-pill">2×</span>) + <span class="code-pill">stateCache</span> GC-immune (<span class="code-pill">atomic.Pointer</span>).</li>
                <li><strong><span class="code-pill">GCController</span> :</strong> refcount <span class="code-pill">GOGC</span>, plancher <span class="code-pill">GOMEMLIMIT</span>, <strong><span class="code-pill">gc_cycles=0</span></strong> jusqu'à 100M.</li>
                <li><strong>Parallélisme 3 niveaux :</strong> inter-algos, intra-algo, interne FFT non bloquant&nbsp;; calibration v5.</li>
                <li><strong>PGO (<span class="code-pill">default.pgo</span>) :</strong> 411,16 s CPU → <strong>−3,02 %</strong> géomoyen CLI (100M : 899,7 → 883,3 ms).</li>
              </ul>
            </div>

            <div class="card card--emerald">
              <h3 class="card__title">Mesures &amp; Qualité (2026-12-04)</h3>
              <ul class="bullet-list">
                <li><strong>Campagne v5.1.0 vs v0 :</strong> <strong>−50,49 %</strong> sec/op, <strong>−71,80 %</strong> B/op, <strong>−77,38 %</strong> allocs/op (Linux 2 vCPUs).</li>
                <li><strong>CLI 100M (PGO) :</strong> binaire nu <strong>0,882 s</strong> (203,4 Mio RSS) vs export décimal <strong>16,54–18,88 s</strong> (~1,53 Gio).</li>
                <li><strong>Vérification :</strong> 140 <span class="code-pill">*_test.go</span>, 26 goldens (≤ 200k), 4 propriétés <span class="code-pill">gopter</span>, 7 fuzzers.</li>
                <li><strong>Porte locale :</strong> 0 finding <span class="code-pill">golangci-lint</span> v2.15.0 (21 linters), 0 CVE <span class="code-pill">govulncheck</span> v1.7.0.</li>
              </ul>
            </div>
          </div>
        </div>
      `,
      notes:
        "Cette diapositive réunit les optimisations et mesures vérifiées de FibCPU v5.1.0, toutes relevées le 2026-12-04 sur Linux 2 vCPUs Intel Xeon 2,30 GHz avec Go 1.26.1. " +
        "Sur le plan algorithmique, la campagne PERF-00 à PERF-15 a adopté le Fast Doubling de Takahashi à deux carrés par bit et un seul produit au bit final, réduit la multiplication matricielle Strassen-Winograd à six produits et trois carrés symétriques, et rendu bigfft véritablement récursif en Schönhage-Strassen au-delà de 1 800 mots. " +
        "Côté runtime Go, l'arène contiguë 10× (cinq slots de 2×), les 33 classes de sync.Pool, l'allocateur bump O(1) et GCController produisent zéro cycle GC d'urgence même sous --algo all à 100 millions. " +
        "Résultat : la moyenne géométrique baseline chute de 50,49 % en temps et de 77,38 % en allocations; à F(10^7), Go pur est à 1,13× de libgmp (60,30 ms contre 53,43 ms). Notez toutefois le mur décimal à F(10^8) : 0,882 s binaire nu contre 16,54 à 18,88 s pour écrire les 20,90 millions de chiffres.",
      sources: [
        { label: "Approche 1 — FibCPU", href: "approche-1-fibcpu.md" }
      ]
    },

    {
      id: "fibpoly-contrat",
      section: "Approche 2 · FibPolyglotte",
      kicker: "Approche 2 · Fib",
      accent: "poly",
      title: "Quatre bases isolées unifiées par un contrat à l'octet près",
      subtitle:
        "Zéro code partagé, deux seams par langage, oracle Binet indépendant et recherche différentielle hors contrat.",
      layout: "split-diagram",
      diagramId: "fibpoly-contract",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--poly">
              <div class="kpi__value">4</div>
              <div class="kpi__label">Langages · 0 code partagé</div>
            </div>
            <div class="kpi kpi--poly">
              <div class="kpi__value">414</div>
              <div class="kpi__label">Tests contrat (4×99 + 18)</div>
            </div>
            <div class="kpi kpi--poly">
              <div class="kpi__value">575</div>
              <div class="kpi__label">Entrées différentiel</div>
            </div>
          </div>

          <div class="card card--poly">
            <h3 class="card__title"><span>2 seams &amp; contrat CLI exact</span> <span class="code-pill">ADR-0001/0002</span></h3>
            <ul class="bullet-list">
              <li><strong>Isolation totale :</strong> ni FFI, ni WASM, ni cgo, ni génération de code — chaque implémentation vit seule.</li>
              <li><strong>2 frontières :</strong> Seam 1 bibliothèque (<span class="code-pill">fib</span>, <span class="code-pill">fibList</span> sans borne)&nbsp;; Seam 2 CLI manuelle (~20 lignes/langage, <span class="code-pill">N ≤ 10⁶</span>, <span class="code-pill">--list ≤ 10⁴</span>).</li>
              <li><strong>Assertions <span class="code-pill">X-1..X-4</span> :</strong> codes <span class="code-pill">0/2/3</span>, <span class="code-pill">stdout</span> octet exact, ASCII imprimable + LF strict (zéro <span class="code-pill">\\r</span> ni ESC).</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title"><span>Oracle &amp; différentiel</span> <span class="code-pill">b000045.txt</span></h3>
            <ul class="bullet-list">
              <li><strong>Oracle indépendant :</strong> 2&nbsp;001 termes générés par Binet (600 chiffres), auto-vérifiés <span class="code-pill">ORA-01..06</span>.</li>
              <li><strong>Grands indices non tautologiques :</strong> chiffres, Pisano (<span class="code-pill">mod 2048/1000</span>), divisibilité par <span class="code-pill">F(2000)</span>, Cassini.</li>
              <li><strong>Différentiel hors contrat (<span class="code-pill">HAR-6</span>) :</strong> 575 entrées POSIX (4 dimensions), témoin éprouvé sur 53 mutants&nbsp;; <strong>57/64</strong> mutants tués.</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibPolyglotte (projet Fib) prend le contre-pied d'un noyau partagé : quatre implémentations complètes en Go, Rust, TypeScript et Python, sans la moindre ligne de code partagée (ADR-0001). " +
        "Ce choix était indispensable pour tester rigoureusement la méthodologie TDD et les skills d'ingénierie sur un terrain polyglotte sans réduire trois langages à de simples enveloppes FFI. " +
        "Les quatre langages ne convergent que sur deux artefacts externes : le contrat CLI vérifié à l'octet près (414 tests dans contracts/cli.test.ts : 6 vérifications d'oracle ORA, 12 auto-contrôles du harnais HAR et 99 cas CLI par langage) et l'oracle b000045.txt généré par Binet à 600 chiffres décimaux. " +
        "L'ADR-0002 impose une analyse manuelle d'argv dans les quatre langages parce que flag, argparse, parseArgs et clap divergent tous sur des cas limites du contrat. " +
        "Hors contrat, une boucle différentielle (isolée par HAR-6) compare les quatre binaires sur 575 entrées POSIX sans vote majoritaire — c'est ainsi que l'écart de stderr fermé de Python (CLI-V04) a été découvert.",
      sources: [
        { label: "Approche 2 — FibPolyglotte", href: "approche-2-fibpolyglotte.md" }
      ]
    },

    {
      id: "fibpoly-langages-mesures",
      section: "Approche 2 · FibPolyglotte",
      kicker: "Conception comparée & métrologie",
      accent: "poly",
      title: "Quatre idiomes, 70 gardes PERF et benchmarks Win 11 / Linux",
      subtitle:
        "Sous ADR-0004, le temps de réponse total prime sans GMP ni parallélisme : chaque langage exploite ses forces propres.",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="grid-4">
            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">Go · 394 LOC · 13 PERF</span></div>
              <h3 class="card__title">Zéro init() &amp; base 10¹⁸</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">fast</span> GMP 2 carrés&nbsp;; dernier bit impair en 1 produit (<strong>−15,6 %</strong> à 999&nbsp;999).</li>
                <li><span class="code-pill">fibList</span> base <span class="code-pill">10¹⁸</span> (<span class="code-pill">sync.Once</span>, 6 allocs).</li>
                <li>Win 11 F(1M) : <strong>21,8 ms</strong> · Linux <span class="code-pill">--time</span> : <strong>5,7 ms</strong>.</li>
              </ul>
            </div>

            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">Rust · 340 LOC · 14 PERF</span></div>
              <h3 class="card__title">Typage &amp; LTO</h3>
              <ul class="bullet-list">
                <li><span class="code-pill">num-bigint 0.5.1</span>, <span class="code-pill">u64</span> + <span class="code-pill">enum Algo</span> infaillibles, <span class="code-pill">lto = true</span>.</li>
                <li><span class="code-pill">fibList</span> base <span class="code-pill">10¹⁸</span> + <span class="code-pill">mem::forget</span>&nbsp;; <span class="code-pill">#[global_allocator]</span> en test.</li>
                <li>Win 11 F(1M) : <strong>29,1 ms</strong> · Linux <span class="code-pill">--time</span> : <strong>8,1 ms</strong>.</li>
              </ul>
            </div>

            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">TS · 270 LOC · 12 PERF</span></div>
              <h3 class="card__title">Seul en Lucas (V8)</h3>
              <ul class="bullet-list">
                <li>Seul langage en <strong>Lucas</strong> pour <span class="code-pill">fast</span> (<span class="code-pill">bigint</span> immuable V8).</li>
                <li><span class="code-pill">Int32Array</span> base <span class="code-pill">10⁴</span> sans branche&nbsp;; <span class="code-pill">hrtime.bigint()</span> (−1,8 à −2,6 ms).</li>
                <li>Win 11 F(1M) : <strong>59,7 ms</strong> · Linux <span class="code-pill">--time</span> : <strong>8,6 ms</strong>.</li>
              </ul>
            </div>

            <div class="card card--poly">
              <div class="card__meta"><span class="badge badge--poly">Python · 270 LOC · 31 PERF</span></div>
              <h3 class="card__title">Double seuil Decimal</h3>
              <ul class="bullet-list">
                <li><strong>Seuil 1 :</strong> <span class="code-pill">n ≥ 170&nbsp;000</span> → <span class="code-pill">Decimal</span> (<span class="code-pill">libmpdec</span> NTT, <span class="code-pill">str()</span> ~0,5 vs ~54 ms).</li>
                <li><strong>Seuil 2 :</strong> &lt; <span class="code-pill">200&nbsp;000</span> bits → tranches 1&nbsp;000 chiffres (évite <span class="code-pill">_pylong</span>).</li>
                <li>Win 11 F(1M) : 288 → <strong>38,1 ms</strong> · Linux <span class="code-pill">--time</span> : <strong>31,6 ms</strong>.</li>
              </ul>
            </div>
          </div>

          <div class="callout callout--info">
            <strong>Ratio de verrouillage &amp; banc A/B :</strong> <strong>70 gardes <span class="code-pill">PERF</span></strong> (2&nbsp;992 LOC tests + 1&nbsp;700 LOC <span class="code-pill">contracts/</span> pour 1&nbsp;274 LOC prod). Planchers démarrage Win 11 : ~5–7 ms Go/Rust, ~15 ms Python (<span class="code-pill">-I -S</span>), ~36 ms Node. <span class="code-pill">npm run check</span> vert Win 11 (2026-11-07) &amp; Linux (2026-10-14).
          </div>
        </div>
      `,
      notes:
        "En remplaçant l'ADR-0003 (limite de taille) par l'ADR-0004 (temps de réponse total sans GMP ni parallélisme), FibPolyglotte a révélé des stratégies très distinctes selon chaque runtime. " +
        "Go élimine tout coût d'init(), factorise le dernier bit impair en un seul produit (−15,6 % mesuré à 999 999 sous Linux) et limite FibList à 6 allocations. " +
        "Rust exploite le typage fort (u64 et enum Algo rendent la bibliothèque infaillible), LTO et un allocateur global compteur pour ses tests d'allocation. " +
        "TypeScript est le seul langage à adopter les identités de Lucas pour fast, mieux adaptées aux BigInt immuables de V8, et gagne jusqu'à 2,6 ms au démarrage en remplaçant performance par process.hrtime.bigint(). " +
        "Python met en œuvre un double seuil remarquable : dès n >= 170 000, il bascule vers decimal.Decimal (libmpdec en base 10^19 avec NTT), faisant tomber F(1 000 000) de 288 ms à 38,1 ms sous Windows 11; en deçà de 200 000 bits, un découpage divmod évite les ~10 ms d'import de _pylong. " +
        "Le compromis est clair : 70 gardes PERF en boîte blanche (AST Go, fn_addr_eq, toString(), co_names) protègent 1 274 lignes de production.",
      sources: [
        { label: "Approche 2 — FibPolyglotte", href: "approche-2-fibpolyglotte.md" }
      ]
    },

    {
      id: "fibgpu-architecture",
      section: "Approche 3 · FibGPU",
      kicker: "Approche 3 · Orchestrateur & moteurs",
      accent: "gpu",
      title: "Orchestrateur Go 0 dépendance et 3 moteurs natifs",
      subtitle:
        "Une CLI Go minimaliste verrouillée par 9 invariants pilote CPU AVX2 (FLINT 3.6.0) et GPU CUDA (cuFFT & NTT 2×64 bits).",
      layout: "split-diagram",
      diagramId: "fibgpu-pipeline",
      html: `
        <div class="stack">
          <div class="kpi-row">
            <div class="kpi kpi--gpu">
              <div class="kpi__value">0</div>
              <div class="kpi__label">Dép. tierce Go</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">9 / 9</div>
              <div class="kpi__label">Paquets / arêtes</div>
            </div>
            <div class="kpi kpi--gpu">
              <div class="kpi__value">3 · 9</div>
              <div class="kpi__label">Feuilles · Invariants</div>
            </div>
          </div>

          <div class="card card--gpu">
            <h3 class="card__title"><span>Orchestrateur Go</span> <span class="code-pill">ADR-0001 D1–D13</span></h3>
            <ul class="bullet-list">
              <li><strong>Bijection &amp; feuilles pures :</strong> 9 paquets / 9 arêtes (<span class="code-pill">arch_test.go</span>)&nbsp;; <span class="code-pill">fibc</span>, <span class="code-pill">oracle</span> et <span class="code-pill">colab</span> sans import interne.</li>
              <li><strong>9 invariants exécutables :</strong> <span class="code-pill">ZeroThirdPartyDeps</span>, <span class="code-pill">MonorepoIsolation</span>, <span class="code-pill">NoLegacyFlintTypes</span>, <span class="code-pill">PowerShell51Rules</span>.</li>
              <li><strong>TPU Colab exclus (<span class="code-pill">D12</span>) :</strong> pas de <span class="code-pill">float64/int64</span> natifs ni de premiers NTT suffisants en <span class="code-pill">batch = 1</span>.</li>
            </ul>
          </div>

          <div class="card">
            <h3 class="card__title">3 moteurs natifs (Takahashi 2 carrés)</h3>
            <ul class="bullet-list">
              <li><strong><span class="code-pill">cpu-flint</span> :</strong> C17 AVX2, FLINT 3.6.0 / GMP 6.3.0 / MPFR 4.2.2 statiques, <span class="code-pill">flint_mpn_sqr</span> 64 bits (<span class="code-pill">T ≤ 8</span>, garde RAM 90 %).</li>
              <li><strong><span class="code-pill">cuda-cufft</span> :</strong> CUDA 13.0 FP64 R2C (<span class="code-pill">CUFFT_D2Z/Z2D</span>), <span class="code-pill">SignedCarryOp</span> + CUB, <span class="code-pill">perfRatio ≤ 8</span>, <span class="code-pill">maxROE &lt; 0,40</span>.</li>
              <li><strong><span class="code-pill">cuda-ntt</span> :</strong> déterministe <strong>2×64 bits</strong> (Goldilocks <span class="code-pill">p₁</span>, <span class="code-pill">p₂</span>) + <strong>radix-3</strong> (<span class="code-pill">3·2³⁰</span>) + CRT <span class="code-pill">uint128</span> + CUB&nbsp;; jusqu'à <strong>n ≤ 2,227×10¹¹</strong> (~80,76 Go VRAM, staging hôte 16 MiB).</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "FibGPU s'attaque au régime massif au-delà de N = 10^8, où la bande passante CPU et la conversion décimale deviennent les principaux verrous. " +
        "L'orchestrateur Go ne possède aucune dépendance tierce (pas même de go.sum), vérifié par l'invariant ZeroThirdPartyDeps, et suit un graphe verrouillé en bijection de 9 paquets et 9 arêtes avec 3 feuilles pures : fibc, oracle et colab. " +
        "Derrière le protocole JSONL, trois moteurs natifs implémentent tous le Fast Doubling de Takahashi à deux carrés : " +
        "cpu-flint en C17 lié statiquement à FLINT 3.6.0 AVX2 directement sur mp_ptr 64 bits pour contourner à la fois fmpz_fib_ui mono-thread et le plafond 32 bits de mpz_t; " +
        "cuda-cufft en FP64 R2C avec découpage signé et contrôle strict de maxROE < 0,40 pour les GPU datacenter à fort débit FP64; " +
        "et cuda-ntt, moteur déterministe par défaut sur GPU, basé sur deux premiers 64 bits (dont Goldilocks), une extension mixte radix-3 (3·2^30), une reconstruction CRT uint128 et un scan de retenues tuilé sous CUB, poussant la capacité théorique en VRAM unique jusqu'à 2,227×10^11 (~80,76 Go sur G4 96 Go) avec un tampon hôte fixe de 16 MiB.",
      sources: [
        { label: "Approche 3 — FibGPU", href: "approche-3-fibgpu.md" }
      ]
    },

    {
      id: "fibgpu-protocole-etat",
      section: "Approche 3 · FibGPU",
      kicker: "Protocole, topologie & état vérifié",
      accent: "gpu",
      title: "Format FIBC v1, preuve < 2 Ko, 0 CU local et état réel",
      subtitle:
        "Séparation stricte entre calcul binaire, certification à faible bande passante et maturité terrain des moteurs natifs.",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="stack">
          <div class="grid-3">
            <div class="card card--gpu">
              <h3 class="card__title"><span>Format binaire &amp; zstd</span> <span class="code-pill">"FIBC" v1</span></h3>
              <ul class="bullet-list">
                <li><strong>En-tête 24 octets LE :</strong> <span class="code-pill">"FIBC"</span>, <span class="code-pill">version=1</span>, <span class="code-pill">n</span>, <span class="code-pill">bitlen</span> + L limbs <span class="code-pill">uint64_le</span> (<span class="code-pill">24 + 8L</span> octets).</li>
                <li><strong>Intégrité :</strong> SHA-256 sur flux décompressé&nbsp;; <span class="code-pill">--zstd</span> RFC 8878 + xxHash64 (<span class="code-pill">zstd -dc</span> ou repli <span class="code-pill">fib_flint</span>).</li>
                <li><strong>Séparation :</strong> <span class="code-pill">--export-dec</span> réservé à <span class="code-pill">cpu-flint</span>&nbsp;; export atomique uniquement après <span class="code-pill">PROOF</span>.</li>
              </ul>
            </div>

            <div class="card card--gpu">
              <h3 class="card__title"><span>Commit-then-challenge</span> <span class="code-pill">&lt; 2 Ko</span></h3>
              <ul class="bullet-list">
                <li><strong>3 lignes JSONL ≤ 2&nbsp;048 o :</strong> <span class="code-pill">COMMIT → CHALLENGE → PROOF</span> (<span class="code-pill">DisallowUnknownFields</span>).</li>
                <li><strong>8 premiers aléatoires :</strong> dans <span class="code-pill">[2⁶², 2⁶³)</span> hors 36 <span class="code-pill">ForbiddenPrimes</span>&nbsp;; 16 résidus + <span class="code-pill">Cassini</span> + <span class="code-pill">doubling</span>.</li>
                <li><strong>Garantie &amp; pont :</strong> <strong>P_miss ≤ 1,60×10⁻⁷²</strong> à 10¹⁰ (0 sur bit isolé) + pont <span class="code-pill">FibCPU</span> (<span class="code-pill">-last-digits 18</span>, parité ≤ 10⁸).</li>
              </ul>
            </div>

            <div class="card card--gpu">
              <h3 class="card__title">Local (0 CU) vs Colab opt-in</h3>
              <ul class="bullet-list">
                <li><strong>Par défaut local :</strong> <span class="code-pill">--target local</span> à <strong>0 CU</strong>&nbsp;; Colab opt-in via WSL (<span class="code-pill">google-colab-cli 0.8.1</span>, <span class="code-pill">--auth=adc</span>, <span class="code-pill">ed25519</span>).</li>
                <li><strong><span class="code-pill">SessionGuard</span> :</strong> arrêt garanti sous 30 s (<span class="code-pill">WithoutCancel</span>)&nbsp;; plafonds <span class="code-pill">0,5 / 5 / 12 / 7,5 CU</span> (arrêt dur 30 CU).</li>
                <li><strong>Diagnostics :</strong> <span class="code-pill">colab doctor --check-mcp</span> (7 contrôles)&nbsp;; codes <span class="code-pill">0/2/3/4/5</span>.</li>
              </ul>
            </div>
          </div>

          <div class="callout callout--warn">
            <strong>Distinction stricte — Porte Go verte vs moteurs natifs non mesurés :</strong>
            La porte Go <span class="code-pill">0 CU</span> est <strong>verte</strong> (couverture <strong>90,2 %</strong> Windows PS 5.1 / <strong>91,4 %</strong> WSL Go 1.27, 0 issue <span class="code-pill">golangci-lint</span>, 0 CVE, 6 vecteurs <span class="code-pill">.fibc</span>). Les moteurs natifs sont prêts en code, mais les campagnes et audits sur cible <strong><span class="code-pill">J0–J3</span></strong> (<span class="code-pill">docs/audits/j0..j3-*.md</span>) ne sont <strong>pas encore exécutés</strong> : aucune latence native ni mesure CU réelle n'est publiée.
          </div>
        </div>
      `,
      notes:
        "Le cœur de la proposition de valeur de FibGPU réside dans la certification sans coût de transfert réseau. " +
        "Un fichier F(n) à 10^10 pèse près d'un gigaoctet en binaire; le rapatrier pour le vérifier détruirait tout gain. " +
        "Le protocole JSONL limite donc chaque message à 2 048 octets : le worker s'engage d'abord sur le SHA-256, bitlen, top18_digits et mod10e18 dans COMMIT; l'orchestrateur tire ensuite 8 nombres premiers aléatoires dans [2^62, 2^63) en excluant 36 ForbiddenPrimes (dont p1, p2 de CUDA NTT et 33 premiers FLINT); le worker réduit ses propres tampons de limbs et renvoie 16 résidus plus Cassini et doubling dans PROOF. " +
        "La probabilité de rater une faute accidentelle est bornée par 1,60×10^-72 à n = 10^10, et nulle pour tout basculement d'un bit isolé. " +
        "Insistons sur l'encadré d'avertissement : aujourd'hui, seule la porte Go 0 CU est vérifiée en exécution (90,2 % Windows, 91,4 % WSL); les benchmarks matériels J0 à J3 de cpu-flint, cuda-cufft et cuda-ntt restent à lancer.",
      sources: [
        { label: "Approche 3 — FibGPU", href: "approche-3-fibgpu.md" }
      ]
    },

    {
      id: "comparaison-perf-verif",
      section: "Analyse comparative",
      kicker: "Échelles, mesures & exactitude",
      accent: "neutral",
      title: "Régimes d'échelle, vérification et repères mesurés",
      subtitle:
        "Du temps de démarrage CLI (≤ 10⁵) au mur de la base 10 (10⁸) puis au régime VRAM ciblé (> 10⁸).",
      layout: "diagram-focus",
      diagramId: "perf-overview",
      html: `
        <div class="stack">
          <div class="callout callout--warn">
            <strong>Mise en garde méthodologique :</strong> les mesures proviennent d'hôtes et de protocoles distincts (micro-benchmarks Linux 2 vCPUs <span class="code-pill">FibCPU</span> vs processus total Win 11 / <span class="code-pill">--time</span> Linux <span class="code-pill">FibPolyglotte</span> vs capacité théorique non mesurée <span class="code-pill">FibGPU</span>) : ne jamais les lire comme un classement sur machine identique.
          </div>
          <div class="grid-3">
            <div class="card">
              <h3 class="card__title">4 régimes d'échelle</h3>
              <p><strong>≤ 10⁵ :</strong> démarrage runtime (5–36 ms). <strong>10⁵–10⁷ :</strong> arithmétique (1,13× GMP). <strong>10⁸ :</strong> base 10 coûte <strong>19×–21×</strong> le binaire (16,5–18,9 s vs 0,882 s). <strong>&gt; 10⁸ :</strong> régime <span class="code-pill">FibGPU</span> à valider.</p>
            </div>
            <div class="card card--emerald">
              <h3 class="card__title">Refus de la tautologie</h3>
              <p>Oracles indépendants partout : 26 goldens itératifs (<span class="code-pill">FibCPU</span>), 2&nbsp;001 termes Binet + Pisano/Cassini (<span class="code-pill">FibPolyglotte</span>), Binet intervalles + 8 défis premiers + pont <span class="code-pill">FibCPU</span> (<span class="code-pill">FibGPU</span>).</p>
            </div>
            <div class="card">
              <h3 class="card__title">Codes de sortie non unifiés</h3>
              <p>Seuls <span class="code-pill">0</span> (succès) et <span class="code-pill">3</span> (exactitude) concordent&nbsp;; <span class="code-pill">2</span> signifie <em>timeout</em> dans <span class="code-pill">FibCPU</span> mais <em>usage</em> dans <span class="code-pill">FibPolyglotte</span>/<span class="code-pill">FibGPU</span> (signaux : <span class="code-pill">130</span> vs <span class="code-pill">5</span>).</p>
            </div>
          </div>
        </div>
      `,
      notes:
        "Le graphique met côte à côte les plages d'indices couvertes (en distinguant nettement ce qui est mesuré de la capacité ciblée non encore mesurée de FibGPU) et les repères vérifiés par environnement sans jamais mélanger les hôtes. " +
        "Quatre régimes se dégagent nettement. Jusqu'à 10^5, le démarrage du processus domine largement (5 à 7 ms en Go/Rust, ~15 ms en Python, ~36 ms en Node) alors que le calcul passe sous la milliseconde. " +
        "Entre 10^5 et 10^7, l'arithmétique grands entiers et la conversion décimale prennent le dessus : à 10^6 sur Linux, Go/Rust/TS sont dans le même ordre de grandeur en calcul pur (5,7 à 8,6 ms), tandis qu'à 10^7 FibCPU arrive à 1,13× de libgmp. " +
        "À 10^8, FibCPU démontre quantitativement la pertinence du choix FIBC v1 de FibGPU : convertir et écrire les 20,9 millions de chiffres coûte 19× à 21× plus cher que le calcul binaire pur (16,5 à 18,9 s contre 0,882 s). " +
        "Notez enfin un point de vigilance transversal : les codes de sortie ne sont pas harmonisés entre les trois sous-projets, à l'exception de 0 et 3.",
      sources: [
        { label: "Analyse comparative", href: "analyse-comparative-et-decision.md" }
      ]
    },

    {
      id: "synergies-limites",
      section: "Analyse comparative",
      kicker: "Bilan transversal du monorepo",
      accent: "neutral",
      title: "Convergences, divergences, synergies et limites d'intégration",
      subtitle:
        "Ce qui circule déjà entre les trois laboratoires, ce qui reste à unifier et les dettes structurelles assumées.",
      layout: "cards",
      diagramId: null,
      html: `
        <div class="grid-2">
          <div class="card card--emerald">
            <div class="card__meta"><span class="badge badge--ok">Convergences vérifiées</span></div>
            <h3 class="card__title">Motifs partagés entre laboratoires</h3>
            <ul class="bullet-list">
              <li><strong>Algorithmique :</strong> Takahashi 2 carrés adopté dans <span class="code-pill">FibCPU</span>, <span class="code-pill">FibPolyglotte</span> (Go/Rust/Py) et les 3 moteurs <span class="code-pill">FibGPU</span>.</li>
              <li><strong>Garde mécanique :</strong> bijection <span class="code-pill">arch_test.go</span> reprise de <span class="code-pill">FibCPU</span> (47 arêtes) vers <span class="code-pill">FibGPU</span> (9 arêtes).</li>
              <li><strong>Outillage &amp; CLI :</strong> <span class="code-pill">tools.env</span> aligné (<span class="code-pill">golangci-lint@v2.15.0</span>, <span class="code-pill">govulncheck@v1.7.0</span>)&nbsp;; parsing manuel + sonde <span class="code-pill">2&gt;&amp;-</span> repris de <span class="code-pill">FibPolyglotte</span>.</li>
            </ul>
          </div>

          <div class="card">
            <div class="card__meta"><span class="badge badge--cpu">Divergences assumées</span></div>
            <h3 class="card__title">Compromis dictés par l'échelle</h3>
            <ul class="bullet-list">
              <li><strong>Base 10 :</strong> systématique (<span class="code-pill">FibPolyglotte</span>), paresseuse O(1) (<span class="code-pill">FibCPU</span>), retirée via <span class="code-pill">"FIBC"</span> (<span class="code-pill">FibGPU</span>).</li>
              <li><strong>Dépendances :</strong> ciblées (<span class="code-pill">FibCPU</span>), 0 runtime Go/TS/Py (<span class="code-pill">FibPolyglotte</span>), 0 dép. Go mais natif C/CUDA (<span class="code-pill">FibGPU</span>).</li>
              <li><strong>Parallélisme :</strong> 3 niveaux (<span class="code-pill">FibCPU</span>), exclu par <span class="code-pill">ADR-0004</span> (<span class="code-pill">FibPolyglotte</span>), AVX2 + GPU VRAM (<span class="code-pill">FibGPU</span>).</li>
            </ul>
          </div>

          <div class="card card--gpu">
            <div class="card__meta"><span class="badge badge--gpu">Synergies inter-projets</span></div>
            <h3 class="card__title">Pont actif &amp; pistes prioritaires</h3>
            <ul class="bullet-list">
              <li><strong>Existant :</strong> pont lecture seule <span class="code-pill">FibGPU → FibCPU</span> (<span class="code-pill">-last-digits 18</span>, <span class="code-pill">verify --parity ≤ 10⁸</span>, 26 goldens).</li>
              <li><strong>CI racine 0 CU :</strong> workflow <span class="code-pill">.github/workflows/</span> filtré par chemins pour les 3 portes locales.</li>
              <li><strong>Boucle expérimentale :</strong> bench commun <span class="code-pill">FibCPU</span> vs <span class="code-pill">cpu-flint</span> à 10⁸, export <span class="code-pill">"FIBC"</span> dans <span class="code-pill">FibCPU</span>, linter Python + A/B <span class="code-pill">--time</span> dans <span class="code-pill">FibPolyglotte</span>.</li>
            </ul>
          </div>

          <div class="card">
            <div class="card__meta"><span class="badge badge--warn">Limites &amp; dette</span></div>
            <h3 class="card__title">Freins d'intégration du monorepo</h3>
            <ul class="bullet-list">
              <li><strong>CI &amp; historique :</strong> aucune CI racine active (<span class="code-pill">FibCPU/.github</span> inactif ici)&nbsp;; historique <span class="code-pill">v3–v5</span>, <span class="code-pill">PRD.md</span> et issues dans les dépôts d'origine.</li>
              <li><strong>Coûts structurels :</strong> duplication ×4 + 70 gardes internes (<span class="code-pill">FibPolyglotte</span>)&nbsp;; <span class="code-pill">go:linkname</span> (<span class="code-pill">FibCPU</span>).</li>
              <li><strong>Coût du zéro dép. :</strong> 994 LOC de parsing CLI, <span class="code-pill">zstd</span> externe et build statique FLINT 3.6.0 dans <span class="code-pill">FibGPU</span>.</li>
            </ul>
          </div>
        </div>
      `,
      notes:
        "Malgré leur séparation physique, les trois laboratoires se sont fortement enrichis mutuellement. " +
        "Takahashi à deux carrés, la garde mécanique du graphe d'imports arch_test.go, l'épinglage tools.env et la discipline CLI (dont la sonde de descripteur stderr fermé 2>&-) ont voyagé d'un sous-projet à l'autre. " +
        "Les divergences observées ne sont pas des accidents : elles découlent directement de l'échelle ciblée — en particulier le sort réservé à la base 10 et au parallélisme. " +
        "Côté limites d'intégration, la priorité la plus rentable serait d'ajouter un workflow GitHub Actions à la racine du monorepo exécutant uniquement les portes 0 CU filtrées par dossier, puis de boucler le premier point de comparaison directe sur hôte Linux identique entre FibCPU (Go pur et GMP) et FibGPU (cpu-flint) à N = 10^8.",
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
        "Sélectionnez un profil ci-dessous pour afficher les cas d'usage, la commande de démarrage vérifiée et les compromis.",
      layout: "decision",
      diagramId: "decision-flow",
      html: `
        <div class="decision-picker">
          <button type="button" class="decision-btn" data-target="cpu" aria-pressed="true">Approche 1 · FibCPU</button>
          <button type="button" class="decision-btn" data-target="poly" aria-pressed="false">Approche 2 · FibPolyglotte</button>
          <button type="button" class="decision-btn" data-target="gpu" aria-pressed="false">Approche 3 · FibGPU</button>

          <div class="decision-panel" data-panel="cpu">
            <div class="card__meta"><span class="badge badge--cpu">FibCPU / FibCalc v5.1.0</span> <span class="badge badge--ok">Prêt · 93,3 % couv.</span></div>
            <h3 class="card__title">Calcul CPU autonome jusqu'à N ≤ 10⁸, TUI et mode modulaire</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> calcul local rapide (<span class="code-pill">0,882 s</span> nu à 10⁸ sur 2 vCPUs), <span class="code-pill">-last-digits K</span> en O(K), Clean Architecture Go (22 paquets / 47 arêtes, 15 ADR, PGO).</li>
              <li><strong>Compromis :</strong> conversion décimale coûteuse à 10⁸ (16,5–18,9 s)&nbsp;; limité à la RAM d'un nœud (~14,6 Go estimés à 10⁹)&nbsp;; <span class="code-pill">go:linkname</span> par défaut (<span class="code-pill">-tags purego</span> disponible).</li>
            </ul>
            <pre><code>cd FibCPU
go build -o fibcalc ./cmd/fibcalc &amp;&amp; ./fibcalc -n 100 -c
# Porte qualité : bash scripts/check.sh (ou .\\scripts\\check.ps1)</code></pre>
          </div>

          <div class="decision-panel" data-panel="poly" hidden>
            <div class="card__meta"><span class="badge badge--poly">FibPolyglotte / Fib</span> <span class="badge badge--ok">Prêt · 414 tests</span></div>
            <h3 class="card__title">Portabilité polyglotte, contrat exact et latence CLI bout en bout</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> comparer Go, Rust, TypeScript et Python sans code partagé, étudier une démarche TDD/contrat (oracle <span class="code-pill">b000045.txt</span>, différentiel) et mesurer la latence CLI (A/B <span class="code-pill">--contre REF</span>).</li>
              <li><strong>Compromis :</strong> plafonné à <span class="code-pill">N ≤ 10⁶</span> (<span class="code-pill">10⁴</span> en liste), sans parallélisme ni GMP&nbsp;; duplication ×4 et 70 gardes <span class="code-pill">PERF</span> couplées aux détails internes&nbsp;; pas de linter dans <span class="code-pill">check:py</span>.</li>
            </ul>
            <pre><code>cd FibPolyglotte
npm install &amp;&amp; npm run contract
# Portes : npm run check · npm run bench · npm run differentiel</code></pre>
          </div>

          <div class="decision-panel" data-panel="gpu" hidden>
            <div class="card__meta"><span class="badge badge--gpu">FibGPU</span> <span class="badge badge--warn">Go 0 CU vert · J0–J3 à exécuter</span></div>
            <h3 class="card__title">F(n) massif (10⁸ à 2,227×10¹¹), format FIBC v1 et preuve &lt; 2 Ko</h3>
            <ul class="bullet-list">
              <li><strong>Cas d'usage :</strong> produire et certifier un F(n) massif en binaire (<span class="code-pill">"FIBC"</span> v1 + <span class="code-pill">--zstd</span>), exploiter AVX2 (FLINT 3.6.0) ou CUDA (<span class="code-pill">cuda-ntt</span> 2×64 bits), ou Colab opt-in sous <span class="code-pill">SessionGuard</span>.</li>
              <li><strong>Compromis :</strong> audits natifs <span class="code-pill">J0–J3</span> non encore exécutés&nbsp;; compilation statique FLINT 3.6.0 et CUDA 13.0 requise&nbsp;; Colab dépend de WSL Ubuntu 24.04 + <span class="code-pill">google-colab-cli 0.8.1</span>&nbsp;; TPU exclus.</li>
            </ul>
            <pre><code>cd FibGPU
go build -trimpath -o build/fibgpu ./cmd/fibgpu
./build/fibgpu verify --no-fibcpu contracts/fib_94.fibc
# Porte 0 CU : .\\scripts\\check.ps1 · make check · make check-wsl</code></pre>
          </div>
        </div>
      `,
      notes:
        "Pour conclure, cette diapositive interactive résume l'arbre de décision opérationnel du monorepo. " +
        "Choisissez FibCPU dès que vous voulez un binaire Go autonome déjà mesuré jusqu'à N = 10^8, un mode modulaire -last-digits K en mémoire O(K), un tableau de bord TUI ou un modèle de Clean Architecture durcie. " +
        "Choisissez FibPolyglotte pour étudier la portabilité comportementale entre quatre écosystèmes sous contrat strict à l'octet près, ou pour mesurer des écarts de latence CLI de quelques millisecondes en A/B apparié jusqu'à N = 10^6. " +
        "Choisissez FibGPU lorsque l'objectif dépasse N = 10^8 en format binaire FIBC v1 avec preuve commit-then-challenge de moins de 2 Ko sur Linux AVX2 ou GPU NVIDIA (local ou Colab opt-in), tout en gardant à l'esprit que les jalons de mesure matérielle J0 à J3 constituent la prochaine étape terrain.",
      sources: [
        { label: "Analyse comparative et décision", href: "analyse-comparative-et-decision.md" },
        { label: "Vue d'ensemble (README.md)", href: "README.md" }
      ]
    }
  ];
})();

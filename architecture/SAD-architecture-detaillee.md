# Document d'architecture de solution (SAD) exhaustif — Monorepo `agbruneau/Fibonacci`

> **Dossier d'architecture globale (SAD)** · [SAD condensé](README.md) · **SAD exhaustif (ici)** · [SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)

*Structuré selon le chapitre 17 (« Solution Architecture Document ») du **Solutions Architect's Handbook** (4e édition) et consolidant l'architecture détaillée des trois laboratoires du monorepo [`agbruneau/Fibonacci`](../README.md) (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`), la suite consolidée multi-approches ([`tests/`](../tests/README.md)), le [Web Cockpit (`cockpit/`)](../cockpit/README.md) en design system **Black Dark Blueprint** et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html). Une version imprimable et vectorielle est disponible dans [`SAD-architecture-detaillee.pdf`](SAD-architecture-detaillee.pdf) (générée par [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs)).*

## Table des matières

- [1. Objectif du SAD (*Purpose of the SAD*)](#1-objectif-du-sad-purpose-of-the-sad)
- [2. Vues architecturales du SAD (*Views of the SAD*)](#2-vues-architecturales-du-sad-views-of-the-sad)
- [3. Structure du SAD (*Structure of the SAD*)](#3-structure-du-sad-structure-of-the-sad)
  - [3.1 Vue d'ensemble de la solution (*Solution overview*)](#31-vue-densemble-de-la-solution-solution-overview)
  - [3.2 Contexte d'affaires (*Business context*)](#32-contexte-daffaires-business-context)
  - [3.3 Vue conceptuelle de la solution (*Conceptual solution overview*)](#33-vue-conceptuelle-de-la-solution-conceptual-solution-overview)
  - [3.4 Architecture détaillée de la solution (*Solution architecture*)](#34-architecture-détaillée-de-la-solution-solution-architecture)
    - [3.4.1 Architecture de l'information (*Information architecture*)](#341-architecture-de-linformation-information-architecture)
    - [3.4.2 Architecture applicative (*Application architecture*)](#342-architecture-applicative-application-architecture)
      - [Approche 1 — FibCalc (`FibCPU/`, `ADR-0016`)](#approche-1--fibcalc-fibcpu-adr-0016)
      - [Approche 2 — Fib (`FibPolyglotte/`, `ADR-0006`)](#approche-2--fib-fibpolyglotte-adr-0006)
      - [Approche 3 — FibGPU (`FibGPU/`, protocole v2)](#approche-3--fibgpu-fibgpu-protocole-v2)
      - [Couche transversale — Suite de tests consolidée (`tests/`)](#couche-transversale--suite-de-tests-consolidée-tests)
      - [Interface locale — Web Cockpit (`cockpit/`) et Atlas interactif (`architecture/atlas/`)](#interface-locale--web-cockpit-cockpit-et-atlas-interactif-architectureatlas)
    - [3.4.3 Architecture des données (*Data architecture*)](#343-architecture-des-données-data-architecture)
    - [3.4.4 Architecture d'intégration (*Integration architecture*)](#344-architecture-dintégration-integration-architecture)
    - [3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)](#345-architecture-dinfrastructure-infrastructure-architecture)
    - [3.4.6 Architecture de sécurité (*Security architecture*)](#346-architecture-de-sécurité-security-architecture)
  - [3.5 Livraison et déploiement de la solution (*Solution delivery*)](#35-livraison-et-déploiement-de-la-solution-solution-delivery)
  - [3.6 Gestion opérationnelle et cycle de vie (*Solution management*)](#36-gestion-opérationnelle-et-cycle-de-vie-solution-management)
  - [3.7 Annexes (*Appendix*)](#37-annexes-appendix)
    - [Annexe A — Synthèse comparative transversale et synergies](#annexe-a--synthèse-comparative-transversale-et-synergies)
    - [Annexe B — Guide et matrice de décision opérationnels](#annexe-b--guide-et-matrice-de-décision-opérationnels)
    - [Annexe C — Registre complet des 23 ADR](#annexe-c--registre-complet-des-23-adr)
    - [Annexe D — Glossaire technique et registre complet des sources internes](#annexe-d--glossaire-technique-et-registre-complet-des-sources-internes)

---

## 1. Objectif du SAD (*Purpose of the SAD*)

Ce document d'architecture de solution (**SAD**) constitue la référence technique exhaustive du monorepo [`agbruneau/Fibonacci`](../README.md). Structuré selon le chapitre 17 (*Solution Architecture Document*) du *Solutions Architect's Handbook* (4e édition), il consolide, complète et articule les décisions d'architecture des trois laboratoires coexistant dans le dépôt — [`FibCPU/`](../FibCPU/README.md) (**FibCalc**, `ADR-0016`), [`FibPolyglotte/`](../FibPolyglotte/README.md) (**Fib**, `ADR-0006`) et [`FibGPU/`](../FibGPU/README.md) (protocole v2, Colab durci) — désormais unifiés sur un contrat **100 % binaire (`"FIBC"` v1 + notation scientifique `O(1)`)**, vérifiés de bout en bout par la [suite consolidée `tests/`](../tests/README.md) (`0 CU`) et pilotés localement par le [Web Cockpit (`cockpit/`)](../cockpit/README.md) et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html).

### Mandat et objectifs opérationnels

Le SAD poursuit quatre objectifs concrets :

1. **Aligner la vision sur les trois approches et leur convergence binaire** : expliciter pourquoi le dépôt maintient trois laboratoires autonomes autour du calcul exact de $F(n)$ tout en les faisant converger sur le format `"FIBC"` v1 et la notation scientifique `O(1)` sans base 10.
2. **Verrouiller les frontières et invariants du monorepo** : spécifier l'isolation stricte des trois sous-projets, le pont oracle en lecture seule (`FibGPU` → `FibCPU`), la couche boîte noire transversale (`tests/` + `scripts/test-consolidated.{ps1,sh}`, `0 CU`), le pilotage local sécurisé (`cockpit/`, `127.0.0.1:8765`, `0 CU`, `AGENTS.md`) ainsi que les gardes mécanisées qui les font respecter.
3. **Fonder chaque décision sur des faits vérifiables** : rattacher chaque choix de conception aux fichiers sources, aux **23 ADR** (*Architecture Decision Records*) du dépôt, à [`AGENTS.md`](../AGENTS.md) et aux mesures réellement exécutées (`1M..10B` sur station locale `0 CU`, campagne Colab `A100`/`L4`/`T4` et portes Go/Vitest/Playwright du Web Cockpit), sans extrapolation.
4. **Fournir un référentiel de gouvernance et d'orientation** : servir de point d'entrée normalisé pour les revues d'architecture, les audits qualité, l'intégration de contributions et le choix de l'approche appropriée selon le cas d'usage.

### Portée et positionnement documentaire

Ce document couvre l'ensemble du monorepo [`agbruneau/Fibonacci`](../README.md) dans son état vérifié sur disque. Il coexiste avec deux niveaux documentaires complémentaires qu'il ne remplace pas :

| Niveau documentaire | Artefacts du dossier `architecture/` | Rôle spécifique |
|---|---|---|
| **Synthèse de navigation** | [SAD condensé (`README.md`)](README.md) | Vue rapide et point d'entrée de lecture du dossier d'architecture globale. |
| **SAD exhaustif (ce document)** | `SAD-architecture-detaillee.md` *(ce fichier)* et [sa version PDF éditoriale](SAD-architecture-detaillee.pdf) | Spécification complète des 8 vues du chapitre 17, incluant l'inventaire des paquets, arêtes, moteurs, protocoles, suite consolidée `tests/`, **Web Cockpit** (Black Dark Blueprint / MWG), Atlas, mesures `1M..10B`, sécurité et registre des 23 ADR. |
| **Fiches d'approches & analyse** | [Approche 1 — FibCPU](approche-1-fibcpu.md), [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md), [Approche 3 — FibGPU](approche-3-fibgpu.md), [Analyse comparative et décision](analyse-comparative-et-decision.md) | Fiches autonomes consultables par sous-projet et guide comparatif transversal. |
| **Support de présentation & Atlas** | [Présentation interactive (`presentation.html`)](presentation.html) et [Atlas interactif (`atlas/index.html`)](atlas/index.html) | Deck autonome hors ligne en **13 diapositives** (7 diagrammes SVG, thème Black Dark Blueprint + HC AAA) et portail Atlas **100 % hors ligne** (**5 diagrammes Archify** + **5 diagnostics Code Analysis**, intégré dans Web Cockpit). |
| **Documentation interne & gouvernance** | [`AGENTS.md`](../AGENTS.md), [`cockpit/README.md`](../cockpit/README.md), [`FibCPU/docs/architecture/README.md`](../FibCPU/docs/architecture/README.md), [`FibPolyglotte/CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`FibGPU/CONTEXT.md`](../FibGPU/CONTEXT.md), [`tests/README.md`](../tests/README.md) | Politique frontend MWG/Black Dark Blueprint et spécifications opérationnelles propres à chaque module. |

### Auditoires cibles

- **Propriétaire et architecte de solution** : arbitrage entre les trois approches, suivi des invariants du monorepo, gouvernance des 23 ADR et priorisation de la feuille de route.
- **Développeurs (Go, Rust, TypeScript, Python, C17, C++20/CUDA)** : compréhension précise des couches, arêtes autorisées, *seams*, interfaces, contrats `"FIBC"` v1 et conventions de test avant toute modification.
- **Ingénieurs performance et calcul scientifique** : analyse des compromis algorithmiques (Takahashi, matrices symétriques / Strassen, Lucas, Schönhage-Strassen, NTT binaires Go/Rust/TS, FLINT `mpn`, `cuFFT` FP64, NTT CUDA 2×64 bits + CRT) et mise à l'échelle `1M..10B`.
- **Opérateurs, responsables sécurité et maîtrise des coûts cloud** : déploiement local vs conteneur `distroless` vs WSL2 vs Google Colab opt-in (`0 CU` par défaut), modèle de menace, chaîne d'approvisionnement et garde-fous anti-orphelins.
- **Auditeurs qualité et QA** : traçabilité des exigences, des oracles non tautologiques, des portes qualité locales et de la suite consolidée multi-approches (`tests/`).

### Critères de lecture factuelle (mesuré vs capacité de conception)

Tout au long de ce SAD, deux règles de lecture s'appliquent sans exception :

1. **Séparation stricte entre *mesuré* et *capacité de conception*** :
   - Sont qualifiés de **vérifiés et mesurés** les résultats réellement exécutés sur matériel : micro-benchmarks `FibCPU v5.1.0` (`2026-12-04`, 2 vCPUs) et montée à `10B` `ADR-0016` (`2026-12-08`, station 24 threads), bancs `FibPolyglotte` (`ADR-0005` et `ADR-0006` listes binaires), moteurs natifs `FibGPU` `cpu-flint`/`cuda-ntt`/`cuda-cufft` en WSL2 sur RTX 5080 (`0 CU`) et campagne Colab `A100`/`L4`/`T4` (`2,53 CU`), ainsi que la **suite consolidée `tests/` (`1M..10B`, 11 cibles sur même hôte, `0 CU`)**.
   - Relève de la **capacité de conception (non encore mesurée sur matériel)** la plage **`100B..2,227 × 10^11`** sur GPU `G4` (96 Go) / `H100` en décomposition mixte $3 \cdot 2^{30}$ (`~80,76 Go` VRAM) : les cubins `sm_90`/`sm_120`, les `static_assert` et `test_vram_scale` sont vérifiés, mais `G4`/`H100` étaient indisponibles sur le backend Colab.
2. **Distinction explicite des cadres de mesure** : les temps wall-to-wall de `tests/` (mesurés sur la **même station** en flux `"FIBC"` v1 complet incluant démarrage et pont `wsl -e`) sont distingués des temps `compute_ms` purs et des sessions chaudes Google Colab.

---

## 2. Vues architecturales du SAD (*Views of the SAD*)

Conformément au chapitre 17 du *Solutions Architect's Handbook*, l'architecture du monorepo est projetée selon **huit vues complémentaires**. Chaque vue isole les préoccupations d'un groupe de parties prenantes et renvoie vers les artefacts faisant autorité dans le dépôt.

| # | Vue architecturale | Parties prenantes principales | Préoccupations et décisions couvertes | Section SAD | Artefacts sources de référence dans le dépôt |
|---|---|---|---|---|---|
| **V1** | **Contextuelle & métier** (*Business & Overview*) | Commanditaire, architecte de solution, nouveaux contributeurs | Raison d'être du problème canonique $F(n)$, convergence 100 % binaire, objectifs des 3 laboratoires et de `tests/`, exigences fonctionnelles et NFR. | § 3.1, § 3.2 | [`README.md`](../README.md), [`LICENSE`](../LICENSE), [`NOTICE`](../NOTICE), [`architecture/README.md`](README.md), [`tests/README.md`](../tests/README.md) |
| **V2** | **Conceptuelle** (*Conceptual*) | Architecte de solution, réviseurs d'architecture | Découpage en 3 silos autonomes + couche transversale `tests/`, invariant `MonorepoIsolation`, pont oracle binaire `FibGPU` → `FibCPU`, principes et divergences. | § 3.3 | [Analyse comparative](analyse-comparative-et-decision.md), [`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), [`FibGPU/docs/adr/0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md) |
| **V3** | **Information** (*Information*) | Architecte, développeurs, auditeurs | Taxonomie des 5 classes d'information (paramètres, résultats `"FIBC"` v1 / `sci` `O(1)`, preuves JSONL v2 & modulaires, oracles indépendants, gouvernance **23 ADR**). | § 3.4.1 | [`FibCPU/internal/fibc/`](../FibCPU/internal/fibc/), [`FibPolyglotte/CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`FibGPU/internal/protocol/`](../FibGPU/internal/protocol/), [`tests/fibc/`](../tests/fibc/) |
| **V4** | **Applicative** (*Application*) | Développeurs Go, Rust, TS/React, Python, C17, C++20/CUDA | Clean Architecture `FibCPU` (**23 paquets / 48 arêtes**), 4 bases isolées `FibPolyglotte` (`77` `PERF-*`), orchestrateur `FibGPU` (9 paquets / 9 arêtes, **10 invariants**) + 3 moteurs natifs, module `tests/` (4 paquets) et **Web Cockpit (`cockpit/`, 20 paquets Go, SPA React 19 Black Dark Blueprint 7/12 vues) + Atlas (`architecture/atlas/`)**. | § 3.4.2 | [Approche 1](approche-1-fibcpu.md), [Approche 2](approche-2-fibpolyglotte.md), [Approche 3](approche-3-fibgpu.md), [`cockpit/README.md`](../cockpit/README.md), [`AGENTS.md`](../AGENTS.md), [`tests/README.md`](../tests/README.md) |
| **V5** | **Données** (*Data*) | Ingénieurs performance et calcul scientifique | Convergence binaire `"FIBC"` v1 (mono- et multi-trames streaming), notation `sci` `O(1)` sans `float64`, `--zstd`, jeux d'oracles (`fibonacci_golden.json`, `oracle.fibc`, `vectors.json`), profil JSON v5, et stockage local Web Cockpit (`JSONLStore .bak`, `SQLite` WAL, `FileStore os.Root`, `manifest.json`). | § 3.4.3 | [`FibGPU/internal/fibc/format.go`](../FibGPU/internal/fibc/format.go), [`FibCPU/docs/CALIBRATION.md`](../FibCPU/docs/CALIBRATION.md), [`cockpit/internal/store/jsonl.go`](../cockpit/internal/store/jsonl.go), [`architecture/atlas/manifest.json`](atlas/manifest.json) |
| **V6** | **Intégration** (*Integration*) | Architecte, ingénieurs CLI et protocoles | Protocole JSONL v2 `< 2 Ko`, contrats CLI (**549 tests** `FibPolyglotte`, `FM-01`–`FM-28` `FibGPU`), pont SHA-256 `FibGPU` → `FibCPU`, intégration boîte noire `tests/runner`, API Web Cockpit (**42 REST + 2 SSE**, `16` événements SSE, `16` `ErrorActionID`), pont thème `fibonacci:theme-sync` et durcissements Colab (`3941b4e`). | § 3.4.4 | [`FibGPU/internal/protocol/messages.go`](../FibGPU/internal/protocol/messages.go), [`cockpit/internal/api/server.go`](../cockpit/internal/api/server.go), [`cockpit/internal/api/sse.go`](../cockpit/internal/api/sse.go), [`architecture/atlas/app.js`](atlas/app.js) |
| **V7** | **Infrastructure & sécurité** (*Infrastructure & Security*) | Opérateurs, responsables sécurité et budgets cloud | **Infrastructure (§ 3.4.5)** : cibles OS/CPU/GPU, Docker `distroless`, WSL2 AVX2 + CUDA 13.0, Colab opt-in, Web Cockpit `127.0.0.1:8765` et tableau direct `1M..10B` (`0 CU`). **Sécurité (§ 3.4.6)** : modèle de menace, chaîne d'approvisionnement, `0 CU` strict, durcissement `SEC-NET/EXEC/FS/CU`, CSP `style-src 'self'`, `os.Root`, ADC 4 scopes et `classifyExitZeroStderrAuth`. | § 3.4.5, § 3.4.6 | [`FibCPU/Dockerfile`](../FibCPU/Dockerfile), [`cockpit/internal/api/security.go`](../cockpit/internal/api/security.go), [`cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go), [`FibGPU/docs/colab-antigravity-setup.md`](../FibGPU/docs/colab-antigravity-setup.md) |
| **V8** | **Livraison & exploitation** (*Delivery & Management*) | Mainteneurs, QA, responsables qualité | Chaînes de build, portes locales, lanceurs `scripts/test-consolidated.{ps1,sh}` & `scripts/cockpit.{ps1,sh}`, portes Vitest (`19/102`), Playwright (`4/11`) et Atlas (`verify-atlas-portal.mjs`), lacune CI racine, gouvernance des **23 ADR** + `AGENTS.md`, observabilité et cycle de vie de la dette. | § 3.5, § 3.6 | [`FibCPU/scripts/check.sh`](../FibCPU/scripts/check.sh), [`FibPolyglotte/package.json`](../FibPolyglotte/package.json), [`FibGPU/scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh), [`cockpit/Makefile`](../cockpit/Makefile), [`scripts/cockpit.ps1`](../scripts/cockpit.ps1) |

---

## 3. Structure du SAD (*Structure of the SAD*)

### 3.1 Vue d'ensemble de la solution (*Solution overview*)

#### Thèse autour du problème canonique $F(n)$

Le monorepo [`agbruneau/Fibonacci`](../README.md) réunit trois laboratoires d'ingénierie logicielle — et un module transversal de validation croisée (`tests/`) — autour d'un problème volontairement minimal : **calculer exactement le $n$-ième terme de la suite de Fibonacci $F(n)$**, parce qu'il concentre quatre propriétés discriminantes :

1. **Exactitude vérifiable sans ambiguïté** : chaque bit de $F(n)$ est mathématiquement unique et contrôlable indépendamment par des tables oracles (`fibonacci_golden.json`, `oracle.fibc`), hachage SHA-256 en streaming sur `"FIBC"` v1 ou identités algébriques exactes (récurrence, doublement, Cassini, divisibilité, 8 défis premiers aléatoires).
2. **Pluralité algorithmique mesurable** : une spécification simple met en compétition $O(n)$ itératif, $O(\log n)$ opérations grands entiers (Fast Doubling de Takahashi/GMP à 2 carrés par bit, matrices symétriques / Strassen-Winograd, Lucas) et multiplications asymptotiques (Karatsuba, FFT Schönhage-Strassen récursive, NTT binaires multi-cœurs Go/Rust/TS, FLINT AVX2, `cuFFT` FP64 R2C, NTT CUDA 2×64 bits + CRT).
3. **Croissance linéaire de la charge et élimination du mur décimal** : la longueur binaire $B(n) \approx 0{,}69424 \cdot n$ bits fait apparaître quatre régimes successifs :
   - **$n \le 10^5$** : le **temps de démarrage du runtime** domine (`~5–11 ms` Go/Rust, `~22–41 ms` Python, `~40–44 ms` Node).
   - **$10^6 \le n \le 10^8$** : l'arithmétique grands entiers, le parallélisme CPU (`FibCPU` `27,7 ms` à `10M` / `135,5 ms` à `100M` wall ; `cpu-flint` `6,93 ms` / `56,70 ms` compute) et le compromis Karatsuba (`poly:py` `732,8 ms` à `10M`) gouvernent le temps de réponse.
   - **$10^9 \le n \le 10^{10}$ (`1B`–`10B`)** : grâce à l'élimination totale de la base 10 dans les trois modules (`"FIBC"` v1 ~868 Mo à `10B` + `sci` `O(1)`), la compétition porte directement sur le débit binaire et la mémoire : **`cuda-ntt` atteint `477 ms` (`1B`) et `963 ms` compute / `1,43 s` wall (`10B`) sur RTX 5080 avec `141,1 MiB` de RAM hôte** (et `781 ms` sur `A100 cuda-cufft`), devant `cpu-flint` (`6,70 s` / `9,38 s`), `FibCPU` (`8,80 s` / `13,56 s`, `gc=0`), `poly:rust` (`19,23 s`) et `poly:go` (`21,93 s`).
   - **$n > 10^{10}$** (capacité de conception jusqu'à $2{,}227 \times 10^{11}$) : l'extension mixte radix-3 $3 \cdot 2^{30}$ de `cuda-ntt` (`~80,76 Go` VRAM sur `G4` 96 Go) vise la tranche `100B..2,227 × 10^11` sans jamais transférer les gigaoctets de $F(n)$ pendant la certification (`< 2 Ko`).
4. **Visibilité immédiate des compromis d'architecture** : tout surcoût de couche, d'analyseur CLI, de sérialisation, de GC ou de dépendance externe est isolé et mesurable.

#### Séparation volontaire des trois laboratoires

Le monorepo refuse délibérément de fusionner ses trois sous-projets en un outil unique :

- Unir `FibPolyglotte/` avec un noyau partagé détruirait son mandat expérimental ([`ADR-0001`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) : trois langages ne seraient plus que des adaptateurs FFI.
- Intégrer des moteurs C17/FLINT/CUDA et des passerelles Colab directement dans `FibCPU/` casserait son identité de binaire Go pur autonome (`go build` sans chaîne native) et son graphe Clean Architecture verrouillé à **48 arêtes**.
- Imposer la pile TUI, la calibration et les dépendances Go de `FibCPU/` dans l'orchestrateur de `FibGPU/` violerait `ZeroThirdPartyDeps`.

La coexistence en silos autonomes unifiés par un **format d'échange commun (`"FIBC"` v1 + `sci` `O(1)`)** et vérifiés par un **module transversal dédié (`tests/`)** procure le meilleur des deux mondes : isolation stricte et parité certifiée bit-à-bit jusqu'à `10B`.

#### Tableau synoptique exhaustif des trois approches et de la suite consolidée

| Critère | Approche 1 — `FibCPU/` (FibCalc) | Approche 2 — `FibPolyglotte/` (Fib) | Approche 3 — `FibGPU/` | Transversal — `tests/` |
|---|---|---|---|---|
| **Origine & jalon** | `FiboGo@6b51364` + `v5.1.0` + **`ADR-0016`** + `"FIBC"` v1 | `FiboPolyGlotte@18877d5` + **`ADR-0005`** + **`ADR-0006`** | Natif monorepo · **Protocole v2** + campagne `10B` | Natif monorepo · **Module consolidé `0 CU`** |
| **Licence** | Apache 2.0 (`bigfft` BSD-3-Clause, [`FibCPU/NOTICE`](../FibCPU/NOTICE)) | Apache 2.0 ([`LICENSE`](../LICENSE)) | Apache 2.0 ([`LICENSE`](../LICENSE)) | Apache 2.0 ([`LICENSE`](../LICENSE)) |
| **Langages & dépendances** | Go `1.26.1+` (Bubble Tea, `gopsutil/v4`, `gopter`, `gmp` optionnel) | Go `1.26+`, Rust `2024` (`num-bigint 0.5.1`), TS/Node, Python `3.12+` | Go `1.26` (**0 dép. tierce**) + C17 (FLINT `3.6.0`/GMP/MPFR statiques) + C++20/CUDA `13.0` | Go `1.26+` (**0 dép. tierce**) + scripts PowerShell/Bash |
| **Style architectural** | Clean Architecture : **23 paquets**, **48 arêtes** verrouillées | **4 bases isolées** à **2 *seams***, **0 code partagé** | Orchestrateur Go (**9 paquets**, **9 arêtes**, **10 invariants**) + workers JSONL v2 | Harnais boîte noire **4 paquets** (`fibc`, `runner`, `conformance`, `highvalue`) |
| **Algorithmes clés** | Takahashi (`fast`), Matrix symétrique / Strassen, `fft`, `gmp`, `bigfft` + `largeWordPools` + `parallelSteal` | `iterative`, `matrix`, `fast` ; NTT binaires `2^32` (Go/Rust) et `2^26` (TS) ; Python 100 % `int` Karatsuba | Takahashi sur `cpu-flint` AVX2, `cuda-cufft` FP64 R2C, `cuda-ntt` 2×64b + radix-3 + CRT | Validation croisée **11 cibles** + `fibgpu verify`, 8 premiers `FastDoublingModUint64` |
| **Plage & listes** | Vérifié jusqu'à **`10B`** (`8,80 s` Win, `gc=0`) ; `-list` / `-range` streaming | **`MAX_TERM = 10B`** (Go/Rust/TS NTT ; Py `<= 10M`), **`MAX_LIST = 100 000`** streaming | Vérifié **`10B`** (`1,43 s` wall RTX 5080, `781 ms` A100) ; `list` streaming ; cible `2,227e11` (`G4`) | Paliers `standard` (`1M`/`10M`), `high` (`+ 100M`/`1B`), `extreme` (`+ 10B` streaming `O(1)` RAM) |
| **Sortie nominale** | `-format none\|bin\|sci`, `-precision 1..34`, TUI (zéro base 10) | `--format bin\|exp\|none`, `--exp`, `--precision 1..34` (zéro base 10) | `"FIBC"` v1 (+ `--zstd`), `sci` `O(1)`, JSON `schema_version = 2` (zéro base 10) | Rapports optionnels doubles `.json` + `.md` (`FIB_REPORT_PATH`) |
| **Gouvernance ADR** | **16 ADR** (`0001`–`0016`) | **6 ADR** (`0001`–`0006`) | **1 ADR** (`0001-architecture.md` `D1`–`D13`) | Adossé au contrat commun `"FIBC"` v1 + `0 CU` |
| **État vérifié** | Couv. **93,1 %** WSL2 / **93,3 %** Win, `943` tests, `6` fuzzers, `10B` certifié | **549 tests** contrat, `77` `PERF-*`, `oracle.fibc`, vert Win 11 | Couv. **90,4 %** Win / **90,9 %** WSL, `118` tests, `28/28` `FM`, `87/87` audit, RTX 5080 + Colab durci | **28/28 tests** PASS (`standard` `28 s`), `high` `22,3 s`, `extreme` `10B` `90,2 s` (`5/5`) |

En surcouche d'orchestration locale, **[`cockpit/`](../cockpit/README.md) (Web Cockpit)** assemble un backend Go `1.26` (**20 paquets**, **47 routes HTTP** dont **42 REST + 2 SSE**, `158` tests Go, `5` invariants AST) et une SPA React `19` embarquée (`-tags embed_ui`) en thème **Black Dark Blueprint** (**7 `@layer` CSS**, WCAG AA/AAA/1.4.11, **7/12 vues**, `19` suites / `102` tests Vitest, `4` specs / `11` tests Playwright E2E) qui intègre également l'**[Atlas interactif (`architecture/atlas/`)](atlas/index.html)** en lecture seule (`os.Root`).

---

### 3.2 Contexte d'affaires (*Business context*)

Le monorepo `agbruneau/Fibonacci` (© 2026 André-Guy Bruneau, licence Apache 2.0) est un **laboratoire d'ingénierie logicielle et de calcul haute performance** dont la valeur repose sur la complémentarité de ses trois mandats d'expérimentation et de leur vérification consolidée.

#### Objectifs de valeur par laboratoire

1. **Objectif 1 — Maîtrise d'une architecture Go haute performance (`FibCPU/`)** : démontrer qu'une implémentation en Go pur, structurée en Clean Architecture (23 paquets / 48 arêtes), peut atteindre **`F(10B)` en `8,80 s` sans `GOMEMLIMIT` manuel ni cycle GC (`gc=0`)** tout en offrant TUI non-STW, auto-calibration, PGO, `-list`/`-range` et sortie `"FIBC"` v1 / `sci` `O(1)`.
2. **Objectif 2 — Évaluation comparative et méthodologique multi-langages (`FibPolyglotte/`)** : comparer de manière reproductible Go, Rust, TypeScript et Python sous un contrat binaire strict à l'octet près sans code partagé (NTT binaires en stdlib pure jusqu'à `10B` pour Go/Rust/TS, compromis explicite Python `int` pur, **549 tests** de contrat).
3. **Objectif 3 — Passage à l'échelle certifié sur matériel accéléré (`FibGPU/`)** : valider une architecture hybride CPU AVX2 / GPU CUDA atteignant `F(10B)` sous la seconde de calcul (`963 ms` RTX 5080, `781 ms` A100) avec preuve `< 2 Ko`, streaming natif `list` et contrôle strict du budget Colab (`0 CU` par défaut).
4. **Objectif 4 — Garantie de parité transversale (`tests/`)** : sceller en `0 CU` l'interopérabilité bit-à-bit `"FIBC"` v1 et `sci` `O(1)` des 11 cibles locales de `F(0)` jusqu'à `F(10B)`.
5. **Objectif 5 — Pilotage unifié, observabilité et exploration architecturale (`cockpit/` & `architecture/atlas/`)** : offrir une interface Web locale confinée (`127.0.0.1:8765`, `0 CU`, design system **Black Dark Blueprint** conforme WCAG AA/AAA et [`AGENTS.md`](../AGENTS.md)) orchestrant l'ensemble des moteurs, l'inspection `.fibc` multi-trames, les campagnes de benchmarks et l'Atlas interactif 100 % hors ligne.

#### Parties prenantes détaillées

| Partie prenante | Attentes principales | Critères d'acceptation vérifiables |
|---|---|---|
| **Propriétaire / commanditaire** | Démonstration technique crédible, zéro chiffre inventé, coûts cloud maîtrisés, documentation de niveau professionnel. | Distinction systématique mesuré vs capacité ; `0 CU` sur toute la chaîne par défaut et `tests/` ; **23 ADR** traçables. |
| **Architecte de solution** | Découplage durable des silos, convergence binaire sans dérive des graphes d'imports, réutilisation disciplinée des motifs. | `TestArchitectureLayering` vert (`48` arêtes `FibCPU`, `9` arêtes `FibGPU`) ; `MonorepoIsolation` vert ; `HAR-6` vert. |
| **Développeurs & contributeurs** | Frontières lisibles, portes locales et suite consolidée reproductibles avant commit, feedback rapide (`< 30 s`). | `scripts/check.*`, `npm run check`, `make check`, `scripts/test-consolidated.{ps1,sh}` exécutables localement. |
| **Ingénieurs performance & calcul** | Méthodologie de mesure rigoureuse sur même hôte et identification claire des régimes `1M..10B`. | Tableau direct `tests/` `1M..10B`, artefacts `benchstat` ABBA (`FibCPU`), A/B apparié (`FibPolyglotte`), gardes `maxROE`/RAM/VRAM (`FibGPU`). |
| **Opérateurs & sécurité** | Exécution reproductible et sécurisée (local, Docker, WSL2, Colab), aucune fuite de secrets ni de VM orphelines. | `USER nonroot:nonroot` + digests OCI (`FibCPU`), `0` CVE `govulncheck`, `SessionGuard` + `colab doctor --check-mcp` (`FibGPU`), `ErrColabForbidden` (`tests/`). |

#### Exigences fonctionnelles par approche

- **`FibCPU/` (FibCalc)** :
  - Calcul exact de $F(n)$ via quatre calculateurs (`fast`, `matrix`, `fft`, `gmp` sous `-tags gmp`) et validation croisée concurrente (`-algo all`), plus listes et plages streaming (`-list N|A..B|n1,n2,...`, `-range A..B`).
  - Sortie 100 % binaire ou exponentielle `O(1)` (`-format none|bin|sci`, `-precision 1..34`, export atomique `-o`, `-q`, `-machine`, `-tui`, complétion shell, `--calibrate` / `--auto-calibrate`) ; base 10 et `-last-digits` supprimés.
  - Protection anti-OOM amont (`--memory-limit`, rejet `> 2^48` octets), annulation propre et journalisation `--log-level`.
- **`FibPolyglotte/` (Fib)** :
  - Quatre implémentations indépendantes (Go, Rust, TypeScript, Python) exposant la grammaire binaire `ADR-0006` : terme unique (`0 <= N <= 10B`), listes streaming (`--list N|A..B|n1,n2,...`, `MAX_LIST = 100 000`), formats `--format bin|exp|none` / `--exp` / `--precision 1..34`, `--algo`, `--time` et `--help`.
  - Séparation en deux *seams* (bibliothèque pure + CLI manuelle), résistance à `stderr` fermé (`CLI-V04`).
- **`FibGPU/`** :
  - **Cinq sous-commandes CLI** (`run`, `list`, `verify`, `bench`, `colab`) pilotant `cpu-flint`, `cuda-cufft` et `cuda-ntt` en local (`--target local`) ou sur Google Colab (`--target colab`).
  - Protocole v2 (`protocol_version = 2`, `< 2 Ko`), JSON `schema_version = 2`, notation `sci` `O(1)`, export `"FIBC"` v1 (+ `--zstd`), parité SHA-256 binaire directe contre `FibCPU` (`N <= 10^8`), et diagnostic/nettoyage Colab (`doctor`, `stop-all`).
- **`tests/` (Suite consolidée)** :
  - Validation boîte noire multi-approches sur 11 cibles + `fibgpu verify`, paliers `standard`/`high`/`extreme` (`1M..10B`), export de rapports `.json` + `.md`, garantie `0 CU` stricte.
- **`cockpit/` (Web Cockpit) & `architecture/atlas/` (Atlas interactif)** :
  - Orchestration locale sans shell (`127.0.0.1:8765`, `0 CU` par défaut) à travers **7 vues principales / 12 vues fonctionnelles** (`Tableau de bord`, `Studio`, `Experts` 4 onglets, `Benchmarks`, `Conformité & .fibc` 4 onglets dont `FibcInspectorView` multi-trames, `Historique` recherche/archives, `Architecture` embarquant l'Atlas), télémétrie temps réel SSE, pré-vol guidé (`16` `ErrorActionID`), et double opt-in Google Colab.

#### Attributs de qualité et exigences non fonctionnelles (NFR)

| Attribut de qualité (NFR) | Exigence mesurable ou règle architecturale | Mécanisme de vérification dans le dépôt |
|---|---|---|
| **Exactitude non tautologique** | Aucun moteur ne peut être validé par lui-même ; parité bit-à-bit prouvée inter-approches jusqu'à `10B`. | `FibCPU` : `26` goldens + `4` propriétés `gopter` + **`6` fuzzers**. `FibPolyglotte` : `oracle.fibc` (2 001 trames Binet `math.isqrt`, `ORA-01..06`) + `echelle.ts`. `FibGPU` : Binet `ExpectedSci` + `8` défis premiers hors `36 FORBIDDEN_PRIMES` ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$) + pont SHA-256 `FibCPU`. `tests/` : parité SHA-256 `1M..10B` + 8 premiers `FastDoublingModUint64`. |
| **Performance & passage à l'échelle** | Optimiser le goulot dominant de chaque régime jusqu'à `10B`. | `FibCPU` : `10B` en `8,80 s` (`gc=0`, `ADR-0016`). `FibPolyglotte` : Go/Rust `19,2–21,9 s` à `10B`, listes `8,4×`–`29,6×` (`ADR-0006`). `FibGPU` : `cuda-ntt` `963 ms` compute / `1,43 s` wall à `10B` sur RTX 5080 (`781 ms` A100 `cuda-cufft`). |
| **Isolation du monorepo** | Autonomie complète des sous-projets ; `FibCPU/` et `FibPolyglotte/` en lecture seule depuis `FibGPU/`, `tests/` et `cockpit/`. | Configs séparées (`go.mod`, `package.json`) ; `MonorepoIsolation` (`FibGPU`) ; `TestNoNeighborInternalImports` (`cockpit`). |
| **Maîtrise des coûts cloud** | `0 CU` pour toute commande locale, porte par défaut, `tests/` et Web Cockpit ; Colab strictement opt-in. | `--target local` par défaut ; `SessionGuard` (`0` orphelin sur campagne `2,53 CU`) ; `ErrColabForbidden` (`tests/runner`) ; `TestZeroCULocalPaths` et double barrière `SEC-CU-01` (`cockpit`). |
| **Accessibilité & Modern Web Guidance** | Zéro CDN, zéro style inline JSX (`0` `style={{`), 7 `@layer`, contraste WCAG AA `>= 4,5:1`, 1.4.11 `>= 3,0:1`, thème `high-contrast` AAA `>= 7,0:1` et `forced-colors: active`. | Politique [`AGENTS.md`](../AGENTS.md) ; `tokensAndConfig.test.ts` ; [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) ; [`harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) ; `e2e/blueprint-refonte.spec.ts`. |
| **Portabilité** | Exécution multi-OS de l'outillage Go/polyglotte/Cockpit ; pont WSL2 gracieux pour le natif `FibGPU`. | `FibCPU` : Win/Linux/macOS/WSL2 + `-tags purego`. `FibPolyglotte` : Win 11 + Linux. `FibGPU` : Go Win PS 5.1/WSL2 ; natifs Linux AVX2 + CUDA `sm_75..sm_120`. `cockpit/` & `tests/` : lanceurs PS 5.1 + Bash. |
| **Qualité & couverture** | Plancher bloquant **`>= 90,0 %`** sur les modules Go calculs ; contrat binaire strict ; couverture E2E/unitaire Web Cockpit. | `FibCPU` : **93,1 %** WSL2 / **93,3 %** Win (`943` tests, `6` fuzzers), `0` lint/CVE. `FibGPU` : **90,4 %** Win / **90,9 %** WSL (`118` tests, **10 invariants**), `28/28` `FM`, `0` lint/CVE. `FibPolyglotte` : **549 tests**, **`77` `PERF-*`**. `tests/` : **28/28 tests**. `cockpit/` : **`158` Go (`5` inv. AST) + `19/102` Vitest + `4/11` Playwright E2E**. |
| **Conformité juridique** | Licence Apache 2.0 globale et attribution BSD-3-Clause pour `bigfft`. | [`LICENSE`](../LICENSE) Apache 2.0 ; [`NOTICE`](../NOTICE) et [`FibCPU/NOTICE`](../FibCPU/NOTICE) embarquée dans l'image Docker `FibCPU`. |

---

### 3.3 Vue conceptuelle de la solution (*Conceptual solution overview*)

Le monorepo est structuré en **trois silos autonomes** documentés sous `architecture/` (incluant l'Atlas interactif `architecture/atlas/`), validés transversalement par la **suite consolidée `tests/`** et pilotés localement par **Web Cockpit (`cockpit/`)**. Aucune dépendance de compilation ne couple les trois moteurs entre eux (`cockpit/` importe uniquement le module public `tests/`). Les liens entre composants sont strictement en lecture seule ou boîte noire : le **pont oracle binaire `FibGPU` → `FibCPU`**, l'**exécution boîte noire des 11 cibles par `tests/`**, et l'**orchestration sans shell + `os.Root` de `cockpit/`**.

<!-- SVG:monorepo-map -->
```mermaid
flowchart LR
    subgraph Root["Monorepo agbruneau/Fibonacci"]
        direction TB
        DOC["architecture/ (SAD MD/PDF, 3 fiches, analyse, présentation HTML, atlas/ 10 artefacts)"]

        subgraph CK["Interface locale : cockpit/ (Web Cockpit Black Dark Blueprint, 127.0.0.1:8765, 0 CU)"]
            direction TB
            CK1["Backend Go 1.26 (20 paquets, 42 REST + 2 SSE, 16 SSE, 16 ErrorActionID, 5 inv. AST)"]
            CK2["SPA React 19 (7/12 vues, 7 @layer WCAG AA/AAA, 102 Vitest, 11 Playwright E2E)"]
            CK3["docsapi os.Root (architecture/atlas/) · JSONL .bak / SQLite WAL · Colab opt-in"]
            CK2 <--> CK1
            CK1 --> CK3
        end

        subgraph A1["Approche 1 : FibCPU/ (FibCalc, ADR-0016)"]
            direction TB
            C1["cmd/fibcalc -> internal/app -> internal/orchestration"]
            C2["internal/cli + internal/fibc (FIBC v1) + internal/tui"]
            C3["internal/fibonacci (Takahashi, Matrix, FFT, GMP)"]
            C4["internal/bigfft (FFT récursive, sci O(1), largeWordPools) + memory/"]
            C5["Oracle : 26 goldens (N <= 200 000) + gopter + 6 fuzzers"]
            C1 --> C2
            C1 --> C3
            C3 --> C4
            C3 -. "vérifié par" .-> C5
        end

        subgraph A2["Approche 2 : FibPolyglotte/ (Fib, ADR-0006)"]
            direction TB
            P1["contracts/ (cli.test.ts 549 tests, 77 PERF-*, bench, differentiel, echelle)"]
            P2["Oracle : oracle.fibc (2 001 trames FIBC v1, ORA-01..06)"]
            P3["4 implémentations isolées (Go/Rust NTT 2^32, TS NTT 2^26, Py int)"]
            P2 --> P1
            P1 --> P3
        end

        subgraph A3["Approche 3 : FibGPU/ (Protocole v2)"]
            direction TB
            G1["Orchestrateur Go (0 dep tierce, 9 paquets / 9 arêtes, 10 invariants, 5 cmd)"]
            G2["internal/protocol v2 (JSONL < 2 Ko : COMMIT -> CHALLENGE -> PROOF)"]
            G3["Feuilles pures : internal/fibc (FIBC v1 + sci O(1)) · oracle · colab durci"]
            G4["Workers natifs : cpu-flint (FLINT 3.6.0 AVX2) · cuda-ntt · cuda-cufft"]
            G1 --> G2
            G1 --> G3
            G2 -. "JSONL v2 local WSL2 ou SSH Colab" .-> G4
        end

        subgraph T["Suite consolidée : tests/ + scripts/test-consolidated.{ps1,sh} (0 CU)"]
            direction TB
            T1["./fibc (streaming FIBC v1 O(1) RAM, SHA-256, 8 premiers)"]
            T2["./runner (11 cibles + fibgpu verify, garde 0 CU, pont WSL2)"]
            T3["./conformance (goldens, 352 sci, listes, identités, erreurs)"]
            T4["./highvalue (paliers standard/high/extreme : 1M..10B)"]
            T3 --> T1
            T3 --> T2
            T4 --> T1
            T4 --> T2
        end
    end

    CK3 -. "lecture seule os.Root" .-> DOC
    CK1 -. "exec sans shell 0 CU défaut" .-> C1
    CK1 -. "exec sans shell" .-> P3
    CK1 -. "exec sans shell / Colab opt-in" .-> G1
    CK1 -. "suites 0 CU" .-> T2
    G3 -. "lecture seule : -format bin -q (SHA-256, N <= 10^8)" .-> C1
    G3 -. "lecture seule : fibonacci_golden.json" .-> C5
    T2 -. "boîte noire 0 CU" .-> C1
    T2 -. "boîte noire 0 CU" .-> P3
    T2 -. "boîte noire 0 CU (WSL2)" .-> G1
```

#### Invariant d'isolation (`MonorepoIsolation`) et ponts autorisés en lecture seule

L'isolation des laboratoires est garantie par structure et par test automatisé :

- **Autonomie de configuration** : chaque sous-projet possède son propre `go.mod` ou `package.json` (`FibCPU/go.mod`, `FibPolyglotte/package.json` + `go/go.mod` + `rust/Cargo.toml`, `FibGPU/go.mod`, `tests/go.mod`), sans directive `replace` ni `go.work` les couplant.
- **Garde mécanique `MonorepoIsolation`** : dans [`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), le test vérifie que `git status --porcelain -- ../FibCPU ../FibPolyglotte` est strictement vide.
- **Pont oracle binaire `FibGPU` → `FibCPU` (lecture seule)** : [`FibGPU/internal/oracle/fibcpu.go`](../FibGPU/internal/oracle/fibcpu.go) invoque `../FibCPU/fibcalc(.exe) -n <N> -algo fast -format bin -q` pour une parité SHA-256 `"FIBC"` v1 directe jusqu'à $N \le 10^8$ (désactivable par `--no-fibcpu`), et [`FibGPU/scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh) lit en lecture seule les 26 goldens de [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json).
- **Couche transversale `tests/` (boîte noire, lecture seule, `0 CU`)** : invoque les binaires compilés de `FibCPU`, `FibPolyglotte` et `FibGPU` (via `wsl -e` sous Windows) sans modifier aucun code source des trois laboratoires.

#### Principes architecturaux transverses

Cinq principes structurants gouvernent désormais l'ensemble du monorepo :

1. **Convergence 100 % binaire (`"FIBC"` v1) et notation scientifique `O(1)`** : toute conversion décimale base 10 ($O(M(B)\log B)$) est éliminée des trois modules ; les échanges utilisent la trame canonique `"FIBC"` v1 en streaming et le format exponentiel `O(1)` déterministe sans `float64`.
2. **Vérification mécanique de l'architecture et de la parité** : bijections d'imports [`FibCPU/internal/arch_test.go`](../FibCPU/internal/arch_test.go) (`48` arêtes) et [`FibGPU/internal/arch_test.go`](../FibGPU/internal/arch_test.go) (`9` arêtes), **`10` invariants** `FibGPU`, **`5` invariants AST** `cockpit/`, isolation `HAR-6` + **`77` gardes `PERF-*`** `FibPolyglotte`, et parité croisée `1M..10B` dans `tests/`.
3. **Refus de la vérification tautologique** : oracles indépendants (`cmd/generate-golden`, Binet binaire `oracle.fibc`, Binet intervalles `ExpectedSci` + 8 défis premiers) et recoupement croisé entre implémentations sans code partagé.
4. **Discipline probante et traçabilité ADR** : **23 ADR** documentant décisions et alternatives écartées, adossés à des protocoles statistiques reproductibles et aux mesures directes `tests/` sur même hôte.
5. **Sobriété des dépendances et garantie `0 CU`** : zéro dépendance tierce dans `FibGPU` et `tests/`, gestion mémoire non-STW dans `FibCPU`, et `SessionGuard` + `ErrColabForbidden` pour maîtriser les coûts cloud.

#### Synthèse des divergences structurantes

| Axe de divergence | `FibCPU/` | `FibPolyglotte/` | `FibGPU/` |
|---|---|---|---|
| **Modèle de découplage** | Clean Architecture Go (23 paquets / 48 arêtes) | 4 bases de code isolées à 2 *seams* | Orchestrateur Go zéro dép. + workers natifs C/CUDA JSONL v2 |
| **Parallélisme** | Hybride P/E-cores (`errgroup`, `(1M, 4M]`, `parallelSteal`) | Multi-cœurs stdlib dans NTT Go/Rust/TS ; Python mono-thread | CPU AVX2 (`T <= 8`, bascule `T = 7`) + massif GPU VRAM |
| **Échelle vérifiée** | Jusqu'à `10B` (`8,80 s` compute / `13,56 s` wall) | Go/Rust jusqu'à `10B` (`19,2–21,9 s`), TS NTT `10B` (`100M` en `tests/`), Py rapide `<= 10M` | Local RTX 5080 `10B` (`0,96 s` compute / `1,43 s` wall) + Colab `A100`/`L4`/`T4` ; `100B+` cible `G4` |
| **Codes de sortie CLI** | `0`, `1`, `2` (timeout), `3` (mismatch), `4` (config/RAM), `130` (signal) | `0`, `2` (usage), `3` (mismatch) | `0`, `2` (usage `0 CU`), `3` (vérif/format), `4` (infra/RAM/VRAM), `5` (timeout/signal) |

---

### 3.4 Architecture détaillée de la solution (*Solution architecture*)

#### 3.4.1 Architecture de l'information (*Information architecture*)

Le domaine ne manipule aucune donnée personnelle ni état transactionnel métier ; il repose sur un vocabulaire restreint et strictement typé réparti en **cinq classes d'information**.

| Classe d'information | Entités et sémantique | Représentations & formats | Propriétaires vérifiés dans le dépôt |
|---|---|---|---|
| **1. Paramètres de calcul et d'exécution** | Indice $n \ge 0$ (`uint64`), spécifications de liste/plage (`N`, `A..B`, `n1,n2,...`), sélection d'algorithme ou de moteur (`fast`, `matrix`, `fft`, `gmp`, `all`, `iterative`, `cpu-flint`, `cuda-cufft`, `cuda-ntt`, `auto`), format (`none`, `bin`, `sci`/`exp`), précision `P ∈ [1, 34]`, seuils, budget RAM/VRAM, cible (`local`/`colab`) et paliers `FIB_TEST_TIER`. | Flags CLI, variables d'environnement (`FIBCALC_*`, `FIB_TEST_TIER`, `FIB_AUTO_BUILD`, `FIB_REPORT_PATH`), profil JSON v5, structures Go/Rust/TS/Python typées. | [`FibCPU/internal/config/`](../FibCPU/internal/config/), [`FibPolyglotte/CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`FibGPU/internal/cli/parse.go`](../FibGPU/internal/cli/parse.go), [`tests/runner/`](../tests/runner/) |
| **2. Résultats de calcul et métadonnées** | Valeur exacte $F(n)$ en binaire pur, flux de liste en streaming, `bitlen`, `num_limbs`, notation scientifique `O(1)` (`sci`/`exp`, arrondi *half-to-even*, zéro `float64`), durée (`--time`, `compute_ms`), empreinte SHA-256 `"FIBC"` v1 et flux compressé `--zstd`. | Trame binaire canonique `"FIBC"` v1 (`.fibc` / `.fibc.zst`, mono- ou multi-trames), ASCII LF `sci`/`exp`, JSON **`schema_version = 2`**, rapports `.json` + `.md`. | [`FibCPU/internal/fibc/`](../FibCPU/internal/fibc/), [`FibPolyglotte/contracts/`](../FibPolyglotte/contracts/), [`FibGPU/internal/fibc/`](../FibGPU/internal/fibc/), [`tests/fibc/`](../tests/fibc/) |
| **3. Preuves et artefacts de vérification** | Échange JSONL v2 `COMMIT` / `CHALLENGE` / `PROOF` (`8` premiers aléatoires, `16` résidus décimaux ASCII, `cassini_ok`, `doubling_ok`, `max_roe`, `verify_ms`), `LIST_RESULT`, comparaison `--algo all`, sorties différentielles, rapports `gopter`, fuzzing et preuves 8 premiers `tests/`. | Flux JSONL v2 borné à `2 048` octets/ligne, codes de sortie (`0`, `3`), journaux `go test` et rapports consolidés. | [`FibGPU/internal/protocol/`](../FibGPU/internal/protocol/), [`FibPolyglotte/contracts/differentiel.ts`](../FibPolyglotte/contracts/differentiel.ts), [`FibCPU/internal/orchestration/`](../FibCPU/internal/orchestration/), [`tests/highvalue/`](../tests/highvalue/) |
| **4. Oracles indépendants et vecteurs dorés** | Jeux de vérité immuables générés hors des moteurs testés : `26` goldens `FibCPU` ($N \le 200\,000$), `2 001` trames binaires `FibPolyglotte` (`oracle.fibc`, `229 464` octets), `6` vecteurs canoniques `.fibc` (`0, 1, 2, 10, 93, 94`) et table des `36 FORBIDDEN_PRIMES`. | JSON (`fibonacci_golden.json`, `vectors.json`), flux binaire `"FIBC"` v1 (`oracle.fibc`, `fib_*.fibc`). | [`FibCPU/cmd/generate-golden/`](../FibCPU/cmd/generate-golden/), [`FibPolyglotte/contracts/generer_oracle.py`](../FibPolyglotte/contracts/generer_oracle.py), [`FibGPU/contracts/vectors.json`](../FibGPU/contracts/vectors.json) |
| **5. Gouvernance, métrologie & cockpit** | **23 ADR** (`16` `FibCPU`, `6` `FibPolyglotte`, `1` `FibGPU`), politique [`AGENTS.md`](../AGENTS.md), cache de calibration v5, PGO (`default.pgo`), campagnes `benchstat`/`bench.ts`, journaux de jobs/campagnes (`JSONL .bak` / `SQLite` WAL), `16` événements SSE, `22` `ErrorCode` / `16` `ErrorActionID` et manifeste Atlas. | Markdown versionné, JSONL `.bak` / SQLite WAL, JSON (`manifest.json`), flux SSE, profil `pprof` binaire. | [`FibCPU/docs/adr/`](../FibCPU/docs/adr/), [`AGENTS.md`](../AGENTS.md), [`cockpit/internal/store/`](../cockpit/internal/store/), [`architecture/atlas/manifest.json`](atlas/manifest.json) |

##### Cycle de vie de l'information par approche

1. **Dans `FibCPU/`** :
   - *Ingestion & résolution* : fusion `CLI > FIBCALC_* > profil JSON v5 > heuristiques matérielles > constantes` (`internal/config`, aucun argument positionnel), contrôle préventif du budget mémoire (`EstimateMemoryUsage`, `15,8 Go` à `10B`).
   - *Transformation en mémoire* : calcul exact dans l'arène `~2,66×` (`CalculationArena`) + `largeWordPools` + `BumpAllocator` + `parallelSteal`, télémétrie `runtime/metrics` sans pause STW.
   - *Validation & restitution* : si `-algo all`, comparaison exacte `big.Int.Cmp` ; transfert zéro-copie `detachedResult` ; restitution binaire `"FIBC"` v1 (`internal/fibc`, mono-trame ou streaming `-list`/`-range`), notation scientifique `O(1)` (`internal/bigfft/scientific.go`) ou export atomique `-o`.
2. **Dans `FibPolyglotte/`** :
   - *Ingestion* : analyse manuelle d'`argv` (`Seam 2`), validation stricte `^[0-9]+$` et bornes `MAX_TERM = 10B` / `MAX_LIST = 100 000`.
   - *Transformation* : délégation à `Seam 1` (NTT binaire `2^32` en Go/Rust, NTT binaire `2^26` en TS, `int` pur en Python ; 2 tampons roulants `O(N)` RAM pour `--list`).
   - *Restitution* : trames `"FIBC"` v1 (`--format bin`), notation `--exp` `O(1)` (`--precision 1..34`) ou `--format none` sur tampon 64 Kio (`stderr` réservé à `--time` ou erreur ASCII `fib: ...\n`).
3. **Dans `FibGPU/`** :
   - *Ingestion & pré-vol (`0 CU`)* : analyse manuelle des 5 sous-commandes (`run`, `list`, `verify`, `bench`, `colab`), résolution `--engine auto`, validations statiques et gardes RAM/VRAM/FP64.
   - *Calcul & engagement (v2)* : le worker calcule $(F(n), F(n-1))$, calcule directement `sha256`, `bitlen`, `num_limbs`, `sci` (`O(1)`) et émet `COMMIT` avant toute lecture `stdin`.
   - *Défi & export atomique* : l'orchestrateur valide `COMMIT` (Binet `ExpectedSci` + parité SHA-256 `"FIBC"` v1 `FibCPU` pour `N <= 10^8`), envoie `CHALLENGE` (8 premiers), valide `PROOF` (16 résidus + `cassini_ok` + `doubling_ok`), puis promeut `--export-bin` par renommage atomique ou streaming SSH + `rm -f`.
4. **Dans `tests/` (Suite consolidée, `0 CU`)** :
   - *Orchestration* : compile si demandé (`FIB_AUTO_BUILD`), invoque les 11 cibles locales (Windows natif + pont `wsl -e` pour `FibGPU`), lit chaque flux `"FIBC"` v1 en streaming `O(1)` RAM (`./fibc`), vérifie SHA-256 + 8 résidus premiers + `sci` + `fibgpu verify`, puis écrit les rapports `.json` + `.md` si `FIB_REPORT_PATH` est défini.

---

#### 3.4.2 Architecture applicative (*Application architecture*)

##### Approche 1 — FibCalc (`FibCPU/`, `ADR-0016`)

[`FibCPU/`](../FibCPU/README.md) est structuré comme un **monolithe modulaire Go en Clean Architecture** (`module github.com/agbruneau/Fibonacci/FibCPU`, Go `1.26.1+`), totalisant **23 paquets Go** (`21` de production, `132` fichiers `.go` de production pour **`24 047` LOC** et `140` fichiers de test pour **`37 228` LOC**, `943` tests, `54` benchmarks, **`6` fuzzers**, incluant `internal/fibc`) reliés par **48 arêtes d'import internes directes** exactement verrouillées.

<!-- SVG:fibcpu-arch -->
```mermaid
flowchart TD
    subgraph Entree["Points d'entrée et outillage"]
        Main["cmd/fibcalc (CLI / TUI)"]
        Golden["cmd/generate-golden (oracle indépendant, 0 import interne)"]
    end

    subgraph AppLayer["Couche Application"]
        App["internal/app (composition root, cycle de vie, dispatch)"]
        Config["internal/config (flags, FIBCALC_*, heuristiques)"]
        Calib["internal/calibration (profils v5, microbench, balayages)"]
    end

    subgraph Presentation["Couche Présentation"]
        CLI["internal/cli (spinner, sortie none|bin|sci, -list/-range, export -o)"]
        Comp["internal/cli/completion (bash, zsh, fish, powershell)"]
        TUI["internal/tui (Bubble Tea Elm, runtime/metrics)"]
    end

    subgraph UseCase["Couche Orchestration"]
        Orch["internal/orchestration (errgroup, agrégation, comparaison)"]
    end

    subgraph Domain["Couche Domaine et Noyau"]
        Fib["internal/fibonacci (Takahashi, Matrix, FFT, GMP)"]
        Mem["internal/fibonacci/memory (arène ~2,66x, GCController, budget)"]
        FMath["internal/fibonacci/fibmath (GrowthFactor, BitsFor, 93)"]
        FFT["internal/bigfft (Schönhage-Strassen récursif, sci O(1), largeWordPools)"]
    end

    subgraph Feuilles["Paquets feuilles transverses"]
        FIBC["internal/fibc (codec FIBC v1 streaming, 0 import interne)"]
        Leaves["apperrors · progress · clock · format · metrics · ui · testutil"]
    end

    Main --> App
    Main --> Leaves
    App --> Config
    App --> Calib
    App --> Orch
    App --> CLI
    App --> Comp
    App --> TUI
    App --> Fib
    App --> Mem
    App --> Leaves

    CLI --> Orch
    CLI --> Config
    CLI --> Calib
    CLI --> FIBC
    CLI --> Leaves
    TUI --> Orch
    TUI --> Config
    TUI --> Leaves

    Orch --> Fib
    Orch --> Mem
    Orch --> Leaves
    Calib --> Fib
    Calib --> FFT
    Calib --> Config
    Calib --> Leaves
    Config --> Mem
    Config --> Leaves

    Fib --> FFT
    Fib --> Mem
    Fib --> FMath
    Fib --> Leaves
    Mem --> FMath
```

###### Découpage Clean Architecture et inventaire exhaustif des 23 paquets / 48 arêtes

La chaîne principale impose une dépendance strictement descendante :

`cmd/fibcalc` → `internal/app` → `internal/orchestration` → `internal/fibonacci` → `internal/bigfft`

Deux invariants mécaniques gouvernent ce graphe ([`FibCPU/internal/arch_test.go`](../FibCPU/internal/arch_test.go), [`ADR-0014`](../FibCPU/docs/adr/0014-suivi-2026-10-decisions.md) D4) :
1. **Isolation stricte du noyau et des feuilles** : `internal/bigfft`, `internal/fibc` et `internal/fibonacci/fibmath` n'importent aucun paquet interne. `internal/cli` et `internal/tui` n'importent jamais `internal/fibonacci` ; ils reçoivent `Calculator`/`Options` via `internal/orchestration`, et `internal/cli` accède à la feuille pure `internal/fibc` (48e arête) pour l'encodage binaire `"FIBC"` v1 en streaming. `internal/config` reste un frère d'`orchestration`.
2. **Bijection exacte (`TestArchitectureLayering`)** : `internal/arch_test.go` inspecte `go list` sur tous les paquets de production et échoue sur toute arête manquante, excédentaire ou paquet non classifié (`-tags gmp` et `-tags purego` n'ajoutent aucune arête).

| # | Paquet Go | Couche | Arêtes | Imports internes autorisés (exactement 48 au total) | Responsabilité vérifiée |
|---:|---|---|---:|---|---|
| 1 | `cmd/fibcalc` | Entrée | 2 | `internal/app`, `internal/apperrors` | Binaire principal, `run()` testable, signaux OS et codes POSIX. |
| 2 | `cmd/generate-golden` | Outillage | 0 | *(aucun)* | Générateur d'oracle indépendant (`math/big` itératif pur, 26 goldens). |
| 3 | `test/e2e` | Outillage | 0 | *(aucun)* | Tests boîte noire exécutant le binaire compilé `fibcalc` (`bin`, `sci`, `list`, `range`). |
| 4 | `internal` | Sentinelle | 0 | *(aucun — `*_test.go` seul)* | Porte `internal/arch_test.go` (`48` arêtes) et `internal/audit_ids_test.go`. |
| 5 | `internal/app` | Application | 10 | `apperrors`, `calibration`, `cli`, `cli/completion`, `config`, `fibonacci`, `fibonacci/memory`, `orchestration`, `tui`, `ui` | Racine de composition (`Application`, `AppOption`/`WithFactory`), dispatch des modes. |
| 6 | `internal/config` | Application | 3 | `apperrors`, `fibonacci/memory`, `ui` | Cascade de configuration (CLI > `FIBCALC_*` > profil v5 > heuristiques > constantes), rejet des positionnels, budget mémoire. |
| 7 | `internal/calibration` | Application | 6 | `apperrors`, `bigfft`, `clock`, `config`, `fibonacci`, `progress` | Profils JSON v5 (`168h`), `FastStrategy`, `CompleteStrategy`, `--calibrate`. |
| 8 | `internal/orchestration` | Orchestration | 5 | `apperrors`, `clock`, `fibonacci`, `fibonacci/memory`, `progress` | Sélection des calculateurs, appel direct ou `errgroup` (`-algo all`), comparaison `big.Int.Cmp`, agrégation progression. |
| 9 | `internal/cli` | Présentation | 9 | `apperrors`, `calibration`, `config`, **`fibc`**, `format`, `metrics`, `orchestration`, `progress`, `ui` | Sorties `-format none\|bin\|sci`, `-precision 1..34`, `-list`/`-range` streaming `"FIBC"` v1, export atomique `-o`, spinner/ETA. |
| 10 | `internal/cli/completion` | Présentation | 0 | *(aucun)* | Générateurs d'autocomplétion shell (`bash`, `zsh`, `fish`, `powershell`). |
| 11 | `internal/tui` | Présentation | 7 | `apperrors`, `config`, `format`, `metrics`, `orchestration`, `progress`, `ui` | Tableau de bord interactif Bubble Tea (Elm), télémétrie `runtime/metrics` non-STW et `gopsutil/v4`. |
| 12 | `internal/fibonacci` | Domaine | 5 | `apperrors`, `bigfft`, `fibonacci/fibmath`, `fibonacci/memory`, `progress` | Calculateurs (`fast`, `matrix`, `fft`, `gmp`), `DoublingFramework`, `MatrixFramework`, `DefaultFactory`, décorateur `FibCalculator`. |
| 13 | `internal/fibonacci/memory` | Domaine | 1 | `fibonacci/fibmath` | Arène `~2,66×` + `detachedResult`, `GCController` monotone non-STW (`runtime/metrics`), `EstimateMemoryUsage` (`15,8 Go` à `10B`). |
| 14 | `internal/fibonacci/fibmath` | Domaine | 0 | *(aucun)* | Constantes et arithmétique de dimensionnement (`GrowthFactor`, `BitsFor`, `MaxUint64Index = 93`). |
| 15 | `internal/bigfft` | Noyau | 0 | *(aucun)* | FFT Schönhage-Strassen récursive (`> 1 152` mots), `largeWordPools`, `TransformCache` (`REV-14`), `BumpAllocator`, `scientific.go` (`O(1)`). |
| 16 | `internal/fibc` | **Feuille pure** | 0 | *(aucun)* | Codec binaire `"FIBC"` v1 en streaming (`StreamWriter`, `ReadFrame`, `ReadBigInt`, validation `topLimb` & débordement). |
| 17 | `internal/apperrors` | Feuille | 0 | *(aucun)* | Erreurs typées (`ConfigError`, `CalculationError`, `MemoryError`) et résolution `ExitCodeFor`. |
| 18 | `internal/progress` | Feuille | 0 | *(aucun)* | `ProgressObserver`, `ProgressSubject.Freeze()`, formule fermée `stepProgress` (delta `1 %`). |
| 19 | `internal/clock` | Feuille | 0 | *(aucun)* | Horloge haute résolution (`QueryPerformanceCounter` sous Windows). |
| 20 | `internal/format` | Feuille | 0 | *(aucun)* | Formatage des durées, tailles et représentations lisibles pour la présentation. |
| 21 | `internal/metrics` | Feuille | 0 | *(aucun)* | Indicateurs zéro-allocation parallélisés (tuilage L1). |
| 22 | `internal/ui` | Feuille | 0 | *(aucun)* | Thèmes visuels et gestion `NO_COLOR`. |
| 23 | `internal/testutil` | Feuille | 0 | *(aucun)* | Utilitaires de tests partagés entre paquets. |

###### Interfaces clés, moteurs et optimisations `ADR-0016` (`10B`)

La hiérarchie d'interfaces ([`FibCPU/docs/architecture/patterns/interface-hierarchy.md`](../FibCPU/docs/architecture/patterns/interface-hierarchy.md)) applique la ségrégation côté consommateur : `fibonacci.Calculator` / `CoreCalculator` (décorateur `FibCalculator` court-circuitant $n \le 93$), `orchestration.CalculatorSource` / `app.CalculatorRegistry` (`DefaultFactory` + `taggedRegistrations`), `Multiplier` / `DoublingStepExecutor`, `ProgressReporter` / `ResultPresenter` / `ErrorHandler` et `calibration.Reporter`.

| Mode (`-algo`) | Implémentation | Mécanique interne vérifiée (`ADR-0015` / `ADR-0016`) |
|---|---|---|
| **`fast`** | `DoublingFramework` + `AdaptiveStrategy` | Fast Doubling de Takahashi : préfixe `uint64`, **2 carrés/bit** + **1 produit au bit final** (`i == 0`), bascule `bigfft` au-delà de `220 000` bits ($n = 633\,790$). |
| **`matrix`** | `MatrixFramework` (LSB → MSB) | Spécialisation $Q^{2^i}$ en **3 produits (`isFibSymMatrix`) et 2 carrés (`knownFibDet`)** (`−35,7 %` à `10M` dans [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)), Strassen-Winograd (6 produits) préservé sur matrices arbitraires, `localFFTCache`. |
| **`fft`** | `DoublingFramework` + `FFTOnlyStrategy` | Même boucle Takahashi que `fast`, FFT forcée à chaque étape, partage `stateCache` et `largeWordPools`. |
| **`gmp`** *(`-tags gmp`)* | `internal/fibonacci/calculator_gmp.go` (`ncw/gmp`) | Boucle Takahashi autonome sur `*gmp.Int` (rotation de pointeurs zéro copie, annulation et progression préservées). |
| **`all`** *(défaut)* | `internal/orchestration` (`errgroup`) | Exécute tous les calculateurs enregistrés en parallèle et valide par `big.Int.Cmp` (code `3` sur discordance). |

**Refonte `ADR-0016` + convergence `"FIBC"` v1** :
- **Mémoire & pools (`ADR-0016` D1–D2)** : `CalculationArena` ramenée de `10×` à **`~2,66×`** (`5` slots `w/2 + w/32 + 512`) + transfert zéro-copie **`detachedResult`** ; recycleur 64 bits **`largeWordPools`** (20 classes quart d'octave `20M..512M` mots, écart `<= 25 %`, `New: nil`, hint scopé `ReserveLargeWordCap`) ; `EstimateMemoryUsage` recalibré à **`15,8 Go` à `10B`** (`cacheMaxBytes = 512 MiB`, `overheadPoolWarmMaxBytes = 768 MiB`) ; `GCController` monotone et idempotent (`gc_cycles = 0` jusqu'à `10B` sans `GOMEMLIMIT` manuel).
- **Parallélisme hybride P/E-cores & cache FFT (`ADR-0016` D3, D5)** : `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24 threads), work-stealing atomique **`parallelSteal`**, seuil récursif négacyclique abaissé à **`1 152` mots** (`fourierSequential` sur bump worker), fenêtre outer-parallel bornée à **`(1M, 4M]` bits**, et correction **`REV-14`** séparant les domaines `maphash` dans `TransformCache` (`cacheKeyDomainNat` vs `cacheKeyDomainPoly` incluant `p.M` et longueurs à `0 alloc/op`).
- **Sortie 100 % binaire et `sci` `O(1)` (`d47b6ab`/`be9d1bb`)** : suppression complète de `FormatDecimalFast`, `-last-digits K` et des anciens relais `decimal.go` ; ajout de `internal/fibc` (`-format bin`, `-list`, `-range`) et de [`internal/bigfft/scientific.go`](../FibCPU/internal/bigfft/scientific.go) (`sciFloat{mant big.Float, exp int64}` jusqu'à `bitLen < 7,66 × 10^18`, arrondi *half-to-even*, `P ∈ [1, 34]`).

---

##### Approche 2 — Fib (`FibPolyglotte/`, `ADR-0006`)

[`FibPolyglotte/`](../FibPolyglotte/README.md) adopte une architecture **radicalement décentralisée sans code partagé** ([`ADR-0001`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) : quatre bases de code autonomes en Go, Rust, TypeScript et Python ne se rencontrent que sur la couche de spécification binaire [`contracts/`](../FibPolyglotte/contracts/README.md).

<!-- SVG:fibpoly-contract -->
```mermaid
flowchart TD
    subgraph Contracts["Couche Contrat et Harnais (contracts/)"]
        GEN["generer_oracle.py (Binet binaire math.isqrt)"] --> ORAFILE["oracle.fibc (2 001 trames FIBC v1, 229 Ko)"]
        ORAFILE --> ORATS["oracle.ts (ORA-01 à ORA-06)"]
        ORATS --> CLITEST["cli.test.ts (549 tests : 6 ORA + 15 HAR + 4x132 CLI)"]
        ORATS --> ECHELLE["echelle.ts (streaming O(1), 1M..10B, SHA-256)"]
        LAUNCH["lancement.ts (build, launch, launchStream, resolve, extract)"] --> CLITEST
        LAUNCH --> BENCH["bench.ts (10 scénarios + A/B --contre REF)"]
        LAUNCH --> DIFF["differentiel.ts (4 dimensions, hors contrat)"]
        LAUNCH --> ECHELLE
        CLITEST -. "HAR-6 : isolation stricte" .-> DIFF
    end

    subgraph GoImpl["Go (go/, module fib)"]
        GOCLI["cmd/fib/main.go (Seam 2 CLI FIBC/exp)"] --> GOLIB["fib.go + ntt.go (NTT binaire 2^32, 2 premiers 64b)"]
    end

    subgraph RustImpl["Rust (rust/, crate fib)"]
        RSCLI["src/main.rs (Seam 2 CLI FIBC/exp)"] --> RSLIB["src/lib.rs + ntt.rs (NTT binaire 2^32, BinaryTerm)"]
    end

    subgraph TSImpl["TypeScript (ts/)"]
        TSCLI["src/cli.ts (Seam 2 CLI FIBC/exp)"] --> TSLIB["src/fib.ts + ntt.ts (NTT binaire 2^26, worker_threads)"]
    end

    subgraph PyImpl["Python (python/)"]
        PYCLI["fib.py CLI (Seam 2, python -I -S)"] --> PYLIB["fib.py bib (100 % int pur Karatsuba, zéro decimal)"]
    end

    LAUNCH --> GOCLI
    LAUNCH --> RSCLI
    LAUNCH --> TSCLI
    LAUNCH --> PYCLI
```

###### Architecture à 2 *seams* et convergence binaire (`ADR-0001` à `ADR-0006`)

Chaque implémentation reproduit la frontière à deux *seams* (`Seam 1` bibliothèque pure sans borne, `Seam 2` adaptateur CLI manuel [`ADR-0002`](../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)) et l'ordre canonique `["fast", "iterative", "matrix"]`. Après la montée à **`MAX_TERM = 10B`** ([`ADR-0005`](../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)), l'[`ADR-0006`](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md) a éliminé toute la pile base 10 (`go/decimal.go`, `DecimalTerm`, `QUADS`, `P3`, `asciiTable`, `decimal.Decimal`, `b000045.txt`), porté **`MAX_LIST` à `100 000`** en streaming `O(N)` RAM sur deux tampons roulants (`--list N|A..B|n1,n2,...`) et unifié la sortie sur `"FIBC"` v1 (`--format bin`), `--exp` `O(1)` (`--precision 1..34`, zéro `float64`) et `--format none`.

| Dimension | Go (`go/`) | Rust (`rust/`) | TypeScript (`ts/`) | Python (`python/`) |
|---|---|---|---|---|
| **Dépendances prod** | 0 (`go 1.26+` stdlib) | 1 directe (`num-bigint 0.5.1`) + 3 transitives | 0 runtime (`typescript`, `@types/node` dev) | 0 (stdlib pure ; `decimal` supprimé) |
| **Exécution contrat** | `.build/fib[.exe]` (jamais `go run`) | `rust/target/release/fib[.exe]` (`lto = true`) | `.build/ts/cli.js` (`tsc -p tsconfig.build.json`) | `python -I -S python/fib.py` |
| **Moteur grande échelle** | `math/big` + **NTT binaire base `2^32`** (2 premiers 64b `P1`/`P2`, CRT 128b sans division, `sync.WaitGroup`, `nttFrom = 1,5M`) | `num-bigint` + `BinaryTerm(Vec<u64>)` + **NTT binaire base `2^32`** (2 premiers 64b, CRT 128b, `std::thread::scope`, `BINARY_NTT_FROM = 500K`) | `bigint` + **NTT binaire base `2^26`** (3 premiers 32b `{1,3,9}·2^k`, `worker_threads` + `SharedArrayBuffer` paresseux, `NTT_FROM = 8M`, contourne plafond V8 `2^30` bits) | **100 % `int` natif pur** (Karatsuba `O(N^{1,585})`, sans `gmpy2`, rapide `<= 10M`, compromis assumé dans `ADR-0006`) |
| **Listes `--list` (`<= 100 000`)** | 2 tampons `[]uint64` (`bits.Add64`), streaming `"FIBC"` v1 / `--exp` tampon 64 Kio | 2 tampons `Vec<u64>` (`add_u64`/`_addcarry_u64`), `BufWriter` 64 Kio | 2 tampons `Uint32Array` base `2^32`, tampon 64 Kio | 2 `int` roulants + `int.to_bytes(L * 8, "little")` natif C |
| **LOC production** | `3 181` LOC Go (`go/`) | `3 455` LOC Rust (`rust/src/*.rs`, tests inclus) | `2 973` LOC TS (`ts/src/`) | `671` LOC Python (`python/fib.py`) |
| **Gardes & suite** | **549 tests** contrat (`4 × 132` CLI + `6` ORA + `15` HAR), **77 gardes `PERF-*`** uniques (`21` Go, `22` Rust, `20` TS, `14` Python), `bench.ts` **10 scénarios**, `oracle.fibc` (2 001 trames) |

---

##### Approche 3 — FibGPU (`FibGPU/`, protocole v2)

[`FibGPU/`](../FibGPU/README.md) dissocie l'**orchestration portable en Go zéro dépendance** et les **moteurs de calcul natifs C17 / C++20-CUDA**, reliés par le protocole JSONL v2 (`< 2 Ko`, pipe local WSL2 ou SSH non-PTY Google Colab).

<!-- SVG:fibgpu-pipeline -->
```mermaid
flowchart TD
    subgraph GO["Orchestrateur Go (stdlib uniquement, 9 paquets / 9 arêtes)"]
        MAIN["cmd/fibgpu (main.go, signaux OS)"]
        CLI["internal/cli (5 sous-commandes, JSON v2, exit 0/2/3/4/5)"]
        BENCH["internal/bench (session chaude, stats, CU)"]
        PROTO["internal/protocol (JSONL v2 < 2 Ko + LIST_RESULT)"]
        FIBC["internal/fibc (feuille pure : FIBC v1, sci O(1), SHA-256, zstd)"]
        ORACLE["internal/oracle (feuille pure : mod 64b, Binet sci, FibCPU bin)"]
        COLAB["internal/colab (feuille pure : WSL CLI, SessionGuard, SSH)"]
    end

    subgraph NATIVE["Workers natifs compilés (stdin/stdout JSONL v2)"]
        CPU["engines/cpu-flint (fib_flint : C17, FLINT 3.6.0 AVX2, --list-range)"]
        CUDA["engines/cuda (fib_cuda : C++20/CUDA 13.0, cuda-ntt + cuda-cufft)"]
    end

    EXT["FibCPU/fibcalc (oracle local lecture seule : -format bin -q)"]

    MAIN --> CLI
    CLI --> BENCH
    CLI --> COLAB
    CLI --> FIBC
    CLI --> ORACLE
    CLI --> PROTO
    BENCH --> COLAB
    BENCH --> PROTO
    PROTO --> ORACLE

    PROTO -. "JSONL v2 local WSL2 ou SSH non-PTY" .-> CPU
    PROTO -. "JSONL v2 local WSL2 ou SSH non-PTY" .-> CUDA
    ORACLE -. "parité SHA-256 FIBC v1 (N <= 10^8)" .-> EXT
```

###### Orchestrateur Go zéro dépendance : 9 paquets, 9 arêtes, 3 feuilles pures et 10 invariants

Le module `github.com/agbruneau/Fibonacci/FibGPU` ([`FibGPU/go.mod`](../FibGPU/go.mod), `go 1.26`, sans `go.sum`) est verrouillé en bijection dans [`FibGPU/internal/arch_test.go`](../FibGPU/internal/arch_test.go) (**9 paquets, 9 arêtes, 3 feuilles pures, 2 paquets `*_test.go`-only, zéro cycle**) :

| # | Paquet Go | Nature | Arêtes | Imports internes autorisés (9 au total) | Responsabilité vérifiée |
|---:|---|---|---:|---|---|
| 1 | `cmd/fibgpu` | Entrée | 1 | `internal/cli` | Point d'entrée mince : `signal.NotifyContext` (`SIGINT`/`SIGTERM`), délégation à `cli.Run`, `os.Exit`. |
| 2 | `internal/cli` | Application | 5 | `bench`, `colab`, `fibc`, `oracle`, `protocol` | Analyseur CLI manuel sur **5 sous-commandes** (`run`, `list`, `verify`, `bench`, `colab`), résolution `--engine auto`, validations pré-vol `0 CU`, mapping `{0, 2, 3, 4, 5}`, rendu ASCII LF ou JSON (**`schema_version = 2`**). |
| 3 | `internal/bench` | Orchestration | 2 | `colab`, `protocol` | Campagnes sérielles sur session chaude (`--warmup 1`, `--runs 5`), `min`/`median`/`p95`/`max` et `cu_delta >= 0`. N'importe jamais `internal/oracle`. |
| 4 | `internal/protocol` | Protocole | 1 | `oracle` | Machine à états **`protocol_version = 2`** (`COMMIT → CHALLENGE → PROOF`) et `LIST_RESULT`, agnostique du transport. |
| 5 | `internal/fibc` | **Feuille pure** | 0 | *(aucun)* | Codec `"FIBC"` v1 mono- et multi-trames streaming, SHA-256, formateur `sci` `O(1)` sans `float64` (avec `Seek`), détection RFC 8878 (`28 B5 2F FD`) et `ZstdDecompressor`. |
| 6 | `internal/oracle` | **Feuille pure** | 0 | *(aucun)* | `FastDoublingModPairUint64` (0 alloc, Möller-Granlund `0 DIVQ`/limb), Binet intervalles `ExpectedSci` (`320 → 4 096` bits), `36 FORBIDDEN_PRIMES`, adaptateur binaire `FibCPUAdapter`. |
| 7 | `internal/colab` | **Feuille pure** | 0 | *(aucun)* | Passerelle WSL `google-colab-cli --auth=adc` (normalisation `wslpath -u --config` et détection d'authentification `classifyExitZeroStderrAuth`), `SessionGuard`, `doctor` (6 contrôles + `--check-mcp`), déploiement SHA-256, `--remote-build` et streaming SSH non-PTY. |
| 8 | `internal` | Test-only | 0 | *(aucun — `*_test.go` seul)* | Bijection DAG (`arch_test.go`) et **10 invariants** du dépôt (`invariants_test.go`). |
| 9 | `contracts` | Test-only | 0 | *(aucun — `*_test.go` seul)* | Harnais boîte noire sur binaire compilé (`FIBGPU_BIN`), 6 vecteurs `.fibc` + `vectors.json`, carte `FM-01`–`FM-28` (`28/28` vérifiés). |

Les **10 invariants mécanisés** ([`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go)) garantissent la propreté du sous-projet : `EncodingAndLF`, `PowerShell51Rules`, `ZeroThirdPartyDeps`, `NoGoRunInContracts`, `NoUnjustifiedNolint`, `SkillsHygiene`, `MonorepoIsolation`, `GoldenVectorsAligned`, `NoLegacyFlintTypes` et **`NoBase10Residuals`** (bannissant tout reliquat décimal dans les sources et contrats). Le durcissement Colab (`3941b4e`) a fiabilisé la passerelle WSL (`wslpath -u --config`), la détection des sorties `exit 0` portant une erreur d'authentification sur `stderr` (`classifyExitZeroStderrAuth`), le smoke test [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh) et la validation `colab-mcp`.

###### Architecture interne des trois moteurs natifs (optimisés & vérifiés `87/87`)

Les trois moteurs implémentent le Fast Doubling de Takahashi à 2 carrés par bit et ont passé l'audit complet (`87/87` constats résolus, `Builder ≠ Grader`, zéro base 10) :

| Moteur `FibGPU` | Cible & précision | Multiplication / transformée | Résolution des retenues & streaming | Plafonds & état vérifié |
|---|---|---|---|---|
| **`cpu-flint`** (`build/fib_flint`) | CPU x86-64 AVX2 (`mp_ptr` 64 bits, FLINT `3.6.0` + GMP `6.3.0` + MPFR `4.2.2` statiques PIC) | `flint_mpn_sqr` multithread (`T <= 8`, bascule `T = 7` selon RAM), SHA-NI confiné | Native GMP/FLINT `mpn` ; `--list-range` (2 tampons roulants `mpn_add`, 0 réalloc/terme) & `--list-stdin` ; `--decompress-zstd` | $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$ ; **vérifié `1M..10B`** (`6,70 s` compute / `9,38 s` wall à `10B`). |
| **`cuda-cufft`** (`build/fib_cuda --mode cufft`) | GPU NVIDIA FP64 (`perfRatio <= 8` ou `--allow-slow-fp64`), fatbinary `sm_75..sm_120` + `compute_90` | `CUFFT_D2Z` / `CUFFT_Z2D` + découpage signé $b(N_{\text{fft}}) \in [10, 18]$ | `SignedCarryOp` 6 bits (`0x24`) + CUB (`N_ext = N_fft + 6`) | `maxROE < 0,40`, `maxAbsVal < 2^52`, VRAM $\min(92\%, \text{libre} - 1\text{ GiB})$ ; **vérifié `1M..1B` sur RTX 5080** (garde `exit 4` à `10B`) et **`10B` natif sur `A100` (`780,6 ms`)**. |
| **`cuda-ntt`** *(défaut GPU)* (`build/fib_cuda --mode ntt`) | Tout GPU NVIDIA `sm_75..sm_120` (`int64` exact, `max_roe = null`) | NTT 4-step *in-place* DIF/carré/DIT fusionné, 2×64 bits ($p_1 = 2^{64}-2^{32}+1$, $p_2 = 2^{64}-2^{34}+1$) + radix-3 + CRT `uint128` + réductions batchées Montgomery | `CarryOp` `(G, P)` (`0x01`) tuilé `B_tile = 256` + CUB ; streaming hôte pinné fixe `16 MiB` (`<= 64 MiB`) | **Vérifié `1M..10B` sur RTX 5080** (`962,8 ms` compute / `1,43 s` wall, `141,1 MiB` RAM hôte) et Colab `A100`/`L4`/`T4` ; capacité théorique $3 \cdot 2^{30}$ ($2{,}227 \times 10^{11}$, `G4` 96 Go). |

---

##### Couche transversale — Suite de tests consolidée (`tests/`)

Introduite comme quatrième module Go autonome du monorepo ([`tests/README.md`](../tests/README.md), `module github.com/agbruneau/Fibonacci/tests`, **0 dépendance externe**, **`0 CU` strict**), la suite consolidée vérifie en boîte noire la parité complète `"FIBC"` v1 et `sci` `O(1)` entre `FibCPU`, `FibPolyglotte` et `FibGPU`.

| Paquet Go (`tests/`) | Responsabilité architecturale et tests exécutés |
|---|---|
| **`./fibc`** | Parseur et validateur `"FIBC"` v1 en **streaming `O(1)` RAM** (capable de digérer le flux `~868 Mo` de `F(10B)` sans surcharge mémoire), hachage SHA-256 à la volée et oracle modulaire à **8 nombres premiers** (`FastDoublingModUint64`). `11/11` tests unitaires PASS. |
| **`./runner`** | Registre unifié des **11 cibles** (`fibcpu:{fast,matrix,fft,all}`, `poly:{go,rust,ts,py}`, `fibgpu:{cpu-flint,cuda-ntt,cuda-cufft}`) + **`fibgpu verify`** hors ligne, compilation automatique optionnelle (`FIB_AUTO_BUILD`), pont WSL2 direct (`wsl -e`) avec `t.Skip` gracieux si WSL2/CUDA absent, normalisation des codes de sortie et garde stricte `0 CU` (`ErrColabForbidden` + tests négatifs). `6/6` tests PASS. |
| **`./conformance`** | Validation exhaustive contre les **26 goldens** (`N = 0..200 000`), l'oracle binaire **`oracle.fibc`**, **352 vérifications `sci`** (`P ∈ {1, 7, 15, 34}`), les **listes streaming sur 10 cibles** (`0..100`, `90..100`, indices arbitraires), les identités algébriques inter-approches (récurrence, Cassini, doublement, divisibilité), la vérification croisée **`fibgpu verify`** sur les flux produits par `FibCPU` et `FibPolyglotte`, et les contrats d'erreur négatifs. `8/8` tests PASS. |
| **`./highvalue`** | Banc de certification piloté par `FIB_TEST_TIER` : **`standard`** (`1M`, `10M` sur 11/11 cibles, `< 30 s`), **`high`** (`+ 100M` 8/8 cibles + `FibCPU → fibgpu verify`, `+ 1B` 6/6 cibles), **`extreme`** (`+ 10B` sur 5/5 cibles en streaming `O(1)` RAM). Exécute dans tous les paliers **`TestHighValueModularIdentities`** (identités croisées mod 8 premiers à `1M`) et **`TestHighValueVRAMGuard10B`** (`cuda-cufft` `exit 4` à `10B`). `3/3` tests PASS. |

**Lanceurs multiplateformes** : [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) (Windows PowerShell 5.1/7+, pur ASCII 7 bits) et [`scripts/test-consolidated.sh`](../scripts/test-consolidated.sh) (Linux / WSL2, sélection automatique de `go1.27.4` dans le cache toolchain) exposent les options `-Tier`/`--tier`, `-Package`/`--package`, `-Short`/`--short`, `-NoBuild`/`--no-build`, `-Report`/`--report` (générant systématiquement `.json` + `.md`) et `-Filter`/`--filter`.

---

##### Interface locale — Web Cockpit (`cockpit/`) et Atlas interactif (`architecture/atlas/`)

Cinquième module Go du dépôt ([`cockpit/README.md`](../cockpit/README.md), `module github.com/agbruneau/Fibonacci/cockpit`, `go 1.26.0`, binaire autonome avec SPA React 19 embarquée via `-tags embed_ui`), le **Web Cockpit** unifie l'exécution, l'observation temps réel, la gouvernance Colab `0 CU` et l'exploration documentaire des 3 laboratoires et de `tests/` sur `127.0.0.1:8765`, sans jamais importer aucun paquet `internal/` voisin (`NoNeighborInternalImports`).

<!-- SVG:cockpit-arch -->
```mermaid
flowchart LR
    subgraph UI["SPA React 19 + Vite 6 (Black Dark Blueprint / MWG)"]
        SHELL["AppShell (7 vues top-level / 12 vues fonctionnelles, 7 @layer CSS)"]
        STATE["8 hooks + 4 providers (useNavUi, useEnv, useJobs, useTelemetry)"]
        COMP["17 composants (dialog, TabList APG, LogViewer virtualisé, 4 charts SVG)"]
        SHELL --- STATE
        SHELL --- COMP
    end

    subgraph GO["Backend Go cockpit/ (20 paquets, 127.0.0.1:8765)"]
        API["internal/api (42 REST + 2 SSE, 22 ErrorCode, 16 ErrorActionID, CSP)"]
        SCHED["internal/scheduler (5 verrous, PersistingEventSink, benchmark)"]
        PRE["internal/preflight + discovery + telemetry + fibcapi + colab"]
        ADAPT["internal/adapters (fibcpu, fibpoly, fibgpu, suites, identities) + proc"]
        STORE["internal/store (JSONL .bak + SQLite WAL) & docsapi (os.Root)"]
        API --> SCHED
        API --> PRE
        API --> STORE
        SCHED --> ADAPT
    end

    ATLAS["Atlas interactif (architecture/atlas/ : 5 Archify + 5 Code Analysis)"]
    BIN["Binaires compilés (FibCPU, FibPolyglotte, FibGPU, tests/)"]

    UI -- "HTTP JSON + SSE + X-Cockpit-Token" --> API
    UI -. "iframe /architecture-docs/ + fibonacci:theme-sync" .-> ATLAS
    STORE -. "os.Root (hors presentation.html)" .-> ATLAS
    ADAPT -. "exec.CommandContext direct (zéro shell)" .-> BIN
```

###### Backend Go (`cockpit/`, 20 paquets, 66 fichiers prod / `24 850` LOC, `158` tests)

| Groupe de paquets | Paquets vérifiés | Responsabilités clés |
|---|---|---|
| **Entrée & configuration** | `cmd/cockpit`, `internal/config` | Point d'entrée HTTP boucle locale (`127.0.0.1:8765`, `--version` injecté par `-ldflags`), résolution des chemins, drapeaux (`--data-dir`, `--store jsonl\|sqlite`, `--allow-colab`, `--no-open`). |
| **API HTTP, SSE & sécurité** | `internal/api` | **47 routes HTTP** : **42 REST + 2 SSE** sous `/api/v1/*` (dont `GET /api/v1/benchmarks` et `GET /api/v1/benchmarks/{jobId}`), `2` routes `/architecture-docs*` et `1` SPA `GET /`. **16 événements SSE** (incluant `locks.updated`, `colab.sessions`), **22 `ErrorCode`**, **16 `ErrorActionID`**, jeton `X-Cockpit-Token` + tickets SSE éphémères `30 s` (`tickets.go`), CSP durcie (`security.go`). |
| **Ordonnancement & pré-vol** | `internal/scheduler`, `internal/preflight`, `internal/discovery`, `internal/telemetry` | **5 verrous** mutualisés (`locks.go`) empêchant les collisions GPU/build/bench, **`PersistingEventSink`** reliant le flux SSE à la persistance, orchestration des campagnes (`benchmark.go`), estimations mémoire/ROE pré-vol, découverte d'environnement/toolchains (`mtime`, `git`) et télémétrie CPU/RAM/GPU (`nvidia-smi`). |
| **Adaptateurs & sous-processus** | `internal/adapters/{fibcpu,fibpoly,fibgpu,suites,identities}`, `internal/proc`, `internal/colab` | Exécution boîte noire directe des binaires compilés (`exec.CommandContext`, zéro shell, rédaction de secrets `proc/redact.go`), normalisation des codes de sortie (`exitnorm.go`), gouvernance Colab `0 CU` par défaut (`colab/budget.go`, `colab/session.go`). |
| **Données, `FIBC` & Atlas** | `internal/store`, `internal/fibcapi`, `internal/docsapi`, `internal` (sentinelle) | Persistance locale **`JSONLStore` avec sauvegarde `.bak`** et **`SQLite` en mode WAL** (`store/`), streaming et inspection multi-trames `.fibc`/`.fibc.zst` (`fibcapi/`), confinement **`os.Root`** sur `architecture/atlas/` excluant `presentation.html` (`docsapi/store.go`), et **5 invariants AST** (`invariants_test.go`). |

###### Frontend SPA (`cockpit/web/`, React 19 / Vite 6 / TypeScript `ES2023`)

Gouverné par la politique [`AGENTS.md`](../AGENTS.md) (**Black Dark Blueprint** & *Modern Web Guidance*) :
- **Cascade CSS et accessibilité** : 7 feuilles organisées en **`@layer reset, tokens, base, layout, components, views, utilities;`** (`cockpit/web/src/styles/`), contrastes WCAG AA `>= 4,5:1` (`--accent-gpu-text`, `--accent-rose-text`, `--accent-colab`), non-texte WCAG 1.4.11 `>= 3,0:1` (`--border-control`, `--focus-ring`), thème **`[data-theme="high-contrast"]`** WCAG AAA `>= 7,0:1` et `@media (forced-colors: active)` (grille blueprint désactivée). **`0` prop `style={{...}}` inline JSX** (`LogViewer.tsx` utilise exclusivement `ref.current.style.setProperty` pour `--lv-total-h` et `--lv-offset-y`, compatible CSP `style-src 'self'`) et **`0` suppression de lint**.
- **Vues, composants et état** : **7 vues top-level** (`Dashboard`, `Studio`, `Experts`, `Benchmarks`, `Conformance`, `History`, `Architecture`, raccourcis `g d/s/e/b/i/h/a`) déclinées en **12 vues fonctionnelles** (`+4` onglets Experts `FibCPU`/`FibPolyglotte`/`FibGPU local`/`FibGPU Colab` + `FibcInspectorView` multi-trames dans `Conformance`), réparties sur **20 fichiers** dans `views/` (dont `StudioView` découpée en 5 modules et `FibGpuColabView` + 4 panneaux `views/colab/*`), **17 composants** (`<dialog>` natif `ModalDialog`, `<TabList>` APG, `<LogViewer>` virtualisé sur **`LogRingBuffer`**, 4 graphiques SVG `BoxBarChart`/`GpuSparkline`/`LogLogChart`/`MaxRoeGauge`), et **8 hooks / 4 providers** (`useNavUi`, `useEnv`, `useJobs`, `useTelemetry`).
- **Portes qualité frontend** : **19 suites / `102` tests Vitest** (`cockpit/web/src/__tests__/`) et **4 specs / `11` tests E2E Playwright** (`cockpit/web/e2e/`).

###### Atlas architectural interactif (`architecture/atlas/`)

Portail **100 % hors ligne** ([`architecture/atlas/index.html`](atlas/index.html), [`manifest.json`](atlas/manifest.json), [`manifest-data.js`](atlas/manifest-data.js), synchronisé au `2026-12-11` sur la révision `e9e53d8`) réunissant **10 artefacts HTML autonomes** générés hors ligne par l'outil CLI Archify puis harmonisés sur le design system **Black Dark Blueprint** (CSP sans réseau externe, contraste AAA, zéro police distante) par [`scripts/harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) (`10/10` PASS) et validés par [`scripts/verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) (`3/3` PASS) :
- **5 diagrammes interactifs Archify (`192` citations vérifiées, `0` diagnostic)** : `fibonacci-architecture` (`23` citations), `fibonacci-repo-tree` (`82` citations, `40` nœuds), `fibgpu-protocol-sequence` (`18` citations), `cockpit-job-lifecycle` (`33` citations) et `fibc-parity-dataflow` (`36` citations).
- **5 diagnostics Code Analysis (`311` fichiers analysés, `63` modules, `149` arêtes, `191` constats, `0` erreur, `0` cycle d'import runtime)** : `root-ts` (`77` fichiers / `14` modules / `22` arêtes, mode 3D hybride `#bauify-atlas3d`), `fibcpu-go` (`128` / `21` / `48`), `cockpit-go` (`62` / `19` / `69`, incluant `internal/docsapi`), `fibgpu-go` (`37` / `7` / `9`) et `tests-go` (`7` / `2` / `1`).

En mode embarqué dans `ArchitectureView`, le portail synchronise son thème et ses liens profonds via le protocole **`fibonacci:theme-sync` v1** (`postMessage` sur origine locale vérifiée).

---

#### 3.4.3 Architecture des données (*Data architecture*)

Les moteurs de calcul (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `tests/`) restent **strictement sans base de données** (*stateless* / fichiers plats) : leurs données transitent sous forme de flux binaires en mémoire ou en streaming, d'exports canoniques sur disque, d'oracles immuables versionnés en lecture seule et du profil optionnel de calibration JSON de `FibCPU`. En surcouche optionnelle locale, le **Web Cockpit (`cockpit/`)** persiste l'historique d'exécution et la gouvernance locale dans **`JSONLStore`** (avec rotation et sauvegarde `.bak`) ou **`SQLite`** en mode WAL, sert l'Atlas en lecture seule via **`FileStore` (`os.Root`)** et consomme le catalogue statique [`architecture/atlas/manifest.json`](atlas/manifest.json) / [`manifest-data.js`](atlas/manifest-data.js).

##### Convergence 100 % binaire et élimination du mur de la base 10

Les trois laboratoires ont éliminé toute sérialisation décimale base 10 ($O(M(B)\log B)$) sur $F(n)$ et partagent exactement deux formats de données : la trame binaire **`"FIBC"` v1** et la notation scientifique **`sci` / `--exp` en $O(1)$**.

| Approche | Représentation arithmétique en mémoire | Sortie binaire & scientifique `O(1)` |
|---|---|---|
| **`FibCPU/` (FibCalc)** | `*math/big.Int` + résidus Fermat `internal/bigfft` (FFT récursive `> 1 152` mots, `largeWordPools` 20 classes quart d'octave) ; `*gmp.Int` (`-tags gmp`) ; `uint64` pur pour $n \le 93$. | **`internal/fibc`** (`-format bin`, `-list`, `-range` en streaming) + **`internal/bigfft/scientific.go`** (`sciFloat` `O(1)` jusqu'à `bitLen < 7,66×10^18`, `P ∈ [1, 34]`, *half-to-even*, zéro base 10). |
| **`FibPolyglotte/` (Fib)** | **Go/Rust** : `math/big` / `num-bigint` + NTT binaire `2^32` (2 premiers 64b, CRT 128b). **TS** : V8 `bigint` + NTT binaire `2^26` (3 premiers 32b, `worker_threads`). **Python** : 100 % `int` natif Karatsuba (`ADR-0006`). | **`--format bin`** (`"FIBC"` v1 par défaut, 2 tampons roulants `O(N)` RAM pour `--list <= 100 000`) + **`--exp`** `O(1)` (arithmétique entière pure, zéro `float64`) + **`--format none`**. |
| **`FibGPU/`** | **`cpu-flint`** : `mp_ptr`/`mp_size_t` 64 bits (`flint_mpn_sqr`, zéro `mpz_t`/`fmpz_t`). **`cuda-cufft`** : coefficients signés FP64. **`cuda-ntt`** : mots 48 bits en double NTT 64 bits ($p_1, p_2$) + CRT `uint128`. | **`internal/fibc`** (`"FIBC"` v1 mono- et multi-trames streaming, `--zstd` RFC 8878 + xxHash64, `sci` `O(1)` avec `Seek` sur fichier non compressé ; `--export-dec` supprimé). |
| **`tests/` (Consolidé)** | Parseur/validateur streaming `O(1)` RAM (`tests/fibc`) sans matérialisation des ~868 Mo de `F(10B)`. | Calcule à la volée `bitlen`, `SHA-256` et 8 résidus premiers sur le flux `"FIBC"` v1 de chaque cible. |

##### Spécification binaire canonique partagée `"FIBC"` v1 et notation `sci` `O(1)`

Implémenté de manière identique dans `FibCPU/internal/fibc`, `FibPolyglotte/` (Go, Rust, TS, Python), [`FibGPU/internal/fibc/format.go`](../FibGPU/internal/fibc/format.go), [`FibGPU/engines/cpu-flint/src/fibc_io.c`](../FibGPU/engines/cpu-flint/src/fibc_io.c), [`FibGPU/engines/cuda/include/fibc.hpp`](../FibGPU/engines/cuda/include/fibc.hpp) et `tests/fibc` :

| Décalage (octets) | Taille | Champ | Type / encodage | Règle normative et validation |
|---:|---:|---|---|---|
| `0..3` | `4` | `magic` | ASCII fixe `"FIBC"` (`46 49 42 43`) | Rejet immédiat (`ErrInvalidFormat`, code `3`) sur tout autre en-tête. |
| `4..7` | `4` | `version` | `uint32_le` | Doit valoir exactement `1` (`01 00 00 00`). |
| `8..15` | `8` | `n` | `uint64_le` | Indice exact de $F(n)$. |
| `16..23` | `8` | `bitlen` | `uint64_le` | Nombre exact de bits significatifs de $F(n)$. Invariant strict : **`bitlen == 0` si et seulement si `n == 0`**. |
| `24 .. 24+8L-1` | `8 × L` | `limbs[0..L-1]` | $L$ mots `uint64_le` (LSW-first) | $L = 0$ si `bitlen == 0`, sinon $L = \lfloor(\text{bitlen}-1)/64\rfloor + 1$. Limbe de tête non nul : `64*(L-1) + bits.Len64(topLimb) == bitlen`. |

- **Listes streaming** : concaténation directe de trames `"FIBC"` v1 auto-cadrées sans séparateur (ex. `0,10,93` = `24 + 32 + 32 = 88` octets). Aucun checksum interne dans la trame ; le SHA-256 porte sur le flux `"FIBC"` v1 décompressé.
- **Encapsulation `--zstd` (`FibGPU`)** ([`FibGPU/internal/fibc/zstd.go`](../FibGPU/internal/fibc/zstd.go)) : cadre RFC 8878 (`28 B5 2F FD`) avec somme **xxHash64 obligatoire** (`ZSTD_c_checksumFlag = 1`), rejetée en code `3` si tronquée ou corrompue.
- **Notation scientifique `O(1)` (`sci` / `--exp`)** : `"0"` pour $F(0)$, sinon `<d>.<P-1 chiffres>e+<exp>` (`<d>e+<exp>` si $P = 1$), $P \in [1, 34]$ (défaut `7`), exposant `>= 2` chiffres (`e+00`, `e+05`, `e+2089876`), arrondi IEEE *half-to-even* avec report `9.999... → 1.000...e+(e+1)`, sans `float64` ni conversion base 10.

##### Jeux d'oracles immuables et vecteurs versionnés

1. **`FibCPU` — [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json)** : **26 paires** jusqu'à $N = 200\,000$, générées par [`FibCPU/cmd/generate-golden/main.go`](../FibCPU/cmd/generate-golden/main.go) (`math/big` itératif, 0 import interne), également lues par `FibGPU/scripts/check-wsl.sh` et `tests/conformance`.
2. **`FibPolyglotte` — [`FibPolyglotte/contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc)** : **2 001 trames `"FIBC"` v1** (`F(0)..F(2000)`, **`229 464` octets**, `F(2000)` = `1 388` bits / `22` limbes), générées en binaire pur par [`FibPolyglotte/contracts/generer_oracle.py`](../FibPolyglotte/contracts/generer_oracle.py) (Binet binaire `math.isqrt`, zéro `decimal`) et auto-vérifiées par [`FibPolyglotte/contracts/oracle.ts`](../FibPolyglotte/contracts/oracle.ts) (`ORA-01..06`).
3. **`FibGPU` — [`FibGPU/contracts/vectors.json`](../FibGPU/contracts/vectors.json)** : **6 vecteurs binaires dorés** (`fib_{0,1,2,10,93,94}.fibc`) vérifiés par `GoldenVectorsAligned` ([`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go)), couvrant la frontière 1 limb (`n = 93`, 64 bits) → 2 limbs (`n = 94`, 65 bits) avec empreinte SHA-256 et `sci` vérifiés :

| Fichier doré | `n` | `bitlen` | `num_limbs` | `byte_len` | `sci` (`P = 7`) | Préfixe `sha256` vérifié |
|---|---:|---:|---:|---:|---|---|
| `fib_0.fibc` | `0` | `0` | `0` | `24` | `0` | `67b6ceb9a5c95142…` |
| `fib_1.fibc` | `1` | `1` | `1` | `32` | `1.000000e+00` | `ecf68c7458b1ee81…` |
| `fib_2.fibc` | `2` | `1` | `1` | `32` | `1.000000e+00` | `04430251295ec069…` |
| `fib_10.fibc` | `10` | `6` | `1` | `32` | `5.500000e+01` | `f79e25801337ebbd…` |
| `fib_93.fibc` | `93` | `64` | `1` | `32` | `1.220016e+19` | `09d4cd1a9ef5b7c8…` |
| `fib_94.fibc` | `94` | `65` | `2` | `40` | `1.974027e+19` | `4ceedd994c273333…` |

##### Persistance locale et atomicité

- **Profil de calibration JSON v5 (`FibCPU`)** : [`~/.fibcalc_calibration.json`](../FibCPU/internal/calibration/profile.go) (`ProfileVersion = 5`, TTL `168h`, permissions `0600`, écriture temporaire + `renameAtomic`).
- **Atomicité post-`PROOF` (`FibGPU`)** : le worker n'écrit `--export-bin` qu'après émission et `fflush` de `PROOF` ; l'orchestrateur valide `PROOF` avant `os.Rename` local ou streaming SSH brut + `rm -f` distant ([`FibGPU/internal/colab/export.go`](../FibGPU/internal/colab/export.go)).
- **Rapports consolidés (`tests/`)** : `FIB_REPORT_PATH` écrit systématiquement la paire `.json` + `.md`.
- **Persistance locale Web Cockpit (`cockpit/internal/store/`)** : double moteur sélectionnable (`--store jsonl` par défaut via [`jsonl.go`](../cockpit/internal/store/jsonl.go) avec sauvegarde automatique `.bak` sur réécriture/récupération, ou `--store sqlite` via [`sqlite.go`](../cockpit/internal/store/sqlite.go) en mode WAL + migration [`migrate.go`](../cockpit/internal/store/migrate.go)), identifiants ordonnés `UUIDv7` ([`uuidv7.go`](../cockpit/internal/store/uuidv7.go)), export/archivage et confinement lecture seule [`docsapi/store.go`](../cockpit/internal/docsapi/store.go) (`os.Root`).

---

#### 3.4.4 Architecture d'intégration (*Integration architecture*)

L'intégration repose sur des **interfaces locales inter-processus** (`stdin`/`stdout`/`stderr`, CLI, fichiers plats, pont `wsl -e`), sur l'**API locale HTTP/SSE** du Web Cockpit (`127.0.0.1:8765`, `42` REST + `2` SSE, `fibonacci:theme-sync`) et sur un **tunnel SSH non-PTY** opt-in vers Google Colab.

##### Protocole JSONL v2 *commit-then-challenge* (`< 2 Ko`) — `FibGPU` orchestrateur ↔ worker natif

Spécifié dans [`FibGPU/internal/protocol/messages.go`](../FibGPU/internal/protocol/messages.go) et [`FibGPU/internal/protocol/session.go`](../FibGPU/internal/protocol/session.go) (**`protocol_version = 2`**, plafond `2 048` octets/ligne, `DisallowUnknownFields()`) :

| # | Message & sens | Champs JSON v2 vérifiés | Rôle protocolaire |
|---:|---|---|---|
| **1** | `COMMIT` *(worker → orchestrateur)* | `type`, `protocol_version: 2`, `engine`, `n`, `bitlen`, `num_limbs`, `sha256`, **`sci`** (`O(1)`), `compute_ms`, `max_roe` (`null` pour `cpu-flint`/`cuda-ntt`, `< 0,40` pour `cuda-cufft`). | Émis avant toute lecture `stdin`. Prévalidé contre Binet `ExpectedSci` et contre `FibCPU -format bin -q` (SHA-256 direct pour `N <= 10^8`). |
| **2** | `CHALLENGE` *(orchestrateur → worker)* | `type`, `protocol_version: 2`, `primes` (**8** premiers distincts dans $[2^{62}, 2^{63})$ hors `36 FORBIDDEN_PRIMES`, encodés en chaînes ASCII `^[0-9]+$`). | Empêche toute pré-calculation ; vérifiés par Miller–Rabin 64 bits (7 bases Sinclair 2011) côté worker. |
| **3** | `PROOF` *(worker → orchestrateur)* | `type`, `protocol_version: 2`, `fn_mod_p[8]`, `fnm1_mod_p[8]`, `cassini_ok`, `doubling_ok`, `verify_ms`. | Réduction non tautologique des mêmes tampons de limbs ; validée contre `FastDoublingModPairUint64` (0 alloc). |

La sous-commande `fibgpu list` emploie le message `LIST_RESULT` sur un worker persistant (`--list-range` / `--list-stdin`). Le rapatriement `--export-bin` sur Colab utilise le streaming SSH brut `colab --auth=adc ssh -s <name> -- cat <tmp> </dev/null` + `rm -f` sous `context.WithoutCancel`.

##### Contrats CLI, suite consolidée `tests/` et codes de sortie

- **`FibPolyglotte/` ([`contracts/cli.test.ts`](../FibPolyglotte/contracts/cli.test.ts))** : **549 tests** (`6` `ORA-01..06` + `15` `HAR-1..11`/sonde fd 2 + `4 × 132` cas CLI binaires/`--exp`/listes), plus boucle différentielle isolée (`HAR-6`) et certification streaming `echelle.ts`.
- **`FibGPU/` ([`contracts/feature_map.md`](../FibGPU/contracts/feature_map.md))** : **28/28 scénarios `FM-01..FM-28`** sur binaire compilé (`NoGoRunInContracts`), JSON **`schema_version = 2`**.
- **`tests/` ([`tests/README.md`](../tests/README.md))** : intègre en boîte noire les **11 cibles** (binaires Windows natifs + pont `wsl -e` pour `FibGPU` ELF) + `fibgpu verify`, normalisant les drapeaux (`-format bin`/`--format bin`, `-format sci`/`--exp`, `-list`/`--list`/`list`) et les codes de sortie divergents :

| Code | `FibCPU/` (`internal/apperrors/errors.go`) | `FibPolyglotte/` (`CONTEXT.md`) | `FibGPU/` (`internal/cli/exitcodes.go`) | Harmonisation inter-projets |
|---:|---|---|---|---|
| **`0`** | `ExitSuccess` | Succès | `ExitOK` | **Commun** aux 3 approches |
| **`1`** | `ExitErrorGeneric` / I/O | Hors contrat (I/O Go) | *Non utilisé* | Spécifique `FibCPU` |
| **`2`** | **`ExitErrorTimeout`** (`DeadlineExceeded`) | **Erreur d'usage / borne** | **`ExitUsage`** (`0 CU`) | **Divergence** (`timeout` vs `usage`) |
| **`3`** | `ExitErrorMismatch` (`-algo all`) | Discordance (`--algo all`) | `ExitVerifyFailed` (FIBC/preuve/`maxROE`) | **Commun** (échec d'exactitude / vérif) |
| **`4`** | `ExitErrorConfig` (flags / positionnel / RAM) | *Non utilisé* | `ExitInfra` (binaire/RAM-VRAM/FP64/Colab) | **Divergence** (`config` vs `infra/ressources`) |
| **`5`** | *Non utilisé* | *Non utilisé* | **`ExitTimeoutOrCanceled`** (`--timeout`/signal) | Spécifique `FibGPU` |
| **`130`** | **`ExitErrorCanceled`** (`SIGINT`/`SIGTERM`) | *Hors contrat* | *Non utilisé* (remplacé par `5`) | **Divergence** (`130` vs `5` sur signaux OS) |

##### Pont oracle binaire en lecture seule (`FibGPU` → `FibCPU`), API Web Cockpit et ponts externes

- **Pont binaire `FibGPU` → `FibCPU`** ([`FibGPU/internal/oracle/fibcpu.go`](../FibGPU/internal/oracle/fibcpu.go)) : invoque localement `../FibCPU/fibcalc(.exe) -n <N> -algo fast -format bin -q` (parité SHA-256 `"FIBC"` v1 directe jusqu'à **$N \le 10^8$**, sans aucune conversion base 10 ; désactivable par `--no-fibcpu`). `FibGPU/scripts/check-wsl.sh` lit aussi les `26` goldens de `FibCPU` sous garde `MonorepoIsolation`.
- **API locale Web Cockpit (`cockpit/internal/api/`)** : expose **47 routes HTTP** sur `127.0.0.1:8765` — **42 routes REST + 2 flux SSE** sous `/api/v1/*` (dont `GET /api/v1/benchmarks`, `GET /api/v1/benchmarks/{jobId}`, `GET /api/v1/jobs/{id}/stream` et `GET /api/v1/telemetry/stream`), `2` routes `/architecture-docs*` et `1` SPA `GET /`. Les flux SSE publient **16 types d'événements** (dont `locks.updated` et `colab.sessions`) avec tickets éphémères `30 s` ; les erreurs structurées mappent **22 `ErrorCode`** vers **16 `ErrorActionID`** exploitables dans l'UI. L'intégration entre `ArchitectureView` et l'Atlas embarqué s'appuie sur le contrat `postMessage` **`fibonacci:theme-sync` v1** (thème `blueprint`/`high-contrast` et liens profonds).
- **Ponts externes `FibGPU`** : décompression `.fibc.zst` déléguée à `zstd -dc` (repli `build/fib_flint --decompress-zstd` uniquement sur `exec.ErrNotFound`), `google-colab-cli 0.8.1` (`--auth=adc` en WSL2 avec `wslpath -u --config` et détection `classifyExitZeroStderrAuth` issue du durcissement `3941b4e`) et `colab-mcp v1.0.1` validé sous Windows ([`FibGPU/docs/colab-antigravity-setup.md`](../FibGPU/docs/colab-antigravity-setup.md)).

---

#### 3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)

##### Topologies cibles, conteneurisation et exclusion TPU

| Composant | Systèmes d'exploitation et matériel vérifiés | Conteneurisation & isolation runtime |
|---|---|---|
| **`FibCPU/`** | Windows 11, Linux, macOS, WSL2 (`go 1.26.1+` / `1.27.4`), `-tags gmp`, `-tags purego` (32 bits hors CI ; WASI exclu). | [`FibCPU/Dockerfile`](../FibCPU/Dockerfile) 2 étapes (`golang:1.26-bookworm` → `distroless/base-debian12` épinglés par digest OCI multi-arch, `USER nonroot:nonroot`, `LICENSE` + `NOTICE`) ; [`.devcontainer`](../FibCPU/.devcontainer/devcontainer.json). |
| **`FibPolyglotte/`** | Windows 11 (`go1.27.4`, `rustc 1.99.1` GNU, `node v26.14.0`, `Python 3.14.10`) et Linux. | Processus compilés/isolés via `contracts/lancement.ts` (`.build/fib.exe`, `rust/target/release/fib.exe` LTO, `.build/ts/cli.js`, `python -I -S`). |
| **`FibGPU/`** | Orchestrateur Go : Windows 11 PS 5.1, Linux, WSL2 (`0 CU`). Natifs : WSL2 Ubuntu 24.04 AVX2 + NVIDIA CUDA `13.0` (`sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`, `--cudart static`). Cloud : Google Colab opt-in (`A100`/`L4`/`T4` validés ; **TPU exclus**). | Binaire autonome Go + `build/fib_flint` (statique `-fPIC` GMP `6.3.0`/MPFR `4.2.2`/FLINT `3.6.0`) + `build/fib_cuda`. |
| **`tests/`** | Windows 11 PS 5.1/7+ (`scripts/test-consolidated.ps1` + pont `wsl -e`) et Linux/WSL2 (`scripts/test-consolidated.sh`, auto-détection `go1.27.4`). | Module Go autonome (`0` dép. tierce, `0 CU`), streaming `O(1)` RAM, `t.Skip` gracieux si WSL2/CUDA indisponible. |
| **`cockpit/` & `architecture/atlas/`** | Windows 11 PS 5.1/7+ (`scripts/cockpit.ps1`) et Linux/WSL2 (`scripts/cockpit.sh`), navigateur moderne (Baseline Widely Available, hors ligne strict). | Binaire Go unique (`cockpit/build/cockpit[.exe]`) embarquant la SPA (`-tags embed_ui`), écoute exclusive `127.0.0.1:8765`, `FileStore os.Root` sur `architecture/atlas/`, `0` requête externe. |

##### Dimensionnement RAM / VRAM et gardes matérielles

| Composant | Formule / plafond vérifié | Comportement en dépassement |
|---|---|---|
| **`FibCPU` — `EstimateMemoryUsage(n)`** | Recalibré `ADR-0016` (`cacheMaxBytes = 512 MiB`, `overheadPoolWarmMaxBytes = 768 MiB`) : `~24,9 Mo` ($10^6$), `~159 Mo` ($10^7$), `~1,3 Go` ($10^8$), `~2,7 Go` ($10^9$), **`15,8 Go` ($10^{10}$)**. Plafond adressable `2^48` octets. | Refus pré-calcul si `--memory-limit` ou `2^48` dépassé (`exit 4`). |
| **`FibGPU` — `cpu-flint`** | $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$, auto-threads `<= 8` avec bascule `T = 7` si nécessaire. | Sortie propre avant allocation (`exit 4`). |
| **`FibGPU` — `cuda-cufft`** | VRAM $\min(92\% \text{ libre}, \text{libre} - 1\text{ GiB})$, `FP32/FP64 <= 8` (sauf `--allow-slow-fp64`), `maxROE < 0,40`. | `exit 4` vérifié en direct à `10B` sur RTX 5080 16 Gio (`19,56 Go > 15,78 Go`). |
| **`FibGPU` — `cuda-ntt`** | 2 tampons VRAM *in-place* + staging hôte pinné fixe `16 MiB` (`<= 64 MiB`). Capacité : `10B` vérifié sur 16 Gio (`141,1 MiB` RAM hôte) ; cible $3 \cdot 2^{30}$ ($2{,}227 \times 10^{11}$, `~80,76 Go` VRAM sur `G4` 96 Go). | Rejet propre `exit 4` si VRAM insuffisante. |

##### Vue d'ensemble des plages d'échelle et mesures vérifiées

<!-- SVG:perf-overview -->
```mermaid
flowchart LR
    R1["Régime 1 : N <= 10M\n11/11 cibles vérifiées (0 CU)\npoly:go 10,5 ms (1M) · fibcpu 27,7 ms (10M)"]
    R2["Régime 2 : 100M .. 1B\nCPU AVX2 & GPU CUDA\ncpu-flint 56,7 ms (100M) · cuda-ntt 477 ms (1B)"]
    R3["Régime 3 : 10B vérifié .. 2,227e11 cible\n5/5 cibles SHA-256 725499faec5b\ncuda-ntt 1,43 s (RTX 5080) · A100 cufft 781 ms"]
    R1 --> R2 --> R3
```

###### 1. Parité SHA-256 et temps wall-to-wall vérifiés en direct sur le même hôte (`tests/`, `0 CU`)

**Station de mesure unique** : Windows 11 + WSL2 Ubuntu 24.04, Intel Core Ultra 9 275HX (24 threads, 64 Gio RAM), RTX 5080 Laptop 16 Gio (`sm_120`), `go1.27.4`, `rustc 1.99.1`, `node v26.14.0`, `Python 3.14.10`, flux binaire canonique `"FIBC"` v1 complet (incluant démarrage processus, pont `wsl -e` pour `FibGPU` et hachage SHA-256 en streaming `O(1)` RAM) :

| Échelle | $N$ | `bitlen` | `SHA-256[:12]` | `sci` (`P = 7`) | Cibles vérifiées & temps wall-to-wall (ms) |
|---|---:|---:|---|---|---|
| **`1M`** | `1 000 000` | `694 241` | `465629b3b1ae` | `1.953282e+208987` | **11/11** : `poly:go` **10,5** · `poly:rust` 11,0 · `fibcpu:fft` 14,0 · `fibcpu:fast` 14,4 · `fibcpu:matrix` 16,2 · `fibcpu:all` 16,9 · `poly:py` 40,8 · `poly:ts` 43,5 · `cpu-flint` 129,5 · `cuda-ntt` 360,8 · `cuda-cufft` 378,9 (`roe=0,0025`) · `verify` 27,5 |
| **`10M`** | `10 000 000` | `6 942 418` | `eecaad085086` | `1.129834e+2089876` | **11/11** : `fibcpu:fast` **27,7** · `fibcpu:fft` 29,1 · `poly:go` 37,5 · `poly:rust` 41,4 · `fibcpu:all` 51,6 · `fibcpu:matrix` 55,7 · `cpu-flint` 115,4 · `cuda-ntt` 323,8 · `cuda-cufft` 325,8 (`roe=0,0078`) · `poly:ts` 610,4 · `poly:py` 732,8 |
| **`100M`** | `100 000 000` | `69 424 191` | `db66424f296e` | `4.737103e+20898763` | **8/8** : `fibcpu:fast` **135,5** · `fibcpu:fft` 140,7 · `cpu-flint` 174,1 · `poly:go` 266,6 · `poly:rust` 293,0 · `cuda-ntt` 350,7 · `cuda-cufft` 381,0 (`roe=0,0127`) · `poly:ts` 1 785,8 · `verify` 134,2 |
| **`1B`** | `1 000 000 000` | `694 241 913` | `c084099bdc04` | `7.952318e+208987639` | **6/6** : `cuda-ntt` **476,9** · `cuda-cufft` 625,5 (`roe=0,0117`) · `cpu-flint` 756,6 · `fibcpu:fast` 1 276,6 · `poly:rust` 1 939,3 · `poly:go` 2 231,1 |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `725499faec5b` | `1.413521e+2089876402` | **5/5** : `cuda-ntt` **1 429,9** · `cpu-flint` 9 377,6 · `fibcpu:fast` 13 557,6 · `poly:rust` 19 229,1 · `poly:go` 21 934,2 (`cuda-cufft` garde VRAM `exit 4` en 287,8 ms) |

###### 2. Compléments `compute_ms` pur : `FibCPU` `ADR-0016`, `FibPolyglotte` `ADR-0006` et `FibGPU` local + Colab

- **`FibCPU` (`ADR-0016`, station 24 threads PGO, sans `GOMEMLIMIT`)** : `win-fast` `100M` **`72,39 ms`**, `1B` **`789,80 ms`**, `10B` **`8,795 s`** (`10,90 GiB`, `gc=0`) ; `wsl-fast` `10B` **`10,662 s`** (`10,63 GiB`, `gc=0`). *(Repère antérieur `v5.1.0` 2 vCPUs Xeon : `58,99 ms` à `10M`, `1,13×` de `libgmp`.)*
- **`FibPolyglotte` listes binaires (`ADR-0006`, `--list 10000` avant décimal vs après `--format none` calcul pur)** : Go `4,25 → 0,504 ms` (**`8,4×`**), Rust `5,97 → 0,202 ms` (**`29,6×`**), TS `9,01 → 6,687 ms` (`1,35×`), Python `26,61 → 1,062 ms` (**`25,1×`**).
- **`FibGPU` local WSL2 (`compute_ms` médian, [`FibGPU/README.md`](../FibGPU/README.md))** : `cpu-flint` `1,41 ms` (`1M`), `6,93 ms` (`10M`), `56,70 ms` (`100M`), `6 702,05 ms` (`10B`) ; `cuda-ntt` RTX 5080 **`236,11 ms`** (`1B`), **`962,82 ms`** (`10B`, `1 241,27 ms` wall, **`141,1 MiB`** RAM hôte).
- **`FibGPU` Google Colab (opt-in, `2,53 CU`, `0` orphelin, session chaude à `10B`)** : **`A100 cuda-cufft` natif `780,55 ms`** (`max_roe = 0,0472`, `1,21×` devant `A100 cuda-ntt` `944,78 ms`), `L4 cuda-ntt` `1 922,67 ms` (`1,57×` devant `L4 cuda-cufft` `3 013,56 ms`), `T4 cuda-ntt` `3 218,65 ms`. **`G4` (96 Go) / `H100`** indisponibles lors de la campagne (`0,00 CU`) : la plage `100B..2,227 × 10^11` reste capacité de conception.

---

#### 3.4.6 Architecture de sécurité (*Security architecture*)

Bien qu'aucun service réseau externe ne soit exposé et qu'aucune donnée personnelle ne soit stockée, le monorepo inclut désormais un serveur HTTP local (`cockpit/` sur `127.0.0.1:8765`). La sûreté mathématique, le durcissement HTTP/CSP/FS du Web Cockpit, la sécurité de la chaîne d'approvisionnement, l'isolation mémoire, la garantie `0 CU` et l'authentification cloud sont contrôlés de manière explicite et mécanisée.

##### Modèle de menace et limites de garantie (`FibGPU` & `tests/`)

- **Menaces couvertes** : fautes accidentelles de calcul (arrondi FP64, retenue, bug noyau GPU/CPU), corruptions mémoire, erreurs de transport SSH/pipe, troncature ou altération `.fibc(.zst)` et dépassement involontaire de budget cloud (fuites de VM Colab).
- **Garantie quantitative** : le protocole *commit-then-challenge* v2 à 8 défis premiers aléatoires dans $[2^{62}, 2^{63})$ borne $P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ à $n = 10^{10}$ et `0` sur tout bit isolé (`ADR-0001` `D6`).
- **Hors périmètre assumé (worker byzantin)** : la certification indépendante d'un fichier exporté requiert **`fibgpu verify`** (qui relit le fichier localement, recalcule SHA-256, `sci` `O(1)`, 8 résidus premiers et recoupe `FibCPU` jusqu'à $N \le 10^8$).

##### Cryptographie, tirage des défis et intégrité des artefacts

- **Entropie et primalité** ([`FibGPU/internal/oracle/primes.go`](../FibGPU/internal/oracle/primes.go)) : 8 défis générés par rejet via `crypto/rand` + `big.Int.ProbablyPrime(0)` dans $[2^{62}, 2^{63})$ hors `36 FORBIDDEN_PRIMES`, re-vérifiés côté worker par Miller–Rabin 64 bits (7 bases Sinclair 2011).
- **Intégrité et atomicité** : SHA-256 canonique sur le flux `"FIBC"` v1 décompressé ; **xxHash64** obligatoire sur `--zstd` ; renommage atomique post-`PROOF` (`FibGPU`), écriture atomique `-o` et `~/.fibcalc_calibration.json` `0600` (`FibCPU`).

##### Sécurité de la chaîne d'approvisionnement (*Supply chain*)

| Contrôle | Mécanisme vérifié | Limite documentée |
|---|---|---|
| **Minimisation des dépendances** | `FibGPU` (`ZeroThirdPartyDeps`) et **`tests/`** : **`0` dépendance Go tierce**. `FibPolyglotte` : `0` dép. runtime en Go/TS/Python (`num-bigint 0.5.1` en Rust). | `FibCPU` conserve des dépendances ciblées (Bubble Tea, `gopsutil/v4`, `gopter`, `ncw/gmp`). |
| **Vulnérabilités & SAST** | `govulncheck@v1.7.0` (`0` CVE) et `golangci-lint@v2.15.0` (`0` finding/issue) dans `FibCPU` et `FibGPU` ; `go vet` / `gofmt` propres sur `tests/`. | `govulncheck` Windows sur cet hôte subit une erreur TLS CA compensée par WSL2 ; aucun linter Python dans `FibPolyglotte` `check:py`. |
| **Épinglage `scripts/tools.env`** | Outils Go invoqués par `go run <pkg>@<version>` ([`FibCPU/scripts/tools.env`](../FibCPU/scripts/tools.env), [`FibGPU/scripts/tools.env`](../FibGPU/scripts/tools.env)) ; archives natives `FibGPU` vérifiées par **SHA-256**. | Mises à jour manuelles dans `tools.env`. |
| **Durcissement conteneur (`FibCPU`)** | [`FibCPU/Dockerfile`](../FibCPU/Dockerfile) : `distroless/base-debian12`, digests OCI multi-arch, `USER nonroot:nonroot`, copie `LICENSE` + `NOTICE`. | Pas de Dependabot/Renovate sur les digests OCI. |

##### Sûreté d'exécution, durcissement Web Cockpit, garde `0 CU` et authentification cloud

- **`go:linkname` + `-tags purego` (`FibCPU`)** : [`arith_decl.go`](../FibCPU/internal/bigfft/arith_decl.go) mitigé par [`arith_purego.go`](../FibCPU/internal/bigfft/arith_purego.go) ; séparation des paniques `ADR-0002`.
- **Gardes anti-OOM / anti-ROE / `0 CU`** : `--memory-limit` (`15,8 Go` à `10B`, plafond `2^48`) dans `FibCPU` ; `V_ram <= 0,90 MemAvailable`, `maxROE < 0,40`, `perfRatio <= 8`, plafond JSONL `2 048` octets dans `FibGPU` ; garde programmatique **`ErrColabForbidden`** + streaming `O(1)` RAM dans `tests/`.
- **Durcissement Web Cockpit & Atlas ([`cockpit/internal/api/security.go`](../cockpit/internal/api/security.go), [`invariants_test.go`](../cockpit/internal/invariants_test.go), [`AGENTS.md`](../AGENTS.md))** :
  - **`SEC-NET`** : écoute exclusive sur boucle locale `127.0.0.1` (`localhost`), jeton aléatoire **`X-Cockpit-Token`** jamais exposé en URL, tickets SSE à usage unique valides `30 s` ([`tickets.go`](../cockpit/internal/api/tickets.go)), validation stricte `Origin`/`Host`, en-têtes `X-Content-Type-Options: nosniff` et CSP différenciée (**`style-src 'self'`** sans `'unsafe-inline'` sur `/`, **`connect-src 'none'; frame-ancestors 'self'`** sur `/architecture-docs/*`).
  - **`SEC-EXEC`** : exécution directe des binaires via `exec.CommandContext` sans interpréteur shell (invariant AST **`NoShellInjection`**), rédaction automatique des secrets/jetons dans les journaux ([`proc/redact.go`](../cockpit/internal/proc/redact.go)).
  - **`SEC-FS`** : confinement **`os.Root`** sur `architecture/atlas/` ([`docsapi/store.go`](../cockpit/internal/docsapi/store.go)) excluant explicitement `architecture/presentation.html` et tout traversage `..`, interdiction de suppression directe de révisions (`NoDirectRevisionsDelete`), et isolation AST `NoNeighborInternalImports`.
  - **`SEC-CU-01`** : **`0 CU` par défaut** verrouillé par AST (`ZeroCULocalPaths`), double opt-in explicite (`--allow-colab` serveur + modale de confirmation `ColabConfirmModal`) et plafonds budgétaires (`colab/budget.go`).
- **Colab (`FibGPU`)** : `--auth=adc` 4 scopes exacts, normalisation `wslpath -u --config`, détection `classifyExitZeroStderrAuth` des erreurs d'authentification masquées sous `exit 0` (`3941b4e`), clé SSH `ed25519` obligatoire, `colab doctor --check-mcp` sans fuite de secrets, `colab stop-all` exigeant `--yes` hors TTY.

---

### 3.5 Livraison et déploiement de la solution (*Solution delivery*)

Chaque sous-projet conserve sa propre chaîne de construction et ses portes qualité locales, complétées à la racine par les lanceurs consolidés [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) / [`.sh`](../scripts/test-consolidated.sh) (`0 CU`) et les lanceurs Web Cockpit [`scripts/cockpit.ps1`](../scripts/cockpit.ps1) / [`.sh`](../scripts/cockpit.sh).

#### Chaînes de construction par composant

| Composant | Commandes de build vérifiées | Artefacts produits | Particularités de compilation |
|---|---|---|---|
| **`FibCPU/`** | `go build -trimpath -pgo=cmd/fibcalc/default.pgo -o fibcalc[.exe] ./cmd/fibcalc`<br>`make build-gmp` (`-tags gmp`)<br>`go build -tags purego ./...`<br>`docker build -t fibcalc:local .` | Binaire autonome `fibcalc(.exe)`, image Docker `distroless` multi-arch. | `-pgo=auto` consomme [`cmd/fibcalc/default.pgo`](../FibCPU/cmd/fibcalc/default.pgo) ; auto-détection Go `>= 1.26` dans `scripts/check.{sh,ps1}` et `Makefile`. |
| **`FibPolyglotte/`** | Piloté par [`contracts/lancement.ts`](../FibPolyglotte/contracts/lancement.ts) : Go (`go -C go build`), Rust (`cargo build --release`), TS (`tsc -p tsconfig.build.json`), Python (`python -I -S`). | `.build/fib[.exe]`, `rust/target/release/fib[.exe]`, `.build/ts/cli.js`. | `rust/Cargo.toml` active `lto = true` et `codegen-units = 1` ; `go run` évité (masque les codes non nuls). |
| **`FibGPU/`** | `go build -trimpath -o build/fibgpu[.exe] ./cmd/fibgpu`<br>`bash scripts/build-flint-wsl.sh`<br>`bash scripts/build-cuda-wsl.sh` (ou `--remote-build` Colab) | `build/fibgpu[.exe]`, `build/fib_flint` (statique PIC AVX2), `build/fib_cuda` (fatbinary CUDA `13.0`). | Téléchargement vérifié SHA-256 (`tools.env`) de GMP `6.3.0`/MPFR `4.2.2`/FLINT `3.6.0` + `check-static` (`ldd`/`nm`) ; fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90` (`--cudart static`). |
| **`tests/`** | `go -C tests test ./...` ou compilation automatique via `FIB_AUTO_BUILD=1` dans [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) / [`.sh`](../scripts/test-consolidated.sh). | Rapports optionnels `.json` + `.md` (`FIB_REPORT_PATH`). | Module Go pur (`0` dép. tierce) ; sélection automatique `go1.27.4` dans le cache toolchain sous WSL2. |
| **`cockpit/`** | `.\scripts\cockpit.ps1 -Build` / `bash scripts/cockpit.sh --build` ou `make -C cockpit build` (`npm ci && npm run build` + `go build -tags embed_ui`). | Binaire autonome `cockpit/build/cockpit[.exe]` (SPA embarquée) + `cockpit/web/dist/`. | Fraîcheur UI vérifiée sur `web/{src,index.html,package.json,vite.config.ts}`, `-ldflags` `Version`/`Commit` injectés depuis Git, zéro requête externe. |
| **`architecture/`** | `node architecture/scripts/harmonize-atlas-artifacts.mjs --apply`<br>`node architecture/scripts/verify-atlas-portal.mjs`<br>`node architecture/scripts/build-sad-pdf.mjs` | Portail `architecture/atlas/` (10 artefacts harmonisés) et `SAD-architecture-detaillee.pdf` vectoriel. | Artefacts Atlas générés hors ligne par l'outil CLI Archify ; PDF compilé via Pandoc + Chrome headless avec 7 figures SVG injectées. |

#### Matrice exhaustive des portes qualité locales et consolidées

| Composant | Porte qualité | Environnement | Coût CU | Étapes bloquantes vérifiées | Indicateurs & couverture vérifiés |
|---|---|---|---:|---|---|
| **`FibCPU/`** | [`scripts/check.sh`](../FibCPU/scripts/check.sh) / [`check.ps1`](../FibCPU/scripts/check.ps1) | Linux / WSL2 / Windows | `0 CU` | `go build`, `go vet`, `go test -race -shuffle=on`, étape `3b` `-tags gmp`, `golangci-lint@v2.15.0`, couverture `>= 90,0 %`, `govulncheck@v1.7.0` (WSL2). | **93,1 %** WSL2 / **93,3 %** Win, **23 paquets / 48 arêtes**, `943` tests, `54` benchs, `26` goldens, `4` propriétés `gopter`, **`6` fuzzers** (`> 12,5M` exéc.), `0` finding, `0` CVE. |
| **`FibPolyglotte/`** | `npm run check`, `contract`, `differentiel`, `bench`, `echelle` | Windows 11 / Linux | `0 CU` | `go vet`/`test`, `cargo clippy -D warnings`/`test`, `tsc --noEmit`/`node --test`, `python -m unittest`, contrat binaire `cli.test.ts` (`oracle.fibc`). | **549 tests** contrat (`4 × 132` CLI + `6` ORA + `15` HAR), **77 gardes `PERF-*`**, `10` scénarios `bench.ts`, `57/64` mutants tués. |
| **`FibGPU/`** | [`scripts/check.ps1`](../FibGPU/scripts/check.ps1), [`check.sh`](../FibGPU/scripts/check.sh), [`check-wsl.sh`](../FibGPU/scripts/check-wsl.sh) | Windows PS 5.1 / Linux / WSL2 | `0 CU` | Build Go (`0` dép.), `vet`, `test -race`, `arch_test` (9/9) + `invariants_test` (**10**), 6 vecteurs `.fibc`, `golangci-lint`, `>= 90 %`, `govulncheck` + en WSL2 : `cpu-flint` + `26/26` goldens + `cuda` hôte/GPU + `colab doctor` + isolation. | **90,4 %** Win / **90,9 %** WSL, `118` tests Go, `28/28` `feature_map`, `87/87` constats audit résolus, `4/4` suites hôte + `4/4` GPU RTX 5080, `0` issue/CVE. |
| **`FibGPU/`** | [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh) | WSL2 *(opt-in)* | `~0,003 CU` | `colab doctor --json` (durci `3941b4e`), $F(10^6)$ sur Colab CPU recoupé avec `FibCPU`, `0` orphelin `[?]`, `cu_delta >= 0`. | **PASS** (`FM-22`, `4,41 ms` compute, `0` orphelin). |
| **`tests/` (Consolidé)** | [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) / [`test-consolidated.sh`](../scripts/test-consolidated.sh) | Windows PS 5.1/7+ / Linux / WSL2 | **`0 CU`** | `./fibc` (`11`), `./runner` (`6`, garde `ErrColabForbidden`), `./conformance` (`8` : goldens, `oracle.fibc`, `352` sci, listes 10 cibles, `fibgpu verify`), `./highvalue` (`3` : paliers `standard`/`high`/`extreme` `1M..10B`, identités `1M`, garde VRAM `10B`). | **`standard` `28 s`** (28/28 tests, 11/11 cibles), **`high` `22,3 s`** (`1M..1B`), **`extreme` `90,2 s`** (`10B`, 5/5 cibles, parité SHA-256 `725499faec5b`), `go vet`/`gofmt` propres. |
| **`cockpit/`** | `make -C cockpit check`, `npm --prefix cockpit/web test`, `make -C cockpit test-e2e` | Windows / Linux / WSL2 | **`0 CU`** | `go vet -tags embed_ui ./...`, `go test -race -tags embed_ui ./...` (`TestCockpitInvariants` 5/5 AST + `158` tests Go), `tsc --noEmit`, Vitest (**19 suites / `102` tests**), Playwright E2E (**4 specs / `11` tests**), `0` `style={{` JSX. | Backend `158` tests + `5/5` invariants AST PASS ; Frontend `102/102` Vitest + `11/11` Playwright PASS ; conformité `AGENTS.md` (WCAG AA/AAA/1.4.11). |
| **`architecture/atlas/`** | [`scripts/harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) (`--check`) & [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) | Node.js local | **`0 CU`** | Vérifie l'intégrité du manifeste (`192` citations, `311` fichiers analysés), des **10 artefacts HTML** harmonisés (hashes JS vendored, zéro CDN/police distante), du thème AAA `presentation/styles.css` et de la compatibilité CSP. | **10/10 harmonisation** + **3/3 portail PASS** (`0` erreur, `0` cycle d'import runtime, Black Dark Blueprint + HC AAA). |

#### Lacune CI GitHub Actions racine et jalon `100B`

1. **Absence de CI GitHub Actions active à la racine** : [`FibCPU/.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml) provient du dépôt `FiboGo` et ne s'exécute pas dans `agbruneau/Fibonacci`. L'intégration continue repose sur les portes locales et `scripts/test-consolidated.{ps1,sh}`.
2. **Jalon `100B..2,227 × 10^11` (`G4` 96 Go)** : les campagnes locales RTX 5080 (`0 CU`) et Colab (`A100`/`L4`/`T4`, `2,53 CU`) ont validé tous les moteurs jusqu'à `10B`. L'exécution sur **`G4` (96 Go)** ou **`H100`** pour mesurer `100B` en décomposition mixte $3 \cdot 2^{30}$ reste suspendue à la disponibilité backend de ces accélérateurs.

---

### 3.6 Gestion opérationnelle et cycle de vie (*Solution management*)

#### Gouvernance des décisions architecturales (23 ADR & `AGENTS.md`)

Le dépôt maintient **23 ADR** répartis par sous-projet (inventaire exhaustif en [Annexe C](#annexe-c--registre-complet-des-23-adr)) et une politique frontend dédiée à la racine :
- **`FibCPU/` (`16` ADR, `0001`–`0016`)** : traçant chaque arbitrage majeur et piste rejetée jusqu'à `v5.1.0` (`ADR-0015`) et la montée `F(10B)` + `REV-14` (`ADR-0016`), adossés à [`FibCPU/docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md).
- **`FibPolyglotte/` (`6` ADR, `0001`–`0006`)** : de l'indépendance des 4 langages (`0001`–`0004`) jusqu'au passage à `10B` (`0005`) et à l'élimination totale de la base 10 + listes binaires + arbitrage Python `int` (`0006`), appuyés sur [`CONTEXT.md`](../FibPolyglotte/CONTEXT.md) et [`docs/exploration.md`](../FibPolyglotte/docs/exploration.md).
- **`FibGPU/` (`1` ADR `0001-architecture.md`, `D1`–`D13`)** : gouverné par les invariants `IA-R1`–`IA-R5`, validé par les campagnes locales RTX 5080 (`87/87` constats audit) et Colab (`2,53 CU`, `28/28` `feature_map`, durcissement `3941b4e`).
- **Web Cockpit & Atlas ([`AGENTS.md`](../AGENTS.md))** : norme *Browser Support & Modern Web Guidance* (Baseline Widely Available, dégradation gracieuse `@supports`, hors ligne strict, cascade `@layer`, WCAG AA/AAA/1.4.11, `0` `style={{` JSX, `0` suppression de lint et invariants `SEC-CU-01` / `os.Root`).

#### Observabilité, diagnostic et maîtrise des coûts en exploitation

- **`FibCPU/`** : TUI Bubble Tea et `GCController` monotone alimentés par `runtime/metrics` sans pause STW (garde AST anti-`ReadMemStats`), journalisation `*slog.Logger` (`--log-level`), calibration v5 (`168h`) et PGO `default.pgo`.
- **`FibPolyglotte/`** : banc 10 scénarios + A/B apparié alterné en nombre pair (`--contre REF`, extraction git en sous-dossier `HAR-8`), boucle différentielle isolée (`HAR-6`) et certification streaming `npm run echelle`.
- **`FibGPU/`** : `fibgpu colab doctor [--json] [--check-mcp]` (7 contrôles, durci par `classifyExitZeroStderrAuth` et `wslpath -u`), `SessionGuard` ([`FibGPU/internal/colab/guard.go`](../FibGPU/internal/colab/guard.go), `sync.Once` + `context.WithoutCancel` 30 s), `colab stop-all --yes`, et plafonds CU (`0,50 / 5,00 / 12,00 / 7,50 CU`, alerte `25,00`, arrêt dur `30,00` ; `2,53 CU` consommés sur la campagne, `0` orphelin).
- **`tests/`** : export reproductible `.json` + `.md` via `-Report` / `--report` (`FIB_REPORT_PATH`) consignant temps wall-to-wall, empreintes SHA-256 et vérifications modulaires en `0 CU`.
- **`cockpit/`** : flux SSE temps réel `/api/v1/telemetry/stream` (CPU/RAM/GPU + `locks.updated` + `colab.sessions`) et `/api/v1/jobs/{id}/stream` (journaux virtualisés sur `LogRingBuffer` et persistés par `PersistingEventSink`), bandeau de session Colab active (`ColabTopbarBanner`), historique filtrable/archivable (`HistoryView`) et diagnostic structuré (`22` `ErrorCode` → `16` `ErrorActionID`).

#### Dette technique, limites d'intégration du monorepo et pistes d'évolution prioritaires

| Catégorie | Constat vérifié | Piste d'évolution prioritaire |
|---|---|---|
| **Intégration CI monorepo** | Aucun `.github/workflows/` à la racine ; `FibCPU/.github/workflows/ci.yml` est inactif ici. | Ajouter un workflow racine GitHub Actions filtré par chemins exécutant les portes **`0 CU`** et `bash scripts/test-consolidated.sh --tier standard`. |
| **Hygiène ciblée `FibPolyglotte` & `FibGPU`** | `FibPolyglotte` : absence de linter Python dans `check:py`, A/B `--contre` limité au temps total. `FibGPU` : `cmd_list.go:buildListWorkerArgs` ne propage pas `--allow-slow-fp64`. | Ajouter `ruff`/`mypy` à `check:py`, propager `--allow-slow-fp64` dans `fibgpu list` et étendre l'A/B à `--time`. |
| **Historique et issues distribués** | Les commits d'origine (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), tags `v3.0.0`–`v5.0.0`, `PRD.md` et issues `agbruneau/Fib#…` vivent dans les dépôts historiques. | Conserver les liens traçables documentés dans les `README.md` et `docs/audits/INDEX.md`. |
| **Capacité `100B` & maintenance** | `FibCPU` : suivi manuel digests Docker et `go:linkname`. `FibPolyglotte` : duplication ×4 et compromis Python Karatsuba `<= 10M`. `FibGPU` : indisponibilité Colab `G4` (96 Go) / `H100`. | Exécuter le jalon `100B..2,227 × 10^11` (`cuda-ntt` $3 \cdot 2^{30}$) dès disponibilité `G4`/`H100`. |

---

### 3.7 Annexes (*Appendix*)

#### Annexe A — Synthèse comparative transversale et synergies

##### Convergences et divergences structurantes

| Axe | Convergences vérifiées | Divergences assumées |
|---|---|---|
| **Format & sortie** | **Convergence totale 100 % binaire** sur `"FIBC"` v1 (en-tête 24 o LE + limbes `uint64_le`, concaténation streaming pour les listes) et notation scientifique `O(1)` sans `float64` (`P ∈ [1, 34]`, *half-to-even*), zéro base 10. | `--zstd` RFC 8878 + preuve JSONL v2 `< 2 Ko` spécifiques à `FibGPU` ; TUI Bubble Tea spécifique à `FibCPU`. |
| **Algorithmique** | Fast Doubling de Takahashi / GMP à 2 carrés par bit sur les 3 laboratoires ; montée en charge validée jusqu'à **`10B`** (`SHA-256[:12] = 725499faec5b`). | `FibCPU` (`bigfft` récursif + `largeWordPools`), `FibPolyglotte` (NTT binaires `2^32`/`2^26` Go/Rust/TS, Python `int` Karatsuba `<= 10M`), `FibGPU` (`cpu-flint` AVX2, `cuda-ntt` 2×64b + radix-3, `cuda-cufft` FP64). |
| **Discipline architecturale** | Refus de toute vérification tautologique ; gardes mécaniques (`arch_test.go` 48 arêtes `FibCPU` et 9 arêtes `FibGPU`, **10 invariants** `FibGPU`, **5 invariants AST** `cockpit/`, `HAR-6` et **77 `PERF-*`**) et parité croisée `tests/` (`0 CU`). | Clean Architecture 23 paquets (`FibCPU`) vs 4 bases isolées à 2 *seams* (`FibPolyglotte`) vs orchestrateur zéro dép. + workers C/CUDA (`FibGPU`) vs poste de pilotage HTTP/SSE + SPA React 19 (`cockpit/`). |
| **Codes de sortie** | `0` (succès) et `3` (discordance / échec de vérification) identiques partout. | `2` = timeout (`FibCPU`) vs usage (`FibPolyglotte`/`FibGPU`) ; `130` vs `5` sur signaux — normalisés par `tests/runner` et `cockpit/internal/adapters/exitnorm.go`. |

##### Synergies réalisées et prochaines pistes

- **Synergies réalisées (vérifiées dans le dépôt)** :
  1. **Convergence universelle `"FIBC"` v1 + `sci` `O(1)`** sur les 3 laboratoires.
  2. **Pont binaire SHA-256 `FibGPU` → `FibCPU`** (`-format bin -q`, `N <= 10^8`, zéro base 10) + lecture des `26` goldens `fibonacci_golden.json`, sous `MonorepoIsolation`.
  3. **Suite consolidée multi-approches (`tests/` + `scripts/test-consolidated.{ps1,sh}`, `0 CU`)** validant 11 cibles + `fibgpu verify` jusqu'à `10B` en streaming `O(1)` RAM.
  4. **Web Cockpit (`cockpit/`) et Atlas interactif (`architecture/atlas/`)** unifiant l'exécution boîte noire des 3 laboratoires + `tests/`, la gouvernance Colab `0 CU`, l'inspection `.fibc` multi-trames et les 10 artefacts d'architecture hors ligne sous un seul design system **Black Dark Blueprint**.
- **Synergies potentielles** : workflow CI GitHub Actions racine `0 CU` incluant `test-consolidated.sh --tier standard` et `make -C cockpit check`, jalon `100B` sur `G4` (96 Go), et hygiène ciblée (`ruff`/`mypy`, `fibgpu list --allow-slow-fp64`).

---

#### Annexe B — Guide et matrice de décision opérationnels

<!-- SVG:decision-flow -->
```mermaid
flowchart TD
    Q1{"Quel est l'objectif principal ?"}
    Q1 -- "Piloter visuellement les 3 approches, Colab 0 CU, .fibc et l'Atlas" --> RC["Lancer Web Cockpit (scripts/cockpit.{ps1,sh}) & Atlas (atlas/index.html)"]
    Q1 -- "Valider la parité multi-approches (11 cibles, 0 CU) jusqu'à 10B" --> RT["Exécuter tests/ (scripts/test-consolidated.{ps1,sh})"]
    Q1 -- "Comparer 4 langages sous contrat binaire strict (549 tests, ADR-0006)" --> R2["Choisir FibPolyglotte/ (Fib)"]
    Q1 -- "Calculer F(n) localement en Go pur sans GPU jusqu'à 10B (CLI, TUI, FIBC)" --> R1["Choisir FibCPU/ (FibCalc, 8,80 s à 10B, gc=0)"]
    Q1 -- "Débit maximal à 1B–10B+ avec preuve < 2 Ko (AVX2 ou CUDA)" --> Q2{"Accélérateur disponible ?"}
    Q2 -- "GPU FP64 lent (RTX 5080 / L4 / T4)" --> R3A["FibGPU --engine cuda-ntt (10B en 0,96 s compute / 1,43 s wall)"]
    Q2 -- "GPU FP64 natif 1:2 (A100 / H100)" --> R3B["FibGPU --engine cuda-cufft (10B en 781 ms sur A100)"]
    Q2 -- "CPU Linux/WSL2 AVX2 seul" --> R3C["FibGPU --engine cpu-flint (10B en 6,70 s compute / 9,38 s wall)"]
```

| Scénario d'usage | Approche recommandée | Justification technique | Commande de démarrage vérifiée |
|---|---|---|---|
| **Piloter localement les 3 laboratoires, `tests/`, `.fibc` et l'Atlas** | **`cockpit/` (Web Cockpit) & `architecture/atlas/`** | Interface locale `127.0.0.1:8765` (`0 CU`, Black Dark Blueprint, 7/12 vues, 42 REST + 2 SSE, inspecteur `.fibc` multi-trames, Atlas 10 artefacts hors ligne). | `.\scripts\cockpit.ps1` *(ou `bash scripts/cockpit.sh`)* |
| **Calcul local rapide sans GPU jusqu'à `10B` (binaire Go autonome)** | **`FibCPU/` (FibCalc)** | `27,7 ms` (`10M`), `135,5 ms` (`100M`), **`8,80 s`** compute / `13,56 s` wall (`10B`, `gc=0`), TUI et `-list`/`-range`. | `cd FibCPU && go build -o fibcalc ./cmd/fibcalc && ./fibcalc -n 1000000 -algo fast -format sci -q` |
| **Étudier la Clean Architecture Go, PGO, `largeWordPools` et GC non-STW** | **`FibCPU/` (FibCalc)** | 23 paquets / 48 arêtes verrouillées, **16 ADR**, `default.pgo`, porte `check.sh`/`check.ps1` (`93,1 %`–`93,3 %`). | `cd FibCPU && bash scripts/check.sh` *(ou `pwsh scripts/check.ps1`)* |
| **Comparer Go, Rust, TypeScript et Python sous contrat binaire strict** | **`FibPolyglotte/` (Fib)** | 0 code partagé, **549 tests**, `77` gardes `PERF-*`, `oracle.fibc`, NTT binaires `10B` (Go/Rust `19–22 s`), listes streaming `<= 100 000`. | `cd FibPolyglotte && npm run check` |
| **Certifier `1B`–`10B` sous la seconde avec RAM hôte minimale (`141 MiB`)** | **`FibGPU/` (`cuda-ntt` / `cuda-cufft`)** | `963 ms` compute / `1,43 s` wall sur RTX 5080 (`0 CU`), `781 ms` sur `A100`, preuve `< 2 Ko`, `--zstd`. | `cd FibGPU && ./build/fibgpu run --target local --engine cuda-ntt 10000000000` |
| **Exécuter sur Google Colab opt-in avec garde-fous CU** | **`FibGPU/` (`--target colab`)** | `0 CU` par défaut, `SessionGuard` vérifié (`0` orphelin sur campagne `2,53 CU`), `colab doctor` durci (`3941b4e`), plafonds `25/30 CU`. | `cd FibGPU && ./build/fibgpu colab doctor` *(ou `.\build\fibgpu.exe colab doctor --check-mcp`)* |
| **Vérifier la parité `"FIBC"` v1 & `sci` entre toutes les approches (`0 CU`)** | **`tests/` (Consolidé)** | 11 cibles + `fibgpu verify` en `28 s` (`standard`), `22,3 s` (`high` `1M..1B`) et `90,2 s` (`extreme` `10B` streaming `O(1)` RAM). | `.\scripts\test-consolidated.ps1` *(ou `bash scripts/test-consolidated.sh`)* |

---

#### Annexe C — Registre complet des 23 ADR

Le monorepo contient exactement **23 ADR** (`16` dans `FibCPU/`, `6` dans `FibPolyglotte/`, `1` dans `FibGPU/` ; le fichier gabarit [`FibCPU/docs/adr/0000-template.md`](../FibCPU/docs/adr/0000-template.md) est exclu du décompte).

| # | Approche | ID | Titre exact vérifié sur disque | Date | Statut vérifié | Lien |
|---:|---|---|---|---|---|---|
| 1 | `FibCPU` | `ADR-0001` | Sort de `DynamicThresholdManager` vs `internal/calibration/` | `2026-05-21` | `Superseded by ADR-0013` *(origine : Accepted)* | [`0001-dtm-decision.md`](../FibCPU/docs/adr/0001-dtm-decision.md) |
| 2 | `FibCPU` | `ADR-0002` | Stratégie `recover()` dans `bigfft` | `2026-05-21` | `Accepted` | [`0002-recover-strategy.md`](../FibCPU/docs/adr/0002-recover-strategy.md) |
| 3 | `FibCPU` | `ADR-0003` | Globaux `bigfft` mutables → `atomic.Int64` | `2026-05-21` | `Accepted` | [`0003-globals-vs-context.md`](../FibCPU/docs/adr/0003-globals-vs-context.md) |
| 4 | `FibCPU` | `ADR-0004` | Décisions de backlog formelles post-hardening | `2026-05-21` | `Accepted` | [`0004-backlog-decisions.md`](../FibCPU/docs/adr/0004-backlog-decisions.md) |
| 5 | `FibCPU` | `ADR-0005` | Contrôle GC concurrency-safe (refcount package-level) | `2026-05-28` | `Accepted` | [`0005-gc-control-concurrent.md`](../FibCPU/docs/adr/0005-gc-control-concurrent.md) |
| 6 | `FibCPU` | `ADR-0006` | Annulation de la récursion FFT — report au token par-appel (FFTContext) | `2026-05-28` | `Accepted` *(annoté 2026-09-04 : sans échéance)* | [`0006-fft-recursion-cancellation.md`](../FibCPU/docs/adr/0006-fft-recursion-cancellation.md) |
| 7 | `FibCPU` | `ADR-0007` | SA6002 (`sync.Pool.Put` de slice) — décision mesurée | `2026-05-28` | `Accepted` | [`0007-pool-pointer-vs-value.md`](../FibCPU/docs/adr/0007-pool-pointer-vs-value.md) |
| 8 | `FibCPU` | `ADR-0008` | Audit de refactorisation 2026-06 — candidats rejetés après vérification | `2026-06-09` | `Accepted` | [`0008-audit-2026-06-rejected-candidates.md`](../FibCPU/docs/adr/0008-audit-2026-06-rejected-candidates.md) |
| 9 | `FibCPU` | `ADR-0009` | Audit 2026-07 — purge bigfft (Phase 4E), rétention oracle, et rejet FIB-05 | `2026-07-03` | `Accepted` | [`0009-audit-2026-07-cleanup-and-rejected-fib05.md`](../FibCPU/docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md) |
| 10 | `FibCPU` | `ADR-0010` | Audit 2026-09 — décisions structurantes et candidats rejetés | `2026-09-03` | `Accepted` | [`0010-audit-2026-09-decisions.md`](../FibCPU/docs/adr/0010-audit-2026-09-decisions.md) |
| 11 | `FibCPU` | `ADR-0011` | Audit de sur-ingénierie 2026-09-03 — décisions et candidats écartés | `2026-09-03` | `Accepted` | [`0011-audit-2026-09-ponytail.md`](../FibCPU/docs/adr/0011-audit-2026-09-ponytail.md) |
| 12 | `FibCPU` | `ADR-0012` | Audit 2026-09-07 « livre » — décisions D1 à D5 | `2026-09-07` | `Accepted` | [`0012-audit-2026-09-livre-decisions.md`](../FibCPU/docs/adr/0012-audit-2026-09-livre-decisions.md) |
| 13 | `FibCPU` | `ADR-0013` | Évaluation académique 2026-09-15 — décisions D1 à D8 | `2026-09-23` | `Accepted` | [`0013-evaluation-2026-09-decisions.md`](../FibCPU/docs/adr/0013-evaluation-2026-09-decisions.md) |
| 14 | `FibCPU` | `ADR-0014` | Suivi 2026-10 — horloge, `go:linkname`, défauts, porte d'architecture, ménage | `2026-10-10` | `Accepted` | [`0014-suivi-2026-10-decisions.md`](../FibCPU/docs/adr/0014-suivi-2026-10-decisions.md) |
| 15 | `FibCPU` | `ADR-0015` | Audit de performance 2026-12 (`FibGo v5.1.0`) — décisions D1 à D8 | `2026-12-04` | `Accepted` | [`0015-perf-audit-2026-12-decisions.md`](../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) |
| 16 | `FibCPU` | `ADR-0016` | Audit 2026-12-08 — mise à l'échelle `F(10B)`, parallélisme hybride et intégrité du cache FFT (`REV-14`) | `2026-12-08` | `Accepted` | [`0016-audit-2026-12-08-scale-10b-decisions.md`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) |
| 17 | `FibPolyglotte` | `ADR-0001` | Quatre implémentations indépendantes, reliées seulement par le contrat | `2026-10-10` | `Acceptée` *(amendée 2026-10-10 & 2026-10-13)* | [`0001-implementations-independantes.md`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md) |
| 18 | `FibPolyglotte` | `ADR-0002` | Analyse manuelle des arguments, même grammaire dans les quatre langages | `2026-10-10` | `Acceptée` | [`0002-analyse-manuelle-des-arguments.md`](../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md) |
| 19 | `FibPolyglotte` | `ADR-0003` | Go dépasse la taille visée d'environ 200 lignes | `2026-10-10` | `Superseded by ADR-0004` | [`0003-taille-de-l-implementation-go.md`](../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md) |
| 20 | `FibPolyglotte` | `ADR-0004` | La performance du calcul devient un objectif | `2026-10-11` | `Acceptée` *(complétée 2026-10-14)* | [`0004-performance-du-calcul.md`](../FibPolyglotte/docs/adr/0004-performance-du-calcul.md) |
| 21 | `FibPolyglotte` | `ADR-0005` | Passage à l'échelle 10 milliards et moteurs NTT multi-cœurs en bibliothèque standard pure | `2026-12-09` | `Acceptée` *(étendue par ADR-0006)* | [`0005-echelle-10-milliards-et-ntt-decimal.md`](../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md) |
| 22 | `FibPolyglotte` | `ADR-0006` | Élimination de la base 10, listes binaires en streaming (`MAX_LIST = 100 000`) et format exponentiel `O(1)` | `2026-12-09` | `Acceptée` | [`0006-elimination-base-10-et-listes-binaires.md`](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md) |
| 23 | `FibGPU` | `ADR-0001` | Architecture initiale de FibGPU — décisions pré-arbitrées D1 à D13 | `2026-12-05` | `Accepted` *(amendé — convergence 100 % binaire `"FIBC"` v1, validé sur `1M..10B` local & Colab)* | [`0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md) |

---

#### Annexe D — Glossaire technique et registre complet des sources internes

##### Glossaire technique

- **ABBA** : protocole de comparaison `benchstat` en double ordre inversé annulant la dérive thermique et de charge (`FibCPU`).
- **ADC (*Application Default Credentials*)** : authentification `--auth=adc` à 4 scopes exacts utilisée par `FibGPU` avec `google-colab-cli`.
- **ADR (*Architecture Decision Record*)** : enregistrement daté d'une décision architecturale et de ses compromis (**23 ADR** dans le monorepo).
- **Black Dark Blueprint & MWG** : design system unifié du Web Cockpit, de l'Atlas et de la présentation (`AGENTS.md`, 7 `@layer` CSS, WCAG AA/AAA/1.4.11, Baseline Widely Available, 0 `style={{` JSX, hors ligne strict).
- **CRT (*Chinese Remainder Theorem*)** : reconstruction exacte depuis plusieurs modules premiers (`cuda-ntt` 2×64b, NTT binaires Go/Rust/TS).
- **CU (*Compute Unit*)** : unité de consommation Google Colab (`0 CU` sur toute la chaîne locale, `tests/` et Web Cockpit par défaut).
- **`FIBC` v1** : format binaire canonique partagé par `FibCPU`, `FibPolyglotte`, `FibGPU`, `tests/` et `cockpit/` (en-tête 24 o LE + $L$ limbes `uint64_le` LSW-first, concaténation streaming pour les listes, compressable par `--zstd` RFC 8878 + xxHash64 côté `FibGPU`).
- **`sci` / `--exp` `O(1)`** : notation scientifique canonique sans `float64` ni conversion base 10 (`P ∈ [1, 34]`, défaut `7`, arrondi *half-to-even*).
- **JSONL v2 (*JSON Lines*)** : format ligne-à-ligne (`protocol_version = 2`, `<= 2 048` octets/ligne) du protocole *commit-then-challenge* (`COMMIT` → `CHALLENGE` → `PROOF`) et `LIST_RESULT`.
- **NTT (*Number Theoretic Transform*)** : transformée discrète exacte dans un anneau fini $\mathbb{Z}/p\mathbb{Z}$ (sans erreur d'arrondi flottant).
- **`os.Root`** : primitive Go 1.24+ confinant les accès fichiers du Web Cockpit au seul dossier `architecture/atlas/` (`docsapi/store.go`, excluant `presentation.html`).
- **PGO (*Profile-Guided Optimization*)** : optimisation du compilateur Go guidée par profil CPU (`FibCPU/cmd/fibcalc/default.pgo`).
- **ROE (*Round-Off Error*)** : erreur maximale d'arrondi FP64 surveillée dans `cuda-cufft` (`maxROE < 0,40`).
- **SAD (*Solution Architecture Document*)** : document d'architecture de solution structuré selon le chapitre 17 du *Solutions Architect's Handbook* (4e éd.).
- ***Seam*** : frontière minimale isolant la bibliothèque de calcul pure (Seam 1) de l'adaptateur CLI (Seam 2) dans `FibPolyglotte`.
- **SSE (*Server-Sent Events*)** : flux unidirectionnels HTTP utilisés par `cockpit/` (`/api/v1/telemetry/stream`, `/api/v1/jobs/{id}/stream`) pour pousser 16 types d'événements temps réel.
- **STW (*Stop-The-World*)** : pause globale du runtime Go (évitée par `runtime/metrics` dans `FibCPU`).

##### Registre complet des sources internes vérifiées

- **Racine, architecture, Atlas et suite consolidée** : [`README.md`](../README.md), [`AGENTS.md`](../AGENTS.md), [`LICENSE`](../LICENSE), [`NOTICE`](../NOTICE), [`architecture/README.md`](README.md), [`approche-1-fibcpu.md`](approche-1-fibcpu.md), [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md), [`approche-3-fibgpu.md`](approche-3-fibgpu.md), [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md), [`presentation.html`](presentation.html), [`atlas/index.html`](atlas/index.html), [`atlas/README.md`](atlas/README.md), [`atlas/manifest.json`](atlas/manifest.json), [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs), [`scripts/harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs), [`scripts/verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs), [`tests/README.md`](../tests/README.md), [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1), [`scripts/test-consolidated.sh`](../scripts/test-consolidated.sh), [`scripts/cockpit.ps1`](../scripts/cockpit.ps1), [`scripts/cockpit.sh`](../scripts/cockpit.sh).
- **`cockpit/` (Web Cockpit)** : [`cockpit/README.md`](../cockpit/README.md), [`go.mod`](../cockpit/go.mod), [`Makefile`](../cockpit/Makefile), [`cmd/cockpit/main.go`](../cockpit/cmd/cockpit/main.go), [`internal/invariants_test.go`](../cockpit/internal/invariants_test.go), [`internal/api/server.go`](../cockpit/internal/api/server.go), [`internal/api/security.go`](../cockpit/internal/api/security.go), [`internal/api/sse.go`](../cockpit/internal/api/sse.go), [`internal/api/tickets.go`](../cockpit/internal/api/tickets.go), [`internal/scheduler/locks.go`](../cockpit/internal/scheduler/locks.go), [`internal/scheduler/benchmark.go`](../cockpit/internal/scheduler/benchmark.go), [`internal/store/jsonl.go`](../cockpit/internal/store/jsonl.go), [`internal/store/sqlite.go`](../cockpit/internal/store/sqlite.go), [`internal/docsapi/store.go`](../cockpit/internal/docsapi/store.go), [`internal/colab/budget.go`](../cockpit/internal/colab/budget.go), [`internal/proc/redact.go`](../cockpit/internal/proc/redact.go), [`web/package.json`](../cockpit/web/package.json), [`web/tsconfig.json`](../cockpit/web/tsconfig.json), [`web/src/App.tsx`](../cockpit/web/src/App.tsx), [`web/src/styles/index.css`](../cockpit/web/src/styles/index.css), [`web/src/components/LogViewer.tsx`](../cockpit/web/src/components/LogViewer.tsx).
- **`FibCPU/` (FibCalc)** : [`FibCPU/README.md`](../FibCPU/README.md), [`docs/ARCH.md`](../FibCPU/docs/ARCH.md), [`docs/architecture/README.md`](../FibCPU/docs/architecture/README.md), [`docs/architecture/system-context.md`](../FibCPU/docs/architecture/system-context.md), [`docs/architecture/dependency-graph.md`](../FibCPU/docs/architecture/dependency-graph.md), [`docs/PERFORMANCE.md`](../FibCPU/docs/PERFORMANCE.md), [`docs/TESTING.md`](../FibCPU/docs/TESTING.md), [`docs/CALIBRATION.md`](../FibCPU/docs/CALIBRATION.md), [`docs/PORTABILITY.md`](../FibCPU/docs/PORTABILITY.md), [`docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md), [`bench-baseline.txt`](../FibCPU/docs/audits/bench-baseline.txt), [`internal/arch_test.go`](../FibCPU/internal/arch_test.go), [`internal/apperrors/errors.go`](../FibCPU/internal/apperrors/errors.go), [`internal/calibration/profile.go`](../FibCPU/internal/calibration/profile.go), [`internal/fibc/`](../FibCPU/internal/fibc/), [`internal/bigfft/scientific.go`](../FibCPU/internal/bigfft/scientific.go), [`internal/bigfft/arith_decl.go`](../FibCPU/internal/bigfft/arith_decl.go), [`internal/bigfft/arith_purego.go`](../FibCPU/internal/bigfft/arith_purego.go), [`internal/fibonacci/memory/gc_control.go`](../FibCPU/internal/fibonacci/memory/gc_control.go), [`internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json), [`cmd/generate-golden/main.go`](../FibCPU/cmd/generate-golden/main.go), [`cmd/fibcalc/default.pgo`](../FibCPU/cmd/fibcalc/default.pgo), [`scripts/check.sh`](../FibCPU/scripts/check.sh), [`scripts/check.ps1`](../FibCPU/scripts/check.ps1), [`scripts/tools.env`](../FibCPU/scripts/tools.env), [`Dockerfile`](../FibCPU/Dockerfile), [`.devcontainer/devcontainer.json`](../FibCPU/.devcontainer/devcontainer.json), [`.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml), et les 16 ADR de [`FibCPU/docs/adr/`](../FibCPU/docs/adr/).
- **`FibPolyglotte/` (Fib)** : [`FibPolyglotte/README.md`](../FibPolyglotte/README.md), [`CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`package.json`](../FibPolyglotte/package.json), [`contracts/README.md`](../FibPolyglotte/contracts/README.md), [`contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc), [`contracts/cli.test.ts`](../FibPolyglotte/contracts/cli.test.ts), [`contracts/differentiel.ts`](../FibPolyglotte/contracts/differentiel.ts), [`contracts/bench.ts`](../FibPolyglotte/contracts/bench.ts), [`contracts/echelle.ts`](../FibPolyglotte/contracts/echelle.ts), [`contracts/lancement.ts`](../FibPolyglotte/contracts/lancement.ts), [`contracts/oracle.ts`](../FibPolyglotte/contracts/oracle.ts), [`contracts/generer_oracle.py`](../FibPolyglotte/contracts/generer_oracle.py), [`docs/cas-de-test.md`](../FibPolyglotte/docs/cas-de-test.md), [`docs/exploration.md`](../FibPolyglotte/docs/exploration.md), et les 6 ADR de [`FibPolyglotte/docs/adr/`](../FibPolyglotte/docs/adr/).
- **`FibGPU/`** : [`FibGPU/README.md`](../FibGPU/README.md), [`CONTEXT.md`](../FibGPU/CONTEXT.md), [`go.mod`](../FibGPU/go.mod), [`Makefile`](../FibGPU/Makefile), [`.golangci.yml`](../FibGPU/.golangci.yml), [`docs/adr/0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md), [`docs/colab-antigravity-setup.md`](../FibGPU/docs/colab-antigravity-setup.md), [`contracts/feature_map.md`](../FibGPU/contracts/feature_map.md), [`contracts/vectors.json`](../FibGPU/contracts/vectors.json), [`internal/arch_test.go`](../FibGPU/internal/arch_test.go), [`internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), [`internal/cli/parse.go`](../FibGPU/internal/cli/parse.go), [`internal/cli/exitcodes.go`](../FibGPU/internal/cli/exitcodes.go), [`internal/protocol/messages.go`](../FibGPU/internal/protocol/messages.go), [`internal/protocol/session.go`](../FibGPU/internal/protocol/session.go), [`internal/fibc/format.go`](../FibGPU/internal/fibc/format.go), [`internal/fibc/zstd.go`](../FibGPU/internal/fibc/zstd.go), [`internal/oracle/fibcpu.go`](../FibGPU/internal/oracle/fibcpu.go), [`internal/oracle/primes.go`](../FibGPU/internal/oracle/primes.go), [`internal/oracle/binet.go`](../FibGPU/internal/oracle/binet.go), [`internal/oracle/mod.go`](../FibGPU/internal/oracle/mod.go), [`internal/colab/guard.go`](../FibGPU/internal/colab/guard.go), [`internal/colab/doctor.go`](../FibGPU/internal/colab/doctor.go), [`internal/colab/deploy.go`](../FibGPU/internal/colab/deploy.go), [`internal/colab/export.go`](../FibGPU/internal/colab/export.go), [`engines/cpu-flint/Makefile`](../FibGPU/engines/cpu-flint/Makefile), [`engines/cpu-flint/src/fib_flint.c`](../FibGPU/engines/cpu-flint/src/fib_flint.c), [`engines/cpu-flint/src/fibc_io.c`](../FibGPU/engines/cpu-flint/src/fibc_io.c), [`engines/cuda/Makefile`](../FibGPU/engines/cuda/Makefile), [`engines/cuda/include/fibc.hpp`](../FibGPU/engines/cuda/include/fibc.hpp), [`engines/cuda/include/primes_ntt.cuh`](../FibGPU/engines/cuda/include/primes_ntt.cuh), [`engines/cuda/include/carry_cub.cuh`](../FibGPU/engines/cuda/include/carry_cub.cuh), [`scripts/tools.env`](../FibGPU/scripts/tools.env), [`scripts/check.ps1`](../FibGPU/scripts/check.ps1), [`scripts/check.sh`](../FibGPU/scripts/check.sh), [`scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh), [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh), [`scripts/build-flint-wsl.sh`](../FibGPU/scripts/build-flint-wsl.sh), [`scripts/build-cuda-wsl.sh`](../FibGPU/scripts/build-cuda-wsl.sh).

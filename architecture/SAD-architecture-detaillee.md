# Document d'architecture de solution (SAD) exhaustif — Monorepo `agbruneau/Fibonacci`

> **Dossier d'architecture globale (SAD)** · [SAD condensé](README.md) · **SAD exhaustif (ici)** · [SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)

*Structuré selon le chapitre 17 (« Solution Architecture Document ») du **Solutions Architect's Handbook** (4e édition) et consolidant l'architecture détaillée des quatre laboratoires du monorepo [`agbruneau/Fibonacci`](../README.md) (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `FibCPUGPU/`), la suite consolidée multi-approches ([`tests/`](../tests/README.md)), le [Web Cockpit (`cockpit/`)](../cockpit/README.md) en design system **Black Dark Blueprint** et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html). Une version imprimable et vectorielle est disponible dans [`SAD-architecture-detaillee.pdf`](SAD-architecture-detaillee.pdf) (générée par [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs)).*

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
      - [Approche 1 — FibCalc (`FibCPU/`, `ADR-0017`)](#approche-1--fibcalc-fibcpu-adr-0017)
      - [Approche 2 — Fib (`FibPolyglotte/`, `ADR-0006`)](#approche-2--fib-fibpolyglotte-adr-0006)
      - [Approche 3 — FibGPU (`FibGPU/`, protocole v2)](#approche-3--fibgpu-fibgpu-protocole-v2)
      - [Approche 4 — FibCPUGPU (`FibCPUGPU/`, IPC v3 et `J5`)](#approche-4--fibcpugpu-fibcpugpu-ipc-v3-et-j5)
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
    - [Annexe C — Registre complet des 25 ADR](#annexe-c--registre-complet-des-25-adr)
    - [Annexe D — Glossaire technique et registre complet des sources internes](#annexe-d--glossaire-technique-et-registre-complet-des-sources-internes)

---

## 1. Objectif du SAD (*Purpose of the SAD*)

Ce document d'architecture de solution (**SAD**) constitue la référence technique exhaustive du monorepo [`agbruneau/Fibonacci`](../README.md). Structuré selon le chapitre 17 (*Solution Architecture Document*) du *Solutions Architect's Handbook* (4e édition), il consolide, complète et articule les décisions d'architecture des quatre laboratoires coexistant dans le dépôt — [`FibCPU/`](../FibCPU/README.md) (**FibCalc**, `ADR-0017`, moteur hybride Fermat + NTT 3×64b jusqu'à `100B`), [`FibPolyglotte/`](../FibPolyglotte/README.md) (**Fib**, `ADR-0006`), [`FibGPU/`](../FibGPU/README.md) (protocole v2, Colab durci) et [`FibCPUGPU/`](../FibCPUGPU/README.md) (`C2`–`C5` + Piste 2 `C(0-compact)`–`C(iii)` + `J5`, `100B` local `0 CU` en `18,55 s` et feuille pure `internal/fibc`) — désormais unifiés sur un contrat **100 % binaire (`"FIBC"` v1 + notation scientifique `O(1)`, enrichi par `"FIBS"` v1 et `"FIBM"` v1)**, vérifiés de bout en bout par la [suite consolidée `tests/`](../tests/README.md) (`0 CU`, 13 cibles, palier `ultra`) et pilotés localement par le [Web Cockpit (`cockpit/`)](../cockpit/README.md) et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html).

### Mandat et objectifs opérationnels

Le SAD poursuit quatre objectifs concrets :

1. **Aligner la vision sur les quatre approches et leur convergence binaire** : expliciter pourquoi le dépôt maintient quatre laboratoires autonomes autour du calcul exact de $F(n)$ tout en les faisant converger sur le format `"FIBC"` v1 et la notation scientifique `O(1)` sans base 10 (complétés par `"FIBS"` v1 et `"FIBM"` v1 dans `FibCPUGPU/internal/fibc`).
2. **Verrouiller les frontières et invariants du monorepo** : spécifier l'isolation stricte des quatre sous-projets, les ponts oracles en lecture seule (`FibGPU`/`FibCPUGPU` → `FibCPU`), la couche boîte noire transversale (`tests/` + `scripts/test-consolidated.{ps1,sh}`, `0 CU`), le pilotage local sécurisé (`cockpit/`, `127.0.0.1:8765`, `0 CU`, `AGENTS.md`, `6` invariants AST) ainsi que les gardes mécanisées qui les font respecter.
3. **Fonder chaque décision sur des faits vérifiables** : rattacher chaque choix de conception aux fichiers sources, aux **25 ADR** (*Architecture Decision Records*) du dépôt, à [`AGENTS.md`](../AGENTS.md) et aux mesures réellement exécutées (`1M..100B` sur station locale `0 CU` incluant Piste C `FibCPU` `ADR-0017` et Piste 2 `FibCPUGPU` en parité SHA-256 `64/64`, streaming `0..100B`, campagnes Colab `FibGPU` `2,53 CU` et `FibCPUGPU J5` `0,19 CU`, vérification `FibCPUGPU/internal/fibc` et portes Go/Vitest/Playwright du Web Cockpit), sans extrapolation.
4. **Fournir un référentiel de gouvernance et d'orientation** : servir de point d'entrée normalisé pour les revues d'architecture, les audits qualité, l'intégration de contributions et le choix de l'approche appropriée selon le cas d'usage.

### Portée et positionnement documentaire

Ce document couvre l'ensemble du monorepo [`agbruneau/Fibonacci`](../README.md) dans son état vérifié sur disque. Il coexiste avec deux niveaux documentaires complémentaires qu'il ne remplace pas :

| Niveau documentaire | Artefacts du dossier `architecture/` | Rôle spécifique |
|---|---|---|
| **Synthèse de navigation** | [SAD condensé (`README.md`)](README.md) | Vue rapide et point d'entrée de lecture du dossier d'architecture globale. |
| **SAD exhaustif (ce document)** | `SAD-architecture-detaillee.md` *(ce fichier)* et [sa version PDF éditoriale](SAD-architecture-detaillee.pdf) | Spécification complète des 8 vues du chapitre 17, incluant l'inventaire des paquets, arêtes, moteurs, `FibCPUGPU/internal/fibc`, protocoles v2/v3, suite consolidée `tests/` (`ultra`), **Web Cockpit** (Black Dark Blueprint / MWG), Atlas, mesures `1M..100B` Piste C / Piste 2, sécurité et registre des **25 ADR**. |
| **Fiches d'approches & analyse** | [Approche 1 — FibCPU](approche-1-fibcpu.md), [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md), [Approche 3 — FibGPU](approche-3-fibgpu.md), [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md), [Analyse comparative et décision](analyse-comparative-et-decision.md) | Fiches autonomes consultables par sous-projet et guide comparatif transversal. |
| **Support de présentation & Atlas** | [Présentation interactive (`presentation.html`)](presentation.html) et [Atlas interactif (`atlas/index.html`)](atlas/index.html) | Deck autonome hors ligne en **15 diapositives** (**8 diagrammes SVG** incluant `fibcpugpu-pipeline`, thème Black Dark Blueprint + HC AAA) et portail Atlas **100 % hors ligne** (rév. `f9316d91`, `2026-12-15` : **5 diagrammes Archify** · `213` citations + **6 diagnostics Code Analysis** · `382` fichiers, `73` modules, `170` arêtes, `243` constats = **11 artefacts HTML** incluant `analysis-fibcpugpu-go.html`, `0` erreur, `0` cycle runtime, intégré dans Web Cockpit). |
| **Documentation interne & gouvernance** | [`AGENTS.md`](../AGENTS.md), [`cockpit/README.md`](../cockpit/README.md), [`FibCPU/docs/architecture/README.md`](../FibCPU/docs/architecture/README.md), [`FibPolyglotte/CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`FibGPU/CONTEXT.md`](../FibGPU/CONTEXT.md), [`FibCPUGPU/CONTEXT.md`](../FibCPUGPU/CONTEXT.md), [`tests/README.md`](../tests/README.md) | Politique frontend MWG/Black Dark Blueprint et spécifications opérationnelles propres à chaque module. |

### Auditoires cibles

- **Propriétaire et architecte de solution** : arbitrage entre les quatre approches, suivi des invariants du monorepo, gouvernance des **25 ADR** et priorisation de la feuille de route.
- **Développeurs (Go, Rust, TypeScript, Python, C17, C++20/CUDA)** : compréhension précise des couches, arêtes autorisées, *seams*, interfaces, contrats `"FIBC"`/`"FIBS"`/`"FIBM"` v1 et conventions de test avant toute modification.
- **Ingénieurs performance et calcul scientifique** : analyse des compromis algorithmiques (Takahashi, matrices symétriques / Strassen, Lucas, Schönhage-Strassen, NTT binaires Go/Rust/TS, FLINT `mpn`, `cuFFT` FP64, NTT CUDA 2×64 bits et 3×64 bits, Bailey 4-step `C(iii)`, `O_DIRECT`, `Milestone DAG`, `L1-Tiled`, `stream` GDDR7) et mise à l'échelle `1M..100B`.
- **Opérateurs, responsables sécurité et maîtrise des coûts cloud** : déploiement local vs conteneur `distroless` vs WSL2 vs Google Colab opt-in (`0 CU` par défaut, `4` piliers `J5`), modèle de menace, chaîne d'approvisionnement et garde-fous anti-orphelins.
- **Auditeurs qualité et QA** : traçabilité des exigences, des oracles non tautologiques, des portes qualité locales et de la suite consolidée multi-approches (`tests/`).

### Critères de lecture factuelle (mesuré vs capacité de conception)

Tout au long de ce SAD, deux règles de lecture s'appliquent sans exception :

1. **Séparation stricte entre *mesuré* et *capacité de conception*** :
   - Sont qualifiés de **vérifiés et mesurés** les résultats réellement exécutés sur matériel : micro-benchmarks `FibCPU v5.1.0` (`2026-12-04`, 2 vCPUs), `ADR-0016` (`2026-12-08`) et **campagne Piste C `ADR-0017` (`2026-12-15`, Go pur `10B` en `8,13 s` Win / `8,78 s` WSL2, `50B` `58,36 s`, `100B` `1m 59,78 s` Direct `40,39 Gio` / `2m 35,72 s` Compact `28,32 Gio`)**, bancs `FibPolyglotte` (`ADR-0005`/`0006`), moteurs natifs `FibGPU` en WSL2 sur RTX 5080 (`0 CU`) et campagne Colab `A100`/`L4`/`T4` (`2,53 CU`), **campagnes `FibCPUGPU` `J1`–`J5` et Piste 2 (`2026-12-15`, `0 CU`, `0` swap : `10B` `1,092 s`, `50B` `8,243 s`, `100B` `18,55 s` Win / `18,78 s` WSL2, `--spill on` `38,28 s` / `20,74 Gio`, `Milestone DAG` `19,89 s` Win, streaming `0..100B`, `C(iii)` Bailey `2 560 MiB`, `internal/fibc` `96,9 %`/`95,4 %` + `10,7M` fuzz, Colab `J5` `0,19 CU`)**, ainsi que la **suite consolidée `tests/` (`1M..100B`, 13 cibles, `0 CU`)** et la parité `SHA-256` `64/64` exacte `FibCPU` ≡ `FibCPUGPU` jusqu'à `100B`.
   - Relève de la **capacité de conception (non encore mesurée sur matériel)** la plage **`100B..2,227 × 10^11`** spécifique à **`FibGPU` (`cuda-ntt` 2×64b full-VRAM sur GPU `G4` 96 Go / `H100`, décomposition $3 \cdot 2^{30}$, `~80,76 Go` VRAM)** : les cubins `sm_90`/`sm_120`, les `static_assert` et `test_vram_scale` sont vérifiés, mais `G4`/`H100` étaient indisponibles sur Colab. À `100B` exact, l'objectif est désormais **`[MESURÉ]` et certifié localement à `0 CU` par deux moteurs indépendants : `FibCPUGPU` CUDA (`18,55 s`) et `FibCPU` Go pur (`1m 59,78 s`)**.
2. **Distinction explicite des cadres de mesure** : les temps wall-to-wall de `tests/` (mesurés sur la **même station** en flux `"FIBC"` v1 complet incluant démarrage et pont `wsl -e`) sont distingués des temps `compute_ms` purs et des sessions chaudes Google Colab.

---

## 2. Vues architecturales du SAD (*Views of the SAD*)

Conformément au chapitre 17 du *Solutions Architect's Handbook*, l'architecture du monorepo est projetée selon **huit vues complémentaires**. Chaque vue isole les préoccupations d'un groupe de parties prenantes et renvoie vers les artefacts faisant autorité dans le dépôt.

| # | Vue architecturale | Parties prenantes principales | Préoccupations et décisions couvertes | Section SAD | Artefacts sources de référence dans le dépôt |
|---|---|---|---|---|---|
| **V1** | **Contextuelle & métier** (*Business & Overview*) | Commanditaire, architecte de solution, nouveaux contributeurs | Raison d'être du problème canonique $F(n)$, convergence 100 % binaire, objectifs des 4 laboratoires et de `tests/`, exigences fonctionnelles et NFR. | § 3.1, § 3.2 | [`README.md`](../README.md), [`LICENSE`](../LICENSE), [`NOTICE`](../NOTICE), [`architecture/README.md`](README.md), [`tests/README.md`](../tests/README.md) |
| **V2** | **Conceptuelle** (*Conceptual*) | Architecte de solution, réviseurs d'architecture | Découpage en 4 silos autonomes + couche transversale `tests/`, invariant `MonorepoIsolation`, ponts oracles binaires `FibGPU`/`FibCPUGPU` → `FibCPU`, principes et divergences. | § 3.3 | [Analyse comparative](analyse-comparative-et-decision.md), [`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), [`FibCPUGPU/internal/invariants_test.go`](../FibCPUGPU/internal/invariants_test.go), [`FibCPUGPU/docs/adr/0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md) |
| **V3** | **Information** (*Information*) | Architecte, développeurs, auditeurs | Taxonomie des 5 classes d'information (paramètres, résultats `"FIBC"`/`"FIBS"`/`"FIBM"` v1 / `sci` `O(1)`, preuves JSONL v2/v3 & modulaires, oracles indépendants, gouvernance **25 ADR**). | § 3.4.1 | [`FibCPU/internal/fibc/`](../FibCPU/internal/fibc/), [`FibPolyglotte/CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`FibGPU/internal/protocol/`](../FibGPU/internal/protocol/), [`FibCPUGPU/internal/fibc/`](../FibCPUGPU/internal/fibc/), [`FibCPUGPU/internal/protocol/`](../FibCPUGPU/internal/protocol/), [`tests/fibc/`](../tests/fibc/) |
| **V4** | **Applicative** (*Application*) | Développeurs Go, Rust, TS/React, Python, C17, C++20/CUDA | Clean Architecture `FibCPU` (**23/48**), 4 bases isolées `FibPolyglotte` (`77` `PERF-*`), `FibGPU` (**9/9**, `10` inv.), **`FibCPUGPU` (`11/12/5`, `12` inv., feuille `internal/fibc`, moteurs `C2`–`C5` + `C(0)`–`C(iii)` + `J5`)**, `tests/` (4 paquets, 13 cibles) et **Web Cockpit (`cockpit/`, 21 paquets Go, SPA React 19 Black Dark Blueprint 7/13 vues / 5 Experts) + Atlas (`architecture/atlas/`)**. | § 3.4.2 | [Approche 1](approche-1-fibcpu.md), [Approche 2](approche-2-fibpolyglotte.md), [Approche 3](approche-3-fibgpu.md), [Approche 4](approche-4-fibcpugpu.md), [`FibCPUGPU/internal/fibc/doc.go`](../FibCPUGPU/internal/fibc/doc.go), [`cockpit/README.md`](../cockpit/README.md), [`AGENTS.md`](../AGENTS.md) |
| **V5** | **Données** (*Data*) | Ingénieurs performance et calcul scientifique | Convergence `"FIBC"` v1, formats streaming **`"FIBS"` v1** et **`"FIBM"` v1** (`FibCPUGPU/internal/fibc`), `sci` `O(1)` sans `float64`, `--zstd` subprocess, oracles, profils calibration (`v5` & `~/.fibcpugpu_calibration.json`), `"spill-odirect"` et stockage Web Cockpit (`JSONLStore .bak`, `SQLite` WAL, `os.Root`). | § 3.4.3 | [`FibGPU/internal/fibc/format.go`](../FibGPU/internal/fibc/format.go), [`FibCPUGPU/internal/fibc/fibc.go`](../FibCPUGPU/internal/fibc/fibc.go), [`FibCPUGPU/internal/fibc/fibs.go`](../FibCPUGPU/internal/fibc/fibs.go), [`FibCPUGPU/internal/fibc/fibm.go`](../FibCPUGPU/internal/fibc/fibm.go), [`FibCPUGPU/internal/fibc/sci.go`](../FibCPUGPU/internal/fibc/sci.go), [`FibCPUGPU/internal/fibc/zstd.go`](../FibCPUGPU/internal/fibc/zstd.go) |
| **V6** | **Intégration** (*Integration*) | Architecte, ingénieurs CLI et protocoles | Protocoles JSONL v2 (`FibGPU`) & **IPC JSONL v3 (`FibCPUGPU`, Mode A / `--ipc-out`)**, contrats CLI (**549** `FibPolyglotte`, `FM-01`–`FM-28` `FibGPU`, **`FM-01`–`FM-32` `FibCPUGPU`**), ponts `FibCPU`, `tests/runner` (`13` cibles), API Web Cockpit (**47 REST + 2 SSE = 52 HTTP**), `fibonacci:theme-sync` et Colab `J5`. | § 3.4.4 | [`FibGPU/internal/protocol/messages.go`](../FibGPU/internal/protocol/messages.go), [`FibCPUGPU/internal/protocol/messages.go`](../FibCPUGPU/internal/protocol/messages.go), [`FibCPUGPU/internal/fibc/zstd.go`](../FibCPUGPU/internal/fibc/zstd.go), [`cockpit/internal/api/server.go`](../cockpit/internal/api/server.go) |
| **V7** | **Infrastructure & sécurité** (*Infrastructure & Security*) | Opérateurs, responsables sécurité et budgets cloud | **Infrastructure (§ 3.4.5)** : cibles OS/CPU/GPU, Docker `distroless`, WSL2 AVX2 + CUDA 13.0, `"spill-odirect"`, `C(0)`–`C(iii)` Bailey, Colab opt-in 4 piliers, Web Cockpit `127.0.0.1:8765` et mesures `1M..100B`. **Sécurité (§ 3.4.6)** : `36`/`39` `FORBIDDEN_PRIMES`, `k_check_tail_zero`, `12` inv. `FibCPUGPU`, `6` inv. AST `cockpit/` (`NoHybridFlagOutsideColab`), `SEC-NET/EXEC/FS/CU`, `os.Root`. | § 3.4.5, § 3.4.6 | [`FibCPU/Dockerfile`](../FibCPU/Dockerfile), [`FibCPUGPU/internal/invariants_test.go`](../FibCPUGPU/internal/invariants_test.go), [`cockpit/internal/api/security.go`](../cockpit/internal/api/security.go), [`cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go) |
| **V8** | **Livraison & exploitation** (*Delivery & Management*) | Mainteneurs, QA, responsables qualité | Chaînes de build, portes locales (`check.ps1`/`make check`/`check-wsl.sh`), `scripts/test-consolidated.{ps1,sh}` (`ultra`) & `scripts/cockpit.{ps1,sh}`, Vitest (`22/125`), Playwright (`4/11`), Atlas (`verify-atlas-portal.mjs`), lacune CI racine, gouvernance **25 ADR** + `AGENTS.md`, observabilité et dette. | § 3.5, § 3.6 | [`FibCPU/scripts/check.sh`](../FibCPU/scripts/check.sh), [`FibPolyglotte/package.json`](../FibPolyglotte/package.json), [`FibGPU/scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh), [`FibCPUGPU/scripts/check-wsl.sh`](../FibCPUGPU/scripts/check-wsl.sh), [`cockpit/Makefile`](../cockpit/Makefile) |

---

## 3. Structure du SAD (*Structure of the SAD*)

### 3.1 Vue d'ensemble de la solution (*Solution overview*)

#### Thèse autour du problème canonique $F(n)$

Le monorepo [`agbruneau/Fibonacci`](../README.md) réunit quatre laboratoires d'ingénierie logicielle — et un module transversal de validation croisée (`tests/`) — autour d'un problème volontairement minimal : **calculer exactement le $n$-ième terme de la suite de Fibonacci $F(n)$**, parce qu'il concentre quatre propriétés discriminantes :

1. **Exactitude vérifiable sans ambiguïté** : chaque bit de $F(n)$ est mathématiquement unique et contrôlable indépendamment par des tables oracles (`fibonacci_golden.json`, `oracle.fibc`), hachage SHA-256 en streaming sur `"FIBC"` v1 ou identités algébriques exactes (récurrence, doublement, Cassini, divisibilité, 8 défis premiers aléatoires).
2. **Pluralité algorithmique mesurable** : une spécification simple met en compétition $O(n)$ itératif, $O(\log n)$ opérations grands entiers (Fast Doubling de Takahashi/GMP à 2 carrés par bit, matrices symétriques / Strassen-Winograd, Lucas) et multiplications asymptotiques (Karatsuba, Toom-3, FFT Schönhage-Strassen récursive, NTT binaires multi-cœurs Go/Rust/TS, FLINT AVX2, `cuFFT` FP64 R2C, NTT CUDA 2×64 bits et NTT C++20/CUDA 3×64 bits + `Milestone DAG` + Bailey 4-step).
3. **Croissance linéaire de la charge et élimination du mur décimal** : la longueur binaire $B(n) \approx 0{,}69424 \cdot n$ bits fait apparaître quatre régimes successifs :
   - **$n \le 10^5$** : le **temps de démarrage du runtime** domine (`~5–11 ms` Go/Rust, `~22–41 ms` Python, `~40–44 ms` Node).
   - **$10^6 \le n \le 10^8$** : l'arithmétique grands entiers, le parallélisme CPU (`FibCPU` `27,7 ms` à `10M` / `135,5 ms` à `100M` wall ; `cpu-flint` `6,93 ms` / `56,70 ms` compute) et le compromis Karatsuba (`poly:py` `732,8 ms` à `10M`) gouvernent le temps de réponse.
   - **$10^9 \le n \le 10^{10}$ (`1B`–`10B`)** : grâce à l'élimination totale de la base 10 et aux optimisations Piste 2 (`C(0-compact)` / `C(0-direct)` 100 % VRAM) et Piste C (`takahashiCombine` 2 passes + `"FIBC"` v1 `256 KiB`), **`FibCPUGPU cuda-3p64` mène désormais en local dès `1B` (`61,6 ms` compute / `345,5 ms` wall WSL2) et `10B` (`506,1 ms` compute / `1,092 s` wall WSL2, `480,3 ms` / `1,331 s` Win, `0,15 Gio` RAM)**, devant `FibGPU cuda-ntt` (`963 ms` compute / `1,43 s` wall, `781 ms` sur `A100 cuda-cufft`), **`FibCPU` (`8,13 s` Win / `8,78 s` WSL2 calc, `bin 9,97 s`, `gc=0`)**, `cpu-flint` (`6,70 s` / `9,38 s`), `poly:rust` (`19,23 s`) et `poly:go` (`21,93 s`).
   - **$n > 10^{10}$ jusqu'à `100B` (`13,9716 Go` exacts) — mesuré localement à `0 CU` par deux moteurs indépendants en parité `SHA-256` `64/64`** : **`FibCPUGPU` Piste 2 certifie `50B` (`8,243 s` WSL2 / `8,295 s` Win en `C(i)-2buf`) et `100B` (`18,549 s` Win / `18,777 s` JSON wall WSL2 en `C(i)`, `15,291 s` compute, `28,78 Gio`, ou `38,28 s` en `--spill on` / `20,74 Gio`)**, le `Milestone DAG` (`19,888 s` Win, `3,17×`) et le streaming `0..100B` en mémoire $O(1)$ (`372,6 ms` mod / `1,44 s` `P=7` / `2,64 s` `P=34`) ; côté CPU sans GPU, **`FibCPU` (`ADR-0017`) certifie désormais `50B` (`58,36 s` WSL2 / `62,78 s` Win) et `100B` (`1m 59,78 s` Direct `40,39 Gio` / `2m 35,72 s` Compact `28,32 Gio` WSL2 et `2m 13,40 s` Win)** en Go pur (`0 unsafe`). Au-delà, la capacité de conception `FibGPU cuda-ntt` $3 \cdot 2^{30}$ (`~80,76 Go` VRAM sur `G4` 96 Go) vise jusqu'à $2{,}227 \times 10^{11}$.
4. **Visibilité immédiate des compromis d'architecture** : tout surcoût de couche, d'analyseur CLI, de sérialisation, de GC ou de dépendance externe est isolé et mesurable.

#### Séparation volontaire des quatre laboratoires

Le monorepo refuse délibérément de fusionner ses quatre sous-projets en un outil unique :

- Unir `FibPolyglotte/` avec un noyau partagé détruirait son mandat expérimental ([`ADR-0001`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) : trois langages ne seraient plus que des adaptateurs FFI.
- Intégrer des moteurs C17/C++20/FLINT/CUDA et des passerelles Colab directement dans `FibCPU/` casserait son identité de binaire Go pur autonome (`go build` sans chaîne native) et son graphe Clean Architecture verrouillé à **48 arêtes**.
- Imposer la pile TUI, la calibration et les dépendances Go de `FibCPU/` dans les orchestrateurs `FibGPU/` ou `FibCPUGPU/` violerait `ZeroThirdPartyDeps`.
- Fusionner `FibGPU/` (2×64 bits ultra-rapide `< 1 s` sur `1B`–`10B` + `cuFFT` FP64 + FLINT) avec `FibCPUGPU/` (3×64 bits + `"spill-odirect"` + `C(0)`–`C(iii)` Bailey + `Milestone DAG` + `stream 0..100B` + `J5` 4 piliers sans GMP/Zstd/cuFFT) brouillerait deux compromis arithmétiques et mémoires distincts.

La coexistence en quatre silos autonomes unifiés par un **format d'échange commun (`"FIBC"` v1 + `sci` `O(1)`)** et vérifiés par un **module transversal dédié (`tests/`)** procure le meilleur des deux mondes : isolation stricte et parité certifiée bit-à-bit jusqu'à `10B` (`extreme`) et `100B` (`ultra`).

#### Tableau synoptique exhaustif des quatre approches et de la suite consolidée

| Critère | Approche 1 — `FibCPU/` (FibCalc) | Approche 2 — `FibPolyglotte/` (Fib) | Approche 3 — `FibGPU/` | Approche 4 — `FibCPUGPU/` | Transversal — `tests/` |
|---|---|---|---|---|---|
| **Origine & jalon** | `FiboGo@6b51364` + `v5.1.0` + `ADR-0016` + **`ADR-0017`** (`100B`) | `FiboPolyGlotte@18877d5` + **`ADR-0005`** + **`ADR-0006`** | Natif monorepo · **Protocole v2** + campagne `10B` | Natif monorepo · **`C2`–`C5` + Piste 2 + `J5`** | Natif monorepo · **Module consolidé `0 CU`** |
| **Licence** | Apache 2.0 (`bigfft` BSD-3-Clause) | Apache 2.0 | Apache 2.0 | Apache 2.0 | Apache 2.0 |
| **Langages & dépendances** | Go `1.26.1+` (`0 unsafe`, Bubble Tea, `gopsutil/v4`, `gopter`, `gmp` opt.) | Go `1.26+`, Rust `2024` (`num-bigint`), TS/Node, Python `3.12+` | Go `1.26` (**0 dép.**) + C17 (FLINT/GMP/MPFR stat.) + CUDA `13.0` | Go `1.26+` (**0 dép.**) + C++20 AVX2 + CUDA `13.0` (**0 GMP/Zstd/cuFFT**) | Go `1.26+` (**0 dép.**) + scripts PS 5.1/Bash |
| **Style architectural** | Clean Architecture : **23 paquets**, **48 arêtes** | **4 bases isolées** à **2 *seams***, **0 code partagé** | Orchestrateur Go (**9 paquets**, **9 arêtes**, **10 inv.**) + JSONL v2 | Orchestrateur Go (**11 paquets**, **12 arêtes**, **5 feuilles** dont `internal/fibc`, **12 inv.**) + **IPC JSONL v3** | Harnais boîte noire **4 paquets** (`fibc`, `runner`, `conformance`, `highvalue`) |
| **Algorithmes clés** | Takahashi (`fast`), Matrix symétrique / Strassen, `fft`, `gmp`, **hybride Fermat `<= 192M` + NTT 3×64b `5-smooth` `> 192M`** | `iterative`, `matrix`, `fast` ; NTT `2^32` (Go/Rust) et `2^26` (TS) ; Python `int` Karatsuba | Takahashi sur `cpu-flint` AVX2, `cuda-cufft` FP64 R2C, `cuda-ntt` 2×64b + radix-3 + CRT | `C2` CPU Mont `0 DIVQ`, `C3` CUDA NTT 3×64b + **`C(0-compact)`** + `C(i)` prioritaire + `MADV_HUGEPAGE` + `O_DIRECT`, `C4` DAG, `C5` `L1-Tiled`/`stream` | Validation croisée **13 cibles** + `fibgpu`/`fibcpugpu verify`, 8 premiers `FastDoublingModUint64` |
| **Plage & listes** | **Vérifié `100B` Go pur** (`10B` `8,13 s`, `100B` `1m 59,8 s` Direct / `28,3 Gio` Compact) ; `-list`/`-range` | **`MAX_TERM = 10B`**, **`MAX_LIST = 100 000`** streaming | Vérifié **`10B`** (`1,43 s` wall RTX 5080, `781 ms` A100) ; cible `2,227e11` (`G4`) | **Vérifié local `100B` `0 CU`** (`10B` **`1,09 s`**, `50B` **`8,24 s`**, **`100B` `18,55 s` Win / `18,78 s` WSL2**), `stream 0..100B`, `J5` | `standard` (`1M`/`10M`), `high` (`100M`/`1B`), `extreme` (`10B`), **`ultra` (`50B`/`100B` + `stream 0..1B`)** |
| **Sortie nominale** | `-format none\|bin\|sci` (`256 KiB` `4×`), `-precision 1..34`, TUI | `--format bin\|exp\|none`, `--exp`, `--precision 1..34` | `"FIBC"` v1 (+ `--zstd`), `sci` `O(1)`, JSON `schema_version = 2` | `"FIBC"`/`"FIBS"`/`"FIBM"` v1 (+ `zstd` sans shell), `sci` `O(1)`, JSON `schema_version = 1` | Rapports doubles `.json` + `.md` (`FIB_REPORT_PATH`) |
| **Gouvernance ADR** | **17 ADR** (`0001`–`0017`) | **6 ADR** (`0001`–`0006`) | **1 ADR** (`0001-architecture.md` `D1`–`D13`) | **1 ADR** (`0001-architecture.md`, `52` `GM-*`, amendé Piste 2) | Adossé au contrat commun `"FIBC"` v1 + `0 CU` |
| **État vérifié** | Couv. **93,4 %** Win / **93,3 %** WSL2, `0 unsafe`, `960` `Test*`, **`7` fuzzers** | **549 tests**, `77` `PERF-*`, `oracle.fibc` | Couv. **90,4 %** Win / **90,9 %** WSL, `118` tests, `28/28` `FM` | Couv. **91,1 %** Win / **90,7 %** WSL (`internal/fibc` **96,9 %** / **95,4 %**, `10,7M` fuzz), `126` `Test*`, `0` spill PTX, `32/32` `FM`, `0,19 CU` `J5` | **30 tests** (`11+6+9+4`), **13 cibles**, paliers `standard`..`ultra` PASS |

En surcouche d'orchestration locale, **[`cockpit/`](../cockpit/README.md) (Web Cockpit)** assemble un backend Go `1.26` (**21 paquets**, **52 routes HTTP** dont **47 REST + 2 SSE**, **`183` tests Go**, **6 invariants AST** incluant `NoHybridFlagOutsideColab`) et une SPA React `19` embarquée (`-tags embed_ui`) en thème **Black Dark Blueprint** (**7 `@layer` CSS**, WCAG AA/AAA/1.4.11, **7/13 vues** dont **5 onglets Experts** avec `FibCPUGPU`, **`22` suites / `125` tests Vitest**, `4` specs / `11` tests Playwright E2E) qui intègre également l'**[Atlas interactif (`architecture/atlas/`)](atlas/index.html)** en lecture seule (`os.Root`).

---

### 3.2 Contexte d'affaires (*Business context*)

Le monorepo `agbruneau/Fibonacci` (© 2026 André-Guy Bruneau, licence Apache 2.0) est un **laboratoire d'ingénierie logicielle et de calcul haute performance** dont la valeur repose sur la complémentarité de ses quatre mandats d'expérimentation et de leur vérification consolidée.

#### Objectifs de valeur par laboratoire

1. **Objectif 1 — Maîtrise d'une architecture Go haute performance (`FibCPU/`)** : démontrer qu'une implémentation en Go pur (`0 unsafe`), structurée en Clean Architecture (23 paquets / 48 arêtes), peut atteindre **`F(10B)` en `8,13 s` Win / `8,78 s` WSL2 (`gc=0`)** et **`F(100B)` en `1m 59,78 s` Direct (`40,39 Gio`) / `2m 35,72 s` Compact (`28,32 Gio`)** sans GPU tout en offrant TUI non-STW, auto-calibration, PGO, `-list`/`-range` et sortie `"FIBC"` v1 / `sci` `O(1)`.
2. **Objectif 2 — Évaluation comparative et méthodologique multi-langages (`FibPolyglotte/`)** : comparer de manière reproductible Go, Rust, TypeScript et Python sous un contrat binaire strict à l'octet près sans code partagé (NTT binaires en stdlib pure jusqu'à `10B` pour Go/Rust/TS, compromis explicite Python `int` pur, **549 tests** de contrat).
3. **Objectif 3 — Passage à l'échelle certifié sur matériel accéléré (`FibGPU/`)** : valider une architecture hybride CPU AVX2 / GPU CUDA atteignant `F(10B)` sous la seconde de calcul (`963 ms` RTX 5080, `781 ms` A100) avec preuve `< 2 Ko`, streaming natif `list` et contrôle strict du budget Colab (`0 CU` par défaut).
4. **Objectif 4 — Certification locale `100B` (`0 CU`), streaming `0..100B` et orchestration 4 piliers (`FibCPUGPU/`)** : prouver qu'une station grand public (`16 Gio` VRAM + `31 Gio` RAM WSL2) peut certifier `F(100B)` (`13,9716 Go` exacts) à `0 CU` via NTT 3×64b + `"spill-odirect"` + `C(0)`–`C(iii)` Bailey, traiter le streaming `0..100B` en mémoire $O(1)$, accélérer les séries de jalons par `Milestone DAG` (`19,89 s` Win, `3,17×`), industrialiser les codecs `"FIBC"`/`"FIBS"`/`"FIBM"` v1 dans la feuille pure `internal/fibc` et orchestrer Google Colab sur 4 piliers (`J5`, `0,19 CU`).
5. **Objectif 5 — Garantie de parité transversale (`tests/`)** : sceller en `0 CU` l'interopérabilité bit-à-bit `"FIBC"` v1 et `sci` `O(1)` des **13 cibles** locales de `F(0)` jusqu'à `10B` (`extreme`) et `50B`/`100B` + `stream 0..1B` (`ultra`).
6. **Objectif 6 — Pilotage unifié, observabilité et exploration architecturale (`cockpit/` & `architecture/atlas/`)** : offrir une interface Web locale confinée (`127.0.0.1:8765`, `0 CU`, design system **Black Dark Blueprint** conforme WCAG AA/AAA et [`AGENTS.md`](../AGENTS.md)) orchestrant les 4 moteurs, l'inspection `.fibc` multi-trames, les campagnes de benchmarks et l'Atlas interactif 100 % hors ligne.

#### Parties prenantes détaillées

| Partie prenante | Attentes principales | Critères d'acceptation vérifiables |
|---|---|---|
| **Propriétaire / commanditaire** | Démonstration technique crédible, zéro chiffre inventé, coûts cloud maîtrisés, documentation de niveau professionnel. | Distinction systématique mesuré vs capacité ; `0 CU` sur toute la chaîne par défaut et `tests/` ; **25 ADR** traçables. |
| **Architecte de solution** | Découplage durable des 4 silos, convergence binaire sans dérive des graphes d'imports, réutilisation disciplinée des motifs. | `TestArchitectureLayering` vert (`48` arêtes `FibCPU`, `9` arêtes `FibGPU`, **`12` arêtes / `5` feuilles `FibCPUGPU`**) ; `MonorepoIsolation` vert ; `HAR-6` vert. |
| **Développeurs & contributeurs** | Frontières lisibles, portes locales et suite consolidée reproductibles avant commit, feedback rapide (`< 30 s`). | `scripts/check.*`, `npm run check`, `make check`, `scripts/test-consolidated.{ps1,sh}` exécutables localement. |
| **Ingénieurs performance & calcul** | Méthodologie de mesure rigoureuse sur même hôte et identification claire des régimes `1M..100B`. | Tableau direct `tests/` & `FibCPUGPU` `1M..100B`, artefacts `benchstat` ABBA (`FibCPU`), A/B apparié (`FibPolyglotte`), calibration ABBA (`FibCPUGPU`), gardes `maxROE`/RAM/VRAM. |
| **Opérateurs & sécurité** | Exécution reproductible et sécurisée (local, Docker, WSL2, Colab), aucune fuite de secrets ni de VM orphelines. | `USER nonroot:nonroot` + digests OCI (`FibCPU`), `0` CVE `govulncheck`, `SessionGuard`/`ClusterGuard` + `WallClockBreaker`, `ErrColabForbidden` (`tests/`), `6` inv. AST (`cockpit/`). |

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
- **`FibCPUGPU/`** :
  - **Neuf sous-commandes CLI** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`) pilotant `C2` CPU NTT, `C3` CUDA 3×64b (`C(0)`–`C(iii)` + `"spill-odirect"`), `C4` `Milestone DAG`, `C5` `L1-Tiled`/`stride`/`range_hbm`/`stream` (`0..100B`) et `J5` Colab 4 piliers (`--target colab|hybrid`).
  - Feuille pure **`internal/fibc`** validant `"FIBC"`/`"FIBS"`/`"FIBM"` v1, `sci` `O(1)` sans `float64` et streaming `zstd` sans shell ; IPC JSONL `protocol_version = 3` (`< 2 Ko`, Mode A + Mode B `--ipc-out`), JSON `schema_version = 1`, `32/32` scénarios `FM-01`–`FM-32`.
- **`tests/` (Suite consolidée)** :
  - Validation boîte noire multi-approches sur **13 cibles** + `fibgpu verify` / `fibcpugpu verify`, paliers `standard`/`high`/`extreme`/`ultra` (`1M..100B` + `stream 0..1B`), export de rapports `.json` + `.md`, garantie `0 CU` stricte.
- **`cockpit/` (Web Cockpit) & `architecture/atlas/` (Atlas interactif)** :
  - Orchestration locale sans shell (`127.0.0.1:8765`, `0 CU` par défaut) à travers **7 vues principales / 13 vues fonctionnelles** (`Tableau de bord`, `Studio`, `Experts` **5 onglets** dont `FibCPUGPU (C2-C5 · 0 CU)`, `Benchmarks`, `Conformité & .fibc` 4 onglets dont `FibcInspectorView` multi-trames, `Historique` recherche/archives, `Architecture` embarquant l'Atlas), télémétrie temps réel SSE, pré-vol guidé (`16` `ErrorActionID`), et double opt-in Google Colab.

#### Attributs de qualité et exigences non fonctionnelles (NFR)

| Attribut de qualité (NFR) | Exigence mesurable ou règle architecturale | Mécanisme de vérification dans le dépôt |
|---|---|---|
| **Exactitude non tautologique** | Aucun moteur ne peut être validé par lui-même ; parité bit-à-bit prouvée inter-approches jusqu'à `10B` (`extreme`) et `100B` (`ultra`). | `FibCPU` : `26` goldens + `4` `gopter` + **`7` fuzzers** (dont `FuzzNTTMulSqr`). `FibPolyglotte` : `oracle.fibc` (`2 001` trames) + `echelle.ts`. `FibGPU` : Binet + `8` défis hors `36` primes ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$) + pont `FibCPU`. **`FibCPUGPU`** : IPC v3 `8` défis hors `39` primes ($P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`), `k_check_tail_zero`, `internal/fibc` (`10,7M` fuzz), parité 7 voies `stream`. `tests/` : parité `1M..100B`. |
| **Performance & passage à l'échelle** | Optimiser le goulot dominant de chaque régime jusqu'à `100B`. | `FibCPU` : `10B` en `8,13 s` Win / `8,78 s` WSL2 (`gc=0`), **`100B` en `1m 59,78 s` Direct / `2m 35,72 s` Compact (`28,32 Gio`)**. `FibPolyglotte` : Go/Rust `19,2–21,9 s` à `10B`. `FibGPU` : `cuda-ntt` `963 ms` compute / `1,43 s` wall à `10B` (`781 ms` A100). **`FibCPUGPU` Piste 2** : **`10B` `1,092 s` (`506 ms` compute), `50B` `8,243 s`, `100B` `18,55 s` Win / `18,78 s` WSL2 (`38,28 s` `--spill on`)**, `Milestone DAG` `19,89 s` Win, `stream 0..100B` `372,6 ms` (`2^64`) / `1,44 s` (`P=7`). |
| **Isolation du monorepo** | Autonomie complète des 4 sous-projets ; dossiers voisins en lecture seule depuis `FibGPU/`, `FibCPUGPU/`, `tests/` et `cockpit/`. | Configs séparées (`go.mod`, `package.json`) ; `MonorepoIsolation` (`FibGPU` & `FibCPUGPU`) ; `TestNoNeighborInternalImports` (`cockpit`, couvrant aussi `FibCPUGPU`). |
| **Maîtrise des coûts cloud** | `0 CU` pour toute commande locale, porte par défaut, `tests/` et Web Cockpit ; Colab strictement opt-in. | `--target local` par défaut ; `SessionGuard`/`ClusterGuard` (`0` orphelin `FibGPU` `2,53 CU` et `FibCPUGPU J5` `0,19 CU`) ; `ErrColabForbidden` (`tests/runner`) ; `TestZeroCULocalPaths` & **`NoHybridFlagOutsideColab`** (`cockpit`). |
| **Accessibilité & Modern Web Guidance** | Zéro CDN, zéro style inline JSX (`0` `style={{`), 7 `@layer`, contraste WCAG AA `>= 4,5:1`, 1.4.11 `>= 3,0:1`, thème `high-contrast` AAA `>= 7,0:1` et `forced-colors: active`. | Politique [`AGENTS.md`](../AGENTS.md) ; `tokensAndConfig.test.ts` ; [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) ; [`harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) ; `e2e/blueprint-refonte.spec.ts`. |
| **Portabilité** | Exécution multi-OS de l'outillage Go/polyglotte/Cockpit ; pont WSL2 gracieux pour le natif CUDA. | `FibCPU` : Win/Linux/macOS/WSL2. `FibPolyglotte` : Win 11 + Linux. `FibGPU` : Go Win/WSL2 ; natifs Linux AVX2 + CUDA. **`FibCPUGPU`** : Go + `C2` CPU Win/Linux/WSL2 ; CUDA Linux/WSL2 ; `zstd` repli WSL. `cockpit/` & `tests/` : PS 5.1 + Bash. |
| **Qualité & couverture** | Plancher bloquant **`>= 90,0 %`** sur les modules Go calculs ; contrat binaire strict ; couverture E2E/unitaire Web Cockpit. | `FibCPU` : **93,4 %** Win / **93,3 %** WSL2 (`0 unsafe`, `960` `Test*`, **`7` fuzzers**). `FibGPU` : **90,4 %** / **90,9 %** (`118` tests, `10` inv.). **`FibCPUGPU`** : **91,1 %** Win / **90,7 %** WSL (`internal/fibc` **96,9 %** / **95,4 %**, `126` `Test*`, `10,7M` fuzz, **`12` inv.**, `0` spill PTX, `32/32` `FM`). `FibPolyglotte` : **549 tests**, `77` `PERF-*`. `tests/` : **30 tests** (`13` cibles). `cockpit/` : **`183` Go (`6` inv. AST) + `22/125` Vitest + `4/11` Playwright E2E**. |
| **Conformité juridique** | Licence Apache 2.0 globale et attribution BSD-3-Clause pour `bigfft`. | [`LICENSE`](../LICENSE) Apache 2.0 ; [`NOTICE`](../NOTICE) (incluant `FibCPUGPU/`) et [`FibCPU/NOTICE`](../FibCPU/NOTICE). |

---

### 3.3 Vue conceptuelle de la solution (*Conceptual solution overview*)

Le monorepo est structuré en **quatre silos autonomes** documentés sous `architecture/` (incluant l'Atlas interactif `architecture/atlas/`), validés transversalement par la **suite consolidée `tests/`** et pilotés localement par **Web Cockpit (`cockpit/`)**. Aucune dépendance de compilation ne couple les quatre moteurs entre eux (`cockpit/` importe uniquement le module public `tests/`). Les liens entre composants sont strictement en lecture seule ou boîte noire : les **ponts oracles binaires `FibGPU`/`FibCPUGPU` → `FibCPU`**, l'**exécution boîte noire des 13 cibles par `tests/`**, et l'**orchestration sans shell + `os.Root` de `cockpit/`**.

<!-- SVG:monorepo-map -->
```mermaid
flowchart LR
    subgraph Root["Monorepo agbruneau/Fibonacci"]
        direction TB
        DOC["architecture/ (SAD MD/PDF, 4 fiches, analyse, présentation 15 slides, atlas/ 11 artefacts)"]

        subgraph CK["Interface locale : cockpit/ (Web Cockpit Black Dark Blueprint, 127.0.0.1:8765, 0 CU)"]
            direction TB
            CK1["Backend Go 1.26 (21 paquets, 47 REST + 2 SSE = 52 HTTP, 16 SSE, 6 inv. AST)"]
            CK2["SPA React 19 (7/13 vues, 5 Experts, 7 @layer WCAG AA/AAA, 125 Vitest, 11 E2E)"]
            CK3["docsapi os.Root (architecture/atlas/) · JSONL .bak / SQLite WAL · Colab opt-in"]
            CK2 <--> CK1
            CK1 --> CK3
        end

        subgraph A1["Approche 1 : FibCPU/ (FibCalc, ADR-0017, 100B Go pur)"]
            direction TB
            C1["cmd/fibcalc -> internal/app -> internal/orchestration"]
            C2["internal/cli + internal/fibc (FIBC v1 256 KiB 4x) + internal/tui"]
            C3["internal/fibonacci (Takahashi, Matrix, FFT, GMP)"]
            C4["internal/bigfft (Fermat <=192M + NTT 3x64b 5-smooth >192M, sci O(1)) + memory/"]
            C5["Oracle : 26 goldens (N <= 200 000) + gopter + 7 fuzzers"]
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

        subgraph A4["Approche 4 : FibCPUGPU/ (C2-C5 + Piste 2 + J5, 100B 18,55 s 0 CU)"]
            direction TB
            F1["Orchestrateur Go (0 dep, 11 paquets / 12 arêtes, 12 invariants, 9 cmd)"]
            F2["internal/protocol v3 (IPC JSONL < 2 Ko, Mode A / --ipc-out, 39 primes)"]
            F3["5 feuilles : internal/fibc (FIBC/FIBS/FIBM v1, sci O(1), zstd) · dag · oracle · sysinfo · colab"]
            F4["Workers C++20/CUDA : C2 CPU Mont, C3 CUDA 3x64b + C(0-compact)..C(iii) + MADV_HUGEPAGE, C4 DAG, C5 stream"]
            F1 --> F2
            F1 --> F3
            F2 -. "JSONL v3 local WSL2 ou SSH Colab 4 piliers" .-> F4
        end

        subgraph T["Suite consolidée : tests/ + scripts/test-consolidated.{ps1,sh} (0 CU)"]
            direction TB
            T1["./fibc (streaming FIBC v1 O(1) RAM, SHA-256, 8 premiers)"]
            T2["./runner (13 cibles + fibgpu/fibcpugpu verify, garde 0 CU, pont WSL2)"]
            T3["./conformance (goldens, 352 sci, listes, identités, erreurs)"]
            T4["./highvalue (standard/high/extreme/ultra : 1M..100B + stream 0..1B)"]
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
    CK1 -. "exec sans shell / 4 piliers opt-in" .-> F1
    CK1 -. "suites 0 CU" .-> T2
    G3 -. "lecture seule : -format bin -q (SHA-256, N <= 10^8)" .-> C1
    G3 -. "lecture seule : fibonacci_golden.json" .-> C5
    F3 -. "lecture seule : parité SHA-256 FIBC v1" .-> C1
    T2 -. "boîte noire 0 CU" .-> C1
    T2 -. "boîte noire 0 CU" .-> P3
    T2 -. "boîte noire 0 CU (WSL2)" .-> G1
    T2 -. "boîte noire 0 CU (Win/WSL2)" .-> F1
```

#### Invariant d'isolation (`MonorepoIsolation`) et ponts autorisés en lecture seule

L'isolation des laboratoires est garantie par structure et par test automatisé :

- **Autonomie de configuration** : chaque sous-projet possède son propre `go.mod` ou `package.json` (`FibCPU/go.mod`, `FibPolyglotte/package.json` + `go/go.mod` + `rust/Cargo.toml`, `FibGPU/go.mod`, `FibCPUGPU/go.mod`, `tests/go.mod`, `cockpit/go.mod`), sans directive `replace` ni `go.work` les couplant.
- **Gardes mécaniques `MonorepoIsolation`** : [`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go) vérifie que `git status --porcelain -- ../FibCPU ../FibPolyglotte` est vide, et [`FibCPUGPU/internal/invariants_test.go`](../FibCPUGPU/internal/invariants_test.go) (`NoNeighborInternalImports`) vérifie à la fois l'absence d'imports internes voisins et la propreté de `../FibCPU`, `../FibGPU`, `../FibPolyglotte`, `../architecture`, `../tests` et `../scripts`.
- **Ponts oracles binaires (`FibGPU`/`FibCPUGPU` → `FibCPU`, lecture seule)** : invocation locale de `../FibCPU/fibcalc(.exe) -n <N> -algo fast -format bin -q` pour une parité SHA-256 `"FIBC"` v1 directe jusqu'à $N \le 10^8$ (désactivable par `--no-fibcpu`), plus lecture en lecture seule des 26 goldens `FibCPU` et alignement bit-à-bit des 6 vecteurs `.fibc` entre `FibGPU/contracts` et `FibCPUGPU/contracts`.
- **Couche transversale `tests/` (boîte noire, lecture seule, `0 CU`)** : invoque les binaires compilés des quatre laboratoires (via `wsl -e` sous Windows pour les moteurs ELF) sans modifier aucun code source.

#### Principes architecturaux transverses

Cinq principes structurants gouvernent l'ensemble du monorepo :

1. **Convergence 100 % binaire (`"FIBC"` v1) et notation scientifique `O(1)`** : toute conversion décimale base 10 ($O(M(B)\log B)$) est éliminée des quatre modules ; les échanges utilisent la trame canonique `"FIBC"` v1 en streaming et le format exponentiel `O(1)` déterministe sans `float64`, étendus par `"FIBS"` v1 et `"FIBM"` v1 côté `FibCPUGPU/internal/fibc`.
2. **Vérification mécanique de l'architecture et de la parité** : bijections d'imports [`FibCPU/internal/arch_test.go`](../FibCPU/internal/arch_test.go) (`48` arêtes), [`FibGPU/internal/arch_test.go`](../FibGPU/internal/arch_test.go) (`9` arêtes) et [`FibCPUGPU/internal/arch_test.go`](../FibCPUGPU/internal/arch_test.go) (`11` paquets / `12` arêtes / `5` feuilles pures), **`10` invariants** `FibGPU`, **`12` invariants** `FibCPUGPU`, **`6` invariants AST** `cockpit/`, isolation `HAR-6` + **`77` gardes `PERF-*`** `FibPolyglotte`, et parité croisée `1M..100B` dans `tests/`.
3. **Refus de la vérification tautologique** : oracles indépendants (`cmd/generate-golden`, Binet binaire `oracle.fibc`, Binet intervalles + 8 défis premiers hors `36`/`39` `FORBIDDEN_PRIMES`) et recoupement croisé sans code partagé.
4. **Discipline probante et traçabilité ADR** : **25 ADR** documentant décisions et alternatives écartées, adossés à des protocoles statistiques reproductibles et aux mesures directes sur même hôte.
5. **Sobriété des dépendances et garantie `0 CU`** : zéro dépendance tierce dans `FibGPU`, `FibCPUGPU` et `tests/`, gestion mémoire non-STW dans `FibCPU`, `"spill-odirect"` dans `FibCPUGPU`, et `SessionGuard`/`ClusterGuard` + `ErrColabForbidden` + `NoHybridFlagOutsideColab` pour maîtriser les coûts cloud.

#### Synthèse des divergences structurantes

| Axe de divergence | `FibCPU/` | `FibPolyglotte/` | `FibGPU/` | `FibCPUGPU/` |
|---|---|---|---|---|
| **Modèle de découplage** | Clean Architecture Go (23 paquets / 48 arêtes) | 4 bases de code isolées à 2 *seams* | Orchestrateur Go 0-dep (9/9) + workers C/CUDA JSONL v2 | Orchestrateur Go 0-dep (11/12/5) + workers C++20/CUDA IPC JSONL v3 |
| **Parallélisme** | Hybride P/E-cores (`errgroup`, `(1M, 4M]`, `parallelSteal`) | Multi-cœurs stdlib dans NTT Go/Rust/TS ; Python mono-thread | CPU AVX2 (`T <= 8`, bascule `T = 7`) + massif GPU VRAM | CPU `parallelSteal` + massif GPU GDDR7 (`C2`–`C5` + `C(0)`–`C(iii)`) + **4 piliers `J5`** |
| **Échelle vérifiée** | **Jusqu'à `100B` Go pur (`0 CU`)** (`10B` `8,13 s`, `100B` `1m 59,8 s` Direct / `28,3 Gio` Compact) | Go/Rust jusqu'à `10B` (`19,2–21,9 s`), TS NTT `10B`, Py `<= 10M` | Local RTX 5080 `10B` (`0,96 s` compute / `1,43 s` wall) + Colab `A100`/`L4`/`T4` ; `100B+` cible `G4` | **Local `0 CU` jusqu'à `100B`** (`10B` **`1,09 s`**, `50B` **`8,24 s`**, **`100B` `18,55 s` Win / `18,78 s` WSL2**, `--spill on` `38,28 s`), `stream 0..100B`, DAG `19,89 s`, `J5` `0,19 CU` |
| **Codes de sortie CLI** | `0`, `1`, `2` (timeout), `3` (mismatch), `4` (config/RAM), `130` (signal) | `0`, `2` (usage), `3` (mismatch) | `0`, `2` (usage `0 CU`), `3` (vérif/format), `4` (infra/RAM/VRAM), `5` (timeout/signal) | `0`, `2` (usage `0 CU`), `3` (vérif/format/`tail_zero`), `4` (infra/RAM/VRAM/disque/`FAT32`), `5` (timeout/signal) |

---

### 3.4 Architecture détaillée de la solution (*Solution architecture*)

#### 3.4.1 Architecture de l'information (*Information architecture*)

Le domaine ne manipule aucune donnée personnelle ni état transactionnel métier ; il repose sur un vocabulaire restreint et strictement typé réparti en **cinq classes d'information**.

| Classe d'information | Entités et sémantique | Représentations & formats | Propriétaires vérifiés dans le dépôt |
|---|---|---|---|
| **1. Paramètres de calcul et d'exécution** | Indice $n \ge 0$ (`uint64`), spécifications de liste/plage/pas (`N`, `A..B`, `n1,n2,...`, `--step Δ`), sélection d'algorithme ou de moteur (`fast`, `matrix`, `fft`, `gmp`, `all`, `iterative`, `cpu-flint`, `cuda-cufft`, `cuda-ntt`, `cpu`, `cuda`, `auto`), format (`none`, `bin`, `sci`/`exp`, `digest`, `sci-bin`, `mod`), précision `P ∈ [1, 34]`, budget RAM/VRAM/`--spill`, cible (`local`/`colab`/`hybrid`) et paliers `FIB_TEST_TIER`. | Flags CLI, variables d'environnement (`FIBCALC_*`, `FIB_TEST_TIER`, `FIB_AUTO_BUILD`, `FIB_REPORT_PATH`, `FIBCPUGPU_MAX_VRAM_MIB`), profils JSON (`v5`, `~/.fibcpugpu_calibration.json`), plans `Milestone DAG` (`--plan`). | [`FibCPU/internal/config/`](../FibCPU/internal/config/), [`FibPolyglotte/CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`FibGPU/internal/cli/parse.go`](../FibGPU/internal/cli/parse.go), [`FibCPUGPU/internal/cli/parse.go`](../FibCPUGPU/internal/cli/parse.go), [`FibCPUGPU/internal/dag/`](../FibCPUGPU/internal/dag/), [`tests/runner/`](../tests/runner/) |
| **2. Résultats de calcul et métadonnées** | Valeur exacte $F(n)$ en binaire pur, flux de liste/streaming, `bitlen`, `num_limbs`, notation scientifique `O(1)` (`sci`/`exp`, *half-to-even*, zéro `float64`), durée (`--time`, `compute_ms`), empreinte SHA-256, digest 3-hash `{xor64, sum64, indexed_mix_xor64}` et flux compressé `--zstd`. | Trame `"FIBC"` v1 (`.fibc`/`.fibc.zst`), flux **`"FIBS"` v1** (`.fibs`) et **`"FIBM"` v1** (`.fibm`), ASCII LF `sci`/`exp`, JSON `schema_version = 2` (`FibGPU`) / `1` (`FibCPUGPU`), rapports `.json` + `.md`. | [`FibCPU/internal/fibc/`](../FibCPU/internal/fibc/), [`FibPolyglotte/contracts/`](../FibPolyglotte/contracts/), [`FibGPU/internal/fibc/`](../FibGPU/internal/fibc/), [`FibCPUGPU/internal/fibc/`](../FibCPUGPU/internal/fibc/), [`tests/fibc/`](../tests/fibc/) |
| **3. Preuves et artefacts de vérification** | Échanges JSONL v2 (`FibGPU`) et **IPC JSONL v3 (`FibCPUGPU`)** (`INIT → COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM → DONE`, `8` premiers, `16` résidus, `cassini_ok`, `step_check_ok`, `tail_zero_ok`, `doubling_ok`, `max_roe`), `LIST_RESULT`, comparaison `--algo all`, sorties différentielles, fuzzing et preuves 8 premiers `tests/`. | Flux JSONL v2/v3 borné à `2 048` o/ligne (Mode A + Mode B `--ipc-out`), codes de sortie (`0`, `3`), journaux `go test` et rapports consolidés. | [`FibGPU/internal/protocol/`](../FibGPU/internal/protocol/), [`FibCPUGPU/internal/protocol/`](../FibCPUGPU/internal/protocol/), [`FibPolyglotte/contracts/differentiel.ts`](../FibPolyglotte/contracts/differentiel.ts), [`FibCPU/internal/orchestration/`](../FibCPU/internal/orchestration/), [`tests/highvalue/`](../tests/highvalue/) |
| **4. Oracles indépendants et vecteurs dorés** | Jeux de vérité immuables générés hors des moteurs testés : `26` goldens `FibCPU` ($N \le 200\,000$), `2 001` trames binaires `FibPolyglotte` (`oracle.fibc`, `229 464` o), `6` vecteurs `.fibc` (`0, 1, 2, 10, 93, 94`) alignés entre `FibGPU/contracts` et `FibCPUGPU/contracts`, tables des `36` (`FibGPU`) et **`39` `FORBIDDEN_PRIMES`** (`FibCPUGPU`). | JSON (`fibonacci_golden.json`, `vectors.json`), flux binaire `"FIBC"` v1 (`oracle.fibc`, `fib_*.fibc`). | [`FibCPU/cmd/generate-golden/`](../FibCPU/cmd/generate-golden/), [`FibPolyglotte/contracts/generer_oracle.py`](../FibPolyglotte/contracts/generer_oracle.py), [`FibGPU/contracts/vectors.json`](../FibGPU/contracts/vectors.json), [`FibCPUGPU/contracts/`](../FibCPUGPU/contracts/), [`FibCPUGPU/internal/oracle/primes.go`](../FibCPUGPU/internal/oracle/primes.go) |
| **5. Gouvernance, métrologie & cockpit** | **25 ADR** (`17` `FibCPU`, `6` `FibPolyglotte`, `1` `FibGPU`, `1` `FibCPUGPU`), politique [`AGENTS.md`](../AGENTS.md), caches de calibration (`v5` & `~/.fibcpugpu_calibration.json`), PGO (`default.pgo`), campagnes `benchstat`/ABBA, journaux (`JSONL .bak` / `SQLite` WAL), `16` événements SSE, `22` `ErrorCode` / `16` `ErrorActionID` et manifeste Atlas. | Markdown versionné, JSONL `.bak` / SQLite WAL, JSON (`manifest.json`), flux SSE, profil `pprof` binaire. | [`FibCPU/docs/adr/`](../FibCPU/docs/adr/), [`FibCPUGPU/docs/adr/0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md), [`AGENTS.md`](../AGENTS.md), [`cockpit/internal/store/`](../cockpit/internal/store/), [`architecture/atlas/manifest.json`](atlas/manifest.json) |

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
4. **Dans `FibCPUGPU/`** :
   - *Ingestion, planification & pré-vol (`0 CU`)* : analyse manuelle des **9 sous-commandes**, résolution `--engine auto`, planification `Milestone DAG` (`internal/dag`), sondes RAM/VRAM et garde pré-vol disque $\Theta(N^2)$ / `FAT32` (`internal/sysinfo`).
   - *Exécution & preuve IPC v3* : le worker natif (`fibcpugpu-cpu` ou `fibcpugpu-cuda`, local ou Colab 4 piliers) émet `INIT`, puis pour chaque jalon `COMMIT_ITEM → CHALLENGE_ITEM (8 premiers hors 39) → PROOF_ITEM (16 résidus + cassini_ok + step_check_ok + tail_zero_ok)` jusqu'à `DONE` (séparé via `--ipc-out` en Mode B si un flux binaire brut transite sur `stdout`).
   - *Validation streaming & atomicité* : la feuille pure **`internal/fibc`** valide en une passe $O(1)$ RAM les flux `"FIBC"`/`"FIBS"`/`"FIBM"` v1 (+ `zstd` subprocess sans shell) et formate `sci` `O(1)` ; les sorties `-o` sont promues par renommage atomique + `fsync(dir)` uniquement post-`DONE`.
5. **Dans `tests/` (Suite consolidée, `0 CU`)** :
   - *Orchestration* : compile si demandé (`FIB_AUTO_BUILD`), invoque les **13 cibles** locales (Windows natif + pont `wsl -e` pour `FibGPU`/`FibCPUGPU`), lit chaque flux `"FIBC"` v1 en streaming `O(1)` RAM (`./fibc`), vérifie SHA-256 + 8 résidus premiers + `sci` + `fibgpu`/`fibcpugpu verify` + `TierUltra` (`50B`/`100B` + `stream 0..1B`), puis écrit `.json` + `.md` si `FIB_REPORT_PATH` est défini.

---

#### 3.4.2 Architecture applicative (*Application architecture*)

##### Approche 1 — FibCalc (`FibCPU/`, `ADR-0017`)

[`FibCPU/`](../FibCPU/README.md) est structuré comme un **monolithe modulaire Go en Clean Architecture** (`module github.com/agbruneau/Fibonacci/FibCPU`, Go `1.26.1+`, `0 unsafe`), totalisant **23 paquets Go** (`21` de production, `139` `.go` prod / **`27 127` LOC**, `143` `*_test.go` / **`38 176` LOC**, **`23` sources `bigfft`**, `960` `Test*`, `54` `Benchmark*`, **`7` fuzzers** dont `FuzzNTTMulSqr`, incluant `internal/fibc` et les 10 nouveaux fichiers NTT 3×64 bits de `ADR-0017`) reliés par **48 arêtes d'import internes directes** exactement verrouillées.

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
        Mem["internal/fibonacci/memory (arène ~2,66x, GCController, budget 10B..100B)"]
        FMath["internal/fibonacci/fibmath (GrowthFactor, BitsFor, 93)"]
        FFT["internal/bigfft (Fermat <=192M + NTT 3x64b 5-smooth >192M, sci O(1))"]
    end

    subgraph Feuilles["Paquets feuilles transverses"]
        FIBC["internal/fibc (codec FIBC v1 256 KiB 4x, 0 unsafe, 0 import interne)"]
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
| 13 | `internal/fibonacci/memory` | Domaine | 1 | `fibonacci/fibmath` | Arène `~2,66×` + `detachedResult`, `GCController` monotone non-STW (`runtime/metrics`), `EstimateMemoryUsage` par morceaux (`15,81 GiB` @ `10B`, `26,10 GiB` @ `50B`, `38,22 GiB` @ `100B`). |
| 14 | `internal/fibonacci/fibmath` | Domaine | 0 | *(aucun)* | Constantes et arithmétique de dimensionnement (`GrowthFactor`, `BitsFor`, `MaxUint64Index = 93`). |
| 15 | `internal/bigfft` | Noyau | 0 | *(aucun)* | Hybride FFT Fermat récursive (`<= 192M` mots) + NTT 3×64b `5-smooth` 4-step (`> 192M` mots, Direct / Compact), `largeWordPools`, `TransformCache` (`REV-14`), `BumpAllocator`, `scientific.go` (`O(1)`). |
| 16 | `internal/fibc` | **Feuille pure** | 0 | *(aucun)* | Codec binaire `"FIBC"` v1 en streaming (`StreamWriter` `256 KiB` déroulé `4×`, `0 unsafe`, `ReadFrame`, `ReadBigInt`, validation `topLimb` & débordement). |
| 17 | `internal/apperrors` | Feuille | 0 | *(aucun)* | Erreurs typées (`ConfigError`, `CalculationError`, `MemoryError`) et résolution `ExitCodeFor`. |
| 18 | `internal/progress` | Feuille | 0 | *(aucun)* | `ProgressObserver`, `ProgressSubject.Freeze()`, formule fermée `stepProgress` (delta `1 %`). |
| 19 | `internal/clock` | Feuille | 0 | *(aucun)* | Horloge haute résolution (`QueryPerformanceCounter` sous Windows). |
| 20 | `internal/format` | Feuille | 0 | *(aucun)* | Formatage des durées, tailles et représentations lisibles pour la présentation. |
| 21 | `internal/metrics` | Feuille | 0 | *(aucun)* | Indicateurs zéro-allocation parallélisés (tuilage L1). |
| 22 | `internal/ui` | Feuille | 0 | *(aucun)* | Thèmes visuels et gestion `NO_COLOR`. |
| 23 | `internal/testutil` | Feuille | 0 | *(aucun)* | Utilitaires de tests partagés entre paquets. |

###### Interfaces clés, moteurs et optimisations `ADR-0016` / `ADR-0017` (`10B`–`100B`)

La hiérarchie d'interfaces ([`FibCPU/docs/architecture/patterns/interface-hierarchy.md`](../FibCPU/docs/architecture/patterns/interface-hierarchy.md)) applique la ségrégation côté consommateur : `fibonacci.Calculator` / `CoreCalculator` (décorateur `FibCalculator` court-circuitant $n \le 93$), `orchestration.CalculatorSource` / `app.CalculatorRegistry` (`DefaultFactory` + `taggedRegistrations`), `Multiplier` / `DoublingStepExecutor`, `ProgressReporter` / `ResultPresenter` / `ErrorHandler` et `calibration.Reporter`.

| Mode (`-algo`) | Implémentation | Mécanique interne vérifiée (`ADR-0015` / `ADR-0016` / `ADR-0017`) |
|---|---|---|
| **`fast`** | `DoublingFramework` + `AdaptiveStrategy` | Fast Doubling de Takahashi : préfixe `uint64`, **2 carrés/bit** (`takahashiCombine` parallèle en 2 passes) + **1 produit au bit final** (`i == 0`), bascule `math/big` → Fermat FFT (`> 220 000` bits) → **NTT 3×64 bits `5-smooth`** (`> 192M` mots : `50B`/`100B`, Direct / Compact). |
| **`matrix`** | `MatrixFramework` (LSB → MSB) | Spécialisation $Q^{2^i}$ en **3 produits (`isFibSymMatrix`) et 2 carrés (`knownFibDet`)** (`−35,7 %` à `10M` dans [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)), Strassen-Winograd (6 produits) préservé sur matrices arbitraires, `localFFTCache`. |
| **`fft`** | `DoublingFramework` + `FFTOnlyStrategy` | Même boucle Takahashi que `fast`, FFT/NTT forcée à chaque étape, partage `stateCache` et `largeWordPools`. |
| **`gmp`** *(`-tags gmp`)* | `internal/fibonacci/calculator_gmp.go` (`ncw/gmp`) | Boucle Takahashi autonome sur `*gmp.Int` (rotation de pointeurs zéro copie, annulation et progression préservées). |
| **`all`** *(défaut)* | `internal/orchestration` (`errgroup`) | Exécute tous les calculateurs enregistrés en parallèle et valide par `big.Int.Cmp` (code `3` sur discordance). |

**Refonte `ADR-0016` + moteur hybride `100B` (`ADR-0017`) + convergence `"FIBC"` v1** :
- **Moteur hybride Fermat + NTT 3×64 bits `5-smooth` ([`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D1–D3)** : Fermat en place conservé jusqu'à `192M` mots (`~F(17,7B)`, préservant `100K..10B` à `gc=0`, accéléré par `takahashiCombine` parallèle 2 passes) ; au-delà (`50B`/`100B`), **NTT 4-step *Strip-Mined L2-Fused* 3 premiers 64 bits** ($P_1 = 2^{64}-2^{32}+1$ Goldilocks, $P_2 = 2^{64}-2^{40}+1$ Solinas, $P_3 = 2^{64}-241\cdot 2^{32}+1$ Montgomery, $r_0 \in \{1, 3, 5, 15\}\cdot 2^k$) avec CRT Garner 192 bits parallèle en 2 passes en place (`0 unsafe`, `ntt_words_{64,32}.go`). Transition mémoire propre (`DiscardBumpAllocator` + `PurgeLargeWordPools()` + `runtime.GC(); debug.FreeOSMemory()` + `releaseArenaBeforeGiantFinal`), libération précoce `x`/`y` au Premier 3 + `debug.FreeOSMemory()` au-dessus de `64M` mots ; mode **Direct** par défaut (`>= 48G`) et mode **Compact** (Karatsuba 1 niveau `N/2`, automatique si `0 < --memory-limit < 48 GiB`).
- **Mémoire, pools & budget par morceaux (`ADR-0016` D1–D2 / `ADR-0017` D4)** : `CalculationArena` ramenée à **`~2,66×`** + transfert zéro-copie **`detachedResult`** ; recycleur 64 bits **`largeWordPools`** (20 classes quart d'octave `20M..512M` mots) ; `EstimateMemoryUsage` par morceaux (genou `nttBudgetKneeBytes = 868 MiB` `~F(10,5B)`, `15,81 GiB` à `10B`, pente marginale `3×` au-dessus → **`26,10 GiB` @ `50B`**, **`38,22 GiB` @ `100B`**) garantissant `[39G, 47G]` → Compact (`<= 31,4 Gio`) et `>= 48G` / défaut → Direct (`~40,4 Gio`) ; `GCController` monotone non-STW.
- **Parallélisme hybride P/E-cores & cache FFT (`ADR-0016` D3, D5)** : `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24 threads), work-stealing atomique **`parallelSteal`**, seuil récursif négacyclique **`1 152` mots**, fenêtre outer-parallel **`(1M, 4M]` bits**, et correction **`REV-14`** dans `TransformCache`.
- **Sortie 100 % binaire optimisée et `sci` `O(1)` (`ADR-0017` D5)** : suppression complète de la base 10 ; `internal/fibc` écrit par lots `4 096` mots déroulés `4×` sur tampon **`256 KiB`** (`binary.LittleEndian.PutUint64`, `0 unsafe`, `10B` binaire `9,97 s` WSL2 vs `13,56 s`) ; [`internal/bigfft/scientific.go`](../FibCPU/internal/bigfft/scientific.go) formate `sci` en `O(1)` jusqu'à `bitLen < 7,66 × 10^18`.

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
| **Moteur grande échelle** | `math/big` + **NTT binaire base `2^32`** (2 premiers 64b `P1`/`P2`, CRT 128b sans division, `sync.WaitGroup`, `nttFrom = 1,5M`) | `num-bigint` + `BinaryTerm(Vec<u64>)` + **NTT binaire base `2^32`** (2 premiers 64b, CRT 128b, `std::thread::scope`, `BINARY_NTT_FROM = 500K`) | `bigint` + **NTT binaire base `2^26`** (3 premiers 32b `{1,3,9}·2^k`, `worker_threads` + `SharedArrayBuffer` paresseux, `NTT_FROM = 8M`, contourne plafond V8 `2^30` bits) | **100 % `int` natif pur** (Karatsuba $O(N^{1{,}585})$, sans `gmpy2`, rapide `<= 10M`, compromis assumé dans `ADR-0006`) |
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

##### Approche 4 — FibCPUGPU (`FibCPUGPU/`, IPC v3 et `J5`)

[`FibCPUGPU/`](../FibCPUGPU/README.md) est le quatrième laboratoire autonome du monorepo ([`ADR-0001`](../FibCPUGPU/docs/adr/0001-architecture.md), *Accepted*, `2026-12-13`, amendé Piste 2 `2026-12-15`, `52` décisions `GM-*` closes). Il combine un **orchestrateur Go `1.26+` zéro dépendance tierce** (`module github.com/agbruneau/Fibonacci/FibCPUGPU`, sans `go.sum`, `58` `.go` prod / `29` `*_test.go`, `126` `Test*`, `7` `Benchmark*`, `4` `Fuzz*`) et des **workers natifs 100 % C++20 AVX2 + CUDA `13.0`** (`18` en-têtes `engines/common/*.hpp`, sans lien dynamique GMP/Zstd/cuFFT), dialoguant en **IPC JSONL `protocol_version = 3` (`< 2 Ko`)**. C'est le premier laboratoire du dépôt à certifier **`F(100B)` (`13,9716 Go` exacts) localement à `0 CU`**, le streaming `0..100B` en mémoire $O(1)$, le `Milestone DAG` et l'orchestration opt-in `J5` Google Colab à 4 piliers (`--target colab|hybrid`, zéro TPU). Pour la fiche détaillée complète, consulter [`approche-4-fibcpugpu.md`](approche-4-fibcpugpu.md).

<!-- SVG:fibcpugpu-pipeline -->
```mermaid
flowchart TD
    subgraph GO["Orchestrateur Go 0-dep (11 paquets / 12 arêtes / 5 feuilles pures)"]
        MAIN["cmd/fibcpugpu (main.go, signaux OS)"]
        CLI["internal/cli (9 sous-commandes, JSON v1, exit 0/2/3/4/5)"]
        BENCH["internal/bench (ABBA 3 tours, calibration TTL 7 j)"]
        PROTO["internal/protocol (IPC JSONL v3 < 2 Ko, Mode A / --ipc-out)"]
        FIBC["internal/fibc (feuille pure : FIBC/FIBS/FIBM v1, sci O(1), zstd)"]
        DAG["internal/dag (feuille pure : Milestone DAG, liveness, offsets Binet)"]
        ORACLE["internal/oracle (feuille pure : mod 64b, Binet, 39 primes, 3-hash)"]
        SYS["internal/sysinfo (feuille pure : RAM/VRAM, garde Theta(N^2), FAT32)"]
        COLAB["internal/colab (feuille pure : WSL CLI, SessionGuard/ClusterGuard, J5)"]
    end

    subgraph NATIVE["Workers natifs C++20 / CUDA 13.0 (IPC JSONL v3, 18 headers common/)"]
        CPU["engines/cpu (C2 Mont 0 DIVQ, L1-Tiled, stride, stream)"]
        CUDA["engines/cuda (C3 NTT 3x64b + C(0-compact)..C(iii) + MADV_HUGEPAGE + spill-odirect, C4 DAG, C5 stream)"]
    end

    EXT["FibCPU/fibcalc & FibGPU/contracts (lecture seule : parité 64/64 & 6 vecteurs)"]

    MAIN --> CLI
    CLI --> BENCH
    CLI --> COLAB
    CLI --> DAG
    CLI --> FIBC
    CLI --> ORACLE
    CLI --> PROTO
    CLI --> SYS
    BENCH --> DAG
    BENCH --> PROTO
    PROTO --> DAG
    PROTO --> ORACLE

    PROTO -. "JSONL v3 local WSL2 ou SSH Colab 4 piliers" .-> CPU
    PROTO -. "JSONL v3 local WSL2 ou SSH Colab 4 piliers" .-> CUDA
    ORACLE -. "parité SHA-256 FIBC v1 (lecture seule)" .-> EXT
```

###### Orchestrateur Go zéro dépendance : 11 paquets, 12 arêtes, 5 feuilles pures et 12 invariants

Le graphe interne est verrouillé en bijection aller-retour par [`FibCPUGPU/internal/arch_test.go`](../FibCPUGPU/internal/arch_test.go) (**11 paquets, 12 arêtes, 5 feuilles pures `internal/{colab,dag,fibc,oracle,sysinfo}`, 2 paquets `*_test.go`-only, zéro cycle**) :

| # | Paquet Go | Nature | Arêtes | Imports internes autorisés (12 au total) | Responsabilité vérifiée |
|---:|---|---|---:|---|---|
| 1 | `cmd/fibcpugpu` | Entrée | 1 | `internal/cli` | Point d'entrée mince (`signal.NotifyContext`, délégation à `cli.Run`, `os.Exit`). |
| 2 | `internal/cli` | Application | 7 | `bench`, `colab`, `dag`, `fibc`, `oracle`, `protocol`, `sysinfo` | Analyseur manuel des **9 sous-commandes** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`), résolution `--engine auto`, routage `--target local\|colab\|hybrid`, JSON fermé `schema_version = 1`, codes `{0, 2, 3, 4, 5}`. |
| 3 | `internal/bench` | Orchestration | 2 | `dag`, `protocol` | Campagnes `--warmup`/`--runs`, calibration ABBA 3 tours (`--calibrate`), profil atomique `~/.fibcpugpu_calibration.json` (`TTL = 7 j`). Découplé de `sysinfo` et `colab`. |
| 4 | `internal/protocol` | Protocole | 2 | `dag`, `oracle` | Machine à états **IPC JSONL `protocol_version = 3`** (`INIT → COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM → DONE`), modes `calc`/`dag-list`/`range`/`stride`/`stream`, Mode B `--ipc-out`, renommage atomique post-`DONE`. |
| 5 | **`internal/fibc`** | **Feuille pure** | 0 | *(aucun)* | **6 fichiers prod** ([`doc.go`](../FibCPUGPU/internal/fibc/doc.go), [`fibc.go`](../FibCPUGPU/internal/fibc/fibc.go), [`fibs.go`](../FibCPUGPU/internal/fibc/fibs.go), [`fibm.go`](../FibCPUGPU/internal/fibc/fibm.go), [`sci.go`](../FibCPUGPU/internal/fibc/sci.go), [`zstd.go`](../FibCPUGPU/internal/fibc/zstd.go)) : codecs streaming $O(1)$ RAM `"FIBC"` v1 (mono-/multi-trames, `fibcFrameState`, Möller–Granlund `rem128Preinv`, `ReadTopWindow`), `"FIBS"` v1 (blocs 64 termes `delta_exp10_mask` par lots de `128`, pied SHA-256), `"FIBM"` v1 (bijection `word_bytes`/`crt2x32`, chemin rapide $O(1)$ `2^64`/`2^32`, pied SHA-256), formateur `sci` `O(1)` (`P ∈ [1, 34]`, tables `pow10Table2J`/`invPow10Table2J` certifiées `2 048` bits, fenêtres `128/256/512` bits), et streaming subprocess `zstd` sans shell (repli WSL borné `16`, priorité `EPIPE`). Couverture **`96,9 %`** Win / **`95,4 %`** WSL2 `-race`, **`10,7M`** fuzz execs (`0` échec). |
| 6 | `internal/dag` | **Feuille pure** | 0 | *(aucun)* | Planificateur `Milestone DAG` (`MaxSmallN = 93`, `MaxAddDelta = 64`, `MinMultBase = 32`, relais 5-lisses), vivacité (`liveness.go`), offsets Binet (`offsets.go`) et sérialisation `--plan`. |
| 7 | `internal/oracle` | **Feuille pure** | 0 | *(aucun)* | Arithmétique modulaire `FastDoubling` (`modfib.go`), bornes Binet (`binet.go`), table des **`39` `FORBIDDEN_PRIMES`** (`primes.go`) et fusion de digests 3-hash (`digest.go`). |
| 8 | `internal/sysinfo` | **Feuille pure** | 0 | *(aucun)* | Sondes RAM/VRAM/CPU (`probe_{unix,windows}.go`), résolution des workers natifs (`workers.go`), garde pré-vol disque $\Theta(N^2)$, cap `10 Go` sans `--force-large`, rejet `FAT32`/`G:` (`disk_guard.go`). |
| 9 | `internal/colab` | **Feuille pure** | 0 | *(aucun)* | Passerelle WSL `google-colab-cli --auth=adc` sans shell, `SessionGuard`/`ClusterGuard` (`HTTP 503` + `Context.WithoutCancel(30s)`), gouvernance budgétaire `budget.go`, déploiement 2 niveaux `os.OpenRoot`, `StreamRemoteFile`, `doctor`. |
| 10 | `internal` | Test-only | 0 | *(aucun)* | Bijection DAG (`arch_test.go`, `11/12/5`) et **12 sous-suites d'invariants** (`invariants_test.go`). |
| 11 | `contracts` | Test-only | 0 | *(aucun)* | Harnais boîte noire sur binaire compilé (`cli_contract_test.go`), 6 vecteurs `.fibc` alignés sur `FibGPU/contracts` et carte **`FM-01`–`FM-32`**. |

Les **12 invariants mécanisés** ([`FibCPUGPU/internal/invariants_test.go`](../FibCPUGPU/internal/invariants_test.go)) verrouillent : `EncodingAndLF`, `PowerShell51Rules`, `ZeroThirdPartyDeps`, `NoGoRunInContracts`, `NoUnjustifiedNolint`, `NoShellInjection`, `ZeroCULocalPaths`, `NoColabTPU`, `SkillsHygiene`, `NoNeighborInternalImports` (incluant `MonorepoIsolation`), `GoldenVectorsAligned` et `NoBase10Residuals`.

###### Moteurs natifs C++20/CUDA (`C2`–`C5` + `C(0)`–`C(iii)`) et orchestration `J5` 4 piliers

| Composant natif `FibCPUGPU` | Cible & compilation | Mécanique interne & gardes vérifiées | Repères mesurés (`[MESURÉ]`) |
|---|---|---|---|
| **`C2` CPU NTT** (`build/fibcpugpu-cpu[.exe]`) | C++20 AVX2 (`-march=haswell -mavx2 -mbmi2 -madx`, `0` `zmm`, `0` GMP/Zstd) | `SB → KA → Toom-3 → NTT 3×64b`, multiplication **Montgomery 64 bits (`0 DIVQ`)**, `parallelSteal`, `BumpAllocator`, `TransformCache REV-14` | `+26,90 %` à `+30,24 %` (`parallelSteal`) ; `cpu-c2` `1B` `3,997 s` Win / `5,310 s` WSL2, `10B` `35,61 s` Win / `45,16 s` WSL2 |
| **`C3` CUDA NTT 3×64b + Piste 2** (`build/fibcpugpu-cuda`) | CUDA `13.0` (`--cudart static`, `sm_75..sm_120` + `compute_90`, **`0` spill PTX**) | Préfixe **`C(0-compact)` 100 % VRAM (`0→25B`, pool `3·B_direct+D_sa`, Mersenne61 + 8-prime Mont GPU, D2H SHA-NI)**, **`C(i)` prioritaire devant `C(ii-b)`** (`50B` `C(i)-2buf`, `100B` `C(i)`), fix `Pipeline3Stage` `cap_words = 2·L+8` + **`MADV_HUGEPAGE`**, `bailey_4step.cu` `blk_w_` (`N_fft=2^32`), `SelectRAMPolicy > 100B` + `FIBCPUGPU_MAX_RAM_MIB`, `k_check_tail_zero`, `"spill-odirect"` | `152,55 G-papillons/s` ; `10B` **`1,092 s`** WSL2 (`506 ms` compute, `4,76×`), `50B` **`8,243 s`** (`2,99×`), **`100B` `18,55 s` Win / `18,78 s` JSON wall WSL2** (`15,29 s` compute, `28,78 Gio`, `3,56×`/`3,41×`), `--spill on` `38,28 s` (`20,74 Gio`) |
| **`C4` `Milestone DAG`** (`dag_executor.hpp`) | CPU + CUDA (`--mode dag-list --plan`) | Ordonnancement topologique (`dag_nodes = 29`, `max_live_nodes = 2`, `-35,1 %` NTT), `localFFTCache`, `pwrite` par offsets Binet | **`19,888 s`** mur Win (`-30,96 %` vs `4×calc`, **`3,17×` plus rapide** vs `63,00 s`), `24,493 s` WSL2 (`36,87 Gio`) ; `milestones.fibc = 13,9716 Go` (`4/4` `verify`) |
| **`C5` Streaming & plages** (`range_l1tiled`, `stride_qdelta`, `range_hbm.cu`, `stream_{mod,sci}.cu`) | CPU 24T + GPU GDDR7 | `L1-Tiled`, `stride` 4 régimes + `REV-14`, `range_hbm` HBM, `stream` $O(1)$ `Q64.64`/`Q116.76` + `__noinline__ tiebreak_bf512`, `Leapfrog Q^32`, `smem 32x33` | `L1-Tiled` `4 567,1 t/s` (`1B`) ; `REV-14` `+16,65 %` à `21,39 %` ; GDDR7 **`819,31 Go/s`** ; `0..100B` digest `372,6 ms` (`2^64`) / `1,44 s` (`P=7`) / `2,64 s` (`P=34`) |
| **`J5` Colab 4 piliers** (`--target colab\|hybrid`) | Opt-in WSL `google-colab-cli 0.8.1`, `1` GPU + `0..3` CPU Colab, zéro TPU | *Pull-queue* `L_anchor = 65 536`, `MergeDigest3Hash`, double certif `< 2 Ko`, `remote-build -arch=native`, `ClusterGuard` + `WallClockBreaker` | Campagne live `FM-29`–`FM-32` : **`0,19 CU <= 0,33 CU`**, `0` session orpheline (`T4` `1B`/`10B` + `stream 0..100M` 4 piliers) |

---

##### Couche transversale — Suite de tests consolidée (`tests/`)

Module Go autonome du monorepo ([`tests/README.md`](../tests/README.md), `module github.com/agbruneau/Fibonacci/tests`, **0 dépendance externe**, **`0 CU` strict**), la suite consolidée vérifie en boîte noire la parité complète `"FIBC"` v1 et `sci` `O(1)` entre **`FibCPU`, `FibPolyglotte`, `FibGPU` et `FibCPUGPU`**.

| Paquet Go (`tests/`) | Responsabilité architecturale et tests exécutés (`30` tests top-level) |
|---|---|
| **`./fibc`** | Parseur et validateur `"FIBC"` v1 en **streaming `O(1)` RAM** (capable de digérer le flux `~868 Mo` de `F(10B)` sans surcharge mémoire), hachage SHA-256 à la volée et oracle modulaire à **8 nombres premiers** (`FastDoublingModUint64`). **`11/11`** tests PASS. |
| **`./runner`** | Registre unifié des **13 cibles** (`fibcpu:{fast,matrix,fft,all}`, `poly:{go,rust,ts,py}`, `fibgpu:{cpu-flint,cuda-ntt,cuda-cufft}`, **`fibcpugpu:{cpu,cuda}`**) + **`fibgpu verify`** et **`fibcpugpu verify`** hors ligne, compilation automatique optionnelle (`FIB_AUTO_BUILD`), pont WSL2 direct (`wsl -e`) avec `t.Skip` gracieux si WSL2/CUDA absent, normalisation des codes de sortie et garde stricte `0 CU` (`ErrColabForbidden` + tests négatifs). **`6/6`** tests PASS. |
| **`./conformance`** | Validation exhaustive contre les **26 goldens** (`N = 0..200 000`), l'oracle binaire **`oracle.fibc`**, **352 vérifications `sci`** (`P ∈ {1, 7, 15, 34}`), les **listes streaming**, les identités algébriques inter-approches, la vérification croisée **`fibgpu verify`** et **`fibcpugpu verify`** (`TestCrossModuleVerifyWithFibCPUGPU`), et les contrats d'erreur négatifs. **`9/9`** tests PASS. |
| **`./highvalue`** | Banc de certification piloté par `FIB_TEST_TIER` : **`standard`** (`1M`, `10M` sur 13 cibles), **`high`** (`+ 100M` 10 cibles + `verify`, `+ 1B` 8 cibles), **`extreme`** (`+ 10B` sur 7 cibles en streaming `O(1)` RAM), et **`ultra`** (`+ 50B`/`100B` en preuve `< 2 Ko` sur `fibcpugpu:cuda` + **`TestHighValueUltraStreamParity1B`** `stream 0..1B` `CPU == CUDA`). Exécute dans tous les paliers `TestHighValueModularIdentities` et `TestHighValueVRAMGuard10B`. **`4/4`** tests PASS. |

**Lanceurs multiplateformes** : [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) (Windows PowerShell 5.1/7+, pur ASCII 7 bits) et [`scripts/test-consolidated.sh`](../scripts/test-consolidated.sh) (Linux / WSL2, sélection automatique de Go `1.26+` dans le cache toolchain) exposent `-Tier`/`--tier standard|high|extreme|ultra`, `-Package`/`--package`, `-Short`/`--short`, `-NoBuild`/`--no-build`, `-Report`/`--report` (paire `.json` + `.md`) et `-Filter`/`--filter`.

---

##### Interface locale — Web Cockpit (`cockpit/`) et Atlas interactif (`architecture/atlas/`)

Module Go d'orchestration locale ([`cockpit/README.md`](../cockpit/README.md), `module github.com/agbruneau/Fibonacci/cockpit`, `go 1.26+`, binaire autonome avec SPA React 19 embarquée via `-tags embed_ui`), le **Web Cockpit** unifie l'exécution, l'observation temps réel, la gouvernance Colab `0 CU` (`SEC-CU-01`) et l'exploration documentaire des **4 laboratoires** et de `tests/` sur `127.0.0.1:8765`, sans jamais importer aucun paquet `internal/` voisin (`NoNeighborInternalImports` couvrant `FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU` et `tests/internal`).

<!-- SVG:cockpit-arch -->
```mermaid
flowchart LR
    subgraph UI["SPA React 19 + Vite 6 (Black Dark Blueprint / MWG)"]
        SHELL["AppShell (7 vues top-level / 13 vues fonctionnelles, 5 Experts, 7 @layer CSS)"]
        STATE["8 hooks + 4 providers (useNavUi, useEnv, useJobs, useTelemetry)"]
        COMP["18 composants .tsx (dialog, TabList APG, LogViewer virtualisé, 4 charts SVG)"]
        SHELL --- STATE
        SHELL --- COMP
    end

    subgraph GO["Backend Go cockpit/ (21 paquets, 127.0.0.1:8765)"]
        API["internal/api (47 REST + 2 SSE = 52 HTTP, 22 ErrorCode, 16 ErrorActionID, CSP)"]
        SCHED["internal/scheduler (5 verrous, PersistingEventSink, benchmark)"]
        PRE["internal/preflight + discovery + telemetry + fibcapi + colab"]
        ADAPT["internal/adapters (fibcpu, fibpoly, fibgpu, fibcpugpu, suites, identities) + proc"]
        STORE["internal/store (JSONL .bak + SQLite WAL) & docsapi (os.Root)"]
        API --> SCHED
        API --> PRE
        API --> STORE
        SCHED --> ADAPT
    end

    ATLAS["Atlas interactif (architecture/atlas/ : 5 Archify + 6 Code Analysis = 11 artefacts)"]
    BIN["Binaires compilés (FibCPU, FibPolyglotte, FibGPU, FibCPUGPU, tests/)"]

    UI -- "HTTP JSON + SSE + X-Cockpit-Token" --> API
    UI -. "iframe /architecture-docs/ + fibonacci:theme-sync" .-> ATLAS
    STORE -. "os.Root (hors presentation.html)" .-> ATLAS
    ADAPT -. "exec.CommandContext direct (zéro shell)" .-> BIN
```

###### Backend Go (`cockpit/`, 21 paquets, `183` tests Go, `6` invariants AST)

| Groupe de paquets | Paquets vérifiés | Responsabilités clés |
|---|---|---|
| **Entrée & configuration** | `cmd/cockpit`, `internal/config` | Point d'entrée HTTP boucle locale (`127.0.0.1:8765`, `--version` injecté par `-ldflags`), résolution des chemins, drapeaux (`--data-dir`, `--store jsonl\|sqlite`, `--allow-colab`, `--no-open`). |
| **API HTTP, SSE & sécurité** | `internal/api` | **52 routes HTTP** : **47 REST + 2 SSE** (`49` endpoints `/api/v1/*`, incluant `5` routes `/api/v1/fibcpugpu/{doctor,range,stride,stream,calibrate}` et `GET /api/v1/benchmarks*`), `2` routes `/architecture-docs*` et `1` SPA `GET /`. **16 événements SSE**, **22 `ErrorCode`**, **16 `ErrorActionID`**, jeton `X-Cockpit-Token` + tickets SSE `30 s`, CSP durcie (`security.go`). |
| **Ordonnancement & pré-vol** | `internal/scheduler`, `internal/preflight`, `internal/discovery`, `internal/telemetry` | **5 verrous** mutualisés (`locks.go`) empêchant les collisions GPU/build/bench, **`PersistingEventSink`**, campagnes (`benchmark.go`), estimations RAM/VRAM/ROE pré-vol, découverte d'environnement/toolchains et télémétrie CPU/RAM/GPU (`nvidia-smi`). |
| **Adaptateurs & sous-processus** | `internal/adapters/{fibcpu,fibpoly,fibgpu,fibcpugpu,suites,identities}`, `internal/proc`, `internal/colab` | Exécution boîte noire directe des 4 laboratoires (`exec.CommandContext`, zéro shell, rédaction de secrets `proc/redact.go`), normalisation des codes de sortie (`exitnorm.go`), décodage dual `FibGPU` v2 / `FibCPUGPU` v1 dans `colab/`, gouvernance Colab `0 CU` par défaut (`SEC-CU-01`, `UPPER->lower`, rejet TPU). |
| **Données, `FIBC` & Atlas** | `internal/store`, `internal/fibcapi`, `internal/docsapi`, `internal` (sentinelle) | Persistance locale **`JSONLStore` (`.bak`)** et **`SQLite` WAL** (`store/`), inspection streaming `.fibc`/`.fibc.zst` (`fibcapi/`, tandis que `.fibs`/`.fibm` relèvent nativement de `FibCPUGPU/internal/fibc` via `fibcpugpu verify`), confinement **`os.Root`** sur `architecture/atlas/` excluant `presentation.html` (`docsapi/store.go`), et **6 invariants AST** (`invariants_test.go`, incluant **`NoHybridFlagOutsideColab`**). |

###### Frontend SPA (`cockpit/web/`, React 19 / Vite 6 / TypeScript `ES2023`)

Gouverné par la politique [`AGENTS.md`](../AGENTS.md) (**Black Dark Blueprint** & *Modern Web Guidance*) :
- **Cascade CSS et accessibilité** : 7 feuilles organisées en **`@layer reset, tokens, base, layout, components, views, utilities;`** (`cockpit/web/src/styles/`), contrastes WCAG AA `>= 4,5:1`, non-texte WCAG 1.4.11 `>= 3,0:1`, thème **`[data-theme="high-contrast"]`** WCAG AAA `>= 7,0:1` et `@media (forced-colors: active)`. **`0` prop `style={{...}}` inline JSX** (`LogViewer.tsx` seul CSSOM, compatible CSP `style-src 'self'`) et **`0` suppression de lint**.
- **Vues, composants et état** : **7 vues top-level** (`Dashboard`, `Studio`, `Experts`, `Benchmarks`, `Conformance`, `History`, `Architecture`, raccourcis `g d/s/e/b/i/h/a`) déclinées en **13 vues fonctionnelles** (**`5` onglets Experts** : `FibCPU`, `FibGPU Local`, `FibGPU Colab`, `FibPolyglotte` et **`FibCPUGPU (C2-C5 · 0 CU)`** via `FibCpuGpuExpertView.tsx` + `FibcInspectorView` multi-trames dans `Conformance`), réparties sur **21 fichiers** dans `views/`, **18 composants `.tsx`**, et **8 hooks / 4 providers**.
- **Portes qualité frontend** : **22 suites / `125` tests Vitest** (`cockpit/web/src/__tests__/`) et **4 specs / `11` tests E2E Playwright** (`cockpit/web/e2e/`, incluant `v2-colab-mock.spec.ts`).

###### Atlas architectural interactif (`architecture/atlas/`)

Portail **100 % hors ligne** ([`architecture/atlas/index.html`](atlas/index.html), [`manifest.json`](atlas/manifest.json), [`manifest-data.js`](atlas/manifest-data.js), révision `f9316d91` du `2026-12-15`) réunissant **11 artefacts HTML autonomes** générés hors ligne par l'outil CLI Archify puis harmonisés sur le design system **Black Dark Blueprint** par [`scripts/harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) (`11/11` PASS) et validés par [`scripts/verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) (`3/3` PASS) :
- **5 diagrammes interactifs Archify (`213` citations vérifiées)** : `fibonacci-architecture` (`27`), `fibonacci-repo-tree` (`97`), `fibgpu-protocol-sequence` (`18`), `cockpit-job-lifecycle` (`33`) et `fibc-parity-dataflow` (`38`).
- **6 diagnostics Code Analysis (`382` fichiers analysés, `73` modules, `170` arêtes, `243` constats : `0` erreur, `78` avertissements, `165` infos, `0` cycle d'import runtime)** : `root-ts` (3D Three.js : `81` fichiers, `14` modules, `22` arêtes, `73` constats), `fibcpu-go` (`134` / `21` / `48` / `19`), `cockpit-go` (`66` / `20` / `78` / `111`), `fibgpu-go` (`37` / `7` / `9` / `12`), **`fibcpugpu-go` (`analysis-fibcpugpu-go.html` : `57` / `9` / `12` / `18`)** et `tests-go` (`7` / `2` / `1` / `10`).

En mode embarqué dans `ArchitectureView`, le portail synchronise son thème et ses liens profonds via le protocole **`fibonacci:theme-sync` v1** (`postMessage` sur origine locale vérifiée).

---

#### 3.4.3 Architecture des données (*Data architecture*)

Les quatre laboratoires de calcul (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `FibCPUGPU/`) et `tests/` restent **strictement sans base de données** (*stateless* / fichiers plats) : leurs données transitent sous forme de flux binaires en mémoire ou en streaming, d'exports canoniques sur disque, d'oracles immuables versionnés en lecture seule et des profils optionnels de calibration JSON (`FibCPU` et `FibCPUGPU`). En surcouche optionnelle locale, le **Web Cockpit (`cockpit/`)** persiste l'historique d'exécution dans **`JSONLStore`** (`.bak`) ou **`SQLite`** WAL, sert l'Atlas en lecture seule via **`FileStore` (`os.Root`)** et consomme [`architecture/atlas/manifest.json`](atlas/manifest.json) / [`manifest-data.js`](atlas/manifest-data.js).

##### Convergence 100 % binaire et élimination du mur de la base 10

Les quatre laboratoires ont éliminé toute sérialisation décimale base 10 ($O(M(B)\log B)$) sur $F(n)$ et partagent exactement deux formats de base : la trame binaire **`"FIBC"` v1** et la notation scientifique **`sci` / `--exp` en $O(1)$**, étendus côté `FibCPUGPU/internal/fibc` par les formats de streaming **`"FIBS"` v1** et **`"FIBM"` v1**.

| Approche | Représentation arithmétique en mémoire | Sortie binaire & scientifique `O(1)` |
|---|---|---|
| **`FibCPU/` (FibCalc)** | `*math/big.Int` + hybride Fermat (`<= 192M` mots) / NTT 3×64b `5-smooth` (`> 192M` mots, Garner 192b, `0 unsafe`) ; `*gmp.Int` (`-tags gmp`) ; `uint64` pur $n \le 93$. | **`internal/fibc`** (`256 KiB` `4×`, `-format bin`, `-list`, `-range`) + **`internal/bigfft/scientific.go`** (`sciFloat` `O(1)`, `P ∈ [1, 34]`, *half-to-even*, zéro base 10). |
| **`FibPolyglotte/` (Fib)** | **Go/Rust** : `math/big` / `num-bigint` + NTT binaire `2^32` (2×64b). **TS** : V8 `bigint` + NTT `2^26` (3×32b). **Python** : 100 % `int` natif Karatsuba (`ADR-0006`). | **`--format bin`** (`"FIBC"` v1, 2 tampons roulants `O(N)` RAM pour `--list <= 100 000`) + **`--exp`** `O(1)` (entiers purs, zéro `float64`) + **`--format none`**. |
| **`FibGPU/`** | **`cpu-flint`** : `mp_ptr`/`mp_size_t` 64 bits (`flint_mpn_sqr`). **`cuda-cufft`** : coefficients signés FP64. **`cuda-ntt`** : mots 48 bits en double NTT 64 bits ($p_1, p_2$) + CRT `uint128`. | **`internal/fibc`** (`"FIBC"` v1 mono- et multi-trames streaming, `--zstd` RFC 8878 + xxHash64, `sci` `O(1)` avec `Seek`). |
| **`FibCPUGPU/`** | **`C2`/`C3`** : limbes `uint64` base $2^{64}$, NTT **3×64 bits** ($p_1, p_2, p_3$) + Garner 192 bits + `"spill-odirect"`. **`C5`** : `Q64.64`/`Q116.76` + `__noinline__ tiebreak_bf512`. | Feuille pure **`FibCPUGPU/internal/fibc`** (`doc.go`, `fibc.go`, `fibs.go`, `fibm.go`, `sci.go`, `zstd.go`) : `"FIBC"` v1 + Möller–Granlund, **`"FIBS"` v1**, **`"FIBM"` v1**, `sci` `O(1)` (`u128` + fenêtres `128/256/512` bits sur tables `2 048` bits), `zstd` subprocess sans shell. |
| **`tests/` (Consolidé)** | Parseur/validateur streaming `O(1)` RAM (`tests/fibc`) sans matérialisation des ~868 Mo de `F(10B)`. | Calcule à la volée `bitlen`, `SHA-256` et 8 résidus premiers sur le flux `"FIBC"` v1 de chaque cible. |

##### Spécifications binaires canoniques : `"FIBC"` v1, `"FIBS"` v1, `"FIBM"` v1, `sci` `O(1)` et `zstd`

###### 1. `"FIBC"` v1 (partagé par les 4 laboratoires et `tests/`)

Implémenté de manière identique dans `FibCPU/internal/fibc`, `FibPolyglotte/` (4 langages), [`FibGPU/internal/fibc/format.go`](../FibGPU/internal/fibc/format.go), [`FibCPUGPU/internal/fibc/fibc.go`](../FibCPUGPU/internal/fibc/fibc.go), [`FibCPUGPU/engines/common/fibc_io.hpp`](../FibCPUGPU/engines/common/fibc_io.hpp) et `tests/fibc` :

| Décalage (octets) | Taille | Champ | Type / encodage | Règle normative et validation |
|---:|---:|---|---|---|
| `0..3` | `4` | `magic` | ASCII fixe `"FIBC"` (`46 49 42 43`) | Rejet immédiat (`ErrInvalidFormat`, code `3`) sur tout autre en-tête. |
| `4..7` | `4` | `version` | `uint32_le` | Doit valoir exactement `1` (`01 00 00 00`). |
| `8..15` | `8` | `n` | `uint64_le` | Indice exact de $F(n)$. |
| `16..23` | `8` | `bitlen` | `uint64_le` | Nombre exact de bits significatifs de $F(n)$. Invariant strict : **`bitlen == 0` si et seulement si `n == 0`**. |
| `24 .. 24+8L-1` | `8 × L` | `limbs[0..L-1]` | $L$ mots `uint64_le` (LSW-first) | $L = 0$ si `bitlen == 0`, sinon $L = \lfloor(\text{bitlen}-1)/64\rfloor + 1$. Limbe de tête non nul : `64*(L-1) + bits.Len64(topLimb) == bitlen`. |

- **Streaming & Möller–Granlund (`FibCPUGPU/internal/fibc/fibc.go`)** : les listes concatènent directement des trames `"FIBC"` v1 sans séparateur. `fibcFrameState` réutilise le hasher SHA-256, les tampons (`32 768` limbes) et les réducteurs modulaires 64 bits de **Möller–Granlund** (`rem128Preinv`, zéro `DIVQ`/limbe) ; `WriteFIBCFrame` (`streamBigWords` 32/64b) écrit par tampon `32 Kio` ; `ReadTopWindow` lit les `<= 8` limbes de tête en `Seek` $O(1)$ (`120,4 ns/op`). Débit validé : **`3 832,59 Mo/s`** (`NilPrimes`) et `234,52 Mo/s` (`With8Primes`).

###### 2. `"FIBS"` v1 (`GM-STREAM-05`, [`FibCPUGPU/internal/fibc/fibs.go`](../FibCPUGPU/internal/fibc/fibs.go))

| Décalage (octets) | Taille | Champ | Type / encodage | Règle normative vérifiée (`ValidateFIBS`) |
|---:|---:|---|---|---|
| `0..3` | `4` | `magic` | ASCII fixe `"FIBS"` | Rejet immédiat si différent (`ErrInvalidFormat`). |
| `4..5` | `2` | `version` | `uint16_le` | Doit valoir `1`. |
| `6` | `1` | `precision` | `uint8` | `P ∈ [1, 34]`. |
| `7` | `1` | `flags` | `uint8` | Requis `0x06` (`0x02` pied SHA-256 \| `0x04` blocs delta) ; bit `0x01` (`u128`) obligatoire ssi `P >= 19`. |
| `8..23` | `16` | `start`, `end` | `2 × uint64_le` | Plage inclusive `start <= end`, sans débordement `[0..MaxUint64]`. |
| `24..25` | `2` | `mantissa_bytes`, `block_terms` | `2 × uint8` | `mantissa_bytes = 8` (`P <= 18`) ou `16` (`P >= 19`) ; `block_terms = 64`. |
| `26..31` | `6` | `start_exp10` | `uint48_le` | `< 2^40`, nul ssi `start <= 6`. |
| `32 .. fin-33` | variable | Blocs de `64` termes | `uint64_le delta_exp10_mask` + mantisses LE | Lus par lots de `128` blocs (`fibsBatchBlocks`) : bit 0 bloc 0 nul, bits inutilisés nuls, cumul `exp10 < 2^40`, mantisses dans $[10^{P-1}, 10^P - 1]$ (`q_0 == 0`). Débit : **`3 285,76 Mo/s`** (`P=7`) / **`3 100,94 Mo/s`** (`P=34`). |
| `fin-32 .. fin-1` | `32` | `sha256_footer` | `32` octets bruts | Doit égaler `SHA-256(en-tête ‖ blocs)`, zéro octet parasite. |

###### 3. `"FIBM"` v1 (`GM-STREAM-06`, [`FibCPUGPU/internal/fibc/fibm.go`](../FibCPUGPU/internal/fibc/fibm.go))

| Décalage (octets) | Taille | Champ | Type / encodage | Règle normative vérifiée (`ValidateFIBM`) |
|---:|---:|---|---|---|
| `0..3` | `4` | `magic` | ASCII fixe `"FIBM"` | Rejet immédiat si différent (`ErrInvalidFormat`). |
| `4..5` | `2` | `version` | `uint16_le` | Doit valoir `1`. |
| `6..7` | `2` | `word_bytes`, `modulus_id` | `2 × uint8` | Bijection stricte `word_bytes ∈ {4, 8}` ↔ `(modulus_id ∈ [0..4], modulus_value)` : `0` custom (`>= 2`), `1` `2^64` (`0`, `8 o`), `2` `10^9+7` (`4 o`), `3` `2^61-1` (`8 o`), `4` `crt2x32` (`(10^9+7 << 32) \| 998244353`, `8 o`). |
| `8..23` | `16` | `start`, `end` | `2 × uint64_le` | Plage inclusive `start <= end`, sans débordement `uint64`. |
| `24..31` | `8` | `modulus_value` | `uint64_le` | Conforme à la bijection ci-dessus. |
| `32 .. fin-33` | `count × word_bytes` | Résidus LE | Lots de `8 192` mots | Chemin rapide $O(1)$ (`fibmCheckNone`) pour `2^64` et `2^32` (**`3 620,76 Mo/s`**) ; bornes `< M` (`3 127,84 Mo/s` `10^9+7`) ou paires 32 bits `< 998 244 353` / `< 10^9+7` (`3 048,66 Mo/s` `crt2x32`). |
| `fin-32 .. fin-1` | `32` | `sha256_footer` | `32` octets bruts | Doit égaler `SHA-256(en-tête ‖ résidus)`, zéro octet parasite. |

###### 4. Notation scientifique `O(1)` (`sci.go`) et compression `zstd` sans shell (`zstd.go`)

- **Notation scientifique `O(1)` (`sci` / `--exp`)** : `"0"` pour $F(0)$, sinon `<d>.<P-1 chiffres>e+<exp>` (`<d>e+<exp>` si $P = 1$), $P \in [1, 34]$ (défaut `7`), exposant `>= 2` chiffres, arrondi IEEE *half-to-even* avec report `9.999… → 1.000…e+(e+1)`, sans `float64` ni base 10. Dans [`FibCPUGPU/internal/fibc/sci.go`](../FibCPUGPU/internal/fibc/sci.go) : chemin exact `u128` (`<= 128` bits, `34,10 ns` sur `F(94)`), puis fenêtrage dirigé `128 / 256 / 512` bits (`buildWindowBounds` + `strictUpper` + `sciFloatMulSmall`) sur tables `pow10Table2J`/`invPow10Table2J` certifiées exactes à **`2 048` bits** (`TestPow10Tables2048BitExact`), formatant `F(100B)` en **`3,41 µs`** (`P=7`, `1 alloc`) / `3,62 µs` (`P=34`).
- **Encapsulation `--zstd`** : cadre RFC 8878 (`28 B5 2F FD`). `FibGPU` impose xxHash64 (`ZSTD_c_checksumFlag = 1`, décompression `zstd -dc` / repli `fib_flint`). [`FibCPUGPU/internal/fibc/zstd.go`](../FibCPUGPU/internal/fibc/zstd.go) détecte le préfixe via un `prefixReader` 4 octets (`runWithAutoZstd`, `AnalyzeAutoWithHeaderCheck`, `ValidateFIBCStreamAuto`), lance directement `zstd -dc` / `zstd -1 -T0` sans `libzstd` ni shell, bascule sous Windows sur `wsl.exe -e /usr/bin/env ... zstd` avec un cache `HOME` WSL borné (`16`), borne `stderr` à `64 Kio` et applique une priorité d'erreur sûre `EPIPE` dans `ZstdStreamWriter.Close()`.

##### Jeux d'oracles immuables et vecteurs versionnés

1. **`FibCPU` — [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json)** : **26 paires** jusqu'à $N = 200\,000$, générées par [`FibCPU/cmd/generate-golden/main.go`](../FibCPU/cmd/generate-golden/main.go), également lues par `FibGPU/scripts/check-wsl.sh` et `tests/conformance`.
2. **`FibPolyglotte` — [`FibPolyglotte/contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc)** : **2 001 trames `"FIBC"` v1** (`F(0)..F(2000)`, **`229 464` octets**), générées en binaire pur par Binet `math.isqrt` et auto-vérifiées par `ORA-01`–`ORA-06`.
3. **`FibGPU` & `FibCPUGPU` — [`FibGPU/contracts/vectors.json`](../FibGPU/contracts/vectors.json) & [`FibCPUGPU/contracts/`](../FibCPUGPU/contracts/)** : **6 vecteurs binaires dorés** (`fib_{0,1,2,10,93,94}.fibc`) vérifiés par `GoldenVectorsAligned` dans `FibGPU` et `FibCPUGPU` (alignement bit-à-bit sans `vectors.json` dans `FibCPUGPU`), couvrant la frontière `n = 93` (64 bits) → `n = 94` (65 bits) :

| Fichier doré | `n` | `bitlen` | `num_limbs` | `byte_len` | `sci` (`P = 7`) | Préfixe `sha256` vérifié |
|---|---:|---:|---:|---:|---|---|
| `fib_0.fibc` | `0` | `0` | `0` | `24` | `0` | `67b6ceb9a5c95142…` |
| `fib_1.fibc` | `1` | `1` | `1` | `32` | `1.000000e+00` | `ecf68c7458b1ee81…` |
| `fib_2.fibc` | `2` | `1` | `1` | `32` | `1.000000e+00` | `04430251295ec069…` |
| `fib_10.fibc` | `10` | `6` | `1` | `32` | `5.500000e+01` | `f79e25801337ebbd…` |
| `fib_93.fibc` | `93` | `64` | `1` | `32` | `1.220016e+19` | `09d4cd1a9ef5b7c8…` |
| `fib_94.fibc` | `94` | `65` | `2` | `40` | `1.974027e+19` | `4ceedd994c273333…` |

##### Persistance locale, `"spill-odirect"` et atomicité

- **Profils de calibration JSON** : [`~/.fibcalc_calibration.json`](../FibCPU/internal/calibration/profile.go) (`ProfileVersion = 5`, TTL `168h`, `0600`) côté `FibCPU` ; `~/.fibcpugpu_calibration.json` (protocole ABBA 3 tours, TTL `7 j`, écriture atomique `.tmp` + `fsync` + `Rename`) côté `FibCPUGPU`.
- **Débordement `"spill-odirect"` (`FibCPUGPU`)** : pour `100B` sous `< 33 Gio` RAM, [`odirect_spill.hpp`](../FibCPUGPU/engines/common/odirect_spill.hpp) évince les tampons de travail via `O_DIRECT` + `posix_fallocate` (`VmHWM = 20,74 Gio <= 21,0 Gio`, `Δ Cached = -0,230 MiB`), nettoyé systématiquement sur sortie normale, faute ou signal (`FM-18`/`FM-19`).
- **Atomicité post-preuve** : renommage atomique post-`PROOF` (`FibGPU`), post-`DONE` (`FibCPUGPU` `atomic_commit.go`, `os.Rename` + `fsync(dir)`) et `-o` (`FibCPU`) ; paire `.json` + `.md` (`FIB_REPORT_PATH`) côté `tests/`.
- **Persistance locale Web Cockpit (`cockpit/internal/store/`)** : `JSONLStore` (`.bak`) ou `SQLite` WAL + migration idempotente, identifiants `UUIDv7`, et `docsapi/store.go` (`os.Root`).

---

#### 3.4.4 Architecture d'intégration (*Integration architecture*)

L'intégration repose sur des **interfaces locales inter-processus** (`stdin`/`stdout`/`stderr`, CLI, fichiers plats, pont `wsl -e`), sur l'**API locale HTTP/SSE** du Web Cockpit (`127.0.0.1:8765`, `47` REST + `2` SSE = `52` HTTP, `fibonacci:theme-sync`) et sur un **tunnel SSH non-PTY** opt-in vers Google Colab (`FibGPU` & `FibCPUGPU J5`).

##### Protocoles JSONL v2 (`FibGPU`) et IPC JSONL v3 (`FibCPUGPU`) *commit-then-challenge* (`< 2 Ko`)

1. **`FibGPU` — `protocol_version = 2`** ([`FibGPU/internal/protocol/messages.go`](../FibGPU/internal/protocol/messages.go), plafond `2 048` octets/ligne, `DisallowUnknownFields()`) :

| # | Message & sens | Champs JSON v2 vérifiés | Rôle protocolaire |
|---:|---|---|---|
| **1** | `COMMIT` *(worker → orch.)* | `type`, `protocol_version: 2`, `engine`, `n`, `bitlen`, `num_limbs`, `sha256`, **`sci`** (`O(1)`), `compute_ms`, `max_roe`. | Émis avant lecture `stdin` ; prévalidé contre Binet `ExpectedSci` et `FibCPU -format bin -q` (`N <= 10^8`). |
| **2** | `CHALLENGE` *(orch. → worker)* | `type`, `protocol_version: 2`, `primes` (`8` premiers distincts dans $[2^{62}, 2^{63})$ hors `36 FORBIDDEN_PRIMES`). | Vérifiés par Miller–Rabin 7 bases côté worker. |
| **3** | `PROOF` *(worker → orch.)* | `type`, `protocol_version: 2`, `fn_mod_p[8]`, `fnm1_mod_p[8]`, `cassini_ok`, `doubling_ok`, `verify_ms`. | Réduction non tautologique validée contre `FastDoublingModPairUint64`. |

   La sous-commande `fibgpu list` emploie `LIST_RESULT` sur worker persistant ; l'export Colab utilise le streaming SSH brut + `rm -f` sous `context.WithoutCancel`.

2. **`FibCPUGPU` — IPC JSONL `protocol_version = 3`** ([`FibCPUGPU/internal/protocol/messages.go`](../FibCPUGPU/internal/protocol/messages.go), plafond `2 048` octets/ligne) :

| # | Message & sens | Taille mesurée (`100B`) | Champs clés & rôle protocolaire |
|---:|---|---:|---|
| **1** | `INIT` *(worker → orch.)* | `111 o` | `mode ∈ {calc, dag-list, range, stride, stream}`, `engine`, `item_count`, `plan_sha256`, `targets` ou `[start..end, step]`. |
| **2** | `COMMIT_ITEM` *(worker → orch.)* | `271 o` | Par jalon `item_index` : `n`, `bitlen`, `num_limbs`, `step_op`, `sha256`, `sci`, `compute_ms`. |
| **3** | `CHALLENGE_ITEM` *(orch. → worker)* | `< 256 o` | `8` premiers de `63` bits tirés hors **`39` `FORBIDDEN_PRIMES`** (`36` `FibGPU` + $p_2$ + $p_3$ + $10^9 + 7$). |
| **4** | `PROOF_ITEM` *(worker → orch.)* | `514 o` | `fn_mod_p[8]`, `fnm1_mod_p[8]`, `cassini_ok`, `step_check_ok`, **`tail_zero_ok`** (sentinelle GPU `k_check_tail_zero`), `verify_ms`. |
| **5** | `DONE` *(worker → orch.)* | `111 o` | `items_verified`, `total_compute_ms`, `total_verify_ms`, métriques `range`/`stride`/`stream`, digest 3-hash `{xor64, sum64, indexed_mix_xor64}`, `fallback_bf512_count`. |

   - **Mode A vs Mode B (`--ipc-out`)** : lorsque le worker écrit un flux binaire brut sur `stdout` (`--format bin|sci-bin|mod`), le canal IPC est isolé dans un descripteur/fichier dédié `--ipc-out` afin de préserver la pureté octet à octet du flux binaire.

##### Contrats CLI, suite consolidée `tests/` et codes de sortie

- **`FibPolyglotte/` ([`contracts/cli.test.ts`](../FibPolyglotte/contracts/cli.test.ts))** : **549 tests** (`6` `ORA` + `15` `HAR` + `4 × 132` CLI) + boucle différentielle (`HAR-6`) + `echelle.ts`.
- **`FibGPU/` ([`contracts/feature_map.md`](../FibGPU/contracts/feature_map.md))** : **28/28 scénarios `FM-01`–`FM-28`** sur binaire compilé, JSON `schema_version = 2`.
- **`FibCPUGPU/` ([`contracts/feature_map.md`](../FibCPUGPU/contracts/feature_map.md))** : **32/32 scénarios `FM-01`–`FM-32`** sur binaire compilé (`NoGoRunInContracts`), JSON `schema_version = 1`, tolérance `2>&-` et nettoyage `EPIPE`.
- **`tests/` ([`tests/README.md`](../tests/README.md))** : intègre en boîte noire les **13 cibles** + `fibgpu verify` et `fibcpugpu verify`, normalisant les drapeaux et les codes de sortie divergents :

| Code | `FibCPU/` (`apperrors/errors.go`) | `FibPolyglotte/` (`CONTEXT.md`) | `FibGPU/` (`cli/exitcodes.go`) | `FibCPUGPU/` (`cli/args.go`) | Harmonisation inter-projets |
|---:|---|---|---|---|---|
| **`0`** | `ExitSuccess` | Succès | `ExitOK` | `ExitOK` | **Commun** aux 4 approches |
| **`1`** | `ExitErrorGeneric` / I/O | Hors contrat (I/O Go) | *Non utilisé* | *Non utilisé* | Spécifique `FibCPU` |
| **`2`** | **`ExitErrorTimeout`** | **Erreur d'usage / borne** | **`ExitUsage`** (`0 CU`) | **`ExitUsage`** (`0 CU`) | **Divergence** (`timeout` vs `usage`) |
| **`3`** | `ExitErrorMismatch` (`-algo all`) | Discordance (`--algo all`) | `ExitVerifyFailed` (FIBC/preuve/`maxROE`) | `ExitVerifyFailed` (FIBC/FIBS/FIBM/`tail_zero`) | **Commun** (échec d'exactitude / vérif) |
| **`4`** | `ExitErrorConfig` (flags/RAM) | *Non utilisé* | `ExitInfra` (binaire/RAM-VRAM/FP64/Colab) | `ExitInfra` (binaire/RAM/VRAM/disque/`FAT32`/`EPIPE`) | **Divergence** (`config` vs `infra/ressources`) |
| **`5`** | *Non utilisé* | *Non utilisé* | **`ExitTimeoutOrCanceled`** | **`ExitTimeoutOrCanceled`** (`--timeout`/signal) | Commun `FibGPU` / `FibCPUGPU` |
| **`130`** | **`ExitErrorCanceled`** (`SIGINT`/`SIGTERM`) | *Hors contrat* | *Non utilisé* (`5`) | *Non utilisé* (`5`) | **Divergence** (`130` vs `5` sur signaux OS) |

##### Ponts oracles binaires, API Web Cockpit et ponts externes (`zstd` & Colab)

- **Ponts binaires `FibGPU`/`FibCPUGPU` → `FibCPU`** : invocation locale de `../FibCPU/fibcalc(.exe) -n <N> -algo fast -format bin -q` (parité SHA-256 `"FIBC"` v1 directe jusqu'à $N \le 10^8$, désactivable par `--no-fibcpu`), sous garde `MonorepoIsolation`.
- **API locale Web Cockpit (`cockpit/internal/api/`)** : expose **52 routes HTTP** sur `127.0.0.1:8765` — **47 routes REST + 2 flux SSE** sous `/api/v1/*` (incluant les `5` routes `/api/v1/fibcpugpu/{doctor,range,stride,stream,calibrate}`, `GET /api/v1/benchmarks*`, `/api/v1/jobs/{id}/events`, `/api/v1/telemetry/stream`), `2` routes `/architecture-docs*` et `1` SPA `GET /`. Les flux SSE publient **16 types d'événements** avec tickets éphémères `30 s` ; les erreurs structurées mappent **22 `ErrorCode`** vers **16 `ErrorActionID`** ; `ArchitectureView` ↔ Atlas emploie **`fibonacci:theme-sync` v1**.
- **Ponts externes (`zstd` & Google Colab)** : `FibGPU` délègue `.fibc.zst` à `zstd -dc` (repli `fib_flint`), tandis que [`FibCPUGPU/internal/fibc/zstd.go`](../FibCPUGPU/internal/fibc/zstd.go) pilote `zstd -dc` et `zstd -1 -T0` par `os/exec` direct sans `libzstd` avec repli Windows `wsl.exe -e /usr/bin/env ... zstd` et cache `HOME` borné (`16`). Les passerelles Colab (`google-colab-cli 0.8.1`, `--auth=adc`) couvrent `FibGPU` (`classifyExitZeroStderrAuth`, `wslpath -u`, `colab-mcp v1.0.1`) et `FibCPUGPU J5` (`--target colab|hybrid`, `ClusterGuard`, `remote-build -arch=native`, *pull-queue* 4 piliers).

---

#### 3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)

##### Topologies cibles, conteneurisation et exclusion TPU

| Composant | Systèmes d'exploitation et matériel vérifiés | Conteneurisation & isolation runtime |
|---|---|---|
| **`FibCPU/`** | Windows 11, Linux, macOS, WSL2 (`go 1.26.1+` / `1.27.4`), `-tags gmp`, `-tags purego` (32 bits hors CI ; WASI exclu). | [`FibCPU/Dockerfile`](../FibCPU/Dockerfile) 2 étapes (`golang:1.26-bookworm` → `distroless/base-debian12` épinglés par digest OCI multi-arch, `USER nonroot:nonroot`, `LICENSE` + `NOTICE`) ; [`.devcontainer`](../FibCPU/.devcontainer/devcontainer.json). |
| **`FibPolyglotte/`** | Windows 11 (`go1.27.4`, `rustc 1.99.1` GNU, `node v26.14.0`, `Python 3.14.10`) et Linux. | Processus compilés/isolés via `contracts/lancement.ts` (`.build/fib.exe`, `rust/target/release/fib.exe` LTO, `.build/ts/cli.js`, `python -I -S`). |
| **`FibGPU/`** | Orchestrateur Go : Windows 11 PS 5.1, Linux, WSL2 (`0 CU`). Natifs : WSL2 Ubuntu 24.04 AVX2 + NVIDIA CUDA `13.0` (`sm_75..sm_120` + `compute_90`, `--cudart static`). Cloud : Colab opt-in (`A100`/`L4`/`T4` ; **TPU exclus**). | Binaire autonome Go + `build/fib_flint` (statique `-fPIC` GMP/MPFR/FLINT) + `build/fib_cuda`. |
| **`FibCPUGPU/`** | Orchestrateur Go & CPU `C2`/`C5` : Windows 11 PS 5.1 + Linux/WSL2 (`0 CU`). CUDA `C3`/`C4`/`C5`/`C(0)` : WSL2 Ubuntu `24.04.5` + CUDA `13.0` (`sm_75..sm_120` + `compute_90`). Cloud : Colab opt-in 4 piliers (`cpu`, `t4`, `l4` validés ; **TPU exclus**). | Binaire Go `0-dep` + `fibcpugpu-cpu(.exe)` (statique, `0` `zmm`) + `fibcpugpu-cuda` (`--cudart static`, `0` GMP/Zstd/cuFFT). |
| **`tests/`** | Windows 11 PS 5.1/7+ (`scripts/test-consolidated.ps1` + pont `wsl -e`) et Linux/WSL2 (`scripts/test-consolidated.sh`). | Module Go autonome (`0` dép. tierce, `0 CU`), streaming `O(1)` RAM, `t.Skip` gracieux si WSL2/CUDA indisponible. |
| **`cockpit/` & `architecture/atlas/`** | Windows 11 PS 5.1/7+ (`scripts/cockpit.ps1`) et Linux/WSL2 (`scripts/cockpit.sh`), navigateur moderne (Baseline Widely Available, hors ligne strict). | Binaire Go unique (`cockpit/build/cockpit[.exe]`) embarquant la SPA (`-tags embed_ui`), écoute exclusive `127.0.0.1:8765`, `FileStore os.Root` sur `architecture/atlas/`, `0` requête externe. |

##### Dimensionnement RAM / VRAM et gardes matérielles

| Composant | Formule / plafond vérifié | Comportement en dépassement |
|---|---|---|
| **`FibCPU` — `EstimateMemoryUsage(n)`** | Modèle par morceaux `ADR-0016`/`ADR-0017` (genou `nttBudgetKneeBytes = 868 MiB`, pente marginale `3×` au-dessus) : `~24,9 Mo` ($10^6$), `~159 Mo` ($10^7$), `~1,3 Go` ($10^8$), `~2,7 Go` ($10^9$), **`15,81 GiB` ($10^{10}$)**, **`26,10 GiB` ($5\cdot 10^{10}$)**, **`38,22 GiB` ($10^{11}$)**. Plafond `2^48` octets. | Refus pré-calcul si `--memory-limit` ou `2^48` dépassé (`exit 4`) ; `0 < limite < 48 GiB` active automatiquement le mode NTT **Compact** (`<= 31,4 Gio` à `100B`). |
| **`FibGPU` — `cpu-flint`** | $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$, auto-threads `<= 8` avec bascule `T = 7`. | Sortie propre avant allocation (`exit 4`). |
| **`FibGPU` — `cuda-cufft`** | VRAM $\min(92\% \text{ libre}, \text{libre} - 1\text{ GiB})$, `FP32/FP64 <= 8` (sauf `--allow-slow-fp64`), `maxROE < 0,40`. | `exit 4` vérifié en direct à `10B` sur RTX 5080 16 Gio (`19,56 Go > 15,78 Go`). |
| **`FibGPU` — `cuda-ntt`** | 2 tampons VRAM *in-place* + staging hôte pinné fixe `16 MiB`. Capacité : `10B` vérifié (`141,1 MiB` RAM hôte) ; cible $3 \cdot 2^{30}$ (`~80,76 Go` VRAM sur `G4` 96 Go). | Rejet propre `exit 4` si VRAM insuffisante. |
| **`FibCPUGPU` — RAM `O_DIRECT`/`MADV_HUGEPAGE`, VRAM `C(0-compact)`–`C(iii)` & disque** | `SelectRAMPolicy` étendu `> 100B` (`FIBCPUGPU_MAX_RAM_MIB` pour `FM-18`) : `>= 33 Gio` → `"ram"` (`28,78 Gio` avec `Pipeline3Stage` `cap_words = 2·L+8` + `MADV_HUGEPAGE`), `[23, 33)` ou `--spill on` → **`"spill-odirect"`** (`VmHWM = 20,74 Gio <= 21,0 Gio`, `Δ Cached <= 32 MiB`), `< 23 Gio` → `exit 4`. VRAM `V_budget = min(0,92·free, free - 1,0 Gio)` sur **`7` sous-paliers** (`C(0-compact)` `0→25B` 100 % VRAM, **`C(i)` prioritaire devant `C(ii-b)`**, `C(iii)` Bailey `blk_w_` à `N_fft=2^32` `<= 2,20 GiB`). Disque : cap `10 Go` sans `--force-large`, `R_safe = max(10 %, 4 Gio)`, rejet `FAT32`/`G:`. | Rejet pré-vol `< 50 ms` (`exit 4` avec jetons `mem_available_bytes=`, `disk_required_bytes=`, `max_supported_n=`) ; `0` fichier résiduel. |

##### Vue d'ensemble des plages d'échelle et mesures vérifiées

<!-- SVG:perf-overview -->
```mermaid
flowchart LR
    R1["Régime 1 : N <= 10M\n13 cibles vérifiées (0 CU)\npoly:go 10,5 ms (1M) · fibcpu 27,7 ms (10M)"]
    R2["Régime 2 : 100M .. 10B\nCPU Go/AVX2 & GPU CUDA\nFibCPUGPU C(0) : 346 ms (1B) · 1,09 s (10B) · FibCPU 8,13 s (10B)"]
    R3["Régime 3 : 50B .. 100B local 0 CU (parité SHA-256 64/64)\nFibCPUGPU Piste 2 : 50B 8,24 s · 100B 18,55 s Win / 18,78 s WSL2\nFibCPU ADR-0017 (Go pur) : 50B 58,4 s · 100B 1m 59,8 s / 28,3 Gio Compact"]
    R1 --> R2 --> R3
```

###### 1. Parité SHA-256 `64/64` et temps mesurés en direct sur le même hôte (`2026-12-15` Piste C / Piste 2 & `tests/`, `0 CU`)

**Station de mesure unique** : Windows 11 + WSL2 Ubuntu `24.04.5`, Intel Core Ultra 9 275HX (24C/24T, 63,38 Gio DDR5, WSL2 `52G` RAM / `0` swap), RTX 5080 Laptop 16 Gio (`sm_120`), flux binaire canonique `"FIBC"` v1 complet :

| Échelle | $N$ | `bitlen` | `SHA-256[:12]` | `sci` (`P = 7`) | Cibles vérifiées & temps mesurés |
|---|---:|---:|---|---|---|
| **`1M`** | `1 000 000` | `694 241` | `465629b3b1ae` | `1.953282e+208987` | `poly:go` **10,5 ms** · `poly:rust` 11,0 ms · `fibcpu:fast` 14,4 ms · `poly:py` 40,8 ms · `poly:ts` 43,5 ms · `cpu-flint` 129,5 ms · `fibcpugpu:cuda` 320,8 ms (`11,3` compute) · `cuda-ntt` 360,8 ms |
| **`10M`** | `10 000 000` | `6 942 418` | `eecaad085086` | `1.129834e+2089876` | `fibcpu:fast` **27,7 ms** · `poly:go` 37,5 ms · `poly:rust` 41,4 ms · `cpu-flint` 115,4 ms · `fibcpugpu:cuda` 255,3 ms (`12,9` compute) · `cuda-ntt` 323,8 ms · `poly:ts` 610,4 ms · `poly:py` 732,8 ms |
| **`100M`** | `100 000 000` | `69 424 191` | `db66424f296e` | `4.737103e+20898763` | `fibcpu:fast` **69 ms** calc / **111 ms** Win (`81 ms` / `110 ms` WSL2) · `cpu-flint` 174,1 ms · `poly:go` 266,6 ms · `fibcpugpu:cuda` 284,5 ms (`19,3` compute) · `poly:rust` 293,0 ms · `cuda-ntt` 350,7 ms · `fibcpugpu:cpu` 612,0 ms Win / 866,5 ms WSL2 |
| **`1B`** | `1 000 000 000` | `694 241 913` | `c084099bdc04` | `7.952318e+208987639` | **`fibcpugpu:cuda`** **`345,5 ms`** WSL2 (`61,6 ms` compute, `bin 529 ms`, `0,15 Gio`) · `cuda-ntt` 476,9 ms · `cuda-cufft` 625,5 ms · `cpu-flint` 756,6 ms · **`fibcpu:fast`** **`718 ms`** calc / `771 ms` Win (`836 ms` WSL2, `bin 939 ms`) · `poly:rust` 1,94 s · `poly:go` 2,23 s · `fibcpugpu:cpu` 4,00 s Win |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `725499faec5b` | `1.413521e+2089876402` | **`fibcpugpu:cuda`** **`1,092 s`** WSL2 (**`506,1 ms`** compute, `0,15 Gio`, `4,76×`) / `1,331 s` Win · `cuda-ntt` 1,430 s · **`fibcpu:fast`** **`8,130 s`** calc Win / `8,781 s` WSL2 (`bin 9,97 s`, `gc=0`) · `cpu-flint` 9,38 s · `poly:rust` 19,23 s · `poly:go` 21,93 s · `fibcpugpu:cpu` 35,61 s Win |
| **`50B`** | `50 000 000 000` | `34 712 095 681` | `684aaf382834` | `1.410755e+10449382012` | **`fibcpugpu:cuda`** **`8,243 s`** WSL2 (`6,306 s` compute, `C(i)-2buf`, `16,66 Gio`, `2,99×`) / `8,295 s` Win · **`fibcpu:fast`** **`58,36 s`** wall WSL2 (`23,27 Gio`) / `62,78 s` Win (`20,22 Gio`) ; Compact `36G` : `1m 13,65 s` (`15,77 Gio`) |
| **`100B`** | `100 000 000 000` | `69 424 191 362` | `a958718e6c54` | `4.450291e+20898764024` | **`fibcpugpu:cuda`** **`18,549 s`** Win (`14,820 s` compute, `3,41×`) / **`18,777 s`** JSON wall WSL2 (`17,71 s` time, `15,291 s` compute, `C(i)`, `28,78 Gio`, `3,56×`) ; `--spill on` : `38,28 s` (`20,74 Gio`) · **`fibcpu:fast`** **`1m 59,78 s`** Direct (`40,39 Gio`) / **`2m 35,72 s`** Compact `44G` (`28,32 Gio`) WSL2 et `2m 13,40 s` calc Win (`40,41 Gio`) |

###### 2. Compléments `compute_ms`, streaming `0..100B`, `internal/fibc` et campagnes Colab

- **`FibCPU` (`ADR-0017`, 24C/24T, `0` swap)** : `win` `100M` `69 ms`, `1B` `718 ms`, `10B` **`8,130 s`** (`9,81 Gio`, `gc=0`), `50B` `1m 02,65 s`, **`100B` `2m 13,40 s` (`40,41 Gio`)** ; `wsl` `10B` **`8,781 s`** (`bin 9,97 s`), `50B` `58,36 s` wall Direct / `1m 13,65 s` Compact `36G`, **`100B` `1m 59,78 s` wall Direct (`40,39 Gio`, `2129 %` CPU) / `2m 35,72 s` Compact `44G` (`28,32 Gio`)**.
- **`FibPolyglotte` (`ADR-0006`, `--list 10000`)** : Go `8,4×`, Rust `29,6×`, TS `1,35×`, Python `25,1×`.
- **`FibGPU` local & Colab (`2,53 CU`, `0` orphelin)** : local `cuda-ntt` `10B` **`962,82 ms`** compute (`141,1 MiB` RAM) ; Colab `10B` `A100 cuda-cufft` **`780,55 ms`**, `A100 cuda-ntt` `944,78 ms`, `L4` `1 922,67 ms`, `T4` `3 218,65 ms` ; `G4`/`H100` indisponibles (`0,00 CU`).
- **`FibCPUGPU` local (`0 CU`, Piste 2 & `J1`–`J3`) & `internal/fibc`** :
  - `Milestone DAG` (`{1B, 10B, 50B, 100B}`) : **`19,888 s`** mur Windows (`compute 17,775 s`, `verify 1,761 s`, `-30,96 %` vs `4×calc`, **`3,17×` plus rapide** vs `63,00 s`) et `24,493 s` WSL2 (`36,87 Gio`, `29` nœuds, `dag_savings = 35,1 %`, `milestones.fibc = 13,9716 Go`).
  - Streaming `0..100B` RTX 5080 : `mod 2^64` brut `22,81 ms`, GDDR7 `819,31 Go/s` (`Leapfrog Q^32`) / `778,90 Go/s` (`smem 32x33`), digest 3-hash **`372,65 ms`** (`2^64`) / **`1 442,78 ms`** (`P=7`, `bf512=0`) / **`2 635,53 ms`** (`P=34`, `bf512=0`).
  - Micro-benchmarks **`FibCPUGPU/internal/fibc`** : `FormatScientificFromTopLimbs` `34,10 ns` (`F(94)`) à `3,41 µs` (`F(100B) P=7`), `ValidateFIBCFrameLarge/NilPrimes` `3 832,59 Mo/s`, `ValidateFIBS/P7` `3 285,76 Mo/s`, `ValidateFIBM/Pow2_64` `3 620,76 Mo/s`.
- **`FibCPUGPU J5` Google Colab (opt-in, `0,19 CU <= 0,33 CU`, `0` orphelin)** : `FM-29` `F(1M)` CPU `36,74 ms` compute, `FM-31` `T4` `1B` `921,06 ms` et `10B` `9 116,37 ms` (`--remote-build -arch=native`), `FM-32` `stream 0..100M` 4 piliers `37,99 ms` compute et double certif hybride `1B` `554,96 ms` compute.

---

#### 3.4.6 Architecture de sécurité (*Security architecture*)

Bien qu'aucun service réseau externe ne soit exposé et qu'aucune donnée personnelle ne soit stockée, le monorepo inclut un serveur HTTP local (`cockpit/` sur `127.0.0.1:8765`). La sûreté mathématique, le durcissement HTTP/CSP/FS du Web Cockpit, la sécurité de la chaîne d'approvisionnement, l'isolation mémoire, la garantie `0 CU` et l'authentification cloud sont contrôlés de manière explicite et mécanisée.

##### Modèle de menace et limites de garantie (`FibGPU`, `FibCPUGPU` & `tests/`)

- **Menaces couvertes** : fautes accidentelles de calcul (arrondi FP64, retenue, bug noyau GPU/CPU, zéro-padding NTT), corruptions mémoire/disque, erreurs de transport SSH/pipe, troncature ou altération `.fibc`/`.fibc.zst`/`.fibs`/`.fibm` et dépassement involontaire de budget cloud (fuites de VM Colab).
- **Garantie quantitative** : les protocoles *commit-then-challenge* (`v2` `FibGPU`, `v3` `FibCPUGPU`) à 8 défis premiers aléatoires dans $[2^{62}, 2^{63})$ bornent $P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ jusqu'à `10B`, **$P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`** (`FibCPUGPU`), et `0` sur tout bit isolé ; la sentinelle GPU **`k_check_tail_zero`** vérifie systématiquement le zéro-padding `[2L..N-1]` (`exit 3`).
- **Hors périmètre assumé (worker byzantin)** : la certification indépendante d'un fichier exporté requiert **`fibgpu verify`** ou **`fibcpugpu verify`** (relecture locale streaming via `internal/fibc`, SHA-256, `sci` `O(1)`, 8 résidus premiers et `--parity` `FibCPU`).

##### Cryptographie, tirage des défis et intégrité des artefacts

- **Entropie et primalité** : 8 défis générés par rejet via `crypto/rand` + `big.Int.ProbablyPrime(0)` dans $[2^{62}, 2^{63})$ hors `36 FORBIDDEN_PRIMES` (`FibGPU`) ou **`39 FORBIDDEN_PRIMES`** (`FibCPUGPU/internal/oracle/primes.go` : `36` + $p_2$ + $p_3$ + $10^9 + 7$), re-vérifiés côté worker par Miller–Rabin 64 bits (7 bases).
- **Intégrité et atomicité** : SHA-256 canonique sur `"FIBC"` v1 décompressé ; pied SHA-256 `32` o obligatoire sur `"FIBS"`/`"FIBM"` v1 (`FibCPUGPU/internal/fibc`) ; xxHash64 obligatoire sur `--zstd` (`FibGPU`) ; renommage atomique post-`PROOF` (`FibGPU`), post-`DONE` (`FibCPUGPU`) et `-o` (`FibCPU`).

##### Sécurité de la chaîne d'approvisionnement (*Supply chain*)

| Contrôle | Mécanisme vérifié | Limite documentée |
|---|---|---|
| **Minimisation des dépendances** | `FibGPU`, **`FibCPUGPU`** (`ZeroThirdPartyDeps`) et **`tests/`** : **`0` dépendance Go tierce** ; `FibCPUGPU` natif : `0` lien dynamique GMP/Zstd/cuFFT. `FibPolyglotte` : `0` dép. runtime en Go/TS/Python. | `FibCPU` conserve des dépendances ciblées (Bubble Tea, `gopsutil/v4`, `gopter`, `ncw/gmp`). |
| **Vulnérabilités & SAST** | `govulncheck@v1.7.0` (`0` CVE) et `golangci-lint@v2.15.0` (`0` issue) dans `FibCPU`, `FibGPU` et **`FibCPUGPU`** ; `go vet` / `gofmt` propres sur `tests/`. | Aucun linter Python dans `FibPolyglotte` `check:py`. |
| **Épinglage `scripts/tools.env`** | Outils Go invoqués par `go run <pkg>@<version>` (`FibCPU`, `FibGPU`, `FibCPUGPU`) ; archives natives `FibGPU` vérifiées par **SHA-256**. | Mises à jour manuelles dans `tools.env`. |
| **Durcissement conteneur (`FibCPU`)** | [`FibCPU/Dockerfile`](../FibCPU/Dockerfile) : `distroless/base-debian12`, digests OCI multi-arch, `USER nonroot:nonroot`, `LICENSE` + `NOTICE`. | Pas de Dependabot/Renovate sur les digests OCI. |

##### Sûreté d'exécution, durcissement Web Cockpit, garde `0 CU` et authentification cloud

- **`go:linkname` + `-tags purego` (`FibCPU`)** : [`arith_decl.go`](../FibCPU/internal/bigfft/arith_decl.go) mitigé par [`arith_purego.go`](../FibCPU/internal/bigfft/arith_purego.go) ; séparation des paniques `ADR-0002`.
- **Gardes ressources & `12` invariants `FibCPUGPU`** : `--memory-limit` (`FibCPU`), `V_ram`/`maxROE`/`perfRatio` (`FibGPU`), **`12/12` `TestRepoInvariants`** (`FibCPUGPU` : `NoShellInjection`, `ZeroCULocalPaths`, `NoColabTPU`, `NoNeighborInternalImports`, `ZeroThirdPartyDeps`, `NoBase10Residuals`), plafond JSONL `2 048` o, garde disque $\Theta(N^2)$ / `FAT32`, `zstd` sans shell, et garde `ErrColabForbidden` (`tests/`).
- **Durcissement Web Cockpit & Atlas ([`cockpit/internal/api/security.go`](../cockpit/internal/api/security.go), [`invariants_test.go`](../cockpit/internal/invariants_test.go), [`AGENTS.md`](../AGENTS.md))** :
  - **`SEC-NET`** : écoute exclusive `127.0.0.1`, jeton aléatoire **`X-Cockpit-Token`** hors URL, tickets SSE `30 s`, validation `Origin`/`Host`, CSP différenciée (`style-src 'self'` sur `/`, `connect-src 'none'; frame-ancestors 'self'` sur `/architecture-docs/*`).
  - **`SEC-EXEC` / `SEC-FS` / `SEC-CU-01`** : **6 invariants AST** verrouillés dans `TestCockpitInvariants` (`NoShellInjection`, `PowerShell51ASCII`, `ZeroCULocalPaths`, **`NoHybridFlagOutsideColab`**, `NoNeighborInternalImports` incluant `FibCPUGPU`, `NoDirectRevisionsDelete`), confinement **`os.Root`** sur `architecture/atlas/` excluant `presentation.html`, double opt-in Colab et plafonds budgétaires.
- **Colab (`FibGPU` & `FibCPUGPU J5`)** : `--auth=adc` 4 scopes exacts, clé SSH `ed25519`, `classifyExitZeroStderrAuth` & `wslpath -u` (`FibGPU`), `SessionGuard`/`ClusterGuard` + `WallClockBreaker` + `os.OpenRoot` (`FibCPUGPU`), `colab stop-all --yes`, et exclusion permanente des TPU.

---

### 3.5 Livraison et déploiement de la solution (*Solution delivery*)

Chaque sous-projet conserve sa propre chaîne de construction et ses portes qualité locales, complétées à la racine par les lanceurs consolidés [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) / [`.sh`](../scripts/test-consolidated.sh) (`0 CU`) et les lanceurs Web Cockpit [`scripts/cockpit.ps1`](../scripts/cockpit.ps1) / [`.sh`](../scripts/cockpit.sh).

#### Chaînes de construction par composant

| Composant | Commandes de build vérifiées | Artefacts produits | Particularités de compilation |
|---|---|---|---|
| **`FibCPU/`** | `go build -trimpath -pgo=cmd/fibcalc/default.pgo -o fibcalc[.exe] ./cmd/fibcalc`<br>`make build-gmp` (`-tags gmp`)<br>`go build -tags purego ./...`<br>`docker build -t fibcalc:local .` | Binaire autonome `fibcalc(.exe)`, image Docker `distroless` multi-arch. | `-pgo=auto` consomme [`cmd/fibcalc/default.pgo`](../FibCPU/cmd/fibcalc/default.pgo) ; auto-détection Go `>= 1.26`. |
| **`FibPolyglotte/`** | Piloté par [`contracts/lancement.ts`](../FibPolyglotte/contracts/lancement.ts) : Go (`go -C go build`), Rust (`cargo build --release`), TS (`tsc -p tsconfig.build.json`), Python (`python -I -S`). | `.build/fib[.exe]`, `rust/target/release/fib[.exe]`, `.build/ts/cli.js`. | `rust/Cargo.toml` active `lto = true` et `codegen-units = 1` ; `go run` évité. |
| **`FibGPU/`** | `go build -trimpath -o build/fibgpu[.exe] ./cmd/fibgpu`<br>`bash scripts/build-flint-wsl.sh`<br>`bash scripts/build-cuda-wsl.sh` (ou `--remote-build` Colab) | `build/fibgpu[.exe]`, `build/fib_flint` (statique PIC AVX2), `build/fib_cuda` (fatbinary CUDA `13.0`). | Archives GMP/MPFR/FLINT vérifiées par SHA-256 (`tools.env`) ; fatbinary `sm_75..sm_120` + `compute_90` (`--cudart static`). |
| **`FibCPUGPU/`** | `FibCPUGPU\scripts\build-cpu.ps1` (Win)<br>`bash FibCPUGPU/scripts/build-cpu-wsl.sh`<br>`bash FibCPUGPU/scripts/build-cuda-wsl.sh` (ou `make -C engines/cuda remote-build`) | `build/fibcpugpu[.exe]`, `build/fibcpugpu-cpu[.exe]` (statique, `0` `zmm`), `build/fibcpugpu-cuda` (fatbinary CUDA `13.0`, `0` spill PTX). | Zéro lien dynamique GMP/Zstd/cuFFT (`ldd` vérifié) ; `-arch=native -j$(nproc)` sur Colab `--remote-build`. |
| **`tests/`** | `go -C tests test ./...` ou compilation automatique via `FIB_AUTO_BUILD=1` dans [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) / [`.sh`](../scripts/test-consolidated.sh). | Rapports optionnels `.json` + `.md` (`FIB_REPORT_PATH`). | Module Go pur (`0` dép. tierce) ; 4 paliers `standard`..`ultra`. |
| **`cockpit/`** | `.\scripts\cockpit.ps1 -Build` / `bash scripts/cockpit.sh --build` ou `make -C cockpit build`. | Binaire autonome `cockpit/build/cockpit[.exe]` (SPA embarquée) + `cockpit/web/dist/`. | Fraîcheur UI vérifiée, `-ldflags` `Version`/`Commit` injectés depuis Git, zéro requête externe. |
| **`architecture/`** | `node architecture/scripts/harmonize-atlas-artifacts.mjs --apply`<br>`node architecture/scripts/verify-atlas-portal.mjs`<br>`node architecture/scripts/build-sad-pdf.mjs`<br>`node architecture/scripts/verify-sad-pdf.mjs` | Portail `architecture/atlas/` (**11 artefacts** harmonisés) et `SAD-architecture-detaillee.pdf` vectoriel au gabarit `arXiv.org`. | Artefacts Atlas générés hors ligne par Archify ; PDF compilé via `Pandoc + Typst` au gabarit académique `arXiv.org` (`New Computer Modern`, tableaux `booktabs`) avec **8 figures SVG** sur fond papier clair. |

#### Matrice exhaustive des portes qualité locales et consolidées

| Composant | Porte qualité | Environnement | Coût CU | Étapes bloquantes vérifiées | Indicateurs & couverture vérifiés |
|---|---|---|---:|---|---|
| **`FibCPU/`** | [`scripts/check.sh`](../FibCPU/scripts/check.sh) / [`check.ps1`](../FibCPU/scripts/check.ps1) | Linux / WSL2 / Windows | `0 CU` | `go build`, `go vet`, `go test -race -shuffle=on`, étape `3b` `-tags gmp`, `golangci-lint@v2.15.0`, couverture `>= 90,0 %`, `govulncheck@v1.7.0` (WSL2), `-tags purego`, `GOARCH=386`. | **93,4 %** Win / **93,3 %** WSL2, **23 paquets / 48 arêtes**, `0 unsafe`, `960` `Test*`, `54` `Benchmark*`, `26` goldens, `4` `gopter`, **`7` fuzzers** (dont `FuzzNTTMulSqr`), `0` finding/CVE. |
| **`FibPolyglotte/`** | `npm run check`, `contract`, `differentiel`, `bench`, `echelle` | Windows 11 / Linux | `0 CU` | `go vet`/`test`, `cargo clippy -D warnings`/`test`, `tsc --noEmit`/`node --test`, `python -m unittest`, contrat binaire `cli.test.ts` (`oracle.fibc`). | **549 tests** contrat (`4 × 132` CLI + `6` ORA + `15` HAR), **77 gardes `PERF-*`**, `10` scénarios `bench.ts`, `57/64` mutants tués. |
| **`FibGPU/`** | [`scripts/check.ps1`](../FibGPU/scripts/check.ps1), [`check.sh`](../FibGPU/scripts/check.sh), [`check-wsl.sh`](../FibGPU/scripts/check-wsl.sh) | Windows PS 5.1 / Linux / WSL2 | `0 CU` | Build Go (`0` dép.), `vet`, `test -race`, `arch_test` (9/9) + `invariants_test` (**10**), 6 vecteurs `.fibc`, `golangci-lint`, `>= 90 %`, `govulncheck` + en WSL2 : `cpu-flint` + `26/26` goldens + `cuda` + `colab doctor` + isolation. | **90,4 %** Win / **90,9 %** WSL, `118` tests Go, `28/28` `FM`, `87/87` audit, `0` issue/CVE. |
| **`FibGPU/`** | [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh) | WSL2 *(opt-in)* | `~0,003 CU` | `colab doctor --json`, $F(10^6)$ sur Colab CPU recoupé avec `FibCPU`, `0` orphelin, `cu_delta >= 0`. | **PASS** (`FM-22`, `4,41 ms` compute, `0` orphelin). |
| **`FibCPUGPU/`** | [`scripts/check.ps1`](../FibCPUGPU/scripts/check.ps1), `make check`, [`scripts/check-wsl.sh`](../FibCPUGPU/scripts/check-wsl.sh) | Windows PS 5.1 / Linux / WSL2 | **`0 CU`** | Build Go (`0` dép.) + `C2`/`C3`/`C4`/`C5`/`C(0-compact)`, `go test -race -shuffle=on`, `arch_test` (`11/12/5`), **`12/12` `TestRepoInvariants`**, `6/6` `.fibc`, `ptxas` (`0` spill `sm_75..sm_120`), `0` `zmm`, `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, isolation monorepo. | **91,1 %** Win / **90,7 %** WSL (**`internal/fibc` `96,9 %` / `95,4 %`**, **`10 702 980` fuzz execs** `0` échec), **`32/32` `FM`**, `0` issue/CVE. |
| **`FibCPUGPU/`** | [`check-colab-{cpu,gpu}-smoke.sh`](../FibCPUGPU/scripts/check-colab-gpu-smoke.sh) | WSL2 *(opt-in `J5`)* | `<= 0,15 CU` | `colab doctor --json`, `F(1M)` CPU (`FM-29`), `T4` `1B` fatbinary + `10B` `--remote-build` (`FM-31`), 4 piliers (`FM-32`), `0` fuite. | **PASS** (cumul `J5` **`0,19 CU <= 0,33 CU`**, `0` orphelin). |
| **`tests/` (Consolidé)** | [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) / [`test-consolidated.sh`](../scripts/test-consolidated.sh) | Windows PS 5.1/7+ / Linux / WSL2 | **`0 CU`** | `./fibc` (`11`), `./runner` (`6`, `ErrColabForbidden`), `./conformance` (`9`, dont `fibgpu`/`fibcpugpu verify`), `./highvalue` (`4`, paliers `standard`/`high`/`extreme`/`ultra` `1M..100B` + `stream 0..1B`). | **30 tests, 13 cibles** + `verify`, parité SHA-256 `1M..100B`, `go vet`/`gofmt` propres. |
| **`cockpit/`** | `make -C cockpit check`, `npm --prefix cockpit/web test`, `make -C cockpit test-e2e` | Windows / Linux / WSL2 | **`0 CU`** | `go vet -tags embed_ui ./...`, `go test -race -tags embed_ui ./...` (**`6/6` invariants AST** + **`183` tests Go**), `tsc --noEmit`, Vitest (**22 suites / `125` tests**), Playwright E2E (**4 specs / `11` tests**), `0` `style={{` JSX. | Backend **`183` tests + `6/6` inv. AST** PASS ; Frontend **`125/125` Vitest** + `11/11` Playwright PASS ; conformité `AGENTS.md`. |
| **`architecture/atlas/`** | [`scripts/harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) (`--check`) & [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) | Node.js local | **`0 CU`** | Intégrité du manifeste (`f9316d91`, `2026-12-15`) et des **11 artefacts HTML** harmonisés (5 Archify · `213` citations + 6 Code Analysis · `382` fichiers / `73` modules / `170` arêtes / `243` constats, incluant `analysis-fibcpugpu-go.html`, zéro CDN/police distante), thème AAA et CSP. | **11/11 harmonisation** + **3/3 portail PASS** (`0` erreur, `0` cycle runtime). |

#### Lacune CI GitHub Actions racine et statut du jalon `100B`

1. **Absence de CI GitHub Actions active à la racine** : [`FibCPU/.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml) provient du dépôt `FiboGo` et ne s'exécute pas dans `agbruneau/Fibonacci`. L'intégration continue repose sur les portes locales et `scripts/test-consolidated.{ps1,sh}`.
2. **Jalon `100B` atteint localement (`0 CU`) en parité `SHA-256` `64/64` par `FibCPUGPU` et `FibCPU` ; capacité `G4` 96 Go résiduelle côté `FibGPU`** : **`F(100B)` (`13,9716 Go`, `SHA-256[:12] = a958718e6c54`) est désormais certifié localement à `0 CU` par `FibCPUGPU` CUDA** (`18,55 s` Win / `18,78 s` WSL2, `38,28 s` en `--spill on`) et par **`FibCPU` Go pur sans GPU** (`1m 59,78 s` Direct `40,39 Gio` / `2m 35,72 s` Compact `28,32 Gio`, `ADR-0017`). L'indisponibilité de `G4` (96 Go) / `H100` sur Colab ne concerne plus que la plage de conception `100B..2,227 × 10^11` spécifique à `FibGPU cuda-ntt` 2×64 bits.

---

### 3.6 Gestion opérationnelle et cycle de vie (*Solution management*)

#### Gouvernance des décisions architecturales (25 ADR & `AGENTS.md`)

Le dépôt maintient **25 ADR** répartis par sous-projet (inventaire exhaustif en [Annexe C](#annexe-c--registre-complet-des-25-adr)) et une politique frontend dédiée à la racine :
- **`FibCPU/` (`17` ADR, `0001`–`0017`)** : traçant chaque arbitrage majeur jusqu'à `v5.1.0` (`ADR-0015`), `F(10B)` + `REV-14` (`ADR-0016`) et le moteur hybride Fermat + NTT 3×64b `5-smooth` jusqu'à `100B` (`ADR-0017`), adossés à [`FibCPU/docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md).
- **`FibPolyglotte/` (`6` ADR, `0001`–`0006`)** : de l'indépendance des 4 langages (`0001`–`0004`) jusqu'à `10B` (`0005`) et à l'élimination de la base 10 + listes binaires + arbitrage Python `int` (`0006`).
- **`FibGPU/` (`1` ADR `0001-architecture.md`, `D1`–`D13`)** : gouverné par `IA-R1`–`IA-R5`, validé sur RTX 5080 et Colab (`2,53 CU`, `28/28` `FM`, durcissement `3941b4e`).
- **`FibCPUGPU/` (`1` ADR [`0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md), `2026-12-13`, amendé Piste 2 `2026-12-15`, *Accepted*)** : `52` décisions `GM-*` closes, validé par les audits `J1`–`J5` et la campagne Piste 2 (`100B` local `0 CU` en `18,55 s`, `internal/fibc` `96,9 %`/`95,4 %`, `J5` `0,19 CU`, `32/32` `FM`, `12/12` invariants).
- **Web Cockpit & Atlas ([`AGENTS.md`](../AGENTS.md))** : norme *Browser Support & Modern Web Guidance* (Baseline Widely Available, hors ligne strict, cascade `@layer`, WCAG AA/AAA/1.4.11, `0` `style={{` JSX, `0` suppression de lint et invariants `SEC-CU-01` / `os.Root`).

#### Observabilité, diagnostic et maîtrise des coûts en exploitation

- **`FibCPU/`** : TUI Bubble Tea et `GCController` monotone sur `runtime/metrics` sans pause STW (garde AST), `*slog.Logger`, calibration v5 (`168h`) et PGO `default.pgo`.
- **`FibPolyglotte/`** : banc 10 scénarios + A/B apparié (`--contre REF`, `HAR-8`), boucle différentielle isolée (`HAR-6`) et certification streaming `npm run echelle`.
- **`FibGPU/`** : `fibgpu colab doctor [--json] [--check-mcp]` (7 contrôles), `SessionGuard`, `colab stop-all --yes`, et plafonds CU (`2,53 CU` consommés, `0` orphelin).
- **`FibCPUGPU/`** : `fibcpugpu doctor --json`, `fibcpugpu colab <doctor|status|usage|stop-all>`, `bench --calibrate` ABBA 3 tours (`~/.fibcpugpu_calibration.json`, `TTL = 7 j`), `SessionGuard`/`ClusterGuard` + `WallClockBreaker` (`0,19 CU`, `0` orphelin), et `fibcpugpu verify` autonome sur `.fibc`/`.fibc.zst`/`.fibs`/`.fibm`.
- **`tests/`** : export reproductible `.json` + `.md` via `-Report` / `--report` (`FIB_REPORT_PATH`, paliers `standard`..`ultra`, `0 CU`).
- **`cockpit/`** : flux SSE `/api/v1/telemetry/stream` et `/api/v1/jobs/{id}/events`, bandeau Colab actif, onglet `Experts → FibCPUGPU`, historique filtrable/archivable (`HistoryView`) et diagnostic structuré (`22` `ErrorCode` → `16` `ErrorActionID`).

#### Dette technique, limites d'intégration du monorepo et pistes d'évolution prioritaires

| Catégorie | Constat vérifié | Piste d'évolution prioritaire |
|---|---|---|
| **Intégration CI monorepo** | Aucun `.github/workflows/` à la racine ; `FibCPU/.github/workflows/ci.yml` est inactif ici. | Ajouter un workflow racine GitHub Actions filtré par chemins exécutant les portes **`0 CU`** (dont `FibCPUGPU` et `cockpit/`) et `test-consolidated.sh --tier standard`. |
| **Hygiène ciblée `FibPolyglotte` & `FibGPU`** | `FibPolyglotte` : absence de linter Python dans `check:py`, A/B `--contre` limité au temps total. `FibGPU` : `cmd_list.go:buildListWorkerArgs` ne propage pas `--allow-slow-fp64`. | Ajouter `ruff`/`mypy` à `check:py`, propager `--allow-slow-fp64` dans `fibgpu list` et étendre l'A/B à `--time`. |
| **Historique et issues distribués** | Les commits d'origine (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), tags `v3.0.0`–`v5.0.0`, `PRD.md` et issues `agbruneau/Fib#…` vivent dans les dépôts historiques. | Conserver les liens traçables documentés dans les `README.md` et `docs/audits/INDEX.md`. |
| **Capacité `G4` 96 Go (`FibGPU`) & maintenance** | `100B` est déjà certifié localement (`0 CU`) dans `FibCPUGPU` ; seule la cible `100B..2,227 × 10^11` de **`FibGPU` `cuda-ntt` 2×64b** reste suspendue à `G4`/`H100`. | Comparer `FibGPU cuda-ntt` $3 \cdot 2^{30}$ face à `FibCPUGPU` dès disponibilité `G4`/`H100`. |

---

### 3.7 Annexes (*Appendix*)

#### Annexe A — Synthèse comparative transversale et synergies

##### Convergences et divergences structurantes

| Axe | Convergences vérifiées | Divergences assumées |
|---|---|---|
| **Format & sortie** | **Convergence totale 100 % binaire** sur `"FIBC"` v1 (en-tête 24 o LE + limbes `uint64_le`, concaténation streaming) et notation scientifique `O(1)` sans `float64` (`P ∈ [1, 34]`, *half-to-even*), zéro base 10. | `"FIBS"` v1, `"FIBM"` v1, `zstd` subprocess sans shell et IPC v3 dans `FibCPUGPU/internal/fibc` ; `--zstd` xxHash64 + JSONL v2 dans `FibGPU` ; TUI Bubble Tea dans `FibCPU`. |
| **Algorithmique** | Fast Doubling de Takahashi / GMP à 2 carrés par bit sur les 4 laboratoires ; parité `10B` (`725499faec5b`) et certification locale **`100B`** en parité `64/64` (`a958718e6c54`, `FibCPUGPU` CUDA & `FibCPU` Go pur). | `FibCPU` (hybride Fermat `<= 192M` + NTT 3×64b `5-smooth`), `FibPolyglotte` (NTT `2^32`/`2^26`, Py `int`), `FibGPU` (`cpu-flint`, `cuda-ntt` 2×64b, `cuda-cufft`), **`FibCPUGPU`** (`C2` Mont `0 DIVQ`, `C3` CUDA 3×64b + `C(0-compact)`–`C(iii)` + `MADV_HUGEPAGE`/`O_DIRECT`, `C4` `Milestone DAG`, `C5` `L1-Tiled`/`stride`/`stream`). |
| **Discipline architecturale** | Refus de toute vérification tautologique ; gardes mécaniques (`arch_test.go` `48`/`9`/`12` arêtes, `10` inv. `FibGPU`, **`12` inv. `FibCPUGPU`**, **`6` inv. AST `cockpit/`**, `HAR-6` et `77` `PERF-*`) et parité croisée `tests/` (`0 CU`). | Clean Architecture 23 paquets (`FibCPU`) vs 4 bases isolées (`FibPolyglotte`) vs orchestrateurs Go 0-dep + natifs (`FibGPU` 9/9, `FibCPUGPU` 11/12/5) vs Web Cockpit (`cockpit/` 21 paquets). |
| **Codes de sortie** | `0` (succès) et `3` (discordance / échec de vérification) identiques partout. | `2` = timeout (`FibCPU`) vs usage (`FibPolyglotte`/`FibGPU`/`FibCPUGPU`) ; `130` vs `5` sur signaux — normalisés par `tests/runner` et `cockpit/internal/adapters/exitnorm.go`. |

##### Synergies réalisées et prochaines pistes

- **Synergies réalisées (vérifiées dans le dépôt)** :
  1. **Convergence universelle `"FIBC"` v1 + `sci` `O(1)`** sur les 4 laboratoires, enrichie par `"FIBS"`/`"FIBM"` v1 et `zstd` sans shell dans `FibCPUGPU/internal/fibc` (`96,9 %`/`95,4 %`, `10,7M` fuzz).
  2. **Ponts binaires SHA-256 `FibGPU`/`FibCPUGPU` → `FibCPU`** (`-format bin -q`, `N <= 10^8`, zéro base 10) sous `MonorepoIsolation`.
  3. **Suite consolidée multi-approches (`tests/`, `0 CU`)** validant **13 cibles** + `fibgpu`/`fibcpugpu verify` (**30 tests**) jusqu'à `10B` (`extreme`) et `50B`/`100B` + `stream 0..1B` (`ultra`).
  4. **Web Cockpit (`cockpit/`) et Atlas interactif (`architecture/atlas/`)** unifiant les 4 laboratoires (`21` paquets, `47` REST + `2` SSE, `6` inv. AST, `13` vues / `5` Experts dont `FibCPUGPU`, `18` composants `.tsx`, `22/125` Vitest) et l'Atlas hors ligne (**11 artefacts** incluant `analysis-fibcpugpu-go.html`) sous **Black Dark Blueprint**.
- **Synergies potentielles** : workflow CI GitHub Actions racine `0 CU`, comparatif `FibGPU` sur `G4` 96 Go, et hygiène ciblée (`ruff`/`mypy`, `fibgpu list --allow-slow-fp64`).

---

#### Annexe B — Guide et matrice de décision opérationnels

<!-- SVG:decision-flow -->
```mermaid
flowchart TD
    Q1{"Quel est l'objectif principal ?"}
    Q1 -- "Piloter visuellement les 4 approches, Colab 0 CU, .fibc et l'Atlas" --> RC["Lancer Web Cockpit (scripts/cockpit.{ps1,sh}) & Atlas (atlas/index.html)"]
    Q1 -- "Valider la parité multi-approches (13 cibles, 0 CU) jusqu'à 100B" --> RT["Exécuter tests/ (scripts/test-consolidated.{ps1,sh}, standard..ultra)"]
    Q1 -- "Comparer 4 langages sous contrat binaire strict (549 tests, ADR-0006)" --> R2["Choisir FibPolyglotte/ (Fib)"]
    Q1 -- "Calculer F(n) localement en Go pur sans GPU jusqu'à 100B (CLI, TUI)" --> R1["Choisir FibCPU/ (FibCalc, 10B en 8,13 s / 100B en 1m 59,8 s Direct ou 28,3 Gio Compact)"]
    Q1 -- "Débit GPU maximal 1B..100B local 0 CU, stream 0..100B, range/stride, DAG ou 4 piliers" --> R4["Choisir FibCPUGPU/ (10B en 1,09 s, 50B en 8,24 s, 100B en 18,55 s local 0 CU, DAG 19,89 s, J5)"]
    Q1 -- "Explorer cuFFT FP64 (A100), FLINT AVX2 ou NTT 2x64b dédié 1B–10B" --> Q2{"Accélérateur disponible ?"}
    Q2 -- "GPU FP64 lent (RTX 5080 / L4 / T4)" --> R3A["FibGPU --engine cuda-ntt (10B en 0,96 s compute / 1,43 s wall)"]
    Q2 -- "GPU FP64 natif 1:2 (A100 / H100)" --> R3B["FibGPU --engine cuda-cufft (10B en 781 ms sur A100)"]
    Q2 -- "CPU Linux/WSL2 AVX2 seul" --> R3C["FibGPU --engine cpu-flint (10B en 6,70 s compute / 9,38 s wall)"]
```

| Scénario d'usage | Approche recommandée | Justification technique | Commande de démarrage vérifiée |
|---|---|---|---|
| **Piloter localement les 4 laboratoires, `tests/`, `.fibc` et l'Atlas** | **`cockpit/` (Web Cockpit) & `architecture/atlas/`** | Interface locale `127.0.0.1:8765` (`0 CU`, Black Dark Blueprint, 7/13 vues, 5 Experts dont `FibCPUGPU`, 47 REST + 2 SSE, 6 inv. AST, Atlas hors ligne). | `.\scripts\cockpit.ps1` *(ou `bash scripts/cockpit.sh`)* |
| **Certifier `1B` à `100B` (`13,9716 Go`) au débit GPU maximal local (`0 CU`)** | **`FibCPUGPU/` (`C3` CUDA Piste 2 + `C(0-compact)` / `spill-odirect` / `C(iii)`)** | `10B` en **`1,092 s`** (`506 ms` compute), `50B` en **`8,243 s`**, **`100B` en `18,55 s` Win / `18,78 s` WSL2** (`38,28 s` en `--spill on` / `20,74 Gio`), preuve IPC v3 `< 2 Ko` (`39` primes), repli `C(iii)` jusqu'à `2,20 GiB` VRAM. | `cd FibCPUGPU && ./build/fibcpugpu calc 100B --engine cuda --spill auto --json` |
| **Streamer `0..100B`, calculer des plages `range`/`stride` ou des jalons `Milestone DAG`** | **`FibCPUGPU/` (`C4` + `C5` + `internal/fibc`)** | `stream 0..100B` (`372,6 ms` `2^64`, `1,44 s` `P=7`), `L1-Tiled` `4 567 t/s`, `Milestone DAG` **`19,888 s`** Win (`3,17×`), codecs `"FIBC"`/`"FIBS"`/`"FIBM"` v1 (`> 3 Go/s`). | `cd FibCPUGPU && ./build/fibcpugpu stream 0..100B --format digest --modulus 2^64 --json` |
| **Orchestrer Google Colab sur 4 piliers (`J5` opt-in)** | **`FibCPUGPU/` (`--target colab\|hybrid`)** | `1` GPU + `0..3` CPU Colab combinés au poste local, `ClusterGuard` + `WallClockBreaker` (`0,19 CU`, `0` fuite, zéro TPU). | `cd FibCPUGPU && ./build/fibcpugpu colab doctor --json` |
| **Calcul local rapide sans GPU jusqu'à `100B` (binaire Go pur autonome)** | **`FibCPU/` (FibCalc, `ADR-0017`)** | `69 ms` (`100M`), **`8,13 s`** Win / `8,78 s` WSL2 (`10B`, `gc=0`), `58,36 s` (`50B`), **`1m 59,78 s`** Direct (`40,39 Gio`) / **`2m 35,72 s`** Compact (`28,32 Gio`) à `100B`, TUI, 23 paquets / 48 arêtes, **17 ADR**. | `cd FibCPU && go build -o fibcalc ./cmd/fibcalc && ./fibcalc -n 1000000 -algo fast -format sci -q` |
| **Comparer Go, Rust, TypeScript et Python sous contrat binaire strict** | **`FibPolyglotte/` (Fib)** | 0 code partagé, **549 tests**, `77` gardes `PERF-*`, `oracle.fibc`, NTT binaires `10B` (Go/Rust `19–22 s`), listes streaming `<= 100 000`. | `cd FibPolyglotte && npm run check` |
| **Explorer `cuFFT` FP64 (`A100`), `cpu-flint` AVX2 ou NTT 2×64b (`1B`–`10B`)** | **`FibGPU/` (`cuda-ntt` / `cuda-cufft` / `cpu-flint`)** | `781 ms` sur `A100 cuda-cufft`, `963 ms` compute / `1,43 s` wall sur RTX 5080 (`0 CU`), preuve `< 2 Ko` JSONL v2, `--zstd`. | `cd FibGPU && ./build/fibgpu run --target local --engine cuda-ntt 10000000000` |
| **Vérifier la parité `"FIBC"` v1 & `sci` entre toutes les approches (`0 CU`)** | **`tests/` (Consolidé)** | **13 cibles** + `fibgpu`/`fibcpugpu verify` (**30 tests**) sur `standard`, `high`, `extreme` (`10B`) et **`ultra` (`50B`/`100B` + `stream 0..1B`)**. | `.\scripts\test-consolidated.ps1` *(ou `bash scripts/test-consolidated.sh`)* |

---

#### Annexe C — Registre complet des 25 ADR

Le monorepo contient exactement **25 ADR** (`17` dans `FibCPU/`, `6` dans `FibPolyglotte/`, `1` dans `FibGPU/`, `1` dans `FibCPUGPU/` ; le fichier gabarit [`FibCPU/docs/adr/0000-template.md`](../FibCPU/docs/adr/0000-template.md) est exclu du décompte).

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
| 17 | `FibCPU` | `ADR-0017` | Moteur hybride Fermat + NTT 3×64 bits `5-smooth` — mise à l'échelle `F(50B)` et `F(100B)` | `2026-12-15` | `Accepted` | [`0017-hybrid-fermat-ntt-scale-100b.md`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) |
| 18 | `FibPolyglotte` | `ADR-0001` | Quatre implémentations indépendantes, reliées seulement par le contrat | `2026-10-10` | `Acceptée` *(amendée 2026-10-10 & 2026-10-13)* | [`0001-implementations-independantes.md`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md) |
| 19 | `FibPolyglotte` | `ADR-0002` | Analyse manuelle des arguments, même grammaire dans les quatre langages | `2026-10-10` | `Acceptée` | [`0002-analyse-manuelle-des-arguments.md`](../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md) |
| 20 | `FibPolyglotte` | `ADR-0003` | Go dépasse la taille visée d'environ 200 lignes | `2026-10-10` | `Superseded by ADR-0004` | [`0003-taille-de-l-implementation-go.md`](../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md) |
| 21 | `FibPolyglotte` | `ADR-0004` | La performance du calcul devient un objectif | `2026-10-11` | `Acceptée` *(complétée 2026-10-14)* | [`0004-performance-du-calcul.md`](../FibPolyglotte/docs/adr/0004-performance-du-calcul.md) |
| 22 | `FibPolyglotte` | `ADR-0005` | Passage à l'échelle 10 milliards et moteurs NTT multi-cœurs en bibliothèque standard pure | `2026-12-09` | `Acceptée` *(étendue par ADR-0006)* | [`0005-echelle-10-milliards-et-ntt-decimal.md`](../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md) |
| 23 | `FibPolyglotte` | `ADR-0006` | Élimination de la base 10, listes binaires en streaming (`MAX_LIST = 100 000`) et format exponentiel `O(1)` | `2026-12-09` | `Acceptée` | [`0006-elimination-base-10-et-listes-binaires.md`](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md) |
| 24 | `FibGPU` | `ADR-0001` | Architecture initiale de FibGPU — décisions pré-arbitrées D1 à D13 | `2026-12-05` | `Accepted` *(amendé — convergence 100 % binaire `"FIBC"` v1, validé sur `1M..10B` local & Colab)* | [`0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md) |
| 25 | `FibCPUGPU` | `ADR-0001` | Architecture `FibCPUGPU` (`C3 + C4 + C5`, 4 piliers, `0 CU` local par défaut) | `2026-12-13` | `Accepted` *(52 décisions `GM-*` closes, amendé Piste 2 `2026-12-15`, validé `J1`–`J5`, `100B` local `18,55 s` + `internal/fibc`)* | [`0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md) |

---

#### Annexe D — Glossaire technique et registre complet des sources internes

##### Glossaire technique

- **ABBA** : protocole de comparaison en double ordre inversé annulant la dérive thermique et de charge (`FibCPU` `benchstat`, `FibCPUGPU` `bench --calibrate`).
- **ADC (*Application Default Credentials*)** : authentification `--auth=adc` à 4 scopes exacts utilisée par `FibGPU` et `FibCPUGPU` avec `google-colab-cli`.
- **ADR (*Architecture Decision Record*)** : enregistrement daté d'une décision architecturale et de ses compromis (**25 ADR** dans le monorepo).
- **Black Dark Blueprint & MWG** : design system unifié du Web Cockpit, de l'Atlas et de la présentation (`AGENTS.md`, 7 `@layer` CSS, WCAG AA/AAA/1.4.11, Baseline Widely Available, 0 `style={{` JSX, hors ligne strict).
- **CRT (*Chinese Remainder Theorem*)** : reconstruction exacte depuis plusieurs modules premiers (`cuda-ntt` 2×64b, `FibCPUGPU` 3×64b Garner 192b, NTT binaires Go/Rust/TS, résidus `crt2x32` dans `"FIBM"` v1).
- **CU (*Compute Unit*)** : unité de consommation Google Colab (`0 CU` sur toute la chaîne locale, `tests/` et Web Cockpit par défaut).
- **`FIBC` v1** : format binaire canonique partagé par `FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`, `tests/` et `cockpit/` (en-tête 24 o LE + $L$ limbes `uint64_le` LSW-first, concaténation streaming, compressable en `--zstd`).
- **`FIBS` v1 & `FIBM` v1** : formats binaires de streaming spécifiés dans `FibCPUGPU/internal/fibc` (en-tête `32` o LE + pied `SHA-256` `32` o ; blocs 64 termes `delta_exp10_mask` pour `"FIBS"`, résidus modulaires avec bijection `word_bytes`/`crt2x32` pour `"FIBM"`).
- **`sci` / `--exp` `O(1)`** : notation scientifique canonique sans `float64` ni conversion base 10 (`P ∈ [1, 34]`, défaut `7`, arrondi *half-to-even*).
- **JSONL v2 / IPC JSONL v3 (*JSON Lines*)** : protocoles ligne-à-ligne (`<= 2 048` octets/ligne) *commit-then-challenge* (`protocol_version = 2` dans `FibGPU` ; `protocol_version = 3` multi-jalons + `--ipc-out` Mode B dans `FibCPUGPU`).
- **`Milestone DAG`** : ordonnancement topologique (`FibCPUGPU C4`, `internal/dag`) partageant les calculs intermédiaires entre plusieurs cibles (`29` nœuds, `-35,1 %` NTT, `19,89 s` Win / `3,17×` Piste 2 sur `{1B, 10B, 50B, 100B}`).
- **NTT (*Number Theoretic Transform*)** : transformée discrète exacte dans un anneau fini $\mathbb{Z}/p\mathbb{Z}$ (sans erreur d'arrondi flottant).
- **`os.Root`** : primitive Go 1.24+ confinant les accès fichiers du Web Cockpit (`docsapi/store.go`, excluant `presentation.html`) et le déploiement 2 niveaux `FibCPUGPU` (`internal/colab`).
- **PGO (*Profile-Guided Optimization*)** : optimisation du compilateur Go guidée par profil CPU (`FibCPU/cmd/fibcalc/default.pgo`).
- **ROE (*Round-Off Error*)** : erreur maximale d'arrondi FP64 surveillée dans `cuda-cufft` (`maxROE < 0,40`).
- **SAD (*Solution Architecture Document*)** : document d'architecture de solution structuré selon le chapitre 17 du *Solutions Architect's Handbook* (4e éd.).
- ***Seam*** : frontière minimale isolant la bibliothèque de calcul pure (Seam 1) de l'adaptateur CLI (Seam 2) dans `FibPolyglotte`.
- **`spill-odirect`** : mode RAM de `FibCPUGPU` (`O_DIRECT` + `posix_fallocate`, `VmHWM <= 21,0 Gio`, `Δ Cached <= 32 MiB`) certifiant `F(100B)` local à `0 CU` sous `31 Gio` WSL2.
- **SSE (*Server-Sent Events*)** : flux unidirectionnels HTTP utilisés par `cockpit/` (`/api/v1/telemetry/stream`, `/api/v1/jobs/{id}/events`) pour pousser 16 types d'événements temps réel.
- **STW (*Stop-The-World*)** : pause globale du runtime Go (évitée par `runtime/metrics` dans `FibCPU`).

##### Registre complet des sources internes vérifiées

- **Racine, architecture, Atlas et suite consolidée** : [`README.md`](../README.md), [`AGENTS.md`](../AGENTS.md), [`LICENSE`](../LICENSE), [`NOTICE`](../NOTICE), [`architecture/README.md`](README.md), [`approche-1-fibcpu.md`](approche-1-fibcpu.md), [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md), [`approche-3-fibgpu.md`](approche-3-fibgpu.md), [`approche-4-fibcpugpu.md`](approche-4-fibcpugpu.md), [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md), [`presentation.html`](presentation.html), [`atlas/index.html`](atlas/index.html), [`atlas/README.md`](atlas/README.md), [`atlas/manifest.json`](atlas/manifest.json), [`scripts/arxiv-svg-theme.mjs`](scripts/arxiv-svg-theme.mjs), [`scripts/arxiv-template.typ`](scripts/arxiv-template.typ), [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs), [`scripts/verify-sad-pdf.mjs`](scripts/verify-sad-pdf.mjs), [`scripts/harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs), [`scripts/verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs), [`tests/README.md`](../tests/README.md), [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1), [`scripts/test-consolidated.sh`](../scripts/test-consolidated.sh), [`scripts/cockpit.ps1`](../scripts/cockpit.ps1), [`scripts/cockpit.sh`](../scripts/cockpit.sh).
- **`cockpit/` (Web Cockpit)** : [`cockpit/README.md`](../cockpit/README.md), [`go.mod`](../cockpit/go.mod), [`Makefile`](../cockpit/Makefile), [`cmd/cockpit/main.go`](../cockpit/cmd/cockpit/main.go), [`internal/invariants_test.go`](../cockpit/internal/invariants_test.go), [`internal/api/server.go`](../cockpit/internal/api/server.go), [`internal/api/security.go`](../cockpit/internal/api/security.go), [`internal/api/sse.go`](../cockpit/internal/api/sse.go), [`internal/api/tickets.go`](../cockpit/internal/api/tickets.go), [`internal/scheduler/locks.go`](../cockpit/internal/scheduler/locks.go), [`internal/scheduler/benchmark.go`](../cockpit/internal/scheduler/benchmark.go), [`internal/store/jsonl.go`](../cockpit/internal/store/jsonl.go), [`internal/store/sqlite.go`](../cockpit/internal/store/sqlite.go), [`internal/docsapi/store.go`](../cockpit/internal/docsapi/store.go), [`internal/colab/budget.go`](../cockpit/internal/colab/budget.go), [`internal/proc/redact.go`](../cockpit/internal/proc/redact.go), [`web/package.json`](../cockpit/web/package.json), [`web/tsconfig.json`](../cockpit/web/tsconfig.json), [`web/src/App.tsx`](../cockpit/web/src/App.tsx), [`web/src/styles/index.css`](../cockpit/web/src/styles/index.css), [`web/src/components/LogViewer.tsx`](../cockpit/web/src/components/LogViewer.tsx).
- **`FibCPU/` (FibCalc)** : [`FibCPU/README.md`](../FibCPU/README.md), [`docs/ARCH.md`](../FibCPU/docs/ARCH.md), [`docs/architecture/README.md`](../FibCPU/docs/architecture/README.md), [`docs/architecture/system-context.md`](../FibCPU/docs/architecture/system-context.md), [`docs/architecture/dependency-graph.md`](../FibCPU/docs/architecture/dependency-graph.md), [`docs/PERFORMANCE.md`](../FibCPU/docs/PERFORMANCE.md), [`docs/TESTING.md`](../FibCPU/docs/TESTING.md), [`docs/CALIBRATION.md`](../FibCPU/docs/CALIBRATION.md), [`docs/PORTABILITY.md`](../FibCPU/docs/PORTABILITY.md), [`docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md), [`bench-baseline.txt`](../FibCPU/docs/audits/bench-baseline.txt), [`internal/arch_test.go`](../FibCPU/internal/arch_test.go), [`internal/apperrors/errors.go`](../FibCPU/internal/apperrors/errors.go), [`internal/calibration/profile.go`](../FibCPU/internal/calibration/profile.go), [`internal/fibc/`](../FibCPU/internal/fibc/), [`internal/bigfft/scientific.go`](../FibCPU/internal/bigfft/scientific.go), [`internal/bigfft/arith_decl.go`](../FibCPU/internal/bigfft/arith_decl.go), [`internal/bigfft/arith_purego.go`](../FibCPU/internal/bigfft/arith_purego.go), [`internal/fibonacci/memory/gc_control.go`](../FibCPU/internal/fibonacci/memory/gc_control.go), [`internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json), [`cmd/generate-golden/main.go`](../FibCPU/cmd/generate-golden/main.go), [`cmd/fibcalc/default.pgo`](../FibCPU/cmd/fibcalc/default.pgo), [`scripts/check.sh`](../FibCPU/scripts/check.sh), [`scripts/check.ps1`](../FibCPU/scripts/check.ps1), [`scripts/tools.env`](../FibCPU/scripts/tools.env), [`Dockerfile`](../FibCPU/Dockerfile), [`.devcontainer/devcontainer.json`](../FibCPU/.devcontainer/devcontainer.json), [`.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml), et les 17 ADR de [`FibCPU/docs/adr/`](../FibCPU/docs/adr/).
- **`FibPolyglotte/` (Fib)** : [`FibPolyglotte/README.md`](../FibPolyglotte/README.md), [`CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`package.json`](../FibPolyglotte/package.json), [`contracts/README.md`](../FibPolyglotte/contracts/README.md), [`contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc), [`contracts/cli.test.ts`](../FibPolyglotte/contracts/cli.test.ts), [`contracts/differentiel.ts`](../FibPolyglotte/contracts/differentiel.ts), [`contracts/bench.ts`](../FibPolyglotte/contracts/bench.ts), [`contracts/echelle.ts`](../FibPolyglotte/contracts/echelle.ts), [`contracts/lancement.ts`](../FibPolyglotte/contracts/lancement.ts), [`contracts/oracle.ts`](../FibPolyglotte/contracts/oracle.ts), [`contracts/generer_oracle.py`](../FibPolyglotte/contracts/generer_oracle.py), [`docs/cas-de-test.md`](../FibPolyglotte/docs/cas-de-test.md), [`docs/exploration.md`](../FibPolyglotte/docs/exploration.md), et les 6 ADR de [`FibPolyglotte/docs/adr/`](../FibPolyglotte/docs/adr/).
- **`FibGPU/`** : [`FibGPU/README.md`](../FibGPU/README.md), [`CONTEXT.md`](../FibGPU/CONTEXT.md), [`go.mod`](../FibGPU/go.mod), [`Makefile`](../FibGPU/Makefile), [`.golangci.yml`](../FibGPU/.golangci.yml), [`docs/adr/0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md), [`docs/colab-antigravity-setup.md`](../FibGPU/docs/colab-antigravity-setup.md), [`contracts/feature_map.md`](../FibGPU/contracts/feature_map.md), [`contracts/vectors.json`](../FibGPU/contracts/vectors.json), [`internal/arch_test.go`](../FibGPU/internal/arch_test.go), [`internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), [`internal/cli/parse.go`](../FibGPU/internal/cli/parse.go), [`internal/cli/exitcodes.go`](../FibGPU/internal/cli/exitcodes.go), [`internal/protocol/messages.go`](../FibGPU/internal/protocol/messages.go), [`internal/protocol/session.go`](../FibGPU/internal/protocol/session.go), [`internal/fibc/format.go`](../FibGPU/internal/fibc/format.go), [`internal/fibc/zstd.go`](../FibGPU/internal/fibc/zstd.go), [`internal/oracle/fibcpu.go`](../FibGPU/internal/oracle/fibcpu.go), [`internal/oracle/primes.go`](../FibGPU/internal/oracle/primes.go), [`internal/oracle/binet.go`](../FibGPU/internal/oracle/binet.go), [`internal/oracle/mod.go`](../FibGPU/internal/oracle/mod.go), [`internal/colab/guard.go`](../FibGPU/internal/colab/guard.go), [`internal/colab/doctor.go`](../FibGPU/internal/colab/doctor.go), [`internal/colab/deploy.go`](../FibGPU/internal/colab/deploy.go), [`internal/colab/export.go`](../FibGPU/internal/colab/export.go), [`engines/cpu-flint/Makefile`](../FibGPU/engines/cpu-flint/Makefile), [`engines/cpu-flint/src/fib_flint.c`](../FibGPU/engines/cpu-flint/src/fib_flint.c), [`engines/cpu-flint/src/fibc_io.c`](../FibGPU/engines/cpu-flint/src/fibc_io.c), [`engines/cuda/Makefile`](../FibGPU/engines/cuda/Makefile), [`engines/cuda/include/fibc.hpp`](../FibGPU/engines/cuda/include/fibc.hpp), [`engines/cuda/include/primes_ntt.cuh`](../FibGPU/engines/cuda/include/primes_ntt.cuh), [`engines/cuda/include/carry_cub.cuh`](../FibGPU/engines/cuda/include/carry_cub.cuh), [`scripts/tools.env`](../FibGPU/scripts/tools.env), [`scripts/check.ps1`](../FibGPU/scripts/check.ps1), [`scripts/check.sh`](../FibGPU/scripts/check.sh), [`scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh), [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh), [`scripts/build-flint-wsl.sh`](../FibGPU/scripts/build-flint-wsl.sh), [`scripts/build-cuda-wsl.sh`](../FibGPU/scripts/build-cuda-wsl.sh).
- **`FibCPUGPU/`** : [`FibCPUGPU/README.md`](../FibCPUGPU/README.md), [`CONTEXT.md`](../FibCPUGPU/CONTEXT.md), [`go.mod`](../FibCPUGPU/go.mod), [`Makefile`](../FibCPUGPU/Makefile), [`docs/adr/0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md), [`contracts/feature_map.md`](../FibCPUGPU/contracts/feature_map.md), [`internal/arch_test.go`](../FibCPUGPU/internal/arch_test.go), [`internal/invariants_test.go`](../FibCPUGPU/internal/invariants_test.go), [`internal/fibc/doc.go`](../FibCPUGPU/internal/fibc/doc.go), [`internal/fibc/fibc.go`](../FibCPUGPU/internal/fibc/fibc.go), [`internal/fibc/fibs.go`](../FibCPUGPU/internal/fibc/fibs.go), [`internal/fibc/fibm.go`](../FibCPUGPU/internal/fibc/fibm.go), [`internal/fibc/sci.go`](../FibCPUGPU/internal/fibc/sci.go), [`internal/fibc/zstd.go`](../FibCPUGPU/internal/fibc/zstd.go), [`internal/cli/parse.go`](../FibCPUGPU/internal/cli/parse.go), [`internal/protocol/messages.go`](../FibCPUGPU/internal/protocol/messages.go), [`internal/protocol/atomic_commit.go`](../FibCPUGPU/internal/protocol/atomic_commit.go), [`internal/dag/planner.go`](../FibCPUGPU/internal/dag/planner.go), [`internal/oracle/primes.go`](../FibCPUGPU/internal/oracle/primes.go), [`internal/sysinfo/disk_guard.go`](../FibCPUGPU/internal/sysinfo/disk_guard.go), [`internal/colab/guard.go`](../FibCPUGPU/internal/colab/guard.go), [`engines/common/primes_3p64.hpp`](../FibCPUGPU/engines/common/primes_3p64.hpp), [`engines/common/fibc_io.hpp`](../FibCPUGPU/engines/common/fibc_io.hpp), [`engines/common/odirect_spill.hpp`](../FibCPUGPU/engines/common/odirect_spill.hpp), [`engines/common/dag_executor.hpp`](../FibCPUGPU/engines/common/dag_executor.hpp), [`engines/cpu/src/calc_c2_ntt.cpp`](../FibCPUGPU/engines/cpu/src/calc_c2_ntt.cpp), [`engines/cuda/src/ntt_3p64.cu`](../FibCPUGPU/engines/cuda/src/ntt_3p64.cu), [`engines/cuda/src/full_vram_c0.cu`](../FibCPUGPU/engines/cuda/src/full_vram_c0.cu), [`engines/cuda/src/bailey_4step.cu`](../FibCPUGPU/engines/cuda/src/bailey_4step.cu), [`engines/cuda/src/range_hbm.cu`](../FibCPUGPU/engines/cuda/src/range_hbm.cu), [`docs/audits/j1-stream.md`](../FibCPUGPU/docs/audits/j1-stream.md), [`docs/audits/j2-cuda-100b.md`](../FibCPUGPU/docs/audits/j2-cuda-100b.md), [`docs/audits/j3-dag.md`](../FibCPUGPU/docs/audits/j3-dag.md), [`docs/audits/j5-colab-4pillars.md`](../FibCPUGPU/docs/audits/j5-colab-4pillars.md), [`scripts/tools.env`](../FibCPUGPU/scripts/tools.env), [`scripts/check.ps1`](../FibCPUGPU/scripts/check.ps1), [`scripts/check.sh`](../FibCPUGPU/scripts/check.sh), [`scripts/check-wsl.sh`](../FibCPUGPU/scripts/check-wsl.sh), [`scripts/check-colab-cpu-smoke.sh`](../FibCPUGPU/scripts/check-colab-cpu-smoke.sh), [`scripts/check-colab-gpu-smoke.sh`](../FibCPUGPU/scripts/check-colab-gpu-smoke.sh).

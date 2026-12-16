# Document d'architecture de solution (SAD) — Monorepo `agbruneau/Fibonacci`

> **Dossier d'architecture globale (SAD)** · **SAD global (ici)** · [SAD exhaustif (MD)](SAD-architecture-detaillee.md) · [SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif (Archify)](atlas/index.html)

*Structuré selon le chapitre 17 (« Solution Architecture Document ») du **Solutions Architect's Handbook** (4e édition) et fondé sur les quatre approches de calcul exact de $F(n)$, la suite consolidée multi-approches (`tests/`), le [Web Cockpit (`cockpit/`)](../cockpit/README.md) et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html) du monorepo [`agbruneau/Fibonacci`](../README.md).*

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
    - [3.4.3 Architecture des données (*Data architecture*)](#343-architecture-des-données-data-architecture)
    - [3.4.4 Architecture d'intégration (*Integration architecture*)](#344-architecture-dintégration-integration-architecture)
    - [3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)](#345-architecture-dinfrastructure-infrastructure-architecture)
    - [3.4.6 Architecture de sécurité (*Security architecture*)](#346-architecture-de-sécurité-security-architecture)
  - [3.5 Livraison et déploiement de la solution (*Solution delivery*)](#35-livraison-et-déploiement-de-la-solution-solution-delivery)
  - [3.6 Gestion opérationnelle et cycle de vie (*Solution management*)](#36-gestion-opérationnelle-et-cycle-de-vie-solution-management)
  - [3.7 Annexes (*Appendix*)](#37-annexes-appendix)

---

## 1. Objectif du SAD (*Purpose of the SAD*)

Ce document d'architecture de solution (**SAD**) établit la référence architecturale unique du monorepo [`agbruneau/Fibonacci`](../README.md). Il répond à quatre objectifs opérationnels :

1. **Aligner les décisions sur les quatre approches et leur convergence binaire** : expliciter pourquoi le dépôt maintient quatre laboratoires distincts (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `FibCPUGPU/`) autour d'un même problème canonique — le calcul exact de $F(n)$ — désormais unifiés sur le format binaire `"FIBC"` v1 et la notation scientifique `O(1)` (zéro conversion base 10 dans les quatre modules, étendu par `"FIBS"` v1 et `"FIBM"` v1 côté `FibCPUGPU/internal/fibc`).
2. **Garantir les frontières et invariants du monorepo** : documenter l'isolation stricte des sous-projets (`MonorepoIsolation` dans `FibGPU` et `FibCPUGPU`), les ponts oracles en lecture seule (`FibGPU`/`FibCPUGPU` → `FibCPU`), la couche transversale de vérification consolidée (`tests/` + `scripts/test-consolidated.{ps1,sh}`, `0 CU`, 13 cibles + palier `ultra`), l'orchestration locale sécurisée ([Web Cockpit](../cockpit/README.md), `127.0.0.1`, `0 CU` par défaut, `AGENTS.md`, `6` invariants AST) et les gardes mécanisées qui les font respecter.
3. **Appuyer les choix techniques sur des faits vérifiés** : consigner uniquement des mesures et certifications réellement exécutées dans le dépôt (benchmarks `FibCPU` `v5.1.0`, `ADR-0016` et **`ADR-0017` hybride Fermat + NTT 3×64b jusqu'à `100B` en Go pur : `1m 59,78 s` Direct / `2m 35,72 s` Compact `28,32 Gio`**), certification `FibPolyglotte` `ADR-0005`/`0006`, moteurs natifs `FibGPU` `cpu-flint`/`cuda-ntt`/`cuda-cufft` vérifiés sur RTX 5080 WSL2 et campagne Colab `A100`/`L4`/`T4` durcie, **`FibCPUGPU` `C2`–`C5` + Piste 2 `C(0-compact)`–`C(iii)` certifiant `10B` en `1,092 s` (`4,76×`), `50B` en `8,243 s` (`2,99×`), `100B` en `18,55 s` Win / `18,78 s` WSL2 (`3,56×`/`3,41×`, `38,28 s` en `--spill on`) et `Milestone DAG` en `19,89 s` Win à `0 CU`, streaming `0..100B`, `internal/fibc` (`96,9 %`/`95,4 %`, `10,7M` fuzz) et `J5` Colab 4 piliers (`0,19 CU`)**, parité SHA-256 `64/64` exacte `FibCPU` ≡ `FibCPUGPU` jusqu'à `100B`, et portes Go/Vitest/Playwright de Web Cockpit + Atlas).
4. **Fournir un point d'entrée normalisé** pour les revues d'architecture, l'intégration de nouvelles contributions, les audits qualité et l'orientation vers la bonne approche selon le cas d'usage.

---

## 2. Vues architecturales du SAD (*Views of the SAD*)

Pour répondre aux besoins de lecteurs distincts sans dupliquer les fiches détaillées, ce SAD projette l'architecture du monorepo selon huit vues complémentaires :

| Vue architecturale | Parties prenantes principales | Questions traitées | Section SAD et compléments détaillés |
|---|---|---|---|
| **Contexte & vue d'ensemble** | Commanditaire, architecte, nouveaux contributeurs | Pourquoi ce problème, quels objectifs, quels critères de succès et quelle portée par approche ? | [§ 3.1](#31-vue-densemble-de-la-solution-solution-overview), [§ 3.2](#32-contexte-daffaires-business-context) |
| **Conceptuelle** | Architecte de solution, réviseurs | Comment coexistent les 4 sous-projets et la suite consolidée `tests/`, quels principes les guident et quelles frontières les isolent ? | [§ 3.3](#33-vue-conceptuelle-de-la-solution-conceptual-solution-overview), [Analyse comparative](analyse-comparative-et-decision.md) |
| **Information** | Architecte, développeurs, auditeurs | Quels concepts du domaine, artefacts de calcul, preuves et registres de décisions (**25 ADR**) circulent ? | [§ 3.4.1](#341-architecture-de-linformation-information-architecture) |
| **Applicative** | Développeurs Go / Rust / TS / Python / C / C++ / CUDA | Comment chaque sous-projet et la suite `tests/` découpent leurs couches, paquets, *seams* et moteurs de calcul ? | [§ 3.4.2](#342-architecture-applicative-application-architecture), [FibCPU](approche-1-fibcpu.md), [FibPolyglotte](approche-2-fibpolyglotte.md), [FibGPU](approche-3-fibgpu.md), [FibCPUGPU](approche-4-fibcpugpu.md) |
| **Données** | Ingénieurs performance & calcul scientifique | Quelles représentations grands entiers, formats binaires canoniques (`"FIBC"`/`"FIBS"`/`"FIBM"` v1), notation `sci` `O(1)`, oracles et profils sont employés ? | [§ 3.4.3](#343-architecture-des-données-data-architecture) |
| **Intégration** | Architecte, ingénieurs CLI / protocole | Quels contrats CLI, protocoles JSONL v2/v3, codes de sortie, ponts inter-processus / WSL2 / SSH et harnais consolidé relient les composants ? | [§ 3.4.4](#344-architecture-dintégration-integration-architecture) |
| **Infrastructure & sécurité** | Opérateurs, responsables sécurité & coûts cloud | Sur quelles machines, conteneurs, GPU ou VM Colab la solution tourne-t-elle, avec quel modèle de menace et quels garde-fous `0 CU` ? | [§ 3.4.5](#345-architecture-dinfrastructure-infrastructure-architecture), [§ 3.4.6](#346-architecture-de-sécurité-security-architecture) |
| **Livraison & exploitation** | Mainteneurs, QA, responsables qualité | Comment compiler, tester (portes locales + suite consolidée `tests/`), qualifier, diagnostiquer et faire évoluer les laboratoires ? | [§ 3.5](#35-livraison-et-déploiement-de-la-solution-solution-delivery), [§ 3.6](#36-gestion-opérationnelle-et-cycle-de-vie-solution-management) |

---

## 3. Structure du SAD (*Structure of the SAD*)

Les sections ci-dessous déroulent la structure normalisée du SAD de bout en bout pour l'ensemble du monorepo, en consolidant les faits vérifiés des quatre fiches d'approche ([`approche-1-fibcpu.md`](approche-1-fibcpu.md), [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md), [`approche-3-fibgpu.md`](approche-3-fibgpu.md), [`approche-4-fibcpugpu.md`](approche-4-fibcpugpu.md)), de la [suite consolidée `tests/`](../tests/README.md) et de l'[analyse comparative](analyse-comparative-et-decision.md).

### 3.1 Vue d'ensemble de la solution (*Solution overview*)

[`agbruneau/Fibonacci`](../README.md) réunit quatre laboratoires d'ingénierie logicielle — et un module transversal de validation croisée (`tests/`) — autour d'un problème volontairement simple : **calculer exactement $F(n)$**, parce qu'il cumule quatre propriétés discriminantes :

1. **Exactitude vérifiable sans ambiguïté** : chaque bit de $F(n)$ est déterminé et contrôlable par oracle indépendant, hachage SHA-256 en streaming sur `"FIBC"` v1 ou identités algébriques (récurrence, doublement, Cassini, divisibilité, défis modulaires 8 premiers).
2. **Pluralité algorithmique mesurable** : une même spécification met en concurrence des algorithmes en $O(n)$, en $O(\log n)$ opérations sur grands entiers (Fast Doubling Takahashi/GMP, matrices Strassen-Winograd, Lucas) et des multiplications asymptotiques (Karatsuba, Toom-3, FFT Schönhage-Strassen, NTT binaires multi-cœurs Go/Rust/TS, FLINT AVX2, `cuFFT` FP64, NTT CUDA 2×64 bits et NTT C++20/CUDA 3×64 bits + `Milestone DAG` + Bailey 4-step).
3. **Croissance linéaire de la charge** : la taille binaire $B \approx 0{,}69424 \cdot n$ bits expose successivement le démarrage CLI ($n \le 10^5$), l'arithmétique et les allocations ($10^5$–$10^7$), la bande passante mémoire et le parallélisme ($10^8$–$10^9$), le streaming `O(1)` RAM et la capacité VRAM à $10^{10}$ (`~868 Mo` en `"FIBC"` v1), puis le débordement `"spill-odirect"` et le streaming `0..100B` jusqu'à **`100B` (`13,9716 Go` exacts, `0 CU` local)**.
4. **Convergence 100 % binaire** : les quatre modules ont éliminé toute conversion base 10 sur $F(n)$ et convergent sur le format binaire canonique `"FIBC"` v1 (en-tête 24 octets LE + limbes `uint64_le` LSW-first, concaténation directe pour les listes) et la notation scientifique `O(1)` déterministe sans `float64` (`sci`/`exp`, `P ∈ [1, 34]`, défaut `7`, arrondi *half-to-even*), enrichis par `"FIBS"` v1 et `"FIBM"` v1 dans `FibCPUGPU/internal/fibc`.

| Critère | Approche 1 — `FibCPU/` (FibCalc) | Approche 2 — `FibPolyglotte/` (Fib) | Approche 3 — `FibGPU/` | Approche 4 — `FibCPUGPU/` |
|---|---|---|---|---|
| **Origine et licence** | `agbruneau/FiboGo@6b51364` + `v5.1.0` + `ADR-0016`/`0017` · Apache 2.0 (`bigfft` BSD-3-Clause) | `agbruneau/FiboPolyGlotte@18877d5` + `ADR-0005`/`0006` · Apache 2.0 | Natif au monorepo · Apache 2.0 | Natif au monorepo (`C2`–`C5` + Piste 2 + `J5`) · Apache 2.0 |
| **Langages & dépendances** | Go `1.26.1+` (`0 unsafe`, TUI Bubble Tea, `gopsutil`, `gopter`, `gmp` optionnel) | Go `1.26+`, Rust éd. `2024` (`num-bigint 0.5.1`), TypeScript `7.0.2` / Node, Python `3.12+` | Go `1.26` (**0 dép. tierce**) + C17 (FLINT `3.6.0` / GMP `6.3.0` / MPFR `4.2.2` statiques) + C++20/CUDA `13.0` | Go `1.26+` (**0 dép. tierce**) + C++20 AVX2 + CUDA `13.0` (**0 lien GMP/Zstd/cuFFT**) |
| **Style architectural** | Clean Architecture : **23 paquets**, **48 arêtes** verrouillées (`arch_test.go`) | **4 bases isolées** à 2 *seams* (bib + CLI manuelle), unifiées par contrat externe | Orchestrateur Go (**9 paquets**, **9 arêtes**, 3 feuilles pures) + workers natifs JSONL v2 | Orchestrateur Go (**11 paquets**, **12 arêtes**, **5 feuilles pures** dont `internal/fibc`) + workers natifs IPC JSONL v3 |
| **Algorithmes clés** | Takahashi 2 carrés (`fast`), Matrix symétrique / Strassen (`matrix`), `fft`, `gmp`, **hybride Fermat `<= 192M` mots + NTT 3×64b `5-smooth` `> 192M` mots** (Direct / Compact) | `iterative`, `matrix`, `fast` ; NTT binaires multi-cœurs base `2^32` (Go/Rust, 2 premiers 64b) et `2^26` (TS, 3 premiers 32b, `worker_threads`) ; Python 100 % `int` Karatsuba (`ADR-0006`) | Takahashi 2 carrés sur `cpu-flint` (`flint_mpn_sqr`), `cuda-cufft` (FP64 R2C) et `cuda-ntt` (2×64 bits + radix-3 + CRT + CUB) | `C2` CPU NTT 3×64b (Mont `0 DIVQ`), `C3` CUDA NTT 3×64b + **`C(0-compact)` `0→25B`** + `C(i)` prioritaire + `Pipeline3Stage` `MADV_HUGEPAGE` + `C(iii)` (`N_fft=2^32`) + `O_DIRECT`, `C4` `Milestone DAG`, `C5` `L1-Tiled`/`stride`/`stream` |
| **Plage d'indices** | **Vérifié et certifié jusqu'à `100B` en Go pur (`0 CU`)** (`10B` `8,13 s` Win / `8,78 s` WSL2 `gc=0`, `50B` `58,36 s`, `100B` `1m 59,78 s` Direct / `2m 35,72 s` Compact `28,32 Gio`) | Bornée par contrat : **$N \le 10^{10}$ (`10B`)** (Go/Rust/TS NTT ; Python rapide `≤ 10M`), **$N \le 100\,000$** (`--list` streaming) | Vérifié localement jusqu'à **$N = 10^{10}$ (`10B`)** (`1,43 s` wall `cuda-ntt` RTX 5080) ; capacité théorique `cuda-ntt` **$2{,}227 \times 10^{11}$** (`G4` 96 Go) | **Vérifié localement jusqu'à `100B` (`0 CU`)** (`10B` **`1,092 s`** WSL2, `50B` **`8,243 s`**, **`100B` `18,55 s` Win / `18,78 s` WSL2**, `--spill on` `38,28 s`, DAG **`19,89 s`** Win), streaming `0..100B` et `J5` Colab 4 piliers |
| **Sortie nominale** | `-format none\|bin\|sci`, `-precision 1..34`, `-list` / `-range` streaming `"FIBC"` v1 (`256 KiB` déroulé `4×`, `0 unsafe`) | `--format bin\|exp\|none`, `--exp`, `--precision 1..34`, `--list N\|A..B\|n1,n2,...` streaming `"FIBC"` v1 (`ADR-0006`, zéro base 10) | 5 sous-commandes (`run`, `list`, `verify`, `bench`, `colab`), `"FIBC"` v1 (+ `--zstd`), `sci` `O(1)`, `protocol_version = 2`, JSON `schema_version = 2` (zéro base 10) | **9 sous-commandes** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`), `"FIBC"`/`"FIBS"`/`"FIBM"` v1 (+ `--zstd` subprocess), `sci` `O(1)`, `protocol_version = 3`, JSON `schema_version = 1` |
| **État vérifié dans le dépôt** | Porte `check.sh`/`check.ps1` verte, couv. **93,4 %** Win / **93,3 %** WSL2, `0 unsafe`, `960` `Test*`, **`7` fuzzers** (dont `FuzzNTTMulSqr`), **17 ADR**, **certifié `100B`** | `npm run check` vert Windows 11, **549 tests** de contrat (`132 × 4` + `6` ORA + `15` HAR), **77 gardes `PERF-*`**, **6 ADR**, `oracle.fibc` | Porte Go `0 CU` verte (**90,4 %** Win / **90,9 %** WSL, `118` tests, **10 invariants**), `check-wsl.sh` vert (`28/28` `feature_map`), `10B` certifié local RTX 5080 + Colab durci (`A100`/`L4`/`T4`) | Portes `check.ps1`/`make check`/`check-wsl.sh` vertes (**91,1 %** Win / **90,7 %** WSL, `internal/fibc` **96,9 %** / **95,4 %**, **`10,7M`** fuzz), `126` `Test*`, **12 invariants**, `0` spill PTX, `32/32` `FM`, **1 ADR**, `100B` local `0 CU` (`18,55 s`) + `J5` `0,19 CU` |

En complément des portes propres à chaque laboratoire, le module autonome [`tests/`](../tests/README.md) (`github.com/agbruneau/Fibonacci/tests`, zéro dépendance externe, `0 CU` strict) vérifie la **parité binaire `"FIBC"` v1 et `sci` `O(1)` inter-approches sur 13 cibles + `fibgpu verify` / `fibcpugpu verify`**, jusqu'à **`10B`** en streaming `O(1)` RAM (`extreme`) et **`50B`/`100B` + `stream 0..1B`** (`ultra`), tandis que [Web Cockpit (`cockpit/`)](../cockpit/README.md) orchestre localement (`127.0.0.1:8765`, `0 CU`, **21 paquets Go**, **52 routes HTTP** dont **47 REST + 2 SSE**, **6 invariants AST**, **13 vues fonctionnelles / 5 onglets Experts**, **22 suites / 125 tests Vitest**, design system **Black Dark Blueprint**) les quatre approches, la suite consolidée et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html).

---

### 3.2 Contexte d'affaires (*Business context*)

Le monorepo est un **laboratoire d'ingénierie logicielle et de calcul haute performance** (© 2026 André-Guy Bruneau, licence Apache 2.0) visant six objectifs de valeur complémentaires :

- **Objectif 1 — Démontrer la maîtrise d'une architecture Go haute performance (`FibCPU/`)** : pousser Go pur (`0 unsafe`) jusqu'à **`F(100B)` (`1m 59,78 s` Direct / `2m 35,72 s` Compact `28,32 Gio`)** et `F(10B)` en `8,13 s` Win / `8,78 s` WSL2 sans sacrifier la lisibilité, la testabilité ni le verrouillage architectural (Clean Architecture 23 paquets / 48 arêtes, hybride Fermat + NTT 3×64b `5-smooth`, PGO, arène `~2,66×`, `GCController` monotone non-STW, TUI).
- **Objectif 2 — Comparer rigoureusement plusieurs écosystèmes sous contrat strict (`FibPolyglotte/`)** : évaluer les comportements, temps de réponse CLI, moteurs NTT binaires en bibliothèque standard pure et méthodes d'ingénierie entre Go, Rust, TypeScript et Python sans code partagé.
- **Objectif 3 — Repousser l'échelle du calcul exact certifié sur matériel accéléré (`FibGPU/`)** : concevoir et valider une chaîne hybride CPU AVX2 / GPU CUDA atteignant `F(10B)` sous la seconde de calcul (`963 ms` RTX 5080, `781 ms` A100) avec preuve `< 2 Ko` et contrôle strict des coûts cloud (`0 CU` par défaut).
- **Objectif 4 — Certifier `1B..100B` en local (`0 CU`), le streaming `0..100B` et l'orchestration 4 piliers (`FibCPUGPU/`)** : franchir `F(100B)` (`13,9716 Go` exacts) localement grâce à la NTT 3×64 bits C++20/CUDA, `"spill-odirect"` (`<= 21,0 Gio`), `C(0)`–`C(iii)` Bailey, `Milestone DAG`, `L1-Tiled`/`stride`/`stream` $O(1)$, la feuille pure `internal/fibc` (`"FIBC"`/`"FIBS"`/`"FIBM"` v1, `sci` `O(1)`, `zstd` sans shell) et le jalon opt-in `J5` à 4 piliers (`0,19 CU`).
- **Objectif 5 — Prouver l'interopérabilité transversale sans régression (`tests/`)** : valider de bout en bout le contrat commun `"FIBC"` v1 + `sci` `O(1)` sur l'ensemble des **13 cibles** locales en `0 CU`, des petits indices golden jusqu'à `10B` (`extreme`) et `50B`/`100B` + `stream 0..1B` (`ultra`).
- **Objectif 6 — Unifier le pilotage, la métrologie et l'exploration architecturale (`cockpit/` & `architecture/atlas/`)** : fournir une console Web locale confinée (`127.0.0.1:8765`, `0 CU` par défaut, thème **Black Dark Blueprint** conforme WCAG AA/AAA et [`AGENTS.md`](../AGENTS.md)) et un Atlas interactif 100 % hors ligne.

**Exigences non fonctionnelles et contraintes structurantes** :

| Catégorie | Exigence / contrainte vérifiée |
|---|---|
| **Exactitude** | Refus de toute vérification tautologique dans les 4 approches et dans `tests/` : oracles indépendants (`26` goldens itératifs `FibCPU`, `2 001` trames Binet binaires `oracle.fibc`, Binet intervalles + 8 défis premiers aléatoires hors `36`/`39` `FORBIDDEN_PRIMES` + parité SHA-256 directe `FibGPU`/`FibCPUGPU` ↔ `FibCPU` ↔ `FibPolyglotte`). |
| **Isolation** | Chaque sous-projet conserve sa propre configuration (`go.mod`, `package.json`, `.gitignore`, `.gitattributes`) et reste exécutable indépendamment ; les dossiers voisins sont strictement en lecture seule depuis `FibGPU/`, `FibCPUGPU/` (`MonorepoIsolation` / `NoNeighborInternalImports`), `tests/` et `cockpit/`. |
| **Maîtrise des coûts cloud** | Toute commande locale, toute porte qualité par défaut et la totalité de `tests/` consomment strictement **`0 CU`** (`ErrColabForbidden` dans `tests/runner`, `ZeroCULocalPaths` dans `FibCPUGPU` et `cockpit/`) ; l'exécution Google Colab est opt-in (`--target colab|hybrid`) et encadrée par `SessionGuard`/`ClusterGuard` + `NoHybridFlagOutsideColab`. |
| **Qualité vérifiable** | Plancher bloquant de couverture à **`90,0 %`** sur les modules Go (`FibCPU` **`93,4 %` Win / `93,3 %` WSL2**, `FibGPU` `90,4 %` Win / `90,9 %` WSL, **`FibCPUGPU` `91,1 %` Win / `90,7 %` WSL dont `internal/fibc` `96,9 %` / `95,4 %` et `12` invariants**) ; **549 tests** de contrat (`77` `PERF-*`) dans `FibPolyglotte` ; **30 tests** consolidés (`13` cibles, `ultra`) dans `tests/` ; **`183` tests Go (`6` invariants AST) + `22` suites / `125` tests Vitest + `4` specs / `11` tests Playwright E2E** dans `cockpit/`. |
| **Conformité juridique** | Licence globale [`LICENSE`](../LICENSE) Apache 2.0 ; conservation obligatoire de la notice BSD-3-Clause pour `bigfft` ([`NOTICE`](../NOTICE), embarquée dans l'image Docker `FibCPU`). |

---

### 3.3 Vue conceptuelle de la solution (*Conceptual solution overview*)

Le monorepo est organisé en **quatre silos autonomes** documentés sous `architecture/` (incluant l'Atlas interactif `architecture/atlas/`), vérifiés transversalement par la suite consolidée `tests/` et pilotés localement par **Web Cockpit (`cockpit/`)**. Les couplages inter-projets restent strictement en lecture seule ou boîte noire : les **ponts oracles binaires `FibGPU`/`FibCPUGPU` → `FibCPU`**, l'**exécution boîte noire des 13 cibles par `tests/`**, et l'**orchestration sans shell de `cockpit/`**.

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
            F3["5 feuilles pures : internal/fibc (FIBC/FIBS/FIBM v1, sci O(1), zstd) · dag · oracle · sysinfo · colab"]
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

**Principes conceptuels transverses** :
- **Séparation calcul / représentation / preuve** : la conversion base 10 ($O(M(B)\log B)$) est désormais totalement éliminée des quatre modules. Tous produisent en nominal des trames binaires `"FIBC"` v1 ($O(B)$ en streaming) et une notation scientifique `sci`/`exp` en $O(1)$ sans `float64`, complétés par `"FIBS"` v1 et `"FIBM"` v1 côté `FibCPUGPU/internal/fibc`.
- **Vérification mécanique de l'architecture et de la parité** : les frontières internes sont compilées et testées (`internal/arch_test.go` dans `FibCPU` 48 arêtes, `FibGPU` 9 arêtes et `FibCPUGPU` 12 arêtes, `10` invariants dans `FibGPU`, `12` invariants dans `FibCPUGPU`, `6` invariants AST dans `cockpit/`, `HAR-6` et `77` gardes `PERF-*` dans `FibPolyglotte`), et la parité inter-approches est scellée par `tests/` jusqu'à `10B` (`extreme`) et `50B`/`100B` (`ultra`).
- **Orientation par cas d'usage** : l'arbre et la matrice de choix complets figurent dans [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md) § 3.

---

### 3.4 Architecture détaillée de la solution (*Solution architecture*)

#### 3.4.1 Architecture de l'information (*Information architecture*)

Le domaine manipule un vocabulaire restreint mais strictement typé entre cinq classes d'artefacts d'information :

| Classe d'information | Contenu et sémantique | Propriétaire / source vérifiée |
|---|---|---|
| **Paramètres de calcul** | Indice $n \ge 0$ (`uint64`), spécifications de liste/plage/pas (`N`, `A..B`, `n1,n2,...`, `--step Δ`), sélection d'algorithme ou de moteur (`fast`, `matrix`, `fft`, `gmp`, `all`, `cpu-flint`, `cuda-cufft`, `cuda-ntt`, `cpu`, `cuda`, `auto`), format (`none`, `bin`, `sci`/`exp`, `digest`, `sci-bin`, `mod`), précision `P ∈ [1, 34]`, cible (`local`/`colab`/`hybrid`), politique `--spill` et paliers `FIB_TEST_TIER`. | `FibCPU/internal/config`, `FibPolyglotte/CONTEXT.md`, `FibGPU/internal/cli`, `FibCPUGPU/internal/{cli,dag}`, `tests/runner` |
| **Résultats et métadonnées** | Trames binaires `"FIBC"` v1 (+ `.zst` côté `FibGPU`/`FibCPUGPU`), flux streaming **`"FIBS"` v1** et **`"FIBM"` v1** (`FibCPUGPU/internal/fibc`), notation scientifique `O(1)` (`sci`/`exp`), `bitlen`, `num_limbs`, empreinte SHA-256 sur flux décompressé, digest 3-hash `{xor64, sum64, indexed_mix_xor64}`, rapports `.json` + `.md` (`FIB_REPORT_PATH`). | `FibCPU/internal/fibc`, `FibCPU/internal/bigfft`, `FibPolyglotte/contracts/`, `FibGPU/internal/fibc`, `FibCPUGPU/internal/fibc`, `tests/fibc` |
| **Preuves et vérifications** | Échange JSONL v2 (`FibGPU`) et **IPC JSONL v3 (`FibCPUGPU`)** (`INIT → COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM → DONE`, `16` résidus modulaires, `cassini_ok`, `step_check_ok`, `tail_zero_ok`, `doubling_ok`, `max_roe`), `LIST_RESULT`, comparaison `--algo all`, recherche différentielle et preuves modulaires 8 premiers de `tests/`. | `FibGPU/internal/protocol`, `FibCPUGPU/internal/{protocol,oracle}`, `FibPolyglotte/contracts/differentiel.ts`, `FibCPU/internal/orchestration`, `tests/{conformance,highvalue}` |
| **Oracles de référence** | Jeux de vérité indépendants générés hors des moteurs testés : `26` goldens itératifs (`N ≤ 200 000`), `2 001` trames Binet binaires (`oracle.fibc`, `229 464 o`), `6` vecteurs canoniques `.fibc` alignés entre `FibGPU/contracts` et `FibCPUGPU/contracts`, tables des `36` (`FibGPU`) et **`39` `FORBIDDEN_PRIMES`** (`FibCPUGPU`). | `FibCPU/cmd/generate-golden`, `FibPolyglotte/contracts/generer_oracle.py`, `FibGPU/contracts/vectors.json`, `FibCPUGPU/contracts/`, `FibCPUGPU/internal/oracle` |
| **Gouvernance, métrologie & cockpit** | **25 ADR** (`17` `FibCPU`, `6` `FibPolyglotte`, `1` `FibGPU`, `1` `FibCPUGPU`), politique [`AGENTS.md`](../AGENTS.md), profils de calibration JSON (`v5` `FibCPU`, `~/.fibcpugpu_calibration.json` TTL `7 j` `FibCPUGPU`), PGO `default.pgo`, plans `Milestone DAG`, journaux de jobs/campagnes (`JSONL` `.bak` / `SQLite` WAL), `16` événements SSE, `22` `ErrorCode` / `16` `ErrorActionID` et manifeste Atlas (`manifest.json`). | `*/docs/adr/`, `AGENTS.md`, `FibCPUGPU/internal/{bench,colab}`, `cockpit/internal/{store,api,config}`, `architecture/atlas/manifest.json` |

#### 3.4.2 Architecture applicative (*Application architecture*)

Chaque approche — ainsi que la suite consolidée et Web Cockpit — adopte une topologie applicative proportionnée à son mandat :

- **Approche 1 — `FibCPU/` (monolithe modulaire en Clean Architecture)** — fiche complète : [`approche-1-fibcpu.md`](approche-1-fibcpu.md)
  - **23 paquets Go** (`21` de production, `139` fichiers `.go` prod / **`27 127` LOC** et `143` fichiers `*_test.go` / **`38 176` LOC**, incluant `23` sources `bigfft` et `internal/fibc`, `960` `Test*`, `54` `Benchmark*`, **`7` `Fuzz*`** dont `FuzzNTTMulSqr`) organisés en couches strictes `cmd/fibcalc` → `internal/app` → `internal/orchestration` → `internal/fibonacci` → `internal/bigfft`, avec **48 arêtes d'import internes exactes** verrouillées par liste blanche dans [`FibCPU/internal/arch_test.go`](../FibCPU/internal/arch_test.go) (ajout de la feuille pure `internal/fibc` et de l'arête `internal/cli → internal/fibc`).
  - Moteurs derrière l'interface `Calculator` et `FibCalculator` : `fast` (Takahashi 2 carrés + `bigfft` récursif), `matrix` (symétrique 3 produits / 2 carrés + Strassen-Winograd), `fft` (`FFTOnlyStrategy`), `gmp` (`-tags gmp`). Sorties `-format none|bin|sci`, listes/plages streaming `-list` et `-range` ; base 10 et `-last-digits` supprimés.
  - Optimisations `ADR-0016` & **`ADR-0017`** : moteur hybride Fermat (`<= 192M` mots) + **NTT 3×64 bits `5-smooth` 4-step *Strip-Mined L2-Fused*** (`> 192M` mots : `50B`/`100B`, Garner 192b parallèle, modes Direct & Compact sous `--memory-limit < 48G`), `takahashiCombine` parallèle 2 passes, budget par morceaux (`15,81 GiB` @ `10B`, `26,10 GiB` @ `50B`, `38,22 GiB` @ `100B`), I/O `"FIBC"` v1 `256 KiB` déroulé `4×` (`0 unsafe`), arène `~2,66×` + `detachedResult`, `largeWordPools` + `PurgeLargeWordPools`, `parallelSteal`, `REV-14`, `GCController` non-STW et `sci` `O(1)`.

- **Approche 2 — `FibPolyglotte/` (quatre applications isolées à 2 *seams*)** — fiche complète : [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md)
  - **Zéro code partagé** ([`ADR-0001`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) entre **Go** (`3 181` LOC), **Rust** (`3 455` LOC `src/*.rs`), **TypeScript** (`2 973` LOC) et **Python** (`671` LOC), unifiés par contrat CLI binaire `"FIBC"` v1 + `--exp` `O(1)` + `--format none` (`ADR-0006`, **549 tests** et **77 gardes `PERF-*`**).
  - Chaque langage sépare **Seam 1** (bibliothèque pure) et **Seam 2** (adaptateur CLI manuel, [`ADR-0002`](../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)), avec bornes `MAX_TERM = 10B` et `MAX_LIST = 100 000` (`--list N|A..B|n1,n2,...` en streaming `O(N)` RAM sur 2 tampons roulants).
  - Moteurs post-`ADR-0006` : Go et Rust utilisent une **NTT binaire base `2^32`** (2 premiers 64 bits, CRT 128 bits sans division, parallélisme stdlib) jusqu'à `10B` ; TypeScript une **NTT binaire base `2^26`** (3 premiers 32 bits, `worker_threads` + `SharedArrayBuffer`) ; **Python** 100 % `int` natif (Karatsuba `O(N^{1,585})`, sans `decimal.Decimal`/`libmpdec` ni `gmpy2`, compromis assumé dans [`ADR-0006`](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md)).

- **Approche 3 — `FibGPU/` (orchestrateur Go zéro dépendance + workers natifs)** — fiche complète : [`approche-3-fibgpu.md`](approche-3-fibgpu.md)
  - Orchestrateur Go en bijection verrouillée : **9 paquets, 9 arêtes d'import internes, 3 feuilles pures** (`internal/fibc`, `internal/oracle`, `internal/colab`), 2 paquets `*_test.go`-only (`internal`, `contracts`), zéro cycle ([`FibGPU/internal/arch_test.go`](../FibGPU/internal/arch_test.go)) et **10 invariants mécanisés** ([`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), incluant `NoBase10Residuals`). Analyse CLI manuelle sur **5 sous-commandes** (`run`, `list`, `verify`, `bench`, `colab`), `protocol_version = 2` et JSON `schema_version = 2`.
  - **3 moteurs natifs** compilés et vérifiés en WSL2 derrière Takahashi : `cpu-flint` (C17 AVX2 `flint_mpn_sqr` 64 bits + `--list-range` / `--list-stdin` natifs), `cuda-cufft` (C++20/CUDA FP64 R2C + `SignedCarryOp` + CUB) et `cuda-ntt` (2 premiers 64 bits déterministes, NTT 4-step DIF/carré/DIT fusionné, extension radix-3 $3 \cdot 2^{30}$, CRT `uint128`, `CarryOp` CUB et staging hôte borné). Durcissements Colab (`3941b4e`) : `classifyExitZeroStderrAuth`, conversion `wslpath -u` pour `--config` Windows, `check-colab-smoke.sh` et intégration `colab-mcp` validée.

- **Approche 4 — `FibCPUGPU/` (orchestrateur Go zéro dépendance + C++20/CUDA `C2`–`C5` + `C(0)` + `J5`)** — fiche complète : [`approche-4-fibcpugpu.md`](approche-4-fibcpugpu.md)
  - Orchestrateur Go `1.26+` 0-dep verrouillé en bijection : **11 paquets, 12 arêtes d'import internes, 5 feuilles pures** (`internal/{colab,dag,fibc,oracle,sysinfo}`), `58` `.go` prod / `29` `*_test.go`, `126` `Test*`, `7` `Benchmark*`, `4` `Fuzz*` (`10,7M` exéc.), `18` headers `engines/common/*.hpp`, 2 paquets `*_test.go`-only (`internal`, `contracts`), zéro cycle ([`FibCPUGPU/internal/arch_test.go`](../FibCPUGPU/internal/arch_test.go)), **12 invariants mécanisés** ([`FibCPUGPU/internal/invariants_test.go`](../FibCPUGPU/internal/invariants_test.go)), **9 sous-commandes CLI** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`), `protocol_version = 3`, JSON `schema_version = 1` et `32/32` scénarios [`feature_map.md`](../FibCPUGPU/contracts/feature_map.md).
  - **Feuille pure [`FibCPUGPU/internal/fibc`](../FibCPUGPU/internal/fibc/doc.go)** (`doc.go`, `fibc.go`, `fibs.go`, `fibm.go`, `sci.go`, `zstd.go`) : codecs streaming $O(1)$ RAM `"FIBC"` v1 (mono-/multi-trames, `fibcFrameState`, réducteur Möller–Granlund `rem128Preinv`), `"FIBS"` v1 (blocs 64 termes `delta_exp10_mask` par lots de `128`, pied SHA-256), `"FIBM"` v1 (bijection `word_bytes ↔ (modID, modVal)`, `crt2x32`, chemin rapide $O(1)$ pour `2^64`/`2^32`, pied SHA-256), formateur `sci` `O(1)` (`P ∈ [1, 34]`, tables `pow10Table2J`/`invPow10Table2J` certifiées `2 048` bits, fenêtres `128/256/512` bits) et streaming subprocess `zstd` sans shell (repli WSL borné `16` entrées, priorité `EPIPE`). Couverture vérifiée **`96,9 %`** Win / **`95,4 %`** WSL2 `-race` (`91,1 %`/`90,7 %` dépôt), **`10,7M`** exécutions fuzz (`0` échec), jusqu'à `3 832 Mo/s` (`FIBC`), `3 286 Mo/s` (`FIBS`), `3 621 Mo/s` (`FIBM`) et `3,41 µs` (`sci F(100B)`).
  - **Moteurs natifs C++20/CUDA sans lien GMP/Zstd/cuFFT (Piste 2)** : `C2` CPU NTT 3×64b (Montgomery `0 DIVQ`, `parallelSteal` `+26,90 %` / `+30,24 %`, `0` `zmm`), `C3` CUDA NTT 3×64b (`152,55 G-papillons/s`, **`0` spill PTX `sm_75..sm_120`**, préfixe **`C(0-compact)` 100 % VRAM `0 → 25B`**, `C(i)` prioritaire devant `C(ii-b)` avec `50B` en `C(i)-2buf` et `100B` en `C(i)`, fix `Pipeline3Stage` `cap_words = 2*L+8` + `MADV_HUGEPAGE`, `bailey_4step.cu` `blk_w_` à `N_fft=2^32`, `SelectRAMPolicy > 100B`, `"spill-odirect"` `20,74 Gio`), `C4` `Milestone DAG` (**`19,89 s`** Win, `3,17×`), `C5` `L1-Tiled` (`4 567 t/s`), `stride` $Q^\Delta$, `range_hbm.cu` et `stream` `0..100B` GDDR7 (`819,31 Go/s`), plus orchestration opt-in `J5` à 4 piliers (`0,19 CU`, `0` fuite). Couverture dépôt : **`91,1 %`** Win / **`90,7 %`** WSL2.

- **Couche transversale — Suite de tests consolidée (`tests/` + `scripts/test-consolidated.{ps1,sh}`)** — documentation : [`tests/README.md`](../tests/README.md)
  - Module Go autonome `github.com/agbruneau/Fibonacci/tests` (**0 dépendance externe**, **4 paquets**, **30 tests top-level** : `11` + `6` + `9` + `4`) :
    - `./fibc` : parseur/validateur `"FIBC"` v1 en streaming `O(1)` RAM, hachage SHA-256 à la volée et oracle modulaire à 8 premiers (`FastDoublingModUint64`).
    - `./runner` : registre unifié des **13 cibles** (`fibcpu:{fast,matrix,fft,all}`, `poly:{go,rust,ts,py}`, `fibgpu:{cpu-flint,cuda-ntt,cuda-cufft}`, **`fibcpugpu:{cpu,cuda}`**) + `fibgpu verify` et **`fibcpugpu verify`**, compilation optionnelle (`FIB_AUTO_BUILD`), pont WSL2 direct (`wsl -e`) et garde stricte `0 CU` (`ErrColabForbidden`).
    - `./conformance` : `26` goldens `N = 0..200000`, `oracle.fibc`, `352` vérifications `sci` (`P ∈ {1, 7, 15, 34}`), listes streaming, identités algébriques inter-approches, vérification croisée `fibgpu verify` et `fibcpugpu verify`, et contrats d'erreur négatifs.
    - `./highvalue` : validation par paliers (`standard` `1M`/`10M`, `high` `+ 100M`/`1B`, `extreme` `+ 10B` en streaming `O(1)` RAM sur `~868 Mo`, **`ultra` `+ 50B`/`100B` preuve `< 2 Ko` + `TestHighValueUltraStreamParity1B` `CPU == CUDA`**), identités modulaires à `1M` (`TestHighValueModularIdentities`) et garde VRAM `cuda-cufft` à `10B` (`exit 4`, `TestHighValueVRAMGuard10B`).

- **Interface d'orchestration locale — Web Cockpit (`cockpit/` + `scripts/cockpit.{ps1,sh}`) & Atlas (`architecture/atlas/`)** — documentation : [`cockpit/README.md`](../cockpit/README.md)
  - **Backend Go `1.26`** (`github.com/agbruneau/Fibonacci/cockpit`) : **21 paquets Go** (`+ internal/adapters/fibcpugpu`, `20` paquets testés + `web/`, **`183` `Test*`**), **52 routes HTTP** (**47 REST `/api/v1/*`** dont `5` routes `/api/v1/fibcpugpu/{doctor,range,stride,stream,calibrate}` + **2 flux SSE** + **2 routes confinées `/architecture-docs*`** + **1 SPA `GET /`**), **16 événements SSE** (incluant `locks.updated` et `colab.sessions`), **22 `ErrorCode`** et **16 `ErrorActionID`**, ordonnanceur à **5 verrous ordonnés**, `PersistingEventSink`, persistance `JSONLStore` (avec secours `.bak`) ou `SQLite` WAL (`--store jsonl|sqlite`), décodage dual `FibGPU` v2 / `FibCPUGPU` v1, servi exclusivement sur `127.0.0.1:8765` en **`0 CU` par défaut**.
  - **Frontend SPA React `19` / Vite `6` / TypeScript `ES2023`** embarquée (`-tags embed_ui`) : design system **Black Dark Blueprint** + Modern Web Guidance ([`AGENTS.md`](../AGENTS.md)) — **7 `@layer` CSS** (`reset, tokens, base, layout, components, views, utilities`), WCAG AA (`>= 4,5:1`), 1.4.11 (`>= 3,0:1`), thème `high-contrast` AAA (`>= 7,0:1`) et `forced-colors: active` ; `0` prop `style={{...}}` inline JSX (`LogViewer.tsx` seul CSSOM), `0` suppression de lint.
  - **Topologie UI & tests** : **7 vues top-level** (`1 Tableau de bord` `g d`, `2 Studio` `g s`, `3 Experts` `g e`, `4 Benchmarks` `g b`, `5 Conformité & .fibc` `g i`, `6 Historique` `g h`, `7 Architecture` `g a`) / **13 vues fonctionnelles** (**`5` onglets Experts** incluant `FibCPUGPU (C2-C5 · 0 CU)` + `FibcInspectorView` multi-trames dans `ConformanceView`), **21 fichiers `views/`** (`+ FibCpuGpuExpertView.tsx`), **18 composants `.tsx`**, **8 hooks / 4 providers**, `LogRingBuffer` ; **22 suites / 125 tests Vitest** et **4 specs / 11 tests Playwright E2E** (incluant `v2-colab-mock.spec.ts`).
  - **Atlas interactif intégré (`architecture/atlas/`)** : généré hors ligne par Archify CLI sur la révision `f9316d91` (`2026-12-15`, voir [`atlas/README.md`](atlas/README.md)) — **5 diagrammes Archify** (`213` citations vérifiées) et **6 diagnostics Code Analysis** (`382` fichiers analysés, `73` modules, `170` arêtes, `243` constats : `0` erreur, `78` avertissements, `165` infos, `0` cycle d'import runtime, incluant `analysis-fibcpugpu-go.html`) = **11 artefacts HTML** (`100 %` hors ligne), servi en lecture seule par [`cockpit/internal/docsapi/store.go`](../cockpit/internal/docsapi/store.go) (`os.Root`, rejet symlinks `SEC-FS-01`, `presentation.html` hors `os.Root`) avec synchronisation thème temps réel `fibonacci:theme-sync` v1 même origine et validation par [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) (`3/3` PASS) et [`harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) (`11/11` PASS).
  - **6 invariants statiques** verrouillés par AST dans [`cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go) (`SEC-EXEC-01`, `NFR-PORT-01`, `SEC-CU-01`, **`NoHybridFlagOutsideColab`**, isolation `P1` couvrant aussi `FibCPUGPU`, `SEC-FS-02`).

#### 3.4.3 Architecture des données (*Data architecture*)

Les quatre laboratoires de calcul et `tests/` sont **strictement sans base de données** (flux binaires en mémoire/streaming, fichiers plats canoniques, profils de calibration JSON et oracles immuables) ; seul **Web Cockpit (`cockpit/`)** maintient un stockage local d'exploitation (`JSONLStore` avec rotation/secours `.bak` par défaut, ou `SQLite` WAL via `--store sqlite`, plus `FileStore` confiné par `os.Root` sous `.cockpit-data/`).

- **Format binaire canonique partagé `"FIBC"` v1** (implémenté à l'identique dans `FibCPU/internal/fibc`, `FibPolyglotte/` Go/Rust/TS/Python, `FibGPU/internal/fibc` + workers C/CUDA, **`FibCPUGPU/internal/fibc` + workers C++20/CUDA**, et `tests/fibc`) :
  - En-tête fixe de **24 octets petit-boutiste** : `[0..4]` magie `"FIBC"`, `[4..8]` `version = 1` (`uint32_le`), `[8..16]` `n` (`uint64_le`), `[16..24]` `bitlen` (`uint64_le`, invariant `bitlen == 0` ssi `n == 0`).
  - Charge utile : $L = 0$ si `bitlen == 0`, sinon $\lfloor(\text{bitlen} - 1)/64\rfloor + 1$ limbes `uint64_le` (LSW-first), limbe de tête non nul ($64(L-1) + \text{bitlen}_{64}(\text{top}) = \text{bitlen}$), taille exacte $24 + 8L$ octets, zéro octet parasite, pas de checksum interne.
  - **Listes streaming** : concaténation directe de trames `"FIBC"` v1 auto-cadrées sans séparateur (ex. `-list 0,10,93` = `24 + 32 + 32 = 88` octets) ; `FibCPUGPU/internal/fibc` ajoute `fibcFrameState` réutilisable, `ReadTopWindow` en `Seek` $O(1)$ et le réducteur Möller–Granlund `rem128Preinv`.
  - **Compression optionnelle (`--zstd`)** : cadre RFC 8878 (`28 B5 2F FD`) ; `FibGPU` ajoute xxHash64 (`libzstd` côté natif + `zstd -dc` / repli `fib_flint`), tandis que **`FibCPUGPU/internal/fibc/zstd.go`** opère 100 % en sous-processus direct sans shell (`zstd -dc` / `zstd -1 -T0`, repli Windows `wsl.exe -e` avec cache `HOME` borné à `16`, priorité `EPIPE`, zéro `libzstd`). Le SHA-256 porte toujours sur le flux `"FIBC"` v1 décompressé.
- **Formats binaires de streaming (`FibCPUGPU/internal/fibc`, `GM-STREAM-05`/`06`)** :
  - **`"FIBS"` v1 (`fibs.go`)** : en-tête `32` o LE (`precision ∈ [1, 34]`, `flags` requis `0x06` + `0x01` ssi `P >= 19`, `[start..end]`, `mantissa_bytes ∈ {8, 16}`, `block_terms = 64`, `start_exp10` 48b `< 2^40`), blocs de `64` termes lus par lots de `128` (`delta_exp10_mask` + mantisses canoniques $[10^{P-1}, 10^P - 1]$ avec `q_0 == 0`), clos par un pied `SHA-256` `32` o.
  - **`"FIBM"` v1 (`fibm.go`)** : en-tête `32` o LE (`word_bytes ∈ {4, 8}`, `modulus_id ∈ [0..4]`, `[start..end]`, `modulus_value`), bijection stricte `word_bytes ↔ (modulus_id, modulus_value)` (incluant `crt2x32` `(10^9+7 << 32) | 998244353`), chemin rapide $O(1)$ `fibmCheckNone` pour `2^64` et `2^32`, pied `SHA-256` `32` o.
- **Notation scientifique `O(1)` canonique (`sci` / `--exp`)** : `"0"` pour $F(0)$, sinon `<d>.<P-1 chiffres>e+<exp>` (`<d>e+<exp>` si $P = 1$), $P \in [1, 34]$ (défaut `7`), exposant d'au moins 2 chiffres, arrondi IEEE *half-to-even* avec report `9.999... → 1.000...e+(e+1)`, calculée sans `float64` ni base 10 ; [`FibCPUGPU/internal/fibc/sci.go`](../FibCPUGPU/internal/fibc/sci.go) emploie `u128` exact + fenêtrage dirigé `128/256/512` bits (`strictUpper`) sur tables `pow10Table2J`/`invPow10Table2J` certifiées `2 048` bits (`34 ns` pour `F(94)`, `3,41 µs` pour `F(100B)`).
- **Oracles et vecteurs versionnés** :
  - [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) : 26 paires jusqu'à $N = 200\,000$.
  - [`FibPolyglotte/contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc) : 2 001 trames `"FIBC"` v1 (`F(0)..F(2000)`, `229 464` octets, Binet binaire `math.isqrt`, `ORA-01`–`ORA-06`).
  - [`FibGPU/contracts/vectors.json`](../FibGPU/contracts/vectors.json) et [`FibCPUGPU/contracts/`](../FibCPUGPU/contracts/) : 6 fichiers dorés `fib_{0,1,2,10,93,94}.fibc` alignés bit-à-bit (frontière `n=93` 64b → `n=94` 65b).
- **État persistant local, `"spill-odirect"` et atomicité** : caches de calibration `~/.fibcalc_calibration.json` (`ProfileVersion == 5`, `FibCPU`) et `~/.fibcpugpu_calibration.json` (ABBA 3 tours, `TTL = 7 j`, écriture atomique, `FibCPUGPU`) ; débordement temporaire `"spill-odirect"` (`O_DIRECT` + `posix_fallocate`, nettoyé à la sortie) pour `100B` sur `< 33 Gio` RAM ; renommage atomique post-`PROOF` (`FibGPU`), post-`DONE` (`FibCPUGPU`) et `-o` (`FibCPU`) ; export double `.json` + `.md` (`FIB_REPORT_PATH`) côté `tests/`.

#### 3.4.4 Architecture d'intégration (*Integration architecture*)

Sept mécanismes d'intégration structurent les frontières internes et externes :

1. **Protocole JSONL v2 (`FibGPU`) et IPC JSONL v3 (`FibCPUGPU`) *commit-then-challenge* (`< 2 Ko`)** :
   - **`FibGPU` (`protocol_version = 2`)** : 3 lignes JSONL `<= 2 048` o (`COMMIT → CHALLENGE → PROOF` + `LIST_RESULT`) sur `stdin`/`stdout` locaux ou SSH Colab ; rapatriement `--export-bin` par streaming SSH brut + `rm -f`.
   - **`FibCPUGPU` (`protocol_version = 3`)** : session multi-jalons `INIT (111 o) → (COMMIT_ITEM 271 o → CHALLENGE_ITEM → PROOF_ITEM 514 o)* → DONE (111 o)` couvrant `calc`, `dag-list` (`--plan`), `range`, `stride` et `stream` (digest 3-hash) ; séparation **Mode A (`stdout`) / Mode B (`--ipc-out`)** lorsqu'un flux binaire brut transite sur `stdout` ; renommage atomique post-`DONE`.
2. **Ponts oracles binaires en lecture seule (`FibGPU`/`FibCPUGPU` → `FibCPU`)** : invocation locale de `../FibCPU/fibcalc(.exe) -n <N> -algo fast -format bin -q` pour une **parité SHA-256 `"FIBC"` v1 directe** jusqu'à $N \le 10^8$ (désactivable par `--no-fibcpu`), plus lecture des 26 goldens `FibCPU` sous garde `MonorepoIsolation`.
3. **Intégration boîte noire multi-approches (`tests/runner`)** : orchestre les **13 cibles** compilées (Windows natif + binaires ELF WSL2 `FibGPU`/`FibCPUGPU` via `wsl -e`) + `fibgpu verify` et `fibcpugpu verify`, normalise les drapeaux et valide `"FIBC"` v1 en streaming `O(1)` RAM jusqu'à `10B` (`extreme`) et `50B`/`100B` (`ultra`).
4. **Contrats CLI et divergence des codes de sortie** :
   - `FibPolyglotte` (`549` tests `contracts/cli.test.ts`), `FibGPU` (`28/28` `FM-01`–`FM-28`, JSON `schema_version = 2`) et `FibCPUGPU` (`32/32` `FM-01`–`FM-32`, JSON `schema_version = 1`, `NoGoRunInContracts`).
   - **Divergence connue des codes de sortie** (normalisée par `tests/runner` et `cockpit/internal/adapters/exitnorm.go`) : seuls `0` (succès) et `3` (discordance / échec de vérification) sont communs aux quatre approches ; `2` signifie *timeout* dans `FibCPU` mais *erreur d'usage* dans `FibPolyglotte`, `FibGPU` et `FibCPUGPU` ; `4` couvre config/RAM (`FibCPU`) vs infra/RAM/VRAM/disque/`FAT32` (`FibGPU`/`FibCPUGPU`) ; `5` couvre timeout/signal (`FibGPU`/`FibCPUGPU`, vs `130` dans `FibCPU`).
5. **Pont `zstd` sans shell (`FibGPU` & `FibCPUGPU/internal/fibc/zstd.go`)** : `FibGPU` délègue `.fibc.zst` à `zstd -dc` (repli `fib_flint --decompress-zstd`), tandis que `FibCPUGPU` gère lecture (`zstd -dc`) et écriture (`zstd -1 -T0`) par `os/exec` direct sans `libzstd` avec repli Windows `wsl.exe -e /usr/bin/env ... zstd` et cache `HOME` borné (`16`).
6. **Passerelles Google Colab (`FibGPU` & `FibCPUGPU` `J5`)** : pont WSL `google-colab-cli 0.8.1` (`--auth=adc`), durci dans `FibGPU` (`classifyExitZeroStderrAuth`, `wslpath -u`, `colab-mcp v1.0.1`) et étendu en `FibCPUGPU` `J5` vers l'orchestration 4 piliers (`--target colab|hybrid`, `ClusterGuard`, `HTTP 503`, `remote-build -arch=native`, *pull-queue*).
7. **API REST/SSE & pont thème Web Cockpit ↔ Atlas (`cockpit/`)** : **47 routes REST + 2 flux SSE** (`52` routes HTTP, incluant les `5` routes `/api/v1/fibcpugpu/{doctor,range,stride,stream,calibrate}`) véhiculant **16 événements SSE** avec `PersistingEventSink` et **16 `ErrorActionID`** ; pont `window.postMessage` même origine (`fibonacci:theme-sync` v1) synchronisant `ArchitectureView`, l'Atlas et les **11 artefacts** embarqués.

#### 3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)

| Approche / couche | Cibles matérielles & OS vérifiés | Conteneurisation / isolation | Dimensionnement mémoire & repères vérifiés |
|---|---|---|---|
| **`FibCPU/`** | Windows 11, Linux, macOS, WSL2 (Go `1.26.1+` ; `-tags gmp` avec CGO + `libgmp-dev` ; `-tags purego` ; `GOARCH=386` vérifié ; WASI exclu). | [`Dockerfile`](../FibCPU/Dockerfile) 2 étapes (`golang:1.26-bookworm` → `distroless/base-debian12` épinglés par digest OCI) ; [`.devcontainer`](../FibCPU/.devcontainer/devcontainer.json). | **Station 24T Core Ultra 9 275HX (`ADR-0017`, `0` swap)** : `10B` **`8,13 s`** Win / `8,78 s` WSL2 (`gc=0`, `bin 9,97 s`) ; `50B` `58,36 s` WSL2 (`23,27 Gio`) ; **`100B` `1m 59,78 s` Direct (`40,39 Gio`) / `2m 35,72 s` Compact `44G` (`28,32 Gio`) WSL2 et `2m 13,40 s` Win (`40,41 Gio`)**. |
| **`FibPolyglotte/`** | Windows 11 (Go `1.27.4`, Rust `1.99.1` GNU, Node `26.14.0`, Python `3.14.10`) et Linux (`check` validé). | Processus locaux isolés (`.build/fib.exe`, `rust/target/release/fib.exe`, `.build/ts/cli.js`, `python -I -S`). | **Suite consolidée Win 11 (`1M..10B` binaire `"FIBC"` v1)** : `poly:rust` `11,0 ms` (`1M`), `293,0 ms` (`100M`), `1,94 s` (`1B`), **`19,23 s` (`10B`)** ; `poly:go` `10,5 ms` (`1M`), `2,23 s` (`1B`), **`21,93 s` (`10B`)** ; `poly:ts` `43,5 ms` (`1M`), `1,79 s` (`100M`) ; `poly:py` `40,8 ms` (`1M`), `732,8 ms` (`10M`, Karatsuba `int`). |
| **`FibGPU/`** | Orchestrateur Go : Windows 11 PS 5.1, Linux, WSL2 (`0 CU`). Natifs : WSL2 Ubuntu 24.04 AVX2 + CUDA `13.0` (`sm_75..sm_120` + `compute_90`, `--cudart static`). Cloud : Google Colab opt-in (`A100`/`L4`/`T4` ; `TPU` exclus). | Binaire autonome Go + `build/fib_flint` (statique GMP/MPFR/FLINT) + `build/fib_cuda`. | **RTX 5080 Laptop 16 Gio + Core Ultra 9 275HX (WSL2, `0 CU`)** : `cuda-ntt` `10B` en **`962,8 ms` compute / `1,24–1,43 s` wall** (`141,1 MiB` RAM hôte) ; `cpu-flint` `10B` en `6,70 s` compute / `9,38 s` wall ; `cuda-cufft` `1B` en `484–625 ms` (garde VRAM `exit 4` à `10B`). **Colab `10B`** : `A100 cuda-cufft` **`780,6 ms`**, `A100 cuda-ntt` `944,8 ms`, `L4` `1,92 s`, `T4` `3,22 s`. |
| **`FibCPUGPU/`** | Orchestrateur Go & CPU `C2`/`C5` : Windows 11 PS 5.1 + Linux/WSL2 (`0 CU`). CUDA `C3`/`C4`/`C5`/`C(0-compact)` : WSL2 Ubuntu `24.04.5` + CUDA `13.0` (`sm_75..sm_120` + `compute_90`, `0` spill PTX). Cloud : Colab opt-in 4 piliers (`cpu`, `t4`, `l4` validés ; `TPU` exclus). | Binaire Go `0-dep` + `fibcpugpu-cpu(.exe)` (MinGW/g++ statique, `0` `zmm`) + `fibcpugpu-cuda` (`--cudart static`, `0` GMP/Zstd/cuFFT). | **RTX 5080 16 Gio + WSL2 `52G` RAM (`0 CU`, Piste 2)** : `10B` **`1,092 s`** WSL2 (`506 ms` compute, `0,15 Gio`, `4,76×`), `50B` **`8,243 s`** (`C(i)-2buf`, `2,99×`), **`100B` `18,55 s` Win / `18,78 s` JSON wall WSL2** (`15,29 s` compute, `C(i)`, `28,78 Gio`, `3,56×`), `--spill on` `38,28 s` (`20,74 Gio`), `Milestone DAG` **`19,89 s`** Win (`3,17×`), `stream 0..100B` `372,6 ms` (`2^64`) / `1,44 s` (`P=7`), GDDR7 `819,31 Go/s` ; **Colab `J5`** `0,19 CU`. |
| **`tests/` (Consolidé)** | Windows 11 PowerShell 5.1/7+ (`scripts/test-consolidated.ps1`) + pont WSL2 direct (`wsl -e`), et Linux/WSL2 (`scripts/test-consolidated.sh`). | Module Go pur (`0` dép. tierce, `0 CU`), exécution boîte noire et streaming `O(1)` RAM (`~868 Mo` à `10B`). | **30 tests, 13 cibles** : `standard` (`1M`, `10M`), `high` (`+ 100M`, `1B`), `extreme` (`+ 10B` streaming `O(1)` RAM), **`ultra` (`+ 50B`, `100B` preuve `< 2 Ko` + `stream 0..1B` `CPU == CUDA`)**. |
| **`cockpit/` (Web Cockpit)** | Windows 11 (`scripts/cockpit.ps1`) et Linux / WSL2 / macOS (`scripts/cockpit.sh`), boucle `127.0.0.1:8765`, `0 CU` par défaut. | Binaire Go `1.26` `-tags embed_ui` embarquant la SPA React `19` (`cockpit/web/dist/`), persistance locale `JSONL` (`.bak`) ou `SQLite` WAL, confinement `os.Root`. | **21 paquets Go**, **52 routes HTTP** (`47` REST + `2` SSE + `/architecture-docs*` + SPA), **7/13 vues** (`5` Experts) Black Dark Blueprint, **183 tests Go (`6` inv. AST)**, **22 suites / 125 tests Vitest**, **4 specs / 11 tests Playwright E2E**. |

**Parité SHA-256 `64/64` et temps mesurés en direct sur le même hôte (campagne `2026-12-15` Piste C / Piste 2 & `tests/`, Core Ultra 9 275HX 24C/24T + RTX 5080 Laptop 16 Gio, `0 CU`, `0` swap)** :

| Échelle | $N$ | `bitlen` | `SHA-256[:12]` (`"FIBC"` v1) | `sci` (`P = 7`) | Cibles vérifiées & repères mesurés |
|---|---:|---:|---|---|---|
| **`1M`** | `1 000 000` | `694 241` | `465629b3b1ae` | `1.953282e+208987` | `poly:go` 10,5 ms · `poly:rust` 11,0 ms · `fibcpu:fast` 14,4 ms · `poly:py` 40,8 ms · `poly:ts` 43,5 ms · `cpu-flint` 129,5 ms · `fibcpugpu:cuda` 320,8 ms (`11,3` compute) · `cuda-ntt` 360,8 ms |
| **`10M`** | `10 000 000` | `6 942 418` | `eecaad085086` | `1.129834e+2089876` | `fibcpu:fast` **27,7 ms** · `poly:go` 37,5 ms · `poly:rust` 41,4 ms · `cpu-flint` 115,4 ms · `fibcpugpu:cuda` 255,3 ms (`12,9` compute) · `cuda-ntt` 323,8 ms · `poly:ts` 610,4 ms · `poly:py` 732,8 ms |
| **`100M`** | `100 000 000` | `69 424 191` | `db66424f296e` | `4.737103e+20898763` | `fibcpu:fast` **69 ms** calc / **111 ms** Win (`81 ms` / `110 ms` WSL2) · `cpu-flint` 174,1 ms · `poly:go` 266,6 ms · `fibcpugpu:cuda` 284,5 ms (`19,3` compute) · `poly:rust` 293,0 ms · `cuda-ntt` 350,7 ms · `fibcpugpu:cpu` 612,0 ms Win / 866,5 ms WSL2 |
| **`1B`** | `1 000 000 000` | `694 241 913` | `c084099bdc04` | `7.952318e+208987639` | **`fibcpugpu:cuda`** **`345,5 ms`** WSL2 (`61,6 ms` compute, `bin 529 ms`, `0,15 Gio`) · `cuda-ntt` 476,9 ms · `cuda-cufft` 625,5 ms · `cpu-flint` 756,6 ms · **`fibcpu:fast`** **`718 ms`** calc / `771 ms` Win (`836 ms` WSL2, `bin 939 ms`) · `poly:rust` 1,94 s · `poly:go` 2,23 s · `fibcpugpu:cpu` 4,00 s Win |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `725499faec5b` | `1.413521e+2089876402` | **`fibcpugpu:cuda`** **`1,092 s`** WSL2 (**`506,1 ms`** compute, `0,15 Gio`, `4,76×`) / `1,331 s` Win · `cuda-ntt` 1,430 s · **`fibcpu:fast`** **`8,130 s`** calc Win / `8,781 s` WSL2 (`bin 9,97 s`, `gc=0`) · `cpu-flint` 9,38 s · `poly:rust` 19,23 s · `poly:go` 21,93 s · `fibcpugpu:cpu` 35,61 s Win |
| **`50B`** | `50 000 000 000` | `34 712 095 681` | `684aaf382834` | `1.410755e+10449382012` | **`fibcpugpu:cuda`** **`8,243 s`** WSL2 (`6,306 s` compute, `C(i)-2buf`, `16,66 Gio`, `2,99×`) / `8,295 s` Win · **`fibcpu:fast`** **`58,36 s`** wall WSL2 (`23,27 Gio`) / `62,78 s` Win (`20,22 Gio`) ; Compact `36G` : `1m 13,65 s` (`15,77 Gio`) |
| **`100B`** | `100 000 000 000` | `69 424 191 362` | `a958718e6c54` | `4.450291e+20898764024` | **`fibcpugpu:cuda`** **`18,549 s`** Win (`14,820 s` compute, `3,41×`) / **`18,777 s`** JSON wall WSL2 (`17,71 s` time, `15,291 s` compute, `C(i)`, `28,78 Gio`, `3,56×`) ; `--spill on` : `38,28 s` (`20,74 Gio`) · **`fibcpu:fast`** **`1m 59,78 s`** Direct (`40,39 Gio`) / **`2m 35,72 s`** Compact `44G` (`28,32 Gio`) WSL2 et `2m 13,40 s` calc Win (`40,41 Gio`) |

#### 3.4.6 Architecture de sécurité (*Security architecture*)

Bien que le dépôt soit un ensemble d'outils CLI locaux (complété par un Web Cockpit confiné à `127.0.0.1`) sans serveur exposé sur le réseau ni données personnelles, plusieurs contrôles de sécurité, d'intégrité et de chaîne d'approvisionnement sont explicitement architecturés et vérifiés :

- **Modèle de menace et intégrité cryptographique (`FibGPU`, `FibCPUGPU` & `tests/`)** :
  - Les protocoles *commit-then-challenge* (`v2` `FibGPU`, `v3` `FibCPUGPU`) visent la détection des **fautes accidentelles** (calcul, arrondi FP64, retenue, mémoire, transport) avec $P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ jusqu'à `10B`, **$P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`** (`FibCPUGPU`), et `0` sur tout bit isolé. Ils **ne protègent pas contre un worker byzantin** : la vérification indépendante d'un fichier exporté requiert `fibgpu verify` ou `fibcpugpu verify`.
  - Les 8 premiers de `CHALLENGE` sont tirés par rejet via `crypto/rand` dans $[2^{62}, 2^{63})$ hors `36` `FORBIDDEN_PRIMES` (`FibGPU`) ou **`39` `FORBIDDEN_PRIMES`** (`FibCPUGPU` : `36` + $p_2$ + $p_3$ + $10^9 + 7$), re-vérifiés côté worker par Miller–Rabin 7 bases ; côté GPU `FibCPUGPU`, la sentinelle obligatoire **`k_check_tail_zero`** vérifie le zéro-padding `[2L..N-1]` avant tout transfert D2H (`exit 3`).
  - Intégrité des artefacts : empreinte SHA-256 sur `"FIBC"` v1 décompressé, pied SHA-256 `32` o obligatoire sur `"FIBS"`/`"FIBM"` v1 (`FibCPUGPU/internal/fibc`), somme xxHash64 sur `--zstd` (`FibGPU`), renommage atomique post-`PROOF` (`FibGPU`) ou post-`DONE` (`FibCPUGPU`).
- **Chaîne d'approvisionnement et réduction de surface** :
  - **Zéro dépendance Go tierce** verrouillé mécaniquement dans `FibGPU`, **`FibCPUGPU`** (`ZeroThirdPartyDeps`) et `tests/` (`go.mod` sans `require`) ; `0` lien dynamique GMP/Zstd/cuFFT dans les workers C++20/CUDA de `FibCPUGPU` ; `0` dépendance runtime en Go/TS/Python dans `FibPolyglotte`.
  - Analyse de vulnérabilités `govulncheck@v1.7.0` (`0` vulnérabilité atteignable) et `golangci-lint@v2.15.0` (`0` finding/issue) dans les portes `FibCPU`, `FibGPU` et `FibCPUGPU`, avec versions d'outils épinglées dans `scripts/tools.env`.
  - Conteneur `FibCPU` exécuté en **non-privilégié** (`USER nonroot:nonroot`) sur `distroless/base-debian12` avec bases épinglées par **digest OCI multi-arch** (`SEC-04`).
- **Sûreté d'exécution et isolation ressources** :
  - `FibCPU` : protection contre les OOM par `--memory-limit` (`15,8 Go` à `10B`, rejet `> 2^48` octets) et `GCController` monotone ; repli `-tags purego` hors `go:linkname` ; séparation stricte des paniques dans `bigfft` ([`ADR-0002`](../FibCPU/docs/adr/0002-recover-strategy.md)).
  - `FibGPU` : `DisallowUnknownFields()` et plafond `2 048` octets par ligne JSONL ; gardes `maxROE < 0,40`, `maxAbsVal < 2^52`, `perfRatio <= 8` (`cuda-cufft`) ; garde `V_ram <= 0,90 MemAvailable` (`cpu-flint`).
  - `FibCPUGPU` : **`12/12` invariants mécanisés** (`NoShellInjection`, `ZeroCULocalPaths`, `NoColabTPU`, `NoNeighborInternalImports`, `ZeroThirdPartyDeps`, `NoBase10Residuals`), plafond JSONL `2 048` o, garde pré-vol disque $\Theta(N^2)$ + rejet `FAT32`/`G:`, plafond RAM `O_DIRECT` (`<= 21,0 Gio`, `Δ Cached <= 32 MiB`) et `zstd` subprocess sans shell.
  - `tests/` : garde programmatique `ErrColabForbidden` interdisant toute invocation Colab (`0 CU` strict) et streaming `O(1)` RAM.
- **Authentification cloud et protection contre les fuites (`FibGPU` & `FibCPUGPU` Colab)** :
  - Authentification `--auth=adc` limitée aux **4 scopes exacts**, clé SSH `ed25519` obligatoire, `SessionGuard`/`ClusterGuard` (`Context.WithoutCancel(30s)`), `WallClockBreaker` sur `--max-cu`, `classifyExitZeroStderrAuth` & `wslpath -u` (`FibGPU`), déploiement `os.OpenRoot` (`FibCPUGPU`), `colab stop-all --yes` et exclusion permanente des TPU.
- **Durcissement local du Web Cockpit (`cockpit/`)** :
  - `SEC-NET` : écoute IPv4 strictement `127.0.0.1`, validation `Host`/`Origin`/`Sec-Fetch-Site`, jeton 256 bits `X-Cockpit-Token` hors URL, tickets de téléchargement `30 s`, CSP stricte `style-src 'self'` sur `/` et `connect-src 'none'; frame-ancestors 'self'` sur `/architecture-docs/*` ([`cockpit/internal/api/security.go`](../cockpit/internal/api/security.go)).
  - `SEC-EXEC` / `SEC-FS` / `SEC-CU` : **6 invariants AST** (`TestNoShellInjection`, `TestCockpitPS1IsPS51ASCII`, `TestZeroCULocalPaths`, **`TestNoHybridFlagOutsideColab`**, `TestNoNeighborInternalImports`, `TestNoDirectRevisionsDeletion`) et confinement `os.Root` + `Lstat`/`os.SameFile` sur `architecture/atlas/` (`presentation.html` hors `os.Root`).

---

### 3.5 Livraison et déploiement de la solution (*Solution delivery*)

Chaque sous-projet possède sa propre chaîne de build et ses portes qualité locales, complétées par la porte transversale multi-approches à la racine (`scripts/test-consolidated.{ps1,sh}`) :

| Composant | Build & artefacts livrés | Portes qualité locales vérifiées | Couverture / indicateurs |
|---|---|---|---|
| **`FibCPU/`** | `go build -trimpath -pgo=cmd/fibcalc/default.pgo -o fibcalc(.exe) ./cmd/fibcalc`, `make build-gmp` (`-tags gmp`), image Docker `distroless`. | [`scripts/check.sh`](../FibCPU/scripts/check.sh) (7 étapes dont `3b` GMP), [`scripts/check.ps1`](../FibCPU/scripts/check.ps1) (auto-détection Go `>= 1.26`). | **93,4 %** Win / **93,3 %** WSL2 (plancher `90,0 %`), **23 paquets / 48 arêtes**, `0 unsafe`, `960` `Test*`, `54` `Benchmark*`, `26` goldens, `4` propriétés `gopter`, **7 fuzzers** (dont `FuzzNTTMulSqr`), `0` finding `golangci-lint`, `0` CVE `govulncheck` (WSL2). |
| **`FibPolyglotte/`** | Compilation transparente via `contracts/lancement.ts` (`.build/fib.exe`, `rust/target/release/fib.exe`, `.build/ts/cli.js`, `python -I -S`). | `npm run check` (`check:go`, `check:rust`, `check:ts`, `check:py`), `npm run contract`, `npm run differentiel`, `npm run bench`, `npm run echelle`. | **549 tests** de contrat (`4 × 132` CLI + `6` ORA + `15` HAR), **77 gardes `PERF-*`**, `10` scénarios `bench.ts`, `oracle.fibc` (2 001 trames), `57/64` mutants tués ; vert Windows 11. |
| **`FibGPU/`** | `go build -trimpath -o build/fibgpu(.exe) ./cmd/fibgpu` ; moteurs natifs via `scripts/build-flint-wsl.sh` (statique FLINT 3.6.0) et `scripts/build-cuda-wsl.sh` (CUDA 13.0 fatbinary `sm_75..sm_120`). | [`scripts/check.ps1`](../FibGPU/scripts/check.ps1) (`0 CU`), [`scripts/check.sh`](../FibGPU/scripts/check.sh) (`0 CU`), [`scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh) (`0 CU`), [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh) (opt-in, durci). | **90,4 %** Win / **90,9 %** WSL (plancher `90,0 %`), `9` paquets/`9` arêtes, **10 invariants**, `118` tests Go, `28/28` `feature_map`, `87/87` constats d'audit résolus, `0` issue `golangci-lint`, `0` CVE `govulncheck`. |
| **`FibCPUGPU/`** | `scripts/build-cpu.ps1`, `scripts/build-cpu-wsl.sh`, `scripts/build-cuda-wsl.sh` (ou `remote-build -arch=native` Colab) → `build/fibcpugpu(.exe)`, `build/fibcpugpu-cpu(.exe)`, `build/fibcpugpu-cuda`. | [`scripts/check.ps1`](../FibCPUGPU/scripts/check.ps1) (`0 CU`), `make check` ([`scripts/check.sh`](../FibCPUGPU/scripts/check.sh)), [`scripts/check-wsl.sh`](../FibCPUGPU/scripts/check-wsl.sh) (`0 CU`), `check-colab-{cpu,gpu}-smoke.sh` (opt-in `J5`). | **91,1 %** Win / **90,7 %** WSL (`internal/fibc` **96,9 %** / **95,4 %**, **`10,7M`** fuzz), `11` paquets/`12` arêtes/`5` feuilles, **12 invariants**, `6/6` `.fibc`, `32/32` `FM`, `0` spill PTX (`sm_75..sm_120`), `0` `zmm`, `0` issue/CVE. |
| **`tests/` (Consolidé)** | Compilation automatique optionnelle (`FIB_AUTO_BUILD=1`) des binaires requis ; exécution `go test` pure Go (`0` dép. tierce). | [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) (Win PS 5.1/7+) et [`scripts/test-consolidated.sh`](../scripts/test-consolidated.sh) (Linux/WSL2), strict **`0 CU`**. | **4 paquets, 30 tests top-level**, **13 cibles** + `fibgpu`/`fibcpugpu verify`, paliers `standard`/`high`/`extreme`/`ultra` (`50B`/`100B` + `stream 0..1B`), `go vet` / `gofmt` propres, export double `.json` + `.md`. |
| **`cockpit/` (Web Cockpit)** | Build UI Vite (`cockpit/web/dist/`) puis binaire Go autonome `-tags embed_ui -trimpath` (`cockpit/build/cockpit(.exe)`). | [`scripts/cockpit.ps1`](../scripts/cockpit.ps1) (`-Build`), [`scripts/cockpit.sh`](../scripts/cockpit.sh) (`--build`), [`cockpit/Makefile`](../cockpit/Makefile) (`make check`, `test-e2e`), [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs), [`harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs), **`0 CU`** local par défaut. | `go vet`, `go test -race -tags embed_ui ./...` (**`183` tests Go** + **6 invariants AST**), `tsc --noEmit`, **22 suites / 125 tests Vitest**, **4 specs / 11 tests Playwright E2E**, `3/3` Atlas portal + `11/11` harmonisation. |

**Écart de livraison restant** :
- **Absence de CI GitHub Actions à la racine** : [`FibCPU/.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml) ne s'exécute pas dans `agbruneau/Fibonacci` (GitHub ne lit que `.github/` à la racine) ; les portes locales (`FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`, `cockpit/`, `tests/`) s'exécutent localement.

---

### 3.6 Gestion opérationnelle et cycle de vie (*Solution management*)

- **Gouvernance des décisions architecturales (25 ADR)** :
  - `FibCPU/` : **17 ADR** (`0001`–`0017`) traçant notamment l'abandon du `DynamicThresholdManager`, la stratégie `recover()`, le refcount GC, la liste blanche d'imports, la campagne `v5.1.0` (`ADR-0015`), la mise à l'échelle `F(10B)` + `REV-14` (`ADR-0016`) et le moteur hybride Fermat + NTT 3×64b `5-smooth` jusqu'à `100B` (`ADR-0017`), adossés à [`FibCPU/docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md).
  - `FibPolyglotte/` : **6 ADR** (`0001`–`0006`, dont `0003` remplacée par `0004`, passage à `10B` en `0005` et élimination de la base 10 + listes binaires en `0006`), glossaire [`CONTEXT.md`](../FibPolyglotte/CONTEXT.md) et journal [`docs/exploration.md`](../FibPolyglotte/docs/exploration.md).
  - `FibGPU/` : **1 ADR** ([`0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md), `D1`–`D13`) et invariants `IA-R1`–`IA-R5`, validés par les campagnes locales RTX 5080 et Google Colab (`A100`/`L4`/`T4`, `2,53 CU`).
  - `FibCPUGPU/` : **1 ADR** ([`0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md), `52` décisions `GM-*` closes, `2026-12-13`, amendé Piste 2 `2026-12-15`, *Accepted*) validé par les audits [`j1-stream.md`](../FibCPUGPU/docs/audits/j1-stream.md)–[`j5-colab-4pillars.md`](../FibCPUGPU/docs/audits/j5-colab-4pillars.md) et la campagne Piste 2 (`100B` local `0 CU` en `18,55 s` Win / `18,78 s` WSL2 + `J5` `0,19 CU`).
- **Observabilité, réglage et diagnostic en exploitation** :
  - **`FibCPU`** : TUI Bubble Tea et `GCController` alimentés par `runtime/metrics` (sans pause STW `ReadMemStats`, garanti par garde AST) ; calibration automatique à 3 paliers (`--auto-calibrate`) et PGO `default.pgo`.
  - **`FibPolyglotte`** : banc 10 scénarios + protocole A/B apparié alterné en nombre pair (`--contre REF`), boucle différentielle isolée et certification streaming `npm run echelle`.
  - **`FibGPU`** : diagnostic complet `fibgpu colab doctor [--json] [--check-mcp]` (7 contrôles), `SessionGuard` (`sync.Once` + `context.WithoutCancel` 30 s), `colab stop-all` anti-orphelins `[?]`, et plafonds CU par jalon (`0,50 / 5,00 / 12,00 / 7,50 CU`, alerte `25,00`, arrêt dur `30,00`).
  - **`FibCPUGPU`** : `fibcpugpu doctor --json`, `fibcpugpu colab <doctor|status|usage|stop-all>`, calibration ABBA 3 tours (`bench --calibrate` → `~/.fibcpugpu_calibration.json` `TTL = 7 j`), `SessionGuard`/`ClusterGuard` + `WallClockBreaker` sur `--max-cu`, et vérification autonome `fibcpugpu verify` (`.fibc`/`.fibc.zst`/`.fibs`/`.fibm`).
  - **`tests/`** : rapports reproductibles `.json` + `.md` via `-Report` / `--report` (`FIB_REPORT_PATH`) consignant temps wall-to-wall, empreintes SHA-256 et vérifications modulaires par palier (`standard`/`high`/`extreme`/`ultra`).
  - **`cockpit/`** : télémétrie temps réel CPU/RAM/WSL/GPU (`telemetry/stream`), état des 5 verrous (`locks.updated`), surveillance des sessions Colab (`colab.sessions`), journaux virtualisés persistés (`PersistingEventSink` + `LogRingBuffer`), onglet dédié `Experts → FibCPUGPU` et bannière guidée sur `16` `ErrorActionID`.
- **Gestion de la dette et pistes d'évolution** :
  - *Historique et issues distribués* : les commits antérieurs (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), étiquettes `v3.0.0`–`v5.0.0`, `PRD.md` et issues `agbruneau/Fib#…` demeurent dans leurs dépôts d'origine.
  - *Coûts de maintenance assumés* : duplication ×4 et entretien des `77` gardes `PERF-*` dans `FibPolyglotte` (compromis Python Karatsuba post-`ADR-0006` et absence de linter Python dans `check:py`), suivi manuel du digest Docker et de `go:linkname` dans `FibCPU`, analyseur CLI manuel dans `FibGPU` et `FibCPUGPU`, compilation statique FLINT `3.6.0` dans `FibGPU`, et quirk `fibgpu list --engine cuda-cufft` sans `--allow-slow-fp64` sur GPU grand public.
  - *Statut du jalon `100B` et pistes d'évolution prioritaires* : **`100B` (`SHA-256[:12] = a958718e6c54`) est désormais certifié en local à `0 CU` par deux moteurs indépendants en parité cryptographique 64/64** : **`FibCPUGPU` CUDA** (`18,55 s` Win / `18,78 s` WSL2, `38,28 s` en `--spill on`) et **`FibCPU` Go pur sans GPU** (`1m 59,78 s` Direct / `2m 35,72 s` Compact `28,32 Gio`, `ADR-0017`) ; l'indisponibilité de `G4` (96 Go) / `H100` ne limite plus que le jalon `100B..2,227 × 10^11` spécifique à `FibGPU cuda-ntt` 2×64b. Prochaines pistes : workflow CI GitHub Actions à la racine filtré par chemin (`0 CU`) et analyseur statique Python (`ruff`/`mypy`) dans `FibPolyglotte` (détails dans [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md) § 2).

---

### 3.7 Annexes (*Appendix*)

#### A. Index du dossier d'architecture globale

| Document | Rôle et contenu |
|---|---|
| **[SAD global](README.md)** *(ce fichier)* | Document d'architecture de solution condensé structuré selon le chapitre 17 (*Solutions Architect's Handbook*, 4e éd.). |
| **[SAD exhaustif (Markdown)](SAD-architecture-detaillee.md)** | Version complète et autonome de l'architecture détaillée (sections 1 à 3.7, inventaires des paquets/arêtes des 4 approches, convergence `"FIBC"`/`"FIBS"`/`"FIBM"` v1, `FibCPUGPU/internal/fibc`, suite consolidée `tests/` `ultra`, **Web Cockpit Black Dark Blueprint**, Atlas, mesures `1M..100B` Piste C & Piste 2, sécurité et registre des 25 ADR). |
| **[SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf)** | Édition académique A4 au gabarit `arXiv.org` (`arxiv.sty` / LaTeX `article`, polices `New Computer Modern`, tableaux `booktabs`, TDM paginée et **8 figures SVG** sur fond papier clair) générée depuis `SAD-architecture-detaillee.md` via [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs) (`Pandoc + Typst`) et vérifiée par [`scripts/verify-sad-pdf.mjs`](scripts/verify-sad-pdf.mjs). |
| **[Approche 1 — FibCalc (`FibCPU/`)](approche-1-fibcpu.md)** | Clean Architecture 23 paquets / 48 arêtes, `internal/fibc` (`256 KiB` `4×`), algorithmes (`fast`, `matrix`, `fft`, `gmp`), moteur hybride Fermat + NTT 3×64b `5-smooth` (`ADR-0017`, `10B` `8,13 s`, `100B` `1m 59,8 s` Direct / `28,3 Gio` Compact) et limites. |
| **[Approche 2 — Fib (`FibPolyglotte/`)](approche-2-fibpolyglotte.md)** | Contrat CLI binaire `"FIBC"` v1 + `--exp` `O(1)` (`ADR-0006`), oracle `oracle.fibc`, harnais `contracts/` (**549 tests**, `77` gardes `PERF-*`, différentiel, banc A/B, `echelle`), NTT binaires Go/Rust/TS, compromis Python `int` et limites. |
| **[Approche 3 — FibGPU (`FibGPU/`)](approche-3-fibgpu.md)** | Orchestrateur Go zéro dépendance (9 paquets / 9 arêtes, `10` invariants, 5 sous-commandes, protocole v2), moteurs natifs vérifiés (`cpu-flint`, `cuda-ntt`, `cuda-cufft`), format `"FIBC"` v1, mesures RTX 5080 et Colab durci (`A100`/`L4`/`T4`) et limites. |
| **[Approche 4 — FibCPUGPU (`FibCPUGPU/`)](approche-4-fibcpugpu.md)** | Orchestrateur Go 0-dep (`11` paquets / `12` arêtes / `5` feuilles pures, `12` invariants, `9` sous-commandes, IPC JSONL v3), zoom technique `internal/fibc`, moteurs `C2`–`C5` + Piste 2 (`C(0-compact)` `0→25B`, `C(i)` prioritaire, `Pipeline3Stage` `MADV_HUGEPAGE`, `0` spill PTX : `10B` `1,09 s`, `50B` `8,24 s`, `100B` `18,55 s`, DAG `19,89 s`, streaming `0..100B`, `J5` Colab 4 piliers). |
| **[Analyse comparative et guide de décision](analyse-comparative-et-decision.md)** | Comparaison transversale sur 6 axes des 4 approches, parité consolidée `1M..100B` (`tests/`), Web Cockpit & Atlas, synergies existantes et potentielles, matrice et arbre de décision. |
| **[Présentation interactive (HTML)](presentation.html)** | Deck autonome en **15 diapositives** (thème Black Dark Blueprint + haut contraste AAA, **8 diagrammes SVG** incluant `fibcpugpu-pipeline`, notes d'orateur et sélecteur de décision à 4 approches), ouvrable localement sans dépendance externe. |
| **[Atlas interactif (Archify)](atlas/index.html)** *(guide : [`atlas/README.md`](atlas/README.md))* | Portail Web **100 % hors ligne** (révision `f9316d91`, `2026-12-15`) regroupant **5 diagrammes interactifs** (`213` citations vérifiées) et **6 diagnostics statiques Code Analysis** (`382` fichiers analysés, `73` modules, `170` arêtes, `243` constats, `0` erreur, `0` cycle d'import runtime) = **11 artefacts HTML** (incluant `analysis-fibcpugpu-go.html`, harmonisé Black Dark Blueprint / HC AAA), consultable directement via `file:///` ou intégré dans la vue **Architecture** (`7` / `g a`) de Web Cockpit. |

#### B. Conventions de lecture et glossaire concis

- **Langue & portée** : français canadien (termes techniques, commandes et identifiants en anglais). Ce dossier racine (`architecture/`) couvre l'ensemble du monorepo ; `FibCPU/` conserve son propre dossier interne sous [`FibCPU/docs/architecture/README.md`](../FibCPU/docs/architecture/README.md).
- **Glossaire** :
  - **SAD** (*Solution Architecture Document*) : document de référence couvrant les vues métier, conceptuelle, applicative, données, intégration, infrastructure, sécurité, livraison et exploitation.
  - **ADR** (*Architecture Decision Record*) : enregistrement immuable et daté d'une décision architecturale et de ses compromis (**25 ADR** dans le monorepo).
  - **FIBC v1** : format binaire canonique partagé par `FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU` et `tests/` (en-tête 24 o LE + limbes `uint64_le` LSW-first, concaténation directe en streaming pour les listes, compressable en `--zstd` côté `FibGPU`/`FibCPUGPU`).
  - **FIBS v1 / FIBM v1** : formats binaires de streaming de `FibCPUGPU/internal/fibc` (en-tête 32 o LE + pied SHA-256 `32` o ; blocs 64 termes `delta_exp10_mask` pour `"FIBS"`, résidus modulaires et bijection `word_bytes`/`crt2x32` pour `"FIBM"`).
  - **JSONL v2 / v3** : protocoles ligne-à-ligne `< 2 Ko` *commit-then-challenge* (`protocol_version = 2` dans `FibGPU`, `protocol_version = 3` multi-jalons + `--ipc-out` Mode B dans `FibCPUGPU`).
  - **`sci` / `--exp` `O(1)`** : notation scientifique canonique sans `float64` ni conversion base 10 (`P ∈ [1, 34]`, défaut `7`, arrondi *half-to-even*).
  - **NTT / CRT / ROE** : *Number Theoretic Transform* (transformée modulaire exacte), *Chinese Remainder Theorem* (reconstruction exacte), *Round-Off Error* (erreur d'arrondi maximale FP64 surveillée `< 0,40` dans `cuda-cufft`).
  - **`spill-odirect`** : politique RAM de `FibCPUGPU` (`O_DIRECT` + `posix_fallocate`, `VmHWM <= 21,0 Gio`, `Δ Cached <= 32 MiB`) permettant `F(100B)` local à `0 CU` sous `31 Gio` WSL2.
  - **PGO** (*Profile-Guided Optimization*) : optimisation du compilateur Go guidée par profil CPU réel (`cmd/fibcalc/default.pgo`).
  - **CU** (*Compute Unit*) : unité de facturation Google Colab (`0 CU` sur toute la chaîne locale, `tests/` et Web Cockpit par défaut).
  - **Black Dark Blueprint / MWG** : design system du Web Cockpit et de l'Atlas (`7` `@layer` CSS, WCAG AA/AAA/1.4.11, primitives Web natives sans polyfill externe, gouverné par [`AGENTS.md`](../AGENTS.md)).
  - ***Seam*** : frontière minimale entre la bibliothèque pure de calcul et l'adaptateur CLI dans `FibPolyglotte`.

#### C. Registre des sources internes de référence

- **Racine du monorepo, gouvernance, Atlas & suite consolidée** : [`README.md`](../README.md), [`AGENTS.md`](../AGENTS.md), [`LICENSE`](../LICENSE), [`NOTICE`](../NOTICE), [`.gitignore`](../.gitignore), [`architecture/atlas/README.md`](atlas/README.md), [`architecture/atlas/index.html`](atlas/index.html), [`architecture/atlas/manifest.json`](atlas/manifest.json), [`architecture/scripts/harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs), [`architecture/scripts/verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs), [`tests/README.md`](../tests/README.md), [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1), [`scripts/test-consolidated.sh`](../scripts/test-consolidated.sh), [`scripts/cockpit.ps1`](../scripts/cockpit.ps1), [`scripts/cockpit.sh`](../scripts/cockpit.sh)
- **`cockpit/` (Web Cockpit)** : [`cockpit/README.md`](../cockpit/README.md), [`cockpit/go.mod`](../cockpit/go.mod), [`cockpit/Makefile`](../cockpit/Makefile), [`cockpit/cmd/cockpit/main.go`](../cockpit/cmd/cockpit/main.go), [`cockpit/internal/api/server.go`](../cockpit/internal/api/server.go), [`cockpit/internal/api/security.go`](../cockpit/internal/api/security.go), [`cockpit/internal/api/sse.go`](../cockpit/internal/api/sse.go), [`cockpit/internal/api/colab_stream.go`](../cockpit/internal/api/colab_stream.go), [`cockpit/internal/docsapi/store.go`](../cockpit/internal/docsapi/store.go), [`cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go), [`cockpit/web/src/App.tsx`](../cockpit/web/src/App.tsx), [`cockpit/web/src/views/ArchitectureView.tsx`](../cockpit/web/src/views/ArchitectureView.tsx), [`cockpit/web/src/styles/index.css`](../cockpit/web/src/styles/index.css)
- **`FibCPU/` (FibCalc)** : [`FibCPU/README.md`](../FibCPU/README.md), [`FibCPU/docs/ARCH.md`](../FibCPU/docs/ARCH.md), [`FibCPU/docs/architecture/README.md`](../FibCPU/docs/architecture/README.md), [`FibCPU/docs/architecture/system-context.md`](../FibCPU/docs/architecture/system-context.md), [`FibCPU/docs/architecture/dependency-graph.md`](../FibCPU/docs/architecture/dependency-graph.md), [`FibCPU/docs/PERFORMANCE.md`](../FibCPU/docs/PERFORMANCE.md), [`FibCPU/docs/TESTING.md`](../FibCPU/docs/TESTING.md), [`FibCPU/docs/CALIBRATION.md`](../FibCPU/docs/CALIBRATION.md), [`FibCPU/docs/PORTABILITY.md`](../FibCPU/docs/PORTABILITY.md), [`FibCPU/docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md), [`FibCPU/docs/audits/bench-baseline.txt`](../FibCPU/docs/audits/bench-baseline.txt), [`FibCPU/docs/adr/`](../FibCPU/docs/adr/), [`FibCPU/internal/arch_test.go`](../FibCPU/internal/arch_test.go), [`FibCPU/Dockerfile`](../FibCPU/Dockerfile), [`FibCPU/.devcontainer/devcontainer.json`](../FibCPU/.devcontainer/devcontainer.json)
- **`FibPolyglotte/` (Fib)** : [`FibPolyglotte/README.md`](../FibPolyglotte/README.md), [`FibPolyglotte/CONTEXT.md`](../FibPolyglotte/CONTEXT.md), [`FibPolyglotte/package.json`](../FibPolyglotte/package.json), [`FibPolyglotte/contracts/README.md`](../FibPolyglotte/contracts/README.md), [`FibPolyglotte/contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc), [`FibPolyglotte/contracts/cli.test.ts`](../FibPolyglotte/contracts/cli.test.ts), [`FibPolyglotte/contracts/differentiel.ts`](../FibPolyglotte/contracts/differentiel.ts), [`FibPolyglotte/contracts/bench.ts`](../FibPolyglotte/contracts/bench.ts), [`FibPolyglotte/contracts/echelle.ts`](../FibPolyglotte/contracts/echelle.ts), [`FibPolyglotte/docs/cas-de-test.md`](../FibPolyglotte/docs/cas-de-test.md), [`FibPolyglotte/docs/exploration.md`](../FibPolyglotte/docs/exploration.md), [`FibPolyglotte/docs/adr/`](../FibPolyglotte/docs/adr/)
- **`FibGPU/`** : [`FibGPU/README.md`](../FibGPU/README.md), [`FibGPU/CONTEXT.md`](../FibGPU/CONTEXT.md), [`FibGPU/go.mod`](../FibGPU/go.mod), [`FibGPU/Makefile`](../FibGPU/Makefile), [`FibGPU/docs/adr/0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md), [`FibGPU/docs/colab-antigravity-setup.md`](../FibGPU/docs/colab-antigravity-setup.md), [`FibGPU/contracts/feature_map.md`](../FibGPU/contracts/feature_map.md), [`FibGPU/contracts/vectors.json`](../FibGPU/contracts/vectors.json), [`FibGPU/internal/arch_test.go`](../FibGPU/internal/arch_test.go), [`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go)
- **`FibCPUGPU/`** : [`FibCPUGPU/README.md`](../FibCPUGPU/README.md), [`FibCPUGPU/CONTEXT.md`](../FibCPUGPU/CONTEXT.md), [`FibCPUGPU/go.mod`](../FibCPUGPU/go.mod), [`FibCPUGPU/Makefile`](../FibCPUGPU/Makefile), [`FibCPUGPU/docs/adr/0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md), [`FibCPUGPU/contracts/feature_map.md`](../FibCPUGPU/contracts/feature_map.md), [`FibCPUGPU/internal/arch_test.go`](../FibCPUGPU/internal/arch_test.go), [`FibCPUGPU/internal/invariants_test.go`](../FibCPUGPU/internal/invariants_test.go), [`FibCPUGPU/internal/fibc/doc.go`](../FibCPUGPU/internal/fibc/doc.go), [`FibCPUGPU/internal/fibc/fibc.go`](../FibCPUGPU/internal/fibc/fibc.go), [`FibCPUGPU/internal/fibc/fibs.go`](../FibCPUGPU/internal/fibc/fibs.go), [`FibCPUGPU/internal/fibc/fibm.go`](../FibCPUGPU/internal/fibc/fibm.go), [`FibCPUGPU/internal/fibc/sci.go`](../FibCPUGPU/internal/fibc/sci.go), [`FibCPUGPU/internal/fibc/zstd.go`](../FibCPUGPU/internal/fibc/zstd.go), [`FibCPUGPU/docs/audits/j1-stream.md`](../FibCPUGPU/docs/audits/j1-stream.md), [`FibCPUGPU/docs/audits/j2-cuda-100b.md`](../FibCPUGPU/docs/audits/j2-cuda-100b.md), [`FibCPUGPU/docs/audits/j3-dag.md`](../FibCPUGPU/docs/audits/j3-dag.md), [`FibCPUGPU/docs/audits/j5-colab-4pillars.md`](../FibCPUGPU/docs/audits/j5-colab-4pillars.md)

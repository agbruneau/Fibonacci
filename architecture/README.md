# Document d'architecture de solution (SAD) — Monorepo `agbruneau/Fibonacci`

> **Dossier d'architecture globale (SAD)** · **SAD global (ici)** · [SAD exhaustif (MD)](SAD-architecture-detaillee.md) · [SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif (Archify)](atlas/index.html)

*Structuré selon le chapitre 17 (« Solution Architecture Document ») du **Solutions Architect's Handbook** (4e édition) et fondé sur les trois approches de calcul exact de $F(n)$, la suite consolidée multi-approches (`tests/`), le [Web Cockpit (`cockpit/`)](../cockpit/README.md) et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html) du monorepo [`agbruneau/Fibonacci`](../README.md).*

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

1. **Aligner les décisions sur les trois approches et leur convergence binaire** : expliciter pourquoi le dépôt maintient trois laboratoires distincts (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`) autour d'un même problème canonique — le calcul exact de $F(n)$ — désormais unifiés sur le format binaire `"FIBC"` v1 et la notation scientifique `O(1)` (zéro conversion base 10 dans les trois modules).
2. **Garantir les frontières et invariants du monorepo** : documenter l'isolation stricte des sous-projets, le pont oracle en lecture seule (`FibGPU` → `FibCPU`), la couche transversale de vérification consolidée (`tests/` + `scripts/test-consolidated.{ps1,sh}`, `0 CU`), l'orchestration locale sécurisée ([Web Cockpit](../cockpit/README.md), `127.0.0.1`, `0 CU` par défaut, `AGENTS.md`) et les gardes mécanisées qui les font respecter.
3. **Appuyer les choix techniques sur des faits vérifiés** : consigner uniquement des mesures et certifications réellement exécutées dans le dépôt (benchmarks `FibCPU` `v5.1.0` et `ADR-0016` jusqu'à `10B`, certification `FibPolyglotte` `ADR-0005`/`0006`, moteurs natifs `FibGPU` `cpu-flint`/`cuda-ntt`/`cuda-cufft` vérifiés sur RTX 5080 WSL2 et campagne Colab `A100`/`L4`/`T4` durcie, parité SHA-256 croisée `1M..10B` de `tests/`, et portes Go/Vitest/Playwright de Web Cockpit + Atlas).
4. **Fournir un point d'entrée normalisé** pour les revues d'architecture, l'intégration de nouvelles contributions, les audits qualité et l'orientation vers la bonne approche selon le cas d'usage.

---

## 2. Vues architecturales du SAD (*Views of the SAD*)

Pour répondre aux besoins de lecteurs distincts sans dupliquer les fiches détaillées, ce SAD projette l'architecture du monorepo selon huit vues complémentaires :

| Vue architecturale | Parties prenantes principales | Questions traitées | Section SAD et compléments détaillés |
|---|---|---|---|
| **Contexte & vue d'ensemble** | Commanditaire, architecte, nouveaux contributeurs | Pourquoi ce problème, quels objectifs, quels critères de succès et quelle portée par approche ? | [§ 3.1](#31-vue-densemble-de-la-solution-solution-overview), [§ 3.2](#32-contexte-daffaires-business-context) |
| **Conceptuelle** | Architecte de solution, réviseurs | Comment coexistent les 3 sous-projets et la suite consolidée `tests/`, quels principes les guident et quelles frontières les isolent ? | [§ 3.3](#33-vue-conceptuelle-de-la-solution-conceptual-solution-overview), [Analyse comparative](analyse-comparative-et-decision.md) |
| **Information** | Architecte, développeurs, auditeurs | Quels concepts du domaine, artefacts de calcul, preuves et registres de décisions (**23 ADR**) circulent ? | [§ 3.4.1](#341-architecture-de-linformation-information-architecture) |
| **Applicative** | Développeurs Go / Rust / TS / Python / C / CUDA | Comment chaque sous-projet et la suite `tests/` découpent leurs couches, paquets, *seams* et moteurs de calcul ? | [§ 3.4.2](#342-architecture-applicative-application-architecture), [FibCPU](approche-1-fibcpu.md), [FibPolyglotte](approche-2-fibpolyglotte.md), [FibGPU](approche-3-fibgpu.md) |
| **Données** | Ingénieurs performance & calcul scientifique | Quelles représentations grands entiers, format binaire canonique (`"FIBC"` v1), notation `sci` `O(1)`, oracles et profils sont employés ? | [§ 3.4.3](#343-architecture-des-données-data-architecture) |
| **Intégration** | Architecte, ingénieurs CLI / protocole | Quels contrats CLI, protocoles JSONL v2, codes de sortie, ponts inter-processus / WSL2 / SSH et harnais consolidé relient les composants ? | [§ 3.4.4](#344-architecture-dintégration-integration-architecture) |
| **Infrastructure & sécurité** | Opérateurs, responsables sécurité & coûts cloud | Sur quelles machines, conteneurs, GPU ou VM Colab la solution tourne-t-elle, avec quel modèle de menace et quels garde-fous `0 CU` ? | [§ 3.4.5](#345-architecture-dinfrastructure-infrastructure-architecture), [§ 3.4.6](#346-architecture-de-sécurité-security-architecture) |
| **Livraison & exploitation** | Mainteneurs, QA, responsables qualité | Comment compiler, tester (portes locales + suite consolidée `tests/`), qualifier, diagnostiquer et faire évoluer les laboratoires ? | [§ 3.5](#35-livraison-et-déploiement-de-la-solution-solution-delivery), [§ 3.6](#36-gestion-opérationnelle-et-cycle-de-vie-solution-management) |

---

## 3. Structure du SAD (*Structure of the SAD*)

Les sections ci-dessous déroulent la structure normalisée du SAD de bout en bout pour l'ensemble du monorepo, en consolidant les faits vérifiés des trois fiches d'approche ([`approche-1-fibcpu.md`](approche-1-fibcpu.md), [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md), [`approche-3-fibgpu.md`](approche-3-fibgpu.md)), de la [suite consolidée `tests/`](../tests/README.md) et de l'[analyse comparative](analyse-comparative-et-decision.md).

### 3.1 Vue d'ensemble de la solution (*Solution overview*)

[`agbruneau/Fibonacci`](../README.md) réunit trois laboratoires d'ingénierie logicielle — et un module transversal de validation croisée (`tests/`) — autour d'un problème volontairement simple : **calculer exactement $F(n)$**, parce qu'il cumule quatre propriétés discriminantes :

1. **Exactitude vérifiable sans ambiguïté** : chaque bit de $F(n)$ est déterminé et contrôlable par oracle indépendant, hachage SHA-256 en streaming sur `"FIBC"` v1 ou identités algébriques (récurrence, doublement, Cassini, divisibilité, défis modulaires 8 premiers).
2. **Pluralité algorithmique mesurable** : une même spécification met en concurrence des algorithmes en $O(n)$, en $O(\log n)$ opérations sur grands entiers (Fast Doubling Takahashi/GMP, matrices Strassen-Winograd, Lucas) et des multiplications asymptotiques (Karatsuba, FFT Schönhage-Strassen, NTT binaires multi-cœurs Go/Rust/TS, FLINT AVX2, `cuFFT` FP64, NTT CUDA 2×64 bits).
3. **Croissance linéaire de la charge** : la taille binaire $B \approx 0{,}69424 \cdot n$ bits expose successivement le démarrage CLI ($n \le 10^5$), l'arithmétique et les allocations ($10^5$–$10^7$), la bande passante mémoire et le parallélisme ($10^8$–$10^9$), puis le streaming `O(1)` RAM et la capacité VRAM à $10^{10}$ (`~868 Mo` en `"FIBC"` v1).
4. **Convergence 100 % binaire** : les trois modules ont éliminé toute conversion base 10 sur $F(n)$ et convergent sur le format binaire canonique `"FIBC"` v1 (en-tête 24 octets LE + limbes `uint64_le` LSW-first, concaténation directe pour les listes) et la notation scientifique `O(1)` déterministe sans `float64` (`sci`/`exp`, `P ∈ [1, 34]`, défaut `7`, arrondi *half-to-even*).

| Critère | Approche 1 — `FibCPU/` (FibCalc) | Approche 2 — `FibPolyglotte/` (Fib) | Approche 3 — `FibGPU/` |
|---|---|---|---|
| **Origine et licence** | `agbruneau/FiboGo@6b51364` + `v5.1.0` + `ADR-0016` · Apache 2.0 (`bigfft` BSD-3-Clause) | `agbruneau/FiboPolyGlotte@18877d5` + `ADR-0005`/`0006` · Apache 2.0 | Natif au monorepo · Apache 2.0 |
| **Langages & dépendances** | Go `1.26.1+` (TUI Bubble Tea, `gopsutil`, `gopter`, `gmp` optionnel) | Go `1.26+`, Rust éd. `2024` (`num-bigint 0.5.1`), TypeScript `7.0.2` / Node, Python `3.12+` | Go `1.26` (**0 dép. tierce**) + C17 (FLINT `3.6.0` / GMP `6.3.0` / MPFR `4.2.2` statiques) + C++20/CUDA `13.0` |
| **Style architectural** | Clean Architecture : **23 paquets**, **48 arêtes** verrouillées (`arch_test.go`) | **4 bases isolées** à 2 *seams* (bib + CLI manuelle), unifiées par contrat externe | Orchestrateur Go (**9 paquets**, **9 arêtes**, 3 feuilles pures) + workers natifs JSONL v2 |
| **Algorithmes clés** | Takahashi 2 carrés (`fast`), Matrix symétrique / Strassen (`matrix`), `fft`, `gmp`, `bigfft` récursif + `largeWordPools` + `parallelSteal` | `iterative`, `matrix`, `fast` ; NTT binaires multi-cœurs base `2^32` (Go/Rust, 2 premiers 64b) et `2^26` (TS, 3 premiers 32b, `worker_threads`) ; Python 100 % `int` Karatsuba (`ADR-0006`) | Takahashi 2 carrés sur `cpu-flint` (`flint_mpn_sqr`), `cuda-cufft` (FP64 R2C) et `cuda-ntt` (2×64 bits + radix-3 + CRT + CUB) |
| **Plage d'indices** | Vérifié et certifié jusqu'à **$N = 10^{10}$ (`10B`)** (`8,80 s` Win / `10,66 s` WSL2, `gc=0`) | Bornée par contrat : **$N \le 10^{10}$ (`10B`)** (Go/Rust/TS NTT ; Python rapide `≤ 10M`), **$N \le 100\,000$** (`--list` streaming) | Vérifié localement jusqu'à **$N = 10^{10}$ (`10B`)** (`1,43 s` wall `cuda-ntt` RTX 5080) ; capacité théorique `cuda-ntt` **$2{,}227 \times 10^{11}$** (`G4` 96 Go) |
| **Sortie nominale** | `-format none\|bin\|sci`, `-precision 1..34`, `-list` / `-range` streaming `"FIBC"` v1 (base 10 et `-last-digits` supprimés) | `--format bin\|exp\|none`, `--exp`, `--precision 1..34`, `--list N\|A..B\|n1,n2,...` streaming `"FIBC"` v1 (`ADR-0006`, zéro base 10) | 5 sous-commandes (`run`, `list`, `verify`, `bench`, `colab`), `"FIBC"` v1 (+ `--zstd`), `sci` `O(1)`, `protocol_version = 2`, JSON `schema_version = 2` (zéro base 10) |
| **État vérifié dans le dépôt** | Porte `check.sh`/`check.ps1` verte, couv. **93,1 %** WSL2 / **93,3 %** Win, `943` tests, `6` fuzzers, **16 ADR**, certifié `10B` | `npm run check` vert Windows 11, **549 tests** de contrat (`132 × 4` + `6` ORA + `15` HAR), **77 gardes `PERF-*`**, **6 ADR**, `oracle.fibc` | Porte Go `0 CU` verte (**90,4 %** Win / **90,9 %** WSL, `118` tests, **10 invariants**), `check-wsl.sh` vert (`28/28` `feature_map`), `10B` certifié local RTX 5080 + Colab durci (`A100`/`L4`/`T4`) |

En complément des portes propres à chaque laboratoire, le module autonome [`tests/`](../tests/README.md) (`github.com/agbruneau/Fibonacci/tests`, zéro dépendance externe, `0 CU` strict) vérifie la **parité binaire `"FIBC"` v1 et `sci` `O(1)` inter-approches sur 11 cibles + `fibgpu verify`**, jusqu'à **`10B`** (`~868 Mo` streamés en mémoire constante `O(1)`), tandis que [Web Cockpit (`cockpit/`)](../cockpit/README.md) orchestre localement (`127.0.0.1:8765`, `0 CU`, design system **Black Dark Blueprint**) les trois approches, la suite consolidée et l'[Atlas interactif (`architecture/atlas/`)](atlas/index.html).

---

### 3.2 Contexte d'affaires (*Business context*)

Le monorepo est un **laboratoire d'ingénierie logicielle et de calcul haute performance** (© 2026 André-Guy Bruneau, licence Apache 2.0) visant quatre objectifs de valeur complémentaires :

- **Objectif 1 — Démontrer la maîtrise d'une architecture Go haute performance (`FibCPU/`)** : approcher la vitesse de `libgmp`/`FLINT` en Go pur jusqu'à `F(10B)` sans sacrifier la lisibilité, la testabilité ni le verrouillage architectural (Clean Architecture 23 paquets / 48 arêtes, PGO, arène `~2,66×`, `GCController` monotone non-STW, TUI).
- **Objectif 2 — Comparer rigoureusement plusieurs écosystèmes sous contrat strict (`FibPolyglotte/`)** : évaluer les comportements, temps de réponse CLI, moteurs NTT binaires en bibliothèque standard pure et méthodes d'ingénierie entre Go, Rust, TypeScript et Python sans code partagé.
- **Objectif 3 — Repousser l'échelle du calcul exact certifié sur matériel accéléré (`FibGPU/`)** : concevoir et valider une chaîne hybride CPU AVX2 / GPU CUDA atteignant `F(10B)` sous la seconde de calcul (`963 ms` RTX 5080, `781 ms` A100) avec preuve `< 2 Ko` et contrôle strict des coûts cloud (`0 CU` par défaut).
- **Objectif 4 — Prouver l'interopérabilité transversale sans régression (`tests/`)** : valider de bout en bout le contrat commun `"FIBC"` v1 + `sci` `O(1)` sur l'ensemble des 11 cibles locales en `0 CU`, des petits indices golden jusqu'au flux binaire `10B`.
- **Objectif 5 — Unifier le pilotage, la métrologie et l'exploration architecturale (`cockpit/` & `architecture/atlas/`)** : fournir une console Web locale confinée (`127.0.0.1:8765`, `0 CU` par défaut, thème **Black Dark Blueprint** conforme WCAG AA/AAA et [`AGENTS.md`](../AGENTS.md)) et un Atlas interactif 100 % hors ligne.

**Exigences non fonctionnelles et contraintes structurantes** :

| Catégorie | Exigence / contrainte vérifiée |
|---|---|
| **Exactitude** | Refus de toute vérification tautologique dans les 3 approches et dans `tests/` : oracles indépendants (`26` goldens itératifs `FibCPU`, `2 001` trames Binet binaires `oracle.fibc`, Binet intervalles + 8 défis premiers aléatoires + parité SHA-256 directe `FibGPU` ↔ `FibCPU` ↔ `FibPolyglotte`). |
| **Isolation** | Chaque sous-projet conserve sa propre configuration (`go.mod`, `package.json`, `.gitignore`, `.gitattributes`) et reste exécutable indépendamment ; `FibCPU/` et `FibPolyglotte/` sont strictement en lecture seule depuis `FibGPU/` (`MonorepoIsolation`) et depuis `tests/`. |
| **Maîtrise des coûts cloud** | Toute commande locale, toute porte qualité par défaut et la totalité de `tests/` consomment strictement **`0 CU`** (`ErrColabForbidden` dans `tests/runner`) ; l'exécution Google Colab est opt-in (`--target colab`) et encadrée par `SessionGuard`. |
| **Qualité vérifiable** | Plancher bloquant de couverture à **`90,0 %`** sur les modules Go (`FibCPU` `93,1 %` WSL2 / `93,3 %` Win, `FibGPU` `90,4 %` Win / `90,9 %` WSL) ; **549 tests** de contrat (`77` `PERF-*`) dans `FibPolyglotte` ; **28 tests** consolidés dans `tests/` ; **`158` tests Go (`5` invariants AST) + `19` suites / `102` tests Vitest + `4` specs / `11` tests Playwright E2E** dans `cockpit/`. |
| **Conformité juridique** | Licence globale [`LICENSE`](../LICENSE) Apache 2.0 ; conservation obligatoire de la notice BSD-3-Clause pour `bigfft` ([`NOTICE`](../NOTICE), embarquée dans l'image Docker `FibCPU`). |

---

### 3.3 Vue conceptuelle de la solution (*Conceptual solution overview*)

Le monorepo est organisé en **trois silos autonomes** documentés sous `architecture/` (incluant l'Atlas interactif `architecture/atlas/`), vérifiés transversalement par la suite consolidée `tests/` et pilotés localement par **Web Cockpit (`cockpit/`)**. Les couplages inter-projets restent strictement en lecture seule ou boîte noire : le **pont oracle binaire `FibGPU` → `FibCPU`**, l'**exécution boîte noire des 11 cibles par `tests/`**, et l'**orchestration sans shell de `cockpit/`**.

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

**Principes conceptuels transverses** :
- **Séparation calcul / représentation / preuve** : la conversion base 10 ($O(M(B)\log B)$) est désormais totalement éliminée des trois modules. Tous produisent en nominal des trames binaires `"FIBC"` v1 ($O(B)$ en streaming) et une notation scientifique `sci`/`exp` en $O(1)$ sans `float64`.
- **Vérification mécanique de l'architecture et de la parité** : les frontières internes sont compilées et testées (`internal/arch_test.go` dans `FibCPU` et `FibGPU`, `10` invariants dans `FibGPU`, `5` invariants AST dans `cockpit/`, `HAR-6` et `77` gardes `PERF-*` dans `FibPolyglotte`), et la parité inter-approches est scellée par `tests/` jusqu'à `10B`.
- **Orientation par cas d'usage** : l'arbre et la matrice de choix complets figurent dans [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md) § 3.

---

### 3.4 Architecture détaillée de la solution (*Solution architecture*)

#### 3.4.1 Architecture de l'information (*Information architecture*)

Le domaine manipule un vocabulaire restreint mais strictement typé entre cinq classes d'artefacts d'information :

| Classe d'information | Contenu et sémantique | Propriétaire / source vérifiée |
|---|---|---|
| **Paramètres de calcul** | Indice $n \ge 0$ (`uint64`), spécifications de liste/plage (`N`, `A..B`, `n1,n2,...`), sélection d'algorithme ou de moteur (`fast`, `matrix`, `fft`, `gmp`, `all`, `cpu-flint`, `cuda-cufft`, `cuda-ntt`), format (`none`, `bin`, `sci`/`exp`), précision `P ∈ [1, 34]`, paliers `FIB_TEST_TIER`. | `FibCPU/internal/config`, `FibPolyglotte/CONTEXT.md`, `FibGPU/internal/cli`, `tests/runner` |
| **Résultats et métadonnées** | Trames binaires `"FIBC"` v1 (+ `.zst` côté `FibGPU`), notation scientifique `O(1)` (`sci`/`exp`), `bitlen`, `num_limbs`, empreinte SHA-256 sur flux `"FIBC"` v1 décompressé, rapports `.json` + `.md` (`FIB_REPORT_PATH`). | `FibCPU/internal/fibc`, `FibCPU/internal/bigfft`, `FibPolyglotte/contracts/`, `FibGPU/internal/fibc`, `tests/fibc` |
| **Preuves et vérifications** | Échange JSONL v2 `COMMIT` / `CHALLENGE` / `PROOF` (`16` résidus modulaires, `cassini_ok`, `doubling_ok`, `max_roe`), `LIST_RESULT`, comparaison `--algo all`, recherche différentielle et preuves modulaires 8 premiers de `tests/`. | `FibGPU/internal/protocol`, `FibPolyglotte/contracts/differentiel.ts`, `FibCPU/internal/orchestration`, `tests/conformance`, `tests/highvalue` |
| **Oracles de référence** | Jeux de vérité indépendants générés hors des moteurs testés : `26` goldens itératifs (`N ≤ 200 000`), `2 001` trames Binet binaires (`oracle.fibc`, `229 464 o`), `6` vecteurs canoniques `.fibc`. | `FibCPU/cmd/generate-golden`, `FibPolyglotte/contracts/generer_oracle.py`, `FibGPU/contracts/vectors.json` |
| **Gouvernance, métrologie & cockpit** | **23 ADR** (`16` `FibCPU`, `6` `FibPolyglotte`, `1` `FibGPU`), politique [`AGENTS.md`](../AGENTS.md), profils de calibration JSON v5, PGO `default.pgo`, journaux de jobs/campagnes (`JSONL` `.bak` / `SQLite` WAL), `16` événements SSE, `22` `ErrorCode` / `16` `ErrorActionID` et manifeste Atlas (`manifest.json`). | `*/docs/adr/`, `AGENTS.md`, `cockpit/internal/{store,api,config}`, `architecture/atlas/manifest.json` |

#### 3.4.2 Architecture applicative (*Application architecture*)

Chaque approche — ainsi que la suite consolidée et Web Cockpit — adopte une topologie applicative proportionnée à son mandat :

- **Approche 1 — `FibCPU/` (monolithe modulaire en Clean Architecture)** — fiche complète : [`approche-1-fibcpu.md`](approche-1-fibcpu.md)
  - **23 paquets Go** (`21` de production, `132` fichiers `.go` prod / **`24 047` LOC** et `140` fichiers tests / **`37 228` LOC**, incluant `internal/fibc`) organisés en couches strictes `cmd/fibcalc` → `internal/app` → `internal/orchestration` → `internal/fibonacci` → `internal/bigfft`, avec **48 arêtes d'import internes exactes** verrouillées par liste blanche dans [`FibCPU/internal/arch_test.go`](../FibCPU/internal/arch_test.go) (ajout de la feuille pure `internal/fibc` et de l'arête `internal/cli → internal/fibc`).
  - Moteurs derrière l'interface `Calculator` et `FibCalculator` : `fast` (Takahashi 2 carrés + `bigfft` récursif), `matrix` (symétrique 3 produits / 2 carrés + Strassen-Winograd), `fft` (`FFTOnlyStrategy`), `gmp` (`-tags gmp`). Sorties `-format none|bin|sci`, listes/plages streaming `-list` et `-range` ; base 10 et `-last-digits` supprimés.
  - Optimisations `ADR-0016` : arène `~2,66×` + transfert zéro-copie `detachedResult`, recycleur 64 bits `largeWordPools` (20 classes quart d'octave), `parallelSteal` hybride P/E-cores, fenêtre outer-parallel `(1M, 4M]`, correction `REV-14` (`TransformCache`), `GCController` monotone non-STW et `sci` `O(1)` (`internal/bigfft/scientific.go`).

- **Approche 2 — `FibPolyglotte/` (quatre applications isolées à 2 *seams*)** — fiche complète : [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md)
  - **Zéro code partagé** ([`ADR-0001`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) entre **Go** (`3 181` LOC), **Rust** (`3 455` LOC `src/*.rs`), **TypeScript** (`2 973` LOC) et **Python** (`671` LOC), unifiés par contrat CLI binaire `"FIBC"` v1 + `--exp` `O(1)` + `--format none` (`ADR-0006`, **549 tests** et **77 gardes `PERF-*`**).
  - Chaque langage sépare **Seam 1** (bibliothèque pure) et **Seam 2** (adaptateur CLI manuel, [`ADR-0002`](../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)), avec bornes `MAX_TERM = 10B` et `MAX_LIST = 100 000` (`--list N|A..B|n1,n2,...` en streaming `O(N)` RAM sur 2 tampons roulants).
  - Moteurs post-`ADR-0006` : Go et Rust utilisent une **NTT binaire base `2^32`** (2 premiers 64 bits, CRT 128 bits sans division, parallélisme stdlib) jusqu'à `10B` ; TypeScript une **NTT binaire base `2^26`** (3 premiers 32 bits, `worker_threads` + `SharedArrayBuffer`) ; **Python** 100 % `int` natif (Karatsuba `O(N^{1,585})`, sans `decimal.Decimal`/`libmpdec` ni `gmpy2`, compromis assumé dans [`ADR-0006`](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md)).

- **Approche 3 — `FibGPU/` (orchestrateur Go zéro dépendance + workers natifs)** — fiche complète : [`approche-3-fibgpu.md`](approche-3-fibgpu.md)
  - Orchestrateur Go en bijection verrouillée : **9 paquets, 9 arêtes d'import internes, 3 feuilles pures** (`internal/fibc`, `internal/oracle`, `internal/colab`), 2 paquets `*_test.go`-only (`internal`, `contracts`), zéro cycle ([`FibGPU/internal/arch_test.go`](../FibGPU/internal/arch_test.go)) et **10 invariants mécanisés** ([`FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), incluant `NoBase10Residuals`). Analyse CLI manuelle sur **5 sous-commandes** (`run`, `list`, `verify`, `bench`, `colab`), `protocol_version = 2` et JSON `schema_version = 2`.
  - **3 moteurs natifs** compilés et vérifiés en WSL2 derrière Takahashi : `cpu-flint` (C17 AVX2 `flint_mpn_sqr` 64 bits + `--list-range` / `--list-stdin` natifs), `cuda-cufft` (C++20/CUDA FP64 R2C + `SignedCarryOp` + CUB) et `cuda-ntt` (2 premiers 64 bits déterministes, NTT 4-step DIF/carré/DIT fusionné, extension radix-3 $3 \cdot 2^{30}$, CRT `uint128`, `CarryOp` CUB et staging hôte borné). Durcissements Colab (`3941b4e`) : `classifyExitZeroStderrAuth`, conversion `wslpath -u` pour `--config` Windows, `check-colab-smoke.sh` et intégration `colab-mcp` validée.

- **Couche transversale — Suite de tests consolidée (`tests/` + `scripts/test-consolidated.{ps1,sh}`)** — documentation : [`tests/README.md`](../tests/README.md)
  - Module Go autonome `github.com/agbruneau/Fibonacci/tests` (**0 dépendance externe**, **4 paquets**, **28 tests top-level**) :
    - `./fibc` : parseur/validateur `"FIBC"` v1 en streaming `O(1)` RAM, hachage SHA-256 à la volée et oracle modulaire à 8 premiers (`FastDoublingModUint64`).
    - `./runner` : registre unifié des **11 cibles** (`fibcpu:{fast,matrix,fft,all}`, `poly:{go,rust,ts,py}`, `fibgpu:{cpu-flint,cuda-ntt,cuda-cufft}`) + `fibgpu verify`, compilation optionnelle (`FIB_AUTO_BUILD`), pont WSL2 direct (`wsl -e`) et garde stricte `0 CU` (`ErrColabForbidden`).
    - `./conformance` : `26` goldens `N = 0..200000`, `oracle.fibc`, `352` vérifications `sci` (`P ∈ {1, 7, 15, 34}`), listes streaming sur 10 cibles, identités algébriques inter-approches, vérification croisée `fibgpu verify` sur les flux de `FibCPU` et `FibPolyglotte`, et contrats d'erreur négatifs.
    - `./highvalue` : validation par paliers (`standard` `1M`/`10M`, `high` `+ 100M`/`1B`, `extreme` `+ 10B` en streaming `O(1)` RAM sur `~868 Mo`), identités modulaires inter-approches à `1M` (`TestHighValueModularIdentities`) et garde VRAM `cuda-cufft` à `10B` (`exit 4`, `TestHighValueVRAMGuard10B`).

- **Interface d'orchestration locale — Web Cockpit (`cockpit/` + `scripts/cockpit.{ps1,sh}`) & Atlas (`architecture/atlas/`)** — documentation : [`cockpit/README.md`](../cockpit/README.md)
  - **Backend Go `1.26`** (`github.com/agbruneau/Fibonacci/cockpit`) : **20 paquets Go** (`19` prod + `internal` test-only, `66` `.go` prod / `24 850` LOC, `35` `.go` tests / `14 193` LOC, `158` `Test*`), **47 routes HTTP** (**42 REST `/api/v1/*`** incluant `GET /api/v1/benchmarks` et `GET /api/v1/benchmarks/{jobId}` + **2 flux SSE** + **2 routes confinées `/architecture-docs*`** + **1 SPA `GET /`**), **16 événements SSE** (incluant `locks.updated` et `colab.sessions`), **22 `ErrorCode`** et **16 `ErrorActionID`**, ordonnanceur à **5 verrous ordonnés**, `PersistingEventSink`, persistance `JSONLStore` (avec secours `.bak`) ou `SQLite` WAL (`--store jsonl|sqlite`), servi exclusivement sur `127.0.0.1:8765` en **`0 CU` par défaut**.
  - **Frontend SPA React `19` / Vite `6` / TypeScript `ES2023`** embarquée (`-tags embed_ui`) : design system **Black Dark Blueprint** + Modern Web Guidance ([`AGENTS.md`](../AGENTS.md)) — **7 `@layer` CSS** (`reset, tokens, base, layout, components, views, utilities`), WCAG AA (`>= 4,5:1`), 1.4.11 (`>= 3,0:1`), thème `high-contrast` AAA (`>= 7,0:1`) et `forced-colors: active` ; `0` prop `style={{...}}` inline JSX (`LogViewer.tsx` seul CSSOM), `0` suppression de lint.
  - **Topologie UI & tests** : **7 vues top-level** (`1 Tableau de bord` `g d`, `2 Studio` `g s`, `3 Experts` `g e`, `4 Benchmarks` `g b`, `5 Conformité & .fibc` `g i`, `6 Historique` `g h`, `7 Architecture` `g a`) / **12 vues fonctionnelles** (`4` onglets Experts + `FibcInspectorView` multi-trames dans `ConformanceView`), **20 fichiers `views/`** (split `StudioView` en 5 fichiers et `FibGpuColabView` + 4 `views/colab/*`), **17 composants** (`<ModalDialog>` sur `<dialog>` natif, `<TabList>` APG, `<LogViewer>` virtualisé, `4` graphiques SVG), **8 hooks / 4 providers** (`Env`, `Jobs`, `NavUi`, `Telemetry` réunis dans `CockpitProvider`), `LogRingBuffer` ; **19 suites / 102 tests Vitest** et **4 specs / 11 tests Playwright E2E**.
  - **Atlas interactif intégré (`architecture/atlas/`)** : généré hors ligne par Archify CLI (`2026-12-11`, rév. `e9e53d8`) — **5 diagrammes Archify** (**`192` citations vérifiées**, `0` diagnostic) et **5 diagnostics Code Analysis** (**`311` fichiers analysés**, `63` modules, `149` arêtes, `191` constats, `0` erreur, `0` cycle d'import runtime), servi en lecture seule par [`cockpit/internal/docsapi/store.go`](../cockpit/internal/docsapi/store.go) (`os.Root`, rejet symlinks `SEC-FS-01`, `presentation.html` hors `os.Root`) avec synchronisation thème temps réel `fibonacci:theme-sync` v1 même origine et validation par [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs) (`3/3` PASS) et [`harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs) (`10/10` PASS).
  - **5 invariants statiques** verrouillés par AST dans [`cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go) (`SEC-EXEC-01`, `NFR-PORT-01`, `SEC-CU-01`, isolation `P1`, `SEC-FS-02`).

#### 3.4.3 Architecture des données (*Data architecture*)

Les trois laboratoires de calcul et `tests/` sont **strictement sans base de données** (flux binaires en mémoire/streaming, fichiers plats canoniques, profil JSON v5 et oracles immuables) ; seul **Web Cockpit (`cockpit/`)** maintient un stockage local d'exploitation (`JSONLStore` avec rotation/secours `.bak` par défaut, ou `SQLite` WAL via `--store sqlite`, plus `FileStore` confiné par `os.Root` sous `.cockpit-data/`).

- **Format binaire canonique partagé `"FIBC"` v1** (implémenté à l'identique dans `FibCPU/internal/fibc`, `FibPolyglotte/` Go/Rust/TS/Python, `FibGPU/internal/fibc` + workers C/CUDA, et `tests/fibc`) :
  - En-tête fixe de **24 octets petit-boutiste** : `[0..4]` magie `"FIBC"`, `[4..8]` `version = 1` (`uint32_le`), `[8..16]` `n` (`uint64_le`), `[16..24]` `bitlen` (`uint64_le`, invariant `bitlen == 0` ssi `n == 0`).
  - Charge utile : $L = 0$ si `bitlen == 0`, sinon $\lfloor(\text{bitlen} - 1)/64\rfloor + 1$ limbes `uint64_le` (LSW-first), limbe de tête non nul ($64(L-1) + \text{bitlen}_{64}(\text{top}) = \text{bitlen}$), taille exacte $24 + 8L$ octets, zéro octet parasite, pas de checksum interne.
  - **Listes streaming** : concaténation directe de trames `"FIBC"` v1 auto-cadrées sans séparateur (ex. `-list 0,10,93` = `24 + 32 + 32 = 88` octets).
  - **Compression optionnelle (`FibGPU` `--zstd`)** : cadre RFC 8878 (`28 B5 2F FD`) + xxHash64 ; le SHA-256 porte toujours sur le flux `"FIBC"` v1 décompressé.
- **Notation scientifique `O(1)` canonique (`sci` / `--exp`)** : `"0"` pour $F(0)$, sinon `<d>.<P-1 chiffres>e+<exp>` (`<d>e+<exp>` si $P = 1$), $P \in [1, 34]$ (défaut `7`), exposant d'au moins 2 chiffres (`e+00`, `e+05`, `e+2089876`), arrondi IEEE *half-to-even* avec report `9.999... → 1.000...e+(e+1)`, calculée en arithmétique entière / `big.Float` sans `float64` ni conversion base 10.
- **Oracles et vecteurs versionnés** :
  - [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) : 26 paires jusqu'à $N = 200\,000$.
  - [`FibPolyglotte/contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc) : 2 001 trames `"FIBC"` v1 (`F(0)..F(2000)`, `229 464` octets, générées par Binet binaire `math.isqrt`, auto-vérifiées par `ORA-01`–`ORA-06`).
  - [`FibGPU/contracts/vectors.json`](../FibGPU/contracts/vectors.json) : 6 fichiers dorés `fib_{0,1,2,10,93,94}.fibc` couvrant la frontière 1 limb (`n=93`, 64 bits) → 2 limbs (`n=94`, 65 bits).
- **État persistant local et atomicité** : cache optionnel de calibration `~/.fibcalc_calibration.json` (`ProfileVersion == 5`) côté `FibCPU` ; écriture temporaire et renommage atomique post-`PROOF` (`--export-bin`) côté `FibGPU` et `-o` côté `FibCPU` ; export optionnel double `.json` + `.md` (`FIB_REPORT_PATH`) côté `tests/`.

#### 3.4.4 Architecture d'intégration (*Integration architecture*)

Six mécanismes d'intégration structurent les frontières internes et externes :

1. **Protocole JSONL v2 *commit-then-challenge* (`FibGPU` orchestrateur ↔ worker natif)** : `protocol_version = 2`, 3 lignes JSONL bornées à `2 048` octets chacune (`DisallowUnknownFields()`), sur `stdin`/`stdout` locaux ou SSH Colab : `COMMIT` (incluant `sha256`, `bitlen`, `num_limbs`, `sci`, `max_roe`) → `CHALLENGE` (8 premiers aléatoires) → `PROOF` (16 résidus + `cassini_ok` + `doubling_ok`), plus `LIST_RESULT` pour `list`. Aucun transfert des gigaoctets de $F(n)$ pendant la certification ; rapatriement `--export-bin` par streaming SSH brut `cat <tmp> </dev/null` + `rm -f` sous `context.WithoutCancel`.
2. **Pont oracle binaire en lecture seule (`FibGPU` → `FibCPU`)** : [`FibGPU/internal/oracle/fibcpu.go`](../FibGPU/internal/oracle/fibcpu.go) invoque localement `../FibCPU/fibcalc(.exe)` par drapeaux nommés (`-n <N> -algo fast -format bin -q`) pour une **parité SHA-256 `"FIBC"` v1 directe** jusqu'à $N \le 10^8$, désactivable par `--no-fibcpu`. `FibGPU/scripts/check-wsl.sh` lit aussi les 26 goldens de `FibCPU`.
3. **Intégration boîte noire multi-approches (`tests/runner`)** : orchestre les binaires compilés Windows natifs (`FibCPU`, `FibPolyglotte`, `fibgpu.exe verify`) et les binaires ELF WSL2 (`FibGPU` `cpu-flint`, `cuda-ntt`, `cuda-cufft` via `wsl -e`), normalise les drapeaux de format/précision/listes et valide les flux `"FIBC"` v1 en streaming `O(1)` RAM.
4. **Contrats CLI et divergence des codes de sortie** :
   - `FibPolyglotte` verrouille `stdout`/`stderr`, ASCII LF / `"FIBC"` v1 et fd 2 fermé (`CLI-V04`) via `contracts/cli.test.ts` (**549 tests**) ; `FibGPU` valide binaire compilé (`NoGoRunInContracts`, `FM-01`–`FM-28`, JSON `schema_version = 2`).
   - **Divergence connue des codes de sortie** (normalisée par `tests/runner`) : seuls `0` (succès) et `3` (discordance / échec de vérification) sont communs aux trois approches ; `2` signifie *timeout* dans `FibCPU` mais *erreur d'usage* dans `FibPolyglotte` et `FibGPU` (`FibCPU` utilise `4` pour config/RAM et `130` pour signal ; `FibGPU` utilise `4` pour infra/RAM/VRAM et `5` pour timeout/signal).
5. **Ponts d'outillage externe (`FibGPU`)** : décompression `.fibc.zst` déléguée à `zstd -dc` (repli `build/fib_flint --decompress-zstd` uniquement sur `exec.ErrNotFound`), pont WSL vers `google-colab-cli 0.8.1` (durci `3941b4e` : `classifyExitZeroStderrAuth` contre `sync_sessions()` exit 0 + HTTP `401`/`403` sur `stderr`, conversion `wslpath -u` pour `--config` Windows dans `runner.go`), et pont Windows `colab-mcp v1.0.1` validé (`ws://localhost`, audité par `fibgpu colab doctor --check-mcp`).
6. **API REST/SSE & pont thème Web Cockpit ↔ Atlas (`cockpit/`)** : **42 routes REST + 2 flux SSE** (`/api/v1/jobs/{id}/events`, `/api/v1/telemetry/stream`) véhiculant **16 événements SSE** (incluant `locks.updated` et `colab.sessions`) avec `PersistingEventSink` et **16 `ErrorActionID`** guidés ; pont `window.postMessage` strictement même origine (`fibonacci:theme-sync` v1, `Origin.from()` + repli `new URL`, rejet `"null"`/`file://`) synchronisant le thème dark/light/high-contrast entre `ArchitectureView`, l'Atlas et les 10 artefacts embarqués.

#### 3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)

| Approche / couche | Cibles matérielles & OS vérifiés | Conteneurisation / isolation | Dimensionnement mémoire & repères vérifiés |
|---|---|---|---|
| **`FibCPU/`** | Windows 11, Linux, macOS, WSL2 (Go `1.26.1+` ; `-tags gmp` avec CGO + `libgmp-dev` ; `-tags purego` ; 32 bits compilé mais hors CI ; WASI exclu). | [`Dockerfile`](../FibCPU/Dockerfile) 2 étapes (`golang:1.26-bookworm` → `distroless/base-debian12` épinglés par digest OCI) ; [`.devcontainer`](../FibCPU/.devcontainer/devcontainer.json). | **Station 24 threads Core Ultra 9 275HX (`ADR-0016`, PGO)** : `100M` `72,4 ms` Win / `86,0 ms` WSL2 ; `1B` `790 ms` Win / `886 ms` WSL2 ; **`10B` `8,80 s` (`10,90 GiB`, `gc=0`) Win / `10,66 s` (`10,63 GiB`) WSL2** (est. `15,8 Go`). *(Repère antérieur `v5.1.0` 2 vCPUs Xeon : `58,99 ms` à `10M`, `1,13×` de `libgmp`.)* |
| **`FibPolyglotte/`** | Windows 11 (Go `1.27.4`, Rust `1.99.1` GNU, Node `26.14.0`, Python `3.14.10`) et Linux (`check` validé). | Processus locaux isolés (`.build/fib.exe`, `rust/target/release/fib.exe`, `.build/ts/cli.js`, `python -I -S`). | **Suite consolidée Win 11 (`1M..10B` binaire `"FIBC"` v1)** : `poly:rust` `11,0 ms` (`1M`), `293,0 ms` (`100M`), `1,94 s` (`1B`), **`19,23 s` (`10B`)** ; `poly:go` `10,5 ms` (`1M`), `2,23 s` (`1B`), **`21,93 s` (`10B`)** ; `poly:ts` `43,5 ms` (`1M`), `1,79 s` (`100M`) ; `poly:py` `40,8 ms` (`1M`), `732,8 ms` (`10M`, Karatsuba `int`). |
| **`FibGPU/`** | Orchestrateur Go : Windows 11 PS 5.1, Linux, WSL2 (`0 CU`). Moteurs natifs : WSL2 Ubuntu 24.04 AVX2 + CUDA `13.0` (`sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`, `--cudart static`). Cloud : Google Colab opt-in (`A100`/`L4`/`T4` validés ; `TPU` exclus). | Binaire autonome Go + `build/fib_flint` (statique GMP `6.3.0`/MPFR `4.2.2`/FLINT `3.6.0`) + `build/fib_cuda`. | **RTX 5080 Laptop 16 Gio + Core Ultra 9 275HX (WSL2, `0 CU`)** : `cuda-ntt` `10B` en **`962,8 ms` compute / `1,24–1,43 s` wall** (`141,1 MiB` RAM hôte) ; `cpu-flint` `10B` en `6,70 s` compute / `9,38 s` wall ; `cuda-cufft` `1B` en `484–625 ms` (garde VRAM `exit 4` vérifiée à `10B`). **Colab opt-in `10B` compute** : `A100 cuda-cufft` **`780,6 ms`**, `A100 cuda-ntt` `944,8 ms`, `L4 cuda-ntt` `1,92 s`, `T4 cuda-ntt` `3,22 s`. |
| **`tests/` (Consolidé)** | Windows 11 PowerShell 5.1/7+ (`scripts/test-consolidated.ps1`) + pont WSL2 direct (`wsl -e`), et Linux/WSL2 (`scripts/test-consolidated.sh`). | Module Go pur (`0` dép. tierce, `0 CU`), exécution boîte noire et streaming `O(1)` RAM (`~868 Mo` à `10B`). | **`standard` (`1M`, `10M`, 11/11 cibles)** : `28 s` (28/28 tests). **`high` (`1M..1B`)** : `22,3 s` sur `./highvalue`. **`extreme` (`10B`, 5/5 cibles)** : `90,2 s` avec parité SHA-256 bit-à-bit. |
| **`cockpit/` (Web Cockpit)** | Windows 11 (`scripts/cockpit.ps1`) et Linux / WSL2 / macOS (`scripts/cockpit.sh`), boucle `127.0.0.1:8765`, `0 CU` par défaut. | Binaire Go `1.26` `-tags embed_ui` embarquant la SPA React `19` (`cockpit/web/dist/`), persistance locale `JSONL` (`.bak`) ou `SQLite` WAL, confinement `os.Root`. | **20 paquets Go**, **47 routes HTTP** (`42` REST + `2` SSE + `/architecture-docs*` + SPA), **7/12 vues** Black Dark Blueprint, **158 tests Go**, **19 suites / 102 tests Vitest**, **4 specs / 11 tests Playwright E2E**. |

**Parité SHA-256 et temps mesurés en direct sur le même hôte (`tests/`, Core Ultra 9 275HX 24 threads + RTX 5080 Laptop 16 Gio, `0 CU`)** :

| Échelle | $N$ | `bitlen` | `SHA-256[:12]` (`"FIBC"` v1) | `sci` (`P = 7`) | Cibles vérifiées & temps wall-to-wall (ms) |
|---|---:|---:|---|---|---|
| **`1M`** | `1 000 000` | `694 241` | `465629b3b1ae` | `1.953282e+208987` | **11/11** : `poly:go` 10,5 · `poly:rust` 11,0 · `fibcpu:fft` 14,0 · `fibcpu:fast` 14,4 · `fibcpu:matrix` 16,2 · `fibcpu:all` 16,9 · `poly:py` 40,8 · `poly:ts` 43,5 · `cpu-flint` 129,5 · `cuda-ntt` 360,8 · `cuda-cufft` 378,9 (`roe=0,0025`) · `verify` 27,5 |
| **`10M`** | `10 000 000` | `6 942 418` | `eecaad085086` | `1.129834e+2089876` | **11/11** : `fibcpu:fast` 27,7 · `fibcpu:fft` 29,1 · `poly:go` 37,5 · `poly:rust` 41,4 · `fibcpu:all` 51,6 · `fibcpu:matrix` 55,7 · `cpu-flint` 115,4 · `cuda-ntt` 323,8 · `cuda-cufft` 325,8 (`roe=0,0078`) · `poly:ts` 610,4 · `poly:py` 732,8 |
| **`100M`** | `100 000 000` | `69 424 191` | `db66424f296e` | `4.737103e+20898763` | **8/8** : `fibcpu:fast` 135,5 · `fibcpu:fft` 140,7 · `cpu-flint` 174,1 · `poly:go` 266,6 · `poly:rust` 293,0 · `cuda-ntt` 350,7 · `cuda-cufft` 381,0 (`roe=0,0127`) · `poly:ts` 1 785,8 · `verify` 134,2 |
| **`1B`** | `1 000 000 000` | `694 241 913` | `c084099bdc04` | `7.952318e+208987639` | **6/6** : `cuda-ntt` **476,9** · `cuda-cufft` 625,5 (`roe=0,0117`) · `cpu-flint` 756,6 · `fibcpu:fast` 1 276,6 · `poly:rust` 1 939,3 · `poly:go` 2 231,1 |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `725499faec5b` | `1.413521e+2089876402` | **5/5** : `cuda-ntt` **1 429,9** · `cpu-flint` 9 377,6 · `fibcpu:fast` 13 557,6 · `poly:rust` 19 229,1 · `poly:go` 21 934,2 (`cuda-cufft` garde VRAM `exit 4` vérifiée en 287,8 ms) |

#### 3.4.6 Architecture de sécurité (*Security architecture*)

Bien que le dépôt soit un ensemble d'outils CLI locaux (complété par un Web Cockpit confiné à `127.0.0.1`) sans serveur exposé sur le réseau ni données personnelles, plusieurs contrôles de sécurité, d'intégrité et de chaîne d'approvisionnement sont explicitement architecturés et vérifiés :

- **Modèle de menace et intégrité cryptographique (`FibGPU` & `tests/`)** :
  - Le protocole *commit-then-challenge* v2 vise la détection des **fautes accidentelles** (calcul, arrondi FP64, retenue, mémoire, transport) avec $P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ à $n = 10^{10}$ et `0` sur tout bit isolé. Il **ne protège pas contre un worker malveillant (byzantin)** : la vérification indépendante d'un fichier exporté requiert `fibgpu verify`.
  - Les 8 premiers de `CHALLENGE` sont tirés par rejet via `crypto/rand` dans $[2^{62}, 2^{63})$ hors 36 `FORBIDDEN_PRIMES`, et re-vérifiés côté worker par Miller–Rabin déterministe à 7 bases (Sinclair 2011).
  - Intégrité des artefacts : empreinte SHA-256 sur le flux `"FIBC"` v1 décompressé, somme xxHash64 sur `--zstd`, écriture et renommage atomiques exclusivement après validation complète de `PROOF`.
- **Chaîne d'approvisionnement et réduction de surface** :
  - **Zéro dépendance Go tierce** verrouillé mécaniquement dans `FibGPU` (`ZeroThirdPartyDeps`) et respecté dans `tests/` (`go.mod` sans `require`) ; `0` dépendance runtime en Go/TS/Python dans `FibPolyglotte`.
  - Analyse de vulnérabilités `govulncheck@v1.7.0` (`0` vulnérabilité atteignable) et `golangci-lint@v2.15.0` (`0` finding/issue) dans les portes `FibCPU` et `FibGPU`, avec versions d'outils épinglées dans `scripts/tools.env` (et vérifiées par SHA-256 dans `FibGPU`).
  - Conteneur `FibCPU` exécuté en **non-privilégié** (`USER nonroot:nonroot`) sur `distroless/base-debian12` avec bases épinglées par **digest OCI multi-arch** (`SEC-04`).
- **Sûreté d'exécution et isolation ressources** :
  - `FibCPU` : protection contre les OOM par `--memory-limit` (`EstimateMemoryUsage` recalibré à `15,8 Go` à `10B`, rejet `> 2^48` octets) et `GCController` monotone ; repli `-tags purego` hors `go:linkname` ; séparation stricte des paniques dans `bigfft` ([`ADR-0002`](../FibCPU/docs/adr/0002-recover-strategy.md)).
  - `FibGPU` : `DisallowUnknownFields()` et plafond `2 048` octets par ligne JSONL ; gardes `maxROE < 0,40`, `maxAbsVal < 2^52`, `perfRatio <= 8` (`cuda-cufft`) ; garde `V_ram <= 0,90 MemAvailable` (`cpu-flint`).
  - `tests/` : garde programmatique `ErrColabForbidden` interdisant toute invocation Colab (`0 CU` strict) et streaming `O(1)` RAM pour prévenir tout OOM lors de la vérification `10B`.
- **Authentification cloud et protection contre les fuites (`FibGPU` Colab)** :
  - Authentification `--auth=adc` limitée aux **4 scopes exacts** (`openid`, `cloud-platform`, `userinfo.email`, `colaboratory`), clé SSH `ed25519` obligatoire, `classifyExitZeroStderrAuth` sur erreurs d'auth `401`/`403` masquées en code `0`, traduction `wslpath -u` pour `--config`, `fibgpu colab doctor --check-mcp` sans exposition de secrets, et `colab stop-all` exigeant `--yes` hors TTY.
- **Durcissement local du Web Cockpit (`cockpit/`)** :
  - `SEC-NET` : écoute IPv4 strictement `127.0.0.1` (`--addr`/`--allow-remote` refusés), validation `Host`/`Origin`/`Sec-Fetch-Site`, jeton 256 bits `X-Cockpit-Token` (jamais en query string), tickets de téléchargement à usage unique (30 s), `X-Frame-Options` (`DENY` par défaut, `SAMEORIGIN` restreint à `/architecture-docs/*`), CSP stricte `style-src 'self'` sur `/` (compatible `0` style inline JSX) et `connect-src 'none'; frame-ancestors 'self'` sur `/architecture-docs/*` ([`cockpit/internal/api/security.go`](../cockpit/internal/api/security.go)).
  - `SEC-EXEC` / `SEC-FS` / `SEC-CU` : zéro shell dynamique (`TestNoShellInjection`), confinement `os.Root` + `Lstat`/`os.SameFile` sur `architecture/atlas/` (`presentation.html` hors `os.Root`) et les exports, et isolation AST `0 CU` des paquets locaux (`TestZeroCULocalPaths`).

---

### 3.5 Livraison et déploiement de la solution (*Solution delivery*)

Chaque sous-projet possède sa propre chaîne de build et ses portes qualité locales, complétées par la porte transversale multi-approches à la racine (`scripts/test-consolidated.{ps1,sh}`) :

| Composant | Build & artefacts livrés | Portes qualité locales vérifiées | Couverture / indicateurs |
|---|---|---|---|
| **`FibCPU/`** | `go build -trimpath -pgo=cmd/fibcalc/default.pgo -o fibcalc(.exe) ./cmd/fibcalc`, `make build-gmp` (`-tags gmp`), image Docker `distroless`. | [`scripts/check.sh`](../FibCPU/scripts/check.sh) (7 étapes dont `3b` GMP), [`scripts/check.ps1`](../FibCPU/scripts/check.ps1) (auto-détection Go `>= 1.26`). | **93,1 %** WSL2 / **93,3 %** Win (plancher `90,0 %`), **23 paquets / 48 arêtes**, `943` tests, `54` benchmarks, `26` goldens, `4` propriétés `gopter`, **6 fuzzers**, `0` finding `golangci-lint`, `0` CVE `govulncheck` (WSL2). |
| **`FibPolyglotte/`** | Compilation transparente via `contracts/lancement.ts` (`.build/fib.exe`, `rust/target/release/fib.exe`, `.build/ts/cli.js`, `python -I -S`). | `npm run check` (`check:go`, `check:rust`, `check:ts`, `check:py`), `npm run contract`, `npm run differentiel`, `npm run bench`, `npm run echelle`. | **549 tests** de contrat (`4 × 132` CLI + `6` ORA + `15` HAR), **77 gardes `PERF-*`**, `10` scénarios `bench.ts`, `oracle.fibc` (2 001 trames), `57/64` mutants tués ; vert Windows 11. |
| **`FibGPU/`** | `go build -trimpath -o build/fibgpu(.exe) ./cmd/fibgpu` ; moteurs natifs via `scripts/build-flint-wsl.sh` (statique FLINT 3.6.0) et `scripts/build-cuda-wsl.sh` (CUDA 13.0 fatbinary `sm_75..sm_120`). | [`scripts/check.ps1`](../FibGPU/scripts/check.ps1) (`0 CU`), [`scripts/check.sh`](../FibGPU/scripts/check.sh) (`0 CU`), [`scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh) (`0 CU`), [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh) (opt-in, durci). | **90,4 %** Win / **90,9 %** WSL (plancher `90,0 %`), `9` paquets/`9` arêtes, **10 invariants**, `118` tests Go, `28/28` `feature_map`, `87/87` constats d'audit résolus, `0` issue `golangci-lint`, `0` CVE `govulncheck`. |
| **`tests/` (Consolidé)** | Compilation automatique optionnelle (`FIB_AUTO_BUILD=1`) des binaires requis ; exécution `go test` pure Go (`0` dép. tierce). | [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) (Win PS 5.1/7+) et [`scripts/test-consolidated.sh`](../scripts/test-consolidated.sh) (Linux/WSL2), strict **`0 CU`**. | **4 paquets, 28 tests top-level**, **11/11 cibles** PASS (`standard` `28 s`), `high` (`1M..1B`, `22,3 s`), `extreme` (`10B`, 5/5 cibles, `90,2 s`), `go vet` / `gofmt` propres, export double `.json` + `.md`. |
| **`cockpit/` (Web Cockpit)** | Build UI Vite (`cockpit/web/dist/`) puis binaire Go autonome `-tags embed_ui -trimpath` (`cockpit/build/cockpit(.exe)`). | [`scripts/cockpit.ps1`](../scripts/cockpit.ps1) (`-Build`), [`scripts/cockpit.sh`](../scripts/cockpit.sh) (`--build`), [`cockpit/Makefile`](../cockpit/Makefile) (`make check`, `test-e2e`), [`verify-atlas-portal.mjs`](scripts/verify-atlas-portal.mjs), [`harmonize-atlas-artifacts.mjs`](scripts/harmonize-atlas-artifacts.mjs), **`0 CU`** local par défaut. | `go vet`, `go test -race -tags embed_ui ./...` (`158` tests Go + **5 invariants AST**), `tsc --noEmit`, **19 suites / 102 tests Vitest**, **4 specs / 11 tests Playwright E2E**, `3/3` Atlas portal + `10/10` harmonisation. |

**Écart de livraison restant** :
- **Absence de CI GitHub Actions à la racine** : [`FibCPU/.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml) ne s'exécute pas dans `agbruneau/Fibonacci` (GitHub ne lit que `.github/` à la racine) ; les quatre portes (`FibCPU`, `FibPolyglotte`, `FibGPU`, `tests/`) s'exécutent localement.

---

### 3.6 Gestion opérationnelle et cycle de vie (*Solution management*)

- **Gouvernance des décisions architecturales (23 ADR)** :
  - `FibCPU/` : **16 ADR** (`0001`–`0016`) traçant notamment l'abandon du `DynamicThresholdManager`, la stratégie `recover()`, le refcount GC, la liste blanche d'imports, la campagne `v5.1.0` (`ADR-0015`) et la mise à l'échelle `F(10B)` + correction `REV-14` (`ADR-0016`), adossés à [`FibCPU/docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md).
  - `FibPolyglotte/` : **6 ADR** (`0001`–`0006`, dont `0003` remplacée par `0004`, passage à `10B` en `0005` et élimination de la base 10 + listes binaires en `0006`), glossaire [`CONTEXT.md`](../FibPolyglotte/CONTEXT.md) et journal [`docs/exploration.md`](../FibPolyglotte/docs/exploration.md).
  - `FibGPU/` : **1 ADR** ([`0001-architecture.md`](../FibGPU/docs/adr/0001-architecture.md), `D1`–`D13`) et invariants `IA-R1`–`IA-R5`, validés par les campagnes locales RTX 5080 et Google Colab (`A100`/`L4`/`T4`, `2,53 CU`).
- **Observabilité, réglage et diagnostic en exploitation** :
  - **`FibCPU`** : TUI Bubble Tea et `GCController` alimentés par `runtime/metrics` (sans pause STW `ReadMemStats`, garanti par garde AST) ; calibration automatique à 3 paliers (`--auto-calibrate`) et PGO `default.pgo`.
  - **`FibPolyglotte`** : banc 10 scénarios + protocole A/B apparié alterné en nombre pair (`--contre REF`), boucle différentielle isolée et certification streaming `npm run echelle`.
  - **`FibGPU`** : diagnostic complet `fibgpu colab doctor [--json] [--check-mcp]` (7 contrôles), `SessionGuard` (`sync.Once` + `context.WithoutCancel` 30 s), `colab stop-all` anti-orphelins `[?]`, et plafonds CU par jalon (`0,50 / 5,00 / 12,00 / 7,50 CU`, alerte `25,00`, arrêt dur `30,00`).
  - **`tests/`** : rapports reproductibles `.json` + `.md` via `-Report` / `--report` (`FIB_REPORT_PATH`) consignant temps wall-to-wall, empreintes SHA-256 et vérifications modulaires par palier (`standard`/`high`/`extreme`).
  - **`cockpit/`** : télémétrie temps réel CPU/RAM/WSL/GPU (`telemetry/stream`), état des 5 verrous (`locks.updated`), surveillance des sessions Colab (`colab.sessions`), journaux virtualisés persistés (`PersistingEventSink` + `LogRingBuffer`) et bannière guidée sur `16` `ErrorActionID`.
- **Gestion de la dette et pistes d'évolution** :
  - *Historique et issues distribués* : les commits antérieurs (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), étiquettes `v3.0.0`–`v5.0.0`, `PRD.md` et issues `agbruneau/Fib#…` demeurent dans leurs dépôts d'origine.
  - *Coûts de maintenance assumés* : duplication ×4 et entretien des `77` gardes `PERF-*` dans `FibPolyglotte` (compromis Python Karatsuba post-`ADR-0006` et absence de linter Python dans `check:py`), suivi manuel du digest Docker et de `go:linkname` dans `FibCPU`, analyseur CLI manuel et compilation statique FLINT `3.6.0` dans `FibGPU`, et quirk `fibgpu list --engine cuda-cufft` sans `--allow-slow-fp64` sur GPU grand public.
  - *Pistes d'évolution prioritaires* : ajout d'un workflow CI GitHub Actions à la racine filtré par chemin (`0 CU`) incluant `cockpit/` et `scripts/test-consolidated.sh --tier standard`, jalon `100B` sur GPU 96 Go (`G4`) dès disponibilité backend, et analyseur statique Python (`ruff`/`mypy`) dans `FibPolyglotte` (détails dans [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md) § 2).

---

### 3.7 Annexes (*Appendix*)

#### A. Index du dossier d'architecture globale

| Document | Rôle et contenu |
|---|---|
| **[SAD global](README.md)** *(ce fichier)* | Document d'architecture de solution condensé structuré selon le chapitre 17 (*Solutions Architect's Handbook*, 4e éd.). |
| **[SAD exhaustif (Markdown)](SAD-architecture-detaillee.md)** | Version complète et autonome de l'architecture détaillée (sections 1 à 3.7, inventaires des paquets/arêtes, convergence `"FIBC"` v1, suite consolidée `tests/`, **Web Cockpit Black Dark Blueprint**, Atlas, mesures `1M..10B`, sécurité et registre des 23 ADR). |
| **[SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf)** | Édition imprimable A4 vectorielle générée depuis `SAD-architecture-detaillee.md` via [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs) (page de garde, 7 diagrammes SVG, pagination). |
| **[Approche 1 — FibCalc (`FibCPU/`)](approche-1-fibcpu.md)** | Clean Architecture 23 paquets / 48 arêtes, `internal/fibc`, algorithmes (`fast`, `matrix`, `fft`, `gmp`), `bigfft` Schönhage-Strassen, optimisations `ADR-0016` (`10B` en `8,80 s`, `gc=0`) et limites. |
| **[Approche 2 — Fib (`FibPolyglotte/`)](approche-2-fibpolyglotte.md)** | Contrat CLI binaire `"FIBC"` v1 + `--exp` `O(1)` (`ADR-0006`), oracle `oracle.fibc`, harnais `contracts/` (**549 tests**, `77` gardes `PERF-*`, différentiel, banc A/B, `echelle`), NTT binaires Go/Rust/TS, compromis Python `int` et limites. |
| **[Approche 3 — FibGPU (`FibGPU/`)](approche-3-fibgpu.md)** | Orchestrateur Go zéro dépendance (9 paquets / 9 arêtes, `10` invariants, 5 sous-commandes, protocole v2), moteurs natifs vérifiés (`cpu-flint`, `cuda-ntt`, `cuda-cufft`), format `"FIBC"` v1, mesures RTX 5080 et Colab durci (`A100`/`L4`/`T4`) et limites. |
| **[Analyse comparative et guide de décision](analyse-comparative-et-decision.md)** | Comparaison transversale sur 6 axes, parité consolidée `1M..10B` (`tests/`), Web Cockpit & Atlas, synergies existantes et potentielles, matrice et arbre de décision. |
| **[Présentation interactive (HTML)](presentation.html)** | Deck autonome en **13 diapositives** (thème Black Dark Blueprint + haut contraste AAA, 7 diagrammes SVG, notes d'orateur et sélecteur de décision), ouvrable localement sans dépendance externe. |
| **[Atlas interactif (Archify)](atlas/index.html)** *(guide : [`atlas/README.md`](atlas/README.md))* | Portail Web **100 % hors ligne** regroupant **5 diagrammes interactifs** (`192` citations vérifiées, `0` diagnostic) et **5 diagnostics statiques Code Analysis** (`311` fichiers analysés, `63` modules, `149` arêtes, `0` erreur, `0` cycle d'import runtime ; `2026-12-11`, rév. `e9e53d8`, harmonisés Black Dark Blueprint / HC AAA), consultable directement via `file:///` ou intégré dans la vue **Architecture** (`7` / `g a`) de Web Cockpit. |

#### B. Conventions de lecture et glossaire concis

- **Langue & portée** : français canadien (termes techniques, commandes et identifiants en anglais). Ce dossier racine (`architecture/`) couvre l'ensemble du monorepo ; `FibCPU/` conserve son propre dossier interne sous [`FibCPU/docs/architecture/README.md`](../FibCPU/docs/architecture/README.md).
- **Glossaire** :
  - **SAD** (*Solution Architecture Document*) : document de référence couvrant les vues métier, conceptuelle, applicative, données, intégration, infrastructure, sécurité, livraison et exploitation.
  - **ADR** (*Architecture Decision Record*) : enregistrement immuable et daté d'une décision architecturale et de ses compromis (**23 ADR** dans le monorepo).
  - **FIBC v1** : format binaire canonique partagé par `FibCPU`, `FibPolyglotte`, `FibGPU` et `tests/` (en-tête 24 o LE + limbes `uint64_le` LSW-first, concaténation directe en streaming pour les listes, compressable en `--zstd` côté `FibGPU`).
  - **`sci` / `--exp` `O(1)`** : notation scientifique canonique sans `float64` ni conversion base 10 (`P ∈ [1, 34]`, défaut `7`, arrondi *half-to-even*).
  - **NTT / CRT / ROE** : *Number Theoretic Transform* (transformée modulaire exacte), *Chinese Remainder Theorem* (reconstruction exacte), *Round-Off Error* (erreur d'arrondi maximale FP64 surveillée `< 0,40` dans `cuda-cufft`).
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

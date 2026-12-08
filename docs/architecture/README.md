# Document d'architecture de solution (SAD) — Monorepo `agbruneau/Fibonacci`

> **Dossier d'architecture globale (SAD)** · **SAD global (ici)** · [SAD exhaustif (MD)](SAD-architecture-detaillee.md) · [SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html)

*Structuré selon le chapitre 17 (« Solution Architecture Document ») du **Solutions Architect's Handbook** (4e édition) et fondé sur les trois approches de calcul exact de $F(n)$ du monorepo [`agbruneau/Fibonacci`](../../README.md).*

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

Ce document d'architecture de solution (**SAD**) établit la référence architecturale unique du monorepo [`agbruneau/Fibonacci`](../../README.md). Il répond à quatre objectifs opérationnels :

1. **Aligner les décisions sur les trois approches** : expliciter pourquoi le dépôt maintient trois laboratoires distincts (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`) autour d'un même problème canonique — le calcul exact de $F(n)$ — plutôt qu'une base de code fusionnée.
2. **Garantir les frontières et invariants du monorepo** : documenter l'isolation stricte des sous-projets, l'unique pont autorisé en lecture seule (`FibGPU` → `FibCPU`) et les gardes mécanisées qui les font respecter.
3. **Appuyer les choix techniques sur des faits vérifiés** : distinguer systématiquement ce qui est mesuré et vérifié dans le dépôt (benchmarks `FibCPU` `v5.1.0`, bancs `FibPolyglotte`, porte Go `0 CU` de `FibGPU`) de ce qui relève encore de la capacité de conception (moteurs natifs `FibGPU` en attente des jalons `J0`–`J3`).
4. **Fournir un point d'entrée normalisé** pour les revues d'architecture, l'intégration de nouvelles contributions, les audits qualité et l'orientation vers la bonne approche selon le cas d'usage.

---

## 2. Vues architecturales du SAD (*Views of the SAD*)

Pour répondre aux besoins de lecteurs distincts sans dupliquer les fiches détaillées, ce SAD projette l'architecture du monorepo selon huit vues complémentaires :

| Vue architecturale | Parties prenantes principales | Questions traitées | Section SAD et compléments détaillés |
|---|---|---|---|
| **Contexte & vue d'ensemble** | Commanditaire, architecte, nouveaux contributeurs | Pourquoi ce problème, quels objectifs, quels critères de succès et quelle portée par approche ? | [§ 3.1](#31-vue-densemble-de-la-solution-solution-overview), [§ 3.2](#32-contexte-daffaires-business-context) |
| **Conceptuelle** | Architecte de solution, réviseurs | Comment coexistent les 3 sous-projets, quels principes les guident et quelles frontières les isolent ? | [§ 3.3](#33-vue-conceptuelle-de-la-solution-conceptual-solution-overview), [Analyse comparative](analyse-comparative-et-decision.md) |
| **Information** | Architecte, développeurs, auditeurs | Quels concepts du domaine, artefacts de calcul, preuves et registres de décisions circulent ? | [§ 3.4.1](#341-architecture-de-linformation-information-architecture) |
| **Applicative** | Développeurs Go / Rust / TS / Python / C / CUDA | Comment chaque sous-projet découpe ses couches, paquets, *seams* et moteurs de calcul ? | [§ 3.4.2](#342-architecture-applicative-application-architecture), [FibCPU](approche-1-fibcpu.md), [FibPolyglotte](approche-2-fibpolyglotte.md), [FibGPU](approche-3-fibgpu.md) |
| **Données** | Ingénieurs performance & calcul scientifique | Quelles représentations grands entiers, formats binaires (`FIBC` v1), oracles et profils sont employés ? | [§ 3.4.3](#343-architecture-des-données-data-architecture) |
| **Intégration** | Architecte, ingénieurs CLI / protocole | Quels contrats CLI, protocoles JSONL, codes de sortie et ponts inter-processus / SSH relient les composants ? | [§ 3.4.4](#344-architecture-dintégration-integration-architecture) |
| **Infrastructure & sécurité** | Opérateurs, responsables sécurité & coûts cloud | Sur quelles machines, conteneurs, GPU ou VM Colab la solution tourne-t-elle, avec quel modèle de menace et quels garde-fous ? | [§ 3.4.5](#345-architecture-dinfrastructure-infrastructure-architecture), [§ 3.4.6](#346-architecture-de-sécurité-security-architecture) |
| **Livraison & exploitation** | Mainteneurs, QA, responsables qualité | Comment compiler, tester, qualifier, diagnostiquer et faire évoluer les trois laboratoires dans le temps ? | [§ 3.5](#35-livraison-et-déploiement-de-la-solution-solution-delivery), [§ 3.6](#36-gestion-opérationnelle-et-cycle-de-vie-solution-management) |

---

## 3. Structure du SAD (*Structure of the SAD*)

Les sections ci-dessous déroulent la structure normalisée du SAD de bout en bout pour l'ensemble du monorepo, en consolidant les faits vérifiés des trois fiches d'approche ([`approche-1-fibcpu.md`](approche-1-fibcpu.md), [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md), [`approche-3-fibgpu.md`](approche-3-fibgpu.md)) et de l'[analyse comparative](analyse-comparative-et-decision.md).

### 3.1 Vue d'ensemble de la solution (*Solution overview*)

[`agbruneau/Fibonacci`](../../README.md) réunit trois laboratoires d'ingénierie logicielle autour d'un problème volontairement simple — **calculer exactement $F(n)$** — parce qu'il cumule quatre propriétés discriminantes :

1. **Exactitude vérifiable sans ambiguïté** : chaque bit de $F(n)$ est déterminé et contrôlable par oracle indépendant ou identités algébriques (récurrence, doublement, Cassini, périodes de Pisano, divisibilité).
2. **Pluralité algorithmique mesurable** : une même spécification met en concurrence des algorithmes en $O(n)$, en $O(\log n)$ opérations sur grands entiers (Fast Doubling Takahashi/GMP, matrices Strassen-Winograd, Lucas) et des multiplications asymptotiques (Karatsuba, FFT Schönhage-Strassen, `cuFFT` FP64, NTT modulaire 64 bits).
3. **Croissance linéaire de la charge** : la taille binaire $B \approx 0{,}69424 \cdot n$ bits expose successivement le démarrage CLI ($n \le 10^5$), l'arithmétique et les allocations ($10^5$–$10^7$), le mur de la conversion décimale ($10^8$) et la capacité RAM/VRAM ($> 10^8$).
4. **Visibilité immédiate des compromis d'architecture** : sur un calcul aussi épuré, tout surcoût de couches, de sérialisation, de runtime ou de dépendance devient mesurable.

| Critère | Approche 1 — `FibCPU/` (FibCalc) | Approche 2 — `FibPolyglotte/` (Fib) | Approche 3 — `FibGPU/` |
|---|---|---|---|
| **Origine et licence** | `agbruneau/FiboGo@6b51364` + évolutions (`v5.1.0`) · Apache 2.0 (`bigfft` BSD-3-Clause) | `agbruneau/FiboPolyGlotte@18877d5` · Apache 2.0 | Natif au monorepo · Apache 2.0 |
| **Langages & dépendances** | Go `1.26.1+` (TUI Bubble Tea, `gopsutil`, `gopter`, `gmp` optionnel) | Go `1.26+`, Rust éd. `2024` (`num-bigint 0.5.1`), TypeScript `7.0.2` / Node, Python `3.12+` | Go `1.26` (**0 dép. tierce**) + C17 (FLINT `3.6.0` / GMP `6.3.0` / MPFR `4.2.2` statiques) + C++20/CUDA `13.0` |
| **Style architectural** | Clean Architecture : **22 paquets**, **47 arêtes** verrouillées (`arch_test.go`) | **4 bases isolées** à 2 *seams* (bib + CLI manuelle), unifiées par contrat externe | Orchestrateur Go (**9 paquets**, **9 arêtes**, 3 feuilles pures) + workers natifs JSONL |
| **Algorithmes clés** | Takahashi 2 carrés (`fast`), Matrix Strassen-Winograd (`matrix`), `fft`, `gmp`, modulaire `-last-digits K`, `bigfft` récursif | `iterative`, `matrix` (3 carrés), `fast` (GMP en Go/Rust/Py ; **Lucas** en TS), `fibList` base $10^{18}$/$10^4$/`Decimal` | Takahashi 2 carrés sur `cpu-flint` (`flint_mpn_sqr`), `cuda-cufft` (FP64 R2C) et `cuda-ntt` (2×64 bits + radix-3 + CRT + CUB) |
| **Plage d'indices** | Mesuré jusqu'à **$N = 10^8$** (estimation RAM `~14,6 Go` à $10^9$) | Bornée par contrat : **$N \le 10^6$** (terme), **$N \le 10^4$** (`--list`) | Ciblée : **$10^8 \le n \le 2{,}227 \times 10^{11}$** (`cuda-ntt` mixte $3 \cdot 2^{30}$ sur GPU 96 Go) |
| **Sortie nominale** | Résumé binaire / métadonnées $O(1)$ (`-d`), décimal sur demande (`-c`/`-q`/`-o`), TUI | Décimal ASCII/LF exact sur `stdout`, `--time` sur `stderr` | Binaire canonique `"FIBC"` v1 (+ `--zstd`), preuve JSONL `< 2 Ko` ; `--export-dec` réservé à `cpu-flint` |
| **État vérifié dans le dépôt** | Porte `check.sh`/`check.ps1` verte, couverture **93,3 %** (`2026-12-04`), campagnes ABBA `v5.1.0` complètes | `npm run check` vert Windows 11 (`2026-11-07`) et Linux (`2026-10-14`), benchmarks Windows/Linux consignés | Porte Go `0 CU` verte (**90,2 %** Windows / **91,4 %** WSL) ; moteurs natifs prêts en code, audits `J0`–`J3` non encore exécutés |

---

### 3.2 Contexte d'affaires (*Business context*)

Le monorepo est un **laboratoire d'ingénierie logicielle et de calcul haute performance** (© 2026 André-Guy Bruneau, licence Apache 2.0) visant trois objectifs de valeur complémentaires :

- **Objectif 1 — Démontrer la maîtrise d'une architecture Go haute performance (`FibCPU/`)** : approcher la vitesse de `libgmp` en Go pur sans sacrifier la lisibilité, la testabilité ni le verrouillage architectural (Clean Architecture, PGO, gestion mémoire non-STW, TUI).
- **Objectif 2 — Comparer rigoureusement plusieurs écosystèmes sous contrat strict (`FibPolyglotte/`)** : évaluer les comportements, temps de réponse CLI et méthodes d'ingénierie (du PRD à la revue de code, tests différentiels et mutations) entre Go, Rust, TypeScript et Python sans code partagé.
- **Objectif 3 — Repousser l'échelle du calcul exact certifié sur matériel accéléré (`FibGPU/`)** : concevoir une chaîne hybride CPU AVX2 / GPU CUDA capable de viser $n > 10^8$ jusqu'à $2{,}227 \times 10^{11}$ tout en certifiant l'exactitude en `< 2 Ko` et en contrôlant strictement le coût cloud (`0 CU` par défaut).

**Exigences non fonctionnelles et contraintes structurantes** :

| Catégorie | Exigence / contrainte vérifiée |
|---|---|
| **Exactitude** | Refus de toute vérification tautologique dans les 3 approches : oracles indépendants (`generate-golden`, `b000045.txt` Binet, Binet intervalles + 8 défis premiers aléatoires + pont `FibCPU`). |
| **Isolation** | Chaque sous-projet conserve sa propre configuration (`go.mod`, `package.json`, `.gitignore`, `.gitattributes`) et reste exécutable indépendamment ; `FibCPU/` et `FibPolyglotte/` sont strictement en lecture seule depuis `FibGPU/` (`MonorepoIsolation`). |
| **Maîtrise des coûts cloud** | Toute commande locale et toute porte qualité par défaut consomment **`0 CU`** ; l'exécution Google Colab est strictement opt-in (`--target colab`) et encadrée par des plafonds budgétaires et `SessionGuard`. |
| **Qualité vérifiable** | Plancher bloquant de couverture à **`90,0 %`** sur les modules Go (`FibCPU` `93,3 %`, `FibGPU` `90,2 %` Win / `91,4 %` WSL) ; contrat CLI à l'octet près (`414` tests) dans `FibPolyglotte`. |
| **Conformité juridique** | Licence globale [`LICENSE`](../../LICENSE) Apache 2.0 ; conservation obligatoire de la notice BSD-3-Clause pour `bigfft` ([`NOTICE`](../../NOTICE), embarquée dans l'image Docker `FibCPU`). |

---

### 3.3 Vue conceptuelle de la solution (*Conceptual solution overview*)

Le monorepo est organisé en **trois silos autonomes** documentés ensemble sous `docs/architecture/`. L'unique dépendance inter-projets existante est le **pont oracle unidirectionnel et en lecture seule `FibGPU` → `FibCPU`**.

```mermaid
flowchart LR
    subgraph Root["Monorepo agbruneau/Fibonacci"]
        direction TB
        DOC["docs/architecture/ (SAD, 3 fiches, analyse, présentation HTML)"]

        subgraph A1["Approche 1 : FibCPU/ (FibCalc, v5.1.0)"]
            direction TB
            C1["cmd/fibcalc -> internal/app -> internal/orchestration"]
            C2["internal/cli + internal/tui (Bubble Tea, runtime/metrics)"]
            C3["internal/fibonacci (Takahashi, Matrix, FFT, GMP, modulaire)"]
            C4["internal/bigfft (Schönhage-Strassen récursif) + memory/"]
            C5["Oracle : 26 goldens (N <= 200 000) + gopter + 7 fuzzers"]
            C1 --> C2
            C1 --> C3
            C3 --> C4
            C3 -. "vérifié par" .-> C5
        end

        subgraph A2["Approche 2 : FibPolyglotte/ (Fib)"]
            direction TB
            P1["contracts/ (cli.test.ts 414 tests, bench.ts, differentiel.ts)"]
            P2["Oracle : b000045.txt (2 001 termes Binet, ORA-01..06)"]
            P3["4 implémentations isolées (Seam 1 bib + Seam 2 CLI) : Go, Rust, TS, Python"]
            P2 --> P1
            P1 --> P3
        end

        subgraph A3["Approche 3 : FibGPU/"]
            direction TB
            G1["Orchestrateur Go (0 dep tierce, 9 paquets / 9 arêtes)"]
            G2["internal/protocol (JSONL < 2 Ko : COMMIT -> CHALLENGE -> PROOF)"]
            G3["Feuilles pures : internal/fibc (FIBC v1) · oracle · colab (WSL)"]
            G4["Workers natifs : cpu-flint (FLINT 3.6.0 AVX2) · cuda-cufft · cuda-ntt"]
            G1 --> G2
            G1 --> G3
            G2 -. "JSONL local ou SSH Colab" .-> G4
        end
    end

    G3 -. "lecture seule : -last-digits 18, verify --parity (N <= 10^8)" .-> C1
    G3 -. "lecture seule : fibonacci_golden.json" .-> C5
```

**Principes conceptuels transverses** :
- **Séparation calcul / représentation / preuve** : plus $n$ augmente, plus la sérialisation décimale ($O(M(B)\log B)$) écrase le calcul binaire ($O(M(B))$). `FibPolyglotte` contourne ce coût jusqu'à $10^6$ par des représentations décimales dédiées, `FibCPU` le rend paresseux via des métadonnées en $O(1)$ (`FormatScientific128`), et `FibGPU` l'exclut du chemin nominal grâce au format binaire `"FIBC"` v1.
- **Vérification mécanique de l'architecture** : les frontières conceptuelles ne sont pas seulement documentaires — elles sont compilées et testées (`internal/arch_test.go` dans `FibCPU` et `FibGPU`, `internal/invariants_test.go` dans `FibGPU`, `HAR-6` et `70` gardes `PERF-*` dans `FibPolyglotte`).
- **Orientation par cas d'usage** : l'arbre et la matrice de choix complets figurent dans [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md) § 3.

---

### 3.4 Architecture détaillée de la solution (*Solution architecture*)

#### 3.4.1 Architecture de l'information (*Information architecture*)

Le domaine manipule un vocabulaire restreint mais strictement typé entre cinq classes d'artefacts d'information :

| Classe d'information | Contenu et sémantique | Propriétaire / source vérifiée |
|---|---|---|
| **Paramètres de calcul** | Indice $n \ge 0$, sélection d'algorithme ou de moteur (`fast`, `matrix`, `fft`, `gmp`, `all`, `cpu-flint`, `cuda-cufft`, `cuda-ntt`), bornes de contrat (`N ≤ 10^6` / `10^4` dans `FibPolyglotte`), seuils (`Parallel`, `FFT`, `Strassen`) et limites mémoire/CU. | `FibCPU/internal/config`, `FibPolyglotte/CONTEXT.md`, `FibGPU/internal/cli` |
| **Résultats et métadonnées** | Valeur décimale ASCII LF (`stdout`), résumé binaire + notation scientifique $O(1)$ (`FormatScientific128`), `bitlen`, `num_limbs`, `top18_digits`, `mod10e18`, `digitalRoot`, fichier binaire `"FIBC"` v1 (+ `.zst`) et empreinte SHA-256. | `FibCPU/internal/metrics`, `FibPolyglotte/contracts/`, `FibGPU/internal/fibc` |
| **Preuves et vérifications** | Échange JSONL `COMMIT` / `CHALLENGE` / `PROOF` (`16` résidus modulaires, `cassini_ok`, `doubling_ok`, `max_roe`), résultats comparatifs `--algo all`, sorties de recherche différentielle (`575` entrées). | `FibGPU/internal/protocol`, `FibPolyglotte/contracts/differentiel.ts`, `FibCPU/internal/orchestration` |
| **Oracles de référence** | Jeux de vérité indépendants générés hors des moteurs testés : `26` goldens itératifs (`N ≤ 200 000`), `2 001` termes Binet (`b000045.txt`), `6` vecteurs canoniques `.fibc`. | `FibCPU/cmd/generate-golden`, `FibPolyglotte/contracts/generer_oracle.py`, `FibGPU/contracts/vectors.json` |
| **Gouvernance & métrologie** | **20 ADR** (`15` `FibCPU`, `4` `FibPolyglotte`, `1` `FibGPU`), profils de calibration JSON v5, profil PGO `default.pgo`, campagnes `benchstat` ABBA et journaux d'audits (`HISTORY.md`, `exploration.md`, 4 `audit.md`). | `*/docs/adr/`, `FibCPU/docs/audits/`, `FibPolyglotte/docs/` |

#### 3.4.2 Architecture applicative (*Application architecture*)

Chaque approche adopte une topologie applicative proportionnée à son mandat :

- **Approche 1 — `FibCPU/` (monolithe modulaire en Clean Architecture)** — fiche complète : [`approche-1-fibcpu.md`](approche-1-fibcpu.md)
  - **22 paquets Go** (`21 532` LOC prod / `35 921` LOC tests) organisés en couches strictes `cmd/fibcalc` → `internal/app` → `internal/orchestration` → `internal/fibonacci` → `internal/bigfft`, avec **47 arêtes d'import internes exactes** verrouillées par liste blanche dans [`FibCPU/internal/arch_test.go`](../../FibCPU/internal/arch_test.go).
  - Moteurs derrière l'interface `Calculator` et le décorateur `FibCalculator` : `fast` (Takahashi 2 carrés, bascule FFT à `220 000` bits → $n = 633\,790$), `matrix` (Strassen-Winograd 6 produits / 3 carrés symétriques), `fft` (`FFTOnlyStrategy`), `gmp` (`-tags gmp` sur `ncw/gmp`), et mode modulaire `-last-digits K` à 3 paliers en mémoire $O(K)$.
  - Parallélisme à 3 niveaux (`errgroup`, sémaphore borné `GOMAXPROCS`, FFT récursive non bloquante), arène `CalculationArena` `10×` (5 slots `2×`), `GCController` non-STW (`runtime/metrics`) et interfaces CLI + TUI Bubble Tea.

- **Approche 2 — `FibPolyglotte/` (quatre applications isolées à 2 *seams*)** — fiche complète : [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md)
  - **Zéro code partagé** ([`ADR-0001`](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) entre **Go** (`394` LOC prod), **Rust** (`340` LOC prod), **TypeScript** (`270` LOC prod) et **Python** (`270` LOC prod) — soit `1 274` LOC prod contre `2 992` LOC de tests langage et `1 700` LOC dans `contracts/`.
  - Chaque langage sépare strictement **Seam 1** (bibliothèque pure sans borne : `iterative`, `matrix` 3 carrés, `fast`, `fibList`) et **Seam 2** (adaptateur CLI mince à analyse manuelle d'`argv`, [`ADR-0002`](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)).
  - Choix idiomatiques différenciés : **TypeScript** est seul à utiliser **Lucas** pour `fast` (1 produit + 1 carré) et `Int32Array` base $10^4$ ; **Python** applique un double seuil (`DECIMAL_FROM = 170 000` vers `Decimal`/`libmpdec` exact et `STR_FROM_BITS = 200 000`) ; **Go** et **Rust** optimisent `--list` en base $10^{18}$ avec tampons 64 Kio et zéro allocation inutile. Aucun parallélisme ni GMP ([`ADR-0004`](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md)).

- **Approche 3 — `FibGPU/` (orchestrateur Go zéro dépendance + workers natifs)** — fiche complète : [`approche-3-fibgpu.md`](approche-3-fibgpu.md)
  - Orchestrateur Go en bijection verrouillée : **9 paquets, 9 arêtes d'import internes, 3 feuilles pures** (`internal/fibc`, `internal/oracle`, `internal/colab`), 2 paquets `*_test.go`-only (`internal`, `contracts`), zéro cycle ([`FibGPU/internal/arch_test.go`](../../FibGPU/internal/arch_test.go)) et **9 invariants mécanisés** ([`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go)). Analyse CLI manuelle (`994` lignes dans `internal/cli/parse.go`) sur 4 sous-commandes (`run`, `verify`, `bench`, `colab`).
  - **3 moteurs natifs** derrière le même Fast Doubling de Takahashi : `cpu-flint` (C17 AVX2 sur `flint_mpn_sqr` 64 bits, contournant le mur 32 bits `mpz_t` à $1{,}9797 \times 10^{11}$), `cuda-cufft` (C++20/CUDA FP64 R2C + `SignedCarryOp` + CUB), et `cuda-ntt` (moteur GPU par défaut : 2 premiers 64 bits déterministes $p_1 = 2^{64}-2^{32}+1$ et $p_2 = 2^{64}-2^{34}+1$, NTT 4-step *in-place*, extension mixte radix-3 $3 \cdot 2^{30}$, CRT `uint128`, `CarryOp` tuilé CUB et staging hôte fixe `16 MiB`).

#### 3.4.3 Architecture des données (*Data architecture*)

Le monorepo est **sans base de données** : les données sont des flux de calcul en mémoire, des fichiers plats canoniques, des profils JSON locaux et des oracles versionnés en lecture seule.

- **Représentations arithmétiques** :
  - `FibCPU` : `math/big.Int` en mémoire + transformées dans `internal/bigfft` (FFT Schönhage-Strassen récursive au-delà de `1 800` mots) ; conversion décimale paresseuse (`FormatScientific128` en $O(1)$ ; `FormatDecimalFast` Newton-Barrett uniquement si `-c`/`-v`/`-q`/`-o`).
  - `FibPolyglotte` : `math/big` (Go), `num-bigint 0.5.1` (Rust), V8 `bigint` + `Int32Array` base $10^4$ (TS), CPython `int` + `Decimal`/`libmpdec` NTT (Python) ; sortie décimale ASCII LF systématique.
  - `FibGPU` : `mp_ptr`/`mp_size_t` 64 bits (`cpu-flint`), coefficients signés FP64 (`cuda-cufft`), mots 48 bits en double NTT 64 bits (`cuda-ntt`) ; la conversion décimale (`--export-dec` via `<flint/radix.h>`) est exclue du chemin nominal et réservée à `cpu-flint`.
- **Format binaire canonique `"FIBC"` v1** ([`FibGPU/internal/fibc/format.go`](../../FibGPU/internal/fibc/format.go)) : en-tête fixe de **24 octets petit-boutiste** (`"FIBC"`, `version = 1`, `n`, `bitlen`) suivi de $L = \lceil \text{bitlen}/64 \rceil$ limbs `uint64_le` canoniques (taille exacte $24 + 8L$ octets, zéro limb de poids fort nul, zéro octet parasite). Compression optionnelle `--zstd` (cadre RFC 8878 `28 B5 2F FD` + somme xxHash64 ; le SHA-256 porte toujours sur le flux `"FIBC"` v1 décompressé).
- **Oracles et vecteurs versionnés** :
  - [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) : 26 paires jusqu'à $N = 200\,000$.
  - [`FibPolyglotte/contracts/b000045.txt`](../../FibPolyglotte/contracts/b000045.txt) : 2 001 termes (`F(0)..F(2000)`, `429 382` octets, ASCII LF) auto-vérifiés (`ORA-01`–`ORA-06`).
  - [`FibGPU/contracts/vectors.json`](../../FibGPU/contracts/vectors.json) : 6 fichiers dorés `fib_{0,1,2,10,93,94}.fibc` couvrant la frontière 1 limb (`n=93`, 64 bits) → 2 limbs (`n=94`, 65 bits).
- **État persistant local et atomicité** : cache optionnel de calibration `~/.fibcalc_calibration.json` (`ProfileVersion == 5`, validé sur `NumCPU`, `GOARCH`, `WordSize`, `CPUHeuristicKey` et fraîcheur `168h`) côté `FibCPU` ; écriture et renommage atomique post-`PROOF` des exports `--export-bin` / `--export-dec` côté `FibGPU`.

#### 3.4.4 Architecture d'intégration (*Integration architecture*)

Quatre mécanismes d'intégration structurent les frontières internes et externes :

1. **Protocole JSONL *commit-then-challenge* (`FibGPU` orchestrateur ↔ worker natif)** : exactement 3 lignes JSONL bornées à `2 048` octets chacune (`DisallowUnknownFields()`), transportées sur `stdin`/`stdout` locaux ou sur SSH Colab : `COMMIT` (avant toute lecture `stdin`) → `CHALLENGE` (8 premiers aléatoires) → `PROOF` (16 résidus décimaux ASCII + `cassini_ok` + `doubling_ok`). Aucun transfert des gigaoctets de $F(n)$ pendant la certification ; le rapatriement d'un fichier exporté passe par streaming SSH brut `cat <tmp> </dev/null` suivi d'un `rm -f` distant sous `context.WithoutCancel`.
2. **Pont oracle en lecture seule (`FibGPU` → `FibCPU`)** : [`FibGPU/internal/oracle/fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go) invoque localement `../FibCPU/fibcalc(.exe)` par drapeaux nommés uniquement (`-n <N> -last-digits 18 -q -machine` pour le recoupement systématique `mod10e18`, et `-n <N> -algo fast -q -machine` pour `verify --parity` plafonné à $N \le 10^8$), désactivable par `--no-fibcpu`. `FibGPU/scripts/check-wsl.sh` lit également les 26 goldens de `FibCPU`.
3. **Contrats CLI et codes de sortie** :
   - `FibPolyglotte` verrouille la sortie `stdout`/`stderr`, l'encodage ASCII LF et les descripteurs fermés (`CLI-V04`) à l'octet près via `contracts/cli.test.ts` (`414` tests) et `contracts/lancement.ts`.
   - `FibGPU` expose des sorties ASCII LF ou JSON (`schema_version = 1`) vérifiées sur binaire compilé (`NoGoRunInContracts`, carte `FM-01`–`FM-28`).
   - **Divergence connue des codes de sortie** : seuls `0` (succès) et `3` (discordance / échec d'exactitude) sont communs aux trois approches ; `2` signifie *timeout* dans `FibCPU` mais *erreur d'usage* dans `FibPolyglotte` et `FibGPU`, et les signaux OS renvoient `130` dans `FibCPU` contre `5` dans `FibGPU`.
4. **Ponts d'outillage externe (`FibGPU`)** : délégation sans dépendance Go de la décompression `.fibc.zst` à `zstd -dc` (repli `fib_flint --decompress-zstd` uniquement sur `exec.ErrNotFound`), pont WSL vers `google-colab-cli 0.8.1`, et pont optionnel Windows natif `colab-mcp v1.0.1` (`ws://localhost`, audité par `fibgpu colab doctor --check-mcp`).

#### 3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)

| Approche | Cibles matérielles & OS vérifiés | Conteneurisation / isolation | Dimensionnement mémoire & repères vérifiés |
|---|---|---|---|
| **`FibCPU/`** | Windows, Linux, macOS, WSL (Go pur `1.26.1+` ; `-tags gmp` avec CGO + `libgmp-dev` ; `-tags purego` hors `go:linkname` ; 32 bits non testé en CI ; WASI exclu). | [`Dockerfile`](../../FibCPU/Dockerfile) 2 étapes : `golang:1.26-bookworm` → `gcr.io/distroless/base-debian12` épinglés par **digest d'index OCI multi-arch** ; [`.devcontainer`](../../FibCPU/.devcontainer/devcontainer.json) Go `1.26` + `libgmp-dev`. | **`v5.1.0` Linux 2 vCPUs Xeon 2,30 GHz** : `FastDoubling` `5,885 ms` (1M), `58,99 ms` (10M, `1,13×` de `libgmp`), `881,2 ms` (100M, `FFTBased` `825,7 ms`) ; CLI PGO nu `0,882 s` / `203,4 Mio` RSS à $10^8$ vs export décimal `16,54–18,88 s` / `1,53 Gio` RSS ; estimation RAM `~14,6 Go` à $10^9$. *(Relevé historique distinct `v5.0.0` Win 11 24 fils : `193,2 ms` à $10^8$.)* |
| **`FibPolyglotte/`** | Windows 11 (`2026-11-07`) et Linux (`2026-10-14`) : Go `1.26+`, Rust stable éd. `2024` (override GNU sous Windows sans MSVC), Node `^22.18` / `>=24.2`, Python `3.12+`. | Exécution locale par processus compilés/interprétés (`.build/fib.exe`, `rust/target/release`, `.build/ts/cli.js`, `python -I -S`). | **Win 11 processus complet (`--runs 15`, démarrage + décimal)** à $F(10^6)$ : Go `21,8 ms`, Rust `29,1 ms`, Py `38,1 ms` (vs `288 ms` sans `Decimal`), TS `59,7 ms`. **Linux `--time 1000000`** : Go `5,7 ms`, Rust `8,1 ms`, TS `8,6 ms`, Py `31,6 ms`. |
| **`FibGPU/`** | Orchestrateur Go : Windows 11 PS 5.1, Linux, WSL (`0 CU`). Moteurs natifs : Linux x86-64 AVX2 (`-march=haswell -mavx2 -mfma`), GPU NVIDIA fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90` (CUDA `13.0`, `--cudart static`). Cloud : Google Colab opt-in via WSL (`TPU` exclus). | Binaire autonome Go + binaires natifs `build/fib_flint` (lié statiquement `-fPIC` à GMP `6.3.0`, MPFR `4.2.2`, FLINT `3.6.0`) et `build/fib_cuda`. | Gardes : $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$ (`cpu-flint`), VRAM $\min(92\%, \text{libre} - 1\text{ GiB})$ (`cuda-cufft`), staging hôte fixe `16 MiB` (`cuda-ntt`). **Capacité ciblée non encore mesurée** : $n \le 1{,}4847 \times 10^{11}$ ($2^{31}$) et $n \le 2{,}227 \times 10^{11}$ ($3 \cdot 2^{30}$, `~80,76 Go` VRAM sur `G4` 96 Go). **Aucune latence native publiée** (`J0`–`J3` à exécuter). |

> **Précaution méthodologique** : les repères ci-dessus proviennent d'hôtes et de protocoles différents (micro-benchmarks Go Linux 2 vCPUs vs processus complet Windows 11 vs capacité de conception non mesurée) et ne doivent jamais être lus comme un classement direct sur machine identique.

#### 3.4.6 Architecture de sécurité (*Security architecture*)

Bien que le dépôt soit un ensemble d'outils CLI locaux sans serveur exposé ni données personnelles, plusieurs contrôles de sécurité, d'intégrité et de chaîne d'approvisionnement sont explicitement architecturés et vérifiés :

- **Modèle de menace et intégrité cryptographique (`FibGPU`)** :
  - Le protocole *commit-then-challenge* vise la détection des **fautes accidentelles** (calcul, arrondi FP64, retenue, mémoire, transport) avec $P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ à $n = 10^{10}$ et `0` sur tout bit isolé. Il **ne protège pas contre un worker malveillant (byzantin)** : la vérification indépendante d'un fichier exporté requiert `fibgpu verify` (qui re-lit le fichier localement).
  - Les 8 premiers de `CHALLENGE` sont tirés par rejet via `crypto/rand` dans $[2^{62}, 2^{63})$ hors 36 `ForbiddenPrimes` (2 premiers CUDA NTT, $2^{61}-1$, 33 premiers FLINT `fft_small`), et re-vérifiés côté worker par Miller–Rabin déterministe à 7 bases (Sinclair 2011).
  - Intégrité des artefacts : empreinte SHA-256 sur le flux `"FIBC"` v1 décompressé, somme xxHash64 sur `--zstd`, écriture et renommage atomiques exclusivement après validation complète de `PROOF`.
- **Chaîne d'approvisionnement et réduction de surface** :
  - **Zéro dépendance Go tierce** verrouillé mécaniquement dans `FibGPU` (`ZeroThirdPartyDeps`) ; `0` dépendance runtime en Go/TS/Python dans `FibPolyglotte`.
  - Analyse de vulnérabilités `govulncheck@v1.7.0` (`0` vulnérabilité atteignable) et `golangci-lint@v2.15.0` (`0` finding/issue) dans les portes `FibCPU` et `FibGPU`, avec versions d'outils épinglées dans `scripts/tools.env` (et vérifiées par SHA-256 dans `FibGPU`).
  - Conteneur `FibCPU` exécuté en **non-privilégié** (`USER nonroot:nonroot`) sur `distroless/base-debian12` avec bases épinglées par **digest OCI multi-arch** (`SEC-04`). Limite documentée honnêtement dans [`FibCPU/Dockerfile`](../../FibCPU/Dockerfile) : aucun Dependabot/Renovate ne rafraîchit ce digest, et `apt-get install make` dans l'étape `builder` empêche de revendiquer un build reproductible au bit près.
- **Sûreté d'exécution et isolation ressources** :
  - `FibCPU` : protection contre les OOM par `--memory-limit` (`EstimateMemoryUsage`) et plancher `GOMEMLIMIT` non destructif ; utilisation de `go:linkname` (6 routines `math/big`) mitigée par le repli `-tags purego` ; séparation stricte des paniques dans `bigfft` ([`ADR-0002`](../../FibCPU/docs/adr/0002-recover-strategy.md)).
  - `FibGPU` : `DisallowUnknownFields()` et plafond `2 048` octets par ligne JSONL ; gardes `maxROE < 0,40`, `maxAbsVal < 2^52`, `perfRatio <= 8` (`cuda-cufft`) ; garde `V_ram <= 0,90 MemAvailable` (`cpu-flint`).
- **Authentification cloud et protection contre les fuites (`FibGPU` Colab)** :
  - Authentification `--auth=adc` limitée aux **4 scopes exacts** (`openid`, `cloud-platform`, `userinfo.email`, `colaboratory`), évitant les blocages D-Bus/keyring d'`oauth2`.
  - Clé SSH `ed25519` obligatoire (`X-Colab-Ssh-Pubkey` rejette `ssh-rsa`).
  - `fibgpu colab doctor --check-mcp` audite la configuration locale `colab-mcp` sans exposer de secrets, et `colab stop-all` exige `--yes` hors TTY.

---

### 3.5 Livraison et déploiement de la solution (*Solution delivery*)

Chaque sous-projet possède sa propre chaîne de build et ses propres portes qualité locales (aucun outil de build partagé à la racine) :

| Sous-projet | Build & artefacts livrés | Portes qualité locales vérifiées | Couverture / indicateurs |
|---|---|---|---|
| **`FibCPU/`** | `go build -o fibcalc ./cmd/fibcalc`, `make build-pgo` (`-trimpath -pgo=auto` + `default.pgo`), `make build-gmp` (`-tags gmp`), image Docker `distroless`. | [`scripts/check.sh`](../../FibCPU/scripts/check.sh) (7 étapes dont `3b` GMP si `gmp.h` présent), [`scripts/check.ps1`](../../FibCPU/scripts/check.ps1) (PS7, `-race` auto si CGO+gcc/clang). | **93,3 %** (`2026-12-04`, plancher `90,0 %`), `140` `*_test.go`, `26` goldens, `4` propriétés `gopter`, `7` fuzzers, `0` finding `golangci-lint`, `0` CVE `govulncheck`. |
| **`FibPolyglotte/`** | Compilation transparente via `contracts/lancement.ts` (`.build/fib.exe`, `rust/target/release/fib`, `.build/ts/cli.js`, Python `-I -S`). | `npm run check` (`check:go`, `check:rust`, `check:ts`, `check:py`), `npm run contract`, `npm run differentiel`, `npm run bench`. | **414 tests** de contrat (`4 × 99` CLI + `6` ORA + `12` HAR), **70 gardes `PERF`**, `57/64` mutants tués, `0` erreur de calcul sur l'audit 8 dimensions ; vert Win 11 et Linux. |
| **`FibGPU/`** | `go build -trimpath -o build/fibgpu ./cmd/fibgpu` ; moteurs natifs via `scripts/build-flint-wsl.sh` (statique depuis sources) et `scripts/build-cuda-wsl.sh` (ou `--remote-build` Colab). | [`scripts/check.ps1`](../../FibGPU/scripts/check.ps1) (PS 5.1, `0 CU`), [`scripts/check.sh`](../../FibGPU/scripts/check.sh) (`0 CU`), [`scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh) (`0 CU`), [`scripts/check-colab-smoke.sh`](../../FibGPU/scripts/check-colab-smoke.sh) (opt-in `~0,002–0,005 CU`). | **90,2 %** Windows / **91,4 %** WSL Go 1.27 (plancher `90,0 %`), `9` paquets/`9` arêtes, `9` invariants, `6` vecteurs `.fibc`, `0` issue `golangci-lint`, `0` CVE `govulncheck`. |

**Écarts de livraison identifiés** :
1. **Absence de CI GitHub Actions à la racine** : [`FibCPU/.github/workflows/ci.yml`](../../FibCPU/.github/workflows/ci.yml) ne s'exécute pas dans `agbruneau/Fibonacci` (GitHub ne lit que `.github/` à la racine) ; les trois sous-projets s'appuient actuellement sur leurs portes locales.
2. **Jalons natifs `FibGPU` (`J0`–`J3`) restant à exécuter** : les moteurs `cpu-flint`, `cuda-cufft` et `cuda-ntt` sont implémentés en code, mais leurs compilations sur cible et campagnes d'audits (`docs/audits/j0..j3-*.md`, `ADR-0002`, `ADR-0003`) restent à produire après provisionnement de `m4`/`libzstd-dev`/FLINT `3.6.0`/CUDA `13.0` et exécution opt-in sur Colab.

---

### 3.6 Gestion opérationnelle et cycle de vie (*Solution management*)

- **Gouvernance des décisions architecturales (20 ADR)** :
  - `FibCPU/` : **15 ADR** (`0001`–`0015`) traçant notamment l'abandon du `DynamicThresholdManager`, la stratégie `recover()`, le refcount GC, la liste blanche d'imports et les 8 décisions de la campagne `v5.1.0` (`ADR-0015`), adossés aux campagnes ABBA archivées dans [`FibCPU/docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md).
  - `FibPolyglotte/` : **4 ADR** (`0001`–`0004`, dont `0003` remplacée par `0004`), glossaire normatif [`CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), journal [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md) et section § 7 d'errata vérifiés dans les quatre `audit.md`.
  - `FibGPU/` : **1 ADR** ([`0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md), `D1`–`D13`, statut *Proposed*) et invariants `IA-R1`–`IA-R5`, appelé à être complété par `ADR-0002` et `ADR-0003` après les campagnes terrain.
- **Observabilité, réglage et diagnostic en exploitation** :
  - **`FibCPU`** : TUI Bubble Tea et `GCController` alimentés par `runtime/metrics` (sans pause STW `ReadMemStats`, garanti par garde AST) ; calibration automatique à 3 paliers (`--auto-calibrate`, fraîcheur `168h`) et régénération PGO via `make pgo-profile` (`−3,02 %` géomoyen CLI mesuré).
  - **`FibPolyglotte`** : banc 8 scénarios + protocole A/B apparié alterné en nombre pair (`--contre REF`) et boucle différentielle isolée (`575` entrées, 4 dimensions) pour détecter les régressions de quelques millisecondes ou d'écart au contrat.
  - **`FibGPU`** : diagnostic complet `fibgpu colab doctor [--json] [--check-mcp]` (7 contrôles), `SessionGuard` (`sync.Once` + `context.WithoutCancel` 30 s) garantissant l'arrêt des VM Colab même sur `SIGINT`/`SIGTERM`/timeout (`15m` par défaut), `colab stop-all` anti-orphelins `[?]`, et plafonds CU par jalon (`0,50 / 5,00 / 12,00 / 7,50 CU`, alerte `25,00`, arrêt dur `30,00`).
- **Gestion de la dette et du cycle de vie du monorepo** :
  - *Historique et issues distribués* : les commits antérieurs (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), étiquettes `v3.0.0`–`v5.0.0`, `PRD.md` et issues `agbruneau/Fib#…` demeurent dans leurs dépôts d'origine.
  - *Coûts de maintenance assumés* : duplication ×4 et entretien des `70` gardes `PERF-*` dans `FibPolyglotte` (plus absence de linter Python dans `check:py`), suivi manuel du digest Docker et de `go:linkname` dans `FibCPU`, maintenance de l'analyseur CLI manuel (`994` lignes) et de la compilation statique FLINT `3.6.0` dans `FibGPU`.
  - *Pistes d'évolution prioritaires* : ajout d'un workflow CI GitHub Actions à la racine filtré par chemin (`0 CU`), exécution des jalons `J0`–`J3` de `FibGPU` avec comparaison directe `cpu-flint` vs `FibCPU` à $N = 10^8$, et pont optionnel `"FIBC"` v1 dans `FibCPU` (détails dans [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md) § 2).

---

### 3.7 Annexes (*Appendix*)

#### A. Index du dossier d'architecture globale

| Document | Rôle et contenu |
|---|---|
| **[SAD global](README.md)** *(ce fichier)* | Document d'architecture de solution condensé structuré selon le chapitre 17 (*Solutions Architect's Handbook*, 4e éd.). |
| **[SAD exhaustif (Markdown)](SAD-architecture-detaillee.md)** | Version complète et autonome de l'architecture détaillée (sections 1 à 3.7, inventaires des paquets/arêtes, protocoles, mesures par hôte, sécurité et registre des 20 ADR). |
| **[SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf)** | Édition imprimable A4 vectorielle générée depuis `SAD-architecture-detaillee.md` via [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs) (page de garde, 6 diagrammes SVG, pagination). |
| **[Approche 1 — FibCalc (`FibCPU/`)](approche-1-fibcpu.md)** | Clean Architecture 22 paquets / 47 arêtes, algorithmes (`fast`, `matrix`, `fft`, `gmp`, modulaire), `bigfft` Schönhage-Strassen, arène mémoire / `GCController` / calibration / PGO, mesures `v5.1.0` et limites. |
| **[Approche 2 — Fib (`FibPolyglotte/`)](approche-2-fibpolyglotte.md)** | Contrat CLI à l'octet près, oracle Binet (`b000045.txt`), harnais `contracts/` (`414` tests, différentiel, banc A/B), conception comparée Go / Rust / TypeScript / Python, `70` gardes `PERF`, mesures et limites. |
| **[Approche 3 — FibGPU (`FibGPU/`)](approche-3-fibgpu.md)** | Orchestrateur Go zéro dépendance (9 paquets / 9 arêtes, 9 invariants), moteurs natifs (`cpu-flint`, `cuda-cufft`, `cuda-ntt`), format `"FIBC"` v1, protocole *commit-then-challenge* `< 2 Ko`, topologie locale (`0 CU`) / Colab opt-in et limites. |
| **[Analyse comparative et guide de décision](analyse-comparative-et-decision.md)** | Comparaison transversale sur 6 axes, convergences et divergences, synergies existantes et potentielles, matrice et arbre de décision. |
| **[Présentation interactive (HTML)](presentation.html)** | Deck autonome en 12 diapositives (thème Black Dark, 6 diagrammes SVG, notes d'orateur et sélecteur de décision), ouvrable localement sans dépendance externe. |

#### B. Conventions de lecture et glossaire concis

- **Langue & portée** : français canadien (termes techniques, commandes et identifiants en anglais). Ce dossier racine couvre l'ensemble du monorepo ; `FibCPU/` conserve son propre dossier interne sous [`FibCPU/docs/architecture/README.md`](../../FibCPU/docs/architecture/README.md).
- **Glossaire** :
  - **SAD** (*Solution Architecture Document*) : document de référence couvrant les vues métier, conceptuelle, applicative, données, intégration, infrastructure, sécurité, livraison et exploitation.
  - **ADR** (*Architecture Decision Record*) : enregistrement immuable et daté d'une décision architecturale et de ses compromis.
  - **FIBC v1** : format binaire canonique de `FibGPU` (en-tête 24 o LE + limbs `uint64_le`, compressable en `--zstd`).
  - **NTT / CRT / ROE** : *Number Theoretic Transform* (transformée modulaire exacte), *Chinese Remainder Theorem* (reconstruction exacte depuis $p_1, p_2$), *Round-Off Error* (erreur d'arrondi maximale FP64 surveillée `< 0,40` dans `cuda-cufft`).
  - **PGO** (*Profile-Guided Optimization*) : optimisation du compilateur Go guidée par profil CPU réel (`cmd/fibcalc/default.pgo`).
  - **CU** (*Compute Unit*) : unité de facturation Google Colab (`0 CU` sur toute la chaîne locale).
  - ***Seam*** : frontière minimale entre la bibliothèque pure de calcul et l'adaptateur CLI dans `FibPolyglotte`.

#### C. Registre des sources internes de référence

- **Racine du monorepo** : [`README.md`](../../README.md), [`LICENSE`](../../LICENSE), [`NOTICE`](../../NOTICE)
- **`FibCPU/` (FibCalc)** : [`FibCPU/README.md`](../../FibCPU/README.md), [`FibCPU/docs/ARCH.md`](../../FibCPU/docs/ARCH.md), [`FibCPU/docs/architecture/README.md`](../../FibCPU/docs/architecture/README.md), [`FibCPU/docs/architecture/system-context.md`](../../FibCPU/docs/architecture/system-context.md), [`FibCPU/docs/architecture/dependency-graph.md`](../../FibCPU/docs/architecture/dependency-graph.md), [`FibCPU/docs/PERFORMANCE.md`](../../FibCPU/docs/PERFORMANCE.md), [`FibCPU/docs/TESTING.md`](../../FibCPU/docs/TESTING.md), [`FibCPU/docs/CALIBRATION.md`](../../FibCPU/docs/CALIBRATION.md), [`FibCPU/docs/PORTABILITY.md`](../../FibCPU/docs/PORTABILITY.md), [`FibCPU/docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md), [`FibCPU/docs/adr/`](../../FibCPU/docs/adr/), [`FibCPU/internal/arch_test.go`](../../FibCPU/internal/arch_test.go), [`FibCPU/Dockerfile`](../../FibCPU/Dockerfile), [`FibCPU/.devcontainer/devcontainer.json`](../../FibCPU/.devcontainer/devcontainer.json)
- **`FibPolyglotte/` (Fib)** : [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md), [`FibPolyglotte/CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), [`FibPolyglotte/package.json`](../../FibPolyglotte/package.json), [`FibPolyglotte/contracts/README.md`](../../FibPolyglotte/contracts/README.md), [`FibPolyglotte/contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts), [`FibPolyglotte/contracts/differentiel.ts`](../../FibPolyglotte/contracts/differentiel.ts), [`FibPolyglotte/contracts/bench.ts`](../../FibPolyglotte/contracts/bench.ts), [`FibPolyglotte/docs/cas-de-test.md`](../../FibPolyglotte/docs/cas-de-test.md), [`FibPolyglotte/docs/exploration.md`](../../FibPolyglotte/docs/exploration.md), [`FibPolyglotte/docs/adr/`](../../FibPolyglotte/docs/adr/)
- **`FibGPU/`** : [`FibGPU/README.md`](../../FibGPU/README.md), [`FibGPU/CONTEXT.md`](../../FibGPU/CONTEXT.md), [`FibGPU/go.mod`](../../FibGPU/go.mod), [`FibGPU/Makefile`](../../FibGPU/Makefile), [`FibGPU/docs/adr/0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md), [`FibGPU/docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md), [`FibGPU/contracts/feature_map.md`](../../FibGPU/contracts/feature_map.md), [`FibGPU/contracts/vectors.json`](../../FibGPU/contracts/vectors.json), [`FibGPU/internal/arch_test.go`](../../FibGPU/internal/arch_test.go), [`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go)

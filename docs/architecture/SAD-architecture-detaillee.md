# Document d'architecture de solution (SAD) exhaustif — Monorepo `agbruneau/Fibonacci`

> **Dossier d'architecture globale (SAD)** · [SAD condensé](README.md) · **SAD exhaustif (ici)** · [SAD exhaustif (PDF)](SAD-architecture-detaillee.pdf) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html)

*Structuré selon le chapitre 17 (« Solution Architecture Document ») du **Solutions Architect's Handbook** (4e édition) et consolidant l'architecture détaillée des trois laboratoires du monorepo [`agbruneau/Fibonacci`](../../README.md) (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`). Une version imprimable et vectorielle est disponible dans [`SAD-architecture-detaillee.pdf`](SAD-architecture-detaillee.pdf) (générée par [`scripts/build-sad-pdf.mjs`](scripts/build-sad-pdf.mjs)).*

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
      - [Approche 1 — FibCalc (`FibCPU/`, `v5.1.0`)](#approche-1--fibcalc-fibcpu-v510)
      - [Approche 2 — Fib (`FibPolyglotte/`)](#approche-2--fib-fibpolyglotte)
      - [Approche 3 — FibGPU (`FibGPU/`)](#approche-3--fibgpu-fibgpu)
    - [3.4.3 Architecture des données (*Data architecture*)](#343-architecture-des-données-data-architecture)
    - [3.4.4 Architecture d'intégration (*Integration architecture*)](#344-architecture-dintégration-integration-architecture)
    - [3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)](#345-architecture-dinfrastructure-infrastructure-architecture)
    - [3.4.6 Architecture de sécurité (*Security architecture*)](#346-architecture-de-sécurité-security-architecture)
  - [3.5 Livraison et déploiement de la solution (*Solution delivery*)](#35-livraison-et-déploiement-de-la-solution-solution-delivery)
  - [3.6 Gestion opérationnelle et cycle de vie (*Solution management*)](#36-gestion-opérationnelle-et-cycle-de-vie-solution-management)
  - [3.7 Annexes (*Appendix*)](#37-annexes-appendix)
    - [Annexe A — Synthèse comparative transversale et synergies](#annexe-a--synthèse-comparative-transversale-et-synergies)
    - [Annexe B — Guide et matrice de décision opérationnels](#annexe-b--guide-et-matrice-de-décision-opérationnels)
    - [Annexe C — Registre complet des 20 ADR](#annexe-c--registre-complet-des-20-adr)
    - [Annexe D — Glossaire technique et registre complet des sources internes](#annexe-d--glossaire-technique-et-registre-complet-des-sources-internes)

---

## 1. Objectif du SAD (*Purpose of the SAD*)

Ce document d'architecture de solution (**SAD**) constitue la référence technique exhaustive du monorepo [`agbruneau/Fibonacci`](../../README.md). Structuré selon le chapitre 17 (*Solution Architecture Document*) du *Solutions Architect's Handbook* (4e édition), il consolide, complète et articule les décisions d'architecture des trois laboratoires coexistant dans le dépôt : [`FibCPU/`](../../FibCPU/README.md) (**FibCalc**, `v5.1.0`), [`FibPolyglotte/`](../../FibPolyglotte/README.md) (**Fib**) et [`FibGPU/`](../../FibGPU/README.md).

### Mandat et objectifs opérationnels

Le SAD poursuit quatre objectifs concrets :

1. **Aligner la vision sur les trois approches** : expliciter pourquoi le dépôt maintient trois laboratoires autonomes autour d'un même problème canonique — le calcul exact du $n$-ième nombre de Fibonacci $F(n)$ — plutôt qu'une base de code fusionnée, et délimiter exactement le périmètre de valeur de chacun.
2. **Verrouiller les frontières et invariants du monorepo** : spécifier l'isolation stricte des trois sous-projets, l'unique pont autorisé en lecture seule (`FibGPU` → `FibCPU`) ainsi que les gardes automatisées qui rendent ces frontières exécutables à chaque porte qualité.
3. **Fonder chaque décision sur des faits vérifiables** : rattacher chaque choix de conception aux fichiers sources, aux **20 ADR** (*Architecture Decision Records*) du dépôt et aux campagnes de mesures archivées, sans extrapolation ni chiffre inventé.
4. **Fournir un référentiel de gouvernance et d'orientation** : servir de point d'entrée normalisé pour les revues d'architecture, les audits qualité, l'intégration de contributions et le choix de l'approche appropriée selon le cas d'usage.

### Portée et positionnement documentaire

Ce document couvre l'ensemble du monorepo [`agbruneau/Fibonacci`](../../README.md) dans son état vérifié sur disque. Il coexiste avec deux niveaux documentaires complémentaires qu'il ne remplace pas :

| Niveau documentaire | Artefacts du dossier `docs/architecture/` | Rôle spécifique |
|---|---|---|
| **Synthèse de navigation** | [SAD condensé (`README.md`)](README.md) | Vue rapide et point d'entrée de lecture du dossier d'architecture globale. |
| **SAD exhaustif (ce document)** | `SAD-architecture-detaillee.md` *(ce fichier)* et [sa version PDF éditoriale](SAD-architecture-detaillee.pdf) | Spécification complète des 8 vues du chapitre 17, incluant l'inventaire des paquets, arêtes, moteurs, protocoles, mesures, sécurité et registre des 20 ADR. |
| **Fiches d'approches & analyse** | [Approche 1 — FibCPU](approche-1-fibcpu.md), [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md), [Approche 3 — FibGPU](approche-3-fibgpu.md), [Analyse comparative et décision](analyse-comparative-et-decision.md) | Fiches autonomes consultables par sous-projet et guide comparatif transversal. |
| **Support de présentation** | [Présentation interactive (`presentation.html`)](presentation.html) | Deck autonome hors ligne en 12 diapositives (6 diagrammes SVG vectoriels, notes d'orateur, sélecteur de décision). |
| **Documentation interne de sous-projet** | [`FibCPU/docs/architecture/README.md`](../../FibCPU/docs/architecture/README.md), [`FibPolyglotte/CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), [`FibGPU/CONTEXT.md`](../../FibGPU/CONTEXT.md) | Spécifications opérationnelles propres à chaque laboratoire. |

### Auditoires cibles

- **Propriétaire et architecte de solution** : arbitrage entre les trois approches, suivi des invariants du monorepo, gouvernance des 20 ADR et priorisation de la feuille de route.
- **Développeurs (Go, Rust, TypeScript, Python, C17, C++20/CUDA)** : compréhension précise des couches, arêtes autorisées, *seams*, interfaces, contrats et conventions de test avant toute modification.
- **Ingénieurs performance et calcul scientifique** : analyse des compromis algorithmiques (Takahashi, Strassen-Winograd, Lucas, Schönhage-Strassen, FLINT `mpn`, `cuFFT` FP64, NTT 2×64 bits + CRT), mémoire/GC et mur de la conversion décimale.
- **Opérateurs, responsables sécurité et maîtrise des coûts cloud** : déploiement local vs conteneur `distroless` vs Google Colab opt-in (`0 CU` par défaut), modèle de menace, chaîne d'approvisionnement et garde-fous anti-orphelins.
- **Auditeurs qualité et QA** : traçabilité des exigences, des oracles non tautologiques, des portes qualité locales et des limites documentées.

### Critères de lecture factuelle (mesuré vs capacité de conception)

Tout au long de ce SAD, deux règles de lecture s'appliquent sans exception :

1. **Séparation stricte entre *mesuré* et *capacité de conception*** :
   - Sont qualifiés de **vérifiés et mesurés** les résultats appuyés sur des artefacts consignés dans le dépôt : micro-benchmarks ABBA et mesures CLI PGO `FibCPU v5.1.0` (`2026-12-04`, Linux 2 vCPUs), relevé historique distinct `FibCPU v5.0.0` (`2026-09-23`, Windows 11 24 fils), bancs Windows 11 (`2026-11-07`) et Linux (`2026-10-14`) de `FibPolyglotte`, et porte Go `0 CU` de `FibGPU` (`90,2 %` Windows / `91,4 %` WSL).
   - Relèvent de la **capacité de conception (non encore mesurée sur cible)** les performances et plafonds des moteurs natifs de `FibGPU` (`cpu-flint`, `cuda-cufft`, `cuda-ntt`, notamment $n \le 2{,}227 \times 10^{11}$ sur GPU 96 Go) : leur code source, leurs tests unitaires et leurs `static_assert` sont présents dans le dépôt, les rapports formels `docs/audits/j0..j3-*.md`, `ADR-0002`/`0003` et la plage `100B..2,227 × 10^11` sur `G4`/`H100` restent non mesurés (voir aussi le complément d'audit local/Colab du `2026-12-08` pour `1M..10B` détaillé en [§ 3.4.5](#345-architecture-dinfrastructure-infrastructure-architecture)).
2. **Interdiction de classement inter-hôtes** : les mesures issues d'hôtes, de systèmes d'exploitation ou de protocoles différents (micro-benchmark Go en mémoire vs temps total de processus CLI incluant démarrage et conversion décimale vs calcul pur `--time`) caractérisent le régime propre de chaque approche et ne doivent jamais être lues comme un classement direct à machine identique.

---

## 2. Vues architecturales du SAD (*Views of the SAD*)

Conformément au chapitre 17 du *Solutions Architect's Handbook*, l'architecture du monorepo est projetée selon **huit vues complémentaires** (la vue 7 regroupant les deux sous-vues indissociables d'infrastructure et de sécurité). Chaque vue isole les préoccupations d'un groupe de parties prenantes et renvoie vers les artefacts faisant autorité dans le dépôt.

| # | Vue architecturale | Parties prenantes principales | Préoccupations et décisions couvertes | Section SAD | Artefacts sources de référence dans le dépôt |
|---|---|---|---|---|---|
| **V1** | **Contextuelle & métier** (*Business & Overview*) | Commanditaire, architecte de solution, nouveaux contributeurs | Raison d'être du problème canonique $F(n)$, objectifs de valeur des 3 laboratoires, exigences fonctionnelles, NFR (exactitude, isolation, `0 CU`, couverture `>= 90 %`, licences). | § 3.1, § 3.2 | [`README.md`](../../README.md), [`LICENSE`](../../LICENSE), [`NOTICE`](../../NOTICE), [`docs/architecture/README.md`](README.md) |
| **V2** | **Conceptuelle** (*Conceptual*) | Architecte de solution, réviseurs d'architecture | Découpage en 3 silos autonomes, invariant `MonorepoIsolation`, pont oracle unidirectionnel `FibGPU` → `FibCPU`, principes transverses et divergences structurantes. | § 3.3 | [Analyse comparative](analyse-comparative-et-decision.md), [`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go), [`FibGPU/docs/adr/0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md) |
| **V3** | **Information** (*Information*) | Architecte, développeurs, auditeurs | Taxonomie des 5 classes d'information (paramètres, résultats/métadonnées, preuves, oracles indépendants, gouvernance ADR/métrologie) et cycle de vie bout-en-bout. | § 3.4.1 | [`FibCPU/internal/metrics/`](../../FibCPU/internal/metrics/), [`FibPolyglotte/CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), [`FibGPU/internal/protocol/`](../../FibGPU/internal/protocol/) |
| **V4** | **Applicative** (*Application*) | Développeurs Go, Rust, TS, Python, C17, C++20/CUDA | Couches Clean Architecture `FibCPU` (22 paquets / 47 arêtes, moteurs, `bigfft`, arène, GC, TUI), 4 bases isolées à 2 *seams* `FibPolyglotte`, orchestrateur Go `FibGPU` (9 paquets / 9 arêtes) et 3 moteurs natifs. | § 3.4.2 | [Approche 1](approche-1-fibcpu.md), [Approche 2](approche-2-fibpolyglotte.md), [Approche 3](approche-3-fibgpu.md), [`FibCPU/internal/arch_test.go`](../../FibCPU/internal/arch_test.go), [`FibGPU/internal/arch_test.go`](../../FibGPU/internal/arch_test.go) |
| **V5** | **Données** (*Data*) | Ingénieurs performance et calcul scientifique | Représentations grands entiers, coût de la conversion base 2 → base 10, format binaire `"FIBC"` v1 (+ `--zstd`), jeux d'oracles versionnés, profil JSON v5 et atomicité sur disque. | § 3.4.3 | [`FibGPU/internal/fibc/format.go`](../../FibGPU/internal/fibc/format.go), [`FibCPU/docs/CALIBRATION.md`](../../FibCPU/docs/CALIBRATION.md), [`FibPolyglotte/contracts/b000045.txt`](../../FibPolyglotte/contracts/b000045.txt), [`FibGPU/contracts/vectors.json`](../../FibGPU/contracts/vectors.json) |
| **V6** | **Intégration** (*Integration*) | Architecte, ingénieurs CLI et protocoles | Protocole JSONL *commit-then-challenge* `< 2 Ko`, contrats CLI (`414` tests `FibPolyglotte`, carte `FM-01`–`FM-28` `FibGPU`), divergence des codes de sortie, pont `FibGPU` → `FibCPU` et ponts `zstd`/WSL/`colab-mcp`. | § 3.4.4 | [`FibGPU/internal/protocol/messages.go`](../../FibGPU/internal/protocol/messages.go), [`FibGPU/internal/oracle/fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go), [`FibPolyglotte/contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts), [`FibGPU/contracts/feature_map.md`](../../FibGPU/contracts/feature_map.md) |
| **V7** | **Infrastructure & sécurité** (*Infrastructure & Security*) | Opérateurs, responsables sécurité et budgets cloud | **Infrastructure (§ 3.4.5)** : cibles OS/CPU/GPU, conteneur `distroless`, WSL AVX2, CUDA fatbinary, Colab opt-in, dimensionnement RAM/VRAM et repères vérifiés. **Sécurité (§ 3.4.6)** : modèle de menace, primalité/crypto, chaîne d'approvisionnement, `nonroot`, `go:linkname`/`purego`, ADC 4 scopes et `ed25519`. | § 3.4.5, § 3.4.6 | [`FibCPU/Dockerfile`](../../FibCPU/Dockerfile), [`FibCPU/docs/PERFORMANCE.md`](../../FibCPU/docs/PERFORMANCE.md), [`FibCPU/docs/PORTABILITY.md`](../../FibCPU/docs/PORTABILITY.md), [`FibGPU/docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md) |
| **V8** | **Livraison & exploitation** (*Delivery & Management*) | Mainteneurs, QA, responsables qualité | Chaînes de build, portes qualité locales (`check.sh`/`check.ps1`, `npm run check`, `check-wsl.sh`), lacune CI racine, jalons `J0`–`J3`, gouvernance des 20 ADR, observabilité non-STW, `SessionGuard` et cycle de vie de la dette. | § 3.5, § 3.6 | [`FibCPU/scripts/check.sh`](../../FibCPU/scripts/check.sh), [`FibPolyglotte/package.json`](../../FibPolyglotte/package.json), [`FibGPU/scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh), [`FibCPU/docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md) |

---

## 3. Structure du SAD (*Structure of the SAD*)

### 3.1 Vue d'ensemble de la solution (*Solution overview*)

#### Thèse autour du problème canonique $F(n)$

Le monorepo [`agbruneau/Fibonacci`](../../README.md) réunit trois laboratoires d'ingénierie logicielle autour d'un problème volontairement minimal — **calculer exactement le $n$-ième terme de la suite de Fibonacci $F(n)$** — parce que ce problème concentre quatre propriétés discriminantes rares dans un seul cas d'essai :

1. **Exactitude vérifiable sans ambiguïté** : chaque bit de $F(n)$ est mathématiquement unique et contrôlable indépendamment du moteur de calcul par des tables oracles (itération indépendante, formule de Binet haute précision) ou par des identités algébriques exactes (récurrence $F_n = F_{n-1} + F_{n-2}$, doublement $F_{2n} = F_n(2F_{n+1}-F_n)$, identité de Cassini $F_{n-1}F_{n+1} - F_n^2 = (-1)^n$, périodes de Pisano, divisibilité $F_m \mid F_{km}$ et $\gcd(F_m, F_n) = F_{\gcd(m,n)}$).
2. **Pluralité algorithmique mesurable** : une spécification triviale met en compétition des familles de complexité radicalement différentes — $O(n)$ itératif, $O(\log n)$ opérations grands entiers (Fast Doubling de Takahashi/GMP à 2 carrés par bit, exponentiation matricielle symétrique et Strassen-Winograd, identités de Lucas) et multiplication asymptotique (Karatsuba, FFT Schönhage-Strassen dans l'anneau de Fermat $O(n \log n \log \log n)$, `cuFFT` FP64 R2C, NTT modulaire 2×64 bits avec CRT).
3. **Croissance linéaire de la charge en taille binaire** : la longueur binaire $B(n) = \lceil \log_2 F(n) \rceil \approx n \log_2 \varphi \approx 0{,}69424 \cdot n$ bits (et $\approx 0{,}20899 \cdot n$ chiffres décimaux) fait apparaître quatre régimes d'ingénierie successifs à mesure que $n$ grandit :
   - **$n \le 10^5$** ($\le 20\,899$ chiffres) : le calcul passe sous la milliseconde ; le **temps de démarrage du runtime et du processus CLI** domine (`~5–7 ms` en Go/Rust, `~15 ms` en Python `-I -S`, `~36 ms` en Node).
   - **$10^5 < n \le 10^7$** ($20\,899$ à $2\,089\,877$ chiffres) : **l'arithmétique grands entiers, la gestion mémoire/GC et la conversion décimale** prennent le dessus. En Python, éviter la conversion quadratique via `Decimal`/`libmpdec` divise le temps de processus par `7,5×` à $10^6$ (`288 ms` → `38,1 ms`) ; en Go pur, `bigfft` et l'arène mémoire ramènent `FibCPU` à `1,13×` de `libgmp` à $10^7$.
   - **$n = 10^8$** ($20\,898\,764$ chiffres, `~8,68 Mo` en binaire) : le **mur de la conversion décimale** ($O(M(B)\log B)$) écrase le calcul binaire ($O(M(B))$). Sur `FibCPU v5.1.0` (Linux 2 vCPUs), le calcul binaire nu prend `0,882 s` (`203,4 Mio` RSS) tandis que l'export décimal complet coûte `16,54–18,88 s` (`~1,53 Gio` RSS), soit **19× à 21× plus cher**.
   - **$n > 10^8$** (jusqu'à $2{,}227 \times 10^{11}$, soit `~19,3 Go` par entier binaire) : la **bande passante CPU, la capacité RAM/VRAM et le mur 32 bits `mpz_t`** ($1{,}9797 \times 10^{11}$) imposent une arithmétique 64 bits dédiée (`flint_mpn_sqr` AVX2), le calcul 100 % VRAM sur GPU (`cuda-ntt` avec extension mixte $3 \cdot 2^{30}$), un format binaire canonique (`"FIBC"` v1) et une preuve découplée de la taille de $F(n)$ (`< 2 Ko`).
4. **Visibilité immédiate des compromis d'architecture** : parce que la logique métier se résume à une récurrence mathématique pure, tout surcoût introduit par une couche logicielle, un parseur d'arguments, un moteur de sérialisation, un cycle GC ou une dépendance externe devient immédiatement isolable et mesurable.

#### Séparation volontaire des trois laboratoires

Le monorepo refuse délibérément de fusionner ses trois sous-projets en un outil unique :

- Unir `FibPolyglotte/` avec un noyau partagé Go ou C détruirait son mandat expérimental ([`ADR-0001`](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) : trois langages ne seraient plus que des adaptateurs FFI, rendant la comparaison différentielle et l'évaluation des écosystèmes sans objet.
- Intégrer des moteurs C17/FLINT/CUDA et des passerelles Colab directement dans `FibCPU/` casserait son identité de binaire Go pur autonome, sa simplicité de déploiement (`go build` sans chaîne native) et son graphe Clean Architecture verrouillé à 47 arêtes.
- Imposer la pile TUI, la calibration et les dépendances Go de `FibCPU/` dans l'orchestrateur de `FibGPU/` violerait l'invariant `ZeroThirdPartyDeps` et alourdirait la chaîne d'orchestration distante.

La coexistence en silos autonomes dans un dépôt unique procure en revanche une documentation transversale cohérente, le transfert explicite de motifs d'ingénierie vérifiés et un pont oracle indépendant en lecture seule.

#### Tableau synoptique exhaustif des trois approches

| Critère | Approche 1 — `FibCPU/` (FibCalc) | Approche 2 — `FibPolyglotte/` (Fib) | Approche 3 — `FibGPU/` |
|---|---|---|---|
| **Origine & version** | Issu de `agbruneau/FiboGo@6b51364` + évolutions monorepo (**`v5.1.0`**, `2026-12-04`) | Issu de `agbruneau/FiboPolyGlotte@18877d5` (ex-`agbruneau/Fib`) | Natif au monorepo `agbruneau/Fibonacci` |
| **Licence** | Apache 2.0 (`internal/bigfft` sous BSD-3-Clause, [`FibCPU/NOTICE`](../../FibCPU/NOTICE)) | Apache 2.0 ([`LICENSE`](../../LICENSE)) | Apache 2.0 ([`LICENSE`](../../LICENSE)) |
| **Langages & dépendances** | Go `1.26.1+` ; dépendances ciblées (Bubble Tea, `gopsutil/v4`, `gopter`, `ncw/gmp` sous `-tags gmp`) | Go `1.26+` (0 dép.), Rust éd. `2024` (`num-bigint 0.5.1` + 3 transitives), TS `7.0.2`/Node (0 runtime), Python `3.12+` (0 dép.) | Go `1.26` (**0 dép. tierce**, sans `go.sum`) + C17 (FLINT `3.6.0`/GMP `6.3.0`/MPFR `4.2.2` statiques, `libzstd`) + C++20/CUDA `13.0` |
| **Style architectural** | Monolithe modulaire Clean Architecture : **22 paquets Go**, **47 arêtes** verrouillées | **4 bases isolées** à **2 *seams*** (bibliothèque sans borne + CLI mince), **0 code partagé** | Orchestrateur Go (**9 paquets**, **9 arêtes**, **3 feuilles pures**, **9 invariants**) + workers natifs JSONL |
| **Volume de code vérifié** | `21 532` LOC prod / `35 921` LOC tests (`140` fichiers `*_test.go`) | `1 274` LOC prod (`394` Go, `340` Rust, `270` TS, `270` Py) / `2 992` LOC tests + `1 700` LOC `contracts/` | Orchestrateur Go (`994` lignes dans `internal/cli/parse.go`) + sources complètes C17 (`cpu-flint`) et C++20/CUDA (`cuda`) |
| **Algorithmes clés** | Takahashi 2 carrés (`fast`), Matrix Strassen-Winograd (`matrix`), `fft`, `gmp`, modulaire `-last-digits K` (3 paliers), `bigfft` récursif | `iterative`, `matrix` (symétrique 3 carrés), `fast` (GMP en Go/Rust/Py ; **Lucas** en TS), `fibList` base $10^{18}$/$10^4$/`Decimal` | Fast Doubling de Takahashi 2 carrés sur `cpu-flint` (`flint_mpn_sqr`), `cuda-cufft` (FP64 R2C) et `cuda-ntt` (2×64 bits + radix-3 + CRT + CUB) |
| **Plage d'indices** | Mesuré jusqu'à **$N = 10^8$** (estimation `~14,6 Go` RAM à $10^9$) | Bornée par contrat CLI : **$N \le 10^6$** (terme), **$N \le 10^4$** (`--list`) | Ciblée : **$10^8 \le n \le 2{,}227 \times 10^{11}$** (`cuda-ntt` $3 \cdot 2^{30}$ sur GPU 96 Go) |
| **Sortie nominale** | Résumé binaire / métadonnées $O(1)$ (`-d`), décimal sur demande (`-c`/`-v`/`-q`/`-o`), TUI Bubble Tea | Décimal ASCII LF exact sur `stdout`, `--time` sur `stderr` | Binaire canonique `"FIBC"` v1 (+ `--zstd`), preuve JSONL `< 2 Ko` ; `--export-dec` réservé à `cpu-flint` |
| **Gouvernance ADR** | **15 ADR** (`0001`–`0015`) + historique ABBA (`HISTORY.md`) | **4 ADR** (`0001`–`0004`, `0003` remplacée par `0004`) + `exploration.md` + 4 `audit.md` | **1 ADR** (`0001-architecture.md` `D1`–`D13`, *Proposed*) + invariants `IA-R1`–`IA-R5` |
| **État vérifié dans le dépôt** | Porte `check.sh`/`check.ps1` verte, couverture **93,3 %** (`2026-12-04`), campagnes ABBA `v5.1.0` complètes | `npm run check` vert Windows 11 (`2026-11-07`) et Linux (`2026-10-14`), `414` tests contrat, `70` `PERF`, benchmarks consignés | Porte Go `0 CU` verte (**90,2 %** Win / **91,4 %** WSL dans les fiches ; **90,4 %** / **90,9 %** au `2026-12-08` avec banc `1M..10B`) ; plage `100B..2,227×10¹¹` et jalons formels `J0`–`J3` à finaliser |

---

### 3.2 Contexte d'affaires (*Business context*)

Le monorepo `agbruneau/Fibonacci` (© 2026 André-Guy Bruneau, licence Apache 2.0) est un **laboratoire d'ingénierie logicielle et de calcul haute performance** dont la valeur repose sur la complémentarité de ses trois mandats d'expérimentation.

#### Objectifs de valeur par laboratoire

1. **Objectif 1 — Maîtrise d'une architecture Go haute performance (`FibCPU/`)** : démontrer qu'une implémentation en Go pur, structurée en Clean Architecture et vérifiée mécaniquement, peut approcher la vitesse de `libgmp` (C/assembleur — `1,13×` à $F(10^7)$ sur 2 vCPUs) tout en offrant une ergonomie riche (TUI non-STW, auto-calibration, PGO, validation croisée `--algo all`, mode modulaire `-last-digits K`).
2. **Objectif 2 — Évaluation comparative et méthodologique multi-langages (`FibPolyglotte/`)** : comparer de manière reproductible Go, Rust, TypeScript et Python sous un contrat comportemental strict à l'octet près sans code partagé, et éprouver une méthode d'ingénierie agentique complète (du PRD aux tests de mutation, à la recherche différentielle et aux revues de code documentées dans [`FibPolyglotte/docs/exploration.md`](../../FibPolyglotte/docs/exploration.md)).
3. **Objectif 3 — Passage à l'échelle certifié sur matériel accéléré (`FibGPU/`)** : concevoir une architecture hybride CPU AVX2 / GPU CUDA capable de viser $10^8 \le n \le 2{,}227 \times 10^{11}$ avec certification cryptographiquement probabiliste en `< 2 Ko`, format binaire canonique sans goulot décimal et maîtrise stricte du budget cloud Google Colab (`0 CU` par défaut).

#### Parties prenantes détaillées

| Partie prenante | Attentes principales | Critères d'acceptation vérifiables |
|---|---|---|
| **Propriétaire / commanditaire** | Démonstration technique crédible, zéro chiffre inventé, coûts cloud maîtrisés, documentation de niveau professionnel. | Distinction systématique mesuré vs capacité ; `0 CU` sur toute la chaîne par défaut ; 20 ADR traçables. |
| **Architecte de solution** | Découplage durable des 3 silos, absence de dérive des graphes d'imports, réutilisation disciplinée des motifs. | `TestArchitectureLayering` vert (`47` arêtes `FibCPU`, `9` arêtes `FibGPU`) ; `MonorepoIsolation` vert ; `HAR-6` vert. |
| **Développeurs & contributeurs** | Frontières lisibles, portes locales reproductibles avant commit, feedback rapide et déterministe. | `scripts/check.sh`/`check.ps1`, `npm run check`, `make check` exécutables localement avec outils épinglés (`scripts/tools.env`). |
| **Ingénieurs performance & calcul** | Méthodologie de mesure rigoureuse, identification claire des goulots (démarrage, FFT, GC, base 10, VRAM). | Artefacts `benchstat` ABBA (`FibCPU`), banc 8 scénarios + A/B apparié en nombre pair (`FibPolyglotte`), gardes `maxROE`/RAM/VRAM (`FibGPU`). |
| **Opérateurs & sécurité** | Exécution reproductible et sécurisée (local, Docker, WSL, Colab), aucune fuite de secrets ni de VM orphelines. | `USER nonroot:nonroot` + digests OCI (`FibCPU`), `0` CVE `govulncheck`, `SessionGuard` + `colab doctor --check-mcp` (`FibGPU`). |

#### Exigences fonctionnelles par approche

- **`FibCPU/` (FibCalc)** :
  - Calcul exact de $F(n)$ via quatre calculateurs (`fast`, `matrix`, `fft`, `gmp` sous `-tags gmp`) et validation croisée concurrente (`-algo all`).
  - Calcul modulaire en mémoire $O(K)$ des $K$ derniers chiffres décimaux (`-last-digits K`).
  - Sortie modulaire selon l'usage : résumé binaire par défaut, métadonnées $O(1)$ (`-d`), valeur décimale complète (`-c`, `-v`, `-q`), export fichier atomique dédupliqué (`-o`), mode machine (`-machine`), tableau de bord interactif (`-tui`), complétion shell (`bash`, `zsh`, `fish`, `powershell`), et calibration (`--calibrate`, `--auto-calibrate`).
  - Protection anti-OOM amont (`--memory-limit`), annulation propre (`SIGINT`/`SIGTERM`, `--timeout`) et journalisation diagnostique optionnelle (`--log-level`).
- **`FibPolyglotte/` (Fib)** :
  - Quatre implémentations indépendantes (Go, Rust, TypeScript, Python) exposant exactement la même grammaire CLI : calcul d'un terme (`fib [--algo iterative|matrix|fast|all] [--time] N`, $N \le 10^6$), génération de la suite (`fib --list [--time] N`, $N \le 10^4$) et aide (`fib --help` / `-h`).
  - Séparation stricte en deux *seams* : bibliothèque pure sans borne supérieure (Seam 1) et adaptateur CLI portant les bornes et la validation (Seam 2).
  - Sortie décimale ASCII LF exacte à l'octet près sur `stdout`, chronométrage ou erreur sur `stderr`, résistance à `stderr` fermé au lancement (`CLI-V04`).
- **`FibGPU/`** :
  - Quatre sous-commandes CLI (`run`, `verify`, `bench`, `colab`) pilotant trois moteurs natifs (`cpu-flint`, `cuda-cufft`, `cuda-ntt`) en local (`--target local`) ou sur Google Colab (`--target colab`).
  - Certification systématique *commit-then-challenge* (`< 2 Ko`) et recoupement optionnel local contre `FibCPU` (`mod10e18` et `verify --parity` pour $N \le 10^8$).
  - Export binaire canonique `"FIBC"` v1 (`--export-bin`), compression optionnelle `--zstd`, export décimal dédié (`--export-dec` sur `cpu-flint`), campagnes de benchmarks sur session chaude (`bench`) et diagnostic/nettoyage Colab (`colab doctor`, `colab stop-all`).

#### Attributs de qualité et exigences non fonctionnelles (NFR)

| Attribut de qualité (NFR) | Exigence mesurable ou règle architecturale | Mécanisme de vérification dans le dépôt |
|---|---|---|
| **Exactitude non tautologique** | Aucun moteur ne peut être validé par lui-même ; vérification indépendante requise à toute échelle. | `FibCPU` : `26` goldens itératifs (`cmd/generate-golden`) + `4` propriétés `gopter` + `7` fuzzers. `FibPolyglotte` : `2 001` termes Binet (`b000045.txt`, `ORA-01..06`) + Pisano/divisibilité/Cassini. `FibGPU` : Binet intervalles + `8` défis premiers aléatoires hors `36 ForbiddenPrimes` ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ à $10^{10}$, `0` sur bit isolé) + pont `FibCPU`. |
| **Performance & passage à l'échelle** | Optimiser le goulot dominant de chaque régime sans dégrader la lisibilité ni la sûreté. | `FibCPU` : `−50,49 %` géomoyen baseline `v5.1.0`, `1,13×` de `libgmp` à $10^7$, `gc_cycles=0` jusqu'à $10^8$. `FibPolyglotte` : `70` gardes `PERF-*`, A/B apparié en nombre pair. `FibGPU` : architecture 64 bits `mpn` et `cuda-ntt` `3·2^30` (`J0`–`J3` à mesurer). |
| **Isolation du monorepo** | Autonomie complète des 3 dossiers ; `FibCPU/` et `FibPolyglotte/` strictement en lecture seule depuis `FibGPU/`. | Fichiers de config séparés (`go.mod`, `package.json`, `.gitignore`, `.gitattributes`) ; test `MonorepoIsolation` dans [`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go). |
| **Maîtrise des coûts cloud** | `0 CU` pour toute commande locale et toute porte qualité par défaut ; Colab strictement opt-in. | `--target local` par défaut ; rejet pré-vol code `2` à `0 CU` ; `SessionGuard` (`sync.Once` + `WithoutCancel` 30 s) ; plafonds `0,50 / 5,00 / 12,00 / 7,50 CU`, alerte `25,00`, arrêt dur `30,00`. |
| **Portabilité** | Exécution multi-OS de l'outillage Go/polyglotte ; cibles matérielles explicitement bornées pour le natif. | `FibCPU` : Windows/Linux/macOS/WSL + `-tags purego` hors `go:linkname` (32 bits non testé CI, WASI exclu). `FibPolyglotte` : Windows 11 + Linux. `FibGPU` : orchestrateur PS 5.1/Linux/WSL ; natifs Linux x86-64 AVX2 et NVIDIA `sm_75..sm_120` ; TPU exclus. |
| **Qualité & couverture** | Plancher bloquant de couverture **`>= 90,0 %`** sur les modules Go ; contrat CLI à l'octet près. | `FibCPU` : **93,3 %** (`2026-12-04`), `0` finding `golangci-lint`, `0` CVE. `FibGPU` : **90,2 %** Win / **91,4 %** WSL, `0` issue, `0` CVE. `FibPolyglotte` : `414` tests contrat, `57/64` mutants tués, `0` erreur de calcul. |
| **Conformité juridique** | Respect intégral de la licence Apache 2.0 et attribution du code tiers dérivé (`bigfft`). | [`LICENSE`](../../LICENSE) Apache 2.0 ; [`NOTICE`](../../NOTICE) et [`FibCPU/NOTICE`](../../FibCPU/NOTICE) conservant la notice **BSD-3-Clause** de `remyoudompheng/bigfft`, embarquée dans l'image Docker `FibCPU`. |

---

### 3.3 Vue conceptuelle de la solution (*Conceptual solution overview*)

Le monorepo est structuré en **trois silos autonomes** chapeautés par une documentation d'architecture commune (`docs/architecture/`). Aucune bibliothèque partagée, aucun outil de build racine et aucune dépendance de compilation ne lient les trois sous-projets entre eux. L'**unique dépendance inter-projets** existante est le pont oracle unidirectionnel et en lecture seule de `FibGPU` vers `FibCPU`.

<!-- SVG:monorepo-map -->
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

#### Invariant d'isolation (`MonorepoIsolation`) et pont oracle autorisé

L'isolation des trois laboratoires est garantie à la fois par structure et par test automatisé :

- **Autonomie de configuration** : chaque sous-projet possède son propre espace de gestion de dépendances et d'environnement (`FibCPU/go.mod`, `FibPolyglotte/package.json` + `go/go.mod` + `rust/Cargo.toml`, `FibGPU/go.mod`, ainsi que leurs propres `.gitignore`, `.gitattributes`, `Makefile` et scripts de vérification). Les modules Go `FibCPU` et `FibGPU` utilisent deux chemins de module distincts sous `github.com/agbruneau/Fibonacci/` sans aucune directive `replace` ni fichier `go.work` les couplant.
- **Garde mécanique `MonorepoIsolation`** : dans [`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go), le test vérifie à chaque exécution que `git status --porcelain -- ../FibCPU ../FibPolyglotte` est strictement vide. `FibGPU/scripts/check-wsl.sh` réitère ce contrôle après l'exécution des tests d'intégration WSL.
- **Unique pont autorisé (`FibGPU` → `FibCPU`, lecture seule)** :
  1. [`FibGPU/internal/oracle/fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go) résout localement `../FibCPU/fibcalc` (ou `.exe`, surclassable par `--fibcpu-bin` et désactivable par `--no-fibcpu`) et l'invoque uniquement par processus séparé et drapeaux nommés : `-n <N> -last-digits 18 -q -machine` pour le recoupement systématique `mod10e18`, et `-n <N> -algo fast -q -machine` pour `verify --parity` (parité SHA-256 complète plafonnée à $N \le 10^8$).
  2. [`FibGPU/scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh) lit en lecture seule les 26 paires de référence de [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) pour valider le moteur `cpu-flint`.

#### Principes architecturaux transverses

Cinq principes structurants se retrouvent dans tout le monorepo, bien qu'instanciés différemment dans chaque laboratoire :

1. **Séparation calcul / représentation / preuve** : plus $n$ croît, plus la sérialisation décimale ($O(M(B)\log B)$) domine le calcul binaire ($O(M(B))$). `FibPolyglotte` contourne ce coût jusqu'à $10^6$ par des représentations directement décimales (`Decimal` en Python, limbes base $10^{18}$/$10^4$ pour `--list`), `FibCPU` le rend paresseux via des métadonnées en $O(1)$ (`FormatScientific128`), et `FibGPU` l'exclut totalement du chemin nominal grâce au format binaire `"FIBC"` v1 et à la preuve modulaire `< 2 Ko`.
2. **Vérification mécanique de l'architecture** : les frontières conceptuelles sont compilées et exécutées en test plutôt que laissées en prose — bijection d'imports [`FibCPU/internal/arch_test.go`](../../FibCPU/internal/arch_test.go) (`47` arêtes) et [`FibGPU/internal/arch_test.go`](../../FibGPU/internal/arch_test.go) (`9` arêtes), `9` invariants de dépôt dans [`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go), isolation `HAR-6` et `70` gardes `PERF-*` dans `FibPolyglotte`.
3. **Refus de la vérification tautologique** : aucun algorithme ne se vérifie par lui-même ; chaque approche dispose d'au moins un oracle généré par une méthode mathématique indépendante (boucle itérative `generate-golden`, formule de Binet à 600 chiffres `generer_oracle.py`, Binet par intervalles + défis premiers aléatoires + pont `FibCPU`).
4. **Discipline probante et traçabilité ADR** : chaque décision structurante ou piste abandonnée est enregistrée dans un ADR (`20` ADR au total) et, pour la performance, appuyée par des protocoles statistiques reproductibles (`benchstat` ABBA dans `FibCPU`, A/B apparié en nombre pair dans `FibPolyglotte`).
5. **Sobriété des dépendances et des ressources** : dépendance runtime nulle ou minimale, gestion explicite de la mémoire et des coûts (`GCController` non-STW et `--memory-limit` dans `FibCPU`, `ZeroThirdPartyDeps` et `SessionGuard` `0 CU` dans `FibGPU`).

#### Synthèse des divergences structurantes

| Axe de divergence | `FibCPU/` | `FibPolyglotte/` | `FibGPU/` |
|---|---|---|---|
| **Modèle de découplage** | Couches Clean Architecture dans un seul binaire Go | Quatre bases de code indépendantes unifiées par contrat externe | Orchestrateur Go découplé de workers natifs par JSONL sur pipe / SSH |
| **Parallélisme** | 3 niveaux adaptatifs en mémoire partagée | Volontairement exclu ([`ADR-0004`](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md)) | Multithread CPU AVX2 (`T <= 8`, bascule `T = 7`) + parallélisme massif GPU VRAM |
| **Conversion base 10** | Paresseuse (`FormatScientific128` $O(1)$ ; `FormatDecimalFast` sur demande) | Systématique et dans le chemin critique (`stdout` décimal) | Exclue du chemin nominal ; `--export-dec` réservé à `cpu-flint` |
| **Codes de sortie CLI** | `0`, `1`, `2` (timeout), `3` (mismatch), `4` (config/RAM), `130` (signal) | `0`, `2` (usage), `3` (mismatch) | `0`, `2` (usage `0 CU`), `3` (vérif/format), `4` (infra/RAM/VRAM), `5` (timeout/signal) |
| **Maturité des mesures** | Complète et archivée (`v5.1.0`, `2026-12-04`) | Complète et archivée (Win 11 & Linux) | Porte Go vérifiée (`0 CU`) + complément local/Colab `1M..10B` (`2026-12-08`) ; `G4`/`H100` (`100B..2,227×10¹¹`) et jalons formels `J0`–`J3` en suspens |

---

### 3.4 Architecture détaillée de la solution (*Solution architecture*)

#### 3.4.1 Architecture de l'information (*Information architecture*)

Le domaine ne manipule aucune donnée personnelle ni état transactionnel métier ; il repose sur un vocabulaire restreint et strictement typé réparti en **cinq classes d'information**.

| Classe d'information | Entités et sémantique | Représentations & formats | Propriétaires vérifiés dans le dépôt |
|---|---|---|---|
| **1. Paramètres de calcul et d'exécution** | Indice $n \ge 0$, sélection d'algorithme ou de moteur (`fast`, `matrix`, `fft`, `gmp`, `all`, `iterative`, `cpu-flint`, `cuda-cufft`, `cuda-ntt`, `auto`), bornes de contrat ($N \le 10^6$ / $10^4$), seuils (`ParallelThreshold`, `FFTThreshold`, `StrassenThreshold`), options d'export, budget RAM/VRAM, cible d'exécution (`local`/`colab`) et plafonds CU. | Flags CLI, variables d'environnement (`FIBCALC_*`), profil JSON v5, structures Go/Rust/TS/Python typées, drapeaux d'invocation worker. | [`FibCPU/internal/config/`](../../FibCPU/internal/config/), [`FibPolyglotte/CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), [`FibGPU/internal/cli/parse.go`](../../FibGPU/internal/cli/parse.go) |
| **2. Résultats de calcul et métadonnées** | Valeur exacte $F(n)$ (binaire ou décimale), suite $F(0)\dots F(n)$, résidu modulaire $F(n) \bmod 10^K$, `bitlen`, `num_limbs`, `top18_digits`, `mod10e18`, `digitalRoot`, notation scientifique $O(1)$ (`FormatScientific128`), durée de calcul (`--time`, `compute_ms`), empreinte SHA-256 et flux compressé `--zstd`. | `math/big.Int`, `BigUint`, `bigint`, `int`/`Decimal`, ASCII LF sur `stdout`, fichier binaire canonique `"FIBC"` v1 (`.fibc` / `.fibc.zst`), JSON (`schema_version = 1`). | [`FibCPU/internal/metrics/`](../../FibCPU/internal/metrics/), [`FibPolyglotte/contracts/`](../../FibPolyglotte/contracts/), [`FibGPU/internal/fibc/`](../../FibGPU/internal/fibc/) |
| **3. Preuves et artefacts de vérification** | Échange JSONL `COMMIT` / `CHALLENGE` / `PROOF` (`8` premiers aléatoires, `16` résidus décimaux ASCII, `cassini_ok`, `doubling_ok`, `max_roe`, `verify_ms`), tables comparatives `--algo all`, sorties différentielles groupées (`575` entrées, 4 dimensions), rapports `gopter`, fuzzing et mutations (`57/64`). | Flux JSONL borné à `2 048` octets/ligne, codes de sortie (`0`, `3`), journaux de test et rapports d'audit. | [`FibGPU/internal/protocol/`](../../FibGPU/internal/protocol/), [`FibPolyglotte/contracts/differentiel.ts`](../../FibPolyglotte/contracts/differentiel.ts), [`FibCPU/internal/orchestration/`](../../FibCPU/internal/orchestration/) |
| **4. Oracles indépendants et vecteurs dorés** | Jeux de vérité immuables générés hors des moteurs testés : `26` goldens `FibCPU` ($N \le 200\,000$), `2 001` termes Binet `FibPolyglotte` (`F(0)..F(2000)`, `429 382` octets), `6` vecteurs canoniques `.fibc` (`0, 1, 2, 10, 93, 94`) et table des `36 ForbiddenPrimes`. | JSON (`fibonacci_golden.json`, `vectors.json`), b-file OEIS ASCII LF (`b000045.txt`), fichiers binaires `.fibc` versionnés. | [`FibCPU/cmd/generate-golden/`](../../FibCPU/cmd/generate-golden/), [`FibPolyglotte/contracts/generer_oracle.py`](../../FibPolyglotte/contracts/generer_oracle.py), [`FibGPU/contracts/vectors.json`](../../FibGPU/contracts/vectors.json) |
| **5. Gouvernance, métrologie et profils** | **20 ADR** (`15` `FibCPU`, `4` `FibPolyglotte`, `1` `FibGPU`), cache local de calibration v5 (`~/.fibcalc_calibration.json`), profil PGO (`cmd/fibcalc/default.pgo`), campagnes `benchstat` ABBA, bancs 8 scénarios / A/B appariés, journaux d'exploration et d'audits (`HISTORY.md`, `exploration.md`, 4 `audit.md`, `feature_map.md`). | Markdown versionné, JSON local v5, profil `pprof` binaire, sorties `benchstat` texte. | [`FibCPU/docs/adr/`](../../FibCPU/docs/adr/), [`FibCPU/docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md), [`FibPolyglotte/docs/`](../../FibPolyglotte/docs/), [`FibGPU/docs/adr/0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md) |

##### Cycle de vie de l'information par approche

1. **Dans `FibCPU/`** :
   - *Ingestion & résolution* : fusion des paramètres selon la cascade `CLI > FIBCALC_* > profil JSON v5 > heuristiques matérielles > constantes` (`internal/config`), puis contrôle préventif du budget mémoire (`EstimateMemoryUsage`).
   - *Transformation en mémoire* : calcul exact dans une arène contiguë pré-allouée (`CalculationArena` `10×`) et transformées `bigfft` recyclées par `sync.Pool` et `BumpAllocator` ; télémétrie de progression filtrée à `1 %` et métriques `runtime/metrics` échantillonnées sans pause STW.
   - *Validation & présentation* : si `-algo all`, comparaison exacte `big.Int.Cmp` entre calculateurs ; extraction du résultat hors de l'arène (`ReleaseStateWithResult`) ; restitution par défaut en résumé binaire ou métadonnées $O(1)$ (`FormatScientific128`), et matérialisation décimale (`FormatDecimalFast`) uniquement à la demande (`-c`/`-v`/`-q`/`-o`, dédupliquée vers `-o`).
   - *Persistance & recyclage* : seuls le profil de calibration JSON v5 (TTL `168h`), l'export explicite `-o` et les profils `pprof` touchent le disque ; les états de calcul retournent au `stateCache` GC-immune (`<= 4M` mots).
2. **Dans `FibPolyglotte/`** :
   - *Ingestion* : analyse manuelle d'`argv` (`Seam 2`), validation stricte des chiffres ASCII (`^[0-9]+$`) et des bornes de contrat ($N \le 10^6$ ou $N \le 10^4$).
   - *Transformation* : délégation pure à `Seam 1` (grands entiers binaires ou représentation décimale directe selon l'algorithme, `--list` ou les seuils Python `170 000` / `200 000` bits).
   - *Validation & restitution* : sous `--algo all`, comparaison exacte des trois résultats (`fast`, `iterative`, `matrix`) ; écriture tamponnée en ASCII LF sur `stdout` (`stderr` réservé à `--time` ou à l'erreur `fib: …\n`).
   - *Éphémérité* : aucune persistance d'état applicatif entre deux exécutions (les artefacts `.build/` et `.build/revisions/<sha>` relèvent exclusivement du harnais de compilation et du banc A/B).
3. **Dans `FibGPU/`** :
   - *Ingestion & pré-vol (`0 CU`)* : analyse manuelle des 4 sous-commandes (`internal/cli/parse.go`), résolution `--engine auto`, validations statiques sur moteur effectif et contrôles pré-vol (ratio FP64, budget RAM/VRAM, `colab doctor`).
   - *Calcul & engagement* : le worker natif calcule $(F(n), F(n-1))$ en RAM AVX2 ou en VRAM GPU, puis calcule directement sur ces tampons (sans récurrence séparée) `sha256`, `top18_digits`, `mod10e18` et émet la ligne JSONL `COMMIT` avant toute lecture `stdin`.
   - *Défi & certification* : l'orchestrateur prévalide `COMMIT` (Binet intervalles + `mod10e18` + pont `FibCPU`), tire 8 premiers aléatoires hors `36 ForbiddenPrimes` (`CHALLENGE`), puis vérifie les 16 résidus, `cassini_ok` et `doubling_ok` retournés dans `PROOF`.
   - *Export atomique & nettoyage* : le worker n'écrit `--export-bin`/`--export-dec` qu'après émission et `fflush` de `PROOF` ; l'orchestrateur valide intégralement `PROOF` avant le renommage atomique local ou le rapatriement par streaming SSH brut (`cat <tmp> </dev/null` puis `rm -f` distant), tandis que `SessionGuard` arrête la VM Colab de façon garantie.

---

#### 3.4.2 Architecture applicative (*Application architecture*)

##### Approche 1 — FibCalc (`FibCPU/`, `v5.1.0`)

[`FibCPU/`](../../FibCPU/README.md) est structuré comme un **monolithe modulaire Go en Clean Architecture** (`module github.com/agbruneau/Fibonacci/FibCPU`, Go `1.26.1+`), totalisant **22 paquets Go** (`21 532` LOC de production et `35 921` LOC de tests répartis sur `140` fichiers `*_test.go`) reliés par **47 arêtes d'import internes directes** exactement verrouillées.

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
        CLI["internal/cli (spinner, sortie, export -o)"]
        Comp["internal/cli/completion (bash, zsh, fish, powershell)"]
        TUI["internal/tui (Bubble Tea Elm, runtime/metrics)"]
    end

    subgraph UseCase["Couche Orchestration"]
        Orch["internal/orchestration (errgroup, agrégation, comparaison)"]
    end

    subgraph Domain["Couche Domaine et Noyau"]
        Fib["internal/fibonacci (Takahashi, Matrix, FFT, GMP, modulaire)"]
        Mem["internal/fibonacci/memory (arène 2x, GCController, budget)"]
        FMath["internal/fibonacci/fibmath (GrowthFactor, BitsFor, 93)"]
        FFT["internal/bigfft (Schönhage-Strassen récursif, 0 import interne)"]
    end

    subgraph Feuilles["Paquets feuilles transverses"]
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

###### Découpage Clean Architecture et inventaire exhaustif des 22 paquets / 47 arêtes

La chaîne principale impose une dépendance strictement descendante :

`cmd/fibcalc` → `internal/app` → `internal/orchestration` → `internal/fibonacci` → `internal/bigfft`

Deux invariants mécaniques gouvernent ce graphe ([`FibCPU/internal/arch_test.go`](../../FibCPU/internal/arch_test.go), [`ADR-0014`](../../FibCPU/docs/adr/0014-suivi-2026-10-decisions.md) D4) :
1. **Isolation stricte du noyau et de la présentation** : `internal/bigfft` et `internal/fibonacci/fibmath` n'importent aucun paquet interne. `internal/cli` et `internal/tui` n'importent jamais `internal/fibonacci` ; ils reçoivent les types `Calculator`/`Options` et les fonctions `FormatDecimal`/`DecimalMetadata` via les alias et relais d'`internal/orchestration` ([`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D3). `internal/config` reste un frère d'`orchestration` (aucun import vers la racine `internal/fibonacci` ni vers `internal/bigfft`).
2. **Bijection exacte (`TestArchitectureLayering`)** : `internal/arch_test.go` inspecte `go list` sur tous les paquets de production et échoue si une arête manque à `allowedImports`, si une arête déclarée disparaît ou si un nouveau paquet n'est pas classifié. Les variantes `-tags gmp` et `-tags purego` n'ajoutent aucune arête interne.

| # | Paquet Go | Couche | Arêtes | Imports internes autorisés (exactement 47 au total) | Responsabilité vérifiée |
|---:|---|---|---:|---|---|
| 1 | `cmd/fibcalc` | Entrée | 2 | `internal/app`, `internal/apperrors` | Binaire principal, fonction `run()` testable, signaux OS et codes POSIX. |
| 2 | `cmd/generate-golden` | Outillage | 0 | *(aucun)* | Générateur d'oracle indépendant (`math/big` itératif pur, 26 goldens). |
| 3 | `test/e2e` | Outillage | 0 | *(aucun)* | Tests boîte noire exécutant le binaire compilé `fibcalc`. |
| 4 | `internal` | Sentinelle | 0 | *(aucun — `*_test.go` seul)* | Porte `internal/arch_test.go` (`47` arêtes) et `internal/audit_ids_test.go`. |
| 5 | `internal/app` | Application | 10 | `apperrors`, `calibration`, `cli`, `cli/completion`, `config`, `fibonacci`, `fibonacci/memory`, `orchestration`, `tui`, `ui` | Racine de composition (`Application`, `AppOption`/`WithFactory`), dispatch des modes (`completion` → `calibrate` → `auto-calibrate` → `tui` → `calculate`). |
| 6 | `internal/config` | Application | 3 | `apperrors`, `fibonacci/memory`, `ui` | Cascade de configuration (CLI > `FIBCALC_*` > profil JSON v5 > heuristiques > constantes), validation budget mémoire. |
| 7 | `internal/calibration` | Application | 6 | `apperrors`, `bigfft`, `clock`, `config`, `fibonacci`, `progress` | Profils JSON v5 (`168h`), `FastStrategy`, `CompleteStrategy`, `--calibrate`, interface `calibration.Reporter` (sans importer `ui` ni `format`). |
| 8 | `internal/orchestration` | Orchestration | 5 | `apperrors`, `clock`, `fibonacci`, `fibonacci/memory`, `progress` | Sélection des calculateurs, appel direct (1 moteur) ou `errgroup` (`-algo all`), comparaison `big.Int.Cmp`, agrégation progression, relais `FormatDecimal`/`DecimalMetadata`. |
| 9 | `internal/cli` | Présentation | 8 | `apperrors`, `calibration`, `config`, `format`, `metrics`, `orchestration`, `progress`, `ui` | Spinner, ETA, rendu `--details` en $O(1)$, export `-o` dédupliqué sur `bufio` 256 Kio, `CLIResultPresenter`. |
| 10 | `internal/cli/completion` | Présentation | 0 | *(aucun)* | Générateurs d'autocomplétion shell (`bash`, `zsh`, `fish`, `powershell`). |
| 11 | `internal/tui` | Présentation | 7 | `apperrors`, `config`, `format`, `metrics`, `orchestration`, `progress`, `ui` | Tableau de bord interactif Bubble Tea (Elm), pont `programRef`, télémétrie `runtime/metrics` non-STW et `gopsutil/v4`. |
| 12 | `internal/fibonacci` | Domaine | 5 | `apperrors`, `bigfft`, `fibonacci/fibmath`, `fibonacci/memory`, `progress` | Calculateurs (`fast`, `matrix`, `fft`, `gmp` sous tag), `DoublingFramework`, `MatrixFramework`, `FastDoublingMod`, `DefaultFactory`, décorateur `FibCalculator`. |
| 13 | `internal/fibonacci/memory` | Domaine | 1 | `fibonacci/fibmath` | Arène contiguë `CalculationArena` `10×` (5 slots `2×`), `GCController` non-STW (`runtime/metrics`), `EstimateMemoryUsage`. |
| 14 | `internal/fibonacci/fibmath` | Domaine | 0 | *(aucun)* | Constantes et arithmétique de dimensionnement (`GrowthFactor`, `BitsFor`, `MaxUint64Index = 93`). |
| 15 | `internal/bigfft` | Noyau | 0 | *(aucun)* | Multiplication/carré FFT Schönhage-Strassen récursive, `TransformCache`, `BumpAllocator`, `FormatScientific128`, `FormatDecimalFast`. |
| 16 | `internal/apperrors` | Feuille | 0 | *(aucun)* | Erreurs typées (`ConfigError`, `CalculationError`, `MemoryError`) et résolution `ExitCodeFor`. |
| 17 | `internal/progress` | Feuille | 0 | *(aucun)* | `ProgressObserver`, `ProgressSubject.Freeze()`, `ProgressCallback`, formule fermée stable `stepProgress` (delta `1 %`). |
| 18 | `internal/clock` | Feuille | 0 | *(aucun)* | Horloge haute résolution (`QueryPerformanceCounter` sous Windows) utilisée par l'orchestration et la calibration. |
| 19 | `internal/format` | Feuille | 0 | *(aucun)* | Formatage des durées, tailles et représentations lisibles pour la couche présentation. |
| 20 | `internal/metrics` | Feuille | 0 | *(aucun)* | Indicateurs zéro-allocation : `digitalRoot` (mod 9 sur 3 accumulateurs) et `lastNDigits` (CRT Garner). |
| 21 | `internal/ui` | Feuille | 0 | *(aucun)* | Thèmes visuels et gestion `NO_COLOR`. |
| 22 | `internal/testutil` | Feuille | 0 | *(aucun)* | Utilitaires de tests partagés entre paquets. |

###### Interfaces clés et patrons de conception

La hiérarchie d'interfaces ([`FibCPU/docs/architecture/patterns/interface-hierarchy.md`](../../FibCPU/docs/architecture/patterns/interface-hierarchy.md)) suit le principe d'interfaces définies côté consommateur et de ségrégation stricte (ISP) :

- **Calcul & décorateur** : `fibonacci.Calculator` (`Calculate`, `Name`) est l'interface publique consommée par l'orchestration. Le décorateur `*fibonacci.FibCalculator` implémente `Calculator` (plus `CalculateWithObservers`) et compose un `fibonacci.CoreCalculator` (`CalculateCore`, `Name`) afin de factoriser transversalement le court-circuit $n \le 93$ (`calculateSmall`, boucle itérative `uint64` zéro allocation), le contrôle du budget mémoire, la configuration du cache FFT et le cycle `GCController`.
- **Fabrique & registre** : `orchestration.CalculatorSource` (`List`, `Get`) et `app.CalculatorRegistry` (qui y ajoute `GetAll`) sont satisfaites par `fibonacci.DefaultFactory`, initialisé paresseusement par *double-check locking* et alimenté par `taggedRegistrations` pour les variantes conditionnelles (`-tags gmp`).
- **Stratégies d'exécution** : l'interface étroite `fibonacci.Multiplier` (`Multiply`, `Square`, `Name`) est étendue par `DoublingStepExecutor` (`ExecuteStep`) et l'extension interne `takahashiStepExecutor`, implémentées par `AdaptiveStrategy` et `FFTOnlyStrategy`.
- **Observation & présentation** : `progress.ProgressObserver` (`Update(calcIndex, progress)`) est implémenté par `ChannelObserver`, `LoggingObserver` et `NoOpObserver`. Côté orchestration, trois interfaces de collaboration découplent complètement le rendu : `ProgressReporter` (`ProgressReporterFunc(cli.DisplayProgress)`, `TUIProgressReporter`, `NullProgressReporter`), `ResultPresenter` (`CLIResultPresenter`, `TUIResultPresenter`) et `ErrorHandler` (satisfait par les deux *presenters*). La goroutine de progression démarre toujours **avant** le premier `Calculate` sur un canal tamponné `numCalcs * 5` ; `ProgressSubject.Freeze()` produit un instantané *lock-free* (entièrement sauté quand `progressChan == nil`), et `ReportStepProgress` filtre les notifications sous `1 %` via la forme fermée sans débordement `stepProgress(i, numBits)` tout en garantissant le premier et le dernier bit.
- **Allocation interne `bigfft`** : `tempAllocator` abstrait `BumpAllocator` et `poolAllocator`.
- **Erreurs typées & journalisation** : `ConfigError`, `CalculationError` (portant `CalculationContext` et `Unwrap()`) et `MemoryError` se combinent à `errors.Is` sur `context.DeadlineExceeded`/`context.Canceled` dans `apperrors.ExitCodeFor` (`0`, `1`, `2` timeout, `3` mismatch, `4` config/mémoire, `130` signal). Un unique `*slog.Logger` sur `stderr` (désactivé par défaut avec `--log-level off`, JSON sans horodatage sous `--machine`) est injecté via `fibonacci.Options.Logger`.

###### Les quatre moteurs de calcul et le mode modulaire `-last-digits K`

| Mode | Implémentation | Mécanique interne vérifiée (`v5.1.0`) |
|---|---|---|
| **`fast`** *(défaut)* | `DoublingFramework` + `AdaptiveStrategy` | Fast Doubling de **Takahashi** : préfixe MSB pur `uint64` (`advanceUint64Prefix`), **2 carrés par bit intérieur** sur $(F(k), F(k-1))$, et **1 seul produit au bit final** `i == 0` quelle que soit la parité ([`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D2). Bascule vers `bigfft` dès `FK.BitLen() > FFTThreshold` (`220 000` bits → $n = 633\,790$). |
| **`matrix`** | `MatrixFramework` (LSB → MSB) | Exponentiation matricielle $Q^{n-1}$ avec **Strassen-Winograd** court-circuitant $P_1 = 0$ sur $Q^r$ (**6 produits** au lieu de 7 ; 7 conservés sur matrice arbitraire) ; carré symétrique réduit de 4 à **3 carrés** via l'invariant $a - d = b$ ; échange $O(1)$ au premier bit à 1 et 2 produits au bit final ; `localFFTCache` ($\le 8$ transformées directes au lieu de 12–14) ; tableaux de tâches pré-alloués à 0 échappement tas. Bascule FFT dès $n = 841\,183$. |
| **`fft`** | `DoublingFramework` + `FFTOnlyStrategy` | Même boucle Takahashi que `fast`, forçant `bigfft` à chaque étape sans test de seuil. Partage depuis `v5.1.0` le `stateCache` GC-immune et la parité de parallélisme avec `fast`. |
| **`gmp`** *(`-tags gmp`)* | `internal/fibonacci/calculator_gmp.go` (`ncw/gmp`) | Boucle Takahashi autonome à 2 carrés + 1 produit final sur `*gmp.Int` avec préfixe `uint64` et rotation de pointeurs (zéro copie `.Set()`), préservant annulation par bit et progression. Auto-enregistrée via `init()` dans `taggedRegistrations`. Un prototype CGO direct `C.mpz_fib_ui` a été écarté (faux positifs `gocritic` sous `golangci-lint` et perte d'annulation/progression). |
| **`-last-digits K`** | `FastDoublingMod` (mémoire $O(K)$) | Moteur modulaire à **3 paliers** : (1) $K \le 18$ : `uint64` pur 0 alloc via `bits.Mul64`/`bits.Div64` ; (2) $19 \le K \le 50\,000$ : `big.Int` avec réductions linéaires et échanges de pointeurs ; (3) $K > 50\,000$ : **réduction de Barrett sur `bigfft`**. |

###### Noyau `internal/bigfft` (FFT Schönhage-Strassen récursive)

Dérivé de `remyoudompheng/bigfft` (notice BSD-3-Clause dans [`FibCPU/NOTICE`](../../FibCPU/NOTICE)), [`internal/bigfft/`](../../FibCPU/docs/algorithms/BIGFFT.md) exécute les multiplications et mises au carré dans l'anneau de Fermat modulo $2^k + 1$ :

- **Récursion asymptotique $O(n \log n \log \log n)$** : depuis `v5.1.0` (`PERF-13`), dès que les résidus dépassent `1 800` mots (`defaultFFTThresholdWords`), `fermat.Mul` et `fermat.Sqr` récursent directement par FFT négacyclique (`ntransformWithBump`/`invNTransformWithBump`) avec un exposant $k'$ non plafonné à 16, dépassant l'ancien plafond $\Theta(n^{\log_2 3})$ de Karatsuba.
- **Liaison bas niveau et repli portable** : 6 primitives internes de `math/big` (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `addMulVVW`) sont appelées via `//go:linkname` + `//go:noescape` ([`arith_decl.go`](../../FibCPU/internal/bigfft/arith_decl.go)), avec un repli Go pur complet compilable sous `-tags purego` ([`arith_purego.go`](../../FibCPU/internal/bigfft/arith_purego.go)).
- **Optimisations mémoire et cache** : `reconstructRange` sans échappement de fermeture ; `normalizeInvTransform` parallèle sur place par `divByPow2` ; cache LRU `TransformCache` indexé par `hash/maphash` (0 alloc) et borné à `48 × size(F(n))` octets (exploité par `matrix`, `FFTOnlyStrategy` et la calibration) ; `33` classes de `sync.Pool` à pré-chauffage paresseux ; allocateur bump $O(1)$ (`EstimateBumpCapacity` jusqu'à $k = 16$, `AllocUnsafe`, pool `*[]fermat`).
- **Formatage décimal et indicateurs** : `FormatScientific128` calcule le nombre exact de chiffres et la notation scientifique en **$O(1)$** par arithmétique d'intervalles 256 bits (avec repli exact aux frontières) pour `-d` ; `FormatDecimalFast` (diviser-pour-régner Newton-Barrett sur `bigfft`) sert `-c`/`-v`/`-q`/`-o` avec déduplication vers `-o`. `internal/metrics` calcule `digitalRoot` (mod 9 sur 3 accumulateurs, `wordBaseMod9 = 7` en 64 bits / `4` en 32 bits) et `lastNDigits` (CRT Garner) sans allouer aucun `big.Int`.

###### Parallélisme à 3 niveaux, arène `10×`, `GCController`, calibration v5, PGO et TUI

- **Parallélisme adaptatif à 3 niveaux** ([`FibCPU/docs/ARCH.md`](../../FibCPU/docs/ARCH.md)) :
  1. *Inter-algorithmes* : `errgroup` sous `-algo all` (court-circuité par un appel direct lorsqu'un seul calculateur est demandé).
  2. *Intra-algorithme* : `executeParallel2` (Takahashi) et tâches matricielles bornés par un sémaphore à `GOMAXPROCS(0)` jetons au-delà de `ParallelThreshold`, **suspendus pendant la FFT** pour éviter la sur-souscription des cœurs et réactivés uniquement au-delà de `ParallelFFTThreshold` (`5 000 000` bits).
  3. *Interne FFT* : décomposition récursive (`k >= 4`, profondeur maximale `3`), reconstruction et normalisation sous un sémaphore non bloquant de taille `runtime.NumCPU()` qui exécute le morceau sur la goroutine appelante si aucun jeton n'est libre, excluant structurellement tout interblocage en récursion imbriquée.
- **Arène `10×` et `GCController` non-STW** ([`FibCPU/internal/fibonacci/memory/gc_control.go`](../../FibCPU/internal/fibonacci/memory/gc_control.go)) :
  - `CalculationArena` pré-alloue un bloc contigu `10 * wordsNeeded` découpé en **5 slots égaux de `2 * wordsNeeded`** (`FK`, `FK1`, `T1`, `T2`, `T3`, [`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D4), éliminant les réallocations hors arène ; `ReleaseStateWithResult` copie le résultat final hors arène avant recyclage dans le `stateCache` GC-immune (`atomic.Pointer`, plafonné à `4M` mots ≈ `32 Mo`).
  - `GCController` (`auto` par défaut dès $n \ge 10^6$, `aggressive`, `disabled`) sérialise la désactivation/restauration de `GOGC` par compteur de références global ([`ADR-0005`](../../FibCPU/docs/adr/0005-gc-control-concurrent.md)), lit les compteurs mémoire via `runtime/metrics` (garde AST interdisant `runtime.ReadMemStats` dans `memory/` et `tui/`), installe un plancher `GOMEMLIMIT` non destructif `max(3 × Sys, 2 × EstimateMemoryUsage(n))` sans écraser une valeur utilisateur, et restreint le `runtime.GC()` final au mode `aggressive` (`ADR-0015` D5). `EstimateMemoryUsage(n)` (`180 × bytesPerFib + 10 Mio` pour $n > 93$) valide `--memory-limit` avant tout calcul.
- **Calibration v5 et PGO** ([`FibCPU/docs/CALIBRATION.md`](../../FibCPU/docs/CALIBRATION.md)) :
  - Priorité des seuils : **CLI > `FIBCALC_*` > profil JSON v5 valide (`~/.fibcalc_calibration.json`) > heuristiques matérielles > constantes statiques** (`4 096` / `220 000` / `3 072` bits), les marqueurs `*Explicit` protégeant toute saisie utilisateur.
  - Heuristiques `v5.1.0` : `ParallelThreshold` = `0` (1 CPU), `16 384` bits (`2–16` CPUs), `32 768` bits (`> 16` CPUs) ; `FFTThreshold` = `220 000` bits en 64 bits (`110 000` en 32 bits) ; `StrassenThreshold` = `1 024` bits (`>= 4` CPUs) ou `2 048` bits (`< 4` CPUs). `-1` désactive le parallélisme ou la FFT (refusé pour Strassen).
  - `--auto-calibrate` applique une escalade à **3 paliers** : (1) cache v5 valide (`ProfileVersion == 5`, `NumCPU`, `GOARCH`, `WordSize`, `CPUHeuristicKey`, fraîcheur `FIBCALC_PROFILE_MAX_AGE = 168h` et bornes valides), (2) `FastStrategy` (micro-benchmarks 7 itérations, budget `400 ms`, horloge `internal/clock`, accepté si `Confidence >= 0.5`), (3) `CompleteStrategy` (balayages ciblés `fast` et `matrix`). `--calibrate` exécute une chauffe + 3 passes entrelacées (médiane) sur `ParallelThreshold` et persiste `Confidence = 0.33`.
  - Le profil PGO [`FibCPU/cmd/fibcalc/default.pgo`](../../FibCPU/cmd/fibcalc/default.pgo) (`411,16 s` d'échantillons CPU générés le `2026-12-04` via `make pgo-profile`) est consommé automatiquement par `-pgo=auto` (`make build-pgo`), procurant un gain géomoyen CLI ABBA de **`−3,02 %`**.
- **Interface TUI Bubble Tea (`internal/tui`)** : architecture Elm (`Model`/`Update`/`View`) décomposée en 5 sous-modèles (*Header*, *Chart*, *Metrics*, *Logs*, *Footer*). Un pont `programRef` convertit les appels `ProgressReporter`/`ResultPresenter` en messages Bubble Tea estampillés par un compteur de génération (sécurisant le redémarrage par la touche `r`). Les compteurs mémoire/GC sont échantillonnés toutes les `500 ms` par `runtime/metrics` sans pause STW, complétés par `gopsutil/v4` pour la charge CPU/RAM hôte.

---

##### Approche 2 — Fib (`FibPolyglotte/`)

[`FibPolyglotte/`](../../FibPolyglotte/README.md) adopte une architecture **radicalement décentralisée sans code partagé** ([`ADR-0001`](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) : quatre bases de code autonomes en Go, Rust, TypeScript et Python ne se rencontrent que sur la couche de spécification externe [`contracts/`](../../FibPolyglotte/contracts/README.md).

<!-- SVG:fibpoly-contract -->
```mermaid
flowchart TD
    subgraph Contracts["Couche Contrat et Harnais (contracts/)"]
        GEN["generer_oracle.py (Binet, 600 chiffres)"] --> ORAFILE["b000045.txt (2 001 termes, ASCII LF)"]
        ORAFILE --> ORATS["oracle.ts (ORA-01 à ORA-06)"]
        ORATS --> CLITEST["cli.test.ts (99 cas CLI + 12 HAR)"]
        LAUNCH["lancement.ts (build, launch, resolve, extract)"] --> CLITEST
        LAUNCH --> BENCH["bench.ts (8 scénarios + A/B --contre REF)"]
        LAUNCH --> DIFF["differentiel.ts (575 entrées, 4 dimensions)"]
        CLITEST -. "HAR-6 : isolation stricte" .-> DIFF
    end

    subgraph GoImpl["Go (go/, module fib)"]
        GOCLI["cmd/fib/main.go (Seam 2 CLI)"] --> GOLIB["fib.go (Seam 1 : math/big + base 10^18)"]
        GOTEST["Tests BIB-01..14 + PERF-GO-1..13"] --> GOLIB
        GOTEST --> GOCLI
    end

    subgraph RustImpl["Rust (rust/, crate fib)"]
        RSCLI["src/main.rs (Seam 2 CLI)"] --> RSLIB["src/lib.rs (Seam 1 : num-bigint + base 10^18)"]
        RSTEST["Tests BIB-01..13 + PERF-RS-1..14"] --> RSLIB
        RSTEST --> RSCLI
    end

    subgraph TSImpl["TypeScript (ts/)"]
        TSCLI["src/cli.ts (Seam 2 CLI, run injectable)"] --> TSLIB["src/fib.ts (Seam 1 : bigint Lucas + base 10^4)"]
        TSTEST["Tests BIB-01..14 + PERF-TS-1..12"] --> TSLIB
        TSTEST --> TSCLI
    end

    subgraph PyImpl["Python (python/)"]
        PYCLI["fib.py CLI (Seam 2, python -I -S)"] --> PYLIB["fib.py bib (Seam 1 : int + Decimal >= 170 000)"]
        PYTEST["test_fib.py (BIB-01..14 + PERF-PY-1..31)"] --> PYLIB
        PYTEST --> PYCLI
    end

    LAUNCH --> GOCLI
    LAUNCH --> RSCLI
    LAUNCH --> TSCLI
    LAUNCH --> PYCLI
```

###### Architecture à 2 *seams* et bascule vers le temps de réponse (`ADR-0001`, `ADR-0002`, `ADR-0004`)

Chaque implémentation reproduit exactement la même frontière à deux *seams* et la même structure interne (`parse`, `compute`, `run`/`main`, liste canonique de comparaison `["fast", "iterative", "matrix"]`) :

1. **Seam 1 (bibliothèque pure)** : expose `fib(n, algo)` et `fibList(n)` (noms idiomatiques par langage) **sans borne supérieure sur `n`**, en maintenant strictement l'identité distincte des trois algorithmes (`iterative`, `matrix` symétrique à 3 carrés par bit, `fast`) pour que `--algo all` demeure une comparaison authentique de trois algorithmes indépendants.
2. **Seam 2 (adaptateur CLI mince)** : implémente manuellement la grammaire d'`argv` en ~20 lignes ([`ADR-0002`](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)) afin d'éliminer les divergences des parseurs standards (`flag` de Go s'arrête au premier positionnel, `argparse` de Python accepte `-1` ou peut colorer, `parseArgs` de Node traite `--`, `clap` introduirait une dépendance en Rust). Seam 2 impose les bornes de contrat ($N \le 1\,000\,000$ pour un terme, $N \le 10\,000$ pour `--list`), l'orchestration de `--algo all`, la mesure `--time` et la sortie ASCII LF exacte.
3. **Bascule vers le temps de réponse ([`ADR-0004`](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md))** : remplaçant la cible initiale de brièveté (~200 lignes, [`ADR-0003`](../../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md)), l'`ADR-0004` priorise le **temps de réponse total** (démarrage du processus + calcul + conversion décimale), tout en excluant les bibliothèques natives (GMP) et le parallélisme, et en exigeant un commentaire d'une ligne par optimisation ainsi que des gardes `PERF-*` dédiées.

###### Analyse comparative des quatre implémentations (`1 274` LOC prod / `2 992` LOC tests / `1 700` LOC `contracts/`)

Le dépôt comptabilise **`1 274` lignes de code de production** cumulées (`394` Go + `340` Rust + `270` TypeScript + `270` Python), gardées par **`2 992` lignes de tests langage** (incluant **70 gardes `PERF-*`**) et **`1 700` lignes de contrat et harnais** dans `contracts/`.

| Dimension | Go (`go/`) | Rust (`rust/`) | TypeScript (`ts/`) | Python (`python/`) |
|---|---|---|---|---|
| **LOC prod / tests** | **394** (`fib.go` 208 + `main.go` 186) / **982** tests | **340** (`lib.rs` 191 + `main.rs` 149 ; 569 `src/`) / **464** tests | **270** (`fib.ts` 129 + `cli.ts` 141) / **569** tests | **270** (`fib.py` unique) / **977** (`test_fib.py`) |
| **Dépendances prod** | 0 (`go 1.26` stdlib) | 1 directe (`num-bigint 0.5.1`) + 3 transitives | 0 runtime (`typescript ^7.0.2`, `@types/node` en dev) | 0 (`sys`, `time` ; `decimal`, `os` paresseux) |
| **Exécution contrat** | Binaire compilé `.build/fib[.exe]` (jamais `go run`) | Binaire `--release` (`lto = true`, `codegen-units = 1`) | JS émis `.build/ts/cli.js` (`tsc -p tsconfig.build.json`) | `python -I -S` (sans module `site`) |
| **Type grand entier** | `*big.Int` (`math/big`) | `BigUint` (`num-bigint 0.5.1`) | `bigint` natif V8 | `int` natif + `decimal.Decimal` (`libmpdec`) |
| **`iterative`** | Sur place pré-alloué (`big.Word`, 4 allocs à `n=20 000`) | Sur place (`a += &b` + `swap`, 16 allocs à `n=20 000`) | `[a, b] = [b, a + b]` (optimisé JIT V8) | `a, b = b, a + b` sur `int` |
| **`matrix`** | Symétrique 3 coeffs, 3 carrés/bit, dernier bit seul | `QPower { p, q, r }`, 3 carrés/bit, dernier bit seul | Symétrique 3 coeffs, 3 carrés/bit, dernier bit seul | Symétrique 3 coeffs polymorphe (`int`/`Decimal`), dernier bit seul |
| **`fast`** | GMP 2 carrés/bit ; dernier bit pair et impair en 1 produit | GMP non signé 2 carrés/bit ; dernier bit pair et impair en 1 produit | **Lucas** (`F(2k)=F(k)L(k)`, 1 produit + 1 carré/bit ; dernier bit pair en 1 produit) | GMP polymorphe (`int`/`Decimal`) 2 carrés/bit ; dernier bit pair/impair en 1 produit |
| **`fibList` (base 10)** | Limbes `uint64` base $10^{18}$, table `quads` `sync.Once`, `strings.Builder` unique (6 allocs) | Limbes `u64` base $10^{18}$, `static QUADS` en `.rodata`, `Vec<String>` + `std::mem::forget` | Limbes `Int32Array` base $10^4$ sans branche (`u >> 31`), `Uint32Array`/`Buffer` fusionné | `decimal.Decimal` exact dans `localcontext(MAX_PREC, MAX_EMAX)` |
| **Tamponnage sortie** | `bufio.Writer` 64 Kio (160 `Write` pour `--list 10000`) | `BufWriter` 64 Kio (`STDOUT_BUFFER`) | 1 seul `stdout.write(..., 'latin1')` + getters paresseux | Lots de 50 lignes (`LINES_PER_WRITE`) + `flush()` |
| **Gardes `BIB` & `PERF`** | `BIB-01..14` + **13 `PERF-GO`** | `BIB-01..13` (`u64` exclut `BIB-14`) + **14 `PERF-RS`** | `BIB-01..14` (`toString` inclus) + **12 `PERF-TS`** | `BIB-01..14` (`0.0`, `True`) + **31 `PERF-PY`** |

Détails applicatifs notables par langage :
- **Go ([`go/fib.go`](../../FibPolyglotte/go/fib.go), [`go/cmd/fib/main.go`](../../FibPolyglotte/go/cmd/fib/main.go))** : zéro coût d'`init()` au démarrage (`quads [10_000]uint32` paresseux par `sync.Once`, `termFunc` passé en paramètre sans `map` globale, vérifié par `GODEBUG=inittrace=1` dans `PERF-GO-7` ; `regexp` interdit par `PERF-GO-8`) ; dernier bit impair de `fast` réduit à un seul produit `(2F(k) - F(k-1))(2F(k) + F(k-1)) + 2(-1)^k` (`PERF-GO-13`, `−15,6 %` à `999999`) ; `PERF-GO-11` combine empreinte d'allocations à `n = 1023` et analyse AST (`go/parser`) contre toute délégation croisée.
- **Rust ([`rust/src/lib.rs`](../../FibPolyglotte/rust/src/lib.rs), [`rust/src/main.rs`](../../FibPolyglotte/rust/src/main.rs))** : le typage (`n: u64`, `enum Algo` avec `FromStr`) rend `fib` et `fib_list` infaillibles ; `algorithm(algo) -> fn(u64) -> BigUint` est contrôlé par `std::ptr::fn_addr_eq` (`PERF-RS-13`) ; un crate de test dédié ([`rust/tests/alloc.rs`](../../FibPolyglotte/rust/tests/alloc.rs)) installe un `#[global_allocator]` compteur (`PERF-RS-9`, `PERF-RS-10`) ; `main` lit `env::args_os()` (tolère les arguments non UTF-8) et évite la désallocation des `10 001` chaînes avant sortie via `std::mem::forget(lines)` (`~2 ms` gagnées).
- **TypeScript ([`ts/src/fib.ts`](../../FibPolyglotte/ts/src/fib.ts), [`ts/src/cli.ts`](../../FibPolyglotte/ts/src/cli.ts))** : seule implémentation utilisant **Lucas** pour `fast` (adapté aux `BigInt` immuables de V8 avec décalages `>> 1n`) ; protection prototype par `Object.hasOwn(algos, algo)` (`BIB-13`) et inspection `toString()` des corps de fonctions (`PERF-TS-10`, `PERF-TS-12`) ; `run(args, io = processIo)` permet les tests en mémoire avec `process.hrtime.bigint()` (`PERF-TS-9`, économisant `−1,8` à `−2,6 ms` vs `performance` qui charge jusqu'à 11 modules internes) et des accesseurs paresseux `get stdout()`/`get stderr()` (`PERF-TS-11`). `tsconfig.json` impose `strict`, `erasableSyntaxOnly` et `verbatimModuleSyntax`.
- **Python ([`python/fib.py`](../../FibPolyglotte/python/fib.py))** : après `sys.set_int_max_str_digits(0)`, une architecture à **double seuil** contourne la conversion décimale quadratique de CPython :
  1. Pour **$n \ge 170\,000$ (`DECIMAL_FROM`)**, `compute` précharge `decimal` hors chronomètre (`PERF-PY-25`) et exécute `_fast`/`_matrix` en `Decimal` exact (`libmpdec`, base $10^{19}$, NTT, `str()` en `~0,5 ms` contre `~54 ms` pour `int` à $10^6$, `PERF-PY-28`), sauf si `"iterative"` est demandé ; l'API publique `fib()` de Seam 1 continue toutefois de retourner un `int`.
  2. Pour les entiers `int`, en deçà de **`200 000` bits (`STR_FROM_BITS`**, soit jusqu'à `F(288 085)` inclus), `_text(x)` découpe par tranches de `1 000` chiffres via `divmod` pour éviter l'import de `_pylong` (`re` + `decimal`, `~10 ms`) ; au-delà (`iterative`/`all` dès `F(288 086)`), il bascule sur `str(x)` sous-quadratique (`PERF-PY-19`).
  `_check_index` vérifie `type(n) is not int` (rejetant `bool` et `float`), et `__main__` remplace un `stdout`/`stderr` à `None` (`CLI-V04`) par `os.devnull` avec `import os` paresseux (`PERF-PY-23`, `PERF-PY-24`) et `reconfigure(encoding="ascii", newline="\n")`.

---

##### Approche 3 — FibGPU (`FibGPU/`)

[`FibGPU/`](../../FibGPU/README.md) dissocie radicalement l'**orchestration portable en Go zéro dépendance** et les **moteurs de calcul natifs C17 / C++20-CUDA**, reliés par un protocole JSONL minimal agnostique du transport (pipe local ou SSH non-PTY sur Google Colab).

<!-- SVG:fibgpu-pipeline -->
```mermaid
flowchart TD
    subgraph GO["Orchestrateur Go (stdlib uniquement, 9 paquets / 9 arêtes)"]
        MAIN["cmd/fibgpu (main.go, signaux OS)"]
        CLI["internal/cli (parse, rendu, exit 0/2/3/4/5)"]
        BENCH["internal/bench (session chaude, stats, CU)"]
        PROTO["internal/protocol (machine JSONL < 2 Ko)"]
        FIBC["internal/fibc (feuille pure : FIBC v1, SHA-256, zstd)"]
        ORACLE["internal/oracle (feuille pure : mod 64b, Binet, FibCPU)"]
        COLAB["internal/colab (feuille pure : WSL CLI, SessionGuard, SSH)"]
    end

    subgraph NATIVE["Workers natifs (stdin/stdout JSONL)"]
        CPU["engines/cpu-flint (fib_flint : C17, FLINT 3.6.0 AVX2)"]
        CUDA["engines/cuda (fib_cuda : C++20/CUDA 13.0, cuFFT + NTT)"]
    end

    EXT["FibCPU/fibcalc (oracle local lecture seule)"]

    MAIN --> CLI
    CLI --> BENCH
    CLI --> COLAB
    CLI --> FIBC
    CLI --> ORACLE
    CLI --> PROTO
    BENCH --> COLAB
    BENCH --> PROTO
    PROTO --> ORACLE

    PROTO -. "JSONL local ou SSH non-PTY" .-> CPU
    PROTO -. "JSONL local ou SSH non-PTY" .-> CUDA
    ORACLE -. "flag -last-digits 18 / -algo fast" .-> EXT
```

###### Orchestrateur Go zéro dépendance : 9 paquets, 9 arêtes, 3 feuilles pures et 9 invariants

Le module `github.com/agbruneau/Fibonacci/FibGPU` ([`FibGPU/go.mod`](../../FibGPU/go.mod), `go 1.26`, sans `go.sum`, `toolchain` ni `tool`) repose exclusivement sur la bibliothèque standard Go. Son graphe d'imports internes est verrouillé en bijection stricte dans [`FibGPU/internal/arch_test.go`](../../FibGPU/internal/arch_test.go) (**9 paquets, 9 arêtes, 3 feuilles pures, 2 paquets `*_test.go`-only, zéro cycle**) :

| # | Paquet Go | Nature | Arêtes | Imports internes autorisés (9 au total) | Responsabilité vérifiée |
|---:|---|---|---:|---|---|
| 1 | `cmd/fibgpu` | Entrée | 1 | `internal/cli` | Point d'entrée mince (`23` lignes) : `signal.NotifyContext` (`SIGINT`/`SIGTERM`), délégation à `cli.Run`, `os.Exit`. |
| 2 | `internal/cli` | Application | 5 | `bench`, `colab`, `fibc`, `oracle`, `protocol` | Analyseur CLI manuel (`994` lignes dans [`parse.go`](../../FibGPU/internal/cli/parse.go)) sur 4 sous-commandes (`run`, `verify`, `bench`, `colab`), résolution centralisée `--engine auto` (`cpu-flint` en local/CPU, `cuda-ntt` sur `T4`/`L4`/`A100`/`G4`/`H100`), validations pré-vol `0 CU`, mapping unique vers `{0, 2, 3, 4, 5}`, rendu ASCII LF ou JSON (`schema_version = 1`). |
| 3 | `internal/bench` | Orchestration | 2 | `colab`, `protocol` | Campagnes sérielles sur session locale ou Colab chaude (`--warmup 1`, `--runs 5`), statistiques `min`/`median` (moyenne des 2 centraux si pair)/`p95` (*nearest-rank* `sorted[ceil(0.95*R)-1]`)/`max` et suivi `cu_delta >= 0`. N'importe jamais `internal/oracle`. |
| 4 | `internal/protocol` | Protocole | 1 | `oracle` | Machine à états `COMMIT → CHALLENGE → PROOF` agnostique du transport (`io.Reader`/`io.WriteCloser`). `protocol.Config` n'expose aucun type `oracle.*` pour maintenir l'isolation de `bench`. |
| 5 | `internal/fibc` | **Feuille pure** | 0 | *(aucun)* | Encodage/décodage `"FIBC"` v1 en streaming (blocs de `4 096` limbs), SHA-256, détection magie RFC 8878 (`28 B5 2F FD`) et seam `ZstdDecompressor`. |
| 6 | `internal/oracle` | **Feuille pure** | 0 | *(aucun)* | `FastDoublingModPairUint64` (0 alloc, `math/bits`), `bigFloatLn`/`bigFloatExp` par intervalles dirigés (`320 → 640 → 1 280 → 2 560 → 4 096` bits), `36 ForbiddenPrimes`, `FibCPUAdapter`. |
| 7 | `internal/colab` | **Feuille pure** | 0 | *(aucun)* | Passerelle WSL `google-colab-cli --auth=adc`, `SessionGuard`, `doctor` (6 contrôles + `--check-mcp`), déploiement atomique SHA-256 (`EnsureBinaryDeployed`), `--remote-build` et streaming SSH d'export non-PTY. N'importe jamais `internal/protocol`. |
| 8 | `internal` | Test-only | 0 | *(aucun — `*_test.go` seul)* | Bijection DAG (`arch_test.go`) et 9 invariants du dépôt (`invariants_test.go`). |
| 9 | `contracts` | Test-only | 0 | *(aucun — `*_test.go` seul)* | Harnais boîte noire sur binaire compilé (`FIBGPU_BIN`), 6 vecteurs `.fibc` + `vectors.json`, carte `FM-01`–`FM-28`. |

Les **9 invariants mécanisés** exécutés par `TestRepoInvariants` ([`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go), chacun assorti de tests négatifs dans `TestInvariantCheckersRejectViolations`) verrouillent l'hygiène du sous-projet :
1. `EncodingAndLF` : UTF-8 valide sans BOM et fins de ligne LF pures sur tout fichier texte.
2. `PowerShell51Rules` : scripts `.ps1` en ASCII 7 bits pur, sans `&&`, `||`, `Set-Content -Encoding UTF8` ni `$IsWindows`.
3. `ZeroThirdPartyDeps` : `go.mod` limité à `module` et `go 1.26` (aucun `require`/`replace`/`toolchain`/`tool`), absence de `go.sum`.
4. `NoGoRunInContracts` : inspection AST interdisant tout appel ou littéral `go run` dans `contracts/`.
5. `NoUnjustifiedNolint` : tout `//nolint` ou `nosec` exige une justification explicite ; les commentaires d'excuse sont bannis.
6. `SkillsHygiene` : présence et frontmatter YAML (`---` à l'octet 0) des skills `fibgpu-verify` et `colab-operator`, absence de `Fibonacci/.agents/skills.json`.
7. `MonorepoIsolation` : `git status --porcelain -- ../FibCPU ../FibPolyglotte` strictement vide.
8. `GoldenVectorsAligned` : exactement 6 fichiers `contracts/fib_{0,1,2,10,93,94}.fibc` concordant en taille et SHA-256 avec `contracts/vectors.json`.
9. `NoLegacyFlintTypes` : rejet mécanique de `fmpz_fib_ui`, `mpz_t` et `fmpz_t` dans `engines/cpu-flint/src/`.

###### Architecture interne des trois moteurs natifs

Les trois moteurs implémentent le même Fast Doubling de Takahashi à **2 carrés par bit** sur $(a, c) = (F(k), F(k-1))$ : $S_a = a^2$, $S_c = c^2$, $F(2k-1) = S_a + S_c$, $F(2k+1) = 4 S_a - S_c + 2(-1)^k$ et $F(2k) = F(2k+1) - F(2k-1)$.

1. **`cpu-flint` (`build/fib_flint`, C17 AVX2 + FLINT `3.6.0`)** :
   - *Compilation & liaisons* : C17 (`-std=c17 -O3 -march=haswell -mavx2 -mfma -Wall -Wextra -Werror`) lié statiquement (`-fPIC`) à GMP `6.3.0` (`--enable-fat --enable-static --disable-shared --with-pic`), MPFR `4.2.2` et FLINT `3.6.0` (`--enable-avx2 --disable-assert`), plus `-lzstd -lpthread -lm`. `check-static` vérifie par `ldd` l'absence de lien dynamique vers `libflint`/`libgmp`/`libmpfr` et par `nm` l'absence des symboles interdits (`fmpz_fib_ui`, `mpz_fib_ui`, `fmpz_init`, `mpz_init`).
   - *Arithmétique `mpn` 64 bits* : [`engines/cpu-flint/src/fib_flint.c`](../../FibGPU/engines/cpu-flint/src/fib_flint.c) travaille directement sur des tampons `mp_ptr` (`uint64_t *`) indexés par `mp_size_t` 64 bits (`_Static_assert(sizeof(mp_size_t) == 8)`) via `flint_mpn_sqr` (et `flint_mpn_mul` en repli exact `top18`). Ce choix contourne à la fois `fmpz_fib_ui` (mono-thread dès $n \ge 184$) et le plafond 32 bits `mpz_t._mp_size` ($n_{\max} = 1{,}9797 \times 10^{11}$).
   - *Amorçage, parallélisme et bascule `T = 7`* : table directe pour $n \le 93$, doublement `uint64_t` tant que l'indice reste $\le 92$, puis boucle `flint_mpn_sqr` avec auto-contrôle `doubling_ok` mod $2^{61}-1$ au dernier bit `i == 0`. `--threads 0` sélectionne la plus grande puissance de 2 $\le \min(\text{nproc}, 8)$ (`flint_set_num_threads`), mais **bascule automatiquement à `T = 7`** lorsque la demi-taille finale se situe dans `(144 789 875, 613 493 872]` limbs si `MemAvailable` couvre le facteur réduit `10,5 × 7/8` et non `10,5`. `fib_check_ram_guard` impose $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$ avant toute allocation (sinon code `4`).
   - *Auxiliaires* : `--export-dec` convertit les limbs `mpn` via `<flint/radix.h>` (`radix_init(rad, 10, 19)`) ; `--decompress-zstd` sert de repli de décompression `stdin → stdout` avec vérification xxHash64 (code `3` si corrompu ou tronqué).

2. **`cuda-cufft` (`build/fib_cuda --mode cufft`, C++20 / CUDA `13.0` FP64 R2C)** :
   - *Pipeline hybride hôte → VRAM* : [`engines/cuda/src/takahashi.cu`](../../FibGPU/engines/cuda/src/takahashi.cu) exécute l'amorçage sur CPU (table $n \le 93$, `uint64_t`, Karatsuba seuil `32` limbs) jusqu'à `100 000` bits (`kHostWarmupBitLimit`), transfère en un unique H2D, exécute toute la boucle Takahashi en VRAM puis rapatrie par un unique D2H.
   - *Transformée FP64 R2C et découpage signé* : [`engines/cuda/src/cufft_fp64.cu`](../../FibGPU/engines/cuda/src/cufft_fp64.cu) applique `CUFFT_D2Z` / `CUFFT_Z2D` sur un découpage signé équilibré dans $[-2^{b-1}+1, 2^{b-1}]$ suivant la table normative `b(N_fft)` ([`carry_cub.cuh`](../../FibGPU/engines/cuda/include/carry_cub.cuh)) : `18` bits ($N_{\text{fft}} \le 2^{18}$), `17` ($\le 2^{22}$), `16` ($\le 2^{26}$), `15` ($\le 2^{29}$), `14` ($\le 2^{30}$), `13` ($> 2^{30}$).
   - *Retenues signées CUB (`SignedCarryOp`)* : après arrondi `llrint`, une décomposition sur 6 tranches et 6 mots de garde (`N_ext = N_fft + 6`) propage les retenues/emprunts $\{-1, 0, +1\}$ en un seul passage `cub::DeviceScan::ExclusiveScan` avec l'opérateur associatif **non commutatif** `SignedCarryOp` (encodage 6 bits, élément neutre `INIT_SIGNED = 0x24`).
   - *Gardes `perfRatio`, `maxROE` et VRAM* : vérification `cudaDevAttrSingleToDoublePrecisionPerfRatio <= 8` (sauf `--allow-slow-fp64` ; rejet pré-vol code `2` sur `T4|L4|G4` et code `4` côté worker) ; garde d'arrondi `isfinite(maxROE) && isfinite(maxAbsVal) && maxROE < 0,40 && maxAbsVal < 2^52` (valeur non finie → code `3` immédiat ; valeur finie hors borne → repli $b \leftarrow b - 1$ jusqu'à `b_min = 10`, `MAX_ROE_RETRIES = 3`) ; budget VRAM borné à $\min(92\% \text{ libre}, \text{libre} - 1\text{ GiB})$ (sinon code `4`).

3. **`cuda-ntt` (`build/fib_cuda --mode ntt`, moteur GPU par défaut — 2×64 bits + radix-3 + CRT + CUB)** :
   - *Deux premiers 64 bits exacts* ([`primes_ntt.cuh`](../../FibGPU/engines/cuda/include/primes_ntt.cuh), [`ntt_2p64.cu`](../../FibGPU/engines/cuda/src/ntt_2p64.cu)) :
     - $p_1 = 2^{64} - 2^{32} + 1 = 18\,446\,744\,069\,414\,584\,321$ (Goldilocks, $g_1 = 7$, réduction PTX rapide exploitant $2^{64} \equiv 2^{32} - 1$ et $2^{96} \equiv -1 \pmod{p_1}$).
     - $p_2 = 2^{64} - 2^{34} + 1 = 18\,446\,744\,056\,529\,682\,433$ ($g_2 = 10$, repli PTX exact en 3 passes avec $\varepsilon_2 = 2^{34} - 1$).
     Les limbs 64 bits sont dépaquetés en mots de **48 bits** (`NTT_WORD_BITS = 48`, périodicité exacte 4 mots ↔ 3 limbs / 192 bits) ; toutes les constantes, racines d'ordre $2^{31}$, $2^{32}$, $2^{34}$, racines cubiques $\omega_{1,3}/\omega_{2,3}$, inverses CRT et bornes acycliques sont vérifiés à la compilation par `static_assert`.
   - *NTT 4-step in-place et extension mixte radix-3* : factorisation $N = N_1 \cdot N_2$ ($N_1 \mid N_2$) travaillant *in-place* sur deux tampons VRAM (`d_ntt1`, `d_ntt2`, soit $16 \cdot N$ octets) avec *twiddles* en $O(\sqrt{N})$ (`< 2 MiB` à $N = 2^{31}$). L'extension mixte **radix-3** ($N = 3 \cdot 2^k$, $N_1 = 2^{\lfloor k/2 \rfloor}$, $N_2 = 3 \cdot 2^{\lceil k/2 \rceil}$) évite le saut ×2 entre puissances de 2 et porte la capacité théorique de $n \le 1{,}4847 \times 10^{11}$ ($2^{31}$) à **$n \le 2{,}227 \times 10^{11}$** ($3 \cdot 2^{30}$, `V_alloc ≈ 80,76 Go` = `75,21 GiB`, compatible GPU `G4` 96 Go et rejeté en code `4` sur GPU 80 Go ; borne de recherche `222 790 000 000`).
   - *CRT `uint128`, `CarryOp` tuilé CUB et staging hôte `16 MiB`* ([`crt_carry.cu`](../../FibGPU/engines/cuda/src/crt_carry.cu), [`fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp)) : reconstruction CRT exacte en 3 tranches $(c_0, c_1, c_2)$ sans débordement, suivie d'une résolution des retenues 48 bits en 3 phases (résumé par tuile `B_tile = 256` + halo inter-tuiles → `cub::DeviceScan::ExclusiveScan` sur `CarryOp` non commutatif `(G, P)`, élément neutre `0x01` → application locale par tuile), puis repaquetage 48→64 bits et combinaisons linéaires Takahashi $\pm 2$ directement en VRAM. En fin de calcul, `run_takahashi_ntt_streaming` produit SHA-256, `mod10e18`, `top18_digits`, les 16 résidus de `PROOF` et l'export `.fibc(.zst)` à travers un tampon hôte fixe de **`16 MiB`** (`NTT_HOST_STAGE_BYTES`, vérifié `<= 64 MiB` par `static_assert`).

| Moteur `FibGPU` | Cible & précision | Multiplication / transformée | Résolution des retenues | Plafonds & gardes applicatifs |
|---|---|---|---|---|
| **`cpu-flint`** | CPU x86-64 AVX2 (`mp_ptr` 64 bits) | `flint_mpn_sqr` (FLINT `3.6.0`, multithread `T <= 8`, bascule `T = 7`) | Native GMP/FLINT `mpn` | $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$ ; aucun mur 32 bits `mpz_t` ; seul moteur pour `--export-dec`. |
| **`cuda-cufft`** | GPU NVIDIA FP64 (`perfRatio <= 8`) | `CUFFT_D2Z` / `CUFFT_Z2D` + découpage signé $b(N_{\text{fft}}) \in [10, 18]$ | `SignedCarryOp` 6 bits (`INIT_SIGNED = 0x24`) + CUB (`N_ext = N_fft + 6`) | `maxROE < 0,40`, `maxAbsVal < 2^52` (`MAX_ROE_RETRIES = 3`), VRAM $\min(92\%, \text{libre} - 1\text{ GiB})$. |
| **`cuda-ntt`** *(défaut GPU)* | Tout GPU NVIDIA `sm_75..sm_120` (`int64` exact) | NTT 4-step *in-place* 2×64 bits ($p_1, p_2$) + radix-3 + CRT `uint128` | `CarryOp` `(G, P)` (`0x01`) tuilé `B_tile = 256` + CUB | $N \le 3 \cdot 2^{30}$ ($n \le 2{,}227 \times 10^{11}$, `~80,76 Go` VRAM sur `G4` 96 Go), staging hôte `16 MiB`. |

---

#### 3.4.3 Architecture des données (*Data architecture*)

Le monorepo [`agbruneau/Fibonacci`](../../README.md) adopte une architecture **strictement sans base de données** (*stateless* / fichiers plats) : aucun SGBD relationnel, aucun stockage réseau distribué ni serveur d'état n'intervient. Les données persistent exclusivement sous forme de flux binaires en mémoire, d'exports canoniques sur système de fichiers, d'oracles immuables versionnés en lecture seule et d'un profil local optionnel de calibration JSON.

##### Représentations arithmétiques et mur de la conversion base 2 → base 10

Le choix de représentation interne dans les trois laboratoires reflète directement l'opposition asymptotique entre le **calcul binaire exact** en $O(M(B))$ (où $B \approx 0{,}69424 \cdot n$ bits et $M(B)$ est le coût d'une multiplication de $B$ bits) et la **conversion base 2 → base 10** en $O(M(B)\log B)$ :

| Approche | Représentation arithmétique en mémoire | Traitement de la conversion base 2 → base 10 | Effet mesuré et compromis |
|---|---|---|---|
| **`FibCPU/` (FibCalc)** | `*math/big.Int` en mots machine (Karatsuba sous `220 000` bits) ; résidus Fermat dans `internal/bigfft` (FFT Schönhage-Strassen récursive au-delà de `1 800` mots, $O(n \log n \log \log n)$) ; `*gmp.Int` sous `-tags gmp` ; `uint64` pur pour $n \le 93$ et `-last-digits K` ($K \le 18$). | **Paresseuse** : le chemin nominal calcule en binaire seul. `-d` calcule le nombre de chiffres et la notation scientifique en **$O(1)$** via `FormatScientific128` (intervalles 256 bits) ; `FormatDecimalFast` (diviser-pour-régner Newton-Barrett sur `bigfft`, dédupliqué vers `-o`) ne s'exécute que sur `-c`, `-v`, `-q` ou `-o`. | À $N = 10^8$ (2 vCPUs Linux), le calcul binaire pur prend `0,882 s` (`203,4 Mio` RSS) et `-d` `0,892 s` (`+10 ms`), contre **`16,54–18,88 s`** et **`1,53 Gio` RSS** (`19×–21×` plus cher) pour l'export décimal complet (`20,90 M` chiffres). |
| **`FibPolyglotte/` (Fib)** | **Go** : `*big.Int` + limbes `uint64` base $10^{18}$ (`FibList`). **Rust** : `num-bigint 0.5.1` (`BigUint`) + limbes `u64` base $10^{18}$ (`fib_list`). **TS** : V8 `bigint` (Lucas) + `Int32Array` base $10^4$ (`fibList`). **Python** : CPython `int` + `decimal.Decimal` (`libmpdec` base $10^{19}$ NTT) pour `fib_list` et pour `fast`/`matrix` dès `DECIMAL_FROM = 170 000`. | **Systématique et dans le chemin critique** (contrat CLI : chaque terme sort en décimal ASCII LF). Contournée en Python par le double seuil (`Decimal` dès `n >= 170 000` ; tranches `1 000` chiffres via `divmod` sous `STR_FROM_BITS = 200 000` bits pour éviter l'import `_pylong`) et dans les 4 langages par un additionneur décimal direct pour `--list`. | Sous Windows 11 à $F(10^6)$ (`208 988` chiffres), la bascule Python sur `Decimal` fait chuter le temps total de **`288 ms` → `38,1 ms`** (`str()` en `~0,5 ms` contre `~54 ms` pour `int`). Sur `--list 10000`, la base 10 directe réduit Go `78,6 → 23,2 ms`, Rust `107,2 → 25,2 ms`, TS `206,3 → 71,8 ms`, Python `229,2 → 65,3 ms`. |
| **`FibGPU/`** | **`cpu-flint`** : tampons `mp_ptr` (`uint64_t *`) indexés par `mp_size_t` 64 bits (`_Static_assert(sizeof(mp_size_t) == 8)`), sans `mpz_t`/`fmpz_t`. **`cuda-cufft`** : coefficients signés équilibrés FP64 dans $[-2^{b-1}+1, 2^{b-1}]$ ($b \in [10, 18]$). **`cuda-ntt`** : dépaquetage 64→48 bits (`4` mots ↔ `3` limbs / 192 bits) sur deux premiers 64 bits $p_1, p_2$ + reconstruction CRT `uint128`. | **Exclue du chemin nominal** : tout calcul et toute certification restent strictement binaires (`"FIBC"` v1 + SHA-256 + `top18_digits` + `mod10e18`). La conversion décimale complète (`--export-dec`, via `<flint/radix.h>` `radix_init(rad, 10, 19)`) est réservée exclusivement à `cpu-flint` et exécutée après validation `PROOF`. | Élimine totalement le facteur `15×–35×` de sérialisation base 10 sur les échelles $N \ge 10^8$ et permet le streaming hôte borné à `16 MiB` (`cuda-ntt`) jusqu'à $n \le 2{,}227 \times 10^{11}$. |

##### Spécification binaire complète du format canonique `"FIBC"` v1

Défini de manière identique dans [`FibGPU/internal/fibc/format.go`](../../FibGPU/internal/fibc/format.go), [`FibGPU/engines/cpu-flint/src/fibc_io.c`](../../FibGPU/engines/cpu-flint/src/fibc_io.c) et [`FibGPU/engines/cuda/include/fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp), le format `"FIBC"` v1 assure une sérialisation binaire canonique, sans ambiguïté et vérifiable en flux (*streaming* par blocs de `4 096` limbs dans l'orchestrateur Go).

| Décalage (octets) | Taille | Champ | Type / encodage | Règle normative et validation |
|---:|---:|---|---|---|
| `0..3` | `4` | `magic` | ASCII fixe `"FIBC"` (`46 49 42 43`) | Rejet immédiat (`fibc.ErrInvalidFormat`, code `3`) sur tout autre en-tête. |
| `4..7` | `4` | `version` | `uint32_le` | Doit valoir exactement `1` (`01 00 00 00`). |
| `8..15` | `8` | `n` | `uint64_le` | Indice exact de $F(n)$. |
| `16..23` | `8` | `bitlen` | `uint64_le` | Nombre exact de bits significatifs de $F(n)$. Règle d'unicité : **`bitlen == 0` si et seulement si `n == 0`**. |
| `24 .. 24+8L-1` | `8 × L` | `limbs[0..L-1]` | $L$ mots `uint64_le` (du poids faible au poids fort) | $L = 0$ si `bitlen == 0`, sinon $L = \lfloor(\text{bitlen}-1)/64\rfloor + 1 = \lceil \text{bitlen}/64 \rceil$. Garde anti-débordement : $L \le (\text{MaxUint64} - 24)/8$. |

**Invariants canoniques et intégrité du flux** :
- **Unicité de la représentation** : le limb de poids fort `limbs[L-1]` ne doit jamais être nul (`topLimb != 0`) et doit satisfaire exactement `64*(L-1) + bits.Len64(topLimb) == bitlen` (`validateTopLimb`).
- **Taille exacte et absence d'octets parasites** : un flux `"FIBC"` v1 mesure exactement $24 + 8L$ octets ; `assertEOF` vérifie qu'aucun octet excédentaire ne suit le dernier limb (sinon `ErrInvalidFormat` → code `3`).
- **Empreinte SHA-256** : l'empreinte `sha256` (64 caractères hexadécimaux minuscules) porte **toujours sur le flux `"FIBC"` v1 décompressé** (en-tête 24 octets + limbs), garantissant que `--export-bin` brut et `--export-bin --zstd` partagent le même condensat canonique.
- **Encapsulation `--zstd`** ([`FibGPU/internal/fibc/zstd.go`](../../FibGPU/internal/fibc/zstd.go)) : encapsule le flux `"FIBC"` v1 dans un cadre `libzstd` conforme à la **RFC 8878** (magie `28 B5 2F FD`, `0xFD2FB528` LE) avec somme de contrôle **xxHash64 obligatoire** (`ZSTD_c_checksumFlag = 1`). Toute troncature ou somme xxHash64 invalide est rejetée en code `3` (`ErrInvalidFormat`).

##### Jeux d'oracles immuables et vecteurs versionnés

Les trois approches s'appuient sur des jeux de vérité indépendants, générés hors des moteurs testés et conservés en lecture seule dans le dépôt :

1. **`FibCPU` — [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json)** : **26 paires** `(n, F(n))` couvrant de petits indices jusqu'à $N = 200\,000$, générées par l'utilitaire autonome [`FibCPU/cmd/generate-golden/main.go`](../../FibCPU/cmd/generate-golden/main.go) via une boucle itérative `math/big` sans aucun import interne. Ce fichier est également lu (en lecture seule) par [`FibGPU/scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh).
2. **`FibPolyglotte` — [`FibPolyglotte/contracts/b000045.txt`](../../FibPolyglotte/contracts/b000045.txt)** : **2 001 termes** (`F(0)` à `F(2000)`), taille exacte **`429 382` octets**, encodage ASCII LF au format b-file OEIS A000045. Généré par [`FibPolyglotte/contracts/generer_oracle.py`](../../FibPolyglotte/contracts/generer_oracle.py) via la formule de Binet ($\text{round}(\varphi^n / \sqrt{5})$ à 600 chiffres décimaux, méthode indépendante des algorithmes `iterative`, `matrix` et `fast`), puis auto-vérifié à chaque exécution par [`FibPolyglotte/contracts/oracle.ts`](../../FibPolyglotte/contracts/oracle.ts) (`ORA-01` à `ORA-06` : existence, format `n F(n)`, continuité `0..2000`, `F(0)=0`, `F(1)=1`, récurrence `F(n) = F(n-1) + F(n-2)` et les 418 chiffres de `F(2000)`).
3. **`FibGPU` — [`FibGPU/contracts/vectors.json`](../../FibGPU/contracts/vectors.json)** : **6 vecteurs binaires dorés** vérifiés mécaniquement par `GoldenVectorsAligned` ([`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go)), couvrant notamment le cas nul (`L = 0`) et la frontière critique 1 limb (64 bits, `n = 93`) → 2 limbs (65 bits, `n = 94`) :

| Fichier doré | `n` | `bitlen` | `num_limbs` | `byte_len` | `top18_digits` | `mod10e18` | Préfixe `sha256` vérifié |
|---|---:|---:|---:|---:|---|---|---|
| `fib_0.fibc` | `0` | `0` | `0` | `24` | `0` | `000000000000000000` | `67b6ceb9a5c95142…` |
| `fib_1.fibc` | `1` | `1` | `1` | `32` | `1` | `000000000000000001` | `ecf68c7458b1ee81…` |
| `fib_2.fibc` | `2` | `1` | `1` | `32` | `1` | `000000000000000001` | `04430251295ec069…` |
| `fib_10.fibc` | `10` | `6` | `1` | `32` | `55` | `000000000000000055` | `f79e25801337ebbd…` |
| `fib_93.fibc` | `93` | `64` | `1` | `32` | `122001604151218767` | `200160415121876738` | `09d4cd1a9ef5b7c8…` |
| `fib_94.fibc` | `94` | `65` | `2` | `40` | `197402742198682231` | `740274219868223167` | `4ceedd994c273333…` |

##### Schéma et cycle de vie du profil de calibration JSON v5 (`FibCPU`)

Seule persistance locale mutable du monorepo (hors exports explicites `-o` / `--export-*`), le profil [`~/.fibcalc_calibration.json`](../../FibCPU/internal/calibration/profile.go) (`CalibrationProfile`, `CurrentProfileVersion = 5`) met en cache les seuils optimaux de l'hôte afin d'éviter une recalibration systématique :

| Groupe | Clés JSON exactes (`FibCPU/internal/calibration/profile.go`) | Rôle dans la validation et l'exécution |
|---|---|---|
| **Identité matérielle** | `cpu_model`, `num_cpu`, `goarch`, `goos`, `go_version`, `word_size` (`32`/`64`), `cpu_heuristic_key` | `IsValid()` exige la concordance exacte de `profile_version == 5`, `num_cpu`, `goarch`, `word_size` et `cpu_heuristic_key`. |
| **Seuils calibrés** | `optimal_parallel_threshold`, `optimal_fft_threshold`, `optimal_strassen_threshold` | Injectés dans la cascade sous les flags CLI et `FIBCALC_*` (jamais au-dessus d'un drapeau `*Explicit`), après re-validation des bornes. |
| **Métadonnées & version** | `calibrated_at` (RFC 3339), `calibration_n`, `calibration_time`, `confidence` (`0.0..1.0`), `profile_version` (`5`) | `IsStale(maxAge)` invalide tout profil plus vieux que `FIBCALC_PROFILE_MAX_AGE` (défaut **`168h`** / 7 jours). La version `5` (`ADR-0015` D6) invalide les profils v4 biaisés à froid (`Confidence = 0.33` pour `--calibrate` seul ; acceptation `>= 0.5` pour `FastStrategy`). |

**Cycle de vie et atomicité** : résolu par `--calibration-profile`, `FIBCALC_CALIBRATION_PROFILE` ou `os.UserHomeDir()` (avec repli sur `.fibcalc_calibration.json` dans le répertoire courant si la résolution du répertoire personnel échoue). L'écriture (`SaveProfile`) crée un fichier temporaire dans le **même répertoire**, force les permissions **`0600`**, ferme le descripteur puis exécute `renameAtomic` (jusqu'à 40 tentatives avec *backoff* exponentiel `5 ms → 50 ms` pour absorber les verrous de lecture transitoires sous Windows), garantissant qu'aucun lecteur concurrent ne voit un JSON tronqué.

##### Atomicité d'écriture post-`PROOF` (`FibGPU`)

Pour les exports massifs `--export-bin` et `--export-dec` (`ADR-0001` `D10`), aucun fichier final n'est rendu visible avant certification cryptographique complète :
1. Le worker suit la séquence stricte `compute → COMMIT → CHALLENGE → PROOF + fflush → écriture <tmp> → exit 0` (évitant notamment de payer la conversion `--export-dec` `15×–35×` plus longue avant validation de `PROOF`).
2. L'orchestrateur Go valide intégralement `PROOF` en premier ; sur échec, il tue le worker et supprime `<tmp>`.
3. En `--target local`, le temporaire créé dans le répertoire cible est promu par `os.Rename` atomique. En `--target colab` ([`FibGPU/internal/colab/export.go`](../../FibGPU/internal/colab/export.go)), le fichier est rapatrié vers un temporaire local par streaming SSH brut non-PTY, renommé atomiquement après vérification, puis supprimé côté distant (`rm -f <tmp>`) sous `context.WithoutCancel`.

---

#### 3.4.4 Architecture d'intégration (*Integration architecture*)

L'intégration repose exclusivement sur des **interfaces locales inter-processus** (`stdin`/`stdout`/`stderr`, CLI, fichiers plats) et sur un **tunnel SSH non-PTY** opt-in vers Google Colab. Aucun bus de messages, aucune API HTTP exposée ni dépendance de compilation croisée ne relie les trois sous-projets.

##### Protocole JSONL *commit-then-challenge* (`< 2 Ko`) — `FibGPU` orchestrateur ↔ worker natif

Spécifié dans [`FibGPU/internal/protocol/messages.go`](../../FibGPU/internal/protocol/messages.go) et [`FibGPU/internal/protocol/session.go`](../../FibGPU/internal/protocol/session.go), le protocole est agnostique du transport (`io.Reader`/`io.WriteCloser` : tubes locaux ou SSH non-PTY Colab). Il échange **exactement 3 lignes JSONL compactes**, chacune plafonnée à **`MaxLineBytes = 2 048` octets** (`\n` inclus), analysées en deux passes strictes : contrôle d'unicité de toutes les clés JSON et présence obligatoire de chaque champ requis, puis décodage avec `json.Decoder.DisallowUnknownFields()` et rejet de tout octet résiduel.

| # | Message & sens | Champs JSON exacts et contraintes vérifiées | Rôle protocolaire |
|---:|---|---|---|
| **1** | `COMMIT` *(worker → orchestrateur)* | `type` (`"COMMIT"`), `protocol_version` (`1`), `engine` (`"cpu-flint"\|"cuda-cufft"\|"cuda-ntt"`), `n` (`uint64`), `bitlen` (`uint64`), `num_limbs` (`uint64`), `sha256` (`64` hex minuscules), `top18_digits` (`1..18` chiffres ASCII), `mod10e18` (`18` chiffres ASCII), `compute_ms` (`float64 >= 0`, fini), `max_roe` (`float64` dans `[0, 0.40)` pour `cuda-cufft`, **`null`** obligatoire pour `cpu-flint` et `cuda-ntt`). | Émis et vidé (`fflush`) **avant toute lecture sur `stdin`** ; verrouille cryptographiquement le résultat avant réception des défis. L'orchestrateur prévalide aussitôt `bitlen`, `num_limbs`, `top18_digits`, `mod10e18` et le pont `FibCPU`. |
| **2** | `CHALLENGE` *(orchestrateur → worker)* | `type` (`"CHALLENGE"`), `protocol_version` (`1`), `primes` (tableau exact de **8** chaînes décimales ASCII représentant des nombres premiers distincts dans $[2^{62}, 2^{63})$ hors 36 `ForbiddenPrimes`). | Empêche toute pré-calculation des résidus. Tout entier `> 2^53` transite en chaîne ASCII `^[0-9]+$` (zéro perte de précision JSON IEEE 754). Le worker vérifie la primalité des 8 défis par Miller–Rabin 64 bits (7 bases Sinclair 2011) et rejette un défi invalide en code `2`. |
| **3** | `PROOF` *(worker → orchestrateur)* | `type` (`"PROOF"`), `protocol_version` (`1`), `fn_mod_p` (8 chaînes `^[0-9]+$`), `fnm1_mod_p` (8 chaînes `^[0-9]+$`), `cassini_ok` (`bool`), `doubling_ok` (`bool`), `verify_ms` (`float64 >= 0`, fini). | Le worker réduit **les mêmes tampons de limbs** que `sha256` et `mod10e18` (non-tautologie) ; l'orchestrateur valide les 16 résidus contre `FastDoublingModPairUint64` (0 alloc) et vérifie `cassini_ok == true` et `doubling_ok == true`. |

**Mapping des statuts workers** (`ADR-0001` `D6`) : `0` + `PROOF` valide → `0` ; worker code `2` (`CHALLENGE` invalide), code `3`, violation JSONL / champ manquant / octets parasites → **`3`** (`ExitVerifyFailed`) ; worker code `4` ou code inconnu (`1`, `127`, crash, signal) → **`4`** (`ExitInfra`) ; timeout ou annulation → **`5`** (`ExitTimeoutOrCanceled`).

**Rapatriement SSH d'un export distant (Colab)** : les gigaoctets d'un fichier `.fibc(.zst)` ou `.txt` ne transitent jamais dans le canal JSONL. Après validation de `PROOF`, [`FibGPU/internal/colab/export.go`](../../FibGPU/internal/colab/export.go) exécute un flux SSH brut sans PTY :
```text
colab --auth=adc ssh -s <name> -- cat <tmp> </dev/null
```
écrit vers un temporaire local renommé atomiquement, puis libère la VM par un `defer rm -f <tmp> </dev/null` exécuté sous `context.WithoutCancel` (critique pour les sessions réutilisées `--session` ou `--keep`).

##### Contrats CLI à l'octet près (`FibPolyglotte` et `FibGPU`)

- **`FibPolyglotte/` ([`contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts), 906 lignes)** :
  - **414 tests exécutés par `npm run contract`** : **6** auto-vérifications de l'oracle (`ORA-01..06`), **12** contrôles internes du harnais (`HAR-1..8`, dont `HAR-7` en 4 tests de commande de lancement et la sonde de descripteur fermé `fd 2` de `CLI-V04`), et **4 × 99 cas CLI** (`T01`–`T14`, `I01`–`I17`, `A01`–`A20`, `L01`–`L16`, `D01`–`D11`, `H01`–`H11`, `U01`–`U06`, `V01`–`V04`).
  - **4 assertions transversales `X-1` à `X-4`** : code de sortie exact (`X-1`), `stdout` identique à l'octet près et vide en erreur (`X-2`), `stderr` vide ou lignes `^(fast|iterative|matrix) [0-9]+\.[0-9]{3} ms$` ou ligne unique `fib: …\n` (`X-3`), ASCII imprimable pur `0x20`–`0x7E` + `\n` sans `\r` ni ESC (`X-4`).
  - **`CLI-V04` (`2>&-`)** : impose le bon fonctionnement lorsque `stderr` est fermé au lancement (sauté sous Windows dans `cli.test.ts` faute de fermeture native du fd 2 dans `spawnSync`, compensé par `PERF-PY-23`).
  - **Boucle différentielle hors contrat ([`contracts/differentiel.ts`](../../FibPolyglotte/contracts/differentiel.ts), 322 lignes)** : isolée du contrat par `HAR-6` (amendement `ADR-0001`), elle teste par défaut **575 entrées** POSIX sur **4 dimensions** (`grammaire` : `421`, `valeurs` : `91`, `environnement` : `56`, `descripteurs` : `7`), précédées d'un témoin interne éprouvé par `53` mutants. Elle regroupe les implémentations par sortie identique sans oracle ni vote majoritaire (codes : `0` sans écart, `1` écart, `2` usage, `3` témoin rouge / erreur technique).
- **`FibGPU/` ([`contracts/feature_map.md`](../../FibGPU/contracts/feature_map.md), [`internal/cli/parse.go`](../../FibGPU/internal/cli/parse.go))** :
  - **Carte de parcours `FM-01` à `FM-28`** rejouée exclusivement sur le **binaire compilé** (`build/fibgpu` ou `build\fibgpu.exe`, jamais `go run`, garanti par l'invariant AST `NoGoRunInContracts`).
  - Sorties contractuelles en ASCII LF ou JSON structuré avec **`schema_version = 1`** (`--json`), encodant les valeurs locales de façon explicite (`cu_delta: 0`, `cu_before: null`, `cu_after: null`, `accelerator: "local"`, `fibcpu_cross_check: true|null`, `parity_ok: true|null`).
  - Règle `stdout` vide sur erreur : absolue en code `2` ; en code `4`, seules deux sous-commandes diagnostiques font exception explicite (`colab doctor` avec `checks` et `colab stop-all` avec `remaining` non vide).

##### Tableau comparatif des codes de sortie et analyse de leur non-harmonisation

| Code | `FibCPU/` (`internal/apperrors/errors.go`) | `FibPolyglotte/` (`CONTEXT.md` / `cli.test.ts`) | `FibGPU/` (`internal/cli/exitcodes.go`) | Harmonisation inter-projets |
|---:|---|---|---|---|
| **`0`** | `ExitSuccess` (calcul réussi) | Succès (`stdout` exact) | `ExitOK` (calcul/vérification/diagnostic OK) | **Commun** aux 3 approches |
| **`1`** | `ExitErrorGeneric` (erreur générique) | *Non utilisé dans le contrat* | *Non utilisé* (toute erreur est classée `2..5`) | Spécifique `FibCPU` |
| **`2`** | **`ExitErrorTimeout`** (`context.DeadlineExceeded`) | **Erreur d'usage / grammaire / borne** | **`ExitUsage`** (usage / options interdites à `0 CU`) | **Divergence majeure** (`timeout` vs `usage`) |
| **`3`** | `ExitErrorMismatch` (divergence `--algo all`) | Discordance entre algorithmes (`--algo all`) | `ExitVerifyFailed` (format FIBC/zstd, preuve, `maxROE`, `Cassini`/`doubling`) | **Commun** (échec d'exactitude / vérification) |
| **`4`** | `ExitErrorConfig` (flags invalides ou `--memory-limit`) | *Non utilisé dans le contrat* | `ExitInfra` (moteur/`fibcalc` absent, RAM/VRAM, FP64 lent, Colab/SSH/ADC) | **Divergence** (`config` vs `infra/ressources`) |
| **`5`** | *Non utilisé* | *Non utilisé* | **`ExitTimeoutOrCanceled`** (`--timeout`, `SIGINT`/`SIGTERM`) | Spécifique `FibGPU` |
| **`130`** | **`ExitErrorCanceled`** (`SIGINT`/`SIGTERM`, convention POSIX `128+2`) | *Hors contrat* | *Non utilisé* (remplacé par `5`) | **Divergence** (`130` vs `5` sur signaux OS) |

**Analyse de la non-harmonisation** : chaque sous-projet ayant été conçu avec son propre contrat historique (`FiboGo`, `FiboPolyGlotte`, puis `FibGPU`), seuls les codes **`0`** (succès) et **`3`** (échec d'exactitude / discordance) partagent une sémantique uniforme. En particulier, un script appelant qui traiterait indifféremment les trois binaires interpréterait à tort un code `2` (timeout dans `FibCPU` mais erreur d'arguments dans `FibPolyglotte` et `FibGPU`) ou un signal d'interruption (`130` vs `5`). Cette divergence est assumée pour préserver l'isolation du monorepo et la rétrocompatibilité des trois suites contractuelles.

##### Pont oracle en lecture seule (`FibGPU` → `FibCPU`)

Unique couplage inter-projets du monorepo, implémenté dans [`FibGPU/internal/oracle/fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go) (`ADR-0001` `D4`) :
- **Résolution locale exclusive** : `fibcalc` tourne toujours sur l'hôte local (jamais sur VM Colab). Chemin par défaut déduit de `os.Executable()` + `filepath.EvalSymlinks` → `<racine FibGPU>/../FibCPU/fibcalc(.exe)` (surchargé par `--fibcpu-bin PATH`, désactivé par `--no-fibcpu`). Absence sans `--no-fibcpu` → code `4` (`0 CU`) avec diagnostic explicite. Dans [`scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh) et [`scripts/check-colab-smoke.sh`](../../FibGPU/scripts/check-colab-smoke.sh), si `../FibCPU/fibcalc` est absent (gitignored), un binaire éphémère est compilé en lecture seule vers `$TMP_DIR/fibcalc` via `go build -C ../FibCPU`.
- **Invocation exclusivement par drapeaux nommés** :
  - Recoupement systématique `mod10e18` (`run` et `verify`) : `fibcalc -n <N> -last-digits 18 -q -machine` (exécuté en mémoire $O(1)$ via le palier `uint64` de `FastDoublingMod`).
  - Parité SHA-256 complète (`verify --parity`, plafonnée à **$N \le 10^8$**, rejetée en code `2` au-delà ou avec `--no-fibcpu`) : `fibcalc -n <N> -algo fast -q -machine`, dont le flux décimal est ré-encodé en `"FIBC"` v1 pour comparer l'empreinte SHA-256.
- **Partage de jeu golden** : `FibGPU/scripts/check-wsl.sh` valide les **26 cas** de [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) en lecture seule, sous garde mécanique `MonorepoIsolation`.

##### Ponts d'outillage externe (`FibGPU`)

1. **Décompression `.fibc.zst` sans dépendance Go** ([`FibGPU/internal/fibc/zstd.go`](../../FibGPU/internal/fibc/zstd.go), `ADR-0001` `D7`) : détection de la magie RFC 8878 (`28 B5 2F FD`), puis appel à `zstd -dc` via le seam `ZstdDecompressor`. Le repli sur `build/fib_flint --decompress-zstd` (`stdin → stdout`, lié à `libzstd` avec vérification xxHash64) n'est déclenché **uniquement sur `exec.ErrNotFound`** (jamais sur erreur de données corrompues, qui sort immédiatement en code `3`). Si aucun outil n'est présent (ex. Windows nu sans `zstd.exe`), sortie propre en code `4`.
2. **Passerelle WSL `google-colab-cli 0.8.1`** ([`FibGPU/internal/colab/`](../../FibGPU/internal/colab/)) : exécution depuis Windows ou WSL Ubuntu 24.04 avec `--auth=adc` placé **avant** la sous-commande (`new`, `ssh`, `stop`, `sessions`, `usage`), `</dev/null` sur les commandes SSH sans `stdin` utile et contrôle du délai HTTP via `COLAB_CLI_REQUEST_TIMEOUT`.
3. **Passerelle interactive Windows `colab-mcp v1.0.1`** ([`FibGPU/docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md), `ADR-0001` `D11`) : lancée côté Windows natif (`uvx git+https://github.com/googlecolab/colab-mcp`, `Python >= 3.13`, transport `ws://localhost`, `UI_CONNECTION_TIMEOUT = 60.0 s`, verrou `asyncio.Lock` → `1013 Server is busy`), configurée uniquement sous la clé `mcpServers.colab-mcp` de `%USERPROFILE%\.gemini\config\mcp_config.json` et auditée par `fibgpu colab doctor --check-mcp` sans exposer aucun autre serveur ni secret.

---

#### 3.4.5 Architecture d'infrastructure (*Infrastructure architecture*)

##### Topologies cibles, conteneurisation et exclusion TPU

| Approche | Systèmes d'exploitation et matériel cibles | Conteneurisation, empaquetage et isolation runtime |
|---|---|---|
| **`FibCPU/` (FibCalc)** | Windows, Linux, macOS, WSL (`go 1.26.1+`). Go pur par défaut ; backend `-tags gmp` sous Linux/WSL (`CGO_ENABLED=1` + `libgmp-dev`) ; repli `-tags purego` hors `go:linkname`. Cibles 32 bits (`386`, `arm`) compilables et testables (`GOARCH=386`) mais non testées en CI ni distribuées (plafond 4 Gio) ; WASI/JS exclu (pile TUI). | **[`FibCPU/Dockerfile`](../../FibCPU/Dockerfile)** (build 2 étapes `CGO_ENABLED=0`, `GOFLAGS=-trimpath`) : étape `builder` sur `golang:1.26-bookworm@sha256:9fdc884aacc3bec89b20ffc69f4bb369c78210e3e4f600387b5128b12c199f81` (délègue à `make build` avec PGO `default.pgo` et `-X`) → étape `runtime` sur `gcr.io/distroless/base-debian12@sha256:fabbf1c0c357a3d42550111351daed089b20a2c954df13ee2fcff60602515e84` (deux **digests d'index OCI multi-arch** `application/vnd.oci.image.index.v1+json` : `amd64`, `arm64/v8`, `arm/v7`, `ppc64le`, `s390x`), embarquant `LICENSE` et `NOTICE` sous `/usr/share/doc/fibcalc/` et exécuté sous `USER nonroot:nonroot`. **[`.devcontainer/devcontainer.json`](../../FibCPU/.devcontainer/devcontainer.json)** : `mcr.microsoft.com/devcontainers/go:1.26-bookworm` + `libgmp-dev build-essential` (`CGO_ENABLED=1`, `remoteUser: vscode`). |
| **`FibPolyglotte/` (Fib)** | Postes locaux Windows 11 (`2026-11-07` : Go 1.26, Rust 1.98, Node 24.20, Python 3.14) et Linux (`2026-10-14` : Go 1.26, Rust 1.97, Node 24.20, Python 3.13 et 3.12.3). Sous Windows sans MSVC : `rustup override set stable-x86_64-pc-windows-gnu` (lié au chemin absolu du dossier). | Pas de conteneur : exécution directe de 4 processus compilés ou isolés via `contracts/lancement.ts` (`.build/fib[.exe]`, `rust/target/release/fib[.exe]` avec `lto = true` et `codegen-units = 1`, `.build/ts/cli.js` sur Node `^22.18`/`>=24.2`, et `python -I -S` sans module `site`). |
| **`FibGPU/`** | Orchestrateur Go : Windows 11 (PowerShell 5.1 strict), Linux, WSL Ubuntu 24.04 (`0 CU` par défaut). Moteur `cpu-flint` : Linux x86-64 AVX2 (`-march=haswell -mavx2 -mfma -fPIC`, GMP `--enable-fat` portable Arrow Lake ↔ Xeon). Moteur `cuda` : GPU NVIDIA fatbinary **`sm_75;sm_80;sm_89;sm_90;sm_120` + PTX `compute_90`** sur CUDA Toolkit `13.0` (`--cudart static`), ou `-arch=native` via `--remote-build`. Cloud : Google Colab opt-in (`--target colab`) via WSL (`T4`, `L4`, `A100`, `G4`, `H100`, `cpu`). | Binaire Go autonome (`build/fibgpu[.exe]`, zéro dépendance) + binaires natifs `build/fib_flint` (lié statiquement `-fPIC` à GMP `6.3.0`, MPFR `4.2.2`, FLINT `3.6.0` dans `$HOME/.cache/fibgpu-deps`) et `build/fib_cuda`. **Exclusion explicite des TPU Colab** (`v5e-1`/`v6e-1`, `ADR-0001` `D12`) : absence de `float64`/`int64` natifs et de premiers NTT 31 bits adaptés au calcul d'un unique $F(n)$ en `batch = 1`. |

##### Dimensionnement RAM / VRAM et gardes matérielles

| Composant | Formule / plafond vérifié | Comportement en dépassement |
|---|---|---|
| **`FibCPU` — `EstimateMemoryUsage(n)`** | Borne haute calibrée `180 × bytesPerFib + 10 Mio` pour $n > 93$ : `~24,9 Mo` ($10^6$), `~159 Mo` ($10^7$), `~1,5 Go` ($10^8$), `~14,6 Go` ($10^9$), `~72,7 Go` ($5 \cdot 10^9$). Plancher `GOMEMLIMIT` = `max(3 × Sys, 2 × EstimateMemoryUsage(n))` (sans écraser une limite explicite utilisateur). | Refus pré-calcul si `--memory-limit` est dépassé (`MemoryError` → code `4`). |
| **`FibGPU` — `cpu-flint` (`fib_check_ram_guard`)** | Pré-vérification $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$ (facteur `10,5 × S`). Auto-threads : plus grande puissance de 2 $\le \min(\text{nproc}, 8)$ ; bascule automatique à `T = 7` dans la plage demi-taille `(144 789 875, 613 493 872]` limbs si `MemAvailable` couvre `10,5 × 7/8` mais pas `10,5`. | Sortie propre avant allocation en code `4` (`ExitInfra`). |
| **`FibGPU` — `cuda-cufft`** | Allocation VRAM bornée par $\min(92\% \text{ libre}, \text{libre} - 1\text{ GiB})$ ; ratio matériel `FP32/FP64 <= 8` (sauf `--allow-slow-fp64`) ; erreur d'arrondi `maxROE < 0,40` et `maxAbsVal < 2^52` (sinon réduction $b \leftarrow b - 1$ jusqu'à `b_min = 10`, `MAX_ROE_RETRIES = 3`). | Rejet pré-vol CLI code `2` sur `T4\|L4\|G4` sans `--allow-slow-fp64`, code `4` sur garde VRAM/ratio côté worker, code `3` sur `maxROE` non fini ou non résolu. |
| **`FibGPU` — `cuda-ntt`** | 2 tampons VRAM *in-place* (`16 × N` octets) + *twiddles* $O(\sqrt{N})$ (`< 2 MiB` à $2^{31}$) + **staging hôte fixe `16 MiB`** (`NTT_HOST_STAGE_BYTES`, `static_assert <= 64 MiB`). Capacité théorique : $N = 2^{31}$ jusqu'à $n \le 1{,}4847 \times 10^{11}$ ; extension mixte radix-3 $N = 3 \cdot 2^{30}$ jusqu'à $n \le 2{,}227 \times 10^{11}$ (`V_alloc ≈ 80,76 Go` = `75,21 GiB`, ciblant `G4` 96 Go). | Rejet propre en code `4` si la VRAM disponible est insuffisante (ex. `3·2^30` refusé sur GPU 80 Go). |

##### Vue d'ensemble des plages d'échelle et mesures vérifiées

<!-- SVG:perf-overview -->
```mermaid
flowchart LR
    R1["Régime 1 : N <= 10^6\nFibPolyglotte (4 langages)\nDémarrage 5..36 ms · Décimal ASCII"]
    R2["Régime 2 : 10^5 .. 10^8\nFibCPU v5.1.0 (Go pur + bigfft)\n0,49 ms (100K) · 58,99 ms (10M) · 881,2 ms (100M)"]
    R3["Régime 3 : N >= 10^8 .. 2,227e11\nFibGPU (cpu-flint · cuda-cufft · cuda-ntt)\nFormat FIBC v1 + preuve < 2 Ko · 3*2^30 (~80,76 Go VRAM)"]
    R1 --> R2 --> R3
```

> **Précaution méthodologique stricte** : les tableaux ci-dessous séparent chaque hôte, système d'exploitation, version de compilateur et protocole de mesure (micro-benchmark Go en mémoire, temps total de processus CLI incluant démarrage et sérialisation décimale, durée `--time`, banc local WSL2 RTX 5080 ou session chaude Colab). Ne jamais agréger ni classer directement des mesures provenant d'hôtes ou de protocoles différents.

###### 1. `FibCPU` `v5.1.0` — Baseline micro-benchmarks et courbe d'échelle (`2026-12-04`, Linux 2 vCPUs)

**Protocole** : `go1.26.1 linux/amd64`, Intel Xeon `2,30 GHz`, `GOMAXPROCS=2`, commit `d861483`, 1 chauffe écartée, `-count=8 -benchtime=3x` (`-count=5 -benchtime=1x` à `100M`). Sources : [`bench-baseline.txt`](../../FibCPU/docs/audits/bench-baseline.txt), [`bench-scale-2026-12.txt`](../../FibCPU/docs/audits/bench-scale-2026-12.txt), [`PERFORMANCE.md`](../../FibCPU/docs/PERFORMANCE.md).

| $N$ | Chiffres décimaux | `FastDoubling` (médiane) | `MatrixExp` (médiane) | `FFTBased` (médiane) |
|---:|---:|---|---|---|
| `100 000` | `20 899` | **493,8 µs** / `10,65 Kio` *(scale : `373,7 µs`)* | `1,052 ms` / `72,99 Kio` | `1,605 ms` / `65,35 Kio` |
| `1 000 000` | `208 988` | **5,885 ms** / `113,1 Kio` *(scale : `6,236 ms`)* | `21,57 ms` / `1,821 Mio` | `7,540 ms` / `1,232 Mio` |
| `10 000 000` | `2 089 877` | **58,99 ms** / `1 010,2 Kio` (`510` allocs) | `143,0 ms` / `15,88 Mio` (`976` allocs) | `60,57 ms` / `1,065 Mio` (`1 474` allocs) |
| `100 000 000` *(scale, n=5)* | `20 898 764` | `881,2 ms` / `425,2 Mio` (`2 142` allocs) | `2,905 s` / `883,3 Mio` (`6 604` allocs) | **825,7 ms** / `418,1 Mio` (`3 232` allocs) |

Gain géomoyen `v5.1.0` (`PERF-00`–`PERF-15`) par rapport à `base-v0.txt` sur la baseline (`100K`/`1M`/`10M`, 9/9 significatifs à $p \le 0{,}001$) : **`−50,49 %` en `sec/op`** (`18,28 ms → 9,051 ms`), **`−71,80 %` en `B/op`** et **`−77,38 %` en `allocs/op`**.

###### 2. `FibCPU` `v5.1.0` — Référence GMP (`2026-12-04`, même hôte Linux 2 vCPUs)

**Protocole** : `libgmp 2:6.3.0+dfsg-2ubuntu6.1`, `-count=8 -benchtime=3x` après chauffe `1x`. Source : [`bench-gmp-2026-12.txt`](../../FibCPU/docs/audits/bench-gmp-2026-12.txt).

| $N$ | `FastDoubling` (Go pur, `FFTThreshold=220k`) | `GMPCalculator` (Takahashi sur `ncw/gmp`) | Ratio `fast / gmp` |
|---:|---|---|---:|
| `1 000 000` | `6,007 ms ± 17 %` (`937,3 Kio` Go) | **3,730 ms ± 7 %** (`176,3 Kio` Go, `18` allocs) | `1,61×` ($p = 0{,}000$) |
| `10 000 000` | `60,30 ms ± 3 %` (`1 018,3 Kio` Go) | **53,43 ms ± 5 %** (`1,657 Mio` Go, `18` allocs) | **`1,13×`** ($p = 0{,}000$) |

*(Note : `B/op` ne mesure que le tas Go, pas les limbs `malloc` de `libgmp` ; `fast` exploite 2 vCPUs alors que `gmp` demeure séquentiel.)*

###### 3. `FibCPU` `v5.1.0` — Binaire CLI PGO, RSS pic et `gc_cycles=0` (`2026-12-04`, même hôte) + relevé historique `v5.0.0`

**Protocole `v5.1.0`** : processus frais par ligne, binaire `-trimpath -pgo=auto` (`default.pgo`), heuristiques par défaut (`Parallelism=16384`, `FFT=220000`). Source : [`mem-baseline-2026-12.txt`](../../FibCPU/docs/audits/mem-baseline-2026-12.txt).

| Commande (`fibcalc -n <N> ...`) | $N = 10\,000\,000$ | $N = 100\,000\,000$ | Observation vérifiée |
|---|---|---|---|
| `-algo fast` (nu) | **0,081 s** / `24,1 Mio` RSS | **0,882 s** / `203,4 Mio` RSS | Calcul + résumé binaire seul |
| `-algo fast -d` (sans `-c`) | **0,088 s** / `24,7 Mio` RSS | **0,892 s** / `203,7 Mio` RSS | Métadonnées $O(1)$ (`FormatScientific128`, `+7–10 ms`) |
| `-algo fast -d -o out.txt` | **0,759 s** / `129,7 Mio` RSS | **18,881 s** / `1 530,2 Mio` RSS | `FormatDecimalFast` unique + `bufio` 256 Kio, SHA-256 = `-q` |
| `-algo fast -q > q.txt` | **0,774 s** / `124,4 Mio` RSS | **16,541 s** / `1 525,2 Mio` RSS | Écriture des `2,09 M` / `20,90 M` chiffres sur `stdout` |
| `--algo all -log-level debug` | **0,321 s** / `91,0 Mio` RSS | **4,811 s** / `883,1 Mio` RSS | **`gc_cycles=0`** sur les 3 calculateurs |

- **Vérification ABBA `-pgo=off` vs `-pgo=auto`** : gain géomoyen CLI de **`−3,02 %`** (`CLI/100M-fast` : `899,7 ms → 883,3 ms`, `−1,83 %`, $p = 0{,}004$, zéro régression).
- **Relevé historique distinct `v5.0.0` (`2026-09-23`, autre hôte et autre code)** : Windows 11, Intel Core Ultra 9 275HX (`24` fils), `go1.27.0 windows/amd64`, `-count=10 -benchtime=1x`, pré-Takahashi ([`bench-scale-2026-09.txt`](../../FibCPU/docs/audits/bench-scale-2026-09.txt)). À $N = 100\,000\,000$ : `FastDoubling` **`193,2 ms ± 11 %`** (`561,5 Mio`), `FFTBased` `272,0 ms ± 3 %` (`347,1 Mio`), `MatrixExp` `351,4 ms ± 19 %` (`1,059 Gio`).

###### 4. `FibPolyglotte` — Temps total Windows 11 (7 scénarios avant → final) et mesures Linux

**Protocole Windows 11** : médianes sur 15 exécutions (`npm run bench -- --runs 15`), temps total du processus en ms (démarrage + calcul + conversion décimale ; la colonne « avant » de Rust lance déjà le binaire, hors `~50 ms` de `cargo run`). Source : [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md).

| Scénario | Go (ms) | Rust (ms) | TypeScript (ms) | Python (ms) |
|---|---:|---:|---:|---:|
| petit (`10`) | `6,1 → 7,2` | `5,8 → 5,5` | `63,8 → 38,1` | `29,3 → 18,7` |
| terme `100000` (`fast`) | `6,7 → 7,3` | `7,0 → 5,9` | `69,2 → 39,6` | `33,9 → 21,3` |
| terme `1000000` (`fast`) | `refusé → 21,8` | `refusé → 29,1` | `refusé → 59,7` | `refusé → 38,1` *(vs `288` sans `Decimal`)* |
| `--algo matrix 100000` | `7,9 → 7,3` | `8,5 → 6,2` | `67,6 → 40,1` | `40,9 → 21,9` |
| `--algo iterative 100000` | `88,1 → 23,0` | `42,2 → 31,7` | `109,6 → 82,9` | `88,2 → 77,2` |
| `--algo all 100000` | `73,5 → 23,8` | `45,4 → 32,5` | `110,1 → 83,1` | `95,3 → 77,0` |
| `--list 10000` | `78,6 → 23,2` | `107,2 → 25,2` | `206,3 → 71,8` | `229,2 → 65,3` |

- **Planchers de démarrage (Windows 11)** : `~5–7 ms` Go/Rust, `~15 ms` Python (`-I -S`), `~36 ms` Node (`.build/ts/cli.js`). Le 8e scénario (`999999`, ajouté le `2026-10-14`) n'a pas de mesure Windows consignée.
- **Mesures Linux complémentaires (autre hôte, non comparables au tableau Windows)** :
  - Durée de calcul `--time 1000000` (médianes sur 7 lancements, [`FibPolyglotte/ts/audit.md`](../../FibPolyglotte/ts/audit.md) § 7.2) : **Go `5,7 ms`**, **Rust `8,1 ms`**, **TypeScript `8,6 ms`**, **Python `31,6 ms`**.
  - Horloge `process.hrtime` en TypeScript (Linux / Node 22.22, A/B apparié 6 tours × 201 lancements, `ADR-0004`) : **`−1,8` à `−2,6 ms`** (`−4,0 %` à `−5,7 %`) au démarrage.
  - Dernier bit impair de `fast` en Go à `999999` (Linux / Go 1.26.0, A/B apparié sur `--time`, [`FibPolyglotte/go/audit.md`](../../FibPolyglotte/go/audit.md) § 7.1) : **`−1,10 ms` (`−15,6 %`)**.

###### 5. `FibGPU` — État consolidé des fiches d'architecture, complément mesuré du `2026-12-08` et capacités non encore mesurées

Pour préserver une traçabilité rigoureuse entre les fiches d'architecture racine ([`approche-3-fibgpu.md`](approche-3-fibgpu.md)) et le rapport d'audit ultérieur livré dans le sous-projet ([`FibGPU/docs/audits/audit-et-bench-2026-12.md`](../../FibGPU/docs/audits/audit-et-bench-2026-12.md), commits `99cf85e` et `876e576`), les deux jalons de vérification et les capacités encore non mesurées sont distingués ci-dessous :

- **Référence consignée dans les fiches d'architecture (`docs/architecture/approche-3-fibgpu.md`)** : porte Go `0 CU` **PASS** sous Windows (`scripts/check.ps1`, couverture **`90,2 %`**, `0 issues` `golangci-lint`, `0` vulnérabilité `govulncheck`) et WSL (`go test -race`, couverture **`91,4 %`** Go 1.27) ; capacités ciblées non mesurées pour les jalons `J0`–`J3` ($n \le 1{,}4847 \times 10^{11}$ en $2^{31}$ ; $n \le 2{,}227 \times 10^{11}$ en $3 \cdot 2^{30}$, `~80,76 Go` VRAM sur `G4` 96 Go ; `docs/audits/j0..j3-*.md` non encore générés).
- **Complément ultérieur vérifié du `2026-12-08` ([`FibGPU/docs/audits/audit-et-bench-2026-12.md`](../../FibGPU/docs/audits/audit-et-bench-2026-12.md), [`FibGPU/README.md`](../../FibGPU/README.md))** :
  - Portes actualisées (`0 CU`) : Windows **`90,4 %`** (`go1.27.4`), WSL `check-wsl.sh` **PASS** **`90,9 %`** (`cpu-flint` statique + `26/26` goldens `FibCPU` + `cuda` fatbinary + `4/4` suites hôte + `4/4` suites GPU RTX 5080), **87/87 constats** résolus et contre-vérifiés (`Builder ≠ Grader`), **28/28** scénarios `FM-01..FM-28`.
  - **Banc local WSL2 (`0 CU`, Core Ultra 9 275HX 24 threads + RTX 5080 Laptop 16 Gio `sm_120`, parité SHA-256 bit-à-bit `1M..10B`)** :

| $N$ | `FibCPU fast` (24 thr., PGO, sans `-d`) `compute / wall` | `FibGPU cpu-flint` (`T=8`) `compute / wall` | `FibGPU cuda-ntt` (RTX 5080) `compute / wall` | `FibGPU cuda-cufft` (`--allow-slow-fp64`) `compute / wall` | RSS hôte `FibCPU` vs `cuda-ntt` |
|---:|---:|---:|---:|---:|---:|
| `1M` | `2,80 / 6,10 ms` | **`1,41 / 3,99 ms`** | `154,80 / 183,06 ms` | `195,35 / 228,24 ms` | `10,8` vs `125,2 MiB` |
| `10M` | `18,14 / 21,25 ms` | **`6,93 / 11,18 ms`** | `172,93 / 213,11 ms` | `225,55 / 261,21 ms` | `27,3` vs `126,9 MiB` |
| `100M` | `116,31 / 122,92 ms` | **`56,70 / 73,50 ms`** | `166,57 / 205,29 ms` | `249,37 / 292,72 ms` | `210,8` vs `137,1 MiB` |
| `1B` | `1 313,33 / 1 355,89 ms` | `523,93 / 650,46 ms` | **`236,11 / 301,81 ms`** (`5,56×` compute) | `484,45 / 562,22 ms` (`max_roe=0,0117`) | `2 702,0` vs `141,4 MiB` (`19,1×`) |
| `10B` | `14 625,24 / 14 860,50 ms` | `6 702,05 / 7 895,98 ms` | **`962,82 / 1 241,27 ms`** (`15,19×` compute) | Rejet propre `exit 4` (`19,56 > 15,78 Go`) | `14 714,3` vs **`141,1 MiB`** (`104,3×`) |

  - **Campagne multi-GPU Google Colab (opt-in, `2,53 CU` consommés sur `15,0 CU`, `0` session orpheline, `FM-22` CPU smoke PASS à `4,41 ms` `compute`)**, médianes session chaude à **$N = 10^{10}$ (`10B`)** : **`A100` `cuda-cufft` natif FP64 `1:2`** = **`780,55 ms`** compute (`10 633,69 ms` wall, `max_roe = 0,0472 < 0,40`, `1,21×` devant `A100 cuda-ntt`), **`A100` `cuda-ntt`** = `944,78 ms` (`10 698,94 ms` wall), **`L4` `cuda-ntt`** = `1 922,67 ms` (`11 856,51 ms` wall, `1,57×` devant `L4 cuda-cufft` `3 013,56 ms`), **`T4` `cuda-ntt`** = `3 218,65 ms` (`13 815,74 ms` wall).
  - **Ce qui demeure non mesuré (capacité de conception uniquement)** : les accélérateurs **`G4`** (`sm_120`, 96 Go) et **`H100`** (`sm_90`) étaient indisponibles sur Colab lors de la campagne (`HTTP 503` / rejet `--high-mem`, `0,00 CU`) ; la plage **`100B..2,227 × 10^11`** en décomposition mixte $3 \cdot 2^{30}$ (`~80,76 Go` VRAM) n'est donc pas encore mesurée sur matériel (couverte uniquement par `test_vram_scale` et présence vérifiée des cubins `sm_90`/`sm_120`), et les rapports formels `docs/audits/j0..j3-*.md`, `ADR-0002` et `ADR-0003` restent à produire.

---

#### 3.4.6 Architecture de sécurité (*Security architecture*)

Bien qu'aucun service réseau ne soit exposé et qu'aucune donnée personnelle ne soit stockée, la sûreté mathématique, la sécurité de la chaîne d'approvisionnement, l'isolation mémoire et l'authentification cloud sont contrôlées de manière explicite.

##### Modèle de menace et limites de garantie (`FibGPU`)

- **Menaces couvertes** : fautes accidentelles de calcul (erreur d'arrondi FP64, retenue, bug de noyau GPU/CPU), corruptions mémoire/RAM/VRAM (basculements de bits), erreurs de transport SSH/tuyau, troncature ou altération de fichier `.fibc(.zst)`, et dépassement involontaire de budget cloud (fuites de VM Colab).
- **Garantie quantitative** : le protocole *commit-then-challenge* à 8 défis premiers aléatoires dans $[2^{62}, 2^{63})$ borne la probabilité de non-détection d'une erreur accidentelle à **$P_{\text{miss}} \le 1{,}60 \times 10^{-72}$** à $n = 10^{10}$ et à **`0`** pour tout basculement d'un bit isolé (`ADR-0001` `D6`).
- **Hors périmètre assumé (worker byzantin)** : le protocole **ne protège pas contre un worker malveillant** qui recalculerait délibérément les résidus de `PROOF` sans cohérence avec un export frauduleux. Pour certifier de façon indépendante un artefact exporté sur disque, l'opérateur doit exécuter **`fibgpu verify`** (qui relit le fichier `.fibc(.zst)` localement, recalcule SHA-256, `top18_digits`, `mod10e18`, les 8 résidus modulaires et recoupe `FibCPU`, avec `--parity` jusqu'à $N \le 10^8$).

##### Cryptographie, tirage des défis et primalité

- **Entropie et tirage uniforme** ([`FibGPU/internal/oracle/primes.go`](../../FibGPU/internal/oracle/primes.go)) : les 8 défis de `CHALLENGE` sont générés par **échantillonnage par rejet** à l'aide de `crypto/rand` + `big.Int.ProbablyPrime(0)` dans $[2^{62}, 2^{63})$.
- **Exclusion des 36 `ForbiddenPrimes`** : évite toute collision algébrique avec les bases internes des moteurs — les **2 premiers CUDA NTT** ($p_1 = 2^{64}-2^{32}+1$, $p_2 = 2^{64}-2^{34}+1$), le **premier d'auto-contrôle** ($2^{61}-1$) et les **33 premiers FLINT `fft_small`** ($< 2^{50}$).
- **Vérification côté worker** : les workers natifs (`cpu-flint` et `cuda`) contrôlent la primalité des 8 défis reçus via **Miller–Rabin 64 bits déterministe à 7 bases (Sinclair 2011)** et rejettent tout défi composite ou hors borne en code `2` (mappé en `3` par l'orchestrateur).

##### Intégrité des artefacts

- **Empreintes et sommes de contrôle** : SHA-256 canonique sur le flux `"FIBC"` v1 décompressé ; somme **xxHash64** obligatoire (`ZSTD_c_checksumFlag = 1`) sur tout cadre `--zstd`.
- **Atomicité d'écriture** : renommage atomique exclusivement post-`PROOF` (`FibGPU`), et écriture atomique en fichier temporaire `0600` + `renameAtomic` pour `~/.fibcalc_calibration.json` (`FibCPU`).

##### Sécurité de la chaîne d'approvisionnement (*Supply chain*)

| Contrôle | Mécanisme vérifié | Limite documentée |
|---|---|---|
| **Minimisation des dépendances** | `FibGPU` : **`0` dépendance Go tierce** verrouillée mécaniquement (`ZeroThirdPartyDeps`, absence de `go.sum`). `FibPolyglotte` : `0` dépendance runtime en Go, TS et Python (`num-bigint 0.5.1` + 3 transitives en Rust). | `FibCPU` conserve des dépendances tierces ciblées (Bubble Tea, `gopsutil/v4`, `gopter`, `ncw/gmp` sous tag). |
| **Analyse vulnérabilités & SAST** | `govulncheck@v1.7.0` (**`0` vulnérabilité atteignable**) et `golangci-lint@v2.15.0` (21 linters, **`0` finding/issue**) dans `FibCPU` et `FibGPU`, plus `gosec@v2.30.0` (`make security` dans `FibCPU`). | Aucun linter statique configuré dans `FibPolyglotte` `check:py`. |
| **Épinglage unique `scripts/tools.env`** | Outils Go invoqués par `go run <pkg>@<version>` ([`FibCPU/scripts/tools.env`](../../FibCPU/scripts/tools.env), [`FibGPU/scripts/tools.env`](../../FibGPU/scripts/tools.env)) ; rejet mesuré de la directive `go.mod tool` (`ADR-0012` D1 : elle gonflait le graphe de 201 à 450 modules et modifiait `gopsutil/v4`). Dans `FibGPU`, les archives sources natives (`GMP 6.3.0`, `MPFR 4.2.2`, `FLINT 3.6.0`, `M4 1.4.19`) sont vérifiées par **SHA-256** avant extraction. | Les mises à jour de version dans `tools.env` sont manuelles. |
| **Durcissement conteneur (`FibCPU`)** | [`FibCPU/Dockerfile`](../../FibCPU/Dockerfile) : base minimale `gcr.io/distroless/base-debian12`, deux étapes épinglées par **digest d'index OCI multi-arch** (`SEC-04`), exécution sans privilège **`USER nonroot:nonroot`**, copie obligatoire de `LICENSE` et `NOTICE` (BSD-3-Clause `bigfft`). | Limites explicitement documentées dans le `Dockerfile` : **aucun Dependabot ni Renovate** ne rafraîchit ces digests (risque d'obsolescence silencieuse), et `apt-get install make` dans l'étape `builder` empêche de revendiquer un build reproductible au bit près. |

##### Sûreté mémoire, paniques et exécution

- **`go:linkname` + repli `-tags purego` (`FibCPU`)** : [`internal/bigfft/arith_decl.go`](../../FibCPU/internal/bigfft/arith_decl.go) lie 6 routines internes de `math/big` (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `addMulVVW`) avec `//go:noescape` ; le risque de rupture lors d'une future version Go est mitigé par [`arith_purego.go`](../../FibCPU/internal/bigfft/arith_purego.go) sous `-tags purego`.
- **Séparation des paniques (`FibCPU` `ADR-0002`)** : les fonctions publiques de `internal/bigfft` convertissent les violations de préconditions externes en `error` mais laissent **re-paniquer** toute violation d'invariant interne de réduction modulaire Fermat.
- **Gardes anti-OOM, anti-ROE et anti-débordement** : `--memory-limit` (`EstimateMemoryUsage`) et plancher `GOMEMLIMIT` non destructif dans `FibCPU` ; `V_ram <= 0,90 MemAvailable` dans `cpu-flint` ; `maxROE < 0,40`, `maxAbsVal < 2^52`, `perfRatio <= 8` et garde VRAM dans `cuda-cufft` ; plafond JSONL `2 048` octets + `DisallowUnknownFields()` et validation stricte d'entiers non signés dans `FibGPU`.

##### Authentification cloud et protection contre les fuites (`FibGPU` Colab)

- **ADC 4 scopes minimaux** : `google-colab-cli` est invoqué exclusivement avec `--auth=adc` sur les **4 scopes exacts** (`openid`, `cloud-platform`, `userinfo.email`, `colaboratory`), évitant le mode `oauth2` sujet aux blocages D-Bus/keyring sous WSL.
- **Clé SSH `ed25519` obligatoire** : `X-Colab-Ssh-Pubkey` rejette `ssh-rsa` en HTTP 400 ; `colab doctor` valide la présence de la clé `ed25519`.
- **Confidentialité `mcp_config.json` et actions destructives** : `fibgpu colab doctor --check-mcp` inspecte uniquement la clé `mcpServers.colab-mcp` de `%USERPROFILE%\.gemini\config\mcp_config.json` sans lire ni afficher d'autres serveurs ou jetons ; `colab stop-all` exige `--yes` hors TTY (code `2` sinon).

---

### 3.5 Livraison et déploiement de la solution (*Solution delivery*)

Le monorepo n'impose aucun système de build unifié à la racine : chaque sous-projet conserve sa propre chaîne de construction, ses artefacts et ses portes qualité locales autonomes.

#### Chaînes de construction par approche

| Sous-projet | Commandes de build vérifiées | Artefacts produits | Particularités de compilation |
|---|---|---|---|
| **`FibCPU/`** | `go build -o fibcalc[.exe] ./cmd/fibcalc`<br>`make build` / `make build-pgo`<br>`make build-gmp` (`-tags gmp`)<br>`go build -tags purego ./...`<br>`docker build -t fibcalc:local .` | Binaire autonome `fibcalc` (`./build/fibcalc`), image Docker `distroless` multi-arch. | `-trimpath -pgo=auto` consomme [`cmd/fibcalc/default.pgo`](../../FibCPU/cmd/fibcalc/default.pgo) (`411,16 s` CPU, `2026-12-04`) ; version injectée via `-ldflags -X` ; `Makefile` unique source de vérité (`STR-02`). |
| **`FibPolyglotte/`** | Piloté par [`contracts/lancement.ts`](../../FibPolyglotte/contracts/lancement.ts) lors de `npm run check` / `contract` / `bench` : Go (`go build`), Rust (`cargo build --release`), TS (`tsc -p tsconfig.build.json`), Python (aucun build, `python -I -S`). | `.build/fib[.exe]`, `rust/target/release/fib[.exe]`, `.build/ts/cli.js` (et révisions extraites dans `.build/revisions/<sha>`). | `rust/Cargo.toml` active `lto = true` et `codegen-units = 1` (`~15 %` plus rapide au démarrage et sur `matrix`) ; TS compilé vers JS pour éviter le dépouillement de types au lancement ; `go run` évité (écrase les codes non nuls en `1`). |
| **`FibGPU/`** | `go build -trimpath -o build/fibgpu[.exe] ./cmd/fibgpu` (`make build`)<br>`bash scripts/build-flint-wsl.sh`<br>`bash scripts/build-cuda-wsl.sh` (ou `--remote-build` Colab) | `build/fibgpu[.exe]`, `build/fib_flint` (statique PIC AVX2), `build/fib_cuda` (fatbinary CUDA `13.0`). | `build-flint-wsl.sh` télécharge avec contrôle SHA-256 (`tools.env`) et compile en statique `-fPIC` GMP `6.3.0` (`--enable-fat`), MPFR `4.2.2` et FLINT `3.6.0` (`--enable-avx2`) + contrôle `ldd`/`nm` (`check-static`). `build-cuda-wsl.sh` génère `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90` avec `--cudart static`. |

#### Matrice exhaustive des portes qualité locales

| Sous-projet | Porte qualité | Environnement | Coût CU | Étapes bloquantes vérifiées | Indicateurs & couverture vérifiés |
|---|---|---|---:|---|---|
| **`FibCPU/`** | [`scripts/check.sh`](../../FibCPU/scripts/check.sh) | Linux / macOS / WSL | `0 CU` | 7 étapes : `go build ./...`, `go vet ./...`, `go test -race -shuffle=on -count=1 -coverprofile`, étape **`3b` `-tags gmp`** (bloquante si `gmp.h` présent, sinon `SKIP`), `golangci-lint@v2.15.0` (21 linters + `gofmt`), plancher couverture `>= 90,0 %`, `govulncheck@v1.7.0`. | **93,3 %** (`2026-12-04`, `go1.26.1` ; `94,3 %` `2026-11-07` Win), `140` `*_test.go`, `26` goldens, `4` propriétés `gopter`, `7` fuzzers, `47` arêtes `arch_test.go`, `0` finding, `0` CVE. |
| **`FibCPU/`** | [`scripts/check.ps1`](../../FibCPU/scripts/check.ps1) | Windows (PS 7) | `0 CU` | Même chaîne hors étape `3b` GMP ; active `-race` automatiquement si `CGO_ENABLED=1` et `gcc`/`clang` sur `PATH`. | Identique hors `calculator_gmp.go` et sous-processus `test/e2e` (angles morts documentés). |
| **`FibPolyglotte/`** | `npm run check` (`check:go`, `check:rust`, `check:ts`, `check:py`) | Windows 11 / Linux | `0 CU` | `go vet` + `go test` + contrat Go ; `cargo clippy --all-targets -- -D warnings` + `cargo test` + contrat Rust ; `tsc --noEmit` + `node --test` + contrat TS ; `python -m unittest` + contrat Python *(sans linter statique Python)*. | **Vert** Win 11 (`2026-11-07`) et Linux (`2026-10-14`). **414 tests** contrat, **70 gardes `PERF`**, **57/64 mutants tués**, `0` erreur de calcul (audit 8 dimensions, 233 constats / 36 réfutés). |
| **`FibPolyglotte/`** | `npm run contract`, `npm run differentiel`, `npm run bench` | Windows 11 / Linux | `0 CU` | `contract` : compile Go/Rust/TS et rejoue les 414 tests ; `differentiel` : 575 entrées hors contrat + témoin 53 mutants ; `bench` : 8 scénarios ou A/B `--contre REF` (100 paires par défaut). | `CLI-V04` et dimension `descripteurs` sautés sous Windows (`PERF-PY-23` compense). |
| **`FibGPU/`** | [`scripts/check.ps1`](../../FibGPU/scripts/check.ps1) | Windows (PS 5.1) | `0 CU` | `go build`, `go list -m all` (`1` module), build `build\fibgpu.exe`, `go vet`, `go test -shuffle=on -count=1` (`-race` si CGO), `arch_test` + `invariants_test`, 6 vecteurs `.fibc`, `golangci-lint@v2.15.0`, couverture `>= 90,0 %` (`InvariantCulture`), `govulncheck@v1.7.0`. | **PASS** : `90,2 %` (référence `approche-3-fibgpu.md`) / **`90,4 %`** (`2026-12-08`, `go1.27.4`), `0` issue, `0` CVE, `9` paquets/`9` arêtes, `9` invariants. |
| **`FibGPU/`** | [`scripts/check.sh`](../../FibGPU/scripts/check.sh) (`make check`) | Linux / WSL | `0 CU` | Même chaîne Go avec `-race` obligatoire + sonde `stderr` fermé (`./build/fibgpu --version 2>&-`, zéro CR). | **PASS** : `91,4 %` (référence `approche-3-fibgpu.md`) / **`90,9 %`** (`2026-12-08`), `0` issue, `0` CVE. |
| **`FibGPU/`** | [`scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh) (`make check-wsl`) | WSL Ubuntu 24.04 | `0 CU` | `check.sh`, build statique `cpu-flint` + `test` + `test-mpn64`, parité SHA-256 `FibCPU` (`0..10^7`), `--zstd` + `--export-dec` (`1000`), `26/26` `fibonacci_golden.json`, build/tests `cuda` si `nvcc` présent (hôte + GPU), `colab doctor`, contrôle isolation `../FibCPU` / `../FibPolyglotte`. | **PASS** (`2026-12-08`, RTX 5080 : `4/4` suites hôte + `4/4` suites GPU, `colab doctor` `6/6 OK`, `87/87` constats audit résolus). |
| **`FibGPU/`** | [`scripts/check-colab-smoke.sh`](../../FibGPU/scripts/check-colab-smoke.sh) | WSL Ubuntu 24.04 *(opt-in)* | `~0,002–0,005 CU` | Pré-vol `colab doctor --json`, calcul certifié $F(10^6)$ sur Colab CPU (`bitlen=694 241`, `num_limbs=10 848`, `top18_digits=195328212870775773`) recoupé avec `FibCPU`, assertion `sessions_after == sessions_before` (`0` orphelin) et `cu_delta >= 0`. | **PASS** (`2026-12-08`, `FM-22`, `compute = 4,41 ms`, `0` orphelin, `cu_delta = 0,0000`). |

#### Lacune CI GitHub Actions racine et feuille de route des jalons `J0`–`J3`

1. **Absence de CI GitHub Actions active à la racine** : [`FibCPU/.github/workflows/ci.yml`](../../FibCPU/.github/workflows/ci.yml) provient du dépôt `FiboGo` et **ne s'exécute pas dans `agbruneau/Fibonacci`** (GitHub ne lit que `.github/workflows/` à la racine). Ni `FibPolyglotte/` ni `FibGPU/` ne possèdent de workflow CI dans ce dépôt. Toute intégration continue repose donc actuellement sur l'exécution locale des portes ci-dessus.
2. **Feuille de route et statut des jalons natifs `FibGPU` (`J0`–`J3`)** :
   - Les jalons planifiés dans [`ADR-0001`](../../FibGPU/docs/adr/0001-architecture.md) couvrent `J0` (socle Go + `cpu-flint` + `GATE-J0`, plafond `0,50 CU`), `J1` (`cuda-cufft` FP64, plafond `5,00 CU`), `J2` (`cuda-ntt` déterministe 2×64 bits + CRT, plafond `12,00 CU`) et `J3` (extension mixte `3·2^30`, export streamé Colab et synthèse finale, plafond `7,50 CU`).
   - La campagne du `2026-12-08` ([`audit-et-bench-2026-12.md`](../../FibGPU/docs/audits/audit-et-bench-2026-12.md)) a validé en local (`1M..10B` sur RTX 5080 + AVX2) et sur Google Colab (`T4`, `L4`, `A100`, `FM-22`, `2,53 CU`) les trois moteurs et l'export streamé `.fibc.zst`.
   - **Restent à finaliser** : la clôture formelle des jalons `J0`–`J3` (passage d'`ADR-0001` de *Proposed* à *Accepted*, publication d'`ADR-0002` et `ADR-0003` et des rapports dédiés si maintenus), la synchronisation des fiches `docs/architecture/approche-3-fibgpu.md` et `presentation.html` avec les résultats du `2026-12-08`, et l'exécution effective sur **`G4` (96 Go)** / **`H100`** dès disponibilité backend pour mesurer la plage `100B..2,227 × 10^11` en $3 \cdot 2^{30}$.

---

### 3.6 Gestion opérationnelle et cycle de vie (*Solution management*)

#### Gouvernance des décisions architecturales (20 ADR)

Le dépôt maintient **20 ADR** répartis par sous-projet (inventaire exhaustif en [Annexe C](#annexe-c--registre-complet-des-20-adr)) :
- **`FibCPU/` (`15` ADR, `0001`–`0015`)** : maturité la plus élevée, traçant chaque arbitrage majeur et chaque piste rejetée sur preuve (`DynamicThresholdManager` abandonné dans `ADR-0013` D1, `C.mpz_fib_ui` et `go.mod tool` écartés), adossée aux dix campagnes archivées dans [`FibCPU/docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md).
- **`FibPolyglotte/` (`4` ADR, `0001`–`0004`, dont `0003` remplacée par `0004`)** : appuyée sur le glossaire normatif [`CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), le journal d'expérience [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md) et les errata vérifiés (§ 7 des quatre `audit.md`).
- **`FibGPU/` (`1` ADR `0001-architecture.md`, `D1`–`D13`, statut *Proposed*)** : gouverné par la discipline de vérification `IA-R1`–`IA-R5` (preuves exécutables, rejeu compilé `feature_map.md`, séparation *Builder ≠ Grader* à contexte vierge, matrice *One-Way / Two-Way Doors* et plafond anti-*slop* de 2 itérations sans nouveau contrôle déterministe).

#### Observabilité, diagnostic et maîtrise des coûts en exploitation

- **`FibCPU/` (observabilité temps réel et auto-réglage)** :
  - **TUI Bubble Tea non-STW** (`internal/tui`) : échantillonne `runtime/metrics` toutes les `500 ms` et mesure l'hôte via `gopsutil/v4`. Une garde AST interdit `runtime.ReadMemStats` dans `memory/` et `tui/` afin d'éliminer toute pause *stop-the-world* parasite.
  - **Gestionnaire GC (`GCController`)** : modes `auto` (défaut $n \ge 10^6$, pas de `runtime.GC()` final pour garder les pools chauds), `aggressive` et `disabled` ; refcount global concurrency-safe (`ADR-0005`) ; journalisation structurée `*slog.Logger` sur `stderr` (`--log-level`, JSON sans horodatage sous `--machine`).
  - **Calibration v5 (`168h`) et PGO** : `--auto-calibrate` applique l'escalade à 3 paliers (profil v5 valide → `FastStrategy` budget `400 ms` / 7 itérations / `Confidence >= 0.5` → `CompleteStrategy`) ; `make pgo-profile` régénère `cmd/fibcalc/default.pgo` (`−3,02 %` géomoyen mesuré).
- **`FibPolyglotte/` (métrologie différentielle et anti-régression)** :
  - **Banc A/B apparié (`npm run bench -- --contre REF`)** : extrait la révision git cible dans `.build/revisions/<sha>` (supportant le sous-dossier `FibPolyglotte/` du monorepo, gardé par `HAR-8`), alterne A et B sur **100 paires par défaut** (nombre pair obligatoire annulant l'effet d'ordre) et calcule la médiane des écarts `B - A` ; `--nettoyer` détache les jonctions `node_modules` avant purge.
  - **Boucle différentielle (`npm run differentiel`)** : recherche systématique de divergences comportementales sur `575` entrées / 4 dimensions sans oracle.
- **`FibGPU/` (diagnostic cloud et garde-fous CU)** :
  - **`fibgpu colab doctor [--json] [--check-mcp]`** : exécute 6 contrôles WSL (`wsl`, `colab_cli`, `ssh_key`, `adc_scopes`, `sessions_usage`, `wsl_build_tools`) + le 7e contrôle Windows natif `colab-mcp` (`0 CU`).
  - **`SessionGuard`** ([`FibGPU/internal/colab/guard.go`](../../FibGPU/internal/colab/guard.go)) : armé **avant** `colab --auth=adc new -s <name>` (hors `--session` réutilisée et `--keep`), protégé par `sync.Once`, exécute `colab --auth=adc stop -s <name>` sous `context.WithTimeout(context.WithoutCancel(ctx), 30s)` même après `SIGINT`/`SIGTERM` ou `--timeout` (défaut `15m`).
  - **Nettoyage d'urgence (`colab stop-all`)** : libère les sessions actives et orphelines `[?]` (`--yes` obligatoire hors TTY).
  - **Plafonds budgétaires CU (`ADR-0001` `D12`)** : `0,50 CU` (`J0`), `5,00 CU` (`J1`), `12,00 CU` (`J2`), `7,50 CU` (`J3`) — somme `25,00 CU` (**alerte humaine à `25,00 CU`**, **arrêt dur à `30,00 CU`**). La campagne multi-GPU du `2026-12-08` a consommé `2,53 CU` (`active_assignments = 0`, `0` orphelin).

#### Dette technique, limites d'intégration du monorepo et pistes d'évolution prioritaires

| Catégorie | Constat vérifié | Piste d'évolution prioritaire |
|---|---|---|
| **Intégration CI monorepo** | Aucun `.github/workflows/` à la racine ; `FibCPU/.github/workflows/ci.yml` est inactif ici. | Ajouter un workflow racine GitHub Actions filtré par chemins (`FibCPU/**`, `FibPolyglotte/**`, `FibGPU/**`) exécutant uniquement les portes **`0 CU`** (`FibCPU/scripts/check.sh`, `FibPolyglotte` `npm run check`, `FibGPU/scripts/check.sh`). |
| **Synchronisation documentaire** | Décalage ponctuel entre `docs/architecture/approche-3-fibgpu.md` (état pré-campagne `90,2 %`/`91,4 %`, `J0`–`J3` non exécutés) et `FibGPU/docs/audits/audit-et-bench-2026-12.md` (`90,4 %`/`90,9 %`, banc `1M..10B` local + Colab `2,53 CU`). | Mettre à jour `approche-3-fibgpu.md`, `analyse-comparative-et-decision.md` et `presentation.html` après clôture formelle d'`ADR-0001` → *Accepted* et publication d'`ADR-0002`/`0003`. |
| **Historique et issues distribués** | Les commits d'origine (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), tags `v3.0.0`–`v5.0.0`, `PRD.md` et issues `agbruneau/Fib#…` vivent dans les dépôts historiques. | Conserver les liens traçables documentés dans les `README.md` et `HISTORY.md` (aucune réécriture d'historique requise). |
| **Coûts de maintenance par approche** | `FibCPU` : suivi manuel des digests Docker et de `go:linkname`. `FibPolyglotte` : duplication ×4, `70` gardes internes `PERF-*`, absence de linter Python et A/B `--contre` limité au temps total (pas `--time`). `FibGPU` : analyseur CLI manuel (`994` lignes), build statique FLINT `3.6.0`, indisponibilité Colab `G4`/`H100` pour `100B..2,227 × 10^11`. | (1) Ajouter un linter Python (`ruff`/`mypy`) dans `FibPolyglotte` `check:py` et étendre `--contre REF` à `--time` ; (2) ajouter un export/lecture `"FIBC"` v1 optionnel dans `FibCPU` pour supprimer le goulot décimal (`16,5–18,9 s` à $10^8$) lors de `fibgpu verify --parity` ; (3) exécuter le jalon `100B..2,227 × 10^11` dès disponibilité `G4`/`H100`. |

---

### 3.7 Annexes (*Appendix*)

#### Annexe A — Synthèse comparative transversale et synergies

##### Convergences et divergences structurantes

| Axe | Convergences vérifiées | Divergences assumées |
|---|---|---|
| **Algorithmique** | Convergence sur le **Fast Doubling de Takahashi / GMP à 2 carrés par bit** + réduction du dernier bit en 1 produit (`FibCPU`, `FibPolyglotte` Go/Rust/Py, et les 3 moteurs de `FibGPU`). | `FibPolyglotte` TS emploie **Lucas** (1 produit + 1 carré) pour `BigInt` V8 ; `FibCPU` ajoute `matrix` Strassen-Winograd, `fft`, `gmp` et `-last-digits K` ; `FibGPU` décline Takahashi sur 3 architectures matérielles (`mpn` AVX2, `cuFFT` FP64, `NTT` 2×64 bits). |
| **Gestion de la base 10** | Reconnaissent toutes le mur asymptotique $O(M(B)\log B)$ de la sérialisation décimale. | `FibPolyglotte` garde la base 10 dans le chemin critique jusqu'à $10^6$ (`Decimal`, limbes $10^{18}$/$10^4$) ; `FibCPU` la rend paresseuse (`FormatScientific128` $O(1)$) ; `FibGPU` l'évacue au profit de `"FIBC"` v1. |
| **Discipline architecturale** | Refus de toute vérification tautologique ; gardes d'architecture exécutables (`arch_test.go` dans `FibCPU` et `FibGPU`, `HAR-6` et `70` `PERF-*` dans `FibPolyglotte`). | Clean Architecture 22 paquets / 47 arêtes (`FibCPU`) vs 4 bases isolées à 2 *seams* (`FibPolyglotte`) vs orchestrateur zéro dépendance 9 paquets / 9 arêtes + workers C/CUDA (`FibGPU`). |
| **Outillage & contrat CLI** | Analyse manuelle de `argv` et sonde `stderr` fermé (`2>&-`) partagées entre `FibPolyglotte` et `FibGPU` ; épinglage `scripts/tools.env` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`) et plancher `>= 90,0 %` partagés entre `FibCPU` et `FibGPU`. | Codes de sortie non harmonisés (seuls `0` et `3` communs) ; `FibCPU` utilise `internal/config` (cascade flags/`FIBCALC_*`/JSON v5) + TUI Bubble Tea. |

##### Transferts de motifs vérifiés et synergies

- **Synergies existantes dans le dépôt** :
  1. **Pont oracle en lecture seule `FibGPU` → `FibCPU`** (`-last-digits 18 -q -machine`, `verify --parity` $N \le 10^8$, et lecture des `26` goldens `fibonacci_golden.json` dans `check-wsl.sh`), protégé par `MonorepoIsolation`.
  2. **Capitalisation d'ingénierie** : bijection d'imports `internal/arch_test.go` (`FibCPU` → `FibGPU`), épinglage `scripts/tools.env` (`FibCPU` → `FibGPU`), grammaire CLI manuelle et sonde `2>&-` (`FibPolyglotte` → `FibGPU`), récurrence Takahashi 2 carrés (partagée sur les trois laboratoires).
- **Synergies potentielles identifiées** :
  1. **Workflow CI GitHub Actions racine `0 CU`** filtré par chemins pour unifier la détection de régression sans coupler les builds.
  2. **Pont optionnel `"FIBC"` v1 dans `FibCPU`** pour accélérer `fibgpu verify --parity` au-delà du mur décimal à $10^8$.
  3. **Rapprochement métrologique** : linter Python + A/B `--time` dans `FibPolyglotte`, et actualisation croisée des fiches d'architecture racine avec les mesures `FibGPU` vs `FibCPU` (`1M..10B`) consignées dans `audit-et-bench-2026-12.md`.

---

#### Annexe B — Guide et matrice de décision opérationnels

<!-- SVG:decision-flow -->
```mermaid
flowchart TD
    Q1{"Quel est l'objectif principal ?"}
    Q1 -- "Comparer plusieurs langages sous un contrat strict ou étudier une méthode TDD/polyglotte" --> R2["Choisir FibPolyglotte/ (Fib)"]
    Q1 -- "Calculer F(n) localement jusqu'à N <= 10^8 (CLI, TUI, modulaire, 100 % Go)" --> R1["Choisir FibCPU/ (FibCalc)"]
    Q1 -- "Viser N >= 10^8 jusqu'à 2,227e11 avec format binaire FIBC, preuve < 2 Ko, AVX2 ou CUDA" --> Q2{"Avez-vous besoin d'un déploiement Go pur immédiat sans chaîne native C/CUDA ?"}
    Q2 -- "Oui, poste local autonome jusqu'à N = 10^8" --> R1B["Utiliser FibCPU/ maintenant (jusqu'à N = 10^8)"]
    Q2 -- "Non, exécution Linux AVX2 / GPU NVIDIA local ou Colab opt-in" --> R3["Choisir FibGPU/ (check-wsl.sh, moteurs natifs et campagne Colab opt-in)"]
```

| Scénario d'usage | Approche recommandée | Justification technique | Commande de démarrage vérifiée |
|---|---|---|---|
| **Calcul local rapide jusqu'à $N \le 10^8$ (binaire Go autonome)** | **`FibCPU/` (FibCalc)** | `0,882 s` nu à $10^8$ (2 vCPUs Linux), `1,13×` de `libgmp` à $10^7$, `-d` en $O(1)$, TUI Bubble Tea et `gc_cycles=0`. | `cd FibCPU && go build -o fibcalc ./cmd/fibcalc && ./fibcalc -n 1000000 -algo fast` |
| **Extraire les $K$ derniers chiffres d'un très grand $F(n)$** | **`FibCPU/` (`-last-digits K`)** | Moteur modulaire à 3 paliers en mémoire $O(K)$ (`uint64` 0 alloc pour $K \le 18$, Barrett `bigfft` pour $K > 50\,000$). | `cd FibCPU && ./fibcalc -n 100000000 -last-digits 18 -q -machine` |
| **Étudier la Clean Architecture Go, PGO, arène et GC non-STW** | **`FibCPU/` (FibCalc)** | 22 paquets / 47 arêtes verrouillées, 15 ADR, `default.pgo`, calibration v5 et porte `check.sh`/`check.ps1` (`93,3 %`). | `cd FibCPU && bash scripts/check.sh` *(ou `pwsh scripts/check.ps1`)* |
| **Comparer Go, Rust, TypeScript et Python sous contrat CLI strict** | **`FibPolyglotte/` (Fib)** | 0 code partagé, 414 tests octet-pour-octet, oracle Binet (`b000045.txt`), 70 gardes `PERF`, boucle différentielle `575` entrées. | `cd FibPolyglotte && npm run check` |
| **Mesurer le temps de réponse CLI bout-en-bout (démarrage + décimal)** | **`FibPolyglotte/` (Fib)** | Banc 8 scénarios et protocole A/B apparié alterné en nombre pair (`--contre REF`, 100 paires). | `cd FibPolyglotte && npm run bench -- --runs 15` |
| **Certifier un $F(n)$ massif ($10^8 \le n \le 10^{10}$ mesuré, cible $2{,}227 \times 10^{11}$) en binaire** | **`FibGPU/`** | Format `"FIBC"` v1 (+ `--zstd`), preuve `< 2 Ko` ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$), `cpu-flint` AVX2 et `cuda-ntt` (`141,1 MiB` RAM hôte à $10^{10}$). | `cd FibGPU && make build && ./build/fibgpu verify --no-fibcpu contracts/fib_94.fibc` |
| **Exécuter sur GPU local ou Google Colab opt-in avec garde-fous CU** | **`FibGPU/` (`--target local\|colab`)** | `0 CU` par défaut, `SessionGuard` anti-orphelins, `colab doctor`, déploiement SHA-256 et plafonds `25/30 CU` (TPU exclus). | `cd FibGPU && ./build/fibgpu colab doctor` *(ou `.\build\fibgpu.exe colab doctor --check-mcp` sous Windows)* |

---

#### Annexe C — Registre complet des 20 ADR

Le monorepo contient exactement **20 ADR** (`15` dans `FibCPU/`, `4` dans `FibPolyglotte/`, `1` dans `FibGPU/` ; le fichier gabarit [`FibCPU/docs/adr/0000-template.md`](../../FibCPU/docs/adr/0000-template.md) est exclu du décompte).

| # | Approche | ID | Titre exact vérifié sur disque | Date | Statut vérifié | Lien |
|---:|---|---|---|---|---|---|
| 1 | `FibCPU` | `ADR-0001` | Sort de `DynamicThresholdManager` vs `internal/calibration/` | `2026-05-21` | `Superseded by ADR-0013` *(origine : Accepted)* | [`0001-dtm-decision.md`](../../FibCPU/docs/adr/0001-dtm-decision.md) |
| 2 | `FibCPU` | `ADR-0002` | Stratégie `recover()` dans `bigfft` | `2026-05-21` | `Accepted` | [`0002-recover-strategy.md`](../../FibCPU/docs/adr/0002-recover-strategy.md) |
| 3 | `FibCPU` | `ADR-0003` | Globaux `bigfft` mutables → `atomic.Int64` | `2026-05-21` | `Accepted` | [`0003-globals-vs-context.md`](../../FibCPU/docs/adr/0003-globals-vs-context.md) |
| 4 | `FibCPU` | `ADR-0004` | Décisions de backlog formelles post-hardening | `2026-05-21` | `Accepted` | [`0004-backlog-decisions.md`](../../FibCPU/docs/adr/0004-backlog-decisions.md) |
| 5 | `FibCPU` | `ADR-0005` | Contrôle GC concurrency-safe (refcount package-level) | `2026-05-28` | `Accepted` | [`0005-gc-control-concurrent.md`](../../FibCPU/docs/adr/0005-gc-control-concurrent.md) |
| 6 | `FibCPU` | `ADR-0006` | Annulation de la récursion FFT — report au token par-appel (FFTContext) | `2026-05-28` | `Accepted` *(annoté 2026-09-04 : sans échéance)* | [`0006-fft-recursion-cancellation.md`](../../FibCPU/docs/adr/0006-fft-recursion-cancellation.md) |
| 7 | `FibCPU` | `ADR-0007` | SA6002 (`sync.Pool.Put` de slice) — décision mesurée | `2026-05-28` | `Accepted` | [`0007-pool-pointer-vs-value.md`](../../FibCPU/docs/adr/0007-pool-pointer-vs-value.md) |
| 8 | `FibCPU` | `ADR-0008` | Audit de refactorisation 2026-06 — candidats rejetés après vérification | `2026-06-09` | `Accepted` | [`0008-audit-2026-06-rejected-candidates.md`](../../FibCPU/docs/adr/0008-audit-2026-06-rejected-candidates.md) |
| 9 | `FibCPU` | `ADR-0009` | Audit 2026-07 — purge bigfft (Phase 4E), rétention oracle, et rejet FIB-05 | `2026-07-03` | `Accepted` | [`0009-audit-2026-07-cleanup-and-rejected-fib05.md`](../../FibCPU/docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md) |
| 10 | `FibCPU` | `ADR-0010` | Audit 2026-09 — décisions structurantes et candidats rejetés | `2026-09-03` | `Accepted` | [`0010-audit-2026-09-decisions.md`](../../FibCPU/docs/adr/0010-audit-2026-09-decisions.md) |
| 11 | `FibCPU` | `ADR-0011` | Audit de sur-ingénierie 2026-09-03 — décisions et candidats écartés | `2026-09-03` | `Accepted` | [`0011-audit-2026-09-ponytail.md`](../../FibCPU/docs/adr/0011-audit-2026-09-ponytail.md) |
| 12 | `FibCPU` | `ADR-0012` | Audit 2026-09-07 « livre » — décisions D1 à D5 | `2026-09-07` | `Accepted` | [`0012-audit-2026-09-livre-decisions.md`](../../FibCPU/docs/adr/0012-audit-2026-09-livre-decisions.md) |
| 13 | `FibCPU` | `ADR-0013` | Évaluation académique 2026-09-15 — décisions D1 à D8 | `2026-09-23` | `Accepted` | [`0013-evaluation-2026-09-decisions.md`](../../FibCPU/docs/adr/0013-evaluation-2026-09-decisions.md) |
| 14 | `FibCPU` | `ADR-0014` | Suivi 2026-10 — horloge, `go:linkname`, défauts, porte d'architecture, ménage | `2026-10-10` | `Accepted` | [`0014-suivi-2026-10-decisions.md`](../../FibCPU/docs/adr/0014-suivi-2026-10-decisions.md) |
| 15 | `FibCPU` | `ADR-0015` | Audit de performance 2026-12 (`FibGo v5.1.0`) — décisions D1 à D8 | `2026-12-04` | `Accepted` | [`0015-perf-audit-2026-12-decisions.md`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) |
| 16 | `FibPolyglotte` | `ADR-0001` | Quatre implémentations indépendantes, reliées seulement par le contrat | `2026-10-10` | `Acceptée` *(amendée 2026-10-10 & 2026-10-13)* | [`0001-implementations-independantes.md`](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md) |
| 17 | `FibPolyglotte` | `ADR-0002` | Analyse manuelle des arguments, même grammaire dans les quatre langages | `2026-10-10` | `Acceptée` | [`0002-analyse-manuelle-des-arguments.md`](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md) |
| 18 | `FibPolyglotte` | `ADR-0003` | Go dépasse la taille visée d'environ 200 lignes | `2026-10-10` | `Superseded by ADR-0004` | [`0003-taille-de-l-implementation-go.md`](../../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md) |
| 19 | `FibPolyglotte` | `ADR-0004` | La performance du calcul devient un objectif | `2026-10-11` | `Acceptée` *(complétée 2026-10-14)* | [`0004-performance-du-calcul.md`](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md) |
| 20 | `FibGPU` | `ADR-0001` | Architecture initiale de FibGPU — décisions pré-arbitrées D1 à D13 | `2026-12-05` | `Proposed` *(passage `Accepted` prévu à `GATE-J0`)* | [`0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md) |

---

#### Annexe D — Glossaire technique et registre complet des sources internes

##### Glossaire technique

- **ABBA** : protocole de comparaison `benchstat` en double ordre inversé annulant la dérive thermique et de charge entre deux versions de code (`FibCPU`).
- **ADC (*Application Default Credentials*)** : mode d'authentification `--auth=adc` à 4 scopes exacts utilisé par `FibGPU` avec `google-colab-cli`.
- **ADR (*Architecture Decision Record*)** : enregistrement daté et traçable d'une décision architecturale, de ses alternatives et de ses conséquences.
- **CRT (*Chinese Remainder Theorem*)** : théorème des restes chinois utilisé pour reconstruire exactement les produits 48 bits depuis les deux modules premiers 64 bits ($p_1, p_2$) dans `cuda-ntt`, et pour `lastNDigits` (Garner) dans `FibCPU`.
- **CU (*Compute Unit*)** : unité de consommation de Google Colab (`0 CU` sur toute la chaîne locale et les portes par défaut de `FibGPU`).
- **`FIBC` v1** : format binaire canonique de `FibGPU` (en-tête 24 octets petit-boutiste + $L$ limbs `uint64_le`, compressable par `--zstd` RFC 8878 + xxHash64).
- **JSONL (*JSON Lines*)** : format ligne-à-ligne borné à `2 048` octets/ligne du protocole *commit-then-challenge* (`COMMIT` → `CHALLENGE` → `PROOF`).
- **NTT (*Number Theoretic Transform*)** : transformée de Fourier discrète exacte dans un anneau fini $\mathbb{Z}/p\mathbb{Z}$ (sans erreur d'arrondi flottant).
- **PGO (*Profile-Guided Optimization*)** : optimisation du compilateur Go guidée par un profil CPU réel (`FibCPU/cmd/fibcalc/default.pgo`).
- **ROE (*Round-Off Error*)** : erreur maximale d'arrondi flottant FP64 surveillée dans `cuda-cufft` (garde `maxROE < 0,40`).
- **SAD (*Solution Architecture Document*)** : document d'architecture de solution structuré selon le chapitre 17 du *Solutions Architect's Handbook* (4e éd.).
- ***Seam*** : frontière minimale isolant la bibliothèque de calcul pure (Seam 1) de l'adaptateur CLI (Seam 2) dans `FibPolyglotte`.
- **STW (*Stop-The-World*)** : pause globale du runtime Go (évitée par le remplacement de `runtime.ReadMemStats` par `runtime/metrics` dans `FibCPU`).

##### Registre complet des sources internes vérifiées

- **Racine et dossier d'architecture** : [`README.md`](../../README.md), [`LICENSE`](../../LICENSE), [`NOTICE`](../../NOTICE), [`docs/architecture/README.md`](README.md), [`approche-1-fibcpu.md`](approche-1-fibcpu.md), [`approche-2-fibpolyglotte.md`](approche-2-fibpolyglotte.md), [`approche-3-fibgpu.md`](approche-3-fibgpu.md), [`analyse-comparative-et-decision.md`](analyse-comparative-et-decision.md), [`presentation.html`](presentation.html).
- **`FibCPU/` (FibCalc)** : [`FibCPU/README.md`](../../FibCPU/README.md), [`docs/ARCH.md`](../../FibCPU/docs/ARCH.md), [`docs/architecture/README.md`](../../FibCPU/docs/architecture/README.md), [`docs/architecture/system-context.md`](../../FibCPU/docs/architecture/system-context.md), [`docs/architecture/dependency-graph.md`](../../FibCPU/docs/architecture/dependency-graph.md), [`docs/PERFORMANCE.md`](../../FibCPU/docs/PERFORMANCE.md), [`docs/TESTING.md`](../../FibCPU/docs/TESTING.md), [`docs/CALIBRATION.md`](../../FibCPU/docs/CALIBRATION.md), [`docs/PORTABILITY.md`](../../FibCPU/docs/PORTABILITY.md), [`docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md), [`bench-baseline.txt`](../../FibCPU/docs/audits/bench-baseline.txt), [`bench-scale-2026-12.txt`](../../FibCPU/docs/audits/bench-scale-2026-12.txt), [`bench-gmp-2026-12.txt`](../../FibCPU/docs/audits/bench-gmp-2026-12.txt), [`mem-baseline-2026-12.txt`](../../FibCPU/docs/audits/mem-baseline-2026-12.txt), [`bench-scale-2026-09.txt`](../../FibCPU/docs/audits/bench-scale-2026-09.txt), [`internal/arch_test.go`](../../FibCPU/internal/arch_test.go), [`internal/apperrors/errors.go`](../../FibCPU/internal/apperrors/errors.go), [`internal/calibration/profile.go`](../../FibCPU/internal/calibration/profile.go), [`internal/bigfft/arith_decl.go`](../../FibCPU/internal/bigfft/arith_decl.go), [`internal/bigfft/arith_purego.go`](../../FibCPU/internal/bigfft/arith_purego.go), [`internal/fibonacci/memory/gc_control.go`](../../FibCPU/internal/fibonacci/memory/gc_control.go), [`internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json), [`cmd/generate-golden/main.go`](../../FibCPU/cmd/generate-golden/main.go), [`cmd/fibcalc/default.pgo`](../../FibCPU/cmd/fibcalc/default.pgo), [`scripts/check.sh`](../../FibCPU/scripts/check.sh), [`scripts/check.ps1`](../../FibCPU/scripts/check.ps1), [`scripts/tools.env`](../../FibCPU/scripts/tools.env), [`Dockerfile`](../../FibCPU/Dockerfile), [`.devcontainer/devcontainer.json`](../../FibCPU/.devcontainer/devcontainer.json), [`.github/workflows/ci.yml`](../../FibCPU/.github/workflows/ci.yml), et les 15 ADR de [`FibCPU/docs/adr/`](../../FibCPU/docs/adr/).
- **`FibPolyglotte/` (Fib)** : [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md), [`CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), [`package.json`](../../FibPolyglotte/package.json), [`contracts/README.md`](../../FibPolyglotte/contracts/README.md), [`contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts), [`contracts/differentiel.ts`](../../FibPolyglotte/contracts/differentiel.ts), [`contracts/bench.ts`](../../FibPolyglotte/contracts/bench.ts), [`contracts/lancement.ts`](../../FibPolyglotte/contracts/lancement.ts), [`contracts/oracle.ts`](../../FibPolyglotte/contracts/oracle.ts), [`contracts/b000045.txt`](../../FibPolyglotte/contracts/b000045.txt), [`contracts/generer_oracle.py`](../../FibPolyglotte/contracts/generer_oracle.py), [`docs/cas-de-test.md`](../../FibPolyglotte/docs/cas-de-test.md), [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md), [`go/audit.md`](../../FibPolyglotte/go/audit.md), [`rust/audit.md`](../../FibPolyglotte/rust/audit.md), [`ts/audit.md`](../../FibPolyglotte/ts/audit.md), [`python/audit.md`](../../FibPolyglotte/python/audit.md), et les 4 ADR de [`FibPolyglotte/docs/adr/`](../../FibPolyglotte/docs/adr/).
- **`FibGPU/`** : [`FibGPU/README.md`](../../FibGPU/README.md), [`CONTEXT.md`](../../FibGPU/CONTEXT.md), [`go.mod`](../../FibGPU/go.mod), [`Makefile`](../../FibGPU/Makefile), [`.golangci.yml`](../../FibGPU/.golangci.yml), [`docs/adr/0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md), [`docs/audits/audit-et-bench-2026-12.md`](../../FibGPU/docs/audits/audit-et-bench-2026-12.md), [`docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md), [`contracts/feature_map.md`](../../FibGPU/contracts/feature_map.md), [`contracts/vectors.json`](../../FibGPU/contracts/vectors.json), [`internal/arch_test.go`](../../FibGPU/internal/arch_test.go), [`internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go), [`internal/cli/parse.go`](../../FibGPU/internal/cli/parse.go), [`internal/cli/exitcodes.go`](../../FibGPU/internal/cli/exitcodes.go), [`internal/protocol/messages.go`](../../FibGPU/internal/protocol/messages.go), [`internal/protocol/session.go`](../../FibGPU/internal/protocol/session.go), [`internal/fibc/format.go`](../../FibGPU/internal/fibc/format.go), [`internal/fibc/zstd.go`](../../FibGPU/internal/fibc/zstd.go), [`internal/oracle/fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go), [`internal/oracle/primes.go`](../../FibGPU/internal/oracle/primes.go), [`internal/oracle/binet.go`](../../FibGPU/internal/oracle/binet.go), [`internal/oracle/mod.go`](../../FibGPU/internal/oracle/mod.go), [`internal/colab/guard.go`](../../FibGPU/internal/colab/guard.go), [`internal/colab/doctor.go`](../../FibGPU/internal/colab/doctor.go), [`internal/colab/deploy.go`](../../FibGPU/internal/colab/deploy.go), [`internal/colab/export.go`](../../FibGPU/internal/colab/export.go), [`engines/cpu-flint/Makefile`](../../FibGPU/engines/cpu-flint/Makefile), [`engines/cpu-flint/src/fib_flint.c`](../../FibGPU/engines/cpu-flint/src/fib_flint.c), [`engines/cpu-flint/src/fibc_io.c`](../../FibGPU/engines/cpu-flint/src/fibc_io.c), [`engines/cuda/Makefile`](../../FibGPU/engines/cuda/Makefile), [`engines/cuda/include/fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp), [`engines/cuda/include/primes_ntt.cuh`](../../FibGPU/engines/cuda/include/primes_ntt.cuh), [`engines/cuda/include/carry_cub.cuh`](../../FibGPU/engines/cuda/include/carry_cub.cuh), [`scripts/tools.env`](../../FibGPU/scripts/tools.env), [`scripts/check.ps1`](../../FibGPU/scripts/check.ps1), [`scripts/check.sh`](../../FibGPU/scripts/check.sh), [`scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh), [`scripts/check-colab-smoke.sh`](../../FibGPU/scripts/check-colab-smoke.sh), [`scripts/build-flint-wsl.sh`](../../FibGPU/scripts/build-flint-wsl.sh), [`scripts/build-cuda-wsl.sh`](../../FibGPU/scripts/build-cuda-wsl.sh).

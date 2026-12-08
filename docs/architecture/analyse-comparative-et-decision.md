# Analyse comparative et guide de décision

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · **Analyse comparative et décision (ici)** · [Présentation HTML](presentation.html)

Ce document compare les trois approches du monorepo [`agbruneau/Fibonacci`](../../README.md) sur six axes d'architecture, recense les synergies existantes et potentielles, puis propose un guide de choix opérationnel. Tous les chiffres proviennent directement des trois fiches d'approche et des sources vérifiées du dépôt.

---

## 1. Comparaison transversale sur six axes

### Axe 1 — Algorithmes et arithmétique grands entiers

Les trois sous-projets convergent sur le **Fast Doubling à 2 carrés par bit** (variante de Takahashi / GMP) comme algorithme de référence pour le calcul d'un terme isolé, mais divergent radicalement sur la représentation arithmétique et le traitement de la base 10.

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` |
|---|---|---|---|
| **Algorithme par défaut (`fast`)** | Takahashi 2 carrés + 1 produit au bit final ; préfixe `uint64` (`n <= 93` court-circuité) | Go/Rust/Py : GMP 2 carrés + dernier bit en 1 produit ; **TS : Lucas** (1 produit + 1 carré) | Takahashi 2 carrés sur les 3 moteurs (`cpu-flint`, `cuda-cufft`, `cuda-ntt`) |
| **Autres algorithmes** | `matrix` (Strassen-Winograd 6 produits / 3 carrés symétriques), `fft`, `gmp` (`-tags gmp`), `-last-digits K` (3 paliers, $O(K)$) | `iterative`, `matrix` (symétrique 3 carrés), `--list` (`fibList` direct en base $10^{18}$ / $10^4$ / `Decimal`) | Aucun autre algorithme Fibonacci ; 3 moteurs matériels derrière le même Takahashi |
| **Multiplication asymptotique** | `internal/bigfft` : FFT Schönhage-Strassen récursive $O(n \log n \log \log n)$ (`> 1 800` mots ; seuil `fast` à `220 000` bits → $n = 633\,790$) | Bibliothèques standards (`math/big`, `num-bigint 0.5.1`, V8 `bigint`, CPython `int` + `Decimal`/`libmpdec` NTT dès $n \ge 170\,000$) | `flint_mpn_sqr` (FLINT `3.6.0` AVX2), `CUFFT_D2Z`/`Z2D` FP64 R2C + `SignedCarryOp`, ou NTT 4-step 2×64 bits (`p1` Goldilocks, `p2`) + radix-3 + CRT `uint128` + CUB |
| **Conversion base 2 → base 10** | Optionnelle : métadonnées en $O(1)$ (`FormatScientific128` pour `-d`), `FormatDecimalFast` (Newton-Barrett) uniquement si `-c`/`-v`/`-q`/`-o` | **Systématique et dans le chemin critique** (chaque terme sort en décimal ASCII ; seuils Python `n >= 170 000` et `> 200 000` bits conçus pour éviter la conversion quadratique) | **Exclue du chemin nominal** (sortie binaire `"FIBC"` v1) ; `--export-dec` (`<flint/radix.h>`) réservé à `cpu-flint` |
| **Parallélisme** | 3 niveaux (inter-algorithmes `errgroup`, intra-algorithme borné, interne FFT non bloquant) | **Aucun** (exclu par [`ADR-0004`](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md)) | Multithread CPU (`T <= 8`, bascule `T = 7` selon RAM) ; parallélisme massif GPU VRAM (`cuFFT` / NTT 4-step + CUB) |

**Enseignement clé** : plus $n$ grandit, plus la frontière critique se déplace du calcul binaire ($O(M(B))$) vers la sérialisation décimale ($O(M(B) \log B)$). `FibPolyglotte` contourne ce mur jusqu'à $10^6$ par des représentations directement décimales (`Decimal` Python, limbes $10^{18}$ / $10^4$ pour `--list`), `FibCPU` le rend paresseux via `FormatScientific128` ($O(1)$), et `FibGPU` le retire complètement du chemin nominal grâce au format binaire `"FIBC"` v1.

---

### Axe 2 — Architecture logicielle et frontières

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` |
|---|---|---|---|
| **Topologie** | Monolithe modulaire Go en Clean Architecture (`cmd → app → orchestration → fibonacci → bigfft`) | 4 petits dépôts indépendants à **2 *seams*** (bibliothèque sans borne + CLI mince), **0 code partagé** ([`ADR-0001`](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) | Orchestrateur Go en couches + workers natifs C/CUDA découplés par sous-processus / SSH JSONL |
| **Taille vérifiée** | **22 paquets Go** (`21 532` LOC prod / `35 921` LOC tests) | **4 langages** (`1 274` LOC prod / `2 992` LOC tests langage + `1 700` LOC `contracts/`) | **9 paquets Go** (dont 2 `*_test.go`-only) + moteurs C17 (`cpu-flint`) et C++20/CUDA (`cuda`) |
| **Garde d'architecture mécanique** | Liste blanche exhaustive de **47 arêtes** dans [`internal/arch_test.go`](../../FibCPU/internal/arch_test.go) | Frontière `contracts/` ↔ `differentiel.ts` par `HAR-6`, plus **70 gardes blanches `PERF-*`** (AST, `fn_addr_eq`, allocateur) | Bijection stricte de **9 paquets / 9 arêtes** (`internal/arch_test.go`) + **9 invariants** (`internal/invariants_test.go`) |
| **Dépendances tierces** | Modérées et ciblées (Bubble Tea, `gopsutil`, `gopter`, `ncw/gmp` sous tag) | Go/TS/Python : **0 runtime** ; Rust : `num-bigint 0.5.1` (+ 3 transitives) | Orchestrateur Go : **0 dépendance tierce** (`ZeroThirdPartyDeps`) ; workers natifs : FLINT/GMP/MPFR/zstd/CUDA |
| **Analyse CLI** | Paquet `internal/config` (cascade flags > `FIBCALC_*` > profil JSON v5 > heuristiques > constantes) | **Analyse manuelle** (`argv`) dans les 4 langages ([`ADR-0002`](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)) | **Analyse manuelle** (`994` lignes dans `internal/cli/parse.go`) sur 4 sous-commandes |

**Convergences et divergences** : `FibCPU` et `FibGPU` convergent sur le **verrouillage mécanique du graphe d'imports Go par bijection** (`arch_test.go`) et l'isolation stricte des feuilles sans import interne (`bigfft`/`fibmath` côté `FibCPU` ; `fibc`/`oracle`/`colab` côté `FibGPU`). `FibPolyglotte` et `FibGPU` convergent sur l'analyse manuelle des arguments pour garantir des erreurs et codes de sortie exacts sans dépendance tierce — un choix léger (~20 lignes/langage) sur la petite surface de `FibPolyglotte`, mais nettement plus coûteux (`994` lignes) sur les 4 sous-commandes de `FibGPU`.

---

### Axe 3 — Contrats et vérification d'exactitude

Les trois approches refusent toute vérification tautologique (ne jamais valider un algorithme par lui-même), mais appliquent des mécanismes adaptés à leur échelle.

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` |
|---|---|---|---|
| **Oracle de référence** | **26 goldens** jusqu'à $N = 200\,000$ générés par `cmd/generate-golden` (`math/big` itératif, 0 import interne) | **2 001 termes** (`contracts/b000045.txt`, `F(0)..F(2000)`) générés par Binet à 600 chiffres et auto-vérifiés (`ORA-01..06`) | **6 vecteurs dorés** `.fibc` (`0, 1, 2, 10, 93, 94`), Binet intervalles `big.Float`, `FastDoublingModPairUint64` et **pont `FibCPU`** (plus 26 goldens de `FibCPU` en `check-wsl.sh`) |
| **Vérification à grande échelle** | Validation croisée `--algo all` (`big.Int.Cmp`, code `3`), 4 propriétés `gopter` (Cassini, récurrence, doublement, PGCD), 7 cibles `testing.F` | Faits non tautologiques sur $10^5$ et $10^6$ (nb chiffres, Pisano `mod 2048`/`1000`, divisibilité par `F(2000)`), Cassini (`BIB-09`), `--algo all` (code `3`) | Protocole JSONL `< 2 Ko` *commit-then-challenge* : 8 premiers aléatoires hors 36 `ForbiddenPrimes`, 16 résidus non tautologiques, `cassini_ok`, `doubling_ok` ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ à $10^{10}$, `0` sur bit isolé) |
| **Contrat CLI & robustesse** | Tests E2E boîte noire + goldens CLI + garde AST anti-`ReadMemStats` | **414 tests** (`4 × 99` cas CLI octet-pour-octet `X-1..X-4` + `6` ORA + `12` HAR) + boucle différentielle hors contrat (`575` entrées, 4 dimensions) | Harnais `contracts/` sur binaire compilé (`NoGoRunInContracts`), carte `FM-01`–`FM-28`, JSON `schema_version = 1`, atomicité post-`PROOF` |
| **Codes de sortie** | `0` succès · `1` générique · `2` timeout · `3` mismatch · `4` config/RAM · `130` signal | `0` succès · `2` usage · `3` mismatch | `0` succès · `2` usage (`0 CU`) · `3` vérif/format · `4` infra/RAM/VRAM/Colab · `5` timeout/signal |

**Point d'attention sur les codes de sortie** : les codes ne sont **pas harmonisés** entre sous-projets (`2` signifie timeout dans `FibCPU`, mais erreur d'usage dans `FibPolyglotte` et `FibGPU` ; les signaux donnent `130` dans `FibCPU` et `5` dans `FibGPU`). Seuls `0` (succès) et `3` (discordance / échec d'exactitude) partagent une sémantique commune.

---

### Axe 4 — Performance et passage à l'échelle (mesures vérifiées uniquement)

> **Précaution méthodologique** : les mesures ci-dessous proviennent d'environnements matériels et de protocoles différents (micro-benchmarks Go vs temps total de processus CLI vs calcul pur `--time`). Elles illustrent le régime de chaque approche et ne doivent **pas** être comparées comme un classement direct sur machine identique.

| Approche & cadre mesuré | $N = 10$ | $N = 100\,000$ | $N = 1\,000\,000$ | $N = 10\,000\,000$ | $N = 100\,000\,000$ | Au-delà ($> 10^8$) |
|---|---|---|---|---|---|---|
| **`FibCPU` micro-bench `FastDoubling`** *(v5.1.0, Linux 2 vCPUs Xeon 2,30 GHz, `go1.26.1`)* | — | `493,8 µs` (`10,65 Kio`) | `5,885 ms` (`113,1 Kio`) | `58,99 ms` (`1 010,2 Kio` ; `1,13×` de `libgmp`) | `881,2 ms` (`FFTBased`: `825,7 ms`) | Non mesuré (`~14,6 Go` RAM estimés à $10^9$) |
| **`FibCPU` CLI PGO binaire nu** *(même hôte Linux 2 vCPUs)* | — | — | — | `0,081 s` (`24,1 Mio` RSS) | `0,882 s` (`203,4 Mio` RSS) | — |
| **`FibCPU` CLI PGO export décimal** *(`-q` / `-d -o`, même hôte)* | — | — | — | `0,759–0,774 s` (`124–130 Mio` RSS) | `16,54–18,88 s` (`~1,53 Gio` RSS) | — |
| **`FibCPU` historique `v5.0.0`** *(Windows 11, 24 fils Core Ultra 9 275HX, autre code/OS)* | — | — | — | — | `193,2 ms` (`561,5 Mio`) | — |
| **`FibPolyglotte` temps total processus** *(Windows 11, `--runs 15`, inclut démarrage + décimal)* | Go `7,2` · Rust `5,5` · TS `38,1` · Py `18,7 ms` | Go `7,3` · Rust `5,9` · TS `39,6` · Py `21,3 ms` | Go `21,8` · Rust `29,1` · TS `59,7` · Py `38,1 ms` | Hors contrat (`N ≤ 10^6`) | Hors contrat | Hors contrat |
| **`FibPolyglotte` calcul `--time`** *(Linux, médiane 7 lancements)* | — | — | Go `5,7` · Rust `8,1` · TS `8,6` · Py `31,6 ms` | Hors contrat | Hors contrat | Hors contrat |
| **`FibGPU` (`cpu-flint`, `cuda-cufft`, `cuda-ntt`)** | — | — | — | — | **Aucune mesure native publiée** (audits `J0`–`J3` à exécuter) | **Capacité de conception** : $n \le 1{,}4847 \times 10^{11}$ ($2^{31}$), $n \le 2{,}227 \times 10^{11}$ ($3 \cdot 2^{30}$, `~80,76 Go` VRAM sur `G4` 96 Go) |

**Lecture des régimes d'échelle** :
- **$N \le 10^5$** : le **temps de démarrage du runtime** domine (`~5–7 ms` Go/Rust, `~15 ms` Python `-I -S`, `~36 ms` Node) ; le calcul lui-même passe sous la milliseconde.
- **$10^5 < N \le 10^7$** : l'arithmétique et la conversion décimale prennent le dessus. En calcul pur à $10^6$, les mesures Linux restent du même ordre de grandeur — `5,7 ms` en Go, `8,1 ms` en Rust et `8,6 ms` en V8/TS sous `--time` dans `FibPolyglotte`, contre `5,885 ms` en micro-benchmark Go 2 vCPUs dans `FibCPU` (hôtes et protocoles distincts) ; en Python, la bascule sur `Decimal`/`libmpdec` ramène le processus complet de `288 ms` à `38,1 ms`. À $10^7$, le noyau `bigfft` + arène de `FibCPU` ramène Go pur à `1,13×` de `libgmp` (`60,30 ms` vs `53,43 ms`).
- **$N = 10^8$** : dans `FibCPU`, la sérialisation décimale (`16,5–18,9 s`, `1,53 Gio` RSS) coûte **19× à 21× plus cher** que le calcul binaire pur (`0,882 s`, `203,4 Mio` RSS), confirmant quantitativement le bien-fondé du format binaire `"FIBC"` v1 retenu par `FibGPU`.
- **$N > 10^8$** : `FibCPU` rencontre la limite mémoire d'un seul nœud et la bande passante CPU ; `FibGPU` est architecturé pour ce régime (FLINT `mpn` 64 bits sans mur 32 bits `mpz_t`, puis `cuda-ntt` en VRAM jusqu'à $2{,}227 \times 10^{11}$ avec staging hôte fixe de `16 MiB`), mais ses gains effectifs restent à valider expérimentalement lors des jalons `J0`–`J3`.

---

### Axe 5 — Outillage, CI et portabilité

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` |
|---|---|---|---|
| **Portes qualité locales** | `scripts/check.ps1` (PS7) et `scripts/check.sh` (7 étapes, dont `3b` GMP) | `npm run check` (`check:go`, `check:rust`, `check:ts`, `check:py`), `npm run contract`, `npm run differentiel`, `npm run bench` | `scripts/check.ps1` (PS 5.1, `0 CU`), `scripts/check.sh` (`0 CU`), `scripts/check-wsl.sh` (`0 CU`), `scripts/check-colab-smoke.sh` (opt-in `~0,002–0,005 CU`) |
| **Épinglage et analyse statique** | `scripts/tools.env` (`golangci-lint@v2.15.0` 0 finding, `govulncheck@v1.7.0` 0) | `go vet`, `cargo clippy -D warnings`, `tsc --noEmit` ; **aucun linter dans `check:py`** | `scripts/tools.env` avec SHA-256 (`golangci-lint@v2.15.0` 0 issue, `govulncheck@v1.7.0` 0) |
| **Couverture vérifiée** | **93,3 %** (`2026-12-04`, plancher `90,0 %`) | Non agrégée en pourcentage global (couverture guidée par 414 cas de contrat, 70 gardes `PERF` et 57/64 mutants tués) | **90,2 %** Windows / **91,4 %** WSL Go 1.27 (plancher `90,0 %`) ; moteurs natifs C/CUDA hors couverture Go |
| **Portabilité OS / matériel** | Windows, Linux, macOS, WSL (Go pur ; repli `-tags purego` hors `go:linkname` ; 32 bits non testé en CI ; WASI exclu) | Windows 11 et Linux (`CLI-V04` / `descripteurs` sautés sous Windows ; `rustup override` GNU lié au chemin absolu) | Orchestrateur Go Windows PS 5.1 / Linux / WSL ; moteurs natifs Linux x86-64 AVX2 / NVIDIA `sm_75..sm_120` ; Colab via WSL (`google-colab-cli 0.8.1`, `--auth=adc`) |
| **CI GitHub Actions dans ce monorepo** | [`FibCPU/.github/workflows/ci.yml`](../../FibCPU/.github/workflows/ci.yml) **inactif ici** (GitHub ne lit que `.github/` à la racine) | Aucun workflow GitHub Actions dans ce dépôt | Aucun workflow GitHub Actions dans ce dépôt |

---

### Axe 6 — Méthodologie, gouvernance et dette d'intégration du monorepo

- **Gouvernance ADR et discipline expérimentale** :
  - `FibCPU` est le plus mature : **15 ADR** (`0001`–`0015`), campagnes `benchstat` ABBA archivées dans [`FibCPU/docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md), traçabilité des pistes abandonnées (DTM, `C.mpz_fib_ui`).
  - `FibPolyglotte` documente explicitement le processus agentique (`docs/exploration.md`, errata § 7 dans les 4 `audit.md`, **4 ADR** avec remplacement assumé d'`ADR-0003` par `ADR-0004`, protocoles A/B appariés en nombre pair).
  - `FibGPU` formalise son architecture en amont (**1 ADR** `0001-architecture.md` `D1`–`D13`, statut *Proposed*, invariants `IA-R1`–`IA-R5`), mais attend encore la validation terrain (`docs/audits/j0..j3-*.md`, `ADR-0002`/`0003`) pour passer d'une architecture durcie à des performances prouvées.
- **Dette et limites d'intégration propres au monorepo** ([`README.md`](../../README.md)) :
  1. **Absence de CI racine** : aucun `.github/workflows/` n'existe à la racine d'`agbruneau/Fibonacci` ; les contrôles reposent sur l'exécution locale par sous-projet.
  2. **Historique et issues fragmentés** : l'historique antérieur (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), les étiquettes `v3.0.0`–`v5.0.0`, le `PRD.md` et les issues `agbruneau/Fib#…` résident dans les dépôts d'origine.
  3. **Coûts structurels assumés** : duplication ×4 dans `FibPolyglotte` (+ maintenance de 70 gardes internes couplées à l'implémentation), dépendance par défaut à `go:linkname` dans `FibCPU`, coût du zéro dépendance Go (`994` lignes de parsing CLI, `zstd` externe) et compilation statique depuis sources de FLINT `3.6.0` dans `FibGPU`.

---

## 2. Synergies existantes et potentielles

### Synergies existantes (vérifiées dans le dépôt)

1. **Pont oracle en lecture seule `FibGPU` → `FibCPU`** : [`FibGPU/internal/oracle/fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go) invoque `../FibCPU/fibcalc` par drapeaux nommés (`-last-digits 18 -q -machine` pour le recoupement systématique `mod10e18`, et `-algo fast -q -machine` pour `verify --parity` jusqu'à $N \le 10^8$), tandis que `FibGPU/scripts/check-wsl.sh` réutilise les 26 cas de [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json). Ce couplage minimal procure une vérification croisée indépendante sans jamais modifier `FibCPU/` (garanti par `MonorepoIsolation`).
2. **Transfert de motifs d'ingénierie entre laboratoires** :
   - *Algorithmique* : le Fast Doubling de Takahashi à 2 carrés et la réduction du dernier bit se retrouvent dans `FibCPU`, dans `FibPolyglotte` (Go/Rust/Python) et dans les trois moteurs de `FibGPU`.
   - *Garde mécanique d'architecture* : la bijection d'imports `internal/arch_test.go` introduite dans `FibCPU` (47 arêtes) est reprise à plus petite échelle dans `FibGPU` (9 arêtes), complétée par des invariants de dépôt (`invariants_test.go`).
   - *Outillage qualité* : l'épinglage par `scripts/tools.env` avec `golangci-lint@v2.15.0` (21 linters) et `govulncheck@v1.7.0` est aligné entre `FibCPU` et `FibGPU`.
   - *Discipline CLI* : l'analyse manuelle de `argv`, la séparation `stdout`/`stderr` ASCII LF et la sonde de descripteur `stderr` fermé (`2>&-`) éprouvées dans `FibPolyglotte` sont reprises dans `FibGPU`.

### Synergies potentielles (pistes d'évolution non encore implémentées)

1. **CI GitHub Actions à la racine du monorepo** : ajouter un workflow `.github/workflows/` filtré par chemins (`FibCPU/**`, `FibPolyglotte/**`, `FibGPU/**`) exécutant uniquement les portes `0 CU` (`FibCPU/scripts/check.sh`, `FibPolyglotte` `npm run check`, `FibGPU/scripts/check.sh`). Cela résoudrait la principale lacune d'intégration sans alourdir aucun sous-projet.
2. **Complétion de la boucle expérimentale `FibGPU` ↔ `FibCPU` à $N = 10^8$** : une fois `cpu-flint` compilé en WSL (jalon `J0`–`J1`), mesurer `FibCPU` (`fast` / `-tags gmp`) et `FibGPU` (`cpu-flint`) sur le même hôte Linux fournirait le premier point de comparaison directe CPU Go pur vs GMP vs FLINT AVX2.
3. **Pont binaire `"FIBC"` v1 optionnel** : permettre un jour à `FibCPU` d'exporter (ou de comparer) le format binaire `"FIBC"` v1 lèverait le goulot décimal (`16,5–18,9 s` à $10^8$) lors de `fibgpu verify --parity`, sans imposer de dépendance croisée de compilation.
4. **Hygiène ciblée dans `FibPolyglotte`** : ajouter un analyseur statique Python (`ruff`/`mypy`) dans `check:py` et étendre le mode A/B (`--contre REF`) à la durée `--time` afin de mesurer le calcul pur en plus du temps total de processus.

---

## 3. Matrice et guide de décision

### Arbre de décision

```mermaid
flowchart TD
    Q1{"Quel est l'objectif principal ?"}
    Q1 -- "Comparer plusieurs langages sous un contrat strict ou étudier une méthode TDD/polyglotte" --> R2["Choisir FibPolyglotte/ (Fib)"]
    Q1 -- "Calculer F(n) localement jusqu'à N <= 10^8 (CLI, TUI, modulaire, 100 % Go)" --> R1["Choisir FibCPU/ (FibCalc)"]
    Q1 -- "Viser N >= 10^8 jusqu'à 2,227e11 avec format binaire FIBC, preuve < 2 Ko, AVX2 ou CUDA" --> Q2{"Avez-vous besoin de benchmarks natifs déjà validés aujourd'hui ?"}
    Q2 -- "Oui, résultat mesuré immédiatement sur CPU local" --> R1B["Utiliser FibCPU/ maintenant (jusqu'à N = 10^8)"]
    Q2 -- "Non, préparation ou exécution sur Linux AVX2 / GPU NVIDIA / Colab opt-in" --> R3["Choisir FibGPU/ (exécuter check-wsl.sh et jalons J0-J3)"]
```

### Matrice de choix par besoin

| Besoin / scénario d'usage | Approche recommandée | Pourquoi | Limite à garder en tête |
|---|---|---|---|
| **Calculer $F(n)$ rapidement sur un poste local ($n \le 10^8$)** | **`FibCPU/` (FibCalc)** | Binaire Go autonome, `0,882 s` nu à $10^8$ (2 vCPUs), `1,13×` de `libgmp` à $10^7$, TUI et `-d` en $O(1)$. | Conversion décimale complète coûteuse à $10^8$ (`16,5–18,9 s`). |
| **Obtenir uniquement les $K$ derniers chiffres d'un très grand $F(n)$** | **`FibCPU/` (`-last-digits K`)** | Moteur modulaire dédié à 3 paliers en mémoire $O(K)$, déjà utilisé comme oracle `mod10e18` par `FibGPU`. | Retourne un résidu modulaire, pas la valeur complète. |
| **Explorer la Clean Architecture Go et l'optimisation mémoire/GC/PGO** | **`FibCPU/` (FibCalc)** | 22 paquets / 47 arêtes verrouillées, 15 ADR, `gc_cycles=0`, artefacts `benchstat` ABBA reproductibles. | Surface de code la plus large (`21 532` LOC prod). |
| **Étudier la portabilité comportementale entre Go, Rust, TS et Python** | **`FibPolyglotte/` (Fib)** | 4 implémentations indépendantes, contrat octet-pour-octet (414 tests), oracle Binet et recherche différentielle. | Plafonné à $N \le 10^6$ (`10^4` en liste), duplication ×4. |
| **Évaluer le temps de réponse CLI bout-en-bout (démarrage + calcul + décimal)** | **`FibPolyglotte/` (Fib)** | Banc à 8 scénarios + A/B apparié alterné (`--contre REF`) calibré pour des écarts de quelques millisecondes. | A/B limité au temps total (pas encore à `--time`). |
| **Produire et certifier un $F(n)$ massif ($10^8 \le n \le 2{,}227 \times 10^{11}$) en binaire** | **`FibGPU/`** | Format `"FIBC"` v1 (+ `--zstd`), preuve `< 2 Ko` *commit-then-challenge*, moteurs `cpu-flint` (AVX2 64 bits) et `cuda-ntt` (VRAM jusqu'à `~80,76 Go`), pont `FibCPU`. | Moteurs natifs prêts en code mais audits `J0`–`J3` non encore exécutés ; compilation FLINT `3.6.0` / CUDA `13.0` requise. |
| **Exécuter un calcul lourd sur GPU cloud avec garde-fous de coûts** | **`FibGPU/` (`--target colab`)** | `0 CU` par défaut, `SessionGuard` anti-orphelins, `colab doctor`, déploiement SHA-256 et plafonds CU par jalon. | Dépend de WSL Ubuntu 24.04 + `google-colab-cli 0.8.1` (`--auth=adc`) ; TPU exclus. |

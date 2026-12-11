# Analyse comparative et guide de décision

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · **Analyse comparative et décision (ici)** · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)

Ce document compare les trois approches du monorepo [`agbruneau/Fibonacci`](../README.md) — leur validation transversale par la [suite consolidée `tests/`](../tests/README.md) et leur pilotage unifié par [Web Cockpit (`cockpit/`)](../cockpit/README.md) et l'[Atlas interactif](atlas/index.html) — sur six axes d'architecture, recense les synergies réalisées et potentielles, puis propose un guide de choix opérationnel. Tous les chiffres proviennent des mesures vérifiées du dépôt et des exécutions en direct `1M..10B` (`0 CU`).

---

## 1. Comparaison transversale sur six axes

### Axe 1 — Algorithmes, arithmétique grands entiers et convergence binaire

Les trois sous-projets convergent désormais sur deux fondamentaux : le **Fast Doubling à 2 carrés par bit** (Takahashi / GMP) et une **chaîne 100 % binaire** (format `"FIBC"` v1 + notation scientifique `O(1)` sans `float64`, **zéro conversion base 10** dans les trois modules).

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` |
|---|---|---|---|
| **Algorithme par défaut (`fast`)** | Takahashi 2 carrés + 1 produit final ; préfixe `uint64` (`n <= 93` court-circuité) | Go/Rust/Py : GMP 2 carrés + 1 produit final ; **TS : Lucas** sous `8M` puis GMP 2 carrés en NTT | Takahashi 2 carrés sur les 3 moteurs (`cpu-flint`, `cuda-cufft`, `cuda-ntt`) |
| **Autres algorithmes & listes** | `matrix` (symétrique 3 produits / 2 carrés + Strassen-Winograd), `fft`, `gmp` (`-tags gmp`), `-list` / `-range` streaming `"FIBC"` v1 | `iterative`, `matrix` (symétrique 3 carrés), `--list N\|A..B\|n1,n2,...` streaming `O(N)` RAM (`MAX_LIST = 100 000`) | `list` natif streaming (`--list-range` / `--list-stdin` sur `cpu-flint` et `cuda-ntt`) ; 3 moteurs matériels derrière Takahashi |
| **Multiplication asymptotique** | `internal/bigfft` : FFT Schönhage-Strassen récursive (`> 1 152` mots, `ADR-0016`) + `largeWordPools` | Go/Rust : **NTT binaire base `2^32`** (2 premiers 64b, CRT 128b) ; TS : **NTT binaire base `2^26`** (3 premiers 32b) ; Python : **`int` Karatsuba** (`O(N^{1,585})`, `ADR-0006`) | `flint_mpn_sqr` (FLINT `3.6.0` AVX2), `CUFFT_D2Z`/`Z2D` FP64 R2C + `SignedCarryOp`, ou `cuda-ntt` 4-step 2×64b + radix-3 + CRT `uint128` + CUB |
| **Sortie & base 10** | **Zéro base 10** (`-last-digits` et `FormatDecimalFast` supprimés) : `-format none\|bin\|sci`, `-precision 1..34` | **Zéro base 10 (`ADR-0006`)** : `--format bin\|exp\|none`, `--exp`, `--precision 1..34` | **Zéro base 10** (`--export-dec` supprimé) : `"FIBC"` v1 (+ `--zstd`), `sci` `O(1)` (`--precision 1..34`) |
| **Parallélisme** | Hybride P/E-cores : `errgroup`, fenêtre outer-parallel `(1M, 4M]`, FFT récursive `parallelSteal` (`depth = 5` sur 24 threads) | Multi-cœurs en bibliothèque standard pure dans les NTT (Go `sync.WaitGroup`, Rust `std::thread::scope`, TS `worker_threads` + `SharedArrayBuffer`) ; Python mono-thread | CPU AVX2 (`T <= 8`, bascule `T = 7` selon RAM) ; parallélisme massif GPU VRAM (`cuda-ntt` / `cuda-cufft` + CUB) |

**Enseignement clé** : l'élimination complète de la base 10 (`d47b6ab` / `be9d1bb`, `ADR-0006`) a levé le « mur décimal » ($O(M(B)\log B)$) sur l'ensemble du monorepo. Désormais, les trois laboratoires parlent exactement le même langage binaire (`"FIBC"` v1) et la même représentation humaine `O(1)` (`sci`/`exp`), permettant une comparaison directe bit-à-bit jusqu'à `10B` (`~868 Mo` en streaming).

---

### Axe 2 — Architecture logicielle et frontières

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` | `tests/` (Consolidé) |
|---|---|---|---|---|
| **Topologie** | Monolithe modulaire Go en Clean Architecture (`cmd → app → orchestration → fibonacci → bigfft`) | 4 implémentations isolées à **2 *seams*** (bib + CLI manuelle), **0 code partagé** ([`ADR-0001`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) | Orchestrateur Go en couches + workers natifs C/CUDA découplés par JSONL v2 | Module Go boîte noire autonome (`./fibc`, `./runner`, `./conformance`, `./highvalue`) |
| **Taille & structure** | **23 paquets Go** (`internal/fibc` ajouté), **48 arêtes** exactes | 4 langages indépendants + harnais `contracts/` | **9 paquets Go** (3 feuilles pures, 2 `*_test.go`-only) + `cpu-flint` + `cuda` | **4 paquets Go**, 11 cibles + `fibgpu verify`, 2 lanceurs (`scripts/test-consolidated.{ps1,sh}`) |
| **Garde mécanique** | Liste blanche exhaustive de **48 arêtes** ([`internal/arch_test.go`](../FibCPU/internal/arch_test.go)) | Frontière `HAR-6` + **77 gardes `PERF-*`** | Bijection **9 paquets / 9 arêtes** + **10 invariants** (`MonorepoIsolation`, `NoBase10Residuals`) | Garde `0 CU` stricte (`ErrColabForbidden` + tests négatifs) |
| **Dépendances tierces** | Modérées (Bubble Tea, `gopsutil`, `gopter`, `gmp` optionnel) | Go/TS/Python : **0 runtime** ; Rust : `num-bigint 0.5.1` | Orchestrateur Go : **0 dép. tierce** (`ZeroThirdPartyDeps`) ; natif : FLINT/GMP/MPFR/zstd/CUDA | **0 dépendance externe** (stdlib Go pure) |

---

### Axe 3 — Contrats, vérification d'exactitude et suite consolidée

Les trois approches refusent toute vérification tautologique et sont désormais réunies sous une quatrième couche de validation transversale (`tests/`) :

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` | `tests/` (Consolidé) |
|---|---|---|---|---|
| **Oracle de référence** | **26 goldens** (`N <= 200 000`) via `cmd/generate-golden` | **2 001 trames `"FIBC"` v1** (`contracts/oracle.fibc`, `229 Ko`, Binet `math.isqrt`, `ORA-01..06`) | **6 vecteurs `.fibc`**, Binet `ExpectedSci`, `FastDoublingModPairUint64`, **pont SHA-256 `FibCPU`** + 26 goldens en `check-wsl.sh` | Consomme `fibonacci_golden.json`, `oracle.fibc` et 8 premiers indépendants (`FastDoublingModUint64`) |
| **Vérification grande échelle** | `-algo all` (`big.Int.Cmp`, code `3`), 4 propriétés `gopter`, **6 cibles `testing.F`** | `echelle.ts` streaming `O(1)` (`bitlen`, `low64`, `F(2000)`, `mod 10^9+7`, `mod 998244353`, SHA-256), Cassini | Protocole JSONL v2 `< 2 Ko` : 8 premiers hors 36 `FORBIDDEN_PRIMES`, 16 résidus, `cassini_ok`, `doubling_ok` ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$) | Parité SHA-256 streaming `O(1)` RAM sur `1M..10B` (`~868 Mo`), 352 contrôles `sci`, listes 10 cibles, identités croisées à `1M`, `fibgpu verify` sur sorties `FibCPU`/`FibPolyglotte` |
| **Contrat CLI & erreurs** | E2E boîte noire (`bin`, `sci`, `list`, `range`) + garde AST | **549 tests** (`4 × 132` CLI + `6` ORA + `15` HAR) + boucle différentielle | Harnais binaire compilé (`NoGoRunInContracts`), `28/28` `feature_map.md`, JSON `schema_version = 2` | Contrats d'erreur négatifs + normalisation des divergences de codes de sortie + garde VRAM `cuda-cufft` `exit 4` à `10B` |
| **Codes de sortie** | `0` ok · `1` générique · `2` timeout · `3` mismatch · `4` config/RAM · `130` signal | `0` ok · `2` usage · `3` mismatch | `0` ok · `2` usage (`0 CU`) · `3` vérif/format · `4` infra/RAM/VRAM · `5` timeout/signal | Normalisés par `./runner` (seuls `0` et `3` sont identiques partout) |

---

### Axe 4 — Performance et passage à l'échelle (mesures directes sur même hôte)

Pour la première fois, grâce à la convergence `"FIBC"` v1 et à la suite consolidée `tests/`, toutes les cibles sont mesurées **sur le même hôte** (`Intel Core Ultra 9 275HX` 24 threads, 64 Gio RAM, `RTX 5080 Laptop 16 Gio`, Windows 11 + WSL2, `0 CU`) sur le même flux binaire canonique :

| Échelle | $N$ | `bitlen` | `SHA-256[:12]` | `sci` (`P = 7`) | Temps wall-to-wall vérifiés en direct (`tests/`, ms) |
|---|---:|---:|---|---|---|
| **`1M`** | `1 000 000` | `694 241` | `465629b3b1ae` | `1.953282e+208987` | **11/11** : `poly:go` **10,5** · `poly:rust` 11,0 · `fibcpu:fft` 14,0 · `fibcpu:fast` 14,4 · `fibcpu:matrix` 16,2 · `fibcpu:all` 16,9 · `poly:py` 40,8 · `poly:ts` 43,5 · `cpu-flint` 129,5 · `cuda-ntt` 360,8 · `cuda-cufft` 378,9 (`roe=0,0025`) |
| **`10M`** | `10 000 000` | `6 942 418` | `eecaad085086` | `1.129834e+2089876` | **11/11** : `fibcpu:fast` **27,7** · `fibcpu:fft` 29,1 · `poly:go` 37,5 · `poly:rust` 41,4 · `fibcpu:all` 51,6 · `fibcpu:matrix` 55,7 · `cpu-flint` 115,4 · `cuda-ntt` 323,8 · `cuda-cufft` 325,8 (`roe=0,0078`) · `poly:ts` 610,4 · `poly:py` 732,8 |
| **`100M`** | `100 000 000` | `69 424 191` | `db66424f296e` | `4.737103e+20898763` | **8/8** : `fibcpu:fast` **135,5** · `fibcpu:fft` 140,7 · `cpu-flint` 174,1 · `poly:go` 266,6 · `poly:rust` 293,0 · `cuda-ntt` 350,7 · `cuda-cufft` 381,0 (`roe=0,0127`) · `poly:ts` 1 785,8 |
| **`1B`** | `1 000 000 000` | `694 241 913` | `c084099bdc04` | `7.952318e+208987639` | **6/6** : `cuda-ntt` **476,9** · `cuda-cufft` 625,5 (`roe=0,0117`) · `cpu-flint` 756,6 · `fibcpu:fast` 1 276,6 · `poly:rust` 1 939,3 · `poly:go` 2 231,1 |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `725499faec5b` | `1.413521e+2089876402` | **5/5** : `cuda-ntt` **1 429,9** · `cpu-flint` 9 377,6 · `fibcpu:fast` 13 557,6 · `poly:rust` 19 229,1 · `poly:go` 21 934,2 (`cuda-cufft` garde VRAM `exit 4` en 287,8 ms) |

**Compléments `compute_ms` pur & Colab opt-in à `10B`** :
- En calcul pur sans pont `wsl -e` ni streaming stdout `~868 Mo` : `FibCPU win-fast` PGO **`8,80 s`** (`10,90 GiB`, `gc=0`), `FibGPU cpu-flint` **`6,70 s`**, `FibGPU cuda-ntt` RTX 5080 **`962,8 ms`** (`141,1 MiB` RAM hôte).
- Sur Google Colab opt-in (`2,53 CU`, session chaude à `10B`) : **`A100 cuda-cufft` natif `780,6 ms`** (`1,21×` devant `A100 cuda-ntt` `944,8 ms`), `L4 cuda-ntt` `1,92 s` (`1,57×` devant `L4 cuda-cufft` `3,01 s`), `T4 cuda-ntt` `3,22 s`.

**Lecture des régimes d'échelle** :
- **$N \le 1M$** : le démarrage du processus et le surcoût du pont WSL2/CUDA dominent (`poly:go` `10,5 ms`, `poly:rust` `11,0 ms`, `fibcpu:fast` `14,4 ms`, vs `129–379 ms` pour `FibGPU` via WSL2).
- **$10M$–$100M$** : `FibCPU` (`27,7 ms` / `135,5 ms` wall) et `cpu-flint` (`6,93 ms` / `56,70 ms` compute pur) dominent le calcul CPU ; `poly:py` (`int` Karatsuba) reste exploitable jusqu'à `10M` (`732,8 ms`) puis sort de la fenêtre rapide.
- **$1B$–$10B$** : le GPU bascule nettement en tête : `cuda-ntt` tombe à **`477 ms` (`1B`)** et **`1,43 s` wall / `963 ms` compute (`10B`)** sur RTX 5080 (jusqu'à `781 ms` sur `A100 cuda-cufft`), soit **`9,5×` à `15,2×` plus rapide** que `FibCPU` et **`104×` moins gourmand en RAM hôte** (`141 MiB` vs `~11–14,7 GiB`). `poly:rust` (`19,2 s`) et `poly:go` (`21,9 s`) démontrent qu'une NTT binaire en bibliothèque standard pure soutient `10B` sans dépendance native.

---

### Axe 5 — Outillage, CI et portabilité

| Dimension | `FibCPU/` | `FibPolyglotte/` | `FibGPU/` | `tests/` (Consolidé) |
|---|---|---|---|---|
| **Portes qualité locales** | `scripts/check.ps1` / `scripts/check.sh` | `npm run check`, `contract`, `differentiel`, `bench`, `echelle` | `check.ps1`, `check.sh`, `check-wsl.sh` (`0 CU`), `check-colab-smoke.sh` (opt-in) | `scripts/test-consolidated.ps1` (Win) & `.sh` (Linux/WSL2), `0 CU` strict |
| **Couverture / indicateurs** | **93,1 %** WSL2 / **93,3 %** Win (`>= 90 %`), `943` tests, `6` fuzzers, `0` lint/CVE | **549 tests** contrat, **77 gardes `PERF-*`**, `57/64` mutants ; pas de linter Python | **90,4 %** Win / **90,9 %** WSL (`>= 90 %`), `118` tests Go, **10 invariants**, `28/28` `feature_map`, `87/87` constats audit | **28 tests**, 4/4 paquets, 11/11 cibles (`standard` `28 s`, `extreme` `10B` `90,2 s`), `go vet` / `gofmt` propres |
| **Portabilité** | Windows, Linux, macOS, WSL2 (`-tags purego` / `-tags gmp`) | Windows 11 & Linux (`CLI-V04` sauté sous Windows) | Go partout ; moteurs natifs Linux/WSL2 AVX2 + CUDA 13.0 ; Colab via WSL2 | Windows PS 5.1/7+ (avec pont `wsl -e` gracieux `t.Skip`) et Linux/WSL2 (`go1.27.4` auto-détecté) |
| **CI GitHub Actions racine** | Workflow interne inactif à la racine | Aucun | Aucun | Aucun (prêt à être branché en `0 CU`) |

---

### Axe 6 — Méthodologie, gouvernance (**23 ADR**) et dette résiduelle

- **Gouvernance ADR consolidée (23 ADR)** :
  - `FibCPU` : **16 ADR** (`0001`–`0016`, incluant `v5.1.0` et la montée à `10B` + `REV-14`).
  - `FibPolyglotte` : **6 ADR** (`0001`–`0006`, de l'indépendance des langages jusqu'à l'élimination totale de la base 10 et l'arbitrage explicite sur Python).
  - `FibGPU` : **1 ADR** (`0001-architecture.md`, `D1`–`D13`) validé par les campagnes RTX 5080 et Colab (`A100`/`L4`/`T4`).
- **Dette d'intégration résiduelle** : absence de workflow `.github/workflows/` à la racine, historique/issues antérieurs conservés dans `FiboGo` et `FiboPolyGlotte`, duplication ×4 dans `FibPolyglotte` (et linter Python absent), quirk `fibgpu list --engine cuda-cufft` sans `--allow-slow-fp64`, et jalon `100B` bloqué par la disponibilité de `G4` (96 Go).

---

## 2. Synergies réalisées et potentielles

### Synergies réalisées (vérifiées dans le dépôt)

1. **Convergence universelle `"FIBC"` v1 + notation scientifique `O(1)`** : `FibCPU`, `FibPolyglotte` (4 langages) et `FibGPU` (orchestrateur + moteurs C/CUDA) émettent et consomment exactement la même trame binaire et le même format exponentiel `O(1)` sans `float64`.
2. **Pont binaire SHA-256 `FibGPU` → `FibCPU`** : [`FibGPU/internal/oracle/fibcpu.go`](../FibGPU/internal/oracle/fibcpu.go) appelle `../FibCPU/fibcalc -n <N> -algo fast -format bin -q` pour une parité SHA-256 `"FIBC"` v1 directe jusqu'à `N <= 10^8` (sans aucune conversion décimale), tout en maintenant `FibCPU/` en lecture seule (`MonorepoIsolation`).
3. **Suite de tests consolidée multi-approches (`tests/` + `scripts/test-consolidated.{ps1,sh}`)** : module Go pur (`0` dép., `0 CU`) unifiant les 11 cibles locales + `fibgpu verify`, de `F(0)` jusqu'à `F(10B)` en streaming `O(1)` RAM avec rapports `.json` + `.md`.
4. **Pilotage unifié par Web Cockpit (`cockpit/`) et Atlas interactif (`architecture/atlas/`)** : serveur Go `1.26` (`20` paquets, `42` routes REST + `2` SSE, `16` événements SSE, `16` `ErrorActionID`, `5` invariants AST, boucle `127.0.0.1:8765`, `0 CU` par défaut, `os.Root`) embarquant une SPA React `19` en thème **Black Dark Blueprint** (`7` `@layer` CSS, WCAG AA/AAA/1.4.11, `7` vues principales / `12` vues fonctionnelles, `19` suites / `102` tests Vitest, `4` specs / `11` tests Playwright E2E) et l'Atlas interactif **100 % hors ligne** (`5` diagrammes Archify + `5` diagnostics Code Analysis).
5. **Transfert de motifs d'ingénierie** : Takahashi 2 carrés, liste blanche d'imports `arch_test.go` (`FibCPU` 48 arêtes, `FibGPU` 9 arêtes), outillage épinglé `tools.env` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`), analyse manuelle de `argv`, durcissement Colab (`classifyExitZeroStderrAuth`, `wslpath -u`, `SessionGuard`) et sonde `stderr` fermé (`2>&-`).

### Synergies potentielles (prochaines évolutions)

1. **CI GitHub Actions à la racine du monorepo (`0 CU`)** : ajouter `.github/workflows/` filtré par chemin exécutant les portes locales de chaque module (dont `cockpit/`) plus `bash scripts/test-consolidated.sh --tier standard` (CPU pur).
2. **Validation du jalon `100B` sur GPU 96 Go (`G4`)** : dès disponibilité backend de `G4`, exécuter le palier `100B` (`cuda-ntt` radix-3 `3·2^30`, `~80,76 Go` VRAM) dont le cubin `sm_120` est déjà compilé et vérifié.
3. **Hygiène ciblée** : ajouter `ruff`/`mypy` dans `FibPolyglotte` `check:py`, propager `--allow-slow-fp64` dans `FibGPU` `cmd_list.go:buildListWorkerArgs`, et étendre l'A/B de `FibPolyglotte/contracts/bench.ts` à la durée `--time`.

---

## 3. Matrice et guide de décision

### Arbre de décision

```mermaid
flowchart TD
    Q1{"Quel est l'objectif principal ?"}
    Q1 -- "Piloter visuellement les 3 approches, inspecter .fibc ou explorer l'Atlas (0 CU)" --> RC["Lancer Web Cockpit (scripts/cockpit.{ps1,sh}) ou ouvrir architecture/atlas/index.html"]
    Q1 -- "Valider la parité multi-approches (11 cibles, 0 CU) jusqu'à 10B" --> RT["Exécuter tests/ (scripts/test-consolidated.{ps1,sh})"]
    Q1 -- "Comparer 4 langages sous contrat strict ou étudier une méthode TDD/polyglotte" --> R2["Choisir FibPolyglotte/ (Fib, 549 tests, ADR-0006)"]
    Q1 -- "Calculer F(n) rapidement en Go pur sans GPU (CLI, TUI, jusqu'à 10B)" --> R1["Choisir FibCPU/ (FibCalc, 8,80 s à 10B, gc=0)"]
    Q1 -- "Atteindre le débit maximal à 1B–10B+ (AVX2 FLINT ou CUDA < 1 s) avec preuve < 2 Ko" --> Q2{"Disposez-vous d'un GPU NVIDIA (local WSL2 ou Colab opt-in) ?"}
    Q2 -- "Oui : RTX 5080 / L4 / T4 (FP64 lent)" --> R3A["Choisir FibGPU/ --engine cuda-ntt (10B en 0,96 s compute / 1,43 s wall)"]
    Q2 -- "Oui : A100 / H100 (FP64 natif 1:2)" --> R3B["Choisir FibGPU/ --engine cuda-cufft (10B en 781 ms sur A100)"]
    Q2 -- "Non : CPU Linux/WSL2 AVX2 uniquement" --> R3C["Choisir FibGPU/ --engine cpu-flint (10B en 6,70 s compute / 9,38 s wall)"]
```

### Matrice de choix par besoin

| Besoin / scénario d'usage | Approche recommandée | Pourquoi | Limite à garder en tête |
|---|---|---|---|
| **Calculer $F(n)$ en binaire/`sci` sur un poste sans GPU (Windows/macOS/Linux, jusqu'à `10B`)** | **`FibCPU/` (FibCalc)** | Binaire Go autonome, `27,7 ms` à `10M`, `135,5 ms` à `100M`, **`8,80 s`** compute / `13,56 s` wall à `10B` (`gc=0`), TUI et `-list`/`-range`. | Consomme `~10,9 GiB` de RAM à `10B` ; plus lent que `cuda-ntt` au-delà de `100M`. |
| **Explorer la Clean Architecture Go et l'optimisation mémoire/GC/PGO** | **`FibCPU/` (FibCalc)** | 23 paquets / 48 arêtes verrouillées, **16 ADR**, `largeWordPools`, `parallelSteal`, artefacts `benchstat` ABBA. | Surface de code la plus large (`24 047` LOC prod / `37 228` LOC tests). |
| **Étudier la portabilité et les moteurs NTT binaires en stdlib pure entre 4 langages** | **`FibPolyglotte/` (Fib)** | 4 implémentations indépendantes, **549 tests** de contrat binaire, `oracle.fibc`, Go/Rust à `19–22 s` à `10B`, listes streaming `<= 100 000`. | Duplication ×4 (`77` gardes `PERF-*`) ; Python limité à Karatsuba (`<= 10M` en suite rapide). |
| **Calculer $F(10B)$ sous la seconde avec empreinte RAM hôte minimale (`141 MiB`)** | **`FibGPU/` (`cuda-ntt` / `cuda-cufft`)** | `963 ms` compute / `1,43 s` wall sur RTX 5080 (`0 CU`), `781 ms` sur `A100`, preuve `< 2 Ko` *commit-then-challenge* v2, `--zstd`. | Moteurs natifs sous Linux/WSL2 uniquement ; `cuda-cufft` exige `> 19,56 Go` VRAM à `10B` (`exit 4` sur 16 Gio). |
| **Exécuter un calcul lourd sur GPU cloud avec garde-fous de coûts** | **`FibGPU/` (`--target colab`)** | `0 CU` par défaut, `SessionGuard` vérifié (`0` orphelin sur campagne `2,53 CU`), `colab doctor`, déploiement SHA-256, durcissement `3941b4e` (`classifyExitZeroStderrAuth`, `wslpath -u`). | Dépend de WSL2 + `google-colab-cli 0.8.1` (`--auth=adc`) ; `G4`/`H100` soumis à disponibilité ; TPU exclus. |
| **Vérifier la non-régression et la parité SHA-256 inter-approches (`0 CU`)** | **`tests/` (`scripts/test-consolidated.{ps1,sh}`)** | Valide 11 cibles + `fibgpu verify` en `28 s` (`standard`), `22,3 s` (`high` `1M..1B`) et `90,2 s` (`extreme` `10B` streaming `O(1)` RAM) avec rapport `.json`/`.md`. | Cibles `FibGPU` sautées gracieusement (`t.Skip`) si WSL2 ou CUDA est absent. |
| **Piloter les 3 approches, comparer, inspecter `.fibc` et explorer l'architecture** | **[`cockpit/`](../cockpit/README.md) & [`architecture/atlas/`](atlas/index.html)** | Interface locale `127.0.0.1:8765` (`0 CU`), **Black Dark Blueprint** WCAG AA/AAA, 7 vues / 12 vues fonctionnelles, 42 REST + 2 SSE, 16 `ErrorActionID`, Atlas 100 % hors ligne intégré. | Exécution strictement locale (boucle `127.0.0.1` seule) ; Colab demeure double opt-in. |

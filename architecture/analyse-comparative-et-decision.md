# Analyse comparative et guide de décision

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md) · **Analyse comparative et décision (ici)** · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)

Ce document compare les quatre approches du monorepo [`agbruneau/Fibonacci`](../README.md) — leur validation transversale par la [suite consolidée `tests/`](../tests/README.md) et leur pilotage unifié par [Web Cockpit (`cockpit/`)](../cockpit/README.md) et l'[Atlas interactif](atlas/index.html) — sur six axes d'architecture, recense les synergies réalisées et potentielles, puis propose un guide de choix opérationnel. Tous les chiffres proviennent des mesures vérifiées du dépôt et des exécutions en direct `1M..100B` (`0 CU`).

---

## 1. Comparaison transversale sur six axes

### Axe 1 — Algorithmes, arithmétique grands entiers et convergence binaire

Les quatre sous-projets convergent sur deux fondamentaux : le **Fast Doubling à 2 carrés par bit** (Takahashi / GMP) et une **chaîne 100 % binaire** (format `"FIBC"` v1 + notation scientifique `O(1)` sans `float64`, **zéro conversion base 10** dans les quatre modules, étendu par `"FIBS"` v1 et `"FIBM"` v1 côté [`FibCPUGPU/internal/fibc`](../FibCPUGPU/internal/fibc/doc.go)).

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` | `FibCPUGPU/` |
|---|---|---|---|---|
| **Algorithme par défaut** | Takahashi 2 carrés + 1 produit final ; préfixe `uint64` (`n <= 93`) | Go/Rust/Py : GMP 2 carrés + 1 produit ; **TS : Lucas** sous `8M` puis GMP 2 carrés NTT | Takahashi 2 carrés sur les 3 moteurs (`cpu-flint`, `cuda-cufft`, `cuda-ntt`) | Takahashi 2 carrés (`C2` CPU, `C3` CUDA 3×64b) + **`Milestone DAG` (`C4`)** + `L1-Tiled`/`stride`/`stream` (`C5`) |
| **Autres modes & listes** | `matrix` (symétrique 3 produits / 2 carrés + Strassen), `fft`, `gmp`, `-list` / `-range` streaming `"FIBC"` v1 | `iterative`, `matrix` (3 carrés), `--list N\|A..B\|n1,n2,...` streaming `O(N)` RAM (`MAX_LIST = 100 000`) | `list` natif streaming (`--list-range` / `--list-stdin` sur `cpu-flint` et `cuda-ntt`) | `list` `Milestone DAG` (`-35,10 %` NTT), `range` `L1-Tiled` / `range_hbm.cu`, `stride` $Q^\Delta$ (4 régimes), **`stream` `0..100B`** ($O(1)$ RAM, `Q64.64`/`Q116.76` + `BF512`) |
| **Multiplication asymptotique** | `internal/bigfft` : **hybride Fermat** (`<= 192M` mots, récursif `> 1 152` mots, `ADR-0016`) + **NTT 3×64b `5-smooth` 4-step** (`> 192M` mots, Garner 192b, Direct / Compact Karatsuba, `ADR-0017`) | Go/Rust : **NTT binaire `2^32`** (2×64b, CRT 128b) ; TS : **NTT `2^26`** (3×32b) ; Python : **`int` Karatsuba** (`ADR-0006`) | `flint_mpn_sqr` (FLINT `3.6.0` AVX2), `CUFFT_D2Z`/`Z2D` FP64 R2C + `SignedCarryOp`, ou `cuda-ntt` 4-step 2×64b + radix-3 + CRT + CUB | `C2` CPU `SB→KA→Toom-3→NTT 3×64b` (Mont `0 DIVQ`) ; `C3` CUDA **NTT 3×64b** + préfixe **`C(0-compact)` 100 % VRAM (`0→25B`)** + **`C(i)` prioritaire devant `C(ii-b)`** + `Pipeline3Stage` `MADV_HUGEPAGE` + `C(iii)` Bailey (`N_fft=2^32`) + `"spill-odirect"` |
| **Sortie & codecs (`internal/fibc`)** | **Zéro base 10** : `-format none\|bin\|sci`, `-precision 1..34` (`internal/fibc` `256 KiB` déroulé `4×`, `0 unsafe`) | **Zéro base 10 (`ADR-0006`)** : `--format bin\|exp\|none`, `--exp`, `--precision 1..34` | **Zéro base 10** : `"FIBC"` v1 (+ `--zstd` xxHash64), `sci` `O(1)` (`internal/fibc`) | **Zéro base 10** : feuille pure **`FibCPUGPU/internal/fibc`** (`"FIBC"` v1 + Möller–Granlund, **`"FIBS"` v1** blocs 64 termes + SHA-256, **`"FIBM"` v1** bijection/`crt2x32` + SHA-256, `sci` `O(1)` tables `2 048` bits, `zstd` subprocess sans shell) |
| **Parallélisme** | Hybride P/E-cores : `errgroup`, `(1M, 4M]`, FFT récursive `parallelSteal` | Multi-cœurs stdlib dans NTT (Go `WaitGroup`, Rust `thread::scope`, TS `worker_threads`) ; Python mono-thread | CPU AVX2 (`T <= 8`, bascule `T = 7`) ; parallélisme massif GPU VRAM (`cuda-ntt`/`cuda-cufft`) | CPU `parallelSteal` (`+26,90 %`/`+30,24 %`), `TransformCache REV-14`, GPU GDDR7 (`152,55 G-papillons/s`, `819,31 Go/s`) et **orchestration 4 piliers `J5`** (`--target hybrid`) |

**Enseignement clé** : l'élimination complète de la base 10 (`d47b6ab` / `be9d1bb`, `ADR-0006`) et l'introduction de [`FibCPUGPU/internal/fibc`](../FibCPUGPU/internal/fibc/doc.go) unifient désormais les quatre laboratoires autour du format `"FIBC"` v1 et de `sci` `O(1)`, tout en ouvrant le streaming binaire massif (`"FIBS"` v1 et `"FIBM"` v1) et la certification exacte locale jusqu'à `100B` (`13,9716 Go`).

---

### Axe 2 — Architecture logicielle et frontières

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` | `FibCPUGPU/` | `tests/` (Consolidé) |
|---|---|---|---|---|---|
| **Topologie** | Monolithe modulaire Go en Clean Architecture (`cmd → app → orchestration → fibonacci → bigfft`) | 4 implémentations isolées à **2 *seams*** (bib + CLI manuelle), **0 code partagé** ([`ADR-0001`](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) | Orchestrateur Go en couches + workers natifs C/CUDA découplés par JSONL v2 | Orchestrateur Go en couches + workers natifs C++20/CUDA découplés par **IPC JSONL v3** | Module Go boîte noire autonome (`./fibc`, `./runner`, `./conformance`, `./highvalue`) |
| **Taille & structure** | **23 paquets Go** (`internal/fibc` inclus), **48 arêtes** exactes | 4 langages indépendants + harnais `contracts/` | **9 paquets Go** (3 feuilles pures, 2 `*_test.go`-only) + `cpu-flint` + `cuda` | **11 paquets Go** (**5 feuilles pures** : `colab`, `dag`, **`fibc`**, `oracle`, `sysinfo` ; 2 `*_test.go`-only) + `engines/{common,cpu,cuda}` | **4 paquets Go**, **13 cibles** + `fibgpu`/`fibcpugpu verify`, 2 lanceurs (`scripts/test-consolidated.{ps1,sh}`) |
| **Garde mécanique** | Liste blanche exhaustive de **48 arêtes** ([`internal/arch_test.go`](../FibCPU/internal/arch_test.go)) | Frontière `HAR-6` + **77 gardes `PERF-*`** | Bijection **9 paquets / 9 arêtes** + **10 invariants** (`MonorepoIsolation`, `NoBase10Residuals`) | Bijection **11 paquets / 12 arêtes / 5 feuilles** + **12 invariants** (`NoShellInjection`, `ZeroCULocalPaths`, `NoColabTPU`, `NoNeighborInternalImports`) | Garde `0 CU` stricte (`ErrColabForbidden` + tests négatifs), 4 paliers dont **`ultra`** |
| **Dépendances tierces** | Modérées (Bubble Tea, `gopsutil`, `gopter`, `gmp` optionnel) | Go/TS/Python : **0 runtime** ; Rust : `num-bigint 0.5.1` | Orchestrateur Go : **0 dép. tierce** ; natif : FLINT/GMP/MPFR/zstd/CUDA | Orchestrateur Go : **0 dép. tierce** ; natif C++20/CUDA : **0 lien GMP/Zstd/cuFFT** (`--cudart static`) | **0 dépendance externe** (stdlib Go pure) |

---

### Axe 3 — Contrats, vérification d'exactitude et suite consolidée

Les quatre approches refusent toute vérification tautologique et sont réunies sous la couche de validation transversale `tests/` :

| Dimension | `FibCPU/` (FibCalc) | `FibPolyglotte/` (Fib) | `FibGPU/` | `FibCPUGPU/` | `tests/` (Consolidé) |
|---|---|---|---|---|---|
| **Oracle de référence** | **26 goldens** (`N <= 200 000`) via `cmd/generate-golden` | **2 001 trames `"FIBC"` v1** (`contracts/oracle.fibc`, `229 Ko`, Binet `math.isqrt`, `ORA-01..06`) | **6 vecteurs `.fibc`**, Binet `ExpectedSci`, `FastDoublingModPairUint64`, **pont SHA-256 `FibCPU`** + 26 goldens | **6 vecteurs `.fibc`** alignés sur `FibGPU/contracts`, Binet `internal/oracle`, `FastDoubling`, pont SHA-256 `FibCPU`, parité 7 voies `stream` | Consomme `fibonacci_golden.json`, `oracle.fibc` et 8 premiers indépendants (`FastDoublingModUint64`) |
| **Vérification grande échelle** | `-algo all` (`big.Int.Cmp`, code `3`), 4 propriétés `gopter`, **6 cibles `testing.F`** | `echelle.ts` streaming `O(1)` (`bitlen`, `low64`, `F(2000)`, `mod 10^9+7`, `998244353`, SHA-256), Cassini | Protocole JSONL v2 `< 2 Ko` : 8 premiers hors 36 `FORBIDDEN_PRIMES`, 16 résidus, `cassini_ok`, `doubling_ok` ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$) | **IPC JSONL v3 `< 2 Ko`** (`INIT → COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM → DONE`, `--ipc-out` Mode B), 8 premiers hors **`39` `FORBIDDEN_PRIMES`** ($P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`), `k_check_tail_zero`, **`internal/fibc`** (`96,9 %`/`95,4 %`, **`10,7M`** fuzz execs) | Parité SHA-256 streaming `O(1)` RAM sur `1M..10B`, **palier `ultra`** (`50B`/`100B` preuve `< 2 Ko` + `stream 0..1B`), 352 contrôles `sci`, `fibgpu`/`fibcpugpu verify` croisés |
| **Contrat CLI & erreurs** | E2E boîte noire (`bin`, `sci`, `list`, `range`) + garde AST | **549 tests** (`4 × 132` CLI + `6` ORA + `15` HAR) + boucle différentielle | Harnais binaire compilé (`NoGoRunInContracts`), `28/28` `FM`, JSON `schema_version = 2` | Harnais binaire compilé (`NoGoRunInContracts`), **`32/32` `FM-01`–`FM-32`**, JSON `schema_version = 1`, tolérance `2>&-` & `EPIPE` | **30 tests** top-level (`11+6+9+4`), contrats d'erreur négatifs, normalisation codes de sortie, garde VRAM `cuda-cufft` `exit 4` |
| **Codes de sortie** | `0` ok · `1` générique · `2` timeout · `3` mismatch · `4` config/RAM · `130` signal | `0` ok · `2` usage · `3` mismatch | `0` ok · `2` usage (`0 CU`) · `3` vérif/format · `4` infra/RAM/VRAM · `5` timeout/signal | **`0` ok · `2` usage (`0 CU`) · `3` vérif/format/`tail_zero` · `4` infra/RAM/VRAM/disque/`FAT32` · `5` timeout/signal** | Normalisés par `./runner` et `cockpit/internal/adapters/exitnorm.go` (seuls `0` et `3` communs partout) |

---

### Axe 4 — Performance et passage à l'échelle (mesures directes sur même hôte)

Grâce à la convergence `"FIBC"` v1 et à la campagne séquentielle `2026-12-15` (Piste C `FibCPU` `ADR-0017` + Piste 2 `FibCPUGPU`), toutes les cibles sont mesurées **sur le même hôte** (`Intel Core Ultra 9 275HX` 24C/24T, 63,38 Gio DDR5, WSL2 `52G` RAM / `0` swap, `RTX 5080 Laptop 16 Gio`, Windows 11 + WSL2, `0 CU`) avec **parité cryptographique `SHA-256` `"FIBC"` v1 `64/64` exacte `FibCPU` ≡ `FibCPUGPU` jusqu'à `100B`** :

| Échelle | $N$ | `bitlen` | `SHA-256[:12]` | `sci` (`P = 7`) | Repères vérifiés en direct (`2026-12-15` Piste C / Piste 2 & `tests/`, `0 CU`) |
|---|---:|---:|---|---|---|
| **`1M`** | `1 000 000` | `694 241` | `465629b3b1ae` | `1.953282e+208987` | `poly:go` **10,5 ms** · `poly:rust` 11,0 ms · `fibcpu:fast` 14,4 ms · `poly:py` 40,8 ms · `poly:ts` 43,5 ms · `cpu-flint` 129,5 ms · `fibcpugpu:cuda` 320,8 ms (`11,3` compute) · `cuda-ntt` 360,8 ms |
| **`10M`** | `10 000 000` | `6 942 418` | `eecaad085086` | `1.129834e+2089876` | `fibcpu:fast` **27,7 ms** · `poly:go` 37,5 ms · `poly:rust` 41,4 ms · `cpu-flint` 115,4 ms · `fibcpugpu:cuda` 255,3 ms (`12,9` compute) · `cuda-ntt` 323,8 ms · `poly:ts` 610,4 ms · `poly:py` 732,8 ms |
| **`100M`** | `100 000 000` | `69 424 191` | `db66424f296e` | `4.737103e+20898763` | `fibcpu:fast` **69 ms** calc / **111 ms** Win (`81 ms` / `110 ms` WSL2) · `cpu-flint` 174,1 ms · `poly:go` 266,6 ms · `fibcpugpu:cuda` 284,5 ms (`19,3` compute) · `poly:rust` 293,0 ms · `cuda-ntt` 350,7 ms · `fibcpugpu:cpu` 612,0 ms Win / 866,5 ms WSL2 |
| **`1B`** | `1 000 000 000` | `694 241 913` | `c084099bdc04` | `7.952318e+208987639` | **`fibcpugpu:cuda`** **`345,5 ms`** WSL2 (**`61,6 ms`** compute, `bin 529 ms`, `0,15 Gio` ; `630,9 ms` Win) · `cuda-ntt` 476,9 ms · `cuda-cufft` 625,5 ms · `cpu-flint` 756,6 ms · **`fibcpu:fast`** **`718 ms`** calc / `771 ms` Win (`836 ms` / `890 ms` WSL2, `bin 939 ms`) · `poly:rust` 1,94 s · `poly:go` 2,23 s · `fibcpugpu:cpu` 4,00 s Win / 5,31 s WSL2 |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `725499faec5b` | `1.413521e+2089876402` | **`fibcpugpu:cuda`** **`1,092 s`** WSL2 (**`506,1 ms`** compute, `0,15 Gio`, `bin 2,36 s`, **`4,76×`** ; `1,331 s` Win / `480,3 ms` compute) · `cuda-ntt` `1,430 s` (`962,8 ms` compute) · **`fibcpu:fast`** **`8,130 s`** calc / `8,46 s` Win (`8,781 s` / `8,96 s` WSL2, `bin 9,97 s`, `gc=0`) · `cpu-flint` 9,38 s · `poly:rust` 19,23 s · `poly:go` 21,93 s · `fibcpugpu:cpu` 35,61 s Win / 45,16 s WSL2 |
| **`50B`** | `50 000 000 000` | `34 712 095 681` | `684aaf382834` | `1.410755e+10449382012` | **`fibcpugpu:cuda`** (`0 CU` local) : **`8,243 s`** WSL2 (`6,306 s` compute, `C(i)-2buf`, `16,66 Gio`, `bin 16,35 s`, **`2,99×`**) / **`8,295 s`** Win · **`fibcpu:fast`** (`0 CU`, Go pur sans GPU) : **`58,36 s`** wall WSL2 (`23,27 Gio`) / `62,78 s` Win (`20,22 Gio`) ; Compact `36G` : `1m 13,65 s` (`15,77 Gio`) |
| **`100B`** | `100 000 000 000` | `69 424 191 362` | `a958718e6c54` | `4.450291e+20898764024` | **`fibcpugpu:cuda`** (`0 CU` local) : **`18,549 s`** Win (`14,820 s` compute, **`3,41×`**) / **`18,777 s`** JSON wall WSL2 (`17,71 s` time, `15,291 s` compute, `C(i)`, `28,78 Gio`, `bin 38,58 s`, **`3,56×`**) ; `--spill on` : `38,28 s` WSL2 (`20,74 Gio`) / `38,50 s` Win · **`fibcpu:fast`** (`0 CU`, Go pur sans GPU) : **`1m 59,78 s`** wall WSL2 Direct (`40,39 Gio`, `2129 %` CPU) / `2m 13,40 s` calc Win (`40,41 Gio`) ; Compact `44G` : **`2m 35,72 s`** (`28,32 Gio <= 32 Gio`) |

**Compléments streaming `0..100B`, `Milestone DAG` & Colab opt-in** :
- **Streaming `0..100B` (`FibCPUGPU C5`, RTX 5080, `0 CU`)** : `mod 2^64` brut `22,81 ms`, digest 3-hash **`372,65 ms`** (`2^64`), **`1 442,78 ms`** (`sci P=7`, `bf512=0`), **`2 635,53 ms`** (`sci P=34`, `bf512=0`), GDDR7 `819,31 Go/s` (`Leapfrog Q^32`) / `778,90 Go/s` (`smem 32x33`).
- **`Milestone DAG` (`FibCPUGPU C4`, `{1B, 10B, 50B, 100B}`, `0 CU`)** : **`19,888 s`** wall Windows (`compute 17,775 s`, `verify 1,761 s`, `-30,96 %` vs `4×calc`, **`3,17×` plus rapide** vs `63,00 s` avant Piste 2) et `24,493 s` WSL2 (`36,87 Gio`, `29` nœuds, `dag_savings = 35,1 %`, `milestones.fibc = 13,9716 Go`).
- **Google Colab opt-in** : `FibGPU` (`2,53 CU`, `10B` session chaude) : **`A100 cuda-cufft` `780,6 ms`**, `A100 cuda-ntt` `944,8 ms`, `L4` `1,92 s`, `T4` `3,22 s` ; `FibCPUGPU J5` (`0,19 CU <= 0,33 CU`, `0` fuite) : `T4` `1B` `921 ms` / `10B` `9,12 s` (`--remote-build`), `stream 0..100M` 4 piliers `37,99 ms` compute.

**Lecture des régimes d'échelle (post-Piste C & Piste 2)** :
- **$N \le 1M$** : le démarrage du processus et le pont WSL2/CUDA dominent (`poly:go` `10,5 ms`, `poly:rust` `11,0 ms`, `fibcpu:fast` `14,4 ms`).
- **$10M$–$100M$** : `FibCPU` (`27,7 ms` à `10M`, **`69 ms` calc / `111 ms` wall Win à `100M`**) et `FibGPU cpu-flint` dominent le CPU ; `poly:py` reste exploitable jusqu'à `10M` (`732,8 ms`).
- **$1B$–$10B$ (GPU CUDA)** : grâce au préfixe `C(0-compact)` / `C(0-direct)` 100 % VRAM (Piste 2), **`FibCPUGPU` dépasse désormais `FibGPU cuda-ntt`** dès `1B` (`61,6 ms` compute / `345,5 ms` wall WSL2 vs `476,9 ms`) et `10B` (**`506,1 ms` compute / `1,092 s` wall WSL2** et `480,3 ms` compute Win, `0,15 Gio` RAM, vs `962,8 ms` / `1,43 s` pour `FibGPU cuda-ntt`).
- **$50B$–$100B$ local (`0 CU`) — deux moteurs certifiés en parité SHA-256 `64/64`** : **`FibCPUGPU`** mène avec GPU CUDA (**`8,24 s`** `50B`, **`18,55 s` Win / `18,78 s` WSL2** à `100B`, `38,28 s` en `--spill on`, `19,89 s` en `Milestone DAG`), tandis que **`FibCPU` (`ADR-0017`) certifie désormais `50B` (`58,36 s`) et `100B` (`1m 59,78 s` Direct `40,39 Gio` / `2m 35,72 s` Compact `28,32 Gio`) en Go pur sans GPU**.

---

### Axe 5 — Outillage, CI et portabilité

| Dimension | `FibCPU/` | `FibPolyglotte/` | `FibGPU/` | `FibCPUGPU/` | `tests/` (Consolidé) |
|---|---|---|---|---|---|
| **Portes qualité locales** | `scripts/check.ps1` / `scripts/check.sh` | `npm run check`, `contract`, `differentiel`, `bench`, `echelle` | `check.ps1`, `check.sh`, `check-wsl.sh` (`0 CU`), `check-colab-smoke.sh` (opt-in) | **`check.ps1`**, **`make check`**, **`check-wsl.sh`** (`0 CU`), **`check-colab-{cpu,gpu}-smoke.sh`** (opt-in `J5`) | `scripts/test-consolidated.ps1` (Win) & `.sh` (Linux/WSL2), `0 CU` strict |
| **Couverture / indicateurs** | **93,4 %** Win / **93,3 %** WSL2 (`>= 90 %`), `0 unsafe`, `6` fuzzers, `0` lint/CVE | **549 tests** contrat, **77 gardes `PERF-*`**, `57/64` mutants ; pas de linter Python | **90,4 %** Win / **90,9 %** WSL (`>= 90 %`), `118` tests Go, **10 invariants**, `28/28` `FM`, `87/87` audit | **91,1 %** Win / **90,7 %** WSL (`internal/fibc` **96,9 %** / **95,4 %**, **`10,7M`** fuzz), **12 invariants**, `32/32` `FM`, `0` spill PTX/`zmm`, `0` lint/CVE | **30 tests** (`11+6+9+4`), **13 cibles** + `verify`, paliers `standard`..**`ultra`**, `go vet`/`gofmt` propres |
| **Portabilité** | Windows, Linux, macOS, WSL2 (`-tags purego` / `-tags gmp`) | Windows 11 & Linux (`CLI-V04` sauté sous Windows) | Go partout ; natifs Linux/WSL2 AVX2 + CUDA 13.0 ; Colab via WSL2 | Go + `C2` CPU Windows & Linux/WSL2 ; CUDA `sm_75..sm_120` Linux/WSL2 ; `zstd` repli WSL ; Colab 4 piliers via WSL2 | Windows PS 5.1/7+ (pont `wsl -e` gracieux `t.Skip`) et Linux/WSL2 |
| **CI GitHub Actions racine** | Workflow interne inactif à la racine | Aucun | Aucun | Aucun | Aucun (prêt à être branché en `0 CU`) |

---

### Axe 6 — Méthodologie, gouvernance (**25 ADR**) et dette résiduelle

- **Gouvernance ADR consolidée (25 ADR)** :
  - `FibCPU` : **17 ADR** (`0001`–`0017`, incluant `v5.1.0`, `10B` + `REV-14` et le moteur hybride Fermat + NTT 3×64b `5-smooth` jusqu'à `100B` dans [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)).
  - `FibPolyglotte` : **6 ADR** (`0001`–`0006`, de l'indépendance des langages jusqu'à l'élimination totale de la base 10 et l'arbitrage explicite sur Python).
  - `FibGPU` : **1 ADR** (`0001-architecture.md`, `D1`–`D13`) validé par les campagnes RTX 5080 et Colab (`A100`/`L4`/`T4`).
  - `FibCPUGPU` : **1 ADR** ([`0001-architecture.md`](../FibCPUGPU/docs/adr/0001-architecture.md), `2026-12-13`, amendé Piste 2 `2026-12-15`, *Accepted*, `52` décisions `GM-*` closes) validé par les audits `J1`–`J5` et la campagne Piste 2 (`100B` local `0 CU` en `18,55 s`, `internal/fibc` et `J5` `0,19 CU`).
- **Dette d'intégration résiduelle** : absence de workflow `.github/workflows/` à la racine, historique/issues antérieurs conservés dans `FiboGo` et `FiboPolyGlotte`, duplication ×4 dans `FibPolyglotte` (et linter Python absent), quirk `fibgpu list --engine cuda-cufft` sans `--allow-slow-fp64`, instantané Atlas Archify (`e9e53d8`, `2026-12-11`) antérieur à `FibCPUGPU/` (sans diagnostic `fibcpugpu-go`), et capacité `G4` 96 Go non mesurée côté **`FibGPU` uniquement** (`100B` étant désormais certifié localement à `0 CU` dans `FibCPUGPU`).

---

## 2. Synergies réalisées et potentielles

### Synergies réalisées (vérifiées dans le dépôt)

1. **Convergence universelle `"FIBC"` v1 + `sci` `O(1)` et extension streaming `FibCPUGPU/internal/fibc`** : les quatre laboratoires produisent et vérifient exactement la même trame `"FIBC"` v1 et le même format `sci` `O(1)` sans `float64`, tandis que `FibCPUGPU/internal/fibc` ajoute les codecs streaming `"FIBS"` v1, `"FIBM"` v1 et le streaming `zstd` sans shell (`96,9 %`/`95,4 %`, `10,7M` fuzz).
2. **Ponts binaires SHA-256 en lecture seule (`FibGPU` & `FibCPUGPU` → `FibCPU`)** : parité SHA-256 `"FIBC"` v1 directe jusqu'à `N <= 10^8` sans aucune conversion décimale, sous garde `MonorepoIsolation`.
3. **Suite de tests consolidée multi-approches (`tests/` + `scripts/test-consolidated.{ps1,sh}`)** : module Go pur (`0` dép., `0 CU`) unifiant **13 cibles** locales + `fibgpu verify` / `fibcpugpu verify` (**30 tests**), de `F(0)` jusqu'à `10B` (`extreme`) et **`50B`/`100B` + `stream 0..1B` (`ultra`)**.
4. **Pilotage unifié par Web Cockpit (`cockpit/`) et Atlas interactif (`architecture/atlas/`)** : serveur Go `1.26` (**`21` paquets**, **`47` routes REST + `2` SSE = `52` HTTP**, `16` événements SSE, `16` `ErrorActionID`, **`6` invariants AST** dont `NoHybridFlagOutsideColab`, boucle `127.0.0.1:8765`, `0 CU` par défaut, `os.Root`) embarquant une SPA React `19` en thème **Black Dark Blueprint** (`7` `@layer` CSS, WCAG AA/AAA/1.4.11, `7` vues principales / **`13` vues fonctionnelles**, **`5` onglets Experts** dont `FibCPUGPU`, **`22` suites / `125` tests Vitest**, `4` specs / `11` tests Playwright E2E) et l'Atlas interactif **100 % hors ligne**.
5. **Transfert de motifs d'ingénierie** : Takahashi 2 carrés, liste blanche d'imports `arch_test.go` (`FibCPU` 48 arêtes, `FibGPU` 9 arêtes, `FibCPUGPU` 12 arêtes), `TransformCache REV-14` et `parallelSteal` portés de `FibCPU` vers `FibCPUGPU`, outillage épinglé `tools.env`, analyse manuelle d'`argv`, `SessionGuard`/`ClusterGuard` et sonde `stderr` fermé (`2>&-`).

### Synergies potentielles (prochaines évolutions)

1. **CI GitHub Actions à la racine du monorepo (`0 CU`)** : ajouter `.github/workflows/` filtré par chemin exécutant les portes locales des 4 approches + `cockpit/` + `bash scripts/test-consolidated.sh --tier standard`.
2. **Rafraîchissement de l'Atlas Archify** : ajouter le 6e diagnostic `fibcpugpu-go` (`archify code-analysis prepare FibCPUGPU --out <tmp> --language go`) et synchroniser `manifest.json`/`manifest-data.js`/`index.html`.
3. **Validation `100B..2,227 × 10^11` spécifique à `FibGPU` sur GPU 96 Go (`G4`)** : comparer la NTT 2×64b full-VRAM `FibGPU` face au `100B` déjà certifié dans `FibCPUGPU`.
4. **Hygiène ciblée** : ajouter `ruff`/`mypy` dans `FibPolyglotte` `check:py`, propager `--allow-slow-fp64` dans `FibGPU` `cmd_list.go`, et étendre l'A/B de `FibPolyglotte/contracts/bench.ts` à `--time`.

---

## 3. Matrice et guide de décision

### Arbre de décision

```mermaid
flowchart TD
    Q1{"Quel est l'objectif principal ?"}
    Q1 -- "Piloter visuellement les 4 approches, inspecter .fibc ou explorer l'Atlas (0 CU)" --> RC["Lancer Web Cockpit (scripts/cockpit.{ps1,sh}) ou ouvrir architecture/atlas/index.html"]
    Q1 -- "Valider la parité multi-approches (13 cibles, 0 CU) jusqu'à 100B" --> RT["Exécuter tests/ (scripts/test-consolidated.{ps1,sh}, paliers standard..ultra)"]
    Q1 -- "Comparer 4 langages sous contrat strict ou étudier une méthode polyglotte" --> R2["Choisir FibPolyglotte/ (Fib, 549 tests, ADR-0006)"]
    Q1 -- "Calculer F(n) en Go pur sans GPU jusqu'à 100B (CLI, TUI)" --> R1["Choisir FibCPU/ (FibCalc, 10B en 8,13 s / 100B en 1m 59,8 s Direct ou 28,3 Gio Compact)"]
    Q1 -- "Débit GPU maximal 1B..100B local 0 CU, stream 0..100B, range/stride, DAG ou Colab 4 piliers" --> R4["Choisir FibCPUGPU/ (10B en 1,09 s, 50B en 8,24 s, 100B en 18,55 s local 0 CU, DAG 19,89 s, J5)"]
    Q1 -- "Explorer cuFFT FP64 (A100), FLINT AVX2 ou NTT 2x64b dédié 1B–10B" --> Q2{"Accélérateur disponible ?"}
    Q2 -- "RTX 5080 / L4 / T4 (NTT 2x64b)" --> R3A["Choisir FibGPU/ --engine cuda-ntt (10B en 0,96 s compute / 1,43 s wall)"]
    Q2 -- "A100 / H100 (FP64 natif 1:2)" --> R3B["Choisir FibGPU/ --engine cuda-cufft (10B en 781 ms sur A100)"]
    Q2 -- "CPU Linux/WSL2 AVX2 uniquement" --> R3C["Choisir FibGPU/ --engine cpu-flint (10B en 6,70 s compute / 9,38 s wall)"]
```

### Matrice de choix par besoin

| Besoin / scénario d'usage | Approche recommandée | Pourquoi | Limite à garder en tête |
|---|---|---|---|
| **Calculer `1B` à `100B` (`13,9716 Go`) au débit GPU maximal local (`0 CU`)** | **`FibCPUGPU/` (`cuda` Piste 2 + `C(0-compact)` / `spill-odirect` / `C(iii)`)** | Mène désormais sur toute la plage `1B..100B` (`1B` `345,5 ms`, `10B` **`1,092 s`** WSL2 / `506 ms` compute, `50B` **`8,243 s`**, `100B` **`18,55 s` Win / `18,78 s` WSL2**, `--spill on` `38,28 s` / `20,74 Gio`, repli `C(iii)` jusqu'à `2,20 GiB` VRAM). | Latence d'init `wsl.exe`/CUDA sous `100M` ; CUDA requiert Linux/WSL2. |
| **Streamer `0..100B` (`mod`, `sci`, `"FIBS"`/`"FIBM"` v1), calculer des plages `range` / `stride` $Q^\Delta$ ou des jalons `Milestone DAG`** | **`FibCPUGPU/` (`C4` + `C5` + `internal/fibc`)** | `0..100B` en `372,6 ms` (`2^64`) / `1,44 s` (`P=7`) / `2,64 s` (`P=34`), `L1-Tiled` `4 567 t/s` à `1B`, `Milestone DAG` **`19,888 s`** Win (`3,17×`), validation `"FIBS"`/`"FIBM"` à `> 3 Go/s`. | Moteurs CUDA requis sous Linux/WSL2 pour les débits GDDR7 (`819 Go/s`). |
| **Orchestrer un calcul ou streaming hybride sur Colab 4 piliers (`J5`)** | **`FibCPUGPU/` (`--target colab\|hybrid`)** | Jusqu'à `1` GPU + `3` CPU Colab combinés au poste local, *pull-queue*, `ClusterGuard`, `WallClockBreaker` (`0,19 CU` sur campagne `J5`, `0` fuite). | Opt-in via WSL2 + `google-colab-cli` ; TPU exclus ; `100B` reste plus rapide et gratuit en local. |
| **Calculer $F(n)$ en binaire/`sci` sans GPU jusqu'à `100B` (Windows/macOS/Linux)** | **`FibCPU/` (FibCalc, `ADR-0017`)** | Binaire Go pur autonome (`0 unsafe`), `69 ms` (`100M`), **`8,13 s`** Win / `8,78 s` WSL2 (`10B`, `gc=0`), `58,36 s` (`50B`), **`1m 59,78 s`** Direct (`40,39 Gio`) ou **`2m 35,72 s`** Compact (`28,32 Gio`) à `100B`, TUI, Clean Architecture 23 paquets / 48 arêtes, **17 ADR**. | `~6,4×` plus lent que `FibCPUGPU` CUDA à `100B` ; nécessite `~28–40 Gio` RAM pour `100B`. |
| **Comparer `cuFFT` FP64 (`A100`), `cpu-flint` AVX2 ou NTT 2×64b (`1B`–`10B`)** | **`FibGPU/` (`cuda-ntt` / `cuda-cufft` / `cpu-flint`)** | `781 ms` sur `A100 cuda-cufft`, `963 ms` compute / `1,43 s` wall sur RTX 5080 (`0 CU`), `cpu-flint` `6,70 s` à `10B`, preuve `< 2 Ko` JSONL v2, `--zstd`. | Moteurs natifs Linux/WSL2 ; `cuda-cufft` exige `> 19,56 Go` VRAM à `10B` ; `100B` exige `G4` 96 Go. |
| **Comparer Go, Rust, TypeScript et Python sous contrat binaire strict** | **`FibPolyglotte/` (Fib)** | 4 implémentations sans code partagé, **549 tests**, `oracle.fibc`, Go/Rust NTT à `19–22 s` à `10B`, listes streaming `<= 100 000`. | Duplication ×4 (`77` `PERF-*`) ; Python limité à Karatsuba (`<= 10M` en suite rapide). |
| **Vérifier la non-régression et la parité SHA-256 inter-approches (`0 CU`)** | **`tests/` (`scripts/test-consolidated.{ps1,sh}`)** | Valide **13 cibles** + `fibgpu`/`fibcpugpu verify` (**30 tests**) sur `standard`, `high`, `extreme` (`10B`) et **`ultra` (`50B`/`100B` + `stream 0..1B`)**. | Cibles WSL2/CUDA sautées gracieusement (`t.Skip`) si absentes. |
| **Piloter les 4 approches, comparer, inspecter `.fibc` et explorer l'Atlas** | **[`cockpit/`](../cockpit/README.md) & [`architecture/atlas/`](atlas/index.html)** | Interface locale `127.0.0.1:8765` (`0 CU`), **Black Dark Blueprint** WCAG AA/AAA, `21` paquets Go, `47` REST + `2` SSE, `6` invariants AST, `13` vues (`5` Experts dont `FibCPUGPU`), Atlas hors ligne intégré. | Boucle locale `127.0.0.1` seule ; Colab double opt-in ; instantané Atlas `e9e53d8` antérieur à `FibCPUGPU/`. |

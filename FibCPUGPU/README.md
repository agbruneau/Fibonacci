# `FibCPUGPU` — Moteur haute performance `1B` à `100B` (`C2`–`C5` + `C(0)` + `J5`, `0 CU` local par défaut)

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [Architecture globale](../architecture/README.md) · [Atlas interactif](../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../FibCPU/README.md) · [`FibPolyglotte/` (Fib)](../FibPolyglotte/README.md) · [`FibGPU/`](../FibGPU/README.md) · **`FibCPUGPU/` (ici)** · [`cockpit/`](../cockpit/README.md) · [`tests/`](../tests/README.md)

Sous-projet autonome du monorepo [`Fibonacci`](../README.md) dédié au calcul exact Fibonacci de **`F(0)` à `F(100B)` (`13,9716 Go` exacts, `0 CU` local)**, au streaming `0..100B` en mémoire $O(1)$ (`Q64.64`/`Q116.76` + repli `BF512`), à la progression parallèle `L1-Tiled` / `stride` $Q^\Delta$ / `range_hbm` et à l'orchestration opt-in Google Colab à 4 piliers (`J5`, `--target colab|hybrid`). L'orchestrateur Go `1.26+` (`0` dépendance externe) pilote en boîte noire un socle natif 100 % C++20 AVX2 + CUDA `13.0` (`sm_75..sm_120`) et expose les codecs binaires canoniques `"FIBC"`/`"FIBS"`/`"FIBM"` v1 via la feuille pure [`internal/fibc/`](internal/fibc/doc.go).

> Tous les résultats chiffrés ci-dessous proviennent exclusivement d'exécutions réelles compilées sur l'hôte de référence (`[MESURÉ]`, audits [`j1-stream.md`](docs/audits/j1-stream.md), [`j2-cuda-100b.md`](docs/audits/j2-cuda-100b.md), [`j3-dag.md`](docs/audits/j3-dag.md), [`j5-colab-4pillars.md`](docs/audits/j5-colab-4pillars.md)) : CPU `Intel Core Ultra 9 275HX` (24 cœurs), GPU `NVIDIA RTX 5080 Laptop` (`16 303 MiB` VRAM GDDR7, `sm_120`, driver `595.79`, `nvcc 13.0.88`), Windows 11 + WSL2 Ubuntu `24.04.5` (`31,03 Gio` RAM WSL2 par défaut).

## 1. Architecture réalisée (`C2`–`C5` + `C(0)` + `J5`)

- **Orchestrateur Go 0-dep (`internal/`)** : **`11` paquets / `12` arêtes / `5` feuilles pures** (`internal/{colab,dag,fibc,oracle,sysinfo}`) vérifiés par bijection (`arch_test.go`), analyseur CLI manuel pour **`9` sous-commandes** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`), JSON fermé `schema_version = 1`, exécution directe `wsl.exe -e` sans shell (`SEC-EXEC-01`), renommage atomique post-`DONE`, **`12/12` invariants mécanisés** (`TestRepoInvariants` : `TestZeroCULocalPaths`, séparation `NoColabTPU`, `EncodingAndLF`…) et **`FM-01`–`FM-32`**.
- **Moteur CPU `C2` & `C5` (`engines/cpu`)** : chaîne `SB → KA → Toom-3 → NTT 3×64b` avec `parallelSteal` (`+26,90 %` sous `check-wsl.sh`, `+30,24 %` isolé `[MESURÉ J2]`), `L1-Tiled` (`4 567,1 t/s` à `1B` `[MESURÉ J1]`), `TransformCache REV-14` (`+16,65 %` à `21,39 %` `[MESURÉ J1]`), zéro instruction `zmm`, zéro lien dynamique GMP/Zstd.
- **Moteur CUDA `C3` & `C(0)` (`engines/cuda`)** : NTT 3×64 bits base $2^{64}$ (`p1` Goldilocks PTX, `p2`/`p3` Montgomery `c128`-safe, Winograd-5 + radix-3), débit mesuré **`152,55 G-papillons/s`** à `N=5·2^28` (`167,26 G-papillons/s` à `5·2^20`), `0` octet de stack/spill `ptxas` sur `100 %` des noyaux vérifiés, sentinelle GPU `k_check_tail_zero`, exécuteur `range_hbm` (`range_hbm.cu`) et cible `remote-build` (`-arch=native`, `-j$(nproc)`).
- **Politique VRAM (`C(0)`–`C(iii)`) & RAM `O_DIRECT`** : sélection automatique sur `V_budget = min(0,92·free, free - 1,0 Gio)` parmi `7` sous-paliers unifiés (`req_tier_guard(maxN)` : `C(0)` Full-VRAM `C(0-direct)`/`C(0-kara)`, `C(i)-2buf`/`C(i)+`, `C(ii-b)` Karatsuba, `C(i)` Direct et repli hors-VRAM **`C(iii)` Bailey 4-step** avec `peak_delta = 0,251953 GiB <= 2,20 GiB` `[MESURÉ J3]`). En RAM `< 33 Gio`, bascule automatique `"spill-odirect"` plafonnée à **`20,62 Gio` `VmHWM`** (`<= 21,0 Gio`) avec **`Δ Cached = -0,230 MiB`** (`+0,398 MiB` en concurrence `1 Gio` + DMA CUDA `[MESURÉ J2]`).
- **`Milestone DAG` (`C4`) & IPC v3** : ordonnancement topologique (`dag_nodes = 29`, `max_live_nodes = 2`, `-35,10 %` d'opérations NTT sur `{1B,10B,50B,100B}`) livrant un gain mur ABBA de **`+38,15 %`** (`63 003,12 ms` vs `101 856,72 ms` `[MESURÉ J3]`). Preuve IPC JSONL `protocol_version = 3` (`INIT 111 o`, `COMMIT_ITEM 271 o`, `PROOF_ITEM 514 o`, `DONE 111 o`, `< 2 Ko`) sur `8` premiers de `63` bits hors `39` `FORBIDDEN_PRIMES` ($P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`).
- **Orchestration opt-in Google Colab 4 piliers (`J5`, `internal/colab`)** : feuille pure stdlib Go (`--target colab|hybrid`), `SessionGuard`/`ClusterGuard` (`HTTP 503` + `Context.WithoutCancel(30s)`), déploiement CUDA 2 niveaux (`os.OpenRoot` `engines/{common,cuda}`), *pull-queue* 4 piliers (`L_anchor=65536`, `MergeDigest3Hash`), garde budgétaire `--max-cu` + coupe-circuit mur, zéro TPU (`FM-27`–`FM-32`).

## 2. Feuille pure `internal/fibc` (codecs canoniques, `sci` `O(1)` et `zstd`)

Le paquet feuille pure [`internal/fibc/`](internal/fibc/doc.go) (`doc.go`, `fibc.go`, `fibs.go`, `fibm.go`, `sci.go`, `zstd.go`) dépend exclusivement de la bibliothèque standard Go (`0` dépendance externe, strictement `0 CU`), s'exécute en mémoire `O(1)` bornée, est portable 32/64 bits (`streamBigWords`, `validateTopLimb` sans débordement) et sûr en concurrence sur flux distincts :

- **`"FIBC"` v1 (`fibc.go`)** : en-tête fixe `24 o` LE (`Magic = "FIBC"`, `version = 1`, `n`, `bitlen` nul ssi `n == 0`) suivi de `L = ceil(bitlen/64)` limbes `uint64` LE canoniques ; écriture (`WriteFIBCFrame`), validation streaming mono/multi-trames (`ValidateFIBCFrame`, `ValidateFIBCStream`, `ValidateFIBCStreamWithHeaderCheck`) avec réutilisation d'état de flux (`fibcFrameState`), réducteur modulaire 64 bits Möller-Granlund (`rem128Preinv`), lecture directe de la fenêtre haute en `O(1)` I/O (`ReadTopWindow`) et rejet strict des troncatures ou octets résiduels.
- **`"FIBS"` v1 (`fibs.go`)** : format `sci-bin`, en-tête fixe `32 o` LE (`precision ∈ [1, 34]`, `flags`, plage `[start..end]`, `mantissa_bytes ∈ {8, 16}`, `block_terms = 64`, `start_exp10 < 2^40` nul ssi `start <= 6`), blocs de 64 termes à `delta_exp10_mask` lus par lots de 128 blocs avec validation des mantisses canoniques `[10^(P-1), 10^P - 1]` et exposants cumulés `< 2^40`, suivis d'un pied SHA-256 `32 o` (`ValidateFIBS`).
- **`"FIBM"` v1 (`fibm.go`)** : format `mod`, en-tête fixe `32 o` LE avec bijection stricte `word_bytes ∈ {4, 8} ↔ (modulus_id ∈ [0..4], modulus_value)` (`ModIDCustom`, `ModIDPow2_64`, `ModID1e9p7`, `ModIDMers61`, `ModIDCRT2x32` empilant `10^9+7` et `998244353`), chemins rapides spécialisés sans allocation de fermeture, suivis d'un pied SHA-256 `32 o` (`ValidateFIBM`).
- **Formatage scientifique `O(1)` (`sci.go`)** : `FormatSciFromSeeker` et `FormatScientificFromTopLimbs` produisent la notation canonique IEEE *half-to-even* pour `P ∈ [1, 34]` (défaut `7`) à partir d'au plus 8 limbes hauts, avec `0` `float64` et `0` conversion base 10 complète, par intervalles à arrondi dirigé 128/256/512 bits et tables `pow10Table2J`/`invPow10Table2J` vérifiées exactes sur 2048 bits (`TestPow10Tables2048BitExact`).
- **Streaming `zstd` sans shell (`zstd.go`)** : détection automatique RFC 8878 (`ZstdMagic = 0xFD2FB528` LE, `HasZstdMagic`, `prefixReader` `4 o`), `OpenZstdReader`, `NewZstdWriter`, `AnalyzeAutoWithHeaderCheck` et `ValidateFIBCStreamAuto` via sous-processus `os/exec` direct (`0` `libzstd`), avec repli Windows → `wsl.exe -e /usr/bin/env` mis en cache et priorité aux erreurs d'écriture destination (`EPIPE`/`ENOSPC`) lors de `Close()`.
- **Taxonomie des erreurs sentinelles** : `ErrInvalidFormat` (en-têtes/données corrompus, troncature, octets excédentaires, SHA-256 invalide, descripteurs nuls), `ErrZstdUnavailable`, `ErrReadIO` (erreurs E/S non-EOF sans double enveloppement), `ErrInvalidPrecision` (`P ∉ [1, 34]`), ainsi que `context.Canceled` / `context.DeadlineExceeded` propagés directement.

**QA et benchmarks `internal/fibc` `[MESURÉ]` (`0 CU`, Intel Core Ultra 9 275HX)** :

- **Couverture `-race` & portes** : **`96,9 %`** Windows (`91,2 %` total dépôt) / **`95,4 %`** WSL2 (`90,8 %` total dépôt), `golangci-lint@v2.15.0` **`0`** issue, `govulncheck@v1.7.0` **`0`** vulnérabilité, `6/6` vecteurs dorés `"FIBC"` v1.
- **Fuzzing (`4` cibles × 3 s)** : **`10 702 980`** exécutions (`FuzzValidateFIBCFrame` `1,65 M`, `FuzzValidateFIBS` `3,28 M`, `FuzzValidateFIBM` `2,97 M`, `FuzzFormatScientificFromTopLimbs` `2,80 M`), **`0`** panic, **`0`** échec.

| Benchmark (`Windows amd64`, `-benchmem`) | Latence (`ns/op`) | Débit | Alloc (`B/op` / `allocs`) |
|---|---:|---:|---:|
| `ReadTopWindow` | `120,4` | `O(1)` I/O *(seek)* | `176 o` / `4` |
| `AnalyzeAutoUncompressedSmall` | `282,9` | `141,39 Mo/s` | `441 o` / `11` |
| `FormatScientificFromTopLimbs/F94_P7` | `34,10` | — | `16 o` / `1` |
| `FormatScientificFromTopLimbs/F100B_P7` / `P34` | `3 412` / `3 617` | — | `24 o` / `48 o` (`1`) |
| `ValidateFIBCFrameLarge/NilPrimes` | `273 601` | `3,83 Go/s` (`3 832,59 MB/s`) | `262 571 o` / `10` |
| `ValidateFIBS/P7_65536` | `162 076` | `3,29 Go/s` (`3 285,76 MB/s`) | `74 081 o` / `8` |
| `ValidateFIBM/ModIDPow2_64_65536` | `144 818` | `3,62 Go/s` (`3 620,76 MB/s`) | `65 889 o` / `8` |

## 3. Résultats `[MESURÉ]` (`J1`–`J5`)

### 3.1 Exactitude `1M..100B` (`CPU C2`, `CUDA C3`, `C(iii)` Bailey, `O_DIRECT`, `0 CU`)

| Palier | `bitlen` | `CPU C2` (`compute / wall` WSL2) | `CUDA C3` (`compute / wall` WSL2) | `CUDA C3` Win `wall` | Vérifications & notes (`[MESURÉ]`) |
|---:|---:|---:|---:|---:|---|
| `1M` | `694 241` | `8,715 ms / 66,34 ms` | `9,804 ms / 269,62 ms` | — | `CPU ≡ CUDA` (`sha256=465629b3...`) |
| `10M` | `6 942 418` | `64,028 ms / 121,74 ms` | `51,345 ms / 298,88 ms` | — | `CPU ≡ CUDA` (`sha256=eecaad08...`) |
| `100M` | `69 424 191` | `642,107 ms / 707,44 ms` | `111,979 ms / 369,77 ms` | `912,52 ms` | Bascule `--engine auto = 100M` (`1,91×` vs CPU), parité `FibCPU` |
| `1B` | `694 241 913` | `4 714,921 ms / 4 850,75 ms` | `559,468 ms / 1 007,71 ms` | `1 296,75 ms` | Parité `FibGPU cpu-flint` (`sha256=c084099b...`) |
| `10B` | `6 942 419 136` | `33 877,368 ms / 36 909,53 ms` | `4 082,623 ms / 5 204,35 ms` | `5 491,36 ms` | Parité `FibGPU cpu-flint` (`sha256=725499fa...`) |
| `50B` | `34 712 095 681` | — | `20 060,43 ms / 24 654,33 ms` (`ram`) | — | `spill-odirect`: `28 063,43 ms / 32 548,92 ms`; `C(iii)` 2560 MiB: `59 979,30 ms` |
| `100B` | `69 424 191 362` | — | `58 335,103 ms / 66 894,06 ms` (`spill-odirect`) | `63 320,27 ms` | `VmHWM = 20,62 Gio`, `Δ Cached = -0,230 MiB`; `C(iii)` 2560 MiB: `432 904,23 ms` |

- **Archive jalons `FM-22` (`list 1B,10B,50B,100B --format bin`)** : `milestones.fibc = 13 971 618 624 o`, `4/4` preuves `verify` `PASS`.
- **Calibration ABBA (`bench --calibrate`)** : `auto_cuda_min_n = 50 000 000`, `toom3_limbs = 256`, `ntt_limbs_24t = 8192`, TTL `7` jours (`~/.fibcpugpu_calibration.json`).

### 3.2 Streaming `0..100B` & saturation GDDR7 (`J1`, `0 CU`)

| Charge RTX 5080 (`sm_120`) | Cible | `[MESURÉ]` |
|---|---:|---:|
| `mod 2^64` brut `0..100B` (`xor64`) | `< 50 ms` | `22,813 ms` |
| GDDR7 `Leapfrog Q^32` (`8,00 Go`) | `>= 750 Go/s` | `819,31 Go/s` (`9,764 ms`) |
| GDDR7 `smem 32x33 transpose` (`8,00 Go`) | `>= 750 Go/s` | `778,90 Go/s` (`10,271 ms`) |
| `0..100B mod 2^64` digest 3-hash (`FM-13`) | `< 450 ms` | `372,646 ms` |
| `0..100B sci P=7` digest (`FM-13`) | `< 2 000 ms` | `1 442,781 ms` (`bf512=0`) |
| `0..100B sci P=34` digest (`FM-13`) | `< 3 500 ms` | `2 635,530 ms` (`bf512=0`) |

### 3.3 Campagne opt-in Google Colab 4 piliers (`J5`, `FM-29`–`FM-32`)

Audit complet dans [`docs/audits/j5-colab-4pillars.md`](docs/audits/j5-colab-4pillars.md) — cumul total **`0,19 CU <= 0,33 CU`** (`6 290,33 → 6 290,14 CU`), **`0`** session résiduelle (`--a100` non invoqué) :

- **`FM-29` (CPU smoke)** : `calc 1M --target colab --accelerator cpu` `PASS` (`36,74 ms` compute, parité SHA-256 `FibCPU`, `0,00 CU`).
- **`FM-31` (GPU `T4` fatbinary + `--remote-build`)** : `F(1B)` fatbinary `PASS` (`921,06 ms` compute, `0,00 CU`) et `F(10B)` `--remote-build` `PASS` (`9 116,37 ms` compute, `0,02 CU`).
- **`FM-32` (4 piliers & double cert)** : `stream 0..100M --target hybrid` (`local_cpu`, `local_gpu`, `colab_cpu` ×2, `colab_gpu` `T4`, `20` shards *pull-queue*, `37,99 ms` compute, `bf512=0`, `0,00 CU`) et double certification `calc 1B` `local_gpu × colab_gpu` (`< 2 Ko` IPC v3, `0,02 CU`) ; garde budgétaire mur vérifiée sur `L4` (`FM-30`).

## 4. Commandes & intégration monorepo (`0 CU` + smokes opt-in `J5`)

```powershell
# Compilation CPU statique Windows + suite complète Go/invariants (0 CU)
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\build-cpu.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\check.ps1

# Vérification hors ligne des codecs canoniques via internal/fibc (.fibc, .fibc.zst, .fibs, .fibm)
FibCPUGPU\build\fibcpugpu.exe verify --no-fibcpu FibCPUGPU\contracts\fib_94.fibc
FibCPUGPU\build\fibcpugpu.exe verify --no-fibcpu --json <archive.fibc|.fibc.zst|.fibs|.fibm>

# WSL2 Ubuntu (C++20 CPU + CUDA sm_75..sm_120 + tests Go -race)
wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check && ./scripts/check-wsl.sh'

# Suite consolidée 13/13 cibles locales (inclut fibcpugpu:cpu, fibcpugpu:cuda et TierUltra)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\test-consolidated.ps1 -Tier standard
wsl -e bash scripts/test-consolidated.sh --tier standard

# Smokes Google Colab opt-in (J5, <= 0,33 CU ; t4/l4 uniquement)
wsl -e bash FibCPUGPU/scripts/check-colab-cpu-smoke.sh
wsl -e bash FibCPUGPU/scripts/check-colab-gpu-smoke.sh t4
```

## 5. Index documentaire

- [`PRD.md`](PRD.md) (v1.4) · [`PLAN.md`](PLAN.md) (v1.2) · [`CONTEXT.md`](CONTEXT.md) · [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) (*Accepted*)
- [`contracts/feature_map.md`](contracts/feature_map.md) (`FM-01`–`FM-32`) · [Audits `J1`–`J3`](docs/audits/j3-dag.md) · [Audit `J5` Colab 4 piliers](docs/audits/j5-colab-4pillars.md) · [Dossiers `01`–`09`](dossiers/01-infrastructure-et-baselines.md)
- Intégrations monorepo : [Architecture globale (`SAD`)](../architecture/README.md) · [`tests/README.md`](../tests/README.md) · [`cockpit/`](../cockpit/README.md) · [`AGENTS.md`](../AGENTS.md)

# `FibCPUGPU` — Moteur haute performance `1B` à `100B` (`C2`–`C5` + `C(0)` + `J5`, `0 CU` local par défaut)

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [Architecture globale](../architecture/README.md) · [Atlas interactif](../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../FibCPU/README.md) · [`FibPolyglotte/` (Fib)](../FibPolyglotte/README.md) · [`FibGPU/`](../FibGPU/README.md) · **`FibCPUGPU/` (ici)** · [`cockpit/` (Web Cockpit)](../cockpit/README.md) · [`tests/` (Suite consolidée)](../tests/README.md)

Sous-projet autonome du monorepo [`Fibonacci`](../README.md) dédié au calcul exact Fibonacci de **`F(0)` à `F(100B)` (`13,9716 Go` exacts, `0 CU` local)**, au streaming `0..100B` en mémoire $O(1)$ (`Q64.64`/`Q116.76` + repli `BF512`), à la progression parallèle `L1-Tiled` / `stride` $Q^\Delta$ / `range_hbm` et à l'orchestration opt-in Google Colab à 4 piliers (`J5`, `--target colab|hybrid`). L'orchestrateur Go `1.26+` (`0` dépendance externe) pilote en boîte noire un socle natif 100 % C++20 AVX2 + CUDA `13.0` (`sm_75..sm_120`) et expose les codecs binaires canoniques `"FIBC"`/`"FIBS"`/`"FIBM"` v1 via la feuille pure [`internal/fibc/`](internal/fibc/doc.go).

> Tous les résultats chiffrés ci-dessous proviennent exclusivement d'exécutions réelles compilées sur l'hôte de référence (`[MESURÉ]`, campagne Piste 2 du `2026-12-15` et audits [`j1-stream.md`](docs/audits/j1-stream.md), [`j2-cuda-100b.md`](docs/audits/j2-cuda-100b.md), [`j3-dag.md`](docs/audits/j3-dag.md), [`j5-colab-4pillars.md`](docs/audits/j5-colab-4pillars.md)) : CPU `Intel Core Ultra 9 275HX` (24C/24T, 63,38 Gio DDR5), GPU `NVIDIA RTX 5080 Laptop` (`16 303 MiB` VRAM GDDR7, `sm_120`, driver `595.79`, `nvcc 13.0.88`), Windows 11 + WSL2 Ubuntu `24.04.5` (`52G` RAM / `16G` swap configurés, `0` swap consommé ; mode `--spill on` également vérifié pour WSL2 `< 33 Gio`).

## 1. Architecture réalisée (`C2`–`C5` + `C(0-compact)` + `J5`, Piste 2)

- **Orchestrateur Go 0-dep (`internal/`)** : **`11` paquets / `12` arêtes / `5` feuilles pures** (`internal/{colab,dag,fibc,oracle,sysinfo}`) vérifiés par bijection (`arch_test.go`), analyseur CLI manuel pour **`9` sous-commandes** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`), JSON fermé `schema_version = 1`, exécution directe `wsl.exe -e` sans shell (`SEC-EXEC-01`), renommage atomique post-`DONE`, **`13/13` invariants mécanisés** (`TestRepoInvariants` : `TestZeroCULocalPaths`, séparation `NoColabTPU`, `MarkdownLinksValid`, `EncodingAndLF`…), `SelectRAMPolicy` mis à l'échelle `> 100B` avec `FIBCPUGPU_MAX_RAM_MIB` (`FM-18`) et **`FM-01`–`FM-32`**.
- **Moteur CPU `C2` & `C5` (`engines/cpu`)** : chaîne `SB → KA → Toom-3 → NTT 3×64b` avec multiplication **Montgomery 64 bits (`0 DIVQ`)** sur le repli `cpu-c2`, `parallelSteal` (`+26,90 %` sous `check-wsl.sh`, `+30,24 %` isolé `[MESURÉ J2]`), `L1-Tiled` (`4 567,1 t/s` à `1B` `[MESURÉ J1]`), `TransformCache REV-14` (`+16,65 %` à `21,39 %` `[MESURÉ J1]`), zéro instruction `zmm`, zéro lien dynamique GMP/Zstd.
- **Moteur CUDA `C3` & préfixe `C(0-compact)` 100 % VRAM (`engines/cuda`)** : NTT 3×64 bits base $2^{64}$ (`p1` Goldilocks PTX, `p2`/`p3` Montgomery `c128`-safe, Winograd-5 + radix-3), préfixe **`C(0-compact)` 100 % VRAM (`0 → 25B` sans PCIe par étape)** sur pool VRAM unique `3·B_direct + D_sa` avec kernels GPU Mersenne61 + 8-prime Montgomery en VRAM et flux D2H épinglé SHA-NI, débit mesuré **`152,55 G-papillons/s`** à `N=5·2^28` (`167,26 G-papillons/s` à `5·2^20`), **`0` PTX register spill** sur `sm_75, sm_80, sm_89, sm_90, sm_120`, liaison strictement statique (`--cudart static`, zéro `libcudart.so`/`libcufft.so`/`libgmp.so`/`libzstd.so` contrairement à `FibGPU` qui lie dynamiquement cuFFT/zstd — voir [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md)), sentinelle GPU `k_check_tail_zero`, exécuteur `range_hbm` (`range_hbm.cu`) et cible `remote-build` (`-arch=native`, `-j$(nproc)`).
- **Hiérarchie VRAM corrigée (`C(0)`–`C(iii)`), `Pipeline3Stage` & RAM `MADV_HUGEPAGE` / `O_DIRECT`** : sélection automatique sur `V_budget = min(0,92·free, free - 1,0 Gio)` parmi `7` sous-paliers unifiés (`req_tier_guard(maxN)`) donnant désormais priorité à **`C(i)` (Direct 2-buffer / 1-buffer) devant `C(ii-b)` (Karatsuba)**, avec `d_in_cache_` adaptatif (`C(i)+`) et split `Ci2Buf` (**`50B` en `C(i)-2buf`**, **`100B` en `C(i)`**), plus repli hors-VRAM **`C(iii)` Bailey 4-step** doté de `blk_w_` dynamique résolvant `tile_bcs = 0` à `N_fft = 2^32` (`peak_delta = 0,251953 GiB <= 2,20 GiB` `[MESURÉ J3]`). Dans `Pipeline3Stage`, le correctif `cap_words = 2·L + 8` élimine le bug `16,16 GiB` `mmap`+`memcpy` dans `takahashi_combine_inplace_ram` avec un espace de travail RAM persistant **`MADV_HUGEPAGE`** (Linux) ; en RAM `< 33 Gio` ou sous `--spill on`, la politique `"spill-odirect"` reste plafonnée à **`20,74 Gio` `VmHWM`** (`<= 21,0 Gio`, `Δ Cached = -0,230 MiB` `[MESURÉ J2]`).
- **`Milestone DAG` (`C4`) & IPC v3** : ordonnancement topologique (`dag_nodes = 29`, `max_live_nodes = 2`, `-35,1 %` d'opérations NTT sur `{1B,10B,50B,100B}`) livrant **`19,888 s`** mur sous Windows (**`-30,96 %`** vs `4×calc`, **`3,17×` plus rapide** vs `63,00 s` avant Piste 2) et `24,493 s` en WSL2 (`36,87 Gio`). Preuve IPC JSONL `protocol_version = 3` (`INIT 111 o`, `COMMIT_ITEM 271 o`, `PROOF_ITEM 514 o`, `DONE 111 o`, `< 2 Ko`) sur `8` premiers de `63` bits hors `39` `FORBIDDEN_PRIMES` ($P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`).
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

- **Couverture `-race` & portes** : **`96,9 %`** Windows / **`95,4 %`** WSL2 sur `internal/fibc` (**`91,1 %`** Windows / **`90,7 %`** WSL2 global dépôt post-Piste 2), `golangci-lint@v2.15.0` **`0`** issue, `govulncheck@v1.7.0` **`0`** vulnérabilité, `6/6` vecteurs dorés `"FIBC"` v1.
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

### 3.1 Exactitude `1M..100B` (`CPU C2`, `CUDA C3` Piste 2, `C(0-compact)`–`C(iii)`, `O_DIRECT`, `0 CU`)

Campagne séquentielle sans contention du `2026-12-15` (`verified: true` 100 %, `0` swap, parité cryptographique `"FIBC"` v1 `SHA-256` **64/64 exacte** avec `FibCPU` Go NTT 3×64b sur `1B`, `10B`, `50B`, `100B`) :

| Palier | `bitlen` | `CUDA` WSL2 (`compute / wall`, palier, `VmHWM`) | `CUDA` Win (`compute / wall`) | `CPU C2` (`wall` WSL2 / Win) | Gains Piste 2 & vérifications (`[MESURÉ]`) |
|---:|---:|---|---|---|---|
| `1M` | `694 241` | `11,34 ms / 320,8 ms` (`C(0-direct)`, `0,15 Gio`) | `9,66 ms / 3,59 s` *(boot WSL2 froid)* | — | `verify 4,28 ms`, `sha256=465629b3...` |
| `10M` | `6 942 418` | `12,85 ms / 255,3 ms` (`C(0-direct)`, `0,15 Gio`) | `12,34 ms / 566,7 ms` | — | `verify 3,84 ms`, `sha256=eecaad08...` |
| `100M` | `69 424 191` | `19,28 ms / 284,5 ms` (`C(0-direct)`, `0,15 Gio`) | `18,74 ms / 590,4 ms` | `866,5 ms` / `612,0 ms` | `verify 4,20 ms`, `sha256=db66424f...` |
| `1B` | `694 241 913` | `61,64 ms / 345,5 ms` (`C(0-direct)`, `0,15 Gio`) | `57,88 ms / 630,9 ms` | `5,310 s` / `3,997 s` | `bin 529 ms`, `verify 7,35 ms`, parité `FibCPU` (`c084099b...`) |
| **`10B`** | `6 942 419 136` | **`506,1 ms / 1,092 s`** (`C(0-direct)`, `0,15 Gio`) | **`480,3 ms / 1,331 s`** | `45,156 s` / `35,612 s` | **`4,76×` plus rapide** vs `5,204 s`, `bin 2,36 s`, `verify 31,1 ms`, parité `FibCPU` (`725499fa...`) |
| **`50B`** | `34 712 095 681` | **`6,306 s / 8,243 s`** (`C(i)-2buf`, `16,66 Gio`) | **`6,140 s / 8,295 s`** | — | **`2,99×` plus rapide** vs `24,654 s`, `bin 16,35 s`, `verify 454,9 ms`, parité `FibCPU` (`684aaf38...`) |
| **`100B`** | `69 424 191 362` | **`15,291 s / 18,777 s`** *(JSON ; `17,71 s` time, `C(i)`, `28,78 Gio`)* | **`14,820 s / 18,549 s`** | — | **`3,56×` WSL2 / `3,41×` Win** vs `66,89 s`/`63,32 s`, `bin 38,58 s`, `verify 855,6 ms`, parité `FibCPU` (`a958718e...`) |
| `100B --spill on` | `69 424 191 362` | `34,614 s / 38,276 s` (`C(i)` / `spill-odirect`, `20,74 Gio`) | `36,168 s / 38,498 s` | — | `verify 1,009 s` WSL2 / `877,5 ms` Win, `VmHWM <= 21,0 Gio` |

- **`Milestone DAG` (`list 1B,10B,50B,100B`, `nodes=29`, `max_live=2`, `dag_savings=35,1 %`)** : **`19,888 s`** wall Windows (`compute 17,775 s`, `verify 1,761 s`, **`-30,96 %`** vs `4×calc`, **`3,17×` plus rapide** vs `63,00 s` avant Piste 2) et `24,493 s` wall WSL2 (`compute 21,386 s`, `verify 1,932 s`, `36,87 Gio` VmHWM) ; archive jalons `FM-22` `milestones.fibc = 13 971 618 624 o`, `4/4` preuves `verify` `PASS`.
- **Repli hors-VRAM `C(iii)` Bailey (`2 560 MiB`, relevé `J3`)** : `50B` `59,98 s`, `100B` `432,90 s` (`peak_delta = 0,251953 GiB <= 2,20 GiB`, `blk_w_` dynamique à `N_fft = 2^32`).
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

- [`CONTEXT.md`](CONTEXT.md) · [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) (*Accepted*) · [`LICENSE`](LICENSE) · [`Audit.md`](Audit.md)
- [`contracts/feature_map.md`](contracts/feature_map.md) (`FM-01`–`FM-32`) · [Audits `J1`–`J3`](docs/audits/j3-dag.md) · [Audit `J5` Colab 4 piliers](docs/audits/j5-colab-4pillars.md) · [Dossiers `01`–`09`](dossiers/01-infrastructure-et-baselines.md)
- Intégrations monorepo : [Architecture globale (`SAD`)](../architecture/README.md) · [`tests/README.md`](../tests/README.md) · [`cockpit/`](../cockpit/README.md) · [`AGENTS.md`](../AGENTS.md)

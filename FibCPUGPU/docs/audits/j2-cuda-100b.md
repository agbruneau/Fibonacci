# Audit J2 — Moteur exact CUDA 3×64 bits `C3`, `O_DIRECT` & `C2` (`T08`–`T10`)

Validation factuelle (`IA-R1`, 100 % `[MESURÉ]`) de clôture `GATE-J2` en régime `0 CU` (hôte local Windows 11 + WSL2 Ubuntu 24.04.5, `32 541 648 kB` / `31,03 Gio` RAM WSL2, RTX 5080 Laptop GPU `sm_120`, driver `595.79`, `16 303 MiB` VRAM, `nvcc 13.0.88`).

## 1. Chaîne de jalon et artefacts

| Tâche | Périmètre | Statut | Commit |
|---|---|---|---|
| `T08` | Noyaux CUDA NTT 3×64b (`p1` Goldilocks PTX, `p2`/`p3` Mont `c128`-safe, Winograd-5, radix-3, sentinelle `k_check_tail_zero`, `req_tier_guard`) | `DONE` | `6486f02` |
| `T09` | Pipeline asynchrone 3 étages (`256 Mio` ring + Garner 192b in-place), `ODirectSpillFile`, `C2` CPU NTT (`calc_c2_ntt.cpp`), `--engine auto = 100M`, `FM-16`–`FM-20` | `DONE` | `bd9d295` |
| `T10` | Audit certifié `1B..100B` local, parité `FibCPU`/`FibGPU`, mise à jour `CONTEXT.md` (`J2→J3`) | `DONE` | `5ba4ccf` (`IA-R3 [approved]`) |

## 2. Profilage `ptxas`, liaison et tests natifs C++/CUDA `[MESURÉ]`

Compilation multi-cibles `nvcc -std=c++20 -O3 --cudart static` sur `sm_75`, `sm_80`, `sm_89`, `sm_90`, `sm_120` et `compute_90` (`scripts/build-cuda-wsl.sh`) ; workers CPU compilés avec `g++ -std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx` (WSL2 et MinGW-w64 statique `build-cpu.ps1`).

- **`check-ptxas-spill`** : `0 bytes stack frame, 0 bytes spill stores, 0 bytes spill loads` sur `100 %` des noyaux NTT et pipeline (`k_reduce_and_zero`, `k_reduce_and_zero_inplace`, `k_ntt_col_sub`, `k_row_radix5_head`, `k_row_radix3_head`, `k_row_col`, `k_row_contig_1024`, `k_row_sqr_roundtrip_1024`, `k_row_mul_pointwise`, `k_check_tail_zero`) ainsi que sur les noyaux `C5` existants.
- **Liaison dynamique (`ldd build/fibcpugpu-cuda`)** : `linux-vdso.so.1`, `libstdc++.so.6`, `libgcc_s.so.1`, `libc.so.6`, `/lib64/ld-linux-x86-64.so.2`, `libm.so.6` (`0` `libgmp.so`, `0` `libcudart.so`, `0` `libzstd.so`). `build/fibcpugpu-cpu` : `0` instruction `zmm`, `0` lien GMP/Zstd.
- **`test_ntt_3p64`** :
  - `100k mulmod × 3 primes` (`0, 1, p-1, 2^63-1, 2^63, ~0ULL`) : `0` écart vs `__uint128_t`.
  - Parité `GMP mpn_sqr`/`mpn_mul_n` motif saturé `0xffffffffffffffff × L` (`N ∈ {1048576, 3145728, 5242880, 20971520}`) : `0` écart GMP.
  - Sentinelle `k_check_tail_zero` (`1-bit` injecté à `d_buf[N-13]`) : `flag=0 → flag=1` (`PASS`).
  - Débit RTX 5080 steady-state `P0` (`14 001 MHz` GDDR7) : `N=5*2^20` **`167,26 G-papillons/s`** (`0,70 ms/prime`), `N=5*2^26` **`152,30 G-papillons/s`** (`62,40 ms/prime`), `N=5*2^28` (`10,00 Gio`) **`152,55 G-papillons/s`** (`266,78 ms/prime`, porte `>= 150,0` `PASS`).
- **`test_pipeline_spill`** :
  - Rejet FAT32 `/mnt/g` (`disk_required_bytes=`) : `PASS`.
  - `1 Gio O_DIRECT + posix_fallocate` concurrent avec DMA CUDA : `Δ Cached = 0,398438 MiB` (`<= 32 MiB`), `memcmp=0`, `spills=0` (`PASS`).
  - `Pipeline3Stage` `C(ii-b)` Karatsuba (`l=75 000`) et direct (`l=35 000`) : `0` écart vs GMP ; `reduce_limbs_mod_parallel<8>` exact ; `F(2M)` IPC v3 + injection `tail_zero_bit -> exit 3` (`PASS`).
- **`test_ntt_cpu_c2`** :
  - Parité `C2` vs GMP sur `n ∈ {0, 1, 93, 94, 100K, 1M, 10M, 100M}` : `0` écart (`PASS`).
  - Gain `parallelSteal` vs partitionnement statique (médiane ABBA 5 tours) : **`+26,90 %`** dans `check-wsl.sh` (`43,20 ms` statique vs `31,58 ms` steal ; `+30,24 %` en exécution isolée, porte `>= +10 %` `PASS`).

## 3. Matrice de parité exacte `1M..100B` (`SHA-256` & oracles externes) `[MESURÉ]`

| Cible | `bitlen` | Limbes `L` | `CPU C2` (`compute` / `wall`) | `CUDA C3` (`compute` / `wall` WSL2) | `CUDA C3` Windows `wall` | `SHA-256` canonique `"FIBC"` v1 & parité oracles |
|---:|---:|---:|---:|---:|---:|---|
| **`1M`** | `694 241` | `10 848` | `8,715 ms` / `66,34 ms` | `9,804 ms` / `269,62 ms` | — | `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` (`CPU ≡ CUDA`) |
| **`10M`** | `6 942 418` | `108 476` | `64,028 ms` / `121,74 ms` | `51,345 ms` / `298,88 ms` | — | `eecaad085086a1bc95431bf62ed6c6914a8fdaa265218243c059a1552f603dfc` (`CPU ≡ CUDA`) |
| **`100M`** | `69 424 191` | `1 084 753` | `642,107 ms` / `707,44 ms` | `111,979 ms` / `369,77 ms` | `912,52 ms` (`compute 117,61 ms`) | `db66424f296e98ac09449463d5eb0701c224f59f0c1bd1d0dfa3ec53c316a711` (`CPU ≡ CUDA ≡ FibCPU` `parity_ok:true`) |
| **`1B`** | `694 241 913` | `10 847 530` | `4 714,921 ms` / `4 850,75 ms` | `559,468 ms` / `1 007,71 ms` | `1 296,75 ms` (`compute 555,02 ms`) | `c084099bdc04b4394a368707c8cc549d5a891822891b00066ecd3a0be9290092` (`CPU ≡ CUDA ≡ FibGPU cpu-flint`) |
| **`10B`** | `6 942 419 136` | `108 475 299` | `33 877,368 ms` / `36 909,53 ms` | `4 082,623 ms` / `5 204,35 ms` | `5 491,36 ms` (`compute 4 147,18 ms`) | `725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217` (`CPU ≡ CUDA ≡ FibGPU cpu-flint`) |
| **`50B`** | `34 712 095 681` | `542 376 496` | — | `28 063,425 ms` / `32 548,92 ms` | — | `684aaf382834a8290e0cc0ced5f13830e0d2fee9043d357d6f32c45d930e0f15` (`verified=true`, `sci=1.410755e+10449382012`) |
| **`100B`** | `69 424 191 362` | `1 084 752 991` | — | `58 335,103 ms` / `66 894,06 ms` | `63 320,27 ms` (`compute 56 485,93 ms`) | `a958718e6c54be3e160dd7deefd93bbda9337995213bda187f0e7400ff3f0f05` (`verified=true`, `sci=4.450291e+20898764024`) |

Point de croisement `--engine auto = 100M` vérifié : à `10M`, le CPU (`121,7 ms`) devance le GPU (`298,9 ms`) à cause de l'initialisation CUDA WSL2 ; dès `100M`, CUDA (`369,8 ms`) bat le CPU (`707,4 ms`) d'un facteur `1,91×` (puis `4,81×` à `1B` et `7,09×` à `10B`).

## 4. Campagne `1B..100B` `--spill on` / `auto` / `off`, RAM `VmHWM` et fenêtre VRAM `[MESURÉ]`

Mesures relevées sous WSL2 (`MemTotal = 32 541 648 kB` / `31,03 Gio`, `MemAvailable = 31 575 972 kB` / `30,11 Gio`) via `/usr/bin/time -v` (`Maximum resident set size`), `/proc/meminfo` (`Cached:`) et `nvidia-smi -lms 200` :

| Cas | Mode RAM | `VmHWM` (`/usr/bin/time -v`) | `Δ Cached` post-run (`test_pipeline_spill`) | Fenêtre VRAM RTX 5080 (`free` init → min free / max used) | Tier actif | Temps `compute` / `wall` | Résidus `.tmp`/`.spill` |
|---|---|---|---|---|---|---:|---:|
| `1B --spill on` | `spill-odirect` | `768 184 KiB` (`0,73 Gio`) | `+0,359 MiB` | `13 828 → 13 511 MiB` (`max 2 493 MiB`) | `C(ii-b)` | `561,35 ms` / `0,97 s` | `0` |
| `10B --spill on` | `spill-odirect` | `2 566 904 KiB` (`2,45 Gio`) | `+0,074 MiB` | `13 826 → 12 397 MiB` (`max 3 607 MiB`) | `C(ii-b)` | `4 748,50 ms` / `5,82 s` | `0` |
| `50B --spill on` | `spill-odirect` | `11 023 340 KiB` (`10,51 Gio`) | `+3,812 MiB` | `13 829 → 7 467 MiB` (`max 8 537 MiB`) | `C(ii-b)` | `28 063,43 ms` / `32,55 s` | `0` |
| **`100B --spill on`** | `spill-odirect` | **`21 616 496 KiB` (`20,62 Gio`)** | **`-0,230 MiB`** (`0,398 MiB` DMA `1 Gio`) | `13 827 → 1 320 MiB` (`max 14 684 MiB`, GPU `100%`) | `C(i)` (`V_budget 12,42 Gio`) | `58 335,10 ms` / `66,89 s` | `0` |
| **`100B --spill auto`** | `spill-odirect` | **`21 616 944 KiB` (`20,62 Gio`)** | **`-0,020 MiB`** | `13 827 → 1 288 MiB` (`max 14 716 MiB`, GPU `100%`) | `C(i)` (`V_budget 12,42 Gio`) | `57 545,12 ms` / `66,38 s` | `0` |
| `100B` worker direct | `spill-odirect` | `21 616 900 KiB` (`20,62 Gio`) | — | — | `C(i)` | `56 058,40 ms` / `62,61 s` | `0` |

- **Porte RAM `<= 21,0 Gio`** : `20,62 Gio <= 21,00 Gio` vérifié sur 3 exécutions indépendantes à `100B` (`PASS`).
- **Porte `O_DIRECT` `Δ Cached <= 32 MiB`** : `+0,398 MiB` en concurrence directe `1 Gio` + CUDA DMA (`test_pipeline_spill`) et `-0,230 MiB` / `-0,020 MiB` post-run à `100B` (`~8,08 Gio` de spill `c` et `S_a` évincés). Le pic transitoire constant de `+347,0..+350,8 MiB` observé sur `/proc/meminfo Cached:` identiquement de `1B` (aucun spill disque) à `100B` correspond à l'initialisation shmem/driver CUDA WSL2, entièrement libérée à la sortie.
- **Fenêtre VRAM réelle RTX 5080** : avec `2 177 MiB` utilisés par le bureau Win11 (`13 827 MiB` / `13,50 Gio` libres), `V_budget = min(0,92·13,50, 13,50 - 1,00) = 12,42 Gio`. À `50B`, `C(ii-b)` (`6,85 Gio`) s'active ; à `100B`, `12,42 Gio < 13,00 Gio` bascule légitimement vers `C(i)` (`>= 11,00 Gio`), consommant au plus `14 684 MiB` (`1 320 MiB` encore libres) sans repli `C(iii)`.
- **Garde `--spill off` (`100B`)** : `MemAvailable = 32 291 414 016 o` (`< 33 Gio`) rejette immédiatement avec **`exit 4`** et les `5` jetons exacts (`mem_available_bytes=32291414016`, `required_bytes=35433480192`, `max_supported_n=91132493452`, `requested_bytes=35433480192`, `free_bytes=32291414016`).

## 5. Protocole IPC v3 `< 2 Ko`, probabilité $P_{\text{miss}}$ et fautes (`FM-19`) `[MESURÉ]`

Mesure directe sur `fibcpugpu-cuda calc --n 100000000000 --format none --spill on` :

| Message IPC JSONL (`protocol_version = 3`) | Taille mesurée (octets) | Limite contrat | État |
|---|---:|---:|---|
| `INIT` | `111 o` | `<= 2 048 o` | `PASS` |
| `COMMIT_ITEM` (`100B`) | `271 o` | `<= 2 048 o` | `PASS` |
| `PROOF_ITEM` (`8` premiers hors `39`, `cassini_ok`, `step_check_ok`, `tail_zero_ok`) | `514 o` | `<= 2 048 o` | `PASS` |
| `DONE` | `111 o` | `<= 2 048 o` | `PASS` |

- **$P_{\text{miss}}$ à `100B`** : $F(100\text{B})$ porte $B = 69\,424\,191\,362$ bits vérifiés sur `8` premiers aléatoires de `63` bits ($\ge 2^{62}$) disjoints de la table des `39` `FORBIDDEN_PRIMES`, soit $P_{\text{miss}} \le \left(\frac{\lceil B / 62 \rceil}{2^{62}}\right)^8 \le \mathbf{1{,}60 \times 10^{-64}}$ ($\le 1{,}60 \times 10^{-72}$ jusqu'à `10B`).
- **Injection de fautes & annulation (`FM-19`)** : `tail_zero_bit` (`n=2M` CUDA), `tail_zero_flag`, `commit_bitlen`, `proof_residue` et `top_limb` retournent `exit 3` (`fibcpugpu: verification ...`, `0` fichier `.fibc`/`.tmp`/`.spill`) ; `--timeout 5ms` et `SIGINT` retournent `exit 5` avec `0` résidu.

## 6. Portes qualité Go / C++ / Isolation (`0 CU`) `[MESURÉ]`

- **Windows (`scripts/build-cpu.ps1` + `scripts/check.ps1`)** : `Overall: PASS`, `go test -race -shuffle=on ./...` (`FM-01`–`FM-20` dont `50B`, `100B --spill on|auto|off`, `10B C2`), `golangci-lint` `0` issue, `govulncheck` `0` vulnérabilité, couverture **`90,8 %`** (`cli 92,3 %`, `sysinfo 93,0 %`), `arch_test` `10/11`, `11/11` invariants, `6/6` vecteurs `"FIBC"` v1.
- **WSL2 (`./scripts/check-wsl.sh`)** : `scripts/check.sh` `Overall: PASS`, `golangci-lint` `0`, `govulncheck` `0`, couverture **`90,0 %`** (`cli 91,7 %`), isolation monorepo propre (`PASS`).

## 7. Commandes reproductibles (`IA-R1`)

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\build-cpu.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\check.ps1
wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && ./scripts/check-wsl.sh'
```

# Guide de performance — FibTitan (`GPU/`)

## Vue d'ensemble

Ce document synthétise l'ingénierie de performance de `FibTitan` (`github.com/agbruneau/Fib/GPU`), les jalons mesurés jusqu'à `F(1T)` en Out-of-Core CUDA, les micro-benchmarks natifs C++20 et CUDA, les règles de calibration mémoire/VRAM/NVMe et les enveloppes analytiques pour les campagnes trans-téra encore projetées (`F(1,5T)..F(4,39T)`). Conformément à la discipline de preuve exécutée (`PROTO-01`, `PROTO-02`, `PROTO-06`), toute valeur effectivement mesurée sur machine porte l'étiquette **`[MESURÉ]`** et toute estimation non encore exécutée porte l'étiquette **`[PROJETÉ]`**.

Station locale de référence des mesures `[MESURÉ]` : `Intel Core Ultra 9 275HX` (24C/24T, `63,38 GiB` DDR5 hôte / `50,98 GiB` WSL2), `NVIDIA GeForce RTX 5080 Laptop` (`16 303 MiB` GDDR7, `sm_120`, plafond VRAM sûr WDDM `~12,0–12,5 GiB`), Windows 11 + WSL2 Ubuntu 24.04 LTS (`go 1.27.5`, `g++ 13.3.0`, `nvcc 13.0.88`, stockage `ext4` sur VHDX `SparseFile`).

Sur les petits indices en processus (`R0`, $N \le 93$ en `fib` et $N \le 92$ en `lucas`/`pair`), `fibtitan` évite tout lancement de worker ou de sonde GPU (`< 1 ms` en processus, latence CLI médiane bornée à `<= 10 ms` sous Linux/WSL2 et `<= 250 ms` sous Windows par [`contracts/cli_contract_test.go`](../contracts/cli_contract_test.go)). La vérification cryptographique d'un certificat `TitanCert` (`fibtitan verify`) s'exécute en `8–10 ms` (`[MESURÉ]`).

## Jalons à grande échelle vérifiés (`[MESURÉ]`, `0 o` résiduel par défaut)

Tous les jalons ci-dessous ont produit des empreintes SHA-256 `"FIBC"` v1 / `"LUCC"` v1 vérifiées `64/64`, des certificats `TitanCert v1.1/v1.2` valides et **`0 o` résiduel** sur disque en fin de calcul (politique zéro empreinte persistante `D-08`) :

| Jalon ($N$) | Séquence | Moteur, régime & matériel | Coût | Temps moteur / mur | RAM pic | Disque pic | Empreinte `SHA-256[:12]` |
|---:|---|---|---|---|---:|---:|---|
| `10B` (`10_000_000_000`) | `fib` | `fibtitan-cuda` (`R2`, RTX 5080 `sm_120`) | `0 CU` (local) | **`2,03 s`** (`2 032 ms` / `2 249 ms` mur) | `1,87 GiB` | `0 o` (`100%_RAM`) | `725499faec5b` |
| `10B` (`10_000_000_000`) | `fib` | `fibtitan-cuda` (`R2`, Colab `T4 --high-mem` `sm_75`) | `0,04 CU` *(opt-in `Colab/`)* | **`11,04 s`** (`11 037 ms`) | `1,86 GiB` | `0 o` (`100%_RAM`) | `725499faec5b` |
| `10B` (`10_000_000_000`) | `pair` | `fibtitan-cuda` (`R2`, RTX 5080 `sm_120`, `TitanCert v1.2`) | `0 CU` (local) | **`2,72 s`** (`2 717 ms`, `+34 %` vs `fib`) | `2,27 GiB` | `0 o` (`100%_RAM`) | `fib`: `725499faec5b` · `lucc`: `2938c1eb7e42` |
| **`100B`** (`100_000_000_000`) | `fib` | `fibtitan-cuda` (`R3` `ooc-toom-ram`, `Toom-3`, RTX 5080 `sm_120`) | `0 CU` (local) | **`22,43–23,91 s`** (`24 214 ms` mur sur `947df18`, `<= 25 s`) | `21,80 GiB` | `0 o` (`100%_RAM`) | **`a958718e6c54`** |
| **`500B`** (`500_000_000_000`) | `fib` | `fibtitan-cuda` (`R3` OOC disque, `Toom-[4,4]`, RTX 5080 `sm_120`) | `0 CU` (local) | **`25 min 33,7 s`** (`1 533 720 ms` mur) | `46,04 GiB` (`0 o` swap) | **`80,82 GiB`** (`0 o` résiduel) | **`52c64c3a69be`** |
| **`1T`** (`1_000_000_000_000`) | `fib` | `fibtitan-cuda` (`R3` OOC disque, `Toom-[6,5]`, `io_uring_direct`, RTX 5080 `sm_120`, `SHA 49ca254`) | `0 CU` (local) | **`57 min 18,3 s`** mur (`3 438 289 ms <= 60 min` ; `cert.elapsed_ms = 3 612 394 ms`) | `41,96 GiB` (`0 o` swap) | **`161,64 GiB`** (`0 o` résiduel) | **`a616fd17b779`** |

Sur une feuille GPU calibrée à `1,50 GiB` (`B_leaf_GPU = 3 << 26` limbes sur RTX 5080 `16 GiB`), le régime à feuille unique `R2` (`direct-15smooth`) couvre jusqu'à `~F(37,1B)` (`parentLimbs <= 201 326 592`). Au-delà, `sysinfo.PlanExecution` bascule en `R3` : `F(100B)` s'exécute encore intégralement en RAM sans aucun débordement disque (`ooc-toom-ram`, chaîne `Toom-[3]`, `RAMMode = "100%_RAM"`, `PeakDiskBytes = 0`), et le débordement NVMe (`SlabFile`) ne s'active qu'au-delà du plafond `100%_RAM` (`~F(241B)` sur `50,98 GiB` WSL2), soit dès le palier `F(250B)`.

Sur `F(500B)` (`bitlen = 347 120 956 815`, `5 423 764 951` limbes `uint64`, trame logique `"FIBC"` v1 de `43 390 119 632` octets = `40,41 GiB`), le pic disque mesuré (`86 780 239 224` octets = `80,82 GiB`) correspond à **40 octets près** à la prédiction analytique de `fibtitan plan`, avec racine Merkle RFC 6962 `015df424da8b...`, certificat `TitanCert` de `2 058 o` vérifié en `10 ms` et restitution intégrale de l'espace disque en fin de calcul (`D-08`). Sur **`F(1T)`** (`SHA 49ca254`, `bitlen = 694 241 913 630`, `10 847 529 901` limbes `uint64`, trame logique `"FIBC"` v1 de `86 780 239 232` octets = `80,82 GiB`, `sci = 4.258423e+208987640249` à `P=7`, `4.25842268899588e+208987640249` à `P=15`, `4.258422688995883588634833694372226e+208987640249` à `P=34`), le pic disque mesuré (`173 560 478 520` octets = `161,64 GiB`, `io_uring_direct`, `ram_peak = 41,96 GiB` avec `0 o` swap) correspond à **`+56 octets`** près à la prédiction de `fibtitan plan` (`173 560 478 464` octets), avec `fibc_sha256 = a616fd17b779d7eef53f0235649ab4e5bcc8b278f06cbbbbdca25cefe3a3ba80`, `boundary_sha256 = 4dc69375f024e59516f487fe959a7ce4609310649114efa30b4f30523c6a6dab`, racine Merkle RFC 6962 `e9411b25eae9fec557f77fed8bcc1a84dc45db3ecc87ca4ce99ac426c35b0690` (`16 MiB`), `16/16` premiers + Cassini + StepMod, certificat `TitanCert v1.1` de `2 065 o` vérifié en `8 ms`, `0 o` résiduel (`D-08`) et restitution physique VHDX WSL2 de **`100,19 % >= 90 %`** (`VHDX_Phys_avant = 28,96 GiB` → `pic = 273,31 GiB` → `apres (t + 5 s) = 28,50 GiB`, **`E-04` clos**). Par transparence métrologique sur ce tir `F(1T)` : (i) l'horloge murale hôte Windows mesure `wall_ms = 3 438 289` (`57 min 18,3 s <= 60 min`) contre `cert.elapsed_ms = 3 612 394` (`60 min 12,4 s`, écart `+174,1 s` / `+5,06 %` dû à une dérive de `CLOCK_MONOTONIC` sous WSL2 en charge soutenue) ; (ii) les compteurs `total_write_bytes`, `total_read_bytes` et `sustained_io_gbs` (émis uniquement dans `stdout.json`, hors `TitanCert`) n'ont pas pu être récupérés après purge automatique de `/tmp` WSL2 lors de l'arrêt par inactivité de la VM (`fibtitan plan` projetait `estimated_tbw_gib = 242,19 GiB` pour `estimated_rw_factor = 29,9`). Le jalon `F(10B)` sur Colab `T4 --high-mem` provient de la validation croisée opt-in 3 voies / 4 moteurs pilotée par `Colab/` (`0,04 CU` au total, `0` session résiduelle) et confirme une parité `SHA-256` `64/64` avec la RTX 5080 locale et `CPU/`.

## Micro-benchmarks natifs C++20 et CUDA (`[MESURÉ]`)

| Sous-système | Commande de reproduction | Mesure vérifiée sur station de référence |
|---|---|---|
| **Mise à l'échelle NTT CPU 24T** | `make -C engines/cpu bench-scaling` | Accélération **`9,85×`** sur 24 threads (`0` AVX-512 `zmm`, déterminisme bit à bit, commit `947df18`) |
| **Débit hachage matériel `SHA-NI`** | `make -C engines/cpu bench-shani` | **`4,34 Go/s`** sur bloc de `256 MiB` ([`engines/common/sha256_sci61.hpp`](../engines/common/sha256_sci61.hpp), commit `947df18`) |
| **Feuille complète `1,50 GiB` & CRT `GPU-Garner` 192 bits** | `make -C engines/cuda test-device` puis `./build/test_cuda_leaf_device --full-leaf` | Feuille `B_leaf_GPU = 1,50 GiB` validée à `peak_vram = 12 295 MiB` et `VmHWM = 6 406 MiB` ; noyau `GPU-Garner` mesuré en **`19,35 ms`** (commit `947df18`) |
| **Registres PTX (`sm_80..sm_120`)** | `make -C engines/cuda check-ptxas-spill` | **`300 / 300`** instanciations (`12` kernels chauds × `5` architectures) à **`0` octet** de cadre de pile (*stack frame*) et **`0` spill** |

> **Note sur `test-device`** : `make -C engines/cuda test-device` exécute par défaut les 3 suites rapides de [`test_cuda_leaf_device.cu`](../engines/cuda/tests/test_cuda_leaf_device.cu) (`test_cuda_bailey_smem_256_all_radices`, `test_cuda_gpu_garner_max_carry_chain`, `test_cuda_ooc_leaf_r3_zero_residual`). Le 4e test validant la feuille complète `1,50 GiB` (`test_cuda_1_5gio_leaf_vram_vmhwm`, plafonds `peak_vram <= 12,5 GiB` et `VmHWM <= 8 GiB`) s'active explicitement avec le drapeau `--full-leaf`.

## Calibration des feuilles GPU (`D-02`), feuilles CPU et budgets mémoire

La taille maximale d'une feuille NTT `15-smooth` GPU (`B_leaf_GPU`, décision de calibration VRAM `D-02`) est adaptée à la VRAM physique par `sysinfo.CalibrateGPULeafLimbs` ([`internal/sysinfo/plan.go`](../internal/sysinfo/plan.go)) côté planificateur Go et par `titan::cuda::calibrate_gpu_leaf_limbs` ([`engines/cuda/include/cuda_leaf_15smooth.cuh`](../engines/cuda/include/cuda_leaf_15smooth.cuh)) côté worker CUDA, en tenant compte du plafond WDDM sur Windows 11 / WSL2 :

| Profil GPU | Seuil planificateur Go / seuil worker CUDA | `B_leaf_GPU` (limbes `uint64`) | Taille d'opérande feuille | Empreinte `VmHWM` hôte (`4 × leafBytes` avec `GPU-Garner`) |
|---|---|---:|---:|---:|
| **GPU `< 8 GiB` VRAM** *(worker C++ uniquement)* | — / `> 0` et `< 8 GiB` | `1 << 25` (`33 554 432`) | **`0,25 GiB`** | `~1,00 GiB` (`2,00 GiB` VRAM pour 4 tampons) |
| **GPU `8–13 GiB` VRAM** *(worker C++ uniquement)* | — / `>= 8 GiB` et `< 14 GiB` | `3 << 25` (`100 663 296`) | **`0,75 GiB`** | `~3,00 GiB` (`6,00 GiB` VRAM pour 4 tampons) |
| **Station locale RTX 5080 (WDDM) / Tesla T4 `16 GiB`** | `<= 20 GiB` / `>= 14 GiB` | `3 << 26` (`201 326 592`) | **`1,50 GiB`** | `~6,00 GiB` (VRAM `<= 12,25 GiB` sous WDDM) |
| **NVIDIA L4 `24 GiB`** | `<= 28 GiB` / `>= 21 GiB` | `5 << 26` (`335 544 320`) | **`2,50 GiB`** | `~10,00 GiB` |
| **NVIDIA A100 `40 GiB`** | `<= 48 GiB` / `>= 36 GiB` | `1 << 29` (`536 870 912`) | **`4,00 GiB`** | `~16,00 GiB` |
| **NVIDIA A100 / H100 `80 GiB`** | `<= 88 GiB` / `>= 72 GiB` | `1 << 30` (`1 073 741 824`) | **`8,00 GiB`** | `~32,00 GiB` |
| **NVIDIA RTX PRO 6000 / G4 `96 GiB`** | `> 88 GiB` / `>= 88 GiB` | `5 << 28` (`1 342 177 280`) | **`10,00 GiB`** | `~40,00 GiB` |

Le worker CUDA utilise des bornes inférieures légèrement abaissées (`14`, `21`, `36`, `72`, `88 GiB`) pour absorber de façon homogène les déclarations VRAM en GiB (IEC) et en Go (SI) des pilotes NVIDIA. Pour le worker CPU (`fibtitan-cpu`), `calibrateCPULeafLimbs` dimensionne la feuille à `45 %` de `RAMAvail / 128` octets par limbe (bornée dans `[4 096, Max15SmoothNTTLen / 2]`), avec une empreinte hôte estimée à `10 × leafBytes` (contre `4 × leafBytes` sur GPU grâce à `GPU-Garner`).

Mécanismes clés d'optimisation mémoire et E/S :
- **Allocation `HugeU64Vec` alignée `2 MiB` THP** ([`engines/common/slab_file.hpp`](../engines/common/slab_file.hpp)) : alloue les tampons `>= 2 MiB` (`THP_THRESHOLD_LIMBS = 262 144`) via `posix_memalign` + `madvise(..., MADV_HUGEPAGE)` avec mise à zéro parallèle (`alloc_zero_par`), éliminant les blocages de défauts de page mono-thread de `std::vector` et autorisant l'`O_DIRECT` sans copie.
- **Double tampon hôte épinglé (`128 MiB`)** : `PINNED_STAGE_MAX_WORDS = 8 << 20` (`64 MiB` × 2) recouvre les transferts PCIe et les passes NTT sur GPU (`min_gpu_conv_limbs = 65 536` pour amortir PCIe).
- **Solveur de coût total `SolveOptimalToomChain`** ([`internal/sysinfo/toom.go`](../internal/sysinfo/toom.go)) : sélectionne la chaîne Toom-Cook décroissante dans `{6, 5, 4, 3, 2}` (profondeur `1..4`) et la racine compacte éventuelle (`SB2x2` / `SB3x3`) qui minimisent `T_GPU + T_NVMe` parmi les modes RAM (`100%_RAM`, `FULL_RAM(L>=1)`, `HALF_RAM(acc_L1+L>=2)`, `FULL_RAM(L>=2)`, `SBm+FULL_RAM(L>=2)`, `SB2+HALF_RAM(acc_L2)`), sous les réserves strictes de `6 GiB` de RAM OS (`RAMOSMarginBytes`, exigence `ENF-04`) et de `35 GiB` de marge disque physique (`DiskSafetyMarginBytes`, exigence `ENF-03`).
- **Perforation `FALLOC_FL_PUNCH_HOLE` regroupée (`4 MiB` par défaut)** : libère les dalles intermédiaires dès leur consommation (`punch_granularity_bytes = 4 MiB` par défaut dans `slab_file.hpp` et `takahashi_titan.hpp`, configurable jusqu'à `16 MiB`, pré-allocation glissante `64 MiB`), bornant l'empreinte physique VHDX et garantissant `0 o` résiduel (`D-08`).

## Paliers Out-of-Core trans-téra (`[PROJETÉ]`, harnais `fibtitan campaign`)

> **Statut épistémique (`PROTO-02`)** : contrairement à `F(500B)` et `F(1T)` mesurés en direct ci-dessus (`ISS-01` partiellement validé ; `E-04` clos à `100,19 %` de restitution VHDX ; `QAS-07` `--resume >= 1T` non exécuté), les paliers `F(1,5T)..F(4,39T)` demeurent **`[PROJETÉ]`** tant que la campagne opt-in pilotée par `fibtitan campaign` (et [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1) à la racine du monorepo sous Windows/WSL2, voir [`GPU/README.md`](../README.md) §5) n'a pas consigné ses mesures réelles dans `campaign_report.json`.

| Profil disque (double profil `D-01`) | Paliers cibles | Mode Compact | Pic disque transitoire `[PROJETÉ]` | Temps mur cible (`0 CU` local) `[PROJETÉ]` |
|---|---|---|---|---|
| **Profil A** (`C:` local `~412 GiB` utiles, marge `35 GiB`) | `F(1,5T)` · `F(2T)` | `off` | `262,7 GiB` · `350,2 GiB` | `41–56 min` (@ `5 Go/s`) · `64–88 min` (@ `3 Go/s`) |
| **Profil A** (plafond compact `C:`) | `F(2,42T)` (`2420B`) | `sb2` (`SB2x2`) | `342,3 GiB` (`<= 395 GiB` avec checkpoint `m = floor(N/2)`) | `> 60 min` (atteignable sur `C:` sans SSD externe) |
| **Profil B** (NVMe dédié `>= 515 GiB` libres / `>= 1 To`) | `F(3,21T)` · `F(4T)` · `F(4,39T)` | `off` (`3,21T`, `4,39T`) / `sb2` (`4T`) | `605,3 GiB` · `592,7–754,3 GiB` · `827,9 GiB` | `~2,3–5,5 h` local (`<= 60 min` sur VM GPU NVMe `>= 5 Go/s`) |

Le harnais `fibtitan campaign` ([`internal/cli/campaign.go`](../internal/cli/campaign.go)) protège toute campagne trans-téra par des coupe-circuits *fail-closed* (`ExitRuntimeIO = 4`) : pré-vol `doctor` + `plan` sur tous les paliers avant écriture, plafond cumulé d'écriture SSD (`--max-tbw-gib 2500` par défaut), débit soutenu minimal `>= 3,0 Go/s` vérifié sur `F(500B)` (`--min-nvme-gbs`), restitution physique VHDX `>= 90 %` à `t + 5 s` après `F(1T)` via [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1) (racine ; vérifiée à `100,19 %` sur le tir `F(1T)` ci-dessus, `E-04` clos) et vérification de `0 o` résiduel après chaque palier (`D-08`).

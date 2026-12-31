# Guide de performance — FibTitan (`GPU/`)

## Vue d'ensemble

Ce document synthétise l'ingénierie de performance de `FibTitan` (`github.com/agbruneau/Fib/GPU`), les jalons mesurés jusqu'à `F(500B)` en Out-of-Core CUDA, les micro-benchmarks natifs C++20/CUDA, les règles de calibration mémoire/VRAM/NVMe et les enveloppes projetées pour les campagnes trans-téra (`F(1T)..F(4,39T)`).

Station de référence des mesures `[MESURÉ]` : `Intel Core Ultra 9 275HX` (24C/24T, `63,38 GiB` DDR5 hôte / `50,98 GiB` WSL2), `NVIDIA GeForce RTX 5080 Laptop` (`16 303 MiB` GDDR7, `sm_120`, plafond VRAM sûr WDDM `~12,25 GiB`), Windows 11 + WSL2 Ubuntu 24.04 LTS (`go 1.27.5`, `g++ 13.3.0`, `nvcc 13.0.88`, stockage `ext4` VHDX `SparseFile`).

## Jalons grande échelle vérifiés (`[MESURÉ]`, `0 CU`, `0 o` résiduel `D-08`)

Tous les jalons ci-dessous ont produit des empreintes SHA-256 `"FIBC"` v1 / `"LUCC"` v1 vérifiées `64/64` et des certificats `TitanCert v1.1/v1.2` valides :

| Jalon ($N$) | Séquence | Moteur & Régime | Temps mur / moteur | RAM pic | Disque pic | Empreinte `SHA-256[:12]` |
|---:|---|---|---:|---:|---:|---|
| `10B` (`10_000_000_000`) | `fib` | `fibtitan-cuda` (`R2`, RTX 5080) | **`2,03 s`** (`2 249 ms` mur) | `1,87 GiB` | `0 o` (`100%_RAM`) | `725499faec5b` |
| `10B` (`10_000_000_000`) | `fib` | `fibtitan-cuda` (`R2`, Colab `T4 --high-mem`) | **`11,04 s`** (`11 037 ms`) | `1,86 GiB` | `0 o` (`100%_RAM`) | `725499faec5b` |
| `10B` (`10_000_000_000`) | `pair` | `fibtitan-cuda` (`R2`, RTX 5080, `TitanCert v1.2`) | **`2,72 s`** (`+34 %` vs `fib`) | `2,27 GiB` | `0 o` (`100%_RAM`) | `fib`: `725499faec5b` · `lucc`: `2938c1eb7e42` |
| **`100B`** (`100_000_000_000`) | `fib` | `fibtitan-cuda` (`R2`, RTX 5080) | **`22,43 s – 23,91 s`** (`<= 25 s`) | `21,80 GiB` | `0 o` (`100%_RAM`) | **`a958718e6c54`** |
| **`500B`** (`500_000_000_000`) | `fib` | `fibtitan-cuda` (`R3` OOC, RTX 5080) | **`25m 33,7 s`** (`1 533,7 s`) | `46,04 GiB` (`0` swap) | **`80,82 GiB`** (`0 o` résiduel) | **`52c64c3a69be`** |

Sur `F(500B)` (`bitlen = 347 120 956 815`, `5 423 764 951` limbes, résultat logique de `40,41 GiB`), le pic disque mesuré (`86 780 239 224` octets = `80,82 GiB`) correspond à **40 octets près** à la prédiction analytique de `fibtitan plan`, avec racine Merkle RFC 6962 `015df424da8b...` et restitution intégrale de l'espace disque en fin de calcul (`D-08`).

## Micro-benchmarks natifs C++20 et CUDA (`[MESURÉ]`)

| Sous-système | Commande de reproduction | Mesure sur station de référence |
|---|---|---|
| **Mise à l'échelle NTT CPU 24T** | `make -C engines/cpu bench-scaling` | Accélération **`9,85×`** sur 24 threads (`0` AVX-512 `zmm`, déterminisme bit à bit) |
| **Débit hachage matériel `SHA-NI`** | `make -C engines/cpu bench-shani` | **`4,34 Go/s`** sur bloc de `256 MiB` (`engines/common/sha256_sci61.hpp`) |
| **CRT `GPU-Garner` 192 bits** | `make -C engines/cuda test-device` | **`19,35 ms`** sur feuille complète `B_leaf_GPU = 1,50 GiB` (`peak_vram = 12 295 MiB`, `VmHWM = 6 406 MiB`) |
| **Registres PTX (`sm_80..sm_120`)** | `make -C engines/cuda check-ptxas-spill` | **`300 / 300`** instanciations à **`0` octet** de stack frame et **`0` spill** |

## Calibration des feuilles GPU (`D-02`) et budgets mémoire

La fonction `sysinfo.CalibrateGPULeafLimbs` (et son homologue C++ `titan::cuda::calibrate_gpu_leaf_limbs`) adapte la taille maximale d'une feuille NTT `15-smooth` (`B_leaf_GPU`) à la VRAM physique tout en respectant le plafond WDDM sur Windows 11 / WSL2 :

| Profil GPU | VRAM totale | `B_leaf_GPU` (limbes `uint64`) | Taille d'opérande feuille | Empreinte `VmHWM` hôte (avec `GPU-Garner`) |
|---|---:|---:|---:|---:|
| **Station locale RTX 5080 (WDDM)** | `16 GiB` (`<= 20 GiB`) | `3 << 26` (`201 326 592`) | **`1,50 GiB`** | `~6,00 GiB` (`4 × leafBytes`, VRAM `<= 12,25 GiB`) |
| **NVIDIA L4** | `24 GiB` (`<= 28 GiB`) | `5 << 26` (`335 544 320`) | **`2,50 GiB`** | `~10,00 GiB` |
| **NVIDIA A100 40 Go** | `40 GiB` (`<= 48 GiB`) | `1 << 29` (`536 870 912`) | **`4,00 GiB`** | `~16,00 GiB` |
| **NVIDIA A100 / H100 80 Go** | `80 GiB` (`<= 88 GiB`) | `1 << 30` (`1 073 741 824`) | **`8,00 GiB`** | `~32,00 GiB` |
| **NVIDIA RTX PRO 6000 / G4 96 Go** | `96 GiB` (`> 88 GiB`) | `5 << 28` (`1 342 177 280`) | **`10,00 GiB`** | `~40,00 GiB` |

Mécanismes clés d'optimisation mémoire et E/S :
- **Allocation `HugeU64Vec` (`2 MiB` THP)** : évite le coût mono-thread de mise à zéro `std::vector` sur les tampons multi-Gio et permet des transferts `O_DIRECT` sans copie intermédiaire.
- **Double tampon hôte épinglé (`128 MiB`)** : `PINNED_STAGE_MAX_WORDS = 8 << 20` (`64 MiB` × 2) recouvre les transferts PCIe et les transformations NTT par colonnes.
- **Solveur de coût total `SolveOptimalToomChain`** : minimise `T_GPU + T_NVMe` parmi les chaînes décroissantes `{6, 5, 4, 3, 2}` (profondeur `1..4`) et les racines compactes `SB2x2` / `SB3x3` sous les réserves strictes `RAMAvail - 6 GiB` (`ENF-04`) et `DiskFree - 35 GiB` (`ENF-03`).
- **Perforation `FALLOC_FL_PUNCH_HOLE` regroupée (`4–16 MiB`)** : libère les dalles intermédiaires dès leur consommation, bornant l'empreinte physique VHDX et garantissant `0 o` résiduel (`D-08`).

## Paliers Out-of-Core trans-téra (`[PROJETÉ]`, harnais `fibtitan campaign`)

> **Statut épistémique (`PROTO-02`)** : contrairement à `F(500B)` mesuré en direct ci-dessus, les paliers `F(1T)..F(4,39T)` demeurent **`[PROJETÉ]`** tant que la campagne opt-in §5 de [`README.md`](../README.md) n'a pas consigné `campaign_report.json`.

| Profil disque (`D-01`) | Paliers cibles | Mode Compact | Pic disque transitoire `[PROJETÉ]` | Temps mur cible (`0 CU` local) `[PROJETÉ]` |
|---|---|---|---|---|
| **Profil A** (`C:` local `~412 GiB` utiles) | `F(1T)` · `F(1,5T)` · `F(2T)` | `off` | `161,6 GiB` · `262,7 GiB` · `350,2 GiB` | `18–28 min` (`1T`) · `41–56 min` (`1,5T..2T` @ `5 Go/s`) |
| **Profil A** (plafond compact `C:`) | `F(2,42T)` (`2420B`) | `sb2` (`SB2x2`) | `342,3 GiB` (`<= 395 GiB` avec checkpoint) | `> 60 min` (atteignable sur `C:` sans SSD externe) |
| **Profil B** (NVMe dédié `>= 1 To`) | `F(3,21T)` · `F(4T)` · `F(4,39T)` | `off` / `sb2` | `605,3 GiB` · `592,7–754,3 GiB` · `827,9 GiB` | `~2,3–5,5 h` local (`<= 60 min` sur VM GPU NVMe `>= 5 Go/s`) |

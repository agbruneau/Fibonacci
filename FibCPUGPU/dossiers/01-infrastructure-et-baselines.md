# Dossier 01 — Infrastructure hôte, bandes passantes mesurées et baselines `FibCPU` / `FibGPU`

> **Projet `FibCPUGPU`** · Auteur : `bench-infra` · Régime : **100 % local (`0 CU`, zéro Google Colab)** · Dépôt audité en lecture seule (`c:\Github\Fibonacci`).
>
> **Discipline épistémique** : toute valeur marquée **MESURÉ** provient d'une exécution directe sur cet hôte ou d'un relevé certifié du monorepo ; toute borne théorique, dérivation de formule ou extrapolation est explicitement marquée **THÉORIQUE** ou **ESTIMÉ**.

---

## 1. Profil matériel exact de l'hôte et toolchains (MESURÉ)

### 1.1 Matériel hôte Windows 11 et environnement WSL2 Ubuntu 24.04

| Sous-système | Caractéristique vérifiée (MESURÉ) | Incidence directe sur `FibCPUGPU` (`50B` / `100B`) |
|---|---|---|
| **CPU** | `Intel Core Ultra 9 275HX` (Arrow Lake-HX, Family 6 Model 198 Stepping 2), **24 cœurs / 24 threads** (`8 P-cores + 16 E-cores`, 1 thread/cœur, base `2,70 GHz`) | 24 travailleurs physiques exploitables pour le tuilage L1d, le CRT Garner et le parallélisme de listes ; sans Hyper-Threading (pas de contention SMT en L1d) |
| **Caches physiques** (`Win32_CacheMemory`) | **P-cores (8×)** : `L1d = 48 Kio` (`384 Kio`), `L1i = 64 Kio` (`512 Kio`), `L2 = 3 Mio` (`24 Mio`). **E-cores (16×, 4 grappes)** : `L1d = 32 Kio` (`512 Kio`), `L1i = 64 Kio` (`1 024 Kio`), `L2 = 4 Mio`/grappe (`16 Mio`). **Total physique** : `L1d = 896 Kio`, `L1i = 1,5 Mio`, **`L2 = 40 Mio`**, **`L3 = 36 Mio`** (12 voies). *(Note : `lscpu -C` sous WSL2 virtualise en topologie uniforme `L1d 48K×24`, `L2 3M×24 = 72 Mio`, `L3 36 Mio`.)* | Taille de tuile L1d sûre sur P-cores et E-cores simultanément : **`<= 16 Kio`/opérande** (`32 Kio` de jeu de travail pour 2 opérandes) |
| **ISA x86-64** (`/proc/cpuinfo`) | `avx2`, `fma`, `bmi1`, `bmi2`, `adx`, `sha_ni`, `aes`, `vaes`, `pclmulqdq`, `vpclmulqdq`, `avx_vnni`, `gfni`, `popcnt`, `movbe`, `clwb`, `fsrm`, `erms` (**pas d'AVX-512**) | `BMI2`/`ADX` (`mulx`, `adcx`, `adox`) pour Garner CRT 192 bits et multi-précision 64 bits ; `AVX2` pour *Matrix Leapfrog* ; `SHA-NI` pour `"FIBC"` v1 |
| **RAM hôte DDR5** | **`63,38 Gio`** utilisables (`68 050 001 920` o) sur **2 × 32 Gio** `SK Hynix HMCG88AGBSA095N` **DDR5-5600** dual-channel (**THÉORIQUE** : `89,60 Go/s`) | Suffit largement pour héberger en RAM hôte `F(50B)` (`4,04 Gio`), `F(100B)` (`8,08 Gio`) et les tampons CRT (`~24–36 Gio`), à condition d'exposer la RAM à WSL2 |
| **RAM WSL2 actuelle** (`/proc/meminfo`) | Aucun `%USERPROFILE%\.wslconfig` présent → plafond par défaut 50 % hôte : **`MemTotal = 31,03 Gio`** (`32 541 636 Kio`), `MemAvailable = 29,43–30,26 Gio`, `SwapTotal = 8,00 Gio` | **Goulet opérationnel immédiat** : bloque `cpu-flint` à `50B` (`42,43 Gio` requis) et limite tout tampon hôte CRT à `< 30 Gio`. **Action requise** : `.wslconfig` `[wsl2] memory=52GB` à `54GB` (libère `~52–54 Gio` en WSL2 tout en préservant `~9–11 Gio` pour Windows) |
| **GPU CUDA** | `NVIDIA GeForce RTX 5080 Laptop GPU` (Blackwell **`sm_120`**, CC `12.0`), **`60 SM`**, **`48,00 Mio` L2**, `100 Kio` shared mem/SM, **`16 302,6 Mio`** (`15,920 Gio`, `17 094 475 776` o) **GDDR7**, **`15 045 Mio` (`14,692 Gio`) libres** sous WSL2, bus **256 bits**, mémoire **`14 001 MHz`** (`28 Gbps`, **THÉORIQUE** : `896,06 Go/s`), boost max `3 090 MHz`, `175 W`, pilote **`595.79`**, CUDA **`13.0`**, **`FP32/FP64 = 64`**, **`asyncEngineCount = 1`** | `FP32/FP64 = 64` exclut `cuFFT` FP64 pour la vitesse et la VRAM ; **`14,69 Gio` libres** imposent une architecture NTT 64 bits à **1 premier résident à la fois** (ou 1-niveau Karatsuba / 4-step hors-VRAM) pour `50B` et `100B` |
| **Lien PCIe** (`nvidia-smi`) | Capacité GPU : `Gen 5 × 16` ; état repos : `Gen 1 × 8` ; **état actif mesuré en charge (`P0`) : `Gen 5 × 8`** (**THÉORIQUE** : `~31,5 Go/s` unidirectionnel) | Débit PCIe plafonné à `~28,7 Go/s` (et half-duplex par `asyncEngineCount = 1`) |
| **Stockage NVMe** | **Unique NVMe physique** : `SK hynix HFS001TEJ9X101N` (`953,87 Gio` / `1 024,2 Go`), partition `C:` `NTFS` (`924 Gio` / `992,1 Go` total, **`515,6 Gio` / `553,6 Go` libres**). Disque virtuel WSL2 `/dev/sdd` (`ext4.vhdx` sur `C:`) : `1 007 Gio` virtuels (`29 Gio` utilisés, bornés physiquement par `C:`). **`G:` (`924 Gio`, `489,8 Gio` libres) est un montage virtuel `FAT32` « Google Drive »** (pas un second NVMe local). | `515,6 Gio` (`553,6 Go`) libres sur `C:` suffisent largement pour les jalons `"FIBC"` v1 (`13,97 Go` cumulés pour `{1B, 10B, 50B, 100B}`) et les scratchs temporaires ; **ne jamais cibler `G:`** pour les écritures haute performance |

### 1.2 Toolchains et bibliothèques installés (MESURÉ)

| Outil / bibliothèque | Windows 11 natif | WSL2 Ubuntu 24.04 (`kernel 6.18.58.1`) |
|---|---|---|
| **Go** | `go1.27.4 windows/amd64` (`C:\Program Files\Go\bin\go.exe`) | `/usr/bin/go` `1.22.2` + **`~/sdk/go1.27.0`** (`go1.27.0 linux/amd64`) |
| **Rust / Cargo** | `rustc 1.99.1` / `cargo 1.99.1` | `rustc 1.98.0` / `cargo` (`~/.cargo/bin`) |
| **GCC / G++** | MinGW-w64 WinLibs (`gcc.exe`) | `gcc` / `g++ 13.3.0` (`Ubuntu 13.3.0-6ubuntu2~24.04.1`) |
| **CUDA Toolkit** | Absent | **`nvcc 13.0`** (`V13.0.88`, `/usr/local/cuda/bin/nvcc`) |
| **FLINT / GMP / MPFR** | Absent | Archives statiques précompilées dans `~/.cache/fibgpu-deps/prefix/lib/` : **`libflint.a` (FLINT `3.6.0`, AVX2, `127,6 Mio`)**, **`libgmp.a` (GMP `6.3.0`)**, **`libmpfr.a` (MPFR `4.2.2`)** |
| **Mojo** | Absent | **`Mojo 1.1.0` (`8189361e`)** (`~/.local/bin/mojo`, venv `~/.venvs/mojo`) |
| **Zstandard (`zstd`)** | Absent | **`zstd v1.5.6`** (`/home/agbruneau/.local/bin/zstd` + `libzstd-dev` système) |
| **Python** | `Python 3.14` (`C:\Python314\python.exe`) | `python3` (`/usr/bin/python3`) |

---

## 2. Micro-sondes matérielles mesurées sur l'hôte réel (MESURÉ)

Les deux micro-sondes natives (`nvcc -O3 -arch=sm_120` et `g++ -O3 -march=native -pthread`) ont été compilées et exécutées dans `/tmp/fibcpugpu_bench_hw` (WSL2), puis supprimées intégralement après relevé.

### 2.1 Bande passante CUDA RTX 5080 Laptop (`sm_120`, médiane de 7 passes après warmup)

| Mesure | Taille / trafic comptabilisé | Latence médiane | Débit mesuré (Go/s) | Débit mesuré (Gio/s) | Efficacité / remarque |
|---|---|---:|---:|---:|---|
| **H2D pinné** (`cudaMallocHost`, 1 stream) | `256 Mio` (`268,4 Mo`) | `9,367 ms` | **`28,66 Go/s`** | `26,69 Gio/s` | `~91 %` du plafond PCIe `Gen 5 × 8` (`~31,5 Go/s`) |
| **D2H pinné** (`cudaMallocHost`, 1 stream) | `256 Mio` (`268,4 Mo`) | `9,375 ms` | **`28,63 Go/s`** | `26,67 Gio/s` | Symétrique à H2D |
| **Bidirectionnel simultané** (2 streams non bloquants `s1` H2D + `s2` D2H) | `2 × 256 Mio` (`536,9 Mo` agrégés) | `18,692 ms` mur (`s1=9,364`, `s2=9,374`) | **`28,72 Go/s`** agrégé (**`14,36 Go/s`**/sens) | `26,75 Gio/s` agrégé | **Sérialisation stricte** due à `asyncEngineCount = 1` : aucun recouvrement H2D/D2H (`18,69 ≈ 9,36 + 9,37 ms`) |
| **Recouvrement H2D + calcul GPU** (2 streams `s_copy` + `s_comp`) | `256 Mio` H2D (`9,453 ms`) + kernel (`0,806 ms`) | `9,570 ms` (vs `10,259 ms` somme) | — | — | **`85,5 %` de recouvrement effectif** : le moteur DMA recouvre bien le calcul GPU |
| **VRAM D2D `cudaMemcpyAsync`** | `512 Mio` copie (`1 024 Mio` trafic 2×) | `1,398 ms` | **`767,94 Go/s`** | `715,20 Gio/s` | `85,7 %` du pic GDDR7 théorique (`896,06 Go/s`) |
| **VRAM kernel addition `uint64` scalaire** (`c = a + b`) | `3 × 256 Mio` (`768 Mio` trafic 3×) | `1,022 ms` | **`788,25 Go/s`** | `734,12 Gio/s` | `88,0 %` du pic théorique |
| **VRAM kernel addition `uint64` vectorisé** (`ulonglong2`, 128 bits) | `3 × 256 Mio` (`768 Mio` trafic 3×) | `1,019 ms` | **`790,51 Go/s`** | `736,22 Gio/s` | **`88,2 %`** du pic théorique |

**Ratios physiques clés (MESURÉ)** :
- **GDDR7 / PCIe unidirectionnel** : `790,51 / 28,66 =` **`27,6×`**.
- **GDDR7 / PCIe par sens en bidirectionnel** : `790,51 / 14,36 =` **`55,0×`**.
- **Implication critique pour `C3`** : un pipeline hybride CPU/GPU peut masquer le calcul NTT derrière un transfert H2D **ou** D2H (`85,5 %` d'overlap), mais tout modèle de coût PCIe doit comptabiliser la **somme `H2D + D2H` sur un budget agrégé unique de `28,7 Go/s`**, et non `57,4 Go/s` full-duplex.

### 2.2 Bande passante CPU DDR5 / L1d (addition multi-précision 64 bits avec retenue) et NVMe

L'opération mesurée est l'addition en place `a[i] += b[i] + carry` avec dépendance sérielle réelle sur le drapeau de retenue `CF` (`_addcarry_u64` déroulé ×4 en registres et boucle assembleur x86-64 `adcq` déroulée ×4). Chaque limbe traité engendre `24` octets de trafic mémoire (`2` lectures + `1` écriture : RFO sur `a`, lecture de `b`, éviction sale de `a`). Médiane de 5 passes.

| Régime mémoire | Jeu de travail | Threads | Méthode | Latence / add | Débit (Glimbs/s) | Débit trafic 3× (Go/s) | Débit trafic 3× (Gio/s) |
|---|---|---:|---|---:|---:|---:|---:|
| **Cache L1d (`32 Kio`)** | `2 × 16 Kio` (`2 048` limbes/op.) | `1` | `_addcarry_u64` | `0,60 µs` | **`3,41`** | **`81,84 Go/s`** | `76,22 Gio/s` |
| **Cache L1d (`32 Kio`)** | `2 × 16 Kio` / thread | `1` | `adcq` asm | `0,81 µs` | `2,52` | `60,46 Go/s` | `56,31 Gio/s` |
| **Cache L1d (`32 Kio`)** | `2 × 16 Kio` / thread (`768 Kio` tot.) | **`24`** | `_addcarry_u64` | `1,39 µs` (24×) | `35,42` | `850,01 Go/s` | `791,63 Gio/s` |
| **Cache L1d (`32 Kio`)** | `2 × 16 Kio` / thread (`768 Kio` tot.) | **`24`** | `adcq` asm | `1,18 µs` (24×) | **`41,68`** | **`1 000,39 Go/s`** | **`931,69 Gio/s`** |
| **Hors cache (`128 Mio`/op., `~F(1B)`)** | `2 × 128 Mio = 256 Mio` (`16,78M` limbes) | `1` | `_addcarry_u64` | `16,295 ms` | `1,03` | `24,71 Go/s` | `23,01 Gio/s` |
| **Hors cache (`128 Mio`/op., `~F(1B)`)** | `2 × 128 Mio = 256 Mio` | `1` | `adcq` asm | `15,689 ms` | **`1,07`** | **`25,66 Go/s`** | `23,90 Gio/s` |
| **Hors cache (`128 Mio`/op., `~F(1B)`)** | `2 × 128 Mio = 256 Mio` | `8` | `_addcarry_u64` | `4,857 ms` | `3,45` | `82,91 Go/s` | `77,22 Gio/s` |
| **Hors cache (`128 Mio`/op., `~F(1B)`)** | `2 × 128 Mio = 256 Mio` | **`24`** | `_addcarry_u64` | `4,051 ms` | `4,14` | `99,38 Go/s` | `92,56 Gio/s` |
| **Hors cache (`128 Mio`/op., `~F(1B)`)** | `2 × 128 Mio = 256 Mio` | **`24`** | `adcq` asm | **`3,731 ms`** | **`4,50`** | **`107,92 Go/s`**\* | `100,51 Gio/s` |
| **DDR5 strict (`512 Mio`/op., `~F(10B)`)** | `2 × 512 Mio = 1 024 Mio` (`67,11M` limbes) | `1` | `adcq` asm | `133,098 ms` | `0,50` | `12,10 Go/s` | `11,27 Gio/s` |
| **DDR5 strict (`512 Mio`/op., `~F(10B)`)** | `2 × 512 Mio = 1 024 Mio` | **`24`** | `adcq` asm | **`18,012 ms`** | **`3,73`** | **`89,42 Go/s`** | **`83,28 Gio/s`** |

*\*Note d'interprétation* : sur `256 Mio` (`128 Mio`/opérande) en passes répétées, le débit effectif de `99,4–107,9 Go/s` dépasse le pic théorique dual-channel DDR5-5600 (`89,60 Go/s`) en raison de la résidence partielle dans les `76 Mio` de caches cumulés (`L2 40 Mio + L3 36 Mio ≈ 30 %` du jeu de travail). À `1 024 Mio` (`13,5×` L2+L3), le débit 24 threads se stabilise exactement à **`89,42 Go/s`** (`99,8 %` du pic DDR5-5600), contre `12,10 Go/s` sur 1 thread (impact STLB sur `1 Gio` en pages `4 Kio`).

**Ratios CPU clés (MESURÉ)** :
- **Tuilage L1d (`32 Kio`) vs DDR5 hors cache sur 24 threads** : **`9,3×` à `11,2×`** (`41,68` vs `3,73–4,50 Glimbs/s`), soit `1,00 To/s` L1d agrégé vs `89,4 Go/s` DDR5 — preuve directe du gain d'une architecture `L1-Tiled Limb-Stripe` (`C5`).
- **24 threads vs 1 thread sur DDR5** : **`4,2×`** à `128 Mio`/opérande et **`7,4×`** à `512 Mio`/opérande.
- **GDDR7 GPU vs DDR5 CPU (24 threads)** : `790,51 / 89,42 =` **`8,84×`**.

**Écriture séquentielle NVMe (`512 Mio`, blocs `4 Mio`, WSL2 `ext4` sur `SK hynix HFS001TEJ9X101N`, médiane de 3 passes, MESURÉ)** :

| Mode d'écriture (`/tmp/fibcpugpu_bench_hw`) | Temps médian (`512 Mio`) | Débit (Go/s) | Débit (Gio/s) | Portée |
|---|---:|---:|---:|---|
| **`O_DIRECT` + `fsync`** | `0,319 s` | **`1,68 Go/s`** | `1,57 Gio/s` | Plancher réaliste d'écriture soutenue WSL2 `ext4.vhdx` |
| **Bufferisé (page cache RAM)** | `0,089 s` | `6,06 Go/s` | `5,64 Gio/s` | Rafale absorbée par la RAM avant vidage disque |
| **Bufferisé + `fsync` forcé** | `0,489 s` | **`1,10 Go/s`** | `1,02 Gio/s` | Coût complet avec barrière de durabilité `ext4.vhdx` |

*(Note épistémique : ces débits incluent la couche `ext4.vhdx` de WSL2 où s'exécutent les moteurs natifs ; un accès NTFS direct Windows sans VHDX n'a pas été mesuré directement ici. À `1,68 Go/s` soutenus, l'écriture des 4 jalons exacts `{1B, 10B, 50B, 100B}` = `13,97 Go` a un plancher I/O disque **ESTIMÉ** d'environ `8,3 s`.)*

---

## 3. Baselines mesurées sur les binaires existants (lecture seule)

### 3.1 Rappel des mesures certifiées `1B` et `10B` du monorepo (MESURÉ)

Données certifiées sur cet hôte (`Core Ultra 9 275HX` + `RTX 5080 Laptop 16 Gio`, `0 CU`), extraites de [`README.md`](../../README.md), [`FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md`](../../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md), [`FibGPU/README.md`](../../FibGPU/README.md) et [`architecture/analyse-comparative-et-decision.md`](../../architecture/analyse-comparative-et-decision.md) :

| Moteur / binaire | `F(1B)` compute pur | `F(1B)` wall (`tests/`) | `F(10B)` compute pur | `F(10B)` wall (`tests/`) | Empreinte RAM hôte à `10B` |
|---|---:|---:|---:|---:|---:|
| **`FibGPU cuda-ntt`** (RTX 5080, WSL2) | **`236,11 ms`** | **`476,9 ms`** | **`962,82 ms`** | **`1 429,9 ms`** (`1 241,3 ms` local) | **`141,1 Mio`** (`104×` < `FibCPU` pré-ADR-0016) |
| **`FibGPU cuda-cufft`** (`--allow-slow-fp64`) | `484,45 ms` (`roe=0,0117`) | `625,5 ms` | **`exit 4`** (garde VRAM `19,56 > 15,78 Go`) | **`exit 4`** (`287,8 ms`) | — *(certifié `780,55 ms` sur Colab `A100` 80 Go)* |
| **`FibGPU cpu-flint`** (AVX2, `T = 8`, WSL2) | — | `756,6 ms` | **`6 702,05 ms`** (`6,70 s`) | `9 377,6 ms` | `~8,5 Gio` (garde `10,5·S`) |
| **`FibCPU fibcalc`** (`fast`, PGO, Win natif) | **`789,80 ms`** | `1 276,6 ms` | **`8 795 ms`** (`8,80 s`, `gc=0`) | `13 557,6 ms` | `10,90 Gio` (`10,63 Gio` en WSL2, `10,66 s`) |
| **`FibPolyglotte`** (`poly:rust` / `poly:go`) | — | `1 939,3` / `2 231,1 ms` | — | `19 229,1` / `21 934,2 ms` | NTT stdlib pure |

### 3.2 Mesures directes en mode liste contiguë et liste d'indices (MESURÉ)

Exécutées sur les binaires existants sans recompilation (`FibCPU/fibcalc.exe -algo fast -q` sous Windows natif ; `FibGPU/build/fibgpu list --target local -q` sous WSL2 pour `cpu-flint` et `cuda-ntt`). Médiane de 3 passes après warmup ; flux `sci` et `bin` consommés intégralement en mémoire / pipe (sans écriture disque). **Parité stricte vérifiée au nombre d'octets exact** entre les 3 moteurs sur tous les cas.

| Scénario | Format | Taille flux (exacte) | `FibCPU` (`fibcalc.exe` Win) | `FibGPU cpu-flint` (WSL2 wall / worker) | `FibGPU cuda-ntt` (WSL2 wall / worker) |
|---|---|---:|---:|---:|---:|
| **`0..100000`** (`100 001` termes) | `none` | `0 B` (résumé) | `36,90 ms` | **`21,03 ms`** (`11,98 ms` worker) | `105,37 ms` (`21,27 ms` worker) |
| **`0..100000`** | `sci` | `1 546 885 B` (`1,55 Mo`) | **`125,79 ms`** (`795k t/s`) | `202,35 ms` (`494k t/s`) | `202,89 ms` (`493k t/s`) |
| **`0..100000`** | `bin` | `436 691 112 B` (`436,7 Mo`) | **`218,49 ms`** (`2,00 Go/s`) | `277,65 ms` (`1,57 Go/s`) | `339,80 ms` (`1,29 Go/s`) |
| **`1000000..1002000`** (`2 001` termes) | `none` | `0 B` (résumé) | `21,38 ms` | **`13,08 ms`** (`6,71 ms` worker) | `235,49 ms` (`100,95 ms` worker) |
| **`1000000..1002000`** | `sci` | `34 017 B` (`34,0 Ko`) | `22,62 ms` | **`17,32 ms`** | `210,99 ms` |
| **`1000000..1002000`** | `bin` | `173 876 616 B` (`173,9 Mo`) | **`96,61 ms`** (`1,80 Go/s`) | `129,52 ms` (`1,34 Go/s`) | `326,37 ms` (`0,53 Go/s`) |
| **`100000000..100000200`** (`201` termes) | `none` | `0 B` (résumé) | `215,62 ms` | **`189,73 ms`** (`160,42 ms` worker) | `353,08 ms` (`231,73 ms` worker) |
| **`100000000..100000200`** | `sci` | `3 819 B` (`3,8 Ko`) | **`209,30 ms`** | `213,65 ms` | `367,46 ms` |
| **`100000000..100000200`** | `bin` | `1 744 290 192 B` (`1,744 Go`) | **`1 023,30 ms`** (`1,70 Go/s`) | `1 392,69 ms` (`1,25 Go/s`) | `1 547,31 ms` (`1,13 Go/s`) |
| **`1000000,10000000,100000000`** (3 indices) | `none` | `0 B` (résumé) | **`117,89 ms`** | `232,66 ms` (`201,62 ms` worker)\* | `215,80 ms` (`122,22 ms` worker) |
| **`1000000,10000000,100000000`** | `sci` | `54 B` | **`118,76 ms`** | `211,91 ms`\* | `234,79 ms` |
| **`1000000,10000000,100000000`** | `bin` | `9 632 688 B` (`9,63 Mo`) | **`124,20 ms`** | `219,74 ms`\* | `269,00 ms` |

*\*Défaut découvert à l'audit et vérifié par mesure* : avec `--threads 8` explicite, `cpu-flint` tombe à **`75,66 ms` wall / `65,53 ms` worker** (`3,08×` plus rapide !) sur `1000000,10000000,100000000` (voir §4.2).

**Enseignements des baselines de listes (MESURÉ)** :
1. **Boucle additive mono-thread dominante dès `100M`** : sur `100000000..100000200` (`none`), les 200 additions de `~1,085M` limbes (`8,68 Mo`/opérande) coûtent `~143 ms` sur `fibcalc.exe` (`~0,715 ms`/add, `~1,52 Glimbs/s`), `~103 ms` sur `cpu-flint` (`~0,515 ms`/add, `~2,11 Glimbs/s` en `mpn_add`) et `~175 ms` sur `cuda-ntt` (boucle C++ CPU `unsigned __int128` mono-thread, GPU inutilisé).
2. **Coût de sérialisation `bin` dominant sur grandes plages** : à `100M..100M+200`, l'émission de `1,744 Go` de trames `"FIBC"` v1 ajoute `+808 ms` sur `fibcalc.exe` (`~2,16 Go/s` nets sur pipe Windows) et `+1 200 ms` sur `fibgpu` (`~1,45 Go/s` via double pipe worker → Go → consommateur).
3. **Coût `sci` sur longues séries courtes** : sur `0..100000`, formater `100 001` chaînes `sci` `O(1)` ajoute `+89 ms` (`0,89 µs`/terme) sur `fibcalc.exe` et `+181 ms` (`1,81 µs`/terme) sur `cpu-flint`, montrant l'intérêt d'un générateur vectorisé/parallèle pour `0..100B` (`C5`).

---

## 4. Audit des plafonds exacts bloquant `50B` et `100B` dans le code existant

### 4.1 Tableau de dimensionnement exact par palier (CALCULÉ EXACTEMENT / VÉRIFIÉ PAR PRÉ-VOL)

Les tailles `bitlen` sont exactes (calculées par `floor(n·log2(φ) − 0,5·log2(5)) + 1` en précision 80 chiffres décimaux, parties fractionnaires distantes de 0 et 1). Les empreintes mémoire/VRAM reproduisent exactement les formules du code source ; les rejets `exit 4` ont été vérifiés directement sur les binaires.

| Grandeur | `1B` (`10⁹`) | `10B` (`10¹⁰`) | `20B` (`2·10¹⁰`) | `37,12B` (`37 119 342 902`)\* | **`50B` (`5·10¹⁰`)** | **`100B` (`10¹¹`)** |
|---|---:|---:|---:|---:|---:|---:|
| **`bitlen(F(n))`** (exact) | `694 241 913` | `6 942 419 136` | `13 884 838 272` | `25 769 803 648` | `34 712 095 681` | `69 424 191 362` |
| **Limbes `uint64`** (`L`) | `10 847 530` | `108 475 299` | `216 950 598` | `402 653 182` | `542 376 496` | `1 084 752 991` |
| **Taille brute `S`** (`8·L`) | `82,76 Mio` (`86,78 Mo`) | `827,60 Mio` (`867,80 Mo`) | `1,616 Gio` (`1,736 Go`) | `3,000 Gio` (`3,221 Go`) | **`4,041 Gio`** (`4,339 Go`) | **`8,082 Gio`** (`8,678 Go`) |
| **Trame `"FIBC"` v1** (`S + 24`) | `86 780 264 B` | `867 802 416 B` | `1 735 604 808 B` | `3 221 225 480 B` | `4 339 011 992 B` | `8 678 023 952 B` |
| **`FibCPU` `CalculationArena`** (`~2,66×`) | `0,215 Gio` | `2,147 Gio` | `4,294 Gio` | `7,969 Gio` | **`10,734 Gio`** | **`21,468 Gio`** |
| **`FibCPU` `PolValues` / `Bump` FFT** | `0,188 Gio` (`k=15`) | `1,626 Gio` (`k=16`) | `3,251 Gio` (`k=16`) | `6,126 Gio` (`> 4 Gio` miss) | **`8,126 Gio`** (`2,03×` cap) | **`16,251 Gio`** (`4,06×` cap) |
| **`FibCPU` `EstimateMemoryUsage`** | `2,715 Gio` | `15,807 Gio` | `30,355 Gio` | `55,260 Gio` | **`73,998 Gio`** (`exit 4` à `64G`) | **`146,736 Gio`** (`exit 4` à `64G`) |
| **`cpu-flint` garde RAM `10,5·S`** (`T=8`) | `0,849 Gio` | `8,486 Gio` | `16,972 Gio` | `31,500 Gio` | **`42,431 Gio`** (`exit 4` WSL) | **`84,861 Gio`** (`exit 4` hôte) |
| **`cpu-flint` garde RAM `9,1875·S`** (`T=7`) | *(hors fenêtre)* | *(hors fenêtre)* | *(hors fenêtre)* | `27,562 Gio` | **`37,127 Gio`** (OK si WSL `54G`) | **`74,254 Gio`** (`> 0,9·63,4 Gio`) |
| **`cuda-ntt` longueur `n_fft`** (mots 48b) | `2²⁴` (`16,8M`) | `3·2²⁶` (`201,3M`) | `3·2²⁷` (`402,7M`) | `2²⁹` (`536,9M`) | **`3·2²⁸`** (`805,3M`) | **`3·2²⁹`** (`1 610,6M`) |
| **`cuda-ntt` VRAM `V_alloc,ntt`** | `0,373 Gio` (`0,40 Go`) | `4,226 Gio` (`4,54 Go`) | **`8,452 Gio`** (`9,07 Go`) | `12,536 Gio` (`13,46 Go`) | **`18,115 Gio`** (`19,45 Go`, **`exit 4`**) | **`36,229 Gio`** (`38,90 Go`, **`exit 4`**) |

*\*`n = 37 119 342 902` est la borne exacte `max_supported_n` retournée par `fib_cuda` sur cette RTX 5080 (`14,688 Gio` libres, budget `0,92 × free = 13,513 Gio`). Au rang suivant, `l_words` franchit `2²⁸` et `n_fft` saute de `2²⁹` (`8,00 Gio` pour `d_ntt1+d_ntt2`) à `3·2²⁸` (`12,00 Gio`), poussant `V_alloc` à `~16,5 Gio > 15,92 Gio`.*

### 4.2 Plafonds exacts dans `FibCPU/`

1. **`largeWordPools` plafonné à `512M` mots = `4,00 Gio`** ([`FibCPU/internal/bigfft/pool.go`](../../FibCPU/internal/bigfft/pool.go#L41-L82), [`L176-L200`](../../FibCPU/internal/bigfft/pool.go#L176-L200)) et **`fftSizeThreshold` plafonné à `k = 16`** ([`FibCPU/internal/bigfft/fft.go`](../../FibCPU/internal/bigfft/fft.go#L223-L238), [`L276-L280`](../../FibCPU/internal/bigfft/fft.go#L276-L280)) :
   - `largeWordMaxWords = 512 << 20` (`536 870 912` mots = `4,00 Gio`). Dès **`n > ~24,5B`**, les tampons `PolValues` et `BumpAllocator` dépassent `512M` mots (`1 090,6M` mots = **`8,126 Gio`** à `50B`, `2 181,2M` mots = **`16,251 Gio`** à `100B`).
   - `getLargeWordPoolIndex` retourne `-1`, déclenchant `make([]big.Word, size)` brut à chaque transformée et un rejet systématique au GC (`wordSlicePoolMissCount`). De plus, `maxArenaPoolWords = 50_000_000` (`400 Mo` / `381,5 Mio`, [`fastdoubling.go`](../../FibCPU/internal/fibonacci/fastdoubling.go#L21)) empêche la rétention de l'arène au-delà de `~1,7B`.
2. **`CalculationArena` `~2,66×` et pic de tas Go** ([`FibCPU/internal/fibonacci/memory/arena.go`](../../FibCPU/internal/fibonacci/memory/arena.go#L29-L58)) :
   - 5 slots (`FK, FK1, T1, T2, T3`) de `wordsNeeded/2 + wordsNeeded/32 + 512` mots chacun (`85/32 = 2,65625×`), soit **`10,73 Gio`** à `50B` et **`21,47 Gio`** à `100B` avant même d'allouer `detachedResult` (`+4,04`/`+8,08 Gio`), `fftBump` (`+8,13`/`+16,25 Gio`) et les `PolValues` vivants (`+8,1` à `+32,5 Gio`).
   - **ESTIMÉ** : pic RSS réel de `~35–55 Gio` à `50B` (impossible en WSL2 `31 Gio`, critique sous Windows `63,4 Gio` avec GC Go) et `~70–100+ Gio` à `100B` (OOM / thrashing swap assuré sur l'hôte).
3. **`EstimateMemoryUsage` linéaire à `18× + 1,26 Gio`** ([`FibCPU/internal/fibonacci/memory/budget.go`](../../FibCPU/internal/fibonacci/memory/budget.go#L52-L74), [`L124-L151`](../../FibCPU/internal/fibonacci/memory/budget.go#L124-L151)) :
   - Formule au-delà des plafonds `cacheMaxBytes = 512 Mio` et `overheadPoolWarmMaxBytes = 768 Mio` : `(6 + 10 + 2) * bytesPerFib + 1 290 Mio`.
   - **MESURÉ** sur `fibcalc.exe -memory-limit 64G` : rejet immédiat `exit 4` à **`50B`** (`Total: 74.0 GB` = `74,00 Gio`) et **`100B`** (`Total: 146.7 GB` = `146,74 Gio`).
4. **`ComputeRange` strictement mono-thread** ([`FibCPU/internal/fibonacci/list.go`](../../FibCPU/internal/fibonacci/list.go#L123-L185)) :
   - Après un unique `CalculatePair(start)`, la boucle `for k := start;; k++ { a.Add(a, b); a, b = b, a }` tourne sur **1 seul cœur** sans tuilage L1d ni parallélisation par tranches. À `50B`/`100B`, les deux tampons roulants (`8,08`/`16,16 Gio`) excèdent largement le L3 (`36 Mio`) et subissent le plafond DDR5 mono-thread (`~12–25 Go/s`).
5. **`ComputeIndices` sans partage multiplicatif** ([`FibCPU/internal/fibonacci/list.go`](../../FibCPU/internal/fibonacci/list.go#L187-L307)) :
   - Seul un écart consécutif `<= opportunisticAddMaxDelta` (`64`, [`L23`](../../FibCPU/internal/fibonacci/list.go#L23)) profite d'avances additives ; sinon, chaque indice relance `calc.Calculate` de zéro séquentiellement ([`L225`](../../FibCPU/internal/fibonacci/list.go#L225)), sans partage d'états intermédiaires (`1B → 5B → 10B → 50B → 100B`) ni exécution parallèle.

### 4.3 Plafonds exacts dans `FibGPU/`

1. **`engines/cpu-flint` — garde pré-allocation `fib_check_ram_guard`** ([`FibGPU/engines/cpu-flint/src/fib_flint.c`](../../FibGPU/engines/cpu-flint/src/fib_flint.c#L444-L567)) :
   - Condition d'admission : `ram_factor * S <= 0,90 * MemAvailable`, avec `ram_factor = 10,5` (`T = 8`, plafonné par `largest_pow2_le_8` [`L431-L442`](../../FibGPU/engines/cpu-flint/src/fib_flint.c#L431-L442) — laissant 16 des 24 cœurs inactifs), abaissé à `10,5 × 7/8 = 9,1875` uniquement dans la fenêtre `final_half_limbs ∈ (144 789 875, 613 493 872]` (`n ∈ (~26,7B, ~113,1B]`).
   - **MESURÉ** (`fibgpu run --target local --engine cpu-flint`) :
     - **`50B`** : **`exit 4`** (`est_ram = 45 559 625 664 B` = `42,43 Gio`, `avail = 31 600 054 272 B` = `29,43 Gio` en WSL2 par défaut). *(Avec `.wslconfig memory=54GB`, `0,90 × ~52 Gio = 46,8 Gio > 42,43 Gio` : `50B` deviendrait admissible dans `cpu-flint`, mais au prix d'un plafond à 8 threads.)*
     - **`100B`** : **`exit 4`** (`est_ram = 91 119 251 244 B` = `84,86 Gio`, ou `74,25 Gio` à `T = 7`) — **bloqué même sur les `63,38 Gio` complets de l'hôte** (`0,90 × 63,38 = 57,04 Gio < 74,25 Gio`).
   - **Défauts supplémentaires en mode liste (`cpu-flint`)** : `fib_list_range` ([`fib_flint.c:685-837`](../../FibGPU/engines/cpu-flint/src/fib_flint.c#L685-L837)) exécute sa boucle `mpn_add` en **mono-thread** ; `fib_list_stdin` ([`L839-L930`](../../FibGPU/engines/cpu-flint/src/fib_flint.c#L839-L930)) recalcule chaque indice de zéro sans garde RAM ; et la condition `is_range` à [`fib_flint.c:975`](../../FibGPU/engines/cpu-flint/src/fib_flint.c#L975) omet d'appeler `flint_set_num_threads` en `--list-stdin` quand `--threads` vaut `0`, confinant les listes d'indices à **1 seul thread** (`201,62 ms` mesurés vs `65,53 ms` avec `--threads 8`).
2. **`engines/cuda` — empreinte VRAM résidente `cuda-ntt`** ([`FibGPU/engines/cuda/include/carry_cub.cuh`](../../FibGPU/engines/cuda/include/carry_cub.cuh#L130-L150), [`L258-L271`](../../FibGPU/engines/cuda/include/carry_cub.cuh#L258-L271), [`include/primes_ntt.cuh`](../../FibGPU/engines/cuda/include/primes_ntt.cuh#L42-L48), [`src/ntt_2p64.cu`](../../FibGPU/engines/cuda/src/ntt_2p64.cu#L1168-L1236), [`src/crt_carry.cu`](../../FibGPU/engines/cuda/src/crt_carry.cu#L972-L1039)) :
   - Formule exacte : `V_alloc,ntt = 16·n_fft` (`d_ntt1` + `d_ntt2` simultanés pour les 2 premiers 64 bits) `+ align256(⌈1,5·S⌉)` (`d_pool` pour les opérandes) `+ W_twiddles + W_cub`, avec garde `V_alloc,ntt <= min(0,92·free, free − 1 Gio)`.
   - **Cause racine du dépassement** : le découpage en mots de **48 bits** (`NTT_WORD_BITS = 48`) impose un surcoût de `4/3×` avant même le zero-padding `2×`, et le moteur conserve **les deux transformées NTT (`16·n_fft`) + le pool d'opérandes (`1,5·S`) simultanément en VRAM**.
   - **MESURÉ** (`fibgpu run --target local --engine cuda-ntt` sur RTX 5080 `14,688 Gio` libres) :
     - **`20B`** : `V_alloc = 8,452 Gio` (`9,075 Go`, `n_fft = 3·2²⁷`) — **passe** en VRAM.
     - **Plafond exact** : `max_supported_n = 37 119 342 902` (`12,536 Gio`, `n_fft = 2²⁹`).
     - **`50B`** : **`exit 4`** (`requested_bytes = 19 450 440 447` = **`18,115 Gio`** > `15,920 Gio` total).
     - **`100B`** : **`exit 4`** (`requested_bytes = 38 900 879 871` = **`36,229 Gio`** = `2,28×` VRAM totale).
3. **`engines/cuda` — `run_cuda_list_range` et `run_cuda_list_stdin`** ([`FibGPU/engines/cuda/src/takahashi.cu`](../../FibGPU/engines/cuda/src/takahashi.cu#L722-L1071)) :
   - Dans `run_cuda_list_range` ([`L753-L925`](../../FibGPU/engines/cuda/src/takahashi.cu#L753-L925)), seule la graine `F(start_n)` est calculée sur GPU ; le résultat est copié en RAM hôte et **toute la plage `start_n..end_n` est itérée sur 1 seul thread CPU** par `add_limbs_inplace` (`unsigned __int128`, [`L722-L749`](../../FibGPU/engines/cuda/src/takahashi.cu#L722-L749)), laissant les 60 SM GDDR7 à `0 %` et produisant des temps pires que `cpu-flint` et `FibCPU` (`353 ms` vs `190 ms` à `100M..100M+200`).
   - Dans `run_cuda_list_stdin` ([`L927-L1071`](../../FibGPU/engines/cuda/src/takahashi.cu#L927-L1071)), chaque indice appelle `compute_cuda_pair_for_list`, qui détruit et recrée `NttWorkspace` (`cudaMalloc`/`cudaFree`) et recommence le Fast Doubling depuis zéro.

---

## 5. Synthèse des contraintes physiques pour la conception `FibCPUGPU/`

| Contrainte mesurée sur cet hôte | Valeur mesurée | Exigence directe pour l'architecture cible (`C3 + C4 + C5`) |
|---|---|---|
| **VRAM libre RTX 5080** | **`14,69 Gio`** (`15,92 Gio` tot.) | Pour `50B` (`S = 4,04 Gio`) et `100B` (`S = 8,08 Gio`), impossible de résider 2 tampons NTT + pool en VRAM : exiger un **CRT séquentiel 1 premier à la fois** sur limbes `uint64` (ou Karatsuba 1-niveau / 4-step hors-VRAM) dont le tampon NTT actif reste `< 12 Gio` |
| **PCIe Gen 5 ×8 + `asyncEngineCount = 1`** | **`28,66 Go/s`** H2D/D2H, **`28,72 Go/s` agrégé** bidirectionnel, **`85,5 %`** overlap copie/calcul | Minimiser le volume PCIe par carré (`H2D + D2H` comptabilisés sur la même enveloppe `28,7 Go/s`), tout en recouvrant chaque transfert avec le calcul NTT/Garner |
| **RAM WSL2 par défaut vs hôte** | `31,03 Gio` WSL2 vs **`63,38 Gio`** DDR5 hôte | Prévoir `.wslconfig` (`memory=52GB`–`54GB`) comme prérequis `J0` pour `50B` et `100B` dans les workers Linux/CUDA |
| **GDDR7 vs DDR5 vs L1d (24T)** | `790,5 Go/s` vs `89,4 Go/s` vs `1 000,4 Go/s` | Calcul exact massif sur GPU GDDR7 (`8,8×` DDR5) ; additions contiguës exactes `[A..B]` tuilées en L1d (`9–11×` DDR5) ; *Matrix Leapfrog* `sci`/`mod` sur AVX2 et/ou CUDA |
| **NVMe séquentiel WSL2** | **`1,68 Go/s`** (`O_DIRECT`), `515,6 Gio` (`553,6 Go`) libres sur `C:` | Export des 4 jalons `"FIBC"` v1 (`13,97 Go`) faisable en `~8–13 s` (**ESTIMÉ**) ; parcours exact intégral `0..N` déjà borné par le débit E/S dès `100k` (`436,7 Mo`), pèse `43,41 Go` (`~26 s`) à `1M`, puis sature la capacité libre de `C:` (`553,6 Go`) dès **`N ≈ 3,57M`** (`4,34 To` à `10M`, `43,39 Po` à `1B`, `433,90 Eo` à `100B`) → streaming `O(1)`/`sci`/`mod` indispensable |

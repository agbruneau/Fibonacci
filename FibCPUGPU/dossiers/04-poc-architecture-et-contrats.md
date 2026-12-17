# Dossier 04 — PoC socle CPU, politique RAM adaptative et contrats d'intégration (`GM-SYS-01`–`GM-SYS-12`)

> **Projet `FibCPUGPU`** · Auteur : `bench-infra` · Régime : **100 % local (`0 CU`, zéro Google Colab)** · Tous les autres dossiers du monorepo audités en lecture seule.
>
> **Étiquetage épistémique strict** : `[MESURÉ]` (relevé hôte/monorepo existant), `[MESURÉ PoC]` (mesure directe des prototypes PoC-1/PoC-2 exécutés sur cet hôte puis nettoyés), `[VÉRIFIÉ]` (audit du code source ou parité bit-à-bit), `[PROJETÉ]` (extrapolation analytique ancrée sur `[MESURÉ PoC]`).

---

## 1. Registre exécutif des décisions `/grill-me` tranchées (`GM-SYS-01`–`GM-SYS-12`)

Aucune branche technique ne reste ouverte : chaque décision ci-dessous est définitive et verrouillée dans [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md).

| ID | Sujet | Décision normative tranchée | Fondement |
|---|---|---|---|
| **`GM-SYS-01`** | Langage natif CPU & hôte Garner | **Socle C++20 unifié (`g++ 13.3+` / `nvcc 13.0`, `-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread`)** produisant `fibcpugpu-cpu(.exe)` et `fibcpugpu-cuda` à partir des mêmes en-têtes `engines/common/*.hpp`. **Rust définitivement écarté.** | PoC-1 ABBA 24T (§2) |
| **`GM-SYS-02`** | Politique RAM `31 Gio` WSL2 vs `52 Gio` | **Politique adaptative 3 paliers sur `MemAvailable`** : `>= 33 Gio` → **Mode RAM plein** (`28,8 Gio`, `+0,00 s`) ; `[23, 33) Gio` → **Mode Éviction `O_DIRECT`** (`c` + `S_a`, pré-alloué `posix_fallocate`, pic **`20,72 Gio`**, `+0,0 Mio` page cache, **`+2,31 s`** base pré-PoC-3 / **`+2,41 s`** post-PoC-3 à `100B`) ; `< 23 Gio` → rejet pré-vol `exit 4`. Zéro `.wslconfig` requis pour réussir `100B`. | PoC-2 CUDA+NVMe (§3) |
| **`GM-SYS-03`** | Topologie Windows / WSL2 & `0 CU` | Orchestrateur Go `build/fibcpugpu(.exe)` autonome : exécute `fibcpugpu-cpu(.exe)` en local, et relaie `--engine cuda\|auto` via `wsl.exe -e` direct (zéro shell) sous Windows. **Défaut `--target local` `0 CU` absolu (`J0`–`J4` 100 % local, opt-in Colab CPU différé en `J5`).** | Audit `tests/` & `cockpit/` (§4.1) |
| **`GM-SYS-04`** | Grammaire CLI & suffixes `K`/`M`/`B` | Analyse manuelle déterministe, **8 sous-commandes** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`), entiers stricts `^[0-9]+([KMB])?$` (majuscules uniquement), matrice d'exclusions mutuelles normative. | Audit `FibGPU` (§4.2) |
| **`GM-SYS-05`** | Schémas `--json` (`schema_version = 1`) | Enveloppe canonique `schema_version = 1` sans champs Colab, `snake_case`, temps `compute_ms`/`verify_ms`/`wall_ms`, `memory_mode` (`"ram"\|"spill-odirect"`), schémas fermés pour les 8 sous-commandes. | Audit `FibGPU` & `cockpit` (§4.3) |
| **`GM-SYS-06`** | Codes de sortie & `stderr` normalisé | Codes **`{0, 2, 3, 4, 5}`** identiques à `FibGPU` ; `stderr` mono-ligne `fibcpugpu: ...` exposant `max_supported_n=`, `requested_bytes=`, `free_bytes=`, `mem_available_bytes=` pour `exitnorm.go`. | Audit `exitnorm.go` (§4.4) |
| **`GM-SYS-07`** | `stderr` fermé (`2>&-`) & `EPIPE` | Écritures `stderr` tolérantes à `fd 2` fermé (jamais d'échec sur `2>&-`) ; `EPIPE` sur flux `stdout` ferme proprement le worker, nettoie les `.tmp`/`spill` et retourne **`exit 4`** (zéro troncature silencieuse `exit 0`). | Audit `check.sh` & `render.go` (§4.5) |
| **`GM-SYS-08`** | Sécurité `SEC-EXEC`/`SEC-FS`/`SEC-CU` & `AGENTS.md` | Zéro invocation shell (AST `SEC-EXEC-01`), renommage atomique post-`PROOF` + rejet `G:`/FAT32 (`SEC-FS`), zéro symbole Colab (AST `SEC-CU-01`), zéro base 10 (`NoBase10Residuals`), UI future strictement `AGENTS.md`. | Audit `invariants_test.go` (§4.6) |
| **`GM-SYS-09`** | DAG Go `0-dep` (`internal/arch_test.go`) | Module `github.com/agbruneau/Fibonacci/FibCPUGPU` (`go 1.26`, `0` `require`, `0` `go.sum`) verrouillé en bijection exacte : **`10` paquets, `11` arêtes, `4` feuilles pures métier, `0` cycle**. | Audit `FibGPU/arch_test.go` (§4.7) |
| **`GM-SYS-10`** | Portes qualité & scripts PS 5.1 / POSIX | `Makefile`, `scripts/tools.env` (`golangci-lint v2.15.0`, `govulncheck v1.7.0`), `scripts/check.ps1` (ASCII 7 bits pur LF PS 5.1), `scripts/check.sh` (`-race`, `>= 90,0 %`, `2>&-`), `11` invariants mécanisés. | Audit `FibGPU/scripts/` (§4.8) |
| **`GM-SYS-11`** | Intégration `tests/` & palier `ultra` | Ajout des cibles `fibcpugpu:cpu` (`10B`) et `fibcpugpu:cuda` (`100B`) + 4e palier opt-in `FIB_TEST_TIER=ultra` (`50B`, `100B` certifiés `< 2 Ko` + `stream` `1B` CPU ≡ GPU), 100 % rétrocompatible `standard`/`high`/`extreme`. | Audit `tests/runner/` (§4.9) |
| **`GM-SYS-12`** | Intégration `cockpit/` (`0 CU`) | Nouvel adaptateur boîte noire `cockpit/internal/adapters/fibcpugpu/`, constante `ModuleFibCPUGPU = "fibcpugpu"` dans `exitnorm.go`, zéro import `FibCPUGPU/internal/`, onglet `Experts → FibCPUGPU` conforme Black Dark Blueprint. | Audit `cockpit/` (§4.10) |

---

## 2. PoC-1 — Arbitrage définitif C++20 vs Rust (`GM-SYS-01`)

### 2.1 Protocole expérimental et validation bit-à-bit `[VÉRIFIÉ]`

Le même noyau complet a été implémenté en C++20 (`g++ 13.3.0 -std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread`) et en Rust (`rustc 1.98.0 -C opt-level=3 -C target-cpu=haswell`, `std::thread::scope`, `std::arch::x86_64::_addcarry_u64` ; note : Windows natif dispose de `rustc 1.99.1`, l'arbitrage s'exécute dans WSL2 sur le même noyau Linux pour une comparaison strictement équitable). Protocole **ABBA séquentiel isolé** (`A1 C++ → B1 Rust → B2 Rust → A2 C++`) dans `/tmp/fibcpugpu_poc_infra_lang` sur les **24 cœurs (`8P+16E`)**, sans contention inter-processus :

1. **Garner 192 bits + propagation de retenues 2 passes** sur le triplet vérifié (`02-algorithmes-exacts-100b.md` §3.4.1) : $p_1 = \texttt{0xffffffff00000001}$, $p_2 = \texttt{0xffffff0000000001}$, $p_3 = \texttt{0xffffff0f00000001}$, `P1_INV_P2 = 0xfffffefffefeff01`, `P12_INV_P3 = 0x0fedcb9a99abcde0`. Écriture *in-place* sur `r1` (`N = 16 777 216` limbes = `128 Mio`/résidu, `512 Mio` trafic DDR5 4×, médiane de 7 passes après warmup).
2. **`L1-Tiled Limb-Stripe` (`S = 1024`, `K = 256`)** en pipeline wavefront exact sur 24 threads (`6 144` termes sur `L = 10 847 530` limbes $\approx F(1\text{B})$, médiane de 5 passes).
3. **Latence de synchronisation 24 threads (`8P+16E`)** : barrière atomique `SpinBarrier` (`10 000` itérations) vs barrière standard OS (`pthread_barrier_t` vs `std::sync::Barrier`, `3 000` itérations).

**Parité bit-à-bit vérifiée `[VÉRIFIÉ]`** :
- Validation unitaire Garner 192 bits : `4 096 / 4 096` exacts (incluant pire cas `0xffffffffffffffff`) dans les deux langages ; checksum `128 Mio` identique : `0x3c49c9ac5c71c208`.
- Validation unitaire `L1-Tiled` 24T (`6 144` pas sur `4 096` limbes) : bit-à-bit identique à l'addition séquentielle de Fibonacci ; checksum `1B` identique : `0x71d33b7b86493bc5`.

### 2.2 Résultats comparatifs mesurés (ABBA 24 threads) `[MESURÉ PoC]`

| Métrique (24 threads `8P+16E`, WSL2) | C++20 `A1` / `A2` (moyenne) | Rust `B1` / `B2` (moyenne) | Écart relatif |
|---|---:|---:|---|
| **Garner 192b + retenues 2 passes (`128 Mio`/rés.)** | `14,46` / `15,45 ms` (**`14,96 ms`**) | `13,16` / `15,25 ms` (**`14,21 ms`**) | Parité dans le bruit thermique (`~5,0 %`) |
| — Débit trafic 4× (`512 Mio`/passe) | `37,12` / `34,74 Go/s` (**`35,93 Go/s`**) | `40,80` / `35,20 Go/s` (**`38,00 Go/s`**) | `1,12` vs `1,19 Glimbs/s` |
| — Projection 1 passe `100B` (`1,085G` limbes) `[PROJETÉ]` | **`0,97 s`** (`0,94`–`1,00 s`) | **`0,92 s`** (`0,85`–`0,99 s`) | Écart `< 0,05 s` (100 % masqué par `~2,7 s` GPU+PCIe) |
| **`L1-Tiled` (`S=1024, K=256`, `F(1B)`, wavefront 24T)** | `3 346` / `3 140 t/s` (**`3 243 t/s`**) | `3 107` / `3 043 t/s` (**`3 075 t/s`**) | **C++20 `+5,5 %`** (`844,4` vs `800,5 Go/s` L1d) |
| **Sync 24T — `SpinBarrier` atomique** | `6,22` / `12,92 µs` (**`9,57 µs`**) | `22,98` / `8,20 µs` (**`15,59 µs`**) | Avantage C++20 (`1,6×`) |
| **Sync 24T — Barrière OS (`pthread` vs `std::sync`)** | `67,37` / `59,17 µs` (**`63,27 µs`**) | `255,55` / `255,49 µs` (**`255,52 µs`**) | **C++20 `4,04×` plus rapide** (`std::sync::Barrier` utilise `Mutex`+`Condvar`) |
| **Temps de compilation / taille binaire** | `1 082 ms` / **`37,6 Ko`** | `614 ms` / **`4,61 Mo`** | C++20 `122,5×` plus compact |
| **Partage d'en-têtes avec `fibcpugpu-cuda` (`nvcc 13.0`)** | **100 % natif** (`engines/common/*.hpp`, `0` FFI) | **0 % natif** (FFI C ABI + `cbindgen` ou duplication) | Décisif |
| **Sécurité mémoire & ergonomie tranches in-place** | Direct (`__restrict__`, `_addcarry_u64`) | Exige `unsafe` (`SendPtr`, `get_unchecked`, `copy_nonoverlapping`) | Avantage sécurité Rust annulé sur ce noyau |
| **Portabilité Windows + WSL2 (`0` dépendance externe)** | `g++ 13.3` WSL2 + MinGW-w64 Windows (`Makefile` unique) | `rustc 1.98` WSL2 + `1.99.1` Windows (2e toolchain) | C++20 évite une 3e chaîne dans `FibCPUGPU/` |

*(Note micro-architecturale `[MESURÉ PoC]` : en pipeline wavefront 1 thread/vague, le cœur le plus lent — un E-core — cadence l'ensemble des 24 vagues à `3 243 t/s` ; le découpage par blocs indépendants avec équilibrage dynamique de `03-listes-contigues-et-streaming.md` atteint `4 036 t/s` (`1 051 Go/s`) en exploitant la somme des 8P+16E. Le moteur `fibcpugpu-cpu` retiendra donc le découpage dynamique par blocs pondérés P/E plutôt qu'un wavefront rigide à 1 vague/cœur.)*

### 2.3 Verdict définitif (`GM-SYS-01`)

**Décision irrévocable : le socle natif de `FibCPUGPU` est 100 % C++20 (`-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread`)**, compilé en deux binaires sans dépendance externe (hors `libzstd` optionnel) partageant exactement les mêmes en-têtes `engines/common/*.hpp` (`primes_3p64.hpp`, `garner_192.hpp`, `carry_2pass.hpp`, `l1_tiled.hpp`, `fibc_io.hpp`, `sci_stream.hpp`, `protocol_jsonl.hpp`) :
- **`build/fibcpugpu-cpu(.exe)`** : compilé par `g++` seul (Linux/WSL2 et Windows MinGW-w64), couvrant `calc`/`list`/`range`/`stride`/`stream` sur CPU 24 cœurs (`AVX2`/`BMI2`/`ADX`/`SHA-NI`, zéro CUDA) ;
- **`build/fibcpugpu-cuda`** : compilé par `nvcc 13.0` + `g++ 13.3` (Linux/WSL2, fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`, `--cudart static`), combinant NTT 3×64 bits GPU + étage hôte Garner 192 bits + *Matrix Leapfrog* GPU + éviction `O_DIRECT`.

Rust est **écarté** pour `FibCPUGPU/` : la parité de performance sur Garner (`~5 %`, entièrement masquée par le GPU) et l'avantage C++20 sur `L1-Tiled` (`+5,5 %`) et la synchronisation (`4,0×` sur barrière OS) ne paient ni le coût de frontière FFI avec `nvcc`, ni le maintien d'une troisième chaîne de build, ni la duplication de toutes les constantes arithmétiques 192 bits.

---

## 3. PoC-2 — Politique mémoire adaptative `31 Gio` vs `52 Gio` (`GM-SYS-02`)

### 3.1 Preuve expérimentale `O_DIRECT` sous charge CUDA + CPU 16T `[MESURÉ PoC]`

Le prototype `/tmp/fibcpugpu_poc_infra_ram/poc_ram.cu` (compilé `nvcc -O3 -arch=sm_120 -std=c++20`, exécuté sur WSL2 `ext4.vhdx` sur `SK hynix` NVMe `C:` puis nettoyé) a mesuré l'éviction asynchrone de **`1,00 Gio`** (`1 073 741 824` o, blocs alignés `64 Mio`, `posix_memalign(4096)`), relevé `/proc/meminfo` (`Cached`, `MemAvailable`), vérifié l'intégrité bit-à-bit complète (`memcmp` + checksum) et mesuré l'interférence réelle avec **`4,00 Gio` de DMA CUDA PCIe (`8× H2D + 8× D2H` de `256 Mio`) + 16 kernels `sm_120` + 16 threads CPU actifs** :

| Scénario mesuré (`1,00 Gio` = `1 073,7 Mo`, blocs `64 Mio`) | Temps mur | Débit NVMe | Impact GPU+CPU | `Δ Cached` (`/proc/meminfo`) | Intégrité |
|---|---:|---:|---:|---:|---|
| **Écriture bufferisée (`pwrite` + `fdatasync`)** *(témoin)* | `0,617 s` (`0,387 s` write) | `1,74 Go/s` (`2,78 Go/s` cache) | — | **`+1 024,2 Mio`** *(dangereux sous `31 Gio`)* | — |
| **Écriture `O_DIRECT` + `fdatasync` seule** *(fichier neuf)* | `0,317 s` | **`3,39 Go/s`** (`3,16 Gio/s`) | — | **`+0,0 Mio`** | `PASS` |
| **Lecture `O_DIRECT` seule** | `0,181 s` | **`5,92 Go/s`** (`5,51 Gio/s`) | — | **`+0,0 Mio`** | `PASS` |
| **GPU DMA (`4 Gio`) + 16 kernels + 16T CPU seuls** *(témoin)* | `0,154 s` | — | `0,0 %` | — | — |
| **Concurrent : `O_DIRECT` write `1 Gio` $\parallel$ GPU + 16T CPU** *(pré-alloué)* | `0,205 s` (`io=0,205 s`) | **`5,24 Go/s`** (`4,88 Gio/s`) | **`+4,4 %`** (`0,161 s`) | **`+0,0 Mio`** | `PASS` |
| **Concurrent : `O_DIRECT` read `1 Gio` $\parallel$ GPU + 16T CPU** | `0,196 s` (`io=0,196 s`) | **`5,49 Go/s`** (`5,11 Gio/s`) | **`+0,5 %`** (`0,155 s`) | **`+0,0 Mio`** | `PASS` |

**Enseignements clés vérifiés `[MESURÉ PoC]`** :
1. **Zéro gonflement du page cache** : `O_DIRECT` affiche `Δ Cached = +0,0 Mio` en écriture comme en lecture (contre `+1 024,2 Mio` en bufferisé), garantissant que l'éviction de `12,12 Gio` sur NVMe ne vole **aucun Mio** de `MemAvailable` sous WSL2 `31,03 Gio`.
2. **Quasi-indépendance PCIe GPU vs NVMe** : la lecture `O_DIRECT` à `5,49 Go/s` ne ralentit le pipeline GPU+CPU que de **`+0,5 %`**, et l'écriture à `5,24 Go/s` de **`+4,4 %`** (les contrôleurs PCIe 4.0 ×4 NVMe et PCIe 5.0 ×8 GPU disposent de voies indépendantes).
3. **Effet de pré-allocation VHDX** : sur un fichier neuf dans `ext4.vhdx`, l'allocation des blocs plafonne l'écriture à `3,39 Go/s` (et `1,68 Go/s` en petits blocs `4 Mio`, dossier `01`) ; sur fichier pré-alloué (`posix_fallocate`) en blocs `64 Mio`, le débit atteint **`5,24 Go/s`**. Nos projections ci-dessous retiennent la valeur **prudente `3,39 Go/s`** (en encadrant par `5,24 Go/s` pré-alloué et `1,68 Go/s` pire cas).

### 3.2 Chronogramme exact à `F(100B)` (`pic 20,72 Gio`) et politique adaptative 3 paliers (`GM-SYS-02`)

Au pas critique `50B → 100B` (`a` = `c` = `4,041 Gio`, `S_a` = `S_c` = `R_1` = `R_2` = `8,082 Gio`), le tableau ci-dessous détaille le recouvrement sur la base pré-PoC-3 du dossier `02` (`C(i)` à `8,22 s`, soit `~1,37 s`/premier ; recalibrage post-PoC-3 sur `C(ii-b)` explicité immédiatement après) :

| Étape du pas `50B → 100B` en **Mode Éviction `O_DIRECT`** | Tampons résidents en RAM hôte | Pic RAM exact | Activité NVMe `O_DIRECT` | Surcoût exposé `[PROJETÉ]` |
|---|---|---:|---|---:|
| **1. `p_1(a²)`** (`~1,37 s` GPU+PCIe) | `a` (`4,041`) + `c` (`4,041`) + `R_1` (`8,082`) + ring (`0,520`) | `16,68 Gio` | Éviction `c` (`4,339 Go` → `1,28 s` @`3,39 Go/s`), puis `free(c)` avant `p_2` | **`+0,00 s`** *(100 % recouvert)* |
| **2. `p_2(a²)`** (`~1,37 s`) | `a` (`4,041`) + `R_1` (`8,082`) + `R_2` (`8,082`) + ring (`0,520`) | **`20,72 Gio`** | Aucune | `+0,00 s` |
| **3. `p_3(a²)`** (`~1,37 s`) | `free(a)` post-H2D → `R_1` (`8,082`) + `R_2` (`8,082`) + ring (`0,520`) | `16,68 Gio` | Garner streame `S_a` (`8,678 Go` → `2,56 s` @`3,39 Go/s`) sur NVMe, puis `free(R_1, R_2)` | **`+1,19 s`** *(`+0,29 s` @`5,24`)* |
| **4. Rechargement `c`** | `c` (`4,041`) + ring (`0,520`) | `4,56 Gio` | Lecture `c` (`4,339 Go` @`5,49 Go/s` → `0,79 s`) | **`+0,79 s`** |
| **5. `p_1(c²)`, `p_2(c²)`** (`~2,74 s`) | `c` (`4,041`) + `R_1` (`8,082`) + `R_2` (`8,082`) + ring (`0,520`) | **`20,72 Gio`** | Aucune | `+0,00 s` |
| **6. `p_3(c²)` + fusion Takahashi** (`~1,37 s`) | `free(c)` post-H2D → `R_1` (`F(n-1)`) + `R_2` (`F(n)`) + anneau `S_a` (`0,25`) + ring (`0,52`) | `16,93 Gio` | Lecture `S_a` (`8,678 Go` @`5,49 Go/s` → `1,58 s`) fusionnée avec `S_c` + `SHA-NI` | **`+0,21 s`** |
| **7. Contention PCIe/DDR5 mesurée** | `+4,4 %` en écriture (`2,65 s` recouverts), `+0,5 %` en lecture (`1,37 s` recouverts) | — | — | **`+0,12 s`** |
| **Bilan Mode Éviction (`O_DIRECT`)** | **Pic absolu `20,72 Gio`** (`8,7 Gio` libres sous WSL2 `29,4 Gio` `MemAvailable`) | **`20,72 Gio`** | `12,123 Gio` (`13,02 Go`) écrits + relus, `0` page cache, `unlink` dès fin | **`+2,31 s`** *(fourchette `+1,4 s` @`5,24 Go/s` à `+6,1 s` @`1,68 Go/s`)* |

**Règle normative d'aiguillage automatique (`GM-SYS-02`)** :
1. **`MemAvailable >= 33 Gio`** *(ex. `.wslconfig memory=52GB` ou Windows natif `63,4 Gio`)* → **`memory_mode = "ram"`** : pic **`28,80 Gio`**, `0` spill NVMe ; base pré-PoC-3 (`02`, `C(i)`) : `50B→100B` en **`8,22 s`**, DAG `1B..100B` en **`14,05 s`** `[PROJETÉ]` ; après recalibrage PoC-3 (`05`, `C(ii-b)`) : `50B→100B` en **`5,09 s`**, DAG `1B..100B` en **`8,53 s`** `[PROJETÉ]`.
2. **`23 Gio <= MemAvailable < 33 Gio`** *(ex. WSL2 par défaut `31,03 Gio`, `MemAvailable ~29,4 Gio`)* → **`memory_mode = "spill-odirect"`** : pré-vérification de `>= 16 Gio` libres sur le répertoire de spill (`--spill-dir`, défaut `$TMPDIR` ou `/tmp`, **rejet `exit 4` si FAT32 ou chemin `/mnt/g` / `G:`**), pré-allocation systématique du fichier spill via `posix_fallocate` (`5,24 Go/s`), pic **`20,72 Gio`**, **zéro échec OOM et zéro `.wslconfig` requis** :
   - *Base pré-PoC-3 (`02`, `C(i)` `1,37 s`/premier)* : surcoût **`+2,31 s`** (`3,39 Go/s`) → `50B→100B` en **`~10,53 s`**, DAG `1B..100B` en **`~16,36 s`** `[PROJETÉ]`.
   - *Recalibrage post-PoC-3 (`05`, `C(ii-b)` `5,09 s` soit `~0,85 s`/premier)* : surcoût **`+2,41 s`** sur fichier pré-alloué `posix_fallocate` (`5,24 Go/s` écriture / `5,49 Go/s` lecture : `0,00 + 0,81 + 0,79 + 0,73 + 0,08`) → `50B→100B` en **`7,50 s`**, DAG `1B..100B` en **`10,94 s`** `[PROJETÉ]` (ou **`+3,74 s`** sur fichier neuf à `3,39 Go/s` → `8,83 s` `50B→100B` et `12,27 s` DAG).
3. **`MemAvailable < 23 Gio`** *(ou `< 1,15 × peak_needed(N)` pour `N < 100B`)* → **refus pré-vol `exit 4`** (0 allocation) émettant `fibcpugpu: insufficient host RAM (mem_available_bytes=<A>, required_bytes=<R>, hint="set memory=52GB in %USERPROFILE%\\.wslconfig")`.
4. Drapeau optionnel `--spill <auto|off|on>` (défaut `auto`) : `--spill off` impose le mode RAM pur (`exit 4` si `MemAvailable < 33 Gio` à `100B`) ; `--spill on` force `spill-odirect` (utile en test de conformité).

---

## 4. Contrats d'intégration normatifs dans le monorepo (`GM-SYS-03`–`GM-SYS-12`)

### 4.1 Topologie d'exécution locale et garantie `0 CU` (`GM-SYS-03`)

- **Binaires produits** : `build/fibcpugpu` (Linux/WSL2), `build/fibcpugpu.exe` (Windows natif), `build/fibcpugpu-cpu` / `build/fibcpugpu-cpu.exe` (C++20 pur), `build/fibcpugpu-cuda` (C++20 + CUDA 13.0 `sm_120`, WSL2/Linux).
- **Résolution de `--engine <auto|cuda|cpu>`** :
  - `auto` : choisit `cuda` si `fibcpugpu-cuda` est exécutable et un GPU CUDA est détecté (avec `N >= 10^7` ou en `stream`), sinon `cpu` (`fibcpugpu-cpu` pour `N < 10^7` où le surcoût de démarrage CUDA `~80 ms` ne se paie pas).
  - Sous Windows natif, `build/fibcpugpu.exe --engine cuda|auto` relaie les arguments directement à `wsl.exe -e <wsl_path_to_fibcpugpu> ...` via `exec.CommandContext` (zéro `bash -c`, conforme `SEC-EXEC-01`), ou exécute `build/fibcpugpu-cpu.exe` nativement si `--engine cpu` ou si WSL2/CUDA est absent.
- **`0 CU` absolu par défaut (`J0`–`J4` 100 % local)** : sur les jalons `J0`–`J4`, aucun drapeau `--target`, aucune sous-commande `colab`, aucun paquet `internal/colab` — tout essai `--target colab` est rejeté statiquement en **`exit 2`**. L'extension opt-in Google Colab (`--target colab|hybrid`, jalon `J5` dans [`07-poc-colab-cpu-et-coexecution.md`](07-poc-colab-cpu-et-coexecution.md), [`09-colab-gpu-et-orchestration-4-piliers.md`](09-colab-gpu-et-orchestration-4-piliers.md) et [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md)) ajoute une feuille isolée `internal/colab` sans jamais altérer le défaut `--target local` (`0 CU`, `SEC-CU-01`).

### 4.2 Grammaire CLI exacte de `fibcpugpu` (`GM-SYS-04`)

Analyse manuelle stricte (zéro `flag` stdlib, alignée sur `FibGPU`) :
- **Pré-règles prioritaires** : premier argument `--help`/`-h` → usage racine sur `stdout` (`exit 0`) ; sous-commande valide suivie de `--help`/`-h` avant `--` → usage de la sous-commande (`exit 0`) ; `--version`/`-V` seul (arité exacte `1`) → `fibcpugpu <version> (<commit>)\n` (`exit 0`). Tout premier argument inconnu suivi de `--help` → **`exit 2`**.
- **Validation stricte de `N` et suffixes `K`/`M`/`B`** : chaque indice doit correspondre octet par octet à **`^[0-9]+([KMB])?$`** (majuscules strictes : `K = 10^3`, `M = 10^6`, `B = 10^9`, vérifié sans débordement `uint64` ; zéros de tête permis). Sont rejetés en **`exit 2`** : `""`, `1b`, `1k`, `1m`, `1.5B`, `+5`, `-1`, `1_000`, `1,000`, `0x10`, `1e9`, espaces, chiffres non ASCII, `> 18446744073709551615`. Les plages `A..B` exigent `A <= B` ; les listes `n1,n2,...` interdisent les éléments vides (`1,,2`, `,1`, `1,`).

```text
usage: fibcpugpu calc [OPTIONS] N
       fibcpugpu list [OPTIONS] <n1,n2,... | --stdin>
       fibcpugpu range [OPTIONS] A..B
       fibcpugpu stride [OPTIONS] A..B --step DELTA
       fibcpugpu stream [OPTIONS] A..B
       fibcpugpu verify [OPTIONS] <file.fibc|.fibc.zst|.fibs|.fibm>
       fibcpugpu bench [OPTIONS] N [N...]
       fibcpugpu doctor [OPTIONS]
       fibcpugpu --help | -h
       fibcpugpu --version | -V
```

**Options et exclusions mutuelles normatives (rejet statique `exit 2` avant tout calcul)** :

| Sous-commande | Options normatives & défauts | Exclusions mutuelles strictes (`exit 2`) |
|---|---|---|
| **`calc`** | `--engine <auto\|cuda\|cpu>` (`auto`), `--threads N` (`0`), `--format <none\|bin\|sci>` (`none`), `--precision P` (`1..34`, `7`), `-o`/`--output PATH`, `--zstd`, `--spill <auto\|off\|on>` (`auto`), `--spill-dir DIR`, `--no-fibcpu`, `--timeout DUR` (`15m`), `--json`, `-q`/`--quiet` | `--json` interdit avec `--format bin\|sci` sans `-o` ; `--zstd` exige `--format bin` ou `-o` ; `--precision` interdit avec `--format bin` sans `--json` ; `--spill-dir` interdit avec `--spill off` ; arité `!= 1` |
| **`list`** | Mêmes options moteur/sortie/spill/timeout + `--stdin` (1 indice/ligne) + `--preserve-order` (`true` défaut) | Positionnel `n1,n2,...` mutuellement exclusif avec `--stdin` ; `--json` interdit avec `--format bin\|sci` sans `-o` ; `--zstd` exige `-o` ou `--format bin` |
| **`range`** | Mêmes options + `--tile-s N` (`1024`), `--tile-k N` (`256`), `--format <none\|bin\|sci>` (`none`), `--force-large` (lève uniquement l'avertissement `> 10 Go`, jamais la garde disque physique) | `A > B` → `exit 2` ; `--json` interdit avec `--format bin\|sci` sans `-o` ; `--tile-s` non multiple de 64 ou `< 64` → `exit 2` ; `--tile-k` impair ou `< 2` → `exit 2` |
| **`stride`** | Mêmes options que `range` + **`--step DELTA`** (obligatoire, `DELTA >= 1`, accepte `K/M/B`) | Absence de `--step` ou `DELTA == 0` → `exit 2` ; mêmes exclusions `--json`/`--zstd` |
| **`stream`** | `--engine <auto\|cuda\|cpu>` (`auto`), `--threads N` (`0`), `--format <digest\|sci\|sci-bin\|mod>` (`digest`), `--precision P` (`1..34`, `7`), `--modulus <2^64\|10^9+7\|2^61-1\|crt2x32\|P>` (`2^64`), `-o`/`--output PATH`, `--zstd`, `--timeout DUR` (`30m`), `--json`, `-q` | `--modulus` interdit si `--format != mod` et `--format != digest` ; `--precision` interdit si `--format == mod` ; `--json` interdit si `--format sci\|sci-bin\|mod` sans `-o` ; **`--zstd` interdit si `--format` ∈ `{digest, sci-bin, mod}`** (autorisé uniquement sur `--format sci` texte, cf. `06` `GM-STREAM-10`) |
| **`verify`** | `--parity` (recoupement SHA-256 `FibCPU`, `N <= 10^8`), `--precision P` (`7`), `--fibcpu-bin PATH`, `--no-fibcpu`, `--json`, `-q` | `--parity` mutuellement exclusif avec `--no-fibcpu` ; `--parity` interdit sur `.fibs`/`.fibm` ; arité `!= 1` |
| **`bench`** | `--engine`, `--threads`, `--spill`, `--warmup N` (`1`), `--runs N` (`5`), `--out PATH`, `--timeout DUR`, `--json`, `-q` | `-o`/`--output`, `--zstd`, `--format` interdits ; `--runs < 1` ou `--warmup < 0` → `exit 2` ; arité `< 1` |
| **`doctor`** | `--json`, `-q` | Aucun argument positionnel autorisé (`exit 2`) |

### 4.3 Schémas `--json` canoniques (`schema_version = 1`, `GM-SYS-05`)

Toute sortie `--json` est un unique objet JSON UTF-8 sans BOM terminé par `\n` (`SetEscapeHTML(false)`), strictement `schema_version = 1`, sans champ Colab sous `--target local` (exemples alignés sur les mesures recalibrées PoC-2..PoC-6 et [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md)).

- **`calc` (`--json`)** :
```json
{"schema_version":1,"command":"calc","n":100000000000,"engine":"cuda-3p64","memory_mode":"ram","bitlen":69424191362,"num_limbs":1084752991,"sha256":"...","sci":"4.450291e+20898764024","verified":true,"challenge_primes_count":8,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"fibcpu_cross_check":null,"output_path":"","compute_ms":8380.0,"verify_ms":142.4,"wall_ms":10250.0}
```
- **`list` (`--json`)** :
```json
{"schema_version":1,"command":"list","engine":"cuda-3p64","memory_mode":"spill-odirect","format":"bin","count":4,"dag_nodes":29,"dag_savings_pct":35.83,"items":[{"n":1000000000,"bitlen":694241913,"num_limbs":10847530,"sha256":"...","sci":"7.952318e+208987639","verified":true}],"total_bytes":13971618624,"output_path":"milestones.fibc","compute_ms":10940.0,"verify_ms":221.5,"wall_ms":15300.0}
```
- **`range` / `stride` (`--json`)** :
```json
{"schema_version":1,"command":"range","engine":"cpu-l1tiled","memory_mode":"ram","start":100000000,"end":100000200,"step":1,"format":"none","count":201,"last_bitlen":69424330,"last_sci":"2.971946e+20898805","total_bits":13954276286,"output_path":"","compute_ms":42.1,"wall_ms":49.3}
```
- **`stream` (`--json`)** :
```json
{"schema_version":1,"command":"stream","engine":"cuda-stream","start":0,"end":100000000,"format":"digest","modulus":"2^64","precision":null,"count":100000001,"digest":{"xor64":"5e63c8710f048701","sum64":"ac5626fcced45757","indexed_mix_xor64":"bcd2c465d15cc36b"},"fallback_bf512_count":0,"output_path":"","compute_ms":0.42,"wall_ms":84.6}
```
- **`verify` (`--json`)** :
```json
{"schema_version":1,"command":"verify","file":"milestones.fibc","format":"FIBC-v1","frame_count":4,"verified":true,"challenge_primes_count":8,"fibcpu_cross_check":null,"parity_ok":null,"items":[{"n":1000000000,"bitlen":694241913,"sha256":"...","sci":"7.952318e+208987639"}],"verify_ms":168.5}
```
- **`bench` (`--json`)** :
```json
{"schema_version":1,"command":"bench","engine":"cuda-3p64","memory_mode":"ram","warmup":1,"runs":5,"results":[{"n":1000000000,"verified":true,"compute_ms":{"min":40.2,"median":41.5,"p95":43.1,"max":43.5},"wall_ms":{"min":118.0,"median":122.4,"p95":127.0,"max":128.2}}]}
```
- **`doctor` (`--json`)** :
```json
{"schema_version":1,"command":"doctor","ok":true,"host":{"os":"linux","cpu_cores":24,"mem_total_bytes":33322635264,"mem_available_bytes":31600054272,"gpu_name":"NVIDIA GeForce RTX 5080 Laptop GPU","vram_free_bytes":15775825920,"nvme_free_bytes":553600000000,"memory_mode_100b":"spill-odirect","wslconfig_recommended":true},"checks":[{"id":"worker_cpu","ok":true,"detail":"build/fibcpugpu-cpu"},{"id":"worker_cuda","ok":true,"detail":"build/fibcpugpu-cuda (sm_120)"},{"id":"ram_100b","ok":true,"detail":"29.43 GiB avail -> spill-odirect (peak 20.72 GiB)"},{"id":"spill_dir","ok":true,"detail":"/tmp (ext4, non-FAT32)"},{"id":"zero_cu","ok":true,"detail":"local only (0 CU)"}]}
```

### 4.4 Codes de sortie harmonisés `{0, 2, 3, 4, 5}` et contrat `stderr` (`GM-SYS-06`)

| Code | Signification normative | Jetons structurés `stderr` (`fibcpugpu: ...`) | Mapping `cockpit/internal/adapters/exitnorm.go` |
|---:|---|---|---|
| **`0`** | Succès (`calc`/`list`/`range`/`stride`/`stream`/`verify`/`bench`/`doctor`) | Vide (sauf progrès si non `-q`) | OK |
| **`2`** | Erreur d'usage, syntaxe `N`/`K/M/B`, drapeaux mutuellement exclusifs, fichier absent sur `verify` | `fibcpugpu: invalid ...` (`stdout` strictement vide) | `ERR_USAGE` |
| **`3`** | Échec d'exactitude ou d'intégrité (`SHA-256`, `CHALLENGE`, `Cassini`, `step_check_ok` [`DOUBLE`/`DOUBLE_ADD1`/`TRIPLE`/`QUINTUPLE`/`ADD_DELTA`], `tail_zero_ok=false`, trame `"FIBC"`/`"FIBS"`/`"FIBM"` corrompue, `--parity`) | `fibcpugpu: verification failed: ...` | `ERR_VERIFY_FAILED` |
| **`4`** | Garde pré-vol ou infrastructure (worker absent, VRAM, RAM `< 23 Gio`, mur $\Theta(N^2)$ / espace disque, rejet `G:`/FAT32, `EPIPE`, E/S disque) | `max_supported_n=<N>`, `requested_bytes=<R> free_bytes=<F>`, `mem_available_bytes=<A> required_bytes=<R>`, `disk_required_bytes=<D> disk_free_bytes=<F>` | `ERR_PREFLIGHT_VRAM`, `ERR_PREFLIGHT_RAM`, `ERR_BINARY_MISSING`, `ERR_RUNTIME_IO` |
| **`5`** | Dépassement `--timeout` ou signal `SIGINT`/`SIGTERM` | `fibcpugpu: canceled` ou `fibcpugpu: timeout exceeded` | `ERR_CANCELED`, `ERR_TIMEOUT` |

### 4.5 Gestion de `stderr` fermé (`2>&-`) et `stdout` rompu (`EPIPE`, `GM-SYS-07`)

- **`stderr` fermé (`2>&-`)** : `RenderError`, `RenderWarning` et `RenderProgress` ignorent l'erreur d'écriture (`_, _ = fmt.Fprintf(errOut, ...)`), et `scripts/check.sh` exécute obligatoirement la sonde `./build/fibcpugpu --version 2>&-` (vérifiant `stdout` non vide, LF sans CR, `exit 0`).
- **`stdout` rompu (`EPIPE` / `SIGPIPE`)** : dans `cmd/fibcpugpu/main.go`, `signal.Ignore(syscall.SIGPIPE)` est installé dès l'entrée ; toute erreur `errors.Is(err, syscall.EPIPE)` sur un flux `bin`/`sci`/`sci-bin`/`mod` annule immédiatement le `context.Context` du worker, supprime les fichiers temporaires `spill`/`.tmp`, et retourne **`exit 4`** (empêchant toute fausse validation `exit 0` d'un flux tronqué).

### 4.6 Sécurité `SEC-EXEC-01`, `SEC-FS`, `SEC-CU-01` et `AGENTS.md` (`GM-SYS-08`)

- **`SEC-EXEC-01`** : aucune invocation `cmd /c`, `powershell -Command`, `bash -lc`, `bash -c` ni `sh -c` dans le code Go de production (vérifié par AST dans `internal/invariants_test.go`, même logique que `cockpit/internal/invariants_test.go:68-170`).
- **`SEC-FS`** : tout export (`-o`) est écrit dans un fichier temporaire `<dir>/.fibcpugpu-<pid>-<rand>.tmp`, synchronisé (`fsync`), et **renommé atomiquement (`os.Rename`) uniquement après validation complète de `PROOF`** (ou fin de flux sans erreur). Toute cible `-o` ou `--spill-dir` sur un volume `FAT32` (dont `G:` / `/mnt/g`) est rejetée en pré-vol (`exit 4`) dès que la taille estimée dépasse `4 Gio` (et toujours rejetée pour `--spill-dir`). Les fichiers `spill` sont ouverts avec `O_EXCL | O_CREAT | O_DIRECT` (`0600`) et supprimés dans un gestionnaire déterministe (`defer` + `SIGINT`/`SIGTERM`).
- **`SEC-CU-01` & `NoBase10Residuals`** : sur le noyau local `J0`–`J4`, absence totale de tout symbole Colab (`ZeroColabAndZeroCU`), puis en `J5` isolation stricte de `internal/colab` par `TestZeroCULocalPaths` (`0 CU` par défaut inviolable) ; absence totale de conversion décimale complète vérifiée par tests AST/regex dans `internal/invariants_test.go`.
- **`AGENTS.md`** : toute intégration frontend future dans `cockpit/web/` respecte Black Dark Blueprint (`7 @layer`, WCAG AA `>= 4.5:1`, WCAG 1.4.11 `>= 3.0:1`, AAA `high-contrast`, `0` `style={{...}}`, hors ligne strict, `0` suppression de lint).

### 4.7 DAG exact des paquets Go `0-dep` (`GM-SYS-09`)

Module `github.com/agbruneau/Fibonacci/FibCPUGPU` (`go 1.26`, **0 `require`**, **0 `go.sum`**, **0 `toolchain`/`tool`**), verrouillé en **bijection exacte (liste blanche aller + retour)** par `internal/arch_test.go` : **`10` paquets exacts, `11` arêtes exactes, `4` feuilles pures métier, `0` cycle**.

```go
var allowedImports = map[string][]string{
	"cmd/fibcpugpu":       {"internal/cli"},                                                                          // 1
	"contracts":         nil,                                                                                       // 0 (tests boîte noire binaire)
	"internal":          nil,                                                                                       // 0 (arch_test + invariants_test)
	"internal/bench":    {"internal/dag", "internal/protocol"},                                                     // 2
	"internal/cli":      {"internal/bench", "internal/dag", "internal/fibc", "internal/oracle", "internal/protocol", "internal/sysinfo"}, // 6
	"internal/dag":      nil,                                                                                       // 0 (feuille pure)
	"internal/fibc":     nil,                                                                                       // 0 (feuille pure : FIBC/FIBS/FIBM/sci/zstd)
	"internal/oracle":   nil,                                                                                       // 0 (feuille pure : 39 FORBIDDEN_PRIMES, Binet, digest)
	"internal/protocol": {"internal/dag", "internal/oracle"},                                                       // 2 (IPC JSONL multi-jalons < 2 Ko)
	"internal/sysinfo":  nil,                                                                                       // 0 (feuille pure : RAM/VRAM/NVMe/FAT32/workers)
}
```

Ordre topologique acyclique vérifié : `{dag, fibc, oracle, sysinfo}` → `protocol` → `bench` → `cli` → `cmd/fibcpugpu` (`1 + 0 + 0 + 2 + 6 + 0 + 0 + 0 + 2 + 0 = 11` arêtes exactes).

### 4.8 `Makefile`, `scripts/check.ps1`, `scripts/check.sh` et invariants (`GM-SYS-10`)

- **`scripts/tools.env`** : épinglage identique à [`FibGPU/scripts/tools.env`](../../FibGPU/scripts/tools.env) (`GOLANGCI_LINT=...@v2.15.0`, `GOVULNCHECK=...@v1.7.0`).
- **`Makefile`** (POSIX/WSL2) : cibles `build`, `build-win`, `build-cpu`, `build-cuda`, `check`, `check-wsl`, `test`, `lint`, `vulncheck`, `clean`, `help` (auto-détection Go `>= 1.26`, `-trimpath`, `-ldflags "-s -w"`, zéro cible Colab).
- **`scripts/check.ps1`** (Windows PowerShell 5.1) : **ASCII 7 bits pur**, LF uniquement, sans BOM, `Set-StrictMode -Version Latest`, zéro `&&`/`||`/`$IsWindows`/`Set-Content -Encoding UTF8`, `InvariantCulture`, enchaînant `go build ./...`, vérification `go list -m all` (`1` module), compilation `build\fibcpugpu.exe` (`$env:FIBCPUGPU_BIN`), `go vet`, `go test [-race] -shuffle=on -count=1 -coverprofile`, `TestArchitectureLayering` + `TestRepoInvariants`, vérification des 6 vecteurs dorés `contracts/fib_*.fibc`, smoke `--version`, `golangci-lint`, plancher couverture **`>= 90,0 %`**, `govulncheck`.
- **`scripts/check.sh`** (Linux/WSL2) : même séquence avec `-race` obligatoire et sonde `stderr` fermé (`./build/fibcpugpu --version 2>&-`), plus `scripts/check-wsl.sh` compilant et exécutant les suites natives C++20 (`fibcpugpu-cpu`) et CUDA (`fibcpugpu-cuda`) + parité `FibCPU`.
- **`internal/invariants_test.go`** : **11 invariants mécanisés** (`EncodingAndLF`, `PowerShell51Rules`, `ZeroThirdPartyDeps`, `NoGoRunInContracts`, `NoUnjustifiedNolint`, `NoShellInjection`, `ZeroColabAndZeroCU` [sur le noyau `J0`–`J4`, évoluant vers `TestZeroCULocalPaths` à l'ajout opt-in de `internal/colab` en `J5`], `SkillsHygiene` vérifiant l'absence de `../.agents/skills.json`, `NoNeighborInternalImports` interdisant tout import Go de `FibCPU/internal`, `FibGPU/internal`, `FibPolyglotte/internal`, `cockpit/internal` et `tests/`, `GoldenVectorsAligned`, `NoBase10Residuals`).

### 4.9 Intégration normative dans `tests/` (`GM-SYS-11`)

Évolutions chirurgicales à appliquer dans `tests/` en jalon `J4` (sans casser aucun des 28 tests existants ni les 11 cibles actuelles) :
1. **`tests/runner/targets.go`** : ajout de `ApproachFibCPUGPU = "FibCPUGPU"` et de 2 cibles locales `0 CU` :
   - `FibCPUGPUCPU TargetID = "fibcpugpu:cpu"` (`MaxSingleN = 10_000_000_000`, `SupportsList = true`, `SupportsSci = true`, `SupportsRawFIBCStdout = true`) ;
   - `FibCPUGPUCUDA TargetID = "fibcpugpu:cuda"` (`MaxSingleN = 100_000_000_000`, `SupportsList = true`, `SupportsSci = true`, `SupportsRawFIBCStdout = false` au-delà de `10M`, validé via `COMMIT+PROOF` JSON `schema_version = 1`).
2. **`tests/runner/tier.go` & `tests/highvalue/`** : ajout du 4e palier opt-in **`TierUltra Tier = "ultra"`** (`tierRank = 4`, activé par `FIB_TEST_TIER=ultra`), exécutant `50B` et `100B` sur `fibcpugpu:cuda` (validation `< 2 Ko` + 8 premiers + Binet `sci` + `cassini_ok` + `step_check_ok` + `tail_zero_ok`) et la parité `stream 0..1B` (`digest` CPU ≡ GPU). Les paliers `standard` (`1M..10M`), `high` (`+100M..1B`) et `extreme` (`+10B`) intègrent `fibcpugpu:cpu` et `fibcpugpu:cuda` en parité SHA-256 bit-à-bit avec `FibCPU`, `FibPolyglotte` et `FibGPU`.

### 4.10 Intégration normative dans `cockpit/` (`GM-SYS-12`)

Évolutions en jalon `J4` strictement conformes aux 5 invariants de [`cockpit/internal/invariants_test.go`](../../cockpit/internal/invariants_test.go) :
1. **Adaptateur boîte noire `cockpit/internal/adapters/fibcpugpu/`** : invoque uniquement le binaire compilé `build/fibcpugpu(.exe)` via `proc.RunStreamed` (zéro import `github.com/agbruneau/Fibonacci/FibCPUGPU/internal/...`, zéro référence Colab → `TestNoNeighborInternalImports` et `TestZeroCULocalPaths` verts).
2. **`cockpit/internal/adapters/exitnorm.go`** : ajout de `ModuleFibCPUGPU = "fibcpugpu"` et de `normalizeFibCPUGPUExit` réutilisant exactement les codes `{0, 2, 3, 4, 5}` et les expressions `reMaxSupportedN` / `reReqFreeBytes` existantes, plus détection `mem_available_bytes=` → `ERR_PREFLIGHT_RAM` (`ErrorActionReduceN`, `ErrorActionAdjustMemoryLimit`) et `disk_required_bytes=` → `ERR_RUNTIME_IO`.
3. **Frontend `cockpit/web/`** : nouvel onglet **`FibCPUGPU`** dans la vue `Experts` (`g e`) exposant les modes `calc`/`list` (DAG)/`range`/`stride`/`stream`/`doctor` et le badge `memory_mode` (`RAM 28,8 Gio` vs `Spill O_DIRECT 20,7 Gio`), en conformité stricte [`AGENTS.md`](../../AGENTS.md) (`7 @layer`, WCAG AA/AAA, `0` `style={{...}}`, `0` dépendance externe).
